package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"maidkit/internal/agent"
	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

type agentMessageKind int

const (
	agentUserMessage agentMessageKind = iota
	agentAssistantMessage
	agentToolMessage
)

// agentMessage is one rendered chat entry. Its text lives in a signal so
// streaming tokens only redraw that message.
type agentMessage struct {
	ID               int
	Kind             agentMessageKind
	text             *ui.Signal[string]
	live             *ui.Signal[bool]
	prompting        *ui.Signal[bool]
	input            *ui.Signal[string]
	preview          string
	autoApproved     bool
	attachments      []agent.AgentAttachment
	mentions         []agent.AgentMention
	interactive      bool
	hasSavedPassword bool
}

// queuedPrompt is one message waiting behind the running turn.
type queuedPrompt struct {
	ID          int
	Text        string
	Attachments []agent.AgentAttachment
	Mentions    []agent.AgentMention
}

type pendingProposal struct {
	proposal   *agent.Proposal
	serverName string
}

type agentTurnContext struct {
	service *agent.Service
	opts    agent.ContextOptions
	base    []map[string]any
	ctx     context.Context
	gen     int
}

type agentProviderForm struct {
	id          int64
	name        *ui.Signal[string]
	baseURL     *ui.Signal[string]
	apiKey      *ui.Signal[string]
	model       *ui.Signal[string]
	choices     *ui.Signal[[]string]
	preset      *ui.Signal[string]
	presetModel *ui.Signal[string]
	newModel    *ui.Signal[string]
	editing     *ui.Signal[string]
	editValue   *ui.Signal[string]
	fetching    *ui.Signal[bool]
	fetchError  *ui.Signal[string]
	errorMsg    *ui.Signal[string]
}

type agentSkillForm struct {
	id          int64
	name        *ui.Signal[string]
	description *ui.Signal[string]
	content     *ui.Signal[string]
	enabled     *ui.Signal[bool]
	errorMsg    *ui.Signal[string]
}

type agentMCPForm struct {
	id       int64
	name     *ui.Signal[string]
	command  *ui.Signal[string]
	args     *ui.Signal[string]
	env      *ui.Signal[string]
	enabled  *ui.Signal[bool]
	errorMsg *ui.Signal[string]
}

// agentState holds the agent workspace's model: the conversation and its
// protocol history, streaming state, provider selection, MCP clients and the
// editor dialogs. All signal writes happen on the main thread.
type agentState struct {
	a *App

	conversations *agent.ConversationStore

	messages      *ui.Signal[[]*agentMessage]
	draft         *ui.Signal[string]
	working       *ui.Signal[bool]
	thinking      *ui.Signal[bool]
	pending       *ui.Signal[*pendingProposal]
	history       *ui.Signal[[]agent.ConversationSummary]
	status        *ui.Signal[string]
	attachments   *ui.Signal[[]agent.AgentAttachment]
	mentions      *ui.Signal[[]agent.AgentMention]
	queue         *ui.Signal[[]*queuedPrompt]
	meter         *ui.Signal[agent.AgentContextMeter]
	staticTokens  *ui.Signal[int]
	historyTokens *ui.Signal[int]

	mentionHighlight *ui.Signal[int]
	mentionDismissed *ui.Signal[string]

	attachOpen     *ui.Signal[bool]
	attachPath     *ui.Signal[string]
	attachError    *ui.Signal[string]
	editAttachOpen *ui.Signal[bool]
	editAttachIdx  int
	editAttachName *ui.Signal[string]
	editAttachText *ui.Signal[string]

	generatedTitle string
	titleRequested bool
	queueSeq       int
	draftLast      string
	restoringDraft bool

	cmdMu       sync.Mutex
	cmdSession  *agent.ExecutionSession
	cmdPassword string
	cmdCard     *agentMessage

	historyOpen *ui.Signal[bool]
	ghost       *ui.Signal[bool]
	panel       *ui.Signal[string] // "" chat | providers | skills | mcp

	providerSel  *ui.Signal[string]
	model        *ui.Signal[string]
	modelChoices *ui.Signal[[]string]

	transcriptTick *ui.Signal[int]
	scroll         *ui.ScrollState
	lastScrollTick int

	providerForm *ui.Signal[*agentProviderForm]
	providerOpen *ui.Signal[bool]
	skillForm    *ui.Signal[*agentSkillForm]
	skillOpen    *ui.Signal[bool]
	mcpForm      *ui.Signal[*agentMCPForm]
	mcpOpen      *ui.Signal[bool]

	mcpImportOpen    *ui.Signal[bool]
	mcpImportText    *ui.Signal[string]
	mcpImportEntries *ui.Signal[[]*agentMCPImportEntry]
	mcpImportErrors  *ui.Signal[[]string]
	mcpImportSummary *ui.Signal[string]

	conversationID int64
	gen            int
	seq            int
	streamMsg      *agentMessage
	turnCtx        *agentTurnContext
	context        []map[string]any
	pendingContext []map[string]any
	cancel         context.CancelFunc
	secrets        *agent.SecretRedactor

	mcpMu      sync.Mutex
	mcpClients map[int64]*agent.MCPClient
}

func newAgentState(a *App) *agentState {
	return &agentState{
		a:             a,
		conversations: agent.NewConversationStore(agentConversationsDir(a.opts.DataDir)),

		messages:      ui.NewSignalFunc[[]*agentMessage](nil, nil),
		draft:         ui.NewSignal(""),
		working:       ui.NewSignal(false),
		thinking:      ui.NewSignal(false),
		pending:       ui.NewSignal[*pendingProposal](nil),
		history:       ui.NewSignalFunc[[]agent.ConversationSummary](nil, nil),
		status:        ui.NewSignal(""),
		attachments:   ui.NewSignalFunc[[]agent.AgentAttachment](nil, nil),
		mentions:      ui.NewSignalFunc[[]agent.AgentMention](nil, nil),
		queue:         ui.NewSignalFunc[[]*queuedPrompt](nil, nil),
		meter:         ui.NewSignal(agent.AgentContextMeter{}),
		staticTokens:  ui.NewSignal(0),
		historyTokens: ui.NewSignal(0),

		mentionHighlight: ui.NewSignal(0),
		mentionDismissed: ui.NewSignal(""),
		attachOpen:       ui.NewSignal(false),
		attachPath:       ui.NewSignal(""),
		attachError:      ui.NewSignal(""),
		editAttachOpen:   ui.NewSignal(false),
		editAttachName:   ui.NewSignal(""),
		editAttachText:   ui.NewSignal(""),

		historyOpen: ui.NewSignal(false),
		ghost:       ui.NewSignal(false),
		panel:       ui.NewSignal(""),

		providerSel:  ui.NewSignal(""),
		model:        ui.NewSignal(""),
		modelChoices: ui.NewSignalFunc[[]string](nil, nil),

		transcriptTick: ui.NewSignal(0),
		scroll:         ui.NewScrollState(),

		providerForm: ui.NewSignal[*agentProviderForm](nil),
		providerOpen: ui.NewSignal(false),
		skillForm:    ui.NewSignal[*agentSkillForm](nil),
		skillOpen:    ui.NewSignal(false),
		mcpForm:      ui.NewSignal[*agentMCPForm](nil),
		mcpOpen:      ui.NewSignal(false),

		mcpImportOpen:    ui.NewSignal(false),
		mcpImportText:    ui.NewSignal(""),
		mcpImportEntries: ui.NewSignalFunc[[]*agentMCPImportEntry](nil, nil),
		mcpImportErrors:  ui.NewSignalFunc[[]string](nil, nil),
		mcpImportSummary: ui.NewSignal(""),

		secrets:    agent.NewSecretRedactor(),
		mcpClients: map[int64]*agent.MCPClient{},
	}
}

func agentConversationsDir(dataDir string) string {
	return filepath.Join(dataDir, "agent_conversations")
}

// --- app-level wiring ---

const (
	personalityBaseURL      = "https://api.solian.app/personality"
	personalityProviderName = "Solar Network Personality"
)

func isPersonalityProvider(p model.AgentProvider) bool {
	return strings.TrimRight(strings.TrimSpace(p.BaseURL), "/") == personalityBaseURL
}

