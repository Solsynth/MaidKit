package app

import (
	"strings"
	"testing"

	"maidkit/internal/tailscale"

	"src.solsynth.dev/islandui/iuf/ui"
)

func openTailscaleSettings(t *testing.T, tt *ui.Tester, application *App) {
	t.Helper()
	tt.Resize(1600, 2000)
	tt.Frame()
	application.openAuxPage("settings")
	application.settingsTab.Set("tailscale")
	tt.Frame()
}

func TestTailscaleSettingsActionsAndNodes(t *testing.T) {
	fake := newFakeTailscale(tailscale.Status{
		State: tailscale.StateConnected,
		IPv4:  "100.64.0.10",
		IPv6:  "fd7a:115c:a1e0::10",
		Nodes: []tailscale.Node{
			{HostName: "laptop", DNSName: "laptop.tail.ts.net", OS: "darwin", IPs: []string{"100.64.0.20"}, Online: false},
			{HostName: "nas", DNSName: "nas.tail.ts.net", OS: "linux", IPs: []string{"100.64.0.21", "fd7a:115c:a1e0::21"}, Online: true},
		},
	})
	application, tt := newTailscaleTestApp(t, fake)
	openTailscaleSettings(t, tt, application)

	if !tt.HasText("Tailscale") || !tt.HasText("Not connected") {
		t.Fatalf("tailscale settings missing initial state: %q", tt.Texts())
	}

	application.tailscale.authKeyDraft.Set("tskey-auth-ui")
	tt.Frame()
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateConnected && !application.tailscale.busy.Peek()
	}, "settings connect")
	tt.Frame()

	for _, want := range []string{
		"Connected", "100.64.0.10", "fd7a:115c:a1e0::10",
		"nas", "nas.tail.ts.net", "linux", "online",
		"laptop", "laptop.tail.ts.net", "darwin", "offline",
		"100.64.0.21", "100.64.0.20",
	} {
		if !tt.HasText(want) {
			t.Fatalf("settings missing %q: %q", want, tt.Texts())
		}
	}

	// Copy IPv4 and full node info.
	if err := tt.Click("Copy IPv4"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "100.64.0.10" {
		t.Fatalf("clipboard after Copy IPv4 = %q", got)
	}
	if err := tt.Click("Copy node info"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); !strings.Contains(got, "100.64.0.10") || !strings.Contains(got, "fd7a:115c:a1e0::10") {
		t.Fatalf("clipboard after Copy node info = %q", got)
	}

	// Refresh hits Status on the live node.
	before := fake.statusCallCount()
	if err := tt.Click("Refresh"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.statusCallCount() > before }, "settings refresh")

	// Disconnect keeps the saved key and shows not connected.
	if err := tt.Click("Disconnect"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateNotConnected && !application.tailscale.busy.Peek()
	}, "settings disconnect")
	tt.Frame()
	if !tt.HasText("Not connected") {
		t.Fatalf("disconnected state missing: %q", tt.Texts())
	}
	if stored, _ := application.vault.TailscaleAuthKey(application.ctx); stored != "tskey-auth-ui" {
		t.Fatalf("disconnect lost saved key: %q", stored)
	}

	// Reconnect from the settings page reuses the saved key, then logout
	// asks for confirmation and clears the key.
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateConnected && len(fake.upKeyList()) == 2
	}, "settings reconnect")
	if keys := fake.upKeyList(); keys[1] != "tskey-auth-ui" {
		t.Fatalf("reconnect key = %q", keys[1])
	}
	tt.Frame()
	if err := tt.Click("Logout"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Log out of Tailscale?") {
		t.Fatalf("logout confirm missing: %q", tt.Texts())
	}
	if err := tt.Click("Log out"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateNotConnected &&
			!application.tailscale.busy.Peek() && fake.logoutCount() == 1
	}, "settings logout")
	if stored, _ := application.vault.TailscaleAuthKey(application.ctx); stored != "" {
		t.Fatalf("logout kept auth key: %q", stored)
	}
	tt.Frame()
	if tt.HasText("A saved auth key is stored in this vault.") {
		t.Fatalf("saved-key hint should clear after logout: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestTailscaleSettingsNeedsLoginAuthURL(t *testing.T) {
	authURL := "https://login.tailscale.com/a/test123"
	fake := newFakeTailscale(tailscale.Status{State: tailscale.StateNeedsLogin, AuthURL: authURL})
	application, tt := newTailscaleTestApp(t, fake)
	openTailscaleSettings(t, tt, application)

	application.tailscale.authKeyDraft.Set("tskey-auth-login")
	tt.Frame()
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateNeedsLogin && !application.tailscale.busy.Peek()
	}, "needs login")
	tt.Frame()
	if !tt.HasText("Needs login") || !tt.HasText(authURL) {
		t.Fatalf("auth URL row missing: %q", tt.Texts())
	}
	if err := tt.Click("Open in browser"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != authURL {
		t.Fatalf("opened URLs = %q", got)
	}
	if err := tt.Click("Copy sign-in link"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != authURL {
		t.Fatalf("sign-in link clipboard = %q", got)
	}
	noUntracked(t, tt)
}

func TestTailscaleServerFormPicker(t *testing.T) {
	fake := newFakeTailscale(tailscale.Status{
		State: tailscale.StateConnected,
		Nodes: []tailscale.Node{
			{HostName: "laptop", DNSName: "laptop.tail.ts.net", OS: "darwin", IPs: []string{"100.64.0.20"}, Online: false},
			{HostName: "nas", DNSName: "nas.tail.ts.net", OS: "linux", IPs: []string{"100.64.0.21", "fd7a:115c:a1e0::21"}, Online: true},
			{HostName: "box", DNSName: "box.tail.ts.net", OS: "linux", IPs: []string{"100.64.0.22"}, Online: true},
		},
	})
	application, tt := newTailscaleTestApp(t, fake)
	tt.Resize(1400, 1200)
	tt.Frame()

	// Open the server editor.
	if err := tt.Click("Session actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add server"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.serverForm.Peek()
	if form == nil {
		t.Fatal("server form not open")
	}

	// Before the node is connected, the picker explains where to connect.
	if err := tt.Click("Pick tailnet machine"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !form.tailscalePickerOpen.Peek() {
		t.Fatal("picker should open")
	}
	if !tt.HasText(tailscaleNotRunning) {
		t.Fatalf("connect hint missing: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if form.tailscalePickerOpen.Peek() {
		t.Fatal("picker should close")
	}

	// Connect Tailscale and reopen the picker.
	application.tailscale.authKeyDraft.Set("tskey-auth-picker")
	application.tailscale.connect()
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateConnected && !application.tailscale.busy.Peek()
	}, "tailscale connected for picker")
	tt.Frame()
	if err := tt.Click("Pick tailnet machine"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		nodes := form.tailscalePickerNodes.Peek()
		return !form.tailscalePickerBusy.Peek() && len(nodes) == 3
	}, "picker nodes")
	tt.Frame()
	nodes := form.tailscalePickerNodes.Peek()
	if !nodes[0].Online || !nodes[1].Online || nodes[0].HostName != "box" || nodes[1].HostName != "nas" || nodes[2].HostName != "laptop" || nodes[2].Online {
		t.Fatalf("picker nodes not sorted online first: %+v", nodes)
	}
	for _, want := range []string{"nas", "laptop", "box", "online", "offline"} {
		if !tt.HasText(want) {
			t.Fatalf("picker missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("nas"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if form.host.Peek() != "100.64.0.21" {
		t.Fatalf("picked host = %q", form.host.Peek())
	}
	if form.tailscalePickerOpen.Peek() {
		t.Fatal("picker should close after selecting a node")
	}

	// Empty machine list shows the empty state.
	fake.setStatus(tailscale.Status{State: tailscale.StateConnected})
	if err := tt.Click("Pick tailnet machine"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return !form.tailscalePickerBusy.Peek() && len(form.tailscalePickerNodes.Peek()) == 0
	}, "empty picker")
	tt.Frame()
	if !tt.HasText("No tailnet machines are online.") {
		t.Fatalf("empty picker text missing: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	noUntracked(t, tt)
}
