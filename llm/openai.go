// Package llm provides LLM adapter implementations for the multi-agent framework.
package llm

import (
	"context"
	"encoding/json"
	"os"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"

	openmultiagent "open-multi-agent"
)

// OpenAIAdapter implements LLMAdapter backed by the OpenAI Chat Completions API.
type OpenAIAdapter struct {
	client *openai.Client
}

// NewOpenAIAdapter creates an OpenAIAdapter.
// apiKey falls back to OPENAI_API_KEY env var when empty.
func NewOpenAIAdapter(apiKey, baseURL string) *OpenAIAdapter {
	if apiKey == "" {
		apiKey = os.Getenv("OPENAI_API_KEY")
	}
	opts := []option.RequestOption{option.WithAPIKey(apiKey)}
	if baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	client := openai.NewClient(opts...)
	return &OpenAIAdapter{client: client}
}

func (o *OpenAIAdapter) AdapterName() string { return "openai" }

// Chat sends a synchronous chat request and returns the complete LLMResponse.
func (o *OpenAIAdapter) Chat(messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) (*openmultiagent.LLMResponse, error) {
	openAIMessages := BuildOpenAIMessageList(messages, options.SystemPrompt)
	params := openai.ChatCompletionNewParams{
		Model:    openai.F(openai.ChatModel(options.Model)),
		Messages: openai.F(openAIMessages),
	}
	if options.MaxTokens > 0 {
		params.MaxTokens = openai.F(int64(options.MaxTokens))
	}
	if options.Temperature != nil {
		params.Temperature = openai.F(*options.Temperature)
	}
	if len(options.Tools) > 0 {
		tools := make([]openai.ChatCompletionToolParam, len(options.Tools))
		for i, t := range options.Tools {
			tools[i] = ToOpenAITool(t)
		}
		params.Tools = openai.F(tools)
	}

	completion, err := o.client.Chat.Completions.New(context.Background(), params)
	if err != nil {
		return nil, err
	}
	return FromOpenAICompletion(*completion)
}

// Stream sends a streaming chat request and returns a channel of StreamEvents.
func (o *OpenAIAdapter) Stream(messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) <-chan openmultiagent.StreamEvent {
	ch := make(chan openmultiagent.StreamEvent, 32)
	go func() {
		defer close(ch)
		o.doStream(ch, messages, options)
	}()
	return ch
}

func (o *OpenAIAdapter) doStream(ch chan<- openmultiagent.StreamEvent, messages []openmultiagent.LLMMessage, options openmultiagent.LLMChatOptions) {
	openAIMessages := BuildOpenAIMessageList(messages, options.SystemPrompt)
	params := openai.ChatCompletionNewParams{
		Model:    openai.F(openai.ChatModel(options.Model)),
		Messages: openai.F(openAIMessages),
		StreamOptions: openai.F(openai.ChatCompletionStreamOptionsParam{
			IncludeUsage: openai.F(true),
		}),
	}
	if options.MaxTokens > 0 {
		params.MaxTokens = openai.F(int64(options.MaxTokens))
	}
	if options.Temperature != nil {
		params.Temperature = openai.F(*options.Temperature)
	}
	if len(options.Tools) > 0 {
		tools := make([]openai.ChatCompletionToolParam, len(options.Tools))
		for i, t := range options.Tools {
			tools[i] = ToOpenAITool(t)
		}
		params.Tools = openai.F(tools)
	}

	stream := o.client.Chat.Completions.NewStreaming(context.Background(), params)

	type toolBuf struct {
		id       string
		name     string
		argsJSON string
	}
	toolCallBuffers := make(map[int]*toolBuf)
	var completionID, completionModel, finalFinishReason string
	var inputTokens, outputTokens int
	var fullText string

	for stream.Next() {
		chunk := stream.Current()
		completionID = chunk.ID
		completionModel = chunk.Model

		if chunk.Usage.PromptTokens > 0 {
			inputTokens = int(chunk.Usage.PromptTokens)
		}
		if chunk.Usage.CompletionTokens > 0 {
			outputTokens = int(chunk.Usage.CompletionTokens)
		}

		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		delta := choice.Delta

		if delta.Content != "" {
			fullText += delta.Content
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventText, Data: delta.Content}
		}

		for _, tcDelta := range delta.ToolCalls {
			idx := int(tcDelta.Index)
			if _, exists := toolCallBuffers[idx]; !exists {
				toolCallBuffers[idx] = &toolBuf{
					id:   tcDelta.ID,
					name: tcDelta.Function.Name,
				}
			}
			buf := toolCallBuffers[idx]
			if tcDelta.ID != "" {
				buf.id = tcDelta.ID
			}
			if tcDelta.Function.Name != "" {
				buf.name = tcDelta.Function.Name
			}
			buf.argsJSON += tcDelta.Function.Arguments
		}

		if choice.FinishReason != "" {
			finalFinishReason = string(choice.FinishReason)
		}
	}

	if err := stream.Err(); err != nil {
		ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventError, Data: err}
		return
	}

	// Emit accumulated tool_use events.
	var finalToolUseBlocks []openmultiagent.ContentBlock
	for _, buf := range toolCallBuffers {
		var parsedInput map[string]any
		if err := json.Unmarshal([]byte(buf.argsJSON), &parsedInput); err != nil {
			parsedInput = make(map[string]any)
		}
		block := openmultiagent.NewToolUseContent(buf.id, buf.name, parsedInput)
		finalToolUseBlocks = append(finalToolUseBlocks, block)
		ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventToolUse, Data: block.ToolUse}
	}

	// Build done response.
	var doneContent []openmultiagent.ContentBlock
	if fullText != "" {
		doneContent = append(doneContent, openmultiagent.NewTextContent(fullText))
	}
	doneContent = append(doneContent, finalToolUseBlocks...)

	ch <- openmultiagent.StreamEvent{
		Type: openmultiagent.StreamEventDone,
		Data: &openmultiagent.LLMResponse{
			ID:         completionID,
			Content:    doneContent,
			Model:      completionModel,
			StopReason: NormalizeFinishReason(finalFinishReason),
			Usage: openmultiagent.TokenUsage{
				InputTokens:  inputTokens,
				OutputTokens: outputTokens,
			},
		},
	}
}
