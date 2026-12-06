package governance

import (
	"context"
	"errors"
	"testing"

	governancebiz "github.com/muidea/workorch/internal/modules/kernel/governance/biz"

	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"

	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type approvalTestResult struct {
	Approval   *governancemodel.Approval
	Approvals  []*governancemodel.Approval
	NextCursor string
	Deleted    int
}

func sendApprovalTestCommand[Command any](ctx context.Context, rawHub magicevent.Hub, topic string, command Command) (approvalTestResult, error) {
	ev := magicevent.NewEventWithContext(topic, "application/workorchd/appservice", governanceevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	result := rawHub.Send(ev)
	if result == nil {
		return approvalTestResult{}, common.ErrInvalidArgument
	}
	if err := result.Error(); err != nil {
		if err.Cause != nil {
			return approvalTestResult{}, err.Cause
		}
		return approvalTestResult{}, err
	}
	data, err := result.Get()
	if err != nil {
		return approvalTestResult{}, err
	}
	switch response := data.(type) {
	case governanceevents.ListApprovalsResult:
		return approvalTestResult{Approvals: response.Approvals, NextCursor: response.NextCursor}, nil
	case governanceevents.ListApprovalsByRunResult:
		return approvalTestResult{Approvals: response.Approvals, NextCursor: response.NextCursor}, nil
	case governanceevents.ListApprovalsByWorkspaceResult:
		return approvalTestResult{Approvals: response.Approvals, NextCursor: response.NextCursor}, nil
	case governanceevents.EnsureApprovedResult:
		return approvalTestResult{Approval: response.Approval}, nil
	case governanceevents.EnsureRejectedResult:
		return approvalTestResult{Approval: response.Approval}, nil
	default:
		return approvalTestResult{}, common.ErrInvalidArgument
	}
}

func subscribeApprovalEvidenceAck(rawHub magicevent.Hub) func() {
	observer := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, rawHub)
	observer.Subscribe(orchestratorevents.TopicOrchestratorCommandRecordApprovalEvidence, func(ev magicevent.Event, result magicevent.Result) {
		command, ok := ev.Data().(orchestratorevents.RecordApprovalEvidenceCommand)
		if !ok {
			result.Set(nil, nil)
			return
		}
		result.Set(orchestratorevents.RecordApprovalEvidenceResult{
			EvidenceRecordID: command.EvidenceRecordID,
			WorkspaceID:      command.WorkspaceID,
			RunID:            command.RunID,
			ApprovalID:       command.ApprovalID,
			ResolutionID:     command.ResolutionID,
			ApprovalState:    command.ApprovalState,
		}, nil)
	})
	resolutionObserver := magicevent.NewSimpleObserver(eventstreamevents.CommandDestination, rawHub)
	resolutionObserver.Subscribe(eventstreamevents.TopicEventStreamCommandRecordApprovalResolution, func(ev magicevent.Event, result magicevent.Result) {
		command, ok := ev.Data().(eventstreamevents.RecordApprovalResolutionCommand)
		if !ok {
			result.Set(nil, nil)
			return
		}
		data := command.Data
		result.Set(eventstreamevents.RecordApprovalResolutionResult{
			NotificationID: data.NotificationID, ResolutionID: data.ResolutionID, ApprovalID: data.ApprovalID,
			WorkspaceID: data.WorkspaceID, RunID: data.RunID,
		}, nil)
	})
	return func() {
		observer.Unsubscribe(orchestratorevents.TopicOrchestratorCommandRecordApprovalEvidence)
		resolutionObserver.Unsubscribe(eventstreamevents.TopicEventStreamCommandRecordApprovalResolution)
	}
}

func TestApprovalCommandListByRunHonorsWorkspaceScope(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	approvals := memory.NewApprovalRepository()
	runID := common.RunID("run-shared-approval")
	for _, item := range []*governancemodel.Approval{
		{
			ID:          "approval-list-a",
			WorkspaceID: "ws-approval-list-a",
			RunID:       runID,
			State:       common.ApprovalStatePending,
			Reason:      "approval list scope test",
		},
		{
			ID:          "approval-list-b",
			WorkspaceID: "ws-approval-list-b",
			RunID:       runID,
			State:       common.ApprovalStatePending,
			Reason:      "approval list scope test",
		},
	} {
		if err := approvals.Create(ctx, item); err != nil {
			t.Fatalf("create approval %s: %v", item.ID, err)
		}
	}

	module := New()
	if err := module.Configure(approvalModuleDeps(approvalTestOwnerRepositories(approvals), rawHub, nil)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Fatalf("Teardown: %v", err)
		}
	})

	views, err := workorchdeps.ResolveDisplayReadViews(rawHub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Governance == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	items, err := views.Governance.ListApprovalsByRun(ctx, "ws-approval-list-a", runID)
	if err != nil {
		t.Fatalf("list by run err = %v, want response", err)
	}
	if len(items) != 1 || items[0].WorkspaceID != "ws-approval-list-a" {
		t.Fatalf("response approvals = %+v, want one scoped approval", items)
	}
}

