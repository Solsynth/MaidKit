package maidcafe

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Alarm is one threshold rule from the daemon's alarms fragments or API.
type Alarm struct {
	Name            string
	Kind            string
	Target          string
	Threshold       float64
	CooldownSeconds int
	Message         string
}

func getMapString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := m[key]; ok {
			if s, ok := v.(string); ok {
				return strings.TrimSpace(s)
			}
			if v != nil {
				return strings.TrimSpace(fmt.Sprintf("%v", v))
			}
		}
	}
	return ""
}

func getMapBool(m map[string]any, def bool, keys ...string) bool {
	for _, key := range keys {
		if v, ok := m[key]; ok {
			if b, ok := v.(bool); ok {
				return b
			}
		}
	}
	return def
}

func getMapFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f
		}
	}
	return 0
}

func getMapInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			return n
		}
	}
	return 0
}

func getMapInt64(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func parseAlarmMap(m map[string]any) Alarm {
	alarm := Alarm{
		Name:            getMapString(m, "name", "id"),
		Kind:            strings.TrimSpace(getMapString(m, "kind", "type", "metric")),
		Target:          getMapString(m, "target", "container", "service"),
		Threshold:       getMapFloat(m["threshold"]),
		CooldownSeconds: getMapInt(m["cooldown_seconds"]),
		Message:         getMapString(m, "message", "description"),
	}
	if alarm.CooldownSeconds == 0 {
		alarm.CooldownSeconds = getMapInt(m["cooldownSeconds"])
	}
	if alarm.CooldownSeconds == 0 {
		alarm.CooldownSeconds = getMapInt(m["cooldown"])
	}
	if alarm.Name == "" {
		alarm.Name = alarm.Kind
		if alarm.Target != "" {
			alarm.Name += ":" + alarm.Target
		}
	}
	return alarm
}

// ParseAlarmFragment parses one `<kind>.toml` alarm fragment.
func ParseAlarmFragment(text string) Alarm {
	var alarm Alarm
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(stripTOMLComment(rawLine))
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value := parseTomlValue(strings.TrimSpace(raw))
		switch key {
		case "kind":
			alarm.Kind = strings.TrimSpace(getMapString(map[string]any{"v": value}, "v"))
		case "threshold":
			alarm.Threshold = getMapFloat(value)
		case "target":
			alarm.Target = getMapString(map[string]any{"v": value}, "v")
		case "cooldownseconds", "cooldown_seconds", "cooldown":
			alarm.CooldownSeconds = getMapInt(value)
		case "message":
			alarm.Message = getMapString(map[string]any{"v": value}, "v")
		case "name":
			alarm.Name = getMapString(map[string]any{"v": value}, "v")
		}
	}
	if alarm.Name == "" {
		alarm.Name = alarm.Kind
		if alarm.Target != "" {
			alarm.Name += ":" + alarm.Target
		}
	}
	return alarm
}

// ParseAlarms decodes GET /api/v1/alarms tolerantly. A daemon may answer with
// `alarms`, `items`, `data` or `files` arrays.
func ParseAlarms(raw map[string]any) []Alarm {
	if raw == nil {
		return nil
	}
	items := listOf(raw["alarms"])
	if items == nil {
		items = listOf(raw["items"])
	}
	if items == nil {
		items = listOf(raw["data"])
	}
	if items == nil {
		if _, ok := raw["kind"]; ok {
			items = []any{raw}
		}
	}
	var out []Alarm
	for _, item := range items {
		switch x := item.(type) {
		case map[string]any:
			alarm := parseAlarmMap(x)
			if alarm.Kind == "" && alarm.Target == "" && alarm.Threshold == 0 && alarm.Message == "" && alarm.Name == "" {
				continue
			}
			out = append(out, alarm)
		case string:
			if trimmed := strings.TrimSpace(x); trimmed != "" {
				out = append(out, Alarm{Name: trimmed, Kind: trimmed})
			}
		}
	}
	return out
}

// Alarms fetches GET /api/v1/alarms.
func (c *Client) Alarms(ctx context.Context) ([]Alarm, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/alarms")
	if err != nil {
		return nil, err
	}
	return ParseAlarms(raw), nil
}

