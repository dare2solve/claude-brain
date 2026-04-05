// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	openmultiagent "open-multi-agent"
)

const defaultTimeoutMs = 30_000

// BashTool executes a bash command and returns stdout + stderr.
var BashTool openmultiagent.ToolDefinition = &bashTool{}

type bashTool struct{}

func (b *bashTool) ToolName() string { return "bash" }

func (b *bashTool) ToolDescription() string {
	return "Execute a bash command and return its stdout and stderr. " +
		"Use this for file system operations, running scripts, installing packages, " +
		"and any task that requires shell access. " +
		"The command runs in a non-interactive shell (bash -c). " +
		"Long-running commands should use the timeout parameter."
}

func (b *bashTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{
				"type":        "string",
				"description": "The bash command to execute.",
			},
			"timeout": map[string]any{
				"type":        "number",
				"description": fmt.Sprintf("Timeout in milliseconds before the command is forcibly killed. Defaults to %d ms.", defaultTimeoutMs),
			},
			"cwd": map[string]any{
				"type":        "string",
				"description": "Working directory in which to run the command.",
			},
		},
		"required": []string{"command"},
	}
}

func (b *bashTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	command, _ := input["command"].(string)
	timeoutMs := defaultTimeoutMs
	if t, ok := input["timeout"].(float64); ok {
		timeoutMs = int(t)
	}
	cwd, _ := input["cwd"].(string)

	deadline := time.Duration(timeoutMs) * time.Millisecond
	cmdCtx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "bash", "-c", command)
	if cwd != "" {
		cmd.Dir = cwd
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
			if exitCode == -1 {
				// killed by signal (timeout)
				exitCode = 124
			}
		} else {
			return openmultiagent.ToolResult{
				Data:    fmt.Sprintf("command failed to start: %s", err.Error()),
				IsError: true,
			}, nil
		}
	}

	combined := buildOutput(stdout.String(), stderr.String(), exitCode)
	return openmultiagent.ToolResult{
		Data:    combined,
		IsError: exitCode != 0,
	}, nil
}

func buildOutput(stdout, stderr string, exitCode int) string {
	var parts []string

	if stdout != "" {
		parts = append(parts, stdout)
	}
	if stderr != "" {
		if stdout != "" {
			parts = append(parts, "--- stderr ---\n"+stderr)
		} else {
			parts = append(parts, stderr)
		}
	}

	if len(parts) == 0 {
		if exitCode == 0 {
			return "(command completed with no output)"
		}
		return fmt.Sprintf("(command exited with code %d, no output)", exitCode)
	}

	result := strings.Join(parts, "\n")
	if exitCode != 0 {
		result += fmt.Sprintf("\n(exit code: %d)", exitCode)
	}
	return result
}
