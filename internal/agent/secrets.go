package agent

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// SecretRedactor replaces detected secrets with deterministic placeholders
// before requests leave for a provider and restores the real values in
// streamed replies, final text, reasoning content and tool call arguments.
// One redactor lives for a conversation.
type SecretRedactor struct {
	mu          sync.Mutex
	secretTo    map[string]string
	placeholder map[string]string
	nextID      int
}

// PlaceholderPrefix starts every redaction placeholder.
const PlaceholderPrefix = "MAIDKIT_SECRET_"

// NewSecretRedactor returns an empty redactor.
func NewSecretRedactor() *SecretRedactor {
	return &SecretRedactor{
		secretTo:    map[string]string{},
		placeholder: map[string]string{},
		nextID:      1,
	}
}

// Clear forgets every tracked secret.
func (r *SecretRedactor) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.secretTo = map[string]string{}
	r.placeholder = map[string]string{}
	r.nextID = 1
}

// SecretCount is the number of unique secrets currently tracked.
func (r *SecretRedactor) SecretCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.secretTo)
}

func (r *SecretRedactor) register(secret string) string {
	if existing, ok := r.secretTo[secret]; ok {
		return existing
	}
	placeholder := PlaceholderPrefix + strconv.Itoa(r.nextID)
	r.nextID++
	r.secretTo[secret] = placeholder
	r.placeholder[placeholder] = secret
	return placeholder
}

var (
	exactPlaceholder    = regexp.MustCompile(`^MAIDKIT_SECRET_\d+$`)
	anyPlaceholder      = regexp.MustCompile(`MAIDKIT_SECRET_(\d+)`)
	trailingPlaceholder = regexp.MustCompile(`MAIDKIT_SECRET_\d+$`)
	pureNumber          = regexp.MustCompile(`^-?\d+(?:\.\d+)?$`)
	repeatedMask        = regexp.MustCompile(`^[*xX•_-]{3,}$`)
	filePathPattern     = regexp.MustCompile(`^(?:/|\./|\.\./|~/|[A-Za-z]:\\)`)
	pemPrivateKey       = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]+?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	pgpPrivateKey       = regexp.MustCompile(`-----BEGIN PGP PRIVATE KEY BLOCK-----[\s\S]+?-----END PGP PRIVATE KEY BLOCK-----`)
	knownTokenPatterns  = []*regexp.Regexp{
		regexp.MustCompile(`\bsk-(?:proj-|ant-|live-|test-)?[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b`),
		regexp.MustCompile(`\bwhsec_[A-Za-z0-9]{16,}\b`),
		regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`),
		regexp.MustCompile(`\b(?:AKIA|ASIA|ABIA|ACCA)[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`),
		regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`),
		regexp.MustCompile(`\btskey-(?:auth|api|client)-[A-Za-z0-9_-]{10,}\b`),
		regexp.MustCompile(`\bnpm_[A-Za-z0-9]{30,}\b`),
		regexp.MustCompile(`\bpypi-[A-Za-z0-9_-]{30,}\b`),
		regexp.MustCompile(`\bhf_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}\b`),
		regexp.MustCompile(`\bsq0(?:atp|csp)-[A-Za-z0-9_-]{22,}\b`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
	}
	authHeaderPattern    = regexp.MustCompile(`(?i)((?:Authorization|Proxy-Authorization|X-Api-Key|X-Auth-Token)\s*[:=]\s*"?(?:(?:Bearer|Basic|Token|ApiKey)\s+)?)([^\s"'\r\n;,]+)`)
	bearerTokenPattern   = regexp.MustCompile(`(\bBearer\s+)([A-Za-z0-9._~+/=-]{16,})`)
	urlCredentialPattern = regexp.MustCompile("([a-zA-Z][a-zA-Z0-9+.-]*://[^/\\s:@\"'`]*:)([^/\\s@\"'`]+)(@)")
	keyValuePattern      = regexp.MustCompile(`(?im)(^|[\s,{])` +
		`((?:export\s+)?["']?[A-Za-z0-9_.-]*(?:password|passwd|pwd|passphrase|db[_-]?pass|` +
		`secret|api[_-]?key|access[_-]?key|private[_-]?key|signing[_-]?key|` +
		`encryption[_-]?key|master[_-]?key|auth[_-]?token|access[_-]?token|` +
		`refresh[_-]?token|id[_-]?token|client[_-]?secret|webhook[_-]?secret|` +
		`session[_-]?secret|jwt[_-]?secret|cookie[_-]?secret|token|credential` +
		`)[A-Za-z0-9_.-]*["']?)` +
		`(\s*[:=]\s*)` +
		`(?:"([^"\r\n]+)"|'([^'\r\n]+)'|([^\s"'#;,}\]\r\n]+))`)
	excludedKeySuffix = regexp.MustCompile(`(?:^|[_.-])(?:` +
		`length|len|timeout|ttl|expiry|expires|expire|age|days|hours|minutes|` +
		`seconds|ms|count|limit|max|min|enabled|disabled|required|mode|type|` +
		`format|algo|algorithm|header|prefix|path|file|dir|url|uri|endpoint|` +
		`host|port|name|field|column|env|var|policy|strategy|provider|issuer|` +
		`audience|scope|scopes|rotation|interval|retries|retry` +
		`)$`)
	nonSecretLiterals = map[string]bool{
		"true": true, "false": true, "null": true, "none": true, "nil": true,
		"undefined": true, "yes": true, "no": true, "on": true, "off": true,
		"enabled": true, "disabled": true, "required": true, "optional": true,
		"default": true, "auto": true, "string": true, "boolean": true,
		"number": true, "integer": true, "password": true, "secret": true,
		"token": true, "env": true, "file": true, "vault": true,
		"localhost": true, "changeme": true, "replace_me": true,
		"your_api_key": true, "your_secret_key": true, "your_password": true,
	}
)

