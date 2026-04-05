// Package task provides pure task utility functions and the dependency-aware task queue.
package task

import (
	"fmt"
	"time"

	openmultiagent "open-multi-agent"

	"github.com/google/uuid"
)

// CreateTask creates a new Task with a generated UUID, "pending" status,
// and createdAt/updatedAt timestamps set to the current instant.
func CreateTask(input struct {
	Title        string
	Description  string
	Assignee     string
	DependsOn    []string
	MaxRetries   int
	RetryDelayMs int
	RetryBackoff float64
}) *openmultiagent.Task {
	now := time.Now()
	var deps []string
	if len(input.DependsOn) > 0 {
		deps = make([]string, len(input.DependsOn))
		copy(deps, input.DependsOn)
	}
	return &openmultiagent.Task{
		ID:           uuid.New().String(),
		Title:        input.Title,
		Description:  input.Description,
		Status:       openmultiagent.TaskStatusPending,
		Assignee:     input.Assignee,
		DependsOn:    deps,
		CreatedAt:    now,
		UpdatedAt:    now,
		MaxRetries:   input.MaxRetries,
		RetryDelayMs: input.RetryDelayMs,
		RetryBackoff: input.RetryBackoff,
	}
}

// IsTaskReady returns true when task can be started immediately.
//
// A task is ready when:
//  1. Its status is "pending".
//  2. Every task listed in task.DependsOn has status "completed".
func IsTaskReady(task *openmultiagent.Task, allTasks []*openmultiagent.Task, taskByID map[string]*openmultiagent.Task) bool {
	if task.Status != openmultiagent.TaskStatusPending {
		return false
	}
	if len(task.DependsOn) == 0 {
		return true
	}

	m := taskByID
	if m == nil {
		m = make(map[string]*openmultiagent.Task, len(allTasks))
		for _, t := range allTasks {
			m[t.ID] = t
		}
	}

	for _, depID := range task.DependsOn {
		dep, ok := m[depID]
		if !ok || dep.Status != openmultiagent.TaskStatusCompleted {
			return false
		}
	}
	return true
}

// GetTaskDependencyOrder returns tasks sorted so each task appears after all
// of its dependencies (Kahn's topological sort).
func GetTaskDependencyOrder(tasks []*openmultiagent.Task) []*openmultiagent.Task {
	if len(tasks) == 0 {
		return nil
	}

	taskByID := make(map[string]*openmultiagent.Task, len(tasks))
	for _, t := range tasks {
		taskByID[t.ID] = t
	}

	inDegree := make(map[string]int, len(tasks))
	successors := make(map[string][]string, len(tasks))

	for _, t := range tasks {
		if _, ok := inDegree[t.ID]; !ok {
			inDegree[t.ID] = 0
		}
		if _, ok := successors[t.ID]; !ok {
			successors[t.ID] = nil
		}
		for _, depID := range t.DependsOn {
			if _, exists := taskByID[depID]; exists {
				inDegree[t.ID]++
				successors[depID] = append(successors[depID], t.ID)
			}
		}
	}

	var queue []string
	for id, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, id)
		}
	}

	var ordered []*openmultiagent.Task
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if t, ok := taskByID[id]; ok {
			ordered = append(ordered, t)
		}
		for _, succID := range successors[id] {
			inDegree[succID]--
			if inDegree[succID] == 0 {
				queue = append(queue, succID)
			}
		}
	}
	return ordered
}

// ValidateTaskDependencies checks for unknown IDs, self-deps, and cycles.
func ValidateTaskDependencies(tasks []*openmultiagent.Task) (bool, []string) {
	var errors []string
	taskByID := make(map[string]*openmultiagent.Task, len(tasks))
	for _, t := range tasks {
		taskByID[t.ID] = t
	}

	// Pass 1: unknown references and self-dependencies.
	for _, t := range tasks {
		for _, depID := range t.DependsOn {
			if depID == t.ID {
				errors = append(errors, fmt.Sprintf(`task "%s" (%s) depends on itself`, t.Title, t.ID))
				continue
			}
			if _, ok := taskByID[depID]; !ok {
				errors = append(errors, fmt.Sprintf(`task "%s" (%s) references unknown dependency "%s"`, t.Title, t.ID, depID))
			}
		}
	}

	// Pass 2: cycle detection via DFS colouring (0=white, 1=grey, 2=black).
	colour := make(map[string]int, len(tasks))
	for _, t := range tasks {
		colour[t.ID] = 0
	}

	var visit func(id string, path []string)
	visit = func(id string, path []string) {
		if colour[id] == 2 {
			return
		}
		if colour[id] == 1 {
			start := -1
			for i, p := range path {
				if p == id {
					start = i
					break
				}
			}
			cycle := append(path[start:], id)
			errors = append(errors, fmt.Sprintf("cyclic dependency detected: %v", cycle))
			return
		}
		colour[id] = 1
		if t, ok := taskByID[id]; ok {
			for _, depID := range t.DependsOn {
				if _, exists := taskByID[depID]; exists {
					visit(depID, append(path, id))
				}
			}
		}
		colour[id] = 2
	}

	for _, t := range tasks {
		if colour[t.ID] == 0 {
			visit(t.ID, nil)
		}
	}

	return len(errors) == 0, errors
}
