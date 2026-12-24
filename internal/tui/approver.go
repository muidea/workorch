package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"

	"github.com/muidea/workorch/internal/permission"
)

type pendingApproval struct {
	req        permission.ApprovalRequest
	reply      chan permission.ApprovalResponse
	diffScroll int
	feedback   bool
}

// TerminalApprover implements permission.Approver by delivering approval requests
// to the active Bubbletea TUI model and blocking until the user presses y / a / n / r.
type TerminalApprover struct {
	send func(msg any)
}

// NewTerminalApprover creates an approver bound to a Bubbletea message sender (typically program.Send).
func NewTerminalApprover(send func(msg any)) *TerminalApprover {
	return &TerminalApprover{send: send}
}

// SetSender wires the message sender after tea.NewProgram is constructed.
func (a *TerminalApprover) SetSender(send func(msg any)) {
	a.send = send
}

func (a *TerminalApprover) Approve(ctx context.Context, req permission.ApprovalRequest) (permission.ApprovalResponse, error) {
	if a.send == nil {
		return permission.ApprovalResponse{Decision: permission.DecisionDeny, Reason: "tui approver not connected"}, nil
	}
	pa := pendingApproval{
		req:   req,
		reply: make(chan permission.ApprovalResponse, 1),
	}
	a.send(approvalPromptMsg{pending: pa})

	select {
	case resp := <-pa.reply:
		return resp, nil
	case <-ctx.Done():
		a.send(approvalClearMsg{})
		return permission.ApprovalResponse{Decision: permission.DecisionDeny, Reason: "cancelled"}, ctx.Err()
	}
}

type approvalPromptMsg struct {
	pending pendingApproval
}

type approvalClearMsg struct{}

func newFeedbackInput() textinput.Model {
	ti := textinput.New()
	ti.Placeholder = "Tell the agent why you denied and what to do instead..."
	ti.CharLimit = 512
	ti.PromptStyle = lipgloss.NewStyle().Foreground(colorUserBar)
	ti.TextStyle = lipgloss.NewStyle()
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(colorMuted)
	return ti
}

// pendingApprovalText returns the full (unscrolled) text of the pending
// approval request for copying to the clipboard.
func (m *Model) pendingApprovalText() string {
	if m.pending == nil {
		return ""
	}
	risk := m.pending.req.RiskLevel
	if risk == "" {
		risk = "medium"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Approval [%s] %s: %s", risk, m.pending.req.ToolName, m.pending.req.Summary)
	if diff := strings.TrimSuffix(m.pending.req.DiffPreview, "\n"); diff != "" {
		b.WriteByte('\n')
		b.WriteString(diff)
	}
	return b.String()
}

func (m *Model) renderApprovalBox(width int) string {
	if m.pending == nil {
		return ""
	}
	boxW := max(14, width-2) // +2 border = width
	innerW := max(10, boxW-2)
	maxDiffLines := responsiveOverlayRows(m.height)
	var b strings.Builder
	risk := m.pending.req.RiskLevel
	if risk == "" {
		risk = "medium"
	}
	title := fmt.Sprintf("Approval [%s] %s: %s", risk, m.pending.req.ToolName, m.pending.req.Summary)
	b.WriteString(fitSingleLine(title, innerW))

	if m.pending.req.DiffPreview != "" {
		lines := strings.Split(strings.TrimSuffix(m.pending.req.DiffPreview, "\n"), "\n")
		maxOffset := max(0, len(lines)-maxDiffLines)
		if m.pending.diffScroll > maxOffset {
			m.pending.diffScroll = maxOffset
		}
		if m.pending.diffScroll < 0 {
			m.pending.diffScroll = 0
		}
		end := min(len(lines), m.pending.diffScroll+maxDiffLines)
		visible := make([]string, 0, end-m.pending.diffScroll)
		for _, dl := range lines[m.pending.diffScroll:end] {
			visible = append(visible, fitSingleLine(dl, innerW))
		}
		b.WriteByte('\n')
		b.WriteString(renderDiffLines(visible))
		if len(lines) > maxDiffLines {
			b.WriteByte('\n')
			meta := fmt.Sprintf("diff %d-%d/%d (j/k scroll)", m.pending.diffScroll+1, end, len(lines))
			b.WriteString(hintStyle.Render(fitSingleLine(meta, innerW)))
		}
	}

	b.WriteByte('\n')
	if m.pending.feedback {
		b.WriteString(hintStyle.Render(fitSingleLine("Feedback (Enter deny, Esc back):", innerW)))
		b.WriteByte('\n')
		m.feedbackInput.Width = max(8, innerW-4)
		b.WriteString(m.feedbackInput.View())
	} else {
		actions := "[y] Allow once  [a] Session  [n] Deny  [r] Feedback"
		if innerW < 48 {
			actions = "[y] Once [a] Sess [n] Deny [r] Note"
		}
		b.WriteString(hintStyle.Render(fitSingleLine(actions, innerW)))
	}
	return approvalBoxStyle.Width(boxW).Render(b.String())
}
