package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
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
	auditFilter  *ui.Signal[string]

	// Metrics history
	histLoading *ui.Signal[bool]
	histError   *ui.Signal[string]
	histPoints  *ui.Signal[[]maidcafe.MetricsHistoryPoint]
	histCPU     *ui.Signal[bool]
	histMemory  *ui.Signal[bool]
	histLoad    *ui.Signal[bool]

	// Update check
	updateBusy    *ui.Signal[bool]
	updateLatest  *ui.Signal[string]
	updateMessage *ui.Signal[string]
	updateError   *ui.Signal[string]

	// Daemon logs
	logsLoading *ui.Signal[bool]
	logsError   *ui.Signal[string]
	logsOutput  *ui.Signal[string]

	// API secret rotation
	rotateBusy *ui.Signal[bool]

	// Alarm editor dialog
	alarmDialogOpen      *ui.Signal[bool]
	alarmEditingIndex    *ui.Signal[int]
	alarmDialogKind      *ui.Signal[string]
	alarmDialogThreshold *ui.Signal[string]
	alarmDialogTarget    *ui.Signal[string]
	alarmDialogCooldown  *ui.Signal[string]
	alarmDialogError     *ui.Signal[string]
	alarmSaving          *ui.Signal[bool]

	// Action definitions (authoring)
	actDefsLoading    *ui.Signal[bool]
	actDefsError      *ui.Signal[string]
	actDefsSource     *ui.Signal[string]
	actDefs           *ui.Signal[[]maidcafe.ActionDefinition]
	actDefBaseline    []maidcafe.ActionDefinition
	actDefDialogOpen  *ui.Signal[bool]
	actDefEditing     *ui.Signal[int]
	actDefName        *ui.Signal[string]
	actDefDisplayName *ui.Signal[string]
	actDefScript      *ui.Signal[string]
	actDefCwd         *ui.Signal[string]
	actDefUser        *ui.Signal[string]
	actDefTimeout     *ui.Signal[string]
	actDefEnv         *ui.Signal[string]
	actDefEnabled     *ui.Signal[bool]
	actDefNotifyOK    *ui.Signal[bool]
	actDefNotifyFail  *ui.Signal[bool]
	actDefDialogError *ui.Signal[string]
	actDefSaving      *ui.Signal[bool]
	actTestBusy       *ui.Signal[bool]

	// File roots editor
	rootDialogOpen    *ui.Signal[bool]
	rootEditingIndex  *ui.Signal[int]
	rootPath          *ui.Signal[string]
	rootPrivileged    *ui.Signal[bool]
	rootProfile       *ui.Signal[string]
	rootModes         map[string]*ui.Signal[bool]
	rootDialogError   *ui.Signal[string]
	rootSaving        *ui.Signal[bool]
	fileRootsBaseline []maidcafe.FileRoot

	// One-shot loader guards (main thread only).
	cfgLoadedOnce     bool
	upLoadedOnce      bool
	alarmLoadedOnce   bool
	actLoadedOnce     bool
	actDefsLoadedOnce bool
	filesLoadedOnce   bool
	auditLoadedOnce   bool
	histLoadedOnce    bool
	logsLoadedOnce    bool
}

var maidcafeRootModeChoices = []string{"0644", "0640", "0600", "0755", "0750", "0700"}

var maidcafeAlarmKinds = []string{"cpu_percent", "memory_used_percent", "disk_used_percent", "container_down"}

func maidcafeAlarmKindOptionLabel(kind string) string {
	switch kind {
	case "cpu_percent":
		return "CPU"
	case "memory_used_percent":
		return "Memory"
	case "disk_used_percent":
		return "Disk"
	case "container_down":
		return "Container down"
	default:
		return kind
	}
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
	{"cloudGrpcUrl", "Cloud gRPC URL", false, false},
	{"cloudGrpcTls", "Cloud gRPC TLS", true, false},
	{"cloudGrpcCaFile", "Cloud gRPC CA file", false, false},
	{"cloudGrpcServerName", "Cloud gRPC server name", false, false},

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
	{"metricsRetentionDays", "Metrics retention days", false, false},
	{"runtimes", "Runtimes (comma separated)", false, false},
	{"watchedProcesses", "Watched processes (comma separated)", false, false},
	{"watchedProcessesFile", "Watched processes file", false, false},

	{"logsUploadInterval", "Log upload interval", false, false},
	{"logsUploadBatchLines", "Log upload batch lines", false, false},
	{"logsUploadMinLevel", "Log upload min level", false, false},

	{"modulesEnabled", "Modules allowlist (empty = all)", false, false},
	{"modulesDisabled", "Modules denylist", false, false},

	{"terminalEnabled", "Terminal enabled", true, false},
	{"terminalSecret", "Terminal secret", false, true},
	{"terminalShells", "Terminal shells", false, false},
	{"terminalUsers", "Terminal users", false, false},
	{"terminalCwd", "Terminal working directory", false, false},
	{"terminalEnv", "Terminal environment (comma separated)", false, false},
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

	{"metricsHistoryPath", "Metrics history path", false, false},
	{"auditPath", "Audit log path", false, false},
	{"actionsDir", "Actions directory", false, false},
	{"alarmsDir", "Alarms directory", false, false},
	{"jobsDir", "Jobs directory", false, false},
	{"logsDir", "Logs directory", false, false},
	{"logAlertsDir", "Log alerts directory", false, false},
}

