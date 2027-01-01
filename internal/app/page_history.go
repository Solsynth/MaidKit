package app

import (
	"fmt"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/store"
	"maidkit/internal/vault"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) historyPage() {
	pageScroll(func() {
		iui.PageHeader(iui.PageHeaderOptions{
			Title:       "History",
			Eyebrow:     "ACTIVITY",
			Description: "Connections, commands typed in terminals, and every import or export this vault has recorded.",
			Actions: func() {
				ui.Dynamic(func() {
					switch a.historyTab.Get() {
					case "commands":
						if len(a.commands.Get()) > 0 {
							iui.Button("Clear commands", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.clearCommands})
						}
					case "imports":
						if len(a.imports.Get()) > 0 {
							iui.Button("Clear imports", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.clearImportHistory})
						}
					default:
						if len(a.history.Get()) > 0 {
							iui.Button("Clear activity", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.clearHistory})
						}
					}
				})
			},
		})
		iui.SegmentedTabs(a.historyTab, []iui.Tab{
			{Key: "activity", Label: "Activity"},
			{Key: "commands", Label: "Commands"},
			{Key: "imports", Label: "Imports"},
		})
		ui.DynamicOn(a.historyTab.Get, func(tab string) {
			ui.Column().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0), s.Y(-4)),
				s.Width(s.Fill), s.Gap(12),
			)).Children(func() {
				switch tab {
				case "commands":
					a.commandsList()
				case "imports":
					a.importsList()
				default:
					a.activityList()
				}
			})
		})
	})
}

func (a *App) activityList() {
	ui.Dynamic(func() {
		items := a.history.Get()
		if len(items) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.HistoryIcon,
				Title: "No activity yet",
				Body:  "Connections, imports, exports and vault changes appear here as you use MaidKit.",
			})
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.For(a.history, func(e model.HistoryEntry) int64 { return e.ID }, func(e model.HistoryEntry) {
				tone := iui.ToneSuccess
				glyph := iui.CheckCircleIcon
				if !e.Success {
					tone = iui.ToneDanger
					glyph = iui.ErrorIcon
				}
				iui.ConsolePanel(iui.PanelOptions{
					Title: e.Title,
					Note:  humanTime(e.CreatedAt),
					Icon:  glyph,
					Tone:  tone,
				}, func() {
					ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
						iui.Chip(string(e.Kind))
						if e.ServerName != "" {
							iui.Chip(e.ServerName)
						}
					})
					if e.Detail != "" {
						ui.Text(e.Detail).Style(
							s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim),
							s.LineHeight(1.5), s.MarginTop(6),
						)
					}
				})
			})
		})
	})
}

func (a *App) commandsList() {
	ui.Dynamic(func() {
		items := a.commands.Get()
		if len(items) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.CodeIcon,
				Title: "No commands recorded",
				Body:  "Commands submitted with Enter in a terminal are kept here (passwords are never recorded).",
			})
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.For(a.commands, func(c store.CommandEntry) int64 { return c.ID }, func(c store.CommandEntry) {
				row := ui.Row().Style(s.Of(
					listRowMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
					s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Padding(10, 12),
					s.Radius(iui.RadiusMark), s.Background(iui.Raised),
					s.BorderWidth(1), s.BorderColor(iui.LineSoft),
					s.Hover(s.Background(iui.RaisedHover)),
				))
				row.Children(func() {
					ui.Text(c.Command).Style(
						iui.MonoStyle, s.FontSize(12.5), s.TextColor(iui.BaseContent),
						s.Grow(1), s.MinWidth(0), s.NoWrap(true), s.Overflow(s.Clip),
					)
					ui.Text(humanTime(c.CreatedAt)).Style(
						s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.NoShrink(true),
					)
					iui.CopyButton(c.Command)
				})
			})
		})
	})
}

func (a *App) importsList() {
	ui.Dynamic(func() {
		items := a.imports.Get()
		if len(items) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.UploadIcon,
				Title: "No imports recorded",
				Body:  "Importing a vault, a backup or a connection list records what was brought into this vault.",
			})
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.For(a.imports, func(r vault.ImportRecord) int64 { return r.ID }, func(r vault.ImportRecord) {
				iui.ConsolePanel(iui.PanelOptions{
					Title: r.Source,
					Note:  humanTime(r.CreatedAt),
					Icon:  iui.UploadIcon,
					Tone:  iui.ToneInfo,
				}, func() {
					ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
						iui.Chip(r.Format)
						if r.ImportedServers > 0 {
							iui.Chip(fmt.Sprintf("%d server%s", r.ImportedServers, plural(r.ImportedServers)))
						}
						if r.ImportedCredential > 0 {
							iui.Chip(fmt.Sprintf("%d credential%s", r.ImportedCredential, plural(r.ImportedCredential)))
						}
					})
					if strings.TrimSpace(r.Summary) != "" {
						ui.Text(r.Summary).Style(
							s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.MarginTop(6),
						)
					}
				})
			})
		})
	})
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
