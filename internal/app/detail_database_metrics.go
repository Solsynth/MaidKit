package app

import (
	"strconv"
	"strings"
	"time"
)

type databaseConnectionInfo struct {
	Name        string
	Connections *int
	Commits     *int
	Rollbacks   *int
	BlksHit     *int
	BlksRead    *int
	Deadlocks   *int
}

type databaseEngineMetrics struct {
	Engine             databaseEngine
	Available          bool
	Error              string
	Version            string
	Connections        *int
	MaxConnections     *int
	MemoryBytes        *int64
	MemoryUsedBytes    *int64
	MemoryDirtyBytes   *int64
	CacheHitRatio      *float64
	Commits            *int
	Rollbacks          *int
	BlksHit            *int
	BlksRead           *int
	Deadlocks          *int
	TempBytes          *int64
	Queries            *int
	SlowQueries        *int
	ThreadsRunning     *int
	MaxUsedConnections *int
	UptimeSeconds      *int64
	BytesReceived      *int64
	BytesSent          *int64
	Databases          []databaseConnectionInfo
}

type databaseMetricsSnapshot struct {
	CollectedAt time.Time
	Engines     []databaseEngineMetrics
}

func (s databaseMetricsSnapshot) forEngine(engine databaseEngine) *databaseEngineMetrics {
	for i := range s.Engines {
		entry := &s.Engines[i]
		if entry.Engine == engine {
			return entry
		}
		if engine.isMySQLLike() && entry.Engine.isMySQLLike() {
			return entry
		}
	}
	return nil
}

type databaseMetricsRates struct {
	TransactionsPerSecond *float64
	QueriesPerSecond      *float64
}

func parseDatabaseEngine(value string) (databaseEngine, bool) {
	switch value {
	case "postgres":
		return dbEnginePostgres, true
	case "mysql":
		return dbEngineMySQL, true
	case "mariadb":
		return dbEngineMariaDB, true
	}
	return "", false
}

// parseDatabaseMetrics decodes the daemon `database-metrics` payload.
func parseDatabaseMetrics(raw map[string]any) databaseMetricsSnapshot {
	out := databaseMetricsSnapshot{CollectedAt: time.Now()}
	entries, _ := raw["engines"].([]any)
	for _, entry := range entries {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		engine, ok := parseDatabaseEngine(toStringValue(m["engine"]))
		if !ok {
			continue
		}
		item := databaseEngineMetrics{
			Engine:             engine,
			Available:          m["available"] == true,
			Error:              toStringValue(m["error"]),
			Version:            toStringValue(m["version"]),
			Connections:        intPtrValue(m["connections"]),
			MaxConnections:     intPtrValue(m["max_connections"]),
			MemoryBytes:        int64PtrValue(m["memory_bytes"]),
			MemoryUsedBytes:    int64PtrValue(m["memory_used_bytes"]),
			MemoryDirtyBytes:   int64PtrValue(m["memory_dirty_bytes"]),
			CacheHitRatio:      floatPtrValue(m["cache_hit_ratio"]),
			Commits:            intPtrValue(m["commits"]),
			Rollbacks:          intPtrValue(m["rollbacks"]),
			BlksHit:            intPtrValue(m["blks_hit"]),
			BlksRead:           intPtrValue(m["blks_read"]),
			Deadlocks:          intPtrValue(m["deadlocks"]),
			TempBytes:          int64PtrValue(m["temp_bytes"]),
			Queries:            intPtrValue(m["queries"]),
			SlowQueries:        intPtrValue(m["slow_queries"]),
			ThreadsRunning:     intPtrValue(m["threads_running"]),
			MaxUsedConnections: intPtrValue(m["max_used_connections"]),
			UptimeSeconds:      int64PtrValue(m["uptime_seconds"]),
			BytesReceived:      int64PtrValue(m["bytes_received"]),
			BytesSent:          int64PtrValue(m["bytes_sent"]),
		}
		if rawDbs, ok := m["databases"].([]any); ok {
			for _, rawDb := range rawDbs {
				db, ok := rawDb.(map[string]any)
				if !ok {
					continue
				}
				name := toStringValue(db["name"])
				if name == "" {
					continue
				}
				item.Databases = append(item.Databases, databaseConnectionInfo{
					Name:        name,
					Connections: intPtrValue(db["connections"]),
					Commits:     intPtrValue(db["commits"]),
					Rollbacks:   intPtrValue(db["rollbacks"]),
					BlksHit:     intPtrValue(db["blks_hit"]),
					BlksRead:    intPtrValue(db["blks_read"]),
					Deadlocks:   intPtrValue(db["deadlocks"]),
				})
			}
		}
		out.Engines = append(out.Engines, item)
	}
	return out
}

