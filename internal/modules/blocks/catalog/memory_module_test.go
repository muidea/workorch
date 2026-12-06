package catalog

import (
	"context"
	"errors"
	"testing"
	"time"

	catalogbiz "github.com/muidea/workorch/internal/modules/blocks/catalog/biz"

	magicevent "github.com/muidea/magicCommon/event"
	memorycommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	runcommon "github.com/muidea/workorch/internal/modules/blocks/run/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	memoryrepo "github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchrepo"
)

func TestModuleConfigureRequiresOwnerRepositoryBundle(t *testing.T) {
	if err := New().Configure(catalogbiz.Dependencies{}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("Configure err = %v, want invalid argument", err)
	}
	if err := New().Configure(catalogbiz.Dependencies{
		Souls: memoryrepo.NewSoulRepository(), Skills: memoryrepo.NewSkillRepository(), MCPRegistry: memoryrepo.NewMCPRegistryRepository(), MemoryOwner: memoryrepo.NewMemoryOwnerRepositorySet().OwnerRepositories(),
	}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("Configure without EventHub err = %v, want invalid argument", err)
	}
}

func TestMemoryRecallTraceCommandsAcceptContractPayloads(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	traces := memoryrepo.NewMemoryRecallTraceRepository()
	module := New()
	if err := module.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) {
		d.MemoryOwner = memoryTestOwnerRepositories(memoryrepo.NewMemoryItemRepository(), traces)
		d.EventHub = hub
	})); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(context.Background()); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})
	traceID := common.MemoryRecallTraceID("trace-contract")
	const observerID = "/memory/consumers/blocks/memory/module-test"
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, hub)
	notifications := make(chan catalogevents.MemoryRecallRecordedData, 1)
	observer.Subscribe(catalogevents.TopicMemoryRecallRecorded, func(event magicevent.Event, result magicevent.Result) {
		if data, ok := event.Data().(catalogevents.MemoryRecallRecordedData); ok {
			notifications <- data
		}
		if result != nil {
			result.Set(nil, nil)
		}
	})
	t.Cleanup(func() { observer.Unsubscribe(catalogevents.TopicMemoryRecallRecorded) })

	response := hub.Send(magicevent.NewEventWithContext(
		catalogevents.TopicMemoryRecallTraceCommandUpsert,
		runcommon.ModuleID,
		catalogevents.CommandDestination,
		magicevent.NewHeader(),
		ctx,
		catalogevents.UpsertMemoryRecallTraceCommand{
			TraceID:            traceID,
			WorkspaceID:        "ws-trace-contract",
			RunID:              "run-trace-contract",
			Stage:              "planning",
			Source:             "activation",
			Policy:             "test_selection",
			Status:             "selected",
			CandidateMemoryIDs: []common.MemoryID{"mem-selected", "mem-excluded"},
			SelectedMemoryIDs:  []common.MemoryID{"mem-selected"},
			ExcludedMemoryIDs:  []common.MemoryID{"mem-excluded"},
			TypeQuota:          []workorchgovernancecontract.TypeQuotaEntry{{Type: "episodic", Quota: 1}},
			SelectionScores: []workorchgovernancecontract.RecallSelectionScore{{
				ID:     "mem-selected",
				Score:  100,
				Reason: "selected_within_context_budget",
			}, {
				ID:     "mem-excluded",
				Score:  10,
				Reason: "excluded_low_value_process_memory",
			}},
			RetrievedMemoryIDs: []common.MemoryID{"mem-selected"},
			RetrievedMemoryHits: []workorchgovernancecontract.RecallHit{{
				ID:              "mem-selected",
				Summary:         "hit",
				VectorScore:     0.91,
				VectorDimension: 4,
			}},
			ContextBudget: workorchgovernancecontract.RecallContextBudget{
				MaxItems: 8, MaxBytes: 16 * 1024, MaxEstimatedTokens: 4096,
				UsedItems: 1, UsedBytes: 3, EstimatedTokens: 1,
			},
		},
	))
	if response == nil {
		t.Fatal("upsert response is nil")
	}
	if response.Error() != nil {
		t.Fatalf("upsert error = %v", response.Error())
	}
	select {
	case data := <-notifications:
		if data.TraceID != traceID || data.WorkspaceID != "ws-trace-contract" || data.RunID != "run-trace-contract" || data.Stage != "planning" {
			t.Fatalf("recall notification = %+v, want typed trace scope", data)
		}
		if data.SelectionEvidence == nil || len(data.SelectionEvidence.CandidateMemoryIDs) != 2 || len(data.SelectionEvidence.ExcludedMemoryIDs) != 1 || data.SelectionEvidence.ContextBudget.UsedItems != 1 {
			t.Fatalf("recall notification selection evidence = %+v", data.SelectionEvidence)
		}
	case <-time.After(time.Second):
		t.Fatal("typed memory recall notification not received")
	}
	stored, err := traces.Get(ctx, traceID)
	if err != nil {
		t.Fatalf("stored trace: %v", err)
	}
	if stored.Stage != "planning" || stored.TypeQuota["episodic"] != 1 || len(stored.RetrievedMemoryHits) != 1 || stored.RetrievedMemoryHits[0].ID != "mem-selected" {
		t.Fatalf("stored trace = %+v, want command fields", stored)
	}
	if len(stored.SelectedMemoryIDs) != 1 || stored.SelectedMemoryIDs[0] != "mem-selected" ||
		len(stored.ExcludedMemoryIDs) != 1 || stored.ExcludedMemoryIDs[0] != "mem-excluded" ||
		len(stored.SelectionScores) != 2 || stored.SelectionScores[1].ID != "mem-excluded" ||
		stored.SelectionScores[1].Reason != "excluded_low_value_process_memory" {
		t.Fatalf("stored trace = %+v, want selected/excluded recall audit fields", stored)
	}
}

