// Package agent provides the agent execution layer for the multi-agent framework.
package agent

import (
	"sync"
	"time"

	openmultiagent "open-multi-agent"
	"open-multi-agent/llm"
	"open-multi-agent/tool"
	"open-multi-agent/utils"
)

var zeroUsage = openmultiagent.TokenUsage{}

// Agent is the high-level wrapper around AgentRunner that manages conversation
// history, state transitions, and tool lifecycle.
type Agent struct {
	Name   string
	Config openmultiagent.AgentConfig

	mu             sync.Mutex
	runner         *AgentRunner
	state          openmultiagent.AgentState
	toolRegistry   *tool.ToolRegistry
	toolExecutor   *tool.ToolExecutor
	messageHistory []openmultiagent.LLMMessage
}

// NewAgent creates an Agent with its own ToolRegistry and ToolExecutor.
func NewAgent(config openmultiagent.AgentConfig, registry *tool.ToolRegistry, executor *tool.ToolExecutor) *Agent {
	return &Agent{
		Name:         config.Name,
		Config:       config,
		toolRegistry: registry,
		toolExecutor: executor,
		state: openmultiagent.AgentState{
			Status:     openmultiagent.AgentStatusIdle,
			TokenUsage: zeroUsage,
		},
	}
}

// getRunner lazily creates the AgentRunner on the first call.
func (a *Agent) getRunner() (*AgentRunner, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runner != nil {
		return a.runner, nil
	}

	// Use custom adapter if provided, otherwise create from provider name.
	var adapter openmultiagent.LLMAdapter
	if a.Config.Adapter != nil {
		adapter = a.Config.Adapter
	} else {
		provider := a.Config.Provider
		if provider == "" {
			provider = "anthropic"
		}
		var err error
		adapter, err = llm.CreateAdapter(llm.SupportedProvider(provider), a.Config.APIKey, a.Config.BaseURL)
		if err != nil {
			return nil, err
		}
	}

	effectiveSystemPrompt := a.Config.SystemPrompt
	if a.Config.OutputSchema != nil {
		instruction := BuildStructuredOutputInstruction(a.Config.OutputSchema)
		if effectiveSystemPrompt != "" {
			effectiveSystemPrompt += "\n" + instruction
		} else {
			effectiveSystemPrompt = instruction
		}
	}

	agentRole := a.Config.SystemPrompt
	if len(agentRole) > 50 {
		agentRole = agentRole[:50]
	}
	if agentRole == "" {
		agentRole = "assistant"
	}

	a.runner = NewAgentRunner(adapter, a.toolRegistry, a.toolExecutor, RunnerOptions{
		Model:        a.Config.Model,
		SystemPrompt: effectiveSystemPrompt,
		MaxTurns:     a.Config.MaxTurns,
		MaxTokens:    a.Config.MaxTokens,
		Temperature:  a.Config.Temperature,
		AllowedTools: a.Config.Tools,
		AgentName:    a.Name,
		AgentRole:    agentRole,
	})
	return a.runner, nil
}

// Run runs prompt in a fresh conversation (history is NOT used).
func (a *Agent) Run(prompt string, opts *RunOptions) (*openmultiagent.AgentRunResult, error) {
	messages := []openmultiagent.LLMMessage{
		{Role: "user", Content: []openmultiagent.ContentBlock{openmultiagent.NewTextContent(prompt)}},
	}
	return a.executeRun(messages, opts)
}

// Prompt runs message as part of the ongoing conversation history.
func (a *Agent) Prompt(message string) (*openmultiagent.AgentRunResult, error) {
	userMsg := openmultiagent.LLMMessage{
		Role:    "user",
		Content: []openmultiagent.ContentBlock{openmultiagent.NewTextContent(message)},
	}
	a.mu.Lock()
	a.messageHistory = append(a.messageHistory, userMsg)
	histCopy := make([]openmultiagent.LLMMessage, len(a.messageHistory))
	copy(histCopy, a.messageHistory)
	a.mu.Unlock()

	result, err := a.executeRun(histCopy, nil)
	if err != nil {
		return nil, err
	}

	a.mu.Lock()
	a.messageHistory = append(a.messageHistory, result.Messages...)
	a.mu.Unlock()
	return result, nil
}

// RestoreMessages replaces the agent's conversation history with the given messages.
// Use this to resume a previously saved session (see utils.SessionStore).
func (a *Agent) RestoreMessages(messages []openmultiagent.LLMMessage) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.messageHistory = make([]openmultiagent.LLMMessage, len(messages))
	copy(a.messageHistory, messages)
}

// Messages returns a snapshot of the current conversation history.
func (a *Agent) Messages() []openmultiagent.LLMMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]openmultiagent.LLMMessage, len(a.messageHistory))
	copy(out, a.messageHistory)
	return out
}

