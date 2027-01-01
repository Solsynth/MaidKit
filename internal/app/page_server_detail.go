package app

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// serverDetailState holds per-server inspector state for the detail page tabs.
type serverDetailState struct {
	tab *ui.Signal[string] // activity | processes | systemd | crontab | firewall | forwarding | maidcafe

	procLoading *ui.Signal[bool]
	procError   *ui.Signal[string]
	procSource  *ui.Signal[string]
	procQuery   *ui.Signal[string]
	processes   *ui.Signal[[]maidcafe.Process]

	svcLoading  *ui.Signal[bool]
	svcError    *ui.Signal[string]
	svcQuery    *ui.Signal[string]
	svcBusy     *ui.Signal[string]
	svcSnapshot *ui.Signal[*systemdSnapshot]

	cronLoading  *ui.Signal[bool]
	cronError    *ui.Signal[string]
	cronDocument *ui.Signal[*crontabDocument]

	fwLoading *ui.Signal[bool]
	fwError   *ui.Signal[string]
	fwBusy    *ui.Signal[bool]
	fwStatus  *ui.Signal[*firewallStatus]

	fwdBind   *ui.Signal[string]
	fwdTarget *ui.Signal[string]
	fwdError  *ui.Signal[string]

	healthLoading *ui.Signal[bool]
	healthError   *ui.Signal[string]
	healthReport  *ui.Signal[*maidcafe.HealthReport]

	// exec overrides the SSH command runner for tests; nil uses the dialer.
	exec func(ctx context.Context, srv model.Server, cmd string) (string, error)
}

func (a *App) detailStateFor(serverID int64) *serverDetailState {
	if a.detailStates == nil {
		a.detailStates = map[int64]*serverDetailState{}
	}
	if st, ok := a.detailStates[serverID]; ok {
		return st
	}
	st := &serverDetailState{
		tab:           ui.NewSignal("activity"),
		procLoading:   ui.NewSignal(false),
		procError:     ui.NewSignal(""),
		procSource:    ui.NewSignal(""),
		procQuery:     ui.NewSignal(""),
		processes:     ui.NewSignalFunc[[]maidcafe.Process](nil, nil),
		svcLoading:    ui.NewSignal(false),
		svcError:      ui.NewSignal(""),
		svcQuery:      ui.NewSignal(""),
		svcBusy:       ui.NewSignal(""),
		svcSnapshot:   ui.NewSignal[*systemdSnapshot](nil),
		cronLoading:   ui.NewSignal(false),
		cronError:     ui.NewSignal(""),
		cronDocument:  ui.NewSignal[*crontabDocument](nil),
		fwLoading:     ui.NewSignal(false),
		fwError:       ui.NewSignal(""),
		fwBusy:        ui.NewSignal(false),
		fwStatus:      ui.NewSignal[*firewallStatus](nil),
		fwdBind:       ui.NewSignal("127.0.0.1:0"),
		fwdTarget:     ui.NewSignal("127.0.0.1:8080"),
		fwdError:      ui.NewSignal(""),
		healthLoading: ui.NewSignal(false),
		healthError:   ui.NewSignal(""),
		healthReport:  ui.NewSignal[*maidcafe.HealthReport](nil),
	}
	a.detailStates[serverID] = st
	return st
}

// openServerDetail opens a server's detail page in its own workspace tab.
func (a *App) openServerDetail(srv model.Server) {
	tabs := a.detailTabs.Peek()
	if !slices.Contains(tabs, srv.ID) {
		next := append(append([]int64(nil), tabs...), srv.ID)
		a.detailTabs.Set(next)
	}
	a.activeDetailServer.Set(srv.ID)
	a.page.Set("detail")

	// Start metrics collection if not already running.
	if a.prefs.Snapshot().ServerMetricsEnabled {
		m := a.metricFor(srv.ID)
		if m.status.Peek() == "disconnected" || m.status.Peek() == "" {
			if srv.MaidCafeDirectEndpoint() != "" {
				a.pollDirectMaidCafe(srv)
			} else if srv.ConnectionType == model.ConnectionSSH {
				a.connectMetrics(srv)
			}
		}
	}
}

// closeDetailTab closes one server detail workspace tab.
func (a *App) closeDetailTab(serverID int64) {
	tabs := a.detailTabs.Peek()
	idx := slices.Index(tabs, serverID)
	if idx < 0 {
		return
	}
	next := append(append([]int64(nil), tabs[:idx]...), tabs[idx+1:]...)
	a.detailTabs.Set(next)
	if a.page.Peek() == "detail" && a.activeDetailServer.Peek() == serverID {
		switch {
		case idx < len(next):
			a.activeDetailServer.Set(next[idx])
		case len(next) > 0:
			a.activeDetailServer.Set(next[len(next)-1])
		default:
			a.activeDetailServer.Set(0)
			a.page.Set("dashboard")
		}
	}
}

