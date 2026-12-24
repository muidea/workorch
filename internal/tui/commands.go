package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/muidea/workorch/internal/permission"
)

// slashOutcome describes the effect of executing a slash command.
type slashOutcome struct {
	handled bool
	quit    bool
	notice  string
}

func (m *Model) handleSlashCommand(input string) slashOutcome {
	trimmed := strings.TrimSpace(input)
	if !strings.HasPrefix(trimmed, "/") {
		return slashOutcome{}
	}
	fields := strings.Fields(trimmed)
	cmd := strings.ToLower(fields[0])
	arg := ""
	if len(fields) > 1 {
		arg = strings.ToLower(fields[1])
	}

	switch cmd {
	case "/exit", "/quit":
		m.cancelActiveTurn()
		return slashOutcome{handled: true, quit: true, notice: "bye"}

	case "/plan":
		m.engine.SetMode("plan")
		return slashOutcome{handled: true, notice: "Switched to PLAN mode (read-only)."}

	case "/build":
		m.engine.SetMode("build")
		return slashOutcome{handled: true, notice: "Switched to BUILD mode."}

	case "/mode":
		switch arg {
		case "read_only", "read-only":
			m.engine.SetPermissionMode(permission.ModeReadOnly)
		case "ask":
			m.engine.SetPermissionMode(permission.ModeAsk)
		case "full_auto", "full-auto", "auto":
			m.engine.SetPermissionMode(permission.ModeFullAuto)
		default:
			return slashOutcome{
				handled: true,
				notice:  fmt.Sprintf("Current permission mode: %s (usage: /mode read_only|ask|full_auto)", m.engine.PermissionMode()),
			}
		}
		return slashOutcome{handled: true, notice: fmt.Sprintf("Permission mode set to %s.", m.engine.PermissionMode())}

	case "/compact":
		summary, err := m.engine.Compact(context.Background())
		if err != nil {
			return slashOutcome{handled: true, notice: "Compact failed: " + err.Error()}
		}
		return slashOutcome{handled: true, notice: "Compacted conversation:\n" + summary}

	case "/undo":
		hash, err := m.engine.Undo(context.Background())
		if err != nil {
			return slashOutcome{handled: true, notice: "Undo failed: " + err.Error()}
		}
		return slashOutcome{handled: true, notice: fmt.Sprintf("Restored workspace to checkpoint %s.", hash)}

	case "/trace":
		tr := m.engine.TraceSummary()
		return slashOutcome{
			handled: true,
			notice: fmt.Sprintf(
				"Trace: steps=%d  tools=%d  input=%d  cached=%d (%.1f%%)  output=%d  duration=%.2fs",
				tr.Steps, tr.ToolCalls, tr.InputTokens, tr.CachedInputTokens,
				tr.CacheHitRate()*100, tr.OutputTokens, float64(tr.TotalDurationMs)/1000,
			),
		}

	case "/clear":
		m.cancelActiveTurn()
		m.engine.ResetMessages()
		m.entries = nil
		m.streamText = ""
		m.streamThink = ""
		m.todos = nil
		m.refreshViewport()
		return slashOutcome{handled: true, notice: "Context cleared."}

	case "/help":
		return slashOutcome{
			handled: true,
			notice: strings.Join([]string{
				"Slash commands:",
				"  /plan                          Switch to read-only PLAN mode",
				"  /build                         Switch to BUILD mode",
				"  /mode read_only|ask|full_auto  Change permission policy",
				"  /compact                       Summarize earlier conversation",
				"  /undo                          Restore latest git checkpoint",
				"  /trace                         Show token, cache%, and timing stats",
				"  /clear                         Clear active conversation context",
				"  /exit, /quit                   Exit WorkOrch",
			}, "\n"),
		}

	default:
		return slashOutcome{handled: true, notice: fmt.Sprintf("Unknown command %s. Type /help for available commands.", cmd)}
	}
}
