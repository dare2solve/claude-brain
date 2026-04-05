// Package utils provides shared utilities for the multi-agent framework.
package utils

import (
	"fmt"
	"path/filepath"
	"strings"

	openmultiagent "open-multi-agent"
)

// ---------------------------------------------------------------------------
// Compaction constants
// ---------------------------------------------------------------------------

const (
	CompactContinuationPreamble    = "This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\n"
	CompactRecentMessagesNote      = "Recent messages are preserved verbatim."
	CompactDirectResumeInstruction = "Continue the conversation from where it left off without asking the user any further questions. Resume directly — do not acknowledge the summary, do not recap what was happening, and do not preface with continuation text."
)

// ---------------------------------------------------------------------------
// Config
// ---------------------------------------------------------------------------

// CompactionConfig controls when and how conversation history is compacted.
type CompactionConfig struct {
	// PreserveRecentMessages is the number of recent messages to keep verbatim.
	PreserveRecentMessages int
	// MaxEstimatedTokens triggers compaction when the estimated token count exceeds this value.
	MaxEstimatedTokens int
}

// DefaultCompactionConfig returns the default compaction settings.
func DefaultCompactionConfig() CompactionConfig {
	return CompactionConfig{
		PreserveRecentMessages: 4,
		MaxEstimatedTokens:     10_000,
	}
}

// ---------------------------------------------------------------------------
// Result
// ---------------------------------------------------------------------------

// CompactionResult holds the output of a compaction pass.
type CompactionResult struct {
	// Summary is the raw summary text.
	Summary string
	// FormattedSummary is the human-readable summary.
	FormattedSummary string
	// CompactedMessages is the resulting (shorter) message history.
	CompactedMessages []openmultiagent.LLMMessage
	// RemovedMessageCount is how many messages were collapsed.
	RemovedMessageCount int
}

// ---------------------------------------------------------------------------
// Token estimation
// ---------------------------------------------------------------------------

// EstimateTokens estimates the token count for a slice of messages.
func EstimateTokens(messages []openmultiagent.LLMMessage) int {
	total := 0
	for _, msg := range messages {
		total += estimateMessageTokens(msg)
	}
	return total
}

func estimateMessageTokens(msg openmultiagent.LLMMessage) int {
	total := 0
	for _, b := range msg.Content {
		switch b.Type {
		case openmultiagent.ContentBlockText:
			if b.Text != nil {
				total += len(b.Text.Text)/4 + 1
			}
		case openmultiagent.ContentBlockToolUse:
			if b.ToolUse != nil {
				total += (len(b.ToolUse.Name) + len(fmt.Sprintf("%v", b.ToolUse.Input))) / 4 + 1
			}
		case openmultiagent.ContentBlockToolResult:
			if b.ToolResult != nil {
				total += len(b.ToolResult.Content)/4 + 1
			}
		}
	}
	return total
}

// ---------------------------------------------------------------------------
// ShouldCompact
// ---------------------------------------------------------------------------

// ShouldCompact reports whether the message history should be compacted.
func ShouldCompact(messages []openmultiagent.LLMMessage, cfg CompactionConfig) bool {
	start := compactedPrefixLen(messages)
	compactable := messages[start:]
	if len(compactable) <= cfg.PreserveRecentMessages {
		return false
	}
	tokens := 0
	for _, msg := range compactable {
		tokens += estimateMessageTokens(msg)
	}
	return tokens >= cfg.MaxEstimatedTokens
}

// ---------------------------------------------------------------------------
// CompactMessages
// ---------------------------------------------------------------------------

// CompactMessages collapses older messages into a summary system message.
// The result's CompactedMessages can replace the existing message history.
func CompactMessages(messages []openmultiagent.LLMMessage, cfg CompactionConfig) CompactionResult {
	if !ShouldCompact(messages, cfg) {
		return CompactionResult{CompactedMessages: messages}
	}

	existingSummary := existingCompactedSummary(messages)
	prefixLen := 0
	if existingSummary != "" {
		prefixLen = 1
	}

	keepFrom := len(messages) - cfg.PreserveRecentMessages
	if keepFrom < prefixLen {
		keepFrom = prefixLen
	}

	removed := messages[prefixLen:keepFrom]
	preserved := messages[keepFrom:]

	newSummary := mergeCompactSummaries(existingSummary, summarizeMessages(removed))
	formatted := FormatCompactSummary(newSummary)
	continuation := GetCompactContinuationMessage(newSummary, true, len(preserved) > 0)

	compacted := make([]openmultiagent.LLMMessage, 0, 1+len(preserved))
	compacted = append(compacted, openmultiagent.LLMMessage{
		Role:    "system",
		Content: []openmultiagent.ContentBlock{openmultiagent.NewTextContent(continuation)},
	})
	compacted = append(compacted, preserved...)

	return CompactionResult{
		Summary:             newSummary,
		FormattedSummary:    formatted,
		CompactedMessages:   compacted,
		RemovedMessageCount: len(removed),
	}
}

// ---------------------------------------------------------------------------
// Formatting helpers (public)
// ---------------------------------------------------------------------------

