package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type runtimeDriveGateRegistration struct {
	Epoch uint64
	Token uint64
}

type runtimeDriveGateSettlementRegistration struct {
	Epoch     uint64
	GateToken uint64
	Token     uint64
	Request   runtimeDriveGateSettlementRequest
}

type runtimeDriveGateSettlementWakeRegistration struct {
	Epoch     uint64
	Token     uint64
	Timer     *time.Timer
	Submitted bool
}

type runtimeDriveGateSettlementTask struct {
	owner    *Biz
	epoch    uint64
	token    uint64
	callback func()
}

func (t *runtimeDriveGateSettlementTask) Run() {
	if t != nil && t.callback != nil {
		t.callback()
		return
	}
	if t != nil && t.owner != nil {
		t.owner.runRuntimeDriveGateSettlementPumpCycle(t.epoch, t.token)
	}
}

func (m *Biz) startRuntimeDriveGateSettlementPump(ctx context.Context) error {
	if m == nil || ctx == nil || m.BackgroundRoutine() == nil {
		return common.ErrInvalidArgument
	}
	m.driveMu.Lock()
	defer m.driveMu.Unlock()
	if m.runtimeLeaseTimerClosing || m.lifecycleCtx == nil || m.lifecycleCtx != ctx || ctx.Err() != nil || m.runtimeDriveGateSettlementWake.Epoch != 0 {
		return fmt.Errorf("%w: Runtime drive gate settlement pump lifecycle is unavailable", common.ErrConflict)
	}
	return nil
}

const runtimeDriveGateSettlementWakeDelay = time.Second

// armRuntimeDriveGateSettlementWakeLocked registers one lifecycle-fenced
// wakeup only while an unresolved gate settlement exists. The timer itself is
// process-local scheduling machinery; the short BackgroundRoutine task is the
// only code allowed to fresh-load or mutate Runtime authority.
func (m *Biz) armRuntimeDriveGateSettlementWakeLocked(delay time.Duration) {
	if m == nil || m.runtimeLeaseTimerClosing || m.lifecycleCtx == nil || m.lifecycleCtx.Err() != nil ||
		!m.runtimeDriveGateSettlementWakeNeededLocked() || m.runtimeDriveGateSettlementWake.Epoch != 0 {
		return
	}
	if delay <= 0 {
		delay = runtimeDriveGateSettlementWakeDelay
	}
	m.runtimeDriveGateSettlementToken++
	if m.runtimeDriveGateSettlementToken == 0 {
		m.runtimeDriveGateSettlementToken++
	}
	epoch := m.runtimeLeaseTimerEpoch
	token := m.runtimeDriveGateSettlementToken
	wake := runtimeDriveGateSettlementWakeRegistration{Epoch: epoch, Token: token}
	wake.Timer = time.AfterFunc(delay, func() { m.submitRuntimeDriveGateSettlementWake(epoch, token) })
	m.runtimeDriveGateSettlementWake = wake
}

func (m *Biz) runtimeDriveGateSettlementWakeNeededLocked() bool {
	for _, registration := range m.runtimeDriveGateSettlements {
		if !registration.Request.AwaitGateOwnerExit {
			return true
		}
	}
	return false
}

func (m *Biz) submitRuntimeDriveGateSettlementWake(epoch, token uint64) {
	if m == nil || epoch == 0 || token == 0 {
		return
	}
	m.driveMu.Lock()
	wake := m.runtimeDriveGateSettlementWake
	if m.runtimeLeaseTimerClosing || m.runtimeLeaseTimerEpoch != epoch || wake.Epoch != epoch || wake.Token != token || wake.Submitted {
		m.driveMu.Unlock()
		return
	}
	if !m.runtimeDriveGateSettlementWakeNeededLocked() {
		m.runtimeDriveGateSettlementWake = runtimeDriveGateSettlementWakeRegistration{}
		m.driveMu.Unlock()
		return
	}
	wake.Timer = nil
	wake.Submitted = true
	m.runtimeDriveGateSettlementWake = wake
	m.driveMu.Unlock()
	background := m.BackgroundRoutine()
	if background != nil {
		if err := m.scheduleOwnerWork(func(callback func()) error {
			return background.AsyncTask(&runtimeDriveGateSettlementTask{callback: callback})
		}, func() { m.runRuntimeDriveGateSettlementPumpCycle(epoch, token) }); err == nil {
			return
		} else {
			slog.Warn("workorch Runtime drive gate settlement wake rejected", "err", err)
		}
	}
	m.driveMu.Lock()
	if current := m.runtimeDriveGateSettlementWake; current.Epoch == epoch && current.Token == token && current.Submitted {
		m.runtimeDriveGateSettlementWake = runtimeDriveGateSettlementWakeRegistration{}
		m.armRuntimeDriveGateSettlementWakeLocked(runtimeDriveGateSettlementWakeDelay)
	}
	m.driveMu.Unlock()
}

func (m *Biz) runRuntimeDriveGateSettlementPumpCycle(epoch, token uint64) {
	if m == nil || epoch == 0 || token == 0 {
		return
	}
	m.driveMu.Lock()
	wake := m.runtimeDriveGateSettlementWake
	active := !m.runtimeLeaseTimerClosing && m.runtimeLeaseTimerEpoch == epoch && wake.Epoch == epoch && wake.Token == token && wake.Submitted
	m.driveMu.Unlock()
	if !active {
		return
	}
	defer func() {
		if value := recover(); value != nil {
			slog.Error("workorch Runtime drive gate settlement pump recovered panic", "panic", value)
		}
		m.driveMu.Lock()
		if current := m.runtimeDriveGateSettlementWake; current.Epoch == epoch && current.Token == token {
			m.runtimeDriveGateSettlementWake = runtimeDriveGateSettlementWakeRegistration{}
			m.armRuntimeDriveGateSettlementWakeLocked(runtimeDriveGateSettlementWakeDelay)
		}
		m.driveMu.Unlock()
	}()
	m.reconcilePendingRuntimeDriveGateSettlements()
}

