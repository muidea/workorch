package appservice

import (
	"context"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	workorchport "github.com/muidea/workorch/internal/pkg/workorchport"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func TestCLICommandDispatcherRunIsIdempotent(t *testing.T) {
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	reader := &staticCLIWorkspaceViewReader{workspaces: []appmodelcore.Workspace{{ID: "ws-cli-idempotent"}}}
	dispatcher := NewCLICommandDispatcher(&runtimecore.Session{}, hub, reader)
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if items := readCLIWorkspaceList(t, hub); len(items) != 1 || reader.listCalls != 1 {
		t.Fatalf("first result = %+v list calls = %d, want one handler", items, reader.listCalls)
	}
	dispatcher.Close()
	if _, err := workorchdeps.ResolveApplicationReadView(hub, workorchdeps.ConsumerWorkorchService); err == nil {
		t.Fatal("expected ApplicationReadView to be unregistered on Close")
	}
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("appmodelcore.Run after Close: %v", err)
	}
	if items := readCLIWorkspaceList(t, hub); len(items) != 1 || reader.listCalls != 2 {
		t.Fatalf("second result = %+v list calls = %d, want one handler per command", items, reader.listCalls)
	}
}

func readCLIWorkspaceList(t *testing.T, hub magicevent.Hub) []projectioncontract.Workspace {
	t.Helper()
	view, err := workorchdeps.ResolveApplicationReadView(hub, workorchdeps.ConsumerWorkorchService)
	if err != nil {
		t.Fatalf("resolve application read view: %v", err)
	}
	items, err := view.ListWorkspaces(context.Background())
	if err != nil {
		t.Fatalf("list workspaces via read view: %v", err)
	}
	return items
}

func TestCLIWorkspaceSnapshotCommandProjectsDetailView(t *testing.T) {
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	dispatcher := NewCLICommandDispatcher(&runtimecore.Session{}, hub, &staticCLIWorkspaceViewReader{snapshot: readmodelcore.WorkspaceSnapshotState{
		Workspace:      appmodelcore.Workspace{ID: "ws-cli-detail", ActiveRunID: "run-cli-active", ContextHints: map[string]any{"large": "profile"}, EvidencePolicies: []map[string]any{{"large": "policy"}}},
		Runs:           []appmodelcore.Run{{ID: "run-cli-active", WorkspaceID: "ws-cli-detail", State: "running"}},
		LLMUsageTraces: []projectioncontract.LLMUsageTrace{{ID: "usage-cli", RunID: "run-cli-active", ContextBudget: mustReadModelEventPayload(t, map[string]any{"failureSignature": strings.Repeat("x", 2048)})}},
	}})
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("run dispatcher: %v", err)
	}
	t.Cleanup(dispatcher.Close)

	view, err := workorchdeps.ResolveApplicationReadView(hub, workorchdeps.ConsumerWorkorchService)
	if err != nil {
		t.Fatalf("resolve application read view: %v", err)
	}
	snapshot, err := view.GetWorkspaceSnapshot(context.Background(), "ws-cli-detail")
	if err != nil {
		t.Fatalf("snapshot result: %v", err)
	}
	if len(snapshot.Runs) != 1 {
		t.Fatalf("runs = %+v", snapshot.Runs)
	}
	signature, _ := snapshot.LLMUsageTraces[0].ContextBudget.String("failureSignature")
	if len(signature) > workspaceSnapshotTraceProjectionStringLimitForTest() {
		t.Fatalf("failureSignature length = %d", len(signature))
	}
}

func TestCLIDecisionResolveDoesNotPublishExecutionAdmission(t *testing.T) {
	session, tickets, _ := newCountingDecisionRuntimeSession(t)
	const workspaceID = common.WorkspaceID("ws-cli-governance-owner")
	const runID = common.RunID("run-cli-governance-owner")
	const ticketID = common.TicketID("ticket-cli-governance-owner")
	if err := tickets.Create(context.Background(), &governancemodel.Ticket{ID: ticketID, WorkspaceID: workspaceID, RunID: runID, State: common.DecisionTicketStateOpen, Reason: "need replan"}); err != nil {
		t.Fatalf("create ticket: %v", err)
	}
	commandHub, err := session.RequiredCommandHub()
	if err != nil {
		t.Fatalf("session command hub: %v", err)
	}
	admissionCalls := 0
	observer := magicevent.NewSimpleObserver(workorchdevents.CommandDestination, commandHub)
	observer.Subscribe(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested, func(ev magicevent.Event, result magicevent.Result) {
		admissionCalls++
		command, _ := ev.Data().(workorchdevents.WorkspaceRunRequestedCommand)
		result.Set(workorchdevents.WorkspaceRunRequestedResult{WorkspaceID: command.WorkspaceID, RequestID: command.RequestID, Kind: "resume", Outcome: "reconciliation_requested", Reason: "current_run_continuation_accepted"}, nil)
	})
	t.Cleanup(func() { observer.Unsubscribe(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested) })
	dispatcher := NewCLICommandDispatcher(session, commandHub, nil)
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("run dispatcher: %v", err)
	}
	t.Cleanup(dispatcher.Close)
	command := workorchdevents.CLIDecisionResolveCommand{RequestID: "cmd-cli-replan", Request: workorchport.ResolveDecisionRequest{WorkspaceID: workspaceID, TicketID: ticketID, ResolutionType: governancecommon.ResolutionTypeReplan, Payload: workorcheventpayload.New(workorcheventpayload.StringField("operator", "tester"))}}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIDecisionResolve, "test", workorchdevents.CommandDestination, magicevent.NewHeader(), context.Background(), command)
	response := commandHub.Send(event)
	if response == nil || response.Error() != nil {
		t.Fatalf("decision response = %+v", response)
	}
	data, resultErr := response.Get()
	if resultErr != nil {
		t.Fatalf("decision result: %v", resultErr)
	}
	result, ok := data.(workorchdevents.CLIDecisionResolveResult)
	if !ok || result.Decision.ID != string(ticketID) {
		t.Fatalf("decision = %+v", data)
	}
	if admissionCalls != 0 {
		t.Fatalf("execution admission calls = %d, want zero; Decision owner/Orchestrator owns the continuation", admissionCalls)
	}
}

