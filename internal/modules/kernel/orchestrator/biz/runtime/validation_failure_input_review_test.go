package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/semanticplan"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func runtimeFailureReviewReportForTest(m rc.RuntimeSemanticPlanManifest, b rc.RuntimeValidationProofRequirementBinding, conclusion string) *rc.RuntimeValidationInputReview {
	r := &rc.RuntimeValidationInputReview{SubjectHash: b.InputReview.Hash}
	finding := rc.RuntimeValidationInputCovered
	if conclusion == rc.RuntimeValidationInputConflict {
		finding = rc.RuntimeValidationInputConflicting
	}
	if conclusion == rc.RuntimeValidationInputInconclusive {
		finding = rc.RuntimeValidationInputUnknown
	}
	refs := []string{b.InputReview.Files[0].TargetRef}
	for _, check := range b.RequiredCheckRefs {
		c := rc.RuntimeValidationInputCheckReview{RequiredCheckRef: check, Conclusion: conclusion, Reason: "exact input versus original criterion", InputTargetRefs: refs}
		for _, item := range m.CoverageItems {
			if item.ID == b.CoverageWorkItemID {
				c.Obligations = []rc.RuntimeValidationInputObligationReview{{CriterionText: item.TargetText, Finding: finding, Reason: "original criterion retained", InputTargetRefs: refs}}
			}
		}
		if conclusion == rc.RuntimeValidationInputInconclusive && b.InputReview.EvaluationScope != "" {
			c.UncertaintyKind = rc.RuntimeValidationSemanticInformationMissing
		}
		r.Checks = append(r.Checks, c)
	}
	return r
}

// Start from a real sealed Definition proof before any operation; test-only
// assembly adds the owner's declared input protocol at that admission boundary.
func runtimeFailureInputReviewFixture(t *testing.T, missing bool, maintenance ...bool) (*durableRuntimeStateRepository, *DispatchCoordinator, ExecutionEvidence, RuntimeAggregate) {
	t.Helper()
	convergence := runtimeValidationFailureRepairConvergenceForTest(2)
	if len(maintenance) > 1 && maintenance[1] {
		for i := range convergence.Routes {
			convergence.Routes[i].RepairOperationKinds = []string{rc.StepKindFileEdit}
			convergence.Routes[i].RepairTargetPolicy = rc.RuntimeOperationTargetPolicyExistingOwnerScope
			convergence.Routes[i].RepairOperationTargetSelectorRef = "file/workspace-relative-existing-target"
		}
	}
	a := runtimeValidationFailureRepairAggregateForTest(t, convergence, func(a *RuntimeAggregate) {
		a.Facts.Resources.ProviderCeiling = semanticRequestTestCeiling(a.Facts)
		a.Facts.Capabilities.GovernanceKinds = []string{rc.RuntimeBlockKindDecisionRequest}
		if len(maintenance) > 0 && maintenance[0] {
			policy := rc.RuntimeImplementationWorkPolicy{ProtocolRef: rc.RuntimeImplementationWorkProtocolV1, OwnerModuleID: rc.RuntimeModuleFile,
				AllowedOperations: []rc.RuntimeOperationVariantRef{{Kind: rc.StepKindFileEdit}}, AllowedTargetPolicies: []rc.RuntimeOperationTargetPolicy{rc.RuntimeOperationTargetPolicyExistingOwnerScope},
				TargetSelectorRef: "file/workspace-relative-existing-target", TargetSelectorOwnerRef: "profile/work-test", TargetSelectorSubjectRef: "implementation", TargetSelectorCandidateRefs: []string{"input.go", "main.go"},
				MaxRepeatedWorkStates: 2, MaxTargetsPerRound: 2, RequireFreshObservation: true, RequireFreshValidation: true, ProtectValidationInputs: true, InputRevisionProtocolRef: rc.RuntimeValidationInputRevisionProtocolV1}
			a.Facts.DefinitionFocuses[0].ImplementationWorkPolicy = &policy
			a.Facts.Activation.ExecutionContract.ProfileContracts = []rc.RuntimeProfileContract{{ID: "work-test", EvidenceRequirements: []rc.RuntimeProfileEvidenceRequirement{{ID: "*", Scope: "dodItem", RequiredEvidenceKinds: []string{rc.EvidenceKindValidation}, AcceptedStepKinds: []string{rc.RuntimeBlockKindManagedValidationSession}, ImplementationWorkPolicy: &policy}}}}
		}
	})
	a.SemanticPlanning = rc.RuntimeSemanticPlanningLedger{}
	runtimeTestEnsureSemanticPlanningLedger(t, &a, func(a *RuntimeAggregate) {
		for i := range a.Facts.Resources.OperationAdmissibilities {
			c := &a.Facts.Resources.OperationAdmissibilities[i]
			if c.OwnerModuleID != rc.RuntimeModuleShell {
				continue
			}
			for j := range c.ValidationSurfaces {
				c.ValidationSurfaces[j].InputTargetRefs = []string{"input.go"}
				c.ValidationSurfaces[j].InputTargetOwnerModuleID = rc.RuntimeModuleFile
				for k := range c.ValidationSurfaces[j].ProofRequirementBindings {
					b := &c.ValidationSurfaces[j].ProofRequirementBindings[k]
					content := "original exact independent input\r\n"
					b.InputReview = &rc.RuntimeValidationInputReviewSubject{ProtocolRef: rc.RuntimeValidationInputReviewProtocol, EvaluationScope: rc.RuntimeValidationInputSemantics, Files: []rc.RuntimeValidationInputReviewFile{{TargetRef: "input.go", Content: content, ContentHash: rc.RuntimeValidationInputContentHash(content)}}}
					b.InputReview.Hash = rc.StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, *b)
				}
			}
			c.ValidationRecipes[0].InputReviewProtocolRef = rc.RuntimeValidationInputReviewProtocol
			c.ValidationRecipes[0].AdapterRef = "owner/review"
			c.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(*c)
		}
	})
	runtimeTestProjectSemanticBindingPreimages(t, &a)
	runtimeTestSealCanonicalCWILedger(t, &a)
	a.Decision = mustReduceRuntimeState(t, a.Facts)
	if err := a.Validate(); err != nil {
		t.Fatal("review baseline", err)
	}
	repository := &durableRuntimeStateRepository{aggregate: a}
	coordinator, err := NewDispatchCoordinator(repository)
	if err != nil {
		t.Fatal(err)
	}
	sealed := sealCandidateForTest(t, repository, validationCandidate())
	evidence := runtimeRejectedValidationEvidenceForTest(t, sealed, "input-review-rejection", rc.ValidationDiagnosticTestFailed)
	if len(maintenance) > 1 && maintenance[1] {
		sealedScope, err := runtimeValidationScopeTargetRefs(*sealed.ActiveDispatch, sealed.ActiveDispatch.Candidate.Validation.Operations[0].Operation)
		if err != nil {
			t.Fatal(err)
		}
		observation := rc.RuntimeValidationFailureObservation{WorkspaceID: sealed.Facts.WorkspaceID, RunID: sealed.Facts.RunID, AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID, DispatchID: sealed.ActiveDispatch.ID, OperationID: evidence.OperationID, FailureSignature: evidence.Failure.Signature, TargetRole: sealed.ActiveDispatch.FocusTargetRole, DiagnosticClass: rc.ValidationDiagnosticTestFailed, CandidateTargetRefs: []string{"main.go"}, ValidationScopeTargetRefs: sealedScope}
		evidence.Failure.ValidationDiagnostic.TargetRefs = observation.CandidateTargetRefs
		observation.DiagnosticHash = rc.StableRuntimeValidationFailureObservationDiagnosticHash(*evidence.Failure.ValidationDiagnostic, observation.ValidationScopeTargetRefs)
		evidence.Failure.ValidationFailureObservation = &observation
	}
	attachRuntimeTestOwnerReceipt(t, &repository.aggregate, &evidence)
	// Native failure is factual input, not a custom WORKORCH shape requirement.
	o := evidence.Receipt.Evidence.Validation
	check := o.ExecutedChecks[0]
	o.PassedChecks = nil
	o.FailedChecks = []string{check}
	o.FailureDetailProtocolRef = rc.RuntimeValidationFailureDetailProtocol
	body := "expected 15, got 13"
	sum := sha256.Sum256([]byte(body))
	o.CheckFailures = []rc.RuntimeValidationCheckFailure{{CheckRef: check, CaseRef: check, TargetRef: "input.go", Line: 9, DiagnosticHash: hex.EncodeToString(sum[:]), ComparisonHash: hex.EncodeToString(sum[:]), AssertionText: body}}
	if missing {
		o.CheckFailures[0].AssertionText = ""
	}
	deps := rc.CloneRuntimeOwnerRevisionSet(evidence.Receipt.Evidence.OwnerRevisionSet)
	if deps == nil {
		deps = &rc.RuntimeOwnerRevisionSet{DefinitionRevision: a.Definition.Revision}
	}
	deps.Entries = append(deps.Entries, rc.RuntimeOwnerRevisionRef{OwnerKind: "capability", OwnerInstanceID: rc.RuntimeModuleShell + "/" + string(a.Facts.WorkspaceID), ResourceKind: string(rc.RuntimeResourceWorkspaceTarget), ResourceID: "input.go", Revision: rc.RuntimeValidationInputContentHash("original exact independent input\r\n"), DependencyHash: strings.Repeat("a", 64)})
	*deps = deps.WithHash()
	evidence.Receipt.Evidence.OwnerRevisionSet = deps
	// This fixture's receipt is not committed until the evidence event below.
	for i := range repository.aggregate.OperationReceipts {
		if repository.aggregate.OperationReceipts[i].ExecutionKey == evidence.Receipt.ExecutionKey {
			repository.aggregate.OperationReceipts[i] = evidence.Receipt.Clone()
		}
	}
	for i := range repository.aggregate.ActiveDispatch.OperationExecutions {
		repository.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(*evidence.Receipt)
	}
	return repository, coordinator, evidence, a
}

