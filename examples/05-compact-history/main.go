// Example 05 — Compact History
//
// Demonstrates the conversation compaction feature. When an agent's message
// history grows large, CompactMessages() collapses older messages into a
// summary system message, keeping the recent context and staying within the
// token budget.
//
// Run:
//
//	go run ./examples/05-compact-history/
//
// No API key required — this example runs entirely locally.
package main

import (
	"fmt"

	openmultiagent "open-multi-agent"
	"open-multi-agent/utils"
)

func main() {
	// Build a fake long conversation history.
	messages := buildFakeHistory(50)

	cfg := utils.DefaultCompactionConfig()
	cfg.PreserveRecentMessages = 6
	cfg.MaxEstimatedTokens = 500 // low threshold to trigger compaction easily

	fmt.Printf("Original history: %d messages, ~%d estimated tokens\n",
		len(messages), utils.EstimateTokens(messages))

	shouldCompact := utils.ShouldCompact(messages, cfg)
	fmt.Printf("Should compact:   %v\n\n", shouldCompact)

	if shouldCompact {
		result := utils.CompactMessages(messages, cfg)
		fmt.Printf("Compacted history: %d messages (removed %d)\n",
			len(result.CompactedMessages), result.RemovedMessageCount)
		fmt.Printf("After compaction:  ~%d estimated tokens\n\n",
			utils.EstimateTokens(result.CompactedMessages))

		fmt.Println("=== Compaction Summary ===")
		fmt.Println(result.FormattedSummary)
		fmt.Println()

		// Show the resulting messages.
		fmt.Printf("=== Compacted Messages (%d) ===\n", len(result.CompactedMessages))
		for i, msg := range result.CompactedMessages {
			preview := messagePreview(msg)
			fmt.Printf("  [%d] role=%-10s  %s\n", i, msg.Role, preview)
		}
	}
}

// buildFakeHistory creates a synthetic conversation with tool use.
func buildFakeHistory(n int) []openmultiagent.LLMMessage {
	msgs := make([]openmultiagent.LLMMessage, 0, n*2)
	for i := 0; i < n; i++ {
		// User turn
		msgs = append(msgs, openmultiagent.LLMMessage{
			Role: "user",
			Content: []openmultiagent.ContentBlock{
				openmultiagent.NewTextContent(
					fmt.Sprintf("Please read the file /tmp/data_%02d.json and summarize its contents.", i),
				),
			},
		})
		// Assistant turn with tool use
		toolID := fmt.Sprintf("tool_use_%02d", i)
		msgs = append(msgs, openmultiagent.LLMMessage{
			Role: "assistant",
			Content: []openmultiagent.ContentBlock{
				openmultiagent.NewTextContent("I'll read that file for you."),
				openmultiagent.NewToolUseContent(toolID, "file_read", map[string]any{
					"path": fmt.Sprintf("/tmp/data_%02d.json", i),
				}),
			},
		})
		// Tool result
		msgs = append(msgs, openmultiagent.LLMMessage{
			Role: "user",
			Content: []openmultiagent.ContentBlock{
				openmultiagent.NewToolResultContent(toolID,
					fmt.Sprintf(`{"id":%d,"value":"sample data %d","status":"active"}`, i, i),
					false,
				),
			},
		})
	}
	return msgs
}

func messagePreview(msg openmultiagent.LLMMessage) string {
	for _, b := range msg.Content {
		if b.Type == openmultiagent.ContentBlockText && b.Text != nil {
			text := b.Text.Text
			if len(text) > 80 {
				text = text[:80] + "…"
			}
			return text
		}
	}
	return fmt.Sprintf("[%d content blocks]", len(msg.Content))
}
