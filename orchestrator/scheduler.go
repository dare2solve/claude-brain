// Package orchestrator provides task scheduling strategies for the multi-agent orchestrator.
package orchestrator

import (
	"sort"
	"strings"

	openmultiagent "open-multi-agent"
	"open-multi-agent/task"
)

// SchedulingStrategy defines the algorithm used to assign tasks to agents.
type SchedulingStrategy string

const (
	StrategyRoundRobin      SchedulingStrategy = "round-robin"
	StrategyLeastBusy       SchedulingStrategy = "least-busy"
	StrategyCapabilityMatch SchedulingStrategy = "capability-match"
	StrategyDependencyFirst SchedulingStrategy = "dependency-first"
)

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// countBlockedDependents counts how many tasks are transitively blocked
// waiting for taskID to complete (forward BFS over dependency graph).
func countBlockedDependents(taskID string, allTasks []*openmultiagent.Task) int {
	// Build reverse adjacency: dependencyID -> tasks that depend on it
	dependents := make(map[string][]string)
	idSet := make(map[string]bool, len(allTasks))
	for _, t := range allTasks {
		idSet[t.ID] = true
		for _, depID := range t.DependsOn {
			dependents[depID] = append(dependents[depID], t.ID)
		}
	}

	visited := make(map[string]bool)
	queue := []string{taskID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, depID := range dependents[current] {
			if !visited[depID] && idSet[depID] {
				visited[depID] = true
				queue = append(queue, depID)
			}
		}
	}
	return len(visited)
}

var stopWords = map[string]bool{
	"the": true, "and": true, "for": true, "that": true, "this": true,
	"with": true, "are": true, "from": true, "have": true, "will": true,
	"your": true, "you": true, "can": true, "all": true, "each": true,
	"when": true, "then": true, "they": true, "them": true, "their": true,
	"about": true, "into": true, "more": true, "also": true, "should": true,
	"must": true,
}

// extractKeywords strips stop-words and returns unique words longer than 3 chars.
func extractKeywords(text string) []string {
	lower := strings.ToLower(text)
	parts := strings.FieldsFunc(lower, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	seen := make(map[string]bool)
	var result []string
	for _, w := range parts {
		if len(w) > 3 && !stopWords[w] && !seen[w] {
			seen[w] = true
			result = append(result, w)
		}
	}
	return result
}

// keywordScore returns the number of keywords found in text.
func keywordScore(text string, keywords []string) int {
	lower := strings.ToLower(text)
	score := 0
	for _, kw := range keywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			score++
		}
	}
	return score
}

// ---------------------------------------------------------------------------
// Scheduler
// ---------------------------------------------------------------------------

// Scheduler maps pending tasks to available agents using a configurable strategy.
type Scheduler struct {
	strategy         SchedulingStrategy
	roundRobinCursor int
}

// NewScheduler creates a Scheduler with the given strategy (default: dependency-first).
func NewScheduler(strategy SchedulingStrategy) *Scheduler {
	if strategy == "" {
		strategy = StrategyDependencyFirst
	}
	return &Scheduler{strategy: strategy}
}

// Schedule returns a map of taskID → agentName for all unassigned pending tasks.
func (s *Scheduler) Schedule(tasks []*openmultiagent.Task, agents []openmultiagent.AgentConfig) map[string]string {
	if len(agents) == 0 {
		return nil
	}
	var unassigned []*openmultiagent.Task
	for _, t := range tasks {
		if t.Status == openmultiagent.TaskStatusPending && t.Assignee == "" {
			unassigned = append(unassigned, t)
		}
	}
	if len(unassigned) == 0 {
		return nil
	}

	switch s.strategy {
	case StrategyRoundRobin:
		return s.scheduleRoundRobin(unassigned, agents)
	case StrategyLeastBusy:
		return s.scheduleLeastBusy(unassigned, agents, tasks)
	case StrategyCapabilityMatch:
		return s.scheduleCapabilityMatch(unassigned, agents)
	default: // dependency-first
		return s.scheduleDependencyFirst(unassigned, agents, tasks)
	}
}