// ensurePersonalityProvider keeps the built-in Solar Network Personality
// provider available whenever the user is signed in to Solarpass, mirroring
// Flutter's AgentRepository.ensurePersonalityProvider.
func (a *App) ensurePersonalityProvider() {
	if a == nil || a.store == nil || a.cloud == nil || a.cloud.auth == nil || !a.cloud.signedIn.Peek() {
		return
	}
	storeRef := a.store
	auth := a.cloud.auth
	agentID := "server-maid"
	if a.prefs != nil {
		if v := strings.TrimSpace(a.prefs.Snapshot().AgentPersonalityAgent); v != "" {
			agentID = v
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		token, err := auth.AccessToken(ctx)
		if err != nil || strings.TrimSpace(token) == "" {
			return
		}
		token = strings.TrimSpace(token)
		providers, err := storeRef.ListAgentProviders(ctx)
		if err != nil {
			return
		}
		var existing *model.AgentProvider
		for i := range providers {
			if isPersonalityProvider(providers[i]) {
				existing = &providers[i]
				break
			}
		}
		if existing == nil {
			if _, err := storeRef.CreateAgentProvider(
				ctx,
				personalityProviderName,
				token,
				personalityBaseURL,
				agentID,
				[]string{agentID},
			); err != nil {
				return
			}
		} else {
			if _, err := storeRef.UpdateAgentProvider(
				ctx,
				existing.ID,
				existing.Name,
				token,
				personalityBaseURL,
				existing.Model,
				nil,
			); err != nil {
				return
			}
			_ = storeRef.AddAgentProviderModel(ctx, existing.ID, agentID)
		}
		a.post(func() {
			if a.store == storeRef {
				a.refreshAgent()
			}
		})
	}()
}

// refreshAgent reloads the agent data from the vault and the conversation
// folder.
func (a *App) refreshAgent() {
	if a.agent == nil || a.store == nil {
		return
	}
	providers, _ := a.store.ListAgentProviders(a.ctx)
	skills, _ := a.store.ListAgentSkills(a.ctx)
	mcps, _ := a.store.ListMCPServers(a.ctx)
	a.agentProviders.Set(providers)
	a.agentSkills.Set(skills)
	a.agentMCPServers.Set(mcps)
	a.agent.reloadConversations()
	a.agent.syncSelection(providers)
}

// resetAgent cancels any running turn, closes MCP servers and forgets the
// agent workspace's transient state (used when the vault locks).
func (a *App) resetAgent() {
	st := a.agent
	if st == nil {
		return
	}
	st.gen++
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.closeAllMCP()
	st.messages.Set(nil)
	st.setDraft("")
	st.working.Set(false)
	st.thinking.Set(false)
	st.pending.Set(nil)
	st.status.Set("")
	st.panel.Set("")
	st.attachments.Set(nil)
	st.mentions.Set(nil)
	st.queue.Set(nil)
	st.meter.Set(agent.AgentContextMeter{})
	st.staticTokens.Set(0)
	st.historyTokens.Set(0)
	st.mentionHighlight.Set(0)
	st.mentionDismissed.Set("")
	st.attachOpen.Set(false)
	st.editAttachOpen.Set(false)
	st.generatedTitle = ""
	st.titleRequested = false
	st.cmdMu.Lock()
	st.cmdSession = nil
	st.cmdPassword = ""
	st.cmdCard = nil
	st.cmdMu.Unlock()
	st.historyList().Set(nil)
	st.providerOpen.Set(false)
	st.providerForm.Set(nil)
	st.skillOpen.Set(false)
	st.skillForm.Set(nil)
	st.mcpOpen.Set(false)
	st.mcpForm.Set(nil)
	st.mcpImportOpen.Set(false)
	st.mcpImportText.Set("")
	st.mcpImportEntries.Set(nil)
	st.mcpImportErrors.Set(nil)
	st.mcpImportSummary.Set("")
	st.ghost.Set(false)
	st.conversationID = 0
	st.context = nil
	st.pendingContext = nil
	st.streamMsg = nil
	st.turnCtx = nil
	if st.secrets != nil {
		st.secrets.Clear()
	}
	a.agentProviders.Set(nil)
	a.agentSkills.Set(nil)
	a.agentMCPServers.Set(nil)
	st.syncSelection(nil)
}

func (st *agentState) historyList() *ui.Signal[[]agent.ConversationSummary] {
	return st.history
}

// openAgentTab opens the agent workspace tab.
func (a *App) openAgentTab() {
	a.openAuxPage("agent")
}

// --- provider selection ---

func (st *agentState) syncSelection(providers []model.AgentProvider) {
	sel := st.providerSel.Peek()
	var current *model.AgentProvider
	for i := range providers {
		if strconv.FormatInt(providers[i].ID, 10) == sel {
			current = &providers[i]
			break
		}
	}
	if current == nil && len(providers) > 0 {
		current = &providers[0]
		st.providerSel.Set(strconv.FormatInt(current.ID, 10))
	}
	if current == nil {
		st.providerSel.Set("")
		st.modelChoices.Set(nil)
		st.model.Set("")
		return
	}
	st.loadProviderModels(*current, true)
}

func (st *agentState) loadProviderModels(provider model.AgentProvider, keepSelection bool) {
	if st.a.store == nil {
		return
	}
	rows, _ := st.a.store.ListAgentProviderModels(st.a.ctx, provider.ID)
	choices := make([]string, 0, len(rows)+1)
	seen := map[string]bool{}
	for _, row := range rows {
		name := strings.TrimSpace(row.Model)
		if name != "" && !seen[name] {
			seen[name] = true
			choices = append(choices, name)
		}
	}
	if provider.Model != "" && !seen[provider.Model] {
		choices = append([]string{provider.Model}, choices...)
		seen[provider.Model] = true
	}
	if isPersonalityProvider(provider) && st.a.prefs != nil {
		agentID := strings.TrimSpace(st.a.prefs.Snapshot().AgentPersonalityAgent)
		if agentID == "" {
			agentID = "server-maid"
		}
		if !seen[agentID] {
			choices = append([]string{agentID}, choices...)
			seen[agentID] = true
		}
	}
	st.modelChoices.Set(choices)
	selected := st.model.Peek()
	if !keepSelection || selected == "" || !containsString(choices, selected) {
		if provider.Model != "" {
			selected = provider.Model
		} else if len(choices) > 0 {
			selected = choices[0]
		} else {
			selected = ""
		}
	}
	st.model.Set(selected)
}

func containsString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

func (st *agentState) providerByID(id int64) (model.AgentProvider, bool) {
	for _, p := range st.a.agentProviders.Peek() {
		if p.ID == id {
			return p, true
		}
	}
	return model.AgentProvider{}, false
}

func (st *agentState) selectedProvider() (model.AgentProvider, bool) {
	id, err := strconv.ParseInt(st.providerSel.Peek(), 10, 64)
	if err != nil {
		return model.AgentProvider{}, false
	}
	return st.providerByID(id)
}

// onProviderSelected runs when the provider dropdown changes.
func (st *agentState) onProviderSelected() {
	id, err := strconv.ParseInt(st.providerSel.Peek(), 10, 64)
	if err != nil {
		return
	}
	provider, ok := st.providerByID(id)
	if !ok {
		return
	}
	st.model.Set(provider.Model)
	st.loadProviderModels(provider, false)
}

// --- conversations ---

func (st *agentState) reloadConversations() {
	if st.conversations == nil {
		return
	}
	list, _ := st.conversations.List()
	st.history.Set(list)
}

func (st *agentState) appendMessage(kind agentMessageKind, text string) *agentMessage {
	return st.pushMessage(st.newMessage(kind, text))
}

// appendToolMessage adds an action card. The preview is attached before the
// message is published because the transcript's keyed rows build as soon as
// the list changes.
func (st *agentState) appendToolMessage(text, preview string) *agentMessage {
	msg := st.newMessage(agentToolMessage, text)
	msg.preview = preview
	return st.pushMessage(msg)
}

func (st *agentState) newMessage(kind agentMessageKind, text string) *agentMessage {
	st.seq++
	return &agentMessage{
		ID:        st.seq,
		Kind:      kind,
		text:      ui.NewSignal(text),
		live:      ui.NewSignal(false),
		prompting: ui.NewSignal(false),
		input:     ui.NewSignal(""),
	}
}

func (st *agentState) pushMessage(msg *agentMessage) *agentMessage {
	next := append(append([]*agentMessage(nil), st.messages.Peek()...), msg)
	st.messages.Set(next)
	st.tickTranscript()
	return msg
}

func (st *agentState) tickTranscript() {
	st.transcriptTick.Set(st.transcriptTick.Peek() + 1)
}

func (st *agentState) newConversation() {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.gen++
	st.messages.Set(nil)
	st.setDraft("")
	st.pending.Set(nil)
	st.working.Set(false)
	st.thinking.Set(false)
	st.status.Set("")
	st.attachments.Set(nil)
	st.mentions.Set(nil)
	st.queue.Set(nil)
	st.mentionHighlight.Set(0)
	st.mentionDismissed.Set("")
	st.meter.Set(agent.AgentContextMeter{})
	st.staticTokens.Set(0)
	st.historyTokens.Set(0)
	st.generatedTitle = ""
	st.titleRequested = false
	st.cmdMu.Lock()
	st.cmdSession = nil
	st.cmdPassword = ""
	st.cmdCard = nil
	st.cmdMu.Unlock()
	st.conversationID = 0
	st.context = nil
	st.pendingContext = nil
	st.streamMsg = nil
	st.turnCtx = nil
	if st.secrets != nil {
		st.secrets.Clear()
	}
	st.tickTranscript()
}

func (st *agentState) loadConversation(id int64) {
	if st.working.Peek() {
		return
	}
	if st.conversations == nil {
		return
	}
	conv, err := st.conversations.Load(id)
	if err != nil || conv == nil {
		st.a.notify(iui.ToneDanger, "Could not open that conversation.")
		return
	}
	st.newConversation()
	st.ghost.Set(false)
	st.conversationID = conv.ID
	st.restoreConversationSelection(conv)
	for _, saved := range conv.Messages {
		kind := agentAssistantMessage
		switch saved.Role {
		case "user":
			kind = agentUserMessage
		case "tool":
			kind = agentToolMessage
		}
		msg := st.appendMessage(kind, saved.Text)
		msg.attachments = saved.Attachments
		msg.mentions = saved.Mentions
	}
	st.context = st.contextFromMessages()
	st.pendingContext = cloneContext(st.context)
	st.historyTokens.Set(agent.EstimateMessages(st.context))
	loadedTitle := strings.TrimSpace(conv.Title)
	if loadedTitle != "" && loadedTitle != "New conversation" {
		st.generatedTitle = loadedTitle
		st.titleRequested = true
	}
	st.panel.Set("")
}

func (st *agentState) contextFromMessages() []map[string]any {
	var context []map[string]any
	for _, msg := range st.messages.Peek() {
		text := msg.text.Peek()
		switch msg.Kind {
		case agentUserMessage:
			context = append(context, map[string]any{
				"role": "user", "content": agent.UserContent(text, msg.attachments, msg.mentions),
			})
		case agentToolMessage:
			context = append(context, map[string]any{
				"role": "assistant", "content": "Tool result from an earlier action:\n" + text,
			})
		default:
			context = append(context, map[string]any{"role": "assistant", "content": text})
		}
	}
	return context
}

// conversationTitle derives the fallback title from the opening user turn.
func (st *agentState) conversationTitle() string {
	if title := strings.TrimSpace(st.generatedTitle); title != "" {
		return title
	}
	title := ""
	for _, msg := range st.messages.Peek() {
		if msg.Kind != agentUserMessage {
			continue
		}
		title = strings.Join(strings.Fields(msg.text.Peek()), " ")
		if title == "" && len(msg.attachments) > 0 {
			title = msg.attachments[0].Name
		}
		break
	}
	if title == "" {
		title = "New conversation"
	}
	if runes := []rune(title); len(runes) > 48 {
		title = string(runes[:48]) + "…"
	}
	return title
}

func (st *agentState) persistConversation() {
	if st.conversations == nil || st.ghost.Peek() {
		return
	}
	msgs := st.messages.Peek()
	if len(msgs) == 0 {
		return
	}
	var saved []agent.ConversationMessage
	for _, msg := range msgs {
		text := msg.text.Peek()
		role := "assistant"
		switch msg.Kind {
		case agentUserMessage:
			role = "user"
		case agentToolMessage:
			role = "tool"
		}
		saved = append(saved, agent.ConversationMessage{
			Role: role, Text: text, Attachments: msg.attachments, Mentions: msg.mentions,
		})
	}
	title := st.conversationTitle()
	var providerID *int64
	if provider, ok := st.selectedProvider(); ok {
		id := provider.ID
		providerID = &id
	}
	id, err := st.conversations.Save(agent.ConversationDraft{
		Title:      title,
		Messages:   saved,
		ProviderID: providerID,
		ModelID:    st.selectedModelRowID(),
	}, st.conversationID)
	if err != nil {
		st.a.notify(iui.ToneDanger, "Could not save the conversation: "+err.Error())
		return
	}
	st.conversationID = id
	st.reloadConversations()
}

func (st *agentState) deleteConversation(id int64) {
	if st.conversations == nil {
		return
	}
	if st.conversationID == id {
		st.newConversation()
	}
	_ = st.conversations.Delete(id)
	st.reloadConversations()
}

// --- sending and streaming ---

func cloneContext(src []map[string]any) []map[string]any {
	if len(src) == 0 {
		return nil
	}
	out := make([]map[string]any, len(src))
	for i, message := range src {
		copied := make(map[string]any, len(message))
		for k, v := range message {
			copied[k] = v
		}
		out[i] = copied
	}
	return out
}

func reasoningEffort(setting string) string {
	if setting == "" || setting == settings.DefaultAgentReasoning {
		return ""
	}
	return setting
}

func (st *agentState) secretRedactorFor(cfg settings.Settings) *agent.SecretRedactor {
	if !cfg.AgentSecretRedaction {
		return nil
	}
	if st.secrets == nil {
		st.secrets = agent.NewSecretRedactor()
	}
	return st.secrets
}

func serverTargets(servers []model.Server) []agent.ServerTarget {
	out := make([]agent.ServerTarget, 0, len(servers))
	for _, srv := range servers {
		out = append(out, agent.ServerTarget{
			ID: srv.ID, Name: srv.Name, Host: srv.Host, Username: srv.Username,
		})
	}
	return out
}

func snippetTargets(snippets []model.Snippet) []agent.SnippetTarget {
	out := make([]agent.SnippetTarget, 0, len(snippets))
	for _, snippet := range snippets {
		out = append(out, agent.SnippetTarget{ID: snippet.ID, Name: snippet.Name})
	}
	return out
}

func skillTargets(skills []model.AgentSkill) []agent.SkillTarget {
	var out []agent.SkillTarget
	for _, skill := range skills {
		if !skill.Enabled {
			continue
		}
		out = append(out, agent.SkillTarget{
			ID: skill.ID, Name: skill.Name, Description: skill.Description,
		})
	}
	return out
}

func enabledMCPServers(servers []model.MCPServer) []model.MCPServer {
	var out []model.MCPServer
	for _, server := range servers {
		if server.Enabled {
			out = append(out, server)
		}
	}
	return out
}

func (st *agentState) setDraft(text string) {
	st.draftLast = text
	st.draft.Set(text)
}

func cloneAttachments(src []agent.AgentAttachment) []agent.AgentAttachment {
	if len(src) == 0 {
		return nil
	}
	return append([]agent.AgentAttachment(nil), src...)
}

func cloneMentions(src []agent.AgentMention) []agent.AgentMention {
	if len(src) == 0 {
		return nil
	}
	return append([]agent.AgentMention(nil), src...)
}

func hasSendableAttachment(attachments []agent.AgentAttachment) bool {
	for _, attachment := range attachments {
		if attachment.IsSendable() {
			return true
		}
	}
	return false
}

func hasFailedAttachment(attachments []agent.AgentAttachment) bool {
	for _, attachment := range attachments {
		if attachment.Error != "" {
			return true
		}
	}
	return false
}

// appendUserMessage adds a user turn with the attachments and mentions that
// rode with it.
func (st *agentState) appendUserMessage(text string, attachments []agent.AgentAttachment, mentions []agent.AgentMention) *agentMessage {
	msg := st.newMessage(agentUserMessage, text)
	msg.attachments = cloneAttachments(attachments)
	msg.mentions = cloneMentions(mentions)
	return st.pushMessage(msg)
}

// submit sends the draft, or queues it while a turn is in flight.
func (st *agentState) submit() {
	if st.working.Peek() {
		st.queuePrompt()
		return
	}
	st.send()
}

// queuePrompt queues the composer's draft behind the running turn.
func (st *agentState) queuePrompt() {
	if st.pending.Peek() != nil || len(st.a.servers.Peek()) == 0 {
		return
	}
	text := strings.TrimSpace(st.draft.Peek())
	attachments := cloneAttachments(st.attachments.Peek())
	if hasFailedAttachment(attachments) {
		return
	}
	if text == "" && !hasSendableAttachment(attachments) {
		return
	}
	mentions := agent.LiveMentions(text, st.mentions.Peek())
	st.queueSeq++
	item := &queuedPrompt{
		ID: st.queueSeq, Text: text,
		Attachments: attachments, Mentions: cloneMentions(mentions),
	}
	next := append(append([]*queuedPrompt(nil), st.queue.Peek()...), item)
	st.queue.Set(next)
	st.setDraft("")
	st.attachments.Set(nil)
	st.mentions.Set(nil)
	st.mentionDismissed.Set("")
}

// steerQueued moves a queued prompt to the front and cancels the active token
// so the next request starts as soon as the current turn unwinds.
func (st *agentState) steerQueued(index int) {
	queue := st.queue.Peek()
	if index < 0 || index >= len(queue) {
		return
	}
	item := queue[index]
	rest := append(append([]*queuedPrompt(nil), queue[:index]...), queue[index+1:]...)
	if st.working.Peek() {
		next := append([]*queuedPrompt{item}, rest...)
		st.queue.Set(next)
		if st.cancel != nil {
			st.cancel()
		}
		return
	}
	st.queue.Set(rest)
	st.launchPrompt(item.Text, item.Attachments, item.Mentions,
		agent.UserContent(item.Text, item.Attachments, item.Mentions))
}

func (st *agentState) removeQueued(index int) {
	queue := st.queue.Peek()
	if index < 0 || index >= len(queue) {
		return
	}
	next := append(append([]*queuedPrompt(nil), queue[:index]...), queue[index+1:]...)
	st.queue.Set(next)
}

// drainQueue starts the next queued prompt when no turn or proposal owns the
// chat.
func (st *agentState) drainQueue() {
	if st.working.Peek() || st.pending.Peek() != nil || len(st.a.servers.Peek()) == 0 {
		return
	}
	queue := st.queue.Peek()
	if len(queue) == 0 {
		return
	}
	item := queue[0]
	st.queue.Set(append([]*queuedPrompt(nil), queue[1:]...))
	st.launchPrompt(item.Text, item.Attachments, item.Mentions,
		agent.UserContent(item.Text, item.Attachments, item.Mentions))
}

// send submits the composer's draft as the next user turn.
func (st *agentState) send() {
	if st.working.Peek() || st.pending.Peek() != nil || st.panel.Peek() != "" {
		return
	}
	text := strings.TrimSpace(st.draft.Peek())
	attachments := cloneAttachments(st.attachments.Peek())
	if hasFailedAttachment(attachments) {
		return
	}
	if text == "" && !hasSendableAttachment(attachments) {
		return
	}
	mentions := agent.LiveMentions(text, st.mentions.Peek())
	content := agent.UserContent(text, attachments, mentions)
	if !st.launchPrompt(text, attachments, mentions, content) {
		return
	}
	st.setDraft("")
	st.attachments.Set(nil)
	st.mentions.Set(nil)
	st.mentionDismissed.Set("")
}

// launchPrompt validates the selected provider and servers and starts one
// turn. It reports whether the turn was started.
func (st *agentState) launchPrompt(displayText string, attachments []agent.AgentAttachment, mentions []agent.AgentMention, content any) bool {
	a := st.a
	provider, ok := st.selectedProvider()
	if !ok {
		st.status.Set("Add an AI provider to start chatting.")
		st.panel.Set("providers")
		return false
	}
	modelName := strings.TrimSpace(st.model.Peek())
	if modelName == "" {
		modelName = provider.Model
	}
	if modelName == "" {
		st.status.Set("Choose a model for this provider.")
		return false
	}
	servers := a.servers.Peek()
	if len(servers) == 0 {
		st.status.Set("Add a server before using the agent.")
		return false
	}
	apiKey, err := a.store.AgentProviderAPIKey(a.ctx, provider)
	if isPersonalityProvider(provider) && a.cloud != nil && a.cloud.auth != nil {
		if a.cloud.signedIn.Peek() {
			ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
			liveToken, tokenErr := a.cloud.auth.AccessToken(ctx)
			cancel()
			if tokenErr == nil && strings.TrimSpace(liveToken) != "" {
				apiKey = strings.TrimSpace(liveToken)
				err = nil
			}
		}
	}
	if err != nil {
		st.status.Set("Could not read the provider key: " + err.Error())
		return false
	}
	cfg := a.prefs.Snapshot()
	if isPersonalityProvider(provider) && strings.TrimSpace(cfg.AgentPersonalityAgent) != "" {
		modelName = strings.TrimSpace(cfg.AgentPersonalityAgent)
	}
	history := cloneContext(st.context)
	base := append(cloneContext(history), map[string]any{"role": "user", "content": content})
	opts := agent.ContextOptions{
		Servers:  serverTargets(servers),
		Snippets: snippetTargets(a.snippets.Peek()),
		Skills:   skillTargets(a.agentSkills.Peek()),
	}
	mcpServers := enabledMCPServers(a.agentMCPServers.Peek())

	service := &agent.Service{
		Config: agent.Config{
			ProviderID: provider.ID, ProviderName: provider.Name, APIKey: apiKey,
			BaseURL: provider.BaseURL, Model: modelName,
		},
		Client:              a.agentClient,
		Personality:         cfg.AgentPersonality,
		UILanguage:          "en",
		HideServerAddresses: cfg.HideServerAddresses,
		ReasoningEffort:     reasoningEffort(cfg.AgentReasoning),
		Secrets:             st.secretRedactorFor(cfg),
	}
	st.staticTokens.Set(service.EstimateStaticTokens(opts))
	st.historyTokens.Set(agent.EstimateMessages(history))

	st.appendUserMessage(displayText, attachments, mentions)
	st.status.Set("")
	st.working.Set(true)
	st.thinking.Set(true)
	st.streamMsg = nil
	st.pendingContext = cloneContext(base)

	gen := st.gen
	ctx, cancel := context.WithCancel(a.ctx)
	st.cancel = cancel
	go func() {
		tools, unavailable := st.gatherCapabilities(ctx, mcpServers)
		turnOpts := opts
		turnOpts.MCPTools = tools
		turnOpts.MCPUnavailable = unavailable
		static := service.EstimateStaticTokens(turnOpts)
		a.post(func() {
			if st.gen != gen {
				return
			}
			st.staticTokens.Set(static)
		})
		turn, reqErr := service.Request(ctx, turnOpts, content, history, func(text string) {
			a.post(func() {
				if st.gen != gen {
					return
				}
				st.streamAssistant(text)
			})
		})
		tc := agentTurnContext{service: service, opts: turnOpts, base: cloneContext(base), ctx: ctx, gen: gen}
		a.post(func() {
			if st.gen != gen {
				return
			}
			st.handleTurn(turn, reqErr, tc)
		})
	}()
	return true
}

// stop cancels the active request or command.
func (st *agentState) stop() {
	if st.cancel != nil {
		st.cancel()
	}
}

func (st *agentState) streamAssistant(text string) {
	st.thinking.Set(false)
	if st.streamMsg == nil {
		st.streamMsg = st.appendMessage(agentAssistantMessage, text)
	} else {
		st.streamMsg.text.Set(text)
	}
	st.tickTranscript()
}

func (st *agentState) recordCall(turn *agent.Turn) {
	if turn == nil {
		return
	}
	st.meter.Set(st.meter.Peek().Record(turn.Usage, turn.EstimatedPromptTokens))
}

// maybeGenerateTitle asks the provider for a topic title after the opening
// turn and saves it into the conversation header.
func (st *agentState) maybeGenerateTitle(turn *agent.Turn, tc agentTurnContext) {
	if st.titleRequested || turn == nil || tc.service == nil {
		return
	}
	var first *agentMessage
	for _, msg := range st.messages.Peek() {
		if msg.Kind == agentUserMessage {
			first = msg
			break
		}
	}
	if first == nil {
		return
	}
	st.titleRequested = true
	reply := turn.Text
	if strings.TrimSpace(reply) == "" && turn.Proposal != nil {
		reply = turn.Proposal.Title()
	}
	var names []string
	for _, attachment := range first.attachments {
		names = append(names, attachment.Name)
	}
	svc := *tc.service
	userPrompt := first.text.Peek()
	gen := st.gen
	a := st.a
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, agent.TitleTimeout)
		defer cancel()
		title := svc.GenerateConversationTitle(ctx, userPrompt, reply, names)
		if title == "" {
			return
		}
		a.post(func() {
			if st.gen != gen {
				return
			}
			st.generatedTitle = title
			st.persistConversation()
		})
	}()
}

