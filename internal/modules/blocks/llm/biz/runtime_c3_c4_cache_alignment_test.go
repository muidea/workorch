package llm

import (
	"bytes"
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

type alignedSemanticFixtures struct {
	coverageWork  llmmodels.RuntimeCandidateRequest
	proofCWI1     llmmodels.RuntimeCandidateRequest
	proofCWI2     llmmodels.RuntimeCandidateRequest
	failureReview llmmodels.RuntimeCandidateRequest
	specBody      string
}

func makeTestReviewFile(target, body string) runtimecontract.RuntimeValidationInputReviewFile {
	return runtimecontract.RuntimeValidationInputReviewFile{
		TargetRef:   target,
		ContentHash: runtimecontract.RuntimeValidationInputContentHash(body),
		Content:     body,
	}
}

func buildAlignedSemanticFixtures(t *testing.T, wsID common.WorkspaceID, runID common.RunID) alignedSemanticFixtures {
	t.Helper()
	base := runtimeSemanticProviderTestRequest(t)
	ctx := &base.SemanticContext
	ctx.WorkspaceID = wsID
	ctx.RunID = runID

	item1 := runtimecontract.RuntimeCoverageItem{
		ID:          "cwi-001",
		SliceID:     base.SemanticManifest.CoverageItems[0].SliceID,
		SourceScope: "dodItem",
		SourceID:    "dod-001",
		TargetText:  "Makefile builds binary cleanly",
	}
	item2 := runtimecontract.RuntimeCoverageItem{
		ID:          "cwi-002",
		SliceID:     base.SemanticManifest.CoverageItems[0].SliceID,
		SourceScope: "dodItem",
		SourceID:    "dod-002",
		TargetText:  "PRD specification is verified end to end",
	}
	seed := ctx.DefinitionSeed
	seed.CoverageItems = []runtimecontract.RuntimeCoverageItem{item1, item2}
	seed.Slices[0].CoverageWorkItemIDs = []common.CoverageWorkItemID{item1.ID, item2.ID}
	seed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(seed)
	ctx.DefinitionSeed = seed
	ctx.Definition.StartupInputHash = "startup-" + string(wsID)

	workTargets := []string{"Makefile", "main.go", "prd/spec.md"}
	policy := runtimecontract.RuntimeImplementationWorkPolicy{
		ProtocolRef:                 runtimecontract.RuntimeImplementationWorkProtocolV1,
		OwnerModuleID:               runtimecontract.RuntimeModuleFile,
		AllowedOperations:           []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileWrite}},
		AllowedTargetPolicies:       []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		TargetSelectorRef:           "work-scope",
		TargetSelectorOwnerRef:      "profile/work",
		TargetSelectorSubjectRef:    "implementation",
		TargetSelectorCandidateRefs: append([]string(nil), workTargets...),
		MaxRepeatedWorkStates:       2,
		MaxTargetsPerRound:          3,
		RequireFreshObservation:     true,
		RequireFreshValidation:      true,
		ProtectValidationInputs:     true,
	}
	ctx.Activation.ExecutionContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{
		ID: "work",
		EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{{
			ID: "*", Scope: "dodItem",
			RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ImplementationWorkPolicy: &policy,
		}},
	}}
	base.StablePrefixHash = runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(ctx.Definition, ctx.Activation.ExecutionContract)

	makefileBody := "build:\n\tgo build -o ./bin/app .\n" + strings.Repeat("# mk "+string(wsID)+"\n", 40)
	mainBody := "package main\nfunc main() { println(\"" + string(wsID) + "\") }\n" + strings.Repeat("// main "+string(wsID)+"\n", 40)
	specBody := "# PRD Spec (" + string(wsID) + ")\n" + strings.Repeat("- requirement preserved for "+string(wsID)+"\n", 40)
	cwi1TestBody := "package checks\n// cwi-001 test for " + string(wsID) + "\n" + strings.Repeat("var _ = 1\n", 30)
	cwi2TestBody := "package checks\n// cwi-002 test for " + string(wsID) + "\n" + strings.Repeat("var _ = 2\n", 30)

	fMakefile := makeTestReviewFile("Makefile", makefileBody)
	fMain := makeTestReviewFile("main.go", mainBody)
	fSpec := makeTestReviewFile("prd/spec.md", specBody)
	fCWI1Test := makeTestReviewFile("workorch_validation/cwi1_test.go", cwi1TestBody)
	fCWI2Test := makeTestReviewFile("workorch_validation/cwi2_test.go", cwi2TestBody)

	// 1. coverage_order(work)
	reqWork := base
	reqWork.SemanticContext = base.SemanticContext.Clone()
	wCtx := &reqWork.SemanticContext
	fileCatalog := base.SemanticManifest.OwnerCatalogs[0].Clone()
	fileCatalog.SelectorRefs = []string{"work-scope"}
	fileCatalog.TargetRefs = append([]string(nil), workTargets...)
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	manifestObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: "manifest-work", Kind: runtimecontract.PrerequisiteKindManifest,
		OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: fileCatalog.ObservedRevision,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			OwnerModuleID: runtimecontract.RuntimeModuleFile, Domain: runtimecontract.RuntimeResourceWorkspaceTree,
			SubjectRef: "workspace_deliverable", Revision: fileCatalog.ObservedRevision,
		}},
	}
	manifestObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(manifestObs)
	focusWork := runtimecontract.RuntimeDefinitionFocus{
		ID: "focus-work", SliceID: item1.SliceID, AssessmentScope: item1.SourceScope, AssessmentID: item1.SourceID, AssessmentText: item1.TargetText,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{item1.ID}, EvidenceDeclarationRef: "definition/dodItem/" + item1.SourceID,
		RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ImplementationWorkPolicy: &policy,
	}
	focusItem2 := runtimecontract.RuntimeDefinitionFocus{
		ID: "focus-cwi2", SliceID: item2.SliceID, AssessmentScope: item2.SourceScope, AssessmentID: item2.SourceID, AssessmentText: item2.TargetText,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{item2.ID}, EvidenceDeclarationRef: "definition/dodItem/" + item2.SourceID,
		RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindValidation},
		AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ImplementationWorkPolicy: &policy,
	}
	scopeReq, err := runtimecontract.CompileRuntimeImplementationWorkScopeRequest(
		wCtx.WorkspaceID, wCtx.RunID, "authority-work", wCtx.DefinitionSeed,
		[]runtimecontract.RuntimeDefinitionFocus{focusWork, focusItem2}, wCtx.Activation.ExecutionContract.ProfileContracts, item1.ID,
		runtimecontract.RuntimeWorkspaceManifestBinding{
			Manifest:    runtimecontract.WorkspaceManifest{Revision: fileCatalog.ObservedRevision, TargetRefs: append([]string(nil), workTargets...)},
			Observation: manifestObs,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	selection := runtimecontract.RuntimeTargetSelection{
		PrerequisiteID: scopeReq.RequestID, OwnerModuleID: policy.OwnerModuleID, TargetRole: "implementation_work",
		SelectorRef: policy.TargetSelectorRef, SelectorOwnerRef: policy.TargetSelectorOwnerRef,
		SelectorSubjectRef: policy.TargetSelectorSubjectRef, SelectorCandidateRefs: append([]string(nil), workTargets...),
		Disposition: runtimecontract.RuntimeTargetSelectionScope, TargetRefs: append([]string(nil), workTargets...),
		CandidateTargetRefs: append([]string(nil), workTargets...), CandidateCount: len(workTargets),
		ObservedRevision: fileCatalog.ObservedRevision,
	}
	selection.SnapshotID = runtimecontract.StableRuntimeTargetSelectionSnapshotID(selection)
	selObs := manifestObs
	selObs.PrerequisiteID, selObs.Kind, selObs.ContentHash = scopeReq.RequestID, runtimecontract.PrerequisiteKindTargetSelection, selection.SnapshotID
	selObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(selObs)
	scope := runtimecontract.RuntimeImplementationWorkScopeObservation{Request: scopeReq, Selection: selection, Observation: selObs}
	scope.Content = &runtimecontract.RuntimeImplementationWorkContent{
		ProtocolRef: runtimecontract.RuntimeImplementationWorkContentV1, ManifestRevision: selection.ObservedRevision,
	}
	for _, f := range []runtimecontract.RuntimeValidationInputReviewFile{fMakefile, fMain, fSpec} {
		scope.Content.Snapshots = append(scope.Content.Snapshots, runtimecontract.TargetSnapshot{
			TargetRef: f.TargetRef, Content: f.Content, ContentHash: f.ContentHash,
			ContentState: runtimecontract.SnapshotContentStateComplete, Size: int64(len(f.Content)),
		})
	}
	workManifest, err := runtimecontract.CompileRuntimeSemanticImplementationPurposeManifest(
		wCtx.WorkspaceID, wCtx.RunID, wCtx.Definition, wCtx.DefinitionSeed,
		[]runtimecontract.RuntimeDefinitionFocus{focusWork, focusItem2}, wCtx.Activation.ExecutionContract,
		[]runtimecontract.RuntimeOperationAdmissibility{fileCatalog},
		runtimecontract.RuntimeImplementationWorkScopePreview{Request: scopeReq, Observation: &scope}, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	reqWork.SemanticManifest = workManifest
	wCtx.PlanStep, wCtx.BatchID, wCtx.BatchSequence, wCtx.BatchCoverageWorkItemIDs = runtimecontract.RuntimeSemanticPlanStepCoverageOrder, "", 0, nil
	wCtx.WorkContext = &runtimecontract.RuntimeSemanticWorkContext{Content: scope.Content.Clone()}
	refreshSemanticProgressForTest(t, &reqWork)

	// Shared Shell catalog with GenerationContexts & InputReviews for both cwi-001 and cwi-002.
	req1 := runtimeValidationProofRequirementForLLMTest(t, base.SemanticContext.Definition.Revision, item1.ID, item1.SourceID, item1.TargetText, runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", item1.SourceID), "review-recipe-1")
	bind1, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(req1, "review-recipe-1", runtimeValidationCheckAttestationsForLLMTest(req1.RequiredCheckRefs)...)
	if err != nil {
		t.Fatal(err)
	}
	bind1.InputReview = &runtimecontract.RuntimeValidationInputReviewSubject{
		ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
		Files:       []runtimecontract.RuntimeValidationInputReviewFile{fCWI1Test},
	}
	bind1.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*bind1.InputReview, bind1)

	req2 := runtimeValidationProofRequirementForLLMTest(t, base.SemanticContext.Definition.Revision, item2.ID, item2.SourceID, item2.TargetText, runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", item2.SourceID), "review-recipe-2")
	bind2, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(req2, "review-recipe-2", runtimeValidationCheckAttestationsForLLMTest(req2.RequiredCheckRefs)...)
	if err != nil {
		t.Fatal(err)
	}
	bind2.InputReview = &runtimecontract.RuntimeValidationInputReviewSubject{
		ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
		Files:       []runtimecontract.RuntimeValidationInputReviewFile{fCWI2Test},
	}
	bind2.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*bind2.InputReview, bind2)

	shellRev := "shell-review-policy-1"
	shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:       "shell-review",
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ObservedRevision:     shellRev,
		TargetRefs:           []string{"main.go"},
		ValidationRecipeRefs: []string{"review-recipe-1", "review-recipe-2"},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{
			{
				ID: "review-recipe-1", OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
				Readiness: runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "schema-review-1", InputBindingRef: "input-review-1",
				CheckRefs: req1.RequiredCheckRefs, ProofRequirementBindings: []runtimecontract.RuntimeValidationProofRequirementBinding{bind1},
				ProofApplicability: runtimecontract.RuntimeValidationProofDirect, EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
				GenerationContext: &runtimecontract.RuntimeValidationGenerationContext{
					Version: runtimecontract.RuntimeValidationGenerationContextVersion, ContractRef: "owner/project-context/v1",
					ObservedRevision: shellRev, Outcome: runtimecontract.RuntimeValidationGenerationContextComplete,
					Files: []runtimecontract.RuntimeValidationInputReviewFile{fMakefile, fMain, fSpec, fCWI1Test},
				},
			},
			{
				ID: "review-recipe-2", OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
				Readiness: runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "schema-review-2", InputBindingRef: "input-review-2",
				CheckRefs: req2.RequiredCheckRefs, ProofRequirementBindings: []runtimecontract.RuntimeValidationProofRequirementBinding{bind2},
				ProofApplicability: runtimecontract.RuntimeValidationProofDirect, EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
				GenerationContext: &runtimecontract.RuntimeValidationGenerationContext{
					Version: runtimecontract.RuntimeValidationGenerationContextVersion, ContractRef: "owner/project-context/v1",
					ObservedRevision: shellRev, Outcome: runtimecontract.RuntimeValidationGenerationContextComplete,
					Files: []runtimecontract.RuntimeValidationInputReviewFile{fMakefile, fMain, fSpec, fCWI2Test},
				},
			},
		},
		ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{
			{ID: "review-recipe-1", AdapterRef: "owner/review", Command: "check-1", InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol},
			{ID: "review-recipe-2", AdapterRef: "owner/review", Command: "check-2", InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol},
		},
	}
	shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)

	obl1 := runtimecontract.RuntimeSemanticProofObligation{
		CoverageWorkItemID: item1.ID, DeclarationRef: req1.DeclarationRef,
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, ValidationProofRequirement: &req1,
	}
	obl2 := runtimecontract.RuntimeSemanticProofObligation{
		CoverageWorkItemID: item2.ID, DeclarationRef: req2.DeclarationRef,
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, ValidationProofRequirement: &req2,
	}

	buildProofManifest := func(items []runtimecontract.RuntimeCoverageItem, obligations []runtimecontract.RuntimeSemanticProofObligation) runtimecontract.RuntimeSemanticPlanManifest {
		m := base.SemanticManifest.Clone()
		m.WorkspaceID = wsID
		m.RunID = runID
		m.DefinitionSeedHash = seed.Hash
		m.CoverageItems = items
		m.OwnerCatalogs = []runtimecontract.RuntimeOperationAdmissibility{shellCatalog.Clone()}
		m.AllowedOwnerModuleIDs = []string{runtimecontract.RuntimeModuleShell}
		m.AllowedOperationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
		m.AllowedTargetPolicies = []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget}
		m.ProofObligations = obligations
		m.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(m)
		return m
	}

	// 2. proof_batch(cwi-001)
	reqProof1 := base
	reqProof1.SemanticContext = base.SemanticContext.Clone()
	reqProof1.SemanticManifest = buildProofManifest([]runtimecontract.RuntimeCoverageItem{item1, item2}, []runtimecontract.RuntimeSemanticProofObligation{obl1, obl2})
	reqProof1.SemanticContext.PlanStep = runtimecontract.RuntimeSemanticPlanStepProofBatch
	reqProof1.SemanticContext.BatchID = "batch-1"
	reqProof1.SemanticContext.BatchSequence = 1
	reqProof1.SemanticContext.BatchCoverageWorkItemIDs = []common.CoverageWorkItemID{item1.ID}
	refreshSemanticProgressForTest(t, &reqProof1)

	// 3. proof_batch(cwi-002)
	reqProof2 := base
	reqProof2.SemanticContext = base.SemanticContext.Clone()
	reqProof2.SemanticManifest = buildProofManifest([]runtimecontract.RuntimeCoverageItem{item1, item2}, []runtimecontract.RuntimeSemanticProofObligation{obl1, obl2})
	reqProof2.SemanticContext.PlanStep = runtimecontract.RuntimeSemanticPlanStepProofBatch
	reqProof2.SemanticContext.BatchID = "batch-2"
	reqProof2.SemanticContext.BatchSequence = 2
	reqProof2.SemanticContext.BatchCoverageWorkItemIDs = []common.CoverageWorkItemID{item2.ID}
	refreshSemanticProgressForTest(t, &reqProof2)

	// 4. proof_batch(cwi-002, failure_input_review) sharing ownerCatalogs & validationGenerationContexts
	reqFailure := base
	reqFailure.SemanticContext = base.SemanticContext.Clone()
	reqFailure.SemanticManifest = buildProofManifest([]runtimecontract.RuntimeCoverageItem{item2}, []runtimecontract.RuntimeSemanticProofObligation{obl2})
	reqFailure.SemanticContext.PlanStep = runtimecontract.RuntimeSemanticPlanStepProofBatch
	reqFailure.SemanticContext.BatchID = "batch-2-failure-review"
	reqFailure.SemanticContext.BatchSequence = 3
	reqFailure.SemanticContext.BatchCoverageWorkItemIDs = []common.CoverageWorkItemID{item2.ID}

	assertionText := "expected 200, got 500"
	digest := sha256.Sum256([]byte(assertionText))
	m := &reqFailure.SemanticManifest
	c := &reqFailure.SemanticContext
	feedback := runtimecontract.RuntimeSemanticExecutionFeedback{
		WorkspaceID: c.WorkspaceID, RunID: c.RunID, DefinitionRevision: c.Definition.Revision,
		StartupInputHash: c.Definition.StartupInputHash, ManifestHash: m.Hash,
		CoverageWorkItemID: item2.ID, FailedFocusID: "original-focus-cwi2",
		FailureSignature: "failure-cwi2", OwnerModuleID: runtimecontract.RuntimeModuleShell,
		OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
		EvidenceID:    "failure-event-2", EvidenceRevision: "evidence:2",
		DispatchID: "dispatch-2", OperationID: "operation-2", ReceiptRef: "receipt-2", ReceiptHash: "receipt-hash-2",
		Diagnostic: &runtimecontract.RuntimeSemanticExecutionDiagnostic{
			FeedbackHash: "owner-feedback-2", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OriginalClass: "execution_failure", OriginalCode: "validation_failed",
			Signature: "failure-cwi2", SummaryOnly: true,
		},
		Validation: runtimecontract.ProjectRuntimeValidationExecutionFeedback(&runtimecontract.RuntimeValidationObservation{
			RecipeID:                 "review-recipe-2",
			ExecutedChecks:           []string{req2.RequiredCheckRefs[0]},
			FailedChecks:             []string{req2.RequiredCheckRefs[0]},
			FailureDetailProtocolRef: runtimecontract.RuntimeValidationFailureDetailProtocol,
			CheckFailures: []runtimecontract.RuntimeValidationCheckFailure{{
				CheckRef: req2.RequiredCheckRefs[0], TargetRef: fCWI2Test.TargetRef, Line: 10,
				DiagnosticHash: hex.EncodeToString(digest[:]), ComparisonHash: hex.EncodeToString(digest[:]), AssertionText: assertionText,
			}},
		}),
	}
	feedback.Validation.DiagnosticComparisons = []runtimecontract.RuntimeValidationDiagnosticComparison{{
		StageID: "independent", OriginStageID: "original", SourceRef: "source", ExitCode: 0, Reproduction: runtimecontract.ValidationReproductionAbsent,
	}}
	prevReport := runtimecontract.RuntimeValidationInputReview{SubjectHash: bind2.InputReview.Hash}
	for _, check := range bind2.RequiredCheckRefs {
		prevReport.Checks = append(prevReport.Checks, runtimecontract.RuntimeValidationInputCheckReview{
			RequiredCheckRef: check,
			Conclusion:       runtimecontract.RuntimeValidationInputConsistent,
			Reason:           "previous formal input review",
			InputTargetRefs:  []string{fCWI2Test.TargetRef},
			Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
				CriterionText:   item2.TargetText,
				Finding:         runtimecontract.RuntimeValidationInputCovered,
				Reason:          "original criterion preserved",
				InputTargetRefs: []string{fCWI2Test.TargetRef},
			}},
		})
	}
	previousReview, err := runtimecontract.ProjectRuntimeValidationInputReviewFeedback("runtime-input-review-original-2", bind2, prevReport)
	if err != nil {
		t.Fatal(err)
	}
	feedback.PreviousInputReview = &previousReview
	feedback.Hash = runtimecontract.StableRuntimeSemanticExecutionFeedbackHash(feedback)
	m.FailureInputReview = &runtimecontract.RuntimeValidationFailureInputReview{
		BindingRef:         runtimecontract.RuntimeCWIBindingRef{BindingID: "binding-2", BindingHash: "binding-hash-2", FocusID: "original-focus-cwi2", SemanticManifestHash: m.Hash},
		SubjectHash:        bind2.InputReview.Hash,
		FailureFingerprint: "fingerprint-2",
		EvidenceHash:       "evidence-hash-2",
		Feedback:           feedback,
	}
	m.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(*m)
	feedback.ManifestHash = m.Hash
	feedback.Hash = runtimecontract.StableRuntimeSemanticExecutionFeedbackHash(feedback)
	c.ExecutionFeedback = []runtimecontract.RuntimeSemanticExecutionFeedback{feedback}
	refreshSemanticProgressForTest(t, &reqFailure)

	return alignedSemanticFixtures{
		coverageWork:  reqWork,
		proofCWI1:     reqProof1,
		proofCWI2:     reqProof2,
		failureReview: reqFailure,
		specBody:      specBody,
	}
}

