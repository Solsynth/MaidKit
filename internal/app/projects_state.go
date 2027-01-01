package app

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// Project sort modes, matching Flutter's _ProjectSort.
const (
	projectSortUpdatedDesc = "updated_desc"
	projectSortUpdatedAsc  = "updated_asc"
	projectSortNameAsc     = "name_asc"
	projectSortNameDesc    = "name_desc"
	projectSortResourceAsc = "resource_desc"
)

func projectSortOptions() []string {
	return []string{
		projectSortUpdatedDesc,
		projectSortUpdatedAsc,
		projectSortNameAsc,
		projectSortNameDesc,
		projectSortResourceAsc,
	}
}

func projectSortLabel(mode string) string {
	switch mode {
	case projectSortUpdatedAsc:
		return "Least recently updated"
	case projectSortNameAsc:
		return "Name A–Z"
	case projectSortNameDesc:
		return "Name Z–A"
	case projectSortResourceAsc:
		return "Most resources"
	default:
		return "Recently updated"
	}
}

func deploymentKindOptions() []string {
	out := make([]string, 0, len(model.DeploymentResourceKinds))
	for _, kind := range model.DeploymentResourceKinds {
		out = append(out, string(kind))
	}
	return out
}

func deploymentKindLabel(raw string) string {
	return model.DeploymentResourceKindFromID(raw).Label()
}

// projectsState holds the Deployment Projects workspace's signals and forms.
type projectsState struct {
	projects  *ui.Signal[[]model.DeploymentProject]
	resources *ui.Signal[[]model.DeploymentResource]

	query       *ui.Signal[string]
	kindFilter  *ui.Signal[string]
	sortBy      *ui.Signal[string]
	selected    *ui.Signal[int64]
	detailQuery *ui.Signal[string]
	detailKind  *ui.Signal[string]

	projectFormOpen  *ui.Signal[bool]
	projectForm      *ui.Signal[*projectForm]
	resourceFormOpen *ui.Signal[bool]
	resourceForm     *ui.Signal[*resourceForm]

	importOpen  *ui.Signal[bool]
	importText  *ui.Signal[string]
	importError *ui.Signal[string]
	exportOpen  *ui.Signal[bool]
	exportText  *ui.Signal[string]
}

func newProjectsState() *projectsState {
	return &projectsState{
		projects:  ui.NewSignalFunc[[]model.DeploymentProject](nil, nil),
		resources: ui.NewSignalFunc[[]model.DeploymentResource](nil, nil),

		query:       ui.NewSignal(""),
		kindFilter:  ui.NewSignal(""),
		sortBy:      ui.NewSignal(projectSortUpdatedDesc),
		selected:    ui.NewSignal(int64(0)),
		detailQuery: ui.NewSignal(""),
		detailKind:  ui.NewSignal(""),

		projectFormOpen:  ui.NewSignal(false),
		projectForm:      ui.NewSignal[*projectForm](nil),
		resourceFormOpen: ui.NewSignal(false),
		resourceForm:     ui.NewSignal[*resourceForm](nil),

		importOpen:  ui.NewSignal(false),
		importText:  ui.NewSignal(""),
		importError: ui.NewSignal(""),
		exportOpen:  ui.NewSignal(false),
		exportText:  ui.NewSignal(""),
	}
}

func (st *projectsState) reset() {
	st.projects.Set(nil)
	st.resources.Set(nil)
	st.query.Set("")
	st.kindFilter.Set("")
	st.sortBy.Set(projectSortUpdatedDesc)
	st.selected.Set(0)
	st.detailQuery.Set("")
	st.detailKind.Set("")
	st.projectFormOpen.Set(false)
	st.projectForm.Set(nil)
	st.resourceFormOpen.Set(false)
	st.resourceForm.Set(nil)
	st.importOpen.Set(false)
	st.importText.Set("")
	st.importError.Set("")
	st.exportOpen.Set(false)
	st.exportText.Set("")
}

// projectForm holds the editable fields of the project dialog.
type projectForm struct {
	id          int64
	name        *ui.Signal[string]
	description *ui.Signal[string]
	errorMsg    *ui.Signal[string]
}

