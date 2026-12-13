package governance

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	cd "github.com/muidea/magicCommon/def"
	governancebiz "github.com/muidea/workorch/internal/modules/kernel/governance/biz"

	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"

	runcommon "github.com/muidea/workorch/internal/modules/blocks/run/pkg/common"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchrepo"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestDecisionRuntimeClarificationReplayStaleAndResolutionSurviveFileOwnerReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	open := decisionRuntimeClarificationFileCommand()
	bound := common.ContextWithRuntimeWorkspaceID(ctx, open.WorkspaceID)

	firstRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	firstHub := magicevent.NewHub(16)
	first := New()
	if err := first.Configure(decisionModuleDeps(firstRepositories.DecisionOwner, firstHub, nil)); err != nil {
		t.Fatalf("configure first owner: %v", err)
	}
	if err := first.Start(); err != nil {
		t.Fatalf("start first owner: %v", err)
	}
	created, err := sendDecisionTestCommandFrom[governanceevents.OpenRuntimeDefinitionClarificationRequestResult](
		bound, firstHub, governanceevents.TopicOpenRuntimeDefinitionClarification,
		runtimecontract.RuntimeModuleOrchestrator, open,
	)
	if err != nil || created.Disposition != governanceevents.DefinitionClarificationCreated || created.ClarificationRequestBindingHash != open.BindingHash() {
		t.Fatalf("create Runtime clarification = %+v err=%v", created, err)
	}
	if err := first.Stop(ctx); err != nil {
		t.Fatalf("stop first owner: %v", err)
	}
	firstHub.Terminate(ctx)

	secondRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	secondHub := magicevent.NewHub(16)
	second := New()
	if err := second.Configure(decisionModuleDeps(secondRepositories.DecisionOwner, secondHub, nil)); err != nil {
		t.Fatalf("configure second owner: %v", err)
	}
	if err := second.Start(); err != nil {
		t.Fatalf("start second owner: %v", err)
	}
	stopSecondEvidence := subscribeDecisionEvidenceAck(secondHub)
	duplicateOpen, err := sendDecisionTestCommandFrom[governanceevents.OpenRuntimeDefinitionClarificationRequestResult](
		bound, secondHub, governanceevents.TopicOpenRuntimeDefinitionClarification,
		runtimecontract.RuntimeModuleOrchestrator, open,
	)
	if err != nil || duplicateOpen.Disposition != governanceevents.DefinitionClarificationDuplicate || duplicateOpen.ClarificationRequestBindingHash != created.ClarificationRequestBindingHash {
		t.Fatalf("reopened Runtime clarification replay = %+v err=%v", duplicateOpen, err)
	}

	resolve := governanceevents.ResolveRuntimeDefinitionClarificationByReplacementCommand{
		TicketID: open.TicketID, WorkspaceID: open.WorkspaceID, PredecessorRunID: open.RunID,
		ReplacementIntentID: "replacement-intent-file", PredecessorDefinitionRevision: open.DefinitionRevision,
		PredecessorStartupInputHash: open.StartupInputHash, SuccessorDefinitionRevision: "definition-file-successor",
		SuccessorStartupInputHash: "startup-file-successor", ReplacementIntentHash: "replacement-intent-file-hash",
	}
	stale := resolve
	stale.PredecessorDefinitionRevision = "definition-file-stale"
	staleResult, err := sendDecisionTestCommandFrom[governanceevents.ResolveRuntimeDefinitionClarificationByReplacementResult](
		bound, secondHub, governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement, runcommon.ModuleID, stale,
	)
	if err != nil || staleResult.ValidateFor(stale) != nil || staleResult.Disposition != governanceevents.DefinitionClarificationStale || staleResult.ConflictKind != governanceevents.RuntimeDefinitionClarificationScopeMismatch {
		t.Fatalf("stale Runtime clarification result = %+v err=%v", staleResult, err)
	}
	resolved, err := sendDecisionTestCommandFrom[governanceevents.ResolveRuntimeDefinitionClarificationByReplacementResult](
		bound, secondHub, governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement, runcommon.ModuleID, resolve,
	)
	if err != nil || resolved.ValidateFor(resolve) != nil || resolved.Disposition != governanceevents.DefinitionClarificationResolved {
		t.Fatalf("resolve Runtime clarification = %+v err=%v", resolved, err)
	}
	if err := second.Stop(ctx); err != nil {
		t.Fatalf("stop second owner: %v", err)
	}
	stopSecondEvidence()
	secondHub.Terminate(ctx)

	thirdRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	thirdHub := magicevent.NewHub(16)
	third := New()
	if err := third.Configure(decisionModuleDeps(thirdRepositories.DecisionOwner, thirdHub, nil)); err != nil {
		t.Fatalf("configure third owner: %v", err)
	}
	if err := third.Start(); err != nil {
		t.Fatalf("start third owner: %v", err)
	}
	stopThirdEvidence := subscribeDecisionEvidenceAck(thirdHub)
	t.Cleanup(func() {
		stopThirdEvidence()
		_ = third.Stop(context.Background())
		thirdHub.Terminate(context.Background())
	})
	duplicateResolve, err := sendDecisionTestCommandFrom[governanceevents.ResolveRuntimeDefinitionClarificationByReplacementResult](
		bound, thirdHub, governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement, runcommon.ModuleID, resolve,
	)
	if err != nil || duplicateResolve.ValidateFor(resolve) != nil || duplicateResolve.Disposition != governanceevents.DefinitionClarificationDuplicate || duplicateResolve.ResolutionID != resolved.ResolutionID {
		t.Fatalf("reopened Runtime resolution replay = %+v err=%v", duplicateResolve, err)
	}
	drift := resolve
	drift.ReplacementIntentID = "replacement-intent-file-drift"
	drift.ReplacementIntentHash = "replacement-intent-file-drift-hash"
	driftResult, err := sendDecisionTestCommandFrom[governanceevents.ResolveRuntimeDefinitionClarificationByReplacementResult](
		bound, thirdHub, governanceevents.TopicResolveRuntimeDefinitionClarificationByReplacement, runcommon.ModuleID, drift,
	)
	if err != nil || driftResult.ValidateFor(drift) != nil || driftResult.Disposition != governanceevents.DefinitionClarificationStale || driftResult.ConflictKind != governanceevents.RuntimeDefinitionClarificationTicketAlreadyBound || driftResult.CurrentReplacementIntentID != resolve.ReplacementIntentID {
		t.Fatalf("reopened Runtime resolution drift = %+v err=%v", driftResult, err)
	}
	stored, err := thirdRepositories.Tickets.Get(bound, open.TicketID)
	if err != nil || stored.DefinitionClarification == nil || stored.DefinitionClarification.ReplacementIntentID != resolve.ReplacementIntentID {
		t.Fatalf("reopened Runtime clarification changed by drift = %+v err=%v", stored, err)
	}
}

