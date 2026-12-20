package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type failIfExecutedOperationExecutor struct {
	called bool
}

func runtimeTestOperationOwnerSource(kind string) (string, error) {
	descriptor, found := runtimecontract.RuntimeOperationDescriptorForKind(kind)
	if !found || descriptor.OwnerModuleID == "" {
		return "", fmt.Errorf("operation kind %q has no receipt owner", kind)
	}
	return descriptor.OwnerModuleID, nil
}

func TestRuntimeOperationReceiptJudgmentPreservesRejectedOwnerDiagnostic(t *testing.T) {
	operation := runtimecontract.RuntimeOperation{ID: "patch-2", Kind: runtimecontract.RuntimeBlockKindPatchApply, TargetRefs: []string{"main.go"}}
	execution := runtimecontract.RuntimeOperationExecutionRecord{OperationID: operation.ID, ExpectedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable}
	originalFailure := runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassExecutionFailure, Code: "patch_replay_proof_mismatch",
		Signature: "patch-replay-proof-mismatch/patch-2", Message: "sealed before hash no longer matches", TargetRefs: []string{"main.go"},
	}
	diagnostic := runtimecontract.RuntimeOriginalDiagnosticFromFailureFact(runtimecontract.RuntimeModuleFile, originalFailure)
	diagnostic.OperationID = operation.ID
	receipt := runtimecontract.RuntimeOperationReceipt{
		OperationID: operation.ID, Outcome: runtimecontract.RuntimeOperationOutcomeRejected,
		ObservedEffectScope: runtimecontract.RuntimeEffectUnknown,
		Feedback: &runtimecontract.RuntimeFeedback{
			Domain: runtimecontract.RuntimeFeedbackDomainOperation, StableCategory: runtimecontract.RuntimeFeedbackCategory(runtimecontract.RuntimeOperationOutcomeRejected),
			OriginalDiagnostic: diagnostic,
		},
	}
	status, failure, err := runtimeOperationReceiptEvidenceJudgment(runtimecontract.RuntimeDecision{State: runtimecontract.ConvergenceStateNeedStateChange}, execution, operation, receipt)
	if err != nil {
		t.Fatal(err)
	}
	result := RuntimeOperationExecutionResult{Status: status, Failure: failure, Receipt: receipt}
	if result.Status != ExecutionEvidenceStatusRejected || result.Failure == nil ||
		result.Failure.Class != runtimecontract.FailureClassExecutionFailure || result.Failure.Code != "patch_replay_proof_mismatch" ||
		result.Failure.OriginalDiagnostic == nil || result.Failure.OriginalDiagnostic.OriginalCode != "patch_replay_proof_mismatch" {
		t.Fatalf("rejected owner diagnostic was rewritten: %+v", result)
	}
}

func TestRuntimeOperationReceiptJudgmentStillRejectsAcceptedEffectMismatch(t *testing.T) {
	operation := runtimecontract.RuntimeOperation{ID: "patch-1", Kind: runtimecontract.RuntimeBlockKindPatchApply, TargetRefs: []string{"main.go"}}
	execution := runtimecontract.RuntimeOperationExecutionRecord{OperationID: operation.ID, ExpectedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable}
	status, failure, err := runtimeOperationReceiptEvidenceJudgment(
		runtimecontract.RuntimeDecision{State: runtimecontract.ConvergenceStateNeedStateChange},
		execution,
		operation,
		runtimecontract.RuntimeOperationReceipt{OperationID: operation.ID, Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: runtimecontract.RuntimeEffectNone},
	)
	if err != nil || status != ExecutionEvidenceStatusRejected || failure == nil || failure.Class != runtimecontract.FailureClassEffectMismatch || failure.Code != "operation_effect_mismatch" {
		t.Fatalf("accepted effect mismatch judgment = status=%s failure=%+v err=%v", status, failure, err)
	}
}

func TestRuntimeValidationScopeTargetsOnlyUseSealedManagedValidationAuthority(t *testing.T) {
	managed := runtimecontract.RuntimeOperation{ID: "validate", Kind: runtimecontract.RuntimeBlockKindManagedValidationSession, TargetRefs: []string{"internal/lspbridge/validation_surface_test.go"}}
	catalog := runtimeTestManagedValidationInventory("shell-validation-scope")
	catalog.TargetRefs = []string{"cmd/lsp-bridge/main.go", "internal/lspbridge/validation_surface_test.go"}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: catalog.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, ContentHash: catalog.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell,
			SubjectRef: "shell_runtime_policy", Revision: catalog.ObservedRevision,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	dispatch := runtimecontract.RuntimeDispatchRecord{
		Candidate: runtimecontract.RuntimeCandidate{Validation: &runtimecontract.ValidationCandidate{Operations: []runtimecontract.ValidationOperation{{Operation: managed}}}},
		OperationTargetAuthorizations: []runtimecontract.RuntimeDispatchOperationTargetAuthorization{{
			OperationID: managed.ID, OperationHash: runtimecontract.StableRuntimeOperationHash(managed), RequireTargets: true,
			Target: runtimecontract.RuntimeOperationTargetAuthorization{
				Policy:          runtimecontract.RuntimeOperationTargetPolicyExactTarget,
				ExactTargetRefs: []string{"internal/lspbridge/validation_surface_test.go"},
			},
		}},
		OperationAdmissibilities:           []runtimecontract.RuntimeOperationAdmissibility{catalog},
		OperationAdmissibilityObservations: []runtimecontract.RuntimePrerequisiteObservation{observation},
		OperationExecutions: []runtimecontract.RuntimeOperationExecutionRecord{{
			OperationID: managed.ID, OperationHash: runtimecontract.StableRuntimeOperationHash(managed),
			AdmissibilitySnapshotID: catalog.SnapshotID, AcquisitionBinding: catalog.AcquisitionBinding,
		}},
	}
	got, err := runtimeValidationScopeTargetRefs(dispatch, managed)
	if err != nil || len(got) != 2 || got[0] != "cmd/lsp-bridge/main.go" || got[1] != "internal/lspbridge/validation_surface_test.go" {
		t.Fatalf("managed validation sealed target scope = %v err=%v", got, err)
	}
	got, err = runtimeValidationScopeTargetRefs(runtimecontract.RuntimeDispatchRecord{}, runtimecontract.RuntimeOperation{ID: "mutate", Kind: runtimecontract.StepKindShellCommand})
	if err != nil || len(got) != 0 {
		t.Fatalf("durable Shell command received validation target scope: %v err=%v", got, err)
	}

	selectorOnly := dispatch
	selectorOnly.OperationTargetAuthorizations = runtimecontract.CloneRuntimeDispatchOperationTargetAuthorizations(dispatch.OperationTargetAuthorizations)
	selectorOnly.OperationTargetAuthorizations[0].RequireTargets = false
	selectorOnly.OperationTargetAuthorizations[0].Target = runtimecontract.RuntimeOperationTargetAuthorization{
		Policy: runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
	}
	selectorOnly.OperationTargetAuthorizations[0].Target.OwnerSelectorRefs = []string{"workspace-validation-target"}
	selectorCatalog := catalog.Normalized()
	selectorCatalog.TargetRefs = nil
	selectorCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(selectorCatalog)
	selectorOnly.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{selectorCatalog}
	selectorOnly.OperationAdmissibilityObservations[0].ContentHash = selectorCatalog.SnapshotID
	selectorOnly.OperationAdmissibilityObservations[0].ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(selectorOnly.OperationAdmissibilityObservations[0])
	selectorOnly.OperationExecutions[0].AdmissibilitySnapshotID = selectorCatalog.SnapshotID
	selectorOnly.Candidate.Validation.Operations[0].Operation.TargetRefs = nil
	selectorOnly.OperationTargetAuthorizations[0].OperationHash = runtimecontract.StableRuntimeOperationHash(selectorOnly.Candidate.Validation.Operations[0].Operation)
	managedSelectorOnly := selectorOnly.Candidate.Validation.Operations[0].Operation
	selectorOnly.OperationExecutions[0].OperationHash = runtimecontract.StableRuntimeOperationHash(managedSelectorOnly)
	got, err = runtimeValidationScopeTargetRefs(selectorOnly, managedSelectorOnly)
	if err != nil || len(got) != 0 {
		t.Fatalf("selector-only managed validation invented a finite diagnostic scope: scope=%v err=%v", got, err)
	}
}

func (e *failIfExecutedOperationExecutor) ExecuteRuntimeOperation(context.Context, RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	e.called = true
	return RuntimeOperationExecutionResult{}, errors.New("operation must not be replayed")
}

type noOpOperationExecutor struct {
	owner *RuntimeController
}

func (e *noOpOperationExecutor) ExecuteRuntimeOperation(ctx context.Context, request RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: request.Execution.ExecutionKey, OperationID: request.Operation.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeNoOp, ObservedEffectScope: runtimecontract.RuntimeEffectNone,
		Evidence: runtimecontract.RuntimeOperationEvidence{Summary: "content already matched"},
	}
	ownerSource, err := runtimeTestOperationOwnerSource(request.Operation.Kind)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	_, committed, err := e.owner.commitOperationReceipt(ctx, request.WorkspaceID, request.RunID, request.DispatchID, request.Execution.Fence, ownerSource, receipt)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	return RuntimeOperationExecutionResult{
		EventID: "event-" + string(request.WorkspaceID) + "-" + string(request.RunID) + "-" + request.Operation.ID, OperationID: request.Operation.ID, EvidenceKind: request.EvidenceKind,
		Status: ExecutionEvidenceStatusAccepted, SourceRef: "runtime://" + request.Operation.ID,
		Evidence: receipt.Evidence, Receipt: committed,
	}, nil
}

type passingManagedValidationExecutor struct {
	owner *RuntimeController
}

