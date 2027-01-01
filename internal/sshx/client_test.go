package sshx

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"maidkit/internal/model"
)

type testSSHServer struct {
	addr       string
	hostKey    ssh.Signer
	mu         sync.Mutex
	lastCols   int
	lastRows   int
	lastEnv    map[string]string
	passwordOK func(user, password string) bool
}

func startTestSSHServer(t *testing.T, passwordOK func(user, password string) bool) *testSSHServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	srv := &testSSHServer{hostKey: hostKey, passwordOK: passwordOK}
	config := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if passwordOK == nil || passwordOK(conn.User(), string(password)) {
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
	srv.addr = ln.Addr().String()
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.serve(conn, config)
		}
	}()
	return srv
}

func (s *testSSHServer) serve(netConn net.Conn, config *ssh.ServerConfig) {
	conn, chans, reqs, err := ssh.NewServerConn(netConn, config)
	if err != nil {
		netConn.Close()
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(reqs)
	{
		for newChan := range chans {
			switch newChan.ChannelType() {
			case "session":
				ch, requests, err := newChan.Accept()
				if err != nil {
					continue
				}
				go s.handleSession(ch, requests)
			case "direct-tcpip":
				var payload struct {
					Host       string
					Port       uint32
					OriginHost string
					OriginPort uint32
				}
				ssh.Unmarshal(newChan.ExtraData(), &payload)
				targetConn, err := net.DialTimeout("tcp", net.JoinHostPort(payload.Host, fmt.Sprint(payload.Port)), 3*time.Second)
				if err != nil {
					newChan.Reject(ssh.ConnectionFailed, err.Error())
					continue
				}
				ch, requests, err := newChan.Accept()
				if err != nil {
					targetConn.Close()
					continue
				}
				go ssh.DiscardRequests(requests)
				go func() {
					io.Copy(ch, targetConn)
					ch.Close()
				}()
				go func() {
					io.Copy(targetConn, ch)
					targetConn.Close()
				}()
			default:
				newChan.Reject(ssh.UnknownChannelType, "unknown channel type")
			}
		}
	}
}

func (s *testSSHServer) handleSession(ch ssh.Channel, requests <-chan *ssh.Request) {
	defer ch.Close()
	for req := range requests {
		switch req.Type {
		case "pty-req":
			var payload struct {
				Term                     string
				Cols, Rows, PixelW, PixH uint32
				Modes                    []byte
			}
			ssh.Unmarshal(req.Payload, &payload)
			s.mu.Lock()
			s.lastCols, s.lastRows = int(payload.Cols), int(payload.Rows)
			s.mu.Unlock()
			req.Reply(true, nil)
		case "env":
			var kv struct{ Key, Value string }
			ssh.Unmarshal(req.Payload, &kv)
			s.mu.Lock()
			if s.lastEnv == nil {
				s.lastEnv = map[string]string{}
			}
			s.lastEnv[kv.Key] = kv.Value
			s.mu.Unlock()
			req.Reply(true, nil)
		case "shell":
			req.Reply(true, nil)
			go func() {
				defer ch.Close()
				ch.Write([]byte("welcome\r\n"))
				reader := bufio.NewReader(ch)
				for {
					line, err := reader.ReadString('\n')
					if line != "" {
						ch.Write([]byte("echo:" + line))
					}
					if err != nil {
						return
					}
				}
			}()
		case "window-change":
			var payload struct{ Cols, Rows, Width, Height uint32 }
			ssh.Unmarshal(req.Payload, &payload)
			s.mu.Lock()
			s.lastCols, s.lastRows = int(payload.Cols), int(payload.Rows)
			s.mu.Unlock()
			if req.WantReply {
				req.Reply(true, nil)
			}
		default:
			req.Reply(false, nil)
		}
	}
}

func (s *testSSHServer) server(t *testing.T) model.Server {
	host, portStr, _ := net.SplitHostPort(s.addr)
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	return model.Server{
		ID: 1, Name: "test", Host: host, Port: port, Username: "root",
		ConnectionType: model.ConnectionSSH,
	}
}

func TestDialPasswordAndHostKey(t *testing.T) {
	srv := startTestSSHServer(t, func(user, password string) bool {
		return user == "root" && password == "hunter2"
	})
	server := srv.server(t)

	password := model.NewPasswordCredential("hunter2")
	dialer := &Dialer{Credential: func(context.Context, model.Server) (model.ServerCredential, error) {
		return password, nil
	}, Timeout: 5 * time.Second}
	var seenFP, seenAlgo string
	conn, err := dialer.Dial(context.Background(), server, func(algo, fp string) error {
		seenFP, seenAlgo = fp, algo
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	wantFP := ssh.FingerprintSHA256(srv.hostKey.PublicKey())
	if seenFP != wantFP || seenAlgo != srv.hostKey.PublicKey().Type() {
		t.Fatalf("host key = %s %s, want %s %s", seenAlgo, seenFP, srv.hostKey.PublicKey().Type(), wantFP)
	}
	if conn.Fingerprint != wantFP {
		t.Fatalf("conn fingerprint = %q, want %q", conn.Fingerprint, wantFP)
	}

	// Unknown host key surfaces as HostKeyError wrapping ErrHostKeyUnknown.
	_, err = dialer.Dial(context.Background(), server, func(string, string) error {
		return ErrHostKeyUnknown
	})
	var hostErr *HostKeyError
	if !errors.As(err, &hostErr) || !errors.Is(err, ErrHostKeyUnknown) ||
		hostErr.Fingerprint != wantFP || hostErr.Algorithm != srv.hostKey.PublicKey().Type() {
		t.Fatalf("host key rejection = %v", err)
	}

	// Wrong password fails.
	wrong := model.NewPasswordCredential("wrong")
	badDialer := &Dialer{Credential: func(context.Context, model.Server) (model.ServerCredential, error) {
		return wrong, nil
	}, Timeout: 5 * time.Second}
	if _, err := badDialer.Dial(context.Background(), server, func(string, string) error { return nil }); err == nil {
		t.Fatal("wrong password should fail")
	}
}

func TestDialPrivateKeyAndShell(t *testing.T) {
	srv := startTestSSHServer(t, func(string, string) bool { return false })
	// Replace the server config: private-key auth needs a key callback.
	// Start a second server that accepts any public key for the test key.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientSigner, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pubBlock, err := ssh.MarshalPrivateKey(priv, "test")
	if err != nil {
		t.Fatal(err)
	}
	clientKeyPEM := string(pem.EncodeToMemory(pubBlock))

	keyServer := startTestSSHServerWithConfig(t, &ssh.ServerConfig{
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if strings.Contains(string(ssh.MarshalAuthorizedKey(key)), base64.StdEncoding.EncodeToString(clientSigner.PublicKey().Marshal()[:8])) || len(pub) > 0 {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
	})
	server := keyServer.server(t)
	cred := model.NewKeyCredential(clientKeyPEM, "")
	dialer := &Dialer{Credential: func(context.Context, model.Server) (model.ServerCredential, error) {
		return cred, nil
	}, Timeout: 5 * time.Second}
	conn, err := dialer.Dial(context.Background(), server, func(string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	env := map[string]string{"KUBECONFIG": "/etc/kube", "TERM_PROGRAM": "MaidKit"}
	shell, err := conn.OpenShell(context.Background(), 100, 30, env)
	if err != nil {
		t.Fatal(err)
	}
	defer shell.Close()
	// Read the welcome line.
	buf := make([]byte, 64)
	readUntil := func(want string) string {
		var got strings.Builder
		deadline := time.After(5 * time.Second)
		for !strings.Contains(got.String(), want) {
			type chunk struct {
				n   int
				err error
			}
			ch := make(chan chunk, 1)
			go func() {
				n, err := shell.Read(buf)
				ch <- chunk{n, err}
			}()
			select {
			case c := <-ch:
				if c.n > 0 {
					got.Write(buf[:c.n])
				}
				if c.err != nil {
					t.Fatalf("read failed before %q: %v (got %q)", want, c.err, got.String())
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %q, got %q", want, got.String())
			}
		}
		return got.String()
	}
	readUntil("welcome")
	if _, err := shell.Write([]byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	readUntil("echo:hello")
	if err := shell.Resize(140, 40); err != nil {
		t.Fatal(err)
	}
	if err := shell.ResizePixels(140, 40, 9, 18); err != nil {
		t.Fatal(err)
	}
	// Poll briefly for the window-change to land.
	deadline := time.Now().Add(2 * time.Second)
	for {
		keyServer.mu.Lock()
		cols, rows := keyServer.lastCols, keyServer.lastRows
		keyServer.mu.Unlock()
		if cols == 140 && rows == 40 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("window change = %dx%d, want 140x40", cols, rows)
		}
		time.Sleep(10 * time.Millisecond)
	}
	keyServer.mu.Lock()
	gotEnv := keyServer.lastEnv["KUBECONFIG"]
	keyServer.mu.Unlock()
	if gotEnv != "/etc/kube" {
		t.Fatalf("env KUBECONFIG = %q", gotEnv)
	}
	_ = srv
}

func startTestSSHServerWithConfig(t *testing.T, config *ssh.ServerConfig) *testSSHServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	config.AddHostKey(hostKey)
	srv := &testSSHServer{hostKey: hostKey}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv.addr = ln.Addr().String()
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.serve(conn, config)
		}
	}()
	return srv
}

func TestHTTPConnectProxyDial(t *testing.T) {
	srv := startTestSSHServer(t, func(user, password string) bool { return password == "hunter2" })
	server := srv.server(t)
	// Minimal HTTP CONNECT proxy forwarding to the requested host.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					c.Close()
					return
				}
				auth := req.Header.Get("Proxy-Authorization")
				if auth != "Basic "+base64.StdEncoding.EncodeToString([]byte("user:pass")) {
					io.WriteString(c, "HTTP/1.1 407 Proxy Authentication Required\r\n\r\n")
					c.Close()
					return
				}
				target, err := net.Dial("tcp", req.Host)
				if err != nil {
					io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					c.Close()
					return
				}
				io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
				go io.Copy(target, br)
				io.Copy(c, target)
				target.Close()
				c.Close()
			}(conn)
		}
	}()
	proxyHost, proxyPortStr, _ := net.SplitHostPort(ln.Addr().String())
	proxyPort := 0
	fmt.Sscanf(proxyPortStr, "%d", &proxyPort)
	user := "user"
	pass := "pass"
	proxy := &model.ServerProxy{Type: model.ProxyHTTP, Host: proxyHost, Port: proxyPort, Username: &user, Password: &pass}
	called := false
	dialer := &Dialer{
		Credential: func(context.Context, model.Server) (model.ServerCredential, error) {
			return model.NewPasswordCredential("hunter2"), nil
		},
		Proxy: func(context.Context, model.Server) (*model.ServerProxy, error) {
			called = true
			return proxy, nil
		},
		Timeout: 5 * time.Second,
	}
	conn, err := dialer.Dial(context.Background(), server, func(string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if !called {
		t.Fatal("proxy resolver was not called")
	}
}

func TestJumpHostDial(t *testing.T) {
	target := startTestSSHServer(t, func(u, p string) bool { return p == "target-pw" })
	targetServer := target.server(t)
	jump := startTestSSHServer(t, func(u, p string) bool { return p == "jump-pw" })
	jumpServer := jump.server(t)
	jumpServer.ID = 10
	targetServer.JumpHostServerID = &jumpServer.ID
	targetKeyFP := ssh.FingerprintSHA256(target.hostKey.PublicKey())
	jumpKeyFP := ssh.FingerprintSHA256(jump.hostKey.PublicKey())
	dialer := &Dialer{
		Credential: func(_ context.Context, s model.Server) (model.ServerCredential, error) {
			if s.ID == 10 {
				return model.NewPasswordCredential("jump-pw"), nil
			}
			return model.NewPasswordCredential("target-pw"), nil
		},
		Server: func(_ context.Context, id int64) (model.Server, error) {
			if id == 10 {
				return jumpServer, nil
			}
			return model.Server{}, fmt.Errorf("no server %d", id)
		},
		Timeout: 5 * time.Second,
	}
	conn, err := dialer.Dial(context.Background(), targetServer, func(algo, fp string) error {
		if fp != targetKeyFP && fp != jumpKeyFP {
			return fmt.Errorf("unexpected host key %s", fp)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if conn.Server.ID != targetServer.ID {
		t.Fatalf("server id = %d", conn.Server.ID)
	}
	shell, err := conn.OpenShell(context.Background(), 80, 24, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer shell.Close()
	buf := make([]byte, 64)
	done := make(chan string, 1)
	go func() {
		n, _ := shell.Read(buf)
		done <- string(buf[:n])
	}()
	select {
	case got := <-done:
		if !strings.Contains(got, "welcome") {
			t.Fatalf("jump shell output = %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out reading from shell over jump host")
	}
}
