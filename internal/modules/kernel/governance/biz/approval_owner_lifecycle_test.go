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

type approvalLifecycleHub struct {
	event.Hub
	mu             sync.Mutex
	subs           int
	failAt         int
	unsubscribeErr *cd.Error
	panicValue     any
	removed        []string
}

func (h *approvalLifecycleHub) Subscribe(topic string, observer event.Observer) *cd.Error {
	h.mu.Lock()
	h.subs++
	fail := h.subs == h.failAt
	value := h.panicValue
	h.mu.Unlock()
	if value != nil {
		panic(value)
	}
	if fail {
		return cd.NewError(cd.ResourceExhausted, "injected subscription failure")
	}
	return h.Hub.Subscribe(topic, observer)
}
func (h *approvalLifecycleHub) Unsubscribe(topic string, observer event.Observer) *cd.Error {
	h.mu.Lock()
	err, value := h.unsubscribeErr, h.panicValue
	h.mu.Unlock()
	if value != nil {
		panic(value)
	}
	if err != nil {
		return err
	}
	if err := h.Hub.Unsubscribe(topic, observer); err != nil {
		return err
	}
	h.mu.Lock()
	h.removed = append(h.removed, topic)
	h.mu.Unlock()
	return nil
}
func approvalLifecycleOwner(t *testing.T, hub event.Hub, background task.BackgroundRoutine) *Biz {
	t.Helper()
	repos := memory.NewApprovalOwnerRepositorySet()
	owner, err := newApprovalTestBiz(hub, background, repos.OwnerRepositories(), hub)
	if err != nil {
		t.Fatal(err)
	}
	return owner
}

type blockedApprovalInventory struct {
	repository.ApprovalRepository
	started chan struct{}
	release chan struct{}
}

func (r *blockedApprovalInventory) List(context.Context) ([]*governancemodel.Approval, error) {
	close(r.started)
	<-r.release
	return nil, nil
}
func TestApprovalOwnerQuiesceTimeoutPreservesWorkerAndDependenciesUntilActualExit(t *testing.T) {
	hub := event.NewHub(64)
	background := task.NewBackgroundRoutine(8)
	owner := approvalLifecycleOwner(t, hub, background)
	inventory := &blockedApprovalInventory{ApprovalRepository: owner.approvals, started: make(chan struct{}), release: make(chan struct{})}
	owner.approvals = inventory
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
	done, cancel, service := owner.approvalReconcileDone, owner.approvalReconcileCancel, owner.approvalService
	owner.BeginShutdown()
	if err := owner.Start(); !errors.Is(err, basebiz.ErrLifecycleClosing) {
		t.Fatalf("Start reopened closing owner: %v", err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer stop()
	if err := owner.Teardown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unfinished shutdown = %v", err)
	}
	if owner.approvalReconcileDone != done || owner.approvalReconcileCancel == nil || cancel == nil || owner.approvalService != service || owner.approvals != inventory || len(owner.topics) == 0 {
		t.Fatal("timeout discarded live resources")
	}
	if leave, err := owner.enterOwner(false); leave != nil || !errors.Is(err, basebiz.ErrLifecycleClosing) {
		t.Fatal("fresh admitted after BeginShutdown")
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
	if owner.approvalService != nil || owner.approvalReconcileDone != nil || owner.approvalReconcileCancel != nil || len(owner.topics) != 0 {
		t.Fatal("successful shutdown retained released resources")
	}
	if err := owner.Teardown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalOwnerPartialStartAndFinalUnsubscribeFailureAreRetryable(t *testing.T) {
	failAt := len(decisionCommandTopics()) + 2 + len(definitionClarificationTopics()) + 3
	hub := &approvalLifecycleHub{Hub: event.NewHub(64), failAt: failAt}
	defer hub.Terminate(context.Background())
	owner := approvalLifecycleOwner(t, hub, nil)
	if err := owner.Start(); err == nil {
		t.Fatal("partial subscription Start succeeded")
	}
	if len(owner.topics) != failAt-1 {
		t.Fatalf("ledger = %v", owner.topics)
	}
	if err := owner.Start(); err == nil {
		t.Fatal("partial Start reopened generation")
	}
	owner.BeginShutdown()
	if err := owner.Quiesce(context.Background()); err != nil {
		t.Fatal(err)
	}
	rejection := cd.NewError(cd.ResourceExhausted, "cancel failed")
	hub.unsubscribeErr = rejection
	if err := owner.Teardown(context.Background()); err != rejection {
		t.Fatalf("cancel error = %v", err)
	}
	if len(owner.topics) != failAt-1 || owner.approvalService == nil {
		t.Fatal("failed cancellation lost ledger/dependencies")
	}
	hub.unsubscribeErr = nil
	if err := owner.Teardown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(hub.removed) != failAt-1 || hub.removed[0] != approvalCommandTopics()[1] || hub.removed[1] != approvalCommandTopics()[0] {
		t.Fatalf("reverse cleanup = %v", hub.removed)
	}
}

func TestApprovalOwnerUnknownHubPanicPropagatesWithoutPoisoningLifecycleLock(t *testing.T) {
	hub := &approvalLifecycleHub{Hub: event.NewHub(16)}
	defer hub.Terminate(context.Background())
	owner := approvalLifecycleOwner(t, hub, nil)
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	hub.panicValue = "unknown cancellation panic"
	func() {
		defer func() {
			if recover() != hub.panicValue {
				t.Fatal("unknown panic replaced")
			}
		}()
		_ = owner.Teardown(context.Background())
	}()
	if len(owner.topics) == 0 || owner.approvalService == nil {
		t.Fatal("panic discarded cleanup state")
	}
	hub.panicValue = nil
	if err := owner.Teardown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalOwnerShutdownTopicClassificationDoesNotAuthorizeNewRootBySource(t *testing.T) {
	if approvalDrainTopic(governanceevents.TopicOpenRuntimeApprovalRequest) || approvalDrainTopic(governanceevents.TopicAcquireRuntimeCapabilities) {
		t.Fatal("fresh runtime ingress classified as drain")
	}
	if !approvalDrainTopic(governanceevents.TopicApprovalCommandEnsureApproved) {
		t.Fatal("existing resolution drain removed")
	}
}
