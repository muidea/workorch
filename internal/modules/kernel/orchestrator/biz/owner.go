package orchestrator

// Owner lifecycle and Runtime authority implementation.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/magicCommon/task"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	modulecommon "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/common"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const ModuleID = modulecommon.ModuleID

type Dependencies struct {
	Evidence          repository.OrchestratorEvidenceOwnerRepositories
	CommandHub        magicevent.Hub
	BackgroundRoutine task.BackgroundRoutine
}

type Biz struct {
	basebiz.Base
	runtimeController  *runtime.RuntimeController
	evidence           RuntimeEvidenceRepositories
	evidenceRecords    repository.EvidenceRecordRepository
	workspaceDeletions repository.OrchestratorWorkspaceDeletionRepository
	workspacePurger    repository.OrchestratorWorkspaceEvidencePurger
	subscriptions      []ownerSubscription
	ownerLifecycle     basebiz.Lifecycle
	shutdownMu         sync.Mutex
	releasing          bool
	released           bool
	// startupRecoveryActions are owner-local lifecycle handoff data only. They
	// are rebuilt from the persisted Run inventory on every process start and
	// are released solely by the Run owner's commands-ready fact; they are not
	// a second persisted Runtime state machine.
	startupRecoveryMu       sync.Mutex
	runRuntimeCommandsReady bool
	startupRecoveryActions  []runtimeStartupRecoveryAction
	// lifecycleStopMu serializes framework Start/Stop without becoming a Runtime
	// state-machine lock. lifecycleMu protects Runtime owner dependencies while
	// an ingress handler or background drive is using them. Stop takes the write
	// lock before clearing pointers; every drive holds the read lock through
	// authority and projection work.
	lifecycleStopMu sync.Mutex
	lifecycleMu     sync.RWMutex
	// runtimeMutationFence linearizes the durable Workspace quiescing gate and
	// final quiescence token with every owner-private Runtime aggregate CAS.
	runtimeMutationFence sync.RWMutex
	driveMu              sync.Mutex
	// drivingRuns records the lifecycle epoch which owns each process-local
	// gate. Epoch fencing prevents a retiring timer from an earlier Start/Stop
	// lifecycle from deleting a newly started gate for the same run.
	drivingRuns           map[string]runtimeDriveGateRegistration
	runtimeDriveGateToken uint64
	// retiredWorkspaces is a process-local gate derived exclusively from the
	// Run owner's durable retirement head. It is rebuilt before startup
	// recovery and never becomes a second persisted deletion authority.
	retiredWorkspaces   map[common.WorkspaceID]runevents.RunWorkspaceRetirementFence
	quiescingWorkspaces map[common.WorkspaceID]runtimecontract.WorkspaceRuntimeQuiescenceIntent
	// persistedLeaseMounts is a process-local generation latch used only when
	// an SM-4 lifecycle delivery lease is persisted while another worker owns
	// the run-scoped drive gate. The persisted RuntimeDriveLease remains the
	// sole retry authority; the current gate owner consumes this hint on exit
	// and mounts that exact lease onto BackgroundRoutine without a second drive.
	persistedLeaseMounts map[string]runtimecontract.RuntimeDriveLease
	// retryLeaseTimers is an in-process dedupe for an already persisted SM-4
	// lease. It is not retry authority and is discarded during process restart.
	retryLeaseTimers map[string]runtimeLeaseTimerRegistration
	// failureFactPendingStreaks bounds consecutive identical failure-fact-pending
	// leases per run within this process so unrecoverable invariant defects
	// cannot spin indefinitely on a 1s persisted_pending loop.
	failureFactPendingStreaks map[string]runtimeFailureFactPendingStreak
	// runtimeDriveGateSettlements is a lifecycle-owned wakeup dedupe for an
	// owner exit whose durable DriveLease could not yet be authoritatively
	// loaded, transitioned, or mounted. The entry is never Runtime authority:
	// every wakeup fresh-loads the Run aggregate and may mutate it only through
	// the existing Orchestrator-private lease events. Epoch/token fencing keeps
	// an old callback from clearing a newer timer or gate.
	runtimeDriveGateSettlements       map[string]runtimeDriveGateSettlementRegistration
	runtimeDriveGateSettlementToken   uint64
	runtimeDriveGateSettlementRunning bool
	runtimeDriveGateSettlementWake    runtimeDriveGateSettlementWakeRegistration
	runtimeLeaseTimerCtx              context.Context
	runtimeLeaseTimerCancel           context.CancelFunc
	lifecycleCtx                      context.Context
	lifecycleCancel                   context.CancelFunc
	runtimeLeaseTimerEpoch            uint64
	runtimeLeaseTimerClosing          bool
	started                           bool
	nowFn                             func() time.Time
}

