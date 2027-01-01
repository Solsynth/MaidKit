package app

import (
	"testing"
	"time"

	"src.solsynth.dev/islandui/iuf/ui"
)

func TestLocalTerminalSessionAndCommandHistory(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	application.page.Set("terminal")
	tt.Frame()
	if err := tt.Click("Local shell"); err != nil {
		t.Fatalf("click Local shell: %v", err)
	}
	tt.Frame()
	sessions := application.sessions.Peek()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d", len(sessions))
	}
	sess := sessions[0]
	if !sess.Local || sess.term == nil || !sess.ready.Peek() {
		t.Fatalf("local session not ready: %+v", sess)
	}
	tt.Advance(200 * time.Millisecond)
	noUntracked(t, tt)

	// The terminal view has focus; typing a command and Enter should record
	// it through the plugin's OnCommand hook.
	tt.Type("echo maidkit-history")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(200 * time.Millisecond)
	commands := application.commands.Peek()
	if len(commands) == 0 || commands[0].Command != "echo maidkit-history" {
		t.Fatalf("command history = %+v", commands)
	}

	// Find bar opens and searches without errors.
	if err := tt.Click("Find in terminal"); err != nil {
		t.Fatalf("click find: %v", err)
	}
	tt.Frame()
	if !sess.findOpen.Peek() {
		t.Fatal("find bar did not open")
	}
	sess.findQuery.Set("maidkit-history")
	application.runSessionSearch(sess)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Close find"); err != nil {
		t.Fatalf("click close find: %v", err)
	}
	tt.Frame()
	if sess.findOpen.Peek() {
		t.Fatal("find bar did not close")
	}

	// Closing the tab shuts the terminal down.
	application.closeSession(sess.ID)
	tt.Frame()
	if len(application.sessions.Peek()) != 0 {
		t.Fatalf("sessions after close = %d", len(application.sessions.Peek()))
	}
}
