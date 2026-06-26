package session

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// CompactThreshold is the fraction of max context tokens that triggers compaction.
const CompactThreshold = 0.85

// CompactMessages summarizes older messages while keeping recent ones.
// It replaces messages before the cutoff with a single summary entry.
//
// maxTokens is the context window token limit.
// Returns true if compaction was performed.
func (s *Session) CompactMessages(maxTokens int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.entries) < 4 {
		return false
	}

	// Estimate token count (rough: 4 chars ≈ 1 token)
	totalTokens := 0
	for _, e := range s.entries {
		totalTokens += estimateTokens(e.Content)
	}

	if float64(totalTokens) < float64(maxTokens)*CompactThreshold {
		return false // No compaction needed
	}

	// Keep the last 1/3 of entries, summarize the first 2/3
	keepCount := len(s.entries) / 3
	if keepCount < 2 {
		keepCount = 2
	}
	cutoff := len(s.entries) - keepCount

	// Build summary of old entries
	var summary strings.Builder
	summary.WriteString("## Previous Conversation Summary\n\n")
	summary.WriteString("The following is a summary of earlier messages in this conversation:\n\n")

	for i, e := range s.entries[:cutoff] {
		switch e.Type {
		case EntryUser:
			content := truncateText(e.Content, 200)
			if content != "" {
				summary.WriteString(fmt.Sprintf("- User asked: %s\n", content))
			}
		case EntryAssistant:
			content := truncateText(e.Content, 200)
			if content != "" {
				summary.WriteString(fmt.Sprintf("- Assistant responded: %s\n", content))
			}
		case EntryToolCall:
			if e.ToolName != "" {
				summary.WriteString(fmt.Sprintf("- Used tool: %s\n", e.ToolName))
			}
		case EntryToolResult:
			// Skip tool results in summary
		}
		_ = i
	}

	summary.WriteString(fmt.Sprintf("\n(The above covers %d previous messages.)\n", cutoff))

	// Create compaction entry
	compactEntry := Entry{
		ID:        uuid.New().String(),
		ParentID:  s.entries[cutoff-1].ID,
		Type:      EntryCompaction,
		Role:      "system",
		Content:   summary.String(),
		CreatedAt: time.Now(),
	}

	// Replace old entries with the compaction entry
	newEntries := make([]Entry, 0, keepCount+1)
	newEntries = append(newEntries, compactEntry)
	newEntries = append(newEntries, s.entries[cutoff:]...)
	s.entries = newEntries
	s.UpdatedAt = time.Now()

	return true
}

// estimateTokens roughly estimates token count for a string.
func estimateTokens(s string) int {
	if s == "" {
		return 0
	}
	return len(s) / 4
}

func truncateText(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

// Ensure uuid is used
var _ = uuid.New
