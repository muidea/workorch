package llm

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const strictResponsesSchemaMaxObjectDepth = 10

var strictResponsesAllowedKeywords = map[string]bool{
	"type":                 true,
	"properties":           true,
	"required":             true,
	"additionalProperties": true,
	"items":                true,
	"enum":                 true,
	"anyOf":                true,
	"description":          true,
	"title":                true,
}

var strictResponsesRootForbiddenCombinators = []string{
	"oneOf", "anyOf", "allOf", "enum", "not",
}

// responsesStrictSchemaForRequest compiles the stage-level strict Responses JSON
// Schema (2B) for known runtime stages or projects generic closed-object
// authoring schemas into the OpenAI Structured Outputs strict subset.
func responsesStrictSchemaForRequest(request llmmodels.ProviderRequest) (map[string]any, error) {
	rawSchema := strings.TrimSpace(request.Schema)
	if rawSchema == "" {
		if request.SchemaFormat == llmmodels.ProviderSchemaFormatJSONSchema {
			return nil, fmt.Errorf("%w: explicit JSON schema cannot be empty", common.ErrInvalidArgument)
		}
		return nil, nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(rawSchema), &parsed); err != nil || parsed == nil {
		if request.SchemaFormat == llmmodels.ProviderSchemaFormatJSONSchema {
			return nil, fmt.Errorf("%w: explicit JSON schema must be a valid object", common.ErrInvalidArgument)
		}
		return nil, nil
	}
	var compiled map[string]any
	var err error
	switch detectResponsesStrictSchemaStage(request, parsed) {
	case "semantic_plan":
		compiled = runtimeSemanticPlanStrictResponsesSchema()
	case "runtime_candidate_operations":
		compiled = runtimeCandidateOperationsStrictResponsesSchema()
	case "runtime_candidate_assessment":
		compiled = runtimeCandidateAssessmentStrictResponsesSchema()
	case "runtime_candidate_governance":
		compiled = runtimeCandidateGovernanceStrictResponsesSchema()
	default:
		compiled, err = compileStrictResponsesJSONSchema(parsed)
		if err != nil {
			return nil, err
		}
	}
	if err := validateStrictResponsesJSONSchema(compiled); err != nil {
		return nil, err
	}
	return compiled, nil
}

func detectResponsesStrictSchemaStage(request llmmodels.ProviderRequest, parsed map[string]any) string {
	promptVersion := ""
	if request.PromptContext != nil {
		promptVersion = strings.TrimSpace(request.PromptContext.SchemaVersion)
	}
	if request.Kind == "runtime_semantic_plan" || promptVersion == "workorch.runtime_semantic_plan_prompt" {
		return "semantic_plan"
	}
	if props, _ := parsed["properties"].(map[string]any); props != nil {
		if docKind, _ := props["documentKind"].(map[string]any); docKind != nil && docKind["const"] == string(runtimecontract.RuntimeProviderDocumentSemanticPlan) {
			return "semantic_plan"
		}
		if _, hasOps := props["operations"]; hasOps {
			return "runtime_candidate_operations"
		}
		if _, hasDisp := props["disposition"]; hasDisp {
			if _, hasFocus := props["focusId"]; hasFocus {
				return "runtime_candidate_assessment"
			}
		}
		if _, hasDep := props["externalDependency"]; hasDep {
			return "runtime_candidate_governance"
		}
	}
	return ""
}

func strictStringSchema() map[string]any {
	return map[string]any{"type": "string"}
}

func strictBooleanSchema() map[string]any {
	return map[string]any{"type": "boolean"}
}

func strictIntegerSchema() map[string]any {
	return map[string]any{"type": "integer"}
}

func strictStringEnumSchema(values ...string) map[string]any {
	copied := append([]string(nil), values...)
	return map[string]any{"type": "string", "enum": copied}
}

func strictArraySchema(item map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": item}
}

func strictStringArraySchema() map[string]any {
	return strictArraySchema(strictStringSchema())
}

func strictObjectSchema(properties map[string]any) map[string]any {
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
		"required":             keys,
	}
}

