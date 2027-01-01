package cloud

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"maidkit/internal/importx"
)

const FlywheelAppID = "dev.solsynth.maidkit"

var (
	// ErrBlobMissing means the remote blob does not exist (404).
	ErrBlobMissing = errors.New("flywheel: blob does not exist")
	// ErrConflict means the expected revision did not match (409).
	ErrConflict = errors.New("flywheel: revision conflict")
)

// Blob is one cloud vault archive binding.
type Blob struct {
	ID              string
	CurrentRevision int
	UpdatedAt       *time.Time
}

// FlywheelClient calls the Flywheel blob API with Solarpass auth.
type FlywheelClient struct {
	Auth    *AuthClient
	BaseURL string
}

// NewFlywheelClient builds a Flywheel client; BaseURL empty uses Auth's API.
func NewFlywheelClient(auth *AuthClient) *FlywheelClient {
	base := ""
	if auth != nil {
		base = strings.TrimRight(auth.APIBase, "/")
	}
	return &FlywheelClient{Auth: auth, BaseURL: base}
}

func (f *FlywheelClient) base() string {
	if f.BaseURL != "" {
		return strings.TrimRight(f.BaseURL, "/")
	}
	if f.Auth != nil {
		return strings.TrimRight(f.Auth.APIBase, "/")
	}
	return DefaultSolarpassAPI
}

func (f *FlywheelClient) blobBase(workspaceID string) string {
	return f.base() + "/flywheel/workspaces/" + url.PathEscape(workspaceID) + "/apps/" + FlywheelAppID + "/blobs"
}

// ListBlobs returns the app's blobs in a workspace.
func (f *FlywheelClient) ListBlobs(ctx context.Context, workspaceID string) ([]Blob, error) {
	data, _, err := f.Auth.DoAuthorized(ctx, http.MethodGet, f.blobBase(workspaceID), nil, "")
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	list, _ := raw["data"].([]any)
	if list == nil {
		list, _ = raw["blobs"].([]any)
	}
	out := make([]Blob, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := firstString(obj, "blob_id", "blobId", "id")
		rev := firstInt(obj, "current_revision", "currentRevision", "revision")
		if id == "" || rev <= 0 {
			continue
		}
		out = append(out, Blob{ID: id, CurrentRevision: rev, UpdatedAt: timePointer(obj, "updated_at")})
	}
	return out, nil
}

// HeadBlob reads the blob's current revision.
func (f *FlywheelClient) HeadBlob(ctx context.Context, workspaceID, blobID string) (int, error) {
	data, status, err := f.Auth.DoAuthorized(ctx, http.MethodGet,
		f.blobBase(workspaceID)+"/"+url.PathEscape(blobID), nil, "")
	if err != nil {
		if status == http.StatusNotFound {
			return 0, ErrBlobMissing
		}
		return 0, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return 0, err
	}
	rev := firstInt(raw, "current_revision", "currentRevision", "revision")
	if rev <= 0 {
		return 0, ErrBlobMissing
	}
	return rev, nil
}

// DownloadBlob fetches the raw archive bytes. It returns ErrBlobMissing on 404.
func (f *FlywheelClient) DownloadBlob(ctx context.Context, workspaceID, blobID string) (string, error) {
	data, status, err := f.Auth.DoAuthorized(ctx, http.MethodGet,
		f.blobBase(workspaceID)+"/"+url.PathEscape(blobID)+"/content", nil, "")
	if err != nil {
		if status == http.StatusNotFound {
			return "", ErrBlobMissing
		}
		return "", err
	}
	return string(data), nil
}