var maidcafeCfgGroups = []struct {
	Title string
	Keys  []string
}{
	{"Identity & cloud", []string{"id", "version", "transport", "listenHost", "port", "metricsSecret", "cloudUrl", "cloudSecret", "cloudTransport", "cloudGrpcUrl", "cloudGrpcTls", "cloudGrpcCaFile", "cloudGrpcServerName"}},
	{"Runtime & limits", []string{"metricsInterval", "streamInterval", "containersInterval", "imagesInterval", "processesInterval", "systemdInterval", "runtimesInterval", "databaseMetricsInterval", "logsInterval", "updateCheckInterval", "requestTimeout", "scriptTimeout", "slowOpTimeout", "processesLimit", "maxBodyBytes", "maxConcurrentRuns", "metricsRetentionDays", "runtimes", "watchedProcesses", "watchedProcessesFile"}},
	{"Log uploads", []string{"logsUploadInterval", "logsUploadBatchLines", "logsUploadMinLevel"}},
	{"Modules", []string{"modulesEnabled", "modulesDisabled"}},
	{"Terminal & relay", []string{"terminalEnabled", "terminalSecret", "terminalShells", "terminalUsers", "terminalCwd", "terminalEnv", "terminalOrigins", "terminalAllowRemote", "terminalMaxSessions", "terminalIdleTimeout", "terminalMaxLifetime", "relayEnabled", "relayUsers", "relayPollWait"}},
	{"File API", []string{"filesEnabled", "filesSecret", "filesAllowWrite", "filesMaxRead", "filesMaxWrite", "filesMaxList", "filesRoots"}},
	{"Agent", []string{"agentEnabled", "agentSecret"}},
	{"Compose", []string{"composeStacksPath", "composeScanRoots", "composeScanDepth"}},
	{"Auto-update", []string{"autoUpdateEnabled", "autoUpdateChannel", "autoUpdateInterval", "autoUpdateAPI", "autoUpdateProduct", "autoUpdateProfile", "autoUpdateBinary", "autoUpdateStateFile"}},
	{"Privileged helper", []string{"privHelper", "privSystemd", "privPackages", "privFirewall"}},
	{"Storage", []string{"metricsHistoryPath", "auditPath", "actionsDir", "alarmsDir", "jobsDir", "logsDir", "logAlertsDir"}},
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
		auditFilter:    ui.NewSignal(""),
		histLoading:    ui.NewSignal(false),
		histError:      ui.NewSignal(""),
		histPoints:     ui.NewSignalFunc[[]maidcafe.MetricsHistoryPoint](nil, nil),
		histCPU:        ui.NewSignal(true),
		histMemory:     ui.NewSignal(true),
		histLoad:       ui.NewSignal(true),
		updateBusy:     ui.NewSignal(false),
		updateLatest:   ui.NewSignal(""),
		updateMessage:  ui.NewSignal(""),
		updateError:    ui.NewSignal(""),
		logsLoading:    ui.NewSignal(false),
		logsError:      ui.NewSignal(""),
		logsOutput:     ui.NewSignal(""),
		rotateBusy:     ui.NewSignal(false),

		alarmDialogOpen:      ui.NewSignal(false),
		alarmEditingIndex:    ui.NewSignal(-1),
		alarmDialogKind:      ui.NewSignal("cpu_percent"),
		alarmDialogThreshold: ui.NewSignal("80"),
		alarmDialogTarget:    ui.NewSignal(""),
		alarmDialogCooldown:  ui.NewSignal("5"),
		alarmDialogError:     ui.NewSignal(""),
		alarmSaving:          ui.NewSignal(false),

		actDefsLoading:    ui.NewSignal(false),
		actDefsError:      ui.NewSignal(""),
		actDefsSource:     ui.NewSignal(""),
		actDefs:           ui.NewSignalFunc[[]maidcafe.ActionDefinition](nil, nil),
		actDefDialogOpen:  ui.NewSignal(false),
		actDefEditing:     ui.NewSignal(-1),
		actDefName:        ui.NewSignal(""),
		actDefDisplayName: ui.NewSignal(""),
		actDefScript:      ui.NewSignal(""),
		actDefCwd:         ui.NewSignal(""),
		actDefUser:        ui.NewSignal(""),
		actDefTimeout:     ui.NewSignal(""),
		actDefEnv:         ui.NewSignal(""),
		actDefEnabled:     ui.NewSignal(true),
		actDefNotifyOK:    ui.NewSignal(false),
		actDefNotifyFail:  ui.NewSignal(false),
		actDefDialogError: ui.NewSignal(""),
		actDefSaving:      ui.NewSignal(false),
		actTestBusy:       ui.NewSignal(false),

		rootDialogOpen:   ui.NewSignal(false),
		rootEditingIndex: ui.NewSignal(-1),
		rootPath:         ui.NewSignal(""),
		rootPrivileged:   ui.NewSignal(false),
		rootProfile:      ui.NewSignal(""),
		rootDialogError:  ui.NewSignal(""),
		rootSaving:       ui.NewSignal(false),
		rootModes:        map[string]*ui.Signal[bool]{},
	}
	for _, mode := range maidcafeRootModeChoices {
		ms.rootModes[mode] = ui.NewSignal(false)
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
	case "cloudGrpcUrl":
		return cfg.CloudGrpcURL
	case "cloudGrpcCaFile":
		return cfg.CloudGrpcCaFile
	case "cloudGrpcServerName":
		return cfg.CloudGrpcServerName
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
	case "metricsRetentionDays":
		return strconv.Itoa(cfg.MetricsRetentionDays)
	case "logsUploadInterval":
		return cfg.LogsUploadInterval
	case "logsUploadBatchLines":
		return strconv.Itoa(cfg.LogsUploadBatchLines)
	case "logsUploadMinLevel":
		return cfg.LogsUploadMinLevel
	case "runtimes":
		return strings.Join(cfg.Runtimes, ", ")
	case "watchedProcesses":
		return strings.Join(cfg.WatchedProcesses, ", ")
	case "watchedProcessesFile":
		return cfg.WatchedProcessesFile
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
	case "terminalCwd":
		return cfg.TerminalCwd
	case "terminalEnv":
		return strings.Join(cfg.TerminalEnv, ", ")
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
	case "metricsHistoryPath":
		return cfg.MetricsHistoryPath
	case "auditPath":
		return cfg.AuditPath
	case "actionsDir":
		return cfg.ActionsDir
	case "alarmsDir":
		return cfg.AlarmsDir
	case "jobsDir":
		return cfg.JobsDir
	case "logsDir":
		return cfg.LogsDir
	case "logAlertsDir":
		return cfg.LogAlertsDir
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
	case "cloudGrpcUrl":
		cfg.CloudGrpcURL = value
	case "cloudGrpcCaFile":
		cfg.CloudGrpcCaFile = value
	case "cloudGrpcServerName":
		cfg.CloudGrpcServerName = value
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
	case "metricsRetentionDays":
		cfg.MetricsRetentionDays = intVal(cfg.MetricsRetentionDays)
	case "logsUploadInterval":
		cfg.LogsUploadInterval = value
	case "logsUploadBatchLines":
		cfg.LogsUploadBatchLines = intVal(cfg.LogsUploadBatchLines)
	case "logsUploadMinLevel":
		cfg.LogsUploadMinLevel = value
	case "runtimes":
		cfg.Runtimes = splitMaidcafeListInput(value)
	case "watchedProcesses":
		cfg.WatchedProcesses = splitMaidcafeListInput(value)
	case "watchedProcessesFile":
		cfg.WatchedProcessesFile = value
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
	case "terminalCwd":
		cfg.TerminalCwd = value
	case "terminalEnv":
		cfg.TerminalEnv = splitMaidcafeListInput(value)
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
	case "metricsHistoryPath":
		cfg.MetricsHistoryPath = value
	case "auditPath":
		cfg.AuditPath = value
	case "actionsDir":
		cfg.ActionsDir = value
	case "alarmsDir":
		cfg.AlarmsDir = value
	case "jobsDir":
		cfg.JobsDir = value
	case "logsDir":
		cfg.LogsDir = value
	case "logAlertsDir":
		cfg.LogAlertsDir = value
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
	case "cloudGrpcTls":
		return cfg.CloudGrpcTLS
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
	case "cloudGrpcTls":
		cfg.CloudGrpcTLS = value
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
			ms.fileRoots.Set(append([]maidcafe.FileRoot(nil), roots...))
			ms.fileRootsBaseline = append([]maidcafe.FileRoot(nil), roots...)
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

// fetchMaidCafeArtifact resolves the published daemon bundle; tests replace it.
var fetchMaidCafeArtifact = maidcafe.FetchDistributionArtifact

func (a *App) runMaidCafeInstall(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.artBusy.Peek() {
		return
	}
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
		detectOut, _, err := a.detailRunCaptured(ctx, srv, st, maidcafe.BuildDetectScript())
		if err != nil {
			fail("Install / update failed", maidcafe.BuildDetectScript(), detectOut, err)
			return
		}
		det := maidcafe.ParseInstallDetection(detectOut)
		a.post(func() { ms.detect.Set(&det) })
		updateOnly := det.Managed

		targetOut, _, err := a.detailRunCaptured(ctx, srv, st, maidcafe.TargetProbeScript())
		if err != nil {
			fail("Install / update failed", maidcafe.TargetProbeScript(), targetOut, err)
			return
		}
		target, err := maidcafe.ParseDistributionTarget(targetOut)
		if err != nil {
			fail("Install / update failed", maidcafe.TargetProbeScript(), targetOut, err)
			return
		}
		if target.Platform != "linux" {
			fail("Install / update failed", "", "", fmt.Errorf("MaidCafe daemon installation is supported on Linux only (remote host is %s)", target))
			return
		}
		artifact, err := fetchMaidCafeArtifact(ctx, "", "", "", target.Platform, target.Architecture)
		if err != nil {
			fail("Install / update failed", "", "", err)
			return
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
		secret := ""
		if !updateOnly {
			secret, err = maidcafe.GenerateSecret()
			if err != nil {
				fail("Install / update failed", "", "", err)
				return
			}
			opts.APISecret = secret
		} else if existing, err := a.store.MaidCafeMetricsSecretFor(a.ctx, srv); err == nil {
			opts.APISecret = existing
		}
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
			if !updateOnly && secret != "" {
				_ = a.store.SetMaidCafeMetricsSecret(a.ctx, srv.ID, secret)
			}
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
			if !ms.actDefsLoadedOnce {
				ms.actDefsLoadedOnce = true
				a.loadMaidCafeActionDefs(srv, m, st)
			}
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
	case "logs":
		if !ms.logsLoadedOnce {
			ms.logsLoadedOnce = true
			a.loadMaidCafeLogs(srv, m, st)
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
		a.loadMaidCafeActionDefs(srv, m, st)
	case "files":
		a.loadMaidCafeFiles(srv, m, st)
	case "audit":
		a.loadMaidCafeAudit(srv, m, st)
	case "logs":
		a.loadMaidCafeLogs(srv, m, st)
	}
}

func maidcafeIsStdio(ms *maidcafeTabState) bool {
	if ms.cfgBaseline != nil && strings.TrimSpace(ms.cfgBaseline.Transport) == "stdio" {
		return true
	}
	if sig := ms.cfgText["transport"]; sig != nil && strings.TrimSpace(sig.Peek()) == "stdio" {
		return true
	}
	return false
}

func maidcafeParseEnvInput(text string) map[string]string {
	var env map[string]string
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			continue
		}
		if env == nil {
			env = map[string]string{}
		}
		env[key] = strings.TrimSpace(value)
	}
	return env
}

func maidcafeFormatEnvInput(env map[string]string) string {
	if len(env) == 0 {
		return ""
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+env[key])
	}
	return strings.Join(lines, "\n")
}

func (a *App) loadMaidCafeHistory(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.histLoading.Peek() {
		return
	}
	mc := m.getDaemon()
	if mc == nil {
		return
	}
	ms.histLoading.Set(true)
	ms.histError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		points, err := mc.MetricsHistory(ctx, 40)
		a.post(func() {
			ms.histLoading.Set(false)
			if err != nil {
				if maidcafe.IsRouteMissing(err) {
					ms.histError.Set("")
					return
				}
				ms.histError.Set(err.Error())
				return
			}
			ms.histPoints.Set(points)
			ms.histError.Set("")
		})
	}()
}

func (a *App) runMaidCafeCheckUpdate(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.updateBusy.Peek() {
		return
	}
	ms.updateBusy.Set(true)
	ms.updateError.Set("")
	ms.updateMessage.Set("")
	ms.updateLatest.Set("")
	current := ""
	if mc := m.getDaemon(); mc != nil {
		current = strings.TrimSpace(mc.Version)
	}
	if current == "" {
		if info := m.info.Peek(); info != nil {
			current = strings.TrimSpace(info.DaemonVer)
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		fail := func(err error) {
			a.post(func() {
				ms.updateBusy.Set(false)
				ms.updateError.Set(err.Error())
			})
		}
		out, _, err := a.detailRunCaptured(ctx, srv, st, maidcafe.TargetProbeScript())
		if err != nil {
			fail(err)
			return
		}
		target, err := maidcafe.ParseDistributionTarget(out)
		if err != nil {
			fail(err)
			return
		}
		if target.Platform != "linux" {
			fail(fmt.Errorf("MaidCafe daemon is supported on Linux only (remote host is %s)", target))
			return
		}
		artifact, err := fetchMaidCafeArtifact(ctx, "", "", "", target.Platform, target.Architecture)
		if err != nil {
			fail(err)
			return
		}
		latest := strings.TrimSpace(artifact.Version)
		a.post(func() {
			ms.updateBusy.Set(false)
			if latest == "" {
				ms.updateMessage.Set("The distribution channel did not report a version.")
				return
			}
			if current != "" && latest == current {
				ms.updateLatest.Set("")
				ms.updateMessage.Set("MaidCafe is up to date (" + current + ").")
				return
			}
			ms.updateLatest.Set(latest)
			if current != "" {
				ms.updateMessage.Set("Update available: " + latest + " (current " + current + ")")
			} else {
				ms.updateMessage.Set("Update available: " + latest)
			}
		})
	}()
}

func (a *App) loadMaidCafeLogs(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.logsLoading.Peek() {
		return
	}
	ms.logsLoading.Set(true)
	ms.logsError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := rootCommandPrefix(srv.Username) + maidcafe.SystemdLogsCommand(maidcafe.DaemonUnit, 200)
		out, rc, err := a.detailRunCaptured(ctx, srv, st, cmd)
		a.post(func() {
			ms.logsLoading.Set(false)
			if err != nil {
				ms.logsError.Set(err.Error())
				return
			}
			text := strings.TrimSpace(out)
			if rc != 0 && text == "" {
				ms.logsError.Set(fmt.Sprintf("journalctl failed (exit %d)", rc))
				return
			}
			if text == "" {
				text = "No journal entries for " + maidcafe.DaemonUnit + "."
			}
			ms.logsOutput.Set(text)
			ms.logsError.Set("")
		})
	}()
}

func (a *App) requestRotateMaidCafeSecret(srv model.Server, m *serverMetric, st *serverDetailState) {
	a.openConfirm("Rotate API secret?", "Generate a new API secret, write it to the daemon config, restart maidcafe-daemon and update the stored secret. Active sessions may need to reconnect.", "Rotate secret", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		a.rotateMaidCafeAPISecret(srv, m, st)
	})
}

