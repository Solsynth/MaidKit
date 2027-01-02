package app

import (
	"fmt"
	"math"
	"path/filepath"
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
		s.Background(p.ContainerLowest),
	)).Children(func() {
		ui.Show(st.historyOpen, func() { a.agentHistorySidebar(st) })
		ui.Column().Style(s.Of(
			s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
			s.Background(p.ContainerLow), s.Radius(iui.RadiusCard),
			s.Overflow(s.Clip),
		)).Children(func() {
			a.agentHeader(st, false)
			ui.Show(func() bool { return st.panel.Get() != "" },
				func() { a.agentPanel(st) },
				func() { a.agentChat(st, false) })
		})
	})
}

// --- header ---

func (a *App) agentHeader(st *agentState, compact bool) {
	p := a.colors
	padX := float32(14)
	if compact {
		padX = 8
	}
	head := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(50), s.NoShrink(true),
		s.Padding(0, padX), s.Gap(6), s.Align(s.Center),
		s.Background(p.ContainerLow),
	))
	head.Children(func() {
		if !compact {
			ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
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
			ui.Box().Style(s.Grow(1), s.MinWidth(0))
		}
		a.agentProviderControls(st, compact)
		iui.IconButton("Toggle conversation history", iui.HistoryIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeSmall,
			OnClick: func() { st.historyOpen.Set(!st.historyOpen.Peek()) },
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

func (a *App) agentProviderControls(st *agentState, compact bool) {
	p := a.colors
	pillStyle := func(width float32) s.Attr {
		base := s.Of(
			s.Height(34), s.Padding(0, 10),
			s.Align(s.Center), s.Justify(s.SpaceBetween),
			s.Radius(radiusMd), s.BorderWidth(0),
			s.Background(p.Container),
			s.Hover(s.Background(p.ContainerHigh)),
			s.FocusWithin(s.Background(p.ContainerHigh)),
			s.Font(iui.FontSans), s.FontSize(12.5), s.TextColor(p.OnSurface),
		)
		if compact {
			return s.Of(base, s.Grow(1), s.MinWidth(0))
		}
		return s.Of(base, s.Width(width), s.MinWidth(width))
	}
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
		sel := ui.SelectNamed(st.providerSel, ids, func(id string) string {
			if compact {
				return names[id]
			}
			return "Provider  " + names[id]
		})
		sel.Label("Provider")
		sel.Style(pillStyle(190))
		sel.OnChange(st.onProviderSelected)
	})
	ui.Dynamic(func() {
		if provider, ok := st.selectedProvider(); ok && isPersonalityProvider(provider) {
			return
		}
		choices := st.modelChoices.Get()
		if len(choices) == 0 {
			placeholder := "No models"
			if current := strings.TrimSpace(st.model.Peek()); current != "" {
				placeholder = current
			} else if provider, ok := st.selectedProvider(); ok && strings.TrimSpace(provider.Model) != "" {
				placeholder = strings.TrimSpace(provider.Model)
			}
			disabledSig := ui.NewSignal(placeholder)
			sel := ui.SelectNamed(disabledSig, []string{placeholder}, func(m string) string {
				if compact {
					return m
				}
				return "Model  " + m
			})
			sel.Label("Model")
			sel.Style(pillStyle(220))
			return
		}
		sel := ui.SelectNamed(st.model, choices, func(m string) string {
			if compact {
				return m
			}
			return "Model  " + m
		})
		sel.Label("Model")
		sel.Style(pillStyle(220))
	})
}

func (a *App) agentCompactHistoryDrawer(st *agentState) {
	p := a.colors
	box := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.MaxHeight(220), s.NoShrink(true),
		s.Padding(6, 8), s.Gap(4),
		s.Background(p.Container),
	))
	box.Children(func() {
		head := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 4),
		))
		head.Children(func() {
			ui.Text("Conversations").Style(
				s.Grow(1), s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(p.OnSurfaceVariant),
			)
			iui.IconButton("Close history", iui.CloseIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { st.historyOpen.Set(false) },
			})
		})
		a.agentGhostToggle(st)
		scroll := iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				list := st.history.Get()
				if len(list) == 0 {
					ui.Text("No saved conversations yet.").Style(
						s.FontSize(12), s.TextColor(p.Outline), s.Padding(6, 4),
					)
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					ui.For(st.history, func(c agent.ConversationSummary) int64 { return c.ID }, func(c agent.ConversationSummary) {
						conv := c
						row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(2), s.Align(s.Center)))
						row.Children(func() {
							btn := ui.ButtonBase().Label(conv.String()).Style(s.Of(
								s.Grow(1), s.MinWidth(0), s.Padding(6, 8),
								s.Align(s.Center), s.Justify(s.Start),
								s.Radius(radiusSm), s.Background(s.Transparent),
								s.Hover(s.Background(p.ContainerHigh)),
							))
							btn.OnClick(func() {
								st.loadConversation(conv.ID)
								st.historyOpen.Set(false)
							})
							btn.Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(1)).Children(func() {
									ui.Text(conv.String()).Style(
										s.FontSize(12), s.TextColor(p.OnSurface),
										s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
									)
									ui.Text(humanTime(conv.UpdatedAt)).Style(s.FontSize(10.5), s.TextColor(p.Outline))
								})
							})
							iui.IconButton("Delete conversation", iui.DeleteIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { st.confirmDeleteConversation(conv) },
							})
						})
					})
				})
			})
		})
		scroll.Style(s.Of(s.Grow(1), s.MinHeight(0), s.MaxHeight(170)))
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
		a.agentGhostToggle(st)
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
								OnClick: func() { st.confirmDeleteConversation(conv) },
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

