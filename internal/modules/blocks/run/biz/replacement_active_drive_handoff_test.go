package run

import (
	"context"
	"errors"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestReplacementTerminationDeferredToActiveDrivePreservesAttemptBudgetAndAdvancesOnThirdAck(t *testing.T) {
	ctx := context.Background()
	workspaceID := common.WorkspaceID("ws-replacement-deferred")
	runs := memory.NewRunRepository()
	predecessor := seedRunReplacementCrashPredecessor(t, runs, workspaceID)

	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	background := magictask.NewBackgroundRoutine(8)
	t.Cleanup(func() { background.Shutdown(ctx) })

	observer := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
	var terminationCalls uint64
	if err := observer.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, func(ev magicevent.Event, result magicevent.Result) {
		terminationCalls++
		command, ok := ev.Data().(orchestratorevents.RequestRuntimeTerminationCommand)
		if !ok {
			t.Errorf("unexpected command type %T", ev.Data())
			result.Set(nil, nil)
			return
		}
		result.Set(orchestratorevents.RequestRuntimeTerminationResult{
			TerminalDeliveryID:            runReplacementTerminalDeliveryID(),
			WorkspaceReleased:             false,
			DeliveryDeferredToActiveDrive: true,
			StateRevision:                 predecessor.RuntimeState.StateRevision + terminationCalls,
		}, nil)
		_ = command
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { observer.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })

	owner := New()
	if err := owner.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); err != nil {
		t.Fatal(err)
	}

	command := runReplacementCrashCommand(t, workspaceID)
	if _, err := owner.restartWorkspaceExecutionIntent(common.ContextWithRuntimeWorkspaceID(ctx, workspaceID), command); err != nil {
		t.Fatalf("seal replacement intent: %v", err)
	}

	// Simulate 10 consecutive active-drive deferrals (> MaxAttempts=8) without
	// consuming Attempt or exhausting the recovery lease.
	for poll := 1; poll <= 10; poll++ {
		stored, err := runs.GetByWorkspaceID(ctx, workspaceID, predecessor.ID)
		if err != nil || stored.ReplacementIntent == nil {
			t.Fatalf("load predecessor poll %d: err=%v", poll, err)
		}
		gen := stored.ReplacementIntent.Recovery.Generation
		dueAt := time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
		// Advance DueAt directly through the repository test harness so claim
		// exercises the real deferral loop without waiting 5s wall time.
		stored.ReplacementIntent.Recovery.DueAt = dueAt
		if casErr := runs.CompareAndSwap(ctx, stored, stored.Revision); casErr != nil {
			t.Fatalf("force DueAt poll %d: %v", poll, casErr)
		}
		if err := owner.driveReplacementRecoveryGeneration(workspaceID, predecessor.ID, gen); err != nil {
			t.Fatalf("drive deferred poll %d: %v", poll, err)
		}
		afterPoll, err := runs.GetByWorkspaceID(ctx, workspaceID, predecessor.ID)
		if err != nil || afterPoll.ReplacementIntent == nil {
			t.Fatalf("reload after poll %d: %v", poll, err)
		}
		lease := afterPoll.ReplacementIntent.Recovery
		if lease.Attempt != 0 || lease.State != runmodel.ReplacementRecoveryScheduled ||
			lease.Stage != runmodel.ReplacementRecoveryAdministrativeTermination || lease.LastError != "" {
			t.Fatalf("poll %d mutated attempt/exhausted: %+v", poll, lease)
		}
	}

	// Re-configure with a live BackgroundRoutine before 3rd-ACK arrives so
	// reduceTerminalDelivery + applyLifecycleLocked immediately wakes successor materialization.
	ownerWithBG := New()
	if err := ownerWithBG.Configure(runBizTestDependencies(runs, nil, nil, hub, background)); err != nil {
		t.Fatal(err)
	}
	if err := ownerWithBG.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ownerWithBG.Stop(ctx) })

	identity := runtimecontract.RuntimeTerminalDeliveryIdentity{
		WorkspaceID:         workspaceID,
		RunID:               predecessor.ID,
		TerminalDeliveryID:  runReplacementTerminalDeliveryID(),
		AuthoritySnapshotID: "authority-run-replacement-deferred",
		DefinitionRevision:  predecessor.DefinitionRevision,
		EvidenceRevision:    "evidence-run-replacement-process-kill",
		DispatchID:          "dispatch-run-replacement-deferred",
		Outcome: runtimecontract.TerminalOutcome{
			Kind:    runtimecontract.TerminalOutcomeKindSuperseded,
			Code:    "superseded",
			Summary: "workspace execution restart",
		},
	}
	terminalFact := runevents.RuntimeTerminalDeliveryFact{
		RuntimeTerminalDeliveryFact: runtimecontract.RuntimeTerminalDeliveryFact{
			RuntimeTerminalDeliveryIdentity: identity,
			SourceOwner:                     runtimeLifecycleFactSource,
			CausationID:                     "replacement-termination/" + runReplacementTerminalDeliveryID(),
		},
		ResultID: common.ResultID(string(workspaceID) + "/" + string(predecessor.ID) + "/result/dod-assessment"),
	}
	lifecycleRes, err := ownerWithBG.executeLifecycleCommand(magicevent.NewEventWithContext(
		runevents.TopicRunFactTerminalDelivery,
		runtimeLifecycleFactSource,
		runevents.CommandDestination,
		magicevent.NewHeader(),
		common.ContextWithRuntimeWorkspaceID(ctx, workspaceID),
		terminalFact,
	))
	if err != nil || lifecycleRes.DeliveryAck == nil || !lifecycleRes.Transitioned {
		t.Fatalf("3rd-ACK terminal delivery failed: res=%+v err=%v", lifecycleRes, err)
	}

	// Verify waitForRunReplacementCompletion materializes and activates successor.
	completedPred, successor := waitForRunReplacementCompletion(t, runs, workspaceID, "deferred_active_drive_3rd_ack")
	if completedPred.ReplacementIntent.SuccessorRunID != successor.ID || successor.State != common.RunStateActive {
		t.Fatalf("unexpected completion state: pred=%+v succ=%+v", completedPred.ReplacementIntent, successor)
	}

	// Late termination_deferred after advancement must be an idempotent Noop.
	lateDefer, err := ownerWithBG.submitReplacementInternalEvent(ctx, runs, replacementInternalEvent{
		Kind: replacementInternalEventTerminationDeferred, WorkspaceID: workspaceID, RunID: predecessor.ID,
		OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		TerminationDeferred: &replacementTerminationDeferredFact{
			RequestID: command.RequestID, Generation: 99, NextDueAt: time.Now().UTC().Format(time.RFC3339Nano),
		},
	})
	if err != nil || !lateDefer.Noop {
		t.Fatalf("late termination_deferred expected Noop, got %+v err=%v", lateDefer, err)
	}

	// Late acknowledgement with same TerminalDeliveryID and higher RuntimeStateRevision must be Noop.
	lateAck, err := ownerWithBG.submitReplacementInternalEvent(ctx, runs, replacementInternalEvent{
		Kind: replacementInternalEventTerminationAcknowledged, WorkspaceID: workspaceID, RunID: predecessor.ID,
		OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		TerminationAcknowledged: &replacementTerminationAcknowledgedFact{
			RequestID: command.RequestID, Generation: 99,
			NextDueAt: time.Now().UTC().Format(time.RFC3339Nano),
			Acknowledgement: orchestratorevents.RequestRuntimeTerminationResult{
				TerminalDeliveryID: identity.TerminalDeliveryID,
				WorkspaceReleased:  true,
				StateRevision:      completedPred.RuntimeState.StateRevision + 1,
			},
		},
	})
	if err != nil || !lateAck.Noop {
		t.Fatalf("late acknowledgeReplacementTermination expected Noop, got %+v err=%v", lateAck, err)
	}
}

