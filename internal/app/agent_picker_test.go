package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func startPickerAgent(t *testing.T, comment string) []byte {
	t.Helper()
	keyring := agent.NewKeyring()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := keyring.Add(agent.AddedKey{PrivateKey: priv, Comment: comment}); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_ = agent.ServeAgent(keyring, conn)
				_ = conn.Close()
			}()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock)
	return signer.PublicKey().Marshal()
}

func TestServerFormAgentKeyPicker(t *testing.T) {
	blob := startPickerAgent(t, "work key")
	application, tt := unlockedApp(t)
	if err := tt.Click("Session actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add server"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.serverForm.Peek()
	if form == nil {
		t.Fatal("server form not open")
	}
	form.authType.Set("sshAgent")
	tt.Frame()
	if err := tt.Click("Pick from agent"); err != nil {
		t.Fatalf("pick from agent: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		tt.Frame()
		if form.agentKeyLoaded.Peek() && len(form.agentKeyList.Peek()) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent key list not loaded; err=%q texts=%q", form.agentKeyError.Peek(), tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	if !tt.HasText("ssh-ed25519 work key") {
		t.Fatalf("picker missing key: %q", tt.Texts())
	}
	if err := tt.Click("ssh-ed25519 work key"); err != nil {
		t.Fatalf("select agent key: %v", err)
	}
	tt.Frame()
	if form.agentKeysOpen.Peek() {
		t.Fatal("picker should close after selection")
	}
	if got, want := form.agentPublicKey.Peek(), base64.StdEncoding.EncodeToString(blob); got != want {
		t.Fatalf("stored public key = %q want %q", got, want)
	}
	if form.agentComment.Peek() != "work key" {
		t.Fatalf("comment = %q", form.agentComment.Peek())
	}
}
