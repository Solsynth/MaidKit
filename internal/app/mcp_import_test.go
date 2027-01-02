package app

import (
	"strings"
	"testing"
)

func TestAgentMCPConfigImportPreviewAndMerge(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAgentTab()
	tt.Frame()
	if err := tt.Click("MCP"); err != nil {
		t.Fatalf("mcp tab: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Import MCP config"); err != nil {
		t.Fatalf("open import: %v", err)
	}
	tt.Frame()
	st := application.agent
	if !st.mcpImportOpen.Peek() {
		t.Fatal("import dialog did not open")
	}

	// Invalid JSON is reported without importing anything.
	st.mcpImportText.Set("{bad")
	tt.Frame()
	if err := tt.Click("Parse config"); err != nil {
		t.Fatalf("parse invalid: %v", err)
	}
	tt.Frame()
	if len(st.mcpImportEntries.Peek()) != 0 || len(st.mcpImportErrors.Peek()) != 1 ||
		!strings.Contains(st.mcpImportErrors.Peek()[0], "Invalid JSON") {
		t.Fatalf("invalid parse = entries %d errors %v", len(st.mcpImportEntries.Peek()), st.mcpImportErrors.Peek())
	}

	// A mostly-good config previews the valid entries and reports the skipped one.
	st.mcpImportText.Set(`{
		"servers": {
			"filesystem": {"command": "npx", "args": ["-y", "server-fs"], "env": {"ROOT": "/srv"}},
			"remote": {"type": "sse", "command": "https://example.test/sse"},
			"db": {"command": "db-mcp"}
		}
	}`)
	tt.Frame()
	if err := tt.Click("Parse config"); err != nil {
		t.Fatalf("parse config: %v", err)
	}
	tt.Frame()
	entries := st.mcpImportEntries.Peek()
	if len(entries) != 2 {
		t.Fatalf("entries = %d", len(entries))
	}
	if len(st.mcpImportErrors.Peek()) != 1 || !strings.Contains(st.mcpImportErrors.Peek()[0], "only stdio") {
		t.Fatalf("parse errors = %v", st.mcpImportErrors.Peek())
	}
	if !tt.HasText("filesystem") || !tt.HasText("db") || !tt.HasText("only stdio") ||
		!tt.HasText("2 of 2 selected") {
		t.Fatalf("preview missing entries or errors: %q", tt.Texts())
	}

	// Deselect db through the preview checkbox, then save only filesystem.
	if err := tt.Click("db"); err != nil {
		t.Fatalf("uncheck db: %v", err)
	}
	tt.Frame()
	if entries[0].selected.Peek() != true || entries[1].selected.Peek() != false {
		t.Fatalf("selection = %v,%v", entries[0].selected.Peek(), entries[1].selected.Peek())
	}
	if err := tt.Click("Save servers"); err != nil {
		t.Fatalf("save import: %v", err)
	}
	tt.Frame()
	servers, _ := application.store.ListMCPServers(application.ctx)
	if len(servers) != 1 || servers[0].Name != "filesystem" ||
		servers[0].Command != "npx" || strings.Join(servers[0].Arguments, "|") != "-y|server-fs" ||
		servers[0].Environment["ROOT"] != "/srv" || !servers[0].Enabled {
		t.Fatalf("imported servers = %+v", servers)
	}
	if !tt.HasText("Added 1 servers") {
		t.Fatalf("import summary missing: %q", tt.Texts())
	}

	// A second paste using mcpServers updates the matching name and adds a new one.
	st.mcpImportText.Set(`{"mcpServers": {"filesystem": {"command": "uvx", "args": ["fs"]}, "browser": {"command": "browse-mcp"}}}`)
	tt.Frame()
	if err := tt.Click("Parse config"); err != nil {
		t.Fatalf("reparse: %v", err)
	}
	tt.Frame()
	entries = st.mcpImportEntries.Peek()
	if len(entries) != 2 || !entries[0].Exists || entries[1].Exists {
		t.Fatalf("merge preview = %+v", entries)
	}
	if !tt.HasText("updates existing") {
		t.Fatalf("existing marker missing: %q", tt.Texts())
	}
	if err := tt.Click("Save servers"); err != nil {
		t.Fatalf("save merge: %v", err)
	}
	tt.Frame()
	servers, _ = application.store.ListMCPServers(application.ctx)
	if len(servers) != 2 {
		t.Fatalf("servers after merge = %+v", servers)
	}
	byName := map[string]struct {
		command string
		args    string
		env     map[string]string
	}{}
	for _, server := range servers {
		byName[server.Name] = struct {
			command string
			args    string
			env     map[string]string
		}{server.Command, strings.Join(server.Arguments, "|"), server.Environment}
	}
	if got := byName["filesystem"]; got.command != "uvx" || got.args != "fs" || len(got.env) != 0 {
		t.Fatalf("updated filesystem = %+v", got)
	}
	if got := byName["browser"]; got.command != "browse-mcp" {
		t.Fatalf("added browser = %+v", got)
	}
	if !tt.HasText("Added 1 servers, Updated 1 servers") {
		t.Fatalf("merge summary missing: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestAgentMCPConfigImportSaveWithoutSelectionReportsError(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAgentTab()
	tt.Frame()
	st := application.agent
	st.openMCPImport()
	tt.Frame()
	st.mcpImportText.Set(`{"servers": {"fs": {"command": "npx"}}}`)
	tt.Frame()
	if err := tt.Click("Parse config"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Select none"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save servers"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Choose at least one server to import.") {
		t.Fatalf("empty selection error missing: %q", tt.Texts())
	}
	servers, _ := application.store.ListMCPServers(application.ctx)
	if len(servers) != 0 {
		t.Fatalf("servers saved without selection: %+v", servers)
	}
	noUntracked(t, tt)
}

func TestParseEnvAcceptsKeyValueAndJSON(t *testing.T) {
	env, err := parseEnv("ROOT=/srv\nTOKEN=a=b\n")
	if err != nil || env["ROOT"] != "/srv" || env["TOKEN"] != "a=b" {
		t.Fatalf("key-value env = %v, %v", env, err)
	}
	env, err = parseEnv(`{"API_KEY": "value", "PORT": 8080, "DEBUG": true}`)
	if err != nil || env["API_KEY"] != "value" || env["PORT"] != "8080" || env["DEBUG"] != "true" {
		t.Fatalf("json env = %v, %v", env, err)
	}
	if _, err := parseEnv(`{"bad": `); err == nil {
		t.Fatal("malformed JSON environment should be rejected")
	}
}
