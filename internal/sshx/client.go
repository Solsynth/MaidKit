// Package sshx dials SSH servers with MaidKit's credential, proxy and
// jump-host rules and opens shell channels that attach to IUF's terminal.
package sshx

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	xproxy "golang.org/x/net/proxy"

	"maidkit/internal/model"
)

const (
	handshakeTimeout = 15 * time.Second
	authTimeout      = 15 * time.Second
	clientIdent      = "SSH-2.0-MaidKit"
)

// HostKeyError reports a rejected host key. When Err is ErrHostKeyUnknown the
// app may ask the user to trust Algorithm/Fingerprint and retry.
type HostKeyError struct {
	Algorithm   string
	Fingerprint string
	Err         error
}

func (e *HostKeyError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("host key %s %s: %v", e.Algorithm, e.Fingerprint, e.Err)
	}
	return fmt.Sprintf("host key %s %s rejected", e.Algorithm, e.Fingerprint)
}

func (e *HostKeyError) Unwrap() error { return e.Err }

// ErrHostKeyUnknown is returned by a HostKeyFunc when a server has no pinned
// host key yet.
var ErrHostKeyUnknown = errors.New("ssh: unknown host key")

// HostKeyFunc decides whether to accept a server's host key. It is called on
// every dial before authentication. Returning ErrHostKeyUnknown lets the
// caller prompt and pin the key.
type HostKeyFunc func(algorithm, fingerprint string) error

// AuthPrompt is one keyboard-interactive prompt shown to the user (second
// factor code, bastion menu, token, ...).
type AuthPrompt struct {
	Text         string
	Obscure      bool
	InitialValue string
}

// AuthChallenge is one keyboard-interactive challenge from the SSH server.
type AuthChallenge struct {
	ServerName  string
	Name        string
	Instruction string
	Prompts     []AuthPrompt
}

// ChallengeFunc asks the user to answer a keyboard-interactive challenge.
// Returning an error (or nil answers) cancels that authentication attempt.
type ChallengeFunc func(AuthChallenge) ([]string, error)

