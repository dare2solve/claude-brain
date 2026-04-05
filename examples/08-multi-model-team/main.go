// Example 08 — Multi-Model Team
//
// A team where different agents use different LLM providers/models.
// One agent uses Anthropic Claude, another uses OpenAI GPT, demonstrating
// the provider-agnostic adapter layer.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-ant-... OPENAI_API_KEY=sk-... go run ./examples/08-multi-model-team/
//
// Prerequisites:
//
//	Both ANTHROPIC_API_KEY and OPENAI_API_KEY env vars must be set.
package main

import (
	"fmt"
	"os"

	openmultiagent "open-multi-agent"
	"open-multi-agent/orchestrator"
)

func main() {
	if os.Getenv("ANTHROPIC_API_KEY") == "" || os.Getenv("OPENAI_API_KEY") == "" {
		fmt.Fprintln(os.Stderr, "Both ANTHROPIC_API_KEY and OPENAI_API_KEY must be set.")
		os.Exit(1)
	}

	orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
		DefaultModel: "claude-sonnet-4-6",
		OnProgress: func(event openmultiagent.OrchestratorEvent) {
			if event.Type == openmultiagent.OrchestratorEventTaskStart ||
				event.Type == openmultiagent.OrchestratorEventTaskComplete {
				fmt.Printf("[%s] %s — agent=%s\n", event.Type, event.Task, event.Agent)
			}
		},
	})

	team, err := orch.CreateTeam("multi-model", openmultiagent.TeamConfig{
		Name: "multi-model",
		Agents: []openmultiagent.AgentConfig{
			{
				Name:         "claude-analyst",
				Model:        "claude-sonnet-4-6",
				Provider:     "anthropic",
				SystemPrompt: "You are an analytical AI. Provide deep, structured analysis.",
				MaxTurns:     3,
			},
			{
				Name:         "gpt-writer",
				Model:        "gpt-4o-mini",
				Provider:     "openai",
				SystemPrompt: "You are a creative writer. Turn analysis into engaging prose.",
				MaxTurns:     3,
			},
		},
		SharedMemory: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to create team:", err)
		os.Exit(1)
	}

	fmt.Printf("Running multi-model team...\n\n")

	result, err := orch.RunTasks(team, []openmultiagent.TaskSpec{
		{
			Title:       "Analyze Go vs Rust",
			Description: "Provide a concise technical analysis of Go vs Rust: performance, safety, developer experience. 3-4 key bullet points each.",
			Assignee:    "claude-analyst",
		},
		{
			Title:       "Write comparison article",
			Description: "Using the analysis from shared memory, write a 150-word engaging article comparing Go and Rust for a developer audience.",
			Assignee:    "gpt-writer",
			DependsOn:   []string{"Analyze Go vs Rust"},
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Run failed:", err)
		os.Exit(1)
	}

	fmt.Printf("\nResult: success=%v\n", result.Success)
	fmt.Printf("Total tokens — input: %d  output: %d\n\n",
		result.TotalTokenUsage.InputTokens, result.TotalTokenUsage.OutputTokens)

	if r, ok := result.AgentResults["gpt-writer"]; ok {
		fmt.Println("=== Final Article (by GPT) ===")
		fmt.Println(r.Output)
	}
}
