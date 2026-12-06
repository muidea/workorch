package governance

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type readView struct {
	biz *Biz
}

func (b *Biz) ReadView() workorchprojectioncontract.GovernanceReadView {
	return readView{biz: b}
}

func (r readView) GetTicket(ctx context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (workorchprojectioncontract.GovernanceTicketRecord, error) {
	if r.biz == nil || ctx == nil || ticketID == "" {
		return workorchprojectioncontract.GovernanceTicketRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.GovernanceTicketRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.GovernanceTicketRecord{}, err
	}
	defer leave()
	if r.biz.tickets == nil {
		return workorchprojectioncontract.GovernanceTicketRecord{}, common.ErrInvalidArgument
	}
	commandCtx := ctx
	if workspaceID != "" {
		commandCtx, err = common.BindRuntimeWorkspaceContext(commandCtx, workspaceID)
		if err != nil {
			return workorchprojectioncontract.GovernanceTicketRecord{}, err
		}
		unlock := r.biz.lockDecisionWorkspaceMutation(workspaceID)
		defer unlock()
	}
	item, err := r.biz.tickets.Get(commandCtx, ticketID)
	if err != nil {
		return workorchprojectioncontract.GovernanceTicketRecord{}, err
	}
	if !ticketMatchesDecisionScope(item, governanceCommandScope{WorkspaceID: workspaceID}) {
		return workorchprojectioncontract.GovernanceTicketRecord{}, common.ErrNotFound
	}
	return ticketRecordFromModel(item), nil
}

func (r readView) ListTickets(ctx context.Context) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.tickets == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := r.biz.tickets.List(ctx)
	if err != nil {
		return nil, err
	}
	return ticketRecordsFromModels(sortedDecisionTickets(items)), nil
}

func (r readView) ListTicketsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.tickets == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockDecisionWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.tickets.ListByRunID(commandCtx, runID)
	if err != nil {
		return nil, err
	}
	filtered := filterTicketsByDecisionScope(items, governanceCommandScope{WorkspaceID: workspaceID, RunID: runID})
	return ticketRecordsFromModels(sortedDecisionTickets(filtered)), nil
}

func (r readView) ListTicketsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.GovernanceTicketRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.tickets == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockDecisionWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.tickets.ListByWorkspaceID(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	return ticketRecordsFromModels(sortedDecisionTickets(items)), nil
}

