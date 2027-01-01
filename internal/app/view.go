package app

import (
	"fmt"
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// View is the window's root view. It runs once and binds the signals; the
// theme appearance rebuilds the tree so styles made from the concrete
// Material 3 palette follow the seed colour.
func (a *App) View() {
	c := ui.Current()
	a.uiCtx = c
	a.applyLook()
	c.SetThemes(a.makeUITheme(false), a.makeUITheme(true))
	if a.dark.Peek() {
		c.SetTheme(a.makeUITheme(true))
	} else {
		c.SetTheme(a.makeUITheme(false))
	}
	ui.Effect(func() {
		_ = a.dark.Get()
		_ = a.themeVersion.Get()
		if a.dark.Get() {
			c.SetTheme(a.makeUITheme(true))
		} else {
			c.SetTheme(a.makeUITheme(false))
		}
	})
	ui.Dynamic(func() {
		_ = a.dark.Get()
		_ = a.themeVersion.Get()
		a.applyLook()
		ui.Show(a.unlocked, func() { a.workspace() }, func() { a.gate() })
		a.statusNotices()
		a.confirmDialog()
		a.serverEditorDialog()
		a.importDialog()
		a.exportDialog()
		a.backupDialog()
		a.createVaultDialog()
		a.changePasswordDialog()
		a.sessionActionsDialog()
		a.agentDialogs()
		a.snippetDialog()
		a.credentialDialog()
		a.filesDialogs()
		a.projectsDialogs()
	})
}

func (a *App) statusNotices() {
	iui.StatusNotice(a.notices, a.dismissNotice)
}

// workspace is the unlocked shell: the window title bar, one workspace tab
// bar over the dashboard and open terminal/auxiliary tabs, then the page.
func (a *App) workspace() {
	p := a.colors
	ui.Column().Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0), s.Scale(0.99)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLowest), s.TextColor(p.OnSurface), s.Font(uiFontSans),
	)).Children(func() {
		a.titleBar()
		a.workspaceTabBar()
		content := ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.MinWidth(0),
			s.Background(p.ContainerLow),
		))
		content.Children(func() {
			ui.DynamicOn(a.page.Get, func(page string) {
				pageBox := ui.Box().Style(s.Of(
					s.Width(s.Fill), s.Height(s.Fill), pageMotion,
					s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0), s.Y(-4)),
				))
				pageBox.Children(func() {
					switch page {
					case "detail":
						a.serverDetailPage()
					case "terminal":
						a.terminalPage()
					case "history":
						a.historyPage()
					case "vault":
						a.vaultPage()
					case "settings":
						a.settingsPage()
					case "agent":
						a.agentPage()
					case "snippets":
						a.snippetsPage()
					case "credentials":
						a.credentialsPage()
					case "files":
						a.filesPage()
					case "projects":
						a.projectsPage()
					default:
						a.dashboardPage()
					}
				})
			})
		})
	})
}

// titleBar is the 40 DIP window drag band: the traffic-light room on macOS,
// then the app title. The workspace tab bar sits below it.
func (a *App) titleBar() {
	p := a.colors
	bar := ui.Current().TitleBar()
	row := ui.Row().DragWindow().Style(s.Of(
		s.Width(s.Fill), s.Height(40), s.NoShrink(true),
		s.Background(p.ContainerLowest), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			left := float32(12)
			if b.Left > 0 {
				left = b.Left + 10
			}
			return s.Of(s.PaddingStart(left))
		}),
	))
	row.Children(func() {
		ui.Text("MaidKit").Style(
			s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold),
			s.TextColor(p.OnSurface), s.NoWrap(true),
		)
	})
}

func (a *App) workspaceTabBar() {
	p := a.colors
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(40), s.NoShrink(true),
		s.Background(p.ContainerLowest), s.Padding(0, 12), s.Gap(8),
		s.Align(s.Center),
	))
	row.Children(func() {
		strip := ui.Row().Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center), s.Overflow(s.Clip),
		))
		strip.Children(func() {
			dashboardActive := func() bool {
				page := a.page.Get()
				return page == "dashboard" || page == "servers"
			}
			a.tabChip("Dashboard", iui.DashboardCustomizeIcon, dashboardActive, nil, func() {
				a.page.Set("dashboard")
			}, nil)
			ui.For(a.detailTabs, func(id int64) string { return fmt.Sprintf("detail-%d", id) }, func(id int64) {
				serverID := id
				label := "Server"
				if srv, ok := a.serverByID(serverID); ok {
					label = srv.Name
				}
				active := func() bool {
					return a.page.Get() == "detail" && a.activeDetailServer.Get() == serverID
				}
				a.tabChip(label, iui.DnsIcon, active, nil, func() {
					a.activeDetailServer.Set(serverID)
					a.page.Set("detail")
				}, func() { a.closeDetailTab(serverID) })
			})
			ui.For(a.sessions, func(sess *session) string { return sess.ID }, func(sess *session) {
				s := sess
				active := func() bool {
					return a.page.Get() == "terminal" && a.activeSession.Get() == s.ID
				}
				a.tabChip(s.title.Peek(), iui.TerminalIcon, active, s.title, func() {
					a.activeSession.Set(s.ID)
					a.page.Set("terminal")
				}, func() { a.closeSession(s.ID) })
			})
			ui.For(a.auxTabs, func(key string) string { return key }, func(key string) {
				auxKey := key
				label, icon := auxTabInfo(auxKey)
				active := func() bool { return a.page.Get() == auxKey }
				a.tabChip(label, icon, active, nil, func() {
					a.page.Set(auxKey)
				}, func() { a.closeAuxTab(auxKey) })
			})
		})
		// Right rail: appearance switch and session actions.
		ui.Dynamic(func() {
			dark := a.dark.Get()
			icon := iui.MoonIcon
			label := "Switch to dark theme"
			if dark {
				icon = iui.SunIcon
				label = "Switch to light theme"
			}
			iui.IconButton(label, icon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: a.toggleTheme,
			})
		})
		iui.IconButton("Session actions", iui.AddIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall,
			OnClick: func() { a.actionsOpen.Set(true) },
		})
	})
}

