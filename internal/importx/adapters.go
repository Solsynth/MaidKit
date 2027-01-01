package importx

import (
	"crypto/des"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"maidkit/internal/model"
)

// Adapter parses one third-party SSH client format.
type Adapter interface {
	Name() string
	Supports(content string) bool
	Parse(content, baseDir string) []ImportedConnection
}

// DetectThirdPartyAdapter returns the matching adapter in the same order as
// MaidKit: FinalShell, XShell, SecureCRT, MobaXterm, PuTTY, OpenSSH config.
func DetectThirdPartyAdapter(content string) Adapter {
	for _, adapter := range []Adapter{
		FinalShellAdapter{},
		XShellAdapter{},
		SecureCRTAdapter{},
		MobaXtermAdapter{},
		PuTTYAdapter{},
		OpenSSHConfigAdapter{},
	} {
		if adapter.Supports(content) {
			return adapter
		}
	}
	return nil
}

// --- FinalShell ---

// FinalShellAdapter imports FinalShell connect-config JSON files.
type FinalShellAdapter struct{}

func (FinalShellAdapter) Name() string { return "FinalShell" }

func (FinalShellAdapter) Supports(content string) bool {
	if !strings.HasPrefix(strings.TrimLeft(content, " \t\r\n"), "{") {
		return false
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(content), &decoded); err != nil {
		return false
	}
	if _, ok := decoded["format"]; ok {
		return false // MaidKit JSON
	}
	_, hasHost := decoded["host"]
	_, hasPort := decoded["port"]
	_, hasUser := decoded["user_name"]
	_, hasPassword := decoded["password"]
	return hasHost && (hasPort || hasUser || hasPassword)
}

func (FinalShellAdapter) Parse(content, baseDir string) []ImportedConnection {
	var decoded map[string]any
	if err := json.Unmarshal([]byte(content), &decoded); err != nil {
		return nil
	}
	host := firstString(decoded, "host", "#host")
	if host == "" {
		return nil
	}
	name := firstString(decoded, "name", "#name")
	if name == "" {
		name = host
	}
	port := 22
	if v, ok := firstInt(decoded, "port", "#port"); ok {
		port = int(v)
	}
	user := firstString(decoded, "user_name", "user", "username")
	authMode := strings.ToLower(firstString(decoded, "authMode", "auth_mode", "authmode"))
	if authMode == "" {
		authMode = "password"
	}
	privateKeyPath := firstString(decoded, "privateKey", "private_key")
	passphrase := firstString(decoded, "passphrase")

	var credential *model.ServerCredential
	switch {
	case strings.Contains(authMode, "privatekey"):
		if key := readKeyFile(privateKeyPath, baseDir, name, user); key != nil {
			c := model.NewKeyCredential(*key, passphrase)
			credential = &c
		}
	case strings.Contains(authMode, "password"):
		secret := ""
		if s, ok := decoded["password"].(string); ok {
			secret = s
		} else if s, ok := decoded["#password"].(string); ok {
			secret = s
		} else if m, ok := decoded["password"].(map[string]any); ok {
			if v, ok := m["secret"]; ok {
				secret = fmt.Sprint(v)
			}
		}
		if secret != "" {
			if plain, ok := decodeFinalShellPassword(secret); ok {
				c := model.NewPasswordCredential(plain)
				credential = &c
			} else if !looksLikeBase64(secret) {
				c := model.NewPasswordCredential(secret)
				credential = &c
			}
		}
	}
	tags := stringList(decoded["tags"])
	return []ImportedConnection{{
		Name:           name,
		Host:           host,
		Port:           port,
		Username:       user,
		ConnectionType: model.ConnectionSSH,
		Credential:     credential,
		Tags:           tags,
		Source:         "FinalShell",
	}}
}

// decodeFinalShellPassword decodes FinalShell's DES-encrypted password.
func decodeFinalShellPassword(encoded string) (string, bool) {
	trimmed := strings.TrimSpace(encoded)
	if trimmed == "" {
		return "", false
	}
	data, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(trimmed)
		if err != nil {
			return "", false
		}
	}
	if len(data) >= 16 {
		if plain, ok := decryptFinalShellHeadScheme(data); ok {
			return plain, true
		}
	}
	return decryptFinalShellClassic(data)
}

