package sshx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"

	"golang.org/x/crypto/ssh"
)

// Shell is an interactive SSH shell attached to a terminal. Its Read side
// carries combined stdout and stderr; Write reaches the remote stdin. It
// implements the optional terminal.Conn resize contract.
type Shell struct {
	session *ssh.Session
	stdin   io.WriteCloser
	reader  *io.PipeReader
	writer  *io.PipeWriter

	mu     sync.Mutex
	cols   int
	rows   int
	closed bool
	done   chan struct{}
	code   int
}

// OpenShell requests a pty and starts the remote login shell. env adds to the
// session environment (the server may reject names it does not allow).
func (c *Conn) OpenShell(ctx context.Context, cols, rows int, env map[string]string) (*Shell, error) {
	return c.openShell(ctx, cols, rows, env, "")
}

// OpenShellCommand requests a pty and runs command through the remote login
// shell, for a persistent terminal such as tmux. env is set first as in
// OpenShell.
func (c *Conn) OpenShellCommand(ctx context.Context, cols, rows int, env map[string]string, command string) (*Shell, error) {
	if command == "" {
		return c.openShell(ctx, cols, rows, env, "")
	}
	return c.openShell(ctx, cols, rows, env, command)
}

func (c *Conn) openShell(ctx context.Context, cols, rows int, env map[string]string, command string) (*Shell, error) {
	if c.Client == nil {
		return nil, errors.New("ssh: connection is closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}
	session, err := c.Client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("ssh: open session: %w", err)
	}
	// Environment first, in a stable order so servers see the same request.
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		// Best effort: some sshd configurations refuse Setenv.
		_ = session.Setenv(k, env[k])
	}
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		session.Close()
		return nil, fmt.Errorf("ssh: request pty: %w", err)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close()
		return nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		return nil, err
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		session.Close()
		return nil, err
	}
	if command != "" {
		if err := session.Start(command); err != nil {
			session.Close()
			return nil, fmt.Errorf("ssh: start %s: %w", command, err)
		}
	} else if err := session.Shell(); err != nil {
		session.Close()
		return nil, fmt.Errorf("ssh: start shell: %w", err)
	}
	pr, pw := io.Pipe()
	sh := &Shell{
		session: session, stdin: stdin, reader: pr, writer: pw,
		cols: cols, rows: rows, done: make(chan struct{}),
	}
	var pumps sync.WaitGroup
	pumps.Add(2)
	for _, stream := range []io.Reader{stdout, stderr} {
		src := stream
		go func() {
			defer pumps.Done()
			_, _ = io.Copy(pw, src)
		}()
	}
	go func() {
		pumps.Wait()
		_ = pw.Close()
		err := session.Wait()
		sh.mu.Lock()
		if err == nil {
			sh.code = 0
		} else {
			var exitErr *ssh.ExitError
			if errors.As(err, &exitErr) {
				sh.code = exitErr.ExitStatus()
			} else {
				sh.code = -1
			}
		}
		sh.mu.Unlock()
		close(sh.done)
	}()
	return sh, nil
}

// Read reads combined stdout and stderr.
func (s *Shell) Read(p []byte) (int, error) { return s.reader.Read(p) }

// Write sends bytes to the remote stdin.
func (s *Shell) Write(p []byte) (int, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	s.mu.Unlock()
	return s.stdin.Write(p)
}

// Resize tells the remote pty its new cell size.
func (s *Shell) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return s.windowChange(cols, rows, 0, 0)
}

// ResizePixels tells the remote pty its size in cells and pixels.
func (s *Shell) ResizePixels(cols, rows, cellWidth, cellHeight int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return s.windowChange(cols, rows, cols*cellWidth, rows*cellHeight)
}

func (s *Shell) windowChange(cols, rows, width, height int) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.cols, s.rows = cols, rows
	s.mu.Unlock()
	// RFC 4254 Section 6.7: columns (width in characters) comes before rows
	// (height in characters), followed by pixel width and height, with
	// wantReply=false.
	payload := ssh.Marshal(struct {
		Columns, Rows, Width, Height uint32
	}{uint32(cols), uint32(rows), uint32(width), uint32(height)})
	_, err := s.session.SendRequest("window-change", false, payload)
	return err
}

// Close ends the session and unblocks readers.
func (s *Shell) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	err := s.session.Close()
	_ = s.stdin.Close()
	_ = s.writer.CloseWithError(io.EOF)
	_ = s.reader.Close()
	return err
}

// Done closes when the remote shell exits.
func (s *Shell) Done() <-chan struct{} { return s.done }

// ExitCode reports the remote exit status after Done closes (-1 on failure).
func (s *Shell) ExitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code
}

// UseTheme satisfies the optional terminal Conn theme hook; the remote shell
// is not a multiplexer, so there is nothing to tell.
func (s *Shell) UseTheme(any) error { return nil }
