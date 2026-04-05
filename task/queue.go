// Package task provides pure task utility functions and the dependency-aware task queue.
package task

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	openmultiagent "open-multi-agent"
)

// TaskQueueEvent names the events emitted by TaskQueue.
type TaskQueueEvent string

const (
	TaskQueueEventReady       TaskQueueEvent = "task:ready"
	TaskQueueEventComplete    TaskQueueEvent = "task:complete"
	TaskQueueEventFailed      TaskQueueEvent = "task:failed"
	TaskQueueEventAllComplete TaskQueueEvent = "all:complete"
)

// TaskQueue is a mutable, event-driven queue with topological dependency resolution.
//
// Tasks enter in "pending" state. The queue promotes them to "blocked" when
// unresolved dependencies exist, and back to "pending" (firing "task:ready")
// when those dependencies complete. Safe for concurrent use.
type TaskQueue struct {
	mu       sync.RWMutex
	tasks    map[string]*openmultiagent.Task
	taskOrd  []string // insertion order for deterministic iteration

	listenerMu   sync.RWMutex
	listeners    map[TaskQueueEvent]map[uint64]any // handler type depends on event
	listenerNext uint64
}

// NewTaskQueue creates an empty TaskQueue.
func NewTaskQueue() *TaskQueue {
	return &TaskQueue{
		tasks:     make(map[string]*openmultiagent.Task),
		listeners: make(map[TaskQueueEvent]map[uint64]any),
	}
}

// ---------------------------------------------------------------------------
// Add
// ---------------------------------------------------------------------------

// Add adds a single task. If it has unresolved dependencies it is immediately
// promoted to "blocked"; otherwise it stays "pending" and "task:ready" fires.
func (q *TaskQueue) Add(task *openmultiagent.Task) {
	q.mu.Lock()
	resolved := q.resolveInitialStatus(task)
	q.tasks[resolved.ID] = resolved
	q.taskOrd = append(q.taskOrd, resolved.ID)
	q.mu.Unlock()

	if resolved.Status == openmultiagent.TaskStatusPending {
		q.emit(TaskQueueEventReady, resolved)
	}
}

// AddBatch adds multiple tasks at once.
func (q *TaskQueue) AddBatch(tasks []*openmultiagent.Task) {
	for _, t := range tasks {
		q.Add(t)
	}
}

// ---------------------------------------------------------------------------
// Mutation
// ---------------------------------------------------------------------------

// Update applies a partial update (status, result, assignee) to an existing task.
func (q *TaskQueue) Update(taskID string, update struct {
	Status   *openmultiagent.TaskStatus
	Result   *string
	Assignee *string
}) (*openmultiagent.Task, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	task, err := q.requireTask(taskID)
	if err != nil {
		return nil, err
	}

	updated := *task // shallow copy
	updated.UpdatedAt = time.Now()
	if update.Status != nil {
		updated.Status = *update.Status
	}
	if update.Result != nil {
		updated.Result = *update.Result
	}
	if update.Assignee != nil {
		updated.Assignee = *update.Assignee
	}
	q.tasks[taskID] = &updated
	return &updated, nil
}

// UpdateStatus is a convenience wrapper over Update for status-only changes.
func (q *TaskQueue) UpdateStatus(taskID string, status openmultiagent.TaskStatus) (*openmultiagent.Task, error) {
	return q.Update(taskID, struct {
		Status   *openmultiagent.TaskStatus
		Result   *string
		Assignee *string
	}{Status: &status})
}

// UpdateAssignee sets the assignee field on an existing task.
func (q *TaskQueue) UpdateAssignee(taskID, assignee string) (*openmultiagent.Task, error) {
	return q.Update(taskID, struct {
		Status   *openmultiagent.TaskStatus
		Result   *string
		Assignee *string
	}{Assignee: &assignee})
}

// Complete marks taskID as "completed", records result, and unblocks dependents.
// Fires "task:complete", "task:ready" for each newly-unblocked task, and
// "all:complete" when the queue is fully resolved.
func (q *TaskQueue) Complete(taskID, result string) (*openmultiagent.Task, error) {
	status := openmultiagent.TaskStatusCompleted
	completed, err := q.Update(taskID, struct {
		Status   *openmultiagent.TaskStatus
		Result   *string
		Assignee *string
	}{Status: &status, Result: &result})
	if err != nil {
		return nil, err
	}

	q.emit(TaskQueueEventComplete, completed)
	q.unblockDependents(taskID)

	if q.IsComplete() {
		q.emitAllComplete()
	}
	return completed, nil
}

