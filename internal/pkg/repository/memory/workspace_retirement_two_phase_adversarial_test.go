package memory

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestMemoryWorkspaceRetirementDrainingAllowsPendingTerminalAckCAS(t *testing.T) {
	runs, ctx, workspaceID := newMemoryTwoPhaseRetirementFixture(t, "pending-ack")
	fence := prepareMemoryTwoPhaseRetirement(t, runs, ctx, workspaceID, runtimecontract.WorkspaceDeletionModeRetain)
	if !fence.IsDraining() {
		t.Fatalf("prepare phase = %q, want draining", fence.Phase)
	}

	current := getMemoryTwoPhaseRun(t, runs, ctx, workspaceID)
	updated := cloneMemoryTwoPhaseRun(current)
	advanceMemoryTwoPhaseRuntime(updated)
	if err := runs.CompareAndSwapRuntimeState(ctx, updated, current.Revision, current.RuntimeState.StateRevision); err != nil {
		t.Fatalf("terminal-delivery acknowledgement CAS while draining: %v", err)
	}
	afterAck := getMemoryTwoPhaseRun(t, runs, ctx, workspaceID)
	if afterAck.RuntimeState.StateRevision != current.RuntimeState.StateRevision+1 {
		t.Fatalf("Runtime revision = %d, want %d", afterAck.RuntimeState.StateRevision, current.RuntimeState.StateRevision+1)
	}

	token := memoryTwoPhaseQuiescenceToken(*fence, afterAck)
	retired, err := runs.FinalizeWorkspaceRetirement(ctx, token)
	if err != nil {
		t.Fatalf("finalize retirement: %v", err)
	}
	if !retired.IsRetired() || retired.RuntimeInventoryHash != token.RuntimeInventoryHash || retired.QuiescenceID != token.QuiescenceID {
		t.Fatalf("retired fence = %+v, token = %+v", retired, token)
	}
}

func TestMemoryWorkspaceRetirementCASAndFinalizeLinearize(t *testing.T) {
	for iteration := 0; iteration < 50; iteration++ {
		runs, ctx, workspaceID := newMemoryTwoPhaseRetirementFixture(t, fmt.Sprintf("linearize-%d", iteration))
		fence := prepareMemoryTwoPhaseRetirement(t, runs, ctx, workspaceID, runtimecontract.WorkspaceDeletionModeRetain)
		current := getMemoryTwoPhaseRun(t, runs, ctx, workspaceID)
		token := memoryTwoPhaseQuiescenceToken(*fence, current)
		updated := cloneMemoryTwoPhaseRun(current)
		advanceMemoryTwoPhaseRuntime(updated)

		start := make(chan struct{})
		var wait sync.WaitGroup
		wait.Add(2)
		var casErr, finalizeErr error
		go func() {
			defer wait.Done()
			<-start
			casErr = runs.CompareAndSwapRuntimeState(ctx, updated, current.Revision, current.RuntimeState.StateRevision)
		}()
		go func() {
			defer wait.Done()
			<-start
			_, finalizeErr = runs.FinalizeWorkspaceRetirement(ctx, token)
		}()
		close(start)
		wait.Wait()

		if (casErr == nil) == (finalizeErr == nil) {
			t.Fatalf("iteration %d CAS err=%v finalize err=%v, want exactly one winner", iteration, casErr, finalizeErr)
		}
		if casErr != nil && !errors.Is(casErr, common.ErrConflict) {
			t.Fatalf("iteration %d CAS error = %v, want conflict", iteration, casErr)
		}
		if finalizeErr != nil && !errors.Is(finalizeErr, common.ErrConflict) {
			t.Fatalf("iteration %d finalize error = %v, want conflict", iteration, finalizeErr)
		}
		if casErr == nil {
			latest := getMemoryTwoPhaseRun(t, runs, ctx, workspaceID)
			freshToken := memoryTwoPhaseQuiescenceToken(*fence, latest)
			if _, err := runs.FinalizeWorkspaceRetirement(ctx, freshToken); err != nil {
				t.Fatalf("iteration %d finalize fresh token after CAS: %v", iteration, err)
			}
		}
		latest := getMemoryTwoPhaseRun(t, runs, ctx, workspaceID)
		latestUpdate := cloneMemoryTwoPhaseRun(latest)
		advanceMemoryTwoPhaseRuntime(latestUpdate)
		if err := runs.CompareAndSwapRuntimeState(ctx, latestUpdate, latest.Revision, latest.RuntimeState.StateRevision); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("iteration %d post-retirement CAS error = %v, want conflict", iteration, err)
		}
	}
}

