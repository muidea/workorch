package governance

import (
	"context"
	"errors"
	"fmt"
	"sync"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	runcommon "github.com/muidea/workorch/internal/modules/blocks/run/pkg/common"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const ModuleID = governancecommon.ModuleID

type ResolveDecisionFunc func(context.Context, common.TicketID, string, workorcheventpayload.Payload) error
type ResolveApprovalFunc func(context.Context, common.ApprovalID, common.RunID) error

type TicketReader interface {
	Get(context.Context, common.TicketID) (*governancemodel.Ticket, error)
}

type ApprovalReader interface {
	GetScoped(context.Context, common.WorkspaceID, common.RunID, common.ApprovalID) (*governancemodel.Approval, error)
}

type RunReader interface {
	Get(context.Context, common.RunID) (*runmodel.Run, error)
	GetByWorkspaceID(context.Context, common.WorkspaceID, common.RunID) (*runmodel.Run, error)
	List(context.Context) ([]*runmodel.Run, error)
}

type WorkspaceDefinitionReader interface {
	GetGoal(context.Context, common.GoalID) (*workspace.Goal, error)
	GetDoD(context.Context, common.DoDID) (*workspace.DoD, error)
}

type MemoryReader interface {
	ListByWorkspaceID(context.Context, common.WorkspaceID) ([]*memorymodel.MemoryItem, error)
}

type Dependencies struct {
	DecisionOwner        repository.DecisionOwnerRepositories
	ApprovalOwner        repository.ApprovalOwnerRepositories
	AutoGovernanceTraces repository.AutoGovernanceTraceRepository
	EventHub             magicevent.Hub
	LoadConfig           func() (workorchconfig.Config, error)
	BackgroundRoutine    magictask.BackgroundRoutine
}

type servicePorts struct {
	Tickets              TicketReader
	Approvals            ApprovalReader
	Runs                 RunReader
	WorkspaceDefinitions WorkspaceDefinitionReader
	MemoryItems          MemoryReader
	AutoGovernanceTraces repository.AutoGovernanceTraceRepository
	NotificationHub      magicevent.Hub
	ResolveDecision      ResolveDecisionFunc
	ResolveApproval      ResolveApprovalFunc
	LoadConfig           func() (workorchconfig.Config, error)
	BackgroundRoutine    magictask.BackgroundRoutine
}

type Biz struct {
	basebiz.Base

	decisionService            *decisionMutationService
	tickets                    repository.DecisionTicketRepository
	resolutions                repository.DecisionResolutionRepository
	decisionReconcileMu        sync.Mutex
	decisionReconcileCancel    context.CancelFunc
	decisionReconcileDone      chan struct{}
	decisionReconcileBackoffMu sync.Mutex
	decisionReconcileBackoff   map[string]decisionReconcileBackoffEntry
	decisionWorkspaceLocksMu   sync.Mutex
	decisionWorkspaceLocks     map[common.WorkspaceID]*sync.Mutex

	approvalService            *approvalMutationService
	approvals                  repository.ApprovalRepository
	approvalLifecycleMu        sync.Mutex
	approvalReconcileMu        sync.Mutex
	approvalReconcileCancel    context.CancelFunc
	approvalReconcileDone      chan struct{}
	approvalReconcileBackoffMu sync.Mutex
	approvalReconcileBackoff   map[string]approvalReconcileBackoffEntry
	approvalWorkspaceLocksMu   sync.Mutex
	approvalWorkspaceLocks     map[common.WorkspaceID]*sync.Mutex

	ticketReader    TicketReader
	approvalReader  ApprovalReader
	runs            RunReader
	workspaceDefs   WorkspaceDefinitionReader
	memoryItems     MemoryReader
	traces          repository.AutoGovernanceTraceRepository
	resolve         ResolveDecisionFunc
	resolveApproval ResolveApprovalFunc
	loadConfig      func() (workorchconfig.Config, error)
	traceMu         sync.Mutex
	workCtx         context.Context
	workCancel      context.CancelFunc
	workQueue       chan governanceWork
	workEnqueue     sync.WaitGroup
	workDone        chan struct{}
	reconcileCancel context.CancelFunc
	reconcileDone   chan struct{}

	mu             sync.Mutex
	lifecycle      basebiz.Lifecycle
	topics         []string
	unsubscribes   []func() error
	startAttempted bool
	starting       bool
	started        bool
	closing        bool
	releasing      bool
	released       bool
}

type governanceWork func(context.Context)

func New(deps Dependencies) (*Biz, error) {
	if deps.EventHub == nil || deps.AutoGovernanceTraces == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := deps.DecisionOwner.Validate(); err != nil {
		return nil, err
	}
	if err := deps.ApprovalOwner.Validate(); err != nil {
		return nil, err
	}
	b := &Biz{
		Base:                   basebiz.New(ModuleID, deps.EventHub, deps.BackgroundRoutine),
		decisionService:        newDecisionMutationService(deps.DecisionOwner.Tickets(), deps.DecisionOwner.Resolutions()),
		tickets:                deps.DecisionOwner.Tickets(),
		resolutions:            deps.DecisionOwner.Resolutions(),
		decisionWorkspaceLocks: map[common.WorkspaceID]*sync.Mutex{},
		approvalService:        newApprovalMutationService(deps.ApprovalOwner.Approvals()),
		approvals:              deps.ApprovalOwner.Approvals(),
		approvalWorkspaceLocks: map[common.WorkspaceID]*sync.Mutex{},
		traces:                 deps.AutoGovernanceTraces,
		loadConfig:             deps.LoadConfig,
	}
	send := b.SendEvent
	b.ticketReader = localTicketReader{owner: b}
	b.approvalReader = localApprovalReader{owner: b}
	b.runs = eventRunReader{send: send}
	b.workspaceDefs = eventWorkspaceReader{send: send}
	b.memoryItems = eventMemoryReader{send: send}
	b.resolve = b.localResolveDecision
	b.resolveApproval = b.localResolveApproval
	return b, nil
}

func newBizWithPorts(deps servicePorts) *Biz {
	return &Biz{
		Base:            basebiz.New(ModuleID, deps.NotificationHub, deps.BackgroundRoutine),
		ticketReader:    deps.Tickets,
		approvalReader:  deps.Approvals,
		runs:            deps.Runs,
		workspaceDefs:   deps.WorkspaceDefinitions,
		memoryItems:     deps.MemoryItems,
		traces:          deps.AutoGovernanceTraces,
		resolve:         deps.ResolveDecision,
		resolveApproval: deps.ResolveApproval,
		loadConfig:      deps.LoadConfig,
	}
}

func (b *Biz) Start() error {
	if b == nil || b.EventHub() == nil {
		return common.ErrInvalidArgument
	}
	if b.decisionService == nil && b.approvalService == nil {
		if b.ticketReader == nil || b.approvalReader == nil || b.runs == nil || b.workspaceDefs == nil || b.memoryItems == nil || b.traces == nil || b.resolve == nil || b.resolveApproval == nil {
			return common.ErrInvalidArgument
		}
	}
	b.mu.Lock()
	if b.closing || b.released {
		b.mu.Unlock()
		return basebiz.ErrLifecycleClosing
	}
	if b.startAttempted {
		started := b.started
		b.mu.Unlock()
		if started {
			return nil
		}
		return common.ErrConflict
	}
	if err := b.lifecycle.Reset(); err != nil {
		b.mu.Unlock()
		return err
	}
	leave, err := b.lifecycle.Enter()
	if err != nil {
		b.mu.Unlock()
		return err
	}
	b.startAttempted, b.starting = true, true
	if b.loadConfig == nil {
		b.loadConfig = workorchconfig.Current
	}
	hasAutoGovernance := b.traces != nil && b.ticketReader != nil && b.approvalReader != nil && b.runs != nil && b.workspaceDefs != nil && b.memoryItems != nil && b.resolve != nil && b.resolveApproval != nil
	b.mu.Unlock()
	defer leave()
	defer func() { b.mu.Lock(); b.starting = false; b.mu.Unlock() }()

	if b.decisionService != nil {
		for _, topic := range decisionCommandTopics() {
			if err := b.subscribeOwner(topic, b.handleDecisionCommand); err != nil {
				return err
			}
		}
		if err := b.subscribeOwner(governanceevents.TopicOpenRuntimeGovernanceRequest, b.handleRuntimeGovernanceRequest); err != nil {
			return err
		}
		if err := b.subscribeOwner(governanceevents.TopicRegisterContractChangeProposal, b.handleRegisterContractChangeProposal); err != nil {
			return err
		}
		for _, topic := range definitionClarificationTopics() {
			var handler magicevent.ObserverFunc
			switch topic {
			case governanceevents.TopicOpenWorkspaceDefinitionClarification:
				handler = b.handleOpenWorkspaceDefinitionClarification
			case governanceevents.TopicReconcileWorkspaceDefinitionClarificationCandidate:
				handler = b.handleReconcileWorkspaceDefinitionClarification
			case governanceevents.TopicResolveWorkspaceDefinitionClarificationByAdmission:
				handler = b.handleResolveWorkspaceDefinitionClarification
			case governanceevents.TopicQueryWorkspaceDefinitionClarificationFact:
				handler = b.handleQueryWorkspaceDefinitionClarificationFact
			case governanceevents.TopicOpenRuntimeDefinitionClarification:
				handler = b.handleOpenRuntimeDefinitionClarification
			case governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement:
				handler = b.handleResolveRuntimeDefinitionClarification
			}
			if err := b.subscribeOwner(topic, handler); err != nil {
				return err
			}
		}
	}
	if b.approvalService != nil {
		for _, topic := range approvalCommandTopics() {
			if err := b.subscribeOwner(topic, b.handleApprovalCommand); err != nil {
				return err
			}
		}
		if err := b.subscribeOwner(governanceevents.TopicOpenRuntimeApprovalRequest, b.handleRuntimeApprovalRequest); err != nil {
			return err
		}
	}
	if b.decisionService != nil || b.approvalService != nil {
		if err := b.subscribeOwner(governanceevents.TopicAcquireRuntimeCapabilities, b.handleRuntimeCapabilities); err != nil {
			return err
		}
	}
	if hasAutoGovernance {
		workCtx, workCancel := context.WithCancel(context.Background())
		workQueue, workDone := make(chan governanceWork, 256), make(chan struct{})
		b.mu.Lock()
		b.workCtx, b.workCancel, b.workQueue, b.workDone = workCtx, workCancel, workQueue, workDone
		b.mu.Unlock()
		if err := b.startGovernanceWorker(workCtx, workQueue, workDone); err != nil {
			b.mu.Lock()
			b.workCtx, b.workCancel, b.workQueue, b.workDone = nil, nil, nil, nil
			b.mu.Unlock()
			return err
		}
		// Isolated port-only test fixtures have no local Decision owner service, so they
		// trigger ticket auto-governance over TopicTicketCreated notifications.
		if b.decisionService == nil {
			const ticketObserverID = "/decision/consumers/kernel/governance"
			if err := b.SubscribeMatchedFuncChecked(ticketObserverID, ticketObserverID, governanceevents.TopicTicketCreated, func(event magicevent.Event, _ magicevent.Result) {
				if data, ok := governanceTicketCreatedData(event); ok {
					b.enqueueTicketCreated(data)
				}
			}); err != nil {
				return err
			}
			b.mu.Lock()
			b.unsubscribes = append(b.unsubscribes, func() error {
				return b.UnsubscribeMatchedFuncChecked(ticketObserverID, governanceevents.TopicTicketCreated)
			})
			b.mu.Unlock()
		}
		const runObserverID = "/run/consumers/kernel/governance"
		if err := b.SubscribeMatchedFuncChecked(runObserverID, runObserverID, runevents.TopicRunStateChanged, func(event magicevent.Event, _ magicevent.Result) {
			if data, ok := governanceRunStateChangedData(event); ok {
				b.enqueueGovernanceWork(func(workCtx context.Context) { b.processRunStateChanged(workCtx, data) })
			}
		}); err != nil {
			return err
		}
		b.mu.Lock()
		b.unsubscribes = append(b.unsubscribes, func() error { return b.UnsubscribeMatchedFuncChecked(runObserverID, runevents.TopicRunStateChanged) })
		b.mu.Unlock()
		if err := b.scheduleBlockedRunReconciliationLocked(); err != nil {
			return err
		}
	}
	if b.decisionService != nil {
		if err := b.startRuntimeGovernanceProposalReconciliation(); err != nil {
			return err
		}
	}
	if b.approvalService != nil {
		if err := b.startApprovalReconciliation(); err != nil {
			return err
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closing {
		return basebiz.ErrLifecycleClosing
	}
	workorchdeps.RegisterGovernanceReadView(b.EventHub(), b.ReadView())
	b.started = true
	return nil
}

func (b *Biz) enqueueTicketCreated(data governanceevents.TicketChangedData) {
	if data.DecisionKind == governancemodel.ContractChangeDecisionKind ||
		data.DecisionKind == "workspace_definition_clarification" ||
		data.DecisionKind == "runtime_definition_clarification" {
		return
	}
	b.enqueueGovernanceWork(func(workCtx context.Context) { b.processTicketCreated(workCtx, data) })
}

func (b *Biz) subscribeOwner(topic string, handler magicevent.ObserverFunc) error {
	if err := b.SubscribeFuncChecked(topic, func(ev magicevent.Event, result magicevent.Result) {
		leave, err := b.enterOwner(governanceDrainTopic(topic))
		if err != nil {
			if result != nil {
				result.Set(nil, cd.WrapError(cd.Unexpected, err, "governance is closing"))
			}
			return
		}
		defer leave()
		handler(ev, result)
	}); err != nil {
		return err
	}
	b.mu.Lock()
	b.topics = append(b.topics, topic)
	b.mu.Unlock()
	return nil
}

func governanceDrainTopic(topic string) bool {
	return decisionDrainTopic(topic) || approvalDrainTopic(topic)
}

func decisionDrainTopic(topic string) bool {
	family, ok := decisionCommandFamilyForTopic(topic)
	if ok {
		return family == decisionCommandFamilyTicketQuery || family == decisionCommandFamilyResolution
	}
	switch topic {
	case governanceevents.TopicQueryWorkspaceDefinitionClarificationFact,
		governanceevents.TopicResolveWorkspaceDefinitionClarificationByAdmission,
		governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement:
		return true
	default:
		return false
	}
}

func approvalDrainTopic(topic string) bool {
	family, ok := approvalCommandFamilyForTopic(topic)
	return ok && family == approvalCommandFamilyResolution
}

func (b *Biz) enterOwner(drain bool) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.releasing || b.released {
		return nil, basebiz.ErrLifecycleClosing
	}
	if drain {
		return b.lifecycle.EnterDrain()
	}
	return b.lifecycle.Enter()
}

func (b *Biz) handleRuntimeCapabilities(event magicevent.Event, result magicevent.Result) {
	if event == nil || event.Source() != runtimecontract.RuntimeModuleOrchestrator {
		setGovernanceRuntimeCapabilityResult(result, governanceevents.AcquireRuntimeCapabilitiesResult{}, common.ErrInvalidArgument)
		return
	}
	command, ok := event.Data().(governanceevents.AcquireRuntimeCapabilitiesCommand)
	if !ok {
		setGovernanceRuntimeCapabilityResult(result, governanceevents.AcquireRuntimeCapabilitiesResult{}, common.ErrInvalidArgument)
		return
	}
	request := runtimecontract.RuntimeCapabilityAcquisitionRequest(command)
	if _, err := common.BindRuntimeWorkspaceContext(event.Context(), request.WorkspaceID); err != nil {
		setGovernanceRuntimeCapabilityResult(result, governanceevents.AcquireRuntimeCapabilitiesResult{}, err)
		return
	}
	response, err := governanceevents.ResolveRuntimeCapabilities(command, ModuleID, governancecommon.RuntimeCapabilityKinds()...)
	setGovernanceRuntimeCapabilityResult(result, response, err)
}

func setGovernanceRuntimeCapabilityResult(result magicevent.Result, response governanceevents.AcquireRuntimeCapabilitiesResult, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(response, nil)
}

func governanceTicketCreatedData(event magicevent.Event) (governanceevents.TicketChangedData, bool) {
	if event == nil || event.Source() != governancecommon.ModuleID {
		return governanceevents.TicketChangedData{}, false
	}
	data, ok := event.Data().(governanceevents.TicketChangedData)
	return data, ok
}

func governanceRunStateChangedData(event magicevent.Event) (runevents.RunStateChangedData, bool) {
	if event == nil || event.Source() != runcommon.ModuleID {
		return runevents.RunStateChangedData{}, false
	}
	data, ok := event.Data().(runevents.RunStateChangedData)
	return data, ok
}

func (b *Biz) BeginShutdown() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.closing = true
	b.lifecycle.BeginShutdown()
	cancel, workCancel := b.reconcileCancel, b.workCancel
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if workCancel != nil {
		workCancel()
	}
	b.stopRuntimeGovernanceProposalReconciliation()
	b.stopApprovalReconciliation()
}

func (b *Biz) Quiesce(ctx context.Context) error {
	if b == nil {
		return nil
	}
	if ctx == nil {
		return basebiz.ErrNilLifecycleContext
	}
	if err := b.lifecycle.Quiesce(ctx); err != nil {
		return err
	}
	b.mu.Lock()
	done, workDone := b.reconcileDone, b.workDone
	b.mu.Unlock()
	b.decisionReconcileMu.Lock()
	decisionDone := b.decisionReconcileDone
	b.decisionReconcileMu.Unlock()
	b.approvalReconcileMu.Lock()
	approvalDone := b.approvalReconcileDone
	b.approvalReconcileMu.Unlock()
	for _, ch := range []chan struct{}{done, workDone, decisionDone, approvalDone} {
		if ch != nil {
			select {
			case <-ch:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return nil
}

// Stop retains the legacy test helper contract; production uses StopChecked.
func (b *Biz) Stop() {
	if err := b.StopChecked(context.Background()); err != nil {
		panic(cd.WrapError(cd.Unexpected, err, "governance shutdown failed"))
	}
}

func (b *Biz) Teardown(ctx context.Context) error {
	return b.StopChecked(ctx)
}

func (b *Biz) StopChecked(ctx context.Context) error {
	if b == nil {
		return nil
	}
	b.BeginShutdown()
	if err := b.Quiesce(ctx); err != nil {
		return err
	}
	b.mu.Lock()
	if b.released {
		b.mu.Unlock()
		return nil
	}
	if b.releasing {
		b.mu.Unlock()
		return common.ErrConflict
	}
	b.releasing = true
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.releasing = false; b.mu.Unlock() }()
	if err := b.lifecycle.Quiesce(ctx); err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.mu.Lock()
		if len(b.topics) == 0 {
			b.mu.Unlock()
			break
		}
		topic := b.topics[len(b.topics)-1]
		b.mu.Unlock()
		if err := b.UnsubscribeFuncChecked(topic); err != nil {
			return err
		}
		b.mu.Lock()
		b.topics = b.topics[:len(b.topics)-1]
		b.mu.Unlock()
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.mu.Lock()
		if len(b.unsubscribes) == 0 {
			b.mu.Unlock()
			break
		}
		unsub := b.unsubscribes[len(b.unsubscribes)-1]
		b.mu.Unlock()
		if err := unsub(); err != nil {
			return err
		}
		b.mu.Lock()
		b.unsubscribes = b.unsubscribes[:len(b.unsubscribes)-1]
		b.mu.Unlock()
	}
	b.decisionReconcileMu.Lock()
	b.decisionReconcileCancel, b.decisionReconcileDone = nil, nil
	b.decisionReconcileMu.Unlock()
	b.approvalReconcileMu.Lock()
	b.approvalReconcileCancel, b.approvalReconcileDone = nil, nil
	b.approvalReconcileMu.Unlock()
	workorchdeps.UnregisterGovernanceReadView(b.EventHub())
	b.mu.Lock()
	b.workCtx, b.workCancel, b.workQueue, b.workDone = nil, nil, nil, nil
	b.reconcileCancel, b.reconcileDone = nil, nil
	b.decisionService, b.tickets, b.resolutions = nil, nil, nil
	b.approvalService, b.approvals = nil, nil
	b.started, b.released = false, true
	b.mu.Unlock()
	return nil
}

type localTicketReader struct {
	owner *Biz
}

func (r localTicketReader) Get(ctx context.Context, id common.TicketID) (*governancemodel.Ticket, error) {
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if r.owner == nil || r.owner.tickets == nil || workspaceID == "" || id == "" {
		return nil, common.ErrInvalidArgument
	}
	item, err := r.owner.tickets.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, common.ErrNotFound
	}
	if item.ID != id || item.WorkspaceID != workspaceID {
		return nil, fmt.Errorf("%w: local ticket read returned mismatched owner identity %s/%s", common.ErrConflict, item.WorkspaceID, item.ID)
	}
	return governancemodel.CloneTicket(item), nil
}

type localApprovalReader struct {
	owner *Biz
}

func (r localApprovalReader) GetScoped(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, id common.ApprovalID) (*governancemodel.Approval, error) {
	if r.owner == nil || r.owner.approvals == nil || workspaceID == "" || runID == "" || id == "" {
		return nil, common.ErrInvalidArgument
	}
	item, err := r.owner.approvals.GetScoped(ctx, workspaceID, runID, id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, common.ErrNotFound
	}
	if item.ID != id || item.WorkspaceID != workspaceID || item.RunID != runID {
		return nil, fmt.Errorf("%w: local approval read returned mismatched owner identity %s/%s/%s", common.ErrConflict, item.WorkspaceID, item.RunID, item.ID)
	}
	return governancemodel.CloneApproval(item), nil
}

func (b *Biz) localResolveDecision(ctx context.Context, ticketID common.TicketID, resolutionType string, payload workorcheventpayload.Payload) error {
	if !governancecommon.IsSupportedResolutionType(resolutionType) {
		resolutionType = governancecommon.ResolutionTypeProvideMissingInfo
	}
	workspaceID := common.WorkspaceID(stringFromPayload(payload, resolutionPayloadWorkspaceID))
	runID := common.RunID(stringFromPayload(payload, resolutionPayloadRunID))
	stepID := common.StepID(stringFromPayload(payload, resolutionPayloadStepID))
	if b == nil || b.tickets == nil || b.resolutions == nil || b.decisionService == nil || ticketID == "" || workspaceID == "" || runID == "" {
		return common.ErrInvalidArgument
	}
	bound, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return err
	}
	unlock := b.lockDecisionWorkspaceMutation(workspaceID)
	defer unlock()
	command := governanceevents.EnsureResolvedCommand{
		ResolutionID: autoGovernanceResolutionID(workspaceID, ticketID),
		TicketID:     ticketID,
		WorkspaceID:  workspaceID,
		RunID:        runID,
		StepID:       stepID,
		Type:         resolutionType,
		Payload:      payload.Clone().Fields,
	}
	response, err := b.executeEnsureResolvedCommand(bound, command)
	if err != nil {
		return err
	}
	if response.Ticket == nil || response.Resolution == nil ||
		response.Ticket.ID != command.TicketID || response.Ticket.WorkspaceID != command.WorkspaceID || response.Ticket.RunID != command.RunID ||
		response.Resolution.ID != command.ResolutionID || response.Resolution.TicketID != command.TicketID || response.Resolution.Type != command.Type {
		return fmt.Errorf("%w: Decision ensure-resolved returned mismatched owner identity", common.ErrConflict)
	}
	return nil
}

