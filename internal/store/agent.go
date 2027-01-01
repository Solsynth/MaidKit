package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/sqlutil"
	"maidkit/internal/vault"
)

const agentProviderColumns = `id, name, encrypted_api_key, api_key_nonce,
	base_url, model, updated_at`

func agentProviderFromRow(row sqlutil.Row) model.AgentProvider {
	return model.AgentProvider{
		ID:              row.Int("id"),
		Name:            row.String("name"),
		EncryptedAPIKey: row.String("encrypted_api_key"),
		APIKeyNonce:     row.String("api_key_nonce"),
		BaseURL:         row.String("base_url"),
		Model:           row.String("model"),
		UpdatedAt:       row.Time("updated_at"),
	}
}

// ListAgentProviders returns every saved chat provider ordered by id.
func (s *Store) ListAgentProviders(ctx context.Context) ([]model.AgentProvider, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+agentProviderColumns+`
		FROM agent_providers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	out := make([]model.AgentProvider, 0, len(rows))
	for _, row := range rows {
		out = append(out, agentProviderFromRow(row))
	}
	return out, nil
}

// AgentProviderByID reads one provider profile.
func (s *Store) AgentProviderByID(ctx context.Context, id int64) (model.AgentProvider, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+agentProviderColumns+`
		FROM agent_providers WHERE id = ?`, id)
	if err != nil {
		return model.AgentProvider{}, err
	}
	if !ok {
		return model.AgentProvider{}, ErrNotFound
	}
	return agentProviderFromRow(row), nil
}

// AgentProviderAPIKey decrypts a provider's stored API key.
func (s *Store) AgentProviderAPIKey(ctx context.Context, provider model.AgentProvider) (string, error) {
	if provider.EncryptedAPIKey == "" {
		return "", nil
	}
	return s.VaultDecrypt(vault.Sealed{Bytes: provider.EncryptedAPIKey, Nonce: provider.APIKeyNonce}, "agent-provider-api-key")
}

// CreateAgentProvider stores a new provider profile and its known models.
func (s *Store) CreateAgentProvider(ctx context.Context, name, apiKey, baseURL, defaultModel string, models []string) (model.AgentProvider, error) {
	name = strings.TrimSpace(name)
	defaultModel = strings.TrimSpace(defaultModel)
	if name == "" || defaultModel == "" {
		return model.AgentProvider{}, errors.New("agent: provider name and model are required")
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return model.AgentProvider{}, errors.New("agent: an API key is required for a new provider")
	}
	sealed, err := s.VaultEncrypt(apiKey, "agent-provider-api-key")
	if err != nil {
		return model.AgentProvider{}, err
	}
	now := s.now()
	res, err := s.DB().ExecContext(ctx, `INSERT INTO agent_providers
		(name, encrypted_api_key, api_key_nonce, base_url, model, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		name, sealed.Bytes, sealed.Nonce, model.NormalizeAgentBaseURL(baseURL), defaultModel, now.Unix())
	if err != nil {
		return model.AgentProvider{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.AgentProvider{}, err
	}
	seen := map[string]bool{}
	all := append([]string{defaultModel}, models...)
	for _, item := range all {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		if err := s.addProviderModel(ctx, id, item, now.Unix()); err != nil {
			return model.AgentProvider{}, err
		}
	}
	return s.AgentProviderByID(ctx, id)
}

// UpdateAgentProvider changes a profile. An empty apiKey keeps the stored
// key; new models are added to the catalog.
func (s *Store) UpdateAgentProvider(ctx context.Context, id int64, name, apiKey, baseURL, defaultModel string, models []string) (model.AgentProvider, error) {
	existing, err := s.AgentProviderByID(ctx, id)
	if err != nil {
		return model.AgentProvider{}, err
	}
	name = strings.TrimSpace(name)
	defaultModel = strings.TrimSpace(defaultModel)
	if name == "" || defaultModel == "" {
		return model.AgentProvider{}, errors.New("agent: provider name and model are required")
	}
	encryptedKey, keyNonce := existing.EncryptedAPIKey, existing.APIKeyNonce
	if key := strings.TrimSpace(apiKey); key != "" {
		sealed, err := s.VaultEncrypt(key, "agent-provider-api-key")
		if err != nil {
			return model.AgentProvider{}, err
		}
		encryptedKey, keyNonce = sealed.Bytes, sealed.Nonce
	}
	now := s.now()
	if _, err := s.DB().ExecContext(ctx, `UPDATE agent_providers
		SET name = ?, encrypted_api_key = ?, api_key_nonce = ?, base_url = ?, model = ?, updated_at = ?
		WHERE id = ?`,
		name, encryptedKey, keyNonce, model.NormalizeAgentBaseURL(baseURL), defaultModel, now.Unix(), id); err != nil {
		return model.AgentProvider{}, err
	}
	seen := map[string]bool{defaultModel: true}
	if err := s.addProviderModel(ctx, id, defaultModel, now.Unix()); err != nil {
		return model.AgentProvider{}, err
	}
	for _, item := range models {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		if err := s.addProviderModel(ctx, id, item, now.Unix()); err != nil {
			return model.AgentProvider{}, err
		}
	}
	return s.AgentProviderByID(ctx, id)
}

// DeleteAgentProvider removes a profile and its model catalog.
func (s *Store) DeleteAgentProvider(ctx context.Context, id int64) error {
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM agent_provider_models WHERE provider_id = ?`, id); err != nil {
		return err
	}
	_, err := s.DB().ExecContext(ctx, `DELETE FROM agent_providers WHERE id = ?`, id)
	return err
}

// ListAgentProviderModels returns the model catalog for a provider.
func (s *Store) ListAgentProviderModels(ctx context.Context, providerID int64) ([]model.AgentProviderModel, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT id, provider_id, model, created_at
		FROM agent_provider_models WHERE provider_id = ? ORDER BY model COLLATE NOCASE`, providerID)
	if err != nil {
		return nil, err
	}
	out := make([]model.AgentProviderModel, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.AgentProviderModel{
			ID:         row.Int("id"),
			ProviderID: row.Int("provider_id"),
			Model:      row.String("model"),
			CreatedAt:  row.Time("created_at"),
		})
	}
	return out, nil
}

