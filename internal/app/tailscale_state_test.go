package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"maidkit/internal/model"
	"maidkit/internal/tailscale"

	"src.solsynth.dev/islandui/iuf/ui"
)

// fakeTailscaleService is an in-memory TailscaleService: no tsnet node, no
// network. Tests script Up/Status/Dial outcomes and inspect the calls.
type fakeTailscaleService struct {
	mu sync.Mutex

	state     tailscale.Status
	upStatus  tailscale.Status
	upErr     error
	statusErr error
	logoutErr error

	upKeys      []string
	dialCalls   []string
	dialFn      func(ctx context.Context, network, addr string) (net.Conn, error)
	statusCalls int
	closeCalls  int
	logoutCalls int
	upGate      chan struct{}
}

func newFakeTailscale(up tailscale.Status) *fakeTailscaleService {
	return &fakeTailscaleService{upStatus: up}
}

func (f *fakeTailscaleService) Start(ctx context.Context, authKey string) (tailscale.Status, error) {
	return f.Up(ctx, authKey)
}

func (f *fakeTailscaleService) Up(ctx context.Context, authKey string) (tailscale.Status, error) {
	f.mu.Lock()
	f.upKeys = append(f.upKeys, authKey)
	gate := f.upGate
	upStatus := f.upStatus
	upErr := f.upErr
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return tailscale.Status{State: tailscale.StateNotConnected}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if upErr != nil {
		f.state = upStatus
		return upStatus, upErr
	}
	if upStatus.State == "" {
		upStatus.State = tailscale.StateConnected
	}
	f.state = upStatus
	return upStatus, nil
}

func (f *fakeTailscaleService) Status(ctx context.Context) (tailscale.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusCalls++
	if f.statusErr != nil {
		return tailscale.Status{State: tailscale.StateNotConnected}, f.statusErr
	}
	st := f.state
	if st.State == "" {
		st.State = tailscale.StateNotConnected
	}
	return st, nil
}

func (f *fakeTailscaleService) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	f.mu.Lock()
	f.dialCalls = append(f.dialCalls, network+" "+address)
	fn := f.dialFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, network, address)
	}
	return nil, errors.New("fake tailscale: no dial route")
}

func (f *fakeTailscaleService) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closeCalls++
	f.state = tailscale.Status{State: tailscale.StateNotConnected}
	return nil
}

func (f *fakeTailscaleService) Logout(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logoutCalls++
	err := f.logoutErr
	f.state = tailscale.Status{State: tailscale.StateNotConnected}
	return err
}

func (f *fakeTailscaleService) setUpStatus(st tailscale.Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upStatus = st
}

func (f *fakeTailscaleService) setStatus(st tailscale.Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = st
}

func (f *fakeTailscaleService) setUpGate(ch chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upGate = ch
}

func (f *fakeTailscaleService) upKeyList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.upKeys...)
}

func (f *fakeTailscaleService) dialAddrList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.dialCalls...)
}

func (f *fakeTailscaleService) statusCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusCalls
}

func (f *fakeTailscaleService) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closeCalls
}

func (f *fakeTailscaleService) logoutCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logoutCalls
}

