package governance

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	governancecontracts "github.com/muidea/workorch/internal/modules/kernel/governance/biz/contracts"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (m *Biz) executeEnsureApprovedCommand(ctx context.Context, ev magicevent.Event) (governanceevents.EnsureApprovedResult, error) {
	cmd, ok := ev.Data().(governanceevents.EnsureApprovedCommand)
	if !ok {
		return governanceevents.EnsureApprovedResult{}, common.ErrInvalidArgument
	}
	resolveCmd := governanceevents.ResolveApprovalCommand(cmd)
	if validateApprovalResolutionSource(ev, resolveCmd.Principal) != nil {
		return governanceevents.EnsureApprovedResult{}, common.ErrInvalidArgument
	}
	item, err := m.ensureApprovalResolution(ctx, resolveCmd, common.ApprovalStateApproved)
	return governanceevents.EnsureApprovedResult{Approval: governancemodel.CloneApproval(item)}, err
}

func (m *Biz) executeEnsureRejectedCommand(ctx context.Context, ev magicevent.Event) (governanceevents.EnsureRejectedResult, error) {
	cmd, ok := ev.Data().(governanceevents.EnsureRejectedCommand)
	if !ok {
		return governanceevents.EnsureRejectedResult{}, common.ErrInvalidArgument
	}
	resolveCmd := governanceevents.ResolveApprovalCommand(cmd)
	if validateApprovalResolutionSource(ev, resolveCmd.Principal) != nil {
		return governanceevents.EnsureRejectedResult{}, common.ErrInvalidArgument
	}
	item, err := m.ensureApprovalResolution(ctx, resolveCmd, common.ApprovalStateRejected)
	return governanceevents.EnsureRejectedResult{Approval: governancemodel.CloneApproval(item)}, err
}

func (m *Biz) ensureApprovalResolution(ctx context.Context, cmd governanceevents.ResolveApprovalCommand, target common.ApprovalState) (*governancemodel.Approval, error) {
	if cmd.ApprovalID == "" || cmd.WorkspaceID == "" || cmd.RunID == "" || cmd.Principal.Validate() != nil {
		return nil, common.ErrInvalidArgument
	}
	m.clearApprovalReconcileBackoff(approvalReconcileBackoffKey(cmd.WorkspaceID, cmd.RunID, cmd.ApprovalID))
	contract := resolveApprovalContract(cmd)
	item, proposal, err := m.approvalService.EnsureResolutionProposal(ctx, contract, target)
	if err != nil {
		return nil, err
	}
	if item.State == common.ApprovalStatePending && item.RuntimeGovernance != nil {
		commit, commitErr := m.commitRuntimeApprovalProposal(ctx, item, proposal)
		if commitErr != nil {
			return nil, commitErr
		}
		switch commit.Disposition {
		case orchestratorevents.RuntimeGovernanceResolutionDispositionCommitted, orchestratorevents.RuntimeGovernanceResolutionDispositionDuplicate:
		case orchestratorevents.RuntimeGovernanceResolutionDispositionStale:
			_ = m.approvalService.RejectResolutionProposal(ctx, item, "aggregate_commit_stale", "runtime approval proposal belongs to a stale aggregate authority")
			return nil, common.ErrConflict
		default:
			return nil, common.ErrConflict
		}
	}
	item, _, err = m.approvalService.FinalizeResolutionProposal(ctx, contract, target)
	if err != nil {
		return nil, err
	}
	if err := m.deliverResolvedApproval(ctx, item); err != nil {
		return nil, err
	}
	return m.approvals.GetScoped(ctx, item.WorkspaceID, item.RunID, item.ID)
}

func (m *Biz) commitRuntimeApprovalProposal(ctx context.Context, item *governancemodel.Approval, proposal *governancemodel.ResolutionProposal) (orchestratorevents.CommitRuntimeGovernanceResolutionResult, error) {
	if m == nil || m.EventHub() == nil || item == nil || item.RuntimeGovernance == nil || proposal == nil {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, common.ErrInvalidArgument
	}
	outcome := runtimecontract.RuntimeGovernanceResolutionOutcomeContinue
	if proposal.TargetState == common.ApprovalStateRejected {
		outcome = runtimecontract.RuntimeGovernanceResolutionOutcomeFail
	}
	event := magicevent.NewEventWithContext(
		orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceApproval, ModuleID, orchestratorevents.CommandDestination,
		magicevent.NewHeader(), ctx, orchestratorevents.CommitRuntimeGovernanceApprovalResolutionCommand{
			ResolutionID: proposal.ResolutionID, ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
			Outcome: outcome, Summary: approvalResolutionSummary(item, proposal),
		},
	)
	result := m.SendEvent(event)
	if result == nil {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, common.ErrInvalidArgument
	}
	if resultErr := result.Error(); resultErr != nil {
		if resultErr.Cause != nil {
			return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, resultErr.Cause
		}
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, resultErr
	}
	data, resultErr := result.Get()
	if resultErr != nil {
		if resultErr.Cause != nil {
			return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, resultErr.Cause
		}
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, resultErr
	}
	value, ok := data.(orchestratorevents.CommitRuntimeGovernanceResolutionResult)
	if !ok || value.WorkspaceID != item.WorkspaceID || value.RunID != item.RunID || value.ResolutionID != proposal.ResolutionID || value.Validate() != nil {
		return orchestratorevents.CommitRuntimeGovernanceResolutionResult{}, common.ErrInvalidArgument
	}
	return value, nil
}

func approvalResolutionSummary(item *governancemodel.Approval, proposal *governancemodel.ResolutionProposal) string {
	if proposal != nil {
		for _, key := range []string{"summary", "reason", "answer"} {
			if value, ok := proposal.Context.String(key); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	if item != nil && strings.TrimSpace(item.Reason) != "" {
		return strings.TrimSpace(item.Reason)
	}
	return "approval resolution committed"
}

func resolveApprovalContract(cmd governanceevents.ResolveApprovalCommand) governancecontracts.ResolveApprovalCommand {
	return governancecontracts.ResolveApprovalCommand{
		ApprovalID: cmd.ApprovalID, WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID,
		Principal: cmd.Principal.Normalized(), Context: workorcheventpayload.New(cmd.ResolutionContext...),
	}
}
