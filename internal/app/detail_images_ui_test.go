package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func imagesFixtureRunner(calls *detailCalls, imagesOut, usedOut string) func(context.Context, model.Server, string) (string, error) {
	return func(ctx context.Context, srv model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "command -v docker"):
			return "--OK--\n", nil
		case strings.Contains(cmd, "command -v podman"):
			return "--MISSING--\n", nil
		case strings.Contains(cmd, "sudo -n "):
			return "", fmt.Errorf("sudo: a password is required")
		case strings.Contains(cmd, "docker images --format"):
			return imagesOut, nil
		case strings.Contains(cmd, "docker ps -aq"):
			return usedOut, nil
		case strings.Contains(cmd, "docker rmi"), strings.Contains(cmd, "docker image prune"):
			return "", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
}

func TestDetailImagesTabSSHUnusedPruneRemove(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	calls := &detailCalls{}
	imagesOut := "aaaa1111\tnginx\t1.25\t128MB\t2 weeks ago\n" +
		"bbbb2222\t<none>\t<none>\t64MB\t3 days ago\n"
	st.exec = imagesFixtureRunner(calls, imagesOut, "nginx:1.25\n")
	db := imageStateFor(st)

	tt.Resize(1900, 1400)
	tt.Frame()
	if err := tt.Click("Images"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("nginx:1.25") && tt.HasText("2 images · 1 unused")
	}, "image group and unused count")
	if !tt.HasText("Docker · user") || !tt.HasText("unused") || !tt.HasText("dangling") {
		t.Fatalf("missing image group details: %q", tt.Texts())
	}
	if !tt.HasText("SSH") {
		t.Fatalf("missing source badge: %q", tt.Texts())
	}
	noUntracked(t, tt)

	waitIdle := func() {
		waitFor(t, tt, func() bool { return !db.loading.Peek() && db.busy.Peek() == "" }, "images idle")
	}

	// Image action sheet: remove one image via confirm and docker rmi.
	if err := tt.Click("Actions for nginx:1.25"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return db.actionOpen.Peek() && tt.HasText("Image actions") && tt.HasText("Remove image")
	}, "image action sheet")
	if err := tt.Click("Remove image"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Remove nginx:1.25?") }, "remove image confirm")
	if err := tt.Click("Remove image"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return calls.countContaining("docker rmi") == 1 }, "docker rmi command")
	waitIdle()

	// Prune sheet: counts, switches and a live command preview.
	if err := tt.Click("Prune images"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return db.pruneOpen.Peek() && tt.HasText("1 dangling") && tt.HasText("0 unused tagged") &&
			tt.HasText("docker image prune -f")
	}, "prune sheet defaults")
	if !tt.HasText("Prune images") {
		t.Fatalf("missing prune sheet title: %q", tt.Texts())
	}
	if err := tt.Click("All unused images"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("docker image prune -a -f") }, "prune preview with -a")
	if err := tt.Click("Run prune"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("docker image prune -a -f") == 1
	}, "prune unused command")
	waitIdle()

	// Reopen for dangling only: -f, no -a.
	if err := tt.Click("Prune images"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return db.pruneOpen.Peek() && tt.HasText("docker image prune -f") && !tt.HasText("docker image prune -a -f")
	}, "prune sheet dangling default")
	if err := tt.Click("Run prune"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("docker image prune -f") >= 1
	}, "prune dangling command")
	for _, cmd := range calls.snapshot() {
		if strings.Contains(cmd, "docker image prune -f") && strings.Contains(cmd, " -a") {
			t.Fatalf("dangling prune unexpectedly used -a: %q", cmd)
		}
	}
	waitIdle()
	noUntracked(t, tt)
}

func TestDetailImagesInstallRuntimeMapping(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	calls := &detailCalls{}
	st.exec = func(ctx context.Context, srv model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "command -v docker"), strings.Contains(cmd, "command -v podman"):
			return "--MISSING--\n", nil
		case strings.Contains(cmd, "apt-get apt"):
			return "apt\n", nil
		case strings.Contains(cmd, "apt-get install -y docker.io"):
			return "", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
	db := imageStateFor(st)

	tt.Resize(1900, 1400)
	tt.Frame()
	if err := tt.Click("Images"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("No container runtime found") }, "no runtime state")
	if !tt.HasText("Install Docker") || !tt.HasText("Install Podman") {
		t.Fatalf("missing runtime install choices: %q", tt.Texts())
	}
	if err := tt.Click("Install Docker"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Install Docker?") }, "install confirm")
	if !tt.HasText("Use APT to install docker.io on this server.") {
		t.Fatalf("missing install mapping text: %q", tt.Texts())
	}
	if err := tt.Click("Install runtime"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("apt-get install -y docker.io") == 1
	}, "apt install command")
	found := false
	for _, cmd := range calls.snapshot() {
		if strings.Contains(cmd, "apt-get install -y docker.io") {
			found = strings.HasPrefix(cmd, "sudo -n ") || strings.Contains(cmd, "sudo -n apt-get")
		}
	}
	if !found {
		t.Fatalf("expected sudo -n apt-get install command, got %q", calls.snapshot())
	}
	waitFor(t, tt, func() bool { return !db.loading.Peek() && db.busy.Peek() == "" }, "images idle after install")
	noUntracked(t, tt)
}
