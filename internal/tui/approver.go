package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"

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
	return ti
}

func (m *Model) renderApprovalBox(width int) string {
	if m.pending == nil {
		return ""
	}
	const maxDiffLines = 10
	var b strings.Builder
	risk := m.pending.req.RiskLevel
	if risk == "" {
		risk = "medium"
	}
	fmt.Fprintf(&b, "Approval required [%s] %s: %s", risk, m.pending.req.ToolName, m.pending.req.Summary)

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
		b.WriteByte('\n')
		b.WriteString(renderDiffLines(lines[m.pending.diffScroll:end]))
		if len(lines) > maxDiffLines {
			fmt.Fprintf(&b, "\n%s", hintStyle.Render(fmt.Sprintf("  diff lines %d-%d of %d (j/k or PgUp/PgDn to scroll)", m.pending.diffScroll+1, end, len(lines))))
		}
	}

	b.WriteByte('\n')
	if m.pending.feedback {
		b.WriteString(hintStyle.Render("Feedback (Enter to deny with reason, Esc to cancel):"))
		b.WriteByte('\n')
		m.feedbackInput.Width = max(20, width-8)
		b.WriteString(m.feedbackInput.View())
	} else {
		b.WriteString(hintStyle.Render("[y] Allow once   [a] Allow session   [n] Deny   [r] Deny with feedback"))
	}
	return approvalBoxStyle.Width(max(20, width-2)).Render(b.String())
}
