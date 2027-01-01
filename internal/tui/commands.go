package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
)

const initAgentsPrompt = `Inspect this repository's structure, primary languages, build/test commands, and key conventions using read-only tools. Then create or update AGENTS.md at the workspace root so it concisely guides coding agents working here (architecture table, core rules, and exact verification commands).`

// slashOutcome describes the effect of executing a slash command.
type slashOutcome struct {
	handled     bool
	quit        bool
	notice      string
	startPrompt string
	cmd         tea.Cmd
}

type asyncOpDoneMsg struct {
	kind   string // "compact" | "undo" | "diff" | "shell" | "mcp"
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

	case "/provider":
		return m.handleProviderCommand(strings.Join(fields[1:], " "))

	case "/setup":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		m.openSetupWizard("", false)
		return slashOutcome{handled: true, cmd: textinput.Blink}

	case "/model":
		return m.handleModelCommand(strings.Join(fields[1:], " "))

	case "/compact":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.startRunning(cancel, "Compacting context…")
		return slashOutcome{
			handled: true,
			cmd: tea.Batch(m.spinner.Tick, func() tea.Msg {
				summary, err := m.engine.Compact(ctx)
				if err != nil && errors.Is(ctx.Err(), context.Canceled) {
					err = context.Canceled
				}
				return asyncOpDoneMsg{kind: "compact", output: summary, err: err}
			}),
		}

	case "/undo":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.startRunning(cancel, "Restoring checkpoint…")
		return slashOutcome{
			handled: true,
			cmd: tea.Batch(m.spinner.Tick, func() tea.Msg {
				hash, err := m.engine.Undo(ctx)
				if err != nil && errors.Is(ctx.Err(), context.Canceled) {
					err = context.Canceled
				}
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
				return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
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

	case "/new":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		if m.store == nil {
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
			return slashOutcome{handled: true, notice: "Started new conversation."}
		}
		store := m.store
		meta := session.MetaPayload{
			CWD:      m.cwd,
			Model:    m.engine.Model(),
			Provider: m.engine.ProviderName(),
			Mode:     m.engine.Mode(),
		}
		return slashOutcome{
			handled: true,
			cmd: func() tea.Msg {
				return sessionSwitchedMsg{sess: store.NewLazy(meta), state: nil}
			},
		}

	case "/status":
		tr := m.engine.TraceSummary()
		used, win := m.engine.ContextUsage()
		ctxInfo := fmt.Sprintf("%d", used)
		if win > 0 {
			ctxInfo = fmt.Sprintf("%d/%d (%.0f%%)", used, win, float64(used)*100/float64(win))
		}
		sessLine := "(ephemeral)"
		if m.engine.SessionPersisted() {
			sessLine = m.engine.SessionID()
			if p := m.engine.SessionPath(); p != "" {
				sessLine += " (" + p + ")"
			}
		} else if m.engine.SessionID() != "" {
			sessLine = "(unsaved — created on first message)"
		}
		wsLine := m.cwd
		if m.gitBranch != "" {
			wsLine += " (" + m.gitBranch + ")"
		}
		reasoning := m.engine.ReasoningEffort()
		if reasoning == "" {
			reasoning = "default"
		}
		gTools, gDirs := m.engine.SessionGrants()
		grantsLine := "none"
		if len(gTools)+len(gDirs) > 0 {
			grantsLine = formatSessionGrants(gTools, gDirs)
		}
		rules := m.engine.Rules()
		rulePaths := make([]string, 0, len(rules))
		for _, r := range rules {
			if rel, err := filepath.Rel(m.cwd, r.Path); err == nil && !strings.HasPrefix(rel, "..") {
				rulePaths = append(rulePaths, filepath.ToSlash(rel))
			} else {
				rulePaths = append(rulePaths, r.Path)
			}
		}
		rulesLine := "none"
		if len(rulePaths) > 0 {
			rulesLine = fmt.Sprintf("%d (%s)", len(rulePaths), strings.Join(rulePaths, ", "))
		}
		skills := m.engine.Skills()
		skillNames := make([]string, 0, len(skills))
		for _, sk := range skills {
			skillNames = append(skillNames, sk.Name)
		}
		skillsLine := "none"
		if len(skillNames) > 0 {
			skillsLine = fmt.Sprintf("%d (%s)", len(skillNames), strings.Join(skillNames, ", "))
		}
		allTools := m.engine.ToolNames()
		mcpCount := 0
		for _, tn := range allTools {
			if strings.HasPrefix(tn, "mcp_") {
				mcpCount++
			}
		}
		toolsLine := fmt.Sprintf("%d (%d builtin, %d mcp)", len(allTools), len(allTools)-mcpCount, mcpCount)
		return slashOutcome{
			handled: true,
			notice: strings.Join([]string{
				"Status:",
				"  Session:   " + sessLine,
				"  Workspace: " + wsLine,
				fmt.Sprintf("  Runtime:   provider=%s  model=%s  reasoning=%s  mode=%s  perm=%s",
					m.engine.ProviderName(), m.engine.Model(), reasoning, strings.ToUpper(m.engine.Mode()), m.engine.PermissionMode()),
				"  Grants:    " + grantsLine,
				fmt.Sprintf("  Context:   %s  steps=%d  tools=%d  cache=%.1f%%",
					ctxInfo, tr.Steps, tr.ToolCalls, tr.CacheHitRate()*100),
				"  Rules:     " + rulesLine,
				"  Skills:    " + skillsLine,
				"  Tools:     " + toolsLine,
			}, "\n"),
		}

	case "/trace":
		tr := m.engine.TraceSummary()
		used, win := m.engine.ContextUsage()
		ctxInfo := fmt.Sprintf("%d", used)
		if win > 0 {
			ctxInfo = fmt.Sprintf("%d/%d (%.0f%%)", used, win, float64(used)*100/float64(win))
		}
		reasoningPart := ""
		if tr.ReasoningTokens > 0 {
			reasoningPart = fmt.Sprintf("  reasoning=%d", tr.ReasoningTokens)
		}
		return slashOutcome{
			handled: true,
			notice: fmt.Sprintf(
				"Trace: steps=%d  tools=%d  ctx=%s  input=%d  cached=%d (%.1f%%)  output=%d%s  duration=%.2fs",
				tr.Steps, tr.ToolCalls, ctxInfo, tr.InputTokens, tr.CachedInputTokens,
				tr.CacheHitRate()*100, tr.OutputTokens, reasoningPart, float64(tr.TotalDurationMs)/1000,
			),
		}

	case "/effort":
		if argLower == "" {
			cur := m.engine.ReasoningEffort()
			if cur == "" {
				cur = "default"
			}
			return slashOutcome{
				handled: true,
				notice:  fmt.Sprintf("Current reasoning effort: %s (usage: /effort none|low|medium|high|max|off)", cur),
			}
		}
		if !m.engine.SetReasoningEffort(argLower) {
			return slashOutcome{
				handled: true,
				notice:  fmt.Sprintf("Invalid reasoning effort %q (usage: /effort none|low|medium|high|max|off)", arg),
			}
		}
		cur := m.engine.ReasoningEffort()
		if cur == "" {
			cur = "default (off)"
		}
		return slashOutcome{handled: true, notice: fmt.Sprintf("Reasoning effort set to %s.", cur)}

	case "/skills":
		return m.handleSkillsCommand(strings.Join(fields[1:], " "))

	case "/mcp":
		switch argLower {
		case "":
			var mcpTools []string
			for _, tn := range m.engine.ToolNames() {
				if strings.HasPrefix(tn, "mcp_") {
					mcpTools = append(mcpTools, tn)
				}
			}
			if len(mcpTools) == 0 {
				return slashOutcome{handled: true, notice: "No MCP tools registered. Configure mcpServers in config.toml and run /mcp reload."}
			}
			return slashOutcome{handled: true, notice: fmt.Sprintf("MCP tools (%d):\n  %s", len(mcpTools), strings.Join(mcpTools, "\n  "))}
		case "reload":
			if m.running {
				return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
			}
			if m.reloadMCP == nil {
				return slashOutcome{handled: true, notice: "MCP reload is not configured."}
			}
			reload := m.reloadMCP
			ctx, cancel := context.WithCancel(context.Background())
			m.startRunning(cancel, "Reloading MCP servers…")
			return slashOutcome{
				handled: true,
				cmd: tea.Batch(m.spinner.Tick, func() tea.Msg {
					summary, err := reload(ctx)
					if errors.Is(ctx.Err(), context.Canceled) {
						err = context.Canceled
					}
					return asyncOpDoneMsg{kind: "mcp", output: summary, err: err}
				}),
			}
		default:
			return slashOutcome{handled: true, notice: fmt.Sprintf("Unknown /mcp subcommand %q (usage: /mcp [reload])", arg)}
		}

	case "/export":
		md := m.formatTranscriptMarkdown()
		target := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
		if target == "" {
			target = filepath.Join(m.cwd, fmt.Sprintf("workorch-export-%s.md", time.Now().Format("20060102-150405")))
		} else if !filepath.IsAbs(target) {
			target = filepath.Join(m.cwd, target)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return slashOutcome{handled: true, notice: "Export failed: " + err.Error()}
		}
		if err := os.WriteFile(target, []byte(md), 0o600); err != nil {
			return slashOutcome{handled: true, notice: "Export failed: " + err.Error()}
		}
		return slashOutcome{handled: true, notice: fmt.Sprintf("Exported conversation (%d bytes) to %s", len(md), target)}

	case "/init":
		if m.running {
			return slashOutcome{handled: true, notice: "Busy — press Esc or Ctrl+C to cancel the active operation first."}
		}
		if m.engine.Mode() == "plan" {
			return slashOutcome{handled: true, notice: "Switch to BUILD mode (Shift+Tab or /build) before running /init."}
		}
		return slashOutcome{handled: true, startPrompt: initAgentsPrompt}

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
				"  /perm [read_only|ask|full_auto|reset]  Open permission picker or set & save policy",
				"  /setup                             Launch interactive LLM provider setup wizard",
				"  /provider [list|use|default|add|set|key|remove]  Manage & switch providers",
				"  /model [id|provider/id|list|add|remove|default]  View, switch, or configure models",
				"  /effort [none|low|medium|high|max|off]  View or set reasoning effort",
				"  /compact                           Summarize earlier conversation (async)",
				"  /undo                              Restore latest git checkpoint (async)",
				"  /diff                              Show current git diff summary",
				"  /trace                             Show token, context%, cache%, and timing stats",
				"  /status                            Show session, rules, skills, tools, and cache status",
				"  /skills [list|show|reload|status|avail|use|remove|sync]  Inspect or manage skills via skill-hub",
				"  /mcp [reload]                      List MCP tools or reload MCP connections",
				"  /export [path]                     Export conversation as Markdown",
				"  /init                              Scan repository and generate/update AGENTS.md",
				"  /new                               Start a fresh persisted session",
				"  !<cmd>                             Run local shell command directly (no LLM tokens)",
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
				"  Right-click Copy & clear active selection, or paste clipboard when unselected",
				"  Up/Down     History / popup navigation  PgUp/PgDn   Scroll transcript / diff",
				"  End         Jump to bottom & follow     Esc         Cancel running op / close",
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

type permPickerOption struct {
	key   string
	badge string
	desc  string
}

func (m *Model) openPermPicker() {
	m.pickerOpen = false
	m.completion = completionState{}
	m.permPickerOpen = true
	m.clearSelection()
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

func (m *Model) configuredConfigPath() string {
	if strings.TrimSpace(m.configPath) != "" {
		return strings.TrimSpace(m.configPath)
	}
	if m.cfg != nil && strings.TrimSpace(m.cfg.ConfigFile) != "" {
		return strings.TrimSpace(m.cfg.ConfigFile)
	}
	return ""
}

func (m *Model) persistPermissionMode(mode permission.Mode) (string, error) {
	path := m.configuredConfigPath()
	if path == "" {
		return "", nil
	}
	fileCfg, err := config.LoadConfigFile(path)
	if err != nil {
		return path, err
	}
	fileCfg.PermissionMode = string(mode)
	if err := config.SaveConfigFile(path, fileCfg); err != nil {
		return path, err
	}
	if m.cfg != nil {
		m.cfg.PermissionMode = string(mode)
		m.cfg.ConfigFile = path
	}
	return path, nil
}

func normalizePermEnv(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "read_only", "read-only":
		return string(permission.ModeReadOnly)
	case "full_auto", "full-auto", "auto":
		return string(permission.ModeFullAuto)
	case "ask":
		return string(permission.ModeAsk)
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func (m *Model) setPermByArg(argLower string) (string, bool) {
	var mode permission.Mode
	switch argLower {
	case "read_only", "read-only", "ro":
		mode = permission.ModeReadOnly
	case "ask":
		mode = permission.ModeAsk
	case "full_auto", "full-auto", "auto":
		mode = permission.ModeFullAuto
	case "reset", "clear-grants":
		m.engine.ResetPermissionGrants()
		return "Cleared session permission grants.", true
	default:
		return "", false
	}
	m.engine.SetPermissionMode(mode)
	if m.cfg != nil {
		m.cfg.PermissionMode = string(mode)
	}
	path, err := m.persistPermissionMode(mode)
	if err != nil {
		return fmt.Sprintf("Permission mode set to %s (session only; failed to save %s: %v).", mode, path, err), true
	}
	if path != "" {
		if envPerm := strings.TrimSpace(os.Getenv("WORKORCH_PERMISSION_MODE")); envPerm != "" && normalizePermEnv(envPerm) != string(mode) {
			return fmt.Sprintf("Permission mode set to %s (saved to %s; note: WORKORCH_PERMISSION_MODE=%s will override on restart unless unset).", mode, path, envPerm), true
		}
		return fmt.Sprintf("Permission mode set to %s (saved to %s).", mode, path), true
	}
	return fmt.Sprintf("Permission mode set to %s.", mode), true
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

func (m *Model) formatTranscriptMarkdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# WorkOrch Session Export\n\n")
	if m.engine.SessionPersisted() {
		fmt.Fprintf(&b, "- **Session**: `%s`\n", m.engine.SessionID())
	}
	fmt.Fprintf(&b, "- **Workspace**: `%s`\n", m.cwd)
	fmt.Fprintf(&b, "- **Model**: `%s`\n", m.engine.Model())
	fmt.Fprintf(&b, "- **Exported**: %s\n\n", time.Now().Format(time.RFC3339))

	for i := range m.entries {
		e := m.entries[i]
		switch e.role {
		case "user":
			fmt.Fprintf(&b, "## You\n\n%s\n\n", e.content)
		case "assistant":
			fmt.Fprintf(&b, "## Assistant\n\n%s\n\n", e.content)
		case "thinking":
			fmt.Fprintf(&b, "<details><summary>Thinking</summary>\n\n%s\n\n</details>\n\n", e.content)
		case "tool":
			fmt.Fprintf(&b, "### Tool: `%s` — %s\n\n", e.toolName, e.summary)
			if e.diff != "" {
				fmt.Fprintf(&b, "```diff\n%s\n```\n\n", strings.TrimSuffix(e.diff, "\n"))
			}
			if strings.TrimSpace(e.output) != "" {
				fmt.Fprintf(&b, "```\n%s\n```\n\n", strings.TrimSuffix(e.output, "\n"))
			}
		case "error":
			fmt.Fprintf(&b, "## Error\n\n%s\n\n", e.content)
		case "system":
			fmt.Fprintf(&b, "## System\n\n%s\n\n", e.content)
		}
	}
	if st := strings.TrimSpace(m.streamText); st != "" {
		fmt.Fprintf(&b, "## Assistant\n\n%s\n\n", st)
	}
	return b.String()
}