// Dialer dials servers and resolves credentials and jump hosts.
type Dialer struct {
	// Credential decrypts the credential for a server.
	Credential func(ctx context.Context, server model.Server) (model.ServerCredential, error)
	// Proxy decrypts the proxy configuration for a server.
	Proxy func(ctx context.Context, server model.Server) (*model.ServerProxy, error)
	// Server loads a referenced jump host by id.
	Server func(ctx context.Context, id int64) (model.Server, error)
	// Timeout overrides the network handshake timeout (tests use short ones).
	Timeout time.Duration
	// Challenge asks the user to answer non-password keyboard-interactive
	// prompts. Nil only answers prompts recognized as the account password.
	Challenge ChallengeFunc
	// BaseDial overrides the TCP transport used for direct connections (for
	// example a Tailscale tsnet dialer). Nil uses the system resolver.
	BaseDial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Conn is an authenticated SSH client and the hops that keep it alive.
type Conn struct {
	Client      *ssh.Client
	Server      model.Server
	Algorithm   string
	Fingerprint string

	closers []io.Closer
	once    sync.Once
}

// Close closes the client and its jump chain.
func (c *Conn) Close() error {
	var err error
	c.once.Do(func() {
		if c.Client != nil {
			err = c.Client.Close()
		}
		for i := len(c.closers) - 1; i >= 0; i-- {
			if e := c.closers[i].Close(); e != nil && err == nil {
				err = e
			}
		}
	})
	return err
}

// Dial authenticates to server. It resolves a jump-host chain, applies a
// proxy, pins the host key through hostKey and returns a ready client.
func (d *Dialer) Dial(ctx context.Context, server model.Server, hostKey HostKeyFunc) (*Conn, error) {
	return d.dial(ctx, server, hostKey, 0)
}

func (d *Dialer) dial(ctx context.Context, server model.Server, hostKey HostKeyFunc, depth int) (*Conn, error) {
	if depth > 5 {
		return nil, errors.New("ssh: jump host chain is too deep")
	}
	if server.ConnectionType == model.ConnectionSerial {
		return nil, errors.New("serial connections are not supported yet")
	}
	if server.ConnectionType == model.ConnectionMaidCafe {
		return nil, errors.New("MaidCafe terminals are not supported yet")
	}
	var jump *Conn
	var keep []io.Closer
	cleanup := func() {
		for _, c := range keep {
			_ = c.Close()
		}
	}
	if server.JumpHostServerID != nil {
		if d.Server == nil {
			return nil, errors.New("ssh: no jump host resolver")
		}
		jumpServer, err := d.Server(ctx, *server.JumpHostServerID)
		if err != nil {
			return nil, fmt.Errorf("ssh: load jump host: %w", err)
		}
		jump, err = d.dial(ctx, jumpServer, hostKey, depth+1)
		if err != nil {
			return nil, fmt.Errorf("ssh: jump host %s: %w", jumpServer.Name, err)
		}
		keep = append(keep, jump)
	}

	cred := model.NoneCredential()
	if d.Credential != nil {
		var err error
		cred, err = d.Credential(ctx, server)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("ssh: credential: %w", err)
		}
	}
	var proxyCfg *model.ServerProxy
	if d.Proxy != nil && jump == nil {
		var err error
		proxyCfg, err = d.Proxy(ctx, server)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("ssh: proxy: %w", err)
		}
	}

	timeout := d.Timeout
	if timeout == 0 {
		timeout = handshakeTimeout
	}
	addr := net.JoinHostPort(server.Host, strconv.Itoa(server.Port))
	var netConn net.Conn
	var err error
	if jump != nil {
		netConn, err = jump.Client.Dial("tcp", addr)
	} else {
		netConn, err = dialTransport(ctx, "tcp", addr, proxyCfg, timeout, d.BaseDial)
	}
	if err != nil {
		cleanup()
		return nil, err
	}
	keep = append(keep, netConn)

	var algo, fingerprint string
	var keyErr error
	auths, err := authMethods(cred, server.Name, d.Challenge)
	if err != nil {
		cleanup()
		return nil, err
	}
	config := &ssh.ClientConfig{
		User: server.Username,
		Auth: auths,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			algo = key.Type()
			fingerprint = ssh.FingerprintSHA256(key)
			if hostKey != nil {
				if err := hostKey(algo, fingerprint); err != nil {
					keyErr = &HostKeyError{Algorithm: algo, Fingerprint: fingerprint, Err: err}
					return keyErr
				}
			}
			return nil
		},
		ClientVersion: clientIdent,
		Timeout:       timeout,
	}
	// The deadline covers TCP + handshake only; clear it before auth so an
	// interactive authentication can take its time.
	if deadline, ok := ctx.Deadline(); ok {
		_ = netConn.SetDeadline(deadline)
	} else {
		_ = netConn.SetDeadline(time.Now().Add(timeout))
	}
	conn, chans, reqs, err := ssh.NewClientConn(netConn, addr, config)
	if err != nil {
		cleanup()
		if keyErr != nil {
			return nil, keyErr
		}
		return nil, friendlyAuthError(err)
	}
	_ = netConn.SetDeadline(time.Time{})
	client := ssh.NewClient(conn, chans, reqs)
	keep = append(keep[:len(keep)-1], client) // client closes netConn
	return &Conn{
		Client:      client,
		Server:      server,
		Algorithm:   algo,
		Fingerprint: fingerprint,
		closers:     keep,
	}, nil
}

func friendlyAuthError(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "no supported methods remain") {
		return fmt.Errorf("ssh: authentication failed (%s)", msg)
	}
	return err
}