func mustReduceRuntimeState(t *testing.T, f rc.RuntimeFacts) rc.RuntimeDecision {
	t.Helper()
	d, err := ReduceRuntimeState(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFailureInputReviewOpensOnceFromOriginalReceiptAndRecovers(t *testing.T) {
	repository, coordinator, e, before := runtimeFailureInputReviewFixture(t, false)
	got, err := coordinator.commitEvidence(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	a := got.Aggregate
	if a.SemanticPlanning.Phase != rc.RuntimeSemanticPlanningRequired || a.SemanticPlanning.FailureInputReview == nil || SemanticOperationAuthorityReady(a) {
		t.Fatal("rejected validation did not fence repair behind review")
	}
	if !reflect.DeepEqual(before.Facts.Coverage[0].CurrentBindingRef, a.Facts.Coverage[0].CurrentBindingRef) || !reflect.DeepEqual(before.ExecutionBudget.Policy, a.ExecutionBudget.Policy) {
		t.Fatal("review changed original binding or budget")
	}
	if a.Facts.Repair.RepairAttempts != before.Facts.Repair.RepairAttempts+1 {
		t.Fatal("review charged implementation repair")
	}
	snapshot, _ := json.Marshal(a)
	var fresh RuntimeAggregate
	if err := json.Unmarshal(snapshot, &fresh); err != nil {
		t.Fatal(err)
	}
	if err := fresh.Validate(); err != nil {
		t.Fatal("fresh review", err)
	}
	duplicate, err := coordinator.commitEvidence(context.Background(), e)
	if err != nil || duplicate.Aggregate.StateRevision != a.StateRevision {
		t.Fatal("duplicate reopened review", err)
	}
	m, err := CompileRuntimeSemanticManifest(fresh)
	if err != nil {
		t.Fatal("manifest", err)
	}
	if m.FailureInputReview == nil || len(m.CoverageItems) != 1 {
		t.Fatal("review manifest scope")
	}
	c := rc.RuntimeSemanticPlanRequestContext{WorkspaceID: a.Facts.WorkspaceID, RunID: a.Facts.RunID, Definition: a.Definition, PlanStep: rc.RuntimeSemanticPlanStepProofBatch, BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{m.CoverageItems[0].ID}}
	feedback, err := SemanticExecutionFeedback(fresh, c, m)
	if err != nil || len(feedback) != 1 || feedback[0].Validation.CheckFailures[0].AssertionText != "expected 15, got 13" {
		t.Fatal("exact failure context lost", err)
	}
	for name, mutate := range map[string]func(*RuntimeAggregate){
		"receipt":   func(a *RuntimeAggregate) { a.OperationReceipts[0].AfterHash = "tampered" },
		"evidence":  func(a *RuntimeAggregate) { a.Facts.Evidence.Rejected[0].Summary = "tampered" },
		"workspace": func(a *RuntimeAggregate) { a.Facts.WorkspaceID = "other" },
		"subject":   func(a *RuntimeAggregate) { a.SemanticPlanning.FailureInputReview.SubjectHash = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			var v RuntimeAggregate
			json.Unmarshal(snapshot, &v)
			mutate(&v)
			if err := v.Validate(); err == nil {
				t.Fatal("bad provenance accepted")
			}
		})
	}
	if repository.aggregate.StateRevision != a.StateRevision {
		t.Fatal("read projection mutated owner")
	}
}

func TestFailureInputReviewMissingAssertionsStopsBlindRepair(t *testing.T) {
	_, coordinator, e, _ := runtimeFailureInputReviewFixture(t, true)
	got, err := coordinator.commitEvidence(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	a := got.Aggregate
	if a.Facts.Failure == nil || a.Facts.Failure.Code != "validation_failure_assertions_unavailable" || a.SemanticPlanning.FailureInputReview != nil || a.ActiveDispatch != nil {
		t.Fatalf("missing assertion allowed blind repair: %+v", a.Facts.Failure)
	}
}

func TestFailureInputReviewDoesNotUseUnrelatedHistoricalText(t *testing.T) {
	// A hash is not actionable body; do not fill text from a prior failure.
	f := rc.RuntimeValidationObservation{FailedChecks: []string{"check"}, FailureDetailProtocolRef: rc.RuntimeValidationFailureDetailProtocol,
		CheckFailures: []rc.RuntimeValidationCheckFailure{{CheckRef: "check", DiagnosticHash: strings.Repeat("a", 64)}}}
	if !rc.ProjectRuntimeValidationExecutionFeedback(&f).FailureDetailsIncomplete {
		t.Fatal("location/hash credited as complete assertion")
	}
}

func TestFailureInputReviewPriorReportUsesExactAcceptedBinding(t *testing.T) {
	_, coordinator, evidence, _ := runtimeFailureInputReviewFixture(t, false)
	got, err := coordinator.commitEvidence(context.Background(), evidence)
	if err != nil {
		t.Fatal(err)
	}
	a := got.Aggregate
	source := a.SemanticPlanning.FailureInputReview
	want := source.Feedback.PreviousInputReview
	if want == nil || want.Report.SubjectHash != source.SubjectHash {
		t.Fatal("original formal review missing")
	}
	// A later request can see the same manifest and subject, but its batch
	// identity and report cannot replace the original binding's formal source.
	var unrelated rc.RuntimeSemanticPlanningLedger
	for _, g := range a.SemanticPlanning.AllHistory() {
		if g.Snapshot.Manifest != nil && g.Snapshot.Manifest.Hash == source.BindingRef.SemanticManifestHash {
			unrelated = g.Snapshot.CloneRaw()
			break
		}
	}
	if unrelated.Manifest == nil {
		t.Fatal("missing original accepted source")
	}
	for i := range unrelated.BatchDocuments {
		d := &unrelated.BatchDocuments[i]
		for j := range d.Proposals {
			if review := d.Proposals[j].ValidationInputReview; review != nil {
				review.Checks[0].Reason = "another request's independent report"
			}
		}
		for j := range unrelated.Batches {
			b := &unrelated.Batches[j]
			if b.BatchID == d.BatchID {
				b.RequestLogicalID = "unrelated-generation-request"
				b.DocumentHash = rc.StableRuntimeSemanticPlanDocumentHash(*d)
				b.Hash = rc.StableRuntimeSemanticPlanBatchHash(*b)
			}
		}
	}
	a.SemanticPlanning.History = append(a.SemanticPlanning.History, rc.RuntimeSemanticPlanningGeneration{Snapshot: unrelated})
	actual, err := runtimeFailurePreviousInputReview(a, source.BindingRef, source.SubjectHash, source.Feedback.CoverageWorkItemID)
	if err != nil || !reflect.DeepEqual(want, actual) {
		t.Fatal("unrelated accepted report displaced original source", err)
	}
	changed := source.Clone()
	changed.Feedback.PreviousInputReview.Report.Checks[0].Reason = "replacement report"
	changed.Feedback.PreviousInputReview.ReportHash = rc.StableRuntimeValidationInputReviewHash(changed.Feedback.PreviousInputReview.Report)
	changed.Feedback.Hash = rc.StableRuntimeSemanticExecutionFeedbackHash(changed.Feedback)
	if _, _, _, err := runtimeFailureInputReviewSource(a, *changed); err == nil {
		t.Fatal("self-consistent changed report accepted as original source")
	}
	a.SemanticPlanning.History = nil
	a.SemanticPlanning.HistoryArchive = nil
	if _, err := runtimeFailurePreviousInputReview(a, source.BindingRef, source.SubjectHash, source.Feedback.CoverageWorkItemID); err == nil {
		t.Fatal("missing original report filled from feedback copy")
	}
}

func runtimeSubmitFailureInputReportForTest(t *testing.T, repository *durableRuntimeStateRepository, conclusion string) (*RuntimeController, RuntimeAggregate) {
	t.Helper()
	ctx := context.Background()
	a := repository.aggregate
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	m, err := CompileRuntimeSemanticManifest(a)
	if err != nil {
		t.Fatal(err)
	}
	a, _ = startSemanticRequestForTest(t, controller, a, m, "failure-review-prefix")
	a, err = controller.planning.compileSingletonSemanticOrder(ctx, a.Facts.WorkspaceID, a.Facts.RunID, a.SemanticPlanning.LogicalRequestID)
	if err != nil {
		t.Fatal("singleton", err)
	}
	a, err = controller.authority.projectEligibleRuntimeFocus(ctx, a.Facts.WorkspaceID, a.Facts.RunID, m.Hash, a.SemanticPlanning.CoverageOrderDocument.CoverageOrder)
	if err != nil {
		t.Fatal("focus", err)
	}
	identityHash := SemanticRequestIdentityHashForKey(a.SemanticPlanning, "semantic-proof-batch-0")
	logical := rc.StableRuntimeCandidateRequestSessionID(rc.RuntimeProviderDocumentSemanticPlan, a.Facts.WorkspaceID, a.Facts.RunID, a.Decision.AuthorityTransaction(), a.SemanticPlanning.StablePrefixHash, m.Hash, identityHash)
	batch, err := semanticplan.CompileFocusBatch(m, *a.SemanticPlanning.CoverageOrderDocument, 0, logical, a.Facts.Focus.CoverageWorkItemIDs, a.SemanticPlanning.PendingCoverageIDs, 1)
	if err != nil {
		t.Fatal(err)
	}
	a, err = controller.compileSemanticPlanBatch(ctx, a.Facts.WorkspaceID, a.Facts.RunID, batch)
	if err != nil {
		t.Fatal("batch", err)
	}
	expected, err := SemanticExpectedDocument(a)
	if err != nil {
		t.Fatal("expected", err)
	}
	a, session, err := controller.ensureCandidateRequestSessionWithExpected(ctx, a.Facts.WorkspaceID, a.Facts.RunID, rc.RuntimeProviderDocumentSemanticPlan, a.SemanticPlanning.StablePrefixHash, m.Hash, identityHash, &expected)
	if err != nil {
		t.Fatal("session", err)
	}
	physical := rc.StableRuntimeCandidatePhysicalCallID(session.LogicalRequestID, 1)
	a, err = controller.markCandidateRequestSubmitted(ctx, a.Facts.WorkspaceID, a.Facts.RunID, session.LogicalRequestID, 1, physical)
	if err != nil {
		t.Fatal("submit", err)
	}
	a, err = controller.completeCandidateRequestDocument(ctx, a.Facts.WorkspaceID, a.Facts.RunID, session.LogicalRequestID, physical)
	if err != nil {
		t.Fatal("complete", err)
	}
	original := a.SemanticPlanning.History[0].Snapshot.Document.Clone()
	original.ManifestHash = m.Hash
	original.BatchID = batch.BatchID
	original.BatchSequence = batch.Sequence
	original.BatchCoverageWorkItemIDs = batch.CoverageWorkItemIDs
	for i := range original.Proposals {
		p := &original.Proposals[i]
		if b, ok := rc.RuntimeSemanticValidationInputReviewBinding(*p, m.OwnerCatalogs); ok && b.InputReview != nil {
			p.ValidationInputReview = runtimeFailureReviewReportForTest(m, b, conclusion)
		}
	}
	beforeReviewAttempts := a.Facts.Repair.RepairAttempts
	beforeReviewBudget := a.ExecutionBudget.Clone()
	a, err = controller.evaluateSemanticPlan(ctx, a.Facts.WorkspaceID, a.Facts.RunID, session.LogicalRequestID, original)
	if err != nil {
		t.Fatal("report", err)
	}
	if a.Facts.Repair.RepairAttempts != beforeReviewAttempts || !reflect.DeepEqual(beforeReviewBudget, a.ExecutionBudget) {
		t.Fatal("input review classification reset repair attempts or charged execution budget")
	}
	return controller, a
}

func TestFailureInputReviewConsistentContinuesOriginalRepair(t *testing.T) {
	repository, coordinator, e, _ := runtimeFailureInputReviewFixture(t, false)
	committed, err := coordinator.commitEvidence(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	attempts := committed.Aggregate.Facts.Repair.RepairAttempts
	_, updated := runtimeSubmitFailureInputReportForTest(t, repository, rc.RuntimeValidationInputConsistent)
	if updated.SemanticPlanning.FailureInputReview != nil || updated.Facts.Coverage[0].CurrentBindingRef != nil || updated.Facts.Repair.RepairAttempts != attempts {
		t.Fatal("consistent report did not preserve original bounded repair")
	}
	if _, required, err := CurrentRuntimeValidationFailureRepairGenerationInput(updated); err != nil || !required {
		t.Fatal("original repair did not resume", err)
	}
	count := 0
	for _, g := range updated.SemanticPlanning.AllHistory() {
		if g.Reason == rc.RuntimeSemanticPlanningRetirementFailureInputReviewed {
			count++
		}
	}
	if count != 1 {
		t.Fatal("review not committed exactly once")
	}
	if err := updated.Validate(); err != nil {
		t.Fatal("consistent reload", err)
	}
}

func TestFailureInputReviewInconclusiveUsesExistingFactualDecision(t *testing.T) {
	repository, coordinator, e, _ := runtimeFailureInputReviewFixture(t, false)
	if _, err := coordinator.commitEvidence(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	_, updated := runtimeSubmitFailureInputReportForTest(t, repository, rc.RuntimeValidationInputInconclusive)
	if updated.Facts.Failure == nil || updated.Facts.Failure.Code != "validation_input_review_inconclusive" || updated.Decision.State != rc.ConvergenceStateNeedGovernance || updated.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("inconclusive bypassed factual decision: %+v decision=%+v", updated.Facts.Failure, updated.Decision)
	}
}

func TestFailureInputReviewConflictOpensOnlyProtectedInputMaintenance(t *testing.T) {
	repository, coordinator, e, _ := runtimeFailureInputReviewFixture(t, false, true)
	committed, err := coordinator.commitEvidence(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	attempts := committed.Aggregate.Facts.Repair.RepairAttempts
	_, updated := runtimeSubmitFailureInputReportForTest(t, repository, rc.RuntimeValidationInputConflict)
	if updated.SemanticPlanning.FailureInputReview != nil || updated.Facts.Failure != nil || updated.Facts.Coverage[0].CurrentBindingRef != nil || updated.Facts.Repair.RepairAttempts != attempts {
		t.Fatalf("input conflict did not enter maintenance: failure=%+v phase=%s source=%t binding=%+v attempts=%d/%d", updated.Facts.Failure, updated.SemanticPlanning.Phase, updated.SemanticPlanning.FailureInputReview != nil, updated.Facts.Coverage[0].CurrentBindingRef, updated.Facts.Repair.RepairAttempts, attempts)
	}
	v, err := rc.PendingRuntimeValidationInputRevision(updated.SemanticPlanning, updated.ImplementationWork, updated.Facts.Focus.CoverageWorkItemIDs[0])
	if err != nil || v == nil || !reflect.DeepEqual(v.InputTargetRefs, []string{"input.go"}) {
		t.Fatal("exact protected maintenance source lost", err)
	}
	if updated.Facts.RepairDirective != nil || SemanticOperationAuthorityReady(updated) {
		t.Fatal("retained repair counters preempted the pending input-maintenance transaction")
	}
	reduced, decision, err := reduceRuntimeAggregateWithDirective(updated, updated.Facts, &updated.Decision.AuthoritySnapshot)
	if err != nil || reduced.RepairDirective != nil || reduced.Repair.RepairAttempts != attempts || decision.Terminal != nil {
		t.Fatal("reduction reconstructed generic repair authority during maintenance", err)
	}
	if v.Binding.InputReview.Files[0].Content != "original exact independent input\r\n" {
		t.Fatal("input body changed")
	}
	if err := updated.Validate(); err != nil {
		t.Fatal("maintenance reload", err)
	}
}

func TestFailureInputReviewReceiptCASRecovery(t *testing.T) {
	for _, mode := range []failureAuthorityCASMode{failureAuthorityCASFailBeforeWrite, failureAuthorityCASLoseResponse} {
		t.Run(map[failureAuthorityCASMode]string{failureAuthorityCASFailBeforeWrite: "before-write", failureAuthorityCASLoseResponse: "response-loss"}[mode], func(t *testing.T) {
			original, _, e, _ := runtimeFailureInputReviewFixture(t, false)
			repo := &failureAuthorityCASRepository{aggregate: original.aggregate.CloneRaw(), mode: mode}
			coordinator, err := NewDispatchCoordinator(repo)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = coordinator.commitEvidence(context.Background(), e); err == nil {
				t.Fatal("missing injected CAS failure")
			}
			if mode == failureAuthorityCASFailBeforeWrite && repo.aggregate.SemanticPlanning.FailureInputReview != nil {
				t.Fatal("failed CAS leaked review")
			}
			repo.mode = failureAuthorityCASNormal
			restarted, _ := NewDispatchCoordinator(repo)
			got, err := restarted.commitEvidence(context.Background(), e)
			if err != nil {
				t.Fatal(err)
			}
			if got.Aggregate.SemanticPlanning.FailureInputReview == nil || got.Aggregate.Facts.Repair.RepairAttempts != 1 || len(got.Aggregate.Facts.Evidence.Rejected) != 1 {
				t.Fatal("recovery duplicated/lost original receipt review")
			}
			rev := got.Aggregate.StateRevision
			duplicate, err := restarted.commitEvidence(context.Background(), e)
			if err != nil || duplicate.Aggregate.StateRevision != rev {
				t.Fatal("duplicate changed review", err)
			}
		})
	}
}

func TestFailureInputReviewRequiresActualOriginalInputReads(t *testing.T) {
	repo, c, e, _ := runtimeFailureInputReviewFixture(t, false)
	e.Receipt.Evidence.OwnerRevisionSet.Entries[0].Revision = "different-original-input"
	*e.Receipt.Evidence.OwnerRevisionSet = e.Receipt.Evidence.OwnerRevisionSet.WithHash()
	for i := range repo.aggregate.OperationReceipts {
		if repo.aggregate.OperationReceipts[i].ExecutionKey == e.Receipt.ExecutionKey {
			repo.aggregate.OperationReceipts[i] = e.Receipt.Clone()
		}
	}
	for i := range repo.aggregate.ActiveDispatch.OperationExecutions {
		repo.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(*e.Receipt)
	}
	got, err := c.commitEvidence(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	if got.Aggregate.Facts.Failure.Code != "validation_failure_input_snapshot_unavailable" || got.Aggregate.SemanticPlanning.FailureInputReview != nil || len(got.Aggregate.Facts.Evidence.Rejected) != 1 {
		t.Fatal("wrong original input granted review or lost failure")
	}
}

func TestFailureInputReviewConflictWithoutPermissionKeepsOriginalBinding(t *testing.T) {
	repo, c, e, before := runtimeFailureInputReviewFixture(t, false)
	if _, err := c.commitEvidence(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	_, updated := runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputConflict)
	if updated.Facts.Failure == nil || updated.Facts.Failure.OriginalDiagnostic == nil || updated.Facts.Failure.OriginalDiagnostic.OriginalCode != "validation_input_review_conflict" || !reflect.DeepEqual(before.Facts.Coverage[0].CurrentBindingRef, updated.Facts.Coverage[0].CurrentBindingRef) {
		t.Fatalf("unpermitted conflict changed failure/binding: failure=%+v binding=%+v want=%+v", updated.Facts.Failure, updated.Facts.Coverage[0].CurrentBindingRef, before.Facts.Coverage[0].CurrentBindingRef)
	}
}

func TestFailureInputReviewConsistentStructuredRepairRetainsCurrentAuthority(t *testing.T) {
	repo, c, e, _ := runtimeFailureInputReviewFixture(t, false, false, true)
	if _, err := c.commitEvidence(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	_, updated := runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputConsistent)
	if updated.Facts.Coverage[0].CurrentBindingRef == nil || updated.SemanticPlanning.FailureInputReview != nil || !SemanticOperationAuthorityReady(updated) || updated.Facts.Failure == nil || updated.Facts.Failure.ValidationFailureObservation == nil {
		t.Fatal("consistent review bypassed/lost structured owner confirmation")
	}
	if err := updated.Validate(); err != nil {
		t.Fatal("reload", err)
	}
	// A settled predecessor keeps its reviewed binding for audit. That result
	// cannot grant operation readiness to an unbound successor or another focus.
	for _, kind := range []string{"other CWI", "other focus", "no binding", "new binding"} {
		t.Run(kind, func(t *testing.T) {
			next := updated.CloneRaw()
			switch kind {
			case "other CWI":
				next.Facts.Focus.CoverageWorkItemIDs = []common.CoverageWorkItemID{"next-cwi"}
			case "other focus":
				next.Facts.Focus.ID = "next-focus"
			case "no binding":
				next.Facts.Coverage[0].CurrentBindingRef = nil
			case "new binding":
				next.Facts.Coverage[0].CurrentBindingRef.BindingID = "new-binding"
			}
			before := next.CloneRaw()
			for range 2 {
				if runtimeFailureInputReviewedCurrentBinding(next) {
					t.Fatal("historical input review granted unrelated current authority")
				}
			}
			if !reflect.DeepEqual(next, before) {
				t.Fatal("readiness query changed the formal report")
			}
		})
	}
	// The same already-reviewed failure consumes the formal report. A genuinely
	// changed native failure on this same binding opens a new bounded review.
	fact := updated.Facts.Evidence.Rejected[0]
	dispatch, _, _ := operationReceiptDispatch(updated, fact.DispatchID)
	op, _ := candidateOperationByID(dispatch.Candidate, fact.OperationID)
	copy := updated.CloneRaw()
	pending, err := openRuntimeFailureInputReview(&copy, fact, op)
	if err != nil || pending || !reflect.DeepEqual(copy, updated) {
		t.Fatal("same subject/failure was reviewed twice", err)
	}
	copy = updated.CloneRaw()
	copy.Facts.Repair.Exhausted = true
	pending, err = openRuntimeFailureInputReview(&copy, fact, op)
	if err != nil || !pending || copy.Facts.Failure.Code != "validation_failure_repair_exhausted" || copy.SemanticPlanning.FailureInputReview != nil {
		t.Fatal("review bypassed repair exhaustion", err)
	}
}

func TestFailureInputReviewInformationRetainsExactSourceAndExcludesWork(t *testing.T) {
	repo, c, e, _ := runtimeFailureInputReviewFixture(t, false, true)
	if _, err := c.commitEvidence(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	_, a := runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputInconclusive)
	source := a.SemanticPlanning.FailureInputReview.Clone()
	document, _ := runtimeInputReviewDocument(a.SemanticPlanning)
	resolution := rc.RuntimeGovernanceResolution{ResolutionID: "facts-resolution", TicketID: "facts-ticket", DependencyKind: string(rc.GovernanceDecision), SubjectRef: runtimeInputReviewRef(a, a.SemanticPlanning, document), Outcome: rc.RuntimeGovernanceResolutionOutcomeContinue, Summary: "exact supplied facts; original criteria remain"}
	stale := a.CloneRaw()
	wrong := resolution
	wrong.SubjectRef = "other-review"
	if retireRuntimeInputReviewForInformation(&stale, wrong) == nil || !reflect.DeepEqual(stale, a) {
		t.Fatal("stale facts retired review")
	}
	if err := retireRuntimeInputReviewForInformation(&a, resolution); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(source, a.SemanticPlanning.FailureInputReview) || a.SemanticPlanning.Phase != rc.RuntimeSemanticPlanningRequired {
		t.Fatal("facts response discarded original failure source")
	}
	// Governance continuation clears its mutable failure; the persisted review
	// still excludes unrelated purpose/scope and all operation authority.
	a.Facts.Failure = nil
	a.Facts.RepairDirective = nil
	if RuntimeImplementationWorkPurposePending(a) || SemanticOperationAuthorityReady(a) {
		t.Fatal("facts response authorized ordinary work")
	}
	if req, err := NextRuntimeImplementationWorkScopeRequest(a); err != nil || req != nil {
		t.Fatal("facts response opened unrelated work scope", err)
	}
	if _, err := RuntimeImplementationWorkScopeForCurrentSources(a, source.Feedback.CoverageWorkItemID); err == nil {
		t.Fatal("direct scope admission bypassed failure review")
	}
}

func TestFailureInputReviewCannotCompileExecutionCredit(t *testing.T) {
	repo, c, e, _ := runtimeFailureInputReviewFixture(t, false)
	if _, err := c.commitEvidence(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	_, a := runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputInconclusive)
	d, ok := runtimeInputReviewDocument(a.SemanticPlanning)
	if !ok || a.SemanticPlanning.Manifest == nil {
		t.Fatalf("missing inconclusive input review snapshot: %+v", a.SemanticPlanning)
	}
	if _, _, err := rc.CompileRuntimeSemanticBindings(*a.SemanticPlanning.Manifest, a.SemanticPlanning.LogicalRequestID, d, nil); err == nil {
		t.Fatal("failure review compiled execution binding")
	}
	m := a.SemanticPlanning.Manifest.Clone()
	m.WorkspaceID = "other-workspace"
	m.Hash = rc.StableRuntimeSemanticPlanManifestHash(m)
	if m.Validate() == nil {
		t.Fatal("failure review crossed workspace boundary")
	}
}

// Producer detail bounds and the provider envelope are distinct contracts.
// The SM-2 receipt admission must keep the known failure/receipt and reject an
// over-capacity review before another semantic request or blind repair.
func TestFailureInputReviewWholeEnvelopeCapacityFromCommittedReceipt(t *testing.T) {
	for _, count := range []int{39, 6} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			repository, coordinator, evidence, before := runtimeFailureInputReviewFixture(t, false)
			observation := evidence.Receipt.Evidence.Validation
			original := observation.CheckFailures[0]
			observation.CheckFailures = nil
			for n := 0; n < count; n++ {
				detail := original
				detail.Line = n + 1
				detail.CaseRef = detail.CheckRef + "/" + strings.Repeat("native_case_", 8) + fmt.Sprint(n)
				detail.AssertionText = fmt.Sprintf("failure=%d ", n) + strings.Repeat("x", 300)
				if count == 6 {
					detail.AssertionText += strings.Repeat("y", 12000)
				}
				sum := sha256.Sum256([]byte(detail.AssertionText))
				detail.DiagnosticHash = hex.EncodeToString(sum[:])
				detail.ComparisonHash = detail.DiagnosticHash
				observation.CheckFailures = append(observation.CheckFailures, detail)
			}
			if err := observation.ValidateFailureDetails(); err != nil {
				t.Fatal("valid native details rejected before envelope", err)
			}
			receipt := evidence.Receipt.Clone()
			for i := range repository.aggregate.OperationReceipts {
				if repository.aggregate.OperationReceipts[i].ExecutionKey == receipt.ExecutionKey {
					repository.aggregate.OperationReceipts[i] = receipt.Clone()
				}
			}
			for i := range repository.aggregate.ActiveDispatch.OperationExecutions {
				repository.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(receipt)
			}
			budget := repository.aggregate.ExecutionBudget.Clone()
			got, err := coordinator.commitEvidence(context.Background(), evidence)
			if err != nil {
				t.Fatal(err)
			}
			a := got.Aggregate
			stored, found := rc.RuntimeOperationReceiptForExecutionKeyFence(a.OperationReceipts, receipt.ExecutionKey, receipt.Fence)
			if !found || !reflect.DeepEqual(stored, receipt) || !reflect.DeepEqual(a.ExecutionBudget, budget) || !reflect.DeepEqual(a.ExecutionBudget.Policy, before.ExecutionBudget.Policy) {
				t.Fatal("envelope admission changed original receipt or execution budget")
			}
			if count == 39 {
				if a.SemanticPlanning.FailureInputReview == nil || len(a.SemanticPlanning.FailureInputReview.Feedback.Validation.CheckFailures) != 39 || a.SemanticPlanning.FailureInputReview.Feedback.PreviousInputReview == nil {
					t.Fatal("39 complete native details did not reach review with exact prior report")
				}
			} else if a.Facts.Failure == nil || a.Facts.Failure.Code != "validation_failure_feedback_capacity_exceeded" || a.SemanticPlanning.FailureInputReview != nil || a.ActiveDispatch != nil {
				t.Fatalf("overflow lost precise bounded result: %+v", a.Facts.Failure)
			}
			snapshot, _ := json.Marshal(a)
			var reloaded RuntimeAggregate
			if err := json.Unmarshal(snapshot, &reloaded); err != nil {
				t.Fatal(err)
			}
			if err := reloaded.Validate(); err != nil {
				t.Fatal("receipt reload", err)
			}
			duplicate, err := coordinator.commitEvidence(context.Background(), evidence)
			if err != nil || duplicate.Aggregate.StateRevision != a.StateRevision || !reflect.DeepEqual(duplicate.Aggregate.ExecutionBudget, a.ExecutionBudget) {
				t.Fatal("duplicate capacity result retried or charged budget", err)
			}
		})
	}
}

func TestFailureInputReviewOpensAfterResourceInvalidatedRepairFreshValidation(t *testing.T) {
	repository, coordinator, e, _ := runtimeFailureInputReviewFixture(t, false)
	savedDispatch := repository.aggregate.ActiveDispatch
	repository.aggregate.ActiveDispatch = nil
	if err := retireSemanticPlanningGeneration(
		&repository.aggregate,
		rc.RuntimeSemanticPlanningRetirementResourceInvalidated,
		[]RuntimeSemanticCatalogFreshnessGap{{PrerequisiteID: repository.aggregate.SemanticPlanning.Manifest.OwnerCatalogs[0].PrerequisiteID}},
	); err != nil {
		t.Fatalf("retireSemanticPlanningGeneration failed: %v", err)
	}
	repository.aggregate.ActiveDispatch = savedDispatch
	if !runtimeFailureInputResourceRetiredCurrentBinding(repository.aggregate) {
		t.Fatal("expected retired sealed manifest for resource_invalidated to qualify current binding")
	}

	wrongReason := repository.aggregate.CloneRaw()
	wrongReason.SemanticPlanning.History[len(wrongReason.SemanticPlanning.History)-1].Reason = rc.RuntimeSemanticPlanningRetirementCWIReopened
	if runtimeFailureInputResourceRetiredCurrentBinding(wrongReason) {
		t.Fatal("cwi_reopened history qualified for current binding input review")
	}

	wrongManifest := repository.aggregate.CloneRaw()
	wrongManifest.SemanticPlanning.History[len(wrongManifest.SemanticPlanning.History)-1].Snapshot.Manifest.Hash = "other-manifest"
	if runtimeFailureInputResourceRetiredCurrentBinding(wrongManifest) {
		t.Fatal("mismatched manifest hash qualified for current binding input review")
	}

	got, err := coordinator.commitEvidence(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	a := got.Aggregate
	if a.SemanticPlanning.Phase != rc.RuntimeSemanticPlanningRequired || a.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("expected FailureInputReview to open after resource_invalidated fresh validation, got phase=%s review=%v failure=%+v", a.SemanticPlanning.Phase, a.SemanticPlanning.FailureInputReview != nil, a.Facts.Failure)
	}
	if a.Facts.Failure != nil && a.Facts.Failure.Code == runtimeValidationFailureDiagnosticUnavailable {
		t.Fatalf("prematurely fell through to diagnostic unavailable: %+v", a.Facts.Failure)
	}
}

func TestFailureInputReviewProtectedContractViolationDuplicateFingerprintDoesNotReopen(t *testing.T) {
	convergence, implPolicy := loadDefaultSoftwareDevDoDRepairConvergenceForTest(t)
	diag := rc.ValidationFailureDiagnostic{
		SchemaVersion: rc.ValidationFailureDiagnosticSchemaVersion, Class: rc.ValidationDiagnosticContractViolation,
		OwnerCode: "validation_project_source_changed", RecommendedEvidenceTargetType: rc.ValidationEvidenceTargetValidationInput,
		Stage: "project-behavior", Operation: rc.RuntimeBlockKindManagedValidationSession, CommandKind: "go", ExitCode: 0,
		FailureLocations: []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 12, Message: "validation test modified workspace file"}},
	}
	repo, coordinator, e := validationMatrixFixture(t, convergence, implPolicy, &diag, false, false, true, false, false, false)
	op := repo.aggregate.ActiveDispatch.Candidate.Validation.Operations[0].Operation
	got, err := coordinator.commitEvidence(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	a := got.Aggregate
	if a.SemanticPlanning.Phase != rc.RuntimeSemanticPlanningRequired || a.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("expected FailureInputReview to open for protected input contract violation, got phase=%s review=%v failure=%+v", a.SemanticPlanning.Phase, a.SemanticPlanning.FailureInputReview != nil, a.Facts.Failure)
	}
	fingerprint := a.SemanticPlanning.FailureInputReview.FailureFingerprint
	subjectHash := a.SemanticPlanning.FailureInputReview.SubjectHash
	if fingerprint == "" || subjectHash == "" {
		t.Fatalf("expected non-empty FailureFingerprint (%q) and SubjectHash (%q)", fingerprint, subjectHash)
	}

	rev := a.StateRevision
	dup, err := coordinator.commitEvidence(context.Background(), e)
	if err != nil || dup.Aggregate.StateRevision != rev {
		t.Fatalf("duplicate contract-violation evidence modified state: err=%v gotRev=%d wantRev=%d", err, dup.Aggregate.StateRevision, rev)
	}

	_, settled := runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputConsistent)
	if settled.SemanticPlanning.FailureInputReview != nil {
		t.Fatal("expected FailureInputReview to retire after consistent submission")
	}

	if len(a.Facts.Evidence.Rejected) != 1 {
		t.Fatalf("expected 1 rejected evidence fact, got %d", len(a.Facts.Evidence.Rejected))
	}
	recheck := settled.CloneRaw()
	// Simulate an arriving identical failure diagnostic with remaining repair budget so
	// we exercise the History fingerprint guard rather than repair-budget exhaustion.
	recheck.Decision.Terminal = nil
	clonedFailure := a.Facts.Failure.Clone()
	recheck.Facts.Failure = &clonedFailure
	recheck.Facts.Repair.RepairAttempts = 0
	recheck.Facts.Repair.NoProgressCount = 0
	recheck.Facts.Repair.Exhausted = false
	opened, openErr := openRuntimeFailureInputReview(&recheck, a.Facts.Evidence.Rejected[0], op)
	if openErr != nil {
		t.Fatalf("openRuntimeFailureInputReview unexpected error: %v", openErr)
	}
	if opened || recheck.SemanticPlanning.FailureInputReview != nil {
		t.Fatalf("duplicate fingerprint contract violation reopened review: opened=%v review=%+v failure=%+v terminal=%+v", opened, recheck.SemanticPlanning.FailureInputReview, recheck.Facts.Failure, recheck.Decision.Terminal)
	}
}

