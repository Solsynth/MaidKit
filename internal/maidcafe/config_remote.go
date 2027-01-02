package maidcafe

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// MaxRawConfigBytes caps a raw or structured daemon config write. The daemon's
// own config file is tiny; the cap keeps a stray paste from filling /etc.
const MaxRawConfigBytes = 1 << 20

var (
	configKeyPattern     = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	configNumberPattern  = regexp.MustCompile(`^[+-]?([0-9][0-9_]*)(\.[0-9_]+)?([eE][+-]?[0-9]+)?$`)
	configListenHostExpr = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
)

// GenerateSecret returns a URL-safe 32-byte random secret.
func GenerateSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func validateTomlValue(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("missing value")
	}
	switch raw[0] {
	case '"':
		if _, err := strconv.Unquote(raw); err != nil {
			return fmt.Errorf("unterminated or invalid string")
		}
		return nil
	case '\'':
		if len(raw) < 2 || !strings.HasSuffix(raw, "'") {
			return fmt.Errorf("unterminated literal string")
		}
		return nil
	case '[':
		if !strings.HasSuffix(raw, "]") {
			return fmt.Errorf("unterminated array")
		}
		inner := strings.TrimSpace(raw[1 : len(raw)-1])
		if inner == "" {
			return nil
		}
		for _, part := range splitTomlList(inner) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if err := validateTomlValue(part); err != nil {
				return err
			}
		}
		return nil
	case '{':
		if !strings.HasSuffix(raw, "}") {
			return fmt.Errorf("unterminated inline table")
		}
		return nil
	}
	if raw == "true" || raw == "false" {
		return nil
	}
	if configNumberPattern.MatchString(raw) {
		return nil
	}
	return fmt.Errorf("unsupported value %q", raw)
}

// ValidateRawConfig checks a raw config.toml before it is written: size cap,
// table headers and key = value assignments, including multi-line arrays.
func ValidateRawConfig(content string) error {
	if len(content) > MaxRawConfigBytes {
		return fmt.Errorf("config exceeds the 1 MiB limit (%d bytes)", len(content))
	}
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	inArray := false
	arrayLine := 0
	var arrayBuf strings.Builder
	for idx, line := range lines {
		lineNo := idx + 1
		clean := strings.TrimSpace(stripTOMLComment(line))
		if inArray {
			arrayBuf.WriteString(" ")
			arrayBuf.WriteString(clean)
			if arrayBalanced(arrayBuf.String()) {
				inArray = false
				if err := validateTomlValue(arrayBuf.String()); err != nil {
					return fmt.Errorf("line %d: %s", arrayLine, err.Error())
				}
				arrayBuf.Reset()
			}
			continue
		}
		if clean == "" {
			continue
		}
		if strings.HasPrefix(clean, "[") {
			if strings.HasPrefix(clean, "[[") {
				if !strings.HasSuffix(clean, "]]") || strings.TrimSpace(clean[2:len(clean)-2]) == "" {
					return fmt.Errorf("line %d: invalid array table header", lineNo)
				}
			} else {
				if !strings.HasSuffix(clean, "]") || strings.TrimSpace(clean[1:len(clean)-1]) == "" {
					return fmt.Errorf("line %d: invalid table header", lineNo)
				}
			}
			continue
		}
		key, raw, ok := strings.Cut(clean, "=")
		if !ok {
			return fmt.Errorf("line %d: expected key = value", lineNo)
		}
		key = strings.TrimSpace(key)
		if key == "" || !configKeyPattern.MatchString(key) {
			return fmt.Errorf("line %d: invalid key %q", lineNo, key)
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return fmt.Errorf("line %d: missing value for %s", lineNo, key)
		}
		if strings.HasPrefix(raw, "[") && !arrayBalanced(raw) {
			inArray = true
			arrayLine = lineNo
			arrayBuf.Reset()
			arrayBuf.WriteString(raw)
			continue
		}
		if err := validateTomlValue(raw); err != nil {
			return fmt.Errorf("line %d: %s", lineNo, err.Error())
		}
	}
	if inArray {
		return fmt.Errorf("line %d: unterminated array", arrayLine)
	}
	return nil
}

