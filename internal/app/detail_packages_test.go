package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func TestPackageCommandBuildersAndParsers(t *testing.T) {
	if got := packageOutdatedCommand("apt"); got != "apt list --upgradable 2>/dev/null | sed '1d' | cut -d/ -f1" {
		t.Fatalf("apt outdated = %q", got)
	}
	if got := packageOutdatedCommand("dnf"); got != "dnf -q check-update 2>/dev/null | awk 'NF >= 3 {print $1}'" {
		t.Fatalf("dnf outdated = %q", got)
	}
	if got := installedPackageCountCommand("apt"); got != `dpkg-query -W -f='${binary:Package}\n' | wc -l` {
		t.Fatalf("apt installed count = %q", got)
	}
	if got := installedPackageCountCommand("brew"); got != "HOMEBREW_NO_AUTO_UPDATE=1 brew list --formula | wc -l" {
		t.Fatalf("brew installed count = %q", got)
	}
	if got := packageSearchCommand("apt", "ripgrep"); got != "apt-cache search --names-only '^ripgrep' | head -n 80" {
		t.Fatalf("apt search = %q", got)
	}
	if got := packageSearchCommand("brew", "ripgrep"); got != "HOMEBREW_NO_AUTO_UPDATE=1 brew search --formula 'ripgrep*' | head -n 80" {
		t.Fatalf("brew search = %q", got)
	}
	if got := packageActionCommand("apt", packageActionRefresh, ""); got != "apt-get update" {
		t.Fatalf("apt refresh = %q", got)
	}
	if got := packageActionCommand("apt", packageActionUpgrade, ""); got != "env DEBIAN_FRONTEND=noninteractive apt-get -y upgrade" {
		t.Fatalf("apt upgrade = %q", got)
	}
	if got := packageActionCommand("apt", packageActionInstall, "ripgrep"); got != "env DEBIAN_FRONTEND=noninteractive apt-get -y install ripgrep" {
		t.Fatalf("apt install = %q", got)
	}
	if got := packageActionCommand("apt", packageActionRemove, "vim"); got != "env DEBIAN_FRONTEND=noninteractive apt-get -y remove vim" {
		t.Fatalf("apt remove = %q", got)
	}
	if got := packageActionCommand("dnf", packageActionRefresh, ""); got != "dnf makecache" {
		t.Fatalf("dnf refresh = %q", got)
	}
	if got := packageActionCommand("pacman", packageActionUpgrade, ""); got != "pacman --noconfirm -Syu" {
		t.Fatalf("pacman upgrade = %q", got)
	}
	if got := packageActionCommand("brew", packageActionInstall, "ripgrep"); got != "HOMEBREW_NO_AUTO_UPDATE=1 brew install ripgrep" {
		t.Fatalf("brew install = %q", got)
	}

	status := packageInstallationStatusCommand("apt", []string{"ripgrep", "bad name", "other"})
	if !strings.Contains(status, "for package in 'ripgrep' 'other'; do") ||
		!strings.Contains(status, "dpkg-query -W -f='${db:Status-Status}' $package") ||
		!strings.Contains(status, `printf "%s\t1\n" "$package"`) {
		t.Fatalf("installation status command = %q", status)
	}
	if !safePackageName("python3-pip") || !safePackageName("pkg@1.0") || safePackageName("bad name") || safePackageName("-flag") {
		t.Fatal("unexpected safePackageName results")
	}

	if names := parsePackageNames("curl\nvim extra\ncurl\nbad;name\n"); len(names) != 2 || names[0] != "curl" || names[1] != "vim" {
		t.Fatalf("parsed package names = %+v", names)
	}
	results := parsePackageSearch("Last metadata expiration check\nripgrep/stable 13.0 line-oriented search\nother/stable 1.0 another tool\nbad;name here\n")
	if len(results) != 2 {
		t.Fatalf("parsed search results = %+v", results)
	}
	if results[0].Name != "ripgrep" || results[0].Version != "13.0" || results[0].Description != "line-oriented search" {
		t.Fatalf("unexpected first search result: %+v", results[0])
	}
	installed := parseInstalledPackageNames("ripgrep\t0\nother\t1\nbad\tx\n")
	if installed["ripgrep"] || !installed["other"] {
		t.Fatalf("installed map = %+v", installed)
	}
	if packageManagerLabel("brew") != "Homebrew" || packageManagerRequiresElevation("brew") {
		t.Fatal("unexpected brew manager metadata")
	}
}

