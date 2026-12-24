package tui

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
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

	// 4. Bare /perm and bare /mode open the picker.
	if out := m.handleSlashCommand("/perm"); !out.handled || !m.permPickerOpen {
		t.Fatalf("expected bare /perm to open picker, out=%+v open=%v", out, m.permPickerOpen)
	}
	m.permPickerOpen = false
	if out := m.handleSlashCommand("/mode"); !out.handled || !m.permPickerOpen {
		t.Fatalf("expected bare /mode to open picker, out=%+v open=%v", out, m.permPickerOpen)
	}
	m.permPickerOpen = false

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

	// 6. /perm and /mode argument completion executes immediately on Enter.
	m.input.SetValue("/perm fu")
	m.updateCompletion()
	if m.completion.kind != completionPermArg || len(m.completion.items) != 1 || m.completion.items[0].Label != "full_auto" {
		t.Fatalf("unexpected /perm arg completion: %+v", m.completion)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if eng.PermissionMode() != permission.ModeFullAuto {
		t.Fatalf("expected Enter on /perm arg completion to set full_auto, got %s", eng.PermissionMode())
	}

	m.input.SetValue("/mode r")
	m.updateCompletion()
	if m.completion.kind != completionPermArg || len(m.completion.items) != 2 {
		t.Fatalf("expected 2 matches (read_only, reset) for /mode r, got %+v", m.completion)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if eng.PermissionMode() != permission.ModeReadOnly {
		t.Fatalf("expected Enter on /mode r completion to set read_only, got %s", eng.PermissionMode())
	}
}

type allowSessionApprover struct{}

func (allowSessionApprover) Approve(context.Context, permission.ApprovalRequest) (permission.ApprovalResponse, error) {
	return permission.ApprovalResponse{Decision: permission.DecisionAllowSession}, nil
}
