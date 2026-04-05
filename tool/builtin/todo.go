// Package builtin provides the built-in tools for the multi-agent framework.
package builtin

import (
	"encoding/json"
	"fmt"
	"sync"

	openmultiagent "open-multi-agent"
)

// TodoStatus represents the state of a todo item.
type TodoStatus string

const (
	TodoPending    TodoStatus = "pending"
	TodoInProgress TodoStatus = "in_progress"
	TodoCompleted  TodoStatus = "completed"
)

// TodoItem is a single task in the todo list.
type TodoItem struct {
	ID      string     `json:"id"`
	Content string     `json:"content"`
	Status  TodoStatus `json:"status"`
}

// globalTodoStore is a simple in-process todo store shared across tool calls.
var globalTodoStore = &todoStore{items: make(map[string]*TodoItem)}

type todoStore struct {
	mu    sync.RWMutex
	items map[string]*TodoItem
	order []string
}

func (s *todoStore) set(items []*TodoItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = make(map[string]*TodoItem, len(items))
	s.order = make([]string, 0, len(items))
	for _, it := range items {
		s.items[it.ID] = it
		s.order = append(s.order, it.ID)
	}
}

func (s *todoStore) list() []*TodoItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*TodoItem, 0, len(s.order))
	for _, id := range s.order {
		if it, ok := s.items[id]; ok {
			result = append(result, it)
		}
	}
	return result
}

// TodoWriteTool replaces the current todo list with a new one.
var TodoWriteTool = &todoWriteTool{}

type todoWriteTool struct{}

func (t *todoWriteTool) ToolName() string { return "todo_write" }
func (t *todoWriteTool) ToolDescription() string {
	return `Manage a persistent todo / task list for the current session.
Use this to track work items, break down complex tasks, and record progress.
The entire list is replaced on each call — include all items you want to keep.
Each item must have: id (string), content (description), status ("pending"|"in_progress"|"completed").`
}
func (t *todoWriteTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"todos": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":      map[string]any{"type": "string", "description": "Unique identifier for this todo item"},
						"content": map[string]any{"type": "string", "description": "Description of the task"},
						"status": map[string]any{
							"type": "string",
							"enum": []string{"pending", "in_progress", "completed"},
						},
					},
					"required": []string{"id", "content", "status"},
				},
				"description": "Complete list of todo items (replaces previous list)",
			},
		},
		"required": []string{"todos"},
	}
}

func (t *todoWriteTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	rawTodos, ok := input["todos"]
	if !ok {
		return openmultiagent.ToolResult{Data: "error: todos field is required", IsError: true}, nil
	}

	// Re-marshal and unmarshal to get a clean slice
	b, err := json.Marshal(rawTodos)
	if err != nil {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("error: %v", err), IsError: true}, nil
	}

	var items []*TodoItem
	if err := json.Unmarshal(b, &items); err != nil {
		return openmultiagent.ToolResult{Data: fmt.Sprintf("error parsing todos: %v", err), IsError: true}, nil
	}

	// Validate
	for _, it := range items {
		if it.ID == "" || it.Content == "" {
			return openmultiagent.ToolResult{Data: "error: each todo must have id and content", IsError: true}, nil
		}
		switch it.Status {
		case TodoPending, TodoInProgress, TodoCompleted:
		default:
			return openmultiagent.ToolResult{Data: fmt.Sprintf("error: invalid status %q for item %q", it.Status, it.ID), IsError: true}, nil
		}
	}

	globalTodoStore.set(items)

	// Build summary
	pending, inProgress, done := 0, 0, 0
	for _, it := range items {
		switch it.Status {
		case TodoPending:
			pending++
		case TodoInProgress:
			inProgress++
		case TodoCompleted:
			done++
		}
	}

	result := map[string]any{
		"updated": true,
		"total":   len(items),
		"pending": pending,
		"in_progress": inProgress,
		"completed": done,
		"todos": items,
	}
	out, _ := json.Marshal(result)
	return openmultiagent.ToolResult{Data: string(out)}, nil
}

// TodoReadTool reads the current todo list.
var TodoReadTool = &todoReadTool{}

type todoReadTool struct{}

func (t *todoReadTool) ToolName() string { return "todo_read" }
func (t *todoReadTool) ToolDescription() string {
	return "Read the current todo / task list for this session."
}
func (t *todoReadTool) ToolInputSchema() map[string]any {
	return map[string]any{
		"type":       "object",
		"properties": map[string]any{},
	}
}

func (t *todoReadTool) Execute(input map[string]any, ctx openmultiagent.ToolUseContext) (openmultiagent.ToolResult, error) {
	items := globalTodoStore.list()
	if len(items) == 0 {
		return openmultiagent.ToolResult{Data: `{"todos":[],"total":0}`}, nil
	}
	out, _ := json.Marshal(map[string]any{
		"todos": items,
		"total": len(items),
	})
	return openmultiagent.ToolResult{Data: string(out)}, nil
}
