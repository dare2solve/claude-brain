// Package utils provides shared utilities for the multi-agent framework.
package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ClaudeMDFilenames is the ordered list of filenames searched during discovery.
var ClaudeMDFilenames = []string{"CLAUDE.md", "claude.md", ".claude.md"}

// DiscoverClaudeMD walks from startDir upward toward the filesystem root,
// collecting every CLAUDE.md it finds along the way. Files closer to the root
// are returned first so that inner (more specific) files can override them.
//
// It also checks the user home directory (~/.claude/CLAUDE.md) for global
// instructions, which is prepended before project-level files.
func DiscoverClaudeMD(startDir string) ([]string, error) {
	abs, err := filepath.Abs(startDir)
	if err != nil {
		return nil, err
	}

	var found []string

	// Walk upward from startDir to root.
	dir := abs
	for {
		for _, name := range ClaudeMDFilenames {
			candidate := filepath.Join(dir, name)
			if _, err := os.Stat(candidate); err == nil {
				found = append(found, candidate)
				break // only one match per directory level
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break // reached filesystem root
		}
		dir = parent
	}

	// Reverse so root-level files come first (lowest priority).
	for i, j := 0, len(found)-1; i < j; i, j = i+1, j-1 {
		found[i], found[j] = found[j], found[i]
	}

	// Prepend global user instructions if present.
	if home, err := os.UserHomeDir(); err == nil {
		global := filepath.Join(home, ".claude", "CLAUDE.md")
		if _, err := os.Stat(global); err == nil {
			found = append([]string{global}, found...)
		}
	}

	return found, nil
}

// LoadClaudeMD reads all CLAUDE.md files in the given list and concatenates them
// into a single string, separated by section headers.
func LoadClaudeMD(paths []string) (string, error) {
	var parts []string
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("claudemd: read %s: %w", p, err)
		}
		parts = append(parts, fmt.Sprintf("<!-- %s -->\n%s", p, strings.TrimSpace(string(b))))
	}
	return strings.Join(parts, "\n\n"), nil
}

// InjectClaudeMD discovers CLAUDE.md files starting from startDir and prepends
// their contents to the given system prompt. If no CLAUDE.md files are found the
// original system prompt is returned unchanged.
func InjectClaudeMD(startDir, systemPrompt string) (string, error) {
	paths, err := DiscoverClaudeMD(startDir)
	if err != nil {
		return systemPrompt, err
	}
	if len(paths) == 0 {
		return systemPrompt, nil
	}

	instructions, err := LoadClaudeMD(paths)
	if err != nil {
		return systemPrompt, err
	}

	var sb strings.Builder
	sb.WriteString("# Project Instructions\n\n")
	sb.WriteString(instructions)
	if systemPrompt != "" {
		sb.WriteString("\n\n# Agent Instructions\n\n")
		sb.WriteString(systemPrompt)
	}
	return sb.String(), nil
}
