package app

import (
	"strings"

	"maidkit/internal/tailscale"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// settingsTailscale renders the embedded Tailscale settings section: node
// status and addresses, auth key, lifecycle actions and tailnet machines.
func (a *App) settingsTailscale() {
	if a.tailscale == nil {
		return
	}
	ts := a.tailscale
	settingsPanel(iui.PublicIcon, "Tailscale", "Embedded Tailscale reaches tailnet SSH hosts without the desktop app. Node state stays under the app data directory.", func() {
		ui.Dynamic(func() {
			status := ts.status.Get()
			busy := ts.busy.Get()
			nodes := ts.nodes.Get()
			errMsg := ts.errorMsg.Get()
			if status.State == tailscale.StateUnsupported || !ts.isSupported() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					iui.Note(iui.ToneWarning, tailscaleUnsupported)
					tailscaleStatusRow(status)
				})
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				tailscaleStatusRow(status)
				if status.IPv4 != "" {
					tailscaleAddressRow("IPv4", status.IPv4)
				}
				if status.IPv6 != "" {
					tailscaleAddressRow("IPv6", status.IPv6)
				}
				if status.IPv4 != "" || status.IPv6 != "" {
					iui.Button("Copy node info", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: ts.copyNodeInfo,
					})
				}
				if status.State == tailscale.StateNeedsLogin && status.AuthURL != "" {
					tailscaleAuthRow(status.AuthURL, ts.openAuthURL)
				}
				if msg := strings.TrimSpace(status.Error); msg != "" {
					iui.Note(iui.ToneWarning, msg)
				}
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					iui.ButtonPrimary("Connect", iui.ButtonOptions{Disabled: busy, OnClick: ts.connect})
					iui.Button("Disconnect", iui.ButtonOptions{Kind: iui.KindNeutral, Disabled: busy, OnClick: ts.disconnect})
					iui.Button("Logout", iui.ButtonOptions{Kind: iui.KindQuiet, Disabled: busy, OnClick: func() {
						a.openConfirm("Log out of Tailscale?",
							"This signs the embedded node out, removes its node state and clears the saved auth key from this vault. Tailnet hosts are unreachable until you connect again.",
							"Log out", iui.ToneDanger, func() {
								a.confirmOpen.Set(false)
								ts.logout()
							})
					}})
					iui.Button("Refresh", iui.ButtonOptions{Kind: iui.KindQuiet, Disabled: busy, OnClick: ts.refreshStatus})
				})
				ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
					iui.TextField(ts.authKeyDraft, iui.FieldOptions{
						Label:       "Auth key",
						Placeholder: "Leave blank to keep saved key",
						Password:    true,
						Size:        iui.FieldXSmall,
					}).Style(s.Width(280))
					if ts.hasStoredKey.Get() {
						ui.Text("A saved auth key is stored in this vault.").Style(s.FontSize(11.5), s.TextColor(iui.Faint))
					}
				})
				if busy {
					ui.Text("Working…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				ui.Text("Machines").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
				if len(nodes) == 0 {
					ui.Text("No tailnet machines are visible yet.").Style(s.FontSize(12), s.TextColor(iui.Faint))
				} else {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						for _, node := range nodes {
							tailscaleNodeRow(node)
						}
					})
				}
			})
		})
	})
}

func tailscaleStateColor(state tailscale.State) s.Color {
	switch state {
	case tailscale.StateConnected:
		return iui.Online
	case tailscale.StateConnecting, tailscale.StateNeedsLogin, tailscale.StateNeedsApproval:
		return iui.Warning
	case tailscale.StateUnsupported:
		return iui.Error
	default:
		return iui.Faint
	}
}

func tailscaleStatusRow(status tailscale.Status) {
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(12, 14),
		s.Radius(iui.RadiusCard), s.Background(iui.Base100),
	))
	row.Children(func() {
		ui.Box().Style(s.Of(
			s.Width(10), s.Height(10), s.Radius(iui.RadiusCapsule),
			s.Background(tailscaleStateColor(status.State)), s.NoShrink(true),
		))
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
		col.Children(func() {
			ui.Text("Status").Style(s.FontSize(11), s.TextColor(iui.Faint))
			ui.Text(tailscaleStateLabel(status.State)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
		})
	})
}

func tailscaleAddressRow(label, value string) {
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(8, 12),
		s.Radius(iui.RadiusControl), s.Background(iui.Base100),
	))
	row.Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(iui.Faint))
		ui.Text(value).Style(iui.MonoStyle, s.FontSize(12), s.TextColor(iui.BaseContent), s.Grow(1))
		iui.CopyButton(value, iui.CopyOptions{Label: "Copy " + label})
	})
}

func tailscaleAuthRow(url string, onOpen func()) {
	col := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Gap(8), s.Padding(12, 14),
		s.Radius(iui.RadiusCard), s.Background(iui.Base100),
	))
	col.Children(func() {
		ui.Text("Sign in to Tailscale").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
		ui.Text(url).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Dim))
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			iui.ButtonPrimary("Open in browser", iui.ButtonOptions{OnClick: onOpen})
			iui.CopyButton(url, iui.CopyOptions{Label: "Copy sign-in link"})
		})
	})
}

func tailscaleNodeRow(node tailscale.Node) {
	title := tailscaleNodeTitle(node)
	status := "offline"
	statusColor := iui.Faint
	dotColor := iui.Faint
	if node.Online {
		status = "online"
		statusColor = iui.Online
		dotColor = iui.Online
	}
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(10), s.Align(s.Start), s.Padding(10, 12),
		s.Radius(iui.RadiusControl), s.Background(iui.Base100),
	))
	row.Children(func() {
		ui.Box().Style(s.Of(
			s.Width(8), s.Height(8), s.Radius(iui.RadiusCapsule), s.Background(dotColor),
			s.MarginTop(5), s.NoShrink(true),
		))
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
		col.Children(func() {
			head := ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center))
			head.Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
				ui.Text(status).Style(s.FontSize(11), s.TextColor(statusColor))
				if node.OS != "" {
					ui.Text(node.OS).Style(s.FontSize(11), s.TextColor(iui.Faint))
				}
			})
			if node.DNSName != "" {
				ui.Text(node.DNSName).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Dim))
			}
			if len(node.IPs) > 0 {
				ui.Text(strings.Join(node.IPs, " · ")).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint))
			}
		})
	})
}
