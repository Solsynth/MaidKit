package app

import (
	"fmt"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// pageScroll centers content in a scrolling page.
func pageScroll(body func()) ui.Element {
	return iui.ScrollView(iui.ScrollOptions{}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
			ui.Column().Style(s.Of(
				s.Width(s.Fill), s.MaxWidth(1040), s.Padding(iui.SpacePage, iui.SpacePageWide),
				s.Gap(16), s.MinWidth(0),
			)).Children(body)
		})
	})
}

func (a *App) serversPage() {
	pageScroll(func() {
		iui.PageHeader(iui.PageHeaderOptions{
			Title:       "Servers",
			Eyebrow:     "DASHBOARD",
			Description: "Encrypted connections stored in this vault. Connect with the terminal, or edit credentials and routes.",
			Actions: func() {
				iui.ButtonPrimary("Add server", iui.ButtonOptions{OnClick: func() { a.openServerEditor(nil) }})
				iui.Button("Import", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.importConnections})
				iui.Button("Export", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.openExportDialog})
			},
		})
		iui.SearchField(a.serverQuery, iui.SearchOptions{Placeholder: "Search by name, host, user or tag"})
		ui.Dynamic(func() {
			query := strings.ToLower(strings.TrimSpace(a.serverQuery.Get()))
			list := a.servers.Get()
			count := 0
			for _, srv := range list {
				if matchesServer(srv, query) {
					count++
				}
			}
			if len(list) == 0 {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.DnsIcon,
					Title: "No servers yet",
					Body:  "Add a server or import connections from another SSH client. Connection exports from MaidKit JSON/CSV and OpenSSH, FinalShell, XShell, SecureCRT, MobaXterm and PuTTY work too.",
					Action: func() {
						iui.ButtonPrimary("Add server", iui.ButtonOptions{OnClick: func() { a.openServerEditor(nil) }})
						iui.Button("Import connections", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.importConnections})
					},
				})
			} else if count == 0 {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.SearchIcon,
					Title: "No servers match",
					Body:  fmt.Sprintf("Nothing matches \"%s\".", query),
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.For(a.servers, func(srv model.Server) int64 { return srv.ID }, func(srv model.Server) {
				ui.Show(func() bool {
					return matchesServer(srv, strings.ToLower(strings.TrimSpace(a.serverQuery.Get())))
				}, func() {
					a.serverRow(srv)
				})
			})
		})
	})
}

func matchesServer(srv model.Server, query string) bool {
	if query == "" {
		return true
	}
	haystack := strings.ToLower(strings.Join([]string{
		srv.Name, srv.Host, srv.Username, srv.AddressLabel(false), strings.Join(srv.Tags, " "),
	}, " "))
	return strings.Contains(haystack, query)
}

func (a *App) serverRow(srv model.Server) {
	hide := a.boolSignal(settings.KeyHideServerAddresses)
	compact := a.boolSignal(settings.KeyCompactDashboard)
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Padding(14, 16),
		s.Radius(iui.RadiusCard), s.Background(iui.Raised),
		s.BorderWidth(1), s.BorderColor(iui.LineSoft),
		s.Dynamic(func() s.Attr {
			if compact.Get() {
				return s.Padding(10, 12)
			}
			return s.Padding(14, 16)
		}),
	))
	row.Children(func() {
		// Leading status tile.
		tile := ui.Box().Style(s.Of(
			s.Width(40), s.Height(40), s.NoShrink(true), s.Radius(iui.RadiusMark),
			s.Background(iui.PrimarySoft), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(iui.Primary),
		))
		tile.Children(func() {
			if srv.ConnectionType == model.ConnectionSerial {
				iui.ToolsIcon.Element(20)
			} else {
				iui.DnsIcon.Element(20)
			}
		})
		info := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Text(srv.Name).Style(
					s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
					s.NoWrap(true), s.Overflow(s.Clip),
				)
				if srv.ConnectionType != model.ConnectionSSH && srv.ConnectionType != "" {
					iui.Chip(string(srv.ConnectionType))
				}
				for _, tag := range srv.Tags {
					iui.Chip(tag)
				}
			})
			ui.Dynamic(func() {
				ui.Text(srv.AddressLabel(hide.Get())).Style(
					iui.MonoStyle, s.FontSize(iui.FontMachine), s.TextColor(iui.Dim),
					s.NoWrap(true), s.Overflow(s.Clip),
				)
			})
			ui.Dynamic(func() {
				meta := "Never connected"
				if srv.LastConnectedAt != nil {
					meta = "Last connected " + humanTime(*srv.LastConnectedAt)
				}
				if strings.Contains(srv.Host, " ") {
					meta += " · " + srv.Host
				}
				ui.Text(meta).Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint))
			})
		})
		_ = info
		actions := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			enabled := srv.ConnectionType != model.ConnectionSerial && srv.ConnectionType != model.ConnectionMaidCafe
			opts := iui.ButtonOptions{Kind: iui.KindPrimary, Size: iui.SizeXSmall, Disabled: !enabled}
			if enabled {
				opts.OnClick = func() { a.connectServer(srv) }
			}
			iui.Button("Connect", opts)
			iui.IconButton("Edit server", iui.EditIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() {
					copy := srv
					a.openServerEditor(&copy)
				},
			})
			iui.IconButton("Delete server", iui.DeleteIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { a.deleteServer(srv) },
			})
		})
		_ = actions
	})
}

func humanTime(t time.Time) string {
	now := time.Now()
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	default:
		return t.Local().Format("2006-01-02 15:04")
	}
}