// runtimeDriveGateSettlementRequest is process-local wakeup input for the one
// SM-4 exit reconciler. It cannot authorize a drive: Retry may only request the
// existing owner-private lease-schedule event, while LeaseHint is used solely
// to keep an unmounted generation visible until the next fresh aggregate load.
type runtimeDriveGateSettlementRequest struct {
	WorkspaceID        common.WorkspaceID
	RunID              common.RunID
	DriveKey           string
	GateEpoch          uint64
	GateToken          uint64
	Source             string
	Retry              runtimeRecoveryLeaseRequest
	HasRetry           bool
	LeaseHint          runtimecontract.RuntimeDriveLease
	HasLeaseHint       bool
	ReleaseWhenNoLease bool
	// AwaitGateOwnerExit is an owner-local handoff fence. A concurrent
	// administrative termination may persist while an older worker still owns
	// this gate; the lifecycle wake must remain dormant until that exact worker
	// reaches its exit boundary. It is never persisted Runtime authority.
	AwaitGateOwnerExit bool
}

func runtimeDriveGateSettlementForScheduledRequest(request scheduledRuntimeDriveRequest, retry *runtimeRecoveryLeaseRequest, releaseWhenNoLease bool) runtimeDriveGateSettlementRequest {
	settlement := runtimeDriveGateSettlementRequest{
		WorkspaceID: request.workspaceID, RunID: request.runID, DriveKey: request.driveKey,
		GateEpoch: request.gateEpoch, GateToken: request.gateToken,
		Source: request.source, ReleaseWhenNoLease: releaseWhenNoLease,
	}
	if retry != nil {
		settlement.Retry = *retry
		settlement.HasRetry = true
		settlement.ReleaseWhenNoLease = false
	}
	return settlement
}

// runtimeScheduledDriveRequestActive prevents an accepted-but-queued callback
// from crossing Stop/Start or a same-epoch gate release/reacquire. The exact
// gate identity is captured before BackgroundRoutine submission and is never
// rediscovered from current process state by the callback.
func (m *Biz) runtimeScheduledDriveRequestActive(request scheduledRuntimeDriveRequest) bool {
	if m == nil || request.driveKey == "" || request.gateEpoch == 0 || request.gateToken == 0 {
		return false
	}
	m.driveMu.Lock()
	gate, ownsGate := m.drivingRuns[request.driveKey]
	active := !m.runtimeLeaseTimerClosing && m.runtimeLeaseTimerEpoch == request.gateEpoch && ownsGate &&
		gate.Epoch == request.gateEpoch && gate.Token == request.gateToken
	m.driveMu.Unlock()
	return active
}

func runtimeDriveGateSettlementForLease(lease runtimecontract.RuntimeDriveLease, source string) runtimeDriveGateSettlementRequest {
	return runtimeDriveGateSettlementRequest{
		WorkspaceID: lease.WorkspaceID, RunID: lease.RunID, DriveKey: runtimeDriveKey(lease.WorkspaceID, lease.RunID), Source: source,
		LeaseHint: lease.Clone(), HasLeaseHint: true,
	}
}

func runtimeDriveKey(workspaceID common.WorkspaceID, runID common.RunID) string {
	return string(workspaceID) + "\x00" + string(runID)
}

func runtimeDriveWorkspaceID(key string) common.WorkspaceID {
	workspaceID, _, ok := strings.Cut(key, "\x00")
	if !ok {
		return ""
	}
	return common.WorkspaceID(strings.TrimSpace(workspaceID))
}