func New() *Biz { return &Biz{} }

func (m *Biz) ID() string { return ModuleID }

func (m *Biz) Configure(deps Dependencies) error {
	if deps.Evidence.Validate() != nil || deps.CommandHub == nil || deps.BackgroundRoutine == nil {
		return common.ErrInvalidArgument
	}
	m.Base = basebiz.New(ModuleID, deps.CommandHub, deps.BackgroundRoutine)
	m.evidence = RuntimeEvidenceRepositories{
		ToolCalls:             deps.Evidence.ToolCalls(),
		Patches:               deps.Evidence.Patches(),
		ValidationResults:     deps.Evidence.ValidationResults(),
		EvidenceRecords:       deps.Evidence.EvidenceRecords(),
		CoverageWorkItems:     deps.Evidence.CoverageWorkItems(),
		ArtifactContinuations: deps.Evidence.ArtifactContinuations(),
	}
	controller, err := runtime.NewRuntimeController(runtimeStateRepository{hub: m.EventHub()})
	if err != nil {
		return err
	}
	m.runtimeController = controller
	m.evidenceRecords = deps.Evidence.EvidenceRecords()
	m.workspaceDeletions = deps.Evidence.WorkspaceDeletions()
	m.workspacePurger = deps.Evidence.WorkspacePurger()
	return nil
}

func (m *Biz) Start() error {
	return m.StartContext(context.Background())
}

