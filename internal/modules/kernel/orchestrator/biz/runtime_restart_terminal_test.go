package orchestrator

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	resultmodule "github.com/muidea/workorch/internal/modules/blocks/result"
	resultbiz "github.com/muidea/workorch/internal/modules/blocks/result/biz"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	runmodule "github.com/muidea/workorch/internal/modules/blocks/run"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspacemodule "github.com/muidea/workorch/internal/modules/kernel/workspace"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	filerepository "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func restartTerminalPredecessorFixture(t *testing.T) (runtime.RuntimeAggregate, *runmodel.Run) {
	t.Helper()
	a := runtimeTerminalAggregate(t)
	a.Facts.RecoveryPolicy.MaxTerminalDeliveryAttempts = 1
	a.Facts.ExecutionBudgetPolicy = runtimecontract.RuntimeExecutionBudgetPolicyForRuntimePolicies(a.Facts.ConvergencePolicy, a.Facts.RecoveryPolicy)
	a.Facts.Recovery.TerminalDeliveryAttempts = 1
	a.Facts.Recovery.TerminalDeliveryIntervention = runtimeTerminalRecoveryRequestForTest(mustTerminalDeliveryRequest(t, a), 0)
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	r := runtimeRunForTest(common.RunStateActive, a.Definition)
	record := runtimeStateRecordFromAggregate(a)
	r.RuntimeState = &record
	b := r.RuntimeBootstrap.Clone()
	b.Definition.StartupInputHash = "restart-original-startup"
	intent := &runmodel.ReplacementIntent{
		RequestID: "restart-original-terminal", WorkspaceID: r.WorkspaceID, GoalID: b.Definition.GoalID, DoDID: b.Definition.DoDID,
		DefinitionRevision: b.Definition.Revision, StartupInputHash: b.Definition.StartupInputHash, Bootstrap: &b,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		Kind:                runtimecontract.RuntimeTerminationSuperseded, Reason: "workspace execution restart/restart-original-terminal", State: runmodel.ReplacementIntentPending,
	}
	intent.Recovery = runmodel.ReplacementRecoveryLease{
		RequestID: intent.RequestID, IntentHash: runmodel.StableReplacementIntentHash(*intent),
		Stage: runmodel.ReplacementRecoveryAdministrativeTermination, State: runmodel.ReplacementRecoveryScheduled,
		Generation: 1, MaxAttempts: 2, DueAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	r.ReplacementIntent = intent
	if !intent.ValidFor(r) {
		t.Fatal("invalid replacement fixture")
	}
	return a, r
}

func restartTerminalCommand(r *runmodel.Run) orchestratorevents.RequestRuntimeTerminationCommand {
	i := r.ReplacementIntent
	return orchestratorevents.RequestRuntimeTerminationCommand{
		WorkspaceID: r.WorkspaceID, RunID: r.ID, Kind: i.Kind, RequestedBy: "blocks/run", Reason: i.Reason,
		ReplacementRequestID: i.RequestID, ReplacementIntentHash: runmodel.StableReplacementIntentHash(*i), RecoveryGeneration: i.Recovery.Generation,
	}
}

