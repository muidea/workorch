package workorchruntimecontract

import (
	"reflect"
	"testing"
)

func TestDiagnosticRelationPreservesFailureAndCompleteSourceUnion(t *testing.T) {
	b, _ := diagnosticSourceReviewFixture(t)
	o := diagnosticExecutionFixture()
	o.RecipeID = b.ValidationRecipeID
	c := o.ExecutionConjunction
	c.Stages[1].DiagnosticSourceRef = b.InputReview.DiagnosticSources[0].SourceRef
	c.Stages[0].FailedSourceRefs = []string{c.Stages[1].DiagnosticSourceRef}
	for i := range c.Stages {
		c.Stages[i].Stdout.Storage = &RuntimeValidationOutputStorage{Reference: "stdout"}
		c.Stages[i].Stderr.Storage = &RuntimeValidationOutputStorage{Reference: "stderr"}
	}
	for i := range b.CheckAttestations {
		b.CheckAttestations[i].ObservationProtocolRef = o.ObservationProtocolRef
		b.CheckAttestations[i].ExecutionStagesHash = c.RequiredStagesHash
	}
	b.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, b)
	failure := &RuntimeValidationFailureObservation{CandidateTargetRefs: []string{"implementation"}}
	for _, relation := range []RuntimeValidationDiagnosticReproduction{ValidationReproductionExact, ValidationReproductionChanged, ValidationReproductionAbsent} {
		t.Run(string(relation), func(t *testing.T) {
			v := o.Clone()
			s := &v.ExecutionConjunction.Stages[1]
			s.DiagnosticReproduction = relation
			if relation == ValidationReproductionAbsent {
				s.ExitCode, s.KnownFailure, s.PassedTests = 0, false, s.Tests
			}
			if err := ValidateRuntimeValidationDiagnosticFailureObservation(&v, b, []string{"implementation"}, failure, nil); err != nil {
				t.Fatal(err)
			}
			if v.ExecutionConjunction.Complete || !reflect.DeepEqual(v.ExecutionConjunction.Stages[0], c.Stages[0]) {
				t.Fatal("independent outcome replaced original")
			}
			hash := StableRuntimeOperationReceiptHash(RuntimeOperationReceipt{Evidence: RuntimeOperationEvidence{Validation: &v}})
			for _, arm := range []string{"outcome", "relation", "origin", "missing-failed-source", "partial-union", "no-behavior", "raw", "source", "credit"} {
				t.Run(arm, func(t *testing.T) {
					bad := v.Clone()
					stage := &bad.ExecutionConjunction.Stages[1]
					switch arm {
					case "outcome":
						stage.ExitCode = 3
						stage.KnownFailure = false
					case "relation":
						stage.DiagnosticReproduction = "guessed"
					case "origin":
						stage.DiagnosticOriginStageID = "another"
					case "missing-failed-source":
						bad.ExecutionConjunction.Stages[0].FailedSourceRefs = nil
					case "partial-union":
						bad.ExecutionConjunction.Stages[0].FailedSourceRefs = append(bad.ExecutionConjunction.Stages[0].FailedSourceRefs, b.InputReview.DiagnosticSources[1].SourceRef)
					case "no-behavior":
						stage.BehaviorTargetRefs = nil
					case "raw":
						stage.Stdout.Storage = nil
					case "source":
						stage.SourceAfter = StableRuntimeValidationExecutionStagesHash(nil)
					case "credit":
						bad.ProofClass = RuntimeValidationProofBehavioral
					}
					if bad.ValidateFailureDetails() == nil && ValidateRuntimeValidationDiagnosticFailureObservation(&bad, b, []string{"implementation"}, failure, nil) == nil {
						t.Fatal("incomplete repair facts accepted")
					}
					if StableRuntimeOperationReceiptHash(RuntimeOperationReceipt{Evidence: RuntimeOperationEvidence{Validation: &bad}}) == hash {
						t.Fatal("mutation not bound to receipt")
					}
				})
			}
		})
	}
}