func (e *passingManagedValidationExecutor) ExecuteRuntimeOperation(ctx context.Context, request RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	if len(request.ValidationRecipes) != 1 {
		return RuntimeOperationExecutionResult{}, fmt.Errorf("managed validation fixture requires one sealed recipe, got %d", len(request.ValidationRecipes))
	}
	recipeID := request.ValidationRecipes[0].ID
	if request.ValidationProofBinding.RequirementHash == "" || request.ValidationProofBinding.ValidationRecipeID != recipeID || len(request.ValidationProofBinding.CheckAttestations) == 0 {
		return RuntimeOperationExecutionResult{}, fmt.Errorf("managed validation fixture requires the sealed exact proof binding")
	}
	protocolRef := request.ValidationProofBinding.CheckAttestations[0].ObservationProtocolRef
	nativeChecks := make([]string, 0, len(request.ValidationProofBinding.CheckAttestations))
	for _, attestation := range request.ValidationProofBinding.CheckAttestations {
		if attestation.ObservationProtocolRef != protocolRef {
			return RuntimeOperationExecutionResult{}, fmt.Errorf("managed validation fixture received mixed observation protocols")
		}
		nativeChecks = append(nativeChecks, attestation.NativeCheckRef)
	}
	evidence := runtimecontract.RuntimeOperationEvidence{
		Summary: "current workspace state validated",
		Validation: &runtimecontract.RuntimeValidationObservation{
			RecipeID: recipeID, ObservationProtocolRef: protocolRef,
			ExecutedChecks: append([]string(nil), nativeChecks...), PassedChecks: append([]string(nil), nativeChecks...),
		},
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: request.Execution.ExecutionKey, OperationID: request.Operation.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: request.Execution.ExpectedEffectScope,
		TargetRefs: append([]string(nil), request.Operation.TargetRefs...), Evidence: evidence,
	}
	ownerSource, err := runtimeTestOperationOwnerSource(request.Operation.Kind)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	_, committed, err := e.owner.commitOperationReceipt(ctx, request.WorkspaceID, request.RunID, request.DispatchID, request.Execution.Fence, ownerSource, receipt)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	return RuntimeOperationExecutionResult{
		EventID: "event-current-state-validation", OperationID: request.Operation.ID, EvidenceKind: request.EvidenceKind,
		Status: ExecutionEvidenceStatusAccepted, SourceRef: "runtime://current-state-validation", Evidence: evidence, Receipt: committed,
	}, nil
}

type receiptCommittedResponseLostExecutor struct {
	owner *RuntimeController
}

type acceptingOperationExecutor struct {
	owner  *RuntimeController
	called int
}

// replayProofRecoveryExecutor models an owner whose durable side effect
// completed but whose receipt CAS failed. The second invocation is only valid
// when the controller preserves the original execution key/fence and the
// sealed owner proof.
type replayProofRecoveryExecutor struct {
	owner    *RuntimeController
	requests []RuntimeOperationExecutionRequest
}

func (e *replayProofRecoveryExecutor) ExecuteRuntimeOperation(ctx context.Context, request RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	e.requests = append(e.requests, request)
	if len(e.requests) == 1 {
		return RuntimeOperationExecutionResult{}, errors.New("durable side effect completed before receipt CAS loss")
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: request.Execution.ExecutionKey, OperationID: request.Operation.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: request.Execution.ExpectedEffectScope,
		Changed: true, BeforeHash: "before", AfterHash: "after",
		TargetRefs: append([]string(nil), request.Operation.TargetRefs...),
		Evidence:   runtimecontract.RuntimeOperationEvidence{Summary: "owner replay proof confirmed"},
	}
	ownerSource, err := runtimeTestOperationOwnerSource(request.Operation.Kind)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	_, committed, err := e.owner.commitOperationReceipt(ctx, request.WorkspaceID, request.RunID, request.DispatchID, request.Execution.Fence, ownerSource, receipt)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	return RuntimeOperationExecutionResult{
		EventID: "event-" + request.Operation.ID, OperationID: request.Operation.ID, EvidenceKind: request.EvidenceKind,
		Status: ExecutionEvidenceStatusAccepted, SourceRef: "runtime://" + request.Operation.ID,
		Evidence: committed.Evidence, Receipt: committed,
	}, nil
}

type qualityOperationExecutor struct {
	owner    *RuntimeController
	evidence runtimecontract.RuntimeOperationEvidence
	called   int
}

type sealedValidationRecipeExecutor struct {
	owner    *RuntimeController
	requests []RuntimeOperationExecutionRequest
}

func (e *sealedValidationRecipeExecutor) ExecuteRuntimeOperation(ctx context.Context, request RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	e.requests = append(e.requests, request)
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: request.Execution.ExecutionKey, OperationID: request.Operation.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: runtimecontract.RuntimeEffectNone,
		Evidence: runtimecontract.RuntimeOperationEvidence{
			Summary: "sealed validation recipe executed",
			Validation: &runtimecontract.RuntimeValidationObservation{
				ExecutedChecks: []string{"sealed-recipe"}, PassedChecks: []string{"sealed-recipe"},
			},
		},
	}
	ownerSource, err := runtimeTestOperationOwnerSource(request.Operation.Kind)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	_, committed, err := e.owner.commitOperationReceipt(ctx, request.WorkspaceID, request.RunID, request.DispatchID, request.Execution.Fence, ownerSource, receipt)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	return RuntimeOperationExecutionResult{
		EventID: "event-" + request.Operation.ID, OperationID: request.Operation.ID, EvidenceKind: request.EvidenceKind,
		Status: ExecutionEvidenceStatusAccepted, SourceRef: "runtime://" + request.Operation.ID,
		Evidence: committed.Evidence, Receipt: committed,
	}, nil
}

func (e *qualityOperationExecutor) ExecuteRuntimeOperation(ctx context.Context, request RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	e.called++
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: request.Execution.ExecutionKey, OperationID: request.Operation.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: request.Execution.ExpectedEffectScope,
		TargetRefs: append([]string(nil), request.Operation.TargetRefs...),
		Evidence:   e.evidence,
	}
	ownerSource, err := runtimeTestOperationOwnerSource(request.Operation.Kind)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	_, committed, err := e.owner.commitOperationReceipt(ctx, request.WorkspaceID, request.RunID, request.DispatchID, request.Execution.Fence, ownerSource, receipt)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	return RuntimeOperationExecutionResult{
		EventID: "event-" + request.Operation.ID, OperationID: request.Operation.ID, EvidenceKind: request.EvidenceKind,
		Status: ExecutionEvidenceStatusAccepted, SourceRef: "runtime://" + request.Operation.ID,
		Evidence: committed.Evidence, Receipt: committed,
	}, nil
}

func (e *acceptingOperationExecutor) ExecuteRuntimeOperation(ctx context.Context, request RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	e.called++
	evidence := runtimecontract.RuntimeOperationEvidence{Summary: "accepted operation"}
	if runtimecontract.CanonicalRuntimeBlockKind(request.Operation.Kind) == runtimecontract.RuntimeBlockKindManagedValidationSession && len(request.ValidationRecipes) == 1 {
		evidence.Validation = &runtimecontract.RuntimeValidationObservation{RecipeID: request.ValidationRecipes[0].ID}
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: request.Execution.ExecutionKey, OperationID: request.Operation.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: request.Execution.ExpectedEffectScope,
		Changed: runtimecontract.RuntimeEffectIsDurable(request.Execution.ExpectedEffectScope),
		// C12 fixture receipts must report the target actually observed by the
		// owner; a sealed operation target is not itself receipt evidence.
		TargetRefs: append([]string(nil), request.Operation.TargetRefs...),
		Evidence:   evidence,
	}
	ownerSource, err := runtimeTestOperationOwnerSource(request.Operation.Kind)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	_, committed, err := e.owner.commitOperationReceipt(ctx, request.WorkspaceID, request.RunID, request.DispatchID, request.Execution.Fence, ownerSource, receipt)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	return RuntimeOperationExecutionResult{
		EventID:     "event-" + string(request.WorkspaceID) + "-" + string(request.RunID) + "-" + request.Operation.ID,
		OperationID: request.Operation.ID, EvidenceKind: request.EvidenceKind,
		Status: ExecutionEvidenceStatusAccepted, SourceRef: "runtime://" + request.Operation.ID,
		Evidence: receipt.Evidence, Receipt: committed,
	}, nil
}

func (e *receiptCommittedResponseLostExecutor) ExecuteRuntimeOperation(ctx context.Context, request RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: request.Execution.ExecutionKey, OperationID: request.Operation.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: request.Execution.ExpectedEffectScope,
		Changed: true, TargetRefs: append([]string(nil), request.Operation.TargetRefs...),
		Evidence: runtimecontract.RuntimeOperationEvidence{Summary: "owner committed before response loss"},
	}
	ownerSource, err := runtimeTestOperationOwnerSource(request.Operation.Kind)
	if err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	if _, _, err := e.owner.commitOperationReceipt(ctx, request.WorkspaceID, request.RunID, request.DispatchID, request.Execution.Fence, ownerSource, receipt); err != nil {
		return RuntimeOperationExecutionResult{}, err
	}
	return RuntimeOperationExecutionResult{}, errors.New("owner response lost after receipt commit")
}

type recordingOperationExecutor struct {
	requests []RuntimeOperationExecutionRequest
	rejectID string
	owner    *RuntimeController
}

func (e *recordingOperationExecutor) ExecuteRuntimeOperation(ctx context.Context, request RuntimeOperationExecutionRequest) (RuntimeOperationExecutionResult, error) {
	e.requests = append(e.requests, request)
	result := RuntimeOperationExecutionResult{
		EventID: "event-" + request.Operation.ID, OperationID: request.Operation.ID,
		EvidenceKind: runtimecontract.EvidenceKindStateChange, Status: ExecutionEvidenceStatusAccepted,
		SourceRef: "runtime://" + request.Operation.ID,
	}
	if request.Operation.ID == e.rejectID {
		result.Status = ExecutionEvidenceStatusRejected
		result.Failure = &runtimecontract.FailureFact{Class: runtimecontract.FailureClassBuildFailure, Code: "operation_failed", Signature: "failure-" + request.Operation.ID, Message: "operation failed"}
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: request.Execution.ExecutionKey, OperationID: request.Operation.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: request.Execution.ExpectedEffectScope,
		Changed: true, TargetRefs: append([]string(nil), request.Operation.TargetRefs...), Evidence: result.Evidence,
	}
	if result.Status == ExecutionEvidenceStatusRejected {
		receipt.Outcome = runtimecontract.RuntimeOperationOutcomeRejected
		receipt.ObservedEffectScope = runtimecontract.RuntimeEffectNone
		receipt.Changed = false
		descriptor, _ := runtimecontract.RuntimeOperationDescriptorForKind(request.Operation.Kind)
		feedback, err := runtimecontract.RuntimeFeedbackFromFailureFact(runtimecontract.RuntimeFeedbackScope{
			WorkspaceID: request.WorkspaceID, RunID: request.RunID, AuthoritySnapshotID: request.Transaction.AuthoritySnapshotID, DispatchID: request.DispatchID,
		}, runtimecontract.RuntimeFeedbackDomainOperation, runtimecontract.RuntimeFeedbackCategory(receipt.Outcome), descriptor.OwnerModuleID, *result.Failure)
		if err != nil {
			return RuntimeOperationExecutionResult{}, err
		}
		feedback.OriginalDiagnostic.OperationID = request.Operation.ID
		receipt.Feedback = &feedback
	}
	if e.owner != nil {
		ownerSource, err := runtimeTestOperationOwnerSource(request.Operation.Kind)
		if err != nil {
			return RuntimeOperationExecutionResult{}, err
		}
		_, committed, err := e.owner.commitOperationReceipt(ctx, request.WorkspaceID, request.RunID, request.DispatchID, request.Execution.Fence, ownerSource, receipt)
		if err != nil {
			return RuntimeOperationExecutionResult{}, err
		}
		result.Receipt = committed
	}
	return result, nil
}

