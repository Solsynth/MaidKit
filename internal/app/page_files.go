package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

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
			if split := a.filesSplitPane(); split != nil {
				splitEl := ui.SplitVerticalPercent(st.splitRatio, func() {
					a.filesPrimaryPaneView(st)
				}, func() {
					a.filesSplitPaneView(st, split)
				})
				splitEl.Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)))
			} else {
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0))).Children(func() {
					a.filesPrimaryPaneView(st)
				})
			}
			a.filesStatusBar(st)
		})
	})
}

// filesPrimaryPaneView renders the primary browser pane: address bar, filter,
// favorites, table and listing with drag/drop targets.
func (a *App) filesPrimaryPaneView(st *filesState) {
	p := a.colors
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLowest),
	)).Children(func() {
		a.filesAddressBar(st)
		a.filesFilterBar(st)
		a.filesFavoritesBar(st)
		ui.Dynamic(func() {
			if msg := st.errorMsg.Get(); msg != "" {
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(6, 16))).Children(func() {
					iui.Note(iui.ToneDanger, msg)
				})
			}
		})
		a.filesTableHeader(st)
		a.filesPaneBody(st, a.filesPrimaryPane(), false)
	})
}

// filesSplitPaneView renders the second remote browser pane.
func (a *App) filesSplitPaneView(st *filesState, pane *filesPane) {
	p := a.colors
	srv, ok := a.paneServer(pane)
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLowest),
	)).Children(func() {
		row := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(46), s.NoShrink(true),
			s.Padding(0, 12), s.Gap(6), s.Align(s.Center),
			s.Background(p.ContainerLowest),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.OutlineVariant.Alpha(0.28)),
		))
		row.Children(func() {
			if ok {
				iui.Chip(srv.Name)
			} else {
				iui.Chip("Choose server")
			}
			input := ui.TextInputBase(st.splitDir).Placeholder("/")
			input.Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Height(32),
				s.Radius(radiusPill), s.Background(p.ContainerHigh.Alpha(0.65)),
				s.BorderWidth(0), s.Padding(0, 12),
				s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface),
			))
			input.OnSubmit(a.filesSplitGo)
			a.filesIconBtn("Second pane up", iui.UpvoteIcon, ok, a.filesSplitUp)
			a.filesIconBtn("Second pane refresh", iui.RefreshIcon, ok, a.filesSplitRefresh)
			a.filesIconBtn("Second pane server", iui.DnsIcon, true, func() {
				st.splitPickOpen.Set(true)
			})
			a.filesIconBtn("Close second pane", iui.CloseIcon, true, a.filesCloseSplit)
		})
		ui.Dynamic(func() {
			if msg := st.splitError.Get(); msg != "" {
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(6, 16))).Children(func() {
					iui.Note(iui.ToneDanger, msg)
				})
			}
		})
		a.filesTableHeader(st)
		a.filesPaneBody(st, pane, true)
	})
}

// filesPaneBody renders a pane's scrollable listing with drop targets for
// internal drags and files dragged from the operating system.
func (a *App) filesPaneBody(st *filesState, pane *filesPane, split bool) {
	p := a.colors
	dir := st.paneDir(pane)
	body := ui.Box().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)))
	body.OnDrop(func(data fileDrag, _ ui.Point) {
		srv, ok := a.paneServer(pane)
		if ok {
			a.fileDropInto(data, srv.ID, dir, false)
		}
	})
	body.OnFileDrop(func(paths []string) {
		srv, ok := a.paneServer(pane)
		if ok {
			a.filesHandleFileDropInto(srv, dir, paths)
		}
	})
	body.ContextMenu(func(menu *ui.Menu) { a.filesBackgroundMenu(menu, pane, split) })
	body.Children(func() {
		iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLowest}, func() {
			ui.Dynamic(func() {
				_ = st.selRev.Get()
				loading := st.loading.Get()
				if split {
					loading = st.splitLoading.Get()
				}
				if loading {
					ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(24, 16),
						s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
					)).Children(func() {
						a.filesSpinner(16)
						ui.Text("Loading…").Style(s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant))
					})
					return
				}
				if split {
					srv, ok := a.paneServer(pane)
					if !ok {
						a.filesEmptyPane("Select a server for this pane", "Use the server button to pick a second server.")
						return
					}
					a.filesSplitListing(st, pane, srv, dir)
					return
				}
				a.filesListing(st)
			})
		})
	})
}

