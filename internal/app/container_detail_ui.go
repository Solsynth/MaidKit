package app

import (
	"fmt"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// containerDetailView renders the drilled-in container: overview, stats, logs,
// re-run command, inspect details and the lifecycle/exec/update actions.
func (a *App) containerDetailView(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, ds *containerDetailState) {
	p := a.colors
	col := ui.Column().Style(s.Of(
		tabBodyMotion, s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
	))
	col.Children(func() {
		ui.Dynamic(func() {
			name := ds.container.Name
			if in := ds.inspect.Get(); in != nil && in.Name != "" {
				name = in.Name
			}
			busy := ds.busy.Get()
			loading := ds.loading.Get()
			running := a.containerDetailRunning(ds)
			paused := isContainerPaused(ds.container.State)
			if in := ds.inspect.Get(); in != nil {
				paused = in.IsPaused()
			}
			ssh := containerSSHFallback(ds.srv)
			daemon := containerDaemon(ds.m) != nil

			bar := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.NoShrink(true),
			))
			bar.Children(func() {
				iui.IconButton("Back to containers", iui.ArrowBackIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { a.closeContainerDetail(db, ds) },
				})
				ui.Text(name).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
				))
				iui.Chip(containerRuntimeLabel(ds.env.Runtime) + " · " + containerScopeLabel(ds.env.Scope))
				if status := ds.update.Get(); status != nil && status.HasUpdate() {
					iui.Chip(status.Label())
				}
				if loading || busy != "" {
					a.appSpinner(14)
				}
				ui.Box().Style(s.Grow(1))
				iui.IconButton("Refresh container", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading || busy != "",
					OnClick: func() { a.loadContainerDetail(ds) },
				})
				iui.IconButton("Refresh logs", iui.DescriptionIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: ds.logsLoading.Get(),
					OnClick: func() { a.refreshContainerLogs(ds) },
				})
			})
			actions := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(0, 16, 10, 16), s.Gap(6), s.Wrap(true), s.Align(s.Center), s.NoShrink(true),
			))
			actions.Children(func() {
				disabled := busy != ""
				if busy != "" {
					a.appSpinner(14)
				}
				iui.Button("Exec", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled || !running || !ssh,
					OnClick: func() { a.openContainerExecDialog(ds, false) },
				})
				iui.Button("Attach", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled || !running || !ssh,
					OnClick: func() { a.openContainerExecDialog(ds, true) },
				})
				iui.Button("Recreate", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled || ds.inspect.Get() == nil || !ssh,
					OnClick: func() { a.requestContainerDetailRecreate(ds) },
				})
				if paused {
					iui.Button("Unpause", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailAction(ds, "unpause") },
					})
					iui.Button("Stop", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailAction(ds, "stop") },
					})
				} else if running {
					iui.Button("Stop", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailAction(ds, "stop") },
					})
					iui.Button("Restart", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailAction(ds, "restart") },
					})
					iui.Button("Pause", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailAction(ds, "pause") },
					})
					iui.Button("Kill", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailAction(ds, "kill") },
					})
				} else {
					iui.Button("Start", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailAction(ds, "start") },
					})
				}
				iui.Button("Delete", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
					OnClick: func() { a.requestContainerDetailAction(ds, "remove") },
				})
				if daemon {
					iui.Button("Check update", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.checkContainerDetailUpdate(ds) },
					})
					iui.Button("Pull image", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailUpdate(ds, "pull") },
					})
					iui.Button("Update", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestContainerDetailUpdate(ds, "update") },
					})
				}
			})
		})
		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(12)))
				wrap.Children(func() {
					a.containerDetailOverview(ds)
					a.containerDetailTabs(ds)
				})
			})
		})
	})
	a.containerExecDialog(ds)
}