func (r readView) GetResolution(ctx context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (workorchprojectioncontract.GovernanceResolutionRecord, error) {
	if r.biz == nil || ctx == nil || ticketID == "" {
		return workorchprojectioncontract.GovernanceResolutionRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.GovernanceResolutionRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.GovernanceResolutionRecord{}, err
	}
	defer leave()
	if r.biz.tickets == nil || r.biz.resolutions == nil {
		return workorchprojectioncontract.GovernanceResolutionRecord{}, common.ErrInvalidArgument
	}
	commandCtx := ctx
	if workspaceID != "" {
		commandCtx, err = common.BindRuntimeWorkspaceContext(commandCtx, workspaceID)
		if err != nil {
			return workorchprojectioncontract.GovernanceResolutionRecord{}, err
		}
		unlock := r.biz.lockDecisionWorkspaceMutation(workspaceID)
		defer unlock()
	}
	resolutionCtx, err := r.biz.resolveResolutionTicketContextForCommand(commandCtx, ticketID, governanceCommandScope{WorkspaceID: workspaceID})
	if err != nil {
		return workorchprojectioncontract.GovernanceResolutionRecord{}, err
	}
	item, err := r.biz.resolutions.GetByTicketID(resolutionCtx, ticketID)
	if err != nil {
		return workorchprojectioncontract.GovernanceResolutionRecord{}, err
	}
	return resolutionRecordFromModel(item), nil
}

func (r readView) GetApproval(ctx context.Context, workspaceID common.WorkspaceID, approvalID common.ApprovalID) (workorchprojectioncontract.ApprovalRecord, error) {
	if r.biz == nil || ctx == nil || approvalID == "" {
		return workorchprojectioncontract.ApprovalRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.ApprovalRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.ApprovalRecord{}, err
	}
	defer leave()
	if r.biz.approvals == nil {
		return workorchprojectioncontract.ApprovalRecord{}, common.ErrInvalidArgument
	}
	var items []*governancemodel.Approval
	if workspaceID != "" {
		commandCtx, bindErr := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
		if bindErr != nil {
			return workorchprojectioncontract.ApprovalRecord{}, bindErr
		}
		unlock := r.biz.lockApprovalWorkspaceMutation(workspaceID)
		defer unlock()
		items, err = r.biz.approvals.ListByWorkspaceID(commandCtx, workspaceID)
	} else {
		items, err = r.biz.approvals.List(ctx)
	}
	if err != nil {
		return workorchprojectioncontract.ApprovalRecord{}, err
	}
	var match *governancemodel.Approval
	for _, item := range items {
		if item == nil || item.ID != approvalID {
			continue
		}
		if match != nil {
			return workorchprojectioncontract.ApprovalRecord{}, common.ErrConflict
		}
		match = item
	}
	if match == nil {
		return workorchprojectioncontract.ApprovalRecord{}, common.ErrNotFound
	}
	return approvalRecordFromModel(match), nil
}

func (r readView) ListApprovals(ctx context.Context) ([]workorchprojectioncontract.ApprovalRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.approvals == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := r.biz.approvals.List(ctx)
	if err != nil {
		return nil, err
	}
	return approvalRecordsFromModels(sortedApprovals(items)), nil
}

func (r readView) ListApprovalsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.ApprovalRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.approvals == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockApprovalWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.approvals.ListByRunScope(commandCtx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return approvalRecordsFromModels(sortedApprovals(items)), nil
}

func (r readView) ListApprovalsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.ApprovalRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.approvals == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockApprovalWorkspaceMutation(workspaceID)
	defer unlock()
	items, err := r.biz.approvals.ListByWorkspaceID(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	return approvalRecordsFromModels(sortedApprovals(items)), nil
}

func (r readView) ListAutoGovernanceTraces(ctx context.Context, query workorchprojectioncontract.AutoGovernanceTraceQuery) ([]workorchprojectioncontract.AutoGovernanceTraceRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	normalized, err := normalizeAutoGovernanceTraceQuery(query)
	if err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.traces == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, normalized.WorkspaceID)
	if err != nil {
		return nil, err
	}
	items, err := r.biz.traces.List(commandCtx, normalized)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchprojectioncontract.AutoGovernanceTraceRecord, 0, len(items))
	for _, item := range items {
		if item != nil {
			ret = append(ret, autoGovernanceTraceRecordFromModel(item))
		}
	}
	return ret, nil
}

func normalizeAutoGovernanceTraceQuery(query workorchprojectioncontract.AutoGovernanceTraceQuery) (workorchprojectioncontract.AutoGovernanceTraceQuery, error) {
	values := []string{
		string(query.WorkspaceID), string(query.RunID), string(query.StepID),
		query.ItemType, query.ItemID, query.Status,
	}
	for _, value := range values {
		if len(value) > governanceevents.MaxAutoGovernanceTraceQueryStringBytes || !utf8.ValidString(value) || value != strings.TrimSpace(value) {
			return workorchprojectioncontract.AutoGovernanceTraceQuery{}, fmt.Errorf("%w: governance trace query contains a noncanonical or oversized identity", common.ErrInvalidArgument)
		}
	}
	if query.WorkspaceID == "" || query.Limit < 1 || query.Limit > governanceevents.MaxAutoGovernanceTraceQueryLimit {
		return workorchprojectioncontract.AutoGovernanceTraceQuery{}, fmt.Errorf("%w: governance trace query requires workspace scope and limit between 1 and %d", common.ErrInvalidArgument, governanceevents.MaxAutoGovernanceTraceQueryLimit)
	}
	return query, nil
}

func sortedDecisionTickets(items []*governancemodel.Ticket) []*governancemodel.Ticket {
	visible := make([]*governancemodel.Ticket, 0, len(items))
	for _, item := range items {
		if item != nil {
			visible = append(visible, item)
		}
	}
	sort.Slice(visible, func(i, j int) bool {
		return compareDecisionTicketOrder(visible[i], visible[j]) < 0
	})
	return visible
}

func sortedApprovals(items []*governancemodel.Approval) []*governancemodel.Approval {
	visible := make([]*governancemodel.Approval, 0, len(items))
	for _, item := range items {
		if item != nil {
			visible = append(visible, item)
		}
	}
	sort.Slice(visible, func(i, j int) bool {
		return governanceevents.ApprovalCursor(visible[i]) < governanceevents.ApprovalCursor(visible[j])
	})
	return visible
}

