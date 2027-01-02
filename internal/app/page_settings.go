package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) settingsPage() {
	pageScroll(func() {
		iui.PageHeader(iui.PageHeaderOptions{
			Title:       "Settings",
			Eyebrow:     "PREFERENCES",
			Description: "Appearance, terminal, connections, Tailscale, agent policy, and storage.",
		})
		iui.SegmentedTabs(a.settingsTab, []iui.Tab{
			{Key: "appearance", Label: "Appearance"},
			{Key: "terminal", Label: "Terminal"},
			{Key: "connections", Label: "Connections"},
			{Key: "tailscale", Label: "Tailscale"},
			{Key: "agent", Label: "Agent"},
			{Key: "storage", Label: "Storage"},
			{Key: "solar", Label: "Solar Network"},
			{Key: "about", Label: "About"},
		})
		ui.Watch(func() string { return a.settingsTab.Get() }, func(tab, _ string) {
			if tab == "tailscale" && a.tailscale != nil {
				a.tailscale.refreshStatus()
			}
			if tab == "storage" {
				a.refreshBiometricState()
			}
			if tab == "agent" {
				a.loadPersonalityAgents()
			}
			if tab == "about" {
				a.refreshUpdateInfo()
			}
		})
		ui.DynamicOn(a.settingsTab.Get, func(tab string) {
			ui.Column().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0), s.Y(-4)),
				s.Width(s.Fill), s.Gap(16),
			)).Children(func() {
				switch tab {
				case "terminal":
					a.settingsTerminal()
				case "connections":
					a.settingsConnections()
				case "tailscale":
					a.settingsTailscale()
				case "agent":
					a.settingsAgent()
				case "storage":
					a.settingsStorage()
				case "solar":
					a.settingsSolar()
				case "about":
					a.settingsAbout()
				default:
					a.settingsAppearance()
				}
			})
		})
	})
}

// --- row helpers ---

// settingList renders a vertical stack of setting rows with a subtle inset
// divider only between rows (never above the first or below the last).
// settingList stacks panel rows without rule lines: the tonal plate groups
// them and row hover marks the active one.
func settingList(rows ...func()) {
	ui.Column().Style(s.Width(s.Fill), s.PaddingTop(4), s.PaddingBottom(6), s.Gap(2)).Children(func() {
		for _, build := range rows {
			build()
		}
	})
}

func settingRow(title, description string, control func()) ui.Element {
	row := ui.Row().Style(s.Of(
		listRowMotion,
		s.Width(s.Fill), s.Gap(20), s.Align(s.Center), s.Padding(10, 20),
		s.Radius(iui.RadiusControl), s.Hover(s.Background(iui.RaisedHover)),
	))
	row.Children(func() {
		left := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
		left.Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
			if description != "" {
				ui.Text(description).Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.LineHeight(1.45))
			}
		})
		right := ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.End), s.Gap(8))
		right.Children(control)
	})
	return row
}

// settingSelect renders a compact, vertically centered drop-down matching
// iui.FieldXSmall (38 DIP) without repeating the row's title as a floating
// label.
func settingSelect(sig *ui.Signal[string], values []string, name func(string) string, title string, width float32, onChange func()) {
	settingSelectDynamic(sig, func() []string { return values }, name, title, width, onChange)
}

// settingSelectDynamic is settingSelect with options computed when the menu
// opens, so lists loaded from a service or the system stay current.
func settingSelectDynamic(sig *ui.Signal[string], options func() []string, name func(string) string, title string, width float32, onChange func()) {
	var sel ui.Element
	if name != nil {
		sel = ui.SelectNamed(sig, options, name)
	} else {
		sel = ui.Select(sig, options)
	}
	sel.Label(title)
	sel.Style(s.Of(
		s.Width(width), s.MinWidth(width), s.Height(38),
		s.Padding(0, 12), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Radius(iui.RadiusInput), s.BorderWidth(1.5), s.BorderColor(s.Transparent),
		s.Background(iui.FieldFill),
		s.Hover(s.Background(iui.FieldFillHover)),
		s.FocusWithin(s.Background(iui.FieldFillFocus), s.BorderColor(iui.Primary)),
		s.Font(iui.FontSans), s.FontSize(13), s.TextColor(iui.BaseContent),
	))
	sel.OnChange(onChange)
}

