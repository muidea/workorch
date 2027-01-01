package tui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tools"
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
	if out := m.handleSlashCommand("/perm full_auto"); !out.handled || eng.PermissionMode() != permission.ModeFullAuto {
		t.Fatalf("/perm failed: %+v perm=%s", out, eng.PermissionMode())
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
	if m.completion.kind != completionSlash || len(m.completion.items) != 1 || !strings.HasPrefix(m.completion.items[0].Label, "/model ") {
		t.Fatalf("expected single /model match for /mo, got %+v", m.completion)
	}
	m.applySelectedCompletion()
	if !strings.HasPrefix(m.input.Value(), "/model ") {
		t.Fatalf("expected /model completed, got %q", m.input.Value())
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
	t.Cleanup(func() { _ = eng.CloseSession() })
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

func assertViewFits(t *testing.T, label, view string, width, height int) {
	t.Helper()
	if !utf8.ValidString(view) {
		t.Fatalf("[%s %dx%d] view contains invalid UTF-8 after truncation", label, width, height)
	}
	lines := strings.Split(view, "\n")
	if len(lines) > height {
		t.Fatalf("[%s %dx%d] view height %d exceeds terminal height %d", label, width, height, len(lines), height)
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > width {
			t.Fatalf("[%s %dx%d] line %d width %d exceeds terminal width %d: %q", label, width, height, i+1, w, width, line)
		}
	}
}

func TestResponsiveLayoutAcrossResolutions(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "deepseek-flash-very-long-model-name", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.gitBranch = "feature/very-long-branch-name-for-width-check"
	m.entries = []entry{
		{role: "user", content: strings.Repeat("这是一个包含中文和English的长消息用于测试自动换行与宽度边界", 4)},
		{role: "assistant", content: "Here is a **very long** markdown response with `a_very_long_identifier_name_that_spans_many_columns_without_spaces` and 中文说明文字。"},
		{role: "tool", toolCallID: "t1", toolName: "shell", summary: strings.Repeat("go test ./internal/tui -v ", 8), toolDone: true, isError: true, output: strings.Repeat("FAIL line output with 中文细节\n", 10)},
	}
	m.streamText = strings.Repeat("流式输出内容测试 streaming token text ", 8)
	m.todos = []session.TodoItem{
		{ID: "1", Content: "完成多分辨率布局自适应设计与验证工作", Status: "in_progress"},
		{ID: "2", Content: "回归所有单测并构建静态二进制", Status: "pending"},
	}

	sizes := [][2]int{
		{50, 16},
		{80, 24},
		{120, 36},
		{200, 60},
		// Dynamic resize sequence
		{140, 40},
		{60, 18},
		{180, 50},
	}

	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		m.pickerOpen = false
		m.pending = nil
		m.input.SetValue("")
		m.updateCompletion()
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		assertViewFits(t, "idle+todos+stream", m.View(), w, h)

		// With slash completion popup open
		m.input.SetValue("/")
		m.updateCompletion()
		m.layoutViewport()
		assertViewFits(t, "completion", m.View(), w, h)
		m.input.SetValue("")
		m.updateCompletion()

		// With session picker open
		m.pickerOpen = true
		m.pickerItems = []session.SessionInfo{
			{SessionID: "12345678-aaaa-bbbb", Title: "这是一个非常长的中文会话标题用于测试宽字符截断", UpdatedAt: time.Now()},
			{SessionID: "87654321-cccc-dddd", Title: "Another long English session title for testing", UpdatedAt: time.Now()},
		}
		m.layoutViewport()
		assertViewFits(t, "picker", m.View(), w, h)
		m.pickerOpen = false

		// With permission picker open
		m.permPickerOpen = true
		m.permPickerIdx = 1
		m.layoutViewport()
		assertViewFits(t, "perm-picker", m.View(), w, h)
		m.permPickerOpen = false

		// With queued follow-up bar visible while running
		m.running = true
		m.runStatus = "Thinking…"
		eng.EnqueueInput("Queued follow-up message with 中文内容 and long words to verify truncation")
		m.layoutViewport()
		assertViewFits(t, "queued-bar", m.View(), w, h)
		eng.ClearQueuedInputs()
		m.running = false

		// With 30-line diff approval box open
		m.pending = &pendingApproval{
			req: permission.ApprovalRequest{
				ToolName:    "edit_file",
				Summary:     "internal/tui/very/long/path/to/file_with_long_name.go",
				RiskLevel:   "high",
				DiffPreview: strings.Repeat("+added very long line with 中文注释 and code tokens here\n", 30),
			},
		}
		m.layoutViewport()
		assertViewFits(t, "approval", m.View(), w, h)
		m.pending.feedback = true
		m.feedbackInput.SetValue(strings.Repeat("不要删旧接口 please keep backward compat ", 3))
		m.feedbackInput.Focus()
		m.layoutViewport()
		assertViewFits(t, "approval+feedback", m.View(), w, h)
		m.feedbackInput.Blur()
		m.feedbackInput.Reset()
		m.pending = nil
	}

	// Verify applyWindowSize initializes first-frame ready state and uses cached glamourStyle.
	fresh := NewModel(eng, dir, nil)
	if fresh.glamourStyle != "dark" && fresh.glamourStyle != "light" {
		t.Fatalf("expected resolved glamourStyle dark|light, got %q", fresh.glamourStyle)
	}
	fresh.applyWindowSize(120, 36)
	if !fresh.ready || fresh.width != 120 || fresh.height != 36 {
		t.Fatalf("expected ready model sized 120x36, got ready=%v %dx%d", fresh.ready, fresh.width, fresh.height)
	}
	assertViewFits(t, "initial-size", fresh.View(), 120, 36)
	start := time.Now()
	for i := 0; i < 10; i++ {
		fresh.Update(tea.WindowSizeMsg{Width: 60 + i*10, Height: 20 + i*2})
	}
	if time.Since(start) > time.Second {
		t.Fatalf("rapid WindowSizeMsg resize took too long: %v", time.Since(start))
	}
}

var sgrRegexp = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// findBackgroundSGR returns the first ANSI SGR sequence that sets a background color
// (40-47, 100-107, or 48;5;/48;2;), properly skipping foreground 38;5;/38;2; payloads.
func findBackgroundSGR(s string) string {
	matches := sgrRegexp.FindAllStringSubmatch(s, -1)
	for _, m := range matches {
		if m[1] == "" {
			continue
		}
		parts := strings.Split(m[1], ";")
		for i := 0; i < len(parts); i++ {
			code, err := strconv.Atoi(parts[i])
			if err != nil {
				continue
			}
			switch {
			case code == 38 || code == 58: // foreground or underline color
				if i+1 < len(parts) && parts[i+1] == "5" {
					i += 2
				} else if i+1 < len(parts) && parts[i+1] == "2" {
					i += 4
				}
			case code == 48, (code >= 40 && code <= 47), (code >= 100 && code <= 107):
				return m[0]
			}
		}
	}
	return ""
}

func TestNoHardcodedBackgroundColors(t *testing.T) {
	// Force lipgloss to emit ANSI colors (0 = termenv.TrueColor, 1 = termenv.ANSI256)
	// without promoting indirect dependency github.com/muesli/termenv in go.mod.
	prevProfile := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(prevProfile) })

	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "deepseek-flash", Provider: noopProvider{}})
	mdSample := "# Heading One\n\nParagraph with `inlineCode`.\n\n```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```\n"

	for _, profile := range []struct {
		name string
		val  int
	}{
		{"TrueColor", 0}, // termenv.TrueColor
		{"ANSI256", 1},   // termenv.ANSI256
	} {
		switch profile.val {
		case 0:
			lipgloss.SetColorProfile(0)
		case 1:
			lipgloss.SetColorProfile(1)
		}

		for _, styleMode := range []string{"light", "dark"} {
			m := NewModel(eng, dir, nil)
			m.glamourStyle = styleMode
			m.renderer = nil
			m.renderWidth = 0
			m.applyWindowSize(120, 36)

			// Verify standalone glamour rendering emits no background colors.
			var gr *glamour.TermRenderer
			var err error
			if profile.val == 0 {
				gr, err = glamour.NewTermRenderer(glamour.WithStyles(buildGlamourStyle(styleMode)), glamour.WithColorProfile(0), glamour.WithWordWrap(80))
			} else {
				gr, err = glamour.NewTermRenderer(glamour.WithStyles(buildGlamourStyle(styleMode)), glamour.WithColorProfile(1), glamour.WithWordWrap(80))
			}
			if err != nil {
				t.Fatalf("glamour(%s/%s): %v", profile.name, styleMode, err)
			}
			mdOut, err := gr.Render(mdSample)
			if err != nil {
				t.Fatalf("glamour.Render(%s/%s): %v", profile.name, styleMode, err)
			}
			if !strings.Contains(mdOut, "\x1b[") {
				t.Fatalf("expected colored ANSI output for glamour(%s/%s)", profile.name, styleMode)
			}
			if bg := findBackgroundSGR(mdOut); bg != "" {
				t.Fatalf("glamour(%s/%s) emitted background SGR %q in markdown output", profile.name, styleMode, bg)
			}

			// Verify full TUI states (idle + markdown entry + completion popup + picker + approval + feedback).
			m.renderer = gr
			m.renderWidth = 80
			m.entries = []entry{
				{role: "user", content: "hello user"},
				{role: "assistant", content: mdSample},
			}
			m.streamText = "streaming reply"
			m.layoutViewport()

			checkView := func(label string) {
				v := m.View()
				if !strings.Contains(v, "\x1b[") {
					t.Fatalf("%s(%s/%s): expected colored ANSI output", label, profile.name, styleMode)
				}
				if bg := findBackgroundSGR(v); bg != "" {
					t.Fatalf("%s(%s/%s) emitted background SGR %q", label, profile.name, styleMode, bg)
				}
			}

			checkView("idle+md+stream")

			m.input.SetValue("/")
			m.updateCompletion()
			m.layoutViewport()
			checkView("completion")
			m.input.SetValue("")
			m.updateCompletion()

			m.pickerOpen = true
			m.pickerItems = []session.SessionInfo{
				{SessionID: "12345678-aaaa-bbbb", Title: "Session One", UpdatedAt: time.Now()},
				{SessionID: "87654321-cccc-dddd", Title: "Session Two", UpdatedAt: time.Now()},
			}
			m.layoutViewport()
			checkView("picker")
			m.pickerOpen = false

			m.permPickerOpen = true
			m.permPickerIdx = 1
			m.layoutViewport()
			checkView("perm-picker")
			m.permPickerOpen = false

			m.running = true
			m.runStatus = "Thinking…"
			eng.EnqueueInput("queued follow-up")
			m.layoutViewport()
			checkView("queued-bar")
			eng.ClearQueuedInputs()
			m.running = false

			m.pending = &pendingApproval{
				req: permission.ApprovalRequest{
					ToolName:    "edit_file",
					Summary:     "a.go",
					RiskLevel:   "low",
					DiffPreview: "-old\n+new\n",
				},
			}
			m.layoutViewport()
			checkView("approval")

			m.pending.feedback = true
			m.feedbackInput.SetValue("keep compat")
			m.feedbackInput.Focus()
			m.layoutViewport()
			checkView("approval+feedback")
			m.feedbackInput.Blur()
			m.pending = nil
		}
	}
}

