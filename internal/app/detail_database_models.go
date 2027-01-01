package app

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

type databaseEngine string

const (
	dbEnginePostgres databaseEngine = "postgres"
	dbEngineMySQL    databaseEngine = "mysql"
	dbEngineMariaDB  databaseEngine = "mariadb"
)

func (e databaseEngine) label() string {
	switch e {
	case dbEnginePostgres:
		return "PostgreSQL"
	case dbEngineMySQL:
		return "MySQL"
	case dbEngineMariaDB:
		return "MariaDB"
	default:
		return string(e)
	}
}

func (e databaseEngine) isPostgres() bool { return e == dbEnginePostgres }
func (e databaseEngine) isMySQLLike() bool {
	return e == dbEngineMySQL || e == dbEngineMariaDB
}

type databaseMaintenanceAction string

const (
	dbActionVacuumAnalyze databaseMaintenanceAction = "vacuum_analyze"
	dbActionAnalyze       databaseMaintenanceAction = "analyze"
	dbActionCheck         databaseMaintenanceAction = "check"
	dbActionOptimize      databaseMaintenanceAction = "optimize"
	dbActionRepair        databaseMaintenanceAction = "repair"
)

func (a databaseMaintenanceAction) label() string {
	switch a {
	case dbActionVacuumAnalyze:
		return "VACUUM ANALYZE"
	case dbActionAnalyze:
		return "ANALYZE"
	case dbActionCheck:
		return "CHECK"
	case dbActionOptimize:
		return "OPTIMIZE"
	case dbActionRepair:
		return "REPAIR"
	default:
		return string(a)
	}
}

var postgresMaintenanceActions = []databaseMaintenanceAction{dbActionVacuumAnalyze, dbActionAnalyze}
var mysqlMaintenanceActions = []databaseMaintenanceAction{dbActionCheck, dbActionAnalyze, dbActionOptimize, dbActionRepair}

func databaseMaintenanceActionsFor(engine databaseEngine) []databaseMaintenanceAction {
	if engine.isPostgres() {
		return postgresMaintenanceActions
	}
	return mysqlMaintenanceActions
}

func databaseMaintenanceAllowed(engine databaseEngine, action databaseMaintenanceAction) bool {
	for _, allowed := range databaseMaintenanceActionsFor(engine) {
		if allowed == action {
			return true
		}
	}
	return false
}

type databaseInfo struct {
	Name      string
	Owner     string
	SizeBytes *int64
	SizeLabel string
	Encoding  string
}

type databaseInstance struct {
	Engine          databaseEngine
	Version         string
	ServiceName     string
	Running         *bool
	Enabled         *bool
	Port            string
	Socket          string
	DataDirectory   string
	ConfigFile      string
	BinaryDirectory string
	CLIPath         string
	Databases       []databaseInfo
	Connections     *int
	Error           string
}

type pgBackRestBackup struct {
	Label           string
	Type            string
	Timestamp       *time.Time
	SizeBytes       *int64
	DurationSeconds *float64
	Database        string
}

type pgBackRestStanza struct {
	Name           string
	Databases      []string
	RepositoryPath string
	Backups        []pgBackRestBackup
}

func (s pgBackRestStanza) latestBackup() *pgBackRestBackup {
	if len(s.Backups) == 0 {
		return nil
	}
	return &s.Backups[0]
}

type pgBackRestStatus struct {
	Installed  bool
	Version    string
	ConfigFile string
	Stanzas    []pgBackRestStanza
	Error      string
}

type databaseInspectionResult struct {
	Instances   []databaseInstance
	PgBackRest  pgBackRestStatus
	CollectedAt time.Time
}

func (r databaseInspectionResult) instanceFor(engine databaseEngine) *databaseInstance {
	for i := range r.Instances {
		if r.Instances[i].Engine == engine {
			return &r.Instances[i]
		}
	}
	return nil
}

type databaseBackupFile struct {
	Name          string
	Path          string
	SizeBytes     *int64
	ModifiedLabel string
}

const (
	databaseInspectionBeginMarker = "---MAIDKIT-DB-BEGIN---"
	databaseInspectionEndMarker   = "---MAIDKIT-DB-END---"
	dbSectionPG                   = "---MAIDKIT-DB-PG---"
	dbSectionMySQL                = "---MAIDKIT-DB-MYSQL---"
	dbSectionMariaDB              = "---MAIDKIT-DB-MARIADB---"
	dbSectionPgBackRest           = "---MAIDKIT-DB-PGBACKREST---"
	databaseBackupPathMarker      = "MAIDKIT_DB_BACKUP_PATH="
)

