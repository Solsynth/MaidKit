package app

import (
	"fmt"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/plugins/terminal"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) terminalPage() {
	p := a.colors
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0),
		s.Background(p.ContainerLowest), s.Padding(0, 8, 8, 8),
	)).Children(func() {
		box := ui.Column().Style(s.Of(
			cardMotion,
			s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0),
			s.Radius(iui.RadiusCard), s.Overflow(s.Clip),
			s.Background(p.ContainerLow),
			s.BorderWidth(1), s.BorderColor(p.OutlineVariant.Alpha(0.55)),
		))
		box.Children(func() {
			ui.DynamicOn(a.activeSession.Get, func(id string) {
				sess := a.sessionByID(id)
				if sess == nil {
					a.terminalEmptyState()
					return
				}
				a.sessionPane(sess)
			})
		})
	})
}

func (a *App) terminalEmptyState() {
	ui.Column().Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0), s.Y(8)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24),
	)).Children(func() {
		iui.EmptyState(iui.EmptyStateOptions{
			Icon:  iui.CodeIcon,
			Title: "No terminal sessions",
			Body:  "Open a local shell or pick a server to start an SSH session. Tabs stay open while you switch pages.",
			Action: func() {
				iui.ButtonPrimary("Local shell", iui.ButtonOptions{OnClick: a.openLocalTerminalHere})
				iui.Button("Browse servers", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.selectDashboardTab})
			},
		})
	})
}

func (a *App) terminalBackgroundColor() s.Color {
	cfg := a.prefs.Snapshot()
	if a.dark.Get() {
		return argb(cfg.TerminalDarkTheme.Background)
	}
	return argb(cfg.TerminalLightTheme.Background)
}

func (a *App) sessionPane(sess *session) {
	a.sessionPaneFocused(sess, true)
}

func (a *App) sessionPaneFocused(sess *session, focus bool) {
	a.sessionPaneInWorkspace(sess, nil, "", focus, true)
}

func (a *App) sessionPaneInWorkspace(sess *session, tab *workspaceTab, paneID string, focus, multi bool) {
	p := a.colors
	ui.Column().Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Grow(1),
	)).Children(func() {
		// Clean Flutter-style terminal pane header (38dp, transparent on sheet).
		a.terminalPaneHeader(sess, tab, paneID, multi)

		// Collapsible find bar.
		ui.Show(sess.findOpen, func() {
			a.terminalFindBar(sess)
		})

		// Terminal viewport body.
		body := ui.Column().Style(s.Of(
			s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0),
			s.Overflow(s.Clip),
		))
		body.Children(func() {
			ui.Show(sess.ready, func() {
				panel := ui.Box().Style(s.Of(
					pageMotion, s.Enter(s.Opacity(0), s.Scale(0.995)), s.Exit(s.Opacity(0)),
					s.Width(s.Fill), s.Height(s.Fill),
					s.Dynamic(func() s.Attr {
						return s.Background(a.terminalBackgroundColor())
					}),
				))
				panel.Children(func() {
					termView := terminal.View(sess.term).Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
					sess.view = termView
					if focus {
						termView.Focus()
					}
				})
			}, func() {
				ui.Column().Style(s.Of(
					pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
					s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
					s.Gap(12), s.Padding(24),
				)).Children(func() {
					ui.Dynamic(func() {
						if sess.status.Get() == "failed" {
							ui.Box().Style(s.Of(s.TextColor(p.Error), s.Align(s.Center))).Children(func() {
								iui.ErrorIcon.Element(28)
							})
							ui.Text("Could not open the terminal").Style(
								s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(p.OnSurface), s.TextAlign(s.Center),
							)
							ui.Text(sess.detail.Get()).Style(
								s.FontSize(iui.FontLabelSize), s.TextColor(p.Error), s.TextAlign(s.Center),
								s.MaxWidth(520), s.LineHeight(1.5),
							)
						} else {
							spinnerBox := ui.Box().Style(s.Of(
								s.Padding(8, 18), s.Radius(iui.RadiusCapsule),
								s.Background(p.Container),
								s.Align(s.Center), s.Justify(s.Center),
							))
							spinnerBox.Children(func() {
								iui.OutlineSpinner(iui.OutlineSpinnerOptions{
									Color: p.Primary,
									Label: "Connecting",
								})
								ui.Text("Connecting…").Style(
									s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
								)
							})
							if detail := sess.detail.Get(); detail != "" && detail != "Connecting…" {
								ui.Text(detail).Style(s.FontSize(iui.FontLabelSize), s.TextColor(p.OnSurfaceVariant))
							}
						}
					})
					ui.Row().Style(s.Gap(8), s.Justify(s.Center)).Children(func() {
						iui.Button("Close tab", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() { a.closeSession(sess.ID) }})
					})
				})
			})
		})

		// Flutter-style bottom status bar.
		a.terminalStatusBar(sess)
	})
}

