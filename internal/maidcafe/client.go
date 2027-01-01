// Package maidcafe talks to a MaidCafe host daemon over HTTP/HTTPS (directly
// or through an SSH local TCP port forward) and parses its metrics, health,
// processes, and config payloads.
package maidcafe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/sshx"
)

// DefaultPort is the stock MaidCafe daemon HTTP listen port on 127.0.0.1.
const DefaultPort = 8747

// Transport describes how a Client reaches the MaidCafe daemon.
type Transport string

const (
	TransportHTTPS        Transport = "https"
	TransportHTTPSOverSSH Transport = "https_over_ssh"
)

// Label returns the short UI label matching the Flutter app's specs badge.
func (t Transport) Label() string {
	switch t {
	case TransportHTTPSOverSSH:
		return "HTTPS via SSH"
	default:
		return "HTTPS"
	}
}

// ErrUnauthorized is returned when the daemon rejects the API secret (401).
var ErrUnauthorized = errors.New("maidcafe: unauthorized (401)")

// ErrRouteMissing is returned when the daemon responds 404 without a JSON error.
var ErrRouteMissing = errors.New("maidcafe: endpoint not supported (404)")

// Client speaks to one MaidCafe daemon endpoint.
type Client struct {
	BaseURL   string
	Secret    string
	Transport Transport
	Version   string

	http    *http.Client
	forward *sshx.Forward
}

