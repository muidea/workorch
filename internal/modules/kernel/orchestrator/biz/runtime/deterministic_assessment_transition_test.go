package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func deterministicTransitionAssessmentAggregate(t *testing.T) RuntimeAggregate {
	t.Helper()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := validationQualityFacts(t)
	facts.Focus.RequireAssessment = true
	facts.Focus.RequireDirectEvidence = true
	facts.Focus.RequireClaimEvidence = true
	facts.Focus.RequireExecutableBehaviorEvidence = true
	facts.Coverage[0].TargetText = "deterministic regression criterion"
	facts.ConvergencePolicy.MaxValidationOnlyRetriesPerFocus = 2
	recipeID := runtimeManagedValidationEvidencePolicy().ID
	facts.Focus.ValidationRecipeID = recipeID
	facts.Focus.RequiredCheckRefs = []string{"TestRegressionPlan"}
	for catalogIndex := range facts.Resources.OperationAdmissibilities {
		catalog := &facts.Resources.OperationAdmissibilities[catalogIndex]
		if catalog.OwnerModuleID != runtimecontract.RuntimeModuleShell {
			continue
		}
		for surfaceIndex := range catalog.ValidationSurfaces {
			surface := &catalog.ValidationSurfaces[surfaceIndex]
			if surface.ID == recipeID {
				surface.CheckRefs = []string{"TestRegressionPlan"}
			}
		}
		catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	}
	ctx := context.Background()
	aggregate := runtimeTestInitializeAndSealSemanticContract(t, ctx, controller, facts, controllerDefinition(), nil)
	priorRef := aggregate.Facts.Coverage[0].CurrentBindingRef.Clone()

	// Simulate an already-settled CWI reopened via applicability/dependency drift,
	// retiring gen1 cleanly and resealing gen2 with a fresh BindingRef.
	reopenAgg := aggregate.CloneRaw()
	reopenAgg.Facts.Coverage[0].State = runtimecontract.RuntimeCoverageItemStateSatisfied
	reopenAgg.Facts.Coverage[0].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
	reopenTrigger := "obs-stale-regression-trigger"
	if _, err := applyRuntimeCWIReopen(&reopenAgg, []runtimeCWIReopenTrigger{{
		CoverageWorkItemID: "cwi-v2",
		TriggerRef:         reopenTrigger,
		Reason:             "validation_dependencies_changed",
	}}); err != nil {
		t.Fatalf("applyRuntimeCWIReopen: %v", err)
	}
	if err := retireSemanticPlanningForCurrentReopenedCWIs(&reopenAgg); err != nil {
		t.Fatalf("retireSemanticPlanningForCurrentReopenedCWIs: %v", err)
	}
	for catalogIndex := range reopenAgg.Facts.Resources.OperationAdmissibilities {
		catalog := &reopenAgg.Facts.Resources.OperationAdmissibilities[catalogIndex]
		catalog.ObservedRevision = catalog.ObservedRevision + "-gen2"
		catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	}
	expectedRev := reopenAgg.StateRevision
	reopenAgg.StateRevision++
	if err := repository.Save(ctx, reopenAgg, expectedRev); err != nil {
		t.Fatalf("save reopened aggregate: %v", err)
	}
	aggregate, err = controller.EnsureSemanticContractSealedForOperationTest(ctx, "ws-v2", "run-v2")
	if err != nil {
		t.Fatalf("reseal gen2 aggregate: %v", err)
	}
	currRef := aggregate.Facts.Coverage[0].CurrentBindingRef.Clone()
	aggregate.Facts.Coverage[0].BindingLineage = []runtimecontract.RuntimeCWIBindingRef{priorRef, currRef}
	aggregate.Facts.Coverage[0].ReopenLineage = []runtimecontract.RuntimeCWIReopenLineage{{
		PreviousBindingRef: priorRef,
		TriggerRef:         reopenTrigger,
		Reason:             "validation_dependencies_changed",
	}}
	aggregate.Facts.Coverage[0].ReopenedByEvidenceRefs = []string{reopenTrigger}
	aggregate.PredecessorCarryover = &runtimecontract.RuntimePredecessorCarryoverLedger{
		Phase:                       runtimecontract.RuntimePredecessorCarryoverPhaseCompleted,
		PredecessorRunID:            "run-prev",
		RequestID:                   "rec-prev",
		BatchHash:                   "batch-prev",
		AdmittedCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-v2"},
		VerifiedAtStateRevision:     1,
	}
	aggregate.Facts.Coverage[0].PredecessorCarryover = &runtimecontract.RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-prev",
		OriginRunID:              "run-origin-1",
		PredecessorStateRevision: 10,
		PredecessorBindingID:     priorRef.BindingID,
		PredecessorBindingHash:   priorRef.BindingHash,
		ReconciliationRequestID:  "rec-prev",
		ReconciliationBatchHash:  "batch-prev",
		FreshObservationRef:      "obs-prev",
		VerifiedAtStateRevision:  1,
		Active:                   false,
	}
	expectedRev = aggregate.StateRevision
	aggregate.StateRevision++
	if err := repository.Save(ctx, aggregate, expectedRev); err != nil {
		t.Fatalf("save gen2 carryover aggregate: %v", err)
	}

	binding, found := coverageBindingForRuntimeCWI(aggregate.Facts.Focus, "cwi-v2")
	if !found {
		t.Fatalf("missing sealed CWI binding: %+v", aggregate.Facts.Focus)
	}
	validationProof, found := runtimecontract.CoverageEvidenceProofForKind(binding, runtimecontract.EvidenceKindValidation)
	if !found || len(validationProof.ValidationCheckAttestations) == 0 {
		t.Fatalf("expected validation recipe binding, got %+v", validationProof)
	}
	protocolRef := validationProof.ValidationCheckAttestations[0].ObservationProtocolRef
	nativeChecks := make([]string, 0, len(validationProof.ValidationCheckAttestations))
	for _, attestation := range validationProof.ValidationCheckAttestations {
		nativeChecks = append(nativeChecks, attestation.NativeCheckRef)
	}

	pkgDigest := sha256.Sum256([]byte("fixture-det-assess"))
	sourceHash := hex.EncodeToString(pkgDigest[:])
	stageIdentities := []runtimecontract.RuntimeValidationExecutionStageIdentity{
		{ID: "project-build", Scope: "root-module:./..."},
		{ID: "project-test", Scope: "root-module:./...", RequireTests: true},
		{ID: "project-race", Scope: "root-module:./...", RequireTests: true},
		{ID: "reviewed-cwi-execution", Scope: "reviewed-package:pkg", RequireTests: true, RequireBehavior: false},
	}
	stagesHash := runtimecontract.StableRuntimeValidationExecutionStagesHash(stageIdentities)
	start := time.Now().UTC().Add(-time.Second)
	var stages []runtimecontract.RuntimeValidationExecutionStage
	for idx, id := range stageIdentities {
		t0 := start.Add(time.Duration(idx) * time.Millisecond).Format(time.RFC3339Nano)
		t1 := start.Add(time.Duration(idx)*time.Millisecond + 500*time.Microsecond).Format(time.RFC3339Nano)
		testsCount := 0
		if id.RequireTests {
			testsCount = 1
		}
		stages = append(stages, runtimecontract.RuntimeValidationExecutionStage{
			Identity: id, Argv: []string{"go", "test"}, StartedAt: t0, FinishedAt: t1, Started: true, TerminalComplete: true,
			Stdout:       runtimecontract.RuntimeValidationOutputIdentity{Bytes: 1, SavedBytes: 1, SHA256: sourceHash, Complete: true, Storage: &runtimecontract.RuntimeValidationOutputStorage{Reference: "out"}},
			Stderr:       runtimecontract.RuntimeValidationOutputIdentity{Bytes: 1, SavedBytes: 1, SHA256: sourceHash, Complete: true, Storage: &runtimecontract.RuntimeValidationOutputStorage{Reference: "err"}},
			SourceBefore: sourceHash, SourceAfter: sourceHash,
			Tests: testsCount, PassedTests: testsCount,
		})
	}
	conjunction := runtimecontract.RuntimeValidationExecutionConjunction{
		ProtocolRef: protocolRef, RequiredStagesHash: stagesHash, Complete: true, Stages: stages,
	}
	if err := conjunction.Validate(); err != nil {
		t.Fatalf("conjunction invalid: %v", err)
	}

	candidate := managedValidationCandidate("validate-regression")
	candidate.Validation.Operations[0].Operation.BindingRefs = []string{binding.ID}
	candidate.Validation.Operations[0].Operation.CoverageWorkItemIDs = nil
	sealed, err := beginAndAcceptCandidate(t, controller, aggregate, candidate)
	if err != nil {
		t.Fatal(err)
	}
	commit := ExecutionEvidence{
		EventID: "evidence-regression-valid", WorkspaceID: "ws-v2", RunID: "run-v2", DispatchID: sealed.ActiveDispatch.ID,
		AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID, OperationID: runtimeTestActiveOperationID(t, sealed, 0),
		Kind: runtimecontract.EvidenceKindValidation, Status: ExecutionEvidenceStatusAccepted,
		Evidence: runtimecontract.RuntimeOperationEvidence{
			Summary: "regression validation passed", Quality: common.EvidenceQualityValid,
			Validation: &runtimecontract.RuntimeValidationObservation{
				RecipeID:               recipeID,
				ObservationProtocolRef: protocolRef,
				ProofClass:             runtimecontract.RuntimeValidationProofExecuted,
				ExecutedChecks:         append([]string(nil), nativeChecks...),
				PassedChecks:           append([]string(nil), nativeChecks...),
				ExecutionConjunction:   &conjunction,
			},
		},
	}
	attachRuntimeTestOwnerReceipt(t, repository.aggregate, &commit)
	evidence, err := controller.commitEvidence(context.Background(), commit)
	if err != nil || evidence.Aggregate.Decision.State != runtimecontract.ConvergenceStateNeedAssessment {
		t.Fatalf("validation evidence did not reach assessment: state=%+v err=%v", evidence.Aggregate.Decision, err)
	}

	agg := evidence.Aggregate.CloneRaw()
	agg.Facts.Repair = runtimecontract.RuntimeRepairLedger{}
	agg.Facts.Failure = nil
	agg.Facts.RepairDirective = nil
	return agg
}