// projectioncontract.Approval is an owner-local fact.  Unlike a persisted Runtime governance
// ticket it has no aggregate binding to consume, so the CLI must not manufacture
// an execution-admission Resume after resolving it. The only Runtime user continuation
// remains the scoped resume command, whose admission is checked by Orchestrator.
func TestCLIApprovalResolveDoesNotPublishExecutionAdmission(t *testing.T) {
	ctx := context.Background()
	repository := newAppserviceCountingApprovalRepository()
	const workspaceID = common.WorkspaceID("ws-cli-approval-owner")
	const runID = common.RunID("run-cli-approval-owner")
	const approvalID = common.ApprovalID("approval-cli-owner")
	if err := repository.Create(ctx, &governancemodel.Approval{
		ID: approvalID, WorkspaceID: workspaceID, RunID: runID, StepID: "step-cli-approval-owner",
		Reason: "need operator approval", State: common.ApprovalStatePending,
	}); err != nil {
		t.Fatalf("create approval: %v", err)
	}
	session := newApprovalOnlySession(t, repository)
	commandHub, err := session.RequiredCommandHub()
	if err != nil {
		t.Fatalf("session command hub: %v", err)
	}
	admissionCalls := 0
	observer := magicevent.NewSimpleObserver(workorchdevents.CommandDestination, commandHub)
	observer.Subscribe(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested, func(ev magicevent.Event, result magicevent.Result) {
		admissionCalls++
		command, _ := ev.Data().(workorchdevents.WorkspaceRunRequestedCommand)
		result.Set(workorchdevents.WorkspaceRunRequestedResult{WorkspaceID: command.WorkspaceID, RequestID: command.RequestID, Kind: "resume", Outcome: "reconciliation_requested", Reason: "current_run_continuation_accepted"}, nil)
	})
	t.Cleanup(func() { observer.Unsubscribe(workorchdevents.TopicWorkorchDCommandWorkspaceRunRequested) })
	dispatcher := NewCLICommandDispatcher(session, commandHub, nil)
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("run dispatcher: %v", err)
	}
	t.Cleanup(dispatcher.Close)
	event := magicevent.NewEventWithContext(
		workorchdevents.TopicCLIApprovalApprove, "test", workorchdevents.CommandDestination,
		magicevent.NewHeader(), ctx,
		workorchdevents.CLIApprovalApproveCommand{RequestID: "cmd-cli-approval", WorkspaceID: workspaceID, ApprovalID: approvalID},
	)
	response := commandHub.Send(event)
	if response == nil || response.Error() != nil {
		t.Fatalf("approval response = %+v", response)
	}
	data, resultErr := response.Get()
	if resultErr != nil {
		t.Fatalf("approval result: %v", resultErr)
	}
	resolved, ok := data.(workorchdevents.CLIApprovalApproveResult)
	if !ok || resolved.Approval.ID != string(approvalID) || resolved.Approval.State != string(common.ApprovalStateApproved) {
		t.Fatalf("approval = %+v", data)
	}
	if admissionCalls != 0 {
		t.Fatalf("execution admission calls = %d, want zero; approval resolution is not a Runtime governance binding", admissionCalls)
	}
}