// OpenDirect opens a Client at baseURL (e.g. "https://host:8747" or a local
// daemon URL) and verifies it with GET /health.
func OpenDirect(ctx context.Context, baseURL, secret string) (*Client, error) {
	c := &Client{
		BaseURL:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Secret:    strings.TrimSpace(secret),
		Transport: TransportHTTPS,
		http: &http.Client{
			Timeout: 8 * time.Second,
		},
	}
	if err := c.ProbeHealth(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

// OpenOverSSH forwards remotePort on 127.0.0.1 through conn and opens a Client
// against the local forwarded listener. Closing the Client closes the forward.
func OpenOverSSH(ctx context.Context, conn *sshx.Conn, remotePort int, secret string) (*Client, error) {
	if remotePort <= 0 {
		remotePort = DefaultPort
	}
	fwd, err := conn.ForwardLocal("127.0.0.1:0", fmt.Sprintf("127.0.0.1:%d", remotePort))
	if err != nil {
		return nil, err
	}
	c := &Client{
		BaseURL:   "http://" + fwd.Addr(),
		Secret:    strings.TrimSpace(secret),
		Transport: TransportHTTPSOverSSH,
		http: &http.Client{
			Timeout: 8 * time.Second,
		},
		forward: fwd,
	}
	if err := c.ProbeHealth(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

// Close releases any SSH local forward owned by this client.
func (c *Client) Close() error {
	if c == nil || c.forward == nil {
		return nil
	}
	err := c.forward.Close()
	c.forward = nil
	return err
}

// ForwardAddr returns the local forwarded bind address when this client rides
// an SSH forward, or "" for direct connections.
func (c *Client) ForwardAddr() string {
	if c == nil || c.forward == nil {
		return ""
	}
	return c.forward.Addr()
}

// ProbeHealth calls the unauthenticated GET /health endpoint and records the
// daemon version if present.
func (c *Client) ProbeHealth(ctx context.Context) error {
	var raw map[string]any
	if err := c.getJSON(ctx, "/health", false, &raw); err != nil {
		return err
	}
	if v, ok := raw["version"].(string); ok {
		c.Version = strings.TrimSpace(v)
	}
	return nil
}

// Metrics is one decoded /api/v1/metrics reading.
type Metrics struct {
	CPUPercent      *float64
	Load1           float64
	Load5           float64
	Load15          float64
	CPUCount        int
	MemTotalKB      int64
	MemAvailableKB  int64
	SwapTotalKB     int64
	SwapFreeKB      int64
	DiskTotalKB     int64
	DiskAvailableKB int64
	Disks           []model.DiskUsage
	NetRxBytes      int64
	NetTxBytes      int64
	NetRxBps        *float64
	NetTxBps        *float64
	Uptime          time.Duration
	Health          *model.ServerHealth
	SentAt          time.Time
}

// Metrics fetches GET /api/v1/metrics.
func (c *Client) Metrics(ctx context.Context) (*Metrics, error) {
	var raw map[string]any
	if err := c.getJSON(ctx, "/api/v1/metrics", true, &raw); err != nil {
		return nil, err
	}
	m := ParseMetrics(raw)
	if m == nil {
		return nil, errors.New("maidcafe: empty metrics payload")
	}
	return m, nil
}

// HealthCheck is one scored dimension from GET /api/v1/health.
type HealthCheck struct {
	Name    string
	Status  string // ok | warning | critical
	Score   float64
	Value   float64
	Unit    string
	Warn    float64
	Crit    float64
	Detail  string
	Skipped bool
}

// HealthReport is the decoded GET /api/v1/health response.
type HealthReport struct {
	Health      *model.ServerHealth
	HostID      string
	EvaluatedAt time.Time
	Checks      []HealthCheck
}

// HealthReport fetches GET /api/v1/health.
func (c *Client) HealthReport(ctx context.Context) (*HealthReport, error) {
	var raw map[string]any
	if err := c.getJSON(ctx, "/api/v1/health", true, &raw); err != nil {
		return nil, err
	}
	return ParseHealthReport(raw), nil
}

// Process is one host process entry from GET /api/v1/processes.
type Process struct {
	PID     int
	User    string
	CPUPct  float64
	MemPct  float64
	RSSKB   int64
	Command string
}

// Processes fetches GET /api/v1/processes.
func (c *Client) Processes(ctx context.Context) ([]Process, error) {
	var raw map[string]any
	if err := c.getJSON(ctx, "/api/v1/processes?limit=0", true, &raw); err != nil {
		return nil, err
	}
	return ParseProcesses(raw), nil
}

func (c *Client) getJSON(ctx context.Context, path string, auth bool, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if auth && c.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.Secret)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode == http.StatusNotFound {
		var errObj map[string]any
		if json.Unmarshal(body, &errObj) != nil || errObj["error"] == nil {
			return ErrRouteMissing
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("maidcafe: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("maidcafe: decode %s: %w", path, err)
	}
	return nil
}

// ParseMetrics converts a raw /api/v1/metrics JSON map into Metrics. Returns
// nil when the payload has no usable host fields.
func ParseMetrics(raw map[string]any) *Metrics {
	if raw == nil {
		return nil
	}
	cpuCount, hasCPU := asInt(raw["cpu_count"])
	load1, hasLoad := asFloat(raw["load1"])
	memTotalBytes, hasMem := asInt64(raw["memory_total_bytes"])
	memUsedBytes, hasMemUsed := asInt64(raw["memory_used_bytes"])
	uptimeSecs, hasUptime := asInt64(raw["uptime_seconds"])
	if !hasCPU && !hasLoad && !hasMem && !hasUptime {
		return nil
	}
	m := &Metrics{
		Load1:    load1,
		CPUCount: cpuCount,
		SentAt:   time.Now(),
	}
	if v, ok := asFloat(raw["cpu_percent"]); ok {
		m.CPUPercent = &v
	}
	if v, ok := asFloat(raw["load5"]); ok {
		m.Load5 = v
	}
	if v, ok := asFloat(raw["load15"]); ok {
		m.Load15 = v
	}
	if hasMem && memTotalBytes > 0 {
		m.MemTotalKB = memTotalBytes / 1024
		if hasMemUsed {
			avail := memTotalBytes - memUsedBytes
			if avail < 0 {
				avail = 0
			}
			m.MemAvailableKB = avail / 1024
		}
	}
	if v, ok := asInt64(raw["swap_total_kb"]); ok {
		m.SwapTotalKB = v
	}
	if v, ok := asInt64(raw["swap_free_kb"]); ok {
		m.SwapFreeKB = v
	}
	m.Disks = parseDisks(raw["disks"])
	if v, ok := asInt64(raw["disk_total_kb"]); ok {
		m.DiskTotalKB = v
	}
	if v, ok := asInt64(raw["disk_available_kb"]); ok {
		m.DiskAvailableKB = v
	}
	if m.DiskTotalKB == 0 && len(m.Disks) > 0 {
		root := rootDisk(m.Disks)
		m.DiskTotalKB = root.TotalKB
		m.DiskAvailableKB = root.AvailableKB
	}
	if v, ok := asInt64(raw["net_rx_bytes"]); ok {
		m.NetRxBytes = v
	}
	if v, ok := asInt64(raw["net_tx_bytes"]); ok {
		m.NetTxBytes = v
	}
	if v, ok := asFloat(raw["net_rx_bps"]); ok {
		m.NetRxBps = &v
	}
	if v, ok := asFloat(raw["net_tx_bps"]); ok {
		m.NetTxBps = &v
	}
	if hasUptime && uptimeSecs > 0 {
		m.Uptime = time.Duration(uptimeSecs) * time.Second
	}
	if score, ok := asInt(raw["health_score"]); ok {
		status, _ := raw["health_status"].(string)
		m.Health = model.ParseServerHealth(&score, status)
	}
	if s, ok := raw["sent_at"].(string); ok && s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			m.SentAt = t
		}
	}
	return m
}

// ParseHealthReport decodes a /api/v1/health response.
func ParseHealthReport(raw map[string]any) *HealthReport {
	if raw == nil {
		return nil
	}
	score, ok := asInt(raw["score"])
	status, _ := raw["status"].(string)
	var health *model.ServerHealth
	if ok {
		health = model.ParseServerHealth(&score, status)
	}
	rep := &HealthReport{
		Health: health,
	}
	if id, ok := raw["host_id"].(string); ok {
		rep.HostID = id
	}
	if s, ok := raw["evaluated_at"].(string); ok {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			rep.EvaluatedAt = t
		}
	}
	if list, ok := raw["checks"].([]any); ok {
		for _, item := range list {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := obj["name"].(string)
			st, _ := obj["status"].(string)
			if name == "" || st == "" {
				continue
			}
			sc, _ := asFloat(obj["score"])
			val, _ := asFloat(obj["value"])
			warn, _ := asFloat(obj["warn"])
			crit, _ := asFloat(obj["crit"])
			unit, _ := obj["unit"].(string)
			detail, _ := obj["detail"].(string)
			skipped, _ := obj["skipped"].(bool)
			rep.Checks = append(rep.Checks, HealthCheck{
				Name:    name,
				Status:  strings.ToLower(strings.TrimSpace(st)),
				Score:   sc,
				Value:   val,
				Unit:    unit,
				Warn:    warn,
				Crit:    crit,
				Detail:  detail,
				Skipped: skipped,
			})
		}
	}
	return rep
}

// ParseProcesses decodes a /api/v1/processes response.
func ParseProcesses(raw map[string]any) []Process {
	if raw == nil {
		return nil
	}
	list, ok := raw["processes"].([]any)
	if !ok {
		return nil
	}
	out := make([]Process, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		pid, _ := asInt(obj["pid"])
		user, _ := obj["user"].(string)
		cpu, _ := asFloat(obj["cpu_percent"])
		mem, _ := asFloat(obj["memory_percent"])
		rss, _ := asInt64(obj["rss_kb"])
		cmd, _ := obj["command"].(string)
		if cmd == "" {
			cmd, _ = obj["name"].(string)
		}
		out = append(out, Process{
			PID:     pid,
			User:    user,
			CPUPct:  cpu,
			MemPct:  mem,
			RSSKB:   rss,
			Command: cmd,
		})
	}
	return out
}

func parseDisks(raw any) []model.DiskUsage {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]model.DiskUsage, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		mount, _ := obj["mount"].(string)
		if mount == "" {
			continue
		}
		fs, _ := obj["filesystem"].(string)
		total, _ := asInt64(obj["total_kb"])
		avail, _ := asInt64(obj["available_kb"])
		out = append(out, model.DiskUsage{
			Mount:       mount,
			Filesystem:  fs,
			TotalKB:     total,
			AvailableKB: avail,
		})
	}
	return out
}

