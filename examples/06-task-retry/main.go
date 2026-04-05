// Example 06 — Task Retry with Exponential Backoff
//
// Demonstrates maxRetries, retryDelayMs, and retryBackoff on TaskSpec.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/06-task-retry/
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
			switch event.Type {
			case openmultiagent.OrchestratorEventTaskStart:
				fmt.Printf("-> started:  %s\n", event.Task)
			case openmultiagent.OrchestratorEventTaskComplete:
				fmt.Printf("-> complete: %s\n", event.Task)
			case openmultiagent.OrchestratorEventTaskRetry:
				fmt.Printf("-> retrying: %s — %v\n", event.Task, event.Data)
			case openmultiagent.OrchestratorEventError:
				fmt.Printf("-> failed:   %s — %v\n", event.Task, event.Data)
			}
		},
	})

	team, err := orch.CreateTeam("retry-demo", openmultiagent.TeamConfig{
		Name: "retry-demo",
		Agents: []openmultiagent.AgentConfig{
			{
				Name:         "worker",
				Model:        "claude-sonnet-4-6",
				SystemPrompt: "You are a reliable worker that completes tasks accurately.",
				MaxTurns:     3,
			},
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to create team:", err)
		os.Exit(1)
	}

	fmt.Printf("Running tasks with retry configuration...\n\n")

	result, err := orch.RunTasks(team, []openmultiagent.TaskSpec{
		{
			Title:        "Reliable task",
			Description:  "Write a haiku about Go programming.",
			Assignee:     "worker",
			MaxRetries:   2,
			RetryDelayMs: 500,
			RetryBackoff: 2.0,
		},
		{
			Title:        "Follow-up summary",
			Description:  "Summarize the haiku from shared memory in one sentence.",
			Assignee:     "worker",
			DependsOn:    []string{"Reliable task"},
			MaxRetries:   1,
			RetryDelayMs: 1000,
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Run failed:", err)
		os.Exit(1)
	}

	fmt.Printf("\nAll tasks done. Success: %v\n", result.Success)
	fmt.Printf("Total tokens — input: %d  output: %d\n\n",
		result.TotalTokenUsage.InputTokens, result.TotalTokenUsage.OutputTokens)

	for name, res := range result.AgentResults {
		fmt.Printf("[%s] success=%v\n%s\n\n", name, res.Success, res.Output)
	}
}
