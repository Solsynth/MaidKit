package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// maidcafeOpResult is one install/update/uninstall run shown inline in the
// MaidCafe tab.
type maidcafeOpResult struct {
	Title   string
	Summary string
	Success bool
	Script  string
	Output  string
}

type maidcafeUploadBaseline struct {
	Logs           bool
	Status         bool
	Containers     string
	Composes       string
	ContainersList []string
	ComposesList   []string
	Loaded         bool
}

// maidcafeTabState holds all per-server UI state for the MaidCafe tab. It is
// stored in serverDetailState.extraFor("maidcafe", ...) so no app/view file
// needs to know about it.
type maidcafeTabState struct {
	view *ui.Signal[string]

	// Connectivity
	connBusy     *ui.Signal[bool]
	connReports  *ui.Signal[[]maidcafe.ConnectivityReport]
	connError    *ui.Signal[string]
	connTerminal *ui.Signal[bool]

	// Install / detect / uninstall
	artBusy       *ui.Signal[bool]
	artResult     *ui.Signal[*maidcafeOpResult]
	artURL        *ui.Signal[string]
	detect        *ui.Signal[*maidcafe.InstallDetection]
	detectBusy    *ui.Signal[bool]
	uninstallUser *ui.Signal[bool]

	// Config
	cfgLoading  *ui.Signal[bool]
	cfgSaving   *ui.Signal[bool]
	cfgError    *ui.Signal[string]
	cfgSource   *ui.Signal[string]
	cfgLoaded   *ui.Signal[bool]
	cfgRaw      *ui.Signal[string]
	cfgRawMode  *ui.Signal[bool]
	cfgRawText  *ui.Signal[string]
	cfgText     map[string]*ui.Signal[string]
	cfgBool     map[string]*ui.Signal[bool]
	cfgBaseline *maidcafe.DaemonConfig

	// Uploads
	upLoading    *ui.Signal[bool]
	upSaving     *ui.Signal[bool]
	upError      *ui.Signal[string]
	upSource     *ui.Signal[string]
	upLogs       *ui.Signal[bool]
	upStatus     *ui.Signal[bool]
	upContainers *ui.Signal[string]
	upComposes   *ui.Signal[string]
	upBaseline   maidcafeUploadBaseline

	// Alarms
	alarmLoading *ui.Signal[bool]
	alarmError   *ui.Signal[string]
	alarmSource  *ui.Signal[string]
	alarms       *ui.Signal[[]maidcafe.Alarm]

	// Actions
	actLoading     *ui.Signal[bool]
	actError       *ui.Signal[string]
	actions        *ui.Signal[[]maidcafe.Action]
	actDialogOpen  *ui.Signal[bool]
	actSelected    *ui.Signal[string]
	actParams      *ui.Signal[string]
	actDialogError *ui.Signal[string]
	actBusy        *ui.Signal[string]
	actResult      *ui.Signal[*maidcafe.ActionRunResult]

	// Files
	filesLoading   *ui.Signal[bool]
	filesError     *ui.Signal[string]
	filesSource    *ui.Signal[string]
	fileRoots      *ui.Signal[[]maidcafe.FileRoot]
	filesListBusy  *ui.Signal[bool]
	filesListError *ui.Signal[string]
	filesPath      *ui.Signal[string]
	files          *ui.Signal[[]maidcafe.FileEntry]

	// Audit
	auditLoading *ui.Signal[bool]
	auditError   *ui.Signal[string]
	auditEntries *ui.Signal[[]maidcafe.AuditEntry]
	auditBusy    *ui.Signal[bool]

	// One-shot loader guards (main thread only).
	cfgLoadedOnce   bool
	upLoadedOnce    bool
	alarmLoadedOnce bool
	actLoadedOnce   bool
	filesLoadedOnce bool
	auditLoadedOnce bool
}

type maidcafeCfgFieldSpec struct {
	Key    string
	Label  string
	Bool   bool
	Secret bool
}

var maidcafeCfgFieldSpecs = []maidcafeCfgFieldSpec{
	{"id", "Daemon ID", false, false},
	{"version", "Version", false, false},
	{"transport", "Transport (http/stdio)", false, false},
	{"listenHost", "Listen host", false, false},
	{"port", "Listen port", false, false},
	{"metricsSecret", "Metrics/API secret", false, true},
	{"cloudUrl", "Cloud URL", false, false},
	{"cloudSecret", "Cloud secret", false, true},
	{"cloudTransport", "Cloud transport (auto/grpc/http)", false, false},

	{"metricsInterval", "Metrics interval", false, false},
	{"streamInterval", "Stream interval", false, false},
	{"containersInterval", "Containers interval", false, false},
	{"imagesInterval", "Images interval", false, false},
	{"processesInterval", "Processes interval", false, false},
	{"systemdInterval", "Systemd interval", false, false},
	{"runtimesInterval", "Runtimes interval", false, false},
	{"databaseMetricsInterval", "Database metrics interval", false, false},
	{"logsInterval", "Logs interval", false, false},
	{"updateCheckInterval", "Update check interval", false, false},
	{"requestTimeout", "Request timeout", false, false},
	{"scriptTimeout", "Script timeout", false, false},
	{"slowOpTimeout", "Slow op timeout", false, false},
	{"processesLimit", "Processes limit", false, false},
	{"maxBodyBytes", "Max body bytes", false, false},
	{"maxConcurrentRuns", "Max concurrent runs", false, false},
	{"runtimes", "Runtimes (comma separated)", false, false},
	{"watchedProcesses", "Watched processes (comma separated)", false, false},

	{"modulesEnabled", "Modules allowlist (empty = all)", false, false},
	{"modulesDisabled", "Modules denylist", false, false},

	{"terminalEnabled", "Terminal enabled", true, false},
	{"terminalSecret", "Terminal secret", false, true},
	{"terminalShells", "Terminal shells", false, false},
	{"terminalUsers", "Terminal users", false, false},
	{"terminalOrigins", "Terminal allowed origins", false, false},
	{"terminalAllowRemote", "Allow remote terminal", true, false},
	{"terminalMaxSessions", "Terminal max sessions", false, false},
	{"terminalIdleTimeout", "Terminal idle timeout", false, false},
	{"terminalMaxLifetime", "Terminal max lifetime", false, false},
	{"relayEnabled", "Terminal relay enabled", true, false},
	{"relayUsers", "Relay users", false, false},
	{"relayPollWait", "Relay poll wait", false, false},

	{"filesEnabled", "Files API enabled", true, false},
	{"filesSecret", "Files secret", false, true},
	{"filesAllowWrite", "Files allow write", true, false},
	{"filesMaxRead", "Files max read bytes", false, false},
	{"filesMaxWrite", "Files max write bytes", false, false},
	{"filesMaxList", "Files max list entries", false, false},
	{"filesRoots", "File roots (one per line: /path or /path | privileged | profile | 0644,0640)", false, false},

	{"agentEnabled", "Agent enabled", true, false},
	{"agentSecret", "Agent secret", false, true},

	{"composeStacksPath", "Compose stacks path", false, false},
	{"composeScanRoots", "Compose scan roots", false, false},
	{"composeScanDepth", "Compose scan depth", false, false},

	{"autoUpdateEnabled", "Auto-update enabled", true, false},
	{"autoUpdateChannel", "Auto-update channel", false, false},
	{"autoUpdateInterval", "Auto-update interval", false, false},
	{"autoUpdateAPI", "Distribution API", false, false},
	{"autoUpdateProduct", "Product ID", false, false},
	{"autoUpdateProfile", "Profile", false, false},
	{"autoUpdateBinary", "Binary path", false, false},
	{"autoUpdateStateFile", "State file", false, false},

	{"privHelper", "Priv helper path", false, false},
	{"privSystemd", "Priv systemd routing", true, false},
	{"privPackages", "Priv packages routing", true, false},
	{"privFirewall", "Priv firewall routing", true, false},
}

var maidcafeCfgGroups = []struct {
	Title string
	Keys  []string
}{
	{"Identity & cloud", []string{"id", "version", "transport", "listenHost", "port", "metricsSecret", "cloudUrl", "cloudSecret", "cloudTransport"}},
	{"Runtime & limits", []string{"metricsInterval", "streamInterval", "containersInterval", "imagesInterval", "processesInterval", "systemdInterval", "runtimesInterval", "databaseMetricsInterval", "logsInterval", "updateCheckInterval", "requestTimeout", "scriptTimeout", "slowOpTimeout", "processesLimit", "maxBodyBytes", "maxConcurrentRuns", "runtimes", "watchedProcesses"}},
	{"Modules", []string{"modulesEnabled", "modulesDisabled"}},
	{"Terminal & relay", []string{"terminalEnabled", "terminalSecret", "terminalShells", "terminalUsers", "terminalOrigins", "terminalAllowRemote", "terminalMaxSessions", "terminalIdleTimeout", "terminalMaxLifetime", "relayEnabled", "relayUsers", "relayPollWait"}},
	{"File API", []string{"filesEnabled", "filesSecret", "filesAllowWrite", "filesMaxRead", "filesMaxWrite", "filesMaxList", "filesRoots"}},
	{"Agent", []string{"agentEnabled", "agentSecret"}},
	{"Compose", []string{"composeStacksPath", "composeScanRoots", "composeScanDepth"}},
	{"Auto-update", []string{"autoUpdateEnabled", "autoUpdateChannel", "autoUpdateInterval", "autoUpdateAPI", "autoUpdateProduct", "autoUpdateProfile", "autoUpdateBinary", "autoUpdateStateFile"}},
	{"Privileged helper", []string{"privHelper", "privSystemd", "privPackages", "privFirewall"}},
}

