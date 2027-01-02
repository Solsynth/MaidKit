package maidcafe

import (
	"fmt"
	"strconv"
	"strings"
)

// DaemonConfig is the editable view of a MaidCafe daemon's
// /etc/maidcafe/config.toml. Unknown keys are preserved by PatchTomlTable.
type DaemonConfig struct {
	ID                      string
	Version                 string
	Transport               string
	ListenHost              string
	Port                    int
	MetricsSecret           string
	CloudURL                string
	CloudSecret             string
	CloudTransport          string
	CloudGrpcURL            string
	CloudGrpcTLS            bool
	CloudGrpcCaFile         string
	CloudGrpcServerName     string
	MetricsHistoryPath      string
	MetricsRetentionDays    int
	AuditPath               string
	ActionsDir              string
	AlarmsDir               string
	JobsDir                 string
	LogsDir                 string
	LogAlertsDir            string
	MetricsInterval         string
	StreamInterval          string
	ContainersInterval      string
	ImagesInterval          string
	ProcessesInterval       string
	SystemdInterval         string
	RuntimesInterval        string
	DatabaseMetricsInterval string
	LogsInterval            string
	UpdateCheckInterval     string
	ProcessesLimit          int
	Runtimes                []string
	WatchedProcesses        []string
	WatchedProcessesFile    string
	RequestTimeout          string
	ScriptTimeout           string
	SlowOpTimeout           string
	MaxBodyBytes            int
	MaxConcurrentRuns       int
	LogsUploadEnabled       bool
	LogsUploadInterval      string
	LogsUploadBatchLines    int
	LogsUploadMinLevel      string
	StatusUploadEnabled     bool
	ManagedContainers       []string
	ManagedComposes         []string

	ModulesEnabled  []string
	ModulesDisabled []string

	TerminalEnabled     bool
	TerminalSecret      string
	TerminalShells      []string
	TerminalUsers       []string
	TerminalCwd         string
	TerminalEnv         []string
	TerminalOrigins     []string
	TerminalAllowRemote bool
	TerminalMaxSessions int
	TerminalIdleTimeout string
	TerminalMaxLifetime string
	RelayEnabled        bool
	RelayUsers          []string
	RelayPollWait       string

	FilesEnabled    bool
	FilesSecret     string
	FilesAllowWrite bool
	FilesMaxRead    int64
	FilesMaxWrite   int64
	FilesMaxList    int
	FilesRoots      []FileRoot

	AgentEnabled bool
	AgentSecret  string

	ComposeStacksPath string
	ComposeScanRoots  []string
	ComposeScanDepth  int

	AutoUpdateEnabled   bool
	AutoUpdateChannel   string
	AutoUpdateInterval  string
	AutoUpdateAPI       string
	AutoUpdateProduct   string
	AutoUpdateProfile   string
	AutoUpdateBinary    string
	AutoUpdateStateFile string

	PrivHelper   string
	PrivSystemd  bool
	PrivPackages bool
	PrivFirewall bool
}

// DefaultDaemonConfig returns the daemon's default configuration.
func DefaultDaemonConfig() DaemonConfig {
	return DaemonConfig{
		Transport:               "http",
		ListenHost:              "127.0.0.1",
		Port:                    DefaultPort,
		CloudURL:                "https://mk.solsynth.dev",
		CloudTransport:          "auto",
		CloudGrpcTLS:            true,
		MetricsHistoryPath:      "/var/lib/maidcafe/metrics",
		MetricsRetentionDays:    7,
		AuditPath:               "/var/lib/maidcafe/audit.jsonl",
		ActionsDir:              "/etc/maidcafe/actions",
		AlarmsDir:               "/etc/maidcafe/alarms",
		JobsDir:                 "/etc/maidcafe/jobs",
		LogsDir:                 "/var/lib/maidcafe/logs",
		LogAlertsDir:            "/etc/maidcafe/log-alerts",
		MetricsInterval:         "1m",
		StreamInterval:          "1s",
		ContainersInterval:      "5s",
		ImagesInterval:          "1m",
		ProcessesInterval:       "10s",
		SystemdInterval:         "30s",
		RuntimesInterval:        "10s",
		DatabaseMetricsInterval: "10s",
		LogsInterval:            "30s",
		UpdateCheckInterval:     "6h",
		ProcessesLimit:          50,
		Runtimes:                []string{"java", "dotnet", "python", "node", "deno", "go", "ruby", "php"},
		WatchedProcessesFile:    "/var/lib/maidcafe/watched-processes.json",
		RequestTimeout:          "10s",
		ScriptTimeout:           "30s",
		SlowOpTimeout:           "30m",
		MaxBodyBytes:            65536,
		MaxConcurrentRuns:       4,
		LogsUploadInterval:      "30s",
		LogsUploadBatchLines:    100,
		TerminalMaxSessions:     2,
		TerminalIdleTimeout:     "15m",
		TerminalMaxLifetime:     "8h",
		RelayPollWait:           "20s",
		FilesMaxRead:            8388608,
		FilesMaxWrite:           8388608,
		FilesMaxList:            5000,
		ComposeStacksPath:       "/var/lib/maidcafe/compose-stacks.json",
		AutoUpdateInterval:      "6h",
		AutoUpdateAPI:           "https://dx.solsynth.dev/api",
		AutoUpdateProduct:       "36221713-7909-4132-bfca-d800bd69fdc2",
		AutoUpdateProfile:       "maidcafe-self-update",
	}
}

