package app

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"maidkit/internal/update"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
)

// Seams for tests. The production defaults use the operating system's
// facilities to download and install the artifact.
var (
	updateRetryDelay      = 2 * time.Second
	updateHTTPClient      = func() *http.Client { return &http.Client{} }
	updateLaunchInstaller = func(path string, args []string) error { return exec.Command(path, args...).Start() }
	updateLinuxBinDir     = defaultUpdateLinuxBinDir
	updateInstallArtifact = defaultInstallUpdateArtifact
)

func defaultUpdateLinuxBinDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "bin"), nil
}

// supportsAutoInstall reports whether MaidKit can install an update by itself
// on the platform, matching Flutter's UpdateService (Windows and Linux).
func supportsAutoInstall(platform string) bool {
	return platform == "windows" || platform == "linux"
}

// updateArtifactFor selects the artifact for a platform/architecture, falling
// back to the portable Windows archive when no installer is published.
func updateArtifactFor(rel *update.Release, platform, architecture string) *update.Artifact {
	if rel == nil {
		return nil
	}
	if art := rel.ArtifactFor(platform, architecture); art != nil && strings.TrimSpace(art.DownloadURL) != "" {
		return art
	}
	if platform == "windows" {
		if art := rel.ArtifactFor("windows-portable", architecture); art != nil && strings.TrimSpace(art.DownloadURL) != "" {
			return art
		}
	}
	return nil
}

func artifactFileName(art update.Artifact) string {
	name := strings.TrimSpace(art.FileName)
	if name == "" && art.DownloadURL != "" {
		if u, err := url.Parse(art.DownloadURL); err == nil {
			name = filepath.Base(u.Path)
		}
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "." || name == "/" || name == "" {
		name = "maidkit-update.bin"
	}
	return name
}

// startUpdateInstall downloads the platform artifact in the background. When
// it finishes the dialog moves to the ready phase and asks to install.
func (a *App) startUpdateInstall() {
	ext := a.settingsExtras()
	rel := ext.update.release.Peek()
	if rel == nil {
		return
	}
	if ext.update.buildingFile || ext.update.installing {
		return
	}
	platform, arch := updateTarget()
	art := updateArtifactFor(rel, platform, arch)
	if art == nil || !supportsAutoInstall(platform) {
		a.notify(iui.ToneWarning, "Automatic updates are not available on this platform.")
		return
	}
	ext.update.installError.Set("")
	ext.update.installMsg.Set("")
	ext.update.installReceived.Set(0)
	ext.update.installTotal.Set(art.Size)
	ext.update.installArtifact = *art
	ext.update.installFile = ""
	ext.update.installPhase.Set(string(updateInstallDownloading))
	ext.update.buildingFile = true
	ctx, cancel := context.WithCancel(a.ctx)
	ext.update.installCancel = cancel
	go func() {
		path, err := downloadUpdateArtifact(ctx, *art, func(received, total int64) {
			a.deliverUI(func() {
				ext.update.installReceived.Set(received)
				ext.update.installTotal.Set(total)
			})
		})
		a.deliverUI(func() {
			ext.update.buildingFile = false
			ext.update.installCancel = nil
			if err != nil {
				if ctx.Err() != nil {
					ext.update.installPhase.Set(string(updateInstallCancelled))
					return
				}
				ext.update.installPhase.Set(string(updateInstallFailed))
				ext.update.installError.Set(err.Error())
				return
			}
			ext.update.installFile = path
			ext.update.installPhase.Set(string(updateInstallReady))
		})
	}()
}

// cancelUpdateInstall stops a download or discards a prepared download.
func (a *App) cancelUpdateInstall() {
	ext := a.settingsExtras()
	if ext.update.installCancel != nil {
		ext.update.installCancel()
		ext.update.installCancel = nil
	}
	phase := updateInstallPhase(ext.update.installPhase.Peek())
	switch phase {
	case updateInstallDownloading:
		return // the download goroutine reports cancelled
	case updateInstallReady:
		if file := ext.update.installFile; file != "" {
			_ = os.RemoveAll(filepath.Dir(file))
			ext.update.installFile = ""
		}
		ext.update.installPhase.Set(string(updateInstallIdle))
	}
}

// confirmUpdateInstall runs the OS install step for the downloaded artifact.
func (a *App) confirmUpdateInstall() {
	ext := a.settingsExtras()
	if updateInstallPhase(ext.update.installPhase.Peek()) != updateInstallReady {
		return
	}
	file := ext.update.installFile
	if file == "" {
		return
	}
	platform, _ := updateTarget()
	art := ext.update.installArtifact
	ext.update.installError.Set("")
	ext.update.installPhase.Set(string(updateInstallInstalling))
	ext.update.installing = true
	go func() {
		msg, err := updateInstallArtifact(context.Background(), platform, art, file)
		a.deliverUI(func() {
			ext.update.installing = false
			if err != nil {
				ext.update.installPhase.Set(string(updateInstallFailed))
				ext.update.installError.Set(err.Error())
				return
			}
			ext.update.installPhase.Set(string(updateInstallDone))
			ext.update.installMsg.Set(msg)
			a.notify(iui.ToneSuccess, msg)
		})
	}()
}

// downloadUpdateArtifact streams the artifact to a temp file with retries.
func downloadUpdateArtifact(ctx context.Context, art update.Artifact, progress func(received, total int64)) (string, error) {
	if strings.TrimSpace(art.DownloadURL) == "" {
		return "", errors.New("this release has no download for your platform")
	}
	dir, err := os.MkdirTemp("", "maidkit-update-*")
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, artifactFileName(art))
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt > 1 {
			if updateRetryDelay > 0 {
				select {
				case <-ctx.Done():
					_ = os.RemoveAll(dir)
					return "", ctx.Err()
				case <-time.After(updateRetryDelay):
				}
			} else if err := ctx.Err(); err != nil {
				_ = os.RemoveAll(dir)
				return "", err
			}
		}
		err := downloadUpdateFile(ctx, art.DownloadURL, dest, art.Size, progress)
		if err == nil {
			return dest, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			_ = os.RemoveAll(dir)
			return "", ctx.Err()
		}
		_ = os.Remove(dest)
		_ = os.Remove(dest + ".part")
	}
	_ = os.RemoveAll(dir)
	if lastErr == nil {
		lastErr = errors.New("update download failed")
	}
	return "", lastErr
}