// reconcileRuntimeDriveGateSettlement is the only non-Stop exit settlement
// for a run gate. It never trusts process-local timer/latch state as Runtime
// authority: every attempt fresh-loads the Run aggregate, adopts scheduled
// authority exactly, or converts the current running G to scheduled G+1 only
// through the Orchestrator-private recovery event. A false result means the
// caller must leave the gate in place and let the lifecycle pump retry.
func (m *Biz) reconcileRuntimeDriveGateSettlement(ctx context.Context, request runtimeDriveGateSettlementRequest) bool {
	if m == nil || m.runtimeController == nil || request.WorkspaceID == "" || request.RunID == "" ||
		request.DriveKey != runtimeDriveKey(request.WorkspaceID, request.RunID) || request.GateEpoch == 0 || request.GateToken == 0 ||
		!m.runtimeDriveGateMatches(request.DriveKey, request.GateEpoch, request.GateToken) {
		return false
	}
	aggregate, err := m.runtimeController.Load(ctx, request.WorkspaceID, request.RunID)
	if err != nil && !errors.Is(err, common.ErrNotFound) {
		return false
	}
	if errors.Is(err, common.ErrNotFound) {
		return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
	}

	// A fully acknowledged terminal has no remaining delivery authority. Clear
	// only the exact running generation before considering budget settlement or
	// ordinary interrupted-running recovery; a response-loss reload proves the
	// same result without manufacturing G+1.
	if runtimeTerminalDeliveryReady(aggregate) && runtimeTerminalDeliveryFullyAcknowledged(aggregate) {
		settledAggregate, settled := m.settleFullyAcknowledgedRuntimeDriveLease(ctx, aggregate)
		if !settled {
			return false
		}
		aggregate = settledAggregate
		if aggregate.DriveLease != nil {
			// A fully acknowledged terminal has no legal scheduled or running
			// successor. Never remount it; a fresh exact owner event must clear it.
			return false
		}
		return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
	}
	if aggregate.DriveLease == nil && request.ReleaseWhenNoLease {
		// A successful synchronous DriveRuntime is reducer-only; its caller owns
		// the normal projection/delivery phase. Once fresh state proves there is no
		// durable successor, exit settlement must not infer a second terminal
		// delivery or recovery budget from that clean outcome.
		return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
	}
	if runtimeTerminalDeliveryReady(aggregate) {
		// Terminal authority always supersedes a stale process-local nonterminal
		// retry. This one lane distinguishes a first owner delivery from an exact
		// failed-generation budget settlement and is the only place that may mint
		// the corresponding canonical successor.
		return m.reconcileRuntimeTerminalDeliveryAtGate(ctx, aggregate, request)
	}
	if request.HasRetry && request.Retry.AwaitingNonTerminalRecovery {
		return m.settleRuntimeNonTerminalRecoveryAtGate(ctx, aggregate, request)
	}

	if request.HasRetry {
		retry := request.Retry
		if aggregate.DriveLease != nil && aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseScheduled {
			return m.mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx, request, aggregate.DriveLease.Clone(), request.Source+":retry_successor")
		}
		if aggregate.DriveLease != nil && aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseRunning {
			if retry.FromRunningGeneration == 0 || retry.FromRunningGeneration != aggregate.DriveLease.RecoveryGeneration {
				return false
			}
		}
		switch m.scheduleRuntimeRecoveryLeaseDisposition(ctx, request.WorkspaceID, request.RunID, retry) {
		case runtimeRecoveryLeaseScheduleMounted:
			return true
		case runtimeRecoveryLeaseScheduleTerminalComplete:
			return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
		default:
			return false
		}
	}

	if aggregate.DriveLease != nil && aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseRunning {
		for attempt := 0; attempt < runtimeTerminalDeliveryCASRebaseLimit; attempt++ {
			runningGeneration := aggregate.DriveLease.RecoveryGeneration
			recovered, _, recoverErr := m.runtimeRecoverDriveLease(ctx, request.WorkspaceID, request.RunID, time.Now().UTC().Add(time.Second).Format(time.RFC3339Nano))
			if recoverErr == nil && recovered.WorkspaceID != "" {
				if recovered.Validate() != nil || recovered.State != runtimecontract.RuntimeDriveLeaseScheduled || recovered.RecoveryGeneration != runningGeneration+1 {
					return false
				}
				aggregate.DriveLease = &recovered
				break
			}
			fresh, loadErr := m.runtimeController.Load(ctx, request.WorkspaceID, request.RunID)
			if loadErr != nil {
				return false
			}
			aggregate = fresh
			if aggregate.DriveLease == nil || aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseScheduled {
				break
			}
		}
		if aggregate.DriveLease != nil && aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseRunning {
			return false
		}
	}
	if aggregate.DriveLease != nil {
		lease := aggregate.DriveLease.Clone()
		if lease.Validate() != nil || lease.State != runtimecontract.RuntimeDriveLeaseScheduled {
			return false
		}
		return m.mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx, request, lease, request.Source+":exit_settlement")
	}
	if request.ReleaseWhenNoLease {
		return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
	}
	return m.settleActionableRuntimeWithoutDriveLease(ctx, aggregate, request)
}

// settleRuntimeNonTerminalRecoveryAtGate is the only outer adapter for the
// atomic generic persistence recovery event. It fresh-reissues the request
// fence after an indeterminate load/CAS, then mounts the event's already
// persisted successor. It never calls DriveLeaseScheduled or consumes a
// provider/operation budget.
func (m *Biz) settleRuntimeNonTerminalRecoveryAtGate(
	ctx context.Context,
	aggregate runtime.RuntimeAggregate,
	settlement runtimeDriveGateSettlementRequest,
) bool {
	retry := settlement.Retry
	if aggregate.DriveLease != nil {
		lease := aggregate.DriveLease.Clone()
		if lease.State == runtimecontract.RuntimeDriveLeaseScheduled {
			return m.mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx, settlement, lease, settlement.Source+":nonterminal_recovery")
		}
		if lease.State != runtimecontract.RuntimeDriveLeaseRunning ||
			lease.RecoveryGeneration != retry.FromRunningGeneration {
			return false
		}
	} else if retry.FromRunningGeneration != 0 {
		// A nonzero request may replace only its exact running generation. If
		// another transition retired it, the fresh aggregate's terminal or
		// durable successor path—not this stale local error—must take over.
		return false
	}
	recoveryRequest, err := runtime.NewRuntimeNonTerminalRecoveryRequest(
		settlement.WorkspaceID,
		settlement.RunID,
		retry.FromRunningGeneration,
		aggregate.StateRevision,
		time.Now().UTC().Format(time.RFC3339Nano),
		retry.NonTerminalRecoveryCause,
	)
	if err != nil {
		return false
	}
	result, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind:  runtime.RuntimeInternalEventNonTerminalRecoveryScheduled,
		Scope: runtime.RuntimeInternalEventScope{WorkspaceID: settlement.WorkspaceID, RunID: settlement.RunID},
		Delivery: &runtime.RuntimeInternalDeliveryPayload{
			NonTerminalRecoveryRequest: &recoveryRequest,
			NonTerminalRecoveryCause:   retry.NonTerminalRecoveryCause,
		},
	})
	if err == nil && runtimeNonTerminalRecoveryResultMatches(result, recoveryRequest) {
		if result.DriveLease != nil && result.DriveLease.State == runtimecontract.RuntimeDriveLeaseScheduled {
			return m.mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx, settlement, result.DriveLease.Clone(), settlement.Source+":nonterminal_recovery_committed")
		}
		if result.Aggregate.DriveLease != nil && result.Aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseScheduled {
			return m.mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx, settlement, result.Aggregate.DriveLease.Clone(), settlement.Source+":nonterminal_recovery_committed")
		}
	}
	fresh, loadErr := m.runtimeController.Load(ctx, settlement.WorkspaceID, settlement.RunID)
	if loadErr != nil {
		return false
	}
	if runtimeTerminalDeliveryReady(fresh) {
		return m.reconcileRuntimeTerminalDeliveryAtGate(ctx, fresh, settlement)
	}
	if fresh.DriveLease != nil && fresh.DriveLease.State == runtimecontract.RuntimeDriveLeaseScheduled {
		return m.mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx, settlement, fresh.DriveLease.Clone(), settlement.Source+":nonterminal_recovery_rebased")
	}
	return false
}

