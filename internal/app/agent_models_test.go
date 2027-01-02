package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentProviderMultiModelManagementAndFetchMerge(t *testing.T) {
	application, tt := unlockedApp(t)
	fetchPath := ""
	fetchAuth := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetchPath = r.URL.Path
		fetchAuth = r.Header.Get("Authorization")
		fmt.Fprint(w, `{"data":[{"id":"zeta-fetched"},{"id":"gamma-fetched"}]}`)
	}))
	defer server.Close()
	application.openAgentTab()
	tt.Frame()
	if err := tt.Click("Add provider"); err != nil {
		t.Fatalf("add provider: %v", err)
	}
	tt.Frame()
	st := application.agent
	form := st.providerForm.Peek()
	if form == nil {
		t.Fatal("provider form missing")
	}
	form.name.Set("Multi")
	form.baseURL.Set(server.URL)
	form.apiKey.Set("multi-key")
	form.model.Set("existing-model")
	tt.Frame()

	// Add two models through the editor's add row.
	form.newModel.Set("beta")
	tt.Frame()
	if err := tt.Click("Add model"); err != nil {
		t.Fatalf("add beta: %v", err)
	}
	tt.Frame()
	form.newModel.Set("alpha")
	tt.Frame()
	if err := tt.Click("Add model"); err != nil {
		t.Fatalf("add alpha: %v", err)
	}
	tt.Frame()
	if got := strings.Join(form.choices.Peek(), "|"); got != "existing-model|beta|alpha" {
		t.Fatalf("choices after add = %q", got)
	}
	// A duplicate add is rejected with a note.
	form.newModel.Set("beta")
	tt.Frame()
	if err := tt.Click("Add model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("already in the list") {
		t.Fatalf("duplicate add feedback missing: %q", tt.Texts())
	}
	form.newModel.Set("")
	tt.Frame()

	// Fetching merges new ids into the catalog without dropping choices or
	// replacing the current/default model.
	st.fetchProviderModels()
	waitFor(t, tt, func() bool { return len(form.choices.Peek()) == 5 }, "merged models")
	tt.Frame()
	if fetchPath != "/v1/models" || fetchAuth != "Bearer multi-key" {
		t.Fatalf("fetch request = %q auth=%q", fetchPath, fetchAuth)
	}
	if got := strings.Join(form.choices.Peek(), "|"); got != "existing-model|beta|alpha|gamma-fetched|zeta-fetched" {
		t.Fatalf("merged choices = %q", got)
	}
	if form.model.Peek() != "existing-model" {
		t.Fatalf("fetch overwrote selected model: %q", form.model.Peek())
	}
	if form.fetchError.Peek() != "" {
		t.Fatalf("fetch error = %q", form.fetchError.Peek())
	}

	// Edit beta in place, make it the default, then remove alpha.
	if err := tt.Click("Edit model beta"); err != nil {
		t.Fatalf("edit model: %v", err)
	}
	tt.Frame()
	if form.editing.Peek() != "beta" {
		t.Fatalf("editing = %q", form.editing.Peek())
	}
	form.editValue.Set("beta-2")
	tt.Frame()
	if err := tt.Click("Save model"); err != nil {
		t.Fatalf("save model edit: %v", err)
	}
	tt.Frame()
	if strings.Contains(strings.Join(form.choices.Peek(), "|"), "beta|") {
		t.Fatalf("edited model still present: %v", form.choices.Peek())
	}
	if err := tt.Click("Set beta-2 as default"); err != nil {
		t.Fatalf("set default: %v", err)
	}
	tt.Frame()
	if form.model.Peek() != "beta-2" {
		t.Fatalf("default model = %q", form.model.Peek())
	}
	if err := tt.Click("Remove model alpha"); err != nil {
		t.Fatalf("remove model: %v", err)
	}
	tt.Frame()
	if strings.Contains(strings.Join(form.choices.Peek(), "|"), "alpha") {
		t.Fatalf("removed model still listed: %v", form.choices.Peek())
	}
	if err := tt.Click("Save provider"); err != nil {
		t.Fatalf("save provider: %v", err)
	}
	tt.Frame()
	providers := application.agentProviders.Peek()
	if len(providers) != 1 || providers[0].Model != "beta-2" {
		t.Fatalf("providers = %+v", providers)
	}
	rows, _ := application.store.ListAgentProviderModels(application.ctx, providers[0].ID)
	var stored []string
	for _, row := range rows {
		stored = append(stored, row.Model)
	}
	if got := strings.Join(stored, "|"); got != "beta-2|existing-model|gamma-fetched|zeta-fetched" {
		t.Fatalf("stored catalog = %q", got)
	}
	if application.agent.model.Peek() != "beta-2" {
		t.Fatalf("active model after save = %q", application.agent.model.Peek())
	}

	// Reopening the editor shows the persisted multi-model catalog.
	st.openProviderEditor(&providers[0])
	tt.Frame()
	reopened := st.providerForm.Peek()
	if got := strings.Join(reopened.choices.Peek(), "|"); got != "beta-2|existing-model|gamma-fetched|zeta-fetched" {
		t.Fatalf("reopened catalog = %q", got)
	}
	// Changing the provider default keeps an active chat on its still-valid
	// model; only chats without a model fall back to the provider default.
	st.useProviderModelDefault(reopened, "gamma-fetched")
	st.saveProvider()
	tt.Frame()
	providers = application.agentProviders.Peek()
	if len(providers) != 1 || providers[0].Model != "gamma-fetched" {
		t.Fatalf("providers after default change = %+v", providers)
	}
	if st.model.Peek() != "beta-2" {
		t.Fatalf("active model overwritten by provider default: %q", st.model.Peek())
	}
	noUntracked(t, tt)
}

