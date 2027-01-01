package localmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// maxMessageBytes bounds one POST /message body so a local client cannot
// exhaust memory with a huge request.
const maxMessageBytes = 4 << 20

// statusResponse is the JSON body of GET / and GET /status.
type statusResponse struct {
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Tools  []string `json:"tools"`
}

// Server exposes an Executor over loopback HTTP using the MCP HTTP+SSE
// transport: GET /sse opens a session event stream, POST /message delivers
// JSON-RPC requests whose replies arrive on that stream, and GET /status
// (also GET /) describes the running server.
type Server struct {
	executor       Executor
	configuredPort int

	mu         sync.Mutex
	boundPort  int
	httpServer *http.Server
	listener   net.Listener
	sessions   map[string]*session
	latest     string
}

// NewServer creates a server that will bind 127.0.0.1:port on Start. Port 0
// asks the kernel for an ephemeral port (used by tests).
func NewServer(port int, executor Executor) *Server {
	if port < 0 || port > 65535 {
		port = DefaultPort
	}
	return &Server{
		executor:       executor,
		configuredPort: port,
		boundPort:      port,
		sessions:       map[string]*session{},
	}
}

// Port returns the bound port while running, otherwise the configured port.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.httpServer != nil {
		return s.boundPort
	}
	return s.configuredPort
}

// Running reports whether the server is currently listening.
func (s *Server) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.httpServer != nil
}

// URL is the SSE endpoint local MCP clients configure.
func (s *Server) URL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/sse", s.Port())
}

// Start binds 127.0.0.1:port and serves HTTP in the background. A bind
// failure (such as the port already being in use) is returned directly so
// callers can surface it; a failed server can be started again later.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.httpServer != nil {
		return errors.New("local MCP server is already running")
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(s.configuredPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "address already in use") ||
			strings.Contains(msg, "address in use") ||
			strings.Contains(msg, "only one usage of each socket address") {
			return fmt.Errorf("local MCP port %d is already in use: %w", s.configuredPort, err)
		}
		return fmt.Errorf("local MCP server could not bind 127.0.0.1:%d: %w", s.configuredPort, err)
	}
	bound := s.configuredPort
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		bound = tcp.Port
	}
	s.boundPort = bound
	s.sessions = map[string]*session{}
	s.latest = ""
	srv := &http.Server{
		Handler:           http.HandlerFunc(s.handle),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.httpServer = srv
	s.listener = ln
	go func() {
		// Serve returns ErrServerClosed after Stop; other errors mean the
		// listener died and are handled by the next Start/Stop.
		_ = srv.Serve(ln)
	}()
	return nil
}

// Stop closes active SSE sessions and gracefully shuts the HTTP server down.
// The context bounds how long graceful shutdown waits. Stop is safe to call
// when the server is not running.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpServer
	sessions := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.sessions = map[string]*session{}
	s.latest = ""
	s.httpServer = nil
	s.listener = nil
	s.mu.Unlock()

	for _, sess := range sessions {
		sess.close()
	}
	if srv == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
		return err
	}
	return nil
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/sse":
		s.handleSSE(w, r)
	case r.Method == http.MethodPost && path == "/message":
		s.handleMessage(w, r)
	case r.Method == http.MethodGet && (path == "/" || path == "" || path == "/status"):
		s.handleStatus(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	defs := s.executor.ToolDefinitions()
	names := make([]string, 0, len(defs))
	for _, def := range defs {
		names = append(names, def.Name)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(statusResponse{
		Name:   serverName,
		Status: "running",
		Tools:  names,
	})
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	sess := newSession(NewProtocolHandler(s.executor))
	s.mu.Lock()
	if s.httpServer == nil {
		s.mu.Unlock()
		sess.close()
		http.NotFound(w, r)
		return
	}
	s.sessions[sess.id] = sess
	s.latest = sess.id
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		if s.sessions[sess.id] == sess {
			delete(s.sessions, sess.id)
			if s.latest == sess.id {
				s.latest = ""
			}
		}
		s.mu.Unlock()
		sess.close()
	}()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Mcp-Session-Id", sess.id)
	w.WriteHeader(http.StatusOK)
	// Legacy SSE handshake: announce the message endpoint, then stream
	// replies as `message` events.
	fmt.Fprintf(w, "event: endpoint\ndata: /message?sessionId=%s\n\n", sess.id)
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-sess.done:
			return
		case payload := <-sess.out:
			if _, err := fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	sess := s.sessionFor(r)
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxMessageBytes+1))
	if err != nil || len(body) > maxMessageBytes {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if _, err := ParseMessageObject(body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	// The reply arrives over the SSE stream; 202 is the transport's
	// acknowledgement. Flush it before enqueueing so a client waiting on a
	// busy session still sees the acknowledgement immediately.
	w.WriteHeader(http.StatusAccepted)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	select {
	case <-r.Context().Done():
	case <-sess.done:
	case sess.in <- body:
	}
}

func (s *Server) sessionFor(r *http.Request) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.Header.Get("Mcp-Session-Id")
	if id == "" {
		id = r.URL.Query().Get("sessionId")
	}
	if id == "" {
		id = s.latest
	}
	if id == "" {
		return nil
	}
	return s.sessions[id]
}

// session is one SSE client connection. Requests are processed in order so
// replies never reorder and one slow tool call does not interleave with the
// next.
type session struct {
	id      string
	handler *ProtocolHandler
	ctx     context.Context
	cancel  context.CancelFunc
	in      chan []byte
	out     chan []byte
	done    chan struct{}

	closeOnce sync.Once
}

var sessionSeq atomic.Uint64

func newSessionID() string {
	return "maidkit-" + strconv.FormatInt(time.Now().UnixMicro(), 36) +
		"-" + strconv.FormatUint(sessionSeq.Add(1), 36)
}

func newSession(handler *ProtocolHandler) *session {
	ctx, cancel := context.WithCancel(context.Background())
	sess := &session{
		id:      newSessionID(),
		handler: handler,
		ctx:     ctx,
		cancel:  cancel,
		in:      make(chan []byte, 16),
		out:     make(chan []byte, 16),
		done:    make(chan struct{}),
	}
	go sess.run()
	return sess
}

func (s *session) run() {
	for {
		select {
		case <-s.done:
			return
		case raw := <-s.in:
			resp := s.handler.Handle(s.ctx, raw)
			if resp == nil {
				continue
			}
			select {
			case s.out <- resp:
			case <-s.done:
				return
			}
		}
	}
}

func (s *session) close() {
	s.closeOnce.Do(func() {
		s.cancel()
		close(s.done)
	})
}
