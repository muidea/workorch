package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestFailureInputReviewProviderRetainsExactInputsAndReceiptBody(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	before, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	m, c := &request.SemanticManifest, &request.SemanticContext
	input := m.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].InputReview
	body := "expected 15, got 13\n        exact native continuation"
	digest := sha256.Sum256([]byte(body))
	f := rc.RuntimeSemanticExecutionFeedback{WorkspaceID: c.WorkspaceID, RunID: c.RunID, DefinitionRevision: c.Definition.Revision, StartupInputHash: c.Definition.StartupInputHash, ManifestHash: m.Hash, CoverageWorkItemID: m.CoverageItems[0].ID, FailedFocusID: "original-focus", FailureSignature: "failure", OwnerModuleID: rc.RuntimeModuleShell, OperationKind: rc.RuntimeBlockKindManagedValidationSession, EvidenceID: "failure-event", EvidenceRevision: "evidence:1", DispatchID: "dispatch", OperationID: "operation", ReceiptRef: "receipt", ReceiptHash: "receipt-hash",
		Diagnostic: &rc.RuntimeSemanticExecutionDiagnostic{FeedbackHash: "owner-feedback", OwnerModuleID: rc.RuntimeModuleShell, OriginalClass: "execution_failure", OriginalCode: "validation_failed", Signature: "failure", SummaryOnly: true},
		Validation: rc.ProjectRuntimeValidationExecutionFeedback(&rc.RuntimeValidationObservation{RecipeID: "review-recipe", FailedChecks: []string{"check"}, FailureDetailProtocolRef: rc.RuntimeValidationFailureDetailProtocol, CheckFailures: []rc.RuntimeValidationCheckFailure{{CheckRef: "check", TargetRef: "checks/input_test.go", Line: 15, DiagnosticHash: hex.EncodeToString(digest[:]), ComparisonHash: hex.EncodeToString(digest[:]), AssertionText: body}}})}
	f.Validation.DiagnosticComparisons = []rc.RuntimeValidationDiagnosticComparison{{StageID: "independent", OriginStageID: "original", SourceRef: "source", ExitCode: 0, Reproduction: rc.ValidationReproductionAbsent}}
	adjacent := "package checks\n// exact adjacent assertion body\n"
	f.Validation.FailedSourceInputs = []rc.RuntimeValidationInputReviewFile{{TargetRef: "adjacent/input_test.go", Content: adjacent, ContentHash: rc.RuntimeValidationInputContentHash(adjacent)}}
	// Preserve a real-size failure set through the provider projection, complete
	// envelope gate, frozen reload and rendered integrity; no hidden count32 cap.
	for n := 1; n < 39; n++ {
		detail := f.Validation.CheckFailures[0]
		detail.CaseRef = "check/" + strings.Repeat("native_case_", 12) + fmt.Sprintf("%03d", n)
		detail.Line += n
		f.Validation.CheckFailures = append(f.Validation.CheckFailures, detail)
	}
	binding := m.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0]
	report := rc.RuntimeValidationInputReview{SubjectHash: input.Hash}
	for _, check := range binding.RequiredCheckRefs {
		report.Checks = append(report.Checks, rc.RuntimeValidationInputCheckReview{RequiredCheckRef: check, Conclusion: rc.RuntimeValidationInputConsistent, Reason: "previous formal input review", InputTargetRefs: []string{input.Files[0].TargetRef}, Obligations: []rc.RuntimeValidationInputObligationReview{{CriterionText: m.CoverageItems[0].TargetText, Finding: rc.RuntimeValidationInputCovered, Reason: "original criterion preserved", InputTargetRefs: []string{input.Files[0].TargetRef}}}})
	}
	previous, err := rc.ProjectRuntimeValidationInputReviewFeedback("runtime-input-review-original", binding, report)
	if err != nil {
		t.Fatal(err)
	}
	f.PreviousInputReview = &previous
	f.Hash = rc.StableRuntimeSemanticExecutionFeedbackHash(f)
	m.FailureInputReview = &rc.RuntimeValidationFailureInputReview{BindingRef: rc.RuntimeCWIBindingRef{BindingID: "binding", BindingHash: "binding-hash", FocusID: "original-focus", SemanticManifestHash: m.Hash}, SubjectHash: input.Hash, FailureFingerprint: "fingerprint", EvidenceHash: "evidence-hash", Feedback: f}
	m.Hash = rc.StableRuntimeSemanticPlanManifestHash(*m)
	f.ManifestHash = m.Hash
	f.Hash = rc.StableRuntimeSemanticExecutionFeedbackHash(f)
	c.ExecutionFeedback = []rc.RuntimeSemanticExecutionFeedback{f}
	refreshSemanticProgressForTest(t, &request)
	rendered, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	var projected runtimeSemanticTailProjection
	if err := json.Unmarshal([]byte(rendered.PromptContext.Sections[5].Content), &projected); err != nil || len(projected.ExecutionFeedback) != 1 || len(projected.ExecutionFeedback[0].Validation.CheckFailures) != 39 || !reflect.DeepEqual(projected.ExecutionFeedback[0].Validation.DiagnosticComparisons, f.Validation.DiagnosticComparisons) {
		t.Fatal("39 failures did not reach provider unchanged", err)
	}
	if !reflect.DeepEqual(projected.ExecutionFeedback[0].Validation.FailedSourceInputs, f.Validation.FailedSourceInputs) {
		t.Fatal("affected adjacent input did not reach the same frozen failure transaction")
	}
	for i := 0; i < 3; i++ {
		if before.PromptContext.Sections[i].Content != rendered.PromptContext.Sections[i].Content {
			t.Fatalf("failure review changed stable C%d", i)
		}
	}
	if !strings.Contains(rendered.PromptContext.Sections[5].Content, "previous formal input review") || !strings.Contains(rendered.PromptContext.Sections[4].Content, "failureInputReviewSubjectHash") || !strings.Contains(rendered.PromptContext.Sections[5].Content, `expected 15, got 13\n        exact native continuation`) {
		t.Fatal("source or exact assertion missing")
	}
	for i := 0; i < 5; i++ {
		if strings.Contains(rendered.PromptContext.Sections[i].Content, "expected 15, got 13") {
			t.Fatalf("failure body leaked into C%d", i)
		}
	}
	instruction := runtimeSemanticBaseOutputInstruction(request.SemanticContext, request.SemanticManifest)
	if !strings.Contains(instruction, "failure_input_review") {
		t.Fatalf("failure input review instruction missing rule selector: %s", instruction)
	}
	c0 := rendered.PromptContext.Sections[0].Content
	if !strings.Contains(c0, "incompatible with the owner's declared execution environment") ||
		!strings.Contains(c0, "behavior_unobserved") ||
		!strings.Contains(c0, "unavailability=behavior_unobserved with incompleteChecks and empty failedChecks") ||
		!strings.Contains(c0, "class=validation_contract_violation with failureLocations") ||
		!strings.Contains(c0, "child-process invocation or instrumentation setup prevented the owner from verifying deliverable behavior") ||
		!strings.Contains(c0, "lineageAssertions/proofResponsibilities") ||
		!strings.Contains(c0, "asserts uncreated post_terminal_delivery future artifacts") {
		t.Fatalf("C0 failure input review rule lost setup-incompatibility, post_terminal_delivery, or unobserved/contract-violation conflict guidance")
	}
	for _, domainToken := range []string{"trimpath", "GOFLAGS", "GOWORK", "GOCOVERDIR", "-cover", "mode: set", "runtime.Caller", "os.Getwd", "dod-005", "gofmt", "go build", "make build", "t.TempDir", "t.Skip"} {
		if strings.Contains(c0, domainToken) {
			t.Fatalf("C0 contract violated core domain neutrality with %q", domainToken)
		}
	}
	// Frozen detached request replay must retain every native byte and identity.
	raw, _ := json.Marshal(request)
	var frozen llmmodels.RuntimeCandidateRequest
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatal(err)
	}
	replay, err := runtimeProviderRequest(frozen)
	if err != nil {
		t.Fatal(err)
	}
	for i := range rendered.PromptContext.Sections {
		if replay.PromptContext.Sections[i].Content != rendered.PromptContext.Sections[i].Content {
			t.Fatal("frozen replay re-render drift")
		}
	}
	for name, mutate := range map[string]func(*runtimeSemanticTailProjection){
		"adjacent source": func(tail *runtimeSemanticTailProjection) {
			tail.ExecutionFeedback[0].Validation.FailedSourceInputs[0].Content += "changed"
		},
		"diagnostic relation": func(tail *runtimeSemanticTailProjection) {
			tail.ExecutionFeedback[0].Validation.DiagnosticComparisons[0].Reproduction = rc.ValidationReproductionChanged
		},
		"assertion": func(tail *runtimeSemanticTailProjection) {
			tail.ExecutionFeedback[0].Validation.CheckFailures[0].AssertionText = "another assertion"
		},
		"previous report": func(tail *runtimeSemanticTailProjection) {
			tail.ExecutionFeedback[0].PreviousInputReview.Report.Checks[0].Reason = "another formal report"
		},
	} {
		t.Run(name, func(t *testing.T) {
			var tail runtimeSemanticTailProjection
			if err := json.Unmarshal([]byte(replay.PromptContext.Sections[5].Content), &tail); err != nil {
				t.Fatal(err)
			}
			mutate(&tail)
			mutated, _ := json.Marshal(tail)
			rendered.PromptContext.Sections[5].Content = string(mutated)
			if validateRuntimeSemanticContextIntegrity(*c, *m, 0, nil, nil, rendered.ContextBudget, rendered.PromptContext) == nil {
				t.Fatal("changed source body passed rendered integrity")
			}
		})
	}
}

