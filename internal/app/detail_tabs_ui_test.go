package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/ui"
)

type detailCalls struct {
	mu   sync.Mutex
	cmds []string
}

func (c *detailCalls) add(cmd string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cmds = append(c.cmds, cmd)
}

func (c *detailCalls) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.cmds...)
}

func (c *detailCalls) countContaining(sub string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, cmd := range c.cmds {
		if strings.Contains(cmd, sub) {
			n++
		}
	}
	return n
}

func detailFixtureRunner(calls *detailCalls) func(context.Context, model.Server, string) (string, error) {
	return func(ctx context.Context, srv model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "systemctl list-units"):
			return systemdFixtureProbe, nil
		case strings.Contains(cmd, "systemctl stop 'nginx.service'"):
			return "", nil
		case strings.Contains(cmd, "crontab -l"):
			return crontabFixtureText, nil
		case strings.Contains(cmd, "ufw status numbered"):
			return ufwFixtureProbe, nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
}

func clickDetailTab(t *testing.T, tt interface {
	Click(label string) error
	Find(label string) (ui.Rect, bool)
	Scroll(p ui.Point, dx, dy float32)
	Frame()
}, label string) {
	t.Helper()
	if err := tt.Click(label); err == nil {
		return
	}
	if strip, ok := tt.Find("Server detail sections"); ok {
		pt := strip.Center()
		for range 8 {
			tt.Scroll(pt, 260, 0)
			tt.Frame()
			if err := tt.Click(label); err == nil {
				return
			}
		}
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func addDetailTestServer(t *testing.T, application *App) model.Server {
	t.Helper()
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "prod-1", Host: "10.0.0.1", Port: 22, Username: "ubuntu",
		ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	return srv
}

func TestDetailSystemdCrontabFirewallTabs(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	calls := &detailCalls{}
	st.exec = detailFixtureRunner(calls)

	// Services tab: parsed systemd units, failed first, with counts.
	if err := tt.Click("Services"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("nginx.service") }, "systemd units")
	if !tt.HasText("2 active · 1 failed · 5 total") {
		t.Fatalf("missing systemd counts: %q", tt.Texts())
	}
	if !tt.HasText("broken.service") || !tt.HasText("ghost.service") {
		t.Fatalf("missing merged units: %q", tt.Texts())
	}

	// Stop action: confirm dialog, then systemctl stop and a refresh.
	if err := tt.Click("Stop nginx.service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Stop nginx.service?") }, "systemd confirm dialog")
	if err := tt.Click("Stop service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("systemctl stop 'nginx.service'") == 1 &&
			calls.countContaining("systemctl list-units") >= 2
	}, "systemd stop and refresh")
	foundStop := false
	for _, cmd := range calls.snapshot() {
		if cmd == "sudo -n systemctl stop 'nginx.service'" {
			foundStop = true
		}
	}
	if !foundStop {
		t.Fatalf("expected sudo -n systemctl stop command, got %q", calls.snapshot())
	}

	// Crontab tab: parsed jobs with schedule summaries.
	if err := tt.Click("Crontab"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("/usr/local/bin/backup.sh") }, "crontab jobs")
	if !tt.HasText("Every 15 minutes") || !tt.HasText("3 jobs · ubuntu") {
		t.Fatalf("missing crontab summary: %q", tt.Texts())
	}

	// Firewall tab: parsed UFW rules, defaults, and toggle affordance.
	clickDetailTab(t, tt, "Firewall")
	waitFor(t, tt, func() bool { return tt.HasText("22/tcp") }, "firewall rules")
	if !tt.HasText("Default incoming: deny") || !tt.HasText("ALLOW IN") || !tt.HasText("#1") {
		t.Fatalf("missing firewall details: %q", tt.Texts())
	}
	if !tt.HasText("Disable UFW") {
		t.Fatalf("expected editable firewall toggle: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestDetailTabsGracefulUnavailable(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	calls := &detailCalls{}
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "systemctl list-units"):
			return "--NOSYSTEMD--\n", nil
		case strings.Contains(cmd, "crontab -l"):
			return "", errors.New("ssh: Process exited with status 1: no crontab for ubuntu")
		case strings.Contains(cmd, "ufw status numbered"):
			return "--NOFIREWALL--\n", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}

	if err := tt.Click("Services"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("systemctl was not found") }, "systemd absent message")

	if err := tt.Click("Crontab"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("No crontab installed") }, "crontab absent message")

	clickDetailTab(t, tt, "Firewall")
	waitFor(t, tt, func() bool { return tt.HasText("No supported firewall tool was found") }, "firewall absent message")
	noUntracked(t, tt)
}

func TestDetailTabsErrorStateAndRetry(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		return "", errors.New("ssh: dial tcp 10.0.0.1:22: connection refused")
	}

	if err := tt.Click("Services"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Services unavailable") && tt.HasText("connection refused") }, "systemd error state")

	if err := tt.Click("Crontab"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Crontab unavailable") }, "crontab error state")

	clickDetailTab(t, tt, "Firewall")
	waitFor(t, tt, func() bool { return tt.HasText("Firewall unavailable") }, "firewall error state")

	// Retry recovers once the runner answers.
	calls := &detailCalls{}
	st.exec = detailFixtureRunner(calls)
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("UFW") && tt.HasText("22/tcp") }, "firewall retry")

	if err := tt.Click("Services"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("nginx.service") }, "systemd retry on tab return")

	if err := tt.Click("Crontab"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("/usr/local/bin/backup.sh") }, "crontab retry on tab return")
	noUntracked(t, tt)
}

func TestDetailTabLoadingState(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)

	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseOnce := func() { once.Do(func() { close(release) }) }
	defer releaseOnce()
	var startOnce sync.Once
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		startOnce.Do(func() { close(started) })
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return systemdFixtureProbe, nil
	}

	if err := tt.Click("Services"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Loading services…") }, "systemd loading state")
	waitFor(t, tt, func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	}, "systemd runner start")
	releaseOnce()
	waitFor(t, tt, func() bool { return tt.HasText("nginx.service") }, "systemd loaded state")
}