// AlarmListScript lists the daemon's alarm fragments over SSH.
func AlarmListScript() string {
	return `for f in /etc/maidcafe/alarms/*.toml; do
  [ -f "$f" ] || continue
  printf '###FILE:%s###\n' "$f"
  cat "$f" 2>/dev/null || true
  printf '\n'
done`
}

// ParseAlarmFragmentsOutput parses the marker-delimited output of
// AlarmListScript (or a single raw fragment when no markers are present).
func ParseAlarmFragmentsOutput(output string) []Alarm {
	normalized := strings.ReplaceAll(output, "\r\n", "\n")
	if !strings.Contains(normalized, "###FILE:") {
		if strings.TrimSpace(normalized) == "" {
			return nil
		}
		alarm := ParseAlarmFragment(normalized)
		if alarm.Kind == "" && alarm.Target == "" && alarm.Threshold == 0 && alarm.Message == "" {
			return nil
		}
		return []Alarm{alarm}
	}
	var out []Alarm
	rest := normalized
	for {
		idx := strings.Index(rest, "###FILE:")
		if idx < 0 {
			break
		}
		rest = rest[idx+len("###FILE:"):]
		end := strings.Index(rest, "###\n")
		if end < 0 {
			end = strings.Index(rest, "###")
			if end < 0 {
				break
			}
			rest = rest[end+3:]
		} else {
			path := strings.TrimSpace(rest[:end])
			rest = rest[end+4:]
			next := strings.Index(rest, "###FILE:")
			body := rest
			if next >= 0 {
				body = rest[:next]
				rest = rest[next:]
			} else {
				rest = ""
			}
			alarm := ParseAlarmFragment(body)
			if alarm.Name == "" || alarm.Name == alarm.Kind || (alarm.Kind != "" && strings.HasPrefix(alarm.Name, alarm.Kind+":")) {
				if base := path[strings.LastIndex(path, "/")+1:]; base != "" {
					alarm.Name = strings.TrimSuffix(base, ".toml")
				}
			}
			if alarm.Kind != "" || alarm.Target != "" || alarm.Threshold != 0 || alarm.Message != "" {
				out = append(out, alarm)
			}
		}
	}
	return out
}

// ActionParam describes one parameter an action accepts.
type ActionParam struct {
	Name        string
	Type        string
	Description string
	Required    bool
	Default     string
}

// Action is one daemon action definition from GET /api/v1/actions.
type Action struct {
	Name        string
	DisplayName string
	Description string
	Enabled     bool
	Params      []ActionParam
}

// Label returns DisplayName when set, otherwise Name.
func (a Action) Label() string {
	if strings.TrimSpace(a.DisplayName) != "" {
		return strings.TrimSpace(a.DisplayName)
	}
	return a.Name
}

// ParseActions decodes GET /api/v1/actions tolerantly.
func ParseActions(raw map[string]any) []Action {
	if raw == nil {
		return nil
	}
	items := listOf(raw["actions"])
	if items == nil {
		items = listOf(raw["items"])
	}
	if items == nil {
		items = listOf(raw["data"])
	}
	var out []Action
	for _, item := range items {
		switch x := item.(type) {
		case string:
			if trimmed := strings.TrimSpace(x); trimmed != "" {
				out = append(out, Action{Name: trimmed, Enabled: true})
			}
		case map[string]any:
			name := getMapString(x, "name", "id", "slug")
			if name == "" {
				continue
			}
			action := Action{
				Name:        name,
				DisplayName: getMapString(x, "display_name", "displayName", "label", "title"),
				Description: getMapString(x, "description", "summary"),
				Enabled:     getMapBool(x, true, "enabled", "active"),
			}
			params := listOf(x["params"])
			if params == nil {
				params = listOf(x["parameters"])
			}
			for _, rawParam := range params {
				pm, ok := rawParam.(map[string]any)
				if !ok {
					continue
				}
				param := ActionParam{
					Name:        getMapString(pm, "name", "key"),
					Type:        getMapString(pm, "type", "kind"),
					Description: getMapString(pm, "description", "label", "help"),
					Required:    getMapBool(pm, false, "required"),
					Default:     getMapString(pm, "default", "default_value", "defaultValue"),
				}
				if param.Name == "" {
					continue
				}
				if param.Type == "" {
					param.Type = "string"
				}
				action.Params = append(action.Params, param)
			}
			if paramMap, ok := x["params"].(map[string]any); ok {
				for key, val := range paramMap {
					param := ActionParam{Name: key, Type: "string"}
					if vm, ok := val.(map[string]any); ok {
						param.Type = getMapString(vm, "type", "kind")
						param.Description = getMapString(vm, "description", "label")
						param.Required = getMapBool(vm, false, "required")
						param.Default = getMapString(vm, "default")
					} else if s, ok := val.(string); ok {
						param.Description = s
					}
					if param.Type == "" {
						param.Type = "string"
					}
					action.Params = append(action.Params, param)
				}
			}
			out = append(out, action)
		}
	}
	return out
}