// FormatCompactSummary strips analysis tags and formats the summary block.
func FormatCompactSummary(summary string) string {
	without := stripTagBlock(summary, "analysis")
	if content := extractTagBlock(without, "summary"); content != "" {
		replaced := strings.Replace(without,
			fmt.Sprintf("<summary>%s</summary>", content),
			fmt.Sprintf("Summary:\n%s", strings.TrimSpace(content)),
			1)
		return strings.TrimSpace(collapseBlankLines(replaced))
	}
	return strings.TrimSpace(collapseBlankLines(without))
}

// GetCompactContinuationMessage builds the system message for a compacted session.
func GetCompactContinuationMessage(summary string, suppressFollowUp, recentPreserved bool) string {
	base := CompactContinuationPreamble + FormatCompactSummary(summary)
	if recentPreserved {
		base += "\n\n" + CompactRecentMessagesNote
	}
	if suppressFollowUp {
		base += "\n" + CompactDirectResumeInstruction
	}
	return base
}

// ---------------------------------------------------------------------------
// Internal summarization helpers
// ---------------------------------------------------------------------------

func summarizeMessages(messages []openmultiagent.LLMMessage) string {
	userCount, assistantCount := 0, 0
	seen := map[string]bool{}
	var toolNames []string

	for _, msg := range messages {
		switch msg.Role {
		case "user":
			userCount++
		case "assistant":
			assistantCount++
		}
		for _, b := range msg.Content {
			name := ""
			if b.Type == openmultiagent.ContentBlockToolUse && b.ToolUse != nil {
				name = b.ToolUse.Name
			}
			if name != "" && !seen[name] {
				seen[name] = true
				toolNames = append(toolNames, name)
			}
		}
	}

	lines := []string{
		"<summary>",
		"Conversation summary:",
		fmt.Sprintf("- Scope: %d earlier messages compacted (user=%d, assistant=%d).",
			len(messages), userCount, assistantCount),
	}
	if len(toolNames) > 0 {
		lines = append(lines, fmt.Sprintf("- Tools mentioned: %s.", strings.Join(toolNames, ", ")))
	}

	recent := collectRecentUserTexts(messages, 3)
	if len(recent) > 0 {
		lines = append(lines, "- Recent user requests:")
		for _, r := range recent {
			lines = append(lines, "  - "+r)
		}
	}

	keyFiles := collectKeyFiles(messages)
	if len(keyFiles) > 0 {
		lines = append(lines, fmt.Sprintf("- Key files referenced: %s.", strings.Join(keyFiles, ", ")))
	}

	if current := inferCurrentWork(messages); current != "" {
		lines = append(lines, "- Current work: "+current)
	}

	lines = append(lines, "- Key timeline:")
	for _, msg := range messages {
		content := ""
		for _, b := range msg.Content {
			content += summarizeBlock(b) + " | "
		}
		content = strings.TrimSuffix(content, " | ")
		lines = append(lines, fmt.Sprintf("  - %s: %s", msg.Role, content))
	}
	lines = append(lines, "</summary>")
	return strings.Join(lines, "\n")
}

func mergeCompactSummaries(existing, newSummary string) string {
	if existing == "" {
		return newSummary
	}
	prevHighlights := extractSummaryHighlights(existing)
	newFormatted := FormatCompactSummary(newSummary)
	newHighlights := extractSummaryHighlights(newFormatted)
	newTimeline := extractSummaryTimeline(newFormatted)

	lines := []string{"<summary>", "Conversation summary:"}
	if len(prevHighlights) > 0 {
		lines = append(lines, "- Previously compacted context:")
		for _, l := range prevHighlights {
			lines = append(lines, "  "+l)
		}
	}
	if len(newHighlights) > 0 {
		lines = append(lines, "- Newly compacted context:")
		for _, l := range newHighlights {
			lines = append(lines, "  "+l)
		}
	}
	if len(newTimeline) > 0 {
		lines = append(lines, "- Key timeline:")
		for _, l := range newTimeline {
			lines = append(lines, "  "+l)
		}
	}
	lines = append(lines, "</summary>")
	return strings.Join(lines, "\n")
}

func summarizeBlock(b openmultiagent.ContentBlock) string {
	var raw string
	switch b.Type {
	case openmultiagent.ContentBlockText:
		if b.Text != nil {
			raw = b.Text.Text
		}
	case openmultiagent.ContentBlockToolUse:
		if b.ToolUse != nil {
			raw = fmt.Sprintf("tool_use %s(%v)", b.ToolUse.Name, b.ToolUse.Input)
		}
	case openmultiagent.ContentBlockToolResult:
		if b.ToolResult != nil {
			prefix := ""
			if b.ToolResult.IsError {
				prefix = "error "
			}
			raw = fmt.Sprintf("tool_result: %s%s", prefix, b.ToolResult.Content)
		}
	}
	return truncateSummary(raw, 160)
}

func collectRecentUserTexts(messages []openmultiagent.LLMMessage, limit int) []string {
	var result []string
	for i := len(messages) - 1; i >= 0 && len(result) < limit; i-- {
		msg := messages[i]
		if msg.Role != "user" {
			continue
		}
		if text := firstTextContent(msg); text != "" {
			result = append([]string{truncateSummary(text, 160)}, result...)
		}
	}
	return result
}

