package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

// MCPConfigServer is one stdio server definition parsed from a pasted MCP
// config (VS Code .vscode/mcp.json or Claude Desktop style).
type MCPConfigServer struct {
	Name        string
	Command     string
	Arguments   []string
	Environment map[string]string
}

// MCPConfigParseResult is the outcome of parsing a pasted config. Parsing is
// lenient: valid servers come back alongside human-readable errors for the
// entries that could not be imported.
type MCPConfigParseResult struct {
	Servers []MCPConfigServer
	Errors  []string
}

// HasErrors reports whether any entry failed to parse.
func (r MCPConfigParseResult) HasErrors() bool { return len(r.Errors) > 0 }

type orderedPair struct {
	Key   string
	Value json.RawMessage
}

func parseOrderedObject(data []byte) ([]orderedPair, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("expected a JSON object")
	}
	var pairs []orderedPair
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, errors.New("expected a string key")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		pairs = append(pairs, orderedPair{Key: key, Value: value})
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return nil, errors.New("unexpected trailing JSON")
		}
		return nil, err
	}
	return pairs, nil
}

func decodeJSONValue(raw json.RawMessage) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

func mcpEnvString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	case nil:
		return "null"
	default:
		encoded, err := json.Marshal(v)
		if err == nil {
			return string(encoded)
		}
		return ""
	}
}

// ParseMCPConfigJSON parses a VS Code or Claude Desktop style MCP config.
// Both the "servers" (VS Code, Cline) and "mcpServers" (Claude Desktop)
// top-level keys are accepted. Only stdio servers are supported; entries with
// another "type" are reported and skipped.
func ParseMCPConfigJSON(source string) MCPConfigParseResult {
	if strings.TrimSpace(source) == "" {
		return MCPConfigParseResult{Errors: []string{"Config is empty."}}
	}
	var document any
	if err := json.Unmarshal([]byte(source), &document); err != nil {
		return MCPConfigParseResult{Errors: []string{"Invalid JSON: " + err.Error()}}
	}
	if _, ok := document.(map[string]any); !ok {
		return MCPConfigParseResult{Errors: []string{"Config must be a JSON object."}}
	}
	top, err := parseOrderedObject([]byte(source))
	if err != nil {
		return MCPConfigParseResult{Errors: []string{"Invalid JSON: " + err.Error()}}
	}
	var serversRaw json.RawMessage
	for _, key := range []string{"servers", "mcpServers"} {
		for _, pair := range top {
			if pair.Key != key || string(bytes.TrimSpace(pair.Value)) == "null" {
				continue
			}
			serversRaw = pair.Value
			break
		}
		if serversRaw != nil {
			break
		}
	}
	if serversRaw == nil {
		return MCPConfigParseResult{Errors: []string{`No "servers" or "mcpServers" object found.`}}
	}
	serverPairs, err := parseOrderedObject(serversRaw)
	if err != nil {
		return MCPConfigParseResult{Errors: []string{`No "servers" or "mcpServers" object found.`}}
	}
	result := MCPConfigParseResult{}
	for _, entry := range serverPairs {
		name := strings.TrimSpace(entry.Key)
		if name == "" {
			result.Errors = append(result.Errors, "Server entry has an empty name.")
			continue
		}
		value, err := decodeJSONValue(entry.Value)
		if err != nil {
			result.Errors = append(result.Errors, `Server "`+name+`": expected an object.`)
			continue
		}
		object, ok := value.(map[string]any)
		if !ok {
			result.Errors = append(result.Errors, `Server "`+name+`": expected an object.`)
			continue
		}
		if serverType, ok := object["type"].(string); ok && serverType != "stdio" {
			result.Errors = append(result.Errors, `Server "`+name+`": only stdio servers are supported (got "`+serverType+`").`)
			continue
		}
		command, ok := object["command"].(string)
		if !ok || strings.TrimSpace(command) == "" {
			result.Errors = append(result.Errors, `Server "`+name+`": missing a command.`)
			continue
		}
		arguments := []string{}
		if rawArgs, exists := object["args"]; exists && rawArgs != nil {
			list, ok := rawArgs.([]any)
			if !ok {
				result.Errors = append(result.Errors, `Server "`+name+`": args must be an array of strings.`)
				continue
			}
			valid := true
			for _, item := range list {
				text, ok := item.(string)
				if !ok {
					valid = false
					break
				}
				arguments = append(arguments, text)
			}
			if !valid {
				result.Errors = append(result.Errors, `Server "`+name+`": args must be an array of strings.`)
				continue
			}
		}
		environment := map[string]string{}
		if rawEnv, exists := object["env"]; exists && rawEnv != nil {
			envMap, ok := rawEnv.(map[string]any)
			if !ok {
				result.Errors = append(result.Errors, `Server "`+name+`": env must be an object of string values.`)
				continue
			}
			for key, rawValue := range envMap {
				environment[key] = mcpEnvString(rawValue)
			}
		}
		result.Servers = append(result.Servers, MCPConfigServer{
			Name:        name,
			Command:     strings.TrimSpace(command),
			Arguments:   arguments,
			Environment: environment,
		})
	}
	return result
}
