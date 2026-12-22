package llm

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// runtimeCapabilityContractProjection is the unified activation-stable C2
// projection shared identically by semantic_plan and operations/assessment.
// Stage-specific Soul bindings belong in C3.runtime-shared-files, never in C2.
type runtimeCapabilityContractProjection struct {
	CapabilityKinds   []string                                 `json:"capabilityKinds"`
	ExecutionContract runtimecontract.RuntimeExecutionContract `json:"executionContract"`
}

const runtimeSharedFilesSectionID = "C3.runtime-shared-files"
const runtimeContractSectionID = "C0.runtime-contract"

const runtimeSharedFileReferenceRule = "C3.runtime-shared-files.sharedFiles is the canonical stability-tiered unique file body inventory ({targetRef, content, contentHash}) ordered with unmodified Run files first (ascending targetRef/contentHash/content) and Run-modified files last (ascending first-modification sequence, then targetRef/contentHash/content). Same-request references point into C3.runtime-shared-files.sharedFiles[i].content and expand losslessly with matching targetRef, contentHash, and complete bytes. No external lookup, summary, permission, or acceptance credit is implied."

func runtimeSharedFileRankMap(modifiedOrder []string) map[string]int {
	if len(modifiedOrder) == 0 {
		return nil
	}
	ranks := make(map[string]int, len(modifiedOrder))
	idx := 0
	for _, raw := range modifiedOrder {
		target := strings.TrimSpace(raw)
		if target == "" {
			continue
		}
		if _, exists := ranks[target]; exists {
			continue
		}
		ranks[target] = idx
		idx++
	}
	return ranks
}

func compareRuntimeSharedFile(a, b runtimeSemanticSharedFile, ranks map[string]int) int {
	rankA, modA := ranks[a.TargetRef]
	rankB, modB := ranks[b.TargetRef]
	if modA != modB {
		if modA {
			return 1
		}
		return -1
	}
	if modA && rankA != rankB {
		return cmp.Compare(rankA, rankB)
	}
	if c := cmp.Compare(a.TargetRef, b.TargetRef); c != 0 {
		return c
	}
	if c := cmp.Compare(a.ContentHash, b.ContentHash); c != 0 {
		return c
	}
	return cmp.Compare(a.Content, b.Content)
}

func sortRuntimeSharedFiles(files []runtimeSemanticSharedFile, modifiedOrder []string) {
	if len(files) <= 1 {
		return
	}
	ranks := runtimeSharedFileRankMap(modifiedOrder)
	slices.SortFunc(files, func(a, b runtimeSemanticSharedFile) int {
		return compareRuntimeSharedFile(a, b, ranks)
	})
}

func validateRuntimeSharedFilesOrder(files []runtimeSemanticSharedFile, modifiedOrder []string) error {
	ranks := runtimeSharedFileRankMap(modifiedOrder)
	for i, s := range files {
		if s.TargetRef == "" || s.Content == "" {
			return fmt.Errorf("shared file %d requires targetRef and non-empty content", i)
		}
		if i > 0 && compareRuntimeSharedFile(files[i-1], s, ranks) >= 0 {
			return fmt.Errorf("shared files must be strictly sorted and unique for current modification tier order")
		}
	}
	return nil
}

// runtimeSemanticRecipeDeclaration factors repeated owner-sealed static
// declaration fields across attestations/preparations/inputReviews within
// C3.semantic-authority.manifest's leading static prefix (never hoisted to C2).
type runtimeSemanticRecipeDeclaration struct {
	ContentRequirements   string                                                 `json:"contentRequirements,omitempty"`
	ExecutionEnvironment  *runtimecontract.RuntimeValidationExecutionEnvironment `json:"executionEnvironment,omitempty"`
	ScopeRequirements     string                                                 `json:"scopeRequirements,omitempty"`
	ProofResponsibilities []runtimeInputProofResponsibility                      `json:"proofResponsibilities,omitempty"`
}

