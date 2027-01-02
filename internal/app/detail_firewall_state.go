package app

import (
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// firewallTabState holds the add-rule dialog state.
type firewallTabState struct {
	addOpen     *ui.Signal[bool]
	addAction   *ui.Signal[string]
	addPort     *ui.Signal[string]
	addProtocol *ui.Signal[string]
	addSource   *ui.Signal[string]
	addError    *ui.Signal[string]
}

func newFirewallTabState() *firewallTabState {
	return &firewallTabState{
		addOpen:     ui.NewSignal(false),
		addAction:   ui.NewSignal("allow"),
		addPort:     ui.NewSignal(""),
		addProtocol: ui.NewSignal("tcp"),
		addSource:   ui.NewSignal(""),
		addError:    ui.NewSignal(""),
	}
}

func firewallStateFor(st *serverDetailState) *firewallTabState {
	return st.extraFor("firewall", func() any { return newFirewallTabState() }).(*firewallTabState)
}

func parseFirewallActionName(value string) firewallAction {
	switch value {
	case "deny":
		return firewallDeny
	case "reject":
		return firewallReject
	case "drop":
		return firewallDrop
	default:
		return firewallAllow
	}
}

func (a *App) openFirewallAddRule(st *serverDetailState) {
	status := st.fwStatus.Peek()
	if status == nil || !status.Backend.supportsRuleEditing() || st.fwBusy.Peek() {
		return
	}
	fs := firewallStateFor(st)
	fs.addAction.Set("allow")
	fs.addPort.Set("")
	fs.addProtocol.Set("tcp")
	fs.addSource.Set("")
	fs.addError.Set("")
	fs.addOpen.Set(true)
}

func (a *App) submitFirewallAddRule(srv model.Server, st *serverDetailState) {
	fs := firewallStateFor(st)
	if st.fwBusy.Peek() {
		return
	}
	status := st.fwStatus.Peek()
	if status == nil {
		return
	}
	draft := firewallRuleDraft{
		Action:   parseFirewallActionName(fs.addAction.Peek()),
		Port:     fs.addPort.Peek(),
		Protocol: fs.addProtocol.Peek(),
		Source:   fs.addSource.Peek(),
	}
	normalized, err := validateFirewallRuleDraft(draft)
	if err != nil {
		fs.addError.Set(err.Error())
		return
	}
	cmd, err := firewallAddRuleCommand(srv.Username, status.Backend, normalized)
	if err != nil {
		fs.addError.Set(err.Error())
		return
	}
	fs.addError.Set("")
	fs.addOpen.Set(false)
	a.runFirewallCommand(srv, st, cmd, "Firewall rule added")
}

func (a *App) firewallAddRuleDialog(srv model.Server, st *serverDetailState, fs *firewallTabState) {
	p := a.colors
	appDialog(fs.addOpen, iui.DialogOptions{
		Title:     "Add firewall rule",
		MaxWidth:  520,
		MaxHeight: 640,
		OnClose:   func() { fs.addOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			busy := st.fwBusy.Get()
			errMsg := fs.addError.Get()
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				ui.Text("Add firewall rule").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(p.OnSurface),
				))
				actions := []string{"allow", "deny", "reject"}
				iui.SelectNamed(fs.addAction, actions, func(id string) string {
					return capitalize(id)
				}, iui.SelectOptions{Label: "Action"}).Style(s.Width(s.Fill))
				iui.TextField(fs.addPort, iui.FieldOptions{
					Label:       "Port or service",
					Placeholder: "443, 80/tcp, 8000:8010",
				}).Style(s.Width(s.Fill))
				protocols := []string{"tcp", "udp", "any"}
				iui.SelectNamed(fs.addProtocol, protocols, func(id string) string {
					switch id {
					case "tcp":
						return "TCP"
					case "udp":
						return "UDP"
					default:
						return "Any"
					}
				}, iui.SelectOptions{Label: "Protocol"}).Style(s.Width(s.Fill))
				iui.TextField(fs.addSource, iui.FieldOptions{
					Label:       "Source (optional)",
					Placeholder: "10.0.0.0/8",
				}).Style(s.Width(s.Fill))
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { fs.addOpen.Set(false) },
					})
					iui.Button("Add rule", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { a.submitFirewallAddRule(srv, st) },
					})
				})
			})
		})
	})
}
