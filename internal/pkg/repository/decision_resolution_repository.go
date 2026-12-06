package repository

import (
	"context"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

type DecisionResolutionRepository interface {
	Create(context.Context, *governancemodel.Resolution) error
	GetByTicketID(context.Context, common.TicketID) (*governancemodel.Resolution, error)
	DeleteByTicketID(context.Context, common.TicketID) error
}
