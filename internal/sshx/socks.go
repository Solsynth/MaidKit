package sshx

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// SocksForward is a local SOCKS5 proxy whose outbound connections are dialled
// from the SSH server, so names resolve on the remote network.
type SocksForward struct {
	BindAddr  string
	listener  net.Listener
	conn      *Conn
	closeOnce sync.Once
}

// Addr returns the bound local listener address.
func (f *SocksForward) Addr() string {
	if f == nil || f.listener == nil {
		return ""
	}
	return f.listener.Addr().String()
}

// Port returns the bound local TCP port.
func (f *SocksForward) Port() int {
	if f == nil || f.listener == nil {
		return 0
	}
	if tcp, ok := f.listener.Addr().(*net.TCPAddr); ok {
		return tcp.Port
	}
	return 0
}

// Close stops the SOCKS5 listener.
func (f *SocksForward) Close() error {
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

// ForwardLocalSocks5 binds a local SOCKS5 proxy on bindAddr (default
// 127.0.0.1:0) that proxies CONNECT requests through this SSH connection.
func (c *Conn) ForwardLocalSocks5(bindAddr string) (*SocksForward, error) {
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
	fwd := &SocksForward{BindAddr: ln.Addr().String(), listener: ln, conn: c}
	go func() {
		for {
			local, err := ln.Accept()
			if err != nil {
				return
			}
			go fwd.serve(local)
		}
	}()
	return fwd, nil
}

func (f *SocksForward) serve(local net.Conn) {
	defer local.Close()
	_ = local.SetDeadline(time.Now().Add(30 * time.Second))
	destHost, destPort, err := socks5Handshake(local)
	if err != nil {
		return
	}
	remote, err := f.conn.Client.Dial("tcp", net.JoinHostPort(destHost, strconv.Itoa(destPort)))
	if err != nil {
		writeSocksReply(local, 0x05, nil)
		return
	}
	defer remote.Close()
	if err := writeSocksReply(local, 0x00, remote.LocalAddr()); err != nil {
		return
	}
	_ = local.SetDeadline(time.Time{})
	pipeConns(local, remote)
}

func socks5Handshake(rw io.ReadWriter) (string, int, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(rw, head); err != nil {
		return "", 0, err
	}
	if head[0] != 5 {
		return "", 0, fmt.Errorf("socks5: unsupported version %d", head[0])
	}
	methods := make([]byte, int(head[1]))
	if _, err := io.ReadFull(rw, methods); err != nil {
		return "", 0, err
	}
	ok := false
	for _, m := range methods {
		if m == 0x00 {
			ok = true
			break
		}
	}
	if !ok {
		_, _ = rw.Write([]byte{5, 0xff})
		return "", 0, errors.New("socks5: no acceptable auth method")
	}
	if _, err := rw.Write([]byte{5, 0x00}); err != nil {
		return "", 0, err
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(rw, req); err != nil {
		return "", 0, err
	}
	if req[0] != 5 || req[1] != 1 {
		writeSocksReply(rw, 0x07, nil)
		return "", 0, errors.New("socks5: only CONNECT is supported")
	}
	var host string
	switch req[3] {
	case 0x01:
		addr := make([]byte, 4)
		if _, err := io.ReadFull(rw, addr); err != nil {
			return "", 0, err
		}
		host = net.IP(addr).String()
	case 0x03:
		lenBuf := make([]byte, 1)
		if _, err := io.ReadFull(rw, lenBuf); err != nil {
			return "", 0, err
		}
		name := make([]byte, int(lenBuf[0]))
		if _, err := io.ReadFull(rw, name); err != nil {
			return "", 0, err
		}
		host = string(name)
	case 0x04:
		addr := make([]byte, 16)
		if _, err := io.ReadFull(rw, addr); err != nil {
			return "", 0, err
		}
		host = net.IP(addr).String()
	default:
		writeSocksReply(rw, 0x08, nil)
		return "", 0, errors.New("socks5: unsupported address type")
	}
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(rw, portBuf); err != nil {
		return "", 0, err
	}
	port := int(binary.BigEndian.Uint16(portBuf))
	if host == "" || port <= 0 || port > 65535 {
		writeSocksReply(rw, 0x01, nil)
		return "", 0, errors.New("socks5: invalid destination")
	}
	return host, port, nil
}

func writeSocksReply(w io.Writer, rep byte, addr net.Addr) error {
	ip := net.IPv4zero
	port := 0
	if tcp, ok := addr.(*net.TCPAddr); ok && tcp != nil {
		if tcp.IP != nil {
			ip = tcp.IP
		}
		port = tcp.Port
	}
	reply := []byte{5, rep, 0, 1, 0, 0, 0, 0, 0, 0}
	if v4 := ip.To4(); v4 != nil {
		copy(reply[4:8], v4)
	} else if v6 := ip.To16(); v6 != nil {
		reply = []byte{5, rep, 0, 4}
		reply = append(reply, v6...)
		reply = append(reply, 0, 0)
	}
	binary.BigEndian.PutUint16(reply[len(reply)-2:], uint16(port))
	_, err := w.Write(reply)
	return err
}

var _ = context.Background
