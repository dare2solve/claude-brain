// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	openmultiagent "open-multi-agent"
)

const defaultMaxResults = 100

var skipDirs = map[string]bool{
	".git": true, ".svn": true, ".hg": true, "node_modules": true,
	".next": true, "dist": true, "build": true,
}

// GrepTool searches for a regex pattern in files.
// Prefers ripgrep when available; falls back to a pure Go recursive implementation.
var GrepTool openmultiagent.ToolDefinition = &grepTool{}

type grepTool struct{}

func (g *grepTool) ToolName() string { return "grep" }

func (g *grepTool) ToolDescription() string {
	return "Search for a regular-expression pattern in one or more files. " +
		"Returns matching lines with their file paths and 1-based line numbers. " +
		"Use the `glob` parameter to restrict the search to specific file types " +
		"(e.g. \"*.ts\"). " +
		"Results are capped by `maxResults` to keep the response manageable."
}

func (g *grepTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pattern": map[string]any{
				"type":        "string",
				"description": "Regular expression pattern to search for in file contents.",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Directory or file path to search in. Defaults to the current working directory.",
			},
			"glob": map[string]any{
				"type":        "string",
				"description": `Glob pattern to filter which files are searched (e.g. "*.ts", "**/*.json").`,
			},
			"maxResults": map[string]any{
				"type":        "integer",
				"description": fmt.Sprintf("Maximum number of matching lines to return. Defaults to %d.", defaultMaxResults),
			},
		},
		"required": []string{"pattern"},
	}
}

func (g *grepTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	pattern, _ := input["pattern"].(string)
	searchPath, _ := input["path"].(string)
	if searchPath == "" {
		var err error
		searchPath, err = os.Getwd()
		if err != nil {
			searchPath = "."
		}
	}
	glob, _ := input["glob"].(string)
	maxResults := defaultMaxResults
	if mr, ok := input["maxResults"].(float64); ok {
		maxResults = int(mr)
	}

	// Validate regex.
	if _, err := regexp.Compile(pattern); err != nil {
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("invalid regular expression: %q", pattern),
			IsError: true,
		}, nil
	}

	// Try ripgrep first.
	if isRipgrepAvailable() {
		return runRipgrep(pattern, searchPath, glob, maxResults)
	}
	return runGoSearch(pattern, searchPath, glob, maxResults)
}

// ---------------------------------------------------------------------------
// ripgrep path
// ---------------------------------------------------------------------------

var rgAvailable *bool

func isRipgrepAvailable() bool {
	if rgAvailable != nil {
		return *rgAvailable
	}
	_, err := exec.LookPath("rg")
	avail := err == nil
	rgAvailable = &avail
	return avail
}

func runRipgrep(pattern, searchPath, glob string, maxResults int) (openmultiagent.ToolResult, error) {
	args := []string{
		"--line-number", "--no-heading", "--color=never",
		fmt.Sprintf("--max-count=%d", maxResults),
	}
	if glob != "" {
		args = append(args, "--glob", glob)
	}
	args = append(args, "--", pattern, searchPath)

	var stdout, stderr bytes.Buffer
	cmd := exec.Command("rg", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
	}

	// rg exit code 1 = no matches (not an error)
	if exitCode != 0 && exitCode != 1 {
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("ripgrep failed (exit %d): %s", exitCode, stderr.String()),
			IsError: true,
		}, nil
	}

	output := strings.TrimRight(stdout.String(), "\n")
	if output == "" {
		return openmultiagent.ToolResult{Data: "No matches found.", IsError: false}, nil
	}
	return openmultiagent.ToolResult{Data: output, IsError: false}, nil
}

// ---------------------------------------------------------------------------
// Go fallback search
// ---------------------------------------------------------------------------

type matchLine struct {
	file       string
	lineNumber int
	text       string
}

func runGoSearch(pattern, searchPath, glob string, maxResults int) (openmultiagent.ToolResult, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("invalid regex: %s", err), IsError: true}, nil
	}

	info, err := os.Stat(searchPath)
	if err != nil {
		return openmultiagent.ToolResult{
			Data:    fmt.Sprintf("cannot access path %q: %s", searchPath, err),
			IsError: true,
		}, nil
	}

	var files []string
	if info.IsDir() {
		files, err = collectFiles(searchPath, glob)
		if err != nil {
			return openmultiagent.ToolResult{Data: err.Error(), IsError: true}, nil
		}
	} else {
		files = []string{searchPath}
	}

	var matches []matchLine
	cwd, _ := os.Getwd()

	for _, file := range files {
		if len(matches) >= maxResults {
			break
		}
		content, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		lines := strings.Split(string(content), "\n")
		relPath, err := filepath.Rel(cwd, file)
		if err != nil {
			relPath = file
		}
		for i, line := range lines {
			if len(matches) >= maxResults {
				break
			}
			if re.MatchString(line) {
				matches = append(matches, matchLine{file: relPath, lineNumber: i + 1, text: line})
			}
		}
	}

	if len(matches) == 0 {
		return openmultiagent.ToolResult{Data: "No matches found.", IsError: false}, nil
	}

	var sb strings.Builder
	for _, m := range matches {
		fmt.Fprintf(&sb, "%s:%d:%s\n", m.file, m.lineNumber, m.text)
	}
	result := strings.TrimRight(sb.String(), "\n")
	if len(matches) >= maxResults {
		result += fmt.Sprintf("\n\n(results capped at %d; use maxResults to raise the limit)", maxResults)
	}
	return openmultiagent.ToolResult{Data: result, IsError: false}, nil
}

func collectFiles(dir, glob string) ([]string, error) {
	var results []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if glob == "" || matchesGlob(d.Name(), glob) {
			results = append(results, path)
		}
		return nil
	})
	return results, err
}

func matchesGlob(filename, glob string) bool {
	pattern := glob
	if strings.HasPrefix(pattern, "**/") {
		pattern = pattern[3:]
	}
	matched, err := filepath.Match(pattern, filename)
	if err != nil {
		return false
	}
	return matched
}
