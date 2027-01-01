package vault_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"maidkit/internal/store"
	"maidkit/internal/vault"

	_ "modernc.org/sqlite"
)

var flutterDeploymentTables = []struct {
	name    string
	columns []string
}{
	{"compose_project_links", []string{
		"id", "server_id", "name", "directory", "runtime", "scope", "linked_at",
	}},
	{"container_cache_entries", []string{
		"server_id", "runtime", "scope", "container_id", "name", "image",
		"state", "status", "compose_project", "cached_at",
	}},
	{"deployment_projects", []string{
		"id", "name", "description", "created_at", "updated_at",
	}},
	{"deployment_resources", []string{
		"id", "project_id", "kind", "name", "server_id", "configuration",
		"created_at", "updated_at",
	}},
}

func tableColumns(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var cid, notNull, pk int
		var name, kind string
		var dflt any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestFreshVaultHasFlutterDeploymentTables checks that a natively created
// vault carries the Drift-named deployment catalog tables with their columns.
func TestFreshVaultHasFlutterDeploymentTables(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "fresh.maidkit")
	v, err := vault.Create(ctx, path, "pw")
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	for _, table := range flutterDeploymentTables {
		got := tableColumns(t, v.DB(), table.name)
		if !reflect.DeepEqual(got, table.columns) {
			t.Errorf("table %s columns = %v, want %v", table.name, got, table.columns)
		}
	}
	// The configuration column defaults to {} like Drift's schema.
	if _, err := v.DB().ExecContext(ctx, `INSERT INTO deployment_resources
		(project_id, kind, name, created_at, updated_at) VALUES (1, 'other', 'x', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	var configuration string
	if err := v.DB().QueryRowContext(ctx, `SELECT configuration FROM deployment_resources WHERE id = 1`).Scan(&configuration); err != nil {
		t.Fatal(err)
	}
	if configuration != "{}" {
		t.Fatalf("default configuration = %q", configuration)
	}
}

// TestOpensFlutterDeploymentCatalogTables starts from the Drift DDL (including
// the unique compose link index) and verifies our schema does not disturb it
// and can read rows written in Drift's column layout.
func TestOpensFlutterDeploymentCatalogTables(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "flutter.maidkit")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	driftSchema := []string{
		`CREATE TABLE compose_project_links (
			id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
			server_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			directory TEXT NOT NULL,
			runtime TEXT NOT NULL,
			scope TEXT NOT NULL,
			linked_at INTEGER NOT NULL)`,
		`CREATE UNIQUE INDEX compose_project_links_location_unique
			ON compose_project_links (server_id, directory, scope)`,
		`CREATE TABLE container_cache_entries (
			server_id INTEGER NOT NULL,
			runtime TEXT NOT NULL,
			scope TEXT NOT NULL,
			container_id TEXT NOT NULL,
			name TEXT NOT NULL,
			image TEXT NOT NULL,
			state TEXT NOT NULL,
			status TEXT NOT NULL,
			compose_project TEXT NULL,
			cached_at INTEGER NOT NULL,
			PRIMARY KEY (server_id, runtime, scope, container_id))`,
		`CREATE TABLE deployment_projects (
			id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			description TEXT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL)`,
		`CREATE TABLE deployment_resources (
			id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
			project_id INTEGER NOT NULL,
			kind TEXT NOT NULL,
			name TEXT NOT NULL,
			server_id INTEGER NULL,
			configuration TEXT NOT NULL DEFAULT '{}',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL)`,
	}
	for _, stmt := range driftSchema {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO compose_project_links
		(server_id, name, directory, runtime, scope, linked_at)
		VALUES (1, 'web', '/srv/web', 'docker', 'user', 1700000000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO container_cache_entries
		(server_id, runtime, scope, container_id, name, image, state, status, compose_project, cached_at)
		VALUES (1, 'docker', 'user', 'abc', 'web', 'nginx:latest', 'running', 'Up 2 hours', 'web', 1700000000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO deployment_projects
		(name, description, created_at, updated_at) VALUES ('Legacy', NULL, 1700000000, 1700000001)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO deployment_resources
		(project_id, kind, name, server_id, configuration, created_at, updated_at)
		VALUES (1, 'compose', 'web', 1, '{"compose_project":"web"}', 1700000000, 1700000001)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	v, err := vault.Create(ctx, path, "pw")
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	// The Drift-created unique index survives untouched.
	var indexName string
	if err := v.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master
		WHERE type = 'index' AND tbl_name = 'compose_project_links'`).Scan(&indexName); err != nil {
		t.Fatal(err)
	}
	if indexName != "compose_project_links_location_unique" {
		t.Fatalf("index = %q", indexName)
	}
	s := store.New(v)
	projects, err := s.ListDeploymentProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 {
		t.Fatalf("projects = %+v", projects)
	}
	p := projects[0]
	if p.Name != "Legacy" || p.Description != "" || len(p.Resources) != 1 {
		t.Fatalf("project = %+v", p)
	}
	if p.Resources[0].Kind != "compose" || p.Resources[0].ServerID == nil || *p.Resources[0].ServerID != 1 {
		t.Fatalf("resource = %+v", p.Resources[0])
	}
	if fmt.Sprint(p.Resources[0].Configuration["compose_project"]) != "web" {
		t.Fatalf("config = %#v", p.Resources[0].Configuration)
	}
}
