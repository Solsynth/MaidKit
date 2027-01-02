package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"maidkit/internal/cloud"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
	"src.solsynth.dev/islandui/iuf/ui/chart"
)

func (a *App) maidcafeCloudPage() {
	c := a.cloud
	c.ensurePageTimer()
	pageScroll(func() {
		iui.PageHeader(iui.PageHeaderOptions{
			Title:       "MaidCafe Cloud",
			Eyebrow:     "MAIDCAFE CLOUD",
			Description: "Workspace daemons, relayed terminals, metrics, credentials and actions from the MaidCafe cloud.",
			Actions: func() {
				iui.PillButton("Refresh cloud", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet,
					OnClick: func() {
						a.refreshCloudNow()
					},
				})
			},
		})
		ui.Dynamic(func() {
			if !c.signedIn.Get() {
				a.cloudSignedOutState()
				return
			}
			a.cloudAccountBar()
			iui.SegmentedTabs(c.tab, []iui.Tab{
				{Key: "connections", Label: "Connections"},
				{Key: "credentials", Label: "Credentials"},
			})
			ui.DynamicOn(c.tab.Get, func(tab string) {
				ui.Column().Style(s.Of(pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)), s.Width(s.Fill), s.Gap(16))).Children(func() {
					if tab == "credentials" {
						a.cloudCredentialsTab()
						return
					}
					a.cloudConnectionsTab()
				})
			})
		})
	})
}

func (a *App) refreshCloudNow() {
	if a.cloud == nil || !a.cloud.auth.SignedIn() {
		return
	}
	a.cloud.refreshAccount()
	a.cloud.refreshNotificationsCount()
}

func (a *App) cloudSignedOutState() {
	iui.EmptyState(iui.EmptyStateOptions{
		Icon:  iui.CloudIcon,
		Title: "Sign in to MaidCafe Cloud",
		Body:  "Connect your Solarpass account to manage daemons, relayed terminals, credentials and notifications.",
		Action: func() {
			iui.ButtonPrimary("Sign in with Solarpass", iui.ButtonOptions{OnClick: a.cloud.openSignIn})
		},
	})
}

func (a *App) cloudAccountBar() {
	c := a.cloud
	user := c.user.Get()
	workspaces := c.workspaces.Get()
	p := a.colors
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Padding(12, 14), s.Gap(12), s.Align(s.Center), s.Wrap(true),
		s.Radius(iui.RadiusCard), s.Background(p.ContainerLowest),
	))
	row.Children(func() {
		iui.UserAvatar(user.Name, nil, iui.AvatarOptions{Size: iui.AvatarMd})
		col := ui.Column().Style(s.Grow(1), s.MinWidth(120), s.Gap(2))
		col.Children(func() {
			name := user.Name
			if name == "" {
				name = "Signed in"
			}
			ui.Text(name).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			handle := user.Handle
			if handle == "" {
				handle = "Solarpass account"
			}
			ui.Text(handle).Style(s.FontSize(12), s.TextColor(iui.Dim))
		})
		if len(workspaces) > 0 {
			ids := make([]string, 0, len(workspaces))
			names := map[string]string{}
			for _, ws := range workspaces {
				ids = append(ids, ws.ID)
				label := ws.Name
				if label == "" {
					label = ws.Slug
				}
				names[ws.ID] = label
			}
			sel := iui.SelectNamed(c.workspaceID, ids, func(id string) string {
				if name, ok := names[id]; ok {
					return name
				}
				return id
			}, iui.SelectOptions{Label: "Workspace", Size: iui.FieldXSmall})
			sel.Style(s.Width(220))
			sel.OnChange(func() { c.workspaceChanged() })
		} else {
			ui.Text("No workspaces").Style(s.FontSize(12), s.TextColor(iui.Faint))
		}
		iui.Button("Sign out", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: c.signOut})
	})
}

// --- connections tab ---

func (a *App) cloudConnectionsTab() {
	c := a.cloud
	ui.DynamicOn(c.detailDaemon.Get, func(id string) {
		if id != "" {
			a.cloudDaemonDetail(id)
			return
		}
		a.cloudConnectionsOverview()
	})
}

