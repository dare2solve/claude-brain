// Package orchestrator provides the top-level multi-agent orchestration API.
package orchestrator

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	openmultiagent "open-multi-agent"
	"open-multi-agent/agent"
	"open-multi-agent/task"
	"open-multi-agent/team"
	"open-multi-agent/tool"
	"open-multi-agent/tool/builtin"
	"open-multi-agent/utils"
)

// ---------------------------------------------------------------------------
// Internal constants
// ---------------------------------------------------------------------------

const (
	defaultMaxConcurrency = 5
	defaultModel          = "claude-opus-4-6"
	maxRetryDelayMs       = 30_000
)

var zeroUsage = openmultiagent.TokenUsage{}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func addUsage(a, b openmultiagent.TokenUsage) openmultiagent.TokenUsage {
	return openmultiagent.TokenUsage{
		InputTokens:  a.InputTokens + b.InputTokens,
		OutputTokens: a.OutputTokens + b.OutputTokens,
	}
}

// buildAgent creates a new Agent with a fresh registry and built-in tools registered.
func buildAgent(config openmultiagent.AgentConfig) *agent.Agent {
	registry := tool.NewToolRegistry()
	builtin.RegisterBuiltInTools(registry)
	executor := tool.NewToolExecutor(registry, 0)
	return agent.NewAgent(config, registry, executor)
}

// ComputeRetryDelay returns the delay for a given attempt, capped at maxRetryDelayMs.
func ComputeRetryDelay(baseDelay float64, backoff float64, attempt int) time.Duration {
	delay := baseDelay * math.Pow(backoff, float64(attempt-1))
	if delay > maxRetryDelayMs {
		delay = maxRetryDelayMs
	}
	return time.Duration(delay) * time.Millisecond
}

// ---------------------------------------------------------------------------
// ExecuteWithRetry
// ---------------------------------------------------------------------------

// RetryData is passed to the onRetry callback before each retry sleep.
type RetryData struct {
	Attempt     int
	MaxAttempts int
	Error       string
	NextDelayMs int64
}

// ExecuteWithRetry executes run() with optional retry and exponential backoff.
func ExecuteWithRetry(
	run func() (*openmultiagent.AgentRunResult, error),
	t *openmultiagent.Task,
	onRetry func(data RetryData),
) *openmultiagent.AgentRunResult {
	rawRetries := 0
	if t.MaxRetries > 0 {
		rawRetries = t.MaxRetries
	}
	maxAttempts := rawRetries + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	baseDelay := float64(1000)
	if t.RetryDelayMs > 0 {
		baseDelay = float64(t.RetryDelayMs)
	}
	backoff := float64(2)
	if t.RetryBackoff >= 1 {
		backoff = t.RetryBackoff
	}

	totalUsage := zeroUsage
	lastError := ""

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		result, err := run()
		if err != nil {
			lastError = err.Error()
		} else {
			totalUsage = addUsage(totalUsage, result.TokenUsage)
			if result.Success {
				result.TokenUsage = totalUsage
				return result
			}
			lastError = result.Output
		}

		if attempt < maxAttempts {
			delay := ComputeRetryDelay(baseDelay, backoff, attempt)
			if onRetry != nil {
				onRetry(RetryData{
					Attempt:     attempt,
					MaxAttempts: maxAttempts,
					Error:       lastError,
					NextDelayMs: delay.Milliseconds(),
				})
			}
			time.Sleep(delay)
			continue
		}

		if result != nil {
			result.TokenUsage = totalUsage
			return result
		}
	}

	return &openmultiagent.AgentRunResult{
		Success:    false,
		Output:     lastError,
		Messages:   nil,
		TokenUsage: totalUsage,
		ToolCalls:  nil,
	}
}

// ---------------------------------------------------------------------------
// Parsed task spec
// ---------------------------------------------------------------------------

type parsedTaskSpec struct {
	Title       string
	Description string
	Assignee    string
	DependsOn   []string
	MaxRetries  int
	RetryDelayMs int
	RetryBackoff float64
}

