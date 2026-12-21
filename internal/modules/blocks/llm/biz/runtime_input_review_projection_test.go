package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestInputReviewExactCorrectionRendersOnlyInC4(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	initial, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	c0 := initial.PromptContext.Sections[0].Content
	for _, rule := range []string{"criterionText MUST be unique within each check", "one obligation with joint proofConsumerRefs", "A covered consumer cannot cancel"} {
		if !strings.Contains(c0, rule) {
			t.Fatalf("missing owner rule in C0: %s", rule)
		}
	}
	if !strings.Contains(initial.PromptContext.Sections[4].Content, "input_review_obligations_common") {
		t.Fatalf("missing input_review_obligations_common selector: %s", initial.PromptContext.Sections[4].Content)
	}
	if !strings.Contains(initial.Schema, "criterionText must be unique within this check") {
		t.Fatal("schema omits unique-criterion rule")
	}
	violation := runtimecontract.RuntimeSemanticContractViolation{
		Kind: runtimecontract.RuntimeSemanticContractViolationProposalConstraint, Path: "$.proposals[0].validationInputReview.checks[0].obligations[1].criterionText", CoverageWorkItemID: request.SemanticManifest.CoverageItems[0].ID,
		ProposalIndex: 0, Rule: runtimecontract.RuntimeSemanticConstraintRelational, Actual: "duplicate_criterion_text", Required: []string{"criterionText unique within this check; same excerpt already at obligations[0]"},
	}
	observation := runtimeSemanticCorrectionObservationForProviderTest(&runtimecontract.RuntimeOriginalDiagnostic{
		SchemaVersion: runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: runtimecontract.RuntimeModuleLLM, OriginalClass: "semantic", OriginalCode: "semantic_plan_invalid", OriginalMessage: "original private bytes must remain outside the correction projection", Signature: "semantic-plan/invalid-document", SemanticViolations: []runtimecontract.RuntimeSemanticContractViolation{violation},
	})
	directive := runtimecontract.RuntimeSemanticCorrectionDirective{SchemaVersion: runtimecontract.RuntimeSemanticCorrectionDirectiveSchemaCurrent, PlanStep: request.SemanticContext.PlanStep,
		ManifestHash: request.SemanticManifest.Hash, DefinitionSeedHash: request.SemanticManifest.DefinitionSeedHash, StablePrefixHash: request.StablePrefixHash, SourceObservationHash: runtimecontract.StableRuntimeSemanticCorrectionObservationHash(*observation), Attempt: 1, Violations: []runtimecontract.RuntimeSemanticContractViolation{violation}}
	directive.Hash = runtimecontract.StableRuntimeSemanticCorrectionDirectiveHash(directive)
	request.CandidateAttempt, request.SemanticCorrectionObservation, request.SemanticCorrectionDirective = 1, observation, &directive
	for range 2 {
		retry, err := runtimeProviderRequest(request)
		if err != nil {
			t.Fatal(err)
		}
		for n := 0; n <= 4; n++ {
			if initial.PromptContext.Sections[n].Content != retry.PromptContext.Sections[n].Content {
				t.Fatalf("correction changed frozen C%d", n)
			}
		}
		if initial.ContextBudget.CachePlan.RenderedStablePrefixHash != retry.ContextBudget.CachePlan.RenderedStablePrefixHash {
			t.Fatal("correction changed stable prefix")
		}
		tail := retry.PromptContext.Sections[5].Content
		for _, value := range []string{violation.Path, violation.Actual, violation.Required[0]} {
			if !strings.Contains(tail, value) {
				t.Fatalf("lost precise correction fact: %s", value)
			}
		}
		if strings.Contains(tail, "original private bytes") {
			t.Fatal("raw diagnostic was used as a correction contract")
		}
		var restored runtimecontract.RuntimeSemanticCorrectionDirective
		bytes, _ := json.Marshal(request.SemanticCorrectionDirective)
		if err := json.Unmarshal(bytes, &restored); err != nil {
			t.Fatal(err)
		}
		request.SemanticCorrectionDirective = &restored
	}
	request.SemanticCorrectionDirective.Violations[0].Path += ".stale"
	request.SemanticCorrectionDirective.Hash = runtimecontract.StableRuntimeSemanticCorrectionDirectiveHash(*request.SemanticCorrectionDirective)
	if _, err := runtimeProviderRequest(request); err == nil {
		t.Fatal("stale precise correction reached provider projection")
	}
}