func (a *App) cloudConnectionsOverview() {
	c := a.cloud
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			iui.ButtonPrimary("Register daemon", iui.ButtonOptions{OnClick: c.openRegisterDaemon})
			iui.Button("Manual snippet", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() {
				c.showSecret("Manual daemon registration", "",
					manualRegistrationSnippet(a.cloudBaseURL()),
					"Use this snippet as a template when registering a daemon by hand.")
			}})
		})
		ui.Dynamic(func() {
			if msg := c.errorMsg.Get(); msg != "" {
				iui.Note(iui.ToneDanger, msg)
				iui.Button("Retry", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.refreshCloudData})
			}
		})
		a.cloudQuotaCard()
		ui.Dynamic(func() {
			daemons := c.daemons.Get()
			if len(daemons) == 0 {
				if c.busy.Get() {
					ui.Text("Loading workspace daemons…").Style(s.FontSize(13), s.TextColor(iui.Dim))
					return
				}
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.DnsIcon,
					Title: "No daemons registered",
					Body:  "Register a MaidCafe daemon to upload metrics, relay terminals and run actions through the cloud.",
					Action: func() {
						iui.ButtonPrimary("Register daemon", iui.ButtonOptions{OnClick: c.openRegisterDaemon})
					},
				})
				return
			}
			a.cloudDaemonList(daemons)
		})
	})
}

func (a *App) cloudQuotaCard() {
	c := a.cloud
	ui.Dynamic(func() {
		q := c.quota.Get()
		daemonCount := len(c.daemons.Get())
		card := ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Padding(14, 16), s.Gap(8),
			s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
		))
		card.Children(func() {
			ui.Text("Workspace quota").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				used := fmt.Sprintf("Daemons %d", daemonCount)
				if q.MaxDaemons > 0 {
					used = fmt.Sprintf("Daemons %d / %d", daemonCount, q.MaxDaemons)
				}
				ui.Text(used).Style(s.FontSize(12.5), s.TextColor(iui.BaseContent))
				polling := "Polling interval default"
				if q.PollingIntervalSeconds > 0 {
					polling = fmt.Sprintf("Polling interval %d s", q.PollingIntervalSeconds)
				}
				iui.Chip(polling)
				retention := "Retention unlimited"
				if q.MetricsRetentionDays > 0 {
					retention = fmt.Sprintf("Metrics retention %d days", q.MetricsRetentionDays)
				}
				iui.Chip(retention)
			})
		})
	})
}

func (a *App) cloudDaemonList(daemons []cloud.Daemon) {
	c := a.cloud
	metrics := c.metrics.Get()
	health := c.health.Get()
	histories := c.metricHistory.Get()
	expanded := c.showHistory.Get()
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		for _, d := range daemons {
			d := d
			card := ui.Column().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
				s.Width(s.Fill), s.Padding(12, 14), s.Gap(8),
				s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
			))
			card.Children(func() {
				row := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true))
				row.Children(func() {
					iui.DnsIcon.Element(18).Style(s.TextColor(iui.Faint), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.MinWidth(160), s.Gap(2)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
							iui.Button(d.Name, iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() {
								c.openDaemonDetail(d)
							}})
							if daemonOnline(d) {
								iui.Chip("Online")
							} else {
								iui.Chip("Offline")
							}
							if d.Enabled {
								iui.Chip("Enabled")
							} else {
								iui.Chip("Disabled")
							}
							if d.TerminalRelayEnabled {
								iui.Chip("Relay on")
							} else {
								iui.Chip("Relay off")
							}
						})
						ui.Text(d.ID).Style(iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint))
					})
					iui.CopyButton(d.ID, iui.CopyOptions{Label: "Copy daemon ID " + d.Name})
				})
				detail := ui.Column().Style(s.Gap(2))
				detail.Children(func() {
					if m, ok := metrics[d.ID]; ok {
						ui.Text(formatMetricSummary(m)).Style(s.FontSize(12), s.TextColor(iui.Dim))
					} else {
						ui.Text("No metrics yet").Style(s.FontSize(12), s.TextColor(iui.Faint))
					}
					if h, ok := health[d.ID]; ok {
						status := h.Status
						if status == "" {
							status = "evaluated"
						}
						line := fmt.Sprintf("Health %d · %s", h.Score, status)
						if h.Stale {
							line += " · stale"
						}
						ui.Text(line).Style(s.FontSize(12), s.TextColor(iui.Dim))
					} else {
						ui.Text("Health not evaluated").Style(s.FontSize(12), s.TextColor(iui.Faint))
					}
				})
				controls := ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center))
				controls.Children(func() {
					enabledSig, relaySig := c.daemonSwitchSignals(d)
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						sw := iui.Switch(enabledSig, iui.SwitchOptions{Label: "Enabled " + d.Name})
						sw.OnChange(func() { c.setDaemonEnabled(d, enabledSig.Peek()) })
						ui.Text("Enabled").Style(s.FontSize(12), s.TextColor(iui.Dim))
					})
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						relaySw := iui.Switch(relaySig, iui.SwitchOptions{Label: "Terminal relay " + d.Name})
						relaySw.OnChange(func() { c.setDaemonRelay(d, relaySig.Peek()) })
						ui.Text("Terminal relay").Style(s.FontSize(12), s.TextColor(iui.Dim))
					})
					if samples := histories[d.ID]; len(samples) > 0 {
						label := "Show history"
						if expanded[d.ID] {
							label = "Hide history"
						}
						iui.Button(label, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { c.toggleDaemonHistory(d.ID) },
						})
					}
					iui.IconButton("Rename "+d.Name, iui.EditIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { c.openRenameDaemon(d) },
					})
					iui.IconButton("Rotate secret "+d.Name, iui.RefreshIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { c.confirmRotateDaemon(d) },
					})
					iui.IconButton("Delete daemon "+d.Name, iui.DeleteIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { c.confirmDeleteDaemon(d) },
					})
				})
				if expanded[d.ID] {
					if samples := histories[d.ID]; len(samples) > 0 {
						a.cloudMetricHistoryChart(samples)
					}
				}
			})
		}
	})
}