func (st *agentState) updateHistoryTokens() {
	st.historyTokens.Set(agent.EstimateMessages(st.context))
}

func (st *agentState) handleTurn(turn *agent.Turn, err error, tc agentTurnContext) {
	st.thinking.Set(false)
	if err != nil {
		st.working.Set(false)
		st.cancel = nil
		st.streamMsg = nil
		st.pending.Set(nil)
		if errors.Is(err, context.Canceled) {
			st.appendMessage(agentAssistantMessage, "Interrupted.")
		} else {
			st.appendMessage(agentAssistantMessage, "Error: "+err.Error())
		}
		st.persistConversation()
		st.drainQueue()
		return
	}
	st.recordCall(turn)
	st.maybeGenerateTitle(turn, tc)
	copy := tc
	st.turnCtx = &copy
	if turn.Proposal != nil {
		st.streamMsg = nil
		st.pendingContext = cloneContext(tc.base)
		pending := &pendingProposal{proposal: turn.Proposal}
		if id, ok := turn.Proposal.ServerID(); ok {
			for _, srv := range st.a.servers.Peek() {
				if srv.ID == id {
					pending.serverName = srv.Name
					break
				}
			}
		}
		st.pending.Set(pending)
		st.persistConversation()
		policy := st.a.prefs.Snapshot().AgentRunPolicy
		if policy == settings.RunAlwaysApprove || (policy == settings.RunAutoReview && turn.Proposal.SafeToRun()) {
			st.approveProposal(true)
			return
		}
		st.working.Set(false)
		st.cancel = nil
		return
	}
	if st.streamMsg == nil && turn.Text != "" {
		st.appendMessage(agentAssistantMessage, turn.Text)
	} else if st.streamMsg != nil {
		st.streamMsg.text.Set(turn.Text)
	}
	st.streamMsg = nil
	st.context = append(cloneContext(tc.base), turn.Assistant)
	st.pendingContext = cloneContext(st.context)
	st.pending.Set(nil)
	st.working.Set(false)
	st.cancel = nil
	st.updateHistoryTokens()
	st.persistConversation()
	st.drainQueue()
}

