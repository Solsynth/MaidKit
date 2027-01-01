// Package localmcp serves this vault's resources to local Model Context
// Protocol clients over loopback HTTP, speaking the MCP HTTP+SSE transport
// (GET /sse, POST /message) with a JSON-RPC protocol handler.
package localmcp

import (
	"context"
	"fmt"
)

// ProtocolVersion is the MCP protocol version advertised in initialize.
const ProtocolVersion = "2025-06-18"

// DefaultPort avoids common development-server ports.
const DefaultPort = 8746

// Executor is the app-supplied tool surface. The protocol handler owns the
// JSON-RPC framing and calls into the executor for tool listings and calls.
type Executor interface {
	// ToolDefinitions lists the tools this server exposes. The definitions
	// are returned to clients for tools/list and named in GET /status.
	ToolDefinitions() []ToolDefinition
	// Call runs one tool. Return a ToolError for failures the client should
	// see as a tools/call result with isError true (bad arguments, approval
	// unavailable, unknown resource). Any other error becomes a JSON-RPC
	// internal error, matching the Flutter server.
	Call(ctx context.Context, name string, arguments map[string]any, callerLabel string) (ToolResult, error)
}

// ToolDefinition is one MCP tool description.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Content is one item of a tools/call result's content list.
type Content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ToolResult is the result of a tools/call request.
type ToolResult struct {
	Content []Content `json:"content"`
	IsError bool      `json:"isError"`
}

// TextResult wraps text in a non-error tools/call result.
func TextResult(text string) ToolResult {
	return ToolResult{Content: []Content{{Type: "text", Text: text}}}
}

// ToolError is a user-facing tool failure returned as an isError result
// instead of a JSON-RPC protocol error.
type ToolError struct {
	Message string
}

func (e *ToolError) Error() string { return e.Message }

// ToolErrorf builds a ToolError with a formatted message.
func ToolErrorf(format string, args ...any) error {
	return &ToolError{Message: fmt.Sprintf(format, args...)}
}