// AutoAssign applies Schedule() results directly to a live TaskQueue.
func (s *Scheduler) AutoAssign(queue *task.TaskQueue, agents []openmultiagent.AgentConfig) {
	allTasks := queue.List()
	assignments := s.Schedule(allTasks, agents)
	for taskID, agentName := range assignments {
		queue.UpdateAssignee(taskID, agentName) //nolint:errcheck
	}
}

// ---------------------------------------------------------------------------
// Strategy implementations
// ---------------------------------------------------------------------------

func (s *Scheduler) scheduleRoundRobin(unassigned []*openmultiagent.Task, agents []openmultiagent.AgentConfig) map[string]string {
	result := make(map[string]string, len(unassigned))
	for _, t := range unassigned {
		agent := agents[s.roundRobinCursor%len(agents)]
		result[t.ID] = agent.Name
		s.roundRobinCursor = (s.roundRobinCursor + 1) % len(agents)
	}
	return result
}

func (s *Scheduler) scheduleLeastBusy(unassigned []*openmultiagent.Task, agents []openmultiagent.AgentConfig, allTasks []*openmultiagent.Task) map[string]string {
	load := make(map[string]int, len(agents))
	for _, a := range agents {
		load[a.Name] = 0
	}
	for _, t := range allTasks {
		if t.Status == openmultiagent.TaskStatusInProgress && t.Assignee != "" {
			load[t.Assignee]++
		}
	}

	result := make(map[string]string, len(unassigned))
	for _, t := range unassigned {
		bestAgent := agents[0]
		bestLoad := load[bestAgent.Name]
		for i := 1; i < len(agents); i++ {
			a := agents[i]
			if l := load[a.Name]; l < bestLoad {
				bestLoad = l
				bestAgent = a
			}
		}
		result[t.ID] = bestAgent.Name
		load[bestAgent.Name]++
	}
	return result
}

func (s *Scheduler) scheduleCapabilityMatch(unassigned []*openmultiagent.Task, agents []openmultiagent.AgentConfig) map[string]string {
	// Pre-compute keyword lists per agent.
	agentKeywords := make(map[string][]string, len(agents))
	for _, a := range agents {
		agentKeywords[a.Name] = extractKeywords(a.Name + " " + a.SystemPrompt + " " + a.Model)
	}

	result := make(map[string]string, len(unassigned))
	for _, t := range unassigned {
		taskText := t.Title + " " + t.Description
		taskKeywords := extractKeywords(taskText)

		bestAgent := agents[0]
		bestScore := -1

		for _, a := range agents {
			agentText := a.Name + " " + a.SystemPrompt
			scoreA := keywordScore(agentText, taskKeywords)
			scoreB := keywordScore(taskText, agentKeywords[a.Name])
			score := scoreA + scoreB
			if score > bestScore {
				bestScore = score
				bestAgent = a
			}
		}
		result[t.ID] = bestAgent.Name
	}
	return result
}

func (s *Scheduler) scheduleDependencyFirst(unassigned []*openmultiagent.Task, agents []openmultiagent.AgentConfig, allTasks []*openmultiagent.Task) map[string]string {
	// Sort by descending blocked-dependent count.
	ranked := make([]*openmultiagent.Task, len(unassigned))
	copy(ranked, unassigned)
	sort.Slice(ranked, func(i, j int) bool {
		critI := countBlockedDependents(ranked[i].ID, allTasks)
		critJ := countBlockedDependents(ranked[j].ID, allTasks)
		return critI > critJ
	})

	result := make(map[string]string, len(ranked))
	cursor := s.roundRobinCursor
	for _, t := range ranked {
		agent := agents[cursor%len(agents)]
		result[t.ID] = agent.Name
		cursor = (cursor + 1) % len(agents)
	}
	s.roundRobinCursor = cursor
	return result
}