func newProjectForm(project *model.DeploymentProject) *projectForm {
	form := &projectForm{
		name:        ui.NewSignal(""),
		description: ui.NewSignal(""),
		errorMsg:    ui.NewSignal(""),
	}
	if project != nil {
		form.id = project.ID
		form.name.Set(project.Name)
		form.description.Set(project.Description)
	}
	return form
}

// resourceForm holds the editable fields of the resource dialog.
type resourceForm struct {
	id         int64
	projectID  int64
	kind       *ui.Signal[string]
	serverID   *ui.Signal[string]
	name       *ui.Signal[string]
	location   *ui.Signal[string]
	directory  *ui.Signal[string]
	runtime    *ui.Signal[string]
	scope      *ui.Signal[string]
	configJSON *ui.Signal[string]
	errorMsg   *ui.Signal[string]
}

func configText(value any) string {
	if value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

func newResourceForm(projectID int64, resource *model.DeploymentResource) *resourceForm {
	form := &resourceForm{
		projectID:  projectID,
		kind:       ui.NewSignal(string(model.DeploymentResourceCompose)),
		serverID:   ui.NewSignal(""),
		name:       ui.NewSignal(""),
		location:   ui.NewSignal(""),
		directory:  ui.NewSignal(""),
		runtime:    ui.NewSignal("docker"),
		scope:      ui.NewSignal("user"),
		configJSON: ui.NewSignal("{}"),
		errorMsg:   ui.NewSignal(""),
	}
	if resource == nil {
		return form
	}
	form.id = resource.ID
	form.projectID = resource.ProjectID
	kind := resource.KindValue()
	form.kind.Set(string(kind))
	form.name.Set(resource.Name)
	if resource.ServerID != nil {
		form.serverID.Set(strconv.FormatInt(*resource.ServerID, 10))
	}
	config := resource.Configuration
	switch kind {
	case model.DeploymentResourceCompose:
		form.location.Set(configText(config["compose_project"]))
		form.directory.Set(configText(config["directory"]))
		if runtime := configText(config["runtime"]); runtime != "" {
			form.runtime.Set(runtime)
		}
		if scope := configText(config["scope"]); scope != "" {
			form.scope.Set(scope)
		}
	case model.DeploymentResourceContainer:
		form.location.Set(configText(config["container"]))
	case model.DeploymentResourceServerFolder:
		form.location.Set(configText(config["path"]))
	case model.DeploymentResourceFirewallRule:
		form.location.Set(configText(config["rule"]))
	case model.DeploymentResourceSystemdService:
		unit := configText(config["unit"])
		if unit == "" {
			unit = configText(config["service_unit"])
		}
		form.location.Set(unit)
	case model.DeploymentResourceServer:
		if form.serverID.Peek() == "" {
			if id := configText(config["server_id"]); id != "" {
				form.serverID.Set(id)
			}
		}
	default:
		if len(config) > 0 {
			form.configJSON.Set(model.EncodeDeploymentConfig(config))
		}
	}
	return form
}

// --- app wiring ---

func (a *App) openProjects() {
	a.openAuxPage("projects")
	a.refreshProjects()
}

// refreshProjects reloads the catalog from the vault store.
func (a *App) refreshProjects() {
	st := a.projects
	if st == nil || a.store == nil {
		return
	}
	projects, err := a.store.ListDeploymentProjects(a.ctx)
	if err != nil {
		a.notify(iui.ToneDanger, "Could not load projects: "+err.Error())
		return
	}
	resources, err := a.store.ListDeploymentResources(a.ctx)
	if err != nil {
		a.notify(iui.ToneDanger, "Could not load projects: "+err.Error())
		return
	}
	st.projects.Set(projects)
	st.resources.Set(resources)
	if selected := st.selected.Peek(); selected != 0 {
		found := false
		for _, project := range projects {
			if project.ID == selected {
				found = true
				break
			}
		}
		if !found {
			st.selected.Set(0)
		}
	}
}

// --- project actions ---

func (a *App) openProjectEditor(project *model.DeploymentProject) {
	st := a.projects
	st.projectForm.Set(newProjectForm(project))
	st.projectFormOpen.Set(true)
}

func (a *App) closeProjectForm() {
	a.projects.projectFormOpen.Set(false)
	a.projects.projectForm.Set(nil)
}

func (a *App) saveProjectForm() {
	st := a.projects
	form := st.projectForm.Peek()
	if form == nil {
		return
	}
	form.errorMsg.Set("")
	name := strings.TrimSpace(form.name.Peek())
	if name == "" {
		form.errorMsg.Set("A project needs a name.")
		return
	}
	description := strings.TrimSpace(form.description.Peek())
	var saved model.DeploymentProject
	var err error
	if form.id == 0 {
		saved, err = a.store.CreateDeploymentProject(a.ctx, name, description)
	} else {
		err = a.store.UpdateDeploymentProject(a.ctx, form.id, name, description)
		if err == nil {
			saved, err = a.store.DeploymentProjectByID(a.ctx, form.id)
		}
	}
	if err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	a.closeProjectForm()
	a.refreshProjects()
	if form.id == 0 {
		st.detailQuery.Set("")
		st.detailKind.Set("")
		st.selected.Set(saved.ID)
		a.notify(iui.ToneSuccess, "Created project \""+saved.Name+"\"")
		return
	}
	a.notify(iui.ToneSuccess, "Saved project \""+saved.Name+"\"")
}

func (a *App) deleteDeploymentProject(project model.DeploymentProject) {
	target := project
	resources := deploymentResourcesFor(a.projects.resources.Peek(), target.ID)
	body := fmt.Sprintf("Delete \"%s\"? This cannot be undone.", target.Name)
	if len(resources) > 0 {
		plural := "s"
		if len(resources) == 1 {
			plural = ""
		}
		body = fmt.Sprintf("Delete \"%s\" and its %d resource%s? This cannot be undone.",
			target.Name, len(resources), plural)
	}
	a.openConfirm("Delete project?", body, "Delete project", iui.ToneDanger, func() {
		if err := a.store.DeleteDeploymentProject(a.ctx, target.ID); err != nil {
			a.notify(iui.ToneDanger, friendlyError(err))
			return
		}
		a.confirmOpen.Set(false)
		if a.projects.selected.Peek() == target.ID {
			a.projects.selected.Set(0)
		}
		a.refreshProjects()
		a.notify(iui.ToneSuccess, "Deleted project \""+target.Name+"\"")
	})
}

// --- resource actions ---

func (a *App) openResourceEditor(projectID int64, resource *model.DeploymentResource) {
	st := a.projects
	st.resourceForm.Set(newResourceForm(projectID, resource))
	st.resourceFormOpen.Set(true)
}

func (a *App) closeResourceForm() {
	a.projects.resourceFormOpen.Set(false)
	a.projects.resourceForm.Set(nil)
}

func (a *App) saveResourceForm() {
	st := a.projects
	form := st.resourceForm.Peek()
	if form == nil {
		return
	}
	form.errorMsg.Set("")
	name := strings.TrimSpace(form.name.Peek())
	if name == "" {
		form.errorMsg.Set("A resource needs a display name.")
		return
	}
	kind := form.kind.Peek()
	var serverID *int64
	if raw := strings.TrimSpace(form.serverID.Peek()); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
			serverID = &id
		}
	}
	requireServer := func() bool {
		if serverID == nil {
			form.errorMsg.Set("Select a server for this resource.")
			return false
		}
		return true
	}
	location := strings.TrimSpace(form.location.Peek())
	configuration := map[string]any{}
	switch kind {
	case string(model.DeploymentResourceCompose):
		if !requireServer() {
			return
		}
		directory := strings.TrimSpace(form.directory.Peek())
		if location == "" {
			form.errorMsg.Set("Enter the Compose project name.")
			return
		}
		if directory == "" {
			form.errorMsg.Set("Compose resources need a remote project directory.")
			return
		}
		runtime := strings.TrimSpace(form.runtime.Peek())
		if runtime == "" {
			runtime = "docker"
		}
		scope := strings.TrimSpace(form.scope.Peek())
		if scope == "" {
			scope = "user"
		}
		configuration = map[string]any{
			"compose_project": location,
			"directory":       directory,
			"runtime":         runtime,
			"scope":           scope,
		}
	case string(model.DeploymentResourceContainer):
		if !requireServer() {
			return
		}
		if location == "" {
			form.errorMsg.Set("Enter the container name or ID.")
			return
		}
		configuration = map[string]any{"container": location}
	case string(model.DeploymentResourceServerFolder):
		if !requireServer() {
			return
		}
		if location == "" {
			form.errorMsg.Set("Enter the folder path.")
			return
		}
		configuration = map[string]any{"path": location}
	case string(model.DeploymentResourceFirewallRule):
		if !requireServer() {
			return
		}
		if location == "" {
			form.errorMsg.Set("Enter a firewall rule, port, or service.")
			return
		}
		configuration = map[string]any{"rule": location}
	case string(model.DeploymentResourceSystemdService):
		if !requireServer() {
			return
		}
		if location == "" {
			form.errorMsg.Set("Enter the systemd unit name.")
			return
		}
		configuration = map[string]any{"unit": location}
	case string(model.DeploymentResourceServer):
		if !requireServer() {
			return
		}
		configuration = map[string]any{"server_id": *serverID}
	default:
		raw := strings.TrimSpace(form.configJSON.Peek())
		if raw != "" {
			var parsed any
			if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
				form.errorMsg.Set("Configuration must be valid JSON.")
				return
			}
			asMap, ok := parsed.(map[string]any)
			if !ok {
				form.errorMsg.Set("Configuration must be a JSON object.")
				return
			}
			configuration = asMap
		}
	}
	resource := model.DeploymentResource{
		ID:            form.id,
		ProjectID:     form.projectID,
		Kind:          kind,
		Name:          name,
		ServerID:      serverID,
		Configuration: configuration,
	}
	var err error
	added := form.id == 0
	if added {
		_, err = a.store.AddDeploymentResource(a.ctx, form.projectID, resource)
	} else {
		err = a.store.UpdateDeploymentResource(a.ctx, resource)
	}
	if err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	a.closeResourceForm()
	a.refreshProjects()
	if added {
		a.notify(iui.ToneSuccess, "\""+name+"\" added to the project")
		return
	}
	a.notify(iui.ToneSuccess, "Saved resource \""+name+"\"")
}

