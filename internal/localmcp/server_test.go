package localmcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type sseReader struct {
	r *bufio.Reader
}

func (s *sseReader) nextData() (string, error) {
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

func getStatus(t *testing.T, port int, path string) (int, statusResponse) {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	var body statusResponse
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
	}
	return resp.StatusCode, body
}

func openSSE(t *testing.T, port int) (*http.Response, *sseReader, string) {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/sse", port))
	if err != nil {
		t.Fatalf("GET /sse: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /sse status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("GET /sse content-type = %q", ct)
	}
	sessionID := resp.Header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("GET /sse missing Mcp-Session-Id")
	}
	reader := &sseReader{r: bufio.NewReader(resp.Body)}
	endpoint, err := reader.nextData()
	if err != nil {
		t.Fatalf("read endpoint event: %v", err)
	}
	if endpoint != "/message?sessionId="+sessionID {
		t.Fatalf("endpoint event = %q, session id = %q", endpoint, sessionID)
	}
	return resp, reader, sessionID
}

func postRaw(t *testing.T, port int, sessionID string, body []byte, viaHeader bool) *http.Response {
	t.Helper()
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/message", port)
	if sessionID != "" && !viaHeader {
		endpoint += "?sessionId=" + url.QueryEscape(sessionID)
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if viaHeader && sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /message: %v", err)
	}
	return resp
}

func TestHTTPServerStatusRoutes(t *testing.T) {
	srv := NewServer(0, echoExecutor())
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop(context.Background()) })
	port := srv.Port()
	if port == 0 {
		t.Fatal("server did not report a bound port")
	}
	for _, path := range []string{"/status", "/"} {
		code, body := getStatus(t, port, path)
		if code != http.StatusOK {
			t.Fatalf("GET %s status = %d", path, code)
		}
		if body.Name != "MaidKit" || body.Status != "running" {
			t.Fatalf("GET %s body = %+v", path, body)
		}
		if len(body.Tools) != 1 || body.Tools[0] != "echo" {
			t.Fatalf("GET %s tools = %v", path, body.Tools)
		}
	}
	if code, _ := getStatus(t, port, "/nope"); code != http.StatusNotFound {
		t.Fatalf("GET /nope status = %d", code)
	}
}

func TestHTTPServerSSEHandshakeAndTools(t *testing.T) {
	srv := NewServer(0, echoExecutor())
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop(context.Background()) })
	port := srv.Port()
	_, reader, sessionID := openSSE(t, port)

	post := func(msg map[string]any, session string, viaHeader bool) map[string]any {
		t.Helper()
		raw, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		resp := postRaw(t, port, session, raw, viaHeader)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusAccepted {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("POST status = %d body = %q", resp.StatusCode, body)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		data, err := reader.nextData()
		if err != nil {
			t.Fatalf("read SSE message: %v", err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(data), &out); err != nil {
			t.Fatalf("decode SSE data %q: %v", data, err)
		}
		return out
	}

	initialize := post(request(1, "initialize", map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test-agent", "version": "0"},
	}), sessionID, false)
	result := initialize["result"].(map[string]any)
	if result["protocolVersion"] != ProtocolVersion {
		t.Fatalf("initialize result = %+v", result)
	}

	// The Mcp-Session-Id header also routes a message to the session.
	ping := post(request(2, "ping", nil), sessionID, true)
	if _, ok := ping["result"].(map[string]any); !ok {
		t.Fatalf("ping response = %+v", ping)
	}

	// Without a session header or query the latest open session is used.
	pingLatest := post(request(3, "ping", nil), "", false)
	if pingLatest["id"] != float64(3) {
		t.Fatalf("latest-session ping = %+v", pingLatest)
	}

	tools := post(request(4, "tools/list", nil), sessionID, false)
	listed := tools["result"].(map[string]any)["tools"].([]any)
	if len(listed) != 1 || listed[0].(map[string]any)["name"] != "echo" {
		t.Fatalf("tools/list = %+v", tools)
	}

	const text = "跳板机 / 计算节点"
	call := post(request(5, "tools/call", map[string]any{
		"name":      "echo",
		"arguments": map[string]any{"text": text},
	}), sessionID, false)
	callResult := call["result"].(map[string]any)
	if callResult["isError"] != false {
		t.Fatalf("tools/call = %+v", callResult)
	}
	content := callResult["content"].([]any)[0].(map[string]any)
	if content["text"] != "echo: "+text {
		t.Fatalf("tools/call text = %q", content["text"])
	}
}

func TestHTTPServerMessageErrors(t *testing.T) {
	srv := NewServer(0, echoExecutor())
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop(context.Background()) })
	port := srv.Port()

	resp := postRaw(t, port, "", []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), false)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("POST without session status = %d", resp.StatusCode)
	}

	resp = postRaw(t, port, "missing", []byte(`{}`), false)
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("POST unknown session status = %d", resp.StatusCode)
	}

	_, _, sessionID := openSSE(t, port)
	for _, body := range [][]byte{[]byte(`{`), []byte(`[]`), []byte(`null`)} {
		resp := postRaw(t, port, sessionID, body, false)
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST body %q status = %d", body, resp.StatusCode)
		}
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestServerLifecycleStopAndRestart(t *testing.T) {
	port := freePort(t)
	srv := NewServer(port, echoExecutor())
	if srv.Running() {
		t.Fatal("new server should not be running")
	}
	if err := srv.Stop(context.Background()); err != nil {
		t.Fatalf("stop before start: %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	if !srv.Running() || srv.Port() != port {
		t.Fatalf("running=%v port=%d want %d", srv.Running(), srv.Port(), port)
	}
	if err := srv.Start(); err == nil {
		t.Fatal("double start should fail")
	}
	if code, _ := getStatus(t, port, "/status"); code != http.StatusOK {
		t.Fatalf("status after start = %d", code)
	}
	// An open SSE stream must not block graceful shutdown.
	_, _, _ = openSSE(t, port)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := srv.Stop(ctx); err != nil {
		cancel()
		t.Fatalf("stop: %v", err)
	}
	cancel()
	if srv.Running() {
		t.Fatal("server still running after stop")
	}
	if _, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/status", port)); err == nil {
		t.Fatal("status still reachable after stop")
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("restart: %v", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
	if err := srv.Stop(ctx); err != nil {
		t.Fatalf("stop after restart: %v", err)
	}
	cancel()
}

func TestServerPortInUseError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := NewServer(port, echoExecutor())
	err = srv.Start()
	if err == nil {
		_ = srv.Stop(context.Background())
		t.Fatal("start on occupied port should fail")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "already in use") {
		t.Fatalf("port-in-use error = %q", err)
	}
	if srv.Running() {
		t.Fatal("failed server should not report running")
	}
	_ = ln.Close()
	if err := srv.Start(); err != nil {
		t.Fatalf("start after freeing port: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := srv.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	cancel()
}