const (
	dbPgMetricsRowsMarker    = "--DB-PG-ROWS--"
	dbPgMetricsMaxConnMarker = "--DB-PG-MAXCONN--"
	dbPgMetricsSharedMarker  = "--DB-PG-SHARED--"
	dbPgMetricsVersionMarker = "--DB-PG-VERSION--"
	dbMySQLStatusMarker      = "--DB-MY-STATUS--"
	dbMySQLVarsMarker        = "--DB-MY-VARS--"
	dbMySQLVersionMarker     = "--DB-MY-VERSION--"
)

func dbSectionBetween(output, start, end string) string {
	startIndex := strings.Index(output, start)
	if startIndex < 0 {
		return ""
	}
	contentStart := startIndex + len(start)
	if end != "" {
		if endIndex := strings.Index(output[contentStart:], end); endIndex >= 0 {
			return strings.TrimSpace(output[contentStart : contentStart+endIndex])
		}
	}
	return strings.TrimSpace(output[contentStart:])
}

// parseDatabaseMetricsText parses the SSH fallback probe's marker-delimited text.
func parseDatabaseMetricsText(output string) databaseMetricsSnapshot {
	out := databaseMetricsSnapshot{CollectedAt: time.Now()}
	if pg := parsePostgresMetricsText(output); pg != nil {
		out.Engines = append(out.Engines, *pg)
	}
	if mysql := parseMySQLMetricsText(output); mysql != nil {
		out.Engines = append(out.Engines, *mysql)
	}
	return out
}

func parsePostgresMetricsText(output string) *databaseEngineMetrics {
	rows := dbSectionBetween(output, dbPgMetricsRowsMarker, dbPgMetricsMaxConnMarker)
	if rows == "" {
		return nil
	}
	var databases []databaseConnectionInfo
	var connections, commits, rollbacks, blksRead, blksHit, deadlocks, tempBytes int
	for _, rawLine := range strings.Split(rows, "\n") {
		fields := strings.Split(strings.TrimSpace(rawLine), "|")
		if len(fields) < 8 || fields[0] == "" {
			continue
		}
		values := make([]int, 7)
		valid := true
		for i := range 7 {
			n, err := strconv.Atoi(strings.TrimSpace(fields[i+1]))
			if err != nil {
				valid = false
				break
			}
			values[i] = n
		}
		if !valid {
			continue
		}
		connections += values[0]
		commits += values[1]
		rollbacks += values[2]
		blksRead += values[3]
		blksHit += values[4]
		deadlocks += values[5]
		tempBytes += values[6]
		c, cm, rb, br, bh, dl := values[0], values[1], values[2], values[3], values[4], values[5]
		databases = append(databases, databaseConnectionInfo{
			Name: fields[0], Connections: &c, Commits: &cm, Rollbacks: &rb,
			BlksRead: &br, BlksHit: &bh, Deadlocks: &dl,
		})
	}
	if len(databases) == 0 {
		return nil
	}
	temp := int64(tempBytes)
	item := &databaseEngineMetrics{
		Engine: dbEnginePostgres, Available: true,
		Connections: &connections, Commits: &commits, Rollbacks: &rollbacks,
		BlksHit: &blksHit, BlksRead: &blksRead, Deadlocks: &deadlocks,
		TempBytes: &temp, Databases: databases,
	}
	if total := blksHit + blksRead; total > 0 {
		ratio := float64(blksHit) / float64(total)
		item.CacheHitRatio = &ratio
	}
	if raw := dbSectionBetween(output, dbPgMetricsMaxConnMarker, dbPgMetricsSharedMarker); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			item.MaxConnections = &n
		}
	}
	if raw := dbSectionBetween(output, dbPgMetricsSharedMarker, dbPgMetricsVersionMarker); raw != "" {
		if n := parseDatabaseSizeBytes(raw); n != nil {
			item.MemoryBytes = n
		}
	}
	if raw := dbSectionBetween(output, dbPgMetricsVersionMarker, ""); raw != "" {
		version := strings.TrimSpace(strings.TrimPrefix(raw, "postgres (PostgreSQL) "))
		if version != "" {
			item.Version = version
		}
	}
	return item
}