func (m *Biz) reconcileRuntimeTerminalDeliveryAtGate(ctx context.Context, aggregate runtime.RuntimeAggregate, request runtimeDriveGateSettlementRequest) bool {
	recovery := aggregate.Facts.Recovery.Normalized()
	if recovery.TerminalDeliveryIntervention.Validate() == nil {
		if aggregate.DriveLease != nil {
			return false
		}
		return m.releaseRuntimeDriveGateForTerminalIntervention(ctx, request, recovery.TerminalDeliveryIntervention)
	}
	if aggregate.DriveLease != nil && aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseScheduled {
		return m.mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx, request, aggregate.DriveLease.Clone(), request.Source+":terminal_scheduled")
	}

	// An unresolved budget CAS proves that a delivery attempt failed even when
	// the response was lost before its stable request identity could be returned.
	// Derive an invalid/zero local identity again from this fresh terminal while
	// preserving the exact failed generation carried separately by the intent.
	if request.HasRetry && request.Retry.AwaitingTerminalDeliveryBudget {
		failedGeneration := request.Retry.TerminalDeliveryFailedGeneration
		recoveryRequest := request.Retry.TerminalDeliveryRecoveryRequest.Normalized()
		if recoveryRequest.Validate() != nil || recoveryRequest.FailedLeaseGeneration != failedGeneration {
			var err error
			recoveryRequest, err = runtimeTerminalDeliveryRecoveryRequestFromAggregate(aggregate, failedGeneration)
			if err != nil {
				return false
			}
		}
		return m.settleRuntimeTerminalDeliveryFailureAtGate(ctx, aggregate, request, failedGeneration, recoveryRequest)
	}

	if aggregate.DriveLease != nil && aggregate.DriveLease.State == runtimecontract.RuntimeDriveLeaseRunning {
		running := aggregate.DriveLease.Clone()
		canonicalTerminal := running.Reason == runtimecontract.RuntimeDriveLeaseReasonDeliveryRetry && running.FailureSignature == "terminal-delivery"
		localTerminalRetry := request.HasRetry && request.Retry.Reason == runtimecontract.RuntimeDriveLeaseReasonDeliveryRetry &&
			request.Retry.FailureSignature == "terminal-delivery" && request.Retry.RecoveryRequestID != ""
		if canonicalTerminal || localTerminalRetry {
			return m.settleRuntimeTerminalDeliveryFailureAtGate(ctx, aggregate, request, running.RecoveryGeneration, runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{})
		}
		// A terminal committed while a nonterminal worker was in flight has not
		// necessarily been delivered. Ignore that stale local retry and perform the
		// first idempotent owner delivery before spending terminal retry budget.
		return m.deliverFirstRuntimeTerminalAtGate(ctx, aggregate, request, running.RecoveryGeneration)
	}

	if aggregate.DriveLease != nil {
		return false
	}
	if authorization := recovery.TerminalDeliveryRequest; authorization.Validate() == nil {
		// A consumed R(F) with no lease is the crash/stale-claim cut before its
		// canonical F+1 schedule. Re-materialize it without another delivery or
		// another budget write.
		return m.settleRuntimeTerminalDeliveryFailureAtGate(ctx, aggregate, request, authorization.FailedLeaseGeneration, authorization)
	}
	failedGeneration := uint64(0)
	if retired := recovery.RetiredTerminalDeliveryLease; retired.Validate() == nil && retired.State == runtimecontract.RuntimeDriveLeaseRunning &&
		recovery.RetiredTerminalDeliveryLeaseRecoveryRequestID == "" {
		failedGeneration = retired.RecoveryGeneration
	}
	return m.deliverFirstRuntimeTerminalAtGate(ctx, aggregate, request, failedGeneration)
}

func (m *Biz) settleRuntimeTerminalDeliveryFailureAtGate(
	ctx context.Context,
	aggregate runtime.RuntimeAggregate,
	request runtimeDriveGateSettlementRequest,
	failedGeneration uint64,
	existing runtimecontract.RuntimeTerminalDeliveryRecoveryRequest,
) bool {
	recoveryRequest := existing.Normalized()
	if recoveryRequest.Validate() != nil || recoveryRequest.FailedLeaseGeneration != failedGeneration {
		var err error
		recoveryRequest, err = runtimeTerminalDeliveryRecoveryRequestFromAggregate(aggregate, failedGeneration)
		if err != nil {
			return false
		}
	}
	scheduledRequest := scheduledRuntimeDriveRequest{
		workspaceID: request.WorkspaceID, runID: request.RunID, source: request.Source,
		driveKey: request.DriveKey, leaseGeneration: failedGeneration,
	}
	settledRequest, authorized, settled := m.consumeRuntimeDeliveryRetryBudget(ctx, scheduledRequest, recoveryRequest)
	if !settled {
		return false
	}
	if !authorized {
		fresh, err := m.runtimeController.Load(ctx, request.WorkspaceID, request.RunID)
		if err != nil {
			return false
		}
		if runtimeTerminalDeliveryReady(fresh) && runtimeTerminalDeliveryFullyAcknowledged(fresh) {
			completed, ok := m.settleFullyAcknowledgedRuntimeDriveLease(ctx, fresh)
			return ok && completed.DriveLease == nil && m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
		}
		return m.releaseRuntimeDriveGateForTerminalIntervention(ctx, request, settledRequest)
	}
	retry := runtimeDeliveryRecoveryLease(request.Source, "terminal-delivery", settledRequest.RequestID)
	retry.FromRunningGeneration = failedGeneration
	switch m.scheduleRuntimeRecoveryLeaseDisposition(ctx, request.WorkspaceID, request.RunID, *retry) {
	case runtimeRecoveryLeaseScheduleMounted:
		return true
	case runtimeRecoveryLeaseScheduleTerminalComplete:
		return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
	default:
		return false
	}
}

