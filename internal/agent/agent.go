// Package agent implements the core agent loop: send messages, receive responses, dispatch tool calls.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/shubhamkirve/cog/internal/command"
	"github.com/shubhamkirve/cog/internal/config"
	projectctx "github.com/shubhamkirve/cog/internal/context"
	"github.com/shubhamkirve/cog/internal/llm"
	"github.com/shubhamkirve/cog/internal/session"
	"github.com/shubhamkirve/cog/internal/tool"
)

// Agent manages the conversation loop with the LLM.
type Agent struct {
	cfg       *config.Config
	provider  llm.Provider
	tools     *tool.Registry
	session   *session.Session
	manager   *session.Manager
	cmdReg    *command.Registry
	system    string

	mu sync.Mutex

	// Callbacks for streaming events
	OnStream     func(event llm.StreamEvent)
	OnMessage    func(role, content string)
	OnDone       func(usage llm.Usage)
	OnToolUse    func(toolCallID, name string, input json.RawMessage)
	OnToolResult func(toolCallID string, result *tool.Result, err error)
	OnError      func(err error)
}

// New creates a new Agent.
func New(cfg *config.Config, provider llm.Provider, toolReg *tool.Registry, sess *session.Session, mgr *session.Manager, cmdReg *command.Registry) *Agent {
	return &Agent{
		cfg:      cfg,
		provider: provider,
		tools:    toolReg,
		session:  sess,
		manager:  mgr,
		cmdReg:   cmdReg,
	}
}

// InitSystem builds the system prompt from context files.
func (a *Agent) InitSystem() error {
	loader := projectctx.NewLoader()
	ctxContent, err := loader.Load()
	if err != nil {
		ctxContent = ""
	}
	a.system = projectctx.SystemPrompt(ctxContent)
	return nil
}

// System returns the current system prompt.
func (a *Agent) System() string {
	return a.system
}

// Run executes the agent loop for a single prompt.
// It sends the prompt + history to the LLM, processes tool calls, and returns the final response.
func (a *Agent) Run(ctx context.Context, prompt string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.provider == nil {
		return "", fmt.Errorf("no LLM provider configured: set an API key (ANTHROPIC_API_KEY, OPENAI_API_KEY, etc.)")
	}

	a.session.AddEntry(session.Entry{
		Type:    session.EntryUser,
		Role:    llm.RoleUser,
		Content: prompt,
	})

	maxTurns := 50
	for turn := 0; turn < maxTurns; turn++ {
		messages, err := a.session.ToMessages()
		if err != nil {
			return "", fmt.Errorf("build messages: %w", err)
		}

		req := &llm.ChatRequest{
			Model:     a.cfg.Model,
			Messages:  messages,
			Tools:     a.tools.Specs(),
			Thinking:  a.cfg.Thinking,
			MaxTokens: 8192,
			System:    a.system,
		}

		slog.Debug("agent turn", "turn", turn, "tools", len(req.Tools))

		// Send to LLM
		resp, err := a.provider.Chat(ctx, req)
		if err != nil {
			a.onError(err)
			return "", fmt.Errorf("chat: %w", err)
		}

		if len(resp.Choices) == 0 {
			return "", fmt.Errorf("no choices in response")
		}

		choice := resp.Choices[0]

		// Save assistant message
		assistantEntry := session.Entry{
			Type:    session.EntryAssistant,
			Role:    llm.RoleAssistant,
			Content: choice.Message.Content,
		}
		if len(choice.ToolCalls) > 0 {
			assistantEntry.ToolCalls = choice.ToolCalls
		}
		if resp.Usage.OutputTokens > 0 {
			assistantEntry.Metadata = map[string]any{
				"tokens": resp.Usage.OutputTokens,
			}
		}
		a.session.AddEntry(assistantEntry)

		if a.OnMessage != nil {
			a.OnMessage("assistant", choice.Message.Content)
		}
		if a.OnDone != nil {
			a.OnDone(resp.Usage)
		}

		// No tool calls → we're done
		if len(choice.ToolCalls) == 0 {
			return choice.Message.Content, nil
		}

		// Process tool calls
		for _, tc := range choice.ToolCalls {
			slog.Debug("tool call", "name", tc.Name, "id", tc.ID)

			if a.OnToolUse != nil {
				a.OnToolUse(tc.ID, tc.Name, tc.Input)
			}

			// Execute the tool
			result, err := a.tools.Execute(ctx, tc.Name, tc.Input)
			if err != nil {
				errMsg := fmt.Sprintf("Error: %v", err)
				a.session.AddEntry(session.Entry{
					Type:       session.EntryToolResult,
					Role:       llm.RoleTool,
					Content:    errMsg,
					ToolCallID: tc.ID,
					ToolName:   tc.Name,
				})
				if a.OnToolResult != nil {
					a.OnToolResult(tc.ID, nil, err)
				}
				continue
			}

			// Flatten result content to text
			resultText := ""
			for _, block := range result.Content {
				if block.Type == "text" {
					resultText += block.Text + "\n"
				}
			}

			a.session.AddEntry(session.Entry{
				Type:       session.EntryToolResult,
				Role:       llm.RoleTool,
				Content:    resultText,
				ToolCallID: tc.ID,
				ToolName:   tc.Name,
				Metadata:   result.Details,
			})

			if a.OnToolResult != nil {
				a.OnToolResult(tc.ID, result, nil)
			}
		}
	}

	return "", fmt.Errorf("agent reached max turns (%d)", maxTurns)
}