func compactSemanticRecipeDeclarations(m *runtimeSemanticManifestProjection) {
	if m == nil {
		return
	}
	var decls []runtimeSemanticRecipeDeclaration
	intern := func(d runtimeSemanticRecipeDeclaration) *int {
		if d.ContentRequirements == "" && d.ExecutionEnvironment == nil && d.ScopeRequirements == "" && len(d.ProofResponsibilities) == 0 {
			return nil
		}
		for i := range decls {
			if reflect.DeepEqual(decls[i], d) {
				idx := i
				return &idx
			}
		}
		decls = append(decls, d)
		idx := len(decls) - 1
		return &idx
	}
	internAttestation := func(a *runtimeSemanticNativeCheckAttestationProjection) {
		if a == nil {
			return
		}
		idx := intern(runtimeSemanticRecipeDeclaration{
			ContentRequirements:   a.ContentRequirements,
			ExecutionEnvironment:  a.ExecutionEnvironment.Clone(),
			ProofResponsibilities: slices.Clone(a.ProofResponsibilities),
		})
		if idx == nil {
			return
		}
		a.RecipeDeclRef = idx
		a.ContentRequirements = ""
		a.ExecutionEnvironment = nil
		a.ProofResponsibilities = nil
	}
	for pi := range m.ProofObligations {
		ob := &m.ProofObligations[pi]
		if ob.ValidationProofRequirement != nil {
			for ai := range ob.ValidationProofRequirement.OwnerNativeCheckAttestations {
				internAttestation(&ob.ValidationProofRequirement.OwnerNativeCheckAttestations[ai])
			}
			for ri := range ob.ValidationProofRequirement.InputReviews {
				ir := &ob.ValidationProofRequirement.InputReviews[ri]
				idx := intern(runtimeSemanticRecipeDeclaration{
					ScopeRequirements:     ir.ScopeRequirements,
					ProofResponsibilities: slices.Clone(ir.ProofResponsibilities),
				})
				if idx != nil {
					ir.RecipeDeclRef = idx
					ir.ScopeRequirements = ""
					ir.ProofResponsibilities = nil
				}
			}
		}
		if ob.OwnerFactAcquisition != nil && ob.OwnerFactAcquisition.ProspectiveTargetConstraint != nil {
			for ai := range ob.OwnerFactAcquisition.ProspectiveTargetConstraint.ValidationProofPreparations {
				internAttestation(&ob.OwnerFactAcquisition.ProspectiveTargetConstraint.ValidationProofPreparations[ai])
			}
		}
	}
	if len(decls) > 0 {
		m.RecipeDeclarations = decls
	}
}