func (m *Biz) deliverFirstRuntimeTerminalAtGate(
	ctx context.Context,
	aggregate runtime.RuntimeAggregate,
	request runtimeDriveGateSettlementRequest,
	failedGeneration uint64,
) bool {
	if err := m.deliverRuntimeTerminal(ctx, aggregate); err != nil {
		return m.settleRuntimeTerminalDeliveryFailureAtGate(ctx, aggregate, request, failedGeneration, runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{})
	}
	fresh, err := m.runtimeController.Load(ctx, request.WorkspaceID, request.RunID)
	if err != nil || !runtimeTerminalDeliveryReady(fresh) || !runtimeTerminalDeliveryFullyAcknowledged(fresh) {
		return false
	}
	settled, ok := m.settleFullyAcknowledgedRuntimeDriveLease(ctx, fresh)
	if !ok || settled.DriveLease != nil {
		return false
	}
	return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
}

func (m *Biz) settleFullyAcknowledgedRuntimeDriveLease(ctx context.Context, aggregate runtime.RuntimeAggregate) (runtime.RuntimeAggregate, bool) {
	if aggregate.DriveLease == nil {
		return aggregate, true
	}
	for attempt := 0; attempt < runtimeTerminalDeliveryCASRebaseLimit; attempt++ {
		if aggregate.DriveLease == nil {
			return aggregate, true
		}
		lease := aggregate.DriveLease.Clone()
		_, releaseErr := m.runtimeReleaseDriveLease(ctx, lease.WorkspaceID, lease.RunID, lease.RecoveryGeneration)
		fresh, loadErr := m.runtimeController.Load(ctx, lease.WorkspaceID, lease.RunID)
		if loadErr == nil {
			if fresh.DriveLease == nil {
				return fresh, true
			}
			if !runtimeTerminalDeliveryReady(fresh) || !runtimeTerminalDeliveryFullyAcknowledged(fresh) {
				return fresh, false
			}
			aggregate = fresh
		}
		if releaseErr == nil && loadErr != nil {
			return runtime.RuntimeAggregate{}, false
		}
	}
	return aggregate, false
}

func (m *Biz) settleActionableRuntimeWithoutDriveLease(ctx context.Context, aggregate runtime.RuntimeAggregate, request runtimeDriveGateSettlementRequest) bool {
	if runtimeTerminalDeliveryReady(aggregate) {
		// Terminal state is handled before local Retry by
		// reconcileRuntimeTerminalDeliveryAtGate. Reaching this helper with a
		// terminal aggregate would reintroduce a parallel budget/delivery path.
		return false
	}
	if aggregate.Decision.State == runtimecontract.ConvergenceStateNeedGovernance && m.runtimeGovernanceWaitAcknowledged(ctx, aggregate) {
		return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
	}
	if pending, ok := runtimePendingProviderTransportRetry(aggregate); ok {
		retry := *m.runtimeProviderTransportRecoveryLeaseRequest(pending, request.Source)
		return m.scheduleRuntimeRecoveryLeaseDisposition(ctx, request.WorkspaceID, request.RunID, retry) == runtimeRecoveryLeaseScheduleMounted
	}
	// Any other no-lease nonterminal remains actionable. Persist an immediate
	// owner-private re-drive authority instead of opening the gate to naked
	// ingress or relying on the local pump as business authority.
	retry := runtimeRecoveryLeaseRequest{
		Reason:           runtimecontract.RuntimeDriveLeaseReasonPersistedPending,
		FailureSignature: fmt.Sprintf("exit-settlement/%d", aggregate.StateRevision), Delay: time.Millisecond, Source: request.Source,
	}
	return m.scheduleRuntimeRecoveryLeaseDisposition(ctx, request.WorkspaceID, request.RunID, retry) == runtimeRecoveryLeaseScheduleMounted
}

func (m *Biz) releaseRuntimeDriveGateForTerminalIntervention(
	ctx context.Context,
	request runtimeDriveGateSettlementRequest,
	recoveryRequest runtimecontract.RuntimeTerminalDeliveryRecoveryRequest,
) bool {
	aggregate, err := m.runtimeController.Load(ctx, request.WorkspaceID, request.RunID)
	if err != nil || aggregate.DriveLease != nil ||
		aggregate.Facts.Recovery.Normalized().TerminalDeliveryIntervention != recoveryRequest.Normalized() {
		return false
	}
	return m.releaseRuntimeDriveGateAfterFreshNoLease(ctx, request)
}

func (m *Biz) runtimeGovernanceWaitAcknowledged(ctx context.Context, aggregate runtime.RuntimeAggregate) bool {
	result, err := runtimeGovernedWaitDriveResult(aggregate)
	if err != nil {
		return false
	}
	record := runtimecontract.RuntimeStateRecord(aggregate)
	handoff, governed, err := runtimeGovernanceLifecycleHandoffFromState(&record)
	if err != nil || !governed {
		return false
	}
	run, err := (runSnapshotReader{hub: m.EventHub()}).Read(ctx, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID)
	if err != nil {
		return false
	}
	if (run.State != common.RunStateBlockedOnDecision || run.BlockingTicketID != result.BlockingTicketID) &&
		(run.State != common.RunStateBlockedOnApproval || run.BlockingApprovalID != result.BlockingApprovalID) {
		return false
	}
	fact, err := runGovernanceWaitFact(
		aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, handoff.AuthoritySnapshotID, handoff.DefinitionRevision,
		handoff.EvidenceRevision, handoff.DispatchID, handoff.TicketID, handoff.ApprovalID,
	)
	return err == nil && validateRunGovernanceWaitAcknowledgement(runevents.RunLifecycleCommandResult{Run: run}, fact, aggregate.StateRevision) == nil
}

// releaseRuntimeDriveGateAfterFreshNoLease makes the no-authority result and
// a concurrently latched lifecycle successor one atomic local handoff. The
// fresh load above authorizes release only when no newer latch won this lock.
func (m *Biz) releaseRuntimeDriveGateAfterFreshNoLease(ctx context.Context, request runtimeDriveGateSettlementRequest) bool {
	lease, retained, released := m.takePersistedRuntimeDriveLeaseMountExact(request.DriveKey, request.GateEpoch, request.GateToken, true)
	if !retained {
		return released
	}
	return m.mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx, request, lease, request.Source+":latched_settlement")
}

