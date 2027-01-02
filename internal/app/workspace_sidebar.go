package app

import (
	"fmt"
	"strconv"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

const (
	sidebarMinWidth     float32 = 260
	sidebarDefaultWidth float32 = 360
	sidebarMaxWidth     float32 = 640

	sidebarSectionFiles = "files"
	sidebarSectionAgent = "agent"

	sidebarTransferFollow = "follow"
	sidebarTransferFixed  = "fixed"
)

var (
	sidebarClosedIcon = iui.SVGIcon(ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zm0 2v12h10V6H4zm12 0v12h4V6h-4z"/></svg>`)))
	sidebarOpenIcon   = iui.SVGIcon(ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zm0 2v12h10V6H4z"/></svg>`)))
	psychologyIcon    = iui.SVGIcon(ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M13 3C9.2 3 6.2 5.9 6 9.7L4.1 12.2c-.4.5 0 1.3.7 1.3H6v3c0 1.1.9 2 2 2h1v3h7v-4.7c2.4-1.2 4-3.7 4-6.3 0-3.9-3.1-7-7-7zm1 12.5V19h-3v-3H9c-.6 0-1-.4-1-1v-4c0-.6-.4-1-1-1H5.8l1.2-1.6c.2-.3.4-.7.4-1.1.2-2.7 2.4-4.8 5.1-4.8 2.8 0 5.1 2.3 5.1 5.1 0 2.1-1.3 4.1-3.3 4.9-.5.2-.8.7-.8 1.2V15.5z"/><circle cx="13" cy="10" r="1.5"/></svg>`)))
	linkIcon          = iui.SVGIcon(ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M3.9 12c0-1.71 1.39-3.1 3.1-3.1h4V7H7c-2.76 0-5 2.24-5 5s2.24 5 5 5h4v-1.9H7c-1.71 0-3.1-1.39-3.1-3.1zM8 13h8v-2H8v2zm9-6h-4v1.9h4c1.71 0 3.1 1.39 3.1 3.1s-1.39 3.1-3.1 3.1h-4V17h4c2.76 0 5-2.24 5-5s-2.24-5-5-5z"/></svg>`)))
	unfoldMoreIcon    = iui.SVGIcon(ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M12 5.83 15.17 9l1.41-1.41L12 3 7.41 7.59 8.83 9 12 5.83zm0 12.34L8.83 15l-1.41 1.41L12 21l4.59-4.59L15.17 15 12 18.17z"/></svg>`)))
)

// workspaceSidebarState mirrors Flutter's WorkspaceSidebarState: a persistent,
// user-toggled right sidebar shared across all workspace tabs, hosting Files
// (following the active terminal or pinned to a server) and Agent chat.
type workspaceSidebarState struct {
	visible        *ui.Signal[bool]
	section        *ui.Signal[string] // sidebarSectionFiles | sidebarSectionAgent
	transferMode   *ui.Signal[string] // sidebarTransferFollow | sidebarTransferFixed
	fixedServerID  *ui.Signal[int64]
	lastFollowID   *ui.Signal[int64]
	width          *ui.Signal[float32]
	hostPickerOpen *ui.Signal[bool]
}

func newWorkspaceSidebarState() *workspaceSidebarState {
	return &workspaceSidebarState{
		visible:        ui.NewSignal(false),
		section:        ui.NewSignal(sidebarSectionFiles),
		transferMode:   ui.NewSignal(sidebarTransferFollow),
		fixedServerID:  ui.NewSignal[int64](0),
		lastFollowID:   ui.NewSignal[int64](0),
		width:          ui.NewSignal(sidebarDefaultWidth),
		hostPickerOpen: ui.NewSignal(false),
	}
}

func (st *workspaceSidebarState) toggleVisible() {
	if st == nil {
		return
	}
	next := !st.visible.Peek()
	st.visible.Set(next)
	if !next {
		st.hostPickerOpen.Set(false)
	}
}

func (st *workspaceSidebarState) setSection(section string) {
	if st == nil || st.section.Peek() == section {
		return
	}
	st.section.Set(section)
	st.hostPickerOpen.Set(false)
}

func (st *workspaceSidebarState) setTransferMode(mode string) {
	if st == nil || st.transferMode.Peek() == mode {
		return
	}
	st.transferMode.Set(mode)
}

func (st *workspaceSidebarState) setFixedServer(id int64) {
	if st == nil {
		return
	}
	st.fixedServerID.Set(id)
}

func (st *workspaceSidebarState) openFiles(serverID int64) {
	if st == nil {
		return
	}
	if serverID > 0 {
		st.lastFollowID.Set(serverID)
		if st.transferMode.Peek() == sidebarTransferFixed {
			st.fixedServerID.Set(serverID)
		}
	}
	st.section.Set(sidebarSectionFiles)
	st.visible.Set(true)
}

func (st *workspaceSidebarState) openAgent() {
	if st == nil {
		return
	}
	st.section.Set(sidebarSectionAgent)
	st.visible.Set(true)
}

// activeTerminalServerID returns the server id of the selected workspace tab's
// focused (or first) terminal, or 0 when the tab is not showing an SSH terminal.
func (a *App) activeTerminalServerID() int64 {
	tab := a.workspaceSelectedTab()
	if tab == nil {
		return 0
	}
	data := tab.dataPeek()
	if data == nil {
		return 0
	}
	if focusedID := tab.focused.Peek(); focusedID != "" {
		if pane := data.Panes[focusedID]; pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal {
			if sess := a.sessionByID(pane.Content.SessionID); sess != nil && sess.ServerID != nil {
				return *sess.ServerID
			}
		}
	}
	for _, pane := range data.Panes {
		if pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal {
			if sess := a.sessionByID(pane.Content.SessionID); sess != nil && sess.ServerID != nil {
				return *sess.ServerID
			}
		}
	}
	return 0
}

// sidebarToggleButton renders the top-right sidebar visibility button inside
// the workspace tab bar, matching the Flutter version's chrome.
func (a *App) sidebarToggleButton() {
	p := a.colors
	ui.Dynamic(func() {
		open := a.sidebar.visible.Get()
		icon := sidebarClosedIcon
		label := "Show sidebar"
		bg := s.Transparent
		fg := p.OnSurfaceVariant
		if open {
			icon = sidebarOpenIcon
			label = "Hide sidebar"
			bg = p.ContainerHigh
			fg = p.OnSurface
		}
		btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
			s.Width(28), s.Height(26), s.Padding(0), s.NoShrink(true),
			s.Radius(iui.RadiusControl), s.Background(bg),
			s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Background(p.ContainerHigh)),
			s.Pressed(s.Background(p.ContainerHighest)),
		))
		btn.OnClick(a.sidebar.toggleVisible)
		btn.Children(func() {
			icon.Element(18).Style(s.TextColor(fg))
		})
	})
}

// workspaceWithSidebar wraps the workspace tab strip content with the
// persistent right sidebar, keeping them separated by canvas space without a
// divider rule (matching Flutter's WorkspaceSidebar layout).
func (a *App) workspaceWithSidebar() {
	// Track the active terminal's server whenever the selection changes so
	// follow mode remembers the most recent host across dashboard switches.
	ui.Effect(func() {
		_ = a.workspaceSelected.Get()
		_ = a.workspaceTabs.Get()
		if id := a.activeTerminalServerID(); id > 0 && a.sidebar.lastFollowID.Peek() != id {
			a.sidebar.lastFollowID.Set(id)
		}
	})
	ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0),
		s.Align(s.Stretch),
	)).Children(func() {
		ui.Box().Style(s.Of(
			s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		)).Children(func() {
			a.workspaceTabsView()
			a.tmuxBrowserDialog()
		})
		ui.Box().Style(s.Of(
			sidebarMotion,
			s.NoShrink(true), s.Height(s.Fill), s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				if !a.sidebar.visible.Get() {
					return s.Of(s.Width(0), s.MinWidth(0), s.Padding(0), s.Opacity(0))
				}
				w := a.sidebar.width.Get()
				if w < sidebarMinWidth {
					w = sidebarMinWidth
				}
				if w > sidebarMaxWidth {
					w = sidebarMaxWidth
				}
				return s.Of(s.Width(w), s.MinWidth(w), s.Padding(0, 8, 8, 0), s.Opacity(1))
			}),
		)).Children(func() {
			ui.Show(a.sidebar.visible, func() {
				a.workspaceSidebar()
			})
		})
	})
}

