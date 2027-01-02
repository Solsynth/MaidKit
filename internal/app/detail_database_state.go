package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

type databaseMetricsView struct {
	entry databaseEngineMetrics
	rates databaseMetricsRates
}

type databaseTabState struct {
	loading        *ui.Signal[bool]
	errMsg         *ui.Signal[string]
	busy           *ui.Signal[bool]
	result         *ui.Signal[*databaseInspectionResult]
	engine         *ui.Signal[string]
	metricsLoading *ui.Signal[bool]
	metricsError   *ui.Signal[string]
	metrics        *ui.Signal[*databaseMetricsView]
	backupDir      *ui.Signal[string]
	backupsLoading *ui.Signal[bool]
	backupsError   *ui.Signal[string]
	backups        *ui.Signal[[]databaseBackupFile]
	selectedDB     *ui.Signal[string]
	source         *ui.Signal[string]
	expandedStanza *ui.Signal[[]string]

	prevMetrics *databaseEngineMetrics
	prevAt      time.Time
}

func databaseStateFor(st *serverDetailState) *databaseTabState {
	return st.extraFor("database", func() any {
		return &databaseTabState{
			loading:        ui.NewSignal(false),
			errMsg:         ui.NewSignal(""),
			busy:           ui.NewSignal(false),
			result:         ui.NewSignal[*databaseInspectionResult](nil),
			engine:         ui.NewSignal(""),
			metricsLoading: ui.NewSignal(false),
			metricsError:   ui.NewSignal(""),
			metrics:        ui.NewSignal[*databaseMetricsView](nil),
			backupDir:      ui.NewSignal(""),
			backupsLoading: ui.NewSignal(false),
			backupsError:   ui.NewSignal(""),
			backups:        ui.NewSignalFunc[[]databaseBackupFile](nil, nil),
			selectedDB:     ui.NewSignal(""),
			source:         ui.NewSignal(""),
			expandedStanza: ui.NewSignalFunc[[]string](nil, nil),
		}
	}).(*databaseTabState)
}

func (db *databaseTabState) isStanzaExpanded(name string) bool {
	for _, s := range db.expandedStanza.Get() {
		if s == name {
			return true
		}
	}
	return false
}

func (db *databaseTabState) toggleStanzaExpanded(name string) {
	cur := db.expandedStanza.Peek()
	next := make([]string, 0, len(cur)+1)
	found := false
	for _, s := range cur {
		if s == name {
			found = true
			continue
		}
		next = append(next, s)
	}
	if !found {
		next = append(next, name)
	}
	db.expandedStanza.Set(next)
}

// loadServerDatabases inspects PostgreSQL/MySQL/MariaDB instances and
// pgBackRest over SSH, then loads metrics and backups for the selected engine.
func (a *App) loadServerDatabases(srv model.Server, m *serverMetric, st *serverDetailState) {
	db := databaseStateFor(st)
	if db.loading.Peek() {
		return
	}
	db.loading.Set(true)
	db.errMsg.Set("")
	db.source.Set("SSH")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err := a.detailRunCommand(ctx, srv, st, privilegedScriptCommand(srv.Username, databaseInspectionScript))
		a.post(func() {
			db.loading.Set(false)
			if err != nil {
				db.errMsg.Set(err.Error())
				return
			}
			result := parseDatabaseInspectionOutput(out)
			db.result.Set(&result)
			a.applyDatabaseSelection(db, result)
			a.loadDatabaseMetrics(srv, m, st)
			a.loadDatabaseBackups(srv, st)
		})
	}()
}

func (a *App) applyDatabaseSelection(db *databaseTabState, result databaseInspectionResult) {
	engine := databaseEngine(db.engine.Peek())
	if result.instanceFor(engine) == nil {
		engine = ""
		if result.instanceFor(dbEnginePostgres) != nil {
			engine = dbEnginePostgres
		} else if len(result.Instances) > 0 {
			engine = result.Instances[0].Engine
		}
		db.engine.Set(string(engine))
		if engine != "" {
			db.backupDir.Set(defaultDatabaseBackupDirectory(engine))
		}
		db.prevMetrics = nil
		db.prevAt = time.Time{}
		db.metrics.Set(nil)
	}
	instance := result.instanceFor(engine)
	if instance == nil {
		db.selectedDB.Set("")
		return
	}
	if db.backupDir.Peek() == "" && engine != "" {
		db.backupDir.Set(defaultDatabaseBackupDirectory(engine))
	}
	selected := db.selectedDB.Peek()
	valid := false
	for _, item := range instance.Databases {
		if item.Name == selected {
			valid = true
			break
		}
	}
	if !valid {
		db.selectedDB.Set(defaultDatabaseDatabaseName(instance))
	}
}

