package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/definitionports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func DefineGoalWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, text string) (ret workorchdefinitioncontract.Goal, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Goal, error) {
		return definitionports.DefineOrConsolidateWorkspaceGoalView(ctx, hub, common.WorkspaceID(workspaceID), text)
	})
}

func DefineGoalWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, text string) (workorchdefinitioncontract.Goal, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Goal, error) {
		return DefineGoalWithSession(ctx, session, workspaceID, text)
	})
}

func DefineGoalFromEnv(ctx context.Context, workspaceID string, text string) (workorchdefinitioncontract.Goal, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Goal, error) {
		return DefineGoalWithSession(ctx, session, workspaceID, text)
	})
}

func UpdateGoalWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, goalID string, text string) (ret workorchdefinitioncontract.Goal, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Goal, error) {
		return definitionports.UpdateGoalView(ctx, hub, common.WorkspaceID(workspaceID), common.GoalID(goalID), text)
	})
}

func UpdateGoalWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, goalID string, text string) (workorchdefinitioncontract.Goal, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Goal, error) {
		return UpdateGoalWithSession(ctx, session, workspaceID, goalID, text)
	})
}

func UpdateGoalFromEnv(ctx context.Context, workspaceID string, goalID string, text string) (workorchdefinitioncontract.Goal, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Goal, error) {
		return UpdateGoalWithSession(ctx, session, workspaceID, goalID, text)
	})
}

func ReadGoalWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, goalID string) (ret workorchdefinitioncontract.Goal, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.Goal, error) {
		return definitionports.ReadGoalView(ctx, hub, common.WorkspaceID(workspaceID), common.GoalID(goalID))
	})
}

func ReadGoalWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, goalID string) (workorchdefinitioncontract.Goal, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.Goal, error) {
		return ReadGoalWithSession(ctx, session, workspaceID, goalID)
	})
}

func ListGoalsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret []workorchdefinitioncontract.Goal, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.Goal, error) {
		return definitionports.ListConsolidatedWorkspaceGoalViews(ctx, hub, common.WorkspaceID(workspaceID))
	})
}

func ListGoalsWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string) ([]workorchdefinitioncontract.Goal, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.Goal, error) {
		return ListGoalsWithSession(ctx, session, workspaceID)
	})
}