func TestDecisionReopenedFileOwnerRecoversOnRepeatedBackgroundTick(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	open := governanceevents.OpenRuntimeGovernanceRequestCommand{
		TicketID: "ticket-file-background", WorkspaceID: "ws-file-background", RunID: "run-file-background",
		DispatchID:  "dispatch-file-background",
		Transaction: runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "authority-file-background"},
		Dependency: runtimecontract.ExternalDependency{
			Kind: "operator_input", SubjectRef: "provider-file-background", Reason: "confirm file recovery",
		},
		ContinueResolutionType: governancecommon.ResolutionTypeProvideMissingInfo,
		FailResolutionType:     governancecommon.ResolutionTypeRejectCurrentPath,
	}
	bound := common.ContextWithRuntimeWorkspaceID(ctx, open.WorkspaceID)

	firstRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	firstHub := magicevent.NewHub(32)
	first := New()
	if err := first.Configure(decisionModuleDeps(firstRepositories.DecisionOwner, firstHub, nil)); err != nil {
		t.Fatalf("configure first owner: %v", err)
	}
	if err := first.Start(); err != nil {
		t.Fatalf("start first owner: %v", err)
	}
	invalidCommit := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, firstHub)
	invalidCommit.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket, func(_ magicevent.Event, result magicevent.Result) {
		result.Set(struct{}{}, nil)
	})
	if _, err := sendDecisionTestCommandFrom[governanceevents.OpenRuntimeGovernanceRequestResult](
		bound, firstHub, governanceevents.TopicOpenRuntimeGovernanceRequest, runtimecontract.RuntimeModuleOrchestrator, open,
	); err != nil {
		t.Fatalf("open Runtime governance request: %v", err)
	}
	resolution := runtimeGovernanceResolutionCommand(open.TicketID, open.WorkspaceID, open.RunID)
	resolution.StepID = common.StepID("runtime/" + open.DispatchID)
	if _, err := sendDecisionTestCommand[governanceevents.EnsureResolvedResult](bound, firstHub, governanceevents.TopicDecisionCommandEnsureResolved, resolution); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("seed pending proposal err = %v, want invalid commit result", err)
	}
	pending, err := firstRepositories.Tickets.Get(bound, open.TicketID)
	if err != nil || pending.RuntimeGovernanceProposal == nil || pending.RuntimeGovernanceProposal.State != governancemodel.RuntimeGovernanceResolutionProposalPending {
		t.Fatalf("pending file proposal = %+v err=%v", pending, err)
	}
	invalidCommit.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket)
	if err := first.Stop(ctx); err != nil {
		t.Fatalf("stop first owner: %v", err)
	}
	firstHub.Terminate(ctx)

	secondRepositories := workorchrepo.NewWorkspaceScopedFileRepositorySet(root)
	secondHub := magicevent.NewHub(32)
	background := magictask.NewBackgroundRoutine(8)
	second := New()
	if err := second.Configure(decisionModuleDeps(secondRepositories.DecisionOwner, secondHub, background)); err != nil {
		t.Fatalf("configure reopened owner: %v", err)
	}
	var commitValid atomic.Bool
	var commitCount atomic.Int64
	commit := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, secondHub)
	commit.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket, func(event magicevent.Event, result magicevent.Result) {
		commitCount.Add(1)
		command, ok := event.Data().(orchestratorevents.CommitRuntimeGovernanceTicketResolutionCommand)
		if !ok || !commitValid.Load() {
			result.Set(struct{}{}, nil)
			return
		}
		result.Set(orchestratorevents.CommitRuntimeGovernanceResolutionResult{
			WorkspaceID: command.WorkspaceID, RunID: command.RunID, ResolutionID: command.ResolutionID,
			Disposition:   orchestratorevents.RuntimeGovernanceResolutionDispositionCommitted,
			StateRevision: 2, EvidenceRevision: "evidence-file-background",
			AuthoritySnapshotID: open.Transaction.AuthoritySnapshotID, State: runtimecontract.ConvergenceStateNeedStateChange,
		}, nil)
	})
	stopEvidence := subscribeDecisionEvidenceAck(secondHub)
	if err := second.Start(); err != nil {
		t.Fatalf("start reopened owner: %v", err)
	}
	t.Cleanup(func() {
		_ = second.Stop(context.Background())
		stopEvidence()
		commit.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket)
		background.Shutdown(context.Background())
		secondHub.Terminate(context.Background())
	})

	waitUntil := func(name string, condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if condition() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", name)
	}
	waitUntil("initial failed background reconciliation", func() bool { return commitCount.Load() >= 1 })
	commitValid.Store(true)
	waitUntil("repeated-tick file reconciliation", func() bool {
		item, loadErr := secondRepositories.Tickets.Get(bound, open.TicketID)
		return loadErr == nil && item.State == common.DecisionTicketStateResolved && item.RuntimeGovernanceProposal != nil &&
			item.RuntimeGovernanceProposal.State == governancemodel.RuntimeGovernanceResolutionProposalCommitted &&
			item.RuntimeGovernanceProposal.EvidenceRecordedAt != "" && item.RuntimeGovernanceProposal.ResolutionNotificationPublishedAt != ""
	})
	if commitCount.Load() < 2 {
		t.Fatalf("background commit attempts = %d, want initial failure plus repeated tick", commitCount.Load())
	}
}

