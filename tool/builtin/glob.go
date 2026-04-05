// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"os"

	openmultiagent "open-multi-agent"
)

// GlobTool finds files matching a glob pattern, sorted by modification time.
var GlobTool = &globTool{}

type globTool struct{}

func (t *globTool) ToolName() string { return "glob" }
func (t *globTool) ToolDescription() string {
	return `Find files matching a glob pattern (e.g. "**/*.go", "src/**/*.ts").
Returns matching file paths sorted by modification time (newest first).
Use the 'path' parameter to restrict the search to a specific directory.`
}
func (t *globTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pattern": map[string]any{
				"type":        "string",
				"description": "Glob pattern to match files (e.g. **/*.go)",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Directory to search in (defaults to current directory)",
			},
		},
		"required": []string{"pattern"},
	}
}

func (t *globTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	pattern, _ := input["pattern"].(string)
	if pattern == "" {
		return openmultiagent.ToolResult{Data: "error: pattern is required", IsError: true}, nil
	}

	searchPath, _ := input["path"].(string)
	if searchPath == "" {
		searchPath = "."
	}

	// Walk the directory tree, collecting matches
	type fileEntry struct {
		path    string
		modTime time.Time
	}
	var matches []fileEntry

	err := filepath.WalkDir(searchPath, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable dirs
		}
		if d.IsDir() {
			// Skip hidden directories
			if strings.HasPrefix(d.Name(), ".") && d.Name() != "." {
				return filepath.SkipDir
			}
			return nil
		}

		// Make path relative for matching
		rel, err := filepath.Rel(searchPath, p)
		if err != nil {
			rel = p
		}

		matched, err := matchGlob(pattern, rel)
		if err != nil || !matched {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return nil
		}
		matches = append(matches, fileEntry{path: p, modTime: info.ModTime()})
		return nil
	})
	if err != nil {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("error walking %s: %v", searchPath, err), IsError: true}, nil
	}

	// Sort by modification time, newest first
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].modTime.After(matches[j].modTime)
	})

	if len(matches) == 0 {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("No files matched pattern %q in %s", pattern, searchPath)}, nil
	}

	paths := make([]string, len(matches))
	for i, m := range matches {
		paths[i] = m.path
	}

	b, _ := json.Marshal(map[string]any{
		"pattern": pattern,
		"path":    searchPath,
		"count":   len(paths),
		"files":   paths,
	})
	return openmultiagent.ToolResult{Data: string(b)}, nil
}

// matchGlob matches a file path against a glob pattern supporting ** wildcards.
func matchGlob(pattern, name string) (bool, error) {
	// Normalize separators
	pattern = filepath.ToSlash(pattern)
	name = filepath.ToSlash(name)

	// Handle ** by splitting on it and checking each segment
	if !strings.Contains(pattern, "**") {
		return filepath.Match(pattern, name)
	}

	parts := strings.Split(pattern, "**")
	if len(parts) == 2 {
		prefix := strings.TrimSuffix(parts[0], "/")
		suffix := strings.TrimPrefix(parts[1], "/")

		if prefix != "" {
			if !strings.HasPrefix(name, prefix+"/") && name != prefix {
				return false, nil
			}
			name = strings.TrimPrefix(name, prefix+"/")
		}
		if suffix != "" {
			matched, err := filepath.Match(suffix, filepath.Base(name))
			if err != nil {
				return false, err
			}
			if matched {
				return true, nil
			}
			// Also try matching the whole remaining path with suffix
			return filepath.Match("*/"+suffix, name)
		}
		return true, nil
	}

	// Fallback: try standard match
	return filepath.Match(pattern, name)
}
