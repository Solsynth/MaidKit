package app

import (
	"fmt"
	"strings"
	"sync"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// snippetRunDialogState holds one open "run snippet" server picker.
type snippetRunDialogState struct {
	open       *ui.Signal[bool]
	snippet    *ui.Signal[*model.Snippet]
	candidates *ui.Signal[[]model.Server]
	toggles    map[int64]*ui.Signal[bool]
}

var snippetRunDialogStates sync.Map // *App -> *snippetRunDialogState

func (a *App) snippetRunDialog() *snippetRunDialogState {
	if existing, ok := snippetRunDialogStates.Load(a); ok {
		return existing.(*snippetRunDialogState)
	}
	st := &snippetRunDialogState{
		open:       ui.NewSignal(false),
		snippet:    ui.NewSignal[*model.Snippet](nil),
		candidates: ui.NewSignalFunc[[]model.Server](nil, nil),
		toggles:    map[int64]*ui.Signal[bool]{},
	}
	actual, _ := snippetRunDialogStates.LoadOrStore(a, st)
	return actual.(*snippetRunDialogState)
}

// openSnippetRunDialog opens the connected-server picker for snippet.
func (a *App) openSnippetRunDialog(snippet model.Snippet) {
	st := a.snippetRunDialog()
	copySnippet := snippet
	candidates := a.connectedServersForSnippets()
	remembered := map[int64]bool{}
	for _, id := range snippet.LastServerIDs {
		remembered[id] = true
	}
	useRemembered := len(remembered) > 0
	toggles := map[int64]*ui.Signal[bool]{}
	for _, srv := range candidates {
		checked := !useRemembered || remembered[srv.ID]
		toggles[srv.ID] = ui.NewSignal(checked)
	}
	st.toggles = toggles
	st.snippet.Set(&copySnippet)
	st.candidates.Set(candidates)
	st.open.Set(true)
}

func (st *snippetRunDialogState) close() {
	st.open.Set(false)
	st.snippet.Set(nil)
	st.candidates.Set(nil)
}

func (st *snippetRunDialogState) selectedServers() []model.Server {
	var out []model.Server
	for _, srv := range st.candidates.Peek() {
		if toggle := st.toggles[srv.ID]; toggle != nil && toggle.Peek() {
			out = append(out, srv)
		}
	}
	return out
}

// snippetRunDialog renders the server picker for running a snippet.
func (a *App) snippetRunDialogView() {
	st := a.snippetRunDialog()
	appDialog(st.open, iui.DialogOptions{
		Title:     "Run snippet",
		MaxWidth:  520,
		MaxHeight: 640,
		OnClose:   func() { st.close() },
	}, func() {
		ui.Dynamic(func() {
			snippet := st.snippet.Get()
			if snippet == nil {
				return
			}
			candidates := st.candidates.Get()
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Text("\""+snippet.Name+"\"").Style(
					s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
				)
				ui.Text("Choose the connected servers to run this snippet on. Output and exit status are captured below the snippet list.").Style(
					s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.LineHeight(1.45),
				)
				if len(candidates) == 0 {
					iui.Note(iui.ToneNeutral, "No connected servers. Connect an SSH server first.")
				} else {
					ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
						for _, srv := range candidates {
							toggle := st.toggles[srv.ID]
							if toggle == nil {
								continue
							}
							row := ui.Row().Style(s.Of(
								s.Width(s.Fill), s.Align(s.Center), s.Gap(10),
								s.Padding(8, 10), s.Radius(iui.RadiusControl), s.Background(iui.Base100),
							))
							row.Children(func() {
								ui.Checkbox(toggle, srv.Name)
								ui.Text(srv.AddressLabel(false)).Style(
									s.FontSize(11.5), s.TextColor(iui.Faint), s.Grow(1),
									s.NoWrap(true), s.Overflow(s.Clip),
								)
							})
						}
					})
				}
				ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, OnClick: func() { st.close() },
					})
					ui.Dynamic(func() {
						count := 0
						for _, toggle := range st.toggles {
							if toggle.Get() {
								count++
							}
						}
						label := "Run"
						if count > 0 {
							label = fmt.Sprintf("Run on %d server(s)", count)
						}
						iui.ButtonPrimary(label, iui.ButtonOptions{
							Disabled: count == 0,
							OnClick: func() {
								selected := st.selectedServers()
								if len(selected) == 0 {
									return
								}
								st.close()
								a.confirmAndRunSnippet(*snippet, selected)
							},
						})
					})
				})
			})
		})
	})
}