// parseTaskSpecs attempts to extract a JSON task array from coordinator output.
func parseTaskSpecs(raw string) []parsedTaskSpec {
	candidate := raw

	// Strategy 1: look for a fenced JSON block
	if idx := strings.Index(raw, "```json"); idx != -1 {
		rest := raw[idx+7:]
		if end := strings.Index(rest, "```"); end != -1 {
			candidate = rest[:end]
		}
	}

	// Strategy 2: find first '[' and last ']'
	arrayStart := strings.Index(candidate, "[")
	arrayEnd := strings.LastIndex(candidate, "]")
	if arrayStart == -1 || arrayEnd == -1 || arrayEnd <= arrayStart {
		return nil
	}

	jsonSlice := candidate[arrayStart : arrayEnd+1]
	var raw2 []map[string]any
	if err := json.Unmarshal([]byte(jsonSlice), &raw2); err != nil {
		return nil
	}

	var specs []parsedTaskSpec
	for _, item := range raw2 {
		title, _ := item["title"].(string)
		desc, _ := item["description"].(string)
		if title == "" || desc == "" {
			continue
		}
		assignee, _ := item["assignee"].(string)
		var dependsOn []string
		if deps, ok := item["dependsOn"].([]any); ok {
			for _, d := range deps {
				if s, ok := d.(string); ok {
					dependsOn = append(dependsOn, s)
				}
			}
		}
		specs = append(specs, parsedTaskSpec{
			Title:       title,
			Description: desc,
			Assignee:    assignee,
			DependsOn:   dependsOn,
		})
	}
	if len(specs) == 0 {
		return nil
	}
	return specs
}

// ---------------------------------------------------------------------------
// Run context
// ---------------------------------------------------------------------------

type runContext struct {
	team         *team.Team
	pool         *agent.AgentPool
	scheduler    *Scheduler
	agentResults map[string]*openmultiagent.AgentRunResult
	agentMu      sync.Mutex // protects agentResults
	config       *openmultiagent.OrchestratorConfig
	runID        string
}

// ---------------------------------------------------------------------------
// executeQueue
// ---------------------------------------------------------------------------

// executeQueue runs all tasks in queue using pool, respecting dependencies.
func executeQueue(queue *task.TaskQueue, ctx *runContext) {
	for {
		ctx.scheduler.AutoAssign(queue, ctx.team.GetAgents())

		pending := queue.GetByStatus(openmultiagent.TaskStatusPending)
		if len(pending) == 0 {
			break
		}

		type dispatchResult struct{}
		done := make(chan dispatchResult, len(pending))

		for _, t := range pending {
			t := t
			go func() {
				defer func() { done <- dispatchResult{} }()
				dispatchTask(t, queue, ctx)
			}()
		}

		for range pending {
			<-done
		}
	}
}

