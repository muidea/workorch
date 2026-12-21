package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/definitionports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: dod_service.go

func DefineDoDWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, items []string) (ret workorchdefinitioncontract.DoD, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.DoD, error) {
		return definitionports.DefineOrConsolidateWorkspaceDoDView(ctx, hub, common.WorkspaceID(workspaceID), items)
	})
}

func UpdateDoDWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, dodID string, items []string) (ret workorchdefinitioncontract.DoD, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.DoD, error) {
		return definitionports.UpdateDoDView(ctx, hub, common.WorkspaceID(workspaceID), common.DoDID(dodID), items)
	})
}

func ReadDoDWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, dodID string) (ret workorchdefinitioncontract.DoD, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.DoD, error) {
		return definitionports.ReadDoDView(ctx, hub, common.WorkspaceID(workspaceID), common.DoDID(dodID))
	})
}

func ListDoDsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret []workorchdefinitioncontract.DoD, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.DoD, error) {
		return definitionports.ListConsolidatedWorkspaceDoDViews(ctx, hub, common.WorkspaceID(workspaceID))
	})
}

// source: goal_service.go

func DefineGoalWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, text string) (ret workorchdefinitioncontract.Goal, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Goal, error) {
		return definitionports.DefineOrConsolidateWorkspaceGoalView(ctx, hub, common.WorkspaceID(workspaceID), text)
	})
}

func UpdateGoalWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, goalID string, text string) (ret workorchdefinitioncontract.Goal, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Goal, error) {
		return definitionports.UpdateGoalView(ctx, hub, common.WorkspaceID(workspaceID), common.GoalID(goalID), text)
	})
}

func ReadGoalWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, goalID string) (ret workorchdefinitioncontract.Goal, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Goal, error) {
		return definitionports.ReadGoalView(ctx, hub, common.WorkspaceID(workspaceID), common.GoalID(goalID))
	})
}

func ListGoalsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret []workorchdefinitioncontract.Goal, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.Goal, error) {
		return definitionports.ListConsolidatedWorkspaceGoalViews(ctx, hub, common.WorkspaceID(workspaceID))
	})
}
