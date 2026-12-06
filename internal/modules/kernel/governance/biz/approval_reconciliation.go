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

type approvalReconcileBackoffEntry struct {
	failures    int
	nextAttempt time.Time
}

func approvalReconcileBackoffKey(workspaceID common.WorkspaceID, runID common.RunID, approvalID common.ApprovalID) string {
	return string(workspaceID) + "\x00" + string(runID) + "\x00" + string(approvalID)
}

func approvalReconcileBackoffDuration(failures int) time.Duration {
	if failures <= 0 {
		return 0
	}
	delay := approvalReconciliationInterval
	for i := 1; i < failures && delay < approvalReconcileMaxBackoff; i++ {
		delay *= 2
	}
	if delay > approvalReconcileMaxBackoff {
		return approvalReconcileMaxBackoff
	}
	return delay
}

func (m *Biz) approvalReconcileBackoffDue(key string, now time.Time) bool {
	if m == nil || key == "" {
		return true
	}
	m.approvalReconcileBackoffMu.Lock()
	defer m.approvalReconcileBackoffMu.Unlock()
	entry, ok := m.approvalReconcileBackoff[key]
	if !ok || entry.failures <= 0 {
		return true
	}
	return !now.Before(entry.nextAttempt)
}

func (m *Biz) recordApprovalReconcileFailure(key string, now time.Time) {
	if m == nil || key == "" {
		return
	}
	m.approvalReconcileBackoffMu.Lock()
	defer m.approvalReconcileBackoffMu.Unlock()
	if m.approvalReconcileBackoff == nil {
		m.approvalReconcileBackoff = map[string]approvalReconcileBackoffEntry{}
	}
	entry := m.approvalReconcileBackoff[key]
	entry.failures++
	entry.nextAttempt = now.Add(approvalReconcileBackoffDuration(entry.failures))
	m.approvalReconcileBackoff[key] = entry
}

func (m *Biz) clearApprovalReconcileBackoff(key string) {
	if m == nil || key == "" {
		return
	}
	m.approvalReconcileBackoffMu.Lock()
	delete(m.approvalReconcileBackoff, key)
	m.approvalReconcileBackoffMu.Unlock()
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
	if m == nil || m.BackgroundRoutine() == nil {
		return nil
	}
	m.approvalReconcileMu.Lock()
	if m.approvalReconcileCancel != nil {
		m.approvalReconcileMu.Unlock()
		return nil
	}
	leave, err := m.enterOwner(false)
	if err != nil {
		m.approvalReconcileMu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.approvalReconcileCancel, m.approvalReconcileDone = cancel, done
	m.approvalReconcileMu.Unlock()
	m.mu.Lock()
	closing := m.closing
	m.mu.Unlock()
	if closing {
		cancel()
	}
	if err := m.AsyncTask(func() {
		defer close(done)
		defer leave()
		m.runApprovalReconciliation(ctx)
	}); err != nil {
		cancel()
		leave()
		close(done)
		return err
	}
	return nil
}

func (m *Biz) runApprovalReconciliation(ctx context.Context) {
	reconcile := func() {
		leave, err := m.enterOwner(true)
		if err != nil {
			return
		}
		defer leave()
		if err := m.reconcileApprovalDeliveriesWithBackoff(ctx, true); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("approval owner reconciliation failed", "err", err)
		}
	}
	reconcile()
	ticker := time.NewTicker(approvalReconciliationInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reconcile()
		}
	}
}

func (m *Biz) stopApprovalReconciliation() {
	if m == nil {
		return
	}
	m.approvalReconcileMu.Lock()
	cancel := m.approvalReconcileCancel
	m.approvalReconcileMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Biz) reconcileApprovalDeliveriesWithBackoff(ctx context.Context, useBackoff bool) error {
	if m == nil || m.approvals == nil || m.approvalService == nil {
		return common.ErrInvalidArgument
	}
	items, err := m.approvals.List(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	var errs []error
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if item == nil {
			continue
		}
		key := approvalReconcileBackoffKey(item.WorkspaceID, item.RunID, item.ID)
		if useBackoff && !m.approvalReconcileBackoffDue(key, now) {
			continue
		}
		if err := m.reconcileApprovalDelivery(ctx, item); err != nil {
			if useBackoff {
				m.recordApprovalReconcileFailure(key, time.Now())
			}
			errs = append(errs, err)
			continue
		}
		m.clearApprovalReconcileBackoff(key)
	}
	return errors.Join(errs...)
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
