package governanceports

import (
	"context"
	"errors"
	"fmt"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/governancecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelprojection"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	workorchevents "github.com/muidea/workorch/internal/pkg/events"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: commands.go

// Package governanceports contains EventHub-backed ports for governance owner
// read and resolve commands.

// source: read_views.go

// Package governanceports exposes EventHub-backed governance read and
// resolution views for application services.

// source: scope.go

func contextWithGovernanceScope(ctx context.Context, scope common.WorkspaceID) context.Context {
	if scope == "" {
		return ctx
	}
	return common.ContextWithRuntimeWorkspaceID(ctx, scope)
}

// source: decision_views.go

func DecisionView(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, ticketID common.TicketID, scope common.WorkspaceID) (workorchprojectioncontract.Decision, error) {
	item, err := ReadDecisionTicket(contextWithGovernanceScope(ctx, scope), hub, ticketID)
	if err != nil {
		return workorchprojectioncontract.Decision{}, err
	}
	return DecisionViewForTicket(ctx, hub, traces, item, scope)
}

func DecisionViewForTicket(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, item *governancemodel.Ticket, scope common.WorkspaceID) (workorchprojectioncontract.Decision, error) {
	if err := governancecore.EnsureDecisionTicketWorkspaceScope(scope, item); err != nil {
		return workorchprojectioncontract.Decision{}, err
	}
	resolution, err := ResolutionForTicket(ctx, hub, item)
	if err != nil {
		return workorchprojectioncontract.Decision{}, err
	}
	autoGovernance, err := governancecore.LatestAutoGovernanceSummary(ctx, traces, item.WorkspaceID, item.RunID, "ticket", string(item.ID))
	if err != nil {
		return workorchprojectioncontract.Decision{}, err
	}
	return readmodelprojection.GovernanceProjection().MapDecision(item, resolution, autoGovernance), nil
}

func DecisionViewsForQuery(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, workspaceID string, runID string) ([]workorchprojectioncontract.Decision, error) {
	candidates, err := DecisionTicketsForQuery(ctx, hub, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchprojectioncontract.Decision, 0, len(candidates))
	for _, item := range candidates {
		view, err := DecisionViewForTicket(ctx, hub, traces, item, "")
		if err != nil {
			return nil, err
		}
		ret = append(ret, view)
	}
	return ret, nil
}

// source: decision_resolution_commands.go

func ResolveDecision(ctx context.Context, hub magicevent.Hub, ticket *governancemodel.Ticket, resolutionType string, payload workorcheventpayload.Payload) (*governancemodel.Ticket, *governancemodel.Resolution, error) {
	if ticket == nil || ticket.ID == "" {
		return nil, nil, common.ErrInvalidArgument
	}
	ticketID := string(ticket.ID)
	resolutionID := "resolution-" + string(ticket.WorkspaceID) + "-" + ticketID + "-" + resolutionType
	if hub == nil {
		return nil, nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(governanceevents.TopicDecisionCommandEnsureResolved, "application/workorchd/appservice", governanceevents.CommandDestination, magicevent.NewHeader(), ctx, governanceevents.EnsureResolvedCommand{
		ResolutionID:       common.ResolutionID(resolutionID),
		TicketID:           ticket.ID,
		WorkspaceID:        ticket.WorkspaceID,
		RunID:              ticket.RunID,
		StepID:             ticket.StepID,
		DecisionKind:       ticket.DecisionKind,
		Type:               resolutionType,
		Payload:            payload.Clone().Fields,
		ContinuationAction: stringPayloadValue(payload, "continuationAction"),
		ResumeRunID:        common.RunID(stringPayloadValue(payload, "resumeRunId")),
		SuccessorRunID:     common.RunID(stringPayloadValue(payload, "successorRunId")),
	})
	ownerevent.BindLane(event, governanceevents.Contracts(), governanceevents.TopicDecisionCommandEnsureResolved, "decision_ticket", ticketID, ticket.WorkspaceID, ticket.RunID, ticket.StepID)
	response, err := ownerevent.Decision[governanceevents.EnsureResolvedResult](hub.Send(event), governanceevents.TopicDecisionCommandEnsureResolved)
	if err != nil {
		return nil, nil, err
	}
	if response.Ticket == nil {
		return nil, nil, common.ErrInvalidArgument
	}
	if response.Resolution == nil {
		return nil, nil, common.ErrInvalidArgument
	}
	return response.Ticket, response.Resolution, nil
}

func stringPayloadValue(payload workorcheventpayload.Payload, key string) string {
	value, _ := payload.String(key)
	return value
}

// source: decision_resolution_reads.go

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

// source: decision_commands.go

func ReadDecisionTicket(ctx context.Context, hub magicevent.Hub, ticketID common.TicketID) (*governancemodel.Ticket, error) {
	return ownerreadports.ReadDecisionTicketByOwnerCommand(ctx, hub, ticketID)
}

func ListDecisionTickets(ctx context.Context, hub magicevent.Hub) ([]*governancemodel.Ticket, error) {
	return ownerreadports.ListDecisionTicketsByOwnerCommand(ctx, hub)
}

func ListDecisionTicketsByWorkspace(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*governancemodel.Ticket, error) {
	return ownerreadports.ListDecisionTicketsByWorkspaceOwnerCommand(ctx, hub, workspaceID)
}

func ListDecisionTicketsByRun(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*governancemodel.Ticket, error) {
	return ownerreadports.ListDecisionTicketsByRunOwnerCommand(ctx, hub, runID)
}

func DecisionTicketsForQuery(ctx context.Context, hub magicevent.Hub, workspaceID string, runID string) ([]*governancemodel.Ticket, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	runID = strings.TrimSpace(runID)
	if workspaceID != "" {
		ctx = contextWithGovernanceScope(ctx, common.WorkspaceID(workspaceID))
	}
	var (
		items []*governancemodel.Ticket
		err   error
	)
	switch {
	case runID != "":
		items, err = ListDecisionTicketsByRun(ctx, hub, common.RunID(runID))
	case workspaceID != "":
		items, err = ListDecisionTicketsByWorkspace(ctx, hub, common.WorkspaceID(workspaceID))
	default:
		items, err = ListDecisionTickets(ctx, hub)
	}
	if err != nil {
		return nil, err
	}
	filtered := make([]*governancemodel.Ticket, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		if workspaceID != "" && string(item.WorkspaceID) != workspaceID {
			continue
		}
		if runID != "" && string(item.RunID) != runID {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered, nil
}

// source: decision_page_views.go

func DecisionPage(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, query workorchprojectioncontract.RunResourcePageQuery) (appmodelcore.DecisionPage, error) {
	query = query.Normalized(governanceevents.DefaultListLimit, governanceevents.MaxListLimit)
	workspaceID := common.WorkspaceID(strings.TrimSpace(string(query.WorkspaceID)))
	runID := common.RunID(strings.TrimSpace(string(query.RunID)))
	if workspaceID != "" {
		ctx = contextWithGovernanceScope(ctx, workspaceID)
	}
	var (
		pageTickets []*governancemodel.Ticket
		nextCursor  string
		err         error
	)
	switch {
	case runID != "" && workspaceID == "":
		return appmodelcore.DecisionPage{}, common.ErrInvalidArgument
	case runID != "":
		pageTickets, nextCursor, err = ownerreadports.ListDecisionTicketsByRunOwnerPage(ctx, hub, workspaceID, runID, query.CursorAfterID, query.Limit)
	case workspaceID != "":
		pageTickets, nextCursor, err = ownerreadports.ListDecisionTicketsByWorkspaceOwnerPage(ctx, hub, workspaceID, query.CursorAfterID, query.Limit)
	default:
		pageTickets, nextCursor, err = ownerreadports.ListDecisionTicketsOwnerPage(ctx, hub, query.CursorAfterID, query.Limit)
	}
	if err != nil {
		return appmodelcore.DecisionPage{}, err
	}
	resolutionMap, err := ResolutionsForTickets(ctx, hub, pageTickets)
	if err != nil {
		return appmodelcore.DecisionPage{}, err
	}
	decisions := make([]workorchprojectioncontract.Decision, 0, len(pageTickets))
	for _, item := range pageTickets {
		summary, err := governancecore.LatestAutoGovernanceSummary(ctx, traces, item.WorkspaceID, item.RunID, "ticket", string(item.ID))
		if err != nil {
			return appmodelcore.DecisionPage{}, err
		}
		decisions = append(decisions, readmodelprojection.GovernanceProjection().ProjectDecisionView(readmodelprojection.GovernanceProjection().MapDecision(item, resolutionMap[decisionResolutionMapKey(item)], summary)))
	}
	return appmodelcore.DecisionPage{
		WorkspaceID: string(workspaceID),
		RunID:       string(runID),
		Decisions:   decisions,
		CursorPage: workorchprojectioncontract.CursorPage{
			Limit:             query.Limit,
			CursorAfterID:     query.CursorAfterID,
			NextCursorAfterID: nextCursor,
			HasMore:           nextCursor != "",
		},
	}, nil
}

// source: definition_clarification.go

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
