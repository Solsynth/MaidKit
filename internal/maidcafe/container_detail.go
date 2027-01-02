package maidcafe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ContainerInspect is one container's parsed runtime inspect object. Both the
// daemon's /containers/:id/inspect route and the SSH `inspect --format
// '{{json .}}'` path answer with the runtime's own document, so one parser
// serves both.
type ContainerInspect struct {
	ID            string
	Name          string
	Image         string
	State         string
	Status        string
	Created       string
	StartedAt     string
	FinishedAt    string
	ExitCode      *int
	Platform      string
	RestartPolicy string
	NetworkMode   string
	WorkingDir    string
	User          string
	Entrypoint    []string
	Command       []string
	Env           []string
	Ports         []string
	Binds         []string
	Mounts        []string
	Labels        map[string]string
	Networks      []string
	RawJSON       string
}

// IsRunning reports whether the container is up (including paused).
func (in ContainerInspect) IsRunning() bool {
	value := strings.ToLower(in.State)
	return strings.Contains(value, "running") || value == "up" || strings.Contains(value, "paused")
}

// IsPaused reports whether the container is paused.
func (in ContainerInspect) IsPaused() bool {
	return strings.Contains(strings.ToLower(in.State), "paused")
}

// RerunCommand reconstructs a best-effort `runtime run -d` command from the
// inspect object, covering the options the run form and common production
// setups use.
func (in ContainerInspect) RerunCommand(runtime string) string {
	parts := []string{runtime, "run", "-d"}
	name := strings.TrimPrefix(in.Name, "/")
	if name != "" {
		parts = append(parts, "--name", name)
	}
	if in.RestartPolicy != "" && in.RestartPolicy != "no" {
		parts = append(parts, "--restart", in.RestartPolicy)
	}
	if in.NetworkMode != "" && in.NetworkMode != "default" && in.NetworkMode != "bridge" {
		parts = append(parts, "--network", in.NetworkMode)
	}
	if in.User != "" {
		parts = append(parts, "--user", in.User)
	}
	if in.WorkingDir != "" {
		parts = append(parts, "-w", in.WorkingDir)
	}
	for _, port := range in.Ports {
		parts = append(parts, "-p", port)
	}
	for _, bind := range in.Binds {
		parts = append(parts, "-v", bind)
	}
	for _, variable := range in.Env {
		if strings.HasPrefix(variable, "PATH=") {
			continue
		}
		parts = append(parts, "-e", variable)
	}
	for key, value := range in.Labels {
		if strings.HasPrefix(key, "com.docker.compose.") || strings.HasPrefix(key, "io.podman.compose.") {
			continue
		}
		parts = append(parts, "--label", key+"="+value)
	}
	if in.Image != "" {
		parts = append(parts, in.Image)
	} else {
		parts = append(parts, "<image>")
	}
	parts = append(parts, in.Command...)
	for i, part := range parts {
		parts[i] = shellQuoteToken(part)
	}
	return strings.Join(parts, " ")
}

func shellQuoteToken(value string) string {
	if value != "" && safeShellToken(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func safeShellToken(value string) bool {
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("_./:@%+=,-", r):
		default:
			return false
		}
	}
	return true
}