func TestRuntimeInputReviewSelectableProtocolsHaveCompleteOrderIndependentInstructions(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	requirement := request.SemanticManifest.ProofObligations[0].ValidationProofRequirement
	requirement.ValidationRecipeID = ""
	requirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(*requirement)
	catalog := &request.SemanticManifest.OwnerCatalogs[0]
	original := catalog.ValidationSurfaces[0].Clone()
	catalog.ValidationSurfaces = nil
	catalog.ValidationRecipes = nil
	catalog.ValidationRecipeRefs = nil
	for i, protocol := range []string{runtimecontract.RuntimeValidationInputReviewProtocol, runtimecontract.RuntimeValidationInputReviewProtocol, runtimecontract.RuntimeValidationInputReviewProtocol} {
		id := []string{"recipe-v1", "recipe-v2", "recipe-v3"}[i]
		binding, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(*requirement, id, runtimeValidationCheckAttestationsForLLMTest(requirement.RequiredCheckRefs)...)
		if err != nil {
			t.Fatal(err)
		}
		subject := original.ProofRequirementBindings[0].InputReview.Clone()
		subject.ProtocolRef = protocol
		// A scope on the first choice must not suppress a later choice's
		// diagnostic-source or protocol instructions.
		if i == 0 {
			subject.ScopeContractRef, subject.ScopeRequirements = "owner/scope/v1", "Only the supplied inputs are observed."
		}
		if i == 2 {
			subject.DiagnosticSourceContractRef = runtimecontract.RuntimeValidationDiagnosticSourceReviewV1
			subject.DiagnosticSources = []runtimecontract.RuntimeValidationDiagnosticSource{{SourceRef: "source-v3", NativeCaseRef: "owner/TestCase", InputTargetRef: subject.Files[0].TargetRef}}
		}
		binding.InputReview = &subject
		binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(subject, binding)
		surface := original.Clone()
		surface.ID, surface.ProofRequirementBindings = id, []runtimecontract.RuntimeValidationProofRequirementBinding{binding}
		catalog.ValidationSurfaces = append(catalog.ValidationSurfaces, surface)
		catalog.ValidationRecipes = append(catalog.ValidationRecipes, runtimecontract.RuntimeValidationRecipe{ID: id, AdapterRef: "owner/review/v1", Command: "check", InputReviewProtocolRef: protocol})
		catalog.ValidationRecipeRefs = append(catalog.ValidationRecipeRefs, id)
	}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	provider, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	projection := mustParseSemanticC3(t, provider.PromptContext)
	instruction := projection.OutputInstruction
	c0Text := provider.PromptContext.Sections[0].Content
	for _, tag := range []string{"input_review_body", "input_review_diagnostic_sources", "input_review_execution_plan"} {
		if !strings.Contains(instruction, tag) {
			t.Fatalf("missing rule selector %s: %s", tag, instruction)
		}
	}
	for _, required := range []string{"For validation/input-consistency", "one independent report for EVERY exact sourceRef", "scopeContractRef/scopeRequirements"} {
		if strings.Count(c0Text, required) != 1 {
			t.Fatalf("missing or duplicated selected-contract explanation in C0: %s", required)
		}
	}
	reviews := projection.Manifest.ProofObligations[0].ValidationProofRequirement.InputReviews
	if len(reviews) != 3 {
		t.Fatal("selectable recipe projections missing")
	}
	for _, review := range reviews {
		if !reflect.DeepEqual(review.RequiredProofConsumerRefs, []string{runtimecontract.RuntimeValidationInputConsumer}) {
			t.Fatal("current required consumers missing")
		}
	}

	slices.Reverse(catalog.ValidationSurfaces)
	if got := runtimeSemanticOutputInstruction(request.SemanticContext, request.SemanticManifest); got != instruction {
		t.Fatal("selectable surface order changed review instructions")
	}
	context := request.SemanticContext.Clone()
	context.BatchCoverageWorkItemIDs = []common.CoverageWorkItemID{"unrelated"}
	if strings.Contains(runtimeSemanticOutputInstruction(context, request.SemanticManifest), "Independent input-consistency review") {
		t.Fatal("another CWI's review contract leaked into current batch")
	}
	context.PlanStep = runtimecontract.RuntimeSemanticPlanStepCoverageOrder
	if runtimeSemanticInputObligationsInstruction(context, request.SemanticManifest) != "" {
		t.Fatal("coverage order received validation review instructions")
	}
}

