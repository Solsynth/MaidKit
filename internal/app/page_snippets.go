package app

import (
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// snippetForm holds the editable fields of the snippet dialog.
type snippetForm struct {
	id        int64
	name      *ui.Signal[string]
	script    *ui.Signal[string]
	tags      *ui.Signal[string]
	dangerous *ui.Signal[bool]
	excluded  *ui.Signal[bool]
	errorMsg  *ui.Signal[string]
}

func newSnippetForm(snippet *model.Snippet) *snippetForm {
	form := &snippetForm{
		name:      ui.NewSignal(""),
		script:    ui.NewSignal(""),
		tags:      ui.NewSignal(""),
		dangerous: ui.NewSignal(false),
		excluded:  ui.NewSignal(false),
		errorMsg:  ui.NewSignal(""),
	}
	if snippet != nil {
		form.id = snippet.ID
		form.name.Set(snippet.Name)
		form.script.Set(snippet.Script)
		form.tags.Set(strings.Join(snippet.Tags, ", "))
		form.dangerous.Set(snippet.Dangerous)
		form.excluded.Set(snippet.ExcludedFromAutocomplete)
	}
	return form
}

func (a *App) snippetsPage() {
	pageScroll(func() {
		iui.PageHeader(iui.PageHeaderOptions{
			Title:       "Snippets",
			Eyebrow:     "LIBRARY",
			Description: "Reusable shell scripts saved in the vault. The agent can run them and add new ones, and enabled snippets are listed to it by id.",
			Actions: func() {
				iui.ButtonPrimary("Add snippet", iui.ButtonOptions{OnClick: func() { a.openSnippetEditor(nil) }})
			},
		})
		a.snippetsSection(false)
	})
}

// snippetsSection is the reusable snippets list, run surface and run dialog,
// mountable inside an Assets workspace when showCreate is true.
func (a *App) snippetsSection(showCreate bool) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Dynamic(func() {
			items := a.snippets.Get()
			if len(items) == 0 {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.CodeIcon,
					Title: "No snippets yet",
					Body:  "Save a script you run often so both you and the agent can reuse it.",
					Action: func() {
						iui.ButtonPrimary("Add snippet", iui.ButtonOptions{OnClick: func() { a.openSnippetEditor(nil) }})
					},
				})
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				if showCreate {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
						iui.ButtonPrimary("Add snippet", iui.ButtonOptions{OnClick: func() { a.openSnippetEditor(nil) }})
					})
				}
				ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(4), s.Gap(2),
					s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
				)).Children(func() {
					ui.For(a.snippets, func(snippet model.Snippet) int64 { return snippet.ID }, func(snippet model.Snippet) {
						sk := snippet
						row := ui.Row().Style(s.Of(
							pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
							s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
							s.Radius(iui.RadiusControl), s.Background(iui.Base100),
						))
						row.Children(func() {
							iui.CodeIcon.Element(18).Style(s.TextColor(iui.Faint), s.NoShrink(true))
							col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4))
							col.Children(func() {
								head := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true))
								head.Children(func() {
									ui.Text(sk.Name).Style(
										s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
									)
									if sk.Dangerous {
										iui.Chip("dangerous")
									}
									if sk.ExcludedFromAutocomplete {
										iui.Chip("not auto-completed")
									}
									for _, tag := range sk.Tags {
										iui.Chip(tag)
									}
								})
								script := strings.TrimSpace(sk.Script)
								if runes := []rune(script); len(runes) > 280 {
									script = string(runes[:280]) + "…"
								}
								ui.Text(script).Style(
									iui.MonoStyle, s.FontSize(11.5), s.TextColor(iui.Dim),
									s.LineHeight(1.5), s.MaxLines(3), s.Overflow(s.Clip),
								)
							})
							iui.IconButton("Run snippet "+sk.Name, iui.PlayArrowIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { a.openSnippetRunDialog(sk) },
							})
							iui.CopyButton(sk.Script)
							iui.IconButton("Edit snippet "+sk.Name, iui.EditIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { a.openSnippetEditor(&sk) },
							})
							iui.IconButton("Delete snippet "+sk.Name, iui.DeleteIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { a.deleteSnippet(sk) },
							})
						})
					})
				})
				a.snippetRunsPanel()
			})
		})
		a.snippetRunDialogView()
	})
}

