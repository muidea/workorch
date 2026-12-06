package governance

import (
	"context"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func ticketMatchesDecisionScope(item *governancemodel.Ticket, scope governanceCommandScope) bool {
	return item != nil && scope.matches(item.WorkspaceID, item.RunID, item.StepID)
}

func filterTicketsByDecisionScope(items []*governancemodel.Ticket, scope governanceCommandScope) []*governancemodel.Ticket {
	return filterByGovernanceScope(items, scope, ticketMatchesDecisionScope)
}

func (m *Biz) resolveResolutionTicketContextForCommand(ctx context.Context, ticketID common.TicketID, scope governanceCommandScope) (context.Context, error) {
	if ticketID == "" {
		return ctx, common.ErrInvalidArgument
	}
	if m == nil || m.tickets == nil {
		return ctx, common.ErrInvalidArgument
	}
	if !scope.hasScope() {
		ticket, err := m.resolveUniqueTicketForUnscopedCommand(ctx, ticketID)
		if err != nil {
			return ctx, err
		}
		if ticket.WorkspaceID != "" {
			var bindErr error
			ctx, bindErr = common.BindRuntimeWorkspaceContext(ctx, ticket.WorkspaceID)
			if bindErr != nil {
				return ctx, bindErr
			}
		}
		return ctx, nil
	}
	item, err := m.tickets.Get(ctx, ticketID)
	if err != nil {
		return ctx, err
	}
	if !ticketMatchesDecisionScope(item, scope) {
		return ctx, common.ErrNotFound
	}
	if item.WorkspaceID != "" {
		var bindErr error
		ctx, bindErr = common.BindRuntimeWorkspaceContext(ctx, item.WorkspaceID)
		if bindErr != nil {
			return ctx, bindErr
		}
	}
	return ctx, nil
}

func (m *Biz) resolveUniqueTicketForUnscopedCommand(ctx context.Context, ticketID common.TicketID) (*governancemodel.Ticket, error) {
	if m == nil || m.tickets == nil {
		return nil, common.ErrInvalidArgument
	}
	return resolveUniqueByID(ctx, ticketID, m.tickets.List, func(item *governancemodel.Ticket) common.TicketID {
		return item.ID
	})
}