// StartContext binds all owner-local background drive and timer work to the
// framework lifecycle. Setup has already supplied the shared scheduler; a
// missing scheduler or a cancelled framework context is a startup failure.
func (m *Biz) StartContext(ctx context.Context) error {
	if m == nil || ctx == nil || m.runtimeController == nil || m.EventHub() == nil || m.BackgroundRoutine() == nil {
		return common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.lockLifecycleTransition(ctx); err != nil {
		return err
	}
	defer m.lifecycleStopMu.Unlock()
	leave, err := m.enterOwner(false)
	if err != nil {
		return err
	}
	defer leave()
	if m.started {
		return nil
	}
	m.shutdownMu.Lock()
	if m.runtimeLeaseTimerClosing {
		m.shutdownMu.Unlock()
		return basebiz.ErrLifecycleClosing
	}
	err = m.openRuntimeLifecycle(ctx)
	m.shutdownMu.Unlock()
	if err != nil {
		return err
	}
	startupSucceeded := false
	defer func() {
		if !startupSucceeded {
			m.BeginShutdown(context.Background())
		}
	}()
	lifecycleCtx := m.runtimeLifecycleContext()
	// Initialize the SM-4 exit-settlement wake lifecycle before any startup
	// recovery action can acquire a run gate. A one-shot owner timer exists only
	// while a settlement is pending and submits a short BackgroundRoutine task;
	// rejection re-arms the exact epoch/token without occupying a worker.
	if err := m.startRuntimeDriveGateSettlementPump(lifecycleCtx); err != nil {
		return fmt.Errorf("Runtime drive gate settlement pump: %w", err)
	}
	m.driveMu.Lock()
	m.retiredWorkspaces = make(map[common.WorkspaceID]runevents.RunWorkspaceRetirementFence)
	m.quiescingWorkspaces = make(map[common.WorkspaceID]runtimecontract.WorkspaceRuntimeQuiescenceIntent)
	m.driveMu.Unlock()
	// Durable Orchestrator gates are restored before either Run retirement
	// inventory or ordinary SM-4 recovery is classified. A fresh process must
	// never briefly reopen a workspace that was already quiesced.
	if err := m.recoverWorkspaceRuntimeQuiescenceGates(lifecycleCtx); err != nil {
		return fmt.Errorf("Runtime startup Workspace quiescence inventory: %w", err)
	}
	if err := m.recoverWorkspaceRetirementGates(lifecycleCtx); err != nil {
		return fmt.Errorf("Runtime startup retirement inventory: %w", err)
	}
	if err := m.subscribeRuntimeIngress(); err != nil {
		return err
	}
	// GMM-R1 / SM-4: recovery inventory must be acquired synchronously. A missing
	// Run owner subscriber is a startup failure, not a warning that loses recovery.
	if err := m.recoverRuntimeStartup(lifecycleCtx); err != nil {
		return err
	}
	if err := lifecycleCtx.Err(); err != nil {
		return err
	}
	workorchdeps.RegisterOrchestratorReadView(m.EventHub(), m.ReadView())
	m.started = true
	startupSucceeded = true
	return nil
}

func (m *Biz) subscribeRuntimeIngress() error {
	if m == nil {
		return common.ErrInvalidArgument
	}
	if len(m.subscriptions) != 0 {
		return common.ErrConflict
	}
	topics := []string{
		// RUNTIME-SMO: Run lifecycle topics are owned by blocks/run. The
		orchestratorevents.TopicOrchestratorCommandBeginWorkspaceRuntimeQuiescence,
		orchestratorevents.TopicOrchestratorCommandConfirmWorkspaceRuntimeQuiescence,
		orchestratorevents.TopicOrchestratorCommandSealWorkspaceDeletion,
		orchestratorevents.TopicOrchestratorCommandPurgeWorkspaceEvidence,
	}
	for _, topic := range topics {
		switch topic {
		case orchestratorevents.TopicOrchestratorCommandBeginWorkspaceRuntimeQuiescence,
			orchestratorevents.TopicOrchestratorCommandConfirmWorkspaceRuntimeQuiescence:
			if err := m.subscribeOwner(topic, m.handleWorkspaceRuntimeQuiescence, false); err != nil {
				return err
			}
		case orchestratorevents.TopicOrchestratorCommandSealWorkspaceDeletion,
			orchestratorevents.TopicOrchestratorCommandPurgeWorkspaceEvidence:
			if err := m.subscribeOwner(topic, m.handleWorkspaceDeletion, false); err != nil {
				return err
			}
		}
	}
	if err := m.subscribeOwner(orchestratorevents.TopicOrchestratorDriveRuntime, m.handleRuntimeDrive, false); err != nil {
		return err
	}
	if err := m.subscribeOwner(orchestratorevents.TopicOrchestratorQueryRuntimeOperationReceipt, m.handleRuntimeOperationReceipt, false); err != nil {
		return err
	}
	if err := m.subscribeOwner(orchestratorevents.TopicOrchestratorCommitRuntimeOperationReceipt, m.handleRuntimeOperationReceipt, false); err != nil {
		return err
	}
	if err := m.subscribeOwner(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket, m.handleRuntimeGovernanceTicketResolution, false); err != nil {
		return err
	}
	if err := m.subscribeOwner(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceApproval, m.handleRuntimeGovernanceApprovalResolution, false); err != nil {
		return err
	}
	if err := m.subscribeOwner(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, m.handleRuntimeTerminationRequest, false); err != nil {
		return err
	}
	if err := m.subscribeOwner(orchestratorevents.TopicOrchestratorCommandRecordDecisionEvidence, m.handleDecisionEvidenceCommand, false); err != nil {
		return err
	}
	if err := m.subscribeOwner(orchestratorevents.TopicOrchestratorCommandRecordApprovalEvidence, m.handleApprovalEvidenceCommand, false); err != nil {
		return err
	}
	if err := m.subscribeOwner(runevents.TopicRunStateChanged, m.handleRunStateChanged, true); err != nil {
		return err
	}
	if err := m.subscribeOwner(runevents.TopicRunContinuationRequested, m.handleRunContinuationRequested, true); err != nil {
		return err
	}
	if err := m.subscribeOwner(runevents.TopicRunRuntimeCommandsReady, m.handleRunRuntimeCommandsReady, true); err != nil {
		return err
	}
	return nil
}
func (m *Biz) handleRuntimeTerminationRequest(ev magicevent.Event, result magicevent.Result) {
	cmd, ok := ev.Data().(orchestratorevents.RequestRuntimeTerminationCommand)
	// A termination request is only the persisted supersede fact emitted by
	// the Run owner.  No application/UI/governance caller may turn a command
	// into an SM-4 transition directly.
	if !ok || ev.Source() != "blocks/run" || m == nil || cmd.Validate() != nil || cmd.RequestedBy != "blocks/run" {
		setOrchestratorAck(result, common.ErrInvalidArgument)
		return
	}
	m.lifecycleMu.RLock()
	defer m.lifecycleMu.RUnlock()
	if m.runtimeController == nil {
		setOrchestratorAck(result, common.ErrInvalidArgument)
		return
	}
	var (
		observedRun        *runmodel.Run
		loadedAggregate    runtime.RuntimeAggregate
		hasLoadedAggregate bool
	)
	if cmd.Kind.Normalized() == runtimecontract.RuntimeTerminationSuperseded {
		var handled bool
		handled, observedRun, loadedAggregate, hasLoadedAggregate = m.handleRestartTerminalPredecessor(ev.Context(), cmd, result)
		if handled {
			return
		}
	}
	key := runtimeDriveKey(cmd.WorkspaceID, cmd.RunID)
	gateToken, acquiredGate := m.beginRuntimeDriveWithToken(key)
	gate, ownsGate := m.currentRuntimeDriveGate(key)
	if !ownsGate || gate.Token == 0 || (acquiredGate && gate.Token != gateToken) {
		setOrchestratorAck(result, fmt.Errorf("%w: Runtime termination drive gate is unavailable", common.ErrConflict))
		return
	}
	settlementCtx := m.orchestratorBackgroundContext(ev.Context(), cmd.WorkspaceID)
	effectiveCmd := cmd
	if hasLoadedAggregate {
		effectiveCmd.Reason = resolveEffectiveRuntimeTerminationReason(cmd, observedRun, loadedAggregate)
	}
	terminated, err := m.submitRuntimeInternalEvent(ev.Context(), runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventTerminationRequested, Scope: runtime.RuntimeInternalEventScope{WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID}, Delivery: &runtime.RuntimeInternalDeliveryPayload{TerminationKind: effectiveCmd.Kind, RequestedBy: effectiveCmd.RequestedBy, Reason: effectiveCmd.Reason},
	})
	if err != nil {
		// The termination CAS may have committed while its response was lost.
		// Continue only from a fresh aggregate carrying this exact Run-owned
		// intent; a different or absent record proves that this command did not
		// obtain termination authority.
		fresh, loadErr := m.runtimeController.Load(settlementCtx, cmd.WorkspaceID, cmd.RunID)
		if loadErr != nil {
			// The owner CAS outcome is unknown. Keep the exact gate and let the
			// lifecycle-fenced settlement wake fresh-load it again; releasing here
			// could orphan either the newly persisted terminal or the still-active
			// pre-termination aggregate.
			m.retainOrAcquireRuntimeDriveGateSettlement(runtimeDriveGateSettlementRequest{
				WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, DriveKey: key,
				GateEpoch: gate.Epoch, GateToken: gate.Token, Source: "administrative_termination_commit_unknown",
				ReleaseWhenNoLease: false, AwaitGateOwnerExit: !acquiredGate,
			})
			setOrchestratorAck(result, err)
			return
		}
		effectiveFreshCmd := cmd
		effectiveFreshCmd.Reason = resolveEffectiveRuntimeTerminationReason(cmd, observedRun, fresh)
		if !runtimeTerminationCommandMatchesAggregate(effectiveFreshCmd, fresh) {
			if acquiredGate {
				m.settleRuntimeDriveGateAtOwnerExit(settlementCtx, runtimeDriveGateSettlementRequest{
					WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, DriveKey: key,
					GateEpoch: gate.Epoch, GateToken: gate.Token, Source: "administrative_termination_not_committed",
					ReleaseWhenNoLease: true,
				})
			}
			setOrchestratorAck(result, err)
			return
		}
		terminated.Aggregate = fresh
	}
	aggregate := terminated.Aggregate
	request, err := terminalDeliveryRequest(aggregate)
	if err != nil {
		m.retainOrAcquireRuntimeDriveGateSettlement(runtimeDriveGateSettlementRequest{
			WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, DriveKey: key,
			GateEpoch: gate.Epoch, GateToken: gate.Token, Source: "administrative_termination_delivery_contract_unknown",
			ReleaseWhenNoLease: false, AwaitGateOwnerExit: !acquiredGate,
		})
		setOrchestratorAck(result, err)
		return
	}
	if !acquiredGate {
		// An already-running drive owns the only execution lane. The termination
		// CAS is durable and supersedes its stale work; register only an exact
		// lifecycle wakeup so that worker (or the pump after it exits) performs
		// terminal delivery. Never deliver concurrently beside that gate.
		retained := m.retainRuntimeDriveGateSettlement(runtimeDriveGateSettlementRequest{
			WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, DriveKey: key,
			GateEpoch: gate.Epoch, GateToken: gate.Token, Source: "administrative_termination_handoff", ReleaseWhenNoLease: false,
			AwaitGateOwnerExit: true,
		})
		if !retained {
			// The old owner can leave between the termination CAS and local handoff.
			// Reacquire the now-free gate and perform first delivery here; if another
			// owner won that race, attach the dormant handoff to its exact token.
			gateToken, acquiredGate = m.beginRuntimeDriveWithToken(key)
			gate, ownsGate = m.currentRuntimeDriveGate(key)
			if !ownsGate || gate.Token == 0 || (acquiredGate && gate.Token != gateToken) {
				setOrchestratorAck(result, fmt.Errorf("%w: Runtime termination drive gate is unavailable", common.ErrConflict))
				return
			}
			if !acquiredGate {
				retained = m.retainRuntimeDriveGateSettlement(runtimeDriveGateSettlementRequest{
					WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, DriveKey: key,
					GateEpoch: gate.Epoch, GateToken: gate.Token, Source: "administrative_termination_handoff_reacquired", ReleaseWhenNoLease: false,
					AwaitGateOwnerExit: true,
				})
			}
		}
		if acquiredGate {
			// This handler is now the exact gate owner and falls through to the same
			// first-delivery/failure settlement as an initially free run.
		} else if retained {
			current, loadErr := m.runtimeController.Load(settlementCtx, cmd.WorkspaceID, cmd.RunID)
			if loadErr == nil && runtimeTerminalDeliveryFullyAcknowledged(current) {
				m.setRuntimeTerminationResult(result, request.TerminalDeliveryID, current)
				return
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
			return
		} else {
			setOrchestratorAck(result, fmt.Errorf("%w: Runtime termination drive gate handoff failed", common.ErrConflict))
			return
		}
	}
	completed, err := m.deliverRuntimeTerminalWithAggregate(ev.Context(), aggregate)
	if err != nil {
		failedGeneration := uint64(0)
		if retired := aggregate.Facts.Recovery.Normalized().RetiredTerminalDeliveryLease; retired.Validate() == nil &&
			retired.State == runtimecontract.RuntimeDriveLeaseRunning {
			failedGeneration = retired.RecoveryGeneration
		}
		driveRequest := scheduledRuntimeDriveRequest{
			workspaceID: cmd.WorkspaceID, runID: cmd.RunID, source: "administrative_termination_delivery",
			driveKey: key, leaseGeneration: failedGeneration, gateEpoch: gate.Epoch, gateToken: gate.Token,
		}
		retry := m.handleRuntimeTerminalDeliveryRetry(ev.Context(), driveRequest, runtimeTerminalDeliveryFailure(err))
		m.finishScheduledRuntimeDrive(settlementCtx, driveRequest, &retry)
		current, loadErr := m.runtimeController.Load(settlementCtx, cmd.WorkspaceID, cmd.RunID)
		if loadErr == nil && runtimeTerminalDeliveryFullyAcknowledged(current) {
			m.setRuntimeTerminationResult(result, request.TerminalDeliveryID, current)
			return
		}
		setOrchestratorAck(result, err)
		return
	}
	m.settleRuntimeDriveGateAtOwnerExit(settlementCtx, runtimeDriveGateSettlementRequest{
		WorkspaceID: cmd.WorkspaceID, RunID: cmd.RunID, DriveKey: key,
		GateEpoch: gate.Epoch, GateToken: gate.Token, Source: "administrative_termination_complete", ReleaseWhenNoLease: true,
	})
	m.setRuntimeTerminationResult(result, request.TerminalDeliveryID, completed)
}

func runtimeTerminationCommandMatchesAggregate(cmd orchestratorevents.RequestRuntimeTerminationCommand, aggregate runtime.RuntimeAggregate) bool {
	if aggregate.Termination == nil || aggregate.Facts.WorkspaceID != cmd.WorkspaceID || aggregate.Facts.RunID != cmd.RunID {
		return false
	}
	termination := aggregate.Termination.Normalized()
	return termination.Validate() == nil && termination.Kind == cmd.Kind.Normalized() &&
		termination.RequestedBy == strings.TrimSpace(cmd.RequestedBy) && termination.Reason == strings.TrimSpace(cmd.Reason)
}

func (m *Biz) setRuntimeTerminationResult(result magicevent.Result, terminalDeliveryID string, aggregate runtime.RuntimeAggregate) {
	if result == nil {
		return
	}
	result.Set(orchestratorevents.RequestRuntimeTerminationResult{
		TerminalDeliveryID: terminalDeliveryID,
		WorkspaceReleased:  runtimeTerminalDeliveryFullyAcknowledged(aggregate),
		StateRevision:      aggregate.StateRevision,
	}, nil)
}

func (m *Biz) workspaceRuntimeDriveAdmissionClosed(workspaceID common.WorkspaceID) bool {
	if m == nil || workspaceID == "" {
		return false
	}
	m.driveMu.Lock()
	defer m.driveMu.Unlock()
	return runWorkspaceRetirementFenceIsRetired(m.retiredWorkspaces[workspaceID]) || m.quiescingWorkspaces[workspaceID].WorkspaceID != ""
}

func (m *Biz) openRuntimeLifecycle(ctx context.Context) error {
	if m == nil || ctx == nil {
		return common.ErrInvalidArgument
	}
	m.driveMu.Lock()
	defer m.driveMu.Unlock()
	if m.lifecycleCtx != nil || m.lifecycleCancel != nil {
		return fmt.Errorf("%w: orchestrator lifecycle is already open", common.ErrConflict)
	}
	if m.runtimeLeaseTimerEpoch == 0 {
		m.runtimeLeaseTimerEpoch = 1
	}
	m.runtimeLeaseTimerClosing = false
	m.lifecycleCtx, m.lifecycleCancel = context.WithCancel(ctx)
	m.runtimeLeaseTimerCtx, m.runtimeLeaseTimerCancel = context.WithCancel(m.lifecycleCtx)
	return nil
}

func (m *Biz) runtimeLifecycleContext() context.Context {
	if m == nil {
		return context.Background()
	}
	m.driveMu.Lock()
	ctx := m.lifecycleCtx
	m.driveMu.Unlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (m *Biz) rollbackRuntimeStart() {
	m.BeginShutdown(context.Background())
}

func (m *Biz) unsubscribeRuntimeIngress(ctx context.Context) error {
	for len(m.subscriptions) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		last := len(m.subscriptions) - 1
		entry := m.subscriptions[last]
		var err error
		if entry.matched {
			err = m.UnsubscribeMatchedFuncChecked(ModuleID+"/run-drive", entry.topic)
		} else {
			err = m.UnsubscribeFuncChecked(entry.topic)
		}
		if err != nil {
			return err
		}
		m.subscriptions = m.subscriptions[:last]
	}
	return nil
}

func (m *Biz) lockLifecycleForStop(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		return common.ErrInvalidArgument
	}
	if m.lifecycleMu.TryLock() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if m.lifecycleMu.TryLock() {
				return nil
			}
		}
	}
}

