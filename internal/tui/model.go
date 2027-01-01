package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tools"
)

type entry struct {
	role    string // "user" | "assistant" | "thinking" | "tool" | "error" | "system"
	content string
	diff    string
	isError bool

	// Merged tool card fields
	toolCallID string
	toolName   string
	summary    string
	output     string
	toolDone   bool
	startedAt  time.Time
	durationMs int64

	// Cached render state to avoid re-running glamour on every streaming delta
	rendered         string
	renderedWidth    int
	renderedExpanded bool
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

// RunOptions configures the interactive Charm TUI program.
type RunOptions struct {
	Engine           *agent.Engine
	CWD              string
	Store            *session.Store
	Approver         *TerminalApprover
	Sink             *ProgramSink
	Config           *config.Config
	ConfigPath       string
	ReloadMCP        func(ctx context.Context) (string, error)
	ReloadSkills     func() []config.Skill
	Cleanup          func()
	OpenSetupOnStart bool
	SetupReason      string
}

// Model is the root Bubbletea model for interactive CLI/TUI mode.
type Model struct {
	engine         *agent.Engine
	store          *session.Store
	cwd            string
	cfg            *config.Config
	configPath     string
	activeProvider string
	reloadMCP      func(ctx context.Context) (string, error)
	reloadSkills   func() []config.Skill
	cleanup        func()

	viewport      viewport.Model
	input         textarea.Model
	feedbackInput textinput.Model
	spinner       spinner.Model
	renderer      *glamour.TermRenderer
	glamourStyle  string // "dark" | "light", detected once before Bubbletea starts
	renderWidth   int

	width      int
	height     int
	ready      bool
	gitBranch  string
	expanded   bool
	autoFollow bool

	running      bool
	cancelling   bool
	hasNewOutput bool
	runStatus    string
	runStartedAt time.Time
	currentStep  int
	cancelTurn   context.CancelFunc

	pending     *pendingApproval
	entries     []entry
	toolIndex   map[string]int
	streamText  string
	streamThink string
	todos       []session.TodoItem
	lastStatus  string

	// Transient one-line status shown in place of the footer hint.
	toast    string
	toastErr bool

	// Transcript render cache + in-app mouse selection state.
	headerRows      int
	renderedContent string
	renderedLines   []string
	plainLines      []string
	sel             selection
	selDragging     bool

	// Completion & input history
	completion      completionState
	fileIndex       []string
	fileIndexLoaded bool
	history         []string
	historyIdx      int
	historyDraft    string

	// Session picker overlay
	pickerOpen  bool
	pickerItems []session.SessionInfo
	pickerIdx   int

	// Permission picker overlay
	permPickerOpen bool
	permPickerIdx  int

	// Masked API key prompt overlay
	secretPromptOpen bool
	secretTarget     string
	secretInput      textinput.Model

	// Interactive LLM provider setup wizard overlay
	setupWizard  *setupWizard
	setupProbeFn func(context.Context, config.ProviderConfig) (time.Duration, error)
}

// NewModel constructs a TUI Model wired to engine.
func NewModel(engine *agent.Engine, cwd string, cleanup func()) *Model {
	return NewModelWithStore(engine, cwd, nil, cleanup)
}

// NewModelWithStore constructs a TUI Model with optional session store for /sessions switching.
func NewModelWithStore(engine *agent.Engine, cwd string, store *session.Store, cleanup func()) *Model {
	ta := textarea.New()
	ta.Placeholder = "Message agent, / for commands, @ for files (Alt+Enter for newline)"
	ta.Focus()
	ta.SetHeight(3)
	ta.ShowLineNumbers = false
	ta.Prompt = "› "
	ta.FocusedStyle.Base = lipgloss.NewStyle()
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.FocusedStyle.CursorLineNumber = lipgloss.NewStyle()
	ta.FocusedStyle.EndOfBuffer = lipgloss.NewStyle().Foreground(colorMuted)
	ta.FocusedStyle.LineNumber = lipgloss.NewStyle().Foreground(colorMuted)
	ta.FocusedStyle.Placeholder = lipgloss.NewStyle().Foreground(colorMuted)
	ta.FocusedStyle.Prompt = lipgloss.NewStyle().Foreground(colorUserBar)
	ta.FocusedStyle.Text = lipgloss.NewStyle()
	ta.BlurredStyle = ta.FocusedStyle
	ta.BlurredStyle.Prompt = lipgloss.NewStyle().Foreground(colorMuted)

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colorWarn)

	styleName := "dark"
	if term.IsTerminal(os.Stdout.Fd()) && !lipgloss.HasDarkBackground() {
		styleName = "light"
	}

	m := &Model{
		engine:        engine,
		store:         store,
		cwd:           cwd,
		cleanup:       cleanup,
		input:         ta,
		feedbackInput: newFeedbackInput(),
		secretInput:   newSecretInput(),
		spinner:       sp,
		glamourStyle:  styleName,
		autoFollow:    true,
		toolIndex:     make(map[string]int),
		historyIdx:    -1,
		todos:         engine.Todos(),
	}
	m.rebuildRenderer(100)
	m.loadHistoryEntries(engine.Messages())
	return m
}

func (m *Model) rebuildRenderer(width int) {
	wrap := max(20, width-4)
	if m.renderer != nil && m.renderWidth == wrap {
		return
	}
	style := m.glamourStyle
	if style != "light" {
		style = "dark"
	}
	// Use WithStyles (built from standard Light/Dark configs with backgrounds cleared)
	// instead of WithAutoStyle so WindowSizeMsg never sends OSC 11 / reads stdin while
	// Bubbletea's raw-mode cancelreader is active.
	r, err := glamour.NewTermRenderer(glamour.WithStyles(buildGlamourStyle(style)), glamour.WithWordWrap(wrap))
	if err == nil {
		m.renderer = r
		m.renderWidth = wrap
	}
}

func (m *Model) applyWindowSize(w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	if m.ready && w != m.width {
		m.clearSelection()
	}
	m.width = w
	m.height = h
	m.rebuildRenderer(w)
	m.input.SetHeight(responsiveInputHeight(h))
	m.input.SetWidth(max(12, w-6))
	if !m.ready {
		m.viewport = viewport.New(max(16, w), max(1, h-6))
		m.ready = true
	}
	m.layoutViewport()
	m.refreshViewport()
}

func (m *Model) loadHistoryEntries(msgs []llm.Message) {
	m.entries = nil
	m.toolIndex = make(map[string]int)
	for _, msg := range msgs {
		txt := strings.TrimSpace(msg.PlainText())
		if txt == "" {
			continue
		}
		switch msg.Role {
		case llm.RoleUser:
			m.entries = append(m.entries, entry{role: "user", content: txt})
		case llm.RoleAssistant:
			m.entries = append(m.entries, entry{role: "assistant", content: txt})
		}
	}
}

