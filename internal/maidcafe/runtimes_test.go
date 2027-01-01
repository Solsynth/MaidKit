package maidcafe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testGnuPs = `
    1 root      0.1   0.2  12345  100 init /sbin/init
  123 root      1.5   0.3  67890   45 java -Xmx2g -jar app.jar
 4567 jane     12.25  1.75 1048576   12 python3 /usr/bin/python3 server.py --port 8080
garbage
 8901 deploy   2.0   1.0 204800   30 dotnet run --project app.csproj
`

const testBsdPs = `
    1 root      0.1   0.2  12345 init /sbin/init
  123 root      1.5   0.3  67890 java -Xmx2g -jar app.jar
 4567 jane     12.25  1.75 1048576 python3 /usr/bin/python3 server.py --port 8080
`

func TestParseRuntimeProcessesOutput(t *testing.T) {
	procs := ParseRuntimeProcessesOutput(testGnuPs, true)
	if len(procs) != 4 {
		t.Fatalf("expected 4 rows, got %d: %+v", len(procs), procs)
	}
	java := procs[1]
	if java.PID != 123 || java.User != "root" || java.CPUPct != 1.5 || java.MemPct != 0.3 ||
		java.RSSKB != 67890 || java.Threads == nil || *java.Threads != 45 ||
		java.Command != "java -Xmx2g -jar app.jar" {
		t.Fatalf("unexpected java row: %+v", java)
	}
	if procs[2].PID != 4567 || procs[2].Command != "python3 /usr/bin/python3 server.py --port 8080" {
		t.Fatalf("unexpected python row: %+v", procs[2])
	}
	if procs[3].PID != 8901 || procs[3].Threads == nil || *procs[3].Threads != 30 {
		t.Fatalf("unexpected dotnet row: %+v", procs[3])
	}

	bsd := ParseRuntimeProcessesOutput(testBsdPs, false)
	if len(bsd) != 3 {
		t.Fatalf("expected 3 BSD rows, got %d", len(bsd))
	}
	if bsd[1].Threads != nil || bsd[1].Command != "java -Xmx2g -jar app.jar" {
		t.Fatalf("unexpected BSD java row: %+v", bsd[1])
	}
	if bsd[2].PID != 4567 || bsd[2].Threads != nil {
		t.Fatalf("unexpected BSD python row: %+v", bsd[2])
	}

	malformed := ParseRuntimeProcessesOutput(
		"short\n"+
			"  123 root      1.5   0.3  67890   45 java -jar app.jar\n"+
			"  456 bad cpu 1.5 0.3 1000 5 nope\n"+
			"  789 root   abc   0.3  1000   5 java -version\n", true)
	if len(malformed) != 1 || malformed[0].PID != 123 {
		t.Fatalf("expected one malformed-skipped row, got %+v", malformed)
	}
}

func TestGroupRuntimeProcesses(t *testing.T) {
	groups := GroupRuntimeProcesses(ParseRuntimeProcessesOutput(testGnuPs, true))
	if len(groups) != len(RuntimeKinds) {
		t.Fatalf("expected %d groups, got %d", len(RuntimeKinds), len(groups))
	}
	for i, kind := range RuntimeKinds {
		if groups[i].Kind != kind {
			t.Fatalf("group %d kind = %q, want %q", i, groups[i].Kind, kind)
		}
	}
	if !groups[0].Available || len(groups[0].Processes) != 1 || groups[0].Processes[0].PID != 123 {
		t.Fatalf("java group = %+v", groups[0])
	}
	if !groups[1].Available || groups[1].Processes[0].PID != 8901 {
		t.Fatalf("dotnet group = %+v", groups[1])
	}
	if !groups[2].Available || groups[2].Processes[0].PID != 4567 {
		t.Fatalf("python group = %+v", groups[2])
	}
	for _, group := range groups[3:] {
		if group.Available || group.Error == "" {
			t.Fatalf("expected unavailable group with error, got %+v", group)
		}
	}
	if groups[1].Error != "" || groups[2].Error != "" {
		t.Fatalf("unexpected errors on available groups: %+v %+v", groups[1], groups[2])
	}

	onlyJava := GroupRuntimeProcesses(ParseRuntimeProcessesOutput(
		"  123 root  1.5 0.3 67890 java -jar app.jar\n", false))
	if onlyJava[1].Error != "no dotnet processes found" || onlyJava[2].Error != "no python processes found" {
		t.Fatalf("unexpected missing group errors: %q %q", onlyJava[1].Error, onlyJava[2].Error)
	}
}

