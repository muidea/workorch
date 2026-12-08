package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func deterministicTransitionValidationAggregate(t *testing.T) RuntimeAggregate {
	t.Helper()
	return validationOnlyAggregateWithPreparation(t, nil)
}

func TestDeterministicValidationCandidateCompileFeasibilitySealAndReplay(t *testing.T) {
	ctx := context.Background()
	aggregate := deterministicTransitionValidationAggregate(t)
	scope := RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}
	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}

	manifest, err := BuildRuntimeCandidateContractManifestForAggregate(aggregate)
	if err != nil {
		t.Fatal(err)
	}
	compileEvent := RuntimeInternalEvent{
		Kind:        RuntimeInternalEventValidationCandidateCompiled,
		Scope:       scope,
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-val"},
	}
	compiledResult, err := controller.ApplyInternalEvent(ctx, compileEvent)
	if err != nil || compiledResult.Admission == nil || !compiledResult.Admission.Admission.Accepted() {
		t.Fatalf("compile deterministic validation event failed: result=%+v err=%v", compiledResult, err)
	}
	afterCompile := compiledResult.Aggregate
	if afterCompile.StateRevision != aggregate.StateRevision+1 ||
		len(afterCompile.CandidateRequestSessions) != 0 ||
		len(afterCompile.CandidateAttempts) != 1 {
		t.Fatalf("unexpected post-compile state: rev=%d sessions=%d attempts=%d", afterCompile.StateRevision, len(afterCompile.CandidateRequestSessions), len(afterCompile.CandidateAttempts))
	}
	pendingAttempt := afterCompile.CandidateAttempts[0]
	if pendingAttempt.Attempt != 0 || pendingAttempt.LogicalRequestID != "" ||
		pendingAttempt.CompiledValidation == nil || pendingAttempt.Proposal == nil ||
		pendingAttempt.State != runtimecontract.RuntimeCandidateAttemptStatePending {
		t.Fatalf("unexpected pending compiled validation attempt: %+v", pendingAttempt)
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(afterCompile)); err != nil {
		t.Fatalf("cold reload of pending compiled attempt failed: %v", err)
	}

	// Idempotent replay produces no extra CAS / revision drift.
	replayCompile, err := controller.ApplyInternalEvent(ctx, compileEvent)
	if err != nil || replayCompile.Aggregate.StateRevision != afterCompile.StateRevision {
		t.Fatalf("idempotent compile replay drifted: rev=%d want=%d err=%v", replayCompile.Aggregate.StateRevision, afterCompile.StateRevision, err)
	}

	candidate := *pendingAttempt.Proposal
	inventory := afterCompile.Facts.Resources.OperationAdmissibilities[0]
	opID := candidate.Validation.Operations[0].Operation.ID
	feasibilityEvent := RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateFeasibilityObserved,
		Scope: scope,
		Transaction: &RuntimeInternalTransactionPayload{
			Attempt: 0,
			CandidateFeasibilities: []runtimecontract.RuntimeCandidateFeasibilityRecord{{
				OperationID:             opID,
				AdmissibilitySnapshotID: inventory.SnapshotID,
				AcquisitionBinding:      inventory.AcquisitionBinding,
				CandidateManifestHash:   manifest.Hash,
				Observation:             &runtimecontract.RuntimeOwnerFeasibilityObservation{Outcome: runtimecontract.RuntimeOwnerFeasibilityFeasible},
			}},
		},
	}
	feasRes, err := controller.ApplyInternalEvent(ctx, feasibilityEvent)
	if err != nil || len(feasRes.Aggregate.CandidateAttempts[0].Feasibilities) != 1 {
		t.Fatalf("record compiled feasibility failed: %+v err=%v", feasRes, err)
	}

	sealEvent := RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateSealed,
		Scope: scope,
		Transaction: &RuntimeInternalTransactionPayload{
			Attempt:          0,
			Manifest:         &manifest,
			LogicalRequestID: "",
			Candidate:        &candidate,
		},
	}
	sealRes, err := controller.ApplyInternalEvent(ctx, sealEvent)
	if err != nil || sealRes.Aggregate.ActiveDispatch == nil || len(sealRes.Aggregate.CandidateRequestSessions) != 0 {
		t.Fatalf("seal compiled validation candidate failed: dispatch=%+v sessions=%d err=%v", sealRes.Aggregate.ActiveDispatch, len(sealRes.Aggregate.CandidateRequestSessions), err)
	}
	if len(sealRes.Aggregate.ActiveDispatch.ValidationRecipes) != 1 ||
		sealRes.Aggregate.ActiveDispatch.ValidationRecipes[0].ID != pendingAttempt.CompiledValidation.ValidationRecipeID {
		t.Fatalf("sealed dispatch lost ValidationRecipeID: %+v", sealRes.Aggregate.ActiveDispatch.ValidationRecipes)
	}

	// Idempotent seal replay.
	sealReplay, err := controller.ApplyInternalEvent(ctx, sealEvent)
	if err != nil || sealReplay.Aggregate.StateRevision != sealRes.Aggregate.StateRevision {
		t.Fatalf("idempotent seal replay drifted: rev=%d want=%d err=%v", sealReplay.Aggregate.StateRevision, sealRes.Aggregate.StateRevision, err)
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(sealRes.Aggregate)); err != nil {
		t.Fatalf("cold reload of accepted compiled attempt failed: %v", err)
	}
}