// newTailscaleTestApp builds an unlocked app with the fake embedded node.
func newTailscaleTestApp(t *testing.T, fake *fakeTailscaleService) (*App, *ui.Tester) {
	t.Helper()
	opts := Options{DataDir: t.TempDir(), Store: newMemSettings()}
	if fake != nil {
		opts.Tailscale = func() (TailscaleService, error) { return fake, nil }
	}
	application := New(opts)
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

func TestTailscaleConnectPersistsKeyDisconnectKeepsItAndLogoutClearsIt(t *testing.T) {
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
	if got := application.tailscale.status.Peek().State; got != tailscale.StateNotConnected {
		t.Fatalf("initial state = %q", got)
	}

	application.tailscale.authKeyDraft.Set("tskey-auth-abc")
	tt.Frame()
	application.tailscale.connect()
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateConnected && !application.tailscale.busy.Peek()
	}, "tailscale connected")

	if keys := fake.upKeyList(); len(keys) != 1 || keys[0] != "tskey-auth-abc" {
		t.Fatalf("Up auth keys = %q", keys)
	}
	stored, err := application.vault.TailscaleAuthKey(application.ctx)
	if err != nil || stored != "tskey-auth-abc" {
		t.Fatalf("stored auth key = %q, %v", stored, err)
	}
	if !application.tailscale.hasStoredKey.Peek() {
		t.Fatal("hasStoredKey should be true after persisting a key")
	}
	if got := application.tailscale.authKeyDraft.Peek(); got != "" {
		t.Fatalf("draft key should clear after connect: %q", got)
	}
	nodes := application.tailscale.nodes.Peek()
	if len(nodes) != 2 || !nodes[0].Online || nodes[0].HostName != "nas" || nodes[1].HostName != "laptop" {
		t.Fatalf("nodes not sorted online first: %+v", nodes)
	}

	before := fake.statusCallCount()
	application.tailscale.refreshStatus()
	waitFor(t, tt, func() bool { return fake.statusCallCount() > before }, "status refresh")

	application.tailscale.disconnect()
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateNotConnected && !application.tailscale.busy.Peek()
	}, "disconnected")
	if fake.closeCount() != 1 {
		t.Fatalf("Close calls = %d", fake.closeCount())
	}
	stored, err = application.vault.TailscaleAuthKey(application.ctx)
	if err != nil || stored != "tskey-auth-abc" {
		t.Fatalf("disconnect should keep the saved auth key: %q, %v", stored, err)
	}
	if !application.tailscale.hasStoredKey.Peek() {
		t.Fatal("disconnect should keep hasStoredKey")
	}
	if len(application.tailscale.nodes.Peek()) != 0 {
		t.Fatalf("disconnect should clear nodes: %+v", application.tailscale.nodes.Peek())
	}

	// A blank draft reuses the saved vault key on reconnect.
	application.tailscale.authKeyDraft.Set("")
	application.tailscale.connect()
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateConnected &&
			len(fake.upKeyList()) == 2 && !application.tailscale.busy.Peek()
	}, "reconnected with saved key")
	if keys := fake.upKeyList(); keys[1] != "tskey-auth-abc" {
		t.Fatalf("reconnect used key %q", keys[1])
	}

	application.tailscale.logout()
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateNotConnected && !application.tailscale.busy.Peek()
	}, "logged out")
	if fake.logoutCount() != 1 {
		t.Fatalf("Logout calls = %d", fake.logoutCount())
	}
	stored, err = application.vault.TailscaleAuthKey(application.ctx)
	if err != nil || stored != "" {
		t.Fatalf("logout should clear the saved auth key: %q, %v", stored, err)
	}
	if application.tailscale.hasStoredKey.Peek() {
		t.Fatal("hasStoredKey should be false after logout")
	}
}

func TestTailscaleUnsupportedState(t *testing.T) {
	fake := newFakeTailscale(tailscale.Status{State: tailscale.StateConnected})
	application, tt := newTailscaleTestApp(t, fake)
	application.tailscale.supported = func() bool { return false }
	application.tailscale.authKeyDraft.Set("tskey-auth-unsupported")

	application.tailscale.connect()
	tt.Frame()
	application.tailscale.refreshStatus()
	tt.Frame()
	if got := application.tailscale.status.Peek().State; got != tailscale.StateUnsupported {
		t.Fatalf("state = %q, want unsupported", got)
	}
	if len(fake.upKeyList()) != 0 {
		t.Fatalf("unsupported platform should not start Up: %q", fake.upKeyList())
	}

	application.openAuxPage("settings")
	application.settingsTab.Set("tailscale")
	tt.Frame()
	if !tt.HasText("Tailscale") || !tt.HasText("supported on macOS and Linux only") || !tt.HasText("Unsupported") {
		t.Fatalf("unsupported card missing: %q", tt.Texts())
	}
	if tt.HasText("Auth key") {
		t.Fatalf("unsupported card should not offer the auth key field: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestTailscaleAutoStartsOnUnlockWithStoredKey(t *testing.T) {
	fake := newFakeTailscale(tailscale.Status{State: tailscale.StateConnected, IPv4: "100.64.0.10"})
	application, tt := newTailscaleTestApp(t, fake)
	if err := application.vault.StoreTailscaleAuthKey(application.ctx, "tskey-stored"); err != nil {
		t.Fatal(err)
	}
	application.tailscale.connect()
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateConnected && !application.tailscale.busy.Peek()
	}, "initial connect with stored key")

	application.Lock()
	tt.Frame()
	if fake.closeCount() != 1 {
		t.Fatalf("Lock should close the embedded node: close calls = %d", fake.closeCount())
	}
	if got := application.tailscale.status.Peek().State; got != tailscale.StateNotConnected {
		t.Fatalf("lock state = %q", got)
	}
	if application.tailscale.hasStoredKey.Peek() || len(application.tailscale.nodes.Peek()) != 0 {
		t.Fatal("lock should clear signals")
	}

	gate := make(chan struct{})
	fake.setUpGate(gate)
	application.gatePassword.Set("pw")
	application.Unlock()
	if !application.unlocked.Peek() {
		t.Fatal("unlock should not block on Tailscale auto-start")
	}
	tt.Frame()
	close(gate)
	waitFor(t, tt, func() bool {
		keys := fake.upKeyList()
		return application.tailscale.status.Peek().State == tailscale.StateConnected &&
			!application.tailscale.busy.Peek() && len(keys) == 2 && keys[1] == "tskey-stored"
	}, "auto-start after unlock")
	stored, err := application.vault.TailscaleAuthKey(application.ctx)
	if err != nil || stored != "tskey-stored" {
		t.Fatalf("auth key after unlock = %q, %v", stored, err)
	}
	if !application.tailscale.hasStoredKey.Peek() {
		t.Fatal("hasStoredKey should be restored on unlock")
	}
}