// serverDetailPage renders the two-column Server Detail workspace matching
// Flutter's ServerDetailPage: left overview rail + right inspector tabs.
func (a *App) serverDetailPage() {
	p := a.colors
	ui.Dynamic(func() {
		serverID := a.activeDetailServer.Get()
		_ = a.servers.Get()
		srv, ok := a.serverByID(serverID)
		if !ok {
			ui.Box().Style(s.Of(
				s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
			)).Children(func() {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.DnsIcon,
					Title: "Server not found",
					Body:  "This server may have been deleted.",
					Action: func() {
						a.tonalButton("Back to dashboard", iui.ArrowBackIcon, func() {
							a.page.Set("dashboard")
						})
					},
				})
			})
			return
		}
		m := a.metricFor(srv.ID)
		st := a.detailStateFor(srv.ID)

		root := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
			s.Padding(16, 24), s.Gap(16), s.Align(s.Stretch),
			s.Background(p.ContainerLow),
		))
		root.Children(func() {
			// Left overview rail (360 DIP).
			leftCol := ui.Column().Style(s.Of(
				s.Width(360), s.NoShrink(true), s.Height(s.Fill), s.MinHeight(0),
			))
			leftCol.Children(func() {
				iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLow}, func() {
					a.detailOverviewPanel(srv, m)
				})
			})

			// Right inspector panel (fills remaining width).
			rightCard := ui.Column().Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.MinHeight(0),
				s.Radius(iui.RadiusCard), s.Overflow(s.Clip), s.Background(p.Container),
			))
			rightCard.Children(func() {
				a.detailTabStrip(srv, m, st)
				body := ui.Box().Style(s.Of(
					s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0),
				))
				body.Children(func() {
					ui.DynamicOn(st.tab.Get, func(tab string) {
						switch tab {
						case "processes":
							a.detailProcessesTab(srv, m, st)
						case "systemd":
							a.detailSystemdTab(srv, st)
						case "crontab":
							a.detailCrontabTab(srv, st)
						case "firewall":
							a.detailFirewallTab(srv, st)
						case "forwarding":
							a.detailForwardingTab(srv, m, st)
						case "maidcafe":
							a.detailMaidCafeTab(srv, m, st)
						default:
							a.detailActivityTab(srv, m)
						}
					})
				})
			})
		})
	})
}

func (a *App) detailOverviewPanel(srv model.Server, m *serverMetric) {
	p := a.colors
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(16), s.Gap(16),
		s.Radius(iui.RadiusCard), s.Background(p.Container),
	))
	card.Children(func() {
		ui.Text("Overview").Style(s.Of(
			s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold),
			s.TextColor(p.OnSurfaceVariant),
		))

		// Server identity + connection status pill.
		ui.Dynamic(func() {
			hide := a.boolSignal(settings.KeyHideServerAddresses).Get()
			status := m.status.Get()
			sshConnected := m.sshConnected.Get()
			info := m.info.Get()
			connected := status == "connected" || (info != nil && info.FromDaemon)
			connecting := status == "connecting" && !sshConnected
			failed := status == "failed" && (info == nil || !info.FromDaemon)

			idCol := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			idCol.Children(func() {
				addrRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)))
				addrRow.Children(func() {
					icon := iui.DnsIcon
					iconColor := p.OnSurfaceVariant
					if connected {
						icon = iui.DnsFillIcon
						iconColor = p.Primary
					}
					icon.Element(22).Style(s.TextColor(iconColor), s.NoShrink(true))
					ui.Text(srv.AddressLabel(hide)).Style(s.Of(
						s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(14),
						s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
						s.NoWrap(true), s.Overflow(s.Clip),
					))
				})

				statusRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
				statusRow.Children(func() {
					pillBg := p.ContainerHigh
					dotColor := p.Outline
					pillText := "Not connected"
					pillInk := p.OnSurfaceVariant
					switch {
					case connected:
						pillBg = p.SecondaryContainer
						dotColor = p.Primary
						pillText = "Connected"
						pillInk = p.OnSecondaryContainer
					case connecting:
						pillBg = p.Tertiary.Alpha(0.14)
						dotColor = p.Tertiary
						pillText = "Connecting…"
						pillInk = p.Tertiary
					case failed:
						pillBg = p.Error.Alpha(0.14)
						dotColor = p.Error
						pillText = "Failed"
						pillInk = p.Error
					}
					pill := ui.Row().Style(s.Of(
						s.Align(s.Center), s.Gap(6), s.Padding(4, 10),
						s.Radius(iui.RadiusCapsule), s.Background(pillBg),
					))
					pill.Children(func() {
						ui.Box().Style(s.Of(s.Width(7), s.Height(7), s.Radius(iui.RadiusCapsule), s.Background(dotColor)))
						ui.Text(pillText).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium),
							s.TextColor(pillInk), s.NoWrap(true),
						))
					})
					if info != nil && sshConnected && info.Latency > 0 {
						ms := info.Latency.Milliseconds()
						if ms < 1 {
							ms = 1
						}
						ui.Text(fmt.Sprintf("%d ms", ms)).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						))
					}
					if info != nil && !info.Updated.IsZero() {
						ui.Text("Updated " + info.Updated.Local().Format("15:04")).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						))
					}
				})
			})
		})

		// Specifications card.
		ui.Dynamic(func() {
			metricsEnabled := a.boolSignal(settings.KeyServerMetricsEnabled).Get()
			if !metricsEnabled {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.VisibilityOffIcon,
					Title: "Metrics disabled",
					Body:  "Turn on server metrics in Settings to view host specifications.",
				})
				return
			}
			info := m.info.Get()
			var stats *serverStats
			var system, sourceLabel string
			if info != nil {
				stats = info.Stats
				system = info.System
				sourceLabel = info.SourceLabel
			}
			if sourceLabel == "" && m.sshConnected.Get() {
				sourceLabel = "SSH"
			}
			a.detailSpecificationsCard(stats, system, sourceLabel)
		})

		// Quick actions.
		ui.Dynamic(func() {
			sshConnected := m.sshConnected.Get()
			connecting := m.status.Get() == "connecting" && !sshConnected
			actions := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
			actions.Children(func() {
				if srv.ConnectionType == model.ConnectionSSH {
					btn := a.tonalButton("New terminal", iui.TerminalIcon, func() { a.connectServer(srv) })
					btn.Style(s.Height(36))
				}
				a.outlinedActionButton("Edit server", iui.EditIcon, func() {
					copy := srv
					a.openServerEditor(&copy)
				})
				if srv.ConnectionType == model.ConnectionSSH && !sshConnected && !connecting {
					a.outlinedActionButton("Connect", iui.SyncIcon, func() { a.connectMetrics(srv) })
				}
				a.outlinedActionButton("Refresh", iui.RefreshIcon, func() { a.refreshMetrics(srv) })
			})
		})
	})
}

