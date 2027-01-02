package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// filesPage is the File manager workspace tab: a calm desktop SFTP browser
// with a pill address bar, sortable dense table, and status bar.
func (a *App) filesPage() {
	st := a.fileManager
	if st == nil {
		return
	}
	p := a.colors
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLowest), s.TextColor(p.OnSurface), s.Font(uiFontSans),
	)).Children(func() {
		ui.Dynamic(func() {
			servers := a.filesServers(a.servers.Get())
			if len(servers) == 0 {
				ui.Box().Style(s.Of(
					s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
				)).Children(func() {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.FolderIcon,
						Title: "No SSH servers yet",
						Body:  "Add an SSH server on the dashboard to browse its files here.",
						Action: func() {
							iui.ButtonPrimary("Add server", iui.ButtonOptions{OnClick: func() { a.openServerEditor(nil) }})
						},
					})
				})
				return
			}
			a.filesAddressBar(st)
			a.filesFilterBar(st)
			ui.Dynamic(func() {
				if msg := st.errorMsg.Get(); msg != "" {
					ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(6, 16))).Children(func() {
						iui.Note(iui.ToneDanger, msg)
					})
				}
			})
			a.filesTableHeader(st)
			ui.Box().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))).Children(func() {
				iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLowest}, func() {
					ui.Dynamic(func() {
						if st.loading.Get() {
							ui.Row().Style(s.Of(
								s.Width(s.Fill), s.Padding(24, 16),
								s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
							)).Children(func() {
								a.filesSpinner(16)
								ui.Text("Loading…").Style(s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant))
							})
							return
						}
						a.filesListing(st)
					})
				})
			})
			a.filesStatusBar(st)
		})
	})
}

func (a *App) filesSpinner(size float32) {
	box := ui.Box().Style(s.Width(size), s.Height(size))
	box.Children(func() { iui.OutlineSpinner() })
}

func (a *App) filesIconBtn(label string, icon iui.Icon, enabled bool, onClick func()) {
	p := a.colors
	iconColor := p.OnSurfaceVariant
	if !enabled {
		iconColor = p.Outline.Alpha(0.45)
	}
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
		s.Width(28), s.Height(28), s.Padding(0), s.NoShrink(true),
		s.Radius(radiusSm), s.Background(s.Transparent),
		s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(p.ContainerHigh)),
		s.Pressed(s.Background(p.ContainerHighest)),
	))
	if !enabled {
		btn.Disabled(true)
	} else {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		icon.Element(16).Style(s.TextColor(iconColor))
	})
}

// filesAddressBar renders the browser-style top navigation strip: back/forward/up,
// pill path bar with trailing edit icon, search, refresh and more menu.
func (a *App) filesAddressBar(st *filesState) {
	p := a.colors
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(46), s.NoShrink(true),
		s.Padding(0, 12), s.Gap(6), s.Align(s.Center),
		s.Background(p.ContainerLowest),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.OutlineVariant.Alpha(0.28)),
	))
	row.Children(func() {
		ui.Dynamic(func() {
			canBack := st.canBack.Get()
			canFwd := st.canForward.Get()
			hasDir := st.dir.Get() != ""
			a.filesIconBtn("Back", iui.ArrowBackIcon, canBack, a.filesBack)
			a.filesIconBtn("Forward", iui.ArrowForwardIcon, canFwd, a.filesForward)
			a.filesIconBtn("Up", iui.UpvoteIcon, hasDir, a.filesUp)
		})
		// Rounded pill path field with trailing edit icon.
		pill := ui.Row().Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Height(34),
			s.Radius(radiusPill), s.Background(p.ContainerHigh.Alpha(0.65)),
			s.Padding(0, 6, 0, 14), s.Gap(6), s.Align(s.Center),
		))
		pill.Children(func() {
			input := ui.TextInputBase(st.path).Placeholder("/")
			input.Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Height(32),
				s.BorderWidth(0), s.Background(s.Transparent),
				s.Hover(s.Background(s.Transparent)),
				s.Padding(0), s.Font(uiFontMono), s.FontSize(13),
				s.TextColor(p.OnSurface),
			))
			input.OnSubmit(func() {
				st.pathEditing.Set(false)
				a.filesGo()
			})
			a.filesIconBtn("Edit path", iui.EditIcon, true, func() {
				input.Focus()
			})
		})
		ui.Dynamic(func() {
			active := st.filterOpen.Get()
			iconColor := p.OnSurfaceVariant
			bg := s.Transparent
			if active {
				iconColor = p.Primary
				bg = p.Primary.Alpha(0.12)
			}
			btn := ui.ButtonBase().Label("Filter files").Tooltip("Filter files").Style(s.Of(
				s.Width(28), s.Height(28), s.Padding(0), s.NoShrink(true),
				s.Radius(radiusSm), s.Background(bg),
				s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(p.ContainerHigh)),
			))
			btn.OnClick(func() {
				next := !st.filterOpen.Peek()
				st.filterOpen.Set(next)
				if !next {
					st.filterQuery.Set("")
				}
			})
			btn.Children(func() {
				iui.SearchIcon.Element(16).Style(s.TextColor(iconColor))
			})
		})
		a.filesIconBtn("Refresh", iui.RefreshIcon, true, a.filesRefresh)
		a.filesIconBtn("More actions", iui.MoreVerticalIcon, true, func() {
			st.menuOpen.Set(true)
		})
	})
}

