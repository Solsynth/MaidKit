package app

import (
	"fmt"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) detailDatabaseTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	db := databaseStateFor(st)
	col := ui.Column().Style(s.Of(
		tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
	))
	col.Children(func() {
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true)))
		bar.Children(func() {
			ui.Text("Databases").Style(s.Of(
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
				if db.busy.Get() {
					a.appSpinner(16)
				}
				a.containerIconBtn("Refresh databases", iui.RefreshIcon, iui.ToneNeutral,
					db.loading.Get() || db.busy.Get(),
					func() { a.loadServerDatabases(srv, m, st) },
				)
			})
		})
		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				loading := db.loading.Get()
				errMsg := db.errMsg.Get()
				result := db.result.Peek()

				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(12)))
				wrap.Children(func() {
					if loading && result == nil {
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							a.appSpinner(18)
							ui.Text("Inspecting databases…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && result == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.AccountBalanceIcon, Title: "Databases unavailable", Body: errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerDatabases(srv, m, st) })
							},
						})
						return
					}
					if result == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.AccountBalanceIcon, Title: "Databases not loaded",
							Body: "Inspect PostgreSQL, MySQL and MariaDB instances over SSH.",
							Action: func() {
								a.tonalButton("Load databases", iui.RefreshIcon, func() { a.loadServerDatabases(srv, m, st) })
							},
						})
						return
					}
					if len(result.Instances) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon: iui.AccountBalanceIcon, Title: "No database engines found",
							Body: "No PostgreSQL, MySQL or MariaDB installation was detected on this host.",
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerDatabases(srv, m, st) })
							},
						})
						return
					}
					if errMsg != "" {
						iui.Note(iui.ToneDanger, errMsg)
					}
					engine := databaseEngine(db.engine.Get())
					if len(result.Instances) > 1 {
						row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)))
						row.Children(func() {
							for _, item := range result.Instances {
								item := item
								tone := iui.ToneNeutral
								if item.Engine == engine {
									tone = iui.TonePrimary
								}
								a.containerPillBtn(item.Engine.label(), iui.AccountBalanceIcon, tone, db.busy.Get(), func() {
									if item.Engine != engine {
										a.selectDatabaseEngine(srv, m, st, item.Engine)
									}
								})
							}
						})
					}
					instance := result.instanceFor(engine)
					if instance == nil {
						ui.Text("Select an engine to inspect.").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						return
					}
					a.databasePerformanceCard(srv, m, st, db)
					a.databaseInstanceCard(srv, m, st, db, *instance)
					a.databaseListCard(srv, m, st, db, *instance)
					if engine.isPostgres() && result.PgBackRest.Installed {
						a.pgBackRestCard(srv, m, st, db, result.PgBackRest, *instance)
					}
					a.databaseBackupsCard(srv, m, st, db)
				})
			})
		})
	})
}

func (a *App) dbCard(title string, icon iui.Icon, trailing func(), body func()) ui.Element {
	return a.containerCard(title, icon, trailing, body)
}

func (a *App) dbStatTile(label, value string, tone iui.Tone) {
	p := a.colors
	fg, bg, softBg := a.containerToneColors(tone)
	cardBg := p.Container
	valColor := p.OnSurface
	if tone != iui.ToneNeutral {
		cardBg = softBg
		valColor = fg
	}
	_ = bg
	tile := ui.Column().Style(s.Of(
		s.Grow(1), s.MinWidth(96), s.Padding(8, 10), s.Gap(3),
		s.Radius(radiusSm), s.Background(cardBg),
	))
	tile.Children(func() {
		ui.Text(label).Style(s.Of(
			s.Font(uiFontSans), s.FontSize(10.5), s.FontWeight(s.Medium),
			s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
		))
		ui.Text(value).Style(s.Of(
			s.Font(uiFontMono), s.FontSize(12.5), s.FontWeight(s.Semibold),
			s.TextColor(valColor), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
		))
	})
}

