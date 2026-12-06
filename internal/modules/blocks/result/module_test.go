package result

import (
	"context"
	"errors"
	"testing"
	"time"

	resultbiz "github.com/muidea/workorch/internal/modules/blocks/result/biz"

	magicevent "github.com/muidea/magicCommon/event"
	resultcommon "github.com/muidea/workorch/internal/modules/blocks/result/pkg/common"
	resultevents "github.com/muidea/workorch/internal/modules/blocks/result/pkg/events"

	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestModuleSetupRequiresRepositories(t *testing.T) {
	if ModuleID != "blocks/result" {
		t.Fatalf("ModuleID = %q, want relocated stateful block ID", ModuleID)
	}
	if New().ID() != ModuleID {
		t.Fatalf("ID = %q, want %q", New().ID(), ModuleID)
	}
	if err := New().Configure(resultbiz.Dependencies{}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("Setup err = %v, want invalid argument", err)
	}
	if err := New().Configure(resultbiz.Dependencies{
		OwnerRepositories: memory.NewResultOwnerRepositorySet().OwnerRepositories(),
	}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("Setup with missing EventHub err = %v, want invalid argument", err)
	}
}

func TestModuleIdentityConfigureStartStopContract(t *testing.T) {
	module := New()
	if module.ID() != ModuleID {
		t.Fatalf("ID = %q, want %q", module.ID(), ModuleID)
	}

	if err := module.Configure(resultModuleContractDependencies()); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if module.bizPtr == nil || module.bizPtr.EventHub() == nil {
		t.Fatalf("module not fully configured: %+v", module)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if err := module.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if module.bizPtr != nil {
		t.Fatalf("module was not cleared after Stop: %+v", module)
	}
	if err := module.Stop(context.Background()); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}

func TestModuleManagesResultsAndArtifacts(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	resultRepo := memory.NewResultRepository()
	artifactRepo := memory.NewArtifactRepository()
	result := validModuleTestResult()
	artifact := validModuleTestArtifact(result.ID)
	artifact.State = common.ArtifactStateAvailable
	artifact.ArtifactType = resultcommon.ArtifactTypeText
	artifact.URI = "workorch://workspaces/ws-result-test/artifacts/run-result-test/artifact.txt"
	if err := resultRepo.Create(ctx, result); err != nil {
		t.Fatal(err)
	}
	if err := artifactRepo.Create(ctx, artifact); err != nil {
		t.Fatal(err)
	}
	module := New()
	if err := module.Configure(resultbiz.Dependencies{
		OwnerRepositories: resultTestOwnerRepositories(resultRepo, artifactRepo), EventHub: hub,
	}); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Result == nil {
		t.Fatalf("ResolveDisplayReadViews = (%+v, %v)", views, err)
	}
	results, err := views.Result.ListResultsByRun(ctx, result.WorkspaceID, result.RunID)
	if err != nil || len(results) != 1 || results[0].ID != result.ID {
		t.Fatalf("results = %+v err=%v, want created result", results, err)
	}
	artifacts, err := views.Result.ListArtifactsByResult(ctx, result.WorkspaceID, result.ID)
	if err != nil || len(artifacts) != 1 || artifacts[0].ID != artifact.ID {
		t.Fatalf("artifacts = %+v err=%v, want created artifact", artifacts, err)
	}
	content, err := views.Result.ReadArtifactContent(ctx, artifact.WorkspaceID, artifact.RunID, artifact.URI)
	if err != nil || string(content.Content) != "artifact\n" {
		t.Fatalf("artifact content = %+v/%q err=%v", content, content.Content, err)
	}
	if err := module.Stop(ctx); err != nil {
		t.Fatalf("Teardown: %v", err)
	}
	if module.bizPtr != nil {
		t.Fatalf("biz after teardown = %v, want nil", module.bizPtr)
	}
}

func TestModuleRunIsIdempotent(t *testing.T) {
	ctx := context.Background()
	module := New()
	if err := module.Configure(resultbiz.Dependencies{
		OwnerRepositories: memory.NewResultOwnerRepositorySet().OwnerRepositories(), EventHub: magicevent.NewHub(16),
	}); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if err := module.Stop(ctx); err != nil {
		t.Fatalf("Teardown: %v", err)
	}
	if err := module.Configure(resultbiz.Dependencies{
		OwnerRepositories: memory.NewResultOwnerRepositorySet().OwnerRepositories(), EventHub: magicevent.NewHub(16),
	}); err != nil {
		t.Fatalf("Setup after Teardown: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Run after Teardown: %v", err)
	}
}

func TestModuleRejectsInvalidResultCommandWithoutSideEffect(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	resultRepo := memory.NewResultRepository()
	module := New()
	if err := module.Configure(resultbiz.Dependencies{
		OwnerRepositories: resultTestOwnerRepositories(resultRepo, memory.NewArtifactRepository()), EventHub: hub,
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Result == nil {
		t.Fatalf("ResolveDisplayReadViews = (%+v, %v)", views, err)
	}
	if _, err := views.Result.GetResult(ctx, "", ""); err == nil {
		t.Fatal("invalid query accepted, want error")
	}
	items, err := resultRepo.ListByRun(ctx, "run-result-invalid")
	if err != nil {
		t.Fatalf("ListByRun after invalid command: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %+v, want no side effects from invalid command", items)
	}
}

func TestModuleHandlesResultCommandsOverEventHub(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	resultRepo := memory.NewResultRepository()
	result := validModuleTestResult()
	if err := resultRepo.Create(ctx, result); err != nil {
		t.Fatal(err)
	}
	module := New()
	if err := module.Configure(resultbiz.Dependencies{
		OwnerRepositories: resultTestOwnerRepositories(resultRepo, memory.NewArtifactRepository()), EventHub: hub,
	}); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Result == nil {
		t.Fatalf("ResolveDisplayReadViews = (%+v, %v)", views, err)
	}
	items, err := views.Result.ListResultsByRun(ctx, result.WorkspaceID, result.RunID)
	if err != nil || len(items) != 1 || items[0].ID != result.ID {
		t.Fatalf("items = %+v err=%v, want created result", items, err)
	}
}

func TestResultOwnerListContractsReturnDetachedResults(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(ctx) })
	results := memory.NewResultRepository()
	for _, id := range []common.ResultID{"result-a", "result-b", "result-c"} {
		item := validModuleTestResult()
		item.ID = id
		if err := results.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	module := New()
	if err := module.Configure(resultbiz.Dependencies{OwnerRepositories: resultTestOwnerRepositories(results, memory.NewArtifactRepository()), EventHub: hub}); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })

	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Result == nil {
		t.Fatalf("ResolveDisplayReadViews = (%+v, %v)", views, err)
	}
	listed, err := views.Result.ListResultsByRun(ctx, "ws-result-test", "run-result-test")
	if err != nil || len(listed) != 3 {
		t.Fatalf("listed = %+v err=%v", listed, err)
	}
	listed[0].EvidenceRefs = append(listed[0].EvidenceRefs, "mutated-ref")
	again, err := views.Result.ListResultsByRun(ctx, "ws-result-test", "run-result-test")
	if err != nil || len(again) != 3 {
		t.Fatalf("again = %+v err=%v", again, err)
	}
	for _, ref := range again[0].EvidenceRefs {
		if ref == "mutated-ref" {
			t.Fatal("ReadView returned aliased EvidenceRefs")
		}
	}
}

func TestResultOwnerCommandsPublishLifecycleNotifications(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	module := New()
	if err := module.Configure(resultbiz.Dependencies{
		OwnerRepositories: memory.NewResultOwnerRepositorySet().OwnerRepositories(), EventHub: hub,
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })

	const observerID = "/result/consumers/blocks/result/owner-test"
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, hub)
	results := make(chan struct {
		topic string
		data  resultevents.ResultChangedData
	}, 2)
	for _, topic := range []string{resultevents.TopicResultAccepted, resultevents.TopicResultRejected} {
		topic := topic
		observer.Subscribe(topic, func(event magicevent.Event, result magicevent.Result) {
			if data, ok := event.Data().(resultevents.ResultChangedData); ok {
				results <- struct {
					topic string
					data  resultevents.ResultChangedData
				}{topic: topic, data: data}
			}
			if result != nil {
				result.Set(nil, nil)
			}
		})
	}
	t.Cleanup(func() {
		observer.Unsubscribe(resultevents.TopicResultAccepted)
		observer.Unsubscribe(resultevents.TopicResultRejected)
	})

	item := validModuleTestResult()
	createdResult := sendResultLifecycleCommand(t, ctx, hub, terminalDeliveryCommand(item, runtimecontract.TerminalOutcomeKindCompleted, "delivery-accepted"))
	if createdResult.Result == nil || !createdResult.Transitioned {
		t.Fatalf("terminal result response = %+v", createdResult)
	}
	created := receiveResultNotification(t, results)
	wantAcceptedID := expectedRuntimeResultID(item.WorkspaceID, item.RunID)
	if created.topic != resultevents.TopicResultAccepted || created.data.ResultID != wantAcceptedID || created.data.State != item.State || created.data.NotificationID == "" {
		t.Fatalf("created notification = %+v", created)
	}

	rejectedItem := validModuleTestResult()
	rejectedItem.RunID = "run-result-test-rejected"
	rejectedItem.State = common.ResultStateRejected
	rejectedItem.Summary = "rejected"
	rejectedResult := sendResultLifecycleCommand(t, ctx, hub, terminalDeliveryCommand(rejectedItem, runtimecontract.TerminalOutcomeKindFailed, "delivery-rejected"))
	if rejectedResult.Result == nil || !rejectedResult.Transitioned {
		t.Fatalf("rejected terminal result response = %+v", rejectedResult)
	}
	updated := receiveResultNotification(t, results)
	if updated.topic != resultevents.TopicResultRejected || updated.data.ResultID != expectedRuntimeResultID(rejectedItem.WorkspaceID, rejectedItem.RunID) || updated.data.Summary != "rejected" {
		t.Fatalf("updated notification = %+v", updated)
	}
}

