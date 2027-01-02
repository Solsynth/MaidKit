package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

const snippetRunTimeout = 5 * time.Minute

// snippetRunRecord is one execution of a snippet on one server.
type snippetRunRecord struct {
	ID          int64
	SnippetID   int64
	SnippetName string
	ServerID    int64
	ServerName  string
	Status      string // running | succeeded | failed
	ExitCode    int
	Output      string
	Error       string
	StartedAt   time.Time
	FinishedAt  time.Time
}

// snippetRunStore holds the captured run log for one App.
type snippetRunStore struct {
	runs *ui.Signal[[]snippetRunRecord]

	mu  sync.Mutex
	seq int64
}

var snippetRunStores sync.Map // *App -> *snippetRunStore

func (a *App) snippetRuns() *snippetRunStore {
	if existing, ok := snippetRunStores.Load(a); ok {
		return existing.(*snippetRunStore)
	}
	store := &snippetRunStore{runs: ui.NewSignalFunc[[]snippetRunRecord](nil, nil)}
	actual, _ := snippetRunStores.LoadOrStore(a, store)
	return actual.(*snippetRunStore)
}

func (s *snippetRunStore) append(rec snippetRunRecord) snippetRunRecord {
	s.mu.Lock()
	s.seq++
	rec.ID = s.seq
	s.mu.Unlock()
	next := append([]snippetRunRecord{rec}, s.runs.Peek()...)
	if len(next) > 20 {
		next = next[:20]
	}
	s.runs.Set(next)
	return rec
}

func (s *snippetRunStore) update(rec snippetRunRecord) {
	items := s.runs.Peek()
	next := make([]snippetRunRecord, len(items))
	copy(next, items)
	for i := range next {
		if next[i].ID == rec.ID {
			next[i] = rec
			break
		}
	}
	s.runs.Set(next)
}

func (s *snippetRunStore) clear() {
	s.runs.Set(nil)
}

// connectedServersForSnippets returns the SSH servers that currently have a
// live connection, either from an open terminal session or the metrics
// connection. Snippet runs execute on these existing connections.
func (a *App) connectedServersForSnippets() []model.Server {
	var out []model.Server
	for _, srv := range a.servers.Peek() {
		if srv.ConnectionType != model.ConnectionSSH {
			continue
		}
		if a.snippetConnForServer(srv) != nil {
			out = append(out, srv)
		}
	}
	return out
}

// snippetConnForServer finds the live SSH connection backing server.
func (a *App) snippetConnForServer(srv model.Server) *sshx.Conn {
	for _, sess := range a.sessions.Peek() {
		if sess == nil || sess.conn == nil || sess.ServerID == nil || *sess.ServerID != srv.ID {
			continue
		}
		if sess.status.Peek() == "connected" {
			return sess.conn
		}
	}
	if m := a.metrics[srv.ID]; m != nil {
		if m.sshConnected.Peek() {
			if conn := m.getConn(); conn != nil {
				return conn
			}
		}
	}
	return nil
}

// syncBuffer is a goroutine-safe combined stdout/stderr sink.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// runSnippetOnConn pipes script into `sh -s` on conn and captures combined
// output plus the remote exit status. A non-zero exit is reported via
// exitCode, not as a transport error.
func runSnippetOnConn(ctx context.Context, conn *sshx.Conn, script string) (output string, exitCode int, err error) {
	if conn == nil || conn.Client == nil {
		return "", -1, errors.New("ssh connection is closed")
	}
	if err := ctx.Err(); err != nil {
		return "", -1, err
	}
	session, err := conn.Client.NewSession()
	if err != nil {
		return "", -1, fmt.Errorf("open session: %w", err)
	}
	defer session.Close()
	session.Stdin = strings.NewReader(script)
	var out syncBuffer
	session.Stdout = &out
	session.Stderr = &out
	if err := session.Start("sh -s"); err != nil {
		return "", -1, fmt.Errorf("start snippet: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case <-ctx.Done():
		_ = session.Close()
		<-done
		return out.String(), -1, ctx.Err()
	case waitErr := <-done:
		if waitErr == nil {
			return out.String(), 0, nil
		}
		var exitErr *ssh.ExitError
		if errors.As(waitErr, &exitErr) {
			code := exitErr.ExitStatus()
			if code < 0 {
				code = 255
			}
			return out.String(), code, nil
		}
		return out.String(), -1, waitErr
	}
}

// startSnippetRun launches the snippet on each selected server and records
// captured output and exit status as each run completes.
func (a *App) startSnippetRun(snippet model.Snippet, selected []model.Server) {
	store := a.snippetRuns()
	for _, srv := range selected {
		server := srv
		rec := store.append(snippetRunRecord{
			SnippetID: snippet.ID, SnippetName: snippet.Name,
			ServerID: server.ID, ServerName: server.Name,
			Status: "running", ExitCode: -1, StartedAt: time.Now(),
		})
		conn := a.snippetConnForServer(server)
		if conn == nil {
			rec.Status = "failed"
			rec.Error = "Server is not connected."
			rec.FinishedAt = time.Now()
			store.update(rec)
			continue
		}
		go func(rec snippetRunRecord, conn *sshx.Conn) {
			ctx, cancel := context.WithTimeout(context.Background(), snippetRunTimeout)
			output, code, err := runSnippetOnConn(ctx, conn, snippet.Script)
			cancel()
			rec.Output = output
			rec.ExitCode = code
			rec.FinishedAt = time.Now()
			switch {
			case err != nil:
				rec.Status = "failed"
				rec.Error = err.Error()
			case code == 0:
				rec.Status = "succeeded"
			default:
				rec.Status = "failed"
			}
			a.post(func() {
				store.update(rec)
				if rec.Status == "succeeded" {
					a.notify(iui.ToneSuccess, fmt.Sprintf("Snippet \"%s\" finished on %s (exit 0)", rec.SnippetName, rec.ServerName))
				} else if rec.ExitCode > 0 {
					a.notify(iui.ToneDanger, fmt.Sprintf("Snippet \"%s\" exited %d on %s", rec.SnippetName, rec.ExitCode, rec.ServerName))
				} else {
					a.notify(iui.ToneDanger, fmt.Sprintf("Snippet \"%s\" failed on %s: %s", rec.SnippetName, rec.ServerName, strings.TrimSpace(rec.Error)))
				}
			})
		}(rec, conn)
	}
}
