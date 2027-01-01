package sshx

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"
)

// RemoteForward is an SSH remote (-R) TCP forward: the server listens on
// BindAddr and each accepted connection is dialled to TargetAddr from this
// machine.
type RemoteForward struct {
	BindAddr   string
	TargetAddr string
	listener   net.Listener
	closeOnce  sync.Once
}

// Addr returns the remote listener address.
func (f *RemoteForward) Addr() string {
	if f == nil || f.listener == nil {
		return ""
	}
	return f.listener.Addr().String()
}

// Close stops accepting new remote connections.
func (f *RemoteForward) Close() error {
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

// ForwardRemote asks the SSH server to listen on bindHost:bindPort and forward
// every incoming connection to targetHost:targetPort on the local machine.
func (c *Conn) ForwardRemote(bindHost string, bindPort int, targetHost string, targetPort int) (*RemoteForward, error) {
	if c == nil || c.Client == nil {
		return nil, errors.New("ssh: connection is closed")
	}
	if targetHost == "" || targetPort <= 0 || targetPort > 65535 {
		return nil, fmt.Errorf("ssh: invalid remote-forward target %q:%d", targetHost, targetPort)
	}
	if bindPort < 0 || bindPort > 65535 {
		return nil, fmt.Errorf("ssh: invalid remote-forward bind port %d", bindPort)
	}
	if bindHost == "" {
		bindHost = "127.0.0.1"
	}
	addr := net.JoinHostPort(bindHost, strconv.Itoa(bindPort))
	ln, err := c.Client.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("ssh: remote listen %s: %w", addr, err)
	}
	target := net.JoinHostPort(targetHost, strconv.Itoa(targetPort))
	fwd := &RemoteForward{
		BindAddr:   ln.Addr().String(),
		TargetAddr: target,
		listener:   ln,
	}
	go func() {
		for {
			remoteConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(src net.Conn) {
				defer src.Close()
				local, err := net.DialTimeout("tcp", target, 10*time.Second)
				if err != nil {
					return
				}
				defer local.Close()
				pipeConns(src, local)
			}(remoteConn)
		}
	}()
	return fwd, nil
}

func pipeConns(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		copyAndHalfClose(b, a)
	}()
	go func() {
		defer wg.Done()
		copyAndHalfClose(a, b)
	}()
	wg.Wait()
}

func copyAndHalfClose(dst, src net.Conn) {
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			if cw, ok := dst.(interface{ CloseWrite() error }); ok {
				_ = cw.CloseWrite()
			}
			return
		}
	}
}
