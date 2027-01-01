package importx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/store"
	"maidkit/internal/vault"
)

var (
	// ErrSecretsLocked means the export has an encrypted secrets block and no
	// passphrase was supplied.
	ErrSecretsLocked = errors.New("this export contains encrypted secrets")
	// ErrSecretsPassphrase means the supplied passphrase could not decrypt the
	// secrets block.
	ErrSecretsPassphrase = errors.New("the passphrase is incorrect")
	// ErrUnrecognized means no adapter recognized the content.
	ErrUnrecognized = errors.New("unrecognized connection file")
	// ErrBadFormat is a malformed input file.
	ErrBadFormat = errors.New("invalid connections file")
)

// ImportedConnection is one parsed connection ready for review before import.
type ImportedConnection struct {
	Name                      string
	Host                      string
	Port                      int
	Username                  string
	ConnectionType            model.ConnectionType
	Credential                *model.ServerCredential
	Proxy                     *model.ServerProxy
	SourceSyncID              string
	JumpHostSyncID            string
	Environment               map[string]string
	Tags                      []string
	FileManagementInitialPath *string
	FileManagementFavorites   []string
	SerialConfig              *model.SerialConfig
	Source                    string
}

// Candidate pairs a parsed connection with an existing server it duplicates.
type Candidate struct {
	Connection ImportedConnection
	Existing   *model.Server
}

// IsDuplicate reports whether an active server already has the same
// host/port/username.
func (c Candidate) IsDuplicate() bool { return c.Existing != nil }

// PreviewFilesResult is the outcome of parsing a batch of files.
type PreviewFilesResult struct {
	Candidates []Candidate
	FirstError error
	Aborted    bool
}

// Service parses and imports connection files.
type Service struct {
	Store *store.Store
}

func (s *Service) activeServers(ctx context.Context) ([]model.Server, error) {
	return s.Store.ListServers(ctx)
}

func (s *Service) matchExisting(servers []model.Server, conn ImportedConnection) *model.Server {
	host := strings.ToLower(conn.Host)
	for i := range servers {
		srv := servers[i]
		if strings.ToLower(srv.Host) == host && srv.Port == conn.Port && srv.Username == conn.Username {
			return &srv
		}
	}
	return nil
}

// PreviewAny routes content to the right parser: MaidKit JSON, MaidKit CSV,
// a MaidKit backup archive, or a third-party client adapter.
func (s *Service) PreviewAny(ctx context.Context, content, baseDir string, passphrase *string) ([]Candidate, error) {
	if looksLikeBackupArchive(content) {
		return s.PreviewArchive(ctx, content, passphrase)
	}
	if strings.HasPrefix(strings.TrimLeft(content, " \t\r\n"), "{") {
		candidates, err := s.PreviewJSON(ctx, content, passphrase)
		if err == nil {
			return candidates, nil
		}
		if errors.Is(err, ErrSecretsLocked) || errors.Is(err, ErrSecretsPassphrase) {
			return nil, err
		}
		// Not a MaidKit JSON document; fall through to the other formats.
	}
	if rows, err := parseCSV(content); err == nil && len(rows) > 0 && matchesCSVHeader(rows[0]) {
		return s.previewCSVRows(ctx, rows)
	}
	return s.PreviewThirdParty(ctx, content, baseDir)
}

// PreviewFiles parses a batch, calling requestPassphrase once when a locked
// MaidKit JSON export is met. A nil passphrase from requestPassphrase aborts.
func (s *Service) PreviewFiles(ctx context.Context, files []FileInput, requestPassphrase func() (string, bool)) PreviewFilesResult {
	var out PreviewFilesResult
	var passphrase *string
	for _, file := range files {
		content, err := file.Read()
		if err != nil {
			if out.FirstError == nil {
				out.FirstError = err
			}
			continue
		}
		baseDir := file.BaseDir()
		candidates, err := s.PreviewAny(ctx, content, baseDir, passphrase)
		if errors.Is(err, ErrSecretsLocked) {
			if passphrase != nil || requestPassphrase == nil {
				if out.FirstError == nil {
					out.FirstError = err
				}
				continue
			}
			entered, ok := requestPassphrase()
			if !ok {
				out.Aborted = true
				return out
			}
			passphrase = &entered
			candidates, err = s.PreviewAny(ctx, content, baseDir, passphrase)
		}
		if err != nil {
			if out.FirstError == nil {
				out.FirstError = normalizePreviewError(err)
			}
			continue
		}
		out.Candidates = append(out.Candidates, candidates...)
	}
	return out
}

