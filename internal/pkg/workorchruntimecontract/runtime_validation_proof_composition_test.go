package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func compositionFixture(t *testing.T) (RuntimeValidationProofRequirement, RuntimeValidationProofRequirementBinding, RuntimeValidationInputReview) {
	t.Helper()
	item := RuntimeCoverageItem{ID: "cwi-composite", SourceScope: "dodItem", SourceID: "original", TargetText: "CLI 输出 4；两轮工作；三方交付。"}
	rules := []RuntimeLineageAssertionRule{
		{Ref: "rounds", Kind: RuntimeLineageCompletedWorkRounds, ConsumptionPoint: RuntimeProofPhaseExecution, MinCompletedRounds: 2},
		{Ref: "delivery", Kind: RuntimeLineageDeliveryAcknowledgements, ConsumptionPoint: RuntimeProofPhasePostTerminalDelivery},
	}
	requirements, err := CompileRuntimeValidationProofRequirements("definition", []RuntimeCoverageItem{item}, []RuntimeDefinitionFocus{{
		ID: "focus", AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, RequiredEvidenceKinds: []string{EvidenceKindValidation},
		AcceptedStepKinds: []string{RuntimeBlockKindManagedValidationSession}, EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID), LineageAssertions: rules,
	}})
	if err != nil || len(requirements) != 1 {
		t.Fatalf("compile: %v", err)
	}
	requirement := requirements[0]
	binding, err := RuntimeValidationProofRequirementBindingForRecipe(requirement, "recipe", RuntimeValidationCheckAttestationBinding{RequiredCheckRef: requirement.RequiredCheckRefs[0], ObservationProtocolRef: "owner/native", NativeCheckRef: "native"})
	if err != nil {
		t.Fatal(err)
	}
	content := "complete original input bytes"
	binding.InputReview = &RuntimeValidationInputReviewSubject{ProtocolRef: RuntimeValidationInputReviewProtocol, Files: []RuntimeValidationInputReviewFile{{TargetRef: "checks/input_test.go", Content: content, ContentHash: RuntimeValidationInputContentHash(content)}}, LineageAssertions: slices.Clone(requirement.LineageAssertions)}
	binding.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
	report := RuntimeValidationInputReview{SubjectHash: binding.InputReview.Hash, Checks: []RuntimeValidationInputCheckReview{{RequiredCheckRef: binding.RequiredCheckRefs[0], Conclusion: RuntimeValidationInputConsistent, Reason: "joint review only; no execution credit", InputTargetRefs: []string{"checks/input_test.go"}, Obligations: []RuntimeValidationInputObligationReview{{CriterionText: item.TargetText, Finding: RuntimeValidationInputCovered, Reason: "actual input assertions AND independently consumed sealed rules", InputTargetRefs: []string{"checks/input_test.go"}, ProofConsumerRefs: RuntimeValidationProofConsumerRefs(*binding.InputReview)}}}}}
	return requirement, binding, report
}

func TestValidationProofCompositionExactMappingCloneReloadAndHash(t *testing.T) {
	requirement, binding, report := compositionFixture(t)
	if err := binding.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateAgainstBinding(binding); err != nil {
		t.Fatal(err)
	}
	if !runtimeValidationCompositionMatchesRequirement(binding.InputReview, requirement) {
		t.Fatal("original source lost")
	}
	original, _ := json.Marshal(report)
	var loaded RuntimeValidationInputReview
	if err := json.Unmarshal(original, &loaded); err != nil || loaded.ValidateAgainstBinding(binding) != nil || !reflect.DeepEqual(loaded, report) {
		t.Fatal("mapping reload drift")
	}
	clone := report.Clone()
	clone.Checks[0].Obligations[0].ProofConsumerRefs[0] = "changed"
	if reflect.DeepEqual(clone, report) || StableRuntimeValidationInputReviewHash(clone) == StableRuntimeValidationInputReviewHash(report) {
		t.Fatal("mapping aliases or is unhashed")
	}
	clonedRequirement := requirement.Clone()
	clonedRequirement.LineageAssertions[0].Rule.MinCompletedRounds++
	if clonedRequirement.Validate() == nil || StableRuntimeValidationProofRequirementHash(clonedRequirement) == requirement.Hash {
		t.Fatal("requirement ignores declaration")
	}
	feedback, err := ProjectRuntimeValidationInputReviewFeedback("runtime-input-review-test", binding, report)
	if err != nil || feedback.Validate() != nil {
		t.Fatalf("feedback: %v", err)
	}
	feedback.Report.Checks[0].Obligations[0].ProofConsumerRefs[0] = "changed"
	if feedback.Validate() == nil {
		t.Fatal("feedback substituted mapping")
	}
}

