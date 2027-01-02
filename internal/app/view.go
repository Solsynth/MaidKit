package app

import (
	"maidkit/assets"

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
		a.vaultManagementDialogs()
		a.cloudDialogs()
		a.cloudCenterDialogs()
		a.notificationsDialog()
		a.runningTasksDialog()
		a.authChallengeDialog()
		ui.Dynamic(func() {
			if id := a.activeDetailServer.Get(); id != 0 {
				if srv, ok := a.serverByID(id); ok {
					a.containerSudoGuideDialog(srv, a.detailStateFor(id))
				}
			}
		})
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
			a.workspaceWithSidebar()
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
		// Right rail: sidebar toggle, running tasks & forwards, notifications, appearance switch and session actions.
		ui.Row().Style(s.Of(s.Gap(2), s.Align(s.Center), s.NoShrink(true))).Children(func() {
			a.sidebarToggleButton()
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
	case "assets":
		return "Assets", iui.CategoryIcon
	case "files":
		return "File manager", iui.FolderIcon
	case "maidcafe-cloud":
		return "MaidCafe Cloud", iui.CloudIcon
	default:
		return "Settings", iui.SlidersIcon
	}
}

// openAuxPage opens one of the auxiliary pages in a workspace tab.
func (a *App) openAuxPage(key string) {
	if key == "vault" && a.vaultUI != nil {
		a.vaultUI.loadVaultBindings()
	}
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
			{Icon: iui.CategoryIcon, Title: "Assets", OnClick: closeThen(func() { a.openAuxPage("assets") })},
			{Icon: iui.SmartToyIcon, Title: "Agent chat", OnClick: closeThen(a.openAgentTab)},
			{Icon: iui.MenuBookIcon, Title: "Snippets", OnClick: closeThen(func() { a.openAuxPage("snippets") })},
			{Icon: iui.KeyIcon, Title: "Credentials", OnClick: closeThen(func() { a.openAuxPage("credentials") })},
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

// gate is the locked vault screen, matching the classic MaidKit gate layout:
// the window title bar above an unboxed centered icon, title, subtitle, vault
// picker, password field, stacked pill buttons, and the build version footer.
func (a *App) gate() {
	p := a.colors
	ui.Column().Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLow), s.TextColor(p.OnSurface), s.Font(uiFontSans),
	)).Children(func() {
		a.titleBar()
		// Main centered region.
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Grow(1), s.MinHeight(0),
			s.Align(s.Center), s.Justify(s.Center), s.Padding(24),
		)).Children(func() {
			ui.Column().Style(s.Of(
				cardEnterMotion, s.Enter(s.Opacity(0), s.Y(10)), s.Exit(s.Opacity(0)),
				s.Width(420), s.MaxWidth(s.Fill), s.Padding(0, 24),
				s.Align(s.Stretch),
			)).Children(func() {
				// Centered rounded app icon.
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Justify(s.Center))).Children(func() {
					iconBox := ui.Box().Style(s.Of(
						s.Width(72), s.Height(72), s.Radius(radiusLg),
						s.Overflow(s.Clip), s.Background(p.ContainerHighest),
						s.Align(s.Center), s.Justify(s.Center),
					))
					iconBox.Children(func() {
						if img := assets.AppIcon(); img != nil {
							ui.Image(func() ui.ImageSource { return img }).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
						} else {
							iui.LockIcon.Element(36).Style(s.TextColor(p.Primary))
						}
					})
				})
				ui.Box().Style(s.Height(20))
				ui.Show(a.vaultUI.pendingCloud, func() { a.downloadGateBody() }, func() {
					ui.Show(a.hasVault, func() { a.unlockGateBody() }, func() { a.createGateBody() })
				})
			})
		})
		// Footer build label anchored at the bottom center.
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.NoShrink(true),
			s.Justify(s.Center), s.Padding(0, 0, 12, 0),
		)).Children(func() {
			ui.Text("Build "+CurrentVersion).Style(
				s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
			)
		})
	})
}