func authMethods(cred model.ServerCredential, serverName string, challenge ChallengeFunc) ([]ssh.AuthMethod, error) {
	switch cred.Type {
	case model.CredentialPassword:
		password := ""
		if cred.Password != nil {
			password = *cred.Password
		}
		answers := ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
			return answerKeyboardChallenge(cred, serverName, challenge, name, instruction, questions, echos)
		})
		return []ssh.AuthMethod{ssh.Password(password), answers}, nil
	case model.CredentialPrivateKey:
		if cred.PrivateKey == nil {
			return nil, errors.New("ssh: private key missing")
		}
		var signer ssh.Signer
		var err error
		if cred.KeyPassphrase != nil && *cred.KeyPassphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(*cred.PrivateKey), []byte(*cred.KeyPassphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(*cred.PrivateKey))
		}
		if err != nil {
			return nil, fmt.Errorf("ssh: parse private key: %w", err)
		}
		methods := []ssh.AuthMethod{ssh.PublicKeys(signer)}
		if challenge != nil {
			methods = append(methods, ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
				return answerKeyboardChallenge(cred, serverName, challenge, name, instruction, questions, echos)
			}))
		}
		return methods, nil
	case model.CredentialAgent:
		signer, err := agentSigner(cred)
		if err != nil {
			return nil, err
		}
		methods := []ssh.AuthMethod{ssh.PublicKeys(signer)}
		if challenge != nil {
			methods = append(methods, ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
				return answerKeyboardChallenge(cred, serverName, challenge, name, instruction, questions, echos)
			}))
		}
		return methods, nil
	case model.CredentialNone, "":
		return nil, nil
	default:
		return nil, fmt.Errorf("ssh: unsupported credential type %q", cred.Type)
	}
}

// answerKeyboardChallenge mirrors Flutter's _answerAuthChallenge: password
// prompts are filled silently, and any other prompt goes to the UI challenge
// (or receives the stored password for unattended password connections).
func answerKeyboardChallenge(cred model.ServerCredential, serverName string, challenge ChallengeFunc, name, instruction string, questions []string, echos []bool) ([]string, error) {
	if len(questions) == 0 {
		return []string{}, nil
	}
	password := ""
	hasPassword := false
	if cred.Type == model.CredentialPassword && cred.Password != nil && *cred.Password != "" {
		password = *cred.Password
		hasPassword = true
	}
	detected := make([]string, len(questions))
	allDetected := true
	for i, q := range questions {
		if hasPassword && isPasswordPrompt(q) {
			detected[i] = password
		} else {
			allDetected = false
		}
	}
	if allDetected && hasPassword {
		return detected, nil
	}
	if challenge == nil {
		if !hasPassword {
			return nil, errors.New("ssh: keyboard-interactive challenge requires user input")
		}
		out := make([]string, len(questions))
		for i := range out {
			out[i] = password
		}
		return out, nil
	}
	prompts := make([]AuthPrompt, len(questions))
	for i := range questions {
		initial := ""
		if hasPassword && isPasswordPrompt(questions[i]) {
			initial = password
		}
		obscure := true
		if i < len(echos) {
			obscure = !echos[i]
		}
		prompts[i] = AuthPrompt{Text: questions[i], Obscure: obscure, InitialValue: initial}
	}
	answers, err := challenge(AuthChallenge{ServerName: serverName, Name: name, Instruction: instruction, Prompts: prompts})
	if err != nil {
		return nil, err
	}
	if answers == nil {
		return nil, errors.New("ssh: authentication challenge canceled")
	}
	if len(answers) != len(questions) {
		return nil, errors.New("ssh: authentication challenge answer count mismatch")
	}
	for i := range answers {
		answers[i] = strings.TrimSpace(answers[i])
	}
	return answers, nil
}

func isPasswordPrompt(question string) bool {
	lower := strings.ToLower(question)
	// Second-factor prompts must not be filled with the account password.
	for _, token := range []string{"one-time", "otp", "passcode", "verification", "2fa", "mfa", "token", "code", "验证码", "动态", "令牌"} {
		if strings.Contains(lower, token) {
			return false
		}
	}
	for _, token := range []string{"password", "passphrase", "密码", "密碼"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func agentSigner(cred model.ServerCredential) (ssh.Signer, error) {
	sock := sshAuthSock()
	if sock == "" {
		return nil, errors.New("ssh: no SSH agent socket (SSH_AUTH_SOCK)")
	}
	conn, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("ssh: connect to agent: %w", err)
	}
	client := agent.NewClient(conn)
	signers, err := client.Signers()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("ssh: list agent identities: %w", err)
	}
	var want string
	if cred.AgentPublicKey != nil {
		want = strings.TrimSpace(*cred.AgentPublicKey)
	}
	for _, signer := range signers {
		if want == "" || string(signer.PublicKey().Marshal()) == want {
			if want != "" {
				// A match by base64 wire blob.
				if got := base64.StdEncoding.EncodeToString(signer.PublicKey().Marshal()); got == want {
					return signer, nil
				}
			} else {
				return signer, nil
			}
		}
		if want != "" && base64.StdEncoding.EncodeToString(signer.PublicKey().Marshal()) == want {
			return signer, nil
		}
	}
	conn.Close()
	if want == "" {
		return nil, errors.New("ssh: SSH agent has no identities")
	}
	return nil, errors.New("ssh: the selected SSH agent key is not available")
}