func (a *App) filesEmptyPane(title, body string) {
	ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(48, 24), s.Align(s.Center), s.Justify(s.Center))).Children(func() {
		iui.EmptyState(iui.EmptyStateOptions{
			Icon: iui.FolderIcon, Title: title, Body: body,
		})
	})
}

// filesFavoritesBar lists the selected server's favorite folders.
func (a *App) filesFavoritesBar(st *filesState) {
	p := a.colors
	ui.Dynamic(func() {
		favs := st.favorites.Get()
		open := st.favOpen.Get()
		if len(favs) == 0 && !open {
			return
		}
		cur := st.dir.Get()
		row := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(34), s.NoShrink(true),
			s.Padding(0, 16), s.Gap(6), s.Align(s.Center),
			s.Background(p.ContainerLow),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.OutlineVariant.Alpha(0.25)),
		))
		row.Children(func() {
			iui.BookmarkIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			if len(favs) == 0 {
				ui.Text("No favorite folders yet. Use the star to keep this folder here.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
					s.NoWrap(true), s.Overflow(s.Clip),
				))
				return
			}
			for _, fav := range favs {
				target := fav
				active := cur == target
				bg := p.ContainerHigh.Alpha(0.55)
				fg := p.OnSurfaceVariant
				if active {
					bg = p.SecondaryContainer.Alpha(0.75)
					fg = p.OnSecondaryContainer
				}
				btn := ui.ButtonBase().Label("Favorite " + filesFavoriteLabel(target)).Tooltip(target).Style(s.Of(
					s.Height(26), s.Padding(0, 10), s.Radius(radiusSm),
					s.Background(bg), s.Align(s.Center), s.Justify(s.Center),
					s.NoShrink(true), s.Hover(s.Background(p.ContainerHigh)),
				))
				btn.OnClick(func() { a.filesNavigateFavorite(target) })
				btn.ContextMenu(func(menu *ui.Menu) {
					menu.Item("Remove favorite").Danger().OnClick(func() { a.filesRemoveFavorite(target) })
				})
				btn.Children(func() {
					ui.Text(filesFavoriteLabel(target)).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(fg), s.NoWrap(true),
					))
				})
			}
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
			favs := st.favorites.Get()
			cur := st.dir.Get()
			active := false
			for _, f := range favs {
				if f == cur {
					active = true
					break
				}
			}
			label := "Add to favorites"
			if active {
				label = "Remove from favorites"
			}
			col := p.OnSurfaceVariant
			bg := s.Transparent
			var icon iui.Icon = iui.StarIcon
			if active {
				icon = iui.StarFillIcon
				col = p.Primary
				bg = p.Primary.Alpha(0.12)
			}
			btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
				s.Width(28), s.Height(28), s.Padding(0), s.NoShrink(true),
				s.Radius(radiusSm), s.Background(bg),
				s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(p.ContainerHigh)),
			))
			btn.OnClick(a.filesToggleFavorite)
			btn.Children(func() {
				icon.Element(16).Style(s.TextColor(col))
			})
		})
		a.filesIconBtn("Favorites", iui.BookmarkIcon, true, func() {
			st.favOpen.Set(!st.favOpen.Peek())
		})
		a.filesIconBtn("Select all", iui.ChecklistIcon, true, a.filesSelectAll)
		ui.Dynamic(func() {
			splitOpen := st.splitServer.Get() != ""
			label := "Second pane"
			var icon iui.Icon = iui.SwapHorizIcon
			if splitOpen {
				label = "Close second pane"
				icon = iui.CloseIcon
			}
			a.filesIconBtn(label, icon, true, func() {
				if splitOpen {
					a.filesCloseSplit()
					return
				}
				st.splitPickOpen.Set(true)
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
	entries, _ := a.filesVisibleEntries()
	dir := st.dir.Get()
	srv, ok := a.filesSelectedServer()
	if !ok {
		a.filesEmptyPane("No server selected", "Pick an SSH server from the file actions menu.")
		return
	}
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
		a.filesEmptyPane(title, body)
		return
	}
	cut := st.cutPaths(srv.ID)
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(2, 0))).Children(func() {
		for i := range entries {
			index := i
			entry := entries[i]
			full := filesEntryPath(dir, entry)
			a.filesListingRow(filesRowOptions{
				srv: srv, dir: dir, entries: entries, index: index, entry: entry,
				selected: st.selected, cut: cut,
				onSelect: func(ev ui.PointerEvent) {
					a.filesSelect(dir, entries, index,
						ev.Mods&(ui.Cmd|ui.Ctrl) != 0, ev.Mods&ui.Shift != 0)
				},
				onOpen: func() { a.filesEntryClicked(entry) },
				onMenu: func(menu *ui.Menu) {
					if !st.selected[full] {
						a.filesSelect(dir, entries, index, false, false)
					}
					a.filesPrimaryEntryMenu(menu, entry)
				},
				drag: func() any {
					return a.filesDragPayload(srv, dir, entries, st.selected, entry)
				},
				onDropFile: func(data fileDrag, folder string) {
					a.fileDropInto(data, srv.ID, folder, false)
				},
				onDropOS: func(paths []string, folder string) {
					a.filesHandleFileDropInto(srv, folder, paths)
				},
				onDownload: func(e sshx.FileEntry) { a.filesPromptDownload(e) },
				onRename:   func(e sshx.FileEntry) { a.filesPromptRename(e) },
				onDelete:   func(e sshx.FileEntry) { a.filesDelete(e) },
			})
		}
	})
}