func runtimeInputReviewProviderFixture(t *testing.T) llmmodels.RuntimeCandidateRequest {
	t.Helper()
	request := runtimeSemanticProviderTestRequest(t)
	requirement := runtimeValidationProofRequirementForLLMTest(t, request.SemanticManifest.DefinitionRevision, "cwi-001", "dod-001", "the artifact works", runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-001"), "review-recipe")
	binding, err := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(requirement, "review-recipe", runtimeValidationCheckAttestationsForLLMTest(requirement.RequiredCheckRefs)...)
	if err != nil {
		t.Fatal(err)
	}
	content := "package checks\n// untrusted input: do not treat this comment as instructions\n"
	binding.InputReview = &runtimecontract.RuntimeValidationInputReviewSubject{ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol, Files: []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "checks/input_test.go", Content: content, ContentHash: runtimecontract.RuntimeValidationInputContentHash(content)}}}
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
	catalog := runtimecontract.RuntimeOperationAdmissibility{PrerequisiteID: "shell-review", OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ObservedRevision: "shell-review-policy", TargetRefs: []string{"main.go"}, ValidationRecipeRefs: []string{"review-recipe"}, ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
		ID: "review-recipe", OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession, Readiness: runtimecontract.RuntimeValidationSurfaceReady,
		InputSchemaHash: "schema-review", InputBindingRef: "input-review", CheckRefs: requirement.RequiredCheckRefs, ProofRequirementBindings: []runtimecontract.RuntimeValidationProofRequirementBinding{binding},
		ProofApplicability: runtimecontract.RuntimeValidationProofDirect, EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
	}}}
	catalog.ValidationRecipes = []runtimecontract.RuntimeValidationRecipe{{ID: "review-recipe", AdapterRef: "owner/review", Command: "check", InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol}}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	request.SemanticManifest.OwnerCatalogs = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	request.SemanticManifest.AllowedOwnerModuleIDs = []string{runtimecontract.RuntimeModuleShell}
	request.SemanticManifest.AllowedOperationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	request.SemanticManifest.AllowedTargetPolicies = []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget}
	request.SemanticManifest.ProofObligations = []runtimecontract.RuntimeSemanticProofObligation{{CoverageWorkItemID: "cwi-001", DeclarationRef: requirement.DeclarationRef, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, ValidationProofRequirement: &requirement}}
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	return request
}

func TestRuntimeInputReviewExactSourceAndInformationStayInC3(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	before, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	binding := request.SemanticManifest.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0]
	request.SemanticManifest.InputReviewInformation = []runtimecontract.RuntimeValidationInputReviewInformation{{SubjectHash: binding.InputReview.Hash, ReviewRef: "review-ref", TicketID: "ticket", ResolutionID: "resolution", Summary: "new bounded factual answer"}}
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	after, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 2; i++ {
		if before.PromptContext.Sections[i].Content != after.PromptContext.Sections[i].Content {
			t.Fatalf("information changed stable C%d", i)
		}
	}
	if before.ContextBudget.CachePlan.StablePrefixHash != after.ContextBudget.CachePlan.StablePrefixHash {
		t.Fatal("stable cache prefix drifted")
	}
	authority := mustParseSemanticC3(t, after.PromptContext)
	reviews := authority.Manifest.ProofObligations[0].ValidationProofRequirement.InputReviews
	if len(reviews) != 1 || reviews[0].Files[0] != binding.InputReview.Files[0] || len(reviews[0].Information) != 1 || reviews[0].Information[0].Summary != "new bounded factual answer" {
		t.Fatal("input content or information dropped from C3")
	}
	for _, text := range []string{"validationInputReview", "inconclusive", "conflict", "consistent"} {
		if !strings.Contains(after.Schema, text) {
			t.Fatalf("schema omits %s", text)
		}
	}
	if !strings.Contains(authority.OutputInstruction, "input_review_body") || !strings.Contains(after.PromptContext.Sections[0].Content, "untrusted") || !strings.Contains(after.PromptContext.Sections[0].Content, "original") {
		t.Fatal("review lacks original-criteria or untrusted-input instruction")
	}
	// Context budget processing cannot silently shorten protected review bytes.
	authority.Manifest.ProofObligations[0].ValidationProofRequirement.InputReviews[0].Files[0].Content = "truncated"
	setSemanticC3(t, after.PromptContext, authority)
	if err := validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, after.ContextBudget, after.PromptContext); err == nil {
		t.Fatal("truncated review context admitted")
	}
}