func decisionRuntimeClarificationFileCommand() governanceevents.OpenRuntimeDefinitionClarificationRequestCommand {
	command := governanceevents.OpenRuntimeDefinitionClarificationRequestCommand{
		SchemaVersion: governanceevents.DefinitionClarificationSchemaVersionCurrent,
		WorkspaceID:   "workspace-runtime-file", RunID: "run-runtime-file",
		DefinitionRevision: "definition-runtime-file", StartupInputHash: "startup-runtime-file",
		AuthoritySnapshotID: "authority-runtime-file", ClarificationDispatchID: "dispatch-runtime-file",
		FocusRef: "focus-runtime-file", LogicalRequestID: "request-runtime-file",
		SemanticDocumentHash: "document-runtime-file", GapKind: governanceevents.RuntimeDefinitionGapSemanticAmbiguity,
		OffendingItemRefs: []string{"dod:item-runtime-file"}, CanonicalGapSignatureVersion: "v1",
		CanonicalGapSignature: "semantic-ambiguity:file", RequiredActionKind: governanceevents.DefinitionClarificationActionReviseAndRestart,
	}
	command.CanonicalGapSignatureHash = governanceevents.CanonicalDefinitionClarificationSignatureHash(
		"runtime-signature", command.CanonicalGapSignatureVersion, command.CanonicalGapSignature,
	)
	command.TicketID = governanceevents.StableRuntimeDefinitionClarificationTicketID(command)
	return command.Normalized()
}

func mustDecisionEventPayload(t *testing.T, input map[string]any) []workorcheventpayload.Field {
	t.Helper()
	payload, err := workorcheventpayload.FromMap(input)
	if err != nil {
		t.Fatalf("DecisionFieldsFromMap: %v", err)
	}
	return payload.Fields
}

func mustDecisionModelPayload(t *testing.T, input map[string]any) workorcheventpayload.Payload {
	t.Helper()
	payload, err := workorcheventpayload.FromMap(input)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func sendDecisionTestCommand[Response any, Command any](ctx context.Context, rawHub magicevent.Hub, topic string, command Command) (Response, error) {
	source := "decision/module_test"
	if topic == governanceevents.TopicDecisionCommandEnsureResolved {
		source = "application/workorchd/appservice"
	}
	return sendDecisionTestCommandFrom[Response](ctx, rawHub, topic, source, command)
}

func sendDecisionTestCommandFrom[Response any, Command any](ctx context.Context, rawHub magicevent.Hub, topic string, source string, command Command) (Response, error) {
	var zero Response
	ev := magicevent.NewEventWithContext(topic, source, governanceevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	result := rawHub.Send(ev)
	if result == nil {
		return zero, common.ErrInvalidArgument
	}
	if err := result.Error(); err != nil {
		if err.Cause != nil {
			return zero, err.Cause
		}
		return zero, err
	}
	data, err := result.Get()
	if err != nil {
		return zero, err
	}
	response, ok := data.(Response)
	if !ok {
		return zero, common.ErrInvalidArgument
	}
	return response, nil
}

func runtimeGovernanceResolutionCommand(ticketID common.TicketID, workspaceID common.WorkspaceID, runID common.RunID) governanceevents.EnsureResolvedCommand {
	return governanceevents.EnsureResolvedCommand{
		ResolutionID: "resolution-" + common.ResolutionID(ticketID),
		TicketID:     ticketID, WorkspaceID: workspaceID, RunID: runID, StepID: "runtime/dispatch-1",
		DecisionKind: "runtime_governance", Type: governancecommon.ResolutionTypeProvideMissingInfo,
		Payload: []workorcheventpayload.Field{{Name: "summary", Value: workorcheventpayload.Value{Kind: workorcheventpayload.ValueString, String: "provider is ready"}}},
	}
}

func subscribeRuntimeGovernanceCommit(rawHub magicevent.Hub) func() {
	observer := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, rawHub)
	observer.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket, func(event magicevent.Event, result magicevent.Result) {
		command, ok := event.Data().(orchestratorevents.CommitRuntimeGovernanceTicketResolutionCommand)
		if !ok {
			result.Set(nil, cd.NewError(cd.IllegalParam, "wrong Runtime governance commit command"))
			return
		}
		result.Set(orchestratorevents.CommitRuntimeGovernanceResolutionResult{
			WorkspaceID: command.WorkspaceID, RunID: command.RunID, ResolutionID: command.ResolutionID,
			Disposition:   orchestratorevents.RuntimeGovernanceResolutionDispositionCommitted,
			StateRevision: 1, AuthoritySnapshotID: "authority-runtime-governance-test", State: runtimecontract.ConvergenceStateNeedStateChange,
		}, nil)
	})
	return func() { observer.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket) }
}