func TestMemoryRecallTraceUpsertAcceptsOnlyRunSourceWithoutForgedMutation(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	repositories := memoryrepo.NewMemoryOwnerRepositorySet()
	module := New()
	if err := module.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) { d.MemoryOwner = repositories.OwnerRepositories(); d.EventHub = hub })); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = module.Stop(ctx)
		hub.Terminate(ctx)
	})

	command := catalogevents.UpsertMemoryRecallTraceCommand{
		TraceID: "trace-source-guard", WorkspaceID: "ws-source-guard", RunID: "run-source-guard",
		Source: "recovery", Policy: "recovery", Status: "inherited", Reason: "stable",
		OccurredAt: "2026-08-30T00:00:00Z",
	}
	if err := command.Validate(); err != nil {
		t.Fatalf("production-valid trace command: %v", err)
	}
	bound := common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)
	forged := hub.Send(magicevent.NewEventWithContext(
		catalogevents.TopicMemoryRecallTraceCommandUpsert, "application/workorchd/appservice", catalogevents.CommandDestination,
		magicevent.NewHeader(), bound, command,
	))
	if forged == nil || forged.Error() == nil || !errors.Is(forged.Error().Cause, common.ErrInvalidArgument) {
		t.Fatalf("forged Run source result = %+v, want invalid argument", forged)
	}
	if _, err := repositories.RecallTraces.Get(bound, command.TraceID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("forged Run source persisted recall trace: %v", err)
	}

	accepted := hub.Send(magicevent.NewEventWithContext(
		catalogevents.TopicMemoryRecallTraceCommandUpsert, runcommon.ModuleID, catalogevents.CommandDestination,
		magicevent.NewHeader(), bound, command,
	))
	if accepted == nil || accepted.Error() != nil {
		t.Fatalf("Run source result = %+v", accepted)
	}
	data, err := accepted.Get()
	if err != nil {
		t.Fatal(err)
	}
	response, ok := data.(catalogevents.UpsertMemoryRecallTraceResult)
	if !ok || response.Disposition != catalogevents.MemoryRecallTraceRecorded || response.Validate(command.WorkspaceID, command.RunID, command.TraceID) != nil {
		t.Fatalf("Run source response = %#v", data)
	}
	if _, err := repositories.RecallTraces.Get(bound, command.TraceID); err != nil {
		t.Fatalf("Run source did not persist recall trace: %v", err)
	}
}

