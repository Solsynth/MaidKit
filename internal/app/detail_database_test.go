package app

import (
	"strings"
	"testing"
	"time"
)

const databaseInspectionFixture = `
---MAIDKIT-DB-BEGIN---
---MAIDKIT-DB-PG---
version: 15.4 (Ubuntu 15.4-2.pgdg22.04+1)
service: postgresql@15-main
running: true
enabled: true
port: 5432
datadir: /var/lib/postgresql/15/main
config: /etc/postgresql/15/main/postgresql.conf
bin: /usr/lib/postgresql/15/bin
cli: /usr/lib/postgresql/15/bin/psql
databases:
db: template1|postgres|8019315|7.7 MB|UTF8
db: app|deploy|123456789|117.7 MB|UTF8
connections: 4
---MAIDKIT-DB-MYSQL---
version: mysqld  Ver 8.0.35 for Linux on x86_64
service: mysql
running: true
enabled: true
port: 3306
socket: /var/run/mysqld/mysqld.sock
datadir: /var/lib/mysql
config: /etc/mysql/my.cnf
cli: /usr/bin/mysql
error: database credentials are not available (root socket auth and /etc/mysql/debian.cnf both failed)
---MAIDKIT-DB-PGBACKREST---
version: pgBackRest 2.53
config: /etc/pgbackrest.conf
stanzas: main
info-json: [{"name":"main","backup":[{"label":"20240814-153641F","type":"full","timestamp":1723642601.642842,"size":3962121,"duration":0.39,"database":{"id":1,"name":"app"}}],"db":[{"id":1,"name":"app","repo":{"key":1,"cipher":"none","storage":"local","path":"/var/lib/pgbackrest","type":"repo1"}}]}]
---MAIDKIT-DB-END---
`

func TestParseDatabaseInspectionOutput(t *testing.T) {
	result := parseDatabaseInspectionOutput(databaseInspectionFixture)
	pg := result.instanceFor(dbEnginePostgres)
	if pg == nil {
		t.Fatal("expected postgres instance")
	}
	if pg.Version != "15.4 (Ubuntu 15.4-2.pgdg22.04+1)" || pg.ServiceName != "postgresql@15-main" {
		t.Fatalf("pg header = %+v", pg)
	}
	if pg.Running == nil || !*pg.Running || pg.Enabled == nil || !*pg.Enabled {
		t.Fatalf("pg state = %+v", pg)
	}
	if pg.Port != "5432" || pg.DataDirectory != "/var/lib/postgresql/15/main" ||
		pg.ConfigFile != "/etc/postgresql/15/main/postgresql.conf" ||
		pg.BinaryDirectory != "/usr/lib/postgresql/15/bin" || pg.Connections == nil || *pg.Connections != 4 {
		t.Fatalf("pg metadata = %+v", pg)
	}
	if len(pg.Databases) != 2 {
		t.Fatalf("pg databases = %+v", pg.Databases)
	}
	app := pg.Databases[1]
	if app.Name != "app" || app.Owner != "deploy" || app.SizeBytes == nil || *app.SizeBytes != 123456789 ||
		app.SizeLabel != "117.7 MB" || app.Encoding != "UTF8" {
		t.Fatalf("app db = %+v", app)
	}

	mysql := result.instanceFor(dbEngineMySQL)
	if mysql == nil || !strings.Contains(mysql.Version, "8.0.35") || mysql.ServiceName != "mysql" {
		t.Fatalf("mysql = %+v", mysql)
	}
	if mysql.Socket != "/var/run/mysqld/mysqld.sock" || len(mysql.Databases) != 0 || !strings.Contains(mysql.Error, "credentials") {
		t.Fatalf("mysql details = %+v", mysql)
	}

	pbr := result.PgBackRest
	if !pbr.Installed || pbr.Version != "pgBackRest 2.53" || pbr.ConfigFile != "/etc/pgbackrest.conf" {
		t.Fatalf("pgbackrest = %+v", pbr)
	}
	if len(pbr.Stanzas) != 1 {
		t.Fatalf("stanzas = %+v", pbr.Stanzas)
	}
	stanza := pbr.Stanzas[0]
	if stanza.Name != "main" || len(stanza.Databases) != 1 || stanza.Databases[0] != "app" ||
		stanza.RepositoryPath != "/var/lib/pgbackrest" || len(stanza.Backups) != 1 {
		t.Fatalf("stanza = %+v", stanza)
	}
	backup := stanza.Backups[0]
	if backup.Label != "20240814-153641F" || backup.Type != "full" ||
		backup.SizeBytes == nil || *backup.SizeBytes != 3962121 || backup.Database != "app" ||
		backup.Timestamp == nil || backup.Timestamp.Year() != 2024 {
		t.Fatalf("backup = %+v", backup)
	}
}

