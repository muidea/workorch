package eventstream

import (
	"context"
	"errors"
	"testing"

	eventstreambiz "github.com/muidea/workorch/internal/modules/blocks/eventstream/biz"

	magicevent "github.com/muidea/magicCommon/event"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"

	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func sendEventStreamTestCommand[Command any, Response any](ctx context.Context, rawHub magicevent.Hub, topic string, command Command) (Response, error) {
	return sendEventStreamTestCommandFrom[Command, Response](ctx, rawHub, topic, "application/workorchd", command)
}

func sendEventStreamTestCommandFrom[Command any, Response any](ctx context.Context, rawHub magicevent.Hub, topic, source string, command Command) (Response, error) {
	var zero Response
	ev := magicevent.NewEventWithContext(topic, source, eventstreamevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	result := rawHub.Send(ev)
	if result == nil {
		return zero, common.ErrInvalidArgument
	}
	if err := result.Error(); err != nil {
		if err.Cause != nil {
			return zero, err.Cause
		}
		return zero, err
	}
	data, err := result.Get()
	if err != nil {
		return zero, err
	}
	response, ok := data.(Response)
	if !ok {
		return zero, common.ErrInvalidArgument
	}
	return response, nil
}

func TestModuleIdentityConfigureStartStopContract(t *testing.T) {
	module := New()
	if module.ID() != ModuleID {
		t.Fatalf("ID = %q, want %q", module.ID(), ModuleID)
	}
	if err := module.Start(); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("Start before Configure err = %v, want invalid argument", err)
	}
	if err := module.Configure(eventstreamModuleContractDependencies()); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if module.bizPtr == nil {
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

func TestModuleConfigureRequiresCoreDependencies(t *testing.T) {
	base := eventstreamModuleContractDependencies()
	tests := []struct {
		name string
		deps eventstreambiz.Dependencies
	}{
		{name: "missing owner bundle", deps: eventstreambiz.Dependencies{EventHub: base.EventHub}},
		{name: "missing event hub", deps: func() eventstreambiz.Dependencies { d := base; d.EventHub = nil; return d }()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := New().Configure(tc.deps); !errors.Is(err, common.ErrInvalidArgument) {
				t.Fatalf("Configure err = %v, want invalid argument", err)
			}
		})
	}
}

func TestModuleRunIsIdempotentAndTeardownUnsubscribes(t *testing.T) {
	ctx := context.Background()
	module := New()
	owner := memory.NewEventStreamOwnerRepositorySet()
	if err := module.Configure(eventstreambiz.Dependencies{OwnerRepositories: eventStreamTestOwnerRepositories(
		owner.EventRecords), EventHub: magicevent.NewHub(16)}); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if err := module.Stop(ctx); err != nil {
		t.Fatalf("Teardown: %v", err)
	}
	if module.bizPtr != nil {
		t.Fatalf("module subscriptions were not cleared: %+v", module)
	}
}

func eventstreamModuleContractDependencies() eventstreambiz.Dependencies {
	owner := memory.NewEventStreamOwnerRepositorySet()
	return eventstreambiz.Dependencies{OwnerRepositories: eventStreamTestOwnerRepositories(
		owner.EventRecords), EventHub: magicevent.NewHub(16)}

}

func eventstreamModulePersistedRecord(id common.EventRecordID, workspaceID common.WorkspaceID, revision int64) *eventstreammodel.EventRecord {
	return &eventstreammodel.EventRecord{
		ID: id, Version: "workorch.event", Topic: "/test", OccurredAt: "2026-08-30T00:00:00Z",
		SourceModule: "blocks/test", SubjectType: "test", SubjectID: string(id), WorkspaceID: workspaceID,
		StreamPosition: revision, Revision: revision,
	}
}

func TestListEventsCommandUsesConcreteBoundedResult(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	owner := memory.NewEventStreamOwnerRepositorySet()
	repo := owner.EventRecords
	workspaceID := common.WorkspaceID("ws-eventstream-list")
	for _, item := range []*eventstreammodel.EventRecord{
		eventstreamModulePersistedRecord("event-list-1", workspaceID, 1),
		eventstreamModulePersistedRecord("event-list-2", workspaceID, 2),
	} {
		if err := repo.Append(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	module := New()
	if err := module.Configure(eventstreambiz.Dependencies{OwnerRepositories: eventStreamTestOwnerRepositories(repo), EventHub: rawHub}); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })

	views, err := workorchdeps.ResolveDisplayReadViews(rawHub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.EventStream == nil {
		t.Fatalf("resolve display read views = (%+v, %v)", views, err)
	}
	records, err := views.EventStream.ListEvents(ctx, workorchprojectioncontract.EventRecordQuery{WorkspaceID: workspaceID, Limit: 1})
	if err != nil || len(records) != 1 || records[0].ID != "event-list-2" {
		t.Fatalf("list response = %+v err=%v", records, err)
	}
	if _, err := views.EventStream.ListEvents(ctx, workorchprojectioncontract.EventRecordQuery{WorkspaceID: workspaceID, Limit: eventstreamevents.MaxListLimit + 1}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("oversized list err = %v, want invalid argument", err)
	}
}

func TestHighWatermarksCommandReadsPersistedWorkspaceRevisions(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	owner := memory.NewEventStreamOwnerRepositorySet()
	repo := owner.EventRecords
	for _, item := range []*eventstreammodel.EventRecord{
		eventstreamModulePersistedRecord("event-a-1", "ws-a", 1),
		eventstreamModulePersistedRecord("event-a-7", "ws-a", 7),
		eventstreamModulePersistedRecord("event-b-3", "ws-b", 3),
	} {
		if err := repo.Append(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	module := New()
	if err := module.Configure(eventstreambiz.Dependencies{OwnerRepositories: eventStreamTestOwnerRepositories(repo), EventHub: rawHub}); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })
	views, err := workorchdeps.ResolveDisplayReadViews(rawHub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.EventStream == nil {
		t.Fatalf("resolve display read views = (%+v, %v)", views, err)
	}
	watermarks, err := views.EventStream.GetHighWatermarks(ctx, []common.WorkspaceID{"ws-b", "ws-a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(watermarks) != 2 || watermarks[0].WorkspaceID != "ws-a" || watermarks[0].Revision != 7 ||
		watermarks[1].WorkspaceID != "ws-b" || watermarks[1].Revision != 3 {
		t.Fatalf("high watermarks = %+v", watermarks)
	}
}
