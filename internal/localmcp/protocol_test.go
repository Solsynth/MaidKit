package localmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

type fakeCall struct {
	name        string
	arguments   map[string]any
	callerLabel string
}

type fakeExecutor struct {
	mu      sync.Mutex
	defs    []ToolDefinition
	calls   []fakeCall
	result  ToolResult
	err     error
	callErr error
}

func (f *fakeExecutor) ToolDefinitions() []ToolDefinition {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.defs
}

func (f *fakeExecutor) Call(ctx context.Context, name string, arguments map[string]any, callerLabel string) (ToolResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{name: name, arguments: arguments, callerLabel: callerLabel})
	result, err, callErr := f.result, f.err, f.callErr
	f.mu.Unlock()
	if err != nil {
		return ToolResult{}, err
	}
	if callErr != nil {
		return ToolResult{}, callErr
	}
	if name != "echo" {
		return ToolResult{}, ToolErrorf("Unknown tool: %s", name)
	}
	if text, ok := arguments["text"]; ok {
		return TextResult(fmt.Sprintf("echo: %v", text)), nil
	}
	return result, nil
}

func echoExecutor() *fakeExecutor {
	return &fakeExecutor{defs: []ToolDefinition{{
		Name:        "echo",
		Description: "Echoes the input text.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"text": map[string]any{"type": "string"}},
			"required":   []string{"text"},
		},
	}}}
}

func handleRaw(t *testing.T, handler *ProtocolHandler, raw []byte) map[string]any {
	t.Helper()
	out := handler.Handle(context.Background(), raw)
	if out == nil {
		return nil
	}
	var resp map[string]any
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("decode response %q: %v", out, err)
	}
	return resp
}

func handleMessage(t *testing.T, handler *ProtocolHandler, msg map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	return handleRaw(t, handler, raw)
}

func request(id any, method string, params any) map[string]any {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		msg["id"] = id
	}
	if params != nil {
		msg["params"] = params
	}
	return msg
}

func TestProtocolInitializePingAndNotifications(t *testing.T) {
	exec := echoExecutor()
	handler := NewProtocolHandler(exec)

	resp := handleMessage(t, handler, request(1, "initialize", map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test-agent", "version": "0"},
	}))
	if resp["id"] != float64(1) || resp["jsonrpc"] != "2.0" {
		t.Fatalf("initialize envelope = %+v", resp)
	}
	result := resp["result"].(map[string]any)
	if result["protocolVersion"] != ProtocolVersion || ProtocolVersion != "2025-06-18" {
		t.Fatalf("protocolVersion = %v", result["protocolVersion"])
	}
	caps := result["capabilities"].(map[string]any)
	tools := caps["tools"].(map[string]any)
	if tools["listChanged"] != false {
		t.Fatalf("capabilities.tools = %v", tools)
	}
	info := result["serverInfo"].(map[string]any)
	if info["name"] != "MaidKit" || info["version"] == "" {
		t.Fatalf("serverInfo = %v", info)
	}
	if handler.CallerLabel() != "test-agent 0" {
		t.Fatalf("caller label = %q", handler.CallerLabel())
	}

	ping := handleMessage(t, handler, request(2, "ping", nil))
	pingResult, ok := ping["result"].(map[string]any)
	if !ok || len(pingResult) != 0 {
		t.Fatalf("ping result = %+v", ping)
	}

	if out := handler.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); out != nil {
		t.Fatalf("notification answered with %s", out)
	}
	if out := handler.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)); out != nil {
		t.Fatalf("cancelled answered with %s", out)
	}
}

func TestProtocolToolsListAndCall(t *testing.T) {
	exec := echoExecutor()
	handler := NewProtocolHandler(exec)

	list := handleMessage(t, handler, request(3, "tools/list", nil))
	defs := list["result"].(map[string]any)["tools"].([]any)
	if len(defs) != 1 || defs[0].(map[string]any)["name"] != "echo" {
		t.Fatalf("tools/list = %+v", list)
	}

	handleMessage(t, handler, request(1, "initialize", map[string]any{
		"clientInfo": map[string]any{"name": "test-agent", "version": "2.1"},
	}))
	call := handleMessage(t, handler, request(4, "tools/call", map[string]any{
		"name":      "echo",
		"arguments": map[string]any{"text": "hi"},
	}))
	result := call["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("tools/call result = %+v", result)
	}
	content := result["content"].([]any)
	first := content[0].(map[string]any)
	if first["text"] != "echo: hi" {
		t.Fatalf("content = %+v", content)
	}
	if len(exec.calls) != 1 || exec.calls[0].name != "echo" || exec.calls[0].callerLabel != "test-agent 2.1" {
		t.Fatalf("executor calls = %+v", exec.calls)
	}
}

