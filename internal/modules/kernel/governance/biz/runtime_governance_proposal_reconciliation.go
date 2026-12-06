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
	runtimeGovernanceProposalReconciliationInterval = time.Second
	runtimeGovernanceReconcileMaxBackoff            = 60 * time.Second
)

type decisionReconcileBackoffEntry struct {
	failures    int
	nextAttempt time.Time
}

func decisionReconcileBackoffKey(workspaceID common.WorkspaceID, runID common.RunID, ticketID common.TicketID) string {
	return string(workspaceID) + "\x00" + string(runID) + "\x00" + string(ticketID)
}

func decisionReconcileBackoffDuration(failures int) time.Duration {
	if failures <= 0 {
		return 0
	}
	delay := runtimeGovernanceProposalReconciliationInterval
	for i := 1; i < failures && delay < runtimeGovernanceReconcileMaxBackoff; i++ {
		delay *= 2
	}
	if delay > runtimeGovernanceReconcileMaxBackoff {
		return runtimeGovernanceReconcileMaxBackoff
	}
	return delay
}

func (m *Biz) decisionReconcileBackoffDue(key string, now time.Time) bool {
	if m == nil || key == "" {
		return true
	}
	m.decisionReconcileBackoffMu.Lock()
	defer m.decisionReconcileBackoffMu.Unlock()
	entry, ok := m.decisionReconcileBackoff[key]
	if !ok || entry.failures <= 0 {
		return true
	}
	return !now.Before(entry.nextAttempt)
}

func (m *Biz) recordDecisionReconcileFailure(key string, now time.Time) {
	if m == nil || key == "" {
		return
	}
	m.decisionReconcileBackoffMu.Lock()
	defer m.decisionReconcileBackoffMu.Unlock()
	if m.decisionReconcileBackoff == nil {
		m.decisionReconcileBackoff = map[string]decisionReconcileBackoffEntry{}
	}
	entry := m.decisionReconcileBackoff[key]
	entry.failures++
	entry.nextAttempt = now.Add(decisionReconcileBackoffDuration(entry.failures))
	m.decisionReconcileBackoff[key] = entry
}

func (m *Biz) clearDecisionReconcileBackoff(key string) {
	if m == nil || key == "" {
		return
	}
	m.decisionReconcileBackoffMu.Lock()
	delete(m.decisionReconcileBackoff, key)
	m.decisionReconcileBackoffMu.Unlock()
}

// ReconcileRuntimeGovernanceProposals performs one owner-local recovery pass.
// Lifecycle callers use the scheduled loop; tests and controlled recovery may
// invoke a single pass without introducing a second runtime authority.
func (m *Biz) ReconcileRuntimeGovernanceProposals(ctx context.Context) error {
	if m == nil {
		return common.ErrInvalidArgument
	}
	leave, err := m.enterOwner(true)
	if err != nil {
		return err
	}
	defer leave()
	return m.reconcileRuntimeGovernanceProposalsWithBackoff(ctx, false)
}

func (m *Biz) startRuntimeGovernanceProposalReconciliation() error {
	if m == nil || m.BackgroundRoutine() == nil {
		return nil
	}
	m.decisionReconcileMu.Lock()
	if m.decisionReconcileCancel != nil {
		m.decisionReconcileMu.Unlock()
		return nil
	}
	leave, err := m.enterOwner(false)
	if err != nil {
		m.decisionReconcileMu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.decisionReconcileCancel, m.decisionReconcileDone = cancel, done
	m.decisionReconcileMu.Unlock()
	m.mu.Lock()
	closing := m.closing
	m.mu.Unlock()
	if closing {
		cancel()
	}
	if err := m.AsyncTask(func() {
		defer close(done)
		defer leave()
		reconcile := func() {
			reconcileLeave, enterErr := m.enterOwner(true)
			if enterErr != nil {
				return
			}
			defer reconcileLeave()
			m.logRuntimeGovernanceReconciliationError(m.reconcileRuntimeGovernanceProposalsWithBackoff(ctx, true))
		}
		reconcile()
		ticker := time.NewTicker(runtimeGovernanceProposalReconciliationInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				reconcile()
			}
		}
	}); err != nil {
		cancel()
		leave()
		close(done)
		return err
	}
	return nil
}

