package model

import "testing"

func TestDeploymentResourceKindMapping(t *testing.T) {
	cases := map[string]DeploymentResourceKind{
		"server":         DeploymentResourceServer,
		"serverFolder":   DeploymentResourceServerFolder,
		"container":      DeploymentResourceContainer,
		"compose":        DeploymentResourceCompose,
		"webServer":      DeploymentResourceWebServer,
		"firewallRule":   DeploymentResourceFirewallRule,
		"systemdService": DeploymentResourceSystemdService,
		"database":       DeploymentResourceDatabase,
		"other":          DeploymentResourceOther,
		"futureKind":     DeploymentResourceOther,
		"":               DeploymentResourceOther,
	}
	for raw, want := range cases {
		if got := DeploymentResourceKindFromID(raw); got != want {
			t.Errorf("kind %q => %q, want %q", raw, got, want)
		}
	}
	if len(DeploymentResourceKinds) != 9 {
		t.Fatalf("canonical kinds = %d", len(DeploymentResourceKinds))
	}
	if DeploymentResourceCompose.Label() != "Compose" ||
		DeploymentResourceSystemdService.Label() != "Systemd" ||
		DeploymentResourceOther.Label() != "Other" {
		t.Fatalf("unexpected labels")
	}
}

func TestDeploymentConfigSummary(t *testing.T) {
	// First three relevant fields in Flutter order; compose_project is
	// labelled "project".
	config := map[string]any{
		"compose_project": "web",
		"directory":       "/srv/web",
		"runtime":         "docker",
		"scope":           "user",
		"unit":            "nginx",
	}
	want := "project: web · /srv/web · docker"
	if got := DeploymentConfigSummary(config); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	// Empty values are skipped and order follows path/container first.
	config = map[string]any{
		"path":      " /var/www ",
		"container": "",
		"owner":     42.0,
		"runtime":   true,
	}
	want = "/var/www · true · 42"
	if got := DeploymentConfigSummary(config); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	if got := DeploymentConfigSummary(map[string]any{}); got != "" {
		t.Fatalf("empty summary = %q", got)
	}
	resource := DeploymentResource{Configuration: map[string]any{"adapter_id": "abc"}}
	if got := resource.ConfigurationSummary(); got != "adapter: abc" {
		t.Fatalf("resource summary = %q", got)
	}
}

func TestDeploymentConfigEncodeDecode(t *testing.T) {
	encoded := EncodeDeploymentConfig(map[string]any{
		"compose_project": "web",
		"directory":       "/srv/web",
		"nested":          map[string]any{"n": 1.0},
	})
	if encoded != `{"compose_project":"web","directory":"/srv/web","nested":{"n":1}}` {
		t.Fatalf("encoded = %s", encoded)
	}
	decoded := DecodeDeploymentConfig(encoded)
	if decoded["compose_project"] != "web" {
		t.Fatalf("decoded = %#v", decoded)
	}
	if got := DecodeDeploymentConfig("not json"); len(got) != 0 {
		t.Fatalf("invalid decoded = %#v", got)
	}
	if got := DecodeDeploymentConfig(`[1,2]`); len(got) != 0 {
		t.Fatalf("non-object decoded = %#v", got)
	}
	if EncodeDeploymentConfig(nil) != "{}" {
		t.Fatal("nil config should encode as {}")
	}
}
