package app

import (
	"fmt"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// composeDetailView renders the drilled-in compose project: per-service
// status and actions, merged logs, the compose file view and editor, and the
// project-level lifecycle actions.
func (a *App) composeDetailView(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, ds *composeDetailState) {
	p := a.colors
	col := ui.Column().Style(s.Of(
		tabBodyMotion, s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
	))
	col.Children(func() {
		ui.Dynamic(func() {
			busy := ds.busy.Get()
			loading := ds.loading.Get()
			services := ds.services.Get()
			running := 0
			for _, svc := range services {
				if isContainerRunning(svc.Container.State) {
					running++
				}
			}
			bar := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.NoShrink(true),
			))
			bar.Children(func() {
				iui.IconButton("Back to containers", iui.ArrowBackIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { a.closeComposeDetail(db, ds) },
				})
				iui.FolderIcon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
				ui.Text(ds.project).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
				))
				iui.Chip(containerRuntimeLabel(ds.runtime) + " · " + containerScopeLabel(ds.scope))
				iui.Chip(fmt.Sprintf("%d/%d running", running, len(services)))
				if loading || busy != "" {
					a.appSpinner(14)
				}
				ui.Box().Style(s.Grow(1))
				iui.IconButton("Refresh compose project", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading || busy != "",
					OnClick: func() {
						a.loadComposeDetail(ds)
						a.loadComposeFile(ds)
					},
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
				for _, item := range []struct{ verb, label string }{
					{"up", "Start stack"},
					{"stop", "Stop stack"},
					{"restart", "Restart stack"},
					{"pull", "Pull stack"},
					{"recreate", "Recreate stack"},
					{"update", "Update stack"},
				} {
					item := item
					iui.Button(item.label, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestComposeDetailAction(ds, item.verb) },
					})
				}
				iui.Button("Edit compose file", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled || !containerSSHFallback(ds.srv),
					OnClick: func() { a.openComposeEditor(ds) },
				})
			})
		})
		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(12)))
				wrap.Children(func() {
					a.composeDetailOverview(ds)
					a.composeDetailTabs(ds)
				})
			})
		})
	})
	ui.Dynamic(func() {
		if ed := ds.editor.Get(); ed != nil {
			a.composeEditorDialog(ds)
		}
	})
}

func (a *App) composeDetailOverview(ds *composeDetailState) {
	p := a.colors
	loading := ds.loading.Get()
	loaded := ds.loaded.Get()
	errMsg := ds.errMsg.Get()
	services := ds.services.Get()
	a.containerCard("Overview", iui.InfoIcon, func() {
		iui.Chip(fmt.Sprintf("%d services", len(services)))
	}, func() {
		if loading && !loaded {
			ui.Row().Style(s.Of(s.Padding(20), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
				a.appSpinner(18)
				ui.Text("Loading compose project…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
			})
			return
		}
		if errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		fields := [][2]string{
			{"Project", ds.project},
			{"Directory", ds.directory},
			{"Runtime", containerRuntimeLabel(ds.runtime)},
			{"Scope", containerScopeLabel(ds.scope)},
		}
		if stack := ds.stack; len(stack.Files) > 0 {
			fields = append(fields, [2]string{"Files", strings.Join(stack.Files, ", ")})
		}
		for _, kv := range fields {
			if strings.TrimSpace(kv[1]) == "" {
				continue
			}
			a.containerKeyValue(kv[0], kv[1], kv[0] == "Project" || kv[0] == "Directory")
		}
	})
}

func (a *App) composeDetailTabs(ds *composeDetailState) {
	tab := ds.tab.Get()
	row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)))
	row.Children(func() {
		for _, item := range []struct{ key, label string }{
			{"services", "Services"},
			{"logs", "Merged logs"},
			{"file", "Compose file"},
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
	case "logs":
		a.composeDetailLogs(ds)
	case "file":
		a.composeDetailFile(ds)
	default:
		a.composeDetailServices(ds)
	}
}

func (a *App) composeDetailServices(ds *composeDetailState) {
	p := a.colors
	loading := ds.loading.Get()
	loaded := ds.loaded.Get()
	services := ds.services.Get()
	errMsg := ds.errMsg.Get()
	if loading && !loaded {
		ui.Row().Style(s.Of(s.Padding(20), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
			a.appSpinner(18)
			ui.Text("Loading services…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
		})
		return
	}
	if len(services) == 0 {
		iui.EmptyState(iui.EmptyStateOptions{
			Icon: iui.ToolsIcon, Title: "No service containers found",
			Body: firstNonEmptyString(errMsg, "The project has no containers running right now."),
			Action: func() {
				a.tonalButton("Refresh services", iui.RefreshIcon, func() { a.loadComposeDetail(ds) })
			},
		})
		return
	}
	if errMsg != "" {
		iui.Note(iui.ToneDanger, errMsg)
	}
	for _, svc := range services {
		svc := svc
		c := svc.Container
		row := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
			s.Radius(iui.RadiusMark), s.Background(p.Container),
		))
		row.Children(func() {
			icon := iui.StopIcon
			color := p.OnSurfaceVariant
			if isContainerPaused(c.State) {
				icon = iui.PauseCircleIcon
				color = p.Tertiary
			} else if isContainerRunning(c.State) {
				icon = iui.CheckCircleIcon
				color = p.Primary
			}
			icon.Element(16).Style(s.TextColor(color), s.NoShrink(true))
			info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
			info.Children(func() {
				ui.Text(c.Name).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
					s.NoWrap(true), s.Overflow(s.Clip),
				))
				meta := c.State
				if c.Status != "" {
					meta += " · " + c.Status
				}
				ui.Text(firstNonEmptyString(c.Image, "—") + " · " + meta).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(10), s.TextColor(p.OnSurfaceVariant),
					s.NoWrap(true), s.Overflow(s.Clip),
				))
			})
			iui.IconButton("Open "+c.Name, iui.ChevronRightIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() {
					a.openContainerDetailFromCompose(ds.srv, ds.m, ds.st, containerStateFor(ds.st), ds, svc)
				},
			})
			if isContainerPaused(c.State) {
				iui.IconButton("Unpause "+c.Name, iui.PlayCircleIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { a.requestComposeServiceAction(ds, svc, "unpause") },
				})
				iui.IconButton("Stop "+c.Name, iui.StopIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { a.requestComposeServiceAction(ds, svc, "stop") },
				})
			} else if isContainerRunning(c.State) {
				iui.IconButton("Stop "+c.Name, iui.StopIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { a.requestComposeServiceAction(ds, svc, "stop") },
				})
				iui.IconButton("Restart "+c.Name, iui.ResetIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { a.requestComposeServiceAction(ds, svc, "restart") },
				})
			} else {
				iui.IconButton("Start "+c.Name, iui.PlayCircleIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { a.requestComposeServiceAction(ds, svc, "start") },
				})
			}
			iui.IconButton("Delete "+c.Name, iui.DeleteIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestComposeServiceAction(ds, svc, "remove") },
			})
		})
	}
}

