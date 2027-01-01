package agent

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MentionKind is what a resource named with @ in a prompt is.
type MentionKind string

const (
	MentionServer  MentionKind = "server"
	MentionSnippet MentionKind = "snippet"
	MentionSkill   MentionKind = "skill"
)

// AgentMention is one resource the composer can offer after an @, and one the
// reader picked. It rides the turn like an attachment and is saved with it.
type AgentMention struct {
	Kind   MentionKind `json:"kind"`
	ID     int64       `json:"id"`
	Name   string      `json:"name"`
	Detail string      `json:"detail,omitempty"`
}

// UnmarshalJSON reads a saved mention, defaulting an unknown kind to server
// as the Flutter store does.
func (m *AgentMention) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind   string `json:"kind"`
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	kind := MentionKind(raw.Kind)
	switch kind {
	case MentionServer, MentionSnippet, MentionSkill:
	default:
		kind = MentionServer
	}
	m.Kind, m.ID, m.Name, m.Detail = kind, raw.ID, raw.Name, raw.Detail
	return nil
}

// Token is what the reader types: @name, with whitespace runs written as
// underscores so the token stays one word.
func (m AgentMention) Token() string {
	return "@" + strings.Join(strings.Fields(strings.TrimSpace(m.Name)), "_")
}

// ReferenceLine is the line the turn carries for this resource.
func (m AgentMention) ReferenceLine() string {
	base := string(m.Kind) + " #" + strconv.FormatInt(m.ID, 10) + ": " + m.Name
	if m.Detail == "" {
		return base
	}
	return base + " (" + m.Detail + ")"
}

// MentionPresent reports whether mention's token still stands in text as a
// whole name, so deleting @name stops it riding the turn.
func MentionPresent(text string, mention AgentMention) bool {
	token := mention.Token()
	if token == "" || token == "@" {
		return false
	}
	for offset := 0; offset <= len(text); {
		index := strings.Index(text[offset:], token)
		if index < 0 {
			return false
		}
		index += offset
		end := index + len(token)
		if end >= len(text) {
			return true
		}
		r, _ := utf8.DecodeRuneInString(text[end:])
		if !isNameRune(r) {
			return true
		}
		offset = index + 1
	}
	return false
}

func isMentionSpace(r rune) bool {
	return r == ' ' || r == '\n' || r == '\t'
}

func isNameRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') ||
		(r >= '0' && r <= '9') || r == '_'
}

// MentionReferenceBlock is the block UserContent appends to a turn that named
// resources, so the model knows which row each @name meant.
func MentionReferenceBlock(mentions []AgentMention) string {
	if len(mentions) == 0 {
		return ""
	}
	lines := make([]string, 0, len(mentions)+2)
	lines = append(lines, "--- Referenced resources (named by the user with @) ---")
	for _, mention := range mentions {
		lines = append(lines, "- "+mention.ReferenceLine())
	}
	lines = append(lines, "--- End of referenced resources ---")
	return strings.Join(lines, "\n")
}

// LiveMentions drops the resources whose token is no longer in text.
func LiveMentions(text string, mentions []AgentMention) []AgentMention {
	if len(mentions) == 0 {
		return nil
	}
	var live []AgentMention
	for _, mention := range mentions {
		if MentionPresent(text, mention) {
			live = append(live, mention)
		}
	}
	return live
}

// MentionCandidates lists every resource the composer can offer after an @,
// in the order the system prompt lists them: servers, snippets, enabled
// skills. The caller passes only enabled skills.
func MentionCandidates(servers []ServerTarget, snippets []SnippetTarget, skills []SkillTarget, hideAddresses bool) []AgentMention {
	out := make([]AgentMention, 0, len(servers)+len(snippets)+len(skills))
	for _, server := range servers {
		detail := server.Username
		if !hideAddresses {
			detail = server.Username + "@" + server.Host
		}
		out = append(out, AgentMention{
			Kind: MentionServer, ID: server.ID, Name: server.Name, Detail: detail,
		})
	}
	for _, snippet := range snippets {
		out = append(out, AgentMention{
			Kind: MentionSnippet, ID: snippet.ID, Name: snippet.Name,
		})
	}
	for _, skill := range skills {
		out = append(out, AgentMention{
			Kind: MentionSkill, ID: skill.ID, Name: skill.Name, Detail: skill.Description,
		})
	}
	return out
}

// IsMentionSpace reports whether r ends a mention token.
func IsMentionSpace(r rune) bool { return isMentionSpace(r) }