func TestValidationProofConsumersAreUnorderedWithoutRewritingReport(t *testing.T) {
	_, binding, original := compositionFixture(t)
	permutations := [][]string{
		{"delivery", "rounds", RuntimeValidationInputConsumer},
		{"delivery", RuntimeValidationInputConsumer, "rounds"},
		{"rounds", "delivery", RuntimeValidationInputConsumer},
		{"rounds", RuntimeValidationInputConsumer, "delivery"},
		{RuntimeValidationInputConsumer, "delivery", "rounds"},
		{RuntimeValidationInputConsumer, "rounds", "delivery"},
	}
	hashes := make(map[string]bool)
	for _, refs := range permutations {
		report := original.Clone()
		report.Checks[0].Obligations[0].ProofConsumerRefs = slices.Clone(refs)
		before, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 { // Repeated admission and reload cannot mutate the report.
			if err := report.ValidateAgainstBinding(binding); err != nil {
				t.Fatalf("complete consumer set %v: %v", refs, err)
			}
			if err := report.ValidateCoverageCriteria(RuntimeCoverageItem{TargetText: original.Checks[0].Obligations[0].CriterionText}); err != nil {
				t.Fatal(err)
			}
			loaded := RuntimeValidationInputReview{}
			if err := json.Unmarshal(before, &loaded); err != nil || loaded.ValidateAgainstBinding(binding) != nil {
				t.Fatalf("exact report reload: %v", err)
			}
			if !reflect.DeepEqual(loaded, report.Clone()) || !slices.Equal(loaded.Checks[0].Obligations[0].ProofConsumerRefs, refs) {
				t.Fatal("report order was silently normalized")
			}
		}
		after, _ := json.Marshal(report)
		if string(before) != string(after) {
			t.Fatal("admission changed original report bytes")
		}
		hash := StableRuntimeValidationInputReviewHash(report)
		if hashes[hash] {
			t.Fatal("distinct original report orders lost their exact provenance identity")
		}
		hashes[hash] = true
		for _, finding := range []string{RuntimeValidationInputMissing, RuntimeValidationInputConflicting, RuntimeValidationInputUnknown} {
			negative := report.Clone()
			negative.Checks[0].Obligations[0].Finding = finding
			negative.Checks[0].Conclusion = RuntimeValidationInputConflict
			if finding == RuntimeValidationInputUnknown {
				negative.Checks[0].Conclusion = RuntimeValidationInputInconclusive
			}
			if err := negative.ValidateAgainstBinding(binding); err != nil || RuntimeValidationInputReviewConclusion(negative) == RuntimeValidationInputConsistent {
				t.Fatalf("structurally complete negative review changed meaning: %v", err)
			}
		}
	}
}

func TestValidationProofCompositionRejectsMissingForeignAndLegacyMappings(t *testing.T) {
	_, binding, report := compositionFixture(t)
	before := report.Clone()
	for name, refs := range map[string][]string{
		"missing": nil, "lineage instead of behavior": {"delivery", "rounds"}, "missing required guard": {RuntimeValidationInputConsumer},
		"foreign": {"foreign", RuntimeValidationInputConsumer}, "duplicate": {"delivery", "delivery", "rounds", RuntimeValidationInputConsumer},
		"duplicate within bound": {"delivery", "delivery", RuntimeValidationInputConsumer}, "whitespace": {"delivery", "rounds", " validation_input"},
	} {
		t.Run(name, func(t *testing.T) {
			changed := report.Clone()
			changed.Checks[0].Obligations[0].ProofConsumerRefs = refs
			if changed.ValidateAgainstBinding(binding) == nil {
				t.Fatal("invalid mapping accepted")
			}
		})
	}
	for _, protocol := range []string{"validation/input-consistency/v1", "validation/input-consistency/v2", "unknown"} {
		changed := binding.Clone()
		changed.InputReview.ProtocolRef = protocol
		changed.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*changed.InputReview, changed)
		if changed.Validate() == nil {
			t.Fatal("legacy subject accepts composition declarations")
		}
		changed.InputReview.LineageAssertions = nil
		changed.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*changed.InputReview, changed)
		bad := report.Clone()
		bad.SubjectHash = changed.InputReview.Hash
		if bad.ValidateAgainstBinding(changed) == nil {
			t.Fatal("legacy report accepts composition extension")
		}
	}
	if !reflect.DeepEqual(before, report) {
		t.Fatal("validation mutated original")
	}
}