// declineProposal records the user's refusal and closes the turn.
func (st *agentState) declineProposal() {
	if st.working.Peek() {
		return
	}
	st.pending.Set(nil)
	const declined = "Action declined."
	st.appendMessage(agentAssistantMessage, declined)
	base := cloneContext(st.pendingContext)
	st.context = append(base, map[string]any{"role": "assistant", "content": declined})
	st.pendingContext = cloneContext(st.context)
	st.updateHistoryTokens()
	st.persistConversation()
	st.drainQueue()
}

// approveProposal runs the pending action and continues the conversation with
// its result. autoApproved is true when the run policy approved it without a
// click.
func (st *agentState) approveProposal(autoApproved bool) {
	a := st.a
	pending := st.pending.Peek()
	if pending == nil || st.turnCtx == nil {
		return
	}
	prop := pending.proposal
	tc := *st.turnCtx
	st.pending.Set(nil)
	st.working.Set(true)
	st.thinking.Set(false)
	st.streamMsg = nil

	card := st.appendToolMessage(prop.Title()+":\n", prop.Detail())
	card.autoApproved = autoApproved
	card.interactive = prop.Kind == agent.ActionCommand
	card.prompting.Set(false)
	card.input.Set("")
	password := ""
	if card.interactive {
		password = st.commandSavedPassword(prop)
		card.hasSavedPassword = password != ""
	}
	card.live.Set(true)
	st.cmdMu.Lock()
	st.cmdCard = card
	st.cmdSession = nil
	st.cmdPassword = password
	st.cmdMu.Unlock()
	st.tickTranscript()

	history := cloneContext(st.pendingContext)
	gen := st.gen
	ctx, cancel := context.WithCancel(a.ctx)
	st.cancel = cancel
	interactive := prop.Kind == agent.ActionCommand
	sink := agent.Sink{
		Interactive: interactive,
		OnOutput: func(chunk string) {
			a.post(func() {
				if st.gen != gen {
					return
				}
				st.appendToolOutput(card, chunk)
			})
		},
		OnSession: func(session *agent.ExecutionSession) {
			if !interactive {
				return
			}
			st.cmdMu.Lock()
			if st.cmdCard == card {
				st.cmdSession = session
			}
			st.cmdMu.Unlock()
		},
	}
	go func() {
		result := st.executeProposal(ctx, prop, sink)
		a.post(func() {
			if st.gen != gen {
				return
			}
			card.text.Set(prop.Title() + ":\n" + result)
			card.live.Set(false)
			card.prompting.Set(false)
			st.cmdMu.Lock()
			if st.cmdCard == card {
				st.cmdSession = nil
				st.cmdPassword = ""
				st.cmdCard = nil
			}
			st.cmdMu.Unlock()
			st.tickTranscript()
		})
		if ctx.Err() != nil {
			cancelled := tc
			cancelled.ctx = ctx
			a.post(func() {
				if st.gen != gen {
					return
				}
				st.handleTurn(nil, ctx.Err(), cancelled)
			})
			return
		}
		turn, err := tc.service.ContinueAfterExecution(ctx, tc.opts, history, prop, result, func(text string) {
			a.post(func() {
				if st.gen != gen {
					return
				}
				st.streamAssistant(text)
			})
		})
		base := append(cloneContext(history), agent.ProposalAssistantMessage(prop), agent.ToolResultMessage(prop, result))
		next := agentTurnContext{service: tc.service, opts: tc.opts, base: base, ctx: ctx, gen: gen}
		a.post(func() {
			if st.gen != gen {
				return
			}
			st.handleTurn(turn, err, next)
		})
	}()
}

