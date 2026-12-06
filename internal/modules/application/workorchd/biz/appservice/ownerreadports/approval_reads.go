package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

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
