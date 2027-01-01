package app

import (
	"strings"
	"testing"
)

const systemdFixtureProbe = `--UNITS--
nginx.service loaded active running A high performance web server
sshd.service loaded active running OpenSSH server daemon
cron.service loaded inactive dead Regular background program processing
broken.service loaded failed failed Example failed unit
--FILES--
nginx.service enabled enabled
sshd.service enabled enabled
cron.service disabled disabled
broken.service enabled enabled
ghost.service disabled disabled
`

func TestMergeSystemdListings(t *testing.T) {
	const units = `nginx.service loaded active running A high performance web server
sshd.service  loaded active running OpenSSH server daemon
cron.service  loaded inactive dead Regular background program processing
broken.service loaded failed failed Example failed unit
`
	const files = `nginx.service enabled enabled
sshd.service  enabled enabled
cron.service  disabled disabled
broken.service enabled enabled
ghost.service disabled disabled
`
	merged := mergeSystemdListings(units, files)
	if len(merged) != 5 {
		t.Fatalf("expected 5 units, got %d: %+v", len(merged), merged)
	}
	byName := map[string]systemdUnit{}
	for _, u := range merged {
		byName[u.Name] = u
	}
	for _, name := range []string{"broken.service", "nginx.service", "sshd.service", "cron.service", "ghost.service"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("missing unit %s in %+v", name, merged)
		}
	}
	// Failed units sort first.
	if merged[0].Name != "broken.service" || !merged[0].isFailed() {
		t.Fatalf("expected failed unit first, got %+v", merged[0])
	}

	nginx := byName["nginx.service"]
	if !nginx.isActive() || !nginx.isEnabled() {
		t.Fatalf("nginx should be active+enabled: %+v", nginx)
	}
	if !strings.Contains(nginx.Description, "web server") {
		t.Fatalf("unexpected nginx description %q", nginx.Description)
	}
	cron := byName["cron.service"]
	if cron.isActive() || !cron.isDisabled() || !cron.isInactive() {
		t.Fatalf("cron should be inactive+disabled: %+v", cron)
	}
	ghost := byName["ghost.service"]
	if ghost.isActive() || !ghost.isDisabled() {
		t.Fatalf("ghost should be inactive+disabled: %+v", ghost)
	}
	if ghost.LoadState != "not-found" || ghost.UnitFileState != "disabled" {
		t.Fatalf("unexpected ghost synthesis: %+v", ghost)
	}

	broken := byName["broken.service"]
	if broken.statusLabel() != "failed" {
		t.Fatalf("broken status label = %q", broken.statusLabel())
	}
	if nginx.statusLabel() != "running" || nginx.enablementLabel() != "enabled" {
		t.Fatalf("nginx labels = %q/%q", nginx.statusLabel(), nginx.enablementLabel())
	}
	if ghost.enablementLabel() != "disabled" {
		t.Fatalf("ghost enablement = %q", ghost.enablementLabel())
	}
}

func TestParseSystemdProbeOutputMissing(t *testing.T) {
	snap := parseSystemdProbeOutput("--NOSYSTEMD--\n")
	if snap.Available {
		t.Fatal("expected unavailable snapshot")
	}
	if snap.Error == "" {
		t.Fatal("expected an explanatory error")
	}
}

func TestParseSystemdProbeOutputSections(t *testing.T) {
	const stdout = `--UNITS--
foo.service loaded active running Foo service
--FILES--
foo.service enabled enabled
`
	snap := parseSystemdProbeOutput(stdout)
	if !snap.Available || len(snap.Units) != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	unit := snap.Units[0]
	if unit.Name != "foo.service" || !unit.isEnabled() || !unit.isActive() {
		t.Fatalf("unexpected unit: %+v", unit)
	}
	if snap.activeCount() != 1 || snap.failedCount() != 0 {
		t.Fatalf("counts = active:%d failed:%d", snap.activeCount(), snap.failedCount())
	}
}

func TestParseSystemdListUnitsGlyphs(t *testing.T) {
	const units = "● sshd.service loaded active running OpenSSH daemon\n"
	parsed := parseSystemdListUnits(units)
	unit, ok := parsed["sshd.service"]
	if !ok || len(parsed) != 1 {
		t.Fatalf("expected sshd.service only, got %+v", parsed)
	}
	if !unit.isActive() {
		t.Fatalf("sshd should be active: %+v", unit)
	}
}

func TestSystemdNameValidationAndCritical(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"nginx.service", true},
		{"user@1000.service", true},
		{"nginx; rm -rf /", false},
		{"nginx", false},
	}
	for _, tc := range cases {
		if got := isValidSystemdUnitName(tc.name); got != tc.want {
			t.Errorf("isValidSystemdUnitName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := normalizeSystemdUnitName("nginx"); got != "nginx.service" {
		t.Fatalf("normalize nginx = %q", got)
	}
	if got := normalizeSystemdUnitName(" nginx.timer "); got != "nginx.timer" {
		t.Fatalf("normalize timer = %q", got)
	}
	if !isCriticalSystemdUnit("sshd.service") {
		t.Fatal("sshd.service should be critical")
	}
	if !isCriticalSystemdUnit("sshd@instance.service") {
		t.Fatal("sshd@ instance should be critical")
	}
	if isCriticalSystemdUnit("nginx.service") {
		t.Fatal("nginx.service should not be critical")
	}
}

func TestSystemdActionCommand(t *testing.T) {
	cmd, err := systemdActionCommand("ubuntu", "restart", "nginx")
	if err != nil {
		t.Fatal(err)
	}
	if want := "sudo -n systemctl restart 'nginx.service'"; cmd != want {
		t.Fatalf("command = %q, want %q", cmd, want)
	}
	cmd, err = systemdActionCommand("root", "start", "nginx.service")
	if err != nil {
		t.Fatal(err)
	}
	if want := "systemctl start 'nginx.service'"; cmd != want {
		t.Fatalf("command = %q, want %q", cmd, want)
	}
	if _, err := systemdActionCommand("root", "start", "nginx; rm -rf /"); err == nil {
		t.Fatal("expected invalid unit name error")
	}
	if _, err := systemdActionCommand("root", "reload", "nginx.service"); err == nil {
		t.Fatal("expected unsupported action error")
	}
}
