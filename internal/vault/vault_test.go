package vault

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestCryptoRoundTripAndContextBinding(t *testing.T) {
	key := DeriveKey("correct horse", []byte("0123456789abcdef"))
	if len(key) != 32 {
		t.Fatalf("key length = %d, want 32", len(key))
	}
	sealed, err := SealString(key, "hunter2", "server-credential")
	if err != nil {
		t.Fatal(err)
	}
	// Padded base64url is what the Flutter vault writes.
	if _, err := base64.URLEncoding.DecodeString(sealed.Bytes); err != nil {
		t.Fatalf("ciphertext is not padded base64url: %v", err)
	}
	if _, err := base64.URLEncoding.DecodeString(sealed.Nonce); err != nil {
		t.Fatalf("nonce is not padded base64url: %v", err)
	}
	got, err := OpenString(key, sealed, "server-credential")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hunter2" {
		t.Fatalf("plaintext = %q", got)
	}
	// A different AAD context must fail.
	if _, err := OpenString(key, sealed, "server-proxy-password"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("wrong context error = %v, want ErrWrongPassphrase", err)
	}
	// A different key must fail.
	if _, err := OpenString(DeriveKey("wrong", []byte("0123456789abcdef")), sealed, "server-credential"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("wrong key error = %v", err)
	}
	// Unpadded base64url decodes too.
	unpadded := Sealed{
		Bytes: strings.TrimRight(sealed.Bytes, "="),
		Nonce: strings.TrimRight(sealed.Nonce, "="),
	}
	if got, err := OpenString(key, unpadded, "server-credential"); err != nil || got != "hunter2" {
		t.Fatalf("unpadded decode = %q, %v", got, err)
	}
}

func TestPortableArchiveFormat(t *testing.T) {
	archive, err := EncryptPortable(`{"hello":"world"}`, "pass phrase")
	if err != nil {
		t.Fatal(err)
	}
	var block map[string]any
	if err := json.Unmarshal([]byte(archive), &block); err != nil {
		t.Fatal(err)
	}
	if block["version"] != float64(1) {
		t.Fatalf("version = %v", block["version"])
	}
	for _, key := range []string{"salt", "ciphertext", "nonce"} {
		if s, ok := block[key].(string); !ok || s == "" {
			t.Fatalf("missing %s in %s", key, archive)
		}
	}
	clear, err := DecryptPortable(archive, "pass phrase")
	if err != nil {
		t.Fatal(err)
	}
	if clear != `{"hello":"world"}` {
		t.Fatalf("plaintext = %q", clear)
	}
	if _, err := DecryptPortable(archive, "wrong"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("wrong passphrase error = %v", err)
	}
	bad := strings.Replace(archive, `"version":1`, `"version":2`, 1)
	if _, err := DecryptPortable(bad, "pass phrase"); !errors.Is(err, ErrFormat) {
		t.Fatalf("bad version error = %v", err)
	}
	if _, err := DecryptPortable("not json", "x"); !errors.Is(err, ErrFormat) {
		t.Fatalf("malformed archive error = %v", err)
	}
}

func TestVaultLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.maidkit")

	v, err := Create(ctx, path, "first-password")
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsUnlocked() {
		t.Fatal("new vault should be unlocked")
	}
	if exists, err := v.HasVault(ctx); err != nil || !exists {
		t.Fatalf("HasVault = %v, %v", exists, err)
	}
	sealed, err := v.Encrypt("s3cret", "server-credential")
	if err != nil {
		t.Fatal(err)
	}
	if phrase, err := v.SyncPassphrase(ctx); err != nil || phrase != "first-password" {
		t.Fatalf("SyncPassphrase = %q, %v", phrase, err)
	}
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopening starts locked.
	v, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if v.IsUnlocked() {
		t.Fatal("reopened vault should be locked")
	}
	if _, err := v.Decrypt(sealed, "server-credential"); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked decrypt error = %v, want ErrLocked", err)
	}
	if err := v.Unlock(ctx, "wrong-password"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("wrong password error = %v, want ErrWrongPassphrase", err)
	}
	if err := v.Unlock(ctx, "first-password"); err != nil {
		t.Fatal(err)
	}
	got, err := v.Decrypt(sealed, "server-credential")
	if err != nil || got != "s3cret" {
		t.Fatalf("decrypt = %q, %v", got, err)
	}
	// Changing the password keeps existing data readable and invalidates the
	// old password.
	if err := v.ChangePassword(ctx, "second-password"); err != nil {
		t.Fatal(err)
	}
	if phrase, err := v.SyncPassphrase(ctx); err != nil || phrase != "second-password" {
		t.Fatalf("sync passphrase after change = %q, %v", phrase, err)
	}
	v.Lock()
	if err := v.Unlock(ctx, "first-password"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("old password error = %v", err)
	}
	if err := v.Unlock(ctx, "second-password"); err != nil {
		t.Fatal(err)
	}
	got, err = v.Decrypt(sealed, "server-credential")
	if err != nil || got != "s3cret" {
		t.Fatalf("decrypt after password change = %q, %v", got, err)
	}
}

