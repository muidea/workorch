package governance

import (
	"context"
	"errors"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	memoryevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	runcommon "github.com/muidea/workorch/internal/modules/blocks/run/pkg/common"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func governanceTestResult(data any, err *cd.Error) magicevent.Result {
	result := magicevent.NewResult("test", "owner", governancecommon.ModuleID)
	result.Set(data, err)
	return result
}

func TestGovernanceNotificationIngressRequiresExactOwnerSource(t *testing.T) {
	ctx := context.Background()
	ticket := governanceevents.TicketChangedData{TicketID: "ticket-source", WorkspaceID: "workspace-source"}
	run := runevents.RunStateChangedData{RunID: "run-source", WorkspaceID: "workspace-source"}
	for _, test := range []struct {
		name   string
		event  magicevent.Event
		accept func(magicevent.Event) bool
		want   bool
	}{
		{name: "decision owner", event: magicevent.NewEventWithContext(governanceevents.TopicTicketCreated, governancecommon.ModuleID, governancecommon.ModuleID, magicevent.NewHeader(), ctx, ticket), accept: func(event magicevent.Event) bool { _, ok := governanceTicketCreatedData(event); return ok }, want: true},
		{name: "decision forged", event: magicevent.NewEventWithContext(governanceevents.TopicTicketCreated, runcommon.ModuleID, governancecommon.ModuleID, magicevent.NewHeader(), ctx, ticket), accept: func(event magicevent.Event) bool { _, ok := governanceTicketCreatedData(event); return ok }},
		{name: "decision wrong payload", event: magicevent.NewEventWithContext(governanceevents.TopicTicketCreated, governancecommon.ModuleID, governancecommon.ModuleID, magicevent.NewHeader(), ctx, run), accept: func(event magicevent.Event) bool { _, ok := governanceTicketCreatedData(event); return ok }},
		{name: "run owner", event: magicevent.NewEventWithContext(runevents.TopicRunStateChanged, runcommon.ModuleID, governancecommon.ModuleID, magicevent.NewHeader(), ctx, run), accept: func(event magicevent.Event) bool { _, ok := governanceRunStateChangedData(event); return ok }, want: true},
		{name: "run forged", event: magicevent.NewEventWithContext(runevents.TopicRunStateChanged, governancecommon.ModuleID, governancecommon.ModuleID, magicevent.NewHeader(), ctx, run), accept: func(event magicevent.Event) bool { _, ok := governanceRunStateChangedData(event); return ok }},
		{name: "run wrong payload", event: magicevent.NewEventWithContext(runevents.TopicRunStateChanged, runcommon.ModuleID, governancecommon.ModuleID, magicevent.NewHeader(), ctx, ticket), accept: func(event magicevent.Event) bool { _, ok := governanceRunStateChangedData(event); return ok }},
		{name: "nil decision", accept: func(event magicevent.Event) bool { _, ok := governanceTicketCreatedData(event); return ok }},
		{name: "nil run", accept: func(event magicevent.Event) bool { _, ok := governanceRunStateChangedData(event); return ok }},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.accept(test.event); got != test.want {
				t.Fatalf("accepted = %v, want %v", got, test.want)
			}
		})
	}
}

func TestGovernanceOwnerResponseFamiliesFailClosed(t *testing.T) {
	ownerFailure := errors.New("owner unavailable")
	families := []struct {
		name string
		read func(magicevent.Result) error
	}{
		{name: "run", read: func(result magicevent.Result) error {
			_, err := runResponse[runevents.GetRunResult](result, runevents.TopicRunCommandGet)
			return err
		}},
		{name: "workspace", read: func(result magicevent.Result) error {
			_, err := workspaceResponse[workspaceevents.GoalResult](result, workspaceevents.TopicWorkspaceCommandGetGoal)
			return err
		}},
		{name: "memory", read: func(result magicevent.Result) error {
			_, err := memoryResponse[memoryevents.ListMemoryByWorkspaceResult](result, memoryevents.TopicMemoryCommandListByWorkspace)
			return err
		}},
	}
	failures := []struct {
		name   string
		result func() magicevent.Result
		check  func(error) bool
	}{
		{name: "nil result", result: func() magicevent.Result { return nil }, check: func(err error) bool { return errors.Is(err, common.ErrInvalidArgument) }},
		{name: "missing subscriber", result: func() magicevent.Result {
			return magicevent.NewResult("test", "governance", "missing-owner")
		}, check: func(err error) bool { return err != nil }},
		{name: "wrong result type", result: func() magicevent.Result { return governanceTestResult("wrong", nil) }, check: func(err error) bool { return errors.Is(err, common.ErrInvalidArgument) }},
		{name: "timeout", result: func() magicevent.Result {
			return governanceTestResult(nil, cd.NewError(cd.Timeout, "injected timeout"))
		}, check: func(err error) bool {
			var eventErr *cd.Error
			return errors.As(err, &eventErr) && eventErr.Code == cd.Timeout
		}},
		{name: "owner error", result: func() magicevent.Result {
			return governanceTestResult(nil, &cd.Error{Code: cd.Unexpected, Message: "injected owner error", Cause: ownerFailure})
		}, check: func(err error) bool { return errors.Is(err, ownerFailure) }},
	}
	for _, family := range families {
		for _, failure := range failures {
			t.Run(family.name+"/"+failure.name, func(t *testing.T) {
				err := family.read(failure.result())
				if !failure.check(err) {
					t.Fatalf("error = %v, want fail-closed %s response", err, failure.name)
				}
			})
		}
	}
}

