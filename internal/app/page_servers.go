package app

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/settings"
	"maidkit/internal/tailscale"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// pageScroll centers a page's content in a scrolling column.
func pageScroll(body func()) ui.Element {
	return iui.ScrollView(iui.ScrollOptions{}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
			ui.Column().Style(s.Of(
				s.Width(s.Fill), s.MaxWidth(1040), s.Padding(24, 24),
				s.Gap(16), s.MinWidth(0),
			)).Children(body)
		})
	})
}

// dashboardPage is the Flutter server dashboard: the restore-workspace
// banner, reconnect-all, the tag/search/arrange toolbar, and the server card
// grid.
func (a *App) dashboardPage() {
	p := a.colors
	iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLow}, func() {
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.MinWidth(0), s.PaddingBottom(24),
		)).Children(func() {
			a.restoreWorkspaceCard()
			a.reconnectAllCard()
			a.dashboardToolbar()
			a.dashboardSearch()
			a.dashboardGrid()
		})
	})
	a.maidcafeCheckDialogView()
}

// restoreWorkspaceCard offers to reopen the previous session's tabs.
func (a *App) restoreWorkspaceCard() {
	p := a.colors
	ui.Show(func() bool { return a.restoreOffer.Get() > 0 }, func() {
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(16, 24, 8, 24))).Children(func() {
			card := ui.Row().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0), s.Y(-4)),
				s.Width(s.Fill), s.Gap(12), s.Align(s.Center),
				s.Padding(10, 8, 10, 16), s.Radius(radiusLg), s.Background(p.Container),
			))
			card.Children(func() {
				iui.RestoreIcon.Element(20).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
				ui.Text("Reopen your panes, tabs, and terminal history from the previous session.").Style(
					s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(14),
					s.FontWeight(s.Semibold), s.TextColor(p.OnSurface), s.LineHeight(1.35),
				)
				a.tonalButton("Restore last workspace", iui.RestoreIcon, a.restoreFromOffer)
				iui.IconButton("Dismiss", iui.CloseIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: a.dismissRestoreOffer,
				})
			})
		})
	})
}

// reconnectAllCard offers to reconnect the visible servers that are down.
func (a *App) reconnectAllCard() {
	p := a.colors
	ui.Dynamic(func() {
		if a.arranging.Get() {
			return
		}
		servers := a.servers.Get()
		visible := a.visibleServers(servers, a.serverQuery.Get(), a.selectedTags.Get())
		var down []model.Server
		for _, srv := range visible {
			if srv.ConnectionType != model.ConnectionSSH {
				continue
			}
			st := a.metricFor(srv.ID).status.Get()
			if st == "" || st == "disconnected" || st == "failed" {
				down = append(down, srv)
			}
		}
		if len(down) < 2 || !a.settingsBool(settings.KeyServerMetricsEnabled) {
			return
		}
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(16, 24, 8, 24))).Children(func() {
			card := ui.Row().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0), s.Y(-4)),
				s.Width(s.Fill), s.Gap(12), s.Align(s.Center),
				s.Padding(10, 12, 10, 16), s.Radius(radiusLg), s.Background(p.Container),
			))
			card.Children(func() {
				iui.CloudOffIcon.Element(20).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
				text := fmt.Sprintf("%d servers disconnected", len(down))
				if len(down) == 1 {
					text = "1 server disconnected"
				}
				ui.Text(text).Style(
					s.Grow(1), s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold),
					s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
				)
				list := append([]model.Server(nil), down...)
				a.tonalButton("Reconnect all", iui.SyncIcon, func() {
					for _, srv := range list {
						a.connectMetrics(srv)
					}
				})
			})
		})
	})
}

// settingsBool reads a boolean setting without tracking a binding.
func (a *App) settingsBool(key string) bool {
	return a.boolSignal(key).Peek()
}