func (a *App) databasePerformanceCard(srv model.Server, m *serverMetric, st *serverDetailState, db *databaseTabState) {
	p := a.colors
	a.dbCard("Performance", iui.InsightsIcon, func() {
		a.containerIconBtn("Refresh database metrics", iui.RefreshIcon, iui.ToneNeutral,
			db.metricsLoading.Get(),
			func() { a.loadDatabaseMetrics(srv, m, st) },
		)
	}, func() {
		loading := db.metricsLoading.Get()
		mErr := db.metricsError.Get()
		view := db.metrics.Get()
		if loading && view == nil {
			ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
				a.appSpinner(16)
				ui.Text("Loading database metrics…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			})
		}
		if mErr != "" {
			iui.Note(iui.ToneDanger, mErr)
		}
		if view == nil {
			if !loading && mErr == "" {
				ui.Text("No live metrics available for this engine.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			}
			return
		}
		entry := view.entry
		type dbStat struct {
			label string
			value string
			tone  iui.Tone
		}
		stats := []dbStat{}
		extras := []string{}
		if entry.Version != "" {
			extras = append(extras, entry.Version)
		}
		cacheTone := func(ratio float64) iui.Tone {
			if ratio >= 0.95 {
				return iui.ToneSuccess
			}
			if ratio >= 0.80 {
				return iui.ToneWarning
			}
			return iui.ToneDanger
		}
		connTone := func(cur int, max *int) iui.Tone {
			if max == nil || *max <= 0 {
				return iui.ToneNeutral
			}
			r := float64(cur) / float64(*max)
			if r >= 0.85 {
				return iui.ToneDanger
			}
			if r >= 0.65 {
				return iui.ToneWarning
			}
			return iui.TonePrimary
		}
		if entry.Engine.isPostgres() {
			if v := view.rates.TransactionsPerSecond; v != nil {
				stats = append(stats, dbStat{"Transactions/s", fmt.Sprintf("%.1f", *v), iui.TonePrimary})
			}
			if entry.Connections != nil {
				conn := fmt.Sprintf("%d", *entry.Connections)
				if entry.MaxConnections != nil {
					conn += fmt.Sprintf(" / %d", *entry.MaxConnections)
				}
				stats = append(stats, dbStat{"Connections", conn, connTone(*entry.Connections, entry.MaxConnections)})
			}
			if entry.CacheHitRatio != nil {
				stats = append(stats, dbStat{"Cache hit ratio", fmt.Sprintf("%.1f%%", *entry.CacheHitRatio*100), cacheTone(*entry.CacheHitRatio)})
			}
			if entry.MemoryBytes != nil {
				stats = append(stats, dbStat{"Shared buffers", formatContainerSize(*entry.MemoryBytes), iui.ToneNeutral})
			}
			if entry.Commits != nil || entry.Rollbacks != nil {
				extras = append(extras, fmt.Sprintf("Commits: %s · Rollbacks: %s",
					ptrIntText(entry.Commits), ptrIntText(entry.Rollbacks)))
			}
			if entry.BlksHit != nil || entry.BlksRead != nil {
				extras = append(extras, fmt.Sprintf("Buffer hits: %s · Reads: %s",
					ptrIntText(entry.BlksHit), ptrIntText(entry.BlksRead)))
			}
			if entry.Deadlocks != nil || entry.TempBytes != nil {
				extras = append(extras, fmt.Sprintf("Deadlocks: %s · Temp: %s",
					ptrIntText(entry.Deadlocks), ptrInt64Bytes(entry.TempBytes)))
			}
		} else {
			if v := view.rates.QueriesPerSecond; v != nil {
				stats = append(stats, dbStat{"Queries/s", fmt.Sprintf("%.1f", *v), iui.TonePrimary})
			}
			if entry.Connections != nil {
				conn := fmt.Sprintf("%d", *entry.Connections)
				if entry.MaxConnections != nil {
					conn += fmt.Sprintf(" / %d", *entry.MaxConnections)
				}
				stats = append(stats, dbStat{"Connections", conn, connTone(*entry.Connections, entry.MaxConnections)})
			}
			if entry.CacheHitRatio != nil {
				stats = append(stats, dbStat{"Cache hit ratio", fmt.Sprintf("%.1f%%", *entry.CacheHitRatio*100), cacheTone(*entry.CacheHitRatio)})
			}
			if entry.MemoryBytes != nil {
				pool := formatContainerSize(*entry.MemoryBytes)
				if entry.MemoryUsedBytes != nil {
					pool = fmt.Sprintf("%s / %s", formatContainerSize(*entry.MemoryUsedBytes), formatContainerSize(*entry.MemoryBytes))
				}
				stats = append(stats, dbStat{"Buffer pool", pool, iui.ToneNeutral})
			}
			if entry.UptimeSeconds != nil {
				stats = append(stats, dbStat{"Uptime", formatDurationSeconds(*entry.UptimeSeconds), iui.ToneNeutral})
			}
			if entry.Queries != nil || entry.SlowQueries != nil {
				extras = append(extras, fmt.Sprintf("Queries: %s · Slow: %s",
					ptrIntText(entry.Queries), ptrIntText(entry.SlowQueries)))
			}
			if entry.ThreadsRunning != nil || entry.MaxUsedConnections != nil {
				extras = append(extras, fmt.Sprintf("Threads: %s · Max used: %s",
					ptrIntText(entry.ThreadsRunning), ptrIntText(entry.MaxUsedConnections)))
			}
			if entry.BytesReceived != nil || entry.BytesSent != nil {
				extras = append(extras, fmt.Sprintf("Network: %s in / %s out",
					ptrInt64Bytes(entry.BytesReceived), ptrInt64Bytes(entry.BytesSent)))
			}
		}
		if len(stats) == 0 && len(extras) == 0 {
			if entry.Error != "" {
				iui.Note(iui.ToneDanger, entry.Error)
			} else {
				ui.Text("No metrics reported.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			}
			return
		}
		if len(stats) > 0 {
			grid := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true)))
			grid.Children(func() {
				for _, st := range stats {
					a.dbStatTile(st.label, st.value, st.tone)
				}
			})
		}
		if len(extras) > 0 {
			ui.Text(strings.Join(extras, " · ")).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
			))
		}
		if len(entry.Databases) > 0 {
			list := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Gap(4), s.Padding(8, 10),
				s.Radius(radiusSm), s.Background(p.Container),
			))
			list.Children(func() {
				for _, item := range entry.Databases {
					r := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Overflow(s.Clip)))
					r.Children(func() {
						ui.Text(item.Name).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11.5), s.FontWeight(s.Medium),
							s.TextColor(p.OnSurface), s.NoShrink(true),
						))
						meta := fmt.Sprintf("%s conn", ptrIntText(item.Connections))
						if item.Commits != nil || item.Rollbacks != nil {
							meta += fmt.Sprintf(" · %s commits · %s rollbacks", ptrIntText(item.Commits), ptrIntText(item.Rollbacks))
						}
						ui.Text(meta).Style(s.Of(
							s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(11),
							s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						))
					})
				}
			})
		}
	})
}