func TestRuntimeControllerExecutesDependencyOrderedOperationsAndCommitsEvidence(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	facts := multiOperationDependencyFixtureFacts(t)
	facts.Activation.EvidencePolicies = []runtimecontract.RuntimeEvidencePolicy{{ID: "policy-1", AppliesTo: runtimecontract.StepKindFileEdit}}
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, context.Background(), controller, facts, controllerDefinition(), nil)
	facts = aggregate.Facts
	candidate := multiOperationCandidate()
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, candidate)
	if err != nil {
		t.Fatal(err)
	}
	firstOperationID := runtimeTestActiveOperationIDForTarget(t, sealed, "a.txt")
	secondOperationID := runtimeTestActiveOperationIDForTarget(t, sealed, "b.txt")
	executor := &recordingOperationExecutor{owner: controller}
	completed, err := controller.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err != nil {
		t.Fatalf("executeActiveDispatch: %v", err)
	}
	if len(executor.requests) != 2 || executor.requests[0].Operation.ID != firstOperationID || executor.requests[1].Operation.ID != secondOperationID ||
		executor.requests[0].Operation.TargetRefs[0] != "a.txt" || executor.requests[1].Operation.TargetRefs[0] != "b.txt" {
		t.Fatalf("execution order = %+v", executor.requests)
	}
	if len(executor.requests[0].EvidencePolicies) != 1 || executor.requests[0].EvidencePolicies[0].ID != "policy-1" {
		t.Fatalf("executor request lost typed evidence policy: %+v", executor.requests[0].EvidencePolicies)
	}
	if completed.ActiveDispatch != nil || len(completed.CompletedDispatches) != 1 || completed.Decision.State != runtimecontract.ConvergenceStateNeedAssessment {
		t.Fatalf("completed aggregate = %+v", completed)
	}
	if completed.EvidenceSequence != 2 || len(completed.Facts.Evidence.Accepted) != 2 {
		t.Fatalf("evidence state = sequence %d facts %+v", completed.EvidenceSequence, completed.Facts.Evidence)
	}
}

func TestTerminatedRuntimeCannotClaimOrExecuteSealedDispatch(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := multiOperationDependencyFixtureFacts(t)
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, ctx, controller, facts, controllerDefinition(), nil)
	facts = aggregate.Facts
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, multiOperationCandidate())
	if err != nil {
		t.Fatal(err)
	}
	if sealed.ActiveDispatch == nil {
		t.Fatal("candidate did not seal an active dispatch")
	}
	terminated, err := controller.requestTermination(ctx, facts.WorkspaceID, facts.RunID, runtimecontract.RuntimeTerminationSuperseded, "run-owner", "replacement run activated")
	if err != nil {
		t.Fatal(err)
	}
	beforeRevision := terminated.StateRevision
	beforeSaves := repository.saves
	executor := &failIfExecutedOperationExecutor{}

	if _, err := controller.executeActiveDispatch(ctx, facts.WorkspaceID, facts.RunID, executor); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("execute after termination err = %v, want conflict", err)
	}
	if executor.called {
		t.Fatal("terminated runtime called capability owner")
	}
	if repository.aggregate.StateRevision != beforeRevision || repository.saves != beforeSaves || len(repository.aggregate.OperationReceipts) != 0 || len(repository.aggregate.Facts.Evidence.Accepted) != 0 {
		t.Fatalf("terminated dispatch progressed: revision=%d saves=%d receipts=%d evidence=%d", repository.aggregate.StateRevision, repository.saves, len(repository.aggregate.OperationReceipts), len(repository.aggregate.Facts.Evidence.Accepted))
	}
	for _, execution := range repository.aggregate.ActiveDispatch.OperationExecutions {
		if execution.State != runtimecontract.OperationExecutionSealed || execution.Fence != 0 {
			t.Fatalf("terminated dispatch execution changed: %+v", execution)
		}
	}
}

func TestRuntimeControllerRestartContinuesSealedDispatchAfterResourceChangingReceipt(t *testing.T) {
	ctx := context.Background()
	aggregate := stateChangeAggregateWithPreparation(t, func(aggregate *RuntimeAggregate) {
		aggregate.Facts.Focus.TargetRefs = []string{"main.go", "other.go"}
		catalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "test-semantic-file", OwnerModuleID: runtimecontract.RuntimeModuleFile,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindPatchApply},
			OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
				Kind: runtimecontract.RuntimeBlockKindPatchApply, VariantID: "file_write",
				AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
			}},
			TargetRefs: []string{"main.go", "other.go"}, ObservedRevision: "tree-v1",
		}
		catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
		aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	})
	_, _ = addFreshFileAdmissibilityObservation(t, &aggregate)
	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{
		{Operation: patchApplyTestOperation("write-1", "main.go")},
		{Operation: func() runtimecontract.RuntimeOperation {
			operation := patchApplyTestOperation("write-2", "other.go")
			return operation
		}()},
	}}}
	sealed := sealCandidateForTest(t, repository, candidate)
	firstOperationID := runtimeTestActiveOperationIDForTarget(t, sealed, "main.go")
	secondOperationID := runtimeTestActiveOperationIDForTarget(t, sealed, "other.go")
	claimed, err := controller.claimOperationExecution(ctx, "ws-1", "run-1", firstOperationID)
	if err != nil {
		t.Fatal(err)
	}
	execution, ok := operationExecutionRecord(claimed.ActiveDispatch.OperationExecutions, firstOperationID)
	if !ok {
		t.Fatal("first operation execution was not claimed")
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: execution.ExecutionKey, OperationID: firstOperationID, Outcome: runtimecontract.RuntimeOperationOutcomeAccepted,
		ObservedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable, Changed: true,
		TargetRefs: []string{"main.go"},
		Evidence:   runtimecontract.RuntimeOperationEvidence{Summary: "first durable effect"},
		ResourceChanges: []runtimecontract.RuntimeResourceChange{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTree, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: "workspace_deliverable", BeforeRevision: "tree-v1", AfterRevision: "tree-v2",
		}},
	}
	if _, _, err := controller.commitOperationReceipt(ctx, "ws-1", "run-1", sealed.ActiveDispatch.ID, execution.Fence, runtimecontract.RuntimeModuleFile, receipt); err != nil {
		t.Fatal(err)
	}

	// Simulate a process loss after the owner receipt CAS and before evidence
	// commit. The restarted SM-3 owner must commit that receipt exactly once and
	// execute only the remaining sealed operation; it must not re-request a
	// candidate or replay the first durable effect.
	restarted, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	executor := &recordingOperationExecutor{owner: restarted}
	completed, err := restarted.executeActiveDispatch(ctx, "ws-1", "run-1", executor)
	if err != nil {
		t.Fatal(err)
	}
	if len(executor.requests) != 1 || executor.requests[0].Operation.ID != secondOperationID ||
		completed.ActiveDispatch != nil || len(completed.CompletedDispatches) != 1 ||
		completed.CompletedDispatches[0].State != DispatchStateCommitted ||
		completed.Decision.State != runtimecontract.ConvergenceStateNeedPrerequisite ||
		len(completed.Facts.Evidence.Accepted) != 2 || len(completed.Facts.Prerequisites.Pending) != 1 {
		t.Fatalf("restart did not continue the sealed dispatch correctly: requests=%+v aggregate=%+v", executor.requests, completed)
	}
}

func TestRuntimeControllerStopsDispatchAfterRejectedOperation(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	// This test stops a rejected operation before it can close coverage.
	facts := multiOperationDependencyFixtureFacts(t)
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, context.Background(), controller, facts, controllerDefinition(), nil)
	facts = aggregate.Facts
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, multiOperationCandidate())
	if err != nil {
		t.Fatal(err)
	}
	executor := &recordingOperationExecutor{rejectID: runtimeTestActiveOperationIDForTarget(t, sealed, "a.txt"), owner: controller}
	failed, err := controller.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err != nil {
		t.Fatalf("executeActiveDispatch: %v", err)
	}
	if len(executor.requests) != 1 || failed.ActiveDispatch != nil || len(failed.CompletedDispatches) != 1 {
		t.Fatalf("failed dispatch = requests %+v aggregate %+v", executor.requests, failed)
	}
	if failed.Decision.State != runtimecontract.ConvergenceStateNeedStateChange || failed.Facts.Failure == nil {
		t.Fatalf("failed decision = %+v facts=%+v", failed.Decision, failed.Facts)
	}
}

func TestRuntimeControllerRecoversOwnerCommittedReceiptWithoutReplayingSideEffect(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	aggregate, err := controller.initialize(context.Background(), controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("recovered")},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestActiveOperationID(t, sealed, 0)
	claimed, err := controller.claimOperationExecution(context.Background(), "ws-v2", "run-v2", operationID)
	if err != nil {
		t.Fatal(err)
	}
	execution, ok := operationExecutionRecord(claimed.ActiveDispatch.OperationExecutions, operationID)
	if !ok {
		t.Fatal("claimed execution is missing")
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: execution.ExecutionKey, OperationID: operationID, Outcome: runtimecontract.RuntimeOperationOutcomeAccepted,
		ObservedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable, Changed: true,
		TargetRefs: []string{"target.txt"},
		Evidence:   runtimecontract.RuntimeOperationEvidence{Summary: "owner committed before crash", EvidenceRefs: []string{"file://target.txt"}},
	}
	if _, _, err := controller.commitOperationReceipt(context.Background(), "ws-v2", "run-v2", sealed.ActiveDispatch.ID, execution.Fence, runtimecontract.RuntimeModuleFile, receipt); err != nil {
		t.Fatal(err)
	}

	restarted, _ := NewRuntimeController(repository)
	executor := &failIfExecutedOperationExecutor{}
	completed, err := restarted.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err != nil {
		t.Fatal(err)
	}
	if executor.called {
		t.Fatal("owner side effect was replayed after persisted receipt")
	}
	if len(completed.OperationReceipts) != 1 || len(completed.Facts.Evidence.Accepted) != 1 || completed.EvidenceSequence != 1 {
		t.Fatalf("receipt/evidence recovery is not exactly once: receipts=%d evidence=%d sequence=%d", len(completed.OperationReceipts), len(completed.Facts.Evidence.Accepted), completed.EvidenceSequence)
	}

	replayed, err := restarted.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err == nil || replayed.ActiveDispatch != nil {
		// A completed dispatch has no active execution to replay. The important
		// invariant is that the owner was not invoked and evidence stayed singular.
		if executor.called || len(completed.Facts.Evidence.Accepted) != 1 {
			t.Fatalf("restart replay changed exactly-once state: %+v err=%v", replayed, err)
		}
	}
}

