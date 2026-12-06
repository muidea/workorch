package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

func ListArtifactsByResultOwnerCommand(ctx context.Context, hub magicevent.Hub, resultID common.ResultID) ([]*resultmodel.Artifact, error) {
	if hub == nil || resultID == "" {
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
	items, err := views.Result.ListArtifactsByResult(commandCtx, workspaceID, resultID)
	if err != nil {
		return nil, err
	}
	return artifactModelsFromRecords(items), nil
}
