// Example 12 — Session Persistence
//
// Demonstrates SessionStore from utils/session.go.
// Saves an agent conversation to disk after the first run, then loads it
// and continues the conversation in a second run — the agent remembers
// everything from the first session.
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/12-session-persistence/
//
// The session file is written to /tmp/open-multi-agent-sessions/.
package main

import (
	"fmt"
	"os"

	openmultiagent "open-multi-agent"
	"open-multi-agent/agent"
	"open-multi-agent/tool"
	"open-multi-agent/tool/builtin"
	"open-multi-agent/utils"
)

const sessionDir = "/tmp/open-multi-agent-sessions"

func main() {
	store, err := utils.NewSessionStore(sessionDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "NewSessionStore:", err)
		os.Exit(1)
	}

	registry := tool.NewToolRegistry()
	builtin.RegisterBuiltInTools(registry)
	executor := tool.NewToolExecutor(registry, 4)

	// ── Run 1: start a fresh conversation ────────────────────────────────────
	fmt.Printf("=== Run 1: starting fresh conversation ===\n\n")

	sess := utils.NewSession("assistant", "claude-sonnet-4-6")
	ag := agent.NewAgent(openmultiagent.AgentConfig{
		Name:         "assistant",
		Model:        "claude-sonnet-4-6",
		SystemPrompt: "You are a helpful assistant. Remember everything the user tells you.",
		MaxTurns:     5,
	}, registry, executor)

	prompts1 := []string{
		"My favourite programming language is Go.",
		"My name is Alex and I work at a startup.",
	}
	for _, p := range prompts1 {
		fmt.Printf("> %s\n", p)
		res, err := ag.Prompt(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Prompt:", err)
			os.Exit(1)
		}
		fmt.Printf("< %s\n\n", res.Output)
		sess.AppendMessages(res.Messages, res.TokenUsage)
	}

	// Save conversation to disk
	if err := store.Save(sess); err != nil {
		fmt.Fprintln(os.Stderr, "Save:", err)
		os.Exit(1)
	}
	fmt.Printf("[session saved: %s]\n\n", sess.ID)

	// ── Run 2: reload and continue ───────────────────────────────────────────
	fmt.Printf("=== Run 2: reloading session and continuing ===\n\n")

	loaded, err := store.Load(sess.ID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Load:", err)
		os.Exit(1)
	}
	fmt.Printf("[session loaded: %s  messages=%d  tokens=in:%d/out:%d]\n\n",
		loaded.ID, len(loaded.Messages),
		loaded.TokenUsage.InputTokens, loaded.TokenUsage.OutputTokens)

	// Restore the agent with the saved message history
	ag2 := agent.NewAgent(openmultiagent.AgentConfig{
		Name:         "assistant",
		Model:        "claude-sonnet-4-6",
		SystemPrompt: "You are a helpful assistant. Remember everything the user tells you.",
		MaxTurns:     5,
	}, registry, executor)
	ag2.RestoreMessages(loaded.Messages)

	prompts2 := []string{
		"What is my name?",
		"What is my favourite programming language?",
	}
	for _, p := range prompts2 {
		fmt.Printf("> %s\n", p)
		res, err := ag2.Prompt(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Prompt:", err)
			os.Exit(1)
		}
		fmt.Printf("< %s\n\n", res.Output)
	}

	// List all saved sessions
	ids, _ := store.List()
	fmt.Printf("[sessions on disk: %v]\n", ids)
}