func TestRuntimeControllerRecoversReceiptWhenOwnerResponseIsLostAfterCommit(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	// Response-loss recovery is an SM-3 receipt fence test. Keep the fixture on
	// an explicitly sealed non-assessment focus so this test does not conflate
	// it with the separate SM-2 assessment transition of semantic planning.
	facts := controllerFacts()
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, context.Background(), controller, facts, controllerDefinition(), nil)
	facts = aggregate.Facts
	if _, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("recovered")},
	}}}}); err != nil {
		t.Fatal(err)
	}

	completed, err := controller.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", &receiptCommittedResponseLostExecutor{owner: controller})
	if err != nil {
		t.Fatalf("response-loss recovery: %v", err)
	}
	if completed.ActiveDispatch != nil || completed.Decision.State != runtimecontract.ConvergenceStateNeedAssessment ||
		len(completed.OperationReceipts) != 1 || len(completed.Facts.Evidence.Accepted) != 1 {
		t.Fatalf("response-loss recovery aggregate = %+v", completed)
	}
	receipt := completed.OperationReceipts[0]
	if receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted || receipt.Fence == 0 {
		t.Fatalf("response-loss receipt = %+v", receipt)
	}
}

func TestRuntimeControllerTurnsClaimedWithoutReceiptIntoOutcomeUnknownWithoutReplay(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	aggregate, err := controller.initialize(context.Background(), controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("unknown")},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestActiveOperationID(t, sealed, 0)
	if _, err := controller.claimOperationExecution(context.Background(), "ws-v2", "run-v2", operationID); err != nil {
		t.Fatal(err)
	}
	executor := &failIfExecutedOperationExecutor{}
	_, err = controller.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	var outcomeUnknown *OperationOutcomeUnknownError
	if !errors.As(err, &outcomeUnknown) {
		t.Fatalf("claimed recovery err = %v, want outcome_unknown", err)
	}
	if executor.called {
		t.Fatal("claimed operation without receipt was blindly replayed")
	}
	loaded, _ := controller.Load(context.Background(), "ws-v2", "run-v2")
	execution, ok := operationExecutionRecord(loaded.ActiveDispatch.OperationExecutions, operationID)
	if !ok || execution.State != runtimecontract.OperationExecutionOutcomeUnknown || len(loaded.OperationReceipts) != 0 || len(loaded.Facts.Evidence.Accepted) != 0 {
		t.Fatalf("unknown recovery state = %+v aggregate=%+v", execution, loaded)
	}
}

func TestMissingOperationExecutionLedgerFailsWithoutSaveOrBudgetMutation(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	aggregate, err := controller.initialize(context.Background(), controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("content")},
	}}}})
	if err != nil || sealed.ActiveDispatch == nil {
		t.Fatalf("seal aggregate=%+v err=%v", sealed, err)
	}
	repository.aggregate.ActiveDispatch.OperationExecutions = nil
	saves := repository.saves
	budget := repository.aggregate.ExecutionBudget.Clone()
	for name, invoke := range map[string]func() error{
		"claim": func() error {
			_, err := controller.claimOperationExecution(context.Background(), "ws-v2", "run-v2", "write-1")
			return err
		},
		"outcome_unknown": func() error {
			_, err := controller.candidateDispatch.markOperationExecutionOutcomeUnknown(context.Background(), "ws-v2", "run-v2", "write-1")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := invoke(); err == nil || (!errors.Is(err, common.ErrConflict) && !strings.Contains(err.Error(), "exactly one operation execution")) {
				t.Fatalf("missing execution ledger err=%v, want conflict", err)
			}
			if repository.saves != saves || len(repository.aggregate.ActiveDispatch.OperationExecutions) != 0 ||
				!reflect.DeepEqual(repository.aggregate.ExecutionBudget, budget) {
				t.Fatalf("missing execution ledger mutated persistence: saves=%d aggregate=%+v", repository.saves, repository.aggregate)
			}
		})
	}
}

func TestRuntimeOperationReplayAuthorityUsesOnlySealedIdempotency(t *testing.T) {
	execution := runtimecontract.RuntimeOperationExecutionRecord{
		OperationID: "operation-1", ExecutionKey: "execution-1",
		ExpectedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
		IdempotencyClass:    runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		State:               runtimecontract.OperationExecutionClaimed,
		Fence:               1,
		ClaimedAt:           runtimecontract.RuntimeOperationClaimMarkerInitial,
	}
	if runtimeOperationHasReplayAuthority(execution) {
		t.Fatal("at-most-once sealed execution gained replay authority")
	}
	execution.IdempotencyClass = runtimecontract.RuntimeOperationIdempotencySafeToReplay
	if !runtimeOperationHasReplayAuthority(execution) {
		t.Fatal("safe-to-replay sealed execution lost replay authority")
	}
	execution.IdempotencyClass = runtimecontract.RuntimeOperationIdempotencyOwnerManaged
	if !runtimeOperationHasReplayAuthority(execution) {
		t.Fatal("owner-managed sealed execution lost replay authority")
	}
	execution.IdempotencyClass = runtimecontract.RuntimeOperationIdempotencyAtMostOnce
	execution.AdmissibilitySnapshotID = "catalog-1"
	execution.ReplayProof = &runtimecontract.RuntimeOperationReplayProof{
		OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationID: execution.OperationID,
		TargetRefs: []string{"target.txt"}, BeforeHash: "before", AfterHash: "after",
		AdmissibilitySnapshotID: "catalog-1",
	}
	if !runtimeOperationHasReplayAuthority(execution) {
		t.Fatal("exact sealed replay proof did not authorize recovery")
	}
}

func TestRuntimeControllerDoesNotReplayClaimedManagedValidationWithoutReplayProof(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	facts := runtimeFactsWithManagedValidationRecipe(controllerFacts())
	facts.Focus.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
	facts.Focus.AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	facts.Capabilities = runtimecontract.RuntimeCapabilities{ValidationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}}
	definition := controllerDefinition()
	definition.CapabilityContract = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, context.Background(), controller, facts, definition, nil)
	facts = aggregate.Facts
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, managedValidationCandidate("read-1"))
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestActiveOperationID(t, sealed, 0)
	if _, err := controller.claimOperationExecution(context.Background(), "ws-v2", "run-v2", operationID); err != nil {
		t.Fatal(err)
	}
	restarted, _ := NewRuntimeController(repository)
	executor := &failIfExecutedOperationExecutor{}
	_, err = restarted.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	var outcomeUnknown *OperationOutcomeUnknownError
	if !errors.As(err, &outcomeUnknown) {
		t.Fatalf("managed validation recovery err = %v, want outcome_unknown", err)
	}
	if executor.called {
		t.Fatal("claimed managed validation was blindly replayed")
	}
	loaded, loadErr := restarted.Load(context.Background(), "ws-v2", "run-v2")
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	execution, ok := operationExecutionRecord(loaded.ActiveDispatch.OperationExecutions, operationID)
	if !ok || execution.State != runtimecontract.OperationExecutionOutcomeUnknown ||
		loaded.Facts.Recovery.OperationRecoveryAttempts != 0 || len(loaded.OperationReceipts) != 0 || len(loaded.Facts.Evidence.Accepted) != 0 {
		t.Fatalf("managed validation recovery sealed=%+v loaded=%+v execution=%+v", sealed, loaded, execution)
	}
}

func TestRuntimeControllerRecoversClaimedAtMostOnceOperationOnlyWithSealedReplayProof(t *testing.T) {
	repository := &controllerRepository{}
	controller, sealed, operationID := runtimeSealReplayProofOperation(t, repository)
	executor := &replayProofRecoveryExecutor{owner: controller}
	completed, err := controller.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err != nil {
		t.Fatal(err)
	}
	if len(executor.requests) != 2 || executor.requests[0].Execution.ExecutionKey != executor.requests[1].Execution.ExecutionKey || executor.requests[0].Execution.Fence != executor.requests[1].Execution.Fence || executor.requests[1].Execution.ReplayProof == nil {
		t.Fatalf("recovery did not reuse sealed execution identity/proof: %+v", executor.requests)
	}
	if completed.ActiveDispatch != nil || completed.Decision.State != runtimecontract.ConvergenceStateNeedAssessment || completed.Facts.Recovery.OperationRecoveryAttempts != 1 || len(completed.OperationReceipts) != 1 || len(completed.Facts.Evidence.Accepted) != 1 {
		t.Fatalf("replay-proof recovery did not converge exactly once: sealed=%+v operation=%s completed=%+v", sealed, operationID, completed)
	}
}

