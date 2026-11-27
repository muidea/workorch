package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeSemanticExecutionHistoryStaysVolatileAndIntegrityProtected(t *testing.T) {
	request := runtimeSemanticProviderTestRequest(t)
	before, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	c := &request.SemanticContext
	c.ExecutionHistory, err = runtimecontract.BuildRuntimeSemanticExecutionHistory(*c, request.SemanticManifest, 1, []runtimecontract.RuntimeSemanticReceiptObservation{{
		ReceiptSequence: 1, DispatchID: "dispatch", OperationID: "write", OperationKind: runtimecontract.StepKindFileWrite, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		ReceiptRef: "runtime-receipt/execution", ReceiptHash: "receipt-hash", Fence: 1,
		BoundCoverageWorkItemIDs: []common.CoverageWorkItemID{c.DefinitionSeed.CoverageItems[0].ID}, ObservedState: runtimecontract.RuntimeOperationOutcomeAccepted,
		ObservedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable, Changed: true, TargetRefs: []string{"source.txt"}, AfterHash: "after",
		ExpectedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable, RequestedTargetRefs: []string{"source.txt"},
		Diagnostic: &runtimecontract.RuntimeSemanticExecutionDiagnostic{FeedbackHash: "feedback-hash", OwnerModuleID: runtimecontract.RuntimeModuleFile,
			OriginalClass: "contract", OriginalCode: "owner_fact", Signature: "signature", Truncated: true, SummaryOnly: true,
			ValidationDiagnostic: &runtimecontract.RuntimeValidationDiagnosticFeedback{Class: runtimecontract.ValidationDiagnosticOutputInconclusive, Unavailability: runtimecontract.ValidationDiagnosticBehaviorUnobserved, OwnerCode: "behavior_unobserved", CommandKind: "managed_validation", ReportedExitCode: 2}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	after, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		if !reflect.DeepEqual(before.PromptContext.Sections[i], after.PromptContext.Sections[i]) {
			t.Fatalf("history changed C%d", i)
		}
	}
	if before.ContextBudget.CachePlan.StablePrefixHash != after.ContextBudget.CachePlan.StablePrefixHash {
		t.Fatal("history changed stable prefix")
	}
	var tail runtimeSemanticTailProjection
	if err := json.Unmarshal([]byte(after.PromptContext.Sections[5].Content), &tail); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tail.ExecutionHistory, c.ExecutionHistory) || tail.CoverageProgress.Satisfied != 0 {
		t.Fatal("receipt lost or promoted to CWI credit")
	}
	for _, mutation := range []string{"missing", "drop", "outcome", "hash", "scope", "expected", "requested", "diagnostic", "exit", "unavailability", "truncated"} {
		t.Run(mutation, func(t *testing.T) {
			provider, err := runtimeProviderRequest(request)
			if err != nil {
				t.Fatal(err)
			}
			value := tail
			value.ExecutionHistory = tail.ExecutionHistory.Clone()
			switch mutation {
			case "missing":
				value.ExecutionHistory = runtimecontract.RuntimeSemanticExecutionHistory{}
			case "drop":
				value.ExecutionHistory.Receipts = nil
			case "outcome":
				value.ExecutionHistory.Receipts[0].ObservedState = runtimecontract.RuntimeOperationOutcomeRejected
			case "hash":
				value.ExecutionHistory.Receipts[0].ReceiptHash = "other"
			case "scope":
				value.ExecutionHistory.RunID = "foreign"
			case "expected":
				value.ExecutionHistory.Receipts[0].ExpectedEffectScope = runtimecontract.RuntimeEffectNone
			case "requested":
				value.ExecutionHistory.Receipts[0].RequestedTargetRefs[0] = "unrequested.txt"
			case "diagnostic":
				value.ExecutionHistory.Receipts[0].Diagnostic = nil
			case "exit":
				value.ExecutionHistory.Receipts[0].Diagnostic.ValidationDiagnostic.ReportedExitCode = 0
			case "unavailability":
				value.ExecutionHistory.Receipts[0].Diagnostic.ValidationDiagnostic.Unavailability = runtimecontract.ValidationDiagnosticAssertionsUnavailable
			case "truncated":
				value.ExecutionHistory.Receipts[0].Diagnostic.Truncated = false
			}
			value.ExecutionHistory.Hash = runtimecontract.StableRuntimeSemanticExecutionHistoryHash(value.ExecutionHistory)
			encoded, _ := json.Marshal(value)
			provider.PromptContext.Sections[5].Content = string(encoded)
			err = validateRuntimeSemanticContextIntegrity(*c, request.SemanticManifest, request.CandidateAttempt, request.SemanticCorrectionObservation, request.SemanticCorrectionDirective, provider.ContextBudget, provider.PromptContext)
			if err == nil || !strings.Contains(err.Error(), "P3.semantic_execution_history") {
				t.Fatalf("post-render mutation accepted: %v", err)
			}
		})
	}
	c.ExecutionHistory = runtimecontract.RuntimeSemanticExecutionHistory{}
	if _, err := runtimeProviderRequest(request); err == nil {
		t.Fatal("missing owner observation accepted")
	}
}

func TestRuntimeSemanticExecutionHistoryValidationRefsRoundtripAndBoundaries(t *testing.T) {
	request := runtimeSemanticProviderTestRequest(t)
	definition := request.SemanticContext.Definition
	definition.CapabilityContract = []string{
		runtimecontract.StepKindFileWrite,
		runtimecontract.RuntimeBlockKindManagedValidationSession,
	}
	items := append([]runtimecontract.RuntimeCoverageItem(nil), request.SemanticManifest.CoverageItems...)
	acceptanceSlices := []runtimecontract.RuntimeAcceptanceSlice{{
		ID:                  "slice-1",
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
	}}
	seed, err := runtimecontract.CompileRuntimeDefinitionSeed(definition, request.SemanticContext.Activation, items, acceptanceSlices)
	if err != nil {
		t.Fatal(err)
	}
	convergence := runtimecontract.RuntimeValidationFailureRepairConvergence{
		ID: "dod-validation-repair",
		Routes: []runtimecontract.RuntimeValidationFailureRepairRoute{{
			ID:                                           "build-failure-to-file",
			TriggerOwnerModuleID:                         runtimecontract.RuntimeModuleShell,
			TriggerOperationKind:                         runtimecontract.RuntimeBlockKindManagedValidationSession,
			TriggerDiagnosticClass:                       runtimecontract.ValidationDiagnosticBuildFailed,
			TriggerEvidenceTargetType:                    runtimecontract.ValidationEvidenceTargetFailureSurface,
			TriggerOwnerDiagnosticCode:                   "shell_exit_nonzero",
			RepairEvidenceKind:                           runtimecontract.EvidenceKindStateChange,
			RepairOwnerModuleID:                          runtimecontract.RuntimeModuleFile,
			RepairOperationKinds:                         []string{runtimecontract.StepKindFileWrite},
			RepairTargetPolicy:                           runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
			RepairTargetRole:                             "deliverable_implementation",
			RepairDeclarationTargetSelectorRef:           "file/workspace_deliverable",
			RepairDeclarationTargetSelectorOwnerRef:      "owner-profile",
			RepairDeclarationTargetSelectorSubjectRef:    "dodItem_repair",
			RepairDeclarationTargetSelectorCandidateRefs: []string{"artifact.txt"},
			RepairOperationTargetSelectorRef:             "workspace-relative-new-file-target",
		}},
		RequireFreshValidation: true,
		MaxAttempts:            2,
	}
	focuses := runtimecontract.CompileRuntimeDefinitionFocuses([]runtimecontract.CoverageFocus{{
		ID:                          "focus-repair",
		SliceID:                     "slice-1",
		AssessmentScope:             "dodItem",
		AssessmentID:                "dod-001",
		AssessmentText:              "the artifact works",
		CoverageWorkItemIDs:         []common.CoverageWorkItemID{"cwi-001"},
		RequiredEvidenceKinds:       []string{runtimecontract.EvidenceKindValidation},
		TargetRole:                  "deliverable_implementation",
		TargetSelectorRef:           "file/workspace_deliverable",
		TargetSelectorOwnerRef:      "owner-profile",
		TargetSelectorSubjectRef:    "dodItem",
		TargetSelectorCandidateRefs: []string{"artifact.txt"},
		RequireTargetGrounding:      true,
		AcceptedStepKinds:           []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession},
		EvidenceDeclarationRef:      runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-001"),
		RequireAssessment:           true,
	}})
	focuses[0].ValidationFailureRepairConvergence = &convergence
	focuses = runtimecontract.NormalizeRuntimeDefinitionFocuses(focuses)

	fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "file-repair-catalog",
		OwnerModuleID:  runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite},
		SelectorRefs:   []string{"workspace-relative-new-file-target"},
		ConstraintRefs: []string{"workspace-relative-path", "new-target-requires-owner-selector"},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind:                  runtimecontract.StepKindFileWrite,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget},
			SelectorRefs:          []string{"workspace-relative-new-file-target"},
			ConstraintRefs:        []string{"workspace-relative-path", "new-target-requires-owner-selector"},
		}},
		ObservedRevision: "file-repair-revision",
	}
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "shell-validation-catalog",
		OwnerModuleID:  runtimecontract.RuntimeModuleShell,
		OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{{
			ID:      "recipe/check",
			Command: "tool",
			Args:    []string{"verify"},
		}},
		ObservedRevision: "shell-validation-revision",
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	repairManifest, err := runtimecontract.CompileRuntimeSemanticPlanManifestForCoverageWithValidationFailureRepair(
		"ws-1", "run-1", definition, seed, focuses, request.SemanticContext.Activation.ExecutionContract,
		[]runtimecontract.RuntimeOperationAdmissibility{fileCatalog, shellCatalog},
		[]common.CoverageWorkItemID{"cwi-001"},
		runtimecontract.RuntimeValidationFailureRepairGenerationInput{
			CoverageWorkItemID:         "cwi-001",
			FailedFocusID:              "focus-repair",
			FailureSignature:           "validation-failure/package-conflict/1",
			TriggerOwnerModuleID:       runtimecontract.RuntimeModuleShell,
			TriggerOperationKind:       runtimecontract.RuntimeBlockKindManagedValidationSession,
			TriggerDiagnosticClass:     runtimecontract.ValidationDiagnosticBuildFailed,
			TriggerEvidenceTargetType:  runtimecontract.ValidationEvidenceTargetFailureSurface,
			TriggerOwnerDiagnosticCode: "shell_exit_nonzero",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	request.SemanticContext.Definition = definition
	request.SemanticContext.DefinitionSeed = seed
	request.StablePrefixHash = runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(
		definition, request.SemanticContext.Activation.ExecutionContract,
	)
	request.SemanticManifest = repairManifest
	refreshSemanticProgressForTest(t, &request)

	c := &request.SemanticContext
	feedbacks := runtimeSemanticRepairFeedbackForTest(*c, request.SemanticManifest)
	if len(feedbacks) != 1 || feedbacks[0].Validation == nil {
		t.Fatalf("expected repair feedback with validation, got %+v", feedbacks)
	}
	assertion := strings.Repeat("expected value mismatch assertion detail\n", 20)
	digest := sha256.Sum256([]byte(strings.TrimSpace(assertion)))
	feedbacks[0].Validation = runtimecontract.ProjectRuntimeValidationExecutionFeedback(&runtimecontract.RuntimeValidationObservation{
		RecipeID:       "recipe/check",
		ExecutedChecks: []string{"check/behavior"},
		FailedChecks:   []string{"check/behavior"},
		CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{{
			CheckRef:       "check/behavior",
			DiagnosticHash: hex.EncodeToString(digest[:]),
			AssertionText:  assertion,
		}},
		OutputPreview: "RAW_SECRET_MUST_NOT_TRAVEL",
	})
	feedbacks[0].Hash = runtimecontract.StableRuntimeSemanticExecutionFeedbackHash(feedbacks[0])
	c.ExecutionFeedback = feedbacks
	receiptObs := runtimecontract.RuntimeSemanticReceiptObservation{
		ReceiptSequence:          1,
		DispatchID:               feedbacks[0].DispatchID,
		OperationID:              feedbacks[0].OperationID,
		OperationKind:            runtimecontract.RuntimeBlockKindManagedValidationSession,
		OwnerModuleID:            runtimecontract.RuntimeModuleShell,
		ReceiptRef:               feedbacks[0].ReceiptRef,
		ReceiptHash:              feedbacks[0].ReceiptHash,
		Fence:                    1,
		BoundCoverageWorkItemIDs: []common.CoverageWorkItemID{c.DefinitionSeed.CoverageItems[0].ID},
		ObservedState:            runtimecontract.RuntimeOperationOutcomeRejected,
		ObservedEffectScope:      runtimecontract.RuntimeEffectNone,
		ExpectedEffectScope:      runtimecontract.RuntimeEffectEphemeralSession,
		RequestedTargetRefs:      []string{"source.txt"},
		Diagnostic:               feedbacks[0].Diagnostic.Clone(),
		Validation:               feedbacks[0].Validation,
	}
	c.ExecutionHistory, err = runtimecontract.BuildRuntimeSemanticExecutionHistory(*c, request.SemanticManifest, 1, []runtimecontract.RuntimeSemanticReceiptObservation{receiptObs})
	if err != nil {
		t.Fatal(err)
	}
	budgetView, err := runtimecontract.BuildRuntimeExecutionBudgetView(c.WorkspaceID, c.RunID, c.CoverageProgress.SourceStateRevision, runtimecontract.RuntimeExecutionBudgetLedger{Policy: runtimecontract.DefaultRuntimeExecutionBudgetPolicy()}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	c.ExecutionBudget, err = runtimecontract.BuildRuntimeSemanticExecutionBudget(*c, request.SemanticManifest, budgetView, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	beforeValidation := c.ExecutionFeedback[0].Validation.Clone()
	provider, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatalf("runtimeProviderRequest with matching validation ref failed: %v", err)
	}
	if !reflect.DeepEqual(c.ExecutionFeedback[0].Validation, &beforeValidation) {
		t.Fatal("compacting C4 mutated caller SemanticContext.ExecutionFeedback")
	}

	var tail runtimeSemanticTailProjection
	if err := json.Unmarshal([]byte(provider.PromptContext.Sections[5].Content), &tail); err != nil {
		t.Fatal(err)
	}
	if len(tail.ExecutionHistoryValidationRefs) != 1 || tail.ExecutionHistoryValidationRefRule != semanticExecutionHistoryValidationRefRule ||
		tail.ExecutionFeedback[0].Validation != nil || tail.ExecutionHistory.Receipts[0].Validation == nil {
		t.Fatalf("expected C4 ExecutionFeedback validation deduplicated against ExecutionHistory, tail=%+v", tail)
	}
	metrics := runtimeProviderContextSectionMetrics(provider.PromptContext.Sections[5], provider.PromptContext)
	if metrics.LocalReferences != 1 || metrics.ExpandedBytes <= metrics.BodyBytes {
		t.Fatalf("expected metrics LocalReferences=1 and ExpandedBytes > BodyBytes, got %+v", metrics)
	}
	if err := expandSemanticExecutionHistoryValidationRefs(&tail); err != nil {
		t.Fatalf("expandSemanticExecutionHistoryValidationRefs failed: %v", err)
	}
	if !reflect.DeepEqual(tail.ExecutionFeedback, c.ExecutionFeedback) {
		t.Fatal("expanded ExecutionFeedback differs from caller original")
	}

	for _, tc := range []struct {
		name   string
		mutate func(*runtimeSemanticTailProjection)
	}{
		{"missing rule", func(p *runtimeSemanticTailProjection) { p.ExecutionHistoryValidationRefRule = "" }},
		{"wrong rule", func(p *runtimeSemanticTailProjection) { p.ExecutionHistoryValidationRefRule = "tampered" }},
		{"unexpected rule without refs", func(p *runtimeSemanticTailProjection) {
			p.ExecutionHistoryValidationRefs = nil
		}},
		{"duplicate or unordered feedback index", func(p *runtimeSemanticTailProjection) {
			p.ExecutionHistoryValidationRefs = append(p.ExecutionHistoryValidationRefs, p.ExecutionHistoryValidationRefs[0])
		}},
		{"out of range history index", func(p *runtimeSemanticTailProjection) {
			p.ExecutionHistoryValidationRefs[0].HistoryIndex = 9
		}},
		{"receipt ref mismatch", func(p *runtimeSemanticTailProjection) {
			p.ExecutionHistoryValidationRefs[0].ReceiptRef = "other-receipt"
		}},
		{"receipt hash mismatch", func(p *runtimeSemanticTailProjection) {
			p.ExecutionHistoryValidationRefs[0].ReceiptHash = "other-hash"
		}},
		{"mixed inline validation", func(p *runtimeSemanticTailProjection) {
			v := beforeValidation.Clone()
			p.ExecutionFeedback[0].Validation = &v
		}},
		{"source receipt lacks full validation", func(p *runtimeSemanticTailProjection) {
			v := p.ExecutionHistory.Receipts[0].Validation
			p.ExecutionHistory.Receipts[0].Validation = nil
			p.ExecutionHistory.Receipts[0].ValidationSummary = &runtimecontract.RuntimeSemanticValidationReceiptSummary{
				RecipeID:       v.RecipeID,
				ExecutedChecks: v.ExecutedChecks,
				FailedChecks:   v.FailedChecks,
			}
			p.ExecutionHistory.Hash = runtimecontract.StableRuntimeSemanticExecutionHistoryHash(p.ExecutionHistory)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p runtimeSemanticTailProjection
			_ = json.Unmarshal([]byte(provider.PromptContext.Sections[5].Content), &p)
			tc.mutate(&p)
			badProvider := provider
			prompt := *provider.PromptContext
			prompt.Sections = append([]llmmodels.PromptSection(nil), provider.PromptContext.Sections...)
			raw, _ := json.Marshal(p)
			prompt.Sections[5].Content = string(raw)
			badProvider.PromptContext = &prompt
			if validateRuntimeSemanticContextIntegrity(*c, request.SemanticManifest, 0, nil, nil, badProvider.ContextBudget, badProvider.PromptContext) == nil {
				t.Fatalf("tampered executionHistoryValidationRefs case %q passed integrity", tc.name)
			}
		})
	}

	// Different receipt hash in ExecutionHistory: no deduplication occurs, inline Validation kept.
	nonMatching := request
	nonMatchingObs := receiptObs
	nonMatchingObs.ReceiptHash = "different-receipt-hash"
	nonMatching.SemanticContext.ExecutionHistory, err = runtimecontract.BuildRuntimeSemanticExecutionHistory(*c, request.SemanticManifest, 1, []runtimecontract.RuntimeSemanticReceiptObservation{nonMatchingObs})
	if err != nil {
		t.Fatal(err)
	}
	nonMatchingProvider, err := runtimeProviderRequest(nonMatching)
	if err != nil {
		t.Fatal(err)
	}
	var nonMatchingTail runtimeSemanticTailProjection
	_ = json.Unmarshal([]byte(nonMatchingProvider.PromptContext.Sections[5].Content), &nonMatchingTail)
	if len(nonMatchingTail.ExecutionHistoryValidationRefs) != 0 || nonMatchingTail.ExecutionFeedback[0].Validation == nil {
		t.Fatalf("non-matching receipt should keep inline feedback validation, tail=%+v", nonMatchingTail)
	}
}
