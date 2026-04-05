// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	openmultiagent "open-multi-agent"
)

// FileWriteTool creates or overwrites a file with the supplied content.
var FileWriteTool openmultiagent.ToolDefinition = &fileWriteTool{}

type fileWriteTool struct{}

func (f *fileWriteTool) ToolName() string { return "file_write" }

func (f *fileWriteTool) ToolDescription() string {
	return "Write content to a file, creating it (and any missing parent directories) if it " +
		"does not already exist, or overwriting it if it does. " +
		"Prefer this tool for creating new files; use file_edit for targeted in-place edits " +
		"of existing files."
}

func (f *fileWriteTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Absolute path to the file to write. The path must be absolute (starting with /).",
			},
			"content": map[string]any{
				"type":        "string",
				"description": "The full content to write to the file.",
			},
		},
		"required": []string{"path", "content"},
	}
}

func (f *fileWriteTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	path, _ := input["path"].(string)
	content, _ := input["content"].(string)

	// Check if file already exists.
	existed := false
	if _, err := os.Stat(path); err == nil {
		existed = true
	}

	// Ensure parent directory exists.
	parentDir := filepath.Dir(path)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("failed to create parent directory %q: %s", parentDir, err.Error()),
			IsError: true,
		}, nil
	}

	// Write the file.
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("failed to write file %q: %s", path, err.Error()),
			IsError: true,
		}, nil
	}

	lineCount := len(strings.Split(content, "\n"))
	byteCount := len([]byte(content))
	action := "Created"
	if existed {
		action = "Updated"
	}
	plural := "s"
	if lineCount == 1 {
		plural = ""
	}

	return openmultiagent.ToolResult{
		Data:    fmt.Sprintf(`%s %q (%d line%s, %d bytes).`, action, path, lineCount, plural, byteCount),
		IsError: false,
	}, nil
}
