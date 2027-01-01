package localmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	serverName    = "MaidKit"
	serverVersion = "1.0.0"
)

// ProtocolHandler handles JSON-RPC messages for one MCP session. It is
// transport-agnostic: the server feeds decoded messages in and streams the
// returned response bytes out. One handler per SSE session keeps each
// client's initialize caller label separate.
type ProtocolHandler struct {
	executor    Executor
	callerLabel string
}

// NewProtocolHandler creates a handler backed by executor.
func NewProtocolHandler(executor Executor) *ProtocolHandler {
	return &ProtocolHandler{executor: executor}
}

// CallerLabel is the display label from this session's initialize handshake,
// empty when the client sent no clientInfo.
func (h *ProtocolHandler) CallerLabel() string { return h.callerLabel }

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type callResult struct {
	Content []Content `json:"content"`
	IsError bool      `json:"isError"`
}

func resultResponse(id json.RawMessage, result any) *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: id, Result: result}
}

func errorResponse(id json.RawMessage, code int, message string) *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}

// Handle processes one JSON-RPC message and returns the response bytes, or
// nil when the message is a notification or otherwise needs no reply.
// Behavior matches Flutter's LocalMcpProtocolHandler: initialize, ping,
// tools/list and tools/call are answered; notifications/initialized and other
// methods without an id are ignored; unknown methods are -32601.
func (h *ProtocolHandler) Handle(ctx context.Context, raw []byte) []byte {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return encode(errorResponse(nil, -32700, "Parse error"))
	}
	if fields == nil {
		return encode(errorResponse(nil, -32600, "Invalid Request"))
	}
	id, hasID := fields["id"]
	if hasID && string(bytes.TrimSpace(id)) == "null" {
		hasID = false
	}
	var method string
	methodRaw, ok := fields["method"]
	if !ok || json.Unmarshal(methodRaw, &method) != nil || string(bytes.TrimSpace(methodRaw)) == "null" {
		if !hasID {
			return nil
		}
		return encode(errorResponse(id, -32600, "Invalid Request"))
	}
	if !hasID {
		// Notifications (initialized, cancelled, …) need no reply.
		return nil
	}
	params := fields["params"]
	var resp *rpcResponse
	switch method {
	case "initialize":
		h.callerLabel = clientLabel(params)
		resp = resultResponse(id, map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{"name": serverName, "version": serverVersion},
		})
	case "ping":
		resp = resultResponse(id, map[string]any{})
	case "tools/list":
		defs := h.executor.ToolDefinitions()
		if defs == nil {
			defs = []ToolDefinition{}
		}
		resp = resultResponse(id, map[string]any{"tools": defs})
	case "tools/call":
		resp = h.handleCall(ctx, id, params)
	default:
		resp = errorResponse(id, -32601, "Method not found: "+method)
	}
	return encode(resp)
}

func (h *ProtocolHandler) handleCall(ctx context.Context, id json.RawMessage, params json.RawMessage) *rpcResponse {
	var fields map[string]json.RawMessage
	if len(params) > 0 {
		_ = json.Unmarshal(params, &fields)
	}
	var name string
	if fields != nil {
		if rawName, ok := fields["name"]; ok {
			_ = json.Unmarshal(rawName, &name)
		}
	}
	if name == "" {
		return errorResponse(id, -32602, "tools/call requires a tool name.")
	}
	arguments := map[string]any{}
	if rawArgs, ok := fields["arguments"]; ok {
		var decoded map[string]any
		if err := json.Unmarshal(rawArgs, &decoded); err == nil && decoded != nil {
			arguments = decoded
		}
	}
	result, err := h.executor.Call(ctx, name, arguments, h.callerLabel)
	if err != nil {
		var toolErr *ToolError
		if errors.As(err, &toolErr) {
			return resultResponse(id, callResult{
				Content: []Content{{Type: "text", Text: toolErr.Error()}},
				IsError: true,
			})
		}
		return errorResponse(id, -32603, "Internal error: "+err.Error())
	}
	content := result.Content
	if content == nil {
		content = []Content{}
	}
	return resultResponse(id, callResult{Content: content, IsError: result.IsError})
}

// clientLabel builds a display label from initialize clientInfo: name plus
// version when present, empty when the client sent none.
func clientLabel(params json.RawMessage) string {
	if len(params) == 0 {
		return ""
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(params, &fields); err != nil || fields == nil {
		return ""
	}
	rawInfo, ok := fields["clientInfo"]
	if !ok {
		return ""
	}
	var info map[string]json.RawMessage
	if err := json.Unmarshal(rawInfo, &info); err != nil || info == nil {
		return ""
	}
	var name string
	if rawName, ok := info["name"]; !ok || json.Unmarshal(rawName, &name) != nil || name == "" {
		return ""
	}
	var version string
	if rawVersion, ok := info["version"]; ok {
		if json.Unmarshal(rawVersion, &version) != nil {
			version = ""
		}
	}
	if version != "" {
		return name + " " + version
	}
	return name
}

func encode(resp *rpcResponse) []byte {
	data, err := json.Marshal(resp)
	if err != nil {
		fallback := errorResponse(resp.ID, -32603, "Internal error: "+err.Error())
		data, _ = json.Marshal(fallback)
	}
	return data
}

// ParseMessageObject reports whether raw is a JSON object (not an array,
// string, number or null), matching the transport's 400 response for
// non-object bodies.
func ParseMessageObject(raw []byte) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, fmt.Errorf("message is not a JSON object")
	}
	return obj, nil
}
