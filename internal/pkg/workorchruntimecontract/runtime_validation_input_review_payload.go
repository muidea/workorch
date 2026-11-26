package workorchruntimecontract

import (
	"encoding/json"
	"fmt"

	"github.com/muidea/workorch/internal/pkg/common"
)

func validateRuntimeValidationInputReviewPayload(path string, raw json.RawMessage) error {
	var review map[string]json.RawMessage
	if err := json.Unmarshal(raw, &review); err != nil || review == nil {
		return &RuntimeCandidatePayloadDiagnostic{Path: path, Actual: "non_object", Required: []string{"object"}}
	}
	if err := validateRuntimeSemanticObjectFields(path, review, []string{"checks", "diagnosticSources"}, []string{"checks"}); err != nil {
		return err
	}
	if raw, exists := review["diagnosticSources"]; exists && !isRawJSONNull(raw) {
		var sources []json.RawMessage
		if json.Unmarshal(raw, &sources) != nil || len(sources) == 0 || len(sources) > RuntimeValidationDiagnosticSourceLimit {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".diagnosticSources", Actual: "empty_or_unbounded_mapping", Required: []string{"complete bounded diagnostic source array"}}
		}
		for index, raw := range sources {
			var source map[string]json.RawMessage
			p := fmt.Sprintf("%s.diagnosticSources[%d]", path, index)
			if json.Unmarshal(raw, &source) != nil || source == nil {
				return &RuntimeCandidatePayloadDiagnostic{Path: p, Actual: "non_object", Required: []string{"object"}}
			}
			fields := []string{"sourceIndex", "conclusion", "reason"}
			if err := validateRuntimeSemanticObjectFields(p, source, append(append([]string(nil), fields...), "uncertaintyKind", "supportingInputTargetRefs"), fields); err != nil {
				return err
			}
			if raw, exists := source["supportingInputTargetRefs"]; exists && !isRawJSONNull(raw) {
				var refs []string
				if json.Unmarshal(raw, &refs) != nil || len(refs) == 0 {
					return &RuntimeCandidatePayloadDiagnostic{Path: p + ".supportingInputTargetRefs", Actual: "empty_or_non_array", Required: []string{"omit or supply nonempty observed supporting refs"}}
				}
			}
			if err := validateRuntimeInputReviewUncertaintyPayload(p, source); err != nil {
				return err
			}
		}
	}
	var checks []json.RawMessage
	if err := json.Unmarshal(review["checks"], &checks); err != nil || len(checks) == 0 {
		return &RuntimeCandidatePayloadDiagnostic{Path: path + ".checks", Actual: "empty_or_non_array", Required: []string{"complete check array"}}
	}
	for i, rawCheck := range checks {
		var check map[string]json.RawMessage
		checkPath := fmt.Sprintf("%s.checks[%d]", path, i)
		if err := json.Unmarshal(rawCheck, &check); err != nil || check == nil {
			return &RuntimeCandidatePayloadDiagnostic{Path: checkPath, Actual: "non_object", Required: []string{"object"}}
		}
		fields := []string{"requiredCheckRef", "conclusion", "reason", "obligations"}
		if err := validateRuntimeSemanticObjectFields(checkPath, check, append(append([]string(nil), fields...), "dependencyTargetRefs", "uncertaintyKind"), fields); err != nil {
			return err
		}
		if err := validateRuntimeInputReviewUncertaintyPayload(checkPath, check); err != nil {
			return err
		}
		if raw, exists := check["dependencyTargetRefs"]; exists && !isRawJSONNull(raw) {
			if err := validateRuntimeDependencyRefsPayload(raw); err != nil {
				return err
			}
		}
		if raw, exists := check["obligations"]; exists {
			var obligations []json.RawMessage
			if err := json.Unmarshal(raw, &obligations); err != nil || len(obligations) == 0 || len(obligations) > RuntimeValidationInputReviewMaxObligations {
				return &RuntimeCandidatePayloadDiagnostic{Path: checkPath + ".obligations", Actual: "empty_or_unbounded_mapping", Required: []string{"complete bounded obligation array"}}
			}
			for j, rawObligation := range obligations {
				var obligation map[string]json.RawMessage
				path := fmt.Sprintf("%s.obligations[%d]", checkPath, j)
				if err := json.Unmarshal(rawObligation, &obligation); err != nil || obligation == nil {
					return &RuntimeCandidatePayloadDiagnostic{Path: path, Actual: "non_object", Required: []string{"object"}}
				}
				fields := []string{"criterionText", "finding", "reason", "inputTargetRefs"}
				if err := validateRuntimeSemanticObjectFields(path, obligation, append(append([]string(nil), fields...), "proofConsumerRefs"), fields); err != nil {
					return err
				}
				if raw, exists := obligation["proofConsumerRefs"]; exists && !isRawJSONNull(raw) {
					var refs []string
					if err := json.Unmarshal(raw, &refs); err != nil || len(refs) == 0 || len(refs) > MaxRuntimeLineageAssertions+2 {
						return &RuntimeCandidatePayloadDiagnostic{Path: path + ".proofConsumerRefs", Actual: "empty_or_unbounded_mapping", Required: []string{"complete bounded consumer array"}}
					}
				}
			}
		}
	}
	return nil
}