func TestFailureInputReviewPriorRevisionsAndCandidateAntiRevertGuard(t *testing.T) {
	_, coordinator, evidence, _ := runtimeFailureInputReviewFixture(t, false)
	got, commitErr := coordinator.commitEvidence(context.Background(), evidence)
	if commitErr != nil {
		t.Fatal(commitErr)
	}
	a := got.Aggregate
	source := a.SemanticPlanning.FailureInputReview.Clone()
	rev := a.Facts.Resources.OperationAdmissibilities[0].ValidationSurfaces[0].ProofRequirementBindings[0]
	priorChecks := make([]rc.RuntimeValidationInputCheckReview, 0, len(rev.RequiredCheckRefs))
	for _, checkRef := range rev.RequiredCheckRefs {
		priorChecks = append(priorChecks, rc.RuntimeValidationInputCheckReview{
			RequiredCheckRef: checkRef,
			Conclusion:       rc.RuntimeValidationInputConflict,
			Reason:           "mutating command altered ephemeral copy",
			InputTargetRefs:  []string{rev.InputReview.Files[0].TargetRef},
			Obligations: []rc.RuntimeValidationInputObligationReview{{
				CriterionText:   "criterion",
				Finding:         rc.RuntimeValidationInputConflicting,
				Reason:          "conflict",
				InputTargetRefs: []string{rev.InputReview.Files[0].TargetRef},
			}},
		})
	}
	v := &rc.RuntimeValidationInputRevision{
		WorkspaceID:            a.Facts.WorkspaceID,
		RunID:                  a.Facts.RunID,
		DefinitionSeedHash:     a.Facts.DefinitionSeed.Hash,
		SourceManifestHash:     "prior-manifest",
		SourceLogicalRequestID: "prior-req",
		SourceDocumentHash:     "prior-doc",
		OwnerModuleID:          rc.RuntimeModuleFile,
		InputTargetRefs:        []string{rev.InputReview.Files[0].TargetRef},
		Binding:                rev,
		Recipe:                 rev.InputReview.Recipe,
		Report: rc.RuntimeValidationInputReview{
			SubjectHash: rev.InputReview.Hash,
			Checks:      priorChecks,
		},
	}
	if err := v.Validate(); err != nil {
		t.Fatalf("prior revision invalid: %v", err)
	}
	priorSnap := a.SemanticPlanning.WithoutHistory().CloneRaw()
	priorSnap.FailureInputReview = &rc.RuntimeValidationFailureInputReview{
		BindingRef:         source.BindingRef,
		SubjectHash:        "other-subject",
		FailureFingerprint: "other-fp",
		EvidenceHash:       "other-ev",
		Feedback: rc.RuntimeSemanticExecutionFeedback{
			ManifestHash: "prior-manifest",
		},
	}
	a.SemanticPlanning.History = append(a.SemanticPlanning.History, rc.RuntimeSemanticPlanningGeneration{
		Reason:                 rc.RuntimeSemanticPlanningRetirementInputRevision,
		RetiredAtStateRevision: 2,
		OwnerInputRevision:     v.Clone(),
		Snapshot:               priorSnap,
	})
	gotPriors := runtimeFailurePriorInputRevisions(a, source.Feedback.CoverageWorkItemID, nil)
	if len(gotPriors) != 1 || gotPriors[0].Reason != "mutating command altered ephemeral copy" {
		t.Fatalf("runtimeFailurePriorInputRevisions missed history entry: %+v", gotPriors)
	}
	// Self-exclusion cutoff guarantees validating `source` inside history doesn't include `source` itself.
	source.Feedback.PriorInputRevisions = gotPriors
	source.Feedback.Hash = rc.StableRuntimeSemanticExecutionFeedbackHash(source.Feedback)
	if !reflect.DeepEqual(runtimeFailurePriorInputRevisions(a, source.Feedback.CoverageWorkItemID, source), gotPriors) {
		t.Fatal("cutoff before distinct source failed")
	}
	tampered := source.Clone()
	tampered.Feedback.PriorInputRevisions = nil
	tampered.Feedback.Hash = rc.StableRuntimeSemanticExecutionFeedbackHash(tampered.Feedback)
	if _, _, _, err := runtimeFailureInputReviewSource(a, *tampered); err == nil {
		t.Fatal("runtimeFailureInputReviewSource accepted missing PriorInputRevisions")
	}

	// Orchestrator feasibility & dispatch guards block reverting to a rejected content hash even if File check were bypassed.
	rejectedHash := rev.InputReview.Files[0].ContentHash
	opManifest := rc.RuntimeCandidateOperationManifest{
		Kind:          rc.StepKindFileEdit,
		OwnerModuleID: rc.RuntimeModuleFile,
		InputRevision: v.Clone(),
		RejectedInputRevisionContents: []rc.RuntimeValidationInputRejectedContent{{
			TargetRef:   rev.InputReview.Files[0].TargetRef,
			ContentHash: rejectedHash,
		}},
	}
	proof := &rc.RuntimeOperationReplayProof{
		OwnerModuleID:           rc.RuntimeModuleFile,
		OperationID:             "op-1",
		TargetRefs:              []string{rev.InputReview.Files[0].TargetRef},
		BeforeHash:              rejectedHash,
		AfterHash:               rejectedHash,
		AdmissibilitySnapshotID: "cat-1",
	}
	if !opManifest.RevertsRejectedInputRevision(proof) {
		t.Fatal("RevertsRejectedInputRevision missed reverted postimage hash")
	}
	candManifest := rc.RuntimeCandidateContractManifest{
		Operations: []rc.RuntimeCandidateOperationManifest{opManifest},
	}
	candOp := rc.RuntimeOperation{ID: "op-1", Kind: rc.StepKindFileEdit, TargetRefs: []string{rev.InputReview.Files[0].TargetRef}}
	record := rc.RuntimeCandidateFeasibilityRecord{
		OperationID: "op-1",
		Observation: &rc.RuntimeOwnerFeasibilityObservation{Outcome: rc.RuntimeOwnerFeasibilityFeasible},
		ReplayProof: proof,
	}
	if err := validateCandidateFeasibilityObservationBinding(string(a.Facts.WorkspaceID), string(a.Facts.RunID), nil, candOp, record, candManifest, rc.AuthorityTransaction{AuthoritySnapshotID: "auth"}); err == nil {
		t.Fatal("validateCandidateFeasibilityObservationBinding accepted replay proof reverting rejected content hash")
	}
}