func (a *App) databaseInstanceCard(srv model.Server, m *serverMetric, st *serverDetailState, db *databaseTabState, instance databaseInstance) {
	p := a.colors
	status := "stopped"
	statusTone := iui.ToneNeutral
	statusIcon := iui.StopIcon
	if instance.Running == nil {
		status = "unknown"
		statusTone = iui.ToneWarning
		statusIcon = iui.QuestionMarkIcon
	} else if *instance.Running {
		status = "running"
		statusTone = iui.ToneSuccess
		statusIcon = iui.CheckCircleIcon
	}
	a.dbCard(instance.Engine.label(), iui.AccountBalanceIcon, func() {
		a.containerStatusBadge(status, statusTone, statusIcon)
		if instance.ServiceName != "" {
			a.containerIconBtn("Restart service "+instance.ServiceName, iui.ResetIcon, iui.ToneWarning,
				db.busy.Get(),
				func() { a.requestRestartDatabaseService(srv, m, st, instance) },
			)
		}
	}, func() {
		if instance.Version != "" {
			ui.Text(instance.Version).Style(s.Of(s.Font(uiFontSans), s.FontSize(12.5), s.TextColor(p.OnSurface)))
		}
		chips := ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center), s.Wrap(true)))
		chips.Children(func() {
			if instance.Enabled != nil {
				if *instance.Enabled {
					a.containerStatusBadge("enabled", iui.TonePrimary, iui.CheckIcon)
				} else {
					a.containerStatusBadge("disabled", iui.ToneNeutral, iui.Icon{})
				}
			}
			if instance.ServiceName != "" {
				a.containerStatusBadge(instance.ServiceName, iui.ToneNeutral, iui.DnsIcon)
			}
			if instance.Port != "" {
				a.containerStatusBadge("Port "+instance.Port, iui.ToneNeutral, iui.Icon{})
			}
			if instance.Connections != nil {
				a.containerStatusBadge(fmt.Sprintf("%d connections", *instance.Connections), iui.TonePrimary, iui.Icon{})
			}
		})
		lines := []string{}
		if instance.Socket != "" {
			lines = append(lines, "Socket: "+instance.Socket)
		}
		if instance.DataDirectory != "" {
			lines = append(lines, "Data: "+instance.DataDirectory)
		}
		if instance.ConfigFile != "" {
			lines = append(lines, "Config: "+instance.ConfigFile)
		}
		if instance.BinaryDirectory != "" {
			lines = append(lines, "Binaries: "+instance.BinaryDirectory)
		}
		if instance.CLIPath != "" {
			lines = append(lines, "CLI: "+instance.CLIPath)
		}
		if len(lines) > 0 {
			ui.Text(strings.Join(lines, " · ")).Style(s.Of(
				s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.5),
			))
		}
		if instance.Error != "" {
			iui.Note(iui.ToneDanger, instance.Error)
		}
	})
}

