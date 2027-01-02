// Package vault implements MaidKit's encrypted vault: a SQLite database whose
// data key is wrapped by a password-derived key, plus the portable encryption
// used by exports and backups.
//
// The wire formats and encryption contexts match the Flutter MaidKit vault so
// existing `.maidkit` files and exports open in this port:
//
//   - KDF: PBKDF2-HMAC-SHA256, 310000 iterations, 32-byte key
//   - Cipher: AES-256-GCM, 12-byte nonce, ciphertext followed by the 16-byte tag
//   - Encoding: base64url
//   - AAD contexts: "vault-key", "verifier", "server-credential",
//     "server-proxy-password", "portable-archive", ...
package vault

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"maidkit/internal/sqlutil"

	_ "modernc.org/sqlite"
)

// verifierPlaintext is what the data key encrypts to prove it was unwrapped
// correctly. It matches the Flutter vault.
const verifierPlaintext = "MaidKit vault v1"

// Vault is one open `.maidkit` SQLite database and its unlock state.
type Vault struct {
	path string
	db   *sql.DB
	now  func() time.Time

	mu     sync.RWMutex
	key    []byte
	closed bool
}

// Open opens the vault database at path without unlocking it. A missing file
// is created, so check HasVault or use OpenExisting.
func Open(ctx context.Context, path string) (*Vault, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	// One connection keeps writes serialized and transaction semantics simple
	// for a single-user vault file; readers wait on the same connection.
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	v := &Vault{path: path, db: db, now: time.Now}
	if err := v.ensureSchema(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return v, nil
}

// Create creates a new vault in path (which must not already hold one) and
// returns it unlocked.
func Create(ctx context.Context, path, password string) (*Vault, error) {
	v, err := Open(ctx, path)
	if err != nil {
		return nil, err
	}
	if exists, err := v.HasVault(ctx); err != nil {
		_ = v.Close()
		return nil, err
	} else if exists {
		_ = v.Close()
		return nil, ErrVaultExists
	}
	salt, err := randomBytes(saltSize)
	if err != nil {
		_ = v.Close()
		return nil, err
	}
	wrappingKey := DeriveKey(password, salt)
	dataKey, err := randomBytes(keySize)
	if err != nil {
		_ = v.Close()
		return nil, err
	}
	wrapped, err := SealString(wrappingKey, string(dataKey), "vault-key")
	if err != nil {
		_ = v.Close()
		return nil, err
	}
	verifier, err := SealString(dataKey, verifierPlaintext, "verifier")
	if err != nil {
		_ = v.Close()
		return nil, err
	}
	_, err = v.db.ExecContext(ctx, `INSERT INTO vault_metadata
		(format_version, salt, wrapped_data_key, wrapped_data_key_nonce,
		 verifier, verifier_nonce, created_at)
		VALUES (1, ?, ?, ?, ?, ?, ?)`,
		Encode(salt), wrapped.Bytes, wrapped.Nonce, verifier.Bytes, verifier.Nonce,
		v.now().Unix())
	if err != nil {
		_ = v.Close()
		return nil, err
	}
	v.setKey(dataKey)
	if err := v.SetSyncPassphrase(ctx, password); err != nil {
		_ = v.Close()
		return nil, err
	}
	return v, nil
}

// Close closes the underlying database and locks the vault.
func (v *Vault) Close() error {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return nil
	}
	v.closed = true
	v.key = nil
	v.mu.Unlock()
	return v.db.Close()
}

// Path returns the vault file path.
func (v *Vault) Path() string { return v.path }

// DB exposes the underlying SQLite connection for the store package.
func (v *Vault) DB() *sql.DB { return v.db }