func TestDeterministicValidationFailClosedTamperAndIdentity(t *testing.T) {
	ctx := context.Background()
	aggregate := deterministicTransitionValidationAggregate(t)
	scope := RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}
	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := BuildRuntimeCandidateContractManifestForAggregate(aggregate)
	if err != nil {
		t.Fatal(err)
	}

	compiledRes, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:        RuntimeInternalEventValidationCandidateCompiled,
		Scope:       scope,
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-val"},
	})
	if err != nil {
		t.Fatal(err)
	}
	candidate := *compiledRes.Aggregate.CandidateAttempts[0].Proposal
	inventory := compiledRes.Aggregate.Facts.Resources.OperationAdmissibilities[0]
	opID := candidate.Validation.Operations[0].Operation.ID
	_, err = controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateFeasibilityObserved,
		Scope: scope,
		Transaction: &RuntimeInternalTransactionPayload{
			Attempt: 0,
			CandidateFeasibilities: []runtimecontract.RuntimeCandidateFeasibilityRecord{{
				OperationID: opID, AdmissibilitySnapshotID: inventory.SnapshotID,
				AcquisitionBinding: inventory.AcquisitionBinding, CandidateManifestHash: manifest.Hash,
				Observation: &runtimecontract.RuntimeOwnerFeasibilityObservation{Outcome: runtimecontract.RuntimeOwnerFeasibilityFeasible},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Sealing a compiled attempt with non-empty LogicalRequestID must fail with ErrConflict.
	if _, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateSealed,
		Scope: scope,
		Transaction: &RuntimeInternalTransactionPayload{
			Attempt: 0, Manifest: &manifest, LogicalRequestID: "forged-req-id", Candidate: &candidate,
		},
	}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("expected ErrConflict sealing compiled attempt with non-empty LogicalRequestID, got %v", err)
	}

	// Tampered CandidateManifest or CandidateHash must be rejected on cold load.
	tamperedManifestRecord := RuntimeStateRecordFromAggregate(repository.aggregate)
	tamperedManifestRecord.CandidateAttempts[0].CompiledValidation.CandidateManifest.TargetRefs = []string{"tampered.go"}
	if _, err := AdmitRuntimeOwnerStateRecord(tamperedManifestRecord); err == nil {
		t.Fatal("AdmitRuntimeOwnerStateRecord accepted tampered CompiledValidation.CandidateManifest")
	}

	tamperedHashRecord := RuntimeStateRecordFromAggregate(repository.aggregate)
	tamperedHashRecord.CandidateAttempts[0].CompiledValidation.CandidateHash = "tampered-hash"
	if _, err := AdmitRuntimeOwnerStateRecord(tamperedHashRecord); err == nil {
		t.Fatal("AdmitRuntimeOwnerStateRecord accepted tampered CompiledValidation.CandidateHash")
	}

	// Stale feasibility invalidation on a fresh pending compiled attempt keeps
	// cold reload valid, and recycling for an ordinary LLM session clears CompiledValidation.
	staleRepo := &durableRuntimeStateRepository{aggregate: aggregate}
	staleCtrl, err := NewRuntimeController(staleRepo)
	if err != nil {
		t.Fatal(err)
	}
	staleCompileRes, err := staleCtrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:        RuntimeInternalEventValidationCandidateCompiled,
		Scope:       scope,
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-val"},
	})
	if err != nil {
		t.Fatal(err)
	}
	staleCandidate := *staleCompileRes.Aggregate.CandidateAttempts[0].Proposal
	staleOpID := staleCandidate.Validation.Operations[0].Operation.ID
	prereqObs, obsFound := runtimecontract.RuntimePrerequisiteObservationForID(staleCompileRes.Aggregate.Facts.Resources.PrerequisiteObservations, inventory.PrerequisiteID)
	if !obsFound || len(prereqObs.Dependencies) == 0 {
		t.Fatalf("missing current prerequisite observation %q", inventory.PrerequisiteID)
	}
	dep := prereqObs.Dependencies[0]
	staleRes, err := staleCtrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateFeasibilityObserved,
		Scope: scope,
		Transaction: &RuntimeInternalTransactionPayload{
			Attempt: 0,
			CandidateFeasibilities: []runtimecontract.RuntimeCandidateFeasibilityRecord{{
				OperationID: staleOpID, AdmissibilitySnapshotID: inventory.SnapshotID,
				AcquisitionBinding: inventory.AcquisitionBinding, CandidateManifestHash: manifest.Hash,
				Observation: &runtimecontract.RuntimeOwnerFeasibilityObservation{
					Outcome: runtimecontract.RuntimeOwnerFeasibilityStale,
					Stale: &runtimecontract.RuntimePrerequisiteStale{
						PrerequisiteID:   inventory.PrerequisiteID,
						ObservationID:    prereqObs.ObservationID,
						Domain:           dep.Domain,
						OwnerModuleID:    dep.OwnerModuleID,
						SubjectRef:       dep.SubjectRef,
						ExpectedRevision: dep.Revision,
						ObservedRevision: dep.Revision + "-new",
						Reason:           "stale validation catalog",
					},
				},
			}},
		},
	})
	if err != nil || staleRes.Aggregate.CandidateAttempts[0].State != runtimecontract.RuntimeCandidateAttemptStateInvalidated {
		t.Fatalf("expected stale invalidation on compiled attempt: %v", err)
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(staleRes.Aggregate)); err != nil {
		t.Fatalf("cold reload of invalidated compiled attempt failed: %v", err)
	}

	// Empty LogicalRequestID on an ordinary LLM attempt must fail with ErrInvalidArgument when sealing.
	recycled := snapshotRuntimeAggregateWithSharedHistory(staleRes.Aggregate)
	recycled.CandidateAttempts = append([]runtimecontract.RuntimeCandidateAttemptRecord(nil), staleRes.Aggregate.CandidateAttempts...)
	idx := applyCandidateAttemptBegin(&recycled, candidateAttemptBeginPlan{recycleIndex: 0},
		recycled.CandidateAttempts[0].AuthorityContractID, recycled.Decision.AuthorityTransaction(),
		0, "prefix-det-val", manifest.Hash, "req-llm-1")
	if recycled.CandidateAttempts[idx].CompiledValidation != nil || !strings.Contains(recycled.CandidateAttempts[idx].LogicalRequestID, "req-llm-1") {
		t.Fatalf("expected applyCandidateAttemptBegin recycle to clear CompiledValidation: %+v", recycled.CandidateAttempts[idx])
	}
	llmRepo := &durableRuntimeStateRepository{aggregate: aggregate}
	llmCtrl, err := NewRuntimeController(llmRepo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := llmCtrl.BeginCandidateAttemptForTest(ctx, scope.WorkspaceID, scope.RunID, 0, "prefix-llm"); err != nil {
		t.Fatal(err)
	}
	if err := RecordFixtureCandidateFeasibilities(ctx, llmCtrl, scope.WorkspaceID, scope.RunID, 0, candidate); err != nil {
		t.Fatal(err)
	}
	if _, err := llmCtrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateSealed,
		Scope: scope,
		Transaction: &RuntimeInternalTransactionPayload{
			Attempt: 0, Manifest: &manifest, LogicalRequestID: "", Candidate: &candidate,
		},
	}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument sealing non-compiled attempt with empty LogicalRequestID, got %v", err)
	}

	// Non-LLM compiled attempts must never carry rule-selected wire/schema
	// diagnostics, while contract failures without WireRule remain valid.
	failedAgg := afterCompileForDiagnosticTest(t, aggregate)
	if err := closeCandidateAttempt(&failedAgg, 0, 0, runtimecontract.RuntimeCandidateFailure{
		Class:     runtimecontract.RuntimeCandidateFailureClassContract,
		Code:      "candidate_owner_constraint_nonconformant",
		Signature: "candidate-owner-constraint-nonconformant",
		Reason:    "owner constraint mismatch",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			OperationID: "op-1",
			Path:        "$.operations[0].parameters[name=recipeId]",
		},
	}); err != nil {
		t.Fatal(err)
	}
	failedCompiled := RuntimeStateRecordFromAggregate(failedAgg)
	if _, err := AdmitRuntimeOwnerStateRecord(failedCompiled); err != nil {
		t.Fatalf("compiled attempt with non-wire contract failure rejected: %v", err)
	}
	forgedWireRule := failedCompiled.Clone()
	forgedWireRule.CandidateAttempts[0].Failure.Diagnostic.WireRule = &runtimecontract.RuntimeCandidateWireRuleIdentity{
		WireContractHash: "wire-hash",
		OperationIndex:   0,
		OperationKind:    runtimecontract.RuntimeBlockKindManagedValidationSession,
	}
	if _, err := AdmitRuntimeOwnerStateRecord(forgedWireRule); err == nil {
		t.Fatal("AdmitRuntimeOwnerStateRecord accepted compiled attempt with WireRule diagnostic")
	}
	forgedSchemaWire := failedCompiled.Clone()
	forgedSchemaWire.CandidateAttempts[0].Failure.Class = runtimecontract.RuntimeCandidateFailureClassSchema
	forgedSchemaWire.CandidateAttempts[0].Failure.Diagnostic.Path = "$.operations[0].targetRefs"
	if _, err := AdmitRuntimeOwnerStateRecord(forgedSchemaWire); err == nil {
		t.Fatal("AdmitRuntimeOwnerStateRecord accepted compiled attempt with schema wire diagnostic")
	}
}