func (m *Biz) mountScheduledRuntimeDriveLeaseAtOwnedGate(ctx context.Context, request runtimeDriveGateSettlementRequest, lease runtimecontract.RuntimeDriveLease, source string) bool {
	key := request.DriveKey
	if m == nil || key == "" || key != runtimeDriveKey(lease.WorkspaceID, lease.RunID) || lease.Validate() != nil || lease.State != runtimecontract.RuntimeDriveLeaseScheduled ||
		!m.runtimeDriveGateMatches(key, request.GateEpoch, request.GateToken) {
		return false
	}
	if !m.enqueueRuntimeDriveLeaseTimer(ctx, lease, source) {
		m.retainPendingRuntimeDriveLeaseMount(key, lease)
		return false
	}
	m.clearPersistedRuntimeDriveLeaseMount(key, lease.RecoveryGeneration)
	m.observeRuntimeDrive(ctx, orchestratorevents.RuntimeDriveObservedData{
		WorkspaceID: lease.WorkspaceID, RunID: lease.RunID, Kind: orchestratorevents.RuntimeDriveObservationRetryTimerScheduled,
		AggregateRevision: lease.AggregateRevision, RecoveryGeneration: lease.RecoveryGeneration, FailureCategory: string(lease.Reason), LeaseState: lease.State, Source: source,
	})
	return true
}

func (m *Biz) runtimeDriveGateMatches(key string, epoch uint64, gateToken uint64) bool {
	if m == nil || key == "" || epoch == 0 || gateToken == 0 {
		return false
	}
	m.driveMu.Lock()
	gate, ok := m.drivingRuns[key]
	m.driveMu.Unlock()
	return ok && gate.Epoch == epoch && gate.Token == gateToken
}

// retainPendingRuntimeDriveLeaseMount marks an exact, currently unmounted
// generation behind the already-owned gate. The paired registration+latch is
// only a delivery wake hint: beginRuntimeLeaseTimer can distinguish it from a
// live timer and the one-shot settlement wake will fresh-load before retrying.
func (m *Biz) retainPendingRuntimeDriveLeaseMount(key string, lease runtimecontract.RuntimeDriveLease) bool {
	if m == nil || key == "" || key != runtimeDriveKey(lease.WorkspaceID, lease.RunID) || lease.Validate() != nil || lease.State != runtimecontract.RuntimeDriveLeaseScheduled {
		return false
	}
	m.driveMu.Lock()
	defer m.driveMu.Unlock()
	if m.runtimeLeaseTimerClosing {
		return false
	}
	gate, ownsGate := m.drivingRuns[key]
	if !ownsGate || gate.Epoch == 0 || gate.Token == 0 || gate.Epoch != m.runtimeLeaseTimerEpoch {
		return false
	}
	if m.persistedLeaseMounts == nil {
		m.persistedLeaseMounts = map[string]runtimecontract.RuntimeDriveLease{}
	}
	if current, ok := m.persistedLeaseMounts[key]; ok {
		if current.RecoveryGeneration > lease.RecoveryGeneration ||
			(current.RecoveryGeneration == lease.RecoveryGeneration && !runtimecontract.SameRuntimeDriveLeaseIdentity(current, lease)) {
			return false
		}
	}
	if m.retryLeaseTimers == nil {
		m.retryLeaseTimers = map[string]runtimeLeaseTimerRegistration{}
	}
	if current, ok := m.retryLeaseTimers[key]; ok && current.Epoch == gate.Epoch && current.GateToken == gate.Token {
		if current.Generation > lease.RecoveryGeneration ||
			(current.Generation == lease.RecoveryGeneration && !runtimecontract.SameRuntimeDriveLeaseIdentity(current.Lease, lease)) {
			return false
		}
	}
	m.persistedLeaseMounts[key] = lease.Clone()
	m.retryLeaseTimers[key] = runtimeLeaseTimerRegistration{Generation: lease.RecoveryGeneration, Epoch: gate.Epoch, GateToken: gate.Token, Lease: lease.Clone()}
	return true
}

func mergeRuntimeDriveGateSettlementRequest(current, next runtimeDriveGateSettlementRequest) runtimeDriveGateSettlementRequest {
	merged := next
	if merged.Source == "" {
		merged.Source = current.Source
	}
	if !merged.HasRetry && current.HasRetry {
		merged.Retry, merged.HasRetry = current.Retry, true
	}
	if current.HasLeaseHint && (!merged.HasLeaseHint || current.LeaseHint.RecoveryGeneration > merged.LeaseHint.RecoveryGeneration) {
		merged.LeaseHint, merged.HasLeaseHint = current.LeaseHint.Clone(), true
	}
	if current.HasRetry || next.HasRetry {
		merged.ReleaseWhenNoLease = false
	} else {
		merged.ReleaseWhenNoLease = current.ReleaseWhenNoLease && next.ReleaseWhenNoLease
	}
	// A dormant handoff becomes runnable as soon as either the exact gate owner
	// exits or another already-active settlement has taken responsibility for
	// the gate. Never let a later handoff put an active settlement back to
	// sleep; there may no longer be a worker capable of activating it again.
	merged.AwaitGateOwnerExit = current.AwaitGateOwnerExit && next.AwaitGateOwnerExit
	return merged
}