func (a *App) boolRow(key, title, description string) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.boolSignal(key)
			sw := ui.Switch(sig, "")
			sw.Label(title)
			sw.OnChange(func() { a.setBoolSetting(key, sig.Peek()) })
		})
	}
}

func (a *App) textRow(key, title, description, placeholder string, password bool) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.stringSignal(key)
			field := iui.TextField(sig, iui.FieldOptions{
				Placeholder: placeholder,
				Password:    password,
				Size:        iui.FieldXSmall,
			})
			field.Input.Label(title)
			field.Input.OnChange(func() { a.setStringSetting(key, sig.Peek()) })
			field.Input.OnSubmit(func() { a.setStringSetting(key, sig.Peek()) })
			field.Style(s.Width(220))
		})
	}
}

func (a *App) selectRow(key, title, description string, values, labels []string) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.stringSignal(key)
			var name func(string) string
			if len(labels) == len(values) {
				m := make(map[string]string, len(values))
				for i, v := range values {
					m[v] = labels[i]
				}
				name = func(v string) string {
					if l, ok := m[v]; ok {
						return l
					}
					return v
				}
			}
			settingSelect(sig, values, name, title, 200, func() {
				a.setStringSetting(key, sig.Peek())
			})
		})
	}
}

func (a *App) intSelectRow(key, title, description string, options []string, format func(string) string) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.intSignal(key)
			settingSelect(sig, options, format, title, 150, func() {
				a.setIntSetting(key, sig.Peek())
			})
		})
	}
}

func (a *App) floatSelectRow(key, title, description string, options []string, format func(string) string) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.floatSignal(key)
			settingSelect(sig, options, format, title, 140, func() {
				a.setFloatSetting(key, sig.Peek())
			})
		})
	}
}

func (a *App) intFieldRow(key, title, description, placeholder string) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.intSignal(key)
			field := iui.TextField(sig, iui.FieldOptions{
				Placeholder: placeholder,
				Size:        iui.FieldXSmall,
			})
			field.Input.Label(title)
			field.Input.OnChange(func() { a.setIntSetting(key, sig.Peek()) })
			field.Input.OnSubmit(func() { a.setIntSetting(key, sig.Peek()) })
			field.Style(s.Width(140))
		})
	}
}

func (a *App) themeRow(key, title, description string) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.themeSignal(key)
			schemes := settings.Schemes()
			ids := make([]string, len(schemes))
			labels := make(map[string]string, len(schemes))
			for i, sc := range schemes {
				ids[i] = sc.ID
				labels[sc.ID] = sc.Label
			}
			settingSelect(sig, ids, func(id string) string {
				if l, ok := labels[id]; ok {
					return l
				}
				return id
			}, title, 200, func() {
				a.setThemeSetting(key, sig.Peek())
			})
		})
	}
}

func settingsRowsPanel(icon iui.Icon, title, description string, rows ...func()) {
	iui.ConsolePanel(iui.PanelOptions{
		Title:       title,
		Description: description,
		Icon:        icon,
		Flush:       true,
	}, func() {
		settingList(rows...)
	})
}

func settingsPanel(icon iui.Icon, title, description string, body func()) {
	iui.ConsolePanel(iui.PanelOptions{
		Title:       title,
		Description: description,
		Icon:        icon,
	}, body)
}

func formatScale(v string) string {
	return v + "×"
}

func formatPercent(v string) string {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return v
	}
	return fmt.Sprintf("%d%%", int(f*100+0.5))
}

