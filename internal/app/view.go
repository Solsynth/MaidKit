package app

import (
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
		a.cloudDialogs()
		a.notificationsDialog()
		a.runningTasksDialog()
		a.authChallengeDialog()
	})
}

func (a *App) statusNotices() {
	iui.StatusNotice(a.notices, a.dismissNotice)
}

// workspace is the unlocked shell: the window title bar, one workspace tab
// bar over the dashboard and open terminal/auxiliary tabs, then the page.
func (a *App) workspace() {
	p := a.colors
	a.workspaceShortcuts()
	watchReady := false
	ui.Watch(func() string { return a.page.Get() }, func(page, _ string) {
		if !watchReady {
			watchReady = true
			return
		}
		if a.pageGuard {
			return
		}
		a.applyLegacyPage(page)
	})
	ui.Column().Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0), s.Scale(0.99)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLowest), s.TextColor(p.OnSurface), s.Font(uiFontSans),
	)).Children(func() {
		a.titleBar()
		a.workspaceTabBar()
		content := ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.MinWidth(0),
			s.Background(p.ContainerLowest),
		))
		content.Children(func() {
			a.workspaceTabsView()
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
			s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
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
			ui.For(a.workspaceTabs, func(tab *workspaceTab) string { return tab.ID }, func(tab *workspaceTab) {
				a.workspaceTabChip(tab)
			})
		})
		// Right rail: running tasks & forwards, notifications, appearance switch and session actions.
		ui.Row().Style(s.Of(s.Gap(2), s.Align(s.Center), s.NoShrink(true))).Children(func() {
			a.runningTasksButton()
			a.notificationBell()
			ui.Dynamic(func() {
				dark := a.dark.Get()
				icon := iui.MoonIcon
				label := "Switch to dark theme"
				if dark {
					icon = iui.SunIcon
					label = "Switch to light theme"
				}
				btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
					s.Width(28), s.Height(26), s.Padding(0), s.NoShrink(true),
					s.Radius(iui.RadiusControl), s.Background(s.Transparent),
					s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(p.ContainerHigh)),
					s.Pressed(s.Background(p.ContainerHighest)),
				))
				btn.OnClick(a.toggleTheme)
				btn.Children(func() {
					icon.Element(18).Style(s.TextColor(p.OnSurfaceVariant))
				})
			})
			addBtn := ui.ButtonBase().Label("Session actions").Tooltip("Session actions").Style(s.Of(
				s.Width(28), s.Height(26), s.Padding(0), s.NoShrink(true),
				s.Radius(iui.RadiusControl), s.Background(s.Transparent),
				s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(p.ContainerHigh)),
				s.Pressed(s.Background(p.ContainerHighest)),
			))
			addBtn.OnClick(func() { a.actionsOpen.Set(true) })
			addBtn.Children(func() {
				iui.AddIcon.Element(18).Style(s.TextColor(p.OnSurfaceVariant))
			})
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
	case "maidcafe-cloud":
		return "MaidCafe Cloud", iui.CloudIcon
	default:
		return "Settings", iui.SlidersIcon
	}
}

// openAuxPage opens one of the auxiliary pages in a workspace tab.
func (a *App) openAuxPage(key string) {
	a.workspaceOpenAux(key)
}

func (a *App) closeAuxTab(key string) {
	kind, ok := kindForAuxKey(key)
	if !ok {
		return
	}
	for {
		tab := a.workspaceTabOwningKind(kind)
		if tab == nil {
			break
		}
		a.workspaceRemoveTab(tab.ID)
		a.finishWorkspaceMutation(true)
	}
}

// sessionActionsDialog is the "+" menu: destinations that are not workspace
// tabs of their own until opened, plus connection actions.
func (a *App) sessionActionsDialog() {
	appDialog(a.actionsOpen, iui.DialogOptions{
		Title:    "Session actions",
		MaxWidth: 440,
	}, func() {
		closeThen := func(fn func()) func() {
			return func() {
				a.actionsOpen.Set(false)
				fn()
			}
		}
		items := []iui.GroupedListItem{
			{Icon: iui.AddIcon, Title: "Add server", OnClick: closeThen(func() { a.openServerEditor(nil) })},
			{Icon: iui.TerminalIcon, Title: "Local shell", OnClick: closeThen(a.openLocalTerminal)},
			{Icon: iui.UploadIcon, Title: "Import connections", OnClick: closeThen(a.importConnections)},
			{Icon: iui.DownloadIcon, Title: "Export connections", OnClick: closeThen(a.openExportDialog)},
			{Icon: iui.SmartToyIcon, Title: "Agent chat", OnClick: closeThen(a.openAgentTab)},
			{Icon: iui.MenuBookIcon, Title: "Snippets", OnClick: closeThen(func() { a.openAuxPage("snippets") })},
			{Icon: iui.KeyIcon, Title: "Credentials", OnClick: closeThen(func() { a.openAuxPage("credentials") })},
			{Icon: iui.RocketLaunchIcon, Title: "Projects", OnClick: closeThen(a.openProjects)},
			{Icon: iui.FolderIcon, Title: "File manager", OnClick: closeThen(a.openFilesTab)},
			{Icon: iui.CloudIcon, Title: "MaidCafe Cloud", OnClick: closeThen(func() { a.openAuxPage("maidcafe-cloud") })},
			{Icon: iui.HistoryIcon, Title: "History", OnClick: closeThen(func() { a.openAuxPage("history") })},
			{Icon: iui.LockIcon, Title: "Vault", OnClick: closeThen(func() { a.openAuxPage("vault") })},
			{Icon: iui.SlidersIcon, Title: "Settings", OnClick: closeThen(func() { a.openAuxPage("settings") })},
			{Icon: iui.SunIcon, Title: "Toggle theme", OnClick: closeThen(a.toggleTheme)},
			{Icon: iui.LogoutIcon, Title: "Lock vault", OnClick: closeThen(a.Lock)},
		}
		items = append(items,
			iui.GroupedListItem{Icon: iui.AddIcon, Title: "New tab", Subtitle: "Open an empty pane", OnClick: closeThen(func() { a.workspaceOpenEmptyTab() })},
		)
		if tab := a.workspaceSelectedTab(); tab != nil && tab.ID != "dashboard" {
			items = append(items,
				iui.GroupedListItem{Icon: iui.SwapHorizIcon, Title: "Split right", Subtitle: "New empty pane to the right", OnClick: closeThen(func() { a.workspaceSplitSelectedTab(axisHorizontal) })},
				iui.GroupedListItem{Icon: iui.SwapHorizIcon, Title: "Split down", Subtitle: "New empty pane below", OnClick: closeThen(func() { a.workspaceSplitSelectedTab(axisVertical) })},
				iui.GroupedListItem{Icon: iui.CloseIcon, Title: "Close pane", OnClick: closeThen(func() { a.workspaceCloseFocusedPane(true) })},
			)
		}
		iui.GroupedList(items)
	})
}

// appSpinner renders IUI's Material 3 indeterminate circular progress indicator.
func (a *App) appSpinner(size float32) ui.Element {
	return iui.ProgressRing(iui.ProgressRingOptions{
		Size:   size,
		Stroke: 2,
		Color:  a.colors.Primary,
		Value:  func() float32 { return -1 },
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
			s.Radius(radiusLg), s.Background(p.Container),
			s.BorderWidth(1), s.BorderColor(p.OutlineVariant.Alpha(0.35)),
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