func TestAgentProviderPresetFillsEndpointAndModels(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAgentTab()
	tt.Frame()
	st := application.agent
	st.openProviderEditor(nil)
	tt.Frame()
	form := st.providerForm.Peek()
	form.preset.Set("OpenRouter")
	st.applyProviderPreset(form)
	tt.Frame()
	if form.name.Peek() != "OpenRouter" || form.baseURL.Peek() != "https://openrouter.ai/api" {
		t.Fatalf("preset fields = %q %q", form.name.Peek(), form.baseURL.Peek())
	}
	if form.model.Peek() != "anthropic/claude-sonnet-4" {
		t.Fatalf("preset default = %q", form.model.Peek())
	}
	if len(form.choices.Peek()) != 3 {
		t.Fatalf("preset choices = %v", form.choices.Peek())
	}
	presets := presetModelsForProvider("OpenRouter", "https://example.test")
	if len(presets) != 3 {
		t.Fatalf("preset models = %v", presets)
	}
	noUntracked(t, tt)
}

func TestAgentConversationRestoresProviderAndModel(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	server, requests := fakeAgentServer(t, "", "ok")
	createAgentTestProvider(t, application, tt, server.URL)
	st := application.agent
	if err := application.store.AddAgentProviderModel(application.ctx, 1, "other-model"); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateAgentProvider(application.ctx, "Second", "second-key", server.URL, "second-model", []string{"second-model"}); err != nil {
		t.Fatal(err)
	}
	application.refreshAgent()
	tt.Frame()
	rows, _ := application.store.ListAgentProviderModels(application.ctx, 1)
	rowIDs := map[string]int64{}
	for _, row := range rows {
		rowIDs[row.Model] = row.ID
	}
	if rowIDs["test-model"] == 0 || rowIDs["other-model"] == 0 {
		t.Fatalf("model rows = %+v", rows)
	}

	// Conversation 1: provider 1 with a non-default model.
	st.providerSel.Set("1")
	st.onProviderSelected()
	st.model.Set("other-model")
	st.draft.Set("first prompt")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send first: %v", err)
	}
	waitFor(t, tt, func() bool { return !st.working.Peek() && tt.HasText("ok") }, "first reply")
	if len(*requests) < 1 || (*requests)[0]["model"] != "other-model" {
		t.Fatalf("first request = %+v", *requests)
	}
	raw, err := os.ReadFile(filepath.Join(agentConversationsDir(application.opts.DataDir), "1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), fmt.Sprintf(`"modelId":%d`, rowIDs["other-model"])) {
		t.Fatalf("conversation header missing model id: %q", string(raw))
	}

	// Conversation 2: provider 2 with its own default model.
	st.newConversation()
	st.providerSel.Set("2")
	st.onProviderSelected()
	st.draft.Set("second prompt")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send second: %v", err)
	}
	waitFor(t, tt, func() bool { return !st.working.Peek() && len(*requests) >= 2 }, "second reply")
	second := (*requests)[len(*requests)-1]
	if second["model"] != "second-model" {
		t.Fatalf("second model = %v", second["model"])
	}

	// Loading conversation 1 restores its provider and non-default model.
	st.loadConversation(1)
	tt.Frame()
	if st.providerSel.Peek() != "1" || st.model.Peek() != "other-model" {
		t.Fatalf("restored selection provider=%q model=%q", st.providerSel.Peek(), st.model.Peek())
	}
	st.draft.Set("third prompt")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send third: %v", err)
	}
	waitFor(t, tt, func() bool { return !st.working.Peek() && len(*requests) >= 3 }, "third reply")
	third := (*requests)[len(*requests)-1]
	if third["model"] != "other-model" {
		t.Fatalf("restored conversation model = %v", third["model"])
	}

	// Loading conversation 2 restores provider 2 and its default model.
	st.loadConversation(2)
	tt.Frame()
	if st.providerSel.Peek() != "2" || st.model.Peek() != "second-model" {
		t.Fatalf("restored conv2 provider=%q model=%q", st.providerSel.Peek(), st.model.Peek())
	}
	noUntracked(t, tt)
}