type mismatchedLocalTicketRepo struct {
	repository.DecisionTicketRepository
	item *governancemodel.Ticket
}

func (r mismatchedLocalTicketRepo) Get(context.Context, common.TicketID) (*governancemodel.Ticket, error) {
	return r.item, nil
}

type mismatchedLocalApprovalRepo struct {
	repository.ApprovalRepository
	item *governancemodel.Approval
}

func (r mismatchedLocalApprovalRepo) GetScoped(context.Context, common.WorkspaceID, common.RunID, common.ApprovalID) (*governancemodel.Approval, error) {
	return r.item, nil
}

func TestGovernanceOwnerAdaptersRejectMismatchedIdentity(t *testing.T) {
	workspaceID := common.WorkspaceID("ws-governance-owner-contract")
	runID := common.RunID("run-governance-owner-contract")
	ctx := common.ContextWithRuntimeWorkspaceID(context.Background(), workspaceID)
	cases := []struct {
		name string
		call func() error
	}{
		{name: "ticket", call: func() error {
			owner := &Biz{tickets: mismatchedLocalTicketRepo{item: &governancemodel.Ticket{ID: "other", WorkspaceID: workspaceID}}}
			_, err := (localTicketReader{owner: owner}).Get(ctx, "ticket")
			return err
		}},
		{name: "approval", call: func() error {
			owner := &Biz{approvals: mismatchedLocalApprovalRepo{item: &governancemodel.Approval{ID: "approval", WorkspaceID: workspaceID, RunID: "other"}}}
			_, err := (localApprovalReader{owner: owner}).GetScoped(ctx, workspaceID, runID, "approval")
			return err
		}},
		{name: "run get", call: func() error {
			_, err := (eventRunReader{send: func(magicevent.Event) magicevent.Result {
				return governanceTestResult(runevents.GetRunResult{Run: &runmodel.Run{ID: runID, WorkspaceID: "other"}}, nil)
			}}).Get(ctx, runID)
			return err
		}},
		{name: "run scoped get", call: func() error {
			_, err := (eventRunReader{send: func(magicevent.Event) magicevent.Result {
				return governanceTestResult(runevents.GetRunResult{Run: &runmodel.Run{ID: "other", WorkspaceID: workspaceID}}, nil)
			}}).GetByWorkspaceID(ctx, workspaceID, runID)
			return err
		}},
		{name: "run inventory", call: func() error {
			_, err := (eventRunReader{send: func(magicevent.Event) magicevent.Result {
				return governanceTestResult(runevents.ListRunsResult{Runs: []*runmodel.Run{nil}}, nil)
			}}).List(ctx)
			return err
		}},
		{name: "goal", call: func() error {
			_, err := (eventWorkspaceReader{send: func(magicevent.Event) magicevent.Result {
				return governanceTestResult(workspaceevents.GoalResult{Goal: &workspacemodel.Goal{ID: "other", WorkspaceID: workspaceID}}, nil)
			}}).GetGoal(ctx, "goal")
			return err
		}},
		{name: "dod", call: func() error {
			_, err := (eventWorkspaceReader{send: func(magicevent.Event) magicevent.Result {
				return governanceTestResult(workspaceevents.DoDResult{DoD: &workspacemodel.DoD{ID: "dod", WorkspaceID: "other"}}, nil)
			}}).GetDoD(ctx, "dod")
			return err
		}},
		{name: "memory", call: func() error {
			_, err := (eventMemoryReader{send: func(magicevent.Event) magicevent.Result {
				return governanceTestResult(memoryevents.ListMemoryByWorkspaceResult{Items: []*memorymodel.MemoryItem{{ID: "memory", WorkspaceID: "other"}}}, nil)
			}}).ListByWorkspaceID(ctx, workspaceID)
			return err
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); !errors.Is(err, common.ErrConflict) {
				t.Fatalf("error = %v, want owner identity conflict", err)
			}
		})
	}
}