func dispatchTask(t *openmultiagent.Task, queue *task.TaskQueue, ctx *runContext) {
	inProgress := openmultiagent.TaskStatusInProgress
	queue.Update(t.ID, struct {
		Status   *openmultiagent.TaskStatus
		Result   *string
		Assignee *string
	}{Status: &inProgress})

	if t.Assignee == "" {
		msg := fmt.Sprintf("Task %q has no assignee.", t.Title)
		queue.Fail(t.ID, msg)
		if ctx.config.OnProgress != nil {
			ctx.config.OnProgress(openmultiagent.OrchestratorEvent{
				Type: openmultiagent.OrchestratorEventError,
				Task: t.ID,
				Data: msg,
			})
		}
		return
	}

	ag := ctx.pool.Get(t.Assignee)
	if ag == nil {
		msg := fmt.Sprintf("Agent %q not found in pool for task %q.", t.Assignee, t.Title)
		queue.Fail(t.ID, msg)
		if ctx.config.OnProgress != nil {
			ctx.config.OnProgress(openmultiagent.OrchestratorEvent{
				Type:  openmultiagent.OrchestratorEventError,
				Task:  t.ID,
				Agent: t.Assignee,
				Data:  msg,
			})
		}
		return
	}

	if ctx.config.OnProgress != nil {
		ctx.config.OnProgress(openmultiagent.OrchestratorEvent{
			Type:  openmultiagent.OrchestratorEventTaskStart,
			Task:  t.ID,
			Agent: t.Assignee,
			Data:  t,
		})
	}

	prompt := buildTaskPrompt(t, ctx.team)

	var runOpts *agent.RunOptions
	if ctx.config.OnTrace != nil {
		runOpts = &agent.RunOptions{
			OnTrace:    ctx.config.OnTrace,
			RunID:      ctx.runID,
			TaskID:     t.ID,
			TraceAgent: t.Assignee,
		}
	}

	taskStartMs := time.Now().UnixMilli()
	retryCount := 0

	result := ExecuteWithRetry(
		func() (*openmultiagent.AgentRunResult, error) {
			return ctx.pool.Run(t.Assignee, prompt, runOpts)
		},
		t,
		func(data RetryData) {
			retryCount++
			if ctx.config.OnProgress != nil {
				ctx.config.OnProgress(openmultiagent.OrchestratorEvent{
					Type:  openmultiagent.OrchestratorEventMessage,
					Task:  t.ID,
					Agent: t.Assignee,
					Data:  data,
				})
			}
		},
	)

	if ctx.config.OnTrace != nil {
		taskEndMs := time.Now().UnixMilli()
		utils.EmitTrace(ctx.config.OnTrace, openmultiagent.TraceEvent{
			Type: openmultiagent.TraceEventTask,
			Task: &openmultiagent.TaskTrace{
				TraceEventBase: openmultiagent.TraceEventBase{
					RunID:      ctx.runID,
					Type:       openmultiagent.TraceEventTask,
					StartMs:    taskStartMs,
					EndMs:      taskEndMs,
					DurationMs: taskEndMs - taskStartMs,
					Agent:      t.Assignee,
					TaskID:     t.ID,
				},
				TaskTitle: t.Title,
				Success:   result.Success,
				Retries:   retryCount,
			},
		})
	}

	ctx.agentMu.Lock()
	ctx.agentResults[t.Assignee+":"+t.ID] = result
	ctx.agentMu.Unlock()

	if result.Success {
		sharedMem := ctx.team.GetSharedMemoryInstance()
		if sharedMem != nil {
			sharedMem.Write(t.Assignee, "task:"+t.ID+":result", result.Output, nil) //nolint:errcheck
		}
		queue.Complete(t.ID, result.Output)
		if ctx.config.OnProgress != nil {
			ctx.config.OnProgress(openmultiagent.OrchestratorEvent{
				Type:  openmultiagent.OrchestratorEventTaskComplete,
				Task:  t.ID,
				Agent: t.Assignee,
				Data:  result,
			})
		}
	} else {
		queue.Fail(t.ID, result.Output)
		if ctx.config.OnProgress != nil {
			ctx.config.OnProgress(openmultiagent.OrchestratorEvent{
				Type:  openmultiagent.OrchestratorEventError,
				Task:  t.ID,
				Agent: t.Assignee,
				Data:  result,
			})
		}
	}
}

// buildTaskPrompt constructs the agent prompt including shared memory context and messages.
func buildTaskPrompt(t *openmultiagent.Task, tm *team.Team) string {
	var lines []string
	lines = append(lines, "# Task: "+t.Title, "", t.Description)

	sharedMem := tm.GetSharedMemoryInstance()
	if sharedMem != nil {
		if summary, _ := sharedMem.GetSummary(); summary != "" {
			lines = append(lines, "", summary)
		}
	}

	if t.Assignee != "" {
		messages := tm.GetMessages(t.Assignee)
		if len(messages) > 0 {
			lines = append(lines, "", "## Messages from team members")
			for _, msg := range messages {
				lines = append(lines, fmt.Sprintf("- **%s**: %s", msg.From, msg.Content))
			}
		}
	}

	return strings.Join(lines, "\n")
}

// ---------------------------------------------------------------------------
// OpenMultiAgent
// ---------------------------------------------------------------------------

// OpenMultiAgent is the top-level orchestrator for the multi-agent framework.
type OpenMultiAgent struct {
	config             openmultiagent.OrchestratorConfig
	teams              map[string]*team.Team
	completedTaskCount int
}

