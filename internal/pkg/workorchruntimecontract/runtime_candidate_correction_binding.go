package workorchruntimecontract

import (
	"fmt"
	"reflect"
	"strings"
)

const (
	// RuntimeCandidateCorrectionFieldAbsent and
	// RuntimeCandidateCorrectionFieldPresent are the closed schema-field
	// witness values shared by the SM-3 owner and the LLM consumer. A required
	// field with a wrong JSON type keeps its exact observed type as the rejected
	// value and still uses FieldPresent as the alternative; successful strict
	// admission proves both presence and type conformance on attempt 1.
	RuntimeCandidateCorrectionFieldAbsent  = "field_absent"
	RuntimeCandidateCorrectionFieldPresent = "field_present"

	runtimeCandidateCorrectionFieldAbsent  = RuntimeCandidateCorrectionFieldAbsent
	runtimeCandidateCorrectionFieldPresent = RuntimeCandidateCorrectionFieldPresent
	runtimeCandidateCorrectionValueAbsent  = "value_absent:"
)

// RuntimeCandidateRequiredFieldCorrectionRejectedValue classifies only a
// manifest-derived required-field schema defect that has one bounded
// same-schema correction. Missing/empty fields return FieldAbsent. A present
// field whose JSON type is rejected by an exact schema-type rule returns the
// observed type (for example "null" or "object"). Business values and
// semantic alternatives are deliberately excluded.
func RuntimeCandidateRequiredFieldCorrectionRejectedValue(diagnostic RuntimeCandidateFailureDiagnostic) (string, bool) {
	diagnostic = diagnostic.Normalized()
	field := runtimeCandidateCorrectionPathField(diagnostic.Path)
	if field == "" || !runtimeCandidateCorrectionDiagnosticRequiresField(diagnostic, field) {
		return "", false
	}
	actual := strings.TrimSpace(diagnostic.Actual)
	if actual == "" || strings.HasPrefix(actual, "missing_") || strings.HasPrefix(actual, "empty_") {
		return RuntimeCandidateCorrectionFieldAbsent, true
	}
	actualType := runtimeCandidateCorrectionJSONType(actual)
	if actualType == "" {
		return "", false
	}
	hasExpectedType := false
	for _, allowed := range diagnostic.Allowed {
		expectedType := runtimeCandidateCorrectionJSONType(allowed)
		if expectedType == "" || expectedType == "null" {
			continue
		}
		hasExpectedType = true
		if actualType != "null" && runtimeCandidateCorrectionJSONTypesCompatible(actualType, expectedType) {
			return "", false
		}
	}
	if !hasExpectedType {
		return "", false
	}
	return actual, true
}

