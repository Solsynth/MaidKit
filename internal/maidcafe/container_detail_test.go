package maidcafe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseContainerInspectAndRerunCommand(t *testing.T) {
	raw := map[string]any{
		"Id":      "abcdef123456",
		"Name":    "/web",
		"Created": "2026-01-01T00:00:00Z",
		"State": map[string]any{
			"Status": "running", "ExitCode": float64(0),
			"StartedAt": "2026-01-01T00:01:00Z",
		},
		"Config": map[string]any{
			"Image":  "nginx:1.25",
			"Env":    []any{"PATH=/usr/bin", "APP_ENV=production", "EMPTY="},
			"Cmd":    []any{"nginx", "-g", "daemon off;"},
			"Labels": map[string]any{"com.docker.compose.project": "storefront", "tier": "edge"},
		},
		"HostConfig": map[string]any{
			"Binds":         []any{"/data:/usr/share/nginx/html"},
			"NetworkMode":   "webnet",
			"RestartPolicy": map[string]any{"Name": "unless-stopped"},
			"PortBindings": map[string]any{
				"80/tcp":  []any{map[string]any{"HostIp": "0.0.0.0", "HostPort": "8080"}},
				"443/tcp": []any{map[string]any{"HostIp": "127.0.0.1", "HostPort": "8443"}},
			},
		},
		"NetworkSettings": map[string]any{
			"Networks": map[string]any{"webnet": map[string]any{}, "bridge": map[string]any{}},
		},
		"Mounts": []any{
			map[string]any{"Source": "/data", "Destination": "/usr/share/nginx/html", "Mode": "rw"},
		},
	}
	in := ParseContainerInspect(raw)
	if in.ID != "abcdef123456" || in.Name != "web" || in.Image != "nginx:1.25" {
		t.Fatalf("inspect identity = %+v", in)
	}
	if !in.IsRunning() || in.IsPaused() || in.RestartPolicy != "unless-stopped" || in.NetworkMode != "webnet" {
		t.Fatalf("inspect state = %+v", in)
	}
	if len(in.Ports) != 2 {
		t.Fatalf("ports = %v", in.Ports)
	}
	joined := strings.Join(in.Ports, ",")
	if !strings.Contains(joined, "8080:80") || !strings.Contains(joined, "127.0.0.1:8443:443") {
		t.Fatalf("port bindings = %v", in.Ports)
	}
	if len(in.Binds) != 1 || in.Binds[0] != "/data:/usr/share/nginx/html" {
		t.Fatalf("binds = %v", in.Binds)
	}
	if len(in.Labels) != 2 || in.Labels["tier"] != "edge" {
		t.Fatalf("labels = %v", in.Labels)
	}
	if len(in.Networks) != 2 || len(in.Command) != 3 {
		t.Fatalf("networks/cmd = %v / %v", in.Networks, in.Command)
	}

	cmd := in.RerunCommand("docker")
	for _, want := range []string{
		"docker run -d", "--name web", "--restart unless-stopped", "--network webnet",
		"-p 8080:80", "-v /data:/usr/share/nginx/html", "-e APP_ENV=production",
		"--label tier=edge", "nginx:1.25", "nginx -g 'daemon off;'",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("rerun command missing %q: %s", want, cmd)
		}
	}
	if strings.Contains(cmd, "PATH=") || strings.Contains(cmd, "com.docker.compose") {
		t.Errorf("rerun command should skip PATH and compose labels: %s", cmd)
	}
	if strings.Contains(cmd, "-e EMPTY=") == false {
		t.Errorf("rerun command should keep EMPTY=: %s", cmd)
	}

	rawJSON := `{"Id":"x","Name":"/paused","State":{"Status":"paused"},"Config":{"Image":"busybox"}}`
	parsed, err := ParseContainerInspectJSON([]byte(rawJSON))
	if err != nil {
		t.Fatalf("ParseContainerInspectJSON: %v", err)
	}
	if !parsed.IsPaused() || !parsed.IsRunning() || parsed.RawJSON != rawJSON {
		t.Fatalf("paused inspect = %+v", parsed)
	}
}