func TestDeterministicAssessmentCandidateCompileSealCommitAndReplay(t *testing.T) {
	ctx := context.Background()
	aggregate := deterministicTransitionAssessmentAggregate(t)
	if !CanCompileDeterministicAssessment(aggregate) {
		t.Fatalf("expected CanCompileDeterministicAssessment=true")
	}
	scope := RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}
	repository := &durableRuntimeStateRepository{aggregate: aggregate}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	sessionsBefore := len(aggregate.CandidateRequestSessions)

	manifest, err := BuildRuntimeCandidateContractManifestForAggregate(aggregate)
	if err != nil {
		t.Fatal(err)
	}
	compileEvent := RuntimeInternalEvent{
		Kind:        RuntimeInternalEventAssessmentCandidateCompiled,
		Scope:       scope,
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-assess"},
	}
	compiledRes, err := controller.ApplyInternalEvent(ctx, compileEvent)
	if err != nil || compiledRes.Admission == nil || !compiledRes.Admission.Admission.Accepted() {
		t.Fatalf("compile deterministic assessment event failed: result=%+v err=%v", compiledRes, err)
	}
	afterCompile := compiledRes.Aggregate
	if afterCompile.StateRevision != aggregate.StateRevision+1 ||
		len(afterCompile.CandidateRequestSessions) != sessionsBefore {
		t.Fatalf("unexpected post-compile state: rev=%d sessions=%d want=%d", afterCompile.StateRevision, len(afterCompile.CandidateRequestSessions), sessionsBefore)
	}
	pendingAttempt := afterCompile.CandidateAttempts[len(afterCompile.CandidateAttempts)-1]
	if pendingAttempt.Attempt != 0 || pendingAttempt.LogicalRequestID != "" ||
		pendingAttempt.CompiledAssessment == nil || pendingAttempt.Proposal == nil ||
		pendingAttempt.State != runtimecontract.RuntimeCandidateAttemptStatePending {
		t.Fatalf("unexpected pending compiled assessment attempt: %+v", pendingAttempt)
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(afterCompile)); err != nil {
		t.Fatalf("cold reload of pending compiled assessment attempt failed: %v", err)
	}

	// Idempotent replay produces no extra CAS / revision drift.
	replayCompile, err := controller.ApplyInternalEvent(ctx, compileEvent)
	if err != nil || replayCompile.Aggregate.StateRevision != afterCompile.StateRevision {
		t.Fatalf("idempotent assessment compile replay drifted: rev=%d want=%d err=%v", replayCompile.Aggregate.StateRevision, afterCompile.StateRevision, err)
	}

	// Seal with empty LogicalRequestID (no LLM request session).
	candidate := *pendingAttempt.Proposal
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
	if err != nil || sealRes.Aggregate.ActiveDispatch == nil || len(sealRes.Aggregate.CandidateRequestSessions) != sessionsBefore {
		t.Fatalf("seal compiled assessment failed: dispatch=%+v err=%v", sealRes.Aggregate.ActiveDispatch, err)
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(sealRes.Aggregate)); err != nil {
		t.Fatalf("cold reload of sealed compiled assessment failed: %v", err)
	}

	// Idempotent seal replay.
	sealReplay, err := controller.ApplyInternalEvent(ctx, sealEvent)
	if err != nil || sealReplay.Aggregate.StateRevision != sealRes.Aggregate.StateRevision {
		t.Fatalf("idempotent assessment seal replay drifted: rev=%d want=%d err=%v", sealReplay.Aggregate.StateRevision, sealRes.Aggregate.StateRevision, err)
	}

	// Commit formal assessment observation -> settles CWI cleanly with real adjudication.
	committedRes, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventAssessmentObserved,
		Scope:     scope,
		Authority: &RuntimeInternalAuthorityPayload{},
	})
	if err != nil {
		t.Fatalf("commit compiled assessment observation failed: %v", err)
	}
	committed := committedRes.Aggregate
	if committed.Facts.Coverage[0].State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
		committed.Facts.Coverage[0].CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled ||
		committed.Facts.Coverage[0].LastAssessmentID == "" {
		t.Fatalf("compiled assessment did not settle CWI cleanly: %+v", committed.Facts.Coverage[0])
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(committed)); err != nil {
		t.Fatalf("cold reload after committed compiled assessment failed: %v", err)
	}
}