// tonalButton is Material 3's filled tonal button: secondary container fill,
// on-secondary-container ink, desktop control radius (12 DIP).
func (a *App) tonalButton(label string, icon iui.Icon, onClick func()) ui.Element {
	p := a.colors
	btn := ui.ButtonBase().Label(label).Style(s.Of(
		controlMotion,
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8),
		s.Height(36), s.Padding(0, 14), s.Radius(radiusMd), s.NoShrink(true),
		s.Background(p.SecondaryContainer), s.TextColor(p.OnSecondaryContainer),
		s.Font(uiFontSans), s.FontSize(13.5), s.FontWeight(s.Semibold), s.LineHeight(1.2),
		s.Hover(s.Background(blend(p.OnSecondaryContainer, p.SecondaryContainer, 0.08))),
		s.Pressed(s.Background(blend(p.OnSecondaryContainer, p.SecondaryContainer, 0.14)), s.Y(1)),
	))
	btn.OnClick(onClick)
	btn.Children(func() {
		if !icon.Empty() {
			icon.Element(18).Style(s.NoShrink(true))
		}
		ui.Text(label)
	})
	return btn
}

// dashboardTagChip is a filter chip; selected chips take the secondary
// container and a check mark.
func (a *App) dashboardTagChip(label string, selected bool, onClick func()) ui.Element {
	p := a.colors
	btn := ui.ButtonBase().Label(label).Style(s.Of(
		controlMotion,
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(6),
		s.Height(32), s.Padding(0, 12), s.Radius(radiusSm), s.NoShrink(true),
		s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Medium), s.LineHeight(1.2),
		s.Dynamic(func() s.Attr {
			if selected {
				return s.Of(
					s.Background(p.SecondaryContainer), s.TextColor(p.OnSecondaryContainer),
				)
			}
			return s.Of(
				s.Background(p.ContainerHigh), s.TextColor(p.OnSurface),
				s.Hover(s.Background(p.ContainerHighest)),
			)
		}),
	))
	btn.OnClick(onClick)
	btn.Children(func() {
		if selected {
			iui.CheckIcon.Element(16).Style(s.NoShrink(true))
		}
		ui.Text(label)
	})
	return btn
}

func allTags(servers []model.Server) []string {
	seen := map[string]bool{}
	var tags []string
	for _, srv := range servers {
		for _, tag := range srv.Tags {
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	sort.Strings(tags)
	return tags
}

func matchesServer(srv model.Server, query string, selectedTags []string) bool {
	if len(selectedTags) > 0 {
		for _, want := range selectedTags {
			if !slices.Contains(srv.Tags, want) {
				return false
			}
		}
	}
	if query == "" {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{
		srv.Name, srv.Host, srv.Username, srv.AddressLabel(false), strings.Join(srv.Tags, " "),
	}, " "))
	return strings.Contains(haystack, strings.ToLower(query))
}

// visibleServers filters the catalog by tag chips and the search query.
func (a *App) visibleServers(servers []model.Server, query string, selectedTags []string) []model.Server {
	query = strings.TrimSpace(query)
	out := make([]model.Server, 0, len(servers))
	for _, srv := range servers {
		if matchesServer(srv, query, selectedTags) {
			out = append(out, srv)
		}
	}
	return out
}

// dashboardToolbar is the row of tag filters and the search, arrange and
// add-server controls.
func (a *App) dashboardToolbar() {
	p := a.colors
	ui.Dynamic(func() {
		servers := a.servers.Get()
		if len(servers) == 0 {
			return
		}
		selected := a.selectedTags.Get()
		row := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Padding(16, 24, 0, 24), s.Gap(8), s.Align(s.Center),
		))
		row.Children(func() {
			filters := ui.Row().Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center), s.Overflow(s.Clip),
			))
			filters.Children(func() {
				a.dashboardTagChip("All", len(selected) == 0, func() { a.selectedTags.Set(nil) })
				for _, tag := range allTags(servers) {
					tag := tag
					a.dashboardTagChip(tag, slices.Contains(selected, tag), func() {
						a.toggleTag(tag)
					})
				}
			})
			searchOpen := a.searchOpen.Get()
			label := "Search"
			icon := iui.SearchIcon
			if searchOpen {
				label = "Hide search"
				icon = iui.FilterIcon
			}
			sb := iui.IconButton(label, icon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() {
					a.searchOpen.Set(!a.searchOpen.Peek())
					if !a.searchOpen.Peek() {
						a.serverQuery.Set("")
					}
				},
			})
			sb.Style(s.Of(s.TextColor(func() s.Color {
				if searchOpen {
					return p.Primary
				}
				return p.OnSurfaceVariant
			}())))
			if len(servers) > 1 {
				arranging := a.arranging.Get()
				alabel := "Arrange servers"
				aicon := iui.DragIndicatorIcon
				if arranging {
					alabel = "Done"
					aicon = iui.CheckIcon
				}
				ab := iui.IconButton(alabel, aicon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { a.arranging.Set(!a.arranging.Peek()) },
				})
				ab.Style(s.Of(s.TextColor(func() s.Color {
					if arranging {
						return p.Primary
					}
					return p.OnSurfaceVariant
				}())))
			}
			a.tonalButton("Add server", iui.AddIcon, func() { a.openServerEditor(nil) })
		})
	})
}

