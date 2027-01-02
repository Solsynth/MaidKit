package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func TestSystemdExtendedActionCommands(t *testing.T) {
	cases := []struct {
		user, action, unit, want string
	}{
		{"ubuntu", "reload", "nginx", "sudo -n systemctl reload 'nginx.service'"},
		{"root", "enable", "nginx.service", "systemctl enable 'nginx.service'"},
		{"ubuntu", "disable", "nginx.service", "sudo -n systemctl disable 'nginx.service'"},
	}
	for _, tc := range cases {
		cmd, err := systemdActionCommand(tc.user, tc.action, tc.unit)
		if err != nil || cmd != tc.want {
			t.Fatalf("%s %s = %q, %v; want %q", tc.action, tc.unit, cmd, err, tc.want)
		}
	}
	if got := systemdPastLabel("reload"); got != "Reloaded" {
		t.Fatalf("reload past = %q", got)
	}
	if got := systemdPastLabel("enable"); got != "Enabled" {
		t.Fatalf("enable past = %q", got)
	}
	if got := systemdPastLabel("disable"); got != "Disabled" {
		t.Fatalf("disable past = %q", got)
	}
	if !systemdActionDestructive("disable") || systemdActionDestructive("enable") {
		t.Fatal("unexpected destructive classification")
	}
	status, err := systemdUnitStatusCommand("ubuntu", "nginx")
	if err != nil || status != "sudo -n systemctl status 'nginx.service' --no-pager -l -n 30" {
		t.Fatalf("status command = %q, %v", status, err)
	}
	logs, err := systemdUnitLogsCommand("root", "nginx.service", 200)
	if err != nil || logs != "journalctl -u 'nginx.service' -n 200 --no-pager -o short-iso" {
		t.Fatalf("logs command = %q, %v", logs, err)
	}
	if _, err := systemdUnitStatusCommand("root", "bad; rm -rf /"); err == nil {
		t.Fatal("expected invalid unit error")
	}
}

func TestSystemdConfirmRules(t *testing.T) {
	nginx := systemdUnit{Name: "nginx.service"}
	critical := systemdUnit{Name: "sshd.service"}
	if msg := systemdConfirmMessage(nginx, "disable", false); !strings.Contains(msg, "automatically on boot") {
		t.Fatalf("disable message = %q", msg)
	}
	if msg := systemdConfirmMessage(critical, "stop", true); !strings.Contains(msg, "lock you out") {
		t.Fatalf("critical stop message missing warning: %q", msg)
	}
	if msg := systemdConfirmMessage(nginx, "enable", false); !strings.Contains(msg, "automatically on boot") {
		t.Fatalf("enable message = %q", msg)
	}
}

func TestSystemdFilters(t *testing.T) {
	snap := parseSystemdProbeOutput(systemdFixtureProbe)
	labels := map[string]string{}
	for _, f := range systemdFilterLabels(snap) {
		labels[f.ID] = f.Label
	}
	if labels[systemdFilterAll] != "All (5)" || labels[systemdFilterActive] != "Active (2)" ||
		labels[systemdFilterFailed] != "Failed (1)" || labels[systemdFilterInactive] != "Inactive (2)" {
		t.Fatalf("filter labels = %+v", labels)
	}
	var active, failed, inactive int
	for _, u := range snap.Units {
		if systemdUnitMatchesFilter(u, systemdFilterActive) {
			active++
		}
		if systemdUnitMatchesFilter(u, systemdFilterFailed) {
			failed++
		}
		if systemdUnitMatchesFilter(u, systemdFilterInactive) {
			inactive++
		}
		if !systemdUnitMatchesFilter(u, systemdFilterAll) {
			t.Fatalf("All filter rejected %s", u.Name)
		}
	}
	if active != 2 || failed != 1 || inactive != 2 {
		t.Fatalf("filter counts active=%d failed=%d inactive=%d", active, failed, inactive)
	}
}

func TestDetailSystemdFiltersActionsAndSheet(t *testing.T) {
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
	calls := &detailCalls{}
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "systemctl list-units"):
			return systemdFixtureProbe, nil
		case strings.Contains(cmd, "systemctl reload 'nginx.service'"):
			return "", nil
		case strings.Contains(cmd, "systemctl disable 'nginx.service'"):
			return "", nil
		case strings.Contains(cmd, "systemctl enable 'cron.service'"):
			return "", nil
		case strings.Contains(cmd, "systemctl status") && strings.Contains(cmd, "nginx.service"):
			return detailTestCapture("nginx.service - Web server\n   Active: active (running)", 0), nil
		case strings.Contains(cmd, "journalctl -u") && strings.Contains(cmd, "nginx.service"):
			return detailTestCapture("2027-01-01 nginx log line", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}

	if err := tt.Click("Services"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("nginx.service") && tt.HasText("All (5)") }, "systemd units and filter chips")

	// Filter to failed only, then back to all.
	if err := tt.Click("Failed (1)"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("broken.service") && !tt.HasText("nginx.service")
	}, "failed filter")
	if err := tt.Click("All (5)"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("nginx.service") }, "all filter restore")

	// Logs sheet loads journal output.
	if err := tt.Click("Logs nginx.service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Logs · nginx.service") && tt.HasText("2027-01-01 nginx log line")
	}, "unit logs sheet")
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !systemdStateFor(st).sheetOpen.Peek() }, "logs sheet close")

	// Status sheet runs systemctl status.
	if err := tt.Click("Status nginx.service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Status · nginx.service") && tt.HasText("Active: active (running)")
	}, "unit status sheet")
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !systemdStateFor(st).sheetOpen.Peek() }, "status sheet close")

	// Reload runs directly (only destructive/restart/enable/critical actions
	// ask for confirmation).
	if err := tt.Click("Reload nginx.service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return calls.countContaining("systemctl reload 'nginx.service'") == 1 }, "reload action")
	waitFor(t, tt, func() bool { return !st.svcLoading.Peek() }, "reload refresh")

	// Disable asks for confirmation, then disables and refreshes.
	if err := tt.Click("Disable nginx.service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Disable nginx.service?") }, "disable confirm")
	if err := tt.Click("Disable service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("systemctl disable 'nginx.service'") == 1 &&
			calls.countContaining("systemctl list-units") >= 3 && !st.svcLoading.Peek()
	}, "disable action")

	// Enable asks for confirmation on a disabled unit too.
	if err := tt.Click("Enable cron.service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Enable cron.service?") }, "enable confirm")
	if err := tt.Click("Enable service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("sudo -n systemctl enable 'cron.service'") == 1 && !st.svcLoading.Peek()
	}, "enable action")
	noUntracked(t, tt)
}
