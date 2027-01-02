package app

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func decodedMaidcafePayloads(cmds []string) []string {
	pattern := regexp.MustCompile(`[A-Za-z0-9+/=]{16,}`)
	seen := map[string]bool{}
	var out []string
	for _, cmd := range cmds {
		for _, token := range pattern.FindAllString(cmd, -1) {
			raw, err := base64.StdEncoding.DecodeString(token)
			if err != nil || len(raw) == 0 || !utf8.Valid(raw) {
				continue
			}
			text := string(raw)
			if seen[text] {
				continue
			}
			seen[text] = true
			out = append(out, text)
		}
	}
	return out
}

func hasDecodedMaidcafePayload(cmds []string, substr string) bool {
	for _, text := range decodedMaidcafePayloads(cmds) {
		if strings.Contains(text, substr) {
			return true
		}
	}
	return false
}

func maidcafeConfigReadFixture(fullConfig, fragment, scriptBody string) string {
	return "[daemon]\nid = \"d-1\"\n" +
		"\n" + maidcafe.ConfigFullMarker + "\n" + hex.EncodeToString([]byte(fullConfig)) + "\n" +
		maidcafe.ConfigActionConfigsMarker + "\n###FILE:deploy.toml###\n" + hex.EncodeToString([]byte(fragment)) + "\n" +
		maidcafe.ConfigAlarmConfigsMarker + "\n" +
		maidcafe.ConfigActionScriptsMarker + "\n###FILE:deploy.sh###\n" + hex.EncodeToString([]byte(scriptBody)) + "\n"
}

func TestDetailMaidCafeOverviewHistoryAndUpdateCheck(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 2300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	fake, server := newMaidcafeFakeDaemon(t)
	defer server.Close()
	fake.mu.Lock()
	fake.metricHistory = []map[string]any{
		{"timestamp": "2027-01-01T10:00:00Z", "cpu_percent": 12.5, "memory_used_percent": 40.0, "load1": 0.5, "cpu_count": 4},
		{"timestamp": "2027-01-01T10:01:00Z", "cpu_percent": 25.0, "memory_used_percent": 50.0, "load1": 1.0, "cpu_count": 4},
	}
	fake.mu.Unlock()
	const secret = "ops-secret"
	client, err := maidcafe.OpenDirect(context.Background(), server.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	oldFetch := fetchMaidCafeArtifact
	var artifactVersion string
	fetchMaidCafeArtifact = func(ctx context.Context, apiBase, productID, channel, platform, architecture string) (*maidcafe.DistributionArtifact, error) {
		if platform != "linux" || architecture != "amd64" {
			return nil, fmt.Errorf("unexpected target %s/%s", platform, architecture)
		}
		return &maidcafe.DistributionArtifact{DownloadURL: "https://dist.example/maidcafe.tar", Version: artifactVersion}, nil
	}
	defer func() { fetchMaidCafeArtifact = oldFetch }()

	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	application.metricFor(srv.ID).setDaemon(client)
	application.metricFor(srv.ID).info.Set(&serverInfo{
		FromDaemon: true, SourceLabel: "HTTPS", DaemonURL: server.URL, DaemonVer: "1.0.0", Stats: &serverStats{},
	})
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		if strings.Contains(cmd, "MAIDKIT_OS=%s") {
			return detailTestCapture("MAIDKIT_OS=Linux\nMAIDKIT_ARCH=x86_64\n", 0), nil
		}
		return "", fmt.Errorf("unexpected SSH command: %s", cmd)
	}
	ms := maidcafeStateFor(st)
	tt.Frame()
	if err := tt.Click("MaidCafe"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("MaidCafe daemon") && tt.HasText("Metrics history") &&
			tt.HasText("CPU 25.0%") && tt.HasText("Memory 50.0%") && tt.HasText("Load 1.00")
	}, "overview metrics history chart")
	waitFor(t, tt, func() bool { return fake.count(http.MethodGet, "/api/v1/metrics/history") >= 1 }, "metrics history request")

	if err := tt.Click("Memory 50.0%"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !ms.histMemory.Peek() }, "memory series toggled off")
	if err := tt.Click("Memory 50.0%"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return ms.histMemory.Peek() }, "memory series toggled on")

	artifactVersion = "v9.9.9"
	if err := tt.Click("Check for update"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return ms.updateLatest.Peek() == "v9.9.9" &&
			tt.HasText("Update available: v9.9.9 (current 1.0.0)")
	}, "update availability message")

	artifactVersion = "1.0.0"
	if err := tt.Click("Check for update"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return ms.updateLatest.Peek() == "" && tt.HasText("MaidCafe is up to date (1.0.0).")
	}, "up to date message")
	noUntracked(t, tt)
}