func (a *App) terminalPaneHeader(sess *session, tab *workspaceTab, paneID string, multi bool) {
	p := a.colors
	focused := func() bool {
		if tab == nil {
			return true
		}
		return tab.focused.Get() == paneID && a.workspaceSelected.Get() == tab.ID
	}
	head := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(38), s.NoShrink(true),
		s.Gap(8), s.Align(s.Center), s.Padding(0, 8, 0, 16),
		s.Background(s.Transparent),
	))
	if tab != nil {
		head.Label("Pane handle")
		head.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind != ui.PointerPress {
				return
			}
			if ev.Button == 2 && multi {
				a.workspaceClosePane(tab.ID, paneID, true)
				return
			}
			if ev.Button == 0 {
				a.workspaceFocusPane(tab.ID, paneID)
			}
		})
		head.ContextMenu(func(menu *ui.Menu) {
			menu.Item("Split right").OnClick(func() {
				a.workspaceSplitPane(tab.ID, paneID, axisHorizontal)
			})
			menu.Item("Split down").OnClick(func() {
				a.workspaceSplitPane(tab.ID, paneID, axisVertical)
			})
			if multi {
				menu.Item("Swap pane").OnClick(func() {
					a.workspaceSwapPaneWithNext(tab.ID, paneID)
				})
				menu.Separator()
				menu.Item("Close pane").Danger().OnClick(func() {
					a.workspaceClosePane(tab.ID, paneID, true)
				})
			}
		})
	}
	head.Children(func() {
		iui.TerminalIcon.Element(16).Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
			if focused() {
				return s.TextColor(p.Primary)
			}
			return s.TextColor(p.OnSurfaceVariant)
		}))
		ui.DynamicOn(sess.title.Get, func(title string) {
			if title == "" {
				title = sess.ServerName
			}
			ui.Text(title).Style(
				s.Grow(1), s.MinWidth(0),
				s.Font(uiFontSans), s.FontSize(13),
				s.NoWrap(true), s.Overflow(s.Clip),
				s.Dynamic(func() s.Attr {
					if focused() {
						return s.Of(s.TextColor(p.OnSurface), s.FontWeight(s.Semibold))
					}
					return s.Of(s.TextColor(p.OnSurfaceVariant), s.FontWeight(s.Medium))
				}),
			)
		})
		iui.IconButton("Find in terminal", iui.SearchIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall,
			OnClick: func() { a.setSessionFind(sess.ID, !sess.findOpen.Peek()) },
		})
		if tab != nil {
			iui.IconButton("Split right", iui.SwapHorizIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { a.workspaceSplitPane(tab.ID, paneID, axisHorizontal) },
			})
		}
		if multi {
			iui.IconButton("Close pane", iui.CloseIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() {
					if tab != nil {
						a.workspaceClosePane(tab.ID, paneID, true)
					} else {
						a.closeSession(sess.ID)
					}
				},
			})
		}
	})
}

