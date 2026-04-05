// Package llm provides LLM adapter implementations for the multi-agent framework.
package llm

import (
	"fmt"

	openmultiagent "open-multi-agent"
)

// SupportedProvider lists the LLM providers supported out of the box.
type SupportedProvider string

const (
	ProviderAnthropic SupportedProvider = "anthropic"
	ProviderOpenAI    SupportedProvider = "openai"
	ProviderCopilot   SupportedProvider = "copilot"
)

// CreateAdapter instantiates the appropriate LLMAdapter for the given provider.
//
// API keys fall back to standard environment variables when not supplied:
//   - anthropic → ANTHROPIC_API_KEY
//   - openai    → OPENAI_API_KEY
//   - copilot   → GITHUB_COPILOT_TOKEN / GITHUB_TOKEN, or interactive device flow
func CreateAdapter(provider SupportedProvider, apiKey, baseURL string) (openmultiagent.LLMAdapter, error) {
	switch provider {
	case ProviderAnthropic:
		return NewAnthropicAdapter(apiKey, baseURL), nil
	case ProviderOpenAI:
		return NewOpenAIAdapter(apiKey, baseURL), nil
	case ProviderCopilot:
		return NewCopilotAdapter(apiKey), nil
	default:
		return nil, fmt.Errorf("unsupported LLM provider: %q", provider)
	}
}
