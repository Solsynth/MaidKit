package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/ui"
)

func waitFor(t *testing.T, tt *ui.Tester, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts = %q", what, tt.Texts())
}

// fakeAgentServer returns an httptest server whose first completion asks to
// call create_snippet and whose second answers with final text. Requests are
// captured for assertions.
func fakeAgentServer(t *testing.T, toolCall string, finalText string) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		if stream, ok := body["stream"].(bool); ok && !stream {
			// Background conversation-title requests are not chat turns.
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":""}}]}`)
			return
		}
		requests = append(requests, body)
		w.Header().Set("Content-Type", "text/event-stream")
		if len(requests) == 1 && toolCall != "" {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"create_snippet\",\"arguments\":%q}}]}}]}\n\n", toolCall)
		} else {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", finalText)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

func addAgentTestServer(t *testing.T, application *App) {
	t.Helper()
	cred := model.NewPasswordCredential("pw")
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "prod", Host: "10.0.0.7", Port: 22, Username: "root",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
}

func createAgentTestProvider(t *testing.T, application *App, tt *ui.Tester, baseURL string) {
	t.Helper()
	tt.Click("Session actions")
	tt.Frame()
	if err := tt.Click("Agent chat"); err != nil {
		t.Fatalf("open agent: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Ask the agent") {
		t.Fatalf("agent page did not render: %q", tt.Texts())
	}
	if err := tt.Click("Add provider"); err != nil {
		t.Fatalf("open provider editor: %v", err)
	}
	tt.Frame()
	form := application.agent.providerForm.Peek()
	if form == nil {
		t.Fatal("provider form missing")
	}
	form.name.Set("Test LLM")
	form.baseURL.Set(baseURL)
	form.apiKey.Set("test-key")
	form.model.Set("test-model")
	tt.Frame()
	if err := tt.Click("Save provider"); err != nil {
		t.Fatalf("save provider: %v", err)
	}
	tt.Frame()
	if len(application.agentProviders.Peek()) != 1 || application.agent.providerSel.Peek() != "1" {
		t.Fatalf("providers=%+v sel=%q", application.agentProviders.Peek(), application.agent.providerSel.Peek())
	}
	if application.agent.model.Peek() != "test-model" {
		t.Fatalf("selected model = %q", application.agent.model.Peek())
	}
	if err := tt.Click("Chat"); err != nil {
		t.Fatalf("chat tab: %v", err)
	}
	tt.Frame()
}

func TestAgentProviderDialogAndChatToolApproval(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	server, requests := fakeAgentServer(t, `{"name":"Disk check","script":"df -h","safe_to_run":true}`, "The snippet is saved.")
	createAgentTestProvider(t, application, tt, server.URL)

	// Plain chat streaming: fake returns tool call first, so drive the loop.
	// Sent prompt reaches the request as the last message.
	application.agent.draft.Set("save a disk check snippet")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send: %v", err)
	}
	waitFor(t, tt, func() bool { return application.agent.pending.Peek() != nil }, "proposal")
	tt.Frame()
	if !tt.HasText("Create snippet") || !tt.HasText("Disk check") {
		t.Fatalf("proposal card missing: %q", tt.Texts())
	}
	if !tt.HasText("df -h") {
		t.Fatalf("proposal preview missing: %q", tt.Texts())
	}
	if got := application.agent.messages.Peek(); len(got) != 1 || got[0].Kind != agentUserMessage {
		t.Fatalf("messages = %d", len(got))
	}
	// Approve and wait for the continuation's final reply.
	if err := tt.Click("Approve and run"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	waitFor(t, tt, func() bool {
		return !application.agent.working.Peek() && application.agent.pending.Peek() == nil &&
			tt.HasText("The snippet is saved.")
	}, "final answer")
	tt.Frame()
	if !tt.HasText("The snippet is saved.") {
		t.Fatalf("final text missing: %q", tt.Texts())
	}
	snippets, _ := application.store.ListSnippets(application.ctx)
	if len(snippets) != 1 || snippets[0].Name != "Disk check" || snippets[0].Script != "df -h" {
		t.Fatalf("snippets = %+v", snippets)
	}
	// Two model requests: the initial prompt and the continuation with the tool result.
	if len(*requests) != 2 {
		t.Fatalf("requests = %d", len(*requests))
	}
	first := (*requests)[0]["messages"].([]any)
	if len(first) != 2 || first[1].(map[string]any)["role"] != "user" {
		t.Fatalf("first request messages = %+v", first)
	}
	second := (*requests)[1]["messages"].([]any)
	if len(second) != 4 {
		t.Fatalf("continuation messages = %d", len(second))
	}
	toolMsg := second[3].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_1" ||
		!strings.Contains(toolMsg["content"].(string), "Created snippet #1") {
		t.Fatalf("tool result = %+v", toolMsg)
	}
	// The conversation was persisted to the JSONL folder.
	files, _ := os.ReadDir(agentConversationsDir(application.opts.DataDir))
	if len(files) != 1 || files[0].Name() != "1.jsonl" {
		t.Fatalf("conversation files = %v", files)
	}
	raw, _ := os.ReadFile(filepath.Join(agentConversationsDir(application.opts.DataDir), "1.jsonl"))
	if !strings.Contains(string(raw), `"title":"save a disk check snippet"`) ||
		!strings.Contains(string(raw), "The snippet is saved.") {
		t.Fatalf("conversation file = %q", string(raw))
	}
	noUntracked(t, tt)
}

func TestAgentAutoReviewApprovesSafeActionAndDecline(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	application.setStringSetting(settings.KeyAgentRunPolicy, string(settings.RunAutoReview))
	server, _ := fakeAgentServer(t, `{"name":"Read only check","script":"uptime","safe_to_run":true}`, "Done automatically.")
	createAgentTestProvider(t, application, tt, server.URL)

	application.agent.draft.Set("run an uptime check")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send: %v", err)
	}
	// autoReview + safe_to_run runs the action without a click and finishes.
	waitFor(t, tt, func() bool {
		return !application.agent.working.Peek() && tt.HasText("Done automatically.")
	}, "auto-approved turn")
	tt.Frame()
	if application.agent.pending.Peek() != nil {
		t.Fatal("proposal should not have waited for approval")
	}
	if !tt.HasText("auto-approved") {
		t.Fatalf("tool card missing auto-approved mark: %q", tt.Texts())
	}

	// New conversation, ask for an unsafe action under alwaysAsk, then decline.
	server2, _ := fakeAgentServer(t, `{"name":"Unsafe","script":"rm -rf /tmp/x","safe_to_run":false}`, "unused")
	application.agent.newConversation()
	application.agent.providerSel.Set("1")
	application.agent.model.Set("test-model")
	// Point the provider at the new server.
	provider, _ := application.store.AgentProviderByID(application.ctx, 1)
	form := &agentProviderForm{
		id:   provider.ID,
		name: ui.NewSignal(provider.Name), baseURL: ui.NewSignal(server2.URL),
		apiKey: ui.NewSignal(""), model: ui.NewSignal(provider.Model),
		choices: ui.NewSignalFunc[[]string](nil, nil), fetching: ui.NewSignal(false),
		fetchError: ui.NewSignal(""), errorMsg: ui.NewSignal(""),
	}
	application.agent.providerForm.Set(form)
	application.agent.saveProvider()
	tt.Frame()
	application.agent.draft.Set("nuke temp dir")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send: %v", err)
	}
	waitFor(t, tt, func() bool { return application.agent.pending.Peek() != nil }, "proposal")
	tt.Frame()
	if err := tt.Click("Decline"); err != nil {
		t.Fatalf("decline: %v", err)
	}
	tt.Frame()
	if application.agent.pending.Peek() != nil || !tt.HasText("Action declined.") {
		t.Fatalf("decline did not close proposal: %q", tt.Texts())
	}
	if len(application.agent.context) == 0 || application.agent.context[len(application.agent.context)-1]["content"] != "Action declined." {
		t.Fatalf("declined context = %+v", application.agent.context)
	}
}