func formatSeconds(v string) string {
	n, err := strconv.Atoi(v)
	if err != nil {
		return v
	}
	if n >= 60 && n%60 == 0 {
		return fmt.Sprintf("%d min", n/60)
	}
	return fmt.Sprintf("%d s", n)
}

func parseHexColor(raw string) (s.Color, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(hex) != 6 {
		return s.Color{}, false
	}
	n, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return s.Color{}, false
	}
	return s.RGB(
		uint8((n>>16)&0xFF),
		uint8((n>>8)&0xFF),
		uint8(n&0xFF),
	), true
}

func (a *App) settingsAppearance() {
	settingsRowsPanel(iui.PaletteIcon, "Appearance", "Theme, accent color, scale and typography.",
		a.selectRow(settings.KeyThemeMode, "Theme", "System follows the desktop appearance; Light and Dark pin it.",
			[]string{"system", "light", "dark"}, []string{"System", "Light", "Dark"}),
		a.seedColorRow(),
		a.appearanceFloatRow(settings.KeyUIScale, "UI scale", "Scale the interface from 0.75× to 2×.",
			[]string{"0.75", "0.85", "0.9", "1", "1.1", "1.25", "1.5", "1.75", "2"}, formatScale),
		a.uiFontRow(),
	)
	settingsRowsPanel(iui.DashboardCustomizeIcon, "Window & surfaces", "Dashboard density, background, opacity and tray behavior.",
		a.boolRow(settings.KeyCompactDashboard, "Compact dashboard", "Show denser server cards with less vertical padding."),
		a.backgroundImageToggleRow(),
		a.backgroundImageActionsRow(),
		a.transparentTerminalRow(),
		a.appearanceFloatRow(settings.KeyWindowOpacity, "Window opacity", "Adjust window transparency from 40% to 100%.",
			[]string{"0.4", "0.5", "0.6", "0.7", "0.8", "0.9", "1"}, formatPercent),
		a.appearanceBoolRow(settings.KeyCloseToTray, "Close to tray", "Closing the window keeps MaidKit running in the system tray."),
	)
}

func (a *App) appearanceBoolRow(key, title, description string) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.boolSignal(key)
			sw := ui.Switch(sig, "")
			sw.Label(title)
			sw.OnChange(func() { a.setAppearanceBool(key, sig.Peek()) })
		})
	}
}

func (a *App) appearanceFloatRow(key, title, description string, options []string, format func(string) string) func() {
	return func() {
		settingRow(title, description, func() {
			sig := a.floatSignal(key)
			settingSelect(sig, options, format, title, 150, func() {
				a.setAppearanceFloat(key, sig.Peek())
			})
		})
	}
}

func (a *App) uiFontRow() func() {
	return func() {
		settingRow("UI font family", "Interface font used across MaidKit. Installed system fonts apply immediately.", func() {
			sig := a.stringSignal(settings.KeyUIFontFamily)
			options := func() []string {
				families := uiFontFamilyNames()
				current := strings.TrimSpace(a.prefs.Snapshot().UIFontFamily)
				if current == "" {
					current = uiFontSansDefault
				}
				for _, name := range families {
					if name == current {
						return families
					}
				}
				return append([]string{current}, families...)
			}
			settingSelectDynamic(sig, options, nil, "UI font family", 220, func() {
				a.setAppearanceString(settings.KeyUIFontFamily, sig.Peek())
			})
		})
	}
}

func (a *App) transparentTerminalRow() func() {
	return func() {
		ext := a.settingsExtras()
		ui.Dynamic(func() {
			active := ext.bgImage.Get() != nil &&
				a.boolSignal(settings.KeyBackgroundImageEnabled).Get()
			desc := "Let the workspace background show through the terminal."
			if !active {
				desc = "Choose and enable a background image to use transparent terminals."
			}
			settingRow("Transparent terminal background", desc, func() {
				sig := a.boolSignal(settings.KeyTransparentTerminal)
				sw := ui.Switch(sig, "")
				sw.Label("Transparent terminal background")
				if !active {
					sw.Disabled(true)
				}
				sw.OnChange(func() {
					a.setAppearanceBool(settings.KeyTransparentTerminal, sig.Peek())
				})
			})
		})
	}
}