func (a *App) rotateMaidCafeAPISecret(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.rotateBusy.Peek() || ms.cfgSaving.Peek() {
		return
	}
	if ms.cfgBaseline == nil {
		a.notify(iui.ToneNeutral, "Load the configuration before rotating the API secret.")
		return
	}
	secret, err := maidcafe.GenerateSecret()
	if err != nil {
		a.notify(iui.ToneDanger, "Could not generate an API secret: "+err.Error())
		return
	}
	draft := ms.configFromForm()
	draft.MetricsSecret = secret
	if err := maidcafe.ValidateDaemonConfig(draft); err != nil {
		ms.cfgError.Set(err.Error())
		a.notify(iui.ToneDanger, "Configuration not saved: "+err.Error())
		return
	}
	ms.rotateBusy.Set(true)
	ms.cfgError.Set("")
	raw := ms.cfgRaw.Peek()
	stdio := strings.TrimSpace(draft.Transport) == "stdio"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		current := raw
		if strings.TrimSpace(current) == "" {
			if text, err := a.readMaidCafeConfigSSH(ctx, srv, st); err == nil {
				current = text
			}
		}
		script, patched, err := maidcafe.BuildStructuredConfigWriteScript(current, draft, stdio, true)
		if err != nil {
			a.post(func() {
				ms.rotateBusy.Set(false)
				ms.cfgError.Set(err.Error())
				a.notify(iui.ToneDanger, "Configuration not saved: "+err.Error())
			})
			return
		}
		out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
		a.post(func() {
			ms.rotateBusy.Set(false)
			if err != nil || rc != 0 {
				msg := summarizeMaidcafeCommandError(out, err, rc)
				ms.cfgError.Set("API secret rotation failed: " + msg)
				a.notify(iui.ToneDanger, "API secret rotation failed: "+msg)
				return
			}
			saved := draft
			ms.cfgRaw.Set(patched)
			ms.cfgRawText.Set(patched)
			ms.cfgBaseline = &saved
			if sig := ms.cfgText["metricsSecret"]; sig != nil {
				sig.Set(secret)
			}
			ms.cfgError.Set("")
			if a.store != nil {
				if err := a.store.SetMaidCafeMetricsSecret(a.ctx, srv.ID, secret); err != nil {
					a.notify(iui.ToneDanger, "API secret rotated on host but could not be saved locally: "+err.Error())
					return
				}
			}
			a.notify(iui.ToneSuccess, "API secret rotated")
			if m != nil {
				m.setDaemon(nil)
			}
			a.refreshMetrics(srv)
		})
	}()
}

func (a *App) loadMaidCafeActionDefs(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.actDefsLoading.Peek() {
		return
	}
	ms.actDefsLoading.Set(true)
	ms.actDefsError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, maidcafe.ConfigReadScript()))
		a.post(func() {
			ms.actDefsLoading.Set(false)
			if err != nil {
				ms.actDefsError.Set(err.Error())
				return
			}
			if rc != 0 && strings.TrimSpace(out) == "" {
				ms.actDefsError.Set(fmt.Sprintf("could not read action definitions (exit %d)", rc))
				return
			}
			bundle := maidcafe.ParseConfigReadOutput(out)
			defs := maidcafe.ParseActionDefinitions(bundle)
			ms.actDefs.Set(defs)
			ms.actDefBaseline = maidcafe.CloneActionDefinitions(defs)
			ms.actDefsSource.Set("SSH")
			ms.actDefsError.Set("")
		})
	}()
}

func (a *App) openMaidCafeAlarmDialog(ms *maidcafeTabState, index int) {
	alarms := ms.alarms.Peek()
	if index >= 0 && index < len(alarms) {
		alarm := alarms[index]
		ms.alarmEditingIndex.Set(index)
		ms.alarmDialogKind.Set(alarm.Kind)
		ms.alarmDialogThreshold.Set(strconv.FormatFloat(alarm.Threshold, 'f', 0, 64))
		ms.alarmDialogTarget.Set(alarm.Target)
		minutes := alarm.CooldownSeconds / 60
		if minutes <= 0 {
			minutes = 5
		}
		ms.alarmDialogCooldown.Set(strconv.Itoa(minutes))
	} else {
		ms.alarmEditingIndex.Set(-1)
		ms.alarmDialogKind.Set("cpu_percent")
		ms.alarmDialogThreshold.Set("80")
		ms.alarmDialogTarget.Set("")
		ms.alarmDialogCooldown.Set("5")
	}
	ms.alarmDialogError.Set("")
	ms.alarmDialogOpen.Set(true)
}

func (a *App) submitMaidCafeAlarmDialog(ms *maidcafeTabState) {
	kind := strings.TrimSpace(ms.alarmDialogKind.Peek())
	threshold := 0.0
	if parsed, err := strconv.ParseFloat(strings.TrimSpace(ms.alarmDialogThreshold.Peek()), 64); err == nil {
		threshold = parsed
	}
	minutes, err := strconv.Atoi(strings.TrimSpace(ms.alarmDialogCooldown.Peek()))
	if err != nil || minutes <= 0 {
		ms.alarmDialogError.Set("Cooldown must be a positive number of minutes.")
		return
	}
	target := strings.TrimSpace(ms.alarmDialogTarget.Peek())
	if kind != "container_down" {
		target = ""
	}
	alarm := maidcafe.Alarm{
		Kind:            kind,
		Threshold:       threshold,
		Target:          target,
		Enabled:         true,
		CooldownSeconds: minutes * 60,
	}
	if kind == "container_down" {
		alarm.Threshold = 0
	}
	alarms := append([]maidcafe.Alarm(nil), ms.alarms.Peek()...)
	idx := ms.alarmEditingIndex.Peek()
	if idx >= 0 && idx < len(alarms) {
		alarm.Enabled = alarms[idx].Enabled
		alarm.Message = alarms[idx].Message
	}
	if err := maidcafe.ValidateAlarm(alarm); err != nil {
		ms.alarmDialogError.Set(err.Error())
		return
	}
	next := make([]maidcafe.Alarm, 0, len(alarms)+1)
	for i, existing := range alarms {
		if i == idx {
			continue
		}
		if existing.Kind == alarm.Kind && strings.TrimSpace(existing.Target) == target {
			continue
		}
		next = append(next, existing)
	}
	next = append(next, alarm)
	ms.alarms.Set(next)
	ms.alarmDialogOpen.Set(false)
	ms.alarmDialogError.Set("")
}

func (a *App) removeMaidCafeAlarm(ms *maidcafeTabState, index int) {
	alarms := ms.alarms.Peek()
	if index < 0 || index >= len(alarms) {
		return
	}
	next := make([]maidcafe.Alarm, 0, len(alarms)-1)
	next = append(next, alarms[:index]...)
	next = append(next, alarms[index+1:]...)
	ms.alarms.Set(next)
}

func (a *App) saveMaidCafeAlarms(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.alarmSaving.Peek() {
		return
	}
	alarms := append([]maidcafe.Alarm(nil), ms.alarms.Peek()...)
	if err := maidcafe.ValidateAlarms(alarms); err != nil {
		ms.alarmError.Set(err.Error())
		a.notify(iui.ToneDanger, "Alarms not saved: "+err.Error())
		return
	}
	ms.alarmSaving.Set(true)
	ms.alarmError.Set("")
	stdio := maidcafeIsStdio(ms)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		script := maidcafe.BuildAlarmFragmentsScript(alarms, stdio)
		if !stdio {
			script += "\nsystemctl reload maidcafe-daemon 2>/dev/null || systemctl restart maidcafe-daemon\n"
		}
		out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
		a.post(func() {
			ms.alarmSaving.Set(false)
			if err != nil || rc != 0 {
				msg := summarizeMaidcafeCommandError(out, err, rc)
				ms.alarmError.Set("Alarm save failed: " + msg)
				a.notify(iui.ToneDanger, "Alarm save failed: "+msg)
				return
			}
			ms.alarmError.Set("")
			a.notify(iui.ToneSuccess, "Alarms saved")
		})
	}()
}

func (a *App) openMaidCafeActionDefDialog(ms *maidcafeTabState, index int) {
	defs := ms.actDefs.Peek()
	if index >= 0 && index < len(defs) {
		def := defs[index]
		ms.actDefEditing.Set(index)
		ms.actDefName.Set(def.Name)
		ms.actDefDisplayName.Set(def.DisplayName)
		ms.actDefScript.Set(def.Script)
		ms.actDefCwd.Set(def.WorkingDirectory)
		ms.actDefUser.Set(def.User)
		ms.actDefTimeout.Set(def.ScriptTimeout)
		ms.actDefEnv.Set(maidcafeFormatEnvInput(def.Environment))
		ms.actDefEnabled.Set(def.Enabled)
		ms.actDefNotifyOK.Set(def.NotifyOnSuccess)
		ms.actDefNotifyFail.Set(def.NotifyOnFailure)
	} else {
		ms.actDefEditing.Set(-1)
		ms.actDefName.Set("")
		ms.actDefDisplayName.Set("")
		ms.actDefScript.Set("")
		ms.actDefCwd.Set("")
		ms.actDefUser.Set("")
		ms.actDefTimeout.Set("")
		ms.actDefEnv.Set("")
		ms.actDefEnabled.Set(true)
		ms.actDefNotifyOK.Set(false)
		ms.actDefNotifyFail.Set(false)
	}
	ms.actDefDialogError.Set("")
	ms.actDefDialogOpen.Set(true)
}

func (a *App) submitMaidCafeActionDefDialog(ms *maidcafeTabState) {
	def := maidcafe.ActionDefinition{
		Name:             strings.TrimSpace(ms.actDefName.Peek()),
		DisplayName:      strings.TrimSpace(ms.actDefDisplayName.Peek()),
		Script:           ms.actDefScript.Peek(),
		Enabled:          ms.actDefEnabled.Peek(),
		NotifyOnSuccess:  ms.actDefNotifyOK.Peek(),
		NotifyOnFailure:  ms.actDefNotifyFail.Peek(),
		WorkingDirectory: strings.TrimSpace(ms.actDefCwd.Peek()),
		User:             strings.TrimSpace(ms.actDefUser.Peek()),
		ScriptTimeout:    strings.TrimSpace(ms.actDefTimeout.Peek()),
		Environment:      maidcafeParseEnvInput(ms.actDefEnv.Peek()),
	}
	if err := maidcafe.ValidateActionDefinition(def); err != nil {
		ms.actDefDialogError.Set(err.Error())
		return
	}
	defs := append([]maidcafe.ActionDefinition(nil), ms.actDefs.Peek()...)
	idx := ms.actDefEditing.Peek()
	for i, existing := range defs {
		if i == idx {
			continue
		}
		if strings.TrimSpace(existing.Name) == def.Name {
			ms.actDefDialogError.Set("An action named \"" + def.Name + "\" already exists.")
			return
		}
	}
	if idx >= 0 && idx < len(defs) {
		defs[idx] = def
	} else {
		defs = append(defs, def)
	}
	ms.actDefs.Set(defs)
	ms.actDefDialogOpen.Set(false)
	ms.actDefDialogError.Set("")
}

func (a *App) removeMaidCafeActionDef(ms *maidcafeTabState, index int) {
	defs := ms.actDefs.Peek()
	if index < 0 || index >= len(defs) {
		return
	}
	next := make([]maidcafe.ActionDefinition, 0, len(defs)-1)
	next = append(next, defs[:index]...)
	next = append(next, defs[index+1:]...)
	ms.actDefs.Set(next)
}

func (a *App) discardMaidCafeActionDefs(ms *maidcafeTabState) {
	ms.actDefs.Set(maidcafe.CloneActionDefinitions(ms.actDefBaseline))
}

