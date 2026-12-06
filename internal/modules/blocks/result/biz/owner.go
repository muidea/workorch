package result

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/magicCommon/task"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/result/pkg/common"
	resultevents "github.com/muidea/workorch/internal/modules/blocks/result/pkg/events"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	workorchevents "github.com/muidea/workorch/internal/pkg/events"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

const ModuleID = modulecommon.ModuleID

type Dependencies struct {
	OwnerRepositories repository.ResultOwnerRepositories
	EventHub          magicevent.Hub
	BackgroundRoutine task.BackgroundRoutine
}

type Biz struct {
	basebiz.Base
	service                    *service
	topics                     []string
	started                    bool
	startComplete              bool
	lifecycle                  basebiz.Lifecycle
	shutdownMu                 sync.Mutex
	releasing                  bool
	released                   bool
	notificationRecoveryMu     sync.Mutex
	notificationRecoveryCancel context.CancelFunc
	postStartRecoveryDone      bool
	notificationRecoveryDirty  atomic.Bool
	replayedPostStart          map[string]struct{}
	workspaceLocksMu           sync.Mutex
	workspaceLocks             map[common.WorkspaceID]*sync.Mutex
}

const (
	resultNotificationRecoveryInterval = time.Minute
	resultNotificationRecoveryMaxPages = 1000
)

func New(h magicevent.Hub, b task.BackgroundRoutine, deps Dependencies) (*Biz, error) {
	if deps.EventHub == nil || h == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := deps.OwnerRepositories.Validate(); err != nil {
		return nil, err
	}
	return &Biz{
		Base: basebiz.New(modulecommon.ModuleID, h, b), service: newService(deps.OwnerRepositories.Results(), deps.OwnerRepositories.Artifacts()),
		workspaceLocks: map[common.WorkspaceID]*sync.Mutex{},
	}, nil
}

func (m *Biz) Start() error {
	if m == nil || m.service == nil || m.EventHub() == nil {
		return common.ErrInvalidArgument
	}
	leave, err := m.enterOwner(false)
	if err != nil {
		return err
	}
	defer leave()
	if m.startComplete {
		return nil
	}
	if len(m.topics) != 0 {
		return common.ErrConflict
	}
	for _, topic := range m.lifecycleTopics() {
		if err := m.subscribeOwner(topic, m.handleLifecycleCommand); err != nil {
			return err
		}
	}
	workorchdeps.RegisterResultReadView(m.EventHub(), m.ReadView())
	m.started = true
	m.notificationRecoveryMu.Lock()
	m.postStartRecoveryDone = false
	m.replayedPostStart = nil
	m.notificationRecoveryDirty.Store(false)
	m.notificationRecoveryMu.Unlock()
	if err := m.replayTerminalNotificationsPass(context.Background(), false); err != nil {
		slog.Warn("workorch Result notification recovery failed", "err", err)
	}
	if m.BackgroundRoutine() != nil {
		recoveryCtx, cancel := context.WithCancel(context.Background())
		m.shutdownMu.Lock()
		m.notificationRecoveryCancel = cancel
		leaveSchedule, scheduleErr := m.lifecycle.Enter()
		m.shutdownMu.Unlock()
		if scheduleErr != nil {
			cancel()
			return scheduleErr
		}
		defer leaveSchedule()
		if err := m.Timer(recoveryCtx, resultNotificationRecoveryInterval, 0, func() {
			leave, err := m.enterOwner(false)
			if err != nil {
				return
			}
			defer leave()
			if err := m.replayTerminalNotificationsPass(recoveryCtx, true); err != nil && recoveryCtx.Err() == nil {
				slog.Warn("workorch Result notification recovery failed", "err", err)
			}
		}); err != nil {
			// 注册失败不等于已接纳 callback 完成；保留部分启动账本供清理。
			return err
		}
	}
	m.startComplete = true
	return nil
}

func (m *Biz) Teardown(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.BeginShutdown(ctx)
	workorchdeps.UnregisterResultReadView(m.EventHub())
	if err := m.Quiesce(ctx); err != nil {
		return err
	}
	m.shutdownMu.Lock()
	if m.releasing {
		m.shutdownMu.Unlock()
		return common.ErrConflict
	}
	m.releasing = true
	m.shutdownMu.Unlock()
	defer func() { m.shutdownMu.Lock(); m.releasing = false; m.shutdownMu.Unlock() }()
	if err := m.Quiesce(ctx); err != nil {
		return err
	}
	for len(m.topics) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		last := len(m.topics) - 1
		if err := m.UnsubscribeFuncChecked(m.topics[last]); err != nil {
			return err
		}
		m.topics = m.topics[:last]
	}
	m.service = nil
	m.started = false
	m.startComplete = false
	m.workspaceLocks = nil
	m.shutdownMu.Lock()
	m.notificationRecoveryCancel = nil
	m.released = true
	m.shutdownMu.Unlock()
	m.notificationRecoveryMu.Lock()
	m.postStartRecoveryDone = false
	m.replayedPostStart = nil
	m.notificationRecoveryDirty.Store(false)
	m.notificationRecoveryMu.Unlock()
	return nil
}

