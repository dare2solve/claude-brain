# open-multi-agent — Go Multi-Agent Framework

A production-oriented **Go framework for orchestrating multi-agent AI workflows**. Supports parallel task execution, dependency-aware pipelines, multiple LLM providers, built-in tools, hooks, session persistence, MCP clients, and more.

---

## Architecture

```
open-multi-agent/
├── Makefile                     # make run-01..15, make check, make clean
├── types.go                     # All public interfaces and type definitions
├── utils/
│   ├── semaphore.go             # Counting semaphore for concurrency control
│   ├── trace.go                 # Observability trace helpers
│   ├── compact.go               # Message history compaction (token budget)
│   ├── usage.go                 # Token usage + USD cost tracker
│   ├── session.go               # Session persistence (save/load to disk)
│   └── claudemd.go              # CLAUDE.md discovery + system prompt injection
├── memory/
│   ├── store.go                 # In-memory key-value store
│   └── shared.go                # Namespaced shared memory for agent teams
├── task/
│   ├── task.go                  # Task creation, dependency ordering
│   └── queue.go                 # Event-driven dependency-aware task queue
├── tool/
│   ├── framework.go             # ToolRegistry + ToolDefinition interface
│   ├── executor.go              # Parallel execution with semaphore + hooks
│   └── builtin/
│       ├── bash.go              # Shell command execution
│       ├── file_read.go          # File reading with offset/limit
│       ├── file_write.go         # File writing
│       ├── file_edit.go          # Targeted string replacement
│       ├── grep.go              # Content search (ripgrep + Go fallback)
│       ├── glob.go              # File pattern search (**/*.go), sorted by mtime
│       ├── web_fetch.go         # HTTP GET with timeout/headers, 1 MB limit
│       ├── todo.go              # todo_write + todo_read (in-process task list)
│       ├── ask_user_question.go # Pause and ask the human a question via stdin
│       └── index.go             # RegisterBuiltInTools()
├── llm/
│   ├── adapter.go               # CreateAdapter() factory
│   ├── anthropic.go             # Anthropic Claude adapter
│   ├── openai.go                # OpenAI Chat Completions adapter
│   ├── openai_common.go         # Shared OpenAI wire-format helpers
│   └── copilot.go               # GitHub Copilot adapter (OAuth2 device flow)
├── agent/
│   ├── agent.go                 # Agent lifecycle + RestoreMessages / Messages
│   ├── runner.go                # Core conversation loop (LLM ↔ tools)
│   ├── pool.go                  # Concurrency-controlled agent pool
│   └── structured_output.go     # JSON schema validation + retry
├── team/
│   ├── team.go                  # Team: agent roster, messaging, task queue
│   └── messaging.go             # MessageBus: point-to-point + broadcast
├── mcp/
│   ├── client.go                # MCP client — JSON-RPC 2.0 over stdio subprocess
│   └── tool_adapter.go          # Wraps MCP tools as ToolDefinition + RegisterAll()
└── orchestrator/
    ├── scheduler.go             # Task-to-agent assignment strategies
    └── orchestrator.go          # OpenMultiAgent: RunAgent/RunTeam/RunTasks
```

### Core Execution Flow

**`OpenMultiAgent`** is the top-level API with three modes:

| Method | Description |
|--------|-------------|
| `RunAgent(config, prompt)` | Single agent, one-shot |
| `RunTeam(team, goal)` | Coordinator agent decomposes goal into task DAG, executes in dependency order |
| `RunTasks(team, tasks)` | Explicit pipeline with user-defined dependencies |

The **Coordinator Pattern** (`RunTeam`): a temporary coordinator agent receives the goal + agent roster, produces a JSON task array, `TaskQueue` resolves dependencies topologically — independent tasks run in parallel.

---

## Getting Started

### Option 1 — Run the examples directly

```bash
cd claude-code-go

# Set your API key
export ANTHROPIC_API_KEY=sk-ant-...

# Using Make (recommended)
make list            # show all available targets
make run-01          # single agent
make run-10          # hook system
make run-15          # custom LLM — no API key needed
make run-all         # run all examples sequentially

# Or directly with go run
go run ./examples/01-single-agent/
go run ./examples/10-hooks/

# Examples that also need OpenAI
export OPENAI_API_KEY=sk-...
make run-08          # or: go run ./examples/08-multi-model-team/
```

### Option 2 — Use as a library in your own project

**1. Clone the framework next to your project:**

```bash
git clone <repo> open-multi-agent
```

**2. Add a `replace` directive in your `go.mod`:**