// ParseContainerInspect reads a runtime inspect object.
func ParseContainerInspect(raw map[string]any) ContainerInspect {
	state := asMap(raw["State"])
	config := asMap(raw["Config"])
	hostConfig := asMap(raw["HostConfig"])
	networkSettings := asMap(raw["NetworkSettings"])
	restart := asMap(hostConfig["RestartPolicy"])
	name := strings.TrimPrefix(stringOr(raw["Name"]), "/")

	in := ContainerInspect{
		ID:            stringOr(raw["Id"]),
		Name:          name,
		Image:         firstNonEmpty(stringOr(config["Image"]), stringOr(raw["Image"])),
		Created:       stringOr(raw["Created"]),
		StartedAt:     stringOr(state["StartedAt"]),
		FinishedAt:    stringOr(state["FinishedAt"]),
		Platform:      firstNonEmpty(stringOr(raw["Platform"]), stringOr(config["Platform"])),
		RestartPolicy: firstNonEmpty(stringOr(restart["Name"]), "no"),
		NetworkMode:   firstNonEmpty(stringOr(hostConfig["NetworkMode"]), "default"),
		WorkingDir:    stringOr(config["WorkingDir"]),
		User:          stringOr(config["User"]),
		Labels:        map[string]string{},
		RawJSON:       "",
	}
	stateName := firstNonEmpty(stringOr(state["Status"]), stringOr(state["status"]))
	in.State = stateName
	if exit, ok := intOrNil(state["ExitCode"]); ok {
		v := exit
		in.ExitCode = &v
	}
	statusParts := []string{}
	if stateName != "" {
		statusParts = append(statusParts, stateName)
	}
	if msg := stringOr(state["Error"]); msg != "" {
		statusParts = append(statusParts, msg)
	}
	if in.ExitCode != nil && stateName != "running" {
		statusParts = append(statusParts, fmt.Sprintf("exit %d", *in.ExitCode))
	}
	in.Status = strings.Join(statusParts, " · ")
	if in.Status == "" {
		in.Status = stateName
	}

	for _, item := range asList(config["Env"]) {
		if s := stringOr(item); s != "" {
			in.Env = append(in.Env, s)
		}
	}
	for _, item := range asList(config["Entrypoint"]) {
		in.Entrypoint = append(in.Entrypoint, stringOr(item))
	}
	for _, item := range asList(config["Cmd"]) {
		in.Command = append(in.Command, stringOr(item))
	}
	for _, item := range asList(hostConfig["Binds"]) {
		in.Binds = append(in.Binds, stringOr(item))
	}
	for _, item := range asList(raw["Mounts"]) {
		mount := asMap(item)
		source := stringOr(mount["Source"])
		destination := stringOr(mount["Destination"])
		if source == "" || destination == "" {
			continue
		}
		mode := stringOr(mount["Mode"])
		if mode == "" {
			in.Mounts = append(in.Mounts, source+":"+destination)
		} else {
			in.Mounts = append(in.Mounts, source+":"+destination+":"+mode)
		}
	}
	for containerPort, rawBindings := range asMap(hostConfig["PortBindings"]) {
		bindings := asList(rawBindings)
		containerOnly := strings.SplitN(containerPort, "/", 2)[0]
		if len(bindings) == 0 {
			in.Ports = append(in.Ports, containerOnly)
			continue
		}
		for _, binding := range bindings {
			bm := asMap(binding)
			hostIP := stringOr(bm["HostIp"])
			hostPort := stringOr(bm["HostPort"])
			switch {
			case hostPort == "":
				in.Ports = append(in.Ports, containerOnly)
			case hostIP == "" || hostIP == "0.0.0.0" || hostIP == "::":
				in.Ports = append(in.Ports, hostPort+":"+containerOnly)
			default:
				in.Ports = append(in.Ports, hostIP+":"+hostPort+":"+containerOnly)
			}
		}
	}
	for key, value := range asMap(config["Labels"]) {
		in.Labels[key] = stringOr(value)
	}
	for key := range asMap(networkSettings["Networks"]) {
		in.Networks = append(in.Networks, key)
	}
	if len(in.Binds) == 0 && len(in.Mounts) > 0 {
		in.Binds = append([]string(nil), in.Mounts...)
	}
	return in
}

// ParseContainerInspectJSON decodes the raw object `docker|podman inspect
// --format '{{json .}}'` prints and parses it.
func ParseContainerInspectJSON(data []byte) (ContainerInspect, error) {
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return ContainerInspect{}, fmt.Errorf("maidcafe: decode inspect: %w", err)
	}
	in := ParseContainerInspect(obj)
	in.RawJSON = strings.TrimSpace(string(data))
	return in, nil
}

// ContainerStats is one container's live resource sample, normalized across
// the daemon's JSON payload and the runtime's tab-separated stats line.
type ContainerStats struct {
	ID              string
	Name            string
	CPUPercent      *float64
	MemUsage        string
	MemPercent      *float64
	MemUsedBytes    *int64
	MemLimitBytes   *int64
	NetIO           string
	NetRxBytes      *int64
	NetTxBytes      *int64
	BlockIO         string
	BlockReadBytes  *int64
	BlockWriteBytes *int64
	PIDs            *int
}

// ParseContainerStats decodes GET /api/v1/containers/:id/stats.
func ParseContainerStats(raw map[string]any) ContainerStats {
	name := strings.TrimPrefix(stringOr(raw["name"]), "/")
	stats := ContainerStats{
		ID:              stringOr(raw["container"]),
		Name:            name,
		CPUPercent:      float64OrNil(raw["cpu_percent"]),
		MemPercent:      float64OrNil(raw["memory_percent"]),
		MemUsedBytes:    int64Ptr(raw["memory_usage_bytes"]),
		MemLimitBytes:   int64Ptr(raw["memory_limit_bytes"]),
		NetRxBytes:      int64Ptr(raw["network_input_bytes"]),
		NetTxBytes:      int64Ptr(raw["network_output_bytes"]),
		BlockReadBytes:  int64Ptr(raw["block_input_bytes"]),
		BlockWriteBytes: int64Ptr(raw["block_output_bytes"]),
	}
	if pids, ok := intOrNil(raw["pids"]); ok {
		v := pids
		stats.PIDs = &v
	}
	if stats.MemUsedBytes != nil || stats.MemLimitBytes != nil {
		stats.MemUsage = FormatStatBytes(stats.MemUsedBytes) + " / " + FormatStatBytes(stats.MemLimitBytes)
	}
	if stats.NetRxBytes != nil || stats.NetTxBytes != nil {
		stats.NetIO = FormatStatBytes(stats.NetRxBytes) + " / " + FormatStatBytes(stats.NetTxBytes)
	}
	if stats.BlockReadBytes != nil || stats.BlockWriteBytes != nil {
		stats.BlockIO = FormatStatBytes(stats.BlockReadBytes) + " / " + FormatStatBytes(stats.BlockWriteBytes)
	}
	return stats
}