// FileInput is one picked connection file.
type FileInput struct {
	Name    string
	Path    string
	Content []byte
}

// Read returns the file content, from memory or disk.
func (f FileInput) Read() (string, error) {
	if f.Content != nil {
		return string(f.Content), nil
	}
	data, err := readFile(f.Path)
	if err != nil {
		return "", err
	}
	return data, nil
}

// BaseDir returns the directory relative key paths resolve against.
func (f FileInput) BaseDir() string {
	if f.Path == "" {
		return ""
	}
	return dirName(f.Path)
}

// PreviewArchive decrypts a `.mkb` database backup and exposes its servers as
// connection candidates. The backup's other tables are left for
// BackupService.ImportArchive; importing connections from it only adds or
// updates the selected servers.
func (s *Service) PreviewArchive(ctx context.Context, archive string, passphrase *string) ([]Candidate, error) {
	if passphrase == nil {
		return nil, ErrSecretsLocked
	}
	clear, err := vault.DecryptPortable(archive, *passphrase)
	if err != nil {
		if errors.Is(err, vault.ErrWrongPassphrase) {
			return nil, ErrSecretsPassphrase
		}
		return nil, fmt.Errorf("%w: %v", ErrBadFormat, err)
	}
	payload, err := decodeBackupPayload(clear)
	if err != nil {
		return nil, err
	}
	existing, err := s.activeServers(ctx)
	if err != nil {
		return nil, err
	}
	credentials := map[int64]model.ServerCredential{}
	for _, record := range listRecords(payload["savedCredentials"]) {
		plain, ok := record["credential"].(string)
		if !ok {
			continue
		}
		cred, ok := parseImportedCredential(plain)
		if !ok {
			continue
		}
		if id, ok := intValue(record["id"]); ok {
			credentials[id] = cred
		}
	}
	servers := listRecords(payload["servers"])
	syncIDs := map[int64]string{}
	for _, record := range servers {
		if id, ok := intValue(record["id"]); ok {
			if sync := stringField(record, "syncId", ""); sync != "" {
				syncIDs[id] = sync
			}
		}
	}
	out := make([]Candidate, 0, len(servers))
	for _, record := range servers {
		var credential *model.ServerCredential
		if plain, ok := record["credential"].(string); ok && plain != "" {
			if cred, ok := parseImportedCredential(plain); ok {
				credential = &cred
			}
		}
		if credential == nil {
			if id, ok := intValue(record["credentialId"]); ok {
				if cred, ok := credentials[id]; ok {
					credential = &cred
				}
			}
		}
		connType := model.ConnectionType(stringField(record, "connectionType", string(model.ConnectionSSH)))
		if connType == "" {
			connType = model.ConnectionSSH
		}
		port := 22
		if v, ok := intValue(record["port"]); ok && v > 0 {
			port = int(v)
		}
		conn := ImportedConnection{
			Name:                    stringField(record, "name", ""),
			Host:                    stringField(record, "host", ""),
			Port:                    port,
			Username:                stringField(record, "username", ""),
			ConnectionType:          connType,
			Credential:              credential,
			Environment:             model.DecodeEnvironment(jsonColumnText(record["environment"])),
			Tags:                    model.DecodeStringList(jsonColumnText(record["tags"])),
			SerialConfig:            model.DecodeSerialConfig(jsonColumnText(record["serialConfig"])),
			SourceSyncID:            stringField(record, "syncId", ""),
			Source:                  "MaidKit backup",
			FileManagementFavorites: model.DecodeStringList(jsonColumnText(record["fileManagementFavorites"])),
		}
		if path, ok := record["fileManagementInitialPath"].(string); ok && path != "" {
			conn.FileManagementInitialPath = &path
		}
		if rawType := stringField(record, "proxyType", ""); rawType != "" {
			proxyType := model.NormalizeProxyType(rawType)
			if proxyType != model.ProxyNone {
				proxy := &model.ServerProxy{
					Type: proxyType,
					Host: stringField(record, "proxyHost", ""),
					Port: 1080,
				}
				if v, ok := intValue(record["proxyPort"]); ok && v > 0 {
					proxy.Port = int(v)
				}
				if username, ok := record["proxyUsername"].(string); ok && username != "" {
					proxy.Username = &username
				}
				if password, ok := record["proxyPassword"].(string); ok && password != "" {
					proxy.Password = &password
				}
				conn.Proxy = proxy
			}
		}
		if id, ok := intValue(record["jumpHostServerId"]); ok {
			conn.JumpHostSyncID = syncIDs[id]
		}
		out = append(out, Candidate{Connection: conn, Existing: s.matchExisting(existing, conn)})
	}
	return out, nil
}

