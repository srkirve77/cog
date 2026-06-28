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

// knownModels returns a list of known models for providers that may not
// support the /models API endpoint.
var knownModelLists = map[string][]ModelInfo{
	"opencode-zen": {
		{ID: "claude-sonnet-4", Name: "Claude Sonnet 4", Provider: "opencode-zen"},
		{ID: "gpt-4o", Name: "GPT-4o", Provider: "opencode-zen"},
		{ID: "gpt-4.1", Name: "GPT-4.1", Provider: "opencode-zen"},
		{ID: "deepseek-v4", Name: "DeepSeek V4", Provider: "opencode-zen"},
		{ID: "deepseek-v4-flash", Name: "DeepSeek V4 Flash", Provider: "opencode-zen"},
		{ID: "deepseek-v4-flash-free", Name: "DeepSeek V4 Flash Free", Provider: "opencode-zen"},
		{ID: "deepseek-r1", Name: "DeepSeek R1", Provider: "opencode-zen"},
		{ID: "o3-mini", Name: "o3 Mini", Provider: "opencode-zen"},
		{ID: "o4-mini", Name: "o4 Mini", Provider: "opencode-zen"},
		{ID: "llama-3.3-70b", Name: "Llama 3.3 70B", Provider: "opencode-zen"},
		{ID: "gemini-2.0-flash", Name: "Gemini 2.0 Flash", Provider: "opencode-zen"},
		{ID: "big-pickle", Name: "Big Pickle", Provider: "opencode-zen"},
	},
	"ollama": {
		{ID: "llama3.2", Name: "Llama 3.2", Provider: "ollama"},
		{ID: "llama3.2:1b", Name: "Llama 3.2 1B", Provider: "ollama"},
		{ID: "llama3.1", Name: "Llama 3.1", Provider: "ollama"},
		{ID: "llama3.1:8b", Name: "Llama 3.1 8B", Provider: "ollama"},
		{ID: "qwen2.5-coder:7b", Name: "Qwen 2.5 Coder 7B", Provider: "ollama"},
		{ID: "qwen2.5-coder:3b", Name: "Qwen 2.5 Coder 3B", Provider: "ollama"},
		{ID: "qwen2.5:7b", Name: "Qwen 2.5 7B", Provider: "ollama"},
		{ID: "mistral", Name: "Mistral", Provider: "ollama"},
		{ID: "codellama", Name: "CodeLlama", Provider: "ollama"},
		{ID: "deepseek-coder-v2", Name: "DeepSeek Coder V2", Provider: "ollama"},
		{ID: "deepseek-coder", Name: "DeepSeek Coder", Provider: "ollama"},
		{ID: "deepseek-r1:7b", Name: "DeepSeek R1 7B", Provider: "ollama"},
		{ID: "deepseek-r1:8b", Name: "DeepSeek R1 8B", Provider: "ollama"},
		{ID: "nomic-embed-text", Name: "Nomic Embed Text", Provider: "ollama"},
		{ID: "phi3:mini", Name: "Phi-3 Mini", Provider: "ollama"},
		{ID: "phi3:medium", Name: "Phi-3 Medium", Provider: "ollama"},
		{ID: "gemma2:2b", Name: "Gemma 2 2B", Provider: "ollama"},
		{ID: "gemma2:9b", Name: "Gemma 2 9B", Provider: "ollama"},
		{ID: "gemma3:1b", Name: "Gemma 3 1B", Provider: "ollama"},
		{ID: "llama3.2-vision:11b", Name: "Llama 3.2 Vision 11B", Provider: "ollama"},
		{ID: "mxbai-embed-large", Name: "MXBai Embed Large", Provider: "ollama"},
	},
}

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

func knownModels(provider string) []ModelInfo {
	return knownModelLists[provider]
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
		Model:       model,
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
