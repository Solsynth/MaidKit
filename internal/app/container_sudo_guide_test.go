package app

import (
	"context"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

const composeSudoRefusal = `Bad state: sudo -n probe failed for the compose tool: project "storefront" lives in podman in root's store, and the compose tool must run as root; grant it (for example ` + "`maidcafe ALL=(root) NOPASSWD: /usr/bin/podman compose -p storefront *`" + ` in a file under /etc/sudoers.d/)`

const runtimeSudoRefusal = `sudo -n docker pull nginx:1.25 failed: permission denied; grant it (for example ` + "`daemon ALL=(root) NOPASSWD: /usr/bin/docker pull nginx:1.25`" + ` in a file under /etc/sudoers.d/)`

func TestParseContainerSudoGrant(t *testing.T) {
	grant, ok := parseContainerSudoGrant(composeSudoRefusal)
	if !ok {
		t.Fatal("expected compose refusal to parse")
	}
	if grant.Kind != containerSudoGrantComposeTool || grant.ExampleAccount != "maidcafe" ||
		grant.RunAs != "root" || grant.Commands != "/usr/bin/podman compose -p storefront *" {
		t.Fatalf("grant = %+v", grant)
	}
	if grant.Project != "storefront" || grant.Store != "podman in root's store" {
		t.Fatalf("grant context = %+v", grant)
	}
	if strings.HasPrefix(grant.Message, "Bad state:") {
		t.Fatalf("message should strip the Dart prefix: %q", grant.Message)
	}
	if got := grant.ruleFor("deploy"); got != "deploy ALL=(root) NOPASSWD: /usr/bin/podman compose -p storefront *" {
		t.Fatalf("rule = %q", got)
	}

	runtime, ok := parseContainerSudoGrant(runtimeSudoRefusal)
	if !ok || runtime.Kind != containerSudoGrantRuntimeBinary || runtime.ExampleAccount != "daemon" || runtime.Project != "" {
		t.Fatalf("runtime grant = %+v ok=%v", runtime, ok)
	}
	if _, ok := parseContainerSudoGrant("plain permission denied"); ok {
		t.Fatal("plain error should not parse as a grant")
	}
	if _, ok := parseContainerSudoGrant("sudo -n failed without the example"); ok {
		t.Fatal("missing example should not parse")
	}
	if got := withoutDartPrefix("ArgumentError: bad"); got != "bad" {
		t.Fatalf("withoutDartPrefix = %q", got)
	}
}

func TestBuildContainerSudoGrantScript(t *testing.T) {
	grant, _ := parseContainerSudoGrant(runtimeSudoRefusal)
	script := buildContainerSudoGrantScript(grant, "daemon", containerSudoersFile)
	for _, want := range []string{
		"set -eu",
		"file='/etc/sudoers.d/maidcafe-containers'",
		"command -v visudo",
		"mktemp \"${TMPDIR:-/tmp}/maidkit-containers.XXXXXX\"",
		"trap 'rm -f \"$tmp\"' EXIT",
		"grep -qxF -e 'daemon ALL=(root) NOPASSWD: /usr/bin/docker pull nginx:1.25' \"$tmp\"",
		"visudo -cf \"$tmp\"",
		"install -o root -g root -m 0440 \"$tmp\" \"$file\"",
		"Installed the rule in $file",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("sudo grant script missing %q:\n%s", want, script)
		}
	}
	command := containerSudoGrantCommand(grant, "daemon", containerSudoersFile)
	if !strings.HasPrefix(command, "sudo sh -s <<'EOF'\n") || !strings.HasSuffix(command, "EOF\n") {
		t.Fatalf("grant command = %q", command)
	}
	if !strings.Contains(command, script) {
		t.Fatal("grant command should embed the install script")
	}
}

func TestContainerProcessAccountProbe(t *testing.T) {
	script, err := containerProcessAccountScript(maidCafeDaemonProcess)
	if err != nil || !strings.Contains(script, "ps -eo pid=,comm=") || !strings.Contains(script, "'maidcafe-daemon'") {
		t.Fatalf("account script = %q err=%v", script, err)
	}
	if _, err := containerProcessAccountScript("bad;name"); err == nil {
		t.Fatal("expected invalid process name to fail")
	}
	if got := parseContainerAccountOutput("noise\nroot\n"); got != "root" {
		t.Fatalf("account = %q", got)
	}
	if got := parseContainerAccountOutput("not an account"); got != "" {
		t.Fatalf("invalid account = %q", got)
	}
	if got := parseContainerAccountOutput("deploy\nroot\n"); got != "root" {
		t.Fatalf("last account = %q", got)
	}
}

func TestReportContainerFailureOpensGuideAndFailureDialogs(t *testing.T) {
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
		if strings.Contains(cmd, "ps -eo pid=,comm=") {
			return "deploy\n", nil
		}
		if strings.Contains(cmd, "visudo") {
			return "Installed the rule in /etc/sudoers.d/maidcafe-containers\n", nil
		}
		return "", nil
	}
	guide := containerSudoGuideFor(st)

	// A sudo refusal opens the guide and probes the daemon's account.
	retried := 0
	application.reportContainerFailure(srv, st, "Update stack failed", containerError(runtimeSudoRefusal), func() { retried++ })
	tt.Frame()
	waitFor(t, tt, func() bool { return guide.open.Peek() && !guide.probing.Peek() }, "sudo guide open and probed")
	if guide.account.Peek() != "deploy" {
		t.Fatalf("probed account = %q", guide.account.Peek())
	}
	if !tt.HasText("daemon ALL=(root) NOPASSWD: /usr/bin/docker pull nginx:1.25") {
		t.Fatalf("guide missing rule: %q", tt.Texts())
	}
	if !tt.HasText("Install sudo rule") {
		t.Fatalf("guide missing install action: %q", tt.Texts())
	}
	if err := tt.Click("Install sudo rule"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return calls.countContaining("visudo -cf") == 1 && !guide.open.Peek() }, "sudo rule install")
	if calls.countContaining("sudo -n sh -c") != 1 {
		t.Fatalf("install should run through the privileged path: %v", calls.snapshot())
	}
	if calls.countContaining("deploy ALL=(root) NOPASSWD: /usr/bin/docker pull nginx:1.25") != 1 {
		t.Fatalf("install script should name the probed account: %v", calls.snapshot())
	}
	if retried != 1 {
		t.Fatalf("retry calls = %d", retried)
	}

	// A long non-sudo failure opens the readable failure dialog.
	long := strings.Repeat("compose failed because the project exists in two stores. ", 6)
	application.reportContainerFailure(srv, st, "Compose failed", containerError(long), nil)
	tt.Frame()
	waitFor(t, tt, func() bool { return guide.open.Peek() && guide.grant.Peek() == nil }, "failure dialog")
	if !tt.HasText(strings.TrimSpace(long)) {
		t.Fatalf("failure dialog missing message: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// A short failure stays a notice.
	application.reportContainerFailure(srv, st, "Stop web failed", containerError("permission denied"), nil)
	tt.Frame()
	if guide.open.Peek() {
		t.Fatal("short failure should not open the dialog")
	}
	noUntracked(t, tt)
}
