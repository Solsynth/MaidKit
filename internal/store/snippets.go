package store

import (
	"context"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/sqlutil"
)

const snippetColumns = `id, name, script, tags, excluded_from_autocomplete,
	dangerous, last_server_ids, created_at, updated_at`

// ListSnippets returns all snippets ordered by name.
func (s *Store) ListSnippets(ctx context.Context) ([]model.Snippet, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+snippetColumns+`
		FROM script_snippets ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	out := make([]model.Snippet, 0, len(rows))
	for _, row := range rows {
		out = append(out, snippetFromRow(row))
	}
	return out, nil
}

// AutocompleteSnippets returns snippets eligible for the terminal quick pick.
func (s *Store) AutocompleteSnippets(ctx context.Context) ([]model.Snippet, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+snippetColumns+`
		FROM script_snippets WHERE excluded_from_autocomplete = 0
		ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	out := make([]model.Snippet, 0, len(rows))
	for _, row := range rows {
		out = append(out, snippetFromRow(row))
	}
	return out, nil
}

// SnippetByID reads one snippet.
func (s *Store) SnippetByID(ctx context.Context, id int64) (model.Snippet, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+snippetColumns+`
		FROM script_snippets WHERE id = ?`, id)
	if err != nil {
		return model.Snippet{}, err
	}
	if !ok {
		return model.Snippet{}, ErrNotFound
	}
	return snippetFromRow(row), nil
}

// CreateSnippet inserts a snippet.
func (s *Store) CreateSnippet(ctx context.Context, snippet model.Snippet) (model.Snippet, error) {
	if err := normalizeSnippet(&snippet); err != nil {
		return model.Snippet{}, err
	}
	now := s.now()
	res, err := s.DB().ExecContext(ctx, `INSERT INTO script_snippets
		(name, script, tags, excluded_from_autocomplete, dangerous, last_server_ids,
		 created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		snippet.Name, snippet.Script, model.EncodeStringList(snippet.Tags),
		sqlutil.BoolInt(snippet.ExcludedFromAutocomplete), sqlutil.BoolInt(snippet.Dangerous),
		model.EncodeIntList(snippet.LastServerIDs), now.Unix(), now.Unix())
	if err != nil {
		return model.Snippet{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.Snippet{}, err
	}
	return s.SnippetByID(ctx, id)
}

// UpdateSnippet replaces an existing snippet.
func (s *Store) UpdateSnippet(ctx context.Context, snippet model.Snippet) (model.Snippet, error) {
	if err := normalizeSnippet(&snippet); err != nil {
		return model.Snippet{}, err
	}
	res, err := s.DB().ExecContext(ctx, `UPDATE script_snippets SET
		name = ?, script = ?, tags = ?, excluded_from_autocomplete = ?,
		dangerous = ?, last_server_ids = ?, updated_at = ? WHERE id = ?`,
		snippet.Name, snippet.Script, model.EncodeStringList(snippet.Tags),
		sqlutil.BoolInt(snippet.ExcludedFromAutocomplete), sqlutil.BoolInt(snippet.Dangerous),
		model.EncodeIntList(snippet.LastServerIDs), s.now().Unix(), snippet.ID)
	if err != nil {
		return model.Snippet{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.Snippet{}, ErrNotFound
	}
	return s.SnippetByID(ctx, snippet.ID)
}

// DeleteSnippet removes a snippet.
func (s *Store) DeleteSnippet(ctx context.Context, id int64) error {
	res, err := s.DB().ExecContext(ctx, `DELETE FROM script_snippets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RememberSnippetServers stores the servers last checked for a snippet.
func (s *Store) RememberSnippetServers(ctx context.Context, id int64, serverIDs []int64) error {
	_, err := s.DB().ExecContext(ctx, `UPDATE script_snippets
		SET last_server_ids = ?, updated_at = ? WHERE id = ?`,
		model.EncodeIntList(serverIDs), s.now().Unix(), id)
	return err
}

func snippetFromRow(row sqlutil.Row) model.Snippet {
	return model.Snippet{
		ID:                       row.Int("id"),
		Name:                     row.String("name"),
		Script:                   row.String("script"),
		Tags:                     model.DecodeStringList(row.StringPtr("tags")),
		ExcludedFromAutocomplete: row.Bool("excluded_from_autocomplete"),
		Dangerous:                row.Bool("dangerous"),
		LastServerIDs:            model.DecodeIntList(row.StringPtr("last_server_ids")),
		CreatedAt:                row.Time("created_at"),
		UpdatedAt:                row.Time("updated_at"),
	}
}

func normalizeSnippet(snippet *model.Snippet) error {
	snippet.Name = strings.TrimSpace(snippet.Name)
	if snippet.Name == "" {
		return errEmptyName
	}
	if strings.TrimSpace(snippet.Script) == "" {
		snippet.Script = ""
	}
	snippet.Tags = model.CleanStringList(snippet.Tags)
	return nil
}

type storeError string

func (e storeError) Error() string { return string(e) }

const errEmptyName = storeError("name is required")