func TestMemoryRecallTraceOwnerEnforcesScopeAndImmutableReplay(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	traces := memoryrepo.NewMemoryRecallTraceRepository()
	module := New()
	if err := module.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) {
		d.MemoryOwner = memoryTestOwnerRepositories(memoryrepo.NewMemoryItemRepository(), traces)
		d.EventHub = hub
	})); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = module.Stop(ctx)
		hub.Terminate(ctx)
	})

	const observerID = "/memory/consumers/blocks/memory/replay-test"
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, hub)
	notifications := make(chan catalogevents.MemoryRecallRecordedData, 4)
	observer.Subscribe(catalogevents.TopicMemoryRecallRecorded, func(event magicevent.Event, result magicevent.Result) {
		if data, ok := event.Data().(catalogevents.MemoryRecallRecordedData); ok {
			notifications <- data
		}
		if result != nil {
			result.Set(nil, nil)
		}
	})
	t.Cleanup(func() { observer.Unsubscribe(catalogevents.TopicMemoryRecallRecorded) })

	command := catalogevents.UpsertMemoryRecallTraceCommand{
		TraceID: "trace-replay", WorkspaceID: "ws-a", RunID: "run-a", Source: "recovery",
		Policy: "recovery", Status: "inherited", Reason: "stable", OccurredAt: "2026-08-19T00:00:00Z",
	}
	first := sendMemoryOwnerResult[catalogevents.UpsertMemoryRecallTraceResult](t, ctx, hub, catalogevents.TopicMemoryRecallTraceCommandUpsert, command)
	if first.Disposition != catalogevents.MemoryRecallTraceRecorded {
		t.Fatalf("first disposition = %q, want recorded", first.Disposition)
	}
	select {
	case <-notifications:
	case <-time.After(time.Second):
		t.Fatal("first recall notification not received")
	}

	duplicate := sendMemoryOwnerResult[catalogevents.UpsertMemoryRecallTraceResult](t, ctx, hub, catalogevents.TopicMemoryRecallTraceCommandUpsert, command)
	if duplicate.Disposition != catalogevents.MemoryRecallTraceDuplicate {
		t.Fatalf("duplicate disposition = %q, want duplicate", duplicate.Disposition)
	}
	select {
	case data := <-notifications:
		t.Fatalf("duplicate replay emitted notification: %+v", data)
	case <-time.After(75 * time.Millisecond):
	}

	conflict := command
	conflict.Reason = "mutated history"
	response := hub.Send(magicevent.NewEventWithContext(catalogevents.TopicMemoryRecallTraceCommandUpsert, runcommon.ModuleID, catalogevents.CommandDestination, magicevent.NewHeader(), ctx, conflict))
	if response == nil || response.Error() == nil {
		t.Fatal("conflicting recall replay was accepted")
	}
	stored, err := traces.Get(common.ContextWithRuntimeWorkspaceID(ctx, "ws-a"), command.TraceID)
	if err != nil {
		t.Fatalf("read stable recall trace: %v", err)
	}
	if stored.Reason != command.Reason {
		t.Fatalf("conflicting replay overwrote trace: %+v", stored)
	}

	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Catalog == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	if _, err := views.Catalog.ListMemoryRecallTraces(ctx, workorchprojectioncontract.MemoryRecallTraceQuery{}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("empty-scope trace list error = %v, want ErrInvalidArgument", err)
	}
	mismatchedContext := common.ContextWithRuntimeWorkspaceID(ctx, "ws-b")
	if _, err := views.Catalog.ListMemoryRecallTraces(mismatchedContext, workorchprojectioncontract.MemoryRecallTraceQuery{WorkspaceID: "ws-a", RunID: command.RunID}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("mismatched command/context scope error = %v, want conflict", err)
	}

	secondWorkspace := command
	secondWorkspace.WorkspaceID = "ws-b"
	secondWorkspace.RunID = "run-b"
	secondWorkspace.Reason = "workspace b"
	second := sendMemoryOwnerResult[catalogevents.UpsertMemoryRecallTraceResult](t, ctx, hub, catalogevents.TopicMemoryRecallTraceCommandUpsert, secondWorkspace)
	if second.Disposition != catalogevents.MemoryRecallTraceRecorded {
		t.Fatalf("same trace ID in another workspace disposition = %q", second.Disposition)
	}
	for workspaceID, want := range map[common.WorkspaceID]struct {
		runID  common.RunID
		reason string
	}{
		"ws-a": {runID: "run-a", reason: "stable"},
		"ws-b": {runID: "run-b", reason: "workspace b"},
	} {
		list, err := views.Catalog.ListMemoryRecallTraces(ctx, workorchprojectioncontract.MemoryRecallTraceQuery{WorkspaceID: workspaceID, RunID: want.runID})
		if err != nil || len(list) != 1 || list[0].ID != command.TraceID || list[0].Reason != want.reason {
			t.Fatalf("workspace %s trace = %+v, err=%v", workspaceID, list, err)
		}
	}
}

