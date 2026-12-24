package tui

import (
	"context"

	"github.com/muidea/workorch/internal/permission"
)

type pendingApproval struct {
	req   permission.ApprovalRequest
	reply chan permission.ApprovalResponse
}

// TerminalApprover implements permission.Approver by delivering approval requests
// to the active Bubbletea TUI model and blocking until the user presses y / a / n.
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
