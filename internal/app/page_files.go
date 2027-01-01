package app

import (
	"fmt"
	"strconv"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// filesPage is the File manager workspace tab: server picker, path bar,
// directory listing and file actions over SFTP.
func (a *App) filesPage() {
	st := a.fileManager
	if st == nil {
		return
	}
	pageScroll(func() {
		iui.PageHeader(iui.PageHeaderOptions{
			Title:       "File manager",
			Eyebrow:     "FILES",
			Description: "Browse and edit files on your servers over SFTP. Folders open in place, files open in the text editor, and edits save back to the server.",
			Actions: func() {
				iui.Button("Upload", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.filesPromptUpload})
				iui.Button("New file", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.filesPromptNewFile})
				iui.Button("New folder", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.filesPromptNewFolder})
			},
		})
		ui.Dynamic(func() {
			servers := a.filesServers(a.servers.Get())
			if len(servers) == 0 {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.FolderIcon,
					Title: "No SSH servers yet",
					Body:  "Add an SSH server on the dashboard to browse its files here.",
					Action: func() {
						iui.ButtonPrimary("Add server", iui.ButtonOptions{OnClick: func() { a.openServerEditor(nil) }})
					},
				})
				return
			}
			a.filesToolbar(st, servers)
			ui.Dynamic(func() {
				if msg := st.errorMsg.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
			ui.Dynamic(func() {
				if !st.loading.Get() {
					return
				}
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					a.filesSpinner(16)
					ui.Text("Loading…").Style(s.FontSize(12.5), s.TextColor(iui.Faint))
				})
			})
			ui.Show(func() bool { return !st.loading.Get() }, func() {
				a.filesListing(st)
			})
		})
	})
}

func (a *App) filesSpinner(size float32) {
	box := ui.Box().Style(s.Width(size), s.Height(size))
	box.Children(func() { iui.OutlineSpinner() })
}

func (a *App) filesToolbar(st *filesState, servers []model.Server) {
	ids := make([]string, len(servers))
	names := make(map[string]string, len(servers))
	for i, srv := range servers {
		id := strconv.FormatInt(srv.ID, 10)
		ids[i] = id
		names[id] = srv.Name
	}
	nav := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.MinWidth(0))
	nav.Children(func() {
		ui.Column().Style(s.Width(190), s.NoShrink(true)).Children(func() {
			sel := iui.SelectNamed(st.serverSel, ids, func(id string) string { return names[id] },
				iui.SelectOptions{Label: "Server"})
			sel.OnChange(a.filesServerChanged)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			field := iui.TextField(st.path, iui.FieldOptions{Label: "Path", Placeholder: "/home/user"})
			field.Input.OnSubmit(a.filesGo)
		})
		iui.Button("Go", iui.ButtonOptions{Kind: iui.KindPrimary, OnClick: a.filesGo})
		iui.Button("Up", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.filesUp})
		iui.Button("Refresh", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.filesRefresh})
	})
	ui.Dynamic(func() {
		dir := st.dir.Get()
		if dir == "" {
			return
		}
		ui.Text(dir).Style(
			s.FontSize(11.5), s.TextColor(iui.Faint), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
		)
	})
}

