package appservice

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadRunObservabilityWithSession(ctx context.Context, session *runtimecore.Session, runID string) (ret readmodelcore.RunObservabilityState, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (readmodelcore.RunObservabilityState, error) {
		return readmodelports.RunObservability(ctx, runSnapshotReaders(deps), common.RunID(runID))
	})
}

func ReadRunTaskProgressWithSession(ctx context.Context, session *runtimecore.Session, runID string) (ret projectioncontract.TaskProgress, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (projectioncontract.TaskProgress, error) {
		return readmodelports.RunTaskProgress(ctx, runSnapshotReaders(deps), common.RunID(runID))
	})
}

func ReadRunContextBundleWithSession(ctx context.Context, session *runtimecore.Session, runID string) (ret projectioncontract.ContextBundle, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (projectioncontract.ContextBundle, error) {
		return readmodelports.RunContextBundle(ctx, runSnapshotReaders(deps), common.RunID(runID))
	})
}

func ReadRunTaskDecompositionsWithSession(ctx context.Context, session *runtimecore.Session, runID string) (ret []projectioncontract.TaskDecomposition, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) ([]projectioncontract.TaskDecomposition, error) {
		return readmodelports.RunTaskDecompositions(ctx, runSnapshotReaders(deps), common.RunID(runID))
	})
}