// NewOpenMultiAgent creates a new orchestrator with optional configuration.
func NewOpenMultiAgent(config openmultiagent.OrchestratorConfig) *OpenMultiAgent {
	if config.MaxConcurrency <= 0 {
		config.MaxConcurrency = defaultMaxConcurrency
	}
	if config.DefaultModel == "" {
		config.DefaultModel = defaultModel
	}
	if config.DefaultProvider == "" {
		config.DefaultProvider = "anthropic"
	}
	return &OpenMultiAgent{
		config: config,
		teams:  make(map[string]*team.Team),
	}
}

// CreateTeam creates and registers a new Team with the orchestrator.
func (o *OpenMultiAgent) CreateTeam(name string, config openmultiagent.TeamConfig) (*team.Team, error) {
	if _, exists := o.teams[name]; exists {
		return nil, fmt.Errorf("OpenMultiAgent: a team named %q already exists", name)
	}
	t := team.NewTeam(config)
	o.teams[name] = t
	return t, nil
}

// RunAgent runs a single prompt with a one-off agent.
func (o *OpenMultiAgent) RunAgent(config openmultiagent.AgentConfig, prompt string) (*openmultiagent.AgentRunResult, error) {
	effective := config
	if effective.Provider == "" {
		effective.Provider = o.config.DefaultProvider
	}
	if effective.BaseURL == "" {
		effective.BaseURL = o.config.DefaultBaseURL
	}
	if effective.APIKey == "" {
		effective.APIKey = o.config.DefaultAPIKey
	}

	ag := buildAgent(effective)

	if o.config.OnProgress != nil {
		o.config.OnProgress(openmultiagent.OrchestratorEvent{
			Type:  openmultiagent.OrchestratorEventMessage,
			Agent: config.Name,
			Data:  map[string]any{"prompt": prompt},
		})
	}

	var runOpts *agent.RunOptions
	if o.config.OnTrace != nil {
		runOpts = &agent.RunOptions{
			OnTrace:    o.config.OnTrace,
			RunID:      utils.GenerateRunID(),
			TraceAgent: config.Name,
		}
	}

	result, err := ag.Run(prompt, runOpts)
	if err != nil {
		return nil, err
	}

	if o.config.OnProgress != nil {
		o.config.OnProgress(openmultiagent.OrchestratorEvent{
			Type:  openmultiagent.OrchestratorEventTaskComplete,
			Agent: config.Name,
			Data:  result,
		})
	}

	if result.Success {
		o.completedTaskCount++
	}
	return result, nil
}

