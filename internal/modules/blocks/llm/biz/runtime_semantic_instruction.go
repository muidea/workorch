package llm

import (
	"bytes"
	"encoding/json"
	"io"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// compactSemanticPlanPromptSchema removes prose-only JSON Schema metadata from
// the provider prompt. The full schema remains sealed in ProviderRequest.Schema
// and is still used by the local decoder/evaluator; only the redundant prompt
// projection is compacted.
func compactSemanticPlanPromptSchema(raw []byte) []byte {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return raw
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return raw
	}
	value = visitPromptSchema(value, func(node map[string]any) any {
		for _, key := range []string{"description", "title", "$comment", "examples"} {
			delete(node, key)
		}
		return node
	})
	encoded, err := json.Marshal(value)
	if err != nil {
		return raw
	}
	if shared, err := compactRuntimePromptSchema(encoded); err == nil {
		return shared
	}
	return encoded
}

func runtimeSemanticPlanContractCatalog() string {
	return "Return exactly one complete compact JSON object and finish it in this response. Emit only schema fields; never add prose, a preface or suffix, markdown fences, unknown fields, unrequested proposals, or repeated Goal, DoD, manifest, authority, or input context. Required fields must never be null; for inapplicable optional or other-branch schema fields use null. You propose a bounded semantic proof plan for a sealed WorkOrch definition. The proposal is not authority and has no side effects. Use only the owner modules, operation kinds, variants, target policies, evidence kinds, declarations, and selectable identities supplied in C3. Echo each proofObligation.declarationRef exactly; it is sealed per CWI and is never your choice. Input-review checks may nominate dependencyTargetRefs when missing or conflicting delivery dependencies prevent the original proof. These exact semantic references are separate from inputTargetRefs (the actually reviewed files); they confer no existence, permission or effect facts. Preserve every original conjunctive obligation and use conclusion=conflict for unresolved dependencies. A validationProofRequirement fixes its requiredCheckRefs; when its validationRecipeId is non-empty that recipe is also fixed, otherwise select only a recipe that the same ownerCatalog publishes as ready/direct for the exact requirement. RequiredCheckRefs are owner-verified receipt requirements and must never be emitted or replaced as proposal fields. A RequiredOwnerFacts declaration in C2 is a postcondition, not a current owner fact: only a matching selectable identity in the same owner's C3 catalog establishes current availability, and you must not invent or claim that fact. Operation kind, variant and target policy must belong to the same ownerCatalog fact; prospective/create-only authority cannot be used for an existing owner target. Each proposal is one independently feasible proof and has exactly one evidence kind. Group proofs by coverageWorkItemId: return one proof for every required evidence kind of each coverage item, with no extra CWI or duplicate evidence kind. Validation evidence is receipt-backed and may use only mcp/tool_call or validation/managed_session with a validationRecipeId published by that same ownerCatalog; each published recipe is already owner-attested, input-bound and non-durable. File/read, file/write, shell/command, git/write, and patch/apply are never validation proof operations. If the sealed Definition cannot be represented as a complete all-of proof plan because it implies alternatives, omits a prerequisite, or remains semantically ambiguous, return only the schema's definition_clarification_required factual document with the exact current planStep, an allowed gapKind, manifest-authorized offendingItemRefs, and a short safe diagnosticMessage. For gapKind=undeclared_prerequisite, also return one or more prerequisiteClaims with exact coverageWorkItemId, ownerModuleId, factKind and operationKind values covering every offending CWI; never call a requirement undeclared when the same exact RequiredOwnerFacts entry already exists in C2, including when C3 shows it currently selectable or carries ownerFactAcquisition. That factual document must not propose a relation, action, ticket, target state, or replacement. Never emit operation execution, runtime action, coverage state or credit, terminal/retry/governance decisions, receipts, or owner observations. Implementation-work rule: C3 implementationPurpose with purposeChoiceOnly=true asks only for a semantic purpose proposal in the existing coverage_order document. Emit the single implementationPurpose schema field as implementation_effect only when effectAvailable=true, or terminal_proof, or the schema-allowed factual implementation_stalled / implementation_inconclusive observations; when inputRevision is present terminal_proof is forbidden, using its complete original input and original conflict findings or owner structural diagnostic to propose a criterion-preserving correction of the input or its delivery dependencies within the ordinary work policy and scope; none of these values grants effects, terminal credit, or a Runtime action. The exact policy, scope, exclusions and remaining ordinal are volatile C3 constraints, never inferred from file names or terminal recipe availability. For evidencePurpose=implementation_work in a proof batch, implementationWork replaces only the current proof proposal vocabulary: use its immutable policy, exact owner scope and excludedTargetRefs, propose bounded unique targets and state_change/workspace_durable proofs, and never also propose terminal validation evidence or a validationRecipeId/input review for that work. Its terminalRequiredEvidenceKinds and original Goal/DoD remain unchanged obligations for later independently reviewed terminal proof. Multiple distinct work targets may contribute to the same original CWI; do not split that CWI, claim work completion, edit protected validation inputs outside an explicitly supplied inputRevision, bypass exact validation repair, or select targets outside the complete policy/scope intersection."
}

