package run

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	llmcommon "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/common"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	filerepo "github.com/muidea/workorch/internal/pkg/repository/file"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type blockingNextWorkspaceRunRepository struct {
	repository.RunRepository
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (r *blockingNextWorkspaceRunRepository) ReadWorkspaceExecutionIntentReceipt(ctx context.Context, workspaceID common.WorkspaceID, requestID string) (*runmodel.WorkspaceExecutionIntentReceipt, error) {
	return r.RunRepository.(repository.RunExecutionIntentReceiptReader).ReadWorkspaceExecutionIntentReceipt(ctx, workspaceID, requestID)
}

type fixedRunInventoryRepository struct {
	repository.RunRepository
	items    []*runmodel.Run
	casCalls int
}

func (r *fixedRunInventoryRepository) List(context.Context) ([]*runmodel.Run, error) {
	return runmodel.CloneRuns(r.items), nil
}

func (r *fixedRunInventoryRepository) ListInventory(_ context.Context, workspaceID common.WorkspaceID) ([]runmodel.RunInventoryItem, error) {
	ret := make([]runmodel.RunInventoryItem, 0, len(r.items))
	for _, r := range r.items {
		if r != nil && (workspaceID == "" || r.WorkspaceID == workspaceID) {
			ret = append(ret, runmodel.InventoryFromRun(r))
		}
	}
	return ret, nil
}
func (r *fixedRunInventoryRepository) GetByWorkspaceID(_ context.Context, workspaceID common.WorkspaceID, id common.RunID) (*runmodel.Run, error) {
	for _, r := range r.items {
		if r != nil && r.WorkspaceID == workspaceID && r.ID == id {
			return runmodel.CloneRun(r), nil
		}
	}
	return nil, common.ErrNotFound
}

func (r *fixedRunInventoryRepository) ListByWorkspaceID(_ context.Context, workspaceID common.WorkspaceID) ([]*runmodel.Run, error) {
	items := make([]*runmodel.Run, 0, len(r.items))
	for _, item := range r.items {
		if item != nil && item.WorkspaceID == workspaceID {
			items = append(items, runmodel.CloneRun(item))
		}
	}
	return items, nil
}

func (r *fixedRunInventoryRepository) CompareAndSwap(ctx context.Context, item *runmodel.Run, expectedRevision uint64) error {
	r.casCalls++
	return r.RunRepository.CompareAndSwap(ctx, item, expectedRevision)
}

func (r *blockingNextWorkspaceRunRepository) CreateNextWorkspaceRun(ctx context.Context, item *runmodel.Run) error {
	r.once.Do(func() { close(r.entered) })
	<-r.release
	return r.RunRepository.CreateNextWorkspaceRun(ctx, item)
}

func TestWorkspaceExecutionRestartReplaysFromFilePersistenceAfterOwnerRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-file-replay")
	bootstrap := restartTestBootstrap(t, "ws-file-replay")
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: "ws-file-replay", RequestID: "restart-file-replay", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test",
		Bootstrap: &bootstrap,
	}

	startOwner := func(t *testing.T) (*Biz, *filerepo.RunRepository, magicevent.Hub) {
		t.Helper()
		hub := magicevent.NewHub(32)
		runs := filerepo.NewRunRepository(path)
		owner := New()
		if err := owner.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); err != nil {
			t.Fatalf("configure Run owner: %v", err)
		}
		if err := owner.Start(); err != nil {
			t.Fatalf("start Run owner: %v", err)
		}
		return owner, runs, hub
	}
	stopOwner := func(t *testing.T, owner *Biz, hub magicevent.Hub) {
		t.Helper()
		if err := owner.Stop(context.Background()); err != nil {
			t.Fatalf("stop Run owner: %v", err)
		}
		hub.Terminate(context.Background())
	}

	firstOwner, _, firstHub := startOwner(t)
	first, err := firstOwner.restartWorkspaceExecutionIntent(ctx, command)
	if err != nil || first.Outcome != runtimecontract.RuntimeExecutionIntentReconciliationRequested || first.Reason != runtimecontract.RuntimeExecutionIntentReasonNewRunActivated {
		t.Fatalf("first restart admission = %+v, err=%v", first, err)
	}
	stopOwner(t, firstOwner, firstHub)

	secondOwner, secondRuns, secondHub := startOwner(t)
	t.Cleanup(func() { stopOwner(t, secondOwner, secondHub) })
	duplicate, err := secondOwner.restartWorkspaceExecutionIntent(ctx, command)
	if err != nil || duplicate.RunID != first.RunID || duplicate.Outcome != runtimecontract.RuntimeExecutionIntentReconciliationRequested || duplicate.Reason != runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted {
		t.Fatalf("persisted duplicate admission = %+v, first=%+v, err=%v", duplicate, first, err)
	}
	items, err := secondRuns.ListByWorkspaceID(ctx, command.WorkspaceID)
	if err != nil {
		t.Fatalf("list persisted Runs: %v", err)
	}
	if len(items) != 1 || items[0].ID != first.RunID || items[0].ActivationRequestID != command.RequestID {
		t.Fatalf("persisted Runs after replay = %+v, want exactly one activation", items)
	}

	conflicting := command
	changedBootstrap := command.Bootstrap.Clone()
	changedBootstrap.Activation.ProviderSelection.Target.ModelID = "different-model"
	conflicting.Bootstrap = &changedBootstrap
	if _, err := secondOwner.restartWorkspaceExecutionIntent(ctx, conflicting); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("changed payload after owner restart = %v, want ErrConflict", err)
	}
}

