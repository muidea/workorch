package workorchrepo

import (
	"context"
	"testing"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestWorkspaceScopedRunResourcesLinearizeRetirementAcrossRepositorySets(t *testing.T) {
	dataRoot := t.TempDir()
	first := NewWorkspaceScopedFileRepositorySet(dataRoot)
	workspaceID := common.WorkspaceID("ws-run-resource-retirement-race")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	run := &runmodel.Run{ID: "run-1", WorkspaceID: workspaceID, State: common.RunStateCompleted}
	if err := first.Runs.Create(ctx, run); err != nil {
		t.Fatalf("create Run: %v", err)
	}
	fence, fenceErr := first.Runs.PrepareWorkspaceRetirement(ctx, runmodel.WorkspaceRetirementIntent{
		WorkspaceID: workspaceID, DeletionID: "deletion-1", DeletionGeneration: 1,
		DataDispositionIntent: runtimecontract.WorkspaceDeletionModePurge, WorkspaceIntentHash: "workspace-intent:" + string(workspaceID),
	})
	if fenceErr != nil || fence == nil {
		t.Fatalf("prepare retirement: fence=%+v err=%v", fence, fenceErr)
	}
	reopened := NewWorkspaceScopedFileRepositorySet(dataRoot)
	replayed, err := reopened.Runs.GetWorkspaceRetirement(ctx, workspaceID)
	if err != nil || !runmodel.SameWorkspaceRetirementFence(*replayed, *fence) {
		t.Fatalf("reopened retirement = %+v err=%v", replayed, err)
	}
	current, err := reopened.Runs.GetByWorkspaceID(ctx, workspaceID, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	token := runtimecontract.WorkspaceRuntimeQuiescenceToken{
		WorkspaceID: workspaceID, DeletionID: fence.DeletionID, DeletionGeneration: fence.DeletionGeneration,
		DataDispositionIntent: fence.DataDispositionIntent, WorkspaceIntentHash: fence.WorkspaceIntentHash,
		RunDrainingRevision: fence.FenceRevision, WorkspaceRunGeneration: fence.WorkspaceRunGeneration,
		OrchestratorQuiescenceRevision: 2,
		Runs:                           []runtimecontract.WorkspaceRuntimeQuiescenceRun{{RunID: current.ID, WorkspaceRunGeneration: current.WorkspaceRunGeneration, RunRevision: current.Revision, RunState: current.State}},
	}
	token.RuntimeInventoryHash = runtimecontract.StableWorkspaceRuntimeInventoryHash(token)
	token.QuiescenceID = runtimecontract.StableWorkspaceRuntimeQuiescenceID(token)
	if _, err := reopened.Runs.FinalizeWorkspaceRetirement(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := NewWorkspaceScopedFileRepositorySet(dataRoot).Runs.GetWorkspaceRetirement(ctx, workspaceID); err != nil {
		t.Fatalf("retirement head was not preserved: %v", err)
	}
}
