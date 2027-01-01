package maidcafe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseContainersPayload(t *testing.T) {
	snap := ParseContainers(map[string]any{
		"runtimes": []any{
			map[string]any{
				"runtime": "docker", "available": true, "store": "own",
				"containers": []any{
					map[string]any{
						"id": "abcdef123456", "name": "web", "image": "nginx:1.25",
						"state": "running", "status": "Up 3 hours",
						"compose_project": "myapp",
					},
					map[string]any{"id": "missing-name"},
				},
			},
			"not a map",
			map[string]any{"runtime": "", "available": true},
			map[string]any{
				"runtime": "podman", "available": false, "store": "root",
				"error": "permission denied",
			},
		},
	})
	if len(snap.Runtimes) != 2 {
		t.Fatalf("expected 2 runtimes, got %+v", snap.Runtimes)
	}
	docker := snap.Runtimes[0]
	if docker.Runtime != "docker" || !docker.Available || docker.Store != "own" {
		t.Fatalf("docker listing = %+v", docker)
	}
	if len(docker.Containers) != 1 {
		t.Fatalf("expected 1 container, got %+v", docker.Containers)
	}
	c := docker.Containers[0]
	if c.ID != "abcdef123456" || c.Name != "web" || c.ComposeProject != "myapp" {
		t.Fatalf("container = %+v", c)
	}
	podman := snap.Runtimes[1]
	if podman.Available || podman.Error != "permission denied" || podman.Store != "root" {
		t.Fatalf("podman listing = %+v", podman)
	}
}

func TestParseImagesExpandsTagsAndFormats(t *testing.T) {
	now := time.Unix(1730000000, 0).Add(2 * time.Hour)
	snap := parseImagesAt(map[string]any{
		"runtimes": []any{
			map[string]any{
				"runtime": "docker", "available": true, "store": "own",
				"images": []any{
					map[string]any{
						"id":   "sha256:aaaa1111",
						"tags": []any{"nginx:1.25", "localhost:5000/app:v1"},
						"size": 187000000, "created": 1730000000,
					},
					map[string]any{
						"id":   "sha256:bbbb2222",
						"tags": []any{},
						"size": 421000000, "created": 1730000000,
					},
				},
			},
		},
	}, now)
	if len(snap.Runtimes) != 1 || len(snap.Runtimes[0].Images) != 3 {
		t.Fatalf("expected 3 image rows, got %+v", snap.Runtimes)
	}
	first := snap.Runtimes[0].Images[0]
	if first.Repository != "nginx" || first.Tag != "1.25" || first.Reference() != "nginx:1.25" {
		t.Fatalf("first image = %+v", first)
	}
	if first.Size != "187 MB" || first.Created != "2h ago" {
		t.Fatalf("first formatting = %q / %q", first.Size, first.Created)
	}
	second := snap.Runtimes[0].Images[1]
	if second.Repository != "localhost:5000/app" || second.Tag != "v1" {
		t.Fatalf("registry port split = %+v", second)
	}
	dangling := snap.Runtimes[0].Images[2]
	if !dangling.IsDangling() || dangling.Reference() != "sha256:bbbb2222" {
		t.Fatalf("dangling image = %+v", dangling)
	}
}

func TestFormatContainerBytes(t *testing.T) {
	cases := map[int]string{
		999:        "999 B",
		1000:       "1.00 KB",
		15000:      "15.0 KB",
		187000000:  "187 MB",
		421000000:  "421 MB",
		1073741824: "1.07 GB",
	}
	for bytes, want := range cases {
		if got := FormatContainerBytes(bytes); got != want {
			t.Errorf("FormatContainerBytes(%d) = %q, want %q", bytes, got, want)
		}
	}
}

