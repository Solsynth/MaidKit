package app

import (
	"fmt"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func deploymentKindIcon(kind model.DeploymentResourceKind) iui.Icon {
	switch kind {
	case model.DeploymentResourceServer:
		return iui.DnsIcon
	case model.DeploymentResourceServerFolder:
		return iui.FolderIcon
	case model.DeploymentResourceCompose:
		return iui.GridIcon
	case model.DeploymentResourceContainer:
		return iui.PlugIcon
	case model.DeploymentResourceWebServer:
		return iui.GlobeIcon
	case model.DeploymentResourceFirewallRule:
		return iui.SecurityIcon
	case model.DeploymentResourceSystemdService:
		return iui.SettingsIcon
	case model.DeploymentResourceDatabase:
		return iui.CloudIcon
	default:
		return iui.MoreHorizIcon
	}
}

// projectsPage is the Deployment projects workspace tab: either the catalog
// of project cards or the selected project's resource detail.
func (a *App) projectsPage() {
	st := a.projects
	if st == nil {
		return
	}
	pageScroll(func() {
		ui.Dynamic(func() {
			projects := st.projects.Get()
			selected := st.selected.Get()
			if selected != 0 {
				for _, project := range projects {
					if project.ID == selected {
						a.projectDetailView(project)
						return
					}
				}
			}
			a.projectsListView(projects)
		})
	})
}

func (a *App) projectsListView(projects []model.DeploymentProject) {
	st := a.projects
	resources := st.resources.Get()
	servers := a.servers.Get()
	serverNames := serverNamesByID(servers)

	iui.PageHeader(iui.PageHeaderOptions{
		Title:       "Projects",
		Eyebrow:     "DEPLOYMENT",
		Description: "Portable deployment projects collect servers, Compose stacks, containers, folders, services and firewall rules into one catalog. Import and export catalogs as TOML.",
		Actions: func() {
			iui.Button("Import TOML", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.openImportCatalogDialog})
			iui.Button("Export TOML", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: a.openExportCatalogDialog})
			iui.ButtonPrimary("New project", iui.ButtonOptions{OnClick: func() { a.openProjectEditor(nil) }})
		},
	})

	if len(projects) == 0 {
		iui.EmptyState(iui.EmptyStateOptions{
			Icon:  iui.RocketLaunchIcon,
			Title: "No managed projects yet",
			Body:  "A project is a portable collection of resources — servers, Compose stacks, folders, services, and more. Create one here or import a TOML catalog.",
		})
		return
	}

	// Search and sort toolbar.
	query := st.query.Get()
	sortBy := st.sortBy.Get()
	kindFilter := st.kindFilter.Get()
	toolbar := ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.MinWidth(0))
	toolbar.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			iui.SearchField(st.query, iui.SearchOptions{
				Placeholder: "Search projects and resources",
				Size:        iui.SizeSmall,
			}).Style(s.Width(s.Fill))
		})
		ui.Column().Style(s.Width(210), s.NoShrink(true)).Children(func() {
			iui.SelectNamed(st.sortBy, projectSortOptions(), projectSortLabel,
				iui.SelectOptions{Label: "Sort", Size: iui.SizeSmall}).Style(s.Width(s.Fill))
		})
	})

	present := map[model.DeploymentResourceKind]bool{}
	for _, resource := range resources {
		present[resource.KindValue()] = true
	}
	var presentKinds []model.DeploymentResourceKind
	for _, kind := range model.DeploymentResourceKinds {
		if present[kind] {
			presentKinds = append(presentKinds, kind)
		}
	}
	if len(presentKinds) > 0 {
		chips := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true))
		chips.Children(func() {
			a.dashboardTagChip("All", kindFilter == "", func() { st.kindFilter.Set("") })
			for _, kind := range presentKinds {
				kind := kind
				label := kind.Label()
				a.dashboardTagChip(label, kindFilter == string(kind), func() {
					if st.kindFilter.Peek() == string(kind) {
						st.kindFilter.Set("")
					} else {
						st.kindFilter.Set(string(kind))
					}
				})
			}
		})
	}

	filtered := filterSortProjects(projects, resources, query, kindFilter, sortBy)
	if len(filtered) == 0 {
		iui.EmptyState(iui.EmptyStateOptions{
			Icon:  iui.SearchOffIcon,
			Title: "No projects match",
			Body:  "Try a different search or clear filters.",
			Action: func() {
				ui.Row().Style(s.Justify(s.Center)).Children(func() {
					iui.Button("Clear filters", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() {
						st.query.Set("")
						st.kindFilter.Set("")
					}})
				})
			},
		})
		return
	}

	grid := ui.Box().Style(s.Of(
		s.Width(s.Fill),
		s.Columns(s.RepeatAutoFill(s.Fr(1).Min(320))),
		s.AutoRows(s.Tracks(s.Fixed(188))),
		s.GapX(12), s.GapY(12), s.Align(s.Stretch),
	))
	grid.Children(func() {
		for _, project := range filtered {
			project := project
			projectResources := deploymentResourcesFor(resources, project.ID)
			enter := ui.Box().Style(s.Of(
				s.Width(s.Fill), s.Height(s.Fill), cardEnterMotion,
				s.Enter(s.Opacity(0), s.Y(8)), s.Exit(s.Opacity(0)),
			))
			enter.Children(func() {
				a.projectCard(project, projectResources, serverNames)
			})
		}
	})
}