func (a *App) workspaceSidebar() {
	p := a.colors
	st := a.sidebar
	card := ui.Column().Style(s.Of(
		sidebarMotion, s.Enter(s.Opacity(0), s.X(24)), s.Exit(s.Opacity(0), s.X(16)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLow), s.Radius(radiusLg),
		s.BorderWidth(1), s.BorderColor(p.OutlineVariant.Alpha(0.32)),
		s.Overflow(s.Clip),
	))
	card.Children(func() {
		// Top segmented switcher: Files | Agent.
		ui.Box().Style(s.Of(
			s.Width(s.Fill), s.NoShrink(true),
			s.Padding(8, 8, 4, 8),
		)).Children(func() {
			ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(3), s.Gap(3),
				s.Radius(radiusMd), s.Background(p.Container),
				s.Align(s.Center),
			)).Children(func() {
				a.sidebarSectionButton(sidebarSectionFiles, "Files", iui.FolderIcon)
				a.sidebarSectionButton(sidebarSectionAgent, "Agent", iui.SmartToyIcon)
			})
		})
		ui.Box().Style(s.Of(
			s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0),
		)).Children(func() {
			ui.Dynamic(func() {
				if st.section.Get() == sidebarSectionAgent {
					a.sidebarAgentSection()
					return
				}
				a.sidebarFilesSection()
			})
		})
	})
}

