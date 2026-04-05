// Example 14 — MCP Client
//
// Demonstrates the MCP (Model Context Protocol) client from mcp/client.go.
// Launches a filesystem MCP server as a subprocess, discovers its tools,
// registers them with a ToolRegistry, and lets an agent use them.
//
// Prerequisites:
//   - Node.js / npx must be available on PATH
//   - The MCP filesystem server package is fetched automatically via npx
//
// Run:
//
//	ANTHROPIC_API_KEY=sk-... go run ./examples/14-mcp-client/
//
// The agent will browse /tmp using the MCP filesystem server's tools.
package main

import (
	"fmt"
	"os"

	"open-multi-agent/agent"
	openmultiagent "open-multi-agent"
	"open-multi-agent/mcp"
	"open-multi-agent/tool"
	"open-multi-agent/tool/builtin"
)

func main() {
	// ── Start MCP filesystem server ──────────────────────────────────────────
	fmt.Println("Starting MCP filesystem server (npx @modelcontextprotocol/server-filesystem)...")
	mcpClient, err := mcp.NewClient(mcp.Config{
		Command: "npx",
		Args:    []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp"},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to start MCP server:", err)
		fmt.Fprintln(os.Stderr, "Make sure Node.js and npx are installed.")
		os.Exit(1)
	}
	defer mcpClient.Close()
	fmt.Printf("MCP server started.\n\n")

	// ── Discover tools from the MCP server ───────────────────────────────────
	mcpTools, err := mcpClient.ListTools()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ListTools:", err)
		os.Exit(1)
	}

	fmt.Printf("MCP server exposes %d tool(s):\n", len(mcpTools))
	for _, t := range mcpTools {
		fmt.Printf("  %-25s — %s\n", t.Name, t.Description)
	}
	fmt.Println()

	// ── Register MCP tools + built-in tools ──────────────────────────────────
	registry := tool.NewToolRegistry()
	builtin.RegisterBuiltInTools(registry) // bash, grep, glob, etc.

	if err := mcp.RegisterAll(mcpClient, registry); err != nil {
		fmt.Fprintln(os.Stderr, "RegisterAll:", err)
		os.Exit(1)
	}

	executor := tool.NewToolExecutor(registry, 4)

	// Build the list of available MCP tool names for the agent config
	toolNames := []string{"bash"} // include built-ins the agent may want
	for _, t := range mcpTools {
		toolNames = append(toolNames, t.Name)
	}

	// ── Run an agent that uses MCP tools ─────────────────────────────────────
	ag := agent.NewAgent(openmultiagent.AgentConfig{
		Name:  "fs-agent",
		Model: "claude-sonnet-4-6",
		SystemPrompt: "You are a filesystem assistant. Use the available tools to explore " +
			"the filesystem and answer questions. Be concise.",
		Tools:    toolNames,
		MaxTurns: 5,
	}, registry, executor)

	fmt.Printf("=== Agent using MCP filesystem tools ===\n\n")

	result, err := ag.Prompt("List the files in /tmp and tell me how many there are. Also read the content of any .txt file you find (if any).")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Prompt:", err)
		os.Exit(1)
	}

	fmt.Printf("Agent output:\n%s\n\n", result.Output)
	fmt.Printf("Tool calls made: %d\n", len(result.ToolCalls))
	for _, tc := range result.ToolCalls {
		fmt.Printf("  %-25s  %dms\n", tc.ToolName, tc.Duration)
	}
	fmt.Printf("\nTokens: input=%d output=%d\n", result.TokenUsage.InputTokens, result.TokenUsage.OutputTokens)
}
