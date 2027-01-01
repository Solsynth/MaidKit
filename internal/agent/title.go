package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// TitleTimeout bounds the title completion request.
const TitleTimeout = 15 * time.Second

var (
	thinkBlockPattern  = regexp.MustCompile(`(?i)<\x{200b}?think>[\s\S]*?(?:<\x{200b}?/think>|$)`)
	titlePrefixPattern = regexp.MustCompile(`(?i)^(?:title|topic)\s*[:：]\s*`)
	titleMarkPattern   = regexp.MustCompile(`^(?:[#>\-\s]+|\*\s+)`)
	titlePunctPattern  = regexp.MustCompile(`[.。:：!！?？]+$`)
)

// SanitizeGeneratedTitle cleans a model-generated conversation title: strips
// reasoning blocks, surrounding quotes, markdown markers and trailing
// punctuation, and rejects empty or placeholder-leaking strings. An empty
// result means the title is unusable.
func SanitizeGeneratedTitle(raw string) string {
	cleaned := thinkBlockPattern.ReplaceAllString(raw, "")
	firstLine := ""
	for _, line := range regexp.MustCompile(`[\r\n]+`).Split(cleaned, -1) {
		line = strings.TrimSpace(line)
		if line != "" {
			firstLine = line
			break
		}
	}
	if firstLine == "" {
		return ""
	}
	cleaned = titlePrefixPattern.ReplaceAllString(firstLine, "")
	cleaned = titleMarkPattern.ReplaceAllString(cleaned, "")
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	cleaned = strings.TrimSpace(cleaned)
	for len(cleaned) >= 2 {
		if len(cleaned) >= 4 && strings.HasPrefix(cleaned, "**") && strings.HasSuffix(cleaned, "**") {
			cleaned = strings.TrimSpace(cleaned[2 : len(cleaned)-2])
			continue
		}
		first, last := cleaned[0], cleaned[len(cleaned)-1]
		isQuotePair := (first == '"' && last == '"') ||
			(first == '\'' && last == '\'') ||
			(first == '`' && last == '`') ||
			(first == '*' && last == '*')
		if !isQuotePair && len(cleaned) >= 2 {
			runes := []rune(cleaned)
			f, l := runes[0], runes[len(runes)-1]
			isQuotePair = (f == '«' && l == '»') ||
				(f == '「' && l == '」') ||
				(f == '《' && l == '》') ||
				(f == '“' && l == '”')
			if isQuotePair {
				cleaned = strings.TrimSpace(string(runes[1 : len(runes)-1]))
				continue
			}
		}
		if !isQuotePair {
			break
		}
		cleaned = strings.TrimSpace(cleaned[1 : len(cleaned)-1])
	}
	cleaned = strings.TrimSpace(titlePunctPattern.ReplaceAllString(cleaned, ""))
	if cleaned == "" || strings.Contains(cleaned, PlaceholderPrefix) {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) <= 48 {
		return cleaned
	}
	return string(runes[:48]) + "…"
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

// GenerateConversationTitle requests a concise topic title from the provider
// after the opening turn. It returns "" on failure or unusable output so
// callers keep their fallback title silently.
func (s *Service) GenerateConversationTitle(ctx context.Context, userPrompt, assistantReply string, attachmentNames []string) string {
	var lines []string
	if trimmed := strings.TrimSpace(userPrompt); trimmed != "" {
		lines = append(lines, "User: "+truncateRunes(trimmed, 600))
	}
	if len(attachmentNames) > 0 {
		lines = append(lines, "Attachments: "+strings.Join(attachmentNames, ", "))
	}
	if trimmed := strings.TrimSpace(assistantReply); trimmed != "" {
		lines = append(lines, "Assistant: "+truncateRunes(trimmed, 600))
	}
	if len(lines) == 0 {
		return ""
	}
	excerpt := strings.TrimSpace(strings.Join(lines, "\n"))
	privacyNote := ""
	if s.HideServerAddresses {
		privacyNote = " Never include IP addresses, hostnames, or ports."
	}
	secretNote := ""
	if s.Secrets != nil {
		secretNote = " Never include placeholders like MAIDKIT_SECRET_1 or any credentials."
	}
	language := strings.TrimSpace(s.UILanguage)
	if language == "" {
		language = "en"
	}
	systemPrompt := "Generate a short, descriptive conversation title (3 to 6 words, at most 48 characters) summarizing the user task or topic. Respond in " +
		language + " with only the plain title text: no quotes, no markdown, no bullet points, and no trailing punctuation." +
		privacyNote + secretNote
	messages := []map[string]any{
		{"role": "system", "content": systemPrompt},
		{"role": "user", "content": excerpt},
	}
	if s.Secrets != nil {
		messages = s.Secrets.RedactMessages(messages)
	}
	payload := map[string]any{
		"model":       s.Config.Model,
		"stream":      false,
		"temperature": 0.2,
		"max_tokens":  48,
		"messages":    messages,
	}
	endpoint, err := Endpoint(s.Config.BaseURL, "/chat/completions")
	if err != nil {
		return ""
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	client := s.Client
	if client == nil {
		client = NewClient()
	}
	reqCtx, cancel := context.WithTimeout(ctx, TitleTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	if key := strings.TrimSpace(s.Config.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.httpClient().Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ""
	}
	var decoded struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil || len(decoded.Choices) == 0 {
		return ""
	}
	return SanitizeGeneratedTitle(contentText(decoded.Choices[0].Message.Content))
}