// Fail marks taskID as "failed", records error, and cascades failure to dependents.
func (q *TaskQueue) Fail(taskID, errMsg string) (*openmultiagent.Task, error) {
	status := openmultiagent.TaskStatusFailed
	failed, err := q.Update(taskID, struct {
		Status   *openmultiagent.TaskStatus
		Result   *string
		Assignee *string
	}{Status: &status, Result: &errMsg})
	if err != nil {
		return nil, err
	}

	q.emit(TaskQueueEventFailed, failed)
	q.cascadeFailure(taskID)

	if q.IsComplete() {
		q.emitAllComplete()
	}
	return failed, nil
}

// ---------------------------------------------------------------------------
// Queries
// ---------------------------------------------------------------------------

// Next returns the next "pending" task for assignee, or nil if none exists.
// When assignee is empty it behaves like NextAvailable.
func (q *TaskQueue) Next(assignee string) *openmultiagent.Task {
	if assignee == "" {
		return q.NextAvailable()
	}
	q.mu.RLock()
	defer q.mu.RUnlock()
	for _, id := range q.taskOrd {
		t := q.tasks[id]
		if t.Status == openmultiagent.TaskStatusPending && t.Assignee == assignee {
			return t
		}
	}
	return nil
}

// NextAvailable returns the next "pending" task that has no assignee restriction.
func (q *TaskQueue) NextAvailable() *openmultiagent.Task {
	q.mu.RLock()
	defer q.mu.RUnlock()
	var fallback *openmultiagent.Task
	for _, id := range q.taskOrd {
		t := q.tasks[id]
		if t.Status != openmultiagent.TaskStatusPending {
			continue
		}
		if t.Assignee == "" {
			return t
		}
		if fallback == nil {
			fallback = t
		}
	}
	return fallback
}

// List returns a snapshot of all tasks in insertion order.
func (q *TaskQueue) List() []*openmultiagent.Task {
	q.mu.RLock()
	defer q.mu.RUnlock()
	result := make([]*openmultiagent.Task, 0, len(q.taskOrd))
	for _, id := range q.taskOrd {
		result = append(result, q.tasks[id])
	}
	return result
}

// GetByStatus returns all tasks with the given status.
func (q *TaskQueue) GetByStatus(status openmultiagent.TaskStatus) []*openmultiagent.Task {
	q.mu.RLock()
	defer q.mu.RUnlock()
	var result []*openmultiagent.Task
	for _, id := range q.taskOrd {
		if q.tasks[id].Status == status {
			result = append(result, q.tasks[id])
		}
	}
	return result
}

// IsComplete returns true when every task has reached a terminal state
// ("completed" or "failed"), or the queue is empty.
func (q *TaskQueue) IsComplete() bool {
	q.mu.RLock()
	defer q.mu.RUnlock()
	for _, t := range q.tasks {
		if t.Status != openmultiagent.TaskStatusCompleted && t.Status != openmultiagent.TaskStatusFailed {
			return false
		}
	}
	return true
}

// GetProgress returns a snapshot of task counts by status.
func (q *TaskQueue) GetProgress() map[string]int {
	q.mu.RLock()
	defer q.mu.RUnlock()
	counts := map[string]int{
		"total": len(q.tasks), "completed": 0, "failed": 0,
		"in_progress": 0, "pending": 0, "blocked": 0,
	}
	for _, t := range q.tasks {
		switch t.Status {
		case openmultiagent.TaskStatusCompleted:
			counts["completed"]++
		case openmultiagent.TaskStatusFailed:
			counts["failed"]++
		case openmultiagent.TaskStatusInProgress:
			counts["in_progress"]++
		case openmultiagent.TaskStatusPending:
			counts["pending"]++
		case openmultiagent.TaskStatusBlocked:
			counts["blocked"]++
		}
	}
	return counts
}

// ---------------------------------------------------------------------------
// Events
// ---------------------------------------------------------------------------

