package repository

import (
	"context"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

type DecisionTicketRepository interface {
	Create(context.Context, *governancemodel.Ticket) error
	Get(context.Context, common.TicketID) (*governancemodel.Ticket, error)
	List(context.Context) ([]*governancemodel.Ticket, error)
	ListByRunID(context.Context, common.RunID) ([]*governancemodel.Ticket, error)
	ListByWorkspaceID(context.Context, common.WorkspaceID) ([]*governancemodel.Ticket, error)
	Update(context.Context, *governancemodel.Ticket) error
	Delete(context.Context, common.TicketID) error
}