func (a *App) sidebarSectionButton(key, label string, icon iui.Icon) {
	p := a.colors
	st := a.sidebar
	ui.Dynamic(func() {
		selected := st.section.Get() == key
		bg := s.Transparent
		fg := p.OnSurfaceVariant
		weight := s.Medium
		if selected {
			bg = p.SecondaryContainer
			fg = p.OnSecondaryContainer
			weight = s.Semibold
		}
		btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
			tabMotion, s.Grow(1), s.MinWidth(0), s.Height(32),
			s.Padding(0, 8), s.Gap(6),
			s.Align(s.Center), s.Justify(s.Center),
			s.Radius(radiusSm), s.Background(bg),
			s.Hover(s.Background(p.ContainerHigh)),
		))
		if selected {
			btn.Style(s.Hover(s.Background(p.SecondaryContainer)))
		}
		btn.OnClick(func() { st.setSection(key) })
		btn.Children(func() {
			icon.Element(16).Style(s.TextColor(fg), s.NoShrink(true))
			ui.Text(label).Style(
				s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(weight),
				s.TextColor(fg), s.NoWrap(true),
			)
		})
	})
}

// --- Files section ---

func (a *App) sidebarResolveTransferServer(servers []model.Server) (model.Server, bool, int64) {
	st := a.sidebar
	activeID := a.activeTerminalServerID()
	followedID := activeID
	if followedID == 0 {
		followedID = st.lastFollowID.Get()
	}
	mode := st.transferMode.Get()
	targetID := followedID
	if mode == sidebarTransferFixed {
		targetID = st.fixedServerID.Get()
	}
	for _, srv := range servers {
		if srv.ID == targetID {
			return srv, true, followedID
		}
	}
	return model.Server{}, false, followedID
}

