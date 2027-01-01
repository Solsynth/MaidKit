package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
)

func TestMaidCafeTerminalSessionOverWebSocket(t *testing.T) {
	token := maidcafe.TerminalToken("s3cret")
	var gotCols, gotRows, gotSubprotocol string
	upgrader := websocket.Upgrader{Subprotocols: []string{token}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/terminal" {
			http.NotFound(w, r)
			return
		}
		gotCols = r.URL.Query().Get("cols")
		gotRows = r.URL.Query().Get("rows")
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		gotSubprotocol = ws.Subprotocol()
		_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"hello","version":"v1"}`))
		_ = ws.WriteMessage(websocket.BinaryMessage, []byte("daemon-banner\r\n"))
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srvRow, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "daemon-box", Host: "127.0.0.1", Port: 8747, Username: "daemon",
		ConnectionType:         model.ConnectionMaidCafe,
		MaidCafeTerminalURL:    srv.URL,
		MaidCafeTerminalSecret: "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	application.connectServer(srvRow)
	tt.Frame()
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.ready.Peek()
	}, "maidcafe terminal ready")
	sess := application.sessionByID(application.activeSession.Peek())
	if sess == nil || sess.daemonConn == nil {
		t.Fatalf("daemon session = %+v", sess)
	}
	if gotCols != "120" || gotRows != "36" {
		t.Fatalf("geometry = %sx%s", gotCols, gotRows)
	}
	if gotSubprotocol != token {
		t.Fatalf("subprotocol = %q, want %q", gotSubprotocol, token)
	}
	waitFor(t, tt, func() bool {
		return sess.term != nil && strings.Contains(sess.term.Text(), "daemon-banner")
	}, "daemon output")
	application.closeSession(sess.ID)
	tt.Frame()
	if len(application.sessions.Peek()) != 0 {
		t.Fatalf("sessions after close = %d", len(application.sessions.Peek()))
	}
}

func TestMaidCafeTerminalMissingEndpointFailsCleanly(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srvRow, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "daemon-box", Host: "127.0.0.1", Port: 8747, Username: "daemon",
		ConnectionType: model.ConnectionMaidCafe,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = ctx
	application.connectServer(srvRow)
	tt.Frame()
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.status.Peek() == "failed"
	}, "maidcafe failure")
	if !tt.HasText("Could not open the terminal") {
		t.Fatalf("failure text missing: %q", tt.Texts())
	}
}