func TestCLIWorkspaceCommandsRejectMissingScope(t *testing.T) {
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	dispatcher := NewCLICommandDispatcher(&runtimecore.Session{}, hub, &staticCLIWorkspaceViewReader{})
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("run dispatcher: %v", err)
	}
	t.Cleanup(dispatcher.Close)
	view, err := workorchdeps.ResolveApplicationReadView(hub, workorchdeps.ConsumerWorkorchService)
	if err != nil {
		t.Fatalf("resolve application read view: %v", err)
	}
	if _, err := view.GetWorkspace(context.Background(), ""); err == nil {
		t.Fatal("GetWorkspace with empty workspaceID = nil, want error")
	}
	if _, err := view.GetWorkspaceSnapshot(context.Background(), ""); err == nil {
		t.Fatal("GetWorkspaceSnapshot with empty workspaceID = nil, want error")
	}
	event := magicevent.NewEventWithContext(workorchdevents.TopicCLIWorkspaceDelete, "test", workorchdevents.CommandDestination, magicevent.NewHeader(), context.Background(), workorchdevents.CLIWorkspaceDeleteCommand{})
	response := hub.Send(event)
	if response == nil || response.Error() == nil {
		t.Fatalf("topic %s response = %+v, want error", workorchdevents.TopicCLIWorkspaceDelete, response)
	}
}

func TestCLIWorkspaceListCommandUsesWorkspaceViewReader(t *testing.T) {
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	reader := &staticCLIWorkspaceViewReader{workspaces: []appmodelcore.Workspace{{ID: "ws-projection-list", Title: "projection list", State: "active"}}}
	dispatcher := NewCLICommandDispatcher(&runtimecore.Session{}, hub, reader)
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("run dispatcher: %v", err)
	}
	t.Cleanup(dispatcher.Close)
	items := readCLIWorkspaceList(t, hub)
	if reader.listCalls != 1 || len(items) != 1 || items[0].ID != "ws-projection-list" {
		t.Fatalf("result = %+v calls = %d", items, reader.listCalls)
	}
}

func TestCLIWorkspaceSnapshotCommandUsesProjectionViewReaderAndOmitsEventPayload(t *testing.T) {
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	reader := &staticCLIWorkspaceViewReader{snapshot: readmodelcore.WorkspaceSnapshotState{Workspace: appmodelcore.Workspace{ID: "ws-projection-snapshot"}, EventRecords: []projectioncontract.EventRecord{{ID: "event-large-payload", Topic: "runtime.event", SubjectType: "run", WorkspaceID: "ws-projection-snapshot", Payload: mustReadModelEventPayload(t, map[string]any{"state": "active", "failureReason": "provider unavailable"}), PayloadRef: "event://payload/event-large-payload"}}}}
	dispatcher := NewCLICommandDispatcher(&runtimecore.Session{}, hub, reader)
	if err := dispatcher.Run(); err != nil {
		t.Fatalf("run dispatcher: %v", err)
	}
	t.Cleanup(dispatcher.Close)
	view, err := workorchdeps.ResolveApplicationReadView(hub, workorchdeps.ConsumerWorkorchService)
	if err != nil {
		t.Fatalf("resolve application read view: %v", err)
	}
	snapshot, err := view.GetWorkspaceSnapshot(context.Background(), "ws-projection-snapshot")
	if err != nil {
		t.Fatalf("snapshot result: %v", err)
	}
	if reader.snapshotCalls != 1 || reader.lastSnapshotWorkspaceID != "ws-projection-snapshot" {
		t.Fatalf("snapshot calls = %d workspace = %q", reader.snapshotCalls, reader.lastSnapshotWorkspaceID)
	}
	if len(snapshot.EventRecords) != 1 {
		t.Fatalf("eventRecords = %+v", snapshot.EventRecords)
	}
	state, _ := snapshot.EventRecords[0].Payload.String("state")
	if state != string(common.RunStateActive) || snapshot.EventRecords[0].PayloadRef != "event://payload/event-large-payload" || workorchport.CompactEventRecordPayloadSummary(snapshot.EventRecords[0].Topic, snapshot.EventRecords[0].Payload) != "provider unavailable" {
		t.Fatalf("event record = %+v", snapshot.EventRecords[0])
	}
}

func workspaceSnapshotTraceProjectionStringLimitForTest() int { return 1024 + len("...[truncated]") }

type staticCLIWorkspaceViewReader struct {
	workspaces              []appmodelcore.Workspace
	snapshot                readmodelcore.WorkspaceSnapshotState
	listCalls               int
	snapshotCalls           int
	lastSnapshotWorkspaceID string
}

func (r *staticCLIWorkspaceViewReader) ListWorkspaceView(context.Context) ([]appmodelcore.Workspace, error) {
	r.listCalls++
	return r.workspaces, nil
}
func (r *staticCLIWorkspaceViewReader) ReadWorkspaceViewSnapshot(_ context.Context, workspaceID string) (readmodelcore.WorkspaceSnapshotState, error) {
	r.snapshotCalls++
	r.lastSnapshotWorkspaceID = workspaceID
	return r.snapshot, nil
}

func (r *staticCLIWorkspaceViewReader) ReadWorkspaceActivity(context.Context, string) (projectioncontract.WorkspaceActivityFeed, bool, error) {
	return projectioncontract.WorkspaceActivityFeed{}, false, nil
}