func decryptFinalShellHeadScheme(data []byte) (string, bool) {
	key := finalShellKeyFromHead(data[:8])
	return decryptAndValidateDES(key, data[8:])
}

func decryptFinalShellClassic(data []byte) (string, bool) {
	if len(data) == 0 || len(data)%8 != 0 {
		return "", false
	}
	// "Smart$S!e2!etHu9y6" first 8 bytes.
	return decryptAndValidateDES([]byte("Smart$S!"), data)
}

func decryptAndValidateDES(key, ciphertext []byte) (string, bool) {
	if len(ciphertext) == 0 || len(ciphertext)%8 != 0 {
		return "", false
	}
	block, err := des.NewCipher(key[:8])
	if err != nil {
		return "", false
	}
	plain := make([]byte, len(ciphertext))
	for offset := 0; offset < len(ciphertext); offset += 8 {
		block.Decrypt(plain[offset:offset+8], ciphertext[offset:offset+8])
	}
	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > 8 || pad > len(plain) {
		return "", false
	}
	for _, b := range plain[len(plain)-pad:] {
		if int(b) != pad {
			return "", false
		}
	}
	out := plain[:len(plain)-pad]
	if !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}

const finalShellSeed int64 = 3680984568597093857

func finalShellKeyFromHead(head []byte) []byte {
	divisorRandom := newJavaRandom(int64(signedByte(head[5])))
	divisor := divisorRandom.nextInt(127)
	if divisor == 0 {
		divisor = 1
	}
	ks := finalShellSeed / int64(divisor)
	random := newJavaRandom(ks)
	t := signedByte(head[0])
	for range int(t) {
		random.nextLong()
	}
	n := random.nextLong()
	r2 := newJavaRandom(n)
	longs := []int64{
		int64(signedByte(head[4])),
		r2.nextLong(),
		int64(signedByte(head[7])),
		int64(signedByte(head[3])),
		r2.nextLong(),
		int64(signedByte(head[1])),
		random.nextLong(),
		int64(signedByte(head[2])),
	}
	buf := make([]byte, 64)
	for i, v := range longs {
		binary.BigEndian.PutUint64(buf[i*8:], uint64(v))
	}
	sum := md5.Sum(buf)
	return sum[:]
}

type javaRandom struct {
	seed int64
}

const (
	javaMultiplier int64 = 0x5DEECE66D
	javaAddend     int64 = 0xB
	javaMask48     int64 = (1 << 48) - 1
)

func newJavaRandom(seed int64) *javaRandom {
	return &javaRandom{seed: (seed ^ javaMultiplier) & javaMask48}
}

func (r *javaRandom) next(bits uint) int32 {
	r.seed = (r.seed*javaMultiplier + javaAddend) & javaMask48
	result := r.seed >> (48 - bits)
	if bits >= 32 && result >= 0x80000000 {
		result -= 1 << 32
	}
	return int32(result)
}

func (r *javaRandom) nextInt(bound int32) int32 {
	m := bound - 1
	rv := r.next(31)
	if bound&m == 0 {
		return int32(int64(bound)*int64(rv)) >> 31
	}
	u := rv
	rv = u % bound
	for int32(u-rv+m) < 0 {
		u = r.next(31)
		rv = u % bound
	}
	return rv
}

func (r *javaRandom) nextLong() int64 {
	a := int64(r.next(32))
	b := int64(r.next(32))
	return a<<32 + b
}

func signedByte(v byte) int8 { return int8(v) }

func looksLikeBase64(value string) bool {
	if value == "" {
		return false
	}
	for _, c := range value {
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=') {
			return false
		}
	}
	return true
}

// --- XShell ---

// XShellAdapter imports NetSarang XShell .xsh session files.
type XShellAdapter struct{}

func (XShellAdapter) Name() string { return "XShell" }

