package maidcafe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func TestFileRootsParsingAndPatchRoundTrip(t *testing.T) {
	config := `# operator comment
[daemon]
id = "host-1"
unknownKey = "keep"
listen = "127.0.0.1:8747"

[daemon.files]
enabled = true
secret = "file-secret"
maxReadBytes = 2048
futureFilesKey = 7

[[daemon.files.roots]]
path = "/etc/nginx"
privileged = true
profile = "nginx"
modes = [
  "0644",
  "0640",
]

[[daemon.files.roots]]
path = "/srv/app"

[daemon.terminal]
enabled = false
futureTerminalKey = "keep-terminal"

[daemon.agent]
user = "deploy"
futureAgentKey = "keep-agent"

[daemon.futureSection]
value = "keep-section"
`
	roots := ParseFileRoots(config)
	if len(roots) != 2 {
		t.Fatalf("roots = %+v", roots)
	}
	if roots[0].Path != "/etc/nginx" || !roots[0].Privileged || roots[0].Profile != "nginx" || len(roots[0].Modes) != 2 {
		t.Fatalf("privileged root = %+v", roots[0])
	}
	if roots[1].Path != "/srv/app" || roots[1].Privileged {
		t.Fatalf("plain root = %+v", roots[1])
	}
	if bad := (FileRoot{Path: "relative", Privileged: true, Profile: "p", Modes: []string{"0644"}}); bad.Valid() {
		t.Fatal("relative root should be invalid")
	}
	if bad := (FileRoot{Path: "/srv", Privileged: true, Profile: "BAD NAME", Modes: []string{"0644"}}); bad.Valid() {
		t.Fatal("invalid profile should be rejected")
	}
	if bad := (FileRoot{Path: "/srv", Privileged: true, Profile: "ok", Modes: []string{"0777"}}); bad.Valid() {
		t.Fatal("invalid mode should be rejected")
	}

	legacy := ParseFileRoots("[daemon.files]\nroots = [\"/srv\", \"/etc/maidcafe\"]\n")
	if len(legacy) != 2 || legacy[0].Path != "/srv" || legacy[1].Path != "/etc/maidcafe" {
		t.Fatalf("legacy roots = %+v", legacy)
	}

	cfg := ParseDaemonConfig(config)
	if len(cfg.FilesRoots) != 2 {
		t.Fatalf("configured roots = %+v", cfg.FilesRoots)
	}
	cfg.ID = "host-updated"
	cfg.MetricsInterval = "5m"
	cfg.ModulesEnabled = []string{"metrics", "agent"}
	cfg.ModulesDisabled = []string{"terminal"}
	cfg.TerminalEnabled = true
	cfg.TerminalOrigins = []string{"https://app.example"}
	cfg.FilesAllowWrite = false
	cfg.FilesMaxRead = 4096
	cfg.FilesRoots = []FileRoot{
		{Path: "/srv/app", Modes: []string{"0644", "0640"}},
		{Path: "/etc/nginx", Privileged: true, Profile: "nginx", Modes: []string{"0644", "0640"}},
	}
	cfg.AgentEnabled = true
	cfg.AgentSecret = "bridge-secret"
	cfg.PrivSystemd = true
	patched := PatchDaemonConfigText(config, cfg)
	for _, want := range []string{
		`id = "host-updated"`, `metricsInterval = "5m"`, `unknownKey = "keep"`,
		`# operator comment`, `futureFilesKey = 7`, `futureTerminalKey = "keep-terminal"`,
		`futureAgentKey = "keep-agent"`, `[daemon.futureSection]`, `value = "keep-section"`,
		`maxReadBytes = 4096`, `allowWrite = false`, `path = "/srv/app"`,
		`profile = "nginx"`, `privileged = true`, `futureFilesKey = 7`,
	} {
		if !strings.Contains(patched, want) {
			t.Errorf("patched config missing %q:\n%s", want, patched)
		}
	}
	if strings.Contains(patched, "roots = [") {
		t.Errorf("bare roots line must not be written beside root tables:\n%s", patched)
	}
	reparsed := ParseDaemonConfig(patched)
	if reparsed.ID != "host-updated" || reparsed.MetricsInterval != "5m" || reparsed.FilesMaxRead != 4096 {
		t.Fatalf("reparsed = %+v", reparsed)
	}
	if len(reparsed.FilesRoots) != 2 || !reparsed.FilesRoots[1].Privileged || reparsed.FilesRoots[1].Profile != "nginx" {
		t.Fatalf("reparsed roots = %+v", reparsed.FilesRoots)
	}
	if len(reparsed.ModulesEnabled) != 2 || !reparsed.TerminalEnabled || !reparsed.AgentEnabled || !reparsed.PrivSystemd {
		t.Fatalf("reparsed tables = %+v", reparsed)
	}
}