// RunStream executes the agent loop with streaming responses.
func (a *Agent) RunStream(ctx context.Context, prompt string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.provider == nil {
		return "", fmt.Errorf("no LLM provider configured: set an API key (ANTHROPIC_API_KEY, OPENAI_API_KEY, etc.)")
	}

	a.session.AddEntry(session.Entry{
		Type:    session.EntryUser,
		Role:    llm.RoleUser,
		Content: prompt,
	})

	maxTurns := 50
	consecutiveToolErrors := 0
streamLoop:
	for turn := 0; turn < maxTurns; turn++ {
		messages, err := a.session.ToMessages()
		if err != nil {
			return "", fmt.Errorf("build messages: %w", err)
		}

		req := &llm.ChatRequest{
			Model:     a.cfg.Model,
			Messages:  messages,
			Tools:     a.tools.Specs(),
			Thinking:  a.cfg.Thinking,
			MaxTokens: 8192,
			System:    a.system,
		}

		stream, err := a.provider.ChatStream(ctx, req)
		if err != nil {
			a.onError(err)
			return "", fmt.Errorf("chat stream: %w", err)
		}

		var assistantContent string
		var toolCalls []llm.ToolCall
		var finalUsage llm.Usage

		for event := range stream {
			if a.OnStream != nil {
				a.OnStream(event)
			}

			switch event.Type {
			case "text":
				assistantContent += event.Content
			case "tool_use":
				if event.ToolCall != nil {
					toolCalls = append(toolCalls, *event.ToolCall)
				}
			case "thinking":
				slog.Debug("thinking", "content", event.Content)
			case "done":
				if event.Usage != nil {
					finalUsage = *event.Usage
				}
			case "error":
				a.onError(fmt.Errorf("%s", event.Error))
				if turn > 0 {
					// Subsequent turn failed (e.g. tool result rejected by API)
					// Gracefully return content from previous turns
					slog.Debug("stream error on subsequent turn, returning partial content", "turn", turn, "error", event.Error)
					break streamLoop
				}
				return "", fmt.Errorf("stream error: %s", event.Error)
			}
		}

		// Save assistant message (including any tool calls)
		if assistantContent != "" || len(toolCalls) > 0 {
			assistantEntry := session.Entry{
				Type:    session.EntryAssistant,
				Role:    llm.RoleAssistant,
				Content: assistantContent,
			}
			if len(toolCalls) > 0 {
				assistantEntry.ToolCalls = toolCalls
			}
			a.session.AddEntry(assistantEntry)
		}

		if a.OnMessage != nil {
			a.OnMessage("assistant", assistantContent)
		}
		if a.OnDone != nil {
			a.OnDone(finalUsage)
		}

		if len(toolCalls) == 0 {
			return assistantContent, nil
		}

		// Check for consecutive tool errors — break out if model keeps failing
		allErrors := true
		for _, tc := range toolCalls {
			slog.Debug("tool call", "name", tc.Name, "id", tc.ID)

			result, err := a.tools.Execute(ctx, tc.Name, tc.Input)
			if err != nil {
				errMsg := fmt.Sprintf("Error: %v", err)
				a.session.AddEntry(session.Entry{
					Type:       session.EntryToolResult,
					Content:    errMsg,
					ToolCallID: tc.ID,
					ToolName:   tc.Name,
				})
				if a.OnToolResult != nil {
					a.OnToolResult(tc.ID, nil, err)
				}
				continue
			}
			allErrors = false

			resultText := ""
			for _, block := range result.Content {
				if block.Type == "text" {
					resultText += block.Text + "\n"
				}
			}

			a.session.AddEntry(session.Entry{
				Type:       session.EntryToolResult,
				Content:    resultText,
				ToolCallID: tc.ID,
				ToolName:   tc.Name,
				Metadata:   result.Details,
			})

			if a.OnToolResult != nil {
				a.OnToolResult(tc.ID, result, nil)
			}
		}

		if allErrors {
			consecutiveToolErrors++
			if consecutiveToolErrors >= 3 {
				slog.Debug("breaking out of tool loop — model keeps failing to call tools correctly", "consecutiveErrors", consecutiveToolErrors)
				if assistantContent != "" {
					return assistantContent, nil
				}
				return "", fmt.Errorf("model keeps failing to call tools correctly")
			}
		} else {
			consecutiveToolErrors = 0
		}
	}

	return "", fmt.Errorf("agent reached max turns (%d)", maxTurns)
}

