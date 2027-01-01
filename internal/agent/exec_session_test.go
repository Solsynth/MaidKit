package agent

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"maidkit/internal/sshx"
)

func TestExecutionSessionSendAndStop(t *testing.T) {
	var sent []string
	stopped := 0
	session := NewExecutionSession(
		func(line string) { sent = append(sent, line) },
		func() { stopped++ },
	)
	session.SendLine("hello")
	session.SendLine("world")
	if len(sent) != 2 || sent[0] != "hello" || sent[1] != "world" {
		t.Fatalf("sent = %v", sent)
	}
	session.Stop()
	session.Stop()
	if stopped != 1 || !session.IsStopped() {
		t.Fatalf("stop count = %d stopped=%v", stopped, session.IsStopped())
	}
	session.MarkClosed()
	session.SendLine("after close")
	if len(sent) != 2 {
		t.Fatalf("input after close reached process: %v", sent)
	}
}

func startCommandSSHServer(t *testing.T) (string, *atomic.Bool) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			return nil, nil
		},
	}
	config.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	ptySeen := &atomic.Bool{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveCommandSSH(conn, config, ptySeen)
		}
	}()
	return ln.Addr().String(), ptySeen
}

func serveCommandSSH(netConn net.Conn, config *ssh.ServerConfig, ptySeen *atomic.Bool) {
	conn, chans, reqs, err := ssh.NewServerConn(netConn, config)
	if err != nil {
		netConn.Close()
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			newChan.Reject(ssh.UnknownChannelType, "unknown")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer ch.Close()
			var mu sync.Mutex
			for req := range requests {
				switch req.Type {
				case "pty-req":
					ptySeen.Store(true)
					if req.WantReply {
						_ = req.Reply(true, nil)
					}
				case "exec":
					var payload struct{ Command string }
					_ = ssh.Unmarshal(req.Payload, &payload)
					if req.WantReply {
						_ = req.Reply(true, nil)
					}
					go handleExec(ch, payload.Command)
				case "signal":
					if req.WantReply {
						_ = req.Reply(true, nil)
					}
					mu.Lock()
					_ = ch.Close()
					mu.Unlock()
				default:
					if req.WantReply {
						_ = req.Reply(false, nil)
					}
				}
			}
		}()
	}
}

func handleExec(ch ssh.Channel, command string) {
	if strings.Contains(command, "wait") {
		_, _ = io.WriteString(ch, "waiting\r\n")
		_, _ = io.Copy(io.Discard, ch)
		return
	}
	_, _ = io.WriteString(ch, "ready\r\n")
	reader := bufio.NewReader(ch)
	for {
		line, err := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if line != "" {
			if line == "quit" {
				_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				_ = ch.Close()
				return
			}
			_, _ = io.WriteString(ch, "got:"+line+"\r\n")
		}
		if err != nil {
			return
		}
	}
}

func dialTestCommandExecutor(t *testing.T, addr string) *Executor {
	t.Helper()
	client, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User: "root", Auth: []ssh.AuthMethod{ssh.Password("pw")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return &Executor{Conn: &sshx.Conn{Client: client}}
}

func TestExecutorInteractiveCommandSession(t *testing.T) {
	addr, ptySeen := startCommandSSHServer(t)
	executor := dialTestCommandExecutor(t, addr)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sessionCh := make(chan *ExecutionSession, 1)
	outputCh := make(chan string, 16)
	resultCh := make(chan struct {
		result string
		err    error
	}, 1)
	proposal := &Proposal{
		Kind:      ActionCommand,
		Arguments: map[string]any{"server_id": float64(1), "command": "interactive"},
	}
	go func() {
		result, err := executor.Execute(ctx, proposal, "", Sink{
			Interactive: true,
			OnOutput:    func(chunk string) { outputCh <- chunk },
			OnSession:   func(session *ExecutionSession) { sessionCh <- session },
		})
		resultCh <- struct {
			result string
			err    error
		}{result, err}
	}()
	session := <-sessionCh
	waitOutput := func(want string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		acc := ""
		for {
			select {
			case chunk := <-outputCh:
				acc += chunk
				if strings.Contains(acc, want) {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for output %q; got %q", want, acc)
			}
		}
	}
	waitOutput("ready")
	session.SendLine("hello")
	waitOutput("got:hello")
	session.SendLine("quit")
	done := <-resultCh
	if done.err != nil {
		t.Fatalf("execute error: %v", done.err)
	}
	if !strings.Contains(done.result, "got:hello") {
		t.Fatalf("result = %q", done.result)
	}
	if !ptySeen.Load() {
		t.Fatal("command session did not request a pty")
	}
}

func TestExecutorInteractiveCommandStop(t *testing.T) {
	addr, _ := startCommandSSHServer(t)
	executor := dialTestCommandExecutor(t, addr)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sessionCh := make(chan *ExecutionSession, 1)
	outputCh := make(chan string, 16)
	resultCh := make(chan struct {
		result string
		err    error
	}, 1)
	proposal := &Proposal{
		Kind:      ActionCommand,
		Arguments: map[string]any{"server_id": float64(1), "command": "wait"},
	}
	go func() {
		result, err := executor.Execute(ctx, proposal, "", Sink{
			Interactive: true,
			OnOutput:    func(chunk string) { outputCh <- chunk },
			OnSession:   func(session *ExecutionSession) { sessionCh <- session },
		})
		resultCh <- struct {
			result string
			err    error
		}{result, err}
	}()
	session := <-sessionCh
	deadline := time.After(5 * time.Second)
	acc := ""
	for !strings.Contains(acc, "waiting") {
		select {
		case chunk := <-outputCh:
			acc += chunk
		case <-deadline:
			t.Fatalf("timed out waiting for command output; got %q", acc)
		}
	}
	session.Stop()
	if !session.IsStopped() {
		t.Fatal("session did not record stopped")
	}
	done := <-resultCh
	if done.err != nil {
		t.Fatalf("stopped command error: %v", done.err)
	}
	if !strings.Contains(done.result, "waiting") || !strings.Contains(done.result, "[stopped by user]") {
		t.Fatalf("stopped result = %q", done.result)
	}
}