func (XShellAdapter) Supports(content string) bool {
	lower := strings.ToLower(content)
	return strings.Contains(lower, "[connection]") && strings.Contains(lower, "host=")
}

func (XShellAdapter) Parse(content, baseDir string) []ImportedConnection {
	sections := parseINI(content)
	connection := sections["connection"]
	auth := sections["user_authentication"]
	host := connection["host"]
	if host == "" {
		return nil
	}
	user := auth["username"]
	if user == "" {
		user = connection["username"]
	}
	user = strings.ReplaceAll(user, `"`, "")
	port := 22
	if v, err := strconv.Atoi(strings.TrimSpace(connection["port"])); err == nil {
		port = v
	}
	var credential *model.ServerCredential
	if strings.Contains(strings.ToLower(auth["authentication"]), "publickey") {
		if key := readKeyFile(auth["keyfilepath"], baseDir, host, user); key != nil {
			c := model.NewKeyCredential(*key, "")
			credential = &c
		}
	}
	return []ImportedConnection{{
		Name:           host,
		Host:           host,
		Port:           port,
		Username:       user,
		ConnectionType: model.ConnectionSSH,
		Credential:     credential,
		Source:         "XShell",
	}}
}

func parseINI(content string) map[string]map[string]string {
	sections := map[string]map[string]string{}
	var current map[string]string
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			if sections[name] == nil {
				sections[name] = map[string]string{}
			}
			current = sections[name]
			continue
		}
		equals := strings.IndexByte(line, '=')
		if equals <= 0 || current == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:equals]))
		if _, exists := current[key]; !exists {
			current[key] = strings.TrimSpace(line[equals+1:])
		}
	}
	return sections
}

// --- SecureCRT ---

// SecureCRTAdapter imports VanDyke SecureCRT session INI files.
type SecureCRTAdapter struct{}

func (SecureCRTAdapter) Name() string { return "SecureCRT" }

func (SecureCRTAdapter) Supports(content string) bool {
	return strings.Contains(content, "[Sessions") && strings.Contains(content, "Hostname")
}

var secureCRTLine = regexp.MustCompile(`^[SDB]:"([^"]+)"=(.*)$`)

func (SecureCRTAdapter) Parse(content, baseDir string) []ImportedConnection {
	var host, user, keyPath string
	port := 22
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "[") || strings.HasPrefix(line, "#") {
			continue
		}
		match := secureCRTLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		key := strings.ToLower(match[1])
		value := strings.TrimSpace(match[2])
		switch key {
		case "hostname":
			host = value
		case "username":
			user = value
		case "port":
			if p, err := strconv.ParseInt(value, 16, 32); err == nil {
				port = int(p)
			} else if p, err := strconv.ParseInt(value, 10, 32); err == nil {
				port = int(p)
			}
		case "publickeyfile":
			keyPath = value
		}
	}
	if host == "" {
		return nil
	}
	var credential *model.ServerCredential
	if key := readKeyFile(keyPath, baseDir, host, user); key != nil {
		c := model.NewKeyCredential(*key, "")
		credential = &c
	}
	return []ImportedConnection{{
		Name:           host,
		Host:           host,
		Port:           port,
		Username:       user,
		ConnectionType: model.ConnectionSSH,
		Credential:     credential,
		Source:         "SecureCRT",
	}}
}

// --- MobaXterm ---

// MobaXtermAdapter imports MobaXterm .mxtsessions bookmark files.
type MobaXtermAdapter struct{}

func (MobaXtermAdapter) Name() string { return "MobaXterm" }

func (MobaXtermAdapter) Supports(content string) bool {
	lower := strings.ToLower(content)
	return strings.Contains(lower, "[bookmarks") &&
		(strings.Contains(lower, "subrep=") || strings.Contains(lower, "#109#"))
}

func (MobaXtermAdapter) Parse(content, baseDir string) []ImportedConnection {
	var out []ImportedConnection
	folder := ""
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			folder = ""
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "subrep=") {
			folder = strings.TrimSpace(line[strings.IndexByte(line, '=')+1:])
			continue
		}
		equals := strings.IndexByte(line, '=')
		if equals <= 0 {
			continue
		}
		sessionName := strings.TrimSpace(line[:equals])
		value := strings.TrimSpace(line[equals+1:])
		if conn := parseMobaSession(value, sessionName, folder, baseDir); conn != nil {
			out = append(out, *conn)
		}
	}
	return out
}

