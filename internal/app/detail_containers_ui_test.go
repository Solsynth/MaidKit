package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/settings"
)

type containerDaemonRequest struct {
	Method    string
	Path      string
	Query     string
	Body      map[string]any
	Signature string
}

type containerFakeDaemon struct {
	mu       sync.Mutex
	requests []containerDaemonRequest
}

func (d *containerFakeDaemon) record(r *http.Request) containerDaemonRequest {
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	if len(data) > 0 {
		_ = json.Unmarshal(data, &body)
	}
	req := containerDaemonRequest{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery,
		Body: body, Signature: r.Header.Get("X-MaidCafe-Signature"),
	}
	d.mu.Lock()
	d.requests = append(d.requests, req)
	d.mu.Unlock()
	return req
}

func (d *containerFakeDaemon) count(method, path string) int {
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

func (d *containerFakeDaemon) last(method, path string) (containerDaemonRequest, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.requests) - 1; i >= 0; i-- {
		if d.requests[i].Method == method && d.requests[i].Path == path {
			return d.requests[i], true
		}
	}
	return containerDaemonRequest{}, false
}

func TestDetailContainersTabDaemon(t *testing.T) {
	oldInterval := containerTaskPollInterval
	containerTaskPollInterval = 5 * time.Millisecond
	defer func() { containerTaskPollInterval = oldInterval }()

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
						map[string]any{"id": "web123", "name": "web", "image": "nginx:1.25", "state": "running", "status": "Up 3 hours"},
						map[string]any{"id": "worker1", "name": "worker", "image": "busybox", "state": "exited", "status": "Exited (0)"},
					},
				},
			}})
		case req.Method == "GET" && req.Path == "/api/v1/compose/stacks":
			writeJSON(map[string]any{
				"stacks": []any{map[string]any{
					"project": "storefront", "directory": "/opt/stacks/web",
					"services": []any{"web"}, "running": 1, "total": 1,
					"containers": []any{map[string]any{"id": "web123", "name": "web", "state": "running", "runtime": "docker"}},
				}},
				"scan": map[string]any{"roots": []any{"/opt"}, "depth": 3, "max_files": 400},
			})
		case req.Method == "GET" && req.Path == "/api/v1/updates":
			writeJSON(map[string]any{"interval_seconds": 60, "containers": []any{
				map[string]any{"container": "web123", "name": "web", "runtime": "docker", "image": "nginx:1.25", "outdated": true},
			}})
		case req.Method == "GET" && req.Path == "/api/v1/containers/web123/update-check":
			writeJSON(map[string]any{"container": map[string]any{"container": "web123", "name": "web", "outdated": false}})
		case req.Method == "POST" && req.Path == "/api/v1/containers/web123/stop":
			writeJSON(map[string]any{"ok": true, "exit_code": 0})
		case req.Method == "POST" && req.Path == "/api/v1/containers/web123/pull":
			writeJSON(map[string]any{"ok": true, "exit_code": 0})
		case req.Method == "POST" && req.Path == "/api/v1/containers/web123/update":
			writeJSON(map[string]any{
				"task": map[string]any{
					"id": "t-up", "status": "running",
					"stages": []any{map[string]any{"label": "pull", "status": "running"}},
				},
				"output": "",
			})
		case req.Method == "GET" && req.Path == "/api/v1/tasks/t-up":
			writeJSON(map[string]any{
				"task":   map[string]any{"id": "t-up", "status": "succeeded", "ok": true, "exit_code": 0, "output_bytes": 5},
				"output": "done\n", "output_from": 0,
			})
		case req.Method == "POST" && req.Path == "/api/v1/compose/storefront/update":
			writeJSON(map[string]any{
				"task": map[string]any{
					"id": "t-stack", "status": "running",
					"stages": []any{map[string]any{"label": "pull", "status": "running"}},
				},
			})
		case req.Method == "GET" && req.Path == "/api/v1/tasks/t-stack":
			writeJSON(map[string]any{
				"task":   map[string]any{"id": "t-stack", "status": "succeeded", "ok": true, "exit_code": 0},
				"output": "",
			})
		case req.Method == "POST" && req.Path == "/api/v1/compose/stacks/scan":
			writeJSON(map[string]any{"ok": true, "roots": []any{"/opt"}, "found": 0, "added": []any{}, "updated": []any{}, "removed": []any{}, "stacks": []any{}})
		case req.Method == "DELETE" && req.Path == "/api/v1/compose/stacks/storefront":
			writeJSON(map[string]any{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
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
	db := containerStateFor(st)

	tt.Resize(1900, 1400)
	tt.Frame()
	if err := tt.Click("Containers"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("web") && tt.HasText("storefront") && tt.HasText("Update available")
	}, "containers, stacks and update badge")
	if !tt.HasText("MaidCafe") || !tt.HasText("Containers") {
		t.Fatalf("missing source badge: %q", tt.Texts())
	}
	if !tt.HasText("nginx:1.25") || !tt.HasText("busybox") {
		t.Fatalf("missing container meta: %q", tt.Texts())
	}
	if !tt.HasText("Update storefront") || !tt.HasText("Scan stacks") {
		t.Fatalf("missing stack actions: %q", tt.Texts())
	}
	noUntracked(t, tt)

	waitIdle := func() {
		waitFor(t, tt, func() bool {
			return !db.loading.Peek() && db.busy.Peek() == ""
		}, "containers idle")
	}

	// Stop container: confirm then signed POST with force false.
	if err := tt.Click("Stop web"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Stop web?") }, "stop confirm")
	if err := tt.Click("Stop container"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.count("POST", "/api/v1/containers/web123/stop") == 1 }, "stop request")
	waitIdle()
	if req, ok := fake.last("POST", "/api/v1/containers/web123/stop"); !ok || req.Signature == "" || req.Body["force"] != false {
		t.Fatalf("stop request = %+v", req)
	}

	// Pull container image (from the overflow menu).
	if err := tt.Click("More actions for web"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Pull image"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.count("POST", "/api/v1/containers/web123/pull") == 1 }, "pull request")
	waitIdle()

	// Update container: confirm then task polling.
	if err := tt.Click("Update web"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Update web?") }, "update confirm")
	if err := tt.Click("Update container"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return fake.count("POST", "/api/v1/containers/web123/update") == 1 && fake.count("GET", "/api/v1/tasks/t-up") >= 1
	}, "update task polling")
	waitIdle()

	// Update check action (from the overflow menu).
	if err := tt.Click("More actions for web"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Check update"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return fake.count("GET", "/api/v1/containers/web123/update-check") == 1
	}, "update check")
	waitIdle()

	// Compose stack update: confirm, signed POST with directory "", task poll.
	if err := tt.Click("Update storefront"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Update storefront?") }, "stack update confirm")
	if err := tt.Click("Update stack"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return fake.count("POST", "/api/v1/compose/storefront/update") == 1 && fake.count("GET", "/api/v1/tasks/t-stack") >= 1
	}, "stack update task polling")
	waitIdle()
	if req, ok := fake.last("POST", "/api/v1/compose/storefront/update"); !ok || req.Signature == "" || req.Body["directory"] != "" {
		t.Fatalf("stack update request = %+v", req)
	}

	// Scan dialog: optional path and depth, wired to the signed scan route.
	if err := tt.Click("Scan stacks"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return db.scanOpen.Peek() && tt.HasText("Scan compose stacks") }, "scan dialog")
	if !tt.HasText("Daemon default: /opt · depth 3") {
		t.Fatalf("missing daemon scan policy: %q", tt.Texts())
	}
	db.scanPath.Set("/srv/stacks")
	db.scanDepth.Set("2")
	tt.Frame()
	if err := tt.Click("Scan now"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fake.count("POST", "/api/v1/compose/stacks/scan") == 1 }, "stack scan")
	waitIdle()
	if req, ok := fake.last("POST", "/api/v1/compose/stacks/scan"); !ok || req.Signature == "" ||
		req.Body["path"] != "/srv/stacks" || req.Body["depth"] != float64(2) {
		t.Fatalf("scan request = %+v", req)
	}
	if err := tt.Click("More actions for storefront"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Unassign stack"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Unassign storefront?") }, "unassign confirm")
	if err := tt.Click("Unassign stack"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return fake.count("DELETE", "/api/v1/compose/stacks/storefront") == 1
	}, "unassign request")
	waitIdle()
	noUntracked(t, tt)
}
