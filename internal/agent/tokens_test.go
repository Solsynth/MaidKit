package agent

import (
	"encoding/json"
	"testing"
)

func TestTokenCounterFormatting(t *testing.T) {
	cases := map[int]string{
		0: "0", 512: "512", 999: "999", 1000: "1k", 12430: "12.4k",
		57500: "57.5k", 128000: "128k", 999499: "999k", 1000000: "1M", 1240000: "1.2M",
	}
	for value, want := range cases {
		if got := FormatTokenCount(value); got != want {
			t.Errorf("FormatTokenCount(%d) = %q, want %q", value, got, want)
		}
	}
	percentCases := map[float64]string{
		0.0001: "0.01%", 0.0425: "4.3%", 0.5: "50%", 1: "100%",
	}
	for ratio, want := range percentCases {
		if got := FormatTokenPercent(ratio); got != want {
			t.Errorf("FormatTokenPercent(%v) = %q, want %q", ratio, got, want)
		}
	}
}

func TestTokenCounterEstimate(t *testing.T) {
	if EstimateTokens("") != 0 {
		t.Fatal("empty text should count zero")
	}
	if got := EstimateTokens("abcd"); got != 1 {
		t.Fatalf("abcd = %d, want 1", got)
	}
	if got := EstimateTokens("abcde"); got != 2 {
		t.Fatalf("abcde = %d, want 2", got)
	}
	if got := EstimateTokens("你好世界"); got != 4 {
		t.Fatalf("CJK = %d, want 4", got)
	}
	if got := EstimateTokens("こんにちは"); got != 5 {
		t.Fatalf("kana = %d, want 5", got)
	}
	if got := EstimateTokens("안녕하세요"); got != 5 {
		t.Fatalf("hangul = %d, want 5", got)
	}
	if got := EstimateTokens("abcd你"); got != 2 {
		t.Fatalf("mixed = %d, want 2", got)
	}
}

func TestTokenCounterMessageAndTools(t *testing.T) {
	if got := EstimateMessageTokens(map[string]any{"role": "user", "content": ""}); got != MessageOverhead {
		t.Fatalf("empty message = %d, want %d", got, MessageOverhead)
	}
	multimodal := map[string]any{
		"role": "user",
		"content": []map[string]any{
			{"type": "text", "text": "abcd"},
			{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}},
		},
	}
	if got := EstimateMessageTokens(multimodal); got != MessageOverhead+1 {
		t.Fatalf("multimodal = %d, want %d", got, MessageOverhead+1)
	}
	withCall := map[string]any{
		"role": "assistant",
		"tool_calls": []map[string]any{{
			"id": "call_1",
			"function": map[string]any{
				"name": "run_command", "arguments": `{"command":"ls"}`,
			},
		}},
	}
	if got := EstimateMessageTokens(withCall); got <= MessageOverhead {
		t.Fatalf("tool call message = %d, want > %d", got, MessageOverhead)
	}
	tools := []map[string]any{{"type": "function", "function": map[string]any{"name": "run_command"}}}
	if got := EstimateTools(tools); got <= ToolOverhead {
		t.Fatalf("tools = %d, want > %d", got, ToolOverhead)
	}
	if got := EstimateMessages([]map[string]any{{"role": "user", "content": "abcd"}}); got != MessageOverhead+1 {
		t.Fatalf("messages = %d", got)
	}
}

func TestContextWindow(t *testing.T) {
	cases := []struct {
		model string
		want  int
		ok    bool
	}{
		{"gpt-4o-mini", 128000, true},
		{"gpt-4o", 128000, true},
		{"gpt-4-0613", 8192, true},
		{"openai/gpt-4o", 128000, true},
		{"llama3.2:latest", 131072, true},
		{"gpt-4.1-mini", 1047576, true},
		{"", 0, false},
		{"deepseek-v4-pro", 0, false},
		{"my-local-model", 0, false},
	}
	for _, tc := range cases {
		got, ok := ContextWindow(tc.model)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ContextWindow(%q) = (%d,%v), want (%d,%v)", tc.model, got, ok, tc.want, tc.ok)
		}
	}
}

func TestAgentContextMeter(t *testing.T) {
	var empty AgentContextMeter
	if !empty.IsEmpty() {
		t.Fatal("empty meter should be empty")
	}
	if !empty.WithTokens(MessageOverhead).IsEmpty() {
		t.Fatal("message overhead alone should stay quiet")
	}
	if empty.WithTokens(MessageOverhead + 1).IsEmpty() {
		t.Fatal("a draft with substance should show")
	}
	meter := AgentContextMeter{}.Record(&Usage{PromptTokens: 900, CompletionTokens: 100, TotalTokens: 1000}, 42)
	if meter.Tokens != 900 || meter.PeakTokens != 900 || meter.TotalTokens != 1000 ||
		meter.Runs != 1 || meter.EstimatedTotals {
		t.Fatalf("reported meter = %+v", meter)
	}
	estimated := AgentContextMeter{}.Record(nil, 700)
	if estimated.Tokens != 700 || estimated.TotalTokens != 700 || !estimated.EstimatedTotals {
		t.Fatalf("estimated meter = %+v", estimated)
	}
	mixed := AgentContextMeter{}.
		Record(nil, 700).
		Record(&Usage{PromptTokens: 500, CompletionTokens: 50, TotalTokens: 550}, 500).
		Record(nil, 1200)
	if mixed.PeakTokens != 1200 || mixed.TotalTokens != 700+550+1200 ||
		mixed.Runs != 3 || !mixed.EstimatedTotals {
		t.Fatalf("mixed meter = %+v", mixed)
	}
}

func TestUsageJSONAliases(t *testing.T) {
	usage := UsageFromJSON(map[string]any{
		"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15,
	})
	if usage == nil || usage.TotalTokens != 15 {
		t.Fatalf("OpenAI usage = %+v", usage)
	}
	chat := UsageFromJSON(map[string]any{"input_tokens": 10, "output_tokens": 5})
	if chat == nil || chat.PromptTokens != 10 || chat.CompletionTokens != 5 || chat.TotalTokens != 15 {
		t.Fatalf("chat usage = %+v", chat)
	}
	if UsageFromJSON(nil) != nil || UsageFromJSON("nope") != nil || UsageFromJSON(map[string]any{}) != nil {
		t.Fatal("empty usage bags should be nil")
	}
	if UsageFromJSON(map[string]any{"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}) != nil {
		t.Fatal("zero usage bag should be nil")
	}
	var direct Usage
	if err := json.Unmarshal([]byte(`{"input_tokens":7,"output_tokens":3}`), &direct); err != nil {
		t.Fatal(err)
	}
	if direct.PromptTokens != 7 || direct.CompletionTokens != 3 || direct.TotalTokens != 10 {
		t.Fatalf("direct unmarshal = %+v", direct)
	}
}
