package memory

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRunOwnerMemoryResourcesLinearizeWithWorkspaceRetirement(t *testing.T) {
	for iteration := 0; iteration < 50; iteration++ {
		runs := NewRunRepository()
		steps := NewRunGuardedStepRepository(runs)
		checkpoints := NewRunGuardedRuntimeCheckpointRepository(runs)
		workspaceID := common.WorkspaceID(fmt.Sprintf("ws-retirement-memory-%d", iteration))
		ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
		item := &runmodel.Run{ID: "run-1", WorkspaceID: workspaceID, State: common.RunStateCompleted}
		if err := runs.Create(ctx, item); err != nil {
			t.Fatalf("iteration %d create Run: %v", iteration, err)
		}
		start := make(chan struct{})
		var wait sync.WaitGroup
		wait.Add(3)
		var fence *runmodel.WorkspaceRetirementFence
		var fenceErr, stepErr, checkpointErr error
		go func() {
			defer wait.Done()
			<-start
			fence, fenceErr = runs.PrepareWorkspaceRetirement(ctx, memoryRetirementIntent(workspaceID))
		}()
		go func() {
			defer wait.Done()
			<-start
			stepErr = steps.Create(ctx, &runmodel.Step{ID: "step-race", RunID: item.ID})
		}()
		go func() {
			defer wait.Done()
			<-start
			checkpointErr = checkpoints.Create(ctx, &runmodel.RuntimeCheckpoint{ID: "checkpoint-race", WorkspaceID: workspaceID, RunID: item.ID})
		}()
		close(start)
		wait.Wait()
		if fenceErr != nil || fence == nil {
			t.Fatalf("iteration %d prepare retirement: fence=%+v err=%v", iteration, fence, fenceErr)
		}
		for name, err := range map[string]error{"step": stepErr, "checkpoint": checkpointErr} {
			if err != nil && !errors.Is(err, common.ErrConflict) {
				t.Fatalf("iteration %d %s race error = %v", iteration, name, err)
			}
		}
		if err := steps.Create(ctx, &runmodel.Step{ID: "step-after-fence", RunID: item.ID}); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("iteration %d post-fence Step error = %v, want conflict", iteration, err)
		}
		if err := checkpoints.Create(ctx, &runmodel.RuntimeCheckpoint{ID: "checkpoint-after-fence", WorkspaceID: workspaceID, RunID: item.ID}); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("iteration %d post-fence checkpoint error = %v, want conflict", iteration, err)
		}
	}
}

func TestRunOwnerCanonicalBundleDoesNotExposePartialPurgeLanes(t *testing.T) {
	owner := NewRunOwnerRepositorySet()
	if _, ok := owner.Runs().(interface {
		PurgeWorkspaceRuns(context.Context, runmodel.WorkspaceRetirementFence) error
	}); ok {
		t.Fatal("Run repository exposes a partial Workspace purge lane")
	}
	if _, ok := owner.Steps().(interface {
		PurgeWorkspaceSteps(context.Context, runmodel.WorkspaceRetirementFence, common.RunID) error
	}); ok {
		t.Fatal("Step repository exposes a partial Workspace purge lane")
	}
	if _, ok := owner.Checkpoints().(interface {
		PurgeWorkspaceCheckpoints(context.Context, runmodel.WorkspaceRetirementFence, common.RunID) error
	}); ok {
		t.Fatal("Runtime checkpoint repository exposes a partial Workspace purge lane")
	}
}

func memoryRetirementIntent(workspaceID common.WorkspaceID) runmodel.WorkspaceRetirementIntent {
	return runmodel.WorkspaceRetirementIntent{
		WorkspaceID: workspaceID, DeletionID: "deletion-1", DeletionGeneration: 1,
		DataDispositionIntent: runtimecontract.WorkspaceDeletionModePurge, WorkspaceIntentHash: "workspace-intent:" + string(workspaceID),
	}
}
