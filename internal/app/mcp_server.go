package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"maidkit/internal/agent"
	"maidkit/internal/localmcp"
	"maidkit/internal/model"
	"maidkit/internal/settings"
	"maidkit/internal/store"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// Local MCP server lifecycle states shown in Settings.
const (
	localMCPStopped  = "stopped"
	localMCPWaiting  = "waiting"
	localMCPStarting = "starting"
	localMCPRunning  = "running"
	localMCPFailed   = "failed"
)

// maxMCPResultLength is the largest text handed to a calling agent, matching
// the Flutter server.
const maxMCPResultLength = 12000

// localMCPState is the observable state of the in-app local MCP server.
// Enabled reflects the stored preference even when binding failed, so the
// settings page can show the error and let the user pick another port.
type localMCPState struct {
	Enabled bool
	Port    int
	Status  string
	URL     string
	Error   string
}

// localMCP owns the server lifecycle. Preference and lock changes are
// reconciled on a serialized worker goroutine so binding and graceful
// shutdown never block the UI thread; signal writes come back through a.post.
type localMCP struct {
	a *App

	state     *ui.Signal[localMCPState]
	portInput *ui.Signal[string]
	portError *ui.Signal[string]

	gen        atomic.Int64
	ops        chan func()
	workerDone chan struct{}
	closeOnce  sync.Once

	// server is owned by the worker goroutine, never touched on the UI thread.
	server *localmcp.Server
}

func newLocalMCP(a *App) *localMCP {
	snap := a.prefs.Snapshot()
	status := localMCPStopped
	if snap.LocalMCPEnabled {
		// The vault starts locked; the server begins serving after unlock.
		status = localMCPWaiting
	}
	m := &localMCP{
		a: a,
		state: ui.NewSignal(localMCPState{
			Enabled: snap.LocalMCPEnabled,
			Port:    snap.LocalMCPPort,
			Status:  status,
			URL:     mcpEndpoint(snap.LocalMCPPort, "/sse"),
		}),
		portInput:  ui.NewSignal(strconv.Itoa(snap.LocalMCPPort)),
		portError:  ui.NewSignal(""),
		ops:        make(chan func(), 16),
		workerDone: make(chan struct{}),
	}
	go func() {
		defer close(m.workerDone)
		for fn := range m.ops {
			fn()
		}
	}()
	return m
}

func mcpEndpoint(port int, path string) string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
}

// settingChanged reacts to persisted preferences that affect the server.
func (m *localMCP) settingChanged(key string) {
	switch key {
	case settings.KeyLocalMCPEnabled:
		m.refresh()
	case settings.KeyLocalMCPPort:
		m.portInput.Set(strconv.Itoa(m.a.prefs.Snapshot().LocalMCPPort))
		m.portError.Set("")
		m.refresh()
	}
}

// refresh reconciles the running server with the stored preferences and the
// vault lock state. It must be called on the UI thread.
func (m *localMCP) refresh() {
	snap := m.a.prefs.Snapshot()
	enabled := snap.LocalMCPEnabled
	port := snap.LocalMCPPort
	unlocked := m.a.unlocked.Peek() && m.a.store != nil && m.a.vault != nil
	active := enabled && unlocked
	inactiveStatus := localMCPStopped
	if enabled {
		inactiveStatus = localMCPWaiting
	}
	gen := m.gen.Add(1)
	m.ops <- func() {
		if m.gen.Load() != gen {
			return
		}
		if !active {
			if m.server != nil {
				srv := m.server
				m.server = nil
				stopServer(srv)
			}
			m.postState(localMCPState{
				Enabled: enabled,
				Port:    port,
				Status:  inactiveStatus,
				URL:     mcpEndpoint(port, "/sse"),
			})
			return
		}
		if m.server != nil && m.server.Port() == port && m.server.Running() {
			m.postState(localMCPState{
				Enabled: true,
				Port:    m.server.Port(),
				Status:  localMCPRunning,
				URL:     mcpEndpoint(m.server.Port(), "/sse"),
			})
			return
		}
		if m.server != nil {
			srv := m.server
			m.server = nil
			stopServer(srv)
		}
		if m.gen.Load() != gen {
			return
		}
		m.postState(localMCPState{
			Enabled: true,
			Port:    port,
			Status:  localMCPStarting,
			URL:     mcpEndpoint(port, "/sse"),
		})
		srv := localmcp.NewServer(port, &localMCPExecutor{a: m.a})
		if err := srv.Start(); err != nil {
			if m.gen.Load() != gen {
				stopServer(srv)
				return
			}
			m.postState(localMCPState{
				Enabled: true,
				Port:    port,
				Status:  localMCPFailed,
				URL:     mcpEndpoint(port, "/sse"),
				Error:   err.Error(),
			})
			return
		}
		if m.gen.Load() != gen {
			stopServer(srv)
			return
		}
		m.server = srv
		m.postState(localMCPState{
			Enabled: true,
			Port:    srv.Port(),
			Status:  localMCPRunning,
			URL:     mcpEndpoint(srv.Port(), "/sse"),
		})
	}
}

