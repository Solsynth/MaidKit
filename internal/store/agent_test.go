package store

import (
	"context"
	"errors"
	"testing"

	"maidkit/internal/model"
)

func TestAgentProviderCRUDEncryptsKey(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)

	provider, err := s.CreateAgentProvider(ctx, "OpenAI", "sk-secret-key", "https://api.openai.com/v1/", "gpt-4o-mini", []string{"gpt-4o", "gpt-4o-mini"})
	if err != nil {
		t.Fatal(err)
	}
	if provider.Name != "OpenAI" || provider.BaseURL != "https://api.openai.com" || provider.Model != "gpt-4o-mini" {
		t.Fatalf("provider = %+v", provider)
	}
	if provider.EncryptedAPIKey == "sk-secret-key" || provider.EncryptedAPIKey == "" {
		t.Fatal("API key was not encrypted")
	}
	key, err := s.AgentProviderAPIKey(ctx, provider)
	if err != nil || key != "sk-secret-key" {
		t.Fatalf("key=%q err=%v", key, err)
	}
	models, err := s.ListAgentProviderModels(ctx, provider.ID)
	if err != nil || len(models) != 2 {
		t.Fatalf("models=%+v err=%v", models, err)
	}
	// Updating with an empty key keeps the stored key.
	updated, err := s.UpdateAgentProvider(ctx, provider.ID, "OpenAI Prod", "", "https://api.openai.com", "gpt-4o", []string{"o3"})
	if err != nil {
		t.Fatal(err)
	}
	key, _ = s.AgentProviderAPIKey(ctx, updated)
	if key != "sk-secret-key" || updated.Name != "OpenAI Prod" || updated.Model != "gpt-4o" {
		t.Fatalf("updated=%+v key=%q", updated, key)
	}
	models, _ = s.ListAgentProviderModels(ctx, provider.ID)
	if len(models) != 3 {
		t.Fatalf("models after update = %d", len(models))
	}
	if _, err := s.CreateAgentProvider(ctx, "X", "", "", "m", nil); err == nil {
		t.Fatal("expected API key requirement")
	}
	if err := s.DeleteAgentProvider(ctx, provider.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AgentProviderByID(ctx, provider.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("lookup after delete = %v", err)
	}
	models, _ = s.ListAgentProviderModels(ctx, provider.ID)
	if len(models) != 0 {
		t.Fatalf("models after delete = %d", len(models))
	}
}

func TestMCPServerAndSkillCRUD(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)

	server, err := s.CreateMCPServer(ctx, model.MCPServer{
		Name: "fs", Command: "npx",
		Arguments:   []string{"-y", "@modelcontextprotocol/server-filesystem"},
		Environment: map[string]string{"ROOT": "/srv"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if server.Name != "fs" || len(server.Arguments) != 2 || server.Environment["ROOT"] != "/srv" || !server.Enabled {
		t.Fatalf("server = %+v", server)
	}
	server.Enabled = false
	updated, err := s.UpdateMCPServer(ctx, server)
	if err != nil || updated.Enabled {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	if _, err := s.CreateMCPServer(ctx, model.MCPServer{Name: "", Command: "x"}); err == nil {
		t.Fatal("expected name requirement")
	}
	if err := s.DeleteMCPServer(ctx, server.ID); err != nil {
		t.Fatal(err)
	}

	skill, err := s.CreateAgentSkill(ctx, "Ops", "runbooks", "step one", true)
	if err != nil {
		t.Fatal(err)
	}
	if skill.Name != "Ops" || skill.Description != "runbooks" || skill.Content != "step one" {
		t.Fatalf("skill = %+v", skill)
	}
	if err := s.SetAgentSkillEnabled(ctx, skill.ID, false); err != nil {
		t.Fatal(err)
	}
	stored, _ := s.AgentSkillByID(ctx, skill.ID)
	if stored.Enabled {
		t.Fatal("skill was not disabled")
	}
	if _, err := s.CreateAgentSkill(ctx, "", "", "x", true); err == nil {
		t.Fatal("expected skill validation error")
	}
	if err := s.DeleteAgentSkill(ctx, skill.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListAgentSkills(ctx)
	if len(list) != 0 {
		t.Fatalf("skills after delete = %d", len(list))
	}
}