func (b *Biz) localResolveApproval(ctx context.Context, approvalID common.ApprovalID, runID common.RunID) error {
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	if b == nil || b.approvals == nil || b.approvalService == nil || approvalID == "" || workspaceID == "" || runID == "" {
		return common.ErrInvalidArgument
	}
	bound, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return err
	}
	unlock := b.lockApprovalWorkspaceLifecycleMutation(workspaceID)
	defer unlock()
	command := governanceevents.ResolveApprovalCommand{
		ApprovalID:  approvalID,
		WorkspaceID: workspaceID,
		RunID:       runID,
		Principal: governancemodel.ApprovalResolutionPrincipal{
			Kind: governancemodel.ApprovalResolutionPrincipalAutoGovernance, SubjectID: ModuleID,
		},
		ResolutionContext: workorcheventpayload.New(workorcheventpayload.StringField("source", autoGovernanceActor)).Fields,
	}
	item, err := b.ensureApprovalResolution(bound, command, common.ApprovalStateApproved)
	if err != nil {
		return err
	}
	if item == nil || item.ID != command.ApprovalID || item.WorkspaceID != command.WorkspaceID || item.RunID != command.RunID ||
		item.State != common.ApprovalStateApproved || !approvalResolvedByGovernance(item) {
		return fmt.Errorf("%w: Approval ensure-approved returned mismatched owner identity or terminal state", common.ErrConflict)
	}
	return nil
}