func (a *App) toggleTag(tag string) {
	current := a.selectedTags.Peek()
	if i := slices.Index(current, tag); i >= 0 {
		next := append(append([]string(nil), current[:i]...), current[i+1:]...)
		a.selectedTags.Set(next)
		return
	}
	next := append(append([]string(nil), current...), tag)
	a.selectedTags.Set(next)
}

func (a *App) dashboardSearch() {
	ui.Show(a.searchOpen, func() {
		ui.Box().Style(s.Of(
			panelRevealMotion, s.Enter(s.Opacity(0), s.Y(-6)), s.Exit(s.Opacity(0), s.Y(-6)),
			s.Width(s.Fill), s.Padding(12, 24, 0, 24),
		)).Children(func() {
			iui.SearchField(a.serverQuery, iui.SearchOptions{
				Placeholder: "Search servers by name, address, or tag",
				Size:        iui.SizeSmall,
			}).Style(s.Width(s.Fill))
		})
	})
}

func (a *App) dashboardGrid() {
	p := a.colors
	ui.Dynamic(func() {
		servers := a.servers.Get()
		if len(servers) == 0 {
			ui.Column().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(8)), s.Exit(s.Opacity(0)),
				s.Width(s.Fill), s.PaddingTop(72), s.PaddingX(24),
			)).Children(func() {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.DnsIcon,
					Title: "No servers yet",
					Body:  "Add an SSH host to start managing it from MaidKit.",
					Action: func() {
						a.tonalButton("Add server", iui.AddIcon, func() { a.openServerEditor(nil) })
					},
				})
			})
			return
		}
		visible := a.visibleServers(servers, a.serverQuery.Get(), a.selectedTags.Get())
		if len(visible) == 0 {
			ui.Box().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
				s.Width(s.Fill), s.PaddingTop(72), s.PaddingX(24), s.Align(s.Center),
			)).Children(func() {
				ui.Text("No servers match the current filter.").Style(
					s.Font(uiFontSans), s.FontSize(14), s.TextColor(p.OnSurfaceVariant),
				)
			})
			return
		}
		compact := a.boolSignal(settings.KeyCompactDashboard).Get()
		cardH := float32(244)
		if compact {
			cardH = 176
		}
		grid := ui.Box().Style(s.Of(
			s.Width(s.Fill), s.Padding(16, 24, 24, 24),
			s.Columns(s.RepeatAutoFill(s.Fr(1).Min(352))),
			s.AutoRows(s.Tracks(s.Fixed(cardH))),
			s.GapX(16), s.GapY(16), s.Align(s.Stretch),
		))
		grid.Children(func() {
			for _, srv := range visible {
				enter := ui.Box().Style(s.Of(
					s.Width(s.Fill), s.Height(s.Fill), cardEnterMotion,
					s.Enter(s.Opacity(0), s.Y(10), s.Scale(0.985)), s.Exit(s.Opacity(0), s.Scale(0.985)),
				))
				enter.Children(func() { a.serverCard(srv, compact) })
			}
		})
	})
}

