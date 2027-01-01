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
	col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)))
	col.Children(func() {
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true)))
		bar.Children(func() {
			ui.Text("Databases").Style(s.Of(
				s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			))
			ui.Dynamic(func() {
				if s := db.source.Get(); s != "" {
					iui.Chip(s)
				}
				if db.busy.Get() {
					ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(p.Primary))
				}
				iui.IconButton("Refresh databases", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					Disabled: db.loading.Get() || db.busy.Get(),
					OnClick:  func() { a.loadServerDatabases(srv, m, st) },
				})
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
							ui.Spinner().Style(s.Width(18), s.Height(18), s.TextColor(p.Primary))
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
						row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
						row.Children(func() {
							for _, item := range result.Instances {
								item := item
								kind := iui.KindQuiet
								if item.Engine == engine {
									kind = iui.KindPrimary
								}
								iui.Button(item.Engine.label(), iui.ButtonOptions{
									Kind: kind, Size: iui.SizeSmall,
									Disabled: db.busy.Get(),
									OnClick: func() {
										if item.Engine != engine {
											a.selectDatabaseEngine(srv, m, st, item.Engine)
										}
									},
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

func (a *App) databasePerformanceCard(srv model.Server, m *serverMetric, st *serverDetailState, db *databaseTabState) {
	p := a.colors
	a.dbCard("Performance", iui.InsightsIcon, func() {
		iui.IconButton("Refresh database metrics", iui.RefreshIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall,
			Disabled: db.metricsLoading.Get(),
			OnClick:  func() { a.loadDatabaseMetrics(srv, m, st) },
		})
	}, func() {
		loading := db.metricsLoading.Get()
		mErr := db.metricsError.Get()
		view := db.metrics.Get()
		if loading && view == nil {
			ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
				ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(p.Primary))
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
		rows := []string{}
		if entry.Version != "" {
			rows = append(rows, "Version: "+entry.Version)
		}
		if entry.Engine.isPostgres() {
			if v := view.rates.TransactionsPerSecond; v != nil {
				rows = append(rows, fmt.Sprintf("Transactions/s: %.1f", *v))
			}
			if entry.Connections != nil {
				conn := fmt.Sprintf("Connections: %d", *entry.Connections)
				if entry.MaxConnections != nil {
					conn += fmt.Sprintf(" / %d", *entry.MaxConnections)
				}
				rows = append(rows, conn)
			}
			if entry.CacheHitRatio != nil {
				rows = append(rows, fmt.Sprintf("Cache hit ratio: %.1f%%", *entry.CacheHitRatio*100))
			}
			if entry.MemoryBytes != nil {
				rows = append(rows, "Shared buffers: "+formatContainerSize(*entry.MemoryBytes))
			}
			if entry.Commits != nil || entry.Rollbacks != nil {
				rows = append(rows, fmt.Sprintf("Commits: %s · Rollbacks: %s",
					ptrIntText(entry.Commits), ptrIntText(entry.Rollbacks)))
			}
			if entry.BlksHit != nil || entry.BlksRead != nil {
				rows = append(rows, fmt.Sprintf("Buffer hits: %s · Reads: %s",
					ptrIntText(entry.BlksHit), ptrIntText(entry.BlksRead)))
			}
			if entry.Deadlocks != nil || entry.TempBytes != nil {
				rows = append(rows, fmt.Sprintf("Deadlocks: %s · Temp: %s",
					ptrIntText(entry.Deadlocks), ptrInt64Bytes(entry.TempBytes)))
			}
		} else {
			if v := view.rates.QueriesPerSecond; v != nil {
				rows = append(rows, fmt.Sprintf("Queries/s: %.1f", *v))
			}
			if entry.Connections != nil {
				conn := fmt.Sprintf("Connections: %d", *entry.Connections)
				if entry.MaxConnections != nil {
					conn += fmt.Sprintf(" / %d", *entry.MaxConnections)
				}
				rows = append(rows, conn)
			}
			if entry.CacheHitRatio != nil {
				rows = append(rows, fmt.Sprintf("Cache hit ratio: %.1f%%", *entry.CacheHitRatio*100))
			}
			if entry.MemoryBytes != nil {
				pool := "Buffer pool: " + formatContainerSize(*entry.MemoryBytes)
				if entry.MemoryUsedBytes != nil {
					pool = fmt.Sprintf("Buffer pool: %s / %s", formatContainerSize(*entry.MemoryUsedBytes), formatContainerSize(*entry.MemoryBytes))
				}
				rows = append(rows, pool)
			}
			if entry.Queries != nil || entry.SlowQueries != nil {
				rows = append(rows, fmt.Sprintf("Queries: %s · Slow: %s",
					ptrIntText(entry.Queries), ptrIntText(entry.SlowQueries)))
			}
			if entry.ThreadsRunning != nil || entry.MaxUsedConnections != nil {
				rows = append(rows, fmt.Sprintf("Threads running: %s · Max used: %s",
					ptrIntText(entry.ThreadsRunning), ptrIntText(entry.MaxUsedConnections)))
			}
			if entry.UptimeSeconds != nil {
				rows = append(rows, "Uptime: "+formatDurationSeconds(*entry.UptimeSeconds))
			}
			if entry.BytesReceived != nil || entry.BytesSent != nil {
				rows = append(rows, fmt.Sprintf("Network: %s in / %s out",
					ptrInt64Bytes(entry.BytesReceived), ptrInt64Bytes(entry.BytesSent)))
			}
		}
		if len(rows) == 0 {
			if entry.Error != "" {
				iui.Note(iui.ToneDanger, entry.Error)
			} else {
				ui.Text("No metrics reported.").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
			}
		} else {
			ui.Text(strings.Join(rows, " · ")).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.5),
			))
		}
		for _, item := range entry.Databases {
			meta := fmt.Sprintf("%s: %s connections", item.Name, ptrIntText(item.Connections))
			if item.Commits != nil || item.Rollbacks != nil {
				meta += fmt.Sprintf(" · %s commits · %s rollbacks", ptrIntText(item.Commits), ptrIntText(item.Rollbacks))
			}
			ui.Text(meta).Style(s.Of(s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant)))
		}
	})
}

func (a *App) databaseInstanceCard(srv model.Server, m *serverMetric, st *serverDetailState, db *databaseTabState, instance databaseInstance) {
	p := a.colors
	a.dbCard(instance.Engine.label(), iui.AccountBalanceIcon, func() {
		if instance.ServiceName != "" {
			iui.IconButton("Restart service "+instance.ServiceName, iui.ResetIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall,
				Disabled: db.busy.Get(),
				OnClick:  func() { a.requestRestartDatabaseService(srv, m, st, instance) },
			})
		}
	}, func() {
		if instance.Version != "" {
			ui.Text(instance.Version).Style(s.Of(s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.OnSurface)))
		}
		status := "stopped"
		if instance.Running == nil {
			status = "unknown"
		} else if *instance.Running {
			status = "running"
		}
		chips := ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center), s.Wrap(true)))
		chips.Children(func() {
			iui.Chip(status)
			if instance.Enabled != nil {
				if *instance.Enabled {
					iui.Chip("enabled")
				} else {
					iui.Chip("disabled")
				}
			}
			if instance.ServiceName != "" {
				iui.Chip(instance.ServiceName)
			}
		})
		lines := []string{}
		if instance.Port != "" {
			lines = append(lines, "Port: "+instance.Port)
		}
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
		if instance.Connections != nil {
			lines = append(lines, fmt.Sprintf("Connections: %d", *instance.Connections))
		}
		if len(lines) > 0 {
			ui.Text(strings.Join(lines, " · ")).Style(s.Of(
				s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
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
		ui.Text(fmt.Sprintf("%d", len(instance.Databases))).Style(s.Of(
			s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
		))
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
			row := ui.ButtonBase().Label(item.Name).Style(s.Of(
				s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
				s.Direction(s.Horizontal), s.Radius(iui.RadiusMark),
				s.Background(s.Transparent),
				s.Hover(s.Background(p.ContainerHighest.Alpha(0.5))),
			))
			if isSelected {
				row.Style(s.Background(p.ContainerHighest.Alpha(0.65)))
			}
			row.OnClick(func() { db.selectedDB.Set(item.Name) })
			row.Children(func() {
				ui.Text(item.Name).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface), s.NoShrink(true),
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
				if isSelected {
					meta = append(meta, "selected")
				}
				ui.Text(strings.Join(meta, " · ")).Style(s.Of(
					s.Grow(1), s.MinWidth(0), s.Font(uiFontSans), s.FontSize(12),
					s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
				))
			})
		}
		actions := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Padding(4, 0, 0, 0)))
		actions.Children(func() {
			disabled := db.busy.Get() || selected == ""
			iui.Button("Backup", iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
				OnClick: func() { a.requestDatabaseBackup(srv, m, st, selected) },
			})
			iui.Button("Restore", iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
				OnClick: func() { a.requestDatabaseRestore(srv, m, st, selected, "") },
			})
			for _, action := range databaseMaintenanceActionsFor(instance.Engine) {
				action := action
				iui.Button(action.label(), iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
					OnClick: func() { a.requestDatabaseMaintenance(srv, m, st, selected, action) },
				})
			}
		})
	})
}

