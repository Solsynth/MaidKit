package app

import (
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/ui"
)

func TestWorkspaceNewTabShortcutAndLauncher(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()

	// Cmd/Ctrl+T opens one empty workspace tab showing the pane launcher.
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	if got := len(application.workspaceTabs.Peek()); got != 2 {
		t.Fatalf("tabs after new-tab shortcut = %d", got)
	}
	tab := application.workspaceSelectedTab()
	if tab == nil || tab.ID == "dashboard" {
		t.Fatalf("new tab not selected: %+v", tab)
	}
	if data := tab.dataPeek(); data == nil || len(data.Panes) != 1 || data.Panes[tab.focusedPaneID()].Content != nil {
		t.Fatalf("new tab pane should be empty: %+v", data)
	}
	if !tt.HasText("What goes in this pane?") {
		t.Fatalf("launcher missing: %q", tt.Texts())
	}
	if !tt.HasText("Local shell") || !tt.HasText("Settings") {
		t.Fatalf("launcher entries missing: %q", tt.Texts())
	}

	// Search narrows the list; Enter runs the highlighted row.
	if err := tt.Focus("Search actions"); err != nil {
		t.Fatalf("focus launcher search: %v", err)
	}
	launcher := application.paneLauncherFor(tab.ID, tab.focusedPaneID())
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if launcher.highlight.Peek() != 1 {
		t.Fatalf("arrow down highlight = %d", launcher.highlight.Peek())
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if launcher.highlight.Peek() != 0 {
		t.Fatalf("arrow up highlight = %d", launcher.highlight.Peek())
	}
	tt.Type("sett")
	tt.Frame()
	if !tt.HasText("Settings") || tt.HasText("Local shell") {
		t.Fatalf("launcher search did not narrow: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	pane := tab.dataPeek().Panes[tab.focusedPaneID()]
	if pane == nil || pane.Content == nil || pane.Content.Kind != contentSettings {
		t.Fatalf("launcher did not mount settings: %+v", pane)
	}
	if !tt.HasText("Appearance") {
		t.Fatalf("settings page missing after launcher pick: %q", tt.Texts())
	}

	// Option/Alt chords belong to the input method and never open tabs.
	before := len(application.workspaceTabs.Peek())
	tt.Key(ui.Alt|ui.Cmd, ui.KeyT)
	tt.Frame()
	if got := len(application.workspaceTabs.Peek()); got != before {
		t.Fatalf("Alt chord opened a tab: %d -> %d", before, got)
	}
}

func TestWorkspaceLauncherMountsLocalShellInPane(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	tab := application.workspaceSelectedTab()
	if err := tt.Click("Local shell"); err != nil {
		t.Fatalf("click Local shell: %v", err)
	}
	tt.Frame()
	if len(application.workspaceTabs.Peek()) != 2 {
		t.Fatalf("terminal should mount in the existing tab, tabs = %d", len(application.workspaceTabs.Peek()))
	}
	if len(application.sessions.Peek()) != 1 {
		t.Fatalf("sessions = %d", len(application.sessions.Peek()))
	}
	pane := tab.dataPeek().Panes[tab.focusedPaneID()]
	if pane == nil || pane.Content == nil || pane.Content.Kind != contentTerminal || pane.Content.SessionID == "" {
		t.Fatalf("terminal pane = %+v", pane)
	}
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.ready.Peek()
	}, "local terminal ready")
}

func TestWorkspaceSplitShortcutsAndPaneControls(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()

	// The dashboard floor cannot split.
	if err := tt.Click("Dashboard"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	if data := application.workspaceTabByID("dashboard").dataPeek(); len(data.Panes) != 1 {
		t.Fatalf("dashboard split: %+v", data)
	}

	application.openAuxPage("settings")
	tt.Frame()
	tab := application.workspaceSelectedTab()
	if tab == nil || tab.ID != "settings" {
		t.Fatalf("selected tab = %+v", tab)
	}

	// Cmd/Ctrl+D splits the focused pane right and focuses the new empty pane.
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	data := tab.dataPeek()
	if len(data.Panes) != 2 || data.Layout == nil || data.Layout.axis != axisHorizontal {
		t.Fatalf("split data = %+v", data)
	}
	if focused := data.Panes[tab.focusedPaneID()]; focused == nil || focused.Content != nil {
		t.Fatalf("new pane should be empty: %+v", focused)
	}
	if !tt.HasText("What goes in this pane?") || !tt.HasText("2 panes") {
		t.Fatalf("split UI missing: %q", tt.Texts())
	}

	// Ctrl+D is the shell's end-of-input on macOS and must not split.
	tt.Key(ui.Ctrl, ui.KeyD)
	tt.Frame()
	if len(tab.dataPeek().Panes) != 2 {
		t.Fatalf("Ctrl+D split on macOS: %+v", tab.dataPeek())
	}

	// Shift+Cmd/Ctrl+D splits the focused pane below it.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	tt.Frame()
	data = tab.dataPeek()
	if len(data.Panes) != 3 {
		t.Fatalf("vertical split panes = %d", len(data.Panes))
	}
	if countAxisSplits(data.Layout, axisVertical) != 1 {
		t.Fatalf("expected a vertical split: %+v", data.Layout)
	}

	// Cmd/Ctrl+W closes only the focused pane; the tab stays.
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if len(tab.dataPeek().Panes) != 2 {
		t.Fatalf("close pane panes = %d", len(tab.dataPeek().Panes))
	}

	// Fill the focused empty pane with snippets, then swap the two panes.
	if err := tt.Click("Snippets"); err != nil {
		t.Fatalf("launcher Snippets: %v", err)
	}
	tt.Frame()
	data = tab.dataPeek()
	if len(data.Panes) != 2 || data.Panes[tab.focusedPaneID()].Content == nil ||
		data.Panes[tab.focusedPaneID()].Content.Kind != contentSnippets {
		t.Fatalf("launcher click did not mount snippets: %+v focused=%s", data.Panes, tab.focusedPaneID())
	}
	orderBefore := tab.paneOrder()
	if err := tt.Click("Swap pane"); err != nil {
		t.Fatalf("swap pane: %v", err)
	}
	tt.Frame()
	orderAfter := tab.paneOrder()
	if len(orderAfter) != 2 || orderAfter[0] != orderBefore[1] || orderAfter[1] != orderBefore[0] {
		t.Fatalf("swap did not reorder slots: before=%v after=%v", orderBefore, orderAfter)
	}
	fresh := tab.dataPeek()
	// The panes keep their content when their slots move.
	if fresh.Panes[orderAfter[0]].Content == nil || fresh.Panes[orderAfter[0]].Content.Kind != contentSnippets {
		t.Fatalf("snippets pane lost after swap: %+v", fresh.Panes[orderAfter[0]])
	}

	// Header Close pane closes that pane's viewport, leaving the other.
	if err := tt.Click("Close pane"); err != nil {
		t.Fatalf("close pane button: %v", err)
	}
	tt.Frame()
	if len(tab.dataPeek().Panes) != 1 {
		t.Fatalf("after close pane panes = %d", len(tab.dataPeek().Panes))
	}
	if tt.HasText("Pane handle") {
		t.Fatalf("single pane should not keep split chrome: %q", tt.Texts())
	}

	// Closing the tab's last pane closes the tab itself, back to the floor.
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if application.workspaceTabByID("settings") != nil {
		t.Fatal("closing last pane should close its tab")
	}
	if application.workspaceSelected.Peek() != "dashboard" {
		t.Fatalf("selected after last close = %q", application.workspaceSelected.Peek())
	}
}

func countAxisSplits(node *layoutNode, axis splitAxis) int {
	if node == nil || node.leaf {
		return 0
	}
	count := 0
	if node.axis == axis {
		count++
	}
	return count + countAxisSplits(node.first, axis) + countAxisSplits(node.second, axis)
}

func TestWorkspacePaneHeaderMiddleClickCloses(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	application.openAuxPage("settings")
	tt.Frame()
	application.workspaceSplitSelectedTab(axisHorizontal)
	tt.Frame()
	tab := application.workspaceSelectedTab()
	if len(tab.dataPeek().Panes) != 2 {
		t.Fatalf("split failed: %+v", tab.dataPeek())
	}
	rect, ok := tt.Find("Pane handle")
	if !ok {
		t.Fatal("pane handle missing")
	}
	point := rect.Center()
	tt.PressButton(point, 2, 1)
	tt.ReleaseButton(point, 2)
	tt.Frame()
	if len(tab.dataPeek().Panes) != 1 {
		t.Fatalf("middle click did not close pane: %d", len(tab.dataPeek().Panes))
	}
}

func TestWorkspaceShortcutsFromFocusedTerminal(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()

	application.openAuxPage("settings")
	tt.Frame()
	application.openAuxPage("history")
	tt.Frame()
	application.openLocalTerminal()
	tt.Frame()
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.ready.Peek()
	}, "local terminal ready")
	tabs := application.workspaceTabs.Peek()
	if len(tabs) != 4 {
		t.Fatalf("workspace tabs = %d", len(tabs))
	}
	terminalTab := application.workspaceSelectedTab()
	if terminalTab == nil || terminalTab.ID == "dashboard" || !terminalTab.hasTerminal() {
		t.Fatalf("terminal tab = %+v", terminalTab)
	}

	// Cmd/Ctrl+D splits from the focused terminal instead of reaching the shell.
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Frame()
	if len(terminalTab.dataPeek().Panes) != 2 {
		t.Fatalf("terminal split panes = %d", len(terminalTab.dataPeek().Panes))
	}
	// The empty split pane is focused, so Cmd/Ctrl+W removes it, not the shell.
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if len(terminalTab.dataPeek().Panes) != 1 || len(application.sessions.Peek()) != 1 {
		t.Fatalf("after closing empty split: panes=%d sessions=%d",
			len(terminalTab.dataPeek().Panes), len(application.sessions.Peek()))
	}

	// Ctrl+Tab wraps from the last tab to the first, and back.
	tt.Key(ui.Ctrl, ui.KeyTab)
	tt.Frame()
	if application.workspaceSelected.Peek() != "dashboard" {
		t.Fatalf("Ctrl+Tab selected = %q", application.workspaceSelected.Peek())
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	tt.Frame()
	if application.workspaceSelected.Peek() != terminalTab.ID {
		t.Fatalf("Ctrl+Shift+Tab selected = %q", application.workspaceSelected.Peek())
	}
	// Returning to a kept-alive terminal tab gives its shell the keyboard.
	tt.Type("echo workspace-focus")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(200 * time.Millisecond)
	foundFocusCommand := false
	for _, entry := range application.commands.Peek() {
		if entry.Command == "echo workspace-focus" {
			foundFocusCommand = true
			break
		}
	}
	if !foundFocusCommand {
		t.Fatalf("terminal did not regain keyboard after tab switch: commands=%+v", application.commands.Peek())
	}

	// Cmd/Ctrl+1..9 selects a tab by bar position; past the end is a no-op.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if application.workspaceSelected.Peek() != "dashboard" {
		t.Fatalf("Cmd+1 selected = %q", application.workspaceSelected.Peek())
	}
	tt.Key(ui.Cmd, ui.Key4)
	tt.Frame()
	if application.workspaceSelected.Peek() != terminalTab.ID {
		t.Fatalf("Cmd+4 selected = %q", application.workspaceSelected.Peek())
	}
	tt.Key(ui.Cmd, ui.Key9)
	tt.Frame()
	if application.workspaceSelected.Peek() != terminalTab.ID {
		t.Fatalf("Cmd+9 should be a no-op, selected = %q", application.workspaceSelected.Peek())
	}
}

