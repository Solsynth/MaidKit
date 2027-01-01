package vault_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"path/filepath"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/store"
	"maidkit/internal/vault"

	_ "modernc.org/sqlite"
)

// TestOpensFlutterStyleVault builds a database with the Flutter (Drift)
// column names and wire format and verifies this port can unlock it, read its
// servers and decrypt its credentials.
func TestOpensFlutterStyleVault(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.maidkit")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	driftSchema := []string{
		`CREATE TABLE vault_metadata (
			id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
			format_version INTEGER NOT NULL,
			salt TEXT NOT NULL,
			wrapped_data_key TEXT NOT NULL,
			wrapped_data_key_nonce TEXT NOT NULL,
			verifier TEXT NOT NULL,
			verifier_nonce TEXT NOT NULL,
			sync_passphrase_ciphertext TEXT,
			sync_passphrase_nonce TEXT,
			encrypted_tailscale_auth_key TEXT,
			tailscale_auth_key_nonce TEXT,
			created_at INTEGER NOT NULL)`,
		`CREATE TABLE saved_credentials (
			id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			credential_type TEXT NOT NULL,
			encrypted_credential TEXT NOT NULL,
			credential_nonce TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL)`,
		`CREATE TABLE servers (
			id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			host TEXT NOT NULL,
			port INTEGER NOT NULL DEFAULT 22,
			username TEXT NOT NULL,
			last_connected_at INTEGER,
			sync_id TEXT,
			created_at INTEGER,
			updated_at INTEGER,
			deleted_at INTEGER,
			credential_type TEXT,
			encrypted_credential TEXT,
			credential_nonce TEXT,
			credential_id INTEGER,
			host_key_algorithm TEXT,
			host_key_fingerprint TEXT,
			collect_stats INTEGER NOT NULL DEFAULT 1,
			collect_system_info INTEGER NOT NULL DEFAULT 1,
			proxy_type TEXT,
			proxy_host TEXT,
			proxy_port INTEGER,
			proxy_username TEXT,
			encrypted_proxy_password TEXT,
			proxy_password_nonce TEXT,
			jump_host_server_id INTEGER,
			environment TEXT,
			initial_snippets TEXT,
			tags TEXT,
			connection_type TEXT NOT NULL DEFAULT 'ssh',
			serial_config TEXT,
			maid_cafe_daemon_url TEXT,
			encrypted_maid_cafe_webhook_secret TEXT,
			maid_cafe_webhook_secret_nonce TEXT,
			encrypted_maid_cafe_metrics_secret TEXT,
			maid_cafe_metrics_secret_nonce TEXT,
			maid_cafe_terminal_url TEXT,
			encrypted_maid_cafe_terminal_secret TEXT,
			maid_cafe_terminal_secret_nonce TEXT,
			maid_cafe_daemon_id TEXT,
			maid_cafe_terminal_via_cloud INTEGER NOT NULL DEFAULT 0,
			maid_cafe_terminal_port INTEGER,
			maid_cafe_terminal_enabled INTEGER,
			maid_cafe_terminal_user TEXT,
			maid_cafe_terminal_users TEXT,
			sort_order INTEGER,
			file_management_initial_path TEXT,
			file_management_favorites TEXT)`,
		`CREATE UNIQUE INDEX servers_sync_id_unique ON servers (sync_id)`,
	}
	for _, stmt := range driftSchema {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	wrappingKey := vault.DeriveKey("legacy-password", salt)
	dataKey := make([]byte, 32)
	rand.Read(dataKey)
	wrapped, _ := vault.SealString(wrappingKey, string(dataKey), "vault-key")
	verifier, _ := vault.SealString(dataKey, "MaidKit vault v1", "verifier")
	if _, err := db.ExecContext(ctx, `INSERT INTO vault_metadata
		(format_version, salt, wrapped_data_key, wrapped_data_key_nonce, verifier, verifier_nonce, created_at)
		VALUES (1, ?, ?, ?, ?, ?, ?)`,
		vault.Encode(salt), wrapped.Bytes, wrapped.Nonce, verifier.Bytes, verifier.Nonce, 1700000000); err != nil {
		t.Fatal(err)
	}
	cred := model.NewPasswordCredential("hunter2")
	sealed, _ := vault.SealString(dataKey, cred.Encode(), "server-credential")
	res, err := db.ExecContext(ctx, `INSERT INTO saved_credentials
		(name, credential_type, encrypted_credential, credential_nonce, created_at, updated_at)
		VALUES ('prod-cred', 'password', ?, ?, 1700000000, 1700000000)`,
		sealed.Bytes, sealed.Nonce)
	if err != nil {
		t.Fatal(err)
	}
	credID, _ := res.LastInsertId()
	if _, err := db.ExecContext(ctx, `INSERT INTO servers
		(name, host, port, username, sync_id, created_at, updated_at, credential_id,
		 collect_stats, collect_system_info, connection_type, sort_order)
		VALUES ('legacy-box', '10.1.2.3', 2222, 'root', 'legacy-sync', 1700000000, 1700000000, ?,
		 1, 1, 'ssh', 0)`, credID); err != nil {
		t.Fatal(err)
	}
	db.Close()

	v, err := vault.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if err := v.Unlock(ctx, "legacy-password"); err != nil {
		t.Fatalf("unlock legacy vault: %v", err)
	}
	s := store.New(v)
	servers, err := s.ListServers(ctx)
	if err != nil || len(servers) != 1 {
		t.Fatalf("servers = %+v, %v", servers, err)
	}
	srv := servers[0]
	if srv.Name != "legacy-box" || srv.Host != "10.1.2.3" || srv.Port != 2222 || srv.SyncID != "legacy-sync" {
		t.Fatalf("server = %+v", srv)
	}
	got, err := s.CredentialForServer(ctx, srv)
	if err != nil || got.Password == nil || *got.Password != "hunter2" {
		t.Fatalf("credential = %+v, %v", got, err)
	}
	// Create a new server into the legacy database, exercising columns our
	// schema adds/uses with Drift's naming.
	if _, err := s.CreateServer(ctx, model.ServerDraft{
		Name: "new-box", Host: "10.9.9.9", Username: "ops", ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatalf("write into legacy vault: %v", err)
	}
}