// filesRowOptions configures one browser listing row.
type filesRowOptions struct {
	srv      model.Server
	dir      string
	entries  []sshx.FileEntry
	index    int
	entry    sshx.FileEntry
	selected map[string]bool
	cut      map[string]bool

	onSelect   func(ui.PointerEvent)
	onOpen     func()
	onMenu     func(*ui.Menu)
	drag       func() any
	onDropFile func(fileDrag, string)
	onDropOS   func([]string, string)
	onDownload func(sshx.FileEntry)
	onRename   func(sshx.FileEntry)
	onDelete   func(sshx.FileEntry)
}

// filesListingRow renders one selectable, draggable and drop-aware row.
func (a *App) filesListingRow(opts filesRowOptions) {
	p := a.colors
	entry := opts.entry
	full := filesEntryPath(opts.dir, entry)
	selected := opts.selected[full]
	dimmed := opts.cut[full]
	bg := s.Transparent
	if selected {
		bg = p.Primary.Alpha(0.14)
	}
	rowStyle := s.Of(
		s.Width(s.Fill), s.Height(36), s.Padding(0, 16), s.Gap(10),
		s.Align(s.Center), s.Background(bg),
		s.Hover(s.Background(p.ContainerHigh.Alpha(0.45))),
	)
	if dimmed {
		rowStyle = s.Of(rowStyle, s.Opacity(0.55))
	}
	row := ui.Row().Style(rowStyle)
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerPress || ev.Button != 0 {
			return
		}
		toggle := ev.Mods&(ui.Cmd|ui.Ctrl) != 0
		rng := ev.Mods&ui.Shift != 0
		if opts.onSelect != nil {
			opts.onSelect(ev)
		}
		if ev.Clicks >= 2 && !toggle && !rng && opts.onOpen != nil {
			opts.onOpen()
		}
	})
	row.ContextMenu(func(menu *ui.Menu) {
		if opts.onMenu != nil {
			opts.onMenu(menu)
		}
	})
	if opts.drag != nil {
		row.DragFrom(opts.drag)
	}
	if entry.IsDir {
		row.OnDrop(func(data fileDrag, _ ui.Point) {
			if opts.onDropFile != nil {
				opts.onDropFile(data, full)
			}
		})
		row.OnFileDrop(func(paths []string) {
			if opts.onDropOS != nil {
				opts.onDropOS(paths, full)
			}
		})
	}
	row.Children(func() {
		ui.Row().Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Height(34), s.Padding(0),
			s.Gap(10), s.Align(s.Center), s.Justify(s.Start),
		)).Children(func() {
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
			if !entry.IsDir && opts.onDownload != nil {
				a.filesIconBtn("Download "+entry.Name, iui.DownloadIcon, true, func() { opts.onDownload(entry) })
			}
			if opts.onRename != nil {
				a.filesIconBtn("Rename "+entry.Name, iui.EditIcon, true, func() { opts.onRename(entry) })
			}
			if opts.onDelete != nil {
				a.filesIconBtn("Delete "+entry.Name, iui.DeleteIcon, true, func() { opts.onDelete(entry) })
			}
		})
	})
}