func TestWorkspaceExecutionRestartContinuesLatestTerminalLineage(t *testing.T) {
	workspaceID := common.WorkspaceID("ws-terminal-restart")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	runs := memory.NewRunRepository()
	predecessor := &runmodel.Run{
		WorkspaceID: workspaceID, GoalID: "goal-old", DoDID: "dod-old", State: common.RunStateCompleted,
		Lineage: runmodel.RunLineage{LineageState: runmodel.RunLineageStateActive},
		TerminalDelivery: &runtimecontract.RuntimeTerminalDeliveryIdentity{
			WorkspaceID: workspaceID, RunID: "pending-owner-id", TerminalDeliveryID: "terminal-completed",
		},
		TerminalResultID: "ws-terminal-restart/run-001/result/dod-assessment",
		RuntimeState:     &runtimecontract.RuntimeStateRecord{StateRevision: 9},
	}
	if err := runs.CreateNextWorkspaceRun(ctx, predecessor); err != nil {
		t.Fatal(err)
	}
	predecessor.TerminalDelivery.RunID = predecessor.ID
	if err := runs.Update(ctx, predecessor); err != nil {
		t.Fatal(err)
	}
	bootstrap := restartTestBootstrap(t, workspaceID)
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-terminal", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	}
	biz := &Biz{runs: runs}
	admission, err := biz.restartWorkspaceExecutionIntent(ctx, command)
	if err != nil || admission.RunID != predecessor.ID || admission.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending || admission.Reason != runtimecontract.RuntimeExecutionIntentReasonTerminalPredecessorSuccessorRequested {
		t.Fatalf("terminal restart admission=%+v err=%v", admission, err)
	}
	stored, err := runs.GetByWorkspaceID(ctx, workspaceID, predecessor.ID)
	if err != nil || stored.ReplacementIntent == nil || stored.ReplacementIntent.State != runmodel.ReplacementIntentTerminationAcknowledged || stored.ReplacementIntent.TerminalDeliveryID != predecessor.TerminalDelivery.TerminalDeliveryID || stored.ReplacementIntent.Recovery.Stage != runmodel.ReplacementRecoverySuccessorMaterialization {
		t.Fatalf("terminal predecessor replacement intent=%+v err=%v", stored, err)
	}
	generation := stored.ReplacementIntent.Recovery.Generation
	claimedAt := stored.ReplacementIntent.Recovery.DueAt
	if _, err := biz.submitReplacementInternalEvent(ctx, runs, replacementInternalEvent{
		Kind: replacementInternalEventRecoveryClaimed, WorkspaceID: workspaceID, RunID: predecessor.ID, OccurredAt: claimedAt,
		RecoveryClaimed: &replacementRecoveryClaimedFact{RequestID: command.RequestID, Generation: generation, ClaimedAt: claimedAt},
	}); err != nil {
		t.Fatalf("claim terminal successor materialization: %v", err)
	}
	successor, err := biz.materializeReplacementAfterTerminalDelivery(ctx, stored, predecessor.TerminalDelivery.TerminalDeliveryID, generation)
	if err != nil {
		t.Fatalf("materialize terminal successor: %v", err)
	}
	successor, err = runs.GetByWorkspaceID(ctx, workspaceID, successor.ID)
	if err != nil {
		t.Fatalf("reload terminal successor: %v", err)
	}
	stored, err = runs.GetByWorkspaceID(ctx, workspaceID, predecessor.ID)
	if err != nil || stored.Lineage.LineageState != runmodel.RunLineageStateSuperseded || stored.Lineage.SuccessorRunID != successor.ID ||
		successor.Lineage.PredecessorRunID != predecessor.ID || successor.Lineage.PredecessorResultID != predecessor.TerminalResultID || successor.State != common.RunStateActive {
		t.Fatalf("terminal restart lineage predecessor=%+v successor=%+v err=%v", stored, successor, err)
	}
	// A completed replacement must not move its original admission to the
	// successor or turn a read into the side-effecting exact Restart replay.
	before, err := runs.ListByWorkspaceID(ctx, workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	query := receiptQueryCommand(t, command)
	value, err := biz.queryWorkspaceExecutionIntentReceipt(ctx, magicevent.NewEventWithContext(runevents.TopicQueryWorkspaceExecutionIntentReceipt, "blocks/workspace", runevents.CommandDestination, nil, ctx, query))
	if err != nil || value.ValidateFor(query) != nil || value.Receipt == nil || value.Receipt.Admission != admission.RuntimeExecutionIntentAdmission || len(successor.ExecutionIntentReceipts) != 0 {
		t.Fatalf("replacement lost original predecessor response: %+v %v", value, err)
	}
	after, err := runs.ListByWorkspaceID(ctx, workspaceID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("completed replacement receipt query wrote state")
	}
}

func TestConcurrentDifferentRestartsPersistAtMostOneCurrentRun(t *testing.T) {
	runs := memory.NewRunRepository()
	biz := &Biz{runs: runs}
	workspaceID := common.WorkspaceID("ws-concurrent-restart")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	bootstrap := restartTestBootstrap(t, workspaceID)
	commands := []runevents.WorkspaceExecutionIntentCommand{
		{WorkspaceID: workspaceID, RequestID: "restart-a", Kind: runtimecontract.RuntimeExecutionIntentRestart, GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap},
		{WorkspaceID: workspaceID, RequestID: "restart-b", Kind: runtimecontract.RuntimeExecutionIntentRestart, GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap},
	}
	errs := make(chan error, len(commands))
	var wg sync.WaitGroup
	for _, command := range commands {
		command := command
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := biz.restartWorkspaceExecutionIntent(ctx, command)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent restart: %v", err)
		}
	}
	items, err := runs.ListByWorkspaceID(ctx, workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	current := 0
	for _, item := range items {
		if !runStateIsTerminal(item.State) {
			current++
		}
	}
	if current != 1 || len(items) != 1 {
		t.Fatalf("concurrent restart persisted Runs=%+v, want one current Run", items)
	}
}

func TestWorkspaceExecutionRestartReplayActivatesDurablePendingCutWithoutNewRun(t *testing.T) {
	runs := memory.NewRunRepository()
	workspaceID := common.WorkspaceID("ws-pending-replay")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	bootstrap := restartTestBootstrap(t, workspaceID)
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-pending-replay", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	}
	biz := &Biz{runs: runs}
	created, err := biz.createWorkspaceExecutionReplacement(ctx, replacementIntentFromCommand(command), "")
	if err != nil || created.State != common.RunStatePending {
		t.Fatalf("durable create cut = %+v, err=%v", created, err)
	}
	generation := created.WorkspaceRunGeneration

	replayed, err := biz.restartWorkspaceExecutionIntent(ctx, command)
	if err != nil || replayed.RunID != created.ID || replayed.Outcome != runtimecontract.RuntimeExecutionIntentReconciliationRequested || replayed.Reason != runtimecontract.RuntimeExecutionIntentReasonPendingRunActivated {
		t.Fatalf("pending replay = %+v, err=%v", replayed, err)
	}
	items, err := runs.ListByWorkspaceID(ctx, workspaceID)
	if err != nil || len(items) != 1 || items[0].State != common.RunStateActive || items[0].WorkspaceRunGeneration != generation {
		t.Fatalf("pending replay Runs = %+v, err=%v", items, err)
	}

}

func TestWorkspaceExecutionRestartRejectsDifferentRequestWhileActivationPending(t *testing.T) {
	runs := memory.NewRunRepository()
	workspaceID := common.WorkspaceID("ws-pending-conflict")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	bootstrap := restartTestBootstrap(t, workspaceID)
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-original", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	}
	biz := &Biz{runs: runs}
	created, err := biz.createWorkspaceExecutionReplacement(ctx, replacementIntentFromCommand(command), "")
	if err != nil || created.State != common.RunStatePending {
		t.Fatalf("durable create cut = %+v, err=%v", created, err)
	}
	different := command
	different.RequestID = "restart-different"
	if _, err := biz.restartWorkspaceExecutionIntent(ctx, different); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("different request during pending activation err=%v, want conflict", err)
	}
	items, _ := runs.ListByWorkspaceID(ctx, workspaceID)
	if len(items) != 1 || items[0].State != common.RunStatePending || items[0].WorkspaceRunGeneration != created.WorkspaceRunGeneration {
		t.Fatalf("different request mutated pending activation: %+v", items)
	}
}

func TestRunConfigureRecoversPendingActivationBeforeRuntimeInventory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	workspaceID := common.WorkspaceID("ws-configure-recovery")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	bootstrap := restartTestBootstrap(t, workspaceID)
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-configure-recovery", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	}
	creatorRuns := filerepo.NewRunRepository(path)
	creator := &Biz{runs: creatorRuns}
	created, err := creator.createWorkspaceExecutionReplacement(ctx, replacementIntentFromCommand(command), "")
	if err != nil || created.State != common.RunStatePending {
		t.Fatalf("persist create-before-activation cut = %+v, err=%v", created, err)
	}

	hub := magicevent.NewHub(32)
	owner := New()
	if err := owner.Configure(runBizTestDependencies(filerepo.NewRunRepository(path), nil, nil, hub, nil)); err != nil {
		t.Fatalf("fresh owner Configure recovery: %v", err)
	}
	t.Cleanup(func() {
		_ = owner.Stop(context.Background())
		hub.Terminate(context.Background())
	})
	// Configure installs this read contract only after pending activation CAS.
	response := hub.Send(magicevent.NewEventWithContext(
		runevents.TopicRunCommandRuntimeRecoveryInventory, "kernel/orchestrator", runevents.CommandDestination,
		magicevent.NewHeader(), context.Background(), runevents.QueryRuntimeRecoveryInventoryCommand{Limit: 10},
	))
	data, _ := response.Get()
	inventory, ok := data.(runevents.QueryRuntimeRecoveryInventoryResult)
	if !ok || len(inventory.Items) != 1 || inventory.Items[0].RunID != created.ID || inventory.Items[0].State != common.RunStateActive {
		t.Fatalf("post-recovery Setup inventory = %#v", data)
	}
	stored, err := filerepo.NewRunRepository(path).GetByWorkspaceID(ctx, workspaceID, created.ID)
	if err != nil || stored.State != common.RunStateActive || stored.WorkspaceRunGeneration != created.WorkspaceRunGeneration {
		t.Fatalf("recovered Run = %+v, err=%v", stored, err)
	}
	revision := stored.Revision

	// A second fresh owner observes the already-active record and performs no
	// additional transition or generation allocation.
	secondHub := magicevent.NewHub(16)
	second := New()
	if err := second.Configure(runBizTestDependencies(filerepo.NewRunRepository(path), nil, nil, secondHub, nil)); err != nil {
		t.Fatalf("second fresh owner Configure: %v", err)
	}
	if err := second.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	secondHub.Terminate(context.Background())
	items, err := filerepo.NewRunRepository(path).ListByWorkspaceID(ctx, workspaceID)
	if err != nil || len(items) != 1 || items[0].Revision != revision || items[0].WorkspaceRunGeneration != created.WorkspaceRunGeneration {
		t.Fatalf("duplicate startup recovery = %+v, err=%v", items, err)
	}
}

func TestRunConfigureValidatesAllPendingActivationsBeforeAnyCAS(t *testing.T) {
	runs := memory.NewRunRepository()
	createPending := func(workspaceID common.WorkspaceID, requestID string) *runmodel.Run {
		t.Helper()
		bootstrap := restartTestBootstrap(t, workspaceID)
		command := runevents.WorkspaceExecutionIntentCommand{
			WorkspaceID: workspaceID, RequestID: requestID, Kind: runtimecontract.RuntimeExecutionIntentRestart,
			GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
		}
		created, err := (&Biz{runs: runs}).createWorkspaceExecutionReplacement(common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID), replacementIntentFromCommand(command), "")
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	valid := createPending("ws-validation-a", "restart-valid")
	malformed := createPending("ws-validation-b", "restart-malformed")
	storedMalformed, err := runs.GetByWorkspaceID(context.Background(), malformed.WorkspaceID, malformed.ID)
	if err != nil {
		t.Fatal(err)
	}
	storedMalformed.StartupInputHash = "corrupt-startup-input"
	if err := runs.CompareAndSwap(context.Background(), storedMalformed, storedMalformed.Revision); err != nil {
		t.Fatal(err)
	}

	owner := New()
	hub := magicevent.NewHub(16)
	defer hub.Terminate(context.Background())
	if err := owner.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("Configure malformed inventory err=%v, want conflict", err)
	}
	unchanged, err := runs.GetByWorkspaceID(context.Background(), valid.WorkspaceID, valid.ID)
	if err != nil || unchanged.State != common.RunStatePending || unchanged.Revision != valid.Revision {
		t.Fatalf("valid earlier item was partially activated: %+v, err=%v", unchanged, err)
	}
}

func TestRunConfigureRejectsMultipleCurrentRunsBeforeAnyCAS(t *testing.T) {
	base := memory.NewRunRepository()
	workspaceID := common.WorkspaceID("ws-multiple-current")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	bootstrap := restartTestBootstrap(t, workspaceID)
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-one", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	}
	created, err := (&Biz{runs: base}).createWorkspaceExecutionReplacement(ctx, replacementIntentFromCommand(command), "")
	if err != nil {
		t.Fatal(err)
	}
	second := runmodel.CloneRun(created)
	second.ID = "run-corrupt-second-current"
	second.WorkspaceRunGeneration++
	second.ActivationRequestID = "restart-two"
	repo := &fixedRunInventoryRepository{RunRepository: base, items: []*runmodel.Run{created, second}}
	owner := New()
	hub := magicevent.NewHub(16)
	defer hub.Terminate(context.Background())
	if err := owner.Configure(runBizTestDependencies(repo, nil, nil, hub, nil)); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("Configure multiple current Runs err=%v, want conflict", err)
	}
	unchanged, err := base.GetByWorkspaceID(ctx, workspaceID, created.ID)
	if err != nil || unchanged.State != common.RunStatePending || unchanged.Revision != created.Revision {
		t.Fatalf("multiple-current validation partially activated Run: %+v, err=%v", unchanged, err)
	}
}

func TestRunConfigureScopesPendingReplacementPredecessorByWorkspace(t *testing.T) {
	predecessor, successor, _ := pendingReplacementCutInventory(t, "ws-a-replacement")
	colliding := &runmodel.Run{
		ID: runmodel.WorkspaceRunID(1), WorkspaceID: "ws-z-colliding",
		WorkspaceRunGeneration: 1, State: common.RunStateActive,
	}
	for _, test := range []struct {
		name  string
		items []*runmodel.Run
	}{
		{name: "colliding run follows predecessor", items: []*runmodel.Run{predecessor, successor, colliding}},
		{name: "colliding run precedes predecessor", items: []*runmodel.Run{colliding, successor, predecessor}},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &fixedRunInventoryRepository{RunRepository: memory.NewRunRepository(), items: test.items}
			hub := magicevent.NewHub(16)
			defer hub.Terminate(context.Background())
			owner := New()
			if err := owner.Configure(runBizTestDependencies(repo, nil, nil, hub, nil)); err != nil {
				t.Fatalf("Configure same RunID across Workspaces: %v", err)
			}
			if repo.casCalls != 0 {
				t.Fatalf("Configure mutated linked successor before predecessor recovery: CAS calls=%d", repo.casCalls)
			}
		})
	}
}

func TestRunConfigureRejectsNonCanonicalPendingReplacementCoordinatesBeforeAnyCAS(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*runmodel.Run)
	}{
		{name: "generation skips predecessor sequence", mutate: func(item *runmodel.Run) {
			item.WorkspaceRunGeneration++
			item.ID = runmodel.WorkspaceRunID(item.WorkspaceRunGeneration)
		}},
		{name: "ID does not derive from generation", mutate: func(item *runmodel.Run) {
			item.ID = "run-corrupt-successor"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			predecessor, successor, _ := pendingReplacementCutInventory(t, "ws-corrupt-replacement")
			test.mutate(successor)
			repo := &fixedRunInventoryRepository{
				RunRepository: memory.NewRunRepository(),
				items:         []*runmodel.Run{successor, predecessor},
			}
			hub := magicevent.NewHub(16)
			defer hub.Terminate(context.Background())
			owner := New()
			if err := owner.Configure(runBizTestDependencies(repo, nil, nil, hub, nil)); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("Configure corrupt pending successor err=%v, want conflict", err)
			}
			if repo.casCalls != 0 {
				t.Fatalf("corrupt inventory caused partial CAS before rejection: %d", repo.casCalls)
			}
		})
	}
}

func TestRunConfigureRejectsNonCanonicalRootActivationBeforeAnyCAS(t *testing.T) {
	workspaceID := common.WorkspaceID("ws-corrupt-root-activation")
	bootstrap := restartTestBootstrap(t, workspaceID)
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-corrupt-root", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, StartupInputHash: bootstrap.Definition.StartupInputHash,
		Bootstrap: &bootstrap,
	}.Normalized()
	base := memory.NewRunRepository()
	created, err := (&Biz{runs: base}).createWorkspaceExecutionReplacement(
		common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID), replacementIntentFromCommand(command), "",
	)
	if err != nil {
		t.Fatalf("create root activation cut: %v", err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*runmodel.Run)
	}{
		{name: "generation drift", mutate: func(item *runmodel.Run) { item.WorkspaceRunGeneration++ }},
		{name: "ID drift", mutate: func(item *runmodel.Run) { item.ID = "run-corrupt-root" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := runmodel.CloneRun(created)
			test.mutate(item)
			repo := &fixedRunInventoryRepository{RunRepository: memory.NewRunRepository(), items: []*runmodel.Run{item}}
			hub := magicevent.NewHub(16)
			defer hub.Terminate(context.Background())
			owner := New()
			if err := owner.Configure(runBizTestDependencies(repo, nil, nil, hub, nil)); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("Configure non-canonical root activation err=%v, want conflict", err)
			}
			if repo.casCalls != 0 {
				t.Fatalf("non-canonical root activation caused partial CAS: %d", repo.casCalls)
			}
		})
	}
}

func TestRunConfigureRejectsRootPendingActivationWithoutRequestBeforeAnyCASOrSM4(t *testing.T) {
	workspaceID := common.WorkspaceID("ws-root-missing-request")
	bootstrap := restartTestBootstrap(t, workspaceID)
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-root-missing-request", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, StartupInputHash: bootstrap.Definition.StartupInputHash,
		Bootstrap: &bootstrap,
	}.Normalized()
	base := memory.NewRunRepository()
	created, err := (&Biz{runs: base}).createWorkspaceExecutionReplacement(
		common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID), replacementIntentFromCommand(command), "",
	)
	if err != nil {
		t.Fatalf("create root activation cut: %v", err)
	}
	created.ActivationRequestID = ""
	repo := &fixedRunInventoryRepository{RunRepository: memory.NewRunRepository(), items: []*runmodel.Run{created}}
	hub := magicevent.NewHub(16)
	defer hub.Terminate(context.Background())
	owner := New()
	if err := owner.Configure(runBizTestDependencies(repo, nil, nil, hub, nil)); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("Configure root activation without request err=%v, want conflict", err)
	}
	if repo.casCalls != 0 {
		t.Fatalf("root activation without request caused partial CAS: %d", repo.casCalls)
	}
	inventory := buildRuntimeRecoveryInventory([]*runmodel.Run{created}, runevents.QueryRuntimeRecoveryInventoryCommand{Limit: 10})
	if len(inventory.Items) != 0 {
		t.Fatalf("corrupt root pending activation leaked into SM-4 inventory: %+v", inventory.Items)
	}
}

func TestRunConfigureRejectsIncompletePendingReplacementBeforeAnyCAS(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*runmodel.Run)
	}{
		{name: "missing activation request", mutate: func(item *runmodel.Run) { item.ActivationRequestID = "" }},
		{name: "missing predecessor Run", mutate: func(item *runmodel.Run) { item.Lineage.PredecessorRunID = "" }},
		{name: "missing predecessor Result", mutate: func(item *runmodel.Run) { item.Lineage.PredecessorResultID = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			predecessor, successor, _ := pendingReplacementCutInventory(t, "ws-incomplete-replacement")
			test.mutate(successor)
			repo := &fixedRunInventoryRepository{
				RunRepository: memory.NewRunRepository(),
				items:         []*runmodel.Run{successor, predecessor},
			}
			hub := magicevent.NewHub(16)
			defer hub.Terminate(context.Background())
			owner := New()
			if err := owner.Configure(runBizTestDependencies(repo, nil, nil, hub, nil)); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("Configure incomplete pending successor err=%v, want conflict", err)
			}
			if repo.casCalls != 0 {
				t.Fatalf("incomplete pending successor caused partial CAS: %d", repo.casCalls)
			}
		})
	}
}

func TestRunConfigureRetainsExhaustedPendingReplacementForOwnerRecovery(t *testing.T) {
	for _, test := range []struct {
		name          string
		lineageSealed bool
	}{
		{name: "successor durable before predecessor lineage CAS"},
		{name: "predecessor lineage sealed before successor activation", lineageSealed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			predecessor, successor, command := pendingReplacementCutInventory(t, "ws-exhausted-replacement")
			intent := predecessor.ReplacementIntent
			intent.Recovery.State = runmodel.ReplacementRecoveryExhausted
			intent.Recovery.Attempt = intent.Recovery.MaxAttempts
			intent.Recovery.DueAt = ""
			intent.Recovery.LastError = "successor materialization retry budget exhausted"
			if test.lineageSealed {
				intent.State = runmodel.ReplacementIntentSuccessorCreated
				intent.SuccessorRunID = successor.ID
				predecessor.Lineage.SuccessorRunID = successor.ID
				predecessor.Lineage.LineageState = runmodel.RunLineageStateSuperseded
			}
			if !intent.ValidFor(predecessor) {
				t.Fatalf("exhausted replacement fixture is invalid: %+v", intent)
			}
			ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), command.WorkspaceID)
			runs := memory.NewRunRepository()
			// The repository allocates and persists the canonical generation while
			// retaining the fixture's deterministic Run IDs.
			predecessor.WorkspaceRunGeneration = 0
			successor.WorkspaceRunGeneration = 0
			if err := runs.Create(ctx, predecessor); err != nil {
				t.Fatalf("persist exhausted predecessor: %v", err)
			}
			if err := runs.Create(ctx, successor); err != nil {
				t.Fatalf("persist exhausted linked child: %v", err)
			}
			hub := magicevent.NewHub(16)
			background := magictask.NewBackgroundRoutine(8)
			owner := New()
			if err := owner.Configure(runBizTestDependencies(runs, nil, nil, hub, background)); err != nil {
				t.Fatalf("Configure exhausted durable cut: %v", err)
			}
			if err := owner.Start(); err != nil {
				t.Fatalf("Start exhausted durable cut: %v", err)
			}
			t.Cleanup(func() {
				_ = owner.Stop(context.Background())
				background.Shutdown(context.Background())
				hub.Terminate(context.Background())
			})
			owner.replacementRecoveryMu.Lock()
			_, wakeupMounted := owner.replacementRecoveryTasks[replacementRecoveryTaskKey(predecessor.WorkspaceID, predecessor.ID)]
			owner.replacementRecoveryMu.Unlock()
			if wakeupMounted {
				t.Fatal("exhausted replacement lease mounted another process-local recovery attempt")
			}
			storedChild, err := runs.GetByWorkspaceID(ctx, successor.WorkspaceID, successor.ID)
			if err != nil || storedChild.State != common.RunStatePending || storedChild.Revision != successor.Revision {
				t.Fatalf("Configure/Start activated exhausted linked child: %+v err=%v", storedChild, err)
			}
			storedPredecessor, err := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
			if err != nil || storedPredecessor.Revision != predecessor.Revision {
				t.Fatalf("Configure/Start rewrote exhausted predecessor: %+v err=%v", storedPredecessor, err)
			}

			result, err := owner.restartWorkspaceExecutionIntent(ctx, command)
			if err != nil || result.RunID != successor.ID ||
				result.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending ||
				result.Reason != runtimecontract.RuntimeExecutionIntentReasonDuplicateRestart {
				t.Fatalf("exact exhausted replacement replay result=%+v err=%v", result, err)
			}
			afterChild, childErr := runs.GetByWorkspaceID(ctx, successor.WorkspaceID, successor.ID)
			afterPredecessor, predecessorErr := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
			if childErr != nil || predecessorErr != nil || afterChild.Revision != storedChild.Revision || afterPredecessor.Revision != storedPredecessor.Revision {
				t.Fatalf("exact exhausted replay mutated owner state: child=%+v predecessor=%+v errors=%v,%v", afterChild, afterPredecessor, childErr, predecessorErr)
			}
		})
	}
}

func TestWorkspaceExecutionRestartFindsPendingReplacementAcrossRepositoryOrders(t *testing.T) {
	predecessor, successor, command := pendingReplacementCutInventory(t, "ws-replacement-order")
	for _, test := range []struct {
		name  string
		items []*runmodel.Run
	}{
		{name: "predecessor first", items: []*runmodel.Run{predecessor, successor}},
		{name: "successor first", items: []*runmodel.Run{successor, predecessor}},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := &fixedRunInventoryRepository{RunRepository: memory.NewRunRepository(), items: test.items}
			owner := &Biz{runs: repo}
			ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), command.WorkspaceID)
			result, err := owner.restartWorkspaceExecutionIntent(ctx, command)
			if err != nil || result.RunID != successor.ID ||
				result.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending ||
				result.Reason != runtimecontract.RuntimeExecutionIntentReasonDuplicateRestart {
				t.Fatalf("exact replacement replay result=%+v err=%v", result, err)
			}
			if repo.casCalls != 0 {
				t.Fatalf("exact linked-successor replay activated child: CAS calls=%d", repo.casCalls)
			}
		})
	}
}

func pendingReplacementCutInventory(t *testing.T, workspaceID common.WorkspaceID) (*runmodel.Run, *runmodel.Run, runevents.WorkspaceExecutionIntentCommand) {
	t.Helper()
	bootstrap := restartTestBootstrap(t, workspaceID)
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-pending-replacement", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: bootstrap.Definition.GoalID, DoDID: bootstrap.Definition.DoDID,
		DefinitionRevision: bootstrap.Definition.Revision, StartupInputHash: bootstrap.Definition.StartupInputHash,
		Bootstrap: &bootstrap,
	}.Normalized()
	predecessorID := runmodel.WorkspaceRunID(1)
	terminalID := "terminal-pending-replacement"
	resultID := common.ResultID(string(workspaceID) + "/" + string(predecessorID) + "/result/dod-assessment")
	intent := replacementIntentFromCommand(command)
	intent.State = runmodel.ReplacementIntentTerminationAcknowledged
	intent.TerminalDeliveryID = terminalID
	intent.RuntimeStateRevision = 9
	intent.Recovery = newReplacementRecoveryLease(intent, runmodel.ReplacementRecoverySuccessorMaterialization, 1, "2026-08-25T00:00:00Z")
	intent.Recovery.State = runmodel.ReplacementRecoveryRunning
	intent.Recovery.DueAt = ""
	predecessor := &runmodel.Run{
		ID: predecessorID, WorkspaceID: workspaceID, WorkspaceRunGeneration: 1,
		GoalID: "goal-predecessor", DoDID: "dod-predecessor", DefinitionRevision: "definition-predecessor", StartupInputHash: "startup-predecessor",
		State:   common.RunStateSuperseded,
		Lineage: runmodel.RunLineage{LineageState: runmodel.RunLineageStateActive},
		TerminalDelivery: &runtimecontract.RuntimeTerminalDeliveryIdentity{
			WorkspaceID: workspaceID, RunID: predecessorID, TerminalDeliveryID: terminalID,
		},
		TerminalResultID:  resultID,
		ReplacementIntent: &intent,
	}
	successorGeneration := predecessor.WorkspaceRunGeneration + 1
	successor := &runmodel.Run{
		ID: runmodel.WorkspaceRunID(successorGeneration), WorkspaceID: workspaceID, WorkspaceRunGeneration: successorGeneration,
		GoalID: intent.GoalID, DoDID: intent.DoDID, DefinitionRevision: intent.DefinitionRevision, StartupInputHash: intent.StartupInputHash,
		InitialStepKind: llmcommon.StepKindWorkspaceExecution, RuntimeBootstrap: intent.Bootstrap,
		ActivationRequestID: intent.RequestID, ReconciliationScope: intent.ReconciliationScope,
		State: common.RunStatePending,
		Lineage: runmodel.RunLineage{
			PredecessorRunID: predecessor.ID, PredecessorResultID: predecessor.TerminalResultID,
			LineageState: runmodel.RunLineageStateActive,
		},
	}
	if !intent.ValidFor(predecessor) {
		t.Fatal("pending replacement test fixture has invalid predecessor intent")
	}
	if err := validatePendingWorkspaceActivation(successor); err != nil {
		t.Fatalf("pending replacement test fixture has invalid successor activation: %v", err)
	}
	return predecessor, successor, command
}

func TestReplacementMaterializationSerializesDifferentRestartAndKeepsOneCurrentRun(t *testing.T) {
	base := memory.NewRunRepository()
	blocking := &blockingNextWorkspaceRunRepository{RunRepository: base, entered: make(chan struct{}), release: make(chan struct{})}
	biz := &Biz{runs: blocking}
	workspaceID := common.WorkspaceID("ws-materialize-race")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	bootstrap := restartTestBootstrap(t, workspaceID)
	oldCommand := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: workspaceID, RequestID: "restart-old", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	}
	intent := replacementIntentFromCommand(oldCommand)
	intent.State = runmodel.ReplacementIntentTerminationAcknowledged
	intent.TerminalDeliveryID = "terminal-old"
	intent.RuntimeStateRevision = 3
	intent.Recovery = newReplacementRecoveryLease(intent, runmodel.ReplacementRecoverySuccessorMaterialization, 1, "2026-08-25T00:00:00Z")
	intent.Recovery.State = runmodel.ReplacementRecoveryRunning
	intent.Recovery.DueAt = ""
	terminal := runtimecontract.RuntimeTerminalDeliveryIdentity{WorkspaceID: workspaceID, RunID: "historical-predecessor", TerminalDeliveryID: intent.TerminalDeliveryID}
	predecessor := &runmodel.Run{
		ID: "historical-predecessor", WorkspaceID: workspaceID, State: common.RunStateSuperseded,
		GoalID: "goal-old", DoDID: "dod-old", DefinitionRevision: "def-old", StartupInputHash: "startup-old",
		Lineage: runmodel.RunLineage{LineageState: "superseded"}, TerminalDelivery: &terminal,
		TerminalResultID: common.ResultID(string(workspaceID) + "/historical-predecessor/result/dod-assessment"), ReplacementIntent: &intent,
	}
	if err := base.Create(ctx, predecessor); err != nil {
		t.Fatal(err)
	}
	materialized := make(chan error, 1)
	go func() {
		_, err := biz.materializeReplacementAfterTerminalDelivery(ctx, predecessor, terminal.TerminalDeliveryID)
		materialized <- err
	}()
	<-blocking.entered
	newCommand := oldCommand
	newCommand.RequestID = "restart-new"
	restarted := make(chan error, 1)
	go func() {
		_, err := biz.restartWorkspaceExecutionIntent(ctx, newCommand)
		restarted <- err
	}()
	close(blocking.release)
	if err := <-materialized; err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if err := <-restarted; err != nil {
		t.Fatalf("serialized restart: %v", err)
	}
	items, err := base.ListByWorkspaceID(ctx, workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	current := 0
	for _, item := range items {
		if !runStateIsTerminal(item.State) {
			current++
		}
	}
	if current != 1 {
		t.Fatalf("materialize/restart race persisted %d current Runs: %+v", current, items)
	}
}

func TestWorkspaceExecutionRestartRejectsInvalidPersistedDuplicateIntent(t *testing.T) {
	runs := memory.NewRunRepository()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	biz := New()
	if err := biz.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); err != nil {
		t.Fatal(err)
	}
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-invalid-intent")
	bootstrap := restartTestBootstrap(t, "ws-invalid-intent")
	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: "ws-invalid-intent", RequestID: "restart-invalid", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test",
		Bootstrap: &bootstrap,
	}
	predecessor := &runmodel.Run{
		ID: "run-001", WorkspaceID: command.WorkspaceID, DefinitionRevision: "def-old", StartupInputHash: "startup-old",
		State: common.RunStateBlockedOnDecision, BlockingTicketID: "runtime-definition-clarification:ticket-invalid",
	}
	invalid := replacementIntentForPredecessor(replacementIntentFromCommand(command), predecessor)
	invalid.State = runmodel.ReplacementIntentClarificationResolutionBound
	invalid.ClarificationResolutionID = "resolution-without-binding"
	predecessor.ReplacementIntent = &invalid
	if err := runs.Create(ctx, predecessor); err != nil {
		t.Fatal(err)
	}
	if _, err := biz.restartWorkspaceExecutionIntent(ctx, command); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("invalid persisted duplicate intent err=%v, want conflict", err)
	}
}

func TestWorkspaceExecutionRestartRequestIDBindsSealedPayload(t *testing.T) {
	biz, runs, hub := newLifecycleTestBiz(t)
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-1")
	bootstrap := restartTestBootstrap(t, "ws-1")
	existing := &runmodel.Run{
		ID: "run-001", WorkspaceID: "ws-1", GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test",
		RuntimeBootstrap: &bootstrap, ActivationRequestID: "restart-1", ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
		State: common.RunStateActive,
	}
	if err := runs.Create(ctx, existing); err != nil {
		t.Fatal(err)
	}
	cmd := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: "ws-1", RequestID: "restart-1", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	}
	continuations := make(chan runevents.RunContinuationRequestedData, 1)
	observer := magicevent.NewSimpleObserver(runevents.NotificationDestination, hub)
	observer.Subscribe(runevents.TopicRunContinuationRequested, func(event magicevent.Event, result magicevent.Result) {
		if data, ok := event.Data().(runevents.RunContinuationRequestedData); ok {
			continuations <- data
		}
		if result != nil {
			result.Set(nil, nil)
		}
	})
	t.Cleanup(func() { observer.Unsubscribe(runevents.TopicRunContinuationRequested) })
	duplicate, err := biz.restartWorkspaceExecutionIntent(ctx, cmd)
	if err != nil || duplicate.Outcome != runtimecontract.RuntimeExecutionIntentReconciliationRequested || duplicate.Reason != runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted || duplicate.RunID != existing.ID {
		t.Fatalf("matching duplicate=%+v err=%v", duplicate, err)
	}
	select {
	case continuation := <-continuations:
		if continuation.WorkspaceID != existing.WorkspaceID || continuation.RunID != existing.ID || continuation.RequestID == "" {
			t.Fatalf("restart replay continuation = %+v", continuation)
		}
	case <-time.After(time.Second):
		t.Fatal("active restart replay did not republish a typed continuation fact")
	}
	for _, test := range []struct {
		name   string
		mutate func(*runevents.WorkspaceExecutionIntentCommand)
	}{
		{name: "goal", mutate: func(value *runevents.WorkspaceExecutionIntentCommand) { value.GoalID = "goal-other" }},
		{name: "dod", mutate: func(value *runevents.WorkspaceExecutionIntentCommand) { value.DoDID = "dod-other" }},
		{name: "definition revision", mutate: func(value *runevents.WorkspaceExecutionIntentCommand) { value.DefinitionRevision = "def-other" }},
		{name: "bootstrap", mutate: func(value *runevents.WorkspaceExecutionIntentCommand) {
			changed := value.Bootstrap.Clone()
			changed.Activation.ProviderSelection.Target.ModelID = "different-model"
			value.Bootstrap = &changed
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed := cmd
			bootstrapCopy := cmd.Bootstrap.Clone()
			changed.Bootstrap = &bootstrapCopy
			test.mutate(&changed)
			if _, err := biz.restartWorkspaceExecutionIntent(ctx, changed); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("reused request with changed %s err=%v, want conflict", test.name, err)
			}
		})
	}
}

func TestWorkspaceExecutionDefinitionClarificationBindsPersistedIntentAndReplays(t *testing.T) {
	runs := memory.NewRunRepository()
	hub := magicevent.NewHub(16)
	biz := New()
	if err := biz.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); err != nil {
		t.Fatal(err)
	}
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-1")
	predecessor := &runmodel.Run{
		ID: "run-001", WorkspaceID: "ws-1", GoalID: "goal-old", DoDID: "dod-old", DefinitionRevision: "def-old",
		StartupInputHash: "startup-old", State: common.RunStateBlockedOnDecision,
		BlockingTicketID: "runtime-definition-clarification:ticket-1",
	}
	if err := runs.Create(ctx, predecessor); err != nil {
		t.Fatal(err)
	}

	resolutionCalls := 0
	observer := magicevent.NewSimpleObserver(governanceevents.CommandDestination, hub)
	observer.Subscribe(governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement, func(event magicevent.Event, result magicevent.Result) {
		resolutionCalls++
		cmd, ok := event.Data().(governanceevents.ResolveRuntimeDefinitionClarificationByReplacementCommand)
		if !ok {
			result.Set(nil, nil)
			return
		}
		resolutionID := governanceevents.StableDefinitionClarificationResolutionID(cmd.TicketID, cmd.ReplacementIntentHash)
		result.Set(governanceevents.ResolveRuntimeDefinitionClarificationByReplacementResult{
			TicketID: cmd.TicketID, WorkspaceID: cmd.WorkspaceID, PredecessorRunID: cmd.PredecessorRunID,
			ReplacementIntentID: cmd.ReplacementIntentID, ResolutionID: resolutionID,
			ResolutionType: governanceevents.DefinitionClarificationResolutionReplacementBound,
			Disposition:    governanceevents.DefinitionClarificationResolved, ConflictKind: governanceevents.RuntimeDefinitionClarificationNoConflict,
			ResolutionBindingHash: cmd.BindingHash(resolutionID, governanceevents.DefinitionClarificationResolved, governanceevents.RuntimeDefinitionClarificationNoConflict, "", ""),
		}, nil)
	})
	t.Cleanup(func() { observer.Unsubscribe(governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement) })

	bootstrap := restartTestBootstrap(t, "ws-1")
	cmd := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: "ws-1", RequestID: "restart-1", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	}
	admission, err := biz.restartWorkspaceExecutionIntent(ctx, cmd)
	if err != nil || admission.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending || admission.RunID != predecessor.ID {
		t.Fatalf("clarification restart admission=%+v err=%v", admission, err)
	}
	pending, err := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := biz.driveReplacementRecoveryGeneration(predecessor.WorkspaceID, predecessor.ID, pending.ReplacementIntent.Recovery.Generation); err != nil {
		t.Fatalf("drive clarification recovery: %v", err)
	}
	stored, err := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ReplacementIntent == nil || stored.ReplacementIntent.State != runmodel.ReplacementIntentClarificationResolutionBound || stored.ReplacementIntent.ClarificationResolutionID == "" {
		t.Fatalf("clarification intent was not durably bound: %+v", stored.ReplacementIntent)
	}
	duplicate, err := biz.restartWorkspaceExecutionIntent(ctx, cmd)
	if err != nil || duplicate.Reason != runtimecontract.RuntimeExecutionIntentReasonDuplicateRestart || duplicate.RunID != predecessor.ID {
		t.Fatalf("clarification duplicate=%+v err=%v", duplicate, err)
	}
	if resolutionCalls != 1 {
		t.Fatalf("bound duplicate submitted %d Decision resolutions, want 1", resolutionCalls)
	}
}

func TestWorkspaceExecutionDefinitionClarificationRequiresRevisedSealedInput(t *testing.T) {
	for _, testCase := range []struct {
		name               string
		definitionRevision string
		startupInputHash   string
	}{
		{name: "same definition and startup input", definitionRevision: "def-1", startupInputHash: "startup-input-test"},
		{name: "only definition revision changed", definitionRevision: "def-2", startupInputHash: "startup-input-test"},
		{name: "only startup input hash changed", definitionRevision: "def-1", startupInputHash: "startup-input-new"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runs := memory.NewRunRepository()
			hub := magicevent.NewHub(16)
			t.Cleanup(func() { hub.Terminate(context.Background()) })
			biz := New()
			if err := biz.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); err != nil {
				t.Fatal(err)
			}
			ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-revision-required")
			predecessorBootstrap := restartTestBootstrapWithDefinition(t, "ws-revision-required", "def-1", "startup-input-test")
			predecessor := &runmodel.Run{
				ID: "run-001", WorkspaceID: "ws-revision-required", GoalID: "goal-1", DoDID: "dod-1",
				DefinitionRevision: "def-1", StartupInputHash: "startup-input-test", RuntimeBootstrap: &predecessorBootstrap,
				State: common.RunStateBlockedOnDecision, BlockingTicketID: "runtime-definition-clarification:ticket-revision-required",
			}
			if err := runs.Create(ctx, predecessor); err != nil {
				t.Fatal(err)
			}
			before, err := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
			if err != nil {
				t.Fatal(err)
			}

			bootstrap := restartTestBootstrapWithDefinition(t, predecessor.WorkspaceID, testCase.definitionRevision, testCase.startupInputHash)
			command := runevents.WorkspaceExecutionIntentCommand{
				WorkspaceID: predecessor.WorkspaceID, RequestID: "restart-revision-required", Kind: runtimecontract.RuntimeExecutionIntentRestart,
				GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: testCase.definitionRevision,
				StartupInputHash: testCase.startupInputHash, Bootstrap: &bootstrap,
			}
			event := magicevent.NewEventWithContext(
				runevents.TopicRunCommandWorkspaceExecutionIntent,
				workspaceExecutionIntentRunSource,
				runevents.CommandDestination,
				magicevent.NewHeader(),
				ctx,
				command,
			)
			for attempt := 1; attempt <= 2; attempt++ {
				admission, err := biz.executeWorkspaceExecutionIntent(event)
				if err != nil {
					t.Fatalf("clarification restart attempt %d returned error: %v", attempt, err)
				}
				if admission.RunID != predecessor.ID ||
					admission.Outcome != runtimecontract.RuntimeExecutionIntentGovernanceRequired ||
					admission.Reason != runtimecontract.RuntimeExecutionIntentReasonDefinitionClarificationPending {
					t.Fatalf("clarification restart attempt %d admission = %+v", attempt, admission)
				}
			}

			after, err := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
			if err != nil {
				t.Fatal(err)
			}
			if after.Revision != before.Revision || after.ReplacementIntent != nil {
				t.Fatalf("rejected clarification restart mutated predecessor: before=%+v after=%+v", before, after)
			}
			items, err := runs.ListByWorkspaceID(ctx, predecessor.WorkspaceID)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 || items[0].ID != predecessor.ID {
				t.Fatalf("rejected clarification restart created a successor: %+v", items)
			}
		})
	}
}

func TestRuntimeClarificationRejectsForgedConflictBindingWithoutStateAdvance(t *testing.T) {
	runs := memory.NewRunRepository()
	hub := magicevent.NewHub(16)
	biz := New()
	if err := biz.Configure(runBizTestDependencies(runs, nil, nil, hub, nil)); err != nil {
		t.Fatal(err)
	}
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-1")
	bootstrap := restartTestBootstrap(t, "ws-1")
	predecessor := &runmodel.Run{
		ID: "run-001", WorkspaceID: "ws-1", DefinitionRevision: "def-old", StartupInputHash: "startup-old",
		State: common.RunStateBlockedOnDecision, BlockingTicketID: "runtime-definition-clarification:ticket-1",
	}
	requested := replacementIntentFromCommand(runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: "ws-1", RequestID: "restart-1", GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1",
		StartupInputHash: "startup-input-test", Bootstrap: &bootstrap,
	})
	requested = replacementIntentForPredecessor(requested, predecessor)
	requested.State = runmodel.ReplacementIntentPendingClarificationResolution
	requested.Recovery = newReplacementRecoveryLease(requested, runmodel.ReplacementRecoveryClarificationResolution, 1, time.Now().UTC().Format(time.RFC3339Nano))
	predecessor.ReplacementIntent = &requested
	if err := runs.Create(ctx, predecessor); err != nil {
		t.Fatal(err)
	}

	exact := false
	observer := magicevent.NewSimpleObserver(governanceevents.CommandDestination, hub)
	observer.Subscribe(governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement, func(event magicevent.Event, result magicevent.Result) {
		cmd := event.Data().(governanceevents.ResolveRuntimeDefinitionClarificationByReplacementCommand)
		bindingHash := "forged"
		if exact {
			bindingHash = cmd.BindingHash("", governanceevents.DefinitionClarificationStale, governanceevents.RuntimeDefinitionClarificationScopeMismatch, "", "")
		}
		result.Set(governanceevents.ResolveRuntimeDefinitionClarificationByReplacementResult{
			TicketID: cmd.TicketID, WorkspaceID: cmd.WorkspaceID, PredecessorRunID: cmd.PredecessorRunID,
			ReplacementIntentID: cmd.ReplacementIntentID, ResolutionType: governanceevents.DefinitionClarificationResolutionReplacementBound,
			Disposition: governanceevents.DefinitionClarificationStale, ConflictKind: governanceevents.RuntimeDefinitionClarificationScopeMismatch,
			ResolutionBindingHash: bindingHash,
		}, nil)
	})
	t.Cleanup(func() { observer.Unsubscribe(governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement) })

	if err := biz.bindRuntimeClarificationReplacement(ctx, predecessor); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("forged conflict binding err=%v, want conflict", err)
	}
	stored, err := runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
	if err != nil || stored.ReplacementIntent.State != runmodel.ReplacementIntentPendingClarificationResolution {
		t.Fatalf("forged binding advanced intent: %+v err=%v", stored.ReplacementIntent, err)
	}
	exact = true
	time.Sleep(replacementRecoveryInitialBackoff + 10*time.Millisecond)
	stored, err = runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := biz.bindRuntimeClarificationReplacement(ctx, stored); err != nil {
		t.Fatalf("exact owner-adjudicated scope mismatch was not persisted: %v", err)
	}
	stored, err = runs.GetByWorkspaceID(ctx, predecessor.WorkspaceID, predecessor.ID)
	if err != nil || stored.ReplacementIntent.State != runmodel.ReplacementIntentClarificationResolutionRejected {
		t.Fatalf("exact scope mismatch did not reject intent: %+v err=%v", stored.ReplacementIntent, err)
	}
}

func TestWorkspaceExecutionResumeRetainsCurrentRunOpaqueCWILedger(t *testing.T) {
	biz, runs, hub := newLifecycleTestBiz(t)
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-1")
	bootstrap := restartTestBootstrap(t, "ws-1")
	state := runtimecontract.RuntimeStateRecord{
		StateRevision: 17,
		// Run treats aggregate contents as opaque. This marker represents a
		// current-run canonical CWI ledger that only Orchestrator may interpret.
		ProcessedEventIDs: []string{"cwi-ledger/settled/cwi-1"},
	}
	run := &runmodel.Run{
		ID: "run-1", WorkspaceID: "ws-1", GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test",
		State: common.RunStateActive, RuntimeBootstrap: &bootstrap, RuntimeState: &state,
		ReconciliationScope: runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
	}
	if err := runs.Create(ctx, run); err != nil {
		t.Fatal(err)
	}

	continuations := make(chan runevents.RunContinuationRequestedData, 1)
	observer := magicevent.NewSimpleObserver(runevents.NotificationDestination, hub)
	observer.Subscribe(runevents.TopicRunContinuationRequested, func(event magicevent.Event, result magicevent.Result) {
		data, ok := event.Data().(runevents.RunContinuationRequestedData)
		if ok {
			continuations <- data
		}
		if result != nil {
			result.Set(nil, nil)
		}
	})
	t.Cleanup(func() { observer.Unsubscribe(runevents.TopicRunContinuationRequested) })

	command := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: "ws-1", RunID: "run-1", RequestID: "resume-current-run",
		Kind:   runtimecontract.RuntimeExecutionIntentResume,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1",
	}
	result := hub.Send(magicevent.NewEventWithContext(
		runevents.TopicRunCommandWorkspaceExecutionIntent,
		workspaceExecutionIntentRunSource,
		runevents.CommandDestination,
		magicevent.NewHeader(),
		ctx,
		command,
	))
	data, resultErr := result.Get()
	if resultErr != nil {
		t.Fatal(resultErr)
	}
	admission, ok := data.(runevents.WorkspaceExecutionIntentResult)
	if !ok || admission.Outcome != runtimecontract.RuntimeExecutionIntentReconciliationRequested ||
		admission.RunID != run.ID || admission.Reason != runtimecontract.RuntimeExecutionIntentReasonCurrentRunContinuationAccepted {
		t.Fatalf("resume admission = %+v", data)
	}

	select {
	case continuation := <-continuations:
		if continuation.WorkspaceID != run.WorkspaceID || continuation.RunID != run.ID {
			t.Fatalf("resume continuation switched Run scope: %+v", continuation)
		}
	case <-time.After(time.Second):
		t.Fatal("resume did not publish a current-run continuation fact")
	}

	stored, err := runs.GetByWorkspaceID(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != common.RunStateActive || stored.Revision != 1 || stored.RuntimeState == nil ||
		stored.RuntimeState.StateRevision != state.StateRevision ||
		len(stored.RuntimeState.ProcessedEventIDs) != 1 || stored.RuntimeState.ProcessedEventIDs[0] != state.ProcessedEventIDs[0] ||
		stored.ActivationRequestID != "" || stored.ReconciliationScope != runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull {
		t.Fatalf("resume mutated current Run or opaque CWI ledger: %+v", stored)
	}
	items, err := runs.ListByWorkspaceID(ctx, run.WorkspaceID)
	if err != nil || len(items) != 1 {
		t.Fatalf("resume created a replacement Run: items=%+v err=%v", items, err)
	}
	_ = biz
}

