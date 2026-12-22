package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRejectedValidationFeedbackCommitsAtomicallyAndReplaysWithoutDebt(t *testing.T) {
	seed := &durableRuntimeStateRepository{aggregate: validationAggregateWithPreparation(t, func(a *RuntimeAggregate) {
		a.Facts.Focus.RequiredCheckRefs = []string{"workorch-cwi-check-feedback"}
	})}
	sealed := sealCandidateForTest(t, seed, validationCandidate())
	operation := candidateRuntimeOperations(sealed.ActiveDispatch.Candidate)[0]
	binding, found := runtimecontract.CoverageEvidenceBindingForRef(sealed.Facts.Focus.CoverageEvidenceBindings, operation.BindingRefs[0])
	if !found {
		t.Fatal("sealed validation has no proof binding")
	}
	proof, found := runtimecontract.CoverageEvidenceProofForKind(binding, runtimecontract.EvidenceKindValidation)
	if !found || len(proof.ValidationCheckAttestations) == 0 {
		t.Fatalf("fixture requires an exact native check: %+v", proof)
	}
	check := proof.ValidationCheckAttestations[0]
	failure := orchestratorevents.RuntimeOperationFailure(sealed.ActiveDispatch.Transaction, operation.Kind, "test_failed", "native check failed", nil)
	evidence := ExecutionEvidence{EventID: "native-check-rejected", WorkspaceID: sealed.Facts.WorkspaceID, RunID: sealed.Facts.RunID,
		DispatchID: sealed.ActiveDispatch.ID, AuthoritySnapshotID: sealed.ActiveDispatch.Transaction.AuthoritySnapshotID,
		OperationID: operation.ID, Kind: runtimecontract.EvidenceKindValidation, Status: ExecutionEvidenceStatusRejected, Failure: failure,
		Evidence: runtimecontract.RuntimeOperationEvidence{Validation: &runtimecontract.RuntimeValidationObservation{
			RecipeID: proof.ValidationRecipeID, ObservationProtocolRef: check.ObservationProtocolRef,
			FailureDetailProtocolRef: runtimecontract.RuntimeValidationFailureDetailProtocol,
			ExecutedChecks:           []string{check.NativeCheckRef}, FailedChecks: []string{check.NativeCheckRef},
			CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{{CheckRef: check.NativeCheckRef, TargetRef: "checks/a.test", Line: 47, DiagnosticHash: strings.Repeat("a", 64),
				ComparisonHash: strings.Repeat("c", 64), ReportedAssertion: runtimecontract.RuntimeValidationReportedAssertion{Code: "shape_mismatch", ExpectedShape: "object", ObservedShape: "array"}}},
		}},
	}
	attachRuntimeTestOwnerReceipt(t, &seed.aggregate, &evidence)
	for name, mode := range map[string]failureAuthorityCASMode{
		"normal": failureAuthorityCASNormal, "before commit": failureAuthorityCASFailBeforeWrite, "lost response": failureAuthorityCASLoseResponse,
	} {
		t.Run(name, func(t *testing.T) {
			before := cloneRuntimeAggregateForMCPProvenanceTest(t, seed.aggregate)
			repository := &failureAuthorityCASRepository{aggregate: before, mode: mode}
			controller, err := NewRuntimeController(repository)
			if err != nil {
				t.Fatal(err)
			}
			_, err = controller.commitEvidence(context.Background(), evidence)
			if mode == failureAuthorityCASNormal && err != nil {
				t.Fatal(err)
			}
			if mode != failureAuthorityCASNormal && !errors.Is(err, errFailureAuthorityCASCut) {
				t.Fatalf("CAS cut not observed: %v", err)
			}
			if mode == failureAuthorityCASFailBeforeWrite && !reflect.DeepEqual(repository.aggregate, before) {
				t.Fatal("pre-commit failure partially changed feedback or repair debt")
			}
			repository.mode = failureAuthorityCASNormal
			controller, err = NewRuntimeController(repository)
			if err != nil {
				t.Fatal(err)
			}
			committed, err := controller.commitEvidence(context.Background(), evidence)
			if err != nil {
				t.Fatal(err)
			}
			if len(committed.Aggregate.Facts.Evidence.Rejected) != 1 || committed.Aggregate.StateRevision != before.StateRevision+1 {
				t.Fatal("recovery duplicated or lost rejection")
			}
			fact := committed.Aggregate.Facts.Evidence.Rejected[0]
			if fact.Validation == nil || len(fact.Validation.CheckFailures) != 1 || fact.Validation.CheckFailures[0].Line != 47 ||
				runtimecontract.RuntimeValidationFailureOccurrences(committed.Aggregate.Facts.Evidence, fact, committed.Aggregate.Facts.Focus.CoverageEvidenceBindings...) != 1 || committed.Aggregate.Facts.Repair.NoProgressCount != 0 {
				t.Fatalf("recovery lost native facts or counted a replay as repeated failure: observation=%+v repeats=%d debt=%+v", fact.Validation,
					runtimecontract.RuntimeValidationFailureOccurrences(committed.Aggregate.Facts.Evidence, fact, committed.Aggregate.Facts.Focus.CoverageEvidenceBindings...), committed.Aggregate.Facts.Repair)
			}
			if len(fact.CoverageWorkItemIDs) != 0 {
				t.Fatal("failure comparison manufactured CWI credit")
			}
			if fact.Validation.FailureDetailProtocolRef != runtimecontract.RuntimeValidationFailureDetailProtocol ||
				fact.Validation.CheckFailures[0].ComparisonHash != strings.Repeat("c", 64) || fact.Validation.CheckFailures[0].ReportedAssertion.ObservedShape != "array" {
				t.Fatal("owner-private receipt CAS or reload lost diagnostic extension")
			}
			writes, debt := repository.saveAttempts, committed.Aggregate.Facts.Repair
			duplicate, err := controller.commitEvidence(context.Background(), evidence)
			if err != nil || duplicate.Disposition != CommitDispositionDuplicate || repository.saveAttempts != writes || !reflect.DeepEqual(duplicate.Aggregate.Facts.Repair, debt) {
				t.Fatal("duplicate failure feedback consumed repair debt")
			}
		})
	}
}