func TestMemoryRecallTraceOwnerPreservesScopeWithFileBackend(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	repositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(t.TempDir())
	module := New()
	if err := module.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) { d.MemoryOwner = repositories.MemoryOwner; d.EventHub = hub })); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = module.Stop(ctx)
		hub.Terminate(ctx)
	})

	base := catalogevents.UpsertMemoryRecallTraceCommand{TraceID: "trace-local", WorkspaceID: "ws-file-a", RunID: "run-a", Source: "recovery", Reason: "workspace a"}
	sendMemoryOwnerResult[catalogevents.UpsertMemoryRecallTraceResult](t, ctx, hub, catalogevents.TopicMemoryRecallTraceCommandUpsert, base)
	other := base
	other.WorkspaceID, other.RunID, other.Reason = "ws-file-b", "run-b", "workspace b"
	sendMemoryOwnerResult[catalogevents.UpsertMemoryRecallTraceResult](t, ctx, hub, catalogevents.TopicMemoryRecallTraceCommandUpsert, other)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Catalog == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	for workspaceID, want := range map[common.WorkspaceID]struct {
		runID  common.RunID
		reason string
	}{
		"ws-file-a": {runID: "run-a", reason: "workspace a"},
		"ws-file-b": {runID: "run-b", reason: "workspace b"},
	} {
		list, err := views.Catalog.ListMemoryRecallTraces(ctx, workorchprojectioncontract.MemoryRecallTraceQuery{WorkspaceID: workspaceID, RunID: want.runID})
		if err != nil || len(list) != 1 || list[0].ID != base.TraceID || list[0].Reason != want.reason {
			t.Fatalf("file workspace %s trace = %+v, err=%v", workspaceID, list, err)
		}
	}
}

func TestMemoryRecallTraceExactReplayAndConflictSurviveFileOwnerReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	command := catalogevents.UpsertMemoryRecallTraceCommand{
		TraceID: "trace-file-replay", WorkspaceID: "ws-file-replay", RunID: "run-file-replay",
		Source: "recovery", Policy: "recovery", Status: "inherited", Reason: "sealed recall",
		OccurredAt: "2026-08-30T00:00:00Z",
	}
	bound := common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID)

	firstRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	firstHub := magicevent.NewHub(16)
	first := New()
	if err := first.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) { d.MemoryOwner = firstRepositories.MemoryOwner; d.EventHub = firstHub })); err != nil {
		t.Fatalf("configure first owner: %v", err)
	}
	if err := first.Start(); err != nil {
		t.Fatalf("start first owner: %v", err)
	}
	created := sendMemoryOwnerResult[catalogevents.UpsertMemoryRecallTraceResult](t, bound, firstHub, catalogevents.TopicMemoryRecallTraceCommandUpsert, command)
	if created.Disposition != catalogevents.MemoryRecallTraceRecorded {
		t.Fatalf("first disposition = %q, want recorded", created.Disposition)
	}
	if err := first.Stop(ctx); err != nil {
		t.Fatalf("stop first owner: %v", err)
	}
	firstHub.Terminate(ctx)

	secondRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	secondHub := magicevent.NewHub(16)
	second := New()
	if err := second.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) {
		d.MemoryOwner = secondRepositories.MemoryOwner
		d.EventHub = secondHub
	})); err != nil {
		t.Fatalf("configure reopened owner: %v", err)
	}
	if err := second.Start(); err != nil {
		t.Fatalf("start reopened owner: %v", err)
	}
	t.Cleanup(func() {
		_ = second.Stop(context.Background())
		secondHub.Terminate(context.Background())
	})

	duplicate := sendMemoryOwnerResult[catalogevents.UpsertMemoryRecallTraceResult](t, bound, secondHub, catalogevents.TopicMemoryRecallTraceCommandUpsert, command)
	if duplicate.Disposition != catalogevents.MemoryRecallTraceDuplicate {
		t.Fatalf("reopened replay disposition = %q, want duplicate", duplicate.Disposition)
	}
	drift := command
	drift.Reason = "drifted recall"
	response := secondHub.Send(magicevent.NewEventWithContext(
		catalogevents.TopicMemoryRecallTraceCommandUpsert, runcommon.ModuleID, catalogevents.CommandDestination,
		magicevent.NewHeader(), bound, drift,
	))
	if response == nil || !errors.Is(response.Error(), common.ErrConflict) {
		t.Fatalf("reopened drift response = %v, want conflict", response)
	}
	stored, err := secondRepositories.MemoryRecallTraces.Get(bound, command.TraceID)
	if err != nil {
		t.Fatalf("load reopened trace: %v", err)
	}
	if stored.Reason != command.Reason || stored.RunID != command.RunID {
		t.Fatalf("reopened drift changed trace = %+v", stored)
	}
}

