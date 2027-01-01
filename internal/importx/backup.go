package importx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/sqlutil"
	"maidkit/internal/store"
	"maidkit/internal/vault"
)

// BackupVersion is the .mkb payload version, matching the Flutter app.
const BackupVersion = 3

// MergeStatus is the outcome of comparing two backup archives.
type MergeStatus string

const (
	MergeIdentical MergeStatus = "identical"
	MergeMerged    MergeStatus = "merged"
	MergeConflict  MergeStatus = "conflict"
)

// MergeResult is returned by CompareAndMergeArchives.
type MergeResult struct {
	Status  MergeStatus
	Archive string
}

// BackupService produces and consumes `.mkb` database backups: portable,
// password-encrypted snapshots of the user-managed servers, credentials and
// snippets.
type BackupService struct {
	Store *store.Store
	Now   func() time.Time
}

func (b *BackupService) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// ExportPayload builds the clear-text versioned payload. It must never be
// persisted or sent without ExportArchive.
func (b *BackupService) ExportPayload(ctx context.Context) ([]byte, error) {
	payload, err := b.payload(ctx)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ExportArchive encrypts the payload with password (portable archive format).
func (b *BackupService) ExportArchive(ctx context.Context, password string) (string, error) {
	payload, err := b.payload(ctx)
	if err != nil {
		return "", err
	}
	doc := orderedPayload(payload)
	payload["createdAt"] = b.now().UTC().Format(time.RFC3339Nano)
	data, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return vault.EncryptPortable(string(data), password)
}

// ContentFingerprint is a stable hash of the syncable content, excluding the
// export timestamp.
func (b *BackupService) ContentFingerprint(ctx context.Context) (string, error) {
	payload, err := b.payload(ctx)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(orderedPayload(payload))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// ImportArchive decrypts and imports a `.mkb` archive, replacing the stored
// servers, credentials and snippets with its contents.
func (b *BackupService) ImportArchive(ctx context.Context, archive, password string) error {
	clear, err := vault.DecryptPortable(archive, password)
	if err != nil {
		if errors.Is(err, vault.ErrWrongPassphrase) {
			return ErrSecretsPassphrase
		}
		return err
	}
	return b.ImportPayload(ctx, clear)
}

// ImportPayload imports a clear-text backup payload.
func (b *BackupService) ImportPayload(ctx context.Context, payloadJSON string) error {
	payload, err := decodeBackupPayload(payloadJSON)
	if err != nil {
		return err
	}
	db := b.Store.DB()
	// Preserve this device's lastConnectedAt bookkeeping by identity.
	lastConnected := map[string]int64{}
	if rows, err := sqlutil.Query(ctx, db, `SELECT id, sync_id, last_connected_at FROM servers WHERE deleted_at IS NULL`); err == nil {
		for _, row := range rows {
			ts := row.Int("last_connected_at")
			if ts == 0 {
				continue
			}
			if sync := strings.TrimSpace(row.String("sync_id")); sync != "" {
				lastConnected["sync:"+sync] = ts
			}
			lastConnected["id:"+fmt.Sprint(row.Int("id"))] = ts
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"deployment_resources", "deployment_projects", "compose_project_links", "script_snippets", "servers", "saved_credentials"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
			// Tables the native port does not store are ignored; core tables
			// must exist.
			if table == "servers" || table == "saved_credentials" || table == "script_snippets" {
				return err
			}
		}
	}
	now := b.now().Unix()

	// Saved credentials first, mapping old ids to new ones.
	credentialIDs := map[int64]int64{}
	for _, rawRecord := range listRecords(payload["savedCredentials"]) {
		record := rawRecord
		plain, _ := record["credential"].(string)
		cred, ok := parseImportedCredential(plain)
		credType := string(cred.Type)
		if !ok {
			credType = stringField(record, "credentialType", string(model.CredentialNone))
		}
		sealed, err := b.Store.Vault().Encrypt(cred.Encode(), "server-credential")
		if err != nil {
			return err
		}
		createdAt := parseTimestamp(record["createdAt"], now)
		updatedAt := parseTimestamp(record["updatedAt"], createdAt)
		res, err := tx.ExecContext(ctx, `INSERT INTO saved_credentials
			(name, credential_type, encrypted_credential, credential_nonce, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			stringField(record, "name", ""), credType, sealed.Bytes, sealed.Nonce, createdAt, updatedAt)
		if err != nil {
			return err
		}
		newID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if oldID, ok := intValue(record["id"]); ok {
			credentialIDs[oldID] = newID
		}
	}

	for _, record := range listRecords(payload["servers"]) {
		name := stringField(record, "name", "")
		host := stringField(record, "host", "")
		port := 22
		if v, ok := intValue(record["port"]); ok && v > 0 {
			port = int(v)
		}
		username := stringField(record, "username", "")
		syncID := stringField(record, "syncId", "")
		if syncID == "" {
			syncID = newUUIDv4()
		}
		connectionType := stringField(record, "connectionType", string(model.ConnectionSSH))
		if connectionType == "" {
			connectionType = string(model.ConnectionSSH)
		}

		var credentialID *int64
		if oldCredID, ok := intValue(record["credentialId"]); ok {
			if newID, found := credentialIDs[oldCredID]; found {
				credentialID = &newID
			}
		}
		if credentialID == nil {
			if plain, ok := record["credential"].(string); ok && plain != "" {
				cred, ok := parseImportedCredential(plain)
				if !ok {
					cred = model.NoneCredential()
				}
				sealed, err := b.Store.Vault().Encrypt(cred.Encode(), "server-credential")
				if err != nil {
					return err
				}
				createdAt := parseTimestamp(record["createdAt"], now)
				res, err := tx.ExecContext(ctx, `INSERT INTO saved_credentials
					(name, credential_type, encrypted_credential, credential_nonce, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?)`,
					name, string(cred.Type), sealed.Bytes, sealed.Nonce, createdAt, createdAt)
				if err != nil {
					return err
				}
				newID, err := res.LastInsertId()
				if err != nil {
					return err
				}
				credentialID = &newID
			}
		}

		var proxyBytes, proxyNonce *string
		if pass, ok := record["proxyPassword"].(string); ok && pass != "" {
			sealed, err := b.Store.Vault().Encrypt(pass, "server-proxy-password")
			if err != nil {
				return err
			}
			proxyBytes, proxyNonce = &sealed.Bytes, &sealed.Nonce
		}

		createdAt := parseTimestamp(record["createdAt"], now)
		updatedAt := parseTimestamp(record["updatedAt"], createdAt)
		var deletedAt any
		if ts, ok := record["deletedAt"]; ok && ts != nil {
			deletedAt = parseTimestamp(ts, 0)
		}
		lastSeen := any(nil)
		if ts, ok := lastConnected["sync:"+strings.TrimSpace(syncID)]; ok {
			lastSeen = ts
		} else if oldID, ok := intValue(record["id"]); ok {
			if ts, ok := lastConnected[fmt.Sprintf("id:%d", oldID)]; ok {
				lastSeen = ts
			}
		}
		collectStats := any(int64(1))
		if v, ok := record["collectStats"].(bool); ok {
			collectStats = sqlutil.BoolInt(v)
		}
		collectInfo := any(int64(1))
		if v, ok := record["collectSystemInfo"].(bool); ok {
			collectInfo = sqlutil.BoolInt(v)
		}
		var jumpHost any
		if v, ok := intValue(record["jumpHostServerId"]); ok {
			jumpHost = v
		}
		var sortOrder any
		if v, ok := intValue(record["sortOrder"]); ok {
			sortOrder = v
		}
		var proxyPort any
		if v, ok := intValue(record["proxyPort"]); ok {
			proxyPort = v
		}
		var terminalPort any
		if v, ok := intValue(record["maidCafeTerminalPort"]); ok {
			terminalPort = v
		}
		var terminalEnabled any
		if v, ok := record["maidCafeTerminalEnabled"].(bool); ok {
			terminalEnabled = sqlutil.BoolInt(v)
		} else if v, ok := record["maidCafeTerminalEnabled"]; ok && v != nil {
			if n, ok := sqlutil.AsInt64(v); ok {
				terminalEnabled = n
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO servers
			(name, host, port, username, last_connected_at, sync_id, created_at,
			 updated_at, deleted_at, credential_id, host_key_algorithm,
			 host_key_fingerprint, collect_stats, collect_system_info,
			 proxy_type, proxy_host, proxy_port, proxy_username,
			 encrypted_proxy_password, proxy_password_nonce, jump_host_server_id,
			 environment, initial_snippets, tags, connection_type, serial_config,
			 maid_cafe_daemon_url, maid_cafe_terminal_url, maid_cafe_daemon_id,
			 maid_cafe_terminal_via_cloud, maid_cafe_terminal_port,
			 maid_cafe_terminal_enabled, maid_cafe_terminal_user,
			 maid_cafe_terminal_users, sort_order, file_management_initial_path,
			 file_management_favorites)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			name, host, port, username, lastSeen, syncID, createdAt, updatedAt,
			deletedAt, sqlutil.NullInt(credentialID),
			nullableStringField(record, "hostKeyAlgorithm"),
			nullableStringField(record, "hostKeyFingerprint"), collectStats, collectInfo,
			nullableStringField(record, "proxyType"), nullableStringField(record, "proxyHost"),
			proxyPort, nullableStringField(record, "proxyUsername"),
			sqlutil.NullString(proxyBytes), sqlutil.NullString(proxyNonce), jumpHost,
			jsonColumnArg(record["environment"], nil),
			jsonColumnArg(record["initialSnippets"], nil),
			jsonColumnArg(record["tags"], nil), connectionType,
			jsonColumnArg(record["serialConfig"], nil),
			nullableStringField(record, "maidCafeDaemonUrl"),
			nullableStringField(record, "maidCafeTerminalUrl"),
			nullableStringField(record, "maidCafeDaemonId"),
			boolIntField(record, "maidCafeTerminalViaCloud"),
			terminalPort, terminalEnabled,
			nullableStringField(record, "maidCafeTerminalUser"),
			jsonColumnArg(record["maidCafeTerminalUsers"], nil),
			sortOrder, nullableStringField(record, "fileManagementInitialPath"),
			jsonColumnArg(record["fileManagementFavorites"], nil))
		if err != nil {
			return err
		}
	}

	for _, record := range listRecords(payload["scriptSnippets"]) {
		name := stringField(record, "name", "")
		script := stringField(record, "script", "")
		createdAt := parseTimestamp(record["createdAt"], now)
		updatedAt := parseTimestamp(record["updatedAt"], createdAt)
		excluded := boolField(record, "excludedFromAutocomplete")
		dangerous := boolField(record, "dangerous")
		_, err := tx.ExecContext(ctx, `INSERT INTO script_snippets
			(name, script, tags, excluded_from_autocomplete, dangerous, last_server_ids, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			name, script, jsonColumnArg(record["tags"], nil),
			sqlutil.BoolInt(excluded), sqlutil.BoolInt(dangerous),
			jsonColumnArg(record["lastServerIds"], nil), createdAt, updatedAt)
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	servers, _ := b.Store.ListServers(ctx)
	summary := fmt.Sprintf("Imported %d server%s from backup", len(servers), plural(len(servers)))
	_, _ = b.Store.AddHistory(ctx, model.HistoryEntry{
		Kind: model.HistoryImport, Title: "Imported backup", Detail: summary, Success: true,
	})
	_, _ = b.Store.Vault().RecordImport(ctx, vault.ImportRecord{
		Source: "backup.mkb", Format: "mkb", Summary: summary, ImportedServers: len(servers),
	})
	return nil
}

// CompareAndMergeArchives decrypts two archives and merges them when neither
// side has an unresolvable conflict.
func (b *BackupService) CompareAndMergeArchives(ctx context.Context, localArchive, remoteArchive, password string) (MergeResult, error) {
	localClear, err := vault.DecryptPortable(localArchive, password)
	if err != nil {
		return MergeResult{}, err
	}
	remoteClear, err := vault.DecryptPortable(remoteArchive, password)
	if err != nil {
		return MergeResult{}, err
	}
	localPayload, err := decodeBackupPayload(localClear)
	if err != nil {
		return MergeResult{}, err
	}
	remotePayload, err := decodeBackupPayload(remoteClear)
	if err != nil {
		return MergeResult{}, err
	}
	if canonicalJSON(localPayload) == canonicalJSON(remotePayload) {
		return MergeResult{Status: MergeIdentical}, nil
	}
	merged, ok := mergePayloads(localPayload, remotePayload)
	if !ok {
		return MergeResult{Status: MergeConflict}, nil
	}
	data, err := json.Marshal(merged)
	if err != nil {
		return MergeResult{}, err
	}
	archive, err := vault.EncryptPortable(string(data), password)
	if err != nil {
		return MergeResult{}, err
	}
	return MergeResult{Status: MergeMerged, Archive: archive}, nil
}

var mergeTables = []string{
	"servers", "savedCredentials", "composeProjectLinks",
	"deploymentProjects", "deploymentResources", "scriptSnippets",
}

func (b *BackupService) payload(ctx context.Context) (map[string]any, error) {
	servers, err := b.Store.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	creds, err := b.Store.ListCredentials(ctx)
	if err != nil {
		return nil, err
	}
	snippets, err := b.Store.ListSnippets(ctx)
	if err != nil {
		return nil, err
	}
	serverRecords := make([]map[string]any, 0, len(servers))
	for _, s := range servers {
		record := map[string]any{
			"id":                        s.ID,
			"name":                      s.Name,
			"host":                      s.Host,
			"port":                      s.Port,
			"username":                  s.Username,
			"syncId":                    nullableString(s.SyncID),
			"createdAt":                 timestampValue(s.CreatedAt),
			"updatedAt":                 timestampValue(s.UpdatedAt),
			"deletedAt":                 timestampValue(s.DeletedAt),
			"credentialId":              nullableInt(s.CredentialID),
			"hostKeyAlgorithm":          nullableStringPtr(s.HostKeyAlgorithm),
			"hostKeyFingerprint":        nullableStringPtr(s.HostKeyFingerprint),
			"collectStats":              s.CollectStats,
			"collectSystemInfo":         s.CollectSystemInfo,
			"jumpHostServerId":          nullableInt(s.JumpHostServerID),
			"environment":               encodedPtr(model.EncodeEnvironment(s.Environment)),
			"initialSnippets":           encodedPtr(model.EncodeIntList(s.InitialSnippets)),
			"tags":                      encodedPtr(model.EncodeStringList(s.Tags)),
			"connectionType":            string(s.ConnectionType),
			"serialConfig":              encodedPtr(model.EncodeSerial(s.Serial)),
			"sortOrder":                 nullableInt(s.SortOrder),
			"fileManagementInitialPath": nullableStringPtr(s.FileManagementInitialPath),
			"fileManagementFavorites":   encodedPtr(model.EncodeStringList(s.FileManagementFavorites)),
			"maidCafeTerminalViaCloud":  s.MaidCafeTerminalViaCloud,
			"maidCafeTerminalPort":      nullableInt(s.MaidCafeTerminalPort),
			"maidCafeTerminalEnabled":   s.MaidCafeTerminalEnabled,
			"maidCafeTerminalUser":      nullableStringPtr(s.MaidCafeTerminalUser),
			"maidCafeTerminalUsers":     encodedPtr(model.EncodeStringList(s.MaidCafeTerminalUsers)),
			"maidCafeDaemonUrl":         nullableStringPtr(s.MaidCafeDaemonURL),
			"maidCafeTerminalUrl":       nullableStringPtr(s.MaidCafeTerminalURL),
			"maidCafeDaemonId":          nullableStringPtr(s.MaidCafeDaemonID),
		}
		if s.Proxy != nil {
			record["proxyType"] = string(s.Proxy.Type)
			record["proxyHost"] = s.Proxy.Host
			record["proxyPort"] = s.Proxy.Port
			record["proxyUsername"] = nullableStringPtr(s.Proxy.Username)
		}
		if s.EncryptedProxyPassword != nil && s.ProxyPasswordNonce != nil && *s.EncryptedProxyPassword != "" {
			if plain, err := b.Store.VaultDecrypt(vault.Sealed{Bytes: *s.EncryptedProxyPassword, Nonce: *s.ProxyPasswordNonce}, "server-proxy-password"); err == nil {
				record["proxyPassword"] = plain
			}
		}
		if s.CredentialID != nil {
			if cred, err := b.Store.CredentialByID(ctx, *s.CredentialID); err == nil {
				if decoded, err := b.Store.DecryptCredential(ctx, cred); err == nil {
					record["credential"] = decoded.Encode()
				}
			}
		}
		serverRecords = append(serverRecords, record)
	}
	credRecords := make([]map[string]any, 0, len(creds))
	for _, c := range creds {
		record := map[string]any{
			"id":             c.ID,
			"name":           c.Name,
			"credentialType": string(c.Type),
			"createdAt":      timestampValue(&c.Created),
			"updatedAt":      timestampValue(&c.Updated),
		}
		if decoded, err := b.Store.DecryptCredential(ctx, c); err == nil {
			record["credential"] = decoded.Encode()
		}
		credRecords = append(credRecords, record)
	}
	snippetRecords := make([]map[string]any, 0, len(snippets))
	for _, sn := range snippets {
		created, updated := sn.CreatedAt, sn.UpdatedAt
		snippetRecords = append(snippetRecords, map[string]any{
			"id":                       sn.ID,
			"name":                     sn.Name,
			"script":                   sn.Script,
			"tags":                     encodedPtr(model.EncodeStringList(sn.Tags)),
			"excludedFromAutocomplete": sn.ExcludedFromAutocomplete,
			"dangerous":                sn.Dangerous,
			"lastServerIds":            encodedPtr(model.EncodeIntList(sn.LastServerIDs)),
			"createdAt":                timestampValue(&created),
			"updatedAt":                timestampValue(&updated),
		})
	}
	return map[string]any{
		"version":             BackupVersion,
		"servers":             serverRecords,
		"savedCredentials":    credRecords,
		"composeProjectLinks": []any{},
		"deploymentProjects":  []any{},
		"deploymentResources": []any{},
		"scriptSnippets":      snippetRecords,
	}, nil
}

func orderedPayload(payload map[string]any) map[string]any {
	// encoding/json sorts map keys; build a fixed-order struct-like map is not
	// possible, so canonical hashing uses canonicalJSON instead of raw bytes.
	return payload
}

func decodeBackupPayload(payloadJSON string) (map[string]any, error) {
	var payload map[string]any
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return nil, fmt.Errorf("%w: unsupported MaidKit backup", ErrBadFormat)
	}
	version, ok := intValue(payload["version"])
	if !ok || int(version) != BackupVersion {
		return nil, fmt.Errorf("%w: unsupported MaidKit backup", ErrBadFormat)
	}
	delete(payload, "createdAt")
	delete(payload, "containerCacheEntries")
	for _, table := range mergeTables {
		raw, exists := payload[table]
		if !exists || raw == nil {
			payload[table] = []any{}
			continue
		}
		if _, ok := raw.([]any); !ok {
			return nil, fmt.Errorf("%w: invalid %s table", ErrBadFormat, table)
		}
	}
	for _, record := range listRecords(payload["servers"]) {
		delete(record, "lastConnectedAt")
	}
	return payload, nil
}

func mergePayloads(local, remote map[string]any) (map[string]any, bool) {
	merged := map[string]any{"version": BackupVersion}
	for _, table := range mergeTables {
		records, ok := mergeRecords(table, listRecords(local[table]), listRecords(remote[table]))
		if !ok {
			return nil, false
		}
		out := make([]any, len(records))
		for i, r := range records {
			out[i] = r
		}
		merged[table] = out
	}
	return merged, true
}

func mergeRecords(table string, local, remote []map[string]any) ([]map[string]any, bool) {
	localByKey := map[string]map[string]any{}
	remoteByKey := map[string]map[string]any{}
	for _, rec := range local {
		key, ok := recordKey(table, rec)
		if !ok {
			return nil, false
		}
		if _, dup := localByKey[key]; dup {
			return nil, false
		}
		localByKey[key] = rec
	}
	for _, rec := range remote {
		key, ok := recordKey(table, rec)
		if !ok {
			return nil, false
		}
		if _, dup := remoteByKey[key]; dup {
			return nil, false
		}
		remoteByKey[key] = rec
	}
	if table == "servers" {
		for _, lr := range local {
			id, hasID := lr["id"]
			if !hasID {
				continue
			}
			lkey, _ := recordKey(table, lr)
			for _, rr := range remote {
				if rr["id"] != id {
					continue
				}
				rkey, _ := recordKey(table, rr)
				if lkey != rkey && canonicalJSON(lr) != canonicalJSON(rr) {
					return nil, false
				}
			}
		}
	}
	keySet := map[string]bool{}
	for k := range localByKey {
		keySet[k] = true
	}
	for k := range remoteByKey {
		keySet[k] = true
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		lr, hasL := localByKey[key]
		rr, hasR := remoteByKey[key]
		switch {
		case !hasL:
			out = append(out, rr)
		case !hasR:
			out = append(out, lr)
		case canonicalJSON(lr) == canonicalJSON(rr):
			out = append(out, lr)
		default:
			lt := recordTime(table, lr)
			rt := recordTime(table, rr)
			if lt == 0 || rt == 0 || lt == rt {
				return nil, false
			}
			if lt > rt {
				out = append(out, lr)
			} else {
				out = append(out, rr)
			}
		}
	}
	return out, true
}

func recordKey(table string, record map[string]any) (string, bool) {
	if table == "servers" {
		if sync, ok := record["syncId"].(string); ok && strings.TrimSpace(sync) != "" {
			return "sync:" + strings.TrimSpace(sync), true
		}
		if id, ok := record["id"]; ok && id != nil {
			return fmt.Sprintf("id:%v", id), true
		}
		return "", false
	}
	if table == "composeProjectLinks" {
		server, ok1 := record["serverId"]
		dir, ok2 := record["directory"].(string)
		scope, ok3 := record["scope"].(string)
		if !ok1 || !ok2 || !ok3 {
			return "", false
		}
		return fmt.Sprintf("%v\x1f%s\x1f%s", server, dir, scope), true
	}
	if id, ok := record["id"]; ok && id != nil {
		return fmt.Sprintf("id:%v", id), true
	}
	return "", false
}

func recordTime(table string, record map[string]any) int64 {
	keys := []string{"updatedAt", "createdAt"}
	if table == "composeProjectLinks" {
		keys = []string{"linkedAt", "createdAt"}
	}
	for _, key := range keys {
		if ts, ok := record[key]; ok {
			t, ok := sqlutil.TimeFromSQL(ts)
			if ok {
				return t.UnixNano()
			}
		}
	}
	return 0
}

func canonicalJSON(v any) string {
	data, _ := json.Marshal(canonicalize(v))
	return string(data)
}

func canonicalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(x))
		// json.Marshal sorts map keys, so copy values recursively.
		for _, k := range keys {
			out[k] = canonicalize(x[k])
		}
		return out
	case []any:
		items := make([]string, len(x))
		byEncoding := make(map[string]any, len(x))
		for i, item := range x {
			value := canonicalize(item)
			encoded := canonicalJSON(value)
			items[i] = encoded
			byEncoding[encoded] = value
		}
		sort.Strings(items)
		out := make([]any, len(items))
		for i, encoded := range items {
			out[i] = byEncoding[encoded]
		}
		return out
	default:
		return v
	}
}