func afterCompileForDiagnosticTest(t *testing.T, aggregate RuntimeAggregate) RuntimeAggregate {
	t.Helper()
	repo := &durableRuntimeStateRepository{aggregate: aggregate}
	ctrl, err := NewRuntimeController(repo)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ctrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
		Kind:        RuntimeInternalEventValidationCandidateCompiled,
		Scope:       RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-val"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return res.Aggregate
}

type failOnceSaveRuntimeRepo struct {
	*durableRuntimeStateRepository
	saveErr error
	saves   int
}

func (r *failOnceSaveRuntimeRepo) Save(ctx context.Context, aggregate RuntimeAggregate, expectedRevision uint64) error {
	r.saves++
	if r.saves == 1 && r.saveErr != nil {
		return r.saveErr
	}
	return r.durableRuntimeStateRepository.Save(ctx, aggregate, expectedRevision)
}

func TestDeterministicValidationCompileFallbackVsCASConflict(t *testing.T) {
	ctx := context.Background()
	scopeFrom := func(agg RuntimeAggregate) RuntimeInternalEvent {
		return RuntimeInternalEvent{
			Kind:        RuntimeInternalEventValidationCandidateCompiled,
			Scope:       RuntimeInternalEventScope{WorkspaceID: agg.Facts.WorkspaceID, RunID: agg.Facts.RunID},
			Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-val"},
		}
	}

	// Non-qualifying (existing operations CandidateRequestSession) returns
	// err == nil with unaccepted Admission and zero aggregate mutation.
	aggWithSession := deterministicTransitionValidationAggregate(t)
	tx := aggWithSession.Decision.AuthorityTransaction()
	aggWithSession.CandidateRequestSessions = []runtimecontract.RuntimeCandidateRequestSession{{
		LogicalRequestID: "req-existing",
		DocumentKind:     runtimecontract.RuntimeProviderDocumentOperations,
		Transaction:      tx,
		State:            runtimecontract.RuntimeCandidateRequestSessionPrepared,
	}}
	fallbackRepo := &durableRuntimeStateRepository{aggregate: aggWithSession}
	fallbackCtrl, err := NewRuntimeController(fallbackRepo)
	if err != nil {
		t.Fatal(err)
	}
	fallbackRes, err := fallbackCtrl.ApplyInternalEvent(ctx, scopeFrom(aggWithSession))
	if err != nil {
		t.Fatalf("expected nil error on non-qualifying compile fallback, got %v", err)
	}
	if fallbackRes.Admission == nil || fallbackRes.Admission.Admission.Accepted() {
		t.Fatalf("expected non-accepted admission on fallback, got %+v", fallbackRes.Admission)
	}
	if fallbackRepo.aggregate.StateRevision != aggWithSession.StateRevision || len(fallbackRepo.aggregate.CandidateAttempts) != 0 {
		t.Fatalf("fallback mutated aggregate: rev=%d attempts=%d", fallbackRepo.aggregate.StateRevision, len(fallbackRepo.aggregate.CandidateAttempts))
	}

	// Non-qualifying authority (allowed operation variants present on validation proof)
	// returns err == nil, Admission.Accepted() == false without touching state.
	ambiguous := deterministicTransitionValidationAggregate(t)
	ambiguous.Decision.Focus.CoverageEvidenceBindings[0].Proofs[0].AllowedOperationVariants = []runtimecontract.RuntimeOperationVariantRef{{
		Kind:      runtimecontract.RuntimeBlockKindManagedValidationSession,
		VariantID: "variant-1",
	}}
	ambiguous.Decision.Focus.CoverageEvidenceBindings[0].Hash = runtimecontract.StableCoverageEvidenceBindingHash(ambiguous.Decision.Focus.CoverageEvidenceBindings[0])
	ambiguousRepo := &durableRuntimeStateRepository{aggregate: ambiguous}
	ambiguousCtrl, err := NewRuntimeController(ambiguousRepo)
	if err != nil {
		t.Fatal(err)
	}
	ambiguousRes, err := ambiguousCtrl.ApplyInternalEvent(ctx, scopeFrom(ambiguous))
	if err != nil {
		t.Fatalf("expected nil error when not deterministically compilable, got %v", err)
	}
	if ambiguousRes.Admission == nil || ambiguousRes.Admission.Admission.Accepted() {
		t.Fatalf("expected non-accepted admission when not compilable, got %+v", ambiguousRes.Admission)
	}
	if ambiguousRepo.aggregate.StateRevision != ambiguous.StateRevision || len(ambiguousRepo.aggregate.CandidateAttempts) != 0 {
		t.Fatalf("non-qualifying compile fallback mutated aggregate: rev=%d attempts=%d", ambiguousRepo.aggregate.StateRevision, len(ambiguousRepo.aggregate.CandidateAttempts))
	}

	// Real CAS conflict during Commit must propagate common.ErrConflict.
	casAgg := deterministicTransitionValidationAggregate(t)
	casRepo := &failOnceSaveRuntimeRepo{
		durableRuntimeStateRepository: &durableRuntimeStateRepository{aggregate: casAgg},
		saveErr:                       common.ErrConflict,
	}
	casCtrl, err := NewRuntimeController(casRepo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := casCtrl.ApplyInternalEvent(ctx, scopeFrom(casAgg)); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("expected ErrConflict from CAS commit failure, got %v", err)
	}
}