func TestParseContainerStatsAndLogs(t *testing.T) {
	stats := ParseContainerStats(map[string]any{
		"container": "web123", "name": "/web",
		"cpu_percent": 1.5, "memory_percent": 12.25,
		"memory_usage_bytes": float64(1048576), "memory_limit_bytes": float64(1073741824),
		"network_input_bytes": float64(1024), "network_output_bytes": float64(2048),
		"block_input_bytes": float64(0), "block_output_bytes": float64(512),
		"pids": float64(7),
	})
	if stats.ID != "web123" || stats.Name != "web" {
		t.Fatalf("stats identity = %+v", stats)
	}
	if stats.CPUPercent == nil || *stats.CPUPercent != 1.5 {
		t.Fatalf("cpu = %v", stats.CPUPercent)
	}
	if stats.MemUsage != "1.0 MB / 1.0 GB" {
		t.Fatalf("mem usage = %q", stats.MemUsage)
	}
	if stats.NetIO != "1.0 KB / 2.0 KB" || stats.BlockIO != "0 B / 512 B" {
		t.Fatalf("io = %q / %q", stats.NetIO, stats.BlockIO)
	}
	if stats.PIDs == nil || *stats.PIDs != 7 {
		t.Fatalf("pids = %v", stats.PIDs)
	}
	if got := FormatStatBytes(nil); got != "—" {
		t.Fatalf("nil bytes = %q", got)
	}
	zero := int64(0)
	if got := FormatStatBytes(&zero); got != "0 B" {
		t.Fatalf("zero bytes = %q", got)
	}

	logs := ParseContainerLogs(map[string]any{
		"lines": []any{
			map[string]any{"ts": "2026-01-01T00:00:00Z", "line": "listening"},
			map[string]any{"line": "no timestamp"},
			"not a map",
		},
	})
	if len(logs.Lines) != 2 || logs.Lines[0].Line != "listening" || logs.Lines[0].Timestamp == nil {
		t.Fatalf("logs = %+v", logs.Lines)
	}
	if logs.Lines[1].Timestamp != nil || logs.Lines[1].Line != "no timestamp" {
		t.Fatalf("timestamp-less log = %+v", logs.Lines[1])
	}
}

func TestClientContainerDetailRoutes(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.EscapedPath()+"?"+r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.EscapedPath() {
		case "/health":
			_, _ = w.Write([]byte(`{"version":"test"}`))
		case "/api/v1/containers/web123/inspect":
			_, _ = w.Write([]byte(`{"inspect":{"Id":"web123","Name":"/web","State":{"Status":"running"},"Config":{"Image":"nginx:1.25","Env":["A=1"]}}}`))
		case "/api/v1/containers/web123/stats":
			_, _ = w.Write([]byte(`{"container":"web123","name":"web","cpu_percent":2.5,"memory_usage_bytes":2048}`))
		case "/api/v1/containers/web123/logs":
			if r.URL.Query().Get("source") != "runtime" || r.URL.Query().Get("lines") != "100" {
				http.Error(w, `{"error":"bad query"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"lines":[{"ts":"2026-01-01T00:00:00Z","line":"hello"}]}`))
		case "/api/v1/containers/old/missing":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := OpenDirect(context.Background(), server.URL, "secret")
	if err != nil {
		t.Fatalf("OpenDirect: %v", err)
	}
	defer client.Close()
	ctx := context.Background()

	in, err := client.ContainerInspect(ctx, "web123")
	if err != nil || in.Name != "web" || in.RawJSON == "" || len(in.Env) != 1 {
		t.Fatalf("ContainerInspect = %+v err=%v", in, err)
	}
	stats, err := client.ContainerStats(ctx, "web123")
	if err != nil || stats.CPUPercent == nil || *stats.CPUPercent != 2.5 || stats.MemUsage != "2.0 KB / —" {
		t.Fatalf("ContainerStats = %+v err=%v", stats, err)
	}
	logs, err := client.ContainerLogs(ctx, "web123", "runtime", 100)
	if err != nil || len(logs.Lines) != 1 || logs.Lines[0].Line != "hello" {
		t.Fatalf("ContainerLogs = %+v err=%v", logs, err)
	}
	if _, err := client.ContainerLogs(ctx, "web123", "", 0); err == nil {
		t.Fatal("expected default logs query to be rejected by the fixture")
	}
	if _, err := client.ContainerInspect(ctx, "old"); err == nil || !IsRouteMissing(err) {
		t.Fatalf("missing route err = %v", err)
	}

	want := []string{
		"GET /health?",
		"GET /api/v1/containers/web123/inspect?",
		"GET /api/v1/containers/web123/stats?",
		"GET /api/v1/containers/web123/logs?source=runtime&lines=100",
		"GET /api/v1/containers/web123/logs?source=captured&lines=200",
		"GET /api/v1/containers/old/inspect?",
	}
	if len(requests) != len(want) {
		t.Fatalf("requests = %v", requests)
	}
	for i := range want {
		if requests[i] != want[i] {
			t.Errorf("request %d = %q, want %q", i, requests[i], want[i])
		}
	}
}
