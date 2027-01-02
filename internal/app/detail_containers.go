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
					tone := iui.ToneNeutral
					icon := iui.TerminalIcon
					if src == "MaidCafe" {
						tone = iui.TonePrimary
						icon = iui.CloudIcon
					}
					a.containerStatusBadge(src, tone, icon)
				}
			})
			ui.Box().Style(s.Grow(1))
			ui.Dynamic(func() {
				if text := db.busyText.Get(); text != "" {
					ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center))).Children(func() {
						a.appSpinner(14)
						ui.Text(text).Style(s.Of(s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true)))
					})
				}
				a.containerIconBtn("Refresh containers", iui.RefreshIcon, iui.ToneNeutral,
					db.loading.Get() || db.busy.Get() != "",
					func() { a.loadServerContainers(srv, m, st) },
				)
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

func (a *App) containerToneColors(tone iui.Tone) (fg, bg, softBg s.Color) {
	p := a.colors
	switch tone {
	case iui.ToneSuccess:
		return p.Success, p.SuccessContainer, p.SuccessContainer.Alpha(0.65)
	case iui.ToneWarning:
		return p.Warning, p.WarningContainer, p.WarningContainer.Alpha(0.65)
	case iui.ToneDanger:
		return p.OnErrorContainer, p.ErrorContainer, p.ErrorContainer.Alpha(0.60)
	case iui.TonePrimary, iui.ToneInfo:
		return p.OnPrimaryContainer, p.PrimaryContainer, p.PrimaryContainer.Alpha(0.72)
	default:
		return p.OnSurfaceVariant, p.ContainerHighest, s.Transparent
	}
}

func (a *App) containerStatusBadge(label string, tone iui.Tone, icon iui.Icon) ui.Element {
	fg, bg, _ := a.containerToneColors(tone)
	el := ui.Box().Style(s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
		s.Width(s.Fit), s.NoShrink(true),
		s.Radius(radiusPill), s.Padding(2, 8),
		s.Background(bg), s.TextColor(fg),
		s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Medium),
		s.NoWrap(true),
	))
	el.Children(func() {
		if !icon.Empty() {
			icon.Element(12).Style(s.NoShrink(true))
		}
		ui.Text(label)
	})
	return el
}

func (a *App) containerIconTile(icon iui.Icon, tone iui.Tone, size float32) ui.Element {
	fg, bg, _ := a.containerToneColors(tone)
	iconSize := float32(16)
	if size >= 34 {
		iconSize = 18
	} else if size <= 24 {
		iconSize = 14
	}
	el := ui.Box().Style(s.Of(
		s.Width(size), s.Height(size), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.Radius(radiusSm), s.Background(bg), s.TextColor(fg),
	))
	el.Children(func() {
		icon.Element(iconSize).Style(s.NoShrink(true))
	})
	return el
}

func (a *App) containerIconBtn(label string, icon iui.Icon, tone iui.Tone, disabled bool, onClick func()) ui.Element {
	p := a.colors
	fg, bg, softBg := a.containerToneColors(tone)
	hoverFg := fg
	if tone == iui.ToneNeutral {
		hoverFg = p.OnSurface
	}
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
		controlMotion,
		s.Width(30), s.Height(30), s.Padding(0), s.NoShrink(true),
		s.Radius(radiusSm), s.Align(s.Center), s.Justify(s.Center),
		s.Background(softBg), s.TextColor(fg),
		s.Hover(s.Background(bg), s.TextColor(hoverFg)),
		s.Pressed(s.Background(bg), s.Y(1)),
		s.Disabled(s.Opacity(0.45)),
	))
	if disabled {
		btn.Disabled(true)
	}
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		icon.Element(16).Style(s.NoShrink(true))
	})
	return btn
}

func (a *App) containerMenuBtn(label string, disabled bool, build func(m *ui.Menu)) ui.Element {
	p := a.colors
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
		controlMotion,
		s.Width(30), s.Height(30), s.Padding(0), s.NoShrink(true),
		s.Radius(radiusSm), s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Transparent), s.TextColor(p.OnSurfaceVariant),
		s.Hover(s.Background(p.ContainerHighest), s.TextColor(p.OnSurface)),
		s.Pressed(s.Background(p.ContainerHighest), s.Y(1)),
		s.Disabled(s.Opacity(0.45)),
	))
	if disabled {
		btn.Disabled(true)
	} else if build != nil {
		btn.Menu(func(m *ui.Menu) {
			m.Style(iui.DropdownPanelStyle(1, 0))
			build(m)
		})
	}
	btn.Children(func() {
		iui.MoreVerticalIcon.Element(16).Style(s.NoShrink(true))
	})
	return btn
}

