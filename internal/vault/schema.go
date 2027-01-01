package vault

// schemaStatements creates every table the native MaidKit port uses. Tables
// the Flutter app owns keep Drift's table and column names so an existing
// `.maidkit` vault opens, reads and keeps syncing without a migration.
var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS vault_metadata (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		format_version INTEGER NOT NULL,
		salt TEXT NOT NULL,
		wrapped_data_key TEXT NOT NULL,
		wrapped_data_key_nonce TEXT NOT NULL,
		verifier TEXT NOT NULL,
		verifier_nonce TEXT NOT NULL,
		sync_passphrase_ciphertext TEXT,
		sync_passphrase_nonce TEXT,
		encrypted_tailscale_auth_key TEXT,
		tailscale_auth_key_nonce TEXT,
		created_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS saved_credentials (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		credential_type TEXT NOT NULL,
		encrypted_credential TEXT NOT NULL,
		credential_nonce TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS servers (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		host TEXT NOT NULL,
		port INTEGER NOT NULL DEFAULT 22,
		username TEXT NOT NULL,
		last_connected_at INTEGER,
		sync_id TEXT,
		created_at INTEGER,
		updated_at INTEGER,
		deleted_at INTEGER,
		credential_type TEXT,
		encrypted_credential TEXT,
		credential_nonce TEXT,
		credential_id INTEGER,
		host_key_algorithm TEXT,
		host_key_fingerprint TEXT,
		collect_stats INTEGER NOT NULL DEFAULT 1,
		collect_system_info INTEGER NOT NULL DEFAULT 1,
		proxy_type TEXT,
		proxy_host TEXT,
		proxy_port INTEGER,
		proxy_username TEXT,
		encrypted_proxy_password TEXT,
		proxy_password_nonce TEXT,
		jump_host_server_id INTEGER,
		environment TEXT,
		initial_snippets TEXT,
		tags TEXT,
		connection_type TEXT NOT NULL DEFAULT 'ssh',
		serial_config TEXT,
		maid_cafe_daemon_url TEXT,
		encrypted_maid_cafe_webhook_secret TEXT,
		maid_cafe_webhook_secret_nonce TEXT,
		encrypted_maid_cafe_metrics_secret TEXT,
		maid_cafe_metrics_secret_nonce TEXT,
		maid_cafe_terminal_url TEXT,
		encrypted_maid_cafe_terminal_secret TEXT,
		maid_cafe_terminal_secret_nonce TEXT,
		maid_cafe_daemon_id TEXT,
		maid_cafe_terminal_via_cloud INTEGER NOT NULL DEFAULT 0,
		maid_cafe_terminal_port INTEGER,
		maid_cafe_terminal_enabled INTEGER,
		maid_cafe_terminal_user TEXT,
		maid_cafe_terminal_users TEXT,
		sort_order INTEGER,
		file_management_initial_path TEXT,
		file_management_favorites TEXT
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS servers_sync_id_unique ON servers (sync_id)`,
	`CREATE TABLE IF NOT EXISTS compose_project_links (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		server_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		directory TEXT NOT NULL,
		runtime TEXT NOT NULL,
		scope TEXT NOT NULL,
		linked_at INTEGER NOT NULL
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS compose_project_links_location_unique
		ON compose_project_links (server_id, directory, scope)`,
	`CREATE TABLE IF NOT EXISTS container_cache_entries (
		server_id INTEGER NOT NULL,
		runtime TEXT NOT NULL,
		scope TEXT NOT NULL,
		container_id TEXT NOT NULL,
		name TEXT NOT NULL,
		image TEXT NOT NULL,
		state TEXT NOT NULL,
		status TEXT NOT NULL,
		compose_project TEXT,
		cached_at INTEGER NOT NULL,
		PRIMARY KEY (server_id, runtime, scope, container_id)
	)`,
	`CREATE TABLE IF NOT EXISTS deployment_projects (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		description TEXT,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS deployment_resources (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL,
		kind TEXT NOT NULL,
		name TEXT NOT NULL,
		server_id INTEGER,
		configuration TEXT NOT NULL DEFAULT '{}',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS script_snippets (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		script TEXT NOT NULL,
		tags TEXT,
		excluded_from_autocomplete INTEGER NOT NULL DEFAULT 0,
		dangerous INTEGER NOT NULL DEFAULT 0,
		last_server_ids TEXT,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS app_settings (
		key TEXT NOT NULL PRIMARY KEY,
		value TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS workspace_snapshots (
		id TEXT NOT NULL PRIMARY KEY,
		payload TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS history_entries (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		kind TEXT NOT NULL,
		server_id INTEGER,
		server_name TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT '',
		success INTEGER NOT NULL DEFAULT 1,
		created_at INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS history_entries_kind_created
		ON history_entries (kind, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS command_history (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		server_id INTEGER,
		command TEXT NOT NULL,
		created_at INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS command_history_created
		ON command_history (created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS port_forward_configs (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		server_id INTEGER NOT NULL,
		direction TEXT NOT NULL,
		kind TEXT NOT NULL,
		bind_host TEXT NOT NULL,
		bind_port INTEGER NOT NULL,
		target_host TEXT NOT NULL,
		target_port INTEGER NOT NULL,
		auto_start INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS agent_providers (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		encrypted_api_key TEXT NOT NULL,
		api_key_nonce TEXT NOT NULL,
		base_url TEXT,
		model TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS agent_provider_models (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		provider_id INTEGER NOT NULL,
		model TEXT NOT NULL,
		created_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS mcp_servers (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		command TEXT NOT NULL,
		arguments TEXT NOT NULL DEFAULT '[]',
		environment TEXT NOT NULL DEFAULT '{}',
		enabled INTEGER NOT NULL DEFAULT 1,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS agent_skills (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		content TEXT NOT NULL,
		enabled INTEGER NOT NULL DEFAULT 1,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS vault_imports (
		id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
		source TEXT NOT NULL,
		format TEXT NOT NULL,
		summary TEXT NOT NULL DEFAULT '',
		imported_servers INTEGER NOT NULL DEFAULT 0,
		imported_credentials INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	)`,
}
