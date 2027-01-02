package app

import (
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"maidkit/internal/model"
)

func TestGeneratePasswordClasses(t *testing.T) {
	pw, err := generatePassword(24, true, true, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(pw) != 24 {
		t.Fatalf("length = %d", len(pw))
	}
	classes := map[string]bool{}
	for _, r := range pw {
		switch {
		case strings.ContainsRune(passwordLower, r):
			classes["lower"] = true
		case strings.ContainsRune(passwordUpper, r):
			classes["upper"] = true
		case strings.ContainsRune(passwordDigits, r):
			classes["digits"] = true
		case strings.ContainsRune(passwordSymbols, r):
			classes["symbols"] = true
		default:
			t.Fatalf("unexpected character %q", r)
		}
	}
	if len(classes) != 4 {
		t.Fatalf("classes = %v", classes)
	}
	// Requested length shorter than enabled classes grows to cover each class.
	short, err := generatePassword(1, true, true, true, true)
	if err != nil || len(short) != 4 {
		t.Fatalf("short password = %q err=%v", short, err)
	}
	if _, err := generatePassword(8, false, false, false, false); err == nil {
		t.Fatal("empty classes should fail")
	}
}

func TestGenerateSSHKeyPairRejectsUnsupportedRSABits(t *testing.T) {
	if _, _, err := generateSSHKeyPair("rsa", 1024, "", ""); err == nil {
		t.Fatal("1024-bit RSA should be rejected")
	}
	if _, _, err := generateSSHKeyPair("dsa", 0, "", ""); err == nil {
		t.Fatal("unsupported key type should fail")
	}
}

func TestGenerateSSHKeyPairOpenSSH(t *testing.T) {
	priv, pub, err := generateSSHKeyPair("ed25519", 0, "", "tester")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(priv, "BEGIN OPENSSH PRIVATE KEY") || !strings.HasPrefix(pub, "ssh-ed25519 ") || !strings.HasSuffix(pub, " tester") {
		t.Fatalf("key = %q pub=%q", priv, pub)
	}
	signer, err := ssh.ParsePrivateKey([]byte(priv))
	if err != nil {
		t.Fatalf("parse private: %v", err)
	}
	if signer.PublicKey().Type() != "ssh-ed25519" {
		t.Fatalf("type = %q", signer.PublicKey().Type())
	}
	if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pub)); err != nil {
		t.Fatalf("parse public: %v", err)
	}

	encrypted, pub2, err := generateSSHKeyPair("ed25519", 0, "passphrase", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ssh.ParsePrivateKey([]byte(encrypted)); err == nil {
		t.Fatal("encrypted key should need a passphrase")
	}
	if _, err := ssh.ParsePrivateKeyWithPassphrase([]byte(encrypted), []byte("passphrase")); err != nil {
		t.Fatalf("parse encrypted: %v", err)
	}
	if !strings.Contains(pub2, " maidkit") {
		t.Fatalf("default comment missing: %q", pub2)
	}
	rsaPriv, rsaPub, err := generateSSHKeyPair("rsa", 2048, "", "tester")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rsaPub, "ssh-rsa ") {
		t.Fatalf("rsa public = %q", rsaPub)
	}
	if _, err := ssh.ParsePrivateKey([]byte(rsaPriv)); err != nil {
		t.Fatalf("parse rsa: %v", err)
	}
}

func TestCredentialDialogGenerators(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := tt.Click("Session actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Credentials"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add credential"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Generate"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.credentialForm.Peek()
	if form == nil || len(form.password.Peek()) != 20 {
		t.Fatalf("generated password form=%+v", form)
	}
	if !form.revealSecret.Peek() {
		t.Fatal("generated password should be revealed")
	}
	form.name.Set("generated-key")
	form.kind.Set("privateKey")
	tt.Frame()
	waitFor(t, tt, func() bool { return tt.HasText("Generate SSH key") }, "key generate button")
	if err := tt.Click("Generate SSH key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !form.keyGenOpen.Peek() {
		t.Fatal("key generator dialog did not open")
	}
	if err := tt.Click("Generate key"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return form.keyGenPublic.Peek() != "" && !form.keyGenBusy.Peek() }, "key generation")
	tt.Frame()
	if !strings.HasPrefix(form.keyGenPublic.Peek(), "ssh-ed25519 ") || !strings.HasSuffix(form.keyGenPublic.Peek(), " maidkit") {
		t.Fatalf("generated public key = %q", form.keyGenPublic.Peek())
	}
	if err := tt.Click("Use key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.Contains(form.privateKey.Peek(), "BEGIN OPENSSH PRIVATE KEY") || form.generatedPublic.Peek() == "" {
		t.Fatalf("key not inserted: %q pub=%q", form.privateKey.Peek(), form.generatedPublic.Peek())
	}
	if form.keyGenOpen.Peek() {
		t.Fatal("generator dialog should close after use")
	}
	if err := tt.Click("Save credential"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	creds, _ := application.store.ListCredentials(application.ctx)
	found := false
	for _, c := range creds {
		if c.Name == "generated-key" {
			found = true
			if c.Type != model.CredentialPrivateKey {
				t.Fatalf("saved credential type = %q", c.Type)
			}
			decrypted, err := application.store.DecryptCredential(application.ctx, c)
			if err != nil || decrypted.PrivateKey == nil || !strings.Contains(*decrypted.PrivateKey, "BEGIN OPENSSH PRIVATE KEY") {
				t.Fatalf("decrypted credential = %+v err=%v", decrypted, err)
			}
		}
	}
	if !found {
		t.Fatalf("saved credentials = %+v", creds)
	}
	noUntracked(t, tt)
}

func TestCredentialKeyGeneratorRSAParity(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAuxPage("credentials")
	tt.Frame()
	application.openCredentialEditor(nil)
	tt.Frame()
	form := application.credentialForm.Peek()
	form.kind.Set("privateKey")
	tt.Frame()
	if err := tt.Click("Generate SSH key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form.keyGenType.Set("rsa")
	form.keyGenBits.Set("2048")
	form.keyGenComment.Set("ops key")
	tt.Frame()
	if err := tt.Click("Generate key"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return form.keyGenPublic.Peek() != "" && !form.keyGenBusy.Peek() }, "rsa key generation")
	tt.Frame()
	pub := form.keyGenPublic.Peek()
	if !strings.HasPrefix(pub, "ssh-rsa ") || !strings.HasSuffix(pub, " ops key") {
		t.Fatalf("rsa public key = %q", pub)
	}
	if !tt.HasText(pub) {
		t.Fatalf("public key not shown: %q", tt.Texts())
	}
	if err := tt.Click("Use key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.HasPrefix(form.generatedPublic.Peek(), "ssh-rsa ") {
		t.Fatalf("inserted public = %q", form.generatedPublic.Peek())
	}
	noUntracked(t, tt)
}