// serverCard is one dashboard server card.
func (a *App) serverCard(srv model.Server, compact bool) {
	p := a.colors
	m := a.metricFor(srv.ID)
	card := ui.Box().Style(s.Of(
		cardMotion,
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Radius(radiusLg), s.Overflow(s.Clip), s.Background(p.Container),
		s.Hover(s.Background(blend(p.OnSurface, p.Container, 0.035))),
		s.Font(uiFontSans), s.TextColor(p.OnSurface),
	))
	card.OnClick(func() {
		if a.arranging.Peek() {
			return
		}
		a.openServerDetail(srv)
	})
	card.DragFrom(func() any {
		if a.arranging.Peek() {
			return srv.ID
		}
		return nil
	})
	card.OnDrop(func(id int64, _ ui.Point) {
		if id == srv.ID {
			return
		}
		a.moveServerBefore(id, srv.ID)
	})
	card.ContextMenu(func(menu *ui.Menu) {
		menu.Item("Open details").OnClick(func() { a.openServerDetail(srv) })
		menu.Item("New terminal").OnClick(func() { a.connectServer(srv) })
		menu.Item("Background tmux sessions…").OnClick(func() { a.openTmuxBrowser(srv) })
		menu.Item("Refresh statistics").OnClick(func() { a.refreshMetrics(srv) })
		menu.Separator()
		menu.Item("Open via MaidCafe daemon").Disabled(!hasMaidCafeTerminalRoute(srv)).OnClick(func() {
			a.openMaidCafeViaDaemon(srv)
		})
		menu.Item("Open via MaidCafe relay").Disabled(!hasMaidCafeDaemonID(srv)).OnClick(func() {
			a.openMaidCafeViaRelay(srv)
		})
		menu.Item("Check MaidCafe").OnClick(func() { a.checkMaidCafeFromCard(srv) })
		menu.Separator()
		menu.Item("Edit server").OnClick(func() {
			copy := srv
			a.openServerEditor(&copy)
		})
		menu.Separator()
		menu.Item("Delete server").OnClick(func() { a.deleteServer(srv) })
	})
	card.Children(func() {
		col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)))
		bodyGapTop := float32(16)
		bodyGapBottom := float32(12)
		bodyPadX := float32(16)
		if compact {
			bodyGapTop = 10
			bodyGapBottom = 8
			bodyPadX = 12
		}
		col.Children(func() {
			a.serverCardHeader(srv, m, compact)
			ui.Box().Style(s.Of(s.Height(bodyGapTop), s.NoShrink(true)))
			body := ui.Column().Style(s.Of(
				s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0),
				s.PaddingX(bodyPadX), s.Overflow(s.Clip),
			))
			body.Children(func() {
				ui.Dynamic(func() { a.serverCardBody(srv, m, compact) })
			})
			ui.Box().Style(s.Of(s.Height(bodyGapBottom), s.NoShrink(true)))
			a.serverCardFooter(srv, m, compact)
		})
	})
}

