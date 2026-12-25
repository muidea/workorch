package llm

import (
	"strings"
	"time"

	"github.com/muidea/workorch/internal/config"
)

// NewProvider constructs the concrete streaming Provider matching cfg.EffectiveType(),
// preserving cfg.Name as the display/alias name and expanding any ${ENV_VAR} API key.
func NewProvider(cfg config.ProviderConfig) Provider {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	proto := cfg.EffectiveType()
	displayName := strings.TrimSpace(cfg.Name)
	if displayName == "" {
		displayName = proto
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = config.DefaultBaseURLForType(proto)
	}
	apiKey := cfg.ExpandedAPIKey()
	switch proto {
	case "anthropic":
		return NewAnthropicProvider(displayName, baseURL, apiKey, cfg.Model, cfg.ContextWindow, cfg.MaxTokens, timeout)
	case "gemini":
		return NewGeminiProvider(displayName, baseURL, apiKey, cfg.Model, cfg.ContextWindow, cfg.MaxTokens, timeout)
	case "openai-responses":
		return NewOpenAIResponsesProvider(displayName, baseURL, apiKey, cfg.Model, cfg.ContextWindow, cfg.MaxTokens, timeout)
	default:
		// Covers openai, deepseek, ai-proxy, and OpenAI-compatible gateways.
		p := NewOpenAIChatProvider(displayName, baseURL, apiKey, cfg.Model, cfg.ContextWindow, cfg.MaxTokens, timeout)
		p.SetChatOptions(OpenAIChatOptions{
			Protocol:    proto,
			Temperature: cfg.Temperature,
			TopP:        cfg.TopP,
			StrictTools: cfg.StrictTools,
			WebSearch:   cfg.WebSearch,
			ReadURL:     cfg.ReadURL,
			SafetyCheck: cfg.SafetyCheck,
			AutoTitle:   cfg.AutoTitle,
			UserID:      cfg.UserID,
		})
		return p
	}
}