// Actions fetches GET /api/v1/actions.
func (c *Client) Actions(ctx context.Context) ([]Action, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/actions")
	if err != nil {
		return nil, err
	}
	return ParseActions(raw), nil
}

// ActionRunResult is the captured result of invoking one action.
type ActionRunResult struct {
	Name     string
	OK       bool
	ExitCode int
	Stdout   string
	Stderr   string
	Output   string
	Raw      map[string]any
}

// CombinedOutput joins the output, stdout and stderr fields without repeating
// identical text.
func (r ActionRunResult) CombinedOutput() string {
	var parts []string
	add := func(text string) {
		text = strings.TrimRight(text, "\r\n")
		if strings.TrimSpace(text) == "" {
			return
		}
		for _, existing := range parts {
			if existing == text {
				return
			}
		}
		parts = append(parts, text)
	}
	add(r.Output)
	if !strings.Contains(r.Output, r.Stdout) {
		add(r.Stdout)
	}
	if !strings.Contains(r.Output, r.Stderr) {
		add(r.Stderr)
	}
	return strings.Join(parts, "\n")
}

// ParseActionRunResult decodes an action execution response.
func ParseActionRunResult(name string, raw map[string]any) ActionRunResult {
	res := ActionRunResult{Name: name, OK: true, ExitCode: 0, Raw: raw}
	if raw == nil {
		return res
	}
	if v, ok := raw["ok"].(bool); ok {
		res.OK = v
	} else if v, ok := raw["success"].(bool); ok {
		res.OK = v
	}
	if v, ok := raw["exit_code"]; ok {
		res.ExitCode = getMapInt(v)
		if res.ExitCode != 0 {
			res.OK = false
		}
	}
	res.Stdout = getMapString(raw, "stdout", "output")
	res.Stderr = getMapString(raw, "stderr")
	if out := getMapString(raw, "output"); out != "" {
		res.Output = out
	} else if res.Stdout != "" || res.Stderr != "" {
		res.Output = strings.TrimRight(strings.TrimSpace(res.Stdout+"\n"+res.Stderr), "\n")
	}
	if res.Stdout == "" {
		res.Stdout = res.Output
	}
	return res
}

// InvokeAction runs one daemon action with the supplied parameter map. The
// request body is the JSON parameter object and is HMAC-signed.
func (c *Client) InvokeAction(ctx context.Context, name string, params map[string]any) (ActionRunResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ActionRunResult{}, fmt.Errorf("action name is required")
	}
	body := params
	if body == nil {
		body = map[string]any{}
	}
	raw, err := c.PostSigned(ctx, "/api/v1/actions/"+url.PathEscape(name), body)
	if err != nil {
		return ActionRunResult{}, err
	}
	return ParseActionRunResult(name, raw), nil
}

// FileEntry is one row from GET /api/v1/files/list.
type FileEntry struct {
	Name     string
	Path     string
	IsDir    bool
	Size     int64
	Modified string
}