func (a *App) sidebarFilesSection() {
	p := a.colors
	st := a.sidebar
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
	)).Children(func() {
		ui.Dynamic(func() {
			servers := a.filesServers(a.servers.Get())
			target, hasTarget, followedID := a.sidebarResolveTransferServer(servers)
			mode := st.transferMode.Get()
			isFollow := mode == sidebarTransferFollow

			// Sync the shared fileManager state to the resolved server.
			if hasTarget && a.fileManager != nil {
				wantSel := strconv.FormatInt(target.ID, 10)
				if a.fileManager.serverSel.Peek() != wantSel {
					a.fileManager.serverSel.Set(wantSel)
					a.filesServerChanged()
				} else if a.fileManager.dir.Peek() == "" && !a.fileManager.loading.Peek() && a.fileManager.errorMsg.Peek() == "" {
					a.filesLoadInitial(target)
				}
			}

			// Host target bar.
			ui.Box().Style(s.Of(
				s.Width(s.Fill), s.NoShrink(true),
				s.Padding(4, 8, 4, 8),
			)).Children(func() {
				a.sidebarFileTargetBar(servers, target, hasTarget, followedID, isFollow)
			})

			// Dropdown host picker list when open.
			ui.Show(st.hostPickerOpen, func() {
				a.sidebarHostPickerMenu(servers, target.ID, hasTarget, isFollow)
			})

			// Body.
			ui.Box().Style(s.Of(
				s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0),
			)).Children(func() {
				if !hasTarget {
					title := "No active terminal"
					body := "Open an SSH terminal to follow its files here, or pin a server above."
					if !isFollow {
						title = "No server selected"
						body = "Choose a server from the host selector above to browse its files."
					}
					ui.Box().Style(s.Of(
						s.Width(s.Fill), s.Height(s.Fill), s.Padding(24, 16),
						s.Align(s.Center), s.Justify(s.Center),
					)).Children(func() {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.FolderIcon,
							Title: title,
							Body:  body,
						})
					})
					return
				}
				a.sidebarFileBrowser(p)
			})
		})
	})
}

func (a *App) sidebarFileTargetBar(servers []model.Server, target model.Server, hasTarget bool, followedID int64, isFollow bool) {
	p := a.colors
	st := a.sidebar
	label := "No active terminal"
	if isFollow {
		if hasTarget {
			label = "Following " + target.Name
		}
	} else {
		if hasTarget {
			label = target.Name
		} else {
			label = "Select server"
		}
	}
	leadIcon := linkIcon
	if !isFollow {
		leadIcon = iui.PushPinIcon
	}
	leadColor := p.OnSurfaceVariant
	textColor := p.OnSurfaceVariant
	if hasTarget {
		leadColor = p.Primary
		textColor = p.OnSurface
	}
	bar := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(34), s.NoShrink(true),
		s.Radius(radiusMd), s.Background(p.Container),
		s.Padding(0, 2, 0, 0), s.Align(s.Center),
	))
	bar.Children(func() {
		pickerBtn := ui.ButtonBase().Label("Select sidebar server").Tooltip(label).Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Height(34),
			s.Padding(0, 4, 0, 10), s.Gap(6),
			s.Align(s.Center), s.Justify(s.Start),
			s.Background(s.Transparent), s.Radius(radiusMd),
			s.Hover(s.Background(p.ContainerHigh)),
		))
		pickerBtn.OnClick(func() {
			st.hostPickerOpen.Set(!st.hostPickerOpen.Peek())
		})
		pickerBtn.Children(func() {
			leadIcon.Element(15).Style(s.TextColor(leadColor), s.NoShrink(true))
			ui.Text(label).Style(
				s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(12),
				s.FontWeight(s.Medium), s.TextColor(textColor),
				s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
			)
			unfoldMoreIcon.Element(15).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
		})
		pinBg := s.Transparent
		pinFg := p.OnSurfaceVariant
		pinTip := "Pin current server"
		if !isFollow {
			pinBg = p.SecondaryContainer
			pinFg = p.OnSecondaryContainer
			pinTip = "Follow active terminal"
		}
		pinBtn := ui.ButtonBase().Label(pinTip).Tooltip(pinTip).Style(s.Of(
			s.Width(30), s.Height(30), s.Padding(0), s.NoShrink(true),
			s.Radius(radiusSm), s.Background(pinBg),
			s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Background(p.ContainerHigh)),
		))
		if !isFollow {
			pinBtn.Style(s.Hover(s.Background(p.SecondaryContainer)))
		}
		pinBtn.OnClick(func() {
			st.hostPickerOpen.Set(false)
			if isFollow {
				if st.fixedServerID.Peek() == 0 {
					if followedID > 0 {
						st.setFixedServer(followedID)
					} else if len(servers) > 0 {
						st.setFixedServer(servers[0].ID)
					}
				}
				st.setTransferMode(sidebarTransferFixed)
			} else {
				st.setTransferMode(sidebarTransferFollow)
			}
		})
		pinBtn.Children(func() {
			iui.PushPinIcon.Element(15).Style(s.TextColor(pinFg))
		})
	})
}

