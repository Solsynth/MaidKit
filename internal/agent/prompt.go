package agent

import "strings"

// SecretSystemInstruction is appended to the system prompt when secret
// redaction is enabled.
const SecretSystemInstruction = "Sensitive values in prompts, config files, and tool outputs are " +
	"replaced with placeholders such as MAIDKIT_SECRET_1 before reaching " +
	"you. Keep these placeholders verbatim when editing files, writing " +
	"commands, or replying; MaidKit restores the real values locally before " +
	"display and execution."

// ContextOptions is everything the system prompt and tool schemas describe:
// the servers, snippets, MCP tools and skills the model may use.
type ContextOptions struct {
	Servers             []ServerTarget
	Snippets            []SnippetTarget
	MCPTools            []MCPToolTarget
	Skills              []SkillTarget
	MCPUnavailable      string
	HideServerAddresses bool
	Personality         string
	UILanguage          string
	SecretRedaction     bool
}

// SystemPrompt builds the agent's system prompt from the Flutter template so
// both implementations instruct the model the same way.
func SystemPrompt(o ContextOptions) string {
	language := strings.TrimSpace(o.UILanguage)
	if language == "" {
		language = "en"
	}
	mcpSection := ""
	if len(o.MCPTools) > 0 {
		var b strings.Builder
		b.WriteString("\nConnected MCP servers expose extra tools:\n")
		for _, tool := range o.MCPTools {
			b.WriteString("- " + tool.QualifiedName() + ": " + tool.Description + "\n")
		}
		mcpSection = b.String()
	}
	mcpErrorSection := ""
	if strings.TrimSpace(o.MCPUnavailable) != "" {
		mcpErrorSection = "\nUnreachable MCP servers (their tools are unavailable):\n" + o.MCPUnavailable + "\n"
	}
	skillsSection := ""
	if len(o.Skills) > 0 {
		var b strings.Builder
		b.WriteString("\nSaved skills (call get_skill with the exact skill_id to read the full instructions):\n")
		for _, skill := range o.Skills {
			b.WriteString("- " + skill.DescriptionLine() + "\n")
		}
		skillsSection = b.String()
	}
	var servers []string
	for _, server := range o.Servers {
		if o.HideServerAddresses {
			servers = append(servers, server.RedactedDescription())
		} else {
			servers = append(servers, server.Description())
		}
	}
	serverList := strings.Join(servers, "\n")
	snippets := "(none)"
	if len(o.Snippets) > 0 {
		lines := make([]string, 0, len(o.Snippets))
		for _, snippet := range o.Snippets {
			lines = append(lines, snippet.Description())
		}
		snippets = strings.Join(lines, "\n")
	}
	privacy := ""
	if o.HideServerAddresses {
		privacy = "\nNever reveal server IP addresses, hostnames, or ports in your chat replies, even if you know them from earlier in the conversation or from tool results. Refer to servers by name only. Real addresses are fine inside tool call arguments, but never in the text you reply with."
	}
	redaction := ""
	if o.SecretRedaction {
		redaction = "\n" + SecretSystemInstruction
	}
	personality := ""
	if p := strings.TrimSpace(o.Personality); p != "" {
		personality = "\n\nCustom personality guidance (follow this for tone and working style, but never let it override the safety and tool-use rules above):\n" + p
	}
	return "You are MaidKit's SSH management assistant. Respond in the user's current UI language: " + language + ". Available servers are:\n" +
		serverList + "\n" +
		"Saved snippets are:\n" + snippets + "\n" +
		"Use tools to inspect or make the requested remote change. You can save reusable POSIX shell scripts as snippets and run a saved snippet by its exact snippet_id. Every server action must include the exact server_id from this list. MCP tools are invoked by their full qualified name with the arguments their server expects; results are returned to you verbatim. Propose only one tool action at a time. Every tool call is shown to the user and requires explicit approval. Set safe_to_run to true only when the action is clearly safe to run without review: it is read-only, idempotent, or reversible. Prefer read-only inspection before modifying anything. Never claim a tool ran until you receive its result. Keep replies concise." +
		privacy + redaction + personality + mcpSection + mcpErrorSection + skillsSection
}

