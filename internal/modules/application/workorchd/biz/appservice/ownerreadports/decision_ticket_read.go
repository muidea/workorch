package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

func ReadDecisionTicketByOwnerCommand(ctx context.Context, hub magicevent.Hub, ticketID common.TicketID) (*governancemodel.Ticket, error) {
	if hub == nil || ticketID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Governance != nil {
		record, readErr := views.Governance.GetTicket(ctx, workspaceID, ticketID)
		if readErr != nil {
			return nil, readErr
		}
		return decisionTicketModelFromRecord(record), nil
	}
	event := magicevent.NewEventWithContext(governanceevents.TopicDecisionCommandGetTicket, sourceModule, governanceevents.CommandDestination, magicevent.NewHeader(), ctx, governanceevents.GetTicketCommand{
		WorkspaceID: workspaceID,
		TicketID:    ticketID,
	})
	ownerevent.BindLane(event, governanceevents.Contracts(), governanceevents.TopicDecisionCommandGetTicket, "decision_ticket", string(ticketID), workspaceID, "", "")
	response, err := ownerevent.Decision[governanceevents.GetTicketResult](hub.Send(event), governanceevents.TopicDecisionCommandGetTicket)
	if err != nil {
		return nil, err
	}
	if response.Ticket == nil {
		return nil, common.ErrInvalidArgument
	}
	return response.Ticket, nil
}