func nullableSchema(inner map[string]any) map[string]any {
	return map[string]any{
		"anyOf": []any{
			inner,
			map[string]any{"type": "null"},
		},
	}
}

func nullableSchemaWithDescription(inner map[string]any, description string) map[string]any {
	schema := nullableSchema(inner)
	if trimmed := strings.TrimSpace(description); trimmed != "" {
		schema["description"] = trimmed
	}
	return schema
}

func runtimeSemanticPlanStrictResponsesSchema() map[string]any {
	reviewRefItemSchema := strictObjectSchema(map[string]any{
		"requirementRef": strictStringSchema(),
		"workRequired":   strictBooleanSchema(),
	})
	roundReviewSchema := strictObjectSchema(map[string]any{
		"outcome": strictStringEnumSchema(
			string(runtimecontract.RuntimeImplementationRoundAddressed),
			string(runtimecontract.RuntimeImplementationRoundPartial),
			string(runtimecontract.RuntimeImplementationRoundDiverged),
			string(runtimecontract.RuntimeImplementationRoundInconclusive),
		),
		"reason": strictStringSchema(),
	})
	uncertaintySchema := strictObjectSchema(map[string]any{
		"kind": strictStringEnumSchema(
			runtimecontract.RuntimeImplementationSemanticInformationMissing,
			runtimecontract.RuntimeImplementationTargetScopeUnavailable,
		),
		"targetRefs": nullableSchema(strictStringArraySchema()),
	})
	implementationIntentSchema := strictObjectSchema(map[string]any{
		"dependencyTargetRefs":    nullableSchema(strictStringArraySchema()),
		"previousRoundReview":     nullableSchema(roundReviewSchema),
		"reason":                  strictStringSchema(),
		"remainingWork":           strictStringSchema(),
		"requirementReviews":      nullableSchema(strictArraySchema(reviewRefItemSchema)),
		"selectedRequirementRefs": nullableSchema(strictStringArraySchema()),
		"uncertainty":             nullableSchema(uncertaintySchema),
	})

	inputReviewConclusionEnum := []string{
		runtimecontract.RuntimeValidationInputConsistent,
		runtimecontract.RuntimeValidationInputConflict,
		runtimecontract.RuntimeValidationInputInconclusive,
	}
	obligationSchema := strictObjectSchema(map[string]any{
		"criterionText":     strictStringSchema(),
		"finding":           strictStringEnumSchema(runtimecontract.RuntimeValidationInputCovered, runtimecontract.RuntimeValidationInputMissing, runtimecontract.RuntimeValidationInputConflicting, runtimecontract.RuntimeValidationInputUnknown),
		"inputTargetRefs":   strictStringArraySchema(),
		"proofConsumerRefs": nullableSchema(strictStringArraySchema()),
		"reason":            strictStringSchema(),
	})
	checkSchema := strictObjectSchema(map[string]any{
		"conclusion":           strictStringEnumSchema(inputReviewConclusionEnum...),
		"dependencyTargetRefs": nullableSchema(strictStringArraySchema()),
		"obligations":          strictArraySchema(obligationSchema),
		"reason":               strictStringSchema(),
		"requiredCheckRef":     strictStringSchema(),
		"uncertaintyKind":      nullableSchema(strictStringEnumSchema(runtimecontract.RuntimeValidationSemanticInformationMissing)),
	})
	diagnosticSourceSchema := strictObjectSchema(map[string]any{
		"conclusion":                strictStringEnumSchema(inputReviewConclusionEnum...),
		"reason":                    strictStringSchema(),
		"sourceIndex":               strictIntegerSchema(),
		"supportingInputTargetRefs": nullableSchema(strictStringArraySchema()),
		"uncertaintyKind":           nullableSchema(strictStringEnumSchema(runtimecontract.RuntimeValidationSemanticInformationMissing)),
	})
	validationInputReviewSchema := strictObjectSchema(map[string]any{
		"checks":            strictArraySchema(checkSchema),
		"diagnosticSources": nullableSchema(strictArraySchema(diagnosticSourceSchema)),
	})
	targetSchema := strictObjectSchema(map[string]any{
		"exactTargetRefs":           nullableSchema(strictStringArraySchema()),
		"ownerScopeTargetRefs":      nullableSchema(strictStringArraySchema()),
		"ownerSelectorRefs":         nullableSchema(strictStringArraySchema()),
		"policy":                    strictStringEnumSchema(string(runtimecontract.RuntimeOperationTargetPolicyExactTarget), string(runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope), string(runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget)),
		"prospectiveConstraintRefs": nullableSchema(strictStringArraySchema()),
		"prospectiveTargetRefs":     nullableSchema(strictStringArraySchema()),
	})
	proposalSchema := strictObjectSchema(map[string]any{
		"coverageWorkItemId":    strictStringSchema(),
		"declarationRef":        strictStringSchema(),
		"operationKind":         strictStringSchema(),
		"operationVariantId":    nullableSchema(strictStringSchema()),
		"ownerModuleId":         strictStringSchema(),
		"requiredEvidenceKinds": strictArraySchema(strictStringEnumSchema(runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation)),
		"target":                targetSchema,
		"validationInputReview": nullableSchema(validationInputReviewSchema),
		"validationRecipeId":    nullableSchema(strictStringSchema()),
	})
	claimSchema := strictObjectSchema(map[string]any{
		"coverageWorkItemId": strictStringSchema(),
		"factKind":           strictStringEnumSchema(string(runtimecontract.RuntimeOwnerFactSelectableValidationSurface)),
		"operationKind":      strictStringSchema(),
		"ownerModuleId":      strictStringSchema(),
	})

	return strictObjectSchema(map[string]any{
		"batchCoverageWorkItemIds": nullableSchemaWithDescription(strictStringArraySchema(), "Required exact batch CWI IDs when planStep=proof_batch; MUST be null when planStep=coverage_order."),
		"batchId":                  nullableSchemaWithDescription(strictStringSchema(), "Required exact batchId when planStep=proof_batch; MUST be null when planStep=coverage_order."),
		"batchSequence":            nullableSchemaWithDescription(strictIntegerSchema(), "Required exact batchSequence when planStep=proof_batch; MUST be null when planStep=coverage_order."),
		"coverageOrder":            nullableSchemaWithDescription(strictStringArraySchema(), "Required complete ordered CWI list when planStep=coverage_order on a normal plan; MUST be null when planStep=proof_batch or resultKind=definition_clarification_required."),
		"definitionSeedHash":       strictStringSchema(),
		"diagnosticMessage":        nullableSchemaWithDescription(strictStringSchema(), "MUST be null unless resultKind=definition_clarification_required. Never write prose such as 'No definition clarification required.' or empty string when resultKind is null."),
		"documentKind":             strictStringEnumSchema(string(runtimecontract.RuntimeProviderDocumentSemanticPlan)),
		"gapKind":                  nullableSchemaWithDescription(strictStringEnumSchema(runtimecontract.RuntimeDefinitionClarificationGapKinds()...), "MUST be null unless resultKind=definition_clarification_required."),
		"implementationIntent":     nullableSchemaWithDescription(implementationIntentSchema, "Allowed only when planStep=coverage_order with C3 implementationPurpose; MUST be null when planStep=proof_batch or resultKind=definition_clarification_required."),
		"implementationPurpose": nullableSchemaWithDescription(strictStringEnumSchema(
			string(runtimecontract.RuntimeImplementationWorkPurposeEffect),
			string(runtimecontract.RuntimeImplementationWorkPurposeTerminal),
			string(runtimecontract.RuntimeImplementationWorkPurposeStalled),
			string(runtimecontract.RuntimeImplementationWorkPurposeInconclusive),
		), "Allowed only when planStep=coverage_order with C3 implementationPurpose; MUST be null when planStep=proof_batch or resultKind=definition_clarification_required."),
		"manifestHash":       strictStringSchema(),
		"offendingItemRefs":  nullableSchemaWithDescription(strictStringArraySchema(), "MUST be null unless resultKind=definition_clarification_required."),
		"planStep":           strictStringEnumSchema(string(runtimecontract.RuntimeSemanticPlanStepCoverageOrder), string(runtimecontract.RuntimeSemanticPlanStepProofBatch)),
		"prerequisiteClaims": nullableSchemaWithDescription(strictArraySchema(claimSchema), "MUST be null unless resultKind=definition_clarification_required and gapKind=undeclared_prerequisite."),
		"proposals":          nullableSchemaWithDescription(strictArraySchema(proposalSchema), "Required array (empty [] for coverage_order, non-empty proofs for proof_batch) on normal plan documents; MUST be null when resultKind=definition_clarification_required."),
		"resultKind":         nullableSchemaWithDescription(strictStringEnumSchema(runtimecontract.RuntimeDefinitionGapResultKind), "MUST be null on normal plan documents; set to definition_clarification_required ONLY for a genuine Definition gap."),
		"schemaVersion":      strictStringEnumSchema(runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent),
	})
}