```go
module myapp

go 1.21

require open-multi-agent v0.0.0

replace open-multi-agent => ../open-multi-agent
```

**3. Write your code and run:**

```bash
go mod tidy
ANTHROPIC_API_KEY=sk-ant-... go run .
```

---

## Installation

```bash
git clone <repo>
cd claude-code-go
go build ./...
```

**Runtime dependencies** (in `go.mod`):

```
github.com/anthropics/anthropic-sdk-go v0.2.0-alpha.8
github.com/openai/openai-go            v0.1.0-alpha.40
github.com/google/uuid                 v1.6.0
```

---

## Usage

### Single Agent

```go
import (
    openmultiagent "open-multi-agent"
    "open-multi-agent/orchestrator"
)

orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
    DefaultModel: "claude-sonnet-4-6",
})

result, err := orch.RunAgent(openmultiagent.AgentConfig{
    Name:         "assistant",
    SystemPrompt: "You are a helpful assistant.",
    MaxTurns:     5,
}, "Explain goroutines in Go.")

fmt.Println(result.Output)
```

### Team with Automatic Orchestration

```go
team, _ := orch.CreateTeam("research", openmultiagent.TeamConfig{
    Agents: []openmultiagent.AgentConfig{
        {Name: "researcher", Model: "claude-sonnet-4-6", SystemPrompt: "You research topics."},
        {Name: "writer",     Model: "claude-sonnet-4-6", SystemPrompt: "You write reports."},
    },
    SharedMemory: true,
})

result, err := orch.RunTeam(team, "Write a report on Go concurrency patterns.")
```

### Explicit Task Pipeline

```go
result, err := orch.RunTasks(team, []openmultiagent.TaskSpec{
    {Title: "Research", Description: "Research Go concurrency.",  Assignee: "researcher"},
    {Title: "Write",    Description: "Write the report.",         Assignee: "writer",
     DependsOn: []string{"Research"}},
})
```

### Multi-turn Conversation (Agent.Prompt)

```go
registry := tool.NewToolRegistry()
builtin.RegisterBuiltInTools(registry)
executor := tool.NewToolExecutor(registry, 4)

ag := agent.NewAgent(config, registry, executor)
ag.Prompt("My name is Alice.")
res, _ := ag.Prompt("What is my name?") // agent remembers
```

---

## Built-in Tools

| Tool | Description |
|------|-------------|
| `bash` | Execute shell commands with timeout |
| `file_read` | Read files with optional offset/limit |
| `file_write` | Write files (creates parent dirs) |
| `file_edit` | Targeted string replacement in files |
| `grep` | Content search (ripgrep if available, Go fallback) |
| `glob` | File pattern search (`**/*.go`), sorted by mtime |
| `web_fetch` | HTTP GET with configurable timeout/headers, 1 MB limit |
| `todo_write` | Replace the in-session task list |
| `todo_read` | Read the current task list |
| `ask_user_question` | Pause and prompt the user via stdin |

---

## Hook System

Attach pre/post callbacks to a `ToolExecutor` to intercept every tool call:

```go
executor := tool.NewToolExecutor(registry, 4).WithHooks(&openmultiagent.HookSet{
    PreToolUse: func(event openmultiagent.PreToolUseEvent) *openmultiagent.PreToolUseResult {
        if event.ToolName == "bash" {
            cmd, _ := event.Input["command"].(string)
            if strings.Contains(cmd, "rm -rf") {
                return &openmultiagent.PreToolUseResult{
                    Decision: openmultiagent.HookDecisionBlock,
                    Reason:   "Destructive commands are not allowed.",
                }
            }
        }
        return &openmultiagent.PreToolUseResult{Decision: openmultiagent.HookDecisionContinue}
    },
    PostToolUse: func(event openmultiagent.PostToolUseEvent) *openmultiagent.PostToolUseResult {
        log.Printf("tool=%s error=%v", event.ToolName, event.Result.IsError)
        return nil // leave result unchanged
    },
})
```

| `HookDecision` | Effect |
|----------------|--------|
| `HookDecisionContinue` | Proceed normally (optionally with `ModifiedInput`) |
| `HookDecisionBlock` | Abort — return `Reason` as error to the LLM |
| `HookDecisionReplace` | Skip execution, use `Override` as the result |

---

## Usage / Cost Tracker

```go
tracker := utils.NewUsageTracker(nil) // nil = built-in pricing table

tracker.Record(utils.UsageRecord{
    Agent: "assistant",
    Model: "claude-sonnet-4-6",
    Turn:  1,
    Usage: result.TokenUsage,
})

fmt.Println(tracker.Summary())
// Tokens: 1234 input / 567 output | Cache: 0 write / 0 read | Cost: $0.0042

fmt.Println(tracker.JSON()) // {"input_tokens":1234,"output_tokens":567,...}
```