func (a *App) projectCard(project model.DeploymentProject, resources []model.DeploymentResource, serverNames map[int64]string) {
	p := a.colors
	st := a.projects
	card := ui.Box().Style(s.Of(
		cardMotion,
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Radius(iui.RadiusCard), s.Overflow(s.Clip), s.Background(p.Container),
		s.Hover(s.Background(blend(p.OnSurface, p.Container, 0.035))),
		s.Font(uiFontSans), s.TextColor(p.OnSurface),
	))
	open := func() {
		st.detailQuery.Set("")
		st.detailKind.Set("")
		st.selected.Set(project.ID)
	}
	card.OnClick(open)
	card.ContextMenu(func(menu *ui.Menu) {
		menu.Item("Open project").OnClick(open)
		menu.Item("Edit project").OnClick(func() { a.openProjectEditor(&project) })
		menu.Separator()
		menu.Item("Delete project").OnClick(func() { a.deleteDeploymentProject(project) })
	})
	card.Children(func() {
		col := ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8), s.MinWidth(0),
		))
		col.Children(func() {
			row := ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0))
			row.Children(func() {
				iui.RocketLaunchIcon.Element(18).Style(s.TextColor(p.Primary), s.NoShrink(true))
				ui.Text(project.Name).Style(
					s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(15),
					s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
					s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
				)
				iui.IconButton("Edit project "+project.Name, iui.EditIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.openProjectEditor(&project) },
				})
				iui.IconButton("Delete project "+project.Name, iui.DeleteIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.deleteDeploymentProject(project) },
				})
			})

			if project.Description != "" {
				ui.Text(project.Description).Style(
					s.Font(uiFontSans), s.FontSize(12), s.LineHeight(1.4),
					s.TextColor(p.OnSurfaceVariant), s.MaxLines(2), s.Overflow(s.Clip),
				)
			}
			spacer := ui.Box().Style(s.Grow(1))
			_ = spacer

			counts := projectKindCounts(resources)
			kinds := orderedKinds(counts)
			if len(kinds) == 0 {
				ui.Text("Empty collection — add resources").Style(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
				)
			} else {
				chips := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true), s.MinWidth(0))
				chips.Children(func() {
					limit := len(kinds)
					if limit > 4 {
						limit = 4
					}
					for _, kind := range kinds[:limit] {
						label := kind.Label()
						if counts[kind] > 1 {
							label = fmt.Sprintf("%s ×%d", label, counts[kind])
						}
						a.projectKindChip(deploymentKindIcon(kind), label)
					}
					if len(kinds) > 4 {
						a.projectKindChip(iui.MoreHorizIcon, fmt.Sprintf("+%d", len(kinds)-4))
					}
				})
			}

			footer := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0))
			footer.Children(func() {
				ui.Text(formatCount(len(resources), "resource")).Style(
					s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
					s.NoWrap(true), s.Overflow(s.Clip),
				)
				if label := projectServerLabel(resources, serverNames); label != "" {
					ui.Text("·").Style(s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant))
					iui.DnsIcon.Element(13).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
					ui.Text(label).Style(
						s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
						s.NoWrap(true), s.Overflow(s.Clip),
					)
				}
			})
		})
	})
}

func (a *App) projectKindChip(icon iui.Icon, label string) {
	p := a.colors
	chip := ui.Row().Style(s.Of(
		s.Padding(4, 7), s.Gap(4), s.Align(s.Center),
		s.Radius(iui.RadiusControl), s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
		s.NoShrink(true),
	))
	chip.Children(func() {
		icon.Element(13).Style(s.TextColor(p.Primary), s.NoShrink(true))
		ui.Text(label).Style(
			s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurface),
			s.NoWrap(true),
		)
	})
}

