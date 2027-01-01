// Package store persists MaidKit's models in the unlocked vault database. It
// owns the SQL for servers, credentials, snippets, history and workspace
// snapshots, and handles the vault encryption of secret columns.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/sqlutil"
	"maidkit/internal/vault"
)

// ErrNotFound is returned when a row does not exist (or was soft-deleted).
var ErrNotFound = errors.New("store: not found")

// ErrLocked is returned when an operation needs an unlocked vault.
var ErrLocked = vault.ErrLocked

// Store is the repository over one unlocked vault.
type Store struct {
	vault *vault.Vault
	now   func() time.Time
}

// New returns a Store over v. Operations that touch encrypted values require
// the vault to be unlocked.
func New(v *vault.Vault) *Store {
	return &Store{vault: v, now: func() time.Time { return time.Now().UTC() }}
}

// Vault returns the underlying vault.
func (s *Store) Vault() *vault.Vault { return s.vault }

// DB returns the underlying database connection.
func (s *Store) DB() *sql.DB { return s.vault.DB() }

// VaultEncrypt seals a value with the vault data key.
func (s *Store) VaultEncrypt(value, context string) (vault.Sealed, error) {
	return s.vault.Encrypt(value, context)
}

// VaultDecrypt opens a sealed value.
func (s *Store) VaultDecrypt(sealed vault.Sealed, context string) (string, error) {
	return s.vault.Decrypt(sealed, context)
}

// --- credentials ---

const credentialColumns = `id, name, credential_type, encrypted_credential,
	credential_nonce, created_at, updated_at`