func TestRuntimeOperationRecoveryAuthorizationSurvivesFreshControllerAndDuplicateConsumeIsReadOnly(t *testing.T) {
	repository := &controllerRepository{}
	controller, sealed, operationID := runtimeSealReplayProofOperation(t, repository)
	claimed, err := controller.claimOperationExecution(context.Background(), "ws-v2", "run-v2", operationID)
	if err != nil {
		t.Fatal(err)
	}
	authorized, consumed, err := controller.consumeRecoveryBudget(context.Background(), "ws-v2", "run-v2", runtimecontract.RuntimeRecoveryBudgetOperationRecovery, operationID)
	if err != nil || !consumed || authorized.StateRevision != claimed.StateRevision+1 || len(authorized.OperationRecoveryAuthorizations) != 1 {
		t.Fatalf("persist exact recovery authorization: aggregate=%+v consumed=%v err=%v", authorized, consumed, err)
	}
	authorization := authorized.OperationRecoveryAuthorizations[0]
	if authorization.State != runtimecontract.RuntimeOperationRecoveryAuthorizationIssued || authorization.OperationID != operationID ||
		authorization.DispatchID != sealed.ActiveDispatch.ID || authorization.IssuedAtStateRevision != authorized.StateRevision {
		t.Fatalf("recovery authorization is not exact: %+v", authorization)
	}
	saves := repository.saves
	duplicate, consumed, err := controller.consumeRecoveryBudget(context.Background(), "ws-v2", "run-v2", runtimecontract.RuntimeRecoveryBudgetOperationRecovery, operationID)
	if err != nil || consumed || duplicate.StateRevision != authorized.StateRevision || repository.saves != saves {
		t.Fatalf("duplicate recovery consume mutated state: revision=%d/%d saves=%d/%d consumed=%v err=%v", duplicate.StateRevision, authorized.StateRevision, repository.saves, saves, consumed, err)
	}

	// Cross a serialization boundary before constructing the new controller so
	// no pointer or process-local authorization can survive the restart. The
	// exact persisted grant must still replay the original execution key/fence.
	encoded, err := json.Marshal(duplicate)
	if err != nil {
		t.Fatal(err)
	}
	var freshAggregate RuntimeAggregate
	if err := json.Unmarshal(encoded, &freshAggregate); err != nil {
		t.Fatal(err)
	}
	repository.aggregate = &freshAggregate
	restarted, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	executor := &acceptingOperationExecutor{owner: restarted}
	completed, err := restarted.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err != nil {
		t.Fatal(err)
	}
	if executor.called != 1 || completed.ActiveDispatch != nil || len(completed.OperationReceipts) != 1 ||
		len(completed.OperationRecoveryAuthorizations) != 1 || completed.OperationRecoveryAuthorizations[0].State != runtimecontract.RuntimeOperationRecoveryAuthorizationSettled ||
		completed.Facts.Recovery.OperationRecoveryAttempts != 1 {
		t.Fatalf("fresh controller did not consume exact persisted replay authorization once: called=%d aggregate=%+v", executor.called, completed)
	}
}

func runtimeSealReplayProofOperation(t *testing.T, repository *controllerRepository) (*RuntimeController, RuntimeAggregate, string) {
	t.Helper()
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	facts.Capabilities = runtimecontract.RuntimeCapabilities{StateChangeKinds: []string{runtimecontract.StepKindFileWrite}}
	// The semantic test compiler supplies the exact File catalog after the
	// unbound activation is persisted. Keeping a second handwritten File
	// snapshot here would create two owner identities for one feasibility.
	facts.Resources.OperationAdmissibilities = nil
	definition := controllerDefinition()
	definition.CapabilityContract = []string{runtimecontract.StepKindFileWrite}
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, context.Background(), controller, facts, definition, nil)
	facts = aggregate.Facts
	target, content := "target.txt", "after\n"
	candidate := runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: runtimecontract.RuntimeOperation{
		ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{target},
		Parameters: runtimeFileWriteParameters(content),
	}}}}}
	if _, err := controller.BeginCandidateAttemptForTest(context.Background(), "ws-v2", "run-v2", 0, "stable-prefix"); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.AdmitCandidateProposalForTest(context.Background(), "ws-v2", "run-v2", 0, candidate); err != nil {
		t.Fatal(err)
	}
	loaded, err := controller.Load(context.Background(), "ws-v2", "run-v2")
	if err != nil || len(loaded.Facts.Resources.OperationAdmissibilities) != 1 {
		t.Fatalf("load sealed File catalog: aggregate=%+v err=%v", loaded, err)
	}
	operationID := runtimeTestCandidateOperationID(t, *loaded.CandidateAttempts[len(loaded.CandidateAttempts)-1].Proposal, 0)
	catalog := loaded.Facts.Resources.OperationAdmissibilities[0].Normalized()
	proof := runtimecontract.RuntimeOperationReplayProof{
		OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationID: operationID, TargetRefs: []string{target},
		BeforeHash: "before", AfterHash: "after", AdmissibilitySnapshotID: catalog.SnapshotID, AcquisitionBinding: catalog.AcquisitionBinding,
	}
	if _, err := controller.recordCandidateFeasibilities(context.Background(), "ws-v2", "run-v2", 0, []runtimecontract.RuntimeCandidateFeasibilityRecord{{
		OperationID: operationID, AdmissibilitySnapshotID: catalog.SnapshotID, AcquisitionBinding: catalog.AcquisitionBinding,
		CandidateManifestHash: runtimeTestPendingCandidateManifestHash(t, controller, "ws-v2", "run-v2", 0), Observation: &runtimecontract.RuntimeOwnerFeasibilityObservation{Outcome: runtimecontract.RuntimeOwnerFeasibilityFeasible}, ReplayProof: &proof,
	}}); err != nil {
		t.Fatal(err)
	}
	sealed, err := controller.AdmitAndSealCandidateAttemptForTest(context.Background(), "ws-v2", "run-v2", 0, candidate)
	if err != nil || sealed.Aggregate.ActiveDispatch == nil {
		t.Fatalf("seal replay-proof candidate aggregate=%+v err=%v", sealed.Aggregate, err)
	}
	execution, ok := operationExecutionRecord(sealed.Aggregate.ActiveDispatch.OperationExecutions, operationID)
	if !ok || execution.ReplayProof == nil || execution.ReplayProof.AfterHash != "after" {
		t.Fatalf("sealed execution omitted replay proof: %+v", execution)
	}
	return controller, sealed.Aggregate, operationID
}

func TestRuntimeControllerRoutesStateChangeNoOpToOneBoundedCurrentStateValidation(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	facts := runtimeFactsWithManagedValidationRecipe(controllerFacts())
	facts.Focus.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation}
	facts.Focus.AcceptedStepKinds = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
	facts.Capabilities.ValidationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	ownerCatalogs := facts.Resources.OperationAdmissibilities[:0]
	for _, catalog := range facts.Resources.OperationAdmissibilities {
		if catalog.Normalized().OwnerModuleID != runtimecontract.RuntimeModuleFile {
			ownerCatalogs = append(ownerCatalogs, catalog)
		}
	}
	facts.Resources.OperationAdmissibilities = ownerCatalogs
	// This isolates the policy that follows a no-op durable operation. A
	// semantic focus requires assessment after a valid state change, which is
	// outside this bounded validation-path assertion.
	definition := controllerDefinition()
	definition.CapabilityContract = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, context.Background(), controller, facts, definition, nil)
	facts = aggregate.Facts
	if _, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("same")},
	}}}}); err != nil {
		t.Fatal(err)
	}
	progressed, err := controller.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", &noOpOperationExecutor{owner: controller})
	if err != nil {
		t.Fatal(err)
	}
	if progressed.Decision.State != runtimecontract.ConvergenceStateNeedValidation || progressed.Facts.Failure == nil || progressed.Facts.Failure.Class != runtimecontract.FailureClassEffectMismatch || progressed.Facts.Failure.Code != runtimeStateChangeNoOpWithoutProvenanceCode {
		t.Fatalf("no-op did not route to bounded current-state validation: decision=%+v failure=%+v", progressed.Decision, progressed.Facts.Failure)
	}
	if len(progressed.Facts.Failure.TargetRefs) != 0 || progressed.Facts.Resources.FailureTarget != nil {
		t.Fatalf("core effect mismatch promoted operation input into repair authority: failure=%+v failureTarget=%+v", progressed.Facts.Failure, progressed.Facts.Resources.FailureTarget)
	}
	if len(progressed.Facts.Repair.NoProgressOperationShapes) != 1 || progressed.Facts.Repair.NoProgressOperationShapes[0].FailureCode != runtimeStateChangeNoOpWithoutProvenanceCode || progressed.Facts.Repair.NoProgressCount != 1 {
		t.Fatalf("no-op did not persist exact bounded no-progress lineage: %+v", progressed.Facts.Repair)
	}
	if len(progressed.Facts.Evidence.Accepted) != 0 || len(progressed.Facts.Evidence.Rejected) != 1 || len(progressed.OperationReceipts) != 1 {
		t.Fatalf("no-op incorrectly closed durable evidence: accepted=%+v rejected=%+v receipts=%+v", progressed.Facts.Evidence.Accepted, progressed.Facts.Evidence.Rejected, progressed.OperationReceipts)
	}
	if _, err := beginAndAcceptCandidate(t, controller, progressed, managedValidationCandidate("inspect-current-state")); err != nil {
		t.Fatal(err)
	}
	inspected, err := controller.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", &passingManagedValidationExecutor{owner: controller})
	if err != nil {
		t.Fatal(err)
	}
	if inspected.Decision.State != runtimecontract.ConvergenceStateNeedAssessment || inspected.Decision.Terminal != nil {
		t.Fatalf("validated no-op state did not advance to canonical assessment: decision=%+v", inspected.Decision)
	}
	if len(inspected.Facts.Evidence.Accepted) != 1 || inspected.Facts.Evidence.Accepted[0].Kind != runtimecontract.EvidenceKindValidation || len(inspected.Facts.Evidence.Rejected) != 1 {
		t.Fatalf("no-op path fabricated state-change evidence: accepted=%+v rejected=%+v", inspected.Facts.Evidence.Accepted, inspected.Facts.Evidence.Rejected)
	}
}

func TestRuntimeControllerRestartAtomicallyInvalidatesUncommittableOwnerReceipt(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	aggregate, err := controller.initialize(context.Background(), controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("content")},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestActiveOperationID(t, sealed, 0)
	claimed, err := controller.claimOperationExecution(context.Background(), "ws-v2", "run-v2", operationID)
	if err != nil {
		t.Fatal(err)
	}
	execution, ok := operationExecutionRecord(claimed.ActiveDispatch.OperationExecutions, operationID)
	if !ok {
		t.Fatal("claimed execution is missing")
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: execution.ExecutionKey, OperationID: execution.OperationID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: runtimecontract.RuntimeEffectNone,
		Evidence: runtimecontract.RuntimeOperationEvidence{Summary: "owner observed no durable change"},
	}
	if _, _, err := controller.commitOperationReceipt(context.Background(), "ws-v2", "run-v2", sealed.ActiveDispatch.ID, execution.Fence, runtimecontract.RuntimeModuleFile, receipt); err != nil {
		t.Fatal(err)
	}

	restarted, _ := NewRuntimeController(repository)
	executor := &failIfExecutedOperationExecutor{}
	progressed, err := restarted.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err != nil {
		t.Fatal(err)
	}
	if executor.called || progressed.ActiveDispatch != nil || len(progressed.CompletedDispatches) != 1 ||
		progressed.CompletedDispatches[0].State != DispatchStateInvalidated {
		t.Fatalf("uncommittable receipt did not atomically close the dispatch: %+v called=%v", progressed, executor.called)
	}
	if progressed.Decision.State != runtimecontract.ConvergenceStateNeedStateChange || progressed.Facts.Failure == nil ||
		progressed.Facts.Failure.Class != runtimecontract.FailureClassEffectMismatch ||
		len(progressed.Facts.Evidence.Accepted) != 0 || len(progressed.Facts.Evidence.Rejected) != 1 {
		t.Fatalf("uncommittable receipt did not atomically reduce SM-2: decision=%+v failure=%+v evidence=%+v", progressed.Decision, progressed.Facts.Failure, progressed.Facts.Evidence)
	}
}

