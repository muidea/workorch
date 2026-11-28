package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/llmaudit"
)

const (
	defaultResponsesPrefixCheckpointMinBytes        = 32 * 1024
	defaultResponsesPrefixCheckpointTTL             = 4*time.Minute + 30*time.Second
	defaultResponsesPrefixCheckpointMaxEntries      = 512
	defaultResponsesPrefixCheckpointMaxOutputTokens = int64(512)
)

type responsesPrefixCheckpointFlight struct {
	done chan struct{}
}

type responsesPrefixCheckpointTracker struct {
	mu         sync.Mutex
	warm       map[string]time.Time
	inflight   map[string]*responsesPrefixCheckpointFlight
	minBytes   int
	ttl        time.Duration
	maxEntries int
	nowFn      func() time.Time
}

func newResponsesPrefixCheckpointTracker(minBytes int, ttl time.Duration, maxEntries int, nowFn func() time.Time) *responsesPrefixCheckpointTracker {
	if minBytes <= 0 {
		minBytes = defaultResponsesPrefixCheckpointMinBytes
	}
	if ttl <= 0 {
		ttl = defaultResponsesPrefixCheckpointTTL
	}
	if maxEntries <= 0 {
		maxEntries = defaultResponsesPrefixCheckpointMaxEntries
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &responsesPrefixCheckpointTracker{
		warm:       make(map[string]time.Time),
		inflight:   make(map[string]*responsesPrefixCheckpointFlight),
		minBytes:   minBytes,
		ttl:        ttl,
		maxEntries: maxEntries,
		nowFn:      nowFn,
	}
}

func (t *responsesPrefixCheckpointTracker) clear() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.warm = make(map[string]time.Time)
}

func (t *responsesPrefixCheckpointTracker) begin(ctx context.Context, key string) (bool, func(bool), error) {
	if t == nil || strings.TrimSpace(key) == "" {
		return false, nil, nil
	}
	for {
		now := t.nowFn()
		t.mu.Lock()
		if warmedAt, ok := t.warm[key]; ok {
			if now.Sub(warmedAt) < t.ttl {
				t.mu.Unlock()
				return false, nil, nil
			}
			delete(t.warm, key)
		}
		if flight, ok := t.inflight[key]; ok {
			t.mu.Unlock()
			select {
			case <-flight.done:
				continue
			case <-ctx.Done():
				return false, nil, providerRequestErrorWithContext(ctx.Err(), ctx)
			}
		}
		flight := &responsesPrefixCheckpointFlight{done: make(chan struct{})}
		t.inflight[key] = flight
		t.mu.Unlock()

		var once sync.Once
		release := func(warmed bool) {
			once.Do(func() {
				doneAt := t.nowFn()
				t.mu.Lock()
				delete(t.inflight, key)
				if warmed {
					t.warm[key] = doneAt
					t.pruneLocked(doneAt)
				}
				close(flight.done)
				t.mu.Unlock()
			})
		}
		return true, release, nil
	}
}