func TestPermissionPickerAndSlashCompletion(t *testing.T) {
	dir := t.TempDir()
	gate := permission.NewGate(permission.ModeAsk, permission.AutoApprover{})
	eng := agent.NewEngine(agent.Options{
		CWD:      dir,
		Model:    "deepseek-flash",
		Provider: noopProvider{},
		Gate:     gate,
	})
	m := NewModel(eng, dir, nil)
	m.applyWindowSize(120, 36)

	// 1. Ctrl+P opens picker pre-selected on current mode (ask = 1).
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	if !m.permPickerOpen || m.permPickerIdx != 1 {
		t.Fatalf("expected perm picker open at idx 1 (ask), open=%v idx=%d", m.permPickerOpen, m.permPickerIdx)
	}
	// Down -> full_auto (idx 2), Enter applies and updates header badge.
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.permPickerOpen || eng.PermissionMode() != permission.ModeFullAuto {
		t.Fatalf("expected full_auto after Down+Enter, open=%v mode=%s", m.permPickerOpen, eng.PermissionMode())
	}
	if !strings.Contains(m.renderHeader(), "[AUTO]") {
		t.Fatalf("expected [AUTO] badge in header, got %q", m.renderHeader())
	}

	// 2. Quick keys 1/2/3 switch modes directly; Esc closes.
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	if m.permPickerOpen || eng.PermissionMode() != permission.ModeReadOnly {
		t.Fatalf("expected read_only via key 1, open=%v mode=%s", m.permPickerOpen, eng.PermissionMode())
	}
	if !strings.Contains(m.renderHeader(), "[RO]") {
		t.Fatalf("expected [RO] badge in header, got %q", m.renderHeader())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.permPickerOpen {
		t.Fatalf("expected Esc to close perm picker")
	}

	// 3. Narrow header still displays active permission badge.
	m.applyWindowSize(50, 16)
	if !strings.Contains(m.renderHeader(), "[RO]") {
		t.Fatalf("expected [RO] badge visible on narrow 50-col header, got %q", m.renderHeader())
	}
	m.applyWindowSize(120, 36)

	// 4. Bare /perm opens the picker; the removed aliases are rejected.
	if out := m.handleSlashCommand("/perm"); !out.handled || !m.permPickerOpen {
		t.Fatalf("expected bare /perm to open picker, out=%+v open=%v", out, m.permPickerOpen)
	}
	m.permPickerOpen = false
	for _, alias := range []string{"/mode", "/permissions", "/mode full_auto", "/permissions full_auto"} {
		out := m.handleSlashCommand(alias)
		if !out.handled || !strings.Contains(out.notice, "Unknown command") {
			t.Fatalf("expected %q to be an unknown command, got %+v", alias, out)
		}
		if m.permPickerOpen {
			t.Fatalf("expected %q not to open the permission picker", alias)
		}
	}

	// 5. Session grant inspection and /perm reset.
	gate.SetMode(permission.ModeAsk)
	gate.SetApprover(allowSessionApprover{})
	_, _ = gate.CheckAndApprove(context.Background(), permission.ApprovalRequest{ToolName: "shell"}, false, false, dir)
	m.openPermPicker()
	if len(m.permPickerOptions()) != 4 {
		t.Fatalf("expected 4 picker options including reset when grants exist, got %d", len(m.permPickerOptions()))
	}
	m.permPickerOpen = false
	if out := m.handleSlashCommand("/perm reset"); !out.handled {
		t.Fatalf("expected /perm reset handled, got %+v", out)
	}
	if tools, dirs := eng.SessionGrants(); len(tools) != 0 || len(dirs) != 0 {
		t.Fatalf("expected grants cleared after /perm reset, got tools=%v dirs=%v", tools, dirs)
	}

	// 6. /perm argument completion executes immediately on Enter.
	m.input.SetValue("/perm fu")
	m.updateCompletion()
	if m.completion.kind != completionPermArg || len(m.completion.items) != 1 || m.completion.items[0].Label != "full_auto" {
		t.Fatalf("unexpected /perm arg completion: %+v", m.completion)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if eng.PermissionMode() != permission.ModeFullAuto {
		t.Fatalf("expected Enter on /perm arg completion to set full_auto, got %s", eng.PermissionMode())
	}

	m.input.SetValue("/perm r")
	m.updateCompletion()
	if m.completion.kind != completionPermArg || len(m.completion.items) != 2 {
		t.Fatalf("expected 2 matches (read_only, reset) for /perm r, got %+v", m.completion)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if eng.PermissionMode() != permission.ModeReadOnly {
		t.Fatalf("expected Enter on /perm r completion to set read_only, got %s", eng.PermissionMode())
	}
}

type allowSessionApprover struct{}

func (allowSessionApprover) Approve(context.Context, permission.ApprovalRequest) (permission.ApprovalResponse, error) {
	return permission.ApprovalResponse{Decision: permission.DecisionAllowSession}, nil
}

func TestPlainTranscriptStripsANSIAndPadding(t *testing.T) {
	rendered := "\x1b[1;32mgreen text\x1b[0m   \n\n  indented  \n\x1b[38;5;63mcolored\x1b[0m\n\n"
	got := plainTranscript(rendered)
	want := "green text\n\n  indented\ncolored"
	if got != want {
		t.Fatalf("plainTranscript mismatch:\n got=%q\nwant=%q", got, want)
	}
}

func TestCopyToClipboardOSC52Fallback(t *testing.T) {
	origCmds, origOut := clipboardWriteCommands, clipboardOutput
	clipboardWriteCommands = nil
	var buf strings.Builder
	clipboardOutput = &buf
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-256color")
	t.Cleanup(func() {
		clipboardWriteCommands, clipboardOutput = origCmds, origOut
	})

	if _, err := copyToClipboard(""); err == nil {
		t.Fatal("expected error copying empty text")
	}
	n, err := copyToClipboard("hello")
	if err != nil || n != 5 {
		t.Fatalf("copyToClipboard failed: n=%d err=%v", n, err)
	}
	if want := "\x1b]52;c;aGVsbG8=\a"; buf.String() != want {
		t.Fatalf("unexpected OSC 52 sequence: %q", buf.String())
	}

	// Oversized selections must fail loudly instead of being silently dropped.
	buf.Reset()
	if _, err := copyToClipboard(strings.Repeat("x", osc52MaxBytes+1)); err == nil {
		t.Fatal("expected size error for oversized OSC 52 payload")
	}

	// Rune count for multibyte CJK text must reflect characters, not bytes.
	buf.Reset()
	n, err = copyToClipboard("你好世界")
	if err != nil || n != 4 {
		t.Fatalf("expected 4 runes for CJK copy, got n=%d err=%v", n, err)
	}

	// TMUX and screen passthrough wrapping.
	buf.Reset()
	t.Setenv("TMUX", "/tmp/tmux-1000/default,123,0")
	if err := writeOSC52("hi"); err != nil {
		t.Fatalf("tmux writeOSC52 failed: %v", err)
	}
	if got := buf.String(); !strings.HasPrefix(got, "\x1bPtmux;\x1b\x1b]52;c;") || !strings.HasSuffix(got, "\x1b\\") {
		t.Fatalf("unexpected tmux OSC 52 framing: %q", got)
	}

	buf.Reset()
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "screen-256color")
	if err := writeOSC52("hi"); err != nil {
		t.Fatalf("screen writeOSC52 failed: %v", err)
	}
	if got := buf.String(); !strings.HasPrefix(got, "\x1bP\x1b]52;c;") || !strings.HasSuffix(got, "\x1b\\") {
		t.Fatalf("unexpected screen OSC 52 framing: %q", got)
	}
}

func TestTUICtrlYCopyViewAndCtrlVPaste(t *testing.T) {
	origWrite, origRead := writeClipboardText, readClipboardText
	var copied string
	writeClipboardText = func(text string) (int, error) {
		copied = text
		return len(text), nil
	}
	readClipboardText = func() (string, error) { return "pasted line 1\npasted line 2\n", nil }
	t.Cleanup(func() { writeClipboardText, readClipboardText = origWrite, origRead })

	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.entries = []entry{
		{role: "user", content: "run the tests"},
		{role: "assistant", content: "**done** — all tests pass."},
	}
	m.refreshViewport()

	// Ctrl+Y copies the visible view without ANSI styling.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	if cmd == nil {
		t.Fatal("expected copy cmd on Ctrl+Y")
	}
	m.Update(cmd())
	if !strings.Contains(copied, "all tests pass.") {
		t.Fatalf("expected rendered transcript in clipboard, got %q", copied)
	}
	if strings.Contains(copied, "\x1b[") {
		t.Fatalf("clipboard text must not contain ANSI escapes: %q", copied)
	}
	if !strings.Contains(m.toast, "Copied view") {
		t.Fatalf("expected copy toast, got %q", m.toast)
	}
	if footer := m.renderFooter(); !strings.Contains(footer, "Copied view") {
		t.Fatalf("expected toast rendered in footer, got %q", footer)
	}
	// Any key press dismisses the toast.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	if m.toast != "" {
		t.Fatalf("expected toast cleared on next key press, got %q", m.toast)
	}

	// Ctrl+V pastes clipboard contents into the input (trailing newline trimmed).
	m.input.Reset()
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	if cmd == nil {
		t.Fatal("expected paste cmd on Ctrl+V")
	}
	m.Update(cmd())
	if got := m.input.Value(); got != "pasted line 1\npasted line 2" {
		t.Fatalf("unexpected pasted input: %q", got)
	}
	if !strings.Contains(m.toast, "Pasted") {
		t.Fatalf("expected paste toast, got %q", m.toast)
	}
}

func TestTUICopyApprovalDetailsAndFeedbackPaste(t *testing.T) {
	origWrite := writeClipboardText
	var copied []string
	writeClipboardText = func(text string) (int, error) {
		copied = append(copied, text)
		return len(text), nil
	}
	t.Cleanup(func() { writeClipboardText = origWrite })

	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// Ctrl+Y inside the approval overlay copies the full diff, not the viewport.
	m.pending = &pendingApproval{req: permission.ApprovalRequest{
		ToolName:    "edit_file",
		Summary:     "internal/tui/model.go",
		RiskLevel:   "high",
		DiffPreview: "@@ -1 +1 @@\n-old\n+new\n",
	}}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	if cmd == nil {
		t.Fatal("expected copy cmd for pending approval")
	}
	m.Update(cmd())
	if len(copied) != 1 || !strings.Contains(copied[0], "+new") || !strings.Contains(copied[0], "edit_file") {
		t.Fatalf("expected approval diff copied, got %+v", copied)
	}
	m.pending = nil

	// Ctrl+V inside approval feedback pastes single-line CRLF-normalized text into feedbackInput.
	origRead := readClipboardText
	readClipboardText = func() (string, error) { return "line1\r\n你好\r\n", nil }
	t.Cleanup(func() { readClipboardText = origRead })
	m.pending = &pendingApproval{
		feedback: true,
		req:      permission.ApprovalRequest{ToolName: "edit_file", Summary: "a.go"},
	}
	m.feedbackInput.Reset()
	m.feedbackInput.Focus()
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	if cmd == nil {
		t.Fatal("expected paste cmd on Ctrl+V in feedback mode")
	}
	m.Update(cmd())
	if got := m.feedbackInput.Value(); got != "line1 你好" {
		t.Fatalf("unexpected feedback pasted value: %q", got)
	}
	if !strings.Contains(m.toast, "8 chars") {
		t.Fatalf("expected rune count toast '8 chars', got %q", m.toast)
	}
	m.feedbackInput.Blur()
	m.pending = nil

	// /copy has been removed: it must be reported as an unknown command.
	for _, input := range []string{"/copy", "/copy view", "/copy all"} {
		out := m.handleSlashCommand(input)
		if !out.handled || out.cmd != nil || !strings.Contains(out.notice, "Unknown command") {
			t.Fatalf("expected %q to be rejected as unknown, got %+v", input, out)
		}
	}
}

// plainLineIndex returns the index of the first plain transcript line containing needle.
func plainLineIndex(t *testing.T, m *Model, needle string) int {
	t.Helper()
	for i, ln := range m.plainLines {
		if strings.Contains(ln, needle) {
			return i
		}
	}
	t.Fatalf("no plain transcript line contains %q: %+v", needle, m.plainLines)
	return -1
}

// screenRowForLine scrolls line index i to the top of the viewport and returns
// its screen row.
func screenRowForLine(m *Model, i int) int {
	m.viewport.SetYOffset(i)
	return m.headerRows + (i - m.viewport.YOffset)
}

func TestTUIMouseDragSelectionCopiesToClipboard(t *testing.T) {
	origWrite := writeClipboardText
	var copied []string
	writeClipboardText = func(text string) (int, error) {
		copied = append(copied, text)
		return len(text), nil
	}
	t.Cleanup(func() { writeClipboardText = origWrite })

	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.entries = []entry{
		{role: "user", content: "first line alpha"},
		{role: "assistant", content: "second line beta"},
	}
	m.autoFollow = false
	m.refreshViewport()

	line := plainLineIndex(t, m, "first line alpha")
	row := screenRowForLine(m, line)

	// Press on that transcript row, drag five cells right, release.
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 0, Y: row})
	if !m.sel.active || !m.selDragging {
		t.Fatalf("expected drag selection to start, sel=%+v dragging=%v", m.sel, m.selDragging)
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: 5, Y: row})
	// While dragging, the live selection already resolves to the dragged cells
	// and the viewport content is re-rendered with the highlight applied.
	_, liveMid, _ := splitByCells(m.plainLines[line], 0, 5)
	liveWant := strings.TrimRight(liveMid, " \t")
	if got := m.selectionText(); got != liveWant {
		t.Fatalf("live selection mismatch: got %q want %q", got, liveWant)
	}
	if m.contentWithSelection() == m.renderedContent {
		t.Fatal("expected highlighted content to differ from the plain rendering")
	}
	_, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: 5, Y: row})
	if cmd == nil {
		t.Fatal("expected copy cmd on mouse release")
	}
	m.Update(cmd())

	want := liveWant
	if len(copied) != 1 || copied[0] != want {
		t.Fatalf("expected %q copied, got %+v", want, copied)
	}
	if !strings.Contains(m.toast, "Copied selection") {
		t.Fatalf("expected selection toast, got %q", m.toast)
	}
	if m.selDragging {
		t.Fatal("drag should end on release")
	}

	// A plain click (no drag) clears the selection and copies nothing.
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 0, Y: row})
	_, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: 0, Y: row})
	if cmd != nil {
		t.Fatal("expected no copy for an empty selection")
	}
	if len(copied) != 1 {
		t.Fatalf("expected no extra clipboard writes, got %+v", copied)
	}

	// Shift+drag stays out of the way so the terminal's native selection works.
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 0, Y: row, Shift: true})
	if m.sel.active {
		t.Fatal("shift+drag must not start an in-app selection")
	}

	// Clicking outside the transcript (footer/input area) drops any selection.
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 1, Y: row})
	if !m.sel.active {
		t.Fatal("expected selection after press inside transcript")
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 1, Y: m.height - 1})
	if m.sel.active {
		t.Fatal("expected selection cleared on click outside transcript")
	}
}