func TestRejectedValidationRepairDebtSurvivesNewTransactionIdentity(t *testing.T) {
	facts := runtimecontract.RuntimeFacts{WorkspaceID: "ws", RunID: "run", Focus: runtimecontract.CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi"}},
		ConvergencePolicy: runtimecontract.RuntimeConvergencePolicy{MaxRepairAttemptsPerFocus: 4}}
	facts.Focus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{{ID: "binding-cwi", CoverageWorkItemID: "cwi"}}
	operation := runtimecontract.RuntimeOperation{Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}
	for i, outputHash := range []string{"sealed-output-before-repair", "sealed-output-new-closure", "sealed-output-another-closure"} {
		failure := orchestratorevents.RuntimeOperationFailure(runtimecontract.AuthorityTransaction{RequiredOutputHash: outputHash}, operation.Kind, "test_failed", "same check failed", nil)
		fact := runtimecontract.EvidenceFact{ID: common.EvidenceRecordID(outputHash), Kind: runtimecontract.EvidenceKindValidation,
			FocusID: "focus", BindingRefs: []string{"binding-cwi"}, FailureClass: failure.Class, FailureCode: failure.Code, FailureSignature: failure.Signature,
			Validation: &runtimecontract.RuntimeValidationObservation{RecipeID: "recipe", ObservationProtocolRef: "owner/checks/v1", FailedChecks: []string{"check-A"},
				FailureDetailProtocolRef: runtimecontract.RuntimeValidationFailureDetailProtocol,
				// The owner observed the same assertion after a new scratch path
				// and comment-only source delta. Exact receipt identity differs.
				CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{{CheckRef: "check-A", DiagnosticHash: strings.Repeat(string(rune('a'+i)), 64), ComparisonHash: strings.Repeat("c", 64)}},
			}}
		gap := rejectedExecutionAssessmentGap(facts, fact, *failure)
		ledger, err := rejectedExecutionRepairLedger(facts, ExecutionEvidence{EventID: outputHash}, operation, fact, *failure, gap, failure.Signature)
		if err != nil {
			t.Fatal(err)
		}
		if ledger.NoProgressCount != i {
			t.Fatalf("round %d: same check failure erased by new closure: %+v", i, ledger)
		}
		if repairFailureSignatureCount(ledger, failure.Signature) != 1 {
			t.Fatal("transaction signatures were merged instead of compared separately")
		}
		facts.Repair = ledger
		facts.Evidence.Rejected = append(facts.Evidence.Rejected, fact)
	}
	if len(facts.Repair.SignatureCounts) != 3 || facts.Repair.RepairAttempts != 3 {
		t.Fatal("transaction repair accounting changed")
	}
}

