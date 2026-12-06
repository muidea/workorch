package ownerreadports

import (
	"context"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/recordpayload"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestOwnerReadCommandsCarryWorkspaceScopeInMagicEvent(t *testing.T) {
	const workspaceID = common.WorkspaceID("ws-scope-owner-read")
	const runID = common.RunID("run-scope-owner-read")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	tests := []struct {
		name            string
		topic           string
		wantRunID       string
		responsePayload map[string]any
		invoke          func(context.Context, magicevent.Hub) error
	}{
		{
			name:      "run get",
			topic:     runevents.TopicRunCommandGet,
			wantRunID: string(runID),
			responsePayload: map[string]any{
				recordpayload.PayloadKeyRun: &runmodel.Run{ID: runID, WorkspaceID: workspaceID},
			},
			invoke: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ReadRunByOwnerCommand(ctx, hub, runID)
				return err
			},
		},
		{
			name:      "decision ticket get",
			topic:     governanceevents.TopicDecisionCommandGetTicket,
			wantRunID: "",
			responsePayload: map[string]any{
				recordpayload.PayloadKeyTicket: &governancemodel.Ticket{ID: "ticket-scope-owner-read", WorkspaceID: workspaceID, RunID: runID},
			},
			invoke: func(ctx context.Context, hub magicevent.Hub) error {
				_, err := ReadDecisionTicketByOwnerCommand(ctx, hub, "ticket-scope-owner-read")
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rawHub := magicevent.NewHub(16)
			subscribeOwnerReadMagicResponse(t, rawHub, tt.topic, workspaceID, common.RunID(tt.wantRunID), tt.responsePayload)
			if err := tt.invoke(ctx, rawHub); err != nil {
				t.Fatalf("invoke err = %v", err)
			}
		})
	}
}

type stubPublisherGovernanceReadView struct {
	workorchprojectioncontract.GovernanceReadView
	listTicketsByRun   func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.GovernanceTicketRecord, error)
	getApproval        func(context.Context, common.WorkspaceID, common.ApprovalID) (workorchprojectioncontract.ApprovalRecord, error)
	listApprovalsByRun func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.ApprovalRecord, error)
}

func (s stubPublisherGovernanceReadView) ListTicketsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
	return s.listTicketsByRun(ctx, workspaceID, runID)
}

func (s stubPublisherGovernanceReadView) GetApproval(ctx context.Context, workspaceID common.WorkspaceID, approvalID common.ApprovalID) (workorchprojectioncontract.ApprovalRecord, error) {
	return s.getApproval(ctx, workspaceID, approvalID)
}

func (s stubPublisherGovernanceReadView) ListApprovalsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ApprovalRecord, error) {
	return s.listApprovalsByRun(ctx, workspaceID, runID)
}

func TestGovernanceOwnerReadCommandsCarryWorkspaceScope(t *testing.T) {
	const workspaceID = common.WorkspaceID("ws-scope-owner-read")
	const runID = common.RunID("run-scope-owner-read")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(context.Background()) })

	workorchdeps.RegisterGovernanceReadView(rawHub, stubPublisherGovernanceReadView{
		listTicketsByRun: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("ticket read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
		getApproval: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotApproval common.ApprovalID) (workorchprojectioncontract.ApprovalRecord, error) {
			if gotWorkspace != workspaceID || gotApproval != "approval-scope-owner-read" || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("approval read view = %q/%q scope=%q", gotWorkspace, gotApproval, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return workorchprojectioncontract.ApprovalRecord{ID: gotApproval, WorkspaceID: gotWorkspace, RunID: runID}, nil
		},
		listApprovalsByRun: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]workorchprojectioncontract.ApprovalRecord, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("approval list read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterGovernanceReadView(rawHub) })

	if _, err := ListDecisionTicketsByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListDecisionTicketsByRunOwnerCommand err = %v", err)
	}
	if _, err := ReadApprovalByOwnerCommand(ctx, rawHub, "approval-scope-owner-read"); err != nil {
		t.Fatalf("ReadApprovalByOwnerCommand err = %v", err)
	}
	if _, err := ListApprovalsByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListApprovalsByRunOwnerCommand err = %v", err)
	}
}

type stubPublisherResultReadView struct {
	workorchprojectioncontract.ResultReadView
	listResultsByRun   func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.ResultRecord, error)
	listArtifactsByRun func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.ArtifactRecord, error)
}

func (s stubPublisherResultReadView) ListResultsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ResultRecord, error) {
	return s.listResultsByRun(ctx, workspaceID, runID)
}

func (s stubPublisherResultReadView) ListArtifactsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ArtifactRecord, error) {
	return s.listArtifactsByRun(ctx, workspaceID, runID)
}

func TestResultOwnerReadCommandsCarryWorkspaceScope(t *testing.T) {
	const workspaceID = common.WorkspaceID("ws-scope-result-owner-read")
	const runID = common.RunID("run-scope-result-owner-read")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(context.Background()) })

	workorchdeps.RegisterResultReadView(rawHub, stubPublisherResultReadView{
		listResultsByRun: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]workorchprojectioncontract.ResultRecord, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("result read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
		listArtifactsByRun: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]workorchprojectioncontract.ArtifactRecord, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("artifact read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterResultReadView(rawHub) })

	if _, err := ListResultsByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListResultsByRunOwnerCommand err = %v", err)
	}
	if _, err := ListArtifactsByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListArtifactsByRunOwnerCommand err = %v", err)
	}
}