// ValidateDaemonConfig checks the structured model before a save.
func ValidateDaemonConfig(cfg DaemonConfig) error {
	transport := strings.TrimSpace(cfg.Transport)
	if transport == "" {
		transport = "http"
	}
	if transport != "http" && transport != "stdio" {
		return fmt.Errorf("transport must be http or stdio")
	}
	host := strings.TrimSpace(cfg.ListenHost)
	if host == "" {
		host = "127.0.0.1"
	}
	if transport != "stdio" {
		if !configListenHostExpr.MatchString(host) {
			return fmt.Errorf("listen host contains invalid characters")
		}
		if cfg.Port < 1024 || cfg.Port > 65535 {
			return fmt.Errorf("port must be between 1024 and 65535")
		}
	}
	if cfg.MaxBodyBytes <= 0 {
		return fmt.Errorf("max body bytes must be positive")
	}
	if cfg.MaxConcurrentRuns <= 0 {
		return fmt.Errorf("max concurrent runs must be positive")
	}
	if cfg.ProcessesLimit < 0 {
		return fmt.Errorf("processes limit must not be negative")
	}
	if cfg.MetricsRetentionDays < 0 {
		return fmt.Errorf("metrics retention days must not be negative")
	}
	for _, root := range cfg.FilesRoots {
		if !root.Valid() {
			return fmt.Errorf("file root %q needs an absolute path, and a privileged one needs a profile and permitted modes", root.Path)
		}
	}
	for _, interval := range []struct{ name, value string }{
		{"metricsInterval", cfg.MetricsInterval},
		{"streamInterval", cfg.StreamInterval},
		{"containersInterval", cfg.ContainersInterval},
		{"imagesInterval", cfg.ImagesInterval},
		{"processesInterval", cfg.ProcessesInterval},
		{"systemdInterval", cfg.SystemdInterval},
		{"runtimesInterval", cfg.RuntimesInterval},
		{"databaseMetricsInterval", cfg.DatabaseMetricsInterval},
		{"logsInterval", cfg.LogsInterval},
		{"updateCheckInterval", cfg.UpdateCheckInterval},
		{"requestTimeout", cfg.RequestTimeout},
		{"scriptTimeout", cfg.ScriptTimeout},
		{"slowOpTimeout", cfg.SlowOpTimeout},
	} {
		if strings.TrimSpace(interval.value) == "" {
			return fmt.Errorf("%s must not be empty", interval.name)
		}
	}
	return nil
}

// InstallBase64Snippet emits POSIX sh that decodes base64 encoded into a
// private temp file and installs it with owner, group and mode.
func InstallBase64Snippet(encoded, destination, owner, group, mode string) string {
	if owner == "" {
		owner = "root"
	}
	return `_tmp="$(mktemp "${TMPDIR:-/tmp}/maidcafe.XXXXXX")"
printf '%s' '` + encoded + `' | base64 -d > "$_tmp"
install -o ` + owner + ` -g ` + group + ` -m ` + mode + ` "$_tmp" ` + destination + `
rm -f "$_tmp"`
}

// BuildRawConfigWriteScript writes content verbatim to the daemon config and
// optionally reloads or restarts the service. The caller validates content.
func BuildRawConfigWriteScript(content string, stdio, restart bool) string {
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	configPath := "/etc/maidcafe/config.toml"
	mode := "0660"
	group := "maidcafe"
	apply := "systemctl reload maidcafe-daemon 2>/dev/null || systemctl restart maidcafe-daemon\n"
	if stdio {
		configPath = "/etc/maidcafe/config.stdio.toml"
		mode = "0644"
		group = "root"
		apply = ""
	}
	if !restart {
		apply = ""
	}
	if !stdio {
		apply += operatorAccessScript()
	}
	return "set -eu\n" +
		"install -d -o root -g root -m 0755 /etc/maidcafe\n" +
		InstallBase64Snippet(encoded, configPath, "root", group, mode) + "\n" +
		apply
}