// Session returns the agent's current session.
func (a *Agent) Session() *session.Session {
	return a.session
}

// Provider returns the LLM provider used by this agent.
func (a *Agent) Provider() llm.Provider {
	return a.provider
}

// Config returns the agent's configuration (allows runtime mutation of settings).
func (a *Agent) Config() *config.Config {
	return a.cfg
}

// SetProvider replaces the LLM provider at runtime (after /login).
func (a *Agent) SetProvider(p llm.Provider) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.provider = p
}

// SetModel updates the model in the agent's config. Takes effect immediately.
func (a *Agent) SetModel(model string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Model = model
	a.session.Model = model
}

// Providers returns current provider + any other configured providers with valid keys.
func (a *Agent) Providers() []llm.Provider {
	var providers []llm.Provider
	seen := map[string]bool{}
	// Include the current provider first
	if a.provider != nil {
		providers = append(providers, a.provider)
		seen[a.provider.Name()] = true
	}
	// If no config, we can't detect other providers
	if a.cfg == nil {
		return providers
	}
	// Add any other configured providers
	for _, p := range config.KnownProviders() {
		if seen[p.Name] {
			continue
		}
		apiKey := a.cfg.ResolveAPIKeyWithAuth(p.Name)
		if apiKey == "" && p.Name != "ollama" && p.Name != "github-copilot" {
			continue
		}
		if prov := a.createProviderFor(p.Name, apiKey); prov != nil {
			providers = append(providers, prov)
			seen[p.Name] = true
		}
	}
	return providers
}

// createProviderFor creates a provider instance for the given name and API key.
func (a *Agent) createProviderFor(name, apiKey string) llm.Provider {
	switch name {
	case "ollama":
		model := a.cfg.Model
		if model == "" || model == "claude-sonnet-4-20250514" || model == "gpt-4o-copilot" || model == "big-pickle" {
			model = "llama3.2"
		}
		return llm.NewOpenAIProvider(apiKey, "http://localhost:11434/v1", model, "ollama")
	case "github-copilot", "copilot":
		// Pass empty string so NewCopilotProvider reads auth.json or falls back to gh
		p, _ := llm.NewCopilotProvider("", a.cfg.Model)
		return p
	case "opencode", "opencode-zen":
		if apiKey == "" {
			return nil
		}
		return llm.NewOpenAIProvider(apiKey, "https://opencode.ai/zen/v1", a.cfg.Model, "opencode")
	default:
		return nil
	}
}