func parseMobaSession(value, sessionName, folder, baseDir string) *ImportedConnection {
	if !strings.HasPrefix(value, "#") {
		return nil
	}
	parts := strings.Split(value, "#")
	if len(parts) < 3 || parts[1] != "109" {
		return nil
	}
	group := strings.Split(parts[2], "%")
	if len(group) == 0 || group[0] != "0" {
		return nil
	}
	host := ""
	if len(group) > 1 {
		host = group[1]
	}
	if host == "" {
		return nil
	}
	user := ""
	if len(group) > 3 && group[3] != "<default>" {
		user = group[3]
	}
	port := 22
	if len(group) > 2 {
		if p, err := strconv.Atoi(group[2]); err == nil {
			port = p
		}
	}
	keyPath := ""
	if len(group) > 14 {
		keyPath = group[14]
		keyPath = strings.ReplaceAll(keyPath, "_CurrentDrive_", "C:")
		keyPath = strings.ReplaceAll(keyPath, "__PIPE__", "|")
	}
	var credential *model.ServerCredential
	if key := readKeyFile(keyPath, baseDir, host, user); key != nil {
		c := model.NewKeyCredential(*key, "")
		credential = &c
	}
	var tags []string
	if folder != "" {
		tags = []string{folder}
	}
	return &ImportedConnection{
		Name:           sessionName,
		Host:           host,
		Port:           port,
		Username:       user,
		ConnectionType: model.ConnectionSSH,
		Credential:     credential,
		Tags:           tags,
		Source:         "MobaXterm",
	}
}

// --- PuTTY ---

// PuTTYAdapter imports PuTTY session registry exports.
type PuTTYAdapter struct{}

func (PuTTYAdapter) Name() string { return "PuTTY" }

func (PuTTYAdapter) Supports(content string) bool {
	return strings.Contains(content, "SimonTatham") && strings.Contains(content, "Sessions")
}

var puttySection = regexp.MustCompile(`Sessions\\([^\]]+)\]$`)

func (PuTTYAdapter) Parse(content, baseDir string) []ImportedConnection {
	var out []ImportedConnection
	sessionName, hostName, user, keyPath := "", "", "", ""
	port := 22
	flush := func() {
		if hostName == "" {
			sessionName, hostName, user, keyPath, port = "", "", "", "", 22
			return
		}
		host := hostName
		if colon := strings.LastIndexByte(host, ':'); colon > 0 {
			if p, err := strconv.Atoi(host[colon+1:]); err == nil {
				port = p
				host = host[:colon]
			}
		}
		name := sessionName
		if name == "" {
			name = host
		}
		var credential *model.ServerCredential
		if key := readKeyFile(keyPath, baseDir, host, user); key != nil {
			c := model.NewKeyCredential(*key, "")
			credential = &c
		}
		out = append(out, ImportedConnection{
			Name: name, Host: host, Port: port, Username: user,
			ConnectionType: model.ConnectionSSH, Credential: credential,
			Source: "PuTTY",
		})
		sessionName, hostName, user, keyPath, port = "", "", "", "", 22
	}
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flush()
			if match := puttySection.FindStringSubmatch(line); match != nil {
				path := match[1]
				if idx := strings.LastIndexByte(path, '\\'); idx >= 0 {
					sessionName = path[idx+1:]
				} else {
					sessionName = path
				}
			}
			continue
		}
		match := regexp.MustCompile(`^"([^"]+)"=(.*)$`).FindStringSubmatch(line)
		if match == nil {
			continue
		}
		key := match[1]
		value := match[2]
		switch key {
		case "HostName":
			hostName = regString(value)
		case "UserName":
			user = regString(value)
		case "PortNumber":
			if v, ok := regDword(value); ok {
				port = int(v)
			}
		case "PublicKeyFile":
			keyPath = regString(value)
		}
	}
	flush()
	return out
}

