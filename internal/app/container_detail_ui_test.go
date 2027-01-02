package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func newContainerDetailDaemon(t *testing.T) (*httptest.Server, *containerFakeDaemon) {
	t.Helper()
	fake := &containerFakeDaemon{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := fake.record(r)
		w.Header().Set("Content-Type", "application/json")
		writeJSON := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case req.Method == "GET" && req.Path == "/health":
			writeJSON(map[string]any{"version": "test"})
		case req.Method == "GET" && req.Path == "/api/v1/containers":
			writeJSON(map[string]any{"runtimes": []any{
				map[string]any{
					"runtime": "docker", "available": true, "store": "own",
					"containers": []any{
						map[string]any{"id": "web123", "name": "web", "image": "nginx:1.25", "state": "running", "status": "Up 3 hours", "compose_project": "storefront"},
						map[string]any{"id": "worker1", "name": "worker", "image": "busybox", "state": "exited", "status": "Exited (0)"},
					},
				},
			}})
		case req.Method == "GET" && req.Path == "/api/v1/compose/stacks":
			writeJSON(map[string]any{
				"stacks": []any{map[string]any{
					"project": "storefront", "directory": "/opt/stacks/web",
					"files": []any{"compose.yaml"}, "services": []any{"web"}, "running": 1, "total": 1,
					"containers": []any{map[string]any{"id": "web123", "name": "web", "image": "nginx:1.25", "state": "running", "runtime": "docker"}},
				}},
				"scan": map[string]any{"roots": []any{"/opt"}, "depth": 3, "max_files": 400},
			})
		case req.Method == "GET" && req.Path == "/api/v1/updates":
			writeJSON(map[string]any{"interval_seconds": 60, "containers": []any{
				map[string]any{"container": "web123", "name": "web", "runtime": "docker", "image": "nginx:1.25", "outdated": true},
			}})
		case req.Method == "GET" && req.Path == "/api/v1/containers/web123/inspect":
			writeJSON(map[string]any{"inspect": map[string]any{
				"Id": "web123", "Name": "/web", "Created": "2026-01-01T00:00:00Z",
				"State": map[string]any{"Status": "running", "ExitCode": float64(0), "StartedAt": "2026-01-01T00:01:00Z"},
				"Config": map[string]any{
					"Image":  "nginx:1.25",
					"Env":    []any{"PATH=/usr/bin", "APP_ENV=production"},
					"Cmd":    []any{"nginx", "-g", "daemon off;"},
					"Labels": map[string]any{"tier": "edge"},
				},
				"HostConfig": map[string]any{
					"RestartPolicy": map[string]any{"Name": "unless-stopped"},
					"NetworkMode":   "webnet",
					"Binds":         []any{"/data:/data"},
					"PortBindings": map[string]any{
						"80/tcp": []any{map[string]any{"HostIp": "0.0.0.0", "HostPort": "8080"}},
					},
				},
				"NetworkSettings": map[string]any{"Networks": map[string]any{"webnet": map[string]any{}}},
				"Mounts":          []any{map[string]any{"Source": "/data", "Destination": "/data"}},
			}})
		case req.Method == "GET" && req.Path == "/api/v1/containers/web123/stats":
			writeJSON(map[string]any{
				"container": "web123", "name": "web", "cpu_percent": 2.5,
				"memory_usage_bytes": float64(1048576), "memory_limit_bytes": float64(1073741824),
				"network_input_bytes": float64(1024), "network_output_bytes": float64(2048),
				"block_input_bytes": float64(0), "block_output_bytes": float64(512), "pids": float64(5),
			})
		case req.Method == "GET" && req.Path == "/api/v1/containers/web123/logs":
			if r.URL.Query().Get("source") != "captured" || r.URL.Query().Get("lines") != "300" {
				http.Error(w, `{"error":"bad query"}`, http.StatusBadRequest)
				return
			}
			writeJSON(map[string]any{"lines": []any{
				map[string]any{"ts": "2026-01-01T00:00:00Z", "line": "listening on :80"},
				map[string]any{"line": "second line"},
			}})
		case req.Method == "GET" && req.Path == "/api/v1/containers/web123/update-check":
			writeJSON(map[string]any{"container": map[string]any{"container": "web123", "name": "web", "outdated": false}})
		case req.Method == "POST" && req.Path == "/api/v1/containers/web123/stop",
			req.Method == "POST" && req.Path == "/api/v1/containers/web123/restart",
			req.Method == "POST" && req.Path == "/api/v1/containers/web123/pull",
			req.Method == "POST" && req.Path == "/api/v1/containers/web123/update":
			writeJSON(map[string]any{"ok": true, "exit_code": 0})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	return server, fake
}

func TestContainerDetailViewActionsLogsAndExec(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	server, fake := newContainerDetailDaemon(t)
	defer server.Close()
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	m := application.metricFor(srv.ID)
	client, err := maidcafe.OpenDirect(context.Background(), server.URL, "secret")
	if err != nil {
		t.Fatalf("OpenDirect: %v", err)
	}
	defer client.Close()
	m.setDaemon(client)
	defer m.setDaemon(nil)
	calls := &detailCalls{}
	st.exec = func(ctx context.Context, srv model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "nginx -s reload"):
			return detailTestCapture("reloaded\n", 0), nil
		case strings.Contains(cmd, "docker rm -f") && strings.Contains(cmd, "web123"):
			return detailTestCapture("", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
	db := containerStateFor(st)

	tt.Resize(1900, 1500)
	tt.Frame()
	if err := tt.Click("Containers"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("web") && tt.HasText("Update available") }, "containers loaded")

	// Drill into the container detail.
	if err := tt.Click("Open web"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Overview") && tt.HasText("2.5%") && tt.HasText("listening on :80") && tt.HasText("1.0 MB / 1.0 GB")
	}, "container detail loaded")
	for _, want := range []string{"unless-stopped", "webnet", "8080:80", "APP_ENV=production"} {
		if !tt.HasText(want) {
			t.Errorf("container detail missing %q: %q", want, tt.Texts())
		}
	}
	if !tt.HasText("Update available") || !tt.HasText("Logs") || !tt.HasText("Re-run command") {
		t.Fatalf("detail tabs/badge missing: %q", tt.Texts())
	}

	// Re-run command tab shows the reconstructed command; Details shows raw inspect.
	if err := tt.Click("Re-run command"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("docker run -d --name web --restart unless-stopped") }, "rerun command")
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("/data:/data") && tt.HasText("Raw JSON") }, "inspect details")
	if err := tt.Click("Logs"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("listening on :80") }, "logs tab")

	waitIdle := func() {
		waitFor(t, tt, func() bool {
			view := db.detail.Peek()
			if view == nil || view.Container == nil {
				return true
			}
			return !view.Container.loading.Peek() && view.Container.busy.Peek() == ""
		}, "container detail idle")
	}

	// Stop from the detail: confirm dialog then signed POST.
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Stop web?") }, "detail stop confirm")
	if err := tt.Click("Stop container"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.count("POST", "/api/v1/containers/web123/stop") == 1 }, "detail stop request")
	waitIdle()
	if req, ok := fake.last("POST", "/api/v1/containers/web123/stop"); !ok || req.Signature == "" || req.Body["force"] != false {
		t.Fatalf("detail stop request = %+v", req)
	}

	// Update check from the detail updates the badge.
	if err := tt.Click("Check update"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.count("GET", "/api/v1/containers/web123/update-check") == 1 }, "detail update check")
	waitIdle()
	waitFor(t, tt, func() bool { return !tt.HasText("Update available") }, "update badge cleared")

	// Pull image from the detail.
	if err := tt.Click("Pull image"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.count("POST", "/api/v1/containers/web123/pull") == 1 }, "detail pull")
	waitIdle()

	// Update from the detail: confirm then POST.
	if err := tt.Click("Update"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Update web?") }, "detail update confirm")
	if err := tt.Click("Update container"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.count("POST", "/api/v1/containers/web123/update") == 1 }, "detail update request")
	waitIdle()

	// Exec dialog: quick command, non-interactive run captures output.
	if err := tt.Click("Exec"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Container command") && tt.HasText("Quick commands") }, "exec dialog")
	view := db.detail.Peek()
	ds := view.Container
	ds.execCommand.Set("nginx -s reload")
	ds.execInteractive.Set(false)
	tt.Frame()
	if err := tt.Click("Run"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("nginx -s reload") == 1 && calls.countContaining("docker exec") == 1
	}, "non-interactive exec")
	waitIdle()
	waitFor(t, tt, func() bool { return tt.HasText("reloaded") }, "exec output captured")

	// Attach dialog opens without a command field.
	if err := tt.Click("Attach"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Attach opens an interactive terminal") }, "attach dialog")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Recreate: confirm includes the reconstructed command, then stop/rm/run over SSH.
	if err := tt.Click("Recreate"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Recreate web?") && tt.HasText("Stop and remove web")
	}, "recreate confirm")
	if err := tt.Click("Recreate container"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("docker rm -f") == 1 && db.detail.Peek() == nil
	}, "recreate command and return to list")
	recreate := ""
	for _, cmd := range calls.snapshot() {
		if strings.Contains(cmd, "docker rm -f") {
			recreate = cmd
		}
	}
	for _, want := range []string{"docker stop", "web123", "docker run -d --name web", "--restart unless-stopped", "-p 8080:80", "-v /data:/data", "-e APP_ENV=production"} {
		if !strings.Contains(recreate, want) {
			t.Errorf("recreate command missing %q: %s", want, recreate)
		}
	}
	if strings.Contains(recreate, "PATH=") {
		t.Errorf("recreate command should skip PATH: %s", recreate)
	}

	// Back button returns to the list.
	waitFor(t, tt, func() bool { return tt.HasText("Containers") && tt.HasText("storefront") }, "list restored")
	if err := tt.Click("Open web"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Overview") }, "detail reopened")
	if err := tt.Click("Back to containers"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return db.detail.Peek() == nil && tt.HasText("Compose stacks") }, "back to list")
	noUntracked(t, tt)
}

var _ = time.Second