func defaultDatabaseDatabaseName(instance *databaseInstance) string {
	if instance == nil {
		return ""
	}
	system := map[string]bool{
		"template0": true, "template1": true, "postgres": true, "mysql": true,
		"information_schema": true, "performance_schema": true, "sys": true,
	}
	for _, item := range instance.Databases {
		if !system[strings.ToLower(item.Name)] {
			return item.Name
		}
	}
	if len(instance.Databases) > 0 {
		return instance.Databases[0].Name
	}
	return ""
}

func (a *App) selectDatabaseEngine(srv model.Server, m *serverMetric, st *serverDetailState, engine databaseEngine) {
	db := databaseStateFor(st)
	db.engine.Set(string(engine))
	db.selectedDB.Set("")
	db.backupDir.Set(defaultDatabaseBackupDirectory(engine))
	db.prevMetrics = nil
	db.prevAt = time.Time{}
	db.metrics.Set(nil)
	db.metricsError.Set("")
	if result := db.result.Peek(); result != nil {
		if instance := result.instanceFor(engine); instance != nil {
			db.selectedDB.Set(defaultDatabaseDatabaseName(instance))
		}
	}
	a.loadDatabaseMetrics(srv, m, st)
	a.loadDatabaseBackups(srv, st)
}

// loadDatabaseMetrics fetches the daemon's /api/v1/database-metrics first and
// falls back to the SSH probe when the daemon is absent or lacks the route.
func (a *App) loadDatabaseMetrics(srv model.Server, m *serverMetric, st *serverDetailState) {
	db := databaseStateFor(st)
	if db.metricsLoading.Peek() {
		return
	}
	engine := databaseEngine(db.engine.Peek())
	if engine == "" {
		db.metrics.Set(nil)
		return
	}
	db.metricsLoading.Set(true)
	db.metricsError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var snapshot *databaseMetricsSnapshot
		if m != nil {
			if daemon := m.getDaemon(); daemon != nil {
				if raw, err := daemon.GetRaw(ctx, "/api/v1/database-metrics"); err == nil {
					parsed := parseDatabaseMetrics(raw)
					if parsed.forEngine(engine) != nil {
						snapshot = &parsed
						a.post(func() { db.source.Set("MaidCafe") })
					}
				}
			}
		}
		var runErr error
		if snapshot == nil {
			script := postgresMetricsProbeScript
			if !engine.isPostgres() {
				script = mysqlMetricsProbeScript
			}
			out, err := a.detailRunCommand(ctx, srv, st, privilegedScriptCommand(srv.Username, script))
			if err != nil {
				runErr = err
			} else {
				parsed := parseDatabaseMetricsText(out)
				snapshot = &parsed
				a.post(func() { db.source.Set("SSH") })
			}
		}
		a.post(func() {
			db.metricsLoading.Set(false)
			if runErr != nil {
				db.metricsError.Set(runErr.Error())
				return
			}
			if snapshot == nil {
				db.metrics.Set(nil)
				return
			}
			entry := snapshot.forEngine(engine)
			if entry == nil {
				db.metrics.Set(nil)
				return
			}
			current := *entry
			rates := computeDatabaseRates(db.prevMetrics, db.prevAt, current, snapshot.CollectedAt)
			db.prevMetrics = &current
			db.prevAt = snapshot.CollectedAt
			db.metrics.Set(&databaseMetricsView{entry: current, rates: rates})
		})
	}()
}

// loadDatabaseBackups lists dump files in the current backup directory.
func (a *App) loadDatabaseBackups(srv model.Server, st *serverDetailState) {
	db := databaseStateFor(st)
	dir := strings.TrimSpace(db.backupDir.Peek())
	if dir == "" {
		db.backups.Set(nil)
		db.backupsError.Set("")
		return
	}
	if !isValidDatabaseDirectory(dir) {
		db.backupsError.Set("Invalid backup directory.")
		return
	}
	if db.backupsLoading.Peek() {
		return
	}
	db.backupsLoading.Set(true)
	db.backupsError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		out, err := a.detailRunCommand(ctx, srv, st, privilegedScriptCommand(srv.Username, databaseListBackupsScript(dir)))
		a.post(func() {
			db.backupsLoading.Set(false)
			if err != nil {
				db.backupsError.Set(err.Error())
				return
			}
			db.backups.Set(parseDatabaseBackupListing(out, dir))
		})
	}()
}

