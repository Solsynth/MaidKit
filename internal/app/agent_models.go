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

type agentProviderPreset struct {
	Name    string
	BaseURL string
	Models  []string
}

// agentProviderPresets mirror Flutter's provider presets: picking one fills
// the name, endpoint, default model and a starter model catalog.
var agentProviderPresets = []agentProviderPreset{
	{Name: "OpenAI", BaseURL: "https://api.openai.com", Models: []string{"gpt-4o-mini", "gpt-4.1-mini"}},
	{Name: "DeepSeek", BaseURL: "https://api.deepseek.com", Models: []string{"deepseek-v4-flash", "deepseek-v4-pro"}},
	{Name: "OpenRouter", BaseURL: "https://openrouter.ai/api", Models: []string{"anthropic/claude-sonnet-4", "deepseek/deepseek-chat", "openai/gpt-4o-mini"}},
	{Name: "Ollama", BaseURL: "http://localhost:11434", Models: []string{"llama3.2", "qwen2.5-coder", "deepseek-r1"}},
}

func providerPresetByName(name string) (agentProviderPreset, bool) {
	for _, preset := range agentProviderPresets {
		if preset.Name == name {
			return preset, true
		}
	}
	return agentProviderPreset{}, false
}

func presetModelsForProvider(name, baseURL string) []string {
	trimmedName := strings.TrimSpace(name)
	trimmedBase := model.NormalizeAgentBaseURL(baseURL)
	for _, preset := range agentProviderPresets {
		if preset.Name == trimmedName || model.NormalizeAgentBaseURL(preset.BaseURL) == trimmedBase {
			return preset.Models
		}
	}
	return nil
}

// mergeProviderModelChoices folds fetched model ids into the catalog without
// discarding already saved choices or the selected/default model.
func mergeProviderModelChoices(existing, fetched []string, current string) []string {
	seen := map[string]bool{}
	var merged []string
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		merged = append(merged, value)
	}
	if current = strings.TrimSpace(current); current != "" {
		add(current)
	}
	for _, item := range existing {
		add(item)
	}
	for _, item := range fetched {
		add(item)
	}
	return merged
}

func (st *agentState) applyProviderPreset(form *agentProviderForm) {
	if form == nil || form.preset == nil {
		return
	}
	preset, ok := providerPresetByName(form.preset.Peek())
	if !ok {
		return
	}
	if form.name == nil || form.baseURL == nil || form.model == nil || form.choices == nil {
		return
	}
	form.name.Set(preset.Name)
	form.baseURL.Set(preset.BaseURL)
	if len(preset.Models) > 0 {
		form.model.Set(preset.Models[0])
	}
	form.choices.Set(append([]string(nil), preset.Models...))
	if form.newModel != nil {
		form.newModel.Set("")
	}
	if form.presetModel != nil {
		form.presetModel.Set("")
	}
	if form.editing != nil {
		form.editing.Set("")
	}
	if form.editValue != nil {
		form.editValue.Set("")
	}
	if form.errorMsg != nil {
		form.errorMsg.Set("")
	}
	if form.fetchError != nil {
		form.fetchError.Set("")
	}
}

func (st *agentState) addProviderModel(form *agentProviderForm) {
	if form == nil || form.newModel == nil || form.choices == nil {
		return
	}
	value := strings.TrimSpace(form.newModel.Peek())
	if value == "" {
		if form.errorMsg != nil {
			form.errorMsg.Set("Enter a model identifier to add.")
		}
		return
	}
	choices := form.choices.Peek()
	if containsString(choices, value) {
		if form.errorMsg != nil {
			form.errorMsg.Set("Model \"" + value + "\" is already in the list.")
		}
		return
	}
	next := append([]string(nil), choices...)
	if current := strings.TrimSpace(form.model.Peek()); current != "" && !containsString(next, current) {
		next = append([]string{current}, next...)
	}
	next = append(next, value)
	form.choices.Set(next)
	form.newModel.Set("")
	if form.presetModel != nil {
		form.presetModel.Set("")
	}
	if form.errorMsg != nil {
		form.errorMsg.Set("")
	}
	if form.model != nil && strings.TrimSpace(form.model.Peek()) == "" {
		form.model.Set(value)
	}
}

func (st *agentState) beginEditProviderModel(form *agentProviderForm, value string) {
	if form == nil || form.editing == nil || form.editValue == nil {
		return
	}
	form.editing.Set(value)
	form.editValue.Set(value)
	if form.errorMsg != nil {
		form.errorMsg.Set("")
	}
}