func (a *App) backgroundImageToggleRow() func() {
	return func() {
		ext := a.settingsExtras()
		ui.Dynamic(func() {
			hasImage := ext.bgImage.Get() != nil
			_ = a.boolSignal(settings.KeyBackgroundImageEnabled).Get()
			desc := a.backgroundStatusText()
			settingRow("Background image", desc, func() {
				sig := a.boolSignal(settings.KeyBackgroundImageEnabled)
				sw := ui.Switch(sig, "")
				sw.Label("Background image")
				if !hasImage {
					sw.Disabled(true)
				}
				sw.OnChange(func() {
					a.setAppearanceBool(settings.KeyBackgroundImageEnabled, sig.Peek())
				})
			})
		})
	}
}

func (a *App) backgroundImageActionsRow() func() {
	return func() {
		ext := a.settingsExtras()
		ui.Dynamic(func() {
			hasImage := ext.bgImage.Get() != nil
			if !hasImage {
				if info, err := os.Stat(a.backgroundImagePath()); err == nil && !info.IsDir() {
					hasImage = true
				}
			}
			settingRow("Background image file", "Pick an image for the workspace. It is copied into MaidKit's data folder.", func() {
				a.outlinedActionButton("Choose image", iui.ImageIcon, a.chooseBackgroundImage)
				if hasImage {
					a.outlinedActionButton("Clear", iui.CloseIcon, a.clearBackgroundImage)
				}
			})
		})
	}
}

func (a *App) seedColorRow() func() {
	return func() {
		settingRow("Accent color", "Brand color used where surfaces derive an accent (#RRGGBB).", func() {
			initial := fmt.Sprintf("#%06X", a.prefs.Snapshot().SeedColor&0xFFFFFF)
			sig := ui.NewSignal(initial)
			ui.Box().Style(s.Of(
				s.Width(24), s.Height(24), s.Radius(iui.RadiusCapsule),
				s.BorderWidth(1), s.BorderColor(iui.Line), s.NoShrink(true),
				s.Dynamic(func() s.Attr {
					if c, ok := parseHexColor(sig.Get()); ok {
						return s.Background(c)
					}
					return s.Background(iui.Primary)
				}),
			))
			field := iui.TextField(sig, iui.FieldOptions{
				Placeholder: "#0F766E",
				Size:        iui.FieldXSmall,
			})
			field.Input.Label("Accent color")
			apply := func() {
				raw := strings.TrimPrefix(strings.TrimSpace(sig.Peek()), "#")
				if len(raw) != 6 {
					return
				}
				n, err := strconv.ParseUint(raw, 16, 32)
				if err != nil {
					return
				}
				if err := a.prefs.SetSeedColor(uint32(0xFF000000) | uint32(n)); err != nil {
					a.notify(iui.ToneDanger, err.Error())
				}
				a.bumpTheme()
				a.settingChanged()
			}
			field.Input.OnChange(apply)
			field.Input.OnSubmit(apply)
			field.Style(s.Width(140))
		})
	}
}

