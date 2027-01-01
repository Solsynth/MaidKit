package store

import (
	"context"
	"fmt"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/sqlutil"
)

const serverColumns = `id, name, host, port, username, last_connected_at, sync_id,
	created_at, updated_at, deleted_at, credential_type, encrypted_credential,
	credential_nonce, credential_id, host_key_algorithm, host_key_fingerprint,
	collect_stats, collect_system_info, proxy_type, proxy_host, proxy_port,
	proxy_username, encrypted_proxy_password, proxy_password_nonce,
	jump_host_server_id, environment, initial_snippets, tags, connection_type,
	serial_config, maid_cafe_daemon_url, encrypted_maid_cafe_webhook_secret,
	maid_cafe_webhook_secret_nonce, encrypted_maid_cafe_metrics_secret,
	maid_cafe_metrics_secret_nonce, maid_cafe_terminal_url,
	encrypted_maid_cafe_terminal_secret, maid_cafe_terminal_secret_nonce,
	maid_cafe_daemon_id, maid_cafe_terminal_via_cloud, maid_cafe_terminal_port,
	maid_cafe_terminal_enabled, maid_cafe_terminal_user, maid_cafe_terminal_users,
	sort_order, file_management_initial_path, file_management_favorites`

// ListServers returns active servers in display order.
func (s *Store) ListServers(ctx context.Context) ([]model.Server, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+serverColumns+` FROM servers
		WHERE deleted_at IS NULL
		ORDER BY sort_order IS NULL, sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	out := make([]model.Server, 0, len(rows))
	for _, row := range rows {
		out = append(out, serverFromRow(row))
	}
	return out, nil
}

// ServerByID returns one active server.
func (s *Store) ServerByID(ctx context.Context, id int64) (model.Server, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+serverColumns+`
		FROM servers WHERE id = ? AND deleted_at IS NULL`, id)
	if err != nil {
		return model.Server{}, err
	}
	if !ok {
		return model.Server{}, ErrNotFound
	}
	return serverFromRow(row), nil
}

// CreateServer creates a server from a draft, saving an inline credential if
// the draft carries one.
func (s *Store) CreateServer(ctx context.Context, draft model.ServerDraft) (model.Server, error) {
	if err := draft.Normalize(); err != nil {
		return model.Server{}, err
	}
	now := s.now()
	credentialID, err := s.resolveCredential(ctx, draft)
	if err != nil {
		return model.Server{}, err
	}
	proxySealed, err := s.encryptProxy(draft)
	if err != nil {
		return model.Server{}, err
	}
	terminalSecret, err := s.sealMaidCafeTerminalSecret(draft.MaidCafeTerminalSecret, draft.ClearMaidCafeTerminalSecret, nil, nil, "")
	if err != nil {
		return model.Server{}, err
	}
	sortOrder, err := s.nextSortOrder(ctx)
	if err != nil {
		return model.Server{}, err
	}
	var sortArg any
	if draft.SortOrder != nil {
		sortArg = *draft.SortOrder
	} else {
		sortArg = sortOrder
	}
	syncID := newUUID()
	nowUnix := now.Unix()
	res, err := s.DB().ExecContext(ctx, `INSERT INTO servers
		(name, host, port, username, sync_id, created_at, updated_at,
		 credential_id, credential_type, encrypted_credential, credential_nonce,
		 collect_stats, collect_system_info, proxy_type, proxy_host, proxy_port,
		 proxy_username, encrypted_proxy_password, proxy_password_nonce,
		 jump_host_server_id, environment, initial_snippets, tags, connection_type,
		 serial_config, sort_order, file_management_initial_path,
		 file_management_favorites, maid_cafe_terminal_url,
		 encrypted_maid_cafe_terminal_secret, maid_cafe_terminal_secret_nonce,
		 maid_cafe_daemon_id, maid_cafe_terminal_via_cloud, maid_cafe_terminal_user)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		draft.Name, draft.Host, draft.Port, draft.Username, syncID, nowUnix, nowUnix,
		sqlutil.NullInt(credentialID), nil, nil, nil,
		sqlutil.BoolInt(draft.CollectStats), sqlutil.BoolInt(draft.CollectSystem),
		nullProxyType(draft.Proxy), nullProxyHost(draft.Proxy), nullProxyPort(draft.Proxy),
		nullProxyUsername(draft.Proxy), sqlutil.NullString(proxySealed.bytes), sqlutil.NullString(proxySealed.nonce),
		sqlutil.NullInt(draft.JumpHostID),
		model.EncodeEnvironment(draft.Environment), model.EncodeIntList(draft.InitialSnippets),
		model.EncodeStringList(draft.Tags), string(draft.ConnectionType),
		model.EncodeSerial(draft.Serial), sortArg,
		sqlutil.NullString(draft.FileManagementInitialPath),
		model.EncodeStringList(draft.FileManagementFavorites),
		nullEmptyString(draft.MaidCafeTerminalURL), sqlutil.NullString(terminalSecret.bytes),
		sqlutil.NullString(terminalSecret.nonce), nullEmptyString(draft.MaidCafeDaemonID),
		sqlutil.BoolInt(draft.MaidCafeTerminalViaCloud), nullEmptyString(draft.MaidCafeTerminalUser))
	if err != nil {
		return model.Server{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.Server{}, err
	}
	return s.ServerByID(ctx, id)
}