func (a *App) agentChat(st *agentState, compact bool) {
	p := a.colors
	padX := float32(20)
	padY := float32(20)
	if compact {
		padX = 12
		padY = 12
	}
	ui.Column().Style(s.Of(
		s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLowest),
	)).Children(func() {
		scroll := iui.ScrollView(iui.ScrollOptions{State: st.scroll, Color: p.ContainerLowest}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
				colStyle := s.Of(s.Width(s.Fill), s.Padding(padY, padX), s.Gap(12), s.MinWidth(0))
				if !compact {
					colStyle = s.Of(colStyle, s.MaxWidth(900))
				}
				ui.Column().Style(colStyle).Children(func() {
					a.agentTranscript(st, compact)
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
		a.agentComposer(st, compact)
	})
}

func (a *App) agentTranscript(st *agentState, compact bool) {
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
				a.agentMessageView(st, m, compact)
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

func isAgentErrorText(text string) bool {
	trimmed := strings.TrimSpace(text)
	return strings.HasPrefix(trimmed, "Error:") || strings.HasPrefix(trimmed, "错误：") || strings.HasPrefix(trimmed, "错误:")
}

func (a *App) agentMessageView(st *agentState, m *agentMessage, compact bool) {
	p := a.colors
	switch m.Kind {
	case agentUserMessage:
		maxW := float32(620)
		if compact {
			maxW = 280
		}
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Box().Style(s.Of(
				pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
				s.MaxWidth(maxW), s.Padding(10, 14), s.Radius(radiusMd),
				s.Background(p.PrimaryContainer),
			)).Children(func() {
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.DynamicOn(m.text.Get, func(text string) {
						if text == "" {
							return
						}
						ui.Text(text).Style(
							s.FontSize(13.5), s.LineHeight(1.5), s.TextColor(p.OnPrimaryContainer),
						)
					})
					if len(m.attachments) > 0 {
						a.agentAttachmentChips(m.attachments)
					}
					if len(m.mentions) > 0 {
						a.agentMentionChips(m.mentions)
					}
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
			ui.Dynamic(func() {
				text := m.text.Get()
				live := m.live.Get()
				if strings.TrimSpace(text) == "" {
					return
				}
				// Compact error bubble matching Flutter's Error bubble with inline copy.
				if !live && isAgentErrorText(text) {
					maxW := float32(720)
					if compact {
						maxW = 300
					}
					bubble := ui.Row().Style(s.Of(
						s.MaxWidth(maxW), s.Padding(8, 12), s.Gap(8),
						s.Align(s.Center), s.Radius(radiusMd),
						s.Background(p.ContainerHigh),
					))
					bubble.Children(func() {
						ui.Text(text).Style(
							s.FontSize(13), s.LineHeight(1.45), s.TextColor(p.OnSurface),
						)
						iui.CopyButton(text)
					})
					return
				}
				maxW := float32(760)
				if compact {
					maxW = 320
				}
				card := ui.Column().Style(s.Of(
					s.MaxWidth(maxW), s.Width(s.Fill), s.Padding(12, 14),
					s.Radius(radiusMd), s.Background(p.Container),
				))
				card.Children(func() {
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
		a.agentLiveCommandControls(st, m)
	})
}

// agentLiveCommandControls exposes the running command's stdin and stop
// control. The saved password button only appears when a password-credential
// server's credential is loaded (terminal_sudo_autofill_enabled on) and the
// command is actually showing a sudo prompt; it is never sent automatically.
func (a *App) agentLiveCommandControls(st *agentState, m *agentMessage) {
	p := a.colors
	ui.Dynamic(func() {
		if !m.live.Get() || !m.interactive {
			return
		}
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Gap(6), s.PaddingTop(6),
		)).Children(func() {
			row := ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.End)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					iui.TextField(m.input, iui.FieldOptions{
						Label: "Command input", Size: iui.FieldXSmall,
						Placeholder: "Type input for the running command",
					}).Style(s.Width(s.Fill))
				})
				iui.Button("Send input", iui.ButtonOptions{
					Kind: iui.KindNeutral, Size: iui.SizeSmall,
					OnClick: func() { st.sendCommandInput(m.input.Peek()) },
				})
				iui.Button("Stop command", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					OnClick: st.stopActiveCommand,
				})
			})
			_ = row
			ui.Dynamic(func() {
				if !m.prompting.Get() {
					return
				}
				wait := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("Command is waiting for input").Style(
						s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
					)
					if m.hasSavedPassword {
						iui.Button("Send saved password", iui.ButtonOptions{
							Kind: iui.KindNeutral, Size: iui.SizeSmall,
							OnClick: st.sendSavedPassword,
						})
					}
				})
				_ = wait
			})
		})
	})
	_ = p
}

