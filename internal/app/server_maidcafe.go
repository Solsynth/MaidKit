package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// hasMaidCafeTerminalRoute mirrors Flutter's ServerMaidCafeRoute: a stored
// endpoint, a cloud relay identity, or a learned daemon port reaches a
// terminal.
func hasMaidCafeTerminalRoute(srv model.Server) bool {
	if srv.MaidCafeTerminalURL != nil && strings.TrimSpace(*srv.MaidCafeTerminalURL) != "" {
		return true
	}
	if srv.MaidCafeTerminalViaCloud && hasMaidCafeDaemonID(srv) {
		return true
	}
	return srv.MaidCafeTerminalPort != nil
}

func hasMaidCafeDaemonID(srv model.Server) bool {
	return srv.MaidCafeDaemonID != nil && strings.TrimSpace(*srv.MaidCafeDaemonID) != ""
}

// maidcafeRouteServer copies server with its terminal transport forced to the
// requested route, so the existing connectMaidCafeTerminal path opens it.
func maidcafeRouteServer(srv model.Server, relay bool) model.Server {
	copy := srv
	copy.MaidCafeTerminalViaCloud = relay
	return copy
}

// openMaidCafeViaDaemon opens a terminal on the server's MaidCafe daemon route.
func (a *App) openMaidCafeViaDaemon(srv model.Server) {
	if !hasMaidCafeTerminalRoute(srv) {
		a.notify(iui.ToneDanger, "This server has no MaidCafe daemon route. Add a daemon endpoint in the server editor.")
		return
	}
	a.connectMaidCafeTerminal(maidcafeRouteServer(srv, false))
}

// openMaidCafeViaRelay opens a terminal through the MaidCafe cloud relay.
func (a *App) openMaidCafeViaRelay(srv model.Server) {
	if !hasMaidCafeDaemonID(srv) {
		a.notify(iui.ToneDanger, "Cloud-relayed terminals need a MaidCafe daemon ID for this server.")
		return
	}
	a.connectMaidCafeTerminal(maidcafeRouteServer(srv, true))
}

// maidcafeCheckState holds the card-level MaidCafe connectivity report.
type maidcafeCheckState struct {
	open       *ui.Signal[bool]
	serverName *ui.Signal[string]
	busy       *ui.Signal[bool]
	errorMsg   *ui.Signal[string]
	reports    *ui.Signal[[]maidcafe.ConnectivityReport]
}

var maidcafeCheckStates sync.Map // *App -> *maidcafeCheckState

func (a *App) maidcafeCheckDialogState() *maidcafeCheckState {
	if existing, ok := maidcafeCheckStates.Load(a); ok {
		return existing.(*maidcafeCheckState)
	}
	st := &maidcafeCheckState{
		open:       ui.NewSignal(false),
		serverName: ui.NewSignal(""),
		busy:       ui.NewSignal(false),
		errorMsg:   ui.NewSignal(""),
		reports:    ui.NewSignalFunc[[]maidcafe.ConnectivityReport](nil, nil),
	}
	actual, _ := maidcafeCheckStates.LoadOrStore(a, st)
	return actual.(*maidcafeCheckState)
}

// checkMaidCafeFromCard runs the same direct/relay connectivity probes the
// detail page uses and shows them in a dialog.
func (a *App) checkMaidCafeFromCard(srv model.Server) {
	st := a.maidcafeCheckDialogState()
	st.serverName.Set(srv.Name)
	st.busy.Set(true)
	st.errorMsg.Set("")
	st.reports.Set(nil)
	st.open.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		m := a.metricFor(srv.ID)
		mc := a.ensureMaidCafeDaemon(ctx, srv, m)
		directURL := srv.MaidCafeDirectEndpoint()
		if mc != nil && strings.TrimSpace(mc.BaseURL) != "" {
			directURL = mc.BaseURL
		}
		secret, _ := a.store.MaidCafeSecretFor(a.ctx, srv)
		terminalSecret, _ := a.store.MaidCafeTerminalSecretFor(a.ctx, srv)
		relayConfigured := srv.MaidCafeTerminalViaCloud && hasMaidCafeDaemonID(srv)
		relayURL := ""
		if relayConfigured {
			relayURL = a.prefs.Snapshot().MaidCafeCloudURL
			if strings.TrimSpace(relayURL) == "" {
				relayURL = settings.DefaultMaidCafeCloudURL
			}
		}
		reports := maidcafe.CheckConnectivity(ctx, maidcafe.ConnectivityOptions{
			DirectURL:       directURL,
			Secret:          secret,
			TerminalSecret:  terminalSecret,
			RelayURL:        relayURL,
			RelayConfigured: relayConfigured,
			TerminalEnabled: srv.MaidCafeTerminalEnabled,
			CheckTerminal:   true,
		})
		a.post(func() {
			st.busy.Set(false)
			st.errorMsg.Set("")
			st.reports.Set(reports)
		})
	}()
}

func (a *App) maidcafeCheckDialogView() {
	st := a.maidcafeCheckDialogState()
	appDialog(st.open, iui.DialogOptions{
		Title:     "MaidCafe connectivity",
		MaxWidth:  580,
		MaxHeight: 680,
		OnClose:   func() { st.open.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			name := st.serverName.Get()
			busy := st.busy.Get()
			reports := st.reports.Get()
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Text("Checking \""+name+"\" through the daemon and cloud relay routes.").Style(
					s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
				)
				if busy {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						a.appSpinner(18)
						ui.Text("Probing routes…").Style(s.FontSize(12.5), s.TextColor(iui.Faint))
					})
				} else if len(reports) == 0 {
					ui.Text("No connectivity report was produced.").Style(s.FontSize(12.5), s.TextColor(iui.Faint))
				} else {
					for _, report := range reports {
						a.maidcafeCheckReport(report)
					}
				}
				ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					iui.Button("Close", iui.ButtonOptions{
						Kind: iui.KindNeutral, OnClick: func() { st.open.Set(false) },
					})
				})
			})
		})
	})
}

func (a *App) maidcafeCheckReport(report maidcafe.ConnectivityReport) {
	p := a.colors
	title := "Daemon route"
	if report.Relay {
		title = "Cloud relay route"
	}
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(8),
		s.Radius(iui.RadiusControl), s.Background(iui.Base100),
	))
	card.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent), s.Grow(1))
			label := "Not configured"
			color := p.OnSurfaceVariant
			if report.OK() {
				label = "Reachable"
				color = p.Primary
			} else if report.Configured {
				label = "Failed"
				color = p.Error
			}
			ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(color))
		})
		if report.Route != "" {
			ui.Text(report.Route).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
		}
		for _, step := range report.Steps {
			row := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start))
			row.Children(func() {
				icon := iui.CheckIcon
				color := p.Primary
				switch step.Status {
				case maidcafe.ConnectivityFailed:
					icon = iui.CloseIcon
					color = p.Error
				case maidcafe.ConnectivitySkipped:
					icon = iui.BlockIcon
					color = p.OnSurfaceVariant
				}
				icon.Element(14).Style(s.TextColor(color), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(step.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
					if strings.TrimSpace(step.Detail) != "" {
						ui.Text(step.Detail).Style(s.FontSize(11), s.TextColor(iui.Dim), s.Wrap(true))
					}
				})
			})
		}
	})
}
