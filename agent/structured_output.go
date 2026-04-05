// Package agent provides the agent execution layer for the multi-agent framework.
package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// BuildStructuredOutputInstruction generates a JSON-mode instruction block to
// append to the agent's system prompt.
func BuildStructuredOutputInstruction(schema map[string]any) string {
	schemaJSON, _ := json.MarshalIndent(schema, "", "  ")
	lines := []string{
		"",
		"## Output Format (REQUIRED)",
		"You MUST respond with ONLY valid JSON that conforms to the following JSON Schema.",
		"Do NOT include any text, markdown fences, or explanation outside the JSON object.",
		"Do NOT wrap the JSON in ```json code fences.",
		"",
		"```",
		string(schemaJSON),
		"```",
	}
	return strings.Join(lines, "\n")
}

// ExtractJSON attempts to extract and parse JSON from the agent's raw text output.
//
// Handles in order:
//  1. The output is already valid JSON.
//  2. The output contains a ```json fenced block.
//  3. The output contains a bare JSON object/array.
func ExtractJSON(raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)

	// Case 1: direct parse
	var result any
	if err := json.Unmarshal([]byte(trimmed), &result); err == nil {
		return result, nil
	}

	// Case 2a: ```json fence
	jsonFence := regexp.MustCompile("(?s)```json\\s*(.*?)```")
	if m := jsonFence.FindStringSubmatch(trimmed); len(m) > 1 {
		candidate := strings.TrimSpace(m[1])
		if err := json.Unmarshal([]byte(candidate), &result); err == nil {
			return result, nil
		}
	}

	// Case 2b: bare ``` fence
	bareFence := regexp.MustCompile("(?s)```\\s*(.*?)```")
	if m := bareFence.FindStringSubmatch(trimmed); len(m) > 1 {
		candidate := strings.TrimSpace(m[1])
		if err := json.Unmarshal([]byte(candidate), &result); err == nil {
			return result, nil
		}
	}

	// Case 3: first { to last }
	objStart := strings.Index(trimmed, "{")
	objEnd := strings.LastIndex(trimmed, "}")
	if objStart != -1 && objEnd > objStart {
		if err := json.Unmarshal([]byte(trimmed[objStart:objEnd+1]), &result); err == nil {
			return result, nil
		}
	}

	// Case 3b: first [ to last ]
	arrStart := strings.Index(trimmed, "[")
	arrEnd := strings.LastIndex(trimmed, "]")
	if arrStart != -1 && arrEnd > arrStart {
		if err := json.Unmarshal([]byte(trimmed[arrStart:arrEnd+1]), &result); err == nil {
			return result, nil
		}
	}

	cutoff := trimmed
	if len(cutoff) > 100 {
		cutoff = cutoff[:100]
	}
	return nil, fmt.Errorf("failed to extract JSON from output. Raw output begins with: %q", cutoff)
}

// ValidateOutput validates a parsed JSON value against a JSON Schema.
// Currently performs a basic check that the data is non-nil; a full JSON Schema
// validator can be plugged in here when needed.
func ValidateOutput(schema map[string]any, data any) (any, error) {
	if data == nil {
		return nil, fmt.Errorf("output validation failed: data is nil")
	}
	// Basic type check: if schema has "type": "object", verify data is a map.
	if schemaType, ok := schema["type"].(string); ok {
		switch schemaType {
		case "object":
			if _, ok := data.(map[string]any); !ok {
				return nil, fmt.Errorf("output validation failed: expected object, got %T", data)
			}
		case "array":
			if _, ok := data.([]any); !ok {
				return nil, fmt.Errorf("output validation failed: expected array, got %T", data)
			}
		}
	}
	return data, nil
}
