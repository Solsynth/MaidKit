package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/ui"
)

// serverStats is one SSH-collected reading of a host.
type serverStats struct {
	Load1, Load5, Load15 float64
	CPUCount             int
	MemTotalKB           int64
	MemAvailableKB       int64
	SwapTotalKB          int64
	SwapFreeKB           int64
	Uptime               time.Duration
	UpdatedAt            time.Time
}

// serverInfo is the latest snapshot for one server's card.
type serverInfo struct {
	Stats   *serverStats
	System  string
	Latency time.Duration
	Updated time.Time
}

// serverMetric holds one server's live connection state and readings. The
// fields are signals so cards follow them, and the worker goroutine posts
// updates to the main thread.
type serverMetric struct {
	status *ui.Signal[string] // disconnected | connecting | connected | failed
	detail *ui.Signal[string]
	info   *ui.Signal[*serverInfo]

	cancel context.CancelFunc
	gen    int
}

// metricFor returns the metric state for serverID, creating it if needed.
func (a *App) metricFor(id int64) *serverMetric {
	if a.metrics == nil {
		a.metrics = map[int64]*serverMetric{}
	}
	if m, ok := a.metrics[id]; ok {
		return m
	}
	m := &serverMetric{
		status: ui.NewSignal("disconnected"),
		detail: ui.NewSignal(""),
		info:   ui.NewSignal[*serverInfo](nil),
	}
	a.metrics[id] = m
	return m
}

const serverMetricsCommand = `LC_ALL=C sh -c 'cat /proc/loadavg; echo ---; cat /proc/meminfo; echo ---; cat /proc/uptime; echo ---; uname -srm; echo ---; if [ -r /etc/os-release ]; then . /etc/os-release; printf "%s" "$PRETTY_NAME"; fi'`

// connectMetrics starts a background SSH connection for server and begins
// collecting its load, memory and uptime.
func (a *App) connectMetrics(server model.Server) {
	if a.store == nil || server.ConnectionType != model.ConnectionSSH || !a.prefs.Snapshot().ServerMetricsEnabled {
		return
	}
	m := a.metricFor(server.ID)
	if m.status.Peek() == "connecting" || m.status.Peek() == "connected" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.gen++
	gen := m.gen
	m.cancel = cancel
	m.status.Set("connecting")
	m.detail.Set("Establishing SSH session…")
	m.info.Set(nil)

	go func() {
		dialCtx, dialCancel := context.WithTimeout(ctx, 30*time.Second)
		conn, err := a.dialer().connect(dialCtx, server)
		dialCancel()
		if err != nil {
			a.post(func() {
				if m.gen != gen || ctx.Err() != nil {
					return
				}
				m.cancel = nil
				m.status.Set("failed")
				m.detail.Set(err.Error())
				a.recordConnection(server, false, err.Error())
			})
			return
		}
		defer conn.Close()
		if ctx.Err() != nil {
			return
		}
		interval := time.Duration(a.prefs.Snapshot().FocusedDetailInterval) * time.Second
		if interval < time.Second {
			interval = 3 * time.Second
		}
		first := true
		for {
			started := time.Now()
			stats, system, fetchErr := fetchServerInfo(ctx, conn, server)
			elapsed := time.Since(started)
			if fetchErr != nil {
				if ctx.Err() != nil {
					return
				}
				a.post(func() {
					if m.gen != gen || ctx.Err() != nil {
						return
					}
					m.cancel = nil
					m.status.Set("failed")
					m.detail.Set(fetchErr.Error())
					_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
						Kind: model.HistoryConnection, ServerID: &server.ID,
						ServerName: server.Name, Title: "Disconnected",
						Detail: fetchErr.Error(), Success: false,
					})
					a.refreshHistory()
				})
				return
			}
			info := &serverInfo{Stats: stats, System: system, Latency: elapsed, Updated: time.Now()}
			wasFirst := first
			first = false
			a.post(func() {
				if m.gen != gen || ctx.Err() != nil {
					return
				}
				m.info.Set(info)
				m.status.Set("connected")
				m.detail.Set("")
				if wasFirst {
					_ = a.store.MarkConnected(a.ctx, server.ID)
					_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
						Kind: model.HistoryConnection, ServerID: &server.ID,
						ServerName: server.Name, Title: "Connected",
						Detail: server.AddressLabel(false), Success: true,
					})
					a.refreshHistory()
					if servers, err := a.store.ListServers(a.ctx); err == nil {
						a.servers.Set(servers)
					}
				}
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}()
}