func (a *App) settingsTerminal() {
	settingsRowsPanel(iui.TerminalIcon, "Terminal", "Behavior shared by local shells and SSH sessions. Powered by IUF's Ghostty-backed emulator.",
		a.boolRow(settings.KeyCursorAnimation, "Animated cursor", "Let the cursor blink and animate as the program asks."),
		a.boolRow(settings.KeyBrandingEnvironment, "Branding environment", "Set TERM_PROGRAM=MaidKit in terminals."),
		a.textRow(settings.KeyTerminalFontFamily, "Terminal font", "Font family for terminal text; empty uses IBM Plex Mono.", "IBM Plex Mono", false),
		a.terminalThemeRow(settings.KeyTerminalLightTheme, "Light terminal theme", "Palette used in light windows. Edit colors or pick a preset."),
		a.terminalThemeRow(settings.KeyTerminalDarkTheme, "Dark terminal theme", "Palette used in dark windows. Edit colors or pick a preset."),
		a.boolRow(settings.KeySelectToCopy, "Select to copy", "Copy a completed selection to the clipboard immediately."),
		a.boolRow(settings.KeyShiftInsertPaste, "Shift+Insert paste", "Paste the clipboard on Shift+Insert."),
		a.selectRow(settings.KeyShortcutMode, "Shortcut mode", "Plain uses the platform's usual copy/paste chords; Shifted moves them to Ctrl+Shift so plain Ctrl goes to the shell.",
			[]string{"plain", "shifted"}, []string{"Plain chords", "Ctrl+Shift chords"}),
		a.boolRow(settings.KeyKeywordHighlight, "Keyword highlighting", "Tint errors, warnings, successes, URLs and IP addresses in terminal rows."),
		a.boolRow(settings.KeySudoAutofill, "Sudo autofill", "Answer a sudo password prompt with the server's saved password when Enter is pressed."),
	)
	settingsRowsPanel(iui.CodeIcon, "tmux", "Control-mode tmux integration preferences carried from MaidKit.",
		a.boolRow(settings.KeyTmuxEnabled, "Use tmux", "Run SSH terminals inside a persistent tmux session."),
		a.boolRow(settings.KeyTmuxDetachOnClose, "Detach on close", "Closing a tmux tab detaches from the session instead of killing it."),
		a.boolRow(settings.KeyTmuxMouse, "tmux mouse", "Enable mouse reporting in tmux sessions."),
	)
}

func (a *App) settingsConnections() {
	settingsRowsPanel(iui.DnsIcon, "Connections and startup", "Defaults for opening the workspace and refreshing server state.",
		a.boolRow(settings.KeyConnectOnStartup, "Connect on startup", "Reconnect servers when the vault unlocks."),
		a.boolRow(settings.KeyRestoreWorkspaceOnStartup, "Restore workspace", "Reopen the last workspace layout and terminal scrollback."),
		a.boolRow(settings.KeyHideServerAddresses, "Hide server addresses", "Show only the username on server rows and records."),
		a.boolRow(settings.KeyServerMetricsEnabled, "Server metrics", "Collect CPU, memory, disk and network readings from hosts."),
		a.intSelectRow(settings.KeyBackgroundMetricsInterval, "Background refresh interval", "Interval between background metric collections (15 s – 5 min).",
			[]string{"15", "30", "60", "120", "300"}, formatSeconds),
		a.intSelectRow(settings.KeyFocusedDetailInterval, "Focused detail interval", "Interval between readings while a detail view is focused (3 s – 30 s).",
			[]string{"3", "5", "10", "15", "30"}, formatSeconds),
		a.selectRow(settings.KeyTransferConflictMode, "File transfer conflicts", "What to do when a destination file exists.",
			[]string{"rename", "overwrite", "ask"}, []string{"Rename", "Overwrite", "Ask"}),
	)
}

func (a *App) settingsAgent() {
	settingsRowsPanel(iui.SmartToyIcon, "AI agent", "Policy for the agent operator and its local MCP server.",
		a.selectRow(settings.KeyAgentRunPolicy, "Run policy", "How commands proposed by the agent are approved.",
			[]string{"alwaysAsk", "autoReview", "alwaysApprove"}, []string{"Always ask", "Auto review", "Always approve"}),
		a.boolRow(settings.KeyAgentSecretRedaction, "Secret redaction", "Redact credentials and tokens from agent context."),
		a.textRow(settings.KeyAgentPersonality, "System personality", "Extra system instructions for the agent (optional).", "Optional", false),
		a.personalityAgentRow(),
		a.selectRow(settings.KeyAgentReasoning, "Reasoning effort", "Default reasoning effort for supported models.",
			[]string{"modelDefault", "low", "medium", "high"}, []string{"Model default", "Low", "Medium", "High"}),
	)
	a.localMCPSettingsPanel()
}