func (a *App) filesFilterBar(st *filesState) {
	p := a.colors
	ui.Show(st.filterOpen, func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(38), s.NoShrink(true),
			s.Padding(0, 16), s.Gap(8), s.Align(s.Center),
			s.Background(p.ContainerLow),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.OutlineVariant.Alpha(0.25)),
		)).Children(func() {
			iui.SearchIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant))
			input := ui.TextInputBase(st.filterQuery).Placeholder("Filter current folder…").Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Height(28),
				s.BorderWidth(0), s.Background(s.Transparent),
				s.Padding(0), s.Font(uiFontSans), s.FontSize(13),
				s.TextColor(p.OnSurface),
			))
			input.Focus()
			a.filesIconBtn("Close filter", iui.CloseIcon, true, func() {
				st.filterOpen.Set(false)
				st.filterQuery.Set("")
			})
		})
	})
}

func (a *App) filesTableHeader(st *filesState) {
	p := a.colors
	header := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(32), s.NoShrink(true),
		s.Padding(0, 16), s.Gap(10), s.Align(s.Center),
		s.Background(p.ContainerLowest),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.OutlineVariant.Alpha(0.25)),
	))
	sortHeader := func(field, label string, width float32, align s.Alignment) {
		ui.Dynamic(func() {
			active := st.sortField.Get() == field
			asc := st.sortAsc.Get()
			text := label
			if active {
				if asc {
					text += " ↑"
				} else {
					text += " ↓"
				}
			}
			col := p.OnSurfaceVariant
			if active {
				col = p.Primary
			}
			btn := ui.ButtonBase().Label("Sort by " + label).Style(s.Of(
				s.Padding(2, 0), s.Background(s.Transparent),
				s.Align(s.Center), s.Justify(align),
				s.NoShrink(width > 0),
			))
			if width > 0 {
				btn.Style(s.Width(width))
			} else {
				btn.Style(s.Grow(1), s.MinWidth(0))
			}
			btn.OnClick(func() { a.filesToggleSort(field) })
			btn.Children(func() {
				ui.Text(text).Style(
					s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium),
					s.TextColor(col), s.NoWrap(true),
				)
			})
		})
	}
	header.Children(func() {
		sortHeader("name", "Name", 0, s.Start)
		sortHeader("size", "Size", 84, s.End)
		sortHeader("modified", "Modified", 112, s.End)
		ui.Row().Style(s.Width(96), s.NoShrink(true), s.Justify(s.End)).Children(func() {
			ui.Text("Permissions").Style(
				s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium),
				s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
			)
		})
		// Spacer matching trailing inline action icons.
		ui.Box().Style(s.Width(84), s.NoShrink(true))
	})
}

