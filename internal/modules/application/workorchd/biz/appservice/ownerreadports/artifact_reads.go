package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

func ListArtifactsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*resultmodel.Artifact, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Result == nil {
		return nil, common.ErrNotFound
	}
	items, err := views.Result.ListArtifactsByWorkspace(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	return artifactModelsFromRecords(items), nil
}

func ListArtifactsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*resultmodel.Artifact, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Result == nil {
		return nil, common.ErrNotFound
	}
	items, err := views.Result.ListArtifactsByRun(commandCtx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return artifactModelsFromRecords(items), nil
}
