package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"maidkit/internal/sshx"
)

// MaxStreamedChars is the largest command output kept in memory while it
// streams.
const MaxStreamedChars = 64 * 1024

// MaxResultChars is the largest result one action hands back to the model.
const MaxResultChars = 12000

// LimitOutput truncates a tool result to what fits the model's context.
func LimitOutput(value string) string {
	if len(value) <= MaxResultChars {
		return value
	}
	return value[:MaxResultChars] + "\n[output truncated]"
}

// SettleTerminalOutput is the plain text a terminal would show: escape
// sequences removed and carriage-return repaints settled to their last frame.
func SettleTerminalOutput(value string) string {
	plain := ansiPattern.ReplaceAllString(value, "")
	plain = strings.ReplaceAll(plain, "\r\n", "\n")
	lines := strings.Split(plain, "\n")
	for i, line := range lines {
		frames := strings.Split(line, "\r")
		frame := frames[len(frames)-1]
		if frame == "" && len(frames) > 1 {
			frame = frames[len(frames)-2]
		}
		lines[i] = frame
	}
	return strings.Join(lines, "\n")
}

// ExecutionSession is a live handle to a remote process an agent action
// started. It is transport-blind: SendLine writes to the process's stdin and
// Stop terminates it without cancelling the whole turn.
type ExecutionSession struct {
	mu        sync.Mutex
	send      func(string)
	terminate func()
	stopped   bool
	closed    bool
}

// NewExecutionSession builds a session handle over send and terminate
// callbacks. It is exported so tests and other transports can supply their own
// process side.
func NewExecutionSession(sendLine func(string), terminate func()) *ExecutionSession {
	return &ExecutionSession{send: sendLine, terminate: terminate}
}

// IsStopped reports whether Stop asked the remote process to terminate.
func (s *ExecutionSession) IsStopped() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

// SendLine writes line and a newline to the process's stdin. It is a no-op
// once the process is gone or closed so a late keystroke cannot throw.
func (s *ExecutionSession) SendLine(line string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed || s.send == nil {
		s.mu.Unlock()
		return
	}
	send := s.send
	s.mu.Unlock()
	send(line)
}

// Stop terminates the remote process. It is idempotent.
func (s *ExecutionSession) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.stopped || s.closed {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	terminate := s.terminate
	s.mu.Unlock()
	if terminate != nil {
		terminate()
	}
}

// MarkClosed marks the process gone, so late input is dropped.
func (s *ExecutionSession) MarkClosed() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

// Sink receives streamed output while an action runs. OnSession receives the
// live process once it starts, and Interactive allocates a pseudo terminal so
// a command that prompts can ask for input.
type Sink struct {
	OnOutput    func(string)
	OnSession   func(*ExecutionSession)
	Interactive bool
}

// Executor runs remote and file actions over one SSH connection. The caller
// owns the connection and must close it after the proposal finishes.
type Executor struct {
	Conn *sshx.Conn
}

// ErrCancelled reports an action stopped by the user.
var ErrCancelled = errors.New("agent: action cancelled")

// Execute runs the remote half of proposal. Snippet lookups and app-owned
// tools (snippet creation, MCP tools, skills) are the caller's job.
func (e *Executor) Execute(ctx context.Context, proposal *Proposal, snippetScript string, sink Sink) (string, error) {
	if e.Conn == nil || e.Conn.Client == nil {
		return "", errors.New("agent: no SSH connection")
	}
	switch proposal.Kind {
	case ActionCommand:
		command := stringArg(proposal.Arguments, "command")
		if strings.TrimSpace(command) == "" {
			return "", errors.New("agent: a command is required")
		}
		return e.runSession(ctx, command, "", true, sink)
	case ActionRunSnippet:
		if strings.TrimSpace(snippetScript) == "" {
			return "", errors.New("agent: the saved snippet is empty")
		}
		return e.runSession(ctx, "sh -s", snippetScript+"\n", false, sink)
	case ActionReadFile:
		path := stringArg(proposal.Arguments, "path")
		if path == "" {
			return "", errors.New("agent: a file path is required to read a file")
		}
		return e.withSFTP(func(client *sftp.Client) (string, error) {
			file, err := client.Open(path)
			if err != nil {
				return "", err
			}
			defer file.Close()
			data, err := io.ReadAll(io.LimitReader(file, MaxResultChars+1))
			if err != nil {
				return "", err
			}
			return LimitOutput(string(data)), nil
		})
	case ActionWriteFile:
		path := stringArg(proposal.Arguments, "path")
		if path == "" {
			return "", errors.New("agent: a file path is required to write a file")
		}
		content := stringArg(proposal.Arguments, "content")
		return e.withSFTP(func(client *sftp.Client) (string, error) {
			file, err := client.OpenFile(path, sftpDefaultWriteFlags())
			if err != nil {
				return "", err
			}
			if _, err := file.Write([]byte(content)); err != nil {
				file.Close()
				return "", err
			}
			if err := file.Close(); err != nil {
				return "", err
			}
			return "Wrote " + path, nil
		})
	case ActionDeleteFile:
		path := stringArg(proposal.Arguments, "path")
		if path == "" {
			return "", errors.New("agent: a file path is required to delete a file")
		}
		return e.withSFTP(func(client *sftp.Client) (string, error) {
			if err := client.Remove(path); err != nil {
				return "", err
			}
			return "Deleted " + path, nil
		})
	default:
		return "", fmt.Errorf("agent: %s is not an SSH action", proposal.Kind)
	}
}