func TestValidationProofCompositionRejectsRehashedOwnerSourceSubstitution(t *testing.T) {
	requirement, binding, _ := compositionFixture(t)
	for _, mutation := range []func(*RuntimeValidationInputReviewSubject){
		func(s *RuntimeValidationInputReviewSubject) { s.LineageAssertions = nil },
		func(s *RuntimeValidationInputReviewSubject) {
			s.LineageAssertions[0].Rule.MinCompletedRounds = 1
			s.LineageAssertions[0].RuleHash = StableRuntimeLineageAssertionRuleHash(s.LineageAssertions[0].Rule)
		},
		func(s *RuntimeValidationInputReviewSubject) {
			s.LineageAssertions[0].SourceTextHash = RuntimeLineageSourceTextHash("replacement")
		},
	} {
		changed := binding.Clone()
		mutation(changed.InputReview)
		changed.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*changed.InputReview, changed)
		if changed.Validate() != nil {
			t.Fatal("substitution must be internally self-consistent to exercise reverse proof")
		}
		surface := RuntimeValidationSurface{ID: binding.ValidationRecipeID, OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession, ProofApplicability: RuntimeValidationProofDirect, ProofRequirementBindings: []RuntimeValidationProofRequirementBinding{changed}}
		if _, _, found := RuntimeValidationSurfaceDeclaringProofRequirement([]RuntimeValidationSurface{surface}, requirement); found {
			t.Fatal("rehashed owner declarations replaced original Definition")
		}
	}
}

func TestValidationProofCompositionV3ClosedSemanticWireAndNegativeObservations(t *testing.T) {
	manifest, document, binding := semanticInputReviewV2Fixture(t)
	binding.InputReview.ProtocolRef = RuntimeValidationInputReviewProtocol
	binding.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
	for i := range manifest.OwnerCatalogs {
		catalog := &manifest.OwnerCatalogs[i]
		if catalog.OwnerModuleID != RuntimeModuleShell {
			continue
		}
		catalog.ValidationSurfaces[0].ProofRequirementBindings[0] = binding.Clone()
		catalog.ValidationRecipes[0].InputReviewProtocolRef = RuntimeValidationInputReviewProtocol
		catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	}
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	document.ManifestHash = manifest.Hash
	report := document.Proposals[1].ValidationInputReview
	report.SubjectHash = binding.InputReview.Hash
	for i := range report.Checks {
		report.Checks[i].Obligations[0].ProofConsumerRefs = []string{RuntimeValidationInputConsumer}
	}
	payload, err := EncodeRuntimeSemanticPlanPayloadWithManifest(manifest, document)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, payload)
	if err != nil || !reflect.DeepEqual(decoded.Normalized(), document.Normalized()) {
		t.Fatalf("v3 wire: %v", err)
	}
	for _, finding := range []string{RuntimeValidationInputMissing, RuntimeValidationInputConflicting, RuntimeValidationInputUnknown} {
		changed := genCloneRuntimeSemanticPlanDocument(document)
		check := &changed.Proposals[1].ValidationInputReview.Checks[0]
		check.Obligations[0].Finding = finding
		check.Conclusion = RuntimeValidationInputConflict
		if finding == RuntimeValidationInputUnknown {
			check.Conclusion = RuntimeValidationInputInconclusive
		}
		if err := changed.ValidateAgainstManifest(manifest); err != nil {
			t.Fatal(err)
		}
		if ValidateRuntimeSemanticInputReviewConsistency(changed) == nil {
			t.Fatal("negative composition review acquired proof authority")
		}
	}
}