func TestParseDatabaseInspectionAbsentAndEmpty(t *testing.T) {
	absent := parseDatabaseInspectionOutput("---MAIDKIT-DB-BEGIN---\n---MAIDKIT-DB-PGBACKREST---\ninstalled: false\n---MAIDKIT-DB-END---\n")
	if absent.PgBackRest.Installed || len(absent.PgBackRest.Stanzas) != 0 {
		t.Fatalf("absent pgbackrest = %+v", absent.PgBackRest)
	}
	empty := parseDatabaseInspectionOutput("---MAIDKIT-DB-BEGIN---\n---MAIDKIT-DB-END---\n")
	if len(empty.Instances) != 0 {
		t.Fatalf("expected no instances, got %+v", empty.Instances)
	}
	// Missing outer markers still scans partial data.
	partial := parseDatabaseInspectionOutput(dbSectionPG + "\nversion: 16\nport: 5432\n")
	if len(partial.Instances) != 1 || partial.Instances[0].Version != "16" {
		t.Fatalf("partial parse = %+v", partial.Instances)
	}
}

func TestParsePgBackRestInfoJSON(t *testing.T) {
	stanzas := parsePgBackRestInfoJSON(`[{"name":"demo","backup":[{"label":"20240814-153641F","type":"full","timestamp":1723642601.642842,"size":3962121,"duration":0.39,"database":{"id":1,"name":"demo"}}],"db":[{"id":1,"name":"demo","repo":{"key":1,"cipher":"none","storage":"local","path":"/var/lib/pgbackrest","type":"repo1"}}]}]`)
	if len(stanzas) != 1 || stanzas[0].Name != "demo" || stanzas[0].RepositoryPath != "/var/lib/pgbackrest" {
		t.Fatalf("stanzas = %+v", stanzas)
	}
	if len(stanzas[0].Backups) != 1 || stanzas[0].Backups[0].Type != "full" {
		t.Fatalf("backups = %+v", stanzas[0].Backups)
	}
	if stanzas[0].Backups[0].Timestamp == nil || stanzas[0].Backups[0].Timestamp.Unix() != 1723642601 || stanzas[0].Backups[0].Timestamp.Nanosecond() != 643*int(time.Millisecond) {
		t.Fatalf("timestamp = %+v", stanzas[0].Backups[0].Timestamp)
	}

	current := parsePgBackRestInfoJSON(`[{"name":"main","repo":[{"path":"/srv/pgbackrest"}],"db":[{"name":"app"}],"backup":[{"label":"older","type":"full","timestamp":{"start":1700000000,"stop":1700000010},"database":[{"name":"app"}]},{"label":"newer","type":"incr","timestamp":{"start":1701000000,"stop":1701000010},"database":[{"name":"app"}]}]}]`)
	if len(current) != 1 || current[0].RepositoryPath != "/srv/pgbackrest" {
		t.Fatalf("current = %+v", current)
	}
	latest := current[0].latestBackup()
	if latest == nil || latest.Label != "newer" || latest.Database != "app" || latest.Timestamp == nil {
		t.Fatalf("latest = %+v", latest)
	}

	if got := parsePgBackRestInfoJSON("not json"); len(got) != 0 {
		t.Fatalf("malformed json = %+v", got)
	}
	if got := parsePgBackRestInfoJSON(`{"name":"x"}`); len(got) != 0 {
		t.Fatalf("object json = %+v", got)
	}
}

