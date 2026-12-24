package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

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
	eng := agent.NewEngine(agent.Options{CWD: t.TempDir(), Model: "m1", Provider: noopProvider{}})
	cleaned := false
	m := NewModel(eng, t.TempDir(), func() { cleaned = true })

	if out := m.handleSlashCommand("/plan"); !out.handled || eng.Mode() != "plan" {
		t.Fatalf("/plan failed: %+v mode=%s", out, eng.Mode())
	}
	if out := m.handleSlashCommand("/build"); !out.handled || eng.Mode() != "build" {
		t.Fatalf("/build failed: %+v mode=%s", out, eng.Mode())
	}
	if out := m.handleSlashCommand("/mode full_auto"); !out.handled || eng.PermissionMode() != permission.ModeFullAuto {
		t.Fatalf("/mode failed: %+v perm=%s", out, eng.PermissionMode())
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

func TestTerminalApproverInlineKeys(t *testing.T) {
	eng := agent.NewEngine(agent.Options{CWD: t.TempDir(), Provider: noopProvider{}})
	m := NewModel(eng, t.TempDir(), nil)

	msgCh := make(chan any, 2)
	ap := NewTerminalApprover(func(msg any) { msgCh <- msg })

	resCh := make(chan permission.ApprovalResponse, 1)
	go func() {
		r, _ := ap.Approve(context.Background(), permission.ApprovalRequest{ToolName: "edit_file", Summary: "edit a.go", RiskLevel: "low"})
		resCh <- r
	}()

	prompt := <-msgCh
	m.Update(prompt)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})

	select {
	case resp := <-resCh:
		if resp.Decision != permission.DecisionAllowSession {
			t.Fatalf("expected allow_session on 'a', got %+v", resp)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for approval response")
	}
}

func TestResumeHistoryAndAltEnterNewline(t *testing.T) {
	eng := agent.NewEngine(agent.Options{
		CWD:      t.TempDir(),
		Model:    "m1",
		Provider: noopProvider{},
		InitialState: &session.ReplayedState{
			ActiveMessages: []llm.Message{
				llm.TextMessage(llm.RoleUser, "previous question"),
				llm.TextMessage(llm.RoleAssistant, "previous answer"),
			},
		},
	})
	m := NewModel(eng, t.TempDir(), nil)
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
