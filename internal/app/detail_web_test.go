package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func detailTestCapture(out string, rc int) string {
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out + "\n" + detailRCMarker + strconv.Itoa(rc) + "\n"
}

func TestWebServerParsers(t *testing.T) {
	listing := "FILE\tdefault\t/etc/nginx/sites-enabled/default\tyes\texample.com www.example.com\t80 443 ssl\t\tyes\n" +
		"FILE\tapi\t/etc/nginx/conf.d/api.conf\tyes\tapi.example.com\t8080\n" +
		"FILE\tskip\trelative/path\tyes\tskip.me\t80\n"
	sites := parseNginxSiteListing(listing)
	if len(sites) != 2 {
		t.Fatalf("expected 2 nginx sites, got %+v", sites)
	}
	if sites[0].Name != "api" || strings.Join(sites[0].ServerNames, ",") != "api.example.com" || strings.Join(sites[0].Listen, ",") != "8080" {
		t.Fatalf("unexpected first site: %+v", sites[0])
	}
	def := sites[1]
	if def.Path != "/etc/nginx/sites-enabled/default" || len(def.ServerNames) != 2 || def.ServerNames[0] != "example.com" {
		t.Fatalf("unexpected default site: %+v", def)
	}
	if !def.HTTPS {
		t.Fatalf("expected TLS site: %+v", def)
	}

	caddyfile := `{
  email admin@example.com
}

example.com, www.example.com {
  reverse_proxy localhost:8080
}

:80 {
  redir https://{host}{uri}
}

(logging) {
  log {
    output file /var/log/caddy/access.log
  }
}

import /etc/caddy/conf.d/*

api.internal {
  reverse_proxy {
    to 127.0.0.1:3000
  }
}
`
	addresses := parseCaddyfileSiteAddresses(caddyfile)
	for _, want := range []string{"example.com", "www.example.com", ":80", "api.internal"} {
		found := false
		for _, got := range addresses {
			if got == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing Caddy site %q in %v", want, addresses)
		}
	}
	for _, not := range []string{"import", "(logging)"} {
		for _, got := range addresses {
			if got == not {
				t.Fatalf("unexpected Caddy site %q in %v", not, addresses)
			}
		}
	}
	blocks := parseCaddyfileSiteBlocks(caddyfile)
	upstreams := map[string]string{}
	for _, b := range blocks {
		upstreams[b.Address] = b.Upstream
	}
	if upstreams["example.com"] != "localhost:8080" || upstreams["www.example.com"] != "localhost:8080" {
		t.Fatalf("unexpected caddy upstreams: %+v", upstreams)
	}
	if upstreams["api.internal"] != "127.0.0.1:3000" {
		t.Fatalf("expected nested reverse_proxy upstream, got %+v", upstreams)
	}
	if caddySiteUsesHTTPS("example.com") != true || caddySiteUsesHTTPS("http://example.com") != false ||
		caddySiteUsesHTTPS(":80") != false || caddySiteUsesHTTPS("https://example.com") != true {
		t.Fatal("unexpected caddy HTTPS classification")
	}

	if !isSafeWebConfigPath("/etc/nginx/nginx.conf") || !isSafeWebConfigPath("/etc/caddy/Caddyfile") {
		t.Fatal("safe config paths rejected")
	}
	for _, bad := range []string{"nginx.conf", "/etc/nginx/../passwd", "/tmp/foo; rm -rf /"} {
		if isSafeWebConfigPath(bad) {
			t.Fatalf("unsafe config path accepted: %q", bad)
		}
	}

	if got := summarizeWebCommandOutput("nginx: the configuration file /etc/nginx/nginx.conf syntax is ok\nnginx: configuration file /etc/nginx/nginx.conf test is successful\n", 0); !strings.Contains(got, "successful") {
		t.Fatalf("summarize success = %q", got)
	}
	if got := summarizeWebCommandOutput("Validating configuration...\nError: adapting config: invalid host\n", 0); !strings.Contains(got, "Error") {
		t.Fatalf("summarize error = %q", got)
	}
	if got := parseWebServerVersion("nginx", "nginx version: nginx/1.24.0"); got != "1.24.0" {
		t.Fatalf("nginx version = %q", got)
	}
	if got := parseWebServerVersion("caddy", "v2.7.6 h1:abc"); got != "2.7.6" {
		t.Fatalf("caddy version = %q", got)
	}
	probe := parseWebProbeLines("a=1\n b = two \n\nbad\n")
	if probe["a"] != "1" || probe["b"] != "two" {
		t.Fatalf("probe lines = %+v", probe)
	}
	if !webActionStop.isDestructive() || webActionStart.isDestructive() || webActionReload.systemctlVerb() != "reload" {
		t.Fatal("unexpected web action semantics")
	}
}