func receiveResultNotification(t *testing.T, received <-chan struct {
	topic string
	data  resultevents.ResultChangedData
}) struct {
	topic string
	data  resultevents.ResultChangedData
} {
	t.Helper()
	select {
	case item := <-received:
		return item
	case <-time.After(time.Second):
		t.Fatal("typed result notification not received")
		return struct {
			topic string
			data  resultevents.ResultChangedData
		}{}
	}
}

func resultModuleContractDependencies() resultbiz.Dependencies {
	return resultbiz.Dependencies{
		OwnerRepositories: memory.NewResultOwnerRepositorySet().OwnerRepositories(), EventHub: magicevent.NewHub(16),
	}
}

type resultTestBoundResults struct {
	repository.ResultRepository
	binding repository.OwnerRepositoryBinding
}

func (r resultTestBoundResults) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type resultTestBoundArtifacts struct {
	repository.ArtifactRepository
	binding repository.OwnerRepositoryBinding
}

func (r resultTestBoundArtifacts) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type resultTestBackend struct {
	binding   repository.OwnerRepositoryBinding
	results   repository.ResultRepository
	artifacts repository.ArtifactRepository
}

func (b resultTestBackend) ResultOwnerBinding() repository.OwnerRepositoryBinding { return b.binding }
func (b resultTestBackend) ResultOwnerResults() repository.ResultRepository       { return b.results }
func (b resultTestBackend) ResultOwnerArtifacts() repository.ArtifactRepository   { return b.artifacts }

