package maidcafe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"maidkit/internal/model"
)

func TestClientDirectMetricsAndHealth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			if r.Header.Get("Authorization") != "Bearer top-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "version": "1.4.2"})
		case "/api/v1/metrics":
			if r.Header.Get("Authorization") != "Bearer top-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cpu_count":          2,
				"cpu_percent":        26.2,
				"load1":              0.76,
				"load5":              0.55,
				"load15":             0.42,
				"memory_total_bytes": int64(8053063680), // 7.5 GiB
				"memory_used_bytes":  int64(3328599654), // ~3.1 GiB
				"swap_total_kb":      int64(1992294),
				"swap_free_kb":       int64(1919590),
				"uptime_seconds":     int64(62*86400 + 16*3600),
				"net_rx_bps":         85800.0,
				"net_tx_bps":         85100.0,
				"health_score":       73,
				"health_status":      "degraded",
				"disks": []map[string]any{
					{"mount": "/", "filesystem": "/dev/vda1", "total_kb": 82418073, "available_kb": 63648563},
				},
			})
		case "/api/v1/processes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"processes": []map[string]any{
					{"pid": 123, "user": "root", "cpu_percent": 12.5, "memory_percent": 3.2, "command": "caddy"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := OpenDirect(context.Background(), srv.URL, "top-secret")
	if err != nil {
		t.Fatalf("OpenDirect: %v", err)
	}
	defer c.Close()
	if c.Version != "1.4.2" {
		t.Fatalf("expected version 1.4.2, got %q", c.Version)
	}

	m, err := c.Metrics(context.Background())
	if err != nil {
		t.Fatalf("Metrics: %v", err)
	}
	if m.CPUCount != 2 || m.CPUPercent == nil || *m.CPUPercent != 26.2 {
		t.Fatalf("unexpected CPU: %+v", m)
	}
	if m.Health == nil || m.Health.Score != 73 || m.Health.Status != model.HealthDegraded {
		t.Fatalf("unexpected Health: %+v", m.Health)
	}
	if m.Uptime != (62*24+16)*time.Hour {
		t.Fatalf("unexpected Uptime: %v", m.Uptime)
	}
	if len(m.Disks) != 1 || m.Disks[0].Mount != "/" {
		t.Fatalf("unexpected Disks: %+v", m.Disks)
	}

	procs, err := c.Processes(context.Background())
	if err != nil || len(procs) != 1 || procs[0].PID != 123 || procs[0].Command != "caddy" {
		t.Fatalf("unexpected Processes: %+v err=%v", procs, err)
	}
}

func TestParseConfigTOML(t *testing.T) {
	cfg := `
[daemon]
id = "d-1"
listen = "127.0.0.1:9123"
metricsSecret = "abc-123"
`
	p := ParseConfigTOML(cfg)
	if p.Port != 9123 || p.Secret != "abc-123" {
		t.Fatalf("unexpected probe: %+v", p)
	}
}