func (a *App) sidebarHostPickerMenu(servers []model.Server, activeID int64, hasTarget bool, isFollow bool) {
	p := a.colors
	st := a.sidebar
	ui.Box().Style(s.Of(
		s.Width(s.Fill), s.NoShrink(true), s.Padding(0, 8, 6, 8),
	)).Children(func() {
		menu := ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Padding(4), s.Gap(2),
			s.Radius(radiusMd), s.Background(p.ContainerLowest),
			s.BorderWidth(1), s.BorderColor(p.OutlineVariant.Alpha(0.45)),
		))
		menu.Children(func() {
			followRow := ui.ButtonBase().Label("Follow active terminal").Style(s.Of(
				s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(8),
				s.Align(s.Center), s.Justify(s.Start),
				s.Radius(radiusSm), s.Background(s.Transparent),
				s.Hover(s.Background(p.ContainerHigh)),
			))
			followRow.OnClick(func() {
				st.setTransferMode(sidebarTransferFollow)
				st.hostPickerOpen.Set(false)
			})
			followRow.Children(func() {
				fg := p.OnSurfaceVariant
				if isFollow {
					fg = p.Primary
				}
				iui.SyncIcon.Element(15).Style(s.TextColor(fg), s.NoShrink(true))
				ui.Text("Follow active terminal").Style(
					s.Grow(1), s.FontSize(12), s.TextColor(p.OnSurface),
					s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
				)
				if isFollow {
					iui.CheckIcon.Element(15).Style(s.TextColor(p.Primary), s.NoShrink(true))
				}
			})
			if len(servers) > 0 {
				ui.Box().Style(s.Of(
					s.Width(s.Fill), s.Height(1), s.Background(p.OutlineVariant.Alpha(0.3)),
				))
				for _, srv := range servers {
					server := srv
					selected := !isFollow && hasTarget && activeID == server.ID
					row := ui.ButtonBase().Label(server.Name).Style(s.Of(
						s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(8),
						s.Align(s.Center), s.Justify(s.Start),
						s.Radius(radiusSm), s.Background(s.Transparent),
						s.Hover(s.Background(p.ContainerHigh)),
					))
					row.OnClick(func() {
						st.setFixedServer(server.ID)
						st.setTransferMode(sidebarTransferFixed)
						st.hostPickerOpen.Set(false)
					})
					row.Children(func() {
						fg := p.OnSurfaceVariant
						if selected {
							fg = p.Primary
						}
						iui.DnsIcon.Element(15).Style(s.TextColor(fg), s.NoShrink(true))
						ui.Text(server.Name).Style(
							s.Grow(1), s.FontSize(12), s.TextColor(p.OnSurface),
							s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						)
						if selected {
							iui.CheckIcon.Element(15).Style(s.TextColor(p.Primary), s.NoShrink(true))
						}
					})
				}
			}
		})
	})
}

