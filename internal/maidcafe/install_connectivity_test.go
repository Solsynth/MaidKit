package maidcafe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestParseInstallDetection(t *testing.T) {
	output := `path:/usr/local/bin/maidcafe-daemon
path:/etc/maidcafe
path:/etc/systemd/system/maidcafe-daemon.service
managed
service:maidcafe-daemon(active)
process:maidcafe-daemon(123)
process:maidcafe-daemon(456)
`
	det := ParseInstallDetection(output)
	if len(det.Paths) != 3 || det.Paths[0] != "/usr/local/bin/maidcafe-daemon" {
		t.Fatalf("paths = %+v", det.Paths)
	}
	if !det.Managed || !det.ServiceActive || !det.Present() {
		t.Fatalf("detection = %+v", det)
	}
	if len(det.Processes) != 2 || det.Processes[0] != 123 || det.Processes[1] != 456 {
		t.Fatalf("processes = %+v", det.Processes)
	}
	empty := ParseInstallDetection("noise\n\n")
	if empty.Present() || empty.Managed {
		t.Fatalf("empty detection = %+v", empty)
	}
	script := BuildDetectScript()
	for _, want := range []string{
		"/usr/local/bin/maidcafe-daemon", "/etc/maidcafe", "/etc/systemd/system/maidcafe-daemon.service",
		"printf 'path:%s\\n' \"$path\"", "/etc/maidcafe/maidkit-managed", "'managed'",
		"systemctl is-active --quiet maidcafe-daemon", "service:maidcafe-daemon(active)",
		"pgrep -x maidcafe-daemon", "process:maidcafe-daemon(%s)",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("detect script missing %q", want)
		}
	}
}

func TestBuildUninstallScriptMarkers(t *testing.T) {
	script := BuildUninstallScript(false)
	for _, want := range []string{
		"managed_marker=/etc/maidcafe/maidkit-managed",
		`[ ! -f "$managed_marker" ] ||`,
		`[ "$(cat "$managed_marker" 2>/dev/null)" != "maidkit" ]`,
		"Refusing to remove an installation that MaidKit does not own.",
		"exit 1",
		"systemctl disable --now maidcafe-daemon",
		"rm -f /etc/systemd/system/maidcafe-daemon.service",
		"MaidCafe daemon is still running; refusing to remove its binary.",
		"rm -f /etc/sudoers.d/maidcafe-actions",
		"rm -f /etc/sudoers.d/maidcafe-agent",
		"rm -f /etc/sudoers.d/maidkit-priv",
		"rm -f /usr/local/libexec/maidkit-priv",
		"rm -rf /etc/maidkit",
		"rm -f /usr/local/bin/maidcafe-daemon",
		"rm -rf /etc/maidcafe",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("uninstall script missing %q", want)
		}
	}
	if strings.Contains(script, "userdel") {
		t.Fatalf("default uninstall must preserve the account:\n%s", script)
	}
	stop := strings.Index(script, "systemctl disable --now maidcafe-daemon")
	unit := strings.Index(script, "rm -f /etc/systemd/system/maidcafe-daemon.service")
	running := strings.Index(script, "pgrep -x maidcafe-daemon")
	binary := strings.Index(script, "rm -f /usr/local/bin/maidcafe-daemon")
	config := strings.Index(script, "rm -rf /etc/maidcafe")
	if !(stop >= 0 && unit > stop && running > unit && binary > running && config > binary) {
		t.Fatalf("uninstall order wrong: stop=%d unit=%d running=%d binary=%d config=%d", stop, unit, running, binary, config)
	}
	withUser := BuildUninstallScript(true)
	if !strings.Contains(withUser, "userdel --remove maidcafe") || !strings.Contains(withUser, "userdel maidcafe") {
		t.Fatalf("removeUser script missing userdel:\n%s", withUser)
	}
}

