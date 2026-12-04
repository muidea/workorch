package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestRuntimeValidationExecutionConjunctionFailedBuildInputRefsAndBodies(t *testing.T) {
	binding, _ := diagnosticSourceReviewFixture(t)
	helperBody := "package delivery\nfunc helperForTest() int { return 4 }\n"
	helperFile := RuntimeValidationInputReviewFile{
		TargetRef:   "delivery/helper_test.go",
		Content:     helperBody,
		ContentHash: RuntimeValidationInputContentHash(helperBody),
	}
	original := diagnosticExecutionFixture()
	original.ExecutionConjunction.Stages = original.ExecutionConjunction.Stages[:1]
	original.ExecutionConjunction.Stages[0].Identity.ID = "project-test"
	original.ExecutionConjunction.Stages[0].Identity.RequireBehavior = false
	original.ExecutionConjunction.Stages[0].FailedSourceRefs = nil
	original.ExecutionConjunction.Stages[0].FailedBuildInputRefs = []string{helperFile.TargetRef}
	original.ExecutionConjunction.FailedSourceInputs = []RuntimeValidationInputReviewFile{helperFile}
	original.ExecutionConjunction.RequiredStagesHash = StableRuntimeValidationExecutionStagesHash([]RuntimeValidationExecutionStageIdentity{original.ExecutionConjunction.Stages[0].Identity})
	original.RecipeID = binding.ValidationRecipeID
	for i := range binding.CheckAttestations {
		binding.CheckAttestations[i].ObservationProtocolRef = original.ObservationProtocolRef
		binding.CheckAttestations[i].ExecutionStagesHash = original.ExecutionConjunction.RequiredStagesHash
	}
	binding.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)

	if err := original.ExecutionConjunction.Validate(); err != nil {
		t.Fatalf("helper-only FailedBuildInputRefs rejected: %v", err)
	}
	scope := []string{binding.InputReview.Files[0].TargetRef, helperFile.TargetRef}
	if err := ValidateRuntimeValidationDiagnosticExecution(original, binding, scope); err != nil {
		t.Fatalf("valid FailedBuildInputRefs body provenance rejected: %v", err)
	}

	cloned := original.Clone()
	cloned.ExecutionConjunction.Stages[0].FailedBuildInputRefs[0] = "changed_test.go"
	if original.ExecutionConjunction.Stages[0].FailedBuildInputRefs[0] != helperFile.TargetRef {
		t.Fatal("ValidationObservation clone aliased FailedBuildInputRefs")
	}

	raw, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded RuntimeValidationObservation
	if err := json.Unmarshal(raw, &reloaded); err != nil || !reflect.DeepEqual(reloaded, original) {
		t.Fatalf("FailedBuildInputRefs roundtrip mismatch: %v", err)
	}

	for name, mutate := range map[string]func(*RuntimeValidationObservation){
		"complete_stage": func(o *RuntimeValidationObservation) {
			o.ExecutionConjunction.Complete = true
		},
		"unsorted_refs": func(o *RuntimeValidationObservation) {
			o.ExecutionConjunction.Stages[0].FailedBuildInputRefs = []string{"z_test.go", "a_test.go"}
		},
		"missing_body": func(o *RuntimeValidationObservation) {
			o.ExecutionConjunction.FailedSourceInputs = nil
		},
		"hash_mismatch_against_native_source": func(o *RuntimeValidationObservation) {
			o.ExecutionConjunction.NativeSources = []RuntimeValidationDiagnosticSource{{
				SourceRef:        "source-helper",
				NativeCaseRef:    "fixture/delivery/TestHelper",
				InputTargetRef:   helperFile.TargetRef,
				InputContentHash: strings.Repeat("f", 64),
			}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := original.Clone()
			mutate(&bad)
			if bad.ExecutionConjunction.Validate() == nil && ValidateRuntimeValidationDiagnosticExecution(bad, binding, scope) == nil {
				t.Fatalf("invalid FailedBuildInputRefs case %q unexpectedly accepted", name)
			}
		})
	}

	if err := ValidateRuntimeValidationDiagnosticExecution(original, binding, []string{binding.InputReview.Files[0].TargetRef}); err == nil {
		t.Fatal("out-of-scope FailedBuildInputRefs accepted")
	}
}

