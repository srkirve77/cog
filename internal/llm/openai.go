package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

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

// knownModels returns a list of known models for providers that may not
// support the /models API endpoint.
func knownModels(provider string) []ModelInfo {
	switch provider {
	case "opencode-zen":
		return []ModelInfo{
			{ID: "claude-sonnet-4", Name: "Claude Sonnet 4", Provider: "opencode-zen"},
			{ID: "gpt-4o", Name: "GPT-4o", Provider: "opencode-zen"},
			{ID: "gpt-4.1", Name: "GPT-4.1", Provider: "opencode-zen"},
			{ID: "deepseek-v4", Name: "DeepSeek V4", Provider: "opencode-zen"},
			{ID: "deepseek-r1", Name: "DeepSeek R1", Provider: "opencode-zen"},
			{ID: "o3-mini", Name: "o3 Mini", Provider: "opencode-zen"},
			{ID: "o4-mini", Name: "o4 Mini", Provider: "opencode-zen"},
			{ID: "llama-3.3-70b", Name: "Llama 3.3 70B", Provider: "opencode-zen"},
			{ID: "gemini-2.0-flash", Name: "Gemini 2.0 Flash", Provider: "opencode-zen"},
		}
	case "openrouter":
		return []ModelInfo{
			{ID: "openrouter/auto", Name: "OpenRouter Auto", Provider: "openrouter"},
		}
	case "ollama":
		return []ModelInfo{
			{ID: "llama3.2", Name: "Llama 3.2", Provider: "ollama"},
			{ID: "llama3.1", Name: "Llama 3.1", Provider: "ollama"},
			{ID: "mistral", Name: "Mistral", Provider: "ollama"},
			{ID: "codellama", Name: "CodeLlama", Provider: "ollama"},
		}
	case "xai":
		return []ModelInfo{
			{ID: "grok-2", Name: "Grok 2", Provider: "xai"},
			{ID: "grok-3", Name: "Grok 3", Provider: "xai"},
		}
	case "groq":
		return []ModelInfo{
			{ID: "llama-3.3-70b-versatile", Name: "Llama 3.3 70B", Provider: "groq"},
			{ID: "deepseek-r1-distill-llama-70b", Name: "DeepSeek R1 Llama 70B", Provider: "groq"},
		}
	default:
		return nil
	}
}

func (p *OpenAIProvider) Models(ctx context.Context) ([]ModelInfo, error) {
	models, err := p.client.ListModels(ctx)
	if err != nil {
		// Fallback to known models if the API doesn't support listing
		if known := knownModels(p.name); known != nil {
			return known, nil
		}
		return nil, fmt.Errorf("list models: %w", err)
	}
	if len(models.Models) == 0 {
		if known := knownModels(p.name); known != nil {
			return known, nil
		}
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

	slog.Debug("openai chat", "model", req.Model, "messages", len(req.Messages), "tools", len(req.Tools))

	resp, err := p.client.CreateChatCompletion(ctx, openAIReq)
	if err != nil {
		return nil, fmt.Errorf("openai: %w", err)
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

func (p *OpenAIProvider) buildRequest(req *ChatRequest, stream bool) openai.ChatCompletionRequest {
	openAIReq := openai.ChatCompletionRequest{
		Model:       req.Model,
		MaxTokens:   req.MaxTokens,
		Temperature: float32(req.Temperature),
		Stream:      stream,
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
			openAIReq.Messages = append(openAIReq.Messages, openai.ChatCompletionMessage{
				Role:    openai.ChatMessageRoleAssistant,
				Content: msg.Content,
			})
		case RoleTool:
			openAIReq.Messages = append(openAIReq.Messages, openai.ChatCompletionMessage{
				Role:       openai.ChatMessageRoleTool,
				Content:    msg.Content,
				ToolCallID: msg.ToolID,
			})
		}
	}

	// Convert tools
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
			inputJSON, _ := json.Marshal(tc.Function.Arguments)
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