func (a *App) databaseListCard(srv model.Server, m *serverMetric, st *serverDetailState, db *databaseTabState, instance databaseInstance) {
	p := a.colors
	a.dbCard("Databases", iui.InboxIcon, func() {
		a.containerStatusBadge(fmt.Sprintf("%d", len(instance.Databases)), iui.ToneNeutral, iui.Icon{})
	}, func() {
		if len(instance.Databases) == 0 {
			body := "No databases reported."
			if instance.Error != "" {
				body = instance.Error
			}
			ui.Text(body).Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		selected := db.selectedDB.Get()
		for _, item := range instance.Databases {
			item := item
			isSelected := item.Name == selected
			bg := p.Container
			iconTone := iui.ToneNeutral
			if isSelected {
				bg = p.PrimaryContainer.Alpha(0.55)
				iconTone = iui.TonePrimary
			}
			row := ui.ButtonBase().Label(item.Name).Style(s.Of(
				controlMotion,
				s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
				s.Direction(s.Horizontal), s.Radius(radiusSm),
				s.Background(bg),
				s.Hover(s.Background(blend(p.OnSurface, bg, 0.05))),
			))
			row.OnClick(func() { db.selectedDB.Set(item.Name) })
			row.Children(func() {
				a.containerIconTile(iui.InboxIcon, iconTone, 28)
				info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)))
				info.Children(func() {
					ui.Text(item.Name).Style(s.Of(
						s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(13),
						s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
						s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
					))
					meta := []string{}
					if item.Owner != "" {
						meta = append(meta, item.Owner)
					}
					if item.SizeLabel != "" {
						meta = append(meta, item.SizeLabel)
					}
					if item.Encoding != "" {
						meta = append(meta, item.Encoding)
					}
					if len(meta) > 0 {
						ui.Text(strings.Join(meta, " · ")).Style(s.Of(
							s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(11),
							s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						))
					}
				})
				if isSelected {
					a.containerStatusBadge("selected", iui.TonePrimary, iui.CheckIcon)
				}
			})
		}
		actions := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center), s.Padding(4, 0, 0, 0)))
		actions.Children(func() {
			disabled := db.busy.Get() || selected == ""
			a.containerPillBtn("Backup", iui.DownloadIcon, iui.TonePrimary, disabled, func() {
				a.requestDatabaseBackup(srv, m, st, selected)
			})
			a.containerPillBtn("Restore", iui.RestoreIcon, iui.ToneWarning, disabled, func() {
				a.requestDatabaseRestore(srv, m, st, selected, "")
			})
			if maint := databaseMaintenanceActionsFor(instance.Engine); len(maint) > 0 {
				a.containerActionDivider()
				for _, action := range maint {
					action := action
					a.containerPillBtn(action.label(), iui.AutoFixHighIcon, iui.ToneNeutral, disabled, func() {
						a.requestDatabaseMaintenance(srv, m, st, selected, action)
					})
				}
			}
		})
	})
}

