// Package llm provides LLM adapter implementations for the multi-agent framework.
package llm

import (
	"encoding/json"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/shared"

	openmultiagent "open-multi-agent"
)

// ---------------------------------------------------------------------------
// Framework → OpenAI
// ---------------------------------------------------------------------------

// ToOpenAITool converts a framework LLMToolDef to an OpenAI ChatCompletionToolParam.
func ToOpenAITool(tool openmultiagent.LLMToolDef) openai.ChatCompletionToolParam {
	schema := tool.InputSchema
	if schema == nil {
		schema = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return openai.ChatCompletionToolParam{
		Type: openai.F(openai.ChatCompletionToolTypeFunction),
		Function: openai.F(shared.FunctionDefinitionParam{
			Name:        openai.F(tool.Name),
			Description: openai.F(tool.Description),
			Parameters:  openai.F(shared.FunctionParameters(schema)),
		}),
	}
}

// BuildOpenAIMessageList prepends a system message (when provided) and
// converts framework messages to OpenAI ChatCompletionMessageParamUnion entries.
func BuildOpenAIMessageList(messages []openmultiagent.LLMMessage, systemPrompt string) []openai.ChatCompletionMessageParamUnion {
	var result []openai.ChatCompletionMessageParamUnion
	if systemPrompt != "" {
		result = append(result, openai.SystemMessage(systemPrompt))
	}
	result = append(result, ToOpenAIMessages(messages)...)
	return result
}

// ToOpenAIMessages converts framework LLMMessages to OpenAI message params.
// tool_result blocks are expanded into top-level tool-role messages because
// OpenAI uses a dedicated role for tool results.
func ToOpenAIMessages(messages []openmultiagent.LLMMessage) []openai.ChatCompletionMessageParamUnion {
	var result []openai.ChatCompletionMessageParamUnion
	for _, msg := range messages {
		if msg.Role == "assistant" {
			result = append(result, toOpenAIAssistantMessage(msg))
		} else {
			// user role
			if !hasToolResults(msg) {
				result = append(result, toOpenAIUserMessage(msg))
			} else {
				// Split: non-tool-result blocks become a user message, tool results become tool messages.
				var nonToolBlocks []openmultiagent.ContentBlock
				for _, b := range msg.Content {
					if b.Type != openmultiagent.ContentBlockToolResult {
						nonToolBlocks = append(nonToolBlocks, b)
					}
				}
				if len(nonToolBlocks) > 0 {
					fakemsg := openmultiagent.LLMMessage{Role: "user", Content: nonToolBlocks}
					result = append(result, toOpenAIUserMessage(fakemsg))
				}
				for _, b := range msg.Content {
					if b.Type == openmultiagent.ContentBlockToolResult {
						tr := b.ToolResult
						result = append(result, openai.ToolMessage(tr.ToolUseID, tr.Content))
					}
				}
			}
		}
	}
	return result
}

func hasToolResults(msg openmultiagent.LLMMessage) bool {
	for _, b := range msg.Content {
		if b.Type == openmultiagent.ContentBlockToolResult {
			return true
		}
	}
	return false
}

func toOpenAIUserMessage(msg openmultiagent.LLMMessage) openai.ChatCompletionMessageParamUnion {
	if len(msg.Content) == 1 && msg.Content[0].Type == openmultiagent.ContentBlockText {
		return openai.UserMessage(msg.Content[0].Text.Text)
	}
	var parts []openai.ChatCompletionContentPartUnionParam
	for _, block := range msg.Content {
		switch block.Type {
		case openmultiagent.ContentBlockText:
			parts = append(parts, openai.TextPart(block.Text.Text))
		case openmultiagent.ContentBlockImage:
			img := block.Image
			dataURL := "data:" + img.Source.MediaType + ";base64," + img.Source.Data
			parts = append(parts, openai.ImagePart(dataURL))
		}
	}
	return openai.UserMessageParts(parts...)
}

func toOpenAIAssistantMessage(msg openmultiagent.LLMMessage) openai.ChatCompletionMessageParamUnion {
	var textParts []string
	var toolCalls []openai.ChatCompletionMessageToolCallParam

	for _, block := range msg.Content {
		switch block.Type {
		case openmultiagent.ContentBlockText:
			textParts = append(textParts, block.Text.Text)
		case openmultiagent.ContentBlockToolUse:
			tu := block.ToolUse
			argsJSON, _ := json.Marshal(tu.Input)
			toolCalls = append(toolCalls, openai.ChatCompletionMessageToolCallParam{
				ID:   openai.F(tu.ID),
				Type: openai.F(openai.ChatCompletionMessageToolCallType("function")),
				Function: openai.F(openai.ChatCompletionMessageToolCallFunctionParam{
					Name:      openai.F(tu.Name),
					Arguments: openai.F(string(argsJSON)),
				}),
			})
		}
	}

	content := ""
	for _, t := range textParts {
		content += t
	}

	param := openai.ChatCompletionAssistantMessageParam{
		Role:    openai.F(openai.ChatCompletionAssistantMessageParamRoleAssistant),
		Content: openai.F([]openai.ChatCompletionAssistantMessageParamContentUnion{openai.TextPart(content)}),
	}
	if len(toolCalls) > 0 {
		param.ToolCalls = openai.F(toolCalls)
	}
	return param
}

// ---------------------------------------------------------------------------
// OpenAI → Framework
// ---------------------------------------------------------------------------

// FromOpenAICompletion converts an OpenAI ChatCompletion to a framework LLMResponse.
func FromOpenAICompletion(completion openai.ChatCompletion) (*openmultiagent.LLMResponse, error) {
	if len(completion.Choices) == 0 {
		return nil, nil
	}
	choice := completion.Choices[0]
	var content []openmultiagent.ContentBlock
	msg := choice.Message

	if msg.Content != "" {
		content = append(content, openmultiagent.NewTextContent(msg.Content))
	}
	for _, tc := range msg.ToolCalls {
		var parsedInput map[string]any
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &parsedInput); err != nil {
			parsedInput = make(map[string]any)
		}
		content = append(content, openmultiagent.NewToolUseContent(tc.ID, tc.Function.Name, parsedInput))
	}

	return &openmultiagent.LLMResponse{
		ID:         completion.ID,
		Content:    content,
		Model:      completion.Model,
		StopReason: NormalizeFinishReason(string(choice.FinishReason)),
		Usage: openmultiagent.TokenUsage{
			InputTokens:  int(completion.Usage.PromptTokens),
			OutputTokens: int(completion.Usage.CompletionTokens),
		},
	}, nil
}

// NormalizeFinishReason maps OpenAI finish_reason strings to the framework vocabulary.
func NormalizeFinishReason(reason string) string {
	switch reason {
	case "stop":
		return "end_turn"
	case "tool_calls":
		return "tool_use"
	case "length":
		return "max_tokens"
	case "content_filter":
		return "content_filter"
	default:
		return reason
	}
}