func TestReplaceFileRootsRemovesLegacyBareRoots(t *testing.T) {
	legacy := `[daemon.files]
enabled = true
secret = "keep"
roots = [
  "/legacy",
  "/old",
]

[daemon.terminal]
enabled = false
`
	patched := ReplaceFileRoots(legacy, []FileRoot{{Path: "/srv/app"}})
	if strings.Contains(patched, "/legacy") || strings.Contains(patched, "/old") || strings.Contains(patched, "roots = [") {
		t.Fatalf("legacy roots survived:\n%s", patched)
	}
	if !strings.Contains(patched, `secret = "keep"`) || !strings.Contains(patched, "[daemon.terminal]") {
		t.Fatalf("unrelated content dropped:\n%s", patched)
	}
	roots := ParseFileRoots(patched)
	if len(roots) != 1 || roots[0].Path != "/srv/app" {
		t.Fatalf("roots = %+v\n%s", roots, patched)
	}
}

func TestConfigOnlyAPIDiff(t *testing.T) {
	base := DefaultDaemonConfig()
	base.ID = "d-1"
	if patch, only := ConfigOnlyAPIDiff(base, base); !only || len(patch) != 0 {
		t.Fatalf("identical diff = %+v only=%v", patch, only)
	}
	apiEdit := base
	apiEdit.StatusUploadEnabled = true
	apiEdit.MetricsInterval = "2m"
	apiEdit.ManagedContainers = []string{"web"}
	patch, only := ConfigOnlyAPIDiff(base, apiEdit)
	if !only {
		t.Fatalf("expected API-only diff: %+v", patch)
	}
	if len(patch) != 3 {
		t.Fatalf("patch not change-only: %+v", patch)
	}
	if patch["statusUploadEnabled"] != true || patch["metricsInterval"] != "2m" {
		t.Fatalf("patch values = %+v", patch)
	}
	if _, ok := patch["managedContainers"].([]string); !ok {
		t.Fatalf("managedContainers type = %T", patch["managedContainers"])
	}
	nonAPI := base
	nonAPI.TerminalEnabled = true
	if _, only := ConfigOnlyAPIDiff(base, nonAPI); only {
		t.Fatal("terminal change must not be API-only")
	}
	nonAPI = base
	nonAPI.FilesRoots = []FileRoot{{Path: "/srv"}}
	if _, only := ConfigOnlyAPIDiff(base, nonAPI); only {
		t.Fatal("file root change must not be API-only")
	}
}

