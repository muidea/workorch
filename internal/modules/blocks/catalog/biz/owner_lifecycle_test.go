package catalog

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	events "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

type lifecycleFailureHub struct {
	magicevent.Hub
	subscribeCalls, unsubscribeCalls, failSubscribe, failUnsubscribe int
	failure                                                          *cd.Error
	panicUnsubscribe                                                 bool
}

func (h *lifecycleFailureHub) Subscribe(topic string, observer magicevent.Observer) *cd.Error {
	h.subscribeCalls++
	if h.subscribeCalls == h.failSubscribe {
		return h.failure
	}
	return h.Hub.Subscribe(topic, observer)
}

func (h *lifecycleFailureHub) Unsubscribe(topic string, observer magicevent.Observer) *cd.Error {
	h.unsubscribeCalls++
	if h.panicUnsubscribe {
		panic("unexpected unsubscribe panic")
	}
	if h.unsubscribeCalls == h.failUnsubscribe {
		return h.failure
	}
	return h.Hub.Unsubscribe(topic, observer)
}

func lifecycleEvent(ctx context.Context, topic, lane string) magicevent.Event {
	ev := magicevent.NewEventWithContext(topic, "test", ModuleID, nil, ctx, struct{}{})
	ev.BindLaneKey(lane)
	return ev
}

