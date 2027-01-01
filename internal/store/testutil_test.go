package store

import (
	"context"

	"maidkit/internal/sqlutil"
)

func queryOne(ctx context.Context, s *Store, query string, args ...any) (sqlutil.Row, bool, error) {
	return sqlutil.QueryOne(ctx, s.DB(), query, args...)
}
