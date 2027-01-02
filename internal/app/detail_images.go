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

func (a *App) detailImagesTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	db := imageStateFor(st)
	col := ui.Column().Style(s.Of(
		tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
	))
	col.Children(func() {
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true)))
		bar.Children(func() {
			ui.Text("Images").Style(s.Of(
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
				iui.IconButton("Refresh images", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					Disabled: db.loading.Get() || db.busy.Get() != "",
					OnClick:  func() { a.loadServerImages(srv, m, st) },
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
							ui.Text("Loading images…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && len(envs) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.ImageIcon, Title: "Images unavailable", Body: errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerImages(srv, m, st) })
							},
						})
						return
					}
					if !loaded {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.ImageIcon, Title: "Images not loaded",
							Body: "List Docker and Podman images from the daemon or over SSH.",
							Action: func() {
								a.tonalButton("Load images", iui.RefreshIcon, func() { a.loadServerImages(srv, m, st) })
							},
						})
						return
					}
					if errMsg != "" {
						iui.Note(iui.ToneDanger, errMsg)
					}
					if len(envs) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.ImageIcon, Title: "No container runtime found",
							Body: "Docker and Podman were not found on this host. Install a runtime to inspect images.",
							Action: func() {
								row := ui.Row().Style(s.Of(s.Gap(8), s.Justify(s.Center), s.Wrap(true)))
								row.Children(func() {
									a.tonalButton("Install Docker", iui.DownloadIcon, func() {
										a.requestRuntimeInstall(srv, st, "docker", db.busy, db.busyText, func() {
											a.loadServerImages(srv, m, st)
										})
									})
									a.tonalButton("Install Podman", iui.DownloadIcon, func() {
										a.requestRuntimeInstall(srv, st, "podman", db.busy, db.busyText, func() {
											a.loadServerImages(srv, m, st)
										})
									})
								})
							},
						})
						return
					}
					for _, env := range envs {
						a.imageEnvironmentCard(srv, m, st, db, env, busy)
					}
				})
			})
		})
	})
	a.imagePruneSheet(srv, m, st)
	a.imageActionSheet(srv, m, st)
}

func (a *App) imageEnvironmentCard(srv model.Server, m *serverMetric, st *serverDetailState, db *imageTabState, env maidcafe.ImageRuntimeListing, busy string) {
	p := a.colors
	scope := containerScopeForStore(env.Store)
	title := containerRuntimeLabel(env.Runtime) + " · " + containerScopeLabel(scope)
	pruneKey := "prune:" + env.Runtime + ":" + scope
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12), s.Gap(10),
		s.Radius(iui.RadiusControl), s.Background(p.ContainerHigh),
	))
	card.Children(func() {
		hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)))
		hdr.Children(func() {
			iui.ImageIcon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			ui.Text(title).Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(13),
				s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			if busy == pruneKey {
				a.appSpinner(14)
			}
			iui.Button("Prune images", iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy != "" || !env.Available,
				OnClick: func() { a.requestImagePrune(srv, m, st, env) },
			})
		})
		if env.Error != "" {
			iui.Note(iui.ToneDanger, env.Error)
			return
		}
		if !env.Available {
			ui.Text("This environment could not be listed.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		spec := fmt.Sprintf("%d images", len(env.Images))
		if unused := env.UnusedCount(); unused > 0 {
			spec += fmt.Sprintf(" · %d unused", unused)
		}
		ui.Text(spec).Style(s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
		if len(env.Images) == 0 {
			ui.Text("No images in this environment.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		for _, image := range env.Images {
			image := image
			row := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(6, 8), s.Gap(10), s.Align(s.Center),
				s.Radius(iui.RadiusMark),
				s.Hover(s.Background(p.ContainerHighest.Alpha(0.5))),
			))
			row.Children(func() {
				iui.ImageIcon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
				info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
				info.Children(func() {
					nameRow := ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center), s.Wrap(true)))
					nameRow.Children(func() {
						ui.Text(image.Reference()).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface),
							s.NoWrap(true), s.Overflow(s.Clip),
						))
						if image.IsDangling() {
							iui.Chip("dangling")
						}
						if image.Unused {
							iui.Chip("unused")
						}
						if status := imageUpdateStatus(db.updates.Get(), image); status != nil {
							iui.Chip(status.Label())
						}
					})
					meta := []string{image.ID}
					if image.Size != "" {
						meta = append(meta, image.Size)
					}
					if image.Created != "" {
						meta = append(meta, image.Created)
					}
					ui.Text(strings.Join(meta, " · ")).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						s.NoWrap(true), s.Overflow(s.Clip),
					))
				})
				if busy == imageActionKey(env, image) {
					a.appSpinner(16)
					return
				}
				iui.IconButton("Actions for "+image.Reference(), iui.MoreVerticalIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy != "",
					OnClick: func() { a.openImageActionSheet(st, env, image) },
				})
			})
		}
	})
}