func (m *Biz) stopRuntimeGovernanceProposalReconciliation() {
	if m == nil {
		return
	}
	m.decisionReconcileMu.Lock()
	cancel := m.decisionReconcileCancel
	m.decisionReconcileMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Biz) logRuntimeGovernanceReconciliationError(err error) {
	if err != nil {
		slog.Error("decision owner reconciliation failed", "err", err)
	}
}

func (m *Biz) reconcileRuntimeGovernanceProposalsWithBackoff(ctx context.Context, useBackoff bool) error {
	if m == nil || m.tickets == nil || m.decisionService == nil {
		return common.ErrInvalidArgument
	}
	tickets, err := m.tickets.List(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	var reconcileErrs []error
	for _, ticket := range tickets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if ticket == nil {
			continue
		}
		key := decisionReconcileBackoffKey(ticket.WorkspaceID, ticket.RunID, ticket.ID)
		if useBackoff && !m.decisionReconcileBackoffDue(key, now) {
			continue
		}
		if err := m.reconcileDecisionTicket(ctx, ticket); err != nil {
			if useBackoff {
				m.recordDecisionReconcileFailure(key, time.Now())
			}
			reconcileErrs = append(reconcileErrs, err)
			continue
		}
		m.clearDecisionReconcileBackoff(key)
	}
	return errors.Join(reconcileErrs...)
}