func newMaidcafeTabState() *maidcafeTabState {
	ms := &maidcafeTabState{
		view:           ui.NewSignal("overview"),
		connBusy:       ui.NewSignal(false),
		connReports:    ui.NewSignalFunc[[]maidcafe.ConnectivityReport](nil, nil),
		connError:      ui.NewSignal(""),
		connTerminal:   ui.NewSignal(false),
		artBusy:        ui.NewSignal(false),
		artResult:      ui.NewSignal[*maidcafeOpResult](nil),
		artURL:         ui.NewSignal(""),
		detect:         ui.NewSignal[*maidcafe.InstallDetection](nil),
		detectBusy:     ui.NewSignal(false),
		uninstallUser:  ui.NewSignal(false),
		cfgLoading:     ui.NewSignal(false),
		cfgSaving:      ui.NewSignal(false),
		cfgError:       ui.NewSignal(""),
		cfgSource:      ui.NewSignal(""),
		cfgLoaded:      ui.NewSignal(false),
		cfgRaw:         ui.NewSignal(""),
		cfgRawMode:     ui.NewSignal(false),
		cfgRawText:     ui.NewSignal(""),
		cfgText:        map[string]*ui.Signal[string]{},
		cfgBool:        map[string]*ui.Signal[bool]{},
		upLoading:      ui.NewSignal(false),
		upSaving:       ui.NewSignal(false),
		upError:        ui.NewSignal(""),
		upSource:       ui.NewSignal(""),
		upLogs:         ui.NewSignal(false),
		upStatus:       ui.NewSignal(false),
		upContainers:   ui.NewSignal(""),
		upComposes:     ui.NewSignal(""),
		alarmLoading:   ui.NewSignal(false),
		alarmError:     ui.NewSignal(""),
		alarmSource:    ui.NewSignal(""),
		alarms:         ui.NewSignalFunc[[]maidcafe.Alarm](nil, nil),
		actLoading:     ui.NewSignal(false),
		actError:       ui.NewSignal(""),
		actions:        ui.NewSignalFunc[[]maidcafe.Action](nil, nil),
		actDialogOpen:  ui.NewSignal(false),
		actSelected:    ui.NewSignal(""),
		actParams:      ui.NewSignal("{}"),
		actDialogError: ui.NewSignal(""),
		actBusy:        ui.NewSignal(""),
		actResult:      ui.NewSignal[*maidcafe.ActionRunResult](nil),
		filesLoading:   ui.NewSignal(false),
		filesError:     ui.NewSignal(""),
		filesSource:    ui.NewSignal(""),
		fileRoots:      ui.NewSignalFunc[[]maidcafe.FileRoot](nil, nil),
		filesListBusy:  ui.NewSignal(false),
		filesListError: ui.NewSignal(""),
		filesPath:      ui.NewSignal(""),
		files:          ui.NewSignalFunc[[]maidcafe.FileEntry](nil, nil),
		auditLoading:   ui.NewSignal(false),
		auditError:     ui.NewSignal(""),
		auditEntries:   ui.NewSignalFunc[[]maidcafe.AuditEntry](nil, nil),
		auditBusy:      ui.NewSignal(false),
	}
	for _, spec := range maidcafeCfgFieldSpecs {
		if spec.Bool {
			ms.cfgBool[spec.Key] = ui.NewSignal(false)
		} else {
			ms.cfgText[spec.Key] = ui.NewSignal("")
		}
	}
	return ms
}

func maidcafeStateFor(st *serverDetailState) *maidcafeTabState {
	return st.extraFor("maidcafe", func() any { return newMaidcafeTabState() }).(*maidcafeTabState)
}

func splitMaidcafeListInput(value string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';'
	}) {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func formatFileRootsInput(roots []maidcafe.FileRoot) string {
	var lines []string
	for _, root := range roots {
		root = root.Normalized()
		if !root.Privileged {
			lines = append(lines, root.Path)
			continue
		}
		lines = append(lines, strings.Join([]string{
			root.Path, "privileged", root.Profile, strings.Join(root.Modes, ","),
		}, " | "))
	}
	return strings.Join(lines, "\n")
}

func parseFileRootsInput(value string) []maidcafe.FileRoot {
	var roots []maidcafe.FileRoot
	for _, raw := range strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		path := strings.TrimSpace(parts[0])
		if path == "" {
			continue
		}
		root := maidcafe.FileRoot{Path: path}
		if len(parts) > 1 {
			root.Privileged = true
			idx := 1
			if strings.EqualFold(strings.TrimSpace(parts[idx]), "privileged") {
				idx++
			}
			if idx < len(parts) {
				root.Profile = strings.TrimSpace(parts[idx])
				idx++
			}
			if idx < len(parts) && strings.TrimSpace(parts[idx]) != "" {
				for _, mode := range strings.FieldsFunc(parts[idx], func(r rune) bool { return r == ',' || r == ' ' }) {
					if m := strings.TrimSpace(mode); m != "" {
						root.Modes = append(root.Modes, m)
					}
				}
			}
		}
		roots = append(roots, root.Normalized())
	}
	return roots
}

func maidcafeCfgTextField(cfg maidcafe.DaemonConfig, key string) string {
	switch key {
	case "id":
		return cfg.ID
	case "version":
		return cfg.Version
	case "transport":
		return cfg.Transport
	case "listenHost":
		return cfg.ListenHost
	case "port":
		return strconv.Itoa(cfg.Port)
	case "metricsSecret":
		return cfg.MetricsSecret
	case "cloudUrl":
		return cfg.CloudURL
	case "cloudSecret":
		return cfg.CloudSecret
	case "cloudTransport":
		return cfg.CloudTransport
	case "metricsInterval":
		return cfg.MetricsInterval
	case "streamInterval":
		return cfg.StreamInterval
	case "containersInterval":
		return cfg.ContainersInterval
	case "imagesInterval":
		return cfg.ImagesInterval
	case "processesInterval":
		return cfg.ProcessesInterval
	case "systemdInterval":
		return cfg.SystemdInterval
	case "runtimesInterval":
		return cfg.RuntimesInterval
	case "databaseMetricsInterval":
		return cfg.DatabaseMetricsInterval
	case "logsInterval":
		return cfg.LogsInterval
	case "updateCheckInterval":
		return cfg.UpdateCheckInterval
	case "requestTimeout":
		return cfg.RequestTimeout
	case "scriptTimeout":
		return cfg.ScriptTimeout
	case "slowOpTimeout":
		return cfg.SlowOpTimeout
	case "processesLimit":
		return strconv.Itoa(cfg.ProcessesLimit)
	case "maxBodyBytes":
		return strconv.Itoa(cfg.MaxBodyBytes)
	case "maxConcurrentRuns":
		return strconv.Itoa(cfg.MaxConcurrentRuns)
	case "runtimes":
		return strings.Join(cfg.Runtimes, ", ")
	case "watchedProcesses":
		return strings.Join(cfg.WatchedProcesses, ", ")
	case "modulesEnabled":
		return strings.Join(cfg.ModulesEnabled, ", ")
	case "modulesDisabled":
		return strings.Join(cfg.ModulesDisabled, ", ")
	case "terminalSecret":
		return cfg.TerminalSecret
	case "terminalShells":
		return strings.Join(cfg.TerminalShells, ", ")
	case "terminalUsers":
		return strings.Join(cfg.TerminalUsers, ", ")
	case "terminalOrigins":
		return strings.Join(cfg.TerminalOrigins, ", ")
	case "terminalMaxSessions":
		return strconv.Itoa(cfg.TerminalMaxSessions)
	case "terminalIdleTimeout":
		return cfg.TerminalIdleTimeout
	case "terminalMaxLifetime":
		return cfg.TerminalMaxLifetime
	case "relayUsers":
		return strings.Join(cfg.RelayUsers, ", ")
	case "relayPollWait":
		return cfg.RelayPollWait
	case "filesSecret":
		return cfg.FilesSecret
	case "filesMaxRead":
		return strconv.FormatInt(cfg.FilesMaxRead, 10)
	case "filesMaxWrite":
		return strconv.FormatInt(cfg.FilesMaxWrite, 10)
	case "filesMaxList":
		return strconv.Itoa(cfg.FilesMaxList)
	case "filesRoots":
		return formatFileRootsInput(cfg.FilesRoots)
	case "agentSecret":
		return cfg.AgentSecret
	case "composeStacksPath":
		return cfg.ComposeStacksPath
	case "composeScanRoots":
		return strings.Join(cfg.ComposeScanRoots, ", ")
	case "composeScanDepth":
		return strconv.Itoa(cfg.ComposeScanDepth)
	case "autoUpdateChannel":
		return cfg.AutoUpdateChannel
	case "autoUpdateInterval":
		return cfg.AutoUpdateInterval
	case "autoUpdateAPI":
		return cfg.AutoUpdateAPI
	case "autoUpdateProduct":
		return cfg.AutoUpdateProduct
	case "autoUpdateProfile":
		return cfg.AutoUpdateProfile
	case "autoUpdateBinary":
		return cfg.AutoUpdateBinary
	case "autoUpdateStateFile":
		return cfg.AutoUpdateStateFile
	case "privHelper":
		return cfg.PrivHelper
	}
	return ""
}

func maidcafeSetCfgTextField(cfg *maidcafe.DaemonConfig, key, value string) {
	value = strings.TrimSpace(value)
	intVal := func(def int) int {
		if n, err := strconv.Atoi(value); err == nil {
			return n
		}
		return def
	}
	int64Val := func(def int64) int64 {
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			return n
		}
		return def
	}
	switch key {
	case "id":
		cfg.ID = value
	case "version":
		cfg.Version = value
	case "transport":
		cfg.Transport = value
	case "listenHost":
		cfg.ListenHost = value
	case "port":
		cfg.Port = intVal(cfg.Port)
	case "metricsSecret":
		cfg.MetricsSecret = value
	case "cloudUrl":
		cfg.CloudURL = value
	case "cloudSecret":
		cfg.CloudSecret = value
	case "cloudTransport":
		cfg.CloudTransport = value
	case "metricsInterval":
		cfg.MetricsInterval = value
	case "streamInterval":
		cfg.StreamInterval = value
	case "containersInterval":
		cfg.ContainersInterval = value
	case "imagesInterval":
		cfg.ImagesInterval = value
	case "processesInterval":
		cfg.ProcessesInterval = value
	case "systemdInterval":
		cfg.SystemdInterval = value
	case "runtimesInterval":
		cfg.RuntimesInterval = value
	case "databaseMetricsInterval":
		cfg.DatabaseMetricsInterval = value
	case "logsInterval":
		cfg.LogsInterval = value
	case "updateCheckInterval":
		cfg.UpdateCheckInterval = value
	case "requestTimeout":
		cfg.RequestTimeout = value
	case "scriptTimeout":
		cfg.ScriptTimeout = value
	case "slowOpTimeout":
		cfg.SlowOpTimeout = value
	case "processesLimit":
		cfg.ProcessesLimit = intVal(cfg.ProcessesLimit)
	case "maxBodyBytes":
		cfg.MaxBodyBytes = intVal(cfg.MaxBodyBytes)
	case "maxConcurrentRuns":
		cfg.MaxConcurrentRuns = intVal(cfg.MaxConcurrentRuns)
	case "runtimes":
		cfg.Runtimes = splitMaidcafeListInput(value)
	case "watchedProcesses":
		cfg.WatchedProcesses = splitMaidcafeListInput(value)
	case "modulesEnabled":
		cfg.ModulesEnabled = splitMaidcafeListInput(value)
	case "modulesDisabled":
		cfg.ModulesDisabled = splitMaidcafeListInput(value)
	case "terminalSecret":
		cfg.TerminalSecret = value
	case "terminalShells":
		cfg.TerminalShells = splitMaidcafeListInput(value)
	case "terminalUsers":
		cfg.TerminalUsers = splitMaidcafeListInput(value)
	case "terminalOrigins":
		cfg.TerminalOrigins = splitMaidcafeListInput(value)
	case "terminalMaxSessions":
		cfg.TerminalMaxSessions = intVal(cfg.TerminalMaxSessions)
	case "terminalIdleTimeout":
		cfg.TerminalIdleTimeout = value
	case "terminalMaxLifetime":
		cfg.TerminalMaxLifetime = value
	case "relayUsers":
		cfg.RelayUsers = splitMaidcafeListInput(value)
	case "relayPollWait":
		cfg.RelayPollWait = value
	case "filesSecret":
		cfg.FilesSecret = value
	case "filesMaxRead":
		cfg.FilesMaxRead = int64Val(cfg.FilesMaxRead)
	case "filesMaxWrite":
		cfg.FilesMaxWrite = int64Val(cfg.FilesMaxWrite)
	case "filesMaxList":
		cfg.FilesMaxList = intVal(cfg.FilesMaxList)
	case "filesRoots":
		cfg.FilesRoots = parseFileRootsInput(value)
	case "agentSecret":
		cfg.AgentSecret = value
	case "composeStacksPath":
		cfg.ComposeStacksPath = value
	case "composeScanRoots":
		cfg.ComposeScanRoots = splitMaidcafeListInput(value)
	case "composeScanDepth":
		cfg.ComposeScanDepth = intVal(cfg.ComposeScanDepth)
	case "autoUpdateChannel":
		cfg.AutoUpdateChannel = value
	case "autoUpdateInterval":
		cfg.AutoUpdateInterval = value
	case "autoUpdateAPI":
		cfg.AutoUpdateAPI = value
	case "autoUpdateProduct":
		cfg.AutoUpdateProduct = value
	case "autoUpdateProfile":
		cfg.AutoUpdateProfile = value
	case "autoUpdateBinary":
		cfg.AutoUpdateBinary = value
	case "autoUpdateStateFile":
		cfg.AutoUpdateStateFile = value
	case "privHelper":
		cfg.PrivHelper = value
	}
}

