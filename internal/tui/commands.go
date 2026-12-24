package tui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
)

// slashOutcome describes the effect of executing a slash command.
type slashOutcome struct {
	handled bool
	quit    bool
	notice  string
	cmd     tea.Cmd
}

type asyncOpDoneMsg struct {
	kind   string // "compact" | "undo" | "diff"
	output string
	diff   string
	err    error
}

type sessionsLoadedMsg struct {
	items []session.SessionInfo
	err   error
}

type sessionSwitchedMsg struct {
	sess  *session.Session
	state *session.ReplayedState
	err   error
}

type gitBranchMsg struct {
	branch string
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
		arg = fields[1]
	}
	argLower := strings.ToLower(arg)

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
		switch argLower {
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

	case "/model":
		if arg == "" {
			return slashOutcome{
				handled: true,
				notice:  fmt.Sprintf("Current model: %s (usage: /model <model_id>)", m.engine.Model()),
			}
		}
		m.engine.SetModel(arg)
		return slashOutcome{handled: true, notice: fmt.Sprintf("Switched model to %s.", arg)}

	case "/compact":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Ctrl+C to cancel the active operation first."}
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.startRunning(cancel, "Compacting context…")
		return slashOutcome{
			handled: true,
			cmd: tea.Batch(m.spinner.Tick, func() tea.Msg {
				summary, err := m.engine.Compact(ctx)
				return asyncOpDoneMsg{kind: "compact", output: summary, err: err}
			}),
		}

	case "/undo":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Ctrl+C to cancel the active operation first."}
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.startRunning(cancel, "Restoring checkpoint…")
		return slashOutcome{
			handled: true,
			cmd: tea.Batch(m.spinner.Tick, func() tea.Msg {
				hash, err := m.engine.Undo(ctx)
				return asyncOpDoneMsg{kind: "undo", output: hash, err: err}
			}),
		}

	case "/diff":
		cwd := m.cwd
		return slashOutcome{
			handled: true,
			cmd: func() tea.Msg {
				statOut, err := exec.Command("git", "-C", cwd, "diff", "--stat").CombinedOutput()
				if err != nil {
					return asyncOpDoneMsg{kind: "diff", err: fmt.Errorf("git diff failed: %v", err)}
				}
				diffOut, _ := exec.Command("git", "-C", cwd, "diff").Output()
				summary := strings.TrimSpace(string(statOut))
				if summary == "" {
					summary = "Working tree clean (no unstaged changes)."
				}
				diffStr := string(diffOut)
				if len(diffStr) > 16*1024 {
					diffStr = diffStr[:16*1024] + "\n... [diff truncated]\n"
				}
				return asyncOpDoneMsg{kind: "diff", output: summary, diff: diffStr}
			},
		}

	case "/sessions":
		if m.store == nil {
			return slashOutcome{handled: true, notice: "Session store not available."}
		}
		if arg != "" {
			if m.running {
				return slashOutcome{handled: true, notice: "Busy — press Ctrl+C to cancel the active operation first."}
			}
			store := m.store
			cwd := m.cwd
			return slashOutcome{
				handled: true,
				cmd: func() tea.Msg {
					sess, state, err := store.Open(cwd, arg)
					return sessionSwitchedMsg{sess: sess, state: state, err: err}
				},
			}
		}
		store := m.store
		cwd := m.cwd
		return slashOutcome{
			handled: true,
			cmd: func() tea.Msg {
				list, err := store.List(cwd)
				return sessionsLoadedMsg{items: list, err: err}
			},
		}

	case "/trace":
		tr := m.engine.TraceSummary()
		used, win := m.engine.ContextUsage()
		ctxInfo := fmt.Sprintf("%d", used)
		if win > 0 {
			ctxInfo = fmt.Sprintf("%d/%d (%.0f%%)", used, win, float64(used)*100/float64(win))
		}
		return slashOutcome{
			handled: true,
			notice: fmt.Sprintf(
				"Trace: steps=%d  tools=%d  ctx=%s  input=%d  cached=%d (%.1f%%)  output=%d  duration=%.2fs",
				tr.Steps, tr.ToolCalls, ctxInfo, tr.InputTokens, tr.CachedInputTokens,
				tr.CacheHitRate()*100, tr.OutputTokens, float64(tr.TotalDurationMs)/1000,
			),
		}

	case "/clear":
		m.cancelActiveTurn()
		m.engine.ResetMessages()
		m.entries = nil
		m.toolIndex = make(map[string]int)
		m.streamText = ""
		m.streamThink = ""
		m.todos = nil
		m.autoFollow = true
		m.hasNewOutput = false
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
				"  /model [id]                    View or switch active model",
				"  /compact                       Summarize earlier conversation (async)",
				"  /undo                          Restore latest git checkpoint (async)",
				"  /diff                          Show current git diff summary",
				"  /trace                         Show token, context%, cache%, and timing stats",
				"  /sessions [id]                 Browse or switch saved sessions",
				"  /clear                         Clear active conversation context",
				"  /exit, /quit                   Exit WorkOrch",
				"",
				"Shortcuts:",
				"  Enter       Send / accept completion    Alt+Enter   Insert newline",
				"  Shift+Tab   Toggle BUILD <-> PLAN       Ctrl+O      Expand/collapse details",
				"  Tab         Complete /cmd or @file      Up/Down     History / popup navigation",
				"  PgUp/PgDn   Scroll transcript / diff    End         Jump to bottom & follow",
				"  Ctrl+C      Cancel running op / exit",
			}, "\n"),
		}

	default:
		return slashOutcome{handled: true, notice: fmt.Sprintf("Unknown command %s. Type /help for available commands.", cmd)}
	}
}

func detectGitBranchCmd(cwd string) tea.Cmd {
	if cwd == "" {
		return nil
	}
	return func() tea.Msg {
		out, err := exec.Command("git", "-C", cwd, "rev-parse", "--abbrev-ref", "HEAD").Output()
		if err != nil {
			return gitBranchMsg{}
		}
		return gitBranchMsg{branch: strings.TrimSpace(string(out))}
	}
}

func (m *Model) renderSessionPicker(width int) string {
	if !m.pickerOpen {
		return ""
	}
	boxW := max(14, width-2) // +2 border = width
	innerW := max(10, boxW-2)
	maxShow := responsiveOverlayRows(m.height)
	var lines []string
	lines = append(lines, hintStyle.Render(fitSingleLine("Sessions (↑/↓, Enter resume, Esc)", innerW)))
	if len(m.pickerItems) == 0 {
		lines = append(lines, hintStyle.Render(fitSingleLine("  (no saved sessions)", innerW)))
	} else {
		start := 0
		if m.pickerIdx >= maxShow {
			start = m.pickerIdx - maxShow + 1
		}
		end := min(len(m.pickerItems), start+maxShow)
		for i := start; i < end; i++ {
			it := m.pickerItems[i]
			shortID := it.SessionID
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			title := it.Title
			if title == "" {
				title = "(untitled)"
			}
			line := fmt.Sprintf("%s  %s  %s", shortID, it.UpdatedAt.Local().Format("01-02 15:04"), title)
			prefix := "  "
			if i == m.pickerIdx {
				prefix = "▸ "
			}
			rendered := fitSingleLine(prefix+line, innerW)
			if i == m.pickerIdx {
				lines = append(lines, popupSelectedStyle.Render(rendered))
			} else {
				lines = append(lines, rendered)
			}
		}
	}
	return popupBoxStyle.Width(boxW).Render(strings.Join(lines, "\n"))
}
