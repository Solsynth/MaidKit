package app

import (
	"math"
	"strconv"
	"strings"

	"maidkit/internal/agent"
	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// agentPage is the Agent workspace tab: conversation history beside a chat
// transcript, the composer, and the provider/model/skill/MCP managers.
func (a *App) agentPage() {
	p := a.colors
	st := a.agent
	ui.Row().Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Padding(0, 8, 8, 8), s.Gap(8), s.Align(s.Stretch),
		s.Background(p.ContainerLow),
	)).Children(func() {
		ui.Show(st.historyOpen, func() { a.agentHistorySidebar(st) })
		ui.Column().Style(s.Of(
			s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
			s.Background(p.ContainerLowest), s.Radius(iui.RadiusCard),
			s.Overflow(s.Clip),
		)).Children(func() {
			a.agentHeader(st)
			ui.Show(func() bool { return st.panel.Get() != "" },
				func() { a.agentPanel(st) },
				func() { a.agentChat(st) })
		})
	})
}

// --- header ---

func (a *App) agentHeader(st *agentState) {
	p := a.colors
	head := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(54), s.NoShrink(true),
		s.Padding(0, 8, 0, 14), s.Gap(8), s.Align(s.Center),
		s.Background(p.ContainerLow),
	))
	head.Children(func() {
		iui.IconButton("Toggle conversation history", iui.HistoryIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall,
			OnClick: func() { st.historyOpen.Set(!st.historyOpen.Peek()) },
		})
		ui.Box().Style(s.Grow(1), s.MinWidth(0))
		a.agentProviderControls(st)
		ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
			for _, tab := range []struct{ key, label string }{
				{"", "Chat"}, {"providers", "Providers"}, {"skills", "Skills"}, {"mcp", "MCP"},
			} {
				entry := tab
				ui.Dynamic(func() {
					kind := iui.KindQuiet
					if st.panel.Get() == entry.key {
						kind = iui.KindNeutral
					}
					iui.Button(entry.label, iui.ButtonOptions{
						Kind: kind, Size: iui.SizeXSmall,
						OnClick: func() { st.panel.Set(entry.key) },
					})
				})
			}
		})
		iui.IconButton("New conversation", iui.AddIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: st.newConversation,
		})
	})
}

func (a *App) agentCompactSelect(sig *ui.Signal[string], values []string, names map[string]string, title string, width float32, onChange func()) {
	sel := ui.SelectNamed(sig, values, func(v string) string {
		if name, ok := names[v]; ok {
			return name
		}
		return v
	})
	sel.Label(title)
	sel.Style(s.Of(
		s.Width(width), s.MinWidth(width), s.Height(38),
		s.Padding(0, 12), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Radius(iui.RadiusInput), s.BorderWidth(1.5), s.BorderColor(s.Transparent),
		s.Background(iui.FieldFill),
		s.Hover(s.Background(iui.FieldFillHover)),
		s.FocusWithin(s.Background(iui.FieldFillFocus), s.BorderColor(iui.Primary)),
		s.Font(iui.FontSans), s.FontSize(12.5), s.TextColor(iui.BaseContent),
	))
	sel.OnChange(onChange)
}

func (a *App) agentProviderControls(st *agentState) {
	ui.Dynamic(func() {
		providers := a.agentProviders.Get()
		if len(providers) == 0 {
			iui.Button("Add provider", iui.ButtonOptions{
				Kind: iui.KindNeutral, Size: iui.SizeXSmall,
				OnClick: func() { st.openProviderEditor(nil) },
			})
			return
		}
		ids := make([]string, len(providers))
		names := make(map[string]string, len(providers))
		for i, provider := range providers {
			id := strconv.FormatInt(provider.ID, 10)
			ids[i] = id
			names[id] = provider.Name
		}
		sel := ui.SelectNamed(st.providerSel, ids, func(id string) string { return names[id] })
		sel.Label("Provider")
		sel.Style(s.Of(
			s.Width(150), s.MinWidth(150), s.Height(38),
			s.Padding(0, 12), s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.Radius(iui.RadiusInput), s.BorderWidth(1.5), s.BorderColor(s.Transparent),
			s.Background(iui.FieldFill),
			s.Hover(s.Background(iui.FieldFillHover)),
			s.FocusWithin(s.Background(iui.FieldFillFocus), s.BorderColor(iui.Primary)),
			s.Font(iui.FontSans), s.FontSize(12.5), s.TextColor(iui.BaseContent),
		))
		sel.OnChange(st.onProviderSelected)
	})
	ui.Dynamic(func() {
		choices := st.modelChoices.Get()
		if len(choices) == 0 {
			iui.TextField(st.model, iui.FieldOptions{
				Label: "Model", Size: iui.FieldXSmall, Placeholder: "Model id",
			}).Style(s.Of(s.Width(180), s.Height(36)))
			return
		}
		sel := ui.Select(st.model, choices)
		sel.Label("Model")
		sel.Style(s.Of(
			s.Width(190), s.MinWidth(190), s.Height(38),
			s.Padding(0, 12), s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.Radius(iui.RadiusInput), s.BorderWidth(1.5), s.BorderColor(s.Transparent),
			s.Background(iui.FieldFill),
			s.Hover(s.Background(iui.FieldFillHover)),
			s.FocusWithin(s.Background(iui.FieldFillFocus), s.BorderColor(iui.Primary)),
			s.Font(iui.FontSans), s.FontSize(12.5), s.TextColor(iui.BaseContent),
		))
	})
}