func lifecycleOwner(t *testing.T, hub magicevent.Hub) *Biz {
	t.Helper()
	b, err := newTestCatalogBiz(hub)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (m *Biz) hasActiveServices() bool {
	return m.soulSvc != nil && m.skillSvc != nil && m.mcpSvc != nil && m.memorySvc != nil
}

func (m *Biz) hasClearedServices() bool {
	return m.soulSvc == nil && m.skillSvc == nil && m.mcpSvc == nil && m.memorySvc == nil
}

func TestOwnerLifecyclePartialSubscriptionLedger(t *testing.T) {
	ctx := context.Background()
	probeHub := magicevent.NewHub(64)
	probe := lifecycleOwner(t, probeHub)
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	count := len(probe.topics)
	if err := probe.Teardown(ctx); err != nil {
		t.Fatal(err)
	}
	probeHub.Terminate(ctx)

	for n := 1; n <= count; n++ {
		t.Run(fmt.Sprintf("subscribe-fail-%d", n), func(t *testing.T) {
			hub := &lifecycleFailureHub{Hub: magicevent.NewHub(64), failSubscribe: n, failure: cd.NewError(cd.ResourceExhausted, "subscribe rejected")}
			defer hub.Terminate(ctx)
			b := lifecycleOwner(t, hub)
			if err := b.Start(); !errors.Is(err, hub.failure) {
				t.Fatalf("Start error = %v", err)
			}
			if b.started || len(b.topics) != n-1 || !b.hasActiveServices() {
				t.Fatal("partial start lost ledger or dependency")
			}
			if n > 1 {
				if err := b.Start(); !errors.Is(err, common.ErrConflict) {
					t.Fatalf("partial restart = %v", err)
				}
				if hub.subscribeCalls != n {
					t.Fatal("partial restart duplicated topics")
				}
			}
			if err := b.Teardown(ctx); err != nil {
				t.Fatal(err)
			}
			if hub.unsubscribeCalls != n-1 || !b.hasClearedServices() {
				t.Fatal("partial cleanup did not release exactly acquired topics")
			}
		})
	}

	for n := 1; n <= count; n++ {
		t.Run(fmt.Sprintf("unsubscribe-fail-%d", n), func(t *testing.T) {
			hub := &lifecycleFailureHub{Hub: magicevent.NewHub(64), failUnsubscribe: n, failure: cd.NewError(cd.Unexpected, "unsubscribe rejected")}
			b := lifecycleOwner(t, hub)
			if err := b.Start(); err != nil {
				t.Fatal(err)
			}
			if err := b.Teardown(ctx); !errors.Is(err, hub.failure) {
				t.Fatalf("Teardown error = %v", err)
			}
			if len(b.topics) != count-n+1 || !b.hasActiveServices() {
				t.Fatal("failed cleanup lost remaining resources")
			}
			hub.failUnsubscribe = 0
			if err := b.Teardown(ctx); err != nil {
				t.Fatal(err)
			}
			if len(b.topics) != 0 || !b.hasClearedServices() {
				t.Fatal("retry failed to release resources")
			}
			hub.Terminate(ctx)
		})
	}
}

func TestOwnerLifecycleWaitsForActualHandlerExit(t *testing.T) {
	cases := []struct {
		name       string
		mutTopic   string
		drainTopic string
	}{
		{name: "soul", mutTopic: events.TopicSoulCommandCreate, drainTopic: events.TopicSoulCommandValidateCapability},
		{name: "skill", mutTopic: events.TopicSkillCommandCreate, drainTopic: events.TopicObserveRegistryCatalog},
		{name: "mcpregistry", mutTopic: events.TopicMCPCommandCreateServer, drainTopic: events.TopicMCPCommandGetServer},
		{name: "memory", mutTopic: events.TopicMemoryCommandCreate, drainTopic: events.TopicMemoryCommandListByWorkspace},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			hub := magicevent.NewHub(16)
			b := lifecycleOwner(t, hub)
			entered, release, exited := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			t.Cleanup(func() { unblock(); _ = b.Teardown(ctx); hub.Terminate(ctx) })

			if err := b.subscribeOwner(tc.mutTopic, func(_ magicevent.Event, result magicevent.Result) {
				close(entered)
				<-release
				result.Set(struct{}{}, nil)
				close(exited)
			}); err != nil {
				t.Fatal(err)
			}
			if err := b.subscribeOwner(tc.drainTopic, func(_ magicevent.Event, result magicevent.Result) { result.Set(struct{}{}, nil) }); err != nil {
				t.Fatal(err)
			}
			callCtx, cancel := context.WithCancel(ctx)
			sent := make(chan struct{})
			go func() {
				defer close(sent)
				hub.Send(lifecycleEvent(callCtx, tc.mutTopic, "active-lane"))
			}()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("handler did not enter")
			}
			cancel()
			select {
			case <-sent:
				t.Fatal("Send cancellation incorrectly completed an executing handler")
			default:
			}
			b.BeginShutdown(ctx)
			short, stop := context.WithTimeout(ctx, 10*time.Millisecond)
			defer stop()
			if err := b.Teardown(short); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Teardown error = %v", err)
			}
			if !b.hasActiveServices() || len(b.topics) != 2 {
				t.Fatal("timeout released resources before actual exit")
			}
			queryCtx, queryCancel := context.WithTimeout(ctx, time.Second)
			defer queryCancel()
			query := hub.Send(lifecycleEvent(queryCtx, tc.drainTopic, "query-lane"))
			if err := query.Error(); err != nil {
				t.Fatalf("drain query = %v", err)
			}
			fresh := hub.Send(lifecycleEvent(queryCtx, tc.mutTopic, "fresh-lane"))
			if err := fresh.Error(); !errors.Is(err, basebiz.ErrLifecycleClosing) {
				t.Fatalf("fresh mutation = %v", err)
			}
			if err := b.Start(); !errors.Is(err, basebiz.ErrLifecycleClosing) {
				t.Fatalf("Start reopened closing owner = %v", err)
			}
			unblock()
			select {
			case <-exited:
			case <-time.After(time.Second):
				t.Fatal("handler did not exit")
			}
			retryCtx, retryCancel := context.WithTimeout(ctx, time.Second)
			defer retryCancel()
			if err := b.Teardown(retryCtx); err != nil {
				t.Fatal(err)
			}
			if _, err := b.enterOwner(true); !errors.Is(err, basebiz.ErrLifecycleClosing) {
				t.Fatalf("released drain = %v", err)
			}
		})
	}
}

func TestOwnerLifecycleUnknownPanicRetainsRetryableLedger(t *testing.T) {
	ctx := context.Background()
	hub := &lifecycleFailureHub{Hub: magicevent.NewHub(64), panicUnsubscribe: true}
	defer hub.Terminate(ctx)
	b := lifecycleOwner(t, hub)
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	count := len(b.topics)
	func() {
		defer func() {
			if recover() != "unexpected unsubscribe panic" {
				t.Fatal("unknown panic was swallowed or changed")
			}
		}()
		_ = b.Teardown(ctx)
	}()
	if b.releasing || !b.hasActiveServices() || len(b.topics) != count {
		t.Fatal("panic poisoned cleanup claim or lost ledger")
	}
	hub.panicUnsubscribe = false
	if err := b.Teardown(ctx); err != nil {
		t.Fatal(err)
	}
}
