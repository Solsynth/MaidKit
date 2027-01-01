package maidcafe

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestTerminalSessionURLAndToken(t *testing.T) {
	direct := TerminalTarget{BaseURL: "https://host.example/maidcafe/", Secret: "s3cret", User: "alice", Tmux: "work"}
	got, err := direct.SessionURL(120, 36)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"wss://host.example/maidcafe/api/v1/terminal?", "cols=120", "rows=36", "user=alice", "tmux=work"} {
		if !strings.Contains(got, want) {
			t.Errorf("url %q missing %q", got, want)
		}
	}
	relay := TerminalTarget{BaseURL: "https://mkc.solsynth.dev", DaemonID: "d-1", SessionID: "s-1", Ticket: "t-1"}
	got, err = relay.SessionURL(120, 36)
	if err != nil {
		t.Fatal(err)
	}
	if got != "wss://mkc.solsynth.dev/api/daemons/d-1/terminal" {
		t.Fatalf("relay url = %q", got)
	}
	if relay.Token() != TerminalToken("s-1.t-1") {
		t.Fatalf("relay token = %q", relay.Token())
	}
	if !strings.HasPrefix(TerminalToken("x"), "maidcafe.terminal.") {
		t.Fatalf("token prefix missing: %q", TerminalToken("x"))
	}
}

func TestClassifyHandshakeFailure(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   TerminalHandshakeFailure
	}{
		{401, "", HandshakeCredential},
		{403, `{"error":"terminal remote access disabled"}`, HandshakeRemote},
		{403, `{"error":"terminal user not allowed"}`, HandshakeUser},
		{403, `{"error":"terminal endpoint disabled"}`, HandshakeDisabled},
		{403, `Forbidden`, HandshakeOrigin},
		{429, "", HandshakeBusy},
		{501, "", HandshakeUnsupported},
		{500, "", HandshakeUnknown},
	}
	for _, tc := range cases {
		if got := ClassifyHandshakeFailure(tc.status, tc.body); got != tc.want {
			t.Errorf("status %d body %q = %q, want %q", tc.status, tc.body, got, tc.want)
		}
	}
}

func TestDialTerminalFrames(t *testing.T) {
	token := TerminalToken("s3cret")
	resizeCh := make(chan string, 4)
	inputCh := make(chan string, 4)
	upgrader := websocket.Upgrader{Subprotocols: []string{token}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/terminal" || r.URL.Query().Get("cols") != "120" || r.URL.Query().Get("rows") != "36" || r.URL.Query().Get("user") != "alice" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"hello","version":"v1"}`))
		_ = ws.WriteMessage(websocket.BinaryMessage, []byte("ready"))
		for {
			mt, data, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.TextMessage {
				resizeCh <- string(data)
				_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"exit","code":7,"reason":"done"}`))
			} else {
				inputCh <- string(data)
				_ = ws.WriteMessage(websocket.BinaryMessage, []byte("echo:"+string(data)))
			}
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	target := TerminalTarget{BaseURL: srv.URL, Secret: "s3cret", User: "alice"}
	conn, err := DialTerminal(ctx, target, 120, 36, "s3cret")
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	buf := make([]byte, 16)
	n, err := conn.Read(buf)
	if err != nil || string(buf[:n]) != "ready" {
		t.Fatalf("read = %q err=%v", string(buf[:n]), err)
	}
	if conn.Hello()["version"] != "v1" {
		t.Fatalf("hello = %+v", conn.Hello())
	}
	if _, err := conn.Write([]byte("ls\r")); err != nil {
		t.Fatal(err)
	}
	if got := <-inputCh; got != "ls\r" {
		t.Fatalf("server got input %q", got)
	}
	n, err = conn.Read(buf)
	if err != nil || string(buf[:n]) != "echo:ls\r" {
		t.Fatalf("echo = %q err=%v", string(buf[:n]), err)
	}
	if err := conn.Resize(100, 30); err != nil {
		t.Fatal(err)
	}
	var resize string
	select {
	case resize = <-resizeCh:
	case <-time.After(time.Second):
		t.Fatal("no resize frame")
	}
	if !strings.Contains(resize, `"cols":100`) || !strings.Contains(resize, `"rows":30`) {
		t.Fatalf("resize = %q", resize)
	}
	_, err = conn.Read(buf)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("expected EOF after exit frame, got %v", err)
	}
	if code, ok := conn.ExitCode(); !ok || code != 7 || conn.Reason() != "done" {
		t.Fatalf("exit code=%d ok=%v reason=%q", code, ok, conn.Reason())
	}
}

func TestDialTerminalDiagnosesRefusedHandshake(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer s3cret" {
			http.Error(w, "missing auth", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "terminal user not allowed"})
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := DialTerminal(ctx, TerminalTarget{BaseURL: srv.URL, Secret: "s3cret"}, 120, 36, "s3cret")
	var termErr *TerminalError
	if !errors.As(err, &termErr) || termErr.Failure != HandshakeUser {
		t.Fatalf("err = %#v", err)
	}
	if !strings.Contains(termErr.Message, "account") {
		t.Fatalf("message = %q", termErr.Message)
	}
}
