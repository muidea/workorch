package orchestrator

import (
	"context"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestImplementationWorkInconclusiveOrderHandsOffToNeedGovernanceWithoutProofBatch(t *testing.T) {
	ctx := context.Background()
	module, repo, initial := implementationWorkPurposeDebtDriverFixture(t)
	initial.Facts.Capabilities.GovernanceKinds = []string{
		runtimecontract.RuntimeBlockKindDecisionRequest,
		runtimecontract.RuntimeBlockKindApprovalRequest,
	}
	initial.Definition.CapabilityContract = append(initial.Definition.CapabilityContract, runtimecontract.RuntimeBlockKindDecisionRequest)
	var reduceErr error
	initial.Facts, initial.Decision, reduceErr = runtime.ReduceRuntimeStateWithDirective(initial.Facts, nil)
	if reduceErr != nil {
		t.Fatal(reduceErr)
	}
	if err := initial.Validate(); err != nil {
		t.Fatal(err)
	}
	repo.aggregate = initial

	drive := func(a runtime.RuntimeAggregate) (runtimeDriveTransitionOutcome, error) {
		return module.driveOneRuntimeTransition(ctx, nil, a, orchestratorevents.DriveRuntimeCommand{WorkspaceID: a.Facts.WorkspaceID, RunID: a.Facts.RunID}, "")
	}

	// Step through ValidationScratch acquisition, scope reservation, owner observation, and purpose-choice request open.
	cur := initial
	for step := 0; step < 4; step++ {
		outcome, err := drive(cur)
		if err != nil {
			t.Fatalf("pre-order step %d: %v", step, err)
		}
		cur = outcome.aggregate
	}
	if cur.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequestOpen ||
		cur.SemanticPlanning.Manifest == nil ||
		cur.SemanticPlanning.Manifest.ProofObligations[0].ImplementationWork == nil ||
		!cur.SemanticPlanning.Manifest.ProofObligations[0].ImplementationWork.PurposeChoiceOnly {
		t.Fatalf("unexpected pre-order state: phase=%s manifest=%+v", cur.SemanticPlanning.Phase, cur.SemanticPlanning.Manifest)
	}

	providerCalls := 0
	provider := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleLLM, module.EventHub())
	provider.Subscribe(llmevents.TopicRequestRuntimeCandidate, func(event magicevent.Event, result magicevent.Result) {
		providerCalls++
		command := event.Data().(llmevents.RequestRuntimeCandidateCommand)
		manifest := command.SemanticManifest
		intent := implementationWorkIntentForTest(manifest)
		intent.SelectedRequirementRefs = nil
		intent.RemainingWork = "Environment lacks required unprivileged probe capability."
		intent.Reason = "Declared runtime observation requires bwrap --unshare-user."
		intent.Uncertainty = &runtimecontract.RuntimeImplementationUncertainty{
			Kind: runtimecontract.RuntimeImplementationSemanticInformationMissing,
		}
		document := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion:         runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:          manifest.Hash,
			DefinitionSeedHash:    manifest.DefinitionSeedHash,
			PlanStep:              runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder:         []common.CoverageWorkItemID{manifest.CoverageItems[0].ID},
			Proposals:             []runtimecontract.RuntimeSemanticProofProposal{},
			ImplementationPurpose: runtimecontract.RuntimeImplementationWorkPurposeInconclusive,
			ImplementationIntent:  intent,
		}
		payload, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(manifest, document)
		if err != nil {
			t.Error(err)
			result.Set(nil, nil)
			return
		}
		result.Set(runtimeProviderResultWithAuditForTest(command, llmevents.RequestRuntimeCandidateResult{
			DocumentOutcome: runtimeCompleteDocumentOutcome(command.ExpectedDocument, payload),
		}), nil)
	})
	t.Cleanup(func() { provider.Unsubscribe(llmevents.TopicRequestRuntimeCandidate) })

	governanceCalls := 0
	decisionObserver := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleGovernance, module.EventHub())
	decisionObserver.Subscribe(governanceevents.TopicOpenRuntimeGovernanceRequest, func(event magicevent.Event, result magicevent.Result) {
		governanceCalls++
		cmd := event.Data().(governanceevents.OpenRuntimeGovernanceRequestCommand)
		result.Set(governanceevents.OpenRuntimeGovernanceRequestResult{
			TicketID:            cmd.TicketID,
			WorkspaceID:         cmd.WorkspaceID,
			RunID:               cmd.RunID,
			DispatchID:          cmd.DispatchID,
			AuthoritySnapshotID: cmd.Transaction.AuthoritySnapshotID,
		}, nil)
	})
	t.Cleanup(func() { decisionObserver.Unsubscribe(governanceevents.TopicOpenRuntimeGovernanceRequest) })

	acceptedOutcome, err := drive(cur)
	if err != nil {
		t.Fatalf("order acceptance drive: %v", err)
	}
	accepted := acceptedOutcome.aggregate
	if accepted.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted || providerCalls != 1 {
		t.Fatalf("order acceptance did not land cleanly: phase=%s calls=%d", accepted.SemanticPlanning.Phase, providerCalls)
	}

	// Transition 1: SM-4 OrderAccepted hands NeedGovernance back cleanly without opening a proof batch.
	pausedOutcome, err := drive(accepted)
	if err != nil {
		t.Fatalf("OrderAccepted NeedGovernance transition failed: %v", err)
	}
	paused := pausedOutcome.aggregate
	if pausedOutcome.result != nil {
		t.Fatalf("expected non-terminal continuation to seal governance dispatch, got result=%+v", pausedOutcome.result)
	}
	if paused.Decision.State != runtimecontract.ConvergenceStateNeedGovernance ||
		paused.Facts.Failure == nil ||
		paused.Facts.Failure.GovernanceDependency == nil ||
		paused.Facts.Failure.GovernanceDependency.RequestedAction != runtimecontract.RuntimeImplementationWorkInformationAction ||
		paused.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted ||
		len(paused.SemanticPlanning.Batches) != 0 ||
		providerCalls != 1 {
		t.Fatalf("paused state mismatch: decision=%s failure=%+v phase=%s batches=%d providerCalls=%d",
			paused.Decision.State, paused.Facts.Failure, paused.SemanticPlanning.Phase, len(paused.SemanticPlanning.Batches), providerCalls)
	}

	// Direct idempotent replay of driveRuntimeSemanticOrderAccepted while paused in NeedGovernance (before dispatch seal) must be a clean no-op.
	replayed, err := module.driveRuntimeSemanticOrderAccepted(ctx, paused, paused.SemanticPlanning)
	if err != nil {
		t.Fatalf("idempotent NeedGovernance OrderAccepted replay failed: %v", err)
	}
	if replayed.StateRevision != paused.StateRevision || len(replayed.SemanticPlanning.Batches) != 0 || providerCalls != 1 {
		t.Fatalf("idempotent replay mutated paused state: rev=%d->%d batches=%d calls=%d", paused.StateRevision, replayed.StateRevision, len(replayed.SemanticPlanning.Batches), providerCalls)
	}

	// Transition 2: Outer drive skips semantic transition while NeedGovernance and seals/opens Decision ticket.
	sealedOutcome, err := drive(paused)
	if err != nil {
		t.Fatalf("seal governance dispatch failed: %v", err)
	}
	if sealedOutcome.result == nil || sealedOutcome.result.State != runtimecontract.ConvergenceStateNeedGovernance || sealedOutcome.result.BlockingTicketID == "" {
		t.Fatalf("expected NeedGovernance blocking ticket wait after governance request, got %+v", sealedOutcome.result)
	}
	if governanceCalls != 1 ||
		len(sealedOutcome.aggregate.GovernanceRequests) != 1 ||
		sealedOutcome.aggregate.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted ||
		len(sealedOutcome.aggregate.SemanticPlanning.Batches) != 0 ||
		providerCalls != 1 {
		t.Fatalf("governance wait state mismatch: governanceCalls=%d requests=%d phase=%s batches=%d providerCalls=%d",
			governanceCalls, len(sealedOutcome.aggregate.GovernanceRequests), sealedOutcome.aggregate.SemanticPlanning.Phase, len(sealedOutcome.aggregate.SemanticPlanning.Batches), providerCalls)
	}

	// Re-driving while waiting on Decision ticket remains idempotent on governed wait.
	waitOutcome, err := drive(sealedOutcome.aggregate)
	if err != nil || waitOutcome.result == nil || waitOutcome.result.BlockingTicketID != sealedOutcome.result.BlockingTicketID || governanceCalls != 1 || providerCalls != 1 {
		t.Fatalf("re-drive governed wait drifted: outcome=%+v err=%v governanceCalls=%d providerCalls=%d", waitOutcome.result, err, governanceCalls, providerCalls)
	}
}