func pgBackRestTypeTone(kind string) iui.Tone {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "full":
		return iui.ToneSuccess
	case "diff":
		return iui.TonePrimary
	default:
		return iui.ToneNeutral
	}
}

func (a *App) pgBackRestCard(srv model.Server, m *serverMetric, st *serverDetailState, db *databaseTabState, status pgBackRestStatus, instance databaseInstance) {
	p := a.colors
	a.dbCard("pgBackRest", iui.RestoreIcon, func() {
		if status.Version != "" {
			a.containerStatusBadge(status.Version, iui.ToneNeutral, iui.Icon{})
		}
	}, func() {
		if status.ConfigFile != "" {
			ui.Text("Config: "+status.ConfigFile).Style(s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
		}
		if status.Error != "" {
			iui.Note(iui.ToneDanger, status.Error)
		}
		if len(status.Stanzas) == 0 {
			ui.Text("No pgBackRest stanzas configured.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			return
		}
		for _, stanza := range status.Stanzas {
			stanza := stanza
			disabled := db.busy.Get()
			latest := stanza.latestBackup()
			expanded := db.isStanzaExpanded(stanza.Name)

			box := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Gap(10), s.Padding(12),
				s.Radius(radiusSm), s.Background(p.Container),
			))
			box.Children(func() {
				// Stanza header: icon tile + name + count badge + latest type.
				hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Wrap(true)))
				hdr.Children(func() {
					a.containerIconTile(iui.BackupIcon, iui.TonePrimary, 32)
					info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)))
					info.Children(func() {
						nameRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)))
						nameRow.Children(func() {
							ui.Text(stanza.Name).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
							))
							countLabel := fmt.Sprintf("%d backups", len(stanza.Backups))
							if len(stanza.Backups) == 1 {
								countLabel = "1 backup"
							}
							countTone := iui.ToneNeutral
							if len(stanza.Backups) > 0 {
								countTone = iui.TonePrimary
							}
							a.containerStatusBadge(countLabel, countTone, iui.Icon{})
							if latest != nil && latest.Type != "" {
								a.containerStatusBadge(latest.Type, pgBackRestTypeTone(latest.Type), iui.Icon{})
							}
						})
						meta := []string{}
						if len(stanza.Databases) > 0 {
							meta = append(meta, "Databases: "+strings.Join(stanza.Databases, ", "))
						}
						if stanza.RepositoryPath != "" {
							meta = append(meta, "Repo: "+stanza.RepositoryPath)
						}
						if len(meta) > 0 {
							ui.Text(strings.Join(meta, " · ")).Style(s.Of(
								s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(11),
								s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
							))
						}
					})
				})

				// Primary backup/restore toolbar (4 crisp buttons instead of a wall of labels).
				actions := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)))
				actions.Children(func() {
					a.containerPillBtn("Full", iui.BackupIcon, iui.TonePrimary, disabled, func() {
						a.requestPgBackRestBackup(srv, m, st, stanza.Name, "full")
					})
					a.containerPillBtn("Incremental", iui.AddCircleIcon, iui.ToneSuccess, disabled, func() {
						a.requestPgBackRestBackup(srv, m, st, stanza.Name, "incr")
					})
					a.containerPillBtn("Differential", iui.SyncAltIcon, iui.ToneNeutral, disabled, func() {
						a.requestPgBackRestBackup(srv, m, st, stanza.Name, "diff")
					})
					a.containerActionDivider()
					a.containerPillBtn("Restore", iui.RestoreIcon, iui.ToneWarning, disabled || latest == nil, func() {
						a.requestPgBackRestRestore(srv, m, st, stanza, "", instance.ServiceName)
					})
				})

				// Restore points list (structured rows, capped to 3 by default).
				if len(stanza.Backups) == 0 {
					ui.Text("No backups yet.").Style(s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant))
					return
				}
				const collapsedLimit = 3
				visibleCount := len(stanza.Backups)
				if !expanded && visibleCount > collapsedLimit {
					visibleCount = collapsedLimit
				}
				listWrap := ui.Column().Style(s.Of(
					s.Width(s.Fill), s.Gap(4), s.Padding(8),
					s.Radius(radiusSm), s.Background(p.ContainerLow),
				))
				listWrap.Children(func() {
					listHdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 4, 2, 4)))
					listHdr.Children(func() {
						ui.Text("Restore points").Style(s.Of(
							s.Grow(1), s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Semibold),
							s.TextColor(p.OnSurfaceVariant),
						))
						if len(stanza.Backups) > collapsedLimit {
							toggleLabel := fmt.Sprintf("Show all %d", len(stanza.Backups))
							toggleIcon := iui.ExpandMoreIcon
							if expanded {
								toggleLabel = "Show fewer"
								toggleIcon = iui.ExpandLessIcon
							}
							a.containerPillBtn(toggleLabel, toggleIcon, iui.ToneNeutral, false, func() {
								db.toggleStanzaExpanded(stanza.Name)
							})
						}
					})
					for _, backup := range stanza.Backups[:visibleCount] {
						backup := backup
						brow := ui.Row().Style(s.Of(
							controlMotion,
							s.Width(s.Fill), s.Padding(5, 6), s.Gap(8), s.Align(s.Center),
							s.Radius(radiusSm),
							s.Hover(s.Background(p.ContainerHighest.Alpha(0.5))),
						))
						brow.Children(func() {
							a.containerStatusBadge(backup.Type, pgBackRestTypeTone(backup.Type), iui.Icon{})
							binfo := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Overflow(s.Clip)))
							binfo.Children(func() {
								ui.Text(backup.Label).Style(s.Of(
									s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(11.5),
									s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
									s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
								))
								parts := []string{}
								if backup.Timestamp != nil {
									parts = append(parts, backup.Timestamp.Format("2006-01-02 15:04"))
								}
								if backup.SizeBytes != nil {
									parts = append(parts, formatContainerSize(*backup.SizeBytes))
								}
								if len(parts) > 0 {
									ui.Text(strings.Join(parts, " · ")).Style(s.Of(
										s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(10.5),
										s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
									))
								}
							})
							a.containerIconBtn("Restore "+backup.Label, iui.RestoreIcon, iui.ToneWarning, disabled, func() {
								a.requestPgBackRestRestore(srv, m, st, stanza, backup.Label, instance.ServiceName)
							})
						})
					}
				})
			})
		}
	})
}