func (a *App) saveMaidCafeActionDefs(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.actDefSaving.Peek() {
		return
	}
	defs := maidcafe.CloneActionDefinitions(ms.actDefs.Peek())
	if err := maidcafe.ValidateActionDefinitions(defs); err != nil {
		ms.actDefsError.Set(err.Error())
		a.notify(iui.ToneDanger, "Actions not saved: "+err.Error())
		return
	}
	ms.actDefSaving.Set(true)
	ms.actDefsError.Set("")
	stdio := maidcafeIsStdio(ms)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		script := maidcafe.BuildActionScriptsScript(defs, stdio, maidcafe.ActionRunAsUsers(defs))
		if !stdio {
			script += "\nsystemctl reload maidcafe-daemon 2>/dev/null || systemctl restart maidcafe-daemon\n"
		}
		out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
		a.post(func() {
			ms.actDefSaving.Set(false)
			if err != nil || rc != 0 {
				msg := summarizeMaidcafeCommandError(out, err, rc)
				ms.actDefsError.Set("Action save failed: " + msg)
				a.notify(iui.ToneDanger, "Action save failed: "+msg)
				return
			}
			ms.actDefBaseline = maidcafe.CloneActionDefinitions(defs)
			ms.actDefsError.Set("")
			a.notify(iui.ToneSuccess, "Actions saved")
		})
	}()
}

func (a *App) sendMaidCafeTestNotification(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.actTestBusy.Peek() {
		return
	}
	mc := m.getDaemon()
	if mc == nil {
		a.notify(iui.ToneDanger, "Test notification failed: MaidCafe daemon is not connected")
		return
	}
	ms.actTestBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := mc.SendTestNotification(ctx)
		a.post(func() {
			ms.actTestBusy.Set(false)
			if err != nil {
				a.notify(iui.ToneDanger, "Test notification failed: "+err.Error())
				return
			}
			a.notify(iui.ToneSuccess, "Test notification sent")
		})
	}()
}

func (a *App) openMaidCafeRootDialog(ms *maidcafeTabState, index int) {
	roots := ms.fileRoots.Peek()
	if index >= 0 && index < len(roots) {
		root := roots[index]
		ms.rootEditingIndex.Set(index)
		ms.rootPath.Set(root.Path)
		ms.rootPrivileged.Set(root.Privileged)
		ms.rootProfile.Set(root.Profile)
		selected := map[string]bool{}
		for _, mode := range root.Normalized().Modes {
			selected[mode] = true
		}
		for _, mode := range maidcafeRootModeChoices {
			if sig := ms.rootModes[mode]; sig != nil {
				sig.Set(selected[mode])
			}
		}
	} else {
		ms.rootEditingIndex.Set(-1)
		ms.rootPath.Set("")
		ms.rootPrivileged.Set(false)
		ms.rootProfile.Set("")
		for _, mode := range maidcafeRootModeChoices {
			if sig := ms.rootModes[mode]; sig != nil {
				sig.Set(mode == "0644" || mode == "0640")
			}
		}
	}
	ms.rootDialogError.Set("")
	ms.rootDialogOpen.Set(true)
}

func (a *App) submitMaidCafeRootDialog(ms *maidcafeTabState) {
	root := maidcafe.FileRoot{
		Path:       strings.TrimSpace(ms.rootPath.Peek()),
		Privileged: ms.rootPrivileged.Peek(),
		Profile:    strings.TrimSpace(ms.rootProfile.Peek()),
	}
	if root.Path == "" {
		ms.rootDialogError.Set("Root path is required.")
		return
	}
	if root.Privileged {
		for _, mode := range maidcafeRootModeChoices {
			if sig := ms.rootModes[mode]; sig != nil && sig.Peek() {
				root.Modes = append(root.Modes, mode)
			}
		}
	}
	root = root.Normalized()
	if !root.Valid() {
		ms.rootDialogError.Set("Root needs an absolute path, and a privileged one needs a profile and at least one permitted mode.")
		return
	}
	roots := append([]maidcafe.FileRoot(nil), ms.fileRoots.Peek()...)
	idx := ms.rootEditingIndex.Peek()
	if idx >= 0 && idx < len(roots) {
		roots[idx] = root.Clone()
	} else {
		roots = append(roots, root.Clone())
	}
	ms.fileRoots.Set(roots)
	ms.rootDialogOpen.Set(false)
	ms.rootDialogError.Set("")
}

func (a *App) removeMaidCafeRoot(ms *maidcafeTabState, index int) {
	roots := ms.fileRoots.Peek()
	if index < 0 || index >= len(roots) {
		return
	}
	next := make([]maidcafe.FileRoot, 0, len(roots)-1)
	next = append(next, roots[:index]...)
	next = append(next, roots[index+1:]...)
	ms.fileRoots.Set(next)
}

func (a *App) discardMaidCafeRoots(ms *maidcafeTabState) {
	ms.fileRoots.Set(cloneMaidcafeRoots(ms.fileRootsBaseline))
}

func cloneMaidcafeRoots(roots []maidcafe.FileRoot) []maidcafe.FileRoot {
	out := make([]maidcafe.FileRoot, len(roots))
	for i, root := range roots {
		out[i] = root.Clone()
	}
	return out
}

func (a *App) saveMaidCafeRoots(srv model.Server, m *serverMetric, st *serverDetailState) {
	ms := maidcafeStateFor(st)
	if ms.rootSaving.Peek() {
		return
	}
	roots := cloneMaidcafeRoots(ms.fileRoots.Peek())
	for _, root := range roots {
		if !root.Valid() {
			ms.filesError.Set("File root " + root.Path + " is invalid.")
			a.notify(iui.ToneDanger, "File roots not saved: invalid root")
			return
		}
	}
	ms.rootSaving.Set(true)
	ms.filesError.Set("")
	raw := ms.cfgRaw.Peek()
	stdio := maidcafeIsStdio(ms)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		current := raw
		if strings.TrimSpace(current) == "" {
			text, err := a.readMaidCafeConfigSSH(ctx, srv, st)
			if err != nil {
				a.post(func() {
					ms.rootSaving.Set(false)
					ms.filesError.Set(err.Error())
					a.notify(iui.ToneDanger, "File roots save failed: "+err.Error())
				})
				return
			}
			current = text
		}
		cfg := maidcafe.ParseDaemonConfig(current)
		cfg.FilesRoots = roots
		script, patched, err := maidcafe.BuildStructuredConfigWriteScript(current, cfg, stdio, true)
		if err != nil {
			a.post(func() {
				ms.rootSaving.Set(false)
				ms.filesError.Set(err.Error())
				a.notify(iui.ToneDanger, "File roots save failed: "+err.Error())
			})
			return
		}
		out, rc, err := a.detailRunCaptured(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
		a.post(func() {
			ms.rootSaving.Set(false)
			if err != nil || rc != 0 {
				msg := summarizeMaidcafeCommandError(out, err, rc)
				ms.filesError.Set("File roots save failed: " + msg)
				a.notify(iui.ToneDanger, "File roots save failed: "+msg)
				return
			}
			ms.fileRoots.Set(cloneMaidcafeRoots(roots))
			ms.fileRootsBaseline = cloneMaidcafeRoots(roots)
			ms.cfgRaw.Set(patched)
			if ms.cfgBaseline != nil {
				saved := *ms.cfgBaseline
				saved.FilesRoots = cloneMaidcafeRoots(roots)
				ms.cfgBaseline = &saved
			}
			if sig := ms.cfgText["filesRoots"]; sig != nil {
				sig.Set(formatFileRootsInput(roots))
			}
			ms.filesError.Set("")
			a.notify(iui.ToneSuccess, "File roots saved")
		})
	}()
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
		{Key: "logs", Label: "Logs"},
	}
	ui.Watch(ms.view.Get, func(view, prev string) {
		if view == prev {
			return
		}
		a.ensureMaidCafeViewLoaded(srv, m, st, view)
	})
	ui.Watch(func() string {
		view := ms.view.Get()
		info := m.info.Get()
		connected := info != nil && info.FromDaemon
		return view + "|" + strconv.FormatBool(connected)
	}, func(key, prev string) {
		if !strings.HasPrefix(key, "overview|true") || ms.histLoadedOnce {
			return
		}
		ms.histLoadedOnce = true
		a.loadMaidCafeHistory(srv, m, st)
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
			s.Background(p.ContainerLow), s.Radius(radiusPill),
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
					case "logs":
						a.maidcafeLogsView(srv, m, st, ms)
					default:
						a.maidcafeOverviewView(srv, m, st, ms)
					}
				})
			})
		})
		a.maidcafeActionDialog(srv, m, st, ms)
		a.maidcafeAlarmDialog(ms)
		a.maidcafeActionDefDialog(ms)
		a.maidcafeRootDialog(ms)
	})
}

func (a *App) maidcafeCard(title string, icon iui.Icon, trailing func(), body func()) ui.Element {
	return a.containerCard(title, icon, trailing, body)
}

func (a *App) maidcafeSpecRow(icon iui.Icon, label, value string) {
	p := a.colors
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Overflow(s.Clip)))
	row.Children(func() {
		icon.Element(14).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
		ui.Text(label).Style(s.Of(
			s.Width(90), s.NoShrink(true), s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
		))
		ui.Text(value).Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
			s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
		))
	})
}

func (a *App) maidcafeSwitchRow(label, hint string, sig *ui.Signal[bool]) ui.Element {
	p := a.colors
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(8, 10),
		s.Radius(radiusSm), s.Background(p.Container),
	))
	row.Children(func() {
		col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
		col.Children(func() {
			ui.Text(label).Style(s.Of(s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurface)))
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
	tone := iui.ToneSuccess
	icon := iui.CheckCircleIcon
	if !result.Success {
		tone = iui.ToneDanger
		icon = iui.ErrorIcon
	}
	fg, bg, _ := a.containerToneColors(tone)
	title := result.Title
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
		s.Radius(radiusSm), s.Background(bg),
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
				a.containerIconBtn("Dismiss result", iui.CloseIcon, iui.ToneNeutral, false, onDismiss)
			}
		})
		if strings.TrimSpace(result.Output) != "" {
			panel := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(8, 10), s.Gap(2),
				s.Radius(radiusSm), s.Background(p.Container.Alpha(0.85)),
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
				s.Radius(radiusSm), s.Background(p.Container.Alpha(0.65)),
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

func maidcafeHealthCheckTone(status string) iui.Tone {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "critical", "error", "failed":
		return iui.ToneDanger
	case "warning", "warn", "degraded":
		return iui.ToneWarning
	case "ok", "healthy":
		return iui.ToneSuccess
	default:
		return iui.ToneNeutral
	}
}

