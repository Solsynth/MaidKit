package app

import (
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// snippetQuickPickSnippets lists the snippets the in-terminal quick pick
// offers: the user's saved scripts minus the ones excluded from terminal
// autocomplete. The snippets library and agent still see all of them.
func (a *App) snippetQuickPickSnippets() []model.Snippet {
	var out []model.Snippet
	for _, snippet := range a.snippets.Peek() {
		if snippet.ExcludedFromAutocomplete || strings.TrimSpace(snippet.Script) == "" {
			continue
		}
		out = append(out, snippet)
	}
	return out
}

// snippetSnippetsMenu opens the in-terminal snippet picker as a menu on the
// given element: one item per available snippet, with a danger tint for
// scripts flagged dangerous, and a disabled row when there are none.
func (a *App) snippetSnippetsMenu(m *ui.Menu, sess *session) {
	m.Item("Run snippet").Disabled(true)
	snippets := a.snippetQuickPickSnippets()
	if len(snippets) == 0 {
		m.Item("No snippets available").Disabled(true)
		return
	}
	for _, snippet := range snippets {
		s := snippet
		label := s.Name
		preview := strings.ReplaceAll(strings.TrimSpace(s.Script), "\n", " ")
		if len(preview) > 64 {
			preview = preview[:64] + "…"
		}
		item := m.Item(label).Subtitle(preview)
		if s.Dangerous {
			item.Danger()
			item.Tooltip("Dangerous snippet")
		}
		item.OnClick(func() { a.runSnippetInSession(sess, s) })
	}
}

// runSnippetInSession sends a snippet to a live session, matching Flutter's
// executeSnippet: the script is passed as one quoted argument to the current
// shell so every line stays in the shell parser instead of later lines
// becoming stdin for the first command. Dangerous snippets are confirmed
// first.
func (a *App) runSnippetInSession(sess *session, snippet model.Snippet) {
	if sess == nil || sess.term == nil {
		return
	}
	script := strings.ReplaceAll(snippet.Script, "\r\n", "\n")
	script = strings.ReplaceAll(script, "\r", "\n")
	script = strings.TrimRight(script, "\n \t")
	if strings.TrimSpace(script) == "" {
		return
	}
	run := func() {
		quoted := "'" + strings.ReplaceAll(script, "'", `'\''`) + "'"
		sess.term.Send([]byte("eval " + quoted + "\n"))
	}
	if snippet.Dangerous {
		a.openConfirm(
			"Run dangerous snippet?",
			"\""+snippet.Name+"\" can change or destroy data on the server. Run it as written?",
			"Run snippet", iui.ToneDanger, func() {
				a.confirmOpen.Set(false)
				run()
			},
		)
		return
	}
	run()
}

// snippetQuickPickButton is the terminal pane header action that opens the
// in-terminal snippet picker.
func (a *App) snippetQuickPickButton(sess *session) {
	p := a.colors
	btn := ui.ButtonBase().Label("Run snippet").Tooltip("Run snippet").Style(s.Of(
		s.Width(24), s.Height(24), s.Padding(0), s.NoShrink(true),
		s.Radius(iui.RadiusControl), s.Background(s.Transparent),
		s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(p.ContainerHigh)),
		s.Pressed(s.Background(p.ContainerHighest)),
	))
	btn.Menu(func(m *ui.Menu) { a.snippetSnippetsMenu(m, sess) })
	btn.Children(func() {
		iui.CodeIcon.Element(15).Style(s.TextColor(p.OnSurfaceVariant))
	})
}