// RunTeam runs a team on a high-level goal with full automatic orchestration.
func (o *OpenMultiAgent) RunTeam(tm *team.Team, goal string) (*openmultiagent.TeamRunResult, error) {
	agentConfigs := tm.GetAgents()

	// Step 1: coordinator decomposes goal into tasks.
	coordConfig := openmultiagent.AgentConfig{
		Name:         "coordinator",
		Model:        o.config.DefaultModel,
		Provider:     o.config.DefaultProvider,
		BaseURL:      o.config.DefaultBaseURL,
		APIKey:       o.config.DefaultAPIKey,
		SystemPrompt: o.buildCoordinatorSystemPrompt(agentConfigs),
		MaxTurns:     3,
	}

	decompositionPrompt := o.buildDecompositionPrompt(goal, agentConfigs)
	coordinatorAgent := buildAgent(coordConfig)

	runID := ""
	if o.config.OnTrace != nil {
		runID = utils.GenerateRunID()
	}

	if o.config.OnProgress != nil {
		o.config.OnProgress(openmultiagent.OrchestratorEvent{
			Type:  openmultiagent.OrchestratorEventMessage,
			Agent: "coordinator",
			Data:  map[string]any{"phase": "decomposition", "goal": goal},
		})
	}

	var decompOpts *agent.RunOptions
	if o.config.OnTrace != nil {
		decompOpts = &agent.RunOptions{
			OnTrace:    o.config.OnTrace,
			RunID:      runID,
			TraceAgent: "coordinator",
		}
	}

	decompositionResult, err := coordinatorAgent.Run(decompositionPrompt, decompOpts)
	if err != nil {
		return nil, fmt.Errorf("coordinator decomposition failed: %w", err)
	}

	agentResults := make(map[string]*openmultiagent.AgentRunResult)
	agentResults["coordinator:decompose"] = decompositionResult

	// Step 2: parse tasks.
	taskSpecs := parseTaskSpecs(decompositionResult.Output)
	queue := task.NewTaskQueue()
	scheduler := NewScheduler(StrategyDependencyFirst)

	if len(taskSpecs) > 0 {
		o.loadSpecsIntoQueue(taskSpecs, agentConfigs, queue)
	} else {
		// Fallback: one task per agent.
		for _, ac := range agentConfigs {
			desc := goal
			title := ac.Name + ": " + goal
			if len(title) > 80 {
				title = title[:80]
			}
			t := task.CreateTask(struct {
				Title        string
				Description  string
				Assignee     string
				DependsOn    []string
				MaxRetries   int
				RetryDelayMs int
				RetryBackoff float64
			}{
				Title:       title,
				Description: desc,
				Assignee:    ac.Name,
			})
			queue.Add(t)
		}
	}

	// Step 3: auto-assign unassigned tasks.
	scheduler.AutoAssign(queue, agentConfigs)

	// Step 4: build pool and execute.
	pool := o.buildPool(agentConfigs)
	ctx := &runContext{
		team:         tm,
		pool:         pool,
		scheduler:    scheduler,
		agentResults: agentResults,
		config:       &o.config,
		runID:        runID,
	}

	executeQueue(queue, ctx)

	// Step 5: coordinator synthesises final result.
	synthesisPrompt := o.buildSynthesisPrompt(goal, queue.List(), tm)
	var synthOpts *agent.RunOptions
	if o.config.OnTrace != nil {
		synthOpts = &agent.RunOptions{
			OnTrace:    o.config.OnTrace,
			RunID:      runID,
			TraceAgent: "coordinator",
		}
	}

	synthesisResult, err := coordinatorAgent.Run(synthesisPrompt, synthOpts)
	if err != nil {
		return nil, fmt.Errorf("coordinator synthesis failed: %w", err)
	}
	agentResults["coordinator"] = synthesisResult

	if o.config.OnProgress != nil {
		o.config.OnProgress(openmultiagent.OrchestratorEvent{
			Type:  openmultiagent.OrchestratorEventTaskComplete,
			Agent: "coordinator",
			Data:  synthesisResult,
		})
	}

	return o.buildTeamRunResult(agentResults), nil
}

// RunTasks runs a team with an explicitly provided task list (no coordinator).
func (o *OpenMultiAgent) RunTasks(
	tm *team.Team,
	tasks []openmultiagent.TaskSpec,
) (*openmultiagent.TeamRunResult, error) {
	agentConfigs := tm.GetAgents()
	queue := task.NewTaskQueue()
	scheduler := NewScheduler(StrategyDependencyFirst)

	specs := make([]parsedTaskSpec, len(tasks))
	for i, t := range tasks {
		specs[i] = parsedTaskSpec{
			Title:        t.Title,
			Description:  t.Description,
			Assignee:     t.Assignee,
			DependsOn:    t.DependsOn,
			MaxRetries:   t.MaxRetries,
			RetryDelayMs: t.RetryDelayMs,
			RetryBackoff: t.RetryBackoff,
		}
	}
	o.loadSpecsIntoQueue(specs, agentConfigs, queue)
	scheduler.AutoAssign(queue, agentConfigs)

	pool := o.buildPool(agentConfigs)
	agentResults := make(map[string]*openmultiagent.AgentRunResult)
	runID := ""
	if o.config.OnTrace != nil {
		runID = utils.GenerateRunID()
	}

	ctx := &runContext{
		team:         tm,
		pool:         pool,
		scheduler:    scheduler,
		agentResults: agentResults,
		config:       &o.config,
		runID:        runID,
	}

	executeQueue(queue, ctx)
	return o.buildTeamRunResult(agentResults), nil
}

