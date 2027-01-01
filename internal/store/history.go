package store

import (
	"context"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/sqlutil"
)

// AddHistory records one activity history entry.
func (s *Store) AddHistory(ctx context.Context, entry model.HistoryEntry) (model.HistoryEntry, error) {
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = s.now()
	}
	res, err := s.DB().ExecContext(ctx, `INSERT INTO history_entries
		(kind, server_id, server_name, title, detail, success, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		string(entry.Kind), sqlutil.NullInt(entry.ServerID), entry.ServerName,
		entry.Title, entry.Detail, sqlutil.BoolInt(entry.Success),
		entry.CreatedAt.UTC().Unix())
	if err != nil {
		return model.HistoryEntry{}, err
	}
	entry.ID, err = res.LastInsertId()
	return entry, err
}

// ListHistory returns history entries newest first. An empty kind lists all
// kinds; limit <= 0 means no limit.
func (s *Store) ListHistory(ctx context.Context, kind string, limit int) ([]model.HistoryEntry, error) {
	query := `SELECT id, kind, server_id, server_name, title, detail, success, created_at
		FROM history_entries`
	var args []any
	if strings.TrimSpace(kind) != "" {
		query += ` WHERE kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY created_at DESC, id DESC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := sqlutil.Query(ctx, s.DB(), query, args...)
	if err != nil {
		return nil, err
	}
	out := make([]model.HistoryEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.HistoryEntry{
			ID:         row.Int("id"),
			Kind:       model.HistoryKind(row.String("kind")),
			ServerID:   row.IntPtr("server_id"),
			ServerName: row.String("server_name"),
			Title:      row.String("title"),
			Detail:     row.String("detail"),
			Success:    row.Bool("success"),
			CreatedAt:  row.Time("created_at"),
		})
	}
	return out, nil
}

// ClearHistory deletes history entries, all kinds when kind is empty.
func (s *Store) ClearHistory(ctx context.Context, kind string) error {
	if strings.TrimSpace(kind) == "" {
		_, err := s.DB().ExecContext(ctx, `DELETE FROM history_entries`)
		return err
	}
	_, err := s.DB().ExecContext(ctx, `DELETE FROM history_entries WHERE kind = ?`, kind)
	return err
}

// AddCommand records a command typed in a terminal session.
func (s *Store) AddCommand(ctx context.Context, serverID *int64, command string) error {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil
	}
	_, err := s.DB().ExecContext(ctx, `INSERT INTO command_history (server_id, command, created_at)
		VALUES (?, ?, ?)`, sqlutil.NullInt(serverID), command, s.now().Unix())
	return err
}

// CommandEntry is one stored command line.
type CommandEntry struct {
	ID        int64     `json:"id"`
	ServerID  *int64    `json:"serverId,omitempty"`
	Command   string    `json:"command"`
	CreatedAt time.Time `json:"createdAt"`
}

// ListCommands returns recent commands, newest first.
func (s *Store) ListCommands(ctx context.Context, serverID *int64, limit int) ([]CommandEntry, error) {
	if limit <= 0 {
		limit = 200
	}
	query := `SELECT id, server_id, command, created_at FROM command_history`
	var args []any
	if serverID != nil {
		query += ` WHERE server_id = ?`
		args = append(args, *serverID)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := sqlutil.Query(ctx, s.DB(), query, args...)
	if err != nil {
		return nil, err
	}
	out := make([]CommandEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, CommandEntry{
			ID:        row.Int("id"),
			ServerID:  row.IntPtr("server_id"),
			Command:   row.String("command"),
			CreatedAt: row.Time("created_at"),
		})
	}
	return out, nil
}

// ClearCommands deletes stored commands, all servers when serverID is nil.
func (s *Store) ClearCommands(ctx context.Context, serverID *int64) error {
	if serverID == nil {
		_, err := s.DB().ExecContext(ctx, `DELETE FROM command_history`)
		return err
	}
	_, err := s.DB().ExecContext(ctx, `DELETE FROM command_history WHERE server_id = ?`, *serverID)
	return err
}
