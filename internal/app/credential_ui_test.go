package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"maidkit/internal/model"
)

func startShortPickerAgent(t *testing.T, comment string) []byte {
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
	dir, err := os.MkdirTemp("", "mka")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "a.sock")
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

func TestCredentialKeyFileImportRevealAndAgentPicker(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAuxPage("credentials")
	tt.Frame()
	if err := tt.Click("Add credential"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.credentialForm.Peek()
	if form == nil {
		t.Fatal("credential form missing")
	}

	// Password reveal and copy controls.
	form.password.Set("hunter2")
	tt.Frame()
	if !tt.HasText("Show password") || !tt.HasText("Copy password") {
		t.Fatalf("password reveal/copy controls missing: %q", tt.Texts())
	}
	if err := tt.Click("Show password"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !form.revealSecret.Peek() || !tt.HasText("Hide password") {
		t.Fatalf("password did not reveal: reveal=%v texts=%q", form.revealSecret.Peek(), tt.Texts())
	}
	if err := tt.Click("Copy password"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Hide password"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if form.revealSecret.Peek() {
		t.Fatal("password did not hide")
	}

	// Private key file import.
	keyPEM, keyPub, err := generateSSHKeyPair("ed25519", 0, "", "imported")
	if err != nil {
		t.Fatal(err)
	}
	if keyPub == "" {
		t.Fatal("missing public key")
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, []byte(keyPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	previousPicker := credentialKeyFilePicker
	credentialKeyFilePicker = func() (string, error) { return keyPath, nil }
	t.Cleanup(func() { credentialKeyFilePicker = previousPicker })

	form.name.Set("imported-key")
	form.kind.Set("privateKey")
	tt.Frame()
	if err := tt.Click("Import key file"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := form.privateKey.Peek(); got != keyPEM {
		t.Fatalf("imported key mismatch: %q", got)
	}

	// SSH agent key picker.
	blob := startShortPickerAgent(t, "credential key")
	form.kind.Set("sshAgent")
	tt.Frame()
	if err := tt.Click("Choose from agent"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		tt.Frame()
		if form.agentKeyLoaded.Peek() && len(form.agentKeyList.Peek()) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent keys not loaded; err=%q texts=%q", form.agentKeyError.Peek(), tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	if !tt.HasText("ssh-ed25519 credential key") {
		t.Fatalf("agent picker row missing: %q", tt.Texts())
	}
	if err := tt.Click("ssh-ed25519 credential key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if form.agentKeysOpen.Peek() {
		t.Fatal("agent picker should close after selection")
	}
	if got, want := form.publicKey.Peek(), base64.StdEncoding.EncodeToString(blob); got != want {
		t.Fatalf("agent public key = %q want %q", got, want)
	}
	if form.comment.Peek() != "credential key" {
		t.Fatalf("agent comment = %q", form.comment.Peek())
	}
	if !tt.HasText("Selected identity: credential key") {
		t.Fatalf("agent selection summary missing: %q", tt.Texts())
	}
	if err := tt.Click("Save credential"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	creds := application.credentials.Peek()
	found := false
	for _, c := range creds {
		if c.Name == "imported-key" && c.Type == model.CredentialAgent {
			found = true
		}
	}
	if !found {
		t.Fatalf("saved credential missing: %+v", creds)
	}
	noUntracked(t, tt)
}

func TestCredentialEditLoadsSecretAndRejectsEncryptedKeyWithoutPassphrase(t *testing.T) {
	application, tt := unlockedApp(t)
	_, err := application.store.CreateCredential(application.ctx, "prod", model.NewPasswordCredential("hunter2"))
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	application.openAuxPage("credentials")
	tt.Frame()
	if err := tt.Click("Edit credential prod"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.credentialForm.Peek()
	if form == nil || form.password.Peek() != "hunter2" {
		t.Fatalf("edit form should prefill the decrypted secret: %+v", form)
	}
	if err := tt.Click("Copy password"); err != nil {
		t.Fatalf("copy prefilled secret: %v", err)
	}
	tt.Frame()

	// An encrypted key without its passphrase is rejected on save.
	application.credentialFormOpen.Set(false)
	application.openCredentialEditor(nil)
	tt.Frame()
	form = application.credentialForm.Peek()
	encrypted, pub, err := generateSSHKeyPair("ed25519", 0, "opensesame", "locked")
	if err != nil || pub == "" {
		t.Fatal(err)
	}
	form.name.Set("locked-key")
	form.kind.Set("privateKey")
	form.privateKey.Set(encrypted)
	tt.Frame()
	if err := tt.Click("Save credential"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.Contains(strings.ToLower(form.errorMsg.Peek()), "passphrase-protected") {
		t.Fatalf("passphrase error missing: %q", form.errorMsg.Peek())
	}
	form.passphrase.Set("opensesame")
	tt.Frame()
	if err := tt.Click("Save credential"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	creds := application.credentials.Peek()
	found := false
	for _, item := range creds {
		if item.Name == "locked-key" && item.Type == model.CredentialPrivateKey {
			found = true
			decrypted, err := application.store.DecryptCredential(application.ctx, item)
			if err != nil || decrypted.KeyPassphrase == nil || *decrypted.KeyPassphrase != "opensesame" {
				t.Fatalf("decrypted key credential = %+v err=%v", decrypted, err)
			}
		}
	}
	if !found {
		t.Fatalf("saved credentials = %+v", creds)
	}
	noUntracked(t, tt)
}
