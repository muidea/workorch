package governanceports

import (
	"context"
	"errors"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func ReadDecisionResolutionByTicket(ctx context.Context, hub magicevent.Hub, ticketID common.TicketID) (*governancemodel.Resolution, error) {
	return ownerreadports.ReadDecisionResolutionByTicketOwnerCommand(ctx, hub, ticketID)
}

func ResolutionForTicket(ctx context.Context, hub magicevent.Hub, item *governancemodel.Ticket) (*governancemodel.Resolution, error) {
	if item == nil || hub == nil || item.State != common.DecisionTicketStateResolved {
		return nil, nil
	}
	resolutionCtx := contextWithGovernanceScope(ctx, item.WorkspaceID)
	resolution, err := ReadDecisionResolutionByTicket(resolutionCtx, hub, item.ID)
	if errors.Is(err, common.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return resolution, nil
}

func ResolutionsForTickets(ctx context.Context, hub magicevent.Hub, items []*governancemodel.Ticket) (map[string]*governancemodel.Resolution, error) {
	ret := make(map[string]*governancemodel.Resolution, len(items))
	for _, item := range items {
		if item == nil || item.State != common.DecisionTicketStateResolved {
			continue
		}
		resolution, err := ResolutionForTicket(ctx, hub, item)
		if err != nil {
			return nil, err
		}
		if resolution != nil {
			ret[decisionResolutionMapKey(item)] = resolution
		}
	}
	return ret, nil
}

func decisionResolutionMapKey(item *governancemodel.Ticket) string {
	if item == nil {
		return ""
	}
	return string(item.WorkspaceID) + "\x00" + string(item.ID)
}
