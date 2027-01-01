package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// MCPProtocolVersion is advertised during initialization; the server
// negotiates its own supported version in the reply.
const MCPProtocolVersion = "2025-06-18"

const (
	mcpInitializeTimeout = 15 * time.Second
	mcpListToolsTimeout  = 30 * time.Second
	mcpCallToolTimeout   = 30 * time.Minute
)

// MCPToolDefinition is one tool an MCP server exposes.
type MCPToolDefinition struct {
	Name        string
	Description string
	InputSchema map[string]any
}

// MCPClient is a minimal Model Context Protocol client over a child
// process's stdio: initialize, tools/list and tools/call, with requests
// serialized per server.
type MCPClient struct {
	ServerName string

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	writeM sync.Mutex

	requestM    sync.Mutex // serializes requests
	initM       sync.Mutex
	pendingM    sync.Mutex
	pending     map[int]chan map[string]any
	nextID      int
	initialized bool
	tools       []MCPToolDefinition
	closed      bool
	closeOnce   sync.Once
}

// LaunchMCP starts the server command as a child process inheriting the app
// environment with env merged over it.
func LaunchMCP(command string, args []string, env map[string]string, workingDirectory string) (*MCPClient, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, errors.New("agent: an MCP server needs a launch command")
	}
	cmd := exec.Command(command, args...)
	if workingDirectory != "" {
		cmd.Dir = workingDirectory
	}
	merged := os.Environ()
	for key, value := range env {
		merged = append(merged, key+"="+value)
	}
	cmd.Env = merged
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("agent: MCP launch %q: %w", command, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("agent: MCP launch %q: %w", command, err)
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("agent: could not launch %q: %w", command, err)
	}
	client := &MCPClient{
		cmd:     cmd,
		stdin:   stdin,
		pending: map[int]chan map[string]any{},
		nextID:  1,
	}
	go client.readLoop(stdout)
	return client, nil
}

func (c *MCPClient) readLoop(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var message map[string]any
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			continue
		}
		if _, hasMethod := message["method"]; hasMethod {
			// Server-initiated notification: tools/list_changed invalidates
			// the cached tool list; everything else is informational.
			if message["method"] == "notifications/tools/list_changed" {
				c.pendingM.Lock()
				c.tools = nil
				c.pendingM.Unlock()
			}
			continue
		}
		rawID, ok := message["id"]
		if !ok {
			continue
		}
		id, ok := numberToInt(rawID)
		if !ok {
			continue
		}
		c.pendingM.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.pendingM.Unlock()
		if ch != nil {
			ch <- message
		}
	}
	c.failPending(errors.New("MCP server closed"))
}

func (c *MCPClient) failPending(err error) {
	c.pendingM.Lock()
	if c.closed {
		c.pendingM.Unlock()
		return
	}
	c.closed = true
	pending := c.pending
	c.pending = map[int]chan map[string]any{}
	c.pendingM.Unlock()
	for _, ch := range pending {
		close(ch)
	}
	_ = err
}

func numberToInt(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case json.Number:
		n, err := typed.Int64()
		return int(n), err == nil
	}
	return 0, false
}

func (c *MCPClient) send(message map[string]any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	c.writeM.Lock()
	defer c.writeM.Unlock()
	c.pendingM.Lock()
	closed := c.closed
	c.pendingM.Unlock()
	if closed {
		return errors.New("MCP server process is not running")
	}
	_, err = c.stdin.Write(append(data, '\n'))
	return err
}

func (c *MCPClient) request(ctx context.Context, method string, params any, timeout time.Duration) (map[string]any, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	c.requestM.Lock()
	defer c.requestM.Unlock()
	c.pendingM.Lock()
	if c.closed {
		c.pendingM.Unlock()
		return nil, errors.New("MCP server closed")
	}
	id := c.nextID
	c.nextID++
	ch := make(chan map[string]any, 1)
	c.pending[id] = ch
	c.pendingM.Unlock()
	defer func() {
		c.pendingM.Lock()
		delete(c.pending, id)
		c.pendingM.Unlock()
	}()
	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	if err := c.send(payload); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case response, ok := <-ch:
		if !ok {
			return nil, errors.New("MCP server closed")
		}
		if errValue, hasError := response["error"]; hasError && errValue != nil {
			if errMap, ok := errValue.(map[string]any); ok {
				if message, ok := errMap["message"].(string); ok && message != "" {
					return nil, fmt.Errorf("MCP error: %s", message)
				}
			}
			return nil, fmt.Errorf("MCP error: %v", errValue)
		}
		result, _ := response["result"].(map[string]any)
		if result == nil {
			result = map[string]any{}
		}
		return result, nil
	}
}

// Initialize performs the handshake once.
func (c *MCPClient) Initialize(ctx context.Context) error {
	c.initM.Lock()
	defer c.initM.Unlock()
	if c.initialized {
		return nil
	}
	_, err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion": MCPProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "MaidKit", "version": "1.0.0"},
	}, mcpInitializeTimeout)
	if err != nil {
		return err
	}
	_ = c.send(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
		"params":  map[string]any{},
	})
	c.initialized = true
	return nil
}

// ListTools returns the server's tools, cached until the server announces a
// change.
func (c *MCPClient) ListTools(ctx context.Context) ([]MCPToolDefinition, error) {
	if err := c.Initialize(ctx); err != nil {
		return nil, err
	}
	c.pendingM.Lock()
	cached := c.tools
	c.pendingM.Unlock()
	if cached != nil {
		return cached, nil
	}
	result, err := c.request(ctx, "tools/list", map[string]any{}, mcpListToolsTimeout)
	if err != nil {
		return nil, err
	}
	list, _ := result["tools"].([]any)
	if list == nil {
		return nil, errors.New("MCP server returned an invalid tools list")
	}
	var definitions []MCPToolDefinition
	for _, raw := range list {
		tool, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _ := tool["name"].(string)
		if name == "" {
			continue
		}
		description, _ := tool["description"].(string)
		schema, _ := tool["inputSchema"].(map[string]any)
		if schema == nil {
			schema = map[string]any{}
		}
		definitions = append(definitions, MCPToolDefinition{
			Name: name, Description: description, InputSchema: schema,
		})
	}
	c.pendingM.Lock()
	c.tools = definitions
	c.pendingM.Unlock()
	return definitions, nil
}

// CallTool invokes one tool and renders its content items.
func (c *MCPClient) CallTool(ctx context.Context, name string, arguments map[string]any) (MCPResult, error) {
	if err := c.Initialize(ctx); err != nil {
		return MCPResult{}, err
	}
	result, err := c.request(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": arguments,
	}, mcpCallToolTimeout)
	if err != nil {
		return MCPResult{}, err
	}
	var content []any
	items, _ := result["content"].([]any)
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch item["type"] {
		case "text":
			text, _ := item["text"].(string)
			content = append(content, text)
		case "image":
			if mime, ok := item["mimeType"].(string); ok && mime != "" {
				content = append(content, "[image ("+mime+")]")
			} else {
				content = append(content, "[image]")
			}
		default:
			data, _ := json.Marshal(item)
			content = append(content, string(data))
		}
	}
	isError, _ := result["isError"].(bool)
	return MCPResult{Content: content, IsError: isError}, nil
}

// Close disposes the client and kills the child process.
func (c *MCPClient) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.failPending(errors.New("MCP client closed"))
		if c.stdin != nil {
			_ = c.stdin.Close()
		}
		if c.cmd != nil && c.cmd.Process != nil {
			if killErr := c.cmd.Process.Kill(); killErr != nil {
				err = killErr
			}
			_ = c.cmd.Wait()
		}
	})
	return err
}
