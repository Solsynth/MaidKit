package app

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"maidkit/internal/cloud"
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
				iui.Button("Rename vault", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() {
					a.vaultUI.openRename(a.vaultPath)
				}})
				iui.Button("Move vault…", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() {
					a.moveVaultDialog()
				}})
				iui.Button("Export backup", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.openBackupExport})
				iui.Button("Import backup", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.importBackup})
				iui.Button("Lock vault", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.Lock})
			})
			a.biometricSettingsRow()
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
			iui.Button("New vault in folder…", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() {
				a.vaultUI.openCreateExternal()
			}})
			iui.Button("Import vault file…", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.importVaultFile})
			iui.Button("Import into new vault…", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.importConnectionsIntoNewVault})
			iui.Button("Download cloud vault…", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() {
				a.vaultUI.openCloudDownload()
			}})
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
			bindings := a.vaultUI.bindings.Get()
			current := a.vaultPath
			entries := a.knownVaults()
			if len(entries) == 0 {
				ui.Text("No vault files yet. Create one above.").Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint))
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, entry := range entries {
					vaultPath := entry.path
					cfg := bindings[vaultPath]
					row := ui.Column().Style(s.Of(
						listRowMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
						s.Width(s.Fill), s.Gap(8), s.Padding(10, 12),
						s.Radius(iui.RadiusMark), s.Background(iui.Raised),
						s.BorderWidth(1), s.BorderColor(iui.LineSoft),
						s.Hover(s.Background(iui.RaisedHover)),
					))
					row.Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Of(
								s.Width(32), s.Height(32), s.Radius(iui.RadiusMark),
								s.Background(iui.PrimarySoft), s.Align(s.Center), s.Justify(s.Center),
							)).Children(func() {
								iui.LockIcon.Element(16).Style(s.TextColor(iui.Primary))
							})
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
									ui.Text(entry.label).Style(
										s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
										s.NoWrap(true), s.Overflow(s.Clip),
									)
									if vault.SamePath(vaultPath, current) {
										iui.Chip("current")
									}
									if a.files.PersistedPath(vaultPath) == vaultPath {
										iui.Chip("external")
									}
								})
								ui.Text(vaultPath).Style(
									iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint),
									s.NoWrap(true), s.Overflow(s.Clip),
								)
								ui.Text(vaultSyncSummary(cfg)).Style(s.FontSize(11), s.TextColor(iui.Dim))
							})
							if !vault.SamePath(vaultPath, current) {
								iui.Button("Open", iui.ButtonOptions{
									Kind: iui.KindNeutral, Size: iui.SizeXSmall,
									OnClick: func() { a.openVaultFromList(vaultPath) },
								})
							}
							iui.IconButton("Rename "+entry.label, iui.EditIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { a.vaultUI.openRename(vaultPath) },
							})
							iui.IconButton("Move "+entry.label, iui.FolderIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { a.moveVaultPathDialog(vaultPath, entry.label) },
							})
							iui.IconButton("Cloud bind "+entry.label, iui.CloudSyncIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { a.openBindVaultDialog(vaultPath, entry.label) },
							})
							if !vault.SamePath(vaultPath, current) {
								iui.IconButton("Delete "+entry.label, iui.DeleteIcon, iui.ButtonOptions{
									Kind: iui.KindQuiet, Size: iui.SizeXSmall,
									OnClick: func() { a.vaultUI.requestDelete(vaultPath) },
								})
							}
						})
					})
				}
			})
		})
	})
}

func vaultSyncSummary(cfg *cloud.CloudSyncConfig) string {
	if cfg == nil {
		return "Cloud sync not bound"
	}
	ws := cfg.WorkspaceName
	if ws == "" {
		ws = cfg.WorkspaceID
	}
	last := "never synced"
	if cfg.LastSyncedAt != nil {
		last = "last synced " + cfg.LastSyncedAt.Local().Format("2006-01-02 15:04")
	}
	state := ""
	if cfg.PendingDownload {
		state = " · pending download"
	}
	return fmt.Sprintf("Cloud sync: %s · %s%s", ws, last, state)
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
		// A pending cloud download has no file yet, but the vault is selected.
		if a.vaultUI != nil && a.vaultUI.pendingCloud.Peek() || a.fileExists(a.vaultPath) {
			add(a.vaultPath)
		}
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
