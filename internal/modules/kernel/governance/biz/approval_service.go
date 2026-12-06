package governance

import (
	"context"
	"errors"
	"fmt"
	"strings"

	governancecontracts "github.com/muidea/workorch/internal/modules/kernel/governance/biz/contracts"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
)

// approvalMutationService is the Approval owner-private mutation implementation. Its
// only production callers are the owner Biz EventHub handlers and recovery
// loops; sibling components cannot construct or retain it.
type approvalMutationService struct{ approvals repository.ApprovalRepository }

func newApprovalMutationService(approvals repository.ApprovalRepository) *approvalMutationService {
	return &approvalMutationService{approvals: approvals}
}

func (s *approvalMutationService) CreateApproval(ctx context.Context, cmd governancecontracts.CreateApprovalCommand) error {
	if s == nil || s.approvals == nil || cmd.ApprovalID == "" || cmd.WorkspaceID == "" || cmd.RunID == "" || strings.TrimSpace(cmd.Reason) == "" {
		return common.ErrInvalidArgument
	}
	seed := &governancemodel.Approval{
		ID: cmd.ApprovalID, WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, StepID: cmd.StepID,
		Reason: strings.TrimSpace(cmd.Reason), Action: strings.TrimSpace(cmd.Action), Context: cmd.Context.Clone(),
		AutoGovernance: cmd.AutoGovernance.Clone(),
	}
	if cmd.RuntimeGovernance != nil {
		binding := cmd.RuntimeGovernance.Clone()
		seed.RuntimeGovernance = &binding
	}
	_, err := s.applyApprovalLifecycleInternalEvent(ctx, nil, approvalLifecycleInternalEvent{
		ApprovalID: seed.ID, WorkspaceID: seed.WorkspaceID, RunID: seed.RunID,
		Kind: approvalLifecycleInternalEventOpened, Approval: seed,
	})
	return err
}

func (s *approvalMutationService) EnsureApproval(ctx context.Context, cmd governancecontracts.CreateApprovalCommand) error {
	if cmd.ApprovalID == "" || cmd.WorkspaceID == "" || cmd.RunID == "" || strings.TrimSpace(cmd.Reason) == "" {
		return common.ErrInvalidArgument
	}
	item, err := s.approvals.GetScoped(ctx, cmd.WorkspaceID, cmd.RunID, cmd.ApprovalID)
	if err == nil {
		if item.StepID != cmd.StepID || item.Reason != strings.TrimSpace(cmd.Reason) || item.Action != strings.TrimSpace(cmd.Action) ||
			!item.Context.Equal(cmd.Context) || !sameRuntimeApprovalBinding(item.RuntimeGovernance, cmd.RuntimeGovernance) {
			return common.ErrConflict
		}
		return nil
	}
	if !errors.Is(err, common.ErrNotFound) {
		return err
	}
	return s.CreateApproval(ctx, cmd)
}

func (s *approvalMutationService) EnsureResolutionProposal(ctx context.Context, cmd governancecontracts.ResolveApprovalCommand, target common.ApprovalState) (*governancemodel.Approval, *governancemodel.ResolutionProposal, error) {
	if s == nil || cmd.ApprovalID == "" || cmd.WorkspaceID == "" || cmd.RunID == "" ||
		(target != common.ApprovalStateApproved && target != common.ApprovalStateRejected) || cmd.Principal.Validate() != nil {
		return nil, nil, common.ErrInvalidArgument
	}
	if cmd.ResolutionID == "" {
		cmd.ResolutionID = stableApprovalResolutionID(cmd.WorkspaceID, cmd.RunID, cmd.ApprovalID, target, cmd.Principal)
	}
	want := governancemodel.ResolutionProposal{
		ResolutionID: cmd.ResolutionID, TargetState: target, Principal: cmd.Principal.Normalized(),
		Context: cmd.Context.Clone(),
	}
	item, err := s.approvals.GetScoped(ctx, cmd.WorkspaceID, cmd.RunID, cmd.ApprovalID)
	if err != nil {
		return nil, nil, err
	}
	if item.State != common.ApprovalStatePending {
		if item.State == target && item.ResolutionID == want.ResolutionID && item.ResolutionPrincipal.Normalized() == want.Principal && item.ResolutionContext.Equal(want.Context) {
			return item, item.ResolutionProposal, nil
		}
		return nil, nil, common.ErrConflict
	}
	if item.ResolutionProposal != nil {
		if sameApprovalResolutionProposal(*item.ResolutionProposal, want) && item.ResolutionProposal.State != governancemodel.ResolutionProposalRejected {
			proposal := item.ResolutionProposal.Clone()
			return item, &proposal, nil
		}
		return nil, nil, common.ErrConflict
	}
	updated, err := s.applyApprovalLifecycleInternalEvent(ctx, item, approvalLifecycleInternalEvent{
		ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
		Kind: approvalLifecycleInternalEventResolutionProposed, Proposal: &want,
	})
	if err != nil {
		return nil, nil, err
	}
	proposal := updated.ResolutionProposal.Clone()
	return updated, &proposal, nil
}