func (a *App) serverCardHeader(srv model.Server, m *serverMetric, compact bool) {
	p := a.colors
	padLeft := float32(20)
	padRight := float32(16)
	padTop := float32(16)
	gap := float32(12)
	if compact {
		padLeft = 16
		padRight = 12
		padTop = 12
		gap = 10
	}
	ui.Dynamic(func() {
		hide := a.boolSignal(settings.KeyHideServerAddresses).Get()
		arranging := a.arranging.Get()
		connected := m.status.Get() == "connected"
		info := m.info.Get()
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(padTop, padRight, 0, padLeft))).Children(func() {
			row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center)))
			row.Children(func() {
				icon := iui.DnsIcon
				if connected {
					icon = iui.DnsFillIcon
				}
				size := float32(22)
				if compact {
					size = 20
				}
				icon.Element(size).Style(s.Of(
					s.NoShrink(true),
					s.TextColor(func() s.Color {
						if connected {
							return p.Primary
						}
						return p.OnSurfaceVariant
					}()),
				))
				col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
				col.Children(func() {
					titleRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)))
					titleRow.Children(func() {
						ui.Text(srv.Name).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(15.5), s.FontWeight(s.Semibold),
							s.LineHeight(1.3), s.TextColor(p.OnSurface),
							s.NoWrap(true), s.Overflow(s.Clip), s.MinWidth(0),
						))
						if info != nil && info.System != "" {
							infoIcon := ui.Row().Style(s.Of(s.NoShrink(true), s.Align(s.Center)))
							infoIcon.Children(func() {
								iui.InfoIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant.Alpha(0.6)))
							})
							infoIcon.Tooltip(info.System)
						}
						if srv.ConnectionType == model.ConnectionSSH && tailscale.IsTailnetAddress(srv.Host) {
							badge := ui.Box().Style(s.Of(
								s.NoShrink(true), s.Padding(2, 7), s.Radius(radiusPill),
								s.Background(p.SecondaryContainer),
							))
							badge.Children(func() {
								ui.Text("tailnet").Style(s.Of(
									s.Font(uiFontSans), s.FontSize(10.5), s.LineHeight(1.25),
									s.TextColor(p.OnSecondaryContainer), s.NoWrap(true),
								))
							})
							badge.Tooltip("Reachable through embedded Tailscale")
						}
						if arranging {
							ui.Box().Style(s.Grow(1))
							iui.DragIndicatorIcon.Element(18).Style(s.Of(
								s.NoShrink(true), s.TextColor(p.OnSurfaceVariant),
							))
						}
					})
					ui.Text(srv.AddressLabel(hide)).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.LineHeight(1.35),
						s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
					))
					if len(srv.Tags) > 0 {
						tagMarginTop := float32(6)
						if compact {
							tagMarginTop = 4
						}
						tags := ui.Row().Style(s.Of(s.Gap(4), s.Wrap(true), s.Align(s.Center), s.MarginTop(tagMarginTop)))
						tags.Children(func() {
							for i, tag := range srv.Tags {
								if i >= 3 {
									break
								}
								tagChip := ui.Box().Style(s.Of(
									pillMotion,
									s.Padding(2, 6), s.Radius(radiusPill),
									s.Background(p.ContainerHighest.Alpha(0.7)),
								))
								tagChip.Children(func() {
									ui.Text(tag).Style(s.Of(
										s.Font(uiFontSans), s.FontSize(11), s.LineHeight(1.3),
										s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
									))
								})
							}
							if len(srv.Tags) > 3 {
								extra := ui.Box().Style(s.Of(
									s.Padding(2, 6), s.Radius(radiusPill),
									s.Background(p.ContainerHighest.Alpha(0.7)),
								))
								extra.Children(func() {
									ui.Text(fmt.Sprintf("+%d", len(srv.Tags)-3)).Style(s.Of(
										s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
									))
								})
							}
						})
					}
				})
				if info != nil && info.Stats != nil && info.Stats.Health != nil {
					a.serverHealthChip(info.Stats.Health, compact)
				}
			})
		})
	})
}