func (a *App) containerDetailOverview(ds *containerDetailState) {
	p := a.colors
	loading := ds.loading.Get()
	in := ds.inspect.Get()
	inspectErr := ds.inspectErr.Get()
	stats := ds.stats.Get()
	statsErr := ds.statsErr.Get()
	update := ds.update.Get()
	daemon := containerDaemon(ds.m) != nil

	a.containerCard("Overview", iui.InfoIcon, nil, func() {
		if loading && in == nil {
			ui.Row().Style(s.Of(s.Padding(20), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading container details…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if in == nil && inspectErr != "" {
			iui.Note(iui.ToneDanger, inspectErr)
			a.tonalButton("Retry inspect", iui.RefreshIcon, func() { a.loadContainerDetail(ds) })
			return
		}
		if in == nil {
			ui.Text("No inspect data is available for this container.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		identity := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)))
		identity.Children(func() {
			icon := iui.StopIcon
			color := p.OnSurfaceVariant
			if in.IsRunning() {
				icon = iui.PlayCircleIcon
				color = p.Primary
			}
			icon.Element(20).Style(s.TextColor(color), s.NoShrink(true))
			info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
			info.Children(func() {
				ui.Text(in.Name).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
					s.NoWrap(true), s.Overflow(s.Clip),
				))
				ui.Text(in.Image).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					s.NoWrap(true), s.Overflow(s.Clip),
				))
			})
			iui.Chip(firstNonEmptyString(in.Status, in.State))
		})
		if update != nil && update.HasUpdate() {
			row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)))
			row.Children(func() {
				iui.Chip(update.Label())
				if update.Image != "" {
					ui.Text(update.Image).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
				}
				if daemon {
					iui.Button("Pull image", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { a.requestContainerDetailUpdate(ds, "pull") },
					})
					iui.Button("Update", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: func() { a.requestContainerDetailUpdate(ds, "update") },
					})
				}
			})
		}
		fields := [][2]string{
			{"ID", in.ID},
			{"Server", ds.srv.Name},
			{"Runtime", ds.env.Runtime},
			{"Scope", containerScopeLabel(ds.env.Scope)},
			{"Restart policy", in.RestartPolicy},
			{"Network", in.NetworkMode},
			{"Ports", strings.Join(in.Ports, ", ")},
			{"Volumes", strings.Join(in.Binds, ", ")},
			{"Environment", strings.Join(in.Env, ", ")},
			{"Created", in.Created},
			{"Started", in.StartedAt},
		}
		if in.ExitCode != nil && !in.IsRunning() {
			fields = append(fields, [2]string{"Exit code", fmt.Sprintf("%d", *in.ExitCode)})
		}
		for _, kv := range fields {
			if strings.TrimSpace(kv[1]) == "" {
				continue
			}
			a.containerKeyValue(kv[0], kv[1], kv[0] == "ID")
		}
		ui.Text("Resources").Style(s.Of(
			s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
		))
		if statsErr != "" {
			ui.Text("Stats unavailable: "+statsErr).Style(s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
		} else if stats == nil {
			msg := "Stats are only sampled while the container runs."
			if in.IsRunning() {
				msg = "Waiting for the first stats sample…"
			}
			ui.Text(msg).Style(s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
		} else {
			grid := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true)))
			grid.Children(func() {
				a.containerStatChip("CPU", containerCPUValue(stats.CPUPercent))
				a.containerStatChip("Memory", firstNonEmptyString(stats.MemUsage, "—"))
				a.containerStatChip("Network I/O", firstNonEmptyString(stats.NetIO, "—"))
				a.containerStatChip("Block I/O", firstNonEmptyString(stats.BlockIO, "—"))
				if stats.PIDs != nil {
					a.containerStatChip("PIDs", fmt.Sprintf("%d", *stats.PIDs))
				}
			})
		}
	})
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func containerCPUValue(value *float64) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", *value)
}

func (a *App) containerKeyValue(label, value string, mono bool) {
	p := a.colors
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)))
	row.Children(func() {
		ui.Text(label).Style(s.Of(
			s.Width(96), s.NoShrink(true), s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
		))
		font := uiFontSans
		size := float32(12)
		if mono {
			font = uiFontMono
			size = 11
		}
		ui.Text(value).Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Font(font), s.FontSize(size), s.TextColor(p.OnSurface),
		))
	})
}

func (a *App) containerStatChip(label, value string) {
	p := a.colors
	chip := ui.Column().Style(s.Of(
		s.Width(150), s.Padding(10), s.Gap(3), s.Radius(iui.RadiusMark), s.Background(p.Container),
	))
	chip.Children(func() {
		ui.Text(label).Style(s.Of(s.Font(uiFontSans), s.FontSize(10), s.TextColor(p.OnSurfaceVariant)))
		ui.Text(value).Style(s.Of(
			s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
		))
	})
}

