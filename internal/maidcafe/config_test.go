package maidcafe

import (
	"strings"
	"testing"
)

func TestParseDaemonConfig(t *testing.T) {
	text := `
[daemon]
id = "d-1"
version = "0.9.2"
listen = "127.0.0.1:9750"
metricsSecret = "m-secret"
cloudUrl = "https://mkc.example"
cloudSecret = "c-secret"
cloudTransport = "grpc"
cloudGrpcTls = false
metricsInterval = "2m"
processesLimit = 80
runtimes = ["node", "python"]
managedContainers = ["web", "db"]

[daemon.terminal]
enabled = true
secret = "t-secret"
users = ["alice"]
allowRemote = true
maxSessions = 4

[daemon.terminal.relay]
enabled = true
users = ["bob"]
pollWait = "25s"

[daemon.files]
enabled = true
secret = "f-secret"
allowWrite = true
maxReadBytes = 1024

[daemon.agent]
enabled = true
secret = "a-secret"

[daemon.compose]
stacksPath = "/srv/stacks.json"
scanRoots = ["/srv"]
scanDepth = 3

[daemon.autoUpdate]
enabled = true
channel = "beta"

[daemon.modules]
enabled = ["metrics", "containers"]
disabled = ["agent"]

[daemon.priv]
helper = "/usr/local/libexec/maidkit-priv"
systemd = true
`
	cfg := ParseDaemonConfig(text)
	if cfg.ID != "d-1" || cfg.Port != 9750 || cfg.ListenHost != "127.0.0.1" || cfg.MetricsSecret != "m-secret" {
		t.Fatalf("daemon fields = %+v", cfg)
	}
	if cfg.CloudTransport != "grpc" || cfg.CloudGrpcTLS {
		t.Fatalf("cloud fields = %+v", cfg)
	}
	if cfg.MetricsInterval != "2m" || cfg.ProcessesLimit != 80 {
		t.Fatalf("intervals = %+v", cfg)
	}
	if len(cfg.Runtimes) != 2 || cfg.Runtimes[0] != "node" {
		t.Fatalf("runtimes = %+v", cfg.Runtimes)
	}
	if !cfg.TerminalEnabled || cfg.TerminalSecret != "t-secret" || !cfg.TerminalAllowRemote || cfg.TerminalMaxSessions != 4 {
		t.Fatalf("terminal = %+v", cfg)
	}
	if !cfg.RelayEnabled || cfg.RelayPollWait != "25s" {
		t.Fatalf("relay = %+v", cfg)
	}
	if !cfg.FilesEnabled || !cfg.FilesAllowWrite || cfg.FilesMaxRead != 1024 {
		t.Fatalf("files = %+v", cfg)
	}
	if !cfg.AgentEnabled || cfg.AgentSecret != "a-secret" {
		t.Fatalf("agent = %+v", cfg)
	}
	if cfg.ComposeScanDepth != 3 || len(cfg.ComposeScanRoots) != 1 || cfg.ComposeStacksPath != "/srv/stacks.json" {
		t.Fatalf("compose = %+v", cfg)
	}
	if !cfg.AutoUpdateEnabled || cfg.AutoUpdateChannel != "beta" {
		t.Fatalf("autoUpdate = %+v", cfg)
	}
	if len(cfg.ModulesEnabled) != 2 || len(cfg.ModulesDisabled) != 1 {
		t.Fatalf("modules = %+v %+v", cfg.ModulesEnabled, cfg.ModulesDisabled)
	}
	if !cfg.PrivSystemd || cfg.PrivHelper != "/usr/local/libexec/maidkit-priv" {
		t.Fatalf("priv = %+v", cfg)
	}
}

func TestPatchTomlTablePreservesUnknownContent(t *testing.T) {
	text := `# top comment
[daemon]
id = "d-1"
unknownKey = "keep me"
metricsSecret = "old"

[daemon.terminal]
enabled = false
`
	patched := PatchTomlTable(text, "daemon", map[string]any{
		"metricsSecret":     "new",
		"logsUploadEnabled": true,
		"managedContainers": []string{"web"},
		"processesLimit":    75,
	})
	if !strings.Contains(patched, "unknownKey = \"keep me\"") || !strings.Contains(patched, "# top comment") {
		t.Fatalf("patch dropped content:\n%s", patched)
	}
	if !strings.Contains(patched, `metricsSecret = "new"`) || !strings.Contains(patched, "logsUploadEnabled = true") {
		t.Fatalf("patch missing updates:\n%s", patched)
	}
	if !strings.Contains(patched, `managedContainers = ["web"]`) || !strings.Contains(patched, "processesLimit = 75") {
		t.Fatalf("patch missing appended keys:\n%s", patched)
	}
	if !strings.Contains(patched, "[daemon.terminal]\nenabled = false") {
		t.Fatalf("other table changed:\n%s", patched)
	}
	cfg := ParseDaemonConfig(patched)
	if cfg.MetricsSecret != "new" || !cfg.LogsUploadEnabled || cfg.ProcessesLimit != 75 || len(cfg.ManagedContainers) != 1 {
		t.Fatalf("reparsed = %+v", cfg)
	}
}

func TestPatchTomlTableAppendsMissingTable(t *testing.T) {
	patched := PatchTomlTable("[daemon]\nid = \"x\"\n", "daemon.terminal", map[string]any{
		"enabled": true,
		"secret":  "s3",
	})
	cfg := ParseDaemonConfig(patched)
	if !cfg.TerminalEnabled || cfg.TerminalSecret != "s3" || cfg.ID != "x" {
		t.Fatalf("parse = %+v\n%s", cfg, patched)
	}
}

func TestBuildUploadsPatchScript(t *testing.T) {
	script := BuildUploadsPatchScript(true, false, []string{"web"}, []string{"app"})
	for _, want := range []string{"statusUploadEnabled", "logsUploadEnabled", "managedContainers", "managedComposes", "systemctl reload maidcafe-daemon"} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
}