func TestFailureInputReviewReusesConsistentReportAcrossVolatileRuntimeOutput(t *testing.T) {
	repo, coordinator, evidence, _ := runtimeFailureInputReviewFixture(t, false, false, true)
	o := evidence.Receipt.Evidence.Validation
	check := o.ExecutedChecks[0]
	body1, body2 := "expected 15, got 13 (uptime=0.001)", "expected 0.3, got 0 (uptime=0.001)"
	sum1, sum2 := sha256.Sum256([]byte(body1)), sha256.Sum256([]byte(body2))
	o.CheckFailures = []rc.RuntimeValidationCheckFailure{
		{
			CheckRef: check, CaseRef: check, TargetRef: "input.go", Line: 125,
			DiagnosticHash: hex.EncodeToString(sum1[:]), ComparisonHash: hex.EncodeToString(sum1[:]), AssertionText: body1,
		},
		{
			CheckRef: check, CaseRef: check, TargetRef: "input.go", Line: 130,
			DiagnosticHash: hex.EncodeToString(sum2[:]), ComparisonHash: hex.EncodeToString(sum2[:]), AssertionText: body2,
		},
	}
	for i := range repo.aggregate.OperationReceipts {
		if repo.aggregate.OperationReceipts[i].ExecutionKey == evidence.Receipt.ExecutionKey {
			repo.aggregate.OperationReceipts[i] = evidence.Receipt.Clone()
		}
	}
	for i := range repo.aggregate.ActiveDispatch.OperationExecutions {
		repo.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(*evidence.Receipt)
	}
	got, err := coordinator.commitEvidence(context.Background(), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if got.Aggregate.SemanticPlanning.FailureInputReview == nil {
		t.Fatal("expected initial FailureInputReview to open")
	}
	_, settled := runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputConsistent)
	if settled.SemanticPlanning.FailureInputReview != nil || settled.Facts.Coverage[0].CurrentBindingRef == nil {
		t.Fatalf("expected FailureInputReview to settle while retaining current binding: review=%v binding=%v",
			settled.SemanticPlanning.FailureInputReview, settled.Facts.Coverage[0].CurrentBindingRef)
	}

	op := settled.CompletedDispatches[len(settled.CompletedDispatches)-1].Candidate.Validation.Operations[0].Operation
	prepareCheckUpdate := func(base RuntimeAggregate, failures []rc.RuntimeValidationCheckFailure) (RuntimeAggregate, rc.EvidenceFact) {
		clone := base.CloneRaw()
		clone.Decision.Terminal = nil
		clone.Facts.Repair.RepairAttempts = 1
		clone.Facts.Repair.NoProgressCount = 0
		clone.Facts.Repair.Exhausted = false
		failureCopy := got.Aggregate.Facts.Failure.Clone()
		clone.Facts.Failure = &failureCopy

		fact := clone.Facts.Evidence.Rejected[0]
		oldEventID := string(fact.ID)
		valCopy := fact.Validation.Clone()
		valCopy.CheckFailures = failures
		fact.Validation = &valCopy

		for ri := range clone.OperationReceipts {
			if clone.OperationReceipts[ri].OperationID != op.ID {
				continue
			}
			receipt := clone.OperationReceipts[ri].Clone()
			rVal := valCopy.Clone()
			receipt.Evidence.Validation = &rVal
			clone.OperationReceipts[ri] = receipt
			receiptHash := rc.StableRuntimeOperationReceiptHash(receipt)
			newEventID := common.EvidenceRecordID("runtime-receipt|" + receiptHash)
			fact.ID = newEventID
			clone.Facts.Evidence.Rejected[0] = fact
			factHash := rc.StableRuntimeEvidenceFactHash(fact)
			for pi, pid := range clone.ProcessedEventIDs {
				if pid == oldEventID {
					clone.ProcessedEventIDs[pi] = string(newEventID)
				}
			}
			for di := range clone.CompletedDispatches {
				if clone.CompletedDispatches[di].ID != fact.DispatchID {
					continue
				}
				for ei := range clone.CompletedDispatches[di].OperationExecutions {
					if clone.CompletedDispatches[di].OperationExecutions[ei].OperationID == op.ID {
						clone.CompletedDispatches[di].OperationExecutions[ei].OwnerReceiptHash = receiptHash
						clone.CompletedDispatches[di].OperationExecutions[ei].EvidenceFactID = newEventID
						clone.CompletedDispatches[di].OperationExecutions[ei].EvidenceFactHash = factHash
					}
				}
			}
		}
		return clone, fact
	}

	// Subset check location (line 130 fixed, line 125 still failing) with new volatile hashes -> reuse consistent review.
	body1b := "expected 15, got 13 (uptime=0.999)"
	sum1b := sha256.Sum256([]byte(body1b))
	subset, subsetFact := prepareCheckUpdate(settled, []rc.RuntimeValidationCheckFailure{{
		CheckRef: check, CaseRef: check, TargetRef: "input.go", Line: 125,
		DiagnosticHash: hex.EncodeToString(sum1b[:]), ComparisonHash: hex.EncodeToString(sum1b[:]), AssertionText: body1b,
	}})
	opened, err := openRuntimeFailureInputReview(&subset, subsetFact, op)
	if err != nil || opened || subset.SemanticPlanning.FailureInputReview != nil {
		t.Fatalf("expected consistent review reuse for subset check locations with changed hashes: opened=%v err=%v", opened, err)
	}

	// New unreviewed failure line -> must open fresh FailureInputReview.
	body3 := "expected new check on line 145"
	sum3 := sha256.Sum256([]byte(body3))
	newLine, newFact := prepareCheckUpdate(settled, []rc.RuntimeValidationCheckFailure{{
		CheckRef: check, CaseRef: check, TargetRef: "input.go", Line: 145,
		DiagnosticHash: hex.EncodeToString(sum3[:]), ComparisonHash: hex.EncodeToString(sum3[:]), AssertionText: body3,
	}})
	openedNew, err := openRuntimeFailureInputReview(&newLine, newFact, op)
	if err != nil || !openedNew || newLine.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("expected new unreviewed line to open fresh FailureInputReview: opened=%v err=%v", openedNew, err)
	}
}

