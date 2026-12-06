package governanceports

import (
	"context"
	"errors"
	"testing"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func TestResolveDecisionViewRejectsNonCanonicalOpenResourceWithoutMutation(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	testHub.subscribeCanonicalGovernance(governanceCanonicalFixture{
		WorkspaceID: "ws-decision-stale", RunID: "run-decision-stale", RunState: common.RunStateBlockedOnDecision, BlockingTicketID: "ticket-canonical",
	})
	testHub.subscribeDecision(governanceevents.TopicDecisionCommandGetTicket, func(any) any {
		return governanceevents.GetTicketResult{Ticket: &governancemodel.Ticket{
			ID: "ticket-extra", WorkspaceID: "ws-decision-stale", RunID: "run-decision-stale", State: common.DecisionTicketStateOpen,
		}}
	})
	mutationCount := 0
	testHub.subscribeDecision(governanceevents.TopicDecisionCommandEnsureResolved, func(any) any {
		mutationCount++
		return governanceevents.EnsureResolvedResult{}
	})

	_, err := ResolveDecisionView(context.Background(), testHub.rawHub, nil, "ticket-extra", appmodelcore.ResolveDecisionCommand{
		ResolutionType:    "provide_missing_info",
		ResolutionPayload: mustGovernancePayload(t, map[string]any{"answer": "continue"}),
	}, "ws-decision-stale")
	if !errors.Is(err, common.ErrConflict) {
		t.Fatalf("ResolveDecisionView err = %v, want typed conflict", err)
	}
	if mutationCount != 0 {
		t.Fatalf("non-canonical open Decision produced %d mutations, want zero", mutationCount)
	}
}

func TestResolveApprovalViewRejectsNonCanonicalPendingResourceWithoutMutation(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	testHub.subscribeCanonicalGovernance(governanceCanonicalFixture{
		WorkspaceID: "ws-approval-stale", RunID: "run-approval-stale", RunState: common.RunStateBlockedOnApproval, BlockingApprovalID: "approval-canonical",
	})
	testHub.readView().listApprovalsByWS = func(context.Context, common.WorkspaceID) ([]workorchprojectioncontract.ApprovalRecord, error) {
		return approvalRecordsForTest([]*governancemodel.Approval{{
			ID: "approval-extra", WorkspaceID: "ws-approval-stale", RunID: "run-approval-stale", State: common.ApprovalStatePending,
		}}), nil
	}
	mutationCount := 0
	testHub.subscribeApproval(governanceevents.TopicApprovalCommandEnsureApproved, func(any) approvalTestCommandResult {
		mutationCount++
		return approvalTestCommandResult{}
	})

	_, err := ResolveApprovalView(context.Background(), testHub.rawHub, nil, "approval-extra", "approve", "ws-approval-stale")
	if !errors.Is(err, common.ErrConflict) {
		t.Fatalf("ResolveApprovalView err = %v, want typed conflict", err)
	}
	if mutationCount != 0 {
		t.Fatalf("non-canonical pending Approval produced %d mutations, want zero", mutationCount)
	}
}

func TestResolveDecisionViewRejectsTypedDefinitionClarification(t *testing.T) {
	tests := []struct {
		name  string
		class governancemodel.DefinitionClarificationClass
	}{
		{name: "runtime", class: governancemodel.DefinitionClarificationRuntime},
		{name: "workspace", class: governancemodel.DefinitionClarificationWorkspacePreSeal},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			testHub := newGovernanceMagicTestHub(t)
			ticket := governancemodel.Ticket{DefinitionClarification: &governancemodel.DefinitionClarificationBinding{Class: tc.class}}
			ticket.ID = "ticket-definition"
			ticket.WorkspaceID = "ws-definition"
			ticket.RunID = "run-definition"
			ticket.State = common.DecisionTicketStateOpen
			testHub.subscribeDecision(governanceevents.TopicDecisionCommandGetTicket, func(any) any {
				return governanceevents.GetTicketResult{Ticket: &ticket}
			})
			mutationCount := 0
			testHub.subscribeDecision(governanceevents.TopicDecisionCommandEnsureResolved, func(any) any {
				mutationCount++
				return governanceevents.EnsureResolvedResult{}
			})

			_, err := ResolveDecisionView(context.Background(), testHub.rawHub, nil, ticket.ID, appmodelcore.ResolveDecisionCommand{
				ResolutionType:    "provide_missing_info",
				ResolutionPayload: mustGovernancePayload(t, map[string]any{"answer": "continue"}),
			}, ticket.WorkspaceID)
			if !errors.Is(err, common.ErrConflict) {
				t.Fatalf("ResolveDecisionView err = %v, want dedicated-definition conflict", err)
			}
			if mutationCount != 0 {
				t.Fatalf("definition ticket produced %d generic mutations, want zero", mutationCount)
			}
		})
	}
}