func collectKeyFiles(messages []openmultiagent.LLMMessage) []string {
	seen := map[string]bool{}
	var files []string
	for _, msg := range messages {
		for _, b := range msg.Content {
			var content string
			switch b.Type {
			case openmultiagent.ContentBlockText:
				if b.Text != nil {
					content = b.Text.Text
				}
			case openmultiagent.ContentBlockToolUse:
				if b.ToolUse != nil {
					content = fmt.Sprintf("%v", b.ToolUse.Input)
				}
			case openmultiagent.ContentBlockToolResult:
				if b.ToolResult != nil {
					content = b.ToolResult.Content
				}
			}
			for _, f := range extractFileCandidates(content) {
				if !seen[f] {
					seen[f] = true
					files = append(files, f)
				}
			}
		}
	}
	if len(files) > 8 {
		files = files[:8]
	}
	return files
}

func extractFileCandidates(content string) []string {
	var result []string
	for _, token := range strings.Fields(content) {
		candidate := strings.Trim(token, `,.;:)('"` + "`")
		if strings.Contains(candidate, "/") && hasInterestingExtension(candidate) {
			result = append(result, candidate)
		}
	}
	return result
}

func hasInterestingExtension(path string) bool {
	ext := strings.TrimPrefix(filepath.Ext(path), ".")
	for _, e := range []string{"rs", "ts", "tsx", "js", "json", "md", "go", "py"} {
		if strings.EqualFold(ext, e) {
			return true
		}
	}
	return false
}

func inferCurrentWork(messages []openmultiagent.LLMMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if text := firstTextContent(messages[i]); strings.TrimSpace(text) != "" {
			return truncateSummary(text, 200)
		}
	}
	return ""
}

func firstTextContent(msg openmultiagent.LLMMessage) string {
	for _, b := range msg.Content {
		if b.Type == openmultiagent.ContentBlockText && b.Text != nil && strings.TrimSpace(b.Text.Text) != "" {
			return b.Text.Text
		}
	}
	return ""
}

func truncateSummary(content string, maxChars int) string {
	runes := []rune(content)
	if len(runes) <= maxChars {
		return content
	}
	return string(runes[:maxChars]) + "…"
}

func compactedPrefixLen(messages []openmultiagent.LLMMessage) int {
	if existingCompactedSummary(messages) != "" {
		return 1
	}
	return 0
}

func existingCompactedSummary(messages []openmultiagent.LLMMessage) string {
	if len(messages) == 0 {
		return ""
	}
	first := messages[0]
	if first.Role != "system" {
		return ""
	}
	text := firstTextContent(first)
	rest, ok := strings.CutPrefix(text, CompactContinuationPreamble)
	if !ok {
		return ""
	}
	rest, _, _ = strings.Cut(rest, "\n\n"+CompactRecentMessagesNote)
	rest, _, _ = strings.Cut(rest, "\n"+CompactDirectResumeInstruction)
	return strings.TrimSpace(rest)
}

func extractTagBlock(content, tag string) string {
	start := fmt.Sprintf("<%s>", tag)
	end := fmt.Sprintf("</%s>", tag)
	si := strings.Index(content, start)
	if si < 0 {
		return ""
	}
	si += len(start)
	ei := strings.Index(content[si:], end)
	if ei < 0 {
		return ""
	}
	return content[si : si+ei]
}

func stripTagBlock(content, tag string) string {
	start := fmt.Sprintf("<%s>", tag)
	end := fmt.Sprintf("</%s>", tag)
	si := strings.Index(content, start)
	ei := strings.Index(content, end)
	if si < 0 || ei < 0 {
		return content
	}
	return content[:si] + content[ei+len(end):]
}

func collapseBlankLines(content string) string {
	var result strings.Builder
	lastBlank := false
	for _, line := range strings.Split(content, "\n") {
		isBlank := strings.TrimSpace(line) == ""
		if isBlank && lastBlank {
			continue
		}
		result.WriteString(line)
		result.WriteByte('\n')
		lastBlank = isBlank
	}
	return result.String()
}

func extractSummaryHighlights(summary string) []string {
	var lines []string
	inTimeline := false
	for _, line := range strings.Split(FormatCompactSummary(summary), "\n") {
		trimmed := strings.TrimRight(line, " ")
		if trimmed == "" || trimmed == "Summary:" || trimmed == "Conversation summary:" {
			continue
		}
		if trimmed == "- Key timeline:" {
			inTimeline = true
			continue
		}
		if inTimeline {
			continue
		}
		lines = append(lines, trimmed)
	}
	return lines
}

func extractSummaryTimeline(summary string) []string {
	var lines []string
	inTimeline := false
	for _, line := range strings.Split(FormatCompactSummary(summary), "\n") {
		trimmed := strings.TrimRight(line, " ")
		if trimmed == "- Key timeline:" {
			inTimeline = true
			continue
		}
		if !inTimeline {
			continue
		}
		if trimmed == "" {
			break
		}
		lines = append(lines, trimmed)
	}
	return lines
}