// UpdateServer rewrites a server from a draft. A new draft credential creates
// a new saved credential; a nil proxy password keeps the stored one.
func (s *Store) UpdateServer(ctx context.Context, id int64, draft model.ServerDraft) (model.Server, error) {
	existing, err := s.ServerByID(ctx, id)
	if err != nil {
		return model.Server{}, err
	}
	if err := draft.Normalize(); err != nil {
		return model.Server{}, err
	}
	now := s.now()
	credentialID := draft.CredentialID
	if draft.Credential != nil {
		cred, err := s.CreateCredential(ctx, credentialName(draft), *draft.Credential)
		if err != nil {
			return model.Server{}, err
		}
		credentialID = &cred.ID
	} else if draft.ClearCredential {
		credentialID = nil
	} else if credentialID == nil {
		credentialID = existing.CredentialID
	}
	proxyBytes, proxyNonce := existing.EncryptedProxyPassword, existing.ProxyPasswordNonce
	if draft.Proxy == nil {
		proxyBytes, proxyNonce = nil, nil
	} else if draft.Proxy.Password != nil {
		if *draft.Proxy.Password == "" {
			// Keep the stored password when the form left it blank.
		} else {
			sealed, err := s.vault.Encrypt(*draft.Proxy.Password, "server-proxy-password")
			if err != nil {
				return model.Server{}, err
			}
			proxyBytes, proxyNonce = &sealed.Bytes, &sealed.Nonce
		}
	} else if existing.Proxy == nil || existing.Proxy.Type == model.ProxyNone {
		proxyBytes, proxyNonce = nil, nil
	}
	terminalSecret, err := s.sealMaidCafeTerminalSecret(
		draft.MaidCafeTerminalSecret, draft.ClearMaidCafeTerminalSecret,
		existing.EncryptedMaidCafeTerminalSecret, existing.MaidCafeTerminalSecretNonce,
		"maidcafe-terminal-secret",
	)
	if err != nil {
		return model.Server{}, err
	}
	terminalURL := nullEmptyString(draft.MaidCafeTerminalURL)
	daemonID := nullEmptyString(draft.MaidCafeDaemonID)
	terminalUser := nullEmptyString(draft.MaidCafeTerminalUser)
	_, err = s.DB().ExecContext(ctx, `UPDATE servers SET
		name = ?, host = ?, port = ?, username = ?, updated_at = ?,
		credential_id = ?, collect_stats = ?, collect_system_info = ?,
		proxy_type = ?, proxy_host = ?, proxy_port = ?, proxy_username = ?,
		encrypted_proxy_password = ?, proxy_password_nonce = ?,
		jump_host_server_id = ?, environment = ?, initial_snippets = ?, tags = ?,
		connection_type = ?, serial_config = ?, sort_order = ?,
		file_management_initial_path = ?, file_management_favorites = ?,
		maid_cafe_terminal_url = ?, encrypted_maid_cafe_terminal_secret = ?,
		maid_cafe_terminal_secret_nonce = ?, maid_cafe_daemon_id = ?,
		maid_cafe_terminal_via_cloud = ?, maid_cafe_terminal_user = ?
		WHERE id = ?`,
		draft.Name, draft.Host, draft.Port, draft.Username, now.Unix(),
		sqlutil.NullInt(credentialID), sqlutil.BoolInt(draft.CollectStats),
		sqlutil.BoolInt(draft.CollectSystem), nullProxyType(draft.Proxy),
		nullProxyHost(draft.Proxy), nullProxyPort(draft.Proxy),
		nullProxyUsername(draft.Proxy), sqlutil.NullString(proxyBytes),
		sqlutil.NullString(proxyNonce), sqlutil.NullInt(draft.JumpHostID),
		model.EncodeEnvironment(draft.Environment), model.EncodeIntList(draft.InitialSnippets),
		model.EncodeStringList(draft.Tags), string(draft.ConnectionType),
		model.EncodeSerial(draft.Serial), existing.SortOrder,
		sqlutil.NullString(draft.FileManagementInitialPath),
		model.EncodeStringList(draft.FileManagementFavorites),
		terminalURL, sqlutil.NullString(terminalSecret.bytes),
		sqlutil.NullString(terminalSecret.nonce), daemonID,
		sqlutil.BoolInt(draft.MaidCafeTerminalViaCloud), terminalUser, id)
	if err != nil {
		return model.Server{}, err
	}
	return s.ServerByID(ctx, id)
}

