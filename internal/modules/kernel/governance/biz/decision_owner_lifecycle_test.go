package governance

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	cd "github.com/muidea/magicCommon/def"
	"github.com/muidea/magicCommon/event"
	"github.com/muidea/magicCommon/task"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
)

type decisionLifecycleHub struct {
	event.Hub
	subs           int
	failAt         int
	unsubscribeErr *cd.Error
	panicValue     any
	removed        []string
}

func (h *decisionLifecycleHub) Subscribe(topic string, observer event.Observer) *cd.Error {
	h.subs++
	if h.panicValue != nil {
		panic(h.panicValue)
	}
	if h.subs == h.failAt {
		return cd.NewError(cd.ResourceExhausted, "subscription failed")
	}
	return h.Hub.Subscribe(topic, observer)
}
func (h *decisionLifecycleHub) Unsubscribe(topic string, observer event.Observer) *cd.Error {
	if h.panicValue != nil {
		panic(h.panicValue)
	}
	if h.unsubscribeErr != nil {
		return h.unsubscribeErr
	}
	if err := h.Hub.Unsubscribe(topic, observer); err != nil {
		return err
	}
	h.removed = append(h.removed, topic)
	return nil
}
func decisionLifecycleOwner(t *testing.T, hub event.Hub, background task.BackgroundRoutine) *Biz {
	t.Helper()
	repos := memory.NewDecisionOwnerRepositorySet()
	owner, err := newDecisionTestBiz(hub, background, repos.OwnerRepositories(), hub)
	if err != nil {
		t.Fatal(err)
	}
	return owner
}

type blockedTicketInventory struct {
	repository.DecisionTicketRepository
	started chan struct{}
	release chan struct{}
}

func (r *blockedTicketInventory) List(context.Context) ([]*governancemodel.Ticket, error) {
	close(r.started)
	<-r.release
	return nil, nil
}
func TestDecisionOwnerQuiesceTimeoutPreservesWorkerAndDependenciesUntilActualExit(t *testing.T) {
	hub := event.NewHub(64)
	background := task.NewBackgroundRoutine(8)
	owner := decisionLifecycleOwner(t, hub, background)
	inventory := &blockedTicketInventory{DecisionTicketRepository: owner.tickets, started: make(chan struct{}), release: make(chan struct{})}
	owner.tickets = inventory
	var release sync.Once
	t.Cleanup(func() {
		release.Do(func() { close(inventory.release) })
		owner.Teardown(context.Background())
		background.Shutdown(context.Background())
		hub.Terminate(context.Background())
	})
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-inventory.started:
	case <-time.After(time.Second):
		t.Fatal("worker did not enter inventory")
	}
	done, service := owner.decisionReconcileDone, owner.decisionService
	owner.BeginShutdown()
	if err := owner.Start(); !errors.Is(err, basebiz.ErrLifecycleClosing) {
		t.Fatalf("Start reopened closing owner: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := owner.Teardown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unfinished shutdown = %v", err)
	}
	if owner.decisionReconcileDone != done || owner.decisionReconcileCancel == nil || owner.decisionService != service || owner.tickets != inventory || len(owner.topics) == 0 {
		t.Fatal("timeout discarded live resources")
	}
	if leave, err := owner.enterOwner(false); leave != nil || !errors.Is(err, basebiz.ErrLifecycleClosing) {
		t.Fatal("fresh admitted after shutdown")
	}
	leave, err := owner.enterOwner(true)
	if err != nil {
		t.Fatal(err)
	}
	leave()
	release.Do(func() { close(inventory.release) })
	if err := owner.Teardown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if owner.decisionService != nil || owner.decisionReconcileDone != nil || owner.decisionReconcileCancel != nil || len(owner.topics) != 0 {
		t.Fatal("successful cleanup retained resources")
	}
}
func TestDecisionOwnerPartialStartAndFinalUnsubscribeFailureAreRetryable(t *testing.T) {
	hub := &decisionLifecycleHub{Hub: event.NewHub(16), failAt: 3}
	defer hub.Terminate(context.Background())
	owner := decisionLifecycleOwner(t, hub, nil)
	if err := owner.Start(); err == nil {
		t.Fatal("partial Start succeeded")
	}
	if len(owner.topics) != 2 {
		t.Fatalf("ledger = %v", owner.topics)
	}
	if err := owner.Start(); err == nil {
		t.Fatal("partial Start reopened generation")
	}
	rejection := cd.NewError(cd.ResourceExhausted, "cancel failed")
	hub.unsubscribeErr = rejection
	if err := owner.Teardown(context.Background()); err != rejection {
		t.Fatalf("cancel error = %v", err)
	}
	if len(owner.topics) != 2 || owner.decisionService == nil {
		t.Fatal("failed cancel lost resources")
	}
	hub.unsubscribeErr = nil
	if err := owner.Teardown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(hub.removed) != 2 || hub.removed[0] != decisionCommandTopics()[1] || hub.removed[1] != decisionCommandTopics()[0] {
		t.Fatalf("cleanup order = %v", hub.removed)
	}
}
func TestDecisionOwnerUnknownHubPanicPropagatesWithoutPoisoningLifecycleLock(t *testing.T) {
	hub := &decisionLifecycleHub{Hub: event.NewHub(16)}
	defer hub.Terminate(context.Background())
	owner := decisionLifecycleOwner(t, hub, nil)
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	hub.panicValue = "unknown Hub panic"
	func() {
		defer func() {
			if recover() != hub.panicValue {
				t.Fatal("panic replaced")
			}
		}()
		_ = owner.Teardown(context.Background())
	}()
	if len(owner.topics) == 0 || owner.decisionService == nil {
		t.Fatal("panic lost cleanup state")
	}
	hub.panicValue = nil
	if err := owner.Teardown(context.Background()); err != nil {
		t.Fatal(err)
	}
}
func TestDecisionOwnerShutdownTopicClassificationDoesNotAuthorizeNewRootBySource(t *testing.T) {
	for _, topic := range []string{governanceevents.TopicOpenRuntimeGovernanceRequest, governanceevents.TopicOpenRuntimeDefinitionClarification, governanceevents.TopicOpenWorkspaceDefinitionClarification, governanceevents.TopicReconcileWorkspaceDefinitionClarificationCandidate, governanceevents.TopicAcquireRuntimeCapabilities} {
		if decisionDrainTopic(topic) {
			t.Fatalf("fresh topic classified drain: %s", topic)
		}
	}
	for _, topic := range []string{governanceevents.TopicDecisionCommandGetTicket, governanceevents.TopicDecisionCommandEnsureResolved, governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement} {
		if !decisionDrainTopic(topic) {
			t.Fatalf("existing drain removed: %s", topic)
		}
	}
}