func (a *App) detailSpecificationsCard(stats *serverStats, system, sourceLabel string) {
	p := a.colors
	box := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12), s.Gap(10),
		s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
	))
	box.Children(func() {
		hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
		hdr.Children(func() {
			ui.Text("Specifications").Style(s.Of(
				s.Grow(1), s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold),
				s.TextColor(p.OnSurfaceVariant),
			))
			if sourceLabel != "" {
				ui.Text(sourceLabel).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Medium),
					s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
				))
			}
		})

		cpuVal := "—"
		if stats != nil && stats.CPUCount > 0 {
			if stats.CPUCount == 1 {
				cpuVal = "1 CPU"
			} else {
				cpuVal = fmt.Sprintf("%d CPUs", stats.CPUCount)
			}
		}
		a.specRow(iui.InsightsIcon, "CPU", cpuVal, false)

		memVal := "—"
		if stats != nil && stats.MemTotalKB > 0 {
			memVal = formatBytes(stats.MemTotalKB)
		}
		a.specRow(iui.DashboardCustomizeIcon, "Memory", memVal, false)

		diskVal := "—"
		var diskRatio float64 = -1
		if stats != nil && stats.DiskTotalKB > 0 {
			used := stats.DiskTotalKB - stats.DiskAvailableKB
			if used < 0 {
				used = 0
			}
			diskVal = fmt.Sprintf("%s / %s", formatBytes(used), formatBytes(stats.DiskTotalKB))
			diskRatio = float64(used) / float64(stats.DiskTotalKB)
			if diskRatio > 1 {
				diskRatio = 1
			}
		}
		a.specRow(iui.DnsIcon, "Root disk", diskVal, false)
		if diskRatio >= 0 {
			barColor := p.Primary
			if diskRatio >= 0.9 {
				barColor = p.Error
			} else if diskRatio >= 0.75 {
				barColor = p.Tertiary
			}
			bar := ui.Box().Style(s.Of(
				s.Width(s.Fill), s.Height(4), s.Radius(iui.RadiusCapsule),
				s.Background(p.ContainerHighest),
			))
			bar.Children(func() {
				ui.Box().Style(s.Of(
					barMotion, s.Width(s.Percent(float32(diskRatio*100))), s.Height(4),
					s.Radius(iui.RadiusCapsule), s.Background(barColor),
				))
			})
		}

		if system != "" {
			a.specRow(iui.TerminalIcon, "System", system, true)
		}
	})
}

