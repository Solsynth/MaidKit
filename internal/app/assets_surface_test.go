package app

import (
	"testing"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/settings"
	"maidkit/internal/update"

	"src.solsynth.dev/islandui/iuf/ui"
)

func TestAssetsWorkspaceSurfaceTabsAndLauncher(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()

	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "web", Host: "10.0.0.5", Port: 22, Username: "root",
		ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateCredential(application.ctx, "prod-pass", model.NewPasswordCredential("hunter2")); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Disk check", Script: "df -h",
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()

	label, icon := auxTabInfo("assets")
	if label != "Assets" || icon.Empty() {
		t.Fatalf("auxTabInfo(assets) = %q %v", label, icon)
	}

	// The pane launcher offers Assets and mounts a contentAssets pane.
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	if !tt.HasText("Assets") {
		t.Fatalf("launcher missing Assets: %q", tt.Texts())
	}
	if err := tt.Click("Assets"); err != nil {
		t.Fatalf("click Assets launcher entry: %v", err)
	}
	tt.Frame()
	tab1 := application.workspaceSelectedTab()
	if tab1 == nil || tab1.ID == "dashboard" {
		t.Fatalf("assets tab not selected: %+v", tab1)
	}
	pane1 := tab1.dataPeek().Panes[tab1.focusedPaneID()]
	if pane1 == nil || pane1.Content == nil || pane1.Content.Kind != contentAssets {
		t.Fatalf("launcher mounted %+v", pane1)
	}
	for _, want := range []string{"Connections", "Credentials", "Snippets", "Saved server connections", "web"} {
		if !tt.HasText(want) {
			t.Fatalf("assets connections tab missing %q: %q", want, tt.Texts())
		}
	}
	sig1 := application.assetsTabSignal(pane1.Content)
	if got := sig1.Peek(); got != assetsTabConnections {
		t.Fatalf("initial assets tab = %q", got)
	}

	// Switching tabs mounts each reusable section and records the choice.
	if err := tt.Click("Credentials"); err != nil {
		t.Fatalf("open credentials tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("prod-pass") || !tt.HasText("Add credential") {
		t.Fatalf("credentials tab missing content: %q", tt.Texts())
	}
	if pane1.Content.InitialTab != 1 {
		t.Fatalf("assets credentials InitialTab = %d", pane1.Content.InitialTab)
	}

	if err := tt.Click("Snippets"); err != nil {
		t.Fatalf("open snippets tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Disk check") || !tt.HasText("Run snippet Disk check") {
		t.Fatalf("snippets tab missing content: %q", tt.Texts())
	}
	if pane1.Content.InitialTab != 2 {
		t.Fatalf("assets snippets InitialTab = %d", pane1.Content.InitialTab)
	}

	// A second Assets pane keeps its own selected tab.
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	tab2 := application.workspaceSelectedTab()
	application.workspaceMountKind(tab2.ID, tab2.focusedPaneID(), contentAssets)
	tt.Frame()
	pane2 := tab2.dataPeek().Panes[tab2.focusedPaneID()]
	if pane2 == nil || pane2.Content == nil || pane2.Content.Kind != contentAssets {
		t.Fatalf("second assets pane = %+v", pane2)
	}
	sig2 := application.assetsTabSignal(pane2.Content)
	if got := sig2.Peek(); got != assetsTabConnections {
		t.Fatalf("second pane initial tab = %q", got)
	}
	if err := tt.Click("Credentials"); err != nil {
		t.Fatalf("open second pane credentials tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("prod-pass") {
		t.Fatalf("second pane credentials tab missing: %q", tt.Texts())
	}

	application.workspaceSelectTab(tab1.ID)
	tt.Frame()
	if !tt.HasText("Disk check") || tt.HasText("prod-pass") {
		t.Fatalf("first pane did not keep its snippets tab: %q", tt.Texts())
	}

	snap := application.captureWorkspaceSnapshot()
	wantTabs := map[string]int{tab1.ID: 2, tab2.ID: 1}
	for _, spec := range snap.Tabs {
		want, ok := wantTabs[spec.ID]
		if !ok {
			continue
		}
		content := spec.Panes[spec.FocusedPaneID]
		if content == nil || content.Kind != string(contentAssets) || content.InitialTab != want {
			t.Fatalf("snapshot assets pane for %s = %+v, want InitialTab %d", spec.ID, content, want)
		}
		delete(wantTabs, spec.ID)
	}
	if len(wantTabs) != 0 {
		t.Fatalf("snapshot missing assets tabs: %v", wantTabs)
	}
	noUntracked(t, tt)
}

func TestAssetsSessionActionsEntry(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()

	if err := tt.Click("Session actions"); err != nil {
		t.Fatalf("open session actions: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Assets") {
		t.Fatalf("session actions missing Assets: %q", tt.Texts())
	}
	if err := tt.Click("Assets"); err != nil {
		t.Fatalf("choose Assets: %v", err)
	}
	tt.Frame()
	tab := application.workspaceSelectedTab()
	if tab == nil || tab.ID != "assets" {
		t.Fatalf("selected tab = %+v", tab)
	}
	pane := tab.dataPeek().Panes[tab.focusedPaneID()]
	if pane == nil || pane.Content == nil || pane.Content.Kind != contentAssets {
		t.Fatalf("session action mounted %+v", pane)
	}
	if !tt.HasText("Saved server connections") {
		t.Fatalf("assets page not shown: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestAssetsSnapshotRestorePreservesSection(t *testing.T) {
	application := New(Options{DataDir: t.TempDir(), Store: newMemSettings()})
	if err := application.createVault("Assets", "pw"); err != nil {
		t.Fatal(err)
	}
	content, pending := application.resolveRestoredContent("assets", "main", &workspaceContentSnapshot{
		ID: "main", Kind: string(contentAssets), InitialTab: 2,
	})
	if pending != nil || content == nil || content.Kind != contentAssets || content.InitialTab != 2 {
		t.Fatalf("restored assets content = %+v, pending = %+v", content, pending)
	}
}

func TestNewRunsStartupUpdateCheck(t *testing.T) {
	platform, arch := update.CurrentPlatform(), update.CurrentArchitecture()
	release := updateReleasePayload("5.2.0", "Startup release notes", []map[string]any{
		{"platform": platform, "architecture": arch, "download_url": "https://dist.example/MaidKit.zip"},
	}, "https://dist.example/releases/5.2.0")
	srv, requests := startUpdateFeed(t, release)
	withUpdateService(t, srv)

	app := New(Options{DataDir: t.TempDir(), Store: newMemSettings()})
	tt := ui.NewTester(app.View, 1200, 800)
	t.Cleanup(tt.Close)
	tt.Frame()
	waitFor(t, tt, func() bool { return requests.Load() > 0 }, "startup update request")
	waitFor(t, tt, func() bool {
		ext := app.settingsExtras()
		return ext.update.release.Peek() != nil && ext.update.open.Peek()
	}, "startup update dialog")
	tt.Frame()
	if !tt.HasText("Software update") || !tt.HasText("MaidKit 5.2.0") {
		t.Fatalf("startup update dialog missing: %q", tt.Texts())
	}
}

func TestNewStartupUpdateCheckRespectsDisabledSetting(t *testing.T) {
	platform, arch := update.CurrentPlatform(), update.CurrentArchitecture()
	release := updateReleasePayload("5.2.0", "Startup release notes", []map[string]any{
		{"platform": platform, "architecture": arch, "download_url": "https://dist.example/MaidKit.zip"},
	}, "https://dist.example/releases/5.2.0")
	srv, requests := startUpdateFeed(t, release)
	withUpdateService(t, srv)

	store := newMemSettings()
	store.values[settings.KeyUpdateChecksEnabled] = false
	app := New(Options{DataDir: t.TempDir(), Store: store})
	tt := ui.NewTester(app.View, 1200, 800)
	t.Cleanup(tt.Close)
	tt.Frame()
	time.Sleep(30 * time.Millisecond)
	if requests.Load() != 0 {
		t.Fatalf("disabled startup check queried the feed: %d", requests.Load())
	}
}

func TestServerCardBackgroundTmuxMenu(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()

	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "tmux-host", Host: "10.0.0.8", Port: 22, Username: "root",
		ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()

	if err := tt.RightClick("tmux-host"); err != nil {
		t.Fatalf("right click server card: %v", err)
	}
	menu := tt.Menu()
	if !contains(menu, "Background tmux sessions…") {
		t.Fatalf("context menu missing tmux item: %v", menu)
	}
	if err := tt.ChooseMenuItem("Background tmux sessions…"); err != nil {
		t.Fatalf("choose tmux item: %v", err)
	}
	tt.Frame()
	st := application.tmuxBrowser()
	if !st.open.Peek() || st.serverID.Peek() != srv.ID || st.serverName.Peek() != srv.Name {
		t.Fatalf("tmux browser state = open:%v server:%d name:%q",
			st.open.Peek(), st.serverID.Peek(), st.serverName.Peek())
	}
	waitFor(t, tt, func() bool { return st.loaded.Peek() }, "tmux browser listing")
	if !tt.HasText("tmux sessions") {
		t.Fatalf("tmux browser dialog missing: %q", tt.Texts())
	}
	noUntracked(t, tt)
}