func addRuntimeSemanticInputReviewSchema(proposal map[string]any, manifest RuntimeSemanticPlanManifest, coverageIDs []common.CoverageWorkItemID) {
	selected := make(map[common.CoverageWorkItemID]struct{}, len(coverageIDs))
	for _, id := range normalizeOrderedCoverageWorkItemIDs(coverageIDs) {
		selected[id] = struct{}{}
	}
	var applicable []any
	var rules []any
	for _, catalog := range manifest.OwnerCatalogs {
		for _, surface := range catalog.ValidationSurfaces {
			for _, binding := range surface.ProofRequirementBindings {
				_, applicableToRequest := selected[binding.CoverageWorkItemID]
				if !applicableToRequest || binding.InputReview == nil {
					continue
				}
				condition := map[string]any{
					"required": []string{"coverageWorkItemId", "ownerModuleId", "operationKind", "validationRecipeId", "requiredEvidenceKinds"},
					"properties": map[string]any{
						"coverageWorkItemId":    map[string]any{"const": string(binding.CoverageWorkItemID)},
						"ownerModuleId":         map[string]any{"const": catalog.OwnerModuleID},
						"operationKind":         map[string]any{"const": surface.OperationKind},
						"validationRecipeId":    map[string]any{"const": binding.ValidationRecipeID},
						"requiredEvidenceKinds": map[string]any{"contains": map[string]any{"const": EvidenceKindValidation}},
					},
				}
				applicable = append(applicable, condition)
				refs := make([]string, 0, len(binding.InputReview.Files))
				for _, file := range binding.InputReview.Files {
					refs = append(refs, file.TargetRef)
				}
				checkSchema := map[string]any{
					"type": "object", "additionalProperties": false,
					"required": []string{"requiredCheckRef", "conclusion", "reason"},
					"properties": map[string]any{
						"requiredCheckRef":     stringEnumSchema(binding.RequiredCheckRefs),
						"conclusion":           stringEnumSchema([]string{RuntimeValidationInputConsistent, RuntimeValidationInputConflict, RuntimeValidationInputInconclusive}),
						"reason":               map[string]any{"type": "string", "minLength": 1, "maxLength": RuntimeValidationInputReviewMaxReasonBytes},
						"dependencyTargetRefs": runtimeImplementationTargetRefsSchema(),
					},
				}
				addRuntimeInputReviewUncertaintySchema(checkSchema, *binding.InputReview)

				checkSchema["required"] = append(checkSchema["required"].([]string), "obligations")
				checkSchema["properties"].(map[string]any)["obligations"] = map[string]any{
					"type": "array", "minItems": 1, "maxItems": RuntimeValidationInputReviewMaxObligations,
					"description": "criterionText must be unique within this check. Use one obligation per exact excerpt with joint proofConsumerRefs; retain all missing/conflicting/unknown responsibilities in finding and reason. Each obligation selects unique exact observed inputTargetRefs in any order; the owner compiler orders the set. The owner derives the check scope from their exact union; do not emit check.inputTargetRefs. Coverage of one consumer cannot discharge another.",
					"items": map[string]any{
						"type": "object", "additionalProperties": false,
						"required": []string{"criterionText", "finding", "reason", "inputTargetRefs"},
						"properties": map[string]any{
							"criterionText":   map[string]any{"type": "string", "minLength": 1, "maxLength": RuntimeValidationInputReviewMaxReasonBytes},
							"finding":         stringEnumSchema([]string{RuntimeValidationInputCovered, RuntimeValidationInputMissing, RuntimeValidationInputConflicting, RuntimeValidationInputUnknown}),
							"reason":          map[string]any{"type": "string", "minLength": 1, "maxLength": RuntimeValidationInputReviewMaxReasonBytes},
							"inputTargetRefs": stringEnumArraySchemaWithMaximum(refs, len(refs), 1),
						},
					},
				}

				{

					item := checkSchema["properties"].(map[string]any)["obligations"].(map[string]any)["items"].(map[string]any)
					if len(binding.InputReview.LineageAssertions) != 0 {
						item["required"] = append(item["required"].([]string), "proofConsumerRefs")
					}
					consumerRefs := RuntimeValidationAllowedProofConsumerRefs(*binding.InputReview)
					item["properties"].(map[string]any)["proofConsumerRefs"] = stringEnumArraySchemaWithMaximum(consumerRefs, len(consumerRefs), 1)

				}

				var allChecks []any
				for _, check := range binding.RequiredCheckRefs {
					allChecks = append(allChecks, map[string]any{"contains": map[string]any{"required": []string{"requiredCheckRef"}, "properties": map[string]any{"requiredCheckRef": map[string]any{"const": check}}}})
				}
				reviewSchema := map[string]any{
					"type": "object", "additionalProperties": false, "required": []string{"checks"},
					"properties": map[string]any{
						"checks": map[string]any{"type": "array", "minItems": len(binding.RequiredCheckRefs), "maxItems": len(binding.RequiredCheckRefs), "items": checkSchema, "allOf": allChecks},
					},
				}
				if len(binding.InputReview.DiagnosticSources) != 0 {
					var sourceIndices []int
					var sourceRules []any
					for i := range binding.InputReview.DiagnosticSources {
						sourceIndices = append(sourceIndices, i)
						sourceRules = append(sourceRules, map[string]any{"contains": map[string]any{"required": []string{"sourceIndex"}, "properties": map[string]any{"sourceIndex": map[string]any{"const": i}}}})
					}
					reviewSchema["required"] = append(reviewSchema["required"].([]string), "diagnosticSources")
					reviewSchema["properties"].(map[string]any)["diagnosticSources"] = map[string]any{"type": "array", "minItems": len(sourceIndices), "maxItems": len(sourceIndices), "allOf": sourceRules, "items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"sourceIndex", "conclusion", "reason"}, "properties": map[string]any{"sourceIndex": map[string]any{"type": "integer", "enum": sourceIndices}, "conclusion": stringEnumSchema([]string{RuntimeValidationInputConsistent, RuntimeValidationInputConflict, RuntimeValidationInputInconclusive}), "reason": map[string]any{"type": "string", "minLength": 1, "maxLength": RuntimeValidationInputReviewMaxReasonBytes}, "supportingInputTargetRefs": stringEnumArraySchemaWithMaximum(refs, len(refs), 1)}}}
					sourceSchema := reviewSchema["properties"].(map[string]any)["diagnosticSources"].(map[string]any)["items"].(map[string]any)
					addRuntimeInputReviewUncertaintySchema(sourceSchema, *binding.InputReview)
					sourceSchema["description"] = "sourceIndex is the zero-based position in the frozen diagnosticSources input array. The owner binds it to the full exact sourceRef and input; never copy sourceRef or subjectHash into output. Emit only optional additional supportingInputTargetRefs for observed helpers/fixtures, excluding that fixed input; never emit inputTargetRefs."
					for i, source := range binding.InputReview.DiagnosticSources {
						rule := map[string]any{
							"if":   map[string]any{"required": []string{"sourceIndex"}, "properties": map[string]any{"sourceIndex": map[string]any{"const": i}}},
							"then": map[string]any{"properties": map[string]any{"supportingInputTargetRefs": map[string]any{"not": map[string]any{"contains": map[string]any{"const": source.InputTargetRef}}}}},
						}
						existing, _ := sourceSchema["allOf"].([]any)
						sourceSchema["allOf"] = append(existing, rule)
					}
				}
				rules = append(rules, map[string]any{"if": condition, "then": map[string]any{"required": []string{"validationInputReview"}, "properties": map[string]any{"validationInputReview": reviewSchema}}})
			}
		}
	}
	if len(applicable) == 0 {
		return
	}
	proposal["properties"].(map[string]any)["validationInputReview"] = map[string]any{"type": "object"}
	rules = append(rules, map[string]any{"if": map[string]any{"required": []string{"validationInputReview"}}, "then": map[string]any{"anyOf": applicable}})
	proposal["allOf"] = append(proposal["allOf"].([]any), rules...)
}

func validateRuntimeInputReviewUncertaintyPayload(path string, object map[string]json.RawMessage) error {
	if raw, exists := object["uncertaintyKind"]; exists && !isRawJSONNull(raw) {
		var kind string
		if json.Unmarshal(raw, &kind) != nil || kind == "" {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".uncertaintyKind", Actual: "non_string_or_empty", Required: []string{"nonempty declared uncertainty kind"}}
		}
	}
	return nil
}

func addRuntimeInputReviewUncertaintySchema(schema map[string]any, subject RuntimeValidationInputReviewSubject) {
	if subject.EvaluationScope != RuntimeValidationInputSemantics {
		return
	}
	schema["properties"].(map[string]any)["uncertaintyKind"] = stringEnumSchema([]string{RuntimeValidationSemanticInformationMissing})
	schema["allOf"] = []any{map[string]any{
		"if":   map[string]any{"required": []string{"conclusion"}, "properties": map[string]any{"conclusion": map[string]any{"const": RuntimeValidationInputInconclusive}}},
		"then": map[string]any{"required": []string{"uncertaintyKind"}},
		"else": map[string]any{"not": map[string]any{"required": []string{"uncertaintyKind"}}},
	}}
}