func TestDirectOriginStage3DiagnosticContractAndGuardrails(t *testing.T) {
	binding, _ := diagnosticSourceReviewFixture(t)
	sourceRef := binding.InputReview.DiagnosticSources[0].SourceRef
	secondRef := binding.InputReview.DiagnosticSources[1].SourceRef

	makeBase := func(requireBehavior bool) (RuntimeValidationObservation, RuntimeValidationProofRequirementBinding, *RuntimeValidationFailureObservation, *ValidationFailureDiagnostic) {
		o := diagnosticExecutionFixture()
		o.RecipeID = binding.ValidationRecipeID
		c := o.ExecutionConjunction
		for i := range c.Stages {
			c.Stages[i].Stdout.Storage = &RuntimeValidationOutputStorage{Reference: "stdout"}
			c.Stages[i].Stderr.Storage = &RuntimeValidationOutputStorage{Reference: "stderr"}
		}
		c.Stages[0].ExitCode, c.Stages[0].KnownFailure, c.Stages[0].PassedTests = 0, false, c.Stages[0].Tests
		c.Stages[0].FailedSourceRefs = nil
		c.Stages[1].FailedSourceRefs = []string{sourceRef}
		c.Stages[1].DiagnosticSourceRef = sourceRef
		c.Stages[1].DiagnosticOriginStageID = c.Stages[1].Identity.ID
		c.Stages[1].DiagnosticIsolationRef = ""
		c.Stages[1].DiagnosticReproduction = ValidationReproductionDirectOrigin

		b := binding.Clone()
		var diag *ValidationFailureDiagnostic
		var failure *RuntimeValidationFailureObservation
		scope := []string{"implementation"}
		if requireBehavior {
			c.Stages[1].BehaviorTargetRefs = []string{"implementation"}
			c.BehaviorTargetRefs = []string{"implementation"}
			for i := range b.CheckAttestations {
				b.CheckAttestations[i].ObservationProtocolRef = o.ObservationProtocolRef
				b.CheckAttestations[i].ExecutionStagesHash = c.RequiredStagesHash
			}
			b.InputReview.ExecutionPlan = nil
			b.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, b)
			failure = &RuntimeValidationFailureObservation{CandidateTargetRefs: []string{"implementation"}}
		} else {
			identities := []RuntimeValidationExecutionStageIdentity{
				c.Stages[0].Identity,
				{ID: c.Stages[1].Identity.ID, Scope: c.Stages[1].Identity.Scope, RequireTests: true, RequireBehavior: false},
			}
			c.Stages[1].Identity = identities[1]
			c.RequiredStagesHash = StableRuntimeValidationExecutionStagesHash(identities)
			c.Stages[1].BehaviorTargetRefs = nil
			c.BehaviorTargetRefs = nil
			for i := range b.CheckAttestations {
				b.CheckAttestations[i].ObservationProtocolRef = o.ObservationProtocolRef
				b.CheckAttestations[i].ExecutionStagesHash = c.RequiredStagesHash
			}
			b.InputReview.ExecutionPlan = &RuntimeValidationExecutionPlan{
				Stages: []RuntimeValidationPlannedStage{
					{Identity: identities[0], Command: "owner-tool", Args: []string{"test"}},
					{Identity: identities[1], Command: "owner-tool", Args: []string{"test"}, RequiredCheckRefs: append([]string(nil), b.RequiredCheckRefs...)},
				},
			}
			b.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, b)
			diag = &ValidationFailureDiagnostic{
				SchemaVersion:                 ValidationFailureDiagnosticSchemaVersion,
				Class:                         ValidationDiagnosticTestFailed,
				OwnerCode:                     "non_behavior_check_failed",
				Reason:                        "artifact check failed",
				RecommendedEvidenceTargetType: ValidationEvidenceTargetFailureSurface,
				Stage:                         c.Stages[1].Identity.ID,
				Operation:                     RuntimeBlockKindManagedValidationSession,
				CommandKind:                   "owner-tool",
				ExitCode:                      1,
				TargetRefs:                    []string{"implementation"},
			}
			failure = &RuntimeValidationFailureObservation{
				DiagnosticClass:     diag.Class,
				CandidateTargetRefs: []string{"implementation"},
				DiagnosticHash:      StableRuntimeValidationFailureObservationDiagnosticHash(*diag, scope),
			}
		}
		return o, b, failure, diag
	}

	t.Run("valid_behavior_direct_origin", func(t *testing.T) {
		o, b, failure, diag := makeBase(true)
		if err := o.ValidateFailureDetails(); err != nil {
			t.Fatalf("valid direct_origin failed details: %v", err)
		}
		if err := ValidateRuntimeValidationDiagnosticFailureObservation(&o, b, []string{"implementation"}, failure, diag); err != nil {
			t.Fatalf("valid direct_origin rejected by failure observation gate: %v", err)
		}
		fb := ProjectRuntimeValidationExecutionFeedback(&o)
		if fb == nil || fb.Validate() != nil || len(fb.DiagnosticComparisons) != 1 {
			t.Fatalf("expected valid DiagnosticComparisons for direct_origin, got %+v", fb)
		}
		comp := fb.DiagnosticComparisons[0]
		if comp.StageID != comp.OriginStageID || comp.Reproduction != ValidationReproductionDirectOrigin || comp.SourceRef != sourceRef {
			t.Fatalf("unexpected direct_origin comparison: %+v", comp)
		}
	})

	t.Run("valid_non_behavior_direct_origin", func(t *testing.T) {
		o, b, failure, diag := makeBase(false)
		if err := o.ValidateFailureDetails(); err != nil {
			t.Fatalf("valid non-behavior direct_origin failed details: %v", err)
		}
		if err := ValidateRuntimeValidationDiagnosticFailureObservation(&o, b, []string{"implementation"}, failure, diag); err != nil {
			t.Fatalf("valid non-behavior direct_origin rejected by failure observation gate: %v", err)
		}
		fb := ProjectRuntimeValidationExecutionFeedback(&o)
		if fb == nil || fb.Validate() != nil || len(fb.DiagnosticComparisons) != 1 {
			t.Fatalf("expected valid DiagnosticComparisons for non-behavior direct_origin, got %+v", fb)
		}
	})

	t.Run("comparison_guardrails", func(t *testing.T) {
		if err := validateRuntimeValidationDiagnosticComparisons([]RuntimeValidationDiagnosticComparison{{
			StageID: "stage-1", OriginStageID: "stage-1", SourceRef: sourceRef, ExitCode: 1, Reproduction: ValidationReproductionExact,
		}}); err == nil {
			t.Fatal("expected StageID == OriginStageID with ValidationReproductionExact to be rejected")
		}
		if err := validateRuntimeValidationDiagnosticComparisons([]RuntimeValidationDiagnosticComparison{{
			StageID: "stage-2", OriginStageID: "stage-1", SourceRef: sourceRef, ExitCode: 1, Reproduction: ValidationReproductionDirectOrigin,
		}}); err == nil {
			t.Fatal("expected StageID != OriginStageID with ValidationReproductionDirectOrigin to be rejected")
		}
	})

	tamperCases := []string{
		"complete",
		"no-require-tests",
		"isolation-ref-set",
		"wrong-origin-stage-id",
		"failed-sources-empty",
		"failed-sources-two",
		"failed-source-mismatch",
		"non-final-stage",
		"timed-out",
		"behavior-required-empty",
		"non-behavior-nonempty",
		"missing-stdout-storage",
	}
	for _, tc := range tamperCases {
		t.Run("tamper_"+tc, func(t *testing.T) {
			requireBehavior := tc != "non-behavior-nonempty"
			o, b, failure, diag := makeBase(requireBehavior)
			c := o.ExecutionConjunction
			s := &c.Stages[1]
			switch tc {
			case "complete":
				c.Complete = true
			case "no-require-tests":
				s.Identity.RequireTests = false
			case "isolation-ref-set":
				s.DiagnosticIsolationRef = "copy-one"
			case "wrong-origin-stage-id":
				s.DiagnosticOriginStageID = c.Stages[0].Identity.ID
			case "failed-sources-empty":
				s.FailedSourceRefs = nil
			case "failed-sources-two":
				s.FailedSourceRefs = []string{sourceRef, secondRef}
			case "failed-source-mismatch":
				s.FailedSourceRefs = []string{secondRef}
			case "non-final-stage":
				trailing := c.Stages[0]
				trailing.Identity.ID = "trailing-stage"
				c.Stages = append(c.Stages, trailing)
			case "timed-out":
				s.TimedOut = true
			case "behavior-required-empty":
				s.BehaviorTargetRefs = nil
				c.BehaviorTargetRefs = nil
			case "non-behavior-nonempty":
				s.BehaviorTargetRefs = []string{"implementation"}
			case "missing-stdout-storage":
				s.Stdout.Storage = nil
			}
			errDetails := o.ValidateFailureDetails()
			errObs := ValidateRuntimeValidationDiagnosticFailureObservation(&o, b, []string{"implementation"}, failure, diag)
			if errDetails == nil && errObs == nil {
				t.Fatalf("expected tamper case %q to be rejected", tc)
			}
		})
	}
}