func TestRuntimeValidationDiagnosticFeedbackFailureLocationsProjection(t *testing.T) {
	locations := []RuntimeValidationFailureLocation{
		{TargetRef: " internal/proxy/proxy_test.go ", Line: 213, Column: 19, Message: " conversion from untyped int to string "},
	}
	f := RuntimeFeedback{
		Domain:         RuntimeFeedbackDomainOperation,
		StableCategory: RuntimeFeedbackCategorySemanticRejection,
		WorkspaceID:    "ws",
		RunID:          "run",
		DispatchID:     "dispatch",
		OriginalDiagnostic: &RuntimeOriginalDiagnostic{
			SchemaVersion:   RuntimeOriginalDiagnosticSchemaCurrent,
			OwnerModuleID:   RuntimeModuleShell,
			OriginalClass:   "execution_failure",
			OriginalCode:    "validation_project_stage_failed",
			OriginalMessage: "stage failed",
			Signature:       "sig-1",
			ValidationDiagnostic: &ValidationFailureDiagnostic{
				Class:                         ValidationDiagnosticBuildFailed,
				OwnerCode:                     "validation_input_compile_failed",
				RecommendedEvidenceTargetType: ValidationEvidenceTargetValidationInput,
				CommandKind:                   "go",
				ExitCode:                      1,
				FailureLocations:              locations,
			},
		},
	}
	d, err := ProjectRuntimeSemanticExecutionDiagnostic(&f, RuntimeModuleShell)
	if err != nil {
		t.Fatalf("projection failed: %v", err)
	}
	if len(d.ValidationDiagnostic.FailureLocations) != 1 ||
		d.ValidationDiagnostic.FailureLocations[0].TargetRef != "internal/proxy/proxy_test.go" ||
		d.ValidationDiagnostic.FailureLocations[0].Line != 213 ||
		d.ValidationDiagnostic.FailureLocations[0].Message != "conversion from untyped int to string" {
		t.Fatalf("unexpected projected FailureLocations: %+v", d.ValidationDiagnostic.FailureLocations)
	}

	clone := d.Clone()
	clone.ValidationDiagnostic.FailureLocations[0].Line = 999
	if d.ValidationDiagnostic.FailureLocations[0].Line != 213 {
		t.Fatal("Clone aliased ValidationDiagnostic.FailureLocations")
	}

	invalid := d.Clone()
	invalid.ValidationDiagnostic.FailureLocations[0].Line = 0
	if invalid.Validate(RuntimeModuleShell) == nil {
		t.Fatal("invalid FailureLocation Line=0 accepted")
	}

	tooLong := d.Clone()
	tooLong.ValidationDiagnostic.FailureLocations[0].Message = strings.Repeat("x", RuntimeValidationFailureLocationMessageMax+1)
	if tooLong.Validate(RuntimeModuleShell) == nil {
		t.Fatal("over-length FailureLocation message accepted")
	}

	other := f.CloneOriginal()
	other.OriginalDiagnostic.ValidationDiagnostic.FailureLocations[0].Line = 220
	otherDiag, err := ProjectRuntimeSemanticExecutionDiagnostic(&other, RuntimeModuleShell)
	if err != nil || otherDiag.FeedbackHash == d.FeedbackHash {
		t.Fatal("FailureLocations change did not alter FeedbackHash")
	}
}