func TestApprovalMutationCommandsHonorWorkspaceScope(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	approvals := memory.NewApprovalRepository()
	approvalID := common.ApprovalID("approval-scoped-mutation")
	if err := approvals.Create(ctx, &governancemodel.Approval{
		ID:          approvalID,
		WorkspaceID: "ws-approval-mutate-a",
		RunID:       "run-approval-mutate-a",
		State:       common.ApprovalStatePending,
		Reason:      "approval mutation scope test",
	}); err != nil {
		t.Fatalf("create approval: %v", err)
	}

	module := New()
	if err := module.Configure(approvalModuleDeps(approvalTestOwnerRepositories(approvals), rawHub, nil)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Fatalf("Teardown: %v", err)
		}
	})

	_, err := sendApprovalTestCommand(ctx, rawHub, governanceevents.TopicApprovalCommandEnsureApproved, governanceevents.EnsureApprovedCommand{
		ApprovalID:  approvalID,
		WorkspaceID: "ws-approval-mutate-b",
		RunID:       "run-approval-mutate-a",
		Principal: governancemodel.ApprovalResolutionPrincipal{
			Kind: governancemodel.ApprovalResolutionPrincipalHumanOperator, SubjectID: "application/workorchd/appservice",
		},
	})
	if !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("wrong workspace approve err = %v, want not found", err)
	}
	item, err := approvals.Get(ctx, approvalID)
	if err != nil {
		t.Fatalf("get approval: %v", err)
	}
	if item.State != common.ApprovalStatePending {
		t.Fatalf("approval state = %s, want pending", item.State)
	}

}

func TestApprovalMutationCommandWithoutScopeFailsClosed(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	defer subscribeApprovalEvidenceAck(rawHub)()
	approvals := memory.NewApprovalRepository()
	approvalID := common.ApprovalID("approval-unscoped-unique")
	if err := approvals.Create(ctx, &governancemodel.Approval{
		ID:          approvalID,
		WorkspaceID: "ws-approval-unscoped-unique",
		RunID:       "run-approval-unscoped-unique",
		State:       common.ApprovalStatePending,
		Reason:      "approval unscoped unique test",
	}); err != nil {
		t.Fatalf("create approval: %v", err)
	}

	module := New()
	if err := module.Configure(approvalModuleDeps(approvalTestOwnerRepositories(approvals), rawHub, nil)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Fatalf("Teardown: %v", err)
		}
	})

	_, err := sendApprovalTestCommand(ctx, rawHub, governanceevents.TopicApprovalCommandEnsureApproved, governanceevents.EnsureApprovedCommand{
		ApprovalID: approvalID,
		Principal: governancemodel.ApprovalResolutionPrincipal{
			Kind: governancemodel.ApprovalResolutionPrincipalHumanOperator, SubjectID: "application/workorchd/appservice",
		},
	})
	if !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unscoped approve err = %v, want invalid argument", err)
	}
}

func TestApprovalMutationCommandWithoutScopeConflictsOnDuplicatePendingApprovals(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	approvals := memory.NewApprovalRepository()
	approvalID := common.ApprovalID("approval-unscoped-duplicate")
	for _, item := range []*governancemodel.Approval{
		{
			ID:          approvalID,
			WorkspaceID: "ws-approval-unscoped-duplicate-a",
			RunID:       "run-approval-unscoped-duplicate-a",
			State:       common.ApprovalStatePending,
			Reason:      "approval unscoped duplicate test",
		},
		{
			ID:          approvalID,
			WorkspaceID: "ws-approval-unscoped-duplicate-b",
			RunID:       "run-approval-unscoped-duplicate-b",
			State:       common.ApprovalStatePending,
			Reason:      "approval unscoped duplicate test",
		},
	} {
		if err := approvals.Create(ctx, item); err != nil {
			t.Fatalf("create approval %s/%s: %v", item.WorkspaceID, item.ID, err)
		}
	}

	module := New()
	if err := module.Configure(approvalModuleDeps(approvalTestOwnerRepositories(approvals), rawHub, nil)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Fatalf("Teardown: %v", err)
		}
	})

	_, err := sendApprovalTestCommand(ctx, rawHub, governanceevents.TopicApprovalCommandEnsureApproved, governanceevents.EnsureApprovedCommand{
		ApprovalID: approvalID,
		Principal: governancemodel.ApprovalResolutionPrincipal{
			Kind: governancemodel.ApprovalResolutionPrincipalHumanOperator, SubjectID: "application/workorchd/appservice",
		},
	})
	if !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unscoped duplicate approve err = %v, want invalid argument", err)
	}
	items, err := approvals.List(ctx)
	if err != nil {
		t.Fatalf("list approvals: %v", err)
	}
	for _, item := range items {
		if item.ID == approvalID && item.State != common.ApprovalStatePending {
			t.Fatalf("approval %s state = %s, want pending after duplicate conflict", item.WorkspaceID, item.State)
		}
	}
}