func TestSemanticSharedFilesAlignPrefixAcrossCoverageOrderAndProofBatch(t *testing.T) {
	fx := buildAlignedSemanticFixtures(t, "ws-align", "run-align")
	requests := []llmmodels.RuntimeCandidateRequest{fx.coverageWork, fx.proofCWI1, fx.proofCWI2, fx.failureReview}
	providers := make([]llmmodels.ProviderRequest, len(requests))
	wires := make([]json.RawMessage, len(requests))
	cacheKey := ""

	for i, req := range requests {
		p, err := runtimeSemanticPlanProviderRequest(req)
		if err != nil {
			t.Fatalf("render request %d: %v", i, err)
		}
		if err := validateRuntimeSemanticContextIntegrity(req.SemanticContext, req.SemanticManifest, req.CandidateAttempt,
			req.SemanticCorrectionObservation, req.SemanticCorrectionDirective, p.ContextBudget, p.PromptContext); err != nil {
			t.Fatalf("integrity request %d: %v", i, err)
		}
		providers[i] = p
		_, wires[i] = responsesWirePayloadForRequest(&p)
		for g := 0; g <= 2; g++ {
			if p.PromptContext.Sections[g].Content != providers[0].PromptContext.Sections[g].Content {
				t.Fatalf("request %d C%d drifted from coverage_order(work)", i, g)
			}
		}
		if p.ContextBudget.CachePlan.StablePrefixHash != providers[0].ContextBudget.CachePlan.StablePrefixHash {
			t.Fatalf("request %d stablePrefixHash drifted", i)
		}
		key := responsesPromptCacheKey(p)
		if i == 0 {
			cacheKey = key
		} else if key != cacheKey {
			t.Fatalf("request %d prompt_cache_key = %q, want single shared key %q", i, key, cacheKey)
		}
		if i > 0 {
			_, auth, _, _, err := parseRuntimeSemanticC3FromPrompt(p.PromptContext)
			if err != nil {
				t.Fatalf("unmarshal C3 request %d: %v", i, err)
			}
			if len(auth.Schema) == 0 || !strings.Contains(string(auth.Schema), `"validationInputReview"`) {
				t.Fatalf("request %d omitted intact C3.schema", i)
			}
		}
	}

	// Verify byte-for-byte wire prefix alignment through prd/spec.md inside C3.semantic-shared-files
	// across coverage_order(work), proof_batch(cwi-001), and proof_batch(cwi-002),
	// and verify consecutive semantic requests with identical sharedFiles keep identical messages[0..3]
	// and WireCachePrefixes[1] (MessageIndex=3, BlockIndex=0) while messages[4] (C3.semantic-authority) differs.
	encodedSpec, _ := json.Marshal(fx.specBody)
	doubleEncodedSpec, _ := json.Marshal(string(encodedSpec))
	wireSpec := doubleEncodedSpec[1 : len(doubleEncodedSpec)-1]
	specIdx := bytes.Index(wires[0], wireSpec)
	if specIdx <= 0 {
		t.Fatalf("wire 0 missing shared prd/spec.md body")
	}
	sharedThroughSpecEnd := specIdx + len(wireSpec)
	for i := 1; i < len(wires); i++ {
		if len(wires[i]) < sharedThroughSpecEnd || !bytes.Equal(wires[0][:sharedThroughSpecEnd], wires[i][:sharedThroughSpecEnd]) {
			t.Fatalf("wire %d shared prefix with coverage_order(work) diverged before end of prd/spec.md (%d bytes)", i, sharedThroughSpecEnd)
		}
	}
	nextProof := requests[1]
	nextProof.SemanticContext = requests[1].SemanticContext.Clone()
	nextProof.SemanticContext.BatchID = "batch-1-follow-up"
	nextProof.SemanticContext.BatchSequence = 9
	refreshSemanticProgressForTest(t, &nextProof)
	nextProofP, err := runtimeSemanticPlanProviderRequest(nextProof)
	if err != nil {
		t.Fatalf("render consecutive semantic request: %v", err)
	}
	msgsProof1 := sectionMessages(providers[1], false)
	msgsNextProof := sectionMessages(nextProofP, false)
	if !reflect.DeepEqual(msgsProof1[:4], msgsNextProof[:4]) {
		t.Fatal("consecutive semantic requests with identical sharedFiles diverged in messages[0..3]")
	}
	if reflect.DeepEqual(msgsProof1[4], msgsNextProof[4]) {
		t.Fatal("consecutive semantic requests unexpectedly had identical messages[4] (C3.semantic-authority)")
	}
	bProof1 := cloneProviderContextBudget(providers[1].ContextBudget)
	bNextProof := cloneProviderContextBudget(nextProofP.ContextBudget)
	instrProof1, _ := responsesWirePayloadForRequest(&providers[1])
	instrNextProof, wireNextProof := responsesWirePayloadForRequest(&nextProofP)
	observeResponsesCacheWire(bProof1, responsesRequest{Model: providers[1].Model, Instructions: instrProof1, Input: wires[1], PromptCacheKey: responsesPromptCacheKey(providers[1])})
	observeResponsesCacheWire(bNextProof, responsesRequest{Model: nextProofP.Model, Instructions: instrNextProof, Input: wireNextProof, PromptCacheKey: responsesPromptCacheKey(nextProofP)})
	if len(bProof1.WireCachePrefixes) < 2 || len(bNextProof.WireCachePrefixes) < 2 ||
		bProof1.WireCachePrefixes[1].MessageIndex != 0 || bProof1.WireCachePrefixes[1].BlockIndex != 0 ||
		bProof1.WireCachePrefixes[1].Hash != bNextProof.WireCachePrefixes[1].Hash {
		t.Fatalf("consecutive semantic WireCachePrefixes[1] drifted: p1=%+v next=%+v", bProof1.WireCachePrefixes, bNextProof.WireCachePrefixes)
	}

	// Verify logical C3 prefix ends[0] (manifest through validationGenerationContexts inside C3.semantic-authority)
	// is byte-for-byte identical between proof_batch(cwi-002) and proof_batch(cwi-002, failure_input_review),
	// while sectionMessages emits single-block message items for implicit prefix caching.
	msgsProof2 := sectionMessages(providers[2], false)
	msgsFailure := sectionMessages(providers[3], false)
	assertSingleBlockMessageLayout(t, msgsProof2)
	assertSingleBlockMessageLayout(t, msgsFailure)
	endsProof2 := sectionLogicalC3PrefixEnds(providers[2].PromptContext.Sections[4].ID, providers[2].PromptContext.Sections[4].Content)
	endsFailure := sectionLogicalC3PrefixEnds(providers[3].PromptContext.Sections[4].ID, providers[3].PromptContext.Sections[4].Content)
	if len(endsProof2) != 3 || len(endsFailure) != 3 {
		t.Fatalf("unexpected logical C3.semantic-authority boundaries proof2=%v failure=%v, want 3", endsProof2, endsFailure)
	}
	if providers[2].PromptContext.Sections[4].Content[:endsProof2[1]] != providers[3].PromptContext.Sections[4].Content[:endsFailure[1]] {
		t.Fatal("proof_batch(cwi-002) and proof_batch(cwi-002, failure_input_review) diverged before coverageItems/proofObligations")
	}

	// Fail-closed tamper checks across C3.semantic-shared-files & C3.semantic-authority.
	tamperCases := []struct {
		name      string
		sectionID string
		mutate    func(shared *jsonMap, auth *jsonMap)
	}{
		{"orphan sharedFile", "C3.semantic-shared-files", func(shared, _ *jsonMap) {
			shared.appendSharedFile("workorch_validation/orphan_test.go", "orphan content")
		}},
		{"unsorted sharedFiles", "C3.semantic-shared-files", func(shared, _ *jsonMap) { shared.reverseSharedFiles() }},
		{"wrong hash", "C3.semantic-shared-files", func(shared, _ *jsonMap) { shared.setSharedFileHash(0, "wrong-hash") }},
		{"wrong target", "C3.semantic-shared-files", func(shared, _ *jsonMap) { shared.setSharedFileTarget(0, "wrong-target.txt") }},
		{"unexpected field in shared", "C3.semantic-shared-files", func(shared, auth *jsonMap) { shared.raw["manifest"] = auth.raw["manifest"] }},
		{"missing ref", "C3.semantic-authority", func(_, auth *jsonMap) { auth.popSharedFileRef() }},
		{"duplicate slot", "C3.semantic-authority", func(_, auth *jsonMap) { auth.duplicateFirstSharedFileRef() }},
		{"mixed inline+ref", "C3.semantic-authority", func(shared, auth *jsonMap) { auth.restoreFirstGenerationInlineContentFrom(shared) }},
		{"hoisted sharedFiles in authority", "C3.semantic-authority", func(shared, auth *jsonMap) { auth.raw["sharedFiles"] = shared.raw["sharedFiles"] }},
	}
	for _, tc := range tamperCases {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			cloned := cloneProviderRequestForTest(providers[2])
			sharedMap := newJSONMap(t, []byte(cloned.PromptContext.Sections[3].Content))
			authMap := newJSONMap(t, []byte(cloned.PromptContext.Sections[4].Content))
			tc.mutate(sharedMap, authMap)
			cloned.PromptContext.Sections[3].Content = string(sharedMap.marshal(t))
			cloned.PromptContext.Sections[4].Content = string(authMap.marshal(t))

			_, _, unmarshalErr := unmarshalRuntimeSemanticC3([]byte(cloned.PromptContext.Sections[3].Content), []byte(cloned.PromptContext.Sections[4].Content))
			integrityErr := validateRuntimeSemanticContextIntegrity(
				requests[2].SemanticContext, requests[2].SemanticManifest, requests[2].CandidateAttempt,
				requests[2].SemanticCorrectionObservation, requests[2].SemanticCorrectionDirective,
				cloned.ContextBudget, cloned.PromptContext,
			)
			if unmarshalErr == nil && integrityErr == nil {
				t.Fatalf("tampered %s (%s) was neither rejected at decode nor integrity gate", tc.sectionID, tc.name)
			}
			if integrityErr == nil {
				t.Fatalf("tampered %s (%s) bypassed validateRuntimeSemanticContextIntegrity", tc.sectionID, tc.name)
			}
		})
	}
}

