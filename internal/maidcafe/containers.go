package maidcafe

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Container is one entry from GET /api/v1/containers or the SSH listing.
type Container struct {
	ID             string
	Name           string
	Image          string
	State          string
	Status         string
	ComposeProject string
}

// ContainerRuntimeListing groups the containers one runtime exposes in one
// store (the user's own or root's).
type ContainerRuntimeListing struct {
	Runtime    string
	Available  bool
	Store      string
	Error      string
	Containers []Container
}

// ContainersSnapshot is the decoded GET /api/v1/containers payload.
type ContainersSnapshot struct {
	Runtimes []ContainerRuntimeListing
}

// HasRuntimes reports whether the daemon found any container runtime.
func (s ContainersSnapshot) HasRuntimes() bool { return len(s.Runtimes) > 0 }

// ParseContainers tolerantly decodes the daemon containers payload.
func ParseContainers(raw map[string]any) ContainersSnapshot {
	var out ContainersSnapshot
	for _, entry := range listOf(raw["runtimes"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		runtime := optString(m, "runtime")
		if runtime == "" {
			continue
		}
		listing := ContainerRuntimeListing{
			Runtime:   runtime,
			Available: true,
			Store:     optString(m, "store"),
			Error:     optString(m, "error"),
		}
		if available, ok := m["available"].(bool); ok {
			listing.Available = available
		}
		for _, rawC := range listOf(m["containers"]) {
			cm, ok := rawC.(map[string]any)
			if !ok {
				continue
			}
			id := optString(cm, "id")
			name := optString(cm, "name")
			if id == "" || name == "" {
				continue
			}
			listing.Containers = append(listing.Containers, Container{
				ID:             id,
				Name:           name,
				Image:          optString(cm, "image"),
				State:          optString(cm, "state"),
				Status:         optString(cm, "status"),
				ComposeProject: optString(cm, "compose_project"),
			})
		}
		out.Runtimes = append(out.Runtimes, listing)
	}
	return out
}

// Image is one container image row. A daemon image with several tags expands
// into one row per tag, matching `docker images` output.
type Image struct {
	ID         string
	Repository string
	Tag        string
	Size       string
	Created    string
	Unused     bool
}

// Reference returns repository:tag, or the id when dangling.
func (im Image) Reference() string {
	repo := strings.TrimSpace(im.Repository)
	tag := strings.TrimSpace(im.Tag)
	if repo == "" || repo == "<none>" {
		return im.ID
	}
	if tag == "" || tag == "<none>" {
		return repo
	}
	return repo + ":" + tag
}

// IsDangling reports whether the row has no repository or tag.
func (im Image) IsDangling() bool {
	repo := strings.TrimSpace(im.Repository)
	tag := strings.TrimSpace(im.Tag)
	return repo == "" || repo == "<none>" || tag == "" || tag == "<none>"
}

// ImageRuntimeListing groups images for one runtime store.
type ImageRuntimeListing struct {
	Runtime   string
	Available bool
	Store     string
	Error     string
	Images    []Image
}

// UnusedCount counts images no container references.
func (l ImageRuntimeListing) UnusedCount() int {
	n := 0
	for _, im := range l.Images {
		if im.Unused {
			n++
		}
	}
	return n
}

// ImagesSnapshot is the decoded GET /api/v1/images payload.
type ImagesSnapshot struct {
	Runtimes []ImageRuntimeListing
}

// HasRuntimes reports whether the daemon found any container runtime.
func (s ImagesSnapshot) HasRuntimes() bool { return len(s.Runtimes) > 0 }

// ParseImages tolerantly decodes the daemon images payload. Tags are expanded
// into one row each; an image with no tags stays one dangling row.
func ParseImages(raw map[string]any) ImagesSnapshot {
	return parseImagesAt(raw, time.Now())
}

func parseImagesAt(raw map[string]any, now time.Time) ImagesSnapshot {
	var out ImagesSnapshot
	for _, entry := range listOf(raw["runtimes"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		runtime := optString(m, "runtime")
		if runtime == "" {
			continue
		}
		listing := ImageRuntimeListing{
			Runtime:   runtime,
			Available: true,
			Store:     optString(m, "store"),
			Error:     optString(m, "error"),
		}
		if available, ok := m["available"].(bool); ok {
			listing.Available = available
		}
		for _, rawIm := range listOf(m["images"]) {
			im, ok := rawIm.(map[string]any)
			if !ok {
				continue
			}
			id := optString(im, "id")
			if id == "" {
				continue
			}
			size := FormatContainerBytes(intOrZero(im["size"]))
			created := formatImageAge(intOrZero(im["created"]), now)
			var tags []string
			for _, tag := range listOf(im["tags"]) {
				if t, ok := tag.(string); ok && strings.TrimSpace(t) != "" {
					tags = append(tags, strings.TrimSpace(t))
				}
			}
			if len(tags) == 0 {
				listing.Images = append(listing.Images, Image{
					ID: id, Repository: "<none>", Tag: "<none>", Size: size, Created: created,
				})
				continue
			}
			for _, tag := range tags {
				listing.Images = append(listing.Images, Image{
					ID: id, Repository: imageRepository(tag), Tag: imageTag(tag),
					Size: size, Created: created,
				})
			}
		}
		out.Runtimes = append(out.Runtimes, listing)
	}
	return out
}

func imageRepository(reference string) string {
	slash := strings.LastIndex(reference, "/")
	colon := strings.LastIndex(reference, ":")
	if colon > slash {
		return reference[:colon]
	}
	return reference
}

func imageTag(reference string) string {
	slash := strings.LastIndex(reference, "/")
	colon := strings.LastIndex(reference, ":")
	if colon > slash {
		return reference[colon+1:]
	}
	return "<none>"
}

// FormatContainerBytes formats bytes with SI units the way Flutter's image and
// stats rows do (1000-based, 0/1/2 decimals depending on magnitude).
func FormatContainerBytes(bytes int) string {
	if bytes < 1000 {
		return fmt.Sprintf("%d B", bytes)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(bytes)
	unit := -1
	for value >= 1000 && unit < len(units)-1 {
		value /= 1000
		unit++
	}
	digits := 2
	if value >= 100 {
		digits = 0
	} else if value >= 10 {
		digits = 1
	}
	return fmt.Sprintf("%.*f %s", digits, value, units[unit])
}

func formatImageAge(unixSeconds int, now time.Time) string {
	if unixSeconds <= 0 {
		return ""
	}
	age := now.Sub(time.Unix(int64(unixSeconds), 0))
	if age < 0 {
		return ""
	}
	seconds := int(age.Seconds())
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds ago", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%dm ago", seconds/60)
	case seconds < 86400:
		return fmt.Sprintf("%dh ago", seconds/3600)
	case seconds < 7*86400:
		return fmt.Sprintf("%dd ago", seconds/86400)
	case seconds < 30*86400:
		return fmt.Sprintf("%dw ago", seconds/(7*86400))
	case seconds < 365*86400:
		return fmt.Sprintf("%dmo ago", seconds/(30*86400))
	default:
		return fmt.Sprintf("%dy ago", seconds/(365*86400))
	}
}

// ContainerUpdateStatus is one container's published-image comparison.
type ContainerUpdateStatus struct {
	Container       string
	Name            string
	Runtime         string
	Image           string
	CheckedAt       *time.Time
	Outdated        *bool
	Pinned          bool
	RestartRequired bool
	LocalDigest     string
	RemoteDigest    string
	Error           string
}

// HasUpdate reports whether the daemon has an update to act on.
func (s ContainerUpdateStatus) HasUpdate() bool {
	return (s.Outdated != nil && *s.Outdated) || s.RestartRequired
}

// Label is the badge label for an actionable status.
func (s ContainerUpdateStatus) Label() string {
	if s.RestartRequired && !(s.Outdated != nil && *s.Outdated) {
		return "Restart to update"
	}
	return "Update available"
}

// ContainerUpdates is the cached statuses plus the daemon refresh cadence.
type ContainerUpdates struct {
	IntervalSeconds int
	Containers      []ContainerUpdateStatus
}

// ForContainer matches a status by container id (either direction prefix) and
// then by name.
func (u ContainerUpdates) ForContainer(id, name string) *ContainerUpdateStatus {
	if id != "" {
		for i := range u.Containers {
			key := u.Containers[i].Container
			if key == "" {
				continue
			}
			if key == id || strings.HasPrefix(key, id) || strings.HasPrefix(id, key) {
				return &u.Containers[i]
			}
		}
	}
	if name == "" {
		return nil
	}
	clean := strings.TrimPrefix(name, "/")
	for i := range u.Containers {
		if strings.TrimPrefix(u.Containers[i].Name, "/") == clean {
			return &u.Containers[i]
		}
	}
	return nil
}

// ParseContainerUpdates decodes both the batch /api/v1/updates payload and the
// single-container /update-check payload (single nests the status under
// "container").
func ParseContainerUpdates(raw map[string]any, single bool) ContainerUpdates {
	if single {
		if nested, ok := raw["container"].(map[string]any); ok {
			return ContainerUpdates{Containers: []ContainerUpdateStatus{parseUpdateStatus(nested)}}
		}
		return ContainerUpdates{Containers: []ContainerUpdateStatus{parseUpdateStatus(raw)}}
	}
	out := ContainerUpdates{IntervalSeconds: intOrZero(raw["interval_seconds"])}
	for _, entry := range listOf(raw["containers"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		out.Containers = append(out.Containers, parseUpdateStatus(m))
	}
	return out
}

func parseUpdateStatus(m map[string]any) ContainerUpdateStatus {
	status := ContainerUpdateStatus{
		Container:       optString(m, "container"),
		Name:            optString(m, "name"),
		Runtime:         optString(m, "runtime"),
		Image:           optString(m, "image"),
		Pinned:          m["pinned"] == true,
		RestartRequired: m["restart_required"] == true,
		LocalDigest:     optString(m, "local_digest"),
		RemoteDigest:    optString(m, "remote_digest"),
		Error:           optString(m, "error"),
	}
	if checked := optString(m, "checked_at"); checked != "" {
		if ts, err := time.Parse(time.RFC3339Nano, checked); err == nil {
			local := ts.Local()
			status.CheckedAt = &local
		}
	}
	if outdated, ok := m["outdated"].(bool); ok {
		v := outdated
		status.Outdated = &v
	}
	return status
}

// ComposeStack is one compose project the daemon manages.
type ComposeStack struct {
	Project    string
	Directory  string
	Files      []string
	Services   []string
	ScannedAt  *time.Time
	Running    int
	Total      int
	Containers []ComposeStackContainer
}

// ComposeStackContainer is one container a managed stack runs.
type ComposeStackContainer struct {
	ID      string
	Name    string
	Image   string
	State   string
	Runtime string
}

// IsRunning reports whether the container's state is running.
func (c ComposeStackContainer) IsRunning() bool { return c.State == "running" }

// IsHealthy reports whether every declared container is running.
func (s ComposeStack) IsHealthy() bool { return s.Total > 0 && s.Running == s.Total }

// ComposeScanPolicy is where the daemon looks when a scan names no path.
type ComposeScanPolicy struct {
	Roots    []string
	Depth    int
	MaxFiles int
}

// ComposeStacksSnapshot is the decoded GET /api/v1/compose/stacks payload.
type ComposeStacksSnapshot struct {
	Stacks []ComposeStack
	Scan   ComposeScanPolicy
}

// IsEmpty reports whether the daemon manages no stacks.
func (s ComposeStacksSnapshot) IsEmpty() bool { return len(s.Stacks) == 0 }

// ParseComposeStacks decodes GET /api/v1/compose/stacks.
func ParseComposeStacks(raw map[string]any) ComposeStacksSnapshot {
	var out ComposeStacksSnapshot
	for _, entry := range listOf(raw["stacks"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		out.Stacks = append(out.Stacks, parseComposeStack(m))
	}
	if scan, ok := raw["scan"].(map[string]any); ok {
		out.Scan = ComposeScanPolicy{
			Roots:    stringList(scan["roots"]),
			Depth:    intOrZero(scan["depth"]),
			MaxFiles: intOrZero(scan["max_files"]),
		}
	}
	return out
}

func parseComposeStack(m map[string]any) ComposeStack {
	stack := ComposeStack{
		Project:   optString(m, "project"),
		Directory: optString(m, "directory"),
		Files:     stringList(m["files"]),
		Services:  stringList(m["services"]),
		Running:   intOrZero(m["running"]),
		Total:     intOrZero(m["total"]),
	}
	if scanned := optString(m, "scanned_at"); scanned != "" {
		if ts, err := time.Parse(time.RFC3339Nano, scanned); err == nil {
			local := ts.Local()
			stack.ScannedAt = &local
		}
	}
	for _, entry := range listOf(m["containers"]) {
		cm, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		stack.Containers = append(stack.Containers, ComposeStackContainer{
			ID:      optString(cm, "id"),
			Name:    optString(cm, "name"),
			Image:   optString(cm, "image"),
			State:   optString(cm, "state"),
			Runtime: optString(cm, "runtime"),
		})
	}
	return stack
}

// ComposeScanOutcome is what one signed scan assigned.
type ComposeScanOutcome struct {
	Roots   []string
	Found   int
	Added   []string
	Updated []string
	Removed []string
	Stacks  ComposeStacksSnapshot
}

// Changed reports whether the scan changed the managed registry.
func (o ComposeScanOutcome) Changed() bool {
	return len(o.Added) > 0 || len(o.Updated) > 0 || len(o.Removed) > 0
}

// ParseComposeScanOutcome decodes POST /api/v1/compose/stacks/scan.
func ParseComposeScanOutcome(raw map[string]any) ComposeScanOutcome {
	out := ComposeScanOutcome{
		Roots:   stringList(raw["roots"]),
		Found:   intOrZero(raw["found"]),
		Added:   stringList(raw["added"]),
		Updated: stringList(raw["updated"]),
		Removed: stringList(raw["removed"]),
	}
	for _, entry := range listOf(raw["stacks"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		out.Stacks.Stacks = append(out.Stacks.Stacks, parseComposeStack(m))
	}
	return out
}

// TaskStage is one step of a daemon task's plan.
type TaskStage struct {
	Label  string
	Status string
}

// IsRunning reports whether the stage is in progress.
func (st TaskStage) IsRunning() bool { return st.Status == "running" }

// Task is the daemon's answer to a native operation: either a running task to
// follow, or a result that finished inside the request.
type Task struct {
	ID              string
	Name            string
	DisplayName     string
	Target          string
	Status          string
	Stages          []TaskStage
	OK              bool
	ExitCode        int
	Stdout          string
	Stderr          string
	Error           string
	OutputBytes     int
	Output          string
	OutputFrom      int
	OutputTruncated bool
}

// IsRunning reports whether the task still needs polling.
func (t Task) IsRunning() bool { return t.Status == "running" }

// IsCancelled reports whether the operator cancelled the task.
func (t Task) IsCancelled() bool { return t.Status == "canceled" }

// CurrentStage returns the running stage, when the task follows a plan.
func (t Task) CurrentStage() *TaskStage {
	for i := range t.Stages {
		if t.Stages[i].IsRunning() {
			return &t.Stages[i]
		}
	}
	return nil
}

// OpResult is the outcome shape shared with non-task operations.
type OpResult struct {
	OK       bool
	ExitCode int
	Stdout   string
	Stderr   string
}

// Result converts the task to an operation result.
func (t Task) Result() OpResult {
	stderr := strings.TrimSpace(t.Stderr)
	if stderr == "" {
		stderr = t.Error
	}
	return OpResult{OK: t.OK, ExitCode: t.ExitCode, Stdout: t.Stdout, Stderr: stderr}
}

// Err returns an error carrying the daemon's own explanation when the task
// did not succeed.
func (r OpResult) Err() error {
	if r.OK {
		return nil
	}
	detail := strings.TrimSpace(r.Stderr)
	if detail == "" {
		detail = fmt.Sprintf("The operation failed with exit code %d.", r.ExitCode)
	}
	return errors.New(detail)
}

// ParseTask decodes a task-or-result payload.
func ParseTask(raw map[string]any) Task {
	nested, ok := raw["task"].(map[string]any)
	if !ok {
		res := OpResult{
			OK:       raw["ok"] == true,
			ExitCode: parseExitCode(raw["exit_code"]),
			Stdout:   rawString(raw, "stdout"),
			Stderr:   rawString(raw, "stderr"),
		}
		status := "failed"
		if res.OK {
			status = "succeeded"
		}
		return Task{
			Name:     optString(raw, "name"),
			Status:   status,
			OK:       res.OK,
			ExitCode: res.ExitCode,
			Stdout:   res.Stdout,
			Stderr:   res.Stderr,
		}
	}
	task := Task{
		ID:              optString(nested, "id"),
		Name:            optString(nested, "name"),
		DisplayName:     optString(nested, "display_name"),
		Target:          optString(nested, "target"),
		Status:          optString(nested, "status"),
		OK:              nested["ok"] == true,
		ExitCode:        parseExitCode(nested["exit_code"]),
		Stdout:          rawString(nested, "stdout"),
		Stderr:          rawString(nested, "stderr"),
		Error:           optString(nested, "error"),
		OutputBytes:     intOrZero(nested["output_bytes"]),
		Output:          rawString(raw, "output"),
		OutputFrom:      intOrZero(raw["output_from"]),
		OutputTruncated: raw["output_truncated"] == true,
	}
	for _, entry := range listOf(nested["stages"]) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		task.Stages = append(task.Stages, TaskStage{
			Label:  optString(m, "label"),
			Status: optString(m, "status"),
		})
	}
	return task
}

func parseExitCode(raw any) int {
	switch v := raw.(type) {
	case int:
		return v
	case float64:
		return int(v)
	case int64:
		return int(v)
	default:
		return -1
	}
}

// Containers fetches GET /api/v1/containers.
func (c *Client) Containers(ctx context.Context) (ContainersSnapshot, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/containers")
	if err != nil {
		return ContainersSnapshot{}, err
	}
	return ParseContainers(raw), nil
}

// Images fetches GET /api/v1/images.
func (c *Client) Images(ctx context.Context) (ImagesSnapshot, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/images")
	if err != nil {
		return ImagesSnapshot{}, err
	}
	return ParseImages(raw), nil
}

// ContainerUpdates fetches the daemon's cached update statuses.
func (c *Client) ContainerUpdates(ctx context.Context) (ContainerUpdates, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/updates")
	if err != nil {
		return ContainerUpdates{}, err
	}
	return ParseContainerUpdates(raw, false), nil
}

// ContainerUpdateCheck asks the daemon for one container's update status.
func (c *Client) ContainerUpdateCheck(ctx context.Context, id string) (ContainerUpdates, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/containers/"+url.PathEscape(id)+"/update-check")
	if err != nil {
		return ContainerUpdates{}, err
	}
	return ParseContainerUpdates(raw, true), nil
}

// ComposeStacks fetches the daemon's managed compose stacks.
func (c *Client) ComposeStacks(ctx context.Context) (ComposeStacksSnapshot, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/compose/stacks")
	if err != nil {
		return ComposeStacksSnapshot{}, err
	}
	return ParseComposeStacks(raw), nil
}

// ScanComposeStacks runs a signed scan assigning compose projects. path and
// depth are omitted when empty/zero so the daemon's configured policy applies.
func (c *Client) ScanComposeStacks(ctx context.Context, path string, depth int) (ComposeScanOutcome, error) {
	body := map[string]any{}
	if trimmed := strings.TrimSpace(path); trimmed != "" {
		body["path"] = trimmed
	}
	if depth > 0 {
		body["depth"] = depth
	}
	raw, err := c.PostSigned(ctx, "/api/v1/compose/stacks/scan", body)
	if err != nil {
		return ComposeScanOutcome{}, err
	}
	return ParseComposeScanOutcome(raw), nil
}

// DeleteComposeStack unassigns one managed stack without touching the host.
func (c *Client) DeleteComposeStack(ctx context.Context, project string) error {
	_, err := c.Delete(ctx, "/api/v1/compose/stacks/"+url.PathEscape(project))
	return err
}

// StartContainerAction starts one native container verb and returns the task
// (which may already be finished).
func (c *Client) StartContainerAction(ctx context.Context, id, verb string, force bool) (Task, error) {
	raw, err := c.PostSigned(ctx, "/api/v1/containers/"+url.PathEscape(id)+"/"+verb, map[string]any{"force": force})
	if err != nil {
		return Task{}, err
	}
	return ParseTask(raw), nil
}

// StartComposeAction starts one compose verb and returns the task.
func (c *Client) StartComposeAction(ctx context.Context, project, verb, directory string) (Task, error) {
	raw, err := c.PostSigned(ctx, "/api/v1/compose/"+url.PathEscape(project)+"/"+verb, map[string]any{"directory": directory})
	if err != nil {
		return Task{}, err
	}
	return ParseTask(raw), nil
}

// TaskStatus reads one task's current state and output since the byte offset.
func (c *Client) TaskStatus(ctx context.Context, id string, since int) (Task, error) {
	path := "/api/v1/tasks/" + url.PathEscape(id) + fmt.Sprintf("?since=%d", since)
	raw, err := c.GetRaw(ctx, path)
	if err != nil {
		return Task{}, err
	}
	return ParseTask(raw), nil
}

// CancelTask asks the daemon to stop a running task.
func (c *Client) CancelTask(ctx context.Context, id string) error {
	_, err := c.PostSigned(ctx, "/api/v1/tasks/"+url.PathEscape(id)+"/cancel", map[string]any{})
	return err
}

// WaitTask follows a task until it stops, streaming its output and stage
// labels. A finished task is returned unchanged.
func (c *Client) WaitTask(ctx context.Context, task Task, interval time.Duration, onOutput func(string), onStage func(string)) (Task, error) {
	if !task.IsRunning() || task.ID == "" {
		return task, nil
	}
	if interval <= 0 {
		interval = time.Second
	}
	current := task
	since := 0
	stage := ""
	for current.IsRunning() {
		if st := current.CurrentStage(); st != nil && st.Label != "" && st.Label != stage {
			stage = st.Label
			if onStage != nil {
				onStage(stage)
			}
		}
		select {
		case <-ctx.Done():
			return current, ctx.Err()
		case <-time.After(interval):
		}
		next, err := c.TaskStatus(ctx, current.ID, since)
		if err != nil {
			return current, err
		}
		if next.Output != "" {
			if next.OutputTruncated && onOutput != nil {
				onOutput("\n[earlier output dropped by the daemon]\n")
			}
			if onOutput != nil {
				onOutput(next.Output)
			}
		}
		since = next.OutputBytes
		current = next
	}
	return current, nil
}

// --- generic decoding helpers ---

func rawString(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func optString(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		switch s := v.(type) {
		case string:
			return strings.TrimSpace(s)
		case float64:
			if s == float64(int64(s)) {
				return fmt.Sprintf("%d", int64(s))
			}
			return fmt.Sprintf("%v", s)
		case bool:
			if s {
				return "true"
			}
			return "false"
		}
	}
	return ""
}

func listOf(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	return nil
}

func stringList(v any) []string {
	var out []string
	for _, item := range listOf(v) {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func intOrZero(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case string:
		var out int
		fmt.Sscanf(strings.TrimSpace(n), "%d", &out)
		return out
	default:
		return 0
	}
}