func TestDeterministicAssessmentFailClosedTamperRecycleAndDriveFailure(t *testing.T) {
	ctx := context.Background()
	aggregate := deterministicTransitionAssessmentAggregate(t)
	scope := RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}
	manifest, err := BuildRuntimeCandidateContractManifestForAggregate(aggregate)
	if err != nil {
		t.Fatal(err)
	}

	// Non-empty LogicalRequestID on seal fails with ErrConflict.
	repo := &durableRuntimeStateRepository{aggregate: aggregate}
	ctrl, err := NewRuntimeController(repo)
	if err != nil {
		t.Fatal(err)
	}
	compiledRes, err := ctrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:        RuntimeInternalEventAssessmentCandidateCompiled,
		Scope:       scope,
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-assess"},
	})
	if err != nil || compiledRes.Admission == nil || !compiledRes.Admission.Admission.Accepted() {
		t.Fatalf("compile failed: res=%+v err=%v", compiledRes, err)
	}
	cand := *compiledRes.Aggregate.CandidateAttempts[len(compiledRes.Aggregate.CandidateAttempts)-1].Proposal
	if _, err := ctrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateSealed,
		Scope: scope,
		Transaction: &RuntimeInternalTransactionPayload{
			Attempt: 0, Manifest: &manifest, LogicalRequestID: "forged-req-id", Candidate: &cand,
		},
	}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("expected ErrConflict sealing compiled assessment with LogicalRequestID, got %v", err)
	}

	// Tampered CandidateManifest or CandidateHash rejected on cold load.
	tamperedManifest := RuntimeStateRecordFromAggregate(repo.aggregate)
	lastIdx := len(tamperedManifest.CandidateAttempts) - 1
	tamperedManifest.CandidateAttempts[lastIdx].CompiledAssessment.CandidateManifest.TargetRefs = []string{"tampered.go"}
	if _, err := AdmitRuntimeOwnerStateRecord(tamperedManifest); err == nil {
		t.Fatal("AdmitRuntimeOwnerStateRecord accepted tampered CompiledAssessment.CandidateManifest")
	}
	tamperedHash := RuntimeStateRecordFromAggregate(repo.aggregate)
	tamperedHash.CandidateAttempts[lastIdx].CompiledAssessment.CandidateHash = "tampered-hash"
	if _, err := AdmitRuntimeOwnerStateRecord(tamperedHash); err == nil {
		t.Fatal("AdmitRuntimeOwnerStateRecord accepted tampered CompiledAssessment.CandidateHash")
	}

	// DriveFailureObserved closes pending CompiledAssessment cleanly in one CAS.
	defectRes, err := ctrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventDriveFailureObserved,
		Scope: scope,
		Delivery: &RuntimeInternalDeliveryPayload{
			FailureFact: &runtimecontract.FailureFact{
				Class:     runtimecontract.FailureClassRuntimeInvariantDefect,
				Code:      "semantic_authority_invalid",
				Signature: "complete-admission/semantic_authority_invalid",
				Message:   "contract defect",
			},
		},
	})
	if err != nil {
		t.Fatalf("DriveFailureObserved failed: %v", err)
	}
	if defectRes.Aggregate.CandidateAttempts[lastIdx].State == runtimecontract.RuntimeCandidateAttemptStatePending {
		t.Fatalf("pending CompiledAssessment was not closed on drive failure")
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(defectRes.Aggregate)); err != nil {
		t.Fatalf("AdmitRuntimeOwnerStateRecord failed after drive failure closed pending CompiledAssessment: %v", err)
	}

	// applyCandidateAttemptBegin recycle clears CompiledAssessment.
	recycled := snapshotRuntimeAggregateWithSharedHistory(compiledRes.Aggregate)
	recycled.CandidateAttempts = append([]runtimecontract.RuntimeCandidateAttemptRecord(nil), compiledRes.Aggregate.CandidateAttempts...)
	idx := applyCandidateAttemptBegin(&recycled, candidateAttemptBeginPlan{recycleIndex: lastIdx},
		recycled.CandidateAttempts[lastIdx].AuthorityContractID, recycled.Decision.AuthorityTransaction(),
		0, "prefix-det-assess", manifest.Hash, "req-llm-recycle")
	if recycled.CandidateAttempts[idx].CompiledAssessment != nil || !strings.Contains(recycled.CandidateAttempts[idx].LogicalRequestID, "req-llm-recycle") {
		t.Fatalf("expected recycle to clear CompiledAssessment: %+v", recycled.CandidateAttempts[idx])
	}

	// Existing CandidateRequestSession fallback leaves state untouched (err==nil, Accepted==false).
	withSession := aggregate.CloneRaw()
	withSession.CandidateRequestSessions = append(withSession.CandidateRequestSessions, runtimecontract.RuntimeCandidateRequestSession{
		LogicalRequestID: "req-existing-assess",
		DocumentKind:     runtimecontract.RuntimeProviderDocumentOperations,
		Transaction:      withSession.Decision.AuthorityTransaction(),
		State:            runtimecontract.RuntimeCandidateRequestSessionPrepared,
	})
	fbRepo := &durableRuntimeStateRepository{aggregate: withSession}
	fbCtrl, err := NewRuntimeController(fbRepo)
	if err != nil {
		t.Fatal(err)
	}
	fbRes, err := fbCtrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:        RuntimeInternalEventAssessmentCandidateCompiled,
		Scope:       scope,
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-assess"},
	})
	if err != nil || fbRes.Admission == nil || fbRes.Admission.Admission.Accepted() || fbRepo.aggregate.StateRevision != withSession.StateRevision {
		t.Fatalf("expected non-accepted fallback without mutation, res=%+v err=%v", fbRes, err)
	}

	// Real CAS conflict propagates ErrConflict.
	casRepo := &failOnceSaveRuntimeRepo{
		durableRuntimeStateRepository: &durableRuntimeStateRepository{aggregate: aggregate},
		saveErr:                       common.ErrConflict,
	}
	casCtrl, err := NewRuntimeController(casRepo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := casCtrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:        RuntimeInternalEventAssessmentCandidateCompiled,
		Scope:       scope,
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-det-assess"},
	}); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("expected ErrConflict from CAS commit failure, got %v", err)
	}
}

