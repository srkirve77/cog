package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/shubhamkirve/cog/internal/command"
	"github.com/shubhamkirve/cog/internal/config"
	"github.com/shubhamkirve/cog/internal/llm"
	"github.com/shubhamkirve/cog/internal/session"
	"github.com/shubhamkirve/cog/internal/tool"
)

// mockProvider implements llm.Provider for testing.
type mockProvider struct {
	responses []*llm.CompletionResponse
	callIndex int
}

func (m *mockProvider) Name() string { return "mock" }
func (m *mockProvider) Models(ctx context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "mock-model", Provider: "mock"}}, nil
}
func (m *mockProvider) Chat(ctx context.Context, req *llm.ChatRequest) (*llm.CompletionResponse, error) {
	if m.callIndex >= len(m.responses) {
		return &llm.CompletionResponse{
			Choices: []llm.CompletionChoice{{
				Message: llm.Message{Role: llm.RoleAssistant, Content: "Done"},
			}},
		}, nil
	}
	resp := m.responses[m.callIndex]
	m.callIndex++
	return resp, nil
}
func (m *mockProvider) ChatStream(ctx context.Context, req *llm.ChatRequest) (<-chan llm.StreamEvent, error) {
	ch := make(chan llm.StreamEvent, 10)
	if m.callIndex < len(m.responses) {
		resp := m.responses[m.callIndex]
		m.callIndex++
		go func() {
			ch <- llm.StreamEvent{Type: "text", Content: resp.Choices[0].Message.Content}
			ch <- llm.StreamEvent{Type: "done", Usage: &resp.Usage}
			close(ch)
		}()
	} else {
		go func() {
			ch <- llm.StreamEvent{Type: "text", Content: "Done"}
			ch <- llm.StreamEvent{Type: "done"}
			close(ch)
		}()
	}
	return ch, nil
}

func TestAgentRun(t *testing.T) {
	cfg := config.DefaultConfig()
	toolReg := tool.NewRegistry()
	toolReg.Register(tool.NewReadTool())

	sess := session.NewSession("mock-model", "mock")
	mgr := session.NewManager("/tmp/cog-test")
	cmdReg := command.NewRegistry()

	provider := &mockProvider{
		responses: []*llm.CompletionResponse{
			{
				Choices: []llm.CompletionChoice{{
					Message: llm.Message{
						Role:    llm.RoleAssistant,
						Content: "Hello! How can I help?",
					},
				}},
				Usage: llm.Usage{InputTokens: 10, OutputTokens: 5},
			},
		},
	}

	agent := New(cfg, provider, toolReg, sess, mgr, cmdReg)
	agent.OnMessage = func(role, content string) {}

	_, err := agent.Run(context.Background(), "Say hello")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	entries := sess.GetEntries()
	if len(entries) != 2 {
		t.Errorf("expected 2 entries, got %d", len(entries))
	}
}

func TestAgentToolCall(t *testing.T) {
	cfg := config.DefaultConfig()
	toolReg := tool.NewRegistry()
	toolReg.Register(tool.NewBashTool())

	sess := session.NewSession("mock-model", "mock")
	mgr := session.NewManager("/tmp/cog-test")
	cmdReg := command.NewRegistry()

	// Simulate a tool call response
	toolCallInput, _ := json.Marshal(map[string]string{"command": "echo hello"})

	provider := &mockProvider{
		responses: []*llm.CompletionResponse{
			{
				Choices: []llm.CompletionChoice{{
					Message: llm.Message{Role: llm.RoleAssistant},
					ToolCalls: []llm.ToolCall{{
						ID: "tc1", Name: "bash", Input: toolCallInput,
					}},
				}},
			},
			{
				Choices: []llm.CompletionChoice{{
					Message: llm.Message{Role: llm.RoleAssistant, Content: "Done"},
				}},
			},
		},
	}

	agent := New(cfg, provider, toolReg, sess, mgr, cmdReg)
	agent.OnMessage = func(role, content string) {}
	agent.OnToolUse = func(id, name string, input json.RawMessage) {}
	agent.OnToolResult = func(id string, result *tool.Result, err error) {}

	_, err := agent.Run(context.Background(), "Run a command")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	entries := sess.GetEntries()
	if len(entries) < 3 {
		t.Errorf("expected at least 3 entries, got %d", len(entries))
	}
}