func TestParseDatabaseBackupListing(t *testing.T) {
	listing := "postgres-app-20260816-093000.dump\t3962121\t2026-08-16 09:30\n" +
		"mysql-app-20260815-221500.sql.gz\t1024\t2026-08-15 22:15\n"
	files := parseDatabaseBackupListing(listing, "/var/backups/pg")
	if len(files) != 2 {
		t.Fatalf("files = %+v", files)
	}
	if files[0].Name != "postgres-app-20260816-093000.dump" || files[0].Path != "/var/backups/pg/postgres-app-20260816-093000.dump" ||
		files[0].SizeBytes == nil || *files[0].SizeBytes != 3962121 || files[0].ModifiedLabel != "2026-08-16 09:30" {
		t.Fatalf("first = %+v", files[0])
	}
	skipped := parseDatabaseBackupListing("broken\n\t\t\nfile.sql\t123\t2026-08-16 09:30\n", "/backups")
	if len(skipped) != 1 || skipped[0].Name != "file.sql" {
		t.Fatalf("skipped = %+v", skipped)
	}
}

func TestParseDatabaseMetricsJSONAndText(t *testing.T) {
	snap := parseDatabaseMetrics(map[string]any{
		"engines": []any{
			map[string]any{
				"engine": "postgres", "available": true, "version": "15.4",
				"connections": 4, "max_connections": 100, "memory_bytes": 134217728,
				"cache_hit_ratio": 0.99, "commits": 105, "rollbacks": 1,
				"blks_hit": 9958, "blks_read": 52, "deadlocks": 0, "temp_bytes": 4096,
				"databases": []any{
					map[string]any{
						"name": "app", "connections": 3, "commits": 100, "rollbacks": 1,
						"blks_hit": 9950, "blks_read": 50,
					},
				},
			},
			map[string]any{
				"engine": "mariadb", "available": true, "connections": 5,
				"max_connections": 151, "memory_bytes": 134217728, "memory_used_bytes": 67108864,
				"cache_hit_ratio": 0.998, "queries": 123456, "slow_queries": 3, "uptime_seconds": 99999,
			},
		},
	})
	pg := snap.forEngine(dbEnginePostgres)
	if pg == nil || pg.Connections == nil || *pg.Connections != 4 || pg.MaxConnections == nil || *pg.MaxConnections != 100 ||
		pg.MemoryBytes == nil || *pg.MemoryBytes != 134217728 || pg.Commits == nil || *pg.Commits != 105 ||
		len(pg.Databases) != 1 || pg.Databases[0].Name != "app" || *pg.Databases[0].Connections != 3 {
		t.Fatalf("pg = %+v", pg)
	}
	mysql := snap.forEngine(dbEngineMySQL)
	if mysql == nil || mysql.Engine != dbEngineMariaDB || mysql.Queries == nil || *mysql.Queries != 123456 ||
		mysql.MemoryUsedBytes == nil || *mysql.MemoryUsedBytes != 67108864 {
		t.Fatalf("mysql = %+v", mysql)
	}
	unknown := parseDatabaseMetrics(map[string]any{"engines": []any{
		map[string]any{"engine": "oracle", "available": true},
		"not a map",
		map[string]any{"engine": "postgres", "available": false, "error": "nope"},
	}})
	if len(unknown.Engines) != 1 || unknown.Engines[0].Available || unknown.Engines[0].Error != "nope" {
		t.Fatalf("unknown = %+v", unknown.Engines)
	}

	pgText := parseDatabaseMetricsText(`
--DB-PG-ROWS--
app|3|100|1|50|9950|0|4096
template1|0|5|0|2|8|0|0
--DB-PG-MAXCONN--
100
--DB-PG-SHARED--
128MB
--DB-PG-VERSION--
postgres (PostgreSQL) 15.4 (Ubuntu 15.4-2.pgdg22.04+1)
`)
	pgEntry := pgText.forEngine(dbEnginePostgres)
	if pgEntry == nil || *pgEntry.Connections != 3 || *pgEntry.MaxConnections != 100 ||
		*pgEntry.MemoryBytes != 128<<20 || *pgEntry.Commits != 105 || *pgEntry.TempBytes != 4096 {
		t.Fatalf("pg text = %+v", pgEntry)
	}
	if pgEntry.Version != "15.4 (Ubuntu 15.4-2.pgdg22.04+1)" || pgEntry.CacheHitRatio == nil ||
		*pgEntry.CacheHitRatio < 0.9948 || *pgEntry.CacheHitRatio > 0.99481 || len(pgEntry.Databases) != 2 {
		t.Fatalf("pg text extras = %+v", pgEntry)
	}

	myText := parseDatabaseMetricsText(`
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
`)
	my := myText.forEngine(dbEngineMySQL)
	if my == nil || my.Engine != dbEngineMariaDB || *my.Connections != 5 || *my.MaxConnections != 151 ||
		*my.MemoryBytes != 134217728 || *my.MemoryUsedBytes != 4096*16384 || *my.MemoryDirtyBytes != 64*16384 ||
		*my.Queries != 123456 || *my.SlowQueries != 3 || my.CacheHitRatio == nil {
		t.Fatalf("mysql text = %+v", my)
	}
	if empty := parseDatabaseMetricsText("--DB-PG-ROWS--\n"); len(empty.Engines) != 0 {
		t.Fatalf("empty probe = %+v", empty.Engines)
	}
}

