package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// A Run can still be active after SM-2 sealed its terminal and before SM-4
// finished delivery. Restart must close that exact terminal, not request a
// competing administrative terminal, unless the unsealed completed terminal is
// deterministically blocked on SM-4 snapshot proof validation. Its bounded
// retry authority is the Run owner's already claimed replacement generation,
// including after automatic terminal delivery entered intervention. Neither ledger
// is reset here.
func (m *Biz) handleRestartTerminalPredecessor(ctx context.Context, cmd orchestratorevents.RequestRuntimeTerminationCommand, result magicevent.Result) (bool, *runmodel.Run, runtime.RuntimeAggregate, bool) {
	aggregate, err := m.runtimeController.Load(ctx, cmd.WorkspaceID, cmd.RunID)
	if err != nil {
		setOrchestratorAck(result, err)
		return true, nil, runtime.RuntimeAggregate{}, false
	}
	_, terminal, err := runtime.DeriveTerminalOutcome(aggregate.Decision, aggregate.Termination)
	if err != nil {
		setOrchestratorAck(result, err)
		return true, nil, aggregate, true
	}
	observed, err := (runSnapshotReader{hub: m.EventHub()}).Read(ctx, cmd.WorkspaceID, cmd.RunID)
	if err == nil {
		err = validateRestartTerminalDeliveryCommand(cmd, observed)
	}
	if err != nil {
		setOrchestratorAck(result, err)
		return true, nil, aggregate, true
	}
	if !terminal || aggregate.Termination != nil {
		return false, observed, aggregate, true
	}
	handled, fallback := m.attemptRestartTerminalPredecessorDelivery(ctx, cmd, result, aggregate)
	if fallback {
		return false, observed, aggregate, true
	}
	return handled, observed, aggregate, true
}

func (m *Biz) attemptRestartTerminalPredecessorDelivery(ctx context.Context, cmd orchestratorevents.RequestRuntimeTerminationCommand, result magicevent.Result, aggregate runtime.RuntimeAggregate) (bool, bool) {
	request, err := terminalDeliveryRequest(aggregate)
	if err != nil {
		setOrchestratorAck(result, err)
		return true, false
	}
	if runtimeTerminalDeliveryFullyAcknowledged(aggregate) {
		m.setRuntimeTerminationResult(result, request.TerminalDeliveryID, aggregate)
		return true, false
	}
	key := runtimeDriveKey(cmd.WorkspaceID, cmd.RunID)
	token, acquired := m.beginRuntimeDriveWithToken(key)
	if !acquired {
		settlementCtx := m.orchestratorBackgroundContext(ctx, cmd.WorkspaceID)
		current, loadErr := m.runtimeController.Load(settlementCtx, cmd.WorkspaceID, cmd.RunID)
		if loadErr == nil && runtimeTerminalDeliveryFullyAcknowledged(current) {
			m.setRuntimeTerminationResult(result, request.TerminalDeliveryID, current)
			return true, false
		}
		stateRevision := aggregate.StateRevision
		if loadErr == nil && current.StateRevision > stateRevision {
			stateRevision = current.StateRevision
		}
		if result != nil {
			result.Set(orchestratorevents.RequestRuntimeTerminationResult{
				TerminalDeliveryID:            request.TerminalDeliveryID,
				WorkspaceReleased:             false,
				DeliveryDeferredToActiveDrive: true,
				StateRevision:                 stateRevision,
			}, nil)
		}
		return true, false
	}
	gate, _ := m.currentRuntimeDriveGate(key)
	settlementCtx := m.orchestratorBackgroundContext(ctx, cmd.WorkspaceID)
	settlement := runtimeDriveGateSettlementRequest{
		WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, DriveKey: key,
		GateEpoch: gate.Epoch, GateToken: token, Source: "restart_original_terminal_delivery", ReleaseWhenNoLease: true,
	}
	defer func() {
		// Failure is returned to the Run replacement reducer, which alone owns
		// its bounded retry/restart schedule. Do not mint an automatic SM-4
		// lease, clear intervention, or retry beside that transaction.
		if !m.releaseRuntimeDriveGateAfterFreshNoLease(settlementCtx, settlement) {
			m.retainOrAcquireRuntimeDriveGateSettlement(settlement)
		}
	}()

	// Re-read after taking the single drive gate. Scheduled or running durable
	// drive authority must finish through its existing lane; Restart cannot steal it.
	aggregate, err = m.runtimeController.Load(ctx, cmd.WorkspaceID, cmd.RunID)
	if err == nil && aggregate.Termination == nil && runtimeTerminalDeliveryFullyAcknowledged(aggregate) {
		req, reqErr := terminalDeliveryRequest(aggregate)
		if reqErr != nil {
			setOrchestratorAck(result, reqErr)
			return true, false
		}
		m.setRuntimeTerminationResult(result, req.TerminalDeliveryID, aggregate)
		return true, false
	}
	if err == nil && aggregate.Termination == nil && runtimeTerminalDeliveryReady(aggregate) && aggregate.DriveLease != nil {
		req, reqErr := terminalDeliveryRequest(aggregate)
		if reqErr != nil {
			setOrchestratorAck(result, reqErr)
			return true, false
		}
		if result != nil {
			result.Set(orchestratorevents.RequestRuntimeTerminationResult{
				TerminalDeliveryID:            req.TerminalDeliveryID,
				WorkspaceReleased:             false,
				DeliveryDeferredToActiveDrive: true,
				StateRevision:                 aggregate.StateRevision,
			}, nil)
		}
		return true, false
	}
	if err == nil && (aggregate.DriveLease != nil || !runtimeTerminalDeliveryReady(aggregate) || aggregate.Termination != nil) {
		err = fmt.Errorf("%w: original terminal is not available for replacement delivery", common.ErrConflict)
	}
	if err == nil {
		err = m.deliverRuntimeTerminal(ctx, aggregate)
	}
	if err != nil {
		var proofUnsatisfied *runtimeTerminalProofUnsatisfiedError
		if errors.As(err, &proofUnsatisfied) &&
			aggregate.Decision.State == runtimecontract.ConvergenceStateComplete &&
			aggregate.TerminalMaterialSeal == nil &&
			len(aggregate.DeliveryAcknowledgements) == 0 &&
			aggregate.Termination == nil {
			// Fall back to explicit administrative supersession under the same
			// operator restart command (recording SupersedesUnsealedConvergence=true).
			return false, true
		}
		setOrchestratorAck(result, err)
		return true, false
	}
	completed, err := m.runtimeController.Load(ctx, cmd.WorkspaceID, cmd.RunID)
	if err == nil && !runtimeTerminalDeliveryFullyAcknowledged(completed) {
		err = fmt.Errorf("%w: original terminal delivery is not fully acknowledged", common.ErrConflict)
	}
	if err != nil {
		setOrchestratorAck(result, err)
		return true, false
	}
	request, err = terminalDeliveryRequest(completed)
	if err != nil {
		setOrchestratorAck(result, err)
		return true, false
	}
	m.setRuntimeTerminationResult(result, request.TerminalDeliveryID, completed)
	return true, false
}