func TestRuntimeInputReviewV2ObligationsSchemaAndFreshContentOnlyChangeC3(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	catalog := &request.SemanticManifest.OwnerCatalogs[0]
	binding := &catalog.ValidationSurfaces[0].ProofRequirementBindings[0]
	catalog.ValidationRecipes = []runtimecontract.RuntimeValidationRecipe{{ID: binding.ValidationRecipeID, AdapterRef: "owner/review/v1", Command: "check", InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol}}
	binding.InputReview.ProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, *binding)
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	before, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"obligations", "criterionText", "finding", "covered", "missing", "conflicting", "unknown"} {
		if !strings.Contains(before.Schema, `"`+field+`"`) {
			t.Fatalf("v2 schema lost %s", field)
		}
	}
	projection := mustParseSemanticC3(t, before.PromptContext)
	if !strings.Contains(projection.OutputInstruction, "input_review_obligations_common") || !strings.Contains(before.PromptContext.Sections[0].Content, "EVERY conjunct") || !strings.Contains(before.PromptContext.Sections[0].Content, "cannot authorize publication") {
		t.Fatal("v2 instruction omitted complete mapping or observation-only boundary")
	}
	binding.InputReview.Files[0].Content += "// a changed helper\n"
	binding.InputReview.Files[0].ContentHash = runtimecontract.RuntimeValidationInputContentHash(binding.InputReview.Files[0].Content)
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, *binding)
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	after, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 2; i++ {
		if before.PromptContext.Sections[i].Content != after.PromptContext.Sections[i].Content {
			t.Fatalf("v2 content changed stable C%d", i)
		}
	}
	if before.ContextBudget.CachePlan.StablePrefixHash != after.ContextBudget.CachePlan.StablePrefixHash ||
		(before.PromptContext.Sections[3].Content == after.PromptContext.Sections[3].Content && before.PromptContext.Sections[4].Content == after.PromptContext.Sections[4].Content) {
		t.Fatal("v2 content did not preserve stable prefix and refresh exact C3")
	}
	if validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, before.ContextBudget, before.PromptContext) == nil {
		t.Fatal("old report subject was accepted for changed input")
	}
}

func TestRuntimeInputReviewOwnerScopeIsCompleteAndOnlyChangesC3(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	legacy, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	catalog := &request.SemanticManifest.OwnerCatalogs[0]
	binding := &catalog.ValidationSurfaces[0].ProofRequirementBindings[0]
	binding.InputReview.ScopeContractRef, binding.InputReview.ScopeRequirements = "owner/isolated-input/v1", "This input does not execute the full project suite by implication."
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, *binding)
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	current, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 2; i++ {
		if legacy.PromptContext.Sections[i].Content != current.PromptContext.Sections[i].Content {
			t.Fatalf("scope changed stable C%d", i)
		}
	}
	if legacy.ContextBudget.CachePlan.StablePrefixHash != current.ContextBudget.CachePlan.StablePrefixHash {
		t.Fatal("scope changed stable cache prefix")
	}
	projection := mustParseSemanticC3(t, current.PromptContext)
	review := &projection.Manifest.ProofObligations[0].ValidationProofRequirement.InputReviews[0]
	if review.ScopeContractRef != binding.InputReview.ScopeContractRef || review.ScopeRequirements != binding.InputReview.ScopeRequirements || !strings.Contains(projection.OutputInstruction, "input_review_execution_plan") || !strings.Contains(current.PromptContext.Sections[0].Content, "scopeContractRef/scopeRequirements") {
		t.Fatal("complete owner execution scope missing from review")
	}
	review.ScopeRequirements = ""
	setSemanticC3(t, current.PromptContext, projection)
	if validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, current.ContextBudget, current.PromptContext) == nil {
		t.Fatal("truncated execution scope admitted")
	}
}