func TestCreateRefusesExistingVault(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "exists.maidkit")
	v, err := Create(ctx, path, "pw")
	if err != nil {
		t.Fatal(err)
	}
	v.Close()
	if _, err := Create(ctx, path, "pw2"); !errors.Is(err, ErrVaultExists) {
		t.Fatalf("second create error = %v, want ErrVaultExists", err)
	}
}

func TestDuplicateMetadataRowsKeepFirst(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dup.maidkit")
	v, err := Create(ctx, path, "pw")
	if err != nil {
		t.Fatal(err)
	}
	// Insert a second metadata row like an old browser build did.
	if _, err := v.DB().ExecContext(ctx, `INSERT INTO vault_metadata
		(format_version, salt, wrapped_data_key, wrapped_data_key_nonce,
		 verifier, verifier_nonce, created_at)
		SELECT format_version, salt, wrapped_data_key, wrapped_data_key_nonce,
		 verifier, verifier_nonce, created_at FROM vault_metadata`); err != nil {
		t.Fatal(err)
	}
	v.Lock()
	if err := v.Unlock(ctx, "pw"); err != nil {
		t.Fatalf("unlock with duplicate rows: %v", err)
	}
	rows, err := v.DB().QueryContext(ctx, `SELECT COUNT(*) FROM vault_metadata`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var n int
	if rows.Next() {
		rows.Scan(&n)
	}
	if n != 1 {
		t.Fatalf("metadata rows = %d, want 1", n)
	}
	v.Close()
}

func TestFileStoreManagedAndImport(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := FileStore{ManagedDir: filepath.Join(dir, "vaults")}
	store.NewID = func() (string, error) { return "fixed-id", nil }

	created, err := store.CreatePath(ctx, "My Vault", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(created, "My Vault-fixed-id.maidkit") {
		t.Fatalf("create path = %q", created)
	}
	if err := ensureDir(store.ManagedDir); err != nil {
		t.Fatal(err)
	}
	v, err := Create(ctx, created, "pw")
	if err != nil {
		t.Fatal(err)
	}
	v.Close()

	paths, err := store.ListManaged()
	if err != nil || len(paths) != 1 || paths[0] != NormalizePath(created) {
		t.Fatalf("ListManaged = %v, %v", paths, err)
	}
	if store.PersistedPath(created) != filepath.Base(created) {
		t.Fatalf("PersistedPath = %q", store.PersistedPath(created))
	}
	if resolved := store.ResolvePersistedPath(filepath.Base(created)); resolved != NormalizePath(created) {
		t.Fatalf("ResolvePersistedPath = %q, want %q", resolved, NormalizePath(created))
	}

	external := filepath.Join(dir, "picked.maidkit")
	writeTestFile(t, external, "vault bytes")
	imported, err := store.ImportFile(ctx, external)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(imported, "picked-fixed-id.maidkit") {
		t.Fatalf("imported path = %q", imported)
	}
	if got := readTestFile(t, imported); got != "vault bytes" {
		t.Fatalf("imported bytes = %q", got)
	}
}

func TestImportHistory(t *testing.T) {
	ctx := context.Background()
	v, err := Create(ctx, filepath.Join(t.TempDir(), "history.maidkit"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	id, err := v.RecordImport(ctx, ImportRecord{
		Source: "old.maidkit", Format: "vault", Summary: "Imported vault",
		ImportedServers: 3, ImportedCredential: 2,
	})
	if err != nil || id == 0 {
		t.Fatalf("RecordImport = %d, %v", id, err)
	}
	records, err := v.ImportHistory(ctx)
	if err != nil || len(records) != 1 {
		t.Fatalf("ImportHistory = %v, %v", records, err)
	}
	if records[0].Source != "old.maidkit" || records[0].ImportedServers != 3 ||
		records[0].ImportedCredential != 2 || records[0].CreatedAt.IsZero() {
		t.Fatalf("record = %+v", records[0])
	}
	if err := v.DeleteImportHistory(ctx); err != nil {
		t.Fatal(err)
	}
	records, _ = v.ImportHistory(ctx)
	if len(records) != 0 {
		t.Fatalf("history after delete = %v", records)
	}
}