func TestValidationFailureSameCauseRepeatCountUsesStructuralFingerprintAndExhaustsAtLimit(t *testing.T) {
	aggregate := RuntimeAggregate{
		Facts: runtimecontract.RuntimeFacts{
			WorkspaceID:       "ws",
			RunID:             "run",
			Focus:             runtimecontract.CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-026"}, CoverageEvidenceBindings: []runtimecontract.CoverageEvidenceBinding{{ID: "binding-cwi", CoverageWorkItemID: "cwi-026"}}},
			ConvergencePolicy: runtimecontract.RuntimeConvergencePolicy{MaxRepairAttemptsPerFocus: 10},
		},
	}
	convergence := runtimecontract.RuntimeValidationFailureRepairConvergence{ID: "conv-1", MaxAttempts: 10}
	diag := &runtimecontract.ValidationFailureDiagnostic{SchemaVersion: runtimecontract.ValidationFailureDiagnosticSchemaVersion, Class: runtimecontract.ValidationDiagnosticTestFailed}
	makeFact := func(idx int, lines []int) runtimecontract.EvidenceFact {
		failures := make([]runtimecontract.RuntimeValidationCheckFailure, 0, len(lines))
		for li, line := range lines {
			ch := byte('a' + idx + li)
			failures = append(failures, runtimecontract.RuntimeValidationCheckFailure{
				CheckRef: "check-metrics", TargetRef: "workorch_validation/input_test.go", Line: line,
				DiagnosticHash: strings.Repeat(string(ch), 64), ComparisonHash: strings.Repeat(string(byte('0'+idx+li)), 64),
			})
		}
		return runtimecontract.EvidenceFact{
			ID: common.EvidenceRecordID(strings.Repeat(string(byte('x'+idx)), 4)), Kind: runtimecontract.EvidenceKindValidation,
			Revision: fmt.Sprintf("evidence-%04d", idx+1), FocusID: "focus", BindingRefs: []string{"binding-cwi"},
			FailureClass: runtimecontract.FailureClassExecutionFailure, FailureCode: "validation_project_stage_failed",
			FailureSignature: strings.Repeat(string(byte('a'+idx)), 16),
			Validation: &runtimecontract.RuntimeValidationObservation{
				RecipeID: "recipe", ObservationProtocolRef: "owner/checks/v1",
				FailureDetailProtocolRef: runtimecontract.RuntimeValidationFailureDetailProtocol,
				FailedChecks:             []string{"check-metrics"},
				CheckFailures:            failures,
			},
		}
	}

	f0 := makeFact(0, []int{125, 130})
	aggregate.Facts.Evidence.Rejected = append(aggregate.Facts.Evidence.Rejected, f0)
	f1 := makeFact(1, []int{125, 130})
	if got := runtimeValidationFailureSameCauseRepeatCount(aggregate, f1, diag); got != 1 {
		t.Fatalf("expected structural same-cause count=1, got %d", got)
	}
	aggregate.Facts.Evidence.Rejected = append(aggregate.Facts.Evidence.Rejected, f1)
	f2 := makeFact(2, []int{125, 130})
	if got := runtimeValidationFailureSameCauseRepeatCount(aggregate, f2, diag); got != 2 {
		t.Fatalf("expected structural same-cause count=2, got %d", got)
	}
	if validationFailureRepairBudgetExhaustedForEvidence(aggregate, f2, diag, convergence) {
		t.Fatal("exhausted prematurely before reaching 3 prior same-cause failures")
	}
	aggregate.Facts.Evidence.Rejected = append(aggregate.Facts.Evidence.Rejected, f2)
	f3 := makeFact(3, []int{125, 130})
	if got := runtimeValidationFailureSameCauseRepeatCount(aggregate, f3, diag); got != 3 {
		t.Fatalf("expected structural same-cause count=3, got %d", got)
	}
	if !validationFailureRepairBudgetExhaustedForEvidence(aggregate, f3, diag, convergence) {
		t.Fatal("expected exhaustion once 3 prior same-cause failures occurred")
	}

	// Progressing by eliminating line 130 changes the structural fingerprint and resets repeat count.
	progressed := makeFact(4, []int{125})
	if got := runtimeValidationFailureSameCauseRepeatCount(aggregate, progressed, diag); got != 0 {
		t.Fatalf("expected partial fix reducing failing lines to have repeat count=0, got %d", got)
	}
}

