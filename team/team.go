// Package team provides inter-agent messaging and team coordination.
package team

import (
	"sync"
	"sync/atomic"

	openmultiagent "open-multi-agent"
	"open-multi-agent/memory"
	"open-multi-agent/task"
)

// ---------------------------------------------------------------------------
// Internal event bus
// ---------------------------------------------------------------------------

type eventHandler func(data any)

type eventBus struct {
	mu       sync.RWMutex
	handlers map[string]map[uint64]eventHandler
	nextID   uint64
}

func newEventBus() *eventBus {
	return &eventBus{handlers: make(map[string]map[uint64]eventHandler)}
}

func (b *eventBus) On(event string, handler eventHandler) func() {
	id := atomic.AddUint64(&b.nextID, 1)
	b.mu.Lock()
	if b.handlers[event] == nil {
		b.handlers[event] = make(map[uint64]eventHandler)
	}
	b.handlers[event][id] = handler
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.handlers[event], id)
		b.mu.Unlock()
	}
}

func (b *eventBus) Emit(event string, data any) {
	b.mu.RLock()
	handlers := b.handlers[event]
	b.mu.RUnlock()
	for _, h := range handlers {
		h(data)
	}
}

// ---------------------------------------------------------------------------
// Team
// ---------------------------------------------------------------------------

// Team coordinates a named group of agents with shared messaging, task queuing,
// and optional shared memory.
type Team struct {
	Name   string
	Config openmultiagent.TeamConfig

	agentMap map[string]*openmultiagent.AgentConfig
	bus      *MessageBus
	queue    *task.TaskQueue
	memory   *memory.SharedMemory
	events   *eventBus
}

// NewTeam creates a new Team from the given config.
func NewTeam(config openmultiagent.TeamConfig) *Team {
	agentMap := make(map[string]*openmultiagent.AgentConfig, len(config.Agents))
	for i := range config.Agents {
		a := config.Agents[i]
		agentMap[a.Name] = &a
	}

	var sharedMem *memory.SharedMemory
	if config.SharedMemory {
		sharedMem = memory.NewSharedMemory()
	}

	t := &Team{
		Name:     config.Name,
		Config:   config,
		agentMap: agentMap,
		bus:      NewMessageBus(),
		queue:    task.NewTaskQueue(),
		memory:   sharedMem,
		events:   newEventBus(),
	}

	// Bridge queue events onto the team's event bus.
	t.queue.On(task.TaskQueueEventReady, func(task *openmultiagent.Task) {
		t.events.Emit("task:ready", openmultiagent.OrchestratorEvent{
			Type: openmultiagent.OrchestratorEventTaskStart,
			Task: task.ID,
			Data: task,
		})
	})
	t.queue.On(task.TaskQueueEventComplete, func(task *openmultiagent.Task) {
		t.events.Emit("task:complete", openmultiagent.OrchestratorEvent{
			Type: openmultiagent.OrchestratorEventTaskComplete,
			Task: task.ID,
			Data: task,
		})
	})
	t.queue.On(task.TaskQueueEventFailed, func(task *openmultiagent.Task) {
		t.events.Emit("task:failed", openmultiagent.OrchestratorEvent{
			Type: openmultiagent.OrchestratorEventError,
			Task: task.ID,
			Data: task,
		})
	})
	t.queue.On(task.TaskQueueEventAllComplete, func() {
		t.events.Emit("all:complete", nil)
	})

	return t
}

// ---------------------------------------------------------------------------
// Agent roster
// ---------------------------------------------------------------------------

// GetAgents returns a shallow copy of the agent configs.
func (t *Team) GetAgents() []openmultiagent.AgentConfig {
	result := make([]openmultiagent.AgentConfig, 0, len(t.agentMap))
	for _, a := range t.agentMap {
		result = append(result, *a)
	}
	return result
}

// GetAgent looks up an agent by name.
func (t *Team) GetAgent(name string) *openmultiagent.AgentConfig {
	return t.agentMap[name]
}