func TestRuntimeValidationFailureFingerprintAndInputReviewForBuildInputs(t *testing.T) {
	diagnostic := ValidationFailureDiagnostic{
		SchemaVersion:                 ValidationFailureDiagnosticSchemaVersion,
		Class:                         ValidationDiagnosticBuildFailed,
		OwnerCode:                     "validation_input_compile_failed",
		RecommendedEvidenceTargetType: ValidationEvidenceTargetValidationInput,
		Stage:                         "project-test",
		Operation:                     RuntimeBlockKindManagedValidationSession,
		CommandKind:                   "go",
		ExitCode:                      1,
		FailureLocations: []RuntimeValidationFailureLocation{
			{TargetRef: "internal/proxy/proxy_test.go", Line: 213, Column: 19, Message: "conversion from untyped int to string"},
		},
	}
	if !RuntimeValidationDiagnosticIsProtectedInputCompileFailure(&diagnostic) {
		t.Fatal("expected build input diagnostic helper to return true")
	}
	withRepair := diagnostic.Clone()
	withRepair.InputRepair = &RuntimeValidationInputRepair{}
	if RuntimeValidationDiagnosticIsProtectedInputCompileFailure(&withRepair) {
		t.Fatal("attested symbol-case auto-repair must stay outside protected input review")
	}

	binding := CoverageEvidenceBinding{ID: "binding-1", CoverageWorkItemID: "cwi-1"}
	fact := EvidenceFact{
		ID:           "ev-1",
		Kind:         EvidenceKindValidation,
		BindingRefs:  []string{"binding-1"},
		FailureClass: FailureClassExecutionFailure,
		FailureCode:  "validation_project_stage_failed",
		Validation:   &RuntimeValidationObservation{RecipeID: "recipe-1", ObservationProtocolRef: "shell/go-test-json/project-multi-failure-behavior"},
	}
	fp1 := RuntimeValidationFailureFingerprintForDiagnostic(fact, &diagnostic, binding)
	if fp1 == "" {
		t.Fatal("expected non-empty build input fingerprint")
	}
	shifted := diagnostic.Clone()
	shifted.FailureLocations[0].Line = 250
	shifted.FailureLocations[0].Column = 4
	if RuntimeValidationFailureFingerprintForDiagnostic(fact, &shifted, binding) != fp1 {
		t.Fatal("line/column shift alone forged a distinct failure fingerprint")
	}
	changedMsg := diagnostic.Clone()
	changedMsg.FailureLocations[0].Message = "undefined: MissingSymbol"
	if RuntimeValidationFailureFingerprintForDiagnostic(fact, &changedMsg, binding) == fp1 {
		t.Fatal("message change did not alter build input fingerprint")
	}

	// Verify RuntimeValidationFailureInputReview.Validate allows build-input diagnostic with empty FailedChecks.
	_, document, _, reviewBinding := semanticInputReviewFixture(t)
	fb := RuntimeFeedback{
		Domain:         RuntimeFeedbackDomainOperation,
		StableCategory: RuntimeFeedbackCategorySemanticRejection,
		WorkspaceID:    "ws",
		RunID:          "run",
		DispatchID:     "dispatch",
		OriginalDiagnostic: &RuntimeOriginalDiagnostic{
			SchemaVersion:        RuntimeOriginalDiagnosticSchemaCurrent,
			OwnerModuleID:        RuntimeModuleShell,
			OriginalClass:        "execution_failure",
			OriginalCode:         "validation_project_stage_failed",
			OriginalMessage:      "stage failed",
			Signature:            "sig-build-input",
			ValidationDiagnostic: &diagnostic,
		},
	}
	projectedDiag, err := ProjectRuntimeSemanticExecutionDiagnostic(&fb, RuntimeModuleShell)
	if err != nil {
		t.Fatal(err)
	}
	prevReport := document.Proposals[1].ValidationInputReview.Clone()
	prevReport.SubjectHash = reviewBinding.InputReview.Hash
	prevFeedback, err := ProjectRuntimeValidationInputReviewFeedback("runtime-input-review-1", reviewBinding, prevReport)
	if err != nil {
		t.Fatal(err)
	}
	feedback := RuntimeSemanticExecutionFeedback{
		PreviousInputReview: &prevFeedback,
		WorkspaceID:         "ws",
		RunID:               "run",
		DefinitionRevision:  "def-rev",
		StartupInputHash:    "startup-hash",
		ManifestHash:        "manifest-hash",
		CoverageWorkItemID:  reviewBinding.CoverageWorkItemID,
		FailedFocusID:       "focus-1",
		FailureSignature:    "sig-build-input",
		OwnerModuleID:       RuntimeModuleShell,
		OperationKind:       RuntimeBlockKindManagedValidationSession,
		EvidenceID:          "ev-1",
		EvidenceRevision:    "runtime-evidence-1",
		DispatchID:          "dispatch",
		OperationID:         "op-1",
		ReceiptRef:          "receipt-1",
		ReceiptHash:         "receipt-hash",
		Validation:          ProjectRuntimeValidationExecutionFeedback(fact.Validation),
		Diagnostic:          projectedDiag,
	}
	feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(feedback)
	review := RuntimeValidationFailureInputReview{
		BindingRef:         RuntimeCWIBindingRef{BindingID: "b1", BindingHash: "bh1", FocusID: "f1", SemanticManifestHash: "manifest-hash"},
		SubjectHash:        reviewBinding.InputReview.Hash,
		FailureFingerprint: fp1,
		EvidenceHash:       strings.Repeat("a", 64),
		Feedback:           feedback,
	}
	if err := review.Validate(); err != nil {
		t.Fatalf("valid build-input FailureInputReview rejected: %v", err)
	}

	truncated := review.Clone()
	truncated.Feedback.Validation.FailureDetailsIncomplete = true
	truncated.Feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(truncated.Feedback)
	if truncated.Validate() == nil {
		t.Fatal("incomplete validation feedback accepted for build-input review")
	}

	noLocations := review.Clone()
	noLocations.Feedback.Diagnostic.ValidationDiagnostic.FailureLocations = nil
	noLocations.Feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(noLocations.Feedback)
	if noLocations.Validate() == nil {
		t.Fatal("empty FailedChecks without FailureLocations accepted for FailureInputReview")
	}
}