// ToolDefinitions returns the tool surface exposed by the local MCP server.
// It mirrors the Flutter server's thirteen tools and adds get_server for
// non-secret server details.
func ToolDefinitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Name: "list_servers",
			Description: "List the SSH servers configured in MaidKit. Returns id, name, " +
				"host, port, and username for each server. Use the returned id as " +
				"server_id for other tools.",
			InputSchema: emptySchema(),
		},
		{
			Name: "get_server",
			Description: "Read one saved server's non-secret details: id, name, host, " +
				"port, username, connection type, tags, whether a credential is " +
				"stored, and whether its host key is pinned. Credentials, keys, " +
				"passwords and secrets are never returned.",
			InputSchema: objectSchema(map[string]any{
				"server_id": map[string]any{
					"type":        "integer",
					"description": "Id of the server, from list_servers.",
				},
			}, "server_id"),
		},
		{
			Name: "run_command",
			Description: "Run one shell command on a server through its saved SSH " +
				"connection. The native port has no approval dialog, so this tool " +
				"only runs when the stored MCP review mode explicitly allows the " +
				"action without approval; otherwise it returns an error explaining " +
				"that approval is unavailable.",
			InputSchema: objectSchema(map[string]any{
				"server_id": map[string]any{
					"type":        "integer",
					"description": "Id of the target server, from list_servers.",
				},
				"command": map[string]any{
					"type":        "string",
					"description": "Shell command to run.",
				},
			}, "server_id", "command"),
		},
		{
			Name:        "read_file",
			Description: "Read a UTF-8 text file from a server over SFTP.",
			InputSchema: objectSchema(map[string]any{
				"server_id": map[string]any{
					"type":        "integer",
					"description": "Id of the target server, from list_servers.",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Absolute path of the file to read.",
				},
			}, "server_id", "path"),
		},
		{
			Name: "write_file",
			Description: "Create or replace a UTF-8 text file on a server over SFTP. " +
				"The native port has no approval dialog, so this tool only runs " +
				"when the stored MCP review mode explicitly allows it without " +
				"approval; otherwise it returns an error explaining that approval " +
				"is unavailable.",
			InputSchema: objectSchema(map[string]any{
				"server_id": map[string]any{
					"type":        "integer",
					"description": "Id of the target server, from list_servers.",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Absolute path of the file to write.",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "UTF-8 content to write.",
				},
			}, "server_id", "path", "content"),
		},
		{
			Name: "delete_file",
			Description: "Permanently delete a file from a server over SFTP. " +
				"The native port has no approval dialog, so this tool only runs " +
				"when the stored MCP review mode explicitly allows it without " +
				"approval; otherwise it returns an error explaining that approval " +
				"is unavailable.",
			InputSchema: objectSchema(map[string]any{
				"server_id": map[string]any{
					"type":        "integer",
					"description": "Id of the target server, from list_servers.",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Absolute path of the file to delete.",
				},
			}, "server_id", "path"),
		},
		{
			Name: "list_snippets",
			Description: "List the reusable shell snippets saved in MaidKit. Returns id and " +
				"name for each snippet; read the full script with get_snippet.",
			InputSchema: emptySchema(),
		},
		{
			Name:        "get_snippet",
			Description: "Read the full script of a saved MaidKit snippet.",
			InputSchema: objectSchema(map[string]any{
				"snippet_id": map[string]any{
					"type":        "integer",
					"description": "Id of the snippet, from list_snippets.",
				},
			}, "snippet_id"),
		},
		{
			Name: "create_snippet",
			Description: "Save a reusable POSIX shell snippet in MaidKit. " +
				"The native port has no approval dialog, so this tool only runs " +
				"when the stored MCP review mode explicitly allows it without " +
				"approval; otherwise it returns an error explaining that approval " +
				"is unavailable.",
			InputSchema: objectSchema(map[string]any{
				"name": map[string]any{
					"type":        "string",
					"description": "Short name for the snippet.",
				},
				"script": map[string]any{
					"type":        "string",
					"description": "POSIX shell script body.",
				},
			}, "name", "script"),
		},
		{
			Name: "run_snippet",
			Description: "Run a saved MaidKit snippet on a server. " +
				"The native port has no approval dialog, so this tool only runs " +
				"when the stored MCP review mode explicitly allows it without " +
				"approval; otherwise it returns an error explaining that approval " +
				"is unavailable.",
			InputSchema: objectSchema(map[string]any{
				"server_id": map[string]any{
					"type":        "integer",
					"description": "Id of the target server, from list_servers.",
				},
				"snippet_id": map[string]any{
					"type":        "integer",
					"description": "Id of the snippet, from list_snippets.",
				},
			}, "server_id", "snippet_id"),
		},
		{
			Name: "list_skills",
			Description: "List the reusable expertise packs (skills) saved in MaidKit. " +
				"Returns id, name, description, and enabled for each skill.",
			InputSchema: emptySchema(),
		},
		{
			Name:        "get_skill",
			Description: "Read the full instructions of a saved skill by its skill_id.",
			InputSchema: objectSchema(map[string]any{
				"skill_id": map[string]any{
					"type":        "integer",
					"description": "Id of the skill, from list_skills.",
				},
			}, "skill_id"),
		},
		{
			Name: "get_review_mode",
			Description: "Read the current approval review mode for actions requested " +
				"through this MCP server. Returns the mode as a string: " +
				"always_ask, auto_review, or always_approve.",
			InputSchema: emptySchema(),
		},
		{
			Name: "set_review_mode",
			Description: "Change the approval review mode for actions requested " +
				"through this MCP server. In the Flutter app this always requires " +
				"explicit user approval; the native port has no approval dialog, " +
				"so this tool always returns an error asking the user to change " +
				"it in Settings instead.",
			InputSchema: objectSchema(map[string]any{
				"mode": map[string]any{
					"type":        "string",
					"enum":        []string{"always_ask", "auto_review", "always_approve"},
					"description": "Review mode to switch to.",
				},
			}, "mode"),
		},
	}
}

func emptySchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}

func objectSchema(properties map[string]any, required ...string) map[string]any {
	return map[string]any{
		"type":       "object",
		"properties": properties,
		"required":   required,
	}
}