// filesSplitListing renders the second pane's rows.
func (a *App) filesSplitListing(st *filesState, pane *filesPane, srv model.Server, dir string) {
	entries := filesSortedEntries(st.splitEntries.Peek(), st.showHidden.Peek(), "",
		st.sortField.Peek(), st.sortAsc.Peek())
	if len(entries) == 0 {
		if dir == "" {
			a.filesEmptyPane("Nothing loaded yet", "Press Refresh to browse files on this server.")
		} else {
			a.filesEmptyPane("This folder is empty", "Drop files here or paste from the clipboard.")
		}
		return
	}
	cut := st.cutPaths(srv.ID)
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(2, 0))).Children(func() {
		for i := range entries {
			index := i
			entry := entries[i]
			full := filesEntryPath(dir, entry)
			a.filesListingRow(filesRowOptions{
				srv: srv, dir: dir, entries: entries, index: index, entry: entry,
				selected: st.splitSel, cut: cut,
				onSelect: func(ev ui.PointerEvent) {
					a.filesSplitSelect(dir, entries, index,
						ev.Mods&(ui.Cmd|ui.Ctrl) != 0, ev.Mods&ui.Shift != 0)
				},
				onOpen: func() {
					if entry.IsDir {
						a.filesLoadPaneDir(pane, dir, entry.Name)
						return
					}
					a.filesOpenFileWithMode(srv, full, entry.Name, false)
				},
				onMenu: func(menu *ui.Menu) {
					if !st.splitSel[full] {
						a.filesSplitSelect(dir, entries, index, false, false)
					}
					a.filesSplitEntryMenu(menu, pane, srv, entry)
				},
				drag: func() any {
					return a.filesDragPayload(srv, dir, entries, st.splitSel, entry)
				},
				onDropFile: func(data fileDrag, folder string) {
					a.fileDropInto(data, srv.ID, folder, false)
				},
				onDropOS: func(paths []string, folder string) {
					a.filesHandleFileDropInto(srv, folder, paths)
				},
				onDownload: func(e sshx.FileEntry) { a.filesPromptDownloadOn(srv, dir, e) },
				onRename:   func(e sshx.FileEntry) { a.filesPromptRenameTarget(srv, dir, e) },
				onDelete: func(e sshx.FileEntry) {
					a.filesDeleteEntriesConfirm([]fileClipboardEntry{filesClipboardEntryFor(srv, dir, e)})
				},
			})
		}
	})
}

// filesPrimaryEntryMenu builds the context menu for a primary pane row.
func (a *App) filesPrimaryEntryMenu(menu *ui.Menu, entry sshx.FileEntry) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if st == nil || !ok {
		return
	}
	dir := st.dir.Peek()
	entries := a.filesSelectedEntries()
	if len(entries) == 0 {
		entries = []fileClipboardEntry{filesClipboardEntryFor(srv, dir, entry)}
	}
	full := filesEntryPath(dir, entry)
	onlyThis := len(entries) == 1 && entries[0].Path == full
	if onlyThis && entry.IsDir {
		menu.Item("Open").OnClick(func() { a.filesEntryClicked(entry) })
	}
	if onlyThis && !entry.IsDir {
		menu.Item("Open").OnClick(func() { a.filesOpenFile(entry) })
		menu.Item("Open in external editor").OnClick(func() {
			a.filesOpenExternalEntry(srv, dir, entry)
		})
	}
	a.filesAppendEntryMenu(menu, srv, dir, entry, entries, a.filesPrimaryPane(), onlyThis,
		func() {
			if entry.IsDir {
				a.filesEntryClicked(entry)
			} else {
				a.filesOpenFile(entry)
			}
		})
}

// filesSplitEntryMenu builds the context menu for a second pane row.
func (a *App) filesSplitEntryMenu(menu *ui.Menu, pane *filesPane, srv model.Server, entry sshx.FileEntry) {
	st := a.fileManager
	if st == nil {
		return
	}
	dir := st.splitDir.Peek()
	entries := a.filesSplitSelectedEntries()
	if len(entries) == 0 {
		entries = []fileClipboardEntry{filesClipboardEntryFor(srv, dir, entry)}
	}
	full := filesEntryPath(dir, entry)
	onlyThis := len(entries) == 1 && entries[0].Path == full
	if onlyThis && entry.IsDir {
		menu.Item("Open").OnClick(func() { a.filesLoadPaneDir(pane, dir, entry.Name) })
	}
	if onlyThis && !entry.IsDir {
		menu.Item("Open").OnClick(func() { a.filesOpenFileWithMode(srv, full, entry.Name, false) })
		menu.Item("Open in external editor").OnClick(func() {
			a.filesOpenExternalEntry(srv, dir, entry)
		})
	}
	a.filesAppendEntryMenu(menu, srv, dir, entry, entries, pane, onlyThis,
		func() {
			if entry.IsDir {
				a.filesLoadPaneDir(pane, dir, entry.Name)
			} else {
				a.filesOpenFileWithMode(srv, full, entry.Name, false)
			}
		})
}