func TestParseJpsAndJstat(t *testing.T) {
	jps := ParseJpsOutput("12345 app.Main\n67890\n99999 sun.tools.jps.Jps\nnotapid garbage\n")
	if len(jps) != 3 {
		t.Fatalf("expected 3 jps rows, got %+v", jps)
	}
	if jps[0].PID != 12345 || jps[0].MainClass != "app.Main" {
		t.Fatalf("unexpected first jps row: %+v", jps[0])
	}
	if jps[1].PID != 67890 || jps[1].MainClass != "" {
		t.Fatalf("unexpected second jps row: %+v", jps[1])
	}
	if jps[2].MainClass != "sun.tools.jps.Jps" {
		t.Fatalf("unexpected third jps row: %+v", jps[2])
	}

	parsed := ParseJstatGcutilOutput("  S0     S1     E      O      M     CCS    YGC     YGCT    FGC    FGCT     GCT\n" +
		"  0.00  57.14  45.00  23.40  95.20  90.00  12      0.400   0      0.000    0.400\n")
	if parsed == nil || parsed.OldPercent != 23.40 || parsed.YGC != 12 || parsed.FGC != 0 || parsed.GCTSeconds != 0.400 {
		t.Fatalf("unexpected jstat parse: %+v", parsed)
	}
	if ParseJstatGcutilOutput("garbage\n") != nil {
		t.Fatal("expected nil for garbage jstat output")
	}
}

func TestParseMaidCafeRuntimesAndHistory(t *testing.T) {
	raw := map[string]any{
		"runtimes": []any{
			map[string]any{
				"runtime":   "java",
				"available": true,
				"processes": []any{
					map[string]any{
						"pid": 123, "user": "root", "cpu_percent": 1.5,
						"memory_percent": 0.3, "rss_kb": 67890, "threads": 45,
						"command": "java -Xmx2g -jar app.jar",
					},
					map[string]any{"pid": "bad", "user": "root"},
				},
				"java": map[string]any{
					"jdk": map[string]any{"available": true},
					"jvms": []any{
						map[string]any{
							"pid": 123, "main_class": "app.Main", "old_percent": 23.4,
							"ygc": 12, "fgc": 0, "gct_seconds": 0.4,
						},
						map[string]any{"pid": 456, "error": "jstat failed"},
					},
				},
			},
			map[string]any{"runtime": "future", "available": true},
			map[string]any{"runtime": "python", "processes": []any{}},
			"not-a-map",
		},
		"watched": []any{
			map[string]any{
				"name": "nginx",
				"processes": []any{
					map[string]any{"pid": 9, "user": "root", "cpu_percent": 0.2, "rss_kb": 1000, "command": "nginx: master"},
				},
			},
			map[string]any{"name": ""},
		},
	}
	snap := ParseMaidCafeRuntimes(raw)
	if len(snap.Groups) != 2 {
		t.Fatalf("expected 2 groups, got %+v", snap.Groups)
	}
	java := snap.Groups[0]
	if java.Kind != "java" || !java.Available || len(java.Processes) != 1 || java.Processes[0].PID != 123 {
		t.Fatalf("unexpected java group: %+v", java)
	}
	if java.Java == nil || !java.Java.JDKAvailable || len(java.Java.JVMs) != 2 {
		t.Fatalf("unexpected java detail: %+v", java.Java)
	}
	if java.Java.JVMs[0].MainClass != "app.Main" || java.Java.JVMs[0].YGC == nil || *java.Java.JVMs[0].YGC != 12 {
		t.Fatalf("unexpected jvm row: %+v", java.Java.JVMs[0])
	}
	if java.Java.JVMs[1].Error != "jstat failed" {
		t.Fatalf("unexpected jvm error: %+v", java.Java.JVMs[1])
	}
	python := snap.Groups[1]
	if python.Kind != "python" || !python.Available {
		t.Fatalf("availability should default true: %+v", python)
	}
	if len(snap.Watched) != 1 || snap.Watched[0].Name != "nginx" || !snap.Watched[0].Available ||
		len(snap.Watched[0].Processes) != 1 {
		t.Fatalf("unexpected watched groups: %+v", snap.Watched)
	}

	hist := ParseMaidCafeProcessHistory(map[string]any{
		"name": "nginx",
		"samples": []any{
			map[string]any{
				"name": "nginx", "ts": "2027-01-01T00:00:00Z",
				"cpu_percent": 1.2, "rss_kb": 2048, "process_count": 2, "threads": 4,
			},
			map[string]any{"name": "nginx", "ts": "not-a-time", "cpu_percent": 1, "rss_kb": 1, "process_count": 1},
		},
	})
	if hist.Name != "nginx" || len(hist.Samples) != 1 {
		t.Fatalf("unexpected history: %+v", hist)
	}
	s := hist.Samples[0]
	if s.CPUPct != 1.2 || s.RSSKB != 2048 || s.ProcessCount != 2 || s.Threads == nil || *s.Threads != 4 {
		t.Fatalf("unexpected history sample: %+v", s)
	}
}