func runtimeCandidateOperationsStrictResponsesSchema() map[string]any {
	parameterSchema := strictObjectSchema(map[string]any{
		"boolean":    nullableSchema(strictBooleanSchema()),
		"integer":    nullableSchema(strictIntegerSchema()),
		"name":       strictStringSchema(),
		"string":     nullableSchema(strictStringSchema()),
		"stringList": nullableSchema(strictStringArraySchema()),
	})
	operationSchema := strictObjectSchema(map[string]any{
		"bindingRefs":          nullableSchema(strictStringArraySchema()),
		"kind":                 nullableSchema(strictStringSchema()),
		"parameters":           strictArraySchema(parameterSchema),
		"requiredOperationRef": nullableSchema(strictStringSchema()),
		"targetRefs":           nullableSchema(strictStringArraySchema()),
	})
	return strictObjectSchema(map[string]any{
		"operations": strictArraySchema(operationSchema),
	})
}

func runtimeCandidateAssessmentStrictResponsesSchema() map[string]any {
	itemSchema := strictObjectSchema(map[string]any{
		"coverageWorkItemId": strictStringSchema(),
		"evidenceRefs":       nullableSchema(strictStringArraySchema()),
		"reason":             nullableSchema(strictStringSchema()),
		"satisfied":          strictBooleanSchema(),
	})
	gapSchema := strictObjectSchema(map[string]any{
		"coverageWorkItemIds":  nullableSchema(strictStringArraySchema()),
		"evidenceRefs":         nullableSchema(strictStringArraySchema()),
		"failureClass":         nullableSchema(strictStringSchema()),
		"failureCode":          nullableSchema(strictStringSchema()),
		"failureSignature":     nullableSchema(strictStringSchema()),
		"missingEvidenceKinds": nullableSchema(strictStringArraySchema()),
		"reason":               nullableSchema(strictStringSchema()),
		"targetRefs":           nullableSchema(strictStringArraySchema()),
	})
	return strictObjectSchema(map[string]any{
		"artifactRefs":        nullableSchema(strictStringArraySchema()),
		"coverageWorkItemIds": strictStringArraySchema(),
		"disposition":         strictStringEnumSchema(string(runtimecontract.AssessmentDispositionSatisfied), string(runtimecontract.AssessmentDispositionRepairableGap), string(runtimecontract.AssessmentDispositionGovernanceRequired), string(runtimecontract.AssessmentDispositionTerminalRejection)),
		"evidenceRefs":        nullableSchema(strictStringArraySchema()),
		"focusId":             strictStringSchema(),
		"gap":                 nullableSchema(gapSchema),
		"items":               nullableSchema(strictArraySchema(itemSchema)),
		"sliceId":             nullableSchema(strictStringSchema()),
		"summary":             strictStringSchema(),
	})
}