func stopServer(srv *localmcp.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Stop(ctx)
}

func (m *localMCP) postState(st localMCPState) {
	m.a.post(func() { m.state.Set(st) })
}

// close stops the server and the lifecycle worker. Used by tests to release
// the port; the app itself keeps the worker for the window's lifetime.
func (m *localMCP) close() {
	m.closeOnce.Do(func() {
		m.gen.Add(1)
		done := make(chan struct{})
		m.ops <- func() {
			if m.server != nil {
				stopServer(m.server)
				m.server = nil
			}
			close(done)
		}
		<-done
		close(m.ops)
		<-m.workerDone
	})
}

// applyLocalMCPPort validates and persists the port field. Invalid input
// stays in the field with an inline error, as in the Flutter settings page.
func (a *App) applyLocalMCPPort() {
	raw := strings.TrimSpace(a.localMCP.portInput.Peek())
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1024 || port > 65535 {
		a.localMCP.portError.Set("Port must be a number between 1024 and 65535.")
		return
	}
	a.localMCP.portError.Set("")
	a.setIntSetting(settings.KeyLocalMCPPort, strconv.Itoa(port))
}

func localMCPStatusLabel(status string) string {
	switch status {
	case localMCPRunning:
		return "Running"
	case localMCPStarting:
		return "Starting…"
	case localMCPFailed:
		return "Failed"
	case localMCPWaiting:
		return "Waiting for vault unlock"
	default:
		return "Stopped"
	}
}

func localMCPStatusColor(status string) s.Color {
	switch status {
	case localMCPRunning:
		return iui.Success
	case localMCPFailed:
		return iui.Error
	default:
		return iui.Dim
	}
}

// localMCPSettingsPanel renders the Local MCP server section of Settings:
// the enable switch, live status with endpoints and errors, the port field
// and the review-mode selector.
func (a *App) localMCPSettingsPanel() {
	settingsRowsPanel(iui.PlugIcon, "Local MCP server",
		"Expose this vault's servers, snippets and skills to local MCP clients on 127.0.0.1. The server runs only while the vault is unlocked.",
		func() {
			settingRow("Enable local MCP server", "Listen on a loopback port for Model Context Protocol clients.", func() {
				sig := a.boolSignal(settings.KeyLocalMCPEnabled)
				sw := ui.Switch(sig, "")
				sw.Label("Enable local MCP server")
				sw.OnChange(func() { a.setBoolSetting(settings.KeyLocalMCPEnabled, sig.Peek()) })
			})
		},
		func() {
			settingRow("Server status", "Live status plus the SSE endpoint clients connect to and the /status URL.", func() {
				ui.Dynamic(func() {
					st := a.localMCP.state.Get()
					col := ui.Column().Style(s.Align(s.End), s.Gap(2), s.MaxWidth(360))
					col.Children(func() {
						ui.Text(localMCPStatusLabel(st.Status)).Style(
							s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(localMCPStatusColor(st.Status)),
						)
						ui.Text(st.URL).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Dim))
						ui.Text(mcpEndpoint(st.Port, "/status")).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint))
						if st.Error != "" {
							ui.Text(st.Error).Style(s.FontSize(11), s.TextColor(iui.Error), s.LineHeight(1.4))
						}
					})
				})
			})
		},
		func() {
			settingRow("MCP server port", "TCP port on 127.0.0.1 (1024–65535, default 8746). Press Enter to apply.", func() {
				col := ui.Column().Style(s.Align(s.End), s.Gap(3))
				col.Children(func() {
					field := iui.TextField(a.localMCP.portInput, iui.FieldOptions{
						Placeholder: "8746",
						Size:        iui.FieldXSmall,
					})
					field.Input.Label("MCP server port")
					field.Input.OnChange(func() { a.localMCP.portError.Set("") })
					field.Input.OnSubmit(func() { a.applyLocalMCPPort() })
					field.Style(s.Width(140))
					ui.Dynamic(func() {
						if msg := a.localMCP.portError.Get(); msg != "" {
							ui.Text(msg).Style(s.FontSize(11), s.TextColor(iui.Error))
						}
					})
				})
			})
		},
		a.selectRow(settings.KeyLocalMCPReviewMode, "MCP review mode",
			"How tools called over MCP are reviewed. This native port has no approval dialog: actions run only when the stored mode allows them without approval.",
			[]string{"alwaysAsk", "autoReview", "alwaysApprove"},
			[]string{"Always ask", "Auto review", "Always approve"}),
	)
}

