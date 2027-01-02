package app

import (
	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// serverAssetsSection renders the reusable server connection list for an
// Assets workspace: address, capabilities and edit/delete actions.
func (a *App) serverAssetsSection() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("Saved server connections. Edit a server to change its transport, credential or jump host.").Style(
			s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
		)
		ui.Dynamic(func() {
			servers := a.servers.Get()
			if len(servers) == 0 {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.DnsIcon,
					Title: "No servers yet",
					Body:  "Add an SSH host to start managing it from MaidKit.",
					Action: func() {
						iui.ButtonPrimary("Add server", iui.ButtonOptions{OnClick: func() { a.openServerEditor(nil) }})
					},
				})
				return
			}
			hide := a.boolSignal(settings.KeyHideServerAddresses).Get()
			ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(4), s.Gap(2),
				s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
			)).Children(func() {
				for _, srv := range servers {
					item := srv
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
						s.Radius(iui.RadiusControl), s.Background(iui.Base100),
					))
					row.Children(func() {
						iui.DnsIcon.Element(18).Style(s.TextColor(iui.Faint), s.NoShrink(true))
						col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4))
						col.Children(func() {
							head := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true))
							head.Children(func() {
								ui.Text(item.Name).Style(
									s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
								)
								iui.Chip(connectionTypeLabel(item.ConnectionType))
								if item.CollectStats {
									iui.Chip("metrics")
								}
								if item.CollectSystemInfo {
									iui.Chip("system info")
								}
							})
							ui.Text(item.AddressLabel(hide)).Style(
								s.FontSize(11.5), s.TextColor(iui.Dim), s.NoWrap(true), s.Overflow(s.Clip),
							)
						})
						iui.IconButton("Edit server "+item.Name, iui.EditIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { a.openServerEditor(&item) },
						})
						iui.IconButton("Delete server "+item.Name, iui.DeleteIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { a.deleteServer(item) },
						})
					})
				}
			})
		})
	})
}

func connectionTypeLabel(kind model.ConnectionType) string {
	switch kind {
	case model.ConnectionSerial:
		return "Serial"
	case model.ConnectionMaidCafe:
		return "MaidCafe"
	default:
		return "SSH"
	}
}
