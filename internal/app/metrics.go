package app

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/ui"
)

const activityHistoryLimit = 60

// serverStats is one collected reading of a host, whether from MaidCafe or SSH.
type serverStats struct {
	Load1, Load5, Load15 float64
	CPUCount             int
	CPUPercent           *float64
	MemTotalKB           int64
	MemAvailableKB       int64
	SwapTotalKB          int64
	SwapFreeKB           int64
	DiskTotalKB          int64
	DiskAvailableKB      int64
	Disks                []model.DiskUsage
	NetRxBytes           int64
	NetTxBytes           int64
	NetRxBps             *float64
	NetTxBps             *float64
	Uptime               time.Duration
	Health               *model.ServerHealth
	UpdatedAt            time.Time
}

// activitySample is one chart point for the Server Detail Page's Activity tab.
type activitySample struct {
	At          time.Time
	CPUPercent  float64
	HasCPU      bool
	Load1       float64
	CPUCount    int
	MemUsedKB   int64
	MemTotalKB  int64
	SwapUsedKB  int64
	SwapTotalKB int64
	NetRxBps    float64
	NetTxBps    float64
	HasNet      bool
	Uptime      time.Duration
}

// serverInfo is the latest snapshot for one server's card and detail view.
type serverInfo struct {
	Stats       *serverStats
	System      string
	Latency     time.Duration
	Updated     time.Time
	FromDaemon  bool
	SourceLabel string // "", "HTTPS", "HTTPS via SSH"
	DaemonURL   string
	DaemonVer   string
}

// portForwardItem is one active SSH port forward for a server.
type portForwardItem struct {
	ID         string
	BindAddr   string
	TargetAddr string
	System     bool // true for internal MaidCafe tunnel
	Label      string
	Direction  model.PortForwardDirection
	Kind       model.PortForwardKind
	Spec       string
	closer     io.Closer
}

// serverMetric holds one server's live connection state, MaidCafe client,
// SSH connection, activity history, and active port forwards.
type serverMetric struct {
	status       *ui.Signal[string] // disconnected | connecting | connected | failed
	sshConnected *ui.Signal[bool]
	detail       *ui.Signal[string]
	info         *ui.Signal[*serverInfo]
	history      *ui.Signal[[]activitySample]
	forwards     *ui.Signal[[]portForwardItem]

	mu     sync.Mutex
	conn   *sshx.Conn
	daemon *maidcafe.Client
	cancel context.CancelFunc
	gen    int
	fwdSeq int
}

func (m *serverMetric) setConn(c *sshx.Conn) {
	m.mu.Lock()
	m.conn = c
	m.mu.Unlock()
}

func (m *serverMetric) getConn() *sshx.Conn {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conn
}

func (m *serverMetric) setDaemon(c *maidcafe.Client) {
	m.mu.Lock()
	old := m.daemon
	m.daemon = c
	m.mu.Unlock()
	if old != nil && old != c {
		_ = old.Close()
	}
}

func (m *serverMetric) getDaemon() *maidcafe.Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.daemon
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
		status:       ui.NewSignal("disconnected"),
		sshConnected: ui.NewSignal(false),
		detail:       ui.NewSignal(""),
		info:         ui.NewSignal[*serverInfo](nil),
		history:      ui.NewSignalFunc[[]activitySample](nil, nil),
		forwards:     ui.NewSignalFunc[[]portForwardItem](nil, nil),
	}
	a.metrics[id] = m
	return m
}

// serverMetricsCommand collects load, meminfo, uptime, uname, os-release,
// nproc, /proc/stat (first cpu line), df -Pk, and /proc/net/dev in one exec.
const serverMetricsCommand = `LC_ALL=C sh -c 'cat /proc/loadavg 2>/dev/null; echo ---; cat /proc/meminfo 2>/dev/null; echo ---; cat /proc/uptime 2>/dev/null; echo ---; uname -srm 2>/dev/null; echo ---; if [ -r /etc/os-release ]; then . /etc/os-release; printf "%s" "$PRETTY_NAME"; fi; echo ""; echo ---; nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo 2>/dev/null; echo ---; head -n 1 /proc/stat 2>/dev/null; echo ---; df -Pk -x tmpfs -x devtmpfs -x squashfs 2>/dev/null || df -Pk / 2>/dev/null; echo ---; cat /proc/net/dev 2>/dev/null'`

