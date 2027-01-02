package app

import (
	"strings"
	"testing"
)

const composeFixtureSource = `services:
  web:
    image: "nginx:1.25"
    ports:
      - "8080:80"
      - 443:443
    environment:
      APP_ENV: production
      DEBUG: "true"
    volumes:
      - "/data:/usr/share/nginx/html"
  db:
    image: postgres:16
    environment:
      - POSTGRES_PASSWORD=secret
`

func TestParseComposeServicesAndBuildYAML(t *testing.T) {
	services, ok := parseComposeServices(composeFixtureSource)
	if !ok || len(services) != 2 {
		t.Fatalf("parsed = %+v ok=%v", services, ok)
	}
	web := services[0]
	if web.Name != "web" || web.Image != "nginx:1.25" || web.Ports != "8080:80\n443:443" {
		t.Fatalf("web = %+v", web)
	}
	if web.Environment != "APP_ENV=production\nDEBUG=true" {
		t.Fatalf("web environment = %q", web.Environment)
	}
	if web.Volumes != "/data:/usr/share/nginx/html" {
		t.Fatalf("web volumes = %q", web.Volumes)
	}
	db := services[1]
	if db.Name != "db" || db.Image != "postgres:16" || db.Environment != "POSTGRES_PASSWORD=secret" {
		t.Fatalf("db = %+v", db)
	}

	built := buildComposeYAML(services)
	if !strings.Contains(built, "    image: \"nginx:1.25\"") || !strings.Contains(built, "      APP_ENV: \"production\"") {
		t.Fatalf("built YAML = %s", built)
	}
	if !strings.Contains(built, "      - \"POSTGRES_PASSWORD=secret\"") {
		t.Fatalf("list environment should stay a sequence:\n%s", built)
	}
	roundTrip, ok := parseComposeServices(built)
	if !ok || len(roundTrip) != 2 {
		t.Fatalf("round trip failed: %+v ok=%v\n%s", roundTrip, ok, built)
	}
	if roundTrip[0].Image != web.Image || roundTrip[0].Ports != web.Ports ||
		roundTrip[0].Environment != web.Environment || roundTrip[0].Volumes != web.Volumes {
		t.Fatalf("round trip web = %+v", roundTrip[0])
	}
	if roundTrip[1].Environment != db.Environment {
		t.Fatalf("round trip db = %+v", roundTrip[1])
	}
}

func TestParseComposeServicesRejectsAdvancedFiles(t *testing.T) {
	cases := map[string]string{
		"top level version":    "version: \"3\"\nservices:\n  web:\n    image: nginx\n",
		"unsupported key":      "services:\n  web:\n    image: nginx\n    deploy:\n      replicas: 2\n",
		"missing image":        "services:\n  web:\n    ports:\n      - \"80:80\"\n",
		"no services":          "networks:\n  front: {}\n",
		"empty services":       "services:\n",
		"unsupported root key": "services:\n  web:\n    image: nginx\n    networks:\n      - front\n",
		"flow mapping value":   "services:\n  web:\n    image: nginx\n    ports:\n      - 80:80\n    build: .\n",
		"invalid service name": "services:\n  bad name:\n    image: nginx\n",
	}
	for name, source := range cases {
		if services, ok := parseComposeServices(source); ok {
			t.Errorf("%s: expected parse failure, got %+v", name, services)
		}
	}
	if !looksLikeComposeTOML("[[services]]\nname = \"web\"\n") {
		t.Fatal("TOML table array should be detected")
	}
	if !looksLikeComposeTOML("[services.web]\nimage = \"nginx\"\n") {
		t.Fatal("TOML table should be detected")
	}
	if looksLikeComposeTOML(composeFixtureSource) {
		t.Fatal("YAML should not look like TOML")
	}
}

