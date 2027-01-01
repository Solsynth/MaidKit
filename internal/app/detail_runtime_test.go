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

func TestDetailRuntimeTabSSHFallback(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1400)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	calls := &detailCalls{}

	psOut := `    1 root      0.1   0.2  12345  100 init /sbin/init
  123 root      1.5   0.3  67890   45 java -Xmx2g -jar app.jar
 4567 jane     12.25  1.75 1048576   12 python3 /usr/bin/python3 server.py --port 8080
garbage
 8901 deploy   2.0   1.0 204800   30 dotnet run --project app.csproj
`
	jpsOut := "123 app.Main\n"
	jstatOut := "  S0     S1     E      O      M     CCS    YGC     YGCT    FGC    FGCT     GCT\n" +
		"  0.00  57.14  45.00  23.40  95.20  90.00  12      0.400   0      0.000    0.400\n"

	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "nlwp="):
			return detailTestCapture(psOut, 0), nil
		case strings.Contains(cmd, "command -v jps && command -v jstat"):
			return detailTestCapture("/usr/bin/jps\n/usr/bin/jstat", 0), nil
		case strings.Contains(cmd, "jps -l"):
			return detailTestCapture(jpsOut, 0), nil
		case strings.Contains(cmd, "jstat -gcutil 123"):
			return detailTestCapture(jstatOut, 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}

	if err := tt.Click("Runtimes"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("java -Xmx2g -jar app.jar") && tt.HasText("app.Main") &&
			tt.HasText("23.4%") && tt.HasText("SSH") && tt.HasText("PHP")
	}, "runtime SSH snapshot and Java detail")
	if !tt.HasText("no node processes found") || !tt.HasText("no deno processes found") {
		t.Fatalf("missing unavailable runtime details: %q", tt.Texts())
	}

	// Per-process and per-runtime pin toggles.
	if err := tt.Click("Pin process 123"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Unpin process 123") }, "pin process")
	if err := tt.Click("Unpin process 123"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Pin process 123") }, "unpin process")
	if err := tt.Click("Pin java"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Unpin java") }, "pin runtime")
	if err := tt.Click("Unpin java"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Pin java") }, "unpin runtime")

	// Detected-only hides absent runtimes.
	if err := tt.Click("Detected only"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !tt.HasText("no node processes found") }, "detected-only filter")
	if !tt.HasText("java -Xmx2g -jar app.jar") {
		t.Fatalf("detected runtime hidden: %q", tt.Texts())
	}
	if err := tt.Click("Detected only"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("no node processes found") }, "detected-only off")

	// Kind chip hides and shows its card.
	if err := tt.Click("Java"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !tt.HasText("java -Xmx2g -jar app.jar") }, "hide Java runtime")
	if err := tt.Click("Java"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("java -Xmx2g -jar app.jar") }, "show Java runtime")
	noUntracked(t, tt)
}

func TestDetailRuntimeTabDaemonWatchedAndHistory(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1400)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	rs := runtimeStateFor(st)

	const secret = "runtime-secret"
	var mu sync.Mutex
	type reqRecord struct {
		method, path, body, auth, sig string
	}
	var requests []reqRecord
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, reqRecord{
			method: r.Method, path: r.URL.RequestURI(), body: string(body),
			auth: r.Header.Get("Authorization"), sig: r.Header.Get("X-MaidCafe-Signature"),
		})
		mu.Unlock()
		switch {
		case r.URL.Path == "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "version": "1.0.0"})
		case r.URL.Path == "/api/v1/runtimes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"runtimes": []any{
					map[string]any{
						"runtime": "java", "available": true,
						"processes": []any{map[string]any{
							"pid": 123, "user": "root", "cpu_percent": 1.5, "memory_percent": 0.3,
							"rss_kb": 67890, "threads": 45, "command": "java -Xmx2g -jar app.jar",
						}},
						"java": map[string]any{
							"jdk": map[string]any{"available": true},
							"jvms": []any{map[string]any{
								"pid": 123, "main_class": "app.Main", "old_percent": 23.4,
								"ygc": 12, "fgc": 0, "gct_seconds": 0.4,
							}},
						},
					},
					map[string]any{
						"runtime": "python", "available": false, "error": "no python processes found",
					},
				},
				"watched": []any{
					map[string]any{
						"name": "nginx", "available": true,
						"processes": []any{map[string]any{
							"pid": 9, "user": "root", "cpu_percent": 0.2, "memory_percent": 0.1,
							"rss_kb": 1024, "command": "nginx: master process",
						}},
					},
				},
			})
		case r.URL.Path == "/api/v1/process-history":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "nginx",
				"samples": []any{map[string]any{
					"name": "nginx", "ts": "2027-01-01T00:00:00Z",
					"cpu_percent": 1.2, "rss_kb": 2048, "process_count": 1,
				}},
			})
		case r.URL.Path == "/api/v1/watched-processes" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.URL.Path == "/api/v1/watched-processes/nginx" && r.Method == http.MethodDelete:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer daemon.Close()
	client, err := maidcafe.OpenDirect(context.Background(), daemon.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	application.metricFor(srv.ID).setDaemon(client)
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		return "", fmt.Errorf("unexpected SSH command: %s", cmd)
	}

	if err := tt.Click("Runtimes"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("MaidCafe daemon") && tt.HasText("app.Main") && tt.HasText("23.4%") &&
			tt.HasText("nginx: master process") && tt.HasText("Watched processes")
	}, "daemon runtime snapshot and watched list")
	if !tt.HasText("no python processes found") {
		t.Fatalf("missing unavailable runtime error: %q", tt.Texts())
	}

	if err := tt.Click("History nginx"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("1 samples") && tt.HasText("CPU total") && tt.HasText("RSS total")
	}, "watched history")

	if err := tt.Click("Add watched process"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Process name") }, "add watched dialog")
	rs.addName.Set("redis")
	tt.Frame()
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range requests {
			if r.method == http.MethodPost && r.path == "/api/v1/watched-processes" && r.body == `{"name":"redis"}` {
				return true
			}
		}
		return false
	}, "add watched process request")

	if err := tt.Click("Remove nginx"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Remove watched process?") }, "remove watched confirm")
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range requests {
			if r.method == http.MethodDelete && strings.HasPrefix(r.path, "/api/v1/watched-processes/nginx") {
				return true
			}
		}
		return false
	}, "remove watched process request")

	mu.Lock()
	defer mu.Unlock()
	var sawHistory, sawAdd, sawDelete bool
	for _, r := range requests {
		switch {
		case r.method == http.MethodGet && strings.HasPrefix(r.path, "/api/v1/process-history"):
			sawHistory = true
			if !strings.Contains(r.path, "name=nginx") || !strings.Contains(r.path, "limit=500") || r.auth != "Bearer "+secret {
				t.Fatalf("history request = %+v", r)
			}
		case r.method == http.MethodPost && r.path == "/api/v1/watched-processes":
			sawAdd = true
			if r.body != `{"name":"redis"}` || r.auth != "Bearer "+secret ||
				r.sig != maidcafe.Signature(secret, []byte(r.body)) {
				t.Fatalf("add watched request = %+v", r)
			}
		case r.method == http.MethodDelete && strings.HasPrefix(r.path, "/api/v1/watched-processes/nginx"):
			sawDelete = true
			if r.auth != "Bearer "+secret {
				t.Fatalf("delete watched request = %+v", r)
			}
		}
	}
	if !sawHistory || !sawAdd || !sawDelete {
		t.Fatalf("missing requests history=%v add=%v delete=%v: %+v", sawHistory, sawAdd, sawDelete, requests)
	}
	noUntracked(t, tt)
}