func maidcafeCfgBoolField(cfg maidcafe.DaemonConfig, key string) bool {
	switch key {
	case "terminalEnabled":
		return cfg.TerminalEnabled
	case "terminalAllowRemote":
		return cfg.TerminalAllowRemote
	case "relayEnabled":
		return cfg.RelayEnabled
	case "filesEnabled":
		return cfg.FilesEnabled
	case "filesAllowWrite":
		return cfg.FilesAllowWrite
	case "agentEnabled":
		return cfg.AgentEnabled
	case "autoUpdateEnabled":
		return cfg.AutoUpdateEnabled
	case "privSystemd":
		return cfg.PrivSystemd
	case "privPackages":
		return cfg.PrivPackages
	case "privFirewall":
		return cfg.PrivFirewall
	}
	return false
}

func maidcafeSetCfgBoolField(cfg *maidcafe.DaemonConfig, key string, value bool) {
	switch key {
	case "terminalEnabled":
		cfg.TerminalEnabled = value
	case "terminalAllowRemote":
		cfg.TerminalAllowRemote = value
	case "relayEnabled":
		cfg.RelayEnabled = value
	case "filesEnabled":
		cfg.FilesEnabled = value
	case "filesAllowWrite":
		cfg.FilesAllowWrite = value
	case "agentEnabled":
		cfg.AgentEnabled = value
	case "autoUpdateEnabled":
		cfg.AutoUpdateEnabled = value
	case "privSystemd":
		cfg.PrivSystemd = value
	case "privPackages":
		cfg.PrivPackages = value
	case "privFirewall":
		cfg.PrivFirewall = value
	}
}

func (ms *maidcafeTabState) applyConfigForm(cfg maidcafe.DaemonConfig, raw, source string) {
	baseline := cfg
	ms.cfgBaseline = &baseline
	ms.cfgSource.Set(source)
	ms.cfgRaw.Set(raw)
	ms.cfgRawText.Set(raw)
	for _, spec := range maidcafeCfgFieldSpecs {
		if spec.Bool {
			if sig := ms.cfgBool[spec.Key]; sig != nil {
				sig.Set(maidcafeCfgBoolField(cfg, spec.Key))
			}
			continue
		}
		if sig := ms.cfgText[spec.Key]; sig != nil {
			sig.Set(maidcafeCfgTextField(cfg, spec.Key))
		}
	}
	ms.cfgLoaded.Set(true)
}

func (ms *maidcafeTabState) configFromForm() maidcafe.DaemonConfig {
	draft := maidcafe.DefaultDaemonConfig()
	if ms.cfgBaseline != nil {
		draft = *ms.cfgBaseline
		draft.Runtimes = append([]string(nil), ms.cfgBaseline.Runtimes...)
		draft.WatchedProcesses = append([]string(nil), ms.cfgBaseline.WatchedProcesses...)
		draft.ManagedContainers = append([]string(nil), ms.cfgBaseline.ManagedContainers...)
		draft.ManagedComposes = append([]string(nil), ms.cfgBaseline.ManagedComposes...)
		draft.ModulesEnabled = append([]string(nil), ms.cfgBaseline.ModulesEnabled...)
		draft.ModulesDisabled = append([]string(nil), ms.cfgBaseline.ModulesDisabled...)
		draft.TerminalShells = append([]string(nil), ms.cfgBaseline.TerminalShells...)
		draft.TerminalUsers = append([]string(nil), ms.cfgBaseline.TerminalUsers...)
		draft.TerminalEnv = append([]string(nil), ms.cfgBaseline.TerminalEnv...)
		draft.TerminalOrigins = append([]string(nil), ms.cfgBaseline.TerminalOrigins...)
		draft.RelayUsers = append([]string(nil), ms.cfgBaseline.RelayUsers...)
		draft.FilesRoots = append([]maidcafe.FileRoot(nil), ms.cfgBaseline.FilesRoots...)
		draft.ComposeScanRoots = append([]string(nil), ms.cfgBaseline.ComposeScanRoots...)
	}
	for _, spec := range maidcafeCfgFieldSpecs {
		if spec.Bool {
			if sig := ms.cfgBool[spec.Key]; sig != nil {
				maidcafeSetCfgBoolField(&draft, spec.Key, sig.Peek())
			}
			continue
		}
		if sig := ms.cfgText[spec.Key]; sig != nil {
			maidcafeSetCfgTextField(&draft, spec.Key, sig.Peek())
		}
	}
	return draft
}

func (a *App) readMaidCafeConfigSSH(ctx context.Context, srv model.Server, st *serverDetailState) (string, error) {
	out, rc, err := a.detailRunCaptured(ctx, srv, st, rootCommandPrefix(srv.Username)+"cat /etc/maidcafe/config.toml")
	if err != nil {
		return "", err
	}
	if rc != 0 && strings.TrimSpace(out) == "" {
		return "", fmt.Errorf("could not read /etc/maidcafe/config.toml (exit %d)", rc)
	}
	if rc != 0 && !strings.Contains(out, "[") && !strings.Contains(out, "=") {
		return "", fmt.Errorf("could not read /etc/maidcafe/config.toml: %s", strings.TrimSpace(out))
	}
	return out, nil
}

func truncateMaidcafeOutput(text string) string {
	text = strings.TrimRight(text, "\r\n")
	const maxLen = 4000
	if len(text) <= maxLen {
		return text
	}
	return text[:maxLen] + "\n… output truncated"
}

func summarizeMaidcafeCommandError(output string, err error, rc int) string {
	if err != nil {
		return err.Error()
	}
	text := strings.TrimSpace(output)
	if text != "" {
		if len(text) > 600 {
			text = text[len(text)-600:]
		}
		return fmt.Sprintf("command failed (exit %d): %s", rc, text)
	}
	return fmt.Sprintf("command failed with exit code %d", rc)
}

func (a *App) loadMaidCafeConfig(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.cfgLoading.Peek() {
		return
	}
	ms.cfgLoading.Set(true)
	ms.cfgError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var cfg maidcafe.DaemonConfig
		source := ""
		raw := ""
		if mc := a.ensureMaidCafeDaemon(ctx, srv, m); mc != nil {
			if view, err := mc.ConfigView(ctx); err == nil {
				cfg = maidcafe.ParseConfigView(view)
				source = "MaidCafe daemon"
			}
		}
		if source == "" {
			text, err := a.readMaidCafeConfigSSH(ctx, srv, st)
			if err != nil {
				a.post(func() {
					ms.cfgLoading.Set(false)
					ms.cfgError.Set(err.Error())
				})
				return
			}
			raw = text
			cfg = maidcafe.ParseDaemonConfig(text)
			source = "SSH"
		}
		a.post(func() {
			ms.cfgLoading.Set(false)
			ms.applyConfigForm(cfg, raw, source)
			ms.cfgError.Set("")
		})
	}()
}

func (a *App) saveMaidCafeConfig(srv model.Server, m *serverMetric, st *serverDetailState, rawMode bool) {
	ms := maidcafeStateFor(st)
	if ms.cfgSaving.Peek() {
		return
	}
	baseline := ms.cfgBaseline
	var draft maidcafe.DaemonConfig
	if baseline != nil {
		draft = *baseline
	} else {
		draft = maidcafe.DefaultDaemonConfig()
	}
	stdio := strings.TrimSpace(draft.Transport) == "stdio"
	if rawMode {
		content := ms.cfgRawText.Peek()
		if err := maidcafe.ValidateRawConfig(content); err != nil {
			ms.cfgError.Set(err.Error())
			a.notify(iui.ToneDanger, "Configuration not saved: "+err.Error())
			return
		}
		ms.cfgSaving.Set(true)
		ms.cfgError.Set("")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			script := maidcafe.BuildRawConfigWriteScript(content, stdio, true)
			out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
			a.post(func() {
				ms.cfgSaving.Set(false)
				if err != nil || rc != 0 {
					msg := summarizeMaidcafeCommandError(out, err, rc)
					ms.cfgError.Set("Raw config save failed: " + msg)
					a.notify(iui.ToneDanger, "Raw config save failed: "+msg)
					return
				}
				ms.cfgRaw.Set(content)
				ms.cfgError.Set("")
				a.notify(iui.ToneSuccess, "Raw configuration saved")
				a.loadMaidCafeConfig(srv, m, st)
			})
		}()
		return
	}

	// Structured editor: apply the form on top of the baseline, then validate.
	draft = ms.configFromForm()
	if err := maidcafe.ValidateDaemonConfig(draft); err != nil {
		ms.cfgError.Set(err.Error())
		a.notify(iui.ToneDanger, "Configuration not saved: "+err.Error())
		return
	}
	baselineCfg := maidcafe.DefaultDaemonConfig()
	if baseline != nil {
		baselineCfg = *baseline
	}
	if mc := m.getDaemon(); mc != nil && ms.cfgSource.Peek() == "MaidCafe daemon" && baseline != nil {
		if patch, only := maidcafe.ConfigOnlyAPIDiff(baselineCfg, draft); only {
			if len(patch) == 0 {
				a.notify(iui.ToneNeutral, "No configuration changes")
				return
			}
			ms.cfgSaving.Set(true)
			ms.cfgError.Set("")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				_, err := mc.PatchConfig(ctx, patch)
				a.post(func() {
					ms.cfgSaving.Set(false)
					if err != nil {
						msg := "Configuration save failed: " + err.Error()
						ms.cfgError.Set(msg)
						a.notify(iui.ToneDanger, msg)
						return
					}
					saved := draft
					ms.cfgBaseline = &saved
					ms.cfgError.Set("")
					a.notify(iui.ToneSuccess, "Configuration saved")
					a.loadMaidCafeConfig(srv, m, st)
				})
			}()
			return
		}
	}

	ms.cfgSaving.Set(true)
	ms.cfgError.Set("")
	currentRaw := ms.cfgRaw.Peek()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		current := currentRaw
		if strings.TrimSpace(current) == "" {
			if text, err := a.readMaidCafeConfigSSH(ctx, srv, st); err == nil {
				current = text
			}
		}
		script, patched, err := maidcafe.BuildStructuredConfigWriteScript(current, draft, draft.Transport == "stdio", true)
		if err != nil {
			a.post(func() {
				ms.cfgSaving.Set(false)
				ms.cfgError.Set(err.Error())
				a.notify(iui.ToneDanger, "Configuration not saved: "+err.Error())
			})
			return
		}
		out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
		a.post(func() {
			ms.cfgSaving.Set(false)
			if err != nil || rc != 0 {
				msg := summarizeMaidcafeCommandError(out, err, rc)
				ms.cfgError.Set("Configuration save failed: " + msg)
				a.notify(iui.ToneDanger, "Configuration save failed: "+msg)
				return
			}
			ms.cfgRaw.Set(patched)
			saved := draft
			ms.cfgBaseline = &saved
			ms.cfgError.Set("")
			a.notify(iui.ToneSuccess, "Configuration saved")
			a.loadMaidCafeConfig(srv, m, st)
		})
	}()
}