func (m *Model) Init() tea.Cmd {
	if m.setupWizard != nil {
		return tea.Batch(textinput.Blink, detectGitBranchCmd(m.cwd), tea.WindowSize())
	}
	return tea.Batch(textarea.Blink, detectGitBranchCmd(m.cwd), tea.WindowSize())
}

func (m *Model) openSetupWizard(reason string, onStartup bool) {
	m.completion = completionState{}
	m.pickerOpen = false
	m.permPickerOpen = false
	m.secretPromptOpen = false
	m.clearSelection()
	m.input.Blur()
	m.setupWizard = newSetupWizard(m.effectiveConfigPath(), reason, onStartup, m.setupProbeFn)
}

func (m *Model) finishSetupWizard(out setupWizardOutcome) {
	m.setupWizard = nil
	if out.saved {
		m.syncRuntimeFromSaved(out.fileCfg, out.path)
		resolved, _ := m.applyResolvedProvider(out.alias, out.model, true)
		if m.store != nil && !m.engine.SessionPersisted() {
			newSess := m.store.NewLazy(session.MetaPayload{
				CWD:      m.cwd,
				Model:    resolved.Model,
				Provider: resolved.Name,
				Mode:     m.engine.Mode(),
			})
			m.engine.SwitchSession(newSess, nil)
		}
		connInfo := ""
		if out.probeDur > 0 {
			connInfo = fmt.Sprintf(" Connected in %dms.", out.probeDur.Round(time.Millisecond).Milliseconds())
		}
		m.entries = append(m.entries, entry{
			role:    "system",
			content: fmt.Sprintf("Saved provider %q (type=%s, model=%s, key=%s) to %s.%s Ready to chat.", resolved.Name, resolved.EffectiveType(), resolved.Model, out.masked, out.path, connInfo),
		})
	} else if out.skipped {
		m.entries = append(m.entries, entry{
			role:    "system",
			content: "Setup skipped. Run /setup anytime to configure an LLM provider.",
		})
	}
	m.input.Focus()
	m.layoutViewport()
	m.refreshViewport()
}

func (m *Model) startRunning(cancel context.CancelFunc, status string) {
	m.running = true
	m.cancelling = false
	m.cancelTurn = cancel
	m.runStatus = status
	m.runStartedAt = time.Now()
	m.currentStep = 0
}

func (m *Model) stopRunning() {
	m.running = false
	m.cancelling = false
	m.cancelTurn = nil
	m.runStatus = ""
	m.currentStep = 0
}

func (m *Model) setRunStatus(status string) {
	if !m.cancelling {
		m.runStatus = status
	}
}

func (m *Model) cancelActiveTurn() []string {
	cleared := m.engine.ClearQueuedInputs()
	if m.cancelTurn != nil {
		m.cancelTurn()
		m.cancelTurn = nil
	}
	if m.pending != nil {
		m.feedbackInput.Reset()
		m.feedbackInput.Blur()
		if m.pending.reply != nil {
			select {
			case m.pending.reply <- permission.ApprovalResponse{Decision: permission.DecisionDeny, Reason: "cancelled"}:
			default:
			}
		}
		m.pending = nil
	}
	m.cancelling = true
	if m.running {
		m.runStatus = "Cancelling…"
	}
	return cleared
}

func (m *Model) requestCancelActive() {
	wasCancelling := m.cancelling
	cleared := m.cancelActiveTurn()
	switch {
	case !wasCancelling:
		notice := "Cancelling active operation..."
		if len(cleared) > 0 {
			notice = fmt.Sprintf("Cancelling active operation... (cleared %d queued)", len(cleared))
		}
		m.entries = append(m.entries, entry{role: "system", content: notice})
	case len(cleared) > 0:
		m.entries = append(m.entries, entry{role: "system", content: fmt.Sprintf("Cancellation in progress... (cleared %d queued)", len(cleared))})
	default:
		m.setToast("Cancellation already in progress...", false)
	}
	m.layoutViewport()
	m.refreshViewport()
}