func TestBuildInstallScriptMarkersAndEmbeddedConfig(t *testing.T) {
	const artifactURL = "https://dist.example/maidcafe-daemon.tar"
	opts := DefaultInstallOptions()
	opts.DaemonID = "daemon-1"
	opts.ArtifactURL = artifactURL
	opts.Version = "v1.2.3"
	opts.APISecret = "metrics-secret"
	opts.CloudURL = "https://mkc.solsynth.dev"
	opts.CloudSecret = "cloud-secret"
	opts.Port = 9000
	opts.ListenHost = "127.0.0.1"
	opts.FileRoots = []FileRoot{{Path: "/srv/app", Modes: []string{"0644", "0640"}}}
	script, err := BuildInstallScript(opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"getent group maidcafe >/dev/null 2>&1 || groupadd --system maidcafe",
		"useradd --system --home /var/lib/maidcafe --create-home --gid maidcafe maidcafe",
		"RuntimeDirectoryPreserve=yes",
		"curl --fail --location --retry 3 --silent --show-error",
		`tar -xf "$work_dir/maidcafe-daemon.tar" -C "$work_dir/extracted"`,
		`find "$work_dir/extracted" -type f -name maidcafe-daemon`,
		`install -o root -g root -m 0755 "$daemon_binary" /usr/local/bin/maidcafe-daemon`,
		`-name mcc`, `/usr/local/bin/mcc`,
		`printf '%s\n' 'maidkit' > "$work_dir/maidkit-managed"`,
		`/etc/maidcafe/maidkit-managed`,
		`install -o root -g maidcafe -m 0660 "$work_dir/config.toml" /etc/maidcafe/config.toml`,
		`cat > "$work_dir/maidcafe-daemon.service" <<'EOF'`,
		`/etc/systemd/system/maidcafe-daemon.service`,
		`User=maidcafe`,
		`ExecStart=/usr/local/bin/maidcafe-daemon --config /etc/maidcafe/config.toml`,
		`systemctl daemon-reload`,
		`systemctl enable maidcafe-daemon`,
		`systemctl restart maidcafe-daemon`,
		`http://127.0.0.1:9000/health`,
		`Authorization: Bearer $metricsSecret`,
		`MaidCafe daemon did not become healthy.`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("install script missing %q", want)
		}
	}
	if strings.Contains(script, artifactURL) {
		t.Fatalf("raw artifact URL leaked into script:\n%s", script)
	}
	urlMatch := regexp.MustCompile(`printf '%s' '([A-Za-z0-9+/=]+)' \| base64 -d > "\$work_dir/artifact\.url"`).FindStringSubmatch(script)
	if urlMatch == nil {
		t.Fatal("artifact URL payload missing")
	}
	decodedURL, _ := base64.StdEncoding.DecodeString(urlMatch[1])
	if string(decodedURL) != artifactURL {
		t.Fatalf("decoded artifact URL = %q", decodedURL)
	}
	cfgMatch := regexp.MustCompile(`printf '%s' '([A-Za-z0-9+/=]+)' \| base64 -d > "\$work_dir/config\.toml"`).FindStringSubmatch(script)
	if cfgMatch == nil {
		t.Fatal("embedded config missing")
	}
	cfgData, _ := base64.StdEncoding.DecodeString(cfgMatch[1])
	cfg := ParseDaemonConfig(string(cfgData))
	if cfg.ID != "daemon-1" || cfg.Port != 9000 || cfg.MetricsSecret != "metrics-secret" || cfg.Version != "v1.2.3" {
		t.Fatalf("install config = %+v\n%s", cfg, cfgData)
	}
	if cfg.CloudURL != "https://mkc.solsynth.dev" || cfg.CloudSecret != "cloud-secret" {
		t.Fatalf("install cloud config = %+v", cfg)
	}
	if len(cfg.FilesRoots) != 1 || cfg.FilesRoots[0].Path != "/srv/app" {
		t.Fatalf("install roots = %+v", cfg.FilesRoots)
	}

	updateOpts := opts
	updateOpts.UpdateOnly = true
	updateScript, err := BuildInstallScript(updateOpts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(updateScript, "/usr/local/bin/maidcafe-daemon") || !strings.Contains(updateScript, "systemctl restart maidcafe-daemon") {
		t.Fatalf("update script missing binary/restart:\n%s", updateScript)
	}
	for _, notWant := range []string{`-m 0660 "$work_dir/config.toml"`, "maidcafe-daemon.service", "maidkit-managed", "useradd"} {
		if strings.Contains(updateScript, notWant) {
			t.Errorf("update script should not mention %q:\n%s", notWant, updateScript)
		}
	}
	if !strings.Contains(updateScript, "sed -i") || !strings.Contains(updateScript, "version = $new_version") {
		t.Fatalf("update script missing version bump:\n%s", updateScript)
	}

	for _, bad := range []InstallOptions{
		{ArtifactURL: ""},
		{ArtifactURL: artifactURL, Port: 80},
		{ArtifactURL: artifactURL, ListenHost: "bad host"},
		{ArtifactURL: artifactURL, FileRoots: []FileRoot{{Path: "rel"}}},
	} {
		if _, err := BuildInstallScript(bad); err == nil {
			t.Errorf("expected error for options %+v", bad)
		}
	}
}

