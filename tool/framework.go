// Package tool provides the tool definition framework, registry, and executor.
package tool

import (
	openmultiagent "open-multi-agent"
)

// DefineTool is a convenience function that returns a ToolDefinition from a
// plain struct, allowing callers to avoid implementing the interface manually.
// The input struct must implement ToolDefinition.
func DefineTool(t openmultiagent.ToolDefinition) openmultiagent.ToolDefinition {
	return t
}

// ToolRegistry holds a set of named tools and can produce the JSON Schema
// representation expected by LLM APIs.
type ToolRegistry struct {
	tools map[string]openmultiagent.ToolDefinition
}

// NewToolRegistry creates an empty ToolRegistry.
func NewToolRegistry() *ToolRegistry {
	return &ToolRegistry{tools: make(map[string]openmultiagent.ToolDefinition)}
}

// Register adds a tool to the registry.
// Panics if a tool with the same name is already registered.
func (r *ToolRegistry) Register(tool openmultiagent.ToolDefinition) {
	name := tool.ToolName()
	if _, exists := r.tools[name]; exists {
		panic("ToolRegistry: a tool named \"" + name + "\" is already registered")
	}
	r.tools[name] = tool
}

// Get returns a tool by name, or nil if not found.
func (r *ToolRegistry) Get(name string) openmultiagent.ToolDefinition {
	return r.tools[name]
}

// List returns all registered tool definitions.
func (r *ToolRegistry) List() []openmultiagent.ToolDefinition {
	result := make([]openmultiagent.ToolDefinition, 0, len(r.tools))
	for _, t := range r.tools {
		result = append(result, t)
	}
	return result
}

// Has returns true when a tool with the given name is registered.
func (r *ToolRegistry) Has(name string) bool {
	_, ok := r.tools[name]
	return ok
}

// Unregister removes a tool by name. No-op if not registered.
func (r *ToolRegistry) Unregister(name string) {
	delete(r.tools, name)
}

// ToToolDefs converts all registered tools to LLMToolDef format used by LLM adapters.
func (r *ToolRegistry) ToToolDefs() []openmultiagent.LLMToolDef {
	result := make([]openmultiagent.LLMToolDef, 0, len(r.tools))
	for _, t := range r.tools {
		result = append(result, openmultiagent.LLMToolDef{
			Name:        t.ToolName(),
			Description: t.ToolDescription(),
			InputSchema: t.ToolInputSchema(),
		})
	}
	return result
}

// ---------------------------------------------------------------------------
// BaseTool — convenience struct for implementing ToolDefinition
// ---------------------------------------------------------------------------

// BaseTool is a convenience struct for creating tools with a function-based execute.
type BaseTool struct {
	Name        string
	Description string
	Schema      map[string]any
	ExecuteFn   func(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error)
}

func (b *BaseTool) ToolName() string                      { return b.Name }
func (b *BaseTool) ToolDescription() string               { return b.Description }
func (b *BaseTool) ToolInputSchema() map[string]any       { return b.Schema }
func (b *BaseTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	return b.ExecuteFn(input, ctx)
}