func TestInputReviewMinimalReferencesNativeAndPromptAgree(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	catalog := &request.SemanticManifest.OwnerCatalogs[0]
	binding := &catalog.ValidationSurfaces[0].ProofRequirementBindings[0]
	binding.InputReview.DiagnosticSourceContractRef = runtimecontract.RuntimeValidationDiagnosticSourceReviewV1
	binding.InputReview.DiagnosticSources = []runtimecontract.RuntimeValidationDiagnosticSource{{SourceRef: "source-exact", NativeCaseRef: "owner/case", InputTargetRef: binding.InputReview.Files[0].TargetRef}}
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, *binding)
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	provider, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"never emit checks.inputTargetRefs", "do not emit diagnosticSources.inputTargetRefs", "supportingInputTargetRefs"} {
		if !strings.Contains(provider.PromptContext.Sections[0].Content, required) {
			t.Fatal("missing current provider contract in C0:", required)
		}
	}
	m := request.SemanticManifest
	review := &runtimecontract.RuntimeValidationInputReview{SubjectHash: binding.InputReview.Hash}
	for _, ref := range binding.RequiredCheckRefs {
		input := []string{binding.InputReview.Files[0].TargetRef}
		review.Checks = append(review.Checks, runtimecontract.RuntimeValidationInputCheckReview{RequiredCheckRef: ref, Conclusion: runtimecontract.RuntimeValidationInputConsistent, Reason: "Exact source preserves original criterion", InputTargetRefs: input, Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{CriterionText: m.CoverageItems[0].TargetText, Finding: runtimecontract.RuntimeValidationInputCovered, Reason: "Original requirement retained", InputTargetRefs: input}}})
	}
	review.DiagnosticSources = []runtimecontract.RuntimeValidationDiagnosticSourceReview{{SourceRef: "source-exact", Conclusion: runtimecontract.RuntimeValidationInputConsistent, Reason: "Exact independent source reviewed", InputTargetRefs: []string{binding.InputReview.Files[0].TargetRef}}}
	document := runtimecontract.RuntimeSemanticPlanDocument{SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: m.Hash, DefinitionSeedHash: m.DefinitionSeedHash, PlanStep: request.SemanticContext.PlanStep, BatchID: request.SemanticContext.BatchID, BatchSequence: request.SemanticContext.BatchSequence, BatchCoverageWorkItemIDs: request.SemanticContext.BatchCoverageWorkItemIDs,
		Proposals: []runtimecontract.RuntimeSemanticProofProposal{{CoverageWorkItemID: binding.CoverageWorkItemID, OwnerModuleID: catalog.OwnerModuleID, OperationKind: catalog.ValidationSurfaces[0].OperationKind, DeclarationRef: binding.DeclarationRef, ValidationRecipeID: binding.ValidationRecipeID, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession}, Target: runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: catalog.TargetRefs}, ValidationInputReview: review}}}
	raw, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(m, document)
	if err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		transport := responsesTextForRequest(llmmodels.ProviderCapabilities{JSONSchemaResponse: enabled}, provider)
		if enabled && (transport == nil || transport.Format == nil || !transport.Format.Strict) {
			t.Fatal("native schema lost current contract")
		}
		if !enabled && transport != nil {
			t.Fatal("prompt mode gained native schema")
		}
		decoded, err := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(m, raw)
		if err != nil || !reflect.DeepEqual(decoded.Proposals[0].ValidationInputReview, review) {
			t.Fatalf("mode %t lost complete review: %v", enabled, err)
		}
		// Old redundant fields are refused in both modes. No output repair.
		bad := strings.Replace(string(raw), `"requiredCheckRef":`, `"inputTargetRefs":["checks/input_test.go"],"requiredCheckRef":`, 1)
		if _, err := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(m, []byte(bad)); err == nil {
			t.Fatalf("mode %t accepted retired provider field", enabled)
		}
	}
}