func TestWorkspaceRestoreV2LayoutAndSelection(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	payload, err := json.Marshal(workspaceSnapshot{
		Version:       2,
		SelectedTabID: "split-1",
		Tabs: []workspaceTabSnapshot{
			dashboardTabSnapshot(),
			{
				ID:            "split-1",
				Layout:        layoutToJSON(layoutSplit("split-node", axisHorizontal, 0.6, layoutLeaf("p1"), layoutLeaf("p2"))),
				FocusedPaneID: "p2",
				Panes: map[string]*workspaceContentSnapshot{
					"p1": {Kind: string(contentSettings)},
					"p2": nil,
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
	if application.workspaceSelected.Peek() != "split-1" {
		t.Fatalf("selected = %q", application.workspaceSelected.Peek())
	}
	tab := application.workspaceTabByID("split-1")
	if tab == nil {
		t.Fatal("split tab missing")
	}
	data := tab.dataPeek()
	if data == nil || data.Layout == nil || data.Layout.axis != axisHorizontal || data.Layout.ratio != 0.6 {
		t.Fatalf("restored layout = %+v", data)
	}
	if tab.focusedPaneID() != "p2" {
		t.Fatalf("focused pane = %q", tab.focusedPaneID())
	}
	if a := data.Panes["p1"]; a == nil || a.Content == nil || a.Content.Kind != contentSettings {
		t.Fatalf("settings pane = %+v", a)
	}
	if b := data.Panes["p2"]; b == nil || b.Content != nil {
		t.Fatalf("empty pane = %+v", b)
	}
	if !tt.HasText("2 panes") || !tt.HasText("Appearance") || !tt.HasText("What goes in this pane?") {
		t.Fatalf("restored split UI missing: %q", tt.Texts())
	}
}

func TestWorkspaceLegacyV1RestoreOpensLocalTerminal(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	legacy := `{"version":1,"sessions":[{"local":true,"title":"Local shell"}],"activeSession":"old-session-id"}`
	if err := application.store.SaveWorkspaceSnapshot(application.ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if !application.restoreWorkspace() {
		t.Fatal("legacy restore returned false")
	}
	tt.Frame()
	if len(application.sessions.Peek()) != 1 {
		t.Fatalf("sessions after legacy restore = %d", len(application.sessions.Peek()))
	}
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.ready.Peek()
	}, "restored local terminal ready")
	tab := application.workspaceTabByID("legacy-session-1")
	if tab == nil {
		t.Fatalf("legacy tab missing: %+v", application.workspaceTabs.Peek())
	}
	if application.workspaceSelected.Peek() != "legacy-session-1" {
		t.Fatalf("selected = %q", application.workspaceSelected.Peek())
	}
	content := tab.dataPeek().Panes["main"].Content
	if content == nil || content.Kind != contentTerminal || !content.Local || content.SessionID == "" {
		t.Fatalf("restored terminal content = %+v", content)
	}
	// The restored workspace is saved back in version 2.
	stored, err := application.store.LoadWorkspaceSnapshot(application.ctx)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := decodeWorkspaceSnapshot(stored.Payload)
	if err != nil || parsed.Version != 2 || len(parsed.Tabs) != 2 {
		t.Fatalf("post-restore snapshot = %+v, err = %v", parsed, err)
	}
}

func TestWorkspaceRestoreOfferV2AndDismiss(t *testing.T) {
	application, tt := unlockedApp(t)
	payload, err := json.Marshal(workspaceSnapshot{
		Version:       2,
		SelectedTabID: "settings",
		Tabs: []workspaceTabSnapshot{
			dashboardTabSnapshot(),
			{
				ID:            "settings",
				Layout:        layoutToJSON(layoutLeaf("main")),
				FocusedPaneID: "main",
				Panes:         map[string]*workspaceContentSnapshot{"main": {Kind: string(contentSettings)}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := application.store.SaveWorkspaceSnapshot(application.ctx, string(payload)); err != nil {
		t.Fatal(err)
	}
	application.resetWorkspace()
	application.notices.Set(nil)
	application.refreshRestoreOffer()
	if application.restoreOffer.Peek() <= 0 {
		t.Fatal("restore offer should be available")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Restore last workspace") {
		t.Fatalf("restore card missing: %q", tt.Texts())
	}

	// Dismissing hides the offer and remembers the snapshot timestamp.
	if err := tt.Click("Dismiss"); err != nil {
		t.Fatalf("dismiss restore card: %v", err)
	}
	tt.Frame()
	if application.restoreOffer.Peek() != 0 || application.prefs.DismissedSnapshotAt() == 0 {
		t.Fatalf("dismissed offer=%d pref=%d", application.restoreOffer.Peek(), application.prefs.DismissedSnapshotAt())
	}
	application.refreshRestoreOffer()
	if application.restoreOffer.Peek() != 0 {
		t.Fatal("dismissed snapshot offered again")
	}

	// Clearing the dismissal offers it again, and restoring selects the tab.
	if err := application.prefs.SetDismissedSnapshotAt(nil); err != nil {
		t.Fatal(err)
	}
	application.refreshRestoreOffer()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Restore last workspace"); err != nil {
		t.Fatalf("restore last workspace: %v", err)
	}
	tt.Frame()
	if application.workspaceSelected.Peek() != "settings" {
		t.Fatalf("selected after restore = %q", application.workspaceSelected.Peek())
	}
}

func TestRestoreWorkspaceReopensSerialTerminalInSplitPane(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	cfg := model.DefaultSerialConfig()
	cfg.Device = "/dev/tty.fake"
	cfg.BaudRate = 9600
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "console", Host: cfg.Device, ConnectionType: model.ConnectionSerial,
		Serial: &cfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	appSide, termSide := net.Pipe()
	defer termSide.Close()
	closed := false
	application.serialOpener = func(model.SerialConfig) (io.ReadWriteCloser, error) {
		return &trackedPipe{Conn: appSide, onClose: func() { closed = true }}, nil
	}
	payload, err := json.Marshal(workspaceSnapshot{
		Version:       2,
		SelectedTabID: "serial-tab",
		Tabs: []workspaceTabSnapshot{
			dashboardTabSnapshot(),
			{
				ID:            "serial-tab",
				Layout:        layoutToJSON(layoutSplit("s1", axisVertical, 0.4, layoutLeaf("p1"), layoutLeaf("p2"))),
				FocusedPaneID: "p1",
				Panes: map[string]*workspaceContentSnapshot{
					"p1": {Kind: string(contentTerminal), ServerID: int64Ptr(srv.ID), Title: "console"},
					"p2": {Kind: string(contentSettings)},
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
		t.Fatal("restore returned false")
	}
	tt.Frame()
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.ready.Peek()
	}, "restored serial terminal ready")
	tab := application.workspaceTabByID("serial-tab")
	if tab == nil {
		t.Fatal("serial tab missing")
	}
	data := tab.dataPeek()
	if len(data.Panes) != 2 || data.Layout == nil || data.Layout.axis != axisVertical || data.Layout.ratio != 0.4 {
		t.Fatalf("restored split = %+v", data)
	}
	p1 := data.Panes["p1"].Content
	if p1 == nil || p1.Kind != contentTerminal || p1.SessionID == "" {
		t.Fatalf("restored terminal pane = %+v", p1)
	}
	sess := application.sessionByID(p1.SessionID)
	if sess == nil || sess.ServerID == nil || *sess.ServerID != srv.ID || sess.serial == nil {
		t.Fatalf("restored serial session = %+v", sess)
	}
	if p2 := data.Panes["p2"].Content; p2 == nil || p2.Kind != contentSettings {
		t.Fatalf("restored settings pane = %+v", p2)
	}
	application.closeSession(sess.ID)
	tt.Frame()
	if !closed {
		t.Fatal("closing restored serial session did not close its port")
	}
}

func TestWorkspaceSplitRatioDragPersists(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	application.openAuxPage("settings")
	tt.Frame()
	application.workspaceSplitSelectedTab(axisHorizontal)
	tt.Frame()
	tab := application.workspaceSelectedTab()
	if tab == nil || !tab.dataPeek().Layout.isSplit() {
		t.Fatalf("split missing: %+v", tab)
	}
	splitID := tab.dataPeek().Layout.splitID
	before, ok := layoutSplitRatio(tab.dataPeek().Layout, splitID)
	if !ok {
		t.Fatal("split id missing")
	}
	rect, ok := tt.Find("Resize panes")
	if !ok {
		t.Fatal("divider missing")
	}
	center := rect.Center()
	tt.Drag(center, ui.Point{X: center.X + 120, Y: center.Y})
	tt.Frame()
	after, ok := layoutSplitRatio(tab.dataPeek().Layout, splitID)
	if !ok || after <= before {
		t.Fatalf("drag did not move divider: before=%v after=%v", before, after)
	}
	if after < 0.15 || after > 0.85 {
		t.Fatalf("ratio out of clamp range: %v", after)
	}
	// The resized ratio is what the saved snapshot carries.
	snap := application.captureWorkspaceSnapshot()
	var savedRatio float64
	for _, tabSnap := range snap.Tabs {
		if tabSnap.ID == tab.ID && tabSnap.Layout != nil && tabSnap.Layout.Ratio != 0 {
			savedRatio = tabSnap.Layout.Ratio
		}
	}
	if savedRatio != after {
		t.Fatalf("saved ratio = %v, layout = %v", savedRatio, after)
	}
}