// --- history sidebar ---

func (a *App) agentHistorySidebar(st *agentState) {
	p := a.colors
	col := ui.Column().Style(s.Of(
		s.Width(248), s.Height(s.Fill), s.NoShrink(true),
		s.Background(p.ContainerLowest), s.Radius(iui.RadiusCard),
		s.Overflow(s.Clip),
	))
	col.Children(func() {
		head := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Height(46), s.NoShrink(true),
			s.Padding(0, 10, 0, 6), s.Gap(6), s.Align(s.Center),
		))
		head.Children(func() {
			ui.Text("Conversations").Style(
				s.Grow(1), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(p.OnSurfaceVariant),
			)
			iui.IconButton("New conversation", iui.AddIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: st.newConversation,
			})
		})
		ui.Dynamic(func() {
			list := st.history.Get()
			scroll := iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLowest}, func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(2)).Children(func() {
					if len(list) == 0 {
						ui.Text("No saved conversations yet.").Style(
							s.FontSize(12), s.TextColor(p.Outline), s.Padding(8, 10), s.LineHeight(1.4),
						)
						return
					}
					ui.For(st.history, func(c agent.ConversationSummary) int64 { return c.ID }, func(c agent.ConversationSummary) {
						conv := c
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Gap(2), s.Align(s.Center),
						))
						row.Children(func() {
							btn := ui.ButtonBase().Label(conv.String()).Style(s.Of(
								tabMotion, s.Grow(1), s.MinWidth(0), s.Padding(8, 10), s.Gap(2),
								s.Align(s.Center), s.Justify(s.Start),
								s.Radius(iui.RadiusMark), s.Background(s.Transparent),
								s.Hover(s.Background(p.Container)),
							))
							btn.OnClick(func() { st.loadConversation(conv.ID) })
							btn.Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Text(conv.String()).Style(
										s.FontSize(12.5), s.TextColor(p.OnSurface),
										s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
									)
									ui.Text(humanTime(conv.UpdatedAt)).Style(s.FontSize(10.5), s.TextColor(p.Outline))
								})
							})
							iui.IconButton("Delete conversation", iui.DeleteIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { st.deleteConversation(conv.ID) },
							})
						})
					})
				})
			})
			scroll.Style(s.Of(s.Grow(1), s.MinHeight(0)))
		})
	})
}

// --- chat ---

func (a *App) agentChat(st *agentState) {
	p := a.colors
	ui.Column().Style(s.Of(
		s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0),
	)).Children(func() {
		scroll := iui.ScrollView(iui.ScrollOptions{State: st.scroll, Color: p.ContainerLowest}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
				ui.Column().Style(s.Of(
					s.Width(s.Fill), s.MaxWidth(900), s.Padding(20, 20), s.Gap(14), s.MinWidth(0),
				)).Children(func() {
					a.agentTranscript(st)
				})
			})
		})
		scroll.Style(s.Of(s.Grow(1), s.MinHeight(0)))
		ui.AfterFrame(func() {
			tick := st.transcriptTick.Peek()
			if tick != st.lastScrollTick {
				st.lastScrollTick = tick
				st.scroll.ScrollTo(0, math.MaxFloat32)
			}
		})
		a.agentProposalBar(st)
		a.agentComposer(st)
	})
}