func (a *App) deleteDeploymentResource(resource model.DeploymentResource) {
	target := resource
	body := fmt.Sprintf("Remove \"%s\" from this project? Remote infrastructure is not deleted.", target.Name)
	a.openConfirm("Remove resource?", body, "Remove from project", iui.ToneDanger, func() {
		if err := a.store.DeleteDeploymentResource(a.ctx, target.ID); err != nil {
			a.notify(iui.ToneDanger, friendlyError(err))
			return
		}
		a.confirmOpen.Set(false)
		a.refreshProjects()
		a.notify(iui.ToneSuccess, "Removed \""+target.Name+"\"")
	})
}

// --- catalog import/export ---

func (a *App) openImportCatalogDialog() {
	st := a.projects
	st.importText.Set("")
	st.importError.Set("")
	st.importOpen.Set(true)
}

func (a *App) closeImportCatalogDialog() {
	a.projects.importOpen.Set(false)
	a.projects.importError.Set("")
}

func (a *App) submitImportCatalog() {
	st := a.projects
	errMsg := ""
	if st.importError != nil {
		// Clear any previous error before attempting the import.
		st.importError.Set("")
	}
	count, err := a.store.ImportDeploymentCatalogTOML(a.ctx, st.importText.Peek())
	if err != nil {
		errMsg = friendlyError(err)
		st.importError.Set(errMsg)
		return
	}
	a.closeImportCatalogDialog()
	a.refreshProjects()
	if count == 1 {
		a.notify(iui.ToneSuccess, "Imported 1 project.")
	} else {
		a.notify(iui.ToneSuccess, fmt.Sprintf("Imported %d projects.", count))
	}
}