func TestParseContainerUpdatesBatchAndSingle(t *testing.T) {
	batch := ParseContainerUpdates(map[string]any{
		"interval_seconds": 3600,
		"containers": []any{
			map[string]any{
				"container": "abcdef123456", "name": "web", "runtime": "docker",
				"image": "nginx:1.25", "checked_at": "2026-10-03T02:00:00Z",
				"outdated": true, "pinned": false, "restart_required": false,
			},
			map[string]any{
				"container": "999999999999", "name": "worker", "runtime": "podman",
				"image": "ghcr.io/acme/worker:edge", "outdated": nil,
				"error": "registry unreachable",
			},
			map[string]any{
				"container": "cafebabecafe", "name": "db", "runtime": "docker",
				"image": "postgres@sha256:abc", "outdated": false,
				"pinned": true, "restart_required": true,
			},
		},
	}, false)
	if batch.IntervalSeconds != 3600 || len(batch.Containers) != 3 {
		t.Fatalf("batch = %+v", batch)
	}
	web := batch.ForContainer("abcdef123456", "")
	if web == nil || !web.HasUpdate() || web.Outdated == nil || !*web.Outdated {
		t.Fatalf("web = %+v", web)
	}
	worker := batch.ForContainer("999999999999", "")
	if worker == nil || worker.Outdated != nil || worker.HasUpdate() || worker.Error != "registry unreachable" {
		t.Fatalf("worker = %+v", worker)
	}
	db := batch.ForContainer("", "/db")
	if db == nil || !db.Pinned || db.Outdated == nil || *db.Outdated || !db.HasUpdate() {
		t.Fatalf("db = %+v", db)
	}
	if db.Label() != "Restart to update" {
		t.Fatalf("db label = %q", db.Label())
	}

	single := ParseContainerUpdates(map[string]any{
		"container": map[string]any{
			"container": "cafebabecafe", "name": "db", "runtime": "docker",
			"image": "postgres:16", "outdated": true,
		},
	}, true)
	if len(single.Containers) != 1 || !single.Containers[0].HasUpdate() {
		t.Fatalf("single = %+v", single)
	}
}

func TestParseComposeStacksAndScan(t *testing.T) {
	snap := ParseComposeStacks(map[string]any{
		"stacks": []any{
			map[string]any{
				"project": "storefront", "directory": "/opt/stacks/web",
				"files": []any{"/opt/stacks/web/compose.yaml"}, "services": []any{"web", "worker"},
				"scanned_at": "2026-10-03T02:00:00Z", "running": 1, "total": 2,
				"containers": []any{
					map[string]any{"id": "abcdef123456", "name": "web", "state": "running", "runtime": "podman"},
					map[string]any{"id": "999999999999", "name": "worker", "state": "exited", "runtime": "podman"},
				},
			},
		},
		"scan": map[string]any{"roots": []any{"/opt", "/srv"}, "depth": 3, "max_files": 400},
	})
	if snap.Scan.Depth != 3 || snap.Scan.MaxFiles != 400 || len(snap.Scan.Roots) != 2 {
		t.Fatalf("scan policy = %+v", snap.Scan)
	}
	if len(snap.Stacks) != 1 {
		t.Fatalf("stacks = %+v", snap.Stacks)
	}
	stack := snap.Stacks[0]
	if stack.Project != "storefront" || stack.Running != 1 || stack.Total != 2 || stack.IsHealthy() {
		t.Fatalf("stack = %+v", stack)
	}
	if len(stack.Containers) != 2 || !stack.Containers[0].IsRunning() || stack.Containers[1].IsRunning() {
		t.Fatalf("stack containers = %+v", stack.Containers)
	}

	outcome := ParseComposeScanOutcome(map[string]any{
		"roots": []any{"/opt/stacks/web"}, "found": 1,
		"added": []any{"web"}, "updated": []any{}, "removed": []any{},
		"stacks": []any{map[string]any{"project": "web", "directory": "/opt/stacks/web", "running": 1, "total": 1}},
	})
	if !outcome.Changed() || outcome.Found != 1 || len(outcome.Stacks.Stacks) != 1 || !outcome.Stacks.Stacks[0].IsHealthy() {
		t.Fatalf("outcome = %+v", outcome)
	}
}