func (a *App) containerPillBtn(label string, icon iui.Icon, tone iui.Tone, disabled bool, onClick func()) ui.Element {
	p := a.colors
	fg, bg, softBg := a.containerToneColors(tone)
	restBg := softBg
	hoverBg := bg
	hoverFg := fg
	if tone == iui.ToneNeutral {
		restBg = p.ContainerHighest.Alpha(0.55)
		hoverBg = p.ContainerHighest
		hoverFg = p.OnSurface
		fg = p.OnSurface
	} else {
		restBg = softBg
		hoverBg = blend(fg, bg, 0.08)
	}
	btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
		controlMotion,
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
		s.Height(30), s.Padding(0, 10), s.NoShrink(true),
		s.Radius(radiusSm), s.Background(restBg), s.TextColor(fg),
		s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Medium), s.LineHeight(1.2),
		s.NoWrap(true),
		s.Hover(s.Background(hoverBg), s.TextColor(hoverFg)),
		s.Pressed(s.Background(hoverBg), s.Y(1)),
		s.Disabled(s.Opacity(0.45)),
	))
	if disabled {
		btn.Disabled(true)
	}
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		if !icon.Empty() {
			icon.Element(15).Style(s.NoShrink(true))
		}
		ui.Text(label)
	})
	return btn
}

func (a *App) containerActionDivider() {
	p := a.colors
	ui.Box().Style(s.Of(
		s.Width(1), s.Height(18), s.NoShrink(true),
		s.Background(p.OutlineVariant.Alpha(0.75)),
	))
}