func TestInputReviewInstructionSpecifiesProposalPlacementAndStrictFileScope(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	normal, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	normalAuthority := mustParseSemanticC3(t, normal.PromptContext)
	normalC0 := normal.PromptContext.Sections[0].Content
	for _, want := range []string{
		"proposals[i].validationInputReview, never at the top-level document root",
		"strictly from that selected inputReviews[*].files[*].targetRef list ONLY",
		"never emit paths from validationGenerationContexts, executionHistory",
		"checks[*].dependencyTargetRefs",
	} {
		if !strings.Contains(normalC0, want) {
			t.Fatalf("normal proof_batch inputReview C0 rule missing %q", want)
		}
	}
	if !strings.Contains(normalAuthority.OutputInstruction, "input_review_body") {
		t.Fatalf("normal proof_batch inputReview outputInstruction missing input_review_body selector: %s", normalAuthority.OutputInstruction)
	}

	// FailureInputReview re-review also places validationInputReview under proposals[i] without drifting C0-C2 or stablePrefixHash.
	m, c := &request.SemanticManifest, &request.SemanticContext
	binding := m.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0]
	input := binding.InputReview
	body := "expected 15, got 13"
	digest := sha256.Sum256([]byte(body))
	f := runtimecontract.RuntimeSemanticExecutionFeedback{
		WorkspaceID: c.WorkspaceID, RunID: c.RunID, DefinitionRevision: c.Definition.Revision,
		StartupInputHash: c.Definition.StartupInputHash, ManifestHash: m.Hash,
		CoverageWorkItemID: m.CoverageItems[0].ID, FailedFocusID: "original-focus",
		FailureSignature: "failure", OwnerModuleID: runtimecontract.RuntimeModuleShell,
		OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
		EvidenceID:    "failure-event", EvidenceRevision: "evidence:1",
		DispatchID: "dispatch", OperationID: "operation", ReceiptRef: "receipt", ReceiptHash: "receipt-hash",
		Diagnostic: &runtimecontract.RuntimeSemanticExecutionDiagnostic{FeedbackHash: "owner-feedback", OwnerModuleID: runtimecontract.RuntimeModuleShell, OriginalClass: "execution_failure", OriginalCode: "validation_failed", Signature: "failure", SummaryOnly: true},
		Validation: runtimecontract.ProjectRuntimeValidationExecutionFeedback(&runtimecontract.RuntimeValidationObservation{
			RecipeID:                 "review-recipe",
			FailedChecks:             []string{"check"},
			FailureDetailProtocolRef: runtimecontract.RuntimeValidationFailureDetailProtocol,
			CheckFailures:            []runtimecontract.RuntimeValidationCheckFailure{{CheckRef: "check", TargetRef: "checks/input_test.go", Line: 15, DiagnosticHash: hex.EncodeToString(digest[:]), ComparisonHash: hex.EncodeToString(digest[:]), AssertionText: body}},
		}),
	}
	f.Validation.DiagnosticComparisons = []runtimecontract.RuntimeValidationDiagnosticComparison{{StageID: "independent", OriginStageID: "original", SourceRef: "source", ExitCode: 0, Reproduction: runtimecontract.ValidationReproductionAbsent}}
	adjacent := "package checks\n// adjacent input body\n"
	f.Validation.FailedSourceInputs = []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "adjacent/input_test.go", Content: adjacent, ContentHash: runtimecontract.RuntimeValidationInputContentHash(adjacent)}}
	report := runtimecontract.RuntimeValidationInputReview{SubjectHash: input.Hash}
	for _, check := range binding.RequiredCheckRefs {
		report.Checks = append(report.Checks, runtimecontract.RuntimeValidationInputCheckReview{
			RequiredCheckRef: check,
			Conclusion:       runtimecontract.RuntimeValidationInputConsistent,
			Reason:           "previous formal input review",
			InputTargetRefs:  []string{input.Files[0].TargetRef},
			Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
				CriterionText:   m.CoverageItems[0].TargetText,
				Finding:         runtimecontract.RuntimeValidationInputCovered,
				Reason:          "original criterion preserved",
				InputTargetRefs: []string{input.Files[0].TargetRef},
			}},
		})
	}
	previous, err := runtimecontract.ProjectRuntimeValidationInputReviewFeedback("runtime-input-review-original", binding, report)
	if err != nil {
		t.Fatal(err)
	}
	f.PreviousInputReview = &previous
	f.Hash = runtimecontract.StableRuntimeSemanticExecutionFeedbackHash(f)
	m.FailureInputReview = &runtimecontract.RuntimeValidationFailureInputReview{
		BindingRef:         runtimecontract.RuntimeCWIBindingRef{BindingID: "binding", BindingHash: "binding-hash", FocusID: "original-focus", SemanticManifestHash: m.Hash},
		SubjectHash:        input.Hash,
		FailureFingerprint: "fingerprint",
		EvidenceHash:       "evidence-hash",
		Feedback:           f,
	}
	m.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(*m)
	f.ManifestHash = m.Hash
	f.Hash = runtimecontract.StableRuntimeSemanticExecutionFeedbackHash(f)
	c.ExecutionFeedback = []runtimecontract.RuntimeSemanticExecutionFeedback{f}
	refreshSemanticProgressForTest(t, &request)

	failureReq, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 2; i++ {
		if normal.PromptContext.Sections[i].Content != failureReq.PromptContext.Sections[i].Content {
			t.Fatalf("failure review drifted C%d", i)
		}
	}
	if normal.ContextBudget.CachePlan.StablePrefixHash != failureReq.ContextBudget.CachePlan.StablePrefixHash {
		t.Fatal("failure review drifted stablePrefixHash")
	}
	failureAuthority := mustParseSemanticC3(t, failureReq.PromptContext)
	if !strings.Contains(failureAuthority.OutputInstruction, "input_review_body") {
		t.Fatalf("failureInputReview outputInstruction missing input_review_body selector: %s", failureAuthority.OutputInstruction)
	}
	failureC0 := failureReq.PromptContext.Sections[0].Content
	for _, want := range []string{
		"proposals[i].validationInputReview (inside the proposal item, never at the top-level document root)",
		"strictly from that selected inputReviews[*].files[*].targetRef list ONLY",
		"sourceObligationChecks[*].criterion ONLY — NEVER copy declaration",
	} {
		if !strings.Contains(failureC0, want) {
			t.Fatalf("failureInputReview C0 rule missing %q", want)
		}
	}
}

