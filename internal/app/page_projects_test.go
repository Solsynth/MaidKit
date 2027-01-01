package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/ui"
)

func createTestServer(t *testing.T, application *App, name string) int64 {
	t.Helper()
	cred := model.NewPasswordCredential("pw")
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: name, Host: "10.0.0.7", Port: 22, Username: "root",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	return srv.ID
}

func TestProjectsPageCreateAddEditDelete(t *testing.T) {
	application, tt := unlockedApp(t)
	serverID := createTestServer(t, application, "prod-web")

	// Open Projects through Session actions.
	if err := tt.Click("Session actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Projects"); err != nil {
		t.Fatalf("session action Projects: %v", err)
	}
	tt.Frame()
	if !tt.HasText("No managed projects yet") {
		t.Fatalf("projects empty state missing: %q", tt.Texts())
	}

	// Create a project; it opens the detail view.
	if err := tt.Click("New project"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.projects.projectForm.Peek()
	if form == nil {
		t.Fatal("project form missing")
	}
	form.name.Set("Web stack")
	form.description.Set("Public frontend")
	tt.Frame()
	if err := tt.Click("Create"); err != nil {
		t.Fatalf("create project: %v", err)
	}
	tt.Frame()
	projects := application.projects.projects.Peek()
	if len(projects) != 1 || projects[0].Name != "Web stack" || projects[0].Description != "Public frontend" {
		t.Fatalf("projects = %+v", projects)
	}
	if application.projects.selected.Peek() != projects[0].ID {
		t.Fatalf("new project detail not selected: %d", application.projects.selected.Peek())
	}
	if !tt.HasText("No resources in Web stack") {
		t.Fatalf("project detail missing: %q", tt.Texts())
	}

	// Add a Compose resource.
	if err := tt.Click("Add resource"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rform := application.projects.resourceForm.Peek()
	if rform == nil {
		t.Fatal("resource form missing")
	}
	rform.kind.Set("compose")
	rform.serverID.Set(strconv.FormatInt(serverID, 10))
	rform.name.Set("web")
	rform.location.Set("web")
	rform.directory.Set("/srv/web")
	tt.Frame()
	if err := tt.Click("Add to project"); err != nil {
		t.Fatalf("add compose resource: %v", err)
	}
	tt.Frame()
	resources := application.projects.resources.Peek()
	if len(resources) != 1 {
		t.Fatalf("resources = %+v", resources)
	}
	res := resources[0]
	if res.Kind != "compose" || res.Name != "web" || res.ServerID == nil || *res.ServerID != serverID {
		t.Fatalf("compose resource = %+v", res)
	}
	if res.Configuration["compose_project"] != "web" || res.Configuration["directory"] != "/srv/web" ||
		res.Configuration["runtime"] != "docker" || res.Configuration["scope"] != "user" {
		t.Fatalf("compose config = %#v", res.Configuration)
	}
	if !tt.HasText("Compose · prod-web · project: web · /srv/web · docker") {
		t.Fatalf("resource row missing: %q", tt.Texts())
	}

	// Add a container resource; validation catches a missing location first.
	if err := tt.Click("Add resource"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rform = application.projects.resourceForm.Peek()
	rform.kind.Set("container")
	rform.serverID.Set(strconv.FormatInt(serverID, 10))
	rform.name.Set("api")
	tt.Frame()
	if err := tt.Click("Add to project"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if rform.errorMsg.Peek() == "" || !tt.HasText(rform.errorMsg.Peek()) {
		t.Fatalf("expected inline resource error, got %q", rform.errorMsg.Peek())
	}
	rform.location.Set("api")
	tt.Frame()
	if err := tt.Click("Add to project"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(application.projects.resources.Peek()) != 2 {
		t.Fatalf("resources after container = %+v", application.projects.resources.Peek())
	}

	// Add a generic "other" resource with JSON configuration.
	if err := tt.Click("Add resource"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rform = application.projects.resourceForm.Peek()
	rform.kind.Set("other")
	rform.name.Set("notes")
	rform.configJSON.Set(`{"adapter_id":"ops"}`)
	tt.Frame()
	if err := tt.Click("Add to project"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(application.projects.resources.Peek()) != 3 {
		t.Fatalf("resources after other = %+v", application.projects.resources.Peek())
	}

	// Edit the Compose resource.
	if err := tt.Click("Edit resource web"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rform = application.projects.resourceForm.Peek()
	if rform == nil || rform.name.Peek() != "web" || rform.directory.Peek() != "/srv/web" ||
		rform.location.Peek() != "web" {
		t.Fatalf("edit resource form = %+v", rform)
	}
	rform.name.Set("web-front")
	rform.directory.Set("/srv/front")
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save resource edit: %v", err)
	}
	tt.Frame()
	if !tt.HasText("web-front") {
		t.Fatalf("edited resource missing: %q", tt.Texts())
	}
	var compose model.DeploymentResource
	for _, r := range application.projects.resources.Peek() {
		if r.Name == "web-front" {
			compose = r
		}
	}
	if compose.ID == 0 || compose.Configuration["directory"] != "/srv/front" {
		t.Fatalf("edited resource = %+v", compose)
	}

	// Edit the project name.
	if err := tt.Click("Edit project"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form = application.projects.projectForm.Peek()
	if form == nil || form.name.Peek() != "Web stack" {
		t.Fatalf("edit project form = %+v", form)
	}
	form.name.Set("Platform")
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save project edit: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Platform") {
		t.Fatalf("edited project title missing: %q", tt.Texts())
	}

	// Back to the catalog card list.
	if err := tt.Click("Back to projects"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Platform") || !tt.HasText("3 resources") {
		t.Fatalf("project card missing: %q", tt.Texts())
	}

	// Reopen the card and delete a resource.
	if err := tt.Click("Platform"); err != nil {
		t.Fatalf("open project card: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Delete resource api"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Remove from project"); err != nil {
		t.Fatalf("confirm remove resource: %v", err)
	}
	tt.Frame()
	if len(application.projects.resources.Peek()) != 2 {
		t.Fatalf("resources after delete = %+v", application.projects.resources.Peek())
	}
	if tt.HasExactText("api") {
		t.Fatalf("deleted resource still shown: %q", tt.Texts())
	}

	// Delete the project; resources are removed with it.
	if err := tt.Click("Delete project"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Delete project"); err != nil {
		t.Fatalf("confirm delete project: %v", err)
	}
	tt.Frame()
	if len(application.projects.projects.Peek()) != 0 || len(application.projects.resources.Peek()) != 0 {
		t.Fatalf("project not deleted: %+v %+v", application.projects.projects.Peek(), application.projects.resources.Peek())
	}
	if !tt.HasText("No managed projects yet") {
		t.Fatalf("empty state after delete missing: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func seedProject(t *testing.T, application *App, name, description string, resources []model.DeploymentResource) model.DeploymentProject {
	t.Helper()
	project, err := application.store.CreateDeploymentProject(application.ctx, name, description)
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range resources {
		if _, err := application.store.AddDeploymentResource(application.ctx, project.ID, resource); err != nil {
			t.Fatal(err)
		}
	}
	application.refreshProjects()
	return project
}

func TestProjectsCatalogImportExport(t *testing.T) {
	application, tt := unlockedApp(t)
	serverID := createTestServer(t, application, "prod-web")
	seedProject(t, application, "Alpha", "Public frontend", []model.DeploymentResource{
		{
			Kind: "compose", Name: "web", ServerID: &serverID,
			Configuration: map[string]any{
				"compose_project": "web", "directory": "/srv/web",
				"runtime": "docker", "scope": "user",
			},
		},
	})
	application.openProjects()
	tt.Frame()
	if !tt.HasText("Alpha") {
		t.Fatalf("seeded project missing: %q", tt.Texts())
	}

	// Export dialog shows the TOML source.
	if err := tt.Click("Export TOML"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	exported := application.projects.exportText.Peek()
	if !strings.Contains(exported, "# MaidKit deployment catalog") ||
		!strings.Contains(exported, `name = "Alpha"`) ||
		!strings.Contains(exported, `kind = "compose"`) {
		t.Fatalf("exported catalog = %q", exported)
	}
	if !tt.HasText("Export TOML catalog") {
		t.Fatalf("export dialog not rendered")
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatalf("close export dialog: %v", err)
	}
	tt.Frame()

	// Invalid catalog stays in the dialog and reports the error.
	if err := tt.Click("Import TOML"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	application.projects.importText.Set("[[projects]]\nname = \"broken\"\ndescription = \"unterminated\n")
	tt.Frame()
	if err := tt.Click("Import catalog"); err != nil {
		t.Fatalf("submit invalid import: %v", err)
	}
	tt.Frame()
	if application.projects.importError.Peek() == "" {
		t.Fatal("invalid TOML did not set an error")
	}
	if !application.projects.importOpen.Peek() || !tt.HasText(application.projects.importError.Peek()) {
		t.Fatalf("import error not shown: %q", application.projects.importError.Peek())
	}
	if len(application.projects.projects.Peek()) != 1 {
		t.Fatalf("invalid import changed catalog: %+v", application.projects.projects.Peek())
	}

	// Import a valid catalog containing an unknown future kind.
	valid := `# MaidKit deployment catalog
format_version = 1

[[projects]]
name = "Gamma"
description = "From TOML"

[[projects.resources]]
kind = "quantumCluster"
name = "q1"
server_id = 9
configuration_json = "{\"owner\":\"ops\"}"
`
	application.projects.importText.Set(valid)
	tt.Frame()
	if err := tt.Click("Import catalog"); err != nil {
		t.Fatalf("submit valid import: %v", err)
	}
	tt.Frame()
	if application.projects.importOpen.Peek() {
		t.Fatal("import dialog stayed open after success")
	}
	projects := application.projects.projects.Peek()
	if len(projects) != 2 {
		t.Fatalf("projects after import = %+v", projects)
	}
	foundGamma := false
	for _, project := range projects {
		if project.Name != "Gamma" {
			continue
		}
		foundGamma = true
		if len(project.Resources) != 1 || project.Resources[0].Kind != "quantumCluster" {
			t.Fatalf("imported gamma = %+v", project)
		}
	}
	if !foundGamma || !tt.HasText("Gamma") {
		t.Fatalf("imported project not shown: %q", tt.Texts())
	}
	// Existing catalog retained and the imported project appears in export.
	if err := tt.Click("Export TOML"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	again := application.projects.exportText.Peek()
	if !strings.Contains(again, `name = "Alpha"`) || !strings.Contains(again, `kind = "quantumCluster"`) {
		t.Fatalf("second export = %q", again)
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	noUntracked(t, tt)
}

func TestProjectsSortingAndFilteringUI(t *testing.T) {
	application, tt := unlockedApp(t)
	serverID := createTestServer(t, application, "prod-web")
	seedProject(t, application, "Alpha", "Public frontend", []model.DeploymentResource{
		{Kind: "compose", Name: "frontend-compose", ServerID: &serverID, Configuration: map[string]any{
			"compose_project": "web", "directory": "/srv/web", "runtime": "docker", "scope": "user",
		}},
		{Kind: "container", Name: "api-container", ServerID: &serverID, Configuration: map[string]any{"container": "api"}},
		{Kind: "serverFolder", Name: "uploads-folder", ServerID: &serverID, Configuration: map[string]any{"path": "/srv/uploads"}},
	})
	seedProject(t, application, "Beta", "Background jobs", []model.DeploymentResource{
		{Kind: "systemdService", Name: "worker", Configuration: map[string]any{"unit": "worker.service"}},
		{Kind: "systemdService", Name: "scheduler", Configuration: map[string]any{"unit": "scheduler.service"}},
		{Kind: "systemdService", Name: "timer", Configuration: map[string]any{"unit": "timer.service"}},
		{Kind: "systemdService", Name: "cron", Configuration: map[string]any{"unit": "cron.service"}},
	})
	seedProject(t, application, "Gamma", "Empty collection", nil)
	application.openProjects()
	tt.Frame()

	// Name ascending.
	application.projects.sortBy.Set(projectSortNameAsc)
	tt.Frame()
	if !(elementBefore(t, tt, "Alpha", "Beta") && elementBefore(t, tt, "Beta", "Gamma")) {
		t.Fatalf("name asc order wrong")
	}
	// Name descending.
	application.projects.sortBy.Set(projectSortNameDesc)
	tt.Frame()
	if !(elementBefore(t, tt, "Gamma", "Beta") && elementBefore(t, tt, "Beta", "Alpha")) {
		t.Fatalf("name desc order wrong")
	}
	// Most resources: Beta (4) before Alpha (3) before Gamma (0).
	application.projects.sortBy.Set(projectSortResourceAsc)
	tt.Frame()
	if !(elementBefore(t, tt, "Beta", "Alpha") && elementBefore(t, tt, "Alpha", "Gamma")) {
		t.Fatalf("resource sort order wrong")
	}

	// Text search matches project description, project name, and resource names.
	application.projects.query.Set("background")
	tt.Frame()
	if !tt.HasText("Beta") || hasLabel(tt, "Alpha") || hasLabel(tt, "Gamma") {
		t.Fatalf("description search wrong: %q", tt.Texts())
	}
	application.projects.query.Set("scheduler")
	tt.Frame()
	if !tt.HasText("Beta") || hasLabel(tt, "Alpha") {
		t.Fatalf("resource search wrong: %q", tt.Texts())
	}
	application.projects.query.Set("alph")
	tt.Frame()
	if !tt.HasText("Alpha") || hasLabel(tt, "Beta") {
		t.Fatalf("name search wrong: %q", tt.Texts())
	}

	// Kind filter.
	application.projects.query.Set("")
	application.projects.kindFilter.Set("compose")
	tt.Frame()
	if !tt.HasText("Alpha") || hasLabel(tt, "Beta") || hasLabel(tt, "Gamma") {
		t.Fatalf("kind filter wrong: %q", tt.Texts())
	}
	// No match shows the clear-filters action.
	application.projects.query.Set("nothing-matches")
	tt.Frame()
	if !tt.HasText("No projects match") {
		t.Fatalf("no match state missing: %q", tt.Texts())
	}
	if err := tt.Click("Clear filters"); err != nil {
		t.Fatalf("clear filters: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Alpha") || !tt.HasText("Beta") || !tt.HasText("Gamma") {
		t.Fatalf("filters not cleared: %q", tt.Texts())
	}

	// Open Alpha and exercise detail filtering.
	if err := tt.Click("Alpha"); err != nil {
		t.Fatalf("open Alpha: %v", err)
	}
	tt.Frame()
	if !tt.HasText("frontend-compose") || !tt.HasText("api-container") || !tt.HasText("uploads-folder") {
		t.Fatalf("detail resources missing: %q", tt.Texts())
	}
	// Resources are grouped by kind order: serverFolder, container, compose.
	if !(elementBefore(t, tt, "uploads-folder", "api-container") &&
		elementBefore(t, tt, "api-container", "frontend-compose")) {
		t.Fatalf("resource kind ordering wrong")
	}
	application.projects.detailQuery.Set("api")
	tt.Frame()
	if !tt.HasText("api-container") || hasLabel(tt, "frontend-compose") || hasLabel(tt, "uploads-folder") {
		t.Fatalf("detail search wrong: %q", tt.Texts())
	}
	application.projects.detailQuery.Set("")
	application.projects.detailKind.Set("compose")
	tt.Frame()
	if !tt.HasText("frontend-compose") || hasLabel(tt, "api-container") {
		t.Fatalf("detail kind filter wrong: %q", tt.Texts())
	}
	if !tt.HasText("1 of 3") {
		t.Fatalf("detail filtered count missing: %q", tt.Texts())
	}
	application.projects.detailQuery.Set("nothing-matches")
	tt.Frame()
	if !tt.HasText("No resources match the current filters.") {
		t.Fatalf("detail no-match missing: %q", tt.Texts())
	}
	if err := tt.Click("Clear resource filters"); err != nil {
		t.Fatalf("clear resource filters: %v", err)
	}
	tt.Frame()
	if !tt.HasText("frontend-compose") || !tt.HasText("api-container") || !tt.HasText("uploads-folder") {
		t.Fatalf("detail filters not cleared: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func elementBefore(t *testing.T, tt *ui.Tester, first, second string) bool {
	t.Helper()
	a, ok := tt.Find(first)
	if !ok {
		t.Fatalf("element %q not found: %q", first, tt.Texts())
	}
	b, ok := tt.Find(second)
	if !ok {
		t.Fatalf("element %q not found: %q", second, tt.Texts())
	}
	if a.Y+2 < b.Y {
		return true
	}
	if b.Y+2 < a.Y {
		return false
	}
	return a.X < b.X
}

func hasLabel(tt *ui.Tester, label string) bool {
	_, ok := tt.Find(label)
	return ok
}

func TestProjectFilterSortHelpers(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	projects := []model.DeploymentProject{
		{ID: 1, Name: "Beta", Description: "second", UpdatedAt: base.Add(2 * time.Hour)},
		{ID: 2, Name: "alpha", Description: "first", UpdatedAt: base.Add(3 * time.Hour)},
		{ID: 3, Name: "Gamma", Description: "third", UpdatedAt: base.Add(time.Hour)},
	}
	resources := []model.DeploymentResource{
		{ID: 1, ProjectID: 1, Kind: "container", Name: "api"},
		{ID: 2, ProjectID: 1, Kind: "compose", Name: "web"},
		{ID: 3, ProjectID: 2, Kind: "other", Name: "notes"},
	}
	names := func(items []model.DeploymentProject) string {
		var out []string
		for _, p := range items {
			out = append(out, p.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(filterSortProjects(projects, resources, "", "", projectSortUpdatedDesc)); got != "alpha,Beta,Gamma" {
		t.Fatalf("updated desc = %s", got)
	}
	if got := names(filterSortProjects(projects, resources, "", "", projectSortUpdatedAsc)); got != "Gamma,Beta,alpha" {
		t.Fatalf("updated asc = %s", got)
	}
	if got := names(filterSortProjects(projects, resources, "", "", projectSortNameAsc)); got != "alpha,Beta,Gamma" {
		t.Fatalf("name asc = %s", got)
	}
	if got := names(filterSortProjects(projects, resources, "", "", projectSortNameDesc)); got != "Gamma,Beta,alpha" {
		t.Fatalf("name desc = %s", got)
	}
	if got := names(filterSortProjects(projects, resources, "", "", projectSortResourceAsc)); got != "Beta,alpha,Gamma" {
		t.Fatalf("resource desc = %s", got)
	}
	if got := names(filterSortProjects(projects, resources, "web", "", projectSortNameAsc)); got != "Beta" {
		t.Fatalf("resource name search = %s", got)
	}
	if got := names(filterSortProjects(projects, resources, "", "other", projectSortNameAsc)); got != "alpha" {
		t.Fatalf("kind filter = %s", got)
	}
	if got := names(filterSortProjects(projects, resources, "third", "", projectSortNameAsc)); got != "Gamma" {
		t.Fatalf("description search = %s", got)
	}
}