func (m *Biz) reconcileDecisionTicket(ctx context.Context, observed *governancemodel.Ticket) error {
	if m == nil || observed == nil || observed.WorkspaceID == "" || observed.ID == "" {
		return common.ErrInvalidArgument
	}
	unlock := m.lockDecisionWorkspaceMutation(observed.WorkspaceID)
	defer unlock()

	ticketCtx, err := common.BindRuntimeWorkspaceContext(ctx, observed.WorkspaceID)
	if err != nil {
		return err
	}
	ticket, err := m.tickets.Get(ticketCtx, observed.ID)
	if errors.Is(err, common.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if ticket.WorkspaceID != observed.WorkspaceID {
		return common.ErrConflict
	}

	// Definition clarification has dedicated typed resolution commands because
	// its binding transition needs facts which are intentionally absent from the
	// generic ResolveTicket contract. Never reinterpret an orphan clarification
	// Resolution as an ordinary resolution: the exact Workspace/Run owner
	// command will idempotently re-drive the private clarification reducer and
	// its delivery cut point.
	if ticket.IsContractChange() || ticket.DefinitionClarification != nil || ticket.DecisionKind == "workspace_definition_clarification" || ticket.DecisionKind == "runtime_definition_clarification" {
		return nil
	}

	if ticket.DecisionKind != "runtime_governance" {
		if err := m.reconcileOrdinaryDecisionDelivery(ticketCtx, ticket); err != nil {
			return fmt.Errorf("reconcile decision delivery %s: %w", ticket.ID, err)
		}
		return nil
	}
	if ticket.CreatedNotificationPublishedAt == "" {
		if err := m.ensureTicketCreatedNotification(ticketCtx, ticket); err != nil {
			return fmt.Errorf("deliver runtime governance creation %s: %w", ticket.ID, err)
		}
	}
	if ticket.RuntimeGovernanceProposal == nil {
		return nil
	}
	proposal := ticket.RuntimeGovernanceProposal
	switch {
	case ticket.State == common.DecisionTicketStateOpen && proposal.State == governancemodel.RuntimeGovernanceResolutionProposalPending:
		if err := m.reconcileRuntimeGovernanceProposal(ticketCtx, ticket); err != nil {
			return fmt.Errorf("reconcile runtime governance proposal %s: %w", ticket.ID, err)
		}
	case ticket.State == common.DecisionTicketStateResolved && proposal.State == governancemodel.RuntimeGovernanceResolutionProposalCommitted &&
		(proposal.EvidenceRecordedAt == "" || proposal.ResolutionNotificationPublishedAt == ""):
		resolution, err := m.resolutions.GetByTicketID(ticketCtx, ticket.ID)
		if err != nil {
			return fmt.Errorf("load runtime governance resolution %s: %w", ticket.ID, err)
		}
		if err := m.recordAndPublishResolvedTicket(ticketCtx, ticket, resolution, false); err != nil {
			return fmt.Errorf("deliver runtime governance resolution %s: %w", ticket.ID, err)
		}
	}
	return nil
}

func (m *Biz) reconcileOrdinaryDecisionDelivery(ctx context.Context, ticket *governancemodel.Ticket) error {
	if m == nil || ticket == nil || ticket.DecisionKind == "runtime_governance" {
		return common.ErrInvalidArgument
	}
	switch ticket.State {
	case common.DecisionTicketStateOpen:
		resolution, err := m.resolutions.GetByTicketID(ctx, ticket.ID)
		if errors.Is(err, common.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		resolvedTicket, persisted, transitioned, err := m.decisionService.EnsureResolvedTicketAndReturnWithTransition(ctx, governancecontracts.ResolveTicketCommand{
			ResolutionID: resolution.ID, TicketID: ticket.ID, WorkspaceID: ticket.WorkspaceID, RunID: ticket.RunID, StepID: ticket.StepID,
			Type: resolution.Type, Payload: resolution.Payload.Clone(), ContinuationAction: resolution.ContinuationAction,
			ResumeRunID: resolution.ResumeRunID, SuccessorRunID: resolution.SuccessorRunID,
		})
		if err != nil {
			return err
		}
		return m.recordAndPublishResolvedTicket(ctx, resolvedTicket, persisted, transitioned)
	case common.DecisionTicketStateResolved:
		if ticket.ResolutionNotificationPublishedAt != "" {
			return nil
		}
		resolution, err := m.resolutions.GetByTicketID(ctx, ticket.ID)
		if err != nil {
			return err
		}
		return m.recordAndPublishResolvedTicket(ctx, ticket, resolution, false)
	default:
		return common.ErrConflict
	}
}

func (m *Biz) reconcileRuntimeGovernanceProposal(ctx context.Context, ticket *governancemodel.Ticket) error {
	if m == nil || ticket == nil || ticket.RuntimeGovernanceProposal == nil {
		return common.ErrInvalidArgument
	}
	proposal := ticket.RuntimeGovernanceProposal.Clone()
	command := governancecontracts.ResolveTicketCommand{
		ResolutionID: proposal.ResolutionID, TicketID: ticket.ID, WorkspaceID: ticket.WorkspaceID,
		RunID: ticket.RunID, StepID: ticket.StepID, Type: proposal.ResolutionType,
		Payload: proposal.Payload.Clone(), ContinuationAction: proposal.ContinuationAction,
		ResumeRunID: proposal.ResumeRunID, SuccessorRunID: proposal.SuccessorRunID,
	}
	commit, err := m.commitRuntimeGovernanceTicketProposal(ctx, ticket, &proposal)
	if err != nil {
		return err
	}
	switch commit.Disposition {
	case orchestratorevents.RuntimeGovernanceResolutionDispositionCommitted,
		orchestratorevents.RuntimeGovernanceResolutionDispositionDuplicate:
		resolvedTicket, resolution, transitioned, err := m.decisionService.FinalizeRuntimeGovernanceResolutionProposalWithTransition(ctx, command)
		if err != nil {
			return err
		}
		return m.recordAndPublishResolvedTicket(ctx, resolvedTicket, resolution, transitioned)
	case orchestratorevents.RuntimeGovernanceResolutionDispositionStale:
		return m.decisionService.RejectRuntimeGovernanceResolutionProposal(ctx, command, "aggregate_commit_stale", "runtime governance proposal belongs to a stale aggregate authority")
	default:
		return common.ErrConflict
	}
}