// ---------------------------------------------------------------------------
// Messaging
// ---------------------------------------------------------------------------

// SendMessage sends a point-to-point message from `from` to `to`.
func (t *Team) SendMessage(from, to, content string) {
	msg := t.bus.Send(from, to, content)
	t.events.Emit("message", openmultiagent.OrchestratorEvent{
		Type:  openmultiagent.OrchestratorEventMessage,
		Agent: from,
		Data:  msg,
	})
}

// GetMessages returns all messages addressed to agentName.
func (t *Team) GetMessages(agentName string) []*Message {
	return t.bus.GetAll(agentName)
}

// Broadcast broadcasts content from `from` to every other agent.
func (t *Team) Broadcast(from, content string) {
	msg := t.bus.Broadcast(from, content)
	t.events.Emit("broadcast", openmultiagent.OrchestratorEvent{
		Type:  openmultiagent.OrchestratorEventMessage,
		Agent: from,
		Data:  msg,
	})
}

// ---------------------------------------------------------------------------
// Task management
// ---------------------------------------------------------------------------

// AddTask creates a new task, adds it to the queue, and returns it.
func (t *Team) AddTask(input struct {
	Title       string
	Description string
	Status      openmultiagent.TaskStatus
	Assignee    string
	DependsOn   []string
	Result      string
}) *openmultiagent.Task {
	created := task.CreateTask(struct {
		Title        string
		Description  string
		Assignee     string
		DependsOn    []string
		MaxRetries   int
		RetryDelayMs int
		RetryBackoff float64
	}{
		Title:       input.Title,
		Description: input.Description,
		Assignee:    input.Assignee,
		DependsOn:   input.DependsOn,
	})

	finalTask := created
	if input.Status != "" && input.Status != openmultiagent.TaskStatusPending {
		finalTask.Status = input.Status
		finalTask.Result = input.Result
	}

	t.queue.Add(finalTask)
	return finalTask
}

// GetTasks returns a snapshot of all tasks in the queue.
func (t *Team) GetTasks() []*openmultiagent.Task {
	return t.queue.List()
}

// GetTasksByAssignee returns all tasks assigned to agentName.
func (t *Team) GetTasksByAssignee(agentName string) []*openmultiagent.Task {
	all := t.queue.List()
	var result []*openmultiagent.Task
	for _, task := range all {
		if task.Assignee == agentName {
			result = append(result, task)
		}
	}
	return result
}

// UpdateTask applies a partial update to the task identified by taskID.
func (t *Team) UpdateTask(taskID string, update struct {
	Status   *openmultiagent.TaskStatus
	Result   *string
	Assignee *string
}) (*openmultiagent.Task, error) {
	return t.queue.Update(taskID, update)
}

// GetNextTask returns the next "pending" task for agentName.
func (t *Team) GetNextTask(agentName string) *openmultiagent.Task {
	if task := t.queue.Next(agentName); task != nil {
		return task
	}
	return t.queue.NextAvailable()
}

// GetQueue returns the underlying TaskQueue for direct manipulation.
func (t *Team) GetQueue() *task.TaskQueue {
	return t.queue
}

// ---------------------------------------------------------------------------
// Memory
// ---------------------------------------------------------------------------

// GetSharedMemory returns the shared MemoryStore, or nil if not enabled.
func (t *Team) GetSharedMemory() openmultiagent.MemoryStore {
	if t.memory == nil {
		return nil
	}
	return t.memory.GetStore()
}

// GetSharedMemoryInstance returns the raw SharedMemory instance.
func (t *Team) GetSharedMemoryInstance() *memory.SharedMemory {
	return t.memory
}

// ---------------------------------------------------------------------------
// Events
// ---------------------------------------------------------------------------

// On subscribes to a team event. Returns an unsubscribe function.
func (t *Team) On(event string, handler func(data any)) func() {
	return t.events.On(event, handler)
}

// Emit emits a custom event on the team's event bus.
func (t *Team) Emit(event string, data any) {
	t.events.Emit(event, data)
}
