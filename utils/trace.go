// Package utils provides shared utilities for the multi-agent framework.
package utils

import (
	"github.com/google/uuid"
)

// EmitTrace safely calls fn with event, swallowing any panic so a broken
// subscriber never crashes agent execution.
func EmitTrace[T any](fn func(event T), event T) {
	if fn == nil {
		return
	}
	defer func() { recover() }() // swallow panics from callbacks
	fn(event)
}

// GenerateRunID generates a unique run ID for trace correlation.
func GenerateRunID() string {
	return uuid.New().String()
}