func TestComposeEditorStateModesAndValidation(t *testing.T) {
	// Empty file: guided default service.
	empty := newComposeEditorState(composeFile{Name: "compose.yaml", Content: ""})
	if empty.mode.Peek() != composeEditorGuided {
		t.Fatalf("empty mode = %q", empty.mode.Peek())
	}
	drafts := empty.services.Peek()
	if len(drafts) != 1 || drafts[0].name.Peek() != "app" || drafts[0].image.Peek() != "nginx:alpine" {
		t.Fatalf("default drafts = %+v", drafts)
	}
	content, err := composeEditorContent(empty)
	if err != nil || !strings.Contains(content, "services:\n  app:\n    image: \"nginx:alpine\"\n") {
		t.Fatalf("empty content = %q err=%v", content, err)
	}

	// Simple file loads into guided mode.
	guided := newComposeEditorState(composeFile{Name: "docker-compose.yml", Content: composeFixtureSource})
	if guided.mode.Peek() != composeEditorGuided || len(guided.services.Peek()) != 2 {
		t.Fatalf("guided editor = mode %q services %d", guided.mode.Peek(), len(guided.services.Peek()))
	}
	if !strings.Contains(guided.hint.Peek(), "2 services") || guided.fileName.Peek() != "docker-compose.yml" {
		t.Fatalf("guided hint/file = %q / %q", guided.hint.Peek(), guided.fileName.Peek())
	}

	// Advanced YAML opens in raw mode and stays byte-for-byte editable.
	advanced := "services:\n  web:\n    image: nginx\n    deploy:\n      replicas: 2\n"
	raw := newComposeEditorState(composeFile{Name: "compose.yaml", Content: advanced})
	if raw.mode.Peek() != composeEditorRaw || raw.raw.Peek() != advanced {
		t.Fatalf("advanced editor = mode %q raw %q", raw.mode.Peek(), raw.raw.Peek())
	}
	if content, err := composeEditorContent(raw); err != nil || content != advanced {
		t.Fatalf("raw content = %q err=%v", content, err)
	}

	// A .toml compose file also opens raw.
	toml := newComposeEditorState(composeFile{Name: "compose.toml", Content: "[services.web]\nimage = \"nginx\"\n"})
	if toml.mode.Peek() != composeEditorRaw {
		t.Fatalf("toml mode = %q", toml.mode.Peek())
	}
	if content, err := composeEditorContent(toml); err != nil || !strings.HasSuffix(content, "\n") {
		t.Fatalf("toml content = %q err=%v", content, err)
	}

	// Guided -> raw renders the form; raw -> guided parses it back.
	switchComposeEditorMode(guided, composeEditorRaw)
	if guided.mode.Peek() != composeEditorRaw || !strings.Contains(guided.raw.Peek(), "image: \"nginx:1.25\"") {
		t.Fatalf("guided->raw = %q / %q", guided.mode.Peek(), guided.raw.Peek())
	}
	switchComposeEditorMode(guided, composeEditorGuided)
	if guided.mode.Peek() != composeEditorGuided || len(guided.services.Peek()) != 2 {
		t.Fatalf("raw->guided = %q / %d", guided.mode.Peek(), len(guided.services.Peek()))
	}
	// Raw -> guided refuses files the guided form cannot represent.
	switchComposeEditorMode(guided, composeEditorRaw)
	guided.raw.Set(advanced)
	switchComposeEditorMode(guided, composeEditorGuided)
	if guided.mode.Peek() != composeEditorRaw || guided.errMsg.Peek() == "" {
		t.Fatalf("unsupported raw should stay raw with an error: %q / %q", guided.mode.Peek(), guided.errMsg.Peek())
	}

	// Validation on save.
	bad := newComposeEditorState(composeFile{Name: "compose.yaml", Content: ""})
	bad.services.Peek()[0].name.Set("bad name")
	if _, err := composeEditorContent(bad); err == nil {
		t.Fatal("invalid service name should fail validation")
	}
	bad.services.Peek()[0].name.Set("app")
	bad.services.Peek()[0].image.Set("  ")
	if _, err := composeEditorContent(bad); err == nil {
		t.Fatal("empty image should fail validation")
	}
	bad.services.Peek()[0].image.Set("nginx")
	bad.addService()
	bad.services.Peek()[1].name.Set("app")
	bad.services.Peek()[1].image.Set("redis")
	if _, err := composeEditorContent(bad); err == nil {
		t.Fatal("duplicate service names should fail validation")
	}
	bad.services.Peek()[1].name.Set("cache")
	bad.removeService(1)
	if len(bad.services.Peek()) != 1 {
		t.Fatalf("removeService = %d services", len(bad.services.Peek()))
	}
	bad.removeService(0)
	if len(bad.services.Peek()) != 1 {
		t.Fatal("removeService should keep the last service")
	}
	bad.mode.Set(composeEditorRaw)
	bad.raw.Set("   ")
	if _, err := composeEditorContent(bad); err == nil {
		t.Fatal("empty raw file should fail validation")
	}
}