func regString(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) && len(value) >= 2 {
		return value[1 : len(value)-1]
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "hex:") || strings.HasPrefix(lower, "hex(2):") {
		raw := value[strings.IndexByte(value, ':')+1:]
		hex := strings.ReplaceAll(raw, ",", "")
		data, err := hexDecode(hex)
		if err == nil {
			// REG_EXPAND_SZ is NUL-terminated UTF-16LE.
			if strings.HasPrefix(lower, "hex(2):") {
				return decodeUTF16LE(data)
			}
			return strings.TrimRight(string(data), "\x00")
		}
	}
	return value
}

func regDword(value string) (int64, bool) {
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "dword:") {
		n, err := strconv.ParseInt(strings.TrimPrefix(lower, "dword:"), 16, 64)
		return n, err == nil
	}
	if strings.HasPrefix(lower, "hex:") || strings.HasPrefix(lower, "hex(4):") {
		raw := strings.ReplaceAll(value[strings.IndexByte(value, ':')+1:], ",", "")
		data, err := hexDecode(raw)
		if err != nil || len(data) != 4 {
			return 0, false
		}
		return int64(binary.LittleEndian.Uint32(data)), true
	}
	return 0, false
}

func hexDecode(s string) ([]byte, error) {
	out := make([]byte, 0, len(s)/2)
	for i := 0; i+1 < len(s); i += 2 {
		b, err := strconv.ParseUint(s[i:i+2], 16, 8)
		if err != nil {
			return nil, err
		}
		out = append(out, byte(b))
	}
	return out, nil
}

func decodeUTF16LE(data []byte) string {
	runes := make([]rune, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		r := rune(binary.LittleEndian.Uint16(data[i:]))
		if r == 0 {
			break
		}
		runes = append(runes, r)
	}
	return string(runes)
}

// --- OpenSSH config ---

// OpenSSHConfigAdapter imports ~/.ssh/config style files.
type OpenSSHConfigAdapter struct{}

func (OpenSSHConfigAdapter) Name() string { return "OpenSSH config" }

var openSSHHostLine = regexp.MustCompile(`(?i)^host(?:\s+|=)\S`)

func (OpenSSHConfigAdapter) Supports(content string) bool {
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if openSSHHostLine.MatchString(line) {
			return true
		}
	}
	return false
}