type jsonMap struct {
	raw map[string]json.RawMessage
}

func newJSONMap(t *testing.T, data []byte) *jsonMap {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return &jsonMap{raw: m}
}

func (m *jsonMap) marshal(t *testing.T) []byte {
	t.Helper()
	b, err := json.Marshal(m.raw)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (m *jsonMap) sharedFiles(t *testing.T) []runtimeSemanticSharedFile {
	t.Helper()
	var files []runtimeSemanticSharedFile
	if err := json.Unmarshal(m.raw["sharedFiles"], &files); err != nil {
		t.Fatal(err)
	}
	return files
}

func (m *jsonMap) setSharedFiles(t *testing.T, files []runtimeSemanticSharedFile) {
	t.Helper()
	b, err := json.Marshal(files)
	if err != nil {
		t.Fatal(err)
	}
	m.raw["sharedFiles"] = b
}

func (m *jsonMap) appendSharedFile(target, body string) {
	var files []runtimeSemanticSharedFile
	_ = json.Unmarshal(m.raw["sharedFiles"], &files)
	files = append(files, runtimeSemanticSharedFile{
		TargetRef:   target,
		Content:     body,
		ContentHash: runtimecontract.RuntimeValidationInputContentHash(body),
	})
	m.raw["sharedFiles"], _ = json.Marshal(files)
}

func (m *jsonMap) reverseSharedFiles() {
	var files []runtimeSemanticSharedFile
	_ = json.Unmarshal(m.raw["sharedFiles"], &files)
	for l, r := 0, len(files)-1; l < r; l, r = l+1, r-1 {
		files[l], files[r] = files[r], files[l]
	}
	m.raw["sharedFiles"], _ = json.Marshal(files)
}

func (m *jsonMap) setSharedFileHash(idx int, hash string) {
	var files []runtimeSemanticSharedFile
	_ = json.Unmarshal(m.raw["sharedFiles"], &files)
	files[idx].ContentHash = hash
	m.raw["sharedFiles"], _ = json.Marshal(files)
}

func (m *jsonMap) setSharedFileTarget(idx int, target string) {
	var files []runtimeSemanticSharedFile
	_ = json.Unmarshal(m.raw["sharedFiles"], &files)
	files[idx].TargetRef = target
	m.raw["sharedFiles"], _ = json.Marshal(files)
}

func (m *jsonMap) popSharedFileRef() {
	var refs []runtimeSemanticSharedFileRef
	_ = json.Unmarshal(m.raw["sharedFileRefs"], &refs)
	m.raw["sharedFileRefs"], _ = json.Marshal(refs[:len(refs)-1])
}

func (m *jsonMap) duplicateFirstSharedFileRef() {
	var refs []runtimeSemanticSharedFileRef
	_ = json.Unmarshal(m.raw["sharedFileRefs"], &refs)
	refs = append(refs, refs[0])
	m.raw["sharedFileRefs"], _ = json.Marshal(refs)
}

func (m *jsonMap) restoreFirstGenerationInlineContentFrom(shared *jsonMap) {
	var refs []runtimeSemanticSharedFileRef
	_ = json.Unmarshal(m.raw["sharedFileRefs"], &refs)
	var files []runtimeSemanticSharedFile
	_ = json.Unmarshal(shared.raw["sharedFiles"], &files)
	var manifest runtimeSemanticManifestProjection
	_ = json.Unmarshal(m.raw["manifest"], &manifest)
	for _, ref := range refs {
		if ref.Scope == semanticSharedFileScopeGeneration {
			manifest.ValidationGenerationContexts[ref.Owner].Context.Files[ref.Slot].Content = files[ref.Shared].Content
			break
		}
	}
	m.raw["manifest"], _ = json.Marshal(manifest)
}

func cloneProviderRequestForTest(src llmmodels.ProviderRequest) llmmodels.ProviderRequest {
	dst := src
	if src.PromptContext != nil {
		pc := *src.PromptContext
		pc.Sections = append([]llmmodels.PromptSection(nil), src.PromptContext.Sections...)
		dst.PromptContext = &pc
	}
	if src.ContextBudget != nil {
		cb := *src.ContextBudget
		dst.ContextBudget = &cb
	}
	return dst
}

func buildAssessmentRequestForCacheTest(
	t *testing.T,
	wsID common.WorkspaceID,
	runID common.RunID,
	focusID string,
	cwiID common.CoverageWorkItemID,
	evRev string,
	reqEvidenceKinds []string,
	evSourceRef string,
	cr *runtimecontract.RuntimeChangeReviewContext,
) llmmodels.RuntimeCandidateRequest {
	t.Helper()
	facts := runtimecontract.RuntimeFacts{
		Activation: runtimecontract.RuntimeActivationContext{
			ProviderSelection: runtimecontract.ProviderInferenceSelection{
				Target: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "gpt-4o"},
			},
			StageSoulBindings: []runtimecontract.RuntimeStageSoulBinding{{
				Stage: "validation",
				Soul: runtimecontract.RuntimeSoulContext{
					ID: "soul-validation", Revision: 1, ContentHash: "soul-validation-hash", SourceProvenance: "test",
					Instructions: "validation soul prefix\n" + strings.Repeat("v", 2048),
				},
			}},
		},
		WorkspaceID: wsID, RunID: runID, DefinitionRevision: "definition-1", EvidenceRevision: evRev,
		Focus: runtimecontract.CoverageFocus{
			ID: focusID, CoverageWorkItemIDs: []common.CoverageWorkItemID{cwiID},
			RequiredEvidenceKinds: reqEvidenceKinds, RequireAssessment: true,
		},
		Coverage: []runtimecontract.RuntimeCoverageItemFact{{ID: cwiID, State: runtimecontract.RuntimeCoverageItemStateOpen}},
		Evidence: runtimecontract.EvidenceLedger{Accepted: []runtimecontract.EvidenceFact{{
			ID: common.EvidenceRecordID("runtime-operation-" + string(cwiID)), Kind: runtimecontract.EvidenceKindStateChange,
			SourceRef: evSourceRef, EvidenceRefs: []string{"workorch://workspace/main.go"},
			CoverageWorkItemIDs: []common.CoverageWorkItemID{cwiID},
		}}},
		Capabilities: runtimecontract.RuntimeCapabilities{StateChangeKinds: []string{"file/write"}},
		Resources: runtimecontract.RuntimeResourceFacts{ProviderCeiling: &runtimecontract.ProviderCeiling{
			Selection: runtimecontract.ProviderInferenceSelection{
				Target: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "gpt-4o"},
			},
			ContextWindowTokens: 128000, ProviderMaxOutputTokens: 16384, EffectiveMaxOutputTokens: 4096,
			MaxInputTokens: 92928, MaxBytes: 256 * 1024, CapabilityRevision: "capability-1", ConfigurationRevision: "config-1",
		}},
	}
	sealRuntimeProviderTestPolicies(&facts)
	facts.Focus.TargetSelectorRef = "selector/assessment-test"
	facts.Focus.TargetSelectorOwnerRef = runtimecontract.RuntimeModuleFile
	facts.Focus.TargetSelectorSubjectRef = "workspace"
	proofs := make([]runtimecontract.CoverageEvidenceProof, 0, len(reqEvidenceKinds))
	for _, kind := range reqEvidenceKinds {
		switch kind {
		case runtimecontract.EvidenceKindStateChange:
			proofs = append(proofs, runtimecontract.CoverageEvidenceProof{
				EvidenceKind:          runtimecontract.EvidenceKindStateChange,
				AllowedOperationKinds: []string{runtimecontract.StepKindFileWrite},
				RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
			})
		case runtimecontract.EvidenceKindValidation:
			req := runtimeValidationProofRequirementForLLMTest(
				t, facts.DefinitionRevision, cwiID, string(cwiID), "validation requirement",
				runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", string(cwiID)),
				"recipe/assessment-"+string(cwiID),
			)
			proofs = append(proofs, runtimecontract.CoverageEvidenceProof{
				EvidenceKind:                   runtimecontract.EvidenceKindValidation,
				AllowedOperationKinds:          []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
				RequiredEffectScopes:           []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectNone},
				ValidationRecipeID:             "recipe/assessment-" + string(cwiID),
				ValidationProofRequirementHash: req.Hash,
				RequiredCheckRefs:              append([]string(nil), req.RequiredCheckRefs...),
				ValidationCheckAttestations:    runtimeValidationCheckAttestationsForLLMTest(req.RequiredCheckRefs),
			})
		}
	}
	binding := runtimecontract.CoverageEvidenceBinding{
		ID: "binding/assessment/" + string(cwiID), CoverageWorkItemID: cwiID, FocusID: facts.Focus.ID,
		DefinitionRevision: facts.DefinitionRevision,
		Proofs:             proofs,
		TargetSelectorRef:  facts.Focus.TargetSelectorRef, TargetSelectorOwnerRef: facts.Focus.TargetSelectorOwnerRef,
		TargetSelectorSubjectRef: facts.Focus.TargetSelectorSubjectRef, DeclarationRef: "definition/" + string(cwiID),
	}
	binding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(binding)
	facts.Focus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{binding}
	facts.Evidence.Accepted[0].FocusID = facts.Focus.ID
	facts.Evidence.Accepted[0].BindingRefs = []string{binding.ID}
	facts = facts.Normalized()

	decision, err := runtimecontract.SealRuntimeDecision(facts, runtimecontract.RuntimeDecision{
		State: runtimecontract.ConvergenceStateNeedAssessment, Focus: facts.Focus,
		RequiredOutput: runtimecontract.RequiredOutputContract{
			RequiredEvidenceKinds: append([]string(nil), reqEvidenceKinds...),
			CoverageWorkItemIDs:   facts.Focus.CoverageWorkItemIDs,
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	definition := runtimecontract.RuntimeDefinitionContext{
		StartupInputHash: "startup-input-" + string(wsID),
		Revision:         "definition-1", GoalID: "goal-1", GoalDefinition: "goal", DoDID: "dod-1", DoDDefinition: "dod",
	}
	prefix := runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(definition, facts.Activation.ExecutionContract)
	context := runtimecontract.RuntimeCandidateContextForDecision(facts, decision, nil)
	context.ChangeReview = cr.Clone()
	manifest := runtimeCandidateManifestForRequest(t, decision, context)
	return llmmodels.RuntimeCandidateRequest{
		DocumentKind:      runtimecontract.RuntimeProviderDocumentOperations,
		RequestIdentity:   runtimecontract.RuntimeCandidateRequestIdentity{LogicalRequestID: "assess-" + string(cwiID)},
		Decision:          decision,
		Transaction:       decision.AuthorityTransaction(),
		StablePrefixHash:  prefix,
		CandidateManifest: manifest,
		DefinitionContext: definition,
		CandidateContext:  context,
	}
}

func makeTestChangeReviewContext(wsID common.WorkspaceID, runID common.RunID) *runtimecontract.RuntimeChangeReviewContext {
	mainV1 := "package main\nfunc v1() {}\n" + strings.Repeat("// v1 body "+string(wsID)+"\n", 30)
	mainV2 := "package main\nfunc v2() {}\n" + strings.Repeat("// v2 body "+string(wsID)+"\n", 30)
	readmeBody := "# Deliverable\n" + strings.Repeat("line for "+string(wsID)+"\n", 30)
	fMainV1 := makeTestReviewFile("main.go", mainV1)
	fMainV2 := makeTestReviewFile("main.go", mainV2)
	fReadme := makeTestReviewFile("README.md", readmeBody)

	op0 := runtimecontract.RuntimeOperation{
		ID: "op-write-main", Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{"main.go"},
		Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &fMainV1.Content}},
	}
	op1 := runtimecontract.RuntimeOperation{
		ID: "op-edit-main", Kind: runtimecontract.StepKindFileEdit, TargetRefs: []string{"main.go"},
		Parameters: []runtimecontract.OperationParameter{
			{Name: "oldText", String: &fMainV1.Content},
			{Name: "newText", String: &fMainV2.Content},
		},
	}
	op2 := runtimecontract.RuntimeOperation{
		ID: "op-write-readme", Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{"README.md"},
		Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &fReadme.Content}},
	}
	return &runtimecontract.RuntimeChangeReviewContext{
		WorkspaceID:        wsID,
		RunID:              runID,
		DefinitionRevision: "definition-1",
		Current:            []runtimecontract.RuntimeValidationInputReviewFile{fMainV2, fReadme},
		Changes: []runtimecontract.RuntimeChangeReviewOperation{
			{
				Operation: op0, OperationHash: runtimecontract.StableRuntimeOperationHash(op0),
				ExecutionKey: "key-0", Fence: 1, DispatchID: "disp-0", OperationID: op0.ID,
				OwnerModuleID: runtimecontract.RuntimeModuleFile, ReceiptRef: "rcpt-0", ReceiptHash: "rh-0",
				TargetRef: "main.go", AfterHash: fMainV1.ContentHash,
			},
			{
				Operation: op1, OperationHash: runtimecontract.StableRuntimeOperationHash(op1),
				ExecutionKey: "key-1", Fence: 2, DispatchID: "disp-1", OperationID: op1.ID,
				OwnerModuleID: runtimecontract.RuntimeModuleFile, ReceiptRef: "rcpt-1", ReceiptHash: "rh-1",
				TargetRef: "main.go", BeforeHash: fMainV1.ContentHash, AfterHash: fMainV2.ContentHash,
				Baseline: &fMainV1,
			},
			{
				Operation: op2, OperationHash: runtimecontract.StableRuntimeOperationHash(op2),
				ExecutionKey: "key-2", Fence: 3, DispatchID: "disp-2", OperationID: op2.ID,
				OwnerModuleID: runtimecontract.RuntimeModuleFile, ReceiptRef: "rcpt-2", ReceiptHash: "rh-2",
				TargetRef: "README.md", AfterHash: fReadme.ContentHash,
			},
		},
	}
}