func TestTUIMouseSelectionAcrossLinesAndWheelScroll(t *testing.T) {
	origWrite := writeClipboardText
	var copied string
	writeClipboardText = func(text string) (int, error) {
		copied = text
		return len(text), nil
	}
	t.Cleanup(func() { writeClipboardText = origWrite })

	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m.entries = []entry{{role: "assistant", content: strings.Repeat("wrapped paragraph text with several words ", 12)}}
	m.autoFollow = false
	m.refreshViewport()

	// Pick two consecutive non-empty transcript lines and select from the first
	// line's start to cell 8 of the next one.
	line := -1
	for i := 1; i < len(m.plainLines)-1; i++ {
		if strings.TrimSpace(m.plainLines[i]) != "" && strings.TrimSpace(m.plainLines[i+1]) != "" {
			line = i
			break
		}
	}
	if line < 0 {
		t.Fatalf("need two consecutive non-empty lines, got %+v", m.plainLines)
	}
	row := screenRowForLine(m, line)
	if row < m.headerRows || row+1 >= m.headerRows+m.viewport.Height {
		t.Fatalf("row %d for line %d is outside the viewport", row, line)
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 0, Y: row})
	m.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: 8, Y: row + 1})
	_, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: 8, Y: row + 1})
	if cmd == nil {
		t.Fatal("expected copy cmd for multi-line selection")
	}
	m.Update(cmd())

	_, wantSecond, _ := splitByCells(m.plainLines[line+1], 0, 8)
	want := strings.TrimRight(m.plainLines[line], " \t") + "\n" + strings.TrimRight(wantSecond, " \t")
	if copied != want {
		t.Fatalf("multi-line selection mismatch:\n got=%q\nwant=%q", copied, want)
	}

	// Wheel scrolling keeps working and leaves the selection intact.
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: 4, Y: row, Type: tea.MouseWheelUp})
	if !m.sel.active {
		t.Fatal("wheel scrolling must not clear the selection")
	}
}

func TestTUIRightClickPaste(t *testing.T) {
	origRead := readClipboardText
	var reads int
	readClipboardText = func() (string, error) {
		reads++
		return "right click body\n", nil
	}
	t.Cleanup(func() { readClipboardText = origRead })

	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	m.entries = []entry{{role: "assistant", content: "hello transcript"}}
	m.refreshViewport()

	// Right-button press reads the clipboard and inserts into the input.
	_, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 3, Y: m.headerRows})
	if cmd == nil {
		t.Fatal("expected paste cmd on right click")
	}
	m.Update(cmd())
	if got := m.input.Value(); got != "right click body" {
		t.Fatalf("unexpected pasted input: %q", got)
	}
	if reads != 1 {
		t.Fatalf("expected one clipboard read, got %d", reads)
	}
	if !strings.Contains(m.toast, "Pasted") {
		t.Fatalf("expected paste toast, got %q", m.toast)
	}

	// The matching release must not paste a second time.
	_, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonRight, X: 3, Y: m.headerRows})
	if cmd != nil {
		t.Fatal("expected right-button release to be swallowed")
	}
	if reads != 1 {
		t.Fatalf("expected no extra clipboard read on release, got %d", reads)
	}
	if got := m.input.Value(); got != "right click body" {
		t.Fatalf("release must not modify the input, got %q", got)
	}

	// A right click in the footer/input area pastes too.
	m.input.Reset()
	_, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: m.height - 1})
	if cmd == nil {
		t.Fatal("expected paste cmd for right click outside transcript")
	}
	m.Update(cmd())
	if got := m.input.Value(); got != "right click body" {
		t.Fatalf("expected footer right-click to paste, got %q", got)
	}

	// Right click with Shift/Alt is left to the terminal itself.
	if _, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: m.headerRows, Shift: true}); cmd != nil {
		t.Fatal("expected shift+right-click to be ignored")
	}

	// Right click also pastes into the approval feedback field on one line.
	m.input.Reset()
	m.pending = &pendingApproval{
		feedback: true,
		req:      permission.ApprovalRequest{ToolName: "edit_file", Summary: "a.go"},
	}
	m.feedbackInput.Reset()
	m.feedbackInput.Focus()
	_, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: m.headerRows})
	if cmd == nil {
		t.Fatal("expected paste cmd for right click in feedback mode")
	}
	m.Update(cmd())
	if got := m.feedbackInput.Value(); got != "right click body" {
		t.Fatalf("unexpected feedback pasted value: %q", got)
	}
	m.feedbackInput.Blur()
	m.pending = nil
}

func TestSelectionPreservesUnselectedStylesAndLifecycle(t *testing.T) {
	// 1. contentWithSelection keeps ANSI styling on unselected lines.
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	styled := "\x1b[32mgreen header\x1b[0m\nplain second line\n\x1b[34mblue footer\x1b[0m"
	m.setTranscriptContent(styled)
	m.sel = selection{active: true, anchor: selPoint{line: 1, col: 0}, cursor: selPoint{line: 1, col: 5}}
	outLines := strings.Split(m.contentWithSelection(), "\n")
	if len(outLines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(outLines))
	}
	if outLines[0] != "\x1b[32mgreen header\x1b[0m" {
		t.Fatalf("expected unselected line 0 styling preserved, got %q", outLines[0])
	}
	if outLines[2] != "\x1b[34mblue footer\x1b[0m" {
		t.Fatalf("expected unselected line 2 styling preserved, got %q", outLines[2])
	}
	if !strings.Contains(outLines[1], "plain") {
		t.Fatalf("expected selected line 1 content preserved, got %q", outLines[1])
	}

	// 2. Combining marks stay attached to their base rune in splitByCells.
	pre, mid, suf := splitByCells("e\u0301x", 0, 1)
	if pre != "" || mid != "e\u0301" || suf != "x" {
		t.Fatalf("expected combining mark kept with base rune, got pre=%q mid=%q suf=%q", pre, mid, suf)
	}

	// 3. Esc, Ctrl+O, width resize, and approvalPromptMsg clear selection / drag state.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.sel.active {
		t.Fatal("expected Esc to clear selection")
	}

	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 0, col: 3}}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if m.sel.active {
		t.Fatal("expected Ctrl+O to clear selection")
	}

	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 0, col: 3}}
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 24})
	if m.sel.active {
		t.Fatal("expected width resize to clear selection")
	}

	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 0, col: 3}}
	m.selDragging = true
	m.Update(approvalPromptMsg{pending: pendingApproval{req: permission.ApprovalRequest{ToolName: "shell", Summary: "ls"}}})
	if m.sel.active || m.selDragging {
		t.Fatal("expected approvalPromptMsg to clear active selection and drag state")
	}
	m.pending = nil

	// 4. Right-click paste and async clipboardPastedMsg are blocked behind open pickers.
	origRead := readClipboardText
	readClipboardText = func() (string, error) { return "should not paste", nil }
	t.Cleanup(func() { readClipboardText = origRead })
	m.input.Reset()
	m.pickerOpen = true
	if _, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: m.headerRows}); cmd != nil {
		t.Fatal("expected right-click ignored while session picker is open")
	}
	m.Update(clipboardPastedMsg{text: "late paste"})
	if m.input.Value() != "" {
		t.Fatalf("expected input unchanged while session picker open, got %q", m.input.Value())
	}
	m.pickerOpen = false

	m.permPickerOpen = true
	if _, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: m.headerRows}); cmd != nil {
		t.Fatal("expected right-click ignored while permission picker is open")
	}
	m.Update(clipboardPastedMsg{text: "late paste"})
	if m.input.Value() != "" {
		t.Fatalf("expected input unchanged while permission picker open, got %q", m.input.Value())
	}
	m.permPickerOpen = false
}

func TestTUIQueuedInputWhileRunning(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// 1. Submitting while running queues follow-ups without error and renders queued bar.
	_, cancel := context.WithCancel(context.Background())
	m.startRunning(cancel, "Thinking…")
	m.input.SetValue("first follow-up")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.input.SetValue("second follow-up")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.input.Value() != "" {
		t.Fatalf("expected input cleared after queueing, got %q", m.input.Value())
	}
	if q := eng.QueuedInputs(); len(q) != 2 || q[0] != "first follow-up" || q[1] != "second follow-up" {
		t.Fatalf("unexpected queued inputs: %v", q)
	}
	if v := m.View(); !strings.Contains(v, "Queued (2)") {
		t.Fatalf("expected Queued (2) bar in view, got:\n%s", v)
	}

	// 2. Mid-turn EventTurnStart flushes streamText, clears stale queue toast, and appends user entry.
	m.streamText = "partial reply"
	m.applyAgentEvent(agent.Event{Type: agent.EventTurnStart, Step: 1, Text: "first follow-up"})
	if m.toast != "" {
		t.Fatalf("expected stale queued toast cleared on mid-turn inject, got %q", m.toast)
	}
	if m.streamText != "" || len(m.entries) < 2 || m.entries[len(m.entries)-1].role != "user" || m.entries[len(m.entries)-1].content != "first follow-up" {
		t.Fatalf("expected flushed stream and appended user entry, stream=%q entries=%+v", m.streamText, m.entries)
	}

	// 3. turnDoneMsg with paused_max_loop and remaining queued input auto-starts next turn without misleading pause notice.
	eng.DrainQueuedInputs()
	eng.EnqueueInput("after turn")
	entriesBefore := len(m.entries)
	_, cmd := m.Update(turnDoneMsg{res: agent.RunTurnResult{StopReason: "paused_max_loop"}})
	if !m.running || cmd == nil || len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected next turn started from queue on turnDoneMsg, running=%v cmd=%v q=%v", m.running, cmd != nil, eng.QueuedInputs())
	}
	for _, e := range m.entries[entriesBefore:] {
		if strings.Contains(e.content, "Reached max loop steps") {
			t.Fatalf("did not expect soft-pause notice when auto-resuming queued input, got %+v", m.entries[entriesBefore:])
		}
	}
	if last := m.entries[len(m.entries)-1]; last.role != "user" || last.content != "after turn" {
		t.Fatalf("expected queued message appended as user entry, got %+v", last)
	}

	// 4. asyncOpDoneMsg (compact) success auto-starts queued turn; failure clears queue and restores to input.
	eng.EnqueueInput("after compact")
	_, cmd = m.Update(asyncOpDoneMsg{kind: "compact", output: "summary"})
	if !m.running || cmd == nil || len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected queued turn started after compact, running=%v cmd=%v q=%v", m.running, cmd != nil, eng.QueuedInputs())
	}
	m.input.Reset()
	eng.EnqueueInput("restore on compact error")
	m.Update(asyncOpDoneMsg{kind: "compact", err: context.DeadlineExceeded})
	if len(eng.QueuedInputs()) != 0 || m.input.Value() != "restore on compact error" {
		t.Fatalf("expected failed compact to clear queue and restore input, q=%v input=%q", eng.QueuedInputs(), m.input.Value())
	}

	// 5. Ctrl+C in approval overlay and global Ctrl+C both clear queued inputs.
	m.pending = &pendingApproval{req: permission.ApprovalRequest{ToolName: "shell", Summary: "ls"}}
	eng.EnqueueInput("cleared from approval")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected approval Ctrl+C to clear queued inputs, got %v", eng.QueuedInputs())
	}

	_, cancel = context.WithCancel(context.Background())
	m.startRunning(cancel, "Thinking…")
	eng.EnqueueInput("should be cleared")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected Ctrl+C to clear queued inputs, got %v", eng.QueuedInputs())
	}
	if last := m.entries[len(m.entries)-1]; !strings.Contains(last.content, "cleared 1 queued") {
		t.Fatalf("expected cancel notice to mention cleared queue, got %q", last.content)
	}
}

func TestClipboardCommandAvailableGuards(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	if clipboardCommandAvailable([]string{"wl-copy"}) || clipboardCommandAvailable([]string{"wl-paste"}) {
		t.Fatal("wl-* must require WAYLAND_DISPLAY")
	}
	if clipboardCommandAvailable([]string{"xclip"}) || clipboardCommandAvailable([]string{"xsel"}) {
		t.Fatal("xclip/xsel must require DISPLAY")
	}
	if clipboardCommandAvailable([]string{"/usr/bin/python3"}) || clipboardCommandAvailable([]string{"python3"}) {
		t.Fatal("python3 GTK3 fallback must require DISPLAY or WAYLAND_DISPLAY")
	}
	if !clipboardCommandAvailable([]string{"pbcopy"}) || !clipboardCommandAvailable([]string{"pbpaste"}) {
		t.Fatal("pbcopy/pbpaste should not depend on X11/Wayland env vars")
	}

	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if !clipboardCommandAvailable([]string{"wl-paste"}) || !clipboardCommandAvailable([]string{"/usr/bin/python3"}) || !clipboardCommandAvailable([]string{"python3"}) {
		t.Fatal("WAYLAND_DISPLAY should enable wl-paste and python3 GTK3 fallback")
	}

	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":0")
	if !clipboardCommandAvailable([]string{"xclip"}) || !clipboardCommandAvailable([]string{"/usr/bin/python3"}) || !clipboardCommandAvailable([]string{"python3"}) {
		t.Fatal("DISPLAY should enable xclip and python3 GTK3 fallback")
	}

	origReadCmds := clipboardReadCommands
	clipboardReadCommands = nil
	t.Cleanup(func() { clipboardReadCommands = origReadCmds })
	if _, err := readClipboard(); err == nil || !strings.Contains(err.Error(), "no clipboard tool found") {
		t.Fatalf("expected clear missing-tool error when no backend is available, got %v", err)
	}
}

