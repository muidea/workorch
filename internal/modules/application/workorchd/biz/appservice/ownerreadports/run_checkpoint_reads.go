package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadRuntimeCheckpointByOwnerCommand(ctx context.Context, hub magicevent.Hub, checkpointID common.CheckpointID) (*runmodel.RuntimeCheckpoint, error) {
	if hub == nil || checkpointID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Run == nil {
		return nil, common.ErrNotFound
	}
	item, err := views.Run.GetRuntimeCheckpoint(commandCtx, workspaceID, checkpointID)
	if err != nil {
		return nil, err
	}
	return checkpointModelFromRecord(item), nil
}

func ListRuntimeCheckpointsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*runmodel.RuntimeCheckpoint, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Run == nil {
		return nil, common.ErrNotFound
	}
	items, err := views.Run.ListCheckpointsByRun(commandCtx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return checkpointModelsFromRecords(items), nil
}

func checkpointModelFromRecord(item workorchprojectioncontract.RuntimeCheckpointRecord) *runmodel.RuntimeCheckpoint {
	return &runmodel.RuntimeCheckpoint{
		ID:                 item.ID,
		WorkspaceID:        item.WorkspaceID,
		RunID:              item.RunID,
		CheckpointType:     item.CheckpointType,
		CurrentStepID:      item.CurrentStepID,
		RunStateSnapshot:   item.RunStateSnapshot,
		BlockingTicketID:   item.BlockingTicketID,
		BlockingApprovalID: item.BlockingApprovalID,
		ThreadRef:          item.ThreadRef,
		OccurredAt:         item.OccurredAt,
		RestorableUntil:    item.RestorableUntil,
		Data:               item.Data.Clone(),
	}
}

func checkpointModelsFromRecords(items []workorchprojectioncontract.RuntimeCheckpointRecord) []*runmodel.RuntimeCheckpoint {
	if items == nil {
		return nil
	}
	ret := make([]*runmodel.RuntimeCheckpoint, 0, len(items))
	for _, item := range items {
		ret = append(ret, checkpointModelFromRecord(item))
	}
	return ret
}
