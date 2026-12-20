package server

import (
	"context"
	"sync"
	"time"

	"github.com/muidea/magicCommon/task"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
)

// Mutable HTTP adapter state is kept in one package-private type. This is
// transport/application-module state only; it does not own Runtime/Run
// lifecycle transitions or rebuild owner authority.

type serverState struct {
	config                      Config
	workspaceExecutionAdmission WorkspaceExecutionAdmission
	eventReplay                 *sseReplayBuffer
	streamSubscribersMu         sync.Mutex
	streamSubscribers           map[uint64]chan streamEvent
	streamSubscriberSequence    uint64
	streamCtx                   context.Context
	streamCancel                context.CancelFunc
	metrics                     *serverMetrics
	applicationOperations
	backgroundRoutine           task.BackgroundRoutine
	backgroundMu                sync.Mutex
	backgroundStopping          bool
	backgroundActive            int
	backgroundChanged           chan struct{}
	closeMu                     sync.Mutex
	closeGate                   chan struct{}
	closed                      bool
	backgroundCtx               context.Context
	backgroundCancel            context.CancelFunc
	runStatusNotifyMu           sync.Mutex
	runStatusNotify             chan struct{}
	eventUnsubscribes           []func()
	workspaceProjection         WorkspaceProjection
	workspaceProjectionWriter   WorkspaceProjectionWriter
	runSnapshotCacheMu          sync.Mutex
	runSnapshotCacheGen         uint64
	runSnapshotEntries          map[string]*runSnapshotCacheEntry
	workspaceSnapshotInflightMu sync.Mutex
	workspaceSnapshotInflights  map[string]*workspaceSnapshotInflight
}

type workspaceSnapshotInflight struct {
	done     chan struct{}
	snapshot readmodelcore.WorkspaceSnapshotState
	err      error
}

type cachedRunSnapshot struct {
	snapshot readmodelcore.RunSnapshotState
	cachedAt time.Time
}

type runSnapshotCacheEntry struct {
	cached   cachedRunSnapshot
	hasCache bool
	inflight *runSnapshotInflight
}

type runSnapshotInflight struct {
	done     chan struct{}
	gen      uint64
	snapshot readmodelcore.RunSnapshotState
	err      error
}
