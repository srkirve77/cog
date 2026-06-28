// Package session manages conversation persistence with tree/branch support.
package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shubhamkirve/cog/internal/llm"
)

// EntryType distinguishes different kinds of session entries.
type EntryType string

const (
	EntryUser      EntryType = "user"
	EntryAssistant EntryType = "assistant"
	EntryToolCall  EntryType = "tool_call"
	EntryToolResult EntryType = "tool_result"
	EntrySystem    EntryType = "system"
	EntryCompaction EntryType = "compaction"
)

// Entry is a single entry in a session.
type Entry struct {
	ID         string          `json:"id"`
	ParentID   string          `json:"parent_id,omitempty"`
	Type       EntryType       `json:"type"`
	Role       llm.MessageRole `json:"role,omitempty"`
	Content    string          `json:"content,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolName   string          `json:"tool_name,omitempty"`
	ToolInput  json.RawMessage `json:"tool_input,omitempty"`
	ToolCalls  []llm.ToolCall  `json:"tool_calls,omitempty"`
	Metadata   map[string]any  `json:"metadata,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	Tokens     int             `json:"tokens,omitempty"`
}

// Session represents a single conversation session stored as a tree of entries.
type Session struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Model     string    `json:"model"`
	Provider  string    `json:"provider"`
	FilePath  string    `json:"-"` // not serialized

	mu      sync.RWMutex
	entries []Entry
	rootID  string // entry ID of the root (first user message)
}

// NewSession creates a new session with the given model and provider.
func NewSession(model, provider string) *Session {
	id := uuid.New().String()
	return &Session{
		ID:        id,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Model:     model,
		Provider:  provider,
	}
}

// Clone creates a deep copy of the session with a new ID (for forking).
func (s *Session) Clone() *Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	newS := NewSession(s.Model, s.Provider)
	newS.Name = s.Name + " (fork)"
	newS.entries = make([]Entry, len(s.entries))
	copy(newS.entries, s.entries)
	return newS
}

// AddEntry appends an entry to the session.
func (s *Session) AddEntry(entry Entry) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entry.ID == "" {
		entry.ID = uuid.New().String()
	}
	entry.CreatedAt = time.Now()

	// Link to last entry if no parent set
	if entry.ParentID == "" && len(s.entries) > 0 {
		entry.ParentID = s.entries[len(s.entries)-1].ID
	}
	if entry.ParentID == "" && len(s.entries) == 0 {
		s.rootID = entry.ID
	}

	s.entries = append(s.entries, entry)
	s.UpdatedAt = time.Now()
	return entry.ID
}

// GetEntries returns all entries in order (linear view of the current branch).
func (s *Session) GetEntries() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Entry, len(s.entries))
	copy(result, s.entries)
	return result
}

// GetBranch returns entries on the path from root to the given entry ID.
func (s *Session) GetBranch(entryID string) ([]Entry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Build parent lookup
	parents := make(map[string]string)
	entriesByID := make(map[string]Entry)
	for _, e := range s.entries {
		entriesByID[e.ID] = e
		if e.ParentID != "" {
			parents[e.ID] = e.ParentID
		}
	}

	// Walk up to root
	var path []Entry
	current := entryID
	for current != "" {
		e, ok := entriesByID[current]
		if !ok {
			return nil, fmt.Errorf("entry %s not found", current)
		}
		path = append([]Entry{e}, path...)
		parent, ok := parents[current]
		if !ok {
			break
		}
		current = parent
	}

	return path, nil
}

// ToMessages converts session entries to LLM messages for the provider.
func (s *Session) ToMessages() ([]llm.Message, error) {
	entries := s.GetEntries()
	messages := make([]llm.Message, 0, len(entries))

	for _, e := range entries {
		switch e.Type {
		case EntryUser:
			messages = append(messages, llm.Message{
				Role:    llm.RoleUser,
				Content: e.Content,
			})
		case EntryAssistant:
			msg := llm.Message{
				Role:    llm.RoleAssistant,
				Content: e.Content,
			}
			if len(e.ToolCalls) > 0 {
				msg.ToolUse = e.ToolCalls
			}
			messages = append(messages, msg)
		case EntryToolCall:
			// Tool call follows an assistant message
			// For now, keep as separate assistant message with content
			messages = append(messages, llm.Message{
				Role:    llm.RoleAssistant,
				Content: fmt.Sprintf("Tool call: %s(%s)", e.ToolName, string(e.ToolInput)),
			})
		case EntryToolResult:
			messages = append(messages, llm.Message{
				Role:    llm.RoleTool,
				Content: e.Content,
				ToolID:  e.ToolCallID,
			})
		case EntrySystem:
			messages = append(messages, llm.Message{
				Role:    llm.RoleSystem,
				Content: e.Content,
			})
		}
	}

	return messages, nil
}

// Save persists the session to its file path.
func (s *Session) Save() error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.FilePath == "" {
		return fmt.Errorf("session file path not set")
	}

	dir := filepath.Dir(s.FilePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir session dir: %w", err)
	}

	f, err := os.Create(s.FilePath)
	if err != nil {
		return fmt.Errorf("create session file: %w", err)
	}
	defer f.Close()

	encoder := json.NewEncoder(f)
	for _, entry := range s.entries {
		if err := encoder.Encode(entry); err != nil {
			return fmt.Errorf("encode entry: %w", err)
		}
	}

	return nil
}

// LoadSession loads a session from a JSONL file.
func LoadSession(filePath string) (*Session, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read session file: %w", err)
	}

	s := &Session{
		FilePath: filePath,
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		var entry Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return nil, fmt.Errorf("decode entry: %w", err)
		}
		if s.ID == "" {
			s.ID = entry.ID
			// Try to read metadata
		}
		if s.rootID == "" {
			s.rootID = entry.ID
		}
		s.entries = append(s.entries, entry)
	}

	if s.ID == "" {
		s.ID = uuid.New().String()
	}
	s.UpdatedAt = time.Now()

	return s, nil
}