func (m *Model) restoreQueuedInputs() {
	if cleared := m.engine.ClearQueuedInputs(); len(cleared) > 0 && m.input.Value() == "" {
		m.input.SetValue(strings.Join(cleared, "\n\n"))
		m.input.CursorEnd()
		m.updateCompletion()
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.applyWindowSize(msg.Width, msg.Height)
		return m, nil

	case spinner.TickMsg:
		if m.setupWizard != nil && m.setupWizard.probing {
			var cmd tea.Cmd
			m.setupWizard.spinner, cmd = m.setupWizard.spinner.Update(msg)
			return m, cmd
		}
		if !m.running {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case setupProbeResultMsg:
		if m.setupWizard == nil {
			return m, nil
		}
		out, cmd := m.setupWizard.handleProbeResult(msg)
		if out.done {
			m.finishSetupWizard(out)
			return m, nil
		}
		return m, cmd

	case gitBranchMsg:
		m.gitBranch = msg.branch
		m.layoutViewport()
		return m, nil

	case approvalPromptMsg:
		p := msg.pending
		m.pending = &p
		m.completion = completionState{}
		m.clearSelection()
		m.feedbackInput.Reset()
		m.layoutViewport()
		m.refreshViewport()
		return m, nil

	case approvalClearMsg:
		m.pending = nil
		m.layoutViewport()
		m.refreshViewport()
		return m, nil

	case agentEventMsg:
		m.applyAgentEvent(msg.ev)
		return m, nil

	case turnDoneMsg:
		m.stopRunning()
		m.flushStreams()
		if errors.Is(msg.err, context.Canceled) || msg.res.StopReason == "cancelled" {
			m.lastStatus = "cancelled"
			m.entries = append(m.entries, entry{role: "system", content: "Operation cancelled."})
			m.restoreQueuedInputs()
		} else if msg.err != nil {
			m.entries = append(m.entries, entry{role: "error", content: msg.err.Error(), isError: true})
			m.restoreQueuedInputs()
			m.lastStatus = msg.res.StopReason
		} else {
			m.lastStatus = msg.res.StopReason
			if queued := m.engine.DrainQueuedInputs(); len(queued) > 0 {
				return m, tea.Batch(detectGitBranchCmd(m.cwd), m.startTurn(strings.Join(queued, "\n\n")))
			}
			if msg.res.StopReason == "paused_max_loop" {
				m.entries = append(m.entries, entry{role: "system", content: "Reached max loop steps (soft pause). Send 'continue' to resume."})
			}
		}
		m.layoutViewport()
		m.refreshViewport()
		return m, detectGitBranchCmd(m.cwd)

	case asyncOpDoneMsg:
		wasCancelling := m.cancelling
		if msg.kind == "compact" || msg.kind == "undo" || msg.kind == "shell" || msg.kind == "mcp" || msg.kind == "skills" {
			m.stopRunning()
		}
		switch msg.kind {
		case "compact":
			if errors.Is(msg.err, context.Canceled) {
				m.entries = append(m.entries, entry{role: "system", content: "Compact cancelled."})
			} else if msg.err != nil {
				m.entries = append(m.entries, entry{role: "error", content: "Compact failed: " + msg.err.Error(), isError: true})
			} else {
				m.clearSelection()
				m.entries = append(m.entries, entry{role: "system", content: "Compacted conversation:\n" + msg.output})
			}
		case "undo":
			if errors.Is(msg.err, context.Canceled) {
				m.entries = append(m.entries, entry{role: "system", content: "Undo cancelled."})
			} else if msg.err != nil {
				m.entries = append(m.entries, entry{role: "error", content: "Undo failed: " + msg.err.Error(), isError: true})
			} else {
				m.entries = append(m.entries, entry{role: "system", content: fmt.Sprintf("Restored workspace to checkpoint %s.", msg.output)})
			}
		case "mcp":
			if errors.Is(msg.err, context.Canceled) {
				m.entries = append(m.entries, entry{role: "system", content: "MCP reload cancelled."})
			} else if msg.err != nil {
				m.entries = append(m.entries, entry{role: "error", content: "MCP reload failed: " + msg.err.Error(), isError: true})
			} else {
				m.entries = append(m.entries, entry{role: "system", content: msg.output})
			}
		case "skills":
			if errors.Is(msg.err, context.Canceled) {
				m.entries = append(m.entries, entry{role: "system", content: "Skills command cancelled."})
			} else if msg.err != nil {
				m.entries = append(m.entries, entry{role: "error", content: "Skills command failed: " + msg.err.Error(), isError: true})
			} else {
				m.entries = append(m.entries, entry{role: "system", content: msg.output})
			}
		case "shell":
			out := strings.TrimSpace(msg.output)
			if wasCancelling && msg.err != nil {
				content := "Command cancelled."
				if out != "" {
					content += "\n" + out
				}
				m.entries = append(m.entries, entry{role: "system", content: content})
			} else if msg.err != nil {
				content := msg.err.Error()
				if out != "" {
					content += "\n" + out
				}
				m.entries = append(m.entries, entry{role: "error", content: content, isError: true})
			} else {
				if out == "" {
					out = "(no output)"
				}
				m.entries = append(m.entries, entry{role: "system", content: out})
			}
		case "diff":
			if msg.err != nil {
				m.entries = append(m.entries, entry{role: "error", content: msg.err.Error(), isError: true})
			} else {
				m.entries = append(m.entries, entry{role: "system", content: msg.output, diff: msg.diff})
			}
		}
		if msg.kind == "compact" || msg.kind == "undo" || msg.kind == "shell" || msg.kind == "mcp" || msg.kind == "skills" {
			if msg.err != nil {
				m.restoreQueuedInputs()
			} else if queued := m.engine.DrainQueuedInputs(); len(queued) > 0 {
				turnCmd := m.startTurn(strings.Join(queued, "\n\n"))
				if msg.kind == "undo" || msg.kind == "shell" {
					return m, tea.Batch(detectGitBranchCmd(m.cwd), turnCmd)
				}
				return m, turnCmd
			}
		}
		m.layoutViewport()
		m.refreshViewport()
		if msg.kind == "undo" || msg.kind == "shell" {
			return m, detectGitBranchCmd(m.cwd)
		}
		return m, nil

	case clipboardCopiedMsg:
		if msg.err != nil {
			m.setToast("Copy failed: "+msg.err.Error(), true)
		} else {
			m.setToast(fmt.Sprintf("Copied %s (%d chars) to clipboard.", msg.label, msg.chars), false)
		}
		m.layoutViewport()
		return m, nil

	case clipboardPastedMsg:
		if msg.err != nil {
			m.setToast("Paste failed: "+msg.err.Error(), true)
		} else {
			text := strings.ReplaceAll(msg.text, "\r\n", "\n")
			text = strings.TrimRight(text, "\r\n")
			switch {
			case strings.TrimSpace(text) == "":
				m.setToast("Clipboard is empty.", false)
			case m.setupWizard != nil:
				if info, ok := m.setupWizard.handlePaste(text); ok {
					m.setToast(info, false)
				}
			case m.secretPromptOpen:
				singleLine := strings.ReplaceAll(text, "\n", " ")
				m.secretInput.SetValue(m.secretInput.Value() + singleLine)
				m.secretInput.CursorEnd()
				m.setToast("Pasted API key into masked input.", false)
			case m.pending != nil && m.pending.feedback:
				singleLine := strings.ReplaceAll(text, "\n", " ")
				m.feedbackInput.SetValue(m.feedbackInput.Value() + singleLine)
				m.feedbackInput.CursorEnd()
				m.setToast(fmt.Sprintf("Pasted %d chars.", utf8.RuneCountInString(singleLine)), false)
			case m.pending == nil && !m.pickerOpen && !m.permPickerOpen:
				m.input.InsertString(text)
				m.updateCompletion()
				m.setToast(fmt.Sprintf("Pasted %d chars.", utf8.RuneCountInString(text)), false)
			}
		}
		m.layoutViewport()
		return m, nil

	case sessionsLoadedMsg:
		if msg.err != nil {
			m.entries = append(m.entries, entry{role: "error", content: "List sessions failed: " + msg.err.Error(), isError: true})
			m.refreshViewport()
			return m, nil
		}
		m.pickerItems = msg.items
		m.pickerIdx = 0
		m.pickerOpen = true
		m.completion = completionState{}
		m.clearSelection()
		m.layoutViewport()
		return m, nil

	case sessionSwitchedMsg:
		m.pickerOpen = false
		if msg.err != nil {
			m.entries = append(m.entries, entry{role: "error", content: "Switch session failed: " + msg.err.Error(), isError: true})
			m.layoutViewport()
			m.refreshViewport()
			return m, nil
		}
		m.engine.SwitchSession(msg.sess, msg.state)
		m.streamText = ""
		m.streamThink = ""
		m.todos = m.engine.Todos()
		m.clearSelection()
		m.loadHistoryEntries(m.engine.Messages())
		if msg.state == nil {
			if msg.sess != nil && !msg.sess.Persisted() {
				m.entries = append(m.entries, entry{role: "system", content: "Started new session (will save on first message)."})
			} else {
				m.entries = append(m.entries, entry{role: "system", content: fmt.Sprintf("Started new session %s.", msg.sess.ID)})
			}
		} else {
			m.entries = append(m.entries, entry{role: "system", content: fmt.Sprintf("Resumed session %s.", msg.sess.ID)})
		}
		m.autoFollow = true
		m.hasNewOutput = false
		m.layoutViewport()
		m.refreshViewport()
		return m, nil

	case tea.MouseMsg:
		if m.setupWizard != nil {
			if !tea.MouseEvent(msg).IsWheel() {
				if cmd, handled := m.handleRightClickPaste(msg); handled {
					return m, cmd
				}
			}
			return m, nil
		}
		if !m.ready || m.pickerOpen || m.permPickerOpen {
			return m, nil
		}
		// Masked API key overlay only allows right-click paste.
		if m.secretPromptOpen {
			if !tea.MouseEvent(msg).IsWheel() {
				if cmd, handled := m.handleRightClickPaste(msg); handled {
					return m, cmd
				}
			}
			return m, nil
		}
		// A live approval that is not collecting feedback stays keyboard-only.
		if m.pending != nil && !m.pending.feedback {
			return m, nil
		}
		// In-app drag selection over the transcript (wheel events fall through).
		if !tea.MouseEvent(msg).IsWheel() {
			if m.pending == nil {
				if cmd, handled := m.handleMouseSelection(msg); handled {
					return m, cmd
				}
			}
			if cmd, handled := m.handleRightClickPaste(msg); handled {
				return m, cmd
			}
		}
		if m.pending != nil {
			return m, nil
		}
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		m.syncAutoFollow()
		return m, cmd

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	if m.setupWizard != nil {
		return m, m.setupWizard.updateActiveInput(msg)
	}

	var cmd1, cmd2 tea.Cmd
	m.input, cmd1 = m.input.Update(msg)
	if m.ready {
		m.viewport, cmd2 = m.viewport.Update(msg)
		m.syncAutoFollow()
	}
	return m, tea.Batch(cmd1, cmd2)
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Any key press dismisses a transient toast.
	m.toast = ""
	m.toastErr = false

	// 0. Interactive setup wizard captures all keys.
	if m.setupWizard != nil {
		out, cmd := m.setupWizard.handleKey(msg)
		if out.done {
			m.finishSetupWizard(out)
			return m, nil
		}
		return m, cmd
	}

	// 1. Masked API key input overlay captures keys.
	if m.secretPromptOpen {
		switch msg.Type {
		case tea.KeyEsc:
			m.secretPromptOpen = false
			m.secretTarget = ""
			m.secretInput.Reset()
			m.secretInput.Blur()
			m.layoutViewport()
			return m, nil
		case tea.KeyEnter:
			target := m.secretTarget
			val := strings.TrimSpace(m.secretInput.Value())
			m.secretPromptOpen = false
			m.secretTarget = ""
			m.secretInput.Reset()
			m.secretInput.Blur()
			notice, err := m.applySecretForProvider(target, val)
			if err != nil {
				m.entries = append(m.entries, entry{role: "error", content: "Failed to save API key: " + err.Error(), isError: true})
			} else {
				m.entries = append(m.entries, entry{role: "system", content: notice})
			}
			m.layoutViewport()
			m.refreshViewport()
			return m, nil
		case tea.KeyCtrlV:
			return m, readClipboardCmd()
		case tea.KeyCtrlC:
			m.secretPromptOpen = false
			m.secretTarget = ""
			m.secretInput.Reset()
			m.secretInput.Blur()
			m.layoutViewport()
			return m, nil
		}
		var cmd tea.Cmd
		m.secretInput, cmd = m.secretInput.Update(msg)
		return m, cmd
	}

	// 2. Inline approval overlay captures keys.
	if m.pending != nil {
		if m.pending.feedback {
			switch msg.Type {
			case tea.KeyEsc:
				m.pending.feedback = false
				m.feedbackInput.Reset()
				m.feedbackInput.Blur()
				m.layoutViewport()
				return m, nil
			case tea.KeyEnter:
				reason := strings.TrimSpace(m.feedbackInput.Value())
				if reason == "" {
					reason = "denied with feedback"
				}
				m.feedbackInput.Blur()
				m.resolvePending(permission.DecisionDeny, reason)
				return m, nil
			case tea.KeyCtrlV:
				return m, readClipboardCmd()
			case tea.KeyCtrlC:
				m.requestCancelActive()
				return m, nil
			}
			var cmd tea.Cmd
			m.feedbackInput, cmd = m.feedbackInput.Update(msg)
			return m, cmd
		}

		switch strings.ToLower(msg.String()) {
		case "y":
			m.resolvePending(permission.DecisionAllowOnce, "")
			return m, nil
		case "a":
			m.resolvePending(permission.DecisionAllowSession, "")
			return m, nil
		case "n":
			m.resolvePending(permission.DecisionDeny, "denied in TUI")
			return m, nil
		case "r":
			m.pending.feedback = true
			m.feedbackInput.Reset()
			m.feedbackInput.Focus()
			m.layoutViewport()
			return m, textinput.Blink
		case "j", "down":
			m.pending.diffScroll++
			return m, nil
		case "k", "up":
			m.pending.diffScroll = max(0, m.pending.diffScroll-1)
			return m, nil
		case "pgdown":
			m.pending.diffScroll += 6
			return m, nil
		case "pgup":
			m.pending.diffScroll = max(0, m.pending.diffScroll-6)
			return m, nil
		case "ctrl+y":
			return m, copyTextCmd("approval details", m.pendingApprovalText())
		case "esc", "ctrl+c":
			m.requestCancelActive()
			return m, nil
		}
		return m, nil
	}

	// 2. Session picker overlay.
	if m.pickerOpen {
		switch msg.Type {
		case tea.KeyEsc:
			m.pickerOpen = false
			m.layoutViewport()
			return m, nil
		case tea.KeyUp:
			if m.pickerIdx > 0 {
				m.pickerIdx--
			}
			return m, nil
		case tea.KeyDown:
			if m.pickerIdx < len(m.pickerItems)-1 {
				m.pickerIdx++
			}
			return m, nil
		case tea.KeyEnter:
			if len(m.pickerItems) == 0 || m.store == nil {
				m.pickerOpen = false
				m.layoutViewport()
				return m, nil
			}
			chosen := m.pickerItems[m.pickerIdx]
			m.pickerOpen = false
			m.layoutViewport()
			store := m.store
			cwd := m.cwd
			return m, func() tea.Msg {
				sess, state, err := store.Open(cwd, chosen.SessionID)
				return sessionSwitchedMsg{sess: sess, state: state, err: err}
			}
		case tea.KeyCtrlC:
			m.pickerOpen = false
			m.layoutViewport()
			return m, nil
		}
		return m, nil
	}

	// 2b. Permission picker overlay.
	if m.permPickerOpen {
		opts := m.permPickerOptions()
		switch msg.Type {
		case tea.KeyEsc, tea.KeyCtrlC, tea.KeyCtrlP:
			m.permPickerOpen = false
			m.layoutViewport()
			return m, nil
		case tea.KeyUp:
			if len(opts) > 0 {
				if m.permPickerIdx > 0 {
					m.permPickerIdx--
				} else {
					m.permPickerIdx = len(opts) - 1
				}
			}
			return m, nil
		case tea.KeyDown:
			if len(opts) > 0 {
				m.permPickerIdx = (m.permPickerIdx + 1) % len(opts)
			}
			return m, nil
		case tea.KeyEnter:
			if m.permPickerIdx >= 0 && m.permPickerIdx < len(opts) {
				m.applyPermChoice(opts[m.permPickerIdx].key)
			}
			m.permPickerOpen = false
			m.refreshViewport()
			m.layoutViewport()
			return m, nil
		case tea.KeyRunes:
			if len(msg.Runes) == 1 {
				switch msg.Runes[0] {
				case 'k', 'K':
					if len(opts) > 0 {
						if m.permPickerIdx > 0 {
							m.permPickerIdx--
						} else {
							m.permPickerIdx = len(opts) - 1
						}
					}
				case 'j', 'J':
					if len(opts) > 0 {
						m.permPickerIdx = (m.permPickerIdx + 1) % len(opts)
					}
				case '1':
					m.applyPermChoice(string(permission.ModeReadOnly))
					m.permPickerOpen = false
					m.refreshViewport()
					m.layoutViewport()
				case '2':
					m.applyPermChoice(string(permission.ModeAsk))
					m.permPickerOpen = false
					m.refreshViewport()
					m.layoutViewport()
				case '3':
					m.applyPermChoice(string(permission.ModeFullAuto))
					m.permPickerOpen = false
					m.refreshViewport()
					m.layoutViewport()
				case 'r', 'R':
					m.applyPermChoice("reset")
					m.permPickerOpen = false
					m.refreshViewport()
					m.layoutViewport()
				}
			}
		}
		return m, nil
	}

	// 3. Global shortcuts.
	switch msg.Type {
	case tea.KeyCtrlC:
		if m.running {
			m.requestCancelActive()
			return m, nil
		}
		if m.cleanup != nil {
			m.cleanup()
		}
		return m, tea.Quit

	case tea.KeyShiftTab:
		if m.engine.Mode() == "plan" {
			m.engine.SetMode("build")
			m.entries = append(m.entries, entry{role: "system", content: "Switched to BUILD mode."})
		} else {
			m.engine.SetMode("plan")
			m.entries = append(m.entries, entry{role: "system", content: "Switched to PLAN mode (read-only)."})
		}
		m.refreshViewport()
		return m, nil

	case tea.KeyCtrlP:
		m.openPermPicker()
		return m, nil

	case tea.KeyCtrlY:
		if m.selectionVisible() {
			if text := m.selectionText(); text != "" {
				return m, copyTextCmd("selection", text)
			}
		} else if m.sel.active && !m.selDragging {
			m.clearSelection()
		}
		if cmd := m.copyViewCmd(); cmd != nil {
			return m, cmd
		}
		m.setToast("Nothing visible to copy yet.", false)
		return m, nil

	case tea.KeyCtrlV:
		return m, readClipboardCmd()

	case tea.KeyCtrlO:
		m.expanded = !m.expanded
		m.clearSelection()
		m.refreshViewport()
		return m, nil

	case tea.KeyPgUp:
		if m.ready {
			m.viewport.ViewUp()
			m.syncAutoFollow()
		}
		return m, nil

	case tea.KeyPgDown:
		if m.ready {
			m.viewport.ViewDown()
			m.syncAutoFollow()
		}
		return m, nil

	case tea.KeyEnd:
		if m.ready {
			m.viewport.GotoBottom()
			m.autoFollow = true
			m.hasNewOutput = false
		}
		return m, nil

	case tea.KeyEsc:
		if m.completion.kind != completionNone {
			m.completion = completionState{}
			m.layoutViewport()
			return m, nil
		}
		if m.selDragging || m.selectionVisible() {
			m.clearSelection()
			return m, nil
		}
		if m.sel.active {
			m.clearSelection()
		}
		if m.running {
			m.requestCancelActive()
			return m, nil
		}
		if m.input.Value() != "" {
			m.input.Reset()
			m.historyIdx = -1
			m.layoutViewport()
			return m, nil
		}
		return m, nil
	}

	// 4. Completion popup navigation.
	if m.completion.kind != completionNone {
		switch msg.Type {
		case tea.KeyUp:
			if m.completion.selected > 0 {
				m.completion.selected--
			} else {
				m.completion.selected = len(m.completion.items) - 1
			}
			return m, nil
		case tea.KeyDown:
			m.completion.selected = (m.completion.selected + 1) % len(m.completion.items)
			return m, nil
		case tea.KeyTab:
			m.applySelectedCompletion()
			m.layoutViewport()
			return m, nil
		case tea.KeyEnter:
			if !msg.Alt {
				sel := m.completion.items[m.completion.selected]
				kind := m.completion.kind
				m.applySelectedCompletion()
				m.layoutViewport()
				// If it's a no-arg slash command or argument completion, execute immediately for snappy UX.
				if (kind == completionSlash || kind == completionPermArg || kind == completionReasoningArg || kind == completionMCPArg) && !strings.HasSuffix(sel.Insert, " ") {
					return m.submitInput()
				}
				return m, nil
			}
		}
	}

	// 5. Input history navigation when popup is closed.
	if msg.Type == tea.KeyUp && m.input.Line() == 0 {
		if m.historyPrev() {
			m.updateCompletion()
			m.layoutViewport()
			return m, nil
		}
	}
	if msg.Type == tea.KeyDown && m.historyIdx != -1 {
		if m.historyNext() {
			m.updateCompletion()
			m.layoutViewport()
			return m, nil
		}
	}

	// 6. Enter / Alt+Enter handling.
	if msg.Type == tea.KeyEnter {
		if msg.Alt {
			m.input.InsertString("\n")
			m.updateCompletion()
			m.layoutViewport()
			return m, nil
		}
		return m.submitInput()
	}

	// 7. Default textarea update + completion refresh.
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.updateCompletion()
	m.layoutViewport()
	return m, cmd
}

func (m *Model) submitInput() (tea.Model, tea.Cmd) {
	val := strings.TrimSpace(m.input.Value())
	if val == "" {
		return m, nil
	}
	m.clearSelection()
	m.input.Reset()
	m.completion = completionState{}
	m.pushHistory(redactSensitiveCommand(val))

	if out := m.handleSlashCommand(val); out.handled {
		if out.notice != "" {
			m.entries = append(m.entries, entry{role: "system", content: out.notice})
		}
		m.layoutViewport()
		m.refreshViewport()
		if out.quit {
			if m.cleanup != nil {
				m.cleanup()
			}
			return m, tea.Quit
		}
		if out.startPrompt != "" {
			return m, m.startTurn(out.startPrompt)
		}
		return m, out.cmd
	}

	if strings.HasPrefix(val, "!") {
		cmdStr := strings.TrimSpace(val[1:])
		if cmdStr == "" {
			m.entries = append(m.entries, entry{role: "system", content: "Usage: !<shell command> (runs locally without calling the LLM)"})
			m.refreshViewport()
			return m, nil
		}
		if m.running {
			m.entries = append(m.entries, entry{role: "system", content: "Busy — press Esc or Ctrl+C to cancel the active operation before running !<cmd>."})
			m.refreshViewport()
			return m, nil
		}
		m.entries = append(m.entries, entry{role: "system", content: "$ " + cmdStr})
		m.autoFollow = true
		m.hasNewOutput = false
		ctx, cancel := context.WithCancel(context.Background())
		m.startRunning(cancel, "Running !"+fitSingleLine(cmdStr, 32)+"…")
		m.layoutViewport()
		m.refreshViewport()
		cwd := m.cwd
		return m, tea.Batch(m.spinner.Tick, func() tea.Msg {
			out, code, cancelled, err := tools.RunShellCommand(ctx, cwd, cmdStr, 60*time.Second)
			if cancelled {
				return asyncOpDoneMsg{kind: "shell", output: out, err: fmt.Errorf("command cancelled or timed out")}
			}
			if err != nil {
				return asyncOpDoneMsg{kind: "shell", output: out, err: fmt.Errorf("exit code %d", code)}
			}
			return asyncOpDoneMsg{kind: "shell", output: out}
		})
	}

	if m.running {
		n := m.engine.EnqueueInput(val)
		m.setToast(fmt.Sprintf("Queued follow-up (%d pending) — will be sent at next step.", n), false)
		m.layoutViewport()
		return m, nil
	}
	return m, m.startTurn(val)
}

func (m *Model) startTurn(val string) tea.Cmd {
	m.clearSelection()
	m.toast = ""
	m.toastErr = false
	m.entries = append(m.entries, entry{role: "user", content: val})
	m.autoFollow = true
	m.hasNewOutput = false
	ctx, cancel := context.WithCancel(context.Background())
	m.startRunning(cancel, "Thinking…")
	m.layoutViewport()
	m.refreshViewport()
	return tea.Batch(m.spinner.Tick, func() tea.Msg {
		res, err := m.engine.RunTurn(ctx, val)
		return turnDoneMsg{res: res, err: err}
	})
}

func (m *Model) resolvePending(dec permission.Decision, reason string) {
	if m.pending == nil {
		return
	}
	pa := m.pending
	m.pending = nil
	pa.reply <- permission.ApprovalResponse{Decision: dec, Reason: reason}
	m.layoutViewport()
	m.refreshViewport()
}

func (m *Model) flushStreams() {
	if m.streamThink != "" {
		m.entries = append(m.entries, entry{role: "thinking", content: m.streamThink})
		m.streamThink = ""
	}
	if m.streamText != "" {
		m.entries = append(m.entries, entry{role: "assistant", content: m.streamText})
		m.streamText = ""
	}
}

func (m *Model) applyAgentEvent(ev agent.Event) {
	switch ev.Type {
	case agent.EventTurnStart:
		if ev.Text != "" {
			m.toast = ""
			m.toastErr = false
			m.flushStreams()
			m.entries = append(m.entries, entry{role: "user", content: ev.Text})
			m.layoutViewport()
		}
		m.setRunStatus("Thinking…")
	case agent.EventThinkingDelta:
		if ev.Reset {
			m.streamThink = ""
		}
		m.streamThink += ev.Text
		if ev.Step > 0 {
			m.currentStep = ev.Step
		}
		m.setRunStatus("Thinking…")
	case agent.EventTextDelta:
		m.streamText += ev.Text
		if ev.Step > 0 {
			m.currentStep = ev.Step
		}
		m.setRunStatus("Responding…")
	case agent.EventToolCall:
		m.flushStreams()
		if ev.Step > 0 {
			m.currentStep = ev.Step
		}
		summary := ev.Summary
		if summary == "" {
			summary = ev.ToolName
		}
		m.setRunStatus("Running " + ev.ToolName + "…")
		e := entry{
			role:       "tool",
			toolCallID: ev.ToolCallID,
			toolName:   ev.ToolName,
			summary:    summary,
			diff:       ev.Diff,
			startedAt:  time.Now(),
		}
		idx := len(m.entries)
		m.entries = append(m.entries, e)
		if ev.ToolCallID != "" {
			m.toolIndex[ev.ToolCallID] = idx
		}
	case agent.EventToolResult:
		if idx, ok := m.toolIndex[ev.ToolCallID]; ok && idx < len(m.entries) {
			e := &m.entries[idx]
			e.toolDone = true
			e.isError = ev.IsError
			e.output = ev.Output
			if !e.startedAt.IsZero() {
				e.durationMs = time.Since(e.startedAt).Milliseconds()
			}
			e.rendered = "" // invalidate cache
		} else {
			m.entries = append(m.entries, entry{
				role:       "tool",
				toolCallID: ev.ToolCallID,
				toolName:   ev.ToolName,
				summary:    ev.ToolName,
				output:     ev.Output,
				toolDone:   true,
				isError:    ev.IsError,
			})
		}
		m.setRunStatus("Thinking…")
	case agent.EventTodoUpdated:
		m.todos = ev.Todos
		m.layoutViewport()
	}
	m.refreshViewport()
}

func (m *Model) syncAutoFollow() {
	if !m.ready {
		return
	}
	if m.viewport.AtBottom() {
		m.autoFollow = true
		m.hasNewOutput = false
	} else {
		m.autoFollow = false
	}
}

func (m *Model) refreshViewport() {
	if !m.ready {
		return
	}
	m.setTranscriptContent(m.renderTranscript())
	if m.autoFollow {
		m.viewport.GotoBottom()
		m.hasNewOutput = false
	} else {
		m.hasNewOutput = true
	}
}

func (m *Model) renderEntry(e *entry) string {
	w := max(16, m.width)
	contentW := max(12, w-2)
	if e.rendered != "" && e.renderedWidth == w && e.renderedExpanded == m.expanded {
		return e.rendered
	}
	var out string
	switch e.role {
	case "user":
		blockW := max(14, w-1) // +1 left border = w
		body := userLabelStyle.Render("You") + "\n" + e.content
		out = "\n" + userBlockStyle.Width(blockW).Render(body)
	case "thinking":
		if m.expanded {
			out = thinkStyle.Width(contentW).Render("💭 Thinking:\n" + e.content)
		} else {
			lines := strings.Count(e.content, "\n") + 1
			summary := fmt.Sprintf("💭 Thought (%d lines, %d chars) · Ctrl+O", lines, len(e.content))
			out = thinkStyle.Render(fitSingleLine(summary, contentW))
		}
	case "assistant":
		rendered := e.content
		if m.renderer != nil {
			if r, err := m.renderer.Render(e.content); err == nil {
				rendered = strings.TrimSpace(r)
			}
		} else {
			rendered = wrapText(e.content, contentW)
		}
		out = "\n" + lipgloss.NewStyle().MaxWidth(w).Render(rendered)
	case "tool":
		var b strings.Builder
		dur := ""
		if e.toolDone && e.durationMs > 0 {
			dur = hintStyle.Render(fmt.Sprintf(" (%dms)", e.durationMs))
		}
		var head string
		switch {
		case !e.toolDone:
			head = fmt.Sprintf("%s %s: %s", toolRunningStyle.Render("◌"), e.toolName, e.summary)
		case e.isError:
			head = fmt.Sprintf("%s %s: %s%s", toolErrStyle.Render("✗"), e.toolName, e.summary, dur)
		default:
			head = fmt.Sprintf("%s %s: %s%s", toolDoneStyle.Render("✓"), e.toolName, e.summary, dur)
		}
		b.WriteString(fitSingleLine(head, contentW))
		if e.diff != "" && (m.expanded || e.isError) {
			b.WriteByte('\n')
			b.WriteString(renderDiffWidth(e.diff, contentW))
		}
		if e.toolDone && e.output != "" {
			if m.expanded || e.isError {
				preview := e.output
				if !m.expanded && len(preview) > 500 {
					preview = preview[:500] + "..."
				}
				b.WriteByte('\n')
				b.WriteString(toolBodyStyle.Width(max(12, w)).Render(preview))
			}
		}
		out = b.String()
	case "error":
		out = errStyle.Width(contentW).Render("Error: " + e.content)
	case "system":
		out = hintStyle.Width(contentW).Render(e.content)
		if e.diff != "" {
			out += "\n" + renderDiffWidth(e.diff, contentW)
		}
	}
	// Hard safety clamp so no single line can ever exceed terminal width.
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		if lipgloss.Width(line) > w {
			lines[i] = fitSingleLine(line, w)
		}
	}
	out = strings.Join(lines, "\n")
	e.rendered = out
	e.renderedWidth = w
	e.renderedExpanded = m.expanded
	return out
}

func (m *Model) renderTranscript() string {
	w := max(16, m.width)
	contentW := max(12, w-2)
	var b strings.Builder
	for i := range m.entries {
		b.WriteString(m.renderEntry(&m.entries[i]))
		b.WriteByte('\n')
	}
	if m.streamThink != "" {
		if m.expanded {
			fmt.Fprintf(&b, "%s\n", thinkStyle.Width(contentW).Render("💭 Thinking: "+m.streamThink))
		} else {
			fmt.Fprintf(&b, "%s\n", thinkStyle.Render(fitSingleLine("💭 Thinking…", contentW)))
		}
	}
	if m.streamText != "" {
		fmt.Fprintf(&b, "\n%s\n", wrapText(m.streamText, contentW))
	}
	return b.String()
}

func renderDiffWidth(diff string, maxCells int) string {
	raw := strings.Split(strings.TrimSuffix(diff, "\n"), "\n")
	lines := make([]string, len(raw))
	for i, line := range raw {
		lines[i] = fitSingleLine(line, maxCells)
	}
	return renderDiffLines(lines)
}

func renderDiffLines(lines []string) string {
	var b strings.Builder
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			b.WriteString(diffAddStyle.Render(line))
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			b.WriteString(diffDelStyle.Render(line))
		default:
			b.WriteString(diffMetaStyle.Render(line))
		}
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (m *Model) renderHeader() string {
	w := max(16, m.width)
	innerW := max(10, w-2)
	repo := filepath.Base(m.cwd)
	if m.gitBranch != "" {
		repo += " (" + m.gitBranch + ")"
	}
	modeBadge := buildBadgeStyle.Render("[BUILD]")
	if m.engine.Mode() == "plan" {
		modeBadge = planBadgeStyle.Render("[PLAN]")
	}
	permBadge := permAskBadgeStyle.Render("[ASK]")
	switch m.engine.PermissionMode() {
	case permission.ModeFullAuto:
		permBadge = permAutoBadgeStyle.Render("[AUTO]")
	case permission.ModeReadOnly:
		permBadge = permROBadgeStyle.Render("[RO]")
	}
	tr := m.engine.TraceSummary()
	used, win := m.engine.ContextUsage()
	ctxPart := fmt.Sprintf("tok %d", tr.InputTokens)
	if win > 0 {
		ctxPart = fmt.Sprintf("ctx %.0f%%", float64(used)*100/float64(win))
	}

	var text string
	switch {
	case w >= 100:
		text = fmt.Sprintf("%s  %s  %s  %s  %s  %s · cache %.0f%%",
			brandStyle.Render("◆ WorkOrch"),
			repo,
			m.engine.Model(),
			modeBadge,
			permBadge,
			ctxPart,
			tr.CacheHitRate()*100,
		)
	case w >= 68:
		text = fmt.Sprintf("%s %s %s %s %s %s",
			brandStyle.Render("◆ WorkOrch"),
			filepath.Base(m.cwd),
			m.engine.Model(),
			modeBadge,
			permBadge,
			ctxPart,
		)
	default:
		text = fmt.Sprintf("%s %s %s %s",
			brandStyle.Render("◆ WorkOrch"),
			modeBadge,
			permBadge,
			m.engine.Model(),
		)
	}
	return headerBarStyle.Width(w).Render(fitSingleLine(text, innerW))
}

func (m *Model) renderTodoBar() string {
	if len(m.todos) == 0 {
		return ""
	}
	w := max(16, m.width)
	innerW := max(10, w-2)
	done := 0
	var parts []string
	for _, it := range m.todos {
		mark := "○"
		switch it.Status {
		case "in_progress":
			mark = "◐"
		case "completed":
			mark = "●"
			done++
		}
		parts = append(parts, mark+" "+it.Content)
	}
	line := fmt.Sprintf("Tasks %d/%d  %s", done, len(m.todos), strings.Join(parts, "  "))
	return todoBarStyle.Width(w).Render(fitSingleLine(line, innerW))
}

func (m *Model) renderStatusLine() string {
	if !m.running {
		return ""
	}
	w := max(16, m.width)
	innerW := max(10, w-2)
	elapsed := time.Since(m.runStartedAt).Seconds()
	stepInfo := ""
	if m.currentStep > 0 {
		stepInfo = fmt.Sprintf(" · %d/%d", m.currentStep, m.engine.MaxLoopCount())
	}
	line := fmt.Sprintf("%s %s%s · %.1fs", m.spinner.View(), m.runStatus, stepInfo, elapsed)
	return statusLineStyle.Width(w).Render(fitSingleLine(line, innerW))
}

// setToast shows a transient one-line status in the footer; the next key press
// dismisses it.
func (m *Model) setToast(text string, isErr bool) {
	m.toast = text
	m.toastErr = isErr
}

func (m *Model) renderQueuedBar() string {
	queued := m.engine.QueuedInputs()
	if len(queued) == 0 {
		return ""
	}
	w := max(16, m.width)
	innerW := max(10, w-2)
	preview := strings.ReplaceAll(queued[0], "\r\n", " ")
	preview = strings.ReplaceAll(preview, "\n", " ")
	line := fmt.Sprintf("↳ Queued (%d): %s", len(queued), preview)
	if len(queued) > 1 {
		line += fmt.Sprintf(" (+%d more)", len(queued)-1)
	}
	return queuedBarStyle.Width(w).Render(fitSingleLine(line, innerW))
}

func (m *Model) renderFooter() string {
	w := max(16, m.width)
	innerW := max(10, w-2)
	if m.toast != "" {
		style := okStyle
		if m.toastErr {
			style = errStyle
		}
		return footerStyle.Width(w).Render(fitSingleLine(style.Render(m.toast), innerW))
	}
	var left string
	switch {
	case m.pending != nil && m.pending.feedback:
		left = "Enter submit · Esc back · Ctrl+C cancel"
	case m.pending != nil:
		if w >= 96 {
			left = "y allow once · a allow session · n deny · r feedback · Esc cancel · j/k scroll"
		} else if w >= 72 {
			left = "y once · a sess · n deny · r note · Esc cancel · j/k"
		} else {
			left = "y/a/n/r · Esc cancel · j/k"
		}
	case m.secretPromptOpen:
		left = "Enter save API key · Ctrl+V paste · Esc cancel"
	case m.permPickerOpen:
		left = "↑/↓ select · 1-3 quick pick · Enter apply · Esc close"
	case m.pickerOpen:
		left = "↑/↓ select · Enter resume · Esc close"
	case m.running:
		if w >= 76 {
			left = "Enter queue · Esc/Ctrl+C cancel · Ctrl+O details · PgUp/PgDn scroll"
		} else {
			left = "Enter queue · Esc/Ctrl+C cancel"
		}
	default:
		if w >= 100 {
			left = "Enter send · Shift+Tab mode · Ctrl+P perm · Ctrl+Y copy · Ctrl+O details · / cmd · Ctrl+C quit"
		} else if w >= 68 {
			left = "Enter send · Shift+Tab mode · Ctrl+P perm · / cmd · Ctrl+C quit"
		} else {
			left = "Enter send · / cmd · Ctrl+C quit"
		}
	}
	if m.hasNewOutput && !m.autoFollow {
		badge := newOutputStyle.Render("↓ New (End)")
		badgeW := lipgloss.Width(badge)
		if innerW > badgeW+6 {
			left = fitSingleLine(left, innerW-badgeW-3) + "   " + badge
		} else {
			left = fitSingleLine(badge, innerW)
		}
	} else {
		left = fitSingleLine(left, innerW)
	}
	return footerStyle.Width(w).Render(left)
}

func (m *Model) renderBottomSections() string {
	w := max(16, m.width)
	var sections []string
	if todo := m.renderTodoBar(); todo != "" {
		sections = append(sections, todo)
	}
	if st := m.renderStatusLine(); st != "" {
		sections = append(sections, st)
	}
	if qb := m.renderQueuedBar(); qb != "" {
		sections = append(sections, qb)
	}
	if m.permPickerOpen {
		sections = append(sections, m.renderPermPicker(w))
	} else if m.pickerOpen {
		sections = append(sections, m.renderSessionPicker(w))
	} else if popup := m.renderCompletionPopup(w); popup != "" {
		sections = append(sections, popup)
	}
	if m.secretPromptOpen {
		sections = append(sections, m.renderSecretPromptBox(w))
	} else if m.pending != nil {
		sections = append(sections, m.renderApprovalBox(w))
	} else {
		sections = append(sections, inputBoxStyle.Width(max(14, w-2)).Render(m.input.View()))
	}
	sections = append(sections, m.renderFooter())
	return strings.Join(sections, "\n")
}

func (m *Model) layoutViewport() {
	if !m.ready || m.height <= 0 {
		return
	}
	w := max(16, m.width)
	hdrH := lipgloss.Height(m.renderHeader())
	botH := lipgloss.Height(m.renderBottomSections())
	vpH := max(1, m.height-hdrH-botH)
	m.headerRows = hdrH
	m.viewport.Width = w
	m.viewport.Height = vpH
}

func (m *Model) View() string {
	hdr := m.renderHeader()
	if m.setupWizard != nil {
		w := max(16, m.width)
		h := max(12, m.height)
		footText := m.setupWizard.footerHint()
		if m.toast != "" {
			style := okStyle
			if m.toastErr {
				style = errStyle
			}
			footText = style.Render(m.toast)
		}
		ftr := footerStyle.Width(w).Render(fitSingleLine(footText, max(10, w-2)))
		bodyH := max(1, h-lipgloss.Height(hdr)-lipgloss.Height(ftr))
		return hdr + "\n" + m.setupWizard.view(w, bodyH) + "\n" + ftr
	}
	bot := m.renderBottomSections()
	if !m.ready {
		return hdr + "\n" + bot
	}
	return hdr + "\n" + m.viewport.View() + "\n" + bot
}

// Run starts the interactive Charm TUI until the user quits.
func Run(opts RunOptions) error {
	m := NewModelWithStore(opts.Engine, opts.CWD, opts.Store, opts.Cleanup)
	m.cfg = opts.Config
	m.configPath = opts.ConfigPath
	if opts.Config != nil && opts.Config.Provider.Name != "" {
		m.activeProvider = opts.Config.Provider.Name
	}
	m.reloadMCP = opts.ReloadMCP
	m.reloadSkills = opts.ReloadSkills
	if opts.OpenSetupOnStart {
		m.openSetupWizard(opts.SetupReason, true)
	}
	// Pre-populate terminal size before entering alt screen so the very first frame fills the window.
	if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 0 && h > 0 {
		m.applyWindowSize(w, h)
	}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if opts.Approver != nil {
		opts.Approver.SetSender(func(msg any) { p.Send(msg) })
	}
	if opts.Sink != nil {
		opts.Sink.SetSender(p.Send)
	}
	_, err := p.Run()
	if opts.Cleanup != nil {
		opts.Cleanup()
	}
	return err
}
