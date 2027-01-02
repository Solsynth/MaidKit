package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"maidkit/internal/settings"
	"maidkit/internal/update"

	"src.solsynth.dev/islandui/iuf/ui"
)

func withUpdateService(t *testing.T, srv *httptest.Server) {
	t.Helper()
	old := newUpdateService
	newUpdateService = func(channel string) *update.Service {
		return update.NewService(srv.URL, "product-id", channel)
	}
	t.Cleanup(func() { newUpdateService = old })
}

func withUpdateTarget(t *testing.T, platform, arch string) {
	t.Helper()
	old := updateTarget
	updateTarget = func() (string, string) { return platform, arch }
	t.Cleanup(func() { updateTarget = old })
}

func updateReleasePayload(version, body string, artifacts []map[string]any, htmlURL string) map[string]any {
	return map[string]any{
		"version":       version,
		"tag_name":      "v" + version,
		"title":         "MaidKit " + version,
		"release_notes": body,
		"html_url":      htmlURL,
		"created_at":    "2027-01-01T10:00:00Z",
		"artifacts":     artifacts,
	}
}

var lastUpdateChannelQuery atomic.Value

func startUpdateFeed(t *testing.T, release map[string]any) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	lastUpdateChannelQuery.Store("")
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/channels") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{
					"id": "chan-beta", "name": "beta", "display_name": "Beta Channel",
					"latest": release,
				}},
			})
			return
		}
		lastUpdateChannelQuery.Store(r.URL.Query().Get("channel"))
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{release}})
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