// AddAgentProviderModel adds a model to a provider's catalog when missing.
func (s *Store) AddAgentProviderModel(ctx context.Context, providerID int64, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("agent: model is empty")
	}
	return s.addProviderModel(ctx, providerID, value, s.now().Unix())
}

func (s *Store) addProviderModel(ctx context.Context, providerID int64, value string, createdAt int64) error {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT id FROM agent_provider_models
		WHERE provider_id = ? AND model = ? LIMIT 1`, providerID, value)
	if err != nil {
		return err
	}
	if ok {
		_ = row
		return nil
	}
	_, err = s.DB().ExecContext(ctx, `INSERT INTO agent_provider_models (provider_id, model, created_at)
		VALUES (?, ?, ?)`, providerID, value, createdAt)
	return err
}

// DeleteAgentProviderModel removes one catalog entry.
func (s *Store) DeleteAgentProviderModel(ctx context.Context, id int64) error {
	_, err := s.DB().ExecContext(ctx, `DELETE FROM agent_provider_models WHERE id = ?`, id)
	return err
}

// --- MCP servers ---

const mcpServerColumns = `id, name, command, arguments, environment, enabled, created_at, updated_at`

func mcpServerFromRow(row sqlutil.Row) model.MCPServer {
	return model.MCPServer{
		ID:          row.Int("id"),
		Name:        row.String("name"),
		Command:     row.String("command"),
		Arguments:   decodeStringList(row.String("arguments")),
		Environment: decodeStringMap(row.String("environment")),
		Enabled:     row.Bool("enabled"),
		CreatedAt:   row.Time("created_at"),
		UpdatedAt:   row.Time("updated_at"),
	}
}

// ListMCPServers returns every configured MCP server ordered by name.
func (s *Store) ListMCPServers(ctx context.Context) ([]model.MCPServer, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+mcpServerColumns+`
		FROM mcp_servers ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	out := make([]model.MCPServer, 0, len(rows))
	for _, row := range rows {
		out = append(out, mcpServerFromRow(row))
	}
	return out, nil
}

// MCPServerByID reads one configured MCP server.
func (s *Store) MCPServerByID(ctx context.Context, id int64) (model.MCPServer, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+mcpServerColumns+`
		FROM mcp_servers WHERE id = ?`, id)
	if err != nil {
		return model.MCPServer{}, err
	}
	if !ok {
		return model.MCPServer{}, ErrNotFound
	}
	return mcpServerFromRow(row), nil
}

// CreateMCPServer stores a new MCP server definition.
func (s *Store) CreateMCPServer(ctx context.Context, server model.MCPServer) (model.MCPServer, error) {
	server.Name = strings.TrimSpace(server.Name)
	server.Command = strings.TrimSpace(server.Command)
	if server.Name == "" || server.Command == "" {
		return model.MCPServer{}, errors.New("agent: an MCP server needs a name and a launch command")
	}
	now := s.now()
	res, err := s.DB().ExecContext(ctx, `INSERT INTO mcp_servers
		(name, command, arguments, environment, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		server.Name, server.Command, encodeStringList(server.Arguments),
		encodeStringMap(server.Environment), boolInt(server.Enabled), now.Unix(), now.Unix())
	if err != nil {
		return model.MCPServer{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.MCPServer{}, err
	}
	return s.MCPServerByID(ctx, id)
}

// UpdateMCPServer changes an MCP server definition.
func (s *Store) UpdateMCPServer(ctx context.Context, server model.MCPServer) (model.MCPServer, error) {
	server.Name = strings.TrimSpace(server.Name)
	server.Command = strings.TrimSpace(server.Command)
	if server.Name == "" || server.Command == "" {
		return model.MCPServer{}, errors.New("agent: an MCP server needs a name and a launch command")
	}
	if _, err := s.DB().ExecContext(ctx, `UPDATE mcp_servers
		SET name = ?, command = ?, arguments = ?, environment = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		server.Name, server.Command, encodeStringList(server.Arguments),
		encodeStringMap(server.Environment), boolInt(server.Enabled), s.now().Unix(), server.ID); err != nil {
		return model.MCPServer{}, err
	}
	return s.MCPServerByID(ctx, server.ID)
}