func TestRuntimeControllerRestartRejectsPersistedMixedEffectDispatchWithoutReplay(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	aggregate, err := controller.initialize(context.Background(), controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("content")},
	}}}})
	if err != nil || sealed.ActiveDispatch == nil {
		t.Fatalf("seal aggregate=%+v err=%v", sealed, err)
	}
	// Inject an obsolete mixed-effect shape. Current Runtime does not migrate
	// persisted authority: restart must fail closed before any owner call.
	falseFlag := false
	command := "go"
	shell := runtimecontract.RuntimeOperation{
		ID: "a-validate", Kind: runtimecontract.StepKindShellCommand, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
		Parameters: []runtimecontract.OperationParameter{
			{Name: "command", String: &command}, {Name: "args", StringList: []string{"test", "./..."}},
			{Name: "stateChanging", Boolean: &falseFlag},
		},
	}
	dispatch := repository.aggregate.ActiveDispatch
	dispatch.Candidate.StateChange.Operations = append(dispatch.Candidate.StateChange.Operations, runtimecontract.StateChangingOperation{Operation: shell})
	dispatch.CandidateHash = runtimecontract.StableRuntimeCandidateHash(dispatch.Candidate)
	executionKey := runtimecontract.StableRuntimeOperationExecutionKey("ws-v2", "run-v2", dispatch.ID, shell.ID)
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: executionKey, Fence: 1, OperationID: shell.ID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: runtimecontract.RuntimeEffectNone,
		Evidence: runtimecontract.RuntimeOperationEvidence{Summary: "validation completed"},
	}
	dispatch.OperationExecutions = append(dispatch.OperationExecutions, runtimecontract.RuntimeOperationExecutionRecord{
		OperationID: shell.ID, ExecutionKey: executionKey, Fence: 1, ExpectedEffectScope: runtimecontract.RuntimeEffectNone,
		State: runtimecontract.OperationExecutionOwnerCommitted, OwnerReceiptRef: "runtime-receipt/" + executionKey,
		OwnerReceiptHash: runtimecontract.StableRuntimeOperationReceiptHash(receipt),
	})
	repository.aggregate.OperationReceipts = append(repository.aggregate.OperationReceipts, receipt)

	restarted, _ := NewRuntimeController(repository)
	executor := &failIfExecutedOperationExecutor{}
	if _, err := restarted.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor); err == nil {
		t.Fatal("obsolete mixed-effect dispatch was accepted during restart")
	}
	if executor.called || repository.aggregate.ActiveDispatch == nil || len(repository.aggregate.CompletedDispatches) != 0 {
		t.Fatalf("invalid persisted dispatch caused an owner call or migration: aggregate=%+v called=%v", repository.aggregate, executor.called)
	}
}

func TestRecordFailureFactRejectsActiveDispatch(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	aggregate, err := controller.initialize(context.Background(), controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("content")},
	}}}})
	if err != nil || sealed.ActiveDispatch == nil {
		t.Fatalf("seal aggregate=%+v err=%v", sealed, err)
	}
	revision := repository.aggregate.StateRevision
	_, err = controller.recordFailureFact(context.Background(), "ws-v2", "run-v2", runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassRuntimeInvariantDefect, Code: "generic", Signature: "generic", Message: "generic failure",
	})
	if err == nil || (!errors.Is(err, common.ErrConflict) && !strings.Contains(err.Error(), "exactly one operation execution")) || repository.aggregate.StateRevision != revision || repository.aggregate.ActiveDispatch == nil {
		t.Fatalf("generic failure changed an active dispatch: aggregate=%+v err=%v", repository.aggregate, err)
	}
}

func TestRecordDriveFailureFactAtomicallyInvalidatesActiveDispatch(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	aggregate, err := controller.initialize(context.Background(), controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{
		Operation: runtimecontract.RuntimeOperation{ID: "write-1", Kind: runtimecontract.StepKindFileWrite, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"}, Parameters: runtimeFileWriteParameters("content")},
	}}}})
	if err != nil || sealed.ActiveDispatch == nil {
		t.Fatalf("seal aggregate=%+v err=%v", sealed, err)
	}

	failed, err := controller.recordDriveFailureFact(context.Background(), "ws-v2", "run-v2", runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassRuntimeContractMisalignment, Code: "runtime_drive_failed",
		Signature: "runtime-drive-failed", Message: "typed drive contract failure",
	})
	if err != nil {
		t.Fatal(err)
	}
	if failed.ActiveDispatch != nil || len(failed.CompletedDispatches) != 1 ||
		failed.CompletedDispatches[0].ID != sealed.ActiveDispatch.ID || failed.CompletedDispatches[0].State != DispatchStateInvalidated {
		t.Fatalf("drive failure did not atomically invalidate dispatch: %+v", failed)
	}
	if failed.Decision.State != runtimecontract.ConvergenceStateFailed || failed.Decision.Terminal == nil ||
		failed.Facts.Failure == nil || failed.Facts.Failure.Class != runtimecontract.FailureClassRuntimeContractMisalignment {
		t.Fatalf("drive failure did not atomically reduce SM-2: %+v", failed)
	}
	saves := repository.saves
	replayed, err := controller.recordDriveFailureFact(context.Background(), "ws-v2", "run-v2", runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassRuntimeContractMisalignment, Message: "duplicate drive failure",
	})
	if err != nil || repository.saves != saves || replayed.StateRevision != failed.StateRevision {
		t.Fatalf("duplicate terminal drive failure changed state: aggregate=%+v saves=%d want=%d err=%v", replayed, repository.saves, saves, err)
	}
}

func TestRecordDriveFailureFactAtomicallyInvalidatesActiveAssessmentDispatch(t *testing.T) {
	controller := prepareAssessmentController(t, runtimecontract.AssessmentCandidate{
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
		Disposition:         runtimecontract.AssessmentDispositionSatisfied,
		Items:               make([]runtimecontract.RuntimeAssessmentItemFact, 0),
		Summary:             "producer reports the current focus is satisfied",
	})
	repository, ok := controller.repository.(*controllerRepository)
	if !ok || repository == nil {
		t.Fatalf("assessment fixture repository = %T, want *controllerRepository", controller.repository)
	}
	sealed, err := controller.Load(context.Background(), "ws-v2", "run-v2")
	if err != nil || sealed.ActiveDispatch == nil || sealed.ActiveDispatch.Candidate.Assessment == nil {
		t.Fatalf("sealed assessment dispatch = %+v err=%v", sealed.ActiveDispatch, err)
	}
	dispatchID := sealed.ActiveDispatch.ID
	completedBefore := len(sealed.CompletedDispatches)

	failed, err := controller.recordDriveFailureFact(context.Background(), "ws-v2", "run-v2", runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassRuntimeContractMisalignment, Code: "runtime_drive_failed",
		Signature: "runtime-drive-failed/assessment", Message: "typed assessment drive contract failure",
	})
	if err != nil {
		t.Fatal(err)
	}
	if failed.ActiveDispatch != nil || len(failed.CompletedDispatches) != completedBefore+1 {
		t.Fatalf("assessment drive failure did not atomically close its active dispatch: %+v", failed)
	}
	invalidated := failed.CompletedDispatches[len(failed.CompletedDispatches)-1]
	if invalidated.ID != dispatchID || invalidated.State != DispatchStateInvalidated || invalidated.Candidate.Assessment == nil ||
		invalidated.AssessmentAdjudication != nil || invalidated.AssessmentAdjudicationHash != "" {
		t.Fatalf("invalidated assessment dispatch retained committed adjudication authority: %+v", invalidated)
	}
	if len(failed.Facts.Assessments) != 0 {
		t.Fatalf("invalidated assessment dispatch created an assessment fact: %+v", failed.Facts.Assessments)
	}
	if failed.Decision.State != runtimecontract.ConvergenceStateFailed || failed.Decision.Terminal == nil ||
		failed.Facts.Failure == nil || failed.Facts.Failure.Class != runtimecontract.FailureClassRuntimeContractMisalignment {
		t.Fatalf("assessment drive failure did not atomically reduce SM-2: %+v", failed)
	}
	if err := failed.Validate(); err != nil {
		t.Fatalf("invalidated assessment aggregate: %v", err)
	}

	saves := repository.saves
	replayed, err := controller.recordDriveFailureFact(context.Background(), "ws-v2", "run-v2", runtimecontract.FailureFact{
		Class: runtimecontract.FailureClassRuntimeContractMisalignment,
		Code:  "runtime_drive_failed", Signature: "runtime-drive-failed/assessment", Message: "duplicate assessment drive failure",
	})
	if err != nil || repository.saves != saves || replayed.StateRevision != failed.StateRevision || !reflect.DeepEqual(replayed, failed) {
		t.Fatalf("duplicate assessment drive failure mutated aggregate: aggregate=%+v saves=%d want=%d err=%v", replayed, repository.saves, saves, err)
	}
}

func TestRuntimeControllerRejectsAcceptedOwnerReceiptWithInconclusiveValidationEvidence(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	facts := validationQualityFacts(t)
	definition := controllerDefinition()
	definition.CapabilityContract = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, context.Background(), controller, facts, definition, nil)
	if _, err := beginAndAcceptCandidate(t, controller, aggregate, managedValidationCandidate("validate-zero-work")); err != nil {
		t.Fatal(err)
	}
	executor := &qualityOperationExecutor{owner: controller, evidence: runtimecontract.RuntimeOperationEvidence{
		Summary: "command completed", Quality: common.EvidenceQualityInconclusive, ZeroWork: true,
		EvidenceReason: "no matching validation checks", EvidenceTags: []string{"zero_work"},
		Validation: &runtimecontract.RuntimeValidationObservation{OutputPreview: "no tests to run"},
	}}
	progressed, err := controller.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err != nil {
		t.Fatal(err)
	}
	if executor.called != 1 || progressed.ActiveDispatch != nil || progressed.Decision.State != runtimecontract.ConvergenceStateNeedValidation ||
		progressed.Decision.Terminal != nil || progressed.Facts.Focus.ID != aggregate.Facts.Focus.ID {
		t.Fatalf("inconclusive validation did not return to same-focus validation repair: %+v calls=%d", progressed, executor.called)
	}
	if len(progressed.Facts.Evidence.Accepted) != 0 || len(progressed.Facts.Evidence.Rejected) != 1 || progressed.Facts.Failure == nil ||
		progressed.Facts.Failure.Class != runtimecontract.FailureClassCoverageAssessmentIncomplete ||
		progressed.Facts.Failure.Code != "validation_evidence_inconclusive" {
		t.Fatalf("inconclusive validation adjudication = evidence=%+v failure=%+v", progressed.Facts.Evidence, progressed.Facts.Failure)
	}
}