func validateRestartTerminalDeliveryCommand(cmd orchestratorevents.RequestRuntimeTerminationCommand, observed *runmodel.Run) error {
	if err := cmd.Validate(); err != nil {
		return err
	}
	if observed == nil || observed.WorkspaceID != cmd.WorkspaceID || observed.ID != cmd.RunID ||
		cmd.RequestedBy != "blocks/run" || cmd.Kind.Normalized() != runtimecontract.RuntimeTerminationSuperseded {
		return fmt.Errorf("%w: restart terminal delivery requires the exact Run owner scope", common.ErrConflict)
	}
	intent := observed.ReplacementIntent
	if intent == nil || !intent.ValidFor(observed) ||
		(intent.State != runmodel.ReplacementIntentPending && intent.State != runmodel.ReplacementIntentClarificationResolutionBound) ||
		intent.RequestID != cmd.ReplacementRequestID || runmodel.StableReplacementIntentHash(*intent) != cmd.ReplacementIntentHash ||
		intent.Kind != cmd.Kind.Normalized() || strings.TrimSpace(intent.Reason) != strings.TrimSpace(cmd.Reason) ||
		intent.Recovery.State != runmodel.ReplacementRecoveryRunning || intent.Recovery.Stage != runmodel.ReplacementRecoveryAdministrativeTermination ||
		intent.Recovery.Generation != cmd.RecoveryGeneration {
		return fmt.Errorf("%w: restart terminal delivery has no matching claimed replacement generation", common.ErrConflict)
	}
	return nil
}

func resolveEffectiveRuntimeTerminationReason(cmd orchestratorevents.RequestRuntimeTerminationCommand, observed *runmodel.Run, aggregate runtime.RuntimeAggregate) string {
	reason := strings.TrimSpace(cmd.Reason)
	if cmd.Kind.Normalized() != runtimecontract.RuntimeTerminationSuperseded ||
		strings.TrimSpace(cmd.RequestedBy) != "blocks/run" ||
		observed == nil || aggregate.Termination == nil {
		return reason
	}
	recorded := aggregate.Termination.Normalized()
	if recorded.Kind != runtimecontract.RuntimeTerminationSuperseded ||
		recorded.RequestedBy != "blocks/run" ||
		recorded.Reason == reason {
		return reason
	}
	for idx := range observed.RetiredReplacementIntents {
		retired := observed.RetiredReplacementIntents[idx]
		if retired.ValidFor(observed) &&
			retired.Kind == runtimecontract.RuntimeTerminationSuperseded &&
			strings.TrimSpace(retired.Reason) == recorded.Reason &&
			retired.State == runmodel.ReplacementIntentPending &&
			retired.Recovery.Stage == runmodel.ReplacementRecoveryAdministrativeTermination &&
			retired.Recovery.State == runmodel.ReplacementRecoveryExhausted {
			return recorded.Reason
		}
	}
	return reason
}
