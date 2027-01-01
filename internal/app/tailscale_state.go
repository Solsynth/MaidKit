package app

import (
	"context"
	"errors"
	"net"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"maidkit/internal/tailscale"

	"src.solsynth.dev/islandui/iuf/ui"
)

// TailscaleService is the embedded node's lifecycle and transport. The real
// implementation is *tailscale.Service; tests inject an in-memory fake.
type TailscaleService interface {
	Start(ctx context.Context, authKey string) (tailscale.Status, error)
	Up(ctx context.Context, authKey string) (tailscale.Status, error)
	Status(ctx context.Context) (tailscale.Status, error)
	Dial(ctx context.Context, network, address string) (net.Conn, error)
	Close() error
	Logout(ctx context.Context) error
}

const (
	tailscaleNotRunning  = "Embedded Tailscale is not running; connect from Settings → Tailscale"
	tailscaleUnsupported = "Embedded Tailscale is supported on macOS and Linux only"
)

// tailscaleState owns the embedded Tailscale node: its lifecycle, settings
// page signals and the transport used for tailnet SSH hosts. Signals are
// written on the main thread only.
type tailscaleState struct {
	app *App

	supported func() bool
	open      func() (TailscaleService, error)

	mu         sync.Mutex
	svc        TailscaleService
	state      tailscale.State
	generation int

	status       *ui.Signal[tailscale.Status]
	nodes        *ui.Signal[[]tailscale.Node]
	busy         *ui.Signal[bool]
	errorMsg     *ui.Signal[string]
	authKeyDraft *ui.Signal[string]
	authURL      *ui.Signal[string]
	showAuth     *ui.Signal[bool]
	hasStoredKey *ui.Signal[bool]
}

func newTailscaleState(a *App, opts Options) *tailscaleState {
	open := opts.Tailscale
	if open == nil {
		dir := opts.DataDir
		open = func() (TailscaleService, error) {
			return tailscale.New(dir), nil
		}
	}
	supported := tailscale.Supported
	initial := tailscale.Status{State: tailscale.StateNotConnected}
	if !supported() {
		initial = tailscale.Status{State: tailscale.StateUnsupported, Error: tailscaleUnsupported}
	}
	return &tailscaleState{
		app:          a,
		supported:    supported,
		open:         open,
		state:        initial.State,
		status:       ui.NewSignalFunc[tailscale.Status](initial, tailscaleStatusEqual),
		nodes:        ui.NewSignalFunc[[]tailscale.Node](nil, nil),
		busy:         ui.NewSignal(false),
		errorMsg:     ui.NewSignal(""),
		authKeyDraft: ui.NewSignal(""),
		authURL:      ui.NewSignal(""),
		showAuth:     ui.NewSignal(false),
		hasStoredKey: ui.NewSignal(false),
	}
}

func tailscaleStatusEqual(a, b tailscale.Status) bool {
	return a.State == b.State && a.IPv4 == b.IPv4 && a.IPv6 == b.IPv6 &&
		a.AuthURL == b.AuthURL && a.Error == b.Error &&
		slices.EqualFunc(a.Nodes, b.Nodes, tailscaleNodeEqual)
}

func tailscaleNodeEqual(a, b tailscale.Node) bool {
	return a.ID == b.ID && a.HostName == b.HostName && a.DNSName == b.DNSName &&
		a.OS == b.OS && a.Online == b.Online && a.LastSeen.Equal(b.LastSeen) &&
		slices.Equal(a.IPs, b.IPs)
}

// --- service access ---

func (s *tailscaleState) isSupported() bool {
	return s != nil && s.supported != nil && s.supported()
}

func (s *tailscaleState) currentService() (TailscaleService, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.svc, s.svc != nil
}

func (s *tailscaleState) generationNow() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation
}

func (s *tailscaleState) current(gen int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation == gen
}

var errTailscaleStale = errors.New("tailscale: operation superseded")