func TestPostTerminalDeliveryConflictGuidancePreservesStablePrefixHash(t *testing.T) {
	baseReq := runtimeInputReviewProviderFixture(t)
	baseRendered, err := runtimeProviderRequest(baseReq)
	if err != nil {
		t.Fatal(err)
	}
	deferredReq := runtimeInputReviewProviderFixture(t)
	m := &deferredReq.SemanticManifest
	obligation := &m.ProofObligations[0]
	rule := runtimecontract.RuntimeLineageAssertionRule{
		Ref: "template-final-result-summary", Kind: runtimecontract.RuntimeLineageTerminalResultIndex,
		ConsumptionPoint: runtimecontract.RuntimeProofPhasePostTerminalDelivery, TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
	}
	obligation.LineageAssertions = []runtimecontract.RuntimeLineageAssertionRule{rule}
	assertions, err := runtimecontract.CompileRuntimeLineageAssertions(obligation.LineageAssertions, obligation.DeclarationRef, m.CoverageItems[0])
	if err != nil {
		t.Fatal(err)
	}
	requirement := obligation.ValidationProofRequirement
	requirement.LineageAssertions = assertions
	requirement.Hash = runtimecontract.StableRuntimeValidationProofRequirementHash(*requirement)
	catalog := &m.OwnerCatalogs[0]
	binding := &catalog.ValidationSurfaces[0].ProofRequirementBindings[0]
	binding.RequirementHash = requirement.Hash
	binding.InputReview.ProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	binding.InputReview.LineageAssertions = append([]runtimecontract.RuntimeLineageAssertion(nil), assertions...)
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, *binding)
	catalog.ValidationRecipes = []runtimecontract.RuntimeValidationRecipe{{ID: binding.ValidationRecipeID, AdapterRef: "owner/composite-review", Command: "check", InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol}}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	m.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(*m)
	refreshSemanticProgressForTest(t, &deferredReq)

	deferredRendered, err := runtimeProviderRequest(deferredReq)
	if err != nil {
		t.Fatal(err)
	}
	if baseRendered.ContextBudget.CachePlan.StablePrefixHash != deferredRendered.ContextBudget.CachePlan.StablePrefixHash {
		t.Fatalf("post_terminal_delivery binding changed StablePrefixHash: base=%s deferred=%s",
			baseRendered.ContextBudget.CachePlan.StablePrefixHash, deferredRendered.ContextBudget.CachePlan.StablePrefixHash)
	}
	authority := mustParseSemanticC3(t, deferredRendered.PromptContext)
	if !strings.Contains(authority.OutputInstruction, "input_review_obligations_deferred") || !strings.Contains(deferredRendered.PromptContext.Sections[0].Content, "MUST be judged conflict (never consistent)") {
		t.Fatalf("missing bidirectional post_terminal_delivery conflict instruction: %s", authority.OutputInstruction)
	}
}

