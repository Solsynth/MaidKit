package maidcafe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// TerminalProtocolVersion is the daemon terminal wire protocol this client
// speaks (announced in the hello frame).
const TerminalProtocolVersion = "v1"

// TerminalProtocolPrefix names the WebSocket subprotocol carrying the daemon
// credential.
const TerminalProtocolPrefix = "maidcafe.terminal."

// TerminalToken encodes a daemon secret (or relay session id.ticket) as the
// subprotocol token the daemon and cloud accept.
func TerminalToken(credential string) string {
	return TerminalProtocolPrefix + base64.RawURLEncoding.EncodeToString([]byte(credential))
}

// TerminalTarget describes one direct daemon terminal endpoint.
type TerminalTarget struct {
	BaseURL   string
	Secret    string
	User      string
	Tmux      string
	DaemonID  string // non-empty for a cloud-relayed session
	SessionID string
	Ticket    string
}

// IsRelayed reports whether this target dials the cloud relay.
func (t TerminalTarget) IsRelayed() bool { return strings.TrimSpace(t.DaemonID) != "" }

// Token returns the subprotocol credential the socket presents.
func (t TerminalTarget) Token() string {
	if t.IsRelayed() {
		return TerminalToken(t.SessionID + "." + t.Ticket)
	}
	return TerminalToken(t.Secret)
}

// SessionURL builds the ws/wss endpoint with geometry and run-as options. A
// relayed target carries no query parameters (the cloud takes them in the
// ticket request body).
func (t TerminalTarget) SessionURL(cols, rows int) (string, error) {
	raw := strings.TrimSpace(t.BaseURL)
	if raw == "" {
		return "", errors.New("maidcafe: terminal endpoint is not configured")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("maidcafe: unsupported daemon endpoint %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("maidcafe: unsupported daemon endpoint %q", raw)
	}
	prefix := strings.TrimRight(u.Path, "/")
	if t.IsRelayed() {
		u.Path = prefix + "/api/daemons/" + url.PathEscape(strings.TrimSpace(t.DaemonID)) + "/terminal"
		u.RawQuery = ""
	} else {
		u.Path = prefix + "/api/v1/terminal"
		q := url.Values{}
		q.Set("cols", fmt.Sprintf("%d", cols))
		q.Set("rows", fmt.Sprintf("%d", rows))
		if user := strings.TrimSpace(t.User); user != "" {
			q.Set("user", user)
		}
		if tmux := strings.TrimSpace(t.Tmux); tmux != "" {
			q.Set("tmux", tmux)
		}
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// TerminalHandshakeFailure names which daemon policy refused a connection.
type TerminalHandshakeFailure string

const (
	HandshakeDisabled    TerminalHandshakeFailure = "disabled"
	HandshakeCredential  TerminalHandshakeFailure = "credential"
	HandshakeRemote      TerminalHandshakeFailure = "remote"
	HandshakeOrigin      TerminalHandshakeFailure = "origin"
	HandshakeUser        TerminalHandshakeFailure = "user"
	HandshakeUnsupported TerminalHandshakeFailure = "unsupported"
	HandshakeBusy        TerminalHandshakeFailure = "busy"
	HandshakeUnknown     TerminalHandshakeFailure = "unknown"
)

// TerminalError is returned when a terminal cannot be opened or ends with a
// daemon-reported error.
type TerminalError struct {
	Message string
	Failure TerminalHandshakeFailure
	Status  int
}

func (e *TerminalError) Error() string { return e.Message }

// ClassifyHandshakeFailure maps a daemon policy response onto its cause.
func ClassifyHandshakeFailure(status int, body string) TerminalHandshakeFailure {
	text := strings.ToLower(body)
	switch status {
	case http.StatusUnauthorized:
		return HandshakeCredential
	case http.StatusNotImplemented:
		return HandshakeUnsupported
	case http.StatusTooManyRequests:
		return HandshakeBusy
	case http.StatusForbidden:
		switch {
		case strings.Contains(text, "remote"):
			return HandshakeRemote
		case strings.Contains(text, "user"):
			return HandshakeUser
		case strings.Contains(text, "disabl"):
			return HandshakeDisabled
		default:
			return HandshakeOrigin
		}
	}
	return HandshakeUnknown
}

// DiagnoseTerminalHandshake performs the plain HTTP probe the Flutter client
// uses to name the policy that refused a WebSocket handshake.
func DiagnoseTerminalHandshake(ctx context.Context, endpoint, secret string) (TerminalHandshakeFailure, int, string) {
	if strings.TrimSpace(secret) == "" {
		return "", 0, ""
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", 0, ""
	}
	if strings.Contains(u.Path, "/api/daemons/") && strings.HasSuffix(u.Path, "/terminal") {
		return "", 0, ""
	}
	switch u.Scheme {
	case "wss":
		u.Scheme = "https"
	case "ws":
		u.Scheme = "http"
	}
	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", 0, ""
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", 0, ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return ClassifyHandshakeFailure(resp.StatusCode, string(body)), resp.StatusCode, strings.TrimSpace(string(body))
}

// TerminalConn is one WebSocket terminal session. It implements the terminal
// plugin's Conn contract (Read/Write/Close/Resize).
type TerminalConn struct {
	ws       *websocket.Conn
	mu       sync.Mutex
	wmu      sync.Mutex
	pending  []byte
	hello    map[string]any
	exitCode *int
	reason   string
	closed   bool
}

// DialTerminal opens a WebSocket terminal at target. probeSecret is the raw
// daemon credential used to diagnose a refused handshake (never the encoded
// subprotocol token).
func DialTerminal(ctx context.Context, target TerminalTarget, cols, rows int, probeSecret string) (*TerminalConn, error) {
	endpoint, err := target.SessionURL(cols, rows)
	if err != nil {
		return nil, err
	}
	dialer := websocket.Dialer{
		Subprotocols:     []string{target.Token()},
		HandshakeTimeout: 10 * time.Second,
	}
	ws, resp, err := dialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		if target.IsRelayed() {
			return nil, &TerminalError{
				Message: fmt.Sprintf("Cannot open the cloud-relayed MaidCafe terminal at %s: %v. Check that you are signed in with Solarpass and that this workspace still owns the daemon.", target.BaseURL, err),
				Status:  status,
			}
		}
		failure, probeStatus, body := DiagnoseTerminalHandshake(ctx, endpoint, probeSecret)
		if status == 0 {
			status = probeStatus
		}
		return nil, &TerminalError{
			Message: terminalHandshakeMessage(target.BaseURL, err, failure, body),
			Failure: failure,
			Status:  status,
		}
	}
	return &TerminalConn{ws: ws}, nil
}

func terminalHandshakeMessage(baseURL string, dialErr error, failure TerminalHandshakeFailure, body string) string {
	at := "Cannot open the MaidCafe daemon terminal at " + strings.TrimRight(baseURL, "/")
	switch failure {
	case HandshakeDisabled:
		return at + ": the daemon is serving with its terminal endpoint switched off, so it refuses every session. If you just enabled it, restart the daemon."
	case HandshakeCredential:
		return at + ": the daemon rejected this credential. It accepts its terminal secret, or its metrics secret when no terminal secret is set."
	case HandshakeRemote:
		return at + ": the daemon only accepts terminal sessions from local or private addresses. Reach it over SSH or the local network."
	case HandshakeOrigin:
		return at + ": the daemon refused this origin. Add it to the allowed origins in the daemon configuration."
	case HandshakeUser:
		return at + ": the daemon refused the account this session asked for. Check or clear the terminal user setting."
	case HandshakeUnsupported:
		return at + ": the daemon cannot serve a terminal on its platform."
	case HandshakeBusy:
		return at + ": the daemon is already at its terminal session limit. Close a session and try again."
	case HandshakeUnknown:
		if body != "" {
			return at + ": the daemon refused the handshake: " + body
		}
		return at + ": the daemon refused the handshake without saying why: " + dialErr.Error()
	default:
		return at + ": " + dialErr.Error() + ". Check the daemon endpoint, the terminal credential, and that the daemon answers on this address."
	}
}

// Hello returns the daemon's hello frame fields once received.
func (c *TerminalConn) Hello() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hello
}

// ExitCode reports the exit code and reason from the daemon's exit frame.
func (c *TerminalConn) ExitCode() (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.exitCode == nil {
		return 0, false
	}
	return *c.exitCode, true
}

// Reason returns the daemon's close reason when it sent one.
func (c *TerminalConn) Reason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reason
}