func expandSemanticRecipeDeclarations(m *runtimeSemanticManifestProjection) error {
	if m == nil {
		return nil
	}
	decls := m.RecipeDeclarations
	used := make([]bool, len(decls))
	expandAttestation := func(a *runtimeSemanticNativeCheckAttestationProjection) error {
		if a == nil || a.RecipeDeclRef == nil {
			return nil
		}
		idx := *a.RecipeDeclRef
		if idx < 0 || idx >= len(decls) {
			return fmt.Errorf("semantic recipe declaration ref %d out of range", idx)
		}
		if a.ContentRequirements != "" || a.ExecutionEnvironment != nil || len(a.ProofResponsibilities) != 0 {
			return fmt.Errorf("semantic recipe declaration ref %d mixes inline fields", idx)
		}
		d := decls[idx]
		if d.ScopeRequirements != "" {
			return fmt.Errorf("semantic attestation recipe declaration ref %d carries scopeRequirements", idx)
		}
		a.ContentRequirements = d.ContentRequirements
		a.ExecutionEnvironment = d.ExecutionEnvironment.Clone()
		a.ProofResponsibilities = slices.Clone(d.ProofResponsibilities)
		a.RecipeDeclRef = nil
		used[idx] = true
		return nil
	}
	for pi := range m.ProofObligations {
		ob := &m.ProofObligations[pi]
		if ob.ValidationProofRequirement != nil {
			for ai := range ob.ValidationProofRequirement.OwnerNativeCheckAttestations {
				if err := expandAttestation(&ob.ValidationProofRequirement.OwnerNativeCheckAttestations[ai]); err != nil {
					return err
				}
			}
			for ri := range ob.ValidationProofRequirement.InputReviews {
				ir := &ob.ValidationProofRequirement.InputReviews[ri]
				if ir.RecipeDeclRef == nil {
					continue
				}
				idx := *ir.RecipeDeclRef
				if idx < 0 || idx >= len(decls) {
					return fmt.Errorf("semantic input review recipe declaration ref %d out of range", idx)
				}
				if ir.ScopeRequirements != "" || len(ir.ProofResponsibilities) != 0 {
					return fmt.Errorf("semantic input review recipe declaration ref %d mixes inline fields", idx)
				}
				d := decls[idx]
				if d.ContentRequirements != "" || d.ExecutionEnvironment != nil {
					return fmt.Errorf("semantic input review recipe declaration ref %d carries attestation fields", idx)
				}
				ir.ScopeRequirements = d.ScopeRequirements
				ir.ProofResponsibilities = slices.Clone(d.ProofResponsibilities)
				ir.RecipeDeclRef = nil
				used[idx] = true
			}
		}
		if ob.OwnerFactAcquisition != nil && ob.OwnerFactAcquisition.ProspectiveTargetConstraint != nil {
			for ai := range ob.OwnerFactAcquisition.ProspectiveTargetConstraint.ValidationProofPreparations {
				if err := expandAttestation(&ob.OwnerFactAcquisition.ProspectiveTargetConstraint.ValidationProofPreparations[ai]); err != nil {
					return err
				}
			}
		}
	}
	for i, u := range used {
		if !u {
			return fmt.Errorf("unused semantic recipe declaration entry %d", i)
		}
	}
	m.RecipeDeclarations = nil
	return nil
}