func (a *App) specRow(icon iui.Icon, label, value string, multiline bool) {
	p := a.colors
	align := s.Center
	if multiline {
		align = s.Start
	}
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(align)))
	row.Children(func() {
		icon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
		ui.Text(label).Style(s.Of(
			s.Width(72), s.NoShrink(true), s.Font(uiFontSans), s.FontSize(12),
			s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
		))
		valStyle := s.Of(
			s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(13),
			s.TextColor(p.OnSurface), s.TextAlign(s.End),
		)
		if !multiline {
			valStyle = s.Of(valStyle, s.NoWrap(true), s.Overflow(s.Clip))
		} else {
			valStyle = s.Of(valStyle, s.LineHeight(1.35))
		}
		ui.Text(value).Style(valStyle)
	})
}

func (a *App) outlinedActionButton(label string, icon iui.Icon, onClick func()) {
	p := a.colors
	btn := ui.ButtonBase().Label(label).Style(s.Of(
		controlMotion,
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(6),
		s.Height(36), s.Padding(8, 14), s.Radius(iui.RadiusCapsule), s.NoShrink(true),
		s.Background(s.Transparent), s.TextColor(p.OnSurface),
		s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
		s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Medium),
		s.Hover(s.Background(p.ContainerHigh)),
		s.Pressed(s.Background(p.ContainerHighest)),
	))
	btn.OnClick(onClick)
	btn.Children(func() {
		icon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
		ui.Text(label)
	})
}

func (a *App) detailTabStrip(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	tabs := []struct {
		id    string
		label string
		icon  iui.Icon
	}{
		{"activity", "Activity", iui.InsightsIcon},
		{"processes", "Processes", iui.TerminalIcon},
		{"systemd", "Services", iui.SettingsIcon},
		{"crontab", "Crontab", iui.ScheduleIcon},
		{"firewall", "Firewall", iui.SecurityIcon},
		{"forwarding", "Port forwarding", iui.SwapHorizIcon},
		{"maidcafe", "MaidCafe", iui.CloudIcon},
	}
	strip := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(44), s.NoShrink(true),
		s.Background(p.ContainerHigh), s.PaddingX(8), s.Gap(2), s.Align(s.Stretch),
	))
	strip.Children(func() {
		for _, t := range tabs {
			t := t
			btn := ui.ButtonBase().Label(t.label).Style(s.Of(
				controlMotion,
				s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.SpaceBetween),
				s.Padding(0, 12), s.NoShrink(true), s.Background(s.Transparent),
				s.Hover(s.Background(blend(p.OnSurface, p.ContainerHigh, 0.05))),
			))
			btn.OnClick(func() {
				st.tab.Set(t.id)
				switch t.id {
				case "processes":
					a.loadServerProcesses(srv, st)
				case "systemd":
					a.loadServerSystemd(srv, st)
				case "crontab":
					a.loadServerCrontab(srv, st)
				case "firewall":
					a.loadServerFirewall(srv, st)
				case "maidcafe":
					a.loadServerHealthReport(srv, m, st)
				}
			})
			btn.Children(func() {
				ui.Box().Style(s.Height(2))
				inner := ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(6)))
				inner.Children(func() {
					t.icon.Element(16).Style(s.Dynamic(func() s.Attr {
						if st.tab.Get() == t.id {
							return s.TextColor(p.Primary)
						}
						return s.TextColor(p.OnSurfaceVariant)
					}))
					ui.Text(t.label).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(13), s.NoWrap(true),
						s.Dynamic(func() s.Attr {
							if st.tab.Get() == t.id {
								return s.Of(s.TextColor(p.Primary), s.FontWeight(s.Semibold))
							}
							return s.Of(s.TextColor(p.OnSurfaceVariant), s.FontWeight(s.Medium))
						}),
					))
				})
				ui.Box().Style(s.Of(
					s.Width(s.Fill), s.Height(2), s.Radius(iui.RadiusCapsule),
					s.Dynamic(func() s.Attr {
						if st.tab.Get() == t.id {
							return s.Background(p.Primary)
						}
						return s.Background(s.Transparent)
					}),
				))
			})
		}
	})
}

// --- Activity tab ---

