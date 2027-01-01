// Package agent implements MaidKit's native AI agent: an OpenAI-compatible
// streaming chat client, its tool protocol, and the remote, file and MCP
// actions its proposals run through.
package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ActionKind is what a tool proposal asks MaidKit to do.
type ActionKind string

const (
	ActionCommand       ActionKind = "command"
	ActionReadFile      ActionKind = "readFile"
	ActionWriteFile     ActionKind = "writeFile"
	ActionDeleteFile    ActionKind = "deleteFile"
	ActionCreateSnippet ActionKind = "createSnippet"
	ActionRunSnippet    ActionKind = "runSnippet"
	ActionMCPToolCall   ActionKind = "mcpToolCall"
	ActionGetSkill      ActionKind = "getSkill"
)

// ServerTarget is one server the model may address by id.
type ServerTarget struct {
	ID       int64
	Name     string
	Host     string
	Username string
}

// Description is how the server is listed in the system prompt.
func (s ServerTarget) Description() string {
	return fmt.Sprintf("%d: %s (%s@%s)", s.ID, s.Name, s.Username, s.Host)
}

// RedactedDescription omits the address when address hiding is enabled.
func (s ServerTarget) RedactedDescription() string {
	return fmt.Sprintf("%d: %s (%s)", s.ID, s.Name, s.Username)
}

// SnippetTarget is one saved snippet the model may run by id.
type SnippetTarget struct {
	ID   int64
	Name string
}

func (s SnippetTarget) Description() string { return fmt.Sprintf("%d: %s", s.ID, s.Name) }

// SkillTarget is one enabled skill listed for the model.
type SkillTarget struct {
	ID          int64
	Name        string
	Description string
}

// DescriptionLine is the one-line skill entry in the system prompt.
func (s SkillTarget) DescriptionLine() string {
	if s.Description == "" {
		return fmt.Sprintf("#%d: %s", s.ID, s.Name)
	}
	return fmt.Sprintf("#%d: %s — %s", s.ID, s.Name, s.Description)
}

// MCPToolTarget is one tool exposed by a connected MCP server.
type MCPToolTarget struct {
	ServerID    int64
	ServerName  string
	Name        string
	Description string
	InputSchema map[string]any
}

// QualifiedName is the tool name the model sees, unique across servers.
func (t MCPToolTarget) QualifiedName() string {
	return fmt.Sprintf("mcp_%d__%s", t.ServerID, t.Name)
}

// BareToolName strips the mcp_<server>__ prefix from a qualified tool name.
func BareToolName(qualified string) string {
	if sep := strings.Index(qualified, "__"); sep >= 0 {
		return qualified[sep+2:]
	}
	return qualified
}

// ToolCall is one OpenAI function call.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction is the function name and its JSON arguments.
type ToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Usage is the token report a provider returns, when it returns one. It
// accepts both the OpenAI (prompt/completion) and chat (input/output) key
// spellings.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Empty reports whether the report carried no token counts at all.
func (u *Usage) Empty() bool {
	return u == nil || (u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0)
}

// UnmarshalJSON reads prompt_tokens|input_tokens, completion_tokens|
// output_tokens and total_tokens, filling total from the parts when absent.
func (u *Usage) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var raw map[string]any
	if err := decoder.Decode(&raw); err != nil {
		return err
	}
	first := func(keys ...string) int {
		for _, key := range keys {
			if value, ok := raw[key]; ok {
				if n := usageInt(value); n != 0 {
					return n
				}
			}
		}
		return 0
	}
	u.PromptTokens = first("prompt_tokens", "input_tokens")
	u.CompletionTokens = first("completion_tokens", "output_tokens")
	u.TotalTokens = first("total_tokens")
	if u.TotalTokens == 0 {
		u.TotalTokens = u.PromptTokens + u.CompletionTokens
	}
	return nil
}

func usageInt(value any) int {
	switch v := value.(type) {
	case json.Number:
		n, _ := strconv.Atoi(v.String())
		return n
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	}
	return 0
}

// UsageFromJSON reads a response usage bag, returning nil when it reports
// nothing. It accepts decoded maps as well as raw JSON bytes.
func UsageFromJSON(raw any) *Usage {
	switch value := raw.(type) {
	case nil:
		return nil
	case *Usage:
		if value.Empty() {
			return nil
		}
		return value
	case Usage:
		if value.Empty() {
			return nil
		}
		return &value
	case []byte:
		var usage Usage
		if err := json.Unmarshal(value, &usage); err != nil {
			return nil
		}
		if usage.Empty() {
			return nil
		}
		return &usage
	case string:
		return UsageFromJSON([]byte(value))
	case map[string]any:
		first := func(keys ...string) int {
			for _, key := range keys {
				if v, ok := value[key]; ok {
					if n := usageInt(v); n != 0 {
						return n
					}
				}
			}
			return 0
		}
		usage := &Usage{
			PromptTokens:     first("prompt_tokens", "input_tokens"),
			CompletionTokens: first("completion_tokens", "output_tokens"),
			TotalTokens:      first("total_tokens"),
		}
		if usage.TotalTokens == 0 {
			usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
		}
		if usage.Empty() {
			return nil
		}
		return usage
	}
	return nil
}