func (a *App) filesListing(st *filesState) {
	p := a.colors
	entries, _ := a.filesVisibleEntries()
	dir := st.dir.Get()
	if len(entries) == 0 {
		title := "This folder is empty"
		body := "Use the menu to upload or create files here."
		if dir == "" {
			title = "Nothing loaded yet"
			body = "Press Refresh to browse files on the selected server."
		} else if strings.TrimSpace(st.filterQuery.Get()) != "" {
			title = "No matching files"
			body = "Clear the filter to see all entries in this folder."
		}
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(48, 24), s.Align(s.Center), s.Justify(s.Center))).Children(func() {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.FolderIcon,
				Title: title,
				Body:  body,
			})
		})
		return
	}
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(2, 0))).Children(func() {
		for _, e := range entries {
			entry := e
			row := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Height(36), s.Padding(0, 16), s.Gap(10),
				s.Align(s.Center), s.Background(s.Transparent),
				s.Hover(s.Background(p.ContainerHigh.Alpha(0.45))),
			))
			row.Children(func() {
				nameBtn := ui.ButtonBase().Label(entry.Name).Style(s.Of(
					s.Grow(1), s.MinWidth(0), s.Height(34), s.Padding(0),
					s.Gap(10), s.Align(s.Center), s.Justify(s.Start),
					s.Background(s.Transparent),
				))
				nameBtn.OnClick(func() { a.filesEntryClicked(entry) })
				nameBtn.Children(func() {
					icon := iui.DescriptionIcon
					iconColor := p.OnSurfaceVariant
					if entry.IsDir {
						icon = iui.FolderIcon
						iconColor = p.Primary
					}
					icon.Element(17).Style(s.TextColor(iconColor), s.NoShrink(true))
					ui.Text(entry.Name).Style(
						s.Font(uiFontSans), s.FontSize(13.5), s.TextColor(p.OnSurface),
						s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
					)
					if entry.IsSymlink {
						iui.Chip("link")
					}
				})
				sizeText := "—"
				if !entry.IsDir {
					sizeText = formatFileSize(entry.Size)
				}
				ui.Row().Style(s.Width(84), s.NoShrink(true), s.Justify(s.End)).Children(func() {
					ui.Text(sizeText).Style(
						s.Font(uiFontSans), s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant),
						s.NoWrap(true),
					)
				})
				ui.Row().Style(s.Width(112), s.NoShrink(true), s.Justify(s.End)).Children(func() {
					ui.Text(formatFileModifiedDate(entry.Modified)).Style(
						s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						s.NoWrap(true),
					)
				})
				ui.Row().Style(s.Width(96), s.NoShrink(true), s.Justify(s.End)).Children(func() {
					ui.Text(formatFileMode(entry.Mode)).Style(
						s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						s.NoWrap(true),
					)
				})
				ui.Row().Style(s.Width(84), s.NoShrink(true), s.Gap(2), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					if !entry.IsDir {
						a.filesIconBtn("Download "+entry.Name, iui.DownloadIcon, true, func() { a.filesPromptDownload(entry) })
					}
					a.filesIconBtn("Rename "+entry.Name, iui.EditIcon, true, func() { a.filesPromptRename(entry) })
					a.filesIconBtn("Delete "+entry.Name, iui.DeleteIcon, true, func() { a.filesDelete(entry) })
				})
			})
		}
	})
}

func (a *App) filesStatusBar(st *filesState) {
	p := a.colors
	ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(28), s.NoShrink(true),
		s.Padding(0, 16), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Background(p.ContainerLow),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.OutlineVariant.Alpha(0.28)),
	)).Children(func() {
		ui.Dynamic(func() {
			visible, hidden := a.filesVisibleEntries()
			label := fmt.Sprintf("%d items", len(visible))
			if hidden > 0 {
				if st.showHidden.Get() {
					label += fmt.Sprintf(" · %d hidden shown", hidden)
				} else {
					label += fmt.Sprintf(" · %d hidden", hidden)
				}
			}
			ui.Text(label).Style(
				s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
			)
		})
		ui.Text("SFTP · UTF-8").Style(
			s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.Outline),
		)
	})
}

func formatFileSize(bytes int64) string {
	switch {
	case bytes < 1024:
		return fmt.Sprintf("%d B", bytes)
	case bytes < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
	}
}

func formatFileModifiedDate(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("2006-01-02")
}

func formatFileMode(mode os.FileMode) string {
	if mode == 0 {
		return "—"
	}
	perm := mode.Perm().String()
	if len(perm) > 1 {
		return perm[1:]
	}
	return perm
}

// --- Tabbed file editor pane view ---

