package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
)

type noopProvider struct{}

func (noopProvider) Name() string       { return "noop" }
func (noopProvider) ContextWindow() int { return 128000 }
func (noopProvider) Stream(context.Context, llm.ChatRequest, func(llm.StreamChunk) error) (*llm.Message, llm.Usage, error) {
	msg := llm.TextMessage(llm.RoleAssistant, "ok")
	return &msg, llm.Usage{}, nil
}

func TestSlashCommandsAndExit(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	cleaned := false
	m := NewModel(eng, dir, func() { cleaned = true })

	if out := m.handleSlashCommand("/plan"); !out.handled || eng.Mode() != "plan" {
		t.Fatalf("/plan failed: %+v mode=%s", out, eng.Mode())
	}
	if out := m.handleSlashCommand("/build"); !out.handled || eng.Mode() != "build" {
		t.Fatalf("/build failed: %+v mode=%s", out, eng.Mode())
	}
	if out := m.handleSlashCommand("/mode full_auto"); !out.handled || eng.PermissionMode() != permission.ModeFullAuto {
		t.Fatalf("/mode failed: %+v perm=%s", out, eng.PermissionMode())
	}
	if out := m.handleSlashCommand("/model gpt-5"); !out.handled || eng.Model() != "gpt-5" {
		t.Fatalf("/model failed: %+v model=%s", out, eng.Model())
	}
	if out := m.handleSlashCommand("/trace"); !out.handled || !strings.Contains(out.notice, "steps=0") {
		t.Fatalf("/trace failed: %+v", out)
	}
	if out := m.handleSlashCommand("/exit"); !out.handled || !out.quit {
		t.Fatalf("/exit must request quit: %+v", out)
	}

	// Verify typing /exit + Enter triggers tea.Quit and cleanup.
	m.input.SetValue("/exit")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !cleaned {
		t.Fatal("expected cleanup on /exit")
	}
	if cmd == nil {
		t.Fatal("expected tea.Quit cmd on /exit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected tea.QuitMsg, got %T", cmd())
	}
}

func TestTerminalApproverInlineKeysAndDenyWithFeedback(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	msgCh := make(chan any, 2)
	ap := NewTerminalApprover(func(msg any) { msgCh <- msg })

	// 1. 'a' -> allow_session
	resCh := make(chan permission.ApprovalResponse, 1)
	go func() {
		r, _ := ap.Approve(context.Background(), permission.ApprovalRequest{ToolName: "edit_file", Summary: "edit a.go", RiskLevel: "low"})
		resCh <- r
	}()
	m.Update(<-msgCh)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	select {
	case resp := <-resCh:
		if resp.Decision != permission.DecisionAllowSession {
			t.Fatalf("expected allow_session on 'a', got %+v", resp)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for approval response")
	}

	// 2. 'r' -> feedback input -> Enter -> deny with custom reason
	resCh2 := make(chan permission.ApprovalResponse, 1)
	go func() {
		r, _ := ap.Approve(context.Background(), permission.ApprovalRequest{
			ToolName:    "edit_file",
			Summary:     "edit b.go",
			RiskLevel:   "medium",
			DiffPreview: strings.Repeat("+line\n", 20),
		})
		resCh2 <- r
	}()
	m.Update(<-msgCh)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}) // scroll diff down
	if m.pending.diffScroll != 1 {
		t.Fatalf("expected diffScroll=1 after j, got %d", m.pending.diffScroll)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if m.pending == nil || !m.pending.feedback {
		t.Fatal("expected feedback mode after pressing 'r'")
	}
	m.feedbackInput.SetValue("keep the old signature")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	select {
	case resp := <-resCh2:
		if resp.Decision != permission.DecisionDeny || resp.Reason != "keep the old signature" {
			t.Fatalf("expected deny with custom feedback, got %+v", resp)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for feedback deny response")
	}
}

func TestResumeHistoryAndAltEnterNewline(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{
		CWD:      dir,
		Model:    "m1",
		Provider: noopProvider{},
		InitialState: &session.ReplayedState{
			ActiveMessages: []llm.Message{
				llm.TextMessage(llm.RoleUser, "previous question"),
				llm.TextMessage(llm.RoleAssistant, "previous answer"),
			},
		},
	})
	m := NewModel(eng, dir, nil)
	if len(m.entries) != 2 || m.entries[0].content != "previous question" || m.entries[1].content != "previous answer" {
		t.Fatalf("expected resumed history preloaded, got %+v", m.entries)
	}

	m.input.SetValue("line1")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m.input.InsertString("line2")
	if m.running {
		t.Fatal("Alt+Enter must insert newline instead of submitting turn")
	}
	if !strings.Contains(m.input.Value(), "line1\nline2") {
		t.Fatalf("expected newline in textarea, got %q", m.input.Value())
	}
}