func (a *App) containerDetailTabs(ds *containerDetailState) {
	tab := ds.tab.Get()
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)))
	row.Children(func() {
		for _, item := range []struct{ key, label string }{
			{"logs", "Logs"},
			{"rerun", "Re-run command"},
			{"details", "Details"},
		} {
			item := item
			kind := iui.KindQuiet
			if tab == item.key {
				kind = iui.KindPrimary
			}
			iui.Button(item.label, iui.ButtonOptions{
				Kind: kind, Size: iui.SizeSmall,
				OnClick: func() { ds.tab.Set(item.key) },
			})
		}
	})
	switch tab {
	case "rerun":
		a.containerDetailRerun(ds)
	case "details":
		a.containerDetailDetails(ds)
	default:
		a.containerDetailLogs(ds)
	}
}

func (a *App) containerDetailLogs(ds *containerDetailState) {
	p := a.colors
	logs := ds.logs.Get()
	errMsg := ds.logsErr.Get()
	loading := ds.logsLoading.Get()
	tail := ds.logTail.Get()
	following := ds.following.Get()
	stamps := ds.logTimestamps.Get()
	controls := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)))
	controls.Children(func() {
		ui.Text("Tail").Style(s.Of(s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant)))
		for _, option := range []string{"100", "300", "1000"} {
			option := option
			kind := iui.KindQuiet
			if tail == option {
				kind = iui.KindPrimary
			}
			iui.Button(option, iui.ButtonOptions{
				Kind: kind, Size: iui.SizeXSmall,
				OnClick: func() { a.setContainerLogTail(ds, option) },
			})
		}
		stampKind := iui.KindQuiet
		if stamps {
			stampKind = iui.KindPrimary
		}
		iui.Button("Timestamps", iui.ButtonOptions{
			Kind: stampKind, Size: iui.SizeXSmall,
			OnClick: func() { a.setContainerLogTimestamps(ds, !stamps) },
		})
		label := "Follow logs"
		if following {
			label = "Stop following"
		}
		iui.Button(label, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall,
			OnClick: func() { a.toggleContainerLogFollow(ds) },
		})
		if loading {
			a.appSpinner(14)
		}
		ui.Box().Style(s.Grow(1))
		iui.IconButton("Copy logs", iui.CopyIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: strings.TrimSpace(logs) == "",
			OnClick: func() {
				a.writeClipboard(logs)
				a.notify(iui.ToneSuccess, "Copied logs to clipboard")
			},
		})
		iui.IconButton("Refresh logs", iui.RefreshIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading,
			OnClick: func() { a.refreshContainerLogs(ds) },
		})
	})
	if errMsg != "" {
		iui.Note(iui.ToneDanger, errMsg)
	}
	block := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(iui.RadiusMark),
		s.Background(p.Container.Alpha(0.75)),
	))
	block.Children(func() {
		if strings.TrimSpace(logs) == "" {
			ui.Text("No log output yet.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
			))
			return
		}
		ui.Text(logs).Style(s.Of(
			s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.4),
		))
	})
}

func (a *App) containerDetailRerun(ds *containerDetailState) {
	p := a.colors
	in := ds.inspect.Get()
	if in == nil {
		ui.Text("Inspect the container to generate a re-run command.").Style(s.Of(
			s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
		))
		return
	}
	command := in.RerunCommand(ds.env.Runtime)
	ui.Text("Recreating stops and removes this container, then starts a fresh one from the reconstructed run command.").Style(s.Of(
		s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
	))
	block := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(iui.RadiusMark), s.Background(p.Container),
	))
	block.Children(func() {
		ui.Text(command).Style(s.Of(
			s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.45),
		))
	})
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
	row.Children(func() {
		iui.Button("Copy command", iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall,
			OnClick: func() {
				a.writeClipboard(command)
				a.notify(iui.ToneSuccess, "Copied command to clipboard")
			},
		})
		iui.Button("Recreate", iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: !containerSSHFallback(ds.srv),
			OnClick: func() { a.requestContainerDetailRecreate(ds) },
		})
	})
	ui.Text("Included configuration").Style(s.Of(
		s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
	))
	summary := [][2]string{
		{"Image", in.Image},
		{"Ports", strings.Join(in.Ports, ", ")},
		{"Volumes", strings.Join(in.Binds, ", ")},
		{"Restart policy", in.RestartPolicy},
		{"Network", in.NetworkMode},
		{"Command", strings.Join(in.Command, " ")},
	}
	for _, kv := range summary {
		if strings.TrimSpace(kv[1]) == "" {
			continue
		}
		a.containerKeyValue(kv[0], kv[1], true)
	}
}