func (a *App) toggleMaidCafeRawMode(m *maidcafeTabState) {
	if m.view.Peek() != "config" {
		return
	}
	if m.cfgRawMode.Peek() {
		m.cfgRawMode.Set(false)
		return
	}
	raw := m.cfgRaw.Peek()
	if strings.TrimSpace(raw) == "" {
		raw = maidcafe.RenderDaemonConfig(m.configFromForm())
	}
	m.cfgRawText.Set(raw)
	m.cfgRawMode.Set(true)
}

func parseMaidcafeUploadList(text string) []string {
	return splitMaidcafeListInput(text)
}

func formatMaidcafeUploadList(values []string) string {
	return strings.Join(values, ", ")
}

func (a *App) loadMaidCafeUploads(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.upLoading.Peek() {
		return
	}
	ms.upLoading.Set(true)
	ms.upError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var settings maidcafe.UploadSettings
		source := ""
		if mc := a.ensureMaidCafeDaemon(ctx, srv, m); mc != nil {
			if view, err := mc.ConfigView(ctx); err == nil {
				if parsed, ok := maidcafe.ParseUploadSettingsView(view); ok {
					settings = parsed
					source = "MaidCafe daemon"
				}
			}
		}
		if source == "" {
			text, err := a.readMaidCafeConfigSSH(ctx, srv, st)
			if err != nil {
				a.post(func() {
					ms.upLoading.Set(false)
					ms.upError.Set(err.Error())
				})
				return
			}
			settings = maidcafe.UploadSettingsFromConfig(maidcafe.ParseDaemonConfig(text))
			source = "SSH"
		}
		a.post(func() {
			ms.upLoading.Set(false)
			ms.upSource.Set(source)
			ms.upLogs.Set(settings.LogsUploadEnabled)
			ms.upStatus.Set(settings.StatusUploadEnabled)
			ms.upContainers.Set(formatMaidcafeUploadList(settings.ManagedContainers))
			ms.upComposes.Set(formatMaidcafeUploadList(settings.ManagedComposes))
			ms.upBaseline = maidcafeUploadBaseline{
				Logs:           settings.LogsUploadEnabled,
				Status:         settings.StatusUploadEnabled,
				Containers:     ms.upContainers.Peek(),
				Composes:       ms.upComposes.Peek(),
				ContainersList: append([]string(nil), settings.ManagedContainers...),
				ComposesList:   append([]string(nil), settings.ManagedComposes...),
				Loaded:         true,
			}
			ms.upError.Set("")
		})
	}()
}

func (a *App) saveMaidCafeUploads(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.upSaving.Peek() {
		return
	}
	next := maidcafe.UploadSettings{
		LogsUploadEnabled:   ms.upLogs.Peek(),
		StatusUploadEnabled: ms.upStatus.Peek(),
		ManagedContainers:   parseMaidcafeUploadList(ms.upContainers.Peek()),
		ManagedComposes:     parseMaidcafeUploadList(ms.upComposes.Peek()),
	}
	before := ms.upBaseline
	prev := maidcafe.UploadSettings{
		LogsUploadEnabled:   before.Logs,
		StatusUploadEnabled: before.Status,
		ManagedContainers:   before.ContainersList,
		ManagedComposes:     before.ComposesList,
	}
	patch := maidcafe.UploadSettingsChangedPatch(prev, next)
	if len(patch) == 0 {
		a.notify(iui.ToneNeutral, "No upload changes")
		return
	}
	ms.upSaving.Set(true)
	ms.upError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var saveErr error
		usedDaemon := false
		if mc := a.ensureMaidCafeDaemon(ctx, srv, m); mc != nil {
			if _, err := mc.PatchConfig(ctx, patch); err == nil {
				usedDaemon = true
			}
		}
		if !usedDaemon {
			script := maidcafe.BuildUploadsPatchScript(next.StatusUploadEnabled, next.LogsUploadEnabled, next.ManagedContainers, next.ManagedComposes)
			out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
			if err != nil || rc != 0 {
				saveErr = fmt.Errorf("%s", summarizeMaidcafeCommandError(out, err, rc))
			}
		}
		a.post(func() {
			ms.upSaving.Set(false)
			if saveErr != nil {
				msg := "Upload settings save failed: " + saveErr.Error()
				ms.upError.Set(msg)
				a.notify(iui.ToneDanger, msg)
				a.loadMaidCafeUploads(srv, m, st)
				return
			}
			ms.upBaseline = maidcafeUploadBaseline{
				Logs:           next.LogsUploadEnabled,
				Status:         next.StatusUploadEnabled,
				Containers:     ms.upContainers.Peek(),
				Composes:       ms.upComposes.Peek(),
				ContainersList: append([]string(nil), next.ManagedContainers...),
				ComposesList:   append([]string(nil), next.ManagedComposes...),
				Loaded:         true,
			}
			ms.upError.Set("")
			a.notify(iui.ToneSuccess, "Upload settings saved")
			a.loadMaidCafeUploads(srv, m, st)
		})
	}()
}

func (a *App) loadMaidCafeAlarms(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.alarmLoading.Peek() {
		return
	}
	ms.alarmLoading.Set(true)
	ms.alarmError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var alarms []maidcafe.Alarm
		source := ""
		if mc := a.ensureMaidCafeDaemon(ctx, srv, m); mc != nil {
			list, err := mc.Alarms(ctx)
			if err == nil {
				alarms = list
				source = "MaidCafe daemon"
			} else if !maidcafe.IsRouteMissing(err) {
				a.post(func() {
					ms.alarmLoading.Set(false)
					ms.alarmError.Set(err.Error())
				})
				return
			}
		}
		if source == "" {
			out, _, err := a.detailRunCaptured(ctx, srv, st, maidcafe.AlarmListScript())
			if err != nil {
				a.post(func() {
					ms.alarmLoading.Set(false)
					ms.alarmError.Set(err.Error())
				})
				return
			}
			alarms = maidcafe.ParseAlarmFragmentsOutput(out)
			source = "SSH"
		}
		a.post(func() {
			ms.alarmLoading.Set(false)
			ms.alarmSource.Set(source)
			ms.alarms.Set(alarms)
			ms.alarmError.Set("")
		})
	}()
}

func (a *App) loadMaidCafeActions(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.actLoading.Peek() {
		return
	}
	ms.actLoading.Set(true)
	ms.actError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		mc := a.ensureMaidCafeDaemon(ctx, srv, m)
		if mc == nil {
			a.post(func() {
				ms.actLoading.Set(false)
				ms.actError.Set("Connect to the MaidCafe daemon to list actions.")
			})
			return
		}
		list, err := mc.Actions(ctx)
		a.post(func() {
			ms.actLoading.Set(false)
			if err != nil {
				ms.actError.Set(err.Error())
				return
			}
			ms.actions.Set(list)
			ms.actError.Set("")
		})
	}()
}

func (a *App) openMaidCafeActionDialog(ms *maidcafeTabState, action maidcafe.Action) {
	ms.actSelected.Set(action.Name)
	ms.actParams.Set("{}")
	ms.actDialogError.Set("")
	ms.actDialogOpen.Set(true)
}

func (a *App) submitMaidCafeAction(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	name := strings.TrimSpace(ms.actSelected.Peek())
	if name == "" {
		return
	}
	raw := strings.TrimSpace(ms.actParams.Peek())
	if raw == "" {
		raw = "{}"
	}
	var params map[string]any
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		ms.actDialogError.Set("Parameters must be a JSON object: " + err.Error())
		return
	}
	if params == nil {
		params = map[string]any{}
	}
	ms.actDialogError.Set("")
	ms.actDialogOpen.Set(false)
	if ms.actBusy.Peek() != "" {
		return
	}
	ms.actBusy.Set(name)
	ms.actResult.Set(nil)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		mc := a.ensureMaidCafeDaemon(ctx, srv, m)
		if mc == nil {
			a.post(func() {
				ms.actBusy.Set("")
				a.notify(iui.ToneDanger, "Action failed: MaidCafe daemon is not connected")
			})
			return
		}
		result, err := mc.InvokeAction(ctx, name, params)
		a.post(func() {
			ms.actBusy.Set("")
			if err != nil {
				ms.actError.Set(err.Error())
				a.notify(iui.ToneDanger, "Action "+name+" failed: "+err.Error())
				return
			}
			ms.actResult.Set(&result)
			if result.OK {
				a.notify(iui.ToneSuccess, "Action "+name+" completed")
			} else {
				a.notify(iui.ToneDanger, "Action "+name+" failed")
			}
		})
	}()
}

func (a *App) loadMaidCafeFiles(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.filesLoading.Peek() {
		return
	}
	ms.filesLoading.Set(true)
	ms.filesError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var roots []maidcafe.FileRoot
		source := ""
		if mc := a.ensureMaidCafeDaemon(ctx, srv, m); mc != nil {
			list, err := mc.FileRoots(ctx)
			if err == nil {
				roots = list
				source = "MaidCafe daemon"
			} else if !maidcafe.IsRouteMissing(err) {
				a.post(func() {
					ms.filesLoading.Set(false)
					ms.filesError.Set(err.Error())
				})
				return
			}
		}
		if source == "" {
			out, _, err := a.detailRunCaptured(ctx, srv, st, maidcafe.BuildFileRootsFallbackScript())
			if err != nil {
				a.post(func() {
					ms.filesLoading.Set(false)
					ms.filesError.Set(err.Error())
				})
				return
			}
			roots = maidcafe.ParseFileRootsFallbackOutput(out)
			source = "SSH"
		}
		a.post(func() {
			ms.filesLoading.Set(false)
			ms.filesSource.Set(source)
			ms.fileRoots.Set(roots)
			ms.filesError.Set("")
		})
	}()
}

func (a *App) browseMaidCafePath(srv model.Server, m *serverMetric, st *serverDetailState, path string) {
	ms := maidcafeStateFor(st)
	path = strings.TrimSpace(path)
	if path == "" || ms.filesListBusy.Peek() {
		return
	}
	ms.filesPath.Set(path)
	ms.filesListBusy.Set(true)
	ms.filesListError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		mc := a.ensureMaidCafeDaemon(ctx, srv, m)
		if mc == nil {
			a.post(func() {
				ms.filesListBusy.Set(false)
				ms.filesListError.Set("File listing needs a connected MaidCafe daemon.")
			})
			return
		}
		entries, err := mc.ListFiles(ctx, path)
		a.post(func() {
			ms.filesListBusy.Set(false)
			if err != nil {
				ms.filesListError.Set(err.Error())
				return
			}
			ms.files.Set(entries)
			ms.filesListError.Set("")
		})
	}()
}