// ensureService opens the embedded node lazily on first use. It refuses to
// publish a service opened for an operation that has since been superseded.
func (s *tailscaleState) ensureService(gen int) (TailscaleService, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != gen {
		return nil, errTailscaleStale
	}
	if s.svc != nil {
		return s.svc, nil
	}
	if !s.isSupported() {
		return nil, errors.New(tailscaleUnsupported)
	}
	svc, err := s.open()
	if err != nil {
		return nil, err
	}
	s.svc = svc
	return svc, nil
}

// connectedService returns the live node when it can carry tailnet dials.
func (s *tailscaleState) connectedService() (TailscaleService, error) {
	if s == nil {
		return nil, errors.New(tailscaleNotRunning)
	}
	if !s.isSupported() {
		return nil, errors.New(tailscaleUnsupported)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.svc == nil || s.state != tailscale.StateConnected {
		return nil, errors.New(tailscaleNotRunning)
	}
	return s.svc, nil
}

// --- signals ---

func (s *tailscaleState) applyStatus(st tailscale.Status) {
	if !s.isSupported() {
		st = tailscale.Status{State: tailscale.StateUnsupported, Error: tailscaleUnsupported}
	}
	if st.State == "" {
		st.State = tailscale.StateNotConnected
	}
	if st.State == tailscale.StateUnsupported && st.Error == "" {
		st.Error = tailscaleUnsupported
	}
	st.Nodes = sortTailscaleNodes(st.Nodes)
	s.mu.Lock()
	s.state = st.State
	s.mu.Unlock()
	s.status.Set(st)
	s.nodes.Set(st.Nodes)
	if st.State == tailscale.StateNeedsLogin && st.AuthURL != "" {
		s.authURL.Set(st.AuthURL)
		s.showAuth.Set(true)
	} else {
		s.authURL.Set("")
		s.showAuth.Set(false)
	}
}

func (s *tailscaleState) clearSignals() {
	s.mu.Lock()
	s.state = tailscale.StateNotConnected
	s.mu.Unlock()
	s.status.Set(tailscale.Status{State: tailscale.StateNotConnected})
	s.nodes.Set(nil)
	s.busy.Set(false)
	s.errorMsg.Set("")
	s.authKeyDraft.Set("")
	s.authURL.Set("")
	s.showAuth.Set(false)
	s.hasStoredKey.Set(false)
}

// --- lifecycle ---

// onUnlock runs on the main thread after a vault unlocks. When a saved auth
// key exists it starts the node in the background so unlock stays instant.
func (s *tailscaleState) onUnlock() {
	if !s.isSupported() {
		s.hasStoredKey.Set(false)
		s.errorMsg.Set("")
		s.applyStatus(tailscale.Status{State: tailscale.StateUnsupported})
		return
	}
	s.authKeyDraft.Set("")
	s.errorMsg.Set("")
	stored := ""
	if s.app.vault != nil {
		key, err := s.app.vault.TailscaleAuthKey(s.app.ctx)
		if err != nil {
			s.errorMsg.Set("Could not read the saved Tailscale auth key: " + err.Error())
		} else {
			stored = strings.TrimSpace(key)
		}
	}
	s.hasStoredKey.Set(stored != "")
	if stored != "" {
		s.startUp(stored)
		return
	}
	s.applyStatus(tailscale.Status{State: tailscale.StateNotConnected})
}

// onLock closes the embedded node without touching its state directory or
// the vault-stored auth key, and clears page state.
func (s *tailscaleState) onLock() {
	s.mu.Lock()
	s.generation++
	svc := s.svc
	s.svc = nil
	s.mu.Unlock()
	if svc != nil {
		_ = svc.Close()
	}
	s.clearSignals()
}

// refreshStatus queries the running node; with no live node it reports the
// platform default.
func (s *tailscaleState) refreshStatus() {
	if !s.isSupported() {
		s.errorMsg.Set("")
		s.applyStatus(tailscale.Status{State: tailscale.StateUnsupported})
		return
	}
	svc, ok := s.currentService()
	if !ok {
		s.errorMsg.Set("")
		s.applyStatus(tailscale.Status{State: tailscale.StateNotConnected})
		return
	}
	gen := s.generationNow()
	go func() {
		ctx, cancel := context.WithTimeout(s.app.ctx, 10*time.Second)
		defer cancel()
		st, err := svc.Status(ctx)
		s.app.post(func() {
			if !s.current(gen) {
				return
			}
			if err != nil {
				s.errorMsg.Set(err.Error())
				return
			}
			s.errorMsg.Set("")
			s.applyStatus(st)
		})
	}()
}

// connect persists a new auth key (when given) and brings the node up in the
// background.
func (s *tailscaleState) connect() {
	if !s.isSupported() {
		s.errorMsg.Set(tailscaleUnsupported)
		s.applyStatus(tailscale.Status{State: tailscale.StateUnsupported})
		return
	}
	if s.busy.Peek() {
		return
	}
	draft := strings.TrimSpace(s.authKeyDraft.Peek())
	stored := ""
	if s.app.vault != nil {
		if key, err := s.app.vault.TailscaleAuthKey(s.app.ctx); err == nil {
			stored = strings.TrimSpace(key)
		}
	}
	key := draft
	if key == "" {
		key = stored
	}
	if key != "" && s.app.vault != nil {
		if err := s.app.vault.StoreTailscaleAuthKey(s.app.ctx, key); err != nil {
			s.errorMsg.Set("Could not save the Tailscale auth key: " + err.Error())
			return
		}
		s.hasStoredKey.Set(true)
	}
	s.startUp(key)
}

// startUp runs Up in a goroutine and posts the resulting status.
func (s *tailscaleState) startUp(key string) {
	s.busy.Set(true)
	s.errorMsg.Set("")
	gen := s.generationNow()
	go func() {
		svc, err := s.ensureService(gen)
		if err != nil {
			if !errors.Is(err, errTailscaleStale) {
				s.app.post(func() {
					if !s.current(gen) {
						return
					}
					s.busy.Set(false)
					s.errorMsg.Set(err.Error())
				})
			}
			return
		}
		ctx, cancel := context.WithTimeout(s.app.ctx, 90*time.Second)
		defer cancel()
		st, err := svc.Up(ctx, key)
		s.app.post(func() {
			if !s.current(gen) {
				return
			}
			s.busy.Set(false)
			if err != nil {
				s.errorMsg.Set(err.Error())
				if st.State == "" {
					st.State = tailscale.StateNotConnected
				}
				if st.Error == "" {
					st.Error = err.Error()
				}
				s.applyStatus(st)
				return
			}
			s.errorMsg.Set("")
			if key != "" {
				s.authKeyDraft.Set("")
			}
			s.applyStatus(st)
		})
	}()
}

// disconnect closes the embedded node, keeping its state directory and the
// saved auth key for the next connect.
func (s *tailscaleState) disconnect() {
	s.mu.Lock()
	s.generation++
	gen := s.generation
	svc := s.svc
	s.svc = nil
	s.mu.Unlock()
	s.busy.Set(true)
	s.errorMsg.Set("")
	go func() {
		var err error
		if svc != nil {
			err = svc.Close()
		}
		s.app.post(func() {
			if !s.current(gen) {
				return
			}
			s.busy.Set(false)
			if err != nil {
				s.errorMsg.Set(err.Error())
			} else {
				s.errorMsg.Set("")
			}
			s.applyStatus(tailscale.Status{State: tailscale.StateNotConnected})
		})
	}()
}

// logout signs the embedded node out, wipes its node state and clears the
// vault-stored auth key.
func (s *tailscaleState) logout() {
	s.mu.Lock()
	s.generation++
	gen := s.generation
	svc := s.svc
	s.svc = nil
	s.mu.Unlock()
	s.busy.Set(true)
	s.errorMsg.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(s.app.ctx, 15*time.Second)
		defer cancel()
		var logoutErr error
		if svc != nil {
			logoutErr = svc.Logout(ctx)
		}
		var clearErr error
		if s.app.vault != nil {
			clearErr = s.app.vault.ClearTailscaleAuthKey(s.app.ctx)
		}
		s.app.post(func() {
			if !s.current(gen) {
				return
			}
			s.busy.Set(false)
			s.hasStoredKey.Set(false)
			s.authKeyDraft.Set("")
			switch {
			case logoutErr != nil:
				s.errorMsg.Set(logoutErr.Error())
			case clearErr != nil:
				s.errorMsg.Set("Could not clear the Tailscale auth key: " + clearErr.Error())
			default:
				s.errorMsg.Set("")
			}
			s.applyStatus(tailscale.Status{State: tailscale.StateNotConnected})
		})
	}()
}

