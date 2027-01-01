package store

import (
	"context"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/sqlutil"
)

const portForwardColumns = `id, server_id, direction, kind, bind_host, bind_port,
	target_host, target_port, auto_start, created_at, updated_at`

// ListPortForwardConfigs returns saved port-forwarding presets for a server.
func (s *Store) ListPortForwardConfigs(ctx context.Context, serverID int64) ([]model.PortForwardConfig, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+portForwardColumns+`
		FROM port_forward_configs WHERE server_id = ?
		ORDER BY id`, serverID)
	if err != nil {
		return nil, err
	}
	out := make([]model.PortForwardConfig, 0, len(rows))
	for _, row := range rows {
		out = append(out, portForwardFromRow(row))
	}
	return out, nil
}

// ListAutoStartPortForwardConfigs returns every server's auto-start presets.
func (s *Store) ListAutoStartPortForwardConfigs(ctx context.Context) ([]model.PortForwardConfig, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+portForwardColumns+`
		FROM port_forward_configs WHERE auto_start = 1 ORDER BY server_id, id`)
	if err != nil {
		return nil, err
	}
	out := make([]model.PortForwardConfig, 0, len(rows))
	for _, row := range rows {
		out = append(out, portForwardFromRow(row))
	}
	return out, nil
}

// SavePortForwardConfig inserts or updates a preset. The same server,
// direction, kind and endpoints identify an existing preset; auto-start can
// only be turned on by saving it again, matching the Flutter repository.
func (s *Store) SavePortForwardConfig(ctx context.Context, cfg model.PortForwardConfig) (model.PortForwardConfig, error) {
	if err := cfg.Normalize(); err != nil {
		return model.PortForwardConfig{}, err
	}
	now := s.now()
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+portForwardColumns+`
		FROM port_forward_configs WHERE server_id = ? AND direction = ? AND kind = ?
		AND bind_host = ? AND bind_port = ? AND target_host = ? AND target_port = ?`,
		cfg.ServerID, string(cfg.Direction), string(cfg.Kind), cfg.BindHost, cfg.BindPort,
		cfg.TargetHost, cfg.TargetPort)
	if err != nil {
		return model.PortForwardConfig{}, err
	}
	if ok {
		existing := portForwardFromRow(row)
		existing.AutoStart = existing.AutoStart || cfg.AutoStart
		existing.UpdatedAt = now
		if _, err := s.DB().ExecContext(ctx, `UPDATE port_forward_configs
			SET auto_start = ?, updated_at = ? WHERE id = ?`,
			sqlutil.BoolInt(existing.AutoStart), now.Unix(), existing.ID); err != nil {
			return model.PortForwardConfig{}, err
		}
		return existing, nil
	}
	res, err := s.DB().ExecContext(ctx, `INSERT INTO port_forward_configs
		(server_id, direction, kind, bind_host, bind_port, target_host, target_port,
		 auto_start, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		cfg.ServerID, string(cfg.Direction), string(cfg.Kind), cfg.BindHost, cfg.BindPort,
		cfg.TargetHost, cfg.TargetPort, sqlutil.BoolInt(cfg.AutoStart), now.Unix(), now.Unix())
	if err != nil {
		return model.PortForwardConfig{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.PortForwardConfig{}, err
	}
	cfg.ID = id
	cfg.CreatedAt = now
	cfg.UpdatedAt = now
	return cfg, nil
}

// SetPortForwardConfigAutoStart toggles auto-start on a saved preset.
func (s *Store) SetPortForwardConfigAutoStart(ctx context.Context, id int64, autoStart bool) error {
	res, err := s.DB().ExecContext(ctx, `UPDATE port_forward_configs
		SET auto_start = ?, updated_at = ? WHERE id = ?`,
		sqlutil.BoolInt(autoStart), s.now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeletePortForwardConfig removes a saved preset.
func (s *Store) DeletePortForwardConfig(ctx context.Context, id int64) error {
	res, err := s.DB().ExecContext(ctx, `DELETE FROM port_forward_configs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func portForwardFromRow(row sqlutil.Row) model.PortForwardConfig {
	created, _ := sqlutil.TimeFromSQL(row.Get("created_at"))
	updated, _ := sqlutil.TimeFromSQL(row.Get("updated_at"))
	autoStart, _ := sqlutil.AsBool(row.Get("auto_start"))
	cfg := model.PortForwardConfig{
		ID:         row.Int("id"),
		ServerID:   row.Int("server_id"),
		Direction:  model.PortForwardDirection(row.String("direction")),
		Kind:       model.PortForwardKind(row.String("kind")),
		BindHost:   row.String("bind_host"),
		BindPort:   int(row.Int("bind_port")),
		TargetHost: row.String("target_host"),
		TargetPort: int(row.Int("target_port")),
		AutoStart:  autoStart,
		CreatedAt:  created,
		UpdatedAt:  updated,
	}
	if cfg.CreatedAt.IsZero() {
		cfg.CreatedAt = time.Unix(0, 0).UTC()
	}
	if cfg.UpdatedAt.IsZero() {
		cfg.UpdatedAt = cfg.CreatedAt
	}
	return cfg
}
