package repository

import (
	"context"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

type ApprovalRepository interface {
	Create(context.Context, *governancemodel.Approval) error
	Get(context.Context, common.ApprovalID) (*governancemodel.Approval, error)
	GetScoped(context.Context, common.WorkspaceID, common.RunID, common.ApprovalID) (*governancemodel.Approval, error)
	List(context.Context) ([]*governancemodel.Approval, error)
	ListByRunID(context.Context, common.RunID) ([]*governancemodel.Approval, error)
	ListByRunScope(context.Context, common.WorkspaceID, common.RunID) ([]*governancemodel.Approval, error)
	ListByWorkspaceID(context.Context, common.WorkspaceID) ([]*governancemodel.Approval, error)
	Update(context.Context, *governancemodel.Approval) error
	Delete(context.Context, common.ApprovalID) error
	DeleteScoped(context.Context, common.WorkspaceID, common.RunID, common.ApprovalID) error
}