func (a *App) composeDetailLogs(ds *composeDetailState) {
	p := a.colors
	logs := ds.logs.Get()
	errMsg := ds.logsErr.Get()
	loading := ds.logsLoading.Get()
	tail := ds.logTail.Get()
	stamps := ds.logTimestamps.Get()
	following := ds.following.Get()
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
				OnClick: func() { a.setComposeLogTail(ds, option) },
			})
		}
		stampKind := iui.KindQuiet
		if stamps {
			stampKind = iui.KindPrimary
		}
		iui.Button("Timestamps", iui.ButtonOptions{
			Kind: stampKind, Size: iui.SizeXSmall,
			OnClick: func() { a.setComposeLogTimestamps(ds, !stamps) },
		})
		label := "Follow logs"
		if following {
			label = "Stop following"
		}
		iui.Button(label, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall,
			OnClick: func() { a.toggleComposeLogFollow(ds) },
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
		iui.IconButton("Refresh compose logs", iui.RefreshIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading,
			OnClick: func() { a.refreshComposeLogs(ds) },
		})
	})
	if errMsg != "" {
		iui.Note(iui.ToneDanger, errMsg)
	}
	block := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(iui.RadiusMark), s.Background(p.Container.Alpha(0.75)),
	))
	block.Children(func() {
		if strings.TrimSpace(logs) == "" {
			ui.Text("No merged log output yet. Use Follow logs or Refresh to read every service.").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
			))
			return
		}
		ui.Text(logs).Style(s.Of(
			s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.4),
		))
	})
}

func (a *App) composeDetailFile(ds *composeDetailState) {
	p := a.colors
	loading := ds.fileLoading.Get()
	errMsg := ds.fileErr.Get()
	file := ds.file.Get()
	header := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)))
	header.Children(func() {
		title := "Compose file"
		if file != nil {
			title = file.Name
		}
		ui.Text(title).Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
			s.NoWrap(true), s.Overflow(s.Clip),
		))
		if loading {
			a.appSpinner(14)
		}
		iui.Button("Edit compose file", iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall, Disabled: !containerSSHFallback(ds.srv),
			OnClick: func() { a.openComposeEditor(ds) },
		})
		iui.IconButton("Copy compose file", iui.CopyIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: file == nil || strings.TrimSpace(file.Content) == "",
			OnClick: func() {
				if file == nil {
					return
				}
				a.writeClipboard(file.Content)
				a.notify(iui.ToneSuccess, "Copied compose file to clipboard")
			},
		})
		iui.IconButton("Refresh compose file", iui.RefreshIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading,
			OnClick: func() { a.loadComposeFile(ds) },
		})
	})
	if loading && file == nil && errMsg == "" {
		ui.Row().Style(s.Of(s.Padding(20), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
			a.appSpinner(18)
			ui.Text("Reading compose file…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
		})
		return
	}
	if errMsg != "" {
		iui.Note(iui.ToneDanger, errMsg)
	}
	if file == nil {
		if errMsg == "" {
			ui.Text("No compose file was found in " + ds.directory + ".").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
			))
		}
		return
	}
	block := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(iui.RadiusMark), s.Background(p.Container),
	))
	block.Children(func() {
		ui.Text(file.Content).Style(s.Of(
			s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.45),
		))
	})
}

// openContainerDetailFromCompose drills from a compose service into its
// container, remembering the project so Back returns to it.
func (a *App) openContainerDetailFromCompose(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, cds *composeDetailState, svc composeService) {
	ds := newContainerDetailState(srv, m, st, svc.Env, svc.Container)
	ds.parentCompose = cds
	db.detail.Set(&containerDetailViewState{Kind: containerDetailKindContainer, Container: ds})
	a.loadContainerDetail(ds)
}
