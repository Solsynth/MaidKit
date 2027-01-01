package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Config is one OpenAI-compatible provider profile.
type Config struct {
	ProviderID   int64
	ProviderName string
	APIKey       string
	BaseURL      string
	Model        string
}

// DefaultBaseURL is used when a provider leaves its base URL empty.
const DefaultBaseURL = "https://api.openai.com"

// Client talks to OpenAI-compatible chat completions endpoints.
type Client struct {
	HTTP *http.Client
}

// NewClient returns a client with a streaming-friendly HTTP client.
func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: 0}}
}

// ChatResult is the accumulated reply of one streaming completion.
type ChatResult struct {
	Text                  string
	Reasoning             string
	ToolCalls             []ToolCall
	FinishReason          string
	Usage                 *Usage
	EstimatedPromptTokens int
}

// -------- message/config JSON shapes --------

type streamDelta struct {
	Content          json.RawMessage `json:"content"`
	ReasoningContent string          `json:"reasoning_content"`
	Reasoning        string          `json:"reasoning"`
	ToolCalls        []struct {
		Index    int    `json:"index"`
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

type streamChoice struct {
	Delta   *streamDelta `json:"delta"`
	Message *struct {
		Content          json.RawMessage `json:"content"`
		ReasoningContent string          `json:"reasoning_content"`
		Reasoning        string          `json:"reasoning"`
		ToolCalls        []ToolCall      `json:"tool_calls"`
	} `json:"message"`
	FinishReason *string `json:"finish_reason"`
}

type streamChunk struct {
	Choices []streamChoice `json:"choices"`
	Usage   *Usage         `json:"usage"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Endpoint resolves a chat/completions URL from a provider base URL. A base
// that already ends in /v1 keeps its path; anything else gets /v1 appended.
func Endpoint(baseURL, suffix string) (string, error) {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("agent: base URL %q must be an absolute URL", baseURL)
	}
	path := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(path, "/v1") {
		path += "/v1"
	}
	u.Path = path + suffix
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

// ModelsEndpoint resolves the model catalog URL for a base URL.
func ModelsEndpoint(baseURL string) (string, error) { return Endpoint(baseURL, "/models") }

// FetchModels lists model ids advertised by the provider.
func (c *Client) FetchModels(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	endpoint, err := ModelsEndpoint(baseURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(apiKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, apiError(resp.StatusCode, body)
	}
	var decoded struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, errors.New("agent: the models response is not an object")
	}
	seen := map[string]bool{}
	var models []string
	for _, item := range decoded.Data {
		id := strings.TrimSpace(item.ID)
		if id != "" && !seen[id] {
			seen[id] = true
			models = append(models, id)
		}
	}
	if len(models) == 0 {
		return nil, errors.New("agent: the provider returned no model IDs")
	}
	sort.Strings(models)
	return models, nil
}

// StreamChat sends one chat completion request with streaming enabled and
// calls onText with the accumulated reply text as it arrives. It also copes
// with providers that answer with a plain completion JSON document.
func (c *Client) StreamChat(
	ctx context.Context,
	cfg Config,
	messages []map[string]any,
	tools []map[string]any,
	reasoningEffort string,
	onText func(string),
) (*ChatResult, error) {
	endpoint, err := Endpoint(cfg.BaseURL, "/chat/completions")
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"model":       cfg.Model,
		"stream":      true,
		"temperature": 0.2,
		"messages":    messages,
	}
	if len(tools) > 0 {
		payload["tools"] = tools
	}
	if reasoningEffort != "" {
		payload["reasoning_effort"] = reasoningEffort
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, apiError(resp.StatusCode, errBody)
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		return readStream(resp.Body, onText)
	}
	return readPlain(resp.Body, onText)
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 0}
}

func readStream(r io.Reader, onText func(string)) (*ChatResult, error) {
	result := &ChatResult{}
	var text strings.Builder
	var reasoning strings.Builder
	type accumulator struct {
		id, kind, name string
		args           strings.Builder
	}
	byIndex := map[int]*accumulator{}
	var order []int
	finish := ""
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return nil, fmt.Errorf("agent: %s", chunk.Error.Message)
		}
		if chunk.Usage != nil && !chunk.Usage.Empty() {
			result.Usage = chunk.Usage
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		if choice.FinishReason != nil {
			finish = *choice.FinishReason
		}
		if choice.Delta != nil {
			if piece := contentText(choice.Delta.Content); piece != "" {
				text.WriteString(piece)
				if onText != nil {
					onText(text.String())
				}
			}
			if choice.Delta.ReasoningContent != "" {
				reasoning.WriteString(choice.Delta.ReasoningContent)
			} else if choice.Delta.Reasoning != "" {
				reasoning.WriteString(choice.Delta.Reasoning)
			}
			for _, call := range choice.Delta.ToolCalls {
				acc := byIndex[call.Index]
				if acc == nil {
					acc = &accumulator{}
					byIndex[call.Index] = acc
					order = append(order, call.Index)
				}
				if call.ID != "" {
					acc.id = call.ID
				}
				if call.Type != "" {
					acc.kind = call.Type
				}
				if call.Function.Name != "" {
					acc.name += call.Function.Name
				}
				acc.args.WriteString(call.Function.Arguments)
			}
		} else if choice.Message != nil {
			// Some providers put the whole message in a single chunk.
			if piece := contentText(choice.Message.Content); piece != "" {
				text.WriteString(piece)
			}
			if choice.Message.ReasoningContent != "" {
				reasoning.WriteString(choice.Message.ReasoningContent)
			}
			for _, call := range choice.Message.ToolCalls {
				result.ToolCalls = append(result.ToolCalls, call)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	for _, index := range order {
		acc := byIndex[index]
		kind := acc.kind
		if kind == "" {
			kind = "function"
		}
		id := acc.id
		if id == "" {
			id = fmt.Sprintf("call_%d", index)
		}
		result.ToolCalls = append(result.ToolCalls, ToolCall{
			ID:   id,
			Type: kind,
			Function: ToolFunction{
				Name:      acc.name,
				Arguments: acc.args.String(),
			},
		})
	}
	result.Text = text.String()
	result.Reasoning = reasoning.String()
	result.FinishReason = finish
	if onText != nil && result.Text != "" {
		onText(result.Text)
	}
	return result, nil
}

func readPlain(r io.Reader, onText func(string)) (*ChatResult, error) {
	body, err := io.ReadAll(io.LimitReader(r, 8<<20))
	if err != nil {
		return nil, err
	}
	var decoded struct {
		Choices []streamChoice `json:"choices"`
		Usage   *Usage         `json:"usage"`
		Error   *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return nil, fmt.Errorf("agent: unreadable completion response: %w", err)
	}
	if decoded.Error != nil && decoded.Error.Message != "" {
		return nil, fmt.Errorf("agent: %s", decoded.Error.Message)
	}
	result := &ChatResult{}
	if decoded.Usage != nil && !decoded.Usage.Empty() {
		result.Usage = decoded.Usage
	}
	if len(decoded.Choices) > 0 {
		choice := decoded.Choices[0]
		if choice.FinishReason != nil {
			result.FinishReason = *choice.FinishReason
		}
		if choice.Message != nil {
			result.Text = contentText(choice.Message.Content)
			if choice.Message.ReasoningContent != "" {
				result.Reasoning = choice.Message.ReasoningContent
			} else if choice.Message.Reasoning != "" {
				result.Reasoning = choice.Message.Reasoning
			}
			result.ToolCalls = choice.Message.ToolCalls
		}
	}
	if onText != nil && result.Text != "" {
		onText(result.Text)
	}
	return result, nil
}

func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

func apiError(status int, body []byte) error {
	var decoded struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &decoded) == nil {
		if msg := strings.TrimSpace(decoded.Error.Message); msg != "" {
			return fmt.Errorf("agent: %s", msg)
		}
		if msg := strings.TrimSpace(decoded.Message); msg != "" {
			return fmt.Errorf("agent: %s", msg)
		}
	}
	text := strings.TrimSpace(string(body))
	if len(text) > 300 {
		text = text[:300] + "…"
	}
	if text == "" {
		return fmt.Errorf("agent: HTTP %d", status)
	}
	return fmt.Errorf("agent: HTTP %d: %s", status, text)
}

// StreamTimeout bounds a request when a context carries no deadline.
const StreamTimeout = 10 * time.Minute