// toggleDaemonHistory flips one daemon card's metric history chart.
func (c *cloudState) toggleDaemonHistory(id string) {
	next := map[string]bool{}
	for k, v := range c.showHistory.Peek() {
		next[k] = v
	}
	next[id] = !next[id]
	c.showHistory.Set(next)
}

// cloudMetricHistoryChart plots the recent CPU, memory and per-core load of
// one daemon from its metric samples, oldest to newest.
func (a *App) cloudMetricHistoryChart(samples []cloud.Metric) {
	p := a.colors
	ordered := make([]cloud.Metric, len(samples))
	copy(ordered, samples)
	sort.SliceStable(ordered, func(i, j int) bool {
		ti, tj := metricTime(ordered[i]), metricTime(ordered[j])
		return ti.Before(tj)
	})
	if len(ordered) > 24 {
		ordered = ordered[len(ordered)-24:]
	}
	latest := ordered[len(ordered)-1]
	cpu := make([]float32, len(ordered))
	mem := make([]float32, len(ordered))
	load := make([]float32, len(ordered))
	xs := make([]float32, len(ordered))
	for i, m := range ordered {
		if len(ordered) == 1 {
			xs[i] = 0.5
		} else {
			xs[i] = float32(i) / float32(len(ordered)-1)
		}
		cpu[i] = float32(clampPercent(m.CPUPercent))
		mem[i] = float32(clampPercent(m.MemoryUsedPct))
		cores := m.CPUCount
		if cores <= 0 {
			cores = 1
		}
		load[i] = float32(clampPercent(m.Load1 / float64(cores) * 100))
	}
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
		s.Radius(iui.RadiusControl), s.Background(iui.Base100),
	))
	card.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
			metricLegend("CPU", fmt.Sprintf("%.1f%%", latest.CPUPercent), p.Primary)
			metricLegend("Memory", fmt.Sprintf("%.1f%%", latest.MemoryUsedPct), p.Tertiary)
			metricLegend("Load / core", fmt.Sprintf("%.2f", latest.Load1), p.Secondary)
		})
		plot := ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(130)))
		plot.Label("Metric history chart")
		grid := p.OutlineVariant.Alpha(0.45)
		plot.Draw(func(painter *ui.Painter, r ui.Rect) {
			if r.W <= 2 || r.H <= 2 {
				return
			}
			padY := float32(6)
			for _, frac := range []float32{0, 0.25, 0.5, 0.75, 1} {
				y := r.Y + padY + (r.H-2*padY)*frac
				var line ui.Path
				line.MoveTo(r.X, y).LineTo(r.X+r.W, y)
				painter.StrokePath(&line, 1, grid)
			}
			inner := ui.Rect{X: r.X, Y: r.Y + padY, W: r.W, H: r.H - 2*padY}
			drawSeries := func(ys []float32, c s.Color) {
				if len(ys) == 0 {
					return
				}
				fracs := make([]float32, len(ys))
				for i, v := range ys {
					fracs[i] = v / 100
				}
				path := chart.Line(inner, xs, fracs, chart.CurveMonotone)
				painter.StrokePath(path, 1.8, c)
			}
			drawSeries(cpu, p.Primary)
			drawSeries(mem, p.Tertiary)
			drawSeries(load, p.Secondary)
		})
		if len(ordered) > 1 {
			first := metricTime(ordered[0]).Local().Format("15:04")
			last := metricTime(latest).Local().Format("15:04")
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(first).Style(s.FontSize(10.5), s.TextColor(iui.Faint))
				ui.Text(fmt.Sprintf("%d samples", len(ordered))).Style(s.FontSize(10.5), s.TextColor(iui.Faint))
				ui.Text(last).Style(s.FontSize(10.5), s.TextColor(iui.Faint))
			})
		}
	})
}