// fetchNodes asks the live node for its current peer list.
func (s *tailscaleState) fetchNodes() ([]tailscale.Node, error) {
	if !s.isSupported() {
		return nil, errors.New(tailscaleUnsupported)
	}
	s.mu.Lock()
	svc := s.svc
	state := s.state
	s.mu.Unlock()
	if svc == nil || state != tailscale.StateConnected {
		return nil, errors.New(tailscaleNotRunning)
	}
	ctx, cancel := context.WithTimeout(s.app.ctx, 10*time.Second)
	defer cancel()
	st, err := svc.Status(ctx)
	if err != nil {
		return nil, err
	}
	return sortTailscaleNodes(st.Nodes), nil
}

// --- helpers ---

// copyNodeInfo copies this node's Tailscale addresses to the clipboard.
func (s *tailscaleState) copyNodeInfo() {
	text := tailscaleNodeInfoText(s.status.Peek())
	if text == "" {
		return
	}
	if s.app.uiCtx != nil {
		s.app.uiCtx.WriteClipboard(text)
	}
}

// openAuthURL opens the node's Tailscale sign-in URL in the user's browser.
func (s *tailscaleState) openAuthURL() {
	url := strings.TrimSpace(s.authURL.Peek())
	if url == "" {
		return
	}
	if s.app.uiCtx != nil {
		s.app.uiCtx.OpenURL(url)
	}
}

