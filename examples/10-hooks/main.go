// Example 10 — Hook System (PreToolUse / PostToolUse)
//
// Demonstrates attaching hooks to a ToolExecutor:
//   - PreToolUse:  inspect/modify input before execution, or block the call entirely
//   - PostToolUse: inspect/modify the result after execution
//
// In this example:
//   - A PreToolUse hook blocks any bash command that contains "rm " (safety guard)
//   - A PostToolUse hook appends a timing note to every tool result
//   - Both hooks log every tool invocation to stdout
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/10-hooks/
package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	openmultiagent "open-multi-agent"
	"open-multi-agent/agent"
	"open-multi-agent/tool"
	"open-multi-agent/tool/builtin"
)

func main() {
	registry := tool.NewToolRegistry()
	builtin.RegisterBuiltInTools(registry)

	executor := tool.NewToolExecutor(registry, 4).WithHooks(&openmultiagent.HookSet{
		PreToolUse: func(event openmultiagent.PreToolUseEvent) *openmultiagent.PreToolUseResult {
			fmt.Printf("[pre-hook]  tool=%s\n", event.ToolName)

			// Safety guard: block bash commands containing "rm "
			if event.ToolName == "bash" {
				if cmd, ok := event.Input["command"].(string); ok {
					if strings.Contains(cmd, "rm ") {
						fmt.Printf("[pre-hook]  BLOCKED dangerous command: %q\n", cmd)
						return &openmultiagent.PreToolUseResult{
							Decision: openmultiagent.HookDecisionBlock,
							Reason:   "Commands containing 'rm' are not allowed in this environment.",
						}
					}
				}
			}

			return &openmultiagent.PreToolUseResult{Decision: openmultiagent.HookDecisionContinue}
		},

		PostToolUse: func(event openmultiagent.PostToolUseEvent) *openmultiagent.PostToolUseResult {
			fmt.Printf("[post-hook] tool=%s  error=%v  output_len=%d\n",
				event.ToolName, event.Result.IsError, len(event.Result.Data))

			// Append a timestamp note to every successful result
			if !event.Result.IsError {
				modified := openmultiagent.ToolResult{
					Data:    event.Result.Data + fmt.Sprintf("\n[hook: executed at %s]", time.Now().Format(time.RFC3339)),
					IsError: false,
				}
				return &openmultiagent.PostToolUseResult{ModifiedResult: &modified}
			}
			return nil
		},
	})

	ag := agent.NewAgent(openmultiagent.AgentConfig{
		Name:         "hooked-agent",
		Model:        "claude-sonnet-4-6",
		SystemPrompt: "You are a helpful assistant with access to bash. Be concise.",
		Tools:        []string{"bash", "glob"},
		MaxTurns:     5,
	}, registry, executor)

	fmt.Println("=== Running agent with hooks attached ===")
	fmt.Println("The pre-hook will block any 'rm' commands.")
	fmt.Println("The post-hook will annotate every tool result with a timestamp.")
	fmt.Println()

	// The agent will try some bash commands; one will be blocked by the hook.
	result, err := ag.Prompt("Please do three things:\n1. Run: echo hello world\n2. Run: ls /tmp\n3. Run: rm -rf /tmp/test_delete (this should be blocked)")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}

	fmt.Printf("\n=== Agent final output ===\n%s\n", result.Output)
	fmt.Printf("\nTokens: input=%d output=%d\n", result.TokenUsage.InputTokens, result.TokenUsage.OutputTokens)
}