func (st *agentState) appendToolOutput(card *agentMessage, chunk string) {
	if card == nil || chunk == "" {
		return
	}
	current := card.text.Peek()
	if len(current) >= agent.MaxStreamedChars {
		return
	}
	if remaining := agent.MaxStreamedChars - len(current); len(chunk) > remaining {
		chunk = chunk[:remaining]
	}
	next := current + chunk
	card.text.Set(next)
	if card.interactive && card.hasSavedPassword {
		tail := next
		if len(tail) > 600 {
			tail = tail[len(tail)-600:]
		}
		plain := agent.SettleTerminalOutput(tail)
		lines := strings.Split(plain, "\n")
		last := ""
		if len(lines) > 0 {
			last = lines[len(lines)-1]
		}
		card.prompting.Set(sudoPromptArmed(last))
	}
	st.tickTranscript()
}

// commandSavedPassword returns the server's saved password for an explicit
// "send saved password" button. Only password credentials qualify, only when
// terminal_sudo_autofill_enabled is on, and the value is never sent without
// the user pressing that button.
func (st *agentState) commandSavedPassword(prop *agent.Proposal) string {
	if prop == nil || prop.Kind != agent.ActionCommand || st.a == nil || st.a.store == nil {
		return ""
	}
	if !st.a.prefs.Snapshot().SudoAutofill {
		return ""
	}
	serverID, ok := prop.ServerID()
	if !ok {
		return ""
	}
	server, err := st.a.store.ServerByID(st.a.ctx, serverID)
	if err != nil {
		return ""
	}
	cred, err := st.a.store.CredentialForServer(st.a.ctx, server)
	if err != nil || cred.Type != model.CredentialPassword || cred.Password == nil {
		return ""
	}
	return *cred.Password
}

// sendCommandInput writes one line to the running command's stdin.
func (st *agentState) sendCommandInput(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	st.cmdMu.Lock()
	session := st.cmdSession
	card := st.cmdCard
	st.cmdMu.Unlock()
	if session != nil {
		session.SendLine(line)
	}
	if card != nil {
		card.input.Set("")
		card.prompting.Set(false)
	}
}

// sendSavedPassword answers a sudo prompt with the server's saved password,
// only on this explicit action. Credentials are never sent automatically.
func (st *agentState) sendSavedPassword() {
	st.cmdMu.Lock()
	session := st.cmdSession
	password := st.cmdPassword
	card := st.cmdCard
	st.cmdMu.Unlock()
	if password == "" {
		return
	}
	if session != nil {
		session.SendLine(password)
	}
	if card != nil {
		card.prompting.Set(false)
	}
}

// stopActiveCommand terminates the running command without cancelling the turn.
func (st *agentState) stopActiveCommand() {
	st.cmdMu.Lock()
	session := st.cmdSession
	st.cmdMu.Unlock()
	if session != nil {
		session.Stop()
	}
}

func (st *agentState) executeProposal(ctx context.Context, prop *agent.Proposal, sink agent.Sink) string {
	result, err := st.runProposal(ctx, prop, sink)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "Stopped."
		}
		return fmt.Sprintf("Agent action failed: %v\nContinue and decide how to proceed.", err)
	}
	return result
}

