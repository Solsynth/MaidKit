package app

import (
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

const (
	assetsTabConnections = "connections"
	assetsTabCredentials = "credentials"
	assetsTabSnippets    = "snippets"
)

// assetsTabSignal returns the selected Assets tab for one pane's content.
// The signal is runtime state keyed by the workspaceContent pointer so each
// Assets pane remembers its own tab; the chosen index is also mirrored into
// content.InitialTab so workspace snapshots restore the same tab.
func (a *App) assetsTabSignal(content *workspaceContent) *ui.Signal[string] {
	if a.assetsTabs == nil {
		a.assetsTabs = map[*workspaceContent]*ui.Signal[string]{}
	}
	if sig, ok := a.assetsTabs[content]; ok {
		return sig
	}
	initial := assetsTabConnections
	switch content.InitialTab {
	case 1:
		initial = assetsTabCredentials
	case 2:
		initial = assetsTabSnippets
	}
	sig := ui.NewSignal(initial)
	a.assetsTabs[content] = sig
	return sig
}

func assetsTabIndex(tab string) int {
	switch tab {
	case assetsTabCredentials:
		return 1
	case assetsTabSnippets:
		return 2
	default:
		return 0
	}
}

// assetsPage is the Assets workspace surface: saved connections, credentials
// and snippets under one tab bar, mirroring Flutter's AssetsPage.
func (a *App) assetsPage(content *workspaceContent) {
	sig := a.assetsTabSignal(content)
	ui.Watch(sig.Get, func(tab, _ string) {
		if content != nil {
			content.InitialTab = assetsTabIndex(tab)
		}
	})
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
	)).Children(func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.NoShrink(true), s.Justify(s.Center),
		)).Children(func() {
			ui.Column().Style(s.Of(
				s.Width(s.Fill), s.MaxWidth(1040), s.MinWidth(0),
				s.Padding(24, 24, 24, 0), s.Gap(12),
			)).Children(func() {
				iui.PageHeader(iui.PageHeaderOptions{
					Title:       "Assets",
					Eyebrow:     "RESOURCES",
					Description: "Saved connections, credentials and snippets you reuse across servers.",
				})
				iui.SegmentedTabs(sig, []iui.Tab{
					{Key: assetsTabConnections, Label: "Connections"},
					{Key: assetsTabCredentials, Label: "Credentials"},
					{Key: assetsTabSnippets, Label: "Snippets"},
				})
			})
		})
		ui.Box().Style(s.Of(
			s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0),
		)).Children(func() {
			ui.DynamicOn(sig.Get, func(tab string) {
				ui.Column().Style(s.Of(
					pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
					s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
				)).Children(func() {
					switch tab {
					case assetsTabCredentials:
						a.credentialsPage()
					case assetsTabSnippets:
						pageScroll(func() { a.snippetsSection(true) })
					default:
						pageScroll(func() { a.serverAssetsSection() })
					}
				})
			})
		})
	})
}