func runtimeCandidateGovernanceStrictResponsesSchema() map[string]any {
	externalDependencySchema := strictObjectSchema(map[string]any{
		"kind":       strictStringSchema(),
		"reason":     strictStringSchema(),
		"subjectRef": strictStringSchema(),
	})
	return strictObjectSchema(map[string]any{
		"externalDependency": externalDependencySchema,
	})
}

func compileStrictResponsesJSONSchema(raw map[string]any) (map[string]any, error) {
	if raw == nil {
		return nil, fmt.Errorf("%w: schema must be an object", common.ErrInvalidArgument)
	}
	for _, key := range strictResponsesRootForbiddenCombinators {
		if _, found := raw[key]; found {
			return nil, fmt.Errorf("%w: strict JSON schema root cannot contain %s", common.ErrInvalidArgument, key)
		}
	}
	if _, hasConst := raw["const"]; hasConst {
		return nil, fmt.Errorf("%w: strict JSON schema root must have type object", common.ErrInvalidArgument)
	}
	compiled, err := compileStrictResponsesNode(raw, true)
	if err != nil {
		return nil, err
	}
	rootType, _ := compiled["type"].(string)
	if rootType != "object" {
		return nil, fmt.Errorf("%w: strict JSON schema root must have type object", common.ErrInvalidArgument)
	}
	return compiled, nil
}