func TestDetailPackagesTabSSHFlow(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	ps := packagesStateFor(st)
	calls := &detailCalls{}

	var mu sync.Mutex
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "command -v apt-get"):
			return detailTestCapture("/usr/bin/apt-get", 0), nil
		case strings.Contains(cmd, "command -v "):
			return detailTestCapture("", 1), nil
		case strings.Contains(cmd, "binary:Package"):
			return detailTestCapture("123", 0), nil
		case strings.Contains(cmd, "apt list --upgradable"):
			return detailTestCapture("curl\nvim", 0), nil
		case strings.Contains(cmd, "apt-cache search --names-only"):
			return detailTestCapture("ripgrep/stable 13.0 line-oriented search\nother/stable 1.0 another tool", 0), nil
		case strings.Contains(cmd, "for package in"):
			return detailTestCapture("ripgrep\t0\nother\t1", 0), nil
		case strings.Contains(cmd, "apt-get update"):
			return detailTestCapture("Hit:1 repo", 0), nil
		case strings.Contains(cmd, "apt-get -y upgrade"):
			return detailTestCapture("Upgraded packages", 0), nil
		case strings.Contains(cmd, "apt-get -y install ripgrep"):
			return detailTestCapture("Setting up ripgrep...", 0), nil
		case strings.Contains(cmd, "apt-get -y remove other"):
			return detailTestCapture("Removing other...", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}

	if err := tt.Click("Packages"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Installed packages") && tt.HasText("123") && tt.HasText("vim") && tt.HasText("SSH")
	}, "package status and outdated list")

	ps.query.Set("ripgrep")
	tt.Frame()
	if err := tt.Click("Search packages"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("line-oriented search") && tt.HasText("installed") && calls.countContaining("apt-cache search") >= 1
	}, "package search results")

	if err := tt.Click("Install ripgrep"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Install ripgrep?") }, "install confirm")
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Setting up ripgrep...") && calls.countContaining("sudo -n env DEBIAN_FRONTEND=noninteractive apt-get -y install ripgrep") >= 1
	}, "package install output")

	if err := tt.Click("Remove other"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Remove other?") }, "remove confirm")
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Removing other...") && calls.countContaining("apt-get -y remove other") >= 1
	}, "package remove output")

	if err := tt.Click("Refresh indexes"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Hit:1 repo") && calls.countContaining("apt-get update") >= 1
	}, "package refresh action")

	if err := tt.Click("Upgrade all"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Upgrade all packages?") }, "upgrade confirm")
	if err := tt.Click("Upgrade packages"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Upgraded packages") && calls.countContaining("apt-get -y upgrade") >= 1
	}, "package upgrade output")
	noUntracked(t, tt)
}

func TestDetailPackagesTabDaemonFirstAndFallback(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	ps := packagesStateFor(st)
	calls := &detailCalls{}

	const secret = "pkg-secret"
	var mu sync.Mutex
	var lastMethod, lastPath, lastBody, lastAuth, lastSig string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastMethod = r.Method
		lastPath = r.URL.Path
		lastBody = string(body)
		lastAuth = r.Header.Get("Authorization")
		lastSig = r.Header.Get("X-MaidCafe-Signature")
		mu.Unlock()
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "version": "1.0.0"})
		case "/api/v1/packages/install":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true, "exit_code": 0, "stdout": "native install ok\n", "stderr": "",
			})
		case "/api/v1/packages/refresh":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer daemon.Close()
	client, err := maidcafe.OpenDirect(context.Background(), daemon.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	m := application.metricFor(srv.ID)
	m.setDaemon(client)

	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "command -v apt-get"):
			return detailTestCapture("/usr/bin/apt-get", 0), nil
		case strings.Contains(cmd, "command -v "):
			return detailTestCapture("", 1), nil
		case strings.Contains(cmd, "binary:Package"):
			return detailTestCapture("10", 0), nil
		case strings.Contains(cmd, "apt list --upgradable"):
			return detailTestCapture("", 0), nil
		case strings.Contains(cmd, "apt-cache search --names-only"):
			return detailTestCapture("ripgrep/stable 13.0 line-oriented search", 0), nil
		case strings.Contains(cmd, "for package in"):
			return detailTestCapture("ripgrep\t0", 0), nil
		case strings.Contains(cmd, "apt-get update"):
			return detailTestCapture("ssh refresh ok", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}

	if err := tt.Click("Packages"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("MaidCafe daemon") && tt.HasText("10") }, "package daemon status")

	ps.query.Set("ripgrep")
	tt.Frame()
	if err := tt.Click("Search packages"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("line-oriented search") }, "package daemon search")

	if err := tt.Click("Install ripgrep"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Install ripgrep?") }, "daemon install confirm")
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("native install ok") && calls.countContaining("apt-get -y install") == 0
	}, "daemon install result")
	mu.Lock()
	gotMethod, gotPath, gotBody, gotAuth, gotSig := lastMethod, lastPath, lastBody, lastAuth, lastSig
	mu.Unlock()
	if gotMethod != http.MethodPost || gotPath != "/api/v1/packages/install" || gotBody != `{"name":"ripgrep"}` {
		t.Fatalf("daemon install request = %s %s body=%s", gotMethod, gotPath, gotBody)
	}
	if gotAuth != "Bearer "+secret || gotSig != maidcafe.Signature(secret, []byte(gotBody)) {
		t.Fatalf("daemon install auth=%q sig=%q body=%q", gotAuth, gotSig, gotBody)
	}

	// Older daemon missing the route falls back to SSH.
	if err := tt.Click("Refresh indexes"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("ssh refresh ok") && calls.countContaining("apt-get update") >= 1
	}, "package refresh SSH fallback")
	noUntracked(t, tt)
}
