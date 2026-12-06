package catalog

import (
	"context"
	"crypto/rand"
	"sync"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/magicCommon/task"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

const ModuleID = modulecommon.ModuleID

const systemCommandSource = "application/workorchd/startup-defaults"

const (
	applicationContextRegistrySource = "application/workorchd/context-registry"
	applicationOwnerReadSource       = "application/workorchd/appservice"
	applicationReadModelSource       = "application/workorchd/readmodel"
	applicationPreparationSource     = "application/workorchd"
	mcpExecutionSource               = "blocks/mcp"
)

type Dependencies struct {
	Souls             repository.SoulRepository
	Skills            repository.SkillRepository
	MCPRegistry       repository.MCPRegistryRepository
	MemoryOwner       repository.MemoryOwnerRepositories
	EventHub          magicevent.Hub
	BackgroundRoutine task.BackgroundRoutine
}

type Biz struct {
	basebiz.Base
	soulSvc                *soulService
	skillSvc               *skillService
	mcpSvc                 *mcpService
	memorySvc              *memoryService
	souls                  repository.SoulRepository
	topics                 []string
	started                bool
	skillPreparationEpoch  string
	memoryPreparationEpoch string
	lifecycle              basebiz.Lifecycle
	shutdownMu             sync.Mutex
	releasing              bool
	released               bool
	workspaceLocksMu       sync.Mutex
	workspaceLocks         map[common.WorkspaceID]*sync.Mutex
}

func New(eventHub magicevent.Hub, backgroundRoutine task.BackgroundRoutine, deps Dependencies) (*Biz, error) {
	if eventHub == nil || deps.EventHub == nil || deps.Souls == nil || deps.Skills == nil || deps.MCPRegistry == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := deps.MemoryOwner.Validate(); err != nil {
		return nil, err
	}
	return &Biz{
		Base:                   basebiz.New(modulecommon.ModuleID, eventHub, backgroundRoutine),
		soulSvc:                newSoulService(deps.Souls),
		skillSvc:               newSkillService(deps.Skills),
		mcpSvc:                 newMCPService(deps.MCPRegistry),
		memorySvc:              newMemoryServiceWithRecallTraces(deps.MemoryOwner.Items(), deps.MemoryOwner.RecallTraces()),
		souls:                  deps.Souls,
		workspaceLocks:         map[common.WorkspaceID]*sync.Mutex{},
		skillPreparationEpoch:  "skill-preparation-epoch:" + rand.Text(),
		memoryPreparationEpoch: "memory-preparation-epoch:" + rand.Text(),
	}, nil
}

func (m *Biz) Start() error {
	if m == nil || m.soulSvc == nil || m.skillSvc == nil || m.mcpSvc == nil || m.memorySvc == nil || m.EventHub() == nil {
		return common.ErrInvalidArgument
	}
	leave, err := m.enterOwner(false)
	if err != nil {
		return err
	}
	defer leave()
	if m.started {
		return nil
	}
	if len(m.topics) != 0 {
		return common.ErrConflict
	}

	soulTopics := []string{
		catalogevents.TopicSoulCommandCreate,
		catalogevents.TopicSoulCommandUpdate,
		catalogevents.TopicSoulCommandDelete,
		catalogevents.TopicSoulCommandValidateCapability,
	}
	for _, topic := range soulTopics {
		if err := m.subscribeOwner(topic, m.handleSoulCommand); err != nil {
			return err
		}
	}
	if err := m.subscribeOwner(catalogevents.TopicSoulCommandEnsureDefaults, m.handleSystemDefaultsCommand); err != nil {
		return err
	}

	skillTopics := []string{
		catalogevents.TopicSkillCommandCreate,
		catalogevents.TopicObserveRegistryCatalog,
	}
	for _, topic := range skillTopics {
		if err := m.subscribeOwner(topic, m.handleSkillCommand); err != nil {
			return err
		}
	}

	mcpTopics := []string{
		catalogevents.TopicMCPCommandCreateServer,
		catalogevents.TopicMCPCommandGetServer,
		catalogevents.TopicMCPCommandUpdateServer,
		catalogevents.TopicMCPCommandCreateCapability,
		catalogevents.TopicMCPCommandUpdateCapability,
		catalogevents.TopicMCPCommandReadRegistrySnapshot,
		catalogevents.TopicMCPCommandEnsureDefaults,
	}
	for _, topic := range mcpTopics {
		if err := m.subscribeOwner(topic, m.handleMCPCommand); err != nil {
			return err
		}
	}

	for _, topic := range memoryCommandTopics() {
		if err := m.subscribeOwner(topic, m.handleMemoryCommand); err != nil {
			return err
		}
	}

	workorchdeps.RegisterCatalogReadView(m.EventHub(), m.ReadView())

	m.started = true
	return nil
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

func (m *Biz) Teardown(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.BeginShutdown(ctx)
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
	workorchdeps.UnregisterCatalogReadView(m.EventHub())
	m.soulSvc = nil
	m.skillSvc = nil
	m.mcpSvc = nil
	m.memorySvc = nil
	m.souls = nil
	m.skillPreparationEpoch = ""
	m.memoryPreparationEpoch = ""
	m.workspaceLocks = nil
	m.started = false
	m.shutdownMu.Lock()
	m.released = true
	m.shutdownMu.Unlock()
	return nil
}

func setMagicResult[Response any](result magicevent.Result, data Response, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(data, nil)
}

func firstError(left, right error) error {
	if left != nil {
		return left
	}
	return right
}