func TestMemoryWorkspaceRetirementTokenIsScopedWithDuplicateRunID(t *testing.T) {
	runs := NewRunRepository()
	leftWorkspace := common.WorkspaceID("ws-memory-left")
	rightWorkspace := common.WorkspaceID("ws-memory-right")
	leftCtx := common.ContextWithRuntimeWorkspaceID(context.Background(), leftWorkspace)
	rightCtx := common.ContextWithRuntimeWorkspaceID(context.Background(), rightWorkspace)
	for _, fixture := range []struct {
		ctx         context.Context
		workspaceID common.WorkspaceID
	}{
		{ctx: leftCtx, workspaceID: leftWorkspace},
		{ctx: rightCtx, workspaceID: rightWorkspace},
	} {
		item := newMemoryTwoPhaseRun(fixture.workspaceID, 7)
		if err := runs.Create(fixture.ctx, item); err != nil {
			t.Fatalf("create %s: %v", fixture.workspaceID, err)
		}
	}
	leftFence := prepareMemoryTwoPhaseRetirement(t, runs, leftCtx, leftWorkspace, runtimecontract.WorkspaceDeletionModeRetain)
	left := getMemoryTwoPhaseRun(t, runs, leftCtx, leftWorkspace)
	leftToken := memoryTwoPhaseQuiescenceToken(*leftFence, left)
	if _, err := runs.FinalizeWorkspaceRetirement(leftCtx, leftToken); err != nil {
		t.Fatalf("left finalize: %v", err)
	}
	right := getMemoryTwoPhaseRun(t, runs, rightCtx, rightWorkspace)
	rightUpdate := cloneMemoryTwoPhaseRun(right)
	advanceMemoryTwoPhaseRuntime(rightUpdate)
	if err := runs.CompareAndSwapRuntimeState(rightCtx, rightUpdate, right.Revision, right.RuntimeState.StateRevision); err != nil {
		t.Fatalf("right Workspace CAS was affected by left retirement: %v", err)
	}
}

func TestMemoryRunOwnerBundleRejectsMixedRepositorySets(t *testing.T) {
	first := NewRunOwnerRepositorySet()
	second := NewRunOwnerRepositorySet()
	for name, build := range map[string]func() (repository.RunOwnerRepositories, error){
		"foreign steps": func() (repository.RunOwnerRepositories, error) {
			return repository.NewRunOwnerRepositories(first.Runs(), second.Steps(), first.Checkpoints())
		},
		"foreign checkpoints": func() (repository.RunOwnerRepositories, error) {
			return repository.NewRunOwnerRepositories(first.Runs(), first.Steps(), second.Checkpoints())
		},
	} {
		t.Run(name, func(t *testing.T) {
			if mixed, err := build(); !errors.Is(err, common.ErrConflict) || mixed.Present() {
				t.Fatalf("mixed Run-owner bundle = %+v err=%v, want empty conflict", mixed, err)
			}
		})
	}
}

func newMemoryTwoPhaseRetirementFixture(t *testing.T, suffix string) (*RunRepository, context.Context, common.WorkspaceID) {
	t.Helper()
	runs := NewRunRepository()
	workspaceID := common.WorkspaceID("ws-memory-two-phase-" + suffix)
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	item := newMemoryTwoPhaseRun(workspaceID, 7)
	if err := runs.Create(ctx, item); err != nil {
		t.Fatalf("create Run: %v", err)
	}
	return runs, ctx, workspaceID
}

func prepareMemoryTwoPhaseRetirement(t *testing.T, runs *RunRepository, ctx context.Context, workspaceID common.WorkspaceID, mode runtimecontract.WorkspaceDeletionMode) *runmodel.WorkspaceRetirementFence {
	t.Helper()
	intent := runmodel.WorkspaceRetirementIntent{
		WorkspaceID: workspaceID, DeletionID: "deletion-" + string(workspaceID), DeletionGeneration: 1,
		DataDispositionIntent: mode, WorkspaceIntentHash: "workspace-intent-hash:" + string(workspaceID),
	}
	fence, err := runs.PrepareWorkspaceRetirement(ctx, intent)
	if err != nil {
		t.Fatalf("prepare retirement: %v", err)
	}
	return fence
}

func getMemoryTwoPhaseRun(t *testing.T, runs *RunRepository, ctx context.Context, workspaceID common.WorkspaceID) *runmodel.Run {
	t.Helper()
	item, err := runs.GetByWorkspaceID(ctx, workspaceID, "run-001")
	if err != nil {
		t.Fatalf("get Run: %v", err)
	}
	return item
}

func cloneMemoryTwoPhaseRun(item *runmodel.Run) *runmodel.Run {
	return runmodel.CloneRun(item)
}