func parseMySQLMetricsText(output string) *databaseEngineMetrics {
	status := dbSectionBetween(output, dbMySQLStatusMarker, dbMySQLVarsMarker)
	if status == "" {
		return nil
	}
	values := map[string]string{}
	for _, rawLine := range strings.Split(status, "\n") {
		fields := strings.Split(rawLine, "\t")
		if len(fields) != 2 || strings.TrimSpace(fields[0]) == "" {
			continue
		}
		values[strings.TrimSpace(fields[0])] = strings.TrimSpace(fields[1])
	}
	value := func(name string) *int {
		raw, ok := values[name]
		if !ok {
			return nil
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil
		}
		return &n
	}
	pageSize := value("Innodb_page_size")
	pagesData := value("Innodb_buffer_pool_pages_data")
	pagesDirty := value("Innodb_buffer_pool_pages_dirty")
	var cacheHitRatio *float64
	requests := value("Innodb_buffer_pool_read_requests")
	reads := value("Innodb_buffer_pool_reads")
	if requests != nil && reads != nil && *requests+*reads > 0 {
		ratio := float64(*requests) / float64(*requests+*reads)
		cacheHitRatio = &ratio
	}
	vars := map[string]string{}
	for _, rawLine := range strings.Split(dbSectionBetween(output, dbMySQLVarsMarker, dbMySQLVersionMarker), "\n") {
		fields := strings.Split(rawLine, "\t")
		if len(fields) != 2 || strings.TrimSpace(fields[0]) == "" {
			continue
		}
		vars[strings.TrimSpace(fields[0])] = strings.TrimSpace(fields[1])
	}
	version := dbSectionBetween(output, dbMySQLVersionMarker, "")
	engine := dbEngineMySQL
	if strings.Contains(strings.ToLower(version), "mariadb") {
		engine = dbEngineMariaDB
	}
	item := &databaseEngineMetrics{
		Engine: engine, Available: true, Version: version,
		Connections: value("Threads_connected"), CacheHitRatio: cacheHitRatio,
		Queries: value("Queries"), SlowQueries: value("Slow_queries"),
		ThreadsRunning: value("Threads_running"), MaxUsedConnections: value("Max_used_connections"),
	}
	if raw, ok := vars["max_connections"]; ok {
		if n, err := strconv.Atoi(raw); err == nil {
			item.MaxConnections = &n
		}
	}
	if raw, ok := vars["innodb_buffer_pool_size"]; ok {
		item.MemoryBytes = parseDatabaseSizeBytes(raw)
	}
	if pageSize != nil && pagesData != nil {
		n := int64(*pageSize) * int64(*pagesData)
		item.MemoryUsedBytes = &n
	}
	if pageSize != nil && pagesDirty != nil {
		n := int64(*pageSize) * int64(*pagesDirty)
		item.MemoryDirtyBytes = &n
	}
	if n := value("Uptime"); n != nil {
		v := int64(*n)
		item.UptimeSeconds = &v
	}
	if n := value("Bytes_received"); n != nil {
		v := int64(*n)
		item.BytesReceived = &v
	}
	if n := value("Bytes_sent"); n != nil {
		v := int64(*n)
		item.BytesSent = &v
	}
	return item
}

// parseDatabaseSizeBytes converts "128MB", "1GB", "8192" into bytes.
func parseDatabaseSizeBytes(raw string) *int64 {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return nil
	}
	multiplier := int64(1)
	for _, suffix := range []struct {
		name   string
		factor int64
	}{
		{"gb", 1 << 30}, {"g", 1 << 30}, {"mb", 1 << 20}, {"m", 1 << 20},
		{"kb", 1 << 10}, {"k", 1 << 10}, {"b", 1},
	} {
		if strings.HasSuffix(trimmed, suffix.name) {
			trimmed = trimmed[:len(trimmed)-len(suffix.name)]
			multiplier = suffix.factor
			break
		}
	}
	value, err := strconv.ParseInt(strings.TrimSpace(trimmed), 10, 64)
	if err != nil {
		return nil
	}
	n := value * multiplier
	return &n
}

// computeDatabaseRates derives per-second rates from two samples; counter
// resets clamp to nil instead of producing negative rates.
func computeDatabaseRates(previous *databaseEngineMetrics, previousAt time.Time, current databaseEngineMetrics, currentAt time.Time) databaseMetricsRates {
	if previous == nil || previousAt.IsZero() {
		return databaseMetricsRates{}
	}
	seconds := currentAt.Sub(previousAt).Seconds()
	if seconds <= 0 {
		return databaseMetricsRates{}
	}
	var rates databaseMetricsRates
	if previous.Commits != nil && previous.Rollbacks != nil && current.Commits != nil && current.Rollbacks != nil {
		delta := (*current.Commits - *previous.Commits) + (*current.Rollbacks - *previous.Rollbacks)
		if delta >= 0 {
			v := float64(delta) / seconds
			rates.TransactionsPerSecond = &v
		}
	}
	if previous.Queries != nil && current.Queries != nil {
		delta := *current.Queries - *previous.Queries
		if delta >= 0 {
			v := float64(delta) / seconds
			rates.QueriesPerSecond = &v
		}
	}
	return rates
}

func toStringValue(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func numberValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func intPtrValue(value any) *int {
	if f, ok := numberValue(value); ok {
		n := int(f)
		return &n
	}
	if s, ok := value.(string); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return &n
		}
	}
	return nil
}

func int64PtrValue(value any) *int64 {
	if f, ok := numberValue(value); ok {
		n := int64(f)
		return &n
	}
	if s, ok := value.(string); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			return &n
		}
	}
	return nil
}

func floatPtrValue(value any) *float64 {
	if f, ok := numberValue(value); ok {
		return &f
	}
	if s, ok := value.(string); ok {
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return &f
		}
	}
	return nil
}