func TestTUINewStatusAndLocalShell(t *testing.T) {
	dir := t.TempDir()
	store := session.NewStore(t.TempDir())
	s1, err := store.Create(session.MetaPayload{CWD: dir, Model: "m1", Provider: "noop", Mode: "build"})
	if err != nil {
		t.Fatal(err)
	}
	eng := agent.NewEngine(agent.Options{
		CWD:      dir,
		Model:    "m1",
		Provider: noopProvider{},
		Session:  s1,
	})
	t.Cleanup(func() { _ = eng.CloseSession() })
	m := NewModelWithStore(eng, dir, store, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.entries = []entry{{role: "user", content: "old message"}}
	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 0, col: 3}}

	// 1. /status displays session ID, model, mode, permission, rules/skills/tools.
	stOut := m.handleSlashCommand("/status")
	if !stOut.handled {
		t.Fatal("expected /status handled")
	}
	for _, want := range []string{s1.ID, "m1", "BUILD", "ask", "Rules:", "Skills:", "Tools:"} {
		if !strings.Contains(stOut.notice, want) {
			t.Fatalf("expected /status notice to contain %q, got:\n%s", want, stOut.notice)
		}
	}

	// 2. /new switches to a fresh lazy session without creating an empty file on disk.
	newOut := m.handleSlashCommand("/new")
	if !newOut.handled || newOut.cmd == nil {
		t.Fatalf("expected /new async cmd, got %+v", newOut)
	}
	m.Update(newOut.cmd())
	s2ID := eng.SessionID()
	if s2ID == "" || s2ID == s1.ID {
		t.Fatalf("expected new distinct session ID, old=%q new=%q", s1.ID, s2ID)
	}
	if eng.SessionPersisted() {
		t.Fatal("expected new session to remain unpersisted until first message")
	}
	if m.sel.active {
		t.Fatal("expected selection cleared on /new")
	}
	list, err := store.List(dir)
	if err != nil || len(list) != 1 {
		t.Fatalf("expected only original session on disk before first message, got len=%d err=%v", len(list), err)
	}
	if last := m.entries[len(m.entries)-1]; !strings.Contains(last.content, "Started new session") {
		t.Fatalf("expected 'Started new session' notice, got %q", last.content)
	}
	if stNew := m.handleSlashCommand("/status"); !strings.Contains(stNew.notice, "unsaved") {
		t.Fatalf("expected /status to mark lazy session unsaved, got:\n%s", stNew.notice)
	}

	// 3. ! alone prints usage.
	m.input.SetValue("!")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if last := m.entries[len(m.entries)-1]; !strings.Contains(last.content, "Usage: !<shell command>") {
		t.Fatalf("expected ! usage notice, got %q", last.content)
	}

	// 4. ! echo local-ok executes locally without calling LLM, polluting eng.Messages(), or persisting session.
	m.input.SetValue("! echo local-ok")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !m.running {
		t.Fatalf("expected local shell command started, cmd=%v running=%v", cmd != nil, m.running)
	}
	// Run the inner command directly without waiting on spinner tick.
	msg := execBatchMsg(cmd, func(mm tea.Msg) bool {
		_, ok := mm.(asyncOpDoneMsg)
		return ok
	})
	if msg == nil {
		t.Fatal("expected asyncOpDoneMsg from local shell command")
	}
	m.Update(msg)
	if m.running {
		t.Fatal("expected m.running=false after local shell completes")
	}
	if len(eng.Messages()) != 0 {
		t.Fatalf("local !<cmd> must not pollute LLM messages, got %+v", eng.Messages())
	}
	if eng.SessionPersisted() {
		t.Fatal("local !<cmd> must not persist an otherwise empty lazy session")
	}
	if last := m.entries[len(m.entries)-1]; !strings.Contains(last.content, "local-ok") {
		t.Fatalf("expected local shell output 'local-ok', got %q", last.content)
	}

	// First LLM turn persists the lazy session as a second file on disk.
	if _, rerr := eng.RunTurn(context.Background(), "persist me"); rerr != nil {
		t.Fatalf("RunTurn failed: %v", rerr)
	}
	if !eng.SessionPersisted() {
		t.Fatal("expected session persisted after first turn")
	}
	list, err = store.List(dir)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 persisted sessions after first turn, got len=%d err=%v", len(list), err)
	}

	// 5. !<cmd> while running does NOT enqueue into LLM queuedInputs.
	_, cancel := context.WithCancel(context.Background())
	m.startRunning(cancel, "Thinking…")
	m.input.SetValue("! echo should-not-queue")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected !<cmd> while busy NOT queued for LLM, got %v", eng.QueuedInputs())
	}
	m.cancelActiveTurn()
}

func execBatchMsg(cmd tea.Cmd, match func(tea.Msg) bool) tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if match(msg) {
		return msg
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			if found := execBatchMsg(sub, match); found != nil {
				return found
			}
		}
	}
	return nil
}

type fakeMCPTool struct{ name string }

func (f fakeMCPTool) Name() string                    { return f.name }
func (f fakeMCPTool) Description() string             { return f.name }
func (f fakeMCPTool) JSONSchema() map[string]any      { return map[string]any{"type": "object"} }
func (f fakeMCPTool) IsReadOnly(json.RawMessage) bool { return true }
func (f fakeMCPTool) Preview(context.Context, json.RawMessage) (tools.PreviewInfo, error) {
	return tools.PreviewInfo{Summary: f.name}, nil
}
func (f fakeMCPTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{Output: "ok"}, nil
}

func TestTUIBatch2Commands(t *testing.T) {
	dir := t.TempDir()
	reg := tools.NewRegistry()
	reg.Register(fakeMCPTool{name: "read_file"})
	reg.Register(fakeMCPTool{name: "mcp_demo_search"})
	skills := []config.Skill{{Name: "go-test", Path: filepath.Join(dir, "skills/go-test/SKILL.md"), Description: "Run Go tests"}}
	eng := agent.NewEngine(agent.Options{
		CWD:      dir,
		Model:    "deepseek-flash",
		Mode:     "build",
		Provider: noopProvider{},
		Registry: reg,
		Skills:   skills,
	})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	reloaded := false
	m.reloadMCP = func(context.Context) (string, error) {
		reloaded = true
		return "MCP reloaded: 1/1 servers connected (demo), 1 tools registered.", nil
	}

	// 1. /effort view, set, invalid, off, arg completion, and old /reasoning rejected.
	if out := m.handleSlashCommand("/reasoning"); !strings.Contains(out.notice, "Unknown command") {
		t.Fatalf("expected /reasoning rejected as unknown command, got %+v", out)
	}
	if out := m.handleSlashCommand("/effort"); !strings.Contains(out.notice, "default") {
		t.Fatalf("expected default reasoning notice, got %+v", out)
	}
	if out := m.handleSlashCommand("/effort bogus"); !strings.Contains(out.notice, "Invalid") {
		t.Fatalf("expected invalid reasoning notice, got %+v", out)
	}
	m.input.SetValue("/effort hi")
	m.updateCompletion()
	if m.completion.kind != completionReasoningArg || len(m.completion.items) != 1 || m.completion.items[0].Label != "high" {
		t.Fatalf("unexpected /effort completion: %+v", m.completion)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if eng.ReasoningEffort() != "high" {
		t.Fatalf("expected reasoning=high after completion Enter, got %q", eng.ReasoningEffort())
	}
	m.handleSlashCommand("/effort off")
	if eng.ReasoningEffort() != "" {
		t.Fatalf("expected reasoning cleared on off, got %q", eng.ReasoningEffort())
	}

	// 2. /skills lists discovered skills.
	if out := m.handleSlashCommand("/skills"); !strings.Contains(out.notice, "go-test") || !strings.Contains(out.notice, "skills/go-test/SKILL.md") {
		t.Fatalf("unexpected /skills output: %+v", out)
	}

	// 3. /mcp lists tools and /mcp reload runs asynchronously.
	if out := m.handleSlashCommand("/mcp"); !strings.Contains(out.notice, "mcp_demo_search") {
		t.Fatalf("expected mcp tool in /mcp output, got %+v", out)
	}
	m.input.SetValue("/mcp r")
	m.updateCompletion()
	if m.completion.kind != completionMCPArg || len(m.completion.items) != 1 || m.completion.items[0].Label != "reload" {
		t.Fatalf("unexpected /mcp completion: %+v", m.completion)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	msg := execBatchMsg(cmd, func(mm tea.Msg) bool {
		_, ok := mm.(asyncOpDoneMsg)
		return ok
	})
	if msg == nil || !reloaded {
		t.Fatalf("expected /mcp reload executed, msg=%v reloaded=%v", msg, reloaded)
	}
	m.Update(msg)
	if last := m.entries[len(m.entries)-1]; !strings.Contains(last.content, "MCP reloaded") {
		t.Fatalf("expected MCP reloaded entry, got %q", last.content)
	}

	// 4. /export writes Markdown with 0600 perms.
	m.entries = []entry{
		{role: "user", content: "export question"},
		{role: "assistant", content: "export answer"},
		{role: "tool", toolName: "read_file", summary: "a.go", output: "package a"},
	}
	exportPath := filepath.Join(dir, "sub", "chat.md")
	out := m.handleSlashCommand("/export " + exportPath)
	if !out.handled || !strings.Contains(out.notice, exportPath) {
		t.Fatalf("unexpected /export notice: %+v", out)
	}
	data, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read exported file failed: %v", err)
	}
	if st, serr := os.Stat(exportPath); serr != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("expected 0600 export file, stat=%v err=%v", st, serr)
	}
	for _, want := range []string{"# WorkOrch Session Export", "export question", "export answer", "### Tool: `read_file`", "package a"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("expected export markdown to contain %q, got:\n%s", want, string(data))
		}
	}

	// 5. /init blocks in plan mode and returns startPrompt in build mode.
	eng.SetMode("plan")
	if out := m.handleSlashCommand("/init"); !strings.Contains(out.notice, "BUILD") || out.startPrompt != "" {
		t.Fatalf("expected /init blocked in plan mode, got %+v", out)
	}
	eng.SetMode("build")
	if out := m.handleSlashCommand("/init"); !out.handled || !strings.Contains(out.startPrompt, "AGENTS.md") {
		t.Fatalf("expected /init startPrompt in build mode, got %+v", out)
	}
}