func newMemoryTwoPhaseRun(workspaceID common.WorkspaceID, runtimeRevision uint64) *runmodel.Run {
	terminalID := "terminal-delivery:" + string(workspaceID) + ":run-001"
	state := &runtimecontract.RuntimeStateRecord{StateRevision: runtimeRevision}
	return &runmodel.Run{
		ID: "run-001", WorkspaceID: workspaceID, State: common.RunStateCompleted, RuntimeState: state,
		RuntimeLifecycleFence: &runtimecontract.RuntimeOpaqueLifecycleFence{
			WorkspaceID: workspaceID, RunID: "run-001", RuntimeStateRevision: runtimeRevision,
			RuntimeStateRef:  fmt.Sprintf("runtime-state/%s/run-001/%d", workspaceID, runtimeRevision),
			RuntimeStateHash: runtimecontract.StableRuntimeStateRecordHash(*state), BootstrapHash: "bootstrap-hash:current", TerminalFenceID: terminalID,
		},
		TerminalDelivery: &runtimecontract.RuntimeTerminalDeliveryIdentity{TerminalDeliveryID: terminalID},
	}
}

func advanceMemoryTwoPhaseRuntime(item *runmodel.Run) {
	item.RuntimeState.StateRevision++
	item.RuntimeLifecycleFence = &runtimecontract.RuntimeOpaqueLifecycleFence{
		WorkspaceID: item.WorkspaceID, RunID: item.ID, RuntimeStateRevision: item.RuntimeState.StateRevision,
		RuntimeStateRef:  fmt.Sprintf("runtime-state/%s/%s/%d", item.WorkspaceID, item.ID, item.RuntimeState.StateRevision),
		RuntimeStateHash: runtimecontract.StableRuntimeStateRecordHash(*item.RuntimeState), BootstrapHash: "bootstrap-hash:current",
		TerminalFenceID: item.TerminalDelivery.TerminalDeliveryID,
	}
}

func memoryTwoPhaseQuiescenceToken(fence runmodel.WorkspaceRetirementFence, item *runmodel.Run) runtimecontract.WorkspaceRuntimeQuiescenceToken {
	token := runtimecontract.WorkspaceRuntimeQuiescenceToken{
		WorkspaceID: fence.WorkspaceID, DeletionID: fence.DeletionID, DeletionGeneration: fence.DeletionGeneration,
		DataDispositionIntent: fence.DataDispositionIntent, WorkspaceIntentHash: fence.WorkspaceIntentHash,
		RunDrainingRevision: fence.FenceRevision, WorkspaceRunGeneration: fence.WorkspaceRunGeneration,
		OrchestratorQuiescenceRevision: 2,
		Runs: []runtimecontract.WorkspaceRuntimeQuiescenceRun{{
			RunID: item.ID, WorkspaceRunGeneration: item.WorkspaceRunGeneration, RunRevision: item.Revision, RunState: item.State,
			RuntimeStatePresent: true, RuntimeStateRevision: item.RuntimeState.StateRevision,
			RuntimeStateRef:    fmt.Sprintf("runtime-state/%s/%s/%d", item.WorkspaceID, item.ID, item.RuntimeState.StateRevision),
			RuntimeStateHash:   runtimecontract.StableRuntimeStateRecordHash(*item.RuntimeState),
			TerminalDeliveryID: item.TerminalDelivery.TerminalDeliveryID, TerminalDeliveryAcked: true,
		}},
	}
	token.RuntimeInventoryHash = runtimecontract.StableWorkspaceRuntimeInventoryHash(token)
	token.QuiescenceID = runtimecontract.StableWorkspaceRuntimeQuiescenceID(token)
	return token
}

func memoryNoRuntimeQuiescenceToken(fence runmodel.WorkspaceRetirementFence, item *runmodel.Run) runtimecontract.WorkspaceRuntimeQuiescenceToken {
	token := runtimecontract.WorkspaceRuntimeQuiescenceToken{
		WorkspaceID: fence.WorkspaceID, DeletionID: fence.DeletionID, DeletionGeneration: fence.DeletionGeneration,
		DataDispositionIntent: fence.DataDispositionIntent, WorkspaceIntentHash: fence.WorkspaceIntentHash,
		RunDrainingRevision: fence.FenceRevision, WorkspaceRunGeneration: fence.WorkspaceRunGeneration,
		OrchestratorQuiescenceRevision: 2,
		Runs: []runtimecontract.WorkspaceRuntimeQuiescenceRun{{
			RunID: item.ID, WorkspaceRunGeneration: item.WorkspaceRunGeneration, RunRevision: item.Revision, RunState: item.State,
		}},
	}
	token.RuntimeInventoryHash = runtimecontract.StableWorkspaceRuntimeInventoryHash(token)
	token.QuiescenceID = runtimecontract.StableWorkspaceRuntimeQuiescenceID(token)
	return token
}
