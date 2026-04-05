// Package llm provides LLM adapter implementations for the multi-agent framework.
package llm

import (
	"context"
	"encoding/json"
	"os"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	openmultiagent "open-multi-agent"
)

// AnthropicAdapter implements LLMAdapter backed by the Anthropic Claude API.
type AnthropicAdapter struct {
	client *anthropic.Client
}

// NewAnthropicAdapter creates an AnthropicAdapter.
// apiKey falls back to ANTHROPIC_API_KEY env var when empty.
func NewAnthropicAdapter(apiKey, baseURL string) *AnthropicAdapter {
	if apiKey == "" {
		apiKey = os.Getenv("ANTHROPIC_API_KEY")
	}
	opts := []option.RequestOption{option.WithAPIKey(apiKey)}
	if baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	client := anthropic.NewClient(opts...)
	return &AnthropicAdapter{client: client}
}

func (a *AnthropicAdapter) AdapterName() string { return "anthropic" }

// Chat sends a synchronous chat request and returns the complete LLMResponse.
func (a *AnthropicAdapter) Chat(messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) (*openmultiagent.LLMResponse, error) {
	params := a.buildParams(messages, options)
	resp, err := a.client.Messages.New(context.Background(), params)
	if err != nil {
		return nil, err
	}
	return a.fromAnthropicMessage(resp), nil
}

// Stream sends a streaming chat request and returns a channel of StreamEvents.
func (a *AnthropicAdapter) Stream(messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) <-chan openmultiagent.StreamEvent {
	ch := make(chan openmultiagent.StreamEvent, 32)
	go func() {
		defer close(ch)
		a.doStream(ch, messages, options)
	}()
	return ch
}

func (a *AnthropicAdapter) doStream(ch chan<- openmultiagent.StreamEvent, messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) {
	params := a.buildParams(messages, options)
	stream := a.client.Messages.NewStreaming(context.Background(), params)

	var accumulated anthropic.Message
	type toolBuf struct {
		id   string
		name string
		buf  string
	}
	toolInputBuffers := make(map[int64]*toolBuf)

	for stream.Next() {
		event := stream.Current()
		accumulated.Accumulate(event) //nolint:errcheck

		switch e := event.AsUnion().(type) {
		case anthropic.ContentBlockStartEvent:
			if e.ContentBlock.Type == anthropic.ContentBlockStartEventContentBlockTypeToolUse {
				toolInputBuffers[e.Index] = &toolBuf{
					id:   e.ContentBlock.ID,
					name: e.ContentBlock.Name,
				}
			}
		case anthropic.ContentBlockDeltaEvent:
			switch delta := e.Delta.AsUnion().(type) {
			case anthropic.TextDelta:
				ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventText, Data: delta.Text}
			case anthropic.InputJSONDelta:
				if buf, ok := toolInputBuffers[e.Index]; ok {
					buf.buf += delta.PartialJSON
				}
			}
		case anthropic.ContentBlockStopEvent:
			if buf, ok := toolInputBuffers[e.Index]; ok {
				var parsedInput map[string]any
				if err := json.Unmarshal([]byte(buf.buf), &parsedInput); err != nil {
					parsedInput = make(map[string]any)
				}
				ch <- openmultiagent.StreamEvent{
					Type: openmultiagent.StreamEventToolUse,
					Data: openmultiagent.ToolUseBlock{Type: "tool_use", ID: buf.id, Name: buf.name, Input: parsedInput},
				}
				delete(toolInputBuffers, e.Index)
			}
		}
	}

	if err := stream.Err(); err != nil {
		ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventError, Data: err}
		return
	}

	ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventDone, Data: a.fromAnthropicMessage(&accumulated)}
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func (a *AnthropicAdapter) buildParams(messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) anthropic.MessageNewParams {
	maxTokens := int64(4096)
	if options.MaxTokens > 0 {
		maxTokens = int64(options.MaxTokens)
	}

	params := anthropic.MessageNewParams{
		Model:     anthropic.F(anthropic.Model(options.Model)),
		MaxTokens: anthropic.F(maxTokens),
		Messages:  anthropic.F(toAnthropicMessages(messages)),
	}
	if options.SystemPrompt != "" {
		params.System = anthropic.F([]anthropic.TextBlockParam{
			anthropic.NewTextBlock(options.SystemPrompt),
		})
	}
	if len(options.Tools) > 0 {
		params.Tools = anthropic.F(toAnthropicTools(options.Tools))
	}
	if options.Temperature != nil {
		params.Temperature = anthropic.F(*options.Temperature)
	}
	return params
}

func toAnthropicMessages(messages []openmultiagent.LLMMessage) []anthropic.MessageParam {
	result := make([]anthropic.MessageParam, 0, len(messages))
	for _, msg := range messages {
		var parts []anthropic.ContentBlockParamUnion
		for _, block := range msg.Content {
			switch block.Type {
			case openmultiagent.ContentBlockText:
				parts = append(parts, anthropic.NewTextBlock(block.Text.Text))
			case openmultiagent.ContentBlockToolUse:
				tu := block.ToolUse
				parts = append(parts, anthropic.NewToolUseBlockParam(tu.ID, tu.Name, tu.Input))
			case openmultiagent.ContentBlockToolResult:
				tr := block.ToolResult
				parts = append(parts, anthropic.NewToolResultBlock(tr.ToolUseID, tr.Content, tr.IsError))
			case openmultiagent.ContentBlockImage:
				img := block.Image
				parts = append(parts, anthropic.NewImageBlockBase64(img.Source.MediaType, img.Source.Data))
			}
		}
		if msg.Role == "assistant" {
			result = append(result, anthropic.NewAssistantMessage(parts...))
		} else {
			result = append(result, anthropic.NewUserMessage(parts...))
		}
	}
	return result
}

func toAnthropicTools(tools []openmultiagent.LLMToolDef) []anthropic.ToolParam {
	result := make([]anthropic.ToolParam, 0, len(tools))
	for _, t := range tools {
		schema := t.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		result = append(result, anthropic.ToolParam{
			Name:        anthropic.F(t.Name),
			Description: anthropic.F(t.Description),
			InputSchema: anthropic.F[interface{}](schema),
		})
	}
	return result
}

func (a *AnthropicAdapter) fromAnthropicMessage(msg *anthropic.Message) *openmultiagent.LLMResponse {
	if msg == nil {
		return &openmultiagent.LLMResponse{}
	}
	var content []openmultiagent.ContentBlock
	for _, block := range msg.Content {
		switch b := block.AsUnion().(type) {
		case anthropic.TextBlock:
			content = append(content, openmultiagent.NewTextContent(b.Text))
		case anthropic.ToolUseBlock:
			var input map[string]any
			if err := json.Unmarshal(b.Input, &input); err != nil {
				input = make(map[string]any)
			}
			content = append(content, openmultiagent.NewToolUseContent(b.ID, b.Name, input))
		}
	}

	stopReason := "end_turn"
	if msg.StopReason != "" {
		stopReason = string(msg.StopReason)
	}

	return &openmultiagent.LLMResponse{
		ID:         msg.ID,
		Content:    content,
		Model:      string(msg.Model),
		StopReason: stopReason,
		Usage: openmultiagent.TokenUsage{
			InputTokens:  int(msg.Usage.InputTokens),
			OutputTokens: int(msg.Usage.OutputTokens),
		},
	}
}
