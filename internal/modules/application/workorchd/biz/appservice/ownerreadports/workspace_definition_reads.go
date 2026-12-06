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

func ReadGoalByOwnerCommand(ctx context.Context, hub magicevent.Hub, goalID common.GoalID) (*workspacemodel.Goal, error) {
	if hub == nil || goalID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Workspace != nil {
		record, readErr := views.Workspace.GetGoal(commandCtx, workspaceID, goalID)
		if readErr != nil {
			return nil, readErr
		}
		if record.ID != goalID || (workspaceID != "" && record.WorkspaceID != workspaceID) {
			return nil, common.ErrConflict
		}
		return goalModelFromRecord(record), nil
	}
	command := workspaceevents.GetGoalCommand{
		WorkspaceID: workspaceID,
		GoalID:      goalID,
	}
	event := magicevent.NewEventWithContext(workspaceevents.TopicWorkspaceCommandGetGoal, sourceModule, workspaceevents.CommandDestination, magicevent.NewHeader(), commandCtx, command)
	ownerevent.BindLane(event, workspaceevents.Contracts(), workspaceevents.TopicWorkspaceCommandGetGoal, "goal", string(goalID), workspaceID, "", "")
	response, err := ownerevent.WorkspaceOwner[workspaceevents.GoalResult](hub.Send(event), workspaceevents.TopicWorkspaceCommandGetGoal)
	if err != nil {
		return nil, err
	}
	if err := response.ValidateFor(command); err != nil {
		return nil, err
	}
	return workspacemodel.CloneGoal(response.Goal), nil
}

func ListGoalsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*workspacemodel.Goal, error) {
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
	records, err := views.Workspace.ListGoalsByWorkspace(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	seen := make(map[common.GoalID]struct{}, len(records))
	out := make([]*workspacemodel.Goal, 0, len(records))
	for _, rec := range records {
		if rec.ID == "" || rec.WorkspaceID != workspaceID {
			return nil, common.ErrConflict
		}
		if _, dup := seen[rec.ID]; dup {
			return nil, common.ErrConflict
		}
		seen[rec.ID] = struct{}{}
		out = append(out, goalModelFromRecord(rec))
	}
	return out, nil
}

func goalModelFromRecord(rec workorchprojectioncontract.GoalRecord) *workspacemodel.Goal {
	return workspacemodel.CloneGoal(&workspacemodel.Goal{
		ID:                     rec.ID,
		WorkspaceID:            rec.WorkspaceID,
		Text:                   rec.Text,
		DefinitionRevision:     rec.DefinitionRevision,
		PreviousDefinitionHash: rec.PreviousDefinitionHash,
		PreviousGoalID:         rec.PreviousGoalID,
		LineageState:           rec.LineageState,
	})
}
