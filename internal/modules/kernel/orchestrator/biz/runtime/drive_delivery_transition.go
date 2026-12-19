package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (c *driveDeliveryComponent) requestTermination(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, kind runtimecontract.RuntimeTerminationKind, requestedBy, reason string) (RuntimeAggregate, error) {
	kind = kind.Normalized()
	requestedBy = strings.TrimSpace(requestedBy)
	reason = strings.TrimSpace(reason)
	if c == nil || c.repository == nil || workspaceID == "" || runID == "" || requestedBy == "" || reason == "" {
		return RuntimeAggregate{}, common.ErrInvalidArgument
	}
	aggregate, err := c.load(ctx, workspaceID, runID)
	if err != nil {
		return RuntimeAggregate{}, err
	}
	if aggregate.Termination != nil {
		if (isTerminalConvergenceState(aggregate.Decision.State) || aggregate.Decision.Terminal != nil) && !aggregate.Termination.SupersedesUnsealedConvergence {
			return RuntimeAggregate{}, fmt.Errorf("%w: convergence and administrative terminals cannot coexist", common.ErrConflict)
		}
		current := aggregate.Termination.Normalized()
		if current.Kind == kind && current.RequestedBy == requestedBy && current.Reason == reason {
			if current.SupersedesUnsealedConvergence &&
				aggregate.TerminalMaterialSeal == nil &&
				len(aggregate.DeliveryAcknowledgements) == 0 &&
				aggregate.DriveLease == nil &&
				hasStaleSupersededCompletedDeliveryRecovery(aggregate) {
				expectedRevision := aggregate.StateRevision
				clearSupersededCompletedDeliveryRecovery(&aggregate.Facts.Recovery)
				aggregate.StateRevision++
				if err := c.transitions.Commit(ctx, aggregate, expectedRevision); err != nil {
					return RuntimeAggregate{}, err
				}
			}
			return aggregate, nil
		}
		return RuntimeAggregate{}, fmt.Errorf("%w: termination already recorded with a different exact intent", common.ErrConflict)
	}
	supersedesUnsealedConvergence := false
	if isTerminalConvergenceState(aggregate.Decision.State) {
		if aggregate.Decision.State != runtimecontract.ConvergenceStateComplete ||
			aggregate.TerminalMaterialSeal != nil ||
			len(aggregate.DeliveryAcknowledgements) != 0 {
			return RuntimeAggregate{}, fmt.Errorf("%w: terminal runtime cannot accept administrative termination", common.ErrConflict)
		}
		supersedesUnsealedConvergence = true
	}
	expectedRevision := aggregate.StateRevision
	if err := retireRuntimeRecoverableWaitForTermination(&aggregate, kind); err != nil {
		return RuntimeAggregate{}, err
	}
	if supersedesUnsealedConvergence {
		clearSupersededCompletedDeliveryRecovery(&aggregate.Facts.Recovery)
	}
	// Any prior scheduled/running drive is superseded by this administrative
	// delivery handoff. Its stale worker is generation-fenced; if its in-flight
	// owner delivery subsequently fails, only the canonical terminal-delivery
	// path may replace the retired generation with G+1. Canonical terminal-delivery
	// leases for the superseded completed outcome are cleared instead of retired
	// because RetiredTerminalDeliveryLease only preserves pre-terminal authority.
	retirePriorLease := aggregate.DriveLease != nil && aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseRunning &&
		!(supersedesUnsealedConvergence &&
			aggregate.DriveLease.Reason == runtimecontract.RuntimeDriveLeaseReasonDeliveryRetry &&
			aggregate.DriveLease.FailureSignature == "terminal-delivery")
	if retirePriorLease {
		aggregate.Facts.Recovery.RetiredTerminalDeliveryLease = aggregate.DriveLease.Clone()
		aggregate.Facts.Recovery.RetiredTerminalDeliveryLeaseRecoveryRequestID = ""
	} else {
		aggregate.Facts.Recovery.RetiredTerminalDeliveryLease = runtimecontract.RuntimeDriveLease{}
		aggregate.Facts.Recovery.RetiredTerminalDeliveryLeaseRecoveryRequestID = ""
	}
	aggregate.DriveLease = nil
	for idx := range aggregate.OperationRecoveryAuthorizations {
		if aggregate.OperationRecoveryAuthorizations[idx].State == runtimecontract.RuntimeOperationRecoveryAuthorizationIssued {
			aggregate.OperationRecoveryAuthorizations[idx].State = runtimecontract.RuntimeOperationRecoveryAuthorizationRetired
		}
		if aggregate.OperationRecoveryAuthorizations[idx].State == runtimecontract.RuntimeOperationRecoveryAuthorizationInFlight {
			aggregate.OperationRecoveryAuthorizations[idx].State = runtimecontract.RuntimeOperationRecoveryAuthorizationUncertain
		}
	}
	term := runtimecontract.RuntimeTerminationRecord{
		Kind: kind, RequestedBy: requestedBy, Reason: reason,
		Revision: expectedRevision + 1, RequestedAt: time.Now().UTC().Format(time.RFC3339),
		SupersedesUnsealedConvergence: supersedesUnsealedConvergence,
	}
	if err := term.Validate(); err != nil {
		return RuntimeAggregate{}, err
	}
	aggregate.Termination = &term
	aggregate.StateRevision++

	if err := c.transitions.Commit(ctx, aggregate, expectedRevision); err != nil {
		return RuntimeAggregate{}, err
	}
	return aggregate, nil
}