// sftpDefaultWriteFlags mirrors os.O_WRONLY|os.O_CREATE|os.O_TRUNC so a write
// creates or replaces the file.
func sftpDefaultWriteFlags() int {
	return os.O_WRONLY | os.O_CREATE | os.O_TRUNC
}

func (e *Executor) withSFTP(action func(*sftp.Client) (string, error)) (string, error) {
	client, err := sftp.NewClient(e.Conn.Client)
	if err != nil {
		return "", err
	}
	defer client.Close()
	return action(client)
}

// runSession runs one remote process, forwarding its output as it arrives and
// letting the sink's owner answer prompts or stop it. A snippet's stdin is its
// own script, so it never takes interactive input.
func (e *Executor) runSession(ctx context.Context, command, stdin string, pty bool, sink Sink) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	session, err := e.Conn.Client.NewSession()
	if err != nil {
		return "", fmt.Errorf("ssh: open session: %w", err)
	}
	defer session.Close()
	if pty {
		modes := ssh.TerminalModes{
			ssh.ECHO:          0,
			ssh.TTY_OP_ISPEED: 14400,
			ssh.TTY_OP_OSPEED: 14400,
		}
		if err := session.RequestPty("xterm-256color", 40, 120, modes); err != nil {
			// A server without pty support still runs the command through a
			// plain channel.
			pty = false
		}
	}
	var stdinPipe io.WriteCloser
	if stdin != "" {
		session.Stdin = strings.NewReader(stdin)
	} else if pty || sink.Interactive || sink.OnSession != nil {
		pipe, err := session.StdinPipe()
		if err != nil {
			return "", fmt.Errorf("ssh: open stdin: %w", err)
		}
		stdinPipe = pipe
	}
	var output strings.Builder
	var mu sync.Mutex
	collect := func(data []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		remaining := MaxStreamedChars - output.Len()
		if remaining <= 0 {
			return len(data), nil
		}
		chunk := string(data)
		if len(chunk) > remaining {
			chunk = chunk[:remaining]
		}
		output.WriteString(chunk)
		if sink.OnOutput != nil && chunk != "" {
			sink.OnOutput(chunk)
		}
		return len(data), nil
	}
	session.Stdout = writerFunc(collect)
	session.Stderr = writerFunc(collect)
	if err := session.Start(command); err != nil {
		return "", fmt.Errorf("ssh: run command: %w", err)
	}
	var handle *ExecutionSession
	if sink.Interactive || sink.OnSession != nil {
		handle = NewExecutionSession(
			func(line string) {
				if stdinPipe == nil {
					return
				}
				_, _ = io.WriteString(stdinPipe, line+"\n")
			},
			func() {
				_ = session.Signal(ssh.SIGTERM)
				_ = session.Close()
			},
		)
		if sink.OnSession != nil {
			sink.OnSession(handle)
		}
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	stopped := false
	var exitCode int
	var waitErr error
	select {
	case <-ctx.Done():
		stopped = true
		if handle != nil {
			handle.Stop()
		} else {
			_ = session.Signal(ssh.SIGTERM)
			_ = session.Close()
		}
		<-done
	case waitErr = <-done:
		var exitErr *ssh.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitStatus()
		}
	}
	if handle != nil {
		stopped = stopped || handle.IsStopped()
		handle.MarkClosed()
	}
	mu.Lock()
	text := output.String()
	mu.Unlock()
	result := LimitOutput(SettleTerminalOutput(text))
	switch {
	case stopped:
		result += "\n[stopped by user]"
	case exitCode != 0:
		result += fmt.Sprintf("\n[exit %d]", exitCode)
	case waitErr != nil:
		return "", waitErr
	}
	return result, nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// MCPResult is what an MCP tool call returned.
type MCPResult struct {
	Content []any
	IsError bool
}

// Text joins the text items of the content list.
func (r MCPResult) Text() string {
	var parts []string
	for _, item := range r.Content {
		if text, ok := item.(string); ok {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

// FormatMCPResult renders a tool result for the model.
func FormatMCPResult(result MCPResult) string {
	text := result.Text()
	if text == "" {
		if len(result.Content) == 0 {
			text = "(empty result)"
		} else {
			data, _ := json.Marshal(result.Content)
			text = string(data)
		}
	}
	if result.IsError {
		text = "MCP tool error:\n" + text
	}
	if len(text) > MaxResultChars {
		text = text[:MaxResultChars] + "\n[output truncated]"
	}
	return text
}

var ansiPattern = regexp.MustCompile(`\x1B(?:\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1B]*(?:\x07|\x1B\\)|[@-Z\\-_])`)
