package agent

import (
	"strings"
	"testing"
)

func TestParseMCPConfigJSONServersAndMCPKeys(t *testing.T) {
	for _, key := range []string{"servers", "mcpServers"} {
		source := `{"` + key + `": {"filesystem": {"command": " npx ", "args": ["-y", "server-fs"], "env": {"ROOT": "/srv", "PORT": 8080, "DEBUG": true}}}}`
		result := ParseMCPConfigJSON(source)
		if result.HasErrors() {
			t.Fatalf("%s errors = %v", key, result.Errors)
		}
		if len(result.Servers) != 1 {
			t.Fatalf("%s servers = %+v", key, result.Servers)
		}
		server := result.Servers[0]
		if server.Name != "filesystem" || server.Command != "npx" {
			t.Fatalf("%s server = %+v", key, server)
		}
		if strings.Join(server.Arguments, "|") != "-y|server-fs" {
			t.Fatalf("%s args = %v", key, server.Arguments)
		}
		if server.Environment["ROOT"] != "/srv" || server.Environment["PORT"] != "8080" || server.Environment["DEBUG"] != "true" {
			t.Fatalf("%s env = %v", key, server.Environment)
		}
	}
}

func TestParseMCPConfigJSONLenientErrors(t *testing.T) {
	source := `{
		"servers": {
			"good": {"command": "node", "args": []},
			"remote": {"type": "sse", "command": "http://x"},
			"no-command": {"args": ["a"]},
			"bad-args": {"command": "run", "args": ["ok", 3]},
			"bad-env": {"command": "run", "env": ["A=B"]},
			"": {"command": "ignored"},
			"not-object": "nope"
		}
	}`
	result := ParseMCPConfigJSON(source)
	if len(result.Servers) != 1 || result.Servers[0].Name != "good" {
		t.Fatalf("servers = %+v", result.Servers)
	}
	want := []string{
		`Server "remote": only stdio servers are supported (got "sse").`,
		`Server "no-command": missing a command.`,
		`Server "bad-args": args must be an array of strings.`,
		`Server "bad-env": env must be an object of string values.`,
		`Server entry has an empty name.`,
		`Server "not-object": expected an object.`,
	}
	if len(result.Errors) != len(want) {
		t.Fatalf("errors = %v", result.Errors)
	}
	for _, expected := range want {
		found := false
		for _, got := range result.Errors {
			if got == expected {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing error %q in %v", expected, result.Errors)
		}
	}
}

func TestParseMCPConfigJSONEmptyAndMalformed(t *testing.T) {
	cases := []struct {
		source string
		want   string
	}{
		{"   ", "Config is empty."},
		{"{bad", "Invalid JSON:"},
		{"[]", "Config must be a JSON object."},
		{`{"other": {}}`, `No "servers" or "mcpServers" object found.`},
		{`{"servers": []}`, `No "servers" or "mcpServers" object found.`},
	}
	for _, tc := range cases {
		result := ParseMCPConfigJSON(tc.source)
		if len(result.Servers) != 0 || len(result.Errors) != 1 || !strings.HasPrefix(result.Errors[0], tc.want) {
			t.Fatalf("source %q => %+v", tc.source, result)
		}
	}
}