func auxTabInfo(key string) (string, iui.Icon) {
	switch key {
	case "history":
		return "History", iui.HistoryIcon
	case "vault":
		return "Vault", iui.LockIcon
	case "agent":
		return "Agent", iui.SmartToyIcon
	case "snippets":
		return "Snippets", iui.MenuBookIcon
	case "credentials":
		return "Credentials", iui.KeyIcon
	case "files":
		return "File manager", iui.FolderIcon
	case "projects":
		return "Projects", iui.RocketLaunchIcon
	default:
		return "Settings", iui.SlidersIcon
	}
}

// tabChip renders one entry of the workspace tab bar. labelSig, when set,
// supplies a live title. onClose adds the trailing close button.
func (a *App) tabChip(label string, icon iui.Icon, active func() bool, labelSig *ui.Signal[string], onClick, onClose func()) {
	p := a.colors
	tab := ui.ButtonBase().Label(label).Style(s.Of(
		tabMotion,
		s.Enter(s.Opacity(0), s.Scale(0.92), s.Y(-2)),
		s.Exit(s.Opacity(0), s.Scale(0.92)),
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6),
		s.Height(32), s.NoShrink(true), s.Padding(0, 12), s.Radius(iui.RadiusControl),
		s.Font(uiFontSans), s.FontSize(13), s.LineHeight(1.2),
		s.Dynamic(func() s.Attr {
			if active() {
				return s.Of(
					s.Background(p.Container), s.TextColor(p.OnSurface),
					s.FontWeight(s.Semibold),
				)
			}
			return s.Of(
				s.Background(s.Transparent), s.TextColor(p.OnSurfaceVariant),
				s.FontWeight(s.Medium),
				s.Hover(s.Background(p.ContainerLow), s.TextColor(p.OnSurface)),
			)
		}),
	))
	tab.OnClick(onClick)
	tab.Children(func() {
		icon.Element(16).Style(s.Dynamic(func() s.Attr {
			if active() {
				return s.Of(s.TextColor(p.Primary))
			}
			return s.Of(s.TextColor(p.OnSurfaceVariant))
		}))
		if labelSig != nil {
			ui.DynamicOn(labelSig.Get, func(title string) {
				ui.Text(title).Style(s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip))
			})
		} else {
			ui.Text(label).Style(s.NoWrap(true), s.MaxLines(1))
		}
		if onClose != nil {
			iui.IconButton("Close "+label, iui.CloseIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: onClose,
			})
		}
	})
}

// openAuxPage opens one of the auxiliary pages in a workspace tab.
func (a *App) openAuxPage(key string) {
	tabs := a.auxTabs.Peek()
	found := false
	for _, k := range tabs {
		if k == key {
			found = true
			break
		}
	}
	if !found {
		next := append(append([]string(nil), tabs...), key)
		a.auxTabs.Set(next)
	}
	a.page.Set(key)
}