func compileStrictResponsesNode(node map[string]any, isRoot bool) (map[string]any, error) {
	if node == nil {
		return nil, fmt.Errorf("%w: schema node must be an object", common.ErrInvalidArgument)
	}
	if _, hasOneOf := node["oneOf"]; hasOneOf {
		return nil, fmt.Errorf("%w: strict JSON schema does not support oneOf", common.ErrInvalidArgument)
	}
	if _, hasNot := node["not"]; hasNot {
		return nil, fmt.Errorf("%w: strict JSON schema does not support not", common.ErrInvalidArgument)
	}
	if !isRoot {
		if branches, hasAnyOf := node["anyOf"].([]any); hasAnyOf && len(branches) > 0 {
			compiledBranches := make([]any, 0, len(branches))
			for _, branch := range branches {
				branchMap, ok := branch.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("%w: anyOf branch must be an object", common.ErrInvalidArgument)
				}
				compiledBranch, err := compileStrictResponsesNode(branchMap, false)
				if err != nil {
					return nil, err
				}
				compiledBranches = append(compiledBranches, compiledBranch)
			}
			out := map[string]any{"anyOf": compiledBranches}
			if desc, ok := node["description"].(string); ok && desc != "" {
				out["description"] = desc
			}
			return out, nil
		}
	}

	out := make(map[string]any)
	if title, ok := node["title"].(string); ok && title != "" {
		out["title"] = title
	}
	if desc, ok := node["description"].(string); ok && desc != "" {
		out["description"] = desc
	}

	if constVal, hasConst := node["const"]; hasConst {
		inferredType, err := inferJSONSchemaValueType(constVal)
		if err != nil {
			return nil, err
		}
		out["type"] = inferredType
		out["enum"] = []any{constVal}
	}

	if enumVals, hasEnum := node["enum"].([]any); hasEnum {
		if len(enumVals) == 0 {
			return nil, fmt.Errorf("%w: strict JSON schema enum cannot be empty", common.ErrInvalidArgument)
		}
		out["enum"] = append([]any(nil), enumVals...)
		if _, hasType := out["type"]; !hasType {
			if rawType, ok := node["type"].(string); ok && rawType != "" {
				out["type"] = rawType
			} else {
				inferredType, err := inferJSONSchemaValueType(enumVals[0])
				if err != nil {
					return nil, err
				}
				out["type"] = inferredType
			}
		}
	}

	rawType, hasStringType := node["type"].(string)
	if !hasStringType && out["type"] == nil {
		if _, hasProps := node["properties"]; hasProps {
			rawType = "object"
			hasStringType = true
		} else if _, hasItems := node["items"]; hasItems {
			rawType = "array"
			hasStringType = true
		}
	}
	if hasStringType && out["type"] == nil {
		out["type"] = rawType
	}
	if out["type"] == nil {
		if typeArr, ok := node["type"].([]any); ok && len(typeArr) > 0 {
			branches := make([]any, 0, len(typeArr))
			for _, entry := range typeArr {
				typeName, ok := entry.(string)
				if !ok || typeName == "" {
					return nil, fmt.Errorf("%w: invalid type entry", common.ErrInvalidArgument)
				}
				branches = append(branches, map[string]any{"type": typeName})
			}
			return map[string]any{"anyOf": branches}, nil
		}
		return nil, fmt.Errorf("%w: strict JSON schema node missing type", common.ErrInvalidArgument)
	}

	switch out["type"] {
	case "object":
		rawAP, hasAP := node["additionalProperties"]
		apBool, isBool := rawAP.(bool)
		if !hasAP || !isBool || apBool {
			return nil, fmt.Errorf("%w: strict JSON schema object must explicitly set additionalProperties=false", common.ErrInvalidArgument)
		}
		requiredSet := make(map[string]bool)
		if reqSlice, ok := node["required"].([]any); ok {
			for _, item := range reqSlice {
				if name, ok := item.(string); ok {
					requiredSet[name] = true
				}
			}
		} else if reqStrings, ok := node["required"].([]string); ok {
			for _, name := range reqStrings {
				requiredSet[name] = true
			}
		}
		rawProps, ok := node["properties"].(map[string]any)
		if !ok || rawProps == nil {
			return nil, fmt.Errorf("%w: strict JSON schema object must declare explicit properties", common.ErrInvalidArgument)
		}
		compiledProps := make(map[string]any, len(rawProps))
		propNames := make([]string, 0, len(rawProps))
		for name := range rawProps {
			propNames = append(propNames, name)
		}
		sort.Strings(propNames)
		for _, name := range propNames {
			propMap, ok := rawProps[name].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%w: property %q schema must be an object", common.ErrInvalidArgument, name)
			}
			compiledProp, err := compileStrictResponsesNode(propMap, false)
			if err != nil {
				return nil, err
			}
			if !requiredSet[name] && !schemaAlreadyAllowsNull(compiledProp) {
				compiledProp = nullableSchema(compiledProp)
			}
			compiledProps[name] = compiledProp
		}
		out["properties"] = compiledProps
		out["required"] = propNames
		out["additionalProperties"] = false
	case "array":
		rawItems, ok := node["items"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: array schema must include object items", common.ErrInvalidArgument)
		}
		compiledItems, err := compileStrictResponsesNode(rawItems, false)
		if err != nil {
			return nil, err
		}
		out["items"] = compiledItems
	}

	if nullable, _ := node["nullable"].(bool); nullable && !schemaAlreadyAllowsNull(out) {
		return nullableSchema(out), nil
	}
	return out, nil
}