func lockWorkspaceMutex(mu *sync.Mutex, locks *map[common.WorkspaceID]*sync.Mutex, workspaceID common.WorkspaceID) func() {
	if mu == nil || locks == nil || workspaceID == "" {
		return func() {}
	}
	mu.Lock()
	if *locks == nil {
		*locks = map[common.WorkspaceID]*sync.Mutex{}
	}
	lock := (*locks)[workspaceID]
	if lock == nil {
		lock = &sync.Mutex{}
		(*locks)[workspaceID] = lock
	}
	mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (b *Biz) lockDecisionWorkspaceMutation(workspaceID common.WorkspaceID) func() {
	if b == nil {
		return func() {}
	}
	return lockWorkspaceMutex(&b.decisionWorkspaceLocksMu, &b.decisionWorkspaceLocks, workspaceID)
}

func (b *Biz) lockApprovalWorkspaceMutation(workspaceID common.WorkspaceID) func() {
	if b == nil {
		return func() {}
	}
	return lockWorkspaceMutex(&b.approvalWorkspaceLocksMu, &b.approvalWorkspaceLocks, workspaceID)
}

func (b *Biz) lockApprovalWorkspaceLifecycleMutation(workspaceID common.WorkspaceID) func() {
	if b == nil {
		return func() {}
	}
	unlockWorkspace := b.lockApprovalWorkspaceMutation(workspaceID)
	b.approvalLifecycleMu.Lock()
	return func() {
		b.approvalLifecycleMu.Unlock()
		unlockWorkspace()
	}
}

func isDecisionNotFound(err error) bool {
	return errors.Is(err, common.ErrNotFound)
}
