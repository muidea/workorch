package workorchruntimecontract

import (
	"fmt"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

func runtimeImplementationIntentViolation(
	cwiID common.CoverageWorkItemID,
	path string,
	rule RuntimeSemanticConstraintRule,
	actual string,
	required, allowed []string,
	cause error,
) error {
	return &RuntimeSemanticProposalViolationError{
		ViolationFact: RuntimeSemanticContractViolation{
			Kind:               RuntimeSemanticContractViolationImplementationIntent,
			CoverageWorkItemID: cwiID,
			Path:               path,
			Rule:               rule,
			Actual:             actual,
			Required:           append([]string(nil), required...),
			Allowed:            append([]string(nil), allowed...),
		},
		Cause: cause,
	}
}

func allowedImplementationPurposes(w *RuntimeSemanticImplementationWork) []string {
	if w == nil {
		return nil
	}
	allowed := make([]string, 0, 3)
	if w.EffectAvailable {
		allowed = append(allowed, string(RuntimeImplementationWorkPurposeEffect))
	} else if w.RepeatedStateExhausted() {
		allowed = append(allowed, string(RuntimeImplementationWorkPurposeStalled))
	}
	if w.Scope.Request.InputRevision == nil {
		allowed = append(allowed, string(RuntimeImplementationWorkPurposeTerminal))
	}
	allowed = append(allowed, string(RuntimeImplementationWorkPurposeInconclusive))
	return allowed
}

// A review is a model proposal against an original source, never readiness or
// completion credit. Owners verify exact set coverage and purpose consistency.
type RuntimeImplementationRequirementReview struct {
	RequirementRef string `json:"requirementRef"`
	WorkRequired   bool   `json:"workRequired"`
}

// RuntimeImplementationRequirementRefs uses only sealed original identities.
// A declaration without finer source checks remains one indivisible obligation.
func RuntimeImplementationRequirementRefs(m RuntimeSemanticPlanManifest, w RuntimeSemanticImplementationWork, declaration string) []string {
	for _, item := range m.CoverageItems {
		if item.ID != w.Scope.Request.CoverageWorkItemID {
			continue
		}
		if len(item.SourceObligationChecks) != 0 {
			refs := make([]string, len(item.SourceObligationChecks))
			for n, check := range item.SourceObligationChecks {
				refs[n] = check.CheckRef
			}
			return refs
		}
	}
	return []string{declaration}
}

func validateRuntimeImplementationProgress(d RuntimeSemanticPlanDocument, m RuntimeSemanticPlanManifest, w *RuntimeSemanticImplementationWork, declaration string) error {
	i := d.ImplementationIntent
	if w == nil {
		if i != nil && (len(i.RequirementReviews) != 0 || len(i.SelectedRequirementRefs) != 0) {
			return &RuntimeCandidatePayloadDiagnostic{Path: "$.implementationIntent", Actual: "unexpected_implementation_intent", Cause: fmt.Errorf("implementation progress requires an implementation work scope")}
		}
		return nil
	}
	cwiID := w.Scope.Request.CoverageWorkItemID
	if w.Scope.Content == nil || i == nil {
		return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent", RuntimeSemanticConstraintRequired, "missing_implementation_intent", []string{"remainingWork", "reason", "requirementReviews"}, nil, fmt.Errorf("implementation progress requires exact current content"))
	}
	if err := validateImplementationResourceClaims(d, w); err != nil {
		return err
	}
	refs := RuntimeImplementationRequirementRefs(m, *w, declaration)
	if len(i.RequirementReviews) != len(refs) {
		return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.requirementReviews", RuntimeSemanticConstraintRequired, fmt.Sprintf("count_%d", len(i.RequirementReviews)), refs, nil, fmt.Errorf("implementation progress requires every original requirement exactly once"))
	}
	gaps := make(map[string]bool, len(refs))
	gapRefs := make([]string, 0, len(refs))
	for n, review := range i.RequirementReviews {
		if review.RequirementRef != refs[n] {
			return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.requirementReviews", RuntimeSemanticConstraintRequired, review.RequirementRef, refs, nil, fmt.Errorf("implementation progress has missing, reordered or foreign original requirement"))
		}
		if review.WorkRequired {
			gaps[review.RequirementRef] = true
			gapRefs = append(gapRefs, review.RequirementRef)
		}
	}
	if i.PreviousRoundReview != nil && i.PreviousRoundReview.Outcome == "inconclusive" && d.ImplementationPurpose != RuntimeImplementationWorkPurposeInconclusive {
		return runtimeImplementationIntentViolation(cwiID, "$.implementationPurpose", RuntimeSemanticConstraintAllowedValue, string(d.ImplementationPurpose), nil, []string{string(RuntimeImplementationWorkPurposeInconclusive)}, fmt.Errorf("inconclusive previous work requires an explicit inconclusive observation"))
	}
	if d.ImplementationPurpose == RuntimeImplementationWorkPurposeTerminal {
		// Requesting the original independent proof is not a claim of readiness.
		// A stage may expose a real validation failure before all semantic gaps
		// have disappeared. The original all-of checks, assessment and repair
		// still decide credit; no partial or easier proof is introduced here.
		if len(i.SelectedRequirementRefs) != 0 {
			return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.selectedRequirementRefs", RuntimeSemanticConstraintAllowedValue, strings.Join(i.SelectedRequirementRefs, ","), nil, nil, fmt.Errorf("independent proof purpose cannot select implementation effects"))
		}
		return nil
	}
	if d.ImplementationPurpose == RuntimeImplementationWorkPurposeStalled {
		if w.EffectAvailable || !w.RepeatedStateExhausted() {
			return runtimeImplementationIntentViolation(cwiID, "$.implementationPurpose", RuntimeSemanticConstraintAllowedValue, string(d.ImplementationPurpose), nil, allowedImplementationPurposes(w), fmt.Errorf("stalled observation requires repeated resource state and original gaps without effect selection"))
		}
		if len(gaps) == 0 {
			return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.requirementReviews", RuntimeSemanticConstraintRelational, "no_work_required", []string{"at least one workRequired=true"}, nil, fmt.Errorf("stalled observation requires repeated resource state and original gaps without effect selection"))
		}
		if len(i.SelectedRequirementRefs) != 0 {
			return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.selectedRequirementRefs", RuntimeSemanticConstraintAllowedValue, strings.Join(i.SelectedRequirementRefs, ","), nil, nil, fmt.Errorf("stalled observation requires repeated resource state and original gaps without effect selection"))
		}
		return nil
	}
	if d.ImplementationPurpose == RuntimeImplementationWorkPurposeInconclusive {
		if len(i.SelectedRequirementRefs) != 0 {
			return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.selectedRequirementRefs", RuntimeSemanticConstraintAllowedValue, strings.Join(i.SelectedRequirementRefs, ","), nil, nil, fmt.Errorf("inconclusive observation cannot select implementation effects"))
		}
		return nil
	}

	if d.ImplementationPurpose != RuntimeImplementationWorkPurposeEffect {
		actualPurpose := string(d.ImplementationPurpose)
		if actualPurpose == "" {
			actualPurpose = "missing"
		}
		return runtimeImplementationIntentViolation(cwiID, "$.implementationPurpose", RuntimeSemanticConstraintAllowedValue, actualPurpose, nil, allowedImplementationPurposes(w), fmt.Errorf("implementation effect requires an explicit effect purpose"))
	}
	if len(i.SelectedRequirementRefs) == 0 {
		required := gapRefs
		if len(required) == 0 {
			required = refs
		}
		return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.selectedRequirementRefs", RuntimeSemanticConstraintRequired, "empty", required, nil, fmt.Errorf("implementation effect requires a selected original implementation gap"))
	}
	seen := make(map[string]bool, len(i.SelectedRequirementRefs))
	for _, ref := range i.SelectedRequirementRefs {
		if !gaps[ref] || seen[ref] {
			return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.selectedRequirementRefs", RuntimeSemanticConstraintAllowedValue, ref, nil, gapRefs, fmt.Errorf("implementation selection must uniquely reference proposed original gaps"))
		}
		seen[ref] = true
	}
	return nil
}

// This grammar mirrors the deterministic owner checks. The model selects only
// semantic booleans/remaining work; exact original identities are code-derived.
func addRuntimeImplementationProgressSchema(schema, intent map[string]any, refs []string, work *RuntimeSemanticImplementationWork) {
	fields := intent["properties"].(map[string]any)
	fields["dependencyTargetRefs"] = runtimeImplementationTargetRefsSchema()
	fields["dependencyTargetRefs"].(map[string]any)["maxItems"] = work.Scope.Request.Policy.MaxTargetsPerRound
	fields["uncertainty"] = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"kind"}, "properties": map[string]any{"kind": stringEnumSchema([]string{RuntimeImplementationSemanticInformationMissing, RuntimeImplementationTargetScopeUnavailable}), "targetRefs": runtimeImplementationTargetRefsSchema()}, "allOf": []any{map[string]any{"if": map[string]any{"properties": map[string]any{"kind": map[string]any{"const": RuntimeImplementationTargetScopeUnavailable}}}, "then": map[string]any{"required": []string{"targetRefs"}, "properties": map[string]any{"targetRefs": map[string]any{"minItems": 1}}}}}}

	review := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"requirementRef", "workRequired"}, "properties": map[string]any{"requirementRef": map[string]any{"type": "string", "enum": refs}, "workRequired": map[string]any{"type": "boolean"}}}
	positions := make([]any, len(refs))
	for n, ref := range refs {
		positions[n] = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"requirementRef", "workRequired"}, "properties": map[string]any{"requirementRef": map[string]any{"const": ref}, "workRequired": map[string]any{"type": "boolean"}}}
	}
	fields["requirementReviews"] = map[string]any{"type": "array", "minItems": len(refs), "maxItems": len(refs), "items": review, "prefixItems": positions}
	fields["selectedRequirementRefs"] = map[string]any{"type": "array", "maxItems": len(refs), "uniqueItems": true, "items": map[string]any{"type": "string", "enum": refs}}
	intent["required"] = append(intent["required"].([]string), "requirementReviews")
	if work.PreviousRound != nil {
		fields["previousRoundReview"] = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"outcome", "reason"}, "properties": map[string]any{
			"outcome": map[string]any{"enum": []string{"addressed", "partial", "diverged", "inconclusive"}}, "reason": map[string]any{"type": "string", "minLength": 1, "maxLength": 2048},
		}}
		intent["required"] = append(intent["required"].([]string), "previousRoundReview")
	}
	allOf, _ := schema["allOf"].([]any)
	for _, purpose := range []RuntimeImplementationWorkPurpose{RuntimeImplementationWorkPurposeEffect, RuntimeImplementationWorkPurposeTerminal, RuntimeImplementationWorkPurposeStalled, RuntimeImplementationWorkPurposeInconclusive} {
		constraints := map[string]any{}
		if purpose != RuntimeImplementationWorkPurposeInconclusive {
			constraints["uncertainty"] = false
		}
		if purpose != RuntimeImplementationWorkPurposeEffect {
			constraints["dependencyTargetRefs"] = map[string]any{"maxItems": 0}
		}

		required := []string{"requirementReviews"}
		if purpose == RuntimeImplementationWorkPurposeInconclusive {
			required = append(required, "uncertainty")
		}
		if purpose == RuntimeImplementationWorkPurposeEffect {
			required = append(required, "selectedRequirementRefs")
			constraints["selectedRequirementRefs"] = map[string]any{"minItems": 1}
			if work.PreviousRound != nil {
				constraints["previousRoundReview"] = map[string]any{"properties": map[string]any{"outcome": map[string]any{"enum": []string{"addressed", "partial", "diverged"}}}}
			}
		} else if purpose == RuntimeImplementationWorkPurposeTerminal {
			constraints["selectedRequirementRefs"] = map[string]any{"maxItems": 0}
			if work.PreviousRound != nil {
				constraints["previousRoundReview"] = map[string]any{"properties": map[string]any{"outcome": map[string]any{"enum": []string{"addressed", "partial", "diverged"}}}}
			}
		} else {
			constraints["selectedRequirementRefs"] = map[string]any{"maxItems": 0}
			if purpose == RuntimeImplementationWorkPurposeStalled {
				if work.PreviousRound != nil {
					constraints["previousRoundReview"] = map[string]any{"properties": map[string]any{"outcome": map[string]any{"enum": []string{"addressed", "partial", "diverged"}}}}
				}
				constraints["requirementReviews"] = map[string]any{"contains": map[string]any{"required": []string{"workRequired"}, "properties": map[string]any{"workRequired": map[string]any{"const": true}}}}
			}
		}
		allOf = append(allOf, map[string]any{"if": map[string]any{"required": []string{"implementationPurpose"}, "properties": map[string]any{"implementationPurpose": map[string]any{"const": purpose}}}, "then": map[string]any{"properties": map[string]any{"implementationIntent": map[string]any{"required": required, "properties": constraints}}}})
	}
	for _, ref := range refs {
		allOf = append(allOf, map[string]any{
			"if":   map[string]any{"required": []string{"implementationIntent"}, "properties": map[string]any{"implementationIntent": map[string]any{"required": []string{"selectedRequirementRefs"}, "properties": map[string]any{"selectedRequirementRefs": map[string]any{"contains": map[string]any{"const": ref}}}}}},
			"then": map[string]any{"properties": map[string]any{"implementationIntent": map[string]any{"properties": map[string]any{"requirementReviews": map[string]any{"contains": map[string]any{"required": []string{"requirementRef", "workRequired"}, "properties": map[string]any{"requirementRef": map[string]any{"const": ref}, "workRequired": map[string]any{"const": true}}}}}}}},
		})
	}
	if work.PreviousRound != nil {
		retained := []any{}
		for _, ref := range work.PreviousRound.IntentBinding.Intent.SelectedRequirementRefs {
			retained = append(retained, map[string]any{"properties": map[string]any{"requirementReviews": map[string]any{"contains": map[string]any{"required": []string{"requirementRef", "workRequired"}, "properties": map[string]any{"requirementRef": map[string]any{"const": ref}, "workRequired": map[string]any{"const": true}}}}}})
		}
		allOf = append(allOf, map[string]any{"if": map[string]any{"properties": map[string]any{"implementationIntent": map[string]any{"properties": map[string]any{"previousRoundReview": map[string]any{"properties": map[string]any{"outcome": map[string]any{"enum": []string{"partial", "diverged"}}}}}}}}, "then": map[string]any{"properties": map[string]any{"implementationIntent": map[string]any{"allOf": retained}}}})
	}
	schema["allOf"] = allOf
}