func (a *App) serverCardBody(srv model.Server, m *serverMetric, compact bool) {
	p := a.colors
	status := m.status.Get()
	detail := m.detail.Get()
	info := m.info.Get()
	metricsEnabled := a.boolSignal(settings.KeyServerMetricsEnabled).Get()
	isSSH := srv.ConnectionType == model.ConnectionSSH
	connected := status == "connected"
	connecting := status == "connecting"
	failed := status == "failed"

	message := func(icon iui.Icon, text string) {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Start), s.Padding(4, 0))).Children(func() {
			icon.Element(18).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			ui.Text(text).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.LineHeight(1.4),
				s.TextColor(p.OnSurfaceVariant), s.MaxLines(2), s.Overflow(s.Clip),
			)).Style(s.Grow(1))
		})
	}

	switch {
	case !metricsEnabled:
		message(iui.VisibilityOffIcon, "Metrics are turned off in Settings › Connections, so nothing is collected from this server.")
		return
	case !isSSH && (info == nil || info.Stats == nil):
		if srv.ConnectionType == model.ConnectionSerial {
			message(iui.InsightsIcon, "Serial console")
		} else {
			message(iui.CloudIcon, "MaidCafe daemon terminal")
		}
		return
	case !srv.CollectStats && !srv.CollectSystemInfo:
		message(iui.VisibilityOffIcon, "Information collection is disabled for this server.")
		return
	case connecting:
		message(iui.HourglassTopIcon, "Establishing SSH session…")
		return
	case failed && (info == nil || info.Stats == nil):
		if detail == "" {
			detail = "Connect to view load, memory, and uptime."
		}
		message(iui.InsightsIcon, detail)
		return
	case !connected && (info == nil || info.Stats == nil):
		message(iui.InsightsIcon, "Connect to view load, memory, and uptime.")
		return
	}
	var stats *serverStats
	var system string
	if info != nil {
		stats = info.Stats
		system = info.System
	}
	if stats == nil && (system == "" || !srv.CollectSystemInfo) {
		if srv.CollectStats {
			message(iui.SyncIcon, "Fetching server information…")
		} else {
			message(iui.InsightsIcon, "Performance statistics are unavailable on this host.")
		}
		return
	}
	if stats == nil {
		message(iui.InsightsIcon, "Performance statistics are unavailable on this host.")
		return
	}
	// Three stat tiles: load, memory, uptime.
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(8), s.Align(s.Start),
		s.Dynamic(func() s.Attr {
			if compact {
				return s.Padding(2, 0)
			}
			return s.Padding(4, 0)
		}),
	))
	row.Children(func() {
		usedKB := stats.MemTotalKB - stats.MemAvailableKB
		var memRatio float64
		if stats.MemTotalKB > 0 {
			memRatio = float64(usedKB) / float64(stats.MemTotalKB)
			if memRatio < 0 {
				memRatio = 0
			}
			if memRatio > 1 {
				memRatio = 1
			}
		}
		tile := func(value, detail string, valueColor s.Color, progress *float64, progressColor s.Color) {
			tilePad := float32(6)
			if compact {
				tilePad = 4
			}
			col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Padding(tilePad, tilePad)))
			col.Children(func() {
				ui.Text(value).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(func() float32 {
						if compact {
							return 16
						}
						return 22
					}()), s.FontWeight(s.Medium), s.LineHeight(1.2),
					s.TextColor(valueColor), s.NoWrap(true), s.Overflow(s.Clip),
				))
				if progress != nil {
					bar := ui.Box().Style(s.Of(
						barMotion,
						s.Width(s.Fill), s.Height(3), s.Radius(radiusPill), s.MarginTop(4), s.MarginBottom(4),
						s.Background(blend(p.OnSurface, p.Container, 0.08)),
					))
					bar.Children(func() {
						width := s.Percent(float32(*progress * 100))
						ui.Box().Style(s.Of(
							barMotion, s.Width(width), s.Height(3), s.Radius(radiusPill), s.Background(progressColor),
						))
					})
				} else {
					ui.Box().Style(s.Of(s.Height(6)))
				}
				ui.Text(detail).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.LineHeight(1.3),
					s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
				))
			})
		}
		loadColor := p.OnSurface
		switch loadTone(stats.Load1) {
		case 1:
			loadColor = p.Tertiary
		case 2:
			loadColor = p.Error
		}
		tile(fmt.Sprintf("%.2f", stats.Load1), "Load average", loadColor, nil, p.Primary)
		memColor := p.OnSurface
		progressColor := p.Primary
		switch memoryTone(memRatio) {
		case 1:
			memColor, progressColor = p.Tertiary, p.Tertiary
		case 2:
			memColor, progressColor = p.Error, p.Error
		}
		memPct := fmt.Sprintf("%d%%", int(memRatio*100+0.5))
		tile(memPct, fmt.Sprintf("%s / %s", formatBytes(usedKB), formatBytes(stats.MemTotalKB)),
			memColor, &memRatio, progressColor)
		tile(formatUptime(stats.Uptime), "Uptime", p.OnSurface, nil, p.Primary)
	})
}