func TestDetailMaidCafeConfigParityLogsAndSecretRotation(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 2300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	ms := maidcafeStateFor(st)
	calls := &detailCalls{}
	const oldSecret = "old-secret"
	baseConfig := `[daemon]
id = "maidkit-1"
listen = "127.0.0.1:8747"
metricsSecret = "old-secret"
metricsRetentionDays = 14
logsUploadInterval = "45s"
logsUploadBatchLines = 250
logsUploadMinLevel = "warn"
cloudGrpcUrl = "grpc://cloud.example"
cloudGrpcTls = false

[daemon.terminal]
cwd = "/srv"
env = ["A=1"]

[daemon.files]
enabled = true

[daemon.priv]
helper = "/usr/local/libexec/maidkit-priv"
`
	var mu sync.Mutex
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "journalctl -u"):
			return detailTestCapture("Jan 01 10:00:00 host maidcafe-daemon[1]: ready\n", 0), nil
		case strings.Contains(cmd, "cat /etc/maidcafe/config.toml"):
			return baseConfig, nil
		case strings.Contains(cmd, "base64 -d") && strings.Contains(cmd, "/etc/maidcafe/config.toml"):
			return detailTestCapture("config written", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
	tt.Frame()
	if err := tt.Click("MaidCafe"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return ms.cfgLoaded.Peek() && tt.HasText("Log uploads") }, "config SSH load")

	checks := map[string]string{
		"metricsRetentionDays": "14",
		"logsUploadInterval":   "45s",
		"logsUploadBatchLines": "250",
		"logsUploadMinLevel":   "warn",
		"cloudGrpcUrl":         "grpc://cloud.example",
		"terminalCwd":          "/srv",
		"terminalEnv":          "A=1",
	}
	for key, want := range checks {
		if got := ms.cfgText[key].Peek(); got != want {
			t.Fatalf("cfg %s = %q, want %q", key, got, want)
		}
	}
	if ms.cfgBool["cloudGrpcTls"].Peek() {
		t.Fatal("cloudGrpcTls should be false from SSH config")
	}

	ms.cfgText["metricsRetentionDays"].Set("21")
	ms.cfgText["logsUploadMinLevel"].Set("debug")
	tt.Frame()
	beforeWrites := calls.countContaining("base64 -d")
	if err := tt.Click("Save config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d") > beforeWrites && !ms.cfgSaving.Peek() &&
			!ms.cfgLoading.Peek()
	}, "structured config save")
	snapshot := calls.snapshot()
	if !hasDecodedMaidcafePayload(snapshot, "metricsRetentionDays = 21") ||
		!hasDecodedMaidcafePayload(snapshot, `logsUploadMinLevel = "debug"`) ||
		!hasDecodedMaidcafePayload(snapshot, "cloudGrpcTls = false") {
		t.Fatalf("saved config missing parity fields; payloads:\n%v", decodedMaidcafePayloads(snapshot))
	}

	if err := tt.Click("Rotate API secret"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Rotate API secret?") }, "rotate secret confirm")
	beforeRotate := calls.countContaining("base64 -d")
	if err := tt.Click("Rotate secret"); err != nil {
		t.Fatal(err)
	}
	var newSecret string
	waitFor(t, tt, func() bool {
		updated, err := application.store.ServerByID(application.ctx, srv.ID)
		if err != nil {
			return false
		}
		secret, err := application.store.MaidCafeMetricsSecretFor(application.ctx, updated)
		if err != nil || secret == "" || secret == oldSecret {
			return false
		}
		newSecret = secret
		return !ms.rotateBusy.Peek()
	}, "rotated secret stored")
	if got := ms.cfgText["metricsSecret"].Peek(); got != newSecret {
		t.Fatalf("cfg metricsSecret = %q, want %q", got, newSecret)
	}
	if calls.countContaining("base64 -d") <= beforeRotate {
		t.Fatal("rotation did not write the config")
	}
	snapshot = calls.snapshot()
	if !hasDecodedMaidcafePayload(snapshot, `metricsSecret = "`+newSecret+`"`) {
		t.Fatalf("rotated config missing new secret; payloads:\n%v", decodedMaidcafePayloads(snapshot))
	}
	if !strings.Contains(strings.Join(snapshot, "\n"), "systemctl restart maidcafe-daemon") {
		t.Fatal("rotation did not restart the daemon")
	}

	if err := tt.Click("Logs"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Daemon logs") && tt.HasText("maidcafe-daemon[1]: ready") &&
			calls.countContaining("journalctl -u") >= 1 &&
			calls.countContaining("maidcafe-daemon.service") >= 1
	}, "daemon logs view")
	noUntracked(t, tt)
}

