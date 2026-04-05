// Example 15 — Custom LLM Adapter
//
// Shows how to plug in any LLM backend by implementing the LLMAdapter interface.
// Three methods are required:
//   - AdapterName() string
//   - Chat(messages, options) (*LLMResponse, error)
//   - Stream(messages, options) <-chan StreamEvent
//
// This example implements a stub adapter that echoes back a canned response.
// Replace the body of Chat() / Stream() with calls to your own LLM API
// (local Ollama, AWS Bedrock, Azure OpenAI, Google Gemini, a custom proxy, etc.)
//
// Run:
//
//	go run ./examples/15-custom-llm/
//
// No API key required — the stub adapter never makes network calls.
package main

import (
	"fmt"
	"strings"

	openmultiagent "open-multi-agent"
	"open-multi-agent/agent"
	"open-multi-agent/tool"
	"open-multi-agent/tool/builtin"
)

// ─── 1. Implement LLMAdapter ──────────────────────────────────────────────────

// StubAdapter is a minimal LLMAdapter that returns a canned response.
// Replace this with real HTTP calls to your LLM API.
type StubAdapter struct {
	ModelName string
}

func (a *StubAdapter) AdapterName() string { return "stub/" + a.ModelName }

func (a *StubAdapter) Chat(
	messages []openmultiagent.LLMMessage,
	options openmultiagent.LLMChatOptions,
) (*openmultiagent.LLMResponse, error) {

	// Extract the last user message for the response.
	lastUserMsg := ""
	for _, m := range messages {
		if m.Role == "user" {
			for _, block := range m.Content {
				if block.Type == openmultiagent.ContentBlockText {
					lastUserMsg = block.Text.Text
				}
			}
		}
	}

	reply := fmt.Sprintf("[StubAdapter/%s] You said: %q — I have no real answer, but I am working!", a.ModelName, lastUserMsg)

	return &openmultiagent.LLMResponse{
		ID:         "stub-001",
		Model:      a.ModelName,
		StopReason: "end_turn",
		Content: []openmultiagent.ContentBlock{
			openmultiagent.NewTextContent(reply),
		},
		Usage: openmultiagent.TokenUsage{
			InputTokens:  estimateTokens(lastUserMsg),
			OutputTokens: estimateTokens(reply),
		},
	}, nil
}

func (a *StubAdapter) Stream(
	messages []openmultiagent.LLMMessage,
	options openmultiagent.LLMChatOptions,
) <-chan openmultiagent.StreamEvent {
	ch := make(chan openmultiagent.StreamEvent, 8)
	go func() {
		defer close(ch)

		// Get a full response then stream it word by word.
		resp, err := a.Chat(messages, options)
		if err != nil {
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventError, Data: err}
			return
		}

		for _, block := range resp.Content {
			if block.Type == openmultiagent.ContentBlockText {
				for _, word := range strings.Fields(block.Text.Text) {
					ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventText, Data: word + " "}
				}
			}
		}
		ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventDone, Data: resp}
	}()
	return ch
}

func estimateTokens(s string) int {
	return len(strings.Fields(s)) + 1
}

// ─── 2. Plug the adapter into AgentConfig ────────────────────────────────────

func main() {
	registry := tool.NewToolRegistry()
	builtin.RegisterBuiltInTools(registry)
	executor := tool.NewToolExecutor(registry, 4)

	ag := agent.NewAgent(openmultiagent.AgentConfig{
		Name:    "stub-agent",
		Model:   "my-custom-model-v1",
		MaxTurns: 3,
		// Set Adapter directly — Provider/APIKey/BaseURL are ignored.
		Adapter: &StubAdapter{ModelName: "my-custom-model-v1"},
	}, registry, executor)

	fmt.Printf("=== Calling agent with custom (stub) LLM adapter ===\n\n")

	res, err := ag.Prompt("What is the capital of France?")
	if err != nil {
		fmt.Println("Error:", err)
		return
	}
	fmt.Println("Response:", res.Output)
	fmt.Printf("Tokens:   input=%d  output=%d\n\n", res.TokenUsage.InputTokens, res.TokenUsage.OutputTokens)

	// Streaming
	fmt.Println("=== Streaming ===")
	fmt.Print("Stream:  ")
	for ev := range ag.Stream("Tell me a joke.") {
		if ev.Type == openmultiagent.StreamEventText {
			fmt.Print(ev.Data.(string))
		}
	}
	fmt.Println()
}
