// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"fmt"
	"os"
	"strings"

	openmultiagent "open-multi-agent"
)

// FileEditTool performs a targeted string replacement inside an existing file.
var FileEditTool openmultiagent.ToolDefinition = &fileEditTool{}

type fileEditTool struct{}

func (f *fileEditTool) ToolName() string { return "file_edit" }

func (f *fileEditTool) ToolDescription() string {
	return "Edit a file by replacing a specific string with new content. " +
		"The `old_string` must appear verbatim in the file. " +
		"By default the tool errors if `old_string` appears more than once — " +
		"use `replace_all: true` to replace every occurrence. " +
		"Use file_write when you need to create a new file or rewrite it entirely."
}

func (f *fileEditTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Absolute path to the file to edit.",
			},
			"old_string": map[string]any{
				"type":        "string",
				"description": "The exact string to find and replace. Must match character-for-character including whitespace and newlines.",
			},
			"new_string": map[string]any{
				"type":        "string",
				"description": "The replacement string that will be inserted in place of `old_string`.",
			},
			"replace_all": map[string]any{
				"type":        "boolean",
				"description": "When true, replace every occurrence of `old_string` instead of requiring it to be unique. Defaults to false.",
			},
		},
		"required": []string{"path", "old_string", "new_string"},
	}
}

func (f *fileEditTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	path, _ := input["path"].(string)
	oldString, _ := input["old_string"].(string)
	newString, _ := input["new_string"].(string)
	replaceAll, _ := input["replace_all"].(bool)

	raw, err := os.ReadFile(path)
	if err != nil {
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("could not read %q: %s", path, err.Error()),
			IsError: true,
		}, nil
	}
	original := string(raw)

	occurrences := countOccurrences(original, oldString)
	if occurrences == 0 {
		return openmultiagent.ToolResult{
			Data: fmt.Sprintf("the string to replace was not found in %q.\n"+
				"Make sure `old_string` matches the file contents exactly, "+
				"including indentation and line endings.", path),
			IsError: true,
		}, nil
	}

	if occurrences > 1 && !replaceAll {
		return openmultiagent.ToolResult{
			Data: fmt.Sprintf("`old_string` appears %d times in %q. "+
				"Provide a more specific string to uniquely identify the section you want "+
				"to replace, or set `replace_all: true` to replace every occurrence.", occurrences, path),
			IsError: true,
		}, nil
	}

	var updated string
	if replaceAll {
		updated = strings.ReplaceAll(original, oldString, newString)
	} else {
		updated = strings.Replace(original, oldString, newString, 1)
	}

	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("failed to write %q: %s", path, err.Error()),
			IsError: true,
		}, nil
	}

	replacedCount := 1
	if replaceAll {
		replacedCount = occurrences
	}
	plural := "s"
	if replacedCount == 1 {
		plural = ""
	}
	return openmultiagent.ToolResult{
		Data:    fmt.Sprintf("replaced %d occurrence%s in %q.", replacedCount, plural, path),
		IsError: false,
	}, nil
}

func countOccurrences(haystack, needle string) int {
	if needle == "" {
		return 0
	}
	count := 0
	pos := 0
	for {
		idx := strings.Index(haystack[pos:], needle)
		if idx == -1 {
			break
		}
		count++
		pos += idx + len(needle)
	}
	return count
}