func (a *App) openExportCatalogDialog() {
	st := a.projects
	source, err := a.store.ExportDeploymentCatalogTOML(a.ctx)
	if err != nil {
		a.notify(iui.ToneDanger, "Could not export catalog: "+err.Error())
		return
	}
	st.exportText.Set(source)
	st.exportOpen.Set(true)
}

func (a *App) closeExportCatalogDialog() {
	a.projects.exportOpen.Set(false)
}

// --- filtering and ordering ---

func deploymentResourcesFor(resources []model.DeploymentResource, projectID int64) []model.DeploymentResource {
	out := make([]model.DeploymentResource, 0)
	for _, resource := range resources {
		if resource.ProjectID == projectID {
			out = append(out, resource)
		}
	}
	return out
}

func projectKindCounts(resources []model.DeploymentResource) map[model.DeploymentResourceKind]int {
	counts := map[model.DeploymentResourceKind]int{}
	for _, resource := range resources {
		kind := resource.KindValue()
		counts[kind]++
	}
	return counts
}

// orderedKinds sorts present resource kinds by count descending, ties in the
// canonical enum order.
func orderedKinds(counts map[model.DeploymentResourceKind]int) []model.DeploymentResourceKind {
	out := make([]model.DeploymentResourceKind, 0, len(counts))
	for _, kind := range model.DeploymentResourceKinds {
		if counts[kind] > 0 {
			out = append(out, kind)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return counts[out[i]] > counts[out[j]]
	})
	return out
}

