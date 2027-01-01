package vault

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"maidkit/internal/sqlutil"
)

// vaultExtension is MaidKit's vault database file suffix.
const vaultExtension = ".maidkit"

// vaultDirectoryName is the managed folder for internal vaults.
const vaultDirectoryName = "vaults"

// FileStore owns vault files on disk: managed application-support vaults and
// external files the user picked. It mirrors the Flutter VaultFileStorage so
// persisted references keep resolving after a port.
type FileStore struct {
	// ManagedDir is where internal vault files live. Empty means the caller
	// will pass explicit paths; ListManaged then returns nothing.
	ManagedDir string
	// NewID returns a unique suffix for a new vault file. Nil uses a UUID v4.
	NewID func() (string, error)
}

// ListManaged returns the internal vault files, sorted by path, including
// files whose preference entry was lost.
func (s FileStore) ListManaged() ([]string, error) {
	if s.ManagedDir == "" {
		return nil, nil
	}
	entries, err := filepath.Glob(filepath.Join(s.ManagedDir, "*"+vaultExtension))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, p := range entries {
		out = append(out, NormalizePath(p))
	}
	sort.Strings(out)
	return out, nil
}

// CreatePath returns a fresh path in dir, or in ManagedDir when dir is empty.
// The returned path does not exist yet.
func (s FileStore) CreatePath(ctx context.Context, name, dir string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if dir == "" {
		dir = s.ManagedDir
	}
	if dir == "" {
		return "", errors.New("vault: no vault directory")
	}
	stem := safeStem(name)
	id := ""
	if s.NewID != nil {
		var err error
		id, err = s.NewID()
		if err != nil {
			return "", err
		}
	} else {
		id = newUUID()
	}
	path := filepath.Join(dir, stem+"-"+id+vaultExtension)
	return NormalizePath(path), nil
}

// ImportFile copies an external vault file into ManagedDir and returns its
// managed path. A file already inside ManagedDir is returned unchanged. WAL
// and SHM sidecars travel with the copy so an unlocked database stays
// consistent.
func (s FileStore) ImportFile(ctx context.Context, source string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	source = NormalizePath(source)
	if s.ManagedDir == "" {
		return "", errors.New("vault: no managed vault directory")
	}
	if err := ensureDir(s.ManagedDir); err != nil {
		return "", err
	}
	if isInDir(source, s.ManagedDir) {
		return source, nil
	}
	target, err := s.CreatePath(ctx, filepath.Base(source), "")
	if err != nil {
		return "", err
	}
	if err := copyFile(source, target); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := copyFile(source+suffix, target+suffix); err != nil && !errors.Is(err, errNotFound) {
			return "", err
		}
	}
	return target, nil
}

// NormalizePath returns the absolute, platform-canonical form of path.
func NormalizePath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	abs = strings.ReplaceAll(abs, "\\", "/")
	if runtime.GOOS == "windows" {
		abs = strings.ReplaceAll(abs, "/", "\\")
	}
	return abs
}

// SamePath reports whether two paths denote the same vault file. Windows
// paths compare case-insensitively.
func SamePath(a, b string) bool {
	na, nb := NormalizePath(a), NormalizePath(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(na, nb)
	}
	return na == nb
}

// VaultID returns the stable identity used for preferences and sync entries:
// the filename for managed vaults, the full path for external ones.
func (s FileStore) VaultID(path string) string {
	normalized := NormalizePath(path)
	if s.ManagedDir != "" && isInDir(normalized, s.ManagedDir) {
		return filepath.Base(normalized)
	}
	return normalized
}

// PersistedPath converts a runtime path into the value safe to persist:
// managed vaults persist by filename so container paths can move; external
// vaults persist their full path.
func (s FileStore) PersistedPath(path string) string {
	normalized := NormalizePath(path)
	if s.ManagedDir != "" && isInDir(normalized, s.ManagedDir) {
		return filepath.Base(normalized)
	}
	return normalized
}

// ResolvePersistedPath resolves a saved reference against the current
// container. A bare filename resolves in ManagedDir; an old absolute path
// still resolves by its filename when the container moved (iOS updates).
func (s FileStore) ResolvePersistedPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if !strings.ContainsAny(value, `/\`) && strings.HasSuffix(value, vaultExtension) {
		if s.ManagedDir != "" {
			candidate := filepath.Join(s.ManagedDir, value)
			if exists(candidate) {
				return NormalizePath(candidate)
			}
		}
	}
	if exists(value) {
		return NormalizePath(value)
	}
	if strings.HasSuffix(value, vaultExtension) && s.ManagedDir != "" {
		candidate := filepath.Join(s.ManagedDir, filepath.Base(value))
		if exists(candidate) {
			return NormalizePath(candidate)
		}
	}
	return ""
}

// ImportRecord is one row of the vault import history: which file or archive
// was imported, when, and what it brought in.
type ImportRecord struct {
	ID                 int64     `json:"id"`
	Source             string    `json:"source"`
	Format             string    `json:"format"`
	Summary            string    `json:"summary"`
	ImportedServers    int       `json:"importedServers"`
	ImportedCredential int       `json:"importedCredentials"`
	CreatedAt          time.Time `json:"createdAt"`
}

// RecordImport appends an entry to the vault import history.
func (v *Vault) RecordImport(ctx context.Context, rec ImportRecord) (int64, error) {
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	}
	res, err := v.db.ExecContext(ctx, `INSERT INTO vault_imports
		(source, format, summary, imported_servers, imported_credentials, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		rec.Source, rec.Format, rec.Summary, rec.ImportedServers, rec.ImportedCredential,
		rec.CreatedAt.UTC().Unix())
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, nil
}

// ImportHistory lists vault imports, newest first.
func (v *Vault) ImportHistory(ctx context.Context) ([]ImportRecord, error) {
	rows, err := sqlutil.Query(ctx, v.db, `SELECT id, source, format, summary,
		imported_servers, imported_credentials, created_at
		FROM vault_imports ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	out := make([]ImportRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, ImportRecord{
			ID:                 row.Int("id"),
			Source:             row.String("source"),
			Format:             row.String("format"),
			Summary:            row.String("summary"),
			ImportedServers:    int(row.Int("imported_servers")),
			ImportedCredential: int(row.Int("imported_credentials")),
			CreatedAt:          row.Time("created_at"),
		})
	}
	return out, nil
}

// DeleteImportHistory removes every vault import record.
func (v *Vault) DeleteImportHistory(ctx context.Context) error {
	_, err := v.db.ExecContext(ctx, `DELETE FROM vault_imports`)
	return err
}

func safeStem(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	ext := filepath.Ext(base)
	if strings.EqualFold(ext, vaultExtension) {
		base = strings.TrimSuffix(base, ext)
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == ' ', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.TrimSpace(b.String())
	out = strings.TrimRight(out, "-.")
	if out == "" {
		return "MaidKit vault"
	}
	return out
}
