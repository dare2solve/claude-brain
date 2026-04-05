// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	openmultiagent "open-multi-agent"
	"open-multi-agent/tool"
)

// BuiltInTools is the ordered list of all built-in tools.
var BuiltInTools = []openmultiagent.ToolDefinition{
	BashTool,
	FileReadTool,
	FileWriteTool,
	FileEditTool,
	GrepTool,
	GlobTool,
	WebFetchTool,
	TodoWriteTool,
	TodoReadTool,
	AskUserQuestionTool,
}

// RegisterBuiltInTools registers all built-in tools with the given registry.
func RegisterBuiltInTools(registry *tool.ToolRegistry) {
	for _, t := range BuiltInTools {
		registry.Register(t)
	}
}
