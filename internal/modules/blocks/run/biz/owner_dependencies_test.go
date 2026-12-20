package run

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
)

type runBizTestBoundRuns struct {
	repository.RunRepository
	binding repository.RunOwnerRepositoryBinding
}

func (r runBizTestBoundRuns) RunOwnerRepositoryBinding() repository.RunOwnerRepositoryBinding {
	return r.binding
}

func (r runBizTestBoundRuns) ReadWorkspaceExecutionIntentReceipt(ctx context.Context, workspaceID common.WorkspaceID, requestID string) (*runmodel.WorkspaceExecutionIntentReceipt, error) {
	reader, ok := r.RunRepository.(repository.RunExecutionIntentReceiptReader)
	if !ok {
		return nil, common.ErrConflict
	}
	return reader.ReadWorkspaceExecutionIntentReceipt(ctx, workspaceID, requestID)
}

func (r runBizTestBoundRuns) RecordOrReadWorkspaceExecutionIntentRejection(ctx context.Context, workspaceID common.WorkspaceID, rejection runmodel.WorkspaceExecutionIntentReceipt) (*runmodel.WorkspaceExecutionIntentReceipt, error) {
	writer, ok := r.RunRepository.(repository.RunExecutionIntentFenceWriter)
	if !ok {
		return nil, common.ErrConflict
	}
	return writer.RecordOrReadWorkspaceExecutionIntentRejection(ctx, workspaceID, rejection)
}

func runBizTestDependencies(
	runs repository.RunRepository,
	hub magicevent.Hub,
	background magictask.BackgroundRoutine,
) Dependencies {
	binding := repository.NewRunOwnerRepositoryBinding()
	owner, err := repository.NewRunOwnerRepositories(
		runBizTestBoundRuns{RunRepository: runs, binding: binding},
	)
	if err != nil {
		panic(err)
	}
	return Dependencies{OwnerRepositories: owner, EventHub: hub, BackgroundRoutine: background}
}
