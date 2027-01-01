package app

import (
	"fmt"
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
			Description: "Appearance, terminal behavior, connection defaults, agent policy, storage and about.",
		})
		iui.SegmentedTabs(a.settingsTab, []iui.Tab{
			{Key: "appearance", Label: "Appearance"},
			{Key: "terminal", Label: "Terminal"},
			{Key: "connections", Label: "Connections"},
			{Key: "agent", Label: "Agent"},
			{Key: "storage", Label: "Storage"},
			{Key: "solar", Label: "Solar Network"},
			{Key: "about", Label: "About"},
		})
		ui.DynamicOn(a.settingsTab.Get, func(tab string) {
			switch tab {
			case "terminal":
				a.settingsTerminal()
			case "connections":
				a.settingsConnections()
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
}

// --- row helpers ---

func settingRow(title, description string, control ui.Element) ui.Element {
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(16), s.Align(s.Center), s.Padding(10, 12),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(iui.LineSoft),
	))
	row.Children(func() {
		left := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
		left.Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
			if description != "" {
				ui.Text(description).Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.LineHeight(1.45))
			}
		})
		control.Style(s.NoShrink(true))
	})
	return row
}

func (a *App) boolRow(key, title, description string) ui.Element {
	sig := a.boolSignal(key)
	sw := ui.Switch(sig, "")
	sw.OnChange(func() { a.setBoolSetting(key, sig.Peek()) })
	return settingRow(title, description, sw)
}

func (a *App) textRow(key, title, description string, password bool) ui.Element {
	sig := a.stringSignal(key)
	field := iui.TextField(sig, iui.FieldOptions{Label: title, Password: password, Size: iui.FieldSmall})
	field.Input.OnChange(func() { a.setStringSetting(key, sig.Peek()) })
	field.Input.OnSubmit(func() { a.setStringSetting(key, sig.Peek()) })
	styled := field.Style(s.Width(240))
	return settingRow(title, description, styled)
}

func (a *App) selectRow(key, title, description string, values, labels []string) ui.Element {
	sig := a.stringSignal(key)
	var control ui.Element
	if len(labels) == len(values) {
		m := map[string]string{}
		for i, v := range values {
			m[v] = labels[i]
		}
		control = iui.SelectNamed(sig, values, func(v string) string {
			if l, ok := m[v]; ok {
				return l
			}
			return v
		}, iui.SelectOptions{Label: title, Size: iui.FieldSmall})
	} else {
		control = iui.Select(sig, values, iui.SelectOptions{Label: title, Size: iui.FieldSmall})
	}
	control.Style(s.Width(220))
	control.OnChange(func() { a.setStringSetting(key, sig.Peek()) })
	return settingRow(title, description, control)
}

func (a *App) intSelectRow(key, title, description string, options []string) ui.Element {
	sig := a.intSignal(key)
	sel := iui.SelectNamed(sig, options, func(v string) string { return v }, iui.SelectOptions{Label: title, Size: iui.FieldSmall})
	sel.Style(s.Width(160))
	sel.OnChange(func() { a.setIntSetting(key, sig.Peek()) })
	return settingRow(title, description, sel)
}

func (a *App) floatSelectRow(key, title, description string, options []string) ui.Element {
	sig := a.floatSignal(key)
	sel := iui.SelectNamed(sig, options, func(v string) string { return v }, iui.SelectOptions{Label: title, Size: iui.FieldSmall})
	sel.Style(s.Width(140))
	sel.OnChange(func() { a.setFloatSetting(key, sig.Peek()) })
	return settingRow(title, description, sel)
}

func (a *App) intFieldRow(key, title, description string) ui.Element {
	sig := a.intSignal(key)
	field := iui.TextField(sig, iui.FieldOptions{Label: title, Size: iui.FieldSmall})
	field.Input.OnChange(func() { a.setIntSetting(key, sig.Peek()) })
	field.Input.OnSubmit(func() { a.setIntSetting(key, sig.Peek()) })
	styled := field.Style(s.Width(140))
	return settingRow(title, description, styled)
}

func (a *App) themeRow(key, title, description string) ui.Element {
	sig := a.themeSignal(key)
	schemes := settings.Schemes()
	ids := make([]string, len(schemes))
	labels := map[string]string{}
	for i, sc := range schemes {
		ids[i] = sc.ID
		labels[sc.ID] = sc.Label
	}
	sel := iui.SelectNamed(sig, ids, func(id string) string {
		if l, ok := labels[id]; ok {
			return l
		}
		return id
	}, iui.SelectOptions{Label: title, Size: iui.FieldSmall})
	sel.Style(s.Width(220))
	sel.OnChange(func() { a.setThemeSetting(key, sig.Peek()) })
	return settingRow(title, description, sel)
}

