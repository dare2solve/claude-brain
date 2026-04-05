// Package agent provides the agent execution layer for the multi-agent framework.
package agent

import (
	"fmt"
	"time"

	openmultiagent "open-multi-agent"
	"open-multi-agent/tool"
	"open-multi-agent/utils"
)

// RunnerOptions is the static configuration for an AgentRunner instance.
type RunnerOptions struct {
	Model        string
	SystemPrompt string
	MaxTurns     int
	MaxTokens    int
	Temperature  *float64
	AllowedTools []string
	AgentName    string
	AgentRole    string
}

// RunOptions holds per-call callbacks for observing tool execution.
type RunOptions struct {
	OnToolCall   func(name string, input map[string]any)
	OnToolResult func(name string, result openmultiagent.ToolResult)
	OnMessage    func(message openmultiagent.LLMMessage)
	OnTrace      func(event openmultiagent.TraceEvent)
	RunID        string
	TaskID       string
	TraceAgent   string
}

// RunResult is the aggregated result returned when a full run completes.
type RunResult struct {
	Messages   []openmultiagent.LLMMessage
	Output     string
	ToolCalls  []openmultiagent.ToolCallRecord
	TokenUsage openmultiagent.TokenUsage
	Turns      int
}

// AgentRunner drives a full agentic conversation: LLM calls, tool execution, looping.
type AgentRunner struct {
	adapter      openmultiagent.LLMAdapter
	toolRegistry *tool.ToolRegistry
	toolExecutor *tool.ToolExecutor
	options      RunnerOptions
	maxTurns     int
}

// NewAgentRunner creates an AgentRunner.
func NewAgentRunner(
	adapter openmultiagent.LLMAdapter,
	registry *tool.ToolRegistry,
	executor *tool.ToolExecutor,
	options RunnerOptions,
) *AgentRunner {
	maxTurns := options.MaxTurns
	if maxTurns <= 0 {
		maxTurns = 10
	}
	return &AgentRunner{
		adapter:      adapter,
		toolRegistry: registry,
		toolExecutor: executor,
		options:      options,
		maxTurns:     maxTurns,
	}
}

// Run executes a complete conversation starting from messages.
// It collects all events from the internal Stream channel and returns the final RunResult.
func (r *AgentRunner) Run(messages []openmultiagent.LLMMessage, opts RunOptions) (*RunResult, error) {
	var finalResult *RunResult
	for event := range r.Stream(messages, opts) {
		if event.Type == openmultiagent.StreamEventDone {
			if result, ok := event.Data.(*RunResult); ok {
				finalResult = result
			}
		} else if event.Type == openmultiagent.StreamEventError {
			if err, ok := event.Data.(error); ok {
				return nil, err
			}
		}
	}
	if finalResult == nil {
		finalResult = &RunResult{}
	}
	return finalResult, nil
}

// Stream runs the conversation and sends StreamEvents to the returned channel.
func (r *AgentRunner) Stream(initialMessages []openmultiagent.LLMMessage, opts RunOptions) <-chan openmultiagent.StreamEvent {
	ch := make(chan openmultiagent.StreamEvent, 64)
	go func() {
		defer close(ch)
		r.runLoop(ch, initialMessages, opts)
	}()
	return ch
}