func matchingProject(project model.DeploymentProject, resources []model.DeploymentResource, query, kindFilter string) bool {
	projectResources := deploymentResourcesFor(resources, project.ID)
	if kindFilter != "" {
		hasKind := false
		for _, resource := range projectResources {
			if string(resource.KindValue()) == kindFilter {
				hasKind = true
				break
			}
		}
		if !hasKind {
			return false
		}
	}
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(project.Name), query) {
		return true
	}
	if strings.Contains(strings.ToLower(project.Description), query) {
		return true
	}
	for _, resource := range projectResources {
		if strings.Contains(strings.ToLower(resource.Name), query) ||
			strings.Contains(resource.Kind, query) {
			return true
		}
	}
	return false
}

func filterSortProjects(projects []model.DeploymentProject, resources []model.DeploymentResource, query, kindFilter, sortBy string) []model.DeploymentProject {
	query = strings.ToLower(strings.TrimSpace(query))
	out := make([]model.DeploymentProject, 0, len(projects))
	for _, project := range projects {
		if matchingProject(project, resources, query, kindFilter) {
			out = append(out, project)
		}
	}
	countFor := func(id int64) int {
		n := 0
		for _, resource := range resources {
			if resource.ProjectID == id {
				n++
			}
		}
		return n
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch sortBy {
		case projectSortNameAsc:
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		case projectSortNameDesc:
			return strings.ToLower(a.Name) > strings.ToLower(b.Name)
		case projectSortUpdatedAsc:
			return a.UpdatedAt.Before(b.UpdatedAt)
		case projectSortResourceAsc:
			return countFor(a.ID) > countFor(b.ID)
		default:
			return a.UpdatedAt.After(b.UpdatedAt)
		}
	})
	return out
}

func matchingResource(resource model.DeploymentResource, query, kindFilter string) bool {
	if kindFilter != "" && string(resource.KindValue()) != kindFilter {
		return false
	}
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(resource.Name), query) {
		return true
	}
	if strings.Contains(strings.ToLower(resource.Kind), query) {
		return true
	}
	config := strings.ToLower(model.EncodeDeploymentConfig(resource.Configuration))
	return strings.Contains(config, query)
}

// filterProjectResources filters a project's resources and orders them by
// canonical kind, then by name inside each kind (Flutter's grouped waterfall).
func filterProjectResources(resources []model.DeploymentResource, query, kindFilter string) []model.DeploymentResource {
	query = strings.ToLower(strings.TrimSpace(query))
	filtered := make([]model.DeploymentResource, 0, len(resources))
	for _, resource := range resources {
		if matchingResource(resource, query, kindFilter) {
			filtered = append(filtered, resource)
		}
	}
	order := map[model.DeploymentResourceKind]int{}
	for i, kind := range model.DeploymentResourceKinds {
		order[kind] = i
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		ki, kj := filtered[i].KindValue(), filtered[j].KindValue()
		if order[ki] != order[kj] {
			return order[ki] < order[kj]
		}
		ni, nj := strings.ToLower(filtered[i].Name), strings.ToLower(filtered[j].Name)
		if ni != nj {
			return ni < nj
		}
		return filtered[i].ID < filtered[j].ID
	})
	return filtered
}

