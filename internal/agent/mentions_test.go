package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMentionTokenAndReference(t *testing.T) {
	mention := AgentMention{Kind: MentionServer, ID: 3, Name: "Build host", Detail: "root@10.0.0.3"}
	if got := mention.Token(); got != "@Build_host" {
		t.Fatalf("token = %q", got)
	}
	if got := mention.ReferenceLine(); got != "server #3: Build host (root@10.0.0.3)" {
		t.Fatalf("reference = %q", got)
	}
	if got := (AgentMention{Kind: MentionSnippet, ID: 7, Name: "backup"}).ReferenceLine(); got != "snippet #7: backup" {
		t.Fatalf("snippet reference = %q", got)
	}
	block := MentionReferenceBlock([]AgentMention{mention})
	if !strings.Contains(block, "--- Referenced resources (named by the user with @) ---") ||
		!strings.Contains(block, "- server #3: Build host (root@10.0.0.3)") ||
		!strings.Contains(block, "--- End of referenced resources ---") {
		t.Fatalf("block = %q", block)
	}
	if MentionReferenceBlock(nil) != "" {
		t.Fatal("empty mentions should make no block")
	}
}

func TestMentionPresenceAndPruning(t *testing.T) {
	mention := AgentMention{Kind: MentionSnippet, ID: 7, Name: "backup"}
	if !MentionPresent("run @backup now", mention) {
		t.Fatal("@backup should be present")
	}
	if MentionPresent("run now", mention) {
		t.Fatal("deleted token should not be present")
	}
	if MentionPresent("run @backup_full now", mention) {
		t.Fatal("longer token should not match")
	}
	if !MentionPresent("run @backup", mention) || !MentionPresent("@backup,", mention) {
		t.Fatal("whole tokens at end or before punctuation should match")
	}
	other := AgentMention{Kind: MentionServer, ID: 1, Name: "web"}
	live := LiveMentions("run @backup now", []AgentMention{mention, other})
	if len(live) != 1 || live[0] != mention {
		t.Fatalf("live mentions = %+v", live)
	}
}

func TestMentionCandidatesOrderAndDetails(t *testing.T) {
	servers := []ServerTarget{{ID: 1, Name: "prod", Host: "10.0.0.1", Username: "root"}}
	snippets := []SnippetTarget{{ID: 2, Name: "disk"}}
	skills := []SkillTarget{{ID: 3, Name: "Ops", Description: "runbooks"}}
	candidates := MentionCandidates(servers, snippets, skills, false)
	if len(candidates) != 3 {
		t.Fatalf("candidates = %+v", candidates)
	}
	if candidates[0].Kind != MentionServer || candidates[0].Detail != "root@10.0.0.1" ||
		candidates[1].Kind != MentionSnippet || candidates[1].Detail != "" ||
		candidates[2].Kind != MentionSkill || candidates[2].Detail != "runbooks" {
		t.Fatalf("ordered candidates = %+v", candidates)
	}
	hidden := MentionCandidates(servers, nil, nil, true)
	if hidden[0].Detail != "root" {
		t.Fatalf("hidden detail = %q", hidden[0].Detail)
	}
}

func TestMentionJSONRoundTrip(t *testing.T) {
	original := AgentMention{Kind: MentionSkill, ID: 8, Name: "nginx", Detail: "web server"}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var decoded AgentMention
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded != original {
		t.Fatalf("round trip = %+v, want %+v", decoded, original)
	}
}