func subscribeDecisionEvidenceAck(rawHub magicevent.Hub) func() {
	observer := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, rawHub)
	observer.Subscribe(orchestratorevents.TopicOrchestratorCommandRecordDecisionEvidence, func(ev magicevent.Event, result magicevent.Result) {
		command, ok := ev.Data().(orchestratorevents.RecordDecisionEvidenceCommand)
		if !ok {
			result.Set(nil, nil)
			return
		}
		result.Set(orchestratorevents.RecordDecisionEvidenceResult{EvidenceRecordID: command.EvidenceRecordID}, nil)
	})
	return func() { observer.Unsubscribe(orchestratorevents.TopicOrchestratorCommandRecordDecisionEvidence) }
}

func TestDecisionTicketCommandGetHonorsScope(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	ticketID := common.TicketID("ticket-scoped-get")
	if err := tickets.Create(ctx, &governancemodel.Ticket{
		ID:          ticketID,
		WorkspaceID: "ws-ticket-owner-a",
		RunID:       "run-ticket-owner-a",
		StepID:      "step-ticket-owner-a",
		State:       common.DecisionTicketStateOpen,
		Reason:      "decision scope test",
	}); err != nil {
		t.Fatalf("create ticket: %v", err)
	}

	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, magictask.NewBackgroundRoutine(8))); err != nil {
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

	_, err := sendDecisionTestCommand[governanceevents.GetTicketResult](ctx, rawHub, governanceevents.TopicDecisionCommandGetTicket, governanceevents.GetTicketCommand{
		WorkspaceID: "ws-ticket-owner-b",
		RunID:       "run-ticket-owner-a",
		StepID:      "step-ticket-owner-a",
		TicketID:    ticketID,
	})
	if !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("wrong workspace get err = %v, want not found", err)
	}

	response, err := sendDecisionTestCommand[governanceevents.GetTicketResult](ctx, rawHub, governanceevents.TopicDecisionCommandGetTicket, governanceevents.GetTicketCommand{
		WorkspaceID: "ws-ticket-owner-a",
		RunID:       "run-ticket-owner-a",
		StepID:      "step-ticket-owner-a",
		TicketID:    ticketID,
	})
	if err != nil {
		t.Fatalf("scoped get err = %v, want response", err)
	}
	if response.Ticket == nil || response.Ticket.WorkspaceID != "ws-ticket-owner-a" || response.Ticket.ID != ticketID {
		t.Fatalf("response ticket = %+v, want scoped ticket", response.Ticket)
	}
}

func TestDecisionTicketCommandListByRunHonorsWorkspaceScope(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	runID := common.RunID("run-shared-ticket")
	for _, item := range []*governancemodel.Ticket{
		{
			ID:          "ticket-list-a",
			WorkspaceID: "ws-ticket-list-a",
			RunID:       runID,
			State:       common.DecisionTicketStateOpen,
			Reason:      "decision list scope test",
		},
		{
			ID:          "ticket-list-b",
			WorkspaceID: "ws-ticket-list-b",
			RunID:       runID,
			State:       common.DecisionTicketStateOpen,
			Reason:      "decision list scope test",
		},
	} {
		if err := tickets.Create(ctx, item); err != nil {
			t.Fatalf("create ticket %s: %v", item.ID, err)
		}
	}

	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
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
	ticketsList, err := views.Governance.ListTicketsByRun(ctx, "ws-ticket-list-a", runID)
	if err != nil {
		t.Fatalf("list by run err = %v, want response", err)
	}
	if len(ticketsList) != 1 || ticketsList[0].WorkspaceID != "ws-ticket-list-a" {
		t.Fatalf("response tickets = %+v, want one scoped ticket", ticketsList)
	}
}

func TestDecisionTicketListsAreExplicitBoundedAndCompositeCursorPaged(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	items := []*governancemodel.Ticket{
		{ID: "ticket-z", WorkspaceID: "ws-page-a", RunID: "run-page-a", State: common.DecisionTicketStateOpen, Reason: "page", AllowedRecoveryActions: []string{"continue"}},
		{ID: "ticket-shared", WorkspaceID: "ws-page-a", RunID: "run-page-b", State: common.DecisionTicketStateOpen, Reason: "page"},
		{ID: "ticket-shared", WorkspaceID: "ws-page-b", RunID: "run-page-a", State: common.DecisionTicketStateOpen, Reason: "page"},
	}
	for _, item := range items {
		if err := tickets.Create(ctx, item); err != nil {
			t.Fatalf("create %s/%s: %v", item.WorkspaceID, item.ID, err)
		}
	}
	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })

	views, err := workorchdeps.ResolveDisplayReadViews(rawHub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Governance == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	all, err := views.Governance.ListTickets(ctx)
	if err != nil {
		t.Fatalf("list tickets: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("tickets = %+v, want 3 sorted tickets", all)
	}
	all[0].AllowedRecoveryActions = []string{"mutated"}
	persisted, err := tickets.Get(common.ContextWithRuntimeWorkspaceID(ctx, all[0].WorkspaceID), all[0].ID)
	if err != nil {
		t.Fatalf("get persisted ticket: %v", err)
	}
	if len(persisted.AllowedRecoveryActions) > 0 && persisted.AllowedRecoveryActions[0] == "mutated" {
		t.Fatal("read view result shares mutable owner state")
	}

	wsTickets, err := views.Governance.ListTicketsByWorkspace(ctx, "ws-page-a")
	if err != nil || len(wsTickets) != 2 {
		t.Fatalf("workspace tickets = %+v err=%v", wsTickets, err)
	}
}

func TestDecisionMutationCommandsHonorWorkspaceScope(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	ticketID := common.TicketID("ticket-scoped-mutation")
	if err := tickets.Create(ctx, &governancemodel.Ticket{
		ID:          ticketID,
		WorkspaceID: "ws-ticket-mutate-a",
		RunID:       "run-ticket-mutate-a",
		State:       common.DecisionTicketStateOpen,
		Reason:      "decision mutation scope test",
	}); err != nil {
		t.Fatalf("create ticket: %v", err)
	}

	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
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

	_, err := sendDecisionTestCommand[governanceevents.EnsureResolvedResult](ctx, rawHub, governanceevents.TopicDecisionCommandEnsureResolved, governanceevents.EnsureResolvedCommand{
		TicketID:     ticketID,
		ResolutionID: "resolution-scoped-mutation",
		Type:         "provide_missing_info",
		WorkspaceID:  "ws-ticket-mutate-b",
		RunID:        "run-ticket-mutate-a",
	})
	if !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("wrong workspace resolve err = %v, want not found", err)
	}
	item, err := tickets.Get(ctx, ticketID)
	if err != nil {
		t.Fatalf("get ticket: %v", err)
	}
	if item.State != common.DecisionTicketStateOpen {
		t.Fatalf("ticket state = %s, want open", item.State)
	}

}

