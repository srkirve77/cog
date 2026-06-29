package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	openai "github.com/sashabaranov/go-openai"
)

// OpenAIProvider implements the Provider interface for OpenAI-compatible APIs.
// This also works as a base for any OpenAI-compatible provider (xAI, Groq, OpenRouter, Ollama, etc.)
type OpenAIProvider struct {
	client  *openai.Client
	apiKey  string
	baseURL string
	model   string
	name    string
}

// NewOpenAIProvider creates a new OpenAI provider.
// name is the provider name (e.g. "xai", "groq", "opencode-zen").
func NewOpenAIProvider(apiKey string, baseURL string, model string, name ...string) *OpenAIProvider {
	config := openai.DefaultConfig(apiKey)
	if baseURL != "" {
		config.BaseURL = baseURL
	}
	client := openai.NewClientWithConfig(config)
	providerName := "openai"
	if len(name) > 0 && name[0] != "" {
		providerName = name[0]
	}
	return &OpenAIProvider{
		client:  client,
		apiKey:  apiKey,
		baseURL: baseURL,
		model:   model,
		name:    providerName,
	}
}

func (p *OpenAIProvider) Name() string { return p.name }

// noToolModels lists models that do not support function/tool calling.
// Tools are stripped from requests to these models regardless of provider.
var noToolModels = map[string]bool{
	// Ollama small/local models
	"gemma3:1b":            true,
	"gemma2:2b":            true,
	"gemma2:9b":            true,
	"phi3:mini":            true,
	"phi3:medium":          true,
	"llama3.2:1b":          true,
	"llama3.2-vision:11b":  true,
	"nomic-embed-text":     true,
	"mxbai-embed-large":    true,
	"codellama":            true,
	"mistral":              true,
	"deepseek-coder":       true,
	// OpenCode Zen free/fast models without function calling
	"deepseek-v4-flash-free": true,
	"deepseek-v4-flash":      true,
}

func (p *OpenAIProvider) Models(ctx context.Context) ([]ModelInfo, error) {
	models, err := p.client.ListModels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	result := make([]ModelInfo, 0, len(models.Models))
	for _, m := range models.Models {
		result = append(result, ModelInfo{
			ID:       m.ID,
			Provider: p.name,
			Name:     m.ID,
		})
	}
	return result, nil
}

func (p *OpenAIProvider) Chat(ctx context.Context, req *ChatRequest) (*CompletionResponse, error) {
	openAIReq := p.buildRequest(req, false)

	slog.Debug(p.name+" chat", "model", openAIReq.Model, "messages", len(req.Messages), "tools", len(req.Tools))

	resp, err := p.client.CreateChatCompletion(ctx, openAIReq)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}

	return p.convertResponse(&resp), nil
}

func (p *OpenAIProvider) ChatStream(ctx context.Context, req *ChatRequest) (<-chan StreamEvent, error) {
	openAIReq := p.buildRequest(req, true)
	ch := make(chan StreamEvent, 100)

	go func() {
		defer close(ch)

		stream, err := p.client.CreateChatCompletionStream(ctx, openAIReq)
		if err != nil {
			ch <- StreamEvent{Type: "error", Error: fmt.Sprintf("%s: %v", p.name, err)}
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

func (p *OpenAIProvider) buildRequest(req *ChatRequest, stream bool) openai.ChatCompletionRequest {
	model := req.Model
	if model == "" {
		model = p.model
	}
	slog.Info(p.name+" sending chat", "model", model, "messages", len(req.Messages), "tools", len(req.Tools), "baseURL", p.baseURL)

	openAIReq := openai.ChatCompletionRequest{
		Model:           model,
		MaxTokens:       req.MaxTokens,
		Temperature:     float32(req.Temperature),
		Stream:          stream,
		ReasoningEffort: mapThinkingToReasoningEffort(req.Thinking),
	}

	// Convert messages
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

	// Prepend system prompt if provided and no existing system message
	if req.System != "" {
		hasSystem := false
		for _, m := range openAIReq.Messages {
			if m.Role == openai.ChatMessageRoleSystem {
				hasSystem = true
				break
			}
		}
		if !hasSystem {
			openAIReq.Messages = append([]openai.ChatCompletionMessage{
				{Role: openai.ChatMessageRoleSystem, Content: req.System},
			}, openAIReq.Messages...)
		}
	}

	// Convert tools — skip for models that don't support function calling
	noTool := noToolModels[strings.ToLower(model)]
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

// mapThinkingToReasoningEffort maps our thinking mode values ("off", "low", "medium", "high")
// to OpenAI's reasoning_effort. Returns empty for "off" so the field is omitted from JSON.
func mapThinkingToReasoningEffort(thinking string) string {
	switch thinking {
	case "low", "medium", "high":
		return thinking
	default:
		return "" // "off" or empty → omit from request
	}
}

func (p *OpenAIProvider) convertResponse(resp *openai.ChatCompletionResponse) *CompletionResponse {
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
