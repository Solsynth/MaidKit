package app

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// composeEditorGuided and composeEditorRaw are the two editor modes: a guided
// form for the common service settings and a raw text mode for every Compose
// feature (YAML or TOML).
const (
	composeEditorGuided = "guided"
	composeEditorRaw    = "raw"
)

var composeServiceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var composeEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// composeServiceValues is the plain form of one service the guided editor
// handles.
type composeServiceValues struct {
	Name            string
	Image           string
	Ports           string
	Environment     string
	EnvironmentList bool
	Volumes         string
}

// composeServiceDraft is one editable service in the guided form.
type composeServiceDraft struct {
	name            *ui.Signal[string]
	image           *ui.Signal[string]
	ports           *ui.Signal[string]
	environment     *ui.Signal[string]
	environmentList bool
	volumes         *ui.Signal[string]
}

func newComposeServiceDraft(v composeServiceValues) *composeServiceDraft {
	return &composeServiceDraft{
		name:            ui.NewSignal(v.Name),
		image:           ui.NewSignal(v.Image),
		ports:           ui.NewSignal(v.Ports),
		environment:     ui.NewSignal(v.Environment),
		environmentList: v.EnvironmentList,
		volumes:         ui.NewSignal(v.Volumes),
	}
}

func composeDraftLines(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// composeServiceDraftValues reads the drafts' current field values.
func composeServiceDraftValues(services []*composeServiceDraft) []composeServiceValues {
	out := make([]composeServiceValues, 0, len(services))
	for _, svc := range services {
		out = append(out, composeServiceValues{
			Name:            strings.TrimSpace(svc.name.Peek()),
			Image:           strings.TrimSpace(svc.image.Peek()),
			Ports:           svc.ports.Peek(),
			Environment:     svc.environment.Peek(),
			EnvironmentList: svc.environmentList,
			Volumes:         svc.volumes.Peek(),
		})
	}
	return out
}

// parseComposeServices reads the guided editor's YAML subset: a single
// top-level `services` map whose entries use only image, ports, environment
// and volumes. It reports false for any file that needs raw mode.
func parseComposeServices(source string) ([]composeServiceValues, bool) {
	normalized := strings.ReplaceAll(source, "\r\n", "\n")
	var services []composeServiceValues
	sawServices := false
	var current *composeServiceValues
	field := ""
	fieldIndent := 0
	for _, rawLine := range strings.Split(normalized, "\n") {
		line := strings.TrimRight(rawLine, " \t")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.ContainsRune(line[:len(line)-len(strings.TrimLeft(line, " \t"))], '\t') {
			return nil, false
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			if trimmed != "services:" || sawServices {
				return nil, false
			}
			sawServices = true
			current = nil
			field = ""
			continue
		}
		if !sawServices {
			return nil, false
		}
		if indent == 2 {
			if !strings.HasSuffix(trimmed, ":") {
				return nil, false
			}
			name := strings.TrimSpace(strings.TrimSuffix(trimmed, ":"))
			if !composeServiceNamePattern.MatchString(name) {
				return nil, false
			}
			services = append(services, composeServiceValues{Name: name})
			current = &services[len(services)-1]
			field = ""
			continue
		}
		if current == nil {
			return nil, false
		}
		if field != "" && indent > fieldIndent {
			if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
				item := unquoteYAMLScalar(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
				if item == "" {
					return nil, false
				}
				if !appendComposeField(current, field, item) {
					return nil, false
				}
				if field == "environment" {
					current.EnvironmentList = true
				}
				continue
			}
			if field == "environment" {
				key, value, ok := splitYAMLKeyValue(trimmed)
				if !ok || !composeEnvKeyPattern.MatchString(key) {
					return nil, false
				}
				current.Environment = joinComposeLine(current.Environment, key+"="+unquoteYAMLScalar(strings.TrimSpace(value)))
				current.EnvironmentList = false
				continue
			}
			return nil, false
		}
		if indent != 4 {
			return nil, false
		}
		key, value, ok := splitYAMLKeyValue(trimmed)
		if !ok {
			return nil, false
		}
		scalar := strings.TrimSpace(value)
		switch key {
		case "image":
			image := unquoteYAMLScalar(scalar)
			if image == "" {
				return nil, false
			}
			current.Image = image
			field = ""
		case "ports", "environment", "volumes":
			field = key
			fieldIndent = indent
			if scalar != "" {
				item := unquoteYAMLScalar(scalar)
				if item == "" || !appendComposeField(current, key, item) {
					return nil, false
				}
				field = ""
			}
		default:
			return nil, false
		}
	}
	if !sawServices || len(services) == 0 {
		return nil, false
	}
	for _, svc := range services {
		if strings.TrimSpace(svc.Image) == "" {
			return nil, false
		}
	}
	return services, true
}

func appendComposeField(svc *composeServiceValues, field, item string) bool {
	switch field {
	case "ports":
		svc.Ports = joinComposeLine(svc.Ports, item)
	case "environment":
		svc.Environment = joinComposeLine(svc.Environment, item)
	case "volumes":
		svc.Volumes = joinComposeLine(svc.Volumes, item)
	default:
		return false
	}
	return true
}

func joinComposeLine(existing, line string) string {
	if existing == "" {
		return line
	}
	return existing + "\n" + line
}

func splitYAMLKeyValue(trimmed string) (key, value string, ok bool) {
	idx := strings.Index(trimmed, ":")
	if idx <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(trimmed[:idx])
	value = strings.TrimSpace(trimmed[idx+1:])
	if key == "" {
		return "", "", false
	}
	return key, value, true
}

func unquoteYAMLScalar(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		var out string
		if err := json.Unmarshal([]byte(value), &out); err == nil {
			return out
		}
		return strings.Trim(value, `"`)
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return strings.ReplaceAll(value[1:len(value)-1], "''", "'")
	}
	return value
}

