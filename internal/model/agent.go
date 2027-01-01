package model

import (
	"strings"
	"time"
)

// AgentProvider is an encrypted, OpenAI-compatible chat provider profile.
// The vault database is encrypted and syncable, so profiles travel with a
// user's vault.
type AgentProvider struct {
	ID              int64
	Name            string
	EncryptedAPIKey string
	APIKeyNonce     string
	BaseURL         string
	Model           string
	UpdatedAt       time.Time
}

// AgentProviderModel is a model identifier known for a provider endpoint.
type AgentProviderModel struct {
	ID         int64
	ProviderID int64
	Model      string
	CreatedAt  time.Time
}

// NormalizeAgentBaseURL trims whitespace and trailing slashes. It mirrors the
// Flutter app, which stores bases without a trailing /v1 and appends the API
// version when dialing.
func NormalizeAgentBaseURL(value string) string {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.TrimRight(trimmed, "/")
	if strings.HasSuffix(trimmed, "/v1") {
		trimmed = strings.TrimSuffix(trimmed, "/v1")
	}
	return trimmed
}

// MCPServer is a locally launched Model Context Protocol server the agent can
// call tools on.
type MCPServer struct {
	ID          int64
	Name        string
	Command     string
	Arguments   []string
	Environment map[string]string
	Enabled     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// AgentSkill is a reusable expertise pack the agent can consult.
type AgentSkill struct {
	ID          int64
	Name        string
	Description string
	Content     string
	Enabled     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// MaxSkillContentLength bounds a skill payload handed to the model.
const MaxSkillContentLength = 32768

// ValidateAgentSkill checks the fields a skill needs.
func ValidateAgentSkill(name, content string) error {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(content) == "" {
		return ErrSkillNeedsNameAndContent
	}
	if len([]rune(strings.TrimSpace(content))) > MaxSkillContentLength {
		return ErrSkillTooLong
	}
	return nil
}

type skillError string

func (e skillError) Error() string { return string(e) }

const (
	// ErrSkillNeedsNameAndContent is returned for an empty skill name or body.
	ErrSkillNeedsNameAndContent = skillError("a skill needs a name and content")
	// ErrSkillTooLong is returned when content exceeds MaxSkillContentLength.
	ErrSkillTooLong = skillError("skill content is limited to 32768 characters")
)
