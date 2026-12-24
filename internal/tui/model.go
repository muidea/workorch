package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
)

var (
	headerStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("62")).Padding(0, 1)
	userStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("81"))
	thinkStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Italic(true)
	toolStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	errStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	okStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	diffAddStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	diffDelStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	approvalStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("214")).Padding(0, 1)
	todoStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("110"))
	hintStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
)

type entry struct {
	role    string // "user" | "assistant" | "thinking" | "tool" | "error" | "system"
	content string
	diff    string
	isError bool
}

type agentEventMsg struct {
	ev agent.Event
}

type turnDoneMsg struct {
	res agent.RunTurnResult
	err error
}

// ProgramSink bridges agent.EventSink into a Bubbletea program via Send.
type ProgramSink struct {
	mu   sync.Mutex
	send func(tea.Msg)
}

func NewProgramSink() *ProgramSink { return &ProgramSink{} }

func (s *ProgramSink) SetSender(send func(tea.Msg)) {
	s.mu.Lock()
	s.send = send
	s.mu.Unlock()
}

func (s *ProgramSink) Emit(_ context.Context, ev agent.Event) error {
	s.mu.Lock()
	send := s.send
	s.mu.Unlock()
	if send != nil {
		send(agentEventMsg{ev: ev})
	}
	return nil
}

// Model is the root Bubbletea model for interactive CLI/TUI mode.
type Model struct {
	engine  *agent.Engine
	cwd     string
	cleanup func()

	viewport viewport.Model
	input    textarea.Model
	renderer *glamour.TermRenderer

	width       int
	height      int
	ready       bool
	running     bool
	cancelTurn  context.CancelFunc
	pending     *pendingApproval
	entries     []entry
	streamText  string
	streamThink string
	todos       []session.TodoItem
	lastStatus  string
}

// NewModel constructs a TUI Model wired to engine.
func NewModel(engine *agent.Engine, cwd string, cleanup func()) *Model {
	ta := textarea.New()
	ta.Placeholder = "Type a message or /help (Enter to send, Alt+Enter for newline, /exit to quit)"
	ta.Focus()
	ta.SetHeight(3)
	ta.ShowLineNumbers = false

	r, _ := glamour.NewTermRenderer(glamour.WithAutoStyle(), glamour.WithWordWrap(100))

	var entries []entry
	for _, msg := range engine.Messages() {
		txt := strings.TrimSpace(msg.PlainText())
		if txt == "" {
			continue
		}
		switch msg.Role {
		case llm.RoleUser:
			entries = append(entries, entry{role: "user", content: txt})
		case llm.RoleAssistant:
			entries = append(entries, entry{role: "assistant", content: txt})
		}
	}

	return &Model{
		engine:   engine,
		cwd:      cwd,
		cleanup:  cleanup,
		input:    ta,
		renderer: r,
		entries:  entries,
		todos:    engine.Todos(),
	}
}

func (m *Model) Init() tea.Cmd {
	return textarea.Blink
}

