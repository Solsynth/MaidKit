package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// PortForwardDirection names whether the listener is local or on the SSH host.
type PortForwardDirection string

const (
	ForwardLocal  PortForwardDirection = "local"
	ForwardRemote PortForwardDirection = "remote"
)

// PortForwardKind names the listener protocol.
type PortForwardKind string

const (
	ForwardTCP    PortForwardKind = "tcp"
	ForwardSOCKS5 PortForwardKind = "socks5"
)

// PortForwardConfig is a saved port-forwarding preset for one server.
type PortForwardConfig struct {
	ID         int64
	ServerID   int64
	Direction  PortForwardDirection
	Kind       PortForwardKind
	BindHost   string
	BindPort   int
	TargetHost string
	TargetPort int
	AutoStart  bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Label returns the human title of the preset.
func (c PortForwardConfig) Label() string {
	if c.Kind == ForwardSOCKS5 {
		return "SOCKS5"
	}
	if c.Direction == ForwardRemote {
		return "Remote"
	}
	return "Local"
}

// Summary is the compact bind → target line shown in lists.
func (c PortForwardConfig) Summary() string {
	if c.Kind == ForwardSOCKS5 {
		return fmt.Sprintf("socks5://%s:%d", c.BindHost, c.BindPort)
	}
	return fmt.Sprintf("%s:%d → %s:%d", c.BindHost, c.BindPort, c.TargetHost, c.TargetPort)
}

// Normalize trims fields and validates the preset's invariants.
func (c *PortForwardConfig) Normalize() error {
	c.BindHost = strings.TrimSpace(c.BindHost)
	c.TargetHost = strings.TrimSpace(c.TargetHost)
	if c.BindHost == "" {
		c.BindHost = "127.0.0.1"
	}
	if c.Direction == "" {
		c.Direction = ForwardLocal
	}
	if c.Kind == "" {
		c.Kind = ForwardTCP
	}
	if c.BindPort < 0 || c.BindPort > 65535 {
		return fmt.Errorf("invalid bind port %d", c.BindPort)
	}
	switch c.Kind {
	case ForwardTCP:
		if c.TargetHost == "" {
			return errors.New("target host is required")
		}
		if c.TargetPort <= 0 || c.TargetPort > 65535 {
			return fmt.Errorf("invalid target port %d", c.TargetPort)
		}
		if c.BindPort <= 0 {
			return errors.New("bind port is required")
		}
	case ForwardSOCKS5:
		if c.Direction != ForwardLocal {
			return errors.New("SOCKS5 forwarding only supports a local listener")
		}
		if c.BindPort <= 0 {
			return errors.New("bind port is required")
		}
		c.TargetHost, c.TargetPort = "", 0
	default:
		return fmt.Errorf("unsupported forward kind %q", c.Kind)
	}
	switch c.Direction {
	case ForwardLocal, ForwardRemote:
	default:
		return fmt.Errorf("unsupported forward direction %q", c.Direction)
	}
	return nil
}
