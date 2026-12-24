package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/session"
)

const (
	compactionThresholdRatio = 0.80
	defaultKeepTailMessages  = 4
	compactInstruction       = "Do NOT call any tools. Respond with plain text only: summarize the conversation so far into concise factual bullet points covering user goals, key findings, files modified, decisions made, and open tasks. Preserve exact file paths, identifiers, and error messages."
)

// estimateMessageTokens gives a conservative token estimate (~4 bytes/token).
// Image blocks use a fixed visual-token estimate instead of raw base64 length.
func estimateMessageTokens(systemPrompt string, msgs []llm.Message) int {
	total := len(systemPrompt)
	for _, m := range msgs {
		for _, b := range m.Content {
			if b.Type == "image" {
				total += 4096
				continue
			}
			total += len(b.Text) + len(b.Arguments) + len(b.ToolName) + 16
		}
	}
	return total / 4
}

func (e *Engine) shouldAutoCompact(lastPromptTokens int) bool {
	e.mu.Lock()
	prov := e.provider
	sysPrompt := e.systemPrompt
	msgs := append([]llm.Message(nil), e.messages...)
	e.mu.Unlock()
	if prov == nil {
		return false
	}
	win := prov.ContextWindow()
	if win <= 0 {
		return false
	}
	limit := int(float64(win) * compactionThresholdRatio)
	if lastPromptTokens > 0 {
		return lastPromptTokens >= limit
	}
	return estimateMessageTokens(sysPrompt, msgs) >= limit
}

// Compact summarizes earlier conversation messages into a structured compact record
// while reusing the active static system prompt, tool specs, cache key, and head prefix
// so the compaction call hits the hot KV cache.
func (e *Engine) Compact(ctx context.Context) (string, error) {
	e.mu.Lock()
	msgs := append([]llm.Message(nil), e.messages...)
	prov := e.provider
	model := e.model
	sysPrompt := e.systemPrompt
	cacheKey := e.promptCacheKeyLocked()
	sess := e.sess
	e.mu.Unlock()

	if len(msgs) <= defaultKeepTailMessages {
		return "nothing to compact (conversation is already short)", nil
	}

	split := len(msgs) - defaultKeepTailMessages
	// Avoid splitting right between an assistant tool_use and its tool_result.
	for split > 0 && msgs[split].Role == llm.RoleTool {
		split--
	}
	if split <= 0 {
		return "nothing to compact", nil
	}
	head := msgs[:split]
	tail := msgs[split:]

	var specs []llm.ToolSpec
	if e.registry != nil {
		specs = e.registry.ToolSpecs()
	}

	compactMsgs := make([]llm.Message, 0, len(head)+1)
	compactMsgs = append(compactMsgs, head...)
	compactMsgs = append(compactMsgs, llm.TextMessage(llm.RoleUser, compactInstruction))

	req := llm.ChatRequest{
		Model:          model,
		SystemPrompt:   sysPrompt,
		Messages:       compactMsgs,
		Tools:          specs,
		PromptCacheKey: cacheKey,
		MaxTokens:      4096,
	}
	start := time.Now()
	summaryMsg, usage, err := prov.Stream(ctx, req, nil)
	dur := time.Since(start).Milliseconds()
	if err != nil {
		return "", fmt.Errorf("compact conversation: %w", err)
	}
	e.mu.Lock()
	e.trace.InputTokens += usage.InputTokens
	e.trace.CachedInputTokens += usage.CachedInputTokens
	e.trace.OutputTokens += usage.OutputTokens
	e.trace.TotalDurationMs += dur
	e.mu.Unlock()
	if sess != nil {
		_ = sess.Append(session.RecordTrace, session.TracePayload{
			Step:              0,
			InputTokens:       usage.InputTokens,
			CachedInputTokens: usage.CachedInputTokens,
			OutputTokens:      usage.OutputTokens,
			DurationMs:        dur,
			ToolCalls:         0,
		})
	}
	summary := strings.TrimSpace(summaryMsg.PlainText())
	if summary == "" {
		summary = "Earlier conversation condensed."
	}

	if sess != nil {
		_ = sess.Append(session.RecordCompact, session.CompactPayload{
			Summary:       summary,
			DroppedCount:  len(head),
			KeepTailCount: len(tail),
		})
	}

	summaryUserMsg := llm.TextMessage(llm.RoleUser, "[Previous conversation summary]\n"+summary)
	e.mu.Lock()
	e.messages = append([]llm.Message{summaryUserMsg}, tail...)
	e.pendingModeNotice = ""
	e.rebuildSystemPromptLocked()
	e.lastPromptTokens = estimateMessageTokens(e.systemPrompt, e.messages)
	e.mu.Unlock()
	return summary, nil
}