type secretScanner struct {
	r     *SecretRedactor
	found map[string]string // original -> placeholder discovered this call
}

func (s *secretScanner) register(secret string) string {
	if existing, ok := s.found[secret]; ok {
		return existing
	}
	placeholder := s.r.register(secret)
	s.found[secret] = placeholder
	return placeholder
}

// Redact replaces known and newly detected secrets in input with placeholders.
func (r *SecretRedactor) Redact(input string) string {
	if input == "" {
		return input
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.avoidCollisions(input)
	scanner := &secretScanner{r: r, found: map[string]string{}}

	result := input
	// 1. Replace secrets already tracked, longest first.
	if len(r.secretTo) > 0 {
		secrets := make([]string, 0, len(r.secretTo))
		for secret := range r.secretTo {
			secrets = append(secrets, secret)
		}
		sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
		for _, secret := range secrets {
			if secret == "" || !strings.Contains(result, secret) {
				continue
			}
			result = strings.ReplaceAll(result, secret, r.secretTo[secret])
		}
	}
	// 2. Private key blocks.
	result = pemPrivateKey.ReplaceAllStringFunc(result, scanner.register)
	result = pgpPrivateKey.ReplaceAllStringFunc(result, scanner.register)
	// 3. Known token formats.
	for _, pattern := range knownTokenPatterns {
		result = pattern.ReplaceAllStringFunc(result, func(match string) string {
			if exactPlaceholder.MatchString(match) {
				return match
			}
			return scanner.register(match)
		})
	}
	// 4. Authorization headers and bearer tokens.
	result = authHeaderPattern.ReplaceAllStringFunc(result, func(match string) string {
		groups := authHeaderPattern.FindStringSubmatch(match)
		if groups == nil || !looksLikeSecretValue(groups[2]) {
			return match
		}
		return groups[1] + scanner.register(groups[2])
	})
	result = bearerTokenPattern.ReplaceAllStringFunc(result, func(match string) string {
		groups := bearerTokenPattern.FindStringSubmatch(match)
		if groups == nil || !looksLikeSecretValue(groups[2]) {
			return match
		}
		return groups[1] + scanner.register(groups[2])
	})
	// 5. URLs with embedded passwords.
	result = urlCredentialPattern.ReplaceAllStringFunc(result, func(match string) string {
		groups := urlCredentialPattern.FindStringSubmatch(match)
		if groups == nil || !looksLikeSecretValue(groups[2]) {
			return match
		}
		return groups[1] + scanner.register(groups[2]) + groups[3]
	})
	// 6. Key-value assignments.
	result = keyValuePattern.ReplaceAllStringFunc(result, func(match string) string {
		groups := keyValuePattern.FindStringSubmatch(match)
		if groups == nil || isExcludedKey(groups[2]) {
			return match
		}
		lead, key, separator := groups[1], groups[2], groups[3]
		switch {
		case groups[4] != "":
			if !looksLikeSecretValue(groups[4]) {
				return match
			}
			return lead + key + separator + `"` + scanner.register(groups[4]) + `"`
		case groups[5] != "":
			if !looksLikeSecretValue(groups[5]) {
				return match
			}
			return lead + key + separator + `'` + scanner.register(groups[5]) + `'`
		case groups[6] != "":
			if !looksLikeSecretValue(groups[6]) {
				return match
			}
			return lead + key + separator + scanner.register(groups[6])
		}
		return match
	})
	return result
}

func (r *SecretRedactor) avoidCollisions(input string) {
	for _, match := range anyPlaceholder.FindAllStringSubmatch(input, -1) {
		number, err := strconv.Atoi(match[1])
		if err == nil && number >= r.nextID {
			r.nextID = number + 1
		}
	}
}

func isExcludedKey(raw string) bool {
	normalized := strings.ToLower(strings.Trim(raw, `"'`))
	return excludedKeySuffix.MatchString(normalized)
}

func looksLikeSecretValue(raw string) bool {
	value := strings.TrimSpace(raw)
	if len(value) < 3 {
		return false
	}
	if exactPlaceholder.MatchString(value) {
		return false
	}
	if strings.HasPrefix(value, "$") || strings.HasPrefix(value, "{{") ||
		strings.HasPrefix(value, "<%") ||
		(strings.HasPrefix(value, "<") && strings.HasSuffix(value, ">")) {
		return false
	}
	if filePathPattern.MatchString(value) {
		return false
	}
	if pureNumber.MatchString(value) {
		return false
	}
	if nonSecretLiterals[strings.ToLower(value)] {
		return false
	}
	if repeatedMask.MatchString(value) {
		return false
	}
	return true
}

// Restore puts the original values back for every placeholder in input.
func (r *SecretRedactor) Restore(input string) string {
	if input == "" {
		return input
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.placeholder) == 0 {
		return input
	}
	return anyPlaceholder.ReplaceAllStringFunc(input, func(token string) string {
		if secret, ok := r.placeholder[token]; ok {
			return secret
		}
		return token
	})
}

// RestoreStreamingText restores placeholders in accumulated streaming text,
// holding back a trailing partial or complete placeholder that could still
// receive more digits.
func (r *SecretRedactor) RestoreStreamingText(accumulated string) string {
	if accumulated == "" {
		return accumulated
	}
	r.mu.Lock()
	empty := len(r.placeholder) == 0
	r.mu.Unlock()
	if empty {
		return accumulated
	}
	safeEnd := len(accumulated)
	if loc := trailingPlaceholder.FindStringIndex(accumulated); loc != nil {
		safeEnd = loc[0]
	} else {
		maxCheck := len(PlaceholderPrefix)
		if len(accumulated) < maxCheck {
			maxCheck = len(accumulated)
		}
		for length := maxCheck; length >= 1; length-- {
			tail := accumulated[len(accumulated)-length:]
			if strings.HasPrefix(PlaceholderPrefix, tail) {
				safeEnd = len(accumulated) - length
				break
			}
		}
	}
	if safeEnd <= 0 {
		return ""
	}
	return r.Restore(accumulated[:safeEnd])
}

// RestoreJSONArguments restores placeholders inside a JSON-encoded arguments
// string while keeping the JSON valid.
func (r *SecretRedactor) RestoreJSONArguments(arguments string) string {
	if arguments == "" {
		return arguments
	}
	r.mu.Lock()
	empty := len(r.placeholder) == 0
	r.mu.Unlock()
	if empty {
		return arguments
	}
	var decoded any
	if err := json.Unmarshal([]byte(arguments), &decoded); err != nil {
		return r.Restore(arguments)
	}
	restored := transformJSONStrings(decoded, r.Restore)
	data, err := json.Marshal(restored)
	if err != nil {
		return r.Restore(arguments)
	}
	return string(data)
}

// RedactJSONArguments redacts secrets inside a JSON-encoded arguments string
// while keeping the JSON valid.
func (r *SecretRedactor) RedactJSONArguments(arguments string) string {
	if arguments == "" {
		return arguments
	}
	var decoded any
	if err := json.Unmarshal([]byte(arguments), &decoded); err != nil {
		return r.Redact(arguments)
	}
	redacted := transformJSONStrings(decoded, r.Redact)
	data, err := json.Marshal(redacted)
	if err != nil {
		return r.Redact(arguments)
	}
	return string(data)
}

func transformJSONStrings(value any, fn func(string) string) any {
	switch typed := value.(type) {
	case string:
		return fn(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = transformJSONStrings(item, fn)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = transformJSONStrings(item, fn)
		}
		return out
	default:
		return value
	}
}

// RedactMessages returns a deep-copied message list with secrets replaced by
// placeholders. System messages are left untouched.
func (r *SecretRedactor) RedactMessages(messages []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		if message["role"] == "system" {
			out = append(out, message)
			continue
		}
		copied := make(map[string]any, len(message))
		for key, value := range message {
			copied[key] = value
		}
		switch content := copied["content"].(type) {
		case string:
			copied["content"] = r.Redact(content)
		case []any:
			parts := make([]any, len(content))
			for i, item := range content {
				if part, ok := item.(map[string]any); ok && part["type"] == "text" {
					if text, ok := part["text"].(string); ok {
						clone := make(map[string]any, len(part))
						for k, v := range part {
							clone[k] = v
						}
						clone["text"] = r.Redact(text)
						parts[i] = clone
						continue
					}
				}
				parts[i] = item
			}
			copied["content"] = parts
		}
		if reasoning, ok := copied["reasoning_content"].(string); ok {
			copied["reasoning_content"] = r.Redact(reasoning)
		}
		switch calls := copied["tool_calls"].(type) {
		case []ToolCall:
			redacted := make([]ToolCall, len(calls))
			for i, call := range calls {
				call.Function.Arguments = r.RedactJSONArguments(call.Function.Arguments)
				redacted[i] = call
			}
			copied["tool_calls"] = redacted
		case []any:
			redacted := make([]any, len(calls))
			for i, raw := range calls {
				call, ok := raw.(map[string]any)
				if !ok {
					redacted[i] = raw
					continue
				}
				clone := make(map[string]any, len(call))
				for k, v := range call {
					clone[k] = v
				}
				if fn, ok := clone["function"].(map[string]any); ok {
					fnClone := make(map[string]any, len(fn))
					for k, v := range fn {
						fnClone[k] = v
					}
					if args, ok := fnClone["arguments"].(string); ok {
						fnClone["arguments"] = r.RedactJSONArguments(args)
					}
					clone["function"] = fnClone
				}
				redacted[i] = clone
			}
			copied["tool_calls"] = redacted
		}
		out = append(out, copied)
	}
	return out
}