func yamlQuote(value string) string {
	data, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(data)
}

// buildComposeYAML renders the guided services back to a compose file.
func buildComposeYAML(services []composeServiceValues) string {
	var b strings.Builder
	b.WriteString("services:\n")
	for _, svc := range services {
		b.WriteString("  " + svc.Name + ":\n")
		b.WriteString("    image: " + yamlQuote(svc.Image) + "\n")
		writeList := func(label, raw string) {
			items := composeDraftLines(raw)
			if len(items) == 0 {
				return
			}
			b.WriteString("    " + label + ":\n")
			for _, item := range items {
				b.WriteString("      - " + yamlQuote(item) + "\n")
			}
		}
		writeList("ports", svc.Ports)
		if envs := composeDraftLines(svc.Environment); len(envs) > 0 {
			b.WriteString("    environment:\n")
			allPairs := !svc.EnvironmentList
			for _, item := range envs {
				if sep := strings.Index(item, "="); sep <= 0 {
					allPairs = false
					break
				}
			}
			if allPairs {
				for _, item := range envs {
					sep := strings.Index(item, "=")
					key := strings.TrimSpace(item[:sep])
					value := item[sep+1:]
					b.WriteString("      " + key + ": " + yamlQuote(value) + "\n")
				}
			} else {
				for _, item := range envs {
					b.WriteString("      - " + yamlQuote(item) + "\n")
				}
			}
		}
		writeList("volumes", svc.Volumes)
	}
	return b.String()
}

// looksLikeComposeTOML reports whether source uses TOML table syntax, which
// the guided YAML form cannot represent.
func looksLikeComposeTOML(source string) bool {
	for _, rawLine := range strings.Split(source, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[[") || (strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]")) {
			return true
		}
	}
	return false
}

// --- editor state ---

type composeEditorState struct {
	open     *ui.Signal[bool]
	mode     *ui.Signal[string]
	raw      *ui.Signal[string]
	services *ui.Signal[[]*composeServiceDraft]
	fileName *ui.Signal[string]
	hint     *ui.Signal[string]
	errMsg   *ui.Signal[string]
	saving   *ui.Signal[bool]
}

