package maidcafe

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// AllowedFileRootModes is the permission-mode set the privileged helper
// accepts for a file root.
var AllowedFileRootModes = map[string]bool{
	"0600": true, "0640": true, "0644": true,
	"0700": true, "0750": true, "0755": true,
}

var fileRootProfilePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// FileRoot is one directory the daemon file API may serve.
type FileRoot struct {
	Path       string
	Privileged bool
	Profile    string
	Modes      []string
}

// Clone returns a deep copy of the root, including its mode list.
func (r FileRoot) Clone() FileRoot {
	r.Modes = append([]string(nil), r.Modes...)
	return r
}

// Normalized returns a copy with the default modes filled in.
func (r FileRoot) Normalized() FileRoot {
	modes := append([]string(nil), r.Modes...)
	if len(modes) == 0 {
		modes = []string{"0644", "0640"}
	}
	r.Modes = modes
	return r
}

// Valid reports whether the root can be written to a daemon config and, when
// privileged, to the helper grant file.
func (r FileRoot) Valid() bool {
	path := strings.TrimSpace(r.Path)
	if path == "" || !strings.HasPrefix(path, "/") {
		return false
	}
	if !r.Privileged {
		return true
	}
	if !fileRootProfilePattern.MatchString(r.Profile) {
		return false
	}
	modes := r.Modes
	if len(modes) == 0 {
		modes = []string{"0644", "0640"}
	}
	for _, mode := range modes {
		if !AllowedFileRootModes[mode] {
			return false
		}
	}
	return true
}

func parseTomlScalarString(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, `"`) {
		if s, err := strconv.Unquote(raw); err == nil {
			return s
		}
		return strings.Trim(raw, `"`)
	}
	if strings.HasPrefix(raw, `'`) && strings.HasSuffix(raw, `'`) && len(raw) >= 2 {
		return raw[1 : len(raw)-1]
	}
	return raw
}

func parseTomlBool(raw string) bool {
	return strings.EqualFold(strings.TrimSpace(raw), "true")
}

func parseTomlStringList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if v, ok := parseTomlValue(raw).([]string); ok {
		return v
	}
	// Tolerant fallback for a list that reaches us without enclosing brackets.
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		raw = raw[1 : len(raw)-1]
	}
	var out []string
	for _, part := range splitTomlList(raw) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, parseTomlScalarString(part))
	}
	return out
}

// arrayBalanced reports whether brackets outside strings are closed.
func arrayBalanced(raw string) bool {
	depth := 0
	inString := false
	escaped := false
	for _, r := range raw {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && inString {
			escaped = true
			continue
		}
		if r == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		}
	}
	return depth <= 0 && !inString
}

func normalizeTomlSection(line string) (string, bool) {
	trimmed := strings.TrimSpace(stripTOMLComment(line))
	if strings.HasPrefix(trimmed, "[[") && strings.HasSuffix(trimmed, "]]") {
		return strings.TrimSpace(trimmed[2 : len(trimmed)-2]), true
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		return strings.TrimSpace(trimmed[1 : len(trimmed)-1]), true
	}
	return "", false
}