// GetStatus returns a lightweight status snapshot.
func (o *OpenMultiAgent) GetStatus() map[string]int {
	return map[string]int{
		"teams":          len(o.teams),
		"activeAgents":   0,
		"completedTasks": o.completedTaskCount,
	}
}

// Shutdown clears all teams and resets counters.
func (o *OpenMultiAgent) Shutdown() {
	o.teams = make(map[string]*team.Team)
	o.completedTaskCount = 0
}

// ---------------------------------------------------------------------------
// Private helpers
// ---------------------------------------------------------------------------

func (o *OpenMultiAgent) buildCoordinatorSystemPrompt(agents []openmultiagent.AgentConfig) string {
	var rosterLines []string
	for _, a := range agents {
		sp := a.SystemPrompt
		if len(sp) > 120 {
			sp = sp[:120]
		}
		if sp == "" {
			sp = "general purpose agent"
		}
		rosterLines = append(rosterLines, fmt.Sprintf("- **%s** (%s): %s", a.Name, a.Model, sp))
	}

	return strings.Join([]string{
		"You are a task coordinator responsible for decomposing high-level goals",
		"into concrete, actionable tasks and assigning them to the right team members.",
		"",
		"## Team Roster",
		strings.Join(rosterLines, "\n"),
		"",
		"## Output Format",
		"When asked to decompose a goal, respond ONLY with a JSON array of task objects.",
		"Each task must have:",
		`  - "title":       Short descriptive title (string)`,
		`  - "description": Full task description with context and expected output (string)`,
		`  - "assignee":    One of the agent names listed in the roster (string)`,
		`  - "dependsOn":   Array of titles of tasks this task depends on (string[], may be empty)`,
		"",
		"Wrap the JSON in a ```json code fence.",
		"Do not include any text outside the code fence.",
		"",
		"## When synthesising results",
		"You will be given completed task outputs and asked to synthesise a final answer.",
		"Write a clear, comprehensive response that addresses the original goal.",
	}, "\n")
}

func (o *OpenMultiAgent) buildDecompositionPrompt(goal string, agents []openmultiagent.AgentConfig) string {
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = a.Name
	}
	return strings.Join([]string{
		"Decompose the following goal into tasks for your team (" + strings.Join(names, ", ") + ").",
		"",
		"## Goal",
		goal,
		"",
		"Return ONLY the JSON task array in a ```json code fence.",
	}, "\n")
}

func (o *OpenMultiAgent) buildSynthesisPrompt(goal string, tasks []*openmultiagent.Task, tm *team.Team) string {
	var lines []string
	lines = append(lines, "## Original Goal", goal, "", "## Task Results")

	for _, t := range tasks {
		if t.Status == openmultiagent.TaskStatusCompleted {
			assignee := t.Assignee
			if assignee == "" {
				assignee = "unknown"
			}
			result := t.Result
			if result == "" {
				result = "(no output)"
			}
			lines = append(lines, fmt.Sprintf("### %s (completed by %s)\n%s", t.Title, assignee, result))
		}
	}

	for _, t := range tasks {
		if t.Status == openmultiagent.TaskStatusFailed {
			result := t.Result
			if result == "" {
				result = "unknown error"
			}
			lines = append(lines, fmt.Sprintf("### %s (FAILED)\nError: %s", t.Title, result))
		}
	}

	sharedMem := tm.GetSharedMemoryInstance()
	if sharedMem != nil {
		if summary, _ := sharedMem.GetSummary(); summary != "" {
			lines = append(lines, "", summary)
		}
	}

	lines = append(lines,
		"",
		"## Your Task",
		"Synthesise the above results into a comprehensive final answer that addresses the original goal.",
		"If some tasks failed, note any gaps in the result.",
	)

	return strings.Join(lines, "\n")
}

