package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
)

const (
	personalityAgentsDefaultBaseURL = "https://api.solian.app/personality"
	personalityProviderDisplayName  = "Solar Network Personality"
)

func isPersonalityAgentProvider(baseURL string) bool {
	return strings.TrimRight(strings.TrimSpace(baseURL), "/") == personalityAgentsDefaultBaseURL
}

// Seams for the PersonalityCore agent discovery; tests replace them.
var (
	personalityAgentsBaseURL = personalityAgentsDefaultBaseURL
	personalityAgentsHTTP    = func() *http.Client { return &http.Client{Timeout: 10 * time.Second} }
	personalityAccessToken   = func(a *App) (string, error) {
		if a == nil || a.cloud == nil || a.cloud.auth == nil || !a.cloud.signedIn.Peek() {
			return "", nil
		}
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		return a.cloud.auth.AccessToken(ctx)
	}
)

// loadPersonalityAgents discovers agents from the signed-in PersonalityCore
// service. It stays quiet on errors and keeps the selection usable with the
// default agent id.
func (a *App) loadPersonalityAgents() {
	ext := a.settingsExtras()
	st := &ext.personality
	if st.loaded || st.loading.Peek() {
		return
	}
	st.loading.Set(true)
	go func() {
		agents, tokenPresent, err := fetchPersonalityAgents(a)
		a.deliverUI(func() {
			st.loading.Set(false)
			if err != nil {
				st.err.Set(err.Error())
				return
			}
			if !tokenPresent {
				st.err.Set("")
				st.agents.Set(nil)
				return
			}
			st.err.Set("")
			st.agents.Set(agents)
			st.loaded = true
		})
	}()
}

func fetchPersonalityAgents(a *App) ([]personalityAgent, bool, error) {
	token, err := personalityAccessToken(a)
	if err != nil {
		return nil, false, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, false, nil
	}
	base := strings.TrimRight(strings.TrimSpace(personalityAgentsBaseURL), "/")
	if base == "" {
		base = personalityAgentsDefaultBaseURL
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/agents", nil)
	if err != nil {
		return nil, true, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := personalityAgentsHTTP().Do(req)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, true, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, true, fmt.Errorf("personality service: HTTP %d", resp.StatusCode)
	}
	var agents []personalityAgent
	if err := json.Unmarshal(body, &agents); err != nil {
		return nil, true, fmt.Errorf("personality service: invalid agent list")
	}
	out := make([]personalityAgent, 0, len(agents))
	for _, ag := range agents {
		ag.ID = strings.TrimSpace(ag.ID)
		ag.Name = strings.TrimSpace(ag.Name)
		ag.Description = strings.TrimSpace(ag.Description)
		if ag.ID != "" {
			out = append(out, ag)
		}
	}
	return out, true, nil
}

// setPersonalityAgent persists the selected PersonalityCore agent and keeps
// the agent workspace and Personality provider in sync.
func (a *App) setPersonalityAgent(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "server-maid"
	}
	if err := a.prefs.SetString(settings.KeyAgentPersonalityAgent, id); err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	if sig, ok := a.stringSigs[settings.KeyAgentPersonalityAgent]; ok {
		sig.Set(a.prefs.Snapshot().AgentPersonalityAgent)
	}
	a.settingChanged()
	if a.store != nil && a.agent != nil {
		a.refreshAgent()
	}
	a.ensurePersonalityProvider()
}

// personalityAgentOptions lists selectable PersonalityCore agents: discovered
// agents first, then agents already known to stored Personality providers, the
// current preference, and the default server-maid id.
func (a *App) personalityAgentOptions() []string {
	st := &a.settingsExtras().personality
	current := strings.TrimSpace(a.prefs.Snapshot().AgentPersonalityAgent)
	if current == "" {
		current = "server-maid"
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(st.agents.Peek())+4)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, ag := range st.agents.Peek() {
		add(ag.ID)
	}
	if a.store != nil {
		if providers, err := a.store.ListAgentProviders(a.ctx); err == nil {
			for _, provider := range providers {
				if !isPersonalityAgentProvider(provider.BaseURL) {
					continue
				}
				add(provider.Model)
				if models, err := a.store.ListAgentProviderModels(a.ctx, provider.ID); err == nil {
					for _, model := range models {
						add(model.Model)
					}
				}
			}
		}
	}
	add(current)
	add("server-maid")
	return out
}

// personalityAgentRow renders the discovered-agent selector in place of the
// old free-text personality agent identifier.
func (a *App) personalityAgentRow() func() {
	return func() {
		st := &a.settingsExtras().personality
		settingRow("Personality agent",
			"Agent that hosts the Solar Network personality. Default: server-maid.",
			func() {
				sig := a.stringSignal(settings.KeyAgentPersonalityAgent)
				options := a.personalityAgentOptions
				name := func(id string) string {
					for _, ag := range st.agents.Get() {
						if ag.ID == id {
							if ag.Name != "" {
								return ag.Name
							}
							return id
						}
					}
					return id
				}
				settingSelectDynamic(sig, options, name, "Personality agent", 240, func() {
					a.setPersonalityAgent(sig.Peek())
				})
			})
	}
}