// ParseFileRootsResponse decodes a file-roots response.
func ParseFileRootsResponse(raw map[string]any) []FileRoot {
	if raw == nil {
		return nil
	}
	items := listOf(raw["roots"])
	if items == nil {
		items = listOf(raw["files"])
	}
	if items == nil {
		items = listOf(raw["items"])
	}
	var out []FileRoot
	for _, item := range items {
		switch x := item.(type) {
		case string:
			if path := strings.TrimSpace(x); path != "" {
				out = append(out, FileRoot{Path: path}.Normalized())
			}
		case map[string]any:
			path := getMapString(x, "path", "root", "dir", "directory")
			if path == "" {
				continue
			}
			root := FileRoot{
				Path:       path,
				Privileged: getMapBool(x, false, "privileged", "privileged_write", "privilegedWrite"),
				Profile:    getMapString(x, "profile"),
			}
			if modes := listOf(x["modes"]); modes != nil {
				for _, m := range modes {
					if ms, ok := m.(string); ok && strings.TrimSpace(ms) != "" {
						root.Modes = append(root.Modes, strings.TrimSpace(ms))
					}
				}
			} else if modeList, ok := x["modes"].([]string); ok {
				root.Modes = append(root.Modes, modeList...)
			}
			out = append(out, root.Normalized())
		}
	}
	return out
}

// FileRoots fetches GET /api/v1/file-roots, falling back to the older
// GET /api/v1/files/roots route when the daemon answers 404.
func (c *Client) FileRoots(ctx context.Context) ([]FileRoot, error) {
	raw, err := c.GetRaw(ctx, "/api/v1/file-roots")
	if err != nil {
		if !IsRouteMissing(err) {
			return nil, err
		}
		raw, err = c.GetRaw(ctx, "/api/v1/files/roots")
		if err != nil {
			return nil, err
		}
	}
	return ParseFileRootsResponse(raw), nil
}

// FileRootsFallbackMarker separates the config text from the directory list
// in the SSH fallback script output.
const FileRootsFallbackMarker = "###MAIDKIT-ROOTS###"

// BuildFileRootsFallbackScript writes the daemon config then lists common
// directories when no roots are declared.
func BuildFileRootsFallbackScript() string {
	return "cat /etc/maidcafe/config.toml 2>/dev/null || true\n" +
		"printf '\\n" + FileRootsFallbackMarker + "\\n'\n" +
		"for d in /srv /opt /var/www /etc/maidcafe; do\n" +
		"  [ -d \"$d\" ] && printf '%s\\n' \"$d\"\n" +
		"done\n"
}

// ParseFileRootsFallbackOutput parses BuildFileRootsFallbackScript output.
func ParseFileRootsFallbackOutput(output string) []FileRoot {
	text := strings.ReplaceAll(output, "\r\n", "\n")
	configPart := text
	fallbackPart := ""
	if idx := strings.Index(text, FileRootsFallbackMarker); idx >= 0 {
		configPart = text[:idx]
		fallbackPart = text[idx+len(FileRootsFallbackMarker):]
	}
	roots := ParseFileRoots(configPart)
	if len(roots) > 0 {
		return roots
	}
	for _, rawLine := range strings.Split(fallbackPart, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "/") {
			roots = append(roots, FileRoot{Path: line}.Normalized())
		}
	}
	return roots
}

// ParseFileList decodes GET /api/v1/files/list.
func ParseFileList(raw map[string]any) []FileEntry {
	if raw == nil {
		return nil
	}
	items := listOf(raw["entries"])
	if items == nil {
		items = listOf(raw["files"])
	}
	if items == nil {
		items = listOf(raw["items"])
	}
	var out []FileEntry
	for _, item := range items {
		switch x := item.(type) {
		case string:
			if name := strings.TrimSpace(x); name != "" {
				out = append(out, FileEntry{Name: name, Path: name})
			}
		case map[string]any:
			name := getMapString(x, "name", "file")
			path := getMapString(x, "path")
			if name == "" {
				name = path
			}
			if name == "" && path == "" {
				continue
			}
			entry := FileEntry{
				Name:     name,
				Path:     path,
				IsDir:    getMapBool(x, false, "is_dir", "isDir", "dir", "directory"),
				Size:     getMapInt64(x["size"]),
				Modified: getMapString(x, "modified", "modified_at", "mtime", "updated_at"),
			}
			if entry.Path == "" {
				entry.Path = entry.Name
			}
			if kind := strings.ToLower(getMapString(x, "type", "kind")); kind == "dir" || kind == "directory" {
				entry.IsDir = true
			}
			out = append(out, entry)
		}
	}
	return out
}