func assertSingleBlockMessageLayout(t *testing.T, msgs []responsesInputMessage) {
	t.Helper()
	for i, msg := range msgs {
		if msg.Type != "message" || len(msg.Content) != 1 || msg.Content[0].Type != "input_text" {
			t.Fatalf("message[%d] unexpected layout: type=%q blocks=%d", i, msg.Type, len(msg.Content))
		}
	}
}

func TestNeedAssessmentChangeReviewInC3AlignsPrefixAcrossConsecutiveAssessments(t *testing.T) {
	cr := makeTestChangeReviewContext("ws-assess", "run-assess")
	r1 := buildAssessmentRequestForCacheTest(
		t, "ws-assess", "run-assess", "focus-1", "cwi-1", "runtime-evidence-00000000000000000001",
		[]string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation},
		"workorch://runtime-operations/dispatch-1/op-1", cr,
	)
	r2 := buildAssessmentRequestForCacheTest(
		t, "ws-assess", "run-assess", "focus-2", "cwi-2", "runtime-evidence-00000000000000000002",
		[]string{runtimecontract.EvidenceKindStateChange},
		"workorch://runtime-operations/dispatch-2/op-2", cr,
	)

	p1, err := runtimeProviderRequest(r1)
	if err != nil {
		t.Fatalf("render r1: %v", err)
	}
	p2, err := runtimeProviderRequest(r2)
	if err != nil {
		t.Fatalf("render r2: %v", err)
	}
	for i := 0; i <= 2; i++ {
		if p1.PromptContext.Sections[i].Content != p2.PromptContext.Sections[i].Content {
			t.Fatalf("consecutive assessments drifted C%d", i)
		}
	}
	if p1.PromptContext.Sections[0].Content != runtimeCandidateContractCatalogCurrent() {
		t.Fatal("C0 modified unexpectedly")
	}
	if p1.ContextBudget.CachePlan.StablePrefixHash != p2.ContextBudget.CachePlan.StablePrefixHash {
		t.Fatal("consecutive assessments drifted StablePrefixHash")
	}

	var shared1 runtimeCandidateSharedContextProjection
	if err := json.Unmarshal([]byte(p1.PromptContext.Sections[3].Content), &shared1); err != nil {
		t.Fatalf("unmarshal C3 shared context: %v", err)
	}
	if shared1.ChangeReview == nil || len(shared1.ChangeReview.ValueRefs) == 0 {
		t.Fatalf("expected compacted C3.runtime-shared-context.changeReview, got %+v", shared1.ChangeReview)
	}
	var tail1 runtimeCandidateExecutionTailProjection
	if err := json.Unmarshal([]byte(p1.PromptContext.Sections[5].Content), &tail1); err != nil {
		t.Fatalf("unmarshal C4: %v", err)
	}
	if tail1.ChangeReviewRef != candidateChangeReviewRef || tail1.ChangeReview != nil {
		t.Fatalf("unexpected C4 changeReview state: ref=%q inline=%+v", tail1.ChangeReviewRef, tail1.ChangeReview)
	}

	msgs1 := sectionMessages(p1, false)
	msgs2 := sectionMessages(p2, false)
	assertSingleBlockMessageLayout(t, msgs1)
	assertSingleBlockMessageLayout(t, msgs2)
	if !reflect.DeepEqual(msgs1[:4], msgs2[:4]) {
		t.Fatal("consecutive assessments diverged in messages[0..3] (C0..C2 + C3.runtime-shared-context)")
	}
	if reflect.DeepEqual(msgs1[4], msgs2[4]) {
		t.Fatal("consecutive assessments unexpectedly shared volatile C3.runtime-authority message[4]")
	}
	ends1 := sectionLogicalC3PrefixEnds(p1.PromptContext.Sections[4].ID, p1.PromptContext.Sections[4].Content)
	ends2 := sectionLogicalC3PrefixEnds(p2.PromptContext.Sections[4].ID, p2.PromptContext.Sections[4].Content)
	if len(ends1) < 2 || len(ends2) < 2 {
		t.Fatalf("unexpected logical C3 prefix count e1=%v e2=%v", ends1, ends2)
	}
	b1 := cloneProviderContextBudget(p1.ContextBudget)
	b2 := cloneProviderContextBudget(p2.ContextBudget)
	instr1, in1 := responsesWirePayloadForRequest(&p1)
	instr2, in2 := responsesWirePayloadForRequest(&p2)
	observeResponsesCacheWire(b1, responsesRequest{Model: p1.Model, Instructions: instr1, Input: in1, PromptCacheKey: responsesPromptCacheKey(p1)})
	observeResponsesCacheWire(b2, responsesRequest{Model: p2.Model, Instructions: instr2, Input: in2, PromptCacheKey: responsesPromptCacheKey(p2)})
	if b1.WireCacheMode != "implicit_prefix" || b1.WireCacheBreakpoints != 0 || len(b1.WireCachePrefixes) < 2 || len(b2.WireCachePrefixes) < 2 ||
		b1.WireCachePrefixes[1].MessageIndex != 0 || b1.WireCachePrefixes[1].BlockIndex != 0 || b1.WireCachePrefixes[1].Hash != b2.WireCachePrefixes[1].Hash {
		t.Fatalf("C3 activation+changeReview wire prefix drifted: b1=%+v b2=%+v", b1.WireCachePrefixes, b2.WireCachePrefixes)
	}

	mC3 := runtimeProviderContextSectionMetrics(p1.PromptContext.Sections[3], p1.PromptContext)
	if mC3.LocalReferences != len(shared1.ChangeReview.BaselineRefs)+len(shared1.ChangeReview.ValueRefs) || mC3.LocalReferences == 0 || mC3.ExpandedBytes <= mC3.BodyBytes {
		t.Fatalf("unexpected C3 shared-context metrics: %+v", mC3)
	}
	mC4 := runtimeProviderContextSectionMetrics(p1.PromptContext.Sections[5], p1.PromptContext)
	if mC4.LocalReferences != 1 || mC4.ExpandedBytes <= mC4.BodyBytes {
		t.Fatalf("unexpected C4 metrics: %+v", mC4)
	}

	// Verify freezeRuntimeProviderInput + attempt=1 correction composition preserves C0..C3 & cache key.
	wire := runtimeCandidateWireForTest(t, r1.CandidateManifest)
	expected := runtimecontract.RuntimeExpectedDocumentContract{
		SchemaVersion:             runtimecontract.RuntimeExpectedDocumentSchemaCurrent,
		DocumentKind:              r1.DocumentKind,
		OperationsContextEncoding: runtimecontract.RuntimeOperationsContextEncoding,
		ManifestHash:              r1.CandidateManifest.Hash,
		WireContractHash:          wire.Hash,
		LogicalRequestID:          r1.RequestIdentity.LogicalRequestID,
		StablePrefixHash:          r1.StablePrefixHash,
		MaxOutputTokens:           r1.CandidateContext.Resources.ProviderCeiling.EffectiveMaxOutputTokens,
		MaxRecoveryAttempts:       1,
	}
	expected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expected)
	r1Frozen := r1
	r1Frozen.ExpectedDocument = &expected
	p1Frozen, err := runtimeProviderRequest(r1Frozen)
	if err != nil {
		t.Fatalf("render r1Frozen: %v", err)
	}
	rawFrozen, refFrozen, err := freezeRuntimeProviderInput(r1Frozen, p1Frozen)
	if err != nil {
		t.Fatalf("freeze r1: %v", err)
	}

	failure := runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid", Reason: "missing field",
	}
	corrObs, corrInput := runtimeCandidateCorrectionPairForProviderTest(failure, r1.CandidateManifest.Hash, "$.evidenceRefs", "field_present")
	corrReq := r1Frozen
	corrReq.BaseFrozenInput = rawFrozen
	corrReq.BaseFrozenInputRef = refFrozen
	corrReq.CandidateAttempt = 1
	corrReq.CandidateCorrectionObservation = corrObs
	corrReq.CandidateCorrection = corrInput
	corrExpected := expected.Clone()
	corrExpected.CorrectionAttempt = 1
	corrExpected.LogicalRequestID = "assess-cwi-1-correction"
	corrExpected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(corrExpected)
	corrReq.ExpectedDocument = &corrExpected
	corrReq.RequestIdentity.LogicalRequestID = corrExpected.LogicalRequestID

	pCorr, err := runtimeProviderRequest(corrReq)
	if err != nil {
		t.Fatalf("render attempt=1 correction: %v", err)
	}
	rawCorr, refCorr, err := freezeRuntimeProviderInput(corrReq, pCorr)
	if err != nil {
		t.Fatalf("freeze attempt=1 correction: %v", err)
	}
	corrReq.FrozenInput, corrReq.FrozenInputRef = rawCorr, refCorr
	restoredCorr, err := runtimeProviderRequestForSubmission(corrReq)
	if err != nil {
		t.Fatalf("restore attempt=1 correction submission: %v", err)
	}
	var baseFrozen runtimeFrozenProviderInput
	if err := json.Unmarshal(rawFrozen, &baseFrozen); err != nil {
		t.Fatal(err)
	}
	if restoredCorr.FrozenCacheKey != baseFrozen.CacheKey {
		t.Fatalf("correction cache key = %q, want %q", restoredCorr.FrozenCacheKey, baseFrozen.CacheKey)
	}
	var baseMsgs, corrMsgs []responsesInputMessage
	if err := json.Unmarshal(baseFrozen.Messages, &baseMsgs); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(restoredCorr.FrozenSectionMessages, &corrMsgs); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(baseMsgs[:5], corrMsgs[:5]) {
		t.Fatal("attempt=1 correction modified C0..C3 physical messages")
	}
	if err := validateRuntimeCandidateExecutionTail(corrReq.CandidateContext, corrReq.CandidateManifest, restoredCorr.PromptContext); err != nil {
		t.Fatalf("attempt=1 correction failed validateRuntimeCandidateExecutionTail: %v", err)
	}

	// Fail-closed tamper checks for assessment C3/C4 changeReview contract.
	tamperCases := []string{
		"inline_c4_change_review",
		"missing_c3_change_review",
		"wrong_change_review_ref",
		"non_assessment_c3_change_review",
		"cyclic_baseline_ref_in_c3",
		"hoisted_activation_in_authority",
		"unexpected_field_in_shared_context",
	}
	for _, tc := range tamperCases {
		t.Run("reject_"+tc, func(t *testing.T) {
			switch tc {
			case "inline_c4_change_review":
				bad := cloneProviderRequestForTest(p1)
				var tail runtimeCandidateExecutionTailProjection
				_ = json.Unmarshal([]byte(bad.PromptContext.Sections[5].Content), &tail)
				tail.ChangeReview = cr.Clone()
				b, _ := json.Marshal(tail)
				bad.PromptContext.Sections[5].Content = string(b)
				if err := validateRuntimeCandidateContextIntegrity(r1.DefinitionContext, r1.CandidateContext, r1.CandidateManifest, 0, nil, bad.ContextBudget, bad.PromptContext); err == nil {
					t.Fatal("accepted inline C4 changeReview")
				}
			case "missing_c3_change_review":
				bad := cloneProviderRequestForTest(p1)
				var shared runtimeCandidateSharedContextProjection
				_ = json.Unmarshal([]byte(bad.PromptContext.Sections[3].Content), &shared)
				shared.ChangeReview = nil
				b, _ := json.Marshal(shared)
				bad.PromptContext.Sections[3].Content = string(b)
				if err := validateRuntimeCandidateContextIntegrity(r1.DefinitionContext, r1.CandidateContext, r1.CandidateManifest, 0, nil, bad.ContextBudget, bad.PromptContext); err == nil {
					t.Fatal("accepted missing C3.runtime-shared-context.changeReview")
				}
			case "wrong_change_review_ref":
				bad := cloneProviderRequestForTest(p1)
				var tail runtimeCandidateExecutionTailProjection
				_ = json.Unmarshal([]byte(bad.PromptContext.Sections[5].Content), &tail)
				tail.ChangeReviewRef = "C4.foreign"
				b, _ := json.Marshal(tail)
				bad.PromptContext.Sections[5].Content = string(b)
				if err := validateRuntimeCandidateContextIntegrity(r1.DefinitionContext, r1.CandidateContext, r1.CandidateManifest, 0, nil, bad.ContextBudget, bad.PromptContext); err == nil {
					t.Fatal("accepted wrong changeReviewRef")
				}
			case "non_assessment_c3_change_review":
				nonAssess := buildAssessmentRequestForCacheTest(
					t, "ws-non-assess", "run-non-assess", "focus-na", "cwi-na", "ev-na",
					[]string{runtimecontract.EvidenceKindStateChange}, "workorch://op/1", nil,
				)
				nonAssess.CandidateContext.RequiredState = runtimecontract.ConvergenceStateNeedGovernance
				nonAssess.CandidateContext.ChangeReview = cr.Clone()
				nonAssess.CandidateManifest = runtimeCandidateManifestForRequest(t, nonAssess.Decision, nonAssess.CandidateContext)
				if _, err := runtimeProviderRequest(nonAssess); err == nil {
					t.Fatal("accepted non-assessment request with changeReview")
				}
			case "cyclic_baseline_ref_in_c3":
				bad := cloneProviderRequestForTest(p1)
				var shared runtimeCandidateSharedContextProjection
				_ = json.Unmarshal([]byte(bad.PromptContext.Sections[3].Content), &shared)
				shared.ChangeReview.Changes[1].Baseline.Content = ""
				shared.ChangeReview.BaselineRefs = []runtimeChangeReviewBaselineRef{{Change: 1, SourceKind: "baseline", SourceIndex: 1}}
				b, _ := json.Marshal(shared)
				bad.PromptContext.Sections[3].Content = string(b)
				if err := validateRuntimeCandidateContextIntegrity(r1.DefinitionContext, r1.CandidateContext, r1.CandidateManifest, 0, nil, bad.ContextBudget, bad.PromptContext); err == nil {
					t.Fatal("accepted cyclic baseline ref in C3.runtime-shared-context.changeReview")
				}
			case "hoisted_activation_in_authority":
				bad := cloneProviderRequestForTest(p1)
				bad.PromptContext.Sections[4].Content = strings.Replace(bad.PromptContext.Sections[4].Content, `"context":{`, `"context":{"activation":{},`, 1)
				if _, _, _, _, err := runtimeCandidateAuthorityFromPrompt(bad.PromptContext); err == nil {
					t.Fatal("accepted hoisted activation field in C3.runtime-authority.context")
				}
			case "unexpected_field_in_shared_context":
				bad := cloneProviderRequestForTest(p1)
				bad.PromptContext.Sections[3].Content = strings.Replace(bad.PromptContext.Sections[3].Content, `{`, `{"outputContract":{},`, 1)
				if _, _, _, _, err := runtimeCandidateAuthorityFromPrompt(bad.PromptContext); err == nil {
					t.Fatal("accepted unexpected field in C3.runtime-shared-context")
				}
			}
		})
	}
}

