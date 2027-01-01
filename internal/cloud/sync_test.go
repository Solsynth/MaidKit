package cloud

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"maidkit/internal/importx"
)

type fakeSyncBackend struct {
	mu       sync.Mutex
	archive  string
	imported []string
	merge    importx.MergeResult
}

func (f *fakeSyncBackend) ExportArchive(context.Context, string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.archive, nil
}
func (f *fakeSyncBackend) ImportArchive(_ context.Context, archive, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.imported = append(f.imported, archive)
	f.archive = archive
	return nil
}
func (f *fakeSyncBackend) ContentFingerprint(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return "fp:" + f.archive, nil
}
func (f *fakeSyncBackend) CompareAndMergeArchives(context.Context, string, string, string) (importx.MergeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.merge, nil
}

func TestSyncServiceUploadAdoptConflict(t *testing.T) {
	var mu sync.Mutex
	revision := 0
	content := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		rev := revision
		body := content
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/blobs/blob-1"):
			if rev == 0 {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"current_revision":` + strconv.Itoa(rev) + `}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/blobs/blob-1/content"):
			if rev == 0 {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(body))
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/blobs/blob-1"):
			_ = r.ParseMultipartForm(1 << 20)
			f, _, _ := r.FormFile("File")
			data, _ := io.ReadAll(f)
			expected, _ := strconv.Atoi(r.FormValue("ExpectedRevision"))
			if expected != rev {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"conflict"}`))
				return
			}
			revision++
			content = string(data)
			_, _ = w.Write([]byte(`{"revision":` + strconv.Itoa(revision) + `}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	auth := NewAuthClient(srv.URL, &memSecrets{})
	auth.mu.Lock()
	auth.session = &Session{AccessToken: "acc", ExpiresAt: time.Now().Add(time.Hour)}
	auth.mu.Unlock()
	secrets := &memSecrets{}
	service := &SyncService{Auth: auth, Flywheel: NewFlywheelClient(auth), Secrets: secrets}
	if err := SaveCloudSyncConfig(secrets, "vault", &CloudSyncConfig{WorkspaceID: "ws", BlobID: "blob-1"}); err != nil {
		t.Fatal(err)
	}
	backend := &fakeSyncBackend{archive: "local-v1"}
	ctx := context.Background()

	// No remote blob: uploads local as revision 1.
	res, err := service.Sync(ctx, backend, SyncOptions{VaultKey: "vault", Password: "pw"})
	if err != nil || res.Action != "uploaded" || res.Revision != 1 {
		t.Fatalf("initial sync = %+v err=%v", res, err)
	}
	// Unchanged local + unchanged remote: identical without upload.
	res, err = service.Sync(ctx, backend, SyncOptions{VaultKey: "vault", Password: "pw"})
	if err != nil || res.Action != "identical" || res.Revision != 1 {
		t.Fatalf("identical sync = %+v err=%v", res, err)
	}
	// Simulate another device uploading revision 2.
	mu.Lock()
	revision = 2
	content = "remote-v2"
	mu.Unlock()

	// divergent local, merge reports conflict -> asks the caller.
	backend.archive = "local-v2"
	backend.merge = importx.MergeResult{Status: importx.MergeConflict}
	res, err = service.Sync(ctx, backend, SyncOptions{VaultKey: "vault", Password: "pw"})
	if err != nil || res.Action != "conflict" || !res.RequiresConflictChoice {
		t.Fatalf("conflict sync = %+v err=%v", res, err)
	}
	// Resolve by downloading remote.
	res, err = service.Sync(ctx, backend, SyncOptions{VaultKey: "vault", Password: "pw", ConflictResolution: ConflictDownloadRemote})
	if err != nil || res.Action != "downloaded" || res.Revision != 2 || len(backend.imported) != 1 || backend.imported[0] != "remote-v2" {
		t.Fatalf("download resolution = %+v imported=%v err=%v", res, backend.imported, err)
	}

	// Push revision 3 remotely and resolve with overwrite local.
	mu.Lock()
	revision = 3
	content = "remote-v3"
	mu.Unlock()
	backend.archive = "local-v3"
	backend.merge = importx.MergeResult{Status: importx.MergeConflict}
	res, err = service.Sync(ctx, backend, SyncOptions{VaultKey: "vault", Password: "pw", ConflictResolution: ConflictOverwriteRemote})
	if err != nil || res.Action != "uploaded" || res.Revision != 4 {
		t.Fatalf("overwrite resolution = %+v err=%v", res, err)
	}
	cfg, _ := LoadCloudSyncConfig(secrets, "vault")
	if cfg == nil || cfg.Revision != 4 || cfg.LastContentFingerprint != "fp:local-v3" {
		t.Fatalf("config = %+v", cfg)
	}
}

func TestSyncServiceMergedAndIdenticalRemote(t *testing.T) {
	var mu sync.Mutex
	revision := 2
	content := "remote-v2"
	uploads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/blobs/blob"):
			_, _ = w.Write([]byte(`{"current_revision":` + strconv.Itoa(revision) + `}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/blobs/blob/content"):
			_, _ = w.Write([]byte(content))
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/blobs/blob"):
			_ = r.ParseMultipartForm(1 << 20)
			f, _, _ := r.FormFile("File")
			data, _ := io.ReadAll(f)
			expected, _ := strconv.Atoi(r.FormValue("ExpectedRevision"))
			if expected != revision {
				w.WriteHeader(http.StatusConflict)
				return
			}
			revision++
			content = string(data)
			uploads++
			_, _ = w.Write([]byte(`{"revision":` + strconv.Itoa(revision) + `}`))
		}
	}))
	defer srv.Close()
	auth := NewAuthClient(srv.URL, &memSecrets{})
	auth.mu.Lock()
	auth.session = &Session{AccessToken: "acc", ExpiresAt: time.Now().Add(time.Hour)}
	auth.mu.Unlock()
	secrets := &memSecrets{}
	_ = SaveCloudSyncConfig(secrets, "vault", &CloudSyncConfig{WorkspaceID: "ws", BlobID: "blob", Revision: 1, LastContentFingerprint: "fp:local"})
	service := &SyncService{Auth: auth, Flywheel: NewFlywheelClient(auth), Secrets: secrets}
	backend := &fakeSyncBackend{archive: "local", merge: importx.MergeResult{Status: importx.MergeIdentical}}
	res, err := service.Sync(context.Background(), backend, SyncOptions{VaultKey: "vault", Password: "pw"})
	if err != nil || res.Action != "identical" || res.Revision != 2 || uploads != 0 || len(backend.imported) != 0 {
		t.Fatalf("identical = %+v uploads=%d imported=%v err=%v", res, uploads, backend.imported, err)
	}

	// Merged: imports merged archive and uploads it with expected remote revision.
	revision = 3
	content = "remote-v3"
	backend.archive = "local-v3"
	backend.merge = importx.MergeResult{Status: importx.MergeMerged, Archive: "merged-v3"}
	res, err = service.Sync(context.Background(), backend, SyncOptions{VaultKey: "vault", Password: "pw"})
	if err != nil || res.Action != "merged" || res.Revision != 4 || uploads != 1 {
		t.Fatalf("merged = %+v uploads=%d err=%v", res, uploads, err)
	}
	if len(backend.imported) != 1 || backend.imported[0] != "merged-v3" {
		t.Fatalf("imported = %v", backend.imported)
	}
}