// DeleteMCPServer removes an MCP server definition.
func (s *Store) DeleteMCPServer(ctx context.Context, id int64) error {
	_, err := s.DB().ExecContext(ctx, `DELETE FROM mcp_servers WHERE id = ?`, id)
	return err
}

// --- skills ---

const agentSkillColumns = `id, name, description, content, enabled, created_at, updated_at`

func agentSkillFromRow(row sqlutil.Row) model.AgentSkill {
	return model.AgentSkill{
		ID:          row.Int("id"),
		Name:        row.String("name"),
		Description: row.String("description"),
		Content:     row.String("content"),
		Enabled:     row.Bool("enabled"),
		CreatedAt:   row.Time("created_at"),
		UpdatedAt:   row.Time("updated_at"),
	}
}

// ListAgentSkills returns every saved skill ordered by name.
func (s *Store) ListAgentSkills(ctx context.Context) ([]model.AgentSkill, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+agentSkillColumns+`
		FROM agent_skills ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	out := make([]model.AgentSkill, 0, len(rows))
	for _, row := range rows {
		out = append(out, agentSkillFromRow(row))
	}
	return out, nil
}

// AgentSkillByID reads one skill.
func (s *Store) AgentSkillByID(ctx context.Context, id int64) (model.AgentSkill, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+agentSkillColumns+`
		FROM agent_skills WHERE id = ?`, id)
	if err != nil {
		return model.AgentSkill{}, err
	}
	if !ok {
		return model.AgentSkill{}, ErrNotFound
	}
	return agentSkillFromRow(row), nil
}

// CreateAgentSkill stores a new skill.
func (s *Store) CreateAgentSkill(ctx context.Context, name, description, content string, enabled bool) (model.AgentSkill, error) {
	name = strings.TrimSpace(name)
	content = strings.TrimSpace(content)
	if err := model.ValidateAgentSkill(name, content); err != nil {
		return model.AgentSkill{}, err
	}
	now := s.now()
	res, err := s.DB().ExecContext(ctx, `INSERT INTO agent_skills
		(name, description, content, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		name, strings.TrimSpace(description), content, boolInt(enabled), now.Unix(), now.Unix())
	if err != nil {
		return model.AgentSkill{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.AgentSkill{}, err
	}
	return s.AgentSkillByID(ctx, id)
}

// UpdateAgentSkill changes a skill.
func (s *Store) UpdateAgentSkill(ctx context.Context, id int64, name, description, content string, enabled bool) (model.AgentSkill, error) {
	name = strings.TrimSpace(name)
	content = strings.TrimSpace(content)
	if err := model.ValidateAgentSkill(name, content); err != nil {
		return model.AgentSkill{}, err
	}
	if _, err := s.DB().ExecContext(ctx, `UPDATE agent_skills
		SET name = ?, description = ?, content = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		name, strings.TrimSpace(description), content, boolInt(enabled), s.now().Unix(), id); err != nil {
		return model.AgentSkill{}, err
	}
	return s.AgentSkillByID(ctx, id)
}

// SetAgentSkillEnabled toggles whether the agent may use a skill.
func (s *Store) SetAgentSkillEnabled(ctx context.Context, id int64, enabled bool) error {
	_, err := s.DB().ExecContext(ctx, `UPDATE agent_skills SET enabled = ?, updated_at = ? WHERE id = ?`,
		boolInt(enabled), s.now().Unix(), id)
	return err
}

// DeleteAgentSkill removes a skill.
func (s *Store) DeleteAgentSkill(ctx context.Context, id int64) error {
	_, err := s.DB().ExecContext(ctx, `DELETE FROM agent_skills WHERE id = ?`, id)
	return err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func encodeStringList(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeStringList(raw string) []string {
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil
	}
	return values
}

func encodeStringMap(values map[string]string) string {
	if len(values) == 0 {
		return "{}"
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func decodeStringMap(raw string) map[string]string {
	var values map[string]string
	if err := json.Unmarshal([]byte(raw), &values); err != nil || values == nil {
		return map[string]string{}
	}
	return values
}
