package governance

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestApprovalReconciliationBackoffDurationAndIsolation(t *testing.T) {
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
		if got := approvalReconcileBackoffDuration(i + 1); got != w {
			t.Fatalf("failures=%d duration=%v, want %v", i+1, got, w)
		}
	}

	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(ctx) })
	repos := memory.NewApprovalOwnerRepositorySet()
	owner := startApprovalBizForGovernanceTest(t, rawHub, repos.Approvals)

	deliveryValid := atomic.Bool{}
	deliveryValid.Store(true)
	subscribeApprovalDeliveryResults(t, rawHub, &deliveryValid, &deliveryValid)
	var failingCalls, healthyCalls atomic.Int64
	allowFailingCommit := atomic.Bool{}
	obs := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, rawHub)
	obs.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceApproval, func(ev magicevent.Event, result magicevent.Result) {
		cmd := ev.Data().(orchestratorevents.CommitRuntimeGovernanceApprovalResolutionCommand)
		if cmd.ApprovalID == "approval-failing" {
			failingCalls.Add(1)
			if !allowFailingCommit.Load() {
				result.Set(nil, nil) // simulate deterministic invalid/invariant rejection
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
			AuthoritySnapshotID: "auth-" + string(cmd.ApprovalID),
			State:               runtimecontract.ConvergenceStateNeedStateChange,
		}, nil)
	})
	t.Cleanup(func() { obs.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceApproval) })

	wsID := common.WorkspaceID("ws-backoff")
	runID := common.RunID("run-backoff")
	seedPendingProposal := func(id common.ApprovalID) {
		open := governanceevents.OpenRuntimeApprovalRequestCommand{
			ApprovalID: id, WorkspaceID: wsID, RunID: runID,
			DispatchID: "dispatch-" + string(id), AuthoritySnapshotID: "auth-" + string(id),
			DependencyKind: string(runtimecontract.GovernanceApproval), SubjectRef: "target.txt",
			Reason: "test approval", RequestedAction: "file/write", RiskLevel: "high",
			AuthorizationContext: workorcheventpayload.New(workorcheventpayload.StringField("targetRef", "target.txt")).Fields,
		}
		if err := approvalCommandError(rawHub, runtimecontract.RuntimeModuleOrchestrator, governanceevents.TopicOpenRuntimeApprovalRequest, open); err != nil {
			t.Fatal(err)
		}
		bound := common.ContextWithRuntimeWorkspaceID(ctx, wsID)
		item, err := repos.Approvals.GetScoped(bound, wsID, runID, id)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = owner.approvalService.EnsureResolutionProposal(bound, resolveApprovalContract(governanceevents.ResolveApprovalCommand(humanApprovalResolution(id, wsID, runID))), common.ApprovalStateApproved)
		if err != nil {
			t.Fatal(err)
		}
		_ = item
	}

	seedPendingProposal("approval-failing")
	seedPendingProposal("approval-healthy")

	// First background pass executes both failing and healthy items.
	_ = owner.reconcileApprovalDeliveriesWithBackoff(ctx, true)
	if failingCalls.Load() != 1 || healthyCalls.Load() != 1 {
		t.Fatalf("pass 1 calls failing=%d healthy=%d, want 1/1", failingCalls.Load(), healthyCalls.Load())
	}

	// Second immediate background pass skips backed-off failing item without affecting future healthy ones.
	_ = owner.reconcileApprovalDeliveriesWithBackoff(ctx, true)
	if failingCalls.Load() != 1 {
		t.Fatalf("backed-off item retried immediately: calls=%d, want 1", failingCalls.Load())
	}

	// Seed a second healthy item after approval-failing entered backoff; it must execute immediately.
	seedPendingProposal("approval-healthy-2")
	_ = owner.reconcileApprovalDeliveriesWithBackoff(ctx, true)
	if failingCalls.Load() != 1 || healthyCalls.Load() != 2 {
		t.Fatalf("pass 3 calls failing=%d healthy=%d, want 1/2", failingCalls.Load(), healthyCalls.Load())
	}

	// Explicit ReconcileApprovalDeliveries(ctx) ignores backoff and attempts failing item immediately.
	if err := owner.ReconcileApprovalDeliveries(ctx); err == nil {
		t.Fatal("expected failing explicit reconcile to still error before allowFailingCommit")
	}
	if failingCalls.Load() != 2 {
		t.Fatalf("explicit reconcile did not bypass backoff: calls=%d, want 2", failingCalls.Load())
	}

	// Explicit resolution command clears backoff so next pass succeeds cleanly.
	allowFailingCommit.Store(true)
	if err := approvalCommandError(rawHub, approvalApplicationSource, governanceevents.TopicApprovalCommandEnsureApproved, humanApprovalResolution("approval-failing", wsID, runID)); err != nil && !errors.Is(err, common.ErrConflict) {
		t.Fatalf("explicit approval resolution after clear failed: %v", err)
	}
	bound := common.ContextWithRuntimeWorkspaceID(ctx, wsID)
	resolved, err := repos.Approvals.GetScoped(bound, wsID, runID, "approval-failing")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.State != common.ApprovalStateApproved || owner.approvalReconcileBackoffDue(approvalReconcileBackoffKey(wsID, runID, "approval-failing"), time.Now()) != true {
		t.Fatalf("failing approval state=%s, expected approved and backoff cleared", resolved.State)
	}
	// Avoid unused import warnings for governancemodel.
	_ = governancemodel.ResolutionProposalPending
}