func (st *agentState) runProposal(ctx context.Context, prop *agent.Proposal, sink agent.Sink) (string, error) {
	a := st.a
	switch prop.Kind {
	case agent.ActionCreateSnippet:
		name := strings.TrimSpace(prop.ArgString("name"))
		script := prop.ArgString("script")
		if name == "" || strings.TrimSpace(script) == "" {
			return "", errors.New("a snippet needs a name and script")
		}
		snippet, err := a.store.CreateSnippet(ctx, model.Snippet{Name: name, Script: script})
		if err != nil {
			return "", err
		}
		a.post(func() { st.a.refreshData() })
		return fmt.Sprintf("Created snippet #%d: %s", snippet.ID, name), nil
	case agent.ActionGetSkill:
		id, ok := prop.ArgInt("skill_id")
		if !ok {
			return "", errors.New("skill_id is required")
		}
		skill, err := a.store.AgentSkillByID(ctx, id)
		if err != nil {
			return "", fmt.Errorf("skill #%d was not found", id)
		}
		return agent.LimitOutput(fmt.Sprintf("Skill %q:\n\n%s", skill.Name, skill.Content)), nil
	case agent.ActionMCPToolCall:
		serverID, ok := prop.MCPServerID()
		if !ok {
			return "", errors.New("the MCP tool name has no server id")
		}
		server, err := a.store.MCPServerByID(ctx, serverID)
		if err != nil {
			return "", fmt.Errorf("MCP server #%d is not available", serverID)
		}
		client, err := st.mcpClientFor(server)
		if err != nil {
			return "", err
		}
		args := map[string]any{}
		for k, v := range prop.Arguments {
			if k != "safe_to_run" {
				args[k] = v
			}
		}
		result, err := client.CallTool(ctx, agent.BareToolName(prop.ToolCall.Function.Name), args)
		if err != nil {
			st.dropMCPClient(server.ID)
			return "", err
		}
		return agent.FormatMCPResult(result), nil
	case agent.ActionCommand, agent.ActionReadFile, agent.ActionWriteFile, agent.ActionDeleteFile, agent.ActionRunSnippet:
		serverID, ok := prop.ServerID()
		if !ok {
			return "", errors.New("server_id is required")
		}
		server, err := a.store.ServerByID(ctx, serverID)
		if err != nil {
			return "", fmt.Errorf("server #%d was not found", serverID)
		}
		script := ""
		if prop.Kind == agent.ActionRunSnippet {
			snippetID, ok := prop.ArgInt("snippet_id")
			if !ok {
				return "", errors.New("snippet_id is required")
			}
			snippet, err := a.store.SnippetByID(ctx, snippetID)
			if err != nil {
				return "", fmt.Errorf("snippet #%d was not found", snippetID)
			}
			if strings.TrimSpace(snippet.Script) == "" {
				return "", fmt.Errorf("snippet #%d is empty", snippetID)
			}
			script = snippet.Script
		}
		conn, err := a.dialer().connect(ctx, server)
		if err != nil {
			return "", err
		}
		defer conn.Close()
		executor := &agent.Executor{Conn: conn}
		return executor.Execute(ctx, prop, script, sink)
	default:
		return "", fmt.Errorf("unsupported action %s", prop.Kind)
	}
}

// gatherCapabilities connects enabled MCP servers and collects their tools.
// A broken server never blocks the chat: it is reported to the model instead.
func (st *agentState) gatherCapabilities(ctx context.Context, servers []model.MCPServer) ([]agent.MCPToolTarget, string) {
	var tools []agent.MCPToolTarget
	var unavailable []string
	for _, server := range servers {
		client, err := st.mcpClientFor(server)
		if err != nil {
			unavailable = append(unavailable, fmt.Sprintf("%s: %v", server.Name, err))
			continue
		}
		listCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defs, err := client.ListTools(listCtx)
		cancel()
		if err != nil {
			st.dropMCPClient(server.ID)
			unavailable = append(unavailable, fmt.Sprintf("%s: %v", server.Name, err))
			continue
		}
		for _, def := range defs {
			tools = append(tools, agent.MCPToolTarget{
				ServerID: server.ID, ServerName: server.Name, Name: def.Name,
				Description: def.Description, InputSchema: def.InputSchema,
			})
		}
	}
	return tools, strings.Join(unavailable, "\n")
}

func (st *agentState) mcpClientFor(server model.MCPServer) (*agent.MCPClient, error) {
	st.mcpMu.Lock()
	defer st.mcpMu.Unlock()
	if client, ok := st.mcpClients[server.ID]; ok {
		return client, nil
	}
	client, err := agent.LaunchMCP(server.Command, server.Arguments, server.Environment, "")
	if err != nil {
		return nil, err
	}
	st.mcpClients[server.ID] = client
	return client, nil
}

func (st *agentState) dropMCPClient(id int64) {
	st.mcpMu.Lock()
	client := st.mcpClients[id]
	delete(st.mcpClients, id)
	st.mcpMu.Unlock()
	if client != nil {
		_ = client.Close()
	}
}

func (st *agentState) closeAllMCP() {
	if st == nil {
		return
	}
	st.mcpMu.Lock()
	clients := st.mcpClients
	st.mcpClients = map[int64]*agent.MCPClient{}
	st.mcpMu.Unlock()
	for _, client := range clients {
		_ = client.Close()
	}
}

// --- composer attachments, mentions and context meter ---

func (st *agentState) addAttachment(attachment agent.AgentAttachment) {
	next := append(append([]agent.AgentAttachment(nil), st.attachments.Peek()...), attachment)
	st.attachments.Set(next)
}

func (st *agentState) addTextAttachment(text string) {
	if text == "" {
		return
	}
	st.addAttachment(agent.NewTextAttachment("Pasted text", text))
}

func (st *agentState) removeAttachment(index int) {
	list := st.attachments.Peek()
	if index < 0 || index >= len(list) {
		return
	}
	next := append(append([]agent.AgentAttachment(nil), list[:index]...), list[index+1:]...)
	st.attachments.Set(next)
}

func (st *agentState) openAttachDialog() {
	st.attachPath.Set("")
	st.attachError.Set("")
	st.attachOpen.Set(true)
}

func (st *agentState) cancelAttachDialog() {
	st.attachOpen.Set(false)
	st.attachError.Set("")
}

func (st *agentState) confirmAttachFile() {
	path := strings.TrimSpace(st.attachPath.Peek())
	if path == "" {
		st.attachError.Set("Enter a file path.")
		return
	}
	attachment := agent.ReadAttachment(filepath.Base(path), path, nil)
	st.addAttachment(attachment)
	st.attachOpen.Set(false)
	st.attachPath.Set("")
	st.attachError.Set("")
}

func (st *agentState) openEditAttachment(index int) {
	list := st.attachments.Peek()
	if index < 0 || index >= len(list) || list[index].IsImage {
		return
	}
	st.editAttachIdx = index
	st.editAttachName.Set(list[index].Name)
	st.editAttachText.Set(list[index].Content)
	st.editAttachOpen.Set(true)
}

func (st *agentState) cancelEditAttachment() {
	st.editAttachOpen.Set(false)
}

func (st *agentState) saveEditAttachment() {
	list := st.attachments.Peek()
	index := st.editAttachIdx
	if index >= 0 && index < len(list) && !list[index].IsImage {
		next := append([]agent.AgentAttachment(nil), list...)
		next[index] = next[index].CopyWith(st.editAttachText.Peek())
		st.attachments.Set(next)
	}
	st.editAttachOpen.Set(false)
}

func containsMention(mentions []agent.AgentMention, target agent.AgentMention) bool {
	for _, mention := range mentions {
		if mention == target {
			return true
		}
	}
	return false
}

func (st *agentState) addMention(mention agent.AgentMention) {
	if containsMention(st.mentions.Peek(), mention) {
		return
	}
	next := append(append([]agent.AgentMention(nil), st.mentions.Peek()...), mention)
	st.mentions.Set(next)
}

func (st *agentState) removeMention(index int) {
	list := st.mentions.Peek()
	if index < 0 || index >= len(list) {
		return
	}
	next := append(append([]agent.AgentMention(nil), list[:index]...), list[index+1:]...)
	st.mentions.Set(next)
}

// pruneMentions drops the chips whose @token was deleted from the draft.
func (st *agentState) pruneMentions() {
	list := st.mentions.Peek()
	if len(list) == 0 {
		return
	}
	text := st.draft.Peek()
	var live []agent.AgentMention
	changed := false
	for _, mention := range list {
		if agent.MentionPresent(text, mention) {
			live = append(live, mention)
		} else {
			changed = true
		}
	}
	if changed {
		st.mentions.Set(live)
	}
}

// handleDraftChange mirrors the Flutter composer's paste heuristic: one
// contiguous insertion at least PasteTextAttachmentChars long leaves the field
// and becomes a text attachment, while the message stays as written.
func (st *agentState) handleDraftChange(area *ui.TextAreaElement) {
	current := st.draft.Peek()
	previous := st.draftLast
	st.draftLast = current
	if st.restoringDraft {
		st.restoringDraft = false
		st.pruneMentions()
		return
	}
	if start, text, ok := insertedBlock(previous, current); ok &&
		len([]rune(text)) >= agent.PasteTextAttachmentChars {
		st.restoringDraft = true
		st.setDraft(previous)
		st.restoringDraft = false
		if area != nil {
			area.SetTextSelection(start, start)
		}
		st.addTextAttachment(text)
		return
	}
	st.pruneMentions()
}