func (a *App) containerDetailDetails(ds *containerDetailState) {
	p := a.colors
	in := ds.inspect.Get()
	if in == nil {
		if errMsg := ds.inspectErr.Get(); errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		} else {
			ui.Text("No inspect details are available yet.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
			))
		}
		return
	}
	section := func(title string, items []string) {
		ui.Text(title).Style(s.Of(
			s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
		))
		if len(items) == 0 {
			ui.Text("None.").Style(s.Of(s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant)))
			return
		}
		for _, item := range items {
			ui.Text(item).Style(s.Of(
				s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.4),
			))
		}
	}
	section("Environment", in.Env)
	section("Ports", in.Ports)
	mounts := in.Mounts
	if len(mounts) == 0 {
		mounts = in.Binds
	}
	section("Mounts", mounts)
	if len(in.Networks) > 0 {
		section("Networks", []string{strings.Join(in.Networks, ", ")})
	}
	if len(in.Labels) > 0 {
		labels := make([]string, 0, len(in.Labels))
		for key, value := range in.Labels {
			labels = append(labels, key+"="+value)
		}
		section("Labels", labels)
	}
	raw := prettyContainerJSON(in.RawJSON)
	if raw != "" {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6))).Children(func() {
			ui.Text("Raw JSON").Style(s.Of(
				s.Grow(1), s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			iui.IconButton("Copy inspect JSON", iui.CopyIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() {
					a.writeClipboard(raw)
					a.notify(iui.ToneSuccess, "Copied inspect JSON to clipboard")
				},
			})
		})
		block := ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Padding(10, 12), s.Radius(iui.RadiusMark), s.Background(p.Container),
		))
		block.Children(func() {
			ui.Text(raw).Style(s.Of(
				s.Font(uiFontMono), s.FontSize(10), s.TextColor(p.OnSurface), s.LineHeight(1.4),
			))
		})
	}
}

// containerExecDialog asks for the exec command (or confirms attach) and
// either opens a terminal session or runs the command once.
func (a *App) containerExecDialog(ds *containerDetailState) {
	p := a.colors
	appDialog(ds.execOpen, iui.DialogOptions{
		Title:     "Container command",
		MaxWidth:  520,
		MaxHeight: 620,
		OnClose:   func() { ds.execOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			attach := ds.execAttach.Get()
			interactive := ds.execInteractive.Get()
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
				if attach {
					ui.Text("Attach opens an interactive terminal attached to " + ds.container.Name + "'s main process.").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.OnSurface), s.LineHeight(1.45),
					))
				} else {
					iui.TextField(ds.execCommand, iui.FieldOptions{
						Label: "Command", Placeholder: "bash", Size: iui.FieldSmall,
					}).Style(s.Width(s.Fill))
					ui.Text("Quick commands").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
					row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true)))
					row.Children(func() {
						for _, quick := range []string{"bash", "sh", "rcon-cli"} {
							quick := quick
							iui.Button(quick, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { ds.execCommand.Set(quick) },
							})
						}
					})
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
						ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
							ui.Text("Interactive terminal").Style(s.Of(
								s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurface),
							))
							ui.Text("Run in a new terminal tab (needs SSH); turn off to capture the output here.").Style(s.Of(
								s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							))
						})
						iui.Switch(ds.execInteractive, iui.SwitchOptions{Label: "Interactive terminal"})
					})
					ui.Text(execModeHint(interactive)).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { ds.execOpen.Set(false) },
					})
					iui.Button("Run", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall,
						OnClick: func() { a.submitContainerExecDialog(ds) },
					})
				})
			})
		})
	})
}

func execModeHint(interactive bool) string {
	if interactive {
		return "The command opens in a new terminal tab with a real PTY."
	}
	return "The command runs once and its output is captured here."
}