func TestRestartTerminalDeliveryRejectsUnclaimedOrStaleAuthority(t *testing.T) {
	_, original := restartTerminalPredecessorFixture(t)
	original.ReplacementIntent.Recovery.State = runmodel.ReplacementRecoveryRunning
	original.ReplacementIntent.Recovery.DueAt = ""
	command := restartTerminalCommand(original)
	if err := validateRestartTerminalDeliveryCommand(command, original); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*orchestratorevents.RequestRuntimeTerminationCommand, *runmodel.Run)
	}{
		{"wrong workspace", func(c *orchestratorevents.RequestRuntimeTerminationCommand, _ *runmodel.Run) { c.WorkspaceID = "other" }},
		{"wrong run", func(c *orchestratorevents.RequestRuntimeTerminationCommand, _ *runmodel.Run) { c.RunID = "other" }},
		{"wrong owner", func(c *orchestratorevents.RequestRuntimeTerminationCommand, _ *runmodel.Run) {
			c.RequestedBy = "application/workorchd"
		}},
		{"missing request", func(c *orchestratorevents.RequestRuntimeTerminationCommand, _ *runmodel.Run) {
			c.ReplacementRequestID = ""
		}},
		{"wrong request", func(c *orchestratorevents.RequestRuntimeTerminationCommand, _ *runmodel.Run) {
			c.ReplacementRequestID = "other"
		}},
		{"wrong hash", func(c *orchestratorevents.RequestRuntimeTerminationCommand, _ *runmodel.Run) {
			c.ReplacementIntentHash = "other"
		}},
		{"stale generation", func(c *orchestratorevents.RequestRuntimeTerminationCommand, _ *runmodel.Run) { c.RecoveryGeneration++ }},
		{"wrong reason", func(c *orchestratorevents.RequestRuntimeTerminationCommand, _ *runmodel.Run) { c.Reason = "other" }},
		{"unclaimed", func(_ *orchestratorevents.RequestRuntimeTerminationCommand, r *runmodel.Run) {
			r.ReplacementIntent.Recovery.State = runmodel.ReplacementRecoveryScheduled
			r.ReplacementIntent.Recovery.DueAt = time.Now().UTC().Format(time.RFC3339Nano)
		}},
		{"exhausted", func(_ *orchestratorevents.RequestRuntimeTerminationCommand, r *runmodel.Run) {
			r.ReplacementIntent.Recovery.State = runmodel.ReplacementRecoveryExhausted
			r.ReplacementIntent.Recovery.Attempt = 2
			r.ReplacementIntent.Recovery.LastError = "owner unavailable"
		}},
		{"missing intent", func(_ *orchestratorevents.RequestRuntimeTerminationCommand, r *runmodel.Run) {
			r.ReplacementIntent = nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, r := command, runmodel.CloneRun(original)
			tc.mutate(&c, r)
			if err := validateRestartTerminalDeliveryCommand(c, r); err == nil {
				t.Fatal("unbound replacement authority accepted")
			}
		})
	}
}

