package app

const databaseInspectionScript = `
echo '---MAIDKIT-DB-BEGIN---'
unit_active() {
  if [ -z "$1" ] || ! command -v systemctl >/dev/null 2>&1; then
    echo unknown; return
  fi
  case "$(systemctl is-active "$1" 2>/dev/null)" in
    active) echo true ;;
    inactive|failed|activating|deactivating) echo false ;;
    *) echo unknown ;;
  esac
}
unit_enabled() {
  if [ -z "$1" ] || ! command -v systemctl >/dev/null 2>&1; then
    echo unknown; return
  fi
  case "$(systemctl is-enabled "$1" 2>/dev/null)" in
    enabled|static|indirect|alias|generated) echo true ;;
    disabled|masked) echo false ;;
    *) echo unknown ;;
  esac
}
first_unit() {
  if command -v systemctl >/dev/null 2>&1; then
    systemctl list-unit-files --no-pager --no-legend 2>/dev/null | awk -v p="$1" '$1 ~ p {print $1; exit}'
  fi
}
process_running() {
  command -v pgrep >/dev/null 2>&1 && pgrep -x "$1" >/dev/null 2>&1 && echo true || echo unknown
}

echo '---MAIDKIT-DB-PG---'
PGBIN=$(for d in /usr/pgsql-*/bin /usr/lib/postgresql/*/bin /usr/local/pgsql/bin; do
  [ -d "$d" ] && echo "$d"
done | sort -V | tail -n 1)
PGTOOL=""
if [ -n "$PGBIN" ] && [ -x "$PGBIN/psql" ]; then
  PGTOOL="$PGBIN/psql"
else
  PGTOOL=$(command -v psql 2>/dev/null || true)
fi
if [ -n "$PGTOOL" ]; then
  PGVER=""
  if [ -n "$PGBIN" ] && [ -x "$PGBIN/postgres" ]; then
    PGVER=$("$PGBIN/postgres" --version 2>/dev/null | sed 's/^postgres (PostgreSQL) //')
  fi
  [ -z "$PGVER" ] && [ -n "$PGTOOL" ] && PGVER=$("$PGTOOL" --version 2>/dev/null | sed 's/^psql (PostgreSQL) //')
  [ -n "$PGVER" ] && echo "version: $PGVER"
  PGUNIT=$(first_unit '^postgresql\.service$')
  if [ -z "$PGUNIT" ]; then
    PGUNIT=$(first_unit '^postgresql@')
    if [ -n "$PGUNIT" ] && command -v systemctl >/dev/null 2>&1; then
      INST=$(systemctl list-units --type=service --state=active --no-legend --no-pager 2>/dev/null | awk '$1 ~ /^postgresql@/ {print $1; exit}')
      [ -n "$INST" ] && PGUNIT=$INST
    fi
  fi
  [ -z "$PGUNIT" ] && PGUNIT=$(first_unit '^postgresql-')
  [ -n "$PGUNIT" ] && echo "service: $PGUNIT"
  RUNNING=$(unit_active "$PGUNIT")
  if [ "$RUNNING" = unknown ]; then RUNNING=$(process_running postgres); fi
  echo "running: $RUNNING"
  echo "enabled: $(unit_enabled "$PGUNIT")"
  PORT=""
  DATADIR=""
  CONFIG=""
  if command -v pg_lsclusters >/dev/null 2>&1; then
    INFO=$(pg_lsclusters -h 2>/dev/null | head -n 1)
    if [ -n "$INFO" ]; then
      PORT=$(echo "$INFO" | awk '{print $3}')
      DATADIR=$(echo "$INFO" | awk '{print $5}')
      CONFIG=$(echo "$INFO" | awk '{print $6}')
    fi
  fi
  if [ -z "$PORT" ] && [ -n "$PGUNIT" ] && command -v systemctl >/dev/null 2>&1; then
    EXEC=$(systemctl show "$PGUNIT" -p ExecStart --no-pager 2>/dev/null | sed 's/^ExecStart=//')
    PORT=$(echo "$EXEC" | grep -oE -- '-p [0-9]+' | head -n 1 | awk '{print $2}')
    [ -z "$DATADIR" ] && DATADIR=$(echo "$EXEC" | grep -oE -- '(-D|--data-directory) [^ ]+' | awk '{print $2}')
  fi
  if [ -z "$PORT" ]; then
    PORT=$(ss -lntp 2>/dev/null | grep -i postgres | grep -oE ':[0-9]+ ' | head -n 1 | tr -d ' :')
  fi
  [ -n "$PORT" ] && echo "port: $PORT" || echo "port: 5432"
  [ -z "$DATADIR" ] && DATADIR=$(ls -d /var/lib/postgresql/*/main /var/lib/pgsql/data /var/lib/postgresql/data 2>/dev/null | head -n 1)
  [ -n "$DATADIR" ] && echo "datadir: $DATADIR"
  if [ -z "$CONFIG" ]; then
    CONFIG=$(ls /etc/postgresql/*/main/postgresql.conf /etc/postgresql.conf 2>/dev/null | head -n 1)
  fi
  [ -n "$CONFIG" ] && echo "config: $CONFIG"
  echo "bin: $PGBIN"
  echo "cli: $PGTOOL"
  if [ -n "$PGTOOL" ]; then
    DBS=$(su -s /bin/sh postgres -c "$PGTOOL -X -A -t -F '|' -c 'SELECT d.datname, pg_catalog.pg_get_userbyid(d.datdba), pg_catalog.pg_database_size(d.datname), pg_catalog.pg_size_pretty(pg_catalog.pg_database_size(d.datname)), pg_catalog.pg_encoding_to_char(d.encoding) FROM pg_catalog.pg_database d ORDER BY 1'" 2>&1)
    RC=$?
    if [ $RC -eq 0 ] && [ -n "$DBS" ]; then
      echo "databases:"
      echo "$DBS" | while IFS='|' read -r name owner bytes pretty enc; do
        [ -z "$name" ] && continue
        echo "db: $name|$owner|$bytes|$pretty|$enc"
      done
      CONNS=$(su -s /bin/sh postgres -c "$PGTOOL -X -A -t -c 'SELECT count(*) FROM pg_catalog.pg_stat_activity'" 2>/dev/null)
      [ -n "$CONNS" ] && echo "connections: $(echo "$CONNS" | tr -d ' ')"
    else
      echo "error: $DBS"
    fi
  fi
fi

echo '---MAIDKIT-DB-MYSQL---'
MYSQLD=$(command -v mysqld 2>/dev/null || true)
MYSQLCLI=$(command -v mysql 2>/dev/null || true)
if [ -n "$MYSQLD" ] || [ -n "$MYSQLCLI" ]; then
  VER=""
  if [ -n "$MYSQLD" ]; then VER=$("$MYSQLD" --version 2>/dev/null); fi
  [ -z "$VER" ] && [ -n "$MYSQLCLI" ] && VER=$("$MYSQLCLI" --version 2>/dev/null)
  [ -n "$VER" ] && echo "version: $VER"
  UNIT=$(first_unit '^mysql\.service$')
  [ -z "$UNIT" ] && UNIT=$(first_unit '^mysqld\.service$')
  [ -n "$UNIT" ] && echo "service: $UNIT"
  RUNNING=$(unit_active "$UNIT")
  if [ "$RUNNING" = unknown ]; then RUNNING=$(process_running mysqld); fi
  echo "running: $RUNNING"
  echo "enabled: $(unit_enabled "$UNIT")"
  PORT=$(ss -lntp 2>/dev/null | grep -iE 'mysqld' | grep -oE ':[0-9]+ ' | head -n 1 | tr -d ' :')
  [ -n "$PORT" ] && echo "port: $PORT" || echo "port: 3306"
  SOCK=$(ss -lx 2>/dev/null | grep -iE 'mysqld' | grep -oE '/[^ ]+\.sock' | head -n 1)
  [ -z "$SOCK" ] && SOCK=$(ls /var/run/mysqld/mysqld.sock /run/mysqld/mysqld.sock /var/lib/mysql/mysql.sock 2>/dev/null | head -n 1)
  [ -n "$SOCK" ] && echo "socket: $SOCK"
  DATADIR=$(my_print_defaults mysqld 2>/dev/null | grep '^--datadir=' | tail -n 1 | cut -d= -f2-)
  [ -z "$DATADIR" ] && DATADIR=$(ls -d /var/lib/mysql 2>/dev/null | head -n 1)
  [ -n "$DATADIR" ] && echo "datadir: $DATADIR"
  CONFIG=/etc/my.cnf
  [ -f /etc/mysql/my.cnf ] && CONFIG=/etc/mysql/my.cnf
  [ -f "$CONFIG" ] && echo "config: $CONFIG"
  echo "cli: $MYSQLCLI"
  if [ -n "$MYSQLCLI" ]; then
    AUTH=""
    if "$MYSQLCLI" -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=plain
    elif "$MYSQLCLI" --defaults-file=/etc/mysql/debian.cnf -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=debian
    fi
    if [ -n "$AUTH" ]; then
      EXTRA=""
      [ "$AUTH" = debian ] && EXTRA="--defaults-file=/etc/mysql/debian.cnf"
      DBS=$("$MYSQLCLI" $EXTRA -N -e "SELECT s.SCHEMA_NAME, IFNULL(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0), IFNULL(ROUND(SUM(t.DATA_LENGTH + t.INDEX_LENGTH) / 1024 / 1024, 1), 0) FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME GROUP BY s.SCHEMA_NAME ORDER BY s.SCHEMA_NAME" 2>&1)
      RC=$?
      if [ $RC -eq 0 ] && [ -n "$DBS" ]; then
        echo "databases:"
        echo "$DBS" | while IFS='	' read -r name bytes mb; do
          [ -z "$name" ] && continue
          echo "db: $name||$bytes|${mb} MB|"
        done
        CONNS=$("$MYSQLCLI" $EXTRA -N -e "SHOW STATUS LIKE 'Threads_connected'" 2>/dev/null | awk '{print $2}')
        [ -n "$CONNS" ] && echo "connections: $CONNS"
      else
        echo "error: $DBS"
      fi
    else
      echo "error: database credentials are not available (root socket auth and /etc/mysql/debian.cnf both failed)"
    fi
  fi
fi

echo '---MAIDKIT-DB-MARIADB---'
MARIADB=$(command -v mariadbd 2>/dev/null || true)
if [ -n "$MARIADB" ]; then
  echo "version: $("$MARIADB" --version 2>/dev/null)"
  UNIT=$(first_unit '^mariadb\.service$')
  [ -z "$UNIT" ] && UNIT=$(first_unit '^mysql\.service$')
  [ -n "$UNIT" ] && echo "service: $UNIT"
  RUNNING=$(unit_active "$UNIT")
  if [ "$RUNNING" = unknown ]; then RUNNING=$(process_running mariadbd); fi
  echo "running: $RUNNING"
  echo "enabled: $(unit_enabled "$UNIT")"
  PORT=$(ss -lntp 2>/dev/null | grep -iE 'mariadbd' | grep -oE ':[0-9]+ ' | head -n 1 | tr -d ' :')
  [ -n "$PORT" ] && echo "port: $PORT" || echo "port: 3306"
  SOCK=$(ss -lx 2>/dev/null | grep -iE 'mariadb' | grep -oE '/[^ ]+\.sock' | head -n 1)
  [ -z "$SOCK" ] && SOCK=$(ls /run/mysqld/mysqld.sock /var/run/mysqld/mysqld.sock /var/lib/mysql/mysql.sock 2>/dev/null | head -n 1)
  [ -n "$SOCK" ] && echo "socket: $SOCK"
  DATADIR=$(my_print_defaults mariadbd 2>/dev/null | grep '^--datadir=' | tail -n 1 | cut -d= -f2-)
  [ -z "$DATADIR" ] && DATADIR=$(ls -d /var/lib/mysql /var/lib/mariadb 2>/dev/null | head -n 1)
  [ -n "$DATADIR" ] && echo "datadir: $DATADIR"
  CONFIG=/etc/my.cnf
  [ -f /etc/mysql/my.cnf ] && CONFIG=/etc/mysql/my.cnf
  [ -f "$CONFIG" ] && echo "config: $CONFIG"
  MYSQLCLI=$(command -v mariadb 2>/dev/null || command -v mysql 2>/dev/null || true)
  echo "cli: $MYSQLCLI"
  if [ -n "$MYSQLCLI" ]; then
    AUTH=""
    if "$MYSQLCLI" -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=plain
    elif "$MYSQLCLI" --defaults-file=/etc/mysql/debian.cnf -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=debian
    fi
    if [ -n "$AUTH" ]; then
      EXTRA=""
      [ "$AUTH" = debian ] && EXTRA="--defaults-file=/etc/mysql/debian.cnf"
      DBS=$("$MYSQLCLI" $EXTRA -N -e "SELECT s.SCHEMA_NAME, IFNULL(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0), IFNULL(ROUND(SUM(t.DATA_LENGTH + t.INDEX_LENGTH) / 1024 / 1024, 1), 0) FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME GROUP BY s.SCHEMA_NAME ORDER BY s.SCHEMA_NAME" 2>&1)
      RC=$?
      if [ $RC -eq 0 ] && [ -n "$DBS" ]; then
        echo "databases:"
        echo "$DBS" | while IFS='	' read -r name bytes mb; do
          [ -z "$name" ] && continue
          echo "db: $name||$bytes|${mb} MB|"
        done
        CONNS=$("$MYSQLCLI" $EXTRA -N -e "SHOW STATUS LIKE 'Threads_connected'" 2>/dev/null | awk '{print $2}')
        [ -n "$CONNS" ] && echo "connections: $CONNS"
      else
        echo "error: $DBS"
      fi
    else
      echo "error: database credentials are not available (root socket auth and /etc/mysql/debian.cnf both failed)"
    fi
  fi
fi

echo '---MAIDKIT-DB-PGBACKREST---'
PBR=$(command -v pgbackrest 2>/dev/null || true)
if [ -z "$PBR" ]; then
  echo 'installed: false'
else
  echo "version: $($PBR version 2>/dev/null)"
  CONF="${PGBACKREST_CONFIG:-}"
  for candidate in /etc/pgbackrest.conf /etc/pgbackrest/pgbackrest.conf; do
    if [ -z "$CONF" ] && [ -f "$candidate" ]; then CONF="$candidate"; fi
  done
  if [ -n "$CONF" ] && [ -f "$CONF" ]; then echo "config: $CONF"; fi
  echo "stanzas: $(awk -F'[][]' '/^\[[^]]+\]$/ {gsub(/ /, "", $2); if ($2 != "global") print $2}' "$CONF" 2>/dev/null | paste -sd, -)"
  PBR_ARGS=""
  [ -n "$CONF" ] && PBR_ARGS="--config=$CONF"
  JSON=""
  if id postgres >/dev/null 2>&1; then
    JSON=$(su -s /bin/sh postgres -c "$PBR $PBR_ARGS info --output=json" 2>/dev/null)
  fi
  [ -n "$JSON" ] || JSON=$("$PBR" $PBR_ARGS info --output=json 2>/dev/null)
  if [ -n "$JSON" ]; then
    echo "info-json: $(printf '%s' "$JSON" | tr -d '\n')"
  else
    echo 'error: pgbackrest info failed (no stanza configured or repository unavailable)'
  fi
fi

echo '---MAIDKIT-DB-END---'
`