func (a *App) serverCardFooter(srv model.Server, m *serverMetric, compact bool) {
	p := a.colors
	padX := float32(20)
	padY := float32(12)
	if compact {
		padX, padY = 14, 8
	}
	footer := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(6),
		s.Padding(padY, padX),
		s.Background(blend(p.ContainerHigh, p.Container, 0.45)),
	))
	footer.Children(func() {
		ui.Dynamic(func() {
			status := m.status.Get()
			sshConnected := m.sshConnected.Get()
			info := m.info.Get()
			statsFromDaemon := info != nil && info.FromDaemon
			connected := status == "connected" || statsFromDaemon
			connecting := status == "connecting" && !sshConnected
			failed := status == "failed" && !statsFromDaemon
			metricsEnabled := a.boolSignal(settings.KeyServerMetricsEnabled).Get()
			isSSH := srv.ConnectionType == model.ConnectionSSH

			// Status line, grown to push the actions to the trailing edge.
			line := ui.Row().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center)))
			line.Children(func() {
				dx := func() float32 { return 7 }
				switch {
				case connected:
					ui.Box().Style(s.Of(s.Width(dx()), s.Height(dx()), s.Radius(iui.RadiusCapsule), s.Background(p.Primary)))
					latencyText := ""
					upText := ""
					measuresLatency := sshConnected || !statsFromDaemon
					if info != nil {
						if measuresLatency && info.Latency > 0 {
							ms := info.Latency.Milliseconds()
							if ms < 1 {
								ms = 1
							}
							tone := latencyTone(ms)
							c := p.OnSurfaceVariant
							if tone == 1 {
								c = p.Tertiary
							} else if tone == 2 {
								c = p.Error
							}
							latencyText = fmt.Sprintf("%d ms", ms)
							ui.Text(latencyText).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium),
								s.TextColor(c), s.NoWrap(true),
							))
						}
						if info.Stats != nil && info.Stats.Uptime > 0 {
							upText = formatUptime(info.Stats.Uptime) + " up"
						}
					}
					if upText != "" {
						text := "Connected · " + upText
						if latencyText != "" {
							text = " · " + upText
						}
						ui.Text(text).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
							s.NoWrap(true), s.Overflow(s.Clip), s.MinWidth(0),
						))
					} else if latencyText == "" {
						ui.Text("Connected").Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
						))
					}
				case connecting:
					ui.Box().Style(s.Of(s.Width(7), s.Height(7), s.Radius(iui.RadiusCapsule), s.Background(p.Tertiary)))
					ui.Text("Connecting").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
					))
				case failed:
					ui.Box().Style(s.Of(s.Width(7), s.Height(7), s.Radius(iui.RadiusCapsule), s.Background(p.Error)))
					ui.Text("Failed").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
					))
				default:
					ui.Box().Style(s.Of(s.Width(7), s.Height(7), s.Radius(iui.RadiusCapsule), s.Background(p.Outline)))
					ui.Text("Not connected").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
					))
				}
				if connecting {
					a.appSpinner(16).Label("Connecting")
				}
			})
			offersConnect := isSSH && metricsEnabled && !sshConnected && !connecting
			if offersConnect {
				connect := ui.ButtonBase().Label("Connect").Style(s.Of(
					controlMotion, s.Padding(6, 10), s.Radius(radiusMd),
					s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold),
					s.TextColor(p.Primary), s.Background(s.Transparent),
					s.Hover(s.Background(p.ContainerHigh)),
					s.Pressed(s.Background(p.ContainerHighest)),
				))
				connect.OnClick(func() { a.connectMetrics(srv) })
				connect.Children(func() { ui.Text("Connect") })
			}
			if isSSH {
				a.quickActionButton("New terminal", iui.TerminalIcon, !connecting, func() { a.connectServer(srv) })
				a.quickActionButton("Open file management", iui.FolderIcon, !connecting, func() { a.openFilesForServer(srv) })
			}
		})
	})
}