func TestApprovalListCommandsAreTypedBoundedAndCursorValidated(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(ctx) })
	approvals := memory.NewApprovalRepository()
	for _, item := range []*governancemodel.Approval{
		{ID: "approval-page-c", WorkspaceID: "ws-page-b", RunID: "run-page-a", State: common.ApprovalStatePending, Reason: "page test"},
		{ID: "approval-page-a", WorkspaceID: "ws-page-a", RunID: "run-page-a", State: common.ApprovalStatePending, Reason: "page test"},
		{ID: "approval-page-b", WorkspaceID: "ws-page-a", RunID: "run-page-b", State: common.ApprovalStatePending, Reason: "page test"},
	} {
		if err := approvals.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	module := New()
	if err := module.Configure(approvalModuleDeps(approvalTestOwnerRepositories(approvals), rawHub, nil)); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })

	views, err := workorchdeps.ResolveDisplayReadViews(rawHub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Governance == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	all, err := views.Governance.ListApprovals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("approvals = %+v, want three sorted approvals", all)
	}
	all[0].Reason = "mutated"
	again, err := views.Governance.ListApprovals(ctx)
	if err != nil || again[0].Reason == "mutated" {
		t.Fatalf("approval read view returned shared slice/object: again=%+v err=%v", again, err)
	}
}

func TestApprovalPublishesRuntimeGovernanceCapabilityOnlyToOrchestrator(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	t.Cleanup(func() { rawHub.Terminate(ctx) })
	module := New()
	if err := module.Configure(approvalModuleDeps(approvalTestOwnerRepositories(memory.NewApprovalRepository()), rawHub, nil)); err != nil {
		t.Fatal(err)
	}
	if err := module.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })
	command := governanceevents.AcquireRuntimeCapabilitiesCommand(runtimecontract.RuntimeCapabilityAcquisitionRequest{
		WorkspaceID: "ws-approval-capability", RunID: "run-approval-capability",
		AuthoritySnapshotID: "authority-approval-capability", PrerequisiteID: "prerequisite-approval-capability",
		OwnerModuleID: runtimecontract.RuntimeModuleGovernance, CapabilityClass: runtimecontract.RuntimeCapabilityClassGovernance,
		RequiredKinds: []string{runtimecontract.RuntimeBlockKindApprovalRequest},
	})
	send := func(source string) (governanceevents.AcquireRuntimeCapabilitiesResult, error) {
		event := magicevent.NewEventWithContext(governanceevents.TopicAcquireRuntimeCapabilities, source, governanceevents.CommandDestination, magicevent.NewHeader(), ctx, command)
		result := rawHub.Send(event)
		if result == nil {
			return governanceevents.AcquireRuntimeCapabilitiesResult{}, common.ErrInvalidArgument
		}
		if resultErr := result.Error(); resultErr != nil {
			if resultErr.Cause != nil {
				return governanceevents.AcquireRuntimeCapabilitiesResult{}, resultErr.Cause
			}
			return governanceevents.AcquireRuntimeCapabilitiesResult{}, resultErr
		}
		data, resultErr := result.Get()
		if resultErr != nil {
			return governanceevents.AcquireRuntimeCapabilitiesResult{}, resultErr
		}
		response, ok := data.(governanceevents.AcquireRuntimeCapabilitiesResult)
		if !ok {
			return governanceevents.AcquireRuntimeCapabilitiesResult{}, common.ErrInvalidArgument
		}
		return response, nil
	}
	if _, err := send("untrusted/module"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("untrusted capability request err = %v, want invalid argument", err)
	}
	response, err := send(runtimecontract.RuntimeModuleOrchestrator)
	if err != nil {
		t.Fatal(err)
	}
	request := runtimecontract.RuntimeCapabilityAcquisitionRequest(command)
	if err := response.Acquisition.ValidateForRequest(request); err != nil {
		t.Fatalf("approval capability acquisition: %v", err)
	}
}

func approvalModuleDeps(owner repository.ApprovalOwnerRepositories, hub magicevent.Hub, bg magictask.BackgroundRoutine) governancebiz.Dependencies {
	dec := memory.NewDecisionOwnerRepositorySet()
	return governancebiz.Dependencies{
		DecisionOwner:        dec.OwnerRepositories(),
		ApprovalOwner:        owner,
		AutoGovernanceTraces: memory.NewAutoGovernanceTraceRepository(),
		EventHub:             hub,
		LoadConfig: func() (workorchconfig.Config, error) {
			cfg := workorchconfig.Config{}
			disabled := false
			cfg.Governance.AutoTicket.Enabled = &disabled
			cfg.Governance.AutoApproval.Enabled = &disabled
			return cfg, nil
		},
		BackgroundRoutine: bg,
	}
}
