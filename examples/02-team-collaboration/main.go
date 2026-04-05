// Example 02 — Multi-Agent Team Collaboration
//
// Three specialised agents (architect, developer, reviewer) collaborate on a
// shared goal. The OpenMultiAgent orchestrator decomposes the goal into tasks,
// assigns them, and collects the results.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/02-team-collaboration/
package main

import (
	"fmt"
	"os"
	"strings"

	openmultiagent "open-multi-agent"
	"open-multi-agent/orchestrator"
)

func main() {
	orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
		DefaultModel: "claude-sonnet-4-6",
		OnProgress: func(event openmultiagent.OrchestratorEvent) {
			switch event.Type {
			case openmultiagent.OrchestratorEventTaskStart:
				fmt.Printf("  -> [%s] starting: %s\n", event.Agent, event.Task)
			case openmultiagent.OrchestratorEventTaskComplete:
				fmt.Printf("  -> [%s] done:     %s\n", event.Agent, event.Task)
			case openmultiagent.OrchestratorEventTaskRetry:
				fmt.Printf("  -> [%s] retrying: %s\n", event.Agent, event.Task)
			}
		},
	})

	team, err := orch.CreateTeam("software-team", openmultiagent.TeamConfig{
		Name: "software-team",
		Agents: []openmultiagent.AgentConfig{
			{Name: "architect", Model: "claude-sonnet-4-6", SystemPrompt: "You are a software architect. Design clean, maintainable systems.", MaxTurns: 3},
			{Name: "developer", Model: "claude-sonnet-4-6", SystemPrompt: "You are a Go developer. Write clean, idiomatic Go code.", MaxTurns: 3},
			{Name: "reviewer",  Model: "claude-sonnet-4-6", SystemPrompt: "You are a code reviewer. Provide concise, actionable feedback.", MaxTurns: 3},
		},
		SharedMemory: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to create team:", err)
		os.Exit(1)
	}

	fmt.Printf("Starting team collaboration...\n\n")

	result, err := orch.RunTeam(team, "Build a simple in-memory key-value store in Go with Get, Set, and Delete operations. The architect designs the API, the developer implements it, and the reviewer reviews the implementation.")
	if err != nil {
		fmt.Fprintln(os.Stderr, "RunTeam failed:", err)
		os.Exit(1)
	}

	fmt.Printf("\n%s\n", strings.Repeat("=", 60))
	fmt.Printf("Team run complete. Success: %v\n", result.Success)
	fmt.Printf("Total tokens — input: %d  output: %d\n\n",
		result.TotalTokenUsage.InputTokens, result.TotalTokenUsage.OutputTokens)

	for name, r := range result.AgentResults {
		if r.Success {
			fmt.Printf("=== %s ===\n%s\n\n", name, r.Output)
		}
	}
}
