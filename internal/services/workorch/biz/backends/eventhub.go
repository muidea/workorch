package backend

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	workorchdeventmapping "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/eventmapping"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	memoryevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	resultevents "github.com/muidea/workorch/internal/modules/blocks/result/pkg/events"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/events"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	port "github.com/muidea/workorch/internal/pkg/workorchport"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// eventHubBackend extends the local backend with EventHub-driven progress
// subscriptions, replacing fixed-interval polling with reactive events.
type eventHubBackend struct {
	commandHub magicevent.Hub
	evtImpl    *eventHubEventsBackend
}

// NewEventHub creates a port.Backend using EventHub for progress events.
func NewEventHub(commandHub magicevent.Hub) port.Backend {
	b := &eventHubBackend{
		commandHub: commandHub,
	}
	b.evtImpl = &eventHubEventsBackend{parent: b}
	return b
}

func (b *eventHubBackend) resolveApplicationReadView() (projectioncontract.ApplicationReadView, error) {
	if b == nil || b.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	return workorchdeps.ResolveApplicationReadView(b.commandHub, workorchdeps.ConsumerWorkorchService)
}

func (b *eventHubBackend) Workspace() port.WorkspaceBackend {
	return &eventHubWorkspaceBackend{parent: b}
}
func (b *eventHubBackend) Goal() port.GoalBackend         { return &eventHubGoalBackend{parent: b} }
func (b *eventHubBackend) DoD() port.DoDBackend           { return &eventHubDoDBackend{parent: b} }
func (b *eventHubBackend) Run() port.RunBackend           { return &eventHubRunBackend{parent: b} }
func (b *eventHubBackend) Decision() port.DecisionBackend { return &eventHubDecisionBackend{parent: b} }
func (b *eventHubBackend) Approval() port.ApprovalBackend { return &eventHubApprovalBackend{parent: b} }
func (b *eventHubBackend) Soul() port.SoulBackend         { return &eventHubSoulBackend{parent: b} }
func (b *eventHubBackend) Skill() port.SkillBackend       { return &eventHubSkillBackend{parent: b} }
func (b *eventHubBackend) MCP() port.MCPBackend           { return &eventHubMCPBackend{parent: b} }
func (b *eventHubBackend) Memory() port.MemoryBackend     { return &eventHubMemoryBackend{parent: b} }
func (b *eventHubBackend) Template() port.TemplateBackend { return &eventHubTemplateBackend{parent: b} }
func (b *eventHubBackend) Config() port.ConfigBackend     { return &eventHubConfigBackend{parent: b} }

// Events overrides the stub to provide EventHub-driven subscriptions.
func (b *eventHubBackend) Events() port.EventsBackend { return b.evtImpl }

// ProjectionEvents is the typed projection-invalidation surface for TUI.
func (b *eventHubBackend) ProjectionEvents() port.WorkspaceProjectionEventsBackend {
	return &eventHubProjectionEventsBackend{parent: b}
}

// ── EventHub Events port.Backend ──

type eventHubEventsBackend struct {
	parent *eventHubBackend
	mu     sync.Mutex
	subs   []func()
}

var eventHubObserverSequence atomic.Uint64

func (b *eventHubEventsBackend) Subscribe(ctx context.Context, handler port.EventHandler) (func(), error) {
	// Generic/full event stream for agent/CLI tooling only.
	// TUI projection refresh must use ProjectionEvents, not this path.
	b.mu.Lock()
	defer b.mu.Unlock()

	unsubscribers := make([]func(), 0, 1)
	if b.parent.commandHub != nil {
		sequence := eventHubObserverSequence.Add(1)
		eventstreamObserverID := fmt.Sprintf("/eventstream/consumers/services/workorch/backend/%d", sequence)
		eventstreamObserver := magicevent.NewSimpleObserverWithMatchID(eventstreamObserverID, eventstreamObserverID, b.parent.commandHub)
		if err := eventstreamObserver.Subscribe(eventstreamevents.TopicEventStreamRecordAppended, func(event magicevent.Event, result magicevent.Result) {
			data, ok := event.Data().(eventstreamevents.EventRecordAppendedData)
			if ok {
				evt := convertBackendEvent(eventRecordBackendEvent(data.Record))
				if evt.Type != "" {
					handler(event.Context(), evt)
				}
			}
			if result != nil {
				result.Set(nil, nil)
			}
		}); err != nil {
			return nil, err
		}
		workspaceObserverID := fmt.Sprintf("/workspace/consumers/services/workorch/backend/%d", sequence)
		workspaceObserver := magicevent.NewSimpleObserverWithMatchID(workspaceObserverID, workspaceObserverID, b.parent.commandHub)
		if err := workspaceObserver.Subscribe(workspaceevents.TopicWorkspaceDeleted, func(event magicevent.Event, result magicevent.Result) {
			data, ok := event.Data().(workspaceevents.WorkspaceDeletedData)
			if ok && event.Source() == "blocks/workspace" && data.Validate() == nil {
				evt := convertBackendEvent(workspaceDeletedBackendEvent(data))
				if evt.Type != "" {
					handler(event.Context(), evt)
				}
			}
			if result != nil {
				result.Set(nil, nil)
			}
		}); err != nil {
			if cleanupErr := eventstreamObserver.Unsubscribe(eventstreamevents.TopicEventStreamRecordAppended); cleanupErr != nil {
				return nil, errors.Join(err, cleanupErr)
			}
			return nil, err
		}
		unsubscribers = append(unsubscribers, func() {
			if err := eventstreamObserver.Unsubscribe(eventstreamevents.TopicEventStreamRecordAppended); err != nil {
				slog.Error("event stream unsubscribe failed", "error", err)
			}
			if err := workspaceObserver.Unsubscribe(workspaceevents.TopicWorkspaceDeleted); err != nil {
				slog.Error("workspace unsubscribe failed", "error", err)
			}
		})
	}

	unsub := func() {
		for _, unsubscribe := range unsubscribers {
			if unsubscribe != nil {
				unsubscribe()
			}
		}
	}
	b.subs = append(b.subs, unsub)
	return unsub, nil
}