// fileEditorPaneView renders one open remote file directly inside its own
// workspace tab: slim toolbar with cloud status + remote path, line-number
// gutter, borderless monospace editor canvas, and thin status bar.
func (a *App) fileEditorPaneView(content *workspaceContent) {
	p := a.colors
	ed := a.fileEditorByContent(content)
	if ed == nil {
		ui.Box().Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
			s.Background(p.ContainerLowest),
		)).Children(func() {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.DescriptionIcon,
				Title: "File editor closed",
				Body:  "Open a file from the File manager to edit it here.",
			})
		})
		return
	}
	// Keep dirty state synced with edits in real time.
	ui.Watch(ed.content.Get, func(_, _ string) {
		ed.syncDirty()
	})
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLowest), s.TextColor(p.OnSurface), s.Font(uiFontSans),
	)).Children(func() {
		// Slim editor toolbar.
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(42), s.NoShrink(true),
			s.Padding(0, 12, 0, 16), s.Gap(8), s.Align(s.Center),
			s.Background(p.ContainerLow),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.OutlineVariant.Alpha(0.28)),
		)).Children(func() {
			ui.Dynamic(func() {
				dirty := ed.dirty.Get()
				icon := iui.CloudDoneIcon
				col := p.OnSurfaceVariant
				if dirty {
					icon = iui.CloudSyncIcon
					col = p.Primary
				}
				icon.Element(16).Style(s.TextColor(col), s.NoShrink(true))
			})
			ui.Text(ed.path).Style(
				s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(13),
				s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
			)
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				a.filesIconBtn("Find", iui.SearchIcon, true, func() {
					ed.findOpen.Set(!ed.findOpen.Peek())
				})
				ui.Dynamic(func() {
					on := ed.lineNumbers.Get()
					col := p.OnSurfaceVariant
					bg := s.Transparent
					if on {
						col = p.Primary
						bg = p.Primary.Alpha(0.12)
					}
					btn := ui.ButtonBase().Label("Toggle line numbers").Tooltip("Toggle line numbers").Style(s.Of(
						s.Width(28), s.Height(28), s.Radius(radiusSm), s.Background(bg),
						s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(p.ContainerHigh)),
					))
					btn.OnClick(func() { ed.lineNumbers.Set(!ed.lineNumbers.Peek()) })
					btn.Children(func() {
						iui.CodeIcon.Element(16).Style(s.TextColor(col))
					})
				})
				a.filesIconBtn("Reload file", iui.RefreshIcon, ed.exists, func() {
					a.filesReloadEditor(ed)
				})
				ui.Dynamic(func() {
					dirty := ed.dirty.Get()
					busy := ed.loading.Get() || ed.saving.Get()
					bg := p.ContainerHigh
					fg := p.OnSurfaceVariant
					if dirty && !busy {
						bg = p.Primary
						fg = p.OnPrimary
					}
					btn := ui.ButtonBase().Label("Save file").Tooltip("Save file").Style(s.Of(
						s.Height(28), s.Padding(0, 12), s.Radius(radiusPill),
						s.Background(bg), s.Align(s.Center), s.Justify(s.Center),
						s.Gap(6),
					))
					if busy {
						btn.Disabled(true)
					} else {
						btn.OnClick(func() { a.filesSaveSpecificEditor(ed) })
					}
					btn.Children(func() {
						label := "Save"
						if ed.saving.Get() {
							label = "Saving…"
						}
						ui.Text(label).Style(
							s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Medium),
							s.TextColor(fg), s.NoWrap(true),
						)
					})
				})
			})
		})
		// Optional inline Find bar.
		ui.Show(ed.findOpen, func() {
			ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Height(36), s.NoShrink(true),
				s.Padding(0, 16), s.Gap(8), s.Align(s.Center),
				s.Background(p.ContainerLow),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.OutlineVariant.Alpha(0.25)),
			)).Children(func() {
				iui.SearchIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant))
				input := ui.TextInputBase(ed.findQuery).Placeholder("Find in file…").Style(s.Of(
					s.Grow(1), s.MinWidth(0), s.Height(26),
					s.BorderWidth(0), s.Background(s.Transparent),
					s.Padding(0), s.Font(uiFontMono), s.FontSize(12.5),
					s.TextColor(p.OnSurface),
				))
				input.Focus()
				ui.Dynamic(func() {
					q := ed.findQuery.Get()
					if q == "" {
						return
					}
					count := strings.Count(strings.ToLower(ed.content.Get()), strings.ToLower(q))
					ui.Text(fmt.Sprintf("%d matches", count)).Style(
						s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
					)
				})
				a.filesIconBtn("Close find", iui.CloseIcon, true, func() {
					ed.findOpen.Set(false)
					ed.findQuery.Set("")
				})
			})
		})
		// Inline error note if load/save failed.
		ui.Dynamic(func() {
			if msg := ed.errorMsg.Get(); msg != "" {
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(8, 16))).Children(func() {
					iui.Note(iui.ToneDanger, msg)
				})
			}
		})
		// Code canvas: line-number gutter + borderless monospace text area.
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))).Children(func() {
			iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLowest}, func() {
				ui.Dynamic(func() {
					if ed.loading.Get() {
						ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(32, 16),
							s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
						)).Children(func() {
							a.filesSpinner(16)
							ui.Text("Loading file…").Style(s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					ui.Row().Style(s.Of(
						s.Width(s.Fill), s.MinHeight(480), s.Padding(12, 16, 12, 8),
						s.Align(s.Start), s.Gap(12),
					)).Children(func() {
						ui.Show(ed.lineNumbers, func() {
							ui.Dynamic(func() {
								lines := strings.Count(ed.content.Get(), "\n") + 1
								var b strings.Builder
								for i := 1; i <= lines; i++ {
									if i > 1 {
										b.WriteByte('\n')
									}
									b.WriteString(strconv.Itoa(i))
								}
								ui.Text(b.String()).Style(
									s.Width(36), s.NoShrink(true),
									s.Font(uiFontMono), s.FontSize(13), s.LineHeight(1.6),
									s.TextAlign(s.End), s.TextColor(p.Outline),
								)
							})
						})
						ui.TextAreaBase(ed.content).Style(s.Of(
							s.Grow(1), s.MinWidth(0), s.MinHeight(480),
							s.BorderWidth(0), s.Background(s.Transparent),
							s.Hover(s.Background(s.Transparent)),
							s.Padding(0), s.Font(uiFontMono), s.FontSize(13),
							s.LineHeight(1.6), s.TextColor(p.OnSurface),
						))
					})
				})
			})
		})
		// Thin editor status bar.
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(28), s.NoShrink(true),
			s.Padding(0, 16), s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.Background(p.ContainerLow),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.OutlineVariant.Alpha(0.28)),
		)).Children(func() {
			ui.Dynamic(func() {
				ui.Text(ed.saveStatus.Get()).Style(
					s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
				)
			})
			ui.Dynamic(func() {
				text := ed.content.Get()
				lines := strings.Count(text, "\n") + 1
				size := len(text)
				eol := "LF"
				if strings.Contains(text, "\r\n") {
					eol = "CRLF"
				}
				lang := fileEditorLanguage(ed.name)
				meta := fmt.Sprintf("%d L   %d B   %s   %s", lines, size, eol, lang)
				ui.Text(meta).Style(
					s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.Outline),
				)
			})
		})
	})
}