// ListFiles fetches GET /api/v1/files/list?path=...
func (c *Client) ListFiles(ctx context.Context, path string) ([]FileEntry, error) {
	route := "/api/v1/files/list"
	if trimmed := strings.TrimSpace(path); trimmed != "" {
		route += "?path=" + url.QueryEscape(trimmed)
	}
	raw, err := c.GetRaw(ctx, route)
	if err != nil {
		return nil, err
	}
	return ParseFileList(raw), nil
}

// AuditEntry is one execution audit record from GET /api/v1/audit.
type AuditEntry struct {
	ID       string
	Action   string
	Actor    string
	Message  string
	Status   string
	Success  bool
	ExitCode int
	Time     time.Time
	Output   string
}

func parseAuditTime(v any) time.Time {
	switch x := v.(type) {
	case string:
		trimmed := strings.TrimSpace(x)
		if trimmed == "" {
			return time.Time{}
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
			if t, err := time.Parse(layout, trimmed); err == nil {
				return t
			}
		}
	case float64:
		return time.Unix(int64(x), 0).UTC()
	case int64:
		return time.Unix(x, 0).UTC()
	}
	return time.Time{}
}

// ParseAudit decodes GET /api/v1/audit.
func ParseAudit(raw map[string]any) []AuditEntry {
	if raw == nil {
		return nil
	}
	items := listOf(raw["entries"])
	if items == nil {
		items = listOf(raw["items"])
	}
	if items == nil {
		items = listOf(raw["data"])
	}
	if items == nil {
		items = listOf(raw["audit"])
	}
	var out []AuditEntry
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry := AuditEntry{
			ID:       getMapString(m, "id", "run_id", "runId"),
			Action:   getMapString(m, "action", "kind", "event", "operation", "command"),
			Actor:    getMapString(m, "actor", "invoked_by", "invokedBy", "user"),
			Message:  getMapString(m, "message", "error", "detail", "summary"),
			Status:   getMapString(m, "status", "result", "outcome"),
			Success:  getMapBool(m, true, "ok", "success", "succeeded"),
			ExitCode: getMapInt(m["exit_code"]),
			Output:   getMapString(m, "output", "stdout", "log"),
		}
		if entry.ExitCode == 0 {
			entry.ExitCode = getMapInt(m["exitCode"])
		}
		if entry.ExitCode != 0 {
			entry.Success = false
		}
		for _, key := range []string{"time", "timestamp", "ts", "at", "created_at", "createdAt"} {
			if v, ok := m[key]; ok {
				if t := parseAuditTime(v); !t.IsZero() {
					entry.Time = t
					break
				}
			}
		}
		if entry.Status == "" {
			if entry.Success {
				entry.Status = "ok"
			} else {
				entry.Status = "failed"
			}
		}
		lowerStatus := strings.ToLower(entry.Status)
		switch lowerStatus {
		case "failed", "failure", "error", "denied":
			entry.Success = false
		case "ok", "success", "succeeded", "completed":
			if _, hasExit := m["exit_code"]; !hasExit {
				entry.Success = true
			}
		}
		if entry.Action == "" && entry.Message == "" && entry.Actor == "" && entry.ID == "" {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// Audit fetches GET /api/v1/audit?limit=N.
func (c *Client) Audit(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	raw, err := c.GetRaw(ctx, fmt.Sprintf("/api/v1/audit?limit=%d", limit))
	if err != nil {
		return nil, err
	}
	return ParseAudit(raw), nil
}

// ClearAudit wipes the daemon's audit log (DELETE /api/v1/audit).
func (c *Client) ClearAudit(ctx context.Context) error {
	_, err := c.Delete(ctx, "/api/v1/audit")
	return err
}