func TestProtocolCallErrors(t *testing.T) {
	handler := NewProtocolHandler(echoExecutor())

	missingName := handleMessage(t, handler, request(5, "tools/call", map[string]any{}))
	if errObj := missingName["error"].(map[string]any); errObj["code"] != float64(-32602) {
		t.Fatalf("missing name error = %+v", errObj)
	}

	unknownTool := handleMessage(t, handler, request(6, "tools/call", map[string]any{
		"name":      "nope",
		"arguments": map[string]any{},
	}))
	unknownResult := unknownTool["result"].(map[string]any)
	if unknownResult["isError"] != true {
		t.Fatalf("unknown tool result = %+v", unknownResult)
	}
	text := unknownResult["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "Unknown tool") {
		t.Fatalf("unknown tool text = %q", text)
	}

	internalExec := echoExecutor()
	internalExec.callErr = errors.New("boom")
	internalHandler := NewProtocolHandler(internalExec)
	internal := handleMessage(t, internalHandler, request(7, "tools/call", map[string]any{
		"name":      "echo",
		"arguments": map[string]any{"text": "hi"},
	}))
	errObj := internal["error"].(map[string]any)
	if errObj["code"] != float64(-32603) || !strings.Contains(errObj["message"].(string), "Internal error: boom") {
		t.Fatalf("internal error = %+v", errObj)
	}
}

func TestProtocolUnknownMethodAndInvalidRequests(t *testing.T) {
	handler := NewProtocolHandler(echoExecutor())

	unknown := handleMessage(t, handler, request(8, "bogus", nil))
	errObj := unknown["error"].(map[string]any)
	if errObj["code"] != float64(-32601) || !strings.Contains(errObj["message"].(string), "Method not found: bogus") {
		t.Fatalf("unknown method = %+v", errObj)
	}

	invalid := handleRaw(t, handler, []byte(`{"jsonrpc":"2.0","id":9}`))
	if errObj := invalid["error"].(map[string]any); errObj["code"] != float64(-32600) {
		t.Fatalf("missing method = %+v", invalid)
	}
	if out := handler.Handle(context.Background(), []byte(`{"jsonrpc":"2.0"}`)); out != nil {
		t.Fatalf("methodless notification answered with %s", out)
	}
	parse := handleRaw(t, handler, []byte(`{`))
	if errObj := parse["error"].(map[string]any); errObj["code"] != float64(-32700) {
		t.Fatalf("parse error = %+v", parse)
	}
}

func TestToolDefinitionsSurface(t *testing.T) {
	defs := ToolDefinitions()
	names := make([]string, len(defs))
	byName := map[string]ToolDefinition{}
	for i, def := range defs {
		names[i] = def.Name
		byName[def.Name] = def
		if def.Description == "" {
			t.Errorf("%s has no description", def.Name)
		}
		schema := def.InputSchema
		if schema["type"] != "object" {
			t.Errorf("%s schema type = %v", def.Name, schema["type"])
		}
		if _, ok := schema["properties"].(map[string]any); !ok {
			t.Errorf("%s schema properties = %T", def.Name, schema["properties"])
		}
	}
	want := []string{
		"list_servers", "get_server", "run_command", "read_file", "write_file", "delete_file",
		"list_snippets", "get_snippet", "create_snippet", "run_snippet",
		"list_skills", "get_skill", "get_review_mode", "set_review_mode",
	}
	if len(names) != len(want) {
		t.Fatalf("tool names = %v", names)
	}
	for i, name := range want {
		if names[i] != name {
			t.Fatalf("tool names = %v, want %v", names, want)
		}
	}
	runCommand := byName["run_command"]
	required := runCommand.InputSchema["required"].([]string)
	if len(required) != 2 || required[0] != "server_id" || required[1] != "command" {
		t.Fatalf("run_command required = %v", required)
	}
	props := runCommand.InputSchema["properties"].(map[string]any)
	if props["server_id"].(map[string]any)["type"] != "integer" {
		t.Fatalf("run_command server_id = %v", props["server_id"])
	}
	if DefaultPort != 8746 {
		t.Fatalf("DefaultPort = %d", DefaultPort)
	}
}