func (st *agentState) cancelEditProviderModel(form *agentProviderForm) {
	if form == nil || form.editing == nil || form.editValue == nil {
		return
	}
	form.editing.Set("")
	form.editValue.Set("")
	if form.errorMsg != nil {
		form.errorMsg.Set("")
	}
}

func (st *agentState) saveEditProviderModel(form *agentProviderForm) {
	if form == nil || form.editing == nil || form.editValue == nil || form.choices == nil {
		return
	}
	original := form.editing.Peek()
	if original == "" {
		return
	}
	value := strings.TrimSpace(form.editValue.Peek())
	if value == "" {
		if form.errorMsg != nil {
			form.errorMsg.Set("Model identifier cannot be empty.")
		}
		return
	}
	if value != original && containsString(form.choices.Peek(), value) {
		if form.errorMsg != nil {
			form.errorMsg.Set("Model \"" + value + "\" is already in the list.")
		}
		return
	}
	updated := make([]string, 0, len(form.choices.Peek()))
	for _, item := range form.choices.Peek() {
		if item == original {
			updated = append(updated, value)
			continue
		}
		updated = append(updated, item)
	}
	form.choices.Set(updated)
	if form.model != nil && strings.TrimSpace(form.model.Peek()) == original {
		form.model.Set(value)
	}
	form.editing.Set("")
	form.editValue.Set("")
	if form.errorMsg != nil {
		form.errorMsg.Set("")
	}
}

func (st *agentState) removeProviderModel(form *agentProviderForm, value string) {
	if form == nil || form.choices == nil {
		return
	}
	choices := form.choices.Peek()
	remaining := make([]string, 0, len(choices))
	for _, item := range choices {
		if item != value {
			remaining = append(remaining, item)
		}
	}
	form.choices.Set(remaining)
	if form.model != nil && strings.TrimSpace(form.model.Peek()) == value {
		if len(remaining) > 0 {
			form.model.Set(remaining[0])
		} else {
			form.model.Set("")
		}
	}
	if form.editing != nil && form.editing.Peek() == value {
		form.editing.Set("")
		if form.editValue != nil {
			form.editValue.Set("")
		}
	}
	if form.errorMsg != nil {
		form.errorMsg.Set("")
	}
}

func (st *agentState) useProviderModelDefault(form *agentProviderForm, value string) {
	if form == nil || form.model == nil {
		return
	}
	form.model.Set(value)
	if form.errorMsg != nil {
		form.errorMsg.Set("")
	}
}

// reconcileProviderModels makes the stored catalog match the editor's list,
// deleting models the user removed and adding the ones they kept. Existing
// rows are left in place so conversations that remembered their model id only
// lose the selection when that model is actually removed or renamed.
func (st *agentState) reconcileProviderModels(providerID int64, desired []string) error {
	want := map[string]bool{}
	for _, value := range desired {
		value = strings.TrimSpace(value)
		if value != "" {
			want[value] = true
		}
	}
	rows, err := st.a.store.ListAgentProviderModels(st.a.ctx, providerID)
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for _, row := range rows {
		name := strings.TrimSpace(row.Model)
		if !want[name] {
			if err := st.a.store.DeleteAgentProviderModel(st.a.ctx, row.ID); err != nil {
				return err
			}
			continue
		}
		present[name] = true
	}
	for value := range want {
		if present[value] {
			continue
		}
		if err := st.a.store.AddAgentProviderModel(st.a.ctx, providerID, value); err != nil {
			return err
		}
	}
	return nil
}

func (st *agentState) selectedModelRowID() *int64 {
	provider, ok := st.selectedProvider()
	if !ok || provider.ID == 0 {
		return nil
	}
	name := strings.TrimSpace(st.selectedModelName())
	if name == "" {
		return nil
	}
	rows, err := st.a.store.ListAgentProviderModels(st.a.ctx, provider.ID)
	if err != nil {
		return nil
	}
	for _, row := range rows {
		if strings.TrimSpace(row.Model) == name {
			id := row.ID
			return &id
		}
	}
	return nil
}

func (st *agentState) restoreConversationSelection(conv *agent.Conversation) {
	if conv == nil || conv.ProviderID == nil {
		return
	}
	provider, ok := st.providerByID(*conv.ProviderID)
	if !ok {
		st.providerSel.Set("")
		st.syncSelection(st.a.agentProviders.Peek())
		return
	}
	st.providerSel.Set(fmt.Sprintf("%d", provider.ID))
	st.loadProviderModels(provider, false)
	if conv.ModelID == nil {
		return
	}
	rows, err := st.a.store.ListAgentProviderModels(st.a.ctx, provider.ID)
	if err != nil {
		return
	}
	for _, row := range rows {
		if row.ID == *conv.ModelID && strings.TrimSpace(row.Model) != "" {
			st.model.Set(strings.TrimSpace(row.Model))
			return
		}
	}
}