// newComposeEditorState seeds the editor from the loaded compose file. A file
// the guided form cannot represent opens in raw mode.
func newComposeEditorState(file composeFile) *composeEditorState {
	name := strings.TrimSpace(file.Name)
	if name == "" {
		name = "compose.yaml"
	}
	ed := &composeEditorState{
		open:     ui.NewSignal(true),
		mode:     ui.NewSignal(composeEditorGuided),
		raw:      ui.NewSignal(file.Content),
		services: ui.NewSignalFunc[[]*composeServiceDraft](nil, nil),
		fileName: ui.NewSignal(name),
		hint:     ui.NewSignal(""),
		errMsg:   ui.NewSignal(""),
		saving:   ui.NewSignal(false),
	}
	source := file.Content
	switch {
	case strings.TrimSpace(source) == "":
		ed.services.Set([]*composeServiceDraft{newComposeServiceDraft(composeServiceValues{Name: "app", Image: "nginx:alpine"})})
		ed.hint.Set("Add services below; Save writes the compose file to the project directory.")
	case strings.HasSuffix(strings.ToLower(name), ".toml") || looksLikeComposeTOML(source):
		ed.mode.Set(composeEditorRaw)
		ed.hint.Set("Editing the raw file. Compose features beyond the guided form live here.")
	default:
		if parsed, ok := parseComposeServices(source); ok {
			drafts := make([]*composeServiceDraft, 0, len(parsed))
			for _, svc := range parsed {
				drafts = append(drafts, newComposeServiceDraft(svc))
			}
			ed.services.Set(drafts)
			ed.hint.Set("Loaded " + pluralServices(len(drafts)) + " from " + name + ".")
		} else {
			ed.mode.Set(composeEditorRaw)
			ed.hint.Set("This file uses Compose features the guided form does not cover; edit it in raw mode.")
		}
	}
	return ed
}

func pluralServices(n int) string {
	if n == 1 {
		return "1 service"
	}
	return strconv.Itoa(n) + " services"
}

// composeEditorContent returns the text Save writes for the current mode.
func composeEditorContent(ed *composeEditorState) (string, error) {
	if ed.mode.Peek() == composeEditorRaw {
		content := ed.raw.Peek()
		if strings.TrimSpace(content) == "" {
			return "", errEmptyComposeFile
		}
		if !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		return content, nil
	}
	drafts := ed.services.Peek()
	if len(drafts) == 0 {
		return "", errNoComposeServices
	}
	values := composeServiceDraftValues(drafts)
	seen := map[string]bool{}
	for _, svc := range values {
		if !composeServiceNamePattern.MatchString(svc.Name) {
			return "", errInvalidComposeService
		}
		if seen[svc.Name] {
			return "", errDuplicateComposeService
		}
		seen[svc.Name] = true
		if strings.TrimSpace(svc.Image) == "" {
			return "", errEmptyComposeImage
		}
	}
	return buildComposeYAML(values), nil
}

// switchComposeEditorMode moves between guided and raw, keeping the text in
// step: guided -> raw renders the form, raw -> guided parses it and refuses
// when the file needs raw mode.
func switchComposeEditorMode(ed *composeEditorState, mode string) {
	if mode == ed.mode.Peek() {
		return
	}
	ed.errMsg.Set("")
	if mode == composeEditorRaw {
		drafts := ed.services.Peek()
		if len(drafts) > 0 {
			ed.raw.Set(buildComposeYAML(composeServiceDraftValues(drafts)))
		}
		ed.mode.Set(composeEditorRaw)
		ed.hint.Set("Editing the raw file. Compose features beyond the guided form live here.")
		return
	}
	parsed, ok := parseComposeServices(ed.raw.Peek())
	if !ok {
		ed.errMsg.Set("The guided form cannot represent this file; keep editing in raw mode.")
		return
	}
	drafts := make([]*composeServiceDraft, 0, len(parsed))
	for _, svc := range parsed {
		drafts = append(drafts, newComposeServiceDraft(svc))
	}
	ed.services.Set(drafts)
	ed.mode.Set(composeEditorGuided)
	ed.hint.Set("Loaded " + pluralServices(len(drafts)) + " from the raw file.")
}

func (ed *composeEditorState) addService() {
	next := append(append([]*composeServiceDraft(nil), ed.services.Peek()...), newComposeServiceDraft(composeServiceValues{}))
	ed.services.Set(next)
}

func (ed *composeEditorState) removeService(index int) {
	current := ed.services.Peek()
	if len(current) <= 1 || index < 0 || index >= len(current) {
		return
	}
	next := make([]*composeServiceDraft, 0, len(current)-1)
	next = append(next, current[:index]...)
	next = append(next, current[index+1:]...)
	ed.services.Set(next)
}

var (
	errEmptyComposeFile        = containerError("The compose file is empty.")
	errNoComposeServices       = containerError("Add at least one service.")
	errInvalidComposeService   = containerError("Service names must start with a letter or digit and use letters, digits, '_', '.' or '-'.")
	errDuplicateComposeService = containerError("Service names must be unique.")
	errEmptyComposeImage       = containerError("Every service needs an image.")
)

// --- editor dialog ---