func runtimeSemanticBaseOutputInstructionWithoutWorkContent(context runtimecontract.RuntimeSemanticPlanRequestContext, manifest runtimecontract.RuntimeSemanticPlanManifest) string {
	if manifest.FailureInputReview != nil && context.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch {
		return "Return exactly one complete semantic_plan proof-batch document matching the supplied schema and original complete Definition obligation. This transaction independently re-reviews the exact failureInputReviewSubjectHash input against its unchanged original criteria in light of executionFeedback, the owner's declared review scopeRequirements, and executionPlan. Preserve the original recipe, all checks, diagnostic sources and all-of obligations. Report proposals[i].validationInputReview (inside the proposal item, never at the top-level document root) consistent only when the input semantics and execution assumptions preserve the original criteria; report conflict for an actual contradiction in the inputs or when executionFeedback establishes that the input failed in its own initialization, path/workspace discovery, or invocation assumptions incompatible with the owner's declared execution environment before exercising target delivery behavior (for example behavior_unobserved with independent failure reproduction inside input setup), or inconclusive only for genuinely missing semantic facts. A failed assertion does not by itself prove which resource is defective, and genuine delivery failures or legitimate missing delivery remain ordinary validation failures that must never be marked conflict to weaken or drop original criteria. executionFeedback.validation.failedSourceInputs supplies complete affected adjacent input bodies observed by the execution owner; inspect these together with the unchanged current subject and original criteria, without rejudging unrelated historical inputs. Missing or incomplete applicable bodies cannot be treated as consistency or repair authority. diagnosticComparisons describe separate source-bound executions: not_reproduced or changed_assertions never replace the original failed checks, prove attribution, or grant acceptance; use them as factual execution context only. Do not claim execution success, repair authority, waiver or acceptance credit. Do not restate the previous review verdict. Propose only original proof declarations; no operations or changes to criteria, permissions or budgets."
	}

	for _, obligation := range manifest.ProofObligations {
		work := obligation.ImplementationWork
		if work == nil {
			continue
		}
		if context.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder && work.PurposeChoiceOnly {
			if work.Scope.Request.InputRevision != nil {
				return runtimeDefinitionAssessmentResponsibility + "Return one complete semantic_plan JSON object with planStep=coverage_order, the complete coverageOrder, proposals=[], and an implementationPurpose allowed by the exact schema. Propose implementation_effect only while effectAvailable=true; repeated-state exhaustion or inconclusive review must use its factual observation branch, without effects. The exact C3 inputRevision retains the original input, immutable requirement, original owner Recipe and either the original conflict report or typed owner structural observation. Recipe.TimeoutMillis is the declared total operation limit shared by preparation, all required stages and cleanup; 0 means owner default, never unlimited or the maximum permitted value, and a parent deadline may be earlier. Do not skip stages, shorten required observations or change the recipe to fit. Respect ExecutionPlan.ExecutionEnvironment in inputRevision.binding.inputReview when present: do not require host-restricted isolation mechanisms such as restricted unprivileged user namespaces; satisfy the original all-of verification criteria within the owner's declared execution environment without weakening criteria. If an existing test or probe swallows subprocess stdout/stderr and emits only a generic exit status, a bounded criterion-preserving implementation_effect that surfaces full diagnostic output without weakening assertions is permitted before concluding implementation_inconclusive. When proposing implementation_effect, select a real bounded criterion-preserving change resolving the original findings: revise the authorized input or create/correct required delivery dependencies under the ordinary sealed policy and owner scope. inputRevision.InputTargetRefs additionally opens those protected inputs; it does not confine delivery work to them. Existing/prospective delivery targets retain ordinary authorization, feasibility and receipts, while any protected-input edit retains its exact reviewed preimage and owner structure checks. A missing delivery file is an implementation gap, not by itself an inconclusive observation or a Definition ambiguity. Unchanged re-review is not an allowed purpose. Use the original owner review scope and Recipe for future observation methods; current edit targets do not define execution permissions. Stalled/inconclusive observations select no modification. This proposal grants no effect or validation credit. Use only the sealed Profile and exact owner scope. Emit no operation, Runtime decision, new criterion, receipt or authority. Input revision observations are not semantic reviews or validation failures."
			}
			return "Return exactly one complete compact semantic_plan JSON object with planStep=coverage_order, the complete coverageOrder, proposals=[], and the single schema-required implementationPurpose field. Select only a value allowed by this exact schema: implementation_effect requires C3 implementationPurpose.effectAvailable=true; terminal_proof only requests the original terminal-proof transaction and does not claim completion. Use the complete C3 implementationPurpose policy and scope to judge a bounded implementation proposal, without guessing targets or validation availability. Emit no operation, target proposal, recipe, feasibility, runtime action, credit, terminal decision, retry, governance, ticket, or receipt. A genuine Definition gap uses only the existing definition_clarification_required schema branch and never borrows implementation purpose authority."
		}
		if context.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch && !work.PurposeChoiceOnly {
			return "Return exactly one complete compact semantic_plan JSON object with planStep=proof_batch, exact batch identity, and proposals only for the original supplied CWI. Its evidencePurpose=implementation_work and implementationWork define the sole current vocabulary: return one or more independently feasible, bounded unique-target proposals within policy.allowedOperations, policy.allowedTargetPolicies and the complete exact owner scope. Profile targetSelectorRef identifies the observed work scope only; target.ownerSelectorRefs uses only the same operation/variant ownerCatalog selector vocabulary. Existing targets must be explicit ownerScopeTargetRefs or exactTargetRefs, and prospective targets require the native selector plus all sealed constraints. The observed existing target list is not a whitelist for prospective creation: absent resources may be proposed under the separate prospective branch, and creation and existing-target modification may coexist within the collective target limit; preserve the full mandatory prospective all-of constraints when applicable. Echo declarationRef exactly, require requiredEvidenceKinds=[\"state_change\"] ; effect scope is derived internally from owner facts and must not be emitted, and exclude every excludedTargetRefs entry. If inputRevision is present, preserve its complete original findings and resolve their input or delivery dependencies within this same ordinary policy/scope: only its InputTargetRefs gain extra protected-input edit permission; other permitted existing/prospective delivery targets retain ordinary owner duties. Do not return a validationRecipeId, validation input review, terminal proof, coverageOrder, new CWI, operation execution, credit, completion, Runtime action, ticket, retry or receipt. Original Goal/DoD and terminalRequiredEvidenceKinds remain unchanged for later independent terminal proof; working effects grant zero terminal evidence or coverage credit. A genuine Definition gap uses only the existing exact-batch clarification schema branch."
		}
	}
	repairInstruction := ""
	if runtimeSemanticRequestHasValidationFailureRepair(context, manifest) {
		repairInstruction = " Specialized validation-failure repair rule: when evidencePurpose=validation_failure_repair and validationFailureRepair is present, return exactly one proposal with ownerModuleId=repairOwnerModuleId, operationKind selected from repairOperationKinds, target.policy=repairTargetPolicy, target.ownerSelectorRefs=[repairOperationTargetSelectorRef], target.prospectiveConstraintRefs=repairConstraintRefs, declarationRef=convergenceId, and requiredEvidenceKinds=[\"state_change\"]. Select a non-empty bounded target.prospectiveTargetRefs set within repairDeclarationTargetSelectorCandidateRefs when that set is present. Treat triggerDiagnosticClass and failureSignature as the exact repair purpose: every proposed target must contribute to resolving that typed failure, and an unrelated artifact is invalid. The proposal is non-authoritative: the File owner must evaluate the complete all-of target set, and only an SM-2 private event may seal it before dispatch. requireFreshValidation=true means the repair grants no terminal validation evidence or coverage credit."
	}
	if context.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
		return "Return exactly one complete compact semantic_plan JSON object with planStep=coverage_order, a complete coverageOrder, and proposals=[], and finish it in this response. Emit every schema-required field and only schema fields; do not add prose, preface, suffix, markdown fences, unknown fields, or repeated Goal, DoD, manifest, authority, or input context. If and only if a complete all-of order cannot be stated because the sealed Definition implies alternatives, truly omits a prerequisite, or is semantically ambiguous, return the definition_clarification_required schema branch instead. For an undeclared prerequisite, include exact typed prerequisiteClaims as required by the schema; an existing exact C2 owner-fact declaration is not undeclared. The proposals field must be present and empty; do not return any proposal item or any operation, target, recipe, feasibility, action, credit, terminal, retry, governance, ticket, or receipt field."
	}
	if context.BatchID != "" {
		return "Return exactly one complete compact semantic_plan JSON object with planStep=proof_batch and proposals only for the supplied batch coverage IDs, and finish it in this response. Emit only schema fields; do not add prose, preface, suffix, markdown fences, unknown fields, unrequested proposals, or repeated Goal, DoD, manifest, authority, or input context. Echo the sealed batch identity exactly. A proofObligation with evidencePurpose=definition_proof must have one proof for every terminalRequiredEvidenceKinds value, and each proposal has exactly one requiredEvidenceKinds value. When a proposal uses target.policy=prospective_owner_target and its proofObligation carries declarationProspectiveTargetAllOfConstraintRefs, target.prospectiveConstraintRefs must equal that complete mandatory set; never choose a subset or alternative." + runtimeSemanticAcquisitionInstruction(context, manifest) + " Match every operation kind, variant and target policy to the referenced ownerCatalog fact; never apply a prospective/create-only operation fact to a target already listed by the owner catalog. For terminal validation evidence use only mcp/tool_call or validation/managed_session and select a validationRecipeId published by the same ownerCatalog; an unpublished prerequisite-required identity is never terminal validation proof. Never use file/read, file/write, shell/command, git/write, or patch/apply as terminal validation evidence. If and only if the supplied batch cannot form a complete all-of proof plan because the sealed Definition implies alternatives, truly has no declared prerequisite, or is semantically ambiguous, return the definition_clarification_required schema branch with the exact batch identity instead. An undeclared-prerequisite branch must include exact typed prerequisiteClaims; any matching C2 owner-fact declaration makes that claim invalid, including when C3 shows a selectable ownerCatalog fact or ownerFactAcquisition. Do not return coverageOrder, add or omit batch coverage, claim coverage outside the batch, or invent a ticket/action." + repairInstruction
	}
	return "Return exactly one complete compact semantic_plan JSON object and finish it in this response. Emit only schema fields; do not add prose, preface, suffix, markdown fences, unknown fields, unrequested proposals, and do not repeat the Goal, DoD, manifest, authority, or input context. For every manifest coverage item with evidencePurpose=definition_proof, return one bounded proof declaration for each terminalRequiredEvidenceKinds value. Each proposal has exactly one requiredEvidenceKinds value." + runtimeSemanticAcquisitionInstruction(context, manifest) + " For inapplicable optional or other-branch schema fields use null (or omit when not required by strict wire schema); never set required fields to null. Match operationKind, operationVariantId and target.policy to one ownerCatalog operation fact; an exact or existing target must use a kind/variant whose allowedTargetPolicies includes that policy, while a prospective policy is only for absent owner-authorized targets. A terminal validation evidence proof must use only operationKind=mcp/tool_call or operationKind=validation/managed_session and a validationRecipeId published by the same ownerCatalog. File/read, file/write, shell/command, git/write, and patch/apply cannot claim terminal validation evidence. Do not return operations, runtime actions, coverage credit, terminal state, retry policy, governance tickets, receipts, or owner results." + repairInstruction
}

