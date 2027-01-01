package app

import (
	"fmt"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/plugins/terminal"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) terminalPage() {
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0),
		s.Padding(12), s.Gap(10),
	)).Children(func() {
		a.terminalTabBar()
		box := ui.Column().Style(s.Of(
			s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0),
			s.Radius(iui.RadiusCard), s.Overflow(s.Clip),
			s.Background(iui.Raised), s.BorderWidth(1), s.BorderColor(iui.LineSoft),
		))
		box.Children(func() {
			ui.DynamicOn(a.activeSession.Get, func(id string) {
				sess := a.sessionByID(id)
				if sess == nil {
					a.terminalEmptyState()
					return
				}
				a.sessionPane(sess)
			})
		})
	})
}

func (a *App) terminalTabBar() {
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true),
		s.Padding(6, 8), s.Background(iui.Raised), s.Radius(iui.RadiusCard),
		s.BorderWidth(1), s.BorderColor(iui.LineSoft),
	))
	row.Children(func() {
		ui.For(a.sessions, func(sess *session) string { return sess.ID }, func(sess *session) {
			tab := ui.Row().Style(s.Of(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
				s.Padding(8, 4), s.MinHeight(30), s.Radius(iui.RadiusMark),
				s.Dynamic(func() s.Attr {
					if a.activeSession.Get() == sess.ID {
						return s.Of(s.Background(iui.Tint), s.TextColor(iui.BaseContent))
					}
					return s.Of(s.Background(iui.Raised), s.TextColor(iui.Dim), s.Hover(s.Background(iui.RaisedHover)))
				}),
			))
			tab.Children(func() {
				label := ui.ButtonBase().Label(sess.title).Style(s.Of(
					s.Padding(6, 4), s.Gap(6), s.Align(s.Center), s.Radius(iui.RadiusMark),
					s.Font(iui.FontSans), s.FontSize(12.5), s.TextColor(iui.BaseContent),
					s.MaxWidth(220),
				))
				label.OnClick(func() { a.activeSession.Set(sess.ID) })
				label.Children(func() {
					ui.Dynamic(func() {
						color := iui.Success
						switch sess.status.Get() {
						case "connecting":
							color = iui.Warning
						case "failed":
							color = iui.Error
						case "closed":
							color = iui.Faint
						}
						ui.Box().Style(s.Of(s.Width(7), s.Height(7), s.Radius(4), s.Background(color)))
					})
					ui.Text(sess.title).Style(s.NoWrap(true), s.Overflow(s.Clip))
				})
				iui.IconButton("Close "+sess.title.Peek(), iui.CloseIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.closeSession(sess.ID) },
				})
			})
		})
		ui.Dynamic(func() {
			if len(a.sessions.Get()) == 0 {
				ui.Text("No open terminals").Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.PaddingStart(6), s.Grow(1))
			} else {
				ui.Box().Style(s.Grow(1))
			}
		})
		ui.Box().Style(s.Grow(1))
		iui.Button("Local shell", iui.ButtonOptions{
			Kind: iui.KindNeutral, Size: iui.SizeXSmall, OnClick: a.openLocalTerminal,
		})
		iui.Button("Servers", iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { a.page.Set("servers") },
		})
	})
}

func (a *App) terminalEmptyState() {
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24),
	)).Children(func() {
		iui.EmptyState(iui.EmptyStateOptions{
			Icon:  iui.CodeIcon,
			Title: "No terminal sessions",
			Body:  "Open a local shell or pick a server to start an SSH session. Tabs stay open while you switch pages.",
			Action: func() {
				iui.ButtonPrimary("Local shell", iui.ButtonOptions{OnClick: a.openLocalTerminal})
				iui.Button("Browse servers", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() { a.page.Set("servers") }})
			},
		})
	})
}

