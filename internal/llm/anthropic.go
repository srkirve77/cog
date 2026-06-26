package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// AnthropicProvider implements the Provider interface for Anthropic's API.
type AnthropicProvider struct {
	client        *anthropic.Client
	apiKey        string
	model         string
	thinkingLevel string
}

// NewAnthropicProvider creates a new Anthropic provider.
func NewAnthropicProvider(apiKey string, model string, thinkingLevel string) *AnthropicProvider {
	client := anthropic.NewClient(
		option.WithAPIKey(apiKey),
	)
	return &AnthropicProvider{
		client:        &client,
		apiKey:        apiKey,
		model:         model,
		thinkingLevel: thinkingLevel,
	}
}

func (p *AnthropicProvider) Name() string { return "anthropic" }

func (p *AnthropicProvider) Models(ctx context.Context) ([]ModelInfo, error) {
	page, err := p.client.Models.List(ctx, anthropic.ModelListParams{})
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	models := make([]ModelInfo, 0, len(page.Data))
	for _, m := range page.Data {
		models = append(models, ModelInfo{
			ID:       m.ID,
			Name:     m.DisplayName,
			Provider: "anthropic",
		})
	}
	return models, nil
}

func (p *AnthropicProvider) Chat(ctx context.Context, req *ChatRequest) (*CompletionResponse, error) {
	return p.chat(ctx, req)
}

func (p *AnthropicProvider) ChatStream(ctx context.Context, req *ChatRequest) (<-chan StreamEvent, error) {
	ch := make(chan StreamEvent, 100)
	go func() {
		defer close(ch)
		resp, err := p.chat(ctx, req)
		if err != nil {
			ch <- StreamEvent{Type: "error", Error: err.Error()}
			return
		}
		for _, c := range resp.Choices {
			if c.Thinking != "" {
				ch <- StreamEvent{Type: "thinking", Content: c.Thinking}
			}
			if c.Message.Content != "" {
				ch <- StreamEvent{Type: "text", Content: c.Message.Content}
			}
			for _, tc := range c.ToolCalls {
				tcCopy := tc
				ch <- StreamEvent{Type: "tool_use", ToolCall: &tcCopy}
			}
			usageCopy := resp.Usage
			ch <- StreamEvent{Type: "done", Usage: &usageCopy}
		}
	}()
	return ch, nil
}

func (p *AnthropicProvider) chat(ctx context.Context, req *ChatRequest) (*CompletionResponse, error) {
	// Convert messages
	anthropicMessages := make([]anthropic.MessageParam, 0, len(req.Messages))
	for _, msg := range req.Messages {
		switch msg.Role {
		case RoleUser:
			anthropicMessages = append(anthropicMessages, anthropic.NewUserMessage(
				anthropic.NewTextBlock(msg.Content),
			))
		case RoleAssistant:
			var blocks []anthropic.ContentBlockParamUnion
			if msg.Content != "" {
				blocks = append(blocks, anthropic.NewTextBlock(msg.Content))
			}
			for _, tc := range msg.ToolUse {
				blocks = append(blocks, anthropic.NewToolUseBlock(tc.ID, string(tc.Input), tc.Name))
			}
			if len(blocks) == 0 {
				blocks = append(blocks, anthropic.NewTextBlock(""))
			}
			anthropicMessages = append(anthropicMessages, anthropic.MessageParam{
				Role:    anthropic.MessageParamRoleAssistant,
				Content: blocks,
			})
		case RoleTool:
			anthropicMessages = append(anthropicMessages, anthropic.MessageParam{
				Role: anthropic.MessageParamRoleUser,
				Content: []anthropic.ContentBlockParamUnion{
					anthropic.NewToolResultBlock(msg.ToolID, msg.Content, false),
				},
			})
		}
	}

	// Convert tools — wrap each in ToolUnionParam
	anthropicTools := make([]anthropic.ToolUnionParam, 0, len(req.Tools))
	for _, t := range req.Tools {
		schema := anthropic.ToolInputSchemaParam{}
		if t.InputSchema != nil {
			data, _ := json.Marshal(t.InputSchema)
			var raw map[string]any
			json.Unmarshal(data, &raw)

			if props, ok := raw["properties"]; ok {
				schema.Properties = props
			}
			if req, ok := raw["required"]; ok {
				if reqArr, ok := req.([]any); ok {
					schema.Required = make([]string, len(reqArr))
					for i, r := range reqArr {
						schema.Required[i], _ = r.(string)
					}
				}
			}
		}

		toolParam := anthropic.ToolParam{
			Name:        t.Name,
			Description: anthropic.String(t.Description),
			InputSchema: schema,
		}
		anthropicTools = append(anthropicTools, anthropic.ToolUnionParam{
			OfTool: &toolParam,
		})

		// for type constant
		_ = anthropic.ToolTypeCustom
	}

	// Build params
	params := anthropic.MessageNewParams{
		Model:     req.Model,
		MaxTokens: int64(req.MaxTokens),
		Messages:  anthropicMessages,
		Tools:     anthropicTools,
	}

	if req.MaxTokens == 0 {
		params.MaxTokens = 8192
	}

	if req.Temperature != 0 {
		params.Temperature = anthropic.Float(req.Temperature)
	}

	if req.System != "" {
		params.System = []anthropic.TextBlockParam{
			{Text: req.System},
		}
	}

	if req.Thinking != "" && req.Thinking != "off" {
		budget := thinkingBudget(req.Thinking)
		params.Thinking = anthropic.ThinkingConfigParamOfEnabled(int64(budget))
	}

	slog.Debug("anthropic chat", "model", req.Model, "messages", len(anthropicMessages), "tools", len(anthropicTools))

	message, err := p.client.Messages.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("anthropic: %w", err)
	}

	// Convert response
	response := &CompletionResponse{
		Usage: Usage{
			InputTokens:  int(message.Usage.InputTokens),
			OutputTokens: int(message.Usage.OutputTokens),
			CacheRead:    int(message.Usage.CacheReadInputTokens),
			CacheWrite:   int(message.Usage.CacheCreationInputTokens),
		},
	}

	choice := CompletionChoice{
		StopReason: string(message.StopReason),
	}

	var textContent string
	for _, block := range message.Content {
		variant := block.AsAny()
		switch v := variant.(type) {
		case anthropic.TextBlock:
			textContent += v.Text
		case anthropic.ToolUseBlock:
			inputJSON, _ := json.Marshal(v.Input)
			choice.ToolCalls = append(choice.ToolCalls, ToolCall{
				ID:    v.ID,
				Name:  v.Name,
				Input: inputJSON,
			})
		case anthropic.ThinkingBlock:
			choice.Thinking = v.Thinking
		}
	}

	choice.Message = Message{
		Role:    RoleAssistant,
		Content: textContent,
	}
	response.Choices = []CompletionChoice{choice}

	return response, nil
}

// thinkingBudget maps thinking levels to token budgets.
func thinkingBudget(level string) int {
	switch level {
	case "low":
		return 2048
	case "medium":
		return 8192
	case "high":
		return 16384
	default:
		return 4096
	}
}