// runtimeContractCatalog is the single unified, owner-neutral C0 contract
// shared byte-for-byte across semantic_plan and operations/assessment requests.
// All static submode instructions live here under explicit [RULE:...] labels so
// C3.semantic-authority.outputInstruction stays a tiny rule selector.
func runtimeContractCatalog() string {
	return strings.Join([]string{
		"=== WORKORCH UNIFIED RUNTIME CONTRACT (C0) ===",
		"Common rule: Return exactly one complete compact JSON object and finish it in this response. Emit only schema fields authorized by the strict output schema (text.format) and C3 authority; never add prose, preface, suffix, markdown fences, unknown fields, or repeated Goal, DoD, manifest, authority, or input context. Never copy JSON Schema keywords (additionalProperties, properties, required, type, anyOf, allOf, items, $schema) as output JSON keys. Required fields must never be null.",
		"C3.runtime-shared-files holds the stability-tiered unique file inventory shared across stages via exact local references. Unmodified Run files come first; Run-modified files follow in first-modification order. Expand references losslessly before reasoning.",
		"C3.semantic-authority.outputInstruction lists the active [RULE:...] tags for semantic_plan requests; obey every listed tag together with C3.manifest and the strict output schema.",
		"[RULE:semantic_common] " + runtimeSemanticPlanContractCatalogBody(),
		"[RULE:normal_coverage_order_nulls]" + runtimeRuleNormalCoverageOrderNulls,
		"[RULE:normal_proof_batch_nulls]" + runtimeRuleNormalProofBatchNulls,
		"[RULE:coverage_order] " + runtimeRuleCoverageOrder,
		"[RULE:purpose_choice] " + runtimeRulePurposeChoice,
		"[RULE:purpose_input_revision] " + runtimeRulePurposeInputRevision,
		"[RULE:proof_batch] " + runtimeRuleProofBatch,
		"[RULE:proof_batch_unbatched] " + runtimeRuleProofBatchUnbatched,
		"[RULE:proof_implementation_work] " + runtimeRuleProofImplementationWork,
		"[RULE:failure_input_review] " + runtimeRuleFailureInputReview,
		"[RULE:acquisition]" + semanticAcquisitionInstruction,
		"[RULE:validation_failure_repair] " + runtimeRuleValidationFailureRepair,
		"[RULE:implementation_requirement_reviews]" + runtimeRuleImplementationRequirementReviews,
		"[RULE:work_context_coverage]" + runtimeRuleWorkContextCoverage,
		"[RULE:work_context_proof]" + runtimeRuleWorkContextProof,
		"[RULE:shared_work_refs]" + semanticSharedWorkInstruction,
		"[RULE:input_review_diagnostic_sources]" + runtimeRuleInputReviewDiagnosticSources,
		"[RULE:input_review_execution_plan]" + runtimeRuleInputReviewExecutionPlan,
		"[RULE:input_review_recipe]" + runtimeRuleInputReviewRecipe,
		"[RULE:input_review_semantics]" + runtimeRuleInputReviewSemantics,
		"[RULE:input_review_obligations_common]" + runtimeRuleInputReviewObligationsCommon,
		"[RULE:input_review_obligations_lineage]" + runtimeRuleInputReviewObligationsLineage,
		"[RULE:input_review_obligations_required_val]" + runtimeRuleInputReviewObligationsRequiredVal,
		"[RULE:input_review_obligations_optional_val]" + runtimeRuleInputReviewObligationsOptionalVal,
		"[RULE:input_review_obligations_no_lineage]" + runtimeRuleInputReviewObligationsNoLineage,
		"[RULE:input_review_obligations_exec_rules]" + runtimeRuleInputReviewObligationsExecRules,
		"[RULE:input_review_obligations_deferred]" + runtimeRuleInputReviewObligationsDeferred,
		"[RULE:input_review_obligations_ack]" + runtimeRuleInputReviewObligationsAck,
		"[RULE:input_review_obligations_result_index]" + runtimeRuleInputReviewObligationsResultIndex,
		"[RULE:input_review_obligations_owner_receipt]" + runtimeRuleInputReviewObligationsOwnerReceipt,
		"[RULE:input_review_obligations_owner_snapshot]" + runtimeRuleInputReviewObligationsOwnerSnapshot,
		"[RULE:input_review_obligations_tail]" + runtimeRuleInputReviewObligationsTail,
		"[RULE:input_review_body]" + runtimeRuleInputReviewBody,
		"[RULE:definition_assessment_responsibility]" + runtimeDefinitionAssessmentResponsibility,
		"[RULE:change_review] " + runtimeChangeReviewReferenceRule + runtimeChangeReviewCoreResponsibility,
		"[RULE:semantic_schema_note] Document schemaVersion const is \"" + runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent + "\". Strict output JSON Schema is carried by the transport text.format; dynamic batchId, batchSequence, batchCoverageWorkItemIds, allowedOwnerModuleIds, allowedOperationKinds, allowedTargetPolicies, and requiredCheckRefs are sealed in C3.semantic-authority.manifest.",
		"=== OPERATIONS / ASSESSMENT CONTRACT ===",
		runtimeCandidateContractCatalogCurrent(),
		"[RULE:operations_schema_note] Strict output JSON Schema is carried by the transport text.format; exact wireRules, requiredOperationSequence, operationContracts, allowedTargetRefs, forbiddenTopLevelFields, and manifestHash/wireContractHash are sealed in C3.runtime-authority.outputContract. For multi-item validation inputs, emit separate named subchecks or distinct per-item failure reports instead of collapsing unrelated items into a single aggregated fatal message.",
	}, "\n")
}