func (a *App) runDatabaseTask(srv model.Server, m *serverMetric, st *serverDetailState, title, script, successMessage string) {
	a.runDatabaseCommand(srv, m, st, title, privilegedScriptCommand(srv.Username, script), successMessage)
}

func (a *App) runDatabaseCommand(srv model.Server, m *serverMetric, st *serverDetailState, title, cmd, successMessage string) {
	db := databaseStateFor(st)
	if db.busy.Peek() {
		return
	}
	db.busy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		_, err := a.detailRunCommand(ctx, srv, st, cmd)
		a.post(func() {
			db.busy.Set(false)
			if err != nil {
				a.notify(iui.ToneDanger, fmt.Sprintf("%s failed: %v", title, err))
				return
			}
			if successMessage != "" {
				a.notify(iui.ToneSuccess, successMessage)
			}
			a.loadServerDatabases(srv, m, st)
		})
	}()
}

// makeServerMetricView is replaced where a metric is available; keep a nil-safe
// passthrough so reloads triggered by actions still refresh inspection/backups.

func (a *App) requestDatabaseBackup(srv model.Server, m *serverMetric, st *serverDetailState, database string) {
	db := databaseStateFor(st)
	engine := databaseEngine(db.engine.Peek())
	dir := strings.TrimSpace(db.backupDir.Peek())
	if engine == "" {
		a.notify(iui.ToneDanger, "No database engine selected.")
		return
	}
	if !isValidDatabaseName(database) {
		a.notify(iui.ToneDanger, "Invalid database name.")
		return
	}
	if !isValidDatabaseDirectory(dir) {
		a.notify(iui.ToneDanger, "Invalid backup directory.")
		return
	}
	file := databaseBackupFileName(engine, database, time.Now())
	script := databaseBackupScript(engine, database, dir, file, "")
	a.openConfirm(
		fmt.Sprintf("Backup %s?", database),
		fmt.Sprintf("Dump %s from %s into %s.", database, engine.label(), dir),
		"Backup database", iui.ToneNeutral, func() {
			a.confirmOpen.Set(false)
			a.runDatabaseTask(srv, m, st, "Backup "+database, script, "Backup saved to "+dir+"/"+file)
		})
}

func (a *App) requestDatabaseRestore(srv model.Server, m *serverMetric, st *serverDetailState, database, file string) {
	db := databaseStateFor(st)
	engine := databaseEngine(db.engine.Peek())
	if engine == "" {
		a.notify(iui.ToneDanger, "No database engine selected.")
		return
	}
	if !isValidDatabaseName(database) {
		a.notify(iui.ToneDanger, "Invalid database name.")
		return
	}
	if file == "" {
		if files := db.backups.Peek(); len(files) > 0 {
			file = files[0].Path
		}
	}
	if file == "" {
		a.notify(iui.ToneDanger, "No backup files to restore.")
		return
	}
	if !isValidRemoteBackupFile(file) {
		a.notify(iui.ToneDanger, "Invalid backup file path.")
		return
	}
	script := databaseRestoreScript(engine, database, file, "")
	a.openConfirm(
		fmt.Sprintf("Restore %s?", database),
		fmt.Sprintf("Restore %s into %s. Existing objects may be overwritten.", file, database),
		"Restore database", iui.ToneDanger, func() {
			a.confirmOpen.Set(false)
			a.runDatabaseTask(srv, m, st, "Restore "+database, script, "Restored "+database)
		})
}

func (a *App) requestDatabaseMaintenance(srv model.Server, m *serverMetric, st *serverDetailState, database string, action databaseMaintenanceAction) {
	db := databaseStateFor(st)
	engine := databaseEngine(db.engine.Peek())
	if engine == "" || !isValidDatabaseName(database) {
		a.notify(iui.ToneDanger, "Invalid maintenance target.")
		return
	}
	if !databaseMaintenanceAllowed(engine, action) {
		a.notify(iui.ToneDanger, fmt.Sprintf("%s is not supported for %s.", action.label(), engine.label()))
		return
	}
	script := databaseMaintenanceScript(engine, database, action, "")
	a.openConfirm(
		fmt.Sprintf("%s %s?", action.label(), database),
		fmt.Sprintf("Run %s on %s (%s).", action.label(), database, engine.label()),
		"Run "+action.label(), iui.ToneNeutral, func() {
			a.confirmOpen.Set(false)
			a.runDatabaseTask(srv, m, st, action.label()+" "+database, script, action.label()+" finished")
		})
}