func TestRawConfigValidation(t *testing.T) {
	valid := `# comment
[daemon]
id = "host-1"
listen = "127.0.0.1:8747"
runtimes = [
  "node",
  "python",
]
[daemon.terminal]
enabled = true
`
	if err := ValidateRawConfig(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for _, bad := range []string{
		"[daemon\nid = \"broken\"",
		"[daemon]\nid = \"unterminated",
		"[daemon]\nid = nope",
		"[daemon]\nruntimes = [\"node\"\n",
		"[daemon]\n= \"value\"",
	} {
		if err := ValidateRawConfig(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
	huge := strings.Repeat("# padding\n", (MaxRawConfigBytes/10)+2)
	if err := ValidateRawConfig(huge); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatalf("expected 1 MiB cap error, got %v", err)
	}
}

func decodeBase64Inline(t *testing.T, script string) string {
	t.Helper()
	match := regexp.MustCompile(`printf '%s' '([A-Za-z0-9+/=]+)' \| base64 -d`).FindStringSubmatch(script)
	if match == nil {
		t.Fatalf("no embedded base64 payload in script:\n%s", script)
	}
	data, err := base64.StdEncoding.DecodeString(match[1])
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConfigWriteScripts(t *testing.T) {
	raw := BuildRawConfigWriteScript("[daemon]\nid = \"x\"\n", false, true)
	if !strings.Contains(raw, "/etc/maidcafe/config.toml") || !strings.Contains(raw, "install -o root -g maidcafe -m 0660") {
		t.Fatalf("raw script missing config install:\n%s", raw)
	}
	if !strings.Contains(raw, "systemctl reload maidcafe-daemon 2>/dev/null || systemctl restart maidcafe-daemon") {
		t.Fatalf("raw script missing reload:\n%s", raw)
	}
	if strings.Contains(raw, "/dev/stdin") {
		t.Fatal("raw script must not pipe install from /dev/stdin")
	}
	if decoded := decodeBase64Inline(t, raw); decoded != "[daemon]\nid = \"x\"\n" {
		t.Fatalf("raw payload = %q", decoded)
	}
	stdio := BuildRawConfigWriteScript("[daemon]\n", true, true)
	if !strings.Contains(stdio, "/etc/maidcafe/config.stdio.toml") || strings.Contains(stdio, "systemctl reload") {
		t.Fatalf("stdio raw script = %s", stdio)
	}

	base := "[daemon]\nid = \"old\"\nunknown = \"keep\"\n"
	cfg := ParseDaemonConfig(base)
	cfg.ID = "new"
	cfg.Port = 9000
	script, patched, err := BuildStructuredConfigWriteScript(base, cfg, false, true)
	if err != nil {
		t.Fatalf("structured script: %v", err)
	}
	if !strings.Contains(patched, `id = "new"`) || !strings.Contains(patched, `unknown = "keep"`) || !strings.Contains(patched, `listen = "127.0.0.1:9000"`) {
		t.Fatalf("patched = %s", patched)
	}
	if decoded := decodeBase64Inline(t, script); decoded != patched {
		t.Fatalf("script payload mismatch:\n%s\nvs\n%s", decoded, patched)
	}
	cfg.Port = 80
	if _, _, err := BuildStructuredConfigWriteScript(base, cfg, false, true); err == nil {
		t.Fatal("expected invalid port error")
	}
}

func TestParseConfigViewAndUploadsSettings(t *testing.T) {
	raw := map[string]any{
		"config": map[string]any{
			"id":                    "d-view",
			"version":               "1.2.3",
			"listen_host":           "0.0.0.0",
			"port":                  9123,
			"metrics_interval":      "2m",
			"processes_limit":       80,
			"logs_upload_enabled":   true,
			"status_upload_enabled": true,
			"managed_containers":    []any{"web", "db"},
			"managed_composes":      []any{"app"},
			"max_body_bytes":        4096,
			"terminal": map[string]any{
				"enabled":         true,
				"secret":          "term",
				"allowed_origins": []any{"https://app.example"},
			},
			"files": map[string]any{
				"enabled":        true,
				"allow_write":    true,
				"max_read_bytes": 2048,
			},
		},
	}
	cfg := ParseConfigView(raw)
	if cfg.ID != "d-view" || cfg.Version != "1.2.3" || cfg.ListenHost != "0.0.0.0" || cfg.Port != 9123 {
		t.Fatalf("view identity = %+v", cfg)
	}
	if cfg.MetricsInterval != "2m" || cfg.ProcessesLimit != 80 || cfg.MaxBodyBytes != 4096 {
		t.Fatalf("view limits = %+v", cfg)
	}
	if !cfg.TerminalEnabled || cfg.TerminalSecret != "term" || len(cfg.TerminalOrigins) != 1 {
		t.Fatalf("view terminal = %+v", cfg)
	}
	if !cfg.FilesEnabled || !cfg.FilesAllowWrite || cfg.FilesMaxRead != 2048 {
		t.Fatalf("view files = %+v", cfg)
	}
	settings, ok := ParseUploadSettingsView(raw)
	if !ok || !settings.LogsUploadEnabled || !settings.StatusUploadEnabled ||
		len(settings.ManagedContainers) != 2 || len(settings.ManagedComposes) != 1 {
		t.Fatalf("upload settings = %+v ok=%v", settings, ok)
	}
	next := settings
	next.StatusUploadEnabled = false
	next.ManagedComposes = []string{"app", "other"}
	patch := UploadSettingsChangedPatch(settings, next)
	if len(patch) != 2 || patch["statusUploadEnabled"] != false {
		t.Fatalf("changed patch = %+v", patch)
	}
	if _, ok := patch["logsUploadEnabled"]; ok {
		t.Fatalf("unchanged key in patch: %+v", patch)
	}
	full := UploadSettingsPatch(next)
	if len(full) != 4 {
		t.Fatalf("full patch = %+v", full)
	}
}

func TestDaemonConfigClientEndpointsAndSigning(t *testing.T) {
	const secret = "cfg-secret"
	var mu sync.Mutex
	var requests []struct {
		method, path, body, auth, sig string
	}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, struct{ method, path, body, auth, sig string }{
			r.Method, r.URL.RequestURI(), string(body), r.Header.Get("Authorization"), r.Header.Get("X-MaidCafe-Signature"),
		})
		mu.Unlock()
		switch {
		case r.URL.Path == "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "version": "1.0.0"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/config":
			_ = json.NewEncoder(w).Encode(map[string]any{"config": map[string]any{
				"logs_upload_enabled": false, "managed_containers": []any{"web"},
			}})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/config":
			if r.Header.Get("Authorization") != "Bearer "+secret {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer daemon.Close()

	client, err := OpenDirect(context.Background(), daemon.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	view, err := client.ConfigView(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings, ok := ParseUploadSettingsView(view)
	if !ok || settings.LogsUploadEnabled || len(settings.ManagedContainers) != 1 {
		t.Fatalf("view settings = %+v ok=%v", settings, ok)
	}
	if _, err := client.PatchConfig(context.Background(), map[string]any{}); err != nil {
		t.Fatal(err)
	}
	before := len(requests)
	patch := map[string]any{"statusUploadEnabled": true, "managedComposes": []string{"app"}}
	if _, err := client.PatchConfig(context.Background(), patch); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != before+1 {
		t.Fatalf("empty patch sent a request or patch missing: %d requests", len(requests))
	}
	last := requests[len(requests)-1]
	if last.method != http.MethodPatch || last.path != "/api/v1/config" {
		t.Fatalf("request = %+v", last)
	}
	if last.auth != "Bearer "+secret {
		t.Fatalf("auth = %q", last.auth)
	}
	if last.sig != Signature(secret, []byte(last.body)) {
		t.Fatalf("signature = %q body=%q", last.sig, last.body)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(last.body), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["statusUploadEnabled"] != true || len(decoded) != 2 {
		t.Fatalf("patch body = %s", last.body)
	}
}

func TestAlarmActionFilesAuditClientEndpoints(t *testing.T) {
	const secret = "ops-secret"
	var mu sync.Mutex
	var requests []string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		mu.Unlock()
		switch {
		case r.URL.Path == "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/alarms":
			_ = json.NewEncoder(w).Encode(map[string]any{"alarms": []any{
				map[string]any{"kind": "cpu_percent", "threshold": 90, "cooldown_seconds": 300},
				map[string]any{"kind": "container_down", "target": "web"},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/actions":
			_ = json.NewEncoder(w).Encode(map[string]any{"actions": []any{
				map[string]any{
					"name": "backup", "display_name": "Backup", "description": "Back up data",
					"params": []any{map[string]any{"name": "target", "type": "string", "required": true}},
				},
			}})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/actions/"):
			if r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("X-MaidCafe-Signature") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true, "exit_code": 0, "stdout": "backup complete\n", "stderr": "",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/file-roots":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/files/roots":
			_ = json.NewEncoder(w).Encode(map[string]any{"roots": []any{
				map[string]any{"path": "/srv/app"},
				map[string]any{"path": "/etc/nginx", "privileged": true, "profile": "nginx", "modes": []any{"0644", "0640"}},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/files/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"entries": []any{
				map[string]any{"name": "logs", "path": "/srv/app/logs", "is_dir": true},
				map[string]any{"name": "app.yml", "path": "/srv/app/app.yml", "size": 128, "modified": "2027-01-01T00:00:00Z"},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/audit":
			_ = json.NewEncoder(w).Encode(map[string]any{"entries": []any{
				map[string]any{"id": "a1", "action": "backup", "actor": "alice", "ok": true, "time": "2027-01-01T10:00:00Z", "output": "done"},
				map[string]any{"id": "a2", "kind": "webhook", "ok": false, "error": "denied", "exit_code": 1},
			}})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/audit":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer daemon.Close()
	client, err := OpenDirect(context.Background(), daemon.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	alarms, err := client.Alarms(context.Background())
	if err != nil || len(alarms) != 2 || alarms[0].Kind != "cpu_percent" || alarms[0].Threshold != 90 || alarms[1].Target != "web" {
		t.Fatalf("alarms = %+v err=%v", alarms, err)
	}
	actions, err := client.Actions(context.Background())
	if err != nil || len(actions) != 1 || actions[0].Name != "backup" || actions[0].DisplayName != "Backup" || len(actions[0].Params) != 1 {
		t.Fatalf("actions = %+v err=%v", actions, err)
	}
	res, err := client.InvokeAction(context.Background(), "backup", map[string]any{"target": "db"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Stdout != "backup complete" || !strings.Contains(res.CombinedOutput(), "backup complete") {
		t.Fatalf("result = %+v", res)
	}
	roots, err := client.FileRoots(context.Background())
	if err != nil || len(roots) != 2 || roots[1].Path != "/etc/nginx" || !roots[1].Privileged || roots[1].Profile != "nginx" {
		t.Fatalf("roots = %+v err=%v", roots, err)
	}
	entries, err := client.ListFiles(context.Background(), "/srv/app")
	if err != nil || len(entries) != 2 || !entries[0].IsDir || entries[1].Size != 128 {
		t.Fatalf("entries = %+v err=%v", entries, err)
	}
	audit, err := client.Audit(context.Background(), 50)
	if err != nil || len(audit) != 2 {
		t.Fatalf("audit = %+v err=%v", audit, err)
	}
	if audit[0].Action != "backup" || audit[0].Actor != "alice" || !audit[0].Success || audit[0].Time.IsZero() {
		t.Fatalf("audit[0] = %+v", audit[0])
	}
	if audit[1].Action != "webhook" || audit[1].Success || audit[1].ExitCode != 1 {
		t.Fatalf("audit[1] = %+v", audit[1])
	}
	if err := client.ClearAudit(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(requests, "\n")
	for _, want := range []string{
		`POST /api/v1/actions/backup {"target":"db"}`,
		`GET /api/v1/files/list?path=%2Fsrv%2Fapp `,
		`GET /api/v1/audit?limit=50 `,
		`DELETE /api/v1/audit `,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("requests missing %q:\n%s", want, joined)
		}
	}
}

func TestAlarmFragmentsParsing(t *testing.T) {
	out := "###FILE:/etc/maidcafe/alarms/cpu_percent.toml###\n" +
		"kind = \"cpu_percent\"\nthreshold = 90\ncooldownSeconds = 600\nmessage = \"CPU hot\"\n" +
		"###FILE:/etc/maidcafe/alarms/container_down.toml###\n" +
		"kind = \"container_down\"\ntarget = \"web\"\ncooldownSeconds = 120\n"
	alarms := ParseAlarmFragmentsOutput(out)
	if len(alarms) != 2 {
		t.Fatalf("alarms = %+v", alarms)
	}
	if alarms[0].Kind != "cpu_percent" || alarms[0].Threshold != 90 || alarms[0].CooldownSeconds != 600 || alarms[0].Name != "cpu_percent" {
		t.Fatalf("alarm[0] = %+v", alarms[0])
	}
	if alarms[1].Kind != "container_down" || alarms[1].Target != "web" || alarms[1].Name != "container_down" {
		t.Fatalf("alarm[1] = %+v", alarms[1])
	}
	if got := ParseAlarmFragmentsOutput(""); len(got) != 0 {
		t.Fatalf("empty = %+v", got)
	}
	fallbackRoots := ParseFileRootsFallbackOutput("[daemon.files]\nroots = [\"/srv\"]\n\n###MAIDKIT-ROOTS###\n/opt\n")
	if len(fallbackRoots) != 1 || fallbackRoots[0].Path != "/srv" {
		t.Fatalf("fallback roots from config = %+v", fallbackRoots)
	}
	fallbackDirs := ParseFileRootsFallbackOutput("###MAIDKIT-ROOTS###\n/srv\n/opt\n")
	if len(fallbackDirs) != 2 || fallbackDirs[1].Path != "/opt" {
		t.Fatalf("fallback dirs = %+v", fallbackDirs)
	}
}
