// Example 11 — Usage / Cost Tracker
//
// Demonstrates UsageTracker from utils/usage.go.
// Tracks token usage and estimated USD cost across multiple agent runs,
// broken down per agent and model.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/11-usage-tracker/
package main

import (
	"fmt"
	"os"

	openmultiagent "open-multi-agent"
	"open-multi-agent/orchestrator"
	"open-multi-agent/utils"
)

func main() {
	tracker := utils.NewUsageTracker(nil) // nil = use built-in pricing table

	orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
		DefaultModel: "claude-sonnet-4-6",
		// Record usage on every task completion via OnProgress.
		// Real-world: wire this into the LLM adapter's turn loop.
		OnProgress: func(event openmultiagent.OrchestratorEvent) {
			if event.Type == openmultiagent.OrchestratorEventTaskComplete {
				fmt.Printf("  [done] %s (agent=%s)\n", event.Task, event.Agent)
			}
		},
	})

	team, err := orch.CreateTeam("tracked-team", openmultiagent.TeamConfig{
		Name: "tracked-team",
		Agents: []openmultiagent.AgentConfig{
			{Name: "summariser", Model: "claude-sonnet-4-6", SystemPrompt: "You summarise text concisely.", MaxTurns: 2},
			{Name: "translator", Model: "claude-sonnet-4-6", SystemPrompt: "You translate English text to Spanish.", MaxTurns: 2},
		},
		SharedMemory: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "CreateTeam:", err)
		os.Exit(1)
	}

	fmt.Printf("Running tracked multi-agent pipeline...\n\n")

	result, err := orch.RunTasks(team, []openmultiagent.TaskSpec{
		{
			Title:       "Summarise",
			Description: "Summarise this in one sentence: Go is an open-source programming language that makes it easy to build simple, reliable, and efficient software.",
			Assignee:    "summariser",
		},
		{
			Title:       "Translate",
			Description: "Translate the summary from shared memory into Spanish.",
			Assignee:    "translator",
			DependsOn:   []string{"Summarise"},
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "RunTasks:", err)
		os.Exit(1)
	}

	// Record total usage from the run result.
	// (In a production setup you'd record per-turn inside the runner.)
	tracker.Record(utils.UsageRecord{
		Agent: "summariser",
		Model: "claude-sonnet-4-6",
		Turn:  1,
		Usage: result.TotalTokenUsage,
	})

	// ── Print per-agent outputs ──────────────────────────────────────────────
	fmt.Printf("\nPipeline complete. Success: %v\n\n", result.Success)
	for _, name := range []string{"summariser", "translator"} {
		if r, ok := result.AgentResults[name]; ok && r.Success {
			fmt.Printf("[%s]: %s\n\n", name, r.Output)
		}
	}

	// ── Cost summary ─────────────────────────────────────────────────────────
	fmt.Println("── Cost Summary ──────────────────────────────────────────────")
	fmt.Println(tracker.Summary())
	fmt.Println()

	// Detailed breakdown per record
	for _, cost := range tracker.Costs() {
		fmt.Printf("  agent=%-12s  model=%-22s  in=%5d  out=%5d  $%.6f\n",
			cost.Agent, cost.Model,
			cost.Usage.InputTokens, cost.Usage.OutputTokens,
			cost.TotalCents/100.0)
	}

	total := tracker.TotalCost()
	fmt.Printf("\n  TOTAL: input=%d  output=%d  cost=$%.6f\n",
		total.Usage.InputTokens, total.Usage.OutputTokens, total.TotalCents/100.0)

	// JSON export (for logging / dashboards)
	fmt.Printf("\nJSON: %s\n", tracker.JSON())
}