// confirmAndRunSnippet asks twice for dangerous snippets, then runs the
// snippet on the selected connected servers.
func (a *App) confirmAndRunSnippet(snippet model.Snippet, selected []model.Server) {
	if len(selected) == 0 {
		return
	}
	if snippet.Dangerous {
		a.openConfirm(
			"Run dangerous snippet?",
			fmt.Sprintf("\"%s\" is marked dangerous and will run on %s. This can make irreversible changes.", snippet.Name, formatCount(len(selected), "server")),
			"Continue", iui.ToneDanger, func() {
				a.openConfirm(
					"Confirm dangerous snippet again",
					fmt.Sprintf("\"%s\" will run exactly as saved on %d connected server(s). Run it now?", snippet.Name, len(selected)),
					"Run snippet", iui.ToneDanger, func() {
						a.confirmOpen.Set(false)
						a.executeSnippetRun(snippet, selected)
					},
				)
			},
		)
		return
	}
	a.executeSnippetRun(snippet, selected)
}

// executeSnippetRun remembers the server choice and launches the runs.
func (a *App) executeSnippetRun(snippet model.Snippet, selected []model.Server) {
	ids := make([]int64, 0, len(selected))
	for _, srv := range selected {
		ids = append(ids, srv.ID)
	}
	if a.store != nil {
		if err := a.store.RememberSnippetServers(a.ctx, snippet.ID, ids); err != nil {
			a.notify(iui.ToneWarning, "Could not remember the selected servers: "+err.Error())
		} else {
			a.refreshData()
		}
	}
	a.startSnippetRun(snippet, selected)
	a.notify(iui.ToneInfo, fmt.Sprintf("Running \"%s\" on %s", snippet.Name, formatCount(len(selected), "server")))
}

// snippetRunsPanel renders the captured output and exit status of recent runs.
func (a *App) snippetRunsPanel() {
	p := a.colors
	store := a.snippetRuns()
	ui.Show(func() bool { return len(store.runs.Get()) > 0 }, func() {
		ui.Dynamic(func() {
			runs := store.runs.Get()
			ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(12), s.Gap(10),
				s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
			)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("Snippet runs").Style(
						s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent), s.Grow(1),
					)
					iui.Button("Clear runs", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { store.clear() },
					})
				})
				for _, run := range runs {
					r := run
					row := ui.Column().Style(s.Of(
						s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
						s.Radius(iui.RadiusControl), s.Background(iui.Base100),
					))
					row.Children(func() {
						head := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true))
						head.Children(func() {
							ui.Text(r.SnippetName).Style(
								s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
							)
							ui.Text("on "+r.ServerName).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
							a.snippetRunStatusChip(r)
							iui.CopyButton(r.Output, iui.CopyOptions{Label: "Copy output of " + r.SnippetName})
						})
						if r.Error != "" {
							ui.Text(r.Error).Style(s.FontSize(11.5), s.TextColor(p.Error))
						}
						if strings.TrimSpace(r.Output) != "" {
							out := r.Output
							if runes := []rune(out); len(runes) > 4000 {
								out = string(runes[:4000]) + "\n… output truncated"
							}
							box := ui.Box().Style(s.Of(
								s.Width(s.Fill), s.Padding(8, 10), s.Radius(iui.RadiusControl),
								s.Background(iui.CardBg),
							))
							box.Children(func() {
								ui.Text(strings.TrimRight(out, "\n")).Style(s.Of(
									iui.MonoStyle, s.FontSize(11), s.TextColor(iui.BaseContent),
									s.LineHeight(1.5), s.Wrap(true),
								))
							})
						} else if r.Status != "running" {
							ui.Text("No output.").Style(s.FontSize(11), s.TextColor(iui.Faint))
						}
					})
				}
			})
		})
	})
}

func (a *App) snippetRunStatusChip(r snippetRunRecord) {
	p := a.colors
	label := "Running…"
	color := p.OnSurfaceVariant
	switch r.Status {
	case "succeeded":
		label = "Exit 0"
		color = p.Primary
	case "failed":
		if r.ExitCode > 0 {
			label = fmt.Sprintf("Exit %d", r.ExitCode)
		} else {
			label = "Failed"
		}
		color = p.Error
	}
	ui.Text(label).Style(s.Of(
		s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(color),
		s.Padding(2, 6), s.Radius(iui.RadiusCapsule), s.NoShrink(true),
	))
}
