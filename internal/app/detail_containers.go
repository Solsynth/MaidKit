package app

import (
	"fmt"
	"strings"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) detailContainersTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	db := containerStateFor(st)
	ui.Dynamic(func() {
		if view := db.detail.Get(); view != nil {
			if view.Kind == containerDetailKindCompose && view.Compose != nil {
				a.composeDetailView(srv, m, st, db, view.Compose)
				return
			}
			if view.Container != nil {
				a.containerDetailView(srv, m, st, db, view.Container)
				return
			}
		}
		a.containerListView(srv, m, st, db)
	})
	a.composeScanDialog(srv, m, st)
}

func (a *App) containerListView(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState) {
	p := a.colors
	col := ui.Column().Style(s.Of(
		tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
	))
	col.Children(func() {
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true)))
		bar.Children(func() {
			ui.Text("Containers").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			ui.Dynamic(func() {
				if src := db.source.Get(); src != "" {
					iui.Chip(src)
				}
				if text := db.busyText.Get(); text != "" {
					ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center))).Children(func() {
						a.appSpinner(14)
						ui.Text(text).Style(s.Of(s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true)))
					})
				}
				iui.IconButton("Refresh containers", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					Disabled: db.loading.Get() || db.busy.Get() != "",
					OnClick:  func() { a.loadServerContainers(srv, m, st) },
				})
			})
		})
		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				loading := db.loading.Get()
				loaded := db.loaded.Get()
				errMsg := db.errMsg.Get()
				envs := db.envs.Get()
				busy := db.busy.Get()

				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(12)))
				wrap.Children(func() {
					if loading && !loaded {
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							a.appSpinner(18)
							ui.Text("Loading containers…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && len(envs) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.ToolsIcon, Title: "Containers unavailable", Body: errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerContainers(srv, m, st) })
							},
						})
						return
					}
					if !loaded {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.ToolsIcon, Title: "Containers not loaded",
							Body: "List Docker and Podman containers from the daemon or over SSH.",
							Action: func() {
								a.tonalButton("Load containers", iui.RefreshIcon, func() { a.loadServerContainers(srv, m, st) })
							},
						})
						return
					}
					if errMsg != "" {
						iui.Note(iui.ToneDanger, errMsg)
					}
					if len(envs) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.ToolsIcon, Title: "No container runtime found",
							Body: "Docker and Podman were not found on this host. Install a runtime to manage containers.",
							Action: func() {
								row := ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.Center), s.Wrap(true)))
								row.Children(func() {
									a.tonalButton("Install Docker", iui.DownloadIcon, func() {
										a.requestRuntimeInstall(srv, st, "docker", db.busy, db.busyText, func() {
											a.loadServerContainers(srv, m, st)
										})
									})
									a.tonalButton("Install Podman", iui.DownloadIcon, func() {
										a.requestRuntimeInstall(srv, st, "podman", db.busy, db.busyText, func() {
											a.loadServerContainers(srv, m, st)
										})
									})
								})
							},
						})
						return
					}

					// Compose stacks (daemon-managed projects).
					if db.source.Get() == "MaidCafe" {
						if stacks := db.stacks.Get(); stacks != nil {
							a.containerStacksCard(srv, m, st, db, *stacks, busy)
						}
					}

					updates := db.updates.Get()
					for _, env := range envs {
						env := env
						a.containerEnvironmentCard(srv, m, st, db, env, updates, busy)
					}
				})
			})
		})
	})
}

