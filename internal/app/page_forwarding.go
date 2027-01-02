package app

import (
	"fmt"
	"strconv"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

type forwardingTabState struct {
	kind       *ui.Signal[string]
	direction  *ui.Signal[string]
	bindHost   *ui.Signal[string]
	bindPort   *ui.Signal[string]
	targetHost *ui.Signal[string]
	targetPort *ui.Signal[string]
	save       *ui.Signal[bool]
	autoStart  *ui.Signal[bool]
	error      *ui.Signal[string]
	configs    *ui.Signal[[]model.PortForwardConfig]
}

func (a *App) forwardingState(st *serverDetailState) *forwardingTabState {
	return st.extraFor("forwarding", func() any {
		return &forwardingTabState{
			kind:       ui.NewSignal("tcp"),
			direction:  ui.NewSignal("local"),
			bindHost:   ui.NewSignal("127.0.0.1"),
			bindPort:   ui.NewSignal("8080"),
			targetHost: ui.NewSignal("127.0.0.1"),
			targetPort: ui.NewSignal("80"),
			save:       ui.NewSignal(false),
			autoStart:  ui.NewSignal(false),
			error:      ui.NewSignal(""),
			configs:    ui.NewSignalFunc[[]model.PortForwardConfig](nil, nil),
		}
	}).(*forwardingTabState)
}

func (a *App) loadServerForwardConfigs(srv model.Server, st *serverDetailState) {
	fs := a.forwardingState(st)
	if a.store == nil {
		return
	}
	go func() {
		configs, err := a.store.ListPortForwardConfigs(a.ctx, srv.ID)
		a.post(func() {
			if err != nil {
				fs.error.Set(err.Error())
				return
			}
			fs.configs.Set(configs)
		})
	}()
}

func (a *App) parseForwardForm(fs *forwardingTabState, srv model.Server) (model.PortForwardConfig, error) {
	bindPort, err := strconv.Atoi(strings.TrimSpace(fs.bindPort.Peek()))
	if err != nil || bindPort <= 0 || bindPort > 65535 {
		return model.PortForwardConfig{}, fmt.Errorf("Enter a valid bind port (1–65535).")
	}
	cfg := model.PortForwardConfig{
		ServerID: srv.ID, Direction: model.PortForwardDirection(fs.direction.Peek()),
		Kind:     model.PortForwardKind(fs.kind.Peek()),
		BindHost: strings.TrimSpace(fs.bindHost.Peek()), BindPort: bindPort,
	}
	if cfg.Kind == model.ForwardSOCKS5 {
		cfg.Direction = model.ForwardLocal
	}
	if cfg.Kind == model.ForwardTCP {
		cfg.TargetHost = strings.TrimSpace(fs.targetHost.Peek())
		targetPort, err := strconv.Atoi(strings.TrimSpace(fs.targetPort.Peek()))
		if err != nil || targetPort <= 0 || targetPort > 65535 {
			return model.PortForwardConfig{}, fmt.Errorf("Enter a valid target port (1–65535).")
		}
		cfg.TargetPort = targetPort
	}
	if err := cfg.Normalize(); err != nil {
		return model.PortForwardConfig{}, err
	}
	return cfg, nil
}

func (a *App) detailForwardingTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	fs := a.forwardingState(st)
	iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
		col := ui.Column().Style(s.Of(
			tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
			s.Width(s.Fill), s.Padding(16), s.Gap(14),
		))
		col.Children(func() {
			// New forward form.
			formCard := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(14), s.Gap(10),
				s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
			))
			formCard.Children(func() {
				ui.Text("New SSH port forward").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
				))
				ui.Dynamic(func() {
					desc := "Forward a local listener through this server's SSH connection to a remote host:port."
					if fs.kind.Get() == string(model.ForwardSOCKS5) {
						desc = "Run a local SOCKS5 proxy whose connections are dialled from the remote host."
					} else if fs.direction.Get() == string(model.ForwardRemote) {
						desc = "Ask the server to listen on a remote address and forward connections to a host reachable from this computer."
					}
					ui.Text(desc).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
					))
				})

				kindRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Wrap(true)))
				kindRow.Children(func() {
					iui.Select(fs.kind, []string{"tcp", "socks5"}, iui.SelectOptions{Label: "Kind", Size: iui.FieldXSmall}).Style(s.Width(150))
					ui.Show(func() bool { return fs.kind.Get() == string(model.ForwardTCP) }, func() {
						iui.Select(fs.direction, []string{"local", "remote"}, iui.SelectOptions{Label: "Direction", Size: iui.FieldXSmall}).Style(s.Width(150))
					})
				})
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Wrap(true), s.Align(s.End)))
				row.Children(func() {
					iui.TextField(fs.bindHost, iui.FieldOptions{Label: "Bind host", Placeholder: "127.0.0.1", Size: iui.FieldXSmall}).Style(s.Width(180))
					iui.TextField(fs.bindPort, iui.FieldOptions{Label: "Bind port", Placeholder: "8080", Size: iui.FieldXSmall}).Style(s.Width(130))
					ui.Show(func() bool {
						return fs.kind.Get() == string(model.ForwardTCP)
					}, func() {
						ui.Row().Style(s.Of(s.Gap(10), s.Wrap(true), s.Align(s.End))).Children(func() {
							iui.TextField(fs.targetHost, iui.FieldOptions{Label: "Target host", Placeholder: "127.0.0.1", Size: iui.FieldXSmall}).Style(s.Width(180))
							iui.TextField(fs.targetPort, iui.FieldOptions{Label: "Target port", Placeholder: "80", Size: iui.FieldXSmall}).Style(s.Width(130))
						})
					})
				})
				checks := ui.Row().Style(s.Of(s.Gap(18), s.Wrap(true), s.Align(s.Center)))
				checks.Children(func() {
					ui.Checkbox(fs.save, "Save as preset")
					ui.Show(fs.save, func() {
						ui.Checkbox(fs.autoStart, "Start automatically when connected")
					})
				})
				actions := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)))
				actions.Children(func() {
					start := a.tonalButton("Start", iui.AddIcon, func() {
						fs.error.Set("")
						cfg, err := a.parseForwardForm(fs, srv)
						if err != nil {
							fs.error.Set(err.Error())
							return
						}
						if err := a.startPortForward(srv.ID, cfg); err != nil {
							fs.error.Set(err.Error())
							return
						}
						if fs.save.Peek() {
							cfg.AutoStart = fs.autoStart.Peek()
							if _, err := a.store.SavePortForwardConfig(a.ctx, cfg); err != nil {
								fs.error.Set(err.Error())
								return
							}
							a.loadServerForwardConfigs(srv, st)
						}
						a.notify(iui.ToneSuccess, "Port forward started")
					})
					start.Style(s.Height(38))
					a.outlinedActionButton("Reset", iui.ResetIcon, func() {
						fs.kind.Set("tcp")
						fs.direction.Set("local")
						fs.bindHost.Set("127.0.0.1")
						fs.bindPort.Set("8080")
						fs.targetHost.Set("127.0.0.1")
						fs.targetPort.Set("80")
						fs.save.Set(false)
						fs.autoStart.Set(false)
						fs.error.Set("")
					})
				})
				ui.Show(func() bool { return fs.error.Get() != "" }, func() {
					iui.Note(iui.ToneDanger, fs.error.Get())
				})
			})

			// Saved presets.
			ui.Dynamic(func() {
				configs := fs.configs.Get()
				if len(configs) == 0 {
					return
				}
				card := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(14), s.Gap(8),
					s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
				))
				card.Children(func() {
					ui.Text("Saved presets").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurfaceVariant),
					))
					for _, cfg := range configs {
						cfg := cfg
						row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)))
						row.Children(func() {
							col := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
							col.Children(func() {
								ui.Text(cfg.Label() + " · " + cfg.Summary()).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
								))
								if cfg.AutoStart {
									ui.Text("Starts automatically on connect").Style(s.Of(
										s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
									))
								}
							})
							autoSig := ui.NewSignal(cfg.AutoStart)
							sw := iui.Switch(autoSig, iui.SwitchOptions{Label: "Auto-start preset"})
							sw.OnChange(func() {
								if err := a.store.SetPortForwardConfigAutoStart(a.ctx, cfg.ID, autoSig.Peek()); err != nil {
									a.notify(iui.ToneDanger, err.Error())
								}
							})
							a.outlinedActionButton("Start", iui.PlayCircleIcon, func() {
								if err := a.startSavedPortForward(srv.ID, cfg); err != nil {
									a.notify(iui.ToneDanger, err.Error())
									return
								}
								a.notify(iui.ToneSuccess, "Port forward started")
							})
							iui.IconButton("Delete preset", iui.DeleteIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeSmall,
								OnClick: func() {
									_ = a.store.DeletePortForwardConfig(a.ctx, cfg.ID)
									a.loadServerForwardConfigs(srv, st)
								},
							})
						})
					}
				})
			})

			// Active forwards.
			ui.Dynamic(func() {
				items := m.forwards.Get()
				if len(items) == 0 {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.SwapHorizIcon,
						Title: "No active port forwards",
						Body:  "Start a forward above, or connect to a MaidCafe host to see its automatic tunnel here.",
					})
					return
				}
				list := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(8)))
				list.Children(func() {
					for _, it := range items {
						it := it
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(10, 14), s.Gap(10), s.Align(s.Center),
							s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
						))
						row.Children(func() {
							iui.SwapHorizIcon.Element(18).Style(s.TextColor(p.Primary), s.NoShrink(true))
							infoCol := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
							infoCol.Children(func() {
								summary := fmt.Sprintf("%s  →  %s", it.BindAddr, it.TargetAddr)
								if it.Kind == model.ForwardSOCKS5 {
									summary = "socks5://" + it.BindAddr
								}
								ui.Text(summary).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
								))
								ui.Text(it.Label).Style(s.Of(
									s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
								))
							})
							if it.System {
								tag := ui.Box().Style(s.Of(
									s.Padding(2, 8), s.Radius(iui.RadiusCapsule), s.Background(p.SecondaryContainer),
								))
								tag.Children(func() {
									ui.Text("Managed").Style(s.Of(
										s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSecondaryContainer),
									))
								})
							} else {
								iui.IconButton("Stop forward", iui.StopIcon, iui.ButtonOptions{
									Kind: iui.KindQuiet, Size: iui.SizeSmall,
									OnClick: func() { a.stopUserPortForward(srv.ID, it.ID) },
								})
							}
						})
					}
				})
			})
		})
	})
}
