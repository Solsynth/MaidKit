package cloud

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFlywheelBlobAPI(t *testing.T) {
	var uploaded string
	var expected string
	var scheme string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/blobs"):
			_, _ = w.Write([]byte(`{"data":[{"blob_id":"blob-1","current_revision":3,"updated_at":"2026-01-01T00:00:00Z"}]}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/blobs/blob-1"):
			_, _ = w.Write([]byte(`{"current_revision":3}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/blobs/blob-1/content"):
			_, _ = w.Write([]byte("archive-bytes"))
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/blobs/blob-1"):
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("File")
			if err != nil {
				http.Error(w, "missing file", http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(f)
			uploaded = string(data)
			expected = r.FormValue("ExpectedRevision")
			scheme = r.FormValue("SchemeVersion")
			if expected != "3" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"conflict"}`))
				return
			}
			_, _ = w.Write([]byte(`{"revision":4}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/plan/status"):
			_, _ = w.Write([]byte(`{"plan":"plus"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	auth := NewAuthClient(srv.URL, &memSecrets{})
	auth.mu.Lock()
	auth.session = &Session{AccessToken: "acc", ExpiresAt: time.Now().Add(time.Hour)}
	auth.mu.Unlock()
	client := NewFlywheelClient(auth)
	blobs, err := client.ListBlobs(context.Background(), "ws")
	if err != nil || len(blobs) != 1 || blobs[0].ID != "blob-1" || blobs[0].CurrentRevision != 3 {
		t.Fatalf("blobs = %+v err=%v", blobs, err)
	}
	rev, err := client.HeadBlob(context.Background(), "ws", "blob-1")
	if err != nil || rev != 3 {
		t.Fatalf("head = %d err=%v", rev, err)
	}
	if _, err := client.HeadBlob(context.Background(), "ws", "missing"); err != ErrBlobMissing {
		t.Fatalf("missing err = %v", err)
	}
	archive, err := client.DownloadBlob(context.Background(), "ws", "blob-1")
	if err != nil || archive != "archive-bytes" {
		t.Fatalf("download = %q err=%v", archive, err)
	}
	newRev, err := client.UploadBlob(context.Background(), "ws", "blob-1", "new-archive", 3)
	if err != nil || newRev != 4 || uploaded != "new-archive" || expected != "3" || scheme != "1" {
		t.Fatalf("upload rev=%d err=%v uploaded=%q expected=%q scheme=%q", newRev, err, uploaded, expected, scheme)
	}
	if _, err := client.UploadBlob(context.Background(), "ws", "blob-1", "conflict-archive", 2); err != ErrConflict {
		t.Fatalf("conflict err = %v", err)
	}
	if plan, err := client.PlanStatus(context.Background(), "ws"); err != nil || plan["plan"] != "plus" {
		t.Fatalf("plan = %+v err=%v", plan, err)
	}
}

func TestCloudSyncConfigRoundTrip(t *testing.T) {
	secrets := &memSecrets{}
	cfg := &CloudSyncConfig{WorkspaceID: "ws", WorkspaceName: "Main", BlobID: "blob", Revision: 4, PendingDownload: true}
	if err := SaveCloudSyncConfig(secrets, "vault-a", cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCloudSyncConfig(secrets, "vault-a")
	if err != nil || loaded == nil || loaded.WorkspaceID != "ws" || loaded.Revision != 4 || !loaded.PendingDownload {
		t.Fatalf("loaded = %+v err=%v", loaded, err)
	}
	raw, _ := json.Marshal(cfg)
	if strings.Contains(string(raw), "vault-a") || !strings.HasPrefix(CloudSyncConfigKey("vault-a"), "maidkit_cloud_sync_") {
		t.Fatalf("config key/value = %q %q", CloudSyncConfigKey("vault-a"), raw)
	}
	if err := SaveCloudSyncConfig(secrets, "vault-a", nil); err != nil {
		t.Fatal(err)
	}
	loaded, _ = LoadCloudSyncConfig(secrets, "vault-a")
	if loaded != nil {
		t.Fatalf("expected cleared config, got %+v", loaded)
	}
}