func serverNamesByID(servers []model.Server) map[int64]string {
	names := make(map[int64]string, len(servers))
	for _, srv := range servers {
		names[srv.ID] = srv.Name
	}
	return names
}

// projectServerLabel is the compact footer label for servers referenced by a
// project's resources.
func projectServerLabel(resources []model.DeploymentResource, names map[int64]string) string {
	seen := map[int64]bool{}
	var first int64
	count := 0
	for _, resource := range resources {
		if resource.ServerID == nil || seen[*resource.ServerID] {
			continue
		}
		seen[*resource.ServerID] = true
		count++
		if count == 1 {
			first = *resource.ServerID
		}
	}
	if count == 0 {
		return ""
	}
	if count == 1 {
		if name, ok := names[first]; ok && name != "" {
			return name
		}
		return "1 server"
	}
	return fmt.Sprintf("%d servers", count)
}

// --- dialogs ---

func (a *App) projectsDialogs() {
	a.projectEditorDialog()
	a.resourceEditorDialog()
	a.importCatalogDialog()
	a.exportCatalogDialog()
}

func (a *App) projectEditorDialog() {
	st := a.projects
	iui.Dialog(st.projectFormOpen, iui.DialogOptions{
		Title:    "Project",
		MaxWidth: 520,
		OnClose:  a.closeProjectForm,
	}, func() {
		ui.DynamicOn(st.projectForm.Get, func(form *projectForm) {
			if form == nil {
				return
			}
			heading := "New project"
			confirmLabel := "Create"
			if form.id != 0 {
				heading = "Edit project"
				confirmLabel = "Save"
			}
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Text(heading).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
				iui.TextField(form.name, iui.FieldOptions{
					Label: "Project name", Placeholder: "Web stack",
					Hint: "A collection of related deployment resources.",
				}).Style(s.Width(s.Fill))
				area := iui.TextArea(form.description, iui.FieldOptions{
					Label: "Description (optional)", Placeholder: "Public frontend and its database",
				})
				area.Style(s.Of(s.Width(s.Fill), s.MinHeight(72)))
				ui.DynamicOn(form.errorMsg.Get, func(msg string) {
					if msg != "" {
						iui.Note(iui.ToneDanger, msg)
					}
				})
				dialogActions("Cancel", a.closeProjectForm, confirmLabel, iui.TonePrimary, a.saveProjectForm, nil)
			})
		})
	})
}