func (a *App) recordConnection(server model.Server, ok bool, detail string) {
	title := "Connected"
	if !ok {
		title = "Connection failed"
	}
	_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
		Kind: model.HistoryConnection, ServerID: &server.ID,
		ServerName: server.Name, Title: title, Detail: detail, Success: ok,
	})
	a.refreshHistory()
}

// disconnectMetrics stops a server's background connection.
func (a *App) disconnectMetrics(id int64) {
	m, ok := a.metrics[id]
	if !ok {
		return
	}
	m.gen++
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.status.Set("disconnected")
	m.detail.Set("")
	m.info.Set(nil)
}

// closeAllMetrics stops every background metrics connection, for locking or
// replacing the vault.
func (a *App) closeAllMetrics() {
	for id := range a.metrics {
		a.disconnectMetrics(id)
	}
}

// refreshMetrics reconnects server for a fresh reading.
func (a *App) refreshMetrics(server model.Server) {
	a.disconnectMetrics(server.ID)
	a.connectMetrics(server)
}

// fetchServerInfo runs one command on the host and parses its readings.
func fetchServerInfo(ctx context.Context, conn *sshx.Conn, server model.Server) (*serverStats, string, error) {
	out, err := conn.Run(ctx, serverMetricsCommand)
	if err != nil {
		return nil, "", err
	}
	stats, system := parseServerMetrics(out)
	if !server.CollectStats {
		stats = nil
	}
	if !server.CollectSystemInfo {
		system = ""
	}
	return stats, system, nil
}

func parseServerMetrics(output string) (*serverStats, string) {
	sections := strings.Split(output, "\n---\n")
	for i := range sections {
		sections[i] = strings.TrimSpace(sections[i])
	}
	get := func(i int) string {
		if i < len(sections) {
			return sections[i]
		}
		return ""
	}
	stats := &serverStats{}
	if fields := strings.Fields(get(0)); len(fields) >= 3 {
		stats.Load1, _ = strconv.ParseFloat(fields[0], 64)
		stats.Load5, _ = strconv.ParseFloat(fields[1], 64)
		stats.Load15, _ = strconv.ParseFloat(fields[2], 64)
		if len(fields) >= 4 {
			// The fourth field is running/total processes.
			if a, b, ok := strings.Cut(fields[3], "/"); ok {
				_, _ = fmt.Sscanf(a, "%d", &stats.CPUCount)
				_ = b
			}
		}
	}
	for _, line := range strings.Split(get(1), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(strings.TrimSpace(value))
		if len(fields) == 0 {
			continue
		}
		n, _ := strconv.ParseInt(fields[0], 10, 64)
		switch strings.TrimSpace(key) {
		case "MemTotal":
			stats.MemTotalKB = n
		case "MemAvailable":
			stats.MemAvailableKB = n
		case "SwapTotal":
			stats.SwapTotalKB = n
		case "SwapFree":
			stats.SwapFreeKB = n
		}
	}
	if fields := strings.Fields(get(2)); len(fields) > 0 {
		if secs, err := strconv.ParseFloat(fields[0], 64); err == nil {
			stats.Uptime = time.Duration(secs * float64(time.Second))
		}
	}
	kernel := ""
	if fields := strings.Fields(get(3)); len(fields) >= 2 {
		kernel = fields[1]
	}
	distro := get(4)
	system := strings.TrimSpace(strings.Join(nonEmpty(distro, kernel), " · "))
	return stats, system
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}

// --- formatting for server cards ---

func formatUptime(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

func formatBytes(kb int64) string {
	if kb <= 0 {
		return "0 MB"
	}
	bytes := float64(kb) * 1024
	const mb = 1024 * 1024
	const gb = mb * 1024
	if bytes >= gb {
		return fmt.Sprintf("%.1f GB", bytes/gb)
	}
	return fmt.Sprintf("%.0f MB", bytes/mb)
}

func loadTone(load float64) int {
	if load >= 4 {
		return 2
	}
	if load >= 2 {
		return 1
	}
	return 0
}

func memoryTone(ratio float64) int {
	if ratio >= 0.90 {
		return 2
	}
	if ratio >= 0.75 {
		return 1
	}
	return 0
}

func latencyTone(ms int64) int {
	if ms >= 250 {
		return 2
	}
	if ms >= 100 {
		return 1
	}
	return 0
}
