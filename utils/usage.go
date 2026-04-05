// Package utils provides shared utilities for the multi-agent framework.
package utils

import (
	"encoding/json"
	"fmt"
	"sync"

	openmultiagent "open-multi-agent"
)

// ModelPricing holds the per-million-token prices for a model.
type ModelPricing struct {
	// InputCentsPerMToken is the cost in US cents per million input tokens.
	InputCentsPerMToken float64
	// OutputCentsPerMToken is the cost in US cents per million output tokens.
	OutputCentsPerMToken float64
	// CacheWriteCentsPerMToken is the cost for writing to the prompt cache (optional).
	CacheWriteCentsPerMToken float64
	// CacheReadCentsPerMToken is the cost for cache-hit reads (optional, typically ~10% of input).
	CacheReadCentsPerMToken float64
}

// defaultPricing holds well-known model prices in cents per million tokens (as of early 2026).
// Values are approximate and should be updated as pricing changes.
var defaultPricing = map[string]ModelPricing{
	// Anthropic Claude
	"claude-opus-4-6":              {InputCentsPerMToken: 1500, OutputCentsPerMToken: 7500, CacheWriteCentsPerMToken: 1875, CacheReadCentsPerMToken: 150},
	"claude-sonnet-4-6":            {InputCentsPerMToken: 300, OutputCentsPerMToken: 1500, CacheWriteCentsPerMToken: 375, CacheReadCentsPerMToken: 30},
	"claude-sonnet-4-5":            {InputCentsPerMToken: 300, OutputCentsPerMToken: 1500, CacheWriteCentsPerMToken: 375, CacheReadCentsPerMToken: 30},
	"claude-haiku-4-5":             {InputCentsPerMToken: 80, OutputCentsPerMToken: 400, CacheWriteCentsPerMToken: 100, CacheReadCentsPerMToken: 8},
	"claude-haiku-4-5-20251001":    {InputCentsPerMToken: 80, OutputCentsPerMToken: 400, CacheWriteCentsPerMToken: 100, CacheReadCentsPerMToken: 8},
	// OpenAI
	"gpt-4o":                       {InputCentsPerMToken: 250, OutputCentsPerMToken: 1000},
	"gpt-4o-mini":                  {InputCentsPerMToken: 15, OutputCentsPerMToken: 60},
	"gpt-4-turbo":                  {InputCentsPerMToken: 1000, OutputCentsPerMToken: 3000},
	"o1":                           {InputCentsPerMToken: 1500, OutputCentsPerMToken: 6000},
	"o1-mini":                      {InputCentsPerMToken: 300, OutputCentsPerMToken: 1200},
}

// UsageRecord is a single observation of token usage for one agent turn.
type UsageRecord struct {
	Agent      string
	Model      string
	Turn       int
	Usage      openmultiagent.TokenUsage
	CacheWrite int // prompt-cache write tokens (if reported by the provider)
	CacheRead  int // prompt-cache read tokens (if reported by the provider)
}

// UsageCost is the computed cost for a UsageRecord.
type UsageCost struct {
	UsageRecord
	InputCents       float64
	OutputCents      float64
	CacheWriteCents  float64
	CacheReadCents   float64
	TotalCents       float64
}

// UsageTracker accumulates token usage across agents and computes costs.
type UsageTracker struct {
	mu       sync.Mutex
	records  []UsageRecord
	pricing  map[string]ModelPricing
}

// NewUsageTracker creates a UsageTracker. Extra model prices can be provided and will
// override the built-in defaults.
func NewUsageTracker(extraPricing map[string]ModelPricing) *UsageTracker {
	merged := make(map[string]ModelPricing, len(defaultPricing)+len(extraPricing))
	for k, v := range defaultPricing {
		merged[k] = v
	}
	for k, v := range extraPricing {
		merged[k] = v
	}
	return &UsageTracker{pricing: merged}
}

// Record appends a usage observation.
func (t *UsageTracker) Record(r UsageRecord) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.records = append(t.records, r)
}

// Records returns a snapshot of all recorded observations.
func (t *UsageTracker) Records() []UsageRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]UsageRecord, len(t.records))
	copy(out, t.records)
	return out
}

// Costs returns the computed cost for every recorded observation.
func (t *UsageTracker) Costs() []UsageCost {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]UsageCost, 0, len(t.records))
	for _, r := range t.records {
		out = append(out, t.computeCost(r))
	}
	return out
}

// TotalCost returns the sum of all costs across all observations.
func (t *UsageTracker) TotalCost() UsageCost {
	t.mu.Lock()
	defer t.mu.Unlock()
	var total UsageCost
	for _, r := range t.records {
		c := t.computeCost(r)
		total.Usage.InputTokens += c.Usage.InputTokens
		total.Usage.OutputTokens += c.Usage.OutputTokens
		total.CacheWrite += c.CacheWrite
		total.CacheRead += c.CacheRead
		total.InputCents += c.InputCents
		total.OutputCents += c.OutputCents
		total.CacheWriteCents += c.CacheWriteCents
		total.CacheReadCents += c.CacheReadCents
		total.TotalCents += c.TotalCents
	}
	return total
}

// Summary returns a human-readable cost summary string.
func (t *UsageTracker) Summary() string {
	total := t.TotalCost()
	dollars := total.TotalCents / 100.0
	return fmt.Sprintf(
		"Tokens: %d input / %d output | Cache: %d write / %d read | Cost: $%.4f",
		total.Usage.InputTokens, total.Usage.OutputTokens,
		total.CacheWrite, total.CacheRead, dollars,
	)
}

// JSON returns a JSON-encoded summary suitable for logging.
func (t *UsageTracker) JSON() string {
	total := t.TotalCost()
	b, _ := json.Marshal(map[string]any{
		"input_tokens":      total.Usage.InputTokens,
		"output_tokens":     total.Usage.OutputTokens,
		"cache_write_tokens": total.CacheWrite,
		"cache_read_tokens": total.CacheRead,
		"total_cents":       total.TotalCents,
		"total_dollars":     total.TotalCents / 100.0,
	})
	return string(b)
}

// SetPricing registers or overrides pricing for a model at runtime.
func (t *UsageTracker) SetPricing(model string, p ModelPricing) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pricing[model] = p
}

func (t *UsageTracker) computeCost(r UsageRecord) UsageCost {
	c := UsageCost{UsageRecord: r}
	p, ok := t.pricing[r.Model]
	if !ok {
		// Unknown model — report tokens but zero cost.
		return c
	}
	c.InputCents = float64(r.Usage.InputTokens) / 1_000_000 * p.InputCentsPerMToken
	c.OutputCents = float64(r.Usage.OutputTokens) / 1_000_000 * p.OutputCentsPerMToken
	c.CacheWriteCents = float64(r.CacheWrite) / 1_000_000 * p.CacheWriteCentsPerMToken
	c.CacheReadCents = float64(r.CacheRead) / 1_000_000 * p.CacheReadCentsPerMToken
	c.TotalCents = c.InputCents + c.OutputCents + c.CacheWriteCents + c.CacheReadCents
	return c
}