func (a *App) agentTranscript(st *agentState) {
	ui.Dynamic(func() {
		msgs := st.messages.Get()
		if len(msgs) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.SmartToyIcon,
				Title: "Ask the agent",
				Body: "The agent can inspect servers, run commands, read and edit files, save snippets and use MCP tools. " +
					"Every action is shown for approval according to your run policy.",
			})
		} else {
			ui.For(st.messages, func(m *agentMessage) int { return m.ID }, func(m *agentMessage) {
				a.agentMessageView(st, m)
			})
		}
		ui.Show(st.thinking, func() {
			row := ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(2, 0))
			row.Children(func() {
				iui.ProgressRing(iui.ProgressRingOptions{
					Size: 16, Stroke: 2, Label: "Thinking",
					Value: func() float32 { return -1 },
				})
				ui.Text("Thinking…").Style(s.FontSize(12.5), s.TextColor(a.colors.OnSurfaceVariant))
			})
		})
	})
}

func (a *App) agentMessageView(st *agentState, m *agentMessage) {
	p := a.colors
	switch m.Kind {
	case agentUserMessage:
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Box().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
				s.MaxWidth(620), s.Padding(10, 14), s.Radius(iui.RadiusCard),
				s.Background(p.PrimaryContainer),
			)).Children(func() {
				ui.DynamicOn(m.text.Get, func(text string) {
					ui.Text(text).Style(
						s.FontSize(13.5), s.LineHeight(1.5), s.TextColor(p.OnPrimaryContainer),
					)
				})
			})
		})
	case agentToolMessage:
		a.agentToolCard(st, m)
	default:
		ui.Row().Style(s.Of(
			pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
			s.Width(s.Fill), s.Justify(s.Start),
		)).Children(func() {
			card := ui.Column().Style(s.Of(
				s.MaxWidth(760), s.Width(s.Fill), s.Padding(12, 14),
				s.Radius(iui.RadiusControl), s.Background(p.ContainerLow),
			))
			card.Children(func() {
				ui.Dynamic(func() {
					text := m.text.Get()
					live := m.live.Get()
					if strings.TrimSpace(text) == "" {
						return
					}
					body := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start))
					body.Children(func() {
						content := ui.Column().Style(s.Grow(1), s.MinWidth(0))
						content.Children(func() {
							if live {
								ui.Text(text).Style(
									s.FontSize(13.5), s.LineHeight(1.6), s.TextColor(p.OnSurface),
								)
								return
							}
							iui.MarkdownContent(text).Style(s.Width(s.Fill))
						})
						if !live {
							iui.CopyButton(text)
						}
					})
				})
			})
		})
	}
}

func splitToolText(text string) (string, string) {
	if index := strings.IndexByte(text, '\n'); index >= 0 {
		return strings.TrimSuffix(strings.TrimSpace(text[:index]), ":"), text[index+1:]
	}
	return strings.TrimSuffix(strings.TrimSpace(text), ":"), ""
}

func (a *App) agentToolCard(st *agentState, m *agentMessage) {
	p := a.colors
	title, _ := splitToolText(m.text.Peek())
	card := ui.Column().Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(iui.RadiusCard),
		s.Background(p.ContainerLow), s.Gap(6),
	))
	card.Children(func() {
		head := ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill))
		head.Children(func() {
			iui.ToolsIcon.Element(15).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
			ui.Text(title).Style(
				s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface), s.NoShrink(true),
			)
			if m.autoApproved {
				iui.Chip("auto-approved")
			}
			ui.Box().Style(s.Grow(1))
			ui.Show(m.live, func() {
				iui.ProgressRing(iui.ProgressRingOptions{
					Size: 14, Stroke: 2, Label: "Running action",
					Value: func() float32 { return -1 },
				})
			})
		})
		if m.preview != "" {
			ui.Text(m.preview).Style(
				iui.MonoStyle, s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
				s.LineHeight(1.45), s.MaxLines(6), s.Overflow(s.Clip), s.Width(s.Fill),
			)
		}
		ui.DynamicOn(m.text.Get, func(text string) {
			_, body := splitToolText(text)
			if strings.TrimSpace(body) == "" {
				return
			}
			ui.Text(body).Style(
				iui.MonoStyle, s.FontSize(11.5), s.TextColor(p.OnSurface),
				s.LineHeight(1.5),
			)
		})
	})
}