func TestMemoryItemOwnerEnforcesWorkspaceScope(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	module := New()
	if err := module.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) {
		d.MemoryOwner = memoryrepo.NewMemoryOwnerRepositorySet().OwnerRepositories()
		d.EventHub = hub
	})); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = module.Stop(ctx)
		hub.Terminate(ctx)
	})

	base := catalogevents.CreateMemoryCommand{
		MemoryID: "memory-local", WorkspaceID: "ws-item-a", SourceType: memorycommon.MemorySourceUser,
		MemoryType: memorycommon.MemoryTypeProjectContext, Summary: "workspace a",
	}
	sendMemoryOwnerResult[catalogevents.CreateMemoryResult](t, ctx, hub, catalogevents.TopicMemoryCommandCreate, base)
	other := base
	other.WorkspaceID, other.Summary = "ws-item-b", "workspace b"
	sendMemoryOwnerResult[catalogevents.CreateMemoryResult](t, ctx, hub, catalogevents.TopicMemoryCommandCreate, other)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Catalog == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	for workspaceID, wantSummary := range map[common.WorkspaceID]string{"ws-item-a": "workspace a", "ws-item-b": "workspace b"} {
		item, err := views.Catalog.GetMemory(ctx, workspaceID, base.MemoryID)
		if err != nil || item.WorkspaceID != workspaceID || item.Summary != wantSummary {
			t.Fatalf("workspace %s memory = %+v err=%v", workspaceID, item, err)
		}
	}

	for _, command := range []struct {
		topic string
		data  any
	}{
		{catalogevents.TopicMemoryCommandCreate, catalogevents.CreateMemoryCommand{MemoryID: "memory-empty-create", SourceType: memorycommon.MemorySourceUser, MemoryType: memorycommon.MemoryTypeProjectContext, Summary: "empty scope"}},
		{catalogevents.TopicMemoryCommandListByWorkspace, catalogevents.ListMemoryByWorkspaceCommand{}},
		{catalogevents.TopicMemoryCommandUpdate, catalogevents.UpdateMemoryCommand{MemoryID: base.MemoryID, SourceType: memorycommon.MemorySourceUser, MemoryType: memorycommon.MemoryTypeProjectContext, Summary: "empty scope"}},
		{catalogevents.TopicMemoryCommandDelete, catalogevents.DeleteMemoryCommand{MemoryID: base.MemoryID}},
	} {
		response := hub.Send(magicevent.NewEventWithContext(command.topic, "test", catalogevents.CommandDestination, magicevent.NewHeader(), ctx, command.data))
		if response == nil || !errors.Is(response.Error(), common.ErrInvalidArgument) {
			t.Fatalf("empty-scope %s error = %v, want invalid argument", command.topic, response)
		}
	}
	if _, err := views.Catalog.GetMemory(ctx, "", base.MemoryID); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("empty-scope GetMemory err = %v, want ErrInvalidArgument", err)
	}
	if _, err := views.Catalog.SearchMemories(ctx, workorchprojectioncontract.MemorySearchQuery{}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("empty-scope SearchMemories err = %v, want ErrInvalidArgument", err)
	}

	mismatchedContext := common.ContextWithRuntimeWorkspaceID(ctx, "ws-item-b")
	if _, err := views.Catalog.GetMemory(mismatchedContext, "ws-item-a", base.MemoryID); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("mismatched item command/context error = %v, want conflict", err)
	}

	onlyA := base
	onlyA.MemoryID, onlyA.Summary = "memory-only-a", "only workspace a"
	sendMemoryOwnerResult[catalogevents.CreateMemoryResult](t, ctx, hub, catalogevents.TopicMemoryCommandCreate, onlyA)
	wrongDelete := hub.Send(magicevent.NewEventWithContext(
		catalogevents.TopicMemoryCommandDelete, "test", catalogevents.CommandDestination, magicevent.NewHeader(), ctx,
		catalogevents.DeleteMemoryCommand{WorkspaceID: "ws-item-b", MemoryID: onlyA.MemoryID},
	))
	if wrongDelete == nil || wrongDelete.Error() == nil {
		t.Fatal("cross-workspace memory delete was accepted")
	}
	item, err := views.Catalog.GetMemory(ctx, "ws-item-a", onlyA.MemoryID)
	if err != nil || item.Summary != onlyA.Summary {
		t.Fatalf("cross-workspace delete changed source memory: %+v err=%v", item, err)
	}
}