func settingsPanel(title, description string, body func()) {
	iui.ConsolePanel(iui.PanelOptions{
		Title:       title,
		Description: description,
		Icon:        iui.SlidersIcon,
	}, body)
}

func (a *App) settingsAppearance() {
	settingsPanel("Appearance", "How the window, dashboard and surfaces look.", func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.selectRow(settings.KeyThemeMode, "Theme", "System follows the desktop appearance; Light and Dark pin it.",
				[]string{"system", "light", "dark"}, []string{"System", "Light", "Dark"})
			a.seedColorRow()
			a.boolRow(settings.KeyCompactDashboard, "Compact dashboard", "Show denser server cards with less vertical padding.")
			a.floatSelectRow(settings.KeyUIScale, "UI scale", "Scale text and controls (0.75× to 2×).",
				[]string{"0.75", "0.85", "0.9", "1", "1.1", "1.25", "1.5", "1.75", "2"})
			a.textRow(settings.KeyUIFontFamily, "UI font family", "Interface font; leave empty for IBM Plex Sans.", false)
			a.boolRow(settings.KeyBackgroundImageEnabled, "Background image", "Use a background image behind the workspace when one is set.")
			a.boolRow(settings.KeyTransparentTerminal, "Transparent terminal background", "Let the workspace background show through the terminal.")
			a.floatSelectRow(settings.KeyWindowOpacity, "Window opacity", "Window opacity from 0.4 to 1.",
				[]string{"0.4", "0.5", "0.6", "0.7", "0.8", "0.9", "1"})
			a.boolRow(settings.KeyCloseToTray, "Close to tray", "Closing the window keeps MaidKit running in the system tray.")
		})
	})
}

func (a *App) seedColorRow() ui.Element {
	initial := fmt.Sprintf("#%06X", a.prefs.Snapshot().SeedColor&0xFFFFFF)
	sig := ui.NewSignal(initial)
	field := iui.TextField(sig, iui.FieldOptions{Label: "Accent color (#RRGGBB)", Size: iui.FieldSmall})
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
	styled := field.Style(s.Width(180))
	return settingRow("Accent color", "Brand color used where surfaces derive an accent (stored as ARGB32).", styled)
}

func (a *App) settingsTerminal() {
	settingsPanel("Terminal", "Behavior shared by local shells and SSH sessions. The terminal is IUF's Ghostty-backed emulator.", func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.boolRow(settings.KeyCursorAnimation, "Animated cursor", "Let the cursor blink and animate as the program asks.")
			a.boolRow(settings.KeyBrandingEnvironment, "Branding environment", "Set TERM_PROGRAM=MaidKit in terminals.")
			a.textRow(settings.KeyTerminalFontFamily, "Terminal font", "Font family for terminal text; empty uses IBM Plex Mono.", false)
			a.themeRow(settings.KeyTerminalLightTheme, "Light terminal theme", "Palette used in light windows.")
			a.themeRow(settings.KeyTerminalDarkTheme, "Dark terminal theme", "Palette used in dark windows.")
			a.boolRow(settings.KeySelectToCopy, "Select to copy", "Copy a completed selection to the clipboard immediately.")
			a.boolRow(settings.KeyShiftInsertPaste, "Shift+Insert paste", "Paste the clipboard on Shift+Insert.")
			a.selectRow(settings.KeyShortcutMode, "Shortcut mode", "Plain uses the platform's usual copy/paste chords; Shifted moves them to Ctrl+Shift so plain Ctrl goes to the shell.",
				[]string{"plain", "shifted"}, []string{"Plain chords", "Ctrl+Shift chords"})
			a.boolRow(settings.KeyKeywordHighlight, "Keyword highlighting", "Tint errors, warnings, successes, URLs and IP addresses in terminal rows.")
			a.boolRow(settings.KeySudoAutofill, "Sudo autofill", "Answer a sudo password prompt with the server's saved password when Enter is pressed.")
		})
	})
	settingsPanel("tmux", "Control-mode tmux integration preferences carried from MaidKit.", func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.boolRow(settings.KeyTmuxEnabled, "Use tmux", "Run SSH terminals inside a persistent tmux session.")
			a.boolRow(settings.KeyTmuxDetachOnClose, "Detach on close", "Closing a tmux tab detaches from the session instead of killing it.")
			a.boolRow(settings.KeyTmuxMouse, "tmux mouse", "Enable mouse reporting in tmux sessions.")
		})
	})
}