// looksLikeBackupArchive reports whether content is a portable archive
// envelope rather than a connections document.
func looksLikeBackupArchive(content string) bool {
	var block struct {
		Version    *int   `json:"version"`
		Salt       string `json:"salt"`
		Ciphertext string `json:"ciphertext"`
		Nonce      string `json:"nonce"`
	}
	if err := json.Unmarshal([]byte(content), &block); err != nil {
		return false
	}
	return block.Version != nil && *block.Version == 1 &&
		block.Salt != "" && block.Ciphertext != "" && block.Nonce != ""
}

// jsonColumnText returns a JSON column stored either as a JSON string or as a
// decoded value.
func jsonColumnText(value any) *string {
	switch x := value.(type) {
	case string:
		return &x
	case []any, map[string]any:
		data, err := json.Marshal(x)
		if err != nil {
			return nil
		}
		text := string(data)
		return &text
	default:
		return nil
	}
}

// PreviewJSON parses a MaidKit JSON export.
func (s *Service) PreviewJSON(ctx context.Context, content string, passphrase *string) ([]Candidate, error) {
	var doc struct {
		Format  string            `json:"format"`
		Version int               `json:"version"`
		Servers []json.RawMessage `json:"servers"`
		Secrets json.RawMessage   `json:"secrets"`
	}
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return nil, fmt.Errorf("%w: not a MaidKit connections JSON file", ErrBadFormat)
	}
	if doc.Format != FormatName {
		return nil, fmt.Errorf("%w: unsupported connections file format", ErrBadFormat)
	}
	if doc.Version != FormatVersion {
		return nil, fmt.Errorf("%w: unsupported connections file version", ErrBadFormat)
	}
	if doc.Servers == nil {
		return nil, fmt.Errorf("%w: invalid servers list in connections file", ErrBadFormat)
	}
	serverSecrets, err := decryptSecrets(doc.Secrets, passphrase)
	if err != nil {
		return nil, err
	}
	existing, err := s.activeServers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(doc.Servers))
	for i, raw := range doc.Servers {
		var record map[string]any
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, fmt.Errorf("%w: invalid server record at index %d", ErrBadFormat, i)
		}
		conn := parseServerRecord(record, serverSecrets[i])
		out = append(out, Candidate{Connection: conn, Existing: s.matchExisting(existing, conn)})
	}
	return out, nil
}

// PreviewCSV parses a MaidKit CSV export.
func (s *Service) PreviewCSV(ctx context.Context, content string) ([]Candidate, error) {
	rows, err := parseCSV(content)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%w: the connections CSV file is empty", ErrBadFormat)
	}
	if !matchesCSVHeader(rows[0]) {
		return nil, fmt.Errorf("%w: unsupported connections CSV header", ErrBadFormat)
	}
	return s.previewCSVRows(ctx, rows)
}