// parseDatabaseInspectionOutput parses the sectioned inspection probe.
func parseDatabaseInspectionOutput(output string) databaseInspectionResult {
	begin := strings.Index(output, databaseInspectionBeginMarker)
	end := -1
	if begin >= 0 {
		if i := strings.Index(output[begin:], databaseInspectionEndMarker); i >= 0 {
			end = begin + i
		}
	}
	body := output
	if begin >= 0 && end > begin {
		body = output[begin+len(databaseInspectionBeginMarker) : end]
	}
	section := func(marker string) string {
		start := strings.Index(body, marker)
		if start < 0 {
			return ""
		}
		contentStart := start + len(marker)
		stop := len(body)
		for _, other := range []string{dbSectionPG, dbSectionMySQL, dbSectionMariaDB, dbSectionPgBackRest} {
			if other == marker {
				continue
			}
			if idx := strings.Index(body[contentStart:], other); idx >= 0 && contentStart+idx < stop {
				stop = contentStart + idx
			}
		}
		return body[contentStart:stop]
	}

	result := databaseInspectionResult{CollectedAt: time.Now()}
	if pg := parseDatabaseInstanceSection(section(dbSectionPG), dbEnginePostgres); pg != nil {
		result.Instances = append(result.Instances, *pg)
	}
	if mysql := parseDatabaseInstanceSection(section(dbSectionMySQL), dbEngineMySQL); mysql != nil {
		result.Instances = append(result.Instances, *mysql)
	}
	if mariadb := parseDatabaseInstanceSection(section(dbSectionMariaDB), dbEngineMariaDB); mariadb != nil {
		result.Instances = append(result.Instances, *mariadb)
	}
	result.PgBackRest = parsePgBackRestSection(section(dbSectionPgBackRest))
	return result
}

func parseDatabaseInstanceSection(section string, engine databaseEngine) *databaseInstance {
	if strings.TrimSpace(section) == "" {
		return nil
	}
	lines := strings.Split(section, "\n")
	value := func(key string) (string, bool) {
		prefix := key + ": "
		for _, raw := range lines {
			line := strings.TrimSpace(raw)
			if !strings.HasPrefix(line, prefix) {
				continue
			}
			return strings.TrimSpace(line[len(prefix):]), true
		}
		return "", false
	}
	strVal := func(key string) string { v, _ := value(key); return v }
	parseBool := func(key string) *bool {
		v, ok := value(key)
		if !ok {
			return nil
		}
		switch v {
		case "true":
			b := true
			return &b
		case "false":
			b := false
			return &b
		default:
			return nil
		}
	}

	instance := &databaseInstance{
		Engine:          engine,
		Version:         strVal("version"),
		ServiceName:     strVal("service"),
		Running:         parseBool("running"),
		Enabled:         parseBool("enabled"),
		Port:            strVal("port"),
		Socket:          strVal("socket"),
		DataDirectory:   strVal("datadir"),
		ConfigFile:      strVal("config"),
		BinaryDirectory: strVal("bin"),
		CLIPath:         strVal("cli"),
		Error:           strVal("error"),
	}
	if raw, ok := value("connections"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			instance.Connections = &n
		}
	}
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "db: ") {
			continue
		}
		fields := strings.Split(line[4:], "|")
		if len(fields) == 0 || fields[0] == "" {
			continue
		}
		info := databaseInfo{Name: fields[0]}
		if len(fields) > 1 && fields[1] != "" {
			info.Owner = fields[1]
		}
		if len(fields) > 2 {
			if n, err := strconv.ParseInt(fields[2], 10, 64); err == nil {
				info.SizeBytes = &n
			}
		}
		if len(fields) > 3 && fields[3] != "" {
			info.SizeLabel = fields[3]
		}
		if len(fields) > 4 && fields[4] != "" {
			info.Encoding = fields[4]
		}
		instance.Databases = append(instance.Databases, info)
	}
	return instance
}

func parsePgBackRestSection(section string) pgBackRestStatus {
	if strings.TrimSpace(section) == "" {
		return pgBackRestStatus{Installed: false}
	}
	lines := strings.Split(section, "\n")
	value := func(key string) string {
		prefix := key + ": "
		for _, raw := range lines {
			line := strings.TrimSpace(raw)
			if !strings.HasPrefix(line, prefix) {
				continue
			}
			return strings.TrimSpace(line[len(prefix):])
		}
		return ""
	}
	if value("installed") == "false" {
		return pgBackRestStatus{Installed: false}
	}
	status := pgBackRestStatus{
		Installed:  true,
		Version:    value("version"),
		ConfigFile: value("config"),
		Error:      value("error"),
	}
	if rawJSON := value("info-json"); rawJSON != "" {
		status.Stanzas = parsePgBackRestInfoJSON(rawJSON)
	}
	return status
}