func (a *App) maidcafeOverviewView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		info := m.info.Get()
		rep := st.healthReport.Get()
		if info != nil && info.FromDaemon {
			a.maidcafeCard("MaidCafe daemon", iui.CloudDoneIcon, func() {
				if info.Stats != nil && info.Stats.Health != nil {
					a.serverHealthChip(info.Stats.Health, false)
				}
				a.containerStatusBadge("connected", iui.ToneSuccess, iui.CheckCircleIcon)
				if st.healthLoading.Get() {
					a.appSpinner(15)
				}
				a.containerIconBtn("Refresh health", iui.RefreshIcon, iui.ToneNeutral,
					st.healthLoading.Get() || ms.histLoading.Get(),
					func() {
						a.loadServerHealthReport(srv, m, st)
						a.loadMaidCafeHistory(srv, m, st)
					},
				)
			}, func() {
				specBox := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
					s.Radius(radiusSm), s.Background(p.Container),
				))
				specBox.Children(func() {
					a.maidcafeSpecRow(iui.SwapHorizIcon, "Transport", info.SourceLabel)
					if info.DaemonURL != "" {
						a.maidcafeSpecRow(iui.GlobeIcon, "Endpoint", info.DaemonURL)
					}
					if info.DaemonVer != "" {
						a.maidcafeSpecRow(iui.InfoIcon, "Version", info.DaemonVer)
					}
				})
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
			warnings, criticals := 0, 0
			active := 0
			for _, chk := range rep.Checks {
				if chk.Skipped {
					continue
				}
				active++
				switch maidcafeHealthCheckTone(chk.Status) {
				case iui.ToneWarning:
					warnings++
				case iui.ToneDanger:
					criticals++
				}
			}
			summaryTone := iui.ToneSuccess
			summaryLabel := fmt.Sprintf("%d ok", active)
			if criticals > 0 {
				summaryTone = iui.ToneDanger
				summaryLabel = fmt.Sprintf("%d critical", criticals)
			} else if warnings > 0 {
				summaryTone = iui.ToneWarning
				summaryLabel = fmt.Sprintf("%d warning", warnings)
			}
			a.maidcafeCard("Health checks", iui.InsightsIcon, func() {
				if active > 0 {
					a.containerStatusBadge(summaryLabel, summaryTone, iui.Icon{})
				}
			}, func() {
				for _, chk := range rep.Checks {
					if chk.Skipped {
						continue
					}
					tone := maidcafeHealthCheckTone(chk.Status)
					fg, bg, _ := a.containerToneColors(tone)
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Align(s.Center), s.Gap(10),
						s.Padding(7, 10), s.Radius(radiusSm), s.Background(p.Container),
					))
					row.Children(func() {
						dotColor := fg
						if tone == iui.ToneSuccess {
							dotColor = p.Success
						}
						ui.Box().Style(s.Of(
							s.Width(8), s.Height(8), s.NoShrink(true),
							s.Radius(radiusPill), s.Background(dotColor),
						))
						label := chk.Name
						if chk.Detail != "" {
							label += " (" + chk.Detail + ")"
						}
						ui.Text(label).Style(s.Of(
							s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(12.5),
							s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
							s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						))
						unit := strings.ToLower(strings.TrimSpace(chk.Unit))
						if unit == "percent" || unit == "ratio" {
							pct := chk.Value
							if unit == "ratio" {
								pct *= 100
							}
							if pct < 0 {
								pct = 0
							}
							if pct > 100 {
								pct = 100
							}
							track := ui.Box().Style(s.Of(
								s.Width(72), s.Height(6), s.NoShrink(true),
								s.Radius(radiusPill), s.Background(p.ContainerHighest),
								s.Overflow(s.Clip),
							))
							track.Children(func() {
								ui.Box().Style(s.Of(
									s.Height(6), s.Radius(radiusPill),
									s.Background(dotColor),
									s.Width(s.Percent(float32(pct))),
								))
							})
						}
						ui.Text(formatMaidcafeHealthValue(chk)).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
							s.NoWrap(true), s.NoShrink(true),
						))
						if chk.Status != "" {
							el := ui.Box().Style(s.Of(
								s.MinWidth(54), s.Justify(s.Center), s.Align(s.Center),
								s.Radius(radiusPill), s.Padding(2, 7),
								s.Background(bg), s.TextColor(fg),
								s.Font(uiFontSans), s.FontSize(10.5), s.FontWeight(s.Medium),
								s.NoWrap(true), s.NoShrink(true),
							))
							el.Children(func() { ui.Text(chk.Status) })
						}
					})
				}
			})
		}

		a.maidcafeHistorySection(srv, m, st, ms)

		// Connectivity.
		a.maidcafeCard("Connectivity", iui.GlobeIcon, func() {
			ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6))).Children(func() {
				ui.Text("Terminal handshake").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
				))
				iui.Switch(ms.connTerminal, iui.SwitchOptions{Label: "Terminal handshake"})
			})
			if ms.connBusy.Get() {
				a.appSpinner(15)
			}
			a.containerPillBtn("Check connectivity", iui.SyncIcon, iui.TonePrimary, ms.connBusy.Get(), func() {
				a.runMaidCafeConnectivity(srv, m, st)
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
				routeBox := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
					s.Radius(radiusSm), s.Background(p.Container),
				))
				routeBox.Children(func() {
					rh := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)))
					rh.Children(func() {
						ui.Text(title).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold),
							s.TextColor(p.OnSurface),
						))
						if report.Exposure.Host != "" {
							a.containerStatusBadge("Exposure: "+report.Exposure.Label(), iui.ToneNeutral, iui.GlobeIcon)
						}
					})
					for _, step := range report.Steps {
						stepTone := iui.ToneSuccess
						stepIcon := iui.CheckCircleIcon
						if step.Status == maidcafe.ConnectivityFailed {
							stepTone = iui.ToneDanger
							stepIcon = iui.ErrorIcon
						} else if step.Status == maidcafe.ConnectivitySkipped {
							stepTone = iui.ToneNeutral
							stepIcon = iui.StopIcon
						}
						row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)))
						row.Children(func() {
							a.containerIconTile(stepIcon, stepTone, 22)
							col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1)))
							col.Children(func() {
								ui.Text(step.Title + " · " + string(step.Status)).Style(s.Of(
									s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
								))
								if step.Detail != "" {
									ui.Text(step.Detail).Style(s.Of(
										s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
									))
								}
							})
						})
					}
				})
			}
		})

		// Installation / update / uninstall.
		a.maidcafeCard("Installation & updates", iui.DownloadIcon, func() {
			if ms.detectBusy.Get() || ms.artBusy.Get() || ms.updateBusy.Get() {
				a.appSpinner(15)
			}
			a.containerPillBtn("Check for update", iui.SyncIcon, iui.ToneNeutral,
				ms.detectBusy.Get() || ms.artBusy.Get() || ms.updateBusy.Get(),
				func() { a.runMaidCafeCheckUpdate(srv, m, st) },
			)
			a.containerPillBtn("Detect install", iui.SearchIcon, iui.ToneNeutral,
				ms.detectBusy.Get() || ms.artBusy.Get(),
				func() { a.runMaidCafeDetect(srv, m, st) },
			)
		}, func() {
			ui.Text("Installs or updates using the latest Linux bundle resolved automatically from Solsynth Distribution.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
			))
			row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
			row.Children(func() {
				disabled := ms.artBusy.Get() || ms.detectBusy.Get()
				a.containerPillBtn("Install / Update", iui.DownloadIcon, iui.TonePrimary, disabled, func() {
					a.runMaidCafeInstall(srv, m, st)
				})
				a.containerActionDivider()
				a.containerPillBtn("Uninstall", iui.DeleteIcon, iui.ToneDanger, disabled, func() {
					a.requestMaidCafeUninstall(srv, m, st)
				})
				ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6))).Children(func() {
					ui.Text("Remove user").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
					))
					iui.Switch(ms.uninstallUser, iui.SwitchOptions{Label: "Remove maidcafe user"})
				})
			})
			if errMsg := ms.updateError.Get(); errMsg != "" {
				iui.Note(iui.ToneDanger, "Update check failed: "+errMsg)
			}
			if msg := ms.updateMessage.Get(); msg != "" {
				tone := iui.ToneInfo
				if ms.updateLatest.Get() == "" {
					tone = iui.ToneSuccess
				}
				iui.Note(tone, msg)
			}
			if det := ms.detect.Get(); det != nil {
				tone := iui.ToneNeutral
				icon := iui.InfoIcon
				state := "Not installed"
				if det.Managed {
					tone = iui.ToneSuccess
					icon = iui.CheckCircleIcon
					state = "MaidKit-managed installation"
				} else if det.Present() {
					tone = iui.ToneWarning
					icon = iui.WarningIcon
					state = "MaidCafe files present, no MaidKit ownership marker"
				}
				col := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Gap(5), s.Padding(10, 12),
					s.Radius(radiusSm), s.Background(p.Container),
				))
				col.Children(func() {
					dh := ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(8), s.Wrap(true)))
					dh.Children(func() {
						a.containerIconTile(icon, tone, 24)
						ui.Text("Detected: " + state).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
						))
						if det.ServiceActive {
							a.containerStatusBadge("active", iui.ToneSuccess, iui.CheckCircleIcon)
						}
					})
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
				tone := iui.ToneNeutral
				icon := iui.TerminalIcon
				if source == "MaidCafe" || source == "Daemon" {
					tone = iui.TonePrimary
					icon = iui.CloudIcon
				}
				a.containerStatusBadge(source, tone, icon)
			}
			if loading || saving || ms.rotateBusy.Get() {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			a.containerIconBtn("Refresh configuration", iui.RefreshIcon, iui.ToneNeutral,
				loading || saving || ms.rotateBusy.Get(),
				func() { a.loadMaidCafeConfig(srv, m, st) },
			)
			if loaded {
				a.containerPillBtn("Rotate API secret", iui.KeyIcon, iui.ToneDanger,
					loading || saving || ms.rotateBusy.Get(),
					func() { a.requestRotateMaidCafeSecret(srv, m, st) },
				)
			}
			if rawMode {
				a.containerPillBtn("Back to structured editor", iui.SlidersIcon, iui.ToneNeutral, saving, func() {
					ms.cfgRawMode.Set(false)
				})
				a.containerPillBtn("Save raw config", iui.CheckIcon, iui.TonePrimary, saving, func() {
					a.saveMaidCafeConfig(srv, m, st, true)
				})
			} else {
				a.containerPillBtn("Edit raw TOML", iui.CodeIcon, iui.ToneNeutral, saving, func() {
					a.toggleMaidCafeRawMode(ms)
				})
				a.containerPillBtn("Save config", iui.CheckIcon, iui.TonePrimary, saving, func() {
					a.saveMaidCafeConfig(srv, m, st, false)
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
			a.maidcafeCard(group.Title, iui.SettingsIcon, nil, func() {
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Wrap(true), s.Align(s.Center)))
				row.Children(func() {
					for _, key := range group.Keys {
						key := key
						spec := maidcafeCfgFieldSpecFor(key)
						if spec.Bool {
							box := ui.Row().Style(s.Of(
								s.Width(230), s.Align(s.Center), s.Gap(8), s.Padding(6, 10),
								s.Radius(radiusSm), s.Background(p.Container),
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
				tone := iui.ToneNeutral
				icon := iui.TerminalIcon
				if source == "MaidCafe" || source == "Daemon" {
					tone = iui.TonePrimary
					icon = iui.CloudIcon
				}
				a.containerStatusBadge(source, tone, icon)
			}
			if loading || saving {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			a.containerIconBtn("Refresh uploads", iui.RefreshIcon, iui.ToneNeutral, loading || saving, func() {
				a.loadMaidCafeUploads(srv, m, st)
			})
			a.containerPillBtn("Save uploads", iui.CheckIcon, iui.TonePrimary, saving || loading, func() {
				a.saveMaidCafeUploads(srv, m, st)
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
		saving := ms.alarmSaving.Get()
		errMsg := ms.alarmError.Get()
		source := ms.alarmSource.Get()
		alarms := ms.alarms.Get()
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Alarms").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if source != "" {
				tone := iui.ToneNeutral
				icon := iui.TerminalIcon
				if source == "MaidCafe" || source == "Daemon" {
					tone = iui.TonePrimary
					icon = iui.CloudIcon
				}
				a.containerStatusBadge(source, tone, icon)
			}
			if loading || saving {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			a.containerIconBtn("Refresh alarms", iui.RefreshIcon, iui.ToneNeutral, loading || saving, func() {
				a.loadMaidCafeAlarms(srv, m, st)
			})
			a.containerPillBtn("Add alarm", iui.AddIcon, iui.ToneNeutral, loading || saving, func() {
				a.openMaidCafeAlarmDialog(ms, -1)
			})
			a.containerPillBtn("Save alarms", iui.CheckIcon, iui.TonePrimary, loading || saving, func() {
				a.saveMaidCafeAlarms(srv, m, st)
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
				Body:  "Use Add alarm to deploy a threshold fragment to /etc/maidcafe/alarms or pull rules from /api/v1/alarms.",
			})
			return
		}
		a.maidcafeCard("Threshold alarms", iui.WarningIcon, func() {
			a.containerStatusBadge(fmt.Sprintf("%d", len(alarms)), iui.ToneWarning, iui.Icon{})
		}, func() {
			for idx, alarm := range alarms {
				idx, alarm := idx, alarm
				alarmTone := iui.ToneWarning
				alarmIcon := iui.WarningIcon
				if alarm.Kind == "container_down" {
					alarmTone = iui.ToneDanger
					alarmIcon = iui.ErrorIcon
				}
				row := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center),
					s.Radius(radiusSm), s.Background(p.Container),
				))
				row.Children(func() {
					a.containerIconTile(alarmIcon, alarmTone, 30)
					col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(3)))
					col.Children(func() {
						head := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)))
						head.Children(func() {
							ui.Text(maidcafeAlarmKindLabel(alarm.Kind)).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
							))
							if alarm.Kind == "container_down" {
								if alarm.Target != "" {
									a.containerStatusBadge("target "+alarm.Target, iui.ToneDanger, iui.Icon{})
								}
							} else if alarm.Threshold > 0 {
								a.containerStatusBadge(fmt.Sprintf("%.0f%% threshold", alarm.Threshold), alarmTone, iui.Icon{})
							}
							if alarm.CooldownSeconds > 0 {
								a.containerStatusBadge(fmt.Sprintf("cooldown %ds", alarm.CooldownSeconds), iui.ToneNeutral, iui.ScheduleIcon)
							}
							if alarm.Target != "" && alarm.Kind != "container_down" {
								a.containerStatusBadge("target "+alarm.Target, iui.ToneNeutral, iui.Icon{})
							}
						})
						if alarm.Message != "" {
							ui.Text(alarm.Message).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
							))
						}
					})
					actions := ui.Row().Style(s.Of(s.Gap(4), s.Align(s.Center), s.NoShrink(true)))
					actions.Children(func() {
						a.containerIconBtn("Edit alarm", iui.EditIcon, iui.ToneNeutral, loading || saving, func() {
							a.openMaidCafeAlarmDialog(ms, idx)
						})
						a.containerIconBtn("Delete alarm", iui.DeleteIcon, iui.ToneDanger, loading || saving, func() {
							a.removeMaidCafeAlarm(ms, idx)
						})
					})
				})
			}
		})
	})
}

