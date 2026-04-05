// Example 13 — CLAUDE.md Injection
//
// Demonstrates InjectClaudeMD from utils/claudemd.go.
// Discovers CLAUDE.md files from the current directory upward (and
// ~/.claude/CLAUDE.md for global rules) and prepends them to an agent's
// system prompt so the agent respects project-level instructions.
//
// The example creates a temporary CLAUDE.md with custom rules, runs an agent
// with those rules injected, then cleans up.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/13-claudemd-injection/
package main

import (
	"fmt"
	"os"
	"path/filepath"

	openmultiagent "open-multi-agent"
	"open-multi-agent/orchestrator"
	"open-multi-agent/utils"
)

func main() {
	// Create a temporary CLAUDE.md in the working directory
	cwd, _ := os.Getwd()
	claudeMDPath := filepath.Join(cwd, "CLAUDE.md")

	claudeMDContent := `# Project Instructions

- Always respond in bullet points, never in prose paragraphs.
- Prefix every response with the word "ANSWER:".
- Keep responses under 50 words.
- Never use the word "however".
`

	if err := os.WriteFile(claudeMDPath, []byte(claudeMDContent), 0644); err != nil {
		fmt.Fprintln(os.Stderr, "WriteFile:", err)
		os.Exit(1)
	}
	defer os.Remove(claudeMDPath) // clean up after the example
	fmt.Printf("[created temporary CLAUDE.md at %s]\n\n", claudeMDPath)

	// Discover and load CLAUDE.md files
	paths, err := utils.DiscoverClaudeMD(cwd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "DiscoverClaudeMD:", err)
		os.Exit(1)
	}
	fmt.Printf("Discovered %d CLAUDE.md file(s):\n", len(paths))
	for _, p := range paths {
		fmt.Printf("  %s\n", p)
	}
	fmt.Println()

	// Build system prompt with CLAUDE.md prepended
	baseSystemPrompt := "You are a knowledgeable assistant."
	injectedPrompt, err := utils.InjectClaudeMD(cwd, baseSystemPrompt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "InjectClaudeMD:", err)
		os.Exit(1)
	}

	fmt.Println("=== Injected system prompt (truncated) ===")
	if len(injectedPrompt) > 300 {
		fmt.Printf("%s...\n\n", injectedPrompt[:300])
	} else {
		fmt.Printf("%s\n\n", injectedPrompt)
	}

	// Run the agent — it should follow the CLAUDE.md rules
	orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
		DefaultModel: "claude-sonnet-4-6",
	})

	fmt.Println("=== Agent response (should follow CLAUDE.md rules) ===")
	result, err := orch.RunAgent(openmultiagent.AgentConfig{
		Name:         "rule-following-agent",
		Model:        "claude-sonnet-4-6",
		SystemPrompt: injectedPrompt,
		MaxTurns:     2,
	}, "What are the main benefits of using Go for backend development?")
	if err != nil {
		fmt.Fprintln(os.Stderr, "RunAgent:", err)
		os.Exit(1)
	}

	fmt.Println(result.Output)
	fmt.Printf("\nTokens: input=%d output=%d\n", result.TokenUsage.InputTokens, result.TokenUsage.OutputTokens)
}
