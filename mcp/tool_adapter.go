package mcp

import (
	"fmt"

	openmultiagent "open-multi-agent"
)

// MCPToolAdapter wraps a single MCP tool as an openmultiagent.ToolDefinition,
// making it usable anywhere a built-in tool can be used.
type MCPToolAdapter struct {
	client *Client
	info   ToolInfo
}

// NewMCPToolAdapter creates a ToolDefinition adapter for a specific MCP tool.
func NewMCPToolAdapter(client *Client, info ToolInfo) openmultiagent.ToolDefinition {
	return &MCPToolAdapter{client: client, info: info}
}

func (a *MCPToolAdapter) ToolName() string { return a.info.Name }
func (a *MCPToolAdapter) ToolDescription() string {
	if a.info.Description != "" {
		return a.info.Description
	}
	return fmt.Sprintf("MCP tool: %s", a.info.Name)
}
func (a *MCPToolAdapter) ToolInputSchema() map[string]any {
	if a.info.InputSchema != nil {
		return a.info.InputSchema
	}
	return map[string]any{"type": "object", "properties": map[string]any{}}
}

func (a *MCPToolAdapter) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	text, err := a.client.CallTool(a.info.Name, input)
	if err != nil {
		return openmultiagent.ToolResult{Data: err.Error(), IsError: true}, nil
	}
	return openmultiagent.ToolResult{Data: text}, nil
}

// RegisterAll fetches all tools from the MCP server and registers them with the registry.
// registry is any type that exposes a Register(openmultiagent.ToolDefinition) method —
// pass a *tool.ToolRegistry directly.
type ToolRegistry interface {
	Register(t openmultiagent.ToolDefinition)
}

// RegisterAll fetches all tools from the MCP client and registers them with reg.
func RegisterAll(client *Client, reg ToolRegistry) error {
	tools, err := client.ListTools()
	if err != nil {
		return fmt.Errorf("mcp: list tools: %w", err)
	}
	for _, t := range tools {
		reg.Register(NewMCPToolAdapter(client, t))
	}
	return nil
}