func TestRestartTerminalPredecessorBusyGateDoesNotDeliverOrMutate(t *testing.T) {
	t.Run("unclaimed or unvalidated authority with busy gate returns ErrConflict without mutating gate or aggregate", func(t *testing.T) {
		a, r := restartTerminalPredecessorFixture(t)
		ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), r.WorkspaceID)
		runs := memory.NewRunRepository()
		hub := magicevent.NewHub(16)
		t.Cleanup(func() { hub.Terminate(context.Background()) })
		runOwner := runmodule.New()
		if err := runOwner.Configure(runOwnerTestDependencies(runs, nil, nil, hub)); err != nil {
			t.Fatal(err)
		}
		if err := runOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = runOwner.Stop(ctx) })
		if err := runs.Create(ctx, r); err != nil {
			t.Fatal(err)
		}

		repo := &inMemoryRuntimeStateRepository{aggregate: &a}
		owner := newRuntimeTestOwner()
		if err := owner.ConfigureRuntimeRepository(repo); err != nil {
			t.Fatal(err)
		}
		m := newTestBiz(owner, hub, nil)
		key := runtimeDriveKey(r.WorkspaceID, r.ID)
		token, acquired := m.beginRuntimeDriveWithToken(key)
		if !acquired {
			t.Fatal("missing original gate")
		}
		event := magicevent.NewEventWithContext(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, "blocks/run", ModuleID, magicevent.NewHeader(), ctx, restartTerminalCommand(r))
		result := magicevent.NewResult(event.ID(), event.Source(), event.Destination())
		m.handleRuntimeTerminationRequest(event, result)
		if _, err := result.Get(); !errors.Is(err, common.ErrConflict) {
			t.Fatalf("busy gate err=%v", err)
		}
		if gate, ok := m.currentRuntimeDriveGate(key); !ok || gate.Token != token || !reflect.DeepEqual(*repo.aggregate, a) {
			t.Fatal("replacement stole original gate or changed terminal")
		}
	})

	setupClaimedNaturalTerminal := func(t *testing.T, withDriveLease bool, fullThreeAck bool) (*Biz, *inMemoryRuntimeStateRepository, *runmodel.Run, runtime.RuntimeAggregate, string) {
		t.Helper()
		a, r := restartTerminalPredecessorFixture(t)
		ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), r.WorkspaceID)
		a.Facts.Recovery.TerminalDeliveryIntervention = runtimecontract.RuntimeTerminalDeliveryRecoveryRequest{}
		a.Facts.Recovery.TerminalDeliveryAttempts = 0
		if withDriveLease {
			a.DriveLease = &runtimecontract.RuntimeDriveLease{
				WorkspaceID:        r.WorkspaceID,
				RunID:              r.ID,
				AggregateRevision:  a.StateRevision,
				RecoveryGeneration: 1,
				Reason:             runtimecontract.RuntimeDriveLeaseReasonDeliveryRetry,
				FailureSignature:   "terminal-delivery",
				DueAt:              time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano),
				State:              runtimecontract.RuntimeDriveLeaseScheduled,
			}
		}
		record := runtimeStateRecordFromAggregate(a)
		r.RuntimeState = &record
		r.ReplacementIntent.Recovery.State = runmodel.ReplacementRecoveryRunning
		r.ReplacementIntent.Recovery.DueAt = ""

		root := t.TempDir()
		runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
		workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
		results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))
		hub := magicevent.NewHub(32)
		t.Cleanup(func() { hub.Terminate(context.Background()) })

		workspaceOwner := workspacemodule.New()
		if err := workspaceOwner.Configure(workspaceOwnerTestDependencies(hub, workspaces, workspaces, memory.NewGoalRepository(), memory.NewDoDRepository(), memory.NewWorkspaceTemplateRepository())); err != nil {
			t.Fatal(err)
		}
		if err := workspaceOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = workspaceOwner.Stop(ctx) })

		resultOwner := resultmodule.New()
		if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
			t.Fatal(err)
		}
		if err := resultOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

		runOwner := runmodule.New()
		if err := runOwner.Configure(runOwnerTestDependencies(runs, nil, nil, hub)); err != nil {
			t.Fatal(err)
		}
		if err := runOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = runOwner.Stop(ctx) })

		if err := runs.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
		if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, r.WorkspaceID, r.ID, root, "")); err != nil {
			t.Fatal(err)
		}

		var (
			repo *inMemoryRuntimeStateRepository
			m    *Biz
		)
		if fullThreeAck {
			m = newRuntimeProjectionTestModule(t, hub)
			if err := m.deliverRuntimeTerminal(ctx, a); err != nil {
				t.Fatalf("seed full 3-ACK terminal delivery: %v", err)
			}
			loaded, err := m.runtimeController.Load(ctx, r.WorkspaceID, r.ID)
			if err != nil || !runtimeTerminalDeliveryFullyAcknowledged(loaded) {
				t.Fatalf("loaded full 3-ACK aggregate=%+v err=%v", loaded.DeliveryAcknowledgements, err)
			}
			a = loaded
			// Restore ReplacementIntent in Running AdministrativeTermination on a fresh
			// snapshot to specifically exercise handleRestartTerminalPredecessor's
			// already-fully-acknowledged fast path.
			latest, err := runs.GetByWorkspaceID(ctx, r.WorkspaceID, r.ID)
			if err != nil {
				t.Fatal(err)
			}
			recordAfter := runtimeStateRecordFromAggregate(a)
			latest.RuntimeState = &recordAfter
			latest.ReplacementIntent = r.ReplacementIntent
			if err := runs.CompareAndSwap(ctx, latest, latest.Revision); err != nil {
				t.Fatalf("restore claimed fixture for fast-path test: %v", err)
			}
			r = latest
		} else {
			repo = &inMemoryRuntimeStateRepository{aggregate: &a}
			owner := newRuntimeTestOwner()
			if err := owner.ConfigureRuntimeRepository(repo); err != nil {
				t.Fatal(err)
			}
			m = newTestBiz(owner, hub, nil)
		}
		key := runtimeDriveKey(r.WorkspaceID, r.ID)
		return m, repo, r, a, key
	}

	t.Run("claimed authority with busy gate on natural terminal returns DeliveryDeferredToActiveDrive without mutating aggregate", func(t *testing.T) {
		m, repo, r, a, key := setupClaimedNaturalTerminal(t, false, false)
		token, acquired := m.beginRuntimeDriveWithToken(key)
		if !acquired {
			t.Fatal("missing original gate")
		}
		event := magicevent.NewEventWithContext(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, "blocks/run", ModuleID, magicevent.NewHeader(), common.ContextWithRuntimeWorkspaceID(context.Background(), r.WorkspaceID), restartTerminalCommand(r))
		result := magicevent.NewResult(event.ID(), event.Source(), event.Destination())
		m.handleRuntimeTerminationRequest(event, result)
		data, err := result.Get()
		if err != nil {
			t.Fatalf("claimed busy gate unexpected err=%v", err)
		}
		ack, ok := data.(orchestratorevents.RequestRuntimeTerminationResult)
		if !ok || !ack.DeliveryDeferredToActiveDrive || ack.WorkspaceReleased || ack.TerminalDeliveryID == "" || ack.StateRevision != a.StateRevision {
			t.Fatalf("claimed busy gate ack = %+v, want DeliveryDeferredToActiveDrive=true WorkspaceReleased=false StateRevision=%d", ack, a.StateRevision)
		}
		if gate, ok := m.currentRuntimeDriveGate(key); !ok || gate.Token != token || !reflect.DeepEqual(*repo.aggregate, a) {
			t.Fatal("replacement stole original gate or changed terminal")
		}
	})

	t.Run("claimed authority with free gate and active DriveLease returns DeliveryDeferredToActiveDrive without clearing lease", func(t *testing.T) {
		m, repo, r, a, _ := setupClaimedNaturalTerminal(t, true, false)
		event := magicevent.NewEventWithContext(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, "blocks/run", ModuleID, magicevent.NewHeader(), common.ContextWithRuntimeWorkspaceID(context.Background(), r.WorkspaceID), restartTerminalCommand(r))
		result := magicevent.NewResult(event.ID(), event.Source(), event.Destination())
		m.handleRuntimeTerminationRequest(event, result)
		data, err := result.Get()
		if err != nil {
			t.Fatalf("active DriveLease unexpected err=%v", err)
		}
		ack, ok := data.(orchestratorevents.RequestRuntimeTerminationResult)
		if !ok || !ack.DeliveryDeferredToActiveDrive || ack.WorkspaceReleased || ack.TerminalDeliveryID == "" || ack.StateRevision != a.StateRevision {
			t.Fatalf("active DriveLease ack = %+v, want DeliveryDeferredToActiveDrive=true WorkspaceReleased=false", ack)
		}
		if repo.aggregate.DriveLease == nil || !reflect.DeepEqual(*repo.aggregate, a) {
			t.Fatal("replacement cleared DriveLease or mutated aggregate")
		}
	})

	t.Run("claimed authority when natural terminal already has full 3-ACK returns WorkspaceReleased", func(t *testing.T) {
		m, _, r, a, _ := setupClaimedNaturalTerminal(t, false, true)
		event := magicevent.NewEventWithContext(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, "blocks/run", ModuleID, magicevent.NewHeader(), common.ContextWithRuntimeWorkspaceID(context.Background(), r.WorkspaceID), restartTerminalCommand(r))
		result := magicevent.NewResult(event.ID(), event.Source(), event.Destination())
		m.handleRuntimeTerminationRequest(event, result)
		data, err := result.Get()
		if err != nil {
			t.Fatalf("fully acknowledged unexpected err=%v", err)
		}
		ack, ok := data.(orchestratorevents.RequestRuntimeTerminationResult)
		if !ok || !ack.WorkspaceReleased || ack.DeliveryDeferredToActiveDrive || ack.TerminalDeliveryID == "" || ack.StateRevision != a.StateRevision {
			t.Fatalf("fully acknowledged ack = %+v, want WorkspaceReleased=true DeliveryDeferredToActiveDrive=false", ack)
		}
		after, loadErr := m.runtimeController.Load(common.ContextWithRuntimeWorkspaceID(context.Background(), r.WorkspaceID), r.WorkspaceID, r.ID)
		if loadErr != nil || !reflect.DeepEqual(after, a) {
			t.Fatal("fully acknowledged terminal was mutated")
		}
	})
}