func inferJSONSchemaValueType(value any) (string, error) {
	switch value.(type) {
	case string:
		return "string", nil
	case bool:
		return "boolean", nil
	case nil:
		return "null", nil
	case float64, float32, int, int64:
		if num, ok := value.(float64); ok && num == float64(int64(num)) {
			return "integer", nil
		}
		if _, ok := value.(float64); ok {
			return "number", nil
		}
		return "integer", nil
	default:
		return "", fmt.Errorf("%w: unsupported schema literal type %T", common.ErrInvalidArgument, value)
	}
}

func schemaAlreadyAllowsNull(node map[string]any) bool {
	if node == nil {
		return false
	}
	if t, _ := node["type"].(string); t == "null" {
		return true
	}
	if branches, ok := node["anyOf"].([]any); ok {
		for _, branch := range branches {
			if bMap, ok := branch.(map[string]any); ok {
				if bt, _ := bMap["type"].(string); bt == "null" {
					return true
				}
			}
		}
	}
	return false
}

func validateStrictResponsesJSONSchema(schema map[string]any) error {
	if schema == nil {
		return fmt.Errorf("%w: strict schema is nil", common.ErrInvalidArgument)
	}
	for _, key := range strictResponsesRootForbiddenCombinators {
		if _, found := schema[key]; found {
			return fmt.Errorf("%w: strict schema root cannot declare %s", common.ErrInvalidArgument, key)
		}
	}
	if t, _ := schema["type"].(string); t != "object" {
		return fmt.Errorf("%w: strict schema root must have type=object", common.ErrInvalidArgument)
	}
	return validateStrictResponsesSchemaNode(schema, "$", 0)
}