func (s *Service) previewCSVRows(ctx context.Context, rows [][]string) ([]Candidate, error) {
	existing, err := s.activeServers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(rows)-1)
	for _, row := range rows[1:] {
		if len(row) < len(CSVHeader) {
			return nil, fmt.Errorf("%w: invalid row in connections CSV file", ErrBadFormat)
		}
		portText := strings.TrimSpace(row[2])
		port := 22
		if portText != "" {
			parsed, err := strconv.Atoi(portText)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid port %q in connections CSV file", ErrBadFormat, portText)
			}
			port = parsed
		}
		connType := model.ConnectionSSH
		if strings.TrimSpace(row[6]) == string(model.ConnectionSerial) {
			connType = model.ConnectionSerial
		}
		conn := ImportedConnection{
			Name:           strings.TrimSpace(row[0]),
			Host:           strings.TrimSpace(row[1]),
			Port:           port,
			Username:       strings.TrimSpace(row[3]),
			ConnectionType: connType,
			Tags:           splitTags(row[5]),
			Source:         "MaidKit CSV",
		}
		out = append(out, Candidate{Connection: conn, Existing: s.matchExisting(existing, conn)})
	}
	return out, nil
}

// PreviewThirdParty parses a third-party client file (OpenSSH config,
// FinalShell, XShell, SecureCRT, MobaXterm, PuTTY).
func (s *Service) PreviewThirdParty(ctx context.Context, content, baseDir string) ([]Candidate, error) {
	adapter := DetectThirdPartyAdapter(content)
	if adapter == nil {
		return nil, ErrUnrecognized
	}
	existing, err := s.activeServers(ctx)
	if err != nil {
		return nil, err
	}
	connections := adapter.Parse(content, baseDir)
	out := make([]Candidate, 0, len(connections))
	for _, conn := range connections {
		out = append(out, Candidate{Connection: conn, Existing: s.matchExisting(existing, conn)})
	}
	return out, nil
}

// Import creates every selected candidate. It returns the number created.
func (s *Service) Import(ctx context.Context, selected []Candidate) (int, error) {
	if len(selected) == 0 {
		return 0, nil
	}
	items := make([]store.ImportServer, 0, len(selected))
	sources := make([]string, 0, len(selected))
	for _, candidate := range selected {
		conn := candidate.Connection
		draft := model.ServerDraft{
			Name:                      conn.Name,
			Host:                      conn.Host,
			Port:                      conn.Port,
			Username:                  conn.Username,
			Credential:                conn.Credential,
			CredentialName:            conn.Name,
			Proxy:                     conn.Proxy,
			Environment:               conn.Environment,
			Tags:                      conn.Tags,
			ConnectionType:            conn.ConnectionType,
			Serial:                    conn.SerialConfig,
			FileManagementInitialPath: conn.FileManagementInitialPath,
			FileManagementFavorites:   conn.FileManagementFavorites,
			CollectStats:              true,
			CollectSystem:             true,
		}
		items = append(items, store.ImportServer{
			Draft:          draft,
			SourceSyncID:   conn.SourceSyncID,
			JumpHostSyncID: conn.JumpHostSyncID,
		})
		if conn.Source != "" {
			sources = append(sources, conn.Source)
		}
	}
	created, err := s.Store.CreateImportedServers(ctx, items)
	if err != nil {
		return 0, err
	}
	format := "connections"
	if len(sources) > 0 {
		format = strings.Join(uniqueStrings(sources), ", ")
	}
	summary := fmt.Sprintf("Imported %d connection%s", len(created), plural(len(created)))
	_, _ = s.Store.AddHistory(ctx, model.HistoryEntry{
		Kind:    model.HistoryImport,
		Title:   "Imported connections",
		Detail:  summary + " from " + format,
		Success: true,
	})
	_, _ = s.Store.Vault().RecordImport(ctx, vault.ImportRecord{
		Source:          format,
		Format:          "connections",
		Summary:         summary,
		ImportedServers: len(created),
	})
	return len(created), nil
}