// DeleteServer soft-deletes a server.
func (s *Store) DeleteServer(ctx context.Context, id int64) error {
	res, err := s.DB().ExecContext(ctx, `UPDATE servers SET deleted_at = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`, s.now().Unix(), s.now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkConnected records a connection time without touching updated_at, so
// connecting never looks like an edit to sync.
func (s *Store) MarkConnected(ctx context.Context, id int64) error {
	_, err := s.DB().ExecContext(ctx, `UPDATE servers SET last_connected_at = ? WHERE id = ?`,
		s.now().Unix(), id)
	return err
}

// RememberHostKey pins the accepted host key algorithm and fingerprint.
func (s *Store) RememberHostKey(ctx context.Context, id int64, algorithm, fingerprint string) error {
	_, err := s.DB().ExecContext(ctx, `UPDATE servers
		SET host_key_algorithm = ?, host_key_fingerprint = ?, updated_at = ? WHERE id = ?`,
		algorithm, fingerprint, s.now().Unix(), id)
	return err
}

// ReorderServers writes the dashboard display order.
func (s *Store) ReorderServers(ctx context.Context, orderedIDs []int64) error {
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now().Unix()
	for i, id := range orderedIDs {
		if _, err := tx.ExecContext(ctx, `UPDATE servers SET sort_order = ?, updated_at = ?
			WHERE id = ?`, i, now, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ImportServers creates several servers in one transaction. Jump hosts are
// linked by source sync id when both endpoints are imported together.
// Each imported connection carries an optional source sync id and jump id.
type ImportServer struct {
	Draft          model.ServerDraft
	SourceSyncID   string
	JumpHostSyncID string
}

// CreateImportedServers creates each draft in a transaction and links jump
// hosts by sync id. It returns the created servers in input order.
func (s *Store) CreateImportedServers(ctx context.Context, items []ImportServer) ([]model.Server, error) {
	if len(items) == 0 {
		return nil, nil
	}
	sortOrder, err := s.nextSortOrder(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := s.now()
	created := make([]model.Server, 0, len(items))
	syncToID := make(map[string]int64, len(items))
	for i := range items {
		item := items[i]
		draft := item.Draft
		if err := draft.Normalize(); err != nil {
			return nil, fmt.Errorf("import %d: %w", i+1, err)
		}
		var credentialID *int64
		if draft.CredentialID != nil {
			credentialID = draft.CredentialID
		} else if draft.Credential != nil {
			sealed, err := s.vault.Encrypt(draft.Credential.Encode(), "server-credential")
			if err != nil {
				return nil, err
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO saved_credentials
				(name, credential_type, encrypted_credential, credential_nonce, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
				credentialName(draft), string(draft.Credential.Type), sealed.Bytes, sealed.Nonce,
				now.Unix(), now.Unix())
			if err != nil {
				return nil, err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return nil, err
			}
			credentialID = &id
		}
		var proxyBytes, proxyNonce *string
		if draft.Proxy != nil && draft.Proxy.Password != nil && *draft.Proxy.Password != "" {
			sealed, err := s.vault.Encrypt(*draft.Proxy.Password, "server-proxy-password")
			if err != nil {
				return nil, err
			}
			proxyBytes, proxyNonce = &sealed.Bytes, &sealed.Nonce
		}
		order := sortOrder + int64(i)
		// Every imported connection gets a fresh sync id, as the Flutter
		// repository does; the source sync id only links jump hosts within
		// this batch.
		syncID := newUUID()
		res, err := tx.ExecContext(ctx, `INSERT INTO servers
			(name, host, port, username, sync_id, created_at, updated_at,
			 credential_id, collect_stats, collect_system_info, proxy_type,
			 proxy_host, proxy_port, proxy_username, encrypted_proxy_password,
			 proxy_password_nonce, jump_host_server_id, environment,
			 initial_snippets, tags, connection_type, serial_config, sort_order,
			 file_management_initial_path, file_management_favorites)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			draft.Name, draft.Host, draft.Port, draft.Username, syncID, now.Unix(), now.Unix(),
			sqlutil.NullInt(credentialID), sqlutil.BoolInt(draft.CollectStats),
			sqlutil.BoolInt(draft.CollectSystem), nullProxyType(draft.Proxy),
			nullProxyHost(draft.Proxy), nullProxyPort(draft.Proxy),
			nullProxyUsername(draft.Proxy), sqlutil.NullString(proxyBytes),
			sqlutil.NullString(proxyNonce), sqlutil.NullInt(draft.JumpHostID),
			model.EncodeEnvironment(draft.Environment), model.EncodeIntList(draft.InitialSnippets),
			model.EncodeStringList(draft.Tags), string(draft.ConnectionType),
			model.EncodeSerial(draft.Serial), order,
			sqlutil.NullString(draft.FileManagementInitialPath),
			model.EncodeStringList(draft.FileManagementFavorites))
		if err != nil {
			return nil, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, err
		}
		if item.SourceSyncID != "" {
			syncToID[item.SourceSyncID] = id
		}
		created = append(created, model.Server{ID: id})
	}
	// Link jump hosts among the imported set.
	for i, item := range items {
		if item.JumpHostSyncID == "" {
			continue
		}
		if target, ok := syncToID[item.JumpHostSyncID]; ok && target != created[i].ID {
			if _, err := tx.ExecContext(ctx, `UPDATE servers SET jump_host_server_id = ? WHERE id = ?`,
				target, created[i].ID); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	out := make([]model.Server, 0, len(created))
	for _, c := range created {
		server, err := s.ServerByID(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, server)
	}
	return out, nil
}

func (s *Store) sealMaidCafeTerminalSecret(secret string, clear bool, existingBytes, existingNonce *string, context string) (struct{ bytes, nonce *string }, error) {
	var out struct{ bytes, nonce *string }
	if context == "" {
		context = "maidcafe-terminal-secret"
	}
	if clear {
		return out, nil
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		out.bytes, out.nonce = existingBytes, existingNonce
		return out, nil
	}
	sealed, err := s.vault.Encrypt(secret, context)
	if err != nil {
		return out, err
	}
	out.bytes, out.nonce = &sealed.Bytes, &sealed.Nonce
	return out, nil
}

// SetMaidCafeMetricsSecret stores or clears the daemon metrics secret.
func (s *Store) SetMaidCafeMetricsSecret(ctx context.Context, serverID int64, secret string) error {
	var bytes, nonce any
	if strings.TrimSpace(secret) != "" {
		sealed, err := s.vault.Encrypt(strings.TrimSpace(secret), "maidcafe-metrics-secret")
		if err != nil {
			return err
		}
		bytes, nonce = sealed.Bytes, sealed.Nonce
	}
	_, err := s.DB().ExecContext(ctx, `UPDATE servers SET
		encrypted_maid_cafe_metrics_secret = ?, maid_cafe_metrics_secret_nonce = ?,
		updated_at = ? WHERE id = ?`, bytes, nonce, s.now().Unix(), serverID)
	return err
}

func nullEmptyString(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return strings.TrimSpace(v)
}

func (s *Store) encryptProxy(draft model.ServerDraft) (struct{ bytes, nonce *string }, error) {
	var out struct{ bytes, nonce *string }
	if draft.Proxy == nil || draft.Proxy.Password == nil || *draft.Proxy.Password == "" {
		return out, nil
	}
	sealed, err := s.vault.Encrypt(*draft.Proxy.Password, "server-proxy-password")
	if err != nil {
		return out, err
	}
	out.bytes, out.nonce = &sealed.Bytes, &sealed.Nonce
	return out, nil
}

func (s *Store) resolveCredential(ctx context.Context, draft model.ServerDraft) (*int64, error) {
	if draft.CredentialID != nil {
		return draft.CredentialID, nil
	}
	if draft.Credential == nil {
		return nil, nil
	}
	cred, err := s.CreateCredential(ctx, credentialName(draft), *draft.Credential)
	if err != nil {
		return nil, err
	}
	return &cred.ID, nil
}

func credentialName(draft model.ServerDraft) string {
	if name := strings.TrimSpace(draft.CredentialName); name != "" {
		return name
	}
	return strings.TrimSpace(draft.Name)
}

func (s *Store) nextSortOrder(ctx context.Context) (int64, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT COALESCE(MAX(sort_order), -1) AS m
		FROM servers WHERE deleted_at IS NULL`)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	return row.Int("m") + 1, nil
}

func serverFromRow(row sqlutil.Row) model.Server {
	server := model.Server{
		ID:                              row.Int("id"),
		Name:                            row.String("name"),
		Host:                            row.String("host"),
		Port:                            int(row.Int("port")),
		Username:                        row.String("username"),
		LastConnectedAt:                 row.TimePtr("last_connected_at"),
		SyncID:                          row.String("sync_id"),
		CreatedAt:                       row.TimePtr("created_at"),
		UpdatedAt:                       row.TimePtr("updated_at"),
		DeletedAt:                       row.TimePtr("deleted_at"),
		CredentialID:                    row.IntPtr("credential_id"),
		CredentialType:                  row.StringPtr("credential_type"),
		EncryptedCredential:             row.StringPtr("encrypted_credential"),
		CredentialNonce:                 row.StringPtr("credential_nonce"),
		HostKeyAlgorithm:                row.StringPtr("host_key_algorithm"),
		HostKeyFingerprint:              row.StringPtr("host_key_fingerprint"),
		CollectStats:                    row.Bool("collect_stats"),
		CollectSystemInfo:               row.Bool("collect_system_info"),
		EncryptedProxyPassword:          row.StringPtr("encrypted_proxy_password"),
		ProxyPasswordNonce:              row.StringPtr("proxy_password_nonce"),
		JumpHostServerID:                row.IntPtr("jump_host_server_id"),
		Environment:                     model.DecodeEnvironment(row.StringPtr("environment")),
		InitialSnippets:                 model.DecodeIntList(row.StringPtr("initial_snippets")),
		Tags:                            model.DecodeStringList(row.StringPtr("tags")),
		ConnectionType:                  model.ConnectionType(row.String("connection_type")),
		Serial:                          model.DecodeSerialConfig(row.StringPtr("serial_config")),
		MaidCafeDaemonURL:               row.StringPtr("maid_cafe_daemon_url"),
		MaidCafeTerminalURL:             row.StringPtr("maid_cafe_terminal_url"),
		MaidCafeDaemonID:                row.StringPtr("maid_cafe_daemon_id"),
		MaidCafeTerminalViaCloud:        row.Bool("maid_cafe_terminal_via_cloud"),
		MaidCafeTerminalPort:            row.IntPtr("maid_cafe_terminal_port"),
		MaidCafeTerminalUser:            row.StringPtr("maid_cafe_terminal_user"),
		MaidCafeTerminalUsers:           model.DecodeStringList(row.StringPtr("maid_cafe_terminal_users")),
		EncryptedMaidCafeMetricsSecret:  row.StringPtr("encrypted_maid_cafe_metrics_secret"),
		MaidCafeMetricsSecretNonce:      row.StringPtr("maid_cafe_metrics_secret_nonce"),
		EncryptedMaidCafeTerminalSecret: row.StringPtr("encrypted_maid_cafe_terminal_secret"),
		MaidCafeTerminalSecretNonce:     row.StringPtr("maid_cafe_terminal_secret_nonce"),
		SortOrder:                       row.IntPtr("sort_order"),
		FileManagementInitialPath:       row.StringPtr("file_management_initial_path"),
		FileManagementFavorites:         model.DecodeStringList(row.StringPtr("file_management_favorites")),
	}
	if server.Port == 0 {
		server.Port = 22
	}
	if server.ConnectionType == "" {
		server.ConnectionType = model.ConnectionSSH
	}
	if row.Get("maid_cafe_terminal_enabled") != nil {
		b := row.Bool("maid_cafe_terminal_enabled")
		server.MaidCafeTerminalEnabled = &b
	}
	if proxyType := row.StringPtr("proxy_type"); proxyType != nil && *proxyType != "" && *proxyType != string(model.ProxyNone) {
		server.Proxy = &model.ServerProxy{
			Type:     model.ProxyType(*proxyType),
			Host:     row.String("proxy_host"),
			Port:     int(row.Int("proxy_port")),
			Username: row.StringPtr("proxy_username"),
		}
		if server.Proxy.Port == 0 {
			server.Proxy.Port = 1080
		}
	}
	return server
}

func nullProxyType(p *model.ServerProxy) any {
	if p == nil {
		return nil
	}
	return string(p.Type)
}

func nullProxyHost(p *model.ServerProxy) any {
	if p == nil {
		return nil
	}
	return p.Host
}

func nullProxyPort(p *model.ServerProxy) any {
	if p == nil {
		return nil
	}
	return p.Port
}

func nullProxyUsername(p *model.ServerProxy) any {
	if p == nil || p.Username == nil {
		return nil
	}
	return *p.Username
}
