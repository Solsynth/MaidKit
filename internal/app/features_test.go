package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"maidkit/internal/importx"
	"maidkit/internal/model"
	"maidkit/internal/vault"

	"src.solsynth.dev/islandui/iuf/ui"
)

func unlockedApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	application := New(Options{DataDir: t.TempDir(), Store: newMemSettings()})
	tt := ui.NewTester(application.View, 1200, 800)
	tt.Frame()
	application.gatePassword.Set("pw")
	application.gateConfirm.Set("pw")
	tt.Frame()
	if err := tt.Click("Create vault"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !application.unlocked.Peek() {
		t.Fatalf("vault did not unlock: %q", tt.Texts())
	}
	return application, tt
}

func TestImportConnectionsDialogAndHistory(t *testing.T) {
	application, tt := unlockedApp(t)
	sshConfig := "Host web\n  HostName 10.0.0.1\n  User root\n  Port 2222\n"
	application.beginImport([]importx.FileInput{{Name: "config", Content: []byte(sshConfig)}})
	tt.Frame()
	if !tt.HasText("web") || !tt.HasText("OpenSSH config") {
		t.Fatalf("candidate not shown: %q", tt.Texts())
	}
	noUntracked(t, tt)
	application.confirmImport()
	tt.Frame()
	if len(application.servers.Peek()) != 1 || !tt.HasText("10.0.0.1") {
		t.Fatalf("imported server missing: %q", tt.Texts())
	}
	// Import history recorded both in activity and vault imports.
	if len(application.imports.Peek()) != 1 || application.imports.Peek()[0].ImportedServers != 1 {
		t.Fatalf("vault import history = %+v", application.imports.Peek())
	}
	foundImport := false
	for _, entry := range application.history.Peek() {
		if entry.Kind == model.HistoryImport && entry.Title == "Imported connections" {
			foundImport = true
		}
	}
	if !foundImport {
		t.Fatalf("activity history missing import: %+v", application.history.Peek())
	}
}

func TestProtectedJSONImportPassphraseFlow(t *testing.T) {
	application, tt := unlockedApp(t)
	cred := model.NewPasswordCredential("hunter2")
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "prod", Host: "10.0.0.9", Port: 22, Username: "root",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	pass := "export-pass"
	exported, err := application.exporter.ExportJSON(application.ctx, &pass)
	if err != nil {
		t.Fatal(err)
	}
	application.beginImport([]importx.FileInput{{Name: "connections.json", Content: []byte(exported)}})
	tt.Frame()
	state := application.importState.Peek()
	if state == nil || !state.needsPass.Peek() {
		t.Fatalf("expected passphrase step, state=%+v texts=%q", state, tt.Texts())
	}
	state.passphrase.Set("wrong")
	application.submitImportPassphrase()
	tt.Frame()
	if errText := state.errorMsg.Peek(); !strings.Contains(errText, "incorrect") {
		t.Fatalf("wrong passphrase error = %q", errText)
	}
	state.passphrase.Set("export-pass")
	application.submitImportPassphrase()
	tt.Frame()
	if state.needsPass.Peek() {
		t.Fatalf("passphrase step did not advance: %q", state.errorMsg.Peek())
	}
	candidates := state.candidates.Peek()
	if len(candidates) != 1 {
		t.Fatalf("candidates = %d", len(candidates))
	}
	if candidates[0].selected.Peek() {
		t.Fatal("duplicate candidate should start unselected")
	}
	candidates[0].selected.Set(true)
	application.confirmImport()
	tt.Frame()
	servers := application.servers.Peek()
	if len(servers) != 2 {
		t.Fatalf("servers after import = %d", len(servers))
	}
	var imported model.Server
	for _, s := range servers {
		if s.ID != 1 {
			imported = s
		}
	}
	got, err := application.store.CredentialForServer(application.ctx, imported)
	if err != nil || got.Password == nil || *got.Password != "hunter2" {
		t.Fatalf("imported credential = %+v, %v", got, err)
	}
	noUntracked(t, tt)
}

