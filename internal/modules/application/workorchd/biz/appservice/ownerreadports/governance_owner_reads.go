package ownerreadports

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: publisher.go

const sourceModule = "application/workorchd/appservice"

func workspaceScopeFromContext(ctx context.Context) common.WorkspaceID {
	return common.RuntimeWorkspaceIDFromContext(ctx)
}

// source: approval_read.go

func ReadApprovalByOwnerCommand(ctx context.Context, hub magicevent.Hub, approvalID common.ApprovalID) (*governancemodel.Approval, error) {
	if hub == nil || approvalID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	record, err := views.Governance.GetApproval(ctx, workspaceID, approvalID)
	if err != nil {
		return nil, err
	}
	return approvalModelFromRecord(record), nil
}

// source: approval_reads.go

func ListApprovalsByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]*governancemodel.Approval, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Governance.ListApprovals(ctx)
	if err != nil {
		return nil, err
	}
	return approvalModelsFromRecords(records), nil
}

func ListApprovalsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*governancemodel.Approval, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Governance.ListApprovalsByRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return approvalModelsFromRecords(records), nil
}

func ListApprovalsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*governancemodel.Approval, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Governance.ListApprovalsByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return approvalModelsFromRecords(records), nil
}

func approvalModelsFromRecords(records []workorchprojectioncontract.ApprovalRecord) []*governancemodel.Approval {
	ret := make([]*governancemodel.Approval, 0, len(records))
	for _, record := range records {
		ret = append(ret, approvalModelFromRecord(record))
	}
	return ret
}

func approvalModelFromRecord(record workorchprojectioncontract.ApprovalRecord) *governancemodel.Approval {
	cloned := record.Clone()
	var runtimeBinding *governancemodel.RuntimeGovernanceBinding
	if cloned.RuntimeGovernance != nil {
		b := cloned.RuntimeGovernance
		runtimeBinding = &governancemodel.RuntimeGovernanceBinding{
			AuthoritySnapshotID: b.AuthoritySnapshotID,
			DispatchID:          b.DispatchID,
			DependencyKind:      b.DependencyKind,
			SubjectRef:          b.SubjectRef,
			RequestedAction:     b.RequestedAction,
			RiskLevel:           b.RiskLevel,
			AuthorizationHash:   b.AuthorizationHash,
		}
	}
	var proposal *governancemodel.ResolutionProposal
	if cloned.ResolutionProposal != nil {
		p := cloned.ResolutionProposal
		proposal = &governancemodel.ResolutionProposal{
			ResolutionID: p.ResolutionID,
			TargetState:  p.TargetState,
			Principal: governancemodel.ApprovalResolutionPrincipal{
				Kind:      governancemodel.ApprovalResolutionPrincipalKind(p.Principal.Kind),
				SubjectID: p.Principal.SubjectID,
			},
			Context:                           p.Context,
			State:                             governancemodel.ResolutionProposalState(p.State),
			FailureClass:                      p.FailureClass,
			FailureReason:                     p.FailureReason,
			ProposedAt:                        p.ProposedAt,
			CommittedAt:                       p.CommittedAt,
			EvidenceRecordedAt:                p.EvidenceRecordedAt,
			ResolutionNotificationPublishedAt: p.ResolutionNotificationPublishedAt,
		}
	}
	return &governancemodel.Approval{
		ID:                                cloned.ID,
		WorkspaceID:                       cloned.WorkspaceID,
		RunID:                             cloned.RunID,
		StepID:                            cloned.StepID,
		Reason:                            cloned.Reason,
		Action:                            cloned.Action,
		Context:                           cloned.Context,
		ResolutionContext:                 cloned.ResolutionContext,
		State:                             cloned.State,
		AutoGovernance:                    cloned.AutoGovernance,
		ResolutionID:                      cloned.ResolutionID,
		ResolutionPrincipal:               governancemodel.ApprovalResolutionPrincipal{Kind: governancemodel.ApprovalResolutionPrincipalKind(cloned.ResolutionPrincipal.Kind), SubjectID: cloned.ResolutionPrincipal.SubjectID},
		RuntimeGovernance:                 runtimeBinding,
		ResolutionProposal:                proposal,
		EvidenceRecordedAt:                cloned.EvidenceRecordedAt,
		ResolutionNotificationPublishedAt: cloned.ResolutionNotificationPublishedAt,
		ResolvedAt:                        cloned.ResolvedAt,
		ResolvedBy:                        cloned.ResolvedBy,
		CreatedAt:                         cloned.CreatedAt,
		UpdatedAt:                         cloned.UpdatedAt,
	}
}

// source: decision_resolution_reads.go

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

// source: decision_ticket_read.go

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

// source: governance_reads.go

