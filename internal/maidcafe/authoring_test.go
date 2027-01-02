package maidcafe

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func decodeDeployedSnippets(script string) map[string]string {
	pattern := regexp.MustCompile(`printf '%s' '([A-Za-z0-9+/=]+)' \| base64 -d > "\$_tmp"\ninstall -o [^\n]+ "\$_tmp" (/\S+)`)
	out := map[string]string{}
	for _, match := range pattern.FindAllStringSubmatch(script, -1) {
		raw, err := base64.StdEncoding.DecodeString(match[1])
		if err != nil {
			continue
		}
		out[match[2]] = string(raw)
	}
	return out
}

func TestActionAuthoringFragmentsAndScripts(t *testing.T) {
	defs := []ActionDefinition{
		{
			Name: "deploy", Script: "echo {{ target }}\necho {{target}}", Enabled: true,
			NotifyOnSuccess: true, DisplayName: "Deploy \"web\"", WorkingDirectory: "/srv/web",
			User: "deploy", ScriptTimeout: "2m", Environment: map[string]string{"B": "two", "A": "one"},
		},
		{Name: "backup", Script: "#!/bin/bash\necho backup", Enabled: false},
	}
	if err := ValidateActionDefinitions(defs); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if vars := ActionTemplateVariables(defs[0].Script); len(vars) != 1 || vars[0] != "target" {
		t.Fatalf("template vars = %+v", vars)
	}
	fragment := ActionFragment(defs[0])
	for _, want := range []string{
		`name = "deploy"`, `command = "/etc/maidcafe/actions/deploy.sh"`, `script = true`,
		`enabled = true`, `notifyOnSuccess = true`, `notifyOnFailure = false`,
		`displayName = "Deploy \"web\""`, `cwd = "/srv/web"`, `user = "deploy"`,
		`timeout = "2m"`, `env = ["A=one", "B=two"]`,
	} {
		if !strings.Contains(fragment, want) {
			t.Errorf("fragment missing %q:\n%s", want, fragment)
		}
	}
	parsed := ParseActionFragment(fragment)
	if parsed.Name != "deploy" || parsed.Script != "" || !parsed.Enabled || !parsed.NotifyOnSuccess ||
		parsed.DisplayName != `Deploy "web"` || parsed.WorkingDirectory != "/srv/web" ||
		parsed.User != "deploy" || parsed.ScriptTimeout != "2m" ||
		parsed.Environment["A"] != "one" || parsed.Environment["B"] != "two" {
		t.Fatalf("parsed fragment = %+v", parsed)
	}

	if got := ActionRunAsUsers(defs); len(got) != 1 || got[0] != "deploy" {
		t.Fatalf("run-as users = %+v", got)
	}

	script := BuildActionScriptsScript(defs, false, ActionRunAsUsers(defs))
	deployed := decodeDeployedSnippets(script)
	if len(deployed) != 4 {
		t.Fatalf("deployed files = %+v\nscript:\n%s", deployed, script)
	}
	if got := deployed["/etc/maidcafe/actions/deploy.sh"]; got != "#!/bin/sh\necho {{ target }}\necho {{target}}" {
		t.Fatalf("deploy script = %q", got)
	}
	if got := deployed["/etc/maidcafe/actions/backup.sh"]; got != "#!/bin/bash\necho backup" {
		t.Fatalf("backup script = %q", got)
	}
	if got := deployed["/etc/maidcafe/actions/deploy.toml"]; got != fragment {
		t.Fatalf("deploy fragment mismatch:\n%q\n%q", got, fragment)
	}
	for _, want := range []string{
		`install -d -o root -g maidcafe -m 0770 /etc/maidcafe/actions/run`,
		`rm -f "$f"`,
		`/etc/maidcafe/actions/deploy.sh`,
		`/etc/sudoers.d/maidcafe-actions`,
		`NOPASSWD: /etc/maidcafe/actions/run/*, /etc/maidcafe/actions/*`,
		`visudo -cf`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("scripts script missing %q:\n%s", want, script)
		}
	}
	plain := BuildActionScriptsScript(defs, false, nil)
	if !strings.Contains(plain, "rm -f /etc/sudoers.d/maidcafe-actions") {
		t.Fatalf("empty run-as must remove stale sudoers:\n%s", plain)
	}
	if strings.Contains(plain, "visudo") {
		t.Fatalf("empty run-as must not require visudo:\n%s", plain)
	}
	stdioScript := BuildActionScriptsScript([]ActionDefinition{{Name: "x", Script: "echo hi", Enabled: true}}, true, nil)
	if !strings.Contains(stdioScript, "-m 0755") || !strings.Contains(stdioScript, "-m 0644") {
		t.Fatalf("stdio modes missing:\n%s", stdioScript)
	}
}

