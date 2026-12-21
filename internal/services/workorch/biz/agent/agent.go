package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	backend "github.com/muidea/workorch/internal/pkg/workorchport"
)

type Agent struct {
	be     backend.Backend
	events chan Event

	mu               sync.Mutex
	closeOnce        sync.Once
	notifiedDecision string
	notifiedApproval string
	lastResult       RunCompletedInfo
}

type Event struct {
	Type         EventType
	RunCreated   *RunCreatedInfo
	Decision     *DecisionInfo
	Approval     *ApprovalInfo
	RunCompleted *RunCompletedInfo
	Error        error
}

type EventType string

const (
	EventRunCreated   EventType = "run_created"
	EventDecision     EventType = "decision"
	EventApproval     EventType = "approval"
	EventRunCompleted EventType = "run_completed"
	EventRunFailed    EventType = "run_failed"
	EventCancelled    EventType = "cancelled"
	EventProgress     EventType = "progress"
)

type DecisionInfo struct {
	TicketID    string
	Question    string
	Reason      string
	WorkspaceID string
	RunID       string
}

type ApprovalInfo struct {
	ApprovalID  string
	Reason      string
	Action      string
	Context     workorcheventpayload.Payload
	WorkspaceID string
	RunID       string
}

type RunCreatedInfo struct {
	RunID       string
	WorkspaceID string
}

type RunCompletedInfo struct {
	RunID        string
	Summary      string
	Sources      []string
	DoDSatisfied bool
	StepCount    int
	Outputs      []StepOutput
}

type StepOutput struct {
	Kind    string
	Summary string
}

func NewWithBackend(be backend.Backend) *Agent {
	return &Agent{be: be, events: make(chan Event, 64)}
}

func (a *Agent) Events() <-chan Event { return a.events }

func (a *Agent) Send(evt Event) {
	select {
	case a.events <- evt:
	default:
	}
}

func (a *Agent) Close() {
	a.closeOnce.Do(func() {})
}

func (a *Agent) RunWithBackend(ctx context.Context, workspaceID string, goalText string) error {
	defer close(a.events)
	return fmt.Errorf("%w: Goal-first agent 执行已退休，请通过 Web 完成规格创作、审查与确认，再显式提交工作空间执行意图", common.ErrConflict)
}

func (a *Agent) ResolveDecision(ctx context.Context, workspaceID string, ticketID string, resolutionType string, note string) error {
	if a.be == nil {
		return fmt.Errorf("agent backend is required")
	}
	wsID := common.WorkspaceID(strings.TrimSpace(workspaceID))
	if wsID == "" {
		return fmt.Errorf("workspace is required")
	}
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, wsID)
	_, err := a.be.Decision().Resolve(ctx, backend.ResolveDecisionRequest{
		WorkspaceID:    wsID,
		TicketID:       common.TicketID(ticketID),
		ResolutionType: resolutionType,
		Payload:        workorcheventpayload.New(workorcheventpayload.StringField("note", note)),
	})
	return err
}

func (a *Agent) ResolveApproval(ctx context.Context, workspaceID string, approvalID string, approved bool) error {
	if a.be == nil {
		return fmt.Errorf("agent backend is required")
	}
	wsID := common.WorkspaceID(strings.TrimSpace(workspaceID))
	if wsID == "" {
		return fmt.Errorf("workspace is required")
	}
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, wsID)
	if approved {
		_, err := a.be.Approval().Approve(ctx, wsID, common.ApprovalID(approvalID), workorcheventpayload.Payload{})
		return err
	}
	_, err := a.be.Approval().Reject(ctx, wsID, common.ApprovalID(approvalID), workorcheventpayload.Payload{})
	return err
}

func firstString(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := payload[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