func (a *App) containerCard(title string, icon iui.Icon, trailing func(), body func()) ui.Element {
	p := a.colors
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12, 14), s.Gap(10),
		s.Radius(radiusMd), s.Background(p.ContainerHigh),
	))
	card.Children(func() {
		hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
		hdr.Children(func() {
			a.containerIconTile(icon, iui.TonePrimary, 26)
			ui.Text(title).Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(13),
				s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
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
		if len(stacks.Stacks) > 0 {
			healthy := 0
			for _, stack := range stacks.Stacks {
				if stack.IsHealthy() {
					healthy++
				}
			}
			tone := iui.ToneNeutral
			if healthy == len(stacks.Stacks) {
				tone = iui.ToneSuccess
			} else if healthy > 0 {
				tone = iui.ToneWarning
			}
			a.containerStatusBadge(fmt.Sprintf("%d/%d healthy", healthy, len(stacks.Stacks)), tone, iui.Icon{})
		}
		a.containerPillBtn("Scan stacks", iui.SearchIcon, iui.TonePrimary, busy != "", func() {
			a.requestComposeScan(srv, m, st)
		})
	}, func() {
		if len(stacks.Stacks) == 0 {
			ui.Text("No compose stacks assigned. Scan the host to find compose projects.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		for _, stack := range stacks.Stacks {
			stack := stack
			disabled := busy != ""
			healthy := stack.IsHealthy()
			partial := !healthy && stack.Running > 0
			statusTone := iui.ToneNeutral
			statusIcon := iui.StopIcon
			health := "not running"
			if healthy {
				statusTone = iui.ToneSuccess
				statusIcon = iui.CheckCircleIcon
				health = "healthy"
			} else if partial {
				statusTone = iui.ToneWarning
				statusIcon = iui.HourglassTopIcon
				health = fmt.Sprintf("%d/%d running", stack.Running, stack.Total)
			} else if stack.Total > 0 {
				health = fmt.Sprintf("0/%d running", stack.Total)
			}

			buildStackMenu := func(menu *ui.Menu) {
				menu.Item("Pull image").Disabled(disabled).OnClick(func() {
					a.requestComposeStackAction(srv, m, st, stack, "pull")
				})
				menu.Item("Recreate stack").Disabled(disabled).OnClick(func() {
					a.requestComposeStackAction(srv, m, st, stack, "recreate")
				})
				if stack.Running > 0 {
					menu.Item("Start stack").Disabled(disabled).OnClick(func() {
						a.requestComposeStackAction(srv, m, st, stack, "up")
					})
				} else {
					menu.Item("Restart stack").Disabled(disabled).OnClick(func() {
						a.requestComposeStackAction(srv, m, st, stack, "restart")
					})
					menu.Item("Stop stack").Disabled(disabled).OnClick(func() {
						a.requestComposeStackAction(srv, m, st, stack, "stop")
					})
				}
				menu.Separator()
				menu.Item("Open details").OnClick(func() {
					a.openComposeDetail(srv, m, st, db, stack, "", "root")
				})
				menu.Separator()
				menu.Item("Unassign stack").Danger().Disabled(disabled).OnClick(func() {
					a.requestUnassignComposeStack(srv, m, st, stack)
				})
			}

			group := ui.Row().Style(s.Of(
				controlMotion,
				s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
				s.Radius(radiusSm), s.Background(p.Container),
				s.Hover(s.Background(blend(p.OnSurface, p.Container, 0.04))),
			))
			group.ContextMenu(buildStackMenu)
			group.Children(func() {
				a.containerIconTile(statusIcon, statusTone, 34)
				info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(3), s.Overflow(s.Clip)))
				info.Children(func() {
					header := ui.Row().Style(s.Of(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
					header.Children(func() {
						ui.Text(stack.Project).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
							s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						))
						a.containerStatusBadge(health, statusTone, iui.Icon{})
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
					} else if len(stack.Services) > 0 {
						meta = append(meta, strings.Join(stack.Services, ", "))
					}
					if len(meta) > 0 {
						ui.Text(strings.Join(meta, " · ")).Style(s.Of(
							s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
							s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						))
					}
				})
				actions := ui.Row().Style(s.Of(s.Gap(4), s.Align(s.Center), s.NoShrink(true)))
				actions.Children(func() {
					if busy == "stack:"+stack.Project {
						a.appSpinner(16)
						return
					}
					if stack.Running > 0 {
						a.containerIconBtn("Restart "+stack.Project, iui.ResetIcon, iui.ToneWarning, disabled, func() {
							a.requestComposeStackAction(srv, m, st, stack, "restart")
						})
						a.containerIconBtn("Stop "+stack.Project, iui.StopIcon, iui.ToneDanger, disabled, func() {
							a.requestComposeStackAction(srv, m, st, stack, "stop")
						})
					} else {
						a.containerIconBtn("Start "+stack.Project, iui.PlayArrowFillIcon, iui.ToneSuccess, disabled, func() {
							a.requestComposeStackAction(srv, m, st, stack, "up")
						})
					}
					a.containerIconBtn("Update "+stack.Project, iui.UploadIcon, iui.TonePrimary, disabled, func() {
						a.requestComposeStackAction(srv, m, st, stack, "update")
					})
					a.containerMenuBtn("More actions for "+stack.Project, disabled, buildStackMenu)
					a.containerIconBtn("Open "+stack.Project, iui.ChevronRightIcon, iui.ToneNeutral, false, func() {
						a.openComposeDetail(srv, m, st, db, stack, "", "root")
					})
				})
			})
		}
	})
}

func (a *App) containerEnvironmentCard(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, env containerEnvironment, updates *maidcafe.ContainerUpdates, busy string) {
	p := a.colors
	title := containerRuntimeLabel(env.Runtime) + " · " + containerScopeLabel(env.Scope)
	a.containerCard(title, iui.DnsIcon, func() {
		running := 0
		for _, c := range env.Containers {
			if isContainerRunning(c.State) {
				running++
			}
		}
		tone := iui.ToneNeutral
		if len(env.Containers) > 0 && running == len(env.Containers) {
			tone = iui.ToneSuccess
		} else if running > 0 {
			tone = iui.ToneWarning
		}
		label := fmt.Sprintf("%d", len(env.Containers))
		if len(env.Containers) > 0 {
			label = fmt.Sprintf("%d/%d running", running, len(env.Containers))
		}
		a.containerStatusBadge(label, tone, iui.Icon{})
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
				s.Width(s.Fill), s.Gap(4), s.Padding(8), s.Radius(radiusSm), s.Background(p.Container),
			))
			group.Children(func() {
				header := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(2, 4)))
				header.Children(func() {
					iui.FolderIcon.Element(15).Style(s.TextColor(p.Primary), s.NoShrink(true))
					ui.Text(project).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
					))
					a.containerStatusBadge(fmt.Sprintf("%d", len(projects[project])), iui.ToneNeutral, iui.Icon{})
					ui.Box().Style(s.Grow(1))
					a.containerIconBtn("Open "+project, iui.ChevronRightIcon, iui.ToneNeutral, false, func() {
						project := project
						stack := maidcafe.ComposeStack{Project: project}
						for _, c := range projects[project] {
							stack.Containers = append(stack.Containers, maidcafe.ComposeStackContainer{
								ID: c.ID, Name: c.Name, Image: c.Image, State: c.State, Runtime: env.Runtime,
							})
						}
						a.openComposeDetail(srv, m, st, db, stack, env.Runtime, env.Scope)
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
	paused := isContainerPaused(c.State)
	running := isContainerRunning(c.State)
	isDaemon := db.source.Get() == "MaidCafe"
	var updateStatus *maidcafe.ContainerUpdateStatus
	if updates != nil {
		if status := updates.ForContainer(c.ID, c.Name); status != nil && status.HasUpdate() {
			updateStatus = status
		}
	}
	disabled := busy != ""

	buildContainerMenu := func(menu *ui.Menu) {
		if isDaemon {
			menu.Item("Check update").Disabled(disabled).OnClick(func() {
				a.requestContainerUpdateCheck(srv, m, st, c)
			})
			if updateStatus != nil {
				menu.Item("Pull image").Disabled(disabled).OnClick(func() {
					a.requestContainerUpdateAction(srv, m, st, c, "pull")
				})
				menu.Item("Update container").Disabled(disabled).OnClick(func() {
					a.requestContainerUpdateAction(srv, m, st, c, "update")
				})
			}
			menu.Separator()
		}
		if running && !paused {
			menu.Item("Pause").Disabled(disabled).OnClick(func() {
				a.requestContainerAction(srv, m, st, env, c, "pause")
			})
			menu.Item("Kill").Danger().Disabled(disabled).OnClick(func() {
				a.requestContainerAction(srv, m, st, env, c, "kill")
			})
			menu.Separator()
		}
		menu.Item("Open details").OnClick(func() {
			a.openContainerDetail(srv, m, st, db, env, c)
		})
		menu.Separator()
		menu.Item("Delete container").Danger().Disabled(disabled).OnClick(func() {
			a.requestContainerAction(srv, m, st, env, c, "remove")
		})
	}

	row := ui.Row().Style(s.Of(
		controlMotion,
		s.Width(s.Fill), s.Padding(6, 8), s.Gap(10), s.Align(s.Center),
		s.Radius(radiusSm),
		s.Hover(s.Background(p.ContainerHighest.Alpha(0.55))),
	))
	row.ContextMenu(buildContainerMenu)
	row.Children(func() {
		stateTone := iui.ToneNeutral
		stateIcon := iui.StopIcon
		if paused {
			stateTone = iui.ToneWarning
			stateIcon = iui.PauseCircleIcon
		} else if running {
			stateTone = iui.ToneSuccess
			stateIcon = iui.CheckCircleIcon
		}
		a.containerIconTile(stateIcon, stateTone, 28)
		info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)))
		info.Children(func() {
			nameLine := ui.Row().Style(s.Of(s.Width(s.Fill), s.MinWidth(0), s.Gap(6), s.Align(s.Center), s.Wrap(true)))
			nameLine.Children(func() {
				ui.Text(c.Name).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
					s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
				))
				if updateStatus != nil {
					a.containerStatusBadge(updateStatus.Label(), iui.ToneWarning, iui.DownloadIcon)
				}
			})
			meta := c.State
			if c.Status != "" {
				meta += " · " + c.Status
			}
			sub := meta + " · " + c.Image + " · " + c.ID
			ui.Text(sub).Style(s.Of(
				s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
				s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
			))
		})
		actions := ui.Row().Style(s.Of(s.Gap(4), s.Align(s.Center), s.NoShrink(true)))
		actions.Children(func() {
			if busy == key || busy == "container:"+c.ID || busy == "update:"+c.ID {
				a.appSpinner(16)
				return
			}
			if isDaemon && updateStatus != nil {
				a.containerIconBtn("Update "+c.Name, iui.UploadIcon, iui.TonePrimary, disabled, func() {
					a.requestContainerUpdateAction(srv, m, st, c, "update")
				})
			}
			if paused {
				a.containerIconBtn("Unpause "+c.Name, iui.PlayCircleIcon, iui.ToneSuccess, disabled, func() {
					a.requestContainerAction(srv, m, st, env, c, "unpause")
				})
				a.containerIconBtn("Stop "+c.Name, iui.StopIcon, iui.ToneDanger, disabled, func() {
					a.requestContainerAction(srv, m, st, env, c, "stop")
				})
			} else if running {
				a.containerIconBtn("Restart "+c.Name, iui.ResetIcon, iui.ToneWarning, disabled, func() {
					a.requestContainerAction(srv, m, st, env, c, "restart")
				})
				a.containerIconBtn("Stop "+c.Name, iui.StopIcon, iui.ToneDanger, disabled, func() {
					a.requestContainerAction(srv, m, st, env, c, "stop")
				})
			} else {
				a.containerIconBtn("Start "+c.Name, iui.PlayArrowFillIcon, iui.ToneSuccess, disabled, func() {
					a.requestContainerAction(srv, m, st, env, c, "start")
				})
			}
			a.containerMenuBtn("More actions for "+c.Name, disabled, buildContainerMenu)
			a.containerIconBtn("Open "+c.Name, iui.ChevronRightIcon, iui.ToneNeutral, false, func() {
				a.openContainerDetail(srv, m, st, db, env, c)
			})
		})
	})
}