func (a *App) containerCard(title string, icon iui.Icon, trailing func(), body func()) ui.Element {
	p := a.colors
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12), s.Gap(10),
		s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
	))
	card.Children(func() {
		hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
		hdr.Children(func() {
			icon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			ui.Text(title).Style(s.Of(
				s.Grow(1), s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if trailing != nil {
				trailing()
			}
		})
		body()
	})
	return card
}

func (a *App) containerStacksCard(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, stacks maidcafe.ComposeStacksSnapshot, busy string) {
	p := a.colors
	a.containerCard("Compose stacks", iui.FolderIcon, func() {
		iui.Button("Scan stacks", iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy != "",
			OnClick: func() { a.requestComposeScan(srv, m, st) },
		})
	}, func() {
		if len(stacks.Stacks) == 0 {
			ui.Text("No compose stacks assigned. Scan the host to find compose projects.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		for _, stack := range stacks.Stacks {
			stack := stack
			group := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Gap(4), s.Padding(10), s.Radius(iui.RadiusMark), s.Background(p.Container),
			))
			group.Children(func() {
				header := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
				header.Children(func() {
					ui.Text(stack.Project).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
					))
					health := "not running"
					if stack.IsHealthy() {
						health = "healthy"
					} else if stack.Running > 0 || stack.Total > 0 {
						health = fmt.Sprintf("%d/%d running", stack.Running, stack.Total)
					}
					iui.Chip(health)
					if len(stack.Services) > 0 {
						ui.Text(strings.Join(stack.Services, ", ")).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							s.NoWrap(true), s.Overflow(s.Clip),
						))
					}
					iui.IconButton("Open "+stack.Project, iui.ChevronRightIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() {
							a.openComposeDetail(srv, m, st, db, stack, "", "root")
						},
					})
				})
				meta := []string{}
				if stack.Directory != "" {
					meta = append(meta, stack.Directory)
				}
				if len(stack.Containers) > 0 {
					names := make([]string, 0, len(stack.Containers))
					for _, c := range stack.Containers {
						names = append(names, c.Name)
					}
					meta = append(meta, strings.Join(names, ", "))
				}
				if len(meta) > 0 {
					ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
				}
				actions := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)))
				actions.Children(func() {
					if busy == "stack:"+stack.Project {
						a.appSpinner(14)
						return
					}
					disabled := busy != ""
					for _, item := range []struct{ verb, label string }{
						{"update", "Update " + stack.Project},
						{"pull", "Pull " + stack.Project},
						{"up", "Start " + stack.Project},
						{"stop", "Stop " + stack.Project},
						{"restart", "Restart " + stack.Project},
						{"recreate", "Recreate " + stack.Project},
					} {
						item := item
						iui.Button(item.label, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
							OnClick: func() { a.requestComposeStackAction(srv, m, st, stack, item.verb) },
						})
					}
					iui.Button("Unassign "+stack.Project, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestUnassignComposeStack(srv, m, st, stack) },
					})
				})
			})
		}
	})
}

func (a *App) containerEnvironmentCard(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, env containerEnvironment, updates *maidcafe.ContainerUpdates, busy string) {
	p := a.colors
	title := containerRuntimeLabel(env.Runtime) + " · " + containerScopeLabel(env.Scope)
	a.containerCard(title, iui.ToolsIcon, func() {
		iui.Chip(fmt.Sprintf("%d", len(env.Containers)))
	}, func() {
		if env.Error != "" {
			iui.Note(iui.ToneDanger, env.Error)
			return
		}
		if !env.Available {
			ui.Text("This environment could not be listed.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		if len(env.Containers) == 0 {
			ui.Text("No containers in this environment.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		// Group compose-managed containers into project rows inside the
		// environment; standalone containers stay on their own.
		var order []string
		projects := map[string][]maidcafe.Container{}
		var standalone []maidcafe.Container
		for _, c := range env.Containers {
			if strings.TrimSpace(c.ComposeProject) == "" {
				standalone = append(standalone, c)
				continue
			}
			if _, ok := projects[c.ComposeProject]; !ok {
				order = append(order, c.ComposeProject)
			}
			projects[c.ComposeProject] = append(projects[c.ComposeProject], c)
		}
		for _, project := range order {
			group := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Gap(2), s.Padding(8), s.Radius(iui.RadiusMark), s.Background(p.Container),
			))
			group.Children(func() {
				header := ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center)))
				header.Children(func() {
					iui.FolderIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
					ui.Text(project).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
					))
					iui.Chip(fmt.Sprintf("%d", len(projects[project])))
					iui.IconButton("Open "+project, iui.ChevronRightIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() {
							project := project
							stack := maidcafe.ComposeStack{Project: project}
							for _, c := range projects[project] {
								stack.Containers = append(stack.Containers, maidcafe.ComposeStackContainer{
									ID: c.ID, Name: c.Name, Image: c.Image, State: c.State, Runtime: env.Runtime,
								})
							}
							a.openComposeDetail(srv, m, st, db, stack, env.Runtime, env.Scope)
						},
					})
				})
				for _, c := range projects[project] {
					a.containerRow(srv, m, st, db, env, c, updates, busy)
				}
			})
		}
		for _, c := range standalone {
			a.containerRow(srv, m, st, db, env, c, updates, busy)
		}
	})
}

