package app

import (
	"encoding/json"
	"testing"

	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/ui"
)

type memSettings struct{ values map[string]any }

func newMemSettings() *memSettings { return &memSettings{values: map[string]any{}} }

func (m *memSettings) Get(key string, v any) bool {
	raw, ok := m.values[key]
	if !ok {
		return false
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return false
	}
	return json.Unmarshal(data, v) == nil
}

func (m *memSettings) Set(key string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	m.values[key] = out
	return nil
}

func (m *memSettings) Delete(key string) error {
	delete(m.values, key)
	return nil
}

func noUntracked(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once outside any binding: %v", u)
	}
}

func TestGateCreateVaultAndNavigate(t *testing.T) {
	store := newMemSettings()
	application := New(Options{DataDir: t.TempDir(), Store: store})
	tt := ui.NewTester(application.View, 1200, 800)
	tt.Frame()
	if !tt.HasText("Create your vault") {
		t.Fatalf("gate missing create form: %q", tt.Texts())
	}
	noUntracked(t, tt)

	application.gateName.Set("Work")
	application.gatePassword.Set("correct horse")
	application.gateConfirm.Set("correct horse")
	tt.Frame()
	if err := tt.Click("Create vault"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Dashboard") || !tt.HasText("No servers yet") {
		t.Fatalf("expected empty dashboard, got %q", tt.Texts())
	}
	if !application.unlocked.Peek() {
		t.Fatal("vault should be unlocked after creation")
	}
	noUntracked(t, tt)

	// Persisted settings: unlock theme toggling from the title bar.
	if err := tt.Click("Switch to dark theme"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !application.dark.Peek() || store.values[settings.KeyThemeMode] != "dark" {
		t.Fatalf("theme toggle = dark:%v stored:%v", application.dark.Peek(), store.values[settings.KeyThemeMode])
	}
	noUntracked(t, tt)

	// Navigate every page through the session-actions dialog.
	for _, page := range []struct {
		nav, want string
	}{
		{"Settings", "Appearance"},
		{"History", "Created vault"},
		{"Vault", "Current vault"},
	} {
		if err := tt.Click("Session actions"); err != nil {
			t.Fatalf("open session actions: %v", err)
		}
		tt.Frame()
		if err := tt.Click(page.nav); err != nil {
			t.Fatalf("click %s: %v", page.nav, err)
		}
		tt.Frame()
		if !tt.HasText(page.want) {
			t.Fatalf("page %s missing %q: %q", page.nav, page.want, tt.Texts())
		}
		noUntracked(t, tt)
	}
	if err := tt.Click("Dashboard"); err != nil {
		t.Fatalf("click Dashboard tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("No servers yet") {
		t.Fatalf("dashboard missing after tab switch: %q", tt.Texts())
	}
}

func TestAddServerThroughDialog(t *testing.T) {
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
	if err := tt.Click("Add server"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.serverForm.Peek()
	if form == nil {
		t.Fatal("server form was not created")
	}
	form.name.Set("prod-db")
	form.host.Set("10.0.0.1")
	form.port.Set("2222")
	form.username.Set("root")
	form.password.Set("hunter2")
	form.tags.Set("prod, eu-west")
	tt.Frame()
	if !tt.HasText("Save server") {
		t.Fatalf("server dialog not visible: %q", tt.Texts())
	}
	noUntracked(t, tt)
	// The dialog scrolls; trigger save through its action while the view
	// still rebuilds from the signals.
	application.saveServerForm()
	tt.Frame()
	if !tt.HasText("prod-db") || !tt.HasText("root@10.0.0.1:2222") {
		t.Fatalf("saved server not listed: %q", tt.Texts())
	}
	servers := application.servers.Peek()
	if len(servers) != 1 {
		t.Fatalf("servers = %d", len(servers))
	}
	cred, err := application.store.CredentialForServer(application.ctx, servers[0])
	if err != nil || cred.Password == nil || *cred.Password != "hunter2" {
		t.Fatalf("stored credential = %+v, %v", cred, err)
	}
	noUntracked(t, tt)

	// Lock and unlock through the gate with the stored password.
	application.Lock()
	tt.Frame()
	if !tt.HasText("Unlock") {
		t.Fatalf("gate unlock not shown: %q", tt.Texts())
	}
	application.gatePassword.Set("pw")
	tt.Frame()
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !application.unlocked.Peek() || !tt.HasText("prod-db") {
		t.Fatalf("unlock failed: %q", tt.Texts())
	}
}

func TestUnlockGateLayoutAndVaultSelector(t *testing.T) {
	store := newMemSettings()
	application := New(Options{DataDir: t.TempDir(), Store: store})
	if err := application.createVault("LittleSheep", "secret"); err != nil {
		t.Fatal(err)
	}
	application.Lock()

	tt := ui.NewTester(application.View, 1280, 800)
	tt.Frame()

	for _, want := range []string{
		"MaidKit",
		"Unlock MaidKit",
		"Enter your vault password to access saved SSH credentials.",
		"Vault file",
		"LittleSheep",
		"Vault password",
		"Unlock",
		"Open another vault file",
		"Build " + CurrentVersion,
	} {
		if !tt.HasText(want) {
			t.Fatalf("unlock gate missing %q; got %q", want, tt.Texts())
		}
	}
	noUntracked(t, tt)
}