func (v *Vault) ensureSchema(ctx context.Context) error {
	for _, stmt := range schemaStatements {
		if _, err := v.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	for _, stmt := range removedSchemaStatements {
		if _, err := v.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

// HasVault reports whether the database has a vault metadata row.
func (v *Vault) HasVault(ctx context.Context) (bool, error) {
	row, ok, err := sqlutil.QueryOne(ctx, v.db, `SELECT COUNT(*) AS n FROM vault_metadata`)
	if err != nil {
		return false, err
	}
	return ok && row.Int("n") > 0, nil
}

// IsUnlocked reports whether the data key is held in memory.
func (v *Vault) IsUnlocked() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.key) == keySize && !v.closed
}

// Lock forgets the data key.
func (v *Vault) Lock() {
	v.mu.Lock()
	v.key = nil
	v.mu.Unlock()
}

func (v *Vault) setKey(key []byte) {
	v.mu.Lock()
	v.key = append([]byte(nil), key...)
	v.mu.Unlock()
}

func (v *Vault) dataKey() ([]byte, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if len(v.key) != keySize || v.closed {
		return nil, ErrLocked
	}
	return v.key, nil
}

type metadata struct {
	ID                    int64
	FormatVersion         int64
	Salt                  string
	WrappedDataKey        string
	WrappedDataKeyNonce   string
	Verifier              string
	VerifierNonce         string
	SyncPassphraseCipher  *string
	SyncPassphraseNonce   *string
	EncryptedTailscaleKey *string
	TailscaleKeyNonce     *string
	CreatedAt             time.Time
}

func (v *Vault) metadata(ctx context.Context) (metadata, error) {
	rows, err := sqlutil.Query(ctx, v.db, `SELECT id, format_version, salt, wrapped_data_key,
		wrapped_data_key_nonce, verifier, verifier_nonce,
		sync_passphrase_ciphertext, sync_passphrase_nonce,
		encrypted_tailscale_auth_key, tailscale_auth_key_nonce, created_at
		FROM vault_metadata ORDER BY id ASC`)
	if err != nil {
		return metadata{}, err
	}
	if len(rows) == 0 {
		return metadata{}, ErrNoVault
	}
	// A browser build once appended duplicate rows; keep the first, as the
	// Flutter vault does, and drop the rest.
	for _, row := range rows[1:] {
		_, _ = v.db.ExecContext(ctx, `DELETE FROM vault_metadata WHERE id = ?`, row.Int("id"))
	}
	row := rows[0]
	return metadata{
		ID:                    row.Int("id"),
		FormatVersion:         row.Int("format_version"),
		Salt:                  row.String("salt"),
		WrappedDataKey:        row.String("wrapped_data_key"),
		WrappedDataKeyNonce:   row.String("wrapped_data_key_nonce"),
		Verifier:              row.String("verifier"),
		VerifierNonce:         row.String("verifier_nonce"),
		SyncPassphraseCipher:  row.StringPtr("sync_passphrase_ciphertext"),
		SyncPassphraseNonce:   row.StringPtr("sync_passphrase_nonce"),
		EncryptedTailscaleKey: row.StringPtr("encrypted_tailscale_auth_key"),
		TailscaleKeyNonce:     row.StringPtr("tailscale_auth_key_nonce"),
		CreatedAt:             row.Time("created_at"),
	}, nil
}

// Unlock derives the wrapping key and opens the data key. It returns
// ErrWrongPassphrase when the password does not verify.
func (v *Vault) Unlock(ctx context.Context, password string) error {
	m, err := v.metadata(ctx)
	if err != nil {
		return err
	}
	salt, err := Decode(m.Salt)
	if err != nil {
		return fmt.Errorf("%w: invalid salt", ErrFormat)
	}
	wrappingKey := DeriveKey(password, salt)
	wrapped, err := Decode(m.WrappedDataKey)
	if err != nil {
		return fmt.Errorf("%w: invalid wrapped key", ErrFormat)
	}
	nonce, err := Decode(m.WrappedDataKeyNonce)
	if err != nil {
		return fmt.Errorf("%w: invalid wrapped key nonce", ErrFormat)
	}
	plainKey, err := Decrypt(wrappingKey, wrapped, nonce, "vault-key")
	if err != nil {
		if errors.Is(err, ErrWrongPassphrase) {
			return ErrWrongPassphrase
		}
		return err
	}
	if len(plainKey) != keySize {
		return fmt.Errorf("%w: invalid data key length", ErrFormat)
	}
	verifier, err := Decode(m.Verifier)
	if err != nil {
		return ErrWrongPassphrase
	}
	verifierNonce, err := Decode(m.VerifierNonce)
	if err != nil {
		return ErrWrongPassphrase
	}
	if _, err := Decrypt(plainKey, verifier, verifierNonce, "verifier"); err != nil {
		return ErrWrongPassphrase
	}
	v.setKey(plainKey)
	if err := v.SetSyncPassphrase(ctx, password); err != nil {
		return err
	}
	return nil
}

// ChangePassword rewraps the stored data key with a new password. The data
// key does not change, so existing ciphertexts stay readable.
func (v *Vault) ChangePassword(ctx context.Context, newPassword string) error {
	key, err := v.dataKey()
	if err != nil {
		return err
	}
	m, err := v.metadata(ctx)
	if err != nil {
		return err
	}
	salt, err := randomBytes(saltSize)
	if err != nil {
		return err
	}
	wrappingKey := DeriveKey(newPassword, salt)
	wrapped, err := SealString(wrappingKey, string(key), "vault-key")
	if err != nil {
		return err
	}
	_, err = v.db.ExecContext(ctx, `UPDATE vault_metadata
		SET salt = ?, wrapped_data_key = ?, wrapped_data_key_nonce = ?
		WHERE id = ?`,
		Encode(salt), wrapped.Bytes, wrapped.Nonce, m.ID)
	if err != nil {
		return err
	}
	return v.SetSyncPassphrase(ctx, newPassword)
}

// ExportDataKey returns the base64-encoded vault data key while unlocked so it
// can be stored in the OS credential store for biometric unlock.
func (v *Vault) ExportDataKey() (string, error) {
	key, err := v.dataKey()
	if err != nil {
		return "", err
	}
	return Encode(key), nil
}

// UnlockWithDataKey verifies a stored base64-encoded data key against the
// vault metadata verifier and unlocks the vault without prompting for the
// password.
func (v *Vault) UnlockWithDataKey(ctx context.Context, encoded string) error {
	plainKey, err := Decode(encoded)
	if err != nil || len(plainKey) != keySize {
		return ErrWrongPassphrase
	}
	m, err := v.metadata(ctx)
	if err != nil {
		return err
	}
	verifier, err := Decode(m.Verifier)
	if err != nil {
		return ErrWrongPassphrase
	}
	verifierNonce, err := Decode(m.VerifierNonce)
	if err != nil {
		return ErrWrongPassphrase
	}
	if _, err := Decrypt(plainKey, verifier, verifierNonce, "verifier"); err != nil {
		return ErrWrongPassphrase
	}
	v.setKey(plainKey)
	return nil
}

// SetSyncPassphrase stores the passphrase encrypted under the data key so
// cloud sync can recover it, matching the Flutter vault's cached value.
func (v *Vault) SetSyncPassphrase(ctx context.Context, passphrase string) error {
	key, err := v.dataKey()
	if err != nil {
		return err
	}
	sealed, err := SealString(key, passphrase, "sync-passphrase")
	if err != nil {
		return err
	}
	m, err := v.metadata(ctx)
	if err != nil {
		return err
	}
	_, err = v.db.ExecContext(ctx, `UPDATE vault_metadata
		SET sync_passphrase_ciphertext = ?, sync_passphrase_nonce = ?
		WHERE id = ?`, sealed.Bytes, sealed.Nonce, m.ID)
	return err
}

// SyncPassphrase decrypts the stored sync passphrase. It returns "" when the
// vault has none.
func (v *Vault) SyncPassphrase(ctx context.Context) (string, error) {
	key, err := v.dataKey()
	if err != nil {
		return "", err
	}
	m, err := v.metadata(ctx)
	if err != nil {
		return "", err
	}
	if m.SyncPassphraseCipher == nil || m.SyncPassphraseNonce == nil {
		return "", nil
	}
	sealed := Sealed{Bytes: *m.SyncPassphraseCipher, Nonce: *m.SyncPassphraseNonce}
	return OpenString(key, sealed, "sync-passphrase")
}

// StoreTailscaleAuthKey encrypts and stores the Tailscale auth key,
// matching the Flutter vault metadata columns and AAD context.
func (v *Vault) StoreTailscaleAuthKey(ctx context.Context, authKey string) error {
	key, err := v.dataKey()
	if err != nil {
		return err
	}
	sealed, err := SealString(key, authKey, "tailscale-auth-key")
	if err != nil {
		return err
	}
	m, err := v.metadata(ctx)
	if err != nil {
		return err
	}
	_, err = v.db.ExecContext(ctx, `UPDATE vault_metadata
		SET encrypted_tailscale_auth_key = ?, tailscale_auth_key_nonce = ?
		WHERE id = ?`, sealed.Bytes, sealed.Nonce, m.ID)
	return err
}

// TailscaleAuthKey decrypts the stored Tailscale auth key, or "" when none is
// stored.
func (v *Vault) TailscaleAuthKey(ctx context.Context) (string, error) {
	key, err := v.dataKey()
	if err != nil {
		return "", err
	}
	m, err := v.metadata(ctx)
	if err != nil {
		return "", err
	}
	if m.EncryptedTailscaleKey == nil || m.TailscaleKeyNonce == nil {
		return "", nil
	}
	sealed := Sealed{Bytes: *m.EncryptedTailscaleKey, Nonce: *m.TailscaleKeyNonce}
	return OpenString(key, sealed, "tailscale-auth-key")
}

// ClearTailscaleAuthKey removes the stored Tailscale auth key.
func (v *Vault) ClearTailscaleAuthKey(ctx context.Context) error {
	m, err := v.metadata(ctx)
	if err != nil {
		return err
	}
	_, err = v.db.ExecContext(ctx, `UPDATE vault_metadata
		SET encrypted_tailscale_auth_key = NULL, tailscale_auth_key_nonce = NULL
		WHERE id = ?`, m.ID)
	return err
}

// Encrypt seals value under the vault data key with context as AAD.
func (v *Vault) Encrypt(value, context string) (Sealed, error) {
	key, err := v.dataKey()
	if err != nil {
		return Sealed{}, err
	}
	return SealString(key, value, context)
}

// Decrypt opens a value sealed by Encrypt.
func (v *Vault) Decrypt(sealed Sealed, context string) (string, error) {
	key, err := v.dataKey()
	if err != nil {
		return "", err
	}
	return OpenString(key, sealed, context)
}