func TestC3CacheLayoutMultiWorkspaceIsolation(t *testing.T) {
	t.Parallel()
	type workspaceResult struct {
		ws          common.WorkspaceID
		semReq      llmmodels.RuntimeCandidateRequest
		semProvider llmmodels.ProviderRequest
		assReq      llmmodels.RuntimeCandidateRequest
		assProvider llmmodels.ProviderRequest
	}
	buildWS := func(t *testing.T, ws common.WorkspaceID, run common.RunID) workspaceResult {
		t.Helper()
		fx := buildAlignedSemanticFixtures(t, ws, run)
		// Force identical shared filenames AND file bodies across both workspaces
		// to prove workspace identity/cache-key and C3/C4 isolation never conflate them.
		semReq := fx.proofCWI1
		for i := range semReq.SemanticManifest.OwnerCatalogs[0].ValidationSurfaces[0].GenerationContext.Files {
			f := &semReq.SemanticManifest.OwnerCatalogs[0].ValidationSurfaces[0].GenerationContext.Files[i]
			f.Content = "identical body for " + f.TargetRef
			f.ContentHash = runtimecontract.RuntimeValidationInputContentHash(f.Content)
		}
		fInput := &semReq.SemanticManifest.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].InputReview.Files[0]
		fInput.Content = "identical body for " + fInput.TargetRef
		fInput.ContentHash = runtimecontract.RuntimeValidationInputContentHash(fInput.Content)
		semReq.SemanticManifest.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(
			*semReq.SemanticManifest.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].InputReview,
			semReq.SemanticManifest.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0],
		)
		semReq.SemanticManifest.OwnerCatalogs[0].SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(semReq.SemanticManifest.OwnerCatalogs[0])
		semReq.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(semReq.SemanticManifest)
		refreshSemanticProgressForTest(t, &semReq)
		semP, err := runtimeSemanticPlanProviderRequest(semReq)
		if err != nil {
			t.Fatalf("%s semantic render: %v", ws, err)
		}
		if err := validateRuntimeSemanticContextIntegrity(semReq.SemanticContext, semReq.SemanticManifest, 0, nil, nil, semP.ContextBudget, semP.PromptContext); err != nil {
			t.Fatalf("%s semantic integrity: %v", ws, err)
		}

		cr := makeTestChangeReviewContext(ws, run)
		// Normalize Current/Changes content to identical bodies too while keeping ws identity.
		bodyIdent := "shared assessment body\n" + strings.Repeat("line\n", 20)
		fIdent := makeTestReviewFile("main.go", bodyIdent)
		opIdent := runtimecontract.RuntimeOperation{
			ID: "op-ident", Kind: runtimecontract.StepKindFileWrite, TargetRefs: []string{"main.go"},
			Parameters: []runtimecontract.OperationParameter{{Name: "content", String: &fIdent.Content}},
		}
		cr.Current = []runtimecontract.RuntimeValidationInputReviewFile{fIdent}
		cr.Changes = []runtimecontract.RuntimeChangeReviewOperation{{
			Operation: opIdent, OperationHash: runtimecontract.StableRuntimeOperationHash(opIdent),
			ExecutionKey: "key-ident", Fence: 1, DispatchID: "disp-ident", OperationID: opIdent.ID,
			OwnerModuleID: runtimecontract.RuntimeModuleFile, ReceiptRef: "rcpt-ident", ReceiptHash: "rh-ident",
			TargetRef: "main.go", AfterHash: fIdent.ContentHash,
		}}
		assReq := buildAssessmentRequestForCacheTest(
			t, ws, run, "focus-shared", "cwi-shared", "ev-shared",
			[]string{runtimecontract.EvidenceKindStateChange}, "workorch://op/shared", cr,
		)
		assP, err := runtimeProviderRequest(assReq)
		if err != nil {
			t.Fatalf("%s assessment render: %v", ws, err)
		}
		if err := validateRuntimeCandidateContextIntegrity(assReq.DefinitionContext, assReq.CandidateContext, assReq.CandidateManifest, 0, nil, assP.ContextBudget, assP.PromptContext); err != nil {
			t.Fatalf("%s assessment integrity: %v", ws, err)
		}
		return workspaceResult{ws: ws, semReq: semReq, semProvider: semP, assReq: assReq, assProvider: assP}
	}

	results := make([]workspaceResult, 2)
	pairs := []struct {
		ws  common.WorkspaceID
		run common.RunID
	}{{"ws-alpha", "run-alpha"}, {"ws-beta", "run-beta"}}
	t.Run("render", func(t *testing.T) {
		for i, pair := range pairs {
			i, pair := i, pair
			t.Run(string(pair.ws), func(t *testing.T) {
				t.Parallel()
				results[i] = buildWS(t, pair.ws, pair.run)
			})
		}
	})
	resA, resB := results[0], results[1]

	if responsesPromptCacheKey(resA.semProvider) == responsesPromptCacheKey(resB.semProvider) {
		t.Fatalf("workspaces shared semantic prompt_cache_key: %q", responsesPromptCacheKey(resA.semProvider))
	}
	if responsesPromptCacheKey(resA.assProvider) == responsesPromptCacheKey(resB.assProvider) {
		t.Fatalf("workspaces shared assessment prompt_cache_key: %q", responsesPromptCacheKey(resA.assProvider))
	}

	// Swapping ws-alpha C3 into ws-beta fails integrity for both semantic and assessment paths.
	mixedSemShared := cloneProviderRequestForTest(resB.semProvider)
	mixedSemShared.PromptContext.Sections[3].Content = resA.semProvider.PromptContext.Sections[3].Content
	if err := validateRuntimeSemanticContextIntegrity(resB.semReq.SemanticContext, resB.semReq.SemanticManifest, 0, nil, nil, mixedSemShared.ContextBudget, mixedSemShared.PromptContext); err == nil {
		t.Fatal("cross-workspace semantic C3[3] mix was accepted")
	}
	mixedSemAuth := cloneProviderRequestForTest(resB.semProvider)
	mixedSemAuth.PromptContext.Sections[4].Content = resA.semProvider.PromptContext.Sections[4].Content
	if err := validateRuntimeSemanticContextIntegrity(resB.semReq.SemanticContext, resB.semReq.SemanticManifest, 0, nil, nil, mixedSemAuth.ContextBudget, mixedSemAuth.PromptContext); err == nil {
		t.Fatal("cross-workspace semantic C3[4] mix was accepted")
	}

	mixedAss := cloneProviderRequestForTest(resB.assProvider)
	mixedAss.PromptContext.Sections[3].Content = resA.assProvider.PromptContext.Sections[3].Content
	if err := validateRuntimeCandidateContextIntegrity(resB.assReq.DefinitionContext, resB.assReq.CandidateContext, resB.assReq.CandidateManifest, 0, nil, mixedAss.ContextBudget, mixedAss.PromptContext); err == nil {
		t.Fatal("cross-workspace assessment C3[3] mix was accepted")
	}
}

