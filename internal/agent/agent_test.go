package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStreamChatParsesSSEAndToolCalls(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		frames := []string{
			`{"choices":[{"delta":{"content":"Checking "}}]}`,
			`{"choices":[{"delta":{"content":"server."}}]}`,
			`{"choices":[{"delta":{"reasoning_content":"thinking"}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"run_command","arguments":"{\"server_id\":1,"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"command\":\"uptime\"}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			`{"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`,
		}
		for _, frame := range frames {
			fmt.Fprintf(w, "data: %s\n\n", frame)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	client := NewClient()
	var emitted []string
	result, err := client.StreamChat(context.Background(), Config{
		APIKey: "secret-key", BaseURL: server.URL, Model: "test-model",
	}, []map[string]any{{"role": "user", "content": "hi"}},
		[]map[string]any{{"type": "function"}},
		"medium",
		func(text string) { emitted = append(emitted, text) })
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer secret-key" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if gotBody["model"] != "test-model" || gotBody["stream"] != true || gotBody["reasoning_effort"] != "medium" {
		t.Fatalf("body = %+v", gotBody)
	}
	if result.Text != "Checking server." || result.Reasoning != "thinking" {
		t.Fatalf("text=%q reasoning=%q", result.Text, result.Reasoning)
	}
	if len(result.ToolCalls) != 1 || result.ToolCalls[0].ID != "call_1" ||
		result.ToolCalls[0].Function.Name != "run_command" ||
		result.ToolCalls[0].Function.Arguments != `{"server_id":1,"command":"uptime"}` {
		t.Fatalf("tool calls = %+v", result.ToolCalls)
	}
	if result.Usage == nil || result.Usage.TotalTokens != 15 || result.FinishReason != "tool_calls" {
		t.Fatalf("usage=%+v finish=%q", result.Usage, result.FinishReason)
	}
	if len(emitted) == 0 || emitted[len(emitted)-1] != "Checking server." {
		t.Fatalf("emitted = %v", emitted)
	}
}

func TestStreamChatPlainCompletionAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/err/") {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"bad key"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"plain reply","reasoning_content":"r"}}]}`)
	}))
	defer server.Close()
	client := NewClient()
	result, err := client.StreamChat(context.Background(), Config{BaseURL: server.URL, Model: "m"},
		[]map[string]any{{"role": "user", "content": "hi"}}, nil, "", nil)
	if err != nil || result.Text != "plain reply" || result.Reasoning != "r" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	_, err = client.StreamChat(context.Background(), Config{BaseURL: server.URL + "/err", Model: "m"},
		nil, nil, "", nil)
	if err == nil || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("error = %v", err)
	}
}

func TestFetchModelsAndEndpoints(t *testing.T) {
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		fmt.Fprint(w, `{"data":[{"id":"zeta"},{"id":"alpha"},{"id":"alpha"}]}`)
	}))
	defer server.Close()
	models, err := NewClient().FetchModels(context.Background(), server.URL+"/v1/", "k")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/models" || gotAuth != "Bearer k" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if len(models) != 2 || models[0] != "alpha" || models[1] != "zeta" {
		t.Fatalf("models = %v", models)
	}
	if _, err := Endpoint("not a url", "/chat/completions"); err == nil {
		t.Fatal("expected error for invalid base URL")
	}
}