type tomlDoc map[string]map[string]any

// ParseDaemonConfig parses the daemon's TOML tolerantly.
func ParseDaemonConfig(text string) DaemonConfig {
	cfg := DefaultDaemonConfig()
	doc := parseLooseTOML(text)
	section := doc["daemon"]
	getStr := func(m map[string]any, key, def string) string {
		if v, ok := m[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
		return def
	}
	getBool := func(m map[string]any, key string, def bool) bool {
		if v, ok := m[key].(bool); ok {
			return v
		}
		return def
	}
	getInt := func(m map[string]any, key string, def int) int {
		if v, ok := m[key].(int); ok {
			return v
		}
		return def
	}
	getList := func(m map[string]any, key string) []string {
		if v, ok := m[key].([]string); ok {
			return append([]string(nil), v...)
		}
		return nil
	}
	cfg.ID = getStr(section, "id", "")
	cfg.Version = getStr(section, "version", "")
	cfg.Transport = strings.ToLower(getStr(section, "transport", cfg.Transport))
	if listen := getStr(section, "listen", ""); listen != "" {
		if idx := strings.LastIndex(listen, ":"); idx >= 0 {
			cfg.ListenHost = strings.Trim(strings.TrimSpace(listen[:idx]), "[]")
			if p, err := strconv.Atoi(strings.TrimSpace(listen[idx+1:])); err == nil && p > 0 {
				cfg.Port = p
			}
		} else {
			cfg.ListenHost = listen
		}
	}
	cfg.MetricsSecret = getStr(section, "metricsSecret", "")
	cfg.CloudURL = getStr(section, "cloudUrl", cfg.CloudURL)
	cfg.CloudSecret = getStr(section, "cloudSecret", "")
	cfg.CloudTransport = getStr(section, "cloudTransport", cfg.CloudTransport)
	cfg.CloudGrpcURL = getStr(section, "cloudGrpcUrl", "")
	cfg.CloudGrpcTLS = getBool(section, "cloudGrpcTls", cfg.CloudGrpcTLS)
	cfg.CloudGrpcCaFile = getStr(section, "cloudGrpcCaFile", "")
	cfg.CloudGrpcServerName = getStr(section, "cloudGrpcServerName", "")
	cfg.MetricsHistoryPath = getStr(section, "metricsHistoryPath", cfg.MetricsHistoryPath)
	cfg.MetricsRetentionDays = getInt(section, "metricsRetentionDays", cfg.MetricsRetentionDays)
	cfg.AuditPath = getStr(section, "auditPath", cfg.AuditPath)
	cfg.ActionsDir = getStr(section, "actionsDir", cfg.ActionsDir)
	cfg.AlarmsDir = getStr(section, "alarmsDir", cfg.AlarmsDir)
	cfg.JobsDir = getStr(section, "jobsDir", cfg.JobsDir)
	cfg.LogsDir = getStr(section, "logsDir", cfg.LogsDir)
	cfg.LogAlertsDir = getStr(section, "logAlertsDir", cfg.LogAlertsDir)
	cfg.MetricsInterval = getStr(section, "metricsInterval", cfg.MetricsInterval)
	cfg.StreamInterval = getStr(section, "streamInterval", cfg.StreamInterval)
	cfg.ContainersInterval = getStr(section, "containersInterval", cfg.ContainersInterval)
	cfg.ImagesInterval = getStr(section, "imagesInterval", cfg.ImagesInterval)
	cfg.ProcessesInterval = getStr(section, "processesInterval", cfg.ProcessesInterval)
	cfg.SystemdInterval = getStr(section, "systemdInterval", cfg.SystemdInterval)
	cfg.RuntimesInterval = getStr(section, "runtimesInterval", cfg.RuntimesInterval)
	cfg.DatabaseMetricsInterval = getStr(section, "databaseMetricsInterval", cfg.DatabaseMetricsInterval)
	cfg.LogsInterval = getStr(section, "logsInterval", cfg.LogsInterval)
	cfg.UpdateCheckInterval = getStr(section, "updateCheckInterval", cfg.UpdateCheckInterval)
	cfg.ProcessesLimit = getInt(section, "processesLimit", cfg.ProcessesLimit)
	if v := getList(section, "runtimes"); len(v) > 0 {
		cfg.Runtimes = v
	}
	cfg.WatchedProcesses = getList(section, "watchedProcesses")
	cfg.WatchedProcessesFile = getStr(section, "watchedProcessesFile", cfg.WatchedProcessesFile)
	cfg.RequestTimeout = getStr(section, "requestTimeout", cfg.RequestTimeout)
	cfg.ScriptTimeout = getStr(section, "scriptTimeout", cfg.ScriptTimeout)
	cfg.SlowOpTimeout = getStr(section, "slowOpTimeout", cfg.SlowOpTimeout)
	cfg.MaxBodyBytes = getInt(section, "maxBodyBytes", cfg.MaxBodyBytes)
	cfg.MaxConcurrentRuns = getInt(section, "maxConcurrentRuns", cfg.MaxConcurrentRuns)
	cfg.LogsUploadEnabled = getBool(section, "logsUploadEnabled", false)
	cfg.LogsUploadInterval = getStr(section, "logsUploadInterval", cfg.LogsUploadInterval)
	cfg.LogsUploadBatchLines = getInt(section, "logsUploadBatchLines", cfg.LogsUploadBatchLines)
	cfg.LogsUploadMinLevel = getStr(section, "logsUploadMinLevel", "")
	cfg.StatusUploadEnabled = getBool(section, "statusUploadEnabled", false)
	cfg.ManagedContainers = getList(section, "managedContainers")
	cfg.ManagedComposes = getList(section, "managedComposes")

	modules := doc["daemon.modules"]
	cfg.ModulesEnabled = getList(modules, "enabled")
	cfg.ModulesDisabled = getList(modules, "disabled")

	terminal := doc["daemon.terminal"]
	cfg.TerminalEnabled = getBool(terminal, "enabled", false)
	cfg.TerminalSecret = getStr(terminal, "secret", "")
	cfg.TerminalShells = getList(terminal, "shells")
	cfg.TerminalUsers = getList(terminal, "users")
	cfg.TerminalCwd = getStr(terminal, "cwd", "")
	cfg.TerminalEnv = getList(terminal, "env")
	cfg.TerminalOrigins = getList(terminal, "allowedOrigins")
	cfg.TerminalAllowRemote = getBool(terminal, "allowRemote", false)
	cfg.TerminalMaxSessions = getInt(terminal, "maxSessions", cfg.TerminalMaxSessions)
	cfg.TerminalIdleTimeout = getStr(terminal, "idleTimeout", cfg.TerminalIdleTimeout)
	cfg.TerminalMaxLifetime = getStr(terminal, "maxLifetime", cfg.TerminalMaxLifetime)
	relay := doc["daemon.terminal.relay"]
	cfg.RelayEnabled = getBool(relay, "enabled", false)
	cfg.RelayUsers = getList(relay, "users")
	cfg.RelayPollWait = getStr(relay, "pollWait", cfg.RelayPollWait)

	files := doc["daemon.files"]
	cfg.FilesEnabled = getBool(files, "enabled", false)
	cfg.FilesSecret = getStr(files, "secret", "")
	cfg.FilesAllowWrite = getBool(files, "allowWrite", false)
	cfg.FilesMaxRead = int64(getInt(files, "maxReadBytes", int(cfg.FilesMaxRead)))
	cfg.FilesMaxWrite = int64(getInt(files, "maxWriteBytes", int(cfg.FilesMaxWrite)))
	cfg.FilesMaxList = getInt(files, "maxListEntries", cfg.FilesMaxList)
	cfg.FilesRoots = ParseFileRoots(text)

	agent := doc["daemon.agent"]
	cfg.AgentEnabled = getBool(agent, "enabled", false)
	cfg.AgentSecret = getStr(agent, "secret", "")

	compose := doc["daemon.compose"]
	cfg.ComposeStacksPath = getStr(compose, "stacksPath", cfg.ComposeStacksPath)
	cfg.ComposeScanRoots = getList(compose, "scanRoots")
	cfg.ComposeScanDepth = getInt(compose, "scanDepth", 0)

	autoUpdate := doc["daemon.autoUpdate"]
	cfg.AutoUpdateEnabled = getBool(autoUpdate, "enabled", false)
	cfg.AutoUpdateChannel = getStr(autoUpdate, "channel", "")
	cfg.AutoUpdateInterval = getStr(autoUpdate, "interval", cfg.AutoUpdateInterval)
	cfg.AutoUpdateAPI = getStr(autoUpdate, "distributionApi", cfg.AutoUpdateAPI)
	cfg.AutoUpdateProduct = getStr(autoUpdate, "productId", cfg.AutoUpdateProduct)
	cfg.AutoUpdateProfile = getStr(autoUpdate, "profile", cfg.AutoUpdateProfile)
	cfg.AutoUpdateBinary = getStr(autoUpdate, "binaryPath", "")
	cfg.AutoUpdateStateFile = getStr(autoUpdate, "stateFile", "")

	priv := doc["daemon.priv"]
	cfg.PrivHelper = getStr(priv, "helper", "")
	cfg.PrivSystemd = getBool(priv, "systemd", false)
	cfg.PrivPackages = getBool(priv, "packages", false)
	cfg.PrivFirewall = getBool(priv, "firewall", false)
	return cfg
}

// parseLooseTOML reads sections and scalar/array values without requiring a
// full TOML library; unknown tables and keys stay in the map untouched.
func parseLooseTOML(text string) tomlDoc {
	doc := tomlDoc{}
	section := ""
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(stripTOMLComment(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[[") && strings.HasSuffix(line, "]]") {
			section = strings.TrimSpace(line[2 : len(line)-2])
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if section == "" {
			section = ""
		}
		if doc[section] == nil {
			doc[section] = map[string]any{}
		}
		doc[section][key] = parseTomlValue(strings.TrimSpace(raw))
	}
	return doc
}

func stripTOMLComment(line string) string {
	inBasic := false
	inLiteral := false
	escaped := false
	for i, r := range line {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && inBasic {
			escaped = true
			continue
		}
		if r == '"' && !inLiteral {
			inBasic = !inBasic
			continue
		}
		if r == '\'' && !inBasic {
			inLiteral = !inLiteral
			continue
		}
		if r == '#' && !inBasic && !inLiteral {
			return line[:i]
		}
	}
	return line
}

func parseTomlValue(raw string) any {
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, `"`) {
		if s, err := strconv.Unquote(raw); err == nil {
			return s
		}
		return strings.Trim(raw, `"`)
	}
	if strings.HasPrefix(raw, `'`) && strings.HasSuffix(raw, `'`) && len(raw) >= 2 {
		return raw[1 : len(raw)-1]
	}
	if raw == "true" {
		return true
	}
	if raw == "false" {
		return false
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		inner := strings.TrimSpace(raw[1 : len(raw)-1])
		if inner == "" {
			return []string{}
		}
		var out []string
		for _, part := range splitTomlList(inner) {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, `"`) {
				if s, err := strconv.Unquote(part); err == nil {
					out = append(out, s)
					continue
				}
				out = append(out, strings.Trim(part, `"`))
			} else if strings.HasPrefix(part, `'`) && strings.HasSuffix(part, `'`) && len(part) >= 2 {
				out = append(out, part[1:len(part)-1])
			} else if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	if n, err := strconv.Atoi(raw); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		return f
	}
	return raw
}

func splitTomlList(s string) []string {
	var out []string
	var buf strings.Builder
	inString := false
	escaped := false
	for _, r := range s {
		if escaped {
			buf.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && inString {
			buf.WriteRune(r)
			escaped = true
			continue
		}
		if r == '"' {
			inString = !inString
			buf.WriteRune(r)
			continue
		}
		if r == ',' && !inString {
			out = append(out, buf.String())
			buf.Reset()
			continue
		}
		buf.WriteRune(r)
	}
	if buf.Len() > 0 {
		out = append(out, buf.String())
	}
	return out
}

// TomlString encodes a TOML basic string.
func TomlString(v string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + replacer.Replace(v) + `"`
}

// TomlStringList encodes a TOML array of strings.
func TomlStringList(values []string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = TomlString(v)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// PatchTomlTable updates keys in one table while preserving every other
// line, comment and unknown key. Missing table/keys are appended.
func PatchTomlTable(config, table string, updates map[string]any) string {
	lines := strings.Split(config, "\n")
	header := "[" + table + "]"
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(stripTOMLComment(line)) == header {
			start = i
			break
		}
	}
	if start < 0 {
		out := strings.TrimRight(config, "\n")
		if out != "" {
			out += "\n\n"
		}
		out += header + "\n"
		keys := sortedKeys(updates)
		for _, key := range keys {
			out += key + " = " + encodeTomlValue(updates[key]) + "\n"
		}
		return out
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(stripTOMLComment(lines[i]))
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			end = i
			break
		}
	}
	seen := map[string]bool{}
	for i := start + 1; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, rawVal, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if value, found := updates[key]; found {
			// Preserve trailing inline comment if present on the assignment line.
			comment := ""
			noComment := stripTOMLComment(lines[i])
			if len(noComment) < len(lines[i]) {
				comment = strings.TrimRight(lines[i][len(noComment):], "\r")
			}
			// If value starts a multi-line array, remove continuation lines.
			valNoComment := strings.TrimSpace(stripTOMLComment(rawVal))
			if strings.HasPrefix(valNoComment, "[") && bracketDelta(valNoComment) > 0 {
				depth := bracketDelta(valNoComment)
				j := i + 1
				for j < end && depth > 0 {
					depth += bracketDelta(stripTOMLComment(lines[j]))
					j++
				}
				if j > i+1 {
					lines = append(lines[:i+1], lines[j:]...)
					end -= j - (i + 1)
				}
			}
			lines[i] = key + " = " + encodeTomlValue(value) + comment
			seen[key] = true
		}
	}
	var additions []string
	for _, key := range sortedKeys(updates) {
		if seen[key] {
			continue
		}
		additions = append(additions, key+" = "+encodeTomlValue(updates[key]))
	}
	if len(additions) > 0 {
		insertAt := end
		for insertAt > start+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
			insertAt--
		}
		next := make([]string, 0, len(lines)+len(additions))
		next = append(next, lines[:insertAt]...)
		next = append(next, additions...)
		next = append(next, lines[insertAt:]...)
		lines = next
	}
	return strings.Join(lines, "\n")
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func encodeTomlValue(v any) string {
	switch x := v.(type) {
	case string:
		return TomlString(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case []string:
		return TomlStringList(x)
	default:
		return fmt.Sprintf("%v", x)
	}
}

// BuildUploadsPatchScript builds a privileged shell script that patches the
// upload/management keys in /etc/maidcafe/config.toml and reloads the daemon.
func BuildUploadsPatchScript(statusUpload, logsUpload bool, managedContainers, managedComposes []string) string {
	updates := map[string]any{
		"statusUploadEnabled": statusUpload,
		"logsUploadEnabled":   logsUpload,
		"managedContainers":   managedContainers,
		"managedComposes":     managedComposes,
	}
	lines := []string{"set -eu", "CONFIG=/etc/maidcafe/config.toml"}
	for _, key := range sortedKeys(updates) {
		lines = append(lines, "python3 - \"$CONFIG\" "+shellQuote(key)+" "+shellQuote(encodeTomlValue(updates[key]))+` <<'PY'
import re,sys
path,key,value=sys.argv[1:4]
text=open(path).read()
# replace inside the [daemon] section only
lines=text.splitlines()
in_daemon=False
done=False
for i,line in enumerate(lines):
    s=line.strip()
    if s.startswith('[') and s.endswith(']'):
        if in_daemon and not done:
            lines.insert(i, f"{key} = {value}")
            done=True
            break
        in_daemon = s == '[daemon]'
        continue
    if in_daemon and re.match(r'\s*'+re.escape(key)+r'\s*=', line):
        lines[i]=f"{key} = {value}"
        done=True
        break
if not done: lines.append(f"{key} = {value}")
open(path,'w').write('\n'.join(lines)+'\n')
PY`)
	}
	lines = append(lines, "systemctl reload maidcafe-daemon 2>/dev/null || systemctl restart maidcafe-daemon")
	return strings.Join(lines, "\n")
}

func shellQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}
