package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReleaseParsingAndArtifactSelection(t *testing.T) {
	payload := map[string]any{
		"data": []any{map[string]any{
			"version":       "1.1.0",
			"title":         "MaidKit 1.1.0",
			"release_notes": "## Changelog\n- Fixed things",
			"created_at":    "2026-08-01T12:00:00Z",
			"artifacts": []any{
				map[string]any{"platform": "linux", "architecture": "amd64", "file_name": "maidkit-linux.zip", "download_url": "https://cdn.example/linux.zip"},
				map[string]any{"platform": "macos", "architecture": "arm64", "file_name": "maidkit-macos.zip", "download_url": "https://cdn.example/macos.zip"},
			},
		}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()
	svc := NewService(srv.URL, "product-id", "stable")
	rel, err := svc.FetchLatestRelease(context.Background(), "macos", "arm64")
	if err != nil || rel == nil {
		t.Fatalf("release = %+v err=%v", rel, err)
	}
	if rel.TagName != "1.1.0" || rel.Name != "MaidKit 1.1.0" || rel.Body != "## Changelog\n- Fixed things" {
		t.Fatalf("parsed = %+v", rel)
	}
	if !rel.CreatedAt.Equal(time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("created = %v", rel.CreatedAt)
	}
	if art := rel.ArtifactFor("macos", "arm64"); art == nil || art.DownloadURL != "https://cdn.example/macos.zip" {
		t.Fatalf("artifact = %+v", art)
	}
	if rel.ArtifactFor("windows", "amd64") != nil {
		t.Fatal("unexpected windows artifact")
	}
}

func TestReleaseNoUsableRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"artifacts":[{"platform":"macos","architecture":"arm64","download_url":"x"}]}]}`))
	}))
	defer srv.Close()
	rel, err := NewService(srv.URL, "product-id", "stable").FetchLatestRelease(context.Background(), "macos", "arm64")
	if err != nil || rel != nil {
		t.Fatalf("release = %+v err=%v", rel, err)
	}
}

func TestChannelsParseLatestOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{
			"id": "channel-1", "name": "rolling", "display_name": "Rolling",
			"latest": map[string]any{
				"version": "v2.0.0", "tag_name": "v2.0.0",
				"artifacts": []any{
					map[string]any{"platform": "linux", "architecture": "amd64", "download_url": "https://dist.example/daemon.tar"},
				},
			},
		}}})
	}))
	defer srv.Close()
	channels, err := NewService(srv.URL, "product-id", "").FetchChannels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) != 1 {
		t.Fatalf("channels = %+v", channels)
	}
	ch := channels[0]
	if ch.ID != "channel-1" || ch.Name != "rolling" || ch.Label != "Rolling" {
		t.Fatalf("channel = %+v", ch)
	}
	if ch.Latest == nil {
		t.Fatal("channel latest missing")
	}
	if art := ch.Latest.ArtifactFor("linux", "amd64"); art == nil || art.DownloadURL != "https://dist.example/daemon.tar" {
		t.Fatalf("latest artifact = %+v", art)
	}
}

func TestReleaseListingURL(t *testing.T) {
	svc := NewService("https://distribution.example/api/", "product-id", "stable")
	got := svc.ReleaseListURL("macos", "arm64")
	want := "https://distribution.example/api/products/product-id/releases?channel=stable&platform=macos&architecture=arm64&limit=1&offset=0"
	if got != want {
		t.Fatalf("url = %q, want %q", got, want)
	}
}

func TestVersionComparison(t *testing.T) {
	if !IsNewer("5.0.0", "5.0.1") || !IsNewer("5.0.9", "5.0.10") || IsNewer("5.1.0", "5.0.9") || IsNewer("5.0.0", "5.0.0") {
		t.Fatal("version comparison mismatch")
	}
}
