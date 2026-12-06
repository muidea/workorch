package governance

import (
	"context"
	"fmt"

	magicevent "github.com/muidea/magicCommon/event"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/events"
)

func (m *Biz) publishTicketCreated(ctx context.Context, ticket *governancemodel.Ticket) error {
	if m == nil || m.EventHub() == nil || ticket == nil {
		return nil
	}
	data := ticketChangedData(ticket)
	event := magicevent.NewEventWithContext(governanceevents.TopicTicketCreated, governancecommon.ModuleID, governanceevents.DecisionNotificationDestination, magicevent.NewHeader(), ctx, data)
	m.bindDecisionNotificationLane(event, ticket)
	m.PostEvent(event)
	if m.traces != nil && m.ticketReader != nil && m.runs != nil && m.workspaceDefs != nil && m.memoryItems != nil && m.resolve != nil {
		m.enqueueTicketCreated(data)
	}
	return nil
}

func (m *Biz) ensureTicketCreatedNotification(ctx context.Context, ticket *governancemodel.Ticket) error {
	if ticket == nil {
		return nil
	}
	if ticket.CreatedNotificationPublishedAt != "" {
		return nil
	}
	if err := m.publishTicketCreated(ctx, ticket); err != nil {
		return err
	}
	updated, err := m.decisionService.MarkTicketCreatedNotificationPublished(ctx, ticket)
	if err != nil {
		return err
	}
	*ticket = *updated
	return nil
}

func (m *Biz) recordAndPublishResolvedTicket(ctx context.Context, ticket *governancemodel.Ticket, resolution *governancemodel.Resolution, transitioned bool) error {
	runtimeProposal := ticket != nil && ticket.DecisionKind == "runtime_governance" && ticket.RuntimeGovernanceProposal != nil &&
		ticket.RuntimeGovernanceProposal.State == governancemodel.RuntimeGovernanceResolutionProposalCommitted
	workspacePreSealClarification := isWorkspacePreSealDefinitionClarification(ticket)

	// A pre-seal Definition clarification is workspace-scoped and deliberately
	// has no Run. Its dedicated resolution result plus TicketResolved
	// notification are the complete delivery contract. Sending it through the
	// run-scoped Orchestrator evidence command would make a valid admission
	// resolution fail after Decision has already persisted it.
	if !workspacePreSealClarification && (!runtimeProposal || ticket.RuntimeGovernanceProposal.EvidenceRecordedAt == "") {
		if err := m.recordDecisionResolutionEvidence(ctx, ticket, resolution); err != nil {
			return err
		}
		if runtimeProposal {
			updated, err := m.decisionService.MarkRuntimeGovernanceEvidenceRecorded(ctx, ticket)
			if err != nil {
				return err
			}
			*ticket = *updated
		}
	}
	shouldPublish := transitioned
	if runtimeProposal {
		shouldPublish = shouldPublish || ticket.RuntimeGovernanceProposal.ResolutionNotificationPublishedAt == ""
	} else if ticket != nil {
		shouldPublish = shouldPublish || ticket.ResolutionNotificationPublishedAt == ""
	}
	if !shouldPublish {
		return nil
	}
	if m == nil || m.EventHub() == nil || ticket == nil || resolution == nil {
		return nil
	}
	data := governanceevents.TicketResolvedData{
		NotificationID:     decisionResolvedNotificationID(ticket, resolution),
		Ticket:             ticketChangedData(ticket),
		ResolutionID:       resolution.ID,
		ResolutionType:     resolution.Type,
		ResolutionPayload:  resolution.Payload.Clone().Fields,
		ContinuationAction: resolution.ContinuationAction,
		ResumeRunID:        resolution.ResumeRunID,
		SuccessorRunID:     resolution.SuccessorRunID,
	}
	event := magicevent.NewEventWithContext(governanceevents.TopicTicketResolved, governancecommon.ModuleID, governanceevents.DecisionNotificationDestination, magicevent.NewHeader(), ctx, data)
	m.bindDecisionNotificationLane(event, ticket)
	m.PostEvent(event)
	if runtimeProposal {
		updated, err := m.decisionService.MarkRuntimeGovernanceNotificationPublished(ctx, ticket)
		if err != nil {
			return err
		}
		*ticket = *updated
	} else {
		updated, err := m.decisionService.MarkResolutionNotificationPublished(ctx, ticket)
		if err != nil {
			return err
		}
		*ticket = *updated
	}
	return nil
}

func isWorkspacePreSealDefinitionClarification(ticket *governancemodel.Ticket) bool {
	return ticket != nil &&
		ticket.DecisionKind == "workspace_definition_clarification" &&
		ticket.RunID == "" &&
		ticket.StepID == "" &&
		ticket.DefinitionClarification != nil &&
		ticket.DefinitionClarification.Class == governancemodel.DefinitionClarificationWorkspacePreSeal
}

func ticketChangedData(ticket *governancemodel.Ticket) governanceevents.TicketChangedData {
	if ticket == nil {
		return governanceevents.TicketChangedData{}
	}
	return governanceevents.TicketChangedData{
		NotificationID: decisionCreatedNotificationID(ticket),
		TicketID:       ticket.ID,
		WorkspaceID:    ticket.WorkspaceID,
		RunID:          ticket.RunID,
		StepID:         ticket.StepID,
		Reason:         ticket.Reason,
		DecisionKind:   ticket.DecisionKind,
		State:          ticket.State,
	}
}

func decisionCreatedNotificationID(ticket *governancemodel.Ticket) string {
	if ticket == nil || ticket.WorkspaceID == "" || ticket.ID == "" {
		return ""
	}
	return fmt.Sprintf("decision-notification/created/%s/%s", ticket.WorkspaceID, ticket.ID)
}

func decisionResolvedNotificationID(ticket *governancemodel.Ticket, resolution *governancemodel.Resolution) string {
	if ticket == nil || resolution == nil || ticket.WorkspaceID == "" || ticket.ID == "" || resolution.ID == "" {
		return ""
	}
	return fmt.Sprintf("decision-notification/resolved/%s/%s/%s", ticket.WorkspaceID, ticket.ID, resolution.ID)
}

func (m *Biz) bindDecisionNotificationLane(event magicevent.Event, ticket *governancemodel.Ticket) {
	if event == nil || ticket == nil {
		return
	}
	event.BindLaneKey(events.EventHubLaneKeyFor(governanceevents.Contracts(), event.ID(), eventcontract.LaneScope{
		SubjectType: "decision_ticket",
		SubjectID:   string(ticket.ID),
		WorkspaceID: string(ticket.WorkspaceID),
		RunID:       string(ticket.RunID),
		StepID:      string(ticket.StepID),
	}))
}
