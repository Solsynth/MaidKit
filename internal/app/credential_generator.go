package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

const (
	passwordLower     = "abcdefghijkmnopqrstuvwxyz"
	passwordUpper     = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	passwordDigits    = "23456789"
	passwordSymbols   = "!@#$%^&*()-_=+[]{};:,.?/"
	defaultSSHComment = "maidkit"
)

// generatePassword creates a random password containing at least one character
// from each enabled class, matching the Flutter credential generator.
func generatePassword(length int, uppercase, lowercase, digits, symbols bool) (string, error) {
	var classes []string
	if lowercase {
		classes = append(classes, passwordLower)
	}
	if uppercase {
		classes = append(classes, passwordUpper)
	}
	if digits {
		classes = append(classes, passwordDigits)
	}
	if symbols {
		classes = append(classes, passwordSymbols)
	}
	if len(classes) == 0 {
		return "", errors.New("at least one character class must be enabled")
	}
	if length < len(classes) {
		length = len(classes)
	}
	pool := strings.Join(classes, "")
	chars := make([]byte, 0, length)
	for _, class := range classes {
		ch, err := randomChar(class)
		if err != nil {
			return "", err
		}
		chars = append(chars, ch)
	}
	for len(chars) < length {
		ch, err := randomChar(pool)
		if err != nil {
			return "", err
		}
		chars = append(chars, ch)
	}
	// Fisher-Yates shuffle so guaranteed characters are not stuck at the front.
	for i := len(chars) - 1; i > 0; i-- {
		j, err := randomInt(i + 1)
		if err != nil {
			return "", err
		}
		chars[i], chars[j] = chars[j], chars[i]
	}
	return string(chars), nil
}

func randomChar(alphabet string) (byte, error) {
	i, err := randomInt(len(alphabet))
	if err != nil {
		return 0, err
	}
	return alphabet[i], nil
}

func randomInt(n int) (int, error) {
	if n <= 0 {
		return 0, errors.New("empty range")
	}
	// Rejection sampling keeps the distribution uniform.
	limit := 256 - (256 % n)
	buf := make([]byte, 1)
	for {
		if _, err := rand.Read(buf); err != nil {
			return 0, err
		}
		if int(buf[0]) < limit {
			return int(buf[0]) % n, nil
		}
	}
}

// generateCredentialKey fills the credential dialog with a fresh SSH key pair
// and shows the installable public key.
func (a *App) generateCredentialKey(form *credentialForm, kind string, bits int) {
	form.errorMsg.Set("")
	priv, pub, err := generateSSHKeyPair(kind, bits, form.passphrase.Peek(), form.name.Peek())
	if err != nil {
		form.errorMsg.Set(err.Error())
		return
	}
	form.privateKey.Set(priv)
	form.generatedPublic.Set(pub)
}

// generateSSHKeyPair generates an ed25519 or rsa OpenSSH key pair. An optional
// passphrase encrypts the private key with OpenSSH's bcrypt KDF.
func generateSSHKeyPair(keyType string, rsaBits int, passphrase, comment string) (privatePEM, publicKey string, err error) {
	keyType = strings.ToLower(strings.TrimSpace(keyType))
	if keyType == "" {
		keyType = "ed25519"
	}
	comment = strings.TrimSpace(comment)
	if comment == "" {
		comment = defaultSSHComment
	}
	var privateKey any
	switch keyType {
	case "ed25519":
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return "", "", err
		}
		privateKey = priv
	case "rsa":
		if rsaBits == 0 {
			rsaBits = 3072
		}
		if rsaBits < 2048 || rsaBits > 4096 {
			return "", "", fmt.Errorf("unsupported RSA key size %d", rsaBits)
		}
		priv, err := rsa.GenerateKey(rand.Reader, rsaBits)
		if err != nil {
			return "", "", err
		}
		privateKey = priv
	default:
		return "", "", fmt.Errorf("unsupported key type %q", keyType)
	}
	var block *pem.Block
	if strings.TrimSpace(passphrase) != "" {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(privateKey, comment, []byte(passphrase))
	} else {
		block, err = ssh.MarshalPrivateKey(privateKey, comment)
	}
	if err != nil {
		return "", "", err
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		return "", "", err
	}
	pubLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if pubLine != "" {
		pubLine += " " + comment
	}
	return string(pem.EncodeToMemory(block)), pubLine, nil
}
