package app

import (
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// View is the window's root view. It runs once and binds the signals.
func (a *App) View() {
	c := ui.Current()
	a.uiCtx = c
	c.SetThemes(iui.LightTheme(), iui.DarkTheme())
	ui.Effect(func() {
		if a.dark.Get() {
			c.SetTheme(iui.DarkTheme())
		} else {
			c.SetTheme(iui.LightTheme())
		}
	})
	ui.Show(a.unlocked, func() { a.shell() }, func() { a.gate() })
	a.statusNotices()
	a.confirmDialog()
	a.serverEditorDialog()
	a.importDialog()
	a.exportDialog()
	a.backupDialog()
	a.createVaultDialog()
	a.changePasswordDialog()
}

func (a *App) statusNotices() {
	iui.StatusNotice(a.notices, a.dismissNotice)
}

func (a *App) shell() {
	iui.AppShell(iui.ShellOptions{
		Collapsed: a.collapsed,
		TitleBar:  func() { a.titleBar() },
		Sidebar: func() {
			ui.DynamicOn(a.page.Get, func(page string) { a.sidebar(page) })
		},
		SidebarFooter: func() { a.sidebarFooter() },
		Flush:         true,
		Content: func() {
			ui.DynamicOn(a.page.Get, func(page string) {
				switch page {
				case "terminal":
					a.terminalPage()
				case "history":
					a.historyPage()
				case "vault":
					a.vaultPage()
				case "settings":
					a.settingsPage()
				default:
					a.serversPage()
				}
			})
		},
	})
}

func (a *App) titleBar() {
	iui.AppBar(iui.AppBarOptions{
		Claimed: true,
		Start: func() {
			iui.IconButton("Toggle sidebar", iui.MenuIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { a.collapsed.Set(!a.collapsed.Peek()) },
			})
			iui.BrandLockup(iui.BrandLockupOptions{Name: "MaidKit", Tagline: "SSH workspace"})
		},
		Actions: func() {
			ui.DynamicOn(a.dark.Get, func(dark bool) {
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
			iui.IconButton("Lock vault", iui.LockIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: a.Lock,
			})
		},
	}, func() {})
}

func (a *App) sidebar(page string) {
	items := []iui.SideNavItem{
		{Key: "servers", Label: "Servers", Icon: iui.DnsIcon, Active: page == "servers"},
		{Key: "terminal", Label: "Terminal", Icon: iui.CodeIcon, Active: page == "terminal"},
		{Key: "history", Label: "History", Icon: iui.HistoryIcon, Active: page == "history"},
		{Key: "vault", Label: "Vault", Icon: iui.LockIcon, Active: page == "vault"},
		{Key: "settings", Label: "Settings", Icon: iui.SettingsIcon, Active: page == "settings"},
	}
	iui.SideNav(items, func(item iui.SideNavItem) { a.page.Set(item.Key) }, iui.SideNavOptions{
		Collapsed: a.collapsed,
	})
}

func (a *App) sidebarFooter() {
	ui.Column().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill), s.MinWidth(0), s.Padding(4)).Children(func() {
		ui.DynamicOn(a.collapsed.Get, func(collapsed bool) {
			if collapsed {
				iui.IconButton("Vault", iui.LockIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.page.Set("vault") },
				})
				return
			}
			ui.Column().Style(s.Gap(2), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Text("Current vault").Style(
					s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.NoWrap(true),
				)
				ui.DynamicOn(a.vaultLabel.Get, func(label string) {
					name := label
					if name == "" {
						name = "Vault"
					}
					ui.Text(name).Style(
						s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
						s.NoWrap(true), s.Overflow(s.Clip), s.MaxWidth(180),
					)
				})
				ui.Text("unlocked").Style(
					s.FontSize(10.5), s.TextColor(iui.Success), s.NoWrap(true),
				)
			})
		})
	})
}

// gate is the locked vault screen: create a vault or unlock the open one.
func (a *App) gate() {
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(iui.Base100),
		s.TextColor(iui.BaseContent), s.Font(iui.FontSans),
		s.Align(s.Center), s.Justify(s.Center), s.Padding(24),
	)).Children(func() {
		ui.Column().Style(s.Of(
			s.Width(420), s.MaxWidth(s.Fill), s.Gap(16), s.Padding(28),
			s.Radius(iui.RadiusSheet), s.Background(iui.Raised),
			s.BorderWidth(1), s.BorderColor(iui.LineSoft),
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
			ui.Text(label).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
		})
		ui.Text("Enter the vault password to unlock your servers and credentials.").Style(
			s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
		)
		pw := iui.TextField(a.gatePassword, iui.FieldOptions{Label: "Password", Password: true, Placeholder: "Vault password"})
		pw.Input.OnSubmit(func() { a.Unlock() })
		pw.Focus()
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			iui.ButtonPrimary("Unlock", iui.ButtonOptions{OnClick: a.Unlock})
			iui.Button("Import vault file…", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.importVaultFile})
		})
		ui.Text("Your servers, credentials and history stay encrypted in the vault file.").Style(
			s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint),
		)
	})
}

func (a *App) createGateBody() {
	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("Create your vault").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
		ui.Text("MaidKit stores every connection and credential encrypted with a key derived from this password. It cannot be recovered if you forget it.").Style(
			s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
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