// insertedBlock returns the one contiguous block after gained over before,
// with its rune start, or ok=false when the change was not a single insertion.
func insertedBlock(before, after string) (int, string, bool) {
	beforeRunes := []rune(before)
	afterRunes := []rune(after)
	if len(afterRunes) <= len(beforeRunes) {
		return 0, "", false
	}
	start := 0
	for start < len(beforeRunes) && beforeRunes[start] == afterRunes[start] {
		start++
	}
	suffix := 0
	for suffix < len(beforeRunes)-start &&
		suffix < len(afterRunes)-start &&
		beforeRunes[len(beforeRunes)-1-suffix] == afterRunes[len(afterRunes)-1-suffix] {
		suffix++
	}
	inserted := afterRunes[start : len(afterRunes)-suffix]
	if string(beforeRunes[:start])+string(inserted)+string(beforeRunes[start:]) != after {
		return 0, "", false
	}
	rebuilt := append([]rune{}, afterRunes[:start]...)
	rebuilt = append(rebuilt, afterRunes[start+len(inserted):]...)
	if string(rebuilt) != before {
		return 0, "", false
	}
	return start, string(inserted), true
}

func (st *agentState) mentionCandidates() []agent.AgentMention {
	cfg := st.a.prefs.Snapshot()
	return agent.MentionCandidates(
		serverTargets(st.a.servers.Peek()),
		snippetTargets(st.a.snippets.Peek()),
		skillTargets(st.a.agentSkills.Peek()),
		cfg.HideServerAddresses,
	)
}

type mentionToken struct {
	Start int
	End   int
	Query string
}

func mentionTokenKey(token mentionToken) string {
	return strconv.Itoa(token.Start) + ":" + token.Query
}

// mentionTokenAt reads the @token under the caret. The caret has to sit at the
// end of the token so moving back into an earlier word does not reopen a menu.
func (st *agentState) mentionTokenAt(area *ui.TextAreaElement) (mentionToken, bool) {
	if area == nil || area.Composing() {
		return mentionToken{}, false
	}
	start, end := area.TextSelection()
	if start < 0 || start != end {
		return mentionToken{}, false
	}
	runes := []rune(st.draft.Peek())
	caret := start
	if caret > len(runes) {
		caret = len(runes)
	}
	begin := caret
	for begin > 0 && !agent.IsMentionSpace(runes[begin-1]) {
		begin--
	}
	if begin >= caret || runes[begin] != '@' {
		return mentionToken{}, false
	}
	query := string(runes[begin+1 : caret])
	if strings.Contains(query, "@") {
		return mentionToken{}, false
	}
	return mentionToken{Start: begin, End: caret, Query: query}, true
}

func (st *agentState) mentionMatches(token mentionToken) []agent.AgentMention {
	if st.mentionDismissed.Peek() == mentionTokenKey(token) {
		return nil
	}
	existing := st.mentions.Peek()
	query := strings.ToLower(token.Query)
	var matches []agent.AgentMention
	for _, candidate := range st.mentionCandidates() {
		if containsMention(existing, candidate) {
			continue
		}
		if query != "" &&
			!strings.Contains(strings.ToLower(candidate.Name), query) &&
			!strings.Contains(strings.ToLower(candidate.Detail), query) {
			continue
		}
		matches = append(matches, candidate)
		if len(matches) >= 7 {
			break
		}
	}
	return matches
}

func (st *agentState) acceptMention(mention agent.AgentMention, token mentionToken, area *ui.TextAreaElement) {
	replacement := mention.Token() + " "
	if area != nil {
		area.ReplaceText(token.Start, token.End, replacement)
	}
	st.addMention(mention)
	st.mentionDismissed.Set("")
	st.mentionHighlight.Set(0)
}

// handleComposerKey claims the keys the mention menu and Enter-to-send need.
// OnTextKey is not called while an input method composes, so the IME keeps its
// Enter, arrows, Tab and Escape.
func (st *agentState) handleComposerKey(k ui.TextKey, area *ui.TextAreaElement) bool {
	if area == nil {
		return false
	}
	if token, ok := st.mentionTokenAt(area); ok {
		matches := st.mentionMatches(token)
		if len(matches) > 0 {
			switch k.Key {
			case ui.KeyUp, ui.KeyDown:
				step := 1
				if k.Key == ui.KeyUp {
					step = -1
				}
				next := (st.mentionHighlight.Peek() + step) % len(matches)
				if next < 0 {
					next += len(matches)
				}
				st.mentionHighlight.Set(next)
				return true
			case ui.KeyEscape:
				st.mentionDismissed.Set(mentionTokenKey(token))
				return true
			case ui.KeyEnter, ui.KeyTab:
				highlight := st.mentionHighlight.Peek()
				if highlight < 0 || highlight >= len(matches) {
					highlight = 0
				}
				st.acceptMention(matches[highlight], token, area)
				return true
			}
		}
	}
	if k.Key == ui.KeyEnter && k.Mods&ui.Shift == 0 {
		st.submit()
		return true
	}
	return false
}

// currentContextUsage folds the static system/tool count, the conversation
// history and the draft into the meter's next-request count.
func (st *agentState) currentContextUsage() agent.AgentContextMeter {
	meter := st.meter.Get()
	draft := st.draft.Get()
	attachments := st.attachments.Get()
	mentions := agent.LiveMentions(draft, st.mentions.Get())
	content := agent.UserContent(draft, attachments, mentions)
	tokens := st.staticTokens.Get() + st.historyTokens.Get() +
		agent.EstimateMessageTokens(map[string]any{"role": "user", "content": content})
	return meter.WithTokens(tokens)
}

func (st *agentState) selectedModelName() string {
	name := strings.TrimSpace(st.model.Get())
	if name != "" {
		return name
	}
	if provider, ok := st.selectedProvider(); ok {
		return provider.Model
	}
	return ""
}

// contextMeterLabel renders the compact footer meter, or "" when empty.
func (st *agentState) contextMeterLabel() string {
	usage := st.currentContextUsage()
	if usage.IsEmpty() {
		return ""
	}
	window, known := agent.ContextWindow(st.selectedModelName())
	count := "~" + agent.FormatTokenCount(usage.Tokens)
	var parts []string
	if known && window > 0 {
		percent := agent.FormatTokenPercent(float64(usage.Tokens) / float64(window))
		parts = append(parts, count+" / "+agent.FormatTokenCount(window)+" ("+percent+")")
	} else {
		parts = append(parts, count+" tokens")
	}
	if usage.TotalTokens > 0 {
		prefix := ""
		if usage.EstimatedTotals {
			prefix = "~"
		}
		parts = append(parts, prefix+agent.FormatTokenCount(usage.TotalTokens)+" spent")
	}
	if usage.Runs > 0 {
		noun := "runs"
		if usage.Runs == 1 {
			noun = "run"
		}
		parts = append(parts, fmt.Sprintf("%d %s", usage.Runs, noun))
	}
	if usage.EstimatedTotals {
		parts = append(parts, "estimated")
	} else if usage.Runs > 0 {
		parts = append(parts, "reported")
	}
	return strings.Join(parts, " · ")
}

// --- provider editor ---

func (st *agentState) openProviderEditor(provider *model.AgentProvider) {
	form := &agentProviderForm{
		name:        ui.NewSignal(""),
		baseURL:     ui.NewSignal(""),
		apiKey:      ui.NewSignal(""),
		model:       ui.NewSignal(""),
		choices:     ui.NewSignalFunc[[]string](nil, nil),
		preset:      ui.NewSignal(""),
		presetModel: ui.NewSignal(""),
		newModel:    ui.NewSignal(""),
		editing:     ui.NewSignal(""),
		editValue:   ui.NewSignal(""),
		fetching:    ui.NewSignal(false),
		fetchError:  ui.NewSignal(""),
		errorMsg:    ui.NewSignal(""),
	}
	if provider != nil {
		form.id = provider.ID
		form.name.Set(provider.Name)
		form.baseURL.Set(provider.BaseURL)
		form.model.Set(provider.Model)
		rows, _ := st.a.store.ListAgentProviderModels(st.a.ctx, provider.ID)
		var choices []string
		for _, row := range rows {
			if row.Model != "" {
				choices = append(choices, row.Model)
			}
		}
		if provider.Model != "" && !containsString(choices, provider.Model) {
			choices = append([]string{provider.Model}, choices...)
		}
		form.choices.Set(choices)
	}
	st.providerForm.Set(form)
	st.providerOpen.Set(true)
}

