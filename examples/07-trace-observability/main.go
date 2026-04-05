// Example 07 — Trace Observability
//
// Demonstrates the OnTrace callback which emits fine-grained timing spans for
// every LLM call, tool call, task, and agent run.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/07-trace-observability/
package main

import (
	"fmt"
	"os"

	openmultiagent "open-multi-agent"
	"open-multi-agent/orchestrator"
)

func main() {
	var traceEvents []openmultiagent.TraceEvent

	orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
		DefaultModel: "claude-sonnet-4-6",
		OnTrace: func(event openmultiagent.TraceEvent) {
			traceEvents = append(traceEvents, event)
			switch event.Type {
			case openmultiagent.TraceEventLLMCall:
				e := event.LLMCall
				fmt.Printf("[llm]   agent=%-15s turn=%d  %dms  in:%d out:%d\n",
					e.Agent, e.Turn, e.DurationMs, e.Tokens.InputTokens, e.Tokens.OutputTokens)
			case openmultiagent.TraceEventToolCall:
				e := event.ToolCall
				fmt.Printf("[tool]  agent=%-15s tool=%-12s  %dms  err=%v\n",
					e.Agent, e.Tool, e.DurationMs, e.IsError)
			case openmultiagent.TraceEventTask:
				e := event.Task
				taskID := e.TaskID
				if len(taskID) > 20 {
					taskID = taskID[:20]
				}
				fmt.Printf("[task]  agent=%-15s task=%-20s  %dms  retries=%d ok=%v\n",
					e.Agent, taskID, e.DurationMs, e.Retries, e.Success)
			case openmultiagent.TraceEventAgent:
				e := event.Agent
				fmt.Printf("[agent] agent=%-15s turns=%d  tools=%d  %dms\n",
					e.Agent, e.Turns, e.ToolCalls, e.DurationMs)
			}
		},
	})

	fmt.Printf("Running with trace observability enabled...\n\n")

	result, err := orch.RunAgent(openmultiagent.AgentConfig{
		Name:         "assistant",
		Model:        "claude-sonnet-4-6",
		SystemPrompt: "You are a helpful assistant. Be concise.",
		MaxTurns:     3,
	}, "Explain goroutines in Go in 2 sentences.")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}

	fmt.Printf("\n%s\n", "─────────────────────────────────────────────────────────────")
	fmt.Printf("Run complete. Success: %v\n", result.Success)
	fmt.Printf("Total trace events:   %d\n", len(traceEvents))

	llmCalls, toolCalls := 0, 0
	var totalLLMMs, totalToolMs int64
	for _, e := range traceEvents {
		switch e.Type {
		case openmultiagent.TraceEventLLMCall:
			llmCalls++
			totalLLMMs += e.LLMCall.DurationMs
		case openmultiagent.TraceEventToolCall:
			toolCalls++
			totalToolMs += e.ToolCall.DurationMs
		}
	}
	fmt.Printf("LLM calls:  %d  (total %dms)\n", llmCalls, totalLLMMs)
	fmt.Printf("Tool calls: %d  (total %dms)\n", toolCalls, totalToolMs)
}
