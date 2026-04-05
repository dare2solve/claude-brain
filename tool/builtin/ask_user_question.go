// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	openmultiagent "open-multi-agent"
)

// AskUserQuestionTool asks the user a question and waits for a text response via stdin.
var AskUserQuestionTool = &askUserQuestionTool{}

type askUserQuestionTool struct{}

func (t *askUserQuestionTool) ToolName() string { return "ask_user_question" }
func (t *askUserQuestionTool) ToolDescription() string {
	return `Ask the human user a question and wait for their response.
Use this when you need clarification, additional information, or a decision from the user.
The user's answer is returned as a string.
Optionally provide a list of suggested answers to guide the user.`
}
func (t *askUserQuestionTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question": map[string]any{
				"type":        "string",
				"description": "The question to ask the user",
			},
			"options": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Optional list of suggested answers (user may still type freely)",
			},
		},
		"required": []string{"question"},
	}
}

func (t *askUserQuestionTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	question, _ := input["question"].(string)
	if question == "" {
		return openmultiagent.ToolResult{Data: "error: question is required", IsError: true}, nil
	}

	fmt.Printf("\n[Agent question] %s\n", question)

	if rawOptions, ok := input["options"]; ok {
		b, _ := json.Marshal(rawOptions)
		var options []string
		if err := json.Unmarshal(b, &options); err == nil && len(options) > 0 {
			fmt.Println("Suggested answers:")
			for i, opt := range options {
				fmt.Printf("  %d. %s\n", i+1, opt)
			}
		}
	}

	fmt.Print("Your answer: ")

	reader := bufio.NewReader(os.Stdin)
	answer, err := reader.ReadString('\n')
	if err != nil {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("error reading input: %v", err), IsError: true}, nil
	}

	answer = strings.TrimSpace(answer)
	out, _ := json.Marshal(map[string]any{"answer": answer})
	return openmultiagent.ToolResult{Data: string(out)}, nil
}