func (st *agentState) saveProvider() {
	form := st.providerForm.Peek()
	if form == nil {
		return
	}
	models := form.choices.Peek()
	modelName := strings.TrimSpace(form.model.Peek())
	var saved model.AgentProvider
	var err error
	if form.id == 0 {
		saved, err = st.a.store.CreateAgentProvider(st.a.ctx,
			form.name.Peek(), form.apiKey.Peek(), form.baseURL.Peek(), modelName, models)
	} else {
		saved, err = st.a.store.UpdateAgentProvider(st.a.ctx, form.id,
			form.name.Peek(), form.apiKey.Peek(), form.baseURL.Peek(), modelName, models)
	}
	if err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	desired := append([]string{modelName}, models...)
	if err := st.reconcileProviderModels(saved.ID, desired); err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	st.providerOpen.Set(false)
	st.providerForm.Set(nil)
	st.a.refreshAgent()
	selectedID := strconv.FormatInt(saved.ID, 10)
	wasSelected := st.providerSel.Peek() == selectedID
	previousModel := strings.TrimSpace(st.model.Peek())
	st.providerSel.Set(selectedID)
	if wasSelected && previousModel != "" && containsString(desired, previousModel) {
		st.model.Set(previousModel)
		st.loadProviderModels(saved, true)
	} else {
		st.model.Set(saved.Model)
		st.loadProviderModels(saved, false)
	}
	st.a.notify(iui.ToneSuccess, "Saved provider \""+saved.Name+"\"")
}

func (st *agentState) fetchProviderModels() {
	form := st.providerForm.Peek()
	if form == nil || form.fetching.Peek() {
		return
	}
	form.fetchError.Set("")
	form.fetching.Set(true)
	baseURL := form.baseURL.Peek()
	key := strings.TrimSpace(form.apiKey.Peek())
	a := st.a
	ctx := a.ctx
	if key == "" && form.id != 0 {
		if existing, ok := st.providerByID(form.id); ok {
			if stored, err := a.store.AgentProviderAPIKey(ctx, existing); err == nil {
				key = stored
			}
		}
	}
	go func() {
		models, err := a.agentClient.FetchModels(ctx, baseURL, key)
		a.post(func() {
			if st.providerForm.Peek() != form {
				return
			}
			form.fetching.Set(false)
			if err != nil {
				form.fetchError.Set(err.Error())
				return
			}
			current := strings.TrimSpace(form.model.Peek())
			merged := mergeProviderModelChoices(form.choices.Peek(), models, current)
			form.choices.Set(merged)
			if current == "" && len(models) > 0 {
				form.model.Set(models[0])
			}
		})
	}()
}

func (st *agentState) deleteProvider(provider model.AgentProvider) {
	a := st.a
	server := provider
	a.openConfirm("Delete provider?", "\""+server.Name+"\" and its model list will be removed from this vault. The API key is erased with it.", "Delete provider", iui.ToneDanger, func() {
		if err := a.store.DeleteAgentProvider(a.ctx, server.ID); err != nil {
			a.notify(iui.ToneDanger, friendlyError(err))
			return
		}
		a.confirmOpen.Set(false)
		a.refreshAgent()
		a.notify(iui.ToneSuccess, "Provider \""+server.Name+"\" deleted")
	})
}

// --- skill editor ---

func (st *agentState) openSkillEditor(skill *model.AgentSkill) {
	form := &agentSkillForm{
		name:        ui.NewSignal(""),
		description: ui.NewSignal(""),
		content:     ui.NewSignal(""),
		enabled:     ui.NewSignal(true),
		errorMsg:    ui.NewSignal(""),
	}
	if skill != nil {
		form.id = skill.ID
		form.name.Set(skill.Name)
		form.description.Set(skill.Description)
		form.content.Set(skill.Content)
		form.enabled.Set(skill.Enabled)
	}
	st.skillForm.Set(form)
	st.skillOpen.Set(true)
}

func (st *agentState) saveSkill() {
	form := st.skillForm.Peek()
	if form == nil {
		return
	}
	name := form.name.Peek()
	description := form.description.Peek()
	content := form.content.Peek()
	enabled := form.enabled.Peek()
	var err error
	var saved model.AgentSkill
	if form.id == 0 {
		saved, err = st.a.store.CreateAgentSkill(st.a.ctx, name, description, content, enabled)
	} else {
		saved, err = st.a.store.UpdateAgentSkill(st.a.ctx, form.id, name, description, content, enabled)
	}
	if err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	st.skillOpen.Set(false)
	st.skillForm.Set(nil)
	st.a.refreshAgent()
	st.a.notify(iui.ToneSuccess, "Saved skill \""+saved.Name+"\"")
}

func (st *agentState) setSkillEnabled(id int64, enabled bool) {
	if err := st.a.store.SetAgentSkillEnabled(st.a.ctx, id, enabled); err != nil {
		st.a.notify(iui.ToneDanger, friendlyError(err))
		return
	}
	st.a.refreshAgent()
}

func (st *agentState) deleteSkill(skill model.AgentSkill) {
	a := st.a
	target := skill
	a.openConfirm("Delete skill?", "\""+target.Name+"\" will no longer be available to the agent.", "Delete skill", iui.ToneDanger, func() {
		if err := a.store.DeleteAgentSkill(a.ctx, target.ID); err != nil {
			a.notify(iui.ToneDanger, friendlyError(err))
			return
		}
		a.confirmOpen.Set(false)
		a.refreshAgent()
		a.notify(iui.ToneSuccess, "Skill \""+target.Name+"\" deleted")
	})
}

// --- MCP server editor ---

func formatEnv(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, key+"="+env[key])
	}
	return strings.Join(lines, "\n")
}

func parseEnv(raw string) (map[string]string, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		var decoded map[string]json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
			return nil, fmt.Errorf("environment must be a JSON object or KEY=VALUE lines")
		}
		env := make(map[string]string, len(decoded))
		for key, raw := range decoded {
			var text string
			if err := json.Unmarshal(raw, &text); err == nil {
				env[key] = text
				continue
			}
			env[key] = strings.TrimSpace(string(raw))
		}
		return env, nil
	}
	env := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("environment line %q must be KEY=VALUE", line)
		}
		env[key] = strings.TrimSpace(value)
	}
	return env, nil
}

func parseArguments(raw string) []string {
	var args []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			args = append(args, line)
		}
	}
	return args
}

func (st *agentState) openMCPEditor(server *model.MCPServer) {
	form := &agentMCPForm{
		name:     ui.NewSignal(""),
		command:  ui.NewSignal(""),
		args:     ui.NewSignal(""),
		env:      ui.NewSignal(""),
		enabled:  ui.NewSignal(true),
		errorMsg: ui.NewSignal(""),
	}
	if server != nil {
		form.id = server.ID
		form.name.Set(server.Name)
		form.command.Set(server.Command)
		form.args.Set(strings.Join(server.Arguments, "\n"))
		form.env.Set(formatEnv(server.Environment))
		form.enabled.Set(server.Enabled)
	}
	st.mcpForm.Set(form)
	st.mcpOpen.Set(true)
}

func (st *agentState) saveMCP() {
	form := st.mcpForm.Peek()
	if form == nil {
		return
	}
	env, err := parseEnv(form.env.Peek())
	if err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	server := model.MCPServer{
		ID:          form.id,
		Name:        form.name.Peek(),
		Command:     form.command.Peek(),
		Arguments:   parseArguments(form.args.Peek()),
		Environment: env,
		Enabled:     form.enabled.Peek(),
	}
	var saved model.MCPServer
	if form.id == 0 {
		saved, err = st.a.store.CreateMCPServer(st.a.ctx, server)
	} else {
		saved, err = st.a.store.UpdateMCPServer(st.a.ctx, server)
	}
	if err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	st.dropMCPClient(saved.ID)
	st.mcpOpen.Set(false)
	st.mcpForm.Set(nil)
	st.a.refreshAgent()
	st.a.notify(iui.ToneSuccess, "Saved MCP server \""+saved.Name+"\"")
}

func (st *agentState) setMCPServerEnabled(id int64, enabled bool) {
	server, err := st.a.store.MCPServerByID(st.a.ctx, id)
	if err != nil {
		st.a.notify(iui.ToneDanger, friendlyError(err))
		return
	}
	server.Enabled = enabled
	if _, err := st.a.store.UpdateMCPServer(st.a.ctx, server); err != nil {
		st.a.notify(iui.ToneDanger, friendlyError(err))
		return
	}
	st.dropMCPClient(id)
	st.a.refreshAgent()
}

func (st *agentState) deleteMCP(server model.MCPServer) {
	a := st.a
	target := server
	a.openConfirm("Delete MCP server?", "\""+target.Name+"\" ("+target.Command+") will be removed from this vault.", "Delete MCP server", iui.ToneDanger, func() {
		if err := a.store.DeleteMCPServer(a.ctx, target.ID); err != nil {
			a.notify(iui.ToneDanger, friendlyError(err))
			return
		}
		st.dropMCPClient(target.ID)
		a.confirmOpen.Set(false)
		a.refreshAgent()
		a.notify(iui.ToneSuccess, "MCP server \""+target.Name+"\" deleted")
	})
}
