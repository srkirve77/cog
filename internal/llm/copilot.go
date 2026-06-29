package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/shubhamkirve/cog/internal/config"
)

// CopilotProvider implements the Provider interface for GitHub Copilot.
// It uses the GitHub Copilot API which is OpenAI-compatible but requires
// authentication via `gh auth token` and custom headers.
type CopilotProvider struct {
	client       *openai.Client
	apiKey       string
	model        string
	modelsCache  []ModelInfo // cached model list; nil = fetch from API on demand
}

// SetModels caches a model list from auth.json so Models() returns these instead of calling the API.
func (p *CopilotProvider) SetModels(models []ModelInfo) {
	p.modelsCache = models
}

// UpdateToken recreates the provider's HTTP client with a new access token.
func (p *CopilotProvider) UpdateToken(apiKey string) {
	if apiKey == "" || apiKey == p.apiKey {
		return
	}
	p.apiKey = apiKey
	openAICfg := openai.DefaultConfig(apiKey)
	openAICfg.BaseURL = "https://api.githubcopilot.com"
	openAICfg.HTTPClient = &http.Client{
		Timeout: 120 * time.Second,
		Transport: &copilotTransport{
			base: http.DefaultTransport,
		},
	}
	p.client = openai.NewClientWithConfig(openAICfg)
}

// NewCopilotProvider creates a new GitHub Copilot provider.
// It auto-detects the API key from:
//  1. The OAuth access token stored in ~/.cog-cli/agent/auth.json (github-copilot)
//  2. The provided apiKey parameter
//  3. The GITHUB_COPILOT_API_KEY env var
//  4. The `gh auth token` command output
func NewCopilotProvider(apiKey string, model string) (*CopilotProvider, error) {
	key := apiKey

	// 1. Try auth.json OAuth tokens first
	if key == "" {
		if _, access, _, _, ok := config.LoadOAuthTokens("github-copilot"); ok && access != "" {
			key = access
		}
	}

	// 2. Fall back to gh auth token
	if key == "" {
		key = resolveCopilotKey()
	}
	if key == "" {
		return nil, fmt.Errorf("no GitHub Copilot token found: set GITHUB_COPILOT_API_KEY env var or run 'gh auth login'")
	}

	openAICfg := openai.DefaultConfig(key)
	openAICfg.BaseURL = "https://api.githubcopilot.com"
	openAICfg.HTTPClient = &http.Client{
		Timeout: 120 * time.Second,
		Transport: &copilotTransport{
			base: http.DefaultTransport,
		},
	}

	client := openai.NewClientWithConfig(openAICfg)
	p := &CopilotProvider{
		client: client,
		apiKey: key,
		model:  model,
	}

	// Pre-cache models from auth.json if available
	if _, _, _, modelIDs, ok := config.LoadOAuthTokens("github-copilot"); ok && len(modelIDs) > 0 {
		models := make([]ModelInfo, 0, len(modelIDs))
		for _, id := range modelIDs {
			models = append(models, ModelInfo{
				ID:       id,
				Name:     id,
				Provider: "github-copilot",
			})
		}
		p.SetModels(models)
	}

	return p, nil
}

// copilotTransport adds the required GitHub Copilot headers to every request.
type copilotTransport struct {
	base http.RoundTripper
}

func (t *copilotTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("Copilot-Integration-Id", "cog")
	req.Header.Set("User-Agent", "github.com/shubhamkirve/cog")
	req.Header.Set("Editor-Version", "cog/0.1.0")
	req.Header.Set("OpenAI-Organization", "github-copilot")
	return t.base.RoundTrip(req)
}

// resolveCopilotKey tries to get a GitHub Copilot token via `gh auth token`.
func resolveCopilotKey() string {
	// First try env var
	if key := envOrEmpty("GITHUB_COPILOT_API_KEY"); key != "" {
		return key
	}

	// Try `gh auth token`
	cmd := exec.Command("gh", "auth", "token")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		slog.Debug("gh auth token failed", "err", err, "stderr", stderr.String())
		return ""
	}

	token := strings.TrimSpace(stdout.String())
	if token == "" {
		return ""
	}

	// Verify the token works by making a lightweight request
	// (just return it — the first API call will fail if invalid)
	return token
}

func envOrEmpty(key string) string {
	val, _ := exec.Command("sh", "-c", "echo ${"+key+":-}").Output()
	return strings.TrimSpace(string(val))
}