func (a *App) gateHeading(title, subtitle string) {
	p := a.colors
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))).Children(func() {
		ui.Text(title).Style(
			s.Font(uiFontSans), s.FontSize(24), s.FontWeight(s.Semibold),
			s.TextColor(p.OnSurface), s.TextAlign(s.Center),
		)
		ui.Text(subtitle).Style(
			s.Font(uiFontSans), s.FontSize(14), s.TextColor(p.OnSurfaceVariant),
			s.LineHeight(1.45), s.TextAlign(s.Center),
		)
	})
}

func (a *App) gatePrimaryButton(label string, onClick func()) {
	p := a.colors
	btn := ui.ButtonBase().Label(label).Style(s.Of(
		s.Width(s.Fill), s.Height(40), s.Radius(radiusPill),
		s.Background(p.Primary), s.TextColor(p.OnPrimary),
		s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(p.Primary.Alpha(0.9))),
		s.Pressed(s.Background(p.Primary.Alpha(0.8))),
	))
	btn.OnClick(onClick)
	btn.Children(func() {
		ui.Text(label).Style(
			s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Medium),
			s.TextColor(p.OnPrimary), s.NoWrap(true),
		)
	})
}

func (a *App) gateOpenFileButton() {
	p := a.colors
	btn := ui.ButtonBase().Label("Open another vault file").Style(s.Of(
		s.Width(s.Fill), s.Height(40), s.Radius(radiusPill),
		s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(8),
		s.Hover(s.Background(p.ContainerHigh.Alpha(0.5))),
		s.Pressed(s.Background(p.ContainerHigh)),
	))
	btn.OnClick(a.importVaultFile)
	btn.Children(func() {
		iui.FolderIcon.Element(16).Style(s.TextColor(p.Primary))
		ui.Text("Open another vault file").Style(
			s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Medium),
			s.TextColor(p.Primary), s.NoWrap(true),
		)
	})
}

func (a *App) selectVaultFromGate(path string) {
	if path == "" || (a.vaultPath != "" && path == a.vaultPath) {
		return
	}
	if err := a.validateVaultFile(path); err != nil {
		a.gateError.Set("Could not open vault: " + err.Error())
		return
	}
	if a.vault != nil {
		_ = a.vault.Close()
		a.vault = nil
	}
	a.gatePassword.Set("")
	a.gateError.Set("")
	if err := a.openVault(path, false); err != nil {
		a.gateError.Set("Could not open vault: " + err.Error())
	}
}

func (a *App) unlockGateBody() {
	p := a.colors
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12), s.Align(s.Stretch))).Children(func() {
		a.gateHeading("Unlock MaidKit", "Enter your vault password to access saved SSH credentials.")
		ui.Box().Style(s.Height(12))
		// Vault selector dropdown when one or more vault files exist.
		ui.Dynamic(func() {
			_ = a.settingsVersion.Get()
			_ = a.vaultLabel.Get()
			entries := a.knownVaults()
			if len(entries) == 0 {
				return
			}
			paths := make([]string, len(entries))
			labels := make(map[string]string, len(entries))
			for i, e := range entries {
				paths[i] = e.path
				labels[e.path] = e.label
			}
			selected := ui.NewSignal(a.vaultPath)
			ui.Watch(selected.Get, func(next, prev string) {
				if next != "" && next != prev {
					a.selectVaultFromGate(next)
				}
			})
			iui.SelectNamed(selected, paths, func(path string) string {
				if label, ok := labels[path]; ok {
					return label
				}
				return path
			}, iui.SelectOptions{Label: "Vault file"})
		})
		pw := iui.TextField(a.gatePassword, iui.FieldOptions{Label: "Vault password", Password: true})
		pw.Input.OnSubmit(a.unlockPrimary)
		pw.Focus()
		ui.Show(func() bool { return a.gateError.Get() != "" }, func() {
			ui.Text(a.gateError.Get()).Style(
				s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.Error),
				s.PaddingTop(4),
			)
		})
		ui.Box().Style(s.Height(4))
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			a.gatePrimaryButton("Unlock", a.unlockPrimary)
			ui.Show(func() bool { return a.biometricAvailable.Get() && a.biometricEnabled.Get() }, func() {
				ui.Dynamic(func() {
					label := "Unlock with " + biometricUnlockLabel(a.biometricKind.Get())
					btn := ui.ButtonBase().Label(label).Style(s.Of(
						s.Width(s.Fill), s.Height(40), s.Radius(radiusPill),
						s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
						s.Align(s.Center), s.Justify(s.Center), s.Gap(8),
						s.Hover(s.Background(p.ContainerHigh.Alpha(0.5))),
						s.Pressed(s.Background(p.ContainerHigh)),
					))
					btn.OnClick(a.UnlockWithBiometrics)
					btn.Children(func() {
						iui.FingerprintIcon.Element(16).Style(s.TextColor(p.Primary))
						ui.Text(label).Style(
							s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Medium),
							s.TextColor(p.Primary), s.NoWrap(true),
						)
					})
				})
			})
			a.gateOpenFileButton()
		})
	})
}