// composeEditorDialog renders the guided/raw compose file editor.
func (a *App) composeEditorDialog(ds *composeDetailState) {
	ed := ds.editor.Get()
	if ed == nil {
		return
	}
	p := a.colors
	appDialog(ed.open, iui.DialogOptions{
		Title:     "Edit compose file",
		MaxWidth:  680,
		MaxHeight: 780,
		OnClose:   func() { ed.open.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			mode := ed.mode.Get()
			hint := ed.hint.Get()
			errMsg := ed.errMsg.Get()
			saving := ed.saving.Get()
			fileName := ed.fileName.Get()
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12))).Children(func() {
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
					ui.Text(fileName).Style(s.Of(
						s.Grow(1), s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface),
					))
					iui.Chip(ds.directory)
				})
				modeRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)))
				modeRow.Children(func() {
					guidedKind := iui.KindQuiet
					if mode == composeEditorGuided {
						guidedKind = iui.KindPrimary
					}
					iui.Button("Guided", iui.ButtonOptions{
						Kind: guidedKind, Size: iui.SizeSmall,
						OnClick: func() { switchComposeEditorMode(ed, composeEditorGuided) },
					})
					rawKind := iui.KindQuiet
					if mode == composeEditorRaw {
						rawKind = iui.KindPrimary
					}
					iui.Button("Raw YAML / TOML", iui.ButtonOptions{
						Kind: rawKind, Size: iui.SizeSmall,
						OnClick: func() { switchComposeEditorMode(ed, composeEditorRaw) },
					})
					ui.Box().Style(s.Grow(1))
				})
				if hint != "" {
					ui.Text(hint).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
					))
				}
				if mode == composeEditorRaw {
					raw := iui.TextArea(ed.raw, iui.FieldOptions{
						Label: "Compose file", Size: iui.FieldSmall,
						Placeholder: "services:\n  app:\n    image: nginx:alpine",
					})
					raw.Style(s.Width(s.Fill), s.MinHeight(280))
				} else {
					ui.Dynamic(func() {
						drafts := ed.services.Get()
						ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
							for index, svc := range drafts {
								index, svc := index, svc
								card := ui.Column().Style(s.Of(
									s.Width(s.Fill), s.Gap(8), s.Padding(10), s.Radius(iui.RadiusMark),
									s.Background(p.Container),
								))
								card.Children(func() {
									header := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)))
									header.Children(func() {
										ui.Text("Service " + strconv.Itoa(index+1)).Style(s.Of(
											s.Grow(1), s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold),
											s.TextColor(p.OnSurface),
										))
										if len(drafts) > 1 {
											iui.IconButton("Remove service "+strconv.Itoa(index+1), iui.CloseIcon, iui.ButtonOptions{
												Kind: iui.KindQuiet, Size: iui.SizeXSmall,
												OnClick: func() { ed.removeService(index) },
											})
										}
									})
									iui.TextField(svc.name, iui.FieldOptions{Label: "Service name", Size: iui.FieldSmall}).Style(s.Width(s.Fill))
									iui.TextField(svc.image, iui.FieldOptions{Label: "Image", Placeholder: "nginx:alpine", Size: iui.FieldSmall}).Style(s.Width(s.Fill))
									ports := iui.TextArea(svc.ports, iui.FieldOptions{Label: "Ports (one per line)", Placeholder: "8080:80", Size: iui.FieldSmall})
									ports.Style(s.Width(s.Fill), s.MinHeight(56))
									env := iui.TextArea(svc.environment, iui.FieldOptions{Label: "Environment (KEY=VALUE per line)", Placeholder: "APP_ENV=production", Size: iui.FieldSmall})
									env.Style(s.Width(s.Fill), s.MinHeight(56))
									volumes := iui.TextArea(svc.volumes, iui.FieldOptions{Label: "Volumes (one per line)", Placeholder: "/data:/data", Size: iui.FieldSmall})
									volumes.Style(s.Width(s.Fill), s.MinHeight(56))
								})
							}
							addRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center)))
							addRow.Children(func() {
								iui.Button("Add service", iui.ButtonOptions{
									Kind: iui.KindQuiet, Size: iui.SizeSmall,
									OnClick: func() { ed.addService() },
								})
							})
						})
					})
				}
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { ed.open.Set(false) },
					})
					iui.Button("Save compose file", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: saving,
						OnClick: func() { a.saveComposeEditor(ds) },
					})
				})
			})
		})
	})
}