// RuntimeCandidateForbiddenSchemaFieldCorrection classifies a strict wire or
// manifest schema rejection that authorizes only removing a forbidden, locally
// derived, or undeclared field/parameter (`schema_field` with `field_absent`).
// Semantic value rejections (such as an invalid operation kind or target ref)
// and duplicate-parameter cardinality errors deliberately return false.
func RuntimeCandidateForbiddenSchemaFieldCorrection(diagnostic RuntimeCandidateFailureDiagnostic) (targetField string, rejectedValue string, ok bool) {
	diagnostic = diagnostic.Normalized()
	path := strings.TrimSpace(diagnostic.Path)
	if path == "" || diagnostic.ViolationKind != "" {
		return "", "", false
	}
	if _, requiredFieldCorrection := RuntimeCandidateRequiredFieldCorrectionRejectedValue(diagnostic); requiredFieldCorrection {
		return "", "", false
	}
	actual := strings.TrimSpace(diagnostic.Actual)

	// Case A: top-level `$.<field>` (single segment, excluding `$.operations[...]`).
	if strings.HasPrefix(path, "$.") && !strings.HasPrefix(path, "$.operations[") && !strings.Contains(strings.TrimPrefix(path, "$."), ".") {
		field := strings.TrimSpace(strings.TrimPrefix(path, "$."))
		if field == "" {
			return "", "", false
		}
		if runtimeCandidateCorrectionDiagnosticContains(diagnostic.Forbidden, field) ||
			(actual == field && len(diagnostic.Allowed) != 0 && !runtimeCandidateCorrectionDiagnosticContains(diagnostic.Allowed, field)) {
			rejected := actual
			if rejected == "" {
				rejected = field
			}
			return field, rejected, true
		}
		return "", "", false
	}

	// Case B: operation-level `$.operations[i].<field>` (non-parameter).
	if strings.HasPrefix(path, "$.operations[") && !strings.Contains(path, ".parameters") {
		field := runtimeCandidateCorrectionPathField(path)
		if field == "" {
			return "", "", false
		}
		isLocallyDerived := actual == "locally_derived_"+field
		isExplicitForbidden := runtimeCandidateCorrectionDiagnosticContains(diagnostic.Forbidden, field) &&
			(actual == "" || actual == field || isLocallyDerived)
		isUnknownOpField := actual == field && len(diagnostic.Allowed) != 0 &&
			!runtimeCandidateCorrectionDiagnosticContains(diagnostic.Allowed, field)
		if isExplicitForbidden || isUnknownOpField {
			rejected := actual
			if rejected == "" {
				rejected = field
			}
			return field, rejected, true
		}
		return "", "", false
	}

	// Case C: parameter-level `$.operations[i].parameters...`.
	if strings.HasPrefix(path, "$.operations[") && strings.Contains(path, ".parameters") {
		if strings.HasSuffix(path, ".name") && strings.Contains(path, ".parameters[") {
			if actual == "" || strings.HasPrefix(actual, "duplicate_") {
				return "", "", false
			}
			const derivedPrefix = "locally_derived_parameter_"
			isLocallyDerivedParam := strings.HasPrefix(actual, derivedPrefix)
			paramName := strings.TrimSpace(strings.TrimPrefix(actual, derivedPrefix))
			if paramName == "" {
				return "", "", false
			}
			if runtimeCandidateCorrectionDiagnosticContains(diagnostic.Forbidden, paramName) ||
				(!isLocallyDerivedParam && len(diagnostic.Allowed) != 0 && !runtimeCandidateCorrectionDiagnosticContains(diagnostic.Allowed, paramName)) {
				return paramName, actual, true
			}
			return "", "", false
		}
		if strings.Contains(path, ".parameters[name=") {
			paramName := runtimeCandidateCorrectionPathField(path)
			if paramName == "" {
				return "", "", false
			}
			isExplicitForbidden := runtimeCandidateCorrectionDiagnosticContains(diagnostic.Forbidden, paramName) &&
				(actual == "" || actual == paramName)
			isUnknownParam := actual == paramName && len(diagnostic.Allowed) != 0 &&
				!runtimeCandidateCorrectionDiagnosticContains(diagnostic.Allowed, paramName)
			if isExplicitForbidden || isUnknownParam {
				rejected := actual
				if rejected == "" {
					rejected = paramName
				}
				return paramName, rejected, true
			}
		}
	}
	return "", "", false
}

func runtimeCandidateCorrectionJSONType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "array", "object", "string", "number", "integer", "boolean", "null":
		return strings.ToLower(strings.TrimSpace(value))
	case "bool":
		return "boolean"
	default:
		return ""
	}
}

func runtimeCandidateCorrectionJSONTypesCompatible(actual, expected string) bool {
	if actual == expected {
		return true
	}
	return actual == "number" && expected == "integer"
}

// RuntimeCandidateCorrectionObjectivesEqual compares the normalized bounded
// objectives carried by a failure diagnostic and its detached correction.
// It is shared by both sides of the EventHub boundary so producer and consumer
// cannot silently adopt different lineage rules.
func RuntimeCandidateCorrectionObjectivesEqual(left, right []RuntimeCandidateCorrectionObjective) bool {
	left = (&RuntimeCandidateFailureDiagnostic{Objectives: append([]RuntimeCandidateCorrectionObjective(nil), left...)}).Normalized().Objectives
	right = (&RuntimeCandidateFailureDiagnostic{Objectives: append([]RuntimeCandidateCorrectionObjective(nil), right...)}).Normalized().Objectives
	if len(left) != len(right) {
		return false
	}
	for idx := range left {
		if left[idx] != right[idx] {
			return false
		}
	}
	return true
}