// --- JSON parsing helpers ---

func decryptSecrets(raw json.RawMessage, passphrase *string) (map[int]map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if passphrase == nil {
		return nil, ErrSecretsLocked
	}
	var block string
	if err := json.Unmarshal(raw, &block); err != nil {
		return nil, fmt.Errorf("%w: invalid secrets block", ErrBadFormat)
	}
	clear, err := vault.DecryptPortable(block, *passphrase)
	if err != nil {
		if errors.Is(err, vault.ErrWrongPassphrase) || errors.Is(err, vault.ErrFormat) {
			return nil, ErrSecretsPassphrase
		}
		return nil, ErrSecretsPassphrase
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(clear), &decoded); err != nil {
		return nil, fmt.Errorf("%w: invalid secrets block", ErrBadFormat)
	}
	out := map[int]map[string]any{}
	if list, ok := decoded["servers"].([]any); ok {
		for _, item := range list {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			index, ok := intValue(record["index"])
			if !ok {
				continue
			}
			out[int(index)] = record
		}
	}
	return out, nil
}

func parseServerRecord(raw map[string]any, secrets map[string]any) ImportedConnection {
	connType := model.ConnectionSSH
	if stringField(raw, "connectionType", "") == string(model.ConnectionSerial) {
		connType = model.ConnectionSerial
	}
	var serial *model.SerialConfig
	if connType == model.ConnectionSerial {
		if rawSerial, ok := raw["serial"].(map[string]any); ok {
			c := model.DefaultSerialConfig()
			c.Device = stringField(rawSerial, "device", "")
			if v, ok := intValue(rawSerial["baudRate"]); ok {
				c.BaudRate = int(v)
			}
			if v, ok := intValue(rawSerial["dataBits"]); ok {
				c.DataBits = int(v)
			}
			c.Parity = parseParity(stringField(rawSerial, "parity", ""))
			if v, ok := intValue(rawSerial["stopBits"]); ok {
				c.StopBits = int(v)
			}
			c.FlowControl = parseFlowControl(stringField(rawSerial, "flowControl", ""))
			serial = &c
		}
	}
	var proxy *model.ServerProxy
	if rawProxy, ok := raw["proxy"].(map[string]any); ok {
		p := &model.ServerProxy{
			Type: model.NormalizeProxyType(stringField(rawProxy, "type", "")),
			Host: stringField(rawProxy, "host", ""),
			Port: 1080,
		}
		if v, ok := intValue(rawProxy["port"]); ok {
			p.Port = int(v)
		}
		if u, ok := rawProxy["username"].(string); ok {
			p.Username = &u
		}
		proxy = p
	}
	var credential *model.ServerCredential
	var environment map[string]string
	if secrets != nil {
		if rawCred, ok := secrets["credential"].(map[string]any); ok {
			encoded, _ := json.Marshal(rawCred)
			cred := model.DecodeCredential(string(encoded))
			credential = &cred
		}
		if password, ok := secrets["proxyPassword"].(string); ok && proxy != nil {
			proxy.Password = &password
		}
		if rawEnv, ok := secrets["environment"].(map[string]any); ok {
			environment = make(map[string]string, len(rawEnv))
			for k, v := range rawEnv {
				environment[k] = fmt.Sprint(v)
			}
		}
	}
	port := 22
	if v, ok := intValue(raw["port"]); ok {
		port = int(v)
	}
	var initialPath *string
	if s, ok := raw["fileManagementInitialPath"].(string); ok {
		initialPath = &s
	}
	return ImportedConnection{
		Name:                      stringField(raw, "name", ""),
		Host:                      stringField(raw, "host", ""),
		Port:                      port,
		Username:                  stringField(raw, "username", ""),
		ConnectionType:            connType,
		Credential:                credential,
		Proxy:                     proxy,
		SourceSyncID:              stringField(raw, "syncId", ""),
		JumpHostSyncID:            stringField(raw, "jumpHostSyncId", ""),
		Environment:               environment,
		Tags:                      stringList(raw["tags"]),
		FileManagementInitialPath: initialPath,
		FileManagementFavorites:   stringList(raw["fileManagementFavorites"]),
		SerialConfig:              serial,
		Source:                    "MaidKit JSON",
	}
}