func TestRuntimeControllerRestartRejectsPersistedInconclusiveValidationReceiptWithoutReexecution(t *testing.T) {
	repository := &controllerRepository{}
	controller, _ := NewRuntimeController(repository)
	facts := validationQualityFacts(t)
	definition := controllerDefinition()
	definition.CapabilityContract = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, context.Background(), controller, facts, definition, nil)
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, managedValidationCandidate("validate-zero-work"))
	if err != nil {
		t.Fatal(err)
	}
	operationID := runtimeTestActiveOperationID(t, sealed, 0)
	claimed, err := controller.claimOperationExecution(context.Background(), "ws-v2", "run-v2", operationID)
	if err != nil {
		t.Fatal(err)
	}
	execution, ok := operationExecutionRecord(claimed.ActiveDispatch.OperationExecutions, operationID)
	if !ok {
		t.Fatal("claimed validation execution is missing")
	}
	receipt := runtimecontract.RuntimeOperationReceipt{
		ExecutionKey: execution.ExecutionKey, OperationID: operationID,
		Outcome: runtimecontract.RuntimeOperationOutcomeAccepted, ObservedEffectScope: runtimecontract.RuntimeEffectNone,
		Evidence: runtimecontract.RuntimeOperationEvidence{
			Summary: "command completed", Quality: common.EvidenceQualityInconclusive, ZeroWork: true,
			EvidenceReason: "no matching validation checks", Validation: &runtimecontract.RuntimeValidationObservation{OutputPreview: "no tests to run"},
		},
	}
	if _, _, err := controller.commitOperationReceipt(context.Background(), "ws-v2", "run-v2", sealed.ActiveDispatch.ID, execution.Fence, runtimecontract.RuntimeModuleShell, receipt); err != nil {
		t.Fatal(err)
	}

	restarted, _ := NewRuntimeController(repository)
	executor := &failIfExecutedOperationExecutor{}
	progressed, err := restarted.executeActiveDispatch(context.Background(), "ws-v2", "run-v2", executor)
	if err != nil {
		t.Fatal(err)
	}
	if executor.called || len(progressed.Facts.Evidence.Accepted) != 0 || len(progressed.Facts.Evidence.Rejected) != 1 ||
		progressed.Facts.Failure == nil || progressed.Facts.Failure.Code != "validation_evidence_inconclusive" {
		t.Fatalf("restart quality adjudication replayed or accepted weak evidence: %+v called=%v", progressed, executor.called)
	}
}

func TestRuntimeControllerExecutesManagedValidationWithSealedRecipeAfterResourceRefresh(t *testing.T) {
	aggregate := validationAggregate(t)
	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	sealed := sealCandidateForTest(t, repository, validationCandidate())
	if sealed.ActiveDispatch == nil || len(sealed.ActiveDispatch.ValidationRecipes) != 1 || sealed.ActiveDispatch.ValidationRecipes[0].ID != "test-managed-validation" {
		t.Fatalf("sealed recipe snapshot = %+v", sealed.ActiveDispatch)
	}
	operation := sealed.ActiveDispatch.Candidate.Validation.Operations[0].Operation
	sealedValidationScope, err := runtimeValidationScopeTargetRefs(*sealed.ActiveDispatch, operation)
	if err != nil {
		t.Fatalf("sealed validation scope: %v", err)
	}

	// Simulate a resource refresh between seal and a fresh-process recovery. The
	// current Shell inventory now exposes only a different recipe; it must not
	// change a dispatch that was already authorized and claimed under the
	// previous owner snapshot.
	refreshedPrerequisite := runtimeTestManagedValidationPrerequisite("operation-admissibility-shell-refreshed")
	refreshedInventory := runtimeTestManagedValidationInventory(refreshedPrerequisite.ID)
	refreshedInventory.ValidationSurfaces[0].Readiness = runtimecontract.RuntimeValidationSurfaceUnavailable
	refreshedInventory.ValidationSurfaces[0].ReadinessReason = "sealed recipe is no longer executable in the current owner snapshot"
	refreshedInventory.ValidationSurfaces[0].InputBindingRef = ""
	refreshedInventory.ValidationSurfaces[0].ProofApplicability = runtimecontract.RuntimeValidationProofNotDeclared
	refreshedInventory.ValidationSurfaces[0].ProofRequirementBindings = nil
	refreshedInventory.ValidationSurfaces[0].ProofRequirementPreparations = nil
	refreshedInventory.ValidationSurfaces[0].CheckRefs = nil
	refreshedInventory.ObservedRevision = "shell-policy-test-v2"
	refreshedInventory.ValidationRecipeRefs = runtimecontract.RuntimeSelectableValidationRecipeRefs(refreshedInventory.ValidationSurfaces)
	declaredRecipes := runtimecontract.RuntimeValidationRecipeDeclarationsFromEvidencePolicies(runtimeManagedValidationEvidencePolicies())
	for _, recipe := range declaredRecipes {
		for _, recipeRef := range refreshedInventory.ValidationRecipeRefs {
			if recipe.ID == recipeRef {
				refreshedInventory.ValidationRecipes = append(refreshedInventory.ValidationRecipes, recipe)
			}
		}
	}
	refreshedInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(refreshedInventory)
	refreshedObservation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: refreshedPrerequisite.ID, Kind: refreshedPrerequisite.Kind,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, ContentHash: refreshedInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: runtimecontract.RuntimeModuleShell,
			SubjectRef: runtimecontract.RuntimeModuleShell, Revision: refreshedInventory.ObservedRevision,
		}},
	}
	refreshedObservation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(refreshedObservation)
	repository.aggregate.Facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{refreshedPrerequisite}
	repository.aggregate.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{refreshedInventory}
	repository.aggregate.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{refreshedObservation}
	repository.aggregate.Facts.Resources.Manifest = &runtimecontract.WorkspaceManifest{
		Revision: "tree-after-seal", TargetRefs: []string{"mutable-current-only.go"},
	}

	restarted, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	executor := &sealedValidationRecipeExecutor{owner: restarted}
	if _, err := restarted.executeActiveDispatch(context.Background(), "ws-1", "run-1", executor); err != nil {
		t.Fatal(err)
	}
	if len(executor.requests) != 1 || len(executor.requests[0].ValidationRecipes) != 1 {
		t.Fatalf("execution recipes = %+v", executor.requests)
	}
	if !reflect.DeepEqual(executor.requests[0].ValidationScopeTargetRefs, sealedValidationScope) {
		t.Fatalf("execution rebuilt validation scope after restart: got=%v sealed=%v", executor.requests[0].ValidationScopeTargetRefs, sealedValidationScope)
	}
	got := executor.requests[0].ValidationRecipes[0]
	if got.ID != "test-managed-validation" || got.Command != "true" || len(got.Args) != 1 || got.Args[0] != "workorch-validation" {
		t.Fatalf("execution used refreshed inventory instead of sealed recipe: %+v", got)
	}
	completed := repository.aggregate
	var binding runtimecontract.RuntimeCWIReconciliationBindingRef
	for _, value := range completed.Facts.ReconciliationContract.Bindings {
		if value.BindingID == operation.BindingRefs[0] {
			binding = value
		}
	}
	scope, recipes := auditReconciliationValidationContext(completed, binding)
	if !reflect.DeepEqual(scope, sealedValidationScope) || !reflect.DeepEqual(recipes, executor.requests[0].ValidationRecipes) {
		t.Fatalf("reconciliation lost exact execution authority after refresh/restart: scope=%v recipes=%+v binding=%+v", scope, recipes, binding)
	}
	if scopeAgain, recipesAgain := auditReconciliationValidationContext(completed, binding); !reflect.DeepEqual(scope, scopeAgain) || !reflect.DeepEqual(recipes, recipesAgain) {
		t.Fatal("duplicate reconciliation changed the sealed context")
	}
	sourceScope, sourceRecipes, receiptHash := auditReconciliationValidationExecutionSource(completed, binding)
	if receiptHash == "" || !reflect.DeepEqual(sourceScope, scope) || !reflect.DeepEqual(sourceRecipes, recipes) {
		t.Fatal("accepted operation lost its grouped execution source")
	}
	assertReconciliationSourceScanMutations(t, completed, binding)
	for _, mutation := range []string{"receipt-missing", "receipt-rejected", "receipt-replaced", "scope-replaced", "same-receipt-changed-scope", "later-source"} {
		t.Run("execution-source/"+mutation, func(t *testing.T) {
			changed := completed.CloneRaw()
			use := &runtimecontract.RuntimeValidationExecutionUse{SourceReceiptHash: receiptHash, SourceScopeHash: runtimecontract.RuntimeValidationExecutionScopeHash(scope, recipes)}
			request := runtimecontract.RuntimeCWIReconciliationRequest{Bindings: []runtimecontract.RuntimeCWIReconciliationBindingRef{binding.Clone()}}
			batch := runtimecontract.RuntimeCWIReconciliationBatch{Observations: []runtimecontract.RuntimeCWIReconciliationObservation{{BindingID: binding.BindingID, ValidationExecution: use}}}
			switch mutation {
			case "receipt-missing":
				changed.OperationReceipts = nil
			case "receipt-rejected":
				for i := range changed.OperationReceipts {
					changed.OperationReceipts[i].Outcome = runtimecontract.RuntimeOperationOutcomeRejected
				}
			case "receipt-replaced":
				use.SourceReceiptHash = "another-receipt"
			case "scope-replaced":
				use.SourceScopeHash = "another-scope"
			case "same-receipt-changed-scope", "later-source":
				// A newer exact binding source cannot hide the original source
				// referenced by an already persisted history observation.
				later := changed.CompletedDispatches[len(changed.CompletedDispatches)-1]
				later.ValidationRecipes = runtimecontract.NormalizeRuntimeValidationRecipes(later.ValidationRecipes)
				later.ValidationRecipes[0].TimeoutMillis++
				if mutation == "later-source" {
					later.OperationExecutions = append([]runtimecontract.RuntimeOperationExecutionRecord(nil), later.OperationExecutions...)
					for i := range later.OperationExecutions {
						e := &later.OperationExecutions[i]
						r, found := runtimecontract.RuntimeOperationReceiptForExecutionKeyFence(changed.OperationReceipts, e.ExecutionKey, e.Fence)
						if !found {
							t.Fatal("missing fixture receipt")
						}
						r = r.Clone()
						r.Fence++
						e.Fence = r.Fence
						e.OwnerReceiptHash = runtimecontract.StableRuntimeOperationReceiptHash(r)
						changed.OperationReceipts = append(changed.OperationReceipts, r)
					}
				}
				later.DispatchAuthorityHash = runtimecontract.StableRuntimeDispatchAuthorityHash(sealedDispatchToRuntimeRecord(later))
				changed.CompletedDispatches = append(changed.CompletedDispatches, later)
			}
			changed.Reconciliation.Request, changed.Reconciliation.Batch = &request, &batch
			err := validateReconciliationExecutionSources(changed)
			if mutation == "later-source" {
				if err != nil {
					t.Fatalf("later source hid original receipt: %v", err)
				}
				changed.Reconciliation.Request, changed.Reconciliation.Batch = nil, nil
				changed.Reconciliation.History = []runtimecontract.RuntimeCWIReconciliationGeneration{{Request: request, Batch: &batch}}
				if err := validateReconciliationExecutionSources(changed); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("group source accepted a self-rehashed replacement")
			}
			changed.Reconciliation.Request, changed.Reconciliation.Batch = nil, nil
			changed.Reconciliation.History = []runtimecontract.RuntimeCWIReconciliationGeneration{{Request: request, Batch: &batch}}
			if validateReconciliationExecutionSources(changed) == nil {
				t.Fatal("historical group lost source validation")
			}
		})
	}
	for _, scenario := range []string{"other-run", "other-definition", "changed-dispatch-hash", "changed-native-mapping", "changed-recipe"} {
		t.Run("reconciliation/"+scenario, func(t *testing.T) {
			changed := completed
			changed.CompletedDispatches = append([]runtimecontract.RuntimeDispatchRecord(nil), completed.CompletedDispatches...)
			requested := binding.Clone()
			switch scenario {
			case "other-run":
				changed.Facts.RunID = "unrelated-run"
			case "other-definition":
				changed.Facts.DefinitionRevision = "superseded-definition"
			case "changed-dispatch-hash":
				for i := range changed.CompletedDispatches {
					changed.CompletedDispatches[i].DispatchAuthorityHash = "tampered"
				}
			case "changed-native-mapping":
				requested.ValidationCheckAttestations[0].NativeCheckRef = "unrelated-check"
			case "changed-recipe":
				requested.ValidationRecipeIDs = []string{"unsealed-recipe"}
			}
			if scope, recipes := auditReconciliationValidationContext(changed, requested); len(scope) != 0 || len(recipes) != 0 {
				t.Fatal("unmatched authority obtained a reconciliation context")
			}
		})
	}
	binding.BindingHash = "superseded-binding"
	if scope, recipes := auditReconciliationValidationContext(completed, binding); len(scope) != 0 || len(recipes) != 0 {
		t.Fatal("superseded binding borrowed a completed dispatch context")
	}
}