func TestValidateRuntimeValidationPrerequisiteFailureAllowsStage3BuildInputWithoutRepairSurface(t *testing.T) {
	binding, _ := diagnosticSourceReviewFixture(t)
	original := diagnosticExecutionFixture()
	c := original.ExecutionConjunction
	for i := range c.Stages {
		c.Stages[i].Stdout.Storage = &RuntimeValidationOutputStorage{Reference: "owner-stdout"}
		c.Stages[i].Stderr.Storage = &RuntimeValidationOutputStorage{Reference: "owner-stderr"}
	}
	c.Stages[0].FailedSourceRefs = nil
	c.Stages[0].ExitCode = 0
	c.Stages[0].KnownFailure = false
	c.Stages[0].TerminalComplete = true
	c.Stages[1].Identity.RequireBehavior = true
	c.Stages[1].KnownFailure = true
	c.Stages[1].ExitCode = 1
	c.Stages[1].FailureCode = "validation_project_stage_failed"
	c.Stages[1].DiagnosticSourceRef = ""
	c.Stages[1].DiagnosticOriginStageID = ""
	c.Stages[1].DiagnosticIsolationRef = ""
	c.Stages[1].DiagnosticReproduction = ""
	c.Stages[1].BehaviorTargetRefs = nil
	c.BehaviorTargetRefs = nil
	c.RequiredStagesHash = StableRuntimeValidationExecutionStagesHash([]RuntimeValidationExecutionStageIdentity{
		c.Stages[0].Identity, c.Stages[1].Identity,
	})
	original.RecipeID = binding.ValidationRecipeID
	for i := range binding.CheckAttestations {
		binding.CheckAttestations[i].ObservationProtocolRef = c.ProtocolRef
		binding.CheckAttestations[i].ExecutionStagesHash = c.RequiredStagesHash
	}
	binding.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)

	diag := ValidationFailureDiagnostic{
		SchemaVersion:                 ValidationFailureDiagnosticSchemaVersion,
		Class:                         ValidationDiagnosticBuildFailed,
		OwnerCode:                     "validation_input_compile_failed",
		RecommendedEvidenceTargetType: ValidationEvidenceTargetValidationInput,
		Stage:                         c.Stages[1].Identity.ID,
		Operation:                     RuntimeBlockKindManagedValidationSession,
		CommandKind:                   "go",
		ExitCode:                      1,
		FailureLocations: []RuntimeValidationFailureLocation{
			{TargetRef: binding.InputReview.Files[0].TargetRef, Line: 3, Column: 1, Message: "undefined: Missing"},
		},
	}
	scope := []string{binding.InputReview.Files[0].TargetRef, "deliverable.go"}
	if err := ValidateRuntimeValidationDiagnosticFailureObservation(&original, binding, scope, nil, &diag); err != nil {
		t.Fatalf("Stage 3 protected-input compile failure rejected: %v", err)
	}

	borrowed := RuntimeValidationFailureObservation{
		DiagnosticClass:     diag.Class,
		CandidateTargetRefs: []string{binding.InputReview.Files[0].TargetRef},
		DiagnosticHash:      StableRuntimeValidationFailureObservationDiagnosticHash(diag, scope),
	}
	if err := ValidateRuntimeValidationDiagnosticFailureObservation(&original, binding, scope, &borrowed, &diag); err == nil {
		t.Fatal("protected-input compile failure accepted non-nil structured repair observation")
	}

	deliverableDiag := diag.Clone()
	deliverableDiag.RecommendedEvidenceTargetType = ValidationEvidenceTargetFailureSurface
	deliverableDiag.OwnerCode = "source_compile_failed"
	if err := ValidateRuntimeValidationDiagnosticFailureObservation(&original, binding, scope, nil, &deliverableDiag); err == nil {
		t.Fatal("Stage 3 RequireBehavior stage accepted non-input failure_surface build diagnostic")
	}
}