func (a *App) agentProposalBar(st *agentState) {
	p := a.colors
	ui.DynamicOn(st.pending.Get, func(pending *pendingProposal) {
		if pending == nil {
			return
		}
		prop := pending.proposal
		wrapper := ui.Box().Style(s.Of(
			s.Width(s.Fill), s.Padding(0, 16), s.PaddingBottom(2), s.NoShrink(true),
		))
		wrapper.Children(func() {
			inner := ui.Column().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
				s.Width(s.Fill), s.Padding(12, 14), s.Gap(8),
				s.Radius(iui.RadiusCard), s.Background(p.Container),
			))
			inner.Children(func() {
				head := ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill))
				head.Children(func() {
					iui.WarningIcon.Element(16).Style(s.TextColor(p.Primary), s.NoShrink(true))
					ui.Text(prop.Title()).Style(
						s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
					)
					if pending.serverName != "" {
						iui.Chip(pending.serverName)
					}
					ui.Box().Style(s.Grow(1))
				})
				if prop.Explanation != "" {
					ui.Text(prop.Explanation).Style(
						s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
					)
				}
				ui.Box().Style(s.Of(
					s.Width(s.Fill), s.Padding(8, 10), s.Radius(iui.RadiusMark),
					s.Background(p.ContainerLowest),
				)).Children(func() {
					ui.Text(prop.Detail()).Style(
						iui.MonoStyle, s.FontSize(11.5), s.TextColor(p.OnSurface), s.LineHeight(1.45),
					)
				})
				actions := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center))
				actions.Children(func() {
					iui.Button("Decline", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: st.declineProposal,
					})
					iui.ButtonPrimary("Approve and run", iui.ButtonOptions{
						Size: iui.SizeSmall, OnClick: func() { st.approveProposal(false) },
					})
				})
			})
		})
	})
}

func (a *App) agentComposer(st *agentState) {
	p := a.colors
	wrap := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 16, 10, 14), s.Gap(8),
		s.Background(p.ContainerLow),
	))
	wrap.Children(func() {
		row := ui.Row().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(8))
		row.Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				area := ui.TextAreaBase(st.draft)
				area.Label("Message the agent")
				area.CaretGlide(iui.CaretGlideDuration)
				area.FocusRing(false)
				area.Placeholder("Ask the agent to inspect or change a server…")
				area.BaseStyle(s.Of(
					s.Height(44), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0),
					s.Padding(10, 12), s.Radius(iui.RadiusInput), s.BorderWidth(1.5),
					s.BorderColor(s.Transparent), s.Background(iui.FieldFill),
					s.Hover(s.Background(iui.FieldFillHover)),
					s.FocusWithin(s.Background(iui.FieldFillFocus), s.BorderColor(iui.Primary)),
					s.Font(iui.FontSans), s.FontSize(13.5), s.LineHeight(1.5),
					s.TextColor(iui.BaseContent), s.CaretColor(iui.Primary),
					s.PlaceholderColor(iui.Faint.Alpha(0.80)),
				))
			})
			ui.Dynamic(func() {
				if st.working.Get() {
					iui.IconButton("Stop", iui.StopIcon, iui.ButtonOptions{
						Kind: iui.KindNeutral, Size: iui.SizeMedium, OnClick: st.stop,
					})
					return
				}
				disabled := strings.TrimSpace(st.draft.Get()) == "" || st.pending.Get() != nil
				iui.IconButton("Send", iui.SendIcon, iui.ButtonOptions{
					Kind: iui.KindPrimary, Size: iui.SizeMedium, Disabled: disabled, OnClick: st.send,
				})
			})
		})
		ui.DynamicOn(st.status.Get, func(status string) {
			if status == "" {
				return
			}
			ui.Text(status).Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(p.Error), s.LineHeight(1.4),
			)
		})
		footer := ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center))
		footer.Children(func() {
			reasoning := []string{"modelDefault", "low", "medium", "high"}
			names := map[string]string{
				"modelDefault": "Model default", "low": "Low", "medium": "Medium", "high": "High",
			}
			a.agentCompactSelect(a.stringSignal(settings.KeyAgentReasoning), reasoning, names, "Reasoning", 156, func() {
				a.setStringSetting(settings.KeyAgentReasoning, a.stringSignal(settings.KeyAgentReasoning).Peek())
			})
			ui.Box().Style(s.Grow(1))
			ui.Text("Actions wait for approval per the run policy in Settings → Agent.").Style(
				s.FontSize(11), s.TextColor(p.Outline),
			)
		})
	})
}

