package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/sqlutil"
)

const deploymentProjectColumns = `id, name, description, created_at, updated_at`

const deploymentResourceColumns = `id, project_id, kind, name, server_id, configuration, created_at, updated_at`

// ListDeploymentProjects returns every project with its resources, ordered
// by id like Flutter's Drift queries.
func (s *Store) ListDeploymentProjects(ctx context.Context) ([]model.DeploymentProject, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+deploymentProjectColumns+`
		FROM deployment_projects ORDER BY id`)
	if err != nil {
		return nil, err
	}
	resources, err := s.ListDeploymentResources(ctx)
	if err != nil {
		return nil, err
	}
	byProject := map[int64][]model.DeploymentResource{}
	for _, res := range resources {
		byProject[res.ProjectID] = append(byProject[res.ProjectID], res)
	}
	out := make([]model.DeploymentProject, 0, len(rows))
	for _, row := range rows {
		project := deploymentProjectFromRow(row)
		project.Resources = byProject[project.ID]
		out = append(out, project)
	}
	return out, nil
}

// ListDeploymentResources returns every deployment resource ordered by id.
func (s *Store) ListDeploymentResources(ctx context.Context) ([]model.DeploymentResource, error) {
	rows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+deploymentResourceColumns+`
		FROM deployment_resources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	out := make([]model.DeploymentResource, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploymentResourceFromRow(row))
	}
	return out, nil
}

// DeploymentProjectByID reads one project with its resources.
func (s *Store) DeploymentProjectByID(ctx context.Context, id int64) (model.DeploymentProject, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+deploymentProjectColumns+`
		FROM deployment_projects WHERE id = ?`, id)
	if err != nil {
		return model.DeploymentProject{}, err
	}
	if !ok {
		return model.DeploymentProject{}, ErrNotFound
	}
	project := deploymentProjectFromRow(row)
	resources, err := sqlutil.Query(ctx, s.DB(), `SELECT `+deploymentResourceColumns+`
		FROM deployment_resources WHERE project_id = ? ORDER BY id`, id)
	if err != nil {
		return model.DeploymentProject{}, err
	}
	for _, resRow := range resources {
		project.Resources = append(project.Resources, deploymentResourceFromRow(resRow))
	}
	return project, nil
}

// CreateDeploymentProject inserts a project with a trimmed name and
// normalized description.
func (s *Store) CreateDeploymentProject(ctx context.Context, name, description string) (model.DeploymentProject, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.DeploymentProject{}, errEmptyName
	}
	description = strings.TrimSpace(description)
	now := s.now().Unix()
	var desc any
	if description != "" {
		desc = description
	}
	res, err := s.DB().ExecContext(ctx, `INSERT INTO deployment_projects
		(name, description, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		name, desc, now, now)
	if err != nil {
		return model.DeploymentProject{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.DeploymentProject{}, err
	}
	return s.DeploymentProjectByID(ctx, id)
}

// UpdateDeploymentProject changes a project's name and description and bumps
// updated_at.
func (s *Store) UpdateDeploymentProject(ctx context.Context, id int64, name, description string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errEmptyName
	}
	description = strings.TrimSpace(description)
	var desc any
	if description != "" {
		desc = description
	}
	res, err := s.DB().ExecContext(ctx, `UPDATE deployment_projects
		SET name = ?, description = ?, updated_at = ? WHERE id = ?`,
		name, desc, s.now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteDeploymentProject removes a project and all of its resources in one
// transaction.
func (s *Store) DeleteDeploymentProject(ctx context.Context, id int64) error {
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM deployment_resources WHERE project_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM deployment_projects WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// AddDeploymentResource inserts a resource into a project and bumps the
// project's updated_at in one transaction.
func (s *Store) AddDeploymentResource(ctx context.Context, projectID int64, resource model.DeploymentResource) (model.DeploymentResource, error) {
	resource.Name = strings.TrimSpace(resource.Name)
	if resource.Name == "" {
		return model.DeploymentResource{}, errEmptyName
	}
	resource.Kind = strings.TrimSpace(resource.Kind)
	if resource.Kind == "" {
		resource.Kind = string(model.DeploymentResourceOther)
	}
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return model.DeploymentResource{}, err
	}
	defer tx.Rollback()
	if err := requireDeploymentProjectTx(ctx, tx, projectID); err != nil {
		return model.DeploymentResource{}, err
	}
	now := s.now().Unix()
	res, err := tx.ExecContext(ctx, `INSERT INTO deployment_resources
		(project_id, kind, name, server_id, configuration, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		projectID, resource.Kind, resource.Name, nullableInt64(resource.ServerID),
		model.EncodeDeploymentConfig(resource.Configuration), now, now)
	if err != nil {
		return model.DeploymentResource{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.DeploymentResource{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE deployment_projects SET updated_at = ? WHERE id = ?`,
		now, projectID); err != nil {
		return model.DeploymentResource{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.DeploymentResource{}, err
	}
	return s.deploymentResourceByID(ctx, id)
}

// UpdateDeploymentResource replaces a resource's fields and bumps its
// project's updated_at in one transaction.
func (s *Store) UpdateDeploymentResource(ctx context.Context, resource model.DeploymentResource) error {
	resource.Name = strings.TrimSpace(resource.Name)
	if resource.Name == "" {
		return errEmptyName
	}
	resource.Kind = strings.TrimSpace(resource.Kind)
	if resource.Kind == "" {
		resource.Kind = string(model.DeploymentResourceOther)
	}
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row, ok, err := sqlutil.QueryOne(ctx, tx, `SELECT project_id FROM deployment_resources WHERE id = ?`, resource.ID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	projectID := row.Int("project_id")
	now := s.now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE deployment_resources SET
		kind = ?, name = ?, server_id = ?, configuration = ?, updated_at = ?
		WHERE id = ?`,
		resource.Kind, resource.Name, nullableInt64(resource.ServerID),
		model.EncodeDeploymentConfig(resource.Configuration), now, resource.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE deployment_projects SET updated_at = ? WHERE id = ?`,
		now, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteDeploymentResource removes a resource and bumps its project's
// updated_at in one transaction.
func (s *Store) DeleteDeploymentResource(ctx context.Context, id int64) error {
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row, ok, err := sqlutil.QueryOne(ctx, tx, `SELECT project_id FROM deployment_resources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	projectID := row.Int("project_id")
	if _, err := tx.ExecContext(ctx, `DELETE FROM deployment_resources WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE deployment_projects SET updated_at = ? WHERE id = ?`,
		s.now().Unix(), projectID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) deploymentResourceByID(ctx context.Context, id int64) (model.DeploymentResource, error) {
	row, ok, err := sqlutil.QueryOne(ctx, s.DB(), `SELECT `+deploymentResourceColumns+`
		FROM deployment_resources WHERE id = ?`, id)
	if err != nil {
		return model.DeploymentResource{}, err
	}
	if !ok {
		return model.DeploymentResource{}, ErrNotFound
	}
	return deploymentResourceFromRow(row), nil
}

func requireDeploymentProjectTx(ctx context.Context, tx *sql.Tx, id int64) error {
	row, ok, err := sqlutil.QueryOne(ctx, tx, `SELECT COUNT(*) AS n FROM deployment_projects WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if !ok || row.Int("n") == 0 {
		return ErrNotFound
	}
	return nil
}

func nullableInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func deploymentProjectFromRow(row sqlutil.Row) model.DeploymentProject {
	return model.DeploymentProject{
		ID:          row.Int("id"),
		Name:        row.String("name"),
		Description: row.String("description"),
		CreatedAt:   row.Time("created_at"),
		UpdatedAt:   row.Time("updated_at"),
	}
}

func deploymentResourceFromRow(row sqlutil.Row) model.DeploymentResource {
	return model.DeploymentResource{
		ID:            row.Int("id"),
		ProjectID:     row.Int("project_id"),
		Kind:          row.String("kind"),
		Name:          row.String("name"),
		ServerID:      row.IntPtr("server_id"),
		Configuration: model.DecodeDeploymentConfig(row.String("configuration")),
		CreatedAt:     row.Time("created_at"),
		UpdatedAt:     row.Time("updated_at"),
	}
}

// --- TOML catalog ---

// ExportDeploymentCatalogTOML writes the catalog in the same small TOML
// dialect as Flutter's ProjectRepository.exportToml.
func (s *Store) ExportDeploymentCatalogTOML(ctx context.Context) (string, error) {
	projectRows, err := sqlutil.Query(ctx, s.DB(), `SELECT `+deploymentProjectColumns+`
		FROM deployment_projects ORDER BY id`)
	if err != nil {
		return "", err
	}
	resourceRows, err := sqlutil.Query(ctx, s.DB(), `SELECT id, project_id, kind, name,
		server_id, configuration, created_at, updated_at
		FROM deployment_resources ORDER BY id`)
	if err != nil {
		return "", err
	}
	byProject := map[int64][]sqlutil.Row{}
	for _, row := range resourceRows {
		pid := row.Int("project_id")
		byProject[pid] = append(byProject[pid], row)
	}
	var b strings.Builder
	b.WriteString("# MaidKit deployment catalog\nformat_version = 1\n")
	for _, project := range projectRows {
		fmt.Fprintf(&b, "\n[[projects]]\nname = %s\ndescription = %s\n",
			tomlString(project.String("name")), tomlString(project.String("description")))
		pid := project.Int("id")
		for _, res := range byProject[pid] {
			b.WriteString("[[projects.resources]]\n")
			fmt.Fprintf(&b, "kind = %s\n", tomlString(res.String("kind")))
			fmt.Fprintf(&b, "name = %s\n", tomlString(res.String("name")))
			if serverID := res.IntPtr("server_id"); serverID != nil {
				fmt.Fprintf(&b, "server_id = %d\n", *serverID)
			}
			fmt.Fprintf(&b, "configuration_json = %s\n", tomlString(res.String("configuration")))
		}
	}
	return b.String(), nil
}

// ImportDeploymentCatalogTOML parses the Flutter catalog dialect and creates
// new projects/resources, keeping the existing catalog intact. It returns the
// number of projects imported. The import is all-or-nothing.
func (s *Store) ImportDeploymentCatalogTOML(ctx context.Context, source string) (int, error) {
	bundles, err := parseDeploymentCatalogTOML(source)
	if err != nil {
		return 0, err
	}
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	imported := 0
	for _, bundle := range bundles {
		name := strings.TrimSpace(bundle.name)
		if name == "" {
			continue
		}
		description := strings.TrimSpace(bundle.description)
		var desc any
		if description != "" {
			desc = description
		}
		now := s.now().Unix()
		res, err := tx.ExecContext(ctx, `INSERT INTO deployment_projects
			(name, description, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			name, desc, now, now)
		if err != nil {
			return 0, err
		}
		projectID, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		for _, resource := range bundle.resources {
			resName := strings.TrimSpace(resource.name)
			if resName == "" {
				continue
			}
			kind := strings.TrimSpace(resource.kind)
			if kind == "" {
				kind = string(model.DeploymentResourceOther)
			}
			resNow := s.now().Unix()
			if _, err := tx.ExecContext(ctx, `INSERT INTO deployment_resources
				(project_id, kind, name, server_id, configuration, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)`,
				projectID, kind, resName, nullableInt64(resource.serverID),
				model.EncodeDeploymentConfig(resource.configuration), resNow, resNow); err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE deployment_projects SET updated_at = ? WHERE id = ?`,
				resNow, projectID); err != nil {
				return 0, err
			}
		}
		imported++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return imported, nil
}

func tomlString(value string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(value)
	return strings.TrimSuffix(b.String(), "\n")
}

type deploymentResourceBundle struct {
	kind          string
	name          string
	serverID      *int64
	configuration map[string]any
}

type deploymentProjectBundle struct {
	name        string
	description string
	resources   []deploymentResourceBundle
}

// parseDeploymentCatalogTOML implements the intentionally small TOML dialect
// produced by ExportDeploymentCatalogTOML, matching Flutter's _parseToml.
func parseDeploymentCatalogTOML(source string) ([]deploymentProjectBundle, error) {
	source = strings.ReplaceAll(source, "\r\n", "\n")
	source = strings.ReplaceAll(source, "\r", "\n")

	var projects []deploymentProjectBundle
	var name, description *string
	var resources []deploymentResourceBundle
	var resKind, resName *string
	var resServerID *int64
	resConfiguration := map[string]any{}

	commitResource := func() {
		if resKind == nil || resName == nil {
			return
		}
		config := resConfiguration
		if config == nil {
			config = map[string]any{}
		}
		resources = append(resources, deploymentResourceBundle{
			kind:          *resKind,
			name:          *resName,
			serverID:      resServerID,
			configuration: config,
		})
		resKind = nil
		resName = nil
		resServerID = nil
		resConfiguration = map[string]any{}
	}
	commitProject := func() {
		commitResource()
		if name == nil || strings.TrimSpace(*name) == "" {
			name = nil
			description = nil
			resources = nil
			return
		}
		desc := ""
		if description != nil && *description != "" {
			desc = *description
		}
		projects = append(projects, deploymentProjectBundle{
			name:        *name,
			description: desc,
			resources:   append([]deploymentResourceBundle(nil), resources...),
		})
		resources = nil
		name = nil
		description = nil
	}

	for _, raw := range strings.Split(source, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "format_version") {
			continue
		}
		if line == "[[projects]]" {
			commitProject()
			continue
		}
		if line == "[[projects.resources]]" {
			commitResource()
			continue
		}
		split := strings.Index(line, "=")
		if split < 1 {
			continue
		}
		key := strings.TrimSpace(line[:split])
		value := strings.TrimSpace(line[split+1:])
		decoded, err := parseTOMLScalar(value)
		if err != nil {
			return nil, err
		}
		text := tomlScalarText(decoded)
		switch key {
		case "name":
			if resKind == nil {
				v := text
				name = &v
			} else {
				v := text
				resName = &v
			}
		case "description":
			v := text
			description = &v
		case "kind":
			v := text
			resKind = &v
		case "server_id":
			if n, err := parseOptionalInt(text); err == nil {
				resServerID = n
			} else {
				resServerID = nil
			}
		case "configuration_json":
			var parsed any
			if err := json.Unmarshal([]byte(text), &parsed); err != nil {
				return nil, err
			}
			if m, ok := parsed.(map[string]any); ok {
				resConfiguration = m
			}
		}
	}
	commitProject()
	if len(projects) == 0 {
		return nil, errors.New("No MaidKit projects found in TOML.")
	}
	return projects, nil
}

func parseTOMLScalar(value string) (any, error) {
	if strings.HasPrefix(value, `"`) {
		var decoded any
		if err := json.Unmarshal([]byte(value), &decoded); err != nil {
			return nil, err
		}
		return decoded, nil
	}
	return value, nil
}

func tomlScalarText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func parseOptionalInt(text string) (*int64, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("empty")
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, err
	}
	return &n, nil
}
