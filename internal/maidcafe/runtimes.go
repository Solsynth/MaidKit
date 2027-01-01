package maidcafe

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RuntimeKinds is the fixed daemon runtime order shared with the Flutter app.
var RuntimeKinds = []string{"java", "dotnet", "python", "node", "deno", "go", "ruby", "php"}

// IsRuntimeKind reports whether raw names a supported runtime kind.
func IsRuntimeKind(raw string) bool {
	for _, kind := range RuntimeKinds {
		if kind == raw {
			return true
		}
	}
	return false
}

// RuntimeProcessInfo is one process row in a runtime or watched-process group.
type RuntimeProcessInfo struct {
	PID     int
	User    string
	CPUPct  float64
	MemPct  float64
	RSSKB   int64
	Threads *int
	Command string
}

// JavaJvmInfo is one JVM row reported by the daemon's java runtime detail.
type JavaJvmInfo struct {
	PID        int
	MainClass  string
	OldPercent *float64
	YGC        *int
	FGC        *int
	GCTSeconds *float64
	Error      string
}

// JavaRuntimeInfo is the java runtime's JDK/JVM detail block.
type JavaRuntimeInfo struct {
	JDKAvailable bool
	JDKError     string
	JVMs         []JavaJvmInfo
}

// RuntimeGroup is one runtime kind's processes and availability state.
type RuntimeGroup struct {
	Kind      string
	Available bool
	Error     string
	Processes []RuntimeProcessInfo
	Java      *JavaRuntimeInfo
}

// WatchedProcessGroup is one user-defined daemon watcher.
type WatchedProcessGroup struct {
	Name      string
	Available bool
	Error     string
	Processes []RuntimeProcessInfo
}

// RuntimeSnapshot is the decoded /api/v1/runtimes payload or SSH fallback.
type RuntimeSnapshot struct {
	Groups      []RuntimeGroup
	Watched     []WatchedProcessGroup
	CollectedAt time.Time
}

// ProcessHistorySample is one recorded usage sample for a watched process.
type ProcessHistorySample struct {
	Name         string
	Timestamp    time.Time
	CPUPct       float64
	RSSKB        int64
	ProcessCount int
	Threads      *int
}

// ProcessHistory is the decoded /api/v1/process-history response.
type ProcessHistory struct {
	Name    string
	Samples []ProcessHistorySample
}

// PackageOpResult mirrors the daemon's executionResponse for native operations.
type PackageOpResult struct {
	OK       bool
	ExitCode int
	Stdout   string
	Stderr   string
}

// EnsureSuccess returns an error carrying the daemon's stderr when the
// operation failed.
func (r PackageOpResult) EnsureSuccess() error {
	if r.OK {
		return nil
	}
	detail := strings.TrimSpace(r.Stderr)
	if detail == "" {
		detail = fmt.Sprintf("the operation failed with exit code %d", r.ExitCode)
	}
	return fmt.Errorf("%s", detail)
}

// ParsePackageOpResult decodes a daemon executionResponse.
func ParsePackageOpResult(raw map[string]any) PackageOpResult {
	if raw == nil {
		return PackageOpResult{}
	}
	res := PackageOpResult{}
	if ok, isBool := raw["ok"].(bool); isBool {
		res.OK = ok
	}
	if code, ok := asInt(raw["exit_code"]); ok {
		res.ExitCode = code
	}
	if s, ok := raw["stdout"].(string); ok {
		res.Stdout = s
	}
	if s, ok := raw["stderr"].(string); ok {
		res.Stderr = s
	}
	return res
}

// PackageActionBody builds the body of a /api/v1/packages/<verb> request.
// Only install/remove name a package, and only when non-empty.
func PackageActionBody(verb, name string) map[string]any {
	if verb != "install" && verb != "remove" {
		return map[string]any{}
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return map[string]any{}
	}
	return map[string]any{"name": trimmed}
}

// PackageAction runs one native package operation through the daemon's
// helper routing (POST /api/v1/packages/<verb>, signed).
func (c *Client) PackageAction(ctx context.Context, verb, name string) (*PackageOpResult, error) {
	switch verb {
	case "refresh", "upgrade", "install", "remove":
	default:
		return nil, fmt.Errorf("maidcafe: unsupported package verb %q", verb)
	}
	raw, err := c.PostSigned(ctx, "/api/v1/packages/"+verb, PackageActionBody(verb, name))
	if err != nil {
		return nil, err
	}
	res := ParsePackageOpResult(raw)
	return &res, nil
}

// Runtimes fetches GET /api/v1/runtimes and parses the runtime snapshot.
func (c *Client) Runtimes(ctx context.Context) (*RuntimeSnapshot, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/runtimes")
	if err != nil {
		return nil, err
	}
	snap := ParseMaidCafeRuntimes(raw)
	return &snap, nil
}

// WatchedProcesses fetches GET /api/v1/watched-processes.
func (c *Client) WatchedProcesses(ctx context.Context) ([]WatchedProcessGroup, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/watched-processes")
	if err != nil {
		return nil, err
	}
	return parseWatchedGroups(raw["watched"]), nil
}