func (m *Biz) replayTerminalNotifications(ctx context.Context) error {
	return m.replayTerminalNotificationsPass(ctx, false)
}

func (m *Biz) replayTerminalNotificationsPass(ctx context.Context, fromTimer bool) error {
	if m == nil {
		return common.ErrInvalidArgument
	}
	m.notificationRecoveryMu.Lock()
	defer m.notificationRecoveryMu.Unlock()
	if !m.started || m.service == nil || ctx.Err() != nil {
		return nil
	}
	if fromTimer && m.postStartRecoveryDone && !m.notificationRecoveryDirty.Load() {
		return nil
	}
	inventory, ok := m.service.results.(repository.ResultRecoveryRepository)
	if !ok {
		return nil
	}
	if fromTimer {
		m.notificationRecoveryDirty.Store(false)
		if m.replayedPostStart == nil {
			m.replayedPostStart = map[string]struct{}{}
		}
	}
	cursor := ""
	seen := map[string]struct{}{}
	for page := 0; page < resultNotificationRecoveryMaxPages; page++ {
		items, next, err := inventory.ListForRecovery(ctx, cursor, resultevents.MaxListLimit)
		if err != nil {
			if fromTimer {
				m.notificationRecoveryDirty.Store(true)
			}
			return err
		}
		for _, item := range items {
			if item == nil {
				continue
			}
			notificationID := resultevents.ResultNotificationID(item)
			if notificationID == "" {
				continue
			}
			if fromTimer {
				if _, alreadyReplayed := m.replayedPostStart[notificationID]; alreadyReplayed {
					continue
				}
			}
			unlock := m.lockWorkspaceMutation(item.WorkspaceID)
			switch item.State {
			case common.ResultStateAccepted, common.ResultStateRejected, common.ResultStateSuperseded:
				m.publishResultChanged(ctx, item)
				if fromTimer {
					m.replayedPostStart[notificationID] = struct{}{}
				}
			}
			unlock()
		}
		if next == "" {
			if fromTimer {
				m.postStartRecoveryDone = true
			}
			return nil
		}
		if _, exists := seen[next]; exists {
			if fromTimer {
				m.notificationRecoveryDirty.Store(true)
			}
			return common.ErrConflict
		}
		seen[next] = struct{}{}
		cursor = next
	}
	if fromTimer {
		m.notificationRecoveryDirty.Store(true)
	}
	return common.ErrConflict
}

func (m *Biz) lockWorkspaceMutation(workspaceID common.WorkspaceID) func() {
	if m == nil || workspaceID == "" {
		return func() {}
	}
	m.workspaceLocksMu.Lock()
	if m.workspaceLocks == nil {
		m.workspaceLocks = map[common.WorkspaceID]*sync.Mutex{}
	}
	lock := m.workspaceLocks[workspaceID]
	if lock == nil {
		lock = &sync.Mutex{}
		m.workspaceLocks[workspaceID] = lock
	}
	m.workspaceLocksMu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (m *Biz) publishResultChanged(ctx context.Context, item *resultmodel.Result) {
	if m == nil || m.EventHub() == nil || item == nil {
		return
	}
	topic := resultNotificationTopic(item.State)
	event := magicevent.NewEventWithContext(topic, ModuleID, resultevents.NotificationDestination, magicevent.NewHeader(), ctx, resultevents.ResultChangedDataFromModel(item))
	event.BindLaneKey(workorchevents.EventHubLaneKeyFor(resultevents.Contracts(), topic, eventcontract.LaneScope{
		SubjectType: "result", SubjectID: string(item.ID), WorkspaceID: string(item.WorkspaceID), RunID: string(item.RunID),
	}))
	m.PostEvent(event)
}

func resultNotificationTopic(state common.ResultState) string {
	switch state {
	case common.ResultStateDraft:
		return resultevents.TopicResultCreated
	case common.ResultStateRejected:
		return resultevents.TopicResultRejected
	case common.ResultStateSuperseded:
		return resultevents.TopicResultSuperseded
	default:
		return resultevents.TopicResultAccepted
	}
}

func resultCommandContext(ctx context.Context, workspaceID common.WorkspaceID) (context.Context, error) {
	return common.BindRuntimeWorkspaceContext(ctx, workspaceID)
}

func setCommandResult[Result any](result magicevent.Result, data Result, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(data, nil)
}