func metricLegend(label, value string, c s.Color) {
	ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Of(s.Width(8), s.Height(8), s.Radius(iui.RadiusCapsule), s.Background(c)))
		ui.Text(label+" "+value).Style(s.FontSize(11), s.TextColor(iui.BaseContent), s.NoWrap(true))
	})
}

func metricTime(m cloud.Metric) time.Time {
	if m.SentAt != nil && !m.SentAt.IsZero() {
		return *m.SentAt
	}
	if m.ReceivedAt != nil && !m.ReceivedAt.IsZero() {
		return *m.ReceivedAt
	}
	return time.Time{}
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// --- daemon detail ---

func (a *App) cloudDaemonDetail(id string) {
	c := a.cloud
	var daemon cloud.Daemon
	found := false
	for _, d := range c.daemons.Peek() {
		if d.ID == id {
			daemon = d
			found = true
			break
		}
	}
	title := id
	if found && daemon.Name != "" {
		title = daemon.Name
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			iui.PillButton("Back to connections", iui.ArrowBackIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, OnClick: c.closeDaemonDetail,
			})
			ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			if found {
				if daemonOnline(daemon) {
					iui.Chip("Online")
				} else {
					iui.Chip("Offline")
				}
			}
			ui.Text(id).Style(iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint))
		})
		iui.SegmentedTabs(c.detailTab, []iui.Tab{
			{Key: "containers", Label: "Containers"},
			{Key: "operations", Label: "Operations"},
			{Key: "logs", Label: "Logs"},
			{Key: "actions", Label: "Actions"},
		})
		ui.Watch(func() string { return c.detailTab.Get() }, func(tab, prev string) {
			if prev != "" && tab != prev && c.detailDaemon.Peek() != "" {
				c.loadDaemonDetail()
			}
		})
		ui.Dynamic(func() {
			if c.detailBusy.Get() {
				ui.Text("Loading…").Style(s.FontSize(13), s.TextColor(iui.Dim))
			}
			if msg := c.detailError.Get(); msg != "" {
				iui.Note(iui.ToneDanger, msg)
				iui.Button("Retry", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.loadDaemonDetail})
			}
		})
		ui.DynamicOn(c.detailTab.Get, func(tab string) {
			switch tab {
			case "operations":
				a.cloudDaemonActions(id, true)
			case "logs":
				a.cloudDaemonLogs()
			case "actions":
				a.cloudDaemonActions(id, false)
			default:
				a.cloudDaemonContainers()
			}
		})
	})
}

