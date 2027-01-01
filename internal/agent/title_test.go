package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSanitizeGeneratedTitle(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"  Title: **Fix Nginx SSL**  ", "Fix Nginx SSL"},
		{"「修复 Nginx 证书配置。」", "修复 Nginx 证书配置"},
		{"<\u200bthink>Need a concise title<\u200b/think>\n\"Update Database Credentials.\"", "Update Database Credentials"},
		{"# Fix nginx   config!", "Fix nginx config"},
		{"Rotate MAIDKIT_SECRET_1 in production", ""},
		{"<\u200bthink>only thinking<\u200b/think>", ""},
		{"   ", ""},
		{strings.Repeat("a", 60), strings.Repeat("a", 48) + "…"},
	}
	for _, tc := range cases {
		if got := SanitizeGeneratedTitle(tc.raw); got != tc.want {
			t.Errorf("SanitizeGeneratedTitle(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestGenerateConversationTitleRequestAndSanitize(t *testing.T) {
	var gotBody map[string]any
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"<\u200bthink>thinking<\u200b/think>\nTitle: \"Update Database Credentials.\""}}]}`))
	}))
	defer server.Close()
	redactor := NewSecretRedactor()
	service := &Service{
		Config:     Config{APIKey: "test-key", BaseURL: server.URL, Model: "test-model"},
		Client:     NewClient(),
		UILanguage: "zh-CN", HideServerAddresses: true, Secrets: redactor,
	}
	userPrompt := "Please update DB_PASSWORD=SuperSecretPass99 in /etc/app.env " + strings.Repeat("x", 700)
	title := service.GenerateConversationTitle(context.Background(), userPrompt,
		"I will update /etc/app.env for you.", []string{"app.env", "shot.png"})
	if title != "Update Database Credentials" {
		t.Fatalf("title = %q", title)
	}
	if gotAuth != "Bearer test-key" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotBody["stream"] != false || gotBody["temperature"] != 0.2 || gotBody["max_tokens"] != float64(48) {
		t.Fatalf("body = %+v", gotBody)
	}
	if _, ok := gotBody["tools"]; ok {
		t.Fatal("title request should not carry tools")
	}
	if _, ok := gotBody["reasoning_effort"]; ok {
		t.Fatal("title request should not carry reasoning_effort")
	}
	outbound, _ := json.Marshal(gotBody)
	if strings.Contains(string(outbound), "SuperSecretPass99") {
		t.Fatal("title request leaked the secret")
	}
	if !strings.Contains(string(outbound), "MAIDKIT_SECRET_1") {
		t.Fatal("title request did not carry the redaction placeholder")
	}
	messages, _ := gotBody["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("messages = %+v", messages)
	}
	system := messages[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "zh-CN") ||
		!strings.Contains(system, "Never include IP addresses, hostnames, or ports.") ||
		!strings.Contains(system, "Never include placeholders like MAIDKIT_SECRET_1 or any credentials.") {
		t.Fatalf("system prompt = %q", system)
	}
	excerpt := messages[1].(map[string]any)["content"].(string)
	if !strings.Contains(excerpt, "User: ") || !strings.Contains(excerpt, "Attachments: app.env, shot.png") ||
		!strings.Contains(excerpt, "Assistant: I will update /etc/app.env for you.") {
		t.Fatalf("excerpt = %q", excerpt)
	}
	if len([]rune(excerpt)) > 1400 {
		t.Fatalf("excerpt was not truncated: %d runes", len([]rune(excerpt)))
	}
}

func TestGenerateConversationTitleFailureReturnsEmpty(t *testing.T) {
	service := &Service{Config: Config{BaseURL: "http://127.0.0.1:0", Model: "m"}, Client: NewClient()}
	if got := service.GenerateConversationTitle(context.Background(), "", "", nil); got != "" {
		t.Fatalf("empty excerpt title = %q", got)
	}
	if got := service.GenerateConversationTitle(context.Background(), "hi", "", nil); got != "" {
		t.Fatalf("unreachable provider title = %q", got)
	}
}