func ListAutoGovernanceTracesByOwnerCommand(ctx context.Context, hub magicevent.Hub, query workorchprojectioncontract.AutoGovernanceTraceQuery) ([]*governancemodel.AutoGovernanceTrace, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Governance.ListAutoGovernanceTraces(ctx, query)
	if err != nil {
		return nil, err
	}
	ret := make([]*governancemodel.AutoGovernanceTrace, 0, len(records))
	for _, record := range records {
		ret = append(ret, autoGovernanceTraceModelFromRecord(record))
	}
	return ret, nil
}

func autoGovernanceTraceModelFromRecord(record workorchprojectioncontract.AutoGovernanceTraceRecord) *governancemodel.AutoGovernanceTrace {
	cloned := record.Clone()
	return &governancemodel.AutoGovernanceTrace{
		ID:                 cloned.ID,
		WorkspaceID:        cloned.WorkspaceID,
		RunID:              cloned.RunID,
		StepID:             cloned.StepID,
		ItemType:           cloned.ItemType,
		ItemID:             cloned.ItemID,
		Action:             cloned.Action,
		RiskLevel:          cloned.RiskLevel,
		Confidence:         cloned.Confidence,
		PolicyMatched:      cloned.PolicyMatched,
		PolicyBlocked:      cloned.PolicyBlocked,
		BudgetBefore:       cloned.BudgetBefore,
		BudgetAfter:        cloned.BudgetAfter,
		Reason:             cloned.Reason,
		EvidenceRefs:       cloned.EvidenceRefs,
		PromptFingerprint:  cloned.PromptFingerprint,
		LLMProviderID:      cloned.LLMProviderID,
		LLMModel:           cloned.LLMModel,
		LLMDecisionPreview: cloned.LLMDecisionPreview,
		Status:             governancemodel.AutoGovernanceTraceState(cloned.Status),
		OccurredAt:         cloned.OccurredAt,
	}
}

// source: decision_reads.go

func ListDecisionTicketsByWorkspaceOwnerPage(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, cursor string, limit int) ([]*governancemodel.Ticket, string, error) {
	items, err := ListDecisionTicketsByWorkspaceOwnerCommand(ctx, hub, workspaceID)
	if err != nil {
		return nil, "", err
	}
	return paginateDecisionTicketModels(items, cursor, limit)
}

func ListDecisionTicketsOwnerPage(ctx context.Context, hub magicevent.Hub, cursor string, limit int) ([]*governancemodel.Ticket, string, error) {
	items, err := ListDecisionTicketsByOwnerCommand(ctx, hub)
	if err != nil {
		return nil, "", err
	}
	return paginateDecisionTicketModels(items, cursor, limit)
}

func ListDecisionTicketsByRunOwnerPage(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, runID common.RunID, cursor string, limit int) ([]*governancemodel.Ticket, string, error) {
	if hub == nil || workspaceID == "" || runID == "" {
		return nil, "", common.ErrInvalidArgument
	}
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, "", err
	}
	if views.Governance == nil {
		return nil, "", common.ErrNotFound
	}
	records, err := views.Governance.ListTicketsByRun(commandCtx, workspaceID, runID)
	if err != nil {
		return nil, "", err
	}
	return paginateDecisionTicketModels(decisionTicketModelsFromRecords(records), cursor, limit)
}

func ListDecisionTicketsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*governancemodel.Ticket, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Governance.ListTicketsByWorkspace(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	return decisionTicketModelsFromRecords(records), nil
}

func ListDecisionTicketsByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]*governancemodel.Ticket, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Governance.ListTickets(ctx)
	if err != nil {
		return nil, err
	}
	return decisionTicketModelsFromRecords(records), nil
}

func ListDecisionTicketsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*governancemodel.Ticket, error) {
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if hub == nil || workspaceID == "" || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Governance.ListTicketsByRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return decisionTicketModelsFromRecords(records), nil
}

func paginateDecisionTicketModels(items []*governancemodel.Ticket, cursor string, limit int) ([]*governancemodel.Ticket, string, error) {
	cursor, limit, err := governanceevents.NormalizeListWindow(cursor, limit)
	if err != nil {
		return nil, "", err
	}
	start := 0
	for start < len(items) && compareDecisionTicketCursor(items[start], cursor) <= 0 {
		start++
	}
	end := start + limit
	if end > len(items) {
		end = len(items)
	}
	page := governancemodel.CloneTickets(items[start:end])
	next := ""
	if end < len(items) && len(page) > 0 {
		next = governanceevents.TicketCursor(page[len(page)-1])
	}
	return page, next, nil
}

