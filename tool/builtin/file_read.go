// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"fmt"
	"os"
	"strings"

	openmultiagent "open-multi-agent"
)

// FileReadTool reads a file and returns its contents with 1-based line numbers.
var FileReadTool openmultiagent.ToolDefinition = &fileReadTool{}

type fileReadTool struct{}

func (f *fileReadTool) ToolName() string { return "file_read" }

func (f *fileReadTool) ToolDescription() string {
	return "Read the contents of a file from disk. " +
		`Returns the file contents with line numbers prefixed in the format "N\t<line>". ` +
		"Use `offset` and `limit` to read large files in chunks without loading the " +
		"entire file into the context window."
}

func (f *fileReadTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Absolute path to the file to read.",
			},
			"offset": map[string]any{
				"type":        "integer",
				"description": "1-based line number to start reading from. When omitted the file is read from the beginning.",
			},
			"limit": map[string]any{
				"type":        "integer",
				"description": "Maximum number of lines to return. When omitted all lines from offset to the end are returned.",
			},
		},
		"required": []string{"path"},
	}
}

func (f *fileReadTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	path, _ := input["path"].(string)

	raw, err := os.ReadFile(path)
	if err != nil {
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("could not read file %q: %s", path, err.Error()),
			IsError: true,
		}, nil
	}

	content := string(raw)
	lines := strings.Split(content, "\n")

	// Remove trailing empty string from trailing newline
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	totalLines := len(lines)

	// Apply offset (1-based → 0-based)
	startIndex := 0
	if off, ok := input["offset"].(float64); ok {
		startIndex = int(off) - 1
		if startIndex < 0 {
			startIndex = 0
		}
	}

	if startIndex >= totalLines && totalLines > 0 {
		plural := "s"
		if totalLines == 1 {
			plural = ""
		}
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("file %q has %d line%s but offset %d is beyond the end", path, totalLines, plural, startIndex+1),
			IsError: true,
		}, nil
	}

	endIndex := totalLines
	if lim, ok := input["limit"].(float64); ok {
		candidate := startIndex + int(lim)
		if candidate < endIndex {
			endIndex = candidate
		}
	}

	slice := lines[startIndex:endIndex]

	// Build line-numbered output (1-based)
	var sb strings.Builder
	for i, line := range slice {
		fmt.Fprintf(&sb, "%d\t%s\n", startIndex+i+1, line)
	}

	meta := ""
	if endIndex < totalLines {
		meta = fmt.Sprintf("\n\n(showing lines %d–%d of %d)", startIndex+1, endIndex, totalLines)
	}

	result := strings.TrimRight(sb.String(), "\n") + meta
	return openmultiagent.ToolResult{Data: result, IsError: false}, nil
}