func (a *App) settingsConnections() {
	settingsPanel("Connections and startup", "Defaults for opening the workspace and refreshing server state.", func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.boolRow(settings.KeyConnectOnStartup, "Connect on startup", "Reconnect servers when the vault unlocks.")
			a.boolRow(settings.KeyRestoreWorkspaceOnStartup, "Restore workspace", "Reopen the last workspace layout and terminal scrollback.")
			a.boolRow(settings.KeyHideServerAddresses, "Hide server addresses", "Show only the username on server rows and records.")
			a.boolRow(settings.KeyServerMetricsEnabled, "Server metrics", "Collect CPU, memory, disk and network readings from hosts.")
			a.intSelectRow(settings.KeyBackgroundMetricsInterval, "Background refresh interval", "Seconds between background metric collections (15–300).",
				[]string{"15", "30", "60", "120", "300"})
			a.intSelectRow(settings.KeyFocusedDetailInterval, "Focused detail interval", "Seconds between readings while a detail view is focused (3–30).",
				[]string{"3", "5", "10", "15", "30"})
			a.selectRow(settings.KeyTransferConflictMode, "File transfer conflicts", "What to do when a destination file exists.",
				[]string{"rename", "overwrite", "ask"}, []string{"Rename", "Overwrite", "Ask"})
		})
	})
}

func (a *App) settingsAgent() {
	settingsPanel("AI agent", "Policy for the agent operator and its local MCP server.", func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.selectRow(settings.KeyAgentRunPolicy, "Run policy", "How commands proposed by the agent are approved.",
				[]string{"alwaysAsk", "autoReview", "alwaysApprove"}, []string{"Always ask", "Auto review", "Always approve"})
			a.boolRow(settings.KeyAgentSecretRedaction, "Secret redaction", "Redact credentials and tokens from agent context.")
			a.textRow(settings.KeyAgentPersonality, "System personality", "Extra system instructions for the agent (optional).", false)
			a.textRow(settings.KeyAgentPersonalityAgent, "Personality agent", "Agent identifier that hosts the personality.", false)
			a.selectRow(settings.KeyAgentReasoning, "Reasoning effort", "Default reasoning effort for supported models.",
				[]string{"modelDefault", "low", "medium", "high"}, []string{"Model default", "Low", "Medium", "High"})
		})
	})
	settingsPanel("Local MCP server", "Expose this vault's servers, snippets and skills to local MCP clients.", func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.boolRow(settings.KeyLocalMCPEnabled, "Enable local MCP server", "Listen on a loopback port for Model Context Protocol clients.")
			a.intFieldRow(settings.KeyLocalMCPPort, "MCP server port", "TCP port on 127.0.0.1 (default 8746).")
			a.selectRow(settings.KeyLocalMCPReviewMode, "MCP review mode", "How tools called over MCP are reviewed.",
				[]string{"alwaysAsk", "autoReview", "alwaysApprove"}, []string{"Always ask", "Auto review", "Always approve"})
		})
	})
}

func (a *App) settingsStorage() {
	settingsPanel("Vault and backups", "The vault file is the unit of backup and sync. Backups are encrypted with their own passphrase.", func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text("Data directory").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
			ui.Text(a.opts.DataDir).Style(iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint))
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				iui.Button("Manage vaults", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() { a.page.Set("vault") }})
				iui.Button("Lock", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.Lock})
				iui.Button("Change password", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() {
					a.changePassError.Set("")
					a.changePassNew.Set("")
					a.changePassConfirm.Set("")
					a.changePassOpen.Set(true)
				}})
				iui.Button("Export backup", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.openBackupExport})
				iui.Button("Import backup", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.importBackup})
			})
		})
	})
	settingsPanel("Connections", "Portable lists for moving servers between tools or teammates.", func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			iui.Button("Import connections", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.importConnections})
			iui.Button("Export connections", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.openExportDialog})
			iui.Button("Import vault file", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.importVaultFile})
		})
	})
}

func (a *App) settingsSolar() {
	settingsPanel("Solar Network", "Cloud endpoints used by the optional MaidCafe daemon and Metoer feed.", func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.textRow(settings.KeyMaidCafeCloudURL, "MaidCafe cloud URL", "Absolute HTTPS URL of the cloud service (HTTPS required except loopback).", false)
			a.textRow(settings.KeyMaidCafeWorkspaceID, "Workspace ID", "Cloud workspace this vault belongs to (optional).", false)
		})
	})
}

func (a *App) settingsAbout() {
	settingsPanel("About MaidKit", "A native Go port on the Island UI Framework (IUF), using the IslandUI design blueprints (IUI).", func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text("MaidKit 5.0 · native").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			ui.Text("Vault encryption, connection import/export, history, settings and terminal sessions are stored locally. The terminal is IUF's libghostty-vt emulator.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.LineHeight(1.55),
			)
		})
	})
	settingsPanel("Updates", "Update check preferences.", func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.boolRow(settings.KeyUpdateChecksEnabled, "Check for updates", "Look for new releases when the app starts.")
			a.selectRow(settings.KeyUpdateChannel, "Update channel", "Which release channel to follow.",
				[]string{"stable", "beta", "nightly"}, []string{"Stable", "Beta", "Nightly"})
		})
	})
}