func (s *approvalMutationService) FinalizeResolutionProposal(ctx context.Context, cmd governancecontracts.ResolveApprovalCommand, target common.ApprovalState) (*governancemodel.Approval, bool, error) {
	item, proposal, err := s.EnsureResolutionProposal(ctx, cmd, target)
	if err != nil {
		return nil, false, err
	}
	if item.State == target {
		return item, false, nil
	}
	updated, err := s.applyApprovalLifecycleInternalEvent(ctx, item, approvalLifecycleInternalEvent{
		ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
		Kind: approvalLifecycleInternalEventResolutionCommitted, Proposal: proposal,
	})
	return updated, err == nil, err
}

func (s *approvalMutationService) RejectResolutionProposal(ctx context.Context, item *governancemodel.Approval, failureClass, failureReason string) error {
	if item == nil || item.ResolutionProposal == nil {
		return common.ErrInvalidArgument
	}
	proposal := item.ResolutionProposal.Clone()
	proposal.FailureClass = strings.TrimSpace(failureClass)
	proposal.FailureReason = strings.TrimSpace(failureReason)
	_, err := s.applyApprovalLifecycleInternalEvent(ctx, item, approvalLifecycleInternalEvent{
		ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
		Kind: approvalLifecycleInternalEventResolutionProposalRejected, Proposal: &proposal,
	})
	return err
}

func (s *approvalMutationService) MarkEvidenceRecorded(ctx context.Context, item *governancemodel.Approval) (*governancemodel.Approval, error) {
	if item == nil {
		return nil, common.ErrInvalidArgument
	}
	if item.EvidenceRecordedAt != "" {
		return item, nil
	}
	return s.applyApprovalLifecycleInternalEvent(ctx, item, approvalLifecycleInternalEvent{ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID, Kind: approvalLifecycleInternalEventEvidenceRecorded})
}

func (s *approvalMutationService) MarkNotificationPublished(ctx context.Context, item *governancemodel.Approval) (*governancemodel.Approval, error) {
	if item == nil {
		return nil, common.ErrInvalidArgument
	}
	if item.ResolutionNotificationPublishedAt != "" {
		return item, nil
	}
	return s.applyApprovalLifecycleInternalEvent(ctx, item, approvalLifecycleInternalEvent{ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID, Kind: approvalLifecycleInternalEventNotificationPublished})
}

func (s *approvalMutationService) Approve(ctx context.Context, cmd governancecontracts.ResolveApprovalCommand) error {
	_, err := s.EnsureApprovedAndReturn(ctx, cmd)
	return err
}
func (s *approvalMutationService) EnsureApproved(ctx context.Context, cmd governancecontracts.ResolveApprovalCommand) error {
	_, err := s.EnsureApprovedAndReturn(ctx, cmd)
	return err
}
func (s *approvalMutationService) Reject(ctx context.Context, cmd governancecontracts.ResolveApprovalCommand) error {
	_, err := s.EnsureRejectedAndReturn(ctx, cmd)
	return err
}
func (s *approvalMutationService) EnsureRejected(ctx context.Context, cmd governancecontracts.ResolveApprovalCommand) error {
	_, err := s.EnsureRejectedAndReturn(ctx, cmd)
	return err
}

func (s *approvalMutationService) EnsureApprovedAndReturn(ctx context.Context, cmd governancecontracts.ResolveApprovalCommand) (*governancemodel.Approval, error) {
	cmd = normalizeOwnerLocalResolutionCommand(cmd)
	item, _, err := s.FinalizeResolutionProposal(ctx, cmd, common.ApprovalStateApproved)
	return item, err
}

func (s *approvalMutationService) EnsureRejectedAndReturn(ctx context.Context, cmd governancecontracts.ResolveApprovalCommand) (*governancemodel.Approval, error) {
	cmd = normalizeOwnerLocalResolutionCommand(cmd)
	item, _, err := s.FinalizeResolutionProposal(ctx, cmd, common.ApprovalStateRejected)
	return item, err
}

func normalizeOwnerLocalResolutionCommand(cmd governancecontracts.ResolveApprovalCommand) governancecontracts.ResolveApprovalCommand {
	if cmd.Principal.Validate() != nil {
		cmd.Principal = governancemodel.ApprovalResolutionPrincipal{Kind: governancemodel.ApprovalResolutionPrincipalHumanOperator, SubjectID: "approval-owner-local"}
	}
	return cmd
}

func stableApprovalResolutionID(workspaceID common.WorkspaceID, runID common.RunID, approvalID common.ApprovalID, state common.ApprovalState, principal governancemodel.ApprovalResolutionPrincipal) common.ResolutionID {
	principal = principal.Normalized()
	return common.ResolutionID(fmt.Sprintf("approval-resolution/%s/%s/%s/%s/%s/%s", workspaceID, runID, approvalID, state, principal.Kind, principal.SubjectID))
}

func sameRuntimeApprovalBinding(left, right *governancemodel.RuntimeGovernanceBinding) bool {
	if left == nil || right == nil {
		return left == right
	}
	l := left.Clone()
	r := right.Clone()
	return l == r
}