// Proposal is one tool call the model asked for.
type Proposal struct {
	Kind             ActionKind
	Arguments        map[string]any
	ToolCall         ToolCall
	AssistantMessage map[string]any
	Explanation      string
	Reasoning        string
}

// ServerID is the server_id argument, when present.
func (p *Proposal) ServerID() (int64, bool) {
	return intArg(p.Arguments, "server_id")
}

// MCPServerID is the server id embedded in a qualified MCP tool name.
func (p *Proposal) MCPServerID() (int64, bool) {
	name := p.ToolCall.Function.Name
	if !strings.HasPrefix(name, "mcp_") {
		return 0, false
	}
	sep := strings.Index(name, "__")
	if sep < 0 {
		return 0, false
	}
	var id int64
	if _, err := fmt.Sscanf(name[4:sep], "%d", &id); err != nil {
		return 0, false
	}
	return id, true
}

// ArgString returns a string argument.
func (p *Proposal) ArgString(key string) string { return stringArg(p.Arguments, key) }

// ArgInt returns an integer argument.
func (p *Proposal) ArgInt(key string) (int64, bool) { return intArg(p.Arguments, key) }

// SafeToRun reports whether the model flagged the action as safe, or the
// action is read-only by nature.
func (p *Proposal) SafeToRun() bool {
	if p.Arguments != nil {
		if safe, ok := p.Arguments["safe_to_run"].(bool); ok {
			return safe
		}
	}
	return p.Kind == ActionReadFile || p.Kind == ActionGetSkill
}

// Title is the short label of the action.
func (p *Proposal) Title() string {
	switch p.Kind {
	case ActionCommand:
		return "Run command"
	case ActionReadFile:
		return "Read file"
	case ActionWriteFile:
		return "Write file"
	case ActionDeleteFile:
		return "Delete file"
	case ActionCreateSnippet:
		return "Create snippet"
	case ActionRunSnippet:
		return "Run snippet"
	case ActionMCPToolCall:
		return "MCP tool call"
	case ActionGetSkill:
		return "Read skill"
	default:
		return "Agent action"
	}
}

// Detail is the human-readable preview shown before approval.
func (p *Proposal) Detail() string {
	switch p.Kind {
	case ActionCommand:
		return stringArg(p.Arguments, "command")
	case ActionReadFile, ActionWriteFile, ActionDeleteFile:
		return stringArg(p.Arguments, "path")
	case ActionCreateSnippet:
		return strings.TrimSpace(stringArg(p.Arguments, "name")) + "\n\n" + stringArg(p.Arguments, "script")
	case ActionRunSnippet:
		id, _ := intArg(p.Arguments, "snippet_id")
		return fmt.Sprintf("Snippet #%d", id)
	case ActionMCPToolCall:
		args := map[string]any{}
		for k, v := range p.Arguments {
			if k != "safe_to_run" {
				args[k] = v
			}
		}
		data, _ := json.Marshal(args)
		return p.ToolCall.Function.Name + "\n" + string(data)
	case ActionGetSkill:
		id, _ := intArg(p.Arguments, "skill_id")
		return fmt.Sprintf("Skill #%d", id)
	default:
		return ""
	}
}

// Turn is one model response: either final text or one tool proposal.
type Turn struct {
	Text      string
	Proposal  *Proposal
	Assistant map[string]any
	Reasoning string
	Usage     *Usage
	// EstimatedPromptTokens counts the request this call sent, standing in
	// for Usage on providers that report nothing.
	EstimatedPromptTokens int
}

// ActionKindForTool maps a tool name to what it does.
func ActionKindForTool(name string) (ActionKind, error) {
	switch name {
	case "run_command":
		return ActionCommand, nil
	case "read_file":
		return ActionReadFile, nil
	case "write_file":
		return ActionWriteFile, nil
	case "delete_file":
		return ActionDeleteFile, nil
	case "create_snippet":
		return ActionCreateSnippet, nil
	case "run_snippet":
		return ActionRunSnippet, nil
	case "get_skill":
		return ActionGetSkill, nil
	}
	if strings.HasPrefix(name, "mcp_") {
		return ActionMCPToolCall, nil
	}
	return "", fmt.Errorf("agent: unsupported tool %q", name)
}

func stringArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	s, _ := args[key].(string)
	return s
}

func intArg(args map[string]any, key string) (int64, bool) {
	if args == nil {
		return 0, false
	}
	switch v := args[key].(type) {
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	}
	return 0, false
}