func (a *App) terminalFindBar(sess *session) {
	p := a.colors
	bar := ui.Row().Style(s.Of(
		panelRevealMotion, s.Enter(s.Opacity(0), s.Y(-8)), s.Exit(s.Opacity(0), s.Y(-8)),
		s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(6, 12),
		s.Background(p.Container), s.BorderWidth(1, 0, 1, 0), s.BorderColor(p.OutlineVariant.Alpha(0.5)),
	))
	bar.Children(func() {
		field := ui.TextInput(sess.findQuery)
		field.Style(s.Of(
			controlMotion,
			s.Width(240), s.Height(28), s.Padding(4, 10), s.Radius(iui.RadiusControl),
			s.Background(p.ContainerLowest), s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
			s.TextColor(p.OnSurface), s.FontSize(12.5),
		))
		field.Placeholder("Find in terminal")
		field.OnChange(func() { a.runSessionSearch(sess) })
		field.OnSubmit(func() { a.nextSessionSearch(sess, false) })
		field.Focus()
		ui.Dynamic(func() {
			st := sess.searchStatus.Get()
			text := ""
			if st.Text != "" {
				if st.Total == 0 {
					if st.Searching {
						text = "Searching…"
					} else {
						text = "No matches"
					}
				} else {
					text = fmt.Sprintf("%d of %d", st.Selected, st.Total)
				}
			}
			ui.Text(text).Style(s.FontSize(iui.FontLabelSize), s.TextColor(p.OnSurfaceVariant), s.MinWidth(76))
		})
		iui.IconButton("Previous match", iui.ChevronLeftIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall,
			OnClick: func() { a.nextSessionSearch(sess, true) },
		})
		iui.IconButton("Next match", iui.ChevronRightIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall,
			OnClick: func() { a.nextSessionSearch(sess, false) },
		})
		iui.IconButton("Close find", iui.CloseIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall,
			OnClick: func() { a.setSessionFind(sess.ID, false) },
		})
	})
}

func (a *App) terminalStatusBar(sess *session) {
	p := a.colors
	bar := ui.Row().Style(s.Of(
		statusBarMotion, s.Enter(s.Opacity(0), s.Y(8)), s.Exit(s.Opacity(0), s.Y(8)),
		s.Width(s.Fill), s.Height(32), s.NoShrink(true),
		s.Align(s.Center), s.Gap(8), s.Padding(4, 12, 4, 12),
		s.Background(p.ContainerLow), s.Overflow(s.Clip),
	))
	bar.Children(func() {
		// Transport pill.
		a.statusPill(func() {
			icon := iui.TerminalIcon
			if sess.tmuxName != "" {
				icon = iui.CodeIcon
			}
			icon.Element(13).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			if sess.tmuxName != "" {
				ui.Text("tmux").Style(s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true))
			}
		})

		// Connection status + server identity pill.
		a.statusPill(func() {
			ui.Dynamic(func() {
				dotColor := p.Primary
				label := "Connected"
				switch sess.status.Get() {
				case "connecting":
					dotColor = p.Warning
					label = "Connecting"
				case "failed":
					dotColor = p.Error
					label = "Failed"
				case "closed":
					dotColor = p.OnSurfaceVariant
					label = "Disconnected"
				}
				ui.Box().Style(s.Of(
					controlMotion,
					s.Width(7), s.Height(7), s.Radius(iui.RadiusCapsule),
					s.Background(dotColor), s.NoShrink(true),
				))
				ui.Text(label).Style(
					s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium),
					s.TextColor(dotColor), s.NoWrap(true), s.NoShrink(true),
				)
				name := sess.ServerName
				if name == "" {
					name = sess.title.Get()
				}
				ui.Text(name).Style(
					s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Semibold),
					s.TextColor(p.OnSurface), s.NoWrap(true), s.NoShrink(true),
				)
			})
		})

		// Live latency and OS/kernel pills when connected to a monitored server.
		if sess.ServerID != nil {
			m := a.metricFor(*sess.ServerID)
			ui.Dynamic(func() {
				info := m.info.Get()
				if info == nil {
					return
				}
				if info.Latency > 0 {
					ms := info.Latency.Milliseconds()
					tone := p.Success
					switch latencyTone(ms) {
					case 2:
						tone = p.Error
					case 1:
						tone = p.Warning
					}
					a.statusPill(func() {
						ui.Text(fmt.Sprintf("%d ms", ms)).Style(
							s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium),
							s.TextColor(tone), s.NoWrap(true),
						)
					})
				}
				if info.System != "" {
					a.statusPill(func() {
						ui.Text(info.System).Style(
							s.Font(uiFontSans), s.FontSize(11.5),
							s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
						)
					})
				}
			})
		}
	})
}

func (a *App) statusPill(content func()) {
	p := a.colors
	pill := ui.Row().Style(s.Of(
		pillMotion, s.Enter(s.Opacity(0), s.Scale(0.92)), s.Exit(s.Opacity(0), s.Scale(0.92)),
		s.Align(s.Center), s.Gap(6), s.Padding(3, 10),
		s.Radius(iui.RadiusCapsule), s.Background(p.ContainerHigh.Alpha(0.75)),
		s.NoShrink(true),
	))
	pill.Children(content)
}