func TestRequestAndContinueTurns(t *testing.T) {
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		requests = append(requests, body)
		w.Header().Set("Content-Type", "text/event-stream")
		if len(requests) == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Let me look.\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"type\":\"function\",\"function\":{\"name\":\"run_command\",\"arguments\":\"{\\\"server_id\\\":7,\\\"command\\\":\\\"uptime\\\",\\\"safe_to_run\\\":false}\"}}]}}]}\n\n")
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"}}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	service := &Service{
		Config:              Config{APIKey: "k", BaseURL: server.URL, Model: "m"},
		Client:              NewClient(),
		Personality:         "Be brief.",
		UILanguage:          "en",
		HideServerAddresses: true,
		ReasoningEffort:     "low",
	}
	options := ContextOptions{
		Servers:  []ServerTarget{{ID: 7, Name: "prod", Host: "10.0.0.7", Username: "root"}},
		Snippets: []SnippetTarget{{ID: 3, Name: "disk"}},
		Skills:   []SkillTarget{{ID: 1, Name: "Ops", Description: "runbooks"}},
	}
	history := []map[string]any{{"role": "user", "content": "check the server"}}
	turn, err := service.Request(context.Background(), options, "check the server", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if turn.Proposal == nil || turn.Proposal.Kind != ActionCommand || turn.Text != "Let me look." {
		t.Fatalf("turn = %+v", turn)
	}
	if id, ok := turn.Proposal.ServerID(); !ok || id != 7 || turn.Proposal.SafeToRun() {
		t.Fatalf("proposal args = %+v", turn.Proposal.Arguments)
	}
	// System prompt redacts the host because hide_server_addresses is on.
	first := requests[0]
	messages := first["messages"].([]any)
	system := messages[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "7: prod (root)") || strings.Contains(system, "10.0.0.7") {
		t.Fatalf("system prompt leaked address or missed server: %q", system)
	}
	if !strings.Contains(system, "Be brief.") || !strings.Contains(system, "#1: Ops — runbooks") {
		t.Fatalf("system prompt missing personality or skill: %q", system)
	}
	tools := first["tools"].([]any)
	if len(tools) != 7 { // six built-ins + get_skill
		t.Fatalf("tools = %d", len(tools))
	}

	// Continuation replays only the approved call with its result.
	next, err := service.ContinueAfterExecution(context.Background(), options, history,
		turn.Proposal, "up 3 days", nil)
	if err != nil {
		t.Fatal(err)
	}
	if next.Text != "Done." || next.Proposal != nil {
		t.Fatalf("next = %+v", next)
	}
	second := requests[1]["messages"].([]any)
	if len(second) != 4 {
		t.Fatalf("continuation messages = %d", len(second))
	}
	assistant := second[2].(map[string]any)
	calls := assistant["tool_calls"].([]any)
	if len(calls) != 1 || calls[0].(map[string]any)["id"] != "c1" {
		t.Fatalf("assistant message = %+v", assistant)
	}
	toolMsg := second[3].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "c1" || toolMsg["content"] != "up 3 days" {
		t.Fatalf("tool message = %+v", toolMsg)
	}
}

func TestMCPServer(t *testing.T) {
	client, err := LaunchMCP(os.Args[0], []string{"-test.run=TestMCPHelperProcess"}, map[string]string{"GO_WANT_MCP_HELPER": "1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tools, err := client.ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" || tools[0].Description != "Echo text" {
		t.Fatalf("tools = %+v", tools)
	}
	result, err := client.CallTool(ctx, "echo", map[string]any{"text": "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || result.Text() != "echo: hello" {
		t.Fatalf("result = %+v text=%q", result, result.Text())
	}
}

// TestMCPHelperProcess is a fake MCP server used through the test binary.
func TestMCPHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_MCP_HELPER") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var message map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &message); err != nil {
			continue
		}
		method, _ := message["method"].(string)
		id, hasID := message["id"]
		if !hasID {
			continue // notification
		}
		var result any
		switch method {
		case "initialize":
			result = map[string]any{"protocolVersion": MCPProtocolVersion, "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{
				"name": "echo", "description": "Echo text",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
			}}}
		case "tools/call":
			params, _ := message["params"].(map[string]any)
			args, _ := params["arguments"].(map[string]any)
			text, _ := args["text"].(string)
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "echo: " + text}}}
		default:
			result = map[string]any{}
		}
		response, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
		fmt.Println(string(response))
	}
	os.Exit(0)
}