const postgresMetricsProbeScript = `
PGBIN=$(for d in /usr/pgsql-*/bin /usr/lib/postgresql/*/bin /usr/local/pgsql/bin; do
  [ -d "$d" ] && echo "$d"
done | sort -V | tail -n 1)
PSQL=""
if [ -n "$PGBIN" ] && [ -x "$PGBIN/psql" ]; then
  PSQL="$PGBIN/psql"
else
  PSQL=$(command -v psql 2>/dev/null || true)
fi
if [ -z "$PSQL" ]; then exit 1; fi
echo '--DB-PG-ROWS--'
if id postgres >/dev/null 2>&1; then
  su -s /bin/sh postgres -c "$PSQL -X -A -t -F '|' -c 'SELECT d.datname, s.numbackends, s.xact_commit, s.xact_rollback, s.blks_read, s.blks_hit, s.deadlocks, s.temp_bytes FROM pg_catalog.pg_stat_database s JOIN pg_catalog.pg_database d ON d.oid = s.datid WHERE d.datallowconn ORDER BY d.datname'" 2>&1
else
  "$PSQL" -X -A -t -F '|' -c 'SELECT d.datname, s.numbackends, s.xact_commit, s.xact_rollback, s.blks_read, s.blks_hit, s.deadlocks, s.temp_bytes FROM pg_catalog.pg_stat_database s JOIN pg_catalog.pg_database d ON d.oid = s.datid WHERE d.datallowconn ORDER BY d.datname' 2>&1
fi
echo '--DB-PG-MAXCONN--'
if id postgres >/dev/null 2>&1; then
  su -s /bin/sh postgres -c "$PSQL -X -A -t -c 'SHOW max_connections'" 2>&1
else
  "$PSQL" -X -A -t -c 'SHOW max_connections' 2>&1
fi
echo '--DB-PG-SHARED--'
if id postgres >/dev/null 2>&1; then
  su -s /bin/sh postgres -c "$PSQL -X -A -t -c 'SHOW shared_buffers'" 2>&1
else
  "$PSQL" -X -A -t -c 'SHOW shared_buffers' 2>&1
fi
echo '--DB-PG-VERSION--'
if [ -n "$PGBIN" ] && [ -x "$PGBIN/postgres" ]; then
  "$PGBIN/postgres" --version
else
  "$PSQL" --version
fi
`