func (m *Biz) lockLifecycleTransition(ctx context.Context) error {
	if m == nil || ctx == nil {
		return common.ErrInvalidArgument
	}
	if m.lifecycleStopMu.TryLock() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if m.lifecycleStopMu.TryLock() {
				return nil
			}
		}
	}
}

func (m *Biz) Stop(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		return common.ErrInvalidArgument
	}
	if err := m.lockLifecycleTransition(ctx); err != nil {
		return err
	}
	defer m.lifecycleStopMu.Unlock()
	m.BeginShutdown(ctx)
	if err := m.Quiesce(ctx); err != nil {
		return err
	}
	m.shutdownMu.Lock()
	if m.releasing {
		m.shutdownMu.Unlock()
		return common.ErrConflict
	}
	m.releasing = true
	m.shutdownMu.Unlock()
	defer func() { m.shutdownMu.Lock(); m.releasing = false; m.shutdownMu.Unlock() }()
	if err := m.Quiesce(ctx); err != nil {
		return err
	}
	if err := m.lockLifecycleForStop(ctx); err != nil {
		return err
	}
	defer m.lifecycleMu.Unlock()
	workorchdeps.UnregisterOrchestratorReadView(m.EventHub())
	if err := m.unsubscribeRuntimeIngress(ctx); err != nil {
		return err
	}
	m.started = false
	m.runtimeController = nil
	m.evidence = RuntimeEvidenceRepositories{}
	m.evidenceRecords = nil
	m.workspaceDeletions = nil
	m.workspacePurger = nil
	m.runtimeMutationFence.Lock()
	m.driveMu.Lock()
	// Cancel again under the lifecycle write fence. A pre-existing reader may
	// have captured the prior context before the first cancel point, but the
	// closing+epoch gate has forbidden it from publishing any new context or
	// background timer since that point.
	if m.runtimeLeaseTimerCancel != nil {
		m.runtimeLeaseTimerCancel()
	}
	m.drivingRuns = nil
	m.persistedLeaseMounts = nil
	m.retryLeaseTimers = nil
	m.runtimeDriveGateSettlements = nil
	m.runtimeDriveGateSettlementRunning = false
	m.runtimeDriveGateSettlementWake = runtimeDriveGateSettlementWakeRegistration{}
	m.retiredWorkspaces = nil
	m.quiescingWorkspaces = nil
	m.runtimeLeaseTimerCtx = nil
	m.runtimeLeaseTimerCancel = nil
	m.lifecycleCtx = nil
	m.lifecycleCancel = nil
	m.driveMu.Unlock()
	m.runtimeMutationFence.Unlock()
	m.startupRecoveryMu.Lock()
	m.runRuntimeCommandsReady = false
	m.startupRecoveryActions = nil
	m.startupRecoveryMu.Unlock()
	m.shutdownMu.Lock()
	m.released = true
	m.shutdownMu.Unlock()
	return nil
}

