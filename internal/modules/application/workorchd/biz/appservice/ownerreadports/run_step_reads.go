package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadStepByOwnerCommand(ctx context.Context, hub magicevent.Hub, stepID common.StepID) (*runmodel.Step, error) {
	if hub == nil || stepID == "" {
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
	item, err := views.Run.GetStep(commandCtx, workspaceID, stepID)
	if err != nil {
		return nil, err
	}
	return stepModelFromRecord(item), nil
}

func ListStepsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*runmodel.Step, error) {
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
	items, err := views.Run.ListStepsByRun(commandCtx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return stepModelsFromRecords(items), nil
}

func ListStepSummariesByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*runmodel.Step, error) {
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
	items, err := views.Run.ListStepSummariesByRun(commandCtx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return stepModelsFromRecords(items), nil
}

func stepModelFromRecord(item workorchprojectioncontract.StepRecord) *runmodel.Step {
	return &runmodel.Step{
		ID:     item.ID,
		RunID:  item.RunID,
		Kind:   item.Kind,
		State:  item.State,
		Input:  item.Input.Clone(),
		Output: item.Output.Clone(),
	}
}

func stepModelsFromRecords(items []workorchprojectioncontract.StepRecord) []*runmodel.Step {
	if items == nil {
		return nil
	}
	ret := make([]*runmodel.Step, 0, len(items))
	for _, item := range items {
		ret = append(ret, stepModelFromRecord(item))
	}
	return ret
}