// projectDetailView renders the selected project inside the Projects page.
func (a *App) projectDetailView(project model.DeploymentProject) {
	st := a.projects
	allResources := deploymentResourcesFor(st.resources.Get(), project.ID)
	servers := a.servers.Get()
	serverNames := serverNamesByID(servers)
	query := st.detailQuery.Get()
	kindFilter := st.detailKind.Get()

	iui.PageHeader(iui.PageHeaderOptions{
		Leading: func() {
			iui.IconButton("Back to projects", iui.ArrowBackIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				OnClick: func() {
					st.selected.Set(0)
					st.detailQuery.Set("")
					st.detailKind.Set("")
				},
			})
		},
		Title:       project.Name,
		Eyebrow:     "PROJECT",
		Description: project.Description,
		Actions: func() {
			iui.Button("Edit project", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() { a.openProjectEditor(&project) }})
			iui.Button("Delete project", iui.ButtonOptions{Kind: iui.KindDanger, OnClick: func() { a.deleteDeploymentProject(project) }})
			iui.ButtonPrimary("Add resource", iui.ButtonOptions{OnClick: func() { a.openResourceEditor(project.ID, nil) }})
		},
	})

	// Summary chips: resource count, referenced servers, kind counts.
	kindCounts := projectKindCounts(allResources)
	serverIDs := map[int64]bool{}
	for _, resource := range allResources {
		if resource.ServerID != nil {
			serverIDs[*resource.ServerID] = true
		}
	}
	summary := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true))
	summary.Children(func() {
		iui.Chip(formatCount(len(allResources), "resource"))
		if len(serverIDs) == 1 {
			for id := range serverIDs {
				if name, ok := serverNames[id]; ok && name != "" {
					iui.Chip(name)
				} else {
					iui.Chip("1 server")
				}
			}
		} else if len(serverIDs) > 1 {
			iui.Chip(fmt.Sprintf("%d servers", len(serverIDs)))
		}
		for _, kind := range orderedKinds(kindCounts) {
			label := kind.Label()
			if kindCounts[kind] > 1 {
				label = fmt.Sprintf("%s ×%d", label, kindCounts[kind])
			}
			iui.Chip(label)
		}
	})

	if len(allResources) == 0 {
		iui.EmptyState(iui.EmptyStateOptions{
			Icon:  deploymentKindIcon(model.DeploymentResourceCompose),
			Title: "No resources in " + project.Name,
			Body:  "Add servers, folders, containers, Compose stacks, firewall rules, or systemd units to this collection.",
		})
		return
	}

	// Detail filter toolbar.
	toolbar := ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.MinWidth(0))
	toolbar.Children(func() {
		ui.Column().Style(s.Width(280), s.NoShrink(true)).Children(func() {
			iui.SearchField(st.detailQuery, iui.SearchOptions{
				Placeholder: "Filter resources",
				Size:        iui.SizeSmall,
			}).Style(s.Width(s.Fill))
		})
		if len(kindCounts) > 1 {
			chips := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center), s.Wrap(true))
			chips.Children(func() {
				a.dashboardTagChip("All", kindFilter == "", func() { st.detailKind.Set("") })
				for _, kind := range orderedKinds(kindCounts) {
					kind := kind
					label := fmt.Sprintf("%s (%d)", kind.Label(), kindCounts[kind])
					a.dashboardTagChip(label, kindFilter == string(kind), func() {
						if st.detailKind.Peek() == string(kind) {
							st.detailKind.Set("")
						} else {
							st.detailKind.Set(string(kind))
						}
					})
				}
			})
		}
	})

	filtered := filterProjectResources(allResources, query, kindFilter)
	listHeader := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))
	listHeader.Children(func() {
		ui.Text("Resources").Style(
			s.Font(uiFontSans), s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(a.colors.OnSurface),
		)
		spacer := ui.Box().Style(s.Grow(1))
		_ = spacer
		countLabel := fmt.Sprintf("%d total", len(allResources))
		if len(filtered) != len(allResources) {
			countLabel = fmt.Sprintf("%d of %d", len(filtered), len(allResources))
		}
		ui.Text(countLabel).Style(s.FontSize(11.5), s.TextColor(a.colors.OnSurfaceVariant))
	})

	if len(filtered) == 0 {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingTop(16)).Children(func() {
			ui.Text("No resources match the current filters.").Style(
				s.FontSize(13), s.TextColor(a.colors.OnSurfaceVariant),
			)
			iui.Button("Clear resource filters", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() {
				st.detailQuery.Set("")
				st.detailKind.Set("")
			}})
		})
		return
	}

	group := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(4), s.Gap(2),
		s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
	))
	group.Children(func() {
		for _, resource := range filtered {
			resource := resource
			serverName := ""
			if resource.ServerID != nil {
				serverName = serverNames[*resource.ServerID]
			}
			subtitleParts := []string{resource.KindValue().Label()}
			if serverName != "" {
				subtitleParts = append(subtitleParts, serverName)
			}
			if summary := resource.ConfigurationSummary(); summary != "" {
				subtitleParts = append(subtitleParts, summary)
			}
			subtitle := strings.Join(subtitleParts, " · ")

			row := ui.Row().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
				s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
				s.Radius(iui.RadiusControl), s.Background(iui.Base100),
			))
			row.Children(func() {
				deploymentKindIcon(resource.KindValue()).Element(18).Style(
					s.TextColor(iui.Primary), s.NoShrink(true),
				)
				col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
				col.Children(func() {
					head := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true), s.MinWidth(0))
					head.Children(func() {
						ui.Text(resource.Name).Style(
							s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
						)
						if raw := resource.Kind; raw != "" && raw != string(resource.KindValue()) {
							iui.Chip(raw)
						}
					})
					ui.Text(subtitle).Style(
						s.FontSize(11.5), s.TextColor(iui.Faint),
						s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
					)
				})
				iui.IconButton("Edit resource "+resource.Name, iui.EditIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.openResourceEditor(project.ID, &resource) },
				})
				iui.IconButton("Delete resource "+resource.Name, iui.DeleteIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { a.deleteDeploymentResource(resource) },
				})
			})
		}
	})
}