func (a *App) loadMaidCafeAudit(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.auditLoading.Peek() {
		return
	}
	ms.auditLoading.Set(true)
	ms.auditError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		mc := a.ensureMaidCafeDaemon(ctx, srv, m)
		if mc == nil {
			a.post(func() {
				ms.auditLoading.Set(false)
				ms.auditError.Set("Connect to the MaidCafe daemon to read the audit log.")
			})
			return
		}
		entries, err := mc.Audit(ctx, 50)
		a.post(func() {
			ms.auditLoading.Set(false)
			if err != nil {
				ms.auditError.Set(err.Error())
				return
			}
			ms.auditEntries.Set(entries)
			ms.auditError.Set("")
		})
	}()
}

func (a *App) requestClearMaidCafeAudit(srv model.Server, m *serverMetric, st *serverDetailState) {
	a.openConfirm("Clear audit log?", "Remove every entry from this MaidCafe daemon's audit log. This cannot be undone.", "Clear audit", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		a.clearMaidCafeAudit(srv, m, st)
	})
}

func (a *App) clearMaidCafeAudit(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.auditBusy.Peek() {
		return
	}
	mc := m.getDaemon()
	if mc == nil {
		a.notify(iui.ToneDanger, "Connect to the MaidCafe daemon to clear the audit log.")
		return
	}
	ms.auditBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := mc.ClearAudit(ctx)
		a.post(func() {
			ms.auditBusy.Set(false)
			if err != nil {
				ms.auditError.Set(err.Error())
				a.notify(iui.ToneDanger, "Could not clear audit log: "+err.Error())
				return
			}
			a.notify(iui.ToneSuccess, "Audit log cleared")
			a.loadMaidCafeAudit(srv, m, st)
		})
	}()
}

func (a *App) runMaidCafeConnectivity(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.connBusy.Peek() {
		return
	}
	ms.connBusy.Set(true)
	ms.connError.Set("")
	checkTerminal := ms.connTerminal.Peek()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		mc := a.ensureMaidCafeDaemon(ctx, srv, m)
		directURL := srv.MaidCafeDirectEndpoint()
		if mc != nil && strings.TrimSpace(mc.BaseURL) != "" {
			directURL = mc.BaseURL
		}
		secret, _ := a.store.MaidCafeSecretFor(a.ctx, srv)
		relayConfigured := srv.MaidCafeTerminalViaCloud && srv.MaidCafeDaemonID != nil && strings.TrimSpace(*srv.MaidCafeDaemonID) != ""
		relayURL := ""
		if relayConfigured {
			relayURL = a.prefs.Snapshot().MaidCafeCloudURL
			if strings.TrimSpace(relayURL) == "" {
				relayURL = settings.DefaultMaidCafeCloudURL
			}
		}
		reports := maidcafe.CheckConnectivity(ctx, maidcafe.ConnectivityOptions{
			DirectURL:       directURL,
			Secret:          secret,
			RelayURL:        relayURL,
			RelayConfigured: relayConfigured,
			TerminalEnabled: srv.MaidCafeTerminalEnabled,
			CheckTerminal:   checkTerminal && mc != nil,
		})
		a.post(func() {
			ms.connBusy.Set(false)
			ms.connReports.Set(reports)
			ms.connError.Set("")
		})
	}()
}

func (a *App) runMaidCafeDetect(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.detectBusy.Peek() {
		return
	}
	ms.detectBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, _, err := a.detailRunCaptured(ctx, srv, st, maidcafe.BuildDetectScript())
		a.post(func() {
			ms.detectBusy.Set(false)
			if err != nil {
				a.notify(iui.ToneDanger, "Detect failed: "+err.Error())
				return
			}
			result := maidcafe.ParseInstallDetection(out)
			ms.detect.Set(&result)
			if result.Managed {
				a.notify(iui.ToneSuccess, "MaidKit-managed MaidCafe installation detected")
			} else if result.Present() {
				a.notify(iui.ToneNeutral, "MaidCafe files found; no MaidKit ownership marker")
			} else {
				a.notify(iui.ToneNeutral, "No MaidCafe installation detected")
			}
		})
	}()
}

func (a *App) runMaidCafeInstall(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.artBusy.Peek() {
		return
	}
	updateOnly := false
	if det := ms.detect.Peek(); det != nil && det.Managed {
		updateOnly = true
	}
	overrideURL := strings.TrimSpace(ms.artURL.Peek())
	ms.artBusy.Set(true)
	ms.artResult.Set(nil)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		fail := func(title string, script string, output string, err error) {
			a.post(func() {
				ms.artBusy.Set(false)
				ms.artResult.Set(&maidcafeOpResult{
					Title: title, Summary: err.Error(), Success: false,
					Script: script, Output: truncateMaidcafeOutput(output),
				})
				a.notify(iui.ToneDanger, title+": "+err.Error())
			})
		}
		artifact := maidcafe.DistributionArtifact{DownloadURL: overrideURL}
		if artifact.DownloadURL == "" {
			out, _, err := a.detailRunCaptured(ctx, srv, st, maidcafe.TargetProbeScript())
			if err != nil {
				fail("Install / update failed", maidcafe.TargetProbeScript(), out, err)
				return
			}
			target, err := maidcafe.ParseDistributionTarget(out)
			if err != nil {
				fail("Install / update failed", maidcafe.TargetProbeScript(), out, err)
				return
			}
			if target.Platform != "linux" {
				fail("Install / update failed", "", "", fmt.Errorf("MaidCafe daemon installation is supported on Linux only (remote host is %s)", target))
				return
			}
			fetched, err := maidcafe.FetchDistributionArtifact(ctx, "", "", "", target.Platform, target.Architecture)
			if err != nil {
				fail("Install / update failed", "", "", fmt.Errorf("%w; enter an artifact URL to install a specific bundle", err))
				return
			}
			artifact = *fetched
		}

		opts := maidcafe.DefaultInstallOptions()
		opts.DaemonID = fmt.Sprintf("maidkit-%d", srv.ID)
		if srv.MaidCafeDaemonID != nil && strings.TrimSpace(*srv.MaidCafeDaemonID) != "" {
			opts.DaemonID = strings.TrimSpace(*srv.MaidCafeDaemonID)
		}
		opts.ArtifactURL = artifact.DownloadURL
		opts.Version = artifact.Version
		opts.Port = srv.MaidCafeForwardPort()
		if opts.Port == 0 {
			opts.Port = maidcafe.DefaultPort
		}
		opts.UpdateOnly = updateOnly
		secret, err := maidcafe.GenerateSecret()
		if err != nil {
			fail("Install / update failed", "", "", err)
			return
		}
		opts.APISecret = secret
		script, err := maidcafe.BuildInstallScript(opts)
		if err != nil {
			fail("Install / update failed", "", "", err)
			return
		}
		title := "Install"
		if updateOnly {
			title = "Update"
		}
		out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
		a.post(func() {
			ms.artBusy.Set(false)
			if err != nil || rc != 0 {
				msg := summarizeMaidcafeCommandError(out, err, rc)
				ms.artResult.Set(&maidcafeOpResult{
					Title: title + " failed", Summary: msg, Success: false,
					Script: script, Output: truncateMaidcafeOutput(out),
				})
				a.notify(iui.ToneDanger, title+" failed: "+msg)
				return
			}
			_ = a.store.SetMaidCafeMetricsSecret(a.ctx, srv.ID, secret)
			ms.artResult.Set(&maidcafeOpResult{
				Title: title + " completed", Summary: "MaidCafe daemon is installed and healthy.",
				Success: true, Script: script, Output: truncateMaidcafeOutput(out),
			})
			a.notify(iui.ToneSuccess, title+" completed")
			a.refreshMetrics(srv)
			a.loadServerHealthReport(srv, m, st)
		})
	}()
}

func (a *App) requestMaidCafeUninstall(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	removeUser := ms.uninstallUser.Peek()
	body := "Stop and remove the MaidKit-managed MaidCafe daemon, binary, config, unit and sudoers rules from this host."
	if removeUser {
		body += " The dedicated maidcafe account and its home directory will be removed too."
	}
	a.openConfirm("Uninstall MaidCafe?", body, "Uninstall", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		a.runMaidCafeUninstall(srv, m, st)
	})
}

func (a *App) runMaidCafeUninstall(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.artBusy.Peek() {
		return
	}
	removeUser := ms.uninstallUser.Peek()
	script := maidcafe.BuildUninstallScript(removeUser)
	ms.artBusy.Set(true)
	ms.artResult.Set(nil)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
		a.post(func() {
			ms.artBusy.Set(false)
			if err != nil || rc != 0 {
				msg := summarizeMaidcafeCommandError(out, err, rc)
				ms.artResult.Set(&maidcafeOpResult{
					Title: "Uninstall failed", Summary: msg, Success: false,
					Script: script, Output: truncateMaidcafeOutput(out),
				})
				a.notify(iui.ToneDanger, "Uninstall failed: "+msg)
				return
			}
			ms.artResult.Set(&maidcafeOpResult{
				Title: "Uninstall completed", Summary: "MaidCafe daemon removed from this host.",
				Success: true, Script: script, Output: truncateMaidcafeOutput(out),
			})
			a.notify(iui.ToneSuccess, "MaidCafe uninstalled")
		})
	}()
}

func (a *App) ensureMaidCafeViewLoaded(srv model.Server, m *serverMetric, st *serverDetailState, view string) {
	ms := maidcafeStateFor(st)
	switch view {
	case "config":
		if !ms.cfgLoadedOnce {
			ms.cfgLoadedOnce = true
			a.loadMaidCafeConfig(srv, m, st)
		}
	case "uploads":
		if !ms.upLoadedOnce {
			ms.upLoadedOnce = true
			a.loadMaidCafeUploads(srv, m, st)
		}
	case "alarms":
		if !ms.alarmLoadedOnce {
			ms.alarmLoadedOnce = true
			a.loadMaidCafeAlarms(srv, m, st)
		}
	case "actions":
		if !ms.actLoadedOnce {
			ms.actLoadedOnce = true
			a.loadMaidCafeActions(srv, m, st)
		}
	case "files":
		if !ms.filesLoadedOnce {
			ms.filesLoadedOnce = true
			a.loadMaidCafeFiles(srv, m, st)
		}
	case "audit":
		if !ms.auditLoadedOnce {
			ms.auditLoadedOnce = true
			a.loadMaidCafeAudit(srv, m, st)
		}
	}
}

func (a *App) reloadMaidCafeView(srv model.Server, m *serverMetric, st *serverDetailState, view string) {
	switch view {
	case "config":
		a.loadMaidCafeConfig(srv, m, st)
	case "uploads":
		a.loadMaidCafeUploads(srv, m, st)
	case "alarms":
		a.loadMaidCafeAlarms(srv, m, st)
	case "actions":
		a.loadMaidCafeActions(srv, m, st)
	case "files":
		a.loadMaidCafeFiles(srv, m, st)
	case "audit":
		a.loadMaidCafeAudit(srv, m, st)
	}
}

