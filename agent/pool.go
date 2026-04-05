// Package agent provides the agent execution layer for the multi-agent framework.
package agent

import (
	"fmt"
	"sync"

	openmultiagent "open-multi-agent"
	"open-multi-agent/utils"
)

// PoolStatus is a snapshot of pool health.
type PoolStatus struct {
	Total     int
	Idle      int
	Running   int
	Completed int
	Error     int
}

// AgentPool is a registry and scheduler for a collection of Agent instances.
// It enforces a concurrency cap across parallel runs via a Semaphore.
type AgentPool struct {
	mu              sync.RWMutex
	agents          map[string]*Agent
	agentOrder      []string // insertion order
	semaphore       *utils.Semaphore
	roundRobinIndex int
	maxConcurrency  int
}

// NewAgentPool creates an AgentPool with the given max concurrency (default 5).
func NewAgentPool(maxConcurrency int) *AgentPool {
	if maxConcurrency <= 0 {
		maxConcurrency = 5
	}
	return &AgentPool{
		agents:         make(map[string]*Agent),
		semaphore:      utils.NewSemaphore(maxConcurrency),
		maxConcurrency: maxConcurrency,
	}
}

// Add registers an agent with the pool.
// Returns an error if an agent with the same name is already registered.
func (p *AgentPool) Add(agent *Agent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.agents[agent.Name]; exists {
		return fmt.Errorf("AgentPool: agent '%s' is already registered", agent.Name)
	}
	p.agents[agent.Name] = agent
	p.agentOrder = append(p.agentOrder, agent.Name)
	return nil
}

// Remove unregisters an agent by name.
func (p *AgentPool) Remove(name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.agents[name]; !exists {
		return fmt.Errorf("AgentPool: agent '%s' is not registered", name)
	}
	delete(p.agents, name)
	for i, n := range p.agentOrder {
		if n == name {
			p.agentOrder = append(p.agentOrder[:i], p.agentOrder[i+1:]...)
			break
		}
	}
	return nil
}

// Get retrieves a registered agent by name, or nil if not found.
func (p *AgentPool) Get(name string) *Agent {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.agents[name]
}

// List returns all registered agents in insertion order.
func (p *AgentPool) List() []*Agent {
	p.mu.RLock()
	defer p.mu.RUnlock()
	result := make([]*Agent, 0, len(p.agentOrder))
	for _, name := range p.agentOrder {
		result = append(result, p.agents[name])
	}
	return result
}

// Run runs a single prompt on the named agent, respecting the pool concurrency limit.
func (p *AgentPool) Run(agentName, prompt string, opts *RunOptions) (*openmultiagent.AgentRunResult, error) {
	agent, err := p.requireAgent(agentName)
	if err != nil {
		return nil, err
	}

	p.semaphore.Acquire()
	defer p.semaphore.Release()
	return agent.Run(prompt, opts)
}

// RunParallel runs prompts on multiple agents in parallel, subject to the concurrency cap.
// Results are returned as a map keyed by agent name.
func (p *AgentPool) RunParallel(tasks []struct {
	Agent  string
	Prompt string
}) map[string]*openmultiagent.AgentRunResult {
	type entry struct {
		name   string
		result *openmultiagent.AgentRunResult
	}
	resultCh := make(chan entry, len(tasks))
	var wg sync.WaitGroup

	for _, task := range tasks {
		task := task
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := p.Run(task.Agent, task.Prompt, nil)
			if err != nil {
				result = &openmultiagent.AgentRunResult{
					Success: false,
					Output:  err.Error(),
				}
			}
			resultCh <- entry{task.Agent, result}
		}()
	}

	go func() {
		wg.Wait()
		close(resultCh)
	}()

	results := make(map[string]*openmultiagent.AgentRunResult, len(tasks))
	for e := range resultCh {
		results[e.name] = e.result
	}
	return results
}

// RunAny runs a prompt on the "best available" agent using round-robin selection.
func (p *AgentPool) RunAny(prompt string) (*openmultiagent.AgentRunResult, error) {
	p.mu.Lock()
	all := make([]*Agent, 0, len(p.agentOrder))
	for _, name := range p.agentOrder {
		all = append(all, p.agents[name])
	}
	if len(all) == 0 {
		p.mu.Unlock()
		return nil, fmt.Errorf("AgentPool: cannot call RunAny on an empty pool")
	}
	p.roundRobinIndex = p.roundRobinIndex % len(all)
	agent := all[p.roundRobinIndex]
	p.roundRobinIndex = (p.roundRobinIndex + 1) % len(all)
	p.mu.Unlock()

	p.semaphore.Acquire()
	defer p.semaphore.Release()
	return agent.Run(prompt, nil)
}

// GetStatus returns a snapshot of how many agents are in each lifecycle state.
func (p *AgentPool) GetStatus() PoolStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	status := PoolStatus{Total: len(p.agents)}
	for _, a := range p.agents {
		switch a.GetState().Status {
		case openmultiagent.AgentStatusIdle:
			status.Idle++
		case openmultiagent.AgentStatusRunning:
			status.Running++
		case openmultiagent.AgentStatusCompleted:
			status.Completed++
		case openmultiagent.AgentStatusError:
			status.Error++
		}
	}
	return status
}

// Shutdown resets all agents in the pool.
func (p *AgentPool) Shutdown() {
	p.mu.RLock()
	agents := make([]*Agent, 0, len(p.agents))
	for _, a := range p.agents {
		agents = append(agents, a)
	}
	p.mu.RUnlock()
	for _, a := range agents {
		a.Reset()
	}
}

func (p *AgentPool) requireAgent(name string) (*Agent, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	a, ok := p.agents[name]
	if !ok {
		return nil, fmt.Errorf("AgentPool: agent '%s' is not registered", name)
	}
	return a, nil
}