// Keep unused import check happy if needed
var _ = common.CoverageWorkItemID("")

func TestRuntimeValidationFailureFingerprintAndInputReviewForUnobservedSupplement(t *testing.T) {
	diag := ValidationFailureDiagnostic{
		SchemaVersion:                 ValidationFailureDiagnosticSchemaVersion,
		Class:                         ValidationDiagnosticOutputInconclusive,
		Unavailability:                ValidationDiagnosticBehaviorUnobserved,
		OwnerCode:                     "validation_workspace_behavior_supplement_unobserved",
		RecommendedEvidenceTargetType: ValidationEvidenceTargetValidationOutput,
		Stage:                         "reviewed-cwi-behavior",
		Operation:                     RuntimeBlockKindManagedValidationSession,
		CommandKind:                   "go",
		ExitCode:                      1,
	}
	obs := &RuntimeValidationObservation{
		RecipeID:               "recipe-1",
		ObservationProtocolRef: "shell/go-test-json/project-multi-failure-behavior",
		IncompleteChecks:       []string{"check-1"},
	}
	if !RuntimeValidationDiagnosticIsUnobservedSupplementInput(&diag, obs) {
		t.Fatal("expected valid unobserved supplement predicate to return true")
	}
	for name, checkFn := range map[string]func() bool{
		"nil_diag": func() bool { return RuntimeValidationDiagnosticIsUnobservedSupplementInput(nil, obs) },
		"nil_obs":  func() bool { return RuntimeValidationDiagnosticIsUnobservedSupplementInput(&diag, nil) },
		"timed_out": func() bool {
			d := diag.Clone()
			d.TimedOut = true
			return RuntimeValidationDiagnosticIsUnobservedSupplementInput(&d, obs)
		},
		"with_addition": func() bool {
			d := diag.Clone()
			d.InputAddition = RuntimeValidationInputAddition{RequiredCheckRef: "c", NativeCheckRef: "TestC", TargetRef: "x_test.go", ContentContractRef: "ref", ContentRequirements: "req"}
			return RuntimeValidationDiagnosticIsUnobservedSupplementInput(&d, obs)
		},
		"with_failed_checks": func() bool {
			o := obs.Clone()
			o.FailedChecks = []string{"check-1"}
			return RuntimeValidationDiagnosticIsUnobservedSupplementInput(&diag, &o)
		},
		"no_incomplete": func() bool {
			o := obs.Clone()
			o.IncompleteChecks = nil
			return RuntimeValidationDiagnosticIsUnobservedSupplementInput(&diag, &o)
		},
		"output_truncated": func() bool {
			o := obs.Clone()
			o.OutputTruncated = true
			return RuntimeValidationDiagnosticIsUnobservedSupplementInput(&diag, &o)
		},
		"details_truncated": func() bool {
			o := obs.Clone()
			o.FailureDetailsTruncated = true
			return RuntimeValidationDiagnosticIsUnobservedSupplementInput(&diag, &o)
		},
	} {
		if checkFn() {
			t.Fatalf("predicate case %q unexpectedly returned true", name)
		}
	}

	binding := CoverageEvidenceBinding{ID: "binding-1", CoverageWorkItemID: "cwi-1"}
	fact := EvidenceFact{
		ID:               "ev-supp-1",
		Kind:             EvidenceKindValidation,
		BindingRefs:      []string{"binding-1"},
		FailureClass:     FailureClassExecutionFailure,
		FailureCode:      "validation_project_stage_failed",
		FailureSignature: "sig-unobserved-supp",
		Validation:       obs,
	}
	fp1 := RuntimeValidationFailureFingerprintForDiagnostic(fact, &diag, binding)
	if fp1 == "" {
		t.Fatal("expected non-empty unobserved supplement fingerprint")
	}
	if RuntimeValidationFailureFingerprintForDiagnostic(fact, &diag, binding) != fp1 {
		t.Fatal("unobserved supplement fingerprint is not deterministic")
	}
	changedObs := obs.Clone()
	changedObs.IncompleteChecks = []string{"check-2"}
	changedIncomplete := fact
	changedIncomplete.Validation = &changedObs
	if RuntimeValidationFailureFingerprintForDiagnostic(changedIncomplete, &diag, binding) == fp1 {
		t.Fatal("changing IncompleteChecks did not alter unobserved supplement fingerprint")
	}
	changedCode := diag.Clone()
	changedCode.OwnerCode = "other_unobserved_code"
	if RuntimeValidationFailureFingerprintForDiagnostic(fact, &changedCode, binding) == fp1 {
		t.Fatal("changing OwnerCode did not alter unobserved supplement fingerprint")
	}

	_, document, _, reviewBinding := semanticInputReviewFixture(t)
	fb := RuntimeFeedback{
		Domain:         RuntimeFeedbackDomainOperation,
		StableCategory: RuntimeFeedbackCategorySemanticRejection,
		WorkspaceID:    "ws",
		RunID:          "run",
		DispatchID:     "dispatch",
		OriginalDiagnostic: &RuntimeOriginalDiagnostic{
			SchemaVersion:        RuntimeOriginalDiagnosticSchemaCurrent,
			OwnerModuleID:        RuntimeModuleShell,
			OriginalClass:        "execution_failure",
			OriginalCode:         "validation_project_stage_failed",
			OriginalMessage:      "stage failed",
			Signature:            "sig-unobserved-supp",
			ValidationDiagnostic: &diag,
		},
	}
	projectedDiag, err := ProjectRuntimeSemanticExecutionDiagnostic(&fb, RuntimeModuleShell)
	if err != nil {
		t.Fatal(err)
	}
	prevReport := document.Proposals[1].ValidationInputReview.Clone()
	prevReport.SubjectHash = reviewBinding.InputReview.Hash
	prevFeedback, err := ProjectRuntimeValidationInputReviewFeedback("runtime-input-review-1", reviewBinding, prevReport)
	if err != nil {
		t.Fatal(err)
	}
	feedback := RuntimeSemanticExecutionFeedback{
		PreviousInputReview: &prevFeedback,
		WorkspaceID:         "ws",
		RunID:               "run",
		DefinitionRevision:  "def-rev",
		StartupInputHash:    "startup-hash",
		ManifestHash:        "manifest-hash",
		CoverageWorkItemID:  reviewBinding.CoverageWorkItemID,
		FailedFocusID:       "focus-1",
		FailureSignature:    "sig-unobserved-supp",
		OwnerModuleID:       RuntimeModuleShell,
		OperationKind:       RuntimeBlockKindManagedValidationSession,
		EvidenceID:          "ev-supp-1",
		EvidenceRevision:    "runtime-evidence-1",
		DispatchID:          "dispatch",
		OperationID:         "op-1",
		ReceiptRef:          "receipt-1",
		ReceiptHash:         "receipt-hash",
		Validation:          ProjectRuntimeValidationExecutionFeedback(obs),
		Diagnostic:          projectedDiag,
	}
	feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(feedback)
	review := RuntimeValidationFailureInputReview{
		BindingRef:         RuntimeCWIBindingRef{BindingID: "b1", BindingHash: "bh1", FocusID: "f1", SemanticManifestHash: "manifest-hash"},
		SubjectHash:        reviewBinding.InputReview.Hash,
		FailureFingerprint: fp1,
		EvidenceHash:       strings.Repeat("b", 64),
		Feedback:           feedback,
	}
	if err := review.Validate(); err != nil {
		t.Fatalf("valid unobserved-supplement FailureInputReview rejected: %v", err)
	}

	emptyIncomplete := review.Clone()
	emptyIncomplete.Feedback.Validation.IncompleteChecks = nil
	emptyIncomplete.Feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(emptyIncomplete.Feedback)
	if emptyIncomplete.Validate() == nil {
		t.Fatal("empty IncompleteChecks accepted for unobserved-supplement review")
	}

	timedOutReview := review.Clone()
	timedOutReview.Feedback.Diagnostic.ValidationDiagnostic.TimedOut = true
	timedOutReview.Feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(timedOutReview.Feedback)
	if timedOutReview.Validate() == nil {
		t.Fatal("timed-out diagnostic accepted as unobserved-supplement review")
	}

	incompleteDetailsReview := review.Clone()
	incompleteDetailsReview.Feedback.Validation.FailureDetailsIncomplete = true
	incompleteDetailsReview.Feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(incompleteDetailsReview.Feedback)
	if incompleteDetailsReview.Validate() == nil {
		t.Fatal("incomplete validation feedback details accepted for unobserved-supplement review")
	}
}