func ticketRecordsFromModels(items []*governancemodel.Ticket) []workorchprojectioncontract.GovernanceTicketRecord {
	ret := make([]workorchprojectioncontract.GovernanceTicketRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, ticketRecordFromModel(item))
	}
	return ret
}

func ticketRecordFromModel(item *governancemodel.Ticket) workorchprojectioncontract.GovernanceTicketRecord {
	if item == nil {
		return workorchprojectioncontract.GovernanceTicketRecord{}
	}
	cloned := governancemodel.CloneTicket(item)
	var clar *workorchprojectioncontract.DefinitionClarificationRecord
	if cloned.DefinitionClarification != nil {
		c := cloned.DefinitionClarification
		clar = &workorchprojectioncontract.DefinitionClarificationRecord{
			Class:                       string(c.Class),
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
			OffendingRefs:               append([]string(nil), c.OffendingRefs...),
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
	var proposal *workorchprojectioncontract.RuntimeGovernanceResolutionProposalRecord
	if cloned.RuntimeGovernanceProposal != nil {
		p := cloned.RuntimeGovernanceProposal
		proposal = &workorchprojectioncontract.RuntimeGovernanceResolutionProposalRecord{
			ResolutionID:                      p.ResolutionID,
			ResolutionType:                    p.ResolutionType,
			Payload:                           p.Payload.Clone(),
			ContinuationAction:                p.ContinuationAction,
			ResumeRunID:                       p.ResumeRunID,
			SuccessorRunID:                    p.SuccessorRunID,
			PayloadHash:                       p.PayloadHash,
			State:                             string(p.State),
			FailureClass:                      p.FailureClass,
			FailureReason:                     p.FailureReason,
			CreatedAt:                         p.CreatedAt,
			UpdatedAt:                         p.UpdatedAt,
			EvidenceRecordedAt:                p.EvidenceRecordedAt,
			ResolutionNotificationPublishedAt: p.ResolutionNotificationPublishedAt,
		}
	}
	var revisions []workorchprojectioncontract.GovernanceContractChangeRevisionRecord
	if cloned.ContractChangeRevisions != nil {
		revisions = make([]workorchprojectioncontract.GovernanceContractChangeRevisionRecord, 0, len(cloned.ContractChangeRevisions))
		for _, rev := range cloned.ContractChangeRevisions {
			diffs := make([]workorchprojectioncontract.GovernanceContractChangeDifference, 0, len(rev.Proposal.Differences))
			for _, d := range rev.Proposal.Differences {
				diffs = append(diffs, workorchprojectioncontract.GovernanceContractChangeDifference{
					ItemID:         d.ItemID,
					Kind:           d.Kind,
					Action:         d.Action,
					OriginalText:   d.OriginalText,
					ProposedText:   d.ProposedText,
					SemanticChange: d.SemanticChange,
				})
			}
			impacts := make([]workorchprojectioncontract.GovernanceContractChangeImpact, 0, len(rev.Proposal.Impacts))
			for _, imp := range rev.Proposal.Impacts {
				impacts = append(impacts, workorchprojectioncontract.GovernanceContractChangeImpact{
					SubjectID:        imp.SubjectID,
					Kind:             imp.Kind,
					ProposedHandling: imp.ProposedHandling,
					Reason:           imp.Reason,
				})
			}
			var finalCandidate *workorchprojectioncontract.GovernanceContractChangeCandidateRef
			if rev.Proposal.FinalCandidate != nil {
				finalCandidate = &workorchprojectioncontract.GovernanceContractChangeCandidateRef{
					ID:       rev.Proposal.FinalCandidate.ID,
					Revision: rev.Proposal.FinalCandidate.Revision,
					Hash:     rev.Proposal.FinalCandidate.Hash,
				}
			}
			revisions = append(revisions, workorchprojectioncontract.GovernanceContractChangeRevisionRecord{
				RequestID:    rev.RequestID,
				Revision:     rev.Revision,
				Hash:         rev.Hash,
				RegisteredAt: rev.RegisteredAt,
				Proposal: workorchprojectioncontract.GovernanceContractChangeProposalRecord{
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
					EvidenceRefs:                     append([]string(nil), rev.Proposal.EvidenceRefs...),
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
	return (workorchprojectioncontract.GovernanceTicketRecord{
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
	}).Clone()
}

func resolutionRecordFromModel(item *governancemodel.Resolution) workorchprojectioncontract.GovernanceResolutionRecord {
	if item == nil {
		return workorchprojectioncontract.GovernanceResolutionRecord{}
	}
	cloned := governancemodel.CloneResolution(item)
	return (workorchprojectioncontract.GovernanceResolutionRecord{
		ID:                 cloned.ID,
		TicketID:           cloned.TicketID,
		ResolvedAt:         cloned.ResolvedAt,
		Type:               cloned.Type,
		Payload:            cloned.Payload,
		ContinuationAction: cloned.ContinuationAction,
		ResumeRunID:        cloned.ResumeRunID,
		SuccessorRunID:     cloned.SuccessorRunID,
	}).Clone()
}

func approvalRecordsFromModels(items []*governancemodel.Approval) []workorchprojectioncontract.ApprovalRecord {
	ret := make([]workorchprojectioncontract.ApprovalRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, approvalRecordFromModel(item))
	}
	return ret
}

func approvalRecordFromModel(item *governancemodel.Approval) workorchprojectioncontract.ApprovalRecord {
	if item == nil {
		return workorchprojectioncontract.ApprovalRecord{}
	}
	cloned := governancemodel.CloneApproval(item)
	var runtimeBinding *workorchprojectioncontract.RuntimeGovernanceBindingRecord
	if cloned.RuntimeGovernance != nil {
		b := cloned.RuntimeGovernance
		runtimeBinding = &workorchprojectioncontract.RuntimeGovernanceBindingRecord{
			AuthoritySnapshotID: b.AuthoritySnapshotID,
			DispatchID:          b.DispatchID,
			DependencyKind:      b.DependencyKind,
			SubjectRef:          b.SubjectRef,
			RequestedAction:     b.RequestedAction,
			RiskLevel:           b.RiskLevel,
			AuthorizationHash:   b.AuthorizationHash,
		}
	}
	var proposal *workorchprojectioncontract.GovernanceResolutionProposalRecord
	if cloned.ResolutionProposal != nil {
		p := cloned.ResolutionProposal
		proposal = &workorchprojectioncontract.GovernanceResolutionProposalRecord{
			ResolutionID: p.ResolutionID,
			TargetState:  p.TargetState,
			Principal: workorchprojectioncontract.GovernanceApprovalPrincipalRecord{
				Kind:      string(p.Principal.Kind),
				SubjectID: p.Principal.SubjectID,
			},
			Context:                           p.Context,
			State:                             string(p.State),
			FailureClass:                      p.FailureClass,
			FailureReason:                     p.FailureReason,
			ProposedAt:                        p.ProposedAt,
			CommittedAt:                       p.CommittedAt,
			EvidenceRecordedAt:                p.EvidenceRecordedAt,
			ResolutionNotificationPublishedAt: p.ResolutionNotificationPublishedAt,
		}
	}
	return (workorchprojectioncontract.ApprovalRecord{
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
		ResolutionPrincipal:               workorchprojectioncontract.GovernanceApprovalPrincipalRecord{Kind: string(cloned.ResolutionPrincipal.Kind), SubjectID: cloned.ResolutionPrincipal.SubjectID},
		RuntimeGovernance:                 runtimeBinding,
		ResolutionProposal:                proposal,
		EvidenceRecordedAt:                cloned.EvidenceRecordedAt,
		ResolutionNotificationPublishedAt: cloned.ResolutionNotificationPublishedAt,
		ResolvedAt:                        cloned.ResolvedAt,
		ResolvedBy:                        cloned.ResolvedBy,
		CreatedAt:                         cloned.CreatedAt,
		UpdatedAt:                         cloned.UpdatedAt,
	}).Clone()
}

func autoGovernanceTraceRecordFromModel(item *governancemodel.AutoGovernanceTrace) workorchprojectioncontract.AutoGovernanceTraceRecord {
	if item == nil {
		return workorchprojectioncontract.AutoGovernanceTraceRecord{}
	}
	cloned := governancemodel.CloneAutoGovernanceTrace(item)
	return (workorchprojectioncontract.AutoGovernanceTraceRecord{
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
		Status:             string(cloned.Status),
		OccurredAt:         cloned.OccurredAt,
	}).Clone()
}