// FormatStatBytes formats a stat measurement the way the stats row does
// (binary units, one decimal, an em dash when the runtime could not read it).
func FormatStatBytes(bytes *int64) string {
	if bytes == nil {
		return "—"
	}
	v := *bytes
	switch {
	case v >= 1<<30:
		return strconv.FormatFloat(float64(v)/(1<<30), 'f', 1, 64) + " GB"
	case v >= 1<<20:
		return strconv.FormatFloat(float64(v)/(1<<20), 'f', 1, 64) + " MB"
	case v >= 1<<10:
		return strconv.FormatFloat(float64(v)/(1<<10), 'f', 1, 64) + " KB"
	default:
		return fmt.Sprintf("%d B", v)
	}
}

// ContainerLogLine is one captured log line from the daemon's tail.
type ContainerLogLine struct {
	Timestamp *time.Time
	Line      string
}

// ContainerLogs is the decoded GET /api/v1/containers/:id/logs payload.
type ContainerLogs struct {
	Lines []ContainerLogLine
}

// ParseContainerLogs reads the `lines` array of a daemon log payload.
func ParseContainerLogs(raw map[string]any) ContainerLogs {
	var out ContainerLogs
	for _, entry := range asList(raw["lines"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		line := ContainerLogLine{Line: stringOr(m["line"])}
		if ts := stringOr(m["ts"]); ts != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				local := parsed.Local()
				line.Timestamp = &local
			}
		}
		out.Lines = append(out.Lines, line)
	}
	return out
}

// ContainerInspect fetches one container's inspect object from the daemon.
func (c *Client) ContainerInspect(ctx context.Context, id string) (ContainerInspect, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/containers/"+url.PathEscape(id)+"/inspect")
	if err != nil {
		return ContainerInspect{}, err
	}
	obj, ok := raw["inspect"].(map[string]any)
	if !ok {
		return ContainerInspect{}, errors.New("maidcafe: the daemon returned no inspect payload")
	}
	in := ParseContainerInspect(obj)
	if data, err := json.Marshal(obj); err == nil {
		in.RawJSON = string(data)
	}
	return in, nil
}

// ContainerStats fetches one container's live resource sample from the daemon.
func (c *Client) ContainerStats(ctx context.Context, id string) (ContainerStats, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/containers/"+url.PathEscape(id)+"/stats")
	if err != nil {
		return ContainerStats{}, err
	}
	return ParseContainerStats(raw), nil
}

// ContainerLogs fetches one container's log tail from the daemon. source is
// "captured" (the daemon's disk-backed tail) or "runtime"; lines is bounded by
// the daemon's ring.
func (c *Client) ContainerLogs(ctx context.Context, id, source string, lines int) (ContainerLogs, error) {
	if strings.TrimSpace(source) == "" {
		source = "captured"
	}
	if lines <= 0 {
		lines = 200
	}
	path := "/api/v1/containers/" + url.PathEscape(id) + "/logs?source=" +
		url.QueryEscape(source) + "&lines=" + strconv.Itoa(lines)
	raw, err := c.GetRaw(ctx, path)
	if err != nil {
		return ContainerLogs{}, err
	}
	return ParseContainerLogs(raw), nil
}

// --- tolerant decoding helpers shared by the detail parsers ---

func asMap(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func asList(value any) []any {
	if list, ok := value.([]any); ok {
		return list
	}
	return nil
}

func stringOr(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", v)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func intOrNil(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, false
		}
		n, err := strconv.Atoi(trimmed)
		if err != nil {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

func int64Ptr(value any) *int64 {
	switch v := value.(type) {
	case int:
		n := int64(v)
		return &n
	case int64:
		n := v
		return &n
	case float64:
		n := int64(v)
		return &n
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		n, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return nil
		}
		return &n
	default:
		return nil
	}
}

func float64OrNil(value any) *float64 {
	switch v := value.(type) {
	case float64:
		f := v
		return &f
	case int:
		f := float64(v)
		return &f
	case int64:
		f := float64(v)
		return &f
	case string:
		trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "%"))
		if trimmed == "" || trimmed == "--" {
			return nil
		}
		f, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return nil
		}
		return &f
	default:
		return nil
	}
}