// ValidateRuntimeCandidateCorrectionAgainstObservation validates the complete
// cross-owner binding for one SM-3 attempt-1 correction. The Orchestrator owns
// disposition and witness selection; this pure contract proves that the LLM
// owner received exactly the manifest-bound objectives/witness sealed for the
// observed rejection. Manifest-specific field authorization remains an
// additional consumer check because the observation intentionally contains no
// private candidate frontier.
func ValidateRuntimeCandidateCorrectionAgainstObservation(
	observation RuntimeCandidateCorrectionObservation,
	manifestHash string,
	objectives []RuntimeCandidateCorrectionObjective,
	witness RuntimeCandidateCorrectionWitness,
) error {
	observation = observation.Normalized()
	if err := observation.Validate(); err != nil {
		return err
	}
	manifestHash = strings.TrimSpace(manifestHash)
	objectives = (&RuntimeCandidateFailureDiagnostic{Objectives: append([]RuntimeCandidateCorrectionObjective(nil), objectives...)}).Normalized().Objectives
	witness = witness.Normalized()
	if manifestHash == "" || len(objectives) == 0 {
		return fmt.Errorf("runtime candidate correction requires manifest-bound objectives")
	}
	if err := witness.Validate(); err != nil {
		return err
	}
	diagnostic := observation.Diagnostic.Normalized()
	if diagnostic.ManifestHash != manifestHash {
		return fmt.Errorf("runtime candidate correction observation manifest identity is stale")
	}
	if !RuntimeCandidateCorrectionObjectivesEqual(objectives, diagnostic.Objectives) {
		return fmt.Errorf("runtime candidate correction objectives differ from observation")
	}
	expectedHash := StableRuntimeCandidateSealedCorrectionHash(manifestHash, objectives, &witness)
	if expectedHash == "" || expectedHash != observation.SealedCorrectionHash {
		return fmt.Errorf("runtime candidate correction differs from sealed observation authority")
	}
	if err := validateRuntimeCandidateCorrectionWitnessAgainstObservation(observation, witness); err != nil {
		return err
	}
	return validateRuntimeCandidateCorrectionObjectiveWitnessCompatibility(objectives, witness)
}