var openSSHOptionLine = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]*)\s*(?:=\s*|\s+)(.*)$`)

type sshConfigBlock struct {
	patterns []string
	options  map[string]string
}

type sshConfigDocument struct {
	globalOptions map[string]string
	blocks        []*sshConfigBlock
}

func (OpenSSHConfigAdapter) Parse(content, baseDir string) []ImportedConnection {
	doc := parseOpenSSHConfig(content, baseDir, nil)
	var aliases []string
	for _, block := range doc.blocks {
		for _, pattern := range block.patterns {
			if isConcreteHostPattern(pattern) && !containsString(aliases, pattern) {
				aliases = append(aliases, pattern)
				break
			}
		}
	}
	var out []ImportedConnection
	for _, alias := range aliases {
		options := map[string]string{}
		for k, v := range doc.globalOptions {
			options[k] = v
		}
		for _, block := range doc.blocks {
			if !hostBlockMatches(block.patterns, alias) {
				continue
			}
			for k, v := range block.options {
				if _, exists := options[k]; !exists {
					options[k] = v
				}
			}
		}
		host := unquoteOpenSSH(options["hostname"])
		if host == "" {
			host = alias
		}
		user := unquoteOpenSSH(options["user"])
		port := 22
		if p, err := strconv.Atoi(strings.TrimSpace(options["port"])); err == nil && p > 0 {
			port = p
		}
		identity := options["identityfile"]
		var credential *model.ServerCredential
		if identity != "" {
			if key := readKeyFile(unquoteOpenSSH(identity), baseDir, alias, user); key != nil {
				c := model.NewKeyCredential(*key, "")
				credential = &c
			}
		}
		out = append(out, ImportedConnection{
			Name: alias, Host: host, Port: port, Username: user,
			ConnectionType: model.ConnectionSSH, Credential: credential,
			Source: "OpenSSH config",
		})
	}
	return out
}

func parseOpenSSHConfig(content, baseDir string, included map[string]bool) sshConfigDocument {
	if included == nil {
		included = map[string]bool{}
	}
	doc := sshConfigDocument{globalOptions: map[string]string{}}
	var current *sshConfigBlock
	for _, rawLine := range strings.Split(content, "\n") {
		line := stripOpenSSHComment(strings.TrimSpace(rawLine))
		if line == "" {
			continue
		}
		match := openSSHOptionLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		key := strings.ToLower(match[1])
		value := strings.TrimSpace(match[2])
		if key == "host" {
			patterns := make([]string, 0)
			for _, token := range strings.Fields(value) {
				if unquoted := unquoteOpenSSH(token); unquoted != "" {
					patterns = append(patterns, unquoted)
				}
			}
			current = &sshConfigBlock{patterns: patterns, options: map[string]string{}}
			doc.blocks = append(doc.blocks, current)
			continue
		}
		if key == "include" {
			for _, includePath := range openSSHIncludePaths(value, baseDir) {
				if included[includePath] {
					continue
				}
				included[includePath] = true
				data, err := os.ReadFile(includePath)
				if err != nil {
					continue
				}
				sub := parseOpenSSHConfig(string(data), filepath.Dir(includePath), included)
				for k, v := range sub.globalOptions {
					doc.globalOptions[k] = v
				}
				doc.blocks = append(doc.blocks, sub.blocks...)
			}
			continue
		}
		normalized := unquoteOpenSSH(value)
		if normalized == "" {
			continue
		}
		target := &doc.globalOptions
		if current != nil {
			target = &current.options
		}
		if _, exists := (*target)[key]; !exists {
			(*target)[key] = normalized
		}
	}
	return doc
}

func stripOpenSSHComment(line string) string {
	quoted, escaped := false, false
	for i := 0; i < len(line); i++ {
		switch {
		case escaped:
			escaped = false
		case line[i] == '\\':
			escaped = true
		case line[i] == '"':
			quoted = !quoted
		case line[i] == '#' && !quoted:
			return strings.TrimRight(line[:i], " \t")
		}
	}
	return line
}

func unquoteOpenSSH(value string) string {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) >= 2 && strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		return trimmed[1 : len(trimmed)-1]
	}
	return trimmed
}

func isConcreteHostPattern(pattern string) bool {
	return pattern != "" && !strings.HasPrefix(pattern, "!") &&
		!strings.Contains(pattern, "*") && !strings.Contains(pattern, "?")
}

func hostBlockMatches(patterns []string, host string) bool {
	matchesPositive := false
	allNegated := true
	for _, pattern := range patterns {
		negated := strings.HasPrefix(pattern, "!")
		candidate := pattern
		if negated {
			candidate = pattern[1:]
		} else {
			allNegated = false
		}
		if !globMatches(candidate, host) {
			continue
		}
		if negated {
			return false
		}
		matchesPositive = true
	}
	return matchesPositive || allNegated
}

func globMatches(pattern, value string) bool {
	var b strings.Builder
	b.WriteString("(?i)^")
	for _, r := range pattern {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	matched, _ := regexp.MatchString(b.String(), value)
	return matched
}

func openSSHIncludePaths(value, baseDir string) []string {
	var paths []string
	for _, token := range strings.Fields(value) {
		resolved, ok := resolvePath(token, baseDir, "", "")
		if !ok {
			continue
		}
		if !strings.ContainsAny(resolved, "*?[") {
			paths = append(paths, resolved)
			continue
		}
		matches, err := filepath.Glob(resolved)
		if err != nil {
			continue
		}
		sort.Strings(matches)
		paths = append(paths, matches...)
	}
	return paths
}

// --- shared helpers ---

func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := m[key].(string); ok {
			return s
		}
	}
	return ""
}

func firstInt(m map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		if v, ok := intValue(m[key]); ok {
			return v, true
		}
	}
	return 0, false
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