func (a *App) detailActivityTab(srv model.Server, m *serverMetric) {
	p := a.colors
	iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
		ui.Dynamic(func() {
			info := m.info.Get()
			samples := m.history.Get()
			status := m.status.Get()

			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(16), s.Gap(14)))
			col.Children(func() {
				if info == nil || info.Stats == nil {
					if status == "connecting" {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.HourglassTopIcon,
							Title: "Connecting…",
							Body:  "Establishing session and collecting host activity.",
						})
					} else {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.InsightsIcon,
							Title: "No live activity yet",
							Body:  "Connect to this server to stream CPU, memory, and network graphs.",
							Action: func() {
								a.tonalButton("Connect", iui.SyncIcon, func() { a.connectMetrics(srv) })
							},
						})
					}
					return
				}

				stats := info.Stats

				// Source pill + uptime + refresh row.
				topRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)))
				topRow.Children(func() {
					sourceName := "SSH"
					sourceIcon := iui.TerminalIcon
					if info.FromDaemon {
						sourceName = "MaidCafe"
						sourceIcon = iui.CloudIcon
					}
					badge := ui.Row().Style(s.Of(
						s.Align(s.Center), s.Gap(6), s.Padding(4, 10),
						s.Radius(iui.RadiusCapsule), s.Background(p.SecondaryContainer),
					))
					badge.Children(func() {
						sourceIcon.Element(14).Style(s.TextColor(p.OnSecondaryContainer))
						ui.Text(sourceName).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium),
							s.TextColor(p.OnSecondaryContainer),
						))
					})
					if stats.Uptime > 0 {
						ui.Text("Uptime " + formatUptime(stats.Uptime)).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						))
					}
					if stats.Health != nil {
						a.serverHealthChip(stats.Health, false)
					}
					ui.Box().Style(s.Grow(1))
					iui.IconButton("Refresh", iui.RefreshIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { a.refreshMetrics(srv) },
					})
				})

				// CPU chart card.
				cpuPoints := make([]float64, 0, len(samples))
				for _, smp := range samples {
					if smp.HasCPU {
						cpuPoints = append(cpuPoints, smp.CPUPercent)
					} else if smp.CPUCount > 0 {
						pct := math.Min(100, smp.Load1/float64(smp.CPUCount)*100)
						cpuPoints = append(cpuPoints, pct)
					}
				}
				var cpuSummaryParts []string
				if stats.CPUPercent != nil {
					cpuSummaryParts = append(cpuSummaryParts, fmt.Sprintf("%.1f%%", *stats.CPUPercent))
				}
				cpuSummaryParts = append(cpuSummaryParts, fmt.Sprintf("load %.2f", stats.Load1))
				if stats.CPUCount > 0 {
					cpuSummaryParts = append(cpuSummaryParts, fmt.Sprintf("%d CPUs", stats.CPUCount))
				}
				a.activityChartCard("CPU", strings.Join(cpuSummaryParts, " · "), p.Primary, cpuPoints, 100, "100%", "50%", "0%", nil)

				// Memory chart card (with swap footer).
				memPoints := make([]float64, 0, len(samples))
				for _, smp := range samples {
					if smp.MemTotalKB > 0 {
						memPoints = append(memPoints, float64(smp.MemUsedKB)/float64(smp.MemTotalKB)*100)
					}
				}
				memUsed := stats.MemTotalKB - stats.MemAvailableKB
				if memUsed < 0 {
					memUsed = 0
				}
				memPct := 0.0
				if stats.MemTotalKB > 0 {
					memPct = float64(memUsed) / float64(stats.MemTotalKB) * 100
				}
				memSummary := fmt.Sprintf("%s / %s · %.0f%%", formatBytes(memUsed), formatBytes(stats.MemTotalKB), memPct)
				a.activityChartCard("Memory", memSummary, p.Secondary, memPoints, 100, "100%", "50%", "0%", func() {
					if stats.SwapTotalKB <= 0 {
						return
					}
					swapUsed := stats.SwapTotalKB - stats.SwapFreeKB
					if swapUsed < 0 {
						swapUsed = 0
					}
					swapRatio := float64(swapUsed) / float64(stats.SwapTotalKB)
					if swapRatio > 1 {
						swapRatio = 1
					}
					ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4), s.MarginTop(4))).Children(func() {
						ui.Text(fmt.Sprintf("Swap %s / %s · %.0f%%", formatBytes(swapUsed), formatBytes(stats.SwapTotalKB), swapRatio*100)).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						))
						bar := ui.Box().Style(s.Of(
							s.Width(s.Fill), s.Height(4), s.Radius(iui.RadiusCapsule),
							s.Background(p.ContainerHighest),
						))
						bar.Children(func() {
							ui.Box().Style(s.Of(
								s.Width(s.Percent(float32(swapRatio*100))), s.Height(4),
								s.Radius(iui.RadiusCapsule), s.Background(p.Secondary),
							))
						})
					})
				})

				// Network dual-series chart card.
				var rxPoints, txPoints []float64
				maxNet := 1024.0
				for _, smp := range samples {
					if smp.HasNet {
						rxPoints = append(rxPoints, smp.NetRxBps)
						txPoints = append(txPoints, smp.NetTxBps)
						if smp.NetRxBps > maxNet {
							maxNet = smp.NetRxBps
						}
						if smp.NetTxBps > maxNet {
							maxNet = smp.NetTxBps
						}
					}
				}
				rxNow, txNow := 0.0, 0.0
				if stats.NetRxBps != nil {
					rxNow = *stats.NetRxBps
				}
				if stats.NetTxBps != nil {
					txNow = *stats.NetTxBps
				}
				a.networkChartCard(rxNow, txNow, rxPoints, txPoints, maxNet)
			})
		})
	})
}