func TestTUIProviderAndModelConfigCommandsAndSecretRedaction(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	cfg := config.Default()
	cfg.ConfigFile = cfgPath

	eng := agent.NewEngine(agent.Options{
		CWD:      dir,
		Model:    "gpt-4o",
		Provider: noopProvider{},
	})
	m := NewModel(eng, dir, nil)
	m.cfg = &cfg
	m.configPath = cfgPath
	m.applyWindowSize(100, 30)

	const secret = "sk-super-secret-value-1234"

	// 1. /provider add writes 0600 config.toml without echoing plaintext secret.
	out := m.handleSlashCommand("/provider add ds deepseek https://api.deepseek.com/v1 deepseek-flash key=" + secret)
	if !out.handled || strings.Contains(out.notice, secret) || !strings.Contains(out.notice, "sk-...1234") {
		t.Fatalf("unexpected /provider add notice (must redact secret): %+v", out)
	}
	if st, serr := os.Stat(cfgPath); serr != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("expected 0600 config file, stat=%v err=%v", st, serr)
	}

	// 2. /provider add second provider and test /provider set + masked /provider key overlay.
	out = m.handleSlashCommand("/provider add oai openai https://api.openai.com/v1 gpt-4o")
	if !out.handled || !strings.Contains(out.notice, `"oai"`) {
		t.Fatalf("unexpected second /provider add notice: %+v", out)
	}
	out = m.handleSlashCommand("/provider key oai")
	if !out.handled || !m.secretPromptOpen || m.secretTarget != "oai" {
		t.Fatalf("expected masked secret prompt opened for oai, got open=%v target=%q", m.secretPromptOpen, m.secretTarget)
	}
	m.secretInput.SetValue("sk-masked-oai-5678")
	if _, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); m.secretPromptOpen {
		t.Fatalf("expected secret prompt closed after Enter")
	}
	if last := m.entries[len(m.entries)-1].content; strings.Contains(last, "sk-masked-oai-5678") || !strings.Contains(last, "sk-...5678") {
		t.Fatalf("masked key save leaked secret or lacked redacted marker: %q", last)
	}

	// 3. /model add structured model, switch via /model <provider>/<id>, set default, remove.
	out = m.handleSlashCommand("/model add ds/deepseek-v4-pro context=256000 max_tokens=65536 effort=max")
	if !out.handled || !strings.Contains(out.notice, "ds/deepseek-v4-pro") {
		t.Fatalf("unexpected /model add notice: %+v", out)
	}
	out = m.handleSlashCommand("/model ds/deepseek-v4-pro")
	if !out.handled || eng.Model() != "deepseek-v4-pro" || eng.ReasoningEffort() != "max" || cfg.Provider.ContextWindow != 256000 {
		t.Fatalf("expected switch to ds/deepseek-v4-pro with overrides, notice=%q model=%q effort=%q ctx=%d", out.notice, eng.Model(), eng.ReasoningEffort(), cfg.Provider.ContextWindow)
	}
	out = m.handleSlashCommand("/provider default oai")
	if !out.handled || m.activeProviderName() != "oai" {
		t.Fatalf("unexpected /provider default notice: %+v active=%q", out, m.activeProviderName())
	}
	// Cannot remove active provider; can remove inactive one.
	if out = m.handleSlashCommand("/provider remove oai"); !strings.Contains(out.notice, "currently active") {
		t.Fatalf("expected active provider removal blocked, got %+v", out)
	}
	if out = m.handleSlashCommand("/provider remove ds"); !strings.Contains(out.notice, "Removed provider") {
		t.Fatalf("expected inactive provider removal success, got %+v", out)
	}

	// 4. redactSensitiveCommand strips plaintext keys from history.
	if r := redactSensitiveCommand("/provider key oai " + secret); strings.Contains(r, secret) {
		t.Fatalf("expected key redacted in history, got %q", r)
	}
	if r := redactSensitiveCommand("/provider set oai key " + secret); strings.Contains(r, secret) {
		t.Fatalf("expected set key redacted in history, got %q", r)
	}
	if r := redactSensitiveCommand("/provider key oai ${OPENAI_API_KEY}"); !strings.Contains(r, "${OPENAI_API_KEY}") {
		t.Fatalf("expected env ref preserved in history, got %q", r)
	}
	if r := redactSensitiveCommand("/provider add ds deepseek https://api.deepseek.com/v1 deepseek-flash key=" + secret); strings.Contains(r, secret) {
		t.Fatalf("expected add key= redacted in history, got %q", r)
	}
	if r := redactSensitiveCommand("/provider add ds deepseek https://api.deepseek.com/v1 deepseek-flash api_key=" + secret); strings.Contains(r, secret) {
		t.Fatalf("expected add api_key= redacted in history, got %q", r)
	}

	// 5. Gateway model IDs containing '/' must stay on the active provider instead of mis-splitting.
	out = m.handleSlashCommand("/model add deepseek-ai/DeepSeek-V3 context=128000")
	if !out.handled || !strings.Contains(out.notice, "oai/deepseek-ai/DeepSeek-V3") {
		t.Fatalf("expected slash model ID added under active provider oai, got %+v", out)
	}
	out = m.handleSlashCommand("/model deepseek-ai/DeepSeek-V3")
	if !out.handled || m.activeProviderName() != "oai" || eng.Model() != "deepseek-ai/DeepSeek-V3" {
		t.Fatalf("expected slash model ID to stay on oai, active=%q model=%q notice=%q", m.activeProviderName(), eng.Model(), out.notice)
	}

	// 6. /provider set <nonexistent> key validates existence before opening secret prompt.
	out = m.handleSlashCommand("/provider set nonexistent key")
	if m.secretPromptOpen || !strings.Contains(out.notice, "not found") {
		t.Fatalf("expected not found error without opening secret prompt, open=%v notice=%q", m.secretPromptOpen, out.notice)
	}

	// 7. Mouse drag/wheel events are ignored while secretPromptOpen is true.
	m.openSecretPrompt("oai")
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 2, Y: 2})
	if m.sel.active {
		t.Fatalf("expected mouse drag selection ignored while secret prompt is open")
	}
	_, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
}

func TestSetupWizardStartupProbeSaveAndHotReload(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	// Seed an existing MCP server and permissionMode to verify merge-save preserves them.
	seed := "permissionMode = \"full_auto\"\n\n[[mcpServers]]\nname = \"fs\"\ntransport = \"stdio\"\ncommand = \"echo\"\n"
	if err := os.WriteFile(cfgPath, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.ConfigFile = cfgPath
	eng := agent.NewEngine(agent.Options{
		CWD:      dir,
		Model:    "old-model",
		Provider: noopProvider{},
	})
	m := NewModel(eng, dir, nil)
	m.cfg = &cfg
	m.configPath = cfgPath
	var probedCfg config.ProviderConfig
	m.setupProbeFn = func(_ context.Context, pc config.ProviderConfig) (time.Duration, error) {
		probedCfg = pc
		return 42 * time.Millisecond, nil
	}
	m.applyWindowSize(100, 30)
	m.openSetupWizard("No LLM provider is configured yet.", true)

	// Step 1: Select preset #3 (DeepSeek).
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	if m.setupWizard.step != wizardStepEndpoint || m.setupWizard.aliasInput.Value() != "deepseek" {
		t.Fatalf("expected DeepSeek endpoint step, got step=%d alias=%q", m.setupWizard.step, m.setupWizard.aliasInput.Value())
	}

	// Step 2: Advance through Alias -> Base URL -> Model -> Credentials.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.setupWizard.step != wizardStepCredentials {
		t.Fatalf("expected credentials step, got step=%d", m.setupWizard.step)
	}

	// Empty key on default cloud endpoint is rejected.
	t.Setenv("DEEPSEEK_API_KEY", "")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.setupWizard.step != wizardStepCredentials || m.setupWizard.validationErr == "" {
		t.Fatalf("expected validation error for empty cloud API key, step=%d err=%q", m.setupWizard.step, m.setupWizard.validationErr)
	}

	// Paste key via clipboard message and advance to confirm step.
	m.Update(clipboardPastedMsg{text: "sk-ds-wizard-1234\n"})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.setupWizard.step != wizardStepConfirm {
		t.Fatalf("expected confirm step, got step=%d", m.setupWizard.step)
	}

	// View must redact plaintext key.
	if v := m.View(); strings.Contains(v, "sk-ds-wizard-1234") || !strings.Contains(v, "sk-...1234") {
		t.Fatalf("wizard view must redact API key, got:\n%s", v)
	}

	// Step 4: Trigger "Test connection & save" (option 1) and run the returned probe cmd.
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !m.setupWizard.probing {
		t.Fatal("expected probe command started")
	}
	var runCmd func(c tea.Cmd)
	runCmd = func(c tea.Cmd) {
		if c == nil {
			return
		}
		msg := c()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				runCmd(sub)
			}
			return
		}
		if res, ok := msg.(setupProbeResultMsg); ok {
			m.Update(res)
		}
	}
	runCmd(cmd)
	if m.setupWizard != nil {
		t.Fatal("expected setup wizard closed after successful probe & save")
	}
	if probedCfg.Type != "deepseek" || probedCfg.APIKey != "sk-ds-wizard-1234" {
		t.Fatalf("unexpected probed config: %+v", probedCfg)
	}
	if m.activeProviderName() != "deepseek" || eng.Model() != "deepseek-flash" {
		t.Fatalf("expected engine hot-reloaded to deepseek/deepseek-flash, got %q/%q", m.activeProviderName(), eng.Model())
	}
	if st, serr := os.Stat(cfgPath); serr != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("expected 0600 config file, stat=%v err=%v", st, serr)
	}
	saved, err := config.LoadConfigFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.PermissionMode != "full_auto" || len(saved.MCPServers) != 1 || saved.MCPServers[0].Name != "fs" {
		t.Fatalf("expected existing config fields preserved, got %+v", saved)
	}
	if saved.DefaultProvider != "deepseek" || saved.Providers["deepseek"].APIKey != "sk-ds-wizard-1234" {
		t.Fatalf("unexpected saved provider config: %+v", saved)
	}
	if len(m.entries) == 0 || !strings.Contains(m.entries[len(m.entries)-1].content, "Connected in 42ms.") {
		t.Fatalf("expected probe duration in confirmation notice, got %+v", m.entries)
	}
}

func TestSetupWizardCustomDoesNotLeakVendorEnvKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-real-openai-should-not-leak")
	dir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.ConfigFile = cfgPath
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "gpt-4o", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.cfg = &cfg
	m.configPath = cfgPath
	m.applyWindowSize(100, 30)
	m.openSetupWizard("", false)

	// Select Custom preset and jump to credentials step.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'6'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if m.setupWizard.step != wizardStepCredentials {
		t.Fatalf("expected credentials step, got %d", m.setupWizard.step)
	}
	if v := m.View(); strings.Contains(v, "Detected OPENAI_API_KEY") || !strings.Contains(v, "Optional for custom endpoints") {
		t.Fatalf("expected custom endpoint status hint without env auto-fill prompt, got:\n%s", v)
	}
	// Press Enter with empty key -> must stay empty (never auto-fill ${OPENAI_API_KEY}).
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.setupWizard.step != wizardStepConfirm {
		t.Fatalf("expected confirm step, got %d", m.setupWizard.step)
	}
	if got := m.setupWizard.buildProviderConfig().APIKey; got != "" {
		t.Fatalf("custom endpoint must NOT auto-fill vendor env key, got %q", got)
	}
	// Save without testing (option 2).
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	saved, err := config.LoadConfigFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Providers["custom"].APIKey != "" {
		t.Fatalf("persisted custom provider leaked API key: %q", saved.Providers["custom"].APIKey)
	}
}

func TestSetupWizardStaleProbeIgnoredAndURLValidation(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	store := session.NewStore(t.TempDir())
	lazy := store.NewLazy(session.MetaPayload{CWD: dir, Model: "gpt-4o", Provider: "openai", Mode: "build"})
	cfg := config.Default()
	cfg.ConfigFile = cfgPath
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "gpt-4o", Provider: noopProvider{}, Session: lazy})
	m := NewModelWithStore(eng, dir, store, nil)
	m.cfg = &cfg
	m.configPath = cfgPath
	m.setupProbeFn = func(_ context.Context, _ config.ProviderConfig) (time.Duration, error) {
		return 15 * time.Millisecond, nil
	}
	m.applyWindowSize(100, 30)
	m.openSetupWizard("", true)

	// Invalid Base URL ("http://") must be rejected.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}}) // DeepSeek
	m.setupWizard.baseURLInput.SetValue("http://")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if m.setupWizard.step != wizardStepEndpoint || !strings.Contains(m.setupWizard.validationErr, "valid http:// or https:// URL") {
		t.Fatalf("expected URL validation error, step=%d err=%q", m.setupWizard.step, m.setupWizard.validationErr)
	}

	// Restore valid URL, set env key, reach confirm step.
	m.setupWizard.baseURLInput.SetValue("https://api.deepseek.com/v1")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m.setupWizard.apiKeyInput.SetValue("${DEEPSEEK_API_KEY}")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Start probe #1, cancel with Esc, then immediately start probe #2.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	staleID := m.setupWizard.probeID
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.setupWizard.probing {
		t.Fatal("expected probing stopped after Esc")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	activeID := m.setupWizard.probeID
	if activeID <= staleID {
		t.Fatalf("expected monotonic probeID increase, stale=%d active=%d", staleID, activeID)
	}

	// Stale failure from probe #1 must be ignored.
	m.Update(setupProbeResultMsg{id: staleID, err: errors.New("stale cancel")})
	if !m.setupWizard.probing || m.setupWizard.probeFailed {
		t.Fatalf("stale probe result must not affect active probe, probing=%v failed=%v", m.setupWizard.probing, m.setupWizard.probeFailed)
	}

	// Valid result from probe #2 succeeds, closes wizard, and refreshes unpersisted lazy session metadata.
	m.Update(setupProbeResultMsg{id: activeID, duration: 15 * time.Millisecond})
	if m.setupWizard != nil {
		t.Fatal("expected wizard closed after active probe succeeded")
	}
	if eng.SessionID() == lazy.ID {
		t.Fatalf("expected unpersisted lazy session rotated with new provider/model metadata")
	}
}

func TestSetupWizardCustomKeylessAndProbeFailureSaveAnyway(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.ConfigFile = cfgPath
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "gpt-4o", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.cfg = &cfg
	m.configPath = cfgPath
	m.setupProbeFn = func(_ context.Context, _ config.ProviderConfig) (time.Duration, error) {
		return 0, errors.New("connection refused")
	}
	m.applyWindowSize(100, 30)
	m.openSetupWizard("", false)

	// Select preset #6 (Custom / OpenAI-Compatible).
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'6'}})
	if m.setupWizard.step != wizardStepEndpoint || !m.setupWizard.preset().Custom {
		t.Fatal("expected custom endpoint step")
	}
	// Ctrl+S jumps straight to credentials step.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if m.setupWizard.step != wizardStepCredentials {
		t.Fatalf("expected credentials step, got %d", m.setupWizard.step)
	}
	// Empty API key allowed for custom endpoint.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.setupWizard.step != wizardStepConfirm {
		t.Fatalf("expected confirm step for custom keyless endpoint, got %d err=%q", m.setupWizard.step, m.setupWizard.validationErr)
	}

	// Probe fails -> highlights "Save anyway" -> Enter saves anyway.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.Update(setupProbeResultMsg{id: m.setupWizard.probeID, err: errors.New("connection refused")})
	if m.setupWizard == nil || !m.setupWizard.probeFailed || m.setupWizard.confirmIdx != 1 {
		t.Fatalf("expected probe failure state highlighting Save anyway, wizard=%+v", m.setupWizard)
	}
	if !strings.Contains(m.View(), "Save anyway") {
		t.Fatalf("expected 'Save anyway' label after probe failure")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.setupWizard != nil {
		t.Fatal("expected wizard closed after Save anyway")
	}
	saved, err := config.LoadConfigFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.DefaultProvider != "custom" || saved.Providers["custom"].BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("unexpected saved custom config: %+v", saved)
	}
}

