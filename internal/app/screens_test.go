package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"maidkit/internal/agent"
	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/ui"
)

// screenshotDir is where the generated Go-side UI screenshots land. The
// gallery only runs when MAIDKIT_SCREENSHOTS is set, so normal test runs stay
// fast and write nothing.
func screenshotDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "artifacts", "screens", "go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func saveScreenshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	// Let page transitions and scroll animations settle before the capture.
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	dir := screenshotDir(t)
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// TestScreenshotGallery renders the native workspace surfaces to PNG for
// visual comparison with the Flutter app's screenshot tests.
func TestScreenshotGallery(t *testing.T) {
	if os.Getenv("MAIDKIT_SCREENSHOTS") == "" {
		t.Skip("set MAIDKIT_SCREENSHOTS=1 to write UI screenshots")
	}
	application, tt := unlockedApp(t)
	cred := model.NewPasswordCredential("pw")
	server, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "prod-web", Host: "10.0.0.7", Port: 22, Username: "root",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "staging-db", Host: "10.0.0.9", Port: 22, Username: "deploy",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	provider, err := application.store.CreateAgentProvider(application.ctx,
		"OpenAI", "sk-test", "https://api.openai.com", "gpt-4o-mini",
		[]string{"gpt-4o", "gpt-4o-mini", "o3-mini"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateAgentSkill(application.ctx,
		"Docker runbooks", "Container conventions for production hosts",
		"1. Check `docker ps` before touching a container.\n2. Never run `docker system prune -a` without review.\n3. Record the image tag before a restart.", true); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateMCPServer(application.ctx, model.MCPServer{
		Name: "filesystem", Command: "npx",
		Arguments:   []string{"-y", "@modelcontextprotocol/server-filesystem", "/srv"},
		Environment: map[string]string{"NODE_ENV": "production"}, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Disk usage", Script: "df -h\n\ndu -sh /var/* 2>/dev/null | sort -h | tail",
		Tags: []string{"ops", "disk"}, Dangerous: false,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Restart nginx", Script: "systemctl restart nginx && systemctl status nginx --no-pager",
		Tags: []string{"web", "ops"}, Dangerous: true,
	}); err != nil {
		t.Fatal(err)
	}
	cred2, err := application.store.CreateCredential(application.ctx, "deploy-key",
		model.NewKeyCredential("-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----", ""))
	if err != nil {
		t.Fatal(err)
	}
	_ = cred2
	application.refreshData()
	application.notices.Set(nil)
	tt.Frame()

	saveScreenshot(t, tt, "dashboard")

	// Settings -> Agent.
	application.openAuxPage("settings")
	application.settingsTab.Set("agent")
	tt.Frame()
	saveScreenshot(t, tt, "settings_agent")

	// Agent empty state.
	application.openAgentTab()
	tt.Frame()
	saveScreenshot(t, tt, "agent_empty")

	// Agent conversation with transcript, tool card and pending proposal.
	st := application.agent
	st.appendMessage(agentUserMessage, "Check why nginx stopped answering on prod-web and restart it if the config is broken.")
	assistant := st.appendMessage(agentAssistantMessage,
		"nginx is inactive: the last reload failed on a bad `proxy_pass` upstream in `/etc/nginx/sites-enabled/shop.conf`.\n\nHere is what I found:\n\n- `nginx.service` is **failed**, not running\n- `nginx -t` reports `host not found in upstream \"payments.internal\"`\n\nI can restart nginx after checking the config, or read the site file first.")
	_ = assistant
	saveScreenshot(t, tt, "agent_conversation")
	st.appendToolMessage("Read file:\nworker_processes auto;\ninclude /etc/nginx/modules-enabled/*.conf;\n\nhttp {\n    upstream shop { server payments.internal:8080; }\n}", "/etc/nginx/nginx.conf")
	prop := &agent.Proposal{
		Kind:        agent.ActionCommand,
		Arguments:   map[string]any{"server_id": float64(server.ID), "command": "nginx -t && systemctl restart nginx", "safe_to_run": false},
		Explanation: "Checks the nginx configuration and, if it parses, restarts the service.",
		ToolCall:    agent.ToolCall{ID: "call_1", Type: "function", Function: agent.ToolFunction{Name: "run_command"}},
	}
	st.pending.Set(&pendingProposal{proposal: prop, serverName: server.Name})
	st.draft.Set("Check nginx on prod-web next time before restarting.")
	st.tickTranscript()
	saveScreenshot(t, tt, "agent_proposal")

	// Provider / skill / MCP manager panels.
	st.draft.Set("")
	st.pending.Set(nil)
	st.panel.Set("providers")
	tt.Frame()
	saveScreenshot(t, tt, "agent_providers")
	st.panel.Set("skills")
	tt.Frame()
	saveScreenshot(t, tt, "agent_skills")
	st.panel.Set("mcp")
	tt.Frame()
	saveScreenshot(t, tt, "agent_mcp")

	// Snippets and credentials library pages.
	application.openAuxPage("snippets")
	tt.Frame()
	saveScreenshot(t, tt, "snippets")
	application.openAuxPage("credentials")
	tt.Frame()
	saveScreenshot(t, tt, "credentials")

	// Server detail page with fixture-backed Services, Crontab and Firewall tabs.
	application.setBoolSetting(settings.KeyServerMetricsEnabled, false)
	application.openServerDetail(server)
	tt.Frame()
	detailSt := application.detailStateFor(server.ID)
	detailSt.exec = detailFixtureRunner(&detailCalls{})
	saveScreenshot(t, tt, "server_detail")
	for _, tab := range []struct{ label, key, name string }{
		{"Services", "systemd", "detail_services"},
		{"Crontab", "crontab", "detail_crontab"},
		{"Firewall", "firewall", "detail_firewall"},
	} {
		if err := tt.Click(tab.label); err != nil {
			t.Fatalf("detail tab %s: %v", tab.label, err)
		}
		waitFor(t, tt, func() bool { return detailSt.tab.Peek() == tab.key }, "detail tab "+tab.key)
		saveScreenshot(t, tt, tab.name)
	}

	// File manager against an in-process SFTP server with sample files.
	filesApp, filesTT := unlockedApp(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc", "nginx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc", "nginx", "nginx.conf"),
		[]byte("worker_processes auto;\nhttp {\n    include /etc/nginx/conf.d/*.conf;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("restart check\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sftpServer := startTestSFTP(t, root)
	addFileTestServer(t, filesApp, sftpServer)
	openFilesTabThroughUI(t, filesTT)
	waitFilesIdle(t, filesTT, filesApp, func() bool {
		return len(filesApp.fileManager.entries.Peek()) >= 2
	}, "file manager listing")
	filesApp.notices.Set(nil)
	saveScreenshot(t, filesTT, "files_listing")
	if err := filesTT.Click("notes.txt"); err != nil {
		t.Fatalf("open notes file: %v", err)
	}
	waitFiles(t, filesTT, filesApp, func() bool {
		ed := filesApp.fileManager.editor.Peek()
		return filesApp.fileManager.editorOpen.Peek() && ed != nil && !ed.loading.Peek()
	}, "file editor")
	saveScreenshot(t, filesTT, "files_editor")

	application.setStringSetting(settings.KeyAgentRunPolicy, string(settings.RunAutoReview))
	_ = provider
}