func TestDecisionResolveCommandWithoutWorkspaceScopeFailsClosed(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	ticketID := common.TicketID("ticket-unscoped-unique")
	if err := tickets.Create(ctx, &governancemodel.Ticket{
		ID:          ticketID,
		WorkspaceID: "ws-ticket-unscoped-unique",
		RunID:       "run-ticket-unscoped-unique",
		StepID:      "step-ticket-unscoped-unique",
		State:       common.DecisionTicketStateOpen,
		Reason:      "decision unscoped unique test",
	}); err != nil {
		t.Fatalf("create ticket: %v", err)
	}

	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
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

	_, err := sendDecisionTestCommand[governanceevents.EnsureResolvedResult](ctx, rawHub, governanceevents.TopicDecisionCommandEnsureResolved, governanceevents.EnsureResolvedCommand{
		TicketID:     ticketID,
		ResolutionID: "resolution-unscoped-unique",
		Type:         "provide_missing_info",
		Payload:      mustDecisionEventPayload(t, map[string]any{"answer": "ok"}),
	})
	if !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unscoped resolve err = %v, want invalid argument", err)
	}
	item, err := tickets.Get(common.ContextWithRuntimeWorkspaceID(ctx, "ws-ticket-unscoped-unique"), ticketID)
	if err != nil {
		t.Fatalf("get ticket: %v", err)
	}
	if item.State != common.DecisionTicketStateOpen {
		t.Fatalf("ticket state = %s, want open", item.State)
	}
	if _, err := resolutions.GetByTicketID(common.ContextWithRuntimeWorkspaceID(ctx, "ws-ticket-unscoped-unique"), ticketID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("resolution err = %v, want not found", err)
	}
}

func TestDecisionResolveCommandWithoutWorkspaceScopeDoesNotDiscoverDuplicateTickets(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	ticketID := common.TicketID("ticket-unscoped-duplicate")
	for _, item := range []*governancemodel.Ticket{
		{
			ID:          ticketID,
			WorkspaceID: "ws-ticket-unscoped-duplicate-a",
			RunID:       "run-ticket-unscoped-duplicate-a",
			State:       common.DecisionTicketStateOpen,
			Reason:      "decision unscoped duplicate test",
		},
		{
			ID:          ticketID,
			WorkspaceID: "ws-ticket-unscoped-duplicate-b",
			RunID:       "run-ticket-unscoped-duplicate-b",
			State:       common.DecisionTicketStateOpen,
			Reason:      "decision unscoped duplicate test",
		},
	} {
		if err := tickets.Create(ctx, item); err != nil {
			t.Fatalf("create ticket %s/%s: %v", item.WorkspaceID, item.ID, err)
		}
	}

	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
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

	_, err := sendDecisionTestCommand[governanceevents.EnsureResolvedResult](ctx, rawHub, governanceevents.TopicDecisionCommandEnsureResolved, governanceevents.EnsureResolvedCommand{
		TicketID:     ticketID,
		ResolutionID: "resolution-unscoped-duplicate",
		Type:         "provide_missing_info",
	})
	if !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unscoped duplicate resolve err = %v, want invalid argument", err)
	}
	if _, err := resolutions.GetByTicketID(ctx, ticketID); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("duplicate resolve resolution err = %v, want not found", err)
	}
	items, err := tickets.List(ctx)
	if err != nil {
		t.Fatalf("list tickets: %v", err)
	}
	for _, item := range items {
		if item.ID == ticketID && item.State != common.DecisionTicketStateOpen {
			t.Fatalf("ticket %s state = %s, want open after duplicate conflict", item.WorkspaceID, item.State)
		}
	}
}

func TestDecisionResolutionCommandGetHonorsTicketScope(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	ticketID := common.TicketID("ticket-resolution-scope")
	if err := tickets.Create(ctx, &governancemodel.Ticket{
		ID:          ticketID,
		WorkspaceID: "ws-resolution-owner-a",
		RunID:       "run-resolution-owner-a",
		StepID:      "step-resolution-owner-a",
		State:       common.DecisionTicketStateResolved,
		Reason:      "decision resolution scope test",
	}); err != nil {
		t.Fatalf("create ticket: %v", err)
	}
	if err := resolutions.Create(common.ContextWithRuntimeWorkspaceID(ctx, "ws-resolution-owner-a"), &governancemodel.Resolution{
		ID:       "resolution-owner-a",
		TicketID: ticketID,
		Type:     "provide_missing_info",
		Payload:  mustDecisionModelPayload(t, map[string]any{"answer": "ok"}),
	}); err != nil {
		t.Fatalf("create resolution: %v", err)
	}

	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})

	views, err := workorchdeps.ResolveDisplayReadViews(rawHub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Governance == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	_, err = views.Governance.GetResolution(ctx, "ws-resolution-owner-b", ticketID)
	if !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("wrong workspace get resolution err = %v, want not found", err)
	}

	response, err := views.Governance.GetResolution(ctx, "ws-resolution-owner-a", ticketID)
	if err != nil {
		t.Fatalf("scoped get resolution err = %v, want response", err)
	}
	if response.ID != "resolution-owner-a" || response.TicketID != ticketID {
		t.Fatalf("response resolution = %+v, want scoped resolution", response)
	}
}