func (a *App) filesListing(st *filesState) {
	ui.Dynamic(func() {
		entries := st.entries.Get()
		dir := st.dir.Get()
		if len(entries) == 0 {
			title := "This folder is empty"
			body := "Use New file or New folder to add something here."
			if dir == "" {
				title = "Nothing loaded yet"
				body = "Pick a server, then press Refresh to browse its files."
			}
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.FolderIcon,
				Title: title,
				Body:  body,
			})
			return
		}
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Padding(4), s.Gap(2),
			s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
		)).Children(func() {
			ui.For(st.entries, func(e sshx.FileEntry) string { return e.Name }, func(e sshx.FileEntry) {
				entry := e
				row := ui.Row().Style(s.Of(
					pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
					s.Width(s.Fill), s.Padding(6, 10), s.Gap(10), s.Align(s.Center),
					s.Radius(iui.RadiusControl), s.Background(iui.Base100),
				))
				row.Children(func() {
					icon := iui.DescriptionIcon
					iconColor := iui.Faint
					if entry.IsDir {
						icon = iui.FolderIcon
						iconColor = iui.Primary
					}
					icon.Element(17).Style(s.TextColor(iconColor), s.NoShrink(true))
					nameBtn := ui.ButtonBase().Label(entry.Name).Style(s.Of(
						s.Grow(1), s.MinWidth(0), s.Padding(6, 8), s.Gap(6),
						s.Align(s.Center), s.Justify(s.Start),
						s.Radius(iui.RadiusMark), s.Background(s.Transparent),
						s.Hover(s.Background(iui.CardBg)),
					))
					nameBtn.OnClick(func() { a.filesEntryClicked(entry) })
					nameBtn.Children(func() {
						ui.Text(entry.Name).Style(
							s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
							s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						)
					})
					if entry.IsSymlink {
						iui.Chip("link")
					}
					sizeText := "—"
					if !entry.IsDir {
						sizeText = formatFileSize(entry.Size)
					}
					ui.Text(sizeText).Style(
						s.Width(80), s.FontSize(11.5), s.TextColor(iui.Faint), s.NoShrink(true),
					)
					ui.Text(formatFileModified(entry.Modified)).Style(
						s.Width(140), s.FontSize(11.5), s.TextColor(iui.Faint), s.NoShrink(true),
					)
					if !entry.IsDir {
						iui.IconButton("Download "+entry.Name, iui.DownloadIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { a.filesPromptDownload(entry) },
						})
					}
					iui.IconButton("Rename "+entry.Name, iui.EditIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { a.filesPromptRename(entry) },
					})
					iui.IconButton("Delete "+entry.Name, iui.DeleteIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { a.filesDelete(entry) },
					})
				})
			})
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

func formatFileModified(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return humanTime(t)
}

// filesDialogs renders the file editor and name prompt dialogs. They are
// mounted in the window view so they open over any workspace tab.
func (a *App) filesDialogs() {
	st := a.fileManager
	if st == nil {
		return
	}
	iui.Dialog(st.editorOpen, iui.DialogOptions{
		Title:     "File editor",
		MaxWidth:  760,
		MaxHeight: 720,
		OnClose:   a.filesCloseEditor,
	}, func() {
		ui.DynamicOn(st.editor.Get, func(ed *fileEditor) {
			if ed == nil {
				return
			}
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(ed.name).Style(
						s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent), s.NoShrink(true),
					)
					ui.Text(ed.path).Style(
						s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(iui.Faint),
						s.NoWrap(true), s.Overflow(s.Clip),
					)
				})
				ui.Dynamic(func() {
					if ed.loading.Get() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							a.filesSpinner(16)
							ui.Text("Loading file…").Style(s.FontSize(12.5), s.TextColor(iui.Faint))
						})
						return
					}
					iui.TextArea(ed.content, iui.FieldOptions{
						Label: "Content", Placeholder: "File content",
					}).Style(s.Of(s.Width(s.Fill), s.MinHeight(320)))
					if msg := ed.errorMsg.Get(); msg != "" {
						iui.Note(iui.ToneDanger, msg)
					}
				})
				ui.Dynamic(func() {
					if ed.saving.Get() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							a.filesSpinner(14)
							ui.Text("Saving…").Style(s.FontSize(12), s.TextColor(iui.Faint))
						})
					}
					busy := ed.loading.Get() || ed.saving.Get()
					dialogActions("Cancel", a.filesCloseEditor, "Save file", iui.TonePrimary, a.filesSaveEditor, func() bool { return busy })
				})
			})
		})
	})
	iui.Dialog(st.promptOpen, iui.DialogOptions{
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