func TestDistributionTargetDetectionAndFetch(t *testing.T) {
	cases := map[string]string{
		"Linux\n": "linux", "Darwin": "macos", "MINGW64_NT": "windows",
	}
	for input, want := range cases {
		if got := PlatformForUname(input); got != want {
			t.Errorf("platform(%q) = %q want %q", input, got, want)
		}
	}
	archCases := map[string]string{
		"x86_64": "amd64", "AMD64": "amd64", "aarch64": "arm64", "arm64": "arm64",
		"armv7l": "armv7", "i686": "x86",
	}
	for input, want := range archCases {
		if got := ArchitectureForUname(input); got != want {
			t.Errorf("arch(%q) = %q want %q", input, got, want)
		}
	}
	target, err := ParseDistributionTarget("MAIDKIT_OS=Linux\nMAIDKIT_ARCH=aarch64\n")
	if err != nil || target.Platform != "linux" || target.Architecture != "arm64" {
		t.Fatalf("target = %+v err=%v", target, err)
	}
	if _, err := ParseDistributionTarget("uname failed\n"); err == nil {
		t.Fatal("expected target parse error")
	}
	if !strings.Contains(TargetProbeScript(), "MAIDKIT_OS=%s") || !strings.Contains(TargetProbeScript(), "uname -m") {
		t.Fatalf("probe script = %q", TargetProbeScript())
	}

	var gotChannelsPath, gotReleaseChannel string
	dist := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/channels"):
			gotChannelsPath = r.URL.Path
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{
				map[string]any{
					"id": "stable-id", "name": "stable", "display_name": "Stable",
					"latest": map[string]any{
						"version": "v1.0.0", "tag_name": "v1.0.0",
						"artifacts": []any{
							map[string]any{"platform": "macos", "architecture": "arm64", "download_url": "https://dist.example/macos.tar"},
						},
					},
				},
				map[string]any{
					"id": "rolling-id", "name": "rolling", "display_name": "Rolling",
					"latest": map[string]any{
						"version": "v2.0.0", "tag_name": "v2.0.0",
						"artifacts": []any{
							map[string]any{"platform": "linux", "architecture": "amd64", "download_url": "https://dist.example/daemon.tar"},
						},
					},
				},
			}})
		case strings.HasSuffix(r.URL.Path, "/releases"):
			gotReleaseChannel = r.URL.Query().Get("channel")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer dist.Close()
	art, err := FetchDistributionArtifact(context.Background(), dist.URL, "", "", "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if art.DownloadURL != "https://dist.example/daemon.tar" || art.Version != "v2.0.0" {
		t.Fatalf("artifact = %+v", art)
	}
	if !strings.Contains(gotChannelsPath, MaidCafeProductID) || !strings.HasSuffix(gotChannelsPath, "/channels") {
		t.Fatalf("distribution channels path = %q", gotChannelsPath)
	}
	if gotReleaseChannel != "" {
		t.Fatalf("inline channel latest should avoid release lookup, got channel %q", gotReleaseChannel)
	}
	if got, err := FetchDistributionArtifact(context.Background(), dist.URL, "", "rolling", "linux", "amd64"); err != nil || got.Version != "v2.0.0" {
		t.Fatalf("explicit channel artifact = %+v err=%v", got, err)
	}
	if _, err := FetchDistributionArtifact(context.Background(), dist.URL, "", "beta", "linux", "amd64"); err == nil {
		t.Fatal("expected unavailable channel error")
	}
	if _, err := FetchDistributionArtifact(context.Background(), dist.URL, "", "", "linux", "arm64"); err == nil {
		t.Fatal("expected missing artifact error")
	}
}