// --- payload helpers ---

func listRecords(value any) []map[string]any {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if rec, ok := item.(map[string]any); ok {
			out = append(out, rec)
		}
	}
	return out
}

func parseImportedCredential(plain string) (model.ServerCredential, bool) {
	if strings.TrimSpace(plain) == "" {
		return model.NoneCredential(), false
	}
	cred := model.DecodeCredential(plain)
	return cred, cred.Type != model.CredentialNone
}

func parseTimestamp(value any, fallback int64) int64 {
	if value == nil {
		return fallback
	}
	if t, ok := sqlutil.TimeFromSQL(value); ok {
		return t.Unix()
	}
	return fallback
}

func timestampValue(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullableStringPtr(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInt(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func encodedPtr(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableStringField(record map[string]any, key string) any {
	if s, ok := record[key].(string); ok && s != "" {
		return s
	}
	return nil
}

func boolField(record map[string]any, key string) bool {
	if v, ok := record[key].(bool); ok {
		return v
	}
	return false
}

func boolIntField(record map[string]any, key string) any {
	if v, ok := record[key].(bool); ok {
		return sqlutil.BoolInt(v)
	}
	return int64(0)
}

// jsonColumnArg converts a payload JSON column (stored as string or decoded
// value) into the JSON string stored by this port.
func jsonColumnArg(value any, _ func(map[string]string) *string) any {
	switch x := value.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(x) == "" {
			return nil
		}
		return x
	case []any, map[string]any:
		data, _ := json.Marshal(x)
		s := string(data)
		if s == "[]" || s == "{}" || s == "null" {
			return nil
		}
		return s
	default:
		return nil
	}
}

func newUUIDv4() string {
	b := make([]byte, 16)
	_, _ = cryptoRandRead(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