func (m *Model) cancelActiveTurn() {
	if m.cancelTurn != nil {
		m.cancelTurn()
		m.cancelTurn = nil
	}
	if m.pending != nil {
		select {
		case m.pending.reply <- permission.ApprovalResponse{Decision: permission.DecisionDeny, Reason: "cancelled"}:
		default:
		}
		m.pending = nil
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		vpHeight := max(5, m.height-8)
		if !m.ready {
			m.viewport = viewport.New(msg.Width, vpHeight)
			m.ready = true
		} else {
			m.viewport.Width = msg.Width
			m.viewport.Height = vpHeight
		}
		m.input.SetWidth(max(20, msg.Width-2))
		m.refreshViewport()
		return m, nil

	case approvalPromptMsg:
		p := msg.pending
		m.pending = &p
		m.refreshViewport()
		return m, nil

	case approvalClearMsg:
		m.pending = nil
		m.refreshViewport()
		return m, nil

	case agentEventMsg:
		m.applyAgentEvent(msg.ev)
		return m, nil

	case turnDoneMsg:
		m.running = false
		m.cancelTurn = nil
		if m.streamThink != "" {
			m.entries = append(m.entries, entry{role: "thinking", content: m.streamThink})
			m.streamThink = ""
		}
		if m.streamText != "" {
			m.entries = append(m.entries, entry{role: "assistant", content: m.streamText})
			m.streamText = ""
		}
		if msg.err != nil {
			m.entries = append(m.entries, entry{role: "error", content: msg.err.Error(), isError: true})
		} else if msg.res.StopReason == "paused_max_loop" {
			m.entries = append(m.entries, entry{role: "system", content: "Reached max loop steps (soft pause). Send 'continue' to resume."})
		}
		m.lastStatus = msg.res.StopReason
		m.refreshViewport()
		return m, nil

	case tea.KeyMsg:
		// Inline approval captures y/a/n/esc/ctrl+c.
		if m.pending != nil {
			switch strings.ToLower(msg.String()) {
			case "y":
				m.resolvePending(permission.DecisionAllowOnce, "")
				return m, nil
			case "a":
				m.resolvePending(permission.DecisionAllowSession, "")
				return m, nil
			case "n", "esc":
				m.resolvePending(permission.DecisionDeny, "denied in TUI")
				return m, nil
			case "ctrl+c":
				m.cancelActiveTurn()
				return m, nil
			}
			return m, nil
		}

		switch msg.Type {
		case tea.KeyCtrlC:
			if m.running {
				m.cancelActiveTurn()
				m.entries = append(m.entries, entry{role: "system", content: "Cancelling active turn..."})
				m.refreshViewport()
				return m, nil
			}
			if m.cleanup != nil {
				m.cleanup()
			}
			return m, tea.Quit

		case tea.KeyEnter:
			if msg.Alt {
				m.input.InsertString("\n")
				return m, nil
			}
			val := strings.TrimSpace(m.input.Value())
			if val == "" {
				return m, nil
			}
			m.input.Reset()

			if out := m.handleSlashCommand(val); out.handled {
				if out.notice != "" {
					m.entries = append(m.entries, entry{role: "system", content: out.notice})
					m.refreshViewport()
				}
				if out.quit {
					if m.cleanup != nil {
						m.cleanup()
					}
					return m, tea.Quit
				}
				return m, nil
			}

			if m.running {
				m.entries = append(m.entries, entry{role: "system", content: "A turn is currently running. Press Ctrl+C to cancel first."})
				m.refreshViewport()
				return m, nil
			}
			m.entries = append(m.entries, entry{role: "user", content: val})
			m.running = true
			ctx, cancel := context.WithCancel(context.Background())
			m.cancelTurn = cancel
			m.refreshViewport()
			return m, func() tea.Msg {
				res, err := m.engine.RunTurn(ctx, val)
				return turnDoneMsg{res: res, err: err}
			}
		}
	}

	var cmd1, cmd2 tea.Cmd
	m.input, cmd1 = m.input.Update(msg)
	if m.ready {
		m.viewport, cmd2 = m.viewport.Update(msg)
	}
	return m, tea.Batch(cmd1, cmd2)
}

func (m *Model) resolvePending(dec permission.Decision, reason string) {
	if m.pending == nil {
		return
	}
	pa := m.pending
	m.pending = nil
	pa.reply <- permission.ApprovalResponse{Decision: dec, Reason: reason}
	m.refreshViewport()
}

func (m *Model) applyAgentEvent(ev agent.Event) {
	switch ev.Type {
	case agent.EventThinkingDelta:
		m.streamThink += ev.Text
	case agent.EventTextDelta:
		m.streamText += ev.Text
	case agent.EventToolCall:
		if m.streamThink != "" {
			m.entries = append(m.entries, entry{role: "thinking", content: m.streamThink})
			m.streamThink = ""
		}
		if m.streamText != "" {
			m.entries = append(m.entries, entry{role: "assistant", content: m.streamText})
			m.streamText = ""
		}
		summary := ev.Summary
		if summary == "" {
			summary = ev.ToolName
		}
		m.entries = append(m.entries, entry{role: "tool", content: "▶ " + ev.ToolName + ": " + summary, diff: ev.Diff})
	case agent.EventToolResult:
		prefix := okStyle.Render("✓ ")
		if ev.IsError {
			prefix = errStyle.Render("✗ ")
		}
		out := ev.Output
		if len(out) > 400 {
			out = out[:400] + "..."
		}
		m.entries = append(m.entries, entry{role: "tool", content: prefix + ev.ToolName + ": " + out, isError: ev.IsError})
	case agent.EventTodoUpdated:
		m.todos = ev.Todos
	}
	m.refreshViewport()
}

