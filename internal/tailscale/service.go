// Package tailscale embeds a Tailscale node via tsnet for reaching tailnet
// SSH hosts and reading tailnet status/nodes.
package tailscale

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tsnet"
)

// State is the user-visible node state mapped from Tailscale's backend state.
type State string

const (
	StateConnected     State = "connected"
	StateConnecting    State = "connecting"
	StateNeedsLogin    State = "needsLogin"
	StateNeedsApproval State = "needsApproval"
	StateNotConnected  State = "notConnected"
	StateUnsupported   State = "unsupported"
)

// Node is one machine visible on the tailnet.
type Node struct {
	ID       string
	HostName string
	DNSName  string
	OS       string
	IPs      []string
	Online   bool
	LastSeen time.Time
}

// Status is the embedded node's connection state and visible nodes.
type Status struct {
	State   State
	IPv4    string
	IPv6    string
	AuthURL string
	Error   string
	Nodes   []Node
}

// Supported reports whether the embedded node runs on this platform.
func Supported() bool {
	return runtime.GOOS == "darwin" || runtime.GOOS == "linux"
}

// IsTailnetAddress reports whether host lies in a Tailscale address range or
// is a MagicDNS name.
func IsTailnetAddress(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]"))), ".")
	if h == "" {
		return false
	}
	if strings.HasSuffix(h, ".ts.net") {
		return true
	}
	ip, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	ula := netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	return cgnat.Contains(ip) || ula.Contains(ip)
}

// MapBackendState maps ipnstate BackendState names onto the UI states.
func MapBackendState(state string) State {
	switch state {
	case "Running":
		return StateConnected
	case "Starting", "NoState":
		return StateConnecting
	case "NeedsLogin":
		return StateNeedsLogin
	case "NeedsMachineAuth":
		return StateNeedsApproval
	default:
		return StateNotConnected
	}
}

// ParseStatus converts a tsnet status into the app's compact Status.
func ParseStatus(raw *ipnstate.Status) Status {
	st := Status{State: StateNotConnected}
	if raw == nil {
		return st
	}
	st.State = MapBackendState(raw.BackendState)
	st.AuthURL = raw.AuthURL
	if len(raw.Health) > 0 {
		st.Error = strings.Join(raw.Health, "; ")
	}
	for _, addr := range raw.TailscaleIPs {
		if addr.Is4() && st.IPv4 == "" {
			st.IPv4 = addr.String()
		} else if addr.Is6() && st.IPv6 == "" {
			st.IPv6 = addr.String()
		}
	}
	for _, peer := range raw.Peer {
		if peer == nil {
			continue
		}
		node := Node{
			ID:       string(peer.ID),
			HostName: peer.HostName,
			DNSName:  strings.TrimSuffix(peer.DNSName, "."),
			OS:       peer.OS,
			Online:   peer.Online,
			LastSeen: peer.LastSeen,
		}
		for _, addr := range peer.TailscaleIPs {
			node.IPs = append(node.IPs, addr.String())
		}
		if node.HostName == "" {
			node.HostName = node.DNSName
		}
		st.Nodes = append(st.Nodes, node)
	}
	sort.SliceStable(st.Nodes, func(i, j int) bool {
		if st.Nodes[i].Online != st.Nodes[j].Online {
			return st.Nodes[i].Online
		}
		return strings.ToLower(st.Nodes[i].HostName) < strings.ToLower(st.Nodes[j].HostName)
	})
	return st
}

// Service owns the process's embedded Tailscale node.
type Service struct {
	Dir string

	mu      sync.Mutex
	server  *tsnet.Server
	authKey string
	closed  bool
}

// New returns a Service storing node state under dir/tailscale.
func New(dir string) *Service {
	return &Service{Dir: filepath.Join(dir, "tailscale")}
}

// Start connects the node without waiting for it to reach Running, so the
// caller can surface a login URL. An empty authKey reuses persisted state.
func (s *Service) Start(ctx context.Context, authKey string) (Status, error) {
	if !Supported() {
		return Status{State: StateUnsupported, Error: "Tailscale is supported on macOS and Linux only"}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.startLocked(authKey); err != nil {
		return Status{State: StateNotConnected, Error: err.Error()}, err
	}
	return s.statusLocked(ctx)
}

// Up starts the node and waits until it is running and has an IP.
func (s *Service) Up(ctx context.Context, authKey string) (Status, error) {
	if !Supported() {
		return Status{State: StateUnsupported, Error: "Tailscale is supported on macOS and Linux only"}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.startLocked(authKey); err != nil {
		return Status{State: StateNotConnected, Error: err.Error()}, err
	}
	if _, err := s.server.Up(ctx); err != nil {
		st, _ := s.statusLocked(ctx)
		st.Error = err.Error()
		return st, err
	}
	return s.statusLocked(ctx)
}

func (s *Service) startLocked(authKey string) error {
	if s.closed {
		return errors.New("tailscale: service is closed")
	}
	if s.server != nil {
		if strings.TrimSpace(authKey) != "" {
			// Auth keys are only used when the node needs to log in again;
			// tsnet reads AuthKey at server construction.
			return nil
		}
		return nil
	}
	authKey = strings.TrimSpace(authKey)
	s.authKey = authKey
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	srv := &tsnet.Server{
		Dir:      s.Dir,
		Hostname: "MaidKit",
		AuthKey:  authKey,
	}
	if err := srv.Start(); err != nil {
		return err
	}
	s.server = srv
	return nil
}

// Status reads the embedded node's current state.
func (s *Service) Status(ctx context.Context) (Status, error) {
	if !Supported() {
		return Status{State: StateUnsupported, Error: "Tailscale is supported on macOS and Linux only"}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server == nil {
		return Status{State: StateNotConnected}, nil
	}
	return s.statusLocked(ctx)
}

func (s *Service) statusLocked(ctx context.Context) (Status, error) {
	client, err := s.server.LocalClient()
	if err != nil {
		return Status{State: StateNotConnected, Error: err.Error()}, err
	}
	raw, err := client.Status(ctx)
	if err != nil {
		return Status{State: StateNotConnected, Error: err.Error()}, err
	}
	st := ParseStatus(raw)
	return st, nil
}

// Dial opens a connection through the embedded Tailscale node.
func (s *Service) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	if !Supported() {
		return nil, errors.New("tailscale: not supported on this platform")
	}
	s.mu.Lock()
	if s.server == nil {
		if err := s.startLocked(s.authKey); err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	srv := s.server
	s.mu.Unlock()
	return srv.Dial(ctx, network, address)
}

// Close shuts the embedded node down.
func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.server == nil {
		return nil
	}
	err := s.server.Close()
	s.server = nil
	return err
}

// Logout closes the node and removes its persisted state so the next Start
// signs in as a new node.
func (s *Service) Logout(ctx context.Context) error {
	s.mu.Lock()
	s.closed = false
	var err error
	if s.server != nil {
		err = s.server.Close()
		s.server = nil
	}
	s.authKey = ""
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("tailscale: close: %w", err)
	}
	if strings.TrimSpace(s.Dir) != "" {
		if rerr := os.RemoveAll(s.Dir); rerr != nil {
			return rerr
		}
	}
	return nil
}