func TestDecisionResolutionCommandWithoutScopeConflictsOnMixedStateDuplicateTickets(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	ticketID := common.TicketID("ticket-resolution-duplicate")
	for _, item := range []*governancemodel.Ticket{
		{
			ID:          ticketID,
			WorkspaceID: "ws-resolution-duplicate-a",
			RunID:       "run-resolution-duplicate-a",
			State:       common.DecisionTicketStateOpen,
			Reason:      "decision resolution duplicate test",
		},
		{
			ID:          ticketID,
			WorkspaceID: "ws-resolution-duplicate-b",
			RunID:       "run-resolution-duplicate-b",
			State:       common.DecisionTicketStateResolved,
			Reason:      "decision resolution duplicate test",
		},
	} {
		if err := tickets.Create(ctx, item); err != nil {
			t.Fatalf("create ticket %s/%s: %v", item.WorkspaceID, item.ID, err)
		}
	}

	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})

	views, err := workorchdeps.ResolveDisplayReadViews(rawHub, workorchdeps.ConsumerWorkorchD)
	if err != nil || views.Governance == nil {
		t.Fatalf("ResolveDisplayReadViews err=%v views=%+v", err, views)
	}
	_, err = views.Governance.GetResolution(ctx, "", ticketID)
	if !errors.Is(err, common.ErrConflict) {
		t.Fatalf("unscoped duplicate get resolution err = %v, want conflict", err)
	}

}

func TestRuntimeGovernanceOpenRequiresOrchestratorSourceAndMatchingWorkspaceContext(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, memory.NewDecisionResolutionRepository()), rawHub, nil)); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})
	command := governanceevents.OpenRuntimeGovernanceRequestCommand{
		TicketID: "ticket-runtime-ingress", WorkspaceID: "ws-runtime-ingress", RunID: "run-runtime-ingress", DispatchID: "dispatch-1",
		Transaction:            runtimecontract.AuthorityTransaction{AuthoritySnapshotID: "authority-runtime-ingress"},
		Dependency:             runtimecontract.ExternalDependency{Kind: "operator_input", SubjectRef: "provider", Reason: "confirm provider recovery"},
		ContinueResolutionType: governancecommon.ResolutionTypeProvideMissingInfo,
		FailResolutionType:     governancecommon.ResolutionTypeRejectCurrentPath,
	}
	if _, err := sendDecisionTestCommandFrom[governanceevents.OpenRuntimeGovernanceRequestResult](ctx, rawHub, governanceevents.TopicOpenRuntimeGovernanceRequest, "application/workorchd", command); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("wrong-source open err = %v, want invalid argument", err)
	}
	if items, err := tickets.List(ctx); err != nil || len(items) != 0 {
		t.Fatalf("wrong-source open persisted tickets = %+v err=%v", items, err)
	}

	mismatchedCtx := common.ContextWithRuntimeWorkspaceID(ctx, "ws-other")
	if _, err := sendDecisionTestCommandFrom[governanceevents.OpenRuntimeGovernanceRequestResult](mismatchedCtx, rawHub, governanceevents.TopicOpenRuntimeGovernanceRequest, runtimecontract.RuntimeModuleOrchestrator, command); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("wrong-context open err = %v, want conflict", err)
	}
	if items, err := tickets.List(ctx); err != nil || len(items) != 0 {
		t.Fatalf("wrong-context open persisted tickets = %+v err=%v", items, err)
	}

	response, err := sendDecisionTestCommandFrom[governanceevents.OpenRuntimeGovernanceRequestResult](common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID), rawHub, governanceevents.TopicOpenRuntimeGovernanceRequest, runtimecontract.RuntimeModuleOrchestrator, command)
	if err != nil {
		t.Fatalf("valid Runtime governance open: %v", err)
	}
	if response.TicketID != command.TicketID || response.WorkspaceID != command.WorkspaceID || response.AuthoritySnapshotID != command.Transaction.AuthoritySnapshotID {
		t.Fatalf("open response = %+v", response)
	}
	item, err := tickets.Get(common.ContextWithRuntimeWorkspaceID(ctx, command.WorkspaceID), command.TicketID)
	if err != nil || item.WorkspaceID != command.WorkspaceID || item.CreatedNotificationPublishedAt == "" {
		t.Fatalf("persisted Runtime governance ticket = %+v err=%v", item, err)
	}
	if gotSubject, ok := item.Context.String("subjectRef"); !ok || gotSubject != command.Dependency.SubjectRef {
		t.Fatalf("persisted Runtime governance ticket context missing subjectRef: %+v", item.Context)
	}
}

