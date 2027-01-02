package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

type snippetTestSSH struct {
	addr string
}

func startSnippetTestSSH(t *testing.T) *snippetTestSSH {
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
		PasswordCallback: func(meta ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if meta.User() == "tester" && string(password) == "secret" {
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
	srv := &snippetTestSSH{addr: ln.Addr().String()}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.serve(nc, config)
		}
	}()
	return srv
}

func (s *snippetTestSSH) serve(nc net.Conn, config *ssh.ServerConfig) {
	conn, chans, reqs, err := ssh.NewServerConn(nc, config)
	if err != nil {
		_ = nc.Close()
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unknown")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer ch.Close()
			for req := range requests {
				switch req.Type {
				case "exec":
					var payload struct{ Command string }
					_ = ssh.Unmarshal(req.Payload, &payload)
					_ = req.Reply(true, nil)
					script, _ := io.ReadAll(ch)
					code := uint32(0)
					out := "hello from server\n"
					if strings.Contains(string(script), "exit 3") {
						out = "boom\n"
						code = 3
					}
					_, _ = ch.Write([]byte(out))
					_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{code}))
					return
				default:
					if req.WantReply {
						_ = req.Reply(false, nil)
					}
				}
			}
		}()
	}
}

func snippetTestConn(t *testing.T, srv *snippetTestSSH) *sshx.Conn {
	t.Helper()
	client, err := ssh.Dial("tcp", srv.addr, &ssh.ClientConfig{
		User:            "tester",
		Auth:            []ssh.AuthMethod{ssh.Password("secret")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return &sshx.Conn{Client: client}
}

func TestRunSnippetOnConnCapturesOutputAndExitStatus(t *testing.T) {
	sshSrv := startSnippetTestSSH(t)
	conn := snippetTestConn(t, sshSrv)
	out, code, err := runSnippetOnConn(context.Background(), conn, "echo hi\n")
	if err != nil || code != 0 || out != "hello from server\n" {
		t.Fatalf("success run: out=%q code=%d err=%v", out, code, err)
	}
	out, code, err = runSnippetOnConn(context.Background(), conn, "exit 3\n")
	if err != nil || code != 3 || out != "boom\n" {
		t.Fatalf("failing run: out=%q code=%d err=%v", out, code, err)
	}
	if _, code, err := runSnippetOnConn(context.Background(), nil, "echo hi"); err == nil || code != -1 {
		t.Fatalf("nil conn should fail: code=%d err=%v", code, err)
	}
}

func TestSnippetRunDialogConfirmationsAndCapturedOutput(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	application, tt := unlockedApp(t)
	sshSrv := startSnippetTestSSH(t)
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Disk check", Script: "echo hi",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Wipe", Script: "exit 3", Dangerous: true,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	application.openAuxPage("snippets")
	tt.Frame()

	// Without connected servers the picker explains why it cannot run.
	if err := tt.Click("Run snippet Disk check"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("No connected servers") {
		t.Fatalf("empty picker missing hint: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "prod-box", Host: "127.0.0.1", Port: 22, Username: "tester",
		ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	metric := application.metricFor(srv.ID)
	metric.setConn(snippetTestConn(t, sshSrv))
	metric.sshConnected.Set(true)
	metric.status.Set("connected")
	tt.Frame()

	// A normal snippet runs without confirmation and records output.
	if err := tt.Click("Run snippet Disk check"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("prod-box") {
		t.Fatalf("connected server missing from picker: %q", tt.Texts())
	}
	if err := tt.Click("Run on 1 server(s)"); err != nil {
		t.Fatalf("run button: %v", err)
	}
	tt.Frame()
	store := application.snippetRuns()
	waitFor(t, tt, func() bool {
		runs := store.runs.Peek()
		return len(runs) == 1 && runs[0].Status == "succeeded"
	}, "normal snippet run")
	runs := store.runs.Peek()
	if runs[0].ExitCode != 0 || !strings.Contains(runs[0].Output, "hello from server") || runs[0].ServerID != srv.ID {
		t.Fatalf("run record = %+v", runs[0])
	}
	tt.Frame()
	for _, want := range []string{"Snippet runs", "Exit 0", "hello from server"} {
		if !tt.HasText(want) {
			t.Fatalf("runs panel missing %q: %q", want, tt.Texts())
		}
	}
	snippets := application.snippets.Peek()
	for _, sn := range snippets {
		if sn.Name == "Disk check" {
			if len(sn.LastServerIDs) != 1 || sn.LastServerIDs[0] != srv.ID {
				t.Fatalf("remembered servers = %+v", sn.LastServerIDs)
			}
		}
	}
	if err := tt.Click("Clear runs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(store.runs.Peek()) != 0 || tt.HasText("Snippet runs") {
		t.Fatalf("runs panel not cleared: %+v", store.runs.Peek())
	}

	// A dangerous snippet requires two confirmations before starting.
	if err := tt.Click("Run snippet Wipe"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Run on 1 server(s)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Run dangerous snippet?") {
		t.Fatalf("first dangerous confirmation missing: %q", tt.Texts())
	}
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Confirm dangerous snippet again") {
		t.Fatalf("second dangerous confirmation missing: %q", tt.Texts())
	}
	if len(store.runs.Peek()) != 0 {
		t.Fatalf("dangerous snippet started before second confirmation: %+v", store.runs.Peek())
	}
	if err := tt.Click("Run snippet"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitFor(t, tt, func() bool {
		runs := store.runs.Peek()
		return len(runs) == 1 && runs[0].Status == "failed"
	}, "dangerous snippet run")
	runs = store.runs.Peek()
	if runs[0].ExitCode != 3 || runs[0].Output != "boom\n" {
		t.Fatalf("failed run record = %+v", runs[0])
	}
	tt.Frame()
	if !tt.HasText("Exit 3") || !tt.HasText("boom") {
		t.Fatalf("failed run output missing: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestReusableAssetsSections(t *testing.T) {
	application := New(Options{DataDir: t.TempDir(), Store: newMemSettings()})
	if err := application.createVault("Assets", "pw"); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "web", Host: "10.0.0.5", Port: 22, Username: "root",
		ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Disk check", Script: "df -h",
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(16)).Children(func() {
			application.serverAssetsSection()
			application.snippetsSection(true)
		})
	}, 900, 800)
	t.Cleanup(tt.Close)
	tt.Frame()
	for _, want := range []string{"Edit server web", "Delete server web", "Add snippet", "Disk check", "Run snippet Disk check"} {
		if !tt.HasText(want) {
			t.Fatalf("assets sections missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Edit server web"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.serverForm.Peek()
	if form == nil || form.name.Peek() != "web" {
		t.Fatalf("edit from assets did not open the editor: %+v", form)
	}
	form.formError.Set("")
	application.serverFormOpen.Set(false)
	application.serverForm.Set(nil)
	tt.Frame()
	if err := tt.Click("Delete server web"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !application.confirmOpen.Peek() || !strings.Contains(application.confirmBody.Peek(), "web") {
		t.Fatalf("delete from assets did not ask for confirmation: %q", application.confirmBody.Peek())
	}
	noUntracked(t, tt)
}