func (a *App) requestDeleteDatabaseBackup(srv model.Server, m *serverMetric, st *serverDetailState, file databaseBackupFile) {
	if !isValidRemoteBackupFile(file.Path) {
		a.notify(iui.ToneDanger, "Invalid backup file path.")
		return
	}
	a.openConfirm(
		fmt.Sprintf("Delete %s?", file.Name),
		fmt.Sprintf("Remove %s from the host.", file.Path),
		"Delete backup", iui.ToneDanger, func() {
			a.confirmOpen.Set(false)
			a.runDatabaseTask(srv, m, st, "Delete backup", "rm -f -- "+shellSingleQuote(file.Path)+"\n", "Deleted "+file.Name)
		})
}

func (a *App) requestRestartDatabaseService(srv model.Server, m *serverMetric, st *serverDetailState, instance databaseInstance) {
	if strings.TrimSpace(instance.ServiceName) == "" {
		a.notify(iui.ToneDanger, "This engine has no systemd service to restart.")
		return
	}
	cmd, err := systemdActionCommand(srv.Username, "restart", instance.ServiceName)
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	a.openConfirm(
		fmt.Sprintf("Restart %s?", instance.ServiceName),
		fmt.Sprintf("Run systemctl restart %s from this server.", instance.ServiceName),
		"Restart service", iui.ToneNeutral, func() {
			a.confirmOpen.Set(false)
			a.runDatabaseCommand(srv, m, st, "Restart service", cmd, "Restarted "+instance.ServiceName)
		})
}

func (a *App) requestPgBackRestBackup(srv model.Server, m *serverMetric, st *serverDetailState, stanza, backupType string) {
	if !isValidPgBackRestName(stanza) {
		a.notify(iui.ToneDanger, "Invalid pgBackRest stanza.")
		return
	}
	if backupType != "full" && backupType != "incr" && backupType != "diff" {
		a.notify(iui.ToneDanger, "Unknown pgBackRest backup type.")
		return
	}
	label := map[string]string{"full": "full", "incr": "incremental", "diff": "differential"}[backupType]
	script := pgBackRestBackupScript(stanza, backupType)
	a.openConfirm(
		fmt.Sprintf("pgBackRest %s backup?", label),
		fmt.Sprintf("Run a %s backup for stanza %s.", label, stanza),
		"Run backup", iui.ToneNeutral, func() {
			a.confirmOpen.Set(false)
			a.runDatabaseTask(srv, m, st, "pgBackRest backup", script, "pgBackRest backup started")
		})
}

func (a *App) requestPgBackRestRestore(srv model.Server, m *serverMetric, st *serverDetailState, stanza pgBackRestStanza, set, serviceUnit string) {
	if !isValidPgBackRestName(stanza.Name) {
		a.notify(iui.ToneDanger, "Invalid pgBackRest stanza.")
		return
	}
	if set != "" && !isValidPgBackRestName(set) {
		a.notify(iui.ToneDanger, "Invalid pgBackRest backup set.")
		return
	}
	if serviceUnit != "" && !isValidSystemdUnitName(normalizeSystemdUnitName(serviceUnit)) {
		a.notify(iui.ToneDanger, "Invalid service unit.")
		return
	}
	script := pgBackRestRestoreScript(stanza.Name, set, serviceUnit)
	what := "the latest backup"
	if set != "" {
		what = "backup " + set
	}
	body := fmt.Sprintf("Restore %s for stanza %s with --delta. Current cluster contents may be overwritten.", what, stanza.Name)
	if serviceUnit != "" {
		body += " " + serviceUnit + " is stopped during the restore and started again."
	}
	a.openConfirm(
		fmt.Sprintf("Restore %s?", stanza.Name),
		body, "Restore backup", iui.ToneDanger, func() {
			a.confirmOpen.Set(false)
			a.runDatabaseTask(srv, m, st, "pgBackRest restore", script, "pgBackRest restore completed")
		})
}
