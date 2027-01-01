package agent

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Token accounting for the agent chat, ported from lib/agent/token_counter.dart.
// Nothing here tokenizes: requests are counted with a character-based estimate
// and a provider's reported usage replaces the estimate when a turn returns it.
const (
	// LatinCharsPerToken is how many Latin-script characters share a token.
	LatinCharsPerToken = 4
	// MessageOverhead is what one chat message costs beyond its text.
	MessageOverhead = 4
	// ToolOverhead is what one tool schema costs beyond its JSON.
	ToolOverhead = 8
)

// EstimateTokens estimates the tokens in text, or 0 for nothing.
func EstimateTokens(text string) int {
	if text == "" {
		return 0
	}
	dense, latin := 0, 0
	for _, r := range text {
		if isDenseScript(r) {
			dense++
		} else {
			latin++
		}
	}
	return dense + (latin+LatinCharsPerToken-1)/LatinCharsPerToken
}

// EstimateMessageTokens estimates one OpenAI-style chat message: its text,
// multimodal text parts, name, tool calls and overhead.
func EstimateMessageTokens(message map[string]any) int {
	tokens := MessageOverhead
	if content, ok := message["content"]; ok {
		tokens += estimateContent(content)
	}
	if name, ok := message["name"].(string); ok {
		tokens += EstimateTokens(name)
	}
	if calls, ok := message["tool_calls"]; ok {
		tokens += estimateCalls(calls)
	}
	return tokens
}

func estimateContent(content any) int {
	switch value := content.(type) {
	case string:
		return EstimateTokens(value)
	case []map[string]any:
		tokens := 0
		for _, part := range value {
			if text, ok := part["text"].(string); ok {
				tokens += EstimateTokens(text)
			}
		}
		return tokens
	case []any:
		tokens := 0
		for _, item := range value {
			if part, ok := item.(map[string]any); ok {
				if text, ok := part["text"].(string); ok {
					tokens += EstimateTokens(text)
				}
			}
		}
		return tokens
	}
	return 0
}

func estimateCalls(calls any) int {
	var items []any
	switch value := calls.(type) {
	case []any:
		items = value
	case []map[string]any:
		for _, call := range value {
			items = append(items, call)
		}
	case []ToolCall:
		for _, call := range value {
			items = append(items, call)
		}
	default:
		return 0
	}
	tokens := 0
	for _, call := range items {
		data, err := json.Marshal(call)
		if err == nil {
			tokens += EstimateTokens(string(data))
		}
	}
	return tokens
}

// EstimateMessages estimates a whole message list.
func EstimateMessages(messages []map[string]any) int {
	tokens := 0
	for _, message := range messages {
		tokens += EstimateMessageTokens(message)
	}
	return tokens
}

// EstimateTools estimates the tool schemas a request advertises.
func EstimateTools(tools []map[string]any) int {
	tokens := 0
	for _, tool := range tools {
		data, err := json.Marshal(tool)
		if err != nil {
			continue
		}
		tokens += ToolOverhead + EstimateTokens(string(data))
	}
	return tokens
}

// FormatTokenCount formats a count for a one-line footer: 512, 12.4k, 128k,
// 1.2M.
func FormatTokenCount(value int) string {
	if value < 1000 {
		return strconv.Itoa(value)
	}
	thousands := float64(value) / 1000
	if thousands < 1000 {
		return formatScaled(thousands, "k")
	}
	return formatScaled(float64(value)/1000000, "M")
}

// FormatTokenPercent formats a share of the context window, precise while it
// is small and coarse once it is not.
func FormatTokenPercent(ratio float64) string {
	percent := ratio * 100
	if percent < 1 {
		return formatFixedHalfUp(percent, 2) + "%"
	}
	if percent < 10 {
		return formatFixedHalfUp(percent, 1) + "%"
	}
	return formatFixedHalfUp(percent, 0) + "%"
}

// formatScaled renders value with no trailing .0 and suffix attached.
func formatScaled(value float64, suffix string) string {
	decimals := 1
	if value >= 100 {
		decimals = 0
	}
	text := formatFixedHalfUp(value, decimals)
	if strings.HasSuffix(text, ".0") {
		text = strings.TrimSuffix(text, ".0")
	}
	return text + suffix
}

// formatScaledSpace renders value with no trailing .0 and a space before the
// unit, as attachment sizes do.
func formatScaledSpace(value float64, unit string) string {
	decimals := 1
	if value >= 100 {
		decimals = 0
	}
	text := formatFixedHalfUp(value, decimals)
	if strings.HasSuffix(text, ".0") {
		text = strings.TrimSuffix(text, ".0")
	}
	return text + " " + unit
}

