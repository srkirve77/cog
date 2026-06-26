// Package llm defines the LLM provider abstraction and implementations.
package llm

import (
	"context"
	"encoding/json"

	"github.com/shubhamkirve/cog/internal/tool"
)

// MessageRole represents the role of a message participant.
type MessageRole string

const (
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
	RoleTool      MessageRole = "tool"
	RoleSystem    MessageRole = "system"
)

// Message represents a message in the conversation.
type Message struct {
	Role    MessageRole    `json:"role"`
	Content string         `json:"content,omitempty"`
	ToolUse []ToolCall     `json:"tool_use,omitempty"`
	ToolID  string         `json:"tool_id,omitempty"`
	ToolResult json.RawMessage `json:"tool_result,omitempty"`
}

// ToolCall represents a tool invocation requested by the LLM.
type ToolCall struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
}

// CompletionChoice represents a single completion choice from the LLM.
type CompletionChoice struct {
	Message      Message    `json:"message"`
	ToolCalls    []ToolCall `json:"tool_calls,omitempty"`
	StopReason   string     `json:"stop_reason,omitempty"`
	Thinking     string     `json:"thinking,omitempty"`
}

// CompletionResponse is the full response from a chat completion call.
type CompletionResponse struct {
	Choices    []CompletionChoice `json:"choices"`
	Usage      Usage              `json:"usage"`
}

// Usage tracks token consumption.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	CacheRead    int `json:"cache_read,omitempty"`
	CacheWrite   int `json:"cache_write,omitempty"`
}

// StreamEvent represents a single event in a streaming response.
type StreamEvent struct {
	Type    string `json:"type"` // "text", "tool_use", "thinking", "done", "error"
	Content string `json:"content,omitempty"`
	ToolCall *ToolCall `json:"tool_call,omitempty"`
	Usage   *Usage    `json:"usage,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// Provider is the interface that all LLM providers must implement.
type Provider interface {
	// Name returns the provider name (e.g., "anthropic", "openai").
	Name() string

	// Chat sends a completion request and returns the full response.
	Chat(ctx context.Context, req *ChatRequest) (*CompletionResponse, error)

	// ChatStream sends a completion request and returns a channel of stream events.
	ChatStream(ctx context.Context, req *ChatRequest) (<-chan StreamEvent, error)

	// Models returns the list of available models for this provider.
	Models(ctx context.Context) ([]ModelInfo, error)
}

// ModelInfo describes an available model.
type ModelInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Provider string `json:"provider"`
}

// ChatRequest is a unified request structure for all providers.
type ChatRequest struct {
	Model       string         `json:"model"`
	Messages    []Message      `json:"messages"`
	Tools       []tool.ToolSpec `json:"tools,omitempty"`
	Thinking    string         `json:"thinking,omitempty"` // "off", "low", "medium", "high"
	MaxTokens   int            `json:"max_tokens,omitempty"`
	Temperature float64        `json:"temperature,omitempty"`
	System      string         `json:"system,omitempty"`
	Stream      bool           `json:"stream,omitempty"`
}