// AddWatchedProcess registers a watched process name on the daemon.
func (c *Client) AddWatchedProcess(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("watched process name is required")
	}
	_, err := c.PostSigned(ctx, "/api/v1/watched-processes", map[string]any{"name": name})
	return err
}

// RemoveWatchedProcess removes a watched process name from the daemon.
func (c *Client) RemoveWatchedProcess(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("watched process name is required")
	}
	_, err := c.Delete(ctx, "/api/v1/watched-processes/"+url.PathEscape(name))
	return err
}

// ProcessHistory fetches recorded usage samples for a watched process.
func (c *Client) ProcessHistory(ctx context.Context, name string, limit int) (*ProcessHistory, error) {
	if limit <= 0 {
		limit = 500
	}
	path := "/api/v1/process-history?name=" + url.QueryEscape(name) + "&limit=" + strconv.Itoa(limit)
	raw, err := c.GetRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	hist := ParseMaidCafeProcessHistory(raw)
	return &hist, nil
}

// ParseRuntimeProcessesOutput parses GNU (with nlwp) or BSD (without) ps rows.
func ParseRuntimeProcessesOutput(output string, hasThreads bool) []RuntimeProcessInfo {
	minFields := 6
	if hasThreads {
		minFields = 7
	}
	var processes []RuntimeProcessInfo
	for _, rawLine := range strings.Split(output, "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) < minFields {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		cpu, err := strconv.ParseFloat(fields[2], 64)
		if err != nil {
			continue
		}
		mem, err := strconv.ParseFloat(fields[3], 64)
		if err != nil {
			continue
		}
		rss, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil {
			continue
		}
		p := RuntimeProcessInfo{
			PID:    pid,
			User:   fields[1],
			CPUPct: cpu,
			MemPct: mem,
			RSSKB:  rss,
		}
		if hasThreads {
			threads, err := strconv.Atoi(fields[5])
			if err != nil {
				continue
			}
			p.Threads = &threads
			p.Command = strings.Join(fields[6:], " ")
		} else {
			p.Command = strings.Join(fields[5:], " ")
		}
		processes = append(processes, p)
	}
	return processes
}

// GroupRuntimeProcesses splits runtime rows into fixed-order groups, capping
// each group at 50 processes.
func GroupRuntimeProcesses(entries []RuntimeProcessInfo) []RuntimeGroup {
	groups := make([]RuntimeGroup, 0, len(RuntimeKinds))
	for _, kind := range RuntimeKinds {
		var matching []RuntimeProcessInfo
		for _, entry := range entries {
			if len(matching) >= 50 {
				break
			}
			comm := strings.SplitN(entry.Command, " ", 2)[0]
			if strings.HasPrefix(comm, kind) {
				matching = append(matching, entry)
			}
		}
		group := RuntimeGroup{
			Kind:      kind,
			Available: len(matching) > 0,
			Processes: matching,
		}
		if len(matching) == 0 {
			group.Error = "no " + kind + " processes found"
		}
		groups = append(groups, group)
	}
	return groups
}

// JpsEntry is one parsed `jps -l` row.
type JpsEntry struct {
	PID       int
	MainClass string
}

// ParseJpsOutput parses `jps -l` rows, skipping non-numeric first columns.
func ParseJpsOutput(output string) []JpsEntry {
	var jvms []JpsEntry
	for _, rawLine := range strings.Split(output, "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) == 0 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		mainClass := ""
		if len(fields) > 1 {
			mainClass = strings.Join(fields[1:], " ")
		}
		jvms = append(jvms, JpsEntry{PID: pid, MainClass: mainClass})
	}
	return jvms
}

// JstatGcutil is one parsed `jstat -gcutil` row.
type JstatGcutil struct {
	OldPercent float64
	YGC        int
	FGC        int
	GCTSeconds float64
}

// ParseJstatGcutilOutput parses one `jstat -gcutil <pid>` data row.
func ParseJstatGcutilOutput(output string) *JstatGcutil {
	for _, rawLine := range strings.Split(output, "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) < 11 {
			continue
		}
		old, err := strconv.ParseFloat(fields[3], 64)
		if err != nil {
			continue
		}
		ygc, err := strconv.Atoi(fields[6])
		if err != nil {
			continue
		}
		fgc, err := strconv.Atoi(fields[8])
		if err != nil {
			continue
		}
		gct, err := strconv.ParseFloat(fields[10], 64)
		if err != nil {
			continue
		}
		return &JstatGcutil{OldPercent: old, YGC: ygc, FGC: fgc, GCTSeconds: gct}
	}
	return nil
}