func TestNeedStateChangeSharedFilesMoveLargeInputsOutOfAuthorityAndKeepFreeze(t *testing.T) {
	t.Parallel()
	baseRevReq := runtimeInputReviewProviderFixture(t)
	largeBody := "package checks\n" + strings.Repeat("func TestLargeCriterionCase(t *testing.T) {}\n", 400)
	admissibility := baseRevReq.SemanticManifest.OwnerCatalogs[0].Clone()
	binding := admissibility.ValidationSurfaces[0].ProofRequirementBindings[0]
	method := admissibility.ValidationRecipes[0]
	binding.InputReview.Recipe = &method
	binding.InputReview.Files[0].Content = largeBody
	binding.InputReview.Files[0].ContentHash = runtimecontract.RuntimeValidationInputContentHash(largeBody)
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
	admissibility.ValidationSurfaces[0].ProofRequirementBindings[0] = binding

	genFile := makeTestReviewFile("generation_corpus.go", "package app\n"+strings.Repeat("// delivery source line\n", 120))
	admissibility.ValidationSurfaces[0].GenerationContext = &runtimecontract.RuntimeValidationGenerationContext{
		Version:          runtimecontract.RuntimeValidationGenerationContextVersion,
		ContractRef:      "owner/generation-corpus",
		ObservedRevision: admissibility.ObservedRevision,
		Outcome:          runtimecontract.RuntimeValidationGenerationContextComplete,
		Files:            []runtimecontract.RuntimeValidationInputReviewFile{genFile},
	}
	admissibility.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(admissibility)

	report := runtimecontract.RuntimeValidationInputReview{SubjectHash: binding.InputReview.Hash}
	for _, check := range binding.RequiredCheckRefs {
		report.Checks = append(report.Checks, runtimecontract.RuntimeValidationInputCheckReview{
			RequiredCheckRef: check,
			Conclusion:       runtimecontract.RuntimeValidationInputConflict,
			Reason:           "The input omits the original required assertion.",
			InputTargetRefs:  []string{binding.InputReview.Files[0].TargetRef},
			Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
				CriterionText:   baseRevReq.SemanticManifest.CoverageItems[0].TargetText,
				Finding:         runtimecontract.RuntimeValidationInputMissing,
				Reason:          "The input omits the original required assertion.",
				InputTargetRefs: []string{binding.InputReview.Files[0].TargetRef},
			}},
		})
	}
	rev := &runtimecontract.RuntimeValidationInputRevision{
		WorkspaceID:            baseRevReq.SemanticContext.WorkspaceID,
		RunID:                  baseRevReq.SemanticContext.RunID,
		DefinitionSeedHash:     baseRevReq.SemanticContext.DefinitionSeed.Hash,
		SourceManifestHash:     "original-manifest",
		SourceLogicalRequestID: "original-request",
		SourceDocumentHash:     "original-rejected-report",
		OwnerModuleID:          runtimecontract.RuntimeModuleFile,
		Recipe:                 &method,
		Binding:                binding,
		Report:                 report,
		InputTargetRefs:        []string{binding.InputReview.Files[0].TargetRef},
	}
	if err := rev.Validate(); err != nil {
		t.Fatal(err)
	}
	targetRef := rev.InputTargetRefs[0]
	cwiID := rev.Binding.CoverageWorkItemID

	fileInventory := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:   "file-nsc-shared",
		OwnerModuleID:    runtimecontract.RuntimeModuleFile,
		OperationKinds:   []string{runtimecontract.StepKindFileEdit},
		ObservedRevision: "file-rev-1",
		TargetRefs:       []string{targetRef},
		OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind:                  runtimecontract.StepKindFileEdit,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		}},
	}
	fileInventory.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileInventory)
	fileObs := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: fileInventory.PrerequisiteID,
		Kind:           runtimecontract.PrerequisiteKindOperationAdmissibility,
		OwnerModuleID:  fileInventory.OwnerModuleID,
		ContentHash:    fileInventory.SnapshotID,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain:        runtimecontract.RuntimeResourceWorkspaceTree,
			OwnerModuleID: fileInventory.OwnerModuleID,
			SubjectRef:    "workspace_deliverable",
			Revision:      fileInventory.ObservedRevision,
		}},
	}
	fileObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(fileObs)

	workContent := &runtimecontract.RuntimeImplementationWorkContent{
		ProtocolRef:      runtimecontract.RuntimeImplementationWorkContentV1,
		ManifestRevision: "tree-nsc-shared",
		Snapshots: []runtimecontract.TargetSnapshot{{
			TargetRef:    targetRef,
			Content:      largeBody,
			ContentHash:  runtimecontract.RuntimeValidationInputContentHash(largeBody),
			ContentState: runtimecontract.SnapshotContentStateComplete,
			Size:         int64(len(largeBody)),
		}},
	}
	intentBinding := &runtimecontract.RuntimeImplementationWorkIntentBinding{
		Source: runtimecontract.RuntimeImplementationWorkPurposeChoice{ScopeRequestID: "scope-nsc-shared"},
		Intent: &runtimecontract.RuntimeImplementationIntent{ContentHash: workContent.Hash()},
	}
	workingBinding := &runtimecontract.RuntimeImplementationWorkingBinding{
		IntentBinding: intentBinding,
		InputRevision: rev.Clone(),
		Proposals: []runtimecontract.RuntimeSemanticProofProposal{{
			CoverageWorkItemID: cwiID,
			OperationKind:      runtimecontract.StepKindFileEdit,
			Target: runtimecontract.RuntimeOperationTargetAuthorization{
				Policy:               runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
				OwnerScopeTargetRefs: []string{targetRef},
			},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
		}},
		OwnerCatalog:       fileInventory,
		CatalogObservation: fileObs,
	}
	workingBinding.Hash = runtimecontract.StableRuntimeImplementationWorkingBindingHash(*workingBinding)

	definition := baseRevReq.SemanticContext.Definition
	definition.CapabilityContract = []string{runtimecontract.StepKindFileEdit}
	execution := runtimecontract.RuntimeExecutionContract{StateChangePolicy: runtimecontract.RuntimeStateChangeMustProduce}
	prefix := runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(definition, execution)

	facts := runtimecontract.RuntimeFacts{
		WorkspaceID:        rev.WorkspaceID,
		RunID:              rev.RunID,
		DefinitionRevision: definition.Revision,
		EvidenceRevision:   runtimecontract.InitialRuntimeEvidenceRevision,
		Focus: runtimecontract.CoverageFocus{
			ID:                  "focus-nsc-shared",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{cwiID},
			TargetRefs:          []string{targetRef},
			TargetRole:          "deliverable",
		},
		Coverage:     []runtimecontract.RuntimeCoverageItemFact{{ID: cwiID, State: runtimecontract.RuntimeCoverageItemStateOpen}},
		Capabilities: runtimecontract.RuntimeCapabilities{StateChangeKinds: []string{runtimecontract.StepKindFileEdit}},
		Resources: runtimecontract.RuntimeResourceFacts{
			OperationAdmissibilities: []runtimecontract.RuntimeOperationAdmissibility{admissibility, fileInventory},
			PrerequisiteObservations: []runtimecontract.RuntimePrerequisiteObservation{fileObs},
			ProviderCeiling: &runtimecontract.ProviderCeiling{
				Selection:                runtimecontract.ProviderInferenceSelection{Target: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "gpt-4o"}},
				ContextWindowTokens:      128000,
				ProviderMaxOutputTokens:  16384,
				EffectiveMaxOutputTokens: 4096,
				MaxInputTokens:           92928,
				MaxBytes:                 256 * 1024,
				CapabilityRevision:       "cap-nsc",
				ConfigurationRevision:    "cfg-nsc",
			},
		},
		Prerequisites: runtimecontract.PrerequisiteState{
			Satisfied: []runtimecontract.RuntimePrerequisite{{
				ID:            fileObs.PrerequisiteID,
				Kind:          fileObs.Kind,
				OwnerModuleID: fileObs.OwnerModuleID,
				Scope:         runtimecontract.RuntimePrerequisiteScopeGlobal,
			}},
		},
		Activation: runtimecontract.RuntimeActivationContext{
			ProviderSelection: runtimecontract.ProviderInferenceSelection{Target: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "gpt-4o"}},
			ExecutionContract: execution,
		},
	}
	sealRuntimeProviderTestPolicies(&facts)
	decision, err := runtimecontract.SealRuntimeDecision(facts, runtimecontract.RuntimeDecision{
		State: runtimecontract.ConvergenceStateNeedStateChange,
		Focus: facts.Focus,
		RequiredOutput: runtimecontract.RequiredOutputContract{
			AcceptedKinds:                 []string{runtimecontract.StepKindFileEdit},
			AcceptedOperationVariants:     []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileEdit}},
			AcceptedEffectScopes:          []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
			RequiredEffectScopes:          []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
			RequiredEvidenceKinds:         []string{runtimecontract.EvidenceKindStateChange},
			TargetRefs:                    []string{targetRef},
			ImplementationWorkBindingHash: workingBinding.Hash,
			RequiredOperationSequence: []runtimecontract.RuntimeRequiredOperationVariant{{
				RequirementID: "revise-input",
				Kind:          runtimecontract.StepKindFileEdit,
				TargetRef:     targetRef,
			}},
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	candCtx := runtimecontract.RuntimeCandidateContextForDecision(facts, decision, nil)
	candCtx.ImplementationWorkContent = workContent
	ownerFacts := runtimecontract.RuntimeCandidateManifestOwnerFactsFromResources(candCtx.Resources)
	ownerFacts.ImplementationWorkingBinding = workingBinding
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(decision, ownerFacts)
	if err != nil {
		t.Fatal(err)
	}

	wire, err := runtimecontract.BuildRuntimeCandidateWireContract(manifest)
	if err != nil {
		t.Fatal(err)
	}
	expected := runtimecontract.RuntimeExpectedDocumentContract{
		SchemaVersion:             runtimecontract.RuntimeExpectedDocumentSchemaCurrent,
		DocumentKind:              runtimecontract.RuntimeProviderDocumentOperations,
		OperationsContextEncoding: runtimecontract.RuntimeOperationsContextEncoding,
		ManifestHash:              manifest.Hash,
		WireContractHash:          wire.Hash,
		LogicalRequestID:          "nsc-shared-attempt-0",
		StablePrefixHash:          prefix,
		MaxOutputTokens:           candCtx.Resources.ProviderCeiling.EffectiveMaxOutputTokens,
		MaxRecoveryAttempts:       1,
	}
	expected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expected)

	req := llmmodels.RuntimeCandidateRequest{
		DocumentKind:      runtimecontract.RuntimeProviderDocumentOperations,
		RequestIdentity:   runtimecontract.RuntimeCandidateRequestIdentity{LogicalRequestID: expected.LogicalRequestID},
		Decision:          decision,
		Transaction:       decision.AuthorityTransaction(),
		StablePrefixHash:  prefix,
		ExpectedDocument:  &expected,
		CandidateManifest: manifest,
		DefinitionContext: definition,
		CandidateContext:  candCtx,
	}
	p, err := runtimeProviderRequest(req)
	if err != nil {
		t.Fatalf("render need_state_change request: %v", err)
	}

	var shared runtimeCandidateSharedContextProjection
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &shared); err != nil {
		t.Fatal(err)
	}
	if shared.SharedFileReferenceRule != runtimeCandidateSharedFileReferenceRule || len(shared.SharedFiles) != 1 || shared.SharedFiles[0].TargetRef != genFile.TargetRef {
		t.Fatalf("C3.runtime-shared-context must contain only stable corpus sharedFiles: rule=%q files=%+v", shared.SharedFileReferenceRule, shared.SharedFiles)
	}

	var auth struct {
		Context        runtimeCandidateVolatileContextProjection `json:"context"`
		OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
	}
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &auth); err != nil {
		t.Fatal(err)
	}
	if len(auth.Context.ValidationGenerationContexts) != 1 || len(auth.Context.ValidationGenerationContexts[0].FileRefs) != 1 ||
		auth.Context.ValidationGenerationContexts[0].Context.Files[0].Content != "" {
		t.Fatalf("generation corpus content in C3.runtime-authority.context not deduplicated into sharedFiles: %+v", auth.Context.ValidationGenerationContexts)
	}
	projRev := auth.OutputContract.OperationContracts[0].InputRevision
	if projRev == nil || len(projRev.FileRefs) != 0 || projRev.Binding.InputReview.Files[0].Content != largeBody {
		t.Fatalf("volatile target inputRevision body must stay inline in C3.runtime-authority: %+v", projRev)
	}

	// Editing the active target file in GenerationContext.Files must keep C3.runtime-shared-context byte-identical.
	renderWithVolatileCorpus := func(body string) llmmodels.ProviderRequest {
		editedCtx := candCtx.Normalized()
		cats := runtimecontract.NormalizeRuntimeOperationAdmissibilities(editedCtx.Resources.OperationAdmissibilities)
		for ci := range cats {
			for si := range cats[ci].ValidationSurfaces {
				if cats[ci].ValidationSurfaces[si].GenerationContext != nil {
					cats[ci].ValidationSurfaces[si].GenerationContext.Files = []runtimecontract.RuntimeValidationInputReviewFile{
						genFile,
						makeTestReviewFile(targetRef, body),
					}
					break
				}
			}
		}
		editedCtx.Resources.OperationAdmissibilities = cats
		editedReq := req
		editedReq.CandidateContext = editedCtx
		rendered, renderErr := runtimeProviderRequest(editedReq)
		if renderErr != nil {
			t.Fatalf("render edited need_state_change request: %v", renderErr)
		}
		return rendered
	}
	editedP1 := renderWithVolatileCorpus("package validation\n// edit v1\n")
	editedP2 := renderWithVolatileCorpus("package validation\n// edit v2\n")
	if editedP1.PromptContext.Sections[3].Content != p.PromptContext.Sections[3].Content ||
		editedP2.PromptContext.Sections[3].Content != p.PromptContext.Sections[3].Content {
		t.Fatalf("editing active target file mutated C3.runtime-shared-context")
	}

	var tail runtimeCandidateExecutionTailProjection
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &tail); err != nil {
		t.Fatal(err)
	}
	if len(tail.WorkFileRefs) != 0 || tail.ImplementationWorkContent.Snapshots[0].Content != largeBody {
		t.Fatalf("volatile edit target in C4 must not enter C3.sharedFiles: %+v", tail.WorkFileRefs)
	}

	mShared := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[3], p.PromptContext)
	mAuth := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[4], p.PromptContext)
	mTail := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[5], p.PromptContext)
	if mShared.LocalReferences != 0 || mAuth.LocalReferences != 1 || mTail.LocalReferences != 0 ||
		mAuth.ExpandedBytes <= mAuth.BodyBytes {
		t.Fatalf("unexpected section metrics: shared=%+v auth=%+v tail=%+v", mShared, mAuth, mTail)
	}

	if err := validateRuntimeCandidateContextIntegrity(req.DefinitionContext, req.CandidateContext, req.CandidateManifest, 0, nil, p.ContextBudget, p.PromptContext); err != nil {
		t.Fatalf("context integrity failed: %v", err)
	}

	rawFrozen, refFrozen, err := freezeRuntimeProviderInput(req, p)
	if err != nil {
		t.Fatalf("freeze attempt 0: %v", err)
	}
	constraint := runtimecontract.RuntimeInputStructureConstraint("newText")
	objectives := []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionConformOwnerConstraint}
	witness := runtimecontract.RuntimeCandidateCorrectionWitness{
		Dimension:        runtimecontract.RuntimeCandidateCorrectionWitnessOwnerConstraint,
		OperationKind:    runtimecontract.StepKindFileEdit,
		Path:             "$.operations[0].parameters[name=newText]",
		ConstraintRef:    constraint.Ref,
		RejectedValue:    string(runtimecontract.RuntimeOperationCandidateActualShapeInputCapacityExceeded),
		AlternativeValue: string(constraint.RequiredShape),
	}
	corrObs := &runtimecontract.RuntimeCandidateCorrectionObservation{
		Class: runtimecontract.RuntimeCandidateFailureClassContract, Code: "candidate_owner_constraint_nonconformant",
		Signature: "capacity-exceeded", TargetRefs: []string{targetRef},
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			OperationID: "edit-1", Path: witness.Path, Actual: witness.RejectedValue,
			ConstraintRef: witness.ConstraintRef, RequiredShape: witness.AlternativeValue,
			ManifestHash: manifest.Hash, Objectives: objectives,
		},
		SealedCorrectionHash: runtimecontract.StableRuntimeCandidateSealedCorrectionHash(manifest.Hash, objectives, &witness),
	}
	corrInput := &llmmodels.RuntimeCandidateCorrectionInput{ManifestHash: manifest.Hash, Objectives: objectives, Witness: witness}

	corrReq := req
	corrReq.BaseFrozenInput = rawFrozen
	corrReq.BaseFrozenInputRef = refFrozen
	corrReq.CandidateAttempt = 1
	corrReq.CandidateCorrectionObservation = corrObs
	corrReq.CandidateCorrection = corrInput
	corrExpected := expected.Clone()
	corrExpected.CorrectionAttempt = 1
	corrExpected.LogicalRequestID = "nsc-shared-attempt-1"
	corrExpected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(corrExpected)
	corrReq.ExpectedDocument = &corrExpected
	corrReq.RequestIdentity.LogicalRequestID = corrExpected.LogicalRequestID

	pCorr, err := runtimeProviderRequest(corrReq)
	if err != nil {
		t.Fatalf("render attempt=1 correction: %v", err)
	}
	rawCorr, refCorr, err := freezeRuntimeProviderInput(corrReq, pCorr)
	if err != nil {
		t.Fatalf("freeze attempt=1 correction: %v", err)
	}
	corrReq.FrozenInput, corrReq.FrozenInputRef = rawCorr, refCorr
	restoredCorr, err := runtimeProviderRequestForSubmission(corrReq)
	if err != nil {
		t.Fatalf("restore attempt=1 submission: %v", err)
	}
	var baseFrozen runtimeFrozenProviderInput
	if err := json.Unmarshal(rawFrozen, &baseFrozen); err != nil {
		t.Fatal(err)
	}
	if restoredCorr.FrozenCacheKey != baseFrozen.CacheKey {
		t.Fatalf("correction cache key drifted: %q != %q", restoredCorr.FrozenCacheKey, baseFrozen.CacheKey)
	}
	var baseMsgs, corrMsgs []responsesInputMessage
	_ = json.Unmarshal(baseFrozen.Messages, &baseMsgs)
	_ = json.Unmarshal(restoredCorr.FrozenSectionMessages, &corrMsgs)
	if !reflect.DeepEqual(baseMsgs[:5], corrMsgs[:5]) {
		t.Fatal("attempt=1 correction modified frozen C0..C3 messages")
	}
	if err := validateRuntimeCandidateExecutionTail(corrReq.CandidateContext, corrReq.CandidateManifest, restoredCorr.PromptContext); err != nil {
		t.Fatalf("attempt=1 correction tail integrity failed: %v", err)
	}

	// Assessment without files must omit sharedFiles and sharedFileReferenceRule completely.
	cr := makeTestChangeReviewContext("ws-nsc-assess", "run-nsc-assess")
	assessReq := buildAssessmentRequestForCacheTest(t, "ws-nsc-assess", "run-nsc-assess", "focus-a", "cwi-a", "ev-a", []string{runtimecontract.EvidenceKindStateChange}, "workorch://op/a", cr)
	assessPrompt, err := runtimeProviderRequest(assessReq)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(assessPrompt.PromptContext.Sections[3].Content, `"sharedFiles"`) || strings.Contains(assessPrompt.PromptContext.Sections[3].Content, `"sharedFileReferenceRule"`) {
		t.Fatalf("need_assessment C3.runtime-shared-context unexpectedly included sharedFiles metadata: %s", assessPrompt.PromptContext.Sections[3].Content)
	}
}

