// Package tool provides the tool definition framework, registry, and executor.
package tool

import (
	"fmt"
	"sync"

	openmultiagent "open-multi-agent"
	"open-multi-agent/utils"
)

// ToolExecutor executes tools from a ToolRegistry, enforcing a concurrency
// limit for batch execution. All errors are captured as ToolResult objects
// with IsError=true so the agent runner can forward them to the LLM.
type ToolExecutor struct {
	registry  *ToolRegistry
	semaphore *utils.Semaphore
	hooks     *openmultiagent.HookSet
}

// NewToolExecutor creates a ToolExecutor with the given max concurrency (default 4).
func NewToolExecutor(registry *ToolRegistry, maxConcurrency int) *ToolExecutor {
	if maxConcurrency <= 0 {
		maxConcurrency = 4
	}
	return &ToolExecutor{
		registry:  registry,
		semaphore: utils.NewSemaphore(maxConcurrency),
	}
}

// WithHooks attaches hook callbacks to the executor. Returns the executor for chaining.
func (e *ToolExecutor) WithHooks(hooks *openmultiagent.HookSet) *ToolExecutor {
	e.hooks = hooks
	return e
}

// Execute runs a single tool by name, invoking pre/post hooks when registered.
// Errors are caught and returned as ToolResult{IsError: true} — never panics.
func (e *ToolExecutor) Execute(toolName string, input map[string]any, ctx openmultiagent.ToolUseContext) openmultiagent.ToolResult {
	tool := e.registry.Get(toolName)
	if tool == nil {
		return errResult(fmt.Sprintf("tool %q is not registered in the ToolRegistry", toolName))
	}

	// --- PreToolUse hook ---
	if e.hooks != nil && e.hooks.PreToolUse != nil {
		pre := e.hooks.PreToolUse(openmultiagent.PreToolUseEvent{
			ToolName: toolName,
			Input:    input,
			Context:  ctx,
		})
		if pre != nil {
			switch pre.Decision {
			case openmultiagent.HookDecisionBlock:
				reason := pre.Reason
				if reason == "" {
					reason = fmt.Sprintf("tool %q was blocked by a PreToolUse hook", toolName)
				}
				return errResult(reason)
			case openmultiagent.HookDecisionReplace:
				if pre.Override != nil {
					return *pre.Override
				}
			case openmultiagent.HookDecisionContinue:
				if pre.ModifiedInput != nil {
					input = pre.ModifiedInput
				}
			}
		}
	}

	result, err := tool.Execute(input, ctx)
	if err != nil {
		result = errResult(fmt.Sprintf("tool %q threw an error: %s", toolName, err.Error()))
	}

	// --- PostToolUse hook ---
	if e.hooks != nil && e.hooks.PostToolUse != nil {
		post := e.hooks.PostToolUse(openmultiagent.PostToolUseEvent{
			ToolName: toolName,
			Input:    input,
			Result:   result,
			Context:  ctx,
		})
		if post != nil && post.ModifiedResult != nil {
			result = *post.ModifiedResult
		}
	}

	return result
}

// BatchToolCall describes one call in a batch execution.
type BatchToolCall struct {
	ID    string
	Name  string
	Input map[string]any
}

// ExecuteBatch runs multiple tool calls in parallel, honouring the concurrency limit.
// Returns a map from call ID to ToolResult. Every call is guaranteed to produce an entry.
func (e *ToolExecutor) ExecuteBatch(calls []BatchToolCall, ctx openmultiagent.ToolUseContext) map[string]openmultiagent.ToolResult {
	results := make(map[string]openmultiagent.ToolResult, len(calls))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, call := range calls {
		call := call
		wg.Add(1)
		go func() {
			defer wg.Done()
			var result openmultiagent.ToolResult
			e.semaphore.Run(func() {
				result = e.Execute(call.Name, call.Input, ctx)
			})
			mu.Lock()
			results[call.ID] = result
			mu.Unlock()
		}()
	}

	wg.Wait()
	return results
}

func errResult(msg string) openmultiagent.ToolResult {
	return openmultiagent.ToolResult{Data: msg, IsError: true}
}
