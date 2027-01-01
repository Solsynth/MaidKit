package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/sshx"
	"maidkit/internal/tailscale"
)

// sshDialer resolves credentials, proxies and jump hosts from the app's
// unlocked store for sshx.Dialer.
type sshDialer struct{ a *App }

func (d *sshDialer) credential(ctx context.Context, server model.Server) (model.ServerCredential, error) {
	return d.a.store.CredentialForServer(ctx, server)
}

func (d *sshDialer) proxy(ctx context.Context, server model.Server) (*model.ServerProxy, error) {
	return d.a.store.ProxyForServer(ctx, server)
}

func (d *sshDialer) server(ctx context.Context, id int64) (model.Server, error) {
	return d.a.store.ServerByID(ctx, id)
}

// connect dials server, enforcing pinned host keys (trust-on-first-use when
// none is stored yet). It returns the live connection.
func (d *sshDialer) connect(ctx context.Context, server model.Server) (*sshx.Conn, error) {
	dialer := &sshx.Dialer{
		Credential: d.credential,
		Proxy:      d.proxy,
		Server:     d.server,
		Challenge:  d.a.askAuthChallenge,
		BaseDial:   d.baseDial,
	}
	expected := ""
	if server.HostKeyFingerprint != nil {
		expected = *server.HostKeyFingerprint
	}
	conn, err := dialer.Dial(ctx, server, func(algo, fp string) error {
		if expected == "" {
			return nil
		}
		if fp != expected {
			return fmt.Errorf("host key changed: expected %s, got %s %s", expected, algo, fp)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if expected == "" && conn.Fingerprint != "" {
		if err := d.a.store.RememberHostKey(ctx, server.ID, conn.Algorithm, conn.Fingerprint); err == nil {
			d.a.post(func() { d.a.refreshData() })
		}
	}
	return conn, nil
}

// baseDial routes tailnet destinations through the embedded Tailscale node
// and every other address through the system dialer.
func (d *sshDialer) baseDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = strings.Trim(addr, "[]")
	}
	if tailscale.IsTailnetAddress(host) {
		return d.a.dialTailscale(ctx, network, addr)
	}
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

// dialTailscale opens a connection through the running embedded Tailscale
// node, or explains how to connect it.
func (a *App) dialTailscale(ctx context.Context, network, addr string) (net.Conn, error) {
	if a.tailscale == nil {
		return nil, errors.New(tailscaleNotRunning)
	}
	svc, err := a.tailscale.connectedService()
	if err != nil {
		return nil, err
	}
	return svc.Dial(ctx, network, addr)
}
