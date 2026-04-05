// Package openmultiagent provides core type definitions for the multi-agent orchestration framework.
package openmultiagent

import "time"

// ---------------------------------------------------------------------------
// Content blocks
// ---------------------------------------------------------------------------

// TextBlock is plain-text content produced by a model or supplied by the user.
type TextBlock struct {
	Type string `json:"type"` // always "text"
	Text string `json:"text"`
}

// ToolUseBlock is a request by the model to invoke a named tool with structured input.
type ToolUseBlock struct {
	Type  string         `json:"type"` // always "tool_use"
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

// ToolResultBlock is the result of executing a tool.
type ToolResultBlock struct {
	Type      string `json:"type"` // always "tool_result"
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
	IsError   bool   `json:"is_error,omitempty"`
}

// ImageSource holds a base64-encoded image.
type ImageSource struct {
	Type      string `json:"type"` // always "base64"
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

// ImageBlock is a base64-encoded image passed to or returned from a model.
type ImageBlock struct {
	Type   string      `json:"type"` // always "image"
	Source ImageSource `json:"source"`
}

// ContentBlockType identifies which variant is active in a ContentBlock.
type ContentBlockType string

const (
	ContentBlockText       ContentBlockType = "text"
	ContentBlockToolUse    ContentBlockType = "tool_use"
	ContentBlockToolResult ContentBlockType = "tool_result"
	ContentBlockImage      ContentBlockType = "image"
)

// ContentBlock is a discriminated union of all content block variants.
type ContentBlock struct {
	Type ContentBlockType

	// Exactly one of these will be set depending on Type.
	Text       *TextBlock
	ToolUse    *ToolUseBlock
	ToolResult *ToolResultBlock
	Image      *ImageBlock
}

// NewTextContent creates a ContentBlock wrapping a TextBlock.
func NewTextContent(text string) ContentBlock {
	return ContentBlock{Type: ContentBlockText, Text: &TextBlock{Type: "text", Text: text}}
}

// NewToolUseContent creates a ContentBlock wrapping a ToolUseBlock.
func NewToolUseContent(id, name string, input map[string]any) ContentBlock {
	return ContentBlock{Type: ContentBlockToolUse, ToolUse: &ToolUseBlock{Type: "tool_use", ID: id, Name: name, Input: input}}
}

// NewToolResultContent creates a ContentBlock wrapping a ToolResultBlock.
func NewToolResultContent(toolUseID, content string, isError bool) ContentBlock {
	return ContentBlock{Type: ContentBlockToolResult, ToolResult: &ToolResultBlock{Type: "tool_result", ToolUseID: toolUseID, Content: content, IsError: isError}}
}

// NewImageContent creates a ContentBlock wrapping an ImageBlock.
func NewImageContent(mediaType, data string) ContentBlock {
	return ContentBlock{Type: ContentBlockImage, Image: &ImageBlock{Type: "image", Source: ImageSource{Type: "base64", MediaType: mediaType, Data: data}}}
}

// ---------------------------------------------------------------------------
// LLM messages & responses
// ---------------------------------------------------------------------------

// LLMMessage is a single message in a conversation thread.
type LLMMessage struct {
	Role    string         `json:"role"` // "user" or "assistant"
	Content []ContentBlock `json:"content"`
}

// TokenUsage tracks token counts for a single API call.
type TokenUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// AddUsage sums two TokenUsage values.
func AddUsage(a, b TokenUsage) TokenUsage {
	return TokenUsage{
		InputTokens:  a.InputTokens + b.InputTokens,
		OutputTokens: a.OutputTokens + b.OutputTokens,
	}
}

// LLMResponse is the normalised response returned by every LLMAdapter implementation.
type LLMResponse struct {
	ID         string         `json:"id"`
	Content    []ContentBlock `json:"content"`
	Model      string         `json:"model"`
	StopReason string         `json:"stop_reason"`
	Usage      TokenUsage     `json:"usage"`
}

// ---------------------------------------------------------------------------
// Streaming
// ---------------------------------------------------------------------------

// StreamEventType identifies a stream event.
type StreamEventType string

const (
	StreamEventText       StreamEventType = "text"
	StreamEventToolUse    StreamEventType = "tool_use"
	StreamEventToolResult StreamEventType = "tool_result"
	StreamEventDone       StreamEventType = "done"
	StreamEventError      StreamEventType = "error"
)

// StreamEvent is a discrete event emitted during streaming generation.
type StreamEvent struct {
	Type StreamEventType
	Data any // string (text), ToolUseBlock, ToolResultBlock, LLMResponse, or error
}

// ---------------------------------------------------------------------------
// Tool definitions
// ---------------------------------------------------------------------------

// LLMToolDef is the serialisable tool schema sent to the LLM provider.
type LLMToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolUseContext is injected into every tool execution.
type ToolUseContext struct {
	Agent    AgentInfo
	Team     *TeamInfo
	CWD      string
	Metadata map[string]any
}

// AgentInfo is a minimal descriptor for the agent invoking a tool.
type AgentInfo struct {
	Name  string
	Role  string
	Model string
}

// TeamInfo describes a team of agents with shared memory.
type TeamInfo struct {
	Name        string
	Agents      []string
	SharedMemory MemoryStore
}

// ToolResult is the value returned by a tool's Execute function.
type ToolResult struct {
	Data    string
	IsError bool
}

// ToolDefinition describes a tool registered with the framework.
type ToolDefinition interface {
	ToolName() string
	ToolDescription() string
	ToolInputSchema() map[string]any
	Execute(input map[string]any, ctx ToolUseContext) (ToolResult, error)
}

// ---------------------------------------------------------------------------
// Agent
// ---------------------------------------------------------------------------

// AgentConfig is the static configuration for a single agent.
type AgentConfig struct {
	Name         string
	Model        string
	Provider     string // "anthropic" | "copilot" | "openai" — defaults to "anthropic"
	BaseURL      string
	APIKey       string
	SystemPrompt string
	Tools        []string // names of tools available to this agent
	MaxTurns     int
	MaxTokens    int
	Temperature  *float64
	// OutputSchema is a JSON Schema (map[string]any) for structured output validation.
	// When set, the agent's final output is parsed as JSON and validated.
	OutputSchema map[string]any
	// Adapter overrides the Provider/APIKey/BaseURL fields with a custom LLMAdapter.
	// Use this to plug in any LLM backend (local models, proxies, custom APIs).
	// When set, Provider/APIKey/BaseURL are ignored.
	Adapter LLMAdapter
}

// AgentStatus represents lifecycle states tracked during an agent run.
type AgentStatus string

const (
	AgentStatusIdle      AgentStatus = "idle"
	AgentStatusRunning   AgentStatus = "running"
	AgentStatusCompleted AgentStatus = "completed"
	AgentStatusError     AgentStatus = "error"
)

// AgentState is the lifecycle state tracked during an agent run.
type AgentState struct {
	Status     AgentStatus
	Messages   []LLMMessage
	TokenUsage TokenUsage
	Error      error
}

// ToolCallRecord is a single recorded tool invocation within a run.
type ToolCallRecord struct {
	ToolName string
	Input    map[string]any
	Output   string
	Duration int64 // milliseconds
}

// AgentRunResult is the final result produced when an agent run completes or fails.
type AgentRunResult struct {
	Success    bool
	Output     string
	Messages   []LLMMessage
	TokenUsage TokenUsage
	ToolCalls  []ToolCallRecord
	Structured any // parsed structured output when OutputSchema is set
}

// ---------------------------------------------------------------------------
// Team
// ---------------------------------------------------------------------------

// TeamConfig is the static configuration for a team of cooperating agents.
type TeamConfig struct {
	Name           string
	Agents         []AgentConfig
	SharedMemory   bool
	MaxConcurrency int
}

// TeamRunResult is the aggregated result for a full team run.
type TeamRunResult struct {
	Success         bool
	AgentResults    map[string]*AgentRunResult
	TotalTokenUsage TokenUsage
}

// ---------------------------------------------------------------------------
// Task
// ---------------------------------------------------------------------------

// TaskStatus defines valid states for a Task.
type TaskStatus string

const (
	TaskStatusPending    TaskStatus = "pending"
	TaskStatusInProgress TaskStatus = "in_progress"
	TaskStatusCompleted  TaskStatus = "completed"
	TaskStatusFailed     TaskStatus = "failed"
	TaskStatusBlocked    TaskStatus = "blocked"
)

// Task is a discrete unit of work tracked by the orchestrator.
type Task struct {
	ID           string
	Title        string
	Description  string
	Status       TaskStatus
	Assignee     string
	DependsOn    []string
	Result       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	MaxRetries   int
	RetryDelayMs int
	RetryBackoff float64
}

// ---------------------------------------------------------------------------
// Orchestrator
// ---------------------------------------------------------------------------

// OrchestratorEventType identifies an orchestrator progress event.
type OrchestratorEventType string

const (
	OrchestratorEventAgentStart    OrchestratorEventType = "agent_start"
	OrchestratorEventAgentComplete OrchestratorEventType = "agent_complete"
	OrchestratorEventTaskStart     OrchestratorEventType = "task_start"
	OrchestratorEventTaskComplete  OrchestratorEventType = "task_complete"
	OrchestratorEventTaskRetry     OrchestratorEventType = "task_retry"
	OrchestratorEventMessage       OrchestratorEventType = "message"
	OrchestratorEventError         OrchestratorEventType = "error"
)

// OrchestratorEvent is a progress event emitted by the orchestrator during a run.
type OrchestratorEvent struct {
	Type  OrchestratorEventType
	Agent string
	Task  string
	Data  any
}

// OrchestratorConfig is the top-level configuration for the orchestrator.
type OrchestratorConfig struct {
	MaxConcurrency  int
	DefaultModel    string
	DefaultProvider string
	DefaultBaseURL  string
	DefaultAPIKey   string
	OnProgress      func(event OrchestratorEvent)
	OnTrace         func(event TraceEvent)
}

// ---------------------------------------------------------------------------
// Trace events — lightweight observability spans
// ---------------------------------------------------------------------------

// TraceEventType discriminates trace events.
type TraceEventType string

const (
	TraceEventLLMCall  TraceEventType = "llm_call"
	TraceEventToolCall TraceEventType = "tool_call"
	TraceEventTask     TraceEventType = "task"
	TraceEventAgent    TraceEventType = "agent"
)

// TraceEventBase contains shared fields present on every trace event.
type TraceEventBase struct {
	RunID      string
	Type       TraceEventType
	StartMs    int64
	EndMs      int64
	DurationMs int64
	Agent      string
	TaskID     string
}

// LLMCallTrace is emitted for each LLM API call (one per agent turn).
type LLMCallTrace struct {
	TraceEventBase
	Model  string
	Turn   int
	Tokens TokenUsage
}

// ToolCallTrace is emitted for each tool execution.
type ToolCallTrace struct {
	TraceEventBase
	Tool    string
	IsError bool
}

// TaskTrace is emitted when a task completes.
type TaskTrace struct {
	TraceEventBase
	TaskTitle string
	Success   bool
	Retries   int
}

// AgentTrace is emitted when an agent run completes.
type AgentTrace struct {
	TraceEventBase
	Turns     int
	Tokens    TokenUsage
	ToolCalls int
}

// TraceEvent is a discriminated union of all trace event types.
type TraceEvent struct {
	Type TraceEventType

	LLMCall  *LLMCallTrace
	ToolCall *ToolCallTrace
	Task     *TaskTrace
	Agent    *AgentTrace
}

// ---------------------------------------------------------------------------
// Memory
// ---------------------------------------------------------------------------

// MemoryEntry is a single key-value record stored in a MemoryStore.
type MemoryEntry struct {
	Key       string
	Value     string
	Metadata  map[string]any
	CreatedAt time.Time
}

// MemoryStore is a persistent (or in-memory) key-value store shared across agents.
type MemoryStore interface {
	Get(key string) (*MemoryEntry, error)
	Set(key, value string, metadata map[string]any) error
	List() ([]*MemoryEntry, error)
	Delete(key string) error
	Clear() error
}

// TaskSpec is used by RunTasks to define tasks with optional retry configuration.
type TaskSpec struct {
	Title        string
	Description  string
	Assignee     string
	DependsOn    []string
	MaxRetries   int
	RetryDelayMs int
	RetryBackoff float64
}

// ---------------------------------------------------------------------------
// Hooks — pre/post tool-use lifecycle callbacks
// ---------------------------------------------------------------------------

// HookDecision controls whether the tool call should proceed.
type HookDecision string

const (
	HookDecisionContinue HookDecision = "continue" // proceed normally
	HookDecisionBlock    HookDecision = "block"     // abort the tool call
	HookDecisionReplace  HookDecision = "replace"   // use HookResult.Override as the result
)

// PreToolUseEvent is passed to PreToolUse hooks before a tool executes.
type PreToolUseEvent struct {
	ToolName string
	Input    map[string]any
	Context  ToolUseContext
}

// PreToolUseResult is returned by a PreToolUse hook.
type PreToolUseResult struct {
	Decision HookDecision
	// Reason is shown to the LLM when Decision == HookDecisionBlock.
	Reason string
	// Override is used as the ToolResult when Decision == HookDecisionReplace.
	Override *ToolResult
	// ModifiedInput replaces the original input when non-nil and Decision == HookDecisionContinue.
	ModifiedInput map[string]any
}

// PostToolUseEvent is passed to PostToolUse hooks after a tool executes.
type PostToolUseEvent struct {
	ToolName string
	Input    map[string]any
	Result   ToolResult
	Context  ToolUseContext
}

// PostToolUseResult is returned by a PostToolUse hook.
type PostToolUseResult struct {
	// ModifiedResult replaces the original result when non-nil.
	ModifiedResult *ToolResult
}

// HookSet holds optional hook callbacks registered with a ToolExecutor.
type HookSet struct {
	// PreToolUse is called before every tool execution.
	// Return nil to use defaults (continue, no modification).
	PreToolUse func(event PreToolUseEvent) *PreToolUseResult

	// PostToolUse is called after every tool execution.
	// Return nil to leave the result unchanged.
	PostToolUse func(event PostToolUseEvent) *PostToolUseResult
}

// ---------------------------------------------------------------------------
// LLM adapter
// ---------------------------------------------------------------------------

// LLMChatOptions holds options shared by both chat and streaming calls.
type LLMChatOptions struct {
	Model        string
	Tools        []LLMToolDef
	MaxTokens    int
	Temperature  *float64
	SystemPrompt string
}

// LLMAdapter is the provider-agnostic interface every LLM backend must implement.
type LLMAdapter interface {
	AdapterName() string
	Chat(messages []LLMMessage, options LLMChatOptions) (*LLMResponse, error)
	Stream(messages []LLMMessage, options LLMChatOptions) <-chan StreamEvent
}
