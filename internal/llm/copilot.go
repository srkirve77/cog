package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os/exec"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// CopilotProvider implements the Provider interface for GitHub Copilot.
// It uses the GitHub Copilot API which is OpenAI-compatible but requires
// authentication via `gh auth token` and custom headers.
type CopilotProvider struct {
	client  *openai.Client
	apiKey  string
	model   string
}

// copilotNoToolModels lists Copilot models that don't support function/tool calling.
var copilotNoToolModels = map[string]bool{
	"claude-sonnet-copilot": true,
	"gemini-copilot":       true,
}

// NewCopilotProvider creates a new GitHub Copilot provider.
// It auto-detects the API key from:
//   1. The provided apiKey parameter
//   2. The GITHUB_COPILOT_API_KEY env var
//   3. The `gh auth token` command output
func NewCopilotProvider(apiKey string, model string) (*CopilotProvider, error) {
	key := apiKey
	if key == "" {
		key = resolveCopilotKey()
	}
	if key == "" {
		return nil, fmt.Errorf("no GitHub Copilot token found: set GITHUB_COPILOT_API_KEY env var or run 'gh auth login'")
	}

	config := openai.DefaultConfig(key)
	config.BaseURL = "https://api.githubcopilot.com"
	config.HTTPClient = &http.Client{
		Timeout: 120 * time.Second,
		Transport: &copilotTransport{
			base: http.DefaultTransport,
		},
	}

	client := openai.NewClientWithConfig(config)
	return &CopilotProvider{
		client: client,
		apiKey: key,
		model:  model,
	}, nil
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

func (p *CopilotProvider) Name() string { return "copilot" }

func (p *CopilotProvider) Models(ctx context.Context) ([]ModelInfo, error) {
	// Fetch models from Copilot API
	models, err := p.client.ListModels(ctx)
	if err != nil {
		// Fallback to known models if API fails
		return []ModelInfo{
			{ID: "gpt-4o-copilot", Name: "GPT-4o (GitHub Copilot)", Provider: "copilot"},
			{ID: "claude-sonnet-copilot", Name: "Claude Sonnet (GitHub Copilot)", Provider: "copilot"},
			{ID: "gemini-copilot", Name: "Gemini (GitHub Copilot)", Provider: "copilot"},
		}, nil
	}
	result := make([]ModelInfo, 0, len(models.Models))
	for _, m := range models.Models {
		result = append(result, ModelInfo{
			ID:       m.ID,
			Name:     m.ID,
			Provider: "copilot",
		})
	}
	return result, nil
}

func (p *CopilotProvider) Chat(ctx context.Context, req *ChatRequest) (*CompletionResponse, error) {
	openAIReq := p.buildRequest(req, false)

	slog.Debug("copilot chat", "model", req.Model, "messages", len(req.Messages), "tools", len(req.Tools))

	resp, err := p.client.CreateChatCompletion(ctx, openAIReq)
	if err != nil {
		return nil, fmt.Errorf("copilot: %w", err)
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
			ch <- StreamEvent{Type: "error", Error: err.Error()}
			return
		}
		defer stream.Close()

		for {
			response, err := stream.Recv()
			if err != nil {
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
			}
		}
	}()

	return ch, nil
}

func (p *CopilotProvider) buildRequest(req *ChatRequest, stream bool) openai.ChatCompletionRequest {
	openAIReq := openai.ChatCompletionRequest{
		Model:       req.Model,
		MaxTokens:   req.MaxTokens,
		Temperature: float32(req.Temperature),
		Stream:      stream,
	}

	if req.Model == "" {
		openAIReq.Model = p.model
	}
	if openAIReq.Model == "" {
		openAIReq.Model = "gpt-4o-copilot"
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
					// Validate that arguments are valid JSON
					if args != "" && !json.Valid(tc.Input) {
						// Not valid JSON — wrap in an object or skip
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

	// Strip tools for models that don't support function calling
	model := openAIReq.Model
	noTool := copilotNoToolModels[strings.ToLower(model)]
	if !noTool && len(req.Tools) > 0 {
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