func TestValidationProofCompositionRejectsMalformedConsumerRefs(t *testing.T) {
	manifest, document, _ := semanticInputReviewV2Fixture(t)
	payload, err := EncodeRuntimeSemanticPlanPayloadWithManifest(manifest, document)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"[]", `"validation_input"`, `[123]`, `[null]`} {
		t.Run(value, func(t *testing.T) {
			changed := strings.Replace(string(payload), `"criterionText":`, `"proofConsumerRefs":`+value+`,"criterionText":`, 1)
			if changed == string(payload) {
				t.Fatal("fixture has no obligation mapping")
			}
			if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(changed)); err == nil {
				t.Fatal("legacy wire accepted malformed consumer refs")
			}
		})
	}
	// When LineageAssertions is absent, proofConsumerRefs=null is accepted as optional absent.
	nullOptional := strings.Replace(string(payload), `"criterionText":`, `"proofConsumerRefs":null,"criterionText":`, 1)
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(nullOptional)); err != nil {
		t.Fatalf("optional proofConsumerRefs=null without lineageAssertions rejected: %v", err)
	}
	// When LineageAssertions is present, proofConsumerRefs=null leaves empty consumer refs and must be rejected.
	compManifest, compDoc, compBinding := semanticInputReviewV2Fixture(t)
	for i := range compManifest.ProofObligations {
		obligation := &compManifest.ProofObligations[i]
		if obligation.ValidationProofRequirement == nil {
			continue
		}
		obligation.LineageAssertions = []RuntimeLineageAssertionRule{{Ref: "rounds", Kind: RuntimeLineageCompletedWorkRounds, ConsumptionPoint: RuntimeProofPhaseExecution, MinCompletedRounds: 2}}
		for _, item := range compManifest.CoverageItems {
			if item.ID == obligation.CoverageWorkItemID {
				obligation.ValidationProofRequirement.LineageAssertions, err = CompileRuntimeLineageAssertions(obligation.LineageAssertions, obligation.DeclarationRef, item)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		obligation.ValidationProofRequirement.Hash = StableRuntimeValidationProofRequirementHash(*obligation.ValidationProofRequirement)
		compBinding.RequirementHash = obligation.ValidationProofRequirement.Hash
		compBinding.InputReview.ProtocolRef = RuntimeValidationInputReviewProtocol
		compBinding.InputReview.LineageAssertions = slices.Clone(obligation.ValidationProofRequirement.LineageAssertions)
		compBinding.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*compBinding.InputReview, compBinding)
	}
	for i := range compManifest.OwnerCatalogs {
		catalog := &compManifest.OwnerCatalogs[i]
		if catalog.OwnerModuleID == RuntimeModuleShell {
			catalog.ValidationSurfaces[0].ProofRequirementBindings[0] = compBinding.Clone()
			catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
		}
	}
	compManifest.Hash = StableRuntimeSemanticPlanManifestHash(compManifest)
	compDoc.ManifestHash = compManifest.Hash
	compDoc.Proposals[1].ValidationInputReview.SubjectHash = compBinding.InputReview.Hash
	for i := range compDoc.Proposals[1].ValidationInputReview.Checks {
		compDoc.Proposals[1].ValidationInputReview.Checks[i].Obligations[0].ProofConsumerRefs = RuntimeValidationProofConsumerRefs(*compBinding.InputReview)
	}
	compPayload, err := EncodeRuntimeSemanticPlanPayloadWithManifest(compManifest, compDoc)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(compPayload, &wire); err != nil {
		t.Fatal(err)
	}
	proposals := wire["proposals"].([]any)
	for _, entry := range proposals {
		p := entry.(map[string]any)
		if rev, ok := p["validationInputReview"].(map[string]any); ok {
			chk := rev["checks"].([]any)[0].(map[string]any)
			ob := chk["obligations"].([]any)[0].(map[string]any)
			ob["proofConsumerRefs"] = nil
		}
	}
	nullComposite, _ := json.Marshal(wire)
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(compManifest, nullComposite); err == nil {
		t.Fatal("required proofConsumerRefs=null with lineageAssertions admitted")
	}
}

func TestValidationProofCompositionPreservesUndeclaredRequirementIdentity(t *testing.T) {
	requirement, _, _ := compositionFixture(t)
	requirement.LineageAssertions = nil
	// The original encoding, independent of the composition hash branch.
	h := sha256.New()
	writeHashString(h, RuntimeValidationProofRequirementSchemaCurrent)
	writeHashString(h, requirement.DefinitionRevision)
	writeHashString(h, string(requirement.CoverageWorkItemID))
	writeHashString(h, requirement.SourceScope)
	writeHashString(h, requirement.SourceID)
	writeHashString(h, requirement.SourceTextHash)
	writeHashString(h, requirement.DeclarationRef)
	writeHashString(h, requirement.ValidationRecipeID)
	writeHashStrings(h, requirement.RequiredCheckRefs)
	want := RuntimeValidationProofRequirementHashPrefix + hex.EncodeToString(h.Sum(nil))[:20]
	for _, assertions := range [][]RuntimeLineageAssertion{nil, {}} {
		requirement.LineageAssertions = assertions
		body, err := json.Marshal(requirement)
		if err != nil || strings.Contains(string(body), "LineageAssertions") || StableRuntimeValidationProofRequirementHash(requirement) != want {
			t.Fatal("absent composition changed legacy JSON/hash")
		}
	}
}