func TestDetailMaidCafeAlarmAuthoring(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 2300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	ms := maidcafeStateFor(st)
	calls := &detailCalls{}
	var mu sync.Mutex
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "base64 -d") && strings.Contains(cmd, "/etc/maidcafe/alarms"):
			return detailTestCapture("", 0), nil
		case strings.Contains(cmd, "###FILE:"):
			return detailTestCapture("###FILE:/etc/maidcafe/alarms/cpu_percent.toml###\nkind = \"cpu_percent\"\nthreshold = 85\ncooldownSeconds = 300\n", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
	tt.Frame()
	if err := tt.Click("MaidCafe"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Alarms"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("CPU usage") && tt.HasText("85% threshold") && tt.HasText("Add alarm")
	}, "alarms SSH load")

	if err := tt.Click("Edit alarm"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Save alarm") && ms.alarmDialogThreshold.Peek() == "85" }, "alarm editor populated")
	ms.alarmDialogThreshold.Set("92")
	tt.Frame()
	if err := tt.Click("Save alarm"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		alarms := ms.alarms.Peek()
		return len(alarms) == 1 && alarms[0].Threshold == 92 && !ms.alarmDialogOpen.Peek()
	}, "edited alarm applied")

	if err := tt.Click("Add alarm"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Save alarm") }, "add alarm dialog")
	ms.alarmDialogKind.Set("memory_used_percent")
	ms.alarmDialogThreshold.Set("75")
	ms.alarmDialogCooldown.Set("2")
	tt.Frame()
	if err := tt.Click("Save alarm"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		alarms := ms.alarms.Peek()
		return len(alarms) == 2 && alarms[1].Kind == "memory_used_percent" &&
			alarms[1].Threshold == 75 && alarms[1].CooldownSeconds == 120
	}, "added memory alarm")

	if err := tt.Click("Delete alarm"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		alarms := ms.alarms.Peek()
		return len(alarms) == 1 && alarms[0].Kind == "memory_used_percent"
	}, "deleted first alarm")

	before := calls.countContaining("base64 -d")
	if err := tt.Click("Save alarms"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d") > before && !ms.alarmSaving.Peek() &&
			ms.alarmError.Peek() == ""
	}, "alarm save script")
	snapshot := calls.snapshot()
	joined := strings.Join(snapshot, "\n")
	if !strings.Contains(joined, "/etc/maidcafe/alarms/memory_used_percent.toml") ||
		!strings.Contains(joined, "systemctl reload maidcafe-daemon") {
		t.Fatalf("alarm save script missing destination or reload:\n%s", joined)
	}
	if !hasDecodedMaidcafePayload(snapshot, `kind = "memory_used_percent"`) ||
		!hasDecodedMaidcafePayload(snapshot, "threshold = 75.00") ||
		!hasDecodedMaidcafePayload(snapshot, "cooldownSeconds = 120") {
		t.Fatalf("alarm fragment payload missing; payloads:\n%v", decodedMaidcafePayloads(snapshot))
	}
	waitFor(t, tt, func() bool {
		for _, notice := range application.notices.Peek() {
			if notice.Message == "Alarms saved" {
				return true
			}
		}
		return false
	}, "alarm saved notice")
	noUntracked(t, tt)
}