func TestFetchDistributionArtifactFallsBackToReleaseListing(t *testing.T) {
	var gotChannel, gotPath string
	dist := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/channels"):
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{
				map[string]any{"id": "rolling-id", "name": "rolling", "display_name": "Rolling"},
			}})
		case strings.HasSuffix(r.URL.Path, "/releases"):
			gotPath = r.URL.Path
			gotChannel = r.URL.Query().Get("channel")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{
				"version": "v2.1.0", "tag_name": "v2.1.0",
				"artifacts": []any{
					map[string]any{"platform": "linux", "architecture": "amd64", "download_url": "https://dist.example/daemon.tar"},
				},
			}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer dist.Close()
	art, err := FetchDistributionArtifact(context.Background(), dist.URL, "", "", "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if art.DownloadURL != "https://dist.example/daemon.tar" || art.Version != "v2.1.0" {
		t.Fatalf("artifact = %+v", art)
	}
	if gotChannel != "rolling" || !strings.HasSuffix(gotPath, "/releases") {
		t.Fatalf("fallback channel = %q path = %q", gotChannel, gotPath)
	}
}

func TestURLNormalizationAndExposure(t *testing.T) {
	if got, err := NormalizeDaemonURL("  http://127.0.0.1:8747/  "); err != nil || got != "http://127.0.0.1:8747" {
		t.Fatalf("loopback URL = %q err=%v", got, err)
	}
	if got, err := NormalizeDaemonURL("https://daemon.example/maidcafe/"); err != nil || got != "https://daemon.example/maidcafe" {
		t.Fatalf("https URL = %q err=%v", got, err)
	}
	for _, bad := range []string{
		"", "daemon.example", "ftp://daemon.example", "http://10.0.0.5:8747",
		"https://user:pass@daemon.example", "https://daemon.example/?x=1", "https://daemon.example/#frag",
	} {
		if _, err := NormalizeDaemonURL(bad); err == nil {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
	if _, err := NormalizeCloudURL("http://mkc.example"); err == nil {
		t.Fatal("non-loopback http cloud URL must be rejected")
	}
	if got, err := NormalizeCloudURL("https://mkc.example/"); err != nil || got != "https://mkc.example" {
		t.Fatalf("cloud URL = %q err=%v", got, err)
	}
	for _, host := range []string{"127.0.0.1", "localhost", "::1", "0.0.0.0", "::", "[::]"} {
		if !IsLocalBindHost(host) {
			t.Errorf("%q should be a local bind", host)
		}
	}
	for _, host := range []string{"10.0.0.5", "daemon.example"} {
		if IsLocalBindHost(host) {
			t.Errorf("%q should be public", host)
		}
	}
	loopback := ExposureForURL("http://127.0.0.1:8747")
	if !loopback.Loopback || loopback.Public() || !strings.HasPrefix(loopback.Label(), "Loopback") || loopback.Port != 8747 {
		t.Fatalf("loopback exposure = %+v label=%q", loopback, loopback.Label())
	}
	public := ExposureForURL("https://daemon.example/maidcafe")
	if !public.Public() || public.Port != 443 || !strings.HasPrefix(public.Label(), "Public") {
		t.Fatalf("public exposure = %+v label=%q", public, public.Label())
	}
}

func TestConnectivityChecks(t *testing.T) {
	const secret = "conn-secret"
	healthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"mode": "daemon", "id": "d-1", "version": "1.2.3", "status": "ok"})
	}))
	defer healthSrv.Close()

	reports := CheckConnectivity(context.Background(), ConnectivityOptions{DirectURL: healthSrv.URL, Secret: secret})
	if len(reports) != 2 {
		t.Fatalf("reports = %+v", reports)
	}
	if !reports[1].Relay || reports[1].Configured || len(reports[1].Steps) != 1 || reports[1].Steps[0].Status != ConnectivitySkipped {
		t.Fatalf("relay skipped report = %+v", reports[1])
	}
	rep := reports[0]
	if !rep.Configured || !rep.OK() || rep.Failed() || len(rep.Steps) != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.Steps[0].Title != "Route" || !strings.Contains(rep.Steps[0].Detail, "Loopback") || !strings.Contains(rep.Steps[0].Detail, healthSrv.URL) {
		t.Fatalf("route step = %+v", rep.Steps[0])
	}
	if rep.Steps[1].Title != "Reachability" || !strings.Contains(rep.Steps[1].Detail, "d-1") || !strings.Contains(rep.Steps[1].Detail, "1.2.3") {
		t.Fatalf("reachability step = %+v", rep.Steps[1])
	}

	badSecret := CheckConnectivity(context.Background(), ConnectivityOptions{DirectURL: healthSrv.URL, Secret: "wrong"})
	if !badSecret[0].Failed() || badSecret[0].OK() {
		t.Fatalf("bad secret report = %+v", badSecret[0])
	}
	if len(badSecret[0].Steps) != 2 || !strings.Contains(badSecret[0].Steps[1].Detail, "401") {
		t.Fatalf("bad secret steps = %+v", badSecret[0].Steps)
	}

	disabled := false
	withTerminal := CheckConnectivity(context.Background(), ConnectivityOptions{
		DirectURL: healthSrv.URL, Secret: secret, TerminalEnabled: &disabled,
	})
	if !withTerminal[0].Failed() || len(withTerminal[0].Steps) != 3 {
		t.Fatalf("terminal disabled report = %+v", withTerminal[0])
	}
	if withTerminal[0].Steps[1].Title != "Terminal endpoint" || withTerminal[0].Steps[1].Status != ConnectivityFailed {
		t.Fatalf("terminal step = %+v", withTerminal[0].Steps[1])
	}

	unconfigured := CheckConnectivity(context.Background(), ConnectivityOptions{})
	if unconfigured[0].Configured || unconfigured[0].Failed() || len(unconfigured[0].Steps) != 1 || unconfigured[0].Steps[0].Status != ConnectivitySkipped {
		t.Fatalf("unconfigured report = %+v", unconfigured[0])
	}

	relay := CheckConnectivity(context.Background(), ConnectivityOptions{
		DirectURL: healthSrv.URL, Secret: secret, RelayURL: healthSrv.URL, RelaySecret: secret, RelayConfigured: true,
	})
	if len(relay) != 2 || !relay[1].Relay || !relay[1].OK() {
		t.Fatalf("relay reports = %+v", relay)
	}
	relayMissing := CheckConnectivity(context.Background(), ConnectivityOptions{RelayConfigured: true})
	if len(relayMissing) != 2 || relayMissing[1].Configured || !relayMissing[1].Relay || relayMissing[1].Steps[0].Status != ConnectivitySkipped {
		t.Fatalf("missing relay report = %+v", relayMissing)
	}

	// Optional terminal handshake against a minimal WebSocket endpoint.
	token := TerminalToken(secret)
	upgrader := websocket.Upgrader{Subprotocols: []string{token}}
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"mode": "daemon"})
		case "/api/v1/terminal":
			ws, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer ws.Close()
			_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"hello","version":"v1"}`))
			for {
				if _, _, err := ws.ReadMessage(); err != nil {
					return
				}
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer wsSrv.Close()
	handshake := CheckConnectivity(context.Background(), ConnectivityOptions{
		DirectURL: wsSrv.URL, Secret: secret, CheckTerminal: true,
	})
	if !handshake[0].OK() || len(handshake[0].Steps) != 3 || handshake[0].Steps[2].Title != "Terminal handshake" {
		t.Fatalf("handshake report = %+v", handshake[0])
	}
}