func (a *App) settingsStorage() {
	settingsRowsPanel(iui.LockIcon, "Security", "Biometric unlock and vault password.",
		func() {
			ui.Dynamic(func() {
				avail := a.biometricAvailable.Get()
				kindLabel := biometricUnlockLabel(a.biometricKind.Get())
				enabled := a.biometricEnabled.Get()
				desc := "Use " + kindLabel + " or your device prompt to unlock the vault."
				if !avail {
					desc = "Biometric authentication is not available on this device."
				}
				swSig := ui.NewSignal(enabled)
				settingRow("Biometric unlock", desc, func() {
					sw := ui.Switch(swSig, "")
					sw.Label("Biometric unlock")
					if !avail {
						sw.Disabled(true)
						return
					}
					sw.OnChange(func() {
						if swSig.Peek() {
							a.EnableBiometricUnlock()
						} else {
							a.DisableBiometricUnlock()
						}
					})
				})
			})
		},
		func() {
			settingRow("Change vault password", "Future cloud sync archives will be encrypted with the new password.", func() {
				a.outlinedActionButton("Change password", iui.PasswordIcon, func() {
					a.changePassError.Set("")
					a.changePassNew.Set("")
					a.changePassConfirm.Set("")
					a.changePassOpen.Set(true)
				})
			})
		},
	)
	settingsRowsPanel(iui.FolderIcon, "Vaults", "Manage encrypted vault files and portable backups.",
		func() {
			ui.DynamicOn(a.vaultLabel.Get, func(label string) {
				if label == "" {
					label = "Current vault"
				}
				settingRow(label, a.vaultPath, func() {
					iui.Button("Manage vaults", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { a.openAuxPage("vault") }})
					iui.Button("Lock", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.Lock})
				})
			})
		},
		func() {
			settingRow("Encrypted backup", "Export or restore your vault with a separate backup passphrase.", func() {
				a.outlinedActionButton("Export", iui.DownloadIcon, a.openBackupExport)
				a.outlinedActionButton("Import", iui.UploadIcon, a.importBackup)
			})
		},
		func() {
			settingRow("Vault files", "Create a new vault or open an existing .maidkit file.", func() {
				a.outlinedActionButton("Open file", iui.FolderIcon, a.importVaultFile)
				a.outlinedActionButton("New vault", iui.AddIcon, func() {
					a.createVaultName.Set("New Vault")
					a.createVaultPass.Set("")
					a.createVaultConfirm.Set("")
					a.createVaultError.Set("")
					a.createVaultOpen.Set(true)
				})
			})
		},
	)
	settingsRowsPanel(iui.DnsIcon, "Server connections", "Portable lists for moving servers between tools or teammates.",
		func() {
			settingRow("Export connections", "Save server connections as JSON or CSV. Secrets are omitted by default.", func() {
				a.outlinedActionButton("Export", iui.DownloadIcon, a.openExportDialog)
			})
		},
		func() {
			settingRow("Import connections", "Restore from MaidKit exports or OpenSSH, FinalShell, XShell, SecureCRT, MobaXterm, or PuTTY.", func() {
				a.outlinedActionButton("Import", iui.UploadIcon, a.importConnections)
			})
		},
	)
	a.cloudSyncCard()
}

func (a *App) settingsSolar() {
	a.cloudSettingsSolar()
}

func (a *App) settingsAbout() {
	settingsPanel(iui.InfoIcon, "About MaidKit", "A native Go port on the Island UI Framework (IUF), using the IslandUI design blueprints (IUI).", func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text("MaidKit 5.0 · native").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			ui.Text("Vault encryption, connection import/export, history, settings and terminal sessions are stored locally. The terminal is IUF's libghostty-vt emulator.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.LineHeight(1.55),
			)
		})
	})
	a.updateSettingsPanel()
}
