package readmodelcore

import (
	"context"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type AutoGovernanceTraceReader interface {
	List(context.Context, workorchprojectioncontract.AutoGovernanceTraceQuery) ([]*governancemodel.AutoGovernanceTrace, error)
}

type DecisionTicketReader interface {
	Get(context.Context, common.TicketID) (*governancemodel.Ticket, error)
	List(context.Context) ([]*governancemodel.Ticket, error)
	ListByRunID(context.Context, common.RunID) ([]*governancemodel.Ticket, error)
	ListByWorkspaceID(context.Context, common.WorkspaceID) ([]*governancemodel.Ticket, error)
}

type DecisionResolutionReader interface {
	GetByTicketID(context.Context, common.TicketID) (*governancemodel.Resolution, error)
}

type ApprovalReader interface {
	Get(context.Context, common.ApprovalID) (*governancemodel.Approval, error)
	List(context.Context) ([]*governancemodel.Approval, error)
	ListByRunID(context.Context, common.RunID) ([]*governancemodel.Approval, error)
	ListByWorkspaceID(context.Context, common.WorkspaceID) ([]*governancemodel.Approval, error)
}
