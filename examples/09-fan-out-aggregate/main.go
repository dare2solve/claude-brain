// Example 09 — Fan-out / Aggregate Pattern
//
// Multiple agents work in parallel on different sub-problems, then an
// aggregator agent combines all their outputs into a final answer.
// This pattern maps to the "fork-join" or "map-reduce" workflow.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/09-fan-out-aggregate/
package main

import (
	"fmt"
	"os"

	openmultiagent "open-multi-agent"
	"open-multi-agent/orchestrator"
)

func main() {
	orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
		DefaultModel: "claude-sonnet-4-6",
		OnProgress: func(event openmultiagent.OrchestratorEvent) {
			if event.Type == openmultiagent.OrchestratorEventTaskStart {
				fmt.Printf("-> [parallel] %s\n", event.Task)
			} else if event.Type == openmultiagent.OrchestratorEventTaskComplete {
				fmt.Printf("-> [done]     %s\n", event.Task)
			}
		},
	})

	team, err := orch.CreateTeam("fan-out", openmultiagent.TeamConfig{
		Name: "fan-out",
		Agents: []openmultiagent.AgentConfig{
			{Name: "expert-go",   Model: "claude-sonnet-4-6", SystemPrompt: "You are a Go language expert.", MaxTurns: 3},
			{Name: "expert-rust", Model: "claude-sonnet-4-6", SystemPrompt: "You are a Rust language expert.", MaxTurns: 3},
			{Name: "expert-java", Model: "claude-sonnet-4-6", SystemPrompt: "You are a Java language expert.", MaxTurns: 3},
			{Name: "aggregator",  Model: "claude-sonnet-4-6", SystemPrompt: "You synthesize multiple expert opinions into a coherent summary.", MaxTurns: 3},
		},
		SharedMemory: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to create team:", err)
		os.Exit(1)
	}

	fmt.Printf("Fan-out: asking three experts in parallel, then aggregating...\n\n")

	result, err := orch.RunTasks(team, []openmultiagent.TaskSpec{
		// These three run in parallel (no dependencies).
		{
			Title:       "Go perspective",
			Description: "In 2-3 sentences, what makes Go uniquely suited for building networked services?",
			Assignee:    "expert-go",
		},
		{
			Title:       "Rust perspective",
			Description: "In 2-3 sentences, what makes Rust uniquely suited for building networked services?",
			Assignee:    "expert-rust",
		},
		{
			Title:       "Java perspective",
			Description: "In 2-3 sentences, what makes Java uniquely suited for building networked services?",
			Assignee:    "expert-java",
		},
		// Aggregate after all three complete.
		{
			Title:       "Aggregated comparison",
			Description: "You have three expert opinions about Go, Rust, and Java for networked services in shared memory. Combine them into a 150-word comparative overview.",
			Assignee:    "aggregator",
			DependsOn:   []string{"Go perspective", "Rust perspective", "Java perspective"},
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Run failed:", err)
		os.Exit(1)
	}

	fmt.Printf("\nFan-out complete. Success: %v\n", result.Success)
	fmt.Printf("Total tokens — input: %d  output: %d\n\n",
		result.TotalTokenUsage.InputTokens, result.TotalTokenUsage.OutputTokens)

	if r, ok := result.AgentResults["aggregator"]; ok && r.Success {
		fmt.Println("=== Aggregated Result ===")
		fmt.Println(r.Output)
	}
}
