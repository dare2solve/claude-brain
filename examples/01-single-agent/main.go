// Example 01 — Single Agent
//
// Demonstrates three ways to run a single agent:
//   1. RunAgent() — one-shot via orchestrator
//   2. Agent.Stream() — incremental text output
//   3. Agent.Prompt() — multi-turn conversation
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/01-single-agent/
package main

import (
	"fmt"
	"os"

	openmultiagent "open-multi-agent"
	"open-multi-agent/agent"
	"open-multi-agent/orchestrator"
	"open-multi-agent/tool"
	"open-multi-agent/tool/builtin"
)

func main() {
	// ---------------------------------------------------------------------------
	// Part 1: Single agent via OpenMultiAgent (simplest path)
	// ---------------------------------------------------------------------------
	fmt.Printf("Part 1: RunAgent()\n\n")

	orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
		DefaultModel: "claude-sonnet-4-6",
		OnProgress: func(event openmultiagent.OrchestratorEvent) {
			if event.Type == openmultiagent.OrchestratorEventTaskStart {
				fmt.Printf("[start]    agent=%s\n", event.Agent)
			} else if event.Type == openmultiagent.OrchestratorEventTaskComplete {
				fmt.Printf("[complete] agent=%s\n", event.Agent)
			}
		},
	})

	result, err := orch.RunAgent(openmultiagent.AgentConfig{
		Name:         "assistant",
		SystemPrompt: "You are a helpful assistant. Be concise.",
		MaxTurns:     3,
	}, "What is 2+2? Answer in one sentence.")
	if err != nil {
		fmt.Fprintln(os.Stderr, "RunAgent failed:", err)
		os.Exit(1)
	}

	if result.Success {
		fmt.Println("Output:", result.Output)
		fmt.Printf("Tokens: input=%d output=%d\n", result.TokenUsage.InputTokens, result.TokenUsage.OutputTokens)
	} else {
		fmt.Fprintln(os.Stderr, "Agent failed:", result.Output)
		os.Exit(1)
	}

	// ---------------------------------------------------------------------------
	// Part 2: Streaming via Agent directly
	// ---------------------------------------------------------------------------
	fmt.Printf("\n\nPart 2: Agent.Stream()\n\n")

	registry := tool.NewToolRegistry()
	builtin.RegisterBuiltInTools(registry)
	executor := tool.NewToolExecutor(registry, 4)

	ag := agent.NewAgent(openmultiagent.AgentConfig{
		Name:         "streamer",
		SystemPrompt: "You are a concise assistant.",
		MaxTurns:     2,
	}, registry, executor)

	fmt.Print("Streaming: ")
	ch := ag.Stream("Count from 1 to 5, one number per line.")
	for ev := range ch {
		if ev.Type == openmultiagent.StreamEventText {
			if s, ok := ev.Data.(string); ok {
				fmt.Print(s)
			}
		}
	}
	fmt.Println()

	// ---------------------------------------------------------------------------
	// Part 3: Multi-turn conversation via Agent.Prompt()
	// ---------------------------------------------------------------------------
	fmt.Printf("\nPart 3: Agent.Prompt() — multi-turn\n\n")

	ag2 := agent.NewAgent(openmultiagent.AgentConfig{
		Name:         "conversationalist",
		SystemPrompt: "You are a helpful assistant. Remember context between turns.",
		MaxTurns:     5,
	}, registry, executor)

	turns := []string{
		"My name is Alice.",
		"What is my name?",
	}
	for _, prompt := range turns {
		fmt.Printf("> %s\n", prompt)
		res, err := ag2.Prompt(prompt)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Prompt error:", err)
			os.Exit(1)
		}
		fmt.Printf("< %s\n\n", res.Output)
	}
}
