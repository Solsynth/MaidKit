package maidcafe

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivTOMLAndBuildPrivScript(t *testing.T) {
	roots := []FileRoot{
		{Path: "/srv/app", Privileged: true, Profile: "web", Modes: []string{"0644"}},
		{Path: "/tmp/plain", Privileged: false},
	}
	pkg := &PackageGrant{Manager: "apt", Verbs: []string{"update", "upgrade"}}
	fw := &FirewallGrant{Backend: "ufw", Verbs: []string{"status"}}
	toml := PrivTOML(roots, pkg, fw)
	for _, want := range []string{`[[fs.roots]]`, `path = "/srv/app"`, `profile = "web"`, `[packages]`, `manager = "apt"`, `[firewall]`, `backend = "ufw"`} {
		if !strings.Contains(toml, want) {
			t.Fatalf("PrivTOML missing %q:\n%s", want, toml)
		}
	}
	if strings.Contains(toml, "/tmp/plain") {
		t.Fatalf("PrivTOML should skip non-privileged root:\n%s", toml)
	}
	script, err := BuildPrivScript(roots, false, "", pkg, fw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"visudo", "/etc/maidkit/priv.toml", "fs profiles", `rule_user="maidcafe"`, "/etc/sudoers.d/maidkit-priv"} {
		if !strings.Contains(script, want) {
			t.Fatalf("BuildPrivScript missing %q:\n%s", want, script)
		}
	}
	removeScript, err := BuildPrivScript([]FileRoot{}, false, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(removeScript, "rm -f /etc/sudoers.d/maidkit-priv") {
		t.Fatalf("expected removal script, got:\n%s", removeScript)
	}
	if _, err := BuildPrivScript(nil, false, "", &PackageGrant{}, nil); err == nil {
		t.Fatal("expected error for invalid package grant")
	}
}

func TestStreamEventsSSE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/stream" || r.Header.Get("Accept") != "text/event-stream" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if r.URL.Query().Get("events") != "metric,containers" {
			http.Error(w, "bad events query", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, ": heartbeat\n\nevent: hello\ndata: {\"version\":\"1\"}\n\nevent: metric\ndata: {\"cpu_percent\":12.5}\n\n")
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Secret: "s", http: srv.Client()}
	var got []StreamEvent
	err := c.StreamEvents(context.Background(), []StreamEventType{StreamEventHello, StreamEventMetric, StreamEventContainers}, 0, func(ev StreamEvent) {
		got = append(got, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Type != StreamEventHello || got[1].Type != StreamEventMetric {
		t.Fatalf("got = %+v", got)
	}
	if got[1].Data["cpu_percent"].(float64) != 12.5 {
		t.Fatalf("metric data = %+v", got[1].Data)
	}
}

func TestFileContentAndMetricsHistory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/files/content":
			if r.Header.Get("Authorization") != "Bearer file-sec" {
				http.Error(w, "wrong secret", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("hello world"))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/files/content":
			if r.Header.Get("Authorization") != "Bearer file-sec" {
				http.Error(w, "wrong secret", http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/metrics/history":
			_, _ = w.Write([]byte(`{"points":[{"timestamp":"2026-01-01T00:00:00Z","cpu_percent":33.3,"memory_used_percent":55.5,"load1":1.25,"cpu_count":4}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Secret: "api-sec", FilesSecret: "file-sec", http: srv.Client()}
	data, err := c.ReadFileContent(context.Background(), "/srv/a.txt", 0, 1024)
	if err != nil || string(data) != "hello world" {
		t.Fatalf("read = %q err=%v", data, err)
	}
	if err := c.WriteFileContent(context.Background(), "/srv/a.txt", []byte("updated")); err != nil {
		t.Fatal(err)
	}
	pts, err := c.MetricsHistory(context.Background(), 40)
	if err != nil || len(pts) != 1 || pts[0].CPUPercent != 33.3 || pts[0].CPUCount != 4 {
		t.Fatalf("pts = %+v err=%v", pts, err)
	}
}