func (p *CopilotProvider) Name() string { return "github-copilot" }

func (p *CopilotProvider) Models(ctx context.Context) ([]ModelInfo, error) {
	// Return cached models if available (set via /refresh or SetModels)
	if p.modelsCache != nil {
		return p.modelsCache, nil
	}

	// The Copilot API may serve models at different paths depending on the deployment.
	// Try multiple common paths: /models, /v1/models.
	baseURL := "https://api.githubcopilot.com"
	paths := []string{
		baseURL + "/models",
		baseURL + "/v1/models",
	}
	var lastErr error
	for _, url := range paths {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
		req.Header.Set("Content-Type", "application/json")
		// Also send Copilot-specific headers so the API recognizes us
		req.Header.Set("Copilot-Integration-Id", "cog")
		req.Header.Set("User-Agent", "github.com/shubhamkirve/cog")
		req.Header.Set("Editor-Version", "cog/0.1.0")

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("%s returned status %d", url, resp.StatusCode)
			continue
		}

		var result struct {
			Data []struct {
				ID      string `json:"id"`
				Object  string `json:"object"`
				Created int64  `json:"created"`
				OwnedBy string `json:"owned_by"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			lastErr = fmt.Errorf("decode models from %s: %w", url, err)
			continue
		}

		models := make([]ModelInfo, 0, len(result.Data))
		for _, m := range result.Data {
			models = append(models, ModelInfo{
				ID:       m.ID,
				Name:     m.ID,
				Provider: "github-copilot",
			})
		}
		return models, nil
	}
	slog.Debug("copilot: all model endpoints failed", "err", lastErr)
	return nil, fmt.Errorf("list models: %w", lastErr)
}

func (p *CopilotProvider) Chat(ctx context.Context, req *ChatRequest) (*CompletionResponse, error) {
	openAIReq := p.buildRequest(req, false)

	slog.Debug("copilot chat", "model", req.Model, "messages", len(req.Messages), "tools", len(req.Tools))

	resp, err := p.client.CreateChatCompletion(ctx, openAIReq)
	if err != nil {
		// Some Copilot models reject the tools field. Retry without tools.
		if len(openAIReq.Tools) > 0 {
			slog.Debug("copilot chat: retrying without tools", "err", err)
			openAIReq.Tools = nil
			resp, err = p.client.CreateChatCompletion(ctx, openAIReq)
		}
		if err != nil {
			return nil, fmt.Errorf("copilot: %w", err)
		}
	}

	return p.convertResponse(&resp), nil
}

func (p *CopilotProvider) ChatStream(ctx context.Context, req *ChatRequest) (<-chan StreamEvent, error) {
	openAIReq := p.buildRequest(req, true)
	ch := make(chan StreamEvent, 100)

	go func() {
		defer close(ch)

		stream, err := p.client.CreateChatCompletionStream(ctx, openAIReq)
		if err != nil {
			// Some Copilot-proxied models (Claude, Gemini, etc.) reject the tools
			// field entirely. Retry once without tools so they can still answer.
			if len(openAIReq.Tools) > 0 {
				slog.Debug("copilot: retrying without tools", "err", err)
				openAIReq.Tools = nil
				stream, err = p.client.CreateChatCompletionStream(ctx, openAIReq)
			}
			if err != nil {
				ch <- StreamEvent{Type: "error", Error: err.Error()}
				return
			}
		}
		defer stream.Close()

		for {
			response, err := stream.Recv()
			if errors.Is(err, io.EOF) {
				// Normal end of stream — send done event
				ch <- StreamEvent{Type: "done"}
				break
			}
			if err != nil {
				// Send a proper error event instead of silently dropping it
				ch <- StreamEvent{Type: "error", Error: fmt.Sprintf("copilot stream: %v", err)}
				break
			}

			if len(response.Choices) == 0 {
				continue
			}

			choice := response.Choices[0]

			if choice.Delta.Content != "" {
				ch <- StreamEvent{Type: "text", Content: choice.Delta.Content}
			}

			if len(choice.Delta.ToolCalls) > 0 {
				for _, tc := range choice.Delta.ToolCalls {
					if tc.Function.Name != "" {
						input := json.RawMessage(tc.Function.Arguments)
						ch <- StreamEvent{
							Type: "tool_use",
							ToolCall: &ToolCall{
								ID:    tc.ID,
								Name:  tc.Function.Name,
								Input: input,
							},
						}
					}
				}
			}

			if choice.FinishReason != "" {
				ch <- StreamEvent{
					Type: "done",
					Usage: &Usage{
						InputTokens:  response.Usage.PromptTokens,
						OutputTokens: response.Usage.CompletionTokens,
					},
				}
				break
			}
		}
	}()

	return ch, nil
}

// copilotModelAliases maps model ID variants to their canonical chat-API names.
// The Copilot chat API often expects the plain model name without "-copilot" suffix.
var copilotModelAliases = map[string]string{
	"gpt-4o-copilot":       "gpt-4o",
	"claude-sonnet-copilot": "claude-3.5-sonnet",
	"gemini-copilot":       "gemini-2.0-flash-001",
}

func (p *CopilotProvider) buildRequest(req *ChatRequest, stream bool) openai.ChatCompletionRequest {
	openAIReq := openai.ChatCompletionRequest{
		Model:           req.Model,
		MaxTokens:       req.MaxTokens,
		Temperature:     float32(req.Temperature),
		Stream:          stream,
		ReasoningEffort: mapThinkingToReasoningEffort(req.Thinking),
	}

	if req.Model == "" {
		openAIReq.Model = p.model
	}
	if openAIReq.Model == "" {
		openAIReq.Model = "gpt-4o"
	}

	// Map model aliases to canonical IDs the Copilot API understands
	if canonical, ok := copilotModelAliases[openAIReq.Model]; ok {
		slog.Debug("copilot: mapping model", "from", openAIReq.Model, "to", canonical)
		openAIReq.Model = canonical
	}

	for _, msg := range req.Messages {
		switch msg.Role {
		case RoleSystem:
			openAIReq.Messages = append(openAIReq.Messages, openai.ChatCompletionMessage{
				Role:    openai.ChatMessageRoleSystem,
				Content: msg.Content,
			})
		case RoleUser:
			openAIReq.Messages = append(openAIReq.Messages, openai.ChatCompletionMessage{
				Role:    openai.ChatMessageRoleUser,
				Content: msg.Content,
			})
		case RoleAssistant:
			m := openai.ChatCompletionMessage{
				Role:    openai.ChatMessageRoleAssistant,
				Content: msg.Content,
			}
			if len(msg.ToolUse) > 0 {
				tools := make([]openai.ToolCall, 0, len(msg.ToolUse))
				for _, tc := range msg.ToolUse {
					args := string(tc.Input)
					// Validate that arguments are valid JSON; fall back to {} for empty/invalid
					if args == "" || !json.Valid(tc.Input) {
						args = "{}"
					}
					tools = append(tools, openai.ToolCall{
						ID:   tc.ID,
						Type: "function",
						Function: openai.FunctionCall{
							Name:      tc.Name,
							Arguments: args,
						},
					})
				}
				m.ToolCalls = tools
			}
			openAIReq.Messages = append(openAIReq.Messages, m)
		case RoleTool:
			openAIReq.Messages = append(openAIReq.Messages, openai.ChatCompletionMessage{
				Role:       openai.ChatMessageRoleTool,
				Content:    msg.Content,
				ToolCallID: msg.ToolID,
			})
		}
	}

	if len(req.Tools) > 0 {
		tools := make([]openai.Tool, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, openai.Tool{
				Type: openai.ToolTypeFunction,
				Function: &openai.FunctionDefinition{
					Name:        t.Name,
					Description: t.Description,
					Parameters:  t.InputSchema,
				},
			})
		}
		openAIReq.Tools = tools
	}

	return openAIReq
}

func (p *CopilotProvider) convertResponse(resp *openai.ChatCompletionResponse) *CompletionResponse {
	response := &CompletionResponse{
		Usage: Usage{
			InputTokens:  resp.Usage.PromptTokens,
			OutputTokens: resp.Usage.CompletionTokens,
		},
	}

	for _, choice := range resp.Choices {
		c := CompletionChoice{
			StopReason: string(choice.FinishReason),
		}

		c.Message = Message{
			Role:    RoleAssistant,
			Content: choice.Message.Content,
		}

		for _, tc := range choice.Message.ToolCalls {
			// tc.Function.Arguments is already a JSON string — use raw bytes
			inputJSON := json.RawMessage(tc.Function.Arguments)
			c.ToolCalls = append(c.ToolCalls, ToolCall{
				ID:    tc.ID,
				Name:  tc.Function.Name,
				Input: inputJSON,
			})
		}

		response.Choices = append(response.Choices, c)
	}

	return response
}