// filesAppendEntryMenu adds the shared entry actions to menu.
func (a *App) filesAppendEntryMenu(menu *ui.Menu, srv model.Server, dir string, entry sshx.FileEntry,
	entries []fileClipboardEntry, pane *filesPane, onlyThis bool, open func()) {
	st := a.fileManager
	if st == nil {
		return
	}
	downloadLabel := "Download to local"
	if len(entries) > 1 {
		downloadLabel = fmt.Sprintf("Download %d items", len(entries))
	}
	menu.Item(downloadLabel).OnClick(func() { a.filesDownloadEntries(entries) })
	menu.Separator()
	if onlyThis && !entry.IsDir && isSupportedArchiveName(entry.Name) {
		menu.Item("Extract here").OnClick(func() { a.filesExtractEntry(entries[0]) })
	}
	menu.Item("Archive as ZIP").OnClick(func() { a.fileArchiveEntries(entries, "zip") })
	menu.Item("Archive as tar.gz").OnClick(func() { a.fileArchiveEntries(entries, "targz") })
	menu.Separator()
	menu.Item("Copy").OnClick(func() { a.filesSetClipboardEntries(fileClipboardCopy, entries) })
	menu.Item("Cut").OnClick(func() { a.filesSetClipboardEntries(fileClipboardCut, entries) })
	pasteDisabled := st.clipboard == nil || len(st.clipboard.Entries) == 0
	menu.Item("Paste").Disabled(pasteDisabled).OnClick(func() { a.filePasteInto(pane) })
	if onlyThis {
		menu.Item("Rename").OnClick(func() {
			if pane != nil && pane.id != "main" {
				a.filesPromptRenameTarget(srv, dir, entry)
				return
			}
			a.filesPromptRename(entry)
		})
	}
	menu.Separator()
	deleteLabel := "Delete"
	if len(entries) > 1 {
		deleteLabel = fmt.Sprintf("Delete %d items", len(entries))
	}
	menu.Item(deleteLabel).Danger().OnClick(func() { a.filesDeleteEntriesConfirm(entries) })
	_ = open
}