// retainRuntimeDriveGateSettlement registers a lifecycle/epoch-fenced local
// wake hint. The StartContext-installed pump is independent of the one-shot
// AsyncFunction whose rejection caused the settlement, so a durable lease is
// never left with a gate but no future in-process wakeup.
func (m *Biz) retainRuntimeDriveGateSettlement(request runtimeDriveGateSettlementRequest) bool {
	if m == nil || request.WorkspaceID == "" || request.RunID == "" || request.DriveKey != runtimeDriveKey(request.WorkspaceID, request.RunID) {
		return false
	}
	m.driveMu.Lock()
	defer m.driveMu.Unlock()
	if m.runtimeLeaseTimerClosing {
		return false
	}
	gate, ownsGate := m.drivingRuns[request.DriveKey]
	if !ownsGate || gate.Epoch == 0 || gate.Token == 0 || gate.Epoch != m.runtimeLeaseTimerEpoch {
		return false
	}
	if (request.GateEpoch != 0 && request.GateEpoch != gate.Epoch) || (request.GateToken != 0 && request.GateToken != gate.Token) {
		return false
	}
	request.GateEpoch, request.GateToken = gate.Epoch, gate.Token
	if m.runtimeDriveGateSettlements == nil {
		m.runtimeDriveGateSettlements = map[string]runtimeDriveGateSettlementRegistration{}
	}
	if current, ok := m.runtimeDriveGateSettlements[request.DriveKey]; ok && current.Epoch == gate.Epoch && current.GateToken == gate.Token {
		request = mergeRuntimeDriveGateSettlementRequest(current.Request, request)
	}
	m.runtimeDriveGateSettlementToken++
	if m.runtimeDriveGateSettlementToken == 0 {
		m.runtimeDriveGateSettlementToken++
	}
	m.runtimeDriveGateSettlements[request.DriveKey] = runtimeDriveGateSettlementRegistration{Epoch: gate.Epoch, GateToken: gate.Token, Token: m.runtimeDriveGateSettlementToken, Request: request}
	m.armRuntimeDriveGateSettlementWakeLocked(runtimeDriveGateSettlementWakeDelay)
	return true
}

// retainOrAcquireRuntimeDriveGateSettlement closes the handoff window where
// the previously observed gate owner exits immediately before a termination
// or governance finalizer installs its wake hint. A newly acquired gate is
// settlement-owned and therefore active; an existing worker-owned gate keeps
// the caller's dormant owner-exit fence.
func (m *Biz) retainOrAcquireRuntimeDriveGateSettlement(request runtimeDriveGateSettlementRequest) bool {
	if m == nil {
		return false
	}
	if m.retainRuntimeDriveGateSettlement(request) {
		return true
	}
	gateToken, acquired := m.beginRuntimeDriveWithToken(request.DriveKey)
	gate, ownsGate := m.currentRuntimeDriveGate(request.DriveKey)
	if !ownsGate || gate.Token == 0 || (acquired && gate.Token != gateToken) {
		return false
	}
	request.GateEpoch, request.GateToken = gate.Epoch, gate.Token
	request.AwaitGateOwnerExit = request.AwaitGateOwnerExit && !acquired
	return m.retainRuntimeDriveGateSettlement(request)
}

func (m *Biz) settleRuntimeDriveGateOrRetain(ctx context.Context, request runtimeDriveGateSettlementRequest) bool {
	if request.GateEpoch == 0 || request.GateToken == 0 {
		gate, ok := m.currentRuntimeDriveGate(request.DriveKey)
		if !ok {
			return false
		}
		request.GateEpoch, request.GateToken = gate.Epoch, gate.Token
	}
	// The active settlement is claimed below before owner I/O so a successful
	// fresh decision can release the gate atomically. Restore that exact claim
	// before propagating a panic to the lifecycle cycle fence; otherwise the
	// cycle has no pending entry from which to re-arm its one-shot wake.
	defer func() {
		if panicValue := recover(); panicValue != nil {
			if request.HasLeaseHint {
				m.retainPendingRuntimeDriveLeaseMount(request.DriveKey, request.LeaseHint)
			}
			m.retainRuntimeDriveGateSettlement(request)
			panic(panicValue)
		}
	}()
	if pending, claimed := m.takeRuntimeDriveGateSettlementForReconcile(request.DriveKey, request.GateEpoch, request.GateToken); claimed {
		request = mergeRuntimeDriveGateSettlementRequest(pending, request)
		request.AwaitGateOwnerExit = false
	}
	if m.reconcileRuntimeDriveGateSettlement(ctx, request) {
		return true
	}
	if request.HasLeaseHint {
		m.retainPendingRuntimeDriveLeaseMount(request.DriveKey, request.LeaseHint)
	}
	m.retainRuntimeDriveGateSettlement(request)
	return false
}

// takeRuntimeDriveGateSettlementForReconcile temporarily claims the exact
// active local wake before owner I/O. This lets a successful fresh no-authority
// decision release its own gate, while any handoff registered concurrently
// during that I/O remains visible to the final release and therefore keeps the
// gate. A dormant owner-exit handoff is never claimed by the one-shot wake task.
func (m *Biz) takeRuntimeDriveGateSettlementForReconcile(key string, epoch uint64, gateToken uint64) (runtimeDriveGateSettlementRequest, bool) {
	if m == nil || key == "" || epoch == 0 || gateToken == 0 {
		return runtimeDriveGateSettlementRequest{}, false
	}
	m.driveMu.Lock()
	defer m.driveMu.Unlock()
	current, ok := m.runtimeDriveGateSettlements[key]
	if !ok || current.Epoch != epoch || current.GateToken != gateToken || current.Request.AwaitGateOwnerExit {
		return runtimeDriveGateSettlementRequest{}, false
	}
	delete(m.runtimeDriveGateSettlements, key)
	return current.Request, true
}

// settleRuntimeDriveGateAtOwnerExit activates a termination handoff which was
// deliberately hidden from the settlement wake while an older worker still
// owned the gate. The exact epoch/token means an old exit can neither activate
// nor clear a later gate acquired in the same lifecycle.
func (m *Biz) settleRuntimeDriveGateAtOwnerExit(ctx context.Context, request runtimeDriveGateSettlementRequest) bool {
	if m == nil || request.DriveKey == "" || request.GateEpoch == 0 || request.GateToken == 0 {
		return false
	}
	m.driveMu.Lock()
	if current, ok := m.runtimeDriveGateSettlements[request.DriveKey]; ok &&
		current.Epoch == request.GateEpoch && current.GateToken == request.GateToken && current.Request.AwaitGateOwnerExit {
		pending := current.Request
		pending.AwaitGateOwnerExit = false
		request = mergeRuntimeDriveGateSettlementRequest(request, pending)
		request.AwaitGateOwnerExit = false
		current.Request = request
		m.runtimeDriveGateSettlements[request.DriveKey] = current
	}
	m.driveMu.Unlock()
	return m.settleRuntimeDriveGateOrRetain(ctx, request)
}