func TestVolatileEditTargetSetExcludesSequenceExactTargetsAndInputRevisionTargetsFromSharedFiles(t *testing.T) {
	stableCorpus := makeTestReviewFile("pkg/stable_helper.go", strings.Repeat("package pkg\nfunc StableHelper() {}\n", 20))
	activeTarget := "pkg/active_edit.go"
	bodyV1 := strings.Repeat("package pkg\nfunc ActiveV1() {}\n", 20)
	bodyV2 := strings.Repeat("package pkg\nfunc ActiveV2() {}\n", 20)

	cases := []struct {
		name  string
		setup func(*runtimecontract.RuntimeCandidateContext, *runtimecontract.RuntimeCandidateContractManifest)
	}{
		{
			name: "RequiredOperationSequence.TargetRef",
			setup: func(_ *runtimecontract.RuntimeCandidateContext, m *runtimecontract.RuntimeCandidateContractManifest) {
				m.RequiredOperationSequence = []runtimecontract.RuntimeRequiredOperationVariant{{
					RequirementID: "req-1", Kind: runtimecontract.StepKindFileEdit, TargetRef: activeTarget,
				}}
			},
		},
		{
			name: "Operation.Target.ExactTargetRefs",
			setup: func(_ *runtimecontract.RuntimeCandidateContext, m *runtimecontract.RuntimeCandidateContractManifest) {
				m.Operations = []runtimecontract.RuntimeCandidateOperationManifest{{
					Kind:   runtimecontract.StepKindFileEdit,
					Target: runtimecontract.RuntimeOperationTargetAuthorization{ExactTargetRefs: []string{activeTarget}},
				}}
			},
		},
		{
			name: "Operation.InputRevision.InputTargetRefs",
			setup: func(_ *runtimecontract.RuntimeCandidateContext, m *runtimecontract.RuntimeCandidateContractManifest) {
				m.Operations = []runtimecontract.RuntimeCandidateOperationManifest{{
					Kind: runtimecontract.StepKindFileEdit,
					InputRevision: &runtimecontract.RuntimeValidationInputRevision{
						InputTargetRefs: []string{activeTarget},
					},
				}}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			renderShared := func(activeBody string) string {
				f := makeTestReviewFile(activeTarget, activeBody)
				c := runtimecontract.RuntimeCandidateContext{
					RequiredState: runtimecontract.ConvergenceStateNeedStateChange,
				}
				var m runtimecontract.RuntimeCandidateContractManifest
				tc.setup(&c, &m)

				targets := runtimeCandidateVolatileEditTargetSet(c, m)
				if _, ok := targets[activeTarget]; !ok {
					t.Fatalf("expected %s to populate volatile edit target %q, got %v", tc.name, activeTarget, targets)
				}
				shared := runtimeCandidateSharedContextProjection{}
				volatile := runtimeCandidateVolatileContextProjection{
					ValidationGenerationContexts: []runtimeValidationGenerationContextProjection{{
						OwnerModuleID:      runtimecontract.RuntimeModuleShell,
						ValidationRecipeID: "recipe-1",
						Context: &runtimecontract.RuntimeValidationGenerationContext{
							Files: []runtimecontract.RuntimeValidationInputReviewFile{stableCorpus, f},
						},
					}},
				}
				compactRuntimeCandidateSharedFiles(&shared, &volatile, nil, targets)
				if len(shared.SharedFiles) != 1 || shared.SharedFiles[0].TargetRef != stableCorpus.TargetRef {
					t.Fatalf("expected only stable corpus in C3.sharedFiles, got %+v", shared.SharedFiles)
				}
				raw, err := json.Marshal(shared)
				if err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			first := renderShared(bodyV1)
			second := renderShared(bodyV2)
			if first != second {
				t.Fatalf("mutating %s target altered C3.runtime-shared-context: %s vs %s", tc.name, first, second)
			}
		})
	}
}

func TestNeedStateChangeHoistsReadOnlyWorkSnapshotsAndKeepsSharedContextStable(t *testing.T) {
	t.Parallel()
	r1, p1, _ := candidateBodyReferenceFixture(t, false)
	// Add a second read-only snapshot in Resources.TargetSnapshots within OwnerScopeTargetRefs
	// (matching real need_state_change requests where OwnerScopeTargetRefs is workspace-wide
	// while RequiredOperationSequence / InputRevision identify active edit targets).
	extraReadOnly := strings.Repeat("package readonly\nfunc ExtraReadOnly() {}\n", 150)
	extraHash := runtimecontract.RuntimeValidationInputContentHash(extraReadOnly)
	r1.CandidateManifest.Operations[0].Target = runtimecontract.RuntimeOperationTargetAuthorization{
		Policy:               runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
		OwnerScopeTargetRefs: []string{"pkg/readonly_extra.go"},
	}
	r1.CandidateContext.Resources.TargetSnapshots = append(r1.CandidateContext.Resources.TargetSnapshots, runtimecontract.TargetSnapshot{
		TargetRef:    "pkg/readonly_extra.go",
		Content:      extraReadOnly,
		ContentHash:  extraHash,
		ContentState: runtimecontract.SnapshotContentStateComplete,
		Size:         int64(len(extraReadOnly)),
	})

	renderWithActiveBody := func(activeBody string) (runtimecandidateSections struct {
		shared   string
		sharedFn []runtimeSemanticSharedFile
		auth     runtimeCandidateVolatileContextProjection
		tail     runtimeCandidateExecutionTailProjection
		req      runtimecontract.RuntimeCandidateContext
		man      runtimecontract.RuntimeCandidateContractManifest
		prompt   *llmmodels.PromptContext
		budget   *llmmodels.ProviderContextBudget
	}) {
		c := r1.CandidateContext.Normalized()
		m := r1.CandidateManifest.Normalized()
		// Mutate the active edit target ("work-only") across rounds.
		for i := range c.ImplementationWorkContent.Snapshots {
			if c.ImplementationWorkContent.Snapshots[i].TargetRef == "work-only" {
				c.ImplementationWorkContent.Snapshots[i].Content = activeBody
				c.ImplementationWorkContent.Snapshots[i].ContentHash = runtimecontract.RuntimeValidationInputContentHash(activeBody)
				c.ImplementationWorkContent.Snapshots[i].Size = int64(len(activeBody))
			}
		}
		c = c.Normalized()
		m.ImplementationWorkingBinding.IntentBinding.Intent.ContentHash = c.ImplementationWorkContent.Hash()

		authorityContext := runtimeCandidateAuthorityContextProjection(c, m)
		shared, volatile := splitRuntimeCandidateAuthorityContext(authorityContext)
		output := runtimeCandidateOutputContractProjection{
			OperationContracts: []runtimeCandidateOperationContractProjection{{
				Kind:          m.Operations[0].Kind,
				InputRevision: inputRevisionForProvider(m.Operations[0].InputRevision),
			}},
		}
		tail := buildRuntimeCandidateExecutionTailProjection(c, 0, nil, m, nil)
		compactRuntimeCandidateSharedFiles(&shared, &volatile, &output, runtimeCandidateVolatileEditTargetSet(c, m), &tail)
		sharedSources := runtimeCandidateSharedFileBodySources(shared.SharedFiles)
		compactRuntimeCandidateVolatileTargetSnapshots(&volatile, sharedSources)
		compactRuntimeCandidateFiles(&tail, sharedSources)

		sharedBytes, err := json.Marshal(shared)
		if err != nil {
			t.Fatal(err)
		}
		authBytes, err := json.Marshal(struct {
			Context        runtimeCandidateVolatileContextProjection `json:"context"`
			OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
			Decision       struct{ FocusRef string }                 `json:"decision"`
		}{volatile, output, struct{ FocusRef string }{"context.focus"}})
		if err != nil {
			t.Fatal(err)
		}
		tailBytes, err := json.Marshal(tail)
		if err != nil {
			t.Fatal(err)
		}
		prompt := &llmmodels.PromptContext{Sections: []llmmodels.PromptSection{
			{ID: "C0.runtime-candidate-contract", Content: p1.PromptContext.Sections[0].Content},
			{ID: "C1.goal-dod", Content: p1.PromptContext.Sections[1].Content},
			{ID: "C2.capability-contract", Content: p1.PromptContext.Sections[2].Content},
			{ID: "C3.runtime-shared-context", Content: string(sharedBytes)},
			{ID: "C3.runtime-authority", Content: string(authBytes)},
			{ID: "C4.execution-tail", Content: string(tailBytes)},
		}}
		runtimecandidateSections.shared = string(sharedBytes)
		runtimecandidateSections.sharedFn = shared.SharedFiles
		runtimecandidateSections.auth = volatile
		runtimecandidateSections.tail = tail
		runtimecandidateSections.req = c
		runtimecandidateSections.man = m
		runtimecandidateSections.prompt = prompt
		runtimecandidateSections.budget = &llmmodels.ProviderContextBudget{MaxBytes: 1 << 20}
		return
	}

	s1 := renderWithActiveBody(strings.Repeat("package work\nfunc Round1() {}\n", 100))
	s2 := renderWithActiveBody(strings.Repeat("package work\nfunc Round2() {}\n", 100))

	if s1.shared != s2.shared {
		t.Fatalf("C3.runtime-shared-context changed when active edit target mutated:\n%s\nvs\n%s", s1.shared, s2.shared)
	}
	foundReadOnly := false
	for _, f := range s1.sharedFn {
		if f.TargetRef == "pkg/readonly_extra.go" {
			foundReadOnly = true
		}
		if f.TargetRef == "work-only" || f.TargetRef == "reviewed" {
			t.Fatalf("active volatile target %q leaked into C3.sharedFiles", f.TargetRef)
		}
	}
	if !foundReadOnly {
		t.Fatalf("expected non-volatile read-only snapshot pkg/readonly_extra.go to hoist into C3.sharedFiles, got %+v", s1.sharedFn)
	}
	if len(s1.auth.Resources.TargetSnapshotRefs) != 1 || s1.auth.Resources.TargetSnapshots[0].Content != "" {
		t.Fatalf("expected TargetSnapshots[0] compacted via targetSnapshotRefs, got %+v", s1.auth.Resources)
	}
	// Integrity check verifies lossless expansion + unused-sharedFiles check across C3 + C4.
	if err := validateRuntimeCandidateContextIntegrity(r1.DefinitionContext, s1.req, s1.man, 0, nil, s1.budget, s1.prompt); err != nil {
		t.Fatalf("validateRuntimeCandidateContextIntegrity failed: %v", err)
	}
	// Injecting an unused sharedFile must still fail integrity even with external tracking.
	var tamperedShared runtimeCandidateSharedContextProjection
	_ = json.Unmarshal([]byte(s1.prompt.Sections[3].Content), &tamperedShared)
	tamperedShared.SharedFiles = append(tamperedShared.SharedFiles, runtimeSemanticSharedFile{
		TargetRef: "zzz/unused.go", Content: "package zzz\n", ContentHash: runtimecontract.RuntimeValidationInputContentHash("package zzz\n"),
	})
	tamperedBytes, _ := json.Marshal(tamperedShared)
	s1.prompt.Sections[3].Content = string(tamperedBytes)
	if err := validateRuntimeCandidateContextIntegrity(r1.DefinitionContext, s1.req, s1.man, 0, nil, s1.budget, s1.prompt); err == nil {
		t.Fatal("expected unused sharedFile to fail validateRuntimeCandidateContextIntegrity")
	}
}