// handleRunStateChanged schedules SM-4 only after the Run owner has committed
// an active SM-1 state. It does not reconstruct authority or mutate any
// external owner state.
func (m *Biz) handleRunStateChanged(ev magicevent.Event, _ magicevent.Result) {
	data, ok := ev.Data().(runevents.RunStateChangedData)
	if !ok || m == nil || ev.Source() != runevents.CommandDestination || data.Validate() != nil || data.State != common.RunStateActive {
		return
	}
	// A notification may already be queued when Stop removes the matched
	// observer. Fence validation, admission, and task submission as one in-flight
	// lifecycle operation so teardown cannot clear dependencies in between.
	m.lifecycleMu.RLock()
	defer m.lifecycleMu.RUnlock()
	if m.runtimeController == nil {
		return
	}
	// The Run fact is already committed. Its request may have ended before
	// this asynchronous callback runs; admission belongs to our lifecycle,
	// just like the scheduled worker. Stop and retirement fences still apply.
	ctx := m.orchestratorBackgroundContext(ev.Context(), data.WorkspaceID)
	var scheduleErr error
	if requestID := strings.TrimSpace(data.ReconciliationRequestID); requestID != "" {
		scheduleErr = m.scheduleRuntimeDriveWithReconciliation(ctx, data.WorkspaceID, data.RunID, "run_state_active_resume", requestID, 0)
	} else {
		scheduleErr = m.scheduleRuntimeDrive(ctx, data.WorkspaceID, data.RunID, "run_state_active")
	}
	if err := scheduleErr; err != nil && !errors.Is(err, context.Canceled) && !runtimeDriveScheduleSettlementWasRetained(err) {
		slog.Warn("workorch Runtime drive scheduling rejected", "source", "run_state_active", "workspaceID", data.WorkspaceID, "runID", data.RunID, "err", err)
	}
}