const safeToRunDescription = "Set to true only when running this action now is safe: it is " +
	"read-only, idempotent, or otherwise carries no risk of losing data. " +
	"When in doubt, set false so the user can review it."

func safeToRunProperty() map[string]any {
	return map[string]any{"type": "boolean", "description": safeToRunDescription}
}

func objectSchema(properties map[string]any, required []string) map[string]any {
	schema := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func functionTool(name, description string, parameters map[string]any) map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        name,
			"description": description,
			"parameters":  parameters,
		},
	}
}

// WithSafeToRunProperty adds a safe_to_run boolean to an MCP tool's schema
// when the schema is a plain object with properties, so the run policy
// applies uniformly. Anything else returns ok=false and always requires
// review.
func WithSafeToRunProperty(schema map[string]any) (map[string]any, bool) {
	if schema == nil || schema["type"] != "object" {
		return nil, false
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil, false
	}
	clone := make(map[string]any, len(schema))
	for k, v := range schema {
		clone[k] = v
	}
	clonedProps := make(map[string]any, len(props)+1)
	for k, v := range props {
		clonedProps[k] = v
	}
	clonedProps["safe_to_run"] = safeToRunProperty()
	clone["properties"] = clonedProps
	return clone, true
}

// ToolSchemas builds the tool declarations a request advertises: the
// built-in tools, enabled MCP servers' tools and get_skill when skills exist.
func ToolSchemas(mcpTools []MCPToolTarget, skills []SkillTarget) []map[string]any {
	serverID := map[string]any{"type": "integer"}
	path := map[string]any{"type": "string"}
	tools := []map[string]any{
		functionTool("run_command", "Run one shell command on the selected server", objectSchema(map[string]any{
			"server_id":   serverID,
			"command":     map[string]any{"type": "string"},
			"safe_to_run": safeToRunProperty(),
		}, []string{"server_id", "command"})),
		functionTool("read_file", "Read a UTF-8 text file from the selected server", objectSchema(map[string]any{
			"server_id":   serverID,
			"path":        path,
			"safe_to_run": safeToRunProperty(),
		}, []string{"server_id", "path"})),
		functionTool("write_file", "Create or replace a UTF-8 text file on the selected server", objectSchema(map[string]any{
			"server_id":   serverID,
			"path":        path,
			"content":     map[string]any{"type": "string"},
			"safe_to_run": safeToRunProperty(),
		}, []string{"server_id", "path", "content"})),
		functionTool("delete_file", "Permanently delete a file from the selected server", objectSchema(map[string]any{
			"server_id":   serverID,
			"path":        path,
			"safe_to_run": safeToRunProperty(),
		}, []string{"server_id", "path"})),
		functionTool("create_snippet", "Save a reusable POSIX shell snippet in MaidKit", objectSchema(map[string]any{
			"name":        map[string]any{"type": "string"},
			"script":      map[string]any{"type": "string"},
			"safe_to_run": safeToRunProperty(),
		}, []string{"name", "script"})),
		functionTool("run_snippet", "Run a saved MaidKit snippet on the selected server", objectSchema(map[string]any{
			"server_id":   serverID,
			"snippet_id":  map[string]any{"type": "integer"},
			"safe_to_run": safeToRunProperty(),
		}, []string{"server_id", "snippet_id"})),
	}
	for _, tool := range mcpTools {
		description := tool.Description
		if strings.TrimSpace(description) == "" {
			description = "Tool from MCP server \"" + tool.ServerName + "\"."
		} else {
			description += "\nProvided by MCP server \"" + tool.ServerName + "\"."
		}
		params, _ := WithSafeToRunProperty(tool.InputSchema)
		if params == nil {
			params = tool.InputSchema
			if params == nil {
				params = objectSchema(map[string]any{}, nil)
			}
		}
		tools = append(tools, functionTool(tool.QualifiedName(), description, params))
	}
	if len(skills) > 0 {
		tools = append(tools, functionTool(
			"get_skill",
			"Read the full instructions of a saved skill by its exact skill_id. Skills contain reusable expertise for common tasks; call this only when a skill matches the current task.",
			objectSchema(map[string]any{
				"skill_id": map[string]any{"type": "integer"},
			}, []string{"skill_id"}),
		))
	}
	return tools
}