func TestFailureInputReviewProtectedInputAssertionCapacityProjection(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	before, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	m, c := &request.SemanticManifest, &request.SemanticContext
	input := m.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].InputReview
	binding := m.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0]
	report := rc.RuntimeValidationInputReview{SubjectHash: input.Hash}
	for _, check := range binding.RequiredCheckRefs {
		report.Checks = append(report.Checks, rc.RuntimeValidationInputCheckReview{
			RequiredCheckRef: check,
			Conclusion:       rc.RuntimeValidationInputConsistent,
			Reason:           "previous formal input review",
			InputTargetRefs:  []string{input.Files[0].TargetRef},
			Obligations: []rc.RuntimeValidationInputObligationReview{{
				CriterionText:   m.CoverageItems[0].TargetText,
				Finding:         rc.RuntimeValidationInputCovered,
				Reason:          "original criterion preserved",
				InputTargetRefs: []string{input.Files[0].TargetRef},
			}},
		})
	}
	previous, err := rc.ProjectRuntimeValidationInputReviewFeedback("runtime-input-review-original", binding, report)
	if err != nil {
		t.Fatal(err)
	}
	obs := &rc.RuntimeValidationObservation{
		RecipeID:                 "review-recipe",
		ObservationProtocolRef:   "shell/go-test-json/project-multi-failure-artifact",
		FailureDetailProtocolRef: rc.RuntimeValidationFailureDetailProtocol,
		FailedChecks:             []string{"check"},
		IncompleteChecks:         []string{"check"},
		FailureDetailsTruncated:  true,
	}
	f := rc.RuntimeSemanticExecutionFeedback{
		PreviousInputReview: &previous,
		WorkspaceID:         c.WorkspaceID,
		RunID:               c.RunID,
		DefinitionRevision:  c.Definition.Revision,
		StartupInputHash:    c.Definition.StartupInputHash,
		ManifestHash:        m.Hash,
		CoverageWorkItemID:  m.CoverageItems[0].ID,
		FailedFocusID:       "original-focus",
		FailureSignature:    "failure-cap",
		OwnerModuleID:       rc.RuntimeModuleShell,
		OperationKind:       rc.RuntimeBlockKindManagedValidationSession,
		EvidenceID:          "failure-cap-event",
		EvidenceRevision:    "evidence:1",
		DispatchID:          "dispatch",
		OperationID:         "operation",
		ReceiptRef:          "receipt",
		ReceiptHash:         "receipt-hash",
		Diagnostic: &rc.RuntimeSemanticExecutionDiagnostic{
			FeedbackHash:  "owner-feedback-cap",
			OwnerModuleID: rc.RuntimeModuleShell,
			OriginalClass: "execution_failure",
			OriginalCode:  "validation_project_stage_failed",
			Signature:     "failure-cap",
			SummaryOnly:   true,
			ValidationDiagnostic: &rc.RuntimeValidationDiagnosticFeedback{
				Unavailability:   rc.ValidationDiagnosticCapacityExceeded,
				Class:            rc.ValidationDiagnosticOutputInconclusive,
				OwnerCode:        "validation_failure_assertion_body_exceeded",
				CommandKind:      "go",
				ReportedExitCode: 1,
				FailureLocations: []rc.RuntimeValidationFailureLocation{{
					TargetRef: input.Files[0].TargetRef,
					Line:      14,
					Message:   "native assertion body reached bytes=16419 above limit=16384",
				}},
			},
		},
		Validation: rc.ProjectRuntimeValidationExecutionFeedback(obs),
	}
	f.Hash = rc.StableRuntimeSemanticExecutionFeedbackHash(f)
	m.FailureInputReview = &rc.RuntimeValidationFailureInputReview{
		BindingRef:         rc.RuntimeCWIBindingRef{BindingID: "binding", BindingHash: "binding-hash", FocusID: "original-focus", SemanticManifestHash: m.Hash},
		SubjectHash:        input.Hash,
		FailureFingerprint: "fingerprint-cap",
		EvidenceHash:       "evidence-hash-cap",
		Feedback:           f,
	}
	m.Hash = rc.StableRuntimeSemanticPlanManifestHash(*m)
	f.ManifestHash = m.Hash
	f.Hash = rc.StableRuntimeSemanticExecutionFeedbackHash(f)
	c.ExecutionFeedback = []rc.RuntimeSemanticExecutionFeedback{f}
	refreshSemanticProgressForTest(t, &request)

	rendered, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if before.PromptContext.Sections[i].Content != rendered.PromptContext.Sections[i].Content {
			t.Fatalf("capacity failure review changed stable C%d", i)
		}
	}
	var projected runtimeSemanticTailProjection
	if err := json.Unmarshal([]byte(rendered.PromptContext.Sections[5].Content), &projected); err != nil {
		t.Fatal(err)
	}
	if len(projected.ExecutionFeedback) != 1 || projected.ExecutionFeedback[0].Validation == nil || !projected.ExecutionFeedback[0].Validation.FailureDetailsIncomplete || len(projected.ExecutionFeedback[0].Validation.CheckFailures) != 0 {
		t.Fatalf("unexpected projected capacity feedback: %+v", projected.ExecutionFeedback)
	}
	diag := projected.ExecutionFeedback[0].Diagnostic.ValidationDiagnostic
	if diag == nil || diag.Unavailability != rc.ValidationDiagnosticCapacityExceeded || diag.OwnerCode != "validation_failure_assertion_body_exceeded" || len(diag.FailureLocations) != 1 {
		t.Fatalf("unexpected projected ValidationDiagnostic: %+v", diag)
	}
	instruction := runtimeSemanticBaseOutputInstruction(request.SemanticContext, request.SemanticManifest)
	if !strings.Contains(instruction, "failure_input_review") {
		t.Fatalf("missing failure_input_review selector: %s", instruction)
	}
	c0 := rendered.PromptContext.Sections[0].Content
	if !strings.Contains(c0, "unavailability=capacity_exceeded with recommendedEvidenceTargetType=validation_input") {
		t.Fatalf("missing capacity_exceeded guidance in C0")
	}
	if !strings.Contains(c0, "bounded read-only checks") || !strings.Contains(c0, "unbounded multi-file diffs") {
		t.Fatalf("missing bounded diagnostic guidance in C0")
	}
	for _, forbidden := range []string{"read-only diff diagnostics", "instead of mutating commands or filename-only checks"} {
		if strings.Contains(c0, forbidden) {
			t.Fatalf("C0 contract retained contradictory clause %q", forbidden)
		}
	}
	for _, domainToken := range []string{"trimpath", "GOFLAGS", "GOWORK", "GOCOVERDIR", "gofmt", "go build", "make build", "t.TempDir", "t.Skip"} {
		if strings.Contains(c0, domainToken) {
			t.Fatalf("C0 contract violated neutrality with %q", domainToken)
		}
	}
	if err := validateRuntimeSemanticContextIntegrity(*c, *m, 0, nil, nil, rendered.ContextBudget, rendered.PromptContext); err != nil {
		t.Fatalf("rendered integrity failed for capacity FailureInputReview: %v", err)
	}
}
