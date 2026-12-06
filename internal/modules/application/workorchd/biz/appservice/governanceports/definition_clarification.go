package governanceports

import (
	"context"
	"fmt"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	workorchevents "github.com/muidea/workorch/internal/pkg/events"
)

const definitionClarificationSource = "application/workorchd"

func OpenWorkspaceDefinitionClarification(ctx context.Context, hub magicevent.Hub, command governanceevents.OpenWorkspaceDefinitionClarificationRequestCommand) (governanceevents.OpenWorkspaceDefinitionClarificationRequestResult, error) {
	command = command.Normalized()
	if hub == nil || command.WorkspaceID == "" {
		return governanceevents.OpenWorkspaceDefinitionClarificationRequestResult{}, common.ErrInvalidArgument
	}
	if err := command.Validate(); err != nil {
		return governanceevents.OpenWorkspaceDefinitionClarificationRequestResult{}, fmt.Errorf("%w: %v", common.ErrInvalidArgument, err)
	}
	event := magicevent.NewEventWithContext(governanceevents.TopicOpenWorkspaceDefinitionClarification, definitionClarificationSource, governanceevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	event.BindLaneKey(workorchevents.EventHubLaneKeyFor(governanceevents.Contracts(), event.ID(), eventcontract.LaneScope{SubjectType: "decision_ticket", SubjectID: string(command.TicketID), WorkspaceID: string(command.WorkspaceID)}))
	result, err := ownerevent.Decision[governanceevents.OpenWorkspaceDefinitionClarificationRequestResult](hub.Send(event), event.ID())
	if err != nil {
		return governanceevents.OpenWorkspaceDefinitionClarificationRequestResult{}, err
	}
	result = result.Normalized()
	if err := result.ValidateFor(command); err != nil {
		return governanceevents.OpenWorkspaceDefinitionClarificationRequestResult{}, fmt.Errorf("%w: Decision owner returned invalid workspace Definition clarification result: %v", common.ErrConflict, err)
	}
	return result, nil
}

func ResolveWorkspaceDefinitionClarificationByAdmission(ctx context.Context, hub magicevent.Hub, command governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionCommand) (governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionResult, error) {
	command = command.Normalized()
	if hub == nil || command.WorkspaceID == "" {
		return governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionResult{}, common.ErrInvalidArgument
	}
	if err := command.Validate(); err != nil {
		return governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionResult{}, fmt.Errorf("%w: %v", common.ErrInvalidArgument, err)
	}
	event := magicevent.NewEventWithContext(governanceevents.TopicResolveWorkspaceDefinitionClarificationByAdmission, definitionClarificationSource, governanceevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	event.BindLaneKey(workorchevents.EventHubLaneKeyFor(governanceevents.Contracts(), event.ID(), eventcontract.LaneScope{SubjectType: "decision_ticket", SubjectID: string(command.TicketID), WorkspaceID: string(command.WorkspaceID)}))
	result, err := ownerevent.Decision[governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionResult](hub.Send(event), event.ID())
	if err != nil {
		return governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionResult{}, err
	}
	result = result.Normalized()
	if err := result.ValidateFor(command); err != nil {
		return governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionResult{}, fmt.Errorf("%w: Decision owner returned invalid workspace Definition clarification resolution: %v", common.ErrConflict, err)
	}
	return result, nil
}

func ReconcileWorkspaceDefinitionClarificationCandidate(ctx context.Context, hub magicevent.Hub, command governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateCommand) (governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateResult, error) {
	command = command.Normalized()
	if hub == nil || command.OldRequest.WorkspaceID == "" {
		return governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateResult{}, common.ErrInvalidArgument
	}
	if err := command.Validate(); err != nil {
		return governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateResult{}, fmt.Errorf("%w: %v", common.ErrInvalidArgument, err)
	}
	event := magicevent.NewEventWithContext(governanceevents.TopicReconcileWorkspaceDefinitionClarificationCandidate, definitionClarificationSource, governanceevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	event.BindLaneKey(workorchevents.EventHubLaneKeyFor(governanceevents.Contracts(), event.ID(), eventcontract.LaneScope{SubjectType: "decision_ticket", SubjectID: string(command.OldRequest.TicketID), WorkspaceID: string(command.OldRequest.WorkspaceID)}))
	result, err := ownerevent.Decision[governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateResult](hub.Send(event), event.ID())
	if err != nil {
		return governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateResult{}, err
	}
	result = result.Normalized()
	if err := result.ValidateFor(command); err != nil {
		return governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateResult{}, fmt.Errorf("%w: Decision owner returned invalid workspace Definition clarification reconciliation: %v", common.ErrConflict, err)
	}
	return result, nil
}