func (m *Biz) handleRunContinuationRequested(ev magicevent.Event, _ magicevent.Result) {
	data, ok := ev.Data().(runevents.RunContinuationRequestedData)
	if !ok || m == nil || ev.Source() != runevents.CommandDestination || data.Validate() != nil {
		return
	}
	m.lifecycleMu.RLock()
	defer m.lifecycleMu.RUnlock()
	if m.runtimeController == nil {
		return
	}
	data = data.Normalized()
	ctx := m.orchestratorBackgroundContext(ev.Context(), data.WorkspaceID)
	if err := m.scheduleRuntimeDriveWithReconciliation(ctx, data.WorkspaceID, data.RunID, "run_continuation_requested", data.RequestID, 0); err != nil && !errors.Is(err, context.Canceled) && !runtimeDriveScheduleSettlementWasRetained(err) {
		slog.Warn("workorch Runtime continuation drive scheduling rejected", "workspaceID", data.WorkspaceID, "runID", data.RunID, "err", err)
	}
}

func setOrchestratorAck(result magicevent.Result, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(nil, nil)
}

func (m *Biz) runtimeLifecycleSchedulingError() error {
	if m == nil {
		return common.ErrInvalidArgument
	}
	m.driveMu.Lock()
	closing := m.runtimeLeaseTimerClosing
	ctx := m.lifecycleCtx
	m.driveMu.Unlock()
	if closing {
		return context.Canceled
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

func (m *Biz) orchestratorBackgroundContext(ctx context.Context, workspaceID common.WorkspaceID) context.Context {
	bgCtx := context.Background()
	if m != nil {
		m.driveMu.Lock()
		if m.lifecycleCtx != nil {
			bgCtx = m.lifecycleCtx
		}
		m.driveMu.Unlock()
	}
	if workspaceID != "" {
		bgCtx, _ = common.BindRuntimeWorkspaceContext(bgCtx, workspaceID)
	} else if workspaceID := common.RuntimeWorkspaceIDFromContext(ctx); workspaceID != "" {
		bgCtx, _ = common.BindRuntimeWorkspaceContext(bgCtx, workspaceID)
	}

	return bgCtx
}

func runtimeRunIsTerminal(state common.RunState) bool {
	switch state {
	case common.RunStateCompleted, common.RunStateFailed, common.RunStateCancelled, common.RunStateSuperseded:
		return true
	default:
		return false
	}
}