func TestSetupWizardSkipAndSlashCommandDiscovery(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "gpt-4o", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.applyWindowSize(100, 30)

	// /setup appears in /help and completion.
	help := m.handleSlashCommand("/help")
	if !strings.Contains(help.notice, "/setup") {
		t.Fatalf("expected /setup in /help output, got:\n%s", help.notice)
	}
	m.input.SetValue("/set")
	m.updateCompletion()
	found := false
	for _, it := range m.completion.items {
		if strings.HasPrefix(it.Label, "/setup") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected /setup in slash completions, got %+v", m.completion.items)
	}

	// /setup opens wizard; Esc closes with skipped notice.
	out := m.handleSlashCommand("/setup")
	if !out.handled || m.setupWizard == nil {
		t.Fatalf("expected /setup to open wizard, out=%+v", out)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.setupWizard != nil {
		t.Fatal("expected Esc to close wizard")
	}
	if len(m.entries) == 0 || !strings.Contains(m.entries[len(m.entries)-1].content, "/setup") {
		t.Fatalf("expected skip notice mentioning /setup, got %+v", m.entries)
	}
}

func TestTUISkillsCommandsCompletionReadOnlyGuardAndReload(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".agents", "skills", "demo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillFile := filepath.Join(skillDir, "SKILL.md")
	if err := os.WriteFile(skillFile, []byte("---\nname: demo-skill\ndescription: Demo desc\nmetadata:\n  version: \"1.0.2\"\n---\nDemo Body Content\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("WORKORCH_HOME", filepath.Join(dir, "w-home"))
	t.Setenv("SKILL_HUB_HOME", filepath.Join(dir, "sh-home"))

	skills := config.DiscoverSkills(dir)
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}, Skills: skills})
	m := NewModel(eng, dir, nil)
	m.applyWindowSize(100, 30)

	// /skills list
	listOut := m.handleSlashCommand("/skills")
	if !listOut.handled || !strings.Contains(listOut.notice, "demo-skill [project, v1.0.2]") {
		t.Fatalf("unexpected /skills output: %+v", listOut)
	}

	// /skills show
	showOut := m.handleSlashCommand("/skills show demo-skill")
	if !showOut.handled || !strings.Contains(showOut.notice, "Demo Body Content") {
		t.Fatalf("unexpected /skills show output: %+v", showOut)
	}

	// Tab completion for /skills subcommands and /skills show <name>
	m.input.SetValue("/skills ")
	m.updateCompletion()
	if m.completion.kind != completionSkillsArg || len(m.completion.items) < 5 {
		t.Fatalf("expected /skills subcommand completions, got %+v", m.completion)
	}
	m.input.SetValue("/skills show de")
	m.updateCompletion()
	if m.completion.kind != completionSkillsArg || len(m.completion.items) != 1 || m.completion.items[0].Insert != "/skills show demo-skill" {
		t.Fatalf("expected /skills show demo-skill completion, got %+v", m.completion)
	}
	m.applySelectedCompletion()
	if m.input.Value() != "/skills show demo-skill" {
		t.Fatalf("expected completion inserted, got %q", m.input.Value())
	}

	// read_only guard blocks use/remove/sync.
	eng.SetPermissionMode(permission.ModeReadOnly)
	for _, cmd := range []string{"/skills use foo", "/skills remove foo", "/skills sync"} {
		out := m.handleSlashCommand(cmd)
		if !out.handled || !strings.Contains(out.notice, "read_only") {
			t.Fatalf("expected read_only guard for %q, got %+v", cmd, out)
		}
	}

	// Busy guard blocks reload when running.
	eng.SetPermissionMode(permission.ModeAsk)
	m.running = true
	busyOut := m.handleSlashCommand("/skills reload")
	if !busyOut.handled || !strings.Contains(busyOut.notice, "Busy") {
		t.Fatalf("expected busy guard for /skills reload, got %+v", busyOut)
	}
	m.running = false

	// Reload picks up newly added skill.
	newDir := filepath.Join(dir, ".agents", "skills", "second-skill")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "SKILL.md"), []byte("---\nname: second-skill\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reloadOut := m.handleSlashCommand("/skills reload")
	if !reloadOut.handled || !strings.Contains(reloadOut.notice, "Reloaded skills: 2") || !strings.Contains(reloadOut.notice, "second-skill") {
		t.Fatalf("unexpected /skills reload output: %+v", reloadOut)
	}
}

func TestTUIEscCancelsActiveExecutionAndRespectsOverlays(t *testing.T) {
	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// 1. Global Esc while running cancels ctx, clears queued inputs, preserves draft, deduplicates notices.
	ctx, cancel := context.WithCancel(context.Background())
	m.startRunning(cancel, "Thinking…")
	m.input.SetValue("keep this draft")
	eng.EnqueueInput("queued-1")
	entriesBefore := len(m.entries)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil {
		t.Fatalf("expected Esc while running not to quit, got cmd=%v", cmd)
	}
	if ctx.Err() != context.Canceled {
		t.Fatalf("expected active ctx cancelled by Esc, got %v", ctx.Err())
	}
	if !m.cancelling || m.runStatus != "Cancelling…" {
		t.Fatalf("expected cancelling=true and runStatus='Cancelling…', got cancelling=%v status=%q", m.cancelling, m.runStatus)
	}
	if len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected queued inputs cleared by Esc, got %v", eng.QueuedInputs())
	}
	if m.input.Value() != "keep this draft" {
		t.Fatalf("expected input draft preserved while cancelling, got %q", m.input.Value())
	}
	last := m.entries[len(m.entries)-1]
	if last.role != "system" || !strings.Contains(last.content, "Cancelling active operation...") || !strings.Contains(last.content, "cleared 1 queued") {
		t.Fatalf("unexpected cancel notice: %+v", last)
	}

	// Repeated Esc while cancelling uses toast instead of duplicating transcript entries.
	entriesAfterFirst := len(m.entries)
	m.applyAgentEvent(agent.Event{Type: agent.EventTextDelta, Text: "late"})
	if m.runStatus != "Cancelling…" {
		t.Fatalf("expected late stream event not to overwrite Cancelling…, got %q", m.runStatus)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if len(m.entries) != entriesAfterFirst {
		t.Fatalf("expected repeated Esc not to duplicate transcript notice: before=%d after=%d", entriesAfterFirst, len(m.entries))
	}
	if !strings.Contains(m.toast, "Cancellation already in progress") {
		t.Fatalf("expected repeated Esc toast, got %q", m.toast)
	}

	m.Update(turnDoneMsg{res: agent.RunTurnResult{StopReason: "cancelled"}, err: context.Canceled})
	if m.running || m.cancelling || m.lastStatus != "cancelled" {
		t.Fatalf("expected clean cancelled reset, running=%v cancelling=%v lastStatus=%q", m.running, m.cancelling, m.lastStatus)
	}
	doneEntry := m.entries[len(m.entries)-1]
	if doneEntry.role != "system" || doneEntry.isError || doneEntry.content != "Operation cancelled." {
		t.Fatalf("expected neutral Operation cancelled. entry, got %+v", doneEntry)
	}
	if m.input.Value() != "keep this draft" {
		t.Fatalf("expected input draft still preserved after turn cancellation, got %q", m.input.Value())
	}
	if len(m.entries) <= entriesBefore {
		t.Fatal("expected cancel notices appended")
	}

	// 2. Global Esc while idle clears input box and resets historyIdx without quitting.
	m.historyIdx = 2
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || m.input.Value() != "" || m.historyIdx != -1 {
		t.Fatalf("expected idle Esc to clear input and reset historyIdx, cmd=%v val=%q idx=%d", cmd, m.input.Value(), m.historyIdx)
	}

	// 3. Layered UI priority while running: completion popup, selection, and perm picker close before cancelling.
	ctx2, cancel2 := context.WithCancel(context.Background())
	m.startRunning(cancel2, "Thinking…")
	m.completion = completionState{kind: completionSlash, items: []completionItem{{Label: "/help", Insert: "/help"}}}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.completion.kind != completionNone || ctx2.Err() != nil {
		t.Fatalf("expected 1st Esc to close completion without cancelling, kind=%v err=%v", m.completion.kind, ctx2.Err())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if ctx2.Err() != context.Canceled {
		t.Fatalf("expected 2nd Esc to cancel ctx after closing completion, got %v", ctx2.Err())
	}

	ctx3, cancel3 := context.WithCancel(context.Background())
	m.startRunning(cancel3, "Thinking…")
	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 0, col: 3}}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.sel.active || ctx3.Err() != nil {
		t.Fatalf("expected 1st Esc to clear selection without cancelling, sel=%v err=%v", m.sel.active, ctx3.Err())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if ctx3.Err() != context.Canceled {
		t.Fatalf("expected 2nd Esc to cancel ctx after clearing selection, got %v", ctx3.Err())
	}

	ctx4, cancel4 := context.WithCancel(context.Background())
	m.startRunning(cancel4, "Thinking…")
	m.permPickerOpen = true
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.permPickerOpen || ctx4.Err() != nil {
		t.Fatalf("expected 1st Esc to close perm picker without cancelling, open=%v err=%v", m.permPickerOpen, ctx4.Err())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if ctx4.Err() != context.Canceled {
		t.Fatalf("expected 2nd Esc to cancel ctx after closing perm picker, got %v", ctx4.Err())
	}

	// 4. Approval overlay: 'n' denies single tool call without cancelling; feedback Esc exits draft first, 2nd Esc cancels.
	ctx5, cancel5 := context.WithCancel(context.Background())
	m.startRunning(cancel5, "Running shell…")
	replyN := make(chan permission.ApprovalResponse, 1)
	m.pending = &pendingApproval{req: permission.ApprovalRequest{ToolName: "shell", Summary: "ls"}, reply: replyN}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	select {
	case resp := <-replyN:
		if resp.Decision != permission.DecisionDeny || resp.Reason != "denied in TUI" {
			t.Fatalf("unexpected 'n' approval response: %+v", resp)
		}
	default:
		t.Fatal("expected 'n' to reply on approval channel")
	}
	if ctx5.Err() != nil {
		t.Fatalf("expected 'n' not to cancel active ctx, got %v", ctx5.Err())
	}

	replyEsc := make(chan permission.ApprovalResponse, 1)
	m.pending = &pendingApproval{req: permission.ApprovalRequest{ToolName: "shell", Summary: "rm"}, reply: replyEsc, feedback: true}
	m.feedbackInput.SetValue("temp draft")
	m.feedbackInput.Focus()
	eng.EnqueueInput("queued-approval")
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.pending == nil || m.pending.feedback || m.feedbackInput.Value() != "" || ctx5.Err() != nil {
		t.Fatalf("expected 1st Esc in feedback mode to exit & reset draft without cancelling, pending=%+v val=%q err=%v", m.pending, m.feedbackInput.Value(), ctx5.Err())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if ctx5.Err() != context.Canceled || m.pending != nil || len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected 2nd Esc in approval overlay to cancel turn and clear queue, err=%v pending=%v q=%v", ctx5.Err(), m.pending, eng.QueuedInputs())
	}
	select {
	case resp := <-replyEsc:
		if resp.Decision != permission.DecisionDeny || resp.Reason != "cancelled" {
			t.Fatalf("unexpected approval Esc cancel response: %+v", resp)
		}
	default:
		t.Fatal("expected approval Esc to send cancelled deny reply")
	}

	// 5. Local shell !<cmd> cancellation via Esc yields neutral system entry.
	ctx6, cancel6 := context.WithCancel(context.Background())
	m.startRunning(cancel6, "Running !sleep 10…")
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if ctx6.Err() != context.Canceled || !m.cancelling {
		t.Fatalf("expected Esc to cancel local shell ctx, err=%v cancelling=%v", ctx6.Err(), m.cancelling)
	}
	m.Update(asyncOpDoneMsg{kind: "shell", output: "partial", err: errors.New("command cancelled or timed out")})
	if m.running || m.cancelling {
		t.Fatalf("expected shell cancellation to stop running/cancelling, running=%v cancelling=%v", m.running, m.cancelling)
	}
	shellEntry := m.entries[len(m.entries)-1]
	if shellEntry.role != "system" || shellEntry.isError || shellEntry.content != "Command cancelled.\npartial" {
		t.Fatalf("expected neutral Command cancelled. entry, got %+v", shellEntry)
	}

	// 6. Responsive footer breakpoints advertise Esc cancel while running and in approval overlay.
	m.toast = ""
	m.running = true
	for _, w := range []int{100, 60} {
		m.width = w
		if f := m.renderFooter(); !strings.Contains(f, "Esc/Ctrl+C cancel") {
			t.Fatalf("expected running footer at width %d to mention Esc/Ctrl+C cancel, got %q", w, f)
		}
	}
	m.running = false
	m.pending = &pendingApproval{req: permission.ApprovalRequest{ToolName: "shell", Summary: "ls"}}
	for _, w := range []int{100, 76, 60} {
		m.width = w
		if f := m.renderFooter(); !strings.Contains(f, "Esc cancel") {
			t.Fatalf("expected approval footer at width %d to mention Esc cancel, got %q", w, f)
		}
	}
	m.pending = nil
}

type blockingCancelProvider struct {
	started chan struct{}
	retErr  error
}

func (b *blockingCancelProvider) Name() string       { return "blocking" }
func (b *blockingCancelProvider) ContextWindow() int { return 128000 }
func (b *blockingCancelProvider) Stream(ctx context.Context, _ llm.ChatRequest, _ func(llm.StreamChunk) error) (*llm.Message, llm.Usage, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return nil, llm.Usage{}, b.retErr
}

type blockingCheckpointer struct {
	started chan struct{}
	retErr  error
}

func (b *blockingCheckpointer) CreateCheckpoint(context.Context) (string, error) { return "", nil }
func (b *blockingCheckpointer) RestoreCheckpoint(ctx context.Context, _ string) error {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return b.retErr
}

func extractAsyncCmd(t *testing.T, cmd tea.Cmd) tea.Cmd {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected non-nil tea.Cmd")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg, got %T", msg)
	}
	if len(batch) < 2 || batch[len(batch)-1] == nil {
		t.Fatalf("expected async cmd at end of batch, got %d items", len(batch))
	}
	return batch[len(batch)-1]
}