// --- manager panels ---

func (a *App) agentPanel(st *agentState) {
	ui.DynamicOn(st.panel.Get, func(panel string) {
		if panel == "" {
			return
		}
		scroll := iui.ScrollView(iui.ScrollOptions{}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
				ui.Column().Style(s.Of(
					s.Width(s.Fill), s.MaxWidth(880), s.Padding(24, 20), s.Gap(14), s.MinWidth(0),
				)).Children(func() {
					switch panel {
					case "providers":
						a.agentProvidersPanel(st)
					case "skills":
						a.agentSkillsPanel(st)
					case "mcp":
						a.agentMCPPanel(st)
					}
				})
			})
		})
		scroll.Style(s.Of(s.Grow(1), s.MinHeight(0)))
	})
}

func (a *App) agentPanelHeader(title, description, actionLabel string, onAction func()) {
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center))
	row.Children(func() {
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3))
		col.Children(func() {
			ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(a.colors.OnSurface))
			ui.Text(description).Style(s.FontSize(12), s.TextColor(a.colors.OnSurfaceVariant), s.LineHeight(1.45))
		})
		iui.Button(actionLabel, iui.ButtonOptions{Kind: iui.KindNeutral, Size: iui.SizeSmall, OnClick: onAction})
	})
}

func (a *App) agentProvidersPanel(st *agentState) {
	a.agentPanelHeader("AI providers", "OpenAI-compatible endpoints. Keys are encrypted inside the vault and the model list travels with it.", "Add provider", func() {
		st.openProviderEditor(nil)
	})
	ui.Dynamic(func() {
		providers := a.agentProviders.Get()
		if len(providers) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.SmartToyIcon,
				Title: "No providers yet",
				Body:  "Add a provider with its base URL, API key and model to start an agent conversation.",
			})
			return
		}
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Padding(4), s.Gap(2),
			s.Radius(iui.RadiusCard), s.Background(a.colors.Container),
		)).Children(func() {
			ui.For(a.agentProviders, func(provider model.AgentProvider) int64 { return provider.ID }, func(provider model.AgentProvider) {
				pr := provider
				card := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
					s.Radius(iui.RadiusControl), s.Background(a.colors.ContainerLowest),
				))
				card.Children(func() {
					col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3))
					col.Children(func() {
						ui.Text(pr.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(a.colors.OnSurface))
						base := pr.BaseURL
						if base == "" {
							base = agent.DefaultBaseURL
						}
						ui.Text(base).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(a.colors.OnSurfaceVariant))
						ui.Text("Default model: "+pr.Model).Style(s.FontSize(11.5), s.TextColor(a.colors.OnSurfaceVariant))
					})
					iui.Button("Edit", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.openProviderEditor(&pr) }})
					iui.Button("Delete", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.deleteProvider(pr) }})
				})
			})
		})
	})
}

func (a *App) agentSkillsPanel(st *agentState) {
	a.agentPanelHeader("Skills", "Reusable expertise packs. Enabled skills are listed to the model, which reads their full instructions when relevant.", "Add skill", func() {
		st.openSkillEditor(nil)
	})
	ui.Dynamic(func() {
		skills := a.agentSkills.Get()
		if len(skills) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.AutoStoriesIcon,
				Title: "No skills yet",
				Body:  "A skill is markdown guidance the agent can consult — runbooks, conventions, house rules.",
			})
			return
		}
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Padding(4), s.Gap(2),
			s.Radius(iui.RadiusCard), s.Background(a.colors.Container),
		)).Children(func() {
			ui.For(a.agentSkills, func(skill model.AgentSkill) int64 { return skill.ID }, func(skill model.AgentSkill) {
				sk := skill
				card := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
					s.Radius(iui.RadiusControl), s.Background(a.colors.ContainerLowest),
				))
				card.Children(func() {
					enabled := ui.NewSignal(sk.Enabled)
					sw := ui.Switch(enabled, "")
					sw.Label("Enable " + sk.Name)
					sw.OnChange(func() { st.setSkillEnabled(sk.ID, enabled.Peek()) })
					col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
					col.Children(func() {
						ui.Text(sk.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(a.colors.OnSurface))
						desc := sk.Description
						if desc == "" {
							desc = "No description"
						}
						ui.Text(desc).Style(
							s.FontSize(11.5), s.TextColor(a.colors.OnSurfaceVariant),
							s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						)
					})
					iui.Button("Edit", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.openSkillEditor(&sk) }})
					iui.Button("Delete", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.deleteSkill(sk) }})
				})
			})
		})
	})
}