func TestReplacementAlreadyTerminalPredecessorWithExhaustedAdministrativeTerminationHealsOnStartupAndReplay(t *testing.T) {
	ctx := context.Background()

	newStrandedSupersededFixture := func(t *testing.T, wsID common.WorkspaceID, stage runmodel.ReplacementRecoveryStage) (*memory.RunRepository, *runmodel.Run, runevents.WorkspaceExecutionIntentCommand) {
		t.Helper()
		runs := memory.NewRunRepository()
		pred := seedRunReplacementCrashPredecessor(t, runs, wsID)
		command := runReplacementCrashCommand(t, wsID)
		bootstrap := command.Bootstrap.Clone()
		intent := runmodel.ReplacementIntent{
			RequestID:           command.RequestID,
			WorkspaceID:         wsID,
			GoalID:              bootstrap.Definition.GoalID,
			DoDID:               bootstrap.Definition.DoDID,
			DefinitionRevision:  bootstrap.Definition.Revision,
			StartupInputHash:    bootstrap.Definition.StartupInputHash,
			Bootstrap:           &bootstrap,
			ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
			Kind:                runtimecontract.RuntimeTerminationSuperseded,
			Reason:              "workspace execution restart/" + command.RequestID,
			State:               runmodel.ReplacementIntentPending,
		}
		intent.Recovery = runmodel.ReplacementRecoveryLease{
			RequestID:   intent.RequestID,
			IntentHash:  runmodel.StableReplacementIntentHash(intent),
			Stage:       stage,
			State:       runmodel.ReplacementRecoveryExhausted,
			Generation:  9,
			Attempt:     8,
			MaxAttempts: 8,
			LastError:   "conflict: Runtime termination delivery is owned by the active drive",
		}
		if stage == runmodel.ReplacementRecoverySuccessorMaterialization {
			intent.State = runmodel.ReplacementIntentTerminationAcknowledged
			intent.TerminalDeliveryID = runReplacementTerminalDeliveryID()
			intent.RuntimeStateRevision = pred.RuntimeState.StateRevision
			intent.Recovery.LastError = "successor materialization exhausted"
		}
		pred.State = common.RunStateSuperseded
		pred.EndedAt = time.Now().UTC().Format(time.RFC3339Nano)
		pred.FailureReason = intent.Reason
		pred.Lineage.LineageState = runmodel.RunLineageStateSuperseded
		pred.TerminalResultID = common.ResultID(string(wsID) + "/" + string(pred.ID) + "/result/dod-assessment")
		pred.TerminalDelivery = &runtimecontract.RuntimeTerminalDeliveryIdentity{
			WorkspaceID:         wsID,
			RunID:               pred.ID,
			TerminalDeliveryID:  runReplacementTerminalDeliveryID(),
			AuthoritySnapshotID: "authority-stranded",
			DefinitionRevision:  pred.DefinitionRevision,
			EvidenceRevision:    "evidence-run-replacement-process-kill",
			DispatchID:          "dispatch-stranded",
			Outcome: runtimecontract.TerminalOutcome{
				Kind:    runtimecontract.TerminalOutcomeKindSuperseded,
				Code:    "superseded",
				Summary: intent.Reason,
			},
		}
		pred.ReplacementIntent = &intent
		if !intent.ValidFor(pred) {
			t.Fatalf("invalid fixture intent: %+v", intent)
		}
		if err := runs.CompareAndSwap(ctx, pred, pred.Revision); err != nil {
			t.Fatalf("save stranded fixture: %v", err)
		}
		return runs, pred, command
	}

	t.Run("startup recovery heals exhausted administrative_termination on already-terminal predecessor", func(t *testing.T) {
		wsID := common.WorkspaceID("ws-heal-startup")
		runs, pred, _ := newStrandedSupersededFixture(t, wsID, runmodel.ReplacementRecoveryAdministrativeTermination)
		hub := magicevent.NewHub(16)
		t.Cleanup(func() { hub.Terminate(ctx) })
		background := magictask.NewBackgroundRoutine(8)
		t.Cleanup(func() { background.Shutdown(ctx) })

		owner := New()
		if err := owner.Configure(runBizTestDependencies(runs, nil, nil, hub, background)); err != nil {
			t.Fatal(err)
		}
		if err := owner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = owner.Stop(ctx) })

		healedPred, successor := waitForRunReplacementCompletion(t, runs, wsID, "heal_startup")
		if healedPred.ID != pred.ID || successor.Lineage.PredecessorRunID != pred.ID || successor.State != common.RunStateActive {
			t.Fatalf("healed replacement mismatch: pred=%s succ=%+v", healedPred.ID, successor)
		}
	})

	t.Run("exact RequestID replay heals exhausted administrative_termination on already-terminal predecessor", func(t *testing.T) {
		wsID := common.WorkspaceID("ws-heal-replay")
		runs, pred, command := newStrandedSupersededFixture(t, wsID, runmodel.ReplacementRecoveryAdministrativeTermination)
		hub := magicevent.NewHub(16)
		t.Cleanup(func() { hub.Terminate(ctx) })
		owner := New()
		if err := owner.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); err != nil {
			t.Fatal(err)
		}

		res, err := owner.restartWorkspaceExecutionIntent(common.ContextWithRuntimeWorkspaceID(ctx, wsID), command)
		if err != nil || res.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending || res.RunID != pred.ID {
			t.Fatalf("exact replay on stranded predecessor = %+v err=%v", res, err)
		}
		promoted, err := runs.GetByWorkspaceID(ctx, wsID, pred.ID)
		if err != nil || promoted.ReplacementIntent == nil {
			t.Fatal(err)
		}
		if promoted.ReplacementIntent.State != runmodel.ReplacementIntentTerminationAcknowledged ||
			promoted.ReplacementIntent.Recovery.Stage != runmodel.ReplacementRecoverySuccessorMaterialization ||
			promoted.ReplacementIntent.Recovery.State != runmodel.ReplacementRecoveryScheduled {
			t.Fatalf("exact replay did not advance stranded ReplacementIntent: %+v", promoted.ReplacementIntent)
		}
	})

	t.Run("exhausted SuccessorMaterialization remains untouched by startup recovery", func(t *testing.T) {
		wsID := common.WorkspaceID("ws-exhausted-mat")
		runs, pred, _ := newStrandedSupersededFixture(t, wsID, runmodel.ReplacementRecoverySuccessorMaterialization)
		hub := magicevent.NewHub(16)
		t.Cleanup(func() { hub.Terminate(ctx) })
		background := magictask.NewBackgroundRoutine(8)
		t.Cleanup(func() { background.Shutdown(ctx) })

		owner := New()
		if err := owner.Configure(runBizTestDependencies(runs, nil, nil, hub, background)); err != nil {
			t.Fatal(err)
		}
		if err := owner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = owner.Stop(ctx) })

		items, err := runs.ListByWorkspaceID(ctx, wsID)
		if err != nil || len(items) != 1 || items[0].ID != pred.ID {
			t.Fatalf("exhausted successor materialization unexpectedly created run: items=%+v err=%v", items, err)
		}
		if items[0].ReplacementIntent.Recovery.State != runmodel.ReplacementRecoveryExhausted ||
			items[0].ReplacementIntent.Recovery.Stage != runmodel.ReplacementRecoverySuccessorMaterialization {
			t.Fatalf("exhausted successor materialization lease changed: %+v", items[0].ReplacementIntent.Recovery)
		}
	})

	t.Run("contradictory DeliveryDeferredToActiveDrive and WorkspaceReleased fails closed", func(t *testing.T) {
		wsID := common.WorkspaceID("ws-contradictory-ack")
		runs := memory.NewRunRepository()
		predecessor := seedRunReplacementCrashPredecessor(t, runs, wsID)
		hub := magicevent.NewHub(16)
		t.Cleanup(func() { hub.Terminate(ctx) })

		observer := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
		if err := observer.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, func(ev magicevent.Event, result magicevent.Result) {
			result.Set(orchestratorevents.RequestRuntimeTerminationResult{
				TerminalDeliveryID:            runReplacementTerminalDeliveryID(),
				WorkspaceReleased:             true,
				DeliveryDeferredToActiveDrive: true,
				StateRevision:                 predecessor.RuntimeState.StateRevision,
			}, nil)
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { observer.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })

		owner := New()
		if err := owner.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); err != nil {
			t.Fatal(err)
		}
		command := runReplacementCrashCommand(t, wsID)
		if _, err := owner.restartWorkspaceExecutionIntent(common.ContextWithRuntimeWorkspaceID(ctx, wsID), command); err != nil {
			t.Fatalf("seal replacement intent: %v", err)
		}
		stored, err := runs.GetByWorkspaceID(ctx, wsID, predecessor.ID)
		if err != nil || stored.ReplacementIntent == nil {
			t.Fatalf("load predecessor: err=%v", err)
		}
		stored.ReplacementIntent.Recovery.DueAt = time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
		if err := runs.CompareAndSwap(ctx, stored, stored.Revision); err != nil {
			t.Fatal(err)
		}
		err = owner.driveReplacementRecoveryGeneration(wsID, predecessor.ID, stored.ReplacementIntent.Recovery.Generation)
		if !errors.Is(err, common.ErrConflict) {
			t.Fatalf("contradictory deferral+released expected ErrConflict, got %v", err)
		}
	})
}
