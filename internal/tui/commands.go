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

	case "/perm":
		if argLower == "" {
			m.openPermPicker()
			return slashOutcome{handled: true}
		}
		notice, ok := m.setPermByArg(argLower)
		if !ok {
			return slashOutcome{
				handled: true,
				notice:  fmt.Sprintf("Current permission mode: %s (usage: /perm [read_only|ask|full_auto|reset])", m.engine.PermissionMode()),
			}
		}
		return slashOutcome{handled: true, notice: notice}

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
		m.clearSelection()
		m.refreshViewport()
		return slashOutcome{handled: true, notice: "Context cleared."}

	case "/help":
		return slashOutcome{
			handled: true,
			notice: strings.Join([]string{
				"Slash commands:",
				"  /plan                              Switch to read-only PLAN mode",
				"  /build                             Switch to BUILD mode",
				"  /perm [read_only|ask|full_auto|reset]  Open permission picker or set policy",
				"  /model [id]                        View or switch active model",
				"  /compact                           Summarize earlier conversation (async)",
				"  /undo                              Restore latest git checkpoint (async)",
				"  /diff                              Show current git diff summary",
				"  /trace                             Show token, context%, cache%, and timing stats",
				"  /sessions [id]                     Browse or switch saved sessions",
				"  /clear                             Clear active conversation context",
				"  /exit, /quit                       Exit WorkOrch",
				"",
				"Shortcuts:",
				"  Enter       Send (or queue while running) / accept completion",
				"  Alt+Enter   Insert newline              Shift+Tab   Toggle BUILD <-> PLAN",
				"  Ctrl+P      Permission picker           Ctrl+O      Expand/collapse details",
				"  Tab         Complete /cmd or @file      Ctrl+Y      Copy visible view",
				"  Ctrl+V      Paste clipboard into input",
				"  Mouse drag  Select transcript text (copied on release); Shift+drag = terminal selection",
				"  Right-click Paste clipboard into input at the cursor",
				"  Up/Down     History / popup navigation  PgUp/PgDn   Scroll transcript / diff",
				"  End         Jump to bottom & follow     Ctrl+C      Cancel running op / exit",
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

type permPickerOption struct {
	key   string
	badge string
	desc  string
}

func (m *Model) openPermPicker() {
	m.pickerOpen = false
	m.completion = completionState{}
	m.permPickerOpen = true
	switch m.engine.PermissionMode() {
	case permission.ModeReadOnly:
		m.permPickerIdx = 0
	case permission.ModeFullAuto:
		m.permPickerIdx = 2
	default:
		m.permPickerIdx = 1
	}
	m.layoutViewport()
}

func (m *Model) permPickerOptions() []permPickerOption {
	opts := []permPickerOption{
		{key: string(permission.ModeReadOnly), badge: "[RO]", desc: "Read-only: workspace reads only; writes, shell & external paths blocked"},
		{key: string(permission.ModeAsk), badge: "[ASK]", desc: "Ask approval: edits, shell & external paths require approval"},
		{key: string(permission.ModeFullAuto), badge: "[AUTO]", desc: "Full auto: workspace edits & shell auto-run; external paths still ask"},
	}
	tools, dirs := m.engine.SessionGrants()
	if len(tools)+len(dirs) > 0 {
		summary := formatSessionGrants(tools, dirs)
		opts = append(opts, permPickerOption{
			key:   "reset",
			badge: "[r]",
			desc:  "Clear session grants: " + summary,
		})
	}
	return opts
}

func formatSessionGrants(tools, dirs []string) string {
	var parts []string
	if len(tools) > 0 {
		parts = append(parts, fmt.Sprintf("tools=%s", strings.Join(tools, ",")))
	}
	if len(dirs) > 0 {
		parts = append(parts, fmt.Sprintf("dirs=%d", len(dirs)))
	}
	return strings.Join(parts, " ")
}

func (m *Model) setPermByArg(argLower string) (string, bool) {
	switch argLower {
	case "read_only", "read-only", "ro":
		m.engine.SetPermissionMode(permission.ModeReadOnly)
		return fmt.Sprintf("Permission mode set to %s.", m.engine.PermissionMode()), true
	case "ask":
		m.engine.SetPermissionMode(permission.ModeAsk)
		return fmt.Sprintf("Permission mode set to %s.", m.engine.PermissionMode()), true
	case "full_auto", "full-auto", "auto":
		m.engine.SetPermissionMode(permission.ModeFullAuto)
		return fmt.Sprintf("Permission mode set to %s.", m.engine.PermissionMode()), true
	case "reset", "clear-grants":
		m.engine.ResetPermissionGrants()
		return "Cleared session permission grants.", true
	default:
		return "", false
	}
}

func (m *Model) applyPermChoice(choice string) {
	if notice, ok := m.setPermByArg(choice); ok {
		m.entries = append(m.entries, entry{role: "system", content: notice})
	}
}

func (m *Model) renderPermPicker(width int) string {
	if !m.permPickerOpen {
		return ""
	}
	boxW := max(14, width-2) // +2 border = width
	innerW := max(10, boxW-2)
	maxShow := responsiveOverlayRows(m.height)
	opts := m.permPickerOptions()
	cur := string(m.engine.PermissionMode())
	tools, dirs := m.engine.SessionGrants()

	header := "Permissions (↑/↓, 1-3, Enter, Esc)"
	if len(tools)+len(dirs) > 0 {
		header = fmt.Sprintf("Permissions · grants: %s", formatSessionGrants(tools, dirs))
	}
	var lines []string
	lines = append(lines, hintStyle.Render(fitSingleLine(header, innerW)))

	start := 0
	if m.permPickerIdx >= maxShow {
		start = m.permPickerIdx - maxShow + 1
	}
	end := min(len(opts), start+maxShow)
	for i := start; i < end; i++ {
		it := opts[i]
		prefix := "  "
		if i == m.permPickerIdx {
			prefix = "▸ "
		}
		active := ""
		if it.key == cur {
			active = " (active)"
		}
		var line string
		if i < 3 {
			line = fmt.Sprintf("%s%d %s%s  %s", prefix, i+1, it.badge, active, it.desc)
		} else {
			line = fmt.Sprintf("%s%s %s", prefix, it.badge, it.desc)
		}
		rendered := fitSingleLine(line, innerW)
		if i == m.permPickerIdx {
			lines = append(lines, popupSelectedStyle.Render(rendered))
		} else {
			lines = append(lines, rendered)
		}
	}
	return popupBoxStyle.Width(boxW).Render(strings.Join(lines, "\n"))
}
