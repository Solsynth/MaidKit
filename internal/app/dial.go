package app

import (
	"context"
	"fmt"

	"maidkit/internal/model"
	"maidkit/internal/sshx"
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