// ── EventHub Projection Events port.Backend (typed, TUI-facing) ──

type eventHubProjectionEventsBackend struct {
	parent *eventHubBackend
	mu     sync.Mutex
	subs   []func()
}

func (b *eventHubProjectionEventsBackend) SubscribeWorkspaceProjection(
	ctx context.Context,
	onChanged port.WorkspaceProjectionChangedHandler,
	onStatus port.SubscriptionStatusHandler,
) (func(), error) {
	if b == nil || b.parent == nil {
		return func() {}, fmt.Errorf("%w: eventhub projection backend unavailable", common.ErrInvalidArgument)
	}
	if onChanged == nil {
		return func() {}, fmt.Errorf("%w: projection changed handler required", common.ErrInvalidArgument)
	}
	publishStatus := func(status port.SubscriptionStatus) {
		if onStatus != nil {
			onStatus(ctx, status)
		}
	}
	publishStatus(port.SubscriptionStatus{State: port.SubscriptionConnecting})
	if b.parent.commandHub == nil {
		publishStatus(port.SubscriptionStatus{State: port.SubscriptionDegraded, LastError: "command hub unavailable"})
		return func() {}, fmt.Errorf("%w: command hub unavailable", common.ErrInvalidArgument)
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	observerID := fmt.Sprintf("/workorchd/consumers/services/workorch/projection/%d", eventHubObserverSequence.Add(1))
	observer := magicevent.NewSimpleObserverWithMatchID(observerID, observerID, b.parent.commandHub)
	if err := observer.Subscribe(workorchdevents.TopicWorkspaceProjectionChanged, func(event magicevent.Event, result magicevent.Result) {
		if data, ok := event.Data().(workorchdevents.WorkspaceProjectionChangedData); ok {
			info := workspaceProjectionChangedInfoFromData(data, event.ID())
			onChanged(event.Context(), info)
		}
		if result != nil {
			result.Set(nil, nil)
		}
	}); err != nil {
		publishStatus(port.SubscriptionStatus{State: port.SubscriptionDegraded, LastError: err.Error()})
		return func() {}, err
	}
	unsub := func() {
		if err := observer.Unsubscribe(workorchdevents.TopicWorkspaceProjectionChanged); err != nil {
			publishStatus(port.SubscriptionStatus{State: port.SubscriptionDegraded, LastError: err.Error()})
		}
	}
	b.subs = append(b.subs, unsub)
	// Subscription is established once the typed observer is attached.
	publishStatus(port.SubscriptionStatus{State: port.SubscriptionLive})
	return unsub, nil
}

func workspaceProjectionChangedInfoFromData(data workorchdevents.WorkspaceProjectionChangedData, eventID string) projectioncontract.WorkspaceProjectionChanged {
	return projectioncontract.WorkspaceProjectionChanged{
		ID:          strings.TrimSpace(eventID),
		WorkspaceID: string(data.WorkspaceID),
		RunID:       string(data.RunID),
		Revision: projectioncontract.WorkspaceRefreshRevision{
			StreamGeneration:        data.StreamGeneration,
			StreamRevision:          data.GlobalRevision,
			WorkspaceRevision:       data.WorkspaceRevision,
			ProjectedSourceRevision: data.ProjectedSourceRevision,
			RuntimeStateRevision:    data.RuntimeStateRevision,
			EvidenceSequence:        data.EvidenceSequence,
			ActivityRevision:        data.ActivityRevision,
		},
		ChangedSections: append([]projectioncontract.WorkspaceProjectionSection(nil), data.ChangedSections...),
		ProjectionState: data.ProjectionState,
		UpdatedAt:       data.UpdatedAt,
	}
}

type backendEventData struct {
	ID          string         `json:"id"`
	Topic       string         `json:"topic"`
	SubjectID   string         `json:"subjectId,omitempty"`
	WorkspaceID string         `json:"workspaceId,omitempty"`
	RunID       string         `json:"runId,omitempty"`
	Revision    int64          `json:"revision,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
}

func eventRecordBackendEvent(data eventstreamevents.EventRecordData) backendEventData {
	return backendEventData{
		ID:          string(data.ID),
		Topic:       data.Topic,
		SubjectID:   data.SubjectID,
		WorkspaceID: string(data.WorkspaceID),
		RunID:       string(data.RunID),
		Revision:    data.Revision,
		Payload:     data.Payload.Map(),
	}
}

func workspaceDeletedBackendEvent(data workspaceevents.WorkspaceDeletedData) backendEventData {
	return backendEventData{
		ID:          data.DeletionID,
		Topic:       workspaceevents.TopicWorkspaceDeleted,
		SubjectID:   data.DeletionID,
		WorkspaceID: string(data.WorkspaceID),
		Revision:    int64(data.WorkspaceRevision),
		Payload: map[string]any{
			"deletionId":        data.DeletionID,
			"requestId":         data.RequestID,
			"mode":              string(data.Mode),
			"disposition":       string(data.Disposition),
			"deletionRevision":  data.DeletionRevision,
			"workspaceRevision": data.WorkspaceRevision,
			"completedAt":       data.CompletedAt.UTC().Format(time.RFC3339Nano),
		},
	}
}

func convertBackendEvent(envelope backendEventData) (ret port.Event) {
	defer func() {
		if ret.Type != "" {
			ret.ID = envelope.ID
			ret.Revision = envelope.Revision
		}
	}()
	switch envelope.Topic {
	case workorchdevents.TopicWorkspaceProjectionChanged:
		return port.Event{Type: port.EventWorkspaceProjectionChanged, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), Payload: envelope.Payload}
	case workspaceevents.TopicWorkspaceCreated:
		return port.Event{Type: port.EventWorkspaceCreated, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), Payload: envelope.Payload}
	case workspaceevents.TopicWorkspaceStateChanged:
		return port.Event{Type: port.EventWorkspaceStateChanged, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), Payload: envelope.Payload}
	case workspaceevents.TopicWorkspaceDeleted:
		return port.Event{Type: port.EventWorkspaceDeleted, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), Payload: envelope.Payload}
	case workspaceevents.TopicGoalDefined:
		return port.Event{Type: port.EventGoalDefined, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), Payload: enrichSubjectPayload(envelope.Payload, "goalId", envelope.SubjectID)}
	case workspaceevents.TopicDoDDefined:
		return port.Event{Type: port.EventDoDDefined, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), Payload: enrichSubjectPayload(envelope.Payload, "doDId", envelope.SubjectID)}
	case runevents.TopicRunCreated, runevents.TopicRunStateChanged:
		return port.Event{Type: port.EventRunStateChanged, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: envelope.Payload}
	case governanceevents.TopicTicketCreated:
		return port.Event{Type: port.EventDecisionCreated, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "ticketId", envelope.SubjectID)}
	case governanceevents.TopicTicketResolved:
		return port.Event{Type: port.EventDecisionResolved, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "ticketId", envelope.SubjectID)}
	case governanceevents.TopicApprovalResolved:
		return port.Event{Type: port.EventApprovalResolved, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "approvalId", envelope.SubjectID)}
	case resultevents.TopicResultAccepted, resultevents.TopicResultRejected, resultevents.TopicResultSuperseded:
		return port.Event{Type: port.EventResultAccepted, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: envelope.Payload}
	case memoryevents.TopicMemoryCreated:
		return port.Event{Type: port.EventMemoryCreated, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "memoryId", envelope.SubjectID)}
	case memoryevents.TopicMemoryUpdated:
		return port.Event{Type: port.EventMemoryUpdated, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "memoryId", envelope.SubjectID)}
	case memoryevents.TopicMemoryDeleted:
		return port.Event{Type: port.EventMemoryDeleted, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "memoryId", envelope.SubjectID)}
	case memoryevents.TopicMemoryRecallRecorded:
		return port.Event{Type: port.EventMemoryRecallRecorded, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "traceId", envelope.SubjectID)}
	case governanceevents.TopicGovernanceAutoEvaluated:
		return port.Event{Type: port.EventGovernanceEvaluated, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "traceId", envelope.SubjectID)}
	case governanceevents.TopicGovernanceAutoResolved:
		return port.Event{Type: port.EventGovernanceResolved, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "traceId", envelope.SubjectID)}
	case governanceevents.TopicGovernanceAutoEscalated:
		return port.Event{Type: port.EventGovernanceEscalated, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "traceId", envelope.SubjectID)}
	case governanceevents.TopicGovernanceAutoBlocked:
		return port.Event{Type: port.EventGovernanceBlocked, WorkspaceID: common.WorkspaceID(envelope.WorkspaceID), RunID: common.RunID(envelope.RunID), Payload: enrichSubjectPayload(envelope.Payload, "traceId", envelope.SubjectID)}
	default:
		return port.Event{}
	}
}

func enrichSubjectPayload(payload map[string]any, key string, subjectID string) map[string]any {
	if subjectID == "" {
		return payload
	}
	if value, ok := payload[key].(string); ok && value != "" {
		return payload
	}
	next := make(map[string]any, len(payload)+1)
	for k, v := range payload {
		next[k] = v
	}
	next[key] = subjectID
	return next
}

// ── EventHub command backends ──

type eventHubWorkspaceBackend struct{ parent *eventHubBackend }

func (b *eventHubWorkspaceBackend) Get(ctx context.Context, id common.WorkspaceID) (*projectioncontract.Workspace, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetWorkspace(ctx, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
func (b *eventHubWorkspaceBackend) List(ctx context.Context) ([]projectioncontract.Workspace, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListWorkspaces(ctx)
}
func (b *eventHubWorkspaceBackend) Snapshot(ctx context.Context, id common.WorkspaceID) (*projectioncontract.WorkspaceSnapshot, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetWorkspaceSnapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (b *eventHubWorkspaceBackend) RuntimeView(ctx context.Context, req projectioncontract.WorkspaceRuntimeViewQuery) (*projectioncontract.WorkspaceRuntimeView, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	if strings.TrimSpace(string(req.WorkspaceID)) == "" {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(
		workorchdevents.TopicWorkorchDCommandReadWorkspaceRuntimeView,
		"workorch-cli",
		workorchdevents.CommandDestination,
		magicevent.NewHeader(),
		ctx,
		workorchdevents.ReadWorkspaceRuntimeViewCommand{Query: req},
	)
	bindCLIEvent(event, workorchdevents.TopicWorkorchDCommandReadWorkspaceRuntimeView, "workspace", string(req.WorkspaceID), req.WorkspaceID, "")
	result, err := cliWorkspaceRuntimeViewResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	view := workorchdeventmapping.RuntimeViewPort(result.View)
	return &view, nil
}

func (b *eventHubWorkspaceBackend) UpdateLLMSelection(ctx context.Context, id common.WorkspaceID, selection *runtimecontract.ProviderInferenceSelection, expectedRevision uint64) (*projectioncontract.Workspace, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || id == "" {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIWorkspaceUpdateLLMSelection, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIWorkspaceUpdateLLMSelectionCommand{WorkspaceID: id, Selection: runtimecontract.CloneProviderInferenceSelection(selection), ExpectedRevision: expectedRevision})
	bindCLIEvent(event, workorchdevents.TopicCLIWorkspaceUpdateLLMSelection, "workspace", string(id), id, "")
	result, err := cliWorkspaceUpdateLLMSelectionResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	item, mapErr := workorchdeventmapping.WorkspaceProjection(result.Workspace)
	return &item, mapErr
}

func (b *eventHubWorkspaceBackend) Delete(ctx context.Context, id common.WorkspaceID, purge bool) error {
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIWorkspaceDelete, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIWorkspaceDeleteCommand{WorkspaceID: id, Purge: purge})
	bindCLIEvent(event, workorchdevents.TopicCLIWorkspaceDelete, "workspace", string(id), id, "")
	_, err := cliWorkspaceDeleteResponse(b.parent.commandHub.Send(event))
	return err
}

type eventHubGoalBackend struct{ parent *eventHubBackend }

func (b *eventHubGoalBackend) Define(ctx context.Context, wsID common.WorkspaceID, text string) (*workorchdefinitioncontract.Goal, error) {
	return nil, fmt.Errorf("%w: 旧 Goal 写操作已退休，请通过 Web 持久规格创作完成审查与确认", common.ErrConflict)
}
func (b *eventHubGoalBackend) List(ctx context.Context, wsID common.WorkspaceID) ([]workorchdefinitioncontract.Goal, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListGoals(ctx, wsID)
}
func (b *eventHubGoalBackend) Get(ctx context.Context, wsID common.WorkspaceID, id common.GoalID) (*workorchdefinitioncontract.Goal, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetGoal(ctx, wsID, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
func (b *eventHubGoalBackend) Update(ctx context.Context, wsID common.WorkspaceID, id common.GoalID, text string) (*workorchdefinitioncontract.Goal, error) {
	return nil, fmt.Errorf("%w: 旧 Goal 写操作已退休，请通过 Web 持久规格创作完成审查与确认", common.ErrConflict)
}

type eventHubDoDBackend struct{ parent *eventHubBackend }

func (b *eventHubDoDBackend) Define(ctx context.Context, wsID common.WorkspaceID, items []string) (*workorchdefinitioncontract.DoD, error) {
	return nil, fmt.Errorf("%w: 旧 DoD 写操作已退休，请通过 Web 持久规格创作完成审查与确认", common.ErrConflict)
}
func (b *eventHubDoDBackend) List(ctx context.Context, wsID common.WorkspaceID) ([]workorchdefinitioncontract.DoD, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListDoDs(ctx, wsID)
}
func (b *eventHubDoDBackend) Get(ctx context.Context, wsID common.WorkspaceID, id common.DoDID) (*workorchdefinitioncontract.DoD, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetDoD(ctx, wsID, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
func (b *eventHubDoDBackend) Update(ctx context.Context, wsID common.WorkspaceID, id common.DoDID, items []string) (*workorchdefinitioncontract.DoD, error) {
	return nil, fmt.Errorf("%w: 旧 DoD 写操作已退休，请通过 Web 持久规格创作完成审查与确认", common.ErrConflict)
}

type eventHubRunBackend struct{ parent *eventHubBackend }

func (b *eventHubRunBackend) Command(ctx context.Context, req port.WorkspaceRunCommand) (*port.RunCommandResult, error) {
	if b == nil || b.parent == nil {
		return nil, common.ErrInvalidArgument
	}
	intent, err := port.ValidateWorkspaceRunCommand(req)
	if err != nil {
		return nil, err
	}
	source := normalizedRunCommandSource(req.Source)
	requestID := strings.TrimSpace(req.RequestID)
	if requestID == "" {
		requestID = newCLIRequestID()
	}
	if b.parent.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	command := workorchdevents.WorkspaceRunRequestedCommand{
		WorkspaceID: req.WorkspaceID,
		Intent:      string(intent),
		Reason:      req.Reason,
		RequestID:   requestID,
		Source:      source,
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested, "workorch/"+source, workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	event.BindLaneKey(events.EventHubLaneKeyFor(workorchdevents.Contracts(), workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested, eventcontract.LaneScope{
		WorkspaceID: string(req.WorkspaceID),
	}))
	response := b.parent.commandHub.Send(event)
	if response == nil {
		return nil, fmt.Errorf("%w: run command %s returned no result", common.ErrConflict, event.ID())
	}
	if err := response.Error(); err != nil {
		return nil, err
	}
	data, resultErr := response.Get()
	if resultErr != nil {
		return nil, resultErr
	}
	result, ok := data.(workorchdevents.WorkspaceRunRequestedResult)
	if !ok || result.WorkspaceID != req.WorkspaceID || strings.TrimSpace(result.RequestID) != requestID || string(result.Kind) != string(intent) {
		return nil, fmt.Errorf("%w: run command %s returned an invalid owner outcome", common.ErrConflict, event.ID())
	}
	if err := result.Validate(); err != nil {
		return nil, fmt.Errorf("%w: run command %s returned an invalid owner admission: %v", common.ErrConflict, event.ID(), err)
	}
	returnValue := port.RunCommandResult(runtimecontract.RuntimeExecutionIntentAdmission(result))
	return &returnValue, nil
}

func normalizedRunCommandSource(source string) string {
	source = strings.TrimSpace(source)
	if source == "" {
		return "client"
	}
	return source
}

func firstNonEmptyBackendString(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func (b *eventHubRunBackend) Get(ctx context.Context, wsID common.WorkspaceID, id common.RunID) (*projectioncontract.Run, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetRun(ctx, wsID, id)
	if err != nil {
		return nil, err
	}
	ret := projectioncontract.CloneRun(item)
	return &ret, nil
}
func (b *eventHubRunBackend) List(ctx context.Context, wsID common.WorkspaceID) ([]projectioncontract.Run, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	items, err := view.ListRuns(ctx, wsID)
	return projectioncontract.CloneRuns(items), err
}
func (b *eventHubRunBackend) Status(ctx context.Context, wsID common.WorkspaceID, id common.RunID) (*projectioncontract.RunStatus, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetRunStatus(ctx, wsID, id)
	if err != nil {
		return nil, err
	}
	status := projectioncontract.CloneRunStatus(item)
	return &status, nil
}

type eventHubDecisionBackend struct{ parent *eventHubBackend }

func (b *eventHubDecisionBackend) Resolve(ctx context.Context, req port.ResolveDecisionRequest) (*projectioncontract.Decision, error) {
	if err := requireEventHubWorkspaceScope(req.WorkspaceID, workorchdevents.TopicCLIDecisionResolve); err != nil {
		return nil, err
	}
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIDecisionResolve, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIDecisionResolveCommand{RequestID: newCLIRequestID(), Request: req})
	bindCLIEvent(event, workorchdevents.TopicCLIDecisionResolve, "decision", string(req.TicketID), req.WorkspaceID, "")
	result, err := cliDecisionResolveResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return &result.Decision, nil
}
func (b *eventHubDecisionBackend) BatchResolve(ctx context.Context, wsID common.WorkspaceID, ticketIDs []common.TicketID, resolutionType string, payload workorcheventpayload.Payload) ([]projectioncontract.Decision, error) {
	if err := requireEventHubWorkspaceScope(wsID, workorchdevents.TopicCLIDecisionBatchResolve); err != nil {
		return nil, err
	}
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	command := workorchdevents.CLIDecisionBatchResolveCommand{RequestID: newCLIRequestID(), WorkspaceID: wsID, TicketIDs: append([]common.TicketID(nil), ticketIDs...), ResolutionType: resolutionType, Payload: payload.Clone()}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIDecisionBatchResolve, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	bindCLIEvent(event, workorchdevents.TopicCLIDecisionBatchResolve, "workspace", string(wsID), wsID, "")
	result, err := cliDecisionBatchResolveResponse(b.parent.commandHub.Send(event))
	return result.Decisions, err
}
func (b *eventHubDecisionBackend) List(ctx context.Context, wsID common.WorkspaceID) ([]projectioncontract.Decision, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListDecisions(ctx, wsID)
}
func (b *eventHubDecisionBackend) Get(ctx context.Context, wsID common.WorkspaceID, id common.TicketID) (*projectioncontract.Decision, error) {
	if err := requireEventHubWorkspaceScope(wsID, "decision.get"); err != nil {
		return nil, err
	}
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetDecision(ctx, wsID, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

type eventHubApprovalBackend struct{ parent *eventHubBackend }

func (b *eventHubApprovalBackend) Approve(ctx context.Context, wsID common.WorkspaceID, id common.ApprovalID, payload ...workorcheventpayload.Payload) (*projectioncontract.Approval, error) {
	if err := requireEventHubWorkspaceScope(wsID, workorchdevents.TopicCLIApprovalApprove); err != nil {
		return nil, err
	}
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	command := workorchdevents.CLIApprovalApproveCommand{RequestID: newCLIRequestID(), WorkspaceID: wsID, ApprovalID: id, Payload: firstTypedApprovalPayload(payload)}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIApprovalApprove, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	bindCLIEvent(event, workorchdevents.TopicCLIApprovalApprove, "approval", string(id), wsID, "")
	result, err := cliApprovalApproveResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return &result.Approval, nil
}
func (b *eventHubApprovalBackend) Reject(ctx context.Context, wsID common.WorkspaceID, id common.ApprovalID, payload ...workorcheventpayload.Payload) (*projectioncontract.Approval, error) {
	if err := requireEventHubWorkspaceScope(wsID, workorchdevents.TopicCLIApprovalReject); err != nil {
		return nil, err
	}
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	command := workorchdevents.CLIApprovalRejectCommand{RequestID: newCLIRequestID(), WorkspaceID: wsID, ApprovalID: id, Payload: firstTypedApprovalPayload(payload)}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIApprovalReject, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	bindCLIEvent(event, workorchdevents.TopicCLIApprovalReject, "approval", string(id), wsID, "")
	result, err := cliApprovalRejectResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return &result.Approval, nil
}
func (b *eventHubApprovalBackend) BatchResolve(ctx context.Context, wsID common.WorkspaceID, ids []common.ApprovalID, action string, payload ...workorcheventpayload.Payload) ([]projectioncontract.Approval, error) {
	if err := requireEventHubWorkspaceScope(wsID, workorchdevents.TopicCLIApprovalBatchResolve); err != nil {
		return nil, err
	}
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	command := workorchdevents.CLIApprovalBatchResolveCommand{RequestID: newCLIRequestID(), WorkspaceID: wsID, ApprovalIDs: append([]common.ApprovalID(nil), ids...), Action: action, Payload: firstTypedApprovalPayload(payload)}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIApprovalBatchResolve, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	bindCLIEvent(event, workorchdevents.TopicCLIApprovalBatchResolve, "workspace", string(wsID), wsID, "")
	result, err := cliApprovalBatchResolveResponse(b.parent.commandHub.Send(event))
	return result.Approvals, err
}

func firstTypedApprovalPayload(payload []workorcheventpayload.Payload) workorcheventpayload.Payload {
	for _, candidate := range payload {
		if len(candidate.Fields) > 0 {
			return candidate.Clone()
		}
	}
	return workorcheventpayload.Payload{}
}
func (b *eventHubApprovalBackend) List(ctx context.Context, wsID common.WorkspaceID) ([]projectioncontract.Approval, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListApprovals(ctx, wsID)
}
func (b *eventHubApprovalBackend) Get(ctx context.Context, wsID common.WorkspaceID, id common.ApprovalID) (*projectioncontract.Approval, error) {
	if err := requireEventHubWorkspaceScope(wsID, "approval.get"); err != nil {
		return nil, err
	}
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetApproval(ctx, wsID, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func newCLIRequestID() string {
	return fmt.Sprintf("cli-%d", time.Now().UTC().UnixNano())
}

func requireEventHubWorkspaceScope(wsID common.WorkspaceID, command string) error {
	if strings.TrimSpace(string(wsID)) == "" {
		return fmt.Errorf("%w: command %s requires workspace scope", common.ErrInvalidArgument, command)
	}
	return nil
}

type eventHubSoulBackend struct{ parent *eventHubBackend }

func (b *eventHubSoulBackend) Create(ctx context.Context, s *workorchdefinitioncontract.SoulMutation) (*workorchdefinitioncontract.Soul, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || s == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLISoulCreate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLISoulCreateCommand{Soul: *s})
	bindCLIEvent(event, workorchdevents.TopicCLISoulCreate, "soul", string(s.ID), "", "")
	result, err := cliSoulCreateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return &result.Soul, nil
}
func (b *eventHubSoulBackend) Get(ctx context.Context, id common.SoulID) (*workorchdefinitioncontract.Soul, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetSoul(ctx, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
func (b *eventHubSoulBackend) List(ctx context.Context) ([]workorchdefinitioncontract.Soul, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListSouls(ctx)
}
func (b *eventHubSoulBackend) Update(ctx context.Context, id common.SoulID, s *workorchdefinitioncontract.SoulMutation) (*workorchdefinitioncontract.Soul, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || s == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLISoulUpdate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLISoulUpdateCommand{SoulID: id, Soul: *s})
	bindCLIEvent(event, workorchdevents.TopicCLISoulUpdate, "soul", string(id), "", "")
	result, err := cliSoulUpdateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return &result.Soul, nil
}
func (b *eventHubSoulBackend) Delete(ctx context.Context, id common.SoulID) error {
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLISoulDelete, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLISoulDeleteCommand{SoulID: id})
	bindCLIEvent(event, workorchdevents.TopicCLISoulDelete, "soul", string(id), "", "")
	_, err := cliSoulDeleteResponse(b.parent.commandHub.Send(event))
	return err
}

type eventHubSkillBackend struct{ parent *eventHubBackend }

func (b *eventHubSkillBackend) Create(ctx context.Context, s *workorchdefinitioncontract.SkillMutation) (*workorchdefinitioncontract.Skill, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || s == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLISkillCreate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLISkillCreateCommand{Skill: *s})
	bindCLIEvent(event, workorchdevents.TopicCLISkillCreate, "skill", string(s.ID), "", "")
	result, err := cliSkillCreateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return &result.Skill, nil
}
func (b *eventHubSkillBackend) Get(ctx context.Context, id common.SkillID) (*workorchdefinitioncontract.Skill, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetSkill(ctx, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
func (b *eventHubSkillBackend) List(ctx context.Context) ([]workorchdefinitioncontract.Skill, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListSkills(ctx)
}

type eventHubMCPBackend struct{ parent *eventHubBackend }

func (b *eventHubMCPBackend) CreateServer(ctx context.Context, s *workorchdefinitioncontract.MCPServerMutation) (*workorchdefinitioncontract.MCPServer, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || s == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIMCPServerCreate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIMCPServerCreateCommand{Server: workorchdeventmapping.MCPServerMutationDTO(*s)})
	bindCLIEvent(event, workorchdevents.TopicCLIMCPServerCreate, "mcp-server", s.ID, "", "")
	result, err := cliMCPServerCreateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	server, mapErr := workorchdeventmapping.MCPServerManagement(result.Server)
	return &server, mapErr
}
func (b *eventHubMCPBackend) GetServer(ctx context.Context, id common.MCPServerID) (*workorchdefinitioncontract.MCPServer, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetMCPServer(ctx, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
func (b *eventHubMCPBackend) ListServers(ctx context.Context) ([]workorchdefinitioncontract.MCPServer, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListMCPServers(ctx)
}
func (b *eventHubMCPBackend) UpdateServer(ctx context.Context, id common.MCPServerID, s *workorchdefinitioncontract.MCPServerMutation) (*workorchdefinitioncontract.MCPServer, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || s == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIMCPServerUpdate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIMCPServerUpdateCommand{ServerID: id, Server: workorchdeventmapping.MCPServerMutationDTO(*s)})
	bindCLIEvent(event, workorchdevents.TopicCLIMCPServerUpdate, "mcp-server", string(id), "", "")
	result, err := cliMCPServerUpdateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	server, mapErr := workorchdeventmapping.MCPServerManagement(result.Server)
	return &server, mapErr
}
func (b *eventHubMCPBackend) ListCapabilities(ctx context.Context) ([]workorchdefinitioncontract.MCPCapability, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListMCPCapabilities(ctx)
}

type eventHubMemoryBackend struct{ parent *eventHubBackend }

func (b *eventHubMemoryBackend) Create(ctx context.Context, wsID common.WorkspaceID, m *workorchdefinitioncontract.MemoryMutation) (*workorchdefinitioncontract.MemoryItem, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || m == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIMemoryCreate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIMemoryCreateCommand{WorkspaceID: wsID, Memory: *m})
	bindCLIEvent(event, workorchdevents.TopicCLIMemoryCreate, "memory", m.MemoryID, wsID, common.RunID(m.RunID))
	result, err := cliMemoryCreateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return &result.Memory, nil
}
func (b *eventHubMemoryBackend) Get(ctx context.Context, wsID common.WorkspaceID, id common.MemoryID) (*workorchdefinitioncontract.MemoryItem, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetMemory(ctx, wsID, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
func (b *eventHubMemoryBackend) Update(ctx context.Context, wsID common.WorkspaceID, id common.MemoryID, m *workorchdefinitioncontract.MemoryMutation) (*workorchdefinitioncontract.MemoryItem, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || m == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIMemoryUpdate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIMemoryUpdateCommand{WorkspaceID: wsID, MemoryID: id, Memory: *m})
	bindCLIEvent(event, workorchdevents.TopicCLIMemoryUpdate, "memory", string(id), wsID, common.RunID(m.RunID))
	result, err := cliMemoryUpdateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return &result.Memory, nil
}
func (b *eventHubMemoryBackend) Delete(ctx context.Context, wsID common.WorkspaceID, id common.MemoryID) error {
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIMemoryDelete, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIMemoryDeleteCommand{WorkspaceID: wsID, MemoryID: id})
	bindCLIEvent(event, workorchdevents.TopicCLIMemoryDelete, "memory", string(id), wsID, "")
	_, err := cliMemoryDeleteResponse(b.parent.commandHub.Send(event))
	return err
}
func (b *eventHubMemoryBackend) List(ctx context.Context, wsID common.WorkspaceID) ([]workorchdefinitioncontract.MemoryItem, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListMemories(ctx, wsID)
}
func (b *eventHubMemoryBackend) Search(ctx context.Context, req projectioncontract.MemorySearchQuery) ([]workorchdefinitioncontract.MemoryItem, error) {
	req = req.Normalized()
	if req.WorkspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.SearchMemories(ctx, req)
}

type eventHubTemplateBackend struct{ parent *eventHubBackend }

func (b *eventHubTemplateBackend) Create(ctx context.Context, t *workorchdefinitioncontract.WorkspaceTemplate) (*workorchdefinitioncontract.WorkspaceTemplate, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || t == nil {
		return nil, common.ErrInvalidArgument
	}
	dto, mapErr := workorchdeventmapping.TemplateDTO(*t)
	if mapErr != nil {
		return nil, mapErr
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLITemplateCreate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLITemplateCreateCommand{Template: dto})
	bindCLIEvent(event, workorchdevents.TopicCLITemplateCreate, "template", t.ID, "", "")
	result, err := cliTemplateCreateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	item, mapErr := workorchdeventmapping.TemplateManagement(result.Template)
	return &item, mapErr
}
func (b *eventHubTemplateBackend) Get(ctx context.Context, id string) (*workorchdefinitioncontract.WorkspaceTemplate, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	item, err := view.GetTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
func (b *eventHubTemplateBackend) List(ctx context.Context) ([]workorchdefinitioncontract.WorkspaceTemplate, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	return view.ListTemplates(ctx)
}
func (b *eventHubTemplateBackend) Update(ctx context.Context, id string, t *workorchdefinitioncontract.WorkspaceTemplate) (*workorchdefinitioncontract.WorkspaceTemplate, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil || t == nil {
		return nil, common.ErrInvalidArgument
	}
	dto, mapErr := workorchdeventmapping.TemplateDTO(*t)
	if mapErr != nil {
		return nil, mapErr
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLITemplateUpdate, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLITemplateUpdateCommand{TemplateID: id, Template: dto})
	bindCLIEvent(event, workorchdevents.TopicCLITemplateUpdate, "template", id, "", "")
	result, err := cliTemplateUpdateResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	item, mapErr := workorchdeventmapping.TemplateManagement(result.Template)
	return &item, mapErr
}
func (b *eventHubTemplateBackend) Delete(ctx context.Context, id string) error {
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLITemplateDelete, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLITemplateDeleteCommand{TemplateID: id})
	bindCLIEvent(event, workorchdevents.TopicCLITemplateDelete, "template", id, "", "")
	_, err := cliTemplateDeleteResponse(b.parent.commandHub.Send(event))
	return err
}

type eventHubConfigBackend struct{ parent *eventHubBackend }

func (b *eventHubConfigBackend) Get(ctx context.Context) (*port.ServiceConfig, error) {
	view, err := b.parent.resolveApplicationReadView()
	if err != nil {
		return nil, err
	}
	cfg, err := view.GetConfiguration(ctx)
	if err != nil {
		return nil, err
	}
	return port.ServiceConfigPtrFromConfiguration(&cfg), nil
}

func (b *eventHubConfigBackend) ListChatModelTargets(ctx context.Context) ([]port.ChatModelTargetOption, error) {
	cfg, err := b.Get(ctx)
	if err != nil {
		return nil, err
	}
	return port.NormalizeChatModelTargetOptions(cfg.ChatModelTargets), nil
}

func (b *eventHubConfigBackend) RefreshChatModelTargets(ctx context.Context) ([]port.ChatModelTargetOption, error) {
	if b == nil || b.parent == nil || b.parent.commandHub == nil {
		return nil, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIConfigurationRefreshChatModels, "workorch-cli", workorchdevents.CommandDestination, magicevent.NewHeader(), ctx, workorchdevents.CLIConfigurationRefreshChatModelsCommand{})
	bindCLIEvent(event, workorchdevents.TopicCLIConfigurationRefreshChatModels, "configuration", "chat-models", "", "")
	result, err := cliConfigurationRefreshChatModelsResponse(b.parent.commandHub.Send(event))
	if err != nil {
		return nil, err
	}
	return port.NormalizeChatModelTargetOptions(result.Configuration.ChatModelTargets), nil
}