// imagePruneSheet is the prune options sheet: counts, the -a/-f switches and a
// live command preview.
func (a *App) imagePruneSheet(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	db := imageStateFor(st)
	iui.SheetScaffold(db.pruneOpen, iui.SheetScaffoldOptions{
		Title:        "Prune images",
		Label:        "Prune images sheet",
		CloseLabel:   "Close prune sheet",
		HeightFactor: 0.62,
		OnClose:      func() { db.pruneOpen.Set(false) },
		Footer: func() {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center))).Children(func() {
				iui.Button("Cancel", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { db.pruneOpen.Set(false) },
				})
				iui.Button("Run prune", iui.ButtonOptions{
					Kind: iui.KindDanger, Size: iui.SizeSmall,
					OnClick: func() { a.submitImagePrune(srv, m, st) },
				})
			})
		},
	}, func() {
		ui.Dynamic(func() {
			env := db.pruneEnv.Get()
			if env == nil {
				return
			}
			allUnused := db.pruneAll.Get()
			force := db.pruneForce.Get()
			dangling, unusedTagged := imagePruneCounts(*env)
			scope := containerScopeForStore(env.Store)
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(8, 20, 16, 20), s.Gap(10))).Children(func() {
				ui.Text(fmt.Sprintf("Remove unused %s images from %s · %s on %s.", env.Runtime, containerRuntimeLabel(env.Runtime), containerScopeLabel(scope), srv.Name)).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
				))
				counts := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true)))
				counts.Children(func() {
					iui.Chip(fmt.Sprintf("%d dangling", dangling))
					iui.Chip(fmt.Sprintf("%d unused tagged", unusedTagged))
				})
				info := "Removes dangling (untagged) images only; tagged images stay."
				if allUnused {
					info = "Removes every image no container uses, including tagged ones."
				}
				ui.Text(info).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
				))
				rowSwitch := func(label, helper string, sig *ui.Signal[bool]) {
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10))).Children(func() {
						ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
							ui.Text(label).Style(s.Of(s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurface)))
							ui.Text(helper).Style(s.Of(s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant)))
						})
						iui.Switch(sig, iui.SwitchOptions{Label: label})
					})
				}
				rowSwitch("All unused images", "Equivalent to -a: include tagged images no container uses.", db.pruneAll)
				rowSwitch("Force", "Equivalent to -f: never prompt; required for non-interactive SSH.", db.pruneForce)
				ui.Text("Command preview").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
				))
				preview := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Padding(10), s.Radius(iui.RadiusMark), s.Background(p.Container),
				))
				preview.Children(func() {
					ui.Text(imagePrunePreview(env.Runtime, force, allUnused)).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface),
					))
				})
			})
		})
	})
}

// imageActionSheet lists one image's details and its actions (remove).
func (a *App) imageActionSheet(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	db := imageStateFor(st)
	iui.SheetScaffold(db.actionOpen, iui.SheetScaffoldOptions{
		Title:        "Image actions",
		Label:        "Image actions sheet",
		CloseLabel:   "Close image actions",
		HeightFactor: 0.5,
		OnClose:      func() { db.actionOpen.Set(false) },
		Footer: func() {
			ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center))).Children(func() {
				iui.Button("Close", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: func() { db.actionOpen.Set(false) },
				})
				iui.Button("Remove image", iui.ButtonOptions{
					Kind: iui.KindDanger, Size: iui.SizeSmall,
					OnClick: func() {
						env := db.actionEnv.Peek()
						image := db.actionImage.Peek()
						db.actionOpen.Set(false)
						if env == nil || image == nil {
							return
						}
						a.requestImageRemove(srv, m, st, *env, *image)
					},
				})
			})
		},
	}, func() {
		ui.Dynamic(func() {
			env := db.actionEnv.Get()
			image := db.actionImage.Get()
			if env == nil || image == nil {
				return
			}
			scope := containerScopeForStore(env.Store)
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(8, 20, 16, 20), s.Gap(8))).Children(func() {
				ui.Text(image.Reference()).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
				))
				chips := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true)))
				chips.Children(func() {
					iui.Chip(containerRuntimeLabel(env.Runtime) + " · " + containerScopeLabel(scope))
					if image.IsDangling() {
						iui.Chip("dangling")
					}
					if image.Unused {
						iui.Chip("unused")
					}
					if status := imageUpdateStatus(db.updates.Get(), *image); status != nil {
						iui.Chip(status.Label())
					}
				})
				meta := []string{"ID " + image.ID}
				if image.Size != "" {
					meta = append(meta, image.Size)
				}
				if image.Created != "" {
					meta = append(meta, image.Created)
				}
				ui.Text(strings.Join(meta, " · ")).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
				))
				ui.Text("Removing an image runs " + env.Runtime + " rmi in the " + containerScopeLabel(scope) + " environment.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
				))
			})
		})
	})
}
