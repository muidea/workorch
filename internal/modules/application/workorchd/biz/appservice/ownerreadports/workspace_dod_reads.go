package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadDoDByOwnerCommand(ctx context.Context, hub magicevent.Hub, dodID common.DoDID) (*workspacemodel.DoD, error) {
	if hub == nil || dodID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Workspace != nil {
		record, readErr := views.Workspace.GetDoD(commandCtx, workspaceID, dodID)
		if readErr != nil {
			return nil, readErr
		}
		if record.ID != dodID || (workspaceID != "" && record.WorkspaceID != workspaceID) {
			return nil, common.ErrConflict
		}
		return dodModelFromRecord(record), nil
	}
	command := workspaceevents.GetDoDCommand{
		WorkspaceID: workspaceID,
		DoDID:       dodID,
	}
	event := magicevent.NewEventWithContext(workspaceevents.TopicWorkspaceCommandGetDoD, sourceModule, workspaceevents.CommandDestination, magicevent.NewHeader(), commandCtx, command)
	ownerevent.BindLane(event, workspaceevents.Contracts(), workspaceevents.TopicWorkspaceCommandGetDoD, "dod", string(dodID), workspaceID, "", "")
	response, err := ownerevent.WorkspaceOwner[workspaceevents.DoDResult](hub.Send(event), workspaceevents.TopicWorkspaceCommandGetDoD)
	if err != nil {
		return nil, err
	}
	if err := response.ValidateFor(command); err != nil {
		return nil, err
	}
	return workspacemodel.CloneDoD(response.DoD), nil
}

func ListDoDsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*workspacemodel.DoD, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Workspace == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Workspace.ListDoDsByWorkspace(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	seen := make(map[common.DoDID]struct{}, len(records))
	out := make([]*workspacemodel.DoD, 0, len(records))
	for _, rec := range records {
		if rec.ID == "" || rec.WorkspaceID != workspaceID {
			return nil, common.ErrConflict
		}
		if _, dup := seen[rec.ID]; dup {
			return nil, common.ErrConflict
		}
		seen[rec.ID] = struct{}{}
		out = append(out, dodModelFromRecord(rec))
	}
	return out, nil
}

func dodModelFromRecord(rec workorchprojectioncontract.DoDRecord) *workspacemodel.DoD {
	return workspacemodel.CloneDoD(&workspacemodel.DoD{
		ID:                     rec.ID,
		WorkspaceID:            rec.WorkspaceID,
		Items:                  append([]string(nil), rec.Items...),
		State:                  rec.State,
		DefinitionRevision:     rec.DefinitionRevision,
		PreviousDefinitionHash: rec.PreviousDefinitionHash,
		PreviousDoDID:          rec.PreviousDoDID,
		LineageState:           rec.LineageState,
	})
}