func mapValue(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func boolValue(v any, fallback bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return fallback
}

// ParseMaidCafeRuntimes is the tolerant parse of /api/v1/runtimes: malformed
// groups are skipped, unknown runtime names ignored, availability defaults to
// true, and a missing java key leaves java info nil.
func ParseMaidCafeRuntimes(raw map[string]any) RuntimeSnapshot {
	snap := RuntimeSnapshot{CollectedAt: time.Now()}
	if raw == nil {
		return snap
	}
	if list, ok := raw["runtimes"].([]any); ok {
		for _, item := range list {
			obj := mapValue(item)
			if obj == nil {
				continue
			}
			kind := stringValue(obj["runtime"])
			if !IsRuntimeKind(kind) {
				continue
			}
			group := RuntimeGroup{
				Kind:      kind,
				Available: boolValue(obj["available"], true),
				Error:     stringValue(obj["error"]),
				Processes: parseRuntimeProcesses(obj["processes"]),
			}
			if jm := mapValue(obj["java"]); jm != nil {
				java := &JavaRuntimeInfo{JDKAvailable: true}
				if jdk := mapValue(jm["jdk"]); jdk != nil {
					java.JDKAvailable = boolValue(jdk["available"], true)
					java.JDKError = stringValue(jdk["error"])
				}
				if jvms, ok := jm["jvms"].([]any); ok {
					for _, rawJvm := range jvms {
						jvmObj := mapValue(rawJvm)
						if jvmObj == nil {
							continue
						}
						pid, hasPID := asInt(jvmObj["pid"])
						if !hasPID {
							continue
						}
						jvm := JavaJvmInfo{
							PID:       pid,
							MainClass: stringValue(jvmObj["main_class"]),
							Error:     stringValue(jvmObj["error"]),
						}
						if v, ok := asFloat(jvmObj["old_percent"]); ok {
							jvm.OldPercent = &v
						}
						if v, ok := asInt(jvmObj["ygc"]); ok {
							jvm.YGC = &v
						}
						if v, ok := asInt(jvmObj["fgc"]); ok {
							jvm.FGC = &v
						}
						if v, ok := asFloat(jvmObj["gct_seconds"]); ok {
							jvm.GCTSeconds = &v
						}
						java.JVMs = append(java.JVMs, jvm)
					}
				}
				group.Java = java
			}
			snap.Groups = append(snap.Groups, group)
		}
	}
	snap.Watched = parseWatchedGroups(raw["watched"])
	return snap
}

func parseRuntimeProcesses(raw any) []RuntimeProcessInfo {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	var processes []RuntimeProcessInfo
	for _, item := range list {
		obj := mapValue(item)
		if obj == nil {
			continue
		}
		pid, hasPID := asInt(obj["pid"])
		user := stringValue(obj["user"])
		if !hasPID || user == "" {
			continue
		}
		p := RuntimeProcessInfo{
			PID:     pid,
			User:    user,
			CPUPct:  floatOrZero(obj["cpu_percent"]),
			MemPct:  floatOrZero(obj["memory_percent"]),
			RSSKB:   int64OrZero(obj["rss_kb"]),
			Command: stringValue(obj["command"]),
		}
		if v, ok := asInt(obj["threads"]); ok {
			p.Threads = &v
		}
		processes = append(processes, p)
	}
	return processes
}

func parseWatchedGroups(raw any) []WatchedProcessGroup {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	var watched []WatchedProcessGroup
	for _, item := range list {
		obj := mapValue(item)
		if obj == nil {
			continue
		}
		name := stringValue(obj["name"])
		if name == "" {
			continue
		}
		watched = append(watched, WatchedProcessGroup{
			Name:      name,
			Available: boolValue(obj["available"], true),
			Error:     stringValue(obj["error"]),
			Processes: parseRuntimeProcesses(obj["processes"]),
		})
	}
	return watched
}

func floatOrZero(v any) float64 {
	if f, ok := asFloat(v); ok {
		return f
	}
	return 0
}

func int64OrZero(v any) int64 {
	if n, ok := asInt64(v); ok {
		return n
	}
	return 0
}

// ParseMaidCafeProcessHistory is the tolerant parse of /api/v1/process-history.
func ParseMaidCafeProcessHistory(raw map[string]any) ProcessHistory {
	hist := ProcessHistory{}
	if raw == nil {
		return hist
	}
	hist.Name = stringValue(raw["name"])
	list, ok := raw["samples"].([]any)
	if !ok {
		return hist
	}
	for _, item := range list {
		obj := mapValue(item)
		if obj == nil {
			continue
		}
		tsRaw, _ := obj["ts"].(string)
		var ts time.Time
		if tsRaw != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, tsRaw); err == nil {
				ts = parsed
			} else if parsed, err := time.Parse(time.RFC3339, tsRaw); err == nil {
				ts = parsed
			}
		}
		cpu, hasCPU := asFloat(obj["cpu_percent"])
		rss, hasRSS := asInt64(obj["rss_kb"])
		count, hasCount := asInt64(obj["process_count"])
		if ts.IsZero() || !hasCPU || !hasRSS || !hasCount {
			continue
		}
		sample := ProcessHistorySample{
			Name:         stringValue(obj["name"]),
			Timestamp:    ts,
			CPUPct:       cpu,
			RSSKB:        rss,
			ProcessCount: int(count),
		}
		if v, ok := asInt(obj["threads"]); ok {
			sample.Threads = &v
		}
		hist.Samples = append(hist.Samples, sample)
	}
	return hist
}
