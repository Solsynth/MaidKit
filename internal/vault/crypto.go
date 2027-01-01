// Package vault implements MaidKit's encrypted vault: a SQLite database whose
// data key is wrapped by a password-derived key, plus the portable encryption
// used by exports and backups.
//
// The wire formats and encryption contexts match the Flutter MaidKit vault so
// existing `.maidkit` files and exports open in this port:
//
//   - KDF: PBKDF2-HMAC-SHA256, 310000 iterations, 32-byte key
//   - Cipher: AES-256-GCM, 12-byte nonce, ciphertext followed by the 16-byte tag
//   - Encoding: unpadded base64url
//   - AAD contexts: "vault-key", "verifier", "server-credential",
//     "server-proxy-password", "portable-archive", ...
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/pbkdf2"
)

const (
	// KDFIterations is MaidKit's PBKDF2 work factor for wrapping vault keys.
	KDFIterations = 310000
	keySize       = 32
	nonceSize     = 12
	saltSize      = 16
)

var (
	// ErrLocked is returned when an operation needs an unlocked vault.
	ErrLocked = errors.New("vault: locked")
	// ErrWrongPassphrase is returned when a password cannot unwrap the data
	// key or decrypt a portable archive.
	ErrWrongPassphrase = errors.New("vault: incorrect passphrase")
	// ErrNoVault is returned when a vault file has no metadata row.
	ErrNoVault = errors.New("vault: no vault in database")
	// ErrVaultExists is returned when creating a vault in a database that
	// already has one.
	ErrVaultExists = errors.New("vault: vault already exists")
	// ErrFormat is returned for malformed vault or archive data.
	ErrFormat = errors.New("vault: invalid format")
)

// Sealed is one encrypted value as stored in a vault column: base64url
// ciphertext (including the GCM tag) and its base64url nonce.
type Sealed struct {
	Bytes string
	Nonce string
}

// DeriveKey stretches a password with PBKDF2-HMAC-SHA256.
func DeriveKey(password string, salt []byte) []byte {
	return pbkdf2.Key([]byte(password), salt, KDFIterations, keySize, sha256.New)
}

// Encrypt seals plaintext under key with AES-256-GCM and the context as AAD.
// The returned ciphertext is ciphertext || tag.
func Encrypt(key, plaintext []byte, context string) (ciphertext, nonce []byte, err error) {
	if len(key) != keySize {
		return nil, nil, fmt.Errorf("%w: key must be %d bytes", ErrFormat, keySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, []byte(context))
	return ciphertext, nonce, nil
}

// Decrypt opens ciphertext with AES-256-GCM and the context as AAD.
func Decrypt(key, ciphertext, nonce []byte, context string) ([]byte, error) {
	if len(key) != keySize || len(nonce) != nonceSize {
		return nil, ErrFormat
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(context))
	if err != nil {
		return nil, ErrWrongPassphrase
	}
	return plain, nil
}

// SealString encrypts value under key with context, returning column values.
func SealString(key []byte, value, context string) (Sealed, error) {
	ct, nonce, err := Encrypt(key, []byte(value), context)
	if err != nil {
		return Sealed{}, err
	}
	return Sealed{Bytes: Encode(ct), Nonce: Encode(nonce)}, nil
}

// OpenString decrypts a Sealed value under key with context.
func OpenString(key []byte, sealed Sealed, context string) (string, error) {
	ct, err := Decode(sealed.Bytes)
	if err != nil {
		return "", err
	}
	nonce, err := Decode(sealed.Nonce)
	if err != nil {
		return "", err
	}
	plain, err := Decrypt(key, ct, nonce, context)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Encode encodes bytes the way MaidKit stores encrypted columns: unpadded
// base64url.
func Encode(b []byte) string { return base64.URLEncoding.EncodeToString(b) }

// Decode accepts padded or unpadded base64url.
func Decode(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	b, err := base64.URLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid base64url", ErrFormat)
	}
	return b, nil
}

// PortableBlock is the JSON envelope of a password-encrypted archive or
// connections secrets block.
type PortableBlock struct {
	Version    int    `json:"version"`
	Salt       string `json:"salt"`
	Ciphertext string `json:"ciphertext"`
	Nonce      string `json:"nonce"`
}

// EncryptPortable encrypts plaintext with a passphrase, independently of any
// vault data key. The result is the JSON envelope used by MaidKit exports,
// backups and sync.
func EncryptPortable(plaintext, passphrase string) (string, error) {
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := DeriveKey(passphrase, salt)
	ct, nonce, err := Encrypt(key, []byte(plaintext), "portable-archive")
	if err != nil {
		return "", err
	}
	block := PortableBlock{
		Version:    1,
		Salt:       Encode(salt),
		Ciphertext: Encode(ct),
		Nonce:      Encode(nonce),
	}
	data, err := json.Marshal(block)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// DecryptPortable opens a portable archive envelope with passphrase.
func DecryptPortable(archive, passphrase string) (string, error) {
	var block PortableBlock
	if err := json.Unmarshal([]byte(archive), &block); err != nil {
		return "", fmt.Errorf("%w: %v", ErrFormat, err)
	}
	if block.Version != 1 {
		return "", fmt.Errorf("%w: unsupported archive version %d", ErrFormat, block.Version)
	}
	salt, err := Decode(block.Salt)
	if err != nil || len(salt) == 0 {
		return "", fmt.Errorf("%w: invalid salt", ErrFormat)
	}
	ct, err := Decode(block.Ciphertext)
	if err != nil {
		return "", err
	}
	nonce, err := Decode(block.Nonce)
	if err != nil {
		return "", err
	}
	key := DeriveKey(passphrase, salt)
	plain, err := Decrypt(key, ct, nonce, "portable-archive")
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}