func TestValidationProofCompositionNormalizedConsumersRejectSourceSubstitution(t *testing.T) {
	requirement, binding, _ := compositionFixture(t)
	surface := RuntimeValidationSurface{ID: binding.ValidationRecipeID, OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession, Readiness: RuntimeValidationSurfaceReady, ProofApplicability: RuntimeValidationProofDirect, ProofRequirementBindings: []RuntimeValidationProofRequirementBinding{binding}}
	if !runtimeValidationSurfacesDeclareNormalizedProofRequirement([]RuntimeValidationSurface{surface}, requirement) {
		t.Fatal("original composition did not match normalized consumer")
	}
	if _, found := runtimeValidationSurfaceProofRequirementBindingNormalized(surface, requirement); !found {
		t.Fatal("original composition did not match binding compiler")
	}
	// Internally valid subject/hash; only the original requirement exposes the
	// erased declaration. Both optimized semantic consumer paths must reject.
	surface.ProofRequirementBindings[0] = binding.Clone()
	changed := &surface.ProofRequirementBindings[0]
	changed.InputReview.LineageAssertions = nil
	changed.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*changed.InputReview, *changed)
	if changed.Validate() != nil {
		t.Fatal("fixture substitution is not self-consistent")
	}
	if runtimeValidationSurfacesDeclareNormalizedProofRequirement([]RuntimeValidationSurface{surface}, requirement) {
		t.Fatal("normalized manifest consumer omitted source reverse proof")
	}
	if _, found := runtimeValidationSurfaceProofRequirementBindingNormalized(surface, requirement); found {
		t.Fatal("normalized binding compiler omitted source reverse proof")
	}
}

func TestValidationProofCompositionRejectsUnsafeAndReservedConsumerRefs(t *testing.T) {
	_, binding, _ := compositionFixture(t)
	for _, ref := range []string{RuntimeValidationInputConsumer, "unsafe\nref", "unsafe\x00ref", "invalid-\xff"} {
		changed := binding.Clone()
		assertion := &changed.InputReview.LineageAssertions[0]
		assertion.Rule.Ref = ref
		assertion.RuleHash = StableRuntimeLineageAssertionRuleHash(assertion.Rule)
		changed.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*changed.InputReview, changed)
		if changed.Validate() == nil {
			t.Fatalf("unsafe/reserved composition consumer %q accepted", ref)
		}
	}
}

