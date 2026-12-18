package orchestrator

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	runbiz "github.com/muidea/workorch/internal/modules/blocks/run/biz"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
)

type orchestratorTestBoundRuns struct {
	repository.RunRepository
	binding repository.RunOwnerRepositoryBinding
}

func (r orchestratorTestBoundRuns) GetRuntimeStateSnapshot(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (*runmodel.Run, error) {
	if snapRepo, ok := r.RunRepository.(interface {
		GetRuntimeStateSnapshot(context.Context, common.WorkspaceID, common.RunID) (*runmodel.Run, error)
	}); ok {
		return snapRepo.GetRuntimeStateSnapshot(ctx, workspaceID, runID)
	}
	return r.RunRepository.GetByWorkspaceID(ctx, workspaceID, runID)
}

func (r orchestratorTestBoundRuns) RunOwnerRepositoryBinding() repository.RunOwnerRepositoryBinding {
	return r.binding
}

// Preserve the real repository's complete original-receipt read through the
// test binding wrapper. Never reconstruct receipts from ordinary Run lists.
func (r orchestratorTestBoundRuns) ReadWorkspaceExecutionIntentReceipt(ctx context.Context, workspaceID common.WorkspaceID, requestID string) (*runmodel.WorkspaceExecutionIntentReceipt, error) {
	reader, ok := r.RunRepository.(repository.RunExecutionIntentReceiptReader)
	if !ok {
		return nil, common.ErrConflict
	}
	return reader.ReadWorkspaceExecutionIntentReceipt(ctx, workspaceID, requestID)
}

func (r orchestratorTestBoundRuns) RecordOrReadWorkspaceExecutionIntentRejection(ctx context.Context, workspaceID common.WorkspaceID, rejection runmodel.WorkspaceExecutionIntentReceipt) (*runmodel.WorkspaceExecutionIntentReceipt, error) {
	writer, ok := r.RunRepository.(repository.RunExecutionIntentFenceWriter)
	if !ok {
		return nil, common.ErrConflict
	}
	return writer.RecordOrReadWorkspaceExecutionIntentRejection(ctx, workspaceID, rejection)
}

type orchestratorTestBoundSteps struct {
	repository.StepRepository
	binding repository.RunOwnerRepositoryBinding
}

func (r orchestratorTestBoundSteps) RunOwnerRepositoryBinding() repository.RunOwnerRepositoryBinding {
	return r.binding
}

type orchestratorTestBoundCheckpoints struct {
	repository.RuntimeCheckpointRepository
	binding repository.RunOwnerRepositoryBinding
}

func (r orchestratorTestBoundCheckpoints) RunOwnerRepositoryBinding() repository.RunOwnerRepositoryBinding {
	return r.binding
}

func runOwnerTestDependencies(
	runs repository.RunRepository,
	steps repository.StepRepository,
	checkpoints repository.RuntimeCheckpointRepository,
	hub magicevent.Hub,
) runbiz.Dependencies {
	if steps == nil {
		steps = memoryrepo.NewStepRepository()
	}
	if checkpoints == nil {
		checkpoints = memoryrepo.NewRuntimeCheckpointRepository()
	}
	binding := repository.NewRunOwnerRepositoryBinding()
	owner, err := repository.NewRunOwnerRepositories(
		orchestratorTestBoundRuns{RunRepository: runs, binding: binding},
		orchestratorTestBoundSteps{StepRepository: steps, binding: binding},
		orchestratorTestBoundCheckpoints{RuntimeCheckpointRepository: checkpoints, binding: binding},
	)
	if err != nil {
		panic(err)
	}
	return runbiz.Dependencies{OwnerRepositories: owner, EventHub: hub}
}