func TestParseTaskFinishedAndRunning(t *testing.T) {
	finished := ParseTask(map[string]any{"ok": true, "exit_code": 0, "stdout": "done"})
	if finished.IsRunning() || !finished.OK || finished.Status != "succeeded" {
		t.Fatalf("finished = %+v", finished)
	}
	started := ParseTask(map[string]any{
		"task": map[string]any{
			"id": "task-1", "name": "compose.update", "target": "myapp",
			"status": "running",
			"stages": []any{
				map[string]any{"label": "pull", "status": "running"},
				map[string]any{"label": "recreate", "status": "pending"},
			},
			"output_bytes": 12,
		},
		"output": "Pulling\n", "output_from": 0, "output_truncated": false,
	})
	if !started.IsRunning() || started.ID != "task-1" || started.Output != "Pulling\n" {
		t.Fatalf("started = %+v", started)
	}
	if st := started.CurrentStage(); st == nil || st.Label != "pull" {
		t.Fatalf("current stage = %+v", st)
	}
}

func TestContainerClientEndpointsAndTaskPolling(t *testing.T) {
	var requests []string
	var bodies []map[string]any
	var signatures []string
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		key := r.Method + " " + r.URL.RequestURI()
		requests = append(requests, key)
		signatures = append(signatures, r.Header.Get("X-MaidCafe-Signature"))
		if len(data) > 0 {
			var body map[string]any
			_ = json.Unmarshal(data, &body)
			bodies = append(bodies, body)
		}
		w.Header().Set("Content-Type", "application/json")
		switch key {
		case "GET /health":
			_, _ = w.Write([]byte(`{"version":"test"}`))
		case "GET /api/v1/containers":
			_, _ = w.Write([]byte(`{"runtimes":[{"runtime":"docker","available":true,"store":"own","containers":[{"id":"web","name":"web","state":"running"}]}]}`))
		case "GET /api/v1/images":
			_, _ = w.Write([]byte(`{"runtimes":[{"runtime":"docker","available":true,"store":"own","images":[{"id":"sha256:aa","tags":["nginx:1.25"],"size":1000,"created":0}]}]}`))
		case "GET /api/v1/updates":
			_, _ = w.Write([]byte(`{"interval_seconds":60,"containers":[]}`))
		case "GET /api/v1/containers/a%2Fb/update-check":
			_, _ = w.Write([]byte(`{"container":{"container":"a/b","outdated":true}}`))
		case "POST /api/v1/containers/a%2Fb/restart":
			if calls == 0 {
				calls++
				_, _ = w.Write([]byte(`{"task":{"id":"task/1","status":"running","stages":[{"label":"pull","status":"running"}]},"output":""}`))
				return
			}
			_, _ = w.Write([]byte(`{"task":{"id":"task/1","status":"succeeded","ok":true,"exit_code":0,"stdout":"ok"},"output":"done\n","output_from":0}`))
		case "GET /api/v1/tasks/task%2F1?since=0":
			_, _ = w.Write([]byte(`{"task":{"id":"task/1","status":"running","stages":[{"label":"recreate","status":"running"}],"output_bytes":5},"output":"Pulling\n"}`))
		case "GET /api/v1/tasks/task%2F1?since=5":
			_, _ = w.Write([]byte(`{"task":{"id":"task/1","status":"succeeded","ok":true,"exit_code":0,"stdout":"ok","output_bytes":9},"output":"done\n"}`))
		case "POST /api/v1/compose/myapp/update":
			_, _ = w.Write([]byte(`{"ok":true,"exit_code":0}`))
		case "POST /api/v1/compose/stacks/scan":
			_, _ = w.Write([]byte(`{"ok":true,"roots":["/opt"],"found":0,"added":[],"updated":[],"removed":[],"stacks":[]}`))
		case "DELETE /api/v1/compose/stacks/myapp":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "POST /api/v1/tasks/task%2F1/cancel":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "GET /api/v1/compose/stacks":
			_, _ = w.Write([]byte(`{"stacks":[],"scan":{"roots":["/opt"],"depth":3,"max_files":400}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := OpenDirect(context.Background(), srv.URL, "secret")
	if err != nil {
		t.Fatalf("OpenDirect: %v", err)
	}
	defer c.Close()
	ctx := context.Background()

	containers, err := c.Containers(ctx)
	if err != nil || !containers.HasRuntimes() || containers.Runtimes[0].Containers[0].Name != "web" {
		t.Fatalf("Containers = %+v err=%v", containers, err)
	}
	images, err := c.Images(ctx)
	if err != nil || len(images.Runtimes[0].Images) != 1 {
		t.Fatalf("Images = %+v err=%v", images, err)
	}
	if _, err := c.ContainerUpdates(ctx); err != nil {
		t.Fatalf("ContainerUpdates: %v", err)
	}
	check, err := c.ContainerUpdateCheck(ctx, "a/b")
	if err != nil || !check.Containers[0].HasUpdate() {
		t.Fatalf("ContainerUpdateCheck = %+v err=%v", check, err)
	}

	task, err := c.StartContainerAction(ctx, "a/b", "restart", true)
	if err != nil || !task.IsRunning() || task.ID != "task/1" {
		t.Fatalf("StartContainerAction = %+v err=%v", task, err)
	}
	var output strings.Builder
	var stages []string
	finished, err := c.WaitTask(ctx, task, time.Millisecond, func(chunk string) { output.WriteString(chunk) }, func(label string) { stages = append(stages, label) })
	if err != nil || finished.IsRunning() || !finished.Result().OK {
		t.Fatalf("WaitTask = %+v err=%v", finished, err)
	}
	if output.String() != "Pulling\ndone\n" {
		t.Fatalf("task output = %q", output.String())
	}
	if len(stages) == 0 || stages[0] != "pull" {
		t.Fatalf("stages = %v", stages)
	}

	if _, err := c.StartComposeAction(ctx, "myapp", "update", ""); err != nil {
		t.Fatalf("StartComposeAction: %v", err)
	}
	if _, err := c.ScanComposeStacks(ctx, "", 0); err != nil {
		t.Fatalf("ScanComposeStacks: %v", err)
	}
	if err := c.DeleteComposeStack(ctx, "myapp"); err != nil {
		t.Fatalf("DeleteComposeStack: %v", err)
	}
	if err := c.CancelTask(ctx, "task/1"); err != nil {
		t.Fatalf("CancelTask: %v", err)
	}
	if _, err := c.ComposeStacks(ctx); err != nil {
		t.Fatalf("ComposeStacks: %v", err)
	}

	// Encoded ids in paths and signed POST bodies.
	wantRequests := []string{
		"GET /api/v1/containers",
		"GET /api/v1/images",
		"GET /api/v1/updates",
		"GET /api/v1/containers/a%2Fb/update-check",
		"POST /api/v1/containers/a%2Fb/restart",
		"GET /api/v1/tasks/task%2F1?since=0",
		"GET /api/v1/tasks/task%2F1?since=5",
		"POST /api/v1/compose/myapp/update",
		"POST /api/v1/compose/stacks/scan",
		"DELETE /api/v1/compose/stacks/myapp",
		"POST /api/v1/tasks/task%2F1/cancel",
		"GET /api/v1/compose/stacks",
	}
	for _, want := range wantRequests {
		found := false
		for _, got := range requests {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing request %q in %v", want, requests)
		}
	}
	// Signed POSTs carry signatures; GETs do not.
	for i, req := range requests {
		if strings.HasPrefix(req, "POST ") && signatures[i] == "" {
			t.Errorf("POST %q was not signed", req)
		}
	}
	foundBody := func(needle map[string]any) bool {
		for _, body := range bodies {
			if len(body) != len(needle) {
				continue
			}
			ok := true
			for k, v := range needle {
				got, exists := body[k]
				if !exists || got != v {
					ok = false
					break
				}
			}
			if ok {
				return true
			}
		}
		return false
	}
	if !foundBody(map[string]any{"force": true}) {
		t.Errorf("missing force body in %v", bodies)
	}
	if !foundBody(map[string]any{"directory": ""}) {
		t.Errorf("missing directory body in %v", bodies)
	}
	if !foundBody(map[string]any{}) {
		t.Errorf("missing empty scan body in %v", bodies)
	}
}