func stringField(m map[string]any, key, fallback string) string {
	if s, ok := m[key].(string); ok {
		return s
	}
	return fallback
}

func intValue(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(x), true
	case int:
		return int64(x), true
	case int64:
		return x, true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	}
	return 0, false
}

func stringList(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseParity(v string) model.SerialParity {
	switch model.SerialParity(v) {
	case model.ParityEven:
		return model.ParityEven
	case model.ParityOdd:
		return model.ParityOdd
	default:
		return model.ParityNone
	}
}

func parseFlowControl(v string) model.SerialFlowControl {
	switch model.SerialFlowControl(v) {
	case model.FlowHardware:
		return model.FlowHardware
	case model.FlowSoftware:
		return model.FlowSoftware
	default:
		return model.FlowNone
	}
}

// --- CSV helpers ---

func matchesCSVHeader(header []string) bool {
	if len(header) != len(CSVHeader) {
		return false
	}
	for i, want := range CSVHeader {
		if strings.TrimSpace(header[i]) != want {
			return false
		}
	}
	return true
}

// parseCSV is a minimal RFC-4180 reader: quoted fields with doubled quotes,
// commas and newlines inside quotes, CRLF tolerated, empty rows skipped.
func parseCSV(content string) ([][]string, error) {
	var rows [][]string
	var row []string
	var field strings.Builder
	inQuotes := false
	quoted := false
	fieldStarted := false
	flushField := func() {
		row = append(row, field.String())
		field.Reset()
		quoted = false
		fieldStarted = false
	}
	flushRow := func() {
		flushField()
		if len(row) == 1 && strings.TrimSpace(row[0]) == "" && !quoted {
			row = nil
			return
		}
		rows = append(rows, row)
		row = nil
	}
	for i := 0; i < len(content); i++ {
		c := content[i]
		if inQuotes {
			if c == '"' {
				if i+1 < len(content) && content[i+1] == '"' {
					field.WriteByte('"')
					i++
				} else {
					inQuotes = false
				}
			} else {
				field.WriteByte(c)
			}
			continue
		}
		switch c {
		case '"':
			if !fieldStarted {
				inQuotes = true
				quoted = true
				fieldStarted = true
			} else {
				field.WriteByte(c)
			}
		case ',':
			flushField()
		case '\n':
			flushRow()
		case '\r':
			// ignored outside quotes; CRLF becomes LF
		default:
			field.WriteByte(c)
			fieldStarted = true
		}
	}
	if inQuotes {
		return nil, fmt.Errorf("%w: unterminated quote in CSV", ErrBadFormat)
	}
	if fieldStarted || len(row) > 0 || field.Len() > 0 {
		flushRow()
	}
	return rows, nil
}

// splitTags splits the CSV tags column honoring backslash escapes.
func splitTags(field string) []string {
	var tags []string
	var b strings.Builder
	for i := 0; i < len(field); i++ {
		c := field[i]
		if c == '\\' && i+1 < len(field) {
			b.WriteByte(field[i+1])
			i++
			continue
		}
		if c == ',' {
			tags = append(tags, b.String())
			b.Reset()
			continue
		}
		b.WriteByte(c)
	}
	tags = append(tags, b.String())
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if trimmed := strings.TrimSpace(tag); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func normalizePreviewError(err error) error {
	if errors.Is(err, vault.ErrWrongPassphrase) || errors.Is(err, vault.ErrFormat) {
		return ErrSecretsPassphrase
	}
	return err
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