func TestFailureInputReviewDoesNotSuppressNewIncompleteChecksOrDifferentDiagnosticClass(t *testing.T) {
	// Subcase 1: prior consistent review with empty IncompleteChecks must NOT suppress a new IncompleteChecks entry.
	repo, coordinator, evidence, _ := runtimeFailureInputReviewFixture(t, false, false, true)
	o := evidence.Receipt.Evidence.Validation
	check := o.ExecutedChecks[0]
	body1 := "expected 15, got 13"
	sum1 := sha256.Sum256([]byte(body1))
	o.CheckFailures = []rc.RuntimeValidationCheckFailure{{
		CheckRef: check, CaseRef: check, TargetRef: "input.go", Line: 125,
		DiagnosticHash: hex.EncodeToString(sum1[:]), ComparisonHash: hex.EncodeToString(sum1[:]), AssertionText: body1,
	}}
	for i := range repo.aggregate.OperationReceipts {
		if repo.aggregate.OperationReceipts[i].ExecutionKey == evidence.Receipt.ExecutionKey {
			repo.aggregate.OperationReceipts[i] = evidence.Receipt.Clone()
		}
	}
	for i := range repo.aggregate.ActiveDispatch.OperationExecutions {
		repo.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(*evidence.Receipt)
	}
	got, err := coordinator.commitEvidence(context.Background(), evidence)
	if err != nil || got.Aggregate.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("expected initial FailureInputReview to open: err=%v", err)
	}
	_, settled := runtimeSubmitFailureInputReportForTest(t, repo, rc.RuntimeValidationInputConsistent)

	op := settled.CompletedDispatches[len(settled.CompletedDispatches)-1].Candidate.Validation.Operations[0].Operation
	prepareUpdate := func(base RuntimeAggregate, mutate func(*RuntimeAggregate, *rc.EvidenceFact, *rc.RuntimeOperationReceipt)) (RuntimeAggregate, rc.EvidenceFact) {
		clone := base.CloneRaw()
		clone.Decision.Terminal = nil
		clone.Facts.Repair.RepairAttempts = 1
		clone.Facts.Repair.NoProgressCount = 0
		clone.Facts.Repair.Exhausted = false
		failureCopy := got.Aggregate.Facts.Failure.Clone()
		clone.Facts.Failure = &failureCopy

		fact := clone.Facts.Evidence.Rejected[0]
		oldEventID := string(fact.ID)
		for ri := range clone.OperationReceipts {
			if clone.OperationReceipts[ri].OperationID != op.ID {
				continue
			}
			receipt := clone.OperationReceipts[ri].Clone()
			mutate(&clone, &fact, &receipt)
			clone.OperationReceipts[ri] = receipt
			receiptHash := rc.StableRuntimeOperationReceiptHash(receipt)
			newEventID := common.EvidenceRecordID("runtime-receipt|" + receiptHash)
			fact.ID = newEventID
			clone.Facts.Evidence.Rejected[0] = fact
			factHash := rc.StableRuntimeEvidenceFactHash(fact)
			for pi, pid := range clone.ProcessedEventIDs {
				if pid == oldEventID {
					clone.ProcessedEventIDs[pi] = string(newEventID)
				}
			}
			for di := range clone.CompletedDispatches {
				if clone.CompletedDispatches[di].ID != fact.DispatchID {
					continue
				}
				for ei := range clone.CompletedDispatches[di].OperationExecutions {
					if clone.CompletedDispatches[di].OperationExecutions[ei].OperationID == op.ID {
						clone.CompletedDispatches[di].OperationExecutions[ei].OwnerReceiptHash = receiptHash
						clone.CompletedDispatches[di].OperationExecutions[ei].EvidenceFactID = newEventID
						clone.CompletedDispatches[di].OperationExecutions[ei].EvidenceFactHash = factHash
					}
				}
			}
		}
		return clone, fact
	}

	incAgg, incFact := prepareUpdate(settled, func(_ *RuntimeAggregate, f *rc.EvidenceFact, r *rc.RuntimeOperationReceipt) {
		val := f.Validation.Clone()
		val.IncompleteChecks = []string{"check-incomplete"}
		f.Validation = &val
		rVal := val.Clone()
		r.Evidence.Validation = &rVal
	})
	if opened, openErr := openRuntimeFailureInputReview(&incAgg, incFact, op); openErr != nil || !opened || incAgg.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("new IncompleteChecks entry was suppressed by prior consistent review: opened=%v err=%v", opened, openErr)
	}

	// Subcase 2: prior consistent review with one ValidationDiagnostic.Class (ValidationDiagnosticContractViolation, empty FailedChecks)
	// must NOT suppress a new failure with a different ValidationDiagnostic.Class (ValidationDiagnosticBuildFailed) at the same location.
	repo2, coordinator2, evidence2, _ := runtimeFailureInputReviewFixture(t, false, false, false)
	contractDiagValue := evidence2.Failure.ValidationDiagnostic.Clone()
	contractDiagValue.Class = rc.ValidationDiagnosticContractViolation
	contractDiagValue.OwnerCode = "protected_input_contract_violation"
	contractDiagValue.RecommendedEvidenceTargetType = rc.ValidationEvidenceTargetValidationInput
	contractDiagValue.FailureLocations = []rc.RuntimeValidationFailureLocation{{TargetRef: "input.go", Line: 125, Message: "protected input violated"}}
	contractDiag := &contractDiagValue
	evidence2.Failure.ValidationDiagnostic = contractDiag
	evidence2.Receipt.Evidence.Validation.FailedChecks = nil
	evidence2.Receipt.Evidence.Validation.CheckFailures = nil
	evidence2.Receipt.Evidence.Validation.IncompleteChecks = []string{"check-contract"}
	evidence2.Receipt.Evidence.Validation.FailureDetailProtocolRef = ""
	contractDiagCopy := contractDiag.Clone()
	evidence2.Receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic = &contractDiagCopy
	for i := range repo2.aggregate.OperationReceipts {
		if repo2.aggregate.OperationReceipts[i].ExecutionKey == evidence2.Receipt.ExecutionKey {
			repo2.aggregate.OperationReceipts[i] = evidence2.Receipt.Clone()
		}
	}
	for i := range repo2.aggregate.ActiveDispatch.OperationExecutions {
		repo2.aggregate.ActiveDispatch.OperationExecutions[i].OwnerReceiptHash = rc.StableRuntimeOperationReceiptHash(*evidence2.Receipt)
	}
	got2, err := coordinator2.commitEvidence(context.Background(), evidence2)
	if err != nil || got2.Aggregate.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("expected contract-violation FailureInputReview to open: err=%v review=%v", err, got2.Aggregate.SemanticPlanning.FailureInputReview)
	}
	_, settled2 := runtimeSubmitFailureInputReportForTest(t, repo2, rc.RuntimeValidationInputConsistent)

	// First verify matching Class + superset IncompleteChecks/locations IS reused cleanly.
	supersetAgg := settled2.CloneRaw()
	supersetAgg.Decision.Terminal = nil
	supersetAgg.Facts.Repair.RepairAttempts = 1
	supersetAgg.Facts.Repair.NoProgressCount = 0
	supersetAgg.Facts.Repair.Exhausted = false
	f2Copy := got2.Aggregate.Facts.Failure.Clone()
	supersetAgg.Facts.Failure = &f2Copy
	if openedSame, sameErr := openRuntimeFailureInputReview(&supersetAgg, supersetAgg.Facts.Evidence.Rejected[0], settled2.CompletedDispatches[len(settled2.CompletedDispatches)-1].Candidate.Validation.Operations[0].Operation); sameErr != nil || openedSame {
		t.Fatalf("expected matching class and location set to reuse consistent review: opened=%v err=%v", openedSame, sameErr)
	}

	// Now change Class to ValidationDiagnosticBuildFailed at the exact same location with empty FailedChecks -> must NOT reuse!
	op2 := settled2.CompletedDispatches[len(settled2.CompletedDispatches)-1].Candidate.Validation.Operations[0].Operation
	diffAgg, diffFact := func() (RuntimeAggregate, rc.EvidenceFact) {
		c := supersetAgg.CloneRaw()
		buildRoute := c.Facts.DefinitionFocuses[0].ValidationFailureRepairConvergence.Routes[0]
		buildRoute.ID = "build-failed-route"
		buildRoute.TriggerDiagnosticClass = rc.ValidationDiagnosticBuildFailed
		buildRoute.TriggerEvidenceTargetType = rc.ValidationEvidenceTargetValidationInput
		buildRoute.TriggerOwnerDiagnosticCode = "build_failed"
		c.Facts.DefinitionFocuses[0].ValidationFailureRepairConvergence.Routes = append(
			c.Facts.DefinitionFocuses[0].ValidationFailureRepairConvergence.Routes,
			buildRoute,
		)
		buildDiag := contractDiag.Clone()
		buildDiag.Class = rc.ValidationDiagnosticBuildFailed
		buildDiag.OwnerCode = "build_failed"
		buildDiag.CommandKind = "go_test"
		buildDiag.ExitCode = 2
		b1, b2, b3 := buildDiag.Clone(), buildDiag.Clone(), buildDiag.Clone()
		c.Facts.Failure.ValidationDiagnostic = &b1
		c.Facts.Failure.OriginalDiagnostic.ValidationDiagnostic = &b2

		fact := c.Facts.Evidence.Rejected[0]
		oldEventID := string(fact.ID)
		val := fact.Validation.Clone()
		val.IncompleteChecks = nil
		fact.Validation = &val

		receipt := c.OperationReceipts[0].Clone()
		rVal := val.Clone()
		receipt.Evidence.Validation = &rVal
		receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic = &b3
		c.OperationReceipts[0] = receipt
		receiptHash := rc.StableRuntimeOperationReceiptHash(receipt)
		newEventID := common.EvidenceRecordID("runtime-receipt|" + receiptHash)
		fact.ID = newEventID
		c.Facts.Evidence.Rejected[0] = fact
		factHash := rc.StableRuntimeEvidenceFactHash(fact)
		for pi, pid := range c.ProcessedEventIDs {
			if pid == oldEventID {
				c.ProcessedEventIDs[pi] = string(newEventID)
			}
		}
		for di := range c.CompletedDispatches {
			for ei := range c.CompletedDispatches[di].OperationExecutions {
				if c.CompletedDispatches[di].OperationExecutions[ei].OperationID == op2.ID {
					c.CompletedDispatches[di].OperationExecutions[ei].OwnerReceiptHash = receiptHash
					c.CompletedDispatches[di].OperationExecutions[ei].EvidenceFactID = newEventID
					c.CompletedDispatches[di].OperationExecutions[ei].EvidenceFactHash = factHash
				}
			}
		}
		return c, fact
	}()
	if openedDiff, diffErr := openRuntimeFailureInputReview(&diffAgg, diffFact, op2); diffErr != nil || !openedDiff || diffAgg.SemanticPlanning.FailureInputReview == nil {
		t.Fatalf("different ValidationDiagnostic.Class at same location was wrongly suppressed: opened=%v err=%v", openedDiff, diffErr)
	}

	// Subcase 3: prior consistent review with superset IncompleteChecks + FailedChecks + Class DOES reuse subset IncompleteChecks.
	settledSuperset := settled.CloneRaw()
	for idx := range settledSuperset.SemanticPlanning.History {
		s := settledSuperset.SemanticPlanning.History[idx].Snapshot.FailureInputReview
		if settledSuperset.SemanticPlanning.History[idx].Reason == rc.RuntimeSemanticPlanningRetirementFailureInputReviewed && s != nil && s.Feedback.Validation != nil {
			s.Feedback.Validation.IncompleteChecks = []string{"check-incomplete", "check-extra"}
		}
	}
	subIncAgg, subIncFact := prepareUpdate(settledSuperset, func(_ *RuntimeAggregate, f *rc.EvidenceFact, r *rc.RuntimeOperationReceipt) {
		val := f.Validation.Clone()
		val.IncompleteChecks = []string{"check-incomplete"}
		f.Validation = &val
		rVal := val.Clone()
		r.Evidence.Validation = &rVal
	})
	if openedSub, subErr := openRuntimeFailureInputReview(&subIncAgg, subIncFact, op); subErr != nil || openedSub || subIncAgg.SemanticPlanning.FailureInputReview != nil {
		t.Fatalf("expected superset IncompleteChecks + FailedChecks + matching Class to reuse consistent review: opened=%v err=%v", openedSub, subErr)
	}
}