func TestValidationProofCompositionManifestRejectsRehashedRequirementReplacement(t *testing.T) {
	manifest, _, binding := semanticInputReviewV2Fixture(t)
	for i := range manifest.ProofObligations {
		obligation := &manifest.ProofObligations[i]
		if obligation.ValidationProofRequirement == nil {
			continue
		}
		obligation.LineageAssertions = []RuntimeLineageAssertionRule{{Ref: "rounds", Kind: RuntimeLineageCompletedWorkRounds, ConsumptionPoint: RuntimeProofPhaseExecution, MinCompletedRounds: 2}}
		for _, item := range manifest.CoverageItems {
			if item.ID == obligation.CoverageWorkItemID {
				var err error
				obligation.ValidationProofRequirement.LineageAssertions, err = CompileRuntimeLineageAssertions(obligation.LineageAssertions, obligation.DeclarationRef, item)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		obligation.ValidationProofRequirement.Hash = StableRuntimeValidationProofRequirementHash(*obligation.ValidationProofRequirement)
		binding.RequirementHash = obligation.ValidationProofRequirement.Hash
		binding.InputReview.ProtocolRef = RuntimeValidationInputReviewProtocol
		binding.InputReview.LineageAssertions = slices.Clone(obligation.ValidationProofRequirement.LineageAssertions)
		binding.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
	}
	for i := range manifest.OwnerCatalogs {
		catalog := &manifest.OwnerCatalogs[i]
		if catalog.OwnerModuleID == RuntimeModuleShell {
			catalog.ValidationSurfaces[0].ProofRequirementBindings[0] = binding.Clone()
			catalog.ValidationRecipes[0].InputReviewProtocolRef = RuntimeValidationInputReviewProtocol
			catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
		}
	}
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	if err := manifest.Validate(); err != nil {
		t.Fatalf("original composed manifest: %v", err)
	}
	for _, remove := range []bool{false, true} {
		changed := manifest.Clone()
		for i := range changed.ProofObligations {
			requirement := changed.ProofObligations[i].ValidationProofRequirement
			if requirement == nil {
				continue
			}
			if remove {
				requirement.LineageAssertions = nil
			} else {
				requirement.LineageAssertions[0].Rule.MinCompletedRounds = 1
				requirement.LineageAssertions[0].RuleHash = StableRuntimeLineageAssertionRuleHash(requirement.LineageAssertions[0].Rule)
			}
			requirement.Hash = StableRuntimeValidationProofRequirementHash(*requirement)
			if requirement.Validate() != nil {
				t.Fatal("rehashed requirement is not internally valid")
			}
			for j := range changed.OwnerCatalogs {
				catalog := &changed.OwnerCatalogs[j]
				if catalog.OwnerModuleID != RuntimeModuleShell {
					continue
				}
				b := &catalog.ValidationSurfaces[0].ProofRequirementBindings[0]
				b.RequirementHash = requirement.Hash
				b.InputReview.LineageAssertions = slices.Clone(requirement.LineageAssertions)
				b.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, *b)
				catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
				if catalog.Validate() != nil {
					t.Fatal("rehashed owner catalog is not internally valid")
				}
			}
		}
		changed.Hash = StableRuntimeSemanticPlanManifestHash(changed)
		if changed.Validate() == nil {
			t.Fatal("coordinated owner/requirement replacement erased original obligation")
		}
	}
}

func TestDefinitionAssessmentConsumerRetainsAllOrdinaryAndLineageDuties(t *testing.T) {
	_, binding, report := compositionFixture(t)
	report.Checks[0].Obligations[0].ProofConsumerRefs = append(report.Checks[0].Obligations[0].ProofConsumerRefs, RuntimeDefinitionAssessmentConsumer)
	if err := report.ValidateAgainstBinding(binding); err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateCoverageCriteria(RuntimeCoverageItem{TargetText: report.Checks[0].Obligations[0].CriterionText}); err != nil {
		t.Fatal(err)
	}
	for _, refs := range [][]string{{RuntimeDefinitionAssessmentConsumer}, {RuntimeDefinitionAssessmentConsumer, RuntimeValidationInputConsumer}, {RuntimeDefinitionAssessmentConsumer, "delivery", "rounds"}, {"undeclared", RuntimeDefinitionAssessmentConsumer, RuntimeValidationInputConsumer, "delivery", "rounds"}} {
		bad := report.Clone()
		bad.Checks[0].Obligations[0].ProofConsumerRefs = refs
		if bad.ValidateAgainstBinding(binding) == nil {
			t.Fatal("assessment waived a required consumer or allowed unknown ref", refs)
		}
	}
	// Optional responsibility mapping grants no credit; ordinary-only mapping
	// remains legal and the original criterion text stays complete.
	report.Checks[0].Obligations[0].ProofConsumerRefs = RuntimeValidationProofConsumerRefs(*binding.InputReview)
	if err := report.ValidateAgainstBinding(binding); err != nil {
		t.Fatal(err)
	}
}

func TestValidationInputConsumerRequiredAcrossBehaviorAndPostTerminalQuadrants(t *testing.T) {
	item := RuntimeCoverageItem{ID: "cwi-quad", SourceScope: "dodItem", SourceID: "quad", TargetText: "交付最小改动并在终态提交索引。"}
	postTerminalRules := []RuntimeLineageAssertionRule{
		{Ref: "terminal-index", Kind: RuntimeLineageTerminalResultIndex, ConsumptionPoint: RuntimeProofPhasePostTerminalDelivery, TerminalContractRef: RuntimeTerminalReceiptProofContract},
	}
	executionOnlyRules := []RuntimeLineageAssertionRule{
		{Ref: "rounds", Kind: RuntimeLineageCompletedWorkRounds, ConsumptionPoint: RuntimeProofPhaseExecution, MinCompletedRounds: 1},
	}

	makeSubject := func(t *testing.T, rules []RuntimeLineageAssertionRule, requireBehavior bool, omitPlan bool) (RuntimeValidationProofRequirementBinding, RuntimeValidationInputReview) {
		t.Helper()
		reqs, err := CompileRuntimeValidationProofRequirements("definition", []RuntimeCoverageItem{item}, []RuntimeDefinitionFocus{{
			ID: "focus", AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
			CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, RequiredEvidenceKinds: []string{EvidenceKindValidation},
			AcceptedStepKinds: []string{RuntimeBlockKindManagedValidationSession}, EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID), LineageAssertions: rules,
		}})
		if err != nil || len(reqs) != 1 {
			t.Fatalf("compile: %v", err)
		}
		req := reqs[0]
		stageID := "reviewed-cwi-execution"
		if requireBehavior {
			stageID = "reviewed-cwi-behavior"
		}
		identities := []RuntimeValidationExecutionStageIdentity{
			{ID: "project-build", Scope: "root-module:./..."},
			{ID: "project-test", Scope: "root-module:deliverables"},
			{ID: "project-race", Scope: "root-module:deliverables"},
			{ID: stageID, Scope: "reviewed-package:workorch_validation/project/quad", RequireTests: true, RequireBehavior: requireBehavior},
		}
		attestation := RuntimeValidationCheckAttestationBinding{
			RequiredCheckRef:       req.RequiredCheckRefs[0],
			ObservationProtocolRef: "owner/native",
			NativeCheckRef:         "native",
			ExecutionStagesHash:    StableRuntimeValidationExecutionStagesHash(identities),
		}
		binding, err := RuntimeValidationProofRequirementBindingForRecipe(req, "recipe", attestation)
		if err != nil {
			t.Fatal(err)
		}
		content := "package checks\n"
		var plan *RuntimeValidationExecutionPlan
		if !omitPlan {
			coverageMode := RuntimeValidationCoverageObservationNotRequired
			if requireBehavior {
				coverageMode = RuntimeValidationCoverageObservationInProcessOrBuiltChild
			}
			plan = &RuntimeValidationExecutionPlan{
				TimeoutMillis: 0,
				ExecutionEnvironment: &RuntimeValidationExecutionEnvironment{
					ProcessPrivilege:            RuntimeValidationProcessPrivilegeUnprivilegedHost,
					WorkspaceIsolation:          RuntimeValidationWorkspaceIsolationEphemeralCopy,
					UnprivilegedUserNamespace:   RuntimeValidationUserNamespaceRestricted,
					NetworkScope:                RuntimeValidationNetworkScopeHostLoopback,
					VCSMetadata:                 RuntimeValidationVCSMetadataExcluded,
					NestedCommandScope:          RuntimeValidationNestedCommandScopeExcludedHarness,
					BehaviorCoverageObservation: coverageMode,
					ProcessEnvironment:          RuntimeValidationProcessEnvironmentSanitizedEphemeralHome,
					ExternalExecutionScope:      RuntimeValidationExternalExecutionLocalWorkspaceOnly,
					WorkspaceMutation:           RuntimeValidationWorkspaceMutationReadOnlyEphemeralCopy,
				},
			}
			for i, id := range identities {
				stage := RuntimeValidationPlannedStage{Identity: id, Command: "go", Args: []string{"test"}}
				if i == 3 {
					stage.RequiredCheckRefs = []string{req.RequiredCheckRefs[0]}
				}
				plan.Stages = append(plan.Stages, stage)
			}
		}
		binding.InputReview = &RuntimeValidationInputReviewSubject{
			ProtocolRef:       RuntimeValidationInputReviewProtocol,
			Files:             []RuntimeValidationInputReviewFile{{TargetRef: "checks/input_test.go", Content: content, ContentHash: RuntimeValidationInputContentHash(content)}},
			ExecutionPlan:     plan,
			LineageAssertions: slices.Clone(req.LineageAssertions),
		}
		binding.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*binding.InputReview, binding)
		report := RuntimeValidationInputReview{
			SubjectHash: binding.InputReview.Hash,
			Checks: []RuntimeValidationInputCheckReview{{
				RequiredCheckRef: binding.RequiredCheckRefs[0],
				Conclusion:       RuntimeValidationInputConsistent,
				Reason:           "quadrant check",
				InputTargetRefs:  []string{"checks/input_test.go"},
				Obligations: []RuntimeValidationInputObligationReview{{
					CriterionText:   item.TargetText,
					Finding:         RuntimeValidationInputCovered,
					Reason:          "mapped to applicable consumers",
					InputTargetRefs: []string{"checks/input_test.go"},
				}},
			}},
		}
		return binding, report
	}

	// Q1 & Q2: RequireBehavior=true (with or without post_terminal_delivery) -> validation_input required.
	for _, tc := range []struct {
		name  string
		rules []RuntimeLineageAssertionRule
	}{
		{"behavior_no_lineage", nil},
		{"behavior_with_post_terminal", postTerminalRules},
		{"behavior_nil_plan_post_terminal", postTerminalRules},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binding, report := makeSubject(t, tc.rules, true, tc.name == "behavior_nil_plan_post_terminal")
			if !RuntimeValidationInputConsumerRequired(*binding.InputReview) {
				t.Fatal("expected validation_input to be required")
			}
			if !slices.Contains(RuntimeValidationProofConsumerRefs(*binding.InputReview), RuntimeValidationInputConsumer) {
				t.Fatal("RuntimeValidationProofConsumerRefs must include validation_input")
			}
			if len(tc.rules) > 0 {
				report.Checks[0].Obligations[0].ProofConsumerRefs = []string{"terminal-index"}
				if err := report.ValidateAgainstBinding(binding); err == nil {
					t.Fatal("behavior subject illegally waived validation_input")
				}
				report.Checks[0].Obligations[0].ProofConsumerRefs = []string{"terminal-index", RuntimeValidationInputConsumer}
				if err := report.ValidateAgainstBinding(binding); err != nil {
					t.Fatalf("complete behavior consumer refs rejected: %v", err)
				}
			}
		})
	}

	// Q3: RequireBehavior=false without post_terminal_delivery -> validation_input still required.
	t.Run("non_behavior_execution_only_or_no_lineage", func(t *testing.T) {
		for _, rules := range [][]RuntimeLineageAssertionRule{nil, executionOnlyRules} {
			binding, report := makeSubject(t, rules, false, false)
			if !RuntimeValidationInputConsumerRequired(*binding.InputReview) {
				t.Fatal("non-behavior without post_terminal_delivery must still require validation_input")
			}
			if len(rules) > 0 {
				report.Checks[0].Obligations[0].ProofConsumerRefs = []string{"rounds"}
				if err := report.ValidateAgainstBinding(binding); err == nil {
					t.Fatal("omitting validation_input on execution-only lineage must fail")
				}
			}
		}
	})

	// Q4: RequireBehavior=false WITH post_terminal_delivery -> validation_input optional (allowed, not required).
	t.Run("non_behavior_with_post_terminal_delivery", func(t *testing.T) {
		binding, report := makeSubject(t, postTerminalRules, false, false)
		if RuntimeValidationInputConsumerRequired(*binding.InputReview) {
			t.Fatal("expected validation_input to be optional for non-behavior + post_terminal_delivery")
		}
		if got := RuntimeValidationProofConsumerRefs(*binding.InputReview); !slices.Equal(got, []string{"terminal-index"}) {
			t.Fatalf("required consumers = %v, want [terminal-index]", got)
		}
		allowed := RuntimeValidationAllowedProofConsumerRefs(*binding.InputReview)
		if !slices.Equal(allowed, []string{RuntimeDefinitionAssessmentConsumer, "terminal-index", RuntimeValidationInputConsumer}) {
			t.Fatalf("allowed consumers = %v", allowed)
		}

		// Mapping pure post-terminal obligations to terminal-index or definition_assessment + terminal-index succeeds.
		for _, validRefs := range [][]string{
			{"terminal-index"},
			{RuntimeDefinitionAssessmentConsumer, "terminal-index"},
			{"terminal-index", RuntimeValidationInputConsumer},
		} {
			okReport := report.Clone()
			okReport.Checks[0].Obligations[0].ProofConsumerRefs = validRefs
			if err := okReport.ValidateAgainstBinding(binding); err != nil {
				t.Fatalf("valid non-behavior post-terminal mapping %v failed: %v", validRefs, err)
			}
		}

		// Omitting post_terminal consumer or inventing an undeclared consumer must still fail.
		for _, badRefs := range [][]string{
			nil,
			{RuntimeValidationInputConsumer},
			{RuntimeDefinitionAssessmentConsumer},
			{"terminal-index", "undeclared-consumer"},
		} {
			badReport := report.Clone()
			badReport.Checks[0].Obligations[0].ProofConsumerRefs = badRefs
			if badReport.ValidateAgainstBinding(binding) == nil {
				t.Fatalf("invalid mapping %v unexpectedly accepted", badRefs)
			}
		}
	})
}