// parsePgBackRestInfoJSON tolerantly decodes `pgbackrest info --output=json`.
func parsePgBackRestInfoJSON(raw string) []pgBackRestStanza {
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil
	}
	list, ok := decoded.([]any)
	if !ok {
		return nil
	}
	var stanzas []pgBackRestStanza
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := toStringValue(m["name"])
		if name == "" {
			continue
		}
		stanza := pgBackRestStanza{Name: name}
		dbRaw, _ := m["db"].([]any)
		for _, entry := range dbRaw {
			dbMap, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if dbName := toStringValue(dbMap["name"]); dbName != "" {
				stanza.Databases = append(stanza.Databases, dbName)
			}
		}
		stanza.RepositoryPath = pgBackRestRepoPath(m["repo"])
		if stanza.RepositoryPath == "" {
			for _, entry := range dbRaw {
				dbMap, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				if path := pgBackRestRepoPath(dbMap["repo"]); path != "" {
					stanza.RepositoryPath = path
					break
				}
			}
		}
		if backupRaw, ok := m["backup"].([]any); ok {
			for _, entry := range backupRaw {
				bm, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				label := toStringValue(bm["label"])
				if label == "" {
					continue
				}
				backup := pgBackRestBackup{
					Label:    label,
					Type:     toStringValue(bm["type"]),
					Database: pgBackRestBackupDatabase(bm["database"]),
				}
				if backup.Type == "" {
					backup.Type = "full"
				}
				if ts := pgBackRestTimestamp(bm["timestamp"]); ts != nil {
					local := ts.Local()
					backup.Timestamp = &local
				}
				if size, ok := numberValue(bm["size"]); ok {
					n := int64(size)
					backup.SizeBytes = &n
				}
				if duration, ok := numberValue(bm["duration"]); ok {
					backup.DurationSeconds = &duration
				}
				stanza.Backups = append(stanza.Backups, backup)
			}
		}
		sort.SliceStable(stanza.Backups, func(i, j int) bool {
			a, b := stanza.Backups[i].Timestamp, stanza.Backups[j].Timestamp
			if a == nil {
				return false
			}
			if b == nil {
				return true
			}
			return a.After(*b)
		})
		stanzas = append(stanzas, stanza)
	}
	return stanzas
}

func pgBackRestRepoPath(value any) string {
	switch v := value.(type) {
	case map[string]any:
		return toStringValue(v["path"])
	case []any:
		for _, item := range v {
			if path := pgBackRestRepoPath(item); path != "" {
				return path
			}
		}
	}
	return ""
}

func pgBackRestTimestamp(value any) *time.Time {
	var seconds float64
	switch v := value.(type) {
	case float64:
		seconds = v
	case map[string]any:
		if n, ok := numberValue(v["stop"]); ok {
			seconds = n
		} else if n, ok := numberValue(v["start"]); ok {
			seconds = n
		} else {
			return nil
		}
	default:
		return nil
	}
	ms := int64(math.Round(seconds * 1000))
	t := time.Unix(ms/1000, (ms%1000)*int64(time.Millisecond)).UTC()
	return &t
}

func pgBackRestBackupDatabase(value any) string {
	switch v := value.(type) {
	case map[string]any:
		return toStringValue(v["name"])
	case []any:
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if name := toStringValue(m["name"]); name != "" {
					return name
				}
			}
		}
	}
	return ""
}

// parseDatabaseBackupListing parses `find -printf '%f\t%s\t%TY-%Tm-%Td %TH:%TM'`.
func parseDatabaseBackupListing(output, directory string) []databaseBackupFile {
	var files []databaseBackupFile
	for _, raw := range strings.Split(output, "\n") {
		fields := strings.Split(raw, "\t")
		if len(fields) < 3 || fields[0] == "" {
			continue
		}
		file := databaseBackupFile{
			Name:          fields[0],
			Path:          directory + "/" + fields[0],
			ModifiedLabel: fields[2],
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64); err == nil {
			file.SizeBytes = &n
		}
		files = append(files, file)
	}
	return files
}
