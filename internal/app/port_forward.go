package app

import (
	"fmt"
	"io"
	"net"
	"strconv"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
)

// portForwardSpec identifies a forward by its user-visible parameters so the
// same preset is not started twice.
func portForwardSpec(cfg model.PortForwardConfig) string {
	return fmt.Sprintf("%s|%s|%s|%d|%s|%d", cfg.Direction, cfg.Kind,
		cfg.BindHost, cfg.BindPort, cfg.TargetHost, cfg.TargetPort)
}

// startPortForward opens one local/remote TCP or local SOCKS5 forward through
// the server's active SSH connection.
func (a *App) startPortForward(serverID int64, cfg model.PortForwardConfig) error {
	if err := cfg.Normalize(); err != nil {
		return err
	}
	m := a.metricFor(serverID)
	conn := m.getConn()
	if conn == nil {
		return fmt.Errorf("connect to the server over SSH before creating a port forward")
	}
	spec := portForwardSpec(cfg)
	for _, it := range m.forwards.Peek() {
		if !it.System && it.Spec == spec {
			return nil
		}
	}
	var closer io.Closer
	var bindAddr, targetAddr, label string
	switch cfg.Kind {
	case model.ForwardSOCKS5:
		fwd, err := conn.ForwardLocalSocks5(net.JoinHostPort(cfg.BindHost, strconv.Itoa(cfg.BindPort)))
		if err != nil {
			return err
		}
		closer = fwd
		bindAddr = fwd.Addr()
		label = "SOCKS5 proxy"
	case model.ForwardTCP:
		target := net.JoinHostPort(cfg.TargetHost, strconv.Itoa(cfg.TargetPort))
		if cfg.Direction == model.ForwardRemote {
			fwd, err := conn.ForwardRemote(cfg.BindHost, cfg.BindPort, cfg.TargetHost, cfg.TargetPort)
			if err != nil {
				return err
			}
			closer = fwd
			bindAddr = fwd.Addr()
			targetAddr = target
			label = "Remote forward"
		} else {
			fwd, err := conn.ForwardLocal(net.JoinHostPort(cfg.BindHost, strconv.Itoa(cfg.BindPort)), target)
			if err != nil {
				return err
			}
			closer = fwd
			bindAddr = fwd.Addr()
			targetAddr = target
			label = "Local forward"
		}
	default:
		return fmt.Errorf("unsupported forward kind %q", cfg.Kind)
	}
	m.fwdSeq++
	item := portForwardItem{
		ID:         fmt.Sprintf("fwd-%d", m.fwdSeq),
		BindAddr:   bindAddr,
		TargetAddr: targetAddr,
		Label:      label,
		Direction:  cfg.Direction,
		Kind:       cfg.Kind,
		Spec:       spec,
		closer:     closer,
	}
	cur := m.forwards.Peek()
	next := append(append([]portForwardItem(nil), cur...), item)
	m.forwards.Set(next)
	return nil
}

// startSavedPortForward starts a stored preset against an active connection.
func (a *App) startSavedPortForward(serverID int64, cfg model.PortForwardConfig) error {
	cfg.ServerID = serverID
	return a.startPortForward(serverID, cfg)
}

// startAutoPortForwards starts every auto-start preset for server when its
// SSH connection comes up. It must run on the main thread.
func (a *App) startAutoPortForwards(server model.Server) {
	if a.store == nil {
		return
	}
	configs, err := a.store.ListPortForwardConfigs(a.ctx, server.ID)
	if err != nil {
		return
	}
	for _, cfg := range configs {
		if !cfg.AutoStart {
			continue
		}
		if err := a.startPortForward(server.ID, cfg); err != nil {
			a.notify(iui.ToneDanger, fmt.Sprintf("Port forward %s failed: %v", cfg.Summary(), err))
		}
	}
}