// ParseFileRoots reads [[daemon.files.roots]] entries and the legacy bare
// `roots = [...]` list from a daemon config.
func ParseFileRoots(text string) []FileRoot {
	var roots []FileRoot
	section := ""
	var entry *FileRoot
	pendingKey := ""
	var pending strings.Builder

	commitEntry := func() {
		if entry != nil && strings.TrimSpace(entry.Path) != "" {
			roots = append(roots, entry.Normalized())
		}
		entry = nil
	}
	commitPending := func() {
		if pendingKey == "" {
			return
		}
		raw := pending.String()
		pending.Reset()
		key := pendingKey
		pendingKey = ""
		if section == "daemon.files.roots" {
			if entry != nil && (key == "modes" || key == "mode") {
				entry.Modes = parseTomlStringList(raw)
			}
			return
		}
		if section == "daemon.files" && (key == "roots" || key == "root") {
			for _, path := range parseTomlStringList(raw) {
				if strings.TrimSpace(path) != "" {
					roots = append(roots, FileRoot{Path: strings.TrimSpace(path)}.Normalized())
				}
			}
		}
	}
	apply := func(key, raw string) {
		key = strings.ToLower(strings.TrimSpace(key))
		if section == "daemon.files.roots" {
			if entry == nil {
				entry = &FileRoot{}
			}
			switch key {
			case "path":
				entry.Path = parseTomlScalarString(raw)
			case "privileged", "privilegedwrite":
				entry.Privileged = parseTomlBool(raw)
			case "profile":
				entry.Profile = parseTomlScalarString(raw)
			case "modes", "mode":
				entry.Modes = parseTomlStringList(raw)
			}
			return
		}
		if section == "daemon.files" && (key == "roots" || key == "root") {
			for _, path := range parseTomlStringList(raw) {
				if strings.TrimSpace(path) != "" {
					roots = append(roots, FileRoot{Path: strings.TrimSpace(path)}.Normalized())
				}
			}
		}
	}

	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(stripTOMLComment(rawLine))
		if pendingKey != "" {
			pending.WriteString(" ")
			pending.WriteString(line)
			if arrayBalanced(pending.String()) {
				commitPending()
			}
			continue
		}
		if line == "" {
			continue
		}
		if name, ok := normalizeTomlSection(line); ok {
			commitEntry()
			section = name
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
		apply(key, raw)
	}
	if pendingKey != "" {
		commitPending()
	}
	commitEntry()
	return roots
}