const mysqlMetricsProbeScript = `
MYSQL=$(command -v mysql 2>/dev/null || command -v mariadb 2>/dev/null || true)
if [ -z "$MYSQL" ]; then exit 1; fi
AUTH=""
if "$MYSQL" -N -e 'SELECT 1' >/dev/null 2>&1; then AUTH=""
elif [ -f /etc/mysql/debian.cnf ]; then AUTH="--defaults-file=/etc/mysql/debian.cnf"
else exit 1; fi
echo '--DB-MY-STATUS--'
"$MYSQL" $AUTH -N -e "SELECT VARIABLE_NAME, VARIABLE_VALUE FROM information_schema.GLOBAL_STATUS WHERE VARIABLE_NAME IN ('Threads_connected','Max_used_connections','Threads_running','Innodb_buffer_pool_pages_total','Innodb_buffer_pool_pages_data','Innodb_buffer_pool_pages_dirty','Innodb_buffer_pool_read_requests','Innodb_buffer_pool_reads','Queries','Slow_queries','Uptime','Innodb_page_size','Bytes_received','Bytes_sent')"
echo '--DB-MY-VARS--'
"$MYSQL" $AUTH -N -e "SELECT VARIABLE_NAME, VARIABLE_VALUE FROM information_schema.GLOBAL_VARIABLES WHERE VARIABLE_NAME IN ('innodb_buffer_pool_size','max_connections')"
echo '--DB-MY-VERSION--'
"$MYSQL" $AUTH -N -e "SELECT VERSION()"
`