func TestGovernanceLocalResolversAcceptMatchingOwnerResults(t *testing.T) {
	workspaceID := common.WorkspaceID("ws-governance-resolver-contract")
	runID := common.RunID("run-governance-resolver-contract")
	ctx, err := common.BindRuntimeWorkspaceContext(context.Background(), workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	decRepos := memory.NewDecisionOwnerRepositorySet()
	appRepos := memory.NewApprovalOwnerRepositorySet()
	hub := magicevent.NewHub(16)
	defer hub.Terminate(context.Background())

	orchObserver := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, hub)
	if err := orchObserver.Subscribe(orchestratorevents.TopicOrchestratorCommandRecordDecisionEvidence, func(ev magicevent.Event, res magicevent.Result) {
		cmd := ev.Data().(orchestratorevents.RecordDecisionEvidenceCommand)
		res.Set(orchestratorevents.RecordDecisionEvidenceResult{EvidenceRecordID: cmd.EvidenceRecordID}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	defer orchObserver.Unsubscribe(orchestratorevents.TopicOrchestratorCommandRecordDecisionEvidence)
	if err := orchObserver.Subscribe(orchestratorevents.TopicOrchestratorCommandRecordApprovalEvidence, func(ev magicevent.Event, res magicevent.Result) {
		cmd := ev.Data().(orchestratorevents.RecordApprovalEvidenceCommand)
		res.Set(orchestratorevents.RecordApprovalEvidenceResult{
			EvidenceRecordID: cmd.EvidenceRecordID,
			WorkspaceID:      cmd.WorkspaceID,
			RunID:            cmd.RunID,
			ApprovalID:       cmd.ApprovalID,
			ResolutionID:     cmd.ResolutionID,
			ApprovalState:    cmd.ApprovalState,
		}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	defer orchObserver.Unsubscribe(orchestratorevents.TopicOrchestratorCommandRecordApprovalEvidence)
	esObserver := magicevent.NewSimpleObserver(eventstreamevents.CommandDestination, hub)
	if err := esObserver.Subscribe(eventstreamevents.TopicEventStreamCommandRecordApprovalResolution, func(ev magicevent.Event, res magicevent.Result) {
		cmd := ev.Data().(eventstreamevents.RecordApprovalResolutionCommand)
		res.Set(eventstreamevents.RecordApprovalResolutionResult{
			NotificationID: cmd.Data.NotificationID,
			ResolutionID:   cmd.Data.ResolutionID,
			ApprovalID:     cmd.Data.ApprovalID,
			WorkspaceID:    cmd.Data.WorkspaceID,
			RunID:          cmd.Data.RunID,
		}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	defer esObserver.Unsubscribe(eventstreamevents.TopicEventStreamCommandRecordApprovalResolution)

	owner, err := New(Dependencies{
		DecisionOwner:        decRepos.OwnerRepositories(),
		ApprovalOwner:        appRepos.OwnerRepositories(),
		AutoGovernanceTraces: memory.NewAutoGovernanceTraceRepository(),
		EventHub:             hub,
		LoadConfig:           disabledGovernanceTestConfig(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := decRepos.Tickets.Create(ctx, &governancemodel.Ticket{
		ID: "ticket", WorkspaceID: workspaceID, RunID: runID, StepID: "step-1",
		Reason: "need info", DecisionKind: "provide_missing_info", State: common.DecisionTicketStateOpen,
	}); err != nil {
		t.Fatal(err)
	}
	if err := appRepos.Approvals.Create(ctx, &governancemodel.Approval{
		ID: "approval", WorkspaceID: workspaceID, RunID: runID, StepID: "step-1",
		Reason: "need approval", Action: "read", State: common.ApprovalStatePending,
	}); err != nil {
		t.Fatal(err)
	}

	payload := workorcheventpayload.New(
		workorcheventpayload.StringField(resolutionPayloadWorkspaceID, string(workspaceID)),
		workorcheventpayload.StringField(resolutionPayloadRunID, string(runID)),
		workorcheventpayload.StringField("answer", "ok"),
	)
	if err := owner.localResolveDecision(ctx, "ticket", "provide_missing_info", payload); err != nil {
		t.Fatalf("local resolve decision: %v", err)
	}
	if err := owner.localResolveApproval(ctx, "approval", runID); err != nil {
		t.Fatalf("local resolve approval: %v", err)
	}
}