func resultTestOwnerRepositories(results repository.ResultRepository, artifacts repository.ArtifactRepository) repository.ResultOwnerRepositories {
	binding := repository.NewResultOwnerRepositoryBinding()
	owner, err := repository.NewResultOwnerRepositories(resultTestBackend{
		binding:   binding,
		results:   resultTestBoundResults{ResultRepository: results, binding: binding},
		artifacts: resultTestBoundArtifacts{ArtifactRepository: artifacts, binding: binding},
	})
	if err != nil {
		panic(err)
	}
	return owner
}

func sendResultCommand[Result any, Command any](t *testing.T, ctx context.Context, hub magicevent.Hub, topic string, command Command) Result {
	t.Helper()
	ev := magicevent.NewEventWithContext(topic, "test", resultevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	result := hub.Send(ev)
	if result == nil || result.Error() != nil {
		t.Fatalf("send %s error: %v", topic, result)
	}
	data, err := result.Get()
	if err != nil {
		t.Fatalf("result %s: %v", topic, err)
	}
	typed, ok := data.(Result)
	if !ok {
		t.Fatalf("result %s type = %T", topic, data)
	}
	return typed
}

func sendResultLifecycleCommand(t *testing.T, ctx context.Context, hub magicevent.Hub, command resultevents.RuntimeTerminalDeliveryFact) resultevents.ResultLifecycleCommandResult {
	t.Helper()
	ev := magicevent.NewEventWithContext(resultevents.TopicResultFactTerminalDelivery, "kernel/orchestrator", resultevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	result := hub.Send(ev)
	if result == nil || result.Error() != nil {
		t.Fatalf("send terminal delivery error: %v", result)
	}
	data, err := result.Get()
	if err != nil {
		t.Fatal(err)
	}
	typed, ok := data.(resultevents.ResultLifecycleCommandResult)
	if !ok {
		t.Fatalf("terminal delivery result type = %T", data)
	}
	return typed
}

func terminalDeliveryCommand(item *resultmodel.Result, kind runtimecontract.TerminalOutcomeKind, deliveryID string) resultevents.RuntimeTerminalDeliveryFact {
	return resultevents.RuntimeTerminalDeliveryFact{
		RuntimeTerminalDeliveryFact: runtimecontract.RuntimeTerminalDeliveryFact{RuntimeTerminalDeliveryIdentity: runtimecontract.RuntimeTerminalDeliveryIdentity{
			WorkspaceID: item.WorkspaceID, RunID: item.RunID, TerminalDeliveryID: deliveryID,
			AuthoritySnapshotID: "authority-" + deliveryID, DefinitionRevision: "definition-" + deliveryID,
			EvidenceRevision: "evidence-" + deliveryID, DispatchID: "dispatch-" + deliveryID,
			Outcome: runtimecontract.TerminalOutcome{Kind: kind, Code: string(kind), Summary: item.Summary},
		}, SourceOwner: "kernel/orchestrator", CausationID: "causation-" + deliveryID},
		Material: resultevents.ResultMaterial{
			WorkspaceID: item.WorkspaceID, RunID: item.RunID, GoalID: item.GoalID, DoDID: item.DoDID,
			Title: item.Title, Summary: item.Summary, SourceType: item.SourceType, SourceRef: item.SourceRef,
		},
	}
}

func validModuleTestResult() *resultmodel.Result {
	return &resultmodel.Result{
		ID:          "result-test",
		WorkspaceID: "ws-result-test",
		RunID:       "run-result-test",
		GoalID:      "goal-result-test",
		DoDID:       "dod-result-test",
		State:       common.ResultStateAccepted,
		Title:       "accepted result",
		Summary:     "accepted",
	}
}

func expectedRuntimeResultID(workspaceID common.WorkspaceID, runID common.RunID) common.ResultID {
	return common.ResultID(string(workspaceID) + "/" + string(runID) + "/result/dod-assessment")
}

func validModuleTestArtifact(resultID common.ResultID) *resultmodel.Artifact {
	return &resultmodel.Artifact{
		ID:          "artifact-test",
		WorkspaceID: "ws-result-test",
		RunID:       "run-result-test",
		ResultID:    resultID,
		State:       common.ArtifactStateCreated,
		Name:        "artifact",
		Summary:     "artifact",
	}
}