func (a *App) maidcafeAlarmDialog(ms *maidcafeTabState) {
	p := a.colors
	appDialog(ms.alarmDialogOpen, iui.DialogOptions{
		Title:    "Alarm",
		MaxWidth: 520,
		OnClose:  func() { ms.alarmDialogOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			kind := ms.alarmDialogKind.Get()
			errMsg := ms.alarmDialogError.Get()
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				ui.Text("Threshold alarms are evaluated by the daemon and deployed as fragments in /etc/maidcafe/alarms.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
				))
				sel := iui.SelectNamed(ms.alarmDialogKind, maidcafeAlarmKinds, maidcafeAlarmKindOptionLabel, iui.SelectOptions{
					Label: "Alarm kind", Size: iui.FieldSmall,
				})
				sel.Style(s.Width(s.Fill))
				if kind == "container_down" {
					iui.TextField(ms.alarmDialogTarget, iui.FieldOptions{
						Label: "Container target", Placeholder: "web", Size: iui.FieldSmall,
					}).Style(s.Width(s.Fill))
				} else {
					iui.TextField(ms.alarmDialogThreshold, iui.FieldOptions{
						Label: "Threshold (%)", Placeholder: "80", Size: iui.FieldSmall,
					}).Style(s.Width(s.Fill))
				}
				iui.TextField(ms.alarmDialogCooldown, iui.FieldOptions{
					Label: "Cooldown (minutes)", Placeholder: "5", Size: iui.FieldSmall,
				}).Style(s.Width(s.Fill))
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { ms.alarmDialogOpen.Set(false) },
					})
					iui.Button("Save alarm", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall,
						OnClick: func() { a.submitMaidCafeAlarmDialog(ms) },
					})
				})
			})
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
		defs := ms.actDefs.Get()
		defsLoading := ms.actDefsLoading.Get()
		defsSaving := ms.actDefSaving.Get()
		defsError := ms.actDefsError.Get()
		defsSource := ms.actDefsSource.Get()
		defsDirty := !maidcafe.ActionDefinitionsEqual(defs, ms.actDefBaseline)
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Actions").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if loading || defsLoading || defsSaving || ms.actTestBusy.Get() {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			a.containerIconBtn("Refresh actions", iui.RefreshIcon, iui.ToneNeutral, loading || busy != "" || defsSaving, func() {
				a.loadMaidCafeActions(srv, m, st)
				a.loadMaidCafeActionDefs(srv, m, st)
			})
			a.containerPillBtn("Send test notification", iui.NotificationsIcon, iui.ToneNeutral, ms.actTestBusy.Get(), func() {
				a.sendMaidCafeTestNotification(srv, m, st)
			})
			a.containerPillBtn("Add action", iui.AddIcon, iui.TonePrimary, defsLoading || defsSaving, func() {
				a.openMaidCafeActionDefDialog(ms, -1)
			})
		})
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
				s.Radius(radiusMd), s.Background(bg),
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
						s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusSm),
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

		// Runtime actions from the daemon.
		if loading && len(actions) == 0 {
			ui.Row().Style(s.Of(s.Padding(12), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(16)
				ui.Text("Loading actions…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			})
		} else if errMsg != "" && len(actions) == 0 {
			iui.Note(iui.ToneNeutral, errMsg)
		} else if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		if len(actions) > 0 {
			a.maidcafeCard("Daemon actions", iui.ToolsIcon, func() {
				a.containerStatusBadge(fmt.Sprintf("%d", len(actions)), iui.TonePrimary, iui.Icon{})
			}, func() {
				for _, action := range actions {
					action := action
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center),
						s.Radius(radiusSm), s.Background(p.Container),
					))
					row.Children(func() {
						tileTone := iui.TonePrimary
						if !action.Enabled {
							tileTone = iui.ToneNeutral
						}
						a.containerIconTile(iui.BoltIcon, tileTone, 30)
						col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
						col.Children(func() {
							label := action.Label()
							if action.DisplayName != "" && action.Name != "" && action.DisplayName != action.Name {
								label = action.DisplayName + " (" + action.Name + ")"
							}
							nameRow := ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center), s.Wrap(true)))
							nameRow.Children(func() {
								ui.Text(label).Style(s.Of(
									s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
								))
								if !action.Enabled {
									a.containerStatusBadge("disabled", iui.ToneNeutral, iui.Icon{})
								}
							})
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
						a.containerPillBtn("Run "+action.Label(), iui.PlayArrowFillIcon, iui.ToneSuccess, busy != "" || !action.Enabled, func() {
							a.openMaidCafeActionDialog(ms, action)
						})
					})
				}
			})
		} else if len(actions) == 0 && !loading && errMsg == "" {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.ToolsIcon,
				Title: "No actions configured",
				Body:  "Actions deployed under /etc/maidcafe/actions will appear here.",
			})
		}

		// Authored action scripts and fragments.
		a.maidcafeCard("Action definitions", iui.CodeIcon, func() {
			if defsSource != "" {
				tone := iui.ToneNeutral
				icon := iui.TerminalIcon
				if defsSource == "MaidCafe" || defsSource == "Daemon" {
					tone = iui.TonePrimary
					icon = iui.CloudIcon
				}
				a.containerStatusBadge(defsSource, tone, icon)
			}
			if defsDirty {
				a.containerStatusBadge("Unsaved changes", iui.ToneWarning, iui.WarningIcon)
				a.containerPillBtn("Discard action changes", iui.CloseIcon, iui.ToneNeutral, defsSaving, func() {
					a.discardMaidCafeActionDefs(ms)
				})
			}
			a.containerPillBtn("Save actions", iui.CheckIcon, iui.TonePrimary, defsLoading || defsSaving, func() {
				a.saveMaidCafeActionDefs(srv, m, st)
			})
		}, func() {
			ui.Text("Action scripts live in /etc/maidcafe/actions/<slug>.sh with a matching .toml fragment. Saving deploys every definition and restarts the daemon.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
			))
			if defsLoading && len(defs) == 0 {
				ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
					a.appSpinner(14)
					ui.Text("Reading action definitions…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
				})
			}
			if defsError != "" {
				iui.Note(iui.ToneDanger, defsError)
			}
			if len(defs) == 0 && !defsLoading && defsError == "" {
				ui.Text("No action scripts deployed yet. Use Add action to author one.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
				))
			}
			for idx, def := range defs {
				idx, def := idx, def
				row := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center),
					s.Radius(radiusSm), s.Background(p.Container),
				))
				row.Children(func() {
					tileTone := iui.TonePrimary
					if !def.Enabled {
						tileTone = iui.ToneNeutral
					}
					a.containerIconTile(iui.CodeIcon, tileTone, 28)
					col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(3)))
					col.Children(func() {
						head := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)))
						head.Children(func() {
							label := def.DisplayName
							if strings.TrimSpace(label) == "" {
								label = def.Name
							} else if label != def.Name {
								label += " (" + def.Name + ")"
							}
							ui.Text(label).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(12.5),
								s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
							))
							if !def.Enabled {
								a.containerStatusBadge("disabled", iui.ToneNeutral, iui.Icon{})
							}
							if def.NotifyOnSuccess {
								a.containerStatusBadge("notify ok", iui.ToneSuccess, iui.Icon{})
							}
							if def.NotifyOnFailure {
								a.containerStatusBadge("notify fail", iui.ToneDanger, iui.Icon{})
							}
						})
						var meta []string
						if def.WorkingDirectory != "" {
							meta = append(meta, "cwd "+def.WorkingDirectory)
						}
						if def.User != "" {
							meta = append(meta, "user "+def.User)
						}
						if def.ScriptTimeout != "" {
							meta = append(meta, "timeout "+def.ScriptTimeout)
						}
						if len(def.Environment) > 0 {
							meta = append(meta, fmt.Sprintf("%d env", len(def.Environment)))
						}
						if len(meta) > 0 {
							ui.Text(strings.Join(meta, " · ")).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							))
						}
						if vars := maidcafe.ActionTemplateVariables(def.Script); len(vars) > 0 {
							quoted := make([]string, len(vars))
							for i, name := range vars {
								quoted[i] = "{{ " + name + " }}"
							}
							ui.Text("Variables: " + strings.Join(quoted, "  ")).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							))
						}
					})
					acts := ui.Row().Style(s.Of(s.Gap(4), s.Align(s.Center), s.NoShrink(true)))
					acts.Children(func() {
						a.containerIconBtn("Edit action", iui.EditIcon, iui.ToneNeutral, defsSaving, func() {
							a.openMaidCafeActionDefDialog(ms, idx)
						})
						a.containerIconBtn("Remove action", iui.DeleteIcon, iui.ToneDanger, defsSaving, func() {
							a.removeMaidCafeActionDef(ms, idx)
						})
					})
				})
			}
		})
	})
}