func TestTUIAsyncCommandsEscCancellationClosures(t *testing.T) {
	dir := t.TempDir()

	// 1. /mcp reload: even if ReloadMCP swallows error and returns ("partial warning", nil),
	// Esc cancels ctx, closure normalizes err to context.Canceled, neutral notice is shown,
	// and queued inputs are NOT auto-started.
	mcpStarted := make(chan struct{}, 1)
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.reloadMCP = func(ctx context.Context) (string, error) {
		mcpStarted <- struct{}{}
		<-ctx.Done()
		return "partial warning", nil
	}
	eng.EnqueueInput("cleared-by-esc")
	out := m.handleSlashCommand("/mcp reload")
	if !out.handled || !m.running {
		t.Fatalf("expected /mcp reload running, out=%+v running=%v", out, m.running)
	}
	mcpCmd := extractAsyncCmd(t, out.cmd)
	doneCh := make(chan asyncOpDoneMsg, 1)
	go func() {
		doneCh <- mcpCmd().(asyncOpDoneMsg)
	}()
	<-mcpStarted
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected Esc to clear queued input, got %v", eng.QueuedInputs())
	}
	// Enqueue another item while cancellation finishes; msg.err != nil must NOT auto-start it.
	eng.EnqueueInput("must-not-run")
	done := <-doneCh
	if !errors.Is(done.err, context.Canceled) {
		t.Fatalf("expected /mcp reload closure to return context.Canceled, got %+v", done)
	}
	_, nextCmd := m.Update(done)
	if m.running || m.cancelling || nextCmd != nil {
		t.Fatalf("expected /mcp reload cancelled cleanly without starting queued turn, running=%v cancelling=%v nextCmd=%v", m.running, m.cancelling, nextCmd != nil)
	}
	last := m.entries[len(m.entries)-1]
	if last.role != "system" || last.isError || last.content != "MCP reload cancelled." {
		t.Fatalf("expected neutral MCP reload cancelled. entry, got %+v", last)
	}
	if m.input.Value() != "must-not-run" || len(eng.QueuedInputs()) != 0 {
		t.Fatalf("expected cancelled /mcp reload to restore post-cancel queued input, input=%q q=%v", m.input.Value(), eng.QueuedInputs())
	}

	// 2. /undo: subprocess non-context.Canceled error is normalized to context.Canceled.
	undoStarted := make(chan struct{}, 1)
	cp := &blockingCheckpointer{started: undoStarted, retErr: errors.New("signal: killed")}
	undoEng := agent.NewEngine(agent.Options{
		CWD:          dir,
		Model:        "m1",
		Provider:     noopProvider{},
		Checkpointer: cp,
		InitialState: &session.ReplayedState{
			Checkpoints: []session.CheckpointPayload{{TreeHash: "abc123", TurnIndex: 1}},
		},
	})
	m2 := NewModel(undoEng, dir, nil)
	m2.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	out = m2.handleSlashCommand("/undo")
	if !out.handled || !m2.running {
		t.Fatalf("expected /undo running, out=%+v running=%v", out, m2.running)
	}
	undoCmd := extractAsyncCmd(t, out.cmd)
	go func() {
		doneCh <- undoCmd().(asyncOpDoneMsg)
	}()
	<-undoStarted
	m2.Update(tea.KeyMsg{Type: tea.KeyEsc})
	done = <-doneCh
	if !errors.Is(done.err, context.Canceled) {
		t.Fatalf("expected /undo closure to return context.Canceled, got %+v", done)
	}
	m2.Update(done)
	last = m2.entries[len(m2.entries)-1]
	if last.role != "system" || last.isError || last.content != "Undo cancelled." {
		t.Fatalf("expected neutral Undo cancelled. entry, got %+v", last)
	}

	// 3. /compact: non-context.Canceled provider error after Esc is normalized to context.Canceled.
	cmpStarted := make(chan struct{}, 1)
	msgs := make([]llm.Message, 10)
	for i := range msgs {
		role := llm.RoleUser
		if i%2 == 1 {
			role = llm.RoleAssistant
		}
		msgs[i] = llm.TextMessage(role, "msg")
	}
	cmpEng := agent.NewEngine(agent.Options{
		CWD:          dir,
		Model:        "m1",
		Provider:     &blockingCancelProvider{started: cmpStarted, retErr: errors.New("stream killed")},
		InitialState: &session.ReplayedState{ActiveMessages: msgs},
	})
	m3 := NewModel(cmpEng, dir, nil)
	m3.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	out = m3.handleSlashCommand("/compact")
	if !out.handled || !m3.running {
		t.Fatalf("expected /compact running, out=%+v running=%v", out, m3.running)
	}
	cmpCmd := extractAsyncCmd(t, out.cmd)
	go func() {
		doneCh <- cmpCmd().(asyncOpDoneMsg)
	}()
	<-cmpStarted
	m3.Update(tea.KeyMsg{Type: tea.KeyEsc})
	done = <-doneCh
	if !errors.Is(done.err, context.Canceled) {
		t.Fatalf("expected /compact closure to return context.Canceled, got %+v", done)
	}
	m3.Update(done)
	last = m3.entries[len(m3.entries)-1]
	if last.role != "system" || last.isError || last.content != "Compact cancelled." {
		t.Fatalf("expected neutral Compact cancelled. entry, got %+v", last)
	}

	// 4. /skills status: real closure returns context.Canceled and renders neutral notice.
	t.Setenv("WORKORCH_SKILL_HUB_BIN", os.Args[0])
	m4 := NewModel(eng, dir, nil)
	m4.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	out = m4.handleSlashCommand("/skills status")
	if !out.handled || !m4.running {
		t.Fatalf("expected /skills status running, out=%+v running=%v", out, m4.running)
	}
	skillsCmd := extractAsyncCmd(t, out.cmd)
	m4.Update(tea.KeyMsg{Type: tea.KeyEsc})
	done = skillsCmd().(asyncOpDoneMsg)
	if !errors.Is(done.err, context.Canceled) {
		t.Fatalf("expected /skills status closure to return context.Canceled, got %+v", done)
	}
	m4.Update(done)
	last = m4.entries[len(m4.entries)-1]
	if last.role != "system" || last.isError || last.content != "Skills command cancelled." {
		t.Fatalf("expected neutral Skills command cancelled. entry, got %+v", last)
	}
}

func TestTUIRightClickWithActiveSelectionCopiesInsteadOfPasting(t *testing.T) {
	origWrite := writeClipboardText
	origRead := readClipboardText
	var copied []string
	var reads int
	writeClipboardText = func(text string) (int, error) {
		copied = append(copied, text)
		return len(text), nil
	}
	readClipboardText = func() (string, error) {
		reads++
		return "clipboard body\n", nil
	}
	t.Cleanup(func() {
		writeClipboardText = origWrite
		readClipboardText = origRead
	})

	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	m.entries = []entry{
		{role: "user", content: "first line alpha"},
		{role: "assistant", content: "second line beta"},
	}
	m.autoFollow = false
	m.refreshViewport()

	line := plainLineIndex(t, m, "first line alpha")
	row := screenRowForLine(m, line)
	_, mid, _ := splitByCells(m.plainLines[line], 0, 5)
	wantSel := strings.TrimRight(mid, " \t")

	// 1. Active selection + right-click inside transcript copies & clears without pasting.
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 0, Y: row})
	m.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: 5, Y: row})
	_, relCmd := m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: 5, Y: row})
	if relCmd == nil {
		t.Fatal("expected copy cmd on drag release")
	}
	m.Update(relCmd())
	copied = nil

	_, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: row})
	if cmd == nil {
		t.Fatal("expected right-click with active selection to copy selection")
	}
	m.Update(cmd())
	if reads != 0 || m.input.Value() != "" {
		t.Fatalf("expected right-click with active selection NOT to paste, reads=%d input=%q", reads, m.input.Value())
	}
	if len(copied) != 1 || copied[0] != wantSel {
		t.Fatalf("expected selected text %q copied, got %+v", wantSel, copied)
	}
	if !strings.Contains(m.toast, "Copied selection") || m.sel.active {
		t.Fatalf("expected selection toast and selection cleared, toast=%q active=%v", m.toast, m.sel.active)
	}
	if _, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonRight, X: 2, Y: row}); cmd != nil {
		t.Fatal("expected right-click release swallowed")
	}

	// 2. Active selection + right-click in input/footer area still copies & clears without pasting.
	copied = nil
	m.sel = selection{active: true, anchor: selPoint{line: line, col: 0}, cursor: selPoint{line: line, col: 5}}
	_, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: m.height - 1})
	if cmd == nil {
		t.Fatal("expected right-click outside transcript with active selection to copy")
	}
	m.Update(cmd())
	m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonRight, X: 2, Y: m.height - 1})
	if reads != 0 || m.input.Value() != "" || m.sel.active || len(copied) != 1 || copied[0] != wantSel {
		t.Fatalf("unexpected footer right-click result: reads=%d input=%q active=%v copied=%+v", reads, m.input.Value(), m.sel.active, copied)
	}

	// 3. Subsequent right-click with NO active selection pastes normally.
	_, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: row})
	if cmd == nil {
		t.Fatal("expected right-click without selection to paste")
	}
	m.Update(cmd())
	if reads != 1 || m.input.Value() != "clipboard body" {
		t.Fatalf("expected normal paste when unselected, reads=%d input=%q", reads, m.input.Value())
	}

	// 4. Right-click mid-drag copies & clears drag state without pasting; trailing left-release is a no-op.
	m.input.Reset()
	copied = nil
	m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 0, Y: row})
	m.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: 5, Y: row})
	_, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 5, Y: row})
	if cmd == nil {
		t.Fatal("expected mid-drag right-click to copy selection")
	}
	m.Update(cmd())
	if reads != 1 || m.input.Value() != "" || m.sel.active || m.selDragging || len(copied) != 1 || copied[0] != wantSel {
		t.Fatalf("unexpected mid-drag right-click result: reads=%d input=%q active=%v dragging=%v copied=%+v", reads, m.input.Value(), m.sel.active, m.selDragging, copied)
	}
	if _, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: 5, Y: row}); cmd != nil {
		t.Fatal("expected trailing left-release after mid-drag right-click to be a no-op")
	}

	// 5. Shift+Right-click while selection is active leaves selection intact and does not paste.
	m.sel = selection{active: true, anchor: selPoint{line: line, col: 0}, cursor: selPoint{line: line, col: 5}}
	if _, cmd = m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: row, Shift: true}); cmd != nil {
		t.Fatal("expected Shift+Right-click ignored")
	}
	if reads != 1 || !m.sel.active {
		t.Fatalf("expected Shift+Right-click to preserve selection without pasting, reads=%d active=%v", reads, m.sel.active)
	}

	// 6. Ctrl+Y while selection is active copies the selection instead of full view.
	copied = nil
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	if cmd == nil {
		t.Fatal("expected Ctrl+Y to copy active selection")
	}
	msg := cmd().(clipboardCopiedMsg)
	m.Update(msg)
	if msg.label != "selection" || len(copied) != 1 || copied[0] != wantSel {
		t.Fatalf("expected Ctrl+Y to copy selection %q, got label=%q copied=%+v", wantSel, msg.label, copied)
	}

	// 7. openSecretPrompt and openSetupWizard clear active selection and drag state.
	m.sel = selection{active: true, anchor: selPoint{line: line, col: 0}, cursor: selPoint{line: line, col: 5}}
	m.selDragging = true
	m.openSecretPrompt("openai")
	if m.sel.active || m.selDragging {
		t.Fatal("expected openSecretPrompt to clear selection and drag state")
	}
	m.secretPromptOpen = false

	m.sel = selection{active: true, anchor: selPoint{line: line, col: 0}, cursor: selPoint{line: line, col: 5}}
	m.selDragging = true
	m.openSetupWizard("test", false)
	if m.sel.active || m.selDragging {
		t.Fatal("expected openSetupWizard to clear selection and drag state")
	}
	m.setupWizard = nil
}

