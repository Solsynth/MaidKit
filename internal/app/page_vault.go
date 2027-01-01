package app

import (
	"path/filepath"
	"sort"
	"strings"

	"maidkit/internal/vault"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) vaultPage() {
	pageScroll(func() {
		iui.PageHeader(iui.PageHeaderOptions{
			Title:       "Vault",
			Eyebrow:     "SECURITY",
			Description: "The encrypted database holding servers, credentials, snippets and history. Create or import other vaults, change the password, or move the whole vault with a backup.",
			Actions: func() {
				iui.Button("Lock", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.Lock})
			},
		})
		a.currentVaultPanel()
		a.vaultListPanel()
		a.vaultToolsPanel()
	})
}

func (a *App) currentVaultPanel() {
	path := a.vaultPath
	iui.ConsolePanel(iui.PanelOptions{
		Title: "Current vault",
		Icon:  iui.LockIcon,
		Note:  "unlocked",
		Tone:  iui.TonePrimary,
		Header: func() {
			ui.DynamicOn(a.vaultLabel.Get, func(label string) {
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			})
		},
	}, func() {
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Text(path).Style(
				iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint),
				s.NoWrap(true), s.Overflow(s.Clip),
			)
			ui.Text("Your password never leaves this device; every secret is sealed with AES-256-GCM.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.LineHeight(1.55),
			)
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				iui.Button("Change password", iui.ButtonOptions{
					Kind: iui.KindNeutral,
					OnClick: func() {
						a.changePassError.Set("")
						a.changePassNew.Set("")
						a.changePassConfirm.Set("")
						a.changePassOpen.Set(true)
					},
				})
				iui.Button("Export backup", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.openBackupExport})
				iui.Button("Import backup", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.importBackup})
				iui.Button("Lock vault", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.Lock})
			})
		})
	})
}

func (a *App) vaultToolsPanel() {
	iui.ConsolePanel(iui.PanelOptions{
		Title:       "Vault files",
		Description: "A vault is one .maidkit SQLite file. Keep vaults on synced storage, or import a vault made by the Flutter MaidKit.",
		Icon:        iui.AddCircleIcon,
	}, func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			iui.ButtonPrimary("New vault", iui.ButtonOptions{
				OnClick: func() {
					a.createVaultName.Set("New Vault")
					a.createVaultPass.Set("")
					a.createVaultConfirm.Set("")
					a.createVaultError.Set("")
					a.createVaultOpen.Set(true)
				},
			})
			iui.Button("Import vault file…", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.importVaultFile})
			iui.Button("Import connections…", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.importConnections})
			iui.Button("Export connections…", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.openExportDialog})
		})
		ui.Text("Importing a vault copies it into MaidKit's vault folder, so the original file stays untouched.").Style(
			s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.MarginTop(10),
		)
	})
}

func (a *App) vaultListPanel() {
	iui.ConsolePanel(iui.PanelOptions{
		Title: "Known vaults",
		Icon:  iui.FolderIcon,
	}, func() {
		ui.Dynamic(func() {
			// Subscribe to settings and vault state changes.
			_ = a.settingsVersion.Get()
			_ = a.vaultLabel.Get()
			current := a.vaultPath
			entries := a.knownVaults()
			if len(entries) == 0 {
				ui.Text("No vault files yet. Create one above.").Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint))
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, entry := range entries {
					vaultPath := entry.path
					row := ui.Row().Style(s.Of(
						listRowMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
						s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Padding(10, 12),
						s.Radius(iui.RadiusMark), s.Background(iui.Raised),
						s.BorderWidth(1), s.BorderColor(iui.LineSoft),
						s.Hover(s.Background(iui.RaisedHover)),
					))
					row.Children(func() {
						ui.Box().Style(s.Of(
							s.Width(32), s.Height(32), s.Radius(iui.RadiusMark),
							s.Background(iui.PrimarySoft), s.Align(s.Center), s.Justify(s.Center),
						)).Children(func() {
							iui.LockIcon.Element(16).Style(s.TextColor(iui.Primary))
						})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(entry.label).Style(
									s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
									s.NoWrap(true), s.Overflow(s.Clip),
								)
								if vaultPath == current {
									iui.Chip("current")
								}
							})
							ui.Text(entry.path).Style(
								iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint),
								s.NoWrap(true), s.Overflow(s.Clip),
							)
						})
						if vaultPath != current {
							iui.Button("Open", iui.ButtonOptions{
								Kind: iui.KindNeutral, Size: iui.SizeXSmall,
								OnClick: func() { a.openVaultFromList(vaultPath) },
							})
						}
					})
				}
			})
		})
	})
}

type vaultEntry struct {
	path  string
	label string
}

func (a *App) knownVaults() []vaultEntry {
	seen := map[string]bool{}
	var entries []vaultEntry
	labels := a.prefs.Snapshot().VaultLabels
	add := func(path string) {
		path = vault.NormalizePath(path)
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		persisted := a.files.PersistedPath(path)
		label := labels[persisted]
		if label == "" {
			label = strings.TrimSuffix(filepath.Base(path), ".maidkit")
		}
		entries = append(entries, vaultEntry{path: path, label: label})
	}
	for _, ref := range a.prefs.Snapshot().VaultFiles {
		if resolved := a.files.ResolvePersistedPath(ref); resolved != "" {
			add(resolved)
		}
	}
	if managed, err := a.files.ListManaged(); err == nil {
		for _, path := range managed {
			add(path)
		}
	}
	if a.vaultPath != "" {
		add(a.vaultPath)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].path == a.vaultPath {
			return true
		}
		if entries[j].path == a.vaultPath {
			return false
		}
		return strings.ToLower(entries[i].label) < strings.ToLower(entries[j].label)
	})
	return entries
}

func (a *App) openVaultFromList(path string) {
	if a.vaultPath != "" && vault.SamePath(path, a.vaultPath) {
		return
	}
	if err := a.validateVaultFile(path); err != nil {
		a.notify(iui.ToneDanger, "Could not open vault: "+err.Error())
		return
	}
	a.closeAllSessions()
	if a.vault != nil {
		_ = a.vault.Close()
		a.vault = nil
	}
	a.unlocked.Set(false)
	a.clearData()
	if err := a.openVault(path, true); err != nil {
		a.notify(iui.ToneDanger, "Could not open vault: "+err.Error())
		return
	}
	// openVault tried a blank password; otherwise the gate shows.
	if !a.unlocked.Peek() {
		a.notify(iui.ToneInfo, "Enter the password for the selected vault.")
	}
}