func (a *App) agentAttachmentChips(attachments []agent.AgentAttachment) {
	p := a.colors
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.GapX(6), s.GapY(6)).Children(func() {
		for _, attachment := range attachments {
			label := attachment.Name
			if attachment.Error != "" {
				label += " — " + attachment.Error
			}
			iui.Chip(label)
		}
	})
	_ = p
}

func (a *App) agentMentionChips(mentions []agent.AgentMention) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.GapX(6), s.GapY(6)).Children(func() {
		for _, mention := range mentions {
			iui.Chip(mention.Token())
		}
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

func (a *App) agentComposer(st *agentState, compact bool) {
	p := a.colors
	padX := float32(16)
	if compact {
		padX = 8
	}
	wrap := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.NoShrink(true), s.Padding(8, padX, 10, padX), s.Gap(6),
		s.Background(p.ContainerLow),
	))
	wrap.OnFileDrop(func(paths []string) {
		if st.pending.Peek() != nil {
			return
		}
		for _, path := range paths {
			st.addAttachment(agent.ReadAttachment(filepath.Base(path), path, nil))
		}
	})
	wrap.Children(func() {
		// Queued prompts sit above the composer while a turn is running.
		ui.Dynamic(func() {
			queue := st.queue.Get()
			if len(queue) == 0 {
				return
			}
			ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Gap(4), s.Padding(6, 8),
				s.Radius(iui.RadiusCard), s.Background(p.Container),
			)).Children(func() {
				for index, item := range queue {
					i := index
					queued := item
					label := queued.Text
					if strings.TrimSpace(label) == "" && len(queued.Attachments) > 0 {
						label = queued.Attachments[0].Name
					}
					detail := fmt.Sprintf("Queued · #%d", i+1)
					if n := len(queued.Attachments); n > 0 {
						detail += fmt.Sprintf(" · %d attachments", n)
					}
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Gap(8), s.Align(s.Center),
						s.Padding(4, 6), s.Radius(iui.RadiusMark),
					))
					row.Children(func() {
						col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
						col.Children(func() {
							ui.Text(label).Style(
								s.FontSize(12), s.TextColor(p.OnSurface),
								s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
							)
							ui.Text(detail).Style(s.FontSize(10.5), s.TextColor(p.Outline))
						})
						iui.Button("Steer", iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { st.steerQueued(i) },
						})
						iui.Button("Remove", iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { st.removeQueued(i) },
						})
					})
				}
			})
		})
		// Attachments queued for the next turn.
		ui.Dynamic(func() {
			attachments := st.attachments.Get()
			if len(attachments) == 0 {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.GapX(8), s.GapY(6)).Children(func() {
				for index, attachment := range attachments {
					i := index
					tile := attachment
					tileRow := ui.Row().Style(s.Of(
						s.Gap(6), s.Align(s.Center), s.Padding(4, 8),
						s.Radius(iui.RadiusMark), s.Background(p.ContainerLowest),
						s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
					))
					if !tile.IsImage {
						tileRow.OnClick(func() { st.openEditAttachment(i) })
					}
					tileRow.Children(func() {
						if tile.IsImage {
							iui.ImageIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant))
						} else {
							iui.DescriptionIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant))
						}
						ui.Column().Style(s.Gap(1)).Children(func() {
							ui.Text(tile.Name).Style(
								s.FontSize(12), s.TextColor(p.OnSurface), s.NoWrap(true),
							)
							subtitle := ""
							if tile.Error != "" {
								subtitle = tile.Error
							} else if tile.IsImage {
								subtitle = agent.FormatAttachmentBytes(tile.ByteSize)
							} else {
								subtitle = fmt.Sprintf("%s characters",
									agent.FormatAttachmentCharacters(tile.CharacterCount()))
							}
							ui.Text(subtitle).Style(
								s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant),
								s.NoWrap(true), s.MaxLines(1),
							)
						})
						if !tile.IsImage && tile.Error == "" {
							iui.IconButton("Edit attachment "+tile.Name, iui.DescriptionIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { st.openEditAttachment(i) },
							})
						}
						iui.IconButton("Remove attachment "+tile.Name, iui.CloseIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { st.removeAttachment(i) },
						})
					})
				}
			})
		})
		// Picked resources.
		ui.Dynamic(func() {
			mentions := st.mentions.Get()
			if len(mentions) == 0 {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.GapX(6), s.GapY(4)).Children(func() {
				for index, mention := range mentions {
					i := index
					chosen := mention
					chip := ui.Row().Style(s.Of(
						s.Gap(4), s.Align(s.Center), s.Padding(2, 6),
						s.Radius(iui.RadiusMark), s.Background(p.SecondaryContainer),
					))
					chip.Children(func() {
						ui.Text(chosen.Token()).Style(
							iui.MonoStyle, s.FontSize(11.5), s.TextColor(p.OnSecondaryContainer),
						)
						iui.IconButton("Remove mention "+chosen.Name, iui.CloseIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { st.removeMention(i) },
						})
					})
				}
			})
		})
		var area *ui.TextAreaElement
		// Mention picker overlay.
		ui.Dynamic(func() {
			draft := st.draft.Get()
			_ = draft
			_ = st.mentions.Get()
			_ = st.mentionHighlight.Get()
			_ = st.mentionDismissed.Get()
			_ = st.a.servers.Get()
			_ = st.a.snippets.Get()
			_ = st.a.agentSkills.Get()
			if st.working.Peek() && area == nil {
				return
			}
			if st.pending.Peek() != nil || area == nil {
				return
			}
			token, ok := st.mentionTokenAt(area)
			if !ok {
				return
			}
			if st.mentionDismissed.Get() == mentionTokenKey(token) {
				return
			}
			matches := st.mentionMatches(token)
			box := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Gap(2), s.Padding(4, 6),
				s.Radius(iui.RadiusCard), s.Background(p.Container),
				s.BorderWidth(1), s.BorderColor(p.OutlineVariant),
			))
			box.Children(func() {
				if len(matches) == 0 {
					ui.Text("No matching resources").Style(
						s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
					)
					return
				}
				for index, candidate := range matches {
					idx := index
					choice := candidate
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Gap(8), s.Align(s.Center),
						s.Padding(4, 6), s.Radius(iui.RadiusMark),
					))
					if idx == st.mentionHighlight.Peek() {
						row.Style(s.Background(p.ContainerLowest))
					}
					row.OnClick(func() { st.acceptMention(choice, token, area) })
					row.Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
							ui.Text(choice.Name).Style(
								s.FontSize(12), s.TextColor(p.OnSurface), s.NoWrap(true),
							)
							detail := string(choice.Kind)
							if choice.Detail != "" {
								detail += " · " + choice.Detail
							}
							ui.Text(detail).Style(
								s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant), s.NoWrap(true),
							)
						})
						ui.Text(choice.Token()).Style(
							iui.MonoStyle, s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						)
					})
				}
			})
		})
		row := ui.Row().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(8))
		row.Children(func() {
			ui.Dynamic(func() {
				disabled := st.pending.Get() != nil
				iui.IconButton("Attach files", iui.AttachFileIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeMedium, Disabled: disabled,
					OnClick: st.openAttachDialog,
				})
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				area = ui.TextAreaBase(st.draft)
				area.Label("Message the agent")
				area.CaretGlide(iui.CaretGlideDuration)
				area.FocusRing(false)
				area.Placeholder("Describe a task for the assistant…")
				area.BaseStyle(s.Of(
					s.Height(40), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0),
					s.Padding(9, 8), s.Radius(radiusSm), s.BorderWidth(0),
					s.Background(s.Transparent),
					s.Hover(s.Background(s.Transparent)),
					s.FocusWithin(s.Background(s.Transparent)),
					s.Font(iui.FontSans), s.FontSize(13.5), s.LineHeight(1.5),
					s.TextColor(p.OnSurface), s.CaretColor(p.Primary),
					s.PlaceholderColor(p.OnSurfaceVariant.Alpha(0.72)),
				))
				area.OnChange(func() { st.handleDraftChange(area) })
				area.OnPaste(func(text string) bool {
					if len([]rune(text)) < agent.PasteTextAttachmentChars {
						return false
					}
					st.addTextAttachment(text)
					return true
				})
				area.OnTextKey(func(k ui.TextKey) bool {
					return st.handleComposerKey(k, area)
				})
			})
			ui.Dynamic(func() {
				if st.working.Get() {
					iui.IconButton("Stop", iui.StopIcon, iui.ButtonOptions{
						Kind: iui.KindNeutral, Size: iui.SizeMedium, OnClick: st.stop,
					})
					disabled := !st.canSubmit()
					iui.IconButton("Queue message", iui.ScheduleIcon, iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeMedium, Disabled: disabled, OnClick: st.submit,
					})
					return
				}
				disabled := !st.canSubmit()
				iui.IconButton("Send", iui.SendIcon, iui.ButtonOptions{
					Kind: iui.KindPrimary, Size: iui.SizeMedium, Disabled: disabled, OnClick: st.submit,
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
		footer := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true))
		footer.Children(func() {
			a.agentReasoningPill()
			ui.Dynamic(func() {
				label := st.contextMeterLabel()
				if label == "" {
					return
				}
				ui.Text("Context "+label).Style(s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant))
			})
			if !compact {
				ui.Box().Style(s.Grow(1))
				ui.Text("Actions wait for approval per the run policy in Settings → Agent.").Style(
					s.FontSize(11), s.TextColor(p.Outline),
				)
			}
		})
	})
}

