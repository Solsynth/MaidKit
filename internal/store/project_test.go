package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"maidkit/internal/model"
)

func TestDeploymentProjectCRUD(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)
	clock := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	s.now = func() time.Time {
		clock = clock.Add(time.Second)
		return clock
	}

	if _, err := s.CreateDeploymentProject(ctx, "  ", "x"); err == nil {
		t.Fatal("empty project name should fail")
	}
	project, err := s.CreateDeploymentProject(ctx, "  Web stack  ", "  Public frontend  ")
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != "Web stack" || project.Description != "Public frontend" || project.ID == 0 {
		t.Fatalf("project = %+v", project)
	}
	if project.CreatedAt.IsZero() || !project.UpdatedAt.Equal(project.CreatedAt) {
		t.Fatalf("timestamps = %+v", project)
	}
	createdAt := project.UpdatedAt

	serverID := int64(3)
	resource, err := s.AddDeploymentResource(ctx, project.ID, model.DeploymentResource{
		Kind:     "compose",
		Name:     "  web  ",
		ServerID: &serverID,
		Configuration: map[string]any{
			"compose_project": "web",
			"directory":       "/srv/web",
			"runtime":         "docker",
			"scope":           "user",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resource.ID == 0 || resource.ProjectID != project.ID || resource.Name != "web" {
		t.Fatalf("resource = %+v", resource)
	}
	if resource.ServerID == nil || *resource.ServerID != 3 {
		t.Fatalf("resource server = %v", resource.ServerID)
	}
	if resource.Configuration["directory"] != "/srv/web" {
		t.Fatalf("resource config = %#v", resource.Configuration)
	}

	loaded, err := s.DeploymentProjectByID(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Resources) != 1 || loaded.Resources[0].ID != resource.ID {
		t.Fatalf("loaded resources = %+v", loaded.Resources)
	}
	if !loaded.UpdatedAt.After(createdAt) {
		t.Fatalf("add resource did not bump project: %v <= %v", loaded.UpdatedAt, createdAt)
	}
	beforeUpdate := loaded.UpdatedAt

	// Update resource bumps both resource and project timestamps.
	resource.Name = "web-front"
	resource.Configuration = map[string]any{"compose_project": "web", "directory": "/srv/front"}
	if err := s.UpdateDeploymentResource(ctx, resource); err != nil {
		t.Fatal(err)
	}
	loaded, _ = s.DeploymentProjectByID(ctx, project.ID)
	if loaded.Resources[0].Name != "web-front" || !loaded.UpdatedAt.After(beforeUpdate) {
		t.Fatalf("after update = %+v", loaded)
	}
	beforeDeleteResource := loaded.UpdatedAt

	if err := s.UpdateDeploymentProject(ctx, project.ID, "Platform", ""); err != nil {
		t.Fatal(err)
	}
	loaded, _ = s.DeploymentProjectByID(ctx, project.ID)
	if loaded.Name != "Platform" || loaded.Description != "" {
		t.Fatalf("updated project = %+v", loaded)
	}
	if err := s.UpdateDeploymentProject(ctx, project.ID+100, "missing", ""); err != ErrNotFound {
		t.Fatalf("update missing err = %v", err)
	}

	if err := s.UpdateDeploymentResource(ctx, model.DeploymentResource{ID: 999, Name: "missing"}); err != ErrNotFound {
		t.Fatalf("update missing resource err = %v", err)
	}
	if _, err := s.AddDeploymentResource(ctx, 999, model.DeploymentResource{Name: "x"}); err != ErrNotFound {
		t.Fatalf("add to missing project err = %v", err)
	}

	// Delete resource bumps project timestamp.
	if err := s.DeleteDeploymentResource(ctx, resource.ID); err != nil {
		t.Fatal(err)
	}
	loaded, _ = s.DeploymentProjectByID(ctx, project.ID)
	if len(loaded.Resources) != 0 || !loaded.UpdatedAt.After(beforeDeleteResource) {
		t.Fatalf("after delete resource = %+v", loaded)
	}
	if err := s.DeleteDeploymentResource(ctx, resource.ID); err != ErrNotFound {
		t.Fatalf("delete missing resource err = %v", err)
	}

	// Delete project removes its resources.
	second, err := s.AddDeploymentResource(ctx, project.ID, model.DeploymentResource{
		Kind: "container", Name: "api", Configuration: map[string]any{"container": "api"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDeploymentProject(ctx, project.ID); err != nil {
		t.Fatal(err)
	}
	projects, err := s.ListDeploymentProjects(ctx)
	if err != nil || len(projects) != 0 {
		t.Fatalf("projects after delete = %+v, %v", projects, err)
	}
	resources, err := s.ListDeploymentResources(ctx)
	if err != nil || len(resources) != 0 {
		t.Fatalf("resources after delete = %+v, %v", resources, err)
	}
	if second.ID == 0 {
		t.Fatal("second resource missing id")
	}
	if err := s.DeleteDeploymentProject(ctx, project.ID); err != ErrNotFound {
		t.Fatalf("delete missing project err = %v", err)
	}
}

func TestDeploymentCatalogTOMLRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)
	project, err := s.CreateDeploymentProject(ctx, "Web stack", "Public frontend")
	if err != nil {
		t.Fatal(err)
	}
	serverID := int64(3)
	if _, err := s.AddDeploymentResource(ctx, project.ID, model.DeploymentResource{
		Kind:     "compose",
		Name:     "web",
		ServerID: &serverID,
		Configuration: map[string]any{
			"compose_project": "web",
			"directory":       "/srv/web",
			"runtime":         "docker",
			"scope":           "user",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddDeploymentResource(ctx, project.ID, model.DeploymentResource{
		Kind: "serverFolder", Name: "uploads", Configuration: map[string]any{"path": "/srv/uploads"},
	}); err != nil {
		t.Fatal(err)
	}
	empty, err := s.CreateDeploymentProject(ctx, "Empty", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = empty

	exported, err := s.ExportDeploymentCatalogTOML(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := `# MaidKit deployment catalog
format_version = 1

[[projects]]
name = "Web stack"
description = "Public frontend"
[[projects.resources]]
kind = "compose"
name = "web"
server_id = 3
configuration_json = "{\"compose_project\":\"web\",\"directory\":\"/srv/web\",\"runtime\":\"docker\",\"scope\":\"user\"}"
[[projects.resources]]
kind = "serverFolder"
name = "uploads"
configuration_json = "{\"path\":\"/srv/uploads\"}"

[[projects]]
name = "Empty"
description = ""
`
	if exported != want {
		t.Fatalf("export mismatch:\n--- got ---\n%s\n--- want ---\n%s", exported, want)
	}

	// Importing into a fresh store reproduces the exported catalog.
	fresh, _ := newTestStore(t)
	count, err := fresh.ImportDeploymentCatalogTOML(ctx, exported)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("imported count = %d", count)
	}
	reExported, err := fresh.ExportDeploymentCatalogTOML(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reExported != exported {
		t.Fatalf("re-export mismatch:\n%s", reExported)
	}
	projects, err := fresh.ListDeploymentProjects(ctx)
	if err != nil || len(projects) != 2 {
		t.Fatalf("projects = %+v, %v", projects, err)
	}
	var web model.DeploymentProject
	for _, p := range projects {
		if p.Name == "Web stack" {
			web = p
		}
	}
	if len(web.Resources) != 2 || web.Resources[0].ServerID == nil || *web.Resources[0].ServerID != 3 {
		t.Fatalf("imported resources = %+v", web.Resources)
	}
	if web.Resources[0].Configuration["directory"] != "/srv/web" {
		t.Fatalf("imported config = %#v", web.Resources[0].Configuration)
	}

	// Importing retains existing catalog data and appends new projects.
	again, err := fresh.ImportDeploymentCatalogTOML(ctx, exported)
	if err != nil {
		t.Fatal(err)
	}
	if again != 2 {
		t.Fatalf("second import count = %d", again)
	}
	projects, _ = fresh.ListDeploymentProjects(ctx)
	if len(projects) != 4 {
		t.Fatalf("projects after append import = %d", len(projects))
	}
}

func TestDeploymentCatalogTOMLForwardCompatibilityAndErrors(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)
	source := `# MaidKit deployment catalog
format_version = 1

[[projects]]
name = "Future stack"
description = "From a newer app"

[[projects.resources]]
kind = "quantumCluster"
name = "q1"
server_id = 7
configuration_json = "{\"cluster\":{\"size\":3},\"owner\":\"ops\"}"

[[projects.resources]]
kind = "other"
name = "notes"
configuration_json = "{}"
`
	count, err := s.ImportDeploymentCatalogTOML(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("imported = %d", count)
	}
	projects, _ := s.ListDeploymentProjects(ctx)
	if len(projects) != 1 || len(projects[0].Resources) != 2 {
		t.Fatalf("projects = %+v", projects)
	}
	future := projects[0].Resources[0]
	if future.Kind != "quantumCluster" {
		t.Fatalf("unknown kind not preserved: %q", future.Kind)
	}
	if future.KindValue() != model.DeploymentResourceOther {
		t.Fatalf("unknown kind display = %q", future.KindValue())
	}
	if future.Configuration["owner"] != "ops" {
		t.Fatalf("future config = %#v", future.Configuration)
	}
	exported, err := s.ExportDeploymentCatalogTOML(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exported, `kind = "quantumCluster"`) {
		t.Fatalf("unknown kind lost on export:\n%s", exported)
	}
	if !strings.Contains(exported, `\"cluster\":{\"size\":3}`) {
		t.Fatalf("nested config lost on export:\n%s", exported)
	}

	for _, bad := range []string{
		"",
		"# nothing here\nformat_version = 1\n",
		"[[projects]]\nname = \"broken\"\ndescription = \"unterminated\n",
		"[[projects]]\nname = \"bad config\"\n[[projects.resources]]\nkind = \"compose\"\nname = \"web\"\nconfiguration_json = \"not json\"\n",
	} {
		if _, err := s.ImportDeploymentCatalogTOML(ctx, bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
	if projects, _ := s.ListDeploymentProjects(ctx); len(projects) != 1 {
		t.Fatalf("failed imports changed catalog: %+v", projects)
	}
}