func (a *App) resourceEditorDialog() {
	st := a.projects
	iui.Dialog(st.resourceFormOpen, iui.DialogOptions{
		Title:     "Resource",
		MaxWidth:  560,
		MaxHeight: 720,
		OnClose:   a.closeResourceForm,
	}, func() {
		ui.DynamicOn(st.resourceForm.Get, func(form *resourceForm) {
			if form == nil {
				return
			}
			heading := "Add resource"
			confirmLabel := "Add to project"
			if form.id != 0 {
				heading = "Edit resource"
				confirmLabel = "Save"
			}
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Text(heading).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
				ui.Text("Link an item to this project collection. Configuration holds portable metadata only.").Style(
					s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
				)
				iui.SelectNamed(form.kind, deploymentKindOptions(), deploymentKindLabel,
					iui.SelectOptions{Label: "Resource type"}).Style(s.Width(s.Fill))
				ui.Dynamic(func() {
					servers := a.servers.Get()
					options := make([]string, 0, len(servers)+1)
					options = append(options, "")
					names := map[string]string{"": "No server"}
					for _, srv := range servers {
						id := strconv.FormatInt(srv.ID, 10)
						options = append(options, id)
						names[id] = srv.Name
					}
					iui.SelectNamed(form.serverID, options, func(id string) string {
						if name, ok := names[id]; ok {
							return name
						}
						return "Unknown server"
					}, iui.SelectOptions{Label: "Server"}).Style(s.Width(s.Fill))
				})
				iui.TextField(form.name, iui.FieldOptions{
					Label: "Display name", Placeholder: "web-frontend",
					Hint: "Shown in this project's resource list.",
				}).Style(s.Width(s.Fill))
				ui.DynamicOn(form.kind.Get, func(kind string) {
					locationField := func(label, placeholder string) {
						iui.TextField(form.location, iui.FieldOptions{
							Label: label, Placeholder: placeholder,
						}).Style(s.Width(s.Fill))
					}
					switch model.DeploymentResourceKindFromID(kind) {
					case model.DeploymentResourceCompose:
						locationField("Compose project name", "web")
						iui.TextField(form.directory, iui.FieldOptions{
							Label: "Remote project directory", Placeholder: "/srv/web",
						}).Style(s.Width(s.Fill))
						ui.Row().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
							ui.Column().Style(s.Grow(1)).Children(func() {
								iui.Select(form.runtime, []string{"docker", "podman"},
									iui.SelectOptions{Label: "Runtime"}).Style(s.Width(s.Fill))
							})
							ui.Column().Style(s.Grow(1)).Children(func() {
								iui.Select(form.scope, []string{"user", "root"},
									iui.SelectOptions{Label: "Scope"}).Style(s.Width(s.Fill))
							})
						})
					case model.DeploymentResourceContainer:
						locationField("Container name or ID", "api")
					case model.DeploymentResourceServerFolder:
						locationField("Folder path", "/var/www")
					case model.DeploymentResourceFirewallRule:
						locationField("Rule, port, or service", "443/tcp")
					case model.DeploymentResourceSystemdService:
						locationField("Systemd unit name", "nginx.service")
					case model.DeploymentResourceServer:
						ui.Text("This resource records the selected server in the project.").Style(
							s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.LineHeight(1.5),
						)
					default:
						area := iui.TextArea(form.configJSON, iui.FieldOptions{
							Label: "Configuration (JSON)", Placeholder: "{\"adapter_id\": \"...\"}",
						})
						area.Style(s.Of(s.Width(s.Fill), s.MinHeight(120)))
					}
				})
				ui.DynamicOn(form.errorMsg.Get, func(msg string) {
					if msg != "" {
						iui.Note(iui.ToneDanger, msg)
					}
				})
				dialogActions("Cancel", a.closeResourceForm, confirmLabel, iui.TonePrimary, a.saveResourceForm, nil)
			})
		})
	})
}

func (a *App) importCatalogDialog() {
	st := a.projects
	iui.Dialog(st.importOpen, iui.DialogOptions{
		Title:     "Import TOML catalog",
		MaxWidth:  620,
		MaxHeight: 600,
		OnClose:   a.closeImportCatalogDialog,
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text("Paste a MaidKit deployment catalog in TOML. Importing adds new projects and keeps your existing catalog.").Style(
				s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
			)
			area := iui.TextArea(st.importText, iui.FieldOptions{
				Label: "TOML catalog", Placeholder: "# MaidKit deployment catalog\nformat_version = 1",
			})
			area.Style(s.Of(s.Width(s.Fill), s.Height(220)))
			ui.DynamicOn(st.importError.Get, func(msg string) {
				if msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
			dialogActions("Cancel", a.closeImportCatalogDialog, "Import catalog", iui.TonePrimary, a.submitImportCatalog, nil)
		})
	})
}

func (a *App) exportCatalogDialog() {
	st := a.projects
	iui.Dialog(st.exportOpen, iui.DialogOptions{
		Title:     "Export TOML catalog",
		MaxWidth:  620,
		MaxHeight: 600,
		OnClose:   a.closeExportCatalogDialog,
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text("This portable catalog holds project names, resource kinds, server ids and non-secret configuration JSON.").Style(
				s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
			)
			area := iui.TextArea(st.exportText, iui.FieldOptions{Label: "TOML catalog"})
			area.Style(s.Of(s.Width(s.Fill), s.Height(220)))
			dialogActions("Cancel", a.closeExportCatalogDialog, "Done", iui.TonePrimary, a.closeExportCatalogDialog, nil)
		})
	})
}