func (a *App) createGateBody() {
	p := a.colors
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12), s.Align(s.Stretch))).Children(func() {
		a.gateHeading("Create your vault", "Your vault password encrypts SSH credentials stored on this device.")
		ui.Box().Style(s.Height(12))
		iui.TextField(a.gateName, iui.FieldOptions{Label: "Vault name", Placeholder: "Primary Vault"})
		iui.TextField(a.gatePassword, iui.FieldOptions{Label: "Vault password", Password: true})
		confirm := iui.TextField(a.gateConfirm, iui.FieldOptions{Label: "Confirm password", Password: true})
		confirm.Input.OnSubmit(func() { a.CreateVaultFromGate() })
		ui.Show(func() bool { return a.gateError.Get() != "" }, func() {
			ui.Text(a.gateError.Get()).Style(
				s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.Error),
				s.PaddingTop(4),
			)
		})
		ui.Box().Style(s.Height(4))
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			a.gatePrimaryButton("Create vault", a.CreateVaultFromGate)
			a.gateOpenFileButton()
		})
	})
}

// downloadGateBody is the locked gate for a vault created for a cloud
// download: the cloud vault's own password both creates the local file and
// decrypts the remote archive.
func (a *App) downloadGateBody() {
	p := a.colors
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12), s.Align(s.Stretch))).Children(func() {
		label := a.vaultLabel.Peek()
		if label == "" {
			label = "cloud vault"
		}
		a.gateHeading("Download cloud vault", "Enter the password of \""+label+"\". It creates the local vault and decrypts the cloud archive.")
		ui.Box().Style(s.Height(12))
		pw := iui.TextField(a.gatePassword, iui.FieldOptions{Label: "Cloud vault password", Password: true})
		pw.Input.OnSubmit(a.confirmPendingCloudDownload)
		pw.Focus()
		confirm := iui.TextField(a.gateConfirm, iui.FieldOptions{Label: "Confirm password", Password: true})
		confirm.Input.OnSubmit(a.confirmPendingCloudDownload)
		ui.Show(func() bool { return a.gateError.Get() != "" }, func() {
			ui.Text(a.gateError.Get()).Style(
				s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.Error),
				s.PaddingTop(4),
			)
		})
		ui.Dynamic(func() {
			if a.vaultUI.pendingBusy.Get() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					a.appSpinner(16)
					ui.Text("Downloading cloud vault…").Style(s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
				})
			}
		})
		ui.Box().Style(s.Height(4))
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
			a.gatePrimaryButton("Download vault", a.confirmPendingCloudDownload)
			btn := ui.ButtonBase().Label("Cancel download").Style(s.Of(
				s.Width(s.Fill), s.Height(40), s.Radius(radiusPill),
				s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
				s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(p.ContainerHigh.Alpha(0.5))),
			))
			btn.OnClick(a.cancelPendingCloudVault)
			btn.Children(func() {
				ui.Text("Cancel download").Style(
					s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Medium),
					s.TextColor(p.Primary), s.NoWrap(true),
				)
			})
			a.gateOpenFileButton()
		})
	})
}
