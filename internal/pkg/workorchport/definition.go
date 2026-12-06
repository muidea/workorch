package workorchport

import (
	"context"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

type GoalBackend interface {
	Define(ctx context.Context, wsID common.WorkspaceID, text string) (*workorchdefinitioncontract.Goal, error)
	List(ctx context.Context, wsID common.WorkspaceID) ([]workorchdefinitioncontract.Goal, error)
	Get(ctx context.Context, wsID common.WorkspaceID, id common.GoalID) (*workorchdefinitioncontract.Goal, error)
	Update(ctx context.Context, wsID common.WorkspaceID, id common.GoalID, text string) (*workorchdefinitioncontract.Goal, error)
}

type DoDBackend interface {
	Define(ctx context.Context, wsID common.WorkspaceID, items []string) (*workorchdefinitioncontract.DoD, error)
	List(ctx context.Context, wsID common.WorkspaceID) ([]workorchdefinitioncontract.DoD, error)
	Get(ctx context.Context, wsID common.WorkspaceID, id common.DoDID) (*workorchdefinitioncontract.DoD, error)
	Update(ctx context.Context, wsID common.WorkspaceID, id common.DoDID, items []string) (*workorchdefinitioncontract.DoD, error)
}