// ListCredentials returns every saved credential ordered by name.
func (s *Store) ListCredentials(ctx context.Context) ([]model.Credential, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+credentialColumns+`
		FROM saved_credentials ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	out := make([]model.Credential, 0, len(rows))
	for _, row := range rows {
		out = append(out, credentialFromRow(row))
	}
	return out, nil
}

// CredentialByID reads one saved credential.
func (s *Store) CredentialByID(ctx context.Context, id int64) (model.Credential, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+credentialColumns+`
		FROM saved_credentials WHERE id = ?`, id)
	if err != nil {
		return model.Credential{}, err
	}
	if !ok {
		return model.Credential{}, ErrNotFound
	}
	return credentialFromRow(row), nil
}

func credentialFromRow(row sqlutil.Row) model.Credential {
	return model.Credential{
		ID:                  row.Int("id"),
		Name:                row.String("name"),
		Type:                model.CredentialType(row.String("credential_type")),
		EncryptedCredential: row.String("encrypted_credential"),
		CredentialNonce:     row.String("credential_nonce"),
		Created:             row.Time("created_at"),
		Updated:             row.Time("updated_at"),
	}
}

func (s *Store) encryptCredential(cred model.ServerCredential) (vault.Sealed, error) {
	return s.vault.Encrypt(cred.Encode(), "server-credential")
}

// CreateCredential saves a new named credential, encrypted under the vault
// data key, and returns its row.
func (s *Store) CreateCredential(ctx context.Context, name string, cred model.ServerCredential) (model.Credential, error) {
	if err := cred.Validate(); err != nil {
		return model.Credential{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return model.Credential{}, errors.New("credential name is required")
	}
	sealed, err := s.encryptCredential(cred)
	if err != nil {
		return model.Credential{}, err
	}
	now := s.now()
	res, err := s.DB().ExecContext(ctx, `INSERT INTO saved_credentials
		(name, credential_type, encrypted_credential, credential_nonce, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		name, string(cred.Type), sealed.Bytes, sealed.Nonce, now.Unix(), now.Unix())
	if err != nil {
		return model.Credential{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.Credential{}, err
	}
	return s.CredentialByID(ctx, id)
}

// UpdateCredential renames and/or replaces a saved credential. A nil cred
// keeps the existing secret and only renames.
func (s *Store) UpdateCredential(ctx context.Context, id int64, name string, cred *model.ServerCredential) (model.Credential, error) {
	existing, err := s.CredentialByID(ctx, id)
	if err != nil {
		return model.Credential{}, err
	}
	if name = strings.TrimSpace(name); name == "" {
		name = existing.Name
	}
	encrypted := existing.EncryptedCredential
	nonce := existing.CredentialNonce
	credType := string(existing.Type)
	if cred != nil {
		if err := cred.Validate(); err != nil {
			return model.Credential{}, err
		}
		sealed, err := s.encryptCredential(*cred)
		if err != nil {
			return model.Credential{}, err
		}
		encrypted, nonce, credType = sealed.Bytes, sealed.Nonce, string(cred.Type)
	}
	_, err = s.DB().ExecContext(ctx, `UPDATE saved_credentials
		SET name = ?, credential_type = ?, encrypted_credential = ?,
		    credential_nonce = ?, updated_at = ? WHERE id = ?`,
		name, credType, encrypted, nonce, s.now().Unix(), id)
	if err != nil {
		return model.Credential{}, err
	}
	return s.CredentialByID(ctx, id)
}

// DeleteCredential removes a credential and unlinks every server referencing
// it in one transaction.
func (s *Store) DeleteCredential(ctx context.Context, id int64) error {
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE servers SET credential_id = NULL WHERE credential_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM saved_credentials WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// ServersUsingCredential counts live servers referencing a credential.
func (s *Store) ServersUsingCredential(ctx context.Context, id int64) (int, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT COUNT(*) AS n FROM servers
		WHERE credential_id = ? AND deleted_at IS NULL`, id)
	if err != nil || !ok {
		return 0, err
	}
	return int(row.Int("n")), nil
}

// DecryptCredential decrypts a saved credential row.
func (s *Store) DecryptCredential(ctx context.Context, row model.Credential) (model.ServerCredential, error) {
	plain, err := s.vault.Decrypt(vault.Sealed{Bytes: row.EncryptedCredential, Nonce: row.CredentialNonce}, "server-credential")
	if err != nil {
		return model.ServerCredential{}, err
	}
	return model.DecodeCredential(plain), nil
}

// CredentialForServer returns the server's decrypted credential, or none when
// it has no credential or one cannot be decrypted.
func (s *Store) CredentialForServer(ctx context.Context, server model.Server) (model.ServerCredential, error) {
	if server.CredentialID != nil {
		row, err := s.CredentialByID(ctx, *server.CredentialID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return model.NoneCredential(), nil
			}
			return model.ServerCredential{}, err
		}
		return s.DecryptCredential(ctx, row)
	}
	// Legacy inline credential columns from older vaults.
	if server.EncryptedCredential != nil && server.CredentialNonce != nil && *server.EncryptedCredential != "" {
		plain, err := s.vault.Decrypt(vault.Sealed{Bytes: *server.EncryptedCredential, Nonce: *server.CredentialNonce}, "server-credential")
		if err != nil {
			return model.ServerCredential{}, err
		}
		return model.DecodeCredential(plain), nil
	}
	return model.NoneCredential(), nil
}

// ProxyForServer returns the server's decrypted proxy config, or nil when it
// does not use a proxy.
func (s *Store) ProxyForServer(ctx context.Context, server model.Server) (*model.ServerProxy, error) {
	if server.Proxy == nil || server.Proxy.Type == "" || server.Proxy.Type == model.ProxyNone || server.Proxy.Host == "" {
		return nil, nil
	}
	proxy := *server.Proxy
	if server.EncryptedProxyPassword != nil && server.ProxyPasswordNonce != nil && *server.EncryptedProxyPassword != "" {
		plain, err := s.vault.Decrypt(vault.Sealed{
			Bytes: *server.EncryptedProxyPassword, Nonce: *server.ProxyPasswordNonce,
		}, "server-proxy-password")
		if err != nil {
			return nil, err
		}
		proxy.Password = &plain
	}
	return &proxy, nil
}

// MaidCafeMetricsSecretFor decrypts the stored MaidCafe metrics secret, or
// returns "" when none is stored.
func (s *Store) MaidCafeMetricsSecretFor(ctx context.Context, server model.Server) (string, error) {
	if server.EncryptedMaidCafeMetricsSecret == nil || server.MaidCafeMetricsSecretNonce == nil || *server.EncryptedMaidCafeMetricsSecret == "" {
		return "", nil
	}
	return s.vault.Decrypt(vault.Sealed{
		Bytes: *server.EncryptedMaidCafeMetricsSecret,
		Nonce: *server.MaidCafeMetricsSecretNonce,
	}, "maidcafe-metrics-secret")
}

// MaidCafeTerminalSecretFor decrypts the stored dedicated MaidCafe terminal
// secret, or returns "" when none is stored.
func (s *Store) MaidCafeTerminalSecretFor(ctx context.Context, server model.Server) (string, error) {
	if server.EncryptedMaidCafeTerminalSecret == nil || server.MaidCafeTerminalSecretNonce == nil || *server.EncryptedMaidCafeTerminalSecret == "" {
		return "", nil
	}
	return s.vault.Decrypt(vault.Sealed{
		Bytes: *server.EncryptedMaidCafeTerminalSecret,
		Nonce: *server.MaidCafeTerminalSecretNonce,
	}, "maidcafe-terminal-secret")
}

// MaidCafeSecretFor returns the credential a MaidCafe metrics/daemon request
// presents: the dedicated terminal secret when stored, otherwise the metrics
// secret (matching the Flutter client and daemon fallback).
func (s *Store) MaidCafeSecretFor(ctx context.Context, server model.Server) (string, error) {
	if sec, err := s.MaidCafeTerminalSecretFor(ctx, server); err == nil && sec != "" {
		return sec, nil
	}
	return s.MaidCafeMetricsSecretFor(ctx, server)
}

// --- shared helpers ---

func newUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("store: crypto/rand: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// GetSetting reads a vault-scoped key from app_settings.
func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT value FROM app_settings WHERE key = ?`, key)
	if err != nil || !ok {
		return "", false, err
	}
	return row.String("value"), true, nil
}

// SetSetting writes a vault-scoped key into app_settings.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB().ExecContext(ctx, `INSERT INTO app_settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// DeleteSetting removes a vault-scoped key.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	_, err := s.DB().ExecContext(ctx, `DELETE FROM app_settings WHERE key = ?`, key)
	return err
}
