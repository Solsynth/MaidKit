package app

import (
	"strings"

	"maidkit/internal/tailscale"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// openTailscalePicker opens the tailnet machine picker for the server form.
// When the embedded node is not connected it opens with a message pointing at
// Settings → Tailscale instead of listing stale machines.
func (a *App) openTailscalePicker(form *serverForm) {
	if form == nil {
		return
	}
	form.tailscalePickerError.Set("")
	form.tailscalePickerOpen.Set(true)
	if a.tailscale == nil {
		form.tailscalePickerNodes.Set(nil)
		form.tailscalePickerError.Set(tailscaleNotRunning)
		return
	}
	status := a.tailscale.status.Peek()
	if !a.tailscale.isSupported() || status.State == tailscale.StateUnsupported {
		form.tailscalePickerNodes.Set(nil)
		form.tailscalePickerError.Set(tailscaleUnsupported)
		return
	}
	if status.State != tailscale.StateConnected {
		form.tailscalePickerNodes.Set(nil)
		form.tailscalePickerError.Set(tailscaleNotRunning)
		return
	}
	form.tailscalePickerNodes.Set(sortTailscaleNodes(status.Nodes))
	a.reloadTailscalePicker(form)
}

// reloadTailscalePicker refreshes the picker list from the connected node.
func (a *App) reloadTailscalePicker(form *serverForm) {
	if form == nil || form.tailscalePickerBusy.Peek() {
		return
	}
	if a.tailscale == nil {
		form.tailscalePickerError.Set(tailscaleNotRunning)
		return
	}
	status := a.tailscale.status.Peek()
	if !a.tailscale.isSupported() || status.State == tailscale.StateUnsupported {
		form.tailscalePickerNodes.Set(nil)
		form.tailscalePickerError.Set(tailscaleUnsupported)
		return
	}
	if status.State != tailscale.StateConnected {
		form.tailscalePickerNodes.Set(nil)
		form.tailscalePickerError.Set(tailscaleNotRunning)
		return
	}
	form.tailscalePickerBusy.Set(true)
	form.tailscalePickerError.Set("")
	go func() {
		nodes, err := a.tailscale.fetchNodes()
		a.post(func() {
			form.tailscalePickerBusy.Set(false)
			if err != nil {
				form.tailscalePickerError.Set(err.Error())
				return
			}
			form.tailscalePickerError.Set("")
			form.tailscalePickerNodes.Set(sortTailscaleNodes(nodes))
		})
	}()
}

// selectTailscaleNode fills the server host from a tailnet machine.
func (a *App) selectTailscaleNode(form *serverForm, node tailscale.Node) {
	if form == nil {
		return
	}
	form.host.Set(tailscaleNodeHost(node))
	form.tailscalePickerError.Set("")
	form.tailscalePickerOpen.Set(false)
}

func (a *App) tailscalePickerDialog(form *serverForm) {
	iui.Dialog(form.tailscalePickerOpen, iui.DialogOptions{
		Title:     "Tailnet machines",
		MaxWidth:  520,
		MaxHeight: 560,
		OnClose:   func() { form.tailscalePickerOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			busy := form.tailscalePickerBusy.Get()
			errMsg := form.tailscalePickerError.Get()
			nodes := form.tailscalePickerNodes.Get()
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Text("Choose a machine on your tailnet. Its Tailscale address fills the host field.").Style(
					s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
				)
				if busy && len(nodes) == 0 {
					ui.Text("Loading tailnet machines…").Style(s.FontSize(12.5), s.TextColor(iui.Faint))
				} else if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				} else if len(nodes) == 0 {
					ui.Text("No tailnet machines are online.").Style(s.FontSize(12.5), s.TextColor(iui.Faint))
				} else {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						for _, node := range nodes {
							a.tailscalePickerRow(form, node)
						}
					})
				}
				ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					iui.Button("Refresh", iui.ButtonOptions{
						Kind: iui.KindQuiet, Disabled: busy,
						OnClick: func() { a.reloadTailscalePicker(form) },
					})
					iui.Button("Close", iui.ButtonOptions{
						Kind:    iui.KindNeutral,
						OnClick: func() { form.tailscalePickerOpen.Set(false) },
					})
				})
			})
		})
	})
}

func (a *App) tailscalePickerRow(form *serverForm, node tailscale.Node) {
	title := tailscaleNodeTitle(node)
	dotColor := iui.Faint
	stateLabel := "offline"
	if node.Online {
		dotColor = iui.Online
		stateLabel = "online"
	}
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(10, 12),
		s.Radius(iui.RadiusControl), s.Background(iui.Base100),
		s.Hover(s.Background(iui.RaisedHover)),
	))
	row.OnClick(func() { a.selectTailscaleNode(form, node) })
	row.Children(func() {
		ui.Box().Style(s.Of(
			s.Width(8), s.Height(8), s.Radius(iui.RadiusCapsule), s.Background(dotColor), s.NoShrink(true),
		))
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
		col.Children(func() {
			head := ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center))
			head.Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
				ui.Text(stateLabel).Style(s.FontSize(11), s.TextColor(dotColor))
				if node.OS != "" {
					ui.Text(node.OS).Style(s.FontSize(11), s.TextColor(iui.Faint))
				}
			})
			host := tailscaleNodeHost(node)
			detail := host
			if node.DNSName != "" && node.DNSName != host {
				detail = strings.TrimSpace(host + " · " + node.DNSName)
			}
			if detail != "" {
				ui.Text(detail).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint))
			}
		})
	})
}