// filesDialogs renders the file manager's More actions menu, name prompt and
// transfer dialogs. File editing now lives directly in workspace tabs.
func (a *App) filesDialogs() {
	st := a.fileManager
	if st == nil {
		return
	}
	appDialog(st.menuOpen, iui.DialogOptions{
		Title:    "File actions",
		MaxWidth: 380,
		OnClose:  func() { st.menuOpen.Set(false) },
	}, func() {
		closeThen := func(fn func()) func() {
			return func() {
				st.menuOpen.Set(false)
				fn()
			}
		}
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12))).Children(func() {
			servers := a.filesServers(a.servers.Peek())
			if len(servers) > 1 {
				ids := make([]string, len(servers))
				names := make(map[string]string, len(servers))
				for i, srv := range servers {
					id := strconv.FormatInt(srv.ID, 10)
					ids[i] = id
					names[id] = srv.Name
				}
				sel := iui.SelectNamed(st.serverSel, ids, func(id string) string { return names[id] },
					iui.SelectOptions{Label: "Server"})
				sel.OnChange(func() {
					st.menuOpen.Set(false)
					a.filesServerChanged()
				})
			}
			hiddenLabel := "Show hidden files"
			if st.showHidden.Peek() {
				hiddenLabel = "Hide hidden files"
			}
			iui.GroupedList([]iui.GroupedListItem{
				{Icon: iui.UploadIcon, Title: "Upload file…", OnClick: closeThen(a.filesPromptUpload)},
				{Icon: iui.AddIcon, Title: "New file", OnClick: closeThen(a.filesPromptNewFile)},
				{Icon: iui.FolderIcon, Title: "New folder", OnClick: closeThen(a.filesPromptNewFolder)},
				{Icon: iui.FilterIcon, Title: hiddenLabel, OnClick: closeThen(a.filesToggleHidden)},
			})
		})
	})
	appDialog(st.promptOpen, iui.DialogOptions{
		Title:    "File",
		MaxWidth: 440,
		OnClose:  a.filesClosePrompt,
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.DynamicOn(st.promptTitle.Get, func(title string) {
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
			})
			field := iui.TextField(st.promptValue, iui.FieldOptions{Label: "Name", Placeholder: "name"})
			field.Input.OnSubmit(a.filesConfirmPrompt)
			ui.DynamicOn(st.promptError.Get, func(msg string) {
				if msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
			ui.Dynamic(func() {
				dialogActions("Cancel", a.filesClosePrompt, st.promptConfirm.Get(), iui.TonePrimary, a.filesConfirmPrompt, nil)
			})
		})
	})
	a.filesTransferDialog(st)
}