func (a *App) activityChartCard(title, summary string, lineColor s.Color, values []float64, maxVal float64, topLabel, midLabel, botLabel string, footer func()) {
	p := a.colors
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(14), s.Gap(8),
		s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
	))
	card.Children(func() {
		hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
		hdr.Children(func() {
			ui.Box().Style(s.Of(s.Width(8), s.Height(8), s.Radius(iui.RadiusCapsule), s.Background(lineColor)))
			ui.Text(title).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			ui.Box().Style(s.Grow(1))
			ui.Text(summary).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
			))
		})
		a.lineAreaChart(values, nil, maxVal, lineColor, s.Transparent, topLabel, midLabel, botLabel)
		if footer != nil {
			footer()
		}
	})
}

func (a *App) networkChartCard(rxNow, txNow float64, rxPoints, txPoints []float64, maxVal float64) {
	p := a.colors
	rxColor := s.RGB(0x16, 0x80, 0x62)
	txColor := s.RGB(0xd9, 0x77, 0x06)
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(14), s.Gap(8),
		s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
	))
	card.Children(func() {
		hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
		hdr.Children(func() {
			ui.Box().Style(s.Of(s.Width(8), s.Height(8), s.Radius(iui.RadiusCapsule), s.Background(rxColor)))
			ui.Text("Network").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			ui.Box().Style(s.Grow(1))
			ui.Text("↓ " + formatRate(rxNow)).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(rxColor), s.NoWrap(true),
			))
			ui.Text("↑ " + formatRate(txNow)).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(txColor), s.NoWrap(true),
			))
		})
		a.lineAreaChart(rxPoints, txPoints, maxVal, rxColor, txColor, formatRate(maxVal), formatRate(maxVal/2), "0 B/s")
	})
}

// lineAreaChart draws a crisp multi-series line + translucent area chart using
// IUF's native Path painter.
func (a *App) lineAreaChart(seriesA, seriesB []float64, maxVal float64, colorA, colorB s.Color, topLabel, midLabel, botLabel string) {
	p := a.colors
	if maxVal <= 0 {
		maxVal = 100
	}
	gridColor := p.OutlineVariant.Alpha(0.45)

	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Height(112), s.Gap(8), s.Align(s.Stretch)))
	row.Children(func() {
		// Y-axis labels.
		yAxis := ui.Column().Style(s.Of(
			s.Width(54), s.NoShrink(true), s.Height(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.End),
		))
		yAxis.Children(func() {
			for _, lbl := range []string{topLabel, midLabel, botLabel} {
				ui.Text(lbl).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
				))
			}
		})

		// Chart canvas.
		plot := ui.Box().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)))
		plot.Draw(func(painter *ui.Painter, r ui.Rect) {
			if r.W <= 2 || r.H <= 2 {
				return
			}
			padY := float32(4)
			h := r.H - padY*2
			// Horizontal grid lines at 0%, 50%, 100%.
			for _, frac := range []float32{0, 0.5, 1} {
				y := r.Y + padY + h*frac
				var g ui.Path
				g.MoveTo(r.X, y).LineTo(r.X+r.W, y)
				painter.StrokePath(&g, 1, gridColor)
			}
			drawSeries := func(vals []float64, c s.Color) {
				if len(vals) == 0 {
					return
				}
				var line, area ui.Path
				n := len(vals)
				for i, v := range vals {
					frac := v / maxVal
					if frac < 0 {
						frac = 0
					}
					if frac > 1 {
						frac = 1
					}
					var x float32
					if n == 1 {
						x = r.X + r.W
					} else {
						x = r.X + float32(i)/float32(n-1)*r.W
					}
					y := r.Y + padY + h*float32(1-frac)
					if i == 0 {
						line.MoveTo(x, y)
						area.MoveTo(x, r.Y+padY+h)
						area.LineTo(x, y)
					} else {
						line.LineTo(x, y)
						area.LineTo(x, y)
					}
				}
				lastX := r.X + r.W
				if n == 1 {
					// Draw a short horizontal tail for a single sample.
					y := r.Y + padY + h*float32(1-math.Min(1, math.Max(0, vals[0]/maxVal)))
					line.Reset()
					line.MoveTo(r.X, y).LineTo(lastX, y)
					area.Reset()
					area.MoveTo(r.X, r.Y+padY+h).LineTo(r.X, y).LineTo(lastX, y).LineTo(lastX, r.Y+padY+h).Close()
				} else {
					area.LineTo(lastX, r.Y+padY+h)
					area.Close()
				}
				line.Join(ui.RoundJoin).Cap(ui.RoundCap)
				painter.FillPath(&area, c.Alpha(0.14))
				painter.StrokePath(&line, 1.8, c)
			}
			drawSeries(seriesA, colorA)
			if len(seriesB) > 0 {
				drawSeries(seriesB, colorB)
			}
		})
	})
}