type restartResultFailure struct {
	repository.ResultRepository
	failAlways bool
	failed     bool
}

func (r *restartResultFailure) Create(ctx context.Context, value *resultmodel.Result) error {
	if r.failAlways {
		return errors.New("fixed Result owner unavailable")
	}
	if err := r.ResultRepository.Create(ctx, value); err != nil {
		return err
	}
	if !r.failed {
		r.failed = true
		return errors.New("fixed Result response lost after commit")
	}
	return nil
}

// Actual Run replacement recovery -> typed EventHub command -> original
// Result/Workspace/Run delivery -> Run-private successor activation. Only
// capability/LLM execution is absent: this verifies restart, not project credit.
func TestRestartTerminalPredecessorOwnerMainline(t *testing.T) {
	for _, mode := range []string{"intervention", "result-response-loss", "fresh-process-running-claim", "bounded-owner-failure", "ordinary-active-predecessor"} {
		t.Run(mode, func(t *testing.T) {
			ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-v2")
			root := t.TempDir()
			runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
			workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
			results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))
			a, predecessor := restartTerminalPredecessorFixture(t)
			if mode == "ordinary-active-predecessor" {
				a = runtimeAggregate(t, 2)
				record := runtimeStateRecordFromAggregate(a)
				predecessor.RuntimeState = &record
			}
			if mode == "fresh-process-running-claim" {
				predecessor.ReplacementIntent.Recovery.State = runmodel.ReplacementRecoveryRunning
				predecessor.ReplacementIntent.Recovery.DueAt = ""
			}
			if err := runs.Create(ctx, predecessor); err != nil {
				t.Fatal(err)
			}
			if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, "ws-v2", "run-v2", root, "")); err != nil {
				t.Fatal(err)
			}
			hub := magicevent.NewHub(32)
			t.Cleanup(func() { hub.Terminate(context.Background()) })
			workspaceOwner := workspacemodule.New()
			if err := workspaceOwner.Configure(workspaceOwnerTestDependencies(hub, workspaces, workspaces, memory.NewGoalRepository(), memory.NewDoDRepository(), memory.NewWorkspaceTemplateRepository())); err != nil {
				t.Fatal(err)
			}
			if err := workspaceOwner.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = workspaceOwner.Stop(ctx) })
			var resultRepository repository.ResultRepository = results
			if mode == "result-response-loss" || mode == "bounded-owner-failure" {
				resultRepository = &restartResultFailure{ResultRepository: results, failAlways: mode == "bounded-owner-failure"}
			}
			resultOwner := resultmodule.New()
			if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(resultRepository, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
				t.Fatal(err)
			}
			if err := resultOwner.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = resultOwner.Stop(ctx) })
			module := newRuntimeProjectionTestModule(t, hub)
			observer := magicevent.NewSimpleObserver(ModuleID, hub)
			if err := observer.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, module.handleRuntimeTerminationRequest); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { observer.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })
			background := magictask.NewBackgroundRoutine(8)
			t.Cleanup(func() { background.Shutdown(context.Background()) })
			runOwner := runmodule.New()
			deps := runOwnerTestDependencies(runs, nil, nil, hub)
			deps.BackgroundRoutine = background
			if err := runOwner.Configure(deps); err != nil {
				t.Fatal(err)
			}
			if err := runOwner.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = runOwner.Stop(ctx) })
			deadline := time.Now().Add(8 * time.Second)
			var stored *runmodel.Run
			for {
				var err error
				stored, err = runs.GetByWorkspaceID(ctx, "ws-v2", "run-v2")
				if err != nil {
					t.Fatal(err)
				}
				recovery := stored.ReplacementIntent.Recovery
				if stored.ReplacementIntent.State == runmodel.ReplacementIntentCompleted || recovery.State == runmodel.ReplacementRecoveryExhausted {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("replacement stalled: %+v", stored.ReplacementIntent)
				}
				time.Sleep(10 * time.Millisecond)
			}
			final := runtimeAggregateFromRecord(*stored.RuntimeState)
			if err := final.Validate(); err != nil {
				t.Fatal(err)
			}
			if (final.Termination != nil) != (mode == "ordinary-active-predecessor") || !reflect.DeepEqual(final.Decision, a.Decision) || !reflect.DeepEqual(final.Facts.Failure, a.Facts.Failure) ||
				!reflect.DeepEqual(final.Facts.Recovery, a.Facts.Recovery) || !reflect.DeepEqual(final.ExecutionBudget, a.ExecutionBudget) || !reflect.DeepEqual(final.Definition, a.Definition) || !reflect.DeepEqual(final.Facts.Coverage, a.Facts.Coverage) {
				t.Fatal("restart rewrote original terminal, recovery budget, definition or acceptance")
			}
			inventory, err := runs.ListByWorkspaceID(ctx, "ws-v2")
			if err != nil {
				t.Fatal(err)
			}
			if mode == "bounded-owner-failure" {
				if stored.State != common.RunStateActive || len(inventory) != 1 || len(final.DeliveryAcknowledgements) != 0 || stored.ReplacementIntent.Recovery.Attempt != 2 || stored.ReplacementIntent.Recovery.State != runmodel.ReplacementRecoveryExhausted {
					t.Fatalf("owner failure escaped bounded recovery: %+v", stored.ReplacementIntent)
				}
				return
			}
			wantState := common.RunStateFailed
			if mode == "ordinary-active-predecessor" {
				wantState = common.RunStateSuperseded
			}
			if stored.State != wantState || stored.TerminalResultID == "" || !runtimeTerminalDeliveryFullyAcknowledged(final) || len(inventory) != 2 || stored.ReplacementIntent.State != runmodel.ReplacementIntentCompleted {
				t.Fatalf("restart did not close original terminal and activate one successor: %+v", stored.ReplacementIntent)
			}
			child, err := runs.GetByWorkspaceID(ctx, "ws-v2", stored.ReplacementIntent.SuccessorRunID)
			if err != nil || child.State != common.RunStateActive || child.Lineage.PredecessorRunID != stored.ID || child.Lineage.PredecessorResultID != stored.TerminalResultID || !reflect.DeepEqual(child.RuntimeBootstrap, predecessor.ReplacementIntent.Bootstrap) {
				t.Fatal("successor activation changed input or lost failed predecessor lineage")
			}
			items, err := results.ListByRun(ctx, "run-v2")
			if err != nil || len(items) != 1 || items[0].State != common.ResultStateRejected || items[0].ID != stored.TerminalResultID {
				t.Fatal("restart duplicated or changed original Result")
			}
			if mode == "result-response-loss" && stored.ReplacementIntent.Recovery.Generation < 3 {
				t.Fatal("Run recovery did not advance the failed delivery generation before successor materialization")
			}
			if mode == "fresh-process-running-claim" && stored.ReplacementIntent.Recovery.Generation < 3 {
				t.Fatal("fresh process reused stale running replacement generation")
			}
			// A delayed duplicate from the old claimed generation cannot repeat
			// owner I/O, reset either budget, or create another successor.
			stale := restartTerminalCommand(predecessor)
			event := magicevent.NewEventWithContext(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, "blocks/run", ModuleID, magicevent.NewHeader(), ctx, stale)
			response := hub.Send(event)
			if response == nil || !errors.Is(response.Error(), common.ErrConflict) {
				t.Fatal("completed replacement accepted a stale delivery command")
			}
			after, err := runs.GetByWorkspaceID(ctx, "ws-v2", "run-v2")
			if err != nil || !reflect.DeepEqual(after, stored) {
				t.Fatal("stale replacement delivery rewrote predecessor")
			}
		})
	}
}

