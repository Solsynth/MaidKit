package app

import (
	"encoding/json"
	"testing"

	"maidkit/internal/model"
)

func TestSaveWorkspaceSnapshot(t *testing.T) {
	application, tt := unlockedApp(t)
	srvID := int64(42)
	sess := newSession("session-1", "prod")
	sess.Local = false
	sess.ServerID = &srvID
	application.addSession(sess)
	tt.Frame()

	snap, err := application.store.LoadWorkspaceSnapshot(application.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var parsed workspaceSnapshot
	if err := json.Unmarshal([]byte(snap.Payload), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Version != 1 || len(parsed.Sessions) != 1 || parsed.Active != "session-1" {
		t.Fatalf("snapshot = %+v", parsed)
	}
	got := parsed.Sessions[0]
	if got.Local || got.ServerID == nil || *got.ServerID != srvID || got.Title != "prod" {
		t.Fatalf("session snapshot = %+v", got)
	}
	// Closing the tab saves an empty workspace.
	application.closeSession("session-1")
	snap, err = application.store.LoadWorkspaceSnapshot(application.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var empty workspaceSnapshot
	if err := json.Unmarshal([]byte(snap.Payload), &empty); err != nil {
		t.Fatal(err)
	}
	if len(empty.Sessions) != 0 {
		t.Fatalf("snapshot after close = %+v", empty)
	}
}

func TestReconnectOnlyPreviouslyConnected(t *testing.T) {
	application, _ := unlockedApp(t)
	// Model list helper check: only servers with a LastConnectedAt qualify.
	servers := []model.Server{
		{ID: 1, ConnectionType: model.ConnectionSSH, LastConnectedAt: nil},
	}
	// No sessions should be opened for never-connected servers.
	application.reconnectPreviouslyConnected(servers)
	if len(application.sessions.Peek()) != 0 {
		t.Fatalf("sessions = %d", len(application.sessions.Peek()))
	}
}