func compareDecisionTicketCursor(item *governancemodel.Ticket, cursor string) int {
	if cursor == "" {
		return 1
	}
	workspaceID, remainder, ok := strings.Cut(cursor, "\x00")
	if !ok {
		return strings.Compare(governanceevents.TicketCursor(item), cursor)
	}
	runID, ticketID, ok := strings.Cut(remainder, "\x00")
	if !ok || strings.Contains(ticketID, "\x00") || item == nil {
		return strings.Compare(governanceevents.TicketCursor(item), cursor)
	}
	if value := strings.Compare(string(item.WorkspaceID), workspaceID); value != 0 {
		return value
	}
	if value := strings.Compare(string(item.RunID), runID); value != 0 {
		return value
	}
	return strings.Compare(string(item.ID), ticketID)
}

func decisionTicketModelsFromRecords(records []workorchprojectioncontract.GovernanceTicketRecord) []*governancemodel.Ticket {
	ret := make([]*governancemodel.Ticket, 0, len(records))
	for _, record := range records {
		ret = append(ret, decisionTicketModelFromRecord(record))
	}
	return ret
}

func decisionTicketModelFromRecord(record workorchprojectioncontract.GovernanceTicketRecord) *governancemodel.Ticket {
	cloned := record.Clone()
	var clar *governancemodel.DefinitionClarificationBinding
	if cloned.DefinitionClarification != nil {
		c := cloned.DefinitionClarification
		clar = &governancemodel.DefinitionClarificationBinding{
			Class:                       governancemodel.DefinitionClarificationClass(c.Class),
			SchemaVersion:               c.SchemaVersion,
			OpenBindingHash:             c.OpenBindingHash,
			RequiredActionKind:          c.RequiredActionKind,
			CandidateID:                 c.CandidateID,
			CandidateRevision:           c.CandidateRevision,
			CandidateHash:               c.CandidateHash,
			ViolationOrGapCode:          c.ViolationOrGapCode,
			CanonicalSignatureVersion:   c.CanonicalSignatureVersion,
			CanonicalSignature:          c.CanonicalSignature,
			CanonicalSignatureHash:      c.CanonicalSignatureHash,
			OffendingRefs:               c.OffendingRefs,
			DefinitionRevision:          c.DefinitionRevision,
			StartupInputHash:            c.StartupInputHash,
			AuthoritySnapshotID:         c.AuthoritySnapshotID,
			ClarificationDispatchID:     c.ClarificationDispatchID,
			FocusRef:                    c.FocusRef,
			LogicalRequestID:            c.LogicalRequestID,
			SemanticDocumentHash:        c.SemanticDocumentHash,
			ResolutionID:                c.ResolutionID,
			ResolutionBindingHash:       c.ResolutionBindingHash,
			ResolutionCandidateID:       c.ResolutionCandidateID,
			ResolutionCandidateRevision: c.ResolutionCandidateRevision,
			ResolutionCandidateHash:     c.ResolutionCandidateHash,
			AdmissionResultHash:         c.AdmissionResultHash,
			ReplacementIntentID:         c.ReplacementIntentID,
			ReplacementIntentHash:       c.ReplacementIntentHash,
			SuccessorDefinitionRevision: c.SuccessorDefinitionRevision,
			SuccessorStartupInputHash:   c.SuccessorStartupInputHash,
		}
	}
	var proposal *governancemodel.RuntimeGovernanceResolutionProposal
	if cloned.RuntimeGovernanceProposal != nil {
		p := cloned.RuntimeGovernanceProposal
		proposal = &governancemodel.RuntimeGovernanceResolutionProposal{
			ResolutionID:                      p.ResolutionID,
			ResolutionType:                    p.ResolutionType,
			Payload:                           p.Payload,
			ContinuationAction:                p.ContinuationAction,
			ResumeRunID:                       p.ResumeRunID,
			SuccessorRunID:                    p.SuccessorRunID,
			PayloadHash:                       p.PayloadHash,
			State:                             governancemodel.RuntimeGovernanceResolutionProposalState(p.State),
			FailureClass:                      p.FailureClass,
			FailureReason:                     p.FailureReason,
			CreatedAt:                         p.CreatedAt,
			UpdatedAt:                         p.UpdatedAt,
			EvidenceRecordedAt:                p.EvidenceRecordedAt,
			ResolutionNotificationPublishedAt: p.ResolutionNotificationPublishedAt,
		}
	}
	var revisions []governancemodel.ContractChangeRevision
	if cloned.ContractChangeRevisions != nil {
		revisions = make([]governancemodel.ContractChangeRevision, 0, len(cloned.ContractChangeRevisions))
		for _, rev := range cloned.ContractChangeRevisions {
			diffs := make([]governancemodel.ContractChangeDifference, 0, len(rev.Proposal.Differences))
			for _, d := range rev.Proposal.Differences {
				diffs = append(diffs, governancemodel.ContractChangeDifference{
					ItemID:         d.ItemID,
					Kind:           d.Kind,
					Action:         d.Action,
					OriginalText:   d.OriginalText,
					ProposedText:   d.ProposedText,
					SemanticChange: d.SemanticChange,
				})
			}
			impacts := make([]governancemodel.ContractChangeImpact, 0, len(rev.Proposal.Impacts))
			for _, imp := range rev.Proposal.Impacts {
				impacts = append(impacts, governancemodel.ContractChangeImpact{
					SubjectID:        imp.SubjectID,
					Kind:             imp.Kind,
					ProposedHandling: imp.ProposedHandling,
					Reason:           imp.Reason,
				})
			}
			var finalCandidate *governancemodel.ContractChangeCandidate
			if rev.Proposal.FinalCandidate != nil {
				finalCandidate = &governancemodel.ContractChangeCandidate{
					ID:       rev.Proposal.FinalCandidate.ID,
					Revision: rev.Proposal.FinalCandidate.Revision,
					Hash:     rev.Proposal.FinalCandidate.Hash,
				}
			}
			revisions = append(revisions, governancemodel.ContractChangeRevision{
				RequestID:    rev.RequestID,
				Revision:     rev.Revision,
				Hash:         rev.Hash,
				RegisteredAt: rev.RegisteredAt,
				Proposal: governancemodel.ContractChangeProposal{
					SchemaVersion:                    rev.Proposal.SchemaVersion,
					WorkspaceID:                      rev.Proposal.WorkspaceID,
					RunID:                            rev.Proposal.RunID,
					BaseDefinitionRevision:           rev.Proposal.BaseDefinitionRevision,
					BaseStartupInputHash:             rev.Proposal.BaseStartupInputHash,
					BaseInputRevision:                rev.Proposal.BaseInputRevision,
					BaseInputHash:                    rev.Proposal.BaseInputHash,
					ProposedBy:                       rev.Proposal.ProposedBy,
					TriggerFacts:                     rev.Proposal.TriggerFacts,
					Discovery:                        rev.Proposal.Discovery,
					RootCauseOrUnknown:               rev.Proposal.RootCauseOrUnknown,
					WhyChange:                        rev.Proposal.WhyChange,
					EvidenceRefs:                     rev.Proposal.EvidenceRefs,
					EvidenceGaps:                     rev.Proposal.EvidenceGaps,
					Differences:                      diffs,
					Alternatives:                     rev.Proposal.Alternatives,
					NoChangeConsequences:             rev.Proposal.NoChangeConsequences,
					UnaffectedContinuationConditions: rev.Proposal.UnaffectedContinuationConditions,
					Impacts:                          impacts,
					EffectsAndReceipts:               rev.Proposal.EffectsAndReceipts,
					OutstandingCosts:                 rev.Proposal.OutstandingCosts,
					ReservedBudget:                   rev.Proposal.ReservedBudget,
					AdditionalCostDurationRisk:       rev.Proposal.AdditionalCostDurationRisk,
					RequiredAuthorization:            rev.Proposal.RequiredAuthorization,
					DecisionScope:                    rev.Proposal.DecisionScope,
					ApplicationConditions:            rev.Proposal.ApplicationConditions,
					RecoveryRestrictions:             rev.Proposal.RecoveryRestrictions,
					FinalCandidate:                   finalCandidate,
				},
			})
		}
	}
	return &governancemodel.Ticket{
		ID:                                cloned.ID,
		WorkspaceID:                       cloned.WorkspaceID,
		RunID:                             cloned.RunID,
		StepID:                            cloned.StepID,
		Reason:                            cloned.Reason,
		DecisionKind:                      cloned.DecisionKind,
		Question:                          cloned.Question,
		Context:                           cloned.Context,
		State:                             cloned.State,
		AutoGovernance:                    cloned.AutoGovernance,
		FailureClass:                      cloned.FailureClass,
		FailureSignature:                  cloned.FailureSignature,
		AllowedRecoveryActions:            cloned.AllowedRecoveryActions,
		DefinitionClarification:           clar,
		RuntimeGovernanceProposal:         proposal,
		ContractChangeRevisions:           revisions,
		ResolvedAt:                        cloned.ResolvedAt,
		ResolvedBy:                        cloned.ResolvedBy,
		CreatedAt:                         cloned.CreatedAt,
		UpdatedAt:                         cloned.UpdatedAt,
		CreatedNotificationPublishedAt:    cloned.CreatedNotificationPublishedAt,
		ResolutionNotificationPublishedAt: cloned.ResolutionNotificationPublishedAt,
	}
}