// formatFixedHalfUp rounds half away from zero, matching Dart's
// toStringAsFixed for the values shown by the meters.
func formatFixedHalfUp(value float64, decimals int) string {
	scale := math.Pow10(decimals)
	rounded := math.Floor(value*scale+0.5) / scale
	return strconv.FormatFloat(rounded, 'f', decimals, 64)
}

func isDenseScript(r rune) bool {
	return (r >= 0x3000 && r <= 0x303F) || // CJK punctuation
		(r >= 0x3040 && r <= 0x30FF) || // kana
		(r >= 0x3400 && r <= 0x4DBF) || // CJK extension A
		(r >= 0x4E00 && r <= 0x9FFF) || // CJK unified ideographs
		(r >= 0xAC00 && r <= 0xD7AF) || // hangul syllables
		(r >= 0xF900 && r <= 0xFAFF) || // CJK compatibility ideographs
		(r >= 0xFF00 && r <= 0xFFEF) || // fullwidth forms
		(r >= 0x20000 && r <= 0x2FA1F) // CJK extensions B onwards
}

type contextWindowEntry struct {
	prefix string
	tokens int
}

// contextWindows mirrors AgentTokenCounter._contextWindows.
var contextWindows = []contextWindowEntry{
	// OpenAI
	{"gpt-4.1-mini", 1047576},
	{"gpt-4.1-nano", 1047576},
	{"gpt-4.1", 1047576},
	{"gpt-4o-mini", 128000},
	{"gpt-4o", 128000},
	{"gpt-4-turbo", 128000},
	{"gpt-4-32k", 32768},
	{"gpt-4", 8192},
	{"gpt-3.5-turbo", 16385},
	{"o4-mini", 200000},
	{"o3-mini", 200000},
	{"o3", 200000},
	{"o1-mini", 128000},
	{"o1", 200000},
	// Anthropic
	{"claude-3-5", 200000},
	{"claude-3-7", 200000},
	{"claude-sonnet-4", 200000},
	{"claude-opus-4", 200000},
	{"claude-haiku-4", 200000},
	// DeepSeek
	{"deepseek-reasoner", 65536},
	{"deepseek-chat", 65536},
	{"deepseek-r1", 65536},
	// Local builds
	{"llama3.2", 131072},
	{"llama3.1", 131072},
	{"qwen2.5-coder", 32768},
	{"qwen2.5", 32768},
	{"mistral", 32768},
	{"gemma2", 8192},
}

// ContextWindow returns the context window of model, and whether it is known.
// Provider-prefixed and tagged ids are reduced to their leaf model id first,
// and the longest matching prefix wins.
func ContextWindow(model string) (int, bool) {
	if model == "" {
		return 0, false
	}
	leaf := strings.ToLower(strings.TrimSpace(model))
	if index := strings.LastIndex(leaf, "/"); index >= 0 {
		leaf = leaf[index+1:]
	}
	if index := strings.Index(leaf, ":"); index >= 0 {
		leaf = leaf[:index]
	}
	leaf = strings.TrimSpace(leaf)
	if leaf == "" {
		return 0, false
	}
	best, matched := 0, 0
	for _, entry := range contextWindows {
		if len(entry.prefix) > matched && strings.HasPrefix(leaf, entry.prefix) {
			best = entry.tokens
			matched = len(entry.prefix)
		}
	}
	if matched == 0 {
		return 0, false
	}
	return best, true
}

// AgentTurnUsage is the Flutter name for one call's token report.
type AgentTurnUsage = Usage

// AgentContextMeter holds the numbers behind the context meter: what the next
// request will carry, the fullest request sent, and what the conversation has
// spent in total.
type AgentContextMeter struct {
	Tokens          int
	PeakTokens      int
	TotalTokens     int
	Runs            int
	EstimatedTotals bool
}

// IsEmpty reports whether there is anything worth showing.
func (m AgentContextMeter) IsEmpty() bool {
	return m.PeakTokens == 0 && m.TotalTokens == 0 && m.Tokens <= MessageOverhead
}

// WithTokens returns the meter with the next-request count replaced.
func (m AgentContextMeter) WithTokens(tokens int) AgentContextMeter {
	m.Tokens = tokens
	return m
}

// Record folds one finished call into the running totals. A reported usage
// replaces the estimate of the same call and stops counting that call as
// estimated.
func (m AgentContextMeter) Record(reported *Usage, estimateOfCall int) AgentContextMeter {
	prompt, spent := estimateOfCall, estimateOfCall
	estimated := true
	if reported != nil && !reported.Empty() {
		prompt = reported.PromptTokens
		spent = reported.TotalTokens
		if spent == 0 {
			spent = reported.PromptTokens + reported.CompletionTokens
		}
		estimated = false
	}
	m.Tokens = prompt
	if prompt > m.PeakTokens {
		m.PeakTokens = prompt
	}
	m.TotalTokens += spent
	m.Runs++
	if estimated {
		m.EstimatedTotals = true
	}
	return m
}