func TestDefinitionDecisionUsesDedicatedAdmissionRequiresCurrentTypedBinding(t *testing.T) {
	if definitionDecisionUsesDedicatedAdmission(&governancemodel.Ticket{DecisionKind: "runtime_definition_clarification", FailureClass: "definition_admission"}) {
		t.Fatal("text fields recreated a retired Definition-classification compatibility path")
	}
	if !definitionDecisionUsesDedicatedAdmission(&governancemodel.Ticket{DefinitionClarification: &governancemodel.DefinitionClarificationBinding{Class: governancemodel.DefinitionClarificationRuntime}}) {
		t.Fatal("current typed Definition binding was not recognized")
	}
}

func TestBatchResolveDecisionViewsPreflightsAllTargetsBeforeMutation(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	testHub.subscribeCanonicalGovernance(
		governanceCanonicalFixture{WorkspaceID: "ws-batch-valid", RunID: "run-batch-valid", RunState: common.RunStateBlockedOnDecision, BlockingTicketID: "ticket-batch-valid"},
		governanceCanonicalFixture{WorkspaceID: "ws-batch-stale", RunID: "run-batch-stale", RunState: common.RunStateBlockedOnDecision, BlockingTicketID: "ticket-other"},
	)
	testHub.subscribeDecision(governanceevents.TopicDecisionCommandGetTicket, func(data any) any {
		cmd := data.(governanceevents.GetTicketCommand)
		switch cmd.TicketID {
		case "ticket-batch-valid":
			return governanceevents.GetTicketResult{Ticket: &governancemodel.Ticket{ID: cmd.TicketID, WorkspaceID: "ws-batch-valid", RunID: "run-batch-valid", State: common.DecisionTicketStateOpen}}
		case "ticket-batch-stale":
			return governanceevents.GetTicketResult{Ticket: &governancemodel.Ticket{ID: cmd.TicketID, WorkspaceID: "ws-batch-stale", RunID: "run-batch-stale", State: common.DecisionTicketStateOpen}}
		default:
			t.Fatalf("unexpected ticket read %q", cmd.TicketID)
			return nil
		}
	})
	mutationCount := 0
	testHub.subscribeDecision(governanceevents.TopicDecisionCommandEnsureResolved, func(any) any {
		mutationCount++
		return governanceevents.EnsureResolvedResult{}
	})

	_, err := BatchResolveDecisionViews(context.Background(), testHub.rawHub, nil, appmodelcore.BatchResolveDecisionCommand{
		TicketIDs:         []string{"ticket-batch-valid", "ticket-batch-stale"},
		ResolutionType:    "provide_missing_info",
		ResolutionPayload: mustGovernancePayload(t, map[string]any{"answer": "continue"}),
	}, "")
	if !errors.Is(err, common.ErrConflict) {
		t.Fatalf("BatchResolveDecisionViews err = %v, want typed conflict", err)
	}
	if mutationCount != 0 {
		t.Fatalf("failed Decision batch produced %d mutations, want zero", mutationCount)
	}
}