// agentReasoningPill mirrors Flutter's _ReasoningPill: a rounded tonal pill
// with the psychology icon and Low / Medium / High chips. Clicking the active
// level resets back to modelDefault.
func (a *App) agentReasoningPill() {
	p := a.colors
	sig := a.stringSignal(settings.KeyAgentReasoning)
	levels := []struct{ value, label string }{
		{"low", "Low"},
		{"medium", "Medium"},
		{"high", "High"},
	}
	pill := ui.Row().Style(s.Of(
		s.Padding(2), s.Gap(2), s.Align(s.Center),
		s.Radius(radiusPill), s.Background(p.ContainerHigh),
	))
	pill.Children(func() {
		ui.Box().Style(s.Padding(0, 4, 0, 6), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			psychologyIcon.Element(14).Style(s.TextColor(p.OnSurfaceVariant))
		})
		ui.Dynamic(func() {
			current := sig.Get()
			for _, lvl := range levels {
				entry := lvl
				selected := current == entry.value
				bg := s.Transparent
				fg := p.OnSurfaceVariant
				weight := s.Medium
				if selected {
					bg = p.PrimaryContainer
					fg = p.OnPrimaryContainer
					weight = s.Semibold
				}
				btn := ui.ButtonBase().Label("Reasoning " + entry.label).Style(s.Of(
					s.Padding(4, 10), s.Radius(radiusPill), s.Background(bg),
					s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(p.ContainerHighest)),
				))
				if selected {
					btn.Style(s.Hover(s.Background(p.PrimaryContainer)))
				}
				btn.OnClick(func() {
					next := entry.value
					if sig.Peek() == entry.value {
						next = "modelDefault"
					}
					a.setStringSetting(settings.KeyAgentReasoning, next)
				})
				btn.Children(func() {
					ui.Text(entry.label).Style(
						s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(weight),
						s.TextColor(fg), s.NoWrap(true),
					)
				})
			}
		})
	})
}