// Stream streams a fresh-conversation response, returning a channel of StreamEvents.
func (a *Agent) Stream(prompt string) <-chan openmultiagent.StreamEvent {
	ch := make(chan openmultiagent.StreamEvent, 32)
	go func() {
		defer close(ch)
		messages := []openmultiagent.LLMMessage{
			{Role: "user", Content: []openmultiagent.ContentBlock{openmultiagent.NewTextContent(prompt)}},
		}
		runner, err := a.getRunner()
		if err != nil {
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventError, Data: err}
			return
		}
		a.transitionTo(openmultiagent.AgentStatusRunning)
		for event := range runner.Stream(messages, RunOptions{}) {
			switch event.Type {
			case openmultiagent.StreamEventDone:
				if result, ok := event.Data.(*RunResult); ok {
					a.mu.Lock()
					a.state.TokenUsage = openmultiagent.AddUsage(a.state.TokenUsage, result.TokenUsage)
					a.mu.Unlock()
					a.transitionTo(openmultiagent.AgentStatusCompleted)
				}
			case openmultiagent.StreamEventError:
				if err, ok := event.Data.(error); ok {
					a.transitionToError(err)
				}
			}
			ch <- event
		}
	}()
	return ch
}

// GetState returns a snapshot of the current agent state.
func (a *Agent) GetState() openmultiagent.AgentState {
	a.mu.Lock()
	defer a.mu.Unlock()
	msgs := make([]openmultiagent.LLMMessage, len(a.state.Messages))
	copy(msgs, a.state.Messages)
	return openmultiagent.AgentState{
		Status:     a.state.Status,
		Messages:   msgs,
		TokenUsage: a.state.TokenUsage,
		Error:      a.state.Error,
	}
}

// GetHistory returns a copy of the persistent message history.
func (a *Agent) GetHistory() []openmultiagent.LLMMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	result := make([]openmultiagent.LLMMessage, len(a.messageHistory))
	copy(result, a.messageHistory)
	return result
}

// Reset clears history and returns state to idle.
func (a *Agent) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.messageHistory = nil
	a.state = openmultiagent.AgentState{
		Status:     openmultiagent.AgentStatusIdle,
		TokenUsage: zeroUsage,
	}
}

// AddTool registers a new tool with this agent's tool registry.
func (a *Agent) AddTool(t openmultiagent.ToolDefinition) {
	a.toolRegistry.Register(t)
}

// RemoveTool deregisters a tool by name.
func (a *Agent) RemoveTool(name string) {
	a.toolRegistry.Unregister(name)
}

// GetTools returns the names of all currently registered tools.
func (a *Agent) GetTools() []string {
	tools := a.toolRegistry.List()
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.ToolName()
	}
	return names
}

// BuildToolContext constructs a ToolUseContext that identifies this agent.
func (a *Agent) BuildToolContext() openmultiagent.ToolUseContext {
	role := a.Config.SystemPrompt
	if len(role) > 60 {
		role = role[:60]
	}
	if role == "" {
		role = "assistant"
	}
	return openmultiagent.ToolUseContext{
		Agent: openmultiagent.AgentInfo{
			Name:  a.Name,
			Role:  role,
			Model: a.Config.Model,
		},
	}
}

// ---------------------------------------------------------------------------
// Private
// ---------------------------------------------------------------------------

func (a *Agent) executeRun(messages []openmultiagent.LLMMessage, callerOpts *RunOptions) (*openmultiagent.AgentRunResult, error) {
	a.transitionTo(openmultiagent.AgentStatusRunning)
	agentStartMs := time.Now().UnixMilli()

	runner, err := a.getRunner()
	if err != nil {
		a.transitionToError(err)
		return &openmultiagent.AgentRunResult{Success: false, Output: err.Error()}, nil
	}

	opts := RunOptions{}
	if callerOpts != nil {
		opts = *callerOpts
	}

	// Wrap onMessage to also update internal state.
	origOnMessage := opts.OnMessage
	opts.OnMessage = func(msg openmultiagent.LLMMessage) {
		a.mu.Lock()
		a.state.Messages = append(a.state.Messages, msg)
		a.mu.Unlock()
		if origOnMessage != nil {
			origOnMessage(msg)
		}
	}

	// Auto-generate runId when onTrace is provided but runId is missing.
	if opts.OnTrace != nil && opts.RunID == "" {
		opts.RunID = utils.GenerateRunID()
	}

	result, runErr := runner.Run(messages, opts)
	if runErr != nil {
		a.transitionToError(runErr)
		return &openmultiagent.AgentRunResult{Success: false, Output: runErr.Error()}, nil
	}

	a.mu.Lock()
	a.state.TokenUsage = openmultiagent.AddUsage(a.state.TokenUsage, result.TokenUsage)
	a.mu.Unlock()

	// Structured output validation.
	if a.Config.OutputSchema != nil {
		validated, validErr := a.validateStructuredOutput(messages, result, runner, opts)
		a.emitAgentTrace(callerOpts, agentStartMs, validated)
		return validated, validErr
	}

	a.transitionTo(openmultiagent.AgentStatusCompleted)
	agentResult := toAgentRunResult(result, true, nil)
	a.emitAgentTrace(callerOpts, agentStartMs, agentResult)
	return agentResult, nil
}

