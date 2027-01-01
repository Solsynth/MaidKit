package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Service turns a chat request into a streamed completion and one parsed
// turn, applying the personality, language, privacy and redaction rules.
type Service struct {
	Config              Config
	Client              *Client
	Personality         string
	UILanguage          string
	HideServerAddresses bool
	ReasoningEffort     string
	Secrets             *SecretRedactor
}

// Options fills the parts of ContextOptions the service owns.
func (s *Service) options(o ContextOptions) ContextOptions {
	o.HideServerAddresses = s.HideServerAddresses
	o.Personality = s.Personality
	o.UILanguage = s.UILanguage
	o.SecretRedaction = s.Secrets != nil
	return o
}

// Request sends the prompt with its conversation history and returns the
// parsed turn. onText receives the accumulated visible reply text as it
// streams.
func (s *Service) Request(
	ctx context.Context,
	o ContextOptions,
	content any,
	history []map[string]any,
	onText func(string),
) (*Turn, error) {
	messages := make([]map[string]any, 0, len(history)+2)
	messages = append(messages, map[string]any{"role": "system", "content": SystemPrompt(s.options(o))})
	messages = append(messages, history...)
	messages = append(messages, map[string]any{"role": "user", "content": content})
	return s.chat(ctx, o, messages, onText)
}

// EstimateStaticTokens estimates the parts of a request that do not move while
// the prompt is written: the system prompt and every tool schema.
func (s *Service) EstimateStaticTokens(o ContextOptions) int {
	options := s.options(o)
	return EstimateTokens(SystemPrompt(options)) + EstimateTools(ToolSchemas(o.MCPTools, o.Skills))
}

// ContinueAfterExecution sends the approved tool call with its result and
// returns the model's next turn. Only the approved call is replayed.
func (s *Service) ContinueAfterExecution(
	ctx context.Context,
	o ContextOptions,
	history []map[string]any,
	proposal *Proposal,
	result string,
	onText func(string),
) (*Turn, error) {
	messages := make([]map[string]any, 0, len(history)+3)
	messages = append(messages, map[string]any{"role": "system", "content": SystemPrompt(s.options(o))})
	messages = append(messages, history...)
	messages = append(messages, ProposalAssistantMessage(proposal))
	messages = append(messages, ToolResultMessage(proposal, result))
	return s.chat(ctx, o, messages, onText)
}

// ProposalAssistantMessage is the assistant message a continuation request
// replays: only the approved tool call, with the reasoning content the
// provider returned.
func ProposalAssistantMessage(proposal *Proposal) map[string]any {
	assistant := cloneMessage(proposal.AssistantMessage)
	if assistant["role"] == nil {
		assistant["role"] = "assistant"
	}
	if assistant["content"] == nil {
		assistant["content"] = ""
	}
	if proposal.Reasoning != "" {
		assistant["reasoning_content"] = proposal.Reasoning
	}
	assistant["tool_calls"] = []ToolCall{proposal.ToolCall}
	return assistant
}

// ToolResultMessage is the tool message that answers the approved call.
func ToolResultMessage(proposal *Proposal, result string) map[string]any {
	id := proposal.ToolCall.ID
	if id == "" {
		id = "approved-action"
	}
	return map[string]any{
		"role":         "tool",
		"tool_call_id": id,
		"content":      result,
	}
}

func (s *Service) chat(ctx context.Context, o ContextOptions, messages []map[string]any, onText func(string)) (*Turn, error) {
	tools := ToolSchemas(o.MCPTools, o.Skills)
	outbound := messages
	if s.Secrets != nil {
		outbound = s.Secrets.RedactMessages(messages)
	}
	emit := onText
	if s.Secrets != nil && onText != nil {
		emit = func(accumulated string) { onText(s.Secrets.RestoreStreamingText(accumulated)) }
	}
	client := s.Client
	if client == nil {
		client = NewClient()
	}
	result, err := client.StreamChat(ctx, s.Config, outbound, tools, s.ReasoningEffort, emit)
	if err == nil && result != nil {
		result.EstimatedPromptTokens = EstimateMessages(outbound) + EstimateTools(tools)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if s.Secrets != nil {
		result.Text = s.Secrets.Restore(result.Text)
		result.Reasoning = s.Secrets.Restore(result.Reasoning)
		for i := range result.ToolCalls {
			result.ToolCalls[i].Function.Arguments = s.Secrets.RestoreJSONArguments(result.ToolCalls[i].Function.Arguments)
		}
		if onText != nil && result.Text != "" {
			onText(result.Text)
		}
	}
	return turnFromResult(result)
}

func turnFromResult(result *ChatResult) (*Turn, error) {
	text := strings.TrimSpace(result.Text)
	assistant := map[string]any{"role": "assistant", "content": result.Text}
	if len(result.ToolCalls) > 0 {
		assistant["tool_calls"] = result.ToolCalls
	}
	if result.Reasoning != "" {
		assistant["reasoning_content"] = result.Reasoning
	}
	turn := &Turn{
		Text:                  text,
		Assistant:             assistant,
		Reasoning:             result.Reasoning,
		Usage:                 result.Usage,
		EstimatedPromptTokens: result.EstimatedPromptTokens,
	}
	if len(result.ToolCalls) == 0 {
		return turn, nil
	}
	call := result.ToolCalls[0]
	kind, err := ActionKindForTool(call.Function.Name)
	if err != nil {
		return nil, err
	}
	arguments := map[string]any{}
	if raw := strings.TrimSpace(call.Function.Arguments); raw != "" {
		if err := json.Unmarshal([]byte(raw), &arguments); err != nil {
			return nil, fmt.Errorf("agent: tool %s arguments are not JSON: %w", call.Function.Name, err)
		}
	}
	explanation := ""
	if text != "" {
		explanation = text
	}
	turn.Proposal = &Proposal{
		Kind:             kind,
		Arguments:        arguments,
		ToolCall:         call,
		AssistantMessage: assistant,
		Explanation:      explanation,
		Reasoning:        result.Reasoning,
	}
	return turn, nil
}

func cloneMessage(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src)+1)
	for k, v := range src {
		switch value := v.(type) {
		case []ToolCall:
			dst[k] = append([]ToolCall(nil), value...)
		default:
			dst[k] = value
		}
	}
	return dst
}