func TestRuntimeGovernanceInvalidCommitResultRemainsRecoverable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply func(magicevent.Result)
	}{
		{name: "nil", reply: func(result magicevent.Result) { result.Set(nil, nil) }},
		{name: "wrong type", reply: func(result magicevent.Result) { result.Set(struct{}{}, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			rawHub := magicevent.NewHub(16)
			tickets := memory.NewDecisionTicketRepository()
			resolutions := memory.NewDecisionResolutionRepository()
			ticketID := common.TicketID("ticket-invalid-commit-" + tc.name)
			workspaceID := common.WorkspaceID("ws-invalid-commit-" + tc.name)
			runID := common.RunID("run-invalid-commit-" + tc.name)
			if err := tickets.Create(ctx, &governancemodel.Ticket{
				ID: ticketID, WorkspaceID: workspaceID, RunID: runID, StepID: "runtime/dispatch-1", Reason: "confirm recovery",
				DecisionKind: "runtime_governance", State: common.DecisionTicketStateOpen,
				AllowedRecoveryActions: []string{governancecommon.ResolutionTypeProvideMissingInfo},
			}); err != nil {
				t.Fatalf("create ticket: %v", err)
			}
			module := New()
			if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
				t.Fatalf("Configure: %v", err)
			}
			if err := module.Start(); err != nil {
				t.Fatalf("Start: %v", err)
			}
			t.Cleanup(func() { _ = module.Stop(ctx) })
			observer := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, rawHub)
			observer.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket, func(_ magicevent.Event, result magicevent.Result) { tc.reply(result) })
			t.Cleanup(func() { observer.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket) })

			command := runtimeGovernanceResolutionCommand(ticketID, workspaceID, runID)
			if _, err := sendDecisionTestCommand[governanceevents.EnsureResolvedResult](ctx, rawHub, governanceevents.TopicDecisionCommandEnsureResolved, command); err == nil {
				t.Fatal("invalid commit result unexpectedly resolved ticket")
			}
			item, err := tickets.Get(common.ContextWithRuntimeWorkspaceID(ctx, workspaceID), ticketID)
			if err != nil {
				t.Fatalf("get pending ticket: %v", err)
			}
			if item.State != common.DecisionTicketStateOpen || item.RuntimeGovernanceProposal == nil || item.RuntimeGovernanceProposal.State != governancemodel.RuntimeGovernanceResolutionProposalPending {
				t.Fatalf("ticket after invalid commit = %+v, want recoverable pending proposal", item)
			}
			if _, err := resolutions.GetByTicketID(common.ContextWithRuntimeWorkspaceID(ctx, workspaceID), ticketID); !errors.Is(err, common.ErrNotFound) {
				t.Fatalf("resolution after invalid commit err = %v, want not found", err)
			}
			if err := module.bizPtr.ReconcileRuntimeGovernanceProposals(ctx); err == nil {
				t.Fatal("reconciliation silently discarded invalid commit result")
			}
			item, err = tickets.Get(common.ContextWithRuntimeWorkspaceID(ctx, workspaceID), ticketID)
			if err != nil || item.RuntimeGovernanceProposal.State != governancemodel.RuntimeGovernanceResolutionProposalPending {
				t.Fatalf("ticket after failed reconciliation = %+v err=%v", item, err)
			}
		})
	}
}

func TestRuntimeGovernanceEvidenceFailureRecoversAfterFinalize(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	ticketID := common.TicketID("ticket-evidence-recovery")
	workspaceID := common.WorkspaceID("ws-evidence-recovery")
	runID := common.RunID("run-evidence-recovery")
	if err := tickets.Create(ctx, &governancemodel.Ticket{
		ID: ticketID, WorkspaceID: workspaceID, RunID: runID, StepID: "runtime/dispatch-1", Reason: "confirm recovery",
		DecisionKind: "runtime_governance", State: common.DecisionTicketStateOpen,
		AllowedRecoveryActions: []string{governancecommon.ResolutionTypeProvideMissingInfo},
	}); err != nil {
		t.Fatalf("create ticket: %v", err)
	}
	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, nil)); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = module.Stop(ctx) })
	unsubCommit := subscribeRuntimeGovernanceCommit(rawHub)
	t.Cleanup(unsubCommit)
	evidenceFails := true
	evidenceCalls := 0
	evidenceObserver := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, rawHub)
	evidenceObserver.Subscribe(orchestratorevents.TopicOrchestratorCommandRecordDecisionEvidence, func(event magicevent.Event, result magicevent.Result) {
		evidenceCalls++
		command, ok := event.Data().(orchestratorevents.RecordDecisionEvidenceCommand)
		if !ok {
			result.Set(nil, cd.NewError(cd.IllegalParam, "wrong evidence command"))
			return
		}
		if evidenceFails {
			result.Set(nil, cd.NewError(cd.Unexpected, "injected evidence failure"))
			return
		}
		result.Set(orchestratorevents.RecordDecisionEvidenceResult{EvidenceRecordID: command.EvidenceRecordID}, nil)
	})
	t.Cleanup(func() {
		evidenceObserver.Unsubscribe(orchestratorevents.TopicOrchestratorCommandRecordDecisionEvidence)
	})

	command := runtimeGovernanceResolutionCommand(ticketID, workspaceID, runID)
	if _, err := sendDecisionTestCommand[governanceevents.EnsureResolvedResult](ctx, rawHub, governanceevents.TopicDecisionCommandEnsureResolved, command); err == nil {
		t.Fatal("resolution unexpectedly succeeded while evidence write failed")
	}
	item, err := tickets.Get(common.ContextWithRuntimeWorkspaceID(ctx, workspaceID), ticketID)
	if err != nil {
		t.Fatalf("get finalized ticket: %v", err)
	}
	if item.State != common.DecisionTicketStateResolved || item.RuntimeGovernanceProposal == nil || item.RuntimeGovernanceProposal.State != governancemodel.RuntimeGovernanceResolutionProposalCommitted || item.RuntimeGovernanceProposal.EvidenceRecordedAt != "" {
		t.Fatalf("ticket after evidence failure = %+v", item)
	}
	if _, err := resolutions.GetByTicketID(common.ContextWithRuntimeWorkspaceID(ctx, workspaceID), ticketID); err != nil {
		t.Fatalf("formal resolution missing after finalize: %v", err)
	}

	evidenceFails = false
	if err := module.bizPtr.ReconcileRuntimeGovernanceProposals(ctx); err != nil {
		t.Fatalf("recover finalized evidence: %v", err)
	}
	item, err = tickets.Get(common.ContextWithRuntimeWorkspaceID(ctx, workspaceID), ticketID)
	if err != nil || item.RuntimeGovernanceProposal.EvidenceRecordedAt == "" || item.RuntimeGovernanceProposal.ResolutionNotificationPublishedAt == "" {
		t.Fatalf("recovered delivery markers = %+v err=%v", item, err)
	}
	callsAfterRecovery := evidenceCalls
	if err := module.bizPtr.ReconcileRuntimeGovernanceProposals(ctx); err != nil {
		t.Fatalf("idempotent reconciliation: %v", err)
	}
	if evidenceCalls != callsAfterRecovery {
		t.Fatalf("completed evidence was re-recorded: calls %d -> %d", callsAfterRecovery, evidenceCalls)
	}
}