func TestDetailMaidCafeActionAuthoringAndNotification(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 2300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	fake, server := newMaidcafeFakeDaemon(t)
	defer server.Close()
	const secret = "ops-secret"
	client, err := maidcafe.OpenDirect(context.Background(), server.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	application.metricFor(srv.ID).setDaemon(client)
	application.metricFor(srv.ID).info.Set(&serverInfo{FromDaemon: true, SourceLabel: "HTTPS", DaemonURL: server.URL, DaemonVer: "1.0.0", Stats: &serverStats{}})
	ms := maidcafeStateFor(st)
	calls := &detailCalls{}
	fullConfig := "[daemon]\nid = \"d-1\"\n"
	fragment := "name = \"deploy\"\ncommand = \"/etc/maidcafe/actions/deploy.sh\"\nscript = true\nenabled = true\n"
	scriptBody := "#!/bin/sh\necho deploy\n"
	readFixture := maidcafeConfigReadFixture(fullConfig, fragment, scriptBody)
	var mu sync.Mutex
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, maidcafe.ConfigFullMarker):
			return detailTestCapture(readFixture, 0), nil
		case strings.Contains(cmd, "base64 -d") && strings.Contains(cmd, "/etc/maidcafe/actions"):
			return detailTestCapture("", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
	tt.Frame()
	if err := tt.Click("MaidCafe"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Actions"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Action definitions") && tt.HasText("Back up application data") &&
			tt.HasText("Run Backup") && tt.HasText("deploy") && len(ms.actDefs.Peek()) == 1
	}, "actions and definitions load")
	if def := ms.actDefs.Peek()[0]; def.Name != "deploy" || def.Script != scriptBody {
		t.Fatalf("loaded action def = %+v", def)
	}

	// Author a new action through the dialog.
	if err := tt.Click("Add action"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Action script") && tt.HasText("Save action") }, "action authoring dialog")
	ms.actDefName.Set("restart-web")
	ms.actDefDisplayName.Set("Restart web")
	ms.actDefScript.Set("echo {{ target }}")
	ms.actDefCwd.Set("/srv/web")
	ms.actDefUser.Set("deploy")
	ms.actDefTimeout.Set("30s")
	ms.actDefEnv.Set("APP_ENV=prod\nEXTRA=1")
	ms.actDefNotifyOK.Set(true)
	tt.Frame()
	if err := tt.Click("Save action"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		defs := ms.actDefs.Peek()
		if len(defs) != 2 || ms.actDefDialogOpen.Peek() {
			return false
		}
		return defs[1].Name == "restart-web" && defs[1].Environment["APP_ENV"] == "prod" &&
			defs[1].Environment["EXTRA"] == "1" && defs[1].ScriptTimeout == "30s" &&
			defs[1].NotifyOnSuccess
	}, "added action definition")
	waitFor(t, tt, func() bool {
		return tt.HasText("Restart web (restart-web)") && tt.HasText("Variables: {{ target }}")
	}, "action definition row")

	// Edit the first (deploy) definition.
	if err := tt.Click("Edit action"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return ms.actDefName.Peek() == "deploy" && tt.HasText("Save action") }, "action edit dialog")
	ms.actDefDisplayName.Set("Deploy app")
	tt.Frame()
	if err := tt.Click("Save action"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		defs := ms.actDefs.Peek()
		return len(defs) == 2 && defs[0].DisplayName == "Deploy app"
	}, "edited action definition")

	// Remove the deploy action and save the remaining definitions.
	if err := tt.Click("Remove action"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		defs := ms.actDefs.Peek()
		return len(defs) == 1 && defs[0].Name == "restart-web"
	}, "removed action definition")

	before := calls.countContaining("base64 -d")
	if err := tt.Click("Save actions"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d") > before && !ms.actDefSaving.Peek() &&
			ms.actDefsError.Peek() == ""
	}, "save action definitions")
	snapshot := calls.snapshot()
	joined := strings.Join(snapshot, "\n")
	if !strings.Contains(joined, "/etc/maidcafe/actions/restart-web.sh") ||
		!strings.Contains(joined, "/etc/sudoers.d/maidcafe-actions") ||
		!strings.Contains(joined, "systemctl reload maidcafe-daemon") {
		t.Fatalf("action save script missing deployment pieces:\n%s", joined)
	}
	if !hasDecodedMaidcafePayload(snapshot, "#!/bin/sh\necho {{ target }}") ||
		!hasDecodedMaidcafePayload(snapshot, `command = "/etc/maidcafe/actions/restart-web.sh"`) ||
		!hasDecodedMaidcafePayload(snapshot, `displayName = "Restart web"`) ||
		!hasDecodedMaidcafePayload(snapshot, `env = ["APP_ENV=prod", "EXTRA=1"]`) ||
		!hasDecodedMaidcafePayload(snapshot, "notifyOnSuccess = true") {
		t.Fatalf("action deployment payload missing; payloads:\n%v", decodedMaidcafePayloads(snapshot))
	}
	if hasDecodedMaidcafePayload(snapshot, `name = "deploy"`) {
		t.Fatal("removed action was still deployed")
	}

	if err := tt.Click("Send test notification"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return fake.count(http.MethodPost, "/api/v1/notifications/test") >= 1 && !ms.actTestBusy.Peek()
	}, "test notification request")
	waitFor(t, tt, func() bool {
		for _, notice := range application.notices.Peek() {
			if notice.Message == "Test notification sent" {
				return true
			}
		}
		return false
	}, "test notification notice")
	noUntracked(t, tt)
}