func (m *Model) refreshViewport() {
	if !m.ready {
		return
	}
	m.viewport.SetContent(m.renderTranscript())
	m.viewport.GotoBottom()
}

func (m *Model) renderTranscript() string {
	var b strings.Builder
	for _, e := range m.entries {
		switch e.role {
		case "user":
			fmt.Fprintf(&b, "\n%s %s\n", userStyle.Render("You>"), e.content)
		case "thinking":
			fmt.Fprintf(&b, "%s\n", thinkStyle.Render("thinking: "+e.content))
		case "assistant":
			rendered := e.content
			if m.renderer != nil {
				if out, err := m.renderer.Render(e.content); err == nil {
					rendered = strings.TrimSpace(out)
				}
			}
			fmt.Fprintf(&b, "\n%s\n", rendered)
		case "tool":
			if e.isError {
				fmt.Fprintf(&b, "%s\n", errStyle.Render(e.content))
			} else {
				fmt.Fprintf(&b, "%s\n", toolStyle.Render(e.content))
			}
			if e.diff != "" {
				b.WriteString(renderDiff(e.diff))
				b.WriteByte('\n')
			}
		case "error":
			fmt.Fprintf(&b, "%s\n", errStyle.Render("Error: "+e.content))
		case "system":
			fmt.Fprintf(&b, "%s\n", hintStyle.Render(e.content))
		}
	}
	if m.streamThink != "" {
		fmt.Fprintf(&b, "%s\n", thinkStyle.Render("thinking: "+m.streamThink))
	}
	if m.streamText != "" {
		fmt.Fprintf(&b, "\n%s\n", m.streamText)
	}
	return b.String()
}

func renderDiff(diff string) string {
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(diff, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			b.WriteString(diffAddStyle.Render(line))
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			b.WriteString(diffDelStyle.Render(line))
		default:
			b.WriteString(hintStyle.Render(line))
		}
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (m *Model) View() string {
	tr := m.engine.TraceSummary()
	hdr := fmt.Sprintf(" WorkOrch | %s | mode:%s | perm:%s | tok:%d (cache %.0f%%) ",
		m.engine.Model(), m.engine.Mode(), m.engine.PermissionMode(), tr.InputTokens, tr.CacheHitRate()*100)
	if m.running {
		hdr += "| running... "
	}
	var sections []string
	sections = append(sections, headerStyle.Render(hdr))
	if m.ready {
		sections = append(sections, m.viewport.View())
	}
	if len(m.todos) > 0 {
		var tb strings.Builder
		for _, it := range m.todos {
			mark := "[ ]"
			switch it.Status {
			case "in_progress":
				mark = "[~]"
			case "completed":
				mark = "[x]"
			}
			fmt.Fprintf(&tb, "%s %s  ", mark, it.Content)
		}
		sections = append(sections, todoStyle.Render(strings.TrimSpace(tb.String())))
	}
	if m.pending != nil {
		var ab strings.Builder
		fmt.Fprintf(&ab, "Approval required [%s] %s: %s\n", m.pending.req.RiskLevel, m.pending.req.ToolName, m.pending.req.Summary)
		if m.pending.req.DiffPreview != "" {
			ab.WriteString(renderDiff(m.pending.req.DiffPreview))
			ab.WriteByte('\n')
		}
		ab.WriteString("Press [y] Allow once  [a] Allow session  [n] Deny")
		sections = append(sections, approvalStyle.Render(ab.String()))
	} else {
		sections = append(sections, m.input.View())
	}
	return strings.Join(sections, "\n")
}

// Run starts the interactive Charm TUI until the user quits.
func Run(engine *agent.Engine, cwd string, approver *TerminalApprover, sink *ProgramSink, cleanup func()) error {
	m := NewModel(engine, cwd, cleanup)
	p := tea.NewProgram(m, tea.WithAltScreen())
	if approver != nil {
		approver.SetSender(func(msg any) { p.Send(msg) })
	}
	if sink != nil {
		sink.SetSender(p.Send)
	}
	_, err := p.Run()
	if cleanup != nil {
		cleanup()
	}
	return err
}
