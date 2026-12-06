package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

func ReadRunByOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) (*runmodel.Run, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if workspaceID != "" {
		return ReadRunByWorkspaceOwnerCommand(ctx, hub, workspaceID, runID)
	}
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Run != nil {
		item, readErr := views.Run.GetRun(ctx, "", runID)
		if readErr != nil {
			return nil, readErr
		}
		return runevents.RunModelFromRecord(item), nil
	}
	event := magicevent.NewEventWithContext(runevents.TopicRunCommandGet, sourceModule, runevents.CommandDestination, magicevent.NewHeader(), ctx, runevents.GetRunCommand{RunID: runID})
	ownerevent.BindLane(event, runevents.Contracts(), runevents.TopicRunCommandGet, "run", string(runID), "", runID, "")
	response, err := ownerevent.Run[runevents.GetRunResult](hub.Send(event), runevents.TopicRunCommandGet)
	if err != nil {
		return nil, err
	}
	if response.Run == nil {
		return nil, common.ErrInvalidArgument
	}
	return response.Run, nil
}

func ReadRunByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, runID common.RunID) (*runmodel.Run, error) {
	if hub == nil || workspaceID == "" || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Run != nil {
		item, readErr := views.Run.GetRun(commandCtx, workspaceID, runID)
		if readErr != nil {
			return nil, readErr
		}
		return runevents.RunModelFromRecord(item), nil
	}
	event := magicevent.NewEventWithContext(runevents.TopicRunCommandGet, sourceModule, runevents.CommandDestination, magicevent.NewHeader(), commandCtx, runevents.GetRunCommand{WorkspaceID: workspaceID, RunID: runID})
	ownerevent.BindLane(event, runevents.Contracts(), runevents.TopicRunCommandGet, "run", string(runID), workspaceID, runID, "")
	response, err := ownerevent.Run[runevents.GetRunResult](hub.Send(event), runevents.TopicRunCommandGet)
	if err != nil {
		return nil, err
	}
	if response.Run == nil {
		return nil, common.ErrInvalidArgument
	}
	return response.Run, nil
}

func ListRunsByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]*runmodel.Run, error) {
	return listRunsByOwnerCommand(ctx, hub)
}

func listRunsByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]*runmodel.Run, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Run != nil {
		items, readErr := views.Run.ListRuns(ctx)
		if readErr != nil {
			return nil, readErr
		}
		return runevents.RunModelsFromRecords(items), nil
	}
	event := magicevent.NewEventWithContext(runevents.TopicRunCommandList, sourceModule, runevents.CommandDestination, magicevent.NewHeader(), ctx, runevents.ListRunsCommand{})
	ownerevent.BindLane(event, runevents.Contracts(), runevents.TopicRunCommandList, "run", "all", "", "", "")
	response, err := ownerevent.Run[runevents.ListRunsResult](hub.Send(event), runevents.TopicRunCommandList)
	if err != nil {
		return nil, err
	}
	return response.Runs, nil
}

func ListRunsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*runmodel.Run, error) {
	return listRunsByWorkspaceOwnerCommand(ctx, hub, workspaceID)
}

func listRunsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*runmodel.Run, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Run != nil {
		items, readErr := views.Run.ListRunsByWorkspace(commandCtx, workspaceID)
		if readErr != nil {
			return nil, readErr
		}
		return runevents.RunModelsFromRecords(items), nil
	}
	event := magicevent.NewEventWithContext(runevents.TopicRunCommandListByWorkspace, sourceModule, runevents.CommandDestination, magicevent.NewHeader(), commandCtx, runevents.ListRunsByWorkspaceCommand{WorkspaceID: workspaceID})
	ownerevent.BindLane(event, runevents.Contracts(), runevents.TopicRunCommandListByWorkspace, "workspace", string(workspaceID), workspaceID, "", "")
	response, err := ownerevent.Run[runevents.ListRunsByWorkspaceResult](hub.Send(event), runevents.TopicRunCommandListByWorkspace)
	if err != nil {
		return nil, err
	}
	return response.Runs, nil
}

func ListCompactRunsByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]runmodel.RunInventoryItem, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(runevents.TopicRunCommandList, sourceModule, runevents.CommandDestination, magicevent.NewHeader(), ctx, runevents.ListRunsCommand{Compact: true})
	ownerevent.BindLane(event, runevents.Contracts(), runevents.TopicRunCommandList, "run", "all", "", "", "")
	response, err := ownerevent.Run[runevents.ListRunsResult](hub.Send(event), runevents.TopicRunCommandList)
	return response.Inventory, err
}

func ListCompactRunsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]runmodel.RunInventoryItem, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	event := magicevent.NewEventWithContext(runevents.TopicRunCommandListByWorkspace, sourceModule, runevents.CommandDestination, magicevent.NewHeader(), ctx, runevents.ListRunsByWorkspaceCommand{WorkspaceID: workspaceID, Compact: true})
	ownerevent.BindLane(event, runevents.Contracts(), runevents.TopicRunCommandListByWorkspace, "workspace", string(workspaceID), workspaceID, "", "")
	response, err := ownerevent.Run[runevents.ListRunsByWorkspaceResult](hub.Send(event), runevents.TopicRunCommandListByWorkspace)
	return response.Inventory, err
}