type stubPublisherOrchestratorReadView struct {
	workorchprojectioncontract.OrchestratorReadView
	listToolCalls             func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.ToolCallRecord, error)
	listPatches               func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.PatchRecord, error)
	listValidationResults     func(context.Context, common.WorkspaceID, common.RunID) ([]workorchprojectioncontract.ValidationResultRecord, error)
	listCoverageWorkItems     func(context.Context, common.WorkspaceID, common.RunID) ([]runtimecontract.CoverageWorkItem, error)
	listArtifactContinuations func(context.Context, common.WorkspaceID, common.RunID) ([]runtimecontract.ArtifactContinuation, error)
}

func (s stubPublisherOrchestratorReadView) ListToolCallsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ToolCallRecord, error) {
	return s.listToolCalls(ctx, workspaceID, runID)
}

func (s stubPublisherOrchestratorReadView) ListPatchesByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.PatchRecord, error) {
	return s.listPatches(ctx, workspaceID, runID)
}

func (s stubPublisherOrchestratorReadView) ListValidationResultsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ValidationResultRecord, error) {
	return s.listValidationResults(ctx, workspaceID, runID)
}

func (s stubPublisherOrchestratorReadView) ListCoverageWorkItemsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]runtimecontract.CoverageWorkItem, error) {
	return s.listCoverageWorkItems(ctx, workspaceID, runID)
}

func (s stubPublisherOrchestratorReadView) ListArtifactContinuationsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]runtimecontract.ArtifactContinuation, error) {
	return s.listArtifactContinuations(ctx, workspaceID, runID)
}

func TestOrchestratorOwnerReadCommandsCarryWorkspaceScope(t *testing.T) {
	const workspaceID = common.WorkspaceID("ws-scope-orchestrator-owner-read")
	const runID = common.RunID("run-scope-orchestrator-owner-read")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(context.Background()) })

	workorchdeps.RegisterOrchestratorReadView(rawHub, stubPublisherOrchestratorReadView{
		listToolCalls: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]workorchprojectioncontract.ToolCallRecord, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("tool calls read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
		listPatches: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]workorchprojectioncontract.PatchRecord, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("patches read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
		listValidationResults: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]workorchprojectioncontract.ValidationResultRecord, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("validation results read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
		listCoverageWorkItems: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]runtimecontract.CoverageWorkItem, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("coverage work items read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
		listArtifactContinuations: func(gotCtx context.Context, gotWorkspace common.WorkspaceID, gotRun common.RunID) ([]runtimecontract.ArtifactContinuation, error) {
			if gotWorkspace != workspaceID || gotRun != runID || common.RuntimeWorkspaceIDFromContext(gotCtx) != workspaceID {
				t.Fatalf("artifact continuations read view = %q/%q scope=%q", gotWorkspace, gotRun, common.RuntimeWorkspaceIDFromContext(gotCtx))
			}
			return nil, nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterOrchestratorReadView(rawHub) })

	if _, err := ListToolCallsByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListToolCallsByRunOwnerCommand err = %v", err)
	}
	if _, err := ListPatchesByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListPatchesByRunOwnerCommand err = %v", err)
	}
	if _, err := ListValidationResultsByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListValidationResultsByRunOwnerCommand err = %v", err)
	}
	if _, err := ListCoverageWorkItemsByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListCoverageWorkItemsByRunOwnerCommand err = %v", err)
	}
	if _, err := ListArtifactContinuationsByRunOwnerCommand(ctx, rawHub, runID); err != nil {
		t.Fatalf("ListArtifactContinuationsByRunOwnerCommand err = %v", err)
	}
}

func subscribeOwnerReadMagicResponse(t *testing.T, hub magicevent.Hub, topic string, workspaceID common.WorkspaceID, runID common.RunID, payload map[string]any) {
	t.Helper()
	destination, ok := ownerReadMagicDestination(topic)
	if !ok {
		return
	}
	observer := magicevent.NewSimpleObserver(destination, hub)
	observer.Subscribe(topic, func(ev magicevent.Event, result magicevent.Result) {
		if got := common.RuntimeWorkspaceIDFromContext(ev.Context()); got != workspaceID {
			t.Fatalf("magic command workspace context = %q, want %s", got, workspaceID)
		}
		switch topic {
		case runevents.TopicRunCommandGet:
			cmd, ok := ev.Data().(runevents.GetRunCommand)
			if !ok {
				t.Fatalf("run get command type = %T", ev.Data())
			}
			if cmd.WorkspaceID != workspaceID || cmd.RunID != runID {
				t.Fatalf("run get command = %+v, want %s/%s", cmd, workspaceID, runID)
			}
			result.Set(runevents.GetRunResult{Run: payload[recordpayload.PayloadKeyRun].(*runmodel.Run)}, nil)
		case governanceevents.TopicDecisionCommandGetTicket:
			cmd, ok := ev.Data().(governanceevents.GetTicketCommand)
			if !ok {
				t.Fatalf("ticket get command type = %T", ev.Data())
			}
			if cmd.WorkspaceID != workspaceID || cmd.TicketID == "" {
				t.Fatalf("ticket get command = %+v, want workspace %s", cmd, workspaceID)
			}
			result.Set(governanceevents.GetTicketResult{Ticket: payload[recordpayload.PayloadKeyTicket].(*governancemodel.Ticket)}, nil)
		default:
			t.Fatalf("unhandled magic owner read topic %s", topic)
		}
	})
}

func ownerReadMagicDestination(topic string) (string, bool) {
	switch topic {
	case runevents.TopicRunCommandGet:
		return runevents.CommandDestination, true
	case governanceevents.TopicDecisionCommandGetTicket:
		return governanceevents.CommandDestination, true
	default:
		return "", false
	}
}