func (a *App) databaseBackupsCard(srv model.Server, m *serverMetric, st *serverDetailState, db *databaseTabState) {
	p := a.colors
	a.dbCard("Backups", iui.FolderIcon, func() {
		files := db.backups.Get()
		if len(files) > 0 {
			label := fmt.Sprintf("%d files", len(files))
			if len(files) == 1 {
				label = "1 file"
			}
			a.containerStatusBadge(label, iui.TonePrimary, iui.Icon{})
		}
		a.containerIconBtn("Refresh backups", iui.RefreshIcon, iui.ToneNeutral,
			db.backupsLoading.Get() || db.busy.Get(),
			func() { a.loadDatabaseBackups(srv, st) },
		)
	}, func() {
		row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
		row.Children(func() {
			field := iui.TextField(db.backupDir, iui.FieldOptions{
				Placeholder: "/var/backups/…", Size: iui.SizeSmall,
			})
			field.Style(s.Grow(1), s.MinWidth(0))
			a.containerPillBtn("List", iui.SearchIcon, iui.TonePrimary, db.backupsLoading.Get(), func() {
				a.loadDatabaseBackups(srv, st)
			})
		})
		if db.backupsLoading.Get() && len(db.backups.Peek()) == 0 {
			ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
				a.appSpinner(16)
				ui.Text("Loading backups…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			})
		}
		if errMsg := db.backupsError.Get(); errMsg != "" {
			iui.Note(iui.ToneDanger, errMsg)
		}
		files := db.backups.Get()
		if len(files) == 0 {
			if !db.backupsLoading.Get() && db.backupsError.Get() == "" {
				ui.Text("No backup files in this directory.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			}
			return
		}
		for _, file := range files {
			file := file
			frow := ui.Row().Style(s.Of(
				controlMotion,
				s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
				s.Radius(radiusSm), s.Background(p.Container),
				s.Hover(s.Background(blend(p.OnSurface, p.Container, 0.04))),
			))
			frow.Children(func() {
				a.containerIconTile(iui.DescriptionIcon, iui.TonePrimary, 28)
				info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)))
				info.Children(func() {
					ui.Text(file.Name).Style(s.Of(
						s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(12),
						s.FontWeight(s.Medium), s.TextColor(p.OnSurface),
						s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
					))
					meta := []string{}
					if file.SizeBytes != nil {
						meta = append(meta, formatContainerSize(*file.SizeBytes))
					}
					if file.ModifiedLabel != "" {
						meta = append(meta, file.ModifiedLabel)
					}
					if len(meta) > 0 {
						ui.Text(strings.Join(meta, " · ")).Style(s.Of(
							s.Width(s.Fill), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(11),
							s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						))
					}
				})
				actions := ui.Row().Style(s.Of(s.Gap(4), s.Align(s.Center), s.NoShrink(true)))
				actions.Children(func() {
					a.containerIconBtn("Restore "+file.Name, iui.RestoreIcon, iui.ToneWarning, db.busy.Get(), func() {
						a.requestDatabaseRestore(srv, m, st, db.selectedDB.Peek(), file.Path)
					})
					a.containerIconBtn("Delete "+file.Name, iui.DeleteIcon, iui.ToneDanger, db.busy.Get(), func() {
						a.requestDeleteDatabaseBackup(srv, m, st, file)
					})
				})
			})
		}
	})
}

func ptrIntText(v *int) string {
	if v == nil {
		return "—"
	}
	return fmt.Sprintf("%d", *v)
}

func ptrInt64Bytes(v *int64) string {
	if v == nil {
		return "—"
	}
	return formatContainerSize(*v)
}

func formatContainerSize(bytes int64) string {
	if bytes < 0 {
		bytes = 0
	}
	if bytes < 1000 {
		return fmt.Sprintf("%d B", bytes)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(bytes)
	unit := -1
	for value >= 1000 && unit < len(units)-1 {
		value /= 1000
		unit++
	}
	digits := 2
	if value >= 100 {
		digits = 0
	} else if value >= 10 {
		digits = 1
	}
	return fmt.Sprintf("%.*f %s", digits, value, units[unit])
}

func formatDurationSeconds(seconds int64) string {
	if seconds <= 0 {
		return "0s"
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm", minutes)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}