func (t *responsesPrefixCheckpointTracker) pruneLocked(now time.Time) {
	for k, warmedAt := range t.warm {
		if now.Sub(warmedAt) >= t.ttl {
			delete(t.warm, k)
		}
	}
	for len(t.warm) > t.maxEntries {
		oldestKey := ""
		var oldestTime time.Time
		for k, warmedAt := range t.warm {
			if oldestKey == "" || warmedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = warmedAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(t.warm, oldestKey)
	}
}

func responsesPrefixCheckpointSpecForRequest(
	request llmmodels.ProviderRequest,
	providerID string,
	wire responsesRequest,
	minBytes int,
) (string, responsesRequest, int, bool) {
	if minBytes <= 0 {
		minBytes = defaultResponsesPrefixCheckpointMinBytes
	}
	if !usesSectionMessages(request) ||
		strings.TrimSpace(wire.PromptCacheKey) == "" ||
		strings.TrimSpace(wire.Instructions) == "" ||
		wire.Text == nil || wire.Text.Format == nil || !wire.Text.Format.Strict {
		return "", responsesRequest{}, 0, false
	}
	var messages []responsesInputMessage
	if json.Unmarshal(wire.Input, &messages) != nil || len(messages) <= 1 {
		return "", responsesRequest{}, 0, false
	}
	first := messages[0]
	if first.Role != "user" || len(first.Content) == 0 {
		return "", responsesRequest{}, 0, false
	}
	var joined strings.Builder
	for _, block := range first.Content {
		joined.WriteString(block.Text)
	}
	sharedText := joined.String()
	sectionID, ok := sectionIDFromWireText(sharedText)
	if !ok || (sectionID != "C3.semantic-shared-files" && sectionID != "C3.runtime-shared-context") {
		return "", responsesRequest{}, 0, false
	}
	if len(sharedText) < minBytes {
		return "", responsesRequest{}, 0, false
	}
	identity, err := json.Marshal(struct {
		WorkspaceID  string                `json:"workspaceId"`
		ProviderID   string                `json:"providerId"`
		Model        string                `json:"model"`
		Reasoning    *responsesReasoning   `json:"reasoning,omitempty"`
		Text         *responsesTextConfig  `json:"text,omitempty"`
		Key          string                `json:"key"`
		Instructions string                `json:"instructions"`
		SharedPrefix responsesInputMessage `json:"sharedPrefix"`
	}{
		WorkspaceID:  strings.TrimSpace(request.WorkspaceID),
		ProviderID:   strings.TrimSpace(providerID),
		Model:        wire.Model,
		Reasoning:    wire.Reasoning,
		Text:         wire.Text,
		Key:          wire.PromptCacheKey,
		Instructions: wire.Instructions,
		SharedPrefix: first,
	})
	if err != nil {
		return "", responsesRequest{}, 0, false
	}
	sum := sha256.Sum256(identity)
	key := "sha256:" + hex.EncodeToString(sum[:])

	cpInput, err := json.Marshal([]responsesInputMessage{first})
	if err != nil {
		return "", responsesRequest{}, 0, false
	}
	maxOutput := wire.MaxOutputTokens
	if maxOutput <= 0 || maxOutput > defaultResponsesPrefixCheckpointMaxOutputTokens {
		maxOutput = defaultResponsesPrefixCheckpointMaxOutputTokens
	}
	cpWire := wire
	cpWire.Input = cpInput
	cpWire.MaxOutputTokens = maxOutput
	return key, cpWire, len(sharedText), true
}

func mergeResponsesPrefixCheckpointUsage(checkpointUsage, mainUsage *llmaudit.ProviderUsage) *llmaudit.ProviderUsage {
	if checkpointUsage == nil && mainUsage == nil {
		return nil
	}
	if checkpointUsage == nil {
		cloned := *mainUsage
		return &cloned
	}
	if mainUsage == nil {
		cloned := *checkpointUsage
		return &cloned
	}
	merged := llmaudit.ProviderUsage{
		InputTokens:             checkpointUsage.InputTokens + mainUsage.InputTokens,
		OutputTokens:            checkpointUsage.OutputTokens + mainUsage.OutputTokens,
		TotalTokens:             checkpointUsage.TotalTokens + mainUsage.TotalTokens,
		CacheCreationTokens:     checkpointUsage.CacheCreationTokens + mainUsage.CacheCreationTokens,
		CacheableInputTokens:    checkpointUsage.CacheableInputTokens + mainUsage.CacheableInputTokens,
		NonCacheableInputTokens: checkpointUsage.NonCacheableInputTokens + mainUsage.NonCacheableInputTokens,
	}
	if checkpointUsage.CacheReadTokensKnown && mainUsage.CacheReadTokensKnown {
		merged.CacheReadTokensKnown = true
		merged.CacheReadTokens = checkpointUsage.CacheReadTokens + mainUsage.CacheReadTokens
	}
	if checkpointUsage.CacheWriteTokensKnown && mainUsage.CacheWriteTokensKnown {
		merged.CacheWriteTokensKnown = true
		merged.CacheWriteTokens = checkpointUsage.CacheWriteTokens + mainUsage.CacheWriteTokens
	}
	return &merged
}

func (p *HTTPProvider) withPrefixCheckpointTracker(tracker *responsesPrefixCheckpointTracker) *HTTPProvider {
	if p != nil {
		p.prefixCheckpoints = tracker
	}
	return p
}

func (p *HTTPProvider) ensureResponsesPrefixCheckpoint(
	ctx context.Context,
	endpoint string,
	limits providerResponseLimits,
	request llmmodels.ProviderRequest,
	wire responsesRequest,
) (llmmodels.ProviderCompletionResult, error) {
	if p == nil || p.prefixCheckpoints == nil {
		return llmmodels.ProviderCompletionResult{}, nil
	}
	key, cpWire, sharedBytes, ok := responsesPrefixCheckpointSpecForRequest(request, p.config.ID, wire, p.prefixCheckpoints.minBytes)
	if !ok {
		return llmmodels.ProviderCompletionResult{}, nil
	}
	run, release, err := p.prefixCheckpoints.begin(ctx, key)
	if err != nil {
		return llmmodels.ProviderCompletionResult{}, err
	}
	if !run {
		return llmmodels.ProviderCompletionResult{}, nil
	}
	warmed := false
	defer func() {
		release(warmed)
	}()

	payload, err := json.Marshal(cpWire)
	if err != nil {
		return llmmodels.ProviderCompletionResult{}, err
	}
	cpRequest := request
	// Preserve error-body capture while tolerating completed-empty checkpoint responses.
	cpRequest.CaptureDocumentObservation = true
	cpResult, cpErr := p.dispatchResponsesPayload(ctx, endpoint, payload, limits, cpRequest, cpWire.Stream, nil)
	if cpErr != nil {
		return cpResult, cpErr
	}
	warmed = true
	slog.Info("workorch llm prefix checkpoint warmed",
		"workspaceID", request.WorkspaceID,
		"model", cpWire.Model,
		"sharedBytes", sharedBytes,
		"checkpointRequestBytes", len(payload),
		"checkpointResponseBytes", cpResult.ResponseBytes,
	)
	return cpResult, nil
}