func sshAuthSock() string {
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		return sock
	}
	if out, err := exec.Command("launchctl", "getenv", "SSH_AUTH_SOCK").Output(); err == nil {
		if sock := strings.TrimSpace(string(out)); sock != "" {
			return sock
		}
	}
	return ""
}

// dialTransport connects to addr directly or through an HTTP CONNECT/SOCKS5
// proxy, with a bounded handshake timeout.
type customDialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

type customDialer struct{ fn customDialFunc }

func (d customDialer) Dial(network, addr string) (net.Conn, error) {
	return d.fn(context.Background(), network, addr)
}

func (d customDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return d.fn(ctx, network, addr)
}

func dialTransport(ctx context.Context, network, addr string, proxyCfg *model.ServerProxy, timeout time.Duration, custom customDialFunc) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if custom != nil {
			return custom(ctx, network, addr)
		}
		return dialer.DialContext(ctx, network, addr)
	}
	if proxyCfg == nil || proxyCfg.Type == "" || proxyCfg.Type == model.ProxyNone {
		return dial(ctx, "tcp", addr)
	}
	proxyAddr := net.JoinHostPort(proxyCfg.Host, strconv.Itoa(proxyCfg.Port))
	switch proxyCfg.Type {
	case model.ProxyHTTP:
		return dialHTTPConnect(ctx, proxyAddr, addr, proxyCfg, timeout, dial)
	case model.ProxySOCKS5:
		var auth *xproxy.Auth
		if proxyCfg.Username != nil && *proxyCfg.Username != "" {
			pass := ""
			if proxyCfg.Password != nil {
				pass = *proxyCfg.Password
			}
			auth = &xproxy.Auth{User: *proxyCfg.Username, Password: pass}
		}
		socks, err := xproxy.SOCKS5("tcp", proxyAddr, auth, customDialer{fn: dial})
		if err != nil {
			return nil, err
		}
		if cd, ok := socks.(xproxy.ContextDialer); ok {
			return cd.DialContext(ctx, network, addr)
		}
		type result struct {
			conn net.Conn
			err  error
		}
		ch := make(chan result, 1)
		go func() {
			conn, err := socks.Dial(network, addr)
			ch <- result{conn, err}
		}()
		select {
		case r := <-ch:
			return r.conn, r.err
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(timeout):
			return nil, errors.New("ssh: SOCKS5 proxy timed out")
		}
	default:
		return nil, fmt.Errorf("ssh: unsupported proxy type %q", proxyCfg.Type)
	}
}

func dialHTTPConnect(ctx context.Context, proxyAddr, target string, proxyCfg *model.ServerProxy, timeout time.Duration, dial customDialFunc) (net.Conn, error) {
	conn, err := dial(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("ssh: connect to HTTP proxy: %w", err)
	}
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: target},
		Host:   target,
		Header: make(http.Header),
	}
	if proxyCfg.Username != nil && *proxyCfg.Username != "" {
		pass := ""
		if proxyCfg.Password != nil {
			pass = *proxyCfg.Password
		}
		token := base64.StdEncoding.EncodeToString([]byte(*proxyCfg.Username + ":" + pass))
		req.Header.Set("Proxy-Authorization", "Basic "+token)
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("ssh: write CONNECT: %w", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("ssh: read CONNECT response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("ssh: HTTP proxy refused CONNECT: %s", resp.Status)
	}
	_ = conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, reader: br}, nil
	}
	return conn, nil
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }
