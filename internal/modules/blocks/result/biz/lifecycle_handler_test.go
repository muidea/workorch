package result

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/magicCommon/task"
	resultevents "github.com/muidea/workorch/internal/modules/blocks/result/pkg/events"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchrepo"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type rejectedRecoveryTimer struct {
	task.BackgroundRoutine
	err error
	ctx context.Context
}

func (b *rejectedRecoveryTimer) Timer(ctx context.Context, _ task.Task, _, _ time.Duration) error {
	b.ctx = ctx
	return b.err
}

func TestResultStartReturnsTimerFailureAndRetainsPartialStartCleanup(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	rejection := errors.New("injected recovery timer registration failure")
	background := &rejectedRecoveryTimer{err: rejection}
	repositories := memory.NewResultOwnerRepositorySet()
	owner, err := New(hub, background, Dependencies{OwnerRepositories: repositories.OwnerRepositories(), EventHub: hub})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Teardown(ctx) })
	if err := owner.Start(); err != rejection {
		t.Fatalf("Start timer failure = %v, want original error", err)
	}
	if !owner.started || owner.service == nil || len(owner.topics) == 0 || owner.notificationRecoveryCancel == nil {
		t.Fatal("timer failure discarded acquired cleanup state")
	}
	if background.ctx == nil || background.ctx.Err() != nil {
		t.Fatalf("timer failure lost uncanceled cleanup context: %v", background.ctx)
	}
	if err := owner.Start(); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("partial Timer failure restart = %v, want conflict", err)
	}
	query := func() error {
		_, err := owner.ReadView().ListResultsByWorkspace(ctx, "workspace-timer-failure")
		return err
	}
	if err := query(); err != nil {
		t.Fatalf("timer failure prematurely removed acquired subscription: %v", err)
	}
	owner.Teardown(ctx)
	if !errors.Is(background.ctx.Err(), context.Canceled) {
		t.Fatalf("partial-start cleanup did not cancel timer context: %v", background.ctx.Err())
	}
	if owner.started || owner.service != nil || len(owner.topics) != 0 || owner.notificationRecoveryCancel != nil {
		t.Fatal("partial-start cleanup left acquired resources")
	}
	if err := query(); err == nil {
		t.Fatal("partial-start cleanup did not remove command subscriptions")
	}
}

func TestResultPrivilegedIngressRejectsForgedSourcesWithoutOwnerMutation(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	repositories := memory.NewResultOwnerRepositorySet()
	owner, err := New(hub, nil, Dependencies{OwnerRepositories: repositories.OwnerRepositories(), EventHub: hub})
	if err != nil {
		t.Fatal(err)
	}
	terminal := terminalDeliveryFixture("delivery-forged-source", nil)
	terminalEvent := magicevent.NewEventWithContext(
		resultevents.TopicResultFactTerminalDelivery, "blocks/run", resultevents.CommandDestination,
		magicevent.NewHeader(), ctx, terminal,
	)
	if _, err := owner.executeLifecycleCommand(ctx, terminalEvent); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("forged terminal source error = %v, want invalid argument", err)
	}
	if items, listErr := repositories.Results.ListByWorkspace(ctx, terminal.WorkspaceID); listErr != nil || len(items) != 0 {
		t.Fatalf("forged terminal source persisted Results: len=%d err=%v", len(items), listErr)
	}
}

func TestResultFileOwnerReplaysTerminalAfterReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	firstRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	firstHub := magicevent.NewHub(16)
	first, err := New(firstHub, nil, Dependencies{OwnerRepositories: firstRepositories.ResultOwner, EventHub: firstHub})
	if err != nil {
		t.Fatal(err)
	}
	command := terminalDeliveryFixture("delivery-file-reopen", nil)
	created, err := first.applyTerminalDelivery(ctx, command)
	if err != nil || created.Result == nil {
		t.Fatalf("persist terminal Result: result=%+v err=%v", created, err)
	}
	first.Teardown(ctx)
	firstHub.Terminate(ctx)

	secondRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	secondHub := magicevent.NewHub(16)
	const observerID = "/result/consumers/file-reopen-test"
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, secondHub)
	received := make(chan resultevents.ResultChangedData, 1)
	observer.Subscribe(resultevents.TopicResultAccepted, func(event magicevent.Event, _ magicevent.Result) {
		if data, ok := event.Data().(resultevents.ResultChangedData); ok {
			received <- data
		}
	})
	second, err := New(secondHub, nil, Dependencies{OwnerRepositories: secondRepositories.ResultOwner, EventHub: secondHub})
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Start(); err != nil {
		t.Fatal(err)
	}
	replayed := receiveChangedData(t, received)
	if replayed.ResultID != created.Result.ID || replayed.NotificationID != resultevents.ResultNotificationID(created.Result) {
		t.Fatalf("file terminal replay = %+v, want Result %q", replayed, created.Result.ID)
	}
	second.Teardown(ctx)
	observer.Unsubscribe(resultevents.TopicResultAccepted)
	secondHub.Terminate(ctx)
}

func TestTerminalDeliveryDerivesCanonicalResultAndRejectsMaterialDrift(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	results := memory.NewResultRepository()
	biz, err := New(hub, nil, Dependencies{OwnerRepositories: resultBizTestOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub})
	if err != nil {
		t.Fatal(err)
	}
	command := terminalDeliveryFixture("delivery-material", []common.ArtifactID{"workorch://artifact/report"})

	created, err := biz.applyTerminalDelivery(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	wantID := canonicalRuntimeResultID(command.WorkspaceID, command.RunID)
	if created.Result == nil || created.Result.ID != wantID || created.Result.TerminalMaterialHash == "" || !created.Transitioned {
		t.Fatalf("created result = %+v", created)
	}
	stored, err := results.Get(common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID), wantID)
	if err != nil || stored.State != common.ResultStateAccepted || stored.ID != wantID {
		t.Fatalf("stored result = %+v err=%v", stored, err)
	}

	replayed, err := biz.applyTerminalDelivery(ctx, command)
	if err != nil || replayed.Transitioned || replayed.Result == nil || replayed.Result.ID != wantID {
		t.Fatalf("replayed result = %+v err=%v", replayed, err)
	}
	drifted := command
	drifted.Material.Summary = "changed sealed material"
	if _, err := biz.applyTerminalDelivery(ctx, drifted); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("material drift err = %v, want conflict", err)
	}
	differentIdentity := command
	differentIdentity.TerminalDeliveryID = "delivery-other"
	differentIdentity.CausationID = "terminal-delivery/delivery-other"
	if _, err := biz.applyTerminalDelivery(ctx, differentIdentity); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("second terminal identity err = %v, want conflict", err)
	}
}

func TestTerminalDeliveryRecoversDraftAndPartialArtifactMaterialization(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	results := memory.NewResultRepository()
	artifacts := memory.NewArtifactRepository()
	biz, err := New(hub, nil, Dependencies{OwnerRepositories: resultBizTestOwnerRepositories(results, artifacts), EventHub: hub})
	if err != nil {
		t.Fatal(err)
	}
	command := terminalDeliveryFixture("delivery-recovery", []common.ArtifactID{"artifact/source-a", "artifact/source-b"})
	material := command.Material.Normalized()
	hash, err := resultevents.CanonicalResultMaterialHash(material)
	if err != nil {
		t.Fatal(err)
	}
	resultID := canonicalRuntimeResultID(command.WorkspaceID, command.RunID)
	expectedArtifacts := terminalArtifacts(command, resultID, material.ArtifactRefs)
	artifactIDs := []common.ArtifactID{expectedArtifacts[0].ID, expectedArtifacts[1].ID}
	pending := resultFromTerminalMaterial(material, resultID, artifactIDs, hash)
	identity := command.Identity()
	pending.TerminalDelivery = &identity
	pending.State = common.ResultStateDraft
	pending.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	pending.UpdatedAt = pending.CreatedAt
	scoped := common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
	if err := results.Create(scoped, pending); err != nil {
		t.Fatal(err)
	}
	if err := artifacts.Create(scoped, expectedArtifacts[0]); err != nil {
		t.Fatal(err)
	}

	completed, err := biz.applyTerminalDelivery(ctx, command)
	if err != nil || completed.Result == nil || completed.Result.State != common.ResultStateAccepted || !completed.Transitioned {
		t.Fatalf("recovered result = %+v err=%v", completed, err)
	}
	children, err := artifacts.ListByResult(scoped, resultID)
	if err != nil || len(children) != 2 {
		t.Fatalf("recovered artifacts = %+v err=%v", children, err)
	}
	for _, child := range children {
		if child.WorkspaceID != command.WorkspaceID || child.RunID != command.RunID || child.ResultID != resultID || child.SourceRef == "" || child.MaterialHash == "" {
			t.Fatalf("invalid child artifact = %+v", child)
		}
	}
}

func TestTerminalDeliveryPreservesFormalCloseoutArtifactHashAndMapsChildProjection(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	results := memory.NewResultRepository()
	artifacts := memory.NewArtifactRepository()
	biz, err := New(hub, nil, Dependencies{OwnerRepositories: resultBizTestOwnerRepositories(results, artifacts), EventHub: hub})
	if err != nil {
		t.Fatal(err)
	}
	const sourceRef common.ArtifactID = "workorch://artifact/formal-report"
	command := terminalDeliveryFixture("delivery-formal-closeout", []common.ArtifactID{sourceRef})
	revisions := (runtimecontract.RuntimeOwnerRevisionSet{DefinitionRevision: command.DefinitionRevision, Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
		OwnerKind: "capability", OwnerInstanceID: "blocks/file", ResourceKind: "workspace_tree", ResourceID: string(command.WorkspaceID), Revision: "tree-2", DependencyHash: "dependency-hash-1",
	}}}).WithHash()
	closeout := runtimecontract.RuntimeResultCloseout{
		SchemaVersion: runtimecontract.RuntimeResultCloseoutSchemaVersionCurrent,
		CloseoutID:    "closeout-formal-artifact", StartupInputHash: "startup-formal-artifact", DefinitionRevision: command.DefinitionRevision, RuntimeStateRevision: 7,
		TerminalOutcome: command.Outcome,
		RequirementOutcomes: []runtimecontract.RuntimeRequirementOutcome{{
			RequirementRef: "requirement-1", SourceItemRef: "dod-item-1", CoverageWorkItemID: "cwi-1", DefinitionRevision: command.DefinitionRevision,
			CoverageState: runtimecontract.RuntimeRequirementCovered, AssessmentState: runtimecontract.RuntimeRequirementSatisfied,
			EvidenceItems:        []runtimecontract.RuntimeRequirementEvidenceItem{{EvidenceRef: "evidence-1", BindingRef: "binding-1", State: runtimecontract.RuntimeRequirementEvidenceAccepted, OwnerRevisionSetHash: revisions.SetHash, OwnerRevisionSet: runtimecontract.CloneRuntimeOwnerRevisionSet(&revisions)}},
			AcceptedEvidenceRefs: []string{"evidence-1"}, OwnerRevisionSetHash: revisions.SetHash,
		}},
		AcceptedEvidenceRefs: []string{"evidence-1"}, OwnerRevisionSet: revisions, ArtifactRefs: []common.ArtifactID{sourceRef},
		RecoveryPolicy: runtimecontract.DefaultRuntimeRecoveryPolicy(),
	}
	closeout = closeout.WithCloseoutHash()
	sealedHash := closeout.CloseoutHash
	command.Material.RuntimeCloseout = &closeout
	drifted := command
	driftedCloseout := closeout.Normalized()
	driftedCloseout.TerminalOutcome = runtimecontract.TerminalOutcome{Kind: runtimecontract.TerminalOutcomeKindFailed, Code: "failed", Summary: "different terminal authority"}
	driftedCloseout = driftedCloseout.WithCloseoutHash()
	drifted.Material.RuntimeCloseout = &driftedCloseout
	if _, err := biz.applyTerminalDelivery(ctx, drifted); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("mismatched formal closeout terminal err=%v, want conflict", err)
	}

	created, err := biz.applyTerminalDelivery(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if created.Result == nil || created.Result.RuntimeCloseout == nil || created.Result.RuntimeCloseout.CloseoutHash != sealedHash ||
		len(created.Result.RuntimeCloseout.ArtifactRefs) != 1 || created.Result.RuntimeCloseout.ArtifactRefs[0] != sourceRef ||
		len(created.Result.ArtifactRefs) != 1 || created.Result.ArtifactRefs[0] == sourceRef {
		t.Fatalf("formal closeout/projected artifacts = %+v", created.Result)
	}
	if err := created.Result.RuntimeCloseout.Validate(); err != nil {
		t.Fatalf("stored formal closeout no longer validates: %v", err)
	}
	if created.DeliveryAck == nil || created.DeliveryAck.ResultCloseout == nil ||
		!reflect.DeepEqual(*created.DeliveryAck.ResultCloseout, *created.Result.RuntimeCloseout) {
		t.Fatalf("Result 回执未携带实际持久化的完整 closeout: %+v", created.DeliveryAck)
	}
	created.DeliveryAck.ResultCloseout.RequirementOutcomes[0].AcceptedEvidenceRefs[0] = "caller-tampered"
	created.DeliveryAck.ResultCloseout.RequirementOutcomes[0].EvidenceItems[0].OwnerRevisionSet.Entries[0].Revision = "caller-tampered"
	stored, err := results.Get(common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID), created.Result.ID)
	if err != nil || stored.RuntimeCloseout == nil || stored.RuntimeCloseout.CloseoutHash != sealedHash ||
		stored.RuntimeCloseout.RequirementOutcomes[0].AcceptedEvidenceRefs[0] != "evidence-1" ||
		!reflect.DeepEqual(stored.RuntimeCloseout.RequirementOutcomes[0].EvidenceItems[0].OwnerRevisionSet, &revisions) {
		t.Fatalf("回执别名污染了 Result owner 存储: stored=%+v err=%v", stored, err)
	}
	replayed, err := biz.applyTerminalDelivery(ctx, command)
	if err != nil || replayed.DeliveryAck == nil || replayed.DeliveryAck.ResultCloseout == nil ||
		replayed.DeliveryAck.AcknowledgedState != runtimecontract.RuntimeDeliveryAcknowledgedNoop ||
		!reflect.DeepEqual(*replayed.DeliveryAck.ResultCloseout, *stored.RuntimeCloseout) {
		t.Fatalf("noop 回执未重放相同持久材料: %+v err=%v", replayed, err)
	}
	children, err := artifacts.ListByResult(common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID), created.Result.ID)
	if err != nil || len(children) != 1 || children[0].SourceRef != string(sourceRef) || children[0].ID != created.Result.ArtifactRefs[0] {
		t.Fatalf("formal closeout artifact child = %+v err=%v", children, err)
	}
}

func TestTerminalDeliveryReplayReemitsStableNotification(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	biz, err := New(hub, nil, Dependencies{OwnerRepositories: memory.NewResultOwnerRepositorySet().OwnerRepositories(), EventHub: hub})
	if err != nil {
		t.Fatal(err)
	}
	const observerID = "/result/consumers/result-replay-test"
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, hub)
	received := make(chan resultevents.ResultChangedData, 2)
	observer.Subscribe(resultevents.TopicResultAccepted, func(event magicevent.Event, _ magicevent.Result) {
		if data, ok := event.Data().(resultevents.ResultChangedData); ok {
			received <- data
		}
	})
	t.Cleanup(func() { observer.Unsubscribe(resultevents.TopicResultAccepted) })
	command := terminalDeliveryFixture("delivery-notification", nil)
	if _, err := biz.applyTerminalDelivery(ctx, command); err != nil {
		t.Fatal(err)
	}
	if _, err := biz.applyTerminalDelivery(ctx, command); err != nil {
		t.Fatal(err)
	}
	first := receiveChangedData(t, received)
	second := receiveChangedData(t, received)
	if first.NotificationID == "" || first.NotificationID != second.NotificationID || first.TerminalMaterialHash != second.TerminalMaterialHash {
		t.Fatalf("notification identities differ: first=%+v second=%+v", first, second)
	}
}

func TestResultOwnerStartReplaysDurableTerminalNotification(t *testing.T) {
	ctx := context.Background()
	ownerSet := memory.NewResultOwnerRepositorySet()
	firstHub := magicevent.NewHub(16)
	ownerRepositories := ownerSet.OwnerRepositories()
	first, err := New(firstHub, nil, Dependencies{OwnerRepositories: ownerRepositories, EventHub: firstHub})
	if err != nil {
		t.Fatal(err)
	}
	command := terminalDeliveryFixture("delivery-startup-replay", nil)
	created, err := first.applyTerminalDelivery(ctx, command)
	if err != nil || created.Result == nil {
		t.Fatalf("persist terminal result: %+v err=%v", created, err)
	}
	firstHub.Terminate(ctx)

	restartedHub := magicevent.NewHub(16)
	t.Cleanup(func() { restartedHub.Terminate(ctx) })
	const observerID = "/result/consumers/result-startup-replay-test"
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, restartedHub)
	received := make(chan resultevents.ResultChangedData, 1)
	observer.Subscribe(resultevents.TopicResultAccepted, func(event magicevent.Event, _ magicevent.Result) {
		if data, ok := event.Data().(resultevents.ResultChangedData); ok {
			received <- data
		}
	})
	t.Cleanup(func() { observer.Unsubscribe(resultevents.TopicResultAccepted) })
	restarted, err := New(restartedHub, nil, Dependencies{OwnerRepositories: ownerRepositories, EventHub: restartedHub})
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { restarted.Teardown(ctx) })

	replayed := receiveChangedData(t, received)
	if replayed.ResultID != created.Result.ID || replayed.NotificationID != resultevents.ResultNotificationID(created.Result) {
		t.Fatalf("startup replay = %+v, want result %q", replayed, created.Result.ID)
	}
}

func receiveChangedData(t *testing.T, values <-chan resultevents.ResultChangedData) resultevents.ResultChangedData {
	t.Helper()
	select {
	case value := <-values:
		return value
	case <-time.After(time.Second):
		t.Fatal("result notification was not delivered")
		return resultevents.ResultChangedData{}
	}
}

type resultBizTestBoundResults struct {
	repository.ResultRepository
	binding repository.OwnerRepositoryBinding
}

func (r resultBizTestBoundResults) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type resultBizTestBoundArtifacts struct {
	repository.ArtifactRepository
	binding repository.OwnerRepositoryBinding
}

func (r resultBizTestBoundArtifacts) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type resultBizTestBackend struct {
	binding   repository.OwnerRepositoryBinding
	results   repository.ResultRepository
	artifacts repository.ArtifactRepository
}

func (b resultBizTestBackend) ResultOwnerBinding() repository.OwnerRepositoryBinding {
	return b.binding
}
func (b resultBizTestBackend) ResultOwnerResults() repository.ResultRepository { return b.results }
func (b resultBizTestBackend) ResultOwnerArtifacts() repository.ArtifactRepository {
	return b.artifacts
}

func resultBizTestOwnerRepositories(results repository.ResultRepository, artifacts repository.ArtifactRepository) repository.ResultOwnerRepositories {
	binding := repository.NewResultOwnerRepositoryBinding()
	owner, err := repository.NewResultOwnerRepositories(resultBizTestBackend{
		binding:   binding,
		results:   resultBizTestBoundResults{ResultRepository: results, binding: binding},
		artifacts: resultBizTestBoundArtifacts{ArtifactRepository: artifacts, binding: binding},
	})
	if err != nil {
		panic(err)
	}
	return owner
}

func terminalDeliveryFixture(deliveryID string, artifactRefs []common.ArtifactID) resultevents.RuntimeTerminalDeliveryFact {
	return resultevents.RuntimeTerminalDeliveryFact{
		RuntimeTerminalDeliveryFact: runtimecontract.RuntimeTerminalDeliveryFact{
			RuntimeTerminalDeliveryIdentity: runtimecontract.RuntimeTerminalDeliveryIdentity{
				WorkspaceID: "ws-result-lifecycle", RunID: "run-result-lifecycle", TerminalDeliveryID: deliveryID,
				AuthoritySnapshotID: "authority-result", DefinitionRevision: "definition-result",
				EvidenceRevision: "evidence-result", DispatchID: "dispatch-result",
				Outcome: runtimecontract.TerminalOutcome{Kind: runtimecontract.TerminalOutcomeKindCompleted, Code: "completed", Summary: "done"},
			},
			SourceOwner: "kernel/orchestrator", CausationID: "terminal-delivery/" + deliveryID,
		},
		Material: resultevents.ResultMaterial{
			WorkspaceID: "ws-result-lifecycle", RunID: "run-result-lifecycle", GoalID: "goal-result", DoDID: "dod-result",
			Summary: "done", ArtifactRefs: artifactRefs,
		},
	}
}

func TestResultFileOwnerEmptyOriginalDiagnosticDeliveryAndRecovery(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	command := terminalDeliveryFixture("empty-diagnostic-delivery", nil)
	command.Outcome = runtimecontract.TerminalOutcome{Kind: runtimecontract.TerminalOutcomeKindFailed, Code: "owner_fact_convergence_exhausted", Summary: "owner input unavailable"}
	command.Material.RuntimeCloseout = &runtimecontract.RuntimeResultCloseout{
		SchemaVersion:  runtimecontract.RuntimeResultCloseoutSchemaVersionCurrent,
		RecoveryPolicy: runtimecontract.DefaultRuntimeRecoveryPolicy(),
		OriginalDiagnostic: &runtimecontract.RuntimeOriginalDiagnostic{
			SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
			OwnerModuleID: "blocks/shell", OriginalClass: "validation_readiness",
			OriginalCode: "validation_input_review_capacity_exceeded", OriginalMessage: "exact original owner failure",
			Signature: "validation-readiness/requirement/capacity", TargetRefs: []string{},
			FieldViolations: []runtimecontract.RuntimeFieldViolation{{Path: "workspaceManifest.revision", Actual: "original", Allowed: []string{}}},
		},
	}
	var original *resultmodel.Result
	for reopen := 0; reopen < 2; reopen++ {
		repositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
		hub := magicevent.NewHub(16)
		owner, err := New(hub, nil, Dependencies{OwnerRepositories: repositories.ResultOwner, EventHub: hub})
		if err != nil {
			t.Fatal(err)
		}
		for replay := 0; replay < 2; replay++ {
			response, err := owner.applyTerminalDelivery(ctx, command)
			if err != nil || response.DeliveryAck == nil || response.Result.State != common.ResultStateRejected {
				t.Fatalf("file delivery reopen=%d replay=%d: %+v %v", reopen, replay, response, err)
			}
			if !response.DeliveryAck.ResultCloseout.SamePersistedValue(command.Material.RuntimeCloseout) {
				t.Fatal("ACK changed the sealed failure material")
			}
			if original == nil {
				original = response.Result
			} else if !reflect.DeepEqual(original, response.Result) || response.Transitioned {
				t.Fatal("replay rewrote the committed Result")
			}
		}
		changed := command
		closeout := command.Material.RuntimeCloseout.CloneRaw()
		closeout.OriginalDiagnostic.FieldViolations[0].Actual = "changed"
		changed.Material.RuntimeCloseout = &closeout
		if response, err := owner.applyTerminalDelivery(ctx, changed); !errors.Is(err, common.ErrConflict) || response.DeliveryAck != nil {
			t.Fatalf("actual source drift returned an ACK: %+v %v", response, err)
		}
		owner.Teardown(ctx)
		hub.Terminate(ctx)
	}
	if command.Material.RuntimeCloseout.OriginalDiagnostic.TargetRefs == nil {
		t.Fatal("delivery normalized the original diagnostic")
	}
}