// canSubmit reports whether the composer holds something sendable and no
// unsendable attachment or pending proposal holds the turn.
func (st *agentState) canSubmit() bool {
	if st.pending.Get() != nil {
		return false
	}
	attachments := st.attachments.Get()
	if hasFailedAttachment(attachments) {
		return false
	}
	return strings.TrimSpace(st.draft.Get()) != "" || hasSendableAttachment(attachments)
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
					if isPersonalityProvider(pr) {
						iui.Chip("Managed by Solarpass")
					} else {
						iui.Button("Edit", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.openProviderEditor(&pr) }})
						iui.Button("Delete", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.deleteProvider(pr) }})
					}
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
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
	row.Children(func() {
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3))
		col.Children(func() {
			ui.Text("MCP servers").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(a.colors.OnSurface))
			ui.Text("Paste an MCP config JSON to add or update servers, or configure a stdio server by hand.").Style(
				s.FontSize(12), s.TextColor(a.colors.OnSurfaceVariant), s.LineHeight(1.45),
			)
		})
		iui.Button("Import MCP config", iui.ButtonOptions{Kind: iui.KindNeutral, Size: iui.SizeSmall, OnClick: st.openMCPImport})
		iui.Button("Add MCP server", iui.ButtonOptions{Kind: iui.KindNeutral, Size: iui.SizeSmall, OnClick: func() { st.openMCPEditor(nil) }})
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
					iui.Button("Restart", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() { st.restartMCP(srv) }})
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
	appDialog(st.providerOpen, iui.DialogOptions{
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
	appDialog(st.skillOpen, iui.DialogOptions{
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
	appDialog(st.mcpOpen, iui.DialogOptions{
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
	appDialog(st.mcpImportOpen, iui.DialogOptions{
		Title: "Import MCP config", MaxWidth: 640, MaxHeight: 760,
		OnClose: st.closeMCPImport,
	}, func() { a.agentMCPImportBody(st) })
	appDialog(st.attachOpen, iui.DialogOptions{
		Title: "Attach file", MaxWidth: 520,
		OnClose: st.cancelAttachDialog,
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			iui.TextField(st.attachPath, iui.FieldOptions{
				Label: "File path", Placeholder: "/path/to/file or image",
			}).Style(s.Width(s.Fill))
			ui.Text("Reads a text file as an attachment, or an image as a data URL.").Style(
				s.FontSize(11.5), s.TextColor(iui.Dim),
			)
			ui.DynamicOn(st.attachError.Get, func(message string) {
				if message != "" {
					iui.Note(iui.ToneDanger, message)
				}
			})
			dialogActions("Cancel", st.cancelAttachDialog, "Attach", iui.ToneNeutral, st.confirmAttachFile, nil)
		})
	})
	appDialog(st.editAttachOpen, iui.DialogOptions{
		Title: "Edit attachment", MaxWidth: 640, MaxHeight: 640,
		OnClose: st.cancelEditAttachment,
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.DynamicOn(st.editAttachName.Get, func(name string) {
				ui.Text(name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			})
			iui.TextArea(st.editAttachText, iui.FieldOptions{
				Label: "Attachment text", Placeholder: "Attachment contents",
			}).Style(s.Of(s.MinHeight(220), s.Width(s.Fill)))
			dialogActions("Cancel", st.cancelEditAttachment, "Save", iui.ToneNeutral, st.saveEditAttachment, nil)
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
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.End)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Dynamic(func() {
					names := make([]string, 0, len(agentProviderPresets))
					for _, preset := range agentProviderPresets {
						names = append(names, preset.Name)
					}
					sel := iui.Select(form.preset, names, iui.SelectOptions{
						Label: "Provider preset", Placeholder: "Choose a provider preset",
					})
					sel.OnChange(func() { st.applyProviderPreset(form) })
				})
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				iui.TextField(form.name, iui.FieldOptions{Label: "Name", Placeholder: "OpenAI"}).Style(s.Width(s.Fill))
			})
		})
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
		a.agentProviderModelsSection(st, form)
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
		ui.Text("MCP servers are launched as local processes and expose extra tools to the agent. Tool calls still require your approval.").Style(
			s.FontSize(11.5), s.TextColor(iui.Dim), s.LineHeight(1.45),
		)
		iui.TextField(form.name, iui.FieldOptions{Label: "Name", Placeholder: "filesystem"}).Style(s.Width(s.Fill))
		iui.TextField(form.command, iui.FieldOptions{Label: "Command", Placeholder: "npx"}).Style(s.Width(s.Fill))
		iui.TextArea(form.args, iui.FieldOptions{
			Label: "Arguments", Placeholder: "One argument per line\n-y\n@modelcontextprotocol/server-filesystem\n/srv",
		}).Style(s.Of(s.Width(s.Fill), s.MinHeight(96)))
		iui.TextArea(form.env, iui.FieldOptions{
			Label: "Environment", Placeholder: "KEY=VALUE lines or a JSON object,\ne.g. {\"API_KEY\": \"value\"}",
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
