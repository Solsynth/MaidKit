package sshx

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
)

// Forward is an active local-to-remote TCP port forward over an SSH Conn.
type Forward struct {
	BindAddr   string
	TargetAddr string
	listener   net.Listener
	closeOnce  sync.Once
	wg         sync.WaitGroup
}

// Addr returns the bound local listener address (e.g. "127.0.0.1:54321").
func (f *Forward) Addr() string {
	if f == nil || f.listener == nil {
		return ""
	}
	return f.listener.Addr().String()
}

// Port returns the bound local TCP port, or 0 if unavailable.
func (f *Forward) Port() int {
	if f == nil || f.listener == nil {
		return 0
	}
	if tcp, ok := f.listener.Addr().(*net.TCPAddr); ok {
		return tcp.Port
	}
	return 0
}

// Close stops accepting new connections and waits briefly for the accept loop
// to exit. Active proxied connections are closed when the underlying SSH
// client closes or they finish.
func (f *Forward) Close() error {
	if f == nil {
		return nil
	}
	var err error
	f.closeOnce.Do(func() {
		if f.listener != nil {
			err = f.listener.Close()
		}
	})
	return err
}

// ForwardLocal binds a local TCP listener on bindAddr (e.g. "127.0.0.1:0" for
// an ephemeral loopback port) and forwards every accepted connection to
// targetAddr (e.g. "127.0.0.1:8747") through the SSH connection.
func (c *Conn) ForwardLocal(bindAddr, targetAddr string) (*Forward, error) {
	if c == nil || c.Client == nil {
		return nil, errors.New("ssh: connection is closed")
	}
	if bindAddr == "" {
		bindAddr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return nil, fmt.Errorf("ssh: listen %s: %w", bindAddr, err)
	}
	fwd := &Forward{
		BindAddr:   ln.Addr().String(),
		TargetAddr: targetAddr,
		listener:   ln,
	}
	fwd.wg.Add(1)
	go func() {
		defer fwd.wg.Done()
		for {
			localConn, err := ln.Accept()
			if err != nil {
				return
			}
			go pipeForward(c, localConn, targetAddr)
		}
	}()
	return fwd, nil
}

func pipeForward(c *Conn, localConn net.Conn, targetAddr string) {
	defer localConn.Close()
	remoteConn, err := c.Client.Dial("tcp", targetAddr)
	if err != nil {
		return
	}
	defer remoteConn.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(remoteConn, localConn)
		if cw, ok := remoteConn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(localConn, remoteConn)
		if cw, ok := localConn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	wg.Wait()
}
