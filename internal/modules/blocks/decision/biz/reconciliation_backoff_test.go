package decision

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	decisioncontracts "github.com/muidea/workorch/internal/modules/blocks/decision/biz/contracts"
	decisioncommon "github.com/muidea/workorch/internal/modules/blocks/decision/pkg/common"
	decisionevents "github.com/muidea/workorch/internal/modules/blocks/decision/pkg/events"
	decisionmodel "github.com/muidea/workorch/internal/modules/blocks/decision/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestDecisionReconciliationBackoffDurationAndIsolation(t *testing.T) {
	want := []time.Duration{
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
		32 * time.Second,
		60 * time.Second,
		60 * time.Second,
	}
	for i, w := range want {
		if got := decisionReconcileBackoffDuration(i + 1); got != w {
			t.Fatalf("failures=%d duration=%v, want %v", i+1, got, w)
		}
	}

	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(ctx) })
	repos := memory.NewDecisionOwnerRepositorySet()
	owner, err := New(rawHub, nil, Dependencies{OwnerRepositories: decisionBizTestOwnerRepositories(repos.Tickets, repos.Resolutions, repos.WorkspaceDeletions), EventHub: rawHub})
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Teardown(ctx) })

	var failingCalls, healthyCalls atomic.Int64
	allowFailingCommit := atomic.Bool{}
	obs := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, rawHub)
	obs.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket, func(ev magicevent.Event, result magicevent.Result) {
		cmd := ev.Data().(orchestratorevents.CommitRuntimeGovernanceTicketResolutionCommand)
		if cmd.TicketID == "ticket-failing" {
			failingCalls.Add(1)
			if !allowFailingCommit.Load() {
				result.Set(nil, nil) // simulate deterministic invalid/invariant failure
				return
			}
		} else {
			healthyCalls.Add(1)
		}
		result.Set(orchestratorevents.CommitRuntimeGovernanceResolutionResult{
			WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, ResolutionID: cmd.ResolutionID,
			Disposition:         orchestratorevents.RuntimeGovernanceResolutionDispositionCommitted,
			StateRevision:       2,
			EvidenceRevision:    "ev-2",
			AuthoritySnapshotID: "auth-" + string(cmd.TicketID),
			State:               runtimecontract.ConvergenceStateNeedStateChange,
		}, nil)
	})
	obs.Subscribe(orchestratorevents.TopicOrchestratorCommandRecordDecisionEvidence, func(ev magicevent.Event, result magicevent.Result) {
		cmd := ev.Data().(orchestratorevents.RecordDecisionEvidenceCommand)
		result.Set(orchestratorevents.RecordDecisionEvidenceResult{EvidenceRecordID: cmd.EvidenceRecordID}, nil)
	})

	wsID := common.WorkspaceID("ws-dec-backoff")
	runID := common.RunID("run-dec-backoff")
	bound := common.ContextWithRuntimeWorkspaceID(ctx, wsID)
	seedPendingTicketProposal := func(id common.TicketID) {
		ticket := &decisionmodel.Ticket{
			ID:                             id,
			WorkspaceID:                    wsID,
			RunID:                          runID,
			StepID:                         common.StepID("runtime/dispatch-" + string(id)),
			DecisionKind:                   "runtime_governance",
			AllowedRecoveryActions:         []string{decisioncommon.ResolutionTypeRejectCurrentPath},
			Question:                       "need info",
			Reason:                         "missing info",
			State:                          common.DecisionTicketStateOpen,
			CreatedNotificationPublishedAt: "2026-11-30T00:00:00Z",
		}
		if err := repos.Tickets.Create(bound, ticket); err != nil {
			t.Fatal(err)
		}
		if _, _, err := owner.service.EnsureRuntimeGovernanceResolutionProposal(bound, decisioncontracts.ResolveTicketCommand{
			ResolutionID: common.ResolutionID("res-" + string(id)),
			TicketID:     id,
			WorkspaceID:  wsID,
			RunID:        runID,
			StepID:       common.StepID("runtime/dispatch-" + string(id)),
			Type:         decisioncommon.ResolutionTypeRejectCurrentPath,
			Payload:      workorcheventpayload.New(workorcheventpayload.StringField("summary", "reject")),
		}); err != nil {
			t.Fatal(err)
		}
	}

	seedPendingTicketProposal("ticket-failing")
	seedPendingTicketProposal("ticket-healthy")

	_ = owner.reconcileRuntimeGovernanceProposalsWithBackoff(ctx, true)
	if failingCalls.Load() != 1 || healthyCalls.Load() != 1 {
		t.Fatalf("pass 1 calls failing=%d healthy=%d, want 1/1", failingCalls.Load(), healthyCalls.Load())
	}

	_ = owner.reconcileRuntimeGovernanceProposalsWithBackoff(ctx, true)
	if failingCalls.Load() != 1 {
		t.Fatalf("backed-off ticket retried immediately: calls=%d, want 1", failingCalls.Load())
	}

	seedPendingTicketProposal("ticket-healthy-2")
	_ = owner.reconcileRuntimeGovernanceProposalsWithBackoff(ctx, true)
	if failingCalls.Load() != 1 || healthyCalls.Load() != 2 {
		t.Fatalf("pass 3 calls failing=%d healthy=%d, want 1/2", failingCalls.Load(), healthyCalls.Load())
	}

	if err := owner.ReconcileRuntimeGovernanceProposals(ctx); err == nil {
		t.Fatal("expected explicit ReconcileRuntimeGovernanceProposals to fail before allowFailingCommit")
	}
	if failingCalls.Load() != 2 {
		t.Fatalf("explicit reconcile did not bypass backoff: calls=%d, want 2", failingCalls.Load())
	}

	allowFailingCommit.Store(true)
	_, err = owner.executeEnsureResolvedCommand(bound, decisionevents.EnsureResolvedCommand{
		ResolutionID: common.ResolutionID("res-ticket-failing"),
		TicketID:     "ticket-failing",
		WorkspaceID:  wsID,
		RunID:        runID,
		StepID:       common.StepID("runtime/dispatch-ticket-failing"),
		DecisionKind: "runtime_governance",
		Type:         decisioncommon.ResolutionTypeRejectCurrentPath,
		Payload:      workorcheventpayload.New(workorcheventpayload.StringField("summary", "reject")).Fields,
	})
	if err != nil {
		t.Fatalf("explicit ticket resolution failed: %v", err)
	}
	if !owner.reconcileBackoffDue(decisionReconcileBackoffKey(wsID, runID, "ticket-failing"), time.Now()) {
		t.Fatal("expected backoff to be cleared after explicit resolution")
	}
}