func runtimeSemanticRequestHasValidationFailureRepair(context runtimecontract.RuntimeSemanticPlanRequestContext, manifest runtimecontract.RuntimeSemanticPlanManifest) bool {
	if context.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
		return false
	}
	visible := make(map[string]struct{}, len(context.BatchCoverageWorkItemIDs))
	for _, coverageID := range context.BatchCoverageWorkItemIDs {
		visible[string(coverageID)] = struct{}{}
	}
	for _, obligation := range manifest.Normalized().ProofObligations {
		if len(visible) != 0 {
			if _, found := visible[string(obligation.CoverageWorkItemID)]; !found {
				continue
			}
		}
		if obligation.ValidationFailureRepair != nil {
			return true
		}
	}
	return false
}

func runtimeSemanticBatchSequence(context runtimecontract.RuntimeSemanticPlanRequestContext) *int {
	if context.PlanStep != runtimecontract.RuntimeSemanticPlanStepProofBatch || context.BatchID == "" {
		return nil
	}
	value := context.BatchSequence
	return &value
}

func runtimeSemanticBaseOutputInstruction(context runtimecontract.RuntimeSemanticPlanRequestContext, manifest runtimecontract.RuntimeSemanticPlanManifest) string {
	base := runtimeSemanticBaseOutputInstructionWithoutWorkContent(context, manifest)
	for _, obligation := range manifest.ProofObligations {
		if work := obligation.ImplementationWork; work != nil && work.PurposeChoiceOnly && runtimecontract.RuntimeSemanticPurposeChoice(manifest, context.PlanStep) {
			base += " The implementation work contract requires implementationIntent.requirementReviews in original coverageItem.sourceObligationChecks order (use each exact checkRef; if absent use the original declarationRef). Review every original requirement exactly once against current content, with only requirementRef and workRequired; the shared remainingWork/reason explains the selected gaps without repeating source text. For implementation_effect, selectedRequirementRefs must be a nonempty unique subset of workRequired originals and remainingWork describes a coherent bounded work unit addressing those gaps and their required dependencies. For terminal_proof, selectedRequirementRefs must be empty; report actual gaps truthfully. This requests the original independent all-of validation, not a readiness declaration: it may expose a stage failure for the existing repair/fresh-validation path before all semantic gaps disappear. Never propose weaker or partial acceptance checks. There is no cumulative work-round limit. Ordinal is audit lineage only. When the owner-derived repeatedWorkStates guard makes effectAvailable=false and original work remains, report implementation_stalled with truthful workRequired values and no selectedRequirementRefs. When content does not establish a semantic judgment, report implementation_inconclusive with no effect selection and a typed uncertainty: semantic_information_missing for unavailable semantic information, or target_scope_unavailable with exact targetRefs for a scope limitation. When implementationPurpose.information carries Decision-owner factual resolutions for this CWI, incorporate those bounded facts into the semantic judgment without modifying original Goal/DoD criteria, permissions, or budgets. Existing scope.targetRefs are observed existing members, never a create allowlist. Prospective targets may be proposed under the declared policy and all-of constraints, subject to independent owner feasibility. Do not report eligible dependencies as scope-unavailable; select implementation_effect with dependencyTargetRefs for the bounded dependency work. The following proof batch must include every selected dependency. dependencyTasks index exact rejected check dependencies and their current owner membership/policy eligibility; these are proposal options, not permission or acceptance credit; never invent a Definition ambiguity merely because the repeated-state guard is exhausted. When C3 implementationPurpose.previousRound is present, previousRoundReview is mandatory and contains only outcome/reason; its dispatch and receipt identities are derived locally from this frozen input: compare its exact accepted intent and affected before-content with fresh current after-content and trusted receipts; report addressed, partial, diverged or inconclusive with a reason. A changed receipt alone is not addressed. Partial/diverged original requirements must remain workRequired. The next selectedRequirementRefs may address another original gap or dependency; unselected gaps are retained and confer no completion credit. These are semantic proposals, never validation outcomes or completion credit. Do not equate an edit receipt with a satisfied original requirement."
		}
	}
	if context.WorkContext == nil {
		return base
	}
	if context.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
		if !runtimecontract.RuntimeSemanticPurposeChoice(manifest, context.PlanStep) {
			return base
		}
		return base + " C4 workContext contains exact current resource bytes and complete trusted prior rounds for this CWI. Compare actual contents against the original C1 Goal/DoD and C3 declaration. Return the schema-required implementationIntent without declarationRef/contentHash echoes; these are derived locally from the one frozen work source. Provide a minimal remainingWork statement and reason for this purpose. Necessary successive changes to the same target may continue the same bounded unmet original requirement; unchanged content is not implementation progress. Do not repeatedly polish a subset while ignoring missing original requirements or required new resources. Request terminal_proof when ready for independent checking; this never asserts completion or validation success."
	}
	return base + " Use C4 workContext exact current contents, trusted prior rounds and original purpose intent only for the current proof vocabulary and its required dependencies. File hashes and earlier modifications alone never prove semantic completeness."
}

