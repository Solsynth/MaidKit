package store

import (
	"context"
	"errors"
	"time"

	"maidkit/internal/sqlutil"
)

// SaveWorkspaceSnapshot stores the serialized workspace layout under the
// single "last" row used by restore.
func (s *Store) SaveWorkspaceSnapshot(ctx context.Context, payload string) error {
	_, err := s.DB().ExecContext(ctx, `INSERT INTO workspace_snapshots (id, payload, updated_at)
		VALUES ('last', ?, ?)
		ON CONFLICT(id) DO UPDATE SET payload = excluded.payload, updated_at = excluded.updated_at`,
		payload, s.now().Unix())
	return err
}

// WorkspaceSnapshot is the stored layout payload and when it was saved.
type WorkspaceSnapshot struct {
	Payload   string
	UpdatedAt time.Time
}

// LoadWorkspaceSnapshot reads the saved layout. It returns ErrNotFound when
// none exists.
func (s *Store) LoadWorkspaceSnapshot(ctx context.Context) (WorkspaceSnapshot, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT payload, updated_at
		FROM workspace_snapshots WHERE id = 'last'`)
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	if !ok {
		return WorkspaceSnapshot{}, ErrNotFound
	}
	return WorkspaceSnapshot{Payload: row.String("payload"), UpdatedAt: row.Time("updated_at")}, nil
}

// DeleteWorkspaceSnapshot removes the saved layout.
func (s *Store) DeleteWorkspaceSnapshot(ctx context.Context) error {
	_, err := s.DB().ExecContext(ctx, `DELETE FROM workspace_snapshots WHERE id = 'last'`)
	return err
}

// ErrNoSnapshot is returned when there is no saved workspace snapshot.
var ErrNoSnapshot = errors.New("store: no workspace snapshot")
