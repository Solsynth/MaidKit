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

type maidcafeDaemonRequest struct {
	Method string
	Path   string
	Query  string
	Body   string
	Auth   string
	Sig    string
}

type maidcafeFakeDaemon struct {
	mu            sync.Mutex
	requests      []maidcafeDaemonRequest
	logs          bool
	status        bool
	conts         []string
	composes      []string
	metric        string
	history       []map[string]any
	metricHistory []map[string]any
}

func (d *maidcafeFakeDaemon) record(r *http.Request) (maidcafeDaemonRequest, []byte) {
	data, _ := io.ReadAll(r.Body)
	req := maidcafeDaemonRequest{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(data),
		Auth: r.Header.Get("Authorization"), Sig: r.Header.Get("X-MaidCafe-Signature"),
	}
	d.mu.Lock()
	d.requests = append(d.requests, req)
	d.mu.Unlock()
	return req, data
}

func (d *maidcafeFakeDaemon) count(method, path string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, req := range d.requests {
		if req.Method == method && req.Path == path {
			n++
		}
	}
	return n
}

func (d *maidcafeFakeDaemon) lastWhere(method, path string) (maidcafeDaemonRequest, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.requests) - 1; i >= 0; i-- {
		if d.requests[i].Method == method && d.requests[i].Path == path {
			return d.requests[i], true
		}
	}
	return maidcafeDaemonRequest{}, false
}