func (r *AgentRunner) runLoop(
	ch chan<- openmultiagent.StreamEvent,
	initialMessages []openmultiagent.LLMMessage,
	opts RunOptions,
) {
	conversationMessages := make([]openmultiagent.LLMMessage, len(initialMessages))
	copy(conversationMessages, initialMessages)

	var totalUsage openmultiagent.TokenUsage
	var allToolCalls []openmultiagent.ToolCallRecord
	var finalOutput string
	turns := 0

	// Build tool defs once.
	allDefs := r.toolRegistry.ToToolDefs()
	var toolDefs []openmultiagent.LLMToolDef
	if len(r.options.AllowedTools) > 0 {
		allowed := make(map[string]bool, len(r.options.AllowedTools))
		for _, name := range r.options.AllowedTools {
			allowed[name] = true
		}
		for _, d := range allDefs {
			if allowed[d.Name] {
				toolDefs = append(toolDefs, d)
			}
		}
	} else {
		toolDefs = allDefs
	}

	chatOptions := openmultiagent.LLMChatOptions{
		Model:        r.options.Model,
		MaxTokens:    r.options.MaxTokens,
		Temperature:  r.options.Temperature,
		SystemPrompt: r.options.SystemPrompt,
	}
	if len(toolDefs) > 0 {
		chatOptions.Tools = toolDefs
	}

	defer func() {
		if rec := recover(); rec != nil {
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventError, Data: fmt.Errorf("panic in runner: %v", rec)}
		}
	}()

	for {
		if turns >= r.maxTurns {
			break
		}
		turns++

		// Step 1: call the LLM.
		llmStartMs := time.Now().UnixMilli()
		response, err := r.adapter.Chat(conversationMessages, chatOptions)
		if err != nil {
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventError, Data: err}
			return
		}
		llmEndMs := time.Now().UnixMilli()

		if opts.OnTrace != nil {
			agentName := opts.TraceAgent
			if agentName == "" {
				agentName = r.options.AgentName
			}
			if agentName == "" {
				agentName = "unknown"
			}
			runID := opts.RunID
			utils.EmitTrace(opts.OnTrace, openmultiagent.TraceEvent{
				Type: openmultiagent.TraceEventLLMCall,
				LLMCall: &openmultiagent.LLMCallTrace{
					TraceEventBase: openmultiagent.TraceEventBase{
						RunID:      runID,
						Type:       openmultiagent.TraceEventLLMCall,
						StartMs:    llmStartMs,
						EndMs:      llmEndMs,
						DurationMs: llmEndMs - llmStartMs,
						Agent:      agentName,
						TaskID:     opts.TaskID,
					},
					Model:  r.options.Model,
					Turn:   turns,
					Tokens: response.Usage,
				},
			})
		}

		totalUsage = openmultiagent.AddUsage(totalUsage, response.Usage)

		// Step 2: build assistant message.
		assistantMessage := openmultiagent.LLMMessage{
			Role:    "assistant",
			Content: response.Content,
		}
		conversationMessages = append(conversationMessages, assistantMessage)
		if opts.OnMessage != nil {
			opts.OnMessage(assistantMessage)
		}

		// Yield text.
		turnText := extractText(response.Content)
		if turnText != "" {
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventText, Data: turnText}
		}

		// Yield tool_use blocks.
		toolUseBlocks := extractToolUseBlocks(response.Content)
		for _, block := range toolUseBlocks {
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventToolUse, Data: block}
		}

		// Step 3: decide whether to continue.
		if len(toolUseBlocks) == 0 {
			finalOutput = turnText
			break
		}

		// Step 4: execute all tool calls in parallel.
		toolCtx := openmultiagent.ToolUseContext{
			Agent: openmultiagent.AgentInfo{
				Name:  r.options.AgentName,
				Role:  r.options.AgentRole,
				Model: r.options.Model,
			},
		}

		type execResult struct {
			resultBlock openmultiagent.ContentBlock
			record      openmultiagent.ToolCallRecord
		}

		execResults := make([]execResult, len(toolUseBlocks))
		var wg utils.Semaphore
		wgSem := utils.NewSemaphore(len(toolUseBlocks))
		for i, block := range toolUseBlocks {
			i, block := i, block
			go func() {
				defer wgSem.Release()
				if opts.OnToolCall != nil {
					opts.OnToolCall(block.Name, block.Input)
				}
				startTime := time.Now().UnixMilli()
				result := r.toolExecutor.Execute(block.Name, block.Input, toolCtx)
				endTime := time.Now().UnixMilli()
				duration := endTime - startTime

				if opts.OnToolResult != nil {
					opts.OnToolResult(block.Name, result)
				}
				if opts.OnTrace != nil {
					agentName := opts.TraceAgent
					if agentName == "" {
						agentName = r.options.AgentName
					}
					utils.EmitTrace(opts.OnTrace, openmultiagent.TraceEvent{
						Type: openmultiagent.TraceEventToolCall,
						ToolCall: &openmultiagent.ToolCallTrace{
							TraceEventBase: openmultiagent.TraceEventBase{
								RunID:      opts.RunID,
								Type:       openmultiagent.TraceEventToolCall,
								StartMs:    startTime,
								EndMs:      endTime,
								DurationMs: duration,
								Agent:      agentName,
								TaskID:     opts.TaskID,
							},
							Tool:    block.Name,
							IsError: result.IsError,
						},
					})
				}

				execResults[i] = execResult{
					resultBlock: openmultiagent.NewToolResultContent(block.ID, result.Data, result.IsError),
					record: openmultiagent.ToolCallRecord{
						ToolName: block.Name,
						Input:    block.Input,
						Output:   result.Data,
						Duration: duration,
					},
				}
			}()
			wgSem.Acquire()
		}
		// Wait for all goroutines — drain the semaphore.
		_ = wg

		for i := 0; i < len(toolUseBlocks); i++ {
			wgSem.Acquire()
			wgSem.Release()
		}

		// Step 5: accumulate results and build tool-result message.
		var toolResultBlocks []openmultiagent.ContentBlock
		for _, er := range execResults {
			allToolCalls = append(allToolCalls, er.record)
			toolResultBlocks = append(toolResultBlocks, er.resultBlock)
			ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventToolResult, Data: er.resultBlock.ToolResult}
		}

		toolResultMessage := openmultiagent.LLMMessage{
			Role:    "user",
			Content: toolResultBlocks,
		}
		conversationMessages = append(conversationMessages, toolResultMessage)
		if opts.OnMessage != nil {
			opts.OnMessage(toolResultMessage)
		}
	}

	// If loop exited due to maxTurns, use whatever text was last emitted.
	if finalOutput == "" {
		for i := len(conversationMessages) - 1; i >= 0; i-- {
			if conversationMessages[i].Role == "assistant" {
				finalOutput = extractText(conversationMessages[i].Content)
				break
			}
		}
	}

	runResult := &RunResult{
		Messages:   conversationMessages[len(initialMessages):],
		Output:     finalOutput,
		ToolCalls:  allToolCalls,
		TokenUsage: totalUsage,
		Turns:      turns,
	}
	ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventDone, Data: runResult}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func extractText(content []openmultiagent.ContentBlock) string {
	var sb string
	for _, b := range content {
		if b.Type == openmultiagent.ContentBlockText && b.Text != nil {
			sb += b.Text.Text
		}
	}
	return sb
}

func extractToolUseBlocks(content []openmultiagent.ContentBlock) []openmultiagent.ToolUseBlock {
	var result []openmultiagent.ToolUseBlock
	for _, b := range content {
		if b.Type == openmultiagent.ContentBlockToolUse && b.ToolUse != nil {
			result = append(result, *b.ToolUse)
		}
	}
	return result
}
