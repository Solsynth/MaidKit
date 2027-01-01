package app

import (
	"encoding/json"
	"testing"

	"maidkit/internal/model"
)

func TestSaveWorkspaceSnapshotV2(t *testing.T) {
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
	if parsed.Version != 2 || len(parsed.Tabs) != 2 {
		t.Fatalf("snapshot = %+v", parsed)
	}
	if parsed.SelectedTabID == "" || parsed.SelectedTabID == "dashboard" {
		t.Fatalf("selectedTabId = %q", parsed.SelectedTabID)
	}
	var termTab *workspaceTabSnapshot
	for i := range parsed.Tabs {
		if parsed.Tabs[i].ID != "dashboard" {
			termTab = &parsed.Tabs[i]
		}
	}
	if termTab == nil {
		t.Fatalf("terminal tab missing: %+v", parsed.Tabs)
	}
	if termTab.FocusedPaneID == "" {
		t.Fatalf("focusedPaneId missing: %+v", termTab)
	}
	got := termTab.Panes[termTab.FocusedPaneID]
	if got == nil || got.Kind != string(contentTerminal) || got.ServerID == nil || *got.ServerID != srvID || got.Title != "prod" {
		t.Fatalf("terminal content snapshot = %+v", got)
	}
	if termTab.Layout == nil || termTab.Layout.Type != "leaf" {
		t.Fatalf("layout = %+v", termTab.Layout)
	}

	// Closing the last terminal leaves only the dashboard floor.
	application.closeSession("session-1")
	snap, err = application.store.LoadWorkspaceSnapshot(application.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var empty workspaceSnapshot
	if err := json.Unmarshal([]byte(snap.Payload), &empty); err != nil {
		t.Fatal(err)
	}
	if len(empty.Tabs) != 1 || empty.Tabs[0].ID != "dashboard" {
		t.Fatalf("snapshot after close = %+v", empty)
	}
	if workspaceSnapshotHasContent(&empty) {
		t.Fatal("dashboard-only snapshot should have no restorable content")
	}
}

func TestWorkspaceSnapshotLegacyV1Migration(t *testing.T) {
	payload := `{"version":1,"sessions":[` +
		`{"local":true,"title":"Local shell"},` +
		`{"serverId":7,"title":"prod","tmux":"mk-build"}` +
		`],"activeSession":"session-1"}`
	snap, err := decodeWorkspaceSnapshot(payload)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Version != 2 {
		t.Fatalf("version = %d", snap.Version)
	}
	if len(snap.Tabs) != 3 {
		t.Fatalf("tabs = %+v", snap.Tabs)
	}
	if snap.Tabs[0].ID != "dashboard" {
		t.Fatalf("dashboard floor missing: %+v", snap.Tabs)
	}
	if snap.Tabs[1].Panes["main"] == nil || !snap.Tabs[1].Panes["main"].Local ||
		snap.Tabs[1].Panes["main"].Kind != string(contentTerminal) {
		t.Fatalf("local legacy tab = %+v", snap.Tabs[1])
	}
	term := snap.Tabs[2].Panes["main"]
	if term == nil || term.ServerID == nil || *term.ServerID != 7 || term.Tmux != "mk-build" {
		t.Fatalf("server legacy tab = %+v", term)
	}
	if snap.SelectedTabID != snap.Tabs[2].ID {
		t.Fatalf("selectedTabId = %q", snap.SelectedTabID)
	}
}

func TestWorkspaceSnapshotRoundTripSplit(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAuxPage("settings")
	tt.Frame()
	tab := application.workspaceSelectedTab()
	if tab == nil || tab.ID != "settings" {
		t.Fatalf("selected tab = %+v", tab)
	}
	application.workspaceSplitSelectedTab(axisVertical)
	tt.Frame()
	data := tab.dataPeek()
	if data == nil || len(data.Panes) != 2 || data.Layout == nil || !data.Layout.isSplit() {
		t.Fatalf("split tab = %+v", data)
	}
	// The new pane starts empty: splitting never clones content.
	focused := data.Panes[tab.focusedPaneID()]
	if focused == nil || focused.Content != nil {
		t.Fatalf("new pane should be empty: %+v", focused)
	}
	application.workspaceMountKind(tab.ID, tab.focusedPaneID(), contentSnippets)
	tt.Frame()

	snap := application.captureWorkspaceSnapshot()
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeWorkspaceSnapshot(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Version != 2 || decoded.SelectedTabID != "settings" {
		t.Fatalf("decoded header = %+v", decoded)
	}
	var found *workspaceTabSnapshot
	for i := range decoded.Tabs {
		if decoded.Tabs[i].ID == "settings" {
			found = &decoded.Tabs[i]
		}
	}
	if found == nil || found.Layout == nil || found.Layout.Type != "split" || found.Layout.Axis != string(axisVertical) {
		t.Fatalf("decoded split = %+v", found)
	}
	if found.Layout.Ratio < 0.15 || found.Layout.Ratio > 0.85 {
		t.Fatalf("ratio not clamped: %v", found.Layout.Ratio)
	}
	var kinds []string
	for _, pane := range found.Panes {
		if pane != nil {
			kinds = append(kinds, pane.Kind)
		}
	}
	if len(kinds) != 2 {
		t.Fatalf("decoded panes = %+v", found.Panes)
	}
}

func TestRestoreWorkspaceDropsVanishedServerContent(t *testing.T) {
	application, tt := unlockedApp(t)
	payload, err := json.Marshal(workspaceSnapshot{
		Version:       2,
		SelectedTabID: "detail-99",
		Tabs: []workspaceTabSnapshot{
			dashboardTabSnapshot(),
			{
				ID:            "detail-99",
				Layout:        layoutToJSON(layoutSplit("s1", axisHorizontal, 0.5, layoutLeaf("a"), layoutLeaf("b"))),
				FocusedPaneID: "a",
				Panes: map[string]*workspaceContentSnapshot{
					"a": {Kind: string(contentServerDetail), ServerID: int64Ptr(99)},
					"b": {Kind: string(contentSettings)},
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
		t.Fatal("restore should keep non-terminal workspace tabs")
	}
	tt.Frame()
	tab := application.workspaceTabByID("detail-99")
	if tab == nil {
		t.Fatal("detail tab not restored")
	}
	data := tab.dataPeek()
	if data == nil || len(data.Panes) != 2 {
		t.Fatalf("restored panes = %+v", data)
	}
	if data.Panes["a"].Content != nil {
		t.Fatalf("vanished server pane should be empty: %+v", data.Panes["a"].Content)
	}
	if b := data.Panes["b"].Content; b == nil || b.Kind != contentSettings {
		t.Fatalf("settings pane = %+v", b)
	}
	if application.workspaceSelectedTab() == nil || application.workspaceSelectedTab().ID != "detail-99" {
		t.Fatalf("selected tab = %+v", application.workspaceSelectedTab())
	}
	// The empty pane offers the launcher.
	if !tt.HasText("What goes in this pane?") {
		t.Fatalf("launcher missing on restored empty pane: %q", tt.Texts())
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

func int64Ptr(v int64) *int64 { return &v }
