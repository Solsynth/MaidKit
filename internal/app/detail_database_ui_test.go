package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

const databaseMetricsFixtureText = `
--DB-PG-ROWS--
app|3|100|1|50|9950|0|4096
template1|0|5|0|2|8|0|0
--DB-PG-MAXCONN--
100
--DB-PG-SHARED--
128MB
--DB-PG-VERSION--
postgres (PostgreSQL) 15.4 (Ubuntu 15.4-2.pgdg22.04+1)
`

const databaseMySQLMetricsFixtureText = `
--DB-MY-STATUS--
Threads_connected	5
Max_used_connections	12
Threads_running	1
Innodb_buffer_pool_pages_total	8192
Innodb_buffer_pool_pages_data	4096
Innodb_buffer_pool_pages_dirty	64
Innodb_buffer_pool_read_requests	100000
Innodb_buffer_pool_reads	200
Queries	123456
Slow_queries	3
Uptime	99999
Innodb_page_size	16384
--DB-MY-VARS--
innodb_buffer_pool_size	134217728
max_connections	151
--DB-MY-VERSION--
10.11.6-MariaDB-0+deb12u1
`

func databaseFixtureRunner(calls *detailCalls) func(context.Context, model.Server, string) (string, error) {
	return func(ctx context.Context, srv model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "---MAIDKIT-DB-BEGIN---"):
			return databaseInspectionFixture, nil
		case strings.Contains(cmd, "--DB-PG-ROWS--"):
			return databaseMetricsFixtureText, nil
		case strings.Contains(cmd, "--DB-MY-STATUS--"):
			return databaseMySQLMetricsFixtureText, nil
		case strings.Contains(cmd, " -maxdepth 1 -type f -printf "):
			return "postgres-app-20260816-093000.dump\t3962121\t2026-08-16 09:30\n", nil
		case strings.Contains(cmd, "pg_dump"), strings.Contains(cmd, "pg_restore"),
			strings.Contains(cmd, "vacuumdb"), strings.Contains(cmd, "pgbackrest"),
			strings.Contains(cmd, "rm -f --"), strings.Contains(cmd, "systemctl restart"):
			return "", nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}
}

func TestDetailDatabasesTabInspectAndActions(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	calls := &detailCalls{}
	st.exec = databaseFixtureRunner(calls)
	db := databaseStateFor(st)

	tt.Resize(1900, 1600)
	tt.Frame()
	if err := tt.Click("Databases"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("PostgreSQL") && tt.HasText("app") && tt.HasText("postgres-app-20260816-093000.dump")
	}, "database inspection, metrics and backups")
	if !tt.HasText("15.4 (Ubuntu 15.4-2.pgdg22.04+1)") {
		t.Fatalf("missing version text: %q", tt.Texts())
	}
	if !tt.HasText("postgresql@15-main") || !tt.HasText("117.7 MB") {
		t.Fatalf("missing instance/database details: %q", tt.Texts())
	}
	if !tt.HasText("Performance") || !tt.HasText("Connections: 3 / 100") || !tt.HasText("Cache hit ratio: 99.5%") {
		t.Fatalf("missing performance metrics: %q", tt.Texts())
	}
	if !tt.HasText("pgBackRest") || !tt.HasText("20240814-153641F") {
		t.Fatalf("missing pgBackRest details: %q", tt.Texts())
	}
	if !tt.HasText("VACUUM ANALYZE") || !tt.HasText("ANALYZE") {
		t.Fatalf("missing maintenance actions: %q", tt.Texts())
	}
	noUntracked(t, tt)

	waitIdle := func() {
		waitFor(t, tt, func() bool { return !db.loading.Peek() && !db.busy.Peek() }, "database idle")
	}

	// Backup the selected database (default app, skipping system databases).
	if err := tt.Click("Backup"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Backup app?") }, "backup confirm")
	if err := tt.Click("Backup database"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return calls.countContaining("pg_dump") == 1 }, "pg_dump command")
	waitIdle()

	// VACUUM ANALYZE confirmation and command.
	if err := tt.Click("VACUUM ANALYZE"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("VACUUM ANALYZE app?") }, "maintenance confirm")
	if err := tt.Click("Run VACUUM ANALYZE"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return calls.countContaining("vacuumdb --analyze --verbose") == 1 }, "vacuumdb command")
	waitIdle()

	// pgBackRest full backup.
	if err := tt.Click("Full"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("pgBackRest full backup?") }, "pgbackrest backup confirm")
	if err := tt.Click("Run backup"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("--type=full backup") == 1
	}, "pgbackrest backup command")
	waitIdle()

	// Restore the listed dump into the selected database.
	if err := tt.Click("Restore postgres-app-20260816-093000.dump"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Restore app?") }, "restore confirm")
	if err := tt.Click("Restore database"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return calls.countContaining("pg_restore --clean --if-exists") == 1 }, "pg_restore command")
	waitIdle()

	// Delete a dump file.
	if err := tt.Click("Delete postgres-app-20260816-093000.dump"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Delete postgres-app-20260816-093000.dump?")
	}, "delete backup confirm")
	if err := tt.Click("Delete backup"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return calls.countContaining("rm -f --") == 1 }, "delete backup command")
	waitIdle()

	// Service restart uses systemctl and confirms first.
	if err := tt.Click("Restart service postgresql@15-main"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Restart postgresql@15-main?") }, "restart confirm")
	if err := tt.Click("Restart service"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("systemctl restart") == 1
	}, "systemctl restart command")
	waitIdle()

	// Engine selector switches to MySQL and shows its error + maintenance set.
	if err := tt.Click("MySQL"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("8.0.35") && tt.HasText("credentials")
	}, "mysql engine view")
	if db.engine.Peek() != "mysql" {
		t.Fatalf("expected mysql engine selected, got %q", db.engine.Peek())
	}
	noUntracked(t, tt)
}