func TestAgentSkillAndMCPPanels(t *testing.T) {
	application, tt := unlockedApp(t)
	// Open the agent tab directly.
	application.openAgentTab()
	tt.Frame()
	if err := tt.Click("Skills"); err != nil {
		t.Fatalf("skills tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("No skills yet") {
		t.Fatalf("skills empty state missing: %q", tt.Texts())
	}
	if err := tt.Click("Add skill"); err != nil {
		t.Fatalf("add skill: %v", err)
	}
	tt.Frame()
	form := application.agent.skillForm.Peek()
	if form == nil {
		t.Fatal("skill form missing")
	}
	form.name.Set("Docker")
	form.description.Set("Container runbooks")
	form.content.Set("Always check `docker ps` first.")
	tt.Frame()
	if err := tt.Click("Save skill"); err != nil {
		t.Fatalf("save skill: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Docker") || !tt.HasText("Container runbooks") {
		t.Fatalf("skill not listed: %q", tt.Texts())
	}
	skills := application.agentSkills.Peek()
	if len(skills) != 1 || !skills[0].Enabled {
		t.Fatalf("skills = %+v", skills)
	}
	if err := tt.Click("MCP"); err != nil {
		t.Fatalf("mcp tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("No MCP servers yet") {
		t.Fatalf("mcp empty state missing: %q", tt.Texts())
	}
	if err := tt.Click("Add MCP server"); err != nil {
		t.Fatalf("add mcp: %v", err)
	}
	tt.Frame()
	mcpForm := application.agent.mcpForm.Peek()
	if mcpForm == nil {
		t.Fatal("mcp form missing")
	}
	mcpForm.name.Set("fs")
	mcpForm.command.Set("npx")
	mcpForm.args.Set("-y\n@modelcontextprotocol/server-filesystem\n/srv")
	mcpForm.env.Set("ROOT=/srv")
	tt.Frame()
	if err := tt.Click("Save MCP server"); err != nil {
		t.Fatalf("save mcp: %v", err)
	}
	tt.Frame()
	servers := application.agentMCPServers.Peek()
	if len(servers) != 1 || servers[0].Name != "fs" || len(servers[0].Arguments) != 3 || servers[0].Environment["ROOT"] != "/srv" {
		t.Fatalf("mcp servers = %+v", servers)
	}
	if !tt.HasText("@modelcontextprotocol/server-filesystem") {
		t.Fatalf("mcp server not listed: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestAgentLockResetsState(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	server, _ := fakeAgentServer(t, "", "hello")
	createAgentTestProvider(t, application, tt, server.URL)
	application.agent.draft.Set("hi")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send: %v", err)
	}
	waitFor(t, tt, func() bool { return !application.agent.working.Peek() && tt.HasText("hello") }, "reply")
	application.Lock()
	tt.Frame()
	if application.agent.providerSel.Peek() != "" || len(application.agent.messages.Peek()) != 0 {
		t.Fatalf("agent state survived lock: sel=%q msgs=%d", application.agent.providerSel.Peek(), len(application.agent.messages.Peek()))
	}
	// Unlock again: the provider and saved conversation come back.
	application.gatePassword.Set("pw")
	tt.Frame()
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	application.openAgentTab()
	tt.Frame()
	if len(application.agentProviders.Peek()) != 1 {
		t.Fatalf("providers after unlock = %d", len(application.agentProviders.Peek()))
	}
	if len(application.agent.history.Peek()) != 1 || application.agent.history.Peek()[0].Title != "hi" {
		t.Fatalf("history after unlock = %+v", application.agent.history.Peek())
	}
}

func TestAgentProviderFetchModels(t *testing.T) {
	application, tt := unlockedApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer fetch-key" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"zeta-model"},{"id":"alpha-model"}]}`)
	}))
	defer server.Close()
	application.openAgentTab()
	tt.Frame()
	if err := tt.Click("Add provider"); err != nil {
		t.Fatalf("add provider: %v", err)
	}
	tt.Frame()
	form := application.agent.providerForm.Peek()
	if form == nil {
		t.Fatal("provider form missing")
	}
	form.name.Set("Remote")
	form.baseURL.Set(server.URL)
	form.apiKey.Set("fetch-key")
	tt.Frame()
	if err := tt.Click("Fetch models"); err != nil {
		t.Fatalf("fetch models: %v", err)
	}
	waitFor(t, tt, func() bool { return len(form.choices.Peek()) == 2 }, "model catalog")
	tt.Frame()
	if form.fetchError.Peek() != "" {
		t.Fatalf("fetch error = %q", form.fetchError.Peek())
	}
	if form.model.Peek() != "alpha-model" {
		t.Fatalf("default fetched model = %q", form.model.Peek())
	}
	if err := tt.Click("Save provider"); err != nil {
		t.Fatalf("save provider: %v", err)
	}
	tt.Frame()
	providers := application.agentProviders.Peek()
	if len(providers) != 1 || providers[0].Model != "alpha-model" {
		t.Fatalf("providers = %+v", providers)
	}
	models, _ := application.store.ListAgentProviderModels(application.ctx, providers[0].ID)
	if len(models) != 2 {
		t.Fatalf("stored models = %+v", models)
	}
	if len(application.agent.modelChoices.Peek()) != 2 {
		t.Fatalf("model choices = %v", application.agent.modelChoices.Peek())
	}
}