// UploadBlob uploads an archive with If-Match-style expected revision. A 409
// returns ErrConflict.
func (f *FlywheelClient) UploadBlob(ctx context.Context, workspaceID, blobID, archive string, expectedRevision int) (int, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("File", "vault.mkb")
	if err != nil {
		return 0, err
	}
	if _, err := part.Write([]byte(archive)); err != nil {
		return 0, err
	}
	_ = writer.WriteField("SchemeVersion", "1")
	_ = writer.WriteField("ExpectedRevision", strconv.Itoa(expectedRevision))
	if err := writer.Close(); err != nil {
		return 0, err
	}
	url := f.blobBase(workspaceID) + "/" + url.PathEscape(blobID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, &body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	data, status, err := f.Auth.DoAuthorizedRequest(req)
	if err != nil {
		if status == http.StatusConflict {
			return 0, ErrConflict
		}
		return 0, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return 0, err
	}
	rev := firstInt(raw, "revision", "current_revision")
	if rev <= 0 {
		// The server may answer the new head separately; re-read it.
		if head, herr := f.HeadBlob(ctx, workspaceID, blobID); herr == nil {
			rev = head
		}
	}
	return rev, nil
}

// DoAuthorizedRequest sends a prepared request with auth and 401 refresh.
func (a *AuthClient) DoAuthorizedRequest(req *http.Request) ([]byte, int, error) {
	token, err := a.AccessToken(req.Context())
	if err != nil {
		return nil, 0, err
	}
	send := func(tok string) ([]byte, int, error) {
		clone := req.Clone(req.Context())
		clone.Header.Set("Authorization", "Bearer "+tok)
		if clone.GetBody != nil {
			body, err := clone.GetBody()
			if err != nil {
				return nil, 0, err
			}
			clone.Body = body
		}
		resp, err := a.httpClient().Do(clone)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return data, resp.StatusCode, fmt.Errorf("solarpass: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
		}
		return data, resp.StatusCode, nil
	}
	data, status, err := send(token)
	if err == nil || status != http.StatusUnauthorized {
		return data, status, err
	}
	refreshed, err := a.Refresh(req.Context())
	if err != nil {
		return nil, status, err
	}
	return send(refreshed.AccessToken)
}

// PlanStatus validates a workspace binding and returns the raw plan status.
func (f *FlywheelClient) PlanStatus(ctx context.Context, workspaceID string) (map[string]any, error) {
	data, _, err := f.Auth.DoAuthorized(ctx, http.MethodGet,
		f.base()+"/valve/workspaces/"+url.PathEscape(workspaceID)+"/plan/status", nil, "")
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// CloudSyncConfig is one vault's cloud sync binding.
type CloudSyncConfig struct {
	WorkspaceID            string     `json:"workspaceId"`
	WorkspaceName          string     `json:"workspaceName,omitempty"`
	WorkspaceSlug          string     `json:"workspaceSlug,omitempty"`
	BlobID                 string     `json:"blobId"`
	Revision               int        `json:"revision"`
	PendingDownload        bool       `json:"pendingDownload,omitempty"`
	LastSyncedAt           *time.Time `json:"lastSyncedAt,omitempty"`
	LastContentFingerprint string     `json:"lastContentFingerprint,omitempty"`
}

// CloudSyncConfigKey is the credential-store key for a vault's binding.
func CloudSyncConfigKey(vaultKey string) string {
	sum := sha256.Sum256([]byte(vaultKey))
	return "maidkit_cloud_sync_" + base64.RawURLEncoding.EncodeToString(sum[:16])
}

// LoadCloudSyncConfig reads a vault's binding from secrets.
func LoadCloudSyncConfig(secrets SecretStore, vaultKey string) (*CloudSyncConfig, error) {
	if secrets == nil {
		return nil, nil
	}
	data, err := secrets.Get(CloudSyncConfigKey(vaultKey))
	if err != nil || len(data) == 0 {
		return nil, nil
	}
	var cfg CloudSyncConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// SaveCloudSyncConfig stores a vault's binding.
func SaveCloudSyncConfig(secrets SecretStore, vaultKey string, cfg *CloudSyncConfig) error {
	if secrets == nil {
		return nil
	}
	if cfg == nil {
		return secrets.Delete(CloudSyncConfigKey(vaultKey))
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return secrets.Set(CloudSyncConfigKey(vaultKey), data)
}

// SyncBackend is the local archive half of cloud sync (BackupService).
type SyncBackend interface {
	ExportArchive(ctx context.Context, password string) (string, error)
	ImportArchive(ctx context.Context, archive, password string) error
	ContentFingerprint(ctx context.Context) (string, error)
	CompareAndMergeArchives(ctx context.Context, localArchive, remoteArchive, password string) (importx.MergeResult, error)
}

// ConflictResolution is what a sync does when local and remote both changed.
type ConflictResolution string

const (
	ConflictNone            ConflictResolution = ""
	ConflictDownloadRemote  ConflictResolution = "downloadRemote"
	ConflictOverwriteRemote ConflictResolution = "overwriteRemote"
)

// SyncOptions configure one sync run.
type SyncOptions struct {
	VaultKey           string
	Password           string
	ConflictResolution ConflictResolution
}

// SyncResult describes what a sync did.
type SyncResult struct {
	Action                 string // uploaded | downloaded | merged | identical | conflict
	Revision               int
	Fingerprint            string
	RequiresConflictChoice bool
}

// SyncService serializes cloud sync runs for one vault and secret store.
type SyncService struct {
	Auth     *AuthClient
	Flywheel *FlywheelClient
	Secrets  SecretStore
	Now      func() time.Time
	mu       sync.Mutex
}

func (s *SyncService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Sync runs one sync cycle using backend for local archive operations.
func (s *SyncService) Sync(ctx context.Context, backend SyncBackend, opts SyncOptions) (SyncResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := LoadCloudSyncConfig(s.Secrets, opts.VaultKey)
	if err != nil {
		return SyncResult{}, err
	}
	if cfg == nil || cfg.WorkspaceID == "" || cfg.BlobID == "" {
		return SyncResult{}, errors.New("cloud sync is not enabled for this vault")
	}
	if s.Flywheel == nil {
		s.Flywheel = NewFlywheelClient(s.Auth)
	}
	localArchive, err := backend.ExportArchive(ctx, opts.Password)
	if err != nil {
		return SyncResult{}, err
	}
	fingerprint, err := backend.ContentFingerprint(ctx)
	if err != nil {
		return SyncResult{}, err
	}

	remoteRevision, err := s.Flywheel.HeadBlob(ctx, cfg.WorkspaceID, cfg.BlobID)
	if err != nil && !errors.Is(err, ErrBlobMissing) {
		return SyncResult{}, err
	}
	blobMissing := errors.Is(err, ErrBlobMissing)

	if cfg.PendingDownload {
		if blobMissing {
			return SyncResult{}, ErrBlobMissing
		}
		remoteArchive, err := s.Flywheel.DownloadBlob(ctx, cfg.WorkspaceID, cfg.BlobID)
		if err != nil {
			return SyncResult{}, err
		}
		if opts.ConflictResolution == ConflictOverwriteRemote {
			if err := backend.ImportArchive(ctx, localArchive, opts.Password); err != nil {
				return SyncResult{}, err
			}
			rev, err := s.uploadWithRetry(ctx, cfg, localArchive, remoteRevision)
			if err != nil {
				return SyncResult{}, err
			}
			return s.finish(ctx, cfg, opts.VaultKey, "uploaded", rev, fingerprint)
		}
		if err := backend.ImportArchive(ctx, remoteArchive, opts.Password); err != nil {
			return SyncResult{}, err
		}
		cfg.PendingDownload = false
		fp, _ := backend.ContentFingerprint(ctx)
		return s.finish(ctx, cfg, opts.VaultKey, "downloaded", remoteRevision, fp)
	}

	if blobMissing {
		rev, err := s.Flywheel.UploadBlob(ctx, cfg.WorkspaceID, cfg.BlobID, localArchive, 0)
		if err != nil {
			if errors.Is(err, ErrConflict) {
				rev, err = s.Flywheel.UploadBlob(ctx, cfg.WorkspaceID, cfg.BlobID, localArchive, cfg.Revision)
			}
			if err != nil {
				return SyncResult{}, err
			}
		}
		return s.finish(ctx, cfg, opts.VaultKey, "uploaded", rev, fingerprint)
	}

	if remoteRevision <= cfg.Revision {
		// Local may still be ahead if a previous upload failed.
		if fingerprint == cfg.LastContentFingerprint && cfg.Revision > 0 {
			cfg.Revision = remoteRevision
			return s.finish(ctx, cfg, opts.VaultKey, "identical", remoteRevision, fingerprint)
		}
		// If remote is unchanged, upload local (if the remote revision matches
		// our last synced revision).
		if remoteRevision == cfg.Revision {
			if fingerprint == cfg.LastContentFingerprint {
				return s.finish(ctx, cfg, opts.VaultKey, "identical", remoteRevision, fingerprint)
			}
			rev, err := s.uploadWithRetry(ctx, cfg, localArchive, remoteRevision)
			if err != nil {
				return SyncResult{}, err
			}
			return s.finish(ctx, cfg, opts.VaultKey, "uploaded", rev, fingerprint)
		}
		return SyncResult{}, errors.New("cloud sync revision moved backwards; refusing to overwrite")
	}

	remoteArchive, err := s.Flywheel.DownloadBlob(ctx, cfg.WorkspaceID, cfg.BlobID)
	if err != nil {
		return SyncResult{}, err
	}
	merge, err := backend.CompareAndMergeArchives(ctx, localArchive, remoteArchive, opts.Password)
	if err != nil {
		return SyncResult{}, err
	}
	switch merge.Status {
	case importx.MergeIdentical:
		return s.finish(ctx, cfg, opts.VaultKey, "identical", remoteRevision, fingerprint)
	case importx.MergeMerged:
		if err := backend.ImportArchive(ctx, merge.Archive, opts.Password); err != nil {
			return SyncResult{}, err
		}
		mergedFP, err := backend.ContentFingerprint(ctx)
		if err != nil {
			return SyncResult{}, err
		}
		rev, err := s.uploadWithRetry(ctx, cfg, merge.Archive, remoteRevision)
		if err != nil {
			return SyncResult{}, err
		}
		return s.finish(ctx, cfg, opts.VaultKey, "merged", rev, mergedFP)
	default:
		switch opts.ConflictResolution {
		case ConflictDownloadRemote:
			if err := backend.ImportArchive(ctx, remoteArchive, opts.Password); err != nil {
				return SyncResult{}, err
			}
			fp, _ := backend.ContentFingerprint(ctx)
			return s.finish(ctx, cfg, opts.VaultKey, "downloaded", remoteRevision, fp)
		case ConflictOverwriteRemote:
			rev, err := s.uploadWithRetry(ctx, cfg, localArchive, remoteRevision)
			if err != nil {
				return SyncResult{}, err
			}
			return s.finish(ctx, cfg, opts.VaultKey, "uploaded", rev, fingerprint)
		default:
			return SyncResult{Action: "conflict", RequiresConflictChoice: true, Revision: remoteRevision}, nil
		}
	}
}

func (s *SyncService) uploadWithRetry(ctx context.Context, cfg *CloudSyncConfig, archive string, expected int) (int, error) {
	rev, err := s.Flywheel.UploadBlob(ctx, cfg.WorkspaceID, cfg.BlobID, archive, expected)
	if err == nil {
		return rev, nil
	}
	if !errors.Is(err, ErrConflict) {
		return 0, err
	}
	// Retry once against the new head.
	head, herr := s.Flywheel.HeadBlob(ctx, cfg.WorkspaceID, cfg.BlobID)
	if herr != nil && !errors.Is(herr, ErrBlobMissing) {
		return 0, herr
	}
	if errors.Is(herr, ErrBlobMissing) {
		head = 0
	}
	return s.Flywheel.UploadBlob(ctx, cfg.WorkspaceID, cfg.BlobID, archive, head)
}

func (s *SyncService) finish(_ context.Context, cfg *CloudSyncConfig, vaultKey, action string, revision int, fingerprint string) (SyncResult, error) {
	now := s.now().UTC()
	cfg.Revision = revision
	cfg.LastContentFingerprint = fingerprint
	cfg.LastSyncedAt = &now
	if err := SaveCloudSyncConfig(s.Secrets, vaultKey, cfg); err != nil {
		return SyncResult{}, err
	}
	return SyncResult{Action: action, Revision: revision, Fingerprint: fingerprint}, nil
}

func firstString(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := obj[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstInt(obj map[string]any, keys ...string) int {
	for _, key := range keys {
		switch v := obj[key].(type) {
		case float64:
			return int(v)
		case int:
			return v
		case int64:
			return int(v)
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return n
			}
		}
	}
	return 0
}