func TestTailscaleNeedsLoginResult(t *testing.T) {
	authURL := "https://login.tailscale.com/a/test123"
	fake := newFakeTailscale(tailscale.Status{State: tailscale.StateNeedsLogin, AuthURL: authURL})
	application, tt := newTailscaleTestApp(t, fake)
	application.tailscale.authKeyDraft.Set("tskey-auth-login")
	application.tailscale.connect()
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateNeedsLogin && !application.tailscale.busy.Peek()
	}, "needs login")
	if !application.tailscale.showAuth.Peek() || application.tailscale.authURL.Peek() != authURL {
		t.Fatalf("auth URL signals = show:%v url:%q", application.tailscale.showAuth.Peek(), application.tailscale.authURL.Peek())
	}
}

func TestTailscaleNodeHostFallback(t *testing.T) {
	if got := tailscaleNodeHost(tailscale.Node{IPs: []string{"fd7a:115c:a1e0::5"}, DNSName: "box.tail.ts.net"}); got != "fd7a:115c:a1e0::5" {
		t.Fatalf("IPv6 fallback = %q", got)
	}
	if got := tailscaleNodeHost(tailscale.Node{DNSName: "box.tail.ts.net"}); got != "box.tail.ts.net" {
		t.Fatalf("DNSName fallback = %q", got)
	}
	if got := tailscaleNodeHost(tailscale.Node{IPs: []string{"100.64.0.5", "fd7a:115c:a1e0::5"}}); got != "100.64.0.5" {
		t.Fatalf("IPv4 preferred = %q", got)
	}
}

// startAppTestSSHServer runs a minimal password-authenticated SSH server for
// dial routing tests.
func startAppTestSSHServer(t *testing.T, user, password string) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, given []byte) (*ssh.Permissions, error) {
			if conn.User() == user && string(given) == password {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
	}
	config.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				sconn, chans, reqs, err := ssh.NewServerConn(c, config)
				if err != nil {
					_ = c.Close()
					return
				}
				defer sconn.Close()
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					_ = ch.Reject(ssh.UnknownChannelType, "unsupported")
				}
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func TestSSHBaseDialRoutesOnlyTailnetAddresses(t *testing.T) {
	sshAddr := startAppTestSSHServer(t, "tester", "secret")
	directHost, portText, err := net.SplitHostPort(sshAddr)
	if err != nil {
		t.Fatal(err)
	}
	directPort, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}

	fake := newFakeTailscale(tailscale.Status{State: tailscale.StateConnected, IPv4: "100.64.0.9"})
	fake.dialFn = func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", sshAddr)
	}
	application, tt := newTailscaleTestApp(t, fake)

	cred := model.NewPasswordCredential("secret")
	tailnetServer, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "tailnet-box", Host: "box.tailnet.ts.net", Port: 2222, Username: "tester",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	directCred := model.NewPasswordCredential("secret")
	directServer, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "direct-box", Host: directHost, Port: directPort, Username: "tester",
		Credential: &directCred, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()

	// Before connecting, a tailnet host fails with the actionable message.
	if _, err := application.dialer().connect(context.Background(), tailnetServer); err == nil ||
		!strings.Contains(err.Error(), tailscaleNotRunning) {
		t.Fatalf("not-running error = %v", err)
	}
	if len(fake.dialAddrList()) != 0 {
		t.Fatalf("not-running dial should not reach the service: %q", fake.dialAddrList())
	}

	application.tailscale.authKeyDraft.Set("tskey-auth-dial")
	application.tailscale.connect()
	waitFor(t, tt, func() bool {
		return application.tailscale.status.Peek().State == tailscale.StateConnected && !application.tailscale.busy.Peek()
	}, "tailscale connected for dial")

	conn, err := application.dialer().connect(context.Background(), tailnetServer)
	if err != nil {
		t.Fatalf("tailnet dial failed: %v", err)
	}
	_ = conn.Close()
	addrs := fake.dialAddrList()
	if len(addrs) != 1 || !strings.Contains(addrs[0], "box.tailnet.ts.net:2222") {
		t.Fatalf("tailscale dial calls = %q", addrs)
	}

	directConn, err := application.dialer().connect(context.Background(), directServer)
	if err != nil {
		t.Fatalf("system dial failed: %v", err)
	}
	_ = directConn.Close()
	if got := fake.dialAddrList(); len(got) != 1 {
		t.Fatalf("non-tailnet host should use the system dialer, got calls %q", got)
	}
}
