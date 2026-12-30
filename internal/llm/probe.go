package llm

import (
	"context"
	"time"

	"github.com/muidea/workorch/internal/config"
)

// DefaultProbeTimeout caps interactive connectivity probes.
const DefaultProbeTimeout = 15 * time.Second

// ProbeProvider sends a minimal single-attempt streaming request to verify endpoint
// reachability, credentials, and model validity. It disables retry backoff so
// failures return promptly.
func ProbeProvider(ctx context.Context, cfg config.ProviderConfig) (time.Duration, error) {
	probeCfg := cfg
	probeCfg.APIKey = cfg.EffectiveAPIKey()
	if probeCfg.TimeoutSeconds <= 0 || probeCfg.TimeoutSeconds > int(DefaultProbeTimeout/time.Second) {
		probeCfg.TimeoutSeconds = int(DefaultProbeTimeout / time.Second)
	}

	pctx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		pctx, cancel = context.WithTimeout(ctx, DefaultProbeTimeout)
		defer cancel()
	}

	prov := NewProvider(probeCfg)
	switch p := prov.(type) {
	case *OpenAIChatProvider:
		p.retry.DisableRetry = true
	case *OpenAIResponsesProvider:
		p.retry.DisableRetry = true
	case *AnthropicProvider:
		p.retry.DisableRetry = true
	case *GeminiProvider:
		p.retry.DisableRetry = true
	}

	started := time.Now()
	_, _, err := prov.Stream(pctx, ChatRequest{
		Model:     probeCfg.Model,
		Messages:  []Message{TextMessage(RoleUser, "Reply OK.")},
		MaxTokens: 16,
	}, func(StreamChunk) error {
		return nil
	})
	return time.Since(started), err
}