func TestConversationStoreFormatAndEviction(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "agent_conversations")
	store := NewConversationStore(dir)
	now := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	store.Now = func() time.Time { return now }
	first := int64(4)
	id, err := store.Save(ConversationDraft{
		Title: "Disk check",
		Messages: []ConversationMessage{
			{Role: "user", Text: "check /var"},
			{Role: "assistant", Text: "All good."},
		},
		ProviderID: &first,
	}, 0)
	if err != nil || id != 1 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("lines = %q", string(raw))
	}
	var header map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &header); err != nil {
		t.Fatal(err)
	}
	if header["title"] != "Disk check" || header["providerId"] != float64(4) ||
		header["createdAt"] != "2027-01-02T03:04:05Z" || header["modelId"] != nil {
		t.Fatalf("header = %+v", header)
	}
	loaded, err := store.Load(1)
	if err != nil || loaded == nil || len(loaded.Messages) != 2 || loaded.Messages[1].Text != "All good." {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
	// A save to an existing id keeps its createdAt and updates updatedAt.
	now = now.Add(time.Hour)
	if _, err := store.Save(ConversationDraft{Title: "Disk check", Messages: loaded.Messages}, 1); err != nil {
		t.Fatal(err)
	}
	loaded, _ = store.Load(1)
	if !loaded.CreatedAt.Equal(time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)) || !loaded.UpdatedAt.Equal(now) {
		t.Fatalf("timestamps = %v -> %v", loaded.CreatedAt, loaded.UpdatedAt)
	}
	// Eviction keeps the newest MaxConversations entries.
	for i := range MaxConversations + 2 {
		now = now.Add(time.Minute)
		if _, err := store.Save(ConversationDraft{Title: fmt.Sprintf("chat %d", i)}, 0); err != nil {
			t.Fatal(err)
		}
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != MaxConversations {
		t.Fatalf("list = %d", len(list))
	}
	if list[0].Title != fmt.Sprintf("chat %d", MaxConversations+1) {
		t.Fatalf("newest = %+v", list[0])
	}
	if _, err := os.Stat(filepath.Join(dir, "1.jsonl")); !os.IsNotExist(err) {
		t.Fatal("oldest conversation was not evicted")
	}
}

func TestSecretRedactorRoundTrip(t *testing.T) {
	redactor := NewSecretRedactor()
	input := "Authorization: Bearer abcdefghijklmnopqrstuvwx\npassword = hunter2secret\nkey: sk-proj-abcdefghijklmnopqrstuvwxyz\n-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\nBBBB\n-----END OPENSSH PRIVATE KEY-----"
	redacted := redactor.Redact(input)
	for _, secret := range []string{"abcdefghijklmnopqrstuvwx", "hunter2secret", "sk-proj-abcdefghijklmnopqrstuvwxyz", "AAAA\nBBBB"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("secret %q survived redaction: %q", secret, redacted)
		}
	}
	if !strings.Contains(redacted, "MAIDKIT_SECRET_1") {
		t.Fatalf("no placeholder: %q", redacted)
	}
	if restored := redactor.Restore(redacted); restored != input {
		t.Fatalf("restore = %q", restored)
	}
	// Streaming holds back trailing partial placeholders.
	partial := "value MAIDKIT_SECR"
	if got := redactor.RestoreStreamingText(partial); got != "value " {
		t.Fatalf("streaming = %q", got)
	}
	// JSON arguments stay valid when restored.
	args := `{"content":"` + strings.ReplaceAll(redacted, "\n", `\n`) + `"}`
	restoredArgs := redactor.RestoreJSONArguments(args)
	var decoded map[string]any
	if err := json.Unmarshal([]byte(restoredArgs), &decoded); err != nil {
		t.Fatalf("restored args invalid: %v", err)
	}
	if !strings.Contains(decoded["content"].(string), "hunter2secret") {
		t.Fatalf("restored content = %q", decoded["content"])
	}
}

func TestLimitOutputAndSettleTerminalOutput(t *testing.T) {
	long := strings.Repeat("x", MaxResultChars+100)
	if got := LimitOutput(long); !strings.HasSuffix(got, "[output truncated]") || len(got) != MaxResultChars+len("\n[output truncated]") {
		t.Fatalf("limit length = %d", len(got))
	}
	settled := SettleTerminalOutput("\x1b[31mprogress 10%\rprogress 100%\x1b[0m\r\nsecond\r\n")
	if settled != "progress 100%\nsecond\n" {
		t.Fatalf("settled = %q", settled)
	}
}