func TestTUIInvisibleSelectionAndSiblingOverlayReset(t *testing.T) {
	origWrite := writeClipboardText
	origRead := readClipboardText
	var copied []string
	var reads int
	writeClipboardText = func(text string) (int, error) {
		copied = append(copied, text)
		return len(text), nil
	}
	readClipboardText = func() (string, error) {
		reads++
		return "clipboard body\n", nil
	}
	t.Cleanup(func() {
		writeClipboardText = origWrite
		readClipboardText = origRead
	})

	dir := t.TempDir()
	eng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	m := NewModel(eng, dir, nil)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 20})

	lines := make([]string, 40)
	for i := range lines {
		lines[i] = "transcript line " + strconv.Itoa(i)
	}
	m.setTranscriptContent(strings.Join(lines, "\n"))
	m.viewport.SetYOffset(0)
	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 1, col: 10}}
	if !m.selectionVisible() {
		t.Fatal("expected lines 0-1 visible at YOffset=0")
	}

	// Scroll to bottom so lines 0-1 are completely off-screen.
	m.viewport.GotoBottom()
	if m.selectionVisible() {
		t.Fatalf("expected selection invisible at YOffset=%d height=%d", m.viewport.YOffset, m.viewport.Height)
	}

	// 1. Right-click with scrolled-out selection clears it and falls through to paste.
	_, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonRight, X: 2, Y: m.headerRows})
	if cmd == nil {
		t.Fatal("expected right-click with off-screen selection to paste")
	}
	m.Update(cmd())
	if m.sel.active || len(copied) != 0 || reads != 1 || m.input.Value() != "clipboard body" {
		t.Fatalf("unexpected off-screen right-click behavior: active=%v copied=%+v reads=%d input=%q", m.sel.active, copied, reads, m.input.Value())
	}

	// 2. Ctrl+Y with scrolled-out selection clears it and copies visible view instead of off-screen lines.
	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 1, col: 10}}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	if cmd == nil {
		t.Fatal("expected Ctrl+Y to copy visible view")
	}
	msg := cmd().(clipboardCopiedMsg)
	m.Update(msg)
	if m.sel.active || msg.label != "view" || len(copied) != 1 || strings.Contains(copied[0], "transcript line 0") {
		t.Fatalf("expected off-screen Ctrl+Y to copy visible view, active=%v label=%q copied=%+v", m.sel.active, msg.label, copied)
	}

	// 3. Esc while running with scrolled-out selection clears selection AND cancels active ctx on first press.
	ctx, cancel := context.WithCancel(context.Background())
	m.startRunning(cancel, "Thinking…")
	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 1, col: 10}}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.sel.active || ctx.Err() != context.Canceled {
		t.Fatalf("expected first Esc with off-screen selection to cancel active ctx, active=%v err=%v", m.sel.active, ctx.Err())
	}
	m.stopRunning()

	// 4. submitInput and startTurn clear active selection and drag state.
	m.sel = selection{active: true, anchor: selPoint{line: 38, col: 0}, cursor: selPoint{line: 39, col: 5}}
	m.selDragging = true
	m.input.SetValue("/help")
	_, _ = m.submitInput()
	if m.sel.active || m.selDragging {
		t.Fatal("expected submitInput to clear selection and drag state")
	}

	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 0, col: 5}}
	m.selDragging = true
	_ = m.startTurn("next prompt")
	if m.sel.active || m.selDragging {
		t.Fatal("expected startTurn to clear selection and drag state")
	}
	m.stopRunning()

	// 5. Sibling overlays sessionsLoadedMsg and openPermPicker (Ctrl+P) clear active selection and drag state.
	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 0, col: 5}}
	m.selDragging = true
	m.Update(sessionsLoadedMsg{items: []session.SessionInfo{{SessionID: "s1"}}})
	if !m.pickerOpen || m.sel.active || m.selDragging {
		t.Fatalf("expected sessionsLoadedMsg to open picker and clear selection, open=%v active=%v dragging=%v", m.pickerOpen, m.sel.active, m.selDragging)
	}
	m.pickerOpen = false

	m.sel = selection{active: true, anchor: selPoint{line: 0, col: 0}, cursor: selPoint{line: 0, col: 5}}
	m.selDragging = true
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	if !m.permPickerOpen || m.sel.active || m.selDragging {
		t.Fatalf("expected Ctrl+P to open perm picker and clear selection, open=%v active=%v dragging=%v", m.permPickerOpen, m.sel.active, m.selDragging)
	}
	m.permPickerOpen = false
}

func TestTUIPermCommandPersistsToConfigAndReloads(t *testing.T) {
	t.Setenv("WORKORCH_PERMISSION_MODE", "")
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)

	dir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	seed := strings.Join([]string{
		`defaultProvider = "deepseek"`,
		`permissionMode = "ask"`,
		``,
		`[providers.deepseek]`,
		`type = "deepseek"`,
		`baseURL = "https://api.deepseek.com/v1"`,
		`apiKey = "${DEEPSEEK_API_KEY}"`,
		`defaultModel = "deepseek-flash"`,
		``,
		`[[mcpServers]]`,
		`name = "fs"`,
		`transport = "stdio"`,
		`command = "echo"`,
		``,
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(dir, config.Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	eng := agent.NewEngine(agent.Options{
		CWD:      dir,
		Model:    "m1",
		Provider: noopProvider{},
		Gate:     permission.NewGate(permission.Mode(cfg.PermissionMode), nil),
	})
	m := NewModel(eng, dir, nil)
	m.cfg = &cfg
	m.configPath = cfgPath
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// 1. /perm full_auto persists atomically with 0600, preserves other config fields, and survives reload.
	out := m.handleSlashCommand("/perm full_auto")
	if !out.handled || eng.PermissionMode() != permission.ModeFullAuto || m.cfg.PermissionMode != "full_auto" {
		t.Fatalf("unexpected /perm full_auto result: out=%+v mode=%s cfg=%q", out, eng.PermissionMode(), m.cfg.PermissionMode)
	}
	if !strings.Contains(out.notice, "saved to "+cfgPath) {
		t.Fatalf("expected save confirmation in notice, got %q", out.notice)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(cfgPath); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 config file mode, info=%v err=%v", info, err)
		}
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "${DEEPSEEK_API_KEY}") {
		t.Fatalf("expected raw env ref preserved in saved config, got:\n%s", string(raw))
	}
	reloaded, err := config.Load(dir, config.Overrides{ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.PermissionMode != "full_auto" || reloaded.DefaultProvider != "deepseek" || len(reloaded.MCPServers) != 1 || reloaded.MCPServers[0].Name != "fs" {
		t.Fatalf("unexpected reloaded config: %+v", reloaded)
	}

	// Ctrl+P -> '1' persists read_only; /perm ask from read_only still persists ask.
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	if eng.PermissionMode() != permission.ModeReadOnly {
		t.Fatalf("expected read_only after Ctrl+P + 1, got %s", eng.PermissionMode())
	}
	if saved, err := config.LoadConfigFile(cfgPath); err != nil || saved.PermissionMode != "read_only" {
		t.Fatalf("expected persisted read_only, got %+v err=%v", saved, err)
	}
	out = m.handleSlashCommand("/perm ask")
	if !out.handled || eng.PermissionMode() != permission.ModeAsk {
		t.Fatalf("expected /perm ask from read_only to succeed, out=%+v mode=%s", out, eng.PermissionMode())
	}
	if saved, err := config.LoadConfigFile(cfgPath); err != nil || saved.PermissionMode != "ask" {
		t.Fatalf("expected persisted ask, got %+v err=%v", saved, err)
	}

	// 2. /perm reset clears session grants without touching config.toml.
	eng.SetPermissionMode(permission.ModeFullAuto)
	m.handleSlashCommand("/perm reset")
	if saved, err := config.LoadConfigFile(cfgPath); err != nil || saved.PermissionMode != "ask" {
		t.Fatalf("expected /perm reset not to alter saved permissionMode 'ask', got %+v err=%v", saved, err)
	}

	// 3. WORKORCH_PERMISSION_MODE override hint shown when env differs, suppressed when alias matches.
	t.Setenv("WORKORCH_PERMISSION_MODE", "read_only")
	out = m.handleSlashCommand("/perm full_auto")
	if !strings.Contains(out.notice, "WORKORCH_PERMISSION_MODE=read_only will override on restart") {
		t.Fatalf("expected env override hint, got %q", out.notice)
	}
	t.Setenv("WORKORCH_PERMISSION_MODE", "full-auto")
	out = m.handleSlashCommand("/perm full_auto")
	if strings.Contains(out.notice, "override on restart") {
		t.Fatalf("did not expect env override hint for matching alias, got %q", out.notice)
	}
	t.Setenv("WORKORCH_PERMISSION_MODE", "")

	// 4. Corrupt config.toml still applies in-memory and reports session-only warning.
	badPath := filepath.Join(t.TempDir(), "bad.toml")
	if err := os.WriteFile(badPath, []byte("not = [valid toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.configPath = badPath
	out = m.handleSlashCommand("/perm read_only")
	if eng.PermissionMode() != permission.ModeReadOnly || !strings.Contains(out.notice, "session only; failed to save") {
		t.Fatalf("expected in-memory switch with save error notice, mode=%s notice=%q", eng.PermissionMode(), out.notice)
	}

	// 5. Unconfigured in-memory Model (configPath == "" && cfg == nil) must not create ~/.workorch/config.toml.
	memEng := agent.NewEngine(agent.Options{CWD: dir, Model: "m1", Provider: noopProvider{}})
	memModel := NewModel(memEng, dir, nil)
	memOut := memModel.handleSlashCommand("/perm full_auto")
	if memEng.PermissionMode() != permission.ModeFullAuto || strings.Contains(memOut.notice, "saved to") {
		t.Fatalf("expected in-memory only update for unconfigured model, mode=%s notice=%q", memEng.PermissionMode(), memOut.notice)
	}
	if _, err := os.Stat(filepath.Join(tmpHome, ".workorch", "config.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no config.toml created in temp HOME, err=%v", err)
	}
}

func TestTUIPermPersistInZeroConfigVendorEnvMode(t *testing.T) {
	for _, k := range []string{
		"WORKORCH_API_KEY", "WORKORCH_PROVIDER", "WORKORCH_BASE_URL",
		"WORKORCH_MODEL", "WORKORCH_PROVIDERS_JSON", "WORKORCH_PERMISSION_MODE",
		"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "DEEPSEEK_API_KEY", "GEMINI_API_KEY",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("WORKORCH_HOME", t.TempDir())
	t.Setenv("DEEPSEEK_API_KEY", "sk-ds-zero-cfg")

	dir := t.TempDir()
	cfg, err := config.Load(dir, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider.Type != "deepseek" || cfg.PermissionMode != "ask" {
		t.Fatalf("unexpected initial zero-config load: perm=%q prov=%+v", cfg.PermissionMode, cfg.Provider)
	}

	eng := agent.NewEngine(agent.Options{
		CWD:      dir,
		Model:    cfg.Provider.Model,
		Provider: noopProvider{},
		Gate:     permission.NewGate(permission.Mode(cfg.PermissionMode), nil),
	})
	m := NewModel(eng, dir, nil)
	m.cfg = &cfg
	m.configPath = cfg.ConfigFile
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	out := m.handleSlashCommand("/perm full_auto")
	if !out.handled || eng.PermissionMode() != permission.ModeFullAuto {
		t.Fatalf("expected /perm full_auto applied, out=%+v mode=%s", out, eng.PermissionMode())
	}

	// Simulated restart with DEEPSEEK_API_KEY keeps both full_auto and vendor auto-detect.
	reloaded, err := config.Load(dir, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.PermissionMode != "full_auto" || reloaded.Provider.Type != "deepseek" || reloaded.Provider.APIKey != "sk-ds-zero-cfg" {
		t.Fatalf("unexpected reloaded zero-config state: perm=%q prov=%+v", reloaded.PermissionMode, reloaded.Provider)
	}
	if rd := reloaded.CheckProviderReadiness(); !rd.Ready {
		t.Fatalf("expected reloaded config ready, got %+v", rd)
	}

	// Simulated restart without DEEPSEEK_API_KEY keeps full_auto and reports ReadinessNoConfig.
	t.Setenv("DEEPSEEK_API_KEY", "")
	reloaded2, err := config.Load(dir, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded2.PermissionMode != "full_auto" {
		t.Fatalf("expected permissionMode=full_auto retained, got %q", reloaded2.PermissionMode)
	}
	if rd := reloaded2.CheckProviderReadiness(); rd.Ready || rd.Reason != config.ReadinessNoConfig {
		t.Fatalf("expected ReadinessNoConfig without vendor key, got %+v", rd)
	}
}
