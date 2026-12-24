package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/session"
)

const (
	compactionThresholdRatio = 0.80
	defaultKeepTailMessages  = 4
)

// estimateMessageTokens gives a conservative token estimate (~4 bytes/token).
func estimateMessageTokens(systemPrompt string, msgs []llm.Message) int {
	total := len(systemPrompt)
	for _, m := range msgs {
		for _, b := range m.Content {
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
// while keeping the static system prefix untouched and preserving the most recent tail.
func (e *Engine) Compact(ctx context.Context) (string, error) {
	e.mu.Lock()
	msgs := append([]llm.Message(nil), e.messages...)
	prov := e.provider
	model := e.model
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

	var transcript strings.Builder
	for _, m := range head {
		fmt.Fprintf(&transcript, "[%s]\n", m.Role)
		for _, b := range m.Content {
			switch b.Type {
			case "text":
				transcript.WriteString(b.Text)
				transcript.WriteByte('\n')
			case "tool_use":
				fmt.Fprintf(&transcript, "tool_use %s(%s)\n", b.ToolName, truncateForSummary(b.Arguments, 300))
			case "tool_result":
				fmt.Fprintf(&transcript, "tool_result(%s): %s\n", b.ToolCallID, truncateForSummary(b.Text, 300))
			}
		}
	}

	req := llm.ChatRequest{
		Model:        model,
		SystemPrompt: "Summarize the conversation history below into concise factual bullet points covering: user goals, key findings, files modified, decisions made, and open tasks. Preserve exact file paths, identifiers, and error messages.",
		Messages:     []llm.Message{llm.TextMessage(llm.RoleUser, transcript.String())},
		MaxTokens:    1024,
	}
	summaryMsg, _, err := prov.Stream(ctx, req, nil)
	if err != nil {
		return "", fmt.Errorf("compact conversation: %w", err)
	}
	summary := strings.TrimSpace(summaryMsg.PlainText())
	if summary == "" {
		summary = "Earlier conversation condensed."
	}

	if e.sess != nil {
		_ = e.sess.Append(session.RecordCompact, session.CompactPayload{
			Summary:       summary,
			DroppedCount:  len(head),
			KeepTailCount: len(tail),
		})
	}

	summaryUserMsg := llm.TextMessage(llm.RoleUser, "[Previous conversation summary]\n"+summary)
	e.mu.Lock()
	e.messages = append([]llm.Message{summaryUserMsg}, tail...)
	e.lastPromptTokens = estimateMessageTokens(e.systemPrompt, e.messages)
	e.mu.Unlock()
	return summary, nil
}

func truncateForSummary(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "..."
}