func TestDetailWebServerTabNginxFlow(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	ws := webStateFor(st)
	calls := &detailCalls{}

	var mu sync.Mutex
	running := true
	config := "# nginx config\nserver {\n  listen 80;\n}\n"
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "command -v nginx"):
			return detailTestCapture("/usr/sbin/nginx", 0), nil
		case strings.Contains(cmd, "command -v caddy"):
			return detailTestCapture("", 1), nil
		case strings.Contains(cmd, "nginx -V 2>&1"):
			return detailTestCapture("nginx version: nginx/1.24.0\nconfigure arguments: --conf-path=/etc/nginx/nginx.conf", 0), nil
		case strings.Contains(cmd, "nginx -v 2>&1"):
			return detailTestCapture("nginx version: nginx/1.24.0", 0), nil
		case strings.Contains(cmd, "systemctl is-active"):
			if running {
				return detailTestCapture("active", 0), nil
			}
			return detailTestCapture("inactive", 0), nil
		case strings.Contains(cmd, "systemctl is-enabled"):
			return detailTestCapture("enabled", 0), nil
		case strings.Contains(cmd, "cat ") && strings.Contains(cmd, "/etc/nginx/sites-enabled/default"):
			return detailTestCapture("server {\n  server_name example.com;\n}", 0), nil
		case strings.Contains(cmd, "cat ") && strings.Contains(cmd, "/etc/nginx/nginx.conf"):
			return detailTestCapture(config, 0), nil
		case strings.Contains(cmd, "test -f"):
			return detailTestCapture("yes", 0), nil
		case strings.Contains(cmd, "sites-enabled"):
			return detailTestCapture("FILE\tdefault\t/etc/nginx/sites-enabled/default\tyes\texample.com www.example.com\t80 443 ssl\t\tyes", 0), nil
		case strings.Contains(cmd, "nginx -t"):
			return detailTestCapture("nginx: the configuration file /etc/nginx/nginx.conf syntax is ok\nnginx: configuration file /etc/nginx/nginx.conf test is successful", 0), nil
		case strings.Contains(cmd, "base64 -d"):
			return detailTestCapture("", 0), nil
		case strings.Contains(cmd, "systemctl reload"):
			return detailTestCapture("", 0), nil
		case strings.Contains(cmd, "systemctl stop"):
			running = false
			return detailTestCapture("", 0), nil
		case strings.Contains(cmd, "journalctl -u"):
			return detailTestCapture("2027-01-01 nginx started", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}

	if err := tt.Click("Web servers"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("example.com www.example.com") && tt.HasText("Nginx 1.24.0") && tt.HasText("config valid")
	}, "web server status and sites")
	if !tt.HasText("/etc/nginx/sites-enabled/default") || !tt.HasText("TLS") {
		t.Fatalf("missing site details: %q", tt.Texts())
	}

	// Open the site in the system browser.
	if err := tt.Click("Open default"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		urls := tt.OpenedURLs()
		return len(urls) == 1 && urls[0] == "https://example.com"
	}, "open site in browser")

	// Validate config.
	if err := tt.Click("Validate"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("nginx -t") >= 1 && tt.HasText("test is successful")
	}, "web validate task")

	// Edit main config, change content, then save+check+reload.
	if err := tt.Click("Edit config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return ws.editorOpen.Peek() && !ws.editorLoading.Peek() && strings.Contains(ws.editorContent.Peek(), "# nginx config")
	}, "web config editor load")
	ws.editorContent.Set("# nginx config\nserver {\n  listen 443 ssl;\n}\n")
	tt.Frame()
	if err := tt.Click("Save, check & reload"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Nginx config saved, validated, and reloaded.") &&
			calls.countContaining("base64 -d") >= 1 &&
			calls.countContaining("systemctl reload") >= 1
	}, "web apply config")
	if calls.countContaining("sudo -n tee") < 1 {
		t.Fatalf("expected privileged tee write, got %q", calls.snapshot())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !ws.editorOpen.Peek() }, "editor close")

	// Logs dialog.
	if err := tt.Click("Logs"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Web server logs") && tt.HasText("2027-01-01 nginx started")
	}, "web server logs")
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !ws.logsOpen.Peek() }, "logs close")

	// Closing the editor with unsaved changes asks before discarding them.
	if err := tt.Click("Edit config"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return ws.editorOpen.Peek() && !ws.editorLoading.Peek() && strings.Contains(ws.editorContent.Peek(), "# nginx config")
	}, "web editor reopen")
	ws.editorContent.Set("# unsaved change\n")
	tt.Frame()
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Discard unsaved changes?") }, "discard confirm")
	if err := tt.Click("Discard"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !ws.editorOpen.Peek() }, "editor discarded close")

	// Stop action requires confirmation and stops the service.
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Stop Nginx?") }, "stop confirm")
	if err := tt.Click("Stop Nginx"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("sudo -n systemctl stop") == 1 &&
			tt.HasText("Nginx stopped.")
	}, "web stop action")
	waitFor(t, tt, func() bool { return tt.HasText("stopped") && tt.HasText("Start") }, "web stopped status reload")
	noUntracked(t, tt)
}