func TestSettingsTabsRenderAndPersist(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := tt.Click("Session actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Appearance") || !tt.HasText("Theme") {
		t.Fatalf("appearance tab missing: %q", tt.Texts())
	}
	// Toggle dark mode through the settings select signal + setter.
	application.stringSignal("app_theme_mode").Set("dark")
	application.setStringSetting("app_theme_mode", "dark")
	tt.Frame()
	if !application.dark.Peek() {
		t.Fatal("theme mode dark did not set dark signal")
	}
	noUntracked(t, tt)

	tabs := []struct {
		label, want string
	}{
		{"Terminal", "Keyword highlighting"},
		{"Connections", "Hide server addresses"},
		{"Agent", "Run policy"},
		{"Storage", "Vault and backups"},
		{"Solar Network", "MaidCafe cloud URL"},
		{"About", "About MaidKit"},
	}
	for _, tab := range tabs {
		// The sidebar also has a "Terminal" entry; set the settings tab
		// signal directly to avoid the ambiguous label.
		application.settingsTab.Set(map[string]string{
			"Terminal": "terminal", "Connections": "connections", "Agent": "agent",
			"Storage": "storage", "Solar Network": "solar", "About": "about",
		}[tab.label])
		tt.Frame()
		if !tt.HasText(tab.want) {
			t.Fatalf("settings tab %s missing %q: %q", tab.label, tab.want, tt.Texts())
		}
		noUntracked(t, tt)
	}
	// Persist a boolean setting.
	application.setBoolSetting("hide_server_addresses", true)
	if got := application.prefs.Snapshot().HideServerAddresses; !got {
		t.Fatal("hide_server_addresses did not persist")
	}
}

func TestVaultCreateSwitchAndImport(t *testing.T) {
	application, tt := unlockedApp(t)

	// Create a second vault from the UI dialog helper.
	application.createVaultName.Set("Second")
	application.createVaultPass.Set("pw2")
	application.createVaultConfirm.Set("pw2")
	application.createVaultFromDialog()
	tt.Frame()
	if application.vaultLabel.Peek() != "Second" {
		t.Fatalf("active vault label = %q", application.vaultLabel.Peek())
	}
	// New vault has no servers, and the old vault remains on disk.
	if len(application.servers.Peek()) != 0 {
		t.Fatalf("new vault has servers: %+v", application.servers.Peek())
	}
	known := application.knownVaults()
	if len(known) != 2 {
		t.Fatalf("known vaults = %+v", known)
	}

	// Create an external vault file with a server, then import it.
	source := filepath.Join(t.TempDir(), "external.maidkit")
	src, err := vault.Create(context.Background(), source, "ext-pass")
	if err != nil {
		t.Fatal(err)
	}
	srcStore := openStoreForTest(t, src)
	cred := model.NewPasswordCredential("secret")
	if _, err := srcStore.CreateServer(context.Background(), model.ServerDraft{
		Name: "external-box", Host: "192.168.1.50", Username: "admin",
		Port: 2222, Credential: &cred, ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	src.Close()

	application.importVaultPath(source)
	tt.Frame()
	if application.unlocked.Peek() {
		t.Fatal("imported vault should start locked")
	}
	if !tt.HasText("Password") {
		t.Fatalf("unlock gate not shown: %q", tt.Texts())
	}
	application.gatePassword.Set("ext-pass")
	tt.Frame()
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !application.unlocked.Peek() {
		t.Fatalf("imported vault did not unlock")
	}
	if len(application.servers.Peek()) != 1 || application.servers.Peek()[0].Name != "external-box" {
		t.Fatalf("imported vault servers = %+v", application.servers.Peek())
	}
	if len(application.imports.Peek()) != 1 || application.imports.Peek()[0].Format != "vault" {
		t.Fatalf("vault import history = %+v", application.imports.Peek())
	}
	noUntracked(t, tt)
}
