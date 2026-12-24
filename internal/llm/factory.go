package llm

import (
	"strings"
	"time"

	"github.com/muidea/workorch/internal/config"
)

// NewProvider constructs the concrete streaming Provider matching cfg.Name.
func NewProvider(cfg config.ProviderConfig) Provider {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	name := strings.ToLower(strings.TrimSpace(cfg.Name))
	switch name {
	case "anthropic", "claude":
		return NewAnthropicProvider(name, cfg.BaseURL, cfg.APIKey, cfg.Model, cfg.ContextWindow, cfg.MaxTokens, timeout)
	case "gemini", "google":
		return NewGeminiProvider(name, cfg.BaseURL, cfg.APIKey, cfg.Model, cfg.ContextWindow, cfg.MaxTokens, timeout)
	case "openai-responses", "responses":
		return NewOpenAIResponsesProvider(name, cfg.BaseURL, cfg.APIKey, cfg.Model, cfg.ContextWindow, cfg.MaxTokens, timeout)
	default:
		// Covers openai, deepseek, ai-proxy, and OpenAI-compatible gateways.
		if name == "" {
			name = "openai"
		}
		p := NewOpenAIChatProvider(name, cfg.BaseURL, cfg.APIKey, cfg.Model, cfg.ContextWindow, cfg.MaxTokens, timeout)
		p.SetChatOptions(OpenAIChatOptions{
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