func TestPackageActionBody(t *testing.T) {
	if body := PackageActionBody("refresh", "pkg"); len(body) != 0 {
		t.Fatalf("refresh body = %v", body)
	}
	if body := PackageActionBody("upgrade", ""); len(body) != 0 {
		t.Fatalf("upgrade body = %v", body)
	}
	if body := PackageActionBody("install", "  ripgrep  "); body["name"] != "ripgrep" || len(body) != 1 {
		t.Fatalf("install body = %v", body)
	}
	if body := PackageActionBody("remove", ""); len(body) != 0 {
		t.Fatalf("remove empty body = %v", body)
	}
}

func TestRuntimeClientEndpointsAndSigning(t *testing.T) {
	const secret = "daemon-secret"
	var lastAuth, lastSig, lastBody, lastMethod, lastPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lastAuth = r.Header.Get("Authorization")
		lastSig = r.Header.Get("X-MaidCafe-Signature")
		lastBody = string(body)
		lastMethod = r.Method
		lastPath = r.URL.Path
		if r.URL.RawQuery != "" {
			lastPath += "?" + r.URL.RawQuery
		}
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "version": "1.0.0"})
		case "/api/v1/runtimes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"runtimes": []any{map[string]any{"runtime": "python", "available": true}},
				"watched":  []any{map[string]any{"name": "nginx", "available": true}},
			})
		case "/api/v1/watched-processes":
			_ = json.NewEncoder(w).Encode(map[string]any{"watched": []any{map[string]any{"name": "nginx"}}})
		case "/api/v1/watched-processes/redis":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/api/v1/process-history":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "nginx",
				"samples": []any{map[string]any{
					"name": "nginx", "ts": "2027-01-01T00:00:00Z",
					"cpu_percent": 1.5, "rss_kb": 4096, "process_count": 1,
				}},
			})
		case "/api/v1/packages/install":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true, "exit_code": 0, "stdout": "installed", "stderr": "",
			})
		case "/api/v1/packages/refresh":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	c, err := OpenDirect(ctx, srv.URL, secret)
	if err != nil {
		t.Fatalf("OpenDirect: %v", err)
	}
	defer c.Close()

	snap, err := c.Runtimes(ctx)
	if err != nil || len(snap.Groups) != 1 || snap.Groups[0].Kind != "python" || len(snap.Watched) != 1 {
		t.Fatalf("Runtimes: %+v err=%v", snap, err)
	}
	if lastAuth != "Bearer "+secret {
		t.Fatalf("Authorization = %q", lastAuth)
	}

	watched, err := c.WatchedProcesses(ctx)
	if err != nil || len(watched) != 1 || watched[0].Name != "nginx" {
		t.Fatalf("WatchedProcesses: %+v err=%v", watched, err)
	}

	if err := c.AddWatchedProcess(ctx, "redis"); err != nil {
		t.Fatalf("AddWatchedProcess: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/api/v1/watched-processes" ||
		lastAuth != "Bearer "+secret || lastBody != `{"name":"redis"}` {
		t.Fatalf("add request method=%s path=%s auth=%s body=%s", lastMethod, lastPath, lastAuth, lastBody)
	}
	if want := Signature(secret, []byte(lastBody)); lastSig != want {
		t.Fatalf("signature = %q, want %q", lastSig, want)
	}

	if err := c.RemoveWatchedProcess(ctx, "redis"); err != nil {
		t.Fatalf("RemoveWatchedProcess: %v", err)
	}
	if lastMethod != http.MethodDelete || lastPath != "/api/v1/watched-processes/redis" || lastAuth != "Bearer "+secret {
		t.Fatalf("delete request method=%s path=%s auth=%s", lastMethod, lastPath, lastAuth)
	}

	hist, err := c.ProcessHistory(ctx, "nginx", 500)
	if err != nil || len(hist.Samples) != 1 || hist.Samples[0].RSSKB != 4096 {
		t.Fatalf("ProcessHistory: %+v err=%v", hist, err)
	}
	if !strings.Contains(lastPath, "name=nginx") || !strings.Contains(lastPath, "limit=500") {
		t.Fatalf("history path = %q", lastPath)
	}

	op, err := c.PackageAction(ctx, "install", "ripgrep")
	if err != nil || !op.OK || op.Stdout != "installed" {
		t.Fatalf("PackageAction: %+v err=%v", op, err)
	}
	if lastPath != "/api/v1/packages/install" || lastBody != `{"name":"ripgrep"}` || lastSig != Signature(secret, []byte(lastBody)) {
		t.Fatalf("package request path=%s body=%s sig=%s", lastPath, lastBody, lastSig)
	}

	if _, err := c.PackageAction(ctx, "refresh", ""); !IsRouteMissing(err) {
		t.Fatalf("expected route missing for refresh, got %v", err)
	}
	if lastBody != `{}` {
		t.Fatalf("refresh body = %q, want {}", lastBody)
	}
	if _, err := c.PackageAction(ctx, "bogus", ""); err == nil {
		t.Fatal("expected unsupported verb error")
	}
}