func TestValidationFailureRepairSeparatesStallAndExhaustion(t *testing.T) {
	makeFact := func(idx int, text string) runtimecontract.EvidenceFact {
		sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
		return runtimecontract.EvidenceFact{
			ID: common.EvidenceRecordID(fmt.Sprintf("ev-%d", idx)), Kind: runtimecontract.EvidenceKindValidation,
			Revision: fmt.Sprintf("evidence-%04d", idx+1), FocusID: "focus", BindingRefs: []string{"binding-cwi"},
			FailureClass: runtimecontract.FailureClassExecutionFailure, FailureCode: "validation_project_stage_failed",
			FailureSignature: fmt.Sprintf("sig-%d", idx),
			Validation: &runtimecontract.RuntimeValidationObservation{
				RecipeID: "recipe", ObservationProtocolRef: "owner/checks/v1",
				FailureDetailProtocolRef: runtimecontract.RuntimeValidationFailureDetailProtocol,
				FailedChecks:             []string{"check-dod"},
				CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{{
					CheckRef: "check-dod", TargetRef: "workorch_validation/input_test.go", Line: 88,
					DiagnosticHash: hex.EncodeToString(sum[:]), ComparisonHash: strings.Repeat(string(byte('0'+idx)), 64),
					AssertionText: text,
				}},
			},
		}
	}
	convergence := runtimecontract.RuntimeValidationFailureRepairConvergence{ID: "conv-1", MaxAttempts: 10}
	diag := &runtimecontract.ValidationFailureDiagnostic{SchemaVersion: runtimecontract.ValidationFailureDiagnosticSchemaVersion, Class: runtimecontract.ValidationDiagnosticTestFailed}
	newAgg := func(attempts int) RuntimeAggregate {
		return RuntimeAggregate{
			Facts: runtimecontract.RuntimeFacts{
				WorkspaceID: "ws", RunID: "run",
				Focus: runtimecontract.CoverageFocus{
					ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-037"},
					CoverageEvidenceBindings: []runtimecontract.CoverageEvidenceBinding{{ID: "binding-cwi", CoverageWorkItemID: "cwi-037"}},
				},
				ConvergencePolicy: runtimecontract.RuntimeConvergencePolicy{MaxRepairAttemptsPerFocus: 10},
				Repair:            runtimecontract.RuntimeRepairLedger{RepairAttempts: attempts},
			},
		}
	}

	// Monotonically shrinking unstructured t.Fatalf must never stall.
	shrinking := newAgg(4)
	for i, msg := range []string{"missing DoD-01, DoD-02, DoD-03, DoD-11", "missing DoD-02, DoD-03, DoD-11", "missing DoD-03, DoD-11", "missing DoD-11"} {
		fact := makeFact(i, msg)
		if got := runtimeValidationFailureSameCauseRepeatCount(shrinking, fact, diag); got != 0 {
			t.Fatalf("shrinking step %d (%q): expected sameCauseRepeat=0, got %d", i, msg, got)
		}
		if stop := evaluateValidationFailureRepairStop(shrinking, fact, diag, convergence); stop.kind != validationFailureRepairStopNone {
			t.Fatalf("shrinking step %d (%q): unexpected stop=%+v", i, msg, stop)
		}
		shrinking.Facts.Evidence.Rejected = append(shrinking.Facts.Evidence.Rejected, fact)
	}

	// Repeated failure differing only in volatile noise must emit validation_failure_repair_stalled.
	stalled := newAgg(4)
	stalled.Facts.Evidence.Rejected = []runtimecontract.EvidenceFact{
		makeFact(0, "missing DoD-11 at 2026-12-21T13:09:53Z path=/tmp/run-1/a ptr=0xc000111111 dur=1.1s pid=10 port=9001"),
		makeFact(1, "missing DoD-11 at 2026-12-21T13:10:53Z path=/tmp/run-2/a ptr=0xc000222222 dur=2.2s pid=20 port=9002"),
		makeFact(2, "missing DoD-11 at 2026-12-21T13:11:53Z path=/tmp/run-3/a ptr=0xc000333333 dur=3.3s pid=30 port=9003"),
	}
	latest := makeFact(3, "missing DoD-11 at 2026-12-21T13:12:53Z path=/tmp/run-4/a ptr=0xc000444444 dur=4.4s pid=40 port=9004")
	stop := evaluateValidationFailureRepairStop(stalled, latest, diag, convergence)
	if stop.kind != validationFailureRepairStopStalled || stop.repeatCount != 3 {
		t.Fatalf("expected stalled decision with repeatCount=3, got %+v", stop)
	}
	if err := markRuntimeValidationFailureRepairStopped(&stalled.Facts, runtimecontract.FailureFact{Class: runtimecontract.FailureClassExecutionFailure, Code: "validation_project_stage_failed", Signature: latest.FailureSignature}, convergence, stop); err != nil {
		t.Fatal(err)
	}
	if stalled.Facts.Failure == nil || stalled.Facts.Failure.Code != "validation_failure_repair_stalled" {
		t.Fatalf("expected validation_failure_repair_stalled code, got %+v", stalled.Facts.Failure)
	}
	for _, want := range []string{"3/3", "signature=sig-3", "repairAttempts=4/10"} {
		if !strings.Contains(stalled.Facts.Failure.Message, want) {
			t.Fatalf("stalled message %q missing %q", stalled.Facts.Failure.Message, want)
		}
	}

	// True RepairAttempts > MaxAttempts must still emit validation_failure_repair_exhausted.
	exhausted := newAgg(11)
	stopExhausted := evaluateValidationFailureRepairStop(exhausted, latest, diag, convergence)
	if stopExhausted.kind != validationFailureRepairStopExhausted {
		t.Fatalf("expected exhausted decision, got %+v", stopExhausted)
	}
	if err := markRuntimeValidationFailureRepairStopped(&exhausted.Facts, runtimecontract.FailureFact{Class: runtimecontract.FailureClassExecutionFailure, Code: "validation_project_stage_failed", Signature: "sig-exp"}, convergence, stopExhausted); err != nil {
		t.Fatal(err)
	}
	if exhausted.Facts.Failure == nil || exhausted.Facts.Failure.Code != "validation_failure_repair_exhausted" {
		t.Fatalf("expected validation_failure_repair_exhausted code, got %+v", exhausted.Facts.Failure)
	}
}