func (a *App) agentMCPPanel(st *agentState) {
	a.agentPanelHeader("MCP servers", "Local Model Context Protocol servers launched on demand. Their tools join the agent's tool set while enabled.", "Add MCP server", func() {
		st.openMCPEditor(nil)
	})
	ui.Dynamic(func() {
		servers := a.agentMCPServers.Get()
		if len(servers) == 0 {
			iui.EmptyState(iui.EmptyStateOptions{
				Icon:  iui.PlugIcon,
				Title: "No MCP servers yet",
				Body:  "Add a stdio MCP server command; the agent sees its tools prefixed with the server id.",
			})
			return
		}
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Padding(4), s.Gap(2),
			s.Radius(iui.RadiusCard), s.Background(a.colors.Container),
		)).Children(func() {
			ui.For(a.agentMCPServers, func(server model.MCPServer) int64 { return server.ID }, func(server model.MCPServer) {
				srv := server
				card := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
					s.Radius(iui.RadiusControl), s.Background(a.colors.ContainerLowest),
				))
				card.Children(func() {
					enabled := ui.NewSignal(srv.Enabled)
					sw := ui.Switch(enabled, "")
					sw.Label("Enable " + srv.Name)
					sw.OnChange(func() { st.setMCPServerEnabled(srv.ID, enabled.Peek()) })
					col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
					col.Children(func() {
						ui.Text(srv.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(a.colors.OnSurface))
						cmd := srv.Command
						if len(srv.Arguments) > 0 {
							cmd += " " + strings.Join(srv.Arguments, " ")
						}
						ui.Text(cmd).Style(
							iui.MonoStyle, s.FontSize(11), s.TextColor(a.colors.OnSurfaceVariant),
							s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
						)
					})
					iui.Button("Edit", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.openMCPEditor(&srv) }})
					iui.Button("Delete", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.deleteMCP(srv) }})
				})
			})
		})
	})
}

// --- dialogs ---

// agentDialogs renders the provider, skill and MCP editors.
func (a *App) agentDialogs() {
	st := a.agent
	if st == nil {
		return
	}
	iui.Dialog(st.providerOpen, iui.DialogOptions{
		Title: "AI provider", MaxWidth: 560,
		OnClose: func() { st.providerOpen.Set(false); st.providerForm.Set(nil) },
	}, func() {
		ui.DynamicOn(st.providerForm.Get, func(form *agentProviderForm) {
			if form == nil {
				return
			}
			a.agentProviderFormBody(st, form)
		})
	})
	iui.Dialog(st.skillOpen, iui.DialogOptions{
		Title: "Skill", MaxWidth: 640, MaxHeight: 720,
		OnClose: func() { st.skillOpen.Set(false); st.skillForm.Set(nil) },
	}, func() {
		ui.DynamicOn(st.skillForm.Get, func(form *agentSkillForm) {
			if form == nil {
				return
			}
			a.agentSkillFormBody(st, form)
		})
	})
	iui.Dialog(st.mcpOpen, iui.DialogOptions{
		Title: "MCP server", MaxWidth: 560,
		OnClose: func() { st.mcpOpen.Set(false); st.mcpForm.Set(nil) },
	}, func() {
		ui.DynamicOn(st.mcpForm.Get, func(form *agentMCPForm) {
			if form == nil {
				return
			}
			a.agentMCPFormBody(st, form)
		})
	})
}