func TestUpdateSettingsShowsLatestReleaseAndDialog(t *testing.T) {
	platform, arch := update.CurrentPlatform(), update.CurrentArchitecture()
	release := updateReleasePayload("5.1.0", "## What's new\n- Faster terminal rendering\n- Bug fixes", []map[string]any{
		{
			"platform": platform, "architecture": arch,
			"file_name":    "MaidKit-" + platform + ".zip",
			"download_url": "https://dist.example/MaidKit.zip", "size": 2048,
		},
	}, "https://dist.example/releases/5.1.0")
	srv, requests := startUpdateFeed(t, release)
	withUpdateService(t, srv)

	// Keep the startup hook out of the vault-gate flow, then enable checks
	// once unlocked so this test covers the About tab and manual dialog.
	store := newMemSettings()
	store.values[settings.KeyUpdateChecksEnabled] = false
	app, tt := unlockedAppWithStore(t, store)
	app.setUpdateEnabled(true)
	app.openAuxPage("settings")
	app.settingsTab.Set("about")
	tt.Frame()
	waitFor(t, tt, func() bool {
		return app.settingsExtras().update.release.Peek() != nil
	}, "latest release")
	waitFor(t, tt, func() bool {
		return len(app.settingsExtras().update.channels.Peek()) == 1
	}, "release channels")
	tt.Frame()
	if !tt.HasText("MaidKit 5.1.0") {
		t.Fatalf("latest release not shown: %q", tt.Texts())
	}
	if got := app.updateChannelLabel("beta"); got != "Beta Channel" {
		t.Fatalf("remote channel label = %q", got)
	}

	if err := tt.Click("Release notes"); err != nil {
		t.Fatalf("open release notes: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"Software update", "MaidKit 5.1.0", "Installed version", CurrentVersion,
		"Latest version", "5.1.0", "Release notes", "What's new",
		"Open release page", "Close",
	} {
		if !tt.HasText(want) {
			t.Fatalf("update dialog missing %q: %q", want, tt.Texts())
		}
	}
	if platform == "darwin" {
		if tt.HasText("Download & install") {
			t.Fatal("automatic install offered on macOS")
		}
	} else if supportsAutoInstall(platform) && !tt.HasText("Download & install") {
		t.Fatalf("install action missing on %s: %q", platform, tt.Texts())
	}

	if err := tt.Click("Close"); err != nil {
		t.Fatalf("close dialog: %v", err)
	}
	tt.Frame()

	// The manual check queries the feed again.
	before := requests.Load()
	if err := tt.Click("Check now"); err != nil {
		t.Fatalf("check for updates: %v", err)
	}
	waitFor(t, tt, func() bool { return requests.Load() > before }, "manual update check")
	waitFor(t, tt, func() bool { return app.settingsExtras().update.open.Peek() }, "update dialog after manual check")
	tt.Frame()
	if !tt.HasText("Software update") {
		t.Fatal("update dialog did not open after manual check")
	}
}

func TestUpdateChecksDisabledAndUpToDate(t *testing.T) {
	platform, arch := update.CurrentPlatform(), update.CurrentArchitecture()
	release := updateReleasePayload(CurrentVersion, "", []map[string]any{
		{"platform": platform, "architecture": arch, "download_url": "https://dist.example/MaidKit.zip"},
	}, "")
	srv, requests := startUpdateFeed(t, release)
	withUpdateService(t, srv)

	store := newMemSettings()
	store.values["maidkit_update_checks_enabled"] = false
	app, tt := unlockedAppWithStore(t, store)
	app.openAuxPage("settings")
	app.settingsTab.Set("about")
	tt.Frame()
	if !tt.HasText("Update checks are disabled") {
		t.Fatalf("disabled hint missing: %q", tt.Texts())
	}
	if requests.Load() != 0 {
		t.Fatalf("disabled update checks still queried the feed: %d", requests.Load())
	}
	app.CheckForUpdatesOnStartup()
	time.Sleep(30 * time.Millisecond)
	if requests.Load() != 0 {
		t.Fatalf("startup check ignored disabled setting: %d", requests.Load())
	}

	// Enabling checks loads the current version and reports it as up to date.
	app.setUpdateEnabled(true)
	waitFor(t, tt, func() bool {
		return app.settingsExtras().update.status.Peek() == "latest"
	}, "up to date status")
	tt.Frame()
	if !tt.HasText("is up to date") {
		t.Fatalf("up to date hint missing: %q", tt.Texts())
	}
	if app.settingsExtras().update.open.Peek() {
		t.Fatal("dialog opened for an up-to-date check")
	}
}

func TestStartupUpdateCheckOpensDialog(t *testing.T) {
	platform, arch := update.CurrentPlatform(), update.CurrentArchitecture()
	release := updateReleasePayload("5.2.0", "Startup release notes", []map[string]any{
		{"platform": platform, "architecture": arch, "download_url": "https://dist.example/MaidKit.zip"},
	}, "https://dist.example/releases/5.2.0")
	srv, _ := startUpdateFeed(t, release)
	withUpdateService(t, srv)

	app := New(Options{DataDir: t.TempDir(), Store: newMemSettings()})
	// The startup hook may run before the window's view exists; its result is
	// flushed on the main thread when the view first builds.
	app.CheckForUpdatesOnStartup()
	tt := ui.NewTester(app.View, 1200, 800)
	tt.Frame()
	waitFor(t, tt, func() bool {
		ext := app.settingsExtras()
		return ext.update.release.Peek() != nil && ext.update.open.Peek()
	}, "startup update result")
	tt.Frame()
	if !tt.HasText("Software update") || !tt.HasText("MaidKit 5.2.0") || !tt.HasText("Startup release notes") {
		t.Fatalf("startup update dialog missing: %q", tt.Texts())
	}
}

func makeZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUpdateLinuxDownloadAndInstallFlow(t *testing.T) {
	payload := makeZipBytes(t, map[string][]byte{"MaidKit.AppImage": []byte("appimage-bytes")})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	oldDelay := updateRetryDelay
	updateRetryDelay = 0
	t.Cleanup(func() { updateRetryDelay = oldDelay })
	binDir := t.TempDir()
	oldBinDir := updateLinuxBinDir
	updateLinuxBinDir = func() (string, error) { return binDir, nil }
	t.Cleanup(func() { updateLinuxBinDir = oldBinDir })
	withUpdateTarget(t, "linux", "amd64")
	oldClient := updateHTTPClient
	updateHTTPClient = func() *http.Client { return &http.Client{Timeout: 5 * time.Second} }
	t.Cleanup(func() { updateHTTPClient = oldClient })

	app, tt := unlockedApp(t)
	ext := app.settingsExtras()
	ext.update.release.Set(&update.Release{
		Version: "5.1.0", TagName: "v5.1.0", Name: "MaidKit 5.1.0",
		Body: "Notes",
		Artifacts: []update.Artifact{{
			Platform: "linux", Architecture: "amd64",
			FileName: "MaidKit-linux.zip", DownloadURL: srv.URL + "/MaidKit-linux.zip",
			Size: int64(len(payload)),
		}},
	})
	ext.update.open.Set(true)
	tt.Frame()
	if !tt.HasText("Download & install") {
		t.Fatalf("install action missing: %q", tt.Texts())
	}
	if err := tt.Click("Download & install"); err != nil {
		t.Fatalf("download update: %v", err)
	}
	waitFor(t, tt, func() bool {
		return updateInstallPhase(ext.update.installPhase.Peek()) == updateInstallReady
	}, "update download ready")
	if got := ext.update.installReceived.Peek(); got != int64(len(payload)) {
		t.Fatalf("received bytes = %d, want %d", got, len(payload))
	}
	waitFor(t, tt, func() bool { return tt.HasText("ready to install") }, "ready prompt")

	if err := tt.Click("Install update"); err != nil {
		t.Fatalf("install update: %v", err)
	}
	waitFor(t, tt, func() bool {
		return updateInstallPhase(ext.update.installPhase.Peek()) == updateInstallDone
	}, "update install done")
	installed := filepath.Join(binDir, "MaidKit.AppImage")
	data, err := os.ReadFile(installed)
	if err != nil || string(data) != "appimage-bytes" {
		t.Fatalf("installed appimage = %q err=%v", string(data), err)
	}
	info, err := os.Stat(installed)
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed appimage not executable: %v %v", info, err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Update installed to") }, "install result text")
}

func TestUpdateDownloadCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	oldDelay := updateRetryDelay
	updateRetryDelay = 0
	t.Cleanup(func() { updateRetryDelay = oldDelay })
	withUpdateTarget(t, "linux", "amd64")
	oldClient := updateHTTPClient
	updateHTTPClient = func() *http.Client { return &http.Client{} }
	t.Cleanup(func() { updateHTTPClient = oldClient })

	app, tt := unlockedApp(t)
	ext := app.settingsExtras()
	ext.update.release.Set(&update.Release{
		Version: "5.1.0",
		Artifacts: []update.Artifact{{
			Platform: "linux", Architecture: "amd64",
			FileName: "MaidKit-linux.zip", DownloadURL: srv.URL + "/MaidKit-linux.zip", Size: 1024,
		}},
	})
	app.startUpdateInstall()
	waitFor(t, tt, func() bool {
		return updateInstallPhase(ext.update.installPhase.Peek()) == updateInstallDownloading
	}, "download started")
	app.cancelUpdateInstall()
	waitFor(t, tt, func() bool {
		return updateInstallPhase(ext.update.installPhase.Peek()) == updateInstallCancelled
	}, "download cancelled")
}

func TestUpdateWindowsInstallerExtractionAndLaunch(t *testing.T) {
	payload := makeZipBytes(t, map[string][]byte{
		"app.exe":     []byte("app"),
		"Setup.exe":   []byte("setup"),
		"readme.txt":  []byte("notes"),
		"../evil.txt": []byte("evil"),
	})
	zipPath := filepath.Join(t.TempDir(), "MaidKit-windows.zip")
	if err := os.WriteFile(zipPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "extracted")
	exe, err := extractUpdateZip(zipPath, target, func(path string) bool {
		return strings.HasSuffix(strings.ToLower(path), ".exe")
	})
	if err != nil {
		t.Fatalf("extract zip: %v", err)
	}
	if filepath.Base(exe) != "Setup.exe" {
		t.Fatalf("preferred installer = %q", exe)
	}
	if data, err := os.ReadFile(exe); err != nil || string(data) != "setup" {
		t.Fatalf("extracted installer = %q err=%v", string(data), err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(target), "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("zip traversal escaped target: %v", err)
	}

	var launched string
	oldLaunch := updateLaunchInstaller
	updateLaunchInstaller = func(path string, args []string) error {
		launched = path
		return nil
	}
	t.Cleanup(func() { updateLaunchInstaller = oldLaunch })
	msg, err := defaultInstallUpdateArtifact(t.Context(), "windows", update.Artifact{
		Platform: "windows", FileName: "MaidKit-windows.zip",
	}, zipPath)
	if err != nil {
		t.Fatalf("install windows artifact: %v", err)
	}
	if filepath.Base(launched) != "Setup.exe" {
		t.Fatalf("launched installer = %q, want Setup.exe", launched)
	}
	if data, err := os.ReadFile(launched); err != nil || string(data) != "setup" {
		t.Fatalf("launched installer content = %q err=%v", string(data), err)
	}
	if !strings.Contains(msg, "installer") {
		t.Fatalf("install message = %q", msg)
	}
}

func TestUpdateReleaseSelectionFallsBackToPortable(t *testing.T) {
	rel := &update.Release{Artifacts: []update.Artifact{
		{Platform: "windows-portable", Architecture: "amd64", DownloadURL: "https://dist.example/portable.zip"},
	}}
	art := updateArtifactFor(rel, "windows", "amd64")
	if art == nil || art.DownloadURL != "https://dist.example/portable.zip" {
		t.Fatalf("portable fallback = %+v", art)
	}
	if got := updateArtifactFor(rel, "macos", "arm64"); got != nil {
		t.Fatalf("unexpected macOS artifact = %+v", got)
	}
	if supportsAutoInstall("macos") || !supportsAutoInstall("linux") || !supportsAutoInstall("windows") {
		t.Fatal("supportsAutoInstall mismatch")
	}
}

func unlockedAppWithStore(t *testing.T, store settings.Store) (*App, *ui.Tester) {
	t.Helper()
	return appearanceUnlockedApp(t, store)
}

func TestUpdateChannelSelectionPersistsAndQueriesFeed(t *testing.T) {
	platform, arch := update.CurrentPlatform(), update.CurrentArchitecture()
	release := updateReleasePayload(CurrentVersion, "", []map[string]any{
		{"platform": platform, "architecture": arch, "download_url": "https://dist.example/MaidKit.zip"},
	}, "")
	srv, requests := startUpdateFeed(t, release)
	withUpdateService(t, srv)

	app, tt := unlockedApp(t)
	app.openAuxPage("settings")
	app.settingsTab.Set("about")
	tt.Frame()
	app.setUpdateChannel("beta")
	waitFor(t, tt, func() bool {
		return requests.Load() > 0 && lastUpdateChannelQuery.Load() == "beta"
	}, "beta channel query")
	if got := app.prefs.Snapshot().UpdateChannel; got != "beta" {
		t.Fatalf("channel snapshot = %q", got)
	}
	if got := settings.Load(app.opts.Store).Snapshot().UpdateChannel; got != "beta" {
		t.Fatalf("persisted channel = %q", got)
	}
	if got := app.updateChannelLabel("beta"); got != "Beta Channel" {
		t.Fatalf("channel label = %q", got)
	}
}