func TestDetailMaidCafeFileRootsAuthoring(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 2300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	ms := maidcafeStateFor(st)
	calls := &detailCalls{}
	baseConfig := `[daemon]
id = "maidkit-1"
listen = "127.0.0.1:8747"
metricsSecret = "api-secret"

[daemon.files]
enabled = true
allowWrite = true
`
	var mu sync.Mutex
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "###MAIDKIT-ROOTS###"):
			return detailTestCapture("[daemon.files]\nroots = [\"/srv/app\"]\n\n###MAIDKIT-ROOTS###\n/opt\n", 0), nil
		case strings.Contains(cmd, "cat /etc/maidcafe/config.toml"):
			return baseConfig, nil
		case strings.Contains(cmd, "base64 -d") && strings.Contains(cmd, "/etc/maidcafe/config.toml"):
			return detailTestCapture("config written", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
	tt.Frame()
	if err := tt.Click("MaidCafe"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Files"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("/srv/app") && tt.HasText("Add root") && len(ms.fileRoots.Peek()) == 1
	}, "file roots SSH load")

	if err := tt.Click("Add root"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Save root") && tt.HasText("Privileged root") }, "root dialog")
	ms.rootPath.Set("/etc/nginx")
	ms.rootPrivileged.Set(true)
	ms.rootProfile.Set("nginx")
	tt.Frame()
	if err := tt.Click("Save root"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		roots := ms.fileRoots.Peek()
		return len(roots) == 2 && roots[1].Path == "/etc/nginx" && roots[1].Privileged &&
			roots[1].Profile == "nginx" && !ms.rootDialogOpen.Peek()
	}, "added privileged root")

	// Edit the first root, then remove it so only the privileged root remains.
	if err := tt.Click("Edit root"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return ms.rootPath.Peek() == "/srv/app" && tt.HasText("Save root") }, "edit root dialog")
	ms.rootPath.Set("/srv/app2")
	tt.Frame()
	if err := tt.Click("Save root"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		roots := ms.fileRoots.Peek()
		return len(roots) == 2 && roots[0].Path == "/srv/app2"
	}, "edited root")
	if err := tt.Click("Remove root"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		roots := ms.fileRoots.Peek()
		return len(roots) == 1 && roots[0].Path == "/etc/nginx"
	}, "removed root")

	before := calls.countContaining("base64 -d")
	if err := tt.Click("Save roots"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d") > before && !ms.rootSaving.Peek() &&
			ms.filesError.Peek() == "" &&
			maidcafe.FileRootsEqual(ms.fileRoots.Peek(), ms.fileRootsBaseline)
	}, "save file roots")
	snapshot := calls.snapshot()
	if !hasDecodedMaidcafePayload(snapshot, `path = "/etc/nginx"`) ||
		!hasDecodedMaidcafePayload(snapshot, `profile = "nginx"`) ||
		!hasDecodedMaidcafePayload(snapshot, `privileged = true`) ||
		!hasDecodedMaidcafePayload(snapshot, `modes = ["0644", "0640"]`) {
		t.Fatalf("file roots config missing payload; payloads:\n%v", decodedMaidcafePayloads(snapshot))
	}
	if !hasDecodedMaidcafePayload(snapshot, `[[fs.roots]]`) {
		t.Fatalf("privileged helper profile missing; payloads:\n%v", decodedMaidcafePayloads(snapshot))
	}
	if got := ms.cfgText["filesRoots"].Peek(); !strings.Contains(got, "/etc/nginx | privileged | nginx") {
		t.Fatalf("config filesRoots field = %q", got)
	}
	waitFor(t, tt, func() bool {
		for _, notice := range application.notices.Peek() {
			if notice.Message == "File roots saved" {
				return true
			}
		}
		return false
	}, "file roots saved notice")
	noUntracked(t, tt)
}
