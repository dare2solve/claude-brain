// Example 03 — Explicit Task Pipeline
//
// Demonstrates RunTasks() with manually defined tasks and dependencies.
// No coordinator agent is involved — tasks are directly specified with
// dependency relationships.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/03-task-pipeline/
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
				fmt.Printf("  -> starting: %s (agent=%s)\n", event.Task, event.Agent)
			} else if event.Type == openmultiagent.OrchestratorEventTaskComplete {
				fmt.Printf("  -> done:     %s\n", event.Task)
			}
		},
	})

	team, err := orch.CreateTeam("pipeline", openmultiagent.TeamConfig{
		Name: "pipeline",
		Agents: []openmultiagent.AgentConfig{
			{Name: "researcher", Model: "claude-sonnet-4-6", SystemPrompt: "You are a research assistant. Summarize information clearly.", MaxTurns: 3},
			{Name: "writer",     Model: "claude-sonnet-4-6", SystemPrompt: "You are a technical writer. Create clear, engaging content.", MaxTurns: 3},
			{Name: "editor",     Model: "claude-sonnet-4-6", SystemPrompt: "You are an editor. Improve clarity and remove redundancy.", MaxTurns: 3},
		},
		SharedMemory: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to create team:", err)
		os.Exit(1)
	}

	fmt.Printf("Running explicit task pipeline...\n\n")

	result, err := orch.RunTasks(team, []openmultiagent.TaskSpec{
		{
			Title:       "Research Go concurrency",
			Description: "Write a 3-bullet-point summary of Go's concurrency model (goroutines, channels, select).",
			Assignee:    "researcher",
		},
		{
			Title:       "Write article section",
			Description: "Using the research summary in shared memory, write a 100-word introductory paragraph about Go concurrency for a developer blog.",
			Assignee:    "writer",
			DependsOn:   []string{"Research Go concurrency"},
		},
		{
			Title:       "Edit article",
			Description: "Review and edit the article section in shared memory. Tighten the prose and fix any awkward phrasing. Return the final version.",
			Assignee:    "editor",
			DependsOn:   []string{"Write article section"},
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "RunTasks failed:", err)
		os.Exit(1)
	}

	fmt.Printf("\nPipeline complete. Success: %v\n", result.Success)
	fmt.Printf("Total tokens — input: %d  output: %d\n\n",
		result.TotalTokenUsage.InputTokens, result.TotalTokenUsage.OutputTokens)

	if r, ok := result.AgentResults["editor"]; ok && r.Success {
		fmt.Println("=== Final Article ===")
		fmt.Println(r.Output)
	}
}
