// Example 04 — Structured Output
//
// Demonstrates OutputSchema on AgentConfig. The agent's response is
// automatically parsed as JSON and validated against the provided JSON Schema.
// On validation failure the framework retries once with error feedback.
// The validated result is available via result.Structured.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/04-structured-output/
package main

import (
	"encoding/json"
	"fmt"
	"os"

	openmultiagent "open-multi-agent"
	"open-multi-agent/orchestrator"
)

func main() {
	orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
		DefaultModel: "claude-sonnet-4-6",
	})

	outputSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"summary":    map[string]any{"type": "string", "description": "One-sentence summary"},
			"sentiment":  map[string]any{"type": "string", "enum": []string{"positive", "negative", "neutral"}},
			"confidence": map[string]any{"type": "number", "minimum": 0, "maximum": 1},
			"keyTopics":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
		"required": []string{"summary", "sentiment", "confidence", "keyTopics"},
	}

	reviews := []string{
		"This keyboard is amazing! Mechanical switches feel great. Only downside is the price.",
		"Terrible experience. Product arrived broken, customer support was useless.",
		"It works fine. Nothing special, nothing bad. Does what it says on the box.",
	}

	fmt.Printf("Analyzing product reviews with structured output...\n\n")

	for i, review := range reviews {
		result, err := orch.RunAgent(openmultiagent.AgentConfig{
			Name:         "analyst",
			Model:        "claude-sonnet-4-6",
			SystemPrompt: "You are a product review analyst. Respond with ONLY valid JSON.",
			OutputSchema: outputSchema,
		}, fmt.Sprintf("Analyze this review: %q", review))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Review %d error: %v\n", i+1, err)
			continue
		}

		truncated := review
		if len(truncated) > 60 {
			truncated = truncated[:60] + "..."
		}
		fmt.Printf("Review %d: %q\n", i+1, truncated)
		fmt.Printf("  success: %v\n", result.Success)

		if result.Structured != nil {
			b, _ := json.MarshalIndent(result.Structured, "  ", "  ")
			fmt.Printf("  structured:\n  %s\n", string(b))
		} else {
			out := result.Output
			if len(out) > 120 {
				out = out[:120] + "..."
			}
			fmt.Printf("  raw: %s\n", out)
		}
		fmt.Println()
	}

	if _, err := os.Stdout.Write(nil); err == nil {
		fmt.Println("Done.")
	}
}