func maidcafeCfgFieldSpecFor(key string) maidcafeCfgFieldSpec {
	for _, spec := range maidcafeCfgFieldSpecs {
		if spec.Key == key {
			return spec
		}
	}
	return maidcafeCfgFieldSpec{Key: key, Label: key}
}

func (a *App) maidcafeTabStripElement(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) ui.Element {
	p := a.colors
	tabs := []iui.Tab{
		{Key: "overview", Label: "Overview"},
		{Key: "config", Label: "Config"},
		{Key: "uploads", Label: "Uploads"},
		{Key: "alarms", Label: "Alarms"},
		{Key: "actions", Label: "Actions"},
		{Key: "files", Label: "Files"},
		{Key: "audit", Label: "Audit"},
	}
	ui.Watch(ms.view.Get, func(view, prev string) {
		if view == prev {
			return
		}
		a.ensureMaidCafeViewLoaded(srv, m, st, view)
	})
	wrap := ui.Box().Style(s.Of(
		s.Width(s.Fill), s.NoShrink(true),
		s.Padding(4, 16, 8, 16),
		s.Background(p.Container),
	))
	wrap.Children(func() {
		iui.TabBox(ms.view, tabs, iui.TabBoxOptions{
			Label: "MaidCafe sections",
			Flush: true,
		}).Scrollbars(ui.ScrollbarHidden).Style(s.Of(
			s.Background(p.ContainerLow), s.Radius(iui.RadiusCapsule),
		))
	})
	return wrap
}

func (a *App) detailMaidCafeTabView(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	ms := maidcafeStateFor(st)
	root := ui.Column().Style(s.Of(
		tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
	))
	root.Children(func() {
		a.maidcafeTabStripElement(srv, m, st, ms)
		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.DynamicOn(ms.view.Get, func(view string) {
				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(12)))
				wrap.Children(func() {
					switch view {
					case "config":
						a.maidcafeConfigView(srv, m, st, ms)
					case "uploads":
						a.maidcafeUploadsView(srv, m, st, ms)
					case "alarms":
						a.maidcafeAlarmsView(srv, m, st, ms)
					case "actions":
						a.maidcafeActionsView(srv, m, st, ms)
					case "files":
						a.maidcafeFilesView(srv, m, st, ms)
					case "audit":
						a.maidcafeAuditView(srv, m, st, ms)
					default:
						a.maidcafeOverviewView(srv, m, st, ms)
					}
				})
			})
		})
		a.maidcafeActionDialog(srv, m, st, ms)
	})
}

func (a *App) maidcafeCard(title string, icon iui.Icon, trailing func(), body func()) ui.Element {
	p := a.colors
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12, 14), s.Gap(10),
		s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
	))
	card.Children(func() {
		row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
		row.Children(func() {
			if !icon.Empty() {
				icon.Element(16).Style(s.TextColor(p.Primary), s.NoShrink(true))
			}
			ui.Text(title).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			ui.Box().Style(s.Grow(1))
			if trailing != nil {
				trailing()
			}
		})
		if body != nil {
			body()
		}
	})
	return card
}

func (a *App) maidcafeSpecRow(icon iui.Icon, label, value string) {
	p := a.colors
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
	row.Children(func() {
		icon.Element(14).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
		ui.Text(label).Style(s.Of(
			s.Width(96), s.NoShrink(true), s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
		))
		ui.Text(value).Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
			s.NoWrap(true), s.Overflow(s.Clip),
		))
	})
}

func (a *App) maidcafeSwitchRow(label, hint string, sig *ui.Signal[bool]) ui.Element {
	p := a.colors
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(4, 0)))
	row.Children(func() {
		col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
		col.Children(func() {
			ui.Text(label).Style(s.Of(s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.OnSurface)))
			if hint != "" {
				ui.Text(hint).Style(s.Of(s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4)))
			}
		})
		iui.Switch(sig, iui.SwitchOptions{Label: label})
	})
	return row
}

func (a *App) maidcafeResultBanner(result *maidcafeOpResult, onDismiss func()) {
	if result == nil {
		return
	}
	p := a.colors
	bg := p.SecondaryContainer
	fg := p.OnSecondaryContainer
	icon := iui.CheckCircleIcon
	title := result.Title
	if !result.Success {
		bg = p.ErrorContainer
		fg = p.OnErrorContainer
		icon = iui.ErrorIcon
	}
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
		s.Radius(iui.RadiusControl), s.Background(bg),
	))
	card.Children(func() {
		row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)))
		row.Children(func() {
			icon.Element(16).Style(s.TextColor(fg), s.NoShrink(true))
			body := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
			body.Children(func() {
				ui.Text(title).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(fg),
				))
				if result.Summary != "" {
					ui.Text(result.Summary).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(fg), s.LineHeight(1.4),
					))
				}
			})
			if onDismiss != nil {
				iui.IconButton("Dismiss result", iui.CloseIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: onDismiss,
				})
			}
		})
		if strings.TrimSpace(result.Output) != "" {
			panel := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(8, 10), s.Gap(2),
				s.Radius(iui.RadiusMark), s.Background(p.Container.Alpha(0.75)),
			))
			panel.Children(func() {
				ui.Text(result.Output).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.4),
				))
			})
		}
		if strings.TrimSpace(result.Script) != "" {
			script := strings.TrimSpace(result.Script)
			if len(script) > 1400 {
				script = script[:1400] + "\n… script truncated"
			}
			panel := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(8, 10), s.Gap(2),
				s.Radius(iui.RadiusMark), s.Background(p.Container.Alpha(0.55)),
			))
			panel.Children(func() {
				ui.Text("Script").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(p.OnSurfaceVariant),
				))
				ui.Text(script).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(10.5), s.TextColor(p.OnSurface), s.LineHeight(1.4),
				))
			})
		}
	})
}

func (a *App) maidcafeOverviewView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		info := m.info.Get()
		rep := st.healthReport.Get()
		if info != nil && info.FromDaemon {
			summary := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(14), s.Gap(8),
				s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
			))
			summary.Children(func() {
				hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
				hdr.Children(func() {
					iui.CloudDoneIcon.Element(18).Style(s.TextColor(p.Primary))
					ui.Text("MaidCafe daemon").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
					))
					if info.Stats != nil && info.Stats.Health != nil {
						a.serverHealthChip(info.Stats.Health, false)
					}
					ui.Box().Style(s.Grow(1))
					if st.healthLoading.Get() {
						a.appSpinner(15)
					}
					iui.IconButton("Refresh health", iui.RefreshIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						Disabled: st.healthLoading.Get(),
						OnClick:  func() { a.loadServerHealthReport(srv, m, st) },
					})
				})
				a.maidcafeSpecRow(iui.SwapHorizIcon, "Transport", info.SourceLabel)
				if info.DaemonURL != "" {
					a.maidcafeSpecRow(iui.GlobeIcon, "Endpoint", info.DaemonURL)
				}
				if info.DaemonVer != "" {
					a.maidcafeSpecRow(iui.InfoIcon, "Version", info.DaemonVer)
				}
			})
		} else {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.CloudOffIcon,
				Title: "MaidCafe daemon not connected",
				Body:  "Connect over SSH (to auto-forward 127.0.0.1:8747) or configure a direct MaidCafe endpoint on this server. Installation, config and upload views still work over SSH.",
				Action: func() {
					a.tonalButton("Reconnect", iui.RefreshIcon, func() { a.refreshMetrics(srv) })
				},
			})
		}

		if errMsg := st.healthError.Get(); errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		if rep != nil && len(rep.Checks) > 0 {
			card := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(14), s.Gap(8),
				s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
			))
			card.Children(func() {
				ui.Text("Health checks").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurfaceVariant),
				))
				for _, chk := range rep.Checks {
					if chk.Skipped {
						continue
					}
					dotColor := p.Primary
					if chk.Status == "warning" {
						dotColor = p.Tertiary
					} else if chk.Status == "critical" {
						dotColor = p.Error
					}
					row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
					row.Children(func() {
						ui.Box().Style(s.Of(s.Width(7), s.Height(7), s.Radius(iui.RadiusCapsule), s.Background(dotColor)))
						label := chk.Name
						if chk.Detail != "" {
							label += " (" + chk.Detail + ")"
						}
						ui.Text(label).Style(s.Of(
							s.Grow(1), s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.OnSurface),
						))
						ui.Text(formatMaidcafeHealthValue(chk)).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						))
					})
				}
			})
		}

		// Connectivity.
		a.maidcafeCard("Connectivity", iui.GlobeIcon, func() {
			ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(4))).Children(func() {
				ui.Text("Terminal handshake").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
				))
				iui.Switch(ms.connTerminal, iui.SwitchOptions{Label: "Terminal handshake"})
			})
			if ms.connBusy.Get() {
				a.appSpinner(15)
			}
			iui.Button("Check connectivity", iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: ms.connBusy.Get(),
				OnClick: func() { a.runMaidCafeConnectivity(srv, m, st) },
			})
		}, func() {
			if errMsg := ms.connError.Get(); errMsg != "" {
				iui.Note(iui.ToneDanger, errMsg)
			}
			reports := ms.connReports.Get()
			if len(reports) == 0 && !ms.connBusy.Get() {
				ui.Text("Check direct and relay reachability, exposure and optional terminal handshake.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
				))
			}
			for _, report := range reports {
				title := "Direct route"
				if report.Relay {
					title = "Cloud relay"
				}
				ui.Text(title).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold),
					s.TextColor(p.OnSurface), s.MarginTop(4),
				))
				if report.Exposure.Host != "" {
					ui.Text("Exposure: " + report.Exposure.Label()).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
				}
				for _, step := range report.Steps {
					dotColor := p.Primary
					if step.Status == maidcafe.ConnectivityFailed {
						dotColor = p.Error
					} else if step.Status == maidcafe.ConnectivitySkipped {
						dotColor = p.Outline
					}
					row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)))
					row.Children(func() {
						ui.Box().Style(s.Of(
							s.Width(7), s.Height(7), s.MarginTop(5), s.NoShrink(true),
							s.Radius(iui.RadiusCapsule), s.Background(dotColor),
						))
						col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1)))
						col.Children(func() {
							ui.Text(step.Title + " · " + string(step.Status)).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(12.5), s.TextColor(p.OnSurface),
							))
							if step.Detail != "" {
								ui.Text(step.Detail).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
								))
							}
						})
					})
				}
			}
		})

		// Installation / update / uninstall.
		a.maidcafeCard("Installation & updates", iui.DownloadIcon, func() {
			if ms.detectBusy.Get() || ms.artBusy.Get() {
				a.appSpinner(15)
			}
			iui.Button("Detect install", iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				Disabled: ms.detectBusy.Get() || ms.artBusy.Get(),
				OnClick:  func() { a.runMaidCafeDetect(srv, m, st) },
			})
		}, func() {
			field := iui.TextField(ms.artURL, iui.FieldOptions{
				Label: "Artifact URL (optional)", Placeholder: "https://distribution.example/maidcafe-daemon.tar",
				Size: iui.FieldSmall,
			})
			field.Style(s.Width(s.Fill))
			ui.Text("Leave the artifact URL empty to resolve the latest Linux bundle from Solsynth Distribution; enter one to install a specific bundle.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
			))
			row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
			row.Children(func() {
				disabled := ms.artBusy.Get() || ms.detectBusy.Get()
				iui.Button("Install / Update", iui.ButtonOptions{
					Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: disabled,
					OnClick: func() { a.runMaidCafeInstall(srv, m, st) },
				})
				iui.Button("Uninstall", iui.ButtonOptions{
					Kind: iui.KindDanger, Size: iui.SizeSmall, Disabled: disabled,
					OnClick: func() { a.requestMaidCafeUninstall(srv, m, st) },
				})
				ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(4))).Children(func() {
					ui.Text("Remove user").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
					iui.Switch(ms.uninstallUser, iui.SwitchOptions{Label: "Remove maidcafe user"})
				})
			})
			if det := ms.detect.Get(); det != nil {
				col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(3), s.Padding(4, 0)))
				col.Children(func() {
					state := "Not installed"
					if det.Managed {
						state = "MaidKit-managed installation"
					} else if det.Present() {
						state = "MaidCafe files present, no MaidKit ownership marker"
					}
					ui.Text("Detected: " + state).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
					))
					if len(det.Paths) > 0 {
						ui.Text("Paths: " + strings.Join(det.Paths, ", ")).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						))
					}
					if det.ServiceActive {
						ui.Text("Service: maidcafe-daemon active").Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						))
					}
					if len(det.Processes) > 0 {
						ui.Text(fmt.Sprintf("Processes: %v", det.Processes)).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						))
					}
				})
			}
			if result := ms.artResult.Get(); result != nil {
				a.maidcafeResultBanner(result, func() { ms.artResult.Set(nil) })
			}
		})
	})
}