// localMCPExecutor implements localmcp.Executor against the unlocked vault.
// It reuses the agent's SSH executor but enforces the stored MCP review mode
// itself: there is no approval dialog in the native port, so an action that
// would need approval returns a clear MCP tool error instead of running.
type localMCPExecutor struct{ a *App }

func (e *localMCPExecutor) ToolDefinitions() []localmcp.ToolDefinition {
	return localmcp.ToolDefinitions()
}

func (e *localMCPExecutor) Call(ctx context.Context, name string, arguments map[string]any, callerLabel string) (localmcp.ToolResult, error) {
	if e.a.store == nil || e.a.vault == nil {
		return localmcp.ToolResult{}, localmcp.ToolErrorf("The vault is locked.")
	}
	result, err := e.call(ctx, name, arguments)
	if err != nil {
		return localmcp.ToolResult{}, err
	}
	return truncateMCPResult(result), nil
}

func (e *localMCPExecutor) call(ctx context.Context, name string, arguments map[string]any) (localmcp.ToolResult, error) {
	a := e.a
	switch name {
	case "list_servers":
		servers, err := a.store.ListServers(ctx)
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		out := make([]map[string]any, 0, len(servers))
		for _, server := range servers {
			out = append(out, map[string]any{
				"id":       server.ID,
				"name":     server.Name,
				"host":     server.Host,
				"port":     server.Port,
				"username": server.Username,
			})
		}
		return mcpJSONResult(out)
	case "get_server":
		serverID, err := mcpIntArg(arguments, "server_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		server, err := a.store.ServerByID(ctx, serverID)
		if errors.Is(err, store.ErrNotFound) {
			return localmcp.ToolResult{}, localmcp.ToolErrorf("Unknown server_id: %d", serverID)
		}
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		tags := server.Tags
		if tags == nil {
			tags = []string{}
		}
		hasCredential := server.CredentialID != nil ||
			(server.EncryptedCredential != nil && *server.EncryptedCredential != "")
		hostKeyPinned := server.HostKeyFingerprint != nil && *server.HostKeyFingerprint != ""
		// Only non-secret metadata: never credentials, keys, passwords or
		// proxy secrets.
		return mcpJSONResult(map[string]any{
			"id":              server.ID,
			"name":            server.Name,
			"host":            server.Host,
			"port":            server.Port,
			"username":        server.Username,
			"connection_type": string(server.ConnectionType),
			"tags":            tags,
			"has_credential":  hasCredential,
			"host_key_pinned": hostKeyPinned,
		})
	case "list_snippets":
		snippets, err := a.store.ListSnippets(ctx)
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		out := make([]map[string]any, 0, len(snippets))
		for _, snippet := range snippets {
			out = append(out, map[string]any{"id": snippet.ID, "name": snippet.Name})
		}
		return mcpJSONResult(out)
	case "get_snippet":
		snippetID, err := mcpIntArg(arguments, "snippet_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		snippet, err := a.store.SnippetByID(ctx, snippetID)
		if errors.Is(err, store.ErrNotFound) {
			return localmcp.ToolResult{}, localmcp.ToolErrorf("Unknown snippet_id.")
		}
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		return localmcp.TextResult(fmt.Sprintf("Snippet #%d: %s\n\n%s", snippet.ID, snippet.Name, snippet.Script)), nil
	case "create_snippet":
		snippetName, err := mcpStringArg(arguments, "name")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		script, err := mcpStringArg(arguments, "script")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		if strings.TrimSpace(snippetName) == "" || strings.TrimSpace(script) == "" {
			return localmcp.ToolResult{}, localmcp.ToolErrorf("name and script are required.")
		}
		if err := e.requireApproval(agent.ActionCreateSnippet); err != nil {
			return localmcp.ToolResult{}, err
		}
		saved, err := a.store.CreateSnippet(ctx, model.Snippet{Name: snippetName, Script: script})
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		a.post(func() { a.refreshData() })
		return localmcp.TextResult(fmt.Sprintf("Created saved snippet #%d: %s", saved.ID, snippetName)), nil
	case "run_snippet":
		serverID, err := mcpIntArg(arguments, "server_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		snippetID, err := mcpIntArg(arguments, "snippet_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		snippet, err := a.store.SnippetByID(ctx, snippetID)
		if errors.Is(err, store.ErrNotFound) {
			return localmcp.ToolResult{}, localmcp.ToolErrorf("Unknown snippet_id.")
		}
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		if strings.TrimSpace(snippet.Script) == "" {
			return localmcp.ToolResult{}, localmcp.ToolErrorf("Snippet #%d is empty.", snippetID)
		}
		if err := e.requireApproval(agent.ActionRunSnippet); err != nil {
			return localmcp.ToolResult{}, err
		}
		text, err := e.runRemote(ctx, serverID, agent.ActionRunSnippet, arguments, snippet.Script)
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		return localmcp.TextResult(text), nil
	case "list_skills":
		skills, err := a.store.ListAgentSkills(ctx)
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		out := make([]map[string]any, 0, len(skills))
		for _, skill := range skills {
			out = append(out, map[string]any{
				"id":          skill.ID,
				"name":        skill.Name,
				"description": skill.Description,
				"enabled":     skill.Enabled,
			})
		}
		return mcpJSONResult(out)
	case "get_skill":
		skillID, err := mcpIntArg(arguments, "skill_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		skill, err := a.store.AgentSkillByID(ctx, skillID)
		if errors.Is(err, store.ErrNotFound) {
			return localmcp.ToolResult{}, localmcp.ToolErrorf("Unknown skill_id.")
		}
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		return localmcp.TextResult(fmt.Sprintf("Skill %q:\n\n%s", skill.Name, skill.Content)), nil
	case "get_review_mode":
		return mcpJSONResult(map[string]any{
			"mode": mcpReviewModeWire(a.prefs.Snapshot().LocalMCPReviewMode),
		})
	case "set_review_mode":
		rawMode, err := mcpStringArg(arguments, "mode")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		switch rawMode {
		case "always_ask", "auto_review", "always_approve":
			// Like Flutter, changing the review mode is never auto-approved;
			// there is no approval dialog in the native port.
			return localmcp.ToolResult{}, localmcp.ToolErrorf(
				"Approval is unavailable in the native port: changing the MCP review mode always requires user approval. Change it in Settings → Agent instead.",
			)
		default:
			return localmcp.ToolResult{}, localmcp.ToolErrorf(
				"Unknown review mode %q. Use one of: always_ask, auto_review, always_approve.", rawMode,
			)
		}
	case "run_command":
		serverID, err := mcpIntArg(arguments, "server_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		command, err := mcpStringArg(arguments, "command")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		if strings.TrimSpace(command) == "" {
			return localmcp.ToolResult{}, localmcp.ToolErrorf("command is required.")
		}
		if err := e.requireApproval(agent.ActionCommand); err != nil {
			return localmcp.ToolResult{}, err
		}
		text, err := e.runRemote(ctx, serverID, agent.ActionCommand, arguments, "")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		return localmcp.TextResult(text), nil
	case "read_file":
		serverID, err := mcpIntArg(arguments, "server_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		path, err := mcpStringArg(arguments, "path")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		if path == "" {
			return localmcp.ToolResult{}, localmcp.ToolErrorf("path is required.")
		}
		if err := e.requireApproval(agent.ActionReadFile); err != nil {
			return localmcp.ToolResult{}, err
		}
		text, err := e.runRemote(ctx, serverID, agent.ActionReadFile, arguments, "")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		return localmcp.TextResult(text), nil
	case "write_file":
		serverID, err := mcpIntArg(arguments, "server_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		if _, err := mcpStringArg(arguments, "path"); err != nil {
			return localmcp.ToolResult{}, err
		}
		if _, err := mcpStringArg(arguments, "content"); err != nil {
			return localmcp.ToolResult{}, err
		}
		if err := e.requireApproval(agent.ActionWriteFile); err != nil {
			return localmcp.ToolResult{}, err
		}
		text, err := e.runRemote(ctx, serverID, agent.ActionWriteFile, arguments, "")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		return localmcp.TextResult(text), nil
	case "delete_file":
		serverID, err := mcpIntArg(arguments, "server_id")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		if _, err := mcpStringArg(arguments, "path"); err != nil {
			return localmcp.ToolResult{}, err
		}
		if err := e.requireApproval(agent.ActionDeleteFile); err != nil {
			return localmcp.ToolResult{}, err
		}
		text, err := e.runRemote(ctx, serverID, agent.ActionDeleteFile, arguments, "")
		if err != nil {
			return localmcp.ToolResult{}, err
		}
		return localmcp.TextResult(text), nil
	default:
		return localmcp.ToolResult{}, localmcp.ToolErrorf("Unknown tool: %s", name)
	}
}

// requireApproval enforces the stored MCP review mode. The native port has
// no approval UI:
//   - alwaysApprove: actions run without approval.
//   - autoReview: only read_file (read-only) runs; everything else needs
//     approval and returns an error.
//   - alwaysAsk (default): every action needs approval and returns an error.
//
// A client-supplied safe_to_run argument is deliberately ignored so a remote
// caller cannot widen its own permissions.
func (e *localMCPExecutor) requireApproval(kind agent.ActionKind) error {
	mode := e.a.prefs.Snapshot().LocalMCPReviewMode
	switch mode {
	case settings.MCPAlwaysApprove:
		return nil
	case settings.MCPAutoReview:
		if kind == agent.ActionReadFile {
			return nil
		}
	}
	label := "Always ask"
	switch mode {
	case settings.MCPAutoReview:
		label = "Auto review"
	case settings.MCPAlwaysApprove:
		label = "Always approve"
	}
	return localmcp.ToolErrorf(
		"Approval is unavailable in the native port: this action needs user approval under the current MCP review mode (%s). Change the MCP review mode in Settings → Agent to Always approve to allow it without approval.",
		label,
	)
}

func (e *localMCPExecutor) runRemote(ctx context.Context, serverID int64, kind agent.ActionKind, arguments map[string]any, snippetScript string) (string, error) {
	a := e.a
	server, err := a.store.ServerByID(ctx, serverID)
	if errors.Is(err, store.ErrNotFound) {
		return "", localmcp.ToolErrorf("Unknown server_id: %d", serverID)
	}
	if err != nil {
		return "", err
	}
	if server.ConnectionType != model.ConnectionSSH {
		return "", localmcp.ToolErrorf("Server #%d is not an SSH server.", serverID)
	}
	conn, err := a.dialer().connect(ctx, server)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	executor := &agent.Executor{Conn: conn}
	return executor.Execute(ctx, &agent.Proposal{Kind: kind, Arguments: arguments}, snippetScript, agent.Sink{})
}

func mcpReviewModeWire(mode settings.LocalMCPReviewMode) string {
	switch mode {
	case settings.MCPAutoReview:
		return "auto_review"
	case settings.MCPAlwaysApprove:
		return "always_approve"
	default:
		return "always_ask"
	}
}

func mcpJSONResult(value any) (localmcp.ToolResult, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return localmcp.ToolResult{}, err
	}
	return localmcp.TextResult(string(data)), nil
}

func truncateMCPResult(result localmcp.ToolResult) localmcp.ToolResult {
	for i := range result.Content {
		if result.Content[i].Type != "text" {
			continue
		}
		runes := []rune(result.Content[i].Text)
		if len(runes) > maxMCPResultLength {
			result.Content[i].Text = string(runes[:maxMCPResultLength]) + "\n[output truncated]"
		}
	}
	return result
}

func mcpIntArg(arguments map[string]any, name string) (int64, error) {
	raw, ok := arguments[name]
	if !ok || raw == nil {
		return 0, localmcp.ToolErrorf("%s must be an integer.", name)
	}
	switch value := raw.(type) {
	case float64:
		if value != math.Trunc(value) {
			return 0, localmcp.ToolErrorf("%s must be an integer.", name)
		}
		return int64(value), nil
	case int:
		return int64(value), nil
	case int64:
		return value, nil
	case json.Number:
		n, err := value.Int64()
		if err != nil {
			return 0, localmcp.ToolErrorf("%s must be an integer.", name)
		}
		return n, nil
	default:
		return 0, localmcp.ToolErrorf("%s must be an integer.", name)
	}
}

func mcpStringArg(arguments map[string]any, name string) (string, error) {
	raw, ok := arguments[name]
	if !ok {
		return "", localmcp.ToolErrorf("%s must be a string.", name)
	}
	value, ok := raw.(string)
	if !ok {
		return "", localmcp.ToolErrorf("%s must be a string.", name)
	}
	return value, nil
}