func TestComputeDatabaseRates(t *testing.T) {
	prev := databaseEngineMetrics{Engine: dbEnginePostgres, Available: true}
	commits, rollbacks := 1000, 10
	prev.Commits, prev.Rollbacks = &commits, &rollbacks
	curCommits, curRollbacks := 1060, 12
	cur := databaseEngineMetrics{Engine: dbEnginePostgres, Available: true, Commits: &curCommits, Rollbacks: &curRollbacks}
	rates := computeDatabaseRates(&prev, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), cur, time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC))
	if rates.TransactionsPerSecond == nil || *rates.TransactionsPerSecond < 1.0333 || *rates.TransactionsPerSecond > 1.0334 {
		t.Fatalf("rates = %+v", rates)
	}
	if rates.QueriesPerSecond != nil {
		t.Fatalf("unexpected qps: %+v", rates)
	}

	pq, cq := 10000, 11200
	qPrev := databaseEngineMetrics{Engine: dbEngineMySQL, Available: true, Queries: &pq}
	qCur := databaseEngineMetrics{Engine: dbEngineMySQL, Available: true, Queries: &cq}
	qRates := computeDatabaseRates(&qPrev, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), qCur, time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC))
	if qRates.QueriesPerSecond == nil || *qRates.QueriesPerSecond < 119.999 || *qRates.QueriesPerSecond > 120.001 {
		t.Fatalf("qps = %+v", qRates)
	}

	// Counter resets clamp to nil.
	lowCommits, lowRollbacks := 100, 1
	reset := databaseEngineMetrics{Engine: dbEnginePostgres, Available: true, Commits: &lowCommits, Rollbacks: &lowRollbacks}
	resetRates := computeDatabaseRates(&prev, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), reset, time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC))
	if resetRates.TransactionsPerSecond != nil {
		t.Fatalf("reset rates = %+v", resetRates)
	}
	if empty := computeDatabaseRates(nil, time.Time{}, cur, time.Now()); empty.TransactionsPerSecond != nil {
		t.Fatalf("missing previous = %+v", empty)
	}
}