func hasStaleSupersededCompletedDeliveryRecovery(aggregate RuntimeAggregate) bool {
	priorOutcome, priorTerminal, err := DeriveTerminalOutcome(aggregate.Decision, nil)
	if err != nil || !priorTerminal {
		return false
	}
	priorDeliveryID := runtimecontract.StableTerminalDeliveryID(
		aggregate.Facts.WorkspaceID,
		aggregate.Facts.RunID,
		aggregate.Decision.AuthoritySnapshot.ID,
		priorOutcome,
	)
	recovery := aggregate.Facts.Recovery.Normalized()
	return (recovery.TerminalDeliveryRequest.RequestID != "" && recovery.TerminalDeliveryRequest.TerminalDeliveryID == priorDeliveryID) ||
		(recovery.TerminalDeliveryIntervention.RequestID != "" && recovery.TerminalDeliveryIntervention.TerminalDeliveryID == priorDeliveryID)
}

func clearSupersededCompletedDeliveryRecovery(recovery *runtimecontract.RuntimeRecoveryLedger) {
	if recovery == nil {
		return
	}
	recovery.TerminalDeliveryAttempts = 0
	recovery.TerminalDeliveryRequest = runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}
	recovery.TerminalDeliveryIntervention = runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}
}

func retireRuntimeRecoverableWaitForTermination(aggregate *RuntimeAggregate, kind runtimecontract.RuntimeTerminationKind) error {
	if aggregate == nil {
		return common.ErrInvalidArgument
	}
	idx, wait, found := currentRuntimeRecoverableWait(aggregate.RecoverableWaits)
	if !found {
		return nil
	}
	allocation, found := runtimecontract.RuntimeBudgetAllocationForID(aggregate.ExecutionBudget.Allocations, wait.BudgetAllocationID)
	if !found {
		return fmt.Errorf("%w: active recoverable wait has no budget allocation", common.ErrConflict)
	}
	ownerFact := "administrative-termination/" + string(kind) + "/" + wait.WaitID
	switch allocation.State {
	case runtimecontract.RuntimeBudgetAllocationReserved:
		if wait.Status == runtimecontract.RuntimeRecoverableWaitWaiting {
			ledger, _, err := runtimecontract.ReleaseRuntimeBudgetAllocation(aggregate.ExecutionBudget, wait.BudgetAllocationID, ownerFact)
			if err != nil {
				return err
			}
			aggregate.ExecutionBudget = ledger
			aggregate.RecoverableWaits[idx].Status = runtimecontract.RuntimeRecoverableWaitExpired
			return nil
		}
		// A claimed probe may already have crossed the owner boundary. Preserve
		// conservative consumption before closing its reconciliation; cancellation
		// cannot locally prove that the physical call did not occur.
		unknownHash := runtimecontract.StableRuntimeRecoverableWaitProbeUnknownHash(wait.WaitID, wait.ProbeRequestHash)
		if err := markRecoverableWaitProbeUnknown(aggregate, wait, unknownHash); err != nil {
			return err
		}
		if err := failRecoverableWaitBudgetReconciliation(aggregate, wait, unknownHash); err != nil {
			return err
		}
		aggregate.RecoverableWaits[idx].Status = runtimecontract.RuntimeRecoverableWaitExhausted
		return nil
	case runtimecontract.RuntimeBudgetAllocationUnknown:
		unknownHash := runtimecontract.StableRuntimeRecoverableWaitProbeUnknownHash(wait.WaitID, wait.ProbeRequestHash)
		if err := failRecoverableWaitBudgetReconciliation(aggregate, wait, unknownHash); err != nil {
			return err
		}
		aggregate.RecoverableWaits[idx].Status = runtimecontract.RuntimeRecoverableWaitExhausted
		return nil
	default:
		return fmt.Errorf("%w: active recoverable wait has terminal budget allocation %q", common.ErrConflict, allocation.State)
	}
}
