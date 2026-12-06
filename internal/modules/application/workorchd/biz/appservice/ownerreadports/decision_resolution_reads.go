package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

func ReadDecisionResolutionByTicketOwnerCommand(ctx context.Context, hub magicevent.Hub, ticketID common.TicketID) (*governancemodel.Resolution, error) {
	if hub == nil || ticketID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	record, err := views.Governance.GetResolution(ctx, workspaceID, ticketID)
	if err != nil {
		return nil, err
	}
	cloned := record.Clone()
	return &governancemodel.Resolution{
		ID:                 cloned.ID,
		TicketID:           cloned.TicketID,
		ResolvedAt:         cloned.ResolvedAt,
		Type:               cloned.Type,
		Payload:            cloned.Payload,
		ContinuationAction: cloned.ContinuationAction,
		ResumeRunID:        cloned.ResumeRunID,
		SuccessorRunID:     cloned.SuccessorRunID,
	}, nil
}