func TestAgentGhostConversationSkipsPersistence(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	server, _ := fakeAgentServer(t, "", "ghost reply")
	createAgentTestProvider(t, application, tt, server.URL)
	st := application.agent
	st.historyOpen.Set(true)
	tt.Frame()
	if err := tt.Click("Don't save this conversation"); err != nil {
		t.Fatalf("toggle ghost: %v", err)
	}
	tt.Frame()
	if !st.ghost.Peek() {
		t.Fatalf("ghost not enabled: %q", tt.Texts())
	}
	st.draft.Set("secret")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send ghost: %v", err)
	}
	waitFor(t, tt, func() bool { return !st.working.Peek() && tt.HasText("ghost reply") }, "ghost reply")
	if entries, _ := os.ReadDir(agentConversationsDir(application.opts.DataDir)); len(entries) != 0 {
		t.Fatalf("ghost conversation was persisted: %v", entries)
	}
	if err := tt.Click("Don't save this conversation"); err != nil {
		t.Fatalf("toggle ghost off: %v", err)
	}
	tt.Frame()
	if st.ghost.Peek() {
		t.Fatal("ghost stayed enabled")
	}
	entries, _ := os.ReadDir(agentConversationsDir(application.opts.DataDir))
	if len(entries) != 1 {
		t.Fatalf("conversation was not saved after leaving ghost mode: %v", entries)
	}
	noUntracked(t, tt)
}

func TestAgentProviderCatalogHelpers(t *testing.T) {
	merged := mergeProviderModelChoices([]string{"keep", "dup"}, []string{"dup", "fresh"}, "keep")
	if strings.Join(merged, "|") != "keep|dup|fresh" {
		t.Fatalf("merged = %v", merged)
	}
	merged = mergeProviderModelChoices(nil, nil, "manual")
	if strings.Join(merged, "|") != "manual" {
		t.Fatalf("manual merged = %v", merged)
	}
	if got := presetModelsForProvider("unknown", "https://api.openai.com/v1"); len(got) != 2 {
		t.Fatalf("preset by base url = %v", got)
	}
}