func runtimeSemanticAcquisitionInstruction(context runtimecontract.RuntimeSemanticPlanRequestContext, manifest runtimecontract.RuntimeSemanticPlanManifest) string {
	if context.PlanStep == runtimecontract.RuntimeSemanticPlanStepCoverageOrder {
		return ""
	}
	visible := map[string]bool{}
	for _, id := range context.BatchCoverageWorkItemIDs {
		visible[string(id)] = true
	}
	for _, obligation := range manifest.ProofObligations {
		if len(visible) > 0 && !visible[string(obligation.CoverageWorkItemID)] {
			continue
		}
		if obligation.OwnerFactAcquisition != nil {
			return semanticAcquisitionInstruction
		}
	}
	return ""
}

const semanticAcquisitionInstruction = " Specialized current-prerequisite rule: when evidencePurpose=owner_fact_acquisition and ownerFactAcquisition is present, currentRequiredEvidenceKinds and that object define the exact current acquisition proof for this generation and replace the terminal-evidence proposal rule for that CWI. Return exactly one proposal with ownerModuleId=acquisitionOwnerModuleId, operationKind=acquisitionOperationKind, operationVariantId=acquisitionOperationVariantId when present, target.policy=acquisitionTargetPolicy, target.ownerSelectorRefs=[acquisitionTargetSelectorRef], target.prospectiveConstraintRefs=acquisitionConstraintRefs when required, a non-empty bounded target.prospectiveTargetRefs set selected within the declaration selector constraints and declarationTargetSelectorCandidateRefs when that bounded set is present, and requiredEvidenceKinds=[\"state_change\"]. When prospectiveTargetConstraint is present, every allOf target clause must be covered by the proposed set; do not invent an alternative, weaken a predicate, or derive a target from an owner message. The proposed prospectiveTargetRefs are not Definition authority: the required fact owners must evaluate that exact proposal and only an SM-2 CoverageEvidenceBinding may seal it as Runtime authority before dispatch. The final validation surface and validationRecipeId are expected to be unavailable until that acquisition is executed and its required owner is reobserved; do not return gapKind=undeclared_prerequisite solely because either is not currently selectable. The acquisition proposal proves only the prerequisite state change: terminalEvidenceCredit=false, so it does not grant terminal validation evidence or coverage credit, and you must not also propose the terminal validation proof in this generation."