func TestMergedToolCardsCacheExpandAndDynamicLayout(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})

	// Merged tool card by ToolCallID
	m.applyAgentEvent(agent.Event{Type: agent.EventToolCall, ToolCallID: "tc1", ToolName: "read_file", Summary: "read a.go"})
	if len(m.entries) != 1 || m.entries[0].toolDone {
		t.Fatalf("expected 1 running tool entry, got %+v", m.entries)
	}
	time.Sleep(5 * time.Millisecond)
	m.applyAgentEvent(agent.Event{Type: agent.EventToolResult, ToolCallID: "tc1", ToolName: "read_file", Output: "package main\n"})
	if len(m.entries) != 1 || !m.entries[0].toolDone || m.entries[0].output != "package main\n" {
		t.Fatalf("expected tool card merged in place, got %+v", m.entries)
	}

	// Collapsed by default omits tool body; Ctrl+O expands it and invalidates cache.
	collapsed := m.renderEntry(&m.entries[0])
	if strings.Contains(collapsed, "package main") {
		t.Fatalf("expected collapsed tool output omitted, got %q", collapsed)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	expanded := m.renderEntry(&m.entries[0])
	if !strings.Contains(expanded, "package main") {
		t.Fatalf("expected expanded tool output visible after Ctrl+O, got %q", expanded)
	}

	// Shift+Tab toggles BUILD <-> PLAN.
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if eng.Mode() != "plan" {
		t.Fatalf("expected Shift+Tab to switch to plan, got %s", eng.Mode())
	}

	// Dynamic layout fits within terminal height even with todos and popup visible.
	m.todos = []session.TodoItem{{ID: "1", Content: "step 1", Status: "in_progress"}}
	m.input.SetValue("/c")
	m.updateCompletion()
	m.layoutViewport()
	if h := lipgloss.Height(m.View()); h > 26 {
		t.Fatalf("view height %d overflowed terminal height 24 significantly", h)
	}
}

func TestCompletionHistoryAndAutoFollow(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "alpha.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})

	// Slash completion
	m.input.SetValue("/mo")
	m.updateCompletion()
	if m.completion.kind != completionSlash || len(m.completion.items) < 2 {
		t.Fatalf("expected slash completion matches for /mo, got %+v", m.completion)
	}
	m.applySelectedCompletion()
	if !strings.HasPrefix(m.input.Value(), "/mode ") {
		t.Fatalf("expected /mode completed, got %q", m.input.Value())
	}

	// @ file completion
	m.input.SetValue("check @alp")
	m.updateCompletion()
	if m.completion.kind != completionFile || len(m.completion.items) != 1 || m.completion.items[0].Insert != "@alpha.go" {
		t.Fatalf("expected @alpha.go completion, got %+v", m.completion)
	}
	m.applySelectedCompletion()
	if strings.TrimSpace(m.input.Value()) != "check @alpha.go" {
		t.Fatalf("expected file token replaced, got %q", m.input.Value())
	}

	// Input history Up/Down
	m.pushHistory("first prompt")
	m.pushHistory("second prompt")
	m.input.Reset()
	if !m.historyPrev() || m.input.Value() != "second prompt" {
		t.Fatalf("expected second prompt, got %q", m.input.Value())
	}
	if !m.historyPrev() || m.input.Value() != "first prompt" {
		t.Fatalf("expected first prompt, got %q", m.input.Value())
	}
	if !m.historyNext() || m.input.Value() != "second prompt" {
		t.Fatalf("expected second prompt on next, got %q", m.input.Value())
	}

	// autoFollow pauses on PgUp and resumes on End
	for i := 0; i < 60; i++ {
		m.entries = append(m.entries, entry{role: "system", content: "line"})
	}
	m.refreshViewport()
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if m.autoFollow {
		t.Fatal("expected autoFollow paused after scrolling up")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if !m.autoFollow || m.hasNewOutput {
		t.Fatal("expected autoFollow resumed on End")
	}
}

func TestAsyncCompactAndSessionsSwitch(t *testing.T) {
	dir := t.TempDir()
	store := session.NewStore(t.TempDir())
	s1, err := store.Create(session.MetaPayload{CWD: dir, Model: "m1", Mode: "build", Title: "Session One"})
	if err != nil {
		t.Fatal(err)
	}
	_ = s1.Append(session.RecordMessage, llm.TextMessage(llm.RoleUser, "hello from s1"))
	_ = s1.Close()

	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModelWithStore(eng, dir, store, nil)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})

	// /compact returns an async tea.Cmd (non-blocking)
	out := m.handleSlashCommand("/compact")
	if !out.handled || out.cmd == nil || !m.running {
		t.Fatalf("expected async /compact cmd and running state, got %+v running=%v", out, m.running)
	}
	m.Update(asyncOpDoneMsg{kind: "compact", output: "short summary"})
	if m.running {
		t.Fatal("expected running cleared after compact completion")
	}

	// /sessions opens picker, Enter switches to s1
	sout := m.handleSlashCommand("/sessions")
	if !sout.handled || sout.cmd == nil {
		t.Fatalf("expected /sessions async load, got %+v", sout)
	}
	m.Update(sout.cmd())
	if !m.pickerOpen || len(m.pickerItems) != 1 {
		t.Fatalf("expected picker open with 1 session, open=%v len=%d", m.pickerOpen, len(m.pickerItems))
	}
	_, switchCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if switchCmd == nil {
		t.Fatal("expected switch session cmd on Enter")
	}
	m.Update(switchCmd())
	if len(m.entries) == 0 || m.entries[0].content != "hello from s1" {
		t.Fatalf("expected s1 history loaded after switch, got %+v", m.entries)
	}
}

func TestThinkingResetClearsBufferedThinking(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})

	m.applyAgentEvent(agent.Event{Type: agent.EventThinkingDelta, Text: "stale"})
	m.applyAgentEvent(agent.Event{Type: agent.EventThinkingDelta, Reset: true, Text: "fresh"})
	if m.streamThink != "fresh" {
		t.Fatalf("expected streamThink reset to 'fresh', got %q", m.streamThink)
	}
}