type noFullListSpyRunRepository struct {
	repository.RunRepository
	listByWorkspaceCalls int
	listCalls            int
	inventoryCalls       int
	getIDs               []common.RunID
	mu                   sync.Mutex
}

func (s *noFullListSpyRunRepository) List(ctx context.Context) ([]*runmodel.Run, error) {
	s.mu.Lock()
	s.listCalls++
	s.mu.Unlock()
	return nil, errors.New("unexpected full List scan")
}

func (s *noFullListSpyRunRepository) ListByWorkspaceID(ctx context.Context, workspaceID common.WorkspaceID) ([]*runmodel.Run, error) {
	s.mu.Lock()
	s.listByWorkspaceCalls++
	s.mu.Unlock()
	return nil, errors.New("unexpected ListByWorkspaceID full scan during restart")
}

func (s *noFullListSpyRunRepository) ListInventory(ctx context.Context, workspaceID common.WorkspaceID) ([]runmodel.RunInventoryItem, error) {
	s.mu.Lock()
	s.inventoryCalls++
	s.mu.Unlock()
	return s.RunRepository.ListInventory(ctx, workspaceID)
}

func (s *noFullListSpyRunRepository) GetByWorkspaceID(ctx context.Context, workspaceID common.WorkspaceID, id common.RunID) (*runmodel.Run, error) {
	s.mu.Lock()
	s.getIDs = append(s.getIDs, id)
	s.mu.Unlock()
	return s.RunRepository.GetByWorkspaceID(ctx, workspaceID, id)
}

func (s *noFullListSpyRunRepository) ObserveWorkspacePreparationHistory(ctx context.Context, workspaceID common.WorkspaceID) (runmodel.WorkspacePreparationHistory, error) {
	return s.RunRepository.(repository.RunPreparationHistoryReader).ObserveWorkspacePreparationHistory(ctx, workspaceID)
}

func (s *noFullListSpyRunRepository) ReadWorkspaceExecutionIntentReceipt(ctx context.Context, workspaceID common.WorkspaceID, requestID string) (*runmodel.WorkspaceExecutionIntentReceipt, error) {
	return s.RunRepository.(repository.RunExecutionIntentReceiptReader).ReadWorkspaceExecutionIntentReceipt(ctx, workspaceID, requestID)
}

func TestWorkspaceExecutionRestartUsesInventoryWithoutFullWorkspaceList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), "ws-spy")
	fileRepo := filerepo.NewRunRepository(path)
	bootstrap := restartTestBootstrap(t, "ws-spy")

	// Seed 3 historical terminal Runs so a naive ListByWorkspaceID scan would decode all 3.
	var lastRunID common.RunID
	for gen := 1; gen <= 3; gen++ {
		term := &runmodel.Run{
			WorkspaceID:         "ws-spy",
			GoalID:              "goal-1",
			DoDID:               "dod-1",
			DefinitionRevision:  "def-1",
			StartupInputHash:    "startup-input-test",
			ActivationRequestID: "seed-req-" + string(rune('0'+gen)),
			State:               common.RunStateFailed,
			Lineage:             runmodel.RunLineage{LineageState: runmodel.RunLineageStateActive},
			RuntimeBootstrap:    &bootstrap,
			RuntimeState:        &runtimecontract.RuntimeStateRecord{StateRevision: uint64(gen)},
			TerminalResultID:    common.ResultID("res-" + string(rune('0'+gen))),
			TerminalDelivery: &runtimecontract.RuntimeTerminalDeliveryIdentity{
				WorkspaceID:        "ws-spy",
				RunID:              "pending-owner-id",
				TerminalDeliveryID: "delivery-" + string(rune('0'+gen)),
			},
		}
		if err := fileRepo.CreateNextWorkspaceRun(ctx, term); err != nil {
			t.Fatal(err)
		}
		term.TerminalDelivery.RunID = term.ID
		if err := fileRepo.Update(ctx, term); err != nil {
			t.Fatal(err)
		}
		lastRunID = term.ID
	}

	spy := &noFullListSpyRunRepository{RunRepository: fileRepo}
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	owner := New()
	if err := owner.Configure(runBizTestDependencies(spy, nil, nil, hub, nil)); err != nil {
		t.Fatalf("configure Run owner: %v", err)
	}
	if err := owner.Start(); err != nil {
		t.Fatalf("start Run owner: %v", err)
	}
	t.Cleanup(func() { _ = owner.Stop(ctx) })

	restartCmd := runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: "ws-spy", RequestID: "restart-spy-1", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test",
		Bootstrap: &bootstrap,
	}
	resEv := hub.Send(magicevent.NewEventWithContext(
		runevents.TopicRunCommandWorkspaceExecutionIntent,
		workspaceExecutionIntentRunSource,
		runevents.CommandDestination,
		magicevent.NewHeader(),
		ctx,
		restartCmd,
	))
	got, err := resEv.Get()
	if err != nil {
		t.Fatalf("restart failed: %v", err)
	}
	intentRes, ok := got.(runevents.WorkspaceExecutionIntentResult)
	if !ok || intentRes.Outcome != runtimecontract.RuntimeExecutionIntentReplacementPending || intentRes.RunID != lastRunID {
		t.Fatalf("unexpected restart result: %+v", got)
	}

	if spy.listByWorkspaceCalls != 0 || spy.listCalls != 0 {
		t.Fatalf("restart performed forbidden full scan: listByWS=%d list=%d", spy.listByWorkspaceCalls, spy.listCalls)
	}
	if spy.inventoryCalls == 0 {
		t.Fatal("restart did not query ListInventory")
	}
	for _, fetchedID := range spy.getIDs {
		if fetchedID != lastRunID {
			t.Fatalf("restart decoded historical non-target Run %q (expected only %q)", fetchedID, lastRunID)
		}
	}

	// Verify createWorkspaceExecutionReplacement also uses ListInventory + GetByWorkspaceID on only the predecessor.
	spy.getIDs = nil
	intent := replacementIntentFromCommand(runevents.WorkspaceExecutionIntentCommand{
		WorkspaceID: "ws-spy", RequestID: "restart-spy-successor", Kind: runtimecontract.RuntimeExecutionIntentRestart,
		GoalID: "goal-1", DoDID: "dod-1", DefinitionRevision: "def-1", StartupInputHash: "startup-input-test",
		Bootstrap: &bootstrap,
	})
	created, createErr := owner.createWorkspaceExecutionReplacement(ctx, intent, lastRunID)
	if createErr != nil {
		t.Fatalf("createWorkspaceExecutionReplacement failed: %v", createErr)
	}
	if created.Lineage.PredecessorRunID != lastRunID || spy.listByWorkspaceCalls != 0 || len(spy.getIDs) != 1 || spy.getIDs[0] != lastRunID {
		t.Fatalf("createWorkspaceExecutionReplacement fetched unexpected Runs: created=%+v listByWS=%d gets=%v", created.ID, spy.listByWorkspaceCalls, spy.getIDs)
	}
}