func (a *App) maidcafeConfigView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		loading := ms.cfgLoading.Get()
		saving := ms.cfgSaving.Get()
		loaded := ms.cfgLoaded.Get()
		errMsg := ms.cfgError.Get()
		source := ms.cfgSource.Get()
		rawMode := ms.cfgRawMode.Get()

		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Configuration").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if source != "" {
				iui.Chip(source)
			}
			if loading || saving {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			iui.IconButton("Refresh configuration", iui.RefreshIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading || saving,
				OnClick: func() { a.loadMaidCafeConfig(srv, m, st) },
			})
			if rawMode {
				iui.Button("Back to structured editor", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: saving,
					OnClick: func() { ms.cfgRawMode.Set(false) },
				})
				iui.Button("Save raw config", iui.ButtonOptions{
					Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: saving,
					OnClick: func() { a.saveMaidCafeConfig(srv, m, st, true) },
				})
			} else {
				iui.Button("Edit raw TOML", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: saving,
					OnClick: func() { a.toggleMaidCafeRawMode(ms) },
				})
				iui.Button("Save config", iui.ButtonOptions{
					Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: saving,
					OnClick: func() { a.saveMaidCafeConfig(srv, m, st, false) },
				})
			}
		})

		if loading && !loaded {
			ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading configuration…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" && !loaded {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.SettingsIcon,
				Title: "Configuration unavailable",
				Body:  errMsg,
				Action: func() {
					a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadMaidCafeConfig(srv, m, st) })
				},
			})
			return
		}
		if !loaded {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.SettingsIcon,
				Title: "Configuration not loaded",
				Body:  "Read /etc/maidcafe/config.toml over SSH or from the daemon config API.",
				Action: func() {
					a.tonalButton("Load config", iui.RefreshIcon, func() { a.loadMaidCafeConfig(srv, m, st) })
				},
			})
			return
		}
		if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		if rawMode {
			field := iui.TextArea(ms.cfgRawText, iui.FieldOptions{
				Label:       "config.toml",
				Placeholder: "[daemon]\nid = \"maidkit\"",
				Size:        iui.FieldSmall,
				Disabled:    saving,
			})
			field.Style(s.Width(s.Fill), s.MinHeight(360))
			ui.Text("Raw TOML is validated locally (1 MiB cap), written with a privileged script and the daemon is reloaded.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
			))
			return
		}
		for _, group := range maidcafeCfgGroups {
			group := group
			card := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(12, 14), s.Gap(8),
				s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
			))
			card.Children(func() {
				ui.Text(group.Title).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurfaceVariant),
				))
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Wrap(true), s.Align(s.Center)))
				row.Children(func() {
					for _, key := range group.Keys {
						key := key
						spec := maidcafeCfgFieldSpecFor(key)
						if spec.Bool {
							box := ui.Row().Style(s.Of(
								s.Width(230), s.Align(s.Center), s.Gap(8), s.Padding(2, 0),
							))
							box.Children(func() {
								ui.Text(spec.Label).Style(s.Of(
									s.Grow(1), s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurface),
								))
								iui.Switch(ms.cfgBool[key], iui.SwitchOptions{Label: spec.Label})
							})
							continue
						}
						if key == "filesRoots" {
							field := iui.TextArea(ms.cfgText[key], iui.FieldOptions{
								Label:       spec.Label,
								Placeholder: "/srv\n/etc/nginx | privileged | nginx | 0644,0640",
								Size:        iui.FieldSmall,
								Disabled:    saving,
							})
							field.Style(s.Width(s.Fill), s.MinHeight(92))
							continue
						}
						field := iui.TextField(ms.cfgText[key], iui.FieldOptions{
							Label:    spec.Label,
							Size:     iui.FieldSmall,
							Disabled: saving,
							Password: spec.Secret,
						})
						field.Style(s.Width(240))
					}
				})
			})
		}
	})
}

func (a *App) maidcafeUploadsView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		loading := ms.upLoading.Get()
		saving := ms.upSaving.Get()
		errMsg := ms.upError.Get()
		source := ms.upSource.Get()
		loaded := ms.upBaseline.Loaded

		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Uploads").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if source != "" {
				iui.Chip(source)
			}
			if loading || saving {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			iui.IconButton("Refresh uploads", iui.RefreshIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading || saving,
				OnClick: func() { a.loadMaidCafeUploads(srv, m, st) },
			})
			iui.Button("Save uploads", iui.ButtonOptions{
				Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: saving || loading,
				OnClick: func() { a.saveMaidCafeUploads(srv, m, st) },
			})
		})

		if loading && !loaded {
			ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading upload settings…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" && !loaded {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.CloudIcon,
				Title: "Uploads unavailable",
				Body:  errMsg,
				Action: func() {
					a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadMaidCafeUploads(srv, m, st) })
				},
			})
			return
		}
		if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		a.maidcafeCard("Managed cloud uploads", iui.CloudIcon, nil, func() {
			ui.Text("Packs status and container logs to the cloud. Changes are sent as a signed PATCH /api/v1/config when the daemon is connected, otherwise written with a privileged SSH script and reloaded.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
			))
			a.maidcafeSwitchRow("Logs upload", "Upload container and daemon log batches to the cloud.", ms.upLogs)
			a.maidcafeSwitchRow("Status upload", "Upload host metrics, containers and health status to the cloud.", ms.upStatus)
			cf := iui.TextField(ms.upContainers, iui.FieldOptions{
				Label: "Managed containers (comma separated)", Placeholder: "web, worker",
				Size: iui.FieldSmall, Disabled: saving,
			})
			cf.Style(s.Width(s.Fill))
			cp := iui.TextField(ms.upComposes, iui.FieldOptions{
				Label: "Managed compose projects (comma separated)", Placeholder: "myapp",
				Size: iui.FieldSmall, Disabled: saving,
			})
			cp.Style(s.Width(s.Fill))
		})
		if loading && loaded {
			ui.Text("Reloading upload settings…").Style(s.Of(s.FontSize(11), s.TextColor(p.OnSurfaceVariant)))
		}
	})
}

func maidcafeAlarmKindLabel(kind string) string {
	switch kind {
	case "cpu_percent":
		return "CPU usage"
	case "memory_used_percent":
		return "Memory usage"
	case "disk_used_percent":
		return "Disk usage"
	case "container_down":
		return "Container down"
	default:
		if strings.TrimSpace(kind) == "" {
			return "Alarm"
		}
		return kind
	}
}

func (a *App) maidcafeAlarmsView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		loading := ms.alarmLoading.Get()
		errMsg := ms.alarmError.Get()
		source := ms.alarmSource.Get()
		alarms := ms.alarms.Get()
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Alarms").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if source != "" {
				iui.Chip(source)
			}
			if loading {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			iui.IconButton("Refresh alarms", iui.RefreshIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading,
				OnClick: func() { a.loadMaidCafeAlarms(srv, m, st) },
			})
		})
		if loading && source == "" && len(alarms) == 0 {
			ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading alarms…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" && len(alarms) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.WarningIcon,
				Title: "Alarms unavailable",
				Body:  errMsg,
				Action: func() {
					a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadMaidCafeAlarms(srv, m, st) })
				},
			})
			return
		}
		if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		if len(alarms) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.WarningIcon,
				Title: "No alarms configured",
				Body:  "The daemon has no threshold fragments in /etc/maidcafe/alarms and no /api/v1/alarms rules.",
			})
			return
		}
		a.maidcafeCard("Threshold alarms", iui.WarningIcon, nil, func() {
			for _, alarm := range alarms {
				alarm := alarm
				row := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(8, 10), s.Gap(2),
					s.Radius(iui.RadiusMark), s.Background(p.Container.Alpha(0.6)),
				))
				row.Children(func() {
					ui.Text(maidcafeAlarmKindLabel(alarm.Kind)).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
					))
					var meta []string
					if alarm.Kind == "container_down" {
						if alarm.Target != "" {
							meta = append(meta, "target "+alarm.Target)
						}
					} else if alarm.Threshold > 0 {
						meta = append(meta, fmt.Sprintf("%.0f%% threshold", alarm.Threshold))
					}
					if alarm.CooldownSeconds > 0 {
						meta = append(meta, fmt.Sprintf("cooldown %ds", alarm.CooldownSeconds))
					}
					if alarm.Target != "" && alarm.Kind != "container_down" {
						meta = append(meta, "target "+alarm.Target)
					}
					if len(meta) > 0 {
						ui.Text(strings.Join(meta, " · ")).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						))
					}
					if alarm.Message != "" {
						ui.Text(alarm.Message).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
						))
					}
				})
			}
		})
	})
}

func (a *App) maidcafeActionDialog(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	appDialog(ms.actDialogOpen, iui.DialogOptions{
		Title:    "Run action",
		MaxWidth: 520,
		OnClose:  func() { ms.actDialogOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			name := ms.actSelected.Get()
			errMsg := ms.actDialogError.Get()
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				ui.Text("Run \"" + name + "\" on this MaidCafe daemon. Parameters are sent as the signed JSON request body.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
				))
				ui.Text("Parameters (JSON)").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
				))
				field := iui.TextArea(ms.actParams, iui.FieldOptions{
					Label:       "Parameters (JSON)",
					Placeholder: `{"name": "value"}`,
					Size:        iui.FieldSmall,
				})
				field.Style(s.Width(s.Fill), s.MinHeight(96))
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { ms.actDialogOpen.Set(false) },
					})
					iui.Button("Run action", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall,
						OnClick: func() { a.submitMaidCafeAction(srv, m, st) },
					})
				})
			})
		})
	})
}