func TestDatabaseValidationAndCommands(t *testing.T) {
	if isValidDatabaseName("app; rm -rf /") || isValidDatabaseName("") || !isValidDatabaseName("app-1_$x") {
		t.Fatal("database name validation wrong")
	}
	if isValidDatabaseDirectory("/var/backups/../etc") || !isValidDatabaseDirectory("/var/backups/postgresql") {
		t.Fatal("directory validation wrong")
	}
	if isValidRemoteBackupFile("/tmp/x;rm") || isValidRemoteBackupFile("/tmp/../x.dump") || !isValidRemoteBackupFile("/var/backups/app.dump") {
		t.Fatal("file validation wrong")
	}
	if isValidPgBackRestName("main;rm") || !isValidPgBackRestName("main-1") {
		t.Fatal("pgbackrest validation wrong")
	}

	pgBackup := databaseBackupScript(dbEnginePostgres, "app", "/var/backups/postgresql", "postgres-app-20260101-000000.dump", "")
	for _, want := range []string{"pg_dump -Fc", "--no-owner", "--dbname='app'", "chown postgres:postgres", databaseBackupPathMarker} {
		if !strings.Contains(pgBackup, want) {
			t.Errorf("pg backup missing %q: %s", want, pgBackup)
		}
	}
	myBackup := databaseBackupScript(dbEngineMySQL, "app", "/var/backups/mysql", "mysql-app.sql.gz", "pw")
	for _, want := range []string{"mysqldump", "--single-transaction", "--databases 'app'", "PW='pw'", "password=%s", "gzip >"} {
		if !strings.Contains(myBackup, want) {
			t.Errorf("mysql backup missing %q: %s", want, myBackup)
		}
	}
	pgRestore := databaseRestoreScript(dbEnginePostgres, "app", "/var/backups/postgresql/x.dump", "")
	if !strings.Contains(pgRestore, "pg_restore --clean --if-exists") || !strings.Contains(pgRestore, "/var/backups/postgresql/x.dump") {
		t.Errorf("pg restore = %s", pgRestore)
	}
	myRestore := databaseRestoreScript(dbEngineMariaDB, "app", "/var/backups/mysql/x.sql.gz", "")
	if !strings.Contains(myRestore, "gunzip -c '/var/backups/mysql/x.sql.gz'") {
		t.Errorf("mysql restore = %s", myRestore)
	}
	pgMaint := databaseMaintenanceScript(dbEnginePostgres, "app", dbActionVacuumAnalyze, "")
	if !strings.Contains(pgMaint, "vacuumdb --analyze --verbose --dbname='app'") {
		t.Errorf("pg maintenance = %s", pgMaint)
	}
	myMaint := databaseMaintenanceScript(dbEngineMySQL, "app", dbActionRepair, "")
	if !strings.Contains(myMaint, "$MYSQLCHECK") || !strings.Contains(myMaint, "--repair --databases 'app'") {
		t.Errorf("mysql maintenance = %s", myMaint)
	}

	pbrBackup := pgBackRestBackupScript("main", "full")
	if !strings.Contains(pbrBackup, "--stanza='main'") || !strings.Contains(pbrBackup, "--type=full backup") {
		t.Errorf("pgbackrest backup = %s", pbrBackup)
	}
	pbrRestore := pgBackRestRestoreScript("main", "20240101-000000F", "postgresql@15-main")
	for _, want := range []string{"--set='20240101-000000F'", "--delta restore", "systemctl stop", "systemctl start", "postgresql@15-main"} {
		if !strings.Contains(pbrRestore, want) {
			t.Errorf("pgbackrest restore missing %q: %s", want, pbrRestore)
		}
	}

	if cmd := privilegedScriptCommand("root", "echo hi"); strings.HasPrefix(cmd, "sudo") {
		t.Errorf("root command should not sudo: %q", cmd)
	}
	if cmd := privilegedScriptCommand("ubuntu", "echo hi"); !strings.HasPrefix(cmd, "sudo -n sh -c ") {
		t.Errorf("non-root command should sudo: %q", cmd)
	}
	if name := databaseBackupFileName(dbEnginePostgres, "app", time.Date(2026, 8, 16, 9, 30, 0, 0, time.UTC)); name != "postgres-app-20260816-093000.dump" {
		t.Errorf("backup filename = %q", name)
	}
	if name := databaseBackupFileName(dbEngineMySQL, "app", time.Date(2026, 8, 16, 9, 30, 0, 0, time.UTC)); name != "mysql-app-20260816-093000.sql.gz" {
		t.Errorf("backup filename = %q", name)
	}
	if !databaseMaintenanceAllowed(dbEnginePostgres, dbActionAnalyze) || databaseMaintenanceAllowed(dbEnginePostgres, dbActionRepair) {
		t.Error("maintenance action gate wrong")
	}
}