func downloadUpdateFile(ctx context.Context, rawURL, dest string, expected int64, progress func(received, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := updateHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = expected
	}
	part := dest + ".part"
	file, err := os.Create(part)
	if err != nil {
		return err
	}
	received := int64(0)
	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				file.Close()
				_ = os.Remove(part)
				return err
			}
			received += int64(n)
			if progress != nil {
				progress(received, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			file.Close()
			_ = os.Remove(part)
			return readErr
		}
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(part)
		return err
	}
	if total > 0 && received != total {
		_ = os.Remove(part)
		return fmt.Errorf("download incomplete: got %d of %d bytes", received, total)
	}
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(part)
		return err
	}
	return nil
}

// defaultInstallUpdateArtifact prepares and launches the platform installer.
func defaultInstallUpdateArtifact(ctx context.Context, platform string, art update.Artifact, file string) (string, error) {
	switch platform {
	case "windows":
		if strings.HasSuffix(strings.ToLower(file), ".exe") {
			if err := updateLaunchInstaller(file, nil); err != nil {
				return "", fmt.Errorf("could not start the installer: %w", err)
			}
			return "The installer has been launched. Finish setup, then reopen MaidKit.", nil
		}
		dir := strings.TrimSuffix(file, filepath.Ext(file)) + "-extracted"
		exe, err := extractUpdateZip(file, dir, func(path string) bool {
			return strings.HasSuffix(strings.ToLower(path), ".exe")
		})
		if err != nil {
			return "", err
		}
		if err := updateLaunchInstaller(exe, nil); err != nil {
			return "", fmt.Errorf("could not start the installer: %w", err)
		}
		return "The installer has been launched. Finish setup, then reopen MaidKit.", nil
	case "linux":
		appImage := file
		if !strings.HasSuffix(strings.ToLower(file), ".appimage") {
			dir := strings.TrimSuffix(file, filepath.Ext(file)) + "-extracted"
			found, err := extractUpdateZip(file, dir, func(path string) bool {
				return strings.HasSuffix(strings.ToLower(path), ".appimage")
			})
			if err != nil {
				return "", err
			}
			appImage = found
		}
		binDir, err := updateLinuxBinDir()
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			return "", err
		}
		dest := filepath.Join(binDir, "MaidKit.AppImage")
		if err := os.Chmod(appImage, 0o755); err != nil {
			return "", err
		}
		if filepath.Clean(appImage) != filepath.Clean(dest) {
			if err := copyFile(appImage, dest, 0o755); err != nil {
				return "", err
			}
		}
		if err := os.Chmod(dest, 0o755); err != nil {
			return "", err
		}
		return "Update installed to " + dest + ". Restart MaidKit to run the new version.", nil
	default:
		return "", fmt.Errorf("automatic updates are not supported on %s", platform)
	}
}

// extractUpdateZip unpacks zipPath into targetDir and returns the best match
// for match, preferring an installer executable over other files.
func extractUpdateZip(zipPath, targetDir string, match func(path string) bool) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("could not open update archive: %w", err)
	}
	defer zr.Close()
	root, err := filepath.Abs(targetDir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	var matches []string
	for _, entry := range zr.File {
		name := filepath.Clean(entry.Name)
		if name == "." || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			continue
		}
		dest := filepath.Join(root, name)
		rel, err := filepath.Rel(root, dest)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if entry.FileInfo().IsDir() {
			_ = os.MkdirAll(dest, 0o755)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		mode := entry.Mode()
		if mode&0o111 == 0 {
			mode |= 0o644
		}
		rc, err := entry.Open()
		if err != nil {
			return "", err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o200)
		if err != nil {
			rc.Close()
			return "", err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if match != nil && match(dest) {
			matches = append(matches, dest)
		}
	}
	if len(matches) == 0 {
		return "", errors.New("update archive did not contain a matching installer")
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return installerRank(matches[i]) < installerRank(matches[j])
	})
	return matches[0], nil
}

func installerRank(path string) int {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case strings.Contains(base, "setup"):
		return 0
	case strings.Contains(base, "install"):
		return 1
	default:
		return 2
	}
}

func copyFile(source, dest string, mode os.FileMode) error {
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp := dest + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(dest, mode)
}