// filesBackgroundMenu builds the pane background context menu.
func (a *App) filesBackgroundMenu(menu *ui.Menu, pane *filesPane, split bool) {
	st := a.fileManager
	if st == nil {
		return
	}
	dir := st.paneDir(pane)
	if !split {
		menu.Item("New folder").Disabled(dir == "").OnClick(a.filesPromptNewFolder)
		menu.Item("New file").Disabled(dir == "").OnClick(a.filesPromptNewFile)
	}
	pasteDisabled := st.clipboard == nil || len(st.clipboard.Entries) == 0
	menu.Item("Paste").Disabled(pasteDisabled || dir == "").OnClick(func() {
		a.filePasteInto(pane)
	})
	menu.Separator()
	if split {
		menu.Item("Select all").OnClick(a.filesSplitSelectAll)
		menu.Item("Clear selection").OnClick(a.filesSplitClearSelection)
		menu.Item("Refresh").OnClick(a.filesSplitRefresh)
		return
	}
	menu.Item("Select all").OnClick(a.filesSelectAll)
	menu.Item("Clear selection").OnClick(a.filesClearSelection)
	menu.Item("Refresh").OnClick(a.filesRefresh)
	menu.Item("Upload files…").OnClick(a.filesPromptUploadPicker)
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
			_ = st.selRev.Get()
			visible, hidden := a.filesVisibleEntries()
			label := fmt.Sprintf("%d items", len(visible))
			if hidden > 0 {
				if st.showHidden.Get() {
					label += fmt.Sprintf(" · %d hidden shown", hidden)
				} else {
					label += fmt.Sprintf(" · %d hidden", hidden)
				}
			}
			selected := a.filesSelectedEntries()
			if len(selected) > 0 {
				var total int64
				for _, e := range selected {
					if !e.IsDir {
						total += e.Size
					}
				}
				label += fmt.Sprintf(" · %d selected", len(selected))
				if total > 0 {
					label += " (" + formatFileSize(total) + ")"
				}
			}
			ui.Text(label).Style(
				s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
			)
		})
		ui.Dynamic(func() {
			_ = st.selRev.Get()
			right := "SFTP · UTF-8"
			if st.clipboard != nil && len(st.clipboard.Entries) > 0 {
				verb := "Copied"
				if st.clipboard.Mode == fileClipboardCut {
					verb = "Cut"
				}
				right = fmt.Sprintf("%s %d · paste here", verb, len(st.clipboard.Entries))
			}
			if st.splitServer.Peek() != "" && st.splitDir.Peek() != "" {
				right += " · second pane " + st.splitDir.Peek()
			}
			ui.Text(right).Style(
				s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.Outline),
				s.NoWrap(true), s.Overflow(s.Clip),
			)
		})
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
// workspace tab: slim toolbar with cloud status + remote path, the code
// editor (with find/replace, go-to-line, outline, zoom and wrap), previews
// for Markdown/CSV/SVG/image/binary files, and a thin status bar.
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
				kind := ed.viewKind()
				if fileEditorModeIsDual(kind) {
					// Code / Split / Preview modes, as Flutter's editor.
					editorSegmented(ed)
				}
				a.filesIconBtn("Find", iui.SearchIcon, true, func() {
					a.fileEditorToggleFind(ed, false)
				})
				a.filesIconBtn("Find and replace", iui.EditIcon, kind != fileViewBinary && kind != fileViewImage, func() {
					a.fileEditorToggleFind(ed, true)
				})
				a.filesIconBtn("Go to line", iui.SkipNextIcon, kind != fileViewBinary && kind != fileViewImage, func() {
					a.fileEditorGoToLine(ed)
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
				ui.Dynamic(func() {
					on := ed.wordWrap.Get()
					col := p.OnSurfaceVariant
					bg := s.Transparent
					if on {
						col = p.Primary
						bg = p.Primary.Alpha(0.12)
					}
					btn := ui.ButtonBase().Label("Toggle word wrap").Tooltip("Toggle word wrap").Style(s.Of(
						s.Width(28), s.Height(28), s.Radius(radiusSm), s.Background(bg),
						s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(p.ContainerHigh)),
					))
					btn.OnClick(func() { ed.wordWrap.Set(!ed.wordWrap.Peek()) })
					btn.Children(func() {
						iui.ArticleIcon.Element(16).Style(s.TextColor(col))
					})
				})
				a.filesIconBtn("Zoom in", iui.ZoomInIcon, true, func() { a.fileEditorZoomIn(ed) })
				a.filesIconBtn("Zoom out", iui.ZoomOutIcon, true, func() { a.fileEditorZoomOut(ed) })
				a.filesIconBtn("Reset zoom", iui.SearchOffIcon, true, func() { a.fileEditorZoomReset(ed) })
				ui.Dynamic(func() {
					kind := ed.viewKind()
					hasOutline := len(extractDocumentOutline(ed.content.Get(), ed.name)) > 0 &&
						kind != fileViewBinary && kind != fileViewImage
					if !hasOutline {
						return
					}
					on := ed.showOutline.Get()
					col := p.OnSurfaceVariant
					bg := s.Transparent
					if on {
						col = p.Primary
						bg = p.Primary.Alpha(0.12)
					}
					btn := ui.ButtonBase().Label("Toggle document outline").Tooltip("Toggle document outline").Style(s.Of(
						s.Width(28), s.Height(28), s.Radius(radiusSm), s.Background(bg),
						s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(p.ContainerHigh)),
					))
					btn.OnClick(func() { ed.showOutline.Set(!ed.showOutline.Peek()) })
					btn.Children(func() {
						iui.MenuBookIcon.Element(16).Style(s.TextColor(col))
					})
				})
				if kind == fileViewImage || kind == fileViewSVG {
					ui.Dynamic(func() {
						on := ed.previewZoom.Get() != 1
						col := p.OnSurfaceVariant
						bg := s.Transparent
						if on {
							col = p.Primary
							bg = p.Primary.Alpha(0.12)
						}
						btn := ui.ButtonBase().Label("Reset preview zoom").Tooltip("Reset preview zoom").Style(s.Of(
							s.Width(28), s.Height(28), s.Radius(radiusSm), s.Background(bg),
							s.Align(s.Center), s.Justify(s.Center),
							s.Hover(s.Background(p.ContainerHigh)),
						))
						btn.OnClick(func() { ed.previewZoom.Set(1) })
						btn.Children(func() {
							iui.ImageIcon.Element(16).Style(s.TextColor(col))
						})
					})
				}
				if kind := structuredKindForFileName(ed.name); kind != "" {
					a.filesIconBtn("Format document", iui.ToolsIcon, true, func() {
						a.fileEditorFormat(ed)
					})
					a.filesIconBtn("Check document", iui.CheckIcon, true, func() {
						a.fileEditorLint(ed)
					})
				}
				a.filesIconBtn("Open in external editor", iui.ExternalIcon, kind != fileViewBinary && kind != fileViewImage, func() {
					a.fileExternalOpen(ed)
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
		// Inline error note if load/save failed.
		ui.Dynamic(func() {
			if msg := ed.errorMsg.Get(); msg != "" {
				ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(8, 16))).Children(func() {
					iui.Note(iui.ToneDanger, msg)
				})
			}
		})
		// External editor mirror status and conflict actions.
		ui.Dynamic(func() {
			conflict := ed.externalConflict.Get()
			status := ed.externalStatus.Get()
			if conflict == "" && status == "" {
				return
			}
			ui.Box().Style(s.Of(s.Width(s.Fill), s.Padding(8, 16))).Children(func() {
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true))).Children(func() {
					if conflict != "" {
						iui.Note(iui.ToneDanger, conflict)
						iui.Button("Reload from external", iui.ButtonOptions{
							Kind: iui.KindNeutral, Size: iui.SizeSmall,
							OnClick: func() { a.fileExternalReload(ed) },
						})
						iui.Button("Keep my version", iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall,
							OnClick: func() { a.fileExternalKeepMine(ed) },
						})
						return
					}
					ui.Text("External editor · " + status).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
					))
					iui.Button("Stop external sync", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { a.fileExternalStop(ed) },
					})
				})
			})
		})
		// Editor canvas: the code editor, the preview, or both split.
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))).Children(func() {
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
				a.fileEditorCanvas(ed)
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
				meta := editorStatusMeta(ed) + fileEditorFindStatus(ed)
				ui.Text(meta).Style(
					s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.Outline),
				)
			})
		})
	})
}

