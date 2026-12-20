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

func DefineDoDWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, items []string) (workorchdefinitioncontract.DoD, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.DoD, error) {
		return DefineDoDWithSession(ctx, session, workspaceID, items)
	})
}

func DefineDoDFromEnv(ctx context.Context, workspaceID string, items []string) (workorchdefinitioncontract.DoD, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.DoD, error) {
		return DefineDoDWithSession(ctx, session, workspaceID, items)
	})
}

func UpdateDoDWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, dodID string, items []string) (ret workorchdefinitioncontract.DoD, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.DoD, error) {
		return definitionports.UpdateDoDView(ctx, hub, common.WorkspaceID(workspaceID), common.DoDID(dodID), items)
	})
}

func UpdateDoDWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, dodID string, items []string) (workorchdefinitioncontract.DoD, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.DoD, error) {
		return UpdateDoDWithSession(ctx, session, workspaceID, dodID, items)
	})
}

func UpdateDoDFromEnv(ctx context.Context, workspaceID string, dodID string, items []string) (workorchdefinitioncontract.DoD, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.DoD, error) {
		return UpdateDoDWithSession(ctx, session, workspaceID, dodID, items)
	})
}

func ReadDoDWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, dodID string) (ret workorchdefinitioncontract.DoD, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.DoD, error) {
		return definitionports.ReadDoDView(ctx, hub, common.WorkspaceID(workspaceID), common.DoDID(dodID))
	})
}

func ReadDoDWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, dodID string) (workorchdefinitioncontract.DoD, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.DoD, error) {
		return ReadDoDWithSession(ctx, session, workspaceID, dodID)
	})
}

func ListDoDsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret []workorchdefinitioncontract.DoD, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.DoD, error) {
		return definitionports.ListConsolidatedWorkspaceDoDViews(ctx, hub, common.WorkspaceID(workspaceID))
	})
}

func ListDoDsWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string) ([]workorchdefinitioncontract.DoD, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.DoD, error) {
		return ListDoDsWithSession(ctx, session, workspaceID)
	})
}

// source: goal_service.go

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