// setGhost toggles whether the current chat is kept out of history. Turning
// it on detaches the chat from any saved conversation; turning it off saves
// the chat again.
func (st *agentState) setGhost(enabled bool) {
	if st.working.Peek() {
		return
	}
	if enabled {
		st.ghost.Set(true)
		st.conversationID = 0
		return
	}
	st.ghost.Set(false)
	st.persistConversation()
}

func (st *agentState) confirmDeleteConversation(conv agent.ConversationSummary) {
	if st.working.Peek() {
		return
	}
	a := st.a
	target := conv
	a.openConfirm("Delete conversation?", "\""+target.String()+"\"? This cannot be undone.", "Delete conversation", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		st.deleteConversation(target.ID)
	})
}

// agentProviderModelsSection renders the editable model catalog and default
// selection inside the provider editor.
func (a *App) agentProviderModelsSection(st *agentState, form *agentProviderForm) {
	p := a.colors
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("Models").Style(
				s.Grow(1), s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			)
			ui.Text("Default is used by chats without a model.").Style(
				s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
			)
		})
		ui.Dynamic(func() {
			choices := form.choices.Get()
			current := strings.TrimSpace(form.model.Get())
			editing := form.editing.Get()
			if len(choices) == 0 {
				ui.Text("No models yet. Add one below or fetch the provider's catalog.").Style(
					s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
				)
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, item := range choices {
					name := item
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Gap(4), s.Align(s.Center),
						s.Padding(2, 8), s.Radius(iui.RadiusMark), s.Background(p.ContainerLowest),
					))
					if editing == name {
						row.Children(func() {
							iui.TextField(form.editValue, iui.FieldOptions{
								Label: "Model identifier", Size: iui.FieldXSmall,
								Placeholder: "e.g. deepseek-chat",
							}).Style(s.Grow(1), s.MinWidth(0))
							iui.Button("Save model", iui.ButtonOptions{
								Kind: iui.KindNeutral, Size: iui.SizeXSmall,
								OnClick: func() { st.saveEditProviderModel(form) },
							})
							iui.Button("Cancel", iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { st.cancelEditProviderModel(form) },
							})
						})
						return
					}
					row.Children(func() {
						ui.Text(name).Style(
							s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(p.OnSurface),
							s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						)
						if name == current {
							iui.Chip("Default")
						} else {
							iui.IconButton("Set "+name+" as default", iui.StarIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { st.useProviderModelDefault(form, name) },
							})
						}
						iui.IconButton("Edit model "+name, iui.EditIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { st.beginEditProviderModel(form, name) },
						})
						iui.IconButton("Remove model "+name, iui.DeleteIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { st.removeProviderModel(form, name) },
						})
					})
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.End)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
				ui.Dynamic(func() {
					presets := presetModelsForProvider(form.name.Get(), form.baseURL.Get())
					if len(presets) == 0 {
						return
					}
					sel := iui.Select(form.presetModel, presets, iui.SelectOptions{
						Label: "Preset model", Placeholder: "Choose a preset model",
					})
					sel.OnChange(func() {
						if chosen := strings.TrimSpace(form.presetModel.Get()); chosen != "" {
							form.newModel.Set(chosen)
						}
					})
				})
				iui.TextField(form.newModel, iui.FieldOptions{
					Label: "New model", Placeholder: "e.g. deepseek-chat", Size: iui.FieldXSmall,
				}).Style(s.Width(s.Fill))
			})
			iui.Button("Add model", iui.ButtonOptions{
				Kind: iui.KindNeutral, Size: iui.SizeXSmall,
				OnClick: func() { st.addProviderModel(form) },
			})
		})
	})
}

// agentGhostToggle is the history sidebar's "Don't save this conversation"
// switch, matching Flutter's ghost chat option.
func (a *App) agentGhostToggle(st *agentState) {
	p := a.colors
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(8), s.Align(s.Center),
		s.Padding(4, 10, 4, 4),
	))
	row.OnClick(func() { st.setGhost(!st.ghost.Peek()) })
	row.Children(func() {
		ui.Text("Don't save this conversation").Style(
			s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
		)
		sw := ui.Switch(st.ghost, "")
		sw.Label("Don't save this conversation")
		sw.OnChange(func() { st.setGhost(st.ghost.Peek()) })
	})
}
