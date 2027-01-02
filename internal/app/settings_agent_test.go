package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"maidkit/internal/settings"
)

func TestPersonalityAgentDiscoveryReplacesFreeTextWithSelection(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/agents" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"id":"server-maid","name":"Server Maid","description":"Ops helper"},
			{"id":"code-reviewer","name":"Code Reviewer","description":"Reviews diffs"}
		]`))
	}))
	defer srv.Close()

	oldBase := personalityAgentsBaseURL
	personalityAgentsBaseURL = srv.URL
	t.Cleanup(func() { personalityAgentsBaseURL = oldBase })
	oldToken := personalityAccessToken
	personalityAccessToken = func(*App) (string, error) { return "test-token", nil }
	t.Cleanup(func() { personalityAccessToken = oldToken })

	app, tt := unlockedApp(t)
	app.openAuxPage("settings")
	app.settingsTab.Set("agent")
	tt.Frame()
	waitFor(t, tt, func() bool {
		return len(app.settingsExtras().personality.agents.Peek()) == 2
	}, "personality agents")
	waitFor(t, tt, func() bool { return tt.HasText("Server Maid") }, "discovered agent name")

	ext := app.settingsExtras()
	if ext.personality.err.Peek() != "" {
		t.Fatalf("personality discovery error: %q", ext.personality.err.Peek())
	}
	if requests != 1 {
		t.Fatalf("agent discovery requests = %d, want 1", requests)
	}

	// Selecting a discovered agent persists it and updates the trigger label.
	app.setPersonalityAgent("code-reviewer")
	tt.Frame()
	if got := app.prefs.Snapshot().AgentPersonalityAgent; got != "code-reviewer" {
		t.Fatalf("snapshot agent = %q", got)
	}
	if got := settings.Load(app.opts.Store).Snapshot().AgentPersonalityAgent; got != "code-reviewer" {
		t.Fatalf("persisted agent = %q", got)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Code Reviewer") }, "selected agent label")

	// Reopening the tab reuses the cached discovery result.
	app.settingsTab.Set("appearance")
	tt.Frame()
	app.settingsTab.Set("agent")
	tt.Frame()
	if requests != 1 {
		t.Fatalf("agent discovery refetched: %d", requests)
	}
}

func TestPersonalityAgentRowWorksWithoutDiscoveredAgents(t *testing.T) {
	oldToken := personalityAccessToken
	personalityAccessToken = func(*App) (string, error) { return "", nil }
	t.Cleanup(func() { personalityAccessToken = oldToken })

	app, tt := unlockedApp(t)
	app.openAuxPage("settings")
	app.settingsTab.Set("agent")
	tt.Frame()
	waitFor(t, tt, func() bool { return !app.settingsExtras().personality.loading.Peek() }, "agent discovery settle")
	if !tt.HasText("Personality agent") || !tt.HasText("server-maid") {
		t.Fatalf("personality selector missing fallback: %q", tt.Texts())
	}
	app.setPersonalityAgent("  ")
	if got := app.prefs.Snapshot().AgentPersonalityAgent; got != "server-maid" {
		t.Fatalf("blank agent did not fall back: %q", got)
	}
}

func TestPersonalityAgentOptionsIncludeStoredProviderAgents(t *testing.T) {
	oldToken := personalityAccessToken
	personalityAccessToken = func(*App) (string, error) { return "", nil }
	t.Cleanup(func() { personalityAccessToken = oldToken })

	app, _ := unlockedApp(t)
	if _, err := app.store.CreateAgentProvider(app.ctx,
		personalityProviderDisplayName, "token", personalityAgentsDefaultBaseURL,
		"server-maid", []string{"server-maid", "night-owl"}); err != nil {
		t.Fatalf("create personality provider: %v", err)
	}
	options := app.personalityAgentOptions()
	has := func(want string) bool {
		for _, option := range options {
			if option == want {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"server-maid", "night-owl"} {
		if !has(want) {
			t.Fatalf("personality options %v missing stored agent %q", options, want)
		}
	}
}