// Read returns PTY output bytes. Text control frames are handled internally;
// an error or exit frame ends the stream.
func (c *TerminalConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.mu.Lock()
	if len(c.pending) > 0 {
		n := copy(p, c.pending)
		c.pending = c.pending[n:]
		c.mu.Unlock()
		return n, nil
	}
	c.mu.Unlock()
	for {
		messageType, data, err := c.ws.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) || errors.Is(err, io.EOF) {
				return 0, io.EOF
			}
			c.mu.Lock()
			closed := c.closed
			c.mu.Unlock()
			if closed {
				return 0, io.EOF
			}
			return 0, fmt.Errorf("terminal transport failed: %w", err)
		}
		if messageType == websocket.BinaryMessage {
			if len(data) == 0 {
				continue
			}
			n := copy(p, data)
			if n < len(data) {
				c.mu.Lock()
				c.pending = append([]byte(nil), data[n:]...)
				c.mu.Unlock()
			}
			return n, nil
		}
		if messageType != websocket.TextMessage {
			continue
		}
		var frame map[string]any
		if json.Unmarshal(data, &frame) != nil {
			continue
		}
		kind, _ := frame["type"].(string)
		switch kind {
		case "hello":
			c.mu.Lock()
			c.hello = frame
			c.mu.Unlock()
			version, _ := frame["version"].(string)
			if version != TerminalProtocolVersion {
				return 0, fmt.Errorf("maidcafe: daemon speaks terminal protocol %q, expected %s", version, TerminalProtocolVersion)
			}
		case "error":
			message, _ := frame["message"].(string)
			if message == "" {
				message = "The MaidCafe daemon rejected the terminal session."
			}
			return 0, errors.New(message)
		case "exit":
			if code, ok := frame["code"].(float64); ok {
				v := int(code)
				c.mu.Lock()
				c.exitCode = &v
				c.mu.Unlock()
			}
			reason, _ := frame["reason"].(string)
			c.mu.Lock()
			c.reason = reason
			c.mu.Unlock()
			return 0, io.EOF
		}
	}
}

// Write sends keyboard bytes as one binary frame.
func (c *TerminalConn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Resize sends the geometry control frame.
func (c *TerminalConn) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{"type": "resize", "cols": cols, "rows": rows})
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.ws.WriteMessage(websocket.TextMessage, payload)
}

// Close closes the WebSocket; safe to call more than once.
func (c *TerminalConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	c.wmu.Lock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_ = c.ws.WriteMessage(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	c.wmu.Unlock()
	return c.ws.Close()
}