func encodeFileRoots(roots []FileRoot) string {
	var b strings.Builder
	for i, root := range roots {
		root = root.Normalized()
		if i > 0 || b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("[[daemon.files.roots]]\n")
		b.WriteString("path = " + TomlString(root.Path) + "\n")
		if root.Privileged {
			b.WriteString("privileged = true\n")
			if strings.TrimSpace(root.Profile) != "" {
				b.WriteString("profile = " + TomlString(root.Profile) + "\n")
			}
			if len(root.Modes) > 0 {
				b.WriteString("modes = " + TomlStringList(root.Modes) + "\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// ReplaceFileRoots strips every [[daemon.files.roots]] block and bare roots
// list from the [daemon.files] table and writes roots in their place.
func ReplaceFileRoots(config string, roots []FileRoot) string {
	lines := strings.Split(config, "\n")
	kept := make([]string, 0, len(lines))
	section := ""
	inRootsBlock := false
	skipBareRoots := false
	bareDepth := 0
	for _, line := range lines {
		if skipBareRoots {
			bareDepth += bracketDelta(line)
			if bareDepth <= 0 {
				skipBareRoots = false
			}
			continue
		}
		if inRootsBlock {
			if _, ok := normalizeTomlSection(line); ok {
				inRootsBlock = false
			} else {
				continue
			}
		}
		if name, ok := normalizeTomlSection(line); ok {
			section = name
			if name == "daemon.files.roots" {
				inRootsBlock = true
				continue
			}
			kept = append(kept, line)
			continue
		}
		if section == "daemon.files" {
			trimmed := strings.TrimSpace(stripTOMLComment(line))
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "roots") || strings.HasPrefix(lower, "root ") || strings.HasPrefix(lower, "root=") {
				keyEnd := strings.IndexAny(lower, "= \t")
				key := lower
				if keyEnd >= 0 {
					key = strings.TrimSpace(lower[:keyEnd])
				}
				if key == "roots" || key == "root" {
					// Drop single or multi-line bare root list assignment.
					rest := ""
					if _, after, ok := strings.Cut(line, "="); ok {
						rest = after
					}
					if bracketDelta(rest) > 0 {
						skipBareRoots = true
						bareDepth = bracketDelta(rest)
					}
					continue
				}
			}
		}
		kept = append(kept, line)
	}
	// Trim blank lines at the end of the [daemon.files] section before
	// inserting the generated blocks.
	fileHeader := -1
	for i, line := range kept {
		if name, ok := normalizeTomlSection(line); ok && name == "daemon.files" {
			fileHeader = i
			break
		}
	}
	if len(roots) == 0 {
		return strings.Join(kept, "\n")
	}
	block := strings.Split(encodeFileRoots(roots), "\n")
	if fileHeader < 0 {
		out := strings.TrimRight(strings.Join(kept, "\n"), "\n")
		if out != "" {
			out += "\n\n"
		}
		return out + block[0] + "\n" + strings.Join(block[1:], "\n") + "\n"
	}
	end := len(kept)
	for i := fileHeader + 1; i < len(kept); i++ {
		if _, ok := normalizeTomlSection(kept[i]); ok {
			end = i
			break
		}
	}
	insertAt := end
	for insertAt > fileHeader+1 && strings.TrimSpace(kept[insertAt-1]) == "" {
		insertAt--
	}
	next := make([]string, 0, len(kept)+len(block)+2)
	next = append(next, kept[:insertAt]...)
	next = append(next, "")
	next = append(next, block...)
	if end < len(kept) {
		next = append(next, "")
	}
	next = append(next, kept[end:]...)
	return strings.Join(next, "\n")
}

func bracketDelta(s string) int {
	depth := 0
	inString := false
	escaped := false
	for _, r := range s {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && inString {
			escaped = true
			continue
		}
		if r == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		}
	}
	return depth
}

// PatchDaemonConfigText updates every modeled field of cfg in current while
// keeping unknown keys, tables and comments intact.
func PatchDaemonConfigText(current string, cfg DaemonConfig) string {
	daemonUpdates := map[string]any{
		"transport":               cfg.Transport,
		"metricsSecret":           cfg.MetricsSecret,
		"cloudUrl":                cfg.CloudURL,
		"cloudSecret":             cfg.CloudSecret,
		"cloudTransport":          cfg.CloudTransport,
		"cloudGrpcUrl":            cfg.CloudGrpcURL,
		"cloudGrpcTls":            cfg.CloudGrpcTLS,
		"cloudGrpcCaFile":         cfg.CloudGrpcCaFile,
		"cloudGrpcServerName":     cfg.CloudGrpcServerName,
		"metricsHistoryPath":      cfg.MetricsHistoryPath,
		"metricsRetentionDays":    cfg.MetricsRetentionDays,
		"auditPath":               cfg.AuditPath,
		"actionsDir":              cfg.ActionsDir,
		"alarmsDir":               cfg.AlarmsDir,
		"jobsDir":                 cfg.JobsDir,
		"logsDir":                 cfg.LogsDir,
		"logAlertsDir":            cfg.LogAlertsDir,
		"metricsInterval":         cfg.MetricsInterval,
		"streamInterval":          cfg.StreamInterval,
		"containersInterval":      cfg.ContainersInterval,
		"imagesInterval":          cfg.ImagesInterval,
		"processesInterval":       cfg.ProcessesInterval,
		"systemdInterval":         cfg.SystemdInterval,
		"runtimesInterval":        cfg.RuntimesInterval,
		"databaseMetricsInterval": cfg.DatabaseMetricsInterval,
		"logsInterval":            cfg.LogsInterval,
		"updateCheckInterval":     cfg.UpdateCheckInterval,
		"processesLimit":          cfg.ProcessesLimit,
		"runtimes":                nonNilStrings(cfg.Runtimes),
		"watchedProcesses":        nonNilStrings(cfg.WatchedProcesses),
		"watchedProcessesFile":    cfg.WatchedProcessesFile,
		"requestTimeout":          cfg.RequestTimeout,
		"scriptTimeout":           cfg.ScriptTimeout,
		"slowOpTimeout":           cfg.SlowOpTimeout,
		"maxBodyBytes":            cfg.MaxBodyBytes,
		"maxConcurrentRuns":       cfg.MaxConcurrentRuns,
		"logsUploadEnabled":       cfg.LogsUploadEnabled,
		"logsUploadInterval":      cfg.LogsUploadInterval,
		"logsUploadBatchLines":    cfg.LogsUploadBatchLines,
		"logsUploadMinLevel":      cfg.LogsUploadMinLevel,
		"statusUploadEnabled":     cfg.StatusUploadEnabled,
		"managedContainers":       nonNilStrings(cfg.ManagedContainers),
		"managedComposes":         nonNilStrings(cfg.ManagedComposes),
	}
	if strings.TrimSpace(cfg.ID) != "" {
		daemonUpdates["id"] = cfg.ID
	}
	if strings.TrimSpace(cfg.Version) != "" {
		daemonUpdates["version"] = cfg.Version
	}
	transport := cfg.Transport
	if transport == "" {
		transport = "http"
	}
	daemonUpdates["transport"] = transport
	if transport != "stdio" {
		host := cfg.ListenHost
		if strings.TrimSpace(host) == "" {
			host = "127.0.0.1"
		}
		port := cfg.Port
		if port == 0 {
			port = DefaultPort
		}
		daemonUpdates["listen"] = fmt.Sprintf("%s:%d", host, port)
	}
	patched := PatchTomlTable(current, "daemon", daemonUpdates)
	patched = PatchTomlTable(patched, "daemon.modules", map[string]any{
		"enabled":  nonNilStrings(cfg.ModulesEnabled),
		"disabled": nonNilStrings(cfg.ModulesDisabled),
	})
	existing := ParseDaemonConfig(current)
	shells := cfg.TerminalShells
	origins := cfg.TerminalOrigins
	if len(shells) == 0 {
		shells = existing.TerminalShells
	}
	if len(origins) == 0 {
		origins = existing.TerminalOrigins
	}
	if len(shells) == 0 && (cfg.TerminalEnabled || cfg.RelayEnabled) {
		shells = []string{"/bin/bash"}
	}
	if len(origins) == 0 && cfg.TerminalEnabled {
		origins = []string{"https://mkw.solsynth.dev"}
	}
	patched = PatchTomlTable(patched, "daemon.terminal", map[string]any{
		"enabled":        cfg.TerminalEnabled,
		"secret":         cfg.TerminalSecret,
		"shells":         nonNilStrings(shells),
		"users":          nonNilStrings(cfg.TerminalUsers),
		"cwd":            cfg.TerminalCwd,
		"env":            nonNilStrings(cfg.TerminalEnv),
		"allowedOrigins": nonNilStrings(origins),
		"allowRemote":    cfg.TerminalAllowRemote,
		"maxSessions":    cfg.TerminalMaxSessions,
		"idleTimeout":    cfg.TerminalIdleTimeout,
		"maxLifetime":    cfg.TerminalMaxLifetime,
	})
	patched = PatchTomlTable(patched, "daemon.terminal.relay", map[string]any{
		"enabled":  cfg.RelayEnabled,
		"users":    nonNilStrings(cfg.RelayUsers),
		"pollWait": cfg.RelayPollWait,
	})
	patched = PatchTomlTable(patched, "daemon.files", map[string]any{
		"enabled":        cfg.FilesEnabled,
		"secret":         cfg.FilesSecret,
		"allowWrite":     cfg.FilesAllowWrite,
		"maxReadBytes":   cfg.FilesMaxRead,
		"maxWriteBytes":  cfg.FilesMaxWrite,
		"maxListEntries": cfg.FilesMaxList,
	})
	patched = ReplaceFileRoots(patched, cfg.FilesRoots)
	patched = PatchTomlTable(patched, "daemon.agent", map[string]any{
		"enabled": cfg.AgentEnabled,
		"secret":  cfg.AgentSecret,
	})
	patched = PatchTomlTable(patched, "daemon.compose", map[string]any{
		"stacksPath": cfg.ComposeStacksPath,
		"scanRoots":  nonNilStrings(cfg.ComposeScanRoots),
		"scanDepth":  cfg.ComposeScanDepth,
	})
	patched = PatchTomlTable(patched, "daemon.autoUpdate", map[string]any{
		"enabled":         cfg.AutoUpdateEnabled,
		"channel":         cfg.AutoUpdateChannel,
		"interval":        cfg.AutoUpdateInterval,
		"distributionApi": cfg.AutoUpdateAPI,
		"productId":       cfg.AutoUpdateProduct,
		"profile":         cfg.AutoUpdateProfile,
		"binaryPath":      cfg.AutoUpdateBinary,
		"stateFile":       cfg.AutoUpdateStateFile,
	})
	patched = PatchTomlTable(patched, "daemon.priv", map[string]any{
		"helper":   cfg.PrivHelper,
		"systemd":  cfg.PrivSystemd,
		"packages": cfg.PrivPackages,
		"firewall": cfg.PrivFirewall,
	})
	return patched
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// RenderDaemonConfig renders a complete daemon configuration for cfg.
func RenderDaemonConfig(cfg DaemonConfig) string {
	return PatchDaemonConfigText("", cfg)
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ConfigAPIPatch returns only the changed keys the daemon's config PATCH
// endpoint accepts.
func ConfigAPIPatch(before, after DaemonConfig) map[string]any {
	patch := map[string]any{}
	if before.StatusUploadEnabled != after.StatusUploadEnabled {
		patch["statusUploadEnabled"] = after.StatusUploadEnabled
	}
	if before.LogsUploadEnabled != after.LogsUploadEnabled {
		patch["logsUploadEnabled"] = after.LogsUploadEnabled
	}
	if !sameStringSlice(before.ManagedContainers, after.ManagedContainers) {
		patch["managedContainers"] = nonNilStrings(after.ManagedContainers)
	}
	if !sameStringSlice(before.ManagedComposes, after.ManagedComposes) {
		patch["managedComposes"] = nonNilStrings(after.ManagedComposes)
	}
	type strField struct {
		key    string
		before string
		after  string
		apiKey string
	}
	for _, f := range []strField{
		{"metricsInterval", before.MetricsInterval, after.MetricsInterval, "metricsInterval"},
		{"streamInterval", before.StreamInterval, after.StreamInterval, "streamInterval"},
		{"containersInterval", before.ContainersInterval, after.ContainersInterval, "containersInterval"},
		{"imagesInterval", before.ImagesInterval, after.ImagesInterval, "imagesInterval"},
		{"processesInterval", before.ProcessesInterval, after.ProcessesInterval, "processesInterval"},
		{"systemdInterval", before.SystemdInterval, after.SystemdInterval, "systemdInterval"},
		{"runtimesInterval", before.RuntimesInterval, after.RuntimesInterval, "runtimesInterval"},
		{"databaseMetricsInterval", before.DatabaseMetricsInterval, after.DatabaseMetricsInterval, "databaseMetricsInterval"},
		{"logsInterval", before.LogsInterval, after.LogsInterval, "logsInterval"},
		{"updateCheckInterval", before.UpdateCheckInterval, after.UpdateCheckInterval, "updateCheckInterval"},
		{"requestTimeout", before.RequestTimeout, after.RequestTimeout, "requestTimeout"},
		{"scriptTimeout", before.ScriptTimeout, after.ScriptTimeout, "scriptTimeout"},
		{"slowOpTimeout", before.SlowOpTimeout, after.SlowOpTimeout, "slowOpTimeout"},
		{"logsUploadInterval", before.LogsUploadInterval, after.LogsUploadInterval, "logsUploadInterval"},
		{"logsUploadMinLevel", before.LogsUploadMinLevel, after.LogsUploadMinLevel, "logsUploadMinLevel"},
	} {
		if f.before != f.after {
			patch[f.apiKey] = f.after
		}
	}
	if before.MaxBodyBytes != after.MaxBodyBytes {
		patch["maxBodyBytes"] = after.MaxBodyBytes
	}
	if before.MaxConcurrentRuns != after.MaxConcurrentRuns {
		patch["maxConcurrentRuns"] = after.MaxConcurrentRuns
	}
	if before.ProcessesLimit != after.ProcessesLimit {
		patch["processesLimit"] = after.ProcessesLimit
	}
	if before.MetricsRetentionDays != after.MetricsRetentionDays {
		patch["metricsRetentionDays"] = after.MetricsRetentionDays
	}
	if before.LogsUploadBatchLines != after.LogsUploadBatchLines {
		patch["logsUploadBatchLines"] = after.LogsUploadBatchLines
	}
	return patch
}

// ConfigOnlyAPIDiff returns the changed PATCH body and whether every change
// between before and after is in the daemon API's writable subset.
func ConfigOnlyAPIDiff(before, after DaemonConfig) (map[string]any, bool) {
	patch := ConfigAPIPatch(before, after)
	if daemonConfigNonAPIChanged(before, after) {
		return patch, false
	}
	return patch, true
}

func daemonConfigNonAPIChanged(a, b DaemonConfig) bool {
	if a.ID != b.ID || a.Version != b.Version || a.Transport != b.Transport ||
		a.ListenHost != b.ListenHost || a.Port != b.Port || a.MetricsSecret != b.MetricsSecret ||
		a.CloudURL != b.CloudURL || a.CloudSecret != b.CloudSecret || a.CloudTransport != b.CloudTransport ||
		a.CloudGrpcURL != b.CloudGrpcURL || a.CloudGrpcTLS != b.CloudGrpcTLS ||
		a.CloudGrpcCaFile != b.CloudGrpcCaFile || a.CloudGrpcServerName != b.CloudGrpcServerName ||
		a.MetricsHistoryPath != b.MetricsHistoryPath || a.AuditPath != b.AuditPath ||
		a.ActionsDir != b.ActionsDir || a.AlarmsDir != b.AlarmsDir || a.JobsDir != b.JobsDir ||
		a.LogsDir != b.LogsDir || a.LogAlertsDir != b.LogAlertsDir ||
		a.WatchedProcessesFile != b.WatchedProcessesFile ||
		!sameStringSlice(a.Runtimes, b.Runtimes) || !sameStringSlice(a.WatchedProcesses, b.WatchedProcesses) ||
		!sameStringSlice(a.ModulesEnabled, b.ModulesEnabled) || !sameStringSlice(a.ModulesDisabled, b.ModulesDisabled) ||
		a.TerminalEnabled != b.TerminalEnabled || a.TerminalSecret != b.TerminalSecret ||
		!sameStringSlice(a.TerminalShells, b.TerminalShells) || !sameStringSlice(a.TerminalUsers, b.TerminalUsers) ||
		a.TerminalCwd != b.TerminalCwd || !sameStringSlice(a.TerminalEnv, b.TerminalEnv) ||
		!sameStringSlice(a.TerminalOrigins, b.TerminalOrigins) || a.TerminalAllowRemote != b.TerminalAllowRemote ||
		a.TerminalMaxSessions != b.TerminalMaxSessions || a.TerminalIdleTimeout != b.TerminalIdleTimeout ||
		a.TerminalMaxLifetime != b.TerminalMaxLifetime || a.RelayEnabled != b.RelayEnabled ||
		!sameStringSlice(a.RelayUsers, b.RelayUsers) || a.RelayPollWait != b.RelayPollWait ||
		a.FilesEnabled != b.FilesEnabled || a.FilesSecret != b.FilesSecret || a.FilesAllowWrite != b.FilesAllowWrite ||
		a.FilesMaxRead != b.FilesMaxRead || a.FilesMaxWrite != b.FilesMaxWrite || a.FilesMaxList != b.FilesMaxList ||
		!fileRootsEqual(a.FilesRoots, b.FilesRoots) ||
		a.AgentEnabled != b.AgentEnabled || a.AgentSecret != b.AgentSecret ||
		a.ComposeStacksPath != b.ComposeStacksPath || !sameStringSlice(a.ComposeScanRoots, b.ComposeScanRoots) ||
		a.ComposeScanDepth != b.ComposeScanDepth ||
		a.AutoUpdateEnabled != b.AutoUpdateEnabled || a.AutoUpdateChannel != b.AutoUpdateChannel ||
		a.AutoUpdateInterval != b.AutoUpdateInterval || a.AutoUpdateAPI != b.AutoUpdateAPI ||
		a.AutoUpdateProduct != b.AutoUpdateProduct || a.AutoUpdateProfile != b.AutoUpdateProfile ||
		a.AutoUpdateBinary != b.AutoUpdateBinary || a.AutoUpdateStateFile != b.AutoUpdateStateFile ||
		a.PrivHelper != b.PrivHelper || a.PrivSystemd != b.PrivSystemd ||
		a.PrivPackages != b.PrivPackages || a.PrivFirewall != b.PrivFirewall {
		return true
	}
	return false
}

// FileRootsEqual reports whether two file-root lists are equal after
// normalization.
func FileRootsEqual(a, b []FileRoot) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		an, bn := a[i].Normalized(), b[i].Normalized()
		if an.Path != bn.Path || an.Privileged != bn.Privileged || an.Profile != bn.Profile ||
			!sameStringSlice(an.Modes, bn.Modes) {
			return false
		}
	}
	return true
}

func fileRootsEqual(a, b []FileRoot) bool { return FileRootsEqual(a, b) }