func TestMemoryOwnerCommandsPublishLifecycleNotifications(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(32)
	t.Cleanup(func() { hub.Terminate(ctx) })
	module := New()
	if err := module.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) {
		d.MemoryOwner = memoryrepo.NewMemoryOwnerRepositorySet().OwnerRepositories()
		d.EventHub = hub
	})); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })

	const observerID = "/memory/consumers/blocks/memory/owner-test"
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, hub)
	received := make(chan struct {
		topic string
		data  catalogevents.MemoryChangedData
	}, 3)
	for _, topic := range []string{catalogevents.TopicMemoryCreated, catalogevents.TopicMemoryUpdated, catalogevents.TopicMemoryDeleted} {
		topic := topic
		observer.Subscribe(topic, func(event magicevent.Event, result magicevent.Result) {
			if data, ok := event.Data().(catalogevents.MemoryChangedData); ok {
				received <- struct {
					topic string
					data  catalogevents.MemoryChangedData
				}{topic: topic, data: data}
			}
			if result != nil {
				result.Set(nil, nil)
			}
		})
	}
	t.Cleanup(func() {
		observer.Unsubscribe(catalogevents.TopicMemoryCreated)
		observer.Unsubscribe(catalogevents.TopicMemoryUpdated)
		observer.Unsubscribe(catalogevents.TopicMemoryDeleted)
	})

	command := catalogevents.CreateMemoryCommand{
		MemoryID: "memory-owner-notify", WorkspaceID: "ws-memory-owner-notify", RunID: "run-memory-owner-notify",
		SourceType: memorycommon.MemorySourceRun, SourceRef: "step-memory-owner-notify",
		MemoryType: memorycommon.MemoryTypeRunSummary, Summary: "created memory", Content: "created content",
		Tags: []string{"owner"}, Importance: 50, Confidence: 60, Visibility: "workspace",
	}
	sendMemoryOwnerCommand(t, ctx, hub, catalogevents.TopicMemoryCommandCreate, command)
	created := receiveMemoryNotification(t, received)
	if created.topic != catalogevents.TopicMemoryCreated || created.data.MemoryID != command.MemoryID || created.data.Summary != command.Summary {
		t.Fatalf("created notification = %+v", created)
	}

	command.Summary = "updated memory"
	sendMemoryOwnerCommand(t, ctx, hub, catalogevents.TopicMemoryCommandUpdate, catalogevents.UpdateMemoryCommand(command))
	updated := receiveMemoryNotification(t, received)
	if updated.topic != catalogevents.TopicMemoryUpdated || updated.data.Summary != command.Summary {
		t.Fatalf("updated notification = %+v", updated)
	}

	sendMemoryOwnerCommand(t, ctx, hub, catalogevents.TopicMemoryCommandDelete, catalogevents.DeleteMemoryCommand{WorkspaceID: command.WorkspaceID, MemoryID: command.MemoryID})
	deleted := receiveMemoryNotification(t, received)
	if deleted.topic != catalogevents.TopicMemoryDeleted || deleted.data.MemoryID != command.MemoryID || deleted.data.WorkspaceID != command.WorkspaceID {
		t.Fatalf("deleted notification = %+v", deleted)
	}
}