func (a *App) pgBackRestCard(srv model.Server, m *serverMetric, st *serverDetailState, db *databaseTabState, status pgBackRestStatus, instance databaseInstance) {
	p := a.colors
	a.dbCard("pgBackRest", iui.RestoreIcon, nil, func() {
		lines := []string{}
		if status.Version != "" {
			lines = append(lines, status.Version)
		}
		if status.ConfigFile != "" {
			lines = append(lines, "Config: "+status.ConfigFile)
		}
		if len(lines) > 0 {
			ui.Text(strings.Join(lines, " · ")).Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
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
			row := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4), s.Padding(8), s.Radius(iui.RadiusMark)))
			row.Children(func() {
				ui.Text(stanza.Name).Style(s.Of(s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(p.OnSurface)))
				meta := []string{}
				if len(stanza.Databases) > 0 {
					meta = append(meta, "Databases: "+strings.Join(stanza.Databases, ", "))
				}
				if stanza.RepositoryPath != "" {
					meta = append(meta, "Repo: "+stanza.RepositoryPath)
				}
				if len(meta) > 0 {
					ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
				}
				if latest := stanza.latestBackup(); latest != nil {
					summary := latest.Label + " · " + latest.Type
					if latest.Timestamp != nil {
						summary += " · " + latest.Timestamp.Format("2006-01-02 15:04")
					}
					if latest.SizeBytes != nil {
						summary += " · " + formatContainerSize(*latest.SizeBytes)
					}
					ui.Text("Latest backup: " + summary).Style(s.Of(s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant)))
				} else {
					ui.Text("No backups yet.").Style(s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
				}
				buttons := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)))
				buttons.Children(func() {
					disabled := db.busy.Get()
					for _, bt := range []struct{ id, label string }{
						{"full", "Full"}, {"incr", "Incremental"}, {"diff", "Differential"},
					} {
						bt := bt
						iui.Button(bt.label, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
							OnClick: func() { a.requestPgBackRestBackup(srv, m, st, stanza.Name, bt.id) },
						})
					}
					iui.Button("Restore", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() {
							a.requestPgBackRestRestore(srv, m, st, stanza, "", instance.ServiceName)
						},
					})
					for _, backup := range stanza.Backups {
						backup := backup
						iui.Button("Restore "+backup.Label, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall, Disabled: disabled,
							OnClick: func() {
								a.requestPgBackRestRestore(srv, m, st, stanza, backup.Label, instance.ServiceName)
							},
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
		iui.IconButton("Refresh backups", iui.RefreshIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall,
			Disabled: db.backupsLoading.Get() || db.busy.Get(),
			OnClick:  func() { a.loadDatabaseBackups(srv, st) },
		})
	}, func() {
		row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
		row.Children(func() {
			field := iui.TextField(db.backupDir, iui.FieldOptions{
				Placeholder: "/var/backups/…", Size: iui.SizeSmall,
			})
			field.Style(s.Grow(1), s.MinWidth(0))
			iui.Button("List", iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: db.backupsLoading.Get(),
				OnClick: func() { a.loadDatabaseBackups(srv, st) },
			})
		})
		if db.backupsLoading.Get() && len(db.backups.Peek()) == 0 {
			ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
				ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(p.Primary))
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
			row := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(6, 8), s.Gap(10), s.Align(s.Center),
				s.Radius(iui.RadiusMark),
			))
			row.Children(func() {
				iui.DescriptionIcon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
				info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
				info.Children(func() {
					ui.Text(file.Name).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurface),
						s.NoWrap(true), s.Overflow(s.Clip),
					))
					meta := []string{}
					if file.SizeBytes != nil {
						meta = append(meta, formatContainerSize(*file.SizeBytes))
					}
					if file.ModifiedLabel != "" {
						meta = append(meta, file.ModifiedLabel)
					}
					ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
				})
				iui.IconButton("Restore "+file.Name, iui.RestoreIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: db.busy.Get(),
					OnClick: func() {
						a.requestDatabaseRestore(srv, m, st, db.selectedDB.Peek(), file.Path)
					},
				})
				iui.IconButton("Delete "+file.Name, iui.DeleteIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: db.busy.Get(),
					OnClick: func() { a.requestDeleteDatabaseBackup(srv, m, st, file) },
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
