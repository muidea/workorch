package appservice

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadWorkspaceSnapshotWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret readmodelcore.WorkspaceSnapshotState, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (readmodelcore.WorkspaceSnapshotState, error) {
		return readWorkspaceSnapshot(ctx, deps, common.WorkspaceID(workspaceID), nil)
	})
}

func ReadWorkspaceSnapshotWithRunSnapshotWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, runSnapshot readmodelcore.RunSnapshotState) (ret readmodelcore.WorkspaceSnapshotState, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (readmodelcore.WorkspaceSnapshotState, error) {
		return readWorkspaceSnapshot(ctx, deps, common.WorkspaceID(workspaceID), &runSnapshot)
	})
}

func ReadWorkspaceDetailSnapshotWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret readmodelcore.WorkspaceSnapshotState, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (readmodelcore.WorkspaceSnapshotState, error) {
		return readWorkspaceDetailSnapshot(ctx, deps, common.WorkspaceID(workspaceID), nil)
	})
}

func ReadWorkspaceDetailSnapshotWithRunSnapshotWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, runSnapshot readmodelcore.RunSnapshotState) (ret readmodelcore.WorkspaceSnapshotState, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (readmodelcore.WorkspaceSnapshotState, error) {
		return readWorkspaceDetailSnapshot(ctx, deps, common.WorkspaceID(workspaceID), &runSnapshot)
	})
}

func ReadWorkspaceProjectionSnapshotWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret readmodelcore.WorkspaceSnapshotState, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (readmodelcore.WorkspaceSnapshotState, error) {
		return readWorkspaceProjectionSnapshot(ctx, deps, common.WorkspaceID(workspaceID), nil)
	})
}

func ReadWorkspaceSummarySnapshotWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret readmodelcore.WorkspaceSnapshotState, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (readmodelcore.WorkspaceSnapshotState, error) {
		return readWorkspaceSummarySnapshot(ctx, deps, common.WorkspaceID(workspaceID), nil)
	})
}

func ReadWorkspaceProjectionSnapshotWithRunSnapshotWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, runSnapshot readmodelcore.RunSnapshotState) (ret readmodelcore.WorkspaceSnapshotState, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (readmodelcore.WorkspaceSnapshotState, error) {
		return readWorkspaceProjectionSnapshot(ctx, deps, common.WorkspaceID(workspaceID), &runSnapshot)
	})
}

func ReadWorkspaceTaskProgressWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret projectioncontract.TaskProgress, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (projectioncontract.TaskProgress, error) {
		return readWorkspaceTaskProgress(ctx, deps, common.WorkspaceID(workspaceID))
	})
}

func ReadWorkspaceContextBundleWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret projectioncontract.ContextBundle, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (projectioncontract.ContextBundle, error) {
		return readWorkspaceContextBundle(ctx, deps, common.WorkspaceID(workspaceID))
	})
}

func ReadWorkspaceTaskDecompositionsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret []projectioncontract.TaskDecomposition, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) ([]projectioncontract.TaskDecomposition, error) {
		return readWorkspaceTaskDecompositions(ctx, deps, common.WorkspaceID(workspaceID))
	})
}