func newMaidcafeFakeDaemon(t *testing.T) (*maidcafeFakeDaemon, *httptest.Server) {
	t.Helper()
	fake := &maidcafeFakeDaemon{metric: "1m"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, data := fake.record(r)
		w.Header().Set("Content-Type", "application/json")
		writeJSON := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			writeJSON(map[string]any{
				"mode": "daemon", "id": "d-1", "version": "1.0.0", "status": "ok",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/health":
			writeJSON(map[string]any{
				"score": 92, "status": "ok",
				"checks": []any{
					map[string]any{"name": "cpu", "status": "ok", "score": 100, "value": 12.5, "unit": "%", "detail": "cpu load normal"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/config":
			fake.mu.Lock()
			view := map[string]any{
				"id": "d-view", "version": "1.0.0",
				"logs_upload_enabled": fake.logs, "status_upload_enabled": fake.status,
				"managed_containers": fake.conts, "managed_composes": fake.composes,
				"metrics_interval": fake.metric,
			}
			fake.mu.Unlock()
			writeJSON(map[string]any{"config": view})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/config":
			var patch map[string]any
			_ = json.Unmarshal(data, &patch)
			fake.mu.Lock()
			if v, ok := patch["logsUploadEnabled"].(bool); ok {
				fake.logs = v
			}
			if v, ok := patch["statusUploadEnabled"].(bool); ok {
				fake.status = v
			}
			if v, ok := patch["metricsInterval"].(string); ok {
				fake.metric = v
			}
			if list, ok := patch["managedContainers"].([]any); ok {
				fake.conts = nil
				for _, item := range list {
					if s, ok := item.(string); ok {
						fake.conts = append(fake.conts, s)
					}
				}
			}
			if list, ok := patch["managedComposes"].([]any); ok {
				fake.composes = nil
				for _, item := range list {
					if s, ok := item.(string); ok {
						fake.composes = append(fake.composes, s)
					}
				}
			}
			fake.mu.Unlock()
			writeJSON(map[string]any{"ok": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/alarms":
			writeJSON(map[string]any{"alarms": []any{
				map[string]any{"kind": "cpu_percent", "threshold": 90, "cooldown_seconds": 300},
				map[string]any{"kind": "container_down", "target": "web", "cooldown_seconds": 120},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/actions":
			writeJSON(map[string]any{"actions": []any{
				map[string]any{
					"name": "backup", "display_name": "Backup", "description": "Back up application data",
					"params": []any{map[string]any{"name": "target", "type": "string"}},
				},
			}})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/actions/"):
			if req.Auth != "Bearer ops-secret" || req.Sig == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeJSON(map[string]any{
				"ok": true, "exit_code": 0, "stdout": "backup complete\n", "stderr": "",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/file-roots":
			writeJSON(map[string]any{"roots": []any{
				map[string]any{"path": "/srv/app"},
				map[string]any{"path": "/etc/nginx", "privileged": true, "profile": "nginx"},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/files/list":
			if r.URL.Query().Get("path") != "/srv/app" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeJSON(map[string]any{"entries": []any{
				map[string]any{"name": "logs", "path": "/srv/app/logs", "is_dir": true},
				map[string]any{"name": "app.yml", "path": "/srv/app/app.yml", "size": 128, "modified": "2027-01-01T00:00:00Z"},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/metrics/history":
			fake.mu.Lock()
			points := append([]map[string]any(nil), fake.metricHistory...)
			fake.mu.Unlock()
			writeJSON(map[string]any{"points": points})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/notifications/test":
			if req.Auth != "Bearer ops-secret" || req.Sig == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/audit":
			fake.mu.Lock()
			entries := append([]map[string]any(nil), fake.history...)
			fake.mu.Unlock()
			writeJSON(map[string]any{"entries": entries})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/audit":
			fake.mu.Lock()
			fake.history = nil
			fake.mu.Unlock()
			writeJSON(map[string]any{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	fake.mu.Lock()
	fake.history = []map[string]any{
		{"id": "a1", "action": "backup", "actor": "alice", "ok": true, "time": "2027-01-01T10:00:00Z", "output": "done"},
		{"id": "a2", "action": "deploy", "actor": "bob", "ok": false, "error": "denied", "exit_code": 1},
	}
	fake.mu.Unlock()
	return fake, server
}

func TestDetailMaidCafeTabDaemonViews(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1500)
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
	application.metricFor(srv.ID).info.Set(&serverInfo{
		FromDaemon: true, SourceLabel: "HTTPS", DaemonURL: server.URL, DaemonVer: "1.0.0",
		Stats: &serverStats{},
	})
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		return "", fmt.Errorf("unexpected SSH command in daemon test: %s", cmd)
	}
	ms := maidcafeStateFor(st)
	tt.Frame()

	if err := tt.Click("MaidCafe"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("MaidCafe daemon") && tt.HasText("HTTPS") && tt.HasText("cpu load normal")
	}, "MaidCafe overview and health checks")

	// Connectivity report.
	if err := tt.Click("Check connectivity"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Direct route") && tt.HasText("Reachability · ok") && tt.HasText("Exposure: Loopback")
	}, "connectivity report")

	// Config: daemon view load and change-only signed PATCH.
	if err := tt.Click("Config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Identity & cloud") && ms.cfgLoaded.Peek() }, "config view from daemon")
	if got := ms.cfgText["id"].Peek(); got != "d-view" {
		t.Fatalf("config id signal = %q", got)
	}
	ms.cfgText["metricsInterval"].Set("2m")
	tt.Frame()
	if err := tt.Click("Save config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		req, ok := fake.lastWhere(http.MethodPatch, "/api/v1/config")
		return ok && req.Body == `{"metricsInterval":"2m"}` && req.Auth == "Bearer "+secret &&
			req.Sig == maidcafe.Signature(secret, []byte(req.Body))
	}, "config API patch")

	// Uploads: signed PATCH when the daemon is connected.
	if err := tt.Click("Uploads"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Managed cloud uploads") && ms.upBaseline.Loaded }, "uploads view")
	ms.upLogs.Set(true)
	ms.upContainers.Set("web, db")
	tt.Frame()
	if err := tt.Click("Save uploads"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		req, ok := fake.lastWhere(http.MethodPatch, "/api/v1/config")
		if !ok {
			return false
		}
		var body map[string]any
		if json.Unmarshal([]byte(req.Body), &body) != nil {
			return false
		}
		list, _ := body["managedContainers"].([]any)
		return body["logsUploadEnabled"] == true && len(list) == 2 &&
			req.Auth == "Bearer "+secret && req.Sig == maidcafe.Signature(secret, []byte(req.Body))
	}, "uploads patch request")
	waitFor(t, tt, func() bool { return fake.count(http.MethodGet, "/api/v1/config") >= 3 }, "uploads reload after save")

	// Alarms from the daemon endpoint.
	if err := tt.Click("Alarms"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("CPU usage") && tt.HasText("90% threshold") && tt.HasText("Container down") && tt.HasText("target web")
	}, "alarms list")

	// Actions: run with parameters, confirm dialog and captured output.
	if err := tt.Click("Actions"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Back up application data") && tt.HasText("Run Backup") }, "actions list")
	if err := tt.Click("Run Backup"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Parameters (JSON)") }, "action run dialog")
	ms.actParams.Set(`{"target":"db"}`)
	tt.Frame()
	if err := tt.Click("Run action"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		req, ok := fake.lastWhere(http.MethodPost, "/api/v1/actions/backup")
		return ok && req.Body == `{"target":"db"}` && req.Auth == "Bearer "+secret &&
			req.Sig == maidcafe.Signature(secret, []byte(req.Body))
	}, "action invocation request")
	waitFor(t, tt, func() bool {
		return tt.HasText("Action backup completed") && tt.HasText("backup complete")
	}, "action result output")

	// Files: roots and listing.
	if err := tt.Click("Files"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("/srv/app") && tt.HasText("Browse /srv/app") }, "file roots")
	if err := tt.Click("Browse /srv/app"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("app.yml") && tt.HasText("logs") && fake.count(http.MethodGet, "/api/v1/files/list") >= 1
	}, "file list")

	// Audit: list then clear with confirm.
	if err := tt.Click("Audit"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("backup") && tt.HasText("alice") && tt.HasText("denied") }, "audit entries")
	if err := tt.Click("Clear audit log"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Clear audit log?") }, "clear audit confirm")
	if err := tt.Click("Clear audit"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.count(http.MethodDelete, "/api/v1/audit") == 1 }, "clear audit request")
	waitFor(t, tt, func() bool { return tt.HasText("No audit entries") }, "audit reload after clear")
	noUntracked(t, tt)
}

func TestDetailMaidCafeTabSSHFallbacksAndInstall(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1500)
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
	installedManaged := true
	var targetMu sync.Mutex
	var resolvedTarget string
	oldFetchArtifact := fetchMaidCafeArtifact
	fetchMaidCafeArtifact = func(ctx context.Context, apiBase, productID, channel, platform, architecture string) (*maidcafe.DistributionArtifact, error) {
		targetMu.Lock()
		resolvedTarget = platform + "/" + architecture
		targetMu.Unlock()
		return &maidcafe.DistributionArtifact{
			DownloadURL: "https://dist.example/maidcafe-daemon.tar",
			Version:     "v2.0.0",
		}, nil
	}
	defer func() { fetchMaidCafeArtifact = oldFetchArtifact }()
	baseConfig := `[daemon]
id = "maidkit-1"
listen = "127.0.0.1:8747"
metricsSecret = "old-secret"
logsUploadEnabled = false
statusUploadEnabled = false
managedContainers = []
managedComposes = []
`
	var mu sync.Mutex
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "useradd --system --home /var/lib/maidcafe"):
			return detailTestCapture("install ok", 0), nil
		case strings.Contains(cmd, "systemctl is-active --quiet maidcafe-daemon"):
			if !installedManaged {
				return detailTestCapture("", 0), nil
			}
			return detailTestCapture("path:/usr/local/bin/maidcafe-daemon\nmanaged\nservice:maidcafe-daemon(active)\n", 0), nil
		case strings.Contains(cmd, "MAIDKIT_OS=%s"):
			return detailTestCapture("MAIDKIT_OS=Linux\nMAIDKIT_ARCH=x86_64\n", 0), nil
		case strings.Contains(cmd, "managed_marker=/etc/maidcafe/maidkit-managed"):
			return detailTestCapture("uninstall ok", 0), nil
		case strings.Contains(cmd, "/usr/local/bin/maidcafe-daemon") && strings.Contains(cmd, "maidcafe-daemon.tar"):
			return detailTestCapture("update ok", 0), nil
		case strings.Contains(cmd, "CONFIG=/etc/maidcafe/config.toml"):
			return detailTestCapture("", 0), nil
		case strings.Contains(cmd, "/etc/maidcafe/alarms/*.toml"):
			return detailTestCapture("###FILE:/etc/maidcafe/alarms/cpu_percent.toml###\nkind = \"cpu_percent\"\nthreshold = 85\ncooldownSeconds = 300\n", 0), nil
		case strings.Contains(cmd, "###MAIDKIT-ROOTS###"):
			return detailTestCapture("[daemon.files]\nroots = [\"/srv/app\"]\n\n###MAIDKIT-ROOTS###\n/opt\n", 0), nil
		case strings.Contains(cmd, "base64 -d") && strings.Contains(cmd, "/etc/maidcafe/config.toml"):
			return detailTestCapture("config written", 0), nil
		case strings.Contains(cmd, "cat /etc/maidcafe/config.toml"):
			return baseConfig, nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
	tt.Frame()

	if err := tt.Click("MaidCafe"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Installation & updates") }, "overview install card")
	if tt.HasText("Artifact URL") {
		t.Fatal("install card must not ask for an artifact URL")
	}

	// Connectivity with no endpoint configured reports skipped, not failed.
	if err := tt.Click("Check connectivity"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("No direct MaidCafe endpoint is configured") && tt.HasText("Route · skipped")
	}, "unconfigured connectivity report")

	// Detect before install: managed marker => update flow afterwards.
	if err := tt.Click("Detect install"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Detected: MaidKit-managed installation")
	}, "install detect result")
	if got := ms.detect.Peek(); got == nil || !got.Managed || len(got.Paths) != 1 {
		t.Fatalf("detect signal = %+v", got)
	}

	// The artifact URL is preset from the distribution lookup and the managed
	// installation is auto-detected, so Install / Update runs the binary update
	// without any user input.
	if err := tt.Click("Install / Update"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Update completed") && tt.HasText("update ok")
	}, "update result")
	targetMu.Lock()
	target := resolvedTarget
	targetMu.Unlock()
	if target != "linux/amd64" {
		t.Fatalf("artifact target = %q, want linux/amd64", target)
	}
	// Clearing detect and switching the host to an unmanaged state exercises
	// the full install script path; the install still auto-detects first.
	mu.Lock()
	installedManaged = false
	mu.Unlock()
	ms.detect.Set(nil)
	tt.Frame()
	if err := tt.Click("Install / Update"); err != nil {
		t.Fatal(err)
	}
	updateCmd := ""
	waitFor(t, tt, func() bool {
		return calls.countContaining("install -o root -g maidcafe -m 0660") >= 1 &&
			calls.countContaining("systemctl enable maidcafe-daemon") >= 1 &&
			calls.countContaining("maidkit-managed") >= 1
	}, "full install script")
	for _, cmd := range calls.snapshot() {
		if strings.Contains(cmd, "useradd --system") && strings.Contains(cmd, "systemctl enable maidcafe-daemon") {
			updateCmd = cmd
		}
	}
	if updateCmd == "" {
		t.Fatal("install command not captured")
	}
	if strings.Contains(updateCmd, "https://dist.example/maidcafe-daemon.tar") {
		t.Fatalf("raw artifact URL leaked into command")
	}
	if got := ms.detect.Peek(); got == nil || got.Managed {
		t.Fatalf("auto-detect signal = %+v, want unmanaged", got)
	}

	// Uninstall requires confirm and runs the guarded cleanup script.
	if err := tt.Click("Uninstall"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Uninstall MaidCafe?") }, "uninstall confirm")
	if err := tt.Click("Uninstall"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Uninstall completed") && tt.HasText("uninstall ok") &&
			calls.countContaining("Refusing to remove an installation") >= 1 &&
			calls.countContaining("rm -rf /etc/maidcafe") >= 1
	}, "uninstall script and result")

	// Config over SSH: cat + patch script, then raw editor validation/save.
	if err := tt.Click("Config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Identity & cloud") && ms.cfgLoaded.Peek() }, "config SSH load")
	if got := ms.cfgSource.Peek(); got != "SSH" {
		t.Fatalf("config source = %q", got)
	}
	ms.cfgText["metricsSecret"].Set("new-secret")
	tt.Frame()
	if err := tt.Click("Save config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d") >= 1 &&
			calls.countContaining("systemctl restart maidcafe-daemon") >= 1 &&
			calls.countContaining("cat /etc/maidcafe/config.toml") >= 2
	}, "structured config SSH save and reload")

	if err := tt.Click("Edit raw TOML"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("config.toml") && tt.HasText("Save raw config") }, "raw editor")
	ms.cfgRawText.Set("[daemon\nid = \"broken\"")
	tt.Frame()
	beforeRaw := calls.countContaining("base64 -d")
	if err := tt.Click("Save raw config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("invalid table header") }, "raw validation error")
	if calls.countContaining("base64 -d") != beforeRaw {
		t.Fatal("invalid raw config must not run a write script")
	}
	ms.cfgRawText.Set("[daemon]\nid = \"raw-2\"\n")
	tt.Frame()
	if err := tt.Click("Save raw config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d") > beforeRaw && tt.HasText("Raw configuration saved")
	}, "raw config save")
	if err := tt.Click("Back to structured editor"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Save config") }, "back to structured editor")

	// Uploads over SSH: BuildUploadsPatchScript with root prefix and reload.
	if err := tt.Click("Uploads"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Managed cloud uploads") && ms.upBaseline.Loaded }, "uploads SSH load")
	ms.upLogs.Set(true)
	ms.upContainers.Set("web")
	tt.Frame()
	if err := tt.Click("Save uploads"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("CONFIG=/etc/maidcafe/config.toml") >= 1 &&
			calls.countContaining("systemctl reload maidcafe-daemon") >= 1 &&
			calls.countContaining("sudo -n sh -c") >= 1 &&
			tt.HasText("Upload settings saved")
	}, "uploads SSH patch script")
	waitFor(t, tt, func() bool { return calls.countContaining("cat /etc/maidcafe/config.toml") >= 4 }, "uploads reload after SSH save")

	// Alarms endpoint absent: falls back to the SSH fragment listing.
	if err := tt.Click("Alarms"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("CPU usage") && tt.HasText("85% threshold") && tt.HasText("SSH")
	}, "alarms SSH fallback")

	// Files endpoint absent: falls back to SSH roots.
	if err := tt.Click("Files"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("/srv/app") && tt.HasText("SSH") }, "files SSH roots")
	if err := tt.Click("Browse /srv/app"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("File listing needs a connected MaidCafe daemon.") }, "file browse without daemon")

	// Actions and audit need a connected daemon.
	if err := tt.Click("Actions"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Connect to the MaidCafe daemon to list actions.") }, "actions daemon hint")
	if err := tt.Click("Audit"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Connect to the MaidCafe daemon to read the audit log.") }, "audit daemon hint")
	noUntracked(t, tt)
}