func TestParseActionDefinitionsFromBundle(t *testing.T) {
	fullConfig := `[daemon]
id = "d-1"

[[daemon.actions]]
name = "legacy"
command = "/etc/maidcafe/actions/legacy.sh"
script = true
enabled = true
`
	bundle := ConfigBundle{
		FullConfig: fullConfig,
		ActionConfigs: map[string]string{
			"deploy": `name = "deploy"
command = "/etc/maidcafe/actions/deploy.sh"
script = true
enabled = true
env = [
  "A=one",
  "B=two",
]
`,
		},
		ActionScripts: map[string]string{
			"deploy": "#!/bin/sh\necho deploy\n",
			"legacy": "#!/bin/sh\necho legacy\n",
		},
	}
	defs := ParseActionDefinitions(bundle)
	if len(defs) != 2 || defs[0].Name != "deploy" || defs[1].Name != "legacy" {
		t.Fatalf("defs = %+v", defs)
	}
	if defs[0].Environment["A"] != "one" || defs[0].Environment["B"] != "two" || defs[0].Script != "#!/bin/sh\necho deploy\n" {
		t.Fatalf("deploy def = %+v", defs[0])
	}
	if defs[1].Script != "#!/bin/sh\necho legacy\n" {
		t.Fatalf("legacy def = %+v", defs[1])
	}
	if !ActionDefinitionsEqual(defs, CloneActionDefinitions(defs)) {
		t.Fatal("clone should compare equal")
	}
	changed := CloneActionDefinitions(defs)
	changed[0].Environment["A"] = "changed"
	if ActionDefinitionsEqual(defs, changed) {
		t.Fatal("environment change must be detected")
	}
}

func TestActionValidationRejectsBadInput(t *testing.T) {
	base := ActionDefinition{Name: "backup", Script: "echo ok"}
	for _, mutate := range []func(*ActionDefinition){
		func(d *ActionDefinition) { d.Name = "bad name" },
		func(d *ActionDefinition) { d.Script = "  " },
		func(d *ActionDefinition) { d.WorkingDirectory = "relative" },
		func(d *ActionDefinition) { d.User = "9bad" },
		func(d *ActionDefinition) { d.ScriptTimeout = "soon" },
		func(d *ActionDefinition) { d.Environment = map[string]string{"BAD KEY": "1"} },
	} {
		d := base
		mutate(&d)
		if err := ValidateActionDefinition(d); err == nil {
			t.Fatalf("expected validation error for %+v", d)
		}
	}
	if err := ValidateActionDefinition(ActionDefinition{Name: "ok", Script: "echo", ScriptTimeout: "1h30m"}); err != nil {
		t.Fatalf("valid duration rejected: %v", err)
	}
	if err := ValidateActionDefinitions([]ActionDefinition{base, base}); err == nil {
		t.Fatal("duplicate action names must be rejected")
	}
}

func TestAlarmFragmentsAndValidation(t *testing.T) {
	cpu := Alarm{Kind: "cpu_percent", Threshold: 90, Enabled: true, CooldownSeconds: 300}
	web := Alarm{Kind: "container_down", Target: "web", Enabled: true, CooldownSeconds: 120}
	if got := AlarmSlug(cpu); got != "cpu_percent" {
		t.Fatalf("cpu slug = %q", got)
	}
	if got := AlarmSlug(web); got != "container_down_web" {
		t.Fatalf("container slug = %q", got)
	}
	fragment := TomlAlarmFragment(web)
	for _, want := range []string{
		`kind = "container_down"`, `target = "web"`, `threshold = 0.00`, `enabled = true`, `cooldownSeconds = 120`,
	} {
		if !strings.Contains(fragment, want) {
			t.Errorf("alarm fragment missing %q:\n%s", want, fragment)
		}
	}
	parsed := ParseAlarmFragment(fragment)
	if parsed.Kind != "container_down" || parsed.Target != "web" || parsed.CooldownSeconds != 120 || !parsed.Enabled {
		t.Fatalf("parsed alarm = %+v", parsed)
	}
	alarms := []Alarm{cpu, web}
	if err := ValidateAlarms(alarms); err != nil {
		t.Fatalf("validate alarms: %v", err)
	}
	script := BuildAlarmFragmentsScript(alarms, false)
	deployed := decodeDeployedSnippets(script)
	if len(deployed) != 2 {
		t.Fatalf("deployed alarms = %+v\n%s", deployed, script)
	}
	if got := deployed["/etc/maidcafe/alarms/cpu_percent.toml"]; got != TomlAlarmFragment(cpu) {
		t.Fatalf("cpu fragment = %q", got)
	}
	if got := deployed["/etc/maidcafe/alarms/container_down_web.toml"]; got != fragment {
		t.Fatalf("container fragment = %q", got)
	}
	if !strings.Contains(script, `rm -f "$f"`) || !strings.Contains(script, `"/etc/maidcafe/alarms/cpu_percent.toml"`) {
		t.Fatalf("alarm script stale cleanup missing:\n%s", script)
	}
	if err := ValidateAlarm(Alarm{Kind: "cpu_percent", Threshold: 120, CooldownSeconds: 60}); err == nil {
		t.Fatal("threshold > 100 must be rejected")
	}
	if err := ValidateAlarm(Alarm{Kind: "cpu_percent", Threshold: 50}); err == nil {
		t.Fatal("zero cooldown must be rejected")
	}
	if err := ValidateAlarms([]Alarm{cpu, cpu}); err == nil {
		t.Fatal("duplicate alarm slugs must be rejected")
	}
}