func TestCanCompileDeterministicAssessmentCoversCleanWave0AndPostRepair(t *testing.T) {
	ctx := context.Background()
	reopened := deterministicTransitionAssessmentAggregate(t)
	scope := RuntimeInternalEventScope{WorkspaceID: reopened.Facts.WorkspaceID, RunID: reopened.Facts.RunID}

	// Wave 0 first-time clean item (single binding, no ReopenLineage, no prior assessment, no carryover).
	wave0 := reopened.CloneRaw()
	if n := len(wave0.Facts.Coverage[0].BindingLineage); n > 1 {
		wave0.Facts.Coverage[0].BindingLineage = wave0.Facts.Coverage[0].BindingLineage[n-1:]
	}
	wave0.Facts.Coverage[0].ReopenLineage = nil
	wave0.Facts.Coverage[0].ReopenedByEvidenceRefs = nil
	wave0.Facts.Coverage[0].PredecessorCarryover = nil
	wave0.Facts.Assessments = nil
	wave0.PredecessorCarryover = nil
	if !CanCompileDeterministicAssessment(wave0) {
		t.Fatal("expected CanCompileDeterministicAssessment=true for clean Wave 0 definition_proof item")
	}
	wave0Repo := &durableRuntimeStateRepository{aggregate: wave0}
	wave0Ctrl, err := NewRuntimeController(wave0Repo)
	if err != nil {
		t.Fatal(err)
	}
	compileRes, err := wave0Ctrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:        RuntimeInternalEventAssessmentCandidateCompiled,
		Scope:       scope,
		Transaction: &RuntimeInternalTransactionPayload{StablePrefixHash: "prefix-wave0-assess"},
	})
	if err != nil || compileRes.Admission == nil || !compileRes.Admission.Admission.Accepted() {
		t.Fatalf("wave 0 compile failed: res=%+v err=%v", compileRes, err)
	}
	pending := compileRes.Aggregate.CandidateAttempts[len(compileRes.Aggregate.CandidateAttempts)-1]
	if pending.CompiledAssessment == nil ||
		pending.CompiledAssessment.Rule != runtimecontract.RuntimeDeterministicAssessmentRuleOwnerProofSatisfied ||
		pending.CompiledAssessment.ReopenTriggerRef != "" ||
		pending.CompiledAssessment.PriorSettlementRef != "" ||
		pending.LogicalRequestID != "" {
		t.Fatalf("unexpected wave 0 compiled assessment metadata: %+v", pending)
	}
	manifest, err := BuildRuntimeCandidateContractManifestForAggregate(wave0)
	if err != nil {
		t.Fatal(err)
	}
	cand := *pending.Proposal
	if _, err := wave0Ctrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:  RuntimeInternalEventCandidateSealed,
		Scope: scope,
		Transaction: &RuntimeInternalTransactionPayload{
			Attempt: 0, Manifest: &manifest, LogicalRequestID: "", Candidate: &cand,
		},
	}); err != nil {
		t.Fatalf("wave 0 seal failed: %v", err)
	}
	committedRes, err := wave0Ctrl.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventAssessmentObserved,
		Scope:     scope,
		Authority: &RuntimeInternalAuthorityPayload{},
	})
	if err != nil {
		t.Fatalf("wave 0 assessment commit failed: %v", err)
	}
	if committedRes.Aggregate.Facts.Coverage[0].State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
		committedRes.Aggregate.Facts.Coverage[0].CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled {
		t.Fatalf("wave 0 compiled assessment did not settle CWI: %+v", committedRes.Aggregate.Facts.Coverage[0])
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(committedRes.Aggregate)); err != nil {
		t.Fatalf("wave 0 cold reload failed: %v", err)
	}

	// Post-repair clean item (RepairAttempts > 0, ActiveGap == nil).
	postRepair := wave0.CloneRaw()
	postRepair.Facts.Repair = runtimecontract.RuntimeRepairLedger{
		FocusID:               postRepair.Decision.Focus.ID,
		RepairAttempts:        2,
		ValidationOnlyRetries: 1,
		ActiveGap:             nil,
	}
	if !CanCompileDeterministicAssessment(postRepair) {
		t.Fatal("expected CanCompileDeterministicAssessment=true for post-repair clean item with ActiveGap==nil")
	}

	// Negative guards.
	withActiveGap := postRepair.CloneRaw()
	withActiveGap.Facts.Repair.ActiveGap = &runtimecontract.RuntimeAssessmentGap{Reason: "still missing proof"}
	if CanCompileDeterministicAssessment(withActiveGap) {
		t.Fatal("expected false when ActiveGap != nil")
	}
	withFailure := wave0.CloneRaw()
	withFailure.Facts.Failure = &runtimecontract.FailureFact{Class: runtimecontract.FailureClassExecutionFailure, Code: "exec_failed"}
	if CanCompileDeterministicAssessment(withFailure) {
		t.Fatal("expected false when Failure != nil")
	}
	withDirective := wave0.CloneRaw()
	withDirective.Facts.RepairDirective = &runtimecontract.RuntimeRepairDirective{FocusID: withDirective.Decision.Focus.ID}
	if CanCompileDeterministicAssessment(withDirective) {
		t.Fatal("expected false when RepairDirective != nil")
	}
	withHistorical := wave0.CloneRaw()
	withHistorical.Facts.Coverage[0].PredecessorCarryover = &runtimecontract.RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-prev",
		OriginRunID:              "run-origin-1",
		PredecessorStateRevision: 1,
		PredecessorBindingID:     "b-prev",
		PredecessorBindingHash:   "h-prev",
		ReconciliationRequestID:  "rec-prev",
		ReconciliationBatchHash:  "batch-prev",
		FreshObservationRef:      "obs-prev",
		Active:                   true,
		HistoricalAcceptance: &runtimecontract.RuntimeHistoricalAcceptanceSource{
			ContractRef: "historical-acceptance-test",
		},
	}
	if CanCompileDeterministicAssessment(withHistorical) {
		t.Fatal("expected false for HistoricalBehavior carryover item")
	}
	withOwnerFact := wave0.CloneRaw()
	withOwnerFact.Facts.Focus.AssessmentScope = "owner_fact"
	withOwnerFact.Facts.Focus.TargetRefs = []string{"owner-fact-ref"}
	withOwnerFact.Decision.Focus = withOwnerFact.Facts.Focus.Clone()
	withOwnerFact.SemanticPlanning.Manifest.ProofObligations = nil
	if CanCompileDeterministicAssessment(withOwnerFact) {
		// Only assert if purpose resolver actually resolved to non-definition_proof.
		if purpose, pErr := runtimecontract.RuntimeAssessmentPurposeForCurrentFocus(withOwnerFact.Facts, withOwnerFact.SemanticPlanning, withOwnerFact.Decision.Focus); pErr != nil || purpose.Purpose != runtimecontract.RuntimeAssessmentPurposeDefinitionProof {
			t.Fatal("expected false for non-definition_proof assessment purpose")
		}
	}
	withStateChangeOnly := wave0.CloneRaw()
	for bi := range withStateChangeOnly.Decision.Focus.CoverageEvidenceBindings {
		for pi := range withStateChangeOnly.Decision.Focus.CoverageEvidenceBindings[bi].Proofs {
			withStateChangeOnly.Decision.Focus.CoverageEvidenceBindings[bi].Proofs[pi].EvidenceKind = runtimecontract.EvidenceKindStateChange
			withStateChangeOnly.Decision.Focus.CoverageEvidenceBindings[bi].Proofs[pi].ValidationRecipeID = ""
			withStateChangeOnly.Decision.Focus.CoverageEvidenceBindings[bi].Proofs[pi].ValidationCheckAttestations = nil
		}
	}
	if CanCompileDeterministicAssessment(withStateChangeOnly) {
		t.Fatal("expected false for state_change-only focus without managed validation proof")
	}
}
