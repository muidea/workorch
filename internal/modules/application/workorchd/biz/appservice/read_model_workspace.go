package appservice

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func resolveCachedRunSnapshot(ctx context.Context, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) *readmodelcore.RunSnapshotState {
	if cachedRunSnapshot != nil {
		return cachedRunSnapshot
	}
	if fromCtx, ok := readmodelcore.CachedRunSnapshotFromContext(ctx); ok && fromCtx.Run.WorkspaceID == string(workspaceID) {
		return &fromCtx
	}
	return nil
}

func readWorkspaceSnapshot(ctx context.Context, deps readModelDependencies, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	return readmodelports.WorkspaceSnapshot(ctx, workspaceSnapshotReaders(deps), workspaceID, resolveCachedRunSnapshot(ctx, workspaceID, cachedRunSnapshot))
}

func readWorkspaceDetailSnapshot(ctx context.Context, deps readModelDependencies, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	return readmodelports.WorkspaceDetailSnapshot(ctx, workspaceSnapshotReaders(deps), workspaceID, resolveCachedRunSnapshot(ctx, workspaceID, cachedRunSnapshot))
}

func readWorkspaceProjectionSnapshot(ctx context.Context, deps readModelDependencies, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	return readmodelports.WorkspaceProjectionSnapshot(ctx, workspaceSnapshotReaders(deps), workspaceID, cachedRunSnapshot)
}

func readWorkspaceSummarySnapshot(ctx context.Context, deps readModelDependencies, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	return readmodelports.WorkspaceSummarySnapshot(ctx, workspaceSnapshotReaders(deps), workspaceID, cachedRunSnapshot)
}

func readWorkspaceTaskProgress(ctx context.Context, deps readModelDependencies, workspaceID common.WorkspaceID) (projectioncontract.TaskProgress, error) {
	return readmodelports.WorkspaceTaskProgress(ctx, workspaceSnapshotReaders(deps), workspaceID)
}

func readWorkspaceContextBundle(ctx context.Context, deps readModelDependencies, workspaceID common.WorkspaceID) (projectioncontract.ContextBundle, error) {
	return readmodelports.WorkspaceContextBundle(ctx, workspaceSnapshotReaders(deps), workspaceID)
}

func readWorkspaceTaskDecompositions(ctx context.Context, deps readModelDependencies, workspaceID common.WorkspaceID) ([]projectioncontract.TaskDecomposition, error) {
	return readmodelports.WorkspaceTaskDecompositions(ctx, workspaceSnapshotReaders(deps), workspaceID)
}

func workspaceSnapshotReaders(deps readModelDependencies) readmodelports.WorkspaceSnapshotReaders {
	candidates := ownerReaderCandidatesFromReadModelDependencies(deps)
	return candidates.WorkspaceSnapshotReaders(deps.ownerReaders, deps.published)
}