func (a *App) closeAuxTab(key string) {
	tabs := a.auxTabs.Peek()
	idx := -1
	for i, k := range tabs {
		if k == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	next := append(append([]string(nil), tabs[:idx]...), tabs[idx+1:]...)
	a.auxTabs.Set(next)
	if a.page.Peek() == key {
		switch {
		case idx < len(next):
			a.page.Set(next[idx])
		case len(next) > 0:
			a.page.Set(next[len(next)-1])
		default:
			a.page.Set("dashboard")
		}
	}
}

// sessionActionsDialog is the "+" menu: destinations that are not workspace
// tabs of their own until opened, plus connection actions.
func (a *App) sessionActionsDialog() {
	iui.Dialog(a.actionsOpen, iui.DialogOptions{
		Title:    "Session actions",
		MaxWidth: 440,
	}, func() {
		closeThen := func(fn func()) func() {
			return func() {
				a.actionsOpen.Set(false)
				fn()
			}
		}
		iui.SegmentedList([]iui.SegmentedListItem{
			{Icon: iui.AddIcon, Title: "Add server", OnClick: closeThen(func() { a.openServerEditor(nil) })},
			{Icon: iui.TerminalIcon, Title: "Local shell", OnClick: closeThen(a.openLocalTerminal)},
			{Icon: iui.UploadIcon, Title: "Import connections", OnClick: closeThen(a.importConnections)},
			{Icon: iui.DownloadIcon, Title: "Export connections", OnClick: closeThen(a.openExportDialog)},
			{Icon: iui.SmartToyIcon, Title: "Agent chat", OnClick: closeThen(a.openAgentTab)},
			{Icon: iui.MenuBookIcon, Title: "Snippets", OnClick: closeThen(func() { a.openAuxPage("snippets") })},
			{Icon: iui.KeyIcon, Title: "Credentials", OnClick: closeThen(func() { a.openAuxPage("credentials") })},
			{Icon: iui.RocketLaunchIcon, Title: "Projects", OnClick: closeThen(a.openProjects)},
			{Icon: iui.FolderIcon, Title: "File manager", OnClick: closeThen(a.openFilesTab)},
			{Icon: iui.HistoryIcon, Title: "History", OnClick: closeThen(func() { a.openAuxPage("history") })},
			{Icon: iui.LockIcon, Title: "Vault", OnClick: closeThen(func() { a.openAuxPage("vault") })},
			{Icon: iui.SlidersIcon, Title: "Settings", OnClick: closeThen(func() { a.openAuxPage("settings") })},
			{Icon: iui.SunIcon, Title: "Toggle theme", OnClick: closeThen(a.toggleTheme)},
			{Icon: iui.LogoutIcon, Title: "Lock vault", OnClick: closeThen(a.Lock)},
		})
	})
}

// gate is the locked vault screen: create a vault or unlock the open one.
func (a *App) gate() {
	p := a.colors
	ui.Column().Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.Background(p.ContainerLow),
		s.TextColor(p.OnSurface), s.Font(uiFontSans),
		s.Align(s.Center), s.Justify(s.Center), s.Padding(24),
	)).Children(func() {
		ui.Column().Style(s.Of(
			cardEnterMotion, s.Enter(s.Opacity(0), s.Y(12), s.Scale(0.97)), s.Exit(s.Opacity(0), s.Scale(0.98)),
			s.Width(420), s.MaxWidth(s.Fill), s.Gap(16), s.Padding(28),
			s.Radius(iui.RadiusCard), s.Background(p.Container),
			s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
		)).Children(func() {
			iui.BrandLockup(iui.BrandLockupOptions{Name: "MaidKit", Tagline: "Encrypted SSH workspace"})
			ui.Show(a.hasVault, func() { a.unlockGateBody() }, func() { a.createGateBody() })
			ui.Show(func() bool { return a.gateError.Get() != "" }, func() {
				iui.Note(iui.ToneDanger, a.gateError.Get())
			})
		})
	})
}

func (a *App) unlockGateBody() {
	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.DynamicOn(a.vaultLabel.Get, func(label string) {
			ui.Text(label).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(a.colors.OnSurface))
		})
		ui.Text("Enter the vault password to unlock your servers and credentials.").Style(
			s.FontSize(14), s.TextColor(a.colors.OnSurfaceVariant), s.LineHeight(1.5),
		)
		pw := iui.TextField(a.gatePassword, iui.FieldOptions{Label: "Password", Password: true, Placeholder: "Vault password"})
		pw.Input.OnSubmit(func() { a.Unlock() })
		pw.Focus()
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			iui.ButtonPrimary("Unlock", iui.ButtonOptions{OnClick: a.Unlock})
			iui.Button("Import vault file…", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.importVaultFile})
		})
		ui.Text("Your servers, credentials and history stay encrypted in the vault file.").Style(
			s.FontSize(11), s.TextColor(a.colors.Outline),
		)
	})
}

func (a *App) createGateBody() {
	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("Create your vault").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(a.colors.OnSurface))
		ui.Text("MaidKit stores every connection and credential encrypted with a key derived from this password. It cannot be recovered if you forget it.").Style(
			s.FontSize(14), s.TextColor(a.colors.OnSurfaceVariant), s.LineHeight(1.5),
		)
		iui.TextField(a.gateName, iui.FieldOptions{Label: "Vault name", Placeholder: "Primary Vault"})
		pw := iui.TextField(a.gatePassword, iui.FieldOptions{Label: "Password", Password: true})
		confirm := iui.TextField(a.gateConfirm, iui.FieldOptions{Label: "Confirm password", Password: true})
		confirm.Input.OnSubmit(func() { a.CreateVaultFromGate() })
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			iui.ButtonPrimary("Create vault", iui.ButtonOptions{OnClick: a.CreateVaultFromGate})
			iui.Button("Import vault file…", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.importVaultFile})
		})
		_ = pw
	})
}