func (a *App) maidcafeActionDefDialog(ms *maidcafeTabState) {
	p := a.colors
	appDialog(ms.actDefDialogOpen, iui.DialogOptions{
		Title:     "Action script",
		MaxWidth:  620,
		MaxHeight: 760,
		OnClose:   func() { ms.actDefDialogOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			errMsg := ms.actDefDialogError.Get()
			editing := ms.actDefEditing.Get() >= 0
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8)))
			col.Children(func() {
				iui.TextField(ms.actDefName, iui.FieldOptions{
					Label: "Action slug", Placeholder: "deploy-web", Size: iui.FieldSmall, Disabled: editing,
				}).Style(s.Width(s.Fill))
				iui.TextField(ms.actDefDisplayName, iui.FieldOptions{
					Label: "Display name", Placeholder: "Deploy the web app", Size: iui.FieldSmall,
				}).Style(s.Width(s.Fill))
				script := iui.TextArea(ms.actDefScript, iui.FieldOptions{
					Label:       "Script",
					Placeholder: "#!/bin/sh\necho \"deploying {{ target }}\"",
					Size:        iui.FieldSmall,
				})
				script.Style(s.Width(s.Fill), s.MinHeight(132))
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true)))
				row.Children(func() {
					iui.TextField(ms.actDefCwd, iui.FieldOptions{
						Label: "Working directory", Placeholder: "/srv/myapp", Size: iui.FieldSmall,
					}).Style(s.Width(190))
					iui.TextField(ms.actDefUser, iui.FieldOptions{
						Label: "Run as user", Placeholder: "deploy", Size: iui.FieldSmall,
					}).Style(s.Width(150))
					iui.TextField(ms.actDefTimeout, iui.FieldOptions{
						Label: "Timeout", Placeholder: "30s", Size: iui.FieldSmall,
					}).Style(s.Width(120))
				})
				env := iui.TextArea(ms.actDefEnv, iui.FieldOptions{
					Label: "Environment (KEY=VALUE per line)", Placeholder: "APP_ENV=production",
					Size: iui.FieldSmall,
				})
				env.Style(s.Width(s.Fill), s.MinHeight(64))
				a.maidcafeSwitchRow("Enabled", "Leave off to deploy the action without exposing it.", ms.actDefEnabled)
				row2 := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(12), s.Wrap(true), s.Align(s.Center)))
				row2.Children(func() {
					ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6))).Children(func() {
						ui.Text("Notify on success").Style(s.Of(s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurface)))
						iui.Switch(ms.actDefNotifyOK, iui.SwitchOptions{Label: "Notify on success"})
					})
					ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6))).Children(func() {
						ui.Text("Notify on failure").Style(s.Of(s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurface)))
						iui.Switch(ms.actDefNotifyFail, iui.SwitchOptions{Label: "Notify on failure"})
					})
				})
				ui.Text("The daemon runs absolute-path commands only, so MaidKit writes the script body to /etc/maidcafe/actions/<slug>.sh and records that path as the action command.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
				))
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row3 := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row3.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { ms.actDefDialogOpen.Set(false) },
					})
					iui.Button("Save action", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall,
						OnClick: func() { a.submitMaidCafeActionDefDialog(ms) },
					})
				})
			})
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
		saving := ms.rootSaving.Get()
		rootsDirty := !maidcafe.FileRootsEqual(roots, ms.fileRootsBaseline)
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Files").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if source != "" {
				tone := iui.ToneNeutral
				icon := iui.TerminalIcon
				if source == "MaidCafe" || source == "Daemon" {
					tone = iui.TonePrimary
					icon = iui.CloudIcon
				}
				a.containerStatusBadge(source, tone, icon)
			}
			if loading || listBusy || saving {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			a.containerIconBtn("Refresh files", iui.RefreshIcon, iui.ToneNeutral, loading || listBusy || saving, func() {
				a.loadMaidCafeFiles(srv, m, st)
			})
			a.containerPillBtn("Add root", iui.AddIcon, iui.ToneNeutral, loading || saving, func() {
				a.openMaidCafeRootDialog(ms, -1)
			})
			if rootsDirty {
				a.containerPillBtn("Discard roots", iui.CloseIcon, iui.ToneNeutral, saving, func() {
					a.discardMaidCafeRoots(ms)
				})
			}
			a.containerPillBtn("Save roots", iui.CheckIcon, iui.TonePrimary, loading || saving || listBusy, func() {
				a.saveMaidCafeRoots(srv, m, st)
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
				a.containerStatusBadge("SSH fallback", iui.ToneNeutral, iui.TerminalIcon)
			}
			if rootsDirty {
				a.containerStatusBadge("Unsaved changes", iui.ToneWarning, iui.WarningIcon)
			}
		}, func() {
			ui.Text("File roots declare the directories the daemon file API may serve. A privileged root adds a profile and sudoers rule for the maidkit-priv helper so its writes run as root.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
			))
			for idx, root := range roots {
				idx, root := idx, root
				rrow := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Padding(8, 10), s.Gap(8), s.Align(s.Center),
					s.Radius(radiusSm), s.Background(p.Container),
				))
				rrow.Children(func() {
					tileTone := iui.TonePrimary
					if root.Privileged {
						tileTone = iui.ToneWarning
					}
					a.containerIconTile(iui.FolderIcon, tileTone, 28)
					info := ui.Row().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center), s.Wrap(true)))
					info.Children(func() {
						ui.Text(root.Path).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
						))
						if root.Privileged {
							a.containerStatusBadge("privileged "+root.Profile, iui.ToneWarning, iui.SecurityIcon)
							if len(root.Modes) > 0 {
								a.containerStatusBadge(strings.Join(root.Modes, ","), iui.ToneNeutral, iui.Icon{})
							}
						}
					})
					acts := ui.Row().Style(s.Of(s.Gap(4), s.Align(s.Center), s.NoShrink(true)))
					acts.Children(func() {
						a.containerPillBtn("Browse "+root.Path, iui.FolderIcon, iui.TonePrimary, listBusy || saving, func() {
							a.browseMaidCafePath(srv, m, st, root.Path)
						})
						a.containerIconBtn("Edit root", iui.EditIcon, iui.ToneNeutral, saving, func() {
							a.openMaidCafeRootDialog(ms, idx)
						})
						a.containerIconBtn("Remove root", iui.DeleteIcon, iui.ToneDanger, saving, func() {
							a.removeMaidCafeRoot(ms, idx)
						})
					})
				})
			}
			if source == "SSH" {
				ui.Text("Roots were read from the host config over SSH; listing a directory needs the maidcafe daemon file API.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
				))
			}
		})
		if path != "" || listErr != "" || len(entries) > 0 {
			a.maidcafeCard("Directory "+path, iui.FolderIcon, func() {
				if parent := maidcafeParentPath(path); parent != "" && parent != path {
					a.containerPillBtn("Up", iui.ArrowBackIcon, iui.ToneNeutral, false, func() {
						a.browseMaidCafePath(srv, m, st, parent)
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
						s.Width(s.Fill), s.Padding(6, 10), s.Gap(8), s.Align(s.Center),
						s.Radius(radiusSm), s.Background(p.Container),
					))
					row.Children(func() {
						kind := entry.Kind
						if kind == "" {
							kind = "file"
							if entry.IsDir {
								kind = "dir"
							}
						}
						tone := iui.ToneNeutral
						icon := iui.DescriptionIcon
						if entry.IsDir {
							tone = iui.TonePrimary
							icon = iui.FolderIcon
						}
						a.containerIconTile(icon, tone, 24)
						a.containerStatusBadge(kind, tone, iui.Icon{})
						ui.Text(entry.Name).Style(s.Of(
							s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(12),
							s.TextColor(p.OnSurface), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						))
						if entry.IsDir {
							nextPath := entry.Path
							if !strings.HasPrefix(nextPath, "/") && path != "" {
								nextPath = strings.TrimRight(path, "/") + "/" + strings.TrimLeft(entry.Name, "/")
							}
							a.containerPillBtn("Open", iui.ChevronRightIcon, iui.TonePrimary, false, func() {
								a.browseMaidCafePath(srv, m, st, nextPath)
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

func (a *App) maidcafeRootDialog(ms *maidcafeTabState) {
	p := a.colors
	appDialog(ms.rootDialogOpen, iui.DialogOptions{
		Title:    "File root",
		MaxWidth: 520,
		OnClose:  func() { ms.rootDialogOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			errMsg := ms.rootDialogError.Get()
			privileged := ms.rootPrivileged.Get()
			selectedModes := map[string]bool{}
			for _, mode := range maidcafeRootModeChoices {
				if sig := ms.rootModes[mode]; sig != nil {
					selectedModes[mode] = sig.Get()
				}
			}
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				iui.TextField(ms.rootPath, iui.FieldOptions{
					Label: "Root path", Placeholder: "/srv/app", Size: iui.FieldSmall,
				}).Style(s.Width(s.Fill))
				a.maidcafeSwitchRow("Privileged root", "Writes go through the maidkit-priv helper as root with a profile-scoped sudoers rule.", ms.rootPrivileged)
				if privileged {
					iui.TextField(ms.rootProfile, iui.FieldOptions{
						Label: "Profile", Placeholder: "nginx", Size: iui.FieldSmall,
					}).Style(s.Width(s.Fill))
					ui.Text("Allowed modes").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
					))
					modes := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)))
					modes.Children(func() {
						for _, mode := range maidcafeRootModeChoices {
							mode := mode
							sig := ms.rootModes[mode]
							kind := iui.KindQuiet
							if selectedModes[mode] {
								kind = iui.KindPrimary
							}
							iui.Button(mode, iui.ButtonOptions{
								Kind: kind, Size: iui.SizeXSmall,
								OnClick: func() {
									if sig == nil {
										return
									}
									next := !sig.Peek()
									if !next {
										anyOther := false
										for _, other := range maidcafeRootModeChoices {
											if other != mode && ms.rootModes[other] != nil && ms.rootModes[other].Peek() {
												anyOther = true
												break
											}
										}
										if !anyOther {
											return
										}
									}
									sig.Set(next)
								},
							})
						}
					})
					ui.Text("A privileged root writes the profile into /etc/maidkit/priv.toml and a scoped sudoers rule for the helper; it is not a general root shell.").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
					))
				}
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { ms.rootDialogOpen.Set(false) },
					})
					iui.Button("Save root", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall,
						OnClick: func() { a.submitMaidCafeRootDialog(ms) },
					})
				})
			})
		})
	})
}

