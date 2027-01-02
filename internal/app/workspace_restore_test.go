package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"maidkit/internal/model"
)

func TestWorkspaceSnapshotCapturesAndRestoresTerminalHistoryAndCwd(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	application.openLocalTerminal()
	tt.Frame()
	sess := application.sessionByID(application.activeSession.Peek())
	waitFor(t, tt, func() bool { return sess != nil && sess.ready.Peek() }, "local shell ready")
	tt.Advance(300 * time.Millisecond)

	// Give the terminal scrollback to capture and a reported working dir.
	sess.term.Feed([]byte("RESTORE-SCROLLBACK-MARK\r\n"))
	sess.dir = "/tmp/workspace-restore"
	tt.Frame()
	snap := application.captureWorkspaceSnapshot()
	var content *workspaceContentSnapshot
	for _, tab := range snap.Tabs {
		for _, pane := range tab.Panes {
			if pane != nil && pane.Kind == string(contentTerminal) {
				content = pane
			}
		}
	}
	if content == nil {
		t.Fatalf("terminal content missing from snapshot: %+v", snap.Tabs)
	}
	if content.Cwd != sess.currentDir() {
		t.Fatalf("captured cwd = %q, want %q", content.Cwd, sess.currentDir())
	}
	if !strings.Contains(content.History, "RESTORE-SCROLLBACK-MARK") {
		t.Fatalf("captured history missing marker: %q", content.History)
	}

	// Persist and restore into a fresh snapshot shaped like an older save.
	payload, err := json.Marshal(workspaceSnapshot{
		Version:       2,
		SelectedTabID: "restored-term",
		Tabs: []workspaceTabSnapshot{
			dashboardTabSnapshot(),
			{
				ID:            "restored-term",
				Layout:        layoutToJSON(layoutLeaf("main")),
				FocusedPaneID: "main",
				Panes: map[string]*workspaceContentSnapshot{
					"main": {
						ID: "main", Kind: string(contentTerminal), Local: true,
						Title: "Local shell", Cwd: "/tmp/workspace-restore",
						History: "RESTORED-CELL-MARK\r\n",
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := application.store.SaveWorkspaceSnapshot(application.ctx, string(payload)); err != nil {
		t.Fatal(err)
	}
	if !application.restoreWorkspace() {
		t.Fatal("restoreWorkspace returned false")
	}
	tt.Frame()
	var restored *session
	waitFor(t, tt, func() bool {
		for _, candidate := range application.sessions.Peek() {
			if candidate.restoreDir == "/tmp/workspace-restore" {
				restored = candidate
			}
		}
		return restored != nil && restored.ready.Peek()
	}, "restored local terminal")
	if !strings.Contains(restored.term.Text(), "RESTORED-CELL-MARK") {
		t.Fatalf("restored scrollback missing: %q", restored.term.Text())
	}
	// The seed is consumed so a reconnect never double-replays it.
	if restored.restoreHistory != "" {
		t.Fatalf("restore history not consumed")
	}
}

func TestWorkspaceSnapshotCompatiblyLoadsWithoutHistory(t *testing.T) {
	// A snapshot written before cwd/history existed still loads.
	payload := `{"version":2,"tabs":[{"id":"dashboard","layout":{"type":"leaf","paneId":"main"},` +
		`"focusedPaneId":"main","panes":{"main":{"kind":"dashboard"}}},` +
		`{"id":"legacy-term","layout":{"type":"leaf","paneId":"main"},"focusedPaneId":"main",` +
		`"panes":{"main":{"kind":"terminal","local":true,"title":"Local shell"}}}]}`
	snap, err := decodeWorkspaceSnapshot(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Tabs) != 2 {
		t.Fatalf("tabs = %+v", snap.Tabs)
	}
	term := snap.Tabs[1].Panes["main"]
	if term == nil || term.Cwd != "" || term.History != "" {
		t.Fatalf("legacy terminal pane = %+v", term)
	}
}

func TestWorkspaceMoveTabReordersAndPersists(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAuxPage("settings")
	application.openAuxPage("history")
	tt.Frame()
	tabs := application.workspaceTabs.Peek()
	if len(tabs) != 3 {
		t.Fatalf("tabs = %d", len(tabs))
	}
	if tabs[0].ID != "dashboard" || tabs[1].ID != "settings" || tabs[2].ID != "history" {
		t.Fatalf("initial order = %s,%s,%s", tabs[0].ID, tabs[1].ID, tabs[2].ID)
	}
	selected := application.workspaceSelected.Peek()

	// Moving a tab onto its own next slot is a no-op.
	application.workspaceMoveTab(1, 2)
	if got := application.workspaceTabs.Peek(); got[1].ID != "settings" {
		t.Fatalf("no-op move changed order: %s", got[1].ID)
	}
	// Moving the last tab before the first reorders the strip.
	application.workspaceMoveTab(2, 0)
	got := application.workspaceTabs.Peek()
	if got[0].ID != "history" || got[1].ID != "dashboard" || got[2].ID != "settings" {
		t.Fatalf("order after move = %s,%s,%s", got[0].ID, got[1].ID, got[2].ID)
	}
	if application.workspaceSelected.Peek() != selected {
		t.Fatalf("selected tab changed by reorder")
	}
	// The persisted snapshot keeps the new order.
	stored, err := application.store.LoadWorkspaceSnapshot(application.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var parsed workspaceSnapshot
	if err := json.Unmarshal([]byte(stored.Payload), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Tabs) != 3 || parsed.Tabs[0].ID != "history" || parsed.Tabs[2].ID != "settings" {
		t.Fatalf("saved order = %+v", parsed.Tabs)
	}

	// Dragging settings onto history moves settings ahead of it.
	application.workspaceMoveTabBefore("settings", "history")
	got = application.workspaceTabs.Peek()
	if got[0].ID != "settings" || got[1].ID != "history" || got[2].ID != "dashboard" {
		t.Fatalf("order after drag move = %s,%s,%s", got[0].ID, got[1].ID, got[2].ID)
	}
	// Out-of-range moves are ignored.
	application.workspaceMoveTab(-1, 0)
	application.workspaceMoveTab(0, 99)
	if len(application.workspaceTabs.Peek()) != 3 {
		t.Fatalf("out-of-range move changed tabs")
	}
}

func TestWorkspaceSwapPanesPersistsLayout(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAuxPage("settings")
	tt.Frame()
	tab := application.workspaceSelectedTab()
	application.workspaceSplitSelectedTab(axisHorizontal)
	tt.Frame()
	data := tab.dataPeek()
	if data == nil || len(data.Panes) != 2 {
		t.Fatalf("split panes = %+v", data)
	}
	order := data.Layout.paneIDs()
	first, second := order[0], order[1]
	application.workspaceSwapPanes(tab.ID, first, second)
	tt.Frame()
	swapped := tab.dataPeek().Layout.paneIDs()
	if swapped[0] != second || swapped[1] != first {
		t.Fatalf("pane order after swap = %v, want [%s %s]", swapped, second, first)
	}
	// The swap survives a snapshot round trip.
	snap := application.captureWorkspaceSnapshot()
	for _, spec := range snap.Tabs {
		if spec.ID == tab.ID {
			if got := layoutFromJSON(spec.Layout).paneIDs(); got[0] != second || got[1] != first {
				t.Fatalf("saved pane order = %v", got)
			}
			return
		}
	}
	t.Fatal("split tab missing from snapshot")
}

func TestRunningTasksDialogStopsUserForward(t *testing.T) {
	application, tt := unlockedApp(t)
	srv := addDetailTestServer(t, application)
	m := application.metricFor(srv.ID)
	m.forwards.Set([]portForwardItem{
		{ID: "fwd-1", BindAddr: "127.0.0.1:9000", TargetAddr: "127.0.0.1:5432",
			Kind: model.ForwardTCP, Label: "Local forward", Direction: model.ForwardLocal},
		{ID: "maidcafe-system", BindAddr: "127.0.0.1:8747", TargetAddr: "127.0.0.1:8747",
			Kind: model.ForwardTCP, Label: "MaidCafe daemon", Direction: model.ForwardLocal, System: true},
	})
	application.tasksOpen.Set(true)
	tt.Frame()
	if !tt.HasText("127.0.0.1:9000 → 127.0.0.1:5432") {
		t.Fatalf("active forward row missing: %q", tt.Texts())
	}
	if !tt.HasText("Stop forward") {
		t.Fatalf("stop action missing: %q", tt.Texts())
	}
	if err := tt.Click("Stop forward"); err != nil {
		t.Fatalf("click stop forward: %v", err)
	}
	tt.Frame()
	remaining := m.forwards.Peek()
	if len(remaining) != 1 || remaining[0].ID != "maidcafe-system" {
		t.Fatalf("forwards after stop = %+v", remaining)
	}
	// The managed MaidCafe row has no stop action of its own.
	if tt.HasText("Stop forward") {
		t.Fatalf("system forward should not offer stop: %q", tt.Texts())
	}
}
