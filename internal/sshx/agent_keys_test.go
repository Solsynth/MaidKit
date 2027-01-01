package sshx

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func startTestAgent(t *testing.T, comment string) ssh.PublicKey {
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
	return signer.PublicKey()
}

func TestListAgentKeys(t *testing.T) {
	pub := startTestAgent(t, "work key")
	keys, err := ListAgentKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 {
		t.Fatalf("keys = %+v", keys)
	}
	if keys[0].Type == "" || keys[0].Comment != "work key" {
		t.Fatalf("key = %+v", keys[0])
	}
	if got, want := keys[0].PublicKey(), base64.StdEncoding.EncodeToString(pub.Marshal()); got != want {
		t.Fatalf("public key = %q want %q", got, want)
	}
	if keys[0].Display() != keys[0].Type+" work key" {
		t.Fatalf("display = %q", keys[0].Display())
	}
}

func TestListAgentKeysWithoutSocket(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(t.TempDir(), "missing.sock"))
	if _, err := ListAgentKeys(); err == nil {
		t.Fatal("expected an error without an agent socket")
	}
}