func (o *OpenMultiAgent) loadSpecsIntoQueue(specs []parsedTaskSpec, agentConfigs []openmultiagent.AgentConfig, queue *task.TaskQueue) {
	agentNames := make(map[string]bool, len(agentConfigs))
	for _, a := range agentConfigs {
		agentNames[a.Name] = true
	}

	// First pass: create tasks to get stable IDs.
	titleToID := make(map[string]string, len(specs))
	createdTasks := make([]*openmultiagent.Task, 0, len(specs))

	for _, spec := range specs {
		assignee := ""
		if agentNames[spec.Assignee] {
			assignee = spec.Assignee
		}
		t := task.CreateTask(struct {
			Title        string
			Description  string
			Assignee     string
			DependsOn    []string
			MaxRetries   int
			RetryDelayMs int
			RetryBackoff float64
		}{
			Title:        spec.Title,
			Description:  spec.Description,
			Assignee:     assignee,
			MaxRetries:   spec.MaxRetries,
			RetryDelayMs: spec.RetryDelayMs,
			RetryBackoff: spec.RetryBackoff,
		})
		titleToID[strings.ToLower(strings.TrimSpace(spec.Title))] = t.ID
		createdTasks = append(createdTasks, t)
	}

	// Second pass: resolve dependsOn title refs to IDs.
	for i, spec := range specs {
		t := createdTasks[i]

		if len(spec.DependsOn) == 0 {
			queue.Add(t)
			continue
		}

		var resolvedDeps []string
		for _, depRef := range spec.DependsOn {
			// Accept both raw IDs and title strings.
			found := false
			for _, ct := range createdTasks {
				if ct.ID == depRef {
					resolvedDeps = append(resolvedDeps, ct.ID)
					found = true
					break
				}
			}
			if !found {
				if id, ok := titleToID[strings.ToLower(strings.TrimSpace(depRef))]; ok {
					resolvedDeps = append(resolvedDeps, id)
				}
			}
		}

		if len(resolvedDeps) > 0 {
			t.DependsOn = resolvedDeps
		}
		queue.Add(t)
	}
}

func (o *OpenMultiAgent) buildPool(agentConfigs []openmultiagent.AgentConfig) *agent.AgentPool {
	pool := agent.NewAgentPool(o.config.MaxConcurrency)
	for _, config := range agentConfigs {
		effective := config
		if effective.Provider == "" {
			effective.Provider = o.config.DefaultProvider
		}
		if effective.BaseURL == "" {
			effective.BaseURL = o.config.DefaultBaseURL
		}
		if effective.APIKey == "" {
			effective.APIKey = o.config.DefaultAPIKey
		}
		pool.Add(buildAgent(effective)) //nolint:errcheck
	}
	return pool
}

func (o *OpenMultiAgent) buildTeamRunResult(agentResults map[string]*openmultiagent.AgentRunResult) *openmultiagent.TeamRunResult {
	totalUsage := zeroUsage
	overallSuccess := true
	collapsed := make(map[string]*openmultiagent.AgentRunResult)

	for key, result := range agentResults {
		// Strip the ":taskId" suffix to get the agent name.
		agentName := key
		if idx := strings.Index(key, ":"); idx != -1 {
			agentName = key[:idx]
		}

		totalUsage = addUsage(totalUsage, result.TokenUsage)
		if !result.Success {
			overallSuccess = false
		}

		existing, ok := collapsed[agentName]
		if !ok {
			collapsed[agentName] = result
		} else {
			// Merge multiple results for the same agent.
			merged := &openmultiagent.AgentRunResult{
				Success:    existing.Success && result.Success,
				Output:     strings.Join([]string{existing.Output, result.Output}, "\n\n---\n\n"),
				Messages:   append(existing.Messages, result.Messages...),
				TokenUsage: addUsage(existing.TokenUsage, result.TokenUsage),
				ToolCalls:  append(existing.ToolCalls, result.ToolCalls...),
				Structured: result.Structured,
			}
			if result.Structured == nil {
				merged.Structured = existing.Structured
			}
			collapsed[agentName] = merged
		}

		// Only count actual user tasks, not coordinator meta-entries.
		if result.Success && !strings.HasPrefix(key, "coordinator") {
			o.completedTaskCount++
		}
	}

	return &openmultiagent.TeamRunResult{
		Success:         overallSuccess,
		AgentResults:    collapsed,
		TotalTokenUsage: totalUsage,
	}
}