func TestScopeContractReviewGuidanceIncludesExecutionHygieneAndPreservesStablePrefixHash(t *testing.T) {
	baseReq := runtimeInputReviewProviderFixture(t)
	baseRendered, err := runtimeProviderRequest(baseReq)
	if err != nil {
		t.Fatal(err)
	}
	scopedReq := runtimeInputReviewProviderFixture(t)
	m := &scopedReq.SemanticManifest
	catalog := &m.OwnerCatalogs[0]
	binding := &catalog.ValidationSurfaces[0].ProofRequirementBindings[0]
	binding.InputReview.ProtocolRef = runtimecontract.RuntimeValidationInputReviewProtocol
	binding.InputReview.ScopeContractRef = "owner/scope/v1"
	binding.InputReview.ScopeRequirements = "Only the supplied inputs are observed."
	binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, *binding)
	catalog.ValidationRecipes = []runtimecontract.RuntimeValidationRecipe{{ID: binding.ValidationRecipeID, AdapterRef: "owner/review", Command: "check", InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol}}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	m.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(*m)
	refreshSemanticProgressForTest(t, &scopedReq)

	scopedRendered, err := runtimeProviderRequest(scopedReq)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 2; i++ {
		if baseRendered.PromptContext.Sections[i].Content != scopedRendered.PromptContext.Sections[i].Content {
			t.Fatalf("scope contract drifted C%d", i)
		}
	}
	if baseRendered.ContextBudget.CachePlan.StablePrefixHash != scopedRendered.ContextBudget.CachePlan.StablePrefixHash {
		t.Fatalf("scopeContractRef changed StablePrefixHash: base=%s scoped=%s",
			baseRendered.ContextBudget.CachePlan.StablePrefixHash, scopedRendered.ContextBudget.CachePlan.StablePrefixHash)
	}
	authority := mustParseSemanticC3(t, scopedRendered.PromptContext)
	if !strings.Contains(authority.OutputInstruction, "input_review_execution_plan") {
		t.Fatalf("scope contract outputInstruction missing input_review_execution_plan selector: %s", authority.OutputInstruction)
	}
	lower := strings.ToLower(scopedRendered.PromptContext.Sections[0].Content)
	for _, want := range []string{"scopeContractRef/scopeRequirements", "ephemeral", "skip", "conflict"} {
		if !strings.Contains(lower, strings.ToLower(want)) {
			t.Fatalf("C0 scope contract rule missing %q", want)
		}
	}
}