func tailscaleNodeInfoText(st tailscale.Status) string {
	var lines []string
	if st.IPv4 != "" {
		lines = append(lines, "IPv4: "+st.IPv4)
	}
	if st.IPv6 != "" {
		lines = append(lines, "IPv6: "+st.IPv6)
	}
	return strings.Join(lines, "\n")
}

func sortTailscaleNodes(nodes []tailscale.Node) []tailscale.Node {
	if len(nodes) == 0 {
		return nil
	}
	out := slices.Clone(nodes)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return strings.ToLower(tailscaleNodeTitle(out[i])) < strings.ToLower(tailscaleNodeTitle(out[j]))
	})
	return out
}

func tailscaleNodeTitle(node tailscale.Node) string {
	switch {
	case node.HostName != "":
		return node.HostName
	case node.DNSName != "":
		return node.DNSName
	case node.ID != "":
		return node.ID
	}
	return "Unknown machine"
}

func tailscaleNodeIPv4(node tailscale.Node) string {
	for _, ip := range node.IPs {
		if strings.Contains(ip, ":") {
			continue
		}
		if net.ParseIP(ip) != nil {
			return ip
		}
	}
	return ""
}

// tailscaleNodeHost is the address that fills the server host field.
func tailscaleNodeHost(node tailscale.Node) string {
	if ip := tailscaleNodeIPv4(node); ip != "" {
		return ip
	}
	if len(node.IPs) > 0 {
		return node.IPs[0]
	}
	return node.DNSName
}

func tailscaleStateLabel(state tailscale.State) string {
	switch state {
	case tailscale.StateConnected:
		return "Connected"
	case tailscale.StateConnecting:
		return "Connecting"
	case tailscale.StateNeedsLogin:
		return "Needs login"
	case tailscale.StateNeedsApproval:
		return "Needs approval"
	case tailscale.StateUnsupported:
		return "Unsupported"
	default:
		return "Not connected"
	}
}