func TestConfigReadOutputParsing(t *testing.T) {
	fullConfig := "[daemon]\nid = \"d-1\"\n"
	fragment := "name = \"deploy\"\ncommand = \"/etc/maidcafe/actions/deploy.sh\"\nscript = true\nenabled = true\n"
	scriptBody := "#!/bin/sh\necho hi\n"
	alarmFragment := "kind = \"cpu_percent\"\nthreshold = 80\n"
	output := "[daemon]\nid = \"d-1\"\n" +
		"\n" + ConfigFullMarker + "\n" + hex.EncodeToString([]byte(fullConfig)) + "\n" +
		ConfigActionConfigsMarker + "\n###FILE:deploy.toml###\n" + hex.EncodeToString([]byte(fragment)) + "\n" +
		ConfigAlarmConfigsMarker + "\n###FILE:cpu_percent.toml###\n" + hex.EncodeToString([]byte(alarmFragment)) + "\n" +
		ConfigActionScriptsMarker + "\n###FILE:deploy.sh###\n" + hex.EncodeToString([]byte(scriptBody)) + "\n"
	bundle := ParseConfigReadOutput(output)
	if bundle.FullConfig != fullConfig {
		t.Fatalf("full config = %q", bundle.FullConfig)
	}
	if bundle.ActionConfigs["deploy"] != fragment {
		t.Fatalf("action configs = %+v", bundle.ActionConfigs)
	}
	if bundle.AlarmConfigs["cpu_percent"] != alarmFragment {
		t.Fatalf("alarm configs = %+v", bundle.AlarmConfigs)
	}
	if bundle.ActionScripts["deploy"] != scriptBody {
		t.Fatalf("action scripts = %+v", bundle.ActionScripts)
	}
	defs := ParseActionDefinitions(bundle)
	if len(defs) != 1 || defs[0].Name != "deploy" || defs[0].Script != scriptBody {
		t.Fatalf("defs = %+v", defs)
	}
	readScript := ConfigReadScript()
	for _, want := range []string{ConfigFullMarker, ConfigActionConfigsMarker, ConfigAlarmConfigsMarker, ConfigActionScriptsMarker, "/etc/maidcafe/actions/*.sh"} {
		if !strings.Contains(readScript, want) {
			t.Errorf("read script missing %q", want)
		}
	}
}

func TestSystemdLogsCommand(t *testing.T) {
	cmd := SystemdLogsCommand(DaemonUnit, 200)
	if cmd != "journalctl -u 'maidcafe-daemon.service' -n 200 --no-pager -o short-iso" {
		t.Fatalf("logs command = %q", cmd)
	}
	if cmd := SystemdLogsCommand("", 5000); !strings.Contains(cmd, "-n 2000") {
		t.Fatalf("line clamp failed: %q", cmd)
	}
}

func TestSendTestNotification(t *testing.T) {
	var gotPath, gotMethod, gotAuth, gotSig string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		gotSig = r.Header.Get("X-MaidCafe-Signature")
		gotBody, _ = ioReadAll(r)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	client, err := OpenDirect(context.Background(), srv.URL, "ops-secret")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.SendTestNotification(context.Background()); err != nil {
		t.Fatalf("send test notification: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/notifications/test" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotAuth != "Bearer ops-secret" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotSig != Signature("ops-secret", gotBody) {
		t.Fatalf("signature = %q body=%q", gotSig, gotBody)
	}
}

func ioReadAll(r *http.Request) ([]byte, error) {
	return io.ReadAll(r.Body)
}

func TestFileRootCloneAndEquality(t *testing.T) {
	root := FileRoot{Path: "/etc/nginx", Privileged: true, Profile: "nginx", Modes: []string{"0644", "0640"}}
	clone := root.Clone()
	clone.Modes[0] = "0600"
	if root.Modes[0] != "0644" {
		t.Fatalf("clone mutated original modes: %+v", root.Modes)
	}
	if FileRootsEqual([]FileRoot{root}, []FileRoot{clone}) {
		t.Fatal("changed modes must not compare equal")
	}
	if !FileRootsEqual([]FileRoot{{Path: "/srv"}}, []FileRoot{{Path: "/srv", Modes: []string{"0644", "0640"}}}) {
		t.Fatal("normalized roots should compare equal")
	}
	if err := ValidateAlarm(Alarm{Kind: "container_down", Target: "../../etc", CooldownSeconds: 60}); err == nil {
		t.Fatal("alarm target path traversal must be rejected")
	}
}