func (a *App) agentProviderFormBody(st *agentState, form *agentProviderForm) {
	heading := "New provider"
	if form.id != 0 {
		heading = "Edit provider"
	}
	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text(heading).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
		iui.TextField(form.name, iui.FieldOptions{Label: "Name", Placeholder: "OpenAI"}).Style(s.Width(s.Fill))
		iui.TextField(form.baseURL, iui.FieldOptions{Label: "Base URL", Placeholder: "https://api.openai.com"}).Style(s.Width(s.Fill))
		keyPlaceholder := "sk-…"
		if form.id != 0 {
			keyPlaceholder = "Leave blank to keep the saved key"
		}
		iui.TextField(form.apiKey, iui.FieldOptions{Label: "API key", Password: true, Placeholder: keyPlaceholder}).Style(s.Width(s.Fill))
		ui.Row().Style(s.Gap(8), s.Align(s.End), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Dynamic(func() {
					choices := form.choices.Get()
					if len(choices) > 0 {
						sel := iui.Select(form.model, choices, iui.SelectOptions{Label: "Model"})
						sel.Style(s.Width(s.Fill))
						return
					}
					iui.TextField(form.model, iui.FieldOptions{Label: "Model", Placeholder: "gpt-4o-mini"}).Style(s.Width(s.Fill))
				})
			})
			ui.Dynamic(func() {
				if form.fetching.Get() {
					iui.Button("Fetching…", iui.ButtonOptions{Kind: iui.KindNeutral, Size: iui.SizeSmall, Disabled: true})
					return
				}
				iui.Button("Fetch models", iui.ButtonOptions{Kind: iui.KindNeutral, Size: iui.SizeSmall, OnClick: st.fetchProviderModels})
			})
		})
		ui.DynamicOn(form.fetchError.Get, func(message string) {
			if message != "" {
				iui.Note(iui.ToneDanger, message)
			}
		})
		ui.DynamicOn(form.errorMsg.Get, func(message string) {
			if message != "" {
				iui.Note(iui.ToneDanger, message)
			}
		})
		dialogActions("Cancel", func() {
			st.providerOpen.Set(false)
			st.providerForm.Set(nil)
		}, "Save provider", iui.ToneNeutral, st.saveProvider, nil)
	})
}

func (a *App) agentSkillFormBody(st *agentState, form *agentSkillForm) {
	heading := "New skill"
	if form.id != 0 {
		heading = "Edit skill"
	}
	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text(heading).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
		iui.TextField(form.name, iui.FieldOptions{Label: "Name", Placeholder: "Docker runbooks"}).Style(s.Width(s.Fill))
		iui.TextField(form.description, iui.FieldOptions{Label: "Description", Placeholder: "When to use this skill"}).Style(s.Width(s.Fill))
		iui.TextArea(form.content, iui.FieldOptions{
			Label:       "Instructions (markdown)",
			Placeholder: "Steps, conventions and cautions the agent should follow…",
		}).Style(s.Of(s.Width(s.Fill), s.MinHeight(200)))
		row := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
		row.Children(func() {
			iui.Chip("Enabled")
			sw := ui.Switch(form.enabled, "")
			sw.Label("Enable skill")
		})
		ui.DynamicOn(form.errorMsg.Get, func(message string) {
			if message != "" {
				iui.Note(iui.ToneDanger, message)
			}
		})
		dialogActions("Cancel", func() {
			st.skillOpen.Set(false)
			st.skillForm.Set(nil)
		}, "Save skill", iui.ToneNeutral, st.saveSkill, nil)
	})
}

func (a *App) agentMCPFormBody(st *agentState, form *agentMCPForm) {
	heading := "New MCP server"
	if form.id != 0 {
		heading = "Edit MCP server"
	}
	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text(heading).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
		iui.TextField(form.name, iui.FieldOptions{Label: "Name", Placeholder: "filesystem"}).Style(s.Width(s.Fill))
		iui.TextField(form.command, iui.FieldOptions{Label: "Command", Placeholder: "npx"}).Style(s.Width(s.Fill))
		iui.TextArea(form.args, iui.FieldOptions{
			Label: "Arguments", Placeholder: "One argument per line\n-y\n@modelcontextprotocol/server-filesystem\n/srv",
		}).Style(s.Of(s.Width(s.Fill), s.MinHeight(96)))
		iui.TextArea(form.env, iui.FieldOptions{
			Label: "Environment", Placeholder: "One KEY=VALUE per line",
		}).Style(s.Of(s.Width(s.Fill), s.MinHeight(72)))
		row := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
		row.Children(func() {
			iui.Chip("Enabled")
			sw := ui.Switch(form.enabled, "")
			sw.Label("Enable MCP server")
		})
		ui.DynamicOn(form.errorMsg.Get, func(message string) {
			if message != "" {
				iui.Note(iui.ToneDanger, message)
			}
		})
		dialogActions("Cancel", func() {
			st.mcpOpen.Set(false)
			st.mcpForm.Set(nil)
		}, "Save MCP server", iui.ToneNeutral, st.saveMCP, nil)
	})
}
