package governance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	governancecontracts "github.com/muidea/workorch/internal/modules/kernel/governance/biz/contracts"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

const (
	approvalReconciliationInterval = time.Second
	approvalReconcileMaxBackoff    = 60 * time.Second
)

func approvalReconcileBackoffKey(workspaceID common.WorkspaceID, runID common.RunID, approvalID common.ApprovalID) string {
	return string(workspaceID) + "\x00" + string(runID) + "\x00" + string(approvalID)
}

func approvalReconcileBackoffDuration(failures int) time.Duration {
	return reconcileBackoffDuration(failures, approvalReconciliationInterval, approvalReconcileMaxBackoff)
}

func (m *Biz) approvalReconcileBackoffDue(key string, now time.Time) bool {
	if m == nil {
		return true
	}
	return m.approvalReconcileBackoff.due(key, now)
}

func (m *Biz) clearApprovalReconcileBackoff(key string) {
	if m == nil {
		return
	}
	m.approvalReconcileBackoff.clear(key)
}

func (m *Biz) ReconcileApprovalDeliveries(ctx context.Context) error {
	if m == nil {
		return common.ErrInvalidArgument
	}
	leave, err := m.enterOwner(true)
	if err != nil {
		return err
	}
	defer leave()
	return m.reconcileApprovalDeliveriesWithBackoff(ctx, false)
}

func (m *Biz) startApprovalReconciliation() error {
	if m == nil {
		return nil
	}
	return m.startReconciliationLoop(
		&m.approvalReconcileMu,
		&m.approvalReconcileCancel,
		&m.approvalReconcileDone,
		approvalReconciliationInterval,
		func(ctx context.Context) {
			if err := m.reconcileApprovalDeliveriesWithBackoff(ctx, true); err != nil && !errors.Is(err, context.Canceled) {
				slog.Error("approval owner reconciliation failed", "err", err)
			}
		},
	)
}

func (m *Biz) stopApprovalReconciliation() {
	if m == nil {
		return
	}
	stopReconciliationLoop(&m.approvalReconcileMu, &m.approvalReconcileCancel)
}

func (m *Biz) reconcileApprovalDeliveriesWithBackoff(ctx context.Context, useBackoff bool) error {
	if m == nil || m.approvals == nil || m.approvalService == nil {
		return common.ErrInvalidArgument
	}
	items, err := m.approvals.List(ctx)
	if err != nil {
		return err
	}
	return runReconciliationPass(
		ctx,
		&m.approvalReconcileBackoff,
		useBackoff,
		approvalReconciliationInterval,
		approvalReconcileMaxBackoff,
		items,
		func(item *governancemodel.Approval) string {
			return approvalReconcileBackoffKey(item.WorkspaceID, item.RunID, item.ID)
		},
		m.reconcileApprovalDelivery,
	)
}

func (m *Biz) reconcileApprovalDelivery(ctx context.Context, observed *governancemodel.Approval) error {
	if m == nil || observed == nil || observed.WorkspaceID == "" || observed.RunID == "" || observed.ID == "" {
		return common.ErrInvalidArgument
	}
	// All Approval owner paths use workspace -> lifecycle ordering. This makes
	// deletion seal, ingress mutation and background recovery linearizable while
	// avoiding the previous lifecycle -> workspace inversion.
	unlock := m.lockApprovalWorkspaceLifecycleMutation(observed.WorkspaceID)
	defer unlock()

	itemCtx, err := common.BindRuntimeWorkspaceContext(ctx, observed.WorkspaceID)
	if err != nil {
		return err
	}
	item, err := m.approvals.GetScoped(itemCtx, observed.WorkspaceID, observed.RunID, observed.ID)
	if errors.Is(err, common.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if item.WorkspaceID != observed.WorkspaceID || item.RunID != observed.RunID {
		return common.ErrConflict
	}
	if item.State == common.ApprovalStatePending && item.ResolutionProposal != nil && item.ResolutionProposal.State == governancemodel.ResolutionProposalPending {
		if err := m.reconcileApprovalProposal(itemCtx, item); err != nil {
			return fmt.Errorf("reconcile approval %s: %w", item.ID, err)
		}
		return nil
	}
	if (item.State == common.ApprovalStateApproved || item.State == common.ApprovalStateRejected) &&
		(item.EvidenceRecordedAt == "" || item.ResolutionNotificationPublishedAt == "") {
		if err := m.deliverResolvedApproval(itemCtx, item); err != nil {
			return fmt.Errorf("deliver approval %s: %w", item.ID, err)
		}
	}
	return nil
}

func (m *Biz) reconcileApprovalProposal(ctx context.Context, item *governancemodel.Approval) error {
	proposal := item.ResolutionProposal.Clone()
	if item.RuntimeGovernance != nil {
		commit, err := m.commitRuntimeApprovalProposal(ctx, item, &proposal)
		if err != nil {
			return err
		}
		switch commit.Disposition {
		case orchestratorevents.RuntimeGovernanceResolutionDispositionCommitted, orchestratorevents.RuntimeGovernanceResolutionDispositionDuplicate:
		case orchestratorevents.RuntimeGovernanceResolutionDispositionStale:
			return m.approvalService.RejectResolutionProposal(ctx, item, "aggregate_commit_stale", "runtime approval proposal belongs to a stale aggregate authority")
		default:
			return common.ErrConflict
		}
	}
	resolved, _, err := m.approvalService.FinalizeResolutionProposal(ctx, governancecontracts.ResolveApprovalCommand{
		ResolutionID: proposal.ResolutionID, ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
		Principal: proposal.Principal, Context: proposal.Context.Clone(),
	}, proposal.TargetState)
	if err != nil {
		return err
	}
	return m.deliverResolvedApproval(ctx, resolved)
}