func TestBatchResolveDecisionViewsRejectsDefinitionTicketBeforeMutation(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	testHub.subscribeCanonicalGovernance(governanceCanonicalFixture{
		WorkspaceID: "ws-definition-batch-valid", RunID: "run-definition-batch-valid", RunState: common.RunStateBlockedOnDecision, BlockingTicketID: "ticket-definition-batch-valid",
	})
	testHub.subscribeDecision(governanceevents.TopicDecisionCommandGetTicket, func(data any) any {
		cmd := data.(governanceevents.GetTicketCommand)
		if cmd.TicketID == "ticket-definition-batch-valid" {
			return governanceevents.GetTicketResult{Ticket: &governancemodel.Ticket{ID: cmd.TicketID, WorkspaceID: "ws-definition-batch-valid", RunID: "run-definition-batch-valid", State: common.DecisionTicketStateOpen}}
		}
		return governanceevents.GetTicketResult{Ticket: &governancemodel.Ticket{
			ID: cmd.TicketID, WorkspaceID: "ws-definition-batch", RunID: "run-definition-batch", State: common.DecisionTicketStateOpen,
			DecisionKind: "runtime_definition_clarification", DefinitionClarification: &governancemodel.DefinitionClarificationBinding{Class: governancemodel.DefinitionClarificationRuntime},
		}}
	})
	mutationCount := 0
	testHub.subscribeDecision(governanceevents.TopicDecisionCommandEnsureResolved, func(any) any {
		mutationCount++
		return governanceevents.EnsureResolvedResult{}
	})

	_, err := BatchResolveDecisionViews(context.Background(), testHub.rawHub, nil, appmodelcore.BatchResolveDecisionCommand{
		TicketIDs:         []string{"ticket-definition-batch-valid", "ticket-definition-batch"},
		ResolutionType:    "provide_missing_info",
		ResolutionPayload: mustGovernancePayload(t, map[string]any{"answer": "continue"}),
	}, "")
	if !errors.Is(err, common.ErrConflict) {
		t.Fatalf("BatchResolveDecisionViews err = %v, want dedicated-definition conflict", err)
	}
	if mutationCount != 0 {
		t.Fatalf("definition Decision batch produced %d mutations, want zero", mutationCount)
	}
}

func TestBatchResolveApprovalViewsPreflightsAllTargetsBeforeMutation(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	testHub.subscribeCanonicalGovernance(
		governanceCanonicalFixture{WorkspaceID: "ws-approval-batch-valid", RunID: "run-approval-batch-valid", RunState: common.RunStateBlockedOnApproval, BlockingApprovalID: "approval-batch-valid"},
		governanceCanonicalFixture{WorkspaceID: "ws-approval-batch-stale", RunID: "run-approval-batch-stale", RunState: common.RunStateBlockedOnApproval, BlockingApprovalID: "approval-other"},
	)
	testHub.readView().listApprovals = func(context.Context) ([]workorchprojectioncontract.ApprovalRecord, error) {
		return approvalRecordsForTest([]*governancemodel.Approval{
			{ID: "approval-batch-valid", WorkspaceID: "ws-approval-batch-valid", RunID: "run-approval-batch-valid", State: common.ApprovalStatePending},
			{ID: "approval-batch-stale", WorkspaceID: "ws-approval-batch-stale", RunID: "run-approval-batch-stale", State: common.ApprovalStatePending},
		}), nil
	}
	mutationCount := 0
	testHub.subscribeApproval(governanceevents.TopicApprovalCommandEnsureApproved, func(any) approvalTestCommandResult {
		mutationCount++
		return approvalTestCommandResult{}
	})

	_, err := BatchResolveApprovalViews(context.Background(), testHub.rawHub, nil, appmodelcore.BatchResolveApprovalCommand{
		ApprovalIDs: []string{"approval-batch-valid", "approval-batch-stale"}, Action: "approve",
	}, "")
	if !errors.Is(err, common.ErrConflict) {
		t.Fatalf("BatchResolveApprovalViews err = %v, want typed conflict", err)
	}
	if mutationCount != 0 {
		t.Fatalf("failed Approval batch produced %d mutations, want zero", mutationCount)
	}
}