func (a *App) containerRow(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, env containerEnvironment, c maidcafe.Container, updates *maidcafe.ContainerUpdates, busy string) {
	p := a.colors
	key := containerActionKey(env, c)
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Padding(6, 8), s.Gap(10), s.Align(s.Center),
		s.Radius(iui.RadiusMark),
		s.Hover(s.Background(p.ContainerHighest.Alpha(0.5))),
	))
	row.Children(func() {
		stateColor := p.OnSurfaceVariant
		stateIcon := iui.StopIcon
		if isContainerPaused(c.State) {
			stateColor = p.Tertiary
			stateIcon = iui.PauseCircleIcon
		} else if isContainerRunning(c.State) {
			stateColor = p.Primary
			stateIcon = iui.CheckCircleIcon
		}
		stateIcon.Element(16).Style(s.TextColor(stateColor), s.NoShrink(true))
		info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
		info.Children(func() {
			nameLine := ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center), s.Wrap(true)))
			nameLine.Children(func() {
				ui.Text(c.Name).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface),
					s.NoWrap(true), s.Overflow(s.Clip),
				))
				meta := c.State
				if c.Status != "" {
					meta += " · " + c.Status
				}
				if c.ComposeProject != "" {
					meta += " · " + c.ComposeProject
				}
				ui.Text(meta).Style(s.Of(
					s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(11),
					s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
				))
			})
			ui.Text(c.Image + " · " + c.ID).Style(s.Of(
				s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
				s.NoWrap(true), s.Overflow(s.Clip),
			))
			if updates != nil {
				if status := updates.ForContainer(c.ID, c.Name); status != nil && status.HasUpdate() {
					iui.Chip(status.Label())
				}
			}
		})
		iui.IconButton("Open "+c.Name, iui.ChevronRightIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall,
			OnClick: func() { a.openContainerDetail(srv, m, st, db, env, c) },
		})
		if busy == key || busy == "container:"+c.ID || busy == "update:"+c.ID {
			a.appSpinner(16)
			return
		}
		if updates != nil {
			if status := updates.ForContainer(c.ID, c.Name); status != nil && status.HasUpdate() {
				if db.source.Get() == "MaidCafe" {
					iui.IconButton("Pull image for "+c.Name, iui.DownloadIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { a.requestContainerUpdateAction(srv, m, st, c, "pull") },
					})
					iui.IconButton("Update "+c.Name, iui.UploadIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { a.requestContainerUpdateAction(srv, m, st, c, "update") },
					})
				}
			}
		}
		if db.source.Get() == "MaidCafe" {
			iui.IconButton("Check update for "+c.Name, iui.SyncIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestContainerUpdateCheck(srv, m, st, c) },
			})
		}
		if isContainerPaused(c.State) {
			iui.IconButton("Unpause "+c.Name, iui.PlayCircleIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestContainerAction(srv, m, st, env, c, "unpause") },
			})
			iui.IconButton("Stop "+c.Name, iui.StopIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestContainerAction(srv, m, st, env, c, "stop") },
			})
		} else if isContainerRunning(c.State) {
			iui.IconButton("Stop "+c.Name, iui.StopIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestContainerAction(srv, m, st, env, c, "stop") },
			})
			iui.IconButton("Restart "+c.Name, iui.ResetIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestContainerAction(srv, m, st, env, c, "restart") },
			})
			iui.IconButton("Pause "+c.Name, iui.PauseIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestContainerAction(srv, m, st, env, c, "pause") },
			})
			iui.IconButton("Kill "+c.Name, iui.BlockIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestContainerAction(srv, m, st, env, c, "kill") },
			})
		} else {
			iui.IconButton("Start "+c.Name, iui.PlayCircleIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() { a.requestContainerAction(srv, m, st, env, c, "start") },
			})
		}
		iui.IconButton("Delete "+c.Name, iui.DeleteIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall,
			OnClick: func() { a.requestContainerAction(srv, m, st, env, c, "remove") },
		})
	})
}
