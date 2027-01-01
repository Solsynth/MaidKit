package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func freeMCPTestPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

type testSSEReader struct {
	r *bufio.Reader
}

func (s *testSSEReader) nextData() (string, error) {
	var data strings.Builder
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			return "", err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if data.Len() > 0 {
				return data.String(), nil
			}
			continue
		}
		if strings.HasPrefix(line, "data: ") {
			data.WriteString(strings.TrimPrefix(line, "data: "))
		}
	}
}

func openAppMCPSession(t *testing.T, port int) (*testSSEReader, string) {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/sse", port))
	if err != nil {
		t.Fatalf("GET /sse: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /sse status = %d", resp.StatusCode)
	}
	sessionID := resp.Header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("GET /sse missing Mcp-Session-Id")
	}
	reader := &testSSEReader{r: bufio.NewReader(resp.Body)}
	endpoint, err := reader.nextData()
	if err != nil {
		t.Fatalf("read endpoint event: %v", err)
	}
	if endpoint != "/message?sessionId="+sessionID {
		t.Fatalf("endpoint event = %q", endpoint)
	}
	return reader, sessionID
}

func postAppMCPMessage(t *testing.T, port int, sessionID string, msg map[string]any, reader *testSSEReader) map[string]any {
	t.Helper()
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/message?sessionId=%s", port, url.QueryEscape(sessionID))
	resp, err := http.Post(endpoint, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("POST /message: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /message status = %d", resp.StatusCode)
	}
	data, err := reader.nextData()
	if err != nil {
		t.Fatalf("read SSE message: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(data), &out); err != nil {
		t.Fatalf("decode SSE message %q: %v", data, err)
	}
	return out
}

func toolCallResult(t *testing.T, response map[string]any) (string, bool) {
	t.Helper()
	result, ok := response["result"].(map[string]any)
	if !ok {
		t.Fatalf("response has no result: %+v", response)
	}
	isError, _ := result["isError"].(bool)
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("result has no content: %+v", result)
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	return text, isError
}

func TestLocalMCPServerSettingsLifecycleAndTools(t *testing.T) {
	application, tt := unlockedApp(t)
	t.Cleanup(func() { application.localMCP.close() })

	port := freeMCPTestPort(t)
	application.setIntSetting(settings.KeyLocalMCPPort, strconv.Itoa(port))

	cred := model.NewPasswordCredential("super-secret-pass")
	created, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "prod", Host: "10.0.0.9", Port: 22, Username: "root",
		Credential: &cred, ConnectionType: model.ConnectionSSH, Tags: []string{"ops"},
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	application.openAuxPage("settings")
	application.settingsTab.Set("agent")
	tt.Frame()
	if !tt.HasText("Local MCP server") || !tt.HasText("Enable local MCP server") {
		t.Fatalf("local MCP settings section missing: %q", tt.Texts())
	}
	if !tt.HasText("Stopped") {
		t.Fatalf("local MCP should start stopped: %q", tt.Texts())
	}
	noUntracked(t, tt)

	// Toggling the setting starts a reachable server and the settings page
	// shows its status and endpoints.
	application.setBoolSetting(settings.KeyLocalMCPEnabled, true)
	waitFor(t, tt, func() bool {
		return application.localMCP.state.Peek().Status == localMCPRunning
	}, "local MCP server running")
	tt.Frame()
	wantURL := fmt.Sprintf("http://127.0.0.1:%d/sse", port)
	if !tt.HasText("Running") || !tt.HasText(wantURL) {
		t.Fatalf("settings missing running status or %q: %q", wantURL, tt.Texts())
	}
	if !tt.HasText(fmt.Sprintf("http://127.0.0.1:%d/status", port)) {
		t.Fatalf("settings missing status URL: %q", tt.Texts())
	}
	noUntracked(t, tt)

	statusURL := fmt.Sprintf("http://127.0.0.1:%d/status", port)
	resp, err := http.Get(statusURL)
	if err != nil {
		t.Fatalf("GET /status: %v", err)
	}
	var status struct {
		Name   string   `json:"name"`
		Status string   `json:"status"`
		Tools  []string `json:"tools"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		resp.Body.Close()
		t.Fatalf("decode /status: %v", err)
	}
	resp.Body.Close()
	if status.Name != "MaidKit" || status.Status != "running" {
		t.Fatalf("/status = %+v", status)
	}
	hasListServers := false
	for _, tool := range status.Tools {
		if tool == "list_servers" || tool == "get_server" || tool == "run_command" {
			hasListServers = true
		}
	}
	if !hasListServers {
		t.Fatalf("/status tools = %v", status.Tools)
	}

	// MCP handshake and tools/call over HTTP+SSE against the real app
	// executor.
	reader, sessionID := openAppMCPSession(t, port)
	init := postAppMCPMessage(t, port, sessionID, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "app-test", "version": "1"},
		},
	}, reader)
	if init["result"] == nil {
		t.Fatalf("initialize = %+v", init)
	}

	list := postAppMCPMessage(t, port, sessionID, map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": "list_servers", "arguments": map[string]any{}},
	}, reader)
	listText, listError := toolCallResult(t, list)
	if listError {
		t.Fatalf("list_servers returned error: %s", listText)
	}
	if strings.Contains(listText, "super-secret-pass") || strings.Contains(listText, "password") {
		t.Fatalf("list_servers leaked secrets: %s", listText)
	}
	var servers []map[string]any
	if err := json.Unmarshal([]byte(listText), &servers); err != nil {
		t.Fatalf("decode list_servers %q: %v", listText, err)
	}
	if len(servers) != 1 || servers[0]["name"] != "prod" || servers[0]["id"] != float64(created.ID) {
		t.Fatalf("list_servers = %+v", servers)
	}

	detail := postAppMCPMessage(t, port, sessionID, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{
			"name":      "get_server",
			"arguments": map[string]any{"server_id": created.ID},
		},
	}, reader)
	detailText, detailError := toolCallResult(t, detail)
	if detailError {
		t.Fatalf("get_server returned error: %s", detailText)
	}
	if strings.Contains(detailText, "super-secret-pass") {
		t.Fatalf("get_server leaked password: %s", detailText)
	}
	var serverDetail map[string]any
	if err := json.Unmarshal([]byte(detailText), &serverDetail); err != nil {
		t.Fatalf("decode get_server %q: %v", detailText, err)
	}
	if serverDetail["name"] != "prod" || serverDetail["has_credential"] != true {
		t.Fatalf("get_server = %+v", serverDetail)
	}
	for _, key := range []string{"password", "secret", "encrypted_credential", "credential", "host_key_fingerprint"} {
		if _, ok := serverDetail[key]; ok {
			t.Fatalf("get_server exposed %q: %+v", key, serverDetail)
		}
	}

	// Default review mode is always ask; with no approval dialog in the Go
	// port the command must fail with a clear tool error and never dial.
	command := postAppMCPMessage(t, port, sessionID, map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]any{
			"name":      "run_command",
			"arguments": map[string]any{"server_id": created.ID, "command": "uptime"},
		},
	}, reader)
	commandText, commandError := toolCallResult(t, command)
	if !commandError || !strings.Contains(commandText, "Approval is unavailable in the native port") {
		t.Fatalf("run_command under always ask = %q isError=%v", commandText, commandError)
	}

	// Changing the port restarts the server on the new port. Invalid ports
	// stay in the field with an inline error and do not restart anything.
	port2 := freeMCPTestPort(t)
	for port2 == port {
		port2 = freeMCPTestPort(t)
	}
	application.localMCP.portInput.Set("80")
	application.applyLocalMCPPort()
	tt.Frame()
	if application.localMCP.portError.Peek() == "" ||
		!tt.HasText("Port must be a number between 1024 and 65535.") {
		t.Fatalf("invalid port error missing: %q", tt.Texts())
	}
	if application.localMCP.state.Peek().Port != port {
		t.Fatalf("invalid port changed server port: %+v", application.localMCP.state.Peek())
	}
	application.localMCP.portInput.Set(strconv.Itoa(port2))
	application.applyLocalMCPPort()
	waitFor(t, tt, func() bool {
		st := application.localMCP.state.Peek()
		return st.Status == localMCPRunning && st.Port == port2
	}, "local MCP server restarted on new port")
	tt.Frame()
	wantURL2 := fmt.Sprintf("http://127.0.0.1:%d/sse", port2)
	if !tt.HasText(wantURL2) {
		t.Fatalf("settings missing new port URL %q: %q", wantURL2, tt.Texts())
	}
	noUntracked(t, tt)
	if _, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/status", port2)); err != nil {
		t.Fatalf("new port status unreachable: %v", err)
	}
	if _, err := http.Get(statusURL); err == nil {
		t.Fatal("old port still reachable after port change")
	}
	statusURL = fmt.Sprintf("http://127.0.0.1:%d/status", port2)

	// Disabling the setting stops the server.
	application.setBoolSetting(settings.KeyLocalMCPEnabled, false)
	waitFor(t, tt, func() bool {
		return application.localMCP.state.Peek().Status == localMCPStopped
	}, "local MCP server stopped")
	tt.Frame()
	if !tt.HasText("Stopped") {
		t.Fatalf("settings missing stopped status: %q", tt.Texts())
	}
	if _, err := http.Get(statusURL); err == nil {
		t.Fatal("status still reachable after disabling local MCP server")
	}

	// Re-enable, then locking the vault stops it too.
	application.setBoolSetting(settings.KeyLocalMCPEnabled, true)
	waitFor(t, tt, func() bool {
		return application.localMCP.state.Peek().Status == localMCPRunning
	}, "local MCP server running again")
	application.Lock()
	waitFor(t, tt, func() bool {
		return application.localMCP.state.Peek().Status == localMCPWaiting
	}, "local MCP server stopped on lock")
	if application.unlocked.Peek() {
		t.Fatal("vault should be locked")
	}
	if _, err := http.Get(statusURL); err == nil {
		t.Fatal("status still reachable after locking the vault")
	}
	noUntracked(t, tt)
}

func TestLocalMCPPortInUseShownInSettings(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port

	application, tt := unlockedApp(t)
	t.Cleanup(func() { application.localMCP.close() })
	application.setIntSetting(settings.KeyLocalMCPPort, strconv.Itoa(port))
	application.openAuxPage("settings")
	application.settingsTab.Set("agent")
	tt.Frame()

	application.setBoolSetting(settings.KeyLocalMCPEnabled, true)
	waitFor(t, tt, func() bool {
		return application.localMCP.state.Peek().Status == localMCPFailed
	}, "local MCP bind failure")
	tt.Frame()
	if !tt.HasText("Failed") || !tt.HasText("already in use") {
		t.Fatalf("port-in-use error not shown in settings: %q", tt.Texts())
	}
	noUntracked(t, tt)

	application.setBoolSetting(settings.KeyLocalMCPEnabled, false)
	waitFor(t, tt, func() bool {
		return application.localMCP.state.Peek().Status == localMCPStopped
	}, "local MCP stopped after failure")
}
