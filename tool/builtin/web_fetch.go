// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	openmultiagent "open-multi-agent"
)

// WebFetchTool fetches content from a URL and returns it as text.
var WebFetchTool = &webFetchTool{}

type webFetchTool struct{}

func (t *webFetchTool) ToolName() string { return "web_fetch" }
func (t *webFetchTool) ToolDescription() string {
	return `Fetch the content of a URL and return it as text.
Useful for reading documentation, APIs, or any web content.
The response body is returned as-is (HTML, JSON, plain text, etc.).
Optionally set a timeout in seconds (default: 30).`
}
func (t *webFetchTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{
				"type":        "string",
				"description": "The URL to fetch",
			},
			"timeout_seconds": map[string]any{
				"type":        "number",
				"description": "Request timeout in seconds (default: 30)",
			},
			"headers": map[string]any{
				"type":        "object",
				"description": "Optional HTTP headers to include",
				"additionalProperties": map[string]any{"type": "string"},
			},
		},
		"required": []string{"url"},
	}
}

func (t *webFetchTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	url, _ := input["url"].(string)
	if url == "" {
		return openmultiagent.ToolResult{Data: "error: url is required", IsError: true}, nil
	}

	timeoutSec := 30.0
	if v, ok := input["timeout_seconds"].(float64); ok && v > 0 {
		timeoutSec = v
	}

	client := &http.Client{Timeout: time.Duration(timeoutSec * float64(time.Second))}

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("error creating request: %v", err), IsError: true}, nil
	}

	req.Header.Set("User-Agent", "open-multi-agent/1.0")

	if headers, ok := input["headers"].(map[string]any); ok {
		for k, v := range headers {
			if s, ok := v.(string); ok {
				req.Header.Set(k, s)
			}
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("error fetching %s: %v", url, err), IsError: true}, nil
	}
	defer resp.Body.Close()

	// Limit response to 1MB to avoid overwhelming the context
	const maxBytes = 1 << 20 // 1MB
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("error reading response: %v", err), IsError: true}, nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("URL: %s\nStatus: %d %s\nContent-Type: %s\n\n",
		url, resp.StatusCode, resp.Status, resp.Header.Get("Content-Type")))
	sb.Write(body)

	if resp.StatusCode >= 400 {
		return openmultiagent.ToolResult{Data: sb.String(), IsError: true}, nil
	}
	return openmultiagent.ToolResult{Data: sb.String()}, nil
}