// --- Processes tab ---

func (a *App) loadServerProcesses(srv model.Server, st *serverDetailState) {
	if st.procLoading.Peek() {
		return
	}
	st.procLoading.Set(true)
	st.procError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		procs, src, err := a.fetchProcessesForServer(ctx, srv)
		a.post(func() {
			st.procLoading.Set(false)
			if err != nil {
				st.procError.Set(err.Error())
				return
			}
			st.procSource.Set(src)
			st.processes.Set(procs)
		})
	}()
}

func (a *App) detailProcessesTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)))
	col.Children(func() {
		// Toolbar: search + refresh.
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true)))
		bar.Children(func() {
			iui.SearchField(st.procQuery, iui.SearchOptions{
				Placeholder: "Filter processes by command, user, or PID",
				Size:        iui.SizeSmall,
			}).Style(s.Grow(1), s.MinWidth(0))
			ui.DynamicOn(st.procSource.Get, func(src string) {
				if src == "" {
					return
				}
				ui.Text(src).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.NoShrink(true),
				))
			})
			iui.IconButton("Refresh processes", iui.RefreshIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.loadServerProcesses(srv, st) },
			})
		})

		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				loading := st.procLoading.Get()
				errMsg := st.procError.Get()
				procs := st.processes.Get()
				q := strings.ToLower(strings.TrimSpace(st.procQuery.Get()))

				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(4)))
				wrap.Children(func() {
					if loading && len(procs) == 0 {
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							ui.Spinner().Style(s.Width(18), s.Height(18), s.TextColor(p.Primary))
							ui.Text("Loading processes…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && len(procs) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.TerminalIcon,
							Title: "Processes unavailable",
							Body:  errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerProcesses(srv, st) })
							},
						})
						return
					}
					// Table header.
					hdr := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(6, 10), s.Gap(8),
						s.Radius(iui.RadiusMark), s.Background(p.ContainerHigh),
					))
					hdr.Children(func() {
						headerCell := func(label string, w float32) {
							st := s.Of(s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true))
							if w > 0 {
								st = s.Of(st, s.Width(w), s.NoShrink(true))
							} else {
								st = s.Of(st, s.Grow(1), s.MinWidth(0))
							}
							ui.Text(label).Style(st)
						}
						headerCell("PID", 64)
						headerCell("User", 96)
						headerCell("CPU", 64)
						headerCell("Mem", 64)
						headerCell("Command", 0)
					})

					shown := 0
					for _, pr := range procs {
						if q != "" {
							hay := strings.ToLower(fmt.Sprintf("%d %s %s", pr.PID, pr.User, pr.Command))
							if !strings.Contains(hay, q) {
								continue
							}
						}
						shown++
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(6, 10), s.Gap(8), s.Align(s.Center),
							s.Radius(iui.RadiusMark),
							s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
						))
						row.Children(func() {
							ui.Text(fmt.Sprintf("%d", pr.PID)).Style(s.Of(
								s.Width(64), s.NoShrink(true), s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
							))
							ui.Text(pr.User).Style(s.Of(
								s.Width(96), s.NoShrink(true), s.Font(uiFontSans), s.FontSize(12),
								s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
							))
							ui.Text(fmt.Sprintf("%.1f%%", pr.CPUPct)).Style(s.Of(
								s.Width(64), s.NoShrink(true), s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
							))
							ui.Text(fmt.Sprintf("%.1f%%", pr.MemPct)).Style(s.Of(
								s.Width(64), s.NoShrink(true), s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
							))
							ui.Text(pr.Command).Style(s.Of(
								s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(12),
								s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
							))
						})
					}
					if shown == 0 {
						ui.Box().Style(s.Padding(24), s.Align(s.Center)).Children(func() {
							ui.Text("No matching processes.").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
					}
				})
			})
		})
	})
}

// --- Port forwarding tab ---