func (a *Agent) validateStructuredOutput(
	originalMessages []openmultiagent.LLMMessage,
	result *RunResult,
	runner *AgentRunner,
	runOpts RunOptions,
) (*openmultiagent.AgentRunResult, error) {
	schema := a.Config.OutputSchema

	// First attempt.
	parsed, err := ExtractJSON(result.Output)
	if err == nil {
		validated, err2 := ValidateOutput(schema, parsed)
		if err2 == nil {
			a.transitionTo(openmultiagent.AgentStatusCompleted)
			return toAgentRunResult(result, true, validated), nil
		}
		err = err2
	}

	// Retry with error feedback.
	errorFeedback := openmultiagent.LLMMessage{
		Role: "user",
		Content: []openmultiagent.ContentBlock{
			openmultiagent.NewTextContent(
				"Your previous response did not produce valid JSON matching the required schema.\n\n" +
					"Error: " + err.Error() + "\n\n" +
					"Please try again. Respond with ONLY valid JSON, no other text.",
			),
		},
	}
	retryMessages := append(append(originalMessages, result.Messages...), errorFeedback)
	retryResult, retryErr := runner.Run(retryMessages, runOpts)
	if retryErr != nil {
		a.transitionTo(openmultiagent.AgentStatusCompleted)
		return toAgentRunResult(result, false, nil), nil
	}

	a.mu.Lock()
	a.state.TokenUsage = openmultiagent.AddUsage(a.state.TokenUsage, retryResult.TokenUsage)
	a.mu.Unlock()

	mergedTokenUsage := openmultiagent.AddUsage(result.TokenUsage, retryResult.TokenUsage)
	mergedMessages := append(result.Messages, append([]openmultiagent.LLMMessage{errorFeedback}, retryResult.Messages...)...)
	mergedToolCalls := append(result.ToolCalls, retryResult.ToolCalls...)

	parsed2, err2 := ExtractJSON(retryResult.Output)
	if err2 == nil {
		validated, err3 := ValidateOutput(schema, parsed2)
		if err3 == nil {
			a.transitionTo(openmultiagent.AgentStatusCompleted)
			return &openmultiagent.AgentRunResult{
				Success:    true,
				Output:     retryResult.Output,
				Messages:   mergedMessages,
				TokenUsage: mergedTokenUsage,
				ToolCalls:  mergedToolCalls,
				Structured: validated,
			}, nil
		}
	}

	a.transitionTo(openmultiagent.AgentStatusCompleted)
	return &openmultiagent.AgentRunResult{
		Success:    false,
		Output:     retryResult.Output,
		Messages:   mergedMessages,
		TokenUsage: mergedTokenUsage,
		ToolCalls:  mergedToolCalls,
	}, nil
}

func (a *Agent) emitAgentTrace(opts *RunOptions, startMs int64, result *openmultiagent.AgentRunResult) {
	if opts == nil || opts.OnTrace == nil {
		return
	}
	endMs := time.Now().UnixMilli()
	agentName := opts.TraceAgent
	if agentName == "" {
		agentName = a.Name
	}
	turns := 0
	for _, m := range result.Messages {
		if m.Role == "assistant" {
			turns++
		}
	}
	utils.EmitTrace(opts.OnTrace, openmultiagent.TraceEvent{
		Type: openmultiagent.TraceEventAgent,
		Agent: &openmultiagent.AgentTrace{
			TraceEventBase: openmultiagent.TraceEventBase{
				RunID:      opts.RunID,
				Type:       openmultiagent.TraceEventAgent,
				StartMs:    startMs,
				EndMs:      endMs,
				DurationMs: endMs - startMs,
				Agent:      agentName,
				TaskID:     opts.TaskID,
			},
			Turns:     turns,
			Tokens:    result.TokenUsage,
			ToolCalls: len(result.ToolCalls),
		},
	})
}

func (a *Agent) transitionTo(status openmultiagent.AgentStatus) {
	a.mu.Lock()
	a.state.Status = status
	a.mu.Unlock()
}

func (a *Agent) transitionToError(err error) {
	a.mu.Lock()
	a.state.Status = openmultiagent.AgentStatusError
	a.state.Error = err
	a.mu.Unlock()
}

func toAgentRunResult(result *RunResult, success bool, structured any) *openmultiagent.AgentRunResult {
	return &openmultiagent.AgentRunResult{
		Success:    success,
		Output:     result.Output,
		Messages:   result.Messages,
		TokenUsage: result.TokenUsage,
		ToolCalls:  result.ToolCalls,
		Structured: structured,
	}
}