// editorSegmented renders the code / split / preview mode switch for dual
// view files.
func editorSegmented(ed *fileEditor) {
	ui.Segmented(ed.viewSegment, "Code", "Split", "Preview")
}

// filesDialogs renders the file manager's More actions menu, name prompt and
// transfer dialogs. File editing now lives directly in workspace tabs.
func (a *App) filesDialogs() {
	st := a.fileManager
	if st == nil {
		return
	}
	appDialog(st.menuOpen, iui.DialogOptions{
		Title:     "File actions",
		MaxWidth:  420,
		MaxHeight: 680,
		OnClose:   func() { st.menuOpen.Set(false) },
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
			selected := a.filesSelectedEntries()
			hasSel := len(selected) > 0
			canPaste := st.clipboard != nil && len(st.clipboard.Entries) > 0
			favLabel := "Add to favorites"
			cur := st.dir.Peek()
			for _, fav := range st.favorites.Peek() {
				if fav == cur {
					favLabel = "Remove from favorites"
					break
				}
			}
			canExtract := len(selected) == 1 && !selected[0].IsDir &&
				isSupportedArchiveName(selected[0].Name)
			var extractEntry fileClipboardEntry
			if canExtract {
				extractEntry = selected[0]
			}
			iui.GroupedList([]iui.GroupedListItem{
				{Icon: iui.UploadIcon, Title: "Upload files…", OnClick: closeThen(a.filesPromptUploadPicker)},
				{Icon: iui.FolderIcon, Title: "Upload folder…", OnClick: closeThen(a.filesPromptUploadFolder)},
				{Icon: iui.AddIcon, Title: "New file", OnClick: closeThen(a.filesPromptNewFile)},
				{Icon: iui.FolderIcon, Title: "New folder", OnClick: closeThen(a.filesPromptNewFolder)},
				{Icon: iui.FilterIcon, Title: hiddenLabel, OnClick: closeThen(a.filesToggleHidden)},
				{Icon: iui.StarIcon, Title: favLabel, OnClick: closeThen(a.filesToggleFavorite)},
				{Icon: iui.BookmarkIcon, Title: "Favorites", OnClick: closeThen(func() {
					st.favOpen.Set(!st.favOpen.Peek())
				})},
			}, iui.GroupedListOptions{Title: "Files"})
			iui.GroupedList([]iui.GroupedListItem{
				{Icon: iui.ChecklistIcon, Title: "Select all", OnClick: closeThen(a.filesSelectAll)},
				{Icon: iui.CloseIcon, Title: "Clear selection", Disabled: !hasSel, OnClick: closeThen(a.filesClearSelection)},
				{Icon: iui.DownloadIcon, Title: "Download selected", Disabled: !hasSel, OnClick: closeThen(a.filesDownloadSelection)},
				{Icon: iui.FolderIcon, Title: "Archive as ZIP", Disabled: !hasSel, OnClick: closeThen(a.filesArchiveSelectionAsZip)},
				{Icon: iui.FolderIcon, Title: "Archive as tar.gz", Disabled: !hasSel, OnClick: closeThen(a.filesArchiveSelectionAsTarGz)},
				{Icon: iui.FolderIcon, Title: "Extract here", Disabled: !canExtract, OnClick: closeThen(func() {
					a.filesExtractEntry(extractEntry)
				})},
				{Icon: iui.DeleteIcon, Title: "Delete selected", Danger: true, Disabled: !hasSel, OnClick: closeThen(a.filesDeleteSelection)},
			}, iui.GroupedListOptions{Title: "Selection"})
			iui.GroupedList([]iui.GroupedListItem{
				{Icon: iui.CopyIcon, Title: "Copy", Disabled: !hasSel, OnClick: closeThen(func() {
					a.filesSetClipboard(fileClipboardCopy)
				})},
				{Icon: iui.EditIcon, Title: "Cut", Disabled: !hasSel, OnClick: closeThen(func() {
					a.filesSetClipboard(fileClipboardCut)
				})},
				{Icon: iui.AddIcon, Title: "Paste", Disabled: !canPaste, OnClick: closeThen(a.filesPasteInto)},
			}, iui.GroupedListOptions{Title: "Clipboard"})
			splitItems := make([]iui.GroupedListItem, 0, len(servers)+1)
			if st.splitServer.Peek() != "" {
				splitItems = append(splitItems, iui.GroupedListItem{
					Icon: iui.CloseIcon, Title: "Close second pane", OnClick: closeThen(a.filesCloseSplit),
				})
			}
			for _, srv := range servers {
				server := srv
				splitItems = append(splitItems, iui.GroupedListItem{
					Icon:  iui.DnsIcon,
					Title: "Open second pane on " + server.Name,
					OnClick: closeThen(func() {
						a.filesOpenSplit(server)
					}),
				})
			}
			if len(splitItems) > 0 {
				iui.GroupedList(splitItems, iui.GroupedListOptions{Title: "Second pane"})
			}
		})
	})
	appDialog(st.splitPickOpen, iui.DialogOptions{
		Title:    "Second server pane",
		MaxWidth: 400,
		OnClose:  func() { st.splitPickOpen.Set(false) },
	}, func() {
		servers := a.filesServers(a.servers.Peek())
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12))).Children(func() {
			if len(servers) == 0 {
				ui.Text("No SSH servers are available.").Style(s.FontSize(12.5), s.TextColor(iui.Dim))
				return
			}
			items := make([]iui.GroupedListItem, 0, len(servers))
			for _, srv := range servers {
				server := srv
				items = append(items, iui.GroupedListItem{
					Icon:  iui.DnsIcon,
					Title: "Open second pane on " + server.Name,
					OnClick: func() {
						st.splitPickOpen.Set(false)
						a.filesOpenSplit(server)
					},
				})
			}
			iui.GroupedList(items)
		})
	})
	appDialog(st.conflictOpen, iui.DialogOptions{
		Title:    "File already exists",
		MaxWidth: 440,
		OnClose: func() {
			a.filesAnswerConflict(fileConflictAnswer{conflictSkip, false})
		},
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.DynamicOn(st.conflictAskName.Get, func(name string) {
				ui.Text(fmt.Sprintf("\"%s\" already exists in the destination folder.", name)).Style(
					s.FontSize(13.5), s.TextColor(iui.BaseContent), s.LineHeight(1.5))
			})
			ui.Text("Choose how to continue with this item.").Style(
				s.FontSize(12), s.TextColor(iui.Dim))
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.PaddingTop(4))).Children(func() {
				iui.Button("Skip", iui.ButtonOptions{
					Kind: iui.KindQuiet, OnClick: a.filesConflictChoiceFromButton(conflictSkip),
				})
				iui.Button("Keep both", iui.ButtonOptions{
					Kind: iui.KindNeutral, OnClick: a.filesConflictChoiceFromButton(conflictKeepBoth),
				})
				iui.Button("Overwrite", iui.ButtonOptions{
					Kind: iui.KindPrimary, OnClick: a.filesConflictChoiceFromButton(conflictOverwrite),
				})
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
}
