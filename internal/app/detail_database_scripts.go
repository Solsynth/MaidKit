package app

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	dbSafeDirectoryPattern = regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`)
	dbSafeNamePattern      = regexp.MustCompile(`^[A-Za-z0-9_$.-]+$`)
	dbSafeFilePattern      = regexp.MustCompile(`^/[A-Za-z0-9_./-]+\.[A-Za-z0-9.]+$`)
	dbSafePgBackRest       = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func isValidDatabaseDirectory(value string) bool {
	return dbSafeDirectoryPattern.MatchString(value) && !strings.Contains(value, "..")
}

func isValidDatabaseName(value string) bool {
	return dbSafeNamePattern.MatchString(value)
}

func isValidRemoteBackupFile(value string) bool {
	return dbSafeFilePattern.MatchString(value) && !strings.Contains(value, "..")
}

func isValidPgBackRestName(value string) bool {
	return dbSafePgBackRest.MatchString(value)
}

func defaultDatabaseBackupDirectory(engine databaseEngine) string {
	if engine.isPostgres() {
		return "/var/backups/postgresql"
	}
	return "/var/backups/mysql"
}

// privilegedScriptCommand wraps a script for the SSH user, elevating with
// non-interactive sudo when the user is not root.
func privilegedScriptCommand(username, script string) string {
	return rootCommandPrefix(username) + "sh -c " + shellSingleQuote(script)
}

func databaseBackupFileName(engine databaseEngine, database string, now time.Time) string {
	ext := ".sql.gz"
	if engine.isPostgres() {
		ext = ".dump"
	}
	return fmt.Sprintf("%s-%s-%s%s", engine, database, now.Format("20060102-150405"), ext)
}

func databaseListBackupsScript(directory string) string {
	return "find " + shellSingleQuote(directory) +
		" -maxdepth 1 -type f -printf '%f\\t%s\\t%TY-%Tm-%Td %TH:%TM\\n' 2>/dev/null || true\n"
}

const dbPgBinDiscovery = `
PGBIN=$(for d in /usr/pgsql-*/bin /usr/lib/postgresql/*/bin /usr/local/pgsql/bin; do
  [ -d "$d" ] && echo "$d"
done | sort -V | tail -n 1)
if [ -z "$PGBIN" ]; then
  PGBIN=$(dirname "$(command -v pg_dump 2>/dev/null)" 2>/dev/null)
fi
`

const dbMySQLCliDiscovery = `
MYSQL=$(command -v mysql 2>/dev/null || command -v mariadb 2>/dev/null || true)
MYSQLDUMP=$(command -v mysqldump 2>/dev/null || command -v mariadb-dump 2>/dev/null || true)
MYSQLCHECK=$(command -v mysqlcheck 2>/dev/null || command -v mariadb-check 2>/dev/null || true)
`

const dbMySQLAuthSetup = `
AUTH=""
CNF=""
cleanup_cnf() { [ -n "$CNF" ] && rm -f "$CNF"; }
trap cleanup_cnf EXIT
if [ -n "$PW" ]; then
  CNF=$(mktemp /tmp/maidkit-mysql.XXXXXX.cnf) || exit 1
  chmod 600 "$CNF"
  printf '[client]\nuser=root\npassword=%s\n' "$PW" > "$CNF"
  AUTH="--defaults-extra-file=$CNF"
elif [ -n "$MYSQL" ] && "$MYSQL" -N -e 'SELECT 1' >/dev/null 2>&1; then
  AUTH=""
elif [ -f /etc/mysql/debian.cnf ]; then
  AUTH="--defaults-file=/etc/mysql/debian.cnf"
else
  echo "MySQL credentials unavailable: root socket auth failed and /etc/mysql/debian.cnf is missing." >&2
  exit 1
fi
`

func databaseBackupScript(engine databaseEngine, database, directory, file, mysqlPassword string) string {
	quotedPath := shellSingleQuote(directory + "/" + file)
	if engine.isPostgres() {
		return "set -e\n" + dbPgBinDiscovery +
			"if [ -z \"$PGBIN\" ]; then echo \"pg_dump not found\" >&2; exit 1; fi\n" +
			"mkdir -p " + shellSingleQuote(directory) + "\n" +
			"chown postgres:postgres " + shellSingleQuote(directory) + " 2>/dev/null || true\n" +
			"su -s /bin/sh postgres -c \"$PGBIN/pg_dump -Fc --no-owner --dbname=" + shellSingleQuote(database) + "\" > " + quotedPath + "\n" +
			"echo '" + databaseBackupPathMarker + directory + "/" + file + "'\n"
	}
	pw := "''"
	if mysqlPassword != "" {
		pw = shellSingleQuote(mysqlPassword)
	}
	return "set -e\n" + dbMySQLCliDiscovery +
		"if [ -z \"$MYSQLDUMP\" ]; then echo \"mysqldump not found\" >&2; exit 1; fi\n" +
		"PW=" + pw + "\n" + dbMySQLAuthSetup +
		"mkdir -p " + shellSingleQuote(directory) + "\n" +
		"chown mysql:mysql " + shellSingleQuote(directory) + " 2>/dev/null || true\n" +
		"\"$MYSQLDUMP\" $AUTH --single-transaction --routines --triggers --databases " + shellSingleQuote(database) + " | gzip > " + quotedPath + "\n" +
		"echo '" + databaseBackupPathMarker + directory + "/" + file + "'\n"
}

func databaseRestoreScript(engine databaseEngine, database, file, mysqlPassword string) string {
	if engine.isPostgres() {
		return "set -e\n" + dbPgBinDiscovery +
			"if [ -z \"$PGBIN\" ]; then echo \"psql not found\" >&2; exit 1; fi\n" +
			"su -s /bin/sh postgres -c \"$PGBIN/createdb -O postgres " + shellSingleQuote(database) + "\" 2>/dev/null || true\n" +
			"su -s /bin/sh postgres -c \"$PGBIN/pg_restore --clean --if-exists --no-owner -d " + shellSingleQuote(database) + " " + shellSingleQuote(file) + "\"\n"
	}
	pw := "''"
	if mysqlPassword != "" {
		pw = shellSingleQuote(mysqlPassword)
	}
	return "set -e\n" + dbMySQLCliDiscovery +
		"if [ -z \"$MYSQL\" ]; then echo \"mysql not found\" >&2; exit 1; fi\n" +
		"PW=" + pw + "\n" + dbMySQLAuthSetup +
		"gunzip -c " + shellSingleQuote(file) + " | \"$MYSQL\" $AUTH\n"
}

func databaseMaintenanceScript(engine databaseEngine, database string, action databaseMaintenanceAction, mysqlPassword string) string {
	if engine.isPostgres() {
		flags := "--verbose"
		switch action {
		case dbActionVacuumAnalyze:
			flags = "--analyze --verbose"
		case dbActionAnalyze:
			flags = "--analyze-only --verbose"
		}
		return "set -e\n" + dbPgBinDiscovery +
			"if [ -z \"$PGBIN\" ]; then echo \"vacuumdb not found\" >&2; exit 1; fi\n" +
			"su -s /bin/sh postgres -c \"$PGBIN/vacuumdb " + flags + " --dbname=" + shellSingleQuote(database) + "\"\n"
	}
	flag := "--check"
	switch action {
	case dbActionCheck:
		flag = "--check"
	case dbActionAnalyze:
		flag = "--analyze"
	case dbActionOptimize:
		flag = "--optimize"
	case dbActionRepair:
		flag = "--repair"
	}
	pw := "''"
	if mysqlPassword != "" {
		pw = shellSingleQuote(mysqlPassword)
	}
	return "set -e\n" + dbMySQLCliDiscovery +
		"if [ -z \"$MYSQLCHECK\" ]; then echo \"mysqlcheck not found\" >&2; exit 1; fi\n" +
		"PW=" + pw + "\n" + dbMySQLAuthSetup +
		"\"$MYSQLCHECK\" $AUTH " + flag + " --databases " + shellSingleQuote(database) + "\n"
}

func pgBackRestBackupScript(stanza, backupType string) string {
	quoted := shellSingleQuote(stanza)
	return `
PBR=$(command -v pgbackrest 2>/dev/null || true)
if [ -z "$PBR" ]; then echo "pgbackrest not found" >&2; exit 1; fi
su -s /bin/sh postgres -c "$PBR --stanza=` + quoted + ` --type=` + backupType + ` backup"
RC=$?
if [ $RC -ne 0 ]; then
  echo "Running as postgres failed (rc=$RC), retrying as root"
  "$PBR" --stanza=` + quoted + ` --type=` + backupType + ` backup
fi
`
}

func pgBackRestRestoreScript(stanza, set, serviceUnit string) string {
	quoted := shellSingleQuote(stanza)
	setArg := ""
	if set != "" {
		setArg = " --set=" + shellSingleQuote(set)
	}
	unitArg := ""
	if serviceUnit != "" {
		unitArg = shellSingleQuote(serviceUnit)
	}
	return `
PBR=$(command -v pgbackrest 2>/dev/null || true)
if [ -z "$PBR" ]; then echo "pgbackrest not found" >&2; exit 1; fi
UNIT=` + unitArg + `
[ -n "$UNIT" ] && { echo "Stopping $UNIT..."; systemctl stop "$UNIT" 2>/dev/null || true; }
su -s /bin/sh postgres -c "$PBR --stanza=` + quoted + ` --delta restore` + setArg + `"
RC=$?
if [ $RC -ne 0 ]; then
  echo "Running as postgres failed (rc=$RC), retrying as root"
  "$PBR" --stanza=` + quoted + ` --delta restore` + setArg + `
  RC=$?
fi
if [ $RC -ne 0 ]; then
  echo "Restore failed with exit code $RC" >&2
  [ -n "$UNIT" ] && { echo "Restarting $UNIT..."; systemctl start "$UNIT" 2>/dev/null || true; }
  exit $RC
fi
[ -n "$UNIT" ] && { echo "Starting $UNIT..."; systemctl start "$UNIT" 2>/dev/null || true; }
echo "pgBackRest restore completed."
`
}