// On subscribes to a queue event. Returns an unsubscribe function.
func (q *TaskQueue) On(event TaskQueueEvent, handler any) func() {
	id := atomic.AddUint64(&q.listenerNext, 1)
	q.listenerMu.Lock()
	if q.listeners[event] == nil {
		q.listeners[event] = make(map[uint64]any)
	}
	q.listeners[event][id] = handler
	q.listenerMu.Unlock()
	return func() {
		q.listenerMu.Lock()
		delete(q.listeners[event], id)
		q.listenerMu.Unlock()
	}
}

// ---------------------------------------------------------------------------
// Private helpers
// ---------------------------------------------------------------------------

func (q *TaskQueue) resolveInitialStatus(task *openmultiagent.Task) *openmultiagent.Task {
	if len(task.DependsOn) == 0 {
		return task
	}
	allCurrent := make([]*openmultiagent.Task, 0, len(q.tasks))
	for _, t := range q.tasks {
		allCurrent = append(allCurrent, t)
	}
	if IsTaskReady(task, allCurrent, q.tasks) {
		return task
	}
	blocked := *task
	blocked.Status = openmultiagent.TaskStatusBlocked
	blocked.UpdatedAt = time.Now()
	return &blocked
}

func (q *TaskQueue) unblockDependents(completedID string) {
	q.mu.Lock()
	allTasks := make([]*openmultiagent.Task, 0, len(q.tasks))
	for _, t := range q.tasks {
		allTasks = append(allTasks, t)
	}
	taskByID := make(map[string]*openmultiagent.Task, len(allTasks))
	for _, t := range allTasks {
		taskByID[t.ID] = t
	}

	var toUnblock []*openmultiagent.Task
	for _, t := range allTasks {
		if t.Status != openmultiagent.TaskStatusBlocked {
			continue
		}
		found := false
		for _, depID := range t.DependsOn {
			if depID == completedID {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		// Re-check with current state.
		pending := *t
		pending.Status = openmultiagent.TaskStatusPending
		if IsTaskReady(&pending, allTasks, taskByID) {
			unblocked := *t
			unblocked.Status = openmultiagent.TaskStatusPending
			unblocked.UpdatedAt = time.Now()
			q.tasks[t.ID] = &unblocked
			taskByID[t.ID] = &unblocked
			toUnblock = append(toUnblock, &unblocked)
		}
	}
	q.mu.Unlock()

	for _, t := range toUnblock {
		q.emit(TaskQueueEventReady, t)
	}
}

func (q *TaskQueue) cascadeFailure(failedTaskID string) {
	q.mu.Lock()
	var toCascade []*openmultiagent.Task
	for _, t := range q.tasks {
		if t.Status != openmultiagent.TaskStatusBlocked && t.Status != openmultiagent.TaskStatusPending {
			continue
		}
		for _, depID := range t.DependsOn {
			if depID == failedTaskID {
				msg := fmt.Sprintf(`cancelled: dependency "%s" failed.`, failedTaskID)
				status := openmultiagent.TaskStatusFailed
				cascaded := *t
				cascaded.Status = status
				cascaded.Result = msg
				cascaded.UpdatedAt = time.Now()
				q.tasks[t.ID] = &cascaded
				toCascade = append(toCascade, &cascaded)
				break
			}
		}
	}
	q.mu.Unlock()

	for _, t := range toCascade {
		q.emit(TaskQueueEventFailed, t)
		q.cascadeFailure(t.ID) // recurse for transitive dependents
	}
}

func (q *TaskQueue) emit(event TaskQueueEvent, task *openmultiagent.Task) {
	q.listenerMu.RLock()
	handlers := q.listeners[event]
	q.listenerMu.RUnlock()
	for _, h := range handlers {
		if fn, ok := h.(func(*openmultiagent.Task)); ok {
			fn(task)
		}
	}
}

func (q *TaskQueue) emitAllComplete() {
	q.listenerMu.RLock()
	handlers := q.listeners[TaskQueueEventAllComplete]
	q.listenerMu.RUnlock()
	for _, h := range handlers {
		if fn, ok := h.(func()); ok {
			fn()
		}
	}
}

func (q *TaskQueue) requireTask(taskID string) (*openmultiagent.Task, error) {
	t, ok := q.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("TaskQueue: task %q not found", taskID)
	}
	return t, nil
}