func rootDisk(disks []model.DiskUsage) model.DiskUsage {
	for _, d := range disks {
		if d.Mount == "/" {
			return d
		}
	}
	return disks[0]
}

// ConfigProbe holds the listen port and API secret discovered from
// /etc/maidcafe/config.toml over SSH.
type ConfigProbe struct {
	Port   int
	Secret string
}

// ProbeConfigOverSSH reads /etc/maidcafe/config.toml on the remote host (if
// readable) and extracts the daemon's listen port and API secret.
func ProbeConfigOverSSH(ctx context.Context, conn *sshx.Conn) (*ConfigProbe, error) {
	if conn == nil {
		return nil, errors.New("maidcafe: no SSH connection")
	}
	out, err := conn.Run(ctx, `cat /etc/maidcafe/config.toml 2>/dev/null || true`)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, errors.New("maidcafe: config not found")
	}
	return ParseConfigTOML(out), nil
}

var (
	reListen        = regexp.MustCompile(`(?m)^\s*listen\s*=\s*"([^"]+)"`)
	reMetricsSecret = regexp.MustCompile(`(?m)^\s*metricsSecret\s*=\s*"([^"]*)"`)
)

// ParseConfigTOML leniently extracts listen port and metricsSecret from a
// MaidCafe config.toml file.
func ParseConfigTOML(text string) *ConfigProbe {
	p := &ConfigProbe{Port: DefaultPort}
	if m := reListen.FindStringSubmatch(text); len(m) == 2 {
		addr := strings.TrimSpace(m[1])
		if idx := strings.LastIndex(addr, ":"); idx >= 0 {
			if port, err := strconv.Atoi(strings.TrimSpace(addr[idx+1:])); err == nil && port > 0 && port <= 65535 {
				p.Port = port
			}
		}
	}
	if m := reMetricsSecret.FindStringSubmatch(text); len(m) == 2 {
		p.Secret = strings.TrimSpace(m[1])
	}
	return p
}

func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	case int64:
		return int(x), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	default:
		return 0, false
	}
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(x), true
	case int:
		return int64(x), true
	case int64:
		return x, true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