func TestRuntimeTerminationRequestDefersToActiveDriveAndRequiresFullThreeAck(t *testing.T) {
	t.Run("real EventHub active-drive deferral transitions to successor on 3rd ACK exit", func(t *testing.T) {
		ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-v2")
		root := t.TempDir()
		runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
		workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
		results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))
		a, predecessor := restartTerminalPredecessorFixture(t)
		a = runtimeAggregate(t, 2)
		record := runtimeStateRecordFromAggregate(a)
		predecessor.RuntimeState = &record
		predecessor.ReplacementIntent.Recovery.State = runmodel.ReplacementRecoveryScheduled
		predecessor.ReplacementIntent.Recovery.DueAt = time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
		if err := runs.Create(ctx, predecessor); err != nil {
			t.Fatal(err)
		}
		if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, "ws-v2", "run-v2", root, "")); err != nil {
			t.Fatal(err)
		}

		hub := magicevent.NewHub(32)
		t.Cleanup(func() { hub.Terminate(context.Background()) })
		workspaceOwner := workspacemodule.New()
		if err := workspaceOwner.Configure(workspaceOwnerTestDependencies(hub, workspaces, workspaces, memory.NewGoalRepository(), memory.NewDoDRepository(), memory.NewWorkspaceTemplateRepository())); err != nil {
			t.Fatal(err)
		}
		if err := workspaceOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = workspaceOwner.Stop(ctx) })

		resultOwner := resultmodule.New()
		if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
			t.Fatal(err)
		}
		if err := resultOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

		module := newRuntimeProjectionTestModule(t, hub)
		observer := magicevent.NewSimpleObserver(ModuleID, hub)
		if err := observer.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, module.handleRuntimeTerminationRequest); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { observer.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })

		// 1. Acquire the active-drive gate BEFORE starting blocks/run recovery so the
		// real replacement worker observes DeliveryDeferredToActiveDrive=true.
		key := runtimeDriveKey(predecessor.WorkspaceID, predecessor.ID)
		gateToken, acquired := module.beginRuntimeDriveWithToken(key)
		if !acquired {
			t.Fatal("failed to acquire active-drive gate")
		}
		gate, _ := module.currentRuntimeDriveGate(key)

		background := magictask.NewBackgroundRoutine(8)
		t.Cleanup(func() { background.Shutdown(context.Background()) })
		runOwner := runmodule.New()
		runDeps := runOwnerTestDependencies(runs, nil, nil, hub)
		runDeps.BackgroundRoutine = background
		if err := runOwner.Configure(runDeps); err != nil {
			t.Fatal(err)
		}
		if err := runOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = runOwner.Stop(ctx) })

		// Wait for real EventHub handoff: orchestrator seals Termination + handoff
		// and returns DeliveryDeferredToActiveDrive=true, while blocks/run
		// reschedules Generation=2 without incrementing Attempt.
		deferDeadline := time.Now().Add(5 * time.Second)
		for {
			storedPred, err := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
			agg, aggErr := module.runtimeController.Load(ctx, predecessor.WorkspaceID, predecessor.ID)
			if err == nil && aggErr == nil && agg.Termination != nil &&
				storedPred.ReplacementIntent != nil &&
				storedPred.ReplacementIntent.Recovery.Generation >= 2 &&
				storedPred.ReplacementIntent.Recovery.State == runmodel.ReplacementRecoveryScheduled {
				if storedPred.ReplacementIntent.Recovery.Attempt != 0 || storedPred.ReplacementIntent.Recovery.LastError != "" {
					t.Fatalf("deferred active drive mutated attempt/error: %+v", storedPred.ReplacementIntent.Recovery)
				}
				break
			}
			if time.Now().After(deferDeadline) {
				t.Fatalf("real EventHub deferral did not commit in time: pred=%+v err=%v aggTerm=%v", storedPred, err, agg.Termination)
			}
			time.Sleep(10 * time.Millisecond)
		}

		// 2. When the active drive finishes settlement at gate exit (completing
		// Result -> Workspace -> Run 3-ACK delivery), blocks/run atomically advances
		// ReplacementIntent on the 3rd ACK and creates + activates the successor Run.
		var retry *runtimeRecoveryLeaseRequest
		module.finishScheduledRuntimeDrive(ctx, scheduledRuntimeDriveRequest{
			workspaceID: predecessor.WorkspaceID,
			runID:       predecessor.ID,
			source:      "active_drive_exit",
			driveKey:    key,
			gateEpoch:   gate.Epoch,
			gateToken:   gateToken,
		}, &retry)

		deadline := time.Now().Add(8 * time.Second)
		for {
			inventory, listErr := runs.ListByWorkspaceID(ctx, predecessor.WorkspaceID)
			if listErr != nil {
				t.Fatal(listErr)
			}
			if len(inventory) == 2 {
				storedPred, loadErr := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
				if loadErr == nil && storedPred.State == common.RunStateSuperseded &&
					storedPred.ReplacementIntent != nil &&
					storedPred.ReplacementIntent.State == runmodel.ReplacementIntentCompleted &&
					storedPred.ReplacementIntent.SuccessorRunID != "" {
					child, childErr := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, storedPred.ReplacementIntent.SuccessorRunID)
					if childErr == nil && child.State == common.RunStateActive && child.Lineage.PredecessorRunID == storedPred.ID {
						break
					}
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("active-drive 3-ACK handoff did not materialize successor in time: inventory=%+v", inventory)
			}
			time.Sleep(15 * time.Millisecond)
		}
	})

	t.Run("Workspace-only ACK without Run ACK returns DeliveryDeferredToActiveDrive not WorkspaceReleased", func(t *testing.T) {
		ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-v2")
		root := t.TempDir()
		runs := filerepository.NewRunRepository(filepath.Join(root, "runs.json"))
		workspaces := filerepository.NewWorkspaceRepository(filepath.Join(root, "workspaces.json"))
		results := filerepository.NewResultRepository(filepath.Join(root, "results.json"))
		_, predecessor := restartTerminalPredecessorFixture(t)
		a := runtimeAggregate(t, 2)
		record := runtimeStateRecordFromAggregate(a)
		predecessor.RuntimeState = &record
		predecessor.ReplacementIntent.Recovery.State = runmodel.ReplacementRecoveryRunning
		predecessor.ReplacementIntent.Recovery.DueAt = ""

		hub := magicevent.NewHub(32)
		t.Cleanup(func() { hub.Terminate(context.Background()) })
		workspaceOwner := workspacemodule.New()
		if err := workspaceOwner.Configure(workspaceOwnerTestDependencies(hub, workspaces, workspaces, memory.NewGoalRepository(), memory.NewDoDRepository(), memory.NewWorkspaceTemplateRepository())); err != nil {
			t.Fatal(err)
		}
		if err := workspaceOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = workspaceOwner.Stop(ctx) })

		resultOwner := resultmodule.New()
		if err := resultOwner.Configure(resultbiz.Dependencies{OwnerRepositories: testResultOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
			t.Fatal(err)
		}
		if err := resultOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resultOwner.Stop(ctx) })

		// Start blocks/run before persisting the Running fixture so startup recovery
		// leaves Generation=1 Running intact while EventHub read commands are active.
		runOwner := runmodule.New()
		if err := runOwner.Configure(runOwnerTestDependencies(runs, nil, nil, hub)); err != nil {
			t.Fatal(err)
		}
		if err := runOwner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = runOwner.Stop(ctx) })
		if err := runs.Create(ctx, predecessor); err != nil {
			t.Fatal(err)
		}
		if err := workspaces.Create(ctx, runtimeWorkspaceForPersistedRunTest(t, ctx, runs, "ws-v2", "run-v2", root, "")); err != nil {
			t.Fatal(err)
		}

		module := newRuntimeProjectionTestModule(t, hub)
		observer := magicevent.NewSimpleObserver(ModuleID, hub)
		if err := observer.Subscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, module.handleRuntimeTerminationRequest); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { observer.Unsubscribe(orchestratorevents.TopicOrchestratorRequestRuntimeTermination) })

		key := runtimeDriveKey(predecessor.WorkspaceID, predecessor.ID)
		gateToken, acquired := module.beginRuntimeDriveWithToken(key)
		if !acquired {
			t.Fatal("failed to acquire active-drive gate")
		}
		gate, _ := module.currentRuntimeDriveGate(key)
		defer module.endRuntimeDriveExact(key, gate.Epoch, gateToken)

		sendTermination := func() orchestratorevents.RequestRuntimeTerminationResult {
			t.Helper()
			cmd := restartTerminalCommand(predecessor)
			event := magicevent.NewEventWithContext(orchestratorevents.TopicOrchestratorRequestRuntimeTermination, "blocks/run", ModuleID, magicevent.NewHeader(), ctx, cmd)
			resp := hub.Send(event)
			if resp == nil || resp.Error() != nil {
				t.Fatalf("termination request failed: resp=%v err=%v", resp, func() error {
					if resp != nil {
						return resp.Error()
					}
					return nil
				}())
			}
			data, err := resp.Get()
			if err != nil {
				t.Fatal(err)
			}
			return data.(orchestratorevents.RequestRuntimeTerminationResult)
		}

		ack1 := sendTermination()
		if !ack1.DeliveryDeferredToActiveDrive || ack1.WorkspaceReleased {
			t.Fatalf("ack1 = %+v, want DeliveryDeferredToActiveDrive=true WorkspaceReleased=false", ack1)
		}

		// Record Result + Workspace ACKs only (no Run ACK yet).
		currentAgg, err := module.runtimeController.Load(ctx, predecessor.WorkspaceID, predecessor.ID)
		if err != nil {
			t.Fatal(err)
		}
		req, err := terminalDeliveryRequest(currentAgg)
		if err != nil {
			t.Fatal(err)
		}
		proofs, err := module.observeRuntimeTerminalSnapshotProofs(ctx, currentAgg)
		if err != nil {
			t.Fatal(err)
		}
		sealedRes, err := module.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
			Kind:  runtime.RuntimeInternalEventTerminalMaterialSealRequired,
			Scope: runtime.RuntimeInternalEventScope{WorkspaceID: predecessor.WorkspaceID, RunID: predecessor.ID},
			Delivery: &runtime.RuntimeInternalDeliveryPayload{
				TerminalSnapshotProofs: proofs,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = module.deliverRuntimeResultWithAggregate(ctx, req, resultMaterialFromTerminalSeal(*sealedRes.Aggregate.TerminalMaterialSeal)); err != nil {
			t.Fatal(err)
		}
		if _, err = module.deliverRuntimeWorkspaceWithAggregate(ctx, req); err != nil {
			t.Fatal(err)
		}
		ack2 := sendTermination()
		if ack2.WorkspaceReleased || !ack2.DeliveryDeferredToActiveDrive {
			t.Fatalf("ack2 with Workspace-only ACK = %+v, want WorkspaceReleased=false DeliveryDeferredToActiveDrive=true", ack2)
		}
	})
}