func beginAndAcceptCandidate(t *testing.T, controller *RuntimeController, aggregate RuntimeAggregate, candidate runtimecontract.RuntimeCandidate) (RuntimeAggregate, error) {
	t.Helper()
	if _, err := controller.BeginCandidateAttemptForTest(context.Background(), aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, 0, "stable-prefix"); err != nil {
		return RuntimeAggregate{}, err
	}
	if err := RecordFixtureCandidateFeasibilities(context.Background(), controller, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, 0, candidate); err != nil {
		return RuntimeAggregate{}, err
	}
	return controller.AcceptCandidateAttempt(context.Background(), aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, 0, candidate)
}

func multiOperationCandidate() runtimecontract.RuntimeCandidate {
	contentA := "a"
	contentB := "b"
	return runtimecontract.RuntimeCandidate{StateChange: &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{
		{Operation: runtimecontract.RuntimeOperation{ID: "write-b", Kind: "file/write", RequiredOperationRef: "write-b", DependsOn: []string{"write-a"}, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"b.txt"}, Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &contentB}}}},
		{Operation: runtimecontract.RuntimeOperation{ID: "write-a", Kind: "file/write", RequiredOperationRef: "write-a", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"a.txt"}, Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &contentA}}}},
	}}}
}

// multiOperationFixtureFacts gives the File owner an explicit bounded catalog
// for both fixture targets. A selector on the proof binding does not grant
// authority outside the owner catalog, so these tests must not inherit the
// generic target.txt inventory.
func multiOperationFixtureFacts(t *testing.T) runtimecontract.RuntimeFacts {
	t.Helper()
	facts := controllerFacts()
	facts.Focus.TargetRefs = []string{"a.txt", "b.txt"}
	if len(facts.Resources.OperationAdmissibilities) != 1 {
		t.Fatalf("multi-operation fixture requires one File catalog: %+v", facts.Resources.OperationAdmissibilities)
	}
	catalog := facts.Resources.OperationAdmissibilities[0].Normalized()
	catalog.TargetRefs = []string{"a.txt", "b.txt"}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	return facts
}

func multiOperationDependencyFixtureFacts(t *testing.T) runtimecontract.RuntimeFacts {
	t.Helper()
	facts := multiOperationFixtureFacts(t)
	sequence := runtimecontract.RuntimeCapabilityStateSnapshot{
		RequirementID: "file-sequence", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		CapabilityStateKind: "test_operation_sequence", SubjectRef: "workspace_deliverable",
		ObservedRevision: "file-sequence-v1", ContentHash: "file-sequence-content-v1",
		AcquisitionKey: "file-sequence-acquisition-v1", QueryReceiptRef: "file-sequence-receipt-v1",
		Disposition: runtimecontract.RuntimeCapabilityStateSequenceRequired,
		RequiredOperationSequence: []runtimecontract.RuntimeRequiredOperationVariant{
			{RequirementID: "write-a", Kind: runtimecontract.StepKindFileWrite, TargetRef: "a.txt"},
			{RequirementID: "write-b", Kind: runtimecontract.StepKindFileWrite, TargetRef: "b.txt", DependsOnRequirementIDs: []string{"write-a"}},
		},
	}
	sequence.SnapshotID = runtimecontract.StableRuntimeCapabilityStateSnapshotID(sequence)
	facts.Resources.CapabilityStates = append(facts.Resources.CapabilityStates, sequence)
	return facts
}

func runtimeTestActiveOperationIDForTarget(t *testing.T, aggregate RuntimeAggregate, target string) string {
	t.Helper()
	if aggregate.ActiveDispatch == nil {
		t.Fatal("fixture has no active dispatch")
	}
	for _, operation := range candidateRuntimeOperations(aggregate.ActiveDispatch.Candidate) {
		if reflect.DeepEqual(operation.TargetRefs, []string{target}) {
			return operation.ID
		}
	}
	t.Fatalf("fixture has no active operation for target %q: %+v", target, aggregate.ActiveDispatch.Candidate)
	return ""
}

func validationQualityFacts(t *testing.T) runtimecontract.RuntimeFacts {
	t.Helper()
	facts := runtimeFactsWithManagedValidationRecipe(controllerFacts())
	facts.Focus.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
	facts.Focus.AcceptedStepKinds = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
	facts.Capabilities = runtimecontract.RuntimeCapabilities{
		StateChangeKinds: []string{runtimecontract.StepKindFileWrite},
		ValidationKinds:  []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	return facts
}

func managedValidationCandidate(operationID string) runtimecontract.RuntimeCandidate {
	return runtimecontract.RuntimeCandidate{Validation: &runtimecontract.ValidationCandidate{Operations: []runtimecontract.ValidationOperation{{
		Operation: runtimecontract.RuntimeOperation{
			ID: operationID, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"}, TargetRefs: []string{"target.txt"},
			Parameters: runtimeManagedValidationParameters(),
		},
	}}}}
}

func TestInputCapacityFailurePersistsAndRecoversWithoutBudgetOrCredit(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := controller.initialize(ctx, controllerFacts(), controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	fact := runtimecontract.FailureFact{Class: runtimecontract.FailureClassInputCapacityExceeded, Code: "target_snapshot_capacity_exceeded", Signature: "target-snapshot-capacity/input.txt", Message: "size=262145 limit=262144 bytes", TargetRefs: []string{"input.txt"}}
	failed, err := controller.recordDriveFailureFact(ctx, "ws-v2", "run-v2", fact)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Decision.State != runtimecontract.ConvergenceStateFailed || failed.Decision.Terminal == nil || failed.Decision.Terminal.Code != fact.Code || !reflect.DeepEqual(failed.Facts.Failure, &fact) || failed.ActiveDispatch != nil || len(failed.OperationReceipts) != 0 || len(failed.CandidateAttempts) != 0 || !reflect.DeepEqual(initial.ExecutionBudget, failed.ExecutionBudget) {
		t.Fatal("capacity did not close without execution or spending")
	}
	for _, item := range failed.Facts.Coverage {
		if item.State == runtimecontract.RuntimeCoverageItemStateSatisfied {
			t.Fatal("capacity failure granted credit")
		}
	}
	raw, err := json.Marshal(repository.aggregate)
	if err != nil {
		t.Fatal(err)
	}
	var restored RuntimeAggregate
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if err = restored.Validate(); err != nil {
		t.Fatal(err)
	}
	repository.aggregate = &restored
	fresh, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := fresh.Load(ctx, "ws-v2", "run-v2")
	if err != nil {
		t.Fatal(err)
	}
	beforeSaves := repository.saves
	duplicate, err := fresh.recordDriveFailureFact(ctx, "ws-v2", "run-v2", fact)
	if err != nil || repository.saves != beforeSaves || duplicate.StateRevision != loaded.StateRevision || !reflect.DeepEqual(duplicate.Facts.Failure, loaded.Facts.Failure) || !reflect.DeepEqual(duplicate.ExecutionBudget, loaded.ExecutionBudget) {
		t.Fatal("duplicate capacity failure mutated terminal or budget", err)
	}
}

func auditReconciliationValidationContext(a RuntimeAggregate, b runtimecontract.RuntimeCWIReconciliationBindingRef) ([]string, []runtimecontract.RuntimeValidationRecipe) {
	s, r, _ := reconciliationValidationContext(a, b, false, "")
	return s, r
}
func auditReconciliationValidationExecutionSource(a RuntimeAggregate, b runtimecontract.RuntimeCWIReconciliationBindingRef) ([]string, []runtimecontract.RuntimeValidationRecipe, string) {
	return reconciliationValidationContext(a, b, true, "")
}