func (a *App) maidcafeLogsView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		loading := ms.logsLoading.Get()
		errMsg := ms.logsError.Get()
		output := ms.logsOutput.Get()
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Daemon logs").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			a.containerStatusBadge(maidcafe.DaemonUnit, iui.TonePrimary, iui.DnsIcon)
			if loading {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			a.containerIconBtn("Refresh daemon logs", iui.RefreshIcon, iui.ToneNeutral, loading, func() {
				a.loadMaidCafeLogs(srv, m, st)
			})
		})
		ui.Text("Recent journal entries for maidcafe-daemon.service (journalctl, up to 200 lines).").Style(s.Of(
			s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
		))
		if loading && output == "" {
			ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading daemon logs…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" && output == "" {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.DescriptionIcon,
				Title: "Daemon logs unavailable",
				Body:  errMsg,
				Action: func() {
					a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadMaidCafeLogs(srv, m, st) })
				},
			})
			return
		}
		if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		a.maidcafeCard("Journal", iui.DescriptionIcon, func() {
			if loading {
				a.appSpinner(14)
			}
		}, func() {
			panel := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(10, 12), s.Gap(2),
				s.Radius(radiusSm), s.Background(p.Container.Alpha(0.75)),
			))
			panel.Children(func() {
				ui.Text(output).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.4),
				))
			})
		})
	})
}

func (a *App) maidcafeHistorySection(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	points := ms.histPoints.Get()
	if len(points) == 0 {
		return
	}
	loading := ms.histLoading.Get()
	errMsg := ms.histError.Get()
	showCPU := ms.histCPU.Get()
	showMemory := ms.histMemory.Get()
	showLoad := ms.histLoad.Get()
	latest := points[len(points)-1]
	a.maidcafeCard("Metrics history", iui.InsightsIcon, func() {
		if loading {
			a.appSpinner(14)
		}
		iui.IconButton("Refresh metrics history", iui.RefreshIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading,
			OnClick: func() { a.loadMaidCafeHistory(srv, m, st) },
		})
	}, func() {
		toggle := func(sig *ui.Signal[bool]) {
			if sig.Peek() {
				active := 0
				if ms.histCPU.Peek() {
					active++
				}
				if ms.histMemory.Peek() {
					active++
				}
				if ms.histLoad.Peek() {
					active++
				}
				if active <= 1 {
					return
				}
			}
			sig.Set(!sig.Peek())
		}
		row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)))
		row.Children(func() {
			toneFor := func(on bool, active iui.Tone) iui.Tone {
				if on {
					return active
				}
				return iui.ToneNeutral
			}
			a.containerPillBtn(fmt.Sprintf("CPU %.1f%%", latest.CPUPercent), iui.Icon{}, toneFor(showCPU, iui.TonePrimary), false, func() {
				toggle(ms.histCPU)
			})
			a.containerPillBtn(fmt.Sprintf("Memory %.1f%%", latest.MemoryUsedPct), iui.Icon{}, toneFor(showMemory, iui.ToneWarning), false, func() {
				toggle(ms.histMemory)
			})
			a.containerPillBtn(fmt.Sprintf("Load %.2f", latest.Load1), iui.Icon{}, toneFor(showLoad, iui.ToneSuccess), false, func() {
				toggle(ms.histLoad)
			})
		})
		if errMsg != "" {
			iui.Note(iui.ToneDanger, "Metrics history refresh failed: "+errMsg)
		}
		a.maidcafeHistoryChart(points, showCPU, showMemory, showLoad)
	})
}

type maidcafeChartSeries struct {
	values []float64
	color  s.Color
}

func (a *App) maidcafeHistoryChart(points []maidcafe.MetricsHistoryPoint, showCPU, showMemory, showLoad bool) {
	p := a.colors
	var series []maidcafeChartSeries
	if showCPU {
		values := make([]float64, 0, len(points))
		for _, pt := range points {
			values = append(values, maidcafeClampPercent(pt.CPUPercent))
		}
		series = append(series, maidcafeChartSeries{values: values, color: p.Primary})
	}
	if showMemory {
		values := make([]float64, 0, len(points))
		for _, pt := range points {
			values = append(values, maidcafeClampPercent(pt.MemoryUsedPct))
		}
		series = append(series, maidcafeChartSeries{values: values, color: p.Tertiary})
	}
	if showLoad {
		values := make([]float64, 0, len(points))
		for _, pt := range points {
			cores := pt.CPUCount
			if cores < 1 {
				cores = 1
			}
			values = append(values, maidcafeClampPercent(pt.Load1/float64(cores)*100))
		}
		series = append(series, maidcafeChartSeries{values: values, color: p.Secondary})
	}
	if len(series) == 0 {
		return
	}
	gridColor := p.OutlineVariant.Alpha(0.45)
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Height(132), s.Gap(8), s.Align(s.Stretch)))
	row.Children(func() {
		yAxis := ui.Column().Style(s.Of(
			s.Width(44), s.NoShrink(true), s.Height(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.End),
		))
		yAxis.Children(func() {
			for _, label := range []string{"100%", "50%", "0%"} {
				ui.Text(label).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
				))
			}
		})
		plot := ui.Box().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)))
		plot.Draw(func(painter *ui.Painter, r ui.Rect) {
			if r.W <= 2 || r.H <= 2 {
				return
			}
			padY := float32(4)
			h := r.H - padY*2
			for _, frac := range []float32{0, 0.5, 1} {
				y := r.Y + padY + h*frac
				var grid ui.Path
				grid.MoveTo(r.X, y).LineTo(r.X+r.W, y)
				painter.StrokePath(&grid, 1, gridColor)
			}
			for _, item := range series {
				vals := item.values
				if len(vals) == 0 {
					continue
				}
				var line ui.Path
				n := len(vals)
				if n == 1 {
					y := r.Y + padY + h*float32(1-vals[0]/100)
					line.MoveTo(r.X, y).LineTo(r.X+r.W, y)
				} else {
					for i, v := range vals {
						x := r.X + float32(i)/float32(n-1)*r.W
						y := r.Y + padY + h*float32(1-v/100)
						if i == 0 {
							line.MoveTo(x, y)
						} else {
							line.LineTo(x, y)
						}
					}
				}
				line.Join(ui.RoundJoin).Cap(ui.RoundCap)
				painter.StrokePath(&line, 1.8, item.color)
			}
		})
	})
}

func maidcafeClampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func (a *App) maidcafeAuditView(srv model.Server, m *serverMetric, st *serverDetailState, ms *maidcafeTabState) {
	p := a.colors
	ui.Dynamic(func() {
		loading := ms.auditLoading.Get()
		errMsg := ms.auditError.Get()
		entries := ms.auditEntries.Get()
		busy := ms.auditBusy.Get()
		filter := ms.auditFilter.Get()
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
		bar.Children(func() {
			ui.Text("Audit log").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if len(entries) > 0 {
				seen := map[string]bool{}
				for _, entry := range entries {
					seen[maidcafeAuditActionName(entry)] = true
				}
				names := make([]string, 0, len(seen)+1)
				for name := range seen {
					names = append(names, name)
				}
				sort.Strings(names)
				options := append([]string{""}, names...)
				sel := iui.SelectNamed(ms.auditFilter, options, func(value string) string {
					if value == "" {
						return "All actions"
					}
					return value
				}, iui.SelectOptions{Label: "Action filter", Size: iui.FieldSmall})
				sel.Style(s.Width(190))
			}
			if loading || busy {
				a.appSpinner(15)
			}
			ui.Box().Style(s.Grow(1))
			a.containerIconBtn("Refresh audit log", iui.RefreshIcon, iui.ToneNeutral, loading || busy, func() {
				a.loadMaidCafeAudit(srv, m, st)
			})
			a.containerPillBtn("Clear audit log", iui.DeleteIcon, iui.ToneDanger, loading || busy, func() {
				a.requestClearMaidCafeAudit(srv, m, st)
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
		visible := entries
		if filter != "" {
			visible = make([]maidcafe.AuditEntry, 0, len(entries))
			for _, entry := range entries {
				if maidcafeAuditActionName(entry) == filter {
					visible = append(visible, entry)
				}
			}
			if len(visible) == 0 {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.FilterIcon,
					Title: "No matching audit entries",
					Body:  "No audit entries match \"" + filter + "\".",
				})
				return
			}
		}
		a.maidcafeCard("Recent executions", iui.ScheduleIcon, func() {
			a.containerStatusBadge(fmt.Sprintf("%d", len(visible)), iui.ToneNeutral, iui.Icon{})
		}, func() {
			for _, entry := range visible {
				entry := entry
				status := entry.Status
				if status == "" {
					if entry.Success {
						status = "ok"
					} else {
						status = "failed"
					}
				}
				statusTone := iui.ToneDanger
				statusIcon := iui.ErrorIcon
				if entry.Success || strings.EqualFold(status, "ok") || strings.EqualFold(status, "success") {
					statusTone = iui.ToneSuccess
					statusIcon = iui.CheckCircleIcon
				}
				row := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(8, 10), s.Gap(3),
					s.Radius(radiusSm), s.Background(p.Container),
				))
				row.Children(func() {
					head := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
					head.Children(func() {
						action := maidcafeAuditActionName(entry)
						ui.Text(action).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
						))
						a.containerStatusBadge(status, statusTone, statusIcon)
						if entry.Actor != "" {
							a.containerStatusBadge(entry.Actor, iui.ToneNeutral, iui.UserIcon)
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

func maidcafeAuditActionName(entry maidcafe.AuditEntry) string {
	action := entry.Action
	if action == "" {
		action = entry.ID
	}
	if action == "" {
		action = "event"
	}
	return action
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
	return val
}