func (m *Biz) activateRuntimeDriveGateSettlementAtOwnerExit(request runtimeDriveGateSettlementRequest) {
	if m == nil || request.DriveKey == "" || request.GateEpoch == 0 || request.GateToken == 0 {
		return
	}
	m.driveMu.Lock()
	if current, ok := m.runtimeDriveGateSettlements[request.DriveKey]; ok &&
		current.Epoch == request.GateEpoch && current.GateToken == request.GateToken && current.Request.AwaitGateOwnerExit {
		current.Request.AwaitGateOwnerExit = false
		m.runtimeDriveGateSettlements[request.DriveKey] = current
		m.armRuntimeDriveGateSettlementWakeLocked(runtimeDriveGateSettlementWakeDelay)
	}
	m.driveMu.Unlock()
}

func (m *Biz) currentRuntimeDriveGate(key string) (runtimeDriveGateRegistration, bool) {
	if m == nil || key == "" {
		return runtimeDriveGateRegistration{}, false
	}
	m.driveMu.Lock()
	gate, ok := m.drivingRuns[key]
	m.driveMu.Unlock()
	return gate, ok
}

func (m *Biz) runtimeDriveGateSettlementIdentity(key string) (uint64, uint64) {
	if m == nil || key == "" {
		return 0, 0
	}
	m.driveMu.Lock()
	registration, ok := m.runtimeDriveGateSettlements[key]
	m.driveMu.Unlock()
	if !ok {
		return 0, 0
	}
	return registration.Epoch, registration.Token
}

func (m *Biz) clearRuntimeDriveGateSettlement(key string, epoch uint64, token uint64) {
	if m == nil || key == "" {
		return
	}
	m.driveMu.Lock()
	if current, ok := m.runtimeDriveGateSettlements[key]; ok &&
		(epoch == 0 || (current.Epoch == epoch && current.Token == token)) {
		delete(m.runtimeDriveGateSettlements, key)
	}
	m.driveMu.Unlock()
}

func (m *Biz) reconcilePendingRuntimeDriveGateSettlements() {
	if m == nil {
		return
	}
	m.driveMu.Lock()
	if m.runtimeDriveGateSettlementRunning || m.runtimeLeaseTimerClosing {
		m.driveMu.Unlock()
		return
	}
	m.runtimeDriveGateSettlementRunning = true
	registrations := make(map[string]runtimeDriveGateSettlementRegistration, len(m.runtimeDriveGateSettlements))
	for key, registration := range m.runtimeDriveGateSettlements {
		registrations[key] = registration
	}
	m.driveMu.Unlock()
	defer func() {
		m.driveMu.Lock()
		m.runtimeDriveGateSettlementRunning = false
		m.driveMu.Unlock()
	}()

	for key, registration := range registrations {
		m.driveMu.Lock()
		current, pending := m.runtimeDriveGateSettlements[key]
		gate, ownsGate := m.drivingRuns[key]
		active := pending && current.Epoch == registration.Epoch && current.Token == registration.Token &&
			current.GateToken == registration.GateToken && ownsGate && gate.Epoch == registration.Epoch && gate.Token == registration.GateToken &&
			registration.Epoch == m.runtimeLeaseTimerEpoch && !m.runtimeLeaseTimerClosing
		m.driveMu.Unlock()
		if !active {
			m.clearRuntimeDriveGateSettlement(key, registration.Epoch, registration.Token)
			continue
		}
		if registration.Request.AwaitGateOwnerExit {
			continue
		}
		m.lifecycleMu.RLock()
		if m.runtimeController != nil {
			m.settleRuntimeDriveGateOrRetain(m.runtimeLifecycleContext(), registration.Request)
		}
		m.lifecycleMu.RUnlock()
	}
}

func (m *Biz) beginRuntimeDrive(key string) bool {
	_, accepted := m.beginRuntimeDriveWithToken(key)
	return accepted
}

func (m *Biz) beginRuntimeDriveWithToken(key string) (uint64, bool) {
	if m == nil || key == "" {
		return 0, false
	}
	m.runtimeMutationFence.RLock()
	defer m.runtimeMutationFence.RUnlock()
	m.driveMu.Lock()
	defer m.driveMu.Unlock()
	if m.runtimeLeaseTimerClosing {
		return 0, false
	}
	if workspaceID := runtimeDriveWorkspaceID(key); workspaceID == "" || runWorkspaceRetirementFenceIsRetired(m.retiredWorkspaces[workspaceID]) || m.quiescingWorkspaces[workspaceID].WorkspaceID != "" {
		return 0, false
	}
	if m.runtimeLeaseTimerEpoch == 0 {
		m.runtimeLeaseTimerEpoch = 1
	}
	if m.drivingRuns == nil {
		m.drivingRuns = map[string]runtimeDriveGateRegistration{}
	}
	if _, ok := m.drivingRuns[key]; ok {
		return 0, false
	}
	m.runtimeDriveGateToken++
	if m.runtimeDriveGateToken == 0 {
		m.runtimeDriveGateToken++
	}
	token := m.runtimeDriveGateToken
	m.drivingRuns[key] = runtimeDriveGateRegistration{Epoch: m.runtimeLeaseTimerEpoch, Token: token}
	return token, true
}

func (m *Biz) endRuntimeDriveExact(key string, epoch uint64, gateToken uint64) {
	if m == nil || key == "" || epoch == 0 || gateToken == 0 {
		return
	}
	m.driveMu.Lock()
	if current, ok := m.drivingRuns[key]; ok && current.Epoch == epoch && current.Token == gateToken {
		delete(m.drivingRuns, key)
	}
	m.driveMu.Unlock()
}