func (a *App) detailForwardingTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
		col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(16), s.Gap(14)))
		col.Children(func() {
			// Add local forward form.
			formCard := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(14), s.Gap(10),
				s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
			))
			formCard.Children(func() {
				ui.Text("New local SSH port forward").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
				))
				ui.Text("Forward a local loopback address through this server's SSH connection to a remote host:port.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
				))
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.End)))
				row.Children(func() {
					iui.TextField(st.fwdBind, iui.FieldOptions{
						Label:       "Local bind",
						Placeholder: "127.0.0.1:0",
					}).Style(s.Grow(1), s.MinWidth(0))
					iui.TextField(st.fwdTarget, iui.FieldOptions{
						Label:       "Remote target",
						Placeholder: "127.0.0.1:8080",
					}).Style(s.Grow(1), s.MinWidth(0))
					btn := a.tonalButton("Start", iui.AddIcon, func() {
						st.fwdError.Set("")
						bind := strings.TrimSpace(st.fwdBind.Peek())
						target := strings.TrimSpace(st.fwdTarget.Peek())
						if target == "" {
							st.fwdError.Set("Enter a remote target (e.g. 127.0.0.1:8080).")
							return
						}
						if err := a.startUserPortForward(srv.ID, bind, target); err != nil {
							st.fwdError.Set(err.Error())
							return
						}
						a.notify(iui.ToneSuccess, "Port forward started")
					})
					btn.Style(s.Height(38))
				})
				ui.Show(func() bool { return st.fwdError.Get() != "" }, func() {
					iui.Note(iui.ToneDanger, st.fwdError.Get())
				})
			})

			// Active forwards list.
			ui.Dynamic(func() {
				items := m.forwards.Get()
				if len(items) == 0 {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.SwapHorizIcon,
						Title: "No active port forwards",
						Body:  "Start a local forward above, or connect to a MaidCafe host to see its automatic tunnel here.",
					})
					return
				}
				list := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8)))
				list.Children(func() {
					for _, it := range items {
						it := it
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(10, 14), s.Gap(10), s.Align(s.Center),
							s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
						))
						row.Children(func() {
							iui.SwapHorizIcon.Element(18).Style(s.TextColor(p.Primary), s.NoShrink(true))
							infoCol := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
							infoCol.Children(func() {
								ui.Text(fmt.Sprintf("%s  →  %s", it.BindAddr, it.TargetAddr)).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
								))
								ui.Text(it.Label).Style(s.Of(
									s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
								))
							})
							if it.System {
								tag := ui.Box().Style(s.Of(
									s.Padding(2, 8), s.Radius(iui.RadiusCapsule), s.Background(p.SecondaryContainer),
								))
								tag.Children(func() {
									ui.Text("Managed").Style(s.Of(
										s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSecondaryContainer),
									))
								})
							} else {
								iui.IconButton("Stop forward", iui.StopIcon, iui.ButtonOptions{
									Kind: iui.KindQuiet, Size: iui.SizeSmall,
									OnClick: func() { a.stopUserPortForward(srv.ID, it.ID) },
								})
							}
						})
					}
				})
			})
		})
	})
}

// --- MaidCafe tab ---

func (a *App) loadServerHealthReport(srv model.Server, m *serverMetric, st *serverDetailState) {
	mc := m.getDaemon()
	if mc == nil || st.healthLoading.Peek() {
		return
	}
	st.healthLoading.Set(true)
	st.healthError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		rep, err := mc.HealthReport(ctx)
		a.post(func() {
			st.healthLoading.Set(false)
			if err != nil {
				st.healthError.Set(err.Error())
				return
			}
			st.healthReport.Set(rep)
		})
	}()
}

func (a *App) detailMaidCafeTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
		ui.Dynamic(func() {
			info := m.info.Get()
			rep := st.healthReport.Get()
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(16), s.Gap(14)))
			col.Children(func() {
				if info == nil || !info.FromDaemon {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.CloudOffIcon,
						Title: "MaidCafe daemon not connected",
						Body:  "Connect over SSH (to auto-forward 127.0.0.1:8747) or configure a direct MaidCafe endpoint on this server.",
						Action: func() {
							a.tonalButton("Reconnect", iui.RefreshIcon, func() { a.refreshMetrics(srv) })
						},
					})
					return
				}

				// Summary card.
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
						iui.IconButton("Refresh health", iui.RefreshIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall,
							OnClick: func() { a.loadServerHealthReport(srv, m, st) },
						})
					})
					a.specRow(iui.SwapHorizIcon, "Transport", info.SourceLabel, false)
					if info.DaemonURL != "" {
						a.specRow(iui.GlobeIcon, "Endpoint", info.DaemonURL, false)
					}
					if info.DaemonVer != "" {
						a.specRow(iui.InfoIcon, "Version", info.DaemonVer, false)
					}
				})

				// Health checks breakdown if loaded.
				if rep != nil && len(rep.Checks) > 0 {
					checksCard := ui.Column().Style(s.Of(
						s.Width(s.Fill), s.Padding(14), s.Gap(8),
						s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
					))
					checksCard.Children(func() {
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
								ui.Text(fmt.Sprintf("%.1f (%s)", chk.Value, chk.Status)).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
								))
							})
						}
					})
				}
			})
		})
	})
}