func (a *App) maidcafeActionsView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		loading := ms.actLoading.Get()
		errMsg := ms.actError.Get()
		actions := ms.actions.Get()
		busy := ms.actBusy.Get()
		result := ms.actResult.Get()
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Actions").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if loading {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			iui.IconButton("Refresh actions", iui.RefreshIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading || busy != "",
				OnClick: func() { a.loadMaidCafeActions(srv, m, st) },
			})
		})
		if loading && len(actions) == 0 {
			ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading actions…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" && len(actions) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.ToolsIcon,
				Title: "Actions unavailable",
				Body:  errMsg,
				Action: func() {
					a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadMaidCafeActions(srv, m, st) })
				},
			})
			return
		}
		if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		if busy != "" {
			ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
				a.appSpinner(14)
				ui.Text("Running "+busy+"…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			})
		}
		if result != nil {
			bg := p.SecondaryContainer
			fg := p.OnSecondaryContainer
			title := "Action " + result.Name + " completed"
			if !result.OK {
				bg = p.ErrorContainer
				fg = p.OnErrorContainer
				title = "Action " + result.Name + " failed"
			}
			card := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
				s.Radius(iui.RadiusControl), s.Background(bg),
			))
			card.Children(func() {
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
				row.Children(func() {
					ui.Text(title).Style(s.Of(
						s.Grow(1), s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(fg),
					))
					iui.IconButton("Dismiss action result", iui.CloseIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { ms.actResult.Set(nil) },
					})
				})
				if output := truncateMaidcafeOutput(result.CombinedOutput()); output != "" {
					panel := ui.Column().Style(s.Of(
						s.Width(s.Fill), s.Padding(8, 10), s.Radius(iui.RadiusMark),
						s.Background(p.Container.Alpha(0.75)),
					))
					panel.Children(func() {
						ui.Text(output).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.4),
						))
					})
				}
			})
		}
		if len(actions) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.ToolsIcon,
				Title: "No actions configured",
				Body:  "Actions deployed under /etc/maidcafe/actions will appear here.",
			})
			return
		}
		a.maidcafeCard("Daemon actions", iui.ToolsIcon, nil, func() {
			for _, action := range actions {
				action := action
				row := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
					s.Radius(iui.RadiusMark), s.Background(p.Container.Alpha(0.6)),
				))
				row.Children(func() {
					col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
					col.Children(func() {
						label := action.Label()
						if action.DisplayName != "" && action.Name != "" && action.DisplayName != action.Name {
							label = action.DisplayName + " (" + action.Name + ")"
						}
						if !action.Enabled {
							label += " · disabled"
						}
						ui.Text(label).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
						))
						if action.Description != "" {
							ui.Text(action.Description).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
							))
						}
						if len(action.Params) > 0 {
							var names []string
							for _, param := range action.Params {
								names = append(names, param.Name)
							}
							ui.Text("Parameters: " + strings.Join(names, ", ")).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							))
						}
					})
					iui.Button("Run "+action.Label(), iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy != "" || !action.Enabled,
						OnClick: func() { a.openMaidCafeActionDialog(ms, action) },
					})
				})
			}
		})
	})
}

func formatMaidcafeBytes(size int64) string {
	if size < 0 {
		return "—"
	}
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(size)
	unit := -1
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if value >= 10 {
		return fmt.Sprintf("%.0f %s", value, units[unit])
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

func (a *App) maidcafeFilesView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		loading := ms.filesLoading.Get()
		errMsg := ms.filesError.Get()
		source := ms.filesSource.Get()
		roots := ms.fileRoots.Get()
		path := ms.filesPath.Get()
		listBusy := ms.filesListBusy.Get()
		listErr := ms.filesListError.Get()
		entries := ms.files.Get()
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Files").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if source != "" {
				iui.Chip(source)
			}
			if loading || listBusy {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			iui.IconButton("Refresh files", iui.RefreshIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading || listBusy,
				OnClick: func() { a.loadMaidCafeFiles(srv, m, st) },
			})
		})
		if loading && len(roots) == 0 {
			ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading file roots…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" && len(roots) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.FolderIcon,
				Title: "Files unavailable",
				Body:  errMsg,
				Action: func() {
					a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadMaidCafeFiles(srv, m, st) })
				},
			})
			return
		}
		if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		if len(roots) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.FolderIcon,
				Title: "No file roots",
				Body:  "Declare file roots in daemon.files.roots to let the daemon file API serve directories.",
			})
			return
		}
		a.maidcafeCard("File roots", iui.FolderIcon, func() {
			if source == "SSH" {
				ui.Text("SSH fallback").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
				))
			}
		}, func() {
			row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)))
			row.Children(func() {
				for _, root := range roots {
					root := root
					row := ui.Row().Style(s.Of(
						s.Padding(4, 8), s.Gap(6), s.Align(s.Center), s.Radius(iui.RadiusMark),
						s.Background(p.Container.Alpha(0.65)),
					))
					row.Children(func() {
						ui.Text(root.Path).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.OnSurface),
						))
						if root.Privileged {
							iui.Chip("privileged " + root.Profile)
						}
						iui.Button("Browse "+root.Path, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall, Disabled: listBusy,
							OnClick: func() { a.browseMaidCafePath(srv, m, st, root.Path) },
						})
					})
				}
			})
			if source == "SSH" {
				ui.Text("Roots were read from the host config over SSH; listing a directory needs the maidcafe daemon file API.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
				))
			}
		})
		if path != "" || listErr != "" || len(entries) > 0 {
			a.maidcafeCard("Directory "+path, iui.FolderIcon, func() {
				if parent := maidcafeParentPath(path); parent != "" && parent != path {
					iui.Button("Up", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { a.browseMaidCafePath(srv, m, st, parent) },
					})
				}
			}, func() {
				if listErr != "" {
					iui.Note(iui.ToneDanger, listErr)
				}
				if listBusy {
					ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
						a.appSpinner(14)
						ui.Text("Listing…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
					})
				}
				if !listBusy && listErr == "" && len(entries) == 0 {
					ui.Text("Empty directory.").Style(s.Of(s.FontSize(12), s.TextColor(p.OnSurfaceVariant)))
				}
				for _, entry := range entries {
					entry := entry
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(5, 8), s.Gap(8), s.Align(s.Center),
						s.Radius(iui.RadiusMark), s.Background(p.Container.Alpha(0.5)),
					))
					row.Children(func() {
						kind := entry.Kind
						if kind == "" {
							kind = "file"
							if entry.IsDir {
								kind = "dir"
							}
						}
						iui.Chip(kind)
						ui.Text(entry.Name).Style(s.Of(
							s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(12),
							s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
						))
						if entry.IsDir {
							nextPath := entry.Path
							if !strings.HasPrefix(nextPath, "/") && path != "" {
								nextPath = strings.TrimRight(path, "/") + "/" + strings.TrimLeft(entry.Name, "/")
							}
							iui.Button("Open", iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { a.browseMaidCafePath(srv, m, st, nextPath) },
							})
						} else {
							ui.Text(formatMaidcafeBytes(entry.Size)).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							))
						}
						if entry.Modified != "" {
							ui.Text(entry.Modified).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							))
						}
					})
				}
			})
		}
	})
}

func (a *App) maidcafeAuditView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		loading := ms.auditLoading.Get()
		errMsg := ms.auditError.Get()
		entries := ms.auditEntries.Get()
		busy := ms.auditBusy.Get()
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Audit log").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if loading || busy {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			iui.IconButton("Refresh audit log", iui.RefreshIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading || busy,
				OnClick: func() { a.loadMaidCafeAudit(srv, m, st) },
			})
			iui.Button("Clear audit log", iui.ButtonOptions{
				Kind: iui.KindDanger, Size: iui.SizeSmall, Disabled: loading || busy,
				OnClick: func() { a.requestClearMaidCafeAudit(srv, m, st) },
			})
		})
		if loading && len(entries) == 0 {
			ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading audit log…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" && len(entries) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.ScheduleIcon,
				Title: "Audit log unavailable",
				Body:  errMsg,
				Action: func() {
					a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadMaidCafeAudit(srv, m, st) })
				},
			})
			return
		}
		if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		if len(entries) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.ScheduleIcon,
				Title: "No audit entries",
				Body:  "Action runs and webhook executions will appear here.",
			})
			return
		}
		a.maidcafeCard("Recent executions", iui.ScheduleIcon, nil, func() {
			for _, entry := range entries {
				entry := entry
				row := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(7, 10), s.Gap(2),
					s.Radius(iui.RadiusMark), s.Background(p.Container.Alpha(0.55)),
				))
				row.Children(func() {
					head := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
					head.Children(func() {
						action := entry.Action
						if action == "" {
							action = entry.ID
						}
						if action == "" {
							action = "event"
						}
						ui.Text(action).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
						))
						status := entry.Status
						if status == "" {
							if entry.Success {
								status = "ok"
							} else {
								status = "failed"
							}
						}
						iui.Chip(status)
						if entry.Actor != "" {
							ui.Text(entry.Actor).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							))
						}
						ui.Box().Style(s.Grow(1))
						if !entry.Time.IsZero() {
							ui.Text(entry.Time.Local().Format("2006-01-02 15:04")).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							))
						}
					})
					if entry.Message != "" {
						ui.Text(entry.Message).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
						))
					}
					if entry.Output != "" {
						ui.Text(truncateMaidcafeOutput(entry.Output)).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
						))
					}
				})
			}
		})
	})
}

func maidcafeParentPath(p string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(p), "/")
	if trimmed == "" || trimmed == "/" {
		return ""
	}
	idx := strings.LastIndex(trimmed, "/")
	if idx <= 0 {
		return "/"
	}
	return trimmed[:idx]
}

func formatMaidcafeHealthValue(chk maidcafe.HealthCheck) string {
	if chk.Skipped {
		return "—"
	}
	var val string
	switch strings.ToLower(strings.TrimSpace(chk.Unit)) {
	case "percent":
		val = fmt.Sprintf("%.1f%%", chk.Value)
	case "ratio":
		val = fmt.Sprintf("%.1f%%", chk.Value*100)
	case "per_core":
		val = fmt.Sprintf("%.2f/core", chk.Value)
	case "bytes":
		switch {
		case chk.Value >= 1<<30:
			val = fmt.Sprintf("%.1f GiB", chk.Value/(1<<30))
		case chk.Value >= 1<<20:
			val = fmt.Sprintf("%.1f MiB", chk.Value/(1<<20))
		case chk.Value >= 1<<10:
			val = fmt.Sprintf("%.1f KiB", chk.Value/(1<<10))
		default:
			val = fmt.Sprintf("%.0f B", chk.Value)
		}
	default:
		val = fmt.Sprintf("%.1f", chk.Value)
	}
	if chk.Status != "" {
		return val + " (" + chk.Status + ")"
	}
	return val
}