func TestMemoryOwnerDoesNotPublishWhenRepositoryCommitFails(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	commitErr := errors.New("memory repository unavailable")
	module := New()
	if err := module.Configure(catalogModuleContractDependencies(func(d *catalogbiz.Dependencies) {
		d.MemoryOwner = memoryTestOwnerRepositories(
			&failingMemoryItemRepository{MemoryItemRepository: memoryrepo.NewMemoryItemRepository(), failures: 1, err: commitErr},
			&failingMemoryRecallTraceRepository{MemoryRecallTraceRepository: memoryrepo.NewMemoryRecallTraceRepository(), failures: 1, err: commitErr},
		)
		d.EventHub = hub
	})); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = module.Stop(ctx)
		hub.Terminate(ctx)
	})

	const observerID = "/memory/consumers/blocks/memory/commit-failure-test"
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, hub)
	notifications := make(chan string, 2)
	for _, topic := range []string{catalogevents.TopicMemoryCreated, catalogevents.TopicMemoryRecallRecorded} {
		topic := topic
		observer.Subscribe(topic, func(_ magicevent.Event, result magicevent.Result) {
			notifications <- topic
			if result != nil {
				result.Set(nil, nil)
			}
		})
	}
	t.Cleanup(func() {
		observer.Unsubscribe(catalogevents.TopicMemoryCreated)
		observer.Unsubscribe(catalogevents.TopicMemoryRecallRecorded)
	})

	commands := []struct {
		topic string
		data  any
	}{
		{catalogevents.TopicMemoryCommandCreate, catalogevents.CreateMemoryCommand{
			MemoryID: "memory-failed", WorkspaceID: "ws-failed", SourceType: memorycommon.MemorySourceUser,
			MemoryType: memorycommon.MemoryTypeProjectContext, Summary: "must not publish",
		}},
		{catalogevents.TopicMemoryRecallTraceCommandUpsert, catalogevents.UpsertMemoryRecallTraceCommand{
			TraceID: "trace-failed", WorkspaceID: "ws-failed", RunID: "run-failed", Source: "recovery",
		}},
	}
	for _, command := range commands {
		response := hub.Send(magicevent.NewEventWithContext(command.topic, memoryTestCommandSource(command.topic), catalogevents.CommandDestination, magicevent.NewHeader(), ctx, command.data))
		if response == nil || !errors.Is(response.Error(), commitErr) {
			t.Fatalf("%s error = %v, want repository failure", command.topic, response)
		}
	}
	select {
	case topic := <-notifications:
		t.Fatalf("repository failure published %s", topic)
	case <-time.After(75 * time.Millisecond):
	}
	for _, command := range commands {
		response := hub.Send(magicevent.NewEventWithContext(command.topic, memoryTestCommandSource(command.topic), catalogevents.CommandDestination, magicevent.NewHeader(), ctx, command.data))
		if response == nil || response.Error() != nil {
			t.Fatalf("recovered %s error = %v", command.topic, response)
		}
	}
	seen := map[string]int{}
	for len(seen) < 2 {
		select {
		case topic := <-notifications:
			seen[topic]++
		case <-time.After(time.Second):
			t.Fatalf("recovered notifications = %#v", seen)
		}
	}
	if seen[catalogevents.TopicMemoryCreated] != 1 || seen[catalogevents.TopicMemoryRecallRecorded] != 1 {
		t.Fatalf("recovered notifications = %#v, want one each", seen)
	}
}

