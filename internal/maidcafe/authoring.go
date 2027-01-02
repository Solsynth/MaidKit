package maidcafe

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// DaemonUnit is the systemd unit MaidKit installs for the MaidCafe daemon.
const DaemonUnit = "maidcafe-daemon.service"

// SystemdLogsCommand returns the journalctl command that prints the recent
// daemon journal lines used by the daemon logs view.
func SystemdLogsCommand(unit string, lines int) string {
	unit = strings.TrimSpace(unit)
	if unit == "" {
		unit = DaemonUnit
	}
	if lines <= 0 {
		lines = 200
	}
	if lines > 2000 {
		lines = 2000
	}
	return "journalctl -u " + shellQuote(unit) + " -n " + strconv.Itoa(lines) + " --no-pager -o short-iso"
}

// SendTestNotification asks the daemon to push a test notification through
// the cloud notification pipeline. The daemon acknowledges asynchronously
// with 2xx and no JSON body.
func (c *Client) SendTestNotification(ctx context.Context) error {
	_, err := c.PostSigned(ctx, "/api/v1/notifications/test", nil)
	return err
}

// ActionDefinition is the editable definition of a daemon action script, as
// deployed to /etc/maidcafe/actions/<name>.sh and <name>.toml. The daemon's
// runtime action list (GET /api/v1/actions) is separate: it reports the live
// parameters and description, while this carries the authored script body.
type ActionDefinition struct {
	Name             string
	Script           string
	Enabled          bool
	NotifyOnSuccess  bool
	NotifyOnFailure  bool
	DisplayName      string
	WorkingDirectory string
	User             string
	ScriptTimeout    string
	Environment      map[string]string
}

// ActionScriptPath is the absolute path of an action's deployed script body.
func ActionScriptPath(name string) string {
	return "/etc/maidcafe/actions/" + strings.TrimSpace(name) + ".sh"
}

// CloneActionDefinitions returns a deep copy of defs.
func CloneActionDefinitions(defs []ActionDefinition) []ActionDefinition {
	if defs == nil {
		return nil
	}
	out := make([]ActionDefinition, len(defs))
	for i, def := range defs {
		out[i] = def
		if def.Environment != nil {
			out[i].Environment = make(map[string]string, len(def.Environment))
			for k, v := range def.Environment {
				out[i].Environment[k] = v
			}
		}
	}
	return out
}

// ActionDefinitionsEqual reports whether two action lists carry the same
// definitions, including environment maps.
func ActionDefinitionsEqual(a, b []ActionDefinition) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if strings.TrimSpace(x.Name) != strings.TrimSpace(y.Name) ||
			x.Script != y.Script || x.Enabled != y.Enabled ||
			x.NotifyOnSuccess != y.NotifyOnSuccess || x.NotifyOnFailure != y.NotifyOnFailure ||
			strings.TrimSpace(x.DisplayName) != strings.TrimSpace(y.DisplayName) ||
			strings.TrimSpace(x.WorkingDirectory) != strings.TrimSpace(y.WorkingDirectory) ||
			strings.TrimSpace(x.User) != strings.TrimSpace(y.User) ||
			strings.TrimSpace(x.ScriptTimeout) != strings.TrimSpace(y.ScriptTimeout) ||
			len(x.Environment) != len(y.Environment) {
			return false
		}
		for k, v := range x.Environment {
			if yv, ok := y.Environment[k]; !ok || yv != v {
				return false
			}
		}
	}
	return true
}