func TestRuntimeGovernanceResolutionDoesNotResolveTicketBeforeAggregateCommit(t *testing.T) {
	ctx := context.Background()
	rawHub := magicevent.NewHub(16)
	tickets := memory.NewDecisionTicketRepository()
	resolutions := memory.NewDecisionResolutionRepository()
	if err := tickets.Create(ctx, &governancemodel.Ticket{
		ID:                     "ticket-runtime-commit-order",
		WorkspaceID:            "ws-runtime-commit-order",
		RunID:                  "run-runtime-commit-order",
		StepID:                 "runtime/dispatch-1",
		Reason:                 "confirm provider recovery",
		DecisionKind:           "runtime_governance",
		State:                  common.DecisionTicketStateOpen,
		AllowedRecoveryActions: []string{governancecommon.ResolutionTypeProvideMissingInfo},
	}); err != nil {
		t.Fatalf("create ticket: %v", err)
	}
	module := New()
	if err := module.Configure(decisionModuleDeps(decisionTestOwnerRepositories(tickets, resolutions), rawHub, magictask.NewBackgroundRoutine(8))); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if err := module.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		if err := module.Stop(ctx); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})

	_, err := sendDecisionTestCommand[governanceevents.EnsureResolvedResult](ctx, rawHub, governanceevents.TopicDecisionCommandEnsureResolved, governanceevents.EnsureResolvedCommand{
		ResolutionID: "resolution-runtime-commit-order",
		TicketID:     "ticket-runtime-commit-order",
		WorkspaceID:  "ws-runtime-commit-order",
		RunID:        "run-runtime-commit-order",
		StepID:       "runtime/dispatch-1",
		DecisionKind: "runtime_governance",
		Type:         governancecommon.ResolutionTypeProvideMissingInfo,
		Payload:      mustDecisionEventPayload(t, map[string]any{"summary": "provider is ready"}),
	})
	if err == nil {
		t.Fatal("resolve unexpectedly succeeded without an aggregate commit handler")
	}
	ticket, err := tickets.Get(ctx, "ticket-runtime-commit-order")
	if err != nil {
		t.Fatalf("read ticket: %v", err)
	}
	if ticket.State != common.DecisionTicketStateOpen || ticket.RuntimeGovernanceProposal == nil || ticket.RuntimeGovernanceProposal.State != governancemodel.RuntimeGovernanceResolutionProposalPending {
		t.Fatalf("ticket after failed aggregate commit = %+v", ticket)
	}
	if _, err := resolutions.GetByTicketID(ctx, "ticket-runtime-commit-order"); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("formal resolution err = %v, want not found", err)
	}

	ackEvidence := subscribeDecisionEvidenceAck(rawHub)
	defer ackEvidence()
	commitObserver := magicevent.NewSimpleObserver(orchestratorevents.CommandDestination, rawHub)
	commitObserver.Subscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket, func(event magicevent.Event, result magicevent.Result) {
		command, ok := event.Data().(orchestratorevents.CommitRuntimeGovernanceTicketResolutionCommand)
		if !ok || command.ResolutionID != "resolution-runtime-commit-order" {
			result.Set(nil, nil)
			return
		}
		result.Set(orchestratorevents.CommitRuntimeGovernanceResolutionResult{
			WorkspaceID: command.WorkspaceID, RunID: command.RunID,
			ResolutionID: command.ResolutionID, Disposition: orchestratorevents.RuntimeGovernanceResolutionDispositionDuplicate,
			StateRevision: 1, AuthoritySnapshotID: "authority-runtime-commit-order",
			State: runtimecontract.ConvergenceStateNeedStateChange,
		}, nil)
	})
	defer commitObserver.Unsubscribe(orchestratorevents.TopicOrchestratorCommitRuntimeGovernanceTicket)

	if err := module.bizPtr.ReconcileRuntimeGovernanceProposals(ctx); err != nil {
		t.Fatalf("reconcile Runtime governance proposals: %v", err)
	}
	ticket, err = tickets.Get(ctx, "ticket-runtime-commit-order")
	if err != nil {
		t.Fatalf("read reconciled ticket: %v", err)
	}
	if ticket.State != common.DecisionTicketStateResolved || ticket.RuntimeGovernanceProposal == nil || ticket.RuntimeGovernanceProposal.State != governancemodel.RuntimeGovernanceResolutionProposalCommitted {
		t.Fatalf("ticket after reconciliation = %+v", ticket)
	}
	if _, err := resolutions.GetByTicketID(ctx, "ticket-runtime-commit-order"); err != nil {
		t.Fatalf("formal resolution after reconciliation: %v", err)
	}
}

func decisionModuleDeps(owner repository.DecisionOwnerRepositories, hub magicevent.Hub, bg magictask.BackgroundRoutine) governancebiz.Dependencies {
	app := memory.NewApprovalOwnerRepositorySet()
	return governancebiz.Dependencies{
		DecisionOwner:        owner,
		ApprovalOwner:        app.OwnerRepositories(),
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