func (a *App) openSnippetEditor(snippet *model.Snippet) {
	a.snippetForm.Set(newSnippetForm(snippet))
	a.snippetFormOpen.Set(true)
}

func (a *App) snippetDialog() {
	appDialog(a.snippetFormOpen, iui.DialogOptions{
		Title: "Snippet", MaxWidth: 620, MaxHeight: 720,
		OnClose: func() {
			a.snippetFormOpen.Set(false)
			a.snippetForm.Set(nil)
		},
	}, func() {
		ui.DynamicOn(a.snippetForm.Get, func(form *snippetForm) {
			if form == nil {
				return
			}
			heading := "New snippet"
			if form.id != 0 {
				heading = "Edit snippet"
			}
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Text(heading).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
				iui.TextField(form.name, iui.FieldOptions{Label: "Name", Placeholder: "Check disk usage"}).Style(s.Width(s.Fill))
				iui.TextArea(form.script, iui.FieldOptions{
					Label: "Script (POSIX shell)", Placeholder: "df -h",
				}).Style(s.Of(s.Width(s.Fill), s.MinHeight(180)))
				iui.TextField(form.tags, iui.FieldOptions{Label: "Tags", Placeholder: "ops, disk"}).Style(s.Width(s.Fill))
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
					iui.Chip("Dangerous")
					danger := ui.Switch(form.dangerous, "")
					danger.Label("Require confirmation")
					ui.Box().Style(s.Width(12))
					iui.Chip("Exclude from autocomplete")
					exclude := ui.Switch(form.excluded, "")
					exclude.Label("Exclude from terminal autocomplete")
				})
				ui.DynamicOn(form.errorMsg.Get, func(message string) {
					if message != "" {
						iui.Note(iui.ToneDanger, message)
					}
				})
				dialogActions("Cancel", func() {
					a.snippetFormOpen.Set(false)
					a.snippetForm.Set(nil)
				}, "Save snippet", iui.ToneNeutral, a.saveSnippet, nil)
			})
		})
	})
}

func parseTags(raw string) []string {
	var tags []string
	for _, part := range strings.Split(raw, ",") {
		if tag := strings.TrimSpace(part); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

func (a *App) saveSnippet() {
	form := a.snippetForm.Peek()
	if form == nil {
		return
	}
	form.errorMsg.Set("")
	snippet := model.Snippet{
		ID:                       form.id,
		Name:                     strings.TrimSpace(form.name.Peek()),
		Script:                   form.script.Peek(),
		Tags:                     parseTags(form.tags.Peek()),
		Dangerous:                form.dangerous.Peek(),
		ExcludedFromAutocomplete: form.excluded.Peek(),
	}
	var err error
	var saved model.Snippet
	if form.id == 0 {
		saved, err = a.store.CreateSnippet(a.ctx, snippet)
	} else {
		saved, err = a.store.UpdateSnippet(a.ctx, snippet)
	}
	if err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	a.snippetFormOpen.Set(false)
	a.snippetForm.Set(nil)
	a.refreshData()
	a.notify(iui.ToneSuccess, "Saved snippet \""+saved.Name+"\"")
}

func (a *App) deleteSnippet(snippet model.Snippet) {
	target := snippet
	a.openConfirm("Delete snippet?", "\""+target.Name+"\" will no longer be available in the library or to the agent.", "Delete snippet", iui.ToneDanger, func() {
		if err := a.store.DeleteSnippet(a.ctx, target.ID); err != nil {
			a.notify(iui.ToneDanger, friendlyError(err))
			return
		}
		a.confirmOpen.Set(false)
		a.refreshData()
		a.notify(iui.ToneSuccess, "Snippet \""+target.Name+"\" deleted")
	})
}
