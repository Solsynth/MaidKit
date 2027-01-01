package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxConversations caps the history folder; the oldest entries are evicted
// first, matching the Flutter store.
const MaxConversations = 20

// ConversationMessage is one saved chat message: the rendered text and any
// attachments or mentions that rode with it.
type ConversationMessage struct {
	Role        string            `json:"role"`
	Text        string            `json:"text"`
	Attachments []AgentAttachment `json:"attachments,omitempty"`
	Mentions    []AgentMention    `json:"mentions,omitempty"`
}

// Conversation is a saved chat with its messages.
type Conversation struct {
	ID         int64
	Title      string
	ProviderID *int64
	ModelID    *int64
	Messages   []ConversationMessage
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ConversationSummary is the metadata line of a saved conversation.
type ConversationSummary struct {
	ID         int64
	Title      string
	ProviderID *int64
	ModelID    *int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ConversationDraft is what a save writes.
type ConversationDraft struct {
	Title      string
	Messages   []ConversationMessage
	ProviderID *int64
	ModelID    *int64
}

type conversationHeader struct {
	ID         int64
	Title      string
	ProviderID *int64
	ModelID    *int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// MarshalJSON writes the header line in the Flutter store's field names and
// ISO-8601 timestamps.
func (h conversationHeader) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID         int64  `json:"id"`
		Title      string `json:"title"`
		ProviderID *int64 `json:"providerId"`
		ModelID    *int64 `json:"modelId"`
		CreatedAt  string `json:"createdAt"`
		UpdatedAt  string `json:"updatedAt"`
	}{
		ID: h.ID, Title: h.Title, ProviderID: h.ProviderID, ModelID: h.ModelID,
		CreatedAt: h.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt: h.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
}

// ConversationStore keeps conversations as JSON Lines files (one per
// conversation) under a folder, device-local and never inside the vault.
type ConversationStore struct {
	Dir string
	Now func() time.Time
}

// NewConversationStore returns a store rooted at dir.
func NewConversationStore(dir string) *ConversationStore {
	return &ConversationStore{Dir: dir, Now: time.Now}
}

func (s *ConversationStore) clock() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *ConversationStore) path(id int64) string {
	return filepath.Join(s.Dir, strconv.FormatInt(id, 10)+".jsonl")
}

// List returns conversation summaries, newest first.
func (s *ConversationStore) List() ([]ConversationSummary, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []ConversationSummary
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.Dir, entry.Name()))
		if err != nil {
			continue
		}
		header, ok := parseHeader(firstLine(string(data)))
		if !ok {
			continue
		}
		out = append(out, ConversationSummary{
			ID: header.ID, Title: header.Title, ProviderID: header.ProviderID,
			ModelID: header.ModelID, CreatedAt: header.CreatedAt, UpdatedAt: header.UpdatedAt,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// Load reads one saved conversation.
func (s *ConversationStore) Load(id int64) (*Conversation, error) {
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	header, ok := parseHeader(firstLine(string(data)))
	if !ok {
		return nil, nil
	}
	conv := &Conversation{
		ID: header.ID, Title: header.Title, ProviderID: header.ProviderID,
		ModelID: header.ModelID, CreatedAt: header.CreatedAt, UpdatedAt: header.UpdatedAt,
	}
	for _, line := range lines[min(1, len(lines)):] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var message ConversationMessage
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			continue
		}
		if message.Role == "" {
			message.Role = "assistant"
		}
		conv.Messages = append(conv.Messages, message)
	}
	return conv, nil
}

// Save writes a conversation, creating a new id when id is zero, and returns
// the id. Writes are atomic (temp file + rename) and old entries beyond the
// cap are evicted.
func (s *ConversationStore) Save(draft ConversationDraft, id int64) (int64, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return 0, err
	}
	now := s.clock()
	createdAt := now
	if id == 0 {
		next, err := s.nextID()
		if err != nil {
			return 0, err
		}
		id = next
	} else if existing, err := s.headerFor(id); err == nil && existing != nil {
		createdAt = existing.CreatedAt
	}
	header := conversationHeader{
		ID: id, Title: draft.Title, ProviderID: draft.ProviderID, ModelID: draft.ModelID,
		CreatedAt: createdAt, UpdatedAt: now,
	}
	var b strings.Builder
	line, err := json.Marshal(header)
	if err != nil {
		return 0, err
	}
	b.Write(line)
	b.WriteByte('\n')
	for _, message := range draft.Messages {
		line, err := json.Marshal(message)
		if err != nil {
			return 0, err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	target := s.path(id)
	temp := target + ".tmp"
	if err := os.WriteFile(temp, []byte(b.String()), 0o600); err != nil {
		return 0, err
	}
	if err := os.Rename(temp, target); err != nil {
		_ = os.Remove(temp)
		return 0, err
	}
	s.evict()
	return id, nil
}

// Delete removes one conversation file.
func (s *ConversationStore) Delete(id int64) error {
	err := os.Remove(s.path(id))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *ConversationStore) nextID() (int64, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 1, nil
		}
		return 0, err
	}
	var maxID int64
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".jsonl")
		if value, err := strconv.ParseInt(name, 10, 64); err == nil && value > maxID {
			maxID = value
		}
	}
	return maxID + 1, nil
}

func (s *ConversationStore) headerFor(id int64) (*conversationHeader, error) {
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	header, ok := parseHeader(firstLine(string(data)))
	if !ok {
		return nil, errors.New("agent: invalid conversation header")
	}
	return &header, nil
}

func (s *ConversationStore) evict() {
	list, err := s.List()
	if err != nil || len(list) <= MaxConversations {
		return
	}
	for _, old := range list[MaxConversations:] {
		_ = os.Remove(s.path(old.ID))
	}
}

func firstLine(content string) string {
	if content == "" {
		return ""
	}
	if index := strings.IndexByte(content, '\n'); index >= 0 {
		return content[:index]
	}
	return content
}

func parseHeader(line string) (conversationHeader, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return conversationHeader{}, false
	}
	var raw struct {
		ID         int64  `json:"id"`
		Title      string `json:"title"`
		ProviderID *int64 `json:"providerId"`
		ModelID    *int64 `json:"modelId"`
		CreatedAt  string `json:"createdAt"`
		UpdatedAt  string `json:"updatedAt"`
	}
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return conversationHeader{}, false
	}
	parseTime := func(value string) time.Time {
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
		if err != nil {
			return time.Time{}
		}
		return t
	}
	return conversationHeader{
		ID: raw.ID, Title: raw.Title, ProviderID: raw.ProviderID, ModelID: raw.ModelID,
		CreatedAt: parseTime(raw.CreatedAt), UpdatedAt: parseTime(raw.UpdatedAt),
	}, true
}

// String returns the conversation summary's display title.
func (s ConversationSummary) String() string {
	if strings.TrimSpace(s.Title) != "" {
		return s.Title
	}
	return fmt.Sprintf("Conversation %d", s.ID)
}