func sendMemoryOwnerCommand[Command any](t *testing.T, ctx context.Context, hub magicevent.Hub, topic string, command Command) {
	t.Helper()
	result := hub.Send(magicevent.NewEventWithContext(topic, memoryTestCommandSource(topic), catalogevents.CommandDestination, magicevent.NewHeader(), ctx, command))
	if result == nil || result.Error() != nil {
		t.Fatalf("send %s: %v", topic, result)
	}
}

func sendMemoryOwnerResult[Result any, Command any](t *testing.T, ctx context.Context, hub magicevent.Hub, topic string, command Command) Result {
	t.Helper()
	response := hub.Send(magicevent.NewEventWithContext(topic, memoryTestCommandSource(topic), catalogevents.CommandDestination, magicevent.NewHeader(), ctx, command))
	if response == nil || response.Error() != nil {
		t.Fatalf("send %s: %v", topic, response)
	}
	data, err := response.Get()
	if err != nil {
		t.Fatalf("read %s response: %v", topic, err)
	}
	ret, ok := data.(Result)
	if !ok {
		t.Fatalf("%s result type = %T", topic, data)
	}
	return ret
}

func memoryTestCommandSource(topic string) string {
	if topic == catalogevents.TopicMemoryRecallTraceCommandUpsert {
		return runcommon.ModuleID
	}
	return "test"
}

func receiveMemoryNotification(t *testing.T, received <-chan struct {
	topic string
	data  catalogevents.MemoryChangedData
}) struct {
	topic string
	data  catalogevents.MemoryChangedData
} {
	t.Helper()
	select {
	case item := <-received:
		return item
	case <-time.After(time.Second):
		t.Fatal("typed memory notification not received")
		return struct {
			topic string
			data  catalogevents.MemoryChangedData
		}{}
	}
}

type memoryTestBoundItems struct {
	repository.MemoryItemRepository
	binding repository.OwnerRepositoryBinding
}

func (r memoryTestBoundItems) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type memoryTestBoundTraces struct {
	repository.MemoryRecallTraceRepository
	binding repository.OwnerRepositoryBinding
}

func (r memoryTestBoundTraces) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type memoryTestBackend struct {
	binding repository.OwnerRepositoryBinding
	items   repository.MemoryItemRepository
	traces  repository.MemoryRecallTraceRepository
}

func (b memoryTestBackend) MemoryOwnerBinding() repository.OwnerRepositoryBinding { return b.binding }
func (b memoryTestBackend) MemoryOwnerItems() repository.MemoryItemRepository     { return b.items }
func (b memoryTestBackend) MemoryOwnerRecallTraces() repository.MemoryRecallTraceRepository {
	return b.traces
}

func memoryTestOwnerRepositories(items repository.MemoryItemRepository, traces repository.MemoryRecallTraceRepository) repository.MemoryOwnerRepositories {
	binding := repository.NewMemoryOwnerRepositoryBinding()
	owner, err := repository.NewMemoryOwnerRepositories(memoryTestBackend{
		binding: binding,
		items:   memoryTestBoundItems{MemoryItemRepository: items, binding: binding},
		traces:  memoryTestBoundTraces{MemoryRecallTraceRepository: traces, binding: binding},
	})
	if err != nil {
		panic(err)
	}
	return owner
}

type failingMemoryItemRepository struct {
	repository.MemoryItemRepository
	failures int
	err      error
}

func (r *failingMemoryItemRepository) Create(ctx context.Context, item *catalogmodel.MemoryItem) error {
	if r.failures > 0 {
		r.failures--
		return r.err
	}
	return r.MemoryItemRepository.Create(ctx, item)
}

type failingMemoryRecallTraceRepository struct {
	repository.MemoryRecallTraceRepository
	failures int
	err      error
}

func (r *failingMemoryRecallTraceRepository) Create(ctx context.Context, item *catalogmodel.MemoryRecallTrace) error {
	if r.failures > 0 {
		r.failures--
		return r.err
	}
	return r.MemoryRecallTraceRepository.Create(ctx, item)
}