// BuildStructuredConfigWriteScript patches every modeled field into
// currentConfig, preserving unknown keys and comments, reconciles
// /etc/maidkit/priv.toml + /etc/sudoers.d/maidkit-priv, and writes the file.
func BuildStructuredConfigWriteScript(currentConfig string, cfg DaemonConfig, stdio bool, restart bool) (string, string, error) {
	if err := ValidateDaemonConfig(cfg); err != nil {
		return "", "", err
	}
	patched := PatchDaemonConfigText(currentConfig, cfg)
	privScript := ""
	if cfg.FilesRoots != nil {
		var perr error
		privScript, perr = BuildPrivScript(cfg.FilesRoots, stdio, "", nil, nil)
		if perr != nil {
			return "", "", perr
		}
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(patched))
	configPath := "/etc/maidcafe/config.toml"
	mode := "0660"
	group := "maidcafe"
	apply := "systemctl restart maidcafe-daemon\n"
	if stdio {
		configPath = "/etc/maidcafe/config.stdio.toml"
		mode = "0644"
		group = "root"
		apply = ""
	}
	if !restart {
		apply = ""
	}
	if !stdio {
		apply += operatorAccessScript()
	}
	script := "set -eu\n" +
		privScript +
		"install -d -o root -g root -m 0755 /etc/maidcafe\n" +
		InstallBase64Snippet(encoded, configPath, "root", group, mode) + "\n" +
		apply
	return script, patched, nil
}

// ConfigView fetches GET /api/v1/config (the daemon's redacted config view).
func (c *Client) ConfigView(ctx context.Context) (map[string]any, error) {
	return c.GetRaw(ctx, "/api/v1/config")
}

// PatchConfig sends a signed JSON PATCH to /api/v1/config. An empty patch is a
// no-op so change-only callers never send a body with nothing to change.
func (c *Client) PatchConfig(ctx context.Context, patch map[string]any) (map[string]any, error) {
	if len(patch) == 0 {
		return map[string]any{}, nil
	}
	return c.PatchSigned(ctx, "/api/v1/config", patch)
}

func unwrapConfigView(raw map[string]any) (map[string]any, bool) {
	if raw == nil {
		return nil, false
	}
	m := raw
	found := false
	if c, ok := raw["config"].(map[string]any); ok {
		m = c
		found = true
	}
	if d, ok := m["daemon"].(map[string]any); ok {
		m = d
		found = true
	}
	return m, found
}

func viewLookup(m map[string]any, keys ...string) (any, bool) {
	for _, key := range keys {
		if v, ok := m[key]; ok {
			return v, true
		}
	}
	return nil, false
}

func viewString(m map[string]any, def string, keys ...string) string {
	if v, ok := viewLookup(m, keys...); ok {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return def
}

func viewBool(m map[string]any, def bool, keys ...string) bool {
	if v, ok := viewLookup(m, keys...); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}

func viewInt(m map[string]any, def int, keys ...string) int {
	if v, ok := viewLookup(m, keys...); ok {
		switch x := v.(type) {
		case float64:
			return int(x)
		case int:
			return x
		case int64:
			return int(x)
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
				return n
			}
		}
	}
	return def
}