func TestRuntimeValidationFailureFingerprintAndInputReviewForProtectedInputContractViolation(t *testing.T) {
	diag := ValidationFailureDiagnostic{
		SchemaVersion:                 ValidationFailureDiagnosticSchemaVersion,
		Class:                         ValidationDiagnosticContractViolation,
		OwnerCode:                     "validation_project_source_changed",
		RecommendedEvidenceTargetType: ValidationEvidenceTargetValidationInput,
		Stage:                         "reviewed-cwi-behavior",
		Operation:                     RuntimeBlockKindManagedValidationSession,
		CommandKind:                   "go",
		ExitCode:                      0,
		FailureLocations: []RuntimeValidationFailureLocation{{
			TargetRef: "workorch_validation/project/abc/input_test.go",
			Line:      42,
			Message:   "workspace snapshot mutated during validation (added:bin/app)",
		}},
	}
	obs := &RuntimeValidationObservation{
		RecipeID:               "recipe-1",
		ObservationProtocolRef: "shell/go-test-json/project-multi-failure-behavior",
		IncompleteChecks:       []string{"check-1"},
	}
	if !RuntimeValidationDiagnosticIsProtectedInputContractViolation(&diag, obs) {
		t.Fatal("expected valid protected-input contract violation predicate to return true")
	}
	for name, checkFn := range map[string]func() bool{
		"nil_diag": func() bool { return RuntimeValidationDiagnosticIsProtectedInputContractViolation(nil, obs) },
		"nil_obs":  func() bool { return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&diag, nil) },
		"wrong_class": func() bool {
			d := diag.Clone()
			d.Class = ValidationDiagnosticOutputInconclusive
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&d, obs)
		},
		"wrong_target_type": func() bool {
			d := diag.Clone()
			d.RecommendedEvidenceTargetType = ValidationEvidenceTargetValidationOutput
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&d, obs)
		},
		"no_locations": func() bool {
			d := diag.Clone()
			d.FailureLocations = nil
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&d, obs)
		},
		"timed_out": func() bool {
			d := diag.Clone()
			d.TimedOut = true
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&d, obs)
		},
		"with_unavailability": func() bool {
			d := diag.Clone()
			d.Unavailability = ValidationDiagnosticBehaviorUnobserved
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&d, obs)
		},
		"empty_owner_code": func() bool {
			d := diag.Clone()
			d.OwnerCode = ""
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&d, obs)
		},
		"with_repair": func() bool {
			d := diag.Clone()
			d.InputRepair = &RuntimeValidationInputRepair{ContractRef: "ref", TargetRef: "x_test.go"}
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&d, obs)
		},
		"with_addition": func() bool {
			d := diag.Clone()
			d.InputAddition = RuntimeValidationInputAddition{RequiredCheckRef: "c", NativeCheckRef: "TestC", TargetRef: "x_test.go", ContentContractRef: "ref", ContentRequirements: "req"}
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&d, obs)
		},
		"with_failed_checks": func() bool {
			o := obs.Clone()
			o.FailedChecks = []string{"check-1"}
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&diag, &o)
		},
		"no_incomplete": func() bool {
			o := obs.Clone()
			o.IncompleteChecks = nil
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&diag, &o)
		},
		"output_truncated": func() bool {
			o := obs.Clone()
			o.OutputTruncated = true
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&diag, &o)
		},
		"details_truncated": func() bool {
			o := obs.Clone()
			o.FailureDetailsTruncated = true
			return RuntimeValidationDiagnosticIsProtectedInputContractViolation(&diag, &o)
		},
	} {
		if checkFn() {
			t.Fatalf("predicate case %q unexpectedly returned true", name)
		}
	}

	binding := CoverageEvidenceBinding{ID: "binding-1", CoverageWorkItemID: "cwi-1"}
	fact := EvidenceFact{
		ID:               "ev-contract-1",
		Kind:             EvidenceKindValidation,
		BindingRefs:      []string{"binding-1"},
		FailureClass:     FailureClassExecutionFailure,
		FailureCode:      "validation_project_source_changed",
		FailureSignature: "sig-contract-1",
		Validation:       obs,
	}
	fp1 := RuntimeValidationFailureFingerprintForDiagnostic(fact, &diag, binding)
	if fp1 == "" {
		t.Fatal("expected non-empty contract-violation fingerprint")
	}
	if RuntimeValidationFailureFingerprintForDiagnostic(fact, &diag, binding) != fp1 {
		t.Fatal("contract-violation fingerprint is not deterministic")
	}
	changedCode := diag.Clone()
	changedCode.OwnerCode = "validation_project_test_skipped"
	if RuntimeValidationFailureFingerprintForDiagnostic(fact, &changedCode, binding) == fp1 {
		t.Fatal("changing OwnerCode did not alter contract-violation fingerprint")
	}
	changedLoc := diag.Clone()
	changedLoc.FailureLocations[0].Line = 99
	if RuntimeValidationFailureFingerprintForDiagnostic(fact, &changedLoc, binding) == fp1 {
		t.Fatal("changing FailureLocations line did not alter contract-violation fingerprint")
	}

	_, document, _, reviewBinding := semanticInputReviewFixture(t)
	fb := RuntimeFeedback{
		Domain:         RuntimeFeedbackDomainOperation,
		StableCategory: RuntimeFeedbackCategorySemanticRejection,
		WorkspaceID:    "ws",
		RunID:          "run",
		DispatchID:     "dispatch",
		OriginalDiagnostic: &RuntimeOriginalDiagnostic{
			SchemaVersion:        RuntimeOriginalDiagnosticSchemaCurrent,
			OwnerModuleID:        RuntimeModuleShell,
			OriginalClass:        "execution_failure",
			OriginalCode:         "validation_project_source_changed",
			OriginalMessage:      "source changed",
			Signature:            "sig-contract-1",
			ValidationDiagnostic: &diag,
		},
	}
	projectedDiag, err := ProjectRuntimeSemanticExecutionDiagnostic(&fb, RuntimeModuleShell)
	if err != nil {
		t.Fatal(err)
	}
	prevReport := document.Proposals[1].ValidationInputReview.Clone()
	prevReport.SubjectHash = reviewBinding.InputReview.Hash
	prevFeedback, err := ProjectRuntimeValidationInputReviewFeedback("runtime-input-review-1", reviewBinding, prevReport)
	if err != nil {
		t.Fatal(err)
	}
	feedback := RuntimeSemanticExecutionFeedback{
		PreviousInputReview: &prevFeedback,
		WorkspaceID:         "ws",
		RunID:               "run",
		DefinitionRevision:  "def-rev",
		StartupInputHash:    "startup-hash",
		ManifestHash:        "manifest-hash",
		CoverageWorkItemID:  reviewBinding.CoverageWorkItemID,
		FailedFocusID:       "focus-1",
		FailureSignature:    "sig-contract-1",
		OwnerModuleID:       RuntimeModuleShell,
		OperationKind:       RuntimeBlockKindManagedValidationSession,
		EvidenceID:          "ev-contract-1",
		EvidenceRevision:    "runtime-evidence-1",
		DispatchID:          "dispatch",
		OperationID:         "op-1",
		ReceiptRef:          "receipt-1",
		ReceiptHash:         "receipt-hash",
		Validation:          ProjectRuntimeValidationExecutionFeedback(obs),
		Diagnostic:          projectedDiag,
	}
	feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(feedback)
	review := RuntimeValidationFailureInputReview{
		BindingRef:         RuntimeCWIBindingRef{BindingID: "b1", BindingHash: "bh1", FocusID: "f1", SemanticManifestHash: "manifest-hash"},
		SubjectHash:        reviewBinding.InputReview.Hash,
		FailureFingerprint: fp1,
		EvidenceHash:       strings.Repeat("b", 64),
		Feedback:           feedback,
	}
	if err := review.Validate(); err != nil {
		t.Fatalf("valid contract-violation FailureInputReview rejected: %v", err)
	}
	emptyLoc := review.Clone()
	emptyLoc.Feedback.Diagnostic.ValidationDiagnostic.FailureLocations = nil
	emptyLoc.Feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(emptyLoc.Feedback)
	if emptyLoc.Validate() == nil {
		t.Fatal("empty FailureLocations accepted for contract-violation review")
	}
	withUnavailability := review.Clone()
	withUnavailability.Feedback.Diagnostic.ValidationDiagnostic.Unavailability = ValidationDiagnosticBehaviorUnobserved
	withUnavailability.Feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(withUnavailability.Feedback)
	if withUnavailability.Validate() == nil {
		t.Fatal("non-empty Unavailability accepted for contract-violation review")
	}
	emptyOwnerCode := review.Clone()
	emptyOwnerCode.Feedback.Diagnostic.ValidationDiagnostic.OwnerCode = ""
	emptyOwnerCode.Feedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(emptyOwnerCode.Feedback)
	if emptyOwnerCode.Validate() == nil {
		t.Fatal("empty OwnerCode accepted for contract-violation review")
	}
}