func validateStrictResponsesSchemaNode(node map[string]any, path string, objectDepth int) error {
	if node == nil {
		return fmt.Errorf("%w: %s: schema node is nil", common.ErrInvalidArgument, path)
	}
	for key := range node {
		if !strictResponsesAllowedKeywords[key] {
			return fmt.Errorf("%w: %s.%s: unsupported strict JSON schema keyword", common.ErrInvalidArgument, path, key)
		}
	}
	if branches, hasAnyOf := node["anyOf"].([]any); hasAnyOf {
		if len(branches) == 0 {
			return fmt.Errorf("%w: %s.anyOf: cannot be empty", common.ErrInvalidArgument, path)
		}
		for idx, branch := range branches {
			branchMap, ok := branch.(map[string]any)
			if !ok {
				return fmt.Errorf("%w: %s.anyOf[%d]: branch must be object", common.ErrInvalidArgument, path, idx)
			}
			if err := validateStrictResponsesSchemaNode(branchMap, fmt.Sprintf("%s.anyOf[%d]", path, idx), objectDepth); err != nil {
				return err
			}
		}
		return nil
	}
	nodeType, _ := node["type"].(string)
	if nodeType == "" {
		return fmt.Errorf("%w: %s: missing type", common.ErrInvalidArgument, path)
	}
	switch nodeType {
	case "object":
		nextDepth := objectDepth + 1
		if nextDepth > strictResponsesSchemaMaxObjectDepth {
			return fmt.Errorf("%w: %s: strict schema object depth exceeds %d", common.ErrInvalidArgument, path, strictResponsesSchemaMaxObjectDepth)
		}
		ap, hasAP := node["additionalProperties"].(bool)
		if !hasAP || ap {
			return fmt.Errorf("%w: %s: additionalProperties must be false", common.ErrInvalidArgument, path)
		}
		props, ok := node["properties"].(map[string]any)
		if !ok {
			return fmt.Errorf("%w: %s: object schema missing properties map", common.ErrInvalidArgument, path)
		}
		req, hasReq := strictSchemaRequiredStrings(node["required"])
		if !hasReq {
			return fmt.Errorf("%w: %s: object schema missing required slice", common.ErrInvalidArgument, path)
		}
		if len(req) != len(props) {
			return fmt.Errorf("%w: %s: strict schema required (%d) must cover all properties (%d)", common.ErrInvalidArgument, path, len(req), len(props))
		}
		reqSet := make(map[string]bool, len(req))
		for _, name := range req {
			if reqSet[name] {
				return fmt.Errorf("%w: %s: duplicate required key %q", common.ErrInvalidArgument, path, name)
			}
			reqSet[name] = true
			if _, ok := props[name]; !ok {
				return fmt.Errorf("%w: %s: required key %q not in properties", common.ErrInvalidArgument, path, name)
			}
		}
		names := make([]string, 0, len(props))
		for name := range props {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			propMap, ok := props[name].(map[string]any)
			if !ok {
				return fmt.Errorf("%w: %s.%s: property schema must be object", common.ErrInvalidArgument, path, name)
			}
			if err := validateStrictResponsesSchemaNode(propMap, path+"."+name, nextDepth); err != nil {
				return err
			}
		}
	case "array":
		items, ok := node["items"].(map[string]any)
		if !ok {
			return fmt.Errorf("%w: %s.items: missing items object", common.ErrInvalidArgument, path)
		}
		return validateStrictResponsesSchemaNode(items, path+"[]", objectDepth)
	case "string", "integer", "number", "boolean", "null":
		return nil
	default:
		return fmt.Errorf("%w: %s: unsupported schema type %q", common.ErrInvalidArgument, path, nodeType)
	}
	return nil
}

func strictSchemaRequiredStrings(value any) ([]string, bool) {
	switch v := value.(type) {
	case []string:
		return v, true
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}
