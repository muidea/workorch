package readmodelcore

import (
	"context"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// RunSnapshotState is the application-private instantiation of the canonical
// snapshot layout. Runtime aggregate input is projected before this bounded
// application read model is constructed and is never retained here.
type RunSnapshotState projectioncontract.RunSnapshotOf[appmodelcore.Workspace, appmodelcore.Run]

type cachedRunSnapshotContextKey struct{}

func ContextWithCachedRunSnapshot(ctx context.Context, snapshot RunSnapshotState) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, cachedRunSnapshotContextKey{}, snapshot)
}

func CachedRunSnapshotFromContext(ctx context.Context) (RunSnapshotState, bool) {
	if ctx == nil {
		return RunSnapshotState{}, false
	}
	snapshot, ok := ctx.Value(cachedRunSnapshotContextKey{}).(RunSnapshotState)
	return snapshot, ok && snapshot.Run.ID != ""
}