Built-in pricing covers: `claude-opus-4-6`, `claude-sonnet-4-6`, `claude-haiku-4-5`, `gpt-4o`, `gpt-4o-mini`, `o1`, and more. Override with `tracker.SetPricing(model, ModelPricing{...})`.

---

## Session Persistence

Save and resume agent conversations across process restarts:

```go
store, _ := utils.NewSessionStore("/tmp/sessions")

// Save
sess := utils.NewSession("assistant", "claude-sonnet-4-6")
sess.AppendMessages(result.Messages, result.TokenUsage)
store.Save(sess)

// Resume
loaded, _ := store.Load(sess.ID)
ag.RestoreMessages(loaded.Messages)
ag.Prompt("What did we discuss earlier?") // agent remembers
```

---

## CLAUDE.md Injection

Automatically discover and inject project-level instructions into an agent's system prompt:

```go
// Walks from CWD upward to find CLAUDE.md files,
// also checks ~/.claude/CLAUDE.md for global rules.
injected, err := utils.InjectClaudeMD(".", baseSystemPrompt)

result, _ := orch.RunAgent(openmultiagent.AgentConfig{
    SystemPrompt: injected,
    ...
}, prompt)
```

---

## MCP Client

Connect to any [Model Context Protocol](https://modelcontextprotocol.io) server and use its tools:

```go
client, err := mcp.NewClient(mcp.Config{
    Command: "npx",
    Args:    []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp"},
})
defer client.Close()

// Register all MCP tools with the framework
mcp.RegisterAll(client, registry)

// Or call a tool directly
result, err := client.CallTool("read_file", map[string]any{"path": "/tmp/hello.txt"})
```

---

## LLM Providers

| Provider key | Env var | Notes |
|--------------|---------|-------|
| `anthropic` | `ANTHROPIC_API_KEY` | Default provider |
| `openai` | `OPENAI_API_KEY` | Chat Completions API |
| `copilot` | `GITHUB_COPILOT_TOKEN` | OAuth2 device-flow auth |

Set `Provider` on `AgentConfig` to mix providers within a team (see example 08).

---

## Using a Custom LLM

You can plug in **any LLM backend** — local models (Ollama), cloud APIs (AWS Bedrock, Azure OpenAI, Google Gemini), or a custom proxy — by implementing the `LLMAdapter` interface (3 methods) and setting `AgentConfig.Adapter`.

### Step 1 — Implement `LLMAdapter`

```go
type MyAdapter struct{}

func (a *MyAdapter) AdapterName() string { return "my-llm" }

func (a *MyAdapter) Chat(
    messages []openmultiagent.LLMMessage,
    options  openmultiagent.LLMChatOptions,
) (*openmultiagent.LLMResponse, error) {

    // Call your LLM API here, then map the response back.
    return &openmultiagent.LLMResponse{
        ID:         "resp-001",
        Model:      options.Model,
        StopReason: "end_turn",
        Content:    []openmultiagent.ContentBlock{openmultiagent.NewTextContent("Hello!")},
        Usage:      openmultiagent.TokenUsage{InputTokens: 10, OutputTokens: 5},
    }, nil
}

func (a *MyAdapter) Stream(
    messages []openmultiagent.LLMMessage,
    options  openmultiagent.LLMChatOptions,
) <-chan openmultiagent.StreamEvent {
    ch := make(chan openmultiagent.StreamEvent, 8)
    go func() {
        defer close(ch)
        // Emit StreamEventText as tokens arrive, then StreamEventDone.
        ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventText, Data: "Hello!"}
        ch <- openmultiagent.StreamEvent{Type: openmultiagent.StreamEventDone, Data: &openmultiagent.LLMResponse{}}
    }()
    return ch
}
```

### Step 2 — Pass it via `AgentConfig.Adapter`

```go
ag := agent.NewAgent(openmultiagent.AgentConfig{
    Name:     "my-agent",
    Model:    "my-model-v1",  // passed to Chat() as options.Model
    Adapter:  &MyAdapter{},   // Provider / APIKey / BaseURL are ignored
    MaxTurns: 5,
}, registry, executor)
```

### Mix custom and built-in providers in one team

```go
team, _ := orch.CreateTeam("mixed", openmultiagent.TeamConfig{
    Agents: []openmultiagent.AgentConfig{
        {Name: "claude",    Provider: "anthropic", Model: "claude-sonnet-4-6"},
        {Name: "my-model",  Adapter: &MyAdapter{}, Model: "my-model-v1"},
    },
    SharedMemory: true,
})
```

### Common backends

| Backend | What to do in `Chat()` |
|---------|------------------------|
| **Ollama** (local) | `POST http://localhost:11434/api/chat` |
| **AWS Bedrock** | `github.com/aws/aws-sdk-go-v2/service/bedrockruntime` |
| **Azure OpenAI** | Use `Provider: "openai"` + `BaseURL: "https://<your>.openai.azure.com/..."` |
| **Google Gemini** | `google.golang.org/genai` |
| **Any OpenAI-compatible API** | `Provider: "openai"` + `BaseURL: "https://your-api/v1"` — no custom adapter needed |

> See `examples/15-custom-llm/` for a complete runnable stub adapter (no API key required).

---

## Scheduling Strategies

| Strategy | Description |
|----------|-------------|
| `dependency-first` | Prioritise tasks on the critical path (default) |
| `round-robin` | Distribute tasks evenly across agents |
| `least-busy` | Assign to the agent with the fewest active tasks |
| `capability-match` | Keyword-overlap scoring between task description and agent role |

---

## Observability

**Progress events** (`OrchestratorConfig.OnProgress`): `task_start`, `task_complete`, `task_retry`, `agent_start`, `agent_complete`, `error`.

**Trace spans** (`OrchestratorConfig.OnTrace`): fine-grained timing for every LLM call, tool call, task, and agent run — includes token counts and duration.

```go
orch := orchestrator.NewOpenMultiAgent(openmultiagent.OrchestratorConfig{
    OnTrace: func(event openmultiagent.TraceEvent) {
        if event.Type == openmultiagent.TraceEventLLMCall {
            fmt.Printf("llm: %dms  tokens=%d\n", event.LLMCall.DurationMs, event.LLMCall.Tokens.InputTokens)
        }
    },
})
```

---

## Examples

### Which example should I look at?

| What you want to do | Example |
|---------------------|---------|
| Simple one-shot question to an agent | `01-single-agent` |
| Team of agents working on a shared goal | `02-team-collaboration` |
| Pipeline with step-by-step dependencies | `03-task-pipeline` |
| Get structured JSON output from an agent | `04-structured-output` |
| Long conversations without hitting token limits | `05-compact-history` |
| Automatically retry a failing task | `06-task-retry` |
| See per-call timing and token traces | `07-trace-observability` |
| Use Claude and GPT together in one team | `08-multi-model-team` |
| Run tasks in parallel then aggregate results | `09-fan-out-aggregate` |
| Block dangerous tool calls / log all tool use | `10-hooks` |
| Track USD cost per agent run | `11-usage-tracker` |
| Resume a conversation after process restart | `12-session-persistence` |
| Inject project rules from a CLAUDE.md file | `13-claudemd-injection` |
| Connect an MCP tool server to your agent | `14-mcp-client` |
| Use Ollama / Bedrock / any custom LLM | `15-custom-llm` |

### Full example list

| # | Directory | Demonstrates |
|---|-----------|-------------|
| 01 | `examples/01-single-agent/` | `RunAgent`, `Agent.Stream`, `Agent.Prompt` multi-turn |
| 02 | `examples/02-team-collaboration/` | `RunTeam` with coordinator pattern |
| 03 | `examples/03-task-pipeline/` | `RunTasks` with explicit dependencies |
| 04 | `examples/04-structured-output/` | `OutputSchema` + JSON validation |
| 05 | `examples/05-compact-history/` | Message history compaction |
| 06 | `examples/06-task-retry/` | `MaxRetries` + exponential backoff |
| 07 | `examples/07-trace-observability/` | `OnTrace` spans |
| 08 | `examples/08-multi-model-team/` | Claude + GPT in the same team |
| 09 | `examples/09-fan-out-aggregate/` | Fan-out / aggregate (fork-join) |
| 10 | `examples/10-hooks/` | `PreToolUse` block + `PostToolUse` annotate |
| 11 | `examples/11-usage-tracker/` | Token cost tracking + USD summary |
| 12 | `examples/12-session-persistence/` | Save session, reload, continue conversation |
| 13 | `examples/13-claudemd-injection/` | CLAUDE.md discovery + system prompt injection |
| 14 | `examples/14-mcp-client/` | MCP server subprocess + tool registration |
| 15 | `examples/15-custom-llm/` | Custom `LLMAdapter` (stub — no API key needed) |

Run any example:

```bash
ANTHROPIC_API_KEY=sk-... go run ./examples/01-single-agent/
```

---

## License

MIT