func (a *App) sidebarFileBrowser(p appColors) {
	st := a.fileManager
	if st == nil {
		return
	}
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
	)).Children(func() {
		// Compact navigation + pill address bar.
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(40), s.NoShrink(true),
			s.Padding(0, 8), s.Gap(4), s.Align(s.Center),
		)).Children(func() {
			ui.Dynamic(func() {
				a.filesIconBtn("Back", iui.ArrowBackIcon, st.canBack.Get(), a.filesBack)
				a.filesIconBtn("Up", iui.UpvoteIcon, st.dir.Get() != "", a.filesUp)
			})
			pill := ui.Row().Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Height(30),
				s.Radius(radiusPill), s.Background(p.ContainerHigh.Alpha(0.7)),
				s.Padding(0, 10), s.Align(s.Center),
			))
			pill.Children(func() {
				input := ui.TextInputBase(st.path).Placeholder("/")
				input.Style(s.Of(
					s.Grow(1), s.MinWidth(0), s.Height(28),
					s.BorderWidth(0), s.Background(s.Transparent),
					s.Hover(s.Background(s.Transparent)),
					s.Padding(0), s.Font(uiFontMono), s.FontSize(12),
					s.TextColor(p.OnSurface),
				))
				input.OnSubmit(a.filesGo)
			})
			a.filesIconBtn("Filter", iui.SearchIcon, true, func() {
				next := !st.filterOpen.Peek()
				st.filterOpen.Set(next)
				if !next {
					st.filterQuery.Set("")
				}
			})
			a.filesIconBtn("Refresh", iui.RefreshIcon, true, a.filesRefresh)
		})
		a.filesFilterBar(st)
		ui.Dynamic(func() {
			if msg := st.errorMsg.Get(); msg != "" {
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(4, 10))).Children(func() {
					iui.Note(iui.ToneDanger, msg)
				})
			}
		})
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))).Children(func() {
			iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLow}, func() {
				ui.Dynamic(func() {
					if st.loading.Get() {
						ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(20, 12),
							s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
						)).Children(func() {
							a.filesSpinner(15)
							ui.Text("Loading…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					a.sidebarFileListing(st)
				})
			})
		})
		// Compact status strip.
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(26), s.NoShrink(true),
			s.Padding(0, 10), s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.Background(p.ContainerLow),
		)).Children(func() {
			ui.Dynamic(func() {
				visible, hidden := a.filesVisibleEntries()
				label := fmt.Sprintf("%d items", len(visible))
				if hidden > 0 && !st.showHidden.Get() {
					label += fmt.Sprintf(" · %d hidden", hidden)
				}
				ui.Text(label).Style(s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
			})
			ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
				a.filesIconBtn("Upload", iui.UploadIcon, true, a.filesPromptUpload)
				a.filesIconBtn("More actions", iui.MoreVerticalIcon, true, func() {
					st.menuOpen.Set(true)
				})
			})
		})
	})
}

func (a *App) sidebarFileListing(st *filesState) {
	p := a.colors
	entries, _ := a.filesVisibleEntries()
	dir := st.dir.Get()
	if len(entries) == 0 {
		title := "Empty folder"
		body := "Upload or create files from the menu below."
		if dir == "" {
			title = "Not loaded"
			body = "Press Refresh to load this directory."
		} else if strings.TrimSpace(st.filterQuery.Get()) != "" {
			title = "No matching files"
			body = "Clear the filter to see all items."
		}
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(32, 16), s.Align(s.Center), s.Justify(s.Center))).Children(func() {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.FolderIcon,
				Title: title,
				Body:  body,
			})
		})
		return
	}
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(2, 4))).Children(func() {
		for _, e := range entries {
			entry := e
			row := ui.ButtonBase().Label(entry.Name).Style(s.Of(
				s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(8),
				s.Align(s.Center), s.Justify(s.Start),
				s.Radius(radiusSm), s.Background(s.Transparent),
				s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
			))
			row.OnClick(func() { a.filesEntryClicked(entry) })
			row.Children(func() {
				icon := iui.DescriptionIcon
				iconColor := p.OnSurfaceVariant
				if entry.IsDir {
					icon = iui.FolderIcon
					iconColor = p.Primary
				}
				icon.Element(16).Style(s.TextColor(iconColor), s.NoShrink(true))
				ui.Text(entry.Name).Style(
					s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(12.5),
					s.TextColor(p.OnSurface), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
				)
				if !entry.IsDir {
					ui.Text(formatFileSize(entry.Size)).Style(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						s.NoWrap(true), s.NoShrink(true),
					)
				}
			})
		}
	})
}

// --- Agent section ---

func (a *App) sidebarAgentSection() {
	if a.agent == nil {
		return
	}
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
	)).Children(func() {
		a.agentHeader(a.agent, true)
		ui.Show(a.agent.historyOpen, func() {
			a.agentCompactHistoryDrawer(a.agent)
		})
		a.agentChat(a.agent, true)
	})
}