func viewStringList(m map[string]any, keys ...string) ([]string, bool) {
	v, ok := viewLookup(m, keys...)
	if !ok {
		return nil, false
	}
	list, ok := v.([]any)
	if !ok {
		if ss, ok := v.([]string); ok {
			return append([]string(nil), ss...), true
		}
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out, true
}

func viewSub(m map[string]any, keys ...string) map[string]any {
	if v, ok := viewLookup(m, keys...); ok {
		if sub, ok := v.(map[string]any); ok {
			return sub
		}
	}
	return nil
}

// ParseConfigView builds a DaemonConfig from the daemon's GET /api/v1/config
// view (snake_case or camelCase keys, flat or nested under config/daemon).
func ParseConfigView(raw map[string]any) DaemonConfig {
	cfg := DefaultDaemonConfig()
	view, _ := unwrapConfigView(raw)
	if view == nil {
		return cfg
	}
	cfg.ID = viewString(view, cfg.ID, "id")
	cfg.Version = viewString(view, cfg.Version, "version")
	cfg.Transport = strings.ToLower(viewString(view, cfg.Transport, "transport"))
	if listen := viewString(view, "", "listen"); listen != "" {
		if idx := strings.LastIndex(listen, ":"); idx >= 0 {
			host := strings.Trim(strings.TrimSpace(listen[:idx]), "[]")
			if host != "" {
				cfg.ListenHost = host
			}
			if p, err := strconv.Atoi(strings.TrimSpace(listen[idx+1:])); err == nil && p > 0 {
				cfg.Port = p
			}
		}
	}
	cfg.ListenHost = viewString(view, cfg.ListenHost, "listen_host", "listenHost")
	cfg.Port = viewInt(view, cfg.Port, "port", "listen_port", "listenPort")
	cfg.MetricsSecret = viewString(view, cfg.MetricsSecret, "metrics_secret", "metricsSecret", "api_secret", "apiSecret")
	cfg.CloudURL = viewString(view, cfg.CloudURL, "cloud_url", "cloudUrl")
	cfg.CloudSecret = viewString(view, cfg.CloudSecret, "cloud_secret", "cloudSecret")
	cfg.CloudTransport = viewString(view, cfg.CloudTransport, "cloud_transport", "cloudTransport")
	cfg.CloudGrpcURL = viewString(view, cfg.CloudGrpcURL, "cloud_grpc_url", "cloudGrpcUrl")
	cfg.CloudGrpcTLS = viewBool(view, cfg.CloudGrpcTLS, "cloud_grpc_tls", "cloudGrpcTls")
	cfg.CloudGrpcCaFile = viewString(view, cfg.CloudGrpcCaFile, "cloud_grpc_ca_file", "cloudGrpcCaFile")
	cfg.CloudGrpcServerName = viewString(view, cfg.CloudGrpcServerName, "cloud_grpc_server_name", "cloudGrpcServerName")
	cfg.MetricsHistoryPath = viewString(view, cfg.MetricsHistoryPath, "metrics_history_path", "metricsHistoryPath")
	cfg.MetricsRetentionDays = viewInt(view, cfg.MetricsRetentionDays, "metrics_retention_days", "metricsRetentionDays")
	cfg.AuditPath = viewString(view, cfg.AuditPath, "audit_path", "auditPath")
	cfg.ActionsDir = viewString(view, cfg.ActionsDir, "actions_dir", "actionsDir")
	cfg.AlarmsDir = viewString(view, cfg.AlarmsDir, "alarms_dir", "alarmsDir")
	cfg.JobsDir = viewString(view, cfg.JobsDir, "jobs_dir", "jobsDir")
	cfg.LogsDir = viewString(view, cfg.LogsDir, "logs_dir", "logsDir")
	cfg.LogAlertsDir = viewString(view, cfg.LogAlertsDir, "log_alerts_dir", "logAlertsDir")
	for _, f := range []struct {
		dst  *string
		keys []string
	}{
		{&cfg.MetricsInterval, []string{"metrics_interval", "metricsInterval"}},
		{&cfg.StreamInterval, []string{"stream_interval", "streamInterval"}},
		{&cfg.ContainersInterval, []string{"containers_interval", "containersInterval"}},
		{&cfg.ImagesInterval, []string{"images_interval", "imagesInterval"}},
		{&cfg.ProcessesInterval, []string{"processes_interval", "processesInterval"}},
		{&cfg.SystemdInterval, []string{"systemd_interval", "systemdInterval"}},
		{&cfg.RuntimesInterval, []string{"runtimes_interval", "runtimesInterval"}},
		{&cfg.DatabaseMetricsInterval, []string{"database_metrics_interval", "databaseMetricsInterval"}},
		{&cfg.LogsInterval, []string{"logs_interval", "logsInterval"}},
		{&cfg.UpdateCheckInterval, []string{"update_check_interval", "updateCheckInterval"}},
		{&cfg.WatchedProcessesFile, []string{"watched_processes_file", "watchedProcessesFile"}},
		{&cfg.RequestTimeout, []string{"request_timeout", "requestTimeout"}},
		{&cfg.ScriptTimeout, []string{"script_timeout", "scriptTimeout"}},
		{&cfg.SlowOpTimeout, []string{"slow_op_timeout", "slowOpTimeout"}},
		{&cfg.LogsUploadInterval, []string{"logs_upload_interval", "logsUploadInterval"}},
		{&cfg.LogsUploadMinLevel, []string{"logs_upload_min_level", "logsUploadMinLevel"}},
		{&cfg.TerminalSecret, []string{"terminal_secret", "terminalSecret"}},
		{&cfg.TerminalCwd, []string{"terminal_cwd", "terminalCwd"}},
		{&cfg.TerminalIdleTimeout, []string{"terminal_idle_timeout", "terminalIdleTimeout"}},
		{&cfg.TerminalMaxLifetime, []string{"terminal_max_lifetime", "terminalMaxLifetime"}},
		{&cfg.RelayPollWait, []string{"relay_poll_wait", "relayPollWait"}},
		{&cfg.FilesSecret, []string{"files_secret", "filesSecret"}},
		{&cfg.AgentSecret, []string{"agent_secret", "agentSecret"}},
		{&cfg.ComposeStacksPath, []string{"compose_stacks_path", "composeStacksPath"}},
		{&cfg.AutoUpdateChannel, []string{"auto_update_channel", "autoUpdateChannel"}},
		{&cfg.AutoUpdateInterval, []string{"auto_update_interval", "autoUpdateInterval"}},
		{&cfg.AutoUpdateAPI, []string{"auto_update_api", "autoUpdateApi", "distribution_api", "distributionApi"}},
		{&cfg.AutoUpdateProduct, []string{"auto_update_product", "autoUpdateProduct", "product_id", "productId"}},
		{&cfg.AutoUpdateProfile, []string{"auto_update_profile", "autoUpdateProfile"}},
		{&cfg.AutoUpdateBinary, []string{"auto_update_binary", "autoUpdateBinary", "binary_path", "binaryPath"}},
		{&cfg.AutoUpdateStateFile, []string{"auto_update_state_file", "autoUpdateStateFile", "state_file", "stateFile"}},
		{&cfg.PrivHelper, []string{"priv_helper", "privHelper", "helper"}},
	} {
		*f.dst = viewString(view, *f.dst, f.keys...)
	}
	cfg.ProcessesLimit = viewInt(view, cfg.ProcessesLimit, "processes_limit", "processesLimit")
	cfg.MaxBodyBytes = viewInt(view, cfg.MaxBodyBytes, "max_body_bytes", "maxBodyBytes")
	cfg.MaxConcurrentRuns = viewInt(view, cfg.MaxConcurrentRuns, "max_concurrent_runs", "maxConcurrentRuns")
	cfg.LogsUploadBatchLines = viewInt(view, cfg.LogsUploadBatchLines, "logs_upload_batch_lines", "logsUploadBatchLines")
	cfg.TerminalMaxSessions = viewInt(view, cfg.TerminalMaxSessions, "terminal_max_sessions", "terminalMaxSessions")
	cfg.FilesMaxRead = int64(viewInt(view, int(cfg.FilesMaxRead), "files_max_read_bytes", "filesMaxReadBytes", "max_read_bytes", "maxReadBytes"))
	cfg.FilesMaxWrite = int64(viewInt(view, int(cfg.FilesMaxWrite), "files_max_write_bytes", "filesMaxWriteBytes", "max_write_bytes", "maxWriteBytes"))
	cfg.FilesMaxList = viewInt(view, cfg.FilesMaxList, "files_max_list_entries", "filesMaxListEntries", "max_list_entries", "maxListEntries")
	cfg.ComposeScanDepth = viewInt(view, cfg.ComposeScanDepth, "compose_scan_depth", "composeScanDepth", "scan_depth", "scanDepth")
	cfg.LogsUploadEnabled = viewBool(view, cfg.LogsUploadEnabled, "logs_upload_enabled", "logsUploadEnabled")
	cfg.StatusUploadEnabled = viewBool(view, cfg.StatusUploadEnabled, "status_upload_enabled", "statusUploadEnabled")
	cfg.TerminalEnabled = viewBool(view, cfg.TerminalEnabled, "terminal_enabled", "terminalEnabled")
	cfg.TerminalAllowRemote = viewBool(view, cfg.TerminalAllowRemote, "terminal_allow_remote", "terminalAllowRemote", "allow_remote", "allowRemote")
	cfg.RelayEnabled = viewBool(view, cfg.RelayEnabled, "relay_enabled", "relayEnabled")
	cfg.FilesEnabled = viewBool(view, cfg.FilesEnabled, "files_enabled", "filesEnabled")
	cfg.FilesAllowWrite = viewBool(view, cfg.FilesAllowWrite, "files_allow_write", "filesAllowWrite", "allow_write", "allowWrite")
	cfg.AgentEnabled = viewBool(view, cfg.AgentEnabled, "agent_enabled", "agentEnabled")
	cfg.AutoUpdateEnabled = viewBool(view, cfg.AutoUpdateEnabled, "auto_update_enabled", "autoUpdateEnabled")
	cfg.PrivSystemd = viewBool(view, cfg.PrivSystemd, "priv_systemd", "privSystemd", "systemd")
	cfg.PrivPackages = viewBool(view, cfg.PrivPackages, "priv_packages", "privPackages", "packages")
	cfg.PrivFirewall = viewBool(view, cfg.PrivFirewall, "priv_firewall", "privFirewall", "firewall")
	for _, f := range []struct {
		dst  *[]string
		keys []string
	}{
		{&cfg.Runtimes, []string{"runtimes"}},
		{&cfg.WatchedProcesses, []string{"watched_processes", "watchedProcesses"}},
		{&cfg.ManagedContainers, []string{"managed_containers", "managedContainers"}},
		{&cfg.ManagedComposes, []string{"managed_composes", "managedComposes"}},
		{&cfg.ModulesEnabled, []string{"modules_enabled", "modulesEnabled"}},
		{&cfg.ModulesDisabled, []string{"modules_disabled", "modulesDisabled"}},
		{&cfg.TerminalShells, []string{"terminal_shells", "terminalShells", "shells"}},
		{&cfg.TerminalUsers, []string{"terminal_users", "terminalUsers", "users"}},
		{&cfg.TerminalEnv, []string{"terminal_env", "terminalEnv", "env"}},
		{&cfg.TerminalOrigins, []string{"terminal_origins", "terminalOrigins", "allowed_origins", "allowedOrigins"}},
		{&cfg.RelayUsers, []string{"relay_users", "relayUsers"}},
		{&cfg.ComposeScanRoots, []string{"compose_scan_roots", "composeScanRoots", "scan_roots", "scanRoots"}},
	} {
		if list, ok := viewStringList(view, f.keys...); ok {
			*f.dst = list
		}
	}
	if files := viewSub(view, "files"); files != nil {
		if roots := ParseFileRootsResponse(files); len(roots) > 0 {
			cfg.FilesRoots = roots
		}
		cfg.FilesEnabled = viewBool(files, cfg.FilesEnabled, "enabled")
		cfg.FilesSecret = viewString(files, cfg.FilesSecret, "secret")
		cfg.FilesAllowWrite = viewBool(files, cfg.FilesAllowWrite, "allow_write", "allowWrite")
		cfg.FilesMaxRead = int64(viewInt(files, int(cfg.FilesMaxRead), "max_read_bytes", "maxReadBytes"))
		cfg.FilesMaxWrite = int64(viewInt(files, int(cfg.FilesMaxWrite), "max_write_bytes", "maxWriteBytes"))
		cfg.FilesMaxList = viewInt(files, cfg.FilesMaxList, "max_list_entries", "maxListEntries")
	}
	if terminal := viewSub(view, "terminal"); terminal != nil {
		cfg.TerminalEnabled = viewBool(terminal, cfg.TerminalEnabled, "enabled")
		cfg.TerminalSecret = viewString(terminal, cfg.TerminalSecret, "secret")
		cfg.TerminalAllowRemote = viewBool(terminal, cfg.TerminalAllowRemote, "allow_remote", "allowRemote")
		cfg.TerminalMaxSessions = viewInt(terminal, cfg.TerminalMaxSessions, "max_sessions", "maxSessions")
		cfg.TerminalCwd = viewString(terminal, cfg.TerminalCwd, "cwd")
		cfg.TerminalIdleTimeout = viewString(terminal, cfg.TerminalIdleTimeout, "idle_timeout", "idleTimeout")
		cfg.TerminalMaxLifetime = viewString(terminal, cfg.TerminalMaxLifetime, "max_lifetime", "maxLifetime")
		if list, ok := viewStringList(terminal, "env"); ok {
			cfg.TerminalEnv = list
		}
		if list, ok := viewStringList(terminal, "shells"); ok {
			cfg.TerminalShells = list
		}
		if list, ok := viewStringList(terminal, "users"); ok {
			cfg.TerminalUsers = list
		}
		if list, ok := viewStringList(terminal, "allowed_origins", "allowedOrigins"); ok {
			cfg.TerminalOrigins = list
		}
		if relay := viewSub(terminal, "relay"); relay != nil {
			cfg.RelayEnabled = viewBool(relay, cfg.RelayEnabled, "enabled")
			cfg.RelayPollWait = viewString(relay, cfg.RelayPollWait, "poll_wait", "pollWait")
			if list, ok := viewStringList(relay, "users"); ok {
				cfg.RelayUsers = list
			}
		}
	}
	if agent := viewSub(view, "agent"); agent != nil {
		cfg.AgentEnabled = viewBool(agent, cfg.AgentEnabled, "enabled")
		cfg.AgentSecret = viewString(agent, cfg.AgentSecret, "secret")
	}
	if compose := viewSub(view, "compose"); compose != nil {
		cfg.ComposeStacksPath = viewString(compose, cfg.ComposeStacksPath, "stacks_path", "stacksPath")
		cfg.ComposeScanDepth = viewInt(compose, cfg.ComposeScanDepth, "scan_depth", "scanDepth")
		if list, ok := viewStringList(compose, "scan_roots", "scanRoots"); ok {
			cfg.ComposeScanRoots = list
		}
	}
	if autoUpdate := viewSub(view, "autoUpdate"); autoUpdate != nil {
		cfg.AutoUpdateEnabled = viewBool(autoUpdate, cfg.AutoUpdateEnabled, "enabled")
		cfg.AutoUpdateChannel = viewString(autoUpdate, cfg.AutoUpdateChannel, "channel")
		cfg.AutoUpdateInterval = viewString(autoUpdate, cfg.AutoUpdateInterval, "interval")
		cfg.AutoUpdateAPI = viewString(autoUpdate, cfg.AutoUpdateAPI, "distribution_api", "distributionApi")
		cfg.AutoUpdateProduct = viewString(autoUpdate, cfg.AutoUpdateProduct, "product_id", "productId")
		cfg.AutoUpdateProfile = viewString(autoUpdate, cfg.AutoUpdateProfile, "profile")
		cfg.AutoUpdateBinary = viewString(autoUpdate, cfg.AutoUpdateBinary, "binary_path", "binaryPath")
		cfg.AutoUpdateStateFile = viewString(autoUpdate, cfg.AutoUpdateStateFile, "state_file", "stateFile")
	} else if autoUpdate := viewSub(view, "auto_update"); autoUpdate != nil {
		cfg.AutoUpdateEnabled = viewBool(autoUpdate, cfg.AutoUpdateEnabled, "enabled")
		cfg.AutoUpdateChannel = viewString(autoUpdate, cfg.AutoUpdateChannel, "channel")
		cfg.AutoUpdateInterval = viewString(autoUpdate, cfg.AutoUpdateInterval, "interval")
		cfg.AutoUpdateAPI = viewString(autoUpdate, cfg.AutoUpdateAPI, "distribution_api", "distributionApi")
		cfg.AutoUpdateProduct = viewString(autoUpdate, cfg.AutoUpdateProduct, "product_id", "productId")
		cfg.AutoUpdateProfile = viewString(autoUpdate, cfg.AutoUpdateProfile, "profile")
		cfg.AutoUpdateBinary = viewString(autoUpdate, cfg.AutoUpdateBinary, "binary_path", "binaryPath")
		cfg.AutoUpdateStateFile = viewString(autoUpdate, cfg.AutoUpdateStateFile, "state_file", "stateFile")
	}
	if priv := viewSub(view, "priv"); priv != nil {
		cfg.PrivHelper = viewString(priv, cfg.PrivHelper, "helper")
		cfg.PrivSystemd = viewBool(priv, cfg.PrivSystemd, "systemd")
		cfg.PrivPackages = viewBool(priv, cfg.PrivPackages, "packages")
		cfg.PrivFirewall = viewBool(priv, cfg.PrivFirewall, "firewall")
	}
	if modules := viewSub(view, "modules"); modules != nil {
		if list, ok := viewStringList(modules, "enabled"); ok {
			cfg.ModulesEnabled = list
		}
		if list, ok := viewStringList(modules, "disabled"); ok {
			cfg.ModulesDisabled = list
		}
	}
	return cfg
}

// UploadSettings is the managed-upload subset of the daemon config.
type UploadSettings struct {
	LogsUploadEnabled   bool
	StatusUploadEnabled bool
	ManagedContainers   []string
	ManagedComposes     []string
}

// UploadSettingsFromConfig extracts the upload subset of a parsed config.
func UploadSettingsFromConfig(cfg DaemonConfig) UploadSettings {
	return UploadSettings{
		LogsUploadEnabled:   cfg.LogsUploadEnabled,
		StatusUploadEnabled: cfg.StatusUploadEnabled,
		ManagedContainers:   append([]string(nil), cfg.ManagedContainers...),
		ManagedComposes:     append([]string(nil), cfg.ManagedComposes...),
	}
}

// ParseUploadSettingsView reads the upload subset out of GET /api/v1/config.
func ParseUploadSettingsView(raw map[string]any) (UploadSettings, bool) {
	view, found := unwrapConfigView(raw)
	if view == nil {
		return UploadSettings{}, false
	}
	settings := UploadSettings{}
	recognized := found
	if v, ok := viewLookup(view, "logs_upload_enabled", "logsUploadEnabled"); ok {
		recognized = true
		if b, ok := v.(bool); ok {
			settings.LogsUploadEnabled = b
		}
	}
	if v, ok := viewLookup(view, "status_upload_enabled", "statusUploadEnabled"); ok {
		recognized = true
		if b, ok := v.(bool); ok {
			settings.StatusUploadEnabled = b
		}
	}
	if list, ok := viewStringList(view, "managed_containers", "managedContainers"); ok {
		recognized = true
		settings.ManagedContainers = list
	}
	if list, ok := viewStringList(view, "managed_composes", "managedComposes"); ok {
		recognized = true
		settings.ManagedComposes = list
	}
	return settings, recognized
}

// UploadSettingsPatch returns the full PATCH body for settings.
func UploadSettingsPatch(s UploadSettings) map[string]any {
	return map[string]any{
		"logsUploadEnabled":   s.LogsUploadEnabled,
		"statusUploadEnabled": s.StatusUploadEnabled,
		"managedContainers":   nonNilStrings(s.ManagedContainers),
		"managedComposes":     nonNilStrings(s.ManagedComposes),
	}
}

// UploadSettingsChangedPatch returns only the keys that differ from before.
func UploadSettingsChangedPatch(before, after UploadSettings) map[string]any {
	patch := map[string]any{}
	if before.LogsUploadEnabled != after.LogsUploadEnabled {
		patch["logsUploadEnabled"] = after.LogsUploadEnabled
	}
	if before.StatusUploadEnabled != after.StatusUploadEnabled {
		patch["statusUploadEnabled"] = after.StatusUploadEnabled
	}
	if !sameStringSlice(before.ManagedContainers, after.ManagedContainers) {
		patch["managedContainers"] = nonNilStrings(after.ManagedContainers)
	}
	if !sameStringSlice(before.ManagedComposes, after.ManagedComposes) {
		patch["managedComposes"] = nonNilStrings(after.ManagedComposes)
	}
	return patch
}