var (
	actionNamePattern     = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	actionUserPattern     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	actionEnvKeyPattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	actionDurationPattern = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$`)
	actionTemplatePattern = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
)

// ActionTemplateVariables extracts the {{ name }} template variables a script
// references, in first appearance order and deduplicated.
func ActionTemplateVariables(script string) []string {
	seen := map[string]bool{}
	var out []string
	for _, match := range actionTemplatePattern.FindAllStringSubmatch(script, -1) {
		name := strings.TrimSpace(match[1])
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// ValidateActionDefinition checks one authored action before it is deployed.
func ValidateActionDefinition(def ActionDefinition) error {
	name := strings.TrimSpace(def.Name)
	if name == "" || !actionNamePattern.MatchString(name) {
		return fmt.Errorf("action name %q may only contain letters, digits, dots, underscores and hyphens", name)
	}
	if strings.TrimSpace(def.Script) == "" {
		return fmt.Errorf("action %q needs a script body", name)
	}
	if cwd := strings.TrimSpace(def.WorkingDirectory); cwd != "" && !strings.HasPrefix(cwd, "/") {
		return fmt.Errorf("action %q working directory must be an absolute path", name)
	}
	if user := strings.TrimSpace(def.User); user != "" && !actionUserPattern.MatchString(user) {
		return fmt.Errorf("action %q run-as user is invalid", name)
	}
	if timeout := strings.TrimSpace(def.ScriptTimeout); timeout != "" && !actionDurationPattern.MatchString(timeout) {
		return fmt.Errorf("action %q timeout must be a duration like 30s or 2m", name)
	}
	for key := range def.Environment {
		if !actionEnvKeyPattern.MatchString(key) {
			return fmt.Errorf("action %q environment key %q is invalid", name, key)
		}
	}
	return nil
}

// ValidateActionDefinitions validates every action and rejects duplicate names.
func ValidateActionDefinitions(defs []ActionDefinition) error {
	seen := map[string]bool{}
	for _, def := range defs {
		if err := ValidateActionDefinition(def); err != nil {
			return err
		}
		name := strings.TrimSpace(def.Name)
		if seen[name] {
			return fmt.Errorf("action %q is defined more than once", name)
		}
		seen[name] = true
	}
	return nil
}

// ActionFragment renders the <name>.toml fragment for one action.
func ActionFragment(def ActionDefinition) string {
	name := strings.TrimSpace(def.Name)
	var b strings.Builder
	b.WriteString("name = " + TomlString(name) + "\n")
	b.WriteString("command = " + TomlString(ActionScriptPath(name)) + "\n")
	b.WriteString("script = true\n")
	b.WriteString(fmt.Sprintf("enabled = %t\n", def.Enabled))
	b.WriteString(fmt.Sprintf("notifyOnSuccess = %t\n", def.NotifyOnSuccess))
	b.WriteString(fmt.Sprintf("notifyOnFailure = %t\n", def.NotifyOnFailure))
	if v := strings.TrimSpace(def.DisplayName); v != "" {
		b.WriteString("displayName = " + TomlString(v) + "\n")
	}
	if v := strings.TrimSpace(def.WorkingDirectory); v != "" {
		b.WriteString("cwd = " + TomlString(v) + "\n")
	}
	if v := strings.TrimSpace(def.User); v != "" {
		b.WriteString("user = " + TomlString(v) + "\n")
	}
	if v := strings.TrimSpace(def.ScriptTimeout); v != "" {
		b.WriteString("timeout = " + TomlString(v) + "\n")
	}
	if len(def.Environment) > 0 {
		entries := make([]string, 0, len(def.Environment))
		for k, v := range def.Environment {
			entries = append(entries, k+"="+v)
		}
		sort.Strings(entries)
		parts := make([]string, len(entries))
		for i, entry := range entries {
			parts[i] = TomlString(entry)
		}
		b.WriteString("env = [" + strings.Join(parts, ", ") + "]\n")
	}
	return b.String()
}

// ActionFragments maps each action name to its <name>.toml fragment.
func ActionFragments(defs []ActionDefinition) map[string]string {
	out := make(map[string]string, len(defs))
	for _, def := range defs {
		name := strings.TrimSpace(def.Name)
		out[name] = ActionFragment(def)
	}
	return out
}

// ActionRunAsUsers returns the distinct accounts actions switch to, sorted.
func ActionRunAsUsers(defs []ActionDefinition) []string {
	set := map[string]bool{}
	for _, def := range defs {
		if user := strings.TrimSpace(def.User); user != "" {
			set[user] = true
		}
	}
	out := make([]string, 0, len(set))
	for user := range set {
		out = append(out, user)
	}
	sort.Strings(out)
	return out
}

func parseFlatToml(block string) map[string]any {
	fields := map[string]any{}
	pendingKey := ""
	var pending strings.Builder
	commit := func() {
		if pendingKey == "" {
			return
		}
		fields[pendingKey] = parseTomlValue(strings.TrimSpace(pending.String()))
		pendingKey = ""
		pending.Reset()
	}
	for _, rawLine := range strings.Split(strings.ReplaceAll(block, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(stripTOMLComment(rawLine))
		if pendingKey != "" {
			if line != "" {
				pending.WriteString(" ")
				pending.WriteString(line)
			}
			if arrayBalanced(pending.String()) {
				commit()
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		raw = strings.TrimSpace(raw)
		if strings.HasPrefix(raw, "[") && !arrayBalanced(raw) {
			pendingKey = key
			pending.WriteString(raw)
			continue
		}
		fields[key] = parseTomlValue(raw)
	}
	if pendingKey != "" {
		commit()
	}
	return fields
}

func flatString(fields map[string]any, key string) string {
	v, ok := fields[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}

func flatBool(fields map[string]any, key string, def bool) bool {
	v, ok := fields[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "yes", "1":
			return true
		case "false", "no", "0":
			return false
		}
	}
	return def
}

func flatStringSlice(v any) []string {
	switch x := v.(type) {
	case []string:
		return append([]string(nil), x...)
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		if strings.TrimSpace(x) == "" {
			return nil
		}
		return []string{x}
	}
	return nil
}

func parseActionBlock(block, fallbackName string) ActionDefinition {
	fields := parseFlatToml(block)
	def := ActionDefinition{
		Name:             flatString(fields, "name"),
		Enabled:          flatBool(fields, "enabled", true),
		NotifyOnSuccess:  flatBool(fields, "notifyOnSuccess", false),
		NotifyOnFailure:  flatBool(fields, "notifyOnFailure", false),
		DisplayName:      flatString(fields, "displayName"),
		WorkingDirectory: flatString(fields, "cwd"),
		User:             flatString(fields, "user"),
		ScriptTimeout:    flatString(fields, "timeout"),
	}
	if def.Name == "" {
		def.Name = strings.TrimSpace(fallbackName)
	}
	if env := flatStringSlice(fields["env"]); len(env) > 0 {
		def.Environment = map[string]string{}
		for _, entry := range env {
			key, value, ok := strings.Cut(entry, "=")
			if !ok {
				continue
			}
			if key = strings.TrimSpace(key); key != "" {
				def.Environment[key] = value
			}
		}
	}
	return def
}

// ParseActionFragment parses one flat <name>.toml action fragment.
func ParseActionFragment(fragment string) ActionDefinition {
	return parseActionBlock(fragment, "")
}

// ParseInlineActionDefinitions parses legacy [[daemon.actions]] blocks from a
// daemon configuration.
func ParseInlineActionDefinitions(config string) []ActionDefinition {
	var defs []ActionDefinition
	lines := strings.Split(strings.ReplaceAll(config, "\r\n", "\n"), "\n")
	inBlock := false
	var block strings.Builder
	flush := func() {
		if !inBlock {
			return
		}
		text := block.String()
		fields := parseFlatToml(text)
		if flatString(fields, "name") != "" && flatString(fields, "command") != "" {
			defs = append(defs, parseActionBlock(text, ""))
		}
		block.Reset()
		inBlock = false
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(stripTOMLComment(line))
		if strings.HasPrefix(trimmed, "[[") && strings.HasSuffix(trimmed, "]]") {
			flush()
			if strings.TrimSpace(trimmed[2:len(trimmed)-2]) == "daemon.actions" {
				inBlock = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			flush()
			continue
		}
		if inBlock {
			block.WriteString(line)
			block.WriteString("\n")
		}
	}
	flush()
	return defs
}

// ConfigBundle is the daemon configuration and deployed fragment/script
// payload read back over SSH.
type ConfigBundle struct {
	DaemonSection string
	FullConfig    string
	ActionConfigs map[string]string
	AlarmConfigs  map[string]string
	ActionScripts map[string]string
}

// Markers separating the parts of ConfigReadScript output.
const (
	ConfigFullMarker          = "###MAIDKIT-FULL-CONFIG###"
	ConfigActionConfigsMarker = "###MAIDKIT-ACTION-CONFIGS###"
	ConfigAlarmConfigsMarker  = "###MAIDKIT-ALARM-CONFIGS###"
	ConfigActionScriptsMarker = "###MAIDKIT-ACTION-SCRIPTS###"
)

// ConfigReadScript reads the daemon config section, the full config text,
// every action/alarm fragment and every deployed action script. Files are
// hex-encoded so arbitrary script content round-trips verbatim.
func ConfigReadScript() string {
	return `awk '
  /^\[daemon\]/{section="daemon"; next}
  /^\[\[/{if (section=="daemon" && $0=="[[daemon.actions]]") {section="actions"; next}}
  /^\[/{section=""; next}
  section!=""{print}
' /etc/maidcafe/config.toml 2>/dev/null || true
printf '\n` + ConfigFullMarker + `\n'
od -An -tx1 -v < /etc/maidcafe/config.toml 2>/dev/null | tr -d ' \n'
printf '\n'
printf '` + ConfigActionConfigsMarker + `\n'
ls /etc/maidcafe/actions/*.toml 2>/dev/null | while IFS= read -r f; do
  [ -f "$f" ] || continue
  printf '###FILE:%s###\n' "$(basename "$f")"
  od -An -tx1 -v < "$f" 2>/dev/null | tr -d ' \n'
  printf '\n'
done
printf '` + ConfigAlarmConfigsMarker + `\n'
ls /etc/maidcafe/alarms/*.toml 2>/dev/null | while IFS= read -r f; do
  [ -f "$f" ] || continue
  printf '###FILE:%s###\n' "$(basename "$f")"
  od -An -tx1 -v < "$f" 2>/dev/null | tr -d ' \n'
  printf '\n'
done
printf '` + ConfigActionScriptsMarker + `\n'
ls /etc/maidcafe/actions/*.sh 2>/dev/null | while IFS= read -r f; do
  [ -f "$f" ] || continue
  printf '###FILE:%s###\n' "$(basename "$f")"
  od -An -tx1 -v < "$f" 2>/dev/null | tr -d ' \n'
  printf '\n'
done`
}

func decodeHexText(hexText string) string {
	var cleaned strings.Builder
	cleaned.Grow(len(hexText))
	for _, r := range hexText {
		switch r {
		case ' ', '\t', '\r', '\n':
			continue
		}
		cleaned.WriteRune(r)
	}
	raw := cleaned.String()
	if raw == "" {
		return ""
	}
	data, err := hex.DecodeString(raw)
	if err != nil {
		return ""
	}
	return string(data)
}

func parseHexFiles(blob, ext string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(blob) == "" {
		return out
	}
	pattern := regexp.MustCompile(`(?s)###FILE:([A-Za-z0-9._-]+)\.` + regexp.QuoteMeta(strings.TrimPrefix(ext, ".")) + `###\n([0-9a-fA-F]*)`)
	for _, match := range pattern.FindAllStringSubmatch(blob, -1) {
		name, hexText := match[1], match[2]
		if hexText == "" {
			continue
		}
		text := decodeHexText(hexText)
		if text == "" && hexText != "" {
			continue
		}
		out[name] = text
	}
	return out
}

// ParseConfigReadOutput decodes ConfigReadScript's output into a ConfigBundle.
func ParseConfigReadOutput(output string) ConfigBundle {
	output = strings.ReplaceAll(output, "\r\n", "\n")
	idxFull := strings.Index(output, ConfigFullMarker)
	idxActions := strings.Index(output, ConfigActionConfigsMarker)
	idxAlarms := strings.Index(output, ConfigAlarmConfigsMarker)
	idxScripts := strings.Index(output, ConfigActionScriptsMarker)
	indexes := []int{idxFull, idxActions, idxAlarms, idxScripts}
	section := func(idx int, marker string) string {
		if idx < 0 {
			return ""
		}
		start := idx + len(marker)
		if start < len(output) && output[start] == '\n' {
			start++
		}
		end := len(output)
		for _, other := range indexes {
			if other > idx && other < end {
				end = other
			}
		}
		return output[start:end]
	}
	bundle := ConfigBundle{
		DaemonSection: output,
		ActionConfigs: map[string]string{},
		AlarmConfigs:  map[string]string{},
		ActionScripts: map[string]string{},
	}
	if idxFull >= 0 {
		bundle.DaemonSection = output[:idxFull]
		bundle.FullConfig = decodeHexText(section(idxFull, ConfigFullMarker))
	}
	bundle.ActionConfigs = parseHexFiles(section(idxActions, ConfigActionConfigsMarker), ".toml")
	bundle.AlarmConfigs = parseHexFiles(section(idxAlarms, ConfigAlarmConfigsMarker), ".toml")
	bundle.ActionScripts = parseHexFiles(section(idxScripts, ConfigActionScriptsMarker), ".sh")
	return bundle
}

// ParseActionDefinitions combines deployed action fragments (or legacy inline
// blocks) with their deployed script bodies, sorted by name.
func ParseActionDefinitions(bundle ConfigBundle) []ActionDefinition {
	byName := map[string]ActionDefinition{}
	inlineSource := bundle.FullConfig
	if strings.TrimSpace(inlineSource) == "" {
		inlineSource = bundle.DaemonSection
	}
	for _, def := range ParseInlineActionDefinitions(inlineSource) {
		name := strings.TrimSpace(def.Name)
		if name == "" {
			continue
		}
		byName[name] = def
	}
	names := make([]string, 0, len(bundle.ActionConfigs))
	for name := range bundle.ActionConfigs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, key := range names {
		def := parseActionBlock(bundle.ActionConfigs[key], key)
		name := strings.TrimSpace(def.Name)
		if name == "" {
			name = key
			def.Name = name
		}
		if script, ok := bundle.ActionScripts[name]; ok {
			def.Script = script
		} else if script, ok := bundle.ActionScripts[key]; ok {
			def.Script = script
		}
		byName[name] = def
	}
	for name, def := range byName {
		if def.Script == "" {
			if script, ok := bundle.ActionScripts[name]; ok {
				def.Script = script
				byName[name] = def
			}
		}
	}
	all := make([]string, 0, len(byName))
	for name := range byName {
		all = append(all, name)
	}
	sort.Strings(all)
	out := make([]ActionDefinition, 0, len(all))
	for _, name := range all {
		out = append(out, byName[name])
	}
	return out
}

// BuildActionScriptsScript builds the privileged script that deploys action
// scripts and fragments to /etc/maidcafe/actions, removes stale files and
// installs the sudoers rule for any run-as users.
func BuildActionScriptsScript(defs []ActionDefinition, stdio bool, runAsUsers []string) string {
	var b strings.Builder
	group := "maidcafe"
	fileMode := "0750"
	fragmentMode := "0640"
	if stdio {
		group = "root"
		fileMode = "0755"
		fragmentMode = "0644"
	}
	stdOwner := `"${SUDO_USER:-$(id -un)}"`
	if len(runAsUsers) > 0 {
		dirGroup := "maidcafe"
		dirOwner := "root"
		chown := "root:maidcafe"
		if stdio {
			dirGroup = "root"
			dirOwner = stdOwner
			chown = stdOwner
		}
		b.WriteString("chown " + chown + " /etc/maidcafe/actions 2>/dev/null || true\n")
		b.WriteString("chmod 0770 /etc/maidcafe/actions\n")
		b.WriteString("install -d -o " + dirOwner + " -g " + dirGroup + " -m 0770 /etc/maidcafe/actions\n")
		b.WriteString("install -d -o " + dirOwner + " -g " + dirGroup + " -m 0770 /etc/maidcafe/actions/run\n")
	} else {
		b.WriteString("install -d -o root -g root -m 0755 /etc/maidcafe/actions\n")
	}
	var keepChecks []string
	for _, def := range defs {
		name := strings.TrimSpace(def.Name)
		if name == "" {
			continue
		}
		body := def.Script
		if !strings.HasPrefix(body, "#!") {
			body = "#!/bin/sh\n" + body
		}
		encodedScript := base64.StdEncoding.EncodeToString([]byte(body))
		b.WriteString(InstallBase64Snippet(encodedScript, ActionScriptPath(name), "root", group, fileMode))
		b.WriteString("\n")
		fragment := base64.StdEncoding.EncodeToString([]byte(ActionFragment(def)))
		b.WriteString(InstallBase64Snippet(fragment, "/etc/maidcafe/actions/"+name+".toml", "root", group, fragmentMode))
		b.WriteString("\n")
		keepChecks = append(keepChecks,
			"  if [ \"$f\" = \"/etc/maidcafe/actions/"+name+".sh\" ] || [ \"$f\" = \"/etc/maidcafe/actions/"+name+".toml\" ]; then\n    keep=true\n  fi")
	}
	b.WriteString("for f in /etc/maidcafe/actions/*.sh /etc/maidcafe/actions/*.toml; do\n")
	b.WriteString("  [ -e \"$f\" ] || continue\n")
	b.WriteString("  keep=false\n")
	if len(keepChecks) > 0 {
		b.WriteString(strings.Join(keepChecks, "\n"))
		b.WriteString("\n")
	}
	b.WriteString("  if [ \"$keep\" != true ]; then\n    rm -f \"$f\"\n  fi\ndone\n")
	if len(runAsUsers) > 0 {
		ruleUser := `"maidcafe"`
		if stdio {
			ruleUser = stdOwner
		}
		runAsList := strings.Join(runAsUsers, ",")
		b.WriteString("command -v visudo >/dev/null 2>&1 || {\n")
		b.WriteString("  echo \"Running actions as another user requires visudo (sudo).\" >&2\n  exit 1\n}\n")
		b.WriteString("rule_user=" + ruleUser + "\n")
		b.WriteString("sudoers_tmp=\"$(mktemp \"${TMPDIR:-/tmp}/maidcafe-actions.XXXXXX\")\"\n")
		b.WriteString("printf '%s\\n' \"$rule_user ALL=(" + runAsList + ") NOPASSWD: /etc/maidcafe/actions/run/*, /etc/maidcafe/actions/*\" > \"$sudoers_tmp\"\n")
		b.WriteString("visudo -cf \"$sudoers_tmp\" >/dev/null 2>&1 || {\n  echo \"MaidCafe rejected its own sudoers rule; no changes were made.\" >&2\n  rm -f \"$sudoers_tmp\"\n  exit 1\n}\n")
		b.WriteString("install -o root -g root -m 0440 \"$sudoers_tmp\" /etc/sudoers.d/maidcafe-actions\n")
		b.WriteString("rm -f \"$sudoers_tmp\"\n")
	} else {
		b.WriteString("rm -f /etc/sudoers.d/maidcafe-actions\n")
	}
	return b.String()
}

// AlarmSlug is the filename stem of an alarm's deployed fragment.
func AlarmSlug(alarm Alarm) string {
	kind := strings.TrimSpace(alarm.Kind)
	target := strings.TrimSpace(alarm.Target)
	if target == "" {
		return kind
	}
	return kind + "_" + target
}

// TomlAlarmFragment renders the <slug>.toml alarm fragment.
func TomlAlarmFragment(alarm Alarm) string {
	kind := strings.TrimSpace(alarm.Kind)
	target := strings.TrimSpace(alarm.Target)
	var b strings.Builder
	b.WriteString("kind = " + TomlString(kind) + "\n")
	if kind == "container_down" && target != "" {
		b.WriteString("target = " + TomlString(target) + "\n")
	}
	b.WriteString(fmt.Sprintf("threshold = %.2f\n", alarm.Threshold))
	b.WriteString(fmt.Sprintf("enabled = %t\n", alarm.Enabled))
	b.WriteString(fmt.Sprintf("cooldownSeconds = %d\n", alarm.CooldownSeconds))
	return b.String()
}

// ValidateAlarm checks one authored alarm before its fragment is deployed.
func ValidateAlarm(alarm Alarm) error {
	kind := strings.TrimSpace(alarm.Kind)
	switch kind {
	case "cpu_percent", "memory_used_percent", "disk_used_percent", "container_down":
	default:
		return fmt.Errorf("alarm kind %q is not supported", kind)
	}
	if kind != "container_down" && (alarm.Threshold <= 0 || alarm.Threshold > 100) {
		return fmt.Errorf("alarm threshold must be between 0 and 100")
	}
	if target := strings.TrimSpace(alarm.Target); target != "" && !actionNamePattern.MatchString(target) {
		return fmt.Errorf("alarm target %q may only contain letters, digits, dots, underscores and hyphens", target)
	}
	if alarm.CooldownSeconds <= 0 {
		return fmt.Errorf("alarm cooldown must be positive")
	}
	return nil
}

// ValidateAlarms validates every alarm and rejects duplicate slugs.
func ValidateAlarms(alarms []Alarm) error {
	seen := map[string]bool{}
	for _, alarm := range alarms {
		if err := ValidateAlarm(alarm); err != nil {
			return err
		}
		slug := AlarmSlug(alarm)
		if slug == "" {
			return fmt.Errorf("alarm kind is required")
		}
		if seen[slug] {
			return fmt.Errorf("alarm %q is defined more than once", slug)
		}
		seen[slug] = true
	}
	return nil
}

// BuildAlarmFragmentsScript builds the privileged script that deploys alarm
// fragments to /etc/maidcafe/alarms and removes stale files.
func BuildAlarmFragmentsScript(alarms []Alarm, stdio bool) string {
	group := "maidcafe"
	mode := "0640"
	if stdio {
		group = "root"
		mode = "0644"
	}
	var b strings.Builder
	b.WriteString("install -d -o root -g root -m 0755 /etc/maidcafe/alarms\n")
	for _, alarm := range alarms {
		slug := AlarmSlug(alarm)
		if slug == "" {
			continue
		}
		encoded := base64.StdEncoding.EncodeToString([]byte(TomlAlarmFragment(alarm)))
		b.WriteString(InstallBase64Snippet(encoded, "/etc/maidcafe/alarms/"+slug+".toml", "root", group, mode))
		b.WriteString("\n")
	}
	b.WriteString("for f in /etc/maidcafe/alarms/*.toml; do\n")
	b.WriteString("  [ -e \"$f\" ] || continue\n")
	b.WriteString("  keep=false\n")
	for _, alarm := range alarms {
		slug := AlarmSlug(alarm)
		if slug == "" {
			continue
		}
		b.WriteString("  if [ \"$f\" = \"/etc/maidcafe/alarms/" + slug + ".toml\" ]; then\n    keep=true\n  fi\n")
	}
	b.WriteString("  if [ \"$keep\" != true ]; then\n    rm -f \"$f\"\n  fi\ndone\n")
	return b.String()
}