// validateRuntimeCandidateCorrectionObjectiveWitnessCompatibility closes the
// "both sides made the same mapping error" gap. Objective equality proves
// lineage, while this matrix proves that the bounded objective vocabulary can
// actually be witnessed by the selected structural/semantic dimension.
func validateRuntimeCandidateCorrectionObjectiveWitnessCompatibility(objectives []RuntimeCandidateCorrectionObjective, witness RuntimeCandidateCorrectionWitness) error {
	objectives = (&RuntimeCandidateFailureDiagnostic{Objectives: append([]RuntimeCandidateCorrectionObjective(nil), objectives...)}).Normalized().Objectives
	hasAny := func(wanted ...RuntimeCandidateCorrectionObjective) bool {
		for _, objective := range objectives {
			for _, candidate := range wanted {
				if objective == candidate {
					return true
				}
			}
		}
		return false
	}
	allowsOnly := func(allowed ...RuntimeCandidateCorrectionObjective) bool {
		for _, objective := range objectives {
			found := false
			for _, candidate := range allowed {
				if objective == candidate {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	compatible := false
	switch witness.Dimension {
	case RuntimeCandidateCorrectionWitnessRequiredOperations:
		compatible = len(objectives) == 1 && objectives[0] == RuntimeCandidateCorrectionSupplyRequiredOperations
	case RuntimeCandidateCorrectionWitnessParameterCardinality:
		compatible = len(objectives) == 1 && objectives[0] == RuntimeCandidateCorrectionConsolidateParameters
	case RuntimeCandidateCorrectionWitnessParameterEntryEncoding:
		compatible = len(objectives) == 1 && objectives[0] == RuntimeCandidateCorrectionReencodeParameterEntries
	case RuntimeCandidateCorrectionWitnessOwnerConstraint:
		compatible = len(objectives) == 1 && objectives[0] == RuntimeCandidateCorrectionConformOwnerConstraint
	case RuntimeCandidateCorrectionWitnessOperationValueRule:
		compatible = len(objectives) == 1 && objectives[0] == RuntimeCandidateCorrectionSatisfyOperationValueRule
	case RuntimeCandidateCorrectionWitnessOperationSetCardinality:
		compatible = len(objectives) == 1 && objectives[0] == RuntimeCandidateCorrectionConsolidateOperationSet
	case RuntimeCandidateCorrectionWitnessSchemaField:
		compatible = hasAny(RuntimeCandidateCorrectionSupplyRequiredField, RuntimeCandidateCorrectionRemoveForbiddenField) &&
			allowsOnly(
				RuntimeCandidateCorrectionSupplyRequiredField,
				RuntimeCandidateCorrectionRemoveForbiddenField,
				RuntimeCandidateCorrectionSatisfyCoverage,
				RuntimeCandidateCorrectionSatisfyDependency,
			)
	case RuntimeCandidateCorrectionWitnessOperationKind:
		compatible = hasAny(RuntimeCandidateCorrectionSelectOperationKind, RuntimeCandidateCorrectionChangeReplayedShape, RuntimeCandidateCorrectionSelectDurableEffect) &&
			allowsOnly(
				RuntimeCandidateCorrectionSelectOperationKind,
				RuntimeCandidateCorrectionChangeReplayedShape,
				RuntimeCandidateCorrectionSelectDurableEffect,
				RuntimeCandidateCorrectionSatisfyCoverage,
				RuntimeCandidateCorrectionSatisfyDependency,
			)
	case RuntimeCandidateCorrectionWitnessTarget:
		compatible = hasAny(RuntimeCandidateCorrectionReplaceTarget, RuntimeCandidateCorrectionChangeReplayedShape) &&
			allowsOnly(
				RuntimeCandidateCorrectionReplaceTarget,
				RuntimeCandidateCorrectionChangeReplayedShape,
				RuntimeCandidateCorrectionSatisfyCoverage,
				RuntimeCandidateCorrectionSatisfyDependency,
			)
	case RuntimeCandidateCorrectionWitnessEvidenceBinding:
		compatible = hasAny(RuntimeCandidateCorrectionSelectEvidenceBinding, RuntimeCandidateCorrectionChangeReplayedShape) &&
			allowsOnly(
				RuntimeCandidateCorrectionSelectEvidenceBinding,
				RuntimeCandidateCorrectionChangeReplayedShape,
				RuntimeCandidateCorrectionSatisfyCoverage,
				RuntimeCandidateCorrectionSatisfyDependency,
			)
	case RuntimeCandidateCorrectionWitnessVariant, RuntimeCandidateCorrectionWitnessClosedParameter:
		compatible = hasAny(RuntimeCandidateCorrectionChangeReplayedShape, RuntimeCandidateCorrectionSelectDurableEffect) &&
			allowsOnly(
				RuntimeCandidateCorrectionChangeReplayedShape,
				RuntimeCandidateCorrectionSelectDurableEffect,
				RuntimeCandidateCorrectionSatisfyCoverage,
				RuntimeCandidateCorrectionSatisfyDependency,
			)
	case RuntimeCandidateCorrectionWitnessValidationRecipe:
		compatible = hasAny(RuntimeCandidateCorrectionChangeReplayedShape) &&
			allowsOnly(
				RuntimeCandidateCorrectionChangeReplayedShape,
				RuntimeCandidateCorrectionSatisfyCoverage,
				RuntimeCandidateCorrectionSatisfyDependency,
			)
	}
	if !compatible {
		return fmt.Errorf("runtime candidate correction objectives are incompatible with witness dimension %q", witness.Dimension)
	}
	return nil
}

// ValidateRuntimeCandidateFailureCorrectionPair is the persisted SM-3 fence.
// It rejects a structurally valid directive whose witness describes a
// different failure before an attempt record can survive CAS/recovery.
func ValidateRuntimeCandidateFailureCorrectionPair(failure *RuntimeCandidateFailure, correction *RuntimeCandidateCorrectionDirective) error {
	if failure == nil || correction == nil {
		return fmt.Errorf("runtime candidate failure and correction must be paired")
	}
	sealed := correction.Normalized()
	if err := sealed.Validate(); err != nil {
		return err
	}
	if sealed.Disposition == RuntimeCandidateCorrectionRejectedFinal {
		return nil
	}
	if sealed.Witness == nil {
		return fmt.Errorf("runtime candidate correctable failure requires a witness")
	}
	observation := RuntimeCandidateCorrectionObservation{
		Class:      failure.Class,
		Code:       failure.Code,
		Signature:  failure.Signature,
		TargetRefs: append([]string(nil), failure.TargetRefs...),
		Diagnostic: failure.Diagnostic.Clone(),
		SealedCorrectionHash: StableRuntimeCandidateSealedCorrectionHash(
			sealed.ManifestHash, sealed.Objectives, sealed.Witness,
		),
	}
	return ValidateRuntimeCandidateCorrectionAgainstObservation(
		observation, sealed.ManifestHash, sealed.Objectives, *sealed.Witness,
	)
}

func validateRuntimeCandidateCorrectionWitnessAgainstObservation(observation RuntimeCandidateCorrectionObservation, witness RuntimeCandidateCorrectionWitness) error {
	diagnostic := observation.Diagnostic.Normalized()
	witness = witness.Normalized()
	if rejected, requiredFieldCorrection := RuntimeCandidateRequiredFieldCorrectionRejectedValue(diagnostic); requiredFieldCorrection {
		if witness.Dimension != RuntimeCandidateCorrectionWitnessSchemaField || witness.Path != diagnostic.Path ||
			witness.RejectedValue != rejected || witness.AlternativeValue != runtimeCandidateCorrectionFieldPresent ||
			!RuntimeCandidateCorrectionObjectivesEqual(diagnostic.Objectives, []RuntimeCandidateCorrectionObjective{RuntimeCandidateCorrectionSupplyRequiredField}) {
			return fmt.Errorf("runtime candidate required-field correction requires schema-only authority")
		}
	}
	if diagnostic.RejectedShapeHash != "" && witness.RejectedShapeHash != diagnostic.RejectedShapeHash {
		return fmt.Errorf("runtime candidate correction witness rejected shape %q differs from observation %q", witness.RejectedShapeHash, diagnostic.RejectedShapeHash)
	}
	switch witness.Dimension {
	case RuntimeCandidateCorrectionWitnessRequiredOperations:
		if observation.Code != "candidate_schema_invalid" || diagnostic.ViolationKind != RuntimeCandidatePayloadViolationRequiredOperations || !reflect.DeepEqual(diagnostic.RequiredOperations, witness.RequiredOperations) {
			return fmt.Errorf("required operations witness differs from exact rejection")
		}
	case RuntimeCandidateCorrectionWitnessParameterCardinality:
		if observation.Code != "candidate_schema_invalid" || diagnostic.ViolationKind != RuntimeCandidatePayloadViolationParameterCardinality || !sameRuntimeCandidateParameterCardinality(diagnostic.ParameterCardinality, witness.ParameterCardinality) || !witness.ParameterCardinality.MatchesDiagnostic(&diagnostic) {
			return fmt.Errorf("parameter cardinality witness differs from exact observation")
		}
	case RuntimeCandidateCorrectionWitnessSchemaField:
		return validateRuntimeCandidateSchemaWitnessAgainstObservation(diagnostic, witness)
	case RuntimeCandidateCorrectionWitnessParameterEntryEncoding:
		if observation.Code != "candidate_schema_invalid" ||
			diagnostic.ViolationKind != RuntimeCandidatePayloadViolationParameterEntryEncoding ||
			!runtimeCandidateCorrectionHasObjective(diagnostic.Objectives, RuntimeCandidateCorrectionReencodeParameterEntries) ||
			witness.Path != "$.operations" ||
			!sameRuntimeCandidateParameterEntryEncodings(diagnostic.ParameterEntryEncodings, witness.ParameterEntryEncodings) {
			return fmt.Errorf("runtime candidate parameter-entry correction witness differs from observation")
		}
	case RuntimeCandidateCorrectionWitnessOwnerConstraint:
		if observation.Code != "candidate_owner_constraint_nonconformant" ||
			diagnostic.Path != witness.Path || diagnostic.Actual != witness.RejectedValue ||
			diagnostic.ConstraintRef != witness.ConstraintRef || diagnostic.RequiredShape != witness.AlternativeValue ||
			diagnostic.RejectedShapeHash != "" ||
			!runtimeCandidateCorrectionHasObjective(diagnostic.Objectives, RuntimeCandidateCorrectionConformOwnerConstraint) {
			return fmt.Errorf("runtime candidate owner-constraint correction witness differs from observation")
		}
	case RuntimeCandidateCorrectionWitnessOperationValueRule:
		if observation.Code != "candidate_operation_value_rule_nonconformant" ||
			diagnostic.Path != witness.Path || diagnostic.Actual != witness.RejectedValue ||
			diagnostic.ConstraintRef != witness.ConstraintRef || diagnostic.RequiredShape != witness.AlternativeValue ||
			diagnostic.RejectedShapeHash != "" ||
			!runtimeCandidateCorrectionHasObjective(diagnostic.Objectives, RuntimeCandidateCorrectionSatisfyOperationValueRule) {
			return fmt.Errorf("runtime candidate operation-value-rule correction witness differs from observation")
		}
	case RuntimeCandidateCorrectionWitnessOperationSetCardinality:
		if observation.Code != "candidate_owner_target_effect_overlap" || diagnostic.Path != "$.operations" ||
			diagnostic.OperationSetViolation == nil || witness.OperationSetViolation == nil ||
			!reflect.DeepEqual(diagnostic.OperationSetViolation.Normalized(), witness.OperationSetViolation.Normalized()) ||
			diagnostic.Actual != witness.RejectedValue ||
			!runtimeCandidateCorrectionHasObjective(diagnostic.Objectives, RuntimeCandidateCorrectionConsolidateOperationSet) {
			return fmt.Errorf("runtime candidate operation-set correction witness differs from observation")
		}
	default:
		// Semantic alternatives come from the Orchestrator-private candidate
		// frontier. The observation can nevertheless prove that the rejected
		// path, value and shape are the same facts used to select the witness.
		if diagnostic.Path != "" && witness.Path != diagnostic.Path {
			return fmt.Errorf("runtime candidate correction witness path differs from observation")
		}
		if diagnostic.Actual != "" && witness.RejectedValue != diagnostic.Actual {
			return fmt.Errorf("runtime candidate correction witness rejected value differs from observation")
		}
		if diagnostic.RejectedShapeHash == "" || witness.RejectedShapeHash != diagnostic.RejectedShapeHash {
			return fmt.Errorf("runtime candidate semantic correction witness lacks observed rejected shape")
		}
	}
	return nil
}

func validateRuntimeCandidateSchemaWitnessAgainstObservation(diagnostic RuntimeCandidateFailureDiagnostic, witness RuntimeCandidateCorrectionWitness) error {
	if witness.OperationKind != "" || witness.Path != diagnostic.Path || witness.Path == "" {
		return fmt.Errorf("runtime candidate schema correction witness path differs from observation")
	}
	field := runtimeCandidateCorrectionPathField(witness.Path)
	if field == "" {
		return fmt.Errorf("runtime candidate schema correction witness has no typed field")
	}
	requires := runtimeCandidateCorrectionDiagnosticRequiresField(diagnostic, field)
	forbids := runtimeCandidateCorrectionDiagnosticContains(diagnostic.Forbidden, field) ||
		(diagnostic.Actual == field && len(diagnostic.Allowed) != 0 && !runtimeCandidateCorrectionDiagnosticContains(diagnostic.Allowed, field))
	switch {
	case witness.AlternativeValue == runtimeCandidateCorrectionFieldPresent:
		if witness.Path == "$.externalDependency" && diagnostic.Actual == "invalid_external_dependency" && len(diagnostic.Required) > 0 && witness.RejectedValue == diagnostic.Actual {
			break
		}
		rejected, correctable := RuntimeCandidateRequiredFieldCorrectionRejectedValue(diagnostic)
		if !requires || !correctable || witness.RejectedValue != rejected {
			return fmt.Errorf("runtime candidate schema correction witness does not prove a required field")
		}
	case witness.AlternativeValue == runtimeCandidateCorrectionFieldAbsent:
		if targetField, rejectedVal, forbiddenOK := RuntimeCandidateForbiddenSchemaFieldCorrection(diagnostic); forbiddenOK && targetField != "" {
			if diagnostic.Actual != "" && witness.RejectedValue != rejectedVal && witness.RejectedValue != targetField {
				return fmt.Errorf("runtime candidate schema correction rejected value differs from observation")
			}
		} else {
			if !forbids {
				return fmt.Errorf("runtime candidate schema correction witness does not prove a forbidden field")
			}
			if diagnostic.Actual != "" && witness.RejectedValue != diagnostic.Actual && witness.RejectedValue != field {
				return fmt.Errorf("runtime candidate schema correction rejected value differs from observation")
			}
		}
	case strings.HasPrefix(witness.AlternativeValue, runtimeCandidateCorrectionValueAbsent):
		removed := strings.TrimPrefix(witness.AlternativeValue, runtimeCandidateCorrectionValueAbsent)
		if removed == "" || diagnostic.Actual != removed || witness.RejectedValue != diagnostic.Actual || !forbids {
			return fmt.Errorf("runtime candidate schema correction witness does not prove removed value")
		}
	case witness.Path == "$."+field && (field == "focusId" || field == "coverageWorkItemIds" || field == "disposition"):
		if diagnostic.Actual == "" || witness.RejectedValue != diagnostic.Actual || witness.AlternativeValue == "" || witness.AlternativeValue == witness.RejectedValue {
			return fmt.Errorf("runtime candidate top-level value correction witness differs from observation")
		}
		if field == "coverageWorkItemIds" {
			parts := strings.Split(witness.AlternativeValue, ",")
			valid := false
			for _, part := range parts {
				id := strings.TrimSpace(part)
				if id == "" {
					continue
				}
				if !runtimeCandidateCorrectionDiagnosticContains(diagnostic.Required, id) && !runtimeCandidateCorrectionDiagnosticContains(diagnostic.Allowed, id) {
					return fmt.Errorf("runtime candidate coverageWorkItemIds correction witness includes undeclared coverage id %q", id)
				}
				valid = true
			}
			if !valid {
				return fmt.Errorf("runtime candidate coverageWorkItemIds correction witness is empty")
			}
		} else if !runtimeCandidateCorrectionDiagnosticContains(diagnostic.Allowed, witness.AlternativeValue) {
			return fmt.Errorf("runtime candidate top-level value correction witness alternative %q is not allowed", witness.AlternativeValue)
		}
	default:
		return fmt.Errorf("runtime candidate schema correction witness has undeclared alternative")
	}
	if witness.RejectedShapeHash != "" && witness.RejectedShapeHash != diagnostic.RejectedShapeHash {
		return fmt.Errorf("runtime candidate schema correction rejected shape %q differs from observation %q", witness.RejectedShapeHash, diagnostic.RejectedShapeHash)
	}
	return nil
}

func runtimeCandidateCorrectionDiagnosticRequiresField(diagnostic RuntimeCandidateFailureDiagnostic, field string) bool {
	if runtimeCandidateCorrectionDiagnosticContains(diagnostic.Required, field) {
		return true
	}
	actual := strings.TrimSpace(diagnostic.Actual)
	for _, prefix := range []string{"missing_", "empty_"} {
		if !strings.HasPrefix(actual, prefix) {
			continue
		}
		left := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(strings.TrimPrefix(actual, prefix)))
		right := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(strings.TrimSpace(field)))
		if left != "" && left == right {
			return true
		}
	}
	return false
}

func runtimeCandidateCorrectionHasObjective(values []RuntimeCandidateCorrectionObjective, wanted RuntimeCandidateCorrectionObjective) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func runtimeCandidateCorrectionDiagnosticContains(values []string, wanted string) bool {
	wanted = strings.TrimSpace(wanted)
	for _, value := range values {
		if strings.TrimSpace(value) == wanted {
			return true
		}
	}
	return false
}

func runtimeCandidateCorrectionPathField(path string) string {
	path = strings.TrimSpace(path)
	if marker := strings.LastIndex(path, "[name="); marker >= 0 {
		value := path[marker+len("[name="):]
		if end := strings.Index(value, "]"); end >= 0 {
			return strings.TrimSpace(value[:end])
		}
	}
	if dot := strings.LastIndex(path, "."); dot >= 0 && dot+1 < len(path) {
		return strings.TrimSpace(path[dot+1:])
	}
	return ""
}
