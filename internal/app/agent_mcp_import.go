package app

import (
	"fmt"
	"strings"

	"maidkit/internal/agent"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// agentMCPImportEntry is one parsed server shown in the import preview with
// its own include checkbox.
type agentMCPImportEntry struct {
	Server   agent.MCPConfigServer
	selected *ui.Signal[bool]
	Exists   bool
}

func (st *agentState) openMCPImport() {
	st.mcpImportText.Set("")
	st.mcpImportEntries.Set(nil)
	st.mcpImportErrors.Set(nil)
	st.mcpImportSummary.Set("")
	st.mcpImportOpen.Set(true)
}

func (st *agentState) closeMCPImport() {
	st.mcpImportOpen.Set(false)
	st.mcpImportText.Set("")
	st.mcpImportEntries.Set(nil)
	st.mcpImportErrors.Set(nil)
	st.mcpImportSummary.Set("")
}

func (st *agentState) parseMCPImport() {
	result := agent.ParseMCPConfigJSON(st.mcpImportText.Peek())
	existing := map[string]bool{}
	if st.a.store != nil {
		if servers, err := st.a.store.ListMCPServers(st.a.ctx); err == nil {
			for _, server := range servers {
				existing[server.Name] = true
			}
		}
	}
	entries := make([]*agentMCPImportEntry, 0, len(result.Servers))
	for _, draft := range result.Servers {
		entries = append(entries, &agentMCPImportEntry{
			Server:   draft,
			selected: ui.NewSignal(true),
			Exists:   existing[draft.Name],
		})
	}
	st.mcpImportEntries.Set(entries)
	st.mcpImportErrors.Set(result.Errors)
	st.mcpImportSummary.Set("")
}

func (st *agentState) selectAllMCPImport(selected bool) {
	for _, entry := range st.mcpImportEntries.Peek() {
		entry.selected.Set(selected)
	}
}

func (st *agentState) saveMCPImport() {
	if st.a.store == nil {
		return
	}
	var chosen []*agentMCPImportEntry
	for _, entry := range st.mcpImportEntries.Peek() {
		if entry.selected.Peek() {
			chosen = append(chosen, entry)
		}
	}
	if len(chosen) == 0 {
		st.mcpImportErrors.Set([]string{"Choose at least one server to import."})
		st.mcpImportSummary.Set("")
		return
	}
	current, err := st.a.store.ListMCPServers(st.a.ctx)
	if err != nil {
		st.mcpImportErrors.Set([]string{friendlyError(err)})
		return
	}
	byName := make(map[string]model.MCPServer, len(current))
	for _, server := range current {
		byName[server.Name] = server
	}
	added, updated := 0, 0
	var importErrors []string
	for _, entry := range chosen {
		draft := entry.Server
		arguments := append([]string(nil), draft.Arguments...)
		environment := make(map[string]string, len(draft.Environment))
		for key, value := range draft.Environment {
			environment[key] = value
		}
		if existing, ok := byName[draft.Name]; ok {
			if _, err := st.a.store.UpdateMCPServer(st.a.ctx, model.MCPServer{
				ID: existing.ID, Name: draft.Name, Command: draft.Command,
				Arguments: arguments, Environment: environment, Enabled: true,
			}); err != nil {
				importErrors = append(importErrors, draft.Name+": "+friendlyError(err))
				continue
			}
			st.dropMCPClient(existing.ID)
			updated++
			continue
		}
		if _, err := st.a.store.CreateMCPServer(st.a.ctx, model.MCPServer{
			Name: draft.Name, Command: draft.Command,
			Arguments: arguments, Environment: environment, Enabled: true,
		}); err != nil {
			importErrors = append(importErrors, draft.Name+": "+friendlyError(err))
			continue
		}
		added++
	}
	st.a.refreshAgent()
	var parts []string
	if added > 0 {
		parts = append(parts, fmt.Sprintf("Added %d servers", added))
	}
	if updated > 0 {
		parts = append(parts, fmt.Sprintf("Updated %d servers", updated))
	}
	st.mcpImportSummary.Set(strings.Join(parts, ", "))
	if len(importErrors) > 0 {
		errors := append(append([]string(nil), st.mcpImportErrors.Peek()...), importErrors...)
		st.mcpImportErrors.Set(errors)
	}
	if added+updated > 0 {
		st.a.notify(iui.ToneSuccess, fmt.Sprintf("Imported MCP servers: added %d, updated %d", added, updated))
	}
}

func (st *agentState) restartMCP(server model.MCPServer) {
	st.dropMCPClient(server.ID)
	st.a.notify(iui.ToneNeutral, "MCP server \""+server.Name+"\" will relaunch on next use")
}

func (a *App) agentMCPImportBody(st *agentState) {
	p := a.colors
	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text("Paste a VS Code (.vscode/mcp.json) or Claude Desktop style config. Every stdio server under \"servers\" or \"mcpServers\" can be added; existing servers with the same name are updated.").Style(
			s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
		)
		iui.TextArea(st.mcpImportText, iui.FieldOptions{
			Label:       "MCP config JSON",
			Placeholder: "{\n  \"servers\": {\n    \"filesystem\": {\n      \"command\": \"npx\",\n      \"args\": [\"-y\", \"@modelcontextprotocol/server-filesystem\", \"/srv\"],\n      \"env\": {\"API_KEY\": \"value\"}\n    }\n  }\n}",
		}).Style(s.Of(s.Width(s.Fill), s.MinHeight(180)))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			iui.Button("Parse config", iui.ButtonOptions{
				Kind: iui.KindNeutral, Size: iui.SizeSmall,
				OnClick: st.parseMCPImport,
			})
			ui.Dynamic(func() {
				entries := st.mcpImportEntries.Get()
				if len(entries) == 0 {
					return
				}
				iui.Button("Select all", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { st.selectAllMCPImport(true) },
				})
				iui.Button("Select none", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: func() { st.selectAllMCPImport(false) },
				})
				selected := 0
				for _, entry := range entries {
					if entry.selected.Get() {
						selected++
					}
				}
				ui.Text(fmt.Sprintf("%d of %d selected", selected, len(entries))).Style(
					s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint),
				)
			})
		})
		ui.Dynamic(func() {
			errors := st.mcpImportErrors.Get()
			if len(errors) == 0 {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for _, message := range errors {
					ui.Text(message).Style(
						s.FontSize(12), s.TextColor(p.Error), s.LineHeight(1.4),
					)
				}
			})
		})
		ui.Dynamic(func() {
			entries := st.mcpImportEntries.Get()
			if len(entries) == 0 {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for _, entry := range entries {
					item := entry
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Gap(10), s.Align(s.Center),
						s.Padding(8, 10), s.Radius(iui.RadiusMark), s.Background(p.ContainerLowest),
					))
					row.Children(func() {
						ui.Checkbox(item.selected, item.Server.Name)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(item.Server.Name).Style(
									s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
								)
								if item.Exists {
									iui.Chip("updates existing")
								}
							})
							command := item.Server.Command
							if len(item.Server.Arguments) > 0 {
								command += " " + strings.Join(item.Server.Arguments, " ")
							}
							ui.Text(command).Style(
								iui.MonoStyle, s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
								s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
							)
						})
					})
				}
			})
		})
		ui.Dynamic(func() {
			summary := st.mcpImportSummary.Get()
			if summary == "" {
				return
			}
			ui.Text(summary).Style(
				s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(p.Primary),
			)
		})
		dialogActions("Cancel", st.closeMCPImport, "Save servers", iui.TonePrimary, st.saveMCPImport, nil)
	})
}