func (a *App) sessionPane(sess *session) {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Grow(1))).Children(func() {
		// Session header.
		head := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(10, 14),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(iui.LineSoft),
		))
		head.Children(func() {
			ui.Dynamic(func() {
				color := iui.Success
				label := "Connected"
				switch sess.status.Get() {
				case "connecting":
					color = iui.Warning
					label = "Connecting"
				case "failed":
					color = iui.Error
					label = "Failed"
				case "closed":
					color = iui.Faint
					label = "Closed"
				}
				ui.Box().Style(s.Of(s.Width(8), s.Height(8), s.Radius(4), s.Background(color), s.NoShrink(true)))
				ui.Text(sess.title).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent), s.NoWrap(true))
				ui.Text("· "+label).Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.NoShrink(true))
			})
			ui.Dynamic(func() {
				detail := sess.detail.Get()
				if detail != "" && sess.status.Get() != "connecting" {
					ui.Text(detail).Style(
						s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint),
						s.NoWrap(true), s.Overflow(s.Clip), s.Grow(1), s.MinWidth(0),
					)
				} else {
					ui.Box().Style(s.Grow(1))
				}
			})
			ui.Box().Style(s.Grow(1))
			iui.IconButton("Find in terminal", iui.SearchIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { a.setSessionFind(sess.ID, !sess.findOpen.Peek()) },
			})
			iui.IconButton("Close session", iui.CloseIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { a.closeSession(sess.ID) },
			})
		})
		// Find bar.
		ui.Show(sess.findOpen, func() {
			bar := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(8, 12),
				s.Background(iui.Base200Soft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(iui.LineSoft),
			))
			bar.Children(func() {
				field := ui.TextInput(sess.findQuery)
				field.Style(s.Of(
					s.Width(240), s.Height(30), s.Padding(8, 4), s.Radius(iui.RadiusMark),
					s.Background(iui.Raised), s.BorderWidth(1), s.BorderColor(iui.Line),
					s.TextColor(iui.BaseContent),
				))
				field.Placeholder("Find in terminal")
				field.OnChange(func() { a.runSessionSearch(sess) })
				field.OnSubmit(func() { a.nextSessionSearch(sess, false) })
				field.Focus()
				ui.Dynamic(func() {
					st := sess.searchStatus.Get()
					text := ""
					if st.Text != "" {
						if st.Total == 0 {
							if st.Searching {
								text = "Searching…"
							} else {
								text = "No matches"
							}
						} else {
							text = fmt.Sprintf("%d of %d", st.Selected, st.Total)
						}
					}
					ui.Text(text).Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.MinWidth(80))
				})
				iui.IconButton("Previous match", iui.ChevronLeftIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.nextSessionSearch(sess, true) },
				})
				iui.IconButton("Next match", iui.ChevronRightIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.nextSessionSearch(sess, false) },
				})
				iui.IconButton("Close find", iui.CloseIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.setSessionFind(sess.ID, false) },
				})
			})
		})
		// Body.
		body := ui.Column().Style(s.Of(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0)))
		body.Children(func() {
			ui.Show(sess.ready, func() {
				// The terminal view fills the pane and takes keyboard focus.
				panel := ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(iui.Base100)))
				panel.Children(func() {
					terminal.View(sess.term).Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).Focus()
				})
			}, func() {
				ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
					s.Gap(10), s.Padding(24),
				)).Children(func() {
					ui.Dynamic(func() {
						if sess.status.Get() == "failed" {
							ui.Box().Style(s.Of(s.TextColor(iui.Error), s.Align(s.Center))).Children(func() {
								iui.ErrorIcon.Element(28)
							})
							ui.Text("Could not open the terminal").Style(
								s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent), s.TextAlign(s.Center),
							)
							ui.Text(sess.detail.Get()).Style(
								s.FontSize(iui.FontLabelSize), s.TextColor(iui.Error), s.TextAlign(s.Center),
								s.MaxWidth(520), s.LineHeight(1.5),
							)
						} else {
							ui.Text("Connecting…").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(iui.Dim))
							ui.Text(sess.detail.Get()).Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint))
						}
					})
					ui.Row().Style(s.Gap(8), s.Justify(s.Center)).Children(func() {
						iui.Button("Close tab", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() { a.closeSession(sess.ID) }})
					})
				})
			})
		})
	})
}