// Save persists the session to disk.
func (a *Agent) Save() error {
	return a.manager.Save(a.session)
}

// ResetSession creates a fresh session, keeping the same model and provider.
func (a *Agent) ResetSession() {
	old := a.session
	a.session = a.manager.Create(old.Model, old.Provider, "")
	a.InitSystem()
}

// ForkSession clones the current session into a new one (for /fork command).
func (a *Agent) ForkSession() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session == nil {
		return
	}
	a.session = a.session.Clone()
	a.InitSystem()
}

func (a *Agent) onError(err error) {
	if a.OnError != nil {
		a.OnError(err)
	}
}

// RefreshAuth reloads credentials from ~/.cog-cli/agent/auth.json and updates
// the active provider (token, model list, etc.). Returns a summary string.
func (a *Agent) RefreshAuth() string {
	a.mu.Lock()
	defer a.mu.Unlock()

	var summary strings.Builder
	hadAny := false

	// List all stored providers from the auth file
	stored, err := config.ListStoredProviders()
	if err != nil {
		return fmt.Sprintf("Error reading auth.json: %v", err)
	}
	if len(stored) == 0 {
		return "No stored credentials found in ~/.cog-cli/agent/auth.json."
	}

	summary.WriteString("Found credentials in auth.json:\n")

	for _, name := range stored {
		switch name {
		case "github-copilot":
			if refresh, access, expires, modelIDs, ok := config.LoadOAuthTokens("github-copilot"); ok {
				hadAny = true
				summary.WriteString(fmt.Sprintf("  github-copilot: OAuth token (expires=%d)", expires))
				if len(modelIDs) > 0 {
					summary.WriteString(fmt.Sprintf(", %d models available", len(modelIDs)))
					// Update the current provider if it's github-copilot
					if a.provider != nil && a.provider.Name() == "github-copilot" {
						if cp, ok := a.provider.(*llm.CopilotProvider); ok {
							cp.UpdateToken(access)
							models := make([]llm.ModelInfo, 0, len(modelIDs))
							for _, id := range modelIDs {
								models = append(models, llm.ModelInfo{
									ID:       id,
									Name:     id,
									Provider: "github-copilot",
								})
							}
							cp.SetModels(models)
							summary.WriteString(" — cached in active provider")
						}
					}
				}
				summary.WriteString("\n")

				// Use refreshed access token if gh auth token is stale
				_ = refresh
			}

		case "opencode":
			key, err := config.LoadAPIKey("opencode")
			if err == nil && key != "" {
				hadAny = true
				summary.WriteString(fmt.Sprintf("  opencode: API key found (%.20s...)\n", key))
				// Re-create the provider if opencode is active and needs updating
				if a.provider != nil && a.provider.Name() == "opencode" {
					// Provider already active with the key — nothing to do
				} else if a.cfg.Provider == "opencode" || a.cfg.Provider == "opencode-zen" {
					if prov := a.createProviderFor("opencode", key); prov != nil {
						a.provider = prov
						summary.WriteString("  → provider re-created\n")
					}
				}
			}

		case "ollama":
			hadAny = true
			summary.WriteString("  ollama: local (no credentials needed)\n")

		default:
			// Unknown provider type in auth file — just note it
			if key, err := config.LoadAPIKey(name); err == nil && key != "" {
				hadAny = true
				summary.WriteString(fmt.Sprintf("  %s: API key stored\n", name))
			}
		}
	}

	if !hadAny {
		// This shouldn't happen since we already checked len(stored) > 0
		return "No recognizable credentials found in auth.json."
	}

	return "✓ Refreshed from auth.json:\n" + summary.String()
}