func (a *App) cloudDaemonContainers() {
	c := a.cloud
	ui.Dynamic(func() {
		if c.detailBusy.Get() {
			return
		}
		items := c.containers.Get()
		if len(items) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.DnsIcon,
				Title: "No containers uploaded",
				Body:  "The daemon uploads container snapshots when cloud uploads are enabled.",
			})
			return
		}
		groups := map[string][]cloud.ContainerRecord{}
		for _, item := range items {
			key := strings.TrimSpace(item.ComposeProject)
			if key == "" {
				key = "Standalone"
			}
			groups[key] = append(groups[key], item)
		}
		projects := make([]string, 0, len(groups))
		for k := range groups {
			projects = append(projects, k)
		}
		sort.Strings(projects)
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			for _, project := range projects {
				group := groups[project]
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.PaddingTop(4)).Children(func() {
					ui.Text(project).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent), s.Grow(1))
					ui.Text(fmt.Sprintf("%d", len(group))).Style(s.FontSize(11.5), s.TextColor(iui.Faint))
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					for _, item := range group {
						item := item
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Wrap(true),
							s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
						))
						name := item.Name
						if name == "" {
							name = item.ContainerID
						}
						row.Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(180), s.Gap(2)).Children(func() {
								ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
									ui.Text(name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
									if item.State != "" {
										iui.Chip(item.State)
									}
								})
								line := item.Image
								if item.Status != "" {
									if line != "" {
										line += " · "
									}
									line += item.Status
								}
								if line != "" {
									ui.Text(line).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
								}
							})
							if item.LastSeenAt != nil && !item.LastSeenAt.IsZero() {
								ui.Text(item.LastSeenAt.Local().Format("01/02 15:04")).Style(iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint))
							}
							iui.CopyButton(item.ContainerID, iui.CopyOptions{Label: "Copy container ID " + name})
						})
					}
				})
			}
		})
	})
}

func (a *App) cloudDaemonLogs() {
	c := a.cloud
	ui.Dynamic(func() {
		if c.detailBusy.Get() {
			return
		}
		items := c.logs.Get()
		if len(items) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.DescriptionIcon,
				Title: "No log lines",
				Body:  "Log lines uploaded by this daemon appear here.",
			})
			return
		}
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Padding(10, 12), s.Gap(4),
			s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
		)).Children(func() {
			for _, entry := range items {
				entry := entry
				line := entry.Line
				if line == "" {
					continue
				}
				meta := ""
				if entry.Timestamp != nil && !entry.Timestamp.IsZero() {
					meta = entry.Timestamp.Local().Format("01/02 15:04:05")
				} else if entry.ReceivedAt != nil && !entry.ReceivedAt.IsZero() {
					meta = entry.ReceivedAt.Local().Format("01/02 15:04:05")
				}
				if entry.ContainerID != "" {
					if meta != "" {
						meta += " "
					}
					meta += entry.ContainerID
				}
				ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
					if meta != "" {
						ui.Text(meta).Style(iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint), s.NoShrink(true))
					}
					ui.Text(line).Style(iui.MonoStyle, s.FontSize(11.5), s.TextColor(iui.BaseContent))
				})
			}
		})
	})
}

func isNativeCloudOp(name string) bool {
	return strings.HasPrefix(name, "container.") ||
		strings.HasPrefix(name, "compose.") ||
		strings.HasPrefix(name, "systemd.") ||
		name == "process.kill"
}

func isDestructiveCloudOp(name string) bool {
	switch name {
	case "container.kill", "container.remove", "container.stop", "compose.stop", "process.kill":
		return true
	}
	return strings.HasPrefix(name, "systemd.") && strings.HasSuffix(name, ".stop")
}