// quickActionButton is the small outlined icon button in a card's footer.
func (a *App) quickActionButton(label string, icon iui.Icon, enabled bool, onClick func()) {
	p := a.colors
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
		controlMotion, s.Width(30), s.Height(30), s.NoShrink(true), s.Radius(radiusSm),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Transparent), s.TextColor(p.OnSurfaceVariant),
		s.BorderWidth(1), s.BorderColor(p.OutlineVariant.Alpha(0.4)),
		s.Hover(s.Background(p.OnSurface.Alpha(0.06)), s.TextColor(p.OnSurface)),
	))
	if !enabled {
		btn.Disabled(true)
	} else {
		btn.OnClick(onClick)
	}
	btn.Children(func() { icon.Element(16) })
}

// serverHealthChip renders the MaidCafe host health score pill (matching
// Flutter's ServerHealthChip).
func (a *App) serverHealthChip(health *model.ServerHealth, compact bool) {
	if health == nil {
		return
	}
	p := a.colors
	color := p.Primary
	bandLabel := "Healthy"
	switch health.Status {
	case model.HealthDegraded:
		color = p.Tertiary
		bandLabel = "Degraded"
	case model.HealthCritical:
		color = p.Error
		bandLabel = "Critical"
	}
	padV, padH := float32(3), float32(8)
	iconSize, fontSize := float32(14), float32(12)
	if compact {
		padV, padH = 1, 6
		iconSize, fontSize = 12, 11
	}
	chip := ui.Row().Tooltip(fmt.Sprintf("Health score %d (%s)", health.Score, bandLabel)).Style(s.Of(
		pillMotion, s.Enter(s.Opacity(0), s.Scale(0.92)), s.Exit(s.Opacity(0), s.Scale(0.92)),
		s.NoShrink(true), s.Align(s.Center), s.Gap(4),
		s.Padding(padV, padH), s.Radius(iui.RadiusCapsule),
		s.Background(color.Alpha(0.14)),
	))
	chip.Children(func() {
		iui.InsightsIcon.Element(iconSize).Style(s.TextColor(color), s.NoShrink(true))
		ui.Text(fmt.Sprintf("%d", health.Score)).Style(s.Of(
			s.Font(uiFontSans), s.FontSize(fontSize), s.FontWeight(s.Semibold),
			s.TextColor(p.OnSurface), s.NoWrap(true),
		))
	})
}

// moveServerBefore persists a drag reorder: move dragged id before targetID.
func (a *App) moveServerBefore(dragged, target int64) {
	if dragged == target || a.store == nil {
		return
	}
	servers := a.servers.Peek()
	ids := make([]int64, 0, len(servers))
	for _, srv := range servers {
		if srv.ID != dragged {
			ids = append(ids, srv.ID)
		}
	}
	idx := slices.Index(ids, target)
	if idx < 0 {
		ids = append(ids, dragged)
	} else {
		ids = append(ids[:idx], append([]int64{dragged}, ids[idx:]...)...)
	}
	if err := a.store.ReorderServers(a.ctx, ids); err != nil {
		a.notify(iui.ToneDanger, "Could not save server order: "+err.Error())
		return
	}
	a.refreshData()
}

func humanTime(t time.Time) string {
	now := time.Now()
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	default:
		return t.Local().Format("2006-01-02 15:04")
	}
}
