# open-multi-agent — Makefile
#
# Usage:
#   make run-01          Run example 01 (single agent)
#   make run-all         Run all examples sequentially
#   make build           Compile all packages
#   make check           Build + vet
#   make clean           Remove compiled binaries
#   make list            Show all available targets
#
# API keys (set before running examples that need them):
#   export ANTHROPIC_API_KEY=sk-ant-...
#   export OPENAI_API_KEY=sk-...        # only needed for example 08

# ── Variables ─────────────────────────────────────────────────────────────────

GO      := go
BINARY  := open-multi-agent
EXAMPLES := \
	01-single-agent \
	02-team-collaboration \
	03-task-pipeline \
	04-structured-output \
	05-compact-history \
	06-task-retry \
	07-trace-observability \
	08-multi-model-team \
	09-fan-out-aggregate \
	10-hooks \
	11-usage-tracker \
	12-session-persistence \
	13-claudemd-injection \
	14-mcp-client \
	15-custom-llm

# ── Build ─────────────────────────────────────────────────────────────────────

.PHONY: build
build:
	@echo "Building all packages..."
	$(GO) build ./...
	@echo "Done."

.PHONY: check
check:
	@echo "Running go build + go vet..."
	$(GO) build ./...
	$(GO) vet ./...
	@echo "All checks passed."

.PHONY: clean
clean:
	@echo "Removing compiled binaries..."
	@rm -f $(EXAMPLES) $(BINARY)
	@echo "Done."

# ── Examples ──────────────────────────────────────────────────────────────────

.PHONY: run-01
run-01: ## Single agent — RunAgent, Stream, multi-turn Prompt
	@echo ">>> Example 01: Single Agent"
	$(GO) run ./examples/01-single-agent/

.PHONY: run-02
run-02: ## Team collaboration — RunTeam with coordinator pattern
	@echo ">>> Example 02: Team Collaboration"
	$(GO) run ./examples/02-team-collaboration/

.PHONY: run-03
run-03: ## Explicit task pipeline — RunTasks with dependencies
	@echo ">>> Example 03: Task Pipeline"
	$(GO) run ./examples/03-task-pipeline/

.PHONY: run-04
run-04: ## Structured JSON output — OutputSchema + validation
	@echo ">>> Example 04: Structured Output"
	$(GO) run ./examples/04-structured-output/

.PHONY: run-05
run-05: ## Compact history — token-budget message compaction
	@echo ">>> Example 05: Compact History"
	$(GO) run ./examples/05-compact-history/

.PHONY: run-06
run-06: ## Task retry — MaxRetries + exponential backoff
	@echo ">>> Example 06: Task Retry"
	$(GO) run ./examples/06-task-retry/

.PHONY: run-07
run-07: ## Trace observability — OnTrace timing spans
	@echo ">>> Example 07: Trace Observability"
	$(GO) run ./examples/07-trace-observability/

.PHONY: run-08
run-08: ## Multi-model team — Claude + GPT in one team (needs OPENAI_API_KEY)
	@echo ">>> Example 08: Multi-Model Team"
	$(GO) run ./examples/08-multi-model-team/

.PHONY: run-09
run-09: ## Fan-out / aggregate — parallel tasks then combine
	@echo ">>> Example 09: Fan-out Aggregate"
	$(GO) run ./examples/09-fan-out-aggregate/

.PHONY: run-10
run-10: ## Hook system — PreToolUse block + PostToolUse annotate
	@echo ">>> Example 10: Hooks"
	$(GO) run ./examples/10-hooks/

.PHONY: run-11
run-11: ## Usage tracker — token cost breakdown in USD
	@echo ">>> Example 11: Usage Tracker"
	$(GO) run ./examples/11-usage-tracker/

.PHONY: run-12
run-12: ## Session persistence — save and resume conversations
	@echo ">>> Example 12: Session Persistence"
	$(GO) run ./examples/12-session-persistence/

.PHONY: run-13
run-13: ## CLAUDE.md injection — inject project rules into system prompt
	@echo ">>> Example 13: CLAUDE.md Injection"
	$(GO) run ./examples/13-claudemd-injection/

.PHONY: run-14
run-14: ## MCP client — connect to MCP server subprocess (needs npx)
	@echo ">>> Example 14: MCP Client"
	$(GO) run ./examples/14-mcp-client/

.PHONY: run-15
run-15: ## Custom LLM adapter — plug in any backend (no API key needed)
	@echo ">>> Example 15: Custom LLM"
	$(GO) run ./examples/15-custom-llm/

# ── Run groups ────────────────────────────────────────────────────────────────

# Examples that only need ANTHROPIC_API_KEY
SOLO_EXAMPLES := run-01 run-02 run-03 run-04 run-05 run-06 run-07 run-09 \
                 run-10 run-11 run-12 run-13

# Example that needs no API key at all
NO_KEY_EXAMPLES := run-15

.PHONY: run-all
run-all: ## Run all examples sequentially (skips 08 and 14 which need extra deps)
	@echo "========================================================"
	@echo "  Running all examples (skipping 08=OpenAI, 14=npx)"
	@echo "========================================================"
	@for target in $(SOLO_EXAMPLES) $(NO_KEY_EXAMPLES); do \
		echo ""; \
		echo "--------------------------------------------------------"; \
		$(MAKE) $$target; \
	done
	@echo ""
	@echo "========================================================"
	@echo "  All examples complete."
	@echo "========================================================"

.PHONY: run-no-key
run-no-key: ## Run only examples that need no API key
	@echo ">>> Running no-API-key examples"
	$(MAKE) run-15

# ── Help ──────────────────────────────────────────────────────────────────────

.PHONY: list
list: ## Show all available make targets
	@echo ""
	@echo "open-multi-agent — available targets"
	@echo ""
	@echo "  Setup / Build"
	@echo "    make build          Compile all packages"
	@echo "    make check          Build + vet (no tests)"
	@echo "    make clean          Remove compiled binaries"
	@echo ""
	@echo "  Examples (require ANTHROPIC_API_KEY unless noted)"
	@echo "    make run-01         Single agent"
	@echo "    make run-02         Team collaboration"
	@echo "    make run-03         Task pipeline"
	@echo "    make run-04         Structured output"
	@echo "    make run-05         Compact history"
	@echo "    make run-06         Task retry"
	@echo "    make run-07         Trace observability"
	@echo "    make run-08         Multi-model team  [needs OPENAI_API_KEY]"
	@echo "    make run-09         Fan-out / aggregate"
	@echo "    make run-10         Hook system"
	@echo "    make run-11         Usage tracker"
	@echo "    make run-12         Session persistence"
	@echo "    make run-13         CLAUDE.md injection"
	@echo "    make run-14         MCP client         [needs npx]"
	@echo "    make run-15         Custom LLM adapter [no API key needed]"
	@echo ""
	@echo "  Groups"
	@echo "    make run-all        Run all examples (skips 08 and 14)"
	@echo "    make run-no-key     Run only no-API-key examples (15)"
	@echo ""

.DEFAULT_GOAL := list