const serverSystemInfoCommand = `LC_ALL=C sh -c 'uname -srm 2>/dev/null; echo ---; if [ -r /etc/os-release ]; then . /etc/os-release; printf "%s" "$PRETTY_NAME"; fi'`

// startDirectMaidCafePolls starts background MaidCafe polling for any server
// that has a direct MaidCafe endpoint (non-loopback override or maidcafe type).
func (a *App) startDirectMaidCafePolls(servers []model.Server) {
	if a.store == nil || !a.prefs.Snapshot().ServerMetricsEnabled {
		return
	}
	for _, srv := range servers {
		if !srv.CollectStats {
			continue
		}
		if srv.MaidCafeDirectEndpoint() == "" {
			continue
		}
		m := a.metricFor(srv.ID)
		if m.status.Peek() == "connecting" || m.status.Peek() == "connected" {
			continue
		}
		a.pollDirectMaidCafe(srv)
	}
}

// pollDirectMaidCafe polls a server's direct MaidCafe endpoint without SSH.
func (a *App) pollDirectMaidCafe(server model.Server) {
	if a.store == nil || !a.prefs.Snapshot().ServerMetricsEnabled {
		return
	}
	endpoint := server.MaidCafeDirectEndpoint()
	if endpoint == "" {
		return
	}
	m := a.metricFor(server.ID)
	ctx, cancel := context.WithCancel(context.Background())
	m.gen++
	gen := m.gen
	m.cancel = cancel

	secret, _ := a.store.MaidCafeSecretFor(a.ctx, server)

	go func() {
		client, err := maidcafe.OpenDirect(ctx, endpoint, secret)
		if err != nil {
			a.post(func() {
				if m.gen != gen || ctx.Err() != nil {
					return
				}
				m.cancel = nil
			})
			return
		}
		m.setDaemon(client)
		defer func() {
			m.setDaemon(nil)
			_ = client.Close()
		}()

		interval := time.Duration(a.prefs.Snapshot().FocusedDetailInterval) * time.Second
		if interval < time.Second {
			interval = 3 * time.Second
		}
		var prevRx, prevTx int64
		var prevAt time.Time
		for {
			mc, err := client.Metrics(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				a.post(func() {
					if m.gen != gen || ctx.Err() != nil {
						return
					}
					m.cancel = nil
					if !m.sshConnected.Peek() {
						m.status.Set("disconnected")
					}
				})
				return
			}
			now := time.Now()
			stats := statsFromMaidCafe(mc, &prevRx, &prevTx, &prevAt, now)
			sample := sampleFromStats(stats, now)
			info := &serverInfo{
				Stats:       stats,
				Updated:     now,
				FromDaemon:  true,
				SourceLabel: client.Transport.Label(),
				DaemonURL:   client.BaseURL,
				DaemonVer:   client.Version,
			}
			a.post(func() {
				if m.gen != gen || ctx.Err() != nil {
					return
				}
				// Preserve existing system info & latency if already known.
				if cur := m.info.Peek(); cur != nil {
					if info.System == "" {
						info.System = cur.System
					}
					if m.sshConnected.Peek() {
						info.Latency = cur.Latency
					}
				}
				m.info.Set(info)
				m.status.Set("connected")
				m.detail.Set("")
				appendActivitySample(m, sample)
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}()
}

// connectMetrics starts a background SSH connection for server and begins
// collecting its stats (preferring MaidCafe direct or over SSH forward, with
// SSH command fallback).
func (a *App) connectMetrics(server model.Server) {
	if a.store == nil || !a.prefs.Snapshot().ServerMetricsEnabled {
		return
	}
	if server.ConnectionType == model.ConnectionMaidCafe {
		a.pollDirectMaidCafe(server)
		return
	}
	if server.ConnectionType != model.ConnectionSSH {
		return
	}
	m := a.metricFor(server.ID)
	if m.status.Peek() == "connecting" || m.sshConnected.Peek() {
		return
	}
	// Cancel any direct-only poll so the SSH-backed loop owns the lifecycle.
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.gen++
	gen := m.gen
	m.cancel = cancel
	m.status.Set("connecting")
	m.detail.Set("Establishing SSH session…")

	storedSecret, _ := a.store.MaidCafeSecretFor(a.ctx, server)
	sudoPassword := ""
	if cred, err := a.store.CredentialForServer(a.ctx, server); err == nil && cred.Type == model.CredentialPassword && cred.Password != nil {
		sudoPassword = *cred.Password
	}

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
				m.sshConnected.Set(false)
				m.status.Set("failed")
				m.detail.Set(err.Error())
				a.recordConnection(server, false, err.Error())
			})
			return
		}
		m.setConn(conn)
		defer func() {
			m.setConn(nil)
			m.setDaemon(nil)
			a.closeUserForwards(m)
			_ = conn.Close()
		}()
		if ctx.Err() != nil {
			return
		}
		a.post(func() {
			if m.gen != gen || ctx.Err() != nil {
				return
			}
			a.startAutoPortForwards(server)
		})

		// Try to establish a MaidCafe client (direct override first, else SSH forward).
		var mcClient *maidcafe.Client
		var lastDaemonAttempt time.Time
		tryOpenDaemon := func() {
			lastDaemonAttempt = time.Now()
			mcClient = openMaidCafeForServerWithSudo(ctx, conn, server, storedSecret, sudoPassword)
			if mcClient != nil {
				m.setDaemon(mcClient)
				a.post(func() {
					if m.gen != gen || ctx.Err() != nil {
						return
					}
					a.syncSystemForwardRow(m, mcClient, server)
				})
			}
		}
		if server.CollectStats || server.MaidCafeDaemonID != nil || server.MaidCafeTerminalPort != nil || server.MaidCafeTerminalURL != nil {
			tryOpenDaemon()
		}

		// Fetch static system info once when MaidCafe is driving stats.
		var cachedSystem string
		var sshLatency time.Duration
		if mcClient != nil && server.CollectSystemInfo {
			started := time.Now()
			if out, err := conn.Run(ctx, serverSystemInfoCommand); err == nil {
				sshLatency = time.Since(started)
				cachedSystem = parseSystemInfoOnly(out)
			}
		}

		interval := time.Duration(a.prefs.Snapshot().FocusedDetailInterval) * time.Second
		if interval < time.Second {
			interval = 3 * time.Second
		}
		first := true
		var prevCPUIdle, prevCPUTotal int64
		var prevRx, prevTx int64
		var prevAt time.Time

		for {
			var info *serverInfo
			var sample activitySample
			now := time.Now()

			if mcClient == nil && (server.CollectStats || server.MaidCafeDaemonID != nil || server.MaidCafeTerminalPort != nil || server.MaidCafeTerminalURL != nil) {
				if time.Since(lastDaemonAttempt) >= 30*time.Second {
					tryOpenDaemon()
				}
			}

			if mcClient != nil && server.CollectStats {
				started := time.Now()
				mc, err := mcClient.Metrics(ctx)
				elapsed := time.Since(started)
				if err == nil {
					if sshLatency == 0 {
						sshLatency = elapsed
					}
					stats := statsFromMaidCafe(mc, &prevRx, &prevTx, &prevAt, now)
					sample = sampleFromStats(stats, now)
					info = &serverInfo{
						Stats:       stats,
						System:      cachedSystem,
						Latency:     sshLatency,
						Updated:     now,
						FromDaemon:  true,
						SourceLabel: mcClient.Transport.Label(),
						DaemonURL:   mcClient.BaseURL,
						DaemonVer:   mcClient.Version,
					}
				} else {
					// Daemon stopped answering; drop it and fall back to SSH.
					m.setDaemon(nil)
					_ = mcClient.Close()
					mcClient = nil
					a.post(func() { a.syncSystemForwardRow(m, nil, server) })
				}
			}

			if info == nil {
				started := time.Now()
				stats, system, cpuIdle, cpuTotal, fetchErr := fetchServerInfo(ctx, conn, server, prevCPUIdle, prevCPUTotal, prevRx, prevTx, prevAt, now)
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
						m.sshConnected.Set(false)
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
				if cpuTotal > 0 {
					prevCPUIdle, prevCPUTotal = cpuIdle, cpuTotal
				}
				if stats != nil && (stats.NetRxBytes > 0 || stats.NetTxBytes > 0) {
					prevRx, prevTx, prevAt = stats.NetRxBytes, stats.NetTxBytes, now
				}
				if stats != nil {
					sample = sampleFromStats(stats, now)
				}
				info = &serverInfo{
					Stats:   stats,
					System:  system,
					Latency: elapsed,
					Updated: now,
				}
			}

			wasFirst := first
			first = false
			a.post(func() {
				if m.gen != gen || ctx.Err() != nil {
					return
				}
				m.info.Set(info)
				m.sshConnected.Set(true)
				m.status.Set("connected")
				m.detail.Set("")
				if info.Stats != nil {
					appendActivitySample(m, sample)
				}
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

// ensureMaidCafeDaemon returns the server's active MaidCafe client, opening
// a direct connection or SSH local port forward lazily if one is not open yet.
func (a *App) ensureMaidCafeDaemon(ctx context.Context, server model.Server, m *serverMetric) *maidcafe.Client {
	if m == nil {
		return nil
	}
	if mc := m.getDaemon(); mc != nil {
		return mc
	}
	conn := m.getConn()
	if conn == nil {
		return nil
	}
	storedSecret := ""
	sudoPassword := ""
	if a.store != nil {
		storedSecret, _ = a.store.MaidCafeSecretFor(a.ctx, server)
		if cred, err := a.store.CredentialForServer(a.ctx, server); err == nil && cred.Type == model.CredentialPassword && cred.Password != nil {
			sudoPassword = *cred.Password
		}
	}
	mc := openMaidCafeForServerWithSudo(ctx, conn, server, storedSecret, sudoPassword)
	if mc == nil {
		return nil
	}
	m.setDaemon(mc)
	a.post(func() { a.syncSystemForwardRow(m, mc, server) })
	return mc
}

// openMaidCafeForServer tries a direct MaidCafe override first, then opens a
// local SSH port forward to the host's MaidCafe daemon. Returns nil when no
// MaidCafe daemon is reachable.
func openMaidCafeForServer(ctx context.Context, conn *sshx.Conn, server model.Server, storedSecret string) *maidcafe.Client {
	return openMaidCafeForServerWithSudo(ctx, conn, server, storedSecret, "")
}

func openMaidCafeForServerWithSudo(ctx context.Context, conn *sshx.Conn, server model.Server, storedSecret, sudoPassword string) *maidcafe.Client {
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	var probed *maidcafe.ConfigProbe
	loadProbe := func() *maidcafe.ConfigProbe {
		if probed != nil {
			return probed
		}
		if cfg, err := maidcafe.ProbeConfigOverSSHWithPassword(probeCtx, conn, sudoPassword); err == nil && cfg != nil {
			probed = cfg
		}
		return probed
	}
	applySecrets := func(c *maidcafe.Client, cfg *maidcafe.ConfigProbe) {
		if c == nil || cfg == nil {
			return
		}
		if c.TerminalSecret == "" {
			c.TerminalSecret = cfg.TerminalSecret
		}
		if c.AgentSecret == "" {
			c.AgentSecret = cfg.AgentSecret
		}
		if c.FilesSecret == "" {
			c.FilesSecret = cfg.FilesSecret
		}
	}

	if direct := server.MaidCafeDirectEndpoint(); direct != "" {
		log.Printf("maidcafe: server %q trying direct endpoint %s", server.Name, direct)
		if c, err := maidcafe.OpenDirect(probeCtx, direct, storedSecret); err == nil {
			if _, err := c.Metrics(probeCtx); err == nil {
				if cfg := loadProbe(); cfg != nil {
					applySecrets(c, cfg)
				}
				log.Printf("maidcafe: server %q connected via direct endpoint %s", server.Name, direct)
				return c
			} else {
				log.Printf("maidcafe: server %q direct endpoint %s metrics failed: %v", server.Name, direct, err)
			}
			_ = c.Close()
		} else {
			log.Printf("maidcafe: server %q direct endpoint %s failed: %v; falling back to SSH forward", server.Name, direct, err)
		}
	}

	port := server.MaidCafeForwardPort()
	secret := storedSecret
	if port == 0 || secret == "" {
		if cfg := loadProbe(); cfg != nil {
			if port == 0 {
				port = cfg.Port
			}
			if secret == "" {
				secret = cfg.Secret
			}
		} else {
			log.Printf("maidcafe: server %q config probe returned nil (storedPort=%d)", server.Name, port)
		}
	}
	if port == 0 {
		port = maidcafe.DefaultPort
	}
	log.Printf("maidcafe: server %q opening SSH forward to 127.0.0.1:%d (hasSecret=%t)", server.Name, port, secret != "")
	c, err := maidcafe.OpenOverSSH(probeCtx, conn, port, secret)
	if err != nil {
		log.Printf("maidcafe: server %q initial SSH forward to port %d failed: %v", server.Name, port, err)
		// Stale stored port/secret: re-probe config.toml over SSH and retry once.
		if cfg := loadProbe(); cfg != nil {
			retryPort := cfg.Port
			if retryPort <= 0 {
				retryPort = maidcafe.DefaultPort
			}
			retrySecret := cfg.Secret
			if retrySecret == "" {
				retrySecret = secret
			}
			if retryPort != port || retrySecret != secret {
				log.Printf("maidcafe: server %q retrying SSH forward with probed port=%d", server.Name, retryPort)
				if c2, err2 := maidcafe.OpenOverSSH(probeCtx, conn, retryPort, retrySecret); err2 == nil {
					c = c2
					err = nil
				} else {
					log.Printf("maidcafe: server %q retry SSH forward failed: %v", server.Name, err2)
				}
			}
		}
	}
	if err != nil || c == nil {
		log.Printf("maidcafe: server %q daemon not reachable", server.Name)
		return nil
	}
	if _, err := c.Metrics(probeCtx); err != nil {
		log.Printf("maidcafe: server %q forwarded daemon metrics check failed: %v", server.Name, err)
		_ = c.Close()
		return nil
	}
	applySecrets(c, probed)
	log.Printf("maidcafe: server %q connected via SSH forward %s", server.Name, c.BaseURL)
	return c
}

func statsFromMaidCafe(mc *maidcafe.Metrics, prevRx, prevTx *int64, prevAt *time.Time, now time.Time) *serverStats {
	rxBps := mc.NetRxBps
	txBps := mc.NetTxBps
	if (rxBps == nil || txBps == nil) && !prevAt.IsZero() && (mc.NetRxBytes > 0 || mc.NetTxBytes > 0) {
		secs := now.Sub(*prevAt).Seconds()
		if secs > 0 {
			if mc.NetRxBytes >= *prevRx {
				v := float64(mc.NetRxBytes-*prevRx) / secs
				rxBps = &v
			}
			if mc.NetTxBytes >= *prevTx {
				v := float64(mc.NetTxBytes-*prevTx) / secs
				txBps = &v
			}
		}
	}
	if mc.NetRxBytes > 0 || mc.NetTxBytes > 0 {
		*prevRx, *prevTx, *prevAt = mc.NetRxBytes, mc.NetTxBytes, now
	}
	return &serverStats{
		Load1:           mc.Load1,
		Load5:           mc.Load5,
		Load15:          mc.Load15,
		CPUCount:        mc.CPUCount,
		CPUPercent:      mc.CPUPercent,
		MemTotalKB:      mc.MemTotalKB,
		MemAvailableKB:  mc.MemAvailableKB,
		SwapTotalKB:     mc.SwapTotalKB,
		SwapFreeKB:      mc.SwapFreeKB,
		DiskTotalKB:     mc.DiskTotalKB,
		DiskAvailableKB: mc.DiskAvailableKB,
		Disks:           mc.Disks,
		NetRxBytes:      mc.NetRxBytes,
		NetTxBytes:      mc.NetTxBytes,
		NetRxBps:        rxBps,
		NetTxBps:        txBps,
		Uptime:          mc.Uptime,
		Health:          mc.Health,
		UpdatedAt:       mc.SentAt,
	}
}

func sampleFromStats(st *serverStats, now time.Time) activitySample {
	s := activitySample{
		At:          now,
		Load1:       st.Load1,
		CPUCount:    st.CPUCount,
		MemTotalKB:  st.MemTotalKB,
		SwapTotalKB: st.SwapTotalKB,
		Uptime:      st.Uptime,
	}
	if st.CPUPercent != nil {
		s.CPUPercent = *st.CPUPercent
		s.HasCPU = true
	}
	if st.MemTotalKB > 0 && st.MemAvailableKB <= st.MemTotalKB {
		s.MemUsedKB = st.MemTotalKB - st.MemAvailableKB
	}
	if st.SwapTotalKB > 0 && st.SwapFreeKB <= st.SwapTotalKB {
		s.SwapUsedKB = st.SwapTotalKB - st.SwapFreeKB
	}
	if st.NetRxBps != nil || st.NetTxBps != nil {
		s.HasNet = true
		if st.NetRxBps != nil {
			s.NetRxBps = *st.NetRxBps
		}
		if st.NetTxBps != nil {
			s.NetTxBps = *st.NetTxBps
		}
	}
	return s
}

func appendActivitySample(m *serverMetric, sample activitySample) {
	cur := m.history.Peek()
	next := make([]activitySample, 0, len(cur)+1)
	next = append(next, cur...)
	next = append(next, sample)
	if len(next) > activityHistoryLimit {
		next = next[len(next)-activityHistoryLimit:]
	}
	m.history.Set(next)
}

func (a *App) syncSystemForwardRow(m *serverMetric, mc *maidcafe.Client, server model.Server) {
	cur := m.forwards.Peek()
	next := make([]portForwardItem, 0, len(cur)+1)
	for _, it := range cur {
		if !it.System {
			next = append(next, it)
		}
	}
	if mc != nil && mc.ForwardAddr() != "" {
		port := server.MaidCafeForwardPort()
		if port == 0 {
			port = maidcafe.DefaultPort
		}
		next = append([]portForwardItem{{
			ID:         "maidcafe-system",
			BindAddr:   mc.ForwardAddr(),
			TargetAddr: fmt.Sprintf("127.0.0.1:%d", port),
			System:     true,
			Label:      "MaidCafe daemon",
			Direction:  model.ForwardLocal,
			Kind:       model.ForwardTCP,
		}}, next...)
	}
	m.forwards.Set(next)
}

// startUserPortForward opens a user-configured local SSH port forward on an
// active server connection.
func (a *App) startUserPortForward(serverID int64, bindAddr, targetAddr string) error {
	bindHost, bindPort, err := net.SplitHostPort(strings.TrimSpace(bindAddr))
	if err != nil || strings.TrimSpace(bindAddr) == "" {
		bindHost, bindPort = "127.0.0.1", "0"
	}
	port, _ := strconv.Atoi(bindPort)
	targetHost, targetPortText, err := net.SplitHostPort(strings.TrimSpace(targetAddr))
	if err != nil {
		return fmt.Errorf("invalid target %q: %w", targetAddr, err)
	}
	targetPort, err := strconv.Atoi(targetPortText)
	if err != nil || targetPort <= 0 {
		return fmt.Errorf("invalid target port in %q", targetAddr)
	}
	return a.startPortForward(serverID, model.PortForwardConfig{
		Direction: model.ForwardLocal, Kind: model.ForwardTCP,
		BindHost: bindHost, BindPort: port,
		TargetHost: targetHost, TargetPort: targetPort,
	})
}

// stopUserPortForward closes and removes one user-created port forward.
func (a *App) stopUserPortForward(serverID int64, id string) {
	m := a.metricFor(serverID)
	cur := m.forwards.Peek()
	next := make([]portForwardItem, 0, len(cur))
	for _, it := range cur {
		if it.ID == id && !it.System {
			if it.closer != nil {
				_ = it.closer.Close()
			}
			continue
		}
		next = append(next, it)
	}
	m.forwards.Set(next)
}

func (a *App) closeUserForwards(m *serverMetric) {
	cur := m.forwards.Peek()
	for _, it := range cur {
		if it.closer != nil {
			_ = it.closer.Close()
		}
	}
	a.post(func() {
		m.forwards.Set(nil)
	})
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
	m.setDaemon(nil)
	m.sshConnected.Set(false)
	m.status.Set("disconnected")
	m.detail.Set("")
	m.info.Set(nil)
	m.history.Set(nil)
	m.forwards.Set(nil)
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
func fetchServerInfo(
	ctx context.Context,
	conn *sshx.Conn,
	server model.Server,
	prevCPUIdle, prevCPUTotal, prevRx, prevTx int64,
	prevAt, now time.Time,
) (*serverStats, string, int64, int64, error) {
	out, err := conn.Run(ctx, serverMetricsCommand)
	if err != nil {
		return nil, "", 0, 0, err
	}
	stats, system, cpuIdle, cpuTotal := parseServerMetricsFull(out)
	if stats != nil {
		if prevCPUTotal > 0 && cpuTotal > prevCPUTotal {
			idleDelta := cpuIdle - prevCPUIdle
			totalDelta := cpuTotal - prevCPUTotal
			if totalDelta > 0 {
				pct := (1.0 - float64(idleDelta)/float64(totalDelta)) * 100.0
				if pct < 0 {
					pct = 0
				}
				if pct > 100 {
					pct = 100
				}
				stats.CPUPercent = &pct
			}
		}
		if !prevAt.IsZero() && (stats.NetRxBytes > 0 || stats.NetTxBytes > 0) {
			secs := now.Sub(prevAt).Seconds()
			if secs > 0 {
				if stats.NetRxBytes >= prevRx {
					v := float64(stats.NetRxBytes-prevRx) / secs
					stats.NetRxBps = &v
				}
				if stats.NetTxBytes >= prevTx {
					v := float64(stats.NetTxBytes-prevTx) / secs
					stats.NetTxBps = &v
				}
			}
		}
		stats.UpdatedAt = now
	}
	if !server.CollectStats {
		stats = nil
	}
	if !server.CollectSystemInfo {
		system = ""
	}
	return stats, system, cpuIdle, cpuTotal, nil
}

func parseSystemInfoOnly(output string) string {
	sections := strings.Split(output, "\n---\n")
	for i := range sections {
		sections[i] = strings.TrimSpace(sections[i])
	}
	kernel := ""
	if len(sections) > 0 {
		if fields := strings.Fields(sections[0]); len(fields) >= 2 {
			kernel = fields[1]
		}
	}
	distro := ""
	if len(sections) > 1 {
		distro = sections[1]
	}
	return strings.TrimSpace(strings.Join(nonEmpty(distro, kernel), " · "))
}

func parseServerMetrics(output string) (*serverStats, string) {
	stats, system, _, _ := parseServerMetricsFull(output)
	return stats, system
}

func parseServerMetricsFull(output string) (*serverStats, string, int64, int64) {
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

	// Section 5: nproc
	if n, err := strconv.Atoi(strings.TrimSpace(get(5))); err == nil && n > 0 {
		stats.CPUCount = n
	}

	// Section 6: /proc/stat first line ("cpu user nice system idle iowait ...")
	var cpuIdle, cpuTotal int64
	if fields := strings.Fields(get(6)); len(fields) >= 5 && fields[0] == "cpu" {
		for i := 1; i < len(fields); i++ {
			v, _ := strconv.ParseInt(fields[i], 10, 64)
			cpuTotal += v
			if i == 4 || i == 5 { // idle + iowait
				cpuIdle += v
			}
		}
	}

	// Section 7: df -Pk
	if dfOut := get(7); dfOut != "" {
		lines := strings.Split(dfOut, "\n")
		for i := 1; i < len(lines); i++ {
			fields := strings.Fields(lines[i])
			if len(fields) < 6 {
				continue
			}
			total, err1 := strconv.ParseInt(fields[1], 10, 64)
			avail, err2 := strconv.ParseInt(fields[3], 10, 64)
			if err1 != nil || err2 != nil || total <= 0 {
				continue
			}
			mount := fields[5]
			d := model.DiskUsage{
				Mount:       mount,
				Filesystem:  fields[0],
				TotalKB:     total,
				AvailableKB: avail,
			}
			stats.Disks = append(stats.Disks, d)
			if mount == "/" {
				stats.DiskTotalKB = total
				stats.DiskAvailableKB = avail
			}
		}
		if stats.DiskTotalKB == 0 && len(stats.Disks) > 0 {
			stats.DiskTotalKB = stats.Disks[0].TotalKB
			stats.DiskAvailableKB = stats.Disks[0].AvailableKB
		}
	}

	// Section 8: /proc/net/dev
	if netOut := get(8); netOut != "" {
		for _, line := range strings.Split(netOut, "\n") {
			iface, rest, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			iface = strings.TrimSpace(iface)
			if iface == "" || iface == "lo" {
				continue
			}
			fields := strings.Fields(rest)
			if len(fields) < 9 {
				continue
			}
			rx, _ := strconv.ParseInt(fields[0], 10, 64)
			tx, _ := strconv.ParseInt(fields[8], 10, 64)
			stats.NetRxBytes += rx
			stats.NetTxBytes += tx
		}
	}

	return stats, system, cpuIdle, cpuTotal
}

// fetchProcessesForServer queries MaidCafe /api/v1/processes first, falling
// back to SSH ps.
func (a *App) fetchProcessesForServer(ctx context.Context, server model.Server) ([]maidcafe.Process, string, error) {
	m := a.metricFor(server.ID)
	if mc := m.getDaemon(); mc != nil {
		if procs, err := mc.Processes(ctx); err == nil {
			return procs, "MaidCafe", nil
		}
	}
	conn := m.getConn()
	if conn == nil {
		return nil, "", fmt.Errorf("connect to %s to view running processes", server.Name)
	}
	out, err := conn.Run(ctx, `LC_ALL=C sh -c 'ps -eo pid,user,%cpu,%mem,rss,args --sort=-%cpu 2>/dev/null | head -n 61 || ps -eo pid,user,%cpu,%mem,rss,comm | head -n 61'`)
	if err != nil {
		return nil, "", err
	}
	return parseSSHProcesses(out), "SSH", nil
}

func parseSSHProcesses(out string) []maidcafe.Process {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) <= 1 {
		return nil
	}
	procs := make([]maidcafe.Process, 0, len(lines)-1)
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		cpu, _ := strconv.ParseFloat(fields[2], 64)
		mem, _ := strconv.ParseFloat(fields[3], 64)
		rss, _ := strconv.ParseInt(fields[4], 10, 64)
		cmd := strings.Join(fields[5:], " ")
		procs = append(procs, maidcafe.Process{
			PID:     pid,
			User:    fields[1],
			CPUPct:  cpu,
			MemPct:  mem,
			RSSKB:   rss,
			Command: cmd,
		})
	}
	return procs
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

// --- formatting for server cards and detail page ---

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

func formatRate(bps float64) string {
	if bps < 0 {
		bps = 0
	}
	const kb = 1024.0
	const mb = kb * 1024.0
	const gb = mb * 1024.0
	switch {
	case bps >= gb:
		return fmt.Sprintf("%.1f GB/s", bps/gb)
	case bps >= mb:
		return fmt.Sprintf("%.1f MB/s", bps/mb)
	case bps >= kb:
		return fmt.Sprintf("%.1f KB/s", bps/kb)
	default:
		return fmt.Sprintf("%.0f B/s", bps)
	}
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