func (a *App) cloudDaemonActions(daemonID string, nativeOnly bool) {
	c := a.cloud
	ui.Dynamic(func() {
		if c.detailBusy.Get() {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			if busy := c.actionBusy.Get(); busy != "" {
				iui.Note(iui.ToneInfo, "Running action \""+busy+"\"…")
			}
			if msg := c.actionError.Get(); msg != "" {
				iui.Note(iui.ToneDanger, msg)
			}
			if res := c.actionResult.Get(); res != nil {
				a.cloudActionResult(res)
			}
			if !nativeOnly {
				iui.Button("Request notification", iui.ButtonOptions{
					Kind: iui.KindNeutral, Size: iui.SizeSmall,
					OnClick: func() { c.openRequestNotification(daemonID) },
				})
			}
			allActions := c.actions.Get()
			actions := make([]cloud.Action, 0, len(allActions))
			for _, act := range allActions {
				if isNativeCloudOp(act.Name) == nativeOnly {
					actions = append(actions, act)
				}
			}
			if len(actions) == 0 {
				title := "No actions available"
				body := "Action scripts exposed by this daemon through the cloud are listed here."
				if nativeOnly {
					title = "No operations available"
					body = "Native daemon operations (container, compose, systemd, process) appear here."
				}
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.BoltIcon,
					Title: title,
					Body:  body,
				})
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, action := range actions {
					action := action
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center), s.Wrap(true),
						s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
					))
					label := action.Name
					if isNativeCloudOp(action.Name) {
						if human := nativeOpLabel(action); human != "" {
							label = human
						}
					} else if strings.TrimSpace(action.DisplayName) != "" {
						label = action.DisplayName
					}
					kind := iui.KindNeutral
					if isDestructiveCloudOp(action.Name) {
						kind = iui.KindDanger
					}
					needsParams := len(nativeOpParamFields(action.Name)) > 0
					row.Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(160), s.Gap(2)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
								if needsParams {
									iui.Chip("Parameters")
								}
								if !action.Enabled {
									iui.Chip("Disabled")
								}
							})
							meta := action.Name
							if action.Description != "" {
								meta = action.Description
							}
							if meta != label {
								ui.Text(meta).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
							}
						})
						disabled := c.actionBusy.Get() != "" || !action.Enabled
						iui.Button("Run "+action.Name, iui.ButtonOptions{
							Kind: kind, Size: iui.SizeXSmall, Disabled: disabled,
							OnClick: func() { c.confirmRunAction(daemonID, action.Name) },
						})
					})
				}
			})
		})
	})
}

func (a *App) cloudActionResult(res *cloud.WebhookResult) {
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12, 14), s.Gap(6),
		s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
	))
	card.Children(func() {
		status := res.Status
		if status == "" {
			status = "unknown"
		}
		ui.Text("Action result · "+status).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
		ui.Text(fmt.Sprintf("Exit code %d", res.ResultCode)).Style(s.FontSize(12), s.TextColor(iui.Dim))
		if res.ResultErr != "" {
			iui.Note(iui.ToneDanger, res.ResultErr)
		}
		if strings.TrimSpace(res.ResultBody) != "" {
			ui.Text(res.ResultBody).Style(iui.MonoStyle, s.FontSize(11.5), s.TextColor(iui.Dim))
		}
	})
}

// --- credentials tab ---

func (a *App) cloudCredentialsTab() {
	c := a.cloud
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			iui.ButtonPrimary("New credential", iui.ButtonOptions{OnClick: c.openCredentialForm})
		})
		ui.Dynamic(func() {
			if msg := c.errorMsg.Get(); msg != "" {
				iui.Note(iui.ToneDanger, msg)
			}
			items := c.credentials.Get()
			if len(items) == 0 {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.KeyIcon,
					Title: "No credentials yet",
					Body:  "Create a scoped credential for CI and API calls against this workspace's daemons and actions.",
					Action: func() {
						iui.ButtonPrimary("New credential", iui.ButtonOptions{OnClick: c.openCredentialForm})
					},
				})
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, cred := range items {
					cred := cred
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Wrap(true),
						s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
					))
					row.Children(func() {
						iui.KeyIcon.Element(18).Style(s.TextColor(iui.Primary), s.NoShrink(true))
						ui.Column().Style(s.Grow(1), s.MinWidth(160), s.Gap(2)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Text(cred.Label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
								iui.Chip(cred.ID)
							})
							scopes := []string{}
							if len(cred.DaemonIDs) > 0 {
								scopes = append(scopes, "daemons: "+strings.Join(cred.DaemonIDs, ", "))
							}
							if len(cred.HostIDs) > 0 {
								scopes = append(scopes, "hosts: "+strings.Join(cred.HostIDs, ", "))
							}
							if len(cred.ActionNames) > 0 {
								scopes = append(scopes, "actions: "+strings.Join(cred.ActionNames, ", "))
							}
							scopeLine := "All workspace resources"
							if len(scopes) > 0 {
								scopeLine = strings.Join(scopes, " · ")
							}
							ui.Text(scopeLine).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
							if cred.LastUsedAt != nil {
								ui.Text("Last used "+relativeTime(*cred.LastUsedAt, a.now())).Style(s.FontSize(11), s.TextColor(iui.Faint))
							}
						})
						iui.IconButton("Delete credential "+cred.Label, iui.DeleteIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { c.confirmDeleteCredential(cred) },
						})
					})
				}
			})
		})
	})
}
