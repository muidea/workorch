package workorchruntimecontract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// RuntimeCandidatePayloadDiagnostic is a pure, machine-actionable description
// of a provider payload rejected at the strict DTO boundary. It carries no
// aggregate state and does not choose retry/action; SM-3 classifies it after
// the LLM owner returns the error.
type RuntimeCandidatePayloadDiagnostic struct {
	RequiredOperations      *RuntimeCandidateRequiredOperationsViolation
	Path                    string
	Actual                  string
	Allowed                 []string
	Required                []string
	Forbidden               []string
	ConstraintRef           string
	RequiredShape           string
	WireRule                *RuntimeCandidateWireRuleIdentity
	ViolationKind           RuntimeCandidatePayloadViolationKind
	ParameterEntryEncodings []RuntimeCandidateParameterEntryEncodingViolation
	ParameterCardinality    *RuntimeCandidateParameterCardinalityViolation
	SemanticViolations      []RuntimeSemanticContractViolation
	Cause                   error
}

func (d *RuntimeCandidatePayloadDiagnostic) Error() string {
	if d == nil {
		return "runtime candidate payload is invalid"
	}
	parts := []string{"runtime candidate payload diagnostic"}
	if d.Path != "" {
		parts = append(parts, "path="+d.Path)
	}
	if d.Actual != "" {
		parts = append(parts, "actual="+d.Actual)
	}
	if len(d.Allowed) > 0 {
		parts = append(parts, "allowed="+strings.Join(d.Allowed, ","))
	}
	if len(d.Required) > 0 {
		parts = append(parts, "required="+strings.Join(d.Required, ","))
	}
	if len(d.Forbidden) > 0 {
		parts = append(parts, "forbidden="+strings.Join(d.Forbidden, ","))
	}
	if d.Cause != nil {
		parts = append(parts, "cause="+d.Cause.Error())
	}
	return strings.Join(parts, "; ")
}

func (d *RuntimeCandidatePayloadDiagnostic) Unwrap() error {
	if d == nil {
		return nil
	}
	return d.Cause
}

// RuntimeCandidateFailureDiagnosticFromPayloadDiagnostic deliberately drops
// Cause. Cause may contain provider/private decoder text; the remaining fields
// are the sealed-manifest facts a correction renderer may safely expose.
func RuntimeCandidateFailureDiagnosticFromPayloadDiagnostic(value *RuntimeCandidatePayloadDiagnostic) *RuntimeCandidateFailureDiagnostic {
	if value == nil {
		return nil
	}
	return (&RuntimeCandidateFailureDiagnostic{
		RequiredOperations:      value.RequiredOperations.Clone(),
		Path:                    value.Path,
		Actual:                  value.Actual,
		Allowed:                 append([]string(nil), value.Allowed...),
		Required:                append([]string(nil), value.Required...),
		Forbidden:               append([]string(nil), value.Forbidden...),
		ConstraintRef:           value.ConstraintRef,
		RequiredShape:           value.RequiredShape,
		WireRule:                value.WireRule.Clone(),
		ViolationKind:           value.ViolationKind,
		ParameterEntryEncodings: cloneRuntimeCandidateParameterEntryEncodings(value.ParameterEntryEncodings),
		ParameterCardinality:    value.ParameterCardinality.Clone(),
	}).Clone()
}

// DecodeRuntimeCandidatePayloadWithManifest keeps strict JSON decoding while
// deriving dynamic operation diagnostics from one sealed manifest. The helper
// is deliberately pure: it neither reads owner facts nor mutates attempts.
func DecodeRuntimeCandidatePayloadWithManifest(manifest RuntimeCandidateContractManifest, payload []byte) (RuntimeCandidate, error) {
	manifest = manifest.Normalized()
	if manifest.Revision != RuntimeCandidateContractManifestRevision || manifest.Hash == "" ||
		manifest.Hash != StableRuntimeCandidateContractManifestHash(manifest) {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$", Actual: "unsealed_manifest", Cause: fmt.Errorf("runtime candidate contract manifest is invalid")}
	}
	if err := ValidateRuntimeCandidateManifestOperationCardinality(manifest); err != nil {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "invalid_max_operation_count", Cause: err}
	}
	if manifest.EffectPolicy.State != manifest.State {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.effectPolicy.state", Actual: string(manifest.EffectPolicy.State), Allowed: []string{string(manifest.State)}, Cause: fmt.Errorf("runtime candidate effect policy state does not match manifest")}
	}
	if err := manifest.EffectPolicy.Validate(); err != nil {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.effectPolicy", Actual: "invalid", Cause: err}
	}
	if err := validateRuntimeCandidateManifestOperationWireFields(manifest); err != nil {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "invalid_operation_fields", Cause: err}
	}
	compiledPayload := payload
	var selectedWireRules []RuntimeCandidateWireRuleIdentity
	if manifest.State == ConvergenceStateNeedStateChange || manifest.State == ConvergenceStateNeedValidation {
		var err error
		compiledPayload, selectedWireRules, err = compileRuntimeCandidateProviderWirePayload(manifest, payload)
		if err != nil {
			return RuntimeCandidate{}, err
		}
	}
	candidate, err := DecodeRuntimeCandidatePayload(manifest.State, compiledPayload)
	if err != nil {
		return RuntimeCandidate{}, runtimeCandidatePayloadDiagnosticWithSelectedWireRule(runtimeCandidatePayloadDecodeDiagnostic(manifest, compiledPayload, err), selectedWireRules)
	}
	if err := validateRuntimeCandidatePayloadManifest(manifest, compiledPayload, candidate); err != nil {
		// The strictly decoded value is returned together with the manifest
		// diagnostic. Orchestrator may persist it only as a failed-attempt
		// correction frontier; it is never admitted as proposal or dispatch
		// authority until a later document passes this same boundary.
		return candidate, runtimeCandidatePayloadDiagnosticWithSelectedWireRule(err, selectedWireRules)
	}
	derived, err := DeriveRuntimeCandidateOperationAuthority(manifest, candidate)
	if err != nil {
		var d *RuntimeCandidatePayloadDiagnostic
		if errors.As(err, &d) && d.RequiredOperations != nil {
			if runtimeCandidateCardinalityUniqueObjectKeys(payload) {
				d.RequiredOperations.DocumentSHA256 = cardinalitySHA(payload)
				d.RequiredOperations.DocumentBytes = len(payload)
			} else {
				d.RequiredOperations = nil
				d.ViolationKind = ""
			}
		}
		return candidate, runtimeCandidatePayloadDiagnosticWithSelectedWireRule(err, selectedWireRules)
	}
	if err := ValidateRuntimeCandidateAgainstManifest(manifest, derived); err != nil {
		return derived, err
	}
	return derived, nil
}

// compileRuntimeCandidateProviderWirePayload applies only values sealed by the
// manifest-derived wire contract. It rejects provider echoes of fixed fields,
// then produces the existing full candidate DTO for the one manifest evaluator.
// This is deterministic compilation, not JSON repair: malformed framing,
// unknown fields and missing provider choices are rejected before any value is
// added.
func compileRuntimeCandidateProviderWirePayload(manifest RuntimeCandidateContractManifest, payload []byte) ([]byte, []RuntimeCandidateWireRuleIdentity, error) {
	wire, err := BuildRuntimeCandidateWireContract(manifest)
	if err != nil {
		return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: "$", Actual: "invalid_wire_contract", Cause: err}
	}
	var envelope runtimeCandidateProviderWireEnvelope
	if err := strictDecodeRuntimeCandidatePayload(payload, &envelope); err != nil {
		return nil, nil, runtimeCandidatePayloadDecodeDiagnostic(manifest, payload, err)
	}
	var rawEnvelope map[string]json.RawMessage
	if err := json.Unmarshal(payload, &rawEnvelope); err != nil {
		return nil, nil, runtimeCandidatePayloadDecodeDiagnostic(manifest, payload, err)
	}
	rawOperations, present := rawEnvelope["operations"]
	if !present {
		return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "missing_operations", Required: []string{"operations"}, Allowed: append([]string(nil), manifest.AllowedTopLevelFields...)}
	}
	if value := bytes.TrimSpace(rawOperations); len(value) == 0 || value[0] != '[' {
		return nil, nil, runtimeCandidateRequiredArrayDiagnostic("$.operations", "operations", rawOperations)
	}
	if len(envelope.Operations) > manifest.MaxOperationCount {
		return nil, nil, validateRuntimeCandidateOperationCount(manifest, len(envelope.Operations))
	}
	compiled := runtimeCandidateCompiledWireEnvelope{Operations: make([]map[string]json.RawMessage, 0, len(envelope.Operations))}
	selectedWireRules := make([]RuntimeCandidateWireRuleIdentity, 0, len(envelope.Operations))
	for index, rawOperation := range envelope.Operations {
		operation, selectedWireRule, err := compileRuntimeCandidateProviderWireOperation(wire, rawOperation, index)
		if err != nil {
			var diagnostic *RuntimeCandidatePayloadDiagnostic
			if errors.As(err, &diagnostic) && strings.HasPrefix(diagnostic.Actual, "duplicate_") && strings.Contains(diagnostic.Path, ".parameters[") {
				if fact := runtimeCandidatePayloadParameterCardinality(manifest, wire, payload, envelope); fact != nil {
					diagnostic.ParameterCardinality = fact
					diagnostic.ViolationKind = RuntimeCandidatePayloadViolationParameterCardinality
				}
			}
			return nil, nil, err
		}
		compiled.Operations = append(compiled.Operations, operation)
		selectedWireRules = append(selectedWireRules, *selectedWireRule)
	}
	encoded, err := json.Marshal(compiled)
	if err != nil {
		return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: "$", Actual: "wire_compile_failed", Cause: err}
	}
	return encoded, selectedWireRules, nil
}

type runtimeCandidateProviderWireEnvelope struct {
	Operations []json.RawMessage `json:"operations"`
}

type runtimeCandidateCompiledWireEnvelope struct {
	Operations []map[string]json.RawMessage `json:"operations"`
}

var runtimeCandidateKnownOperationWireFields = map[string]bool{
	"kind":                 true,
	"requiredOperationRef": true,
	"bindingRefs":          true,
	"targetRefs":           true,
	"parameters":           true,
}

func isRawJSONEmptyArray(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return false
	}
	var items []json.RawMessage
	return json.Unmarshal(trimmed, &items) == nil && items != nil && len(items) == 0
}

func compileRuntimeCandidateProviderWireOperation(wire RuntimeCandidateWireContract, rawOperation json.RawMessage, index int) (map[string]json.RawMessage, *RuntimeCandidateWireRuleIdentity, error) {
	compiled, identity, err := compileRuntimeCandidateProviderWireOperationHeader(wire, rawOperation, index)
	if err != nil {
		return nil, nil, err
	}
	rule, _ := runtimeCandidateWireRuleForIdentitySelector(wire, identity.RequiredOperationRef, identity.OperationKind)
	if err := compileRuntimeCandidateWireParameters(compiled, rule, fmt.Sprintf("$.operations[%d]", index), identity); err != nil {
		return nil, nil, err
	}
	for _, field := range rule.RequiredProviderFields {
		if field != "targetRefs" && field != "bindingRefs" {
			continue
		}
		if rawVal, ok := compiled[field]; ok && isRawJSONNull(rawVal) {
			return nil, nil, runtimeCandidatePayloadDiagnosticWithWireRule(
				runtimeCandidateRequiredArrayDiagnostic(fmt.Sprintf("$.operations[%d].%s", index, field), field, rawVal),
				identity,
			)
		}
	}
	return compiled, identity, nil
}

// Header compilation selects authority but deliberately performs no parameter
// admission. The complete-document diagnostic collector uses the same selector.
func compileRuntimeCandidateProviderWireOperationHeader(wire RuntimeCandidateWireContract, rawOperation json.RawMessage, index int) (map[string]json.RawMessage, *RuntimeCandidateWireRuleIdentity, error) {
	path := fmt.Sprintf("$.operations[%d]", index)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rawOperation, &raw); err != nil || raw == nil {
		return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path, Actual: "not_object", Cause: err}
	}
	ref, hasRef := runtimeCandidateWireRawString(raw, "requiredOperationRef")
	kind, hasKind := runtimeCandidateWireRawString(raw, "kind")
	var rule RuntimeCandidateWireOperationRule
	var found bool
	switch {
	case hasRef && ref != "":
		rule, found = RuntimeCandidateWireRuleForRequiredOperation(wire, ref)
		if !found {
			return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path + ".requiredOperationRef", Actual: ref, Allowed: runtimeCandidateWireRequiredRefs(wire)}
		}
	case hasRef:
		return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path + ".requiredOperationRef", Actual: "empty_requiredOperationRef", Required: []string{"non-empty requiredOperationRef"}}
	case hasKind && kind != "":
		rule, found = RuntimeCandidateWireRuleForAuxiliaryKind(wire, kind)
		if !found {
			if len(runtimeCandidateWireRequiredRefs(wire)) != 0 {
				return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path + ".requiredOperationRef", Actual: "missing_requiredOperationRef", Required: runtimeCandidateWireRequiredRefs(wire)}
			}
			return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path + ".kind", Actual: kind, Allowed: runtimeCandidateWireAuxiliaryKinds(wire)}
		}
	case hasKind:
		return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path + ".kind", Actual: "empty_kind", Required: []string{"non-empty kind"}}
	default:
		if required := runtimeCandidateWireRequiredRefs(wire); len(required) != 0 {
			return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path + ".requiredOperationRef", Actual: "missing_requiredOperationRef", Required: required, Allowed: rule.ProviderFields}
		}
		return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path + ".kind", Actual: "missing_kind", Required: []string{"kind"}, Allowed: runtimeCandidateWireAuxiliaryKinds(wire)}
	}
	rule = rule.Normalized()
	wireRule, err := RuntimeCandidateWireRuleIdentityForOperation(wire, rule, index)
	if err != nil {
		return nil, nil, &RuntimeCandidatePayloadDiagnostic{Path: path, Actual: "invalid_wire_rule_identity", Cause: err}
	}
	for field, rawValue := range raw {
		if !runtimeCandidateWireContains(rule.ProviderFields, field) {
			if field == "parameters" {
				if isRawJSONEmptyArray(rawValue) {
					continue
				}
				if isRawJSONNull(rawValue) {
					return nil, nil, runtimeCandidatePayloadDiagnosticWithWireRule(runtimeCandidateRequiredArrayDiagnostic(path+".parameters", "parameters", rawValue), wireRule)
				}
			} else if runtimeCandidateKnownOperationWireFields[field] && isRawJSONNull(rawValue) {
				continue
			}
			actual := field
			if runtimeCandidateWireRuleDerivesField(rule, field) {
				actual = "locally_derived_" + field
			}
			return nil, nil, runtimeCandidatePayloadDiagnosticWithWireRule(&RuntimeCandidatePayloadDiagnostic{
				Path: path + "." + field, Actual: actual,
				Allowed: append([]string(nil), rule.ProviderFields...), Forbidden: []string{field},
			}, wireRule)
		}
	}
	for _, field := range rule.RequiredProviderFields {
		value, present := raw[field]
		if !present || ((field == "kind" || field == "requiredOperationRef") && (isRawJSONNull(value) || strings.TrimSpace(runtimeCandidatePayloadRawString(value)) == "")) {
			return nil, nil, runtimeCandidatePayloadDiagnosticWithWireRule(&RuntimeCandidatePayloadDiagnostic{Path: path + "." + field, Actual: "missing_" + field, Required: append([]string(nil), rule.RequiredProviderFields...), Allowed: append([]string(nil), rule.ProviderFields...)}, wireRule)
		}
	}

	compiled := make(map[string]json.RawMessage, len(raw)+4)
	for field, value := range raw {
		if !runtimeCandidateWireContains(rule.ProviderFields, field) {
			continue
		}
		if isRawJSONNull(value) && field != "parameters" && !runtimeCandidateWireContains(rule.RequiredProviderFields, field) {
			continue
		}
		compiled[field] = append(json.RawMessage(nil), value...)
	}
	compiled["kind"] = runtimeCandidateWireJSONValue(rule.Kind)
	if rule.RequiredOperationRef != "" {
		compiled["requiredOperationRef"] = runtimeCandidateWireJSONValue(rule.RequiredOperationRef)
	}
	if len(rule.DerivedBindingRefs) != 0 {
		compiled["bindingRefs"] = runtimeCandidateWireJSONValue(rule.DerivedBindingRefs)
	}
	if len(rule.DerivedTargetRefs) != 0 {
		compiled["targetRefs"] = runtimeCandidateWireJSONValue(rule.DerivedTargetRefs)
	}
	return compiled, wireRule, nil
}

func runtimeCandidateWireRuleDerivesField(rule RuntimeCandidateWireOperationRule, field string) bool {
	switch strings.TrimSpace(field) {
	case "kind":
		return rule.RequiredSlot()
	case "bindingRefs":
		return len(rule.DerivedBindingRefs) != 0
	case "targetRefs":
		return len(rule.DerivedTargetRefs) != 0
	default:
		return false
	}
}

func compileRuntimeCandidateWireParameters(compiled map[string]json.RawMessage, rule RuntimeCandidateWireOperationRule, path string, wireRule *RuntimeCandidateWireRuleIdentity) error {
	derivedNames := make(map[string]struct{}, len(rule.DerivedParameters))
	for _, name := range rule.DerivedParameterNames() {
		derivedNames[name] = struct{}{}
	}
	parameters := make([]json.RawMessage, 0, len(rule.DerivedParameters)+len(rule.ProviderParameterNames))
	if raw, found := compiled["parameters"]; found {
		if value := bytes.TrimSpace(raw); len(value) == 0 || value[0] != '[' {
			return runtimeCandidatePayloadDiagnosticWithWireRule(runtimeCandidateRequiredArrayDiagnostic(path+".parameters", "parameters", raw), wireRule)
		}
		if err := json.Unmarshal(raw, &parameters); err != nil {
			return runtimeCandidatePayloadDiagnosticWithWireRule(&RuntimeCandidatePayloadDiagnostic{Path: path + ".parameters", Actual: "array", Required: []string{"parameters"}, Allowed: []string{"array"}, Cause: err}, wireRule)
		}
		seen := make(map[string]struct{}, len(parameters))
		for parameterIndex, rawParameter := range parameters {
			var parameter map[string]json.RawMessage
			if err := json.Unmarshal(rawParameter, &parameter); err != nil || parameter == nil {
				return runtimeCandidatePayloadDiagnosticWithWireRule(&RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("%s.parameters[%d]", path, parameterIndex), Actual: "not_object", Cause: err}, wireRule)
			}
			name := strings.TrimSpace(runtimeCandidatePayloadRawString(parameter["name"]))
			if _, fixed := derivedNames[name]; fixed {
				return runtimeCandidatePayloadDiagnosticWithWireRule(&RuntimeCandidatePayloadDiagnostic{
					Path: fmt.Sprintf("%s.parameters[%d].name", path, parameterIndex), Actual: "locally_derived_parameter_" + name,
					Allowed: append([]string(nil), rule.ProviderParameterNames...), Forbidden: []string{name},
				}, wireRule)
			}
			if _, duplicate := seen[name]; duplicate && name != "" {
				return runtimeCandidatePayloadDiagnosticWithWireRule(&RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("%s.parameters[%d].name", path, parameterIndex), Actual: "duplicate_" + name, Allowed: append([]string(nil), rule.ProviderParameterNames...)}, wireRule)
			}
			seen[name] = struct{}{}
		}
	}
	for _, parameter := range rule.DerivedParameters {
		parameters = append(parameters, runtimeCandidateWireJSONValue(runtimeCandidateWireParameterPayload(parameter)))
	}
	if len(rule.TargetParameterBindings) != 0 {
		var targets []string
		// Invalid target syntax/membership/cardinality belongs to the existing
		// strict target boundary below, including its failed-candidate frontier.
		// Never invent a preimage or replace that diagnostic with a compiler error.
		if err := json.Unmarshal(compiled["targetRefs"], &targets); err == nil {
			derived, err := runtimeTargetDerivedParameters(rule.TargetParameterBindings, normalizeStrings(targets))
			if err == nil {
				for _, parameter := range derived {
					parameters = append(parameters, runtimeCandidateWireJSONValue(runtimeCandidateWireParameterPayload(parameter)))
				}
			}
		}
	}
	if len(parameters) == 0 {
		delete(compiled, "parameters")
		return nil
	}
	compiled["parameters"] = runtimeCandidateWireJSONValue(parameters)
	return nil
}

func runtimeCandidatePayloadDiagnosticWithWireRule(diagnostic *RuntimeCandidatePayloadDiagnostic, wireRule *RuntimeCandidateWireRuleIdentity) *RuntimeCandidatePayloadDiagnostic {
	if diagnostic == nil || wireRule == nil {
		return diagnostic
	}
	diagnostic.WireRule = wireRule.Clone()
	return diagnostic
}

func runtimeCandidatePayloadDiagnosticWithSelectedWireRule(err error, wireRules []RuntimeCandidateWireRuleIdentity) error {
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic == nil || diagnostic.WireRule != nil {
		return err
	}
	operationIndex, found := runtimeCandidateDiagnosticOperationIndex(diagnostic.Path)
	if !found {
		return err
	}
	for index := range wireRules {
		if wireRules[index].OperationIndex == operationIndex {
			diagnostic.WireRule = wireRules[index].Clone()
			return err
		}
	}
	return err
}

func runtimeCandidateDiagnosticOperationIndex(path string) (int, bool) {
	const marker = "$.operations["
	path = strings.TrimSpace(path)
	if !strings.HasPrefix(path, marker) {
		return 0, false
	}
	value := path[len(marker):]
	end := strings.Index(value, "]")
	if end <= 0 {
		return 0, false
	}
	operationIndex, err := strconv.Atoi(value[:end])
	if err != nil || operationIndex < 0 {
		return 0, false
	}
	return operationIndex, true
}

func runtimeCandidateRequiredArrayDiagnostic(path, field string, raw json.RawMessage) *RuntimeCandidatePayloadDiagnostic {
	return &RuntimeCandidatePayloadDiagnostic{
		Path: path, Actual: runtimeCandidateRawJSONType(raw),
		Required: []string{field}, Allowed: []string{"array"},
	}
}

func runtimeCandidateRawJSONType(raw json.RawMessage) string {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 {
		return "empty"
	}
	if bytes.Equal(value, []byte("null")) {
		return "null"
	}
	switch value[0] {
	case '[':
		return "array"
	case '{':
		return "object"
	case '"':
		return "string"
	case 't', 'f':
		return "boolean"
	default:
		return "number"
	}
}

func runtimeCandidateWireRawString(raw map[string]json.RawMessage, field string) (string, bool) {
	value, found := raw[field]
	if !found || isRawJSONNull(value) {
		return "", false
	}
	return strings.TrimSpace(runtimeCandidatePayloadRawString(value)), true
}

func runtimeCandidateWireJSONValue(value any) json.RawMessage {
	encoded, _ := json.Marshal(value)
	return encoded
}

func runtimeCandidateWireParameterPayload(parameter OperationParameter) runtimeCandidateParameter {
	parameter.Name = strings.TrimSpace(parameter.Name)
	return runtimeCandidateParameter{
		Name: parameter.Name, String: parameter.String, Integer: parameter.Integer,
		Boolean: parameter.Boolean, StringList: append([]string(nil), parameter.StringList...),
	}
}

func runtimeCandidateWireRequiredRefs(contract RuntimeCandidateWireContract) []string {
	ret := make([]string, 0)
	for _, rule := range contract.OperationRules {
		if rule.RequiredOperationRef != "" {
			ret = append(ret, rule.RequiredOperationRef)
		}
	}
	return normalizeStrings(ret)
}

func runtimeCandidateWireAuxiliaryKinds(contract RuntimeCandidateWireContract) []string {
	ret := make([]string, 0)
	for _, rule := range contract.OperationRules {
		if rule.RequiredOperationRef == "" {
			ret = append(ret, rule.Kind)
		}
	}
	return normalizeStrings(ret)
}

// DeriveRuntimeCandidateOperationAuthority deterministically assigns the
// operation identity and dependency graph owned by the sealed candidate
// transaction. Provider documents contribute only operation content and
// requiredOperationRef. Required operations use their normalized manifest
// sequence slot; auxiliary operations use their canonical execution-semantic
// key. Provider array order is never identity authority.
// Existing ID and DependsOn values on an in-process candidate are ignored.
func DeriveRuntimeCandidateOperationAuthority(manifest RuntimeCandidateContractManifest, candidate RuntimeCandidate) (RuntimeCandidate, error) {
	manifest = manifest.Normalized()
	if manifest.Revision != RuntimeCandidateContractManifestRevision || manifest.Hash == "" ||
		manifest.Hash != StableRuntimeCandidateContractManifestHash(manifest) {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$", Actual: "unsealed_manifest", Cause: fmt.Errorf("runtime candidate contract manifest is invalid")}
	}
	if err := ValidateRuntimeCandidateManifestOperationCardinality(manifest); err != nil {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "invalid_max_operation_count", Cause: err}
	}
	if err := validateRuntimeCandidateManifestOperationWireFields(manifest); err != nil {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "invalid_operation_fields", Cause: err}
	}
	if err := validateRequiredOperationVariants(manifest.RequiredOperationSequence); err != nil {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "invalid_required_operation_sequence", Cause: err}
	}
	if manifest.State != ConvergenceStateNeedStateChange && manifest.State != ConvergenceStateNeedValidation {
		return cloneRuntimeCandidate(candidate), nil
	}
	if manifest.State == ConvergenceStateNeedStateChange && candidate.StateChange == nil {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "missing_state_change_operations", Required: []string{"operations"}}
	}
	if manifest.State == ConvergenceStateNeedValidation && candidate.Validation == nil {
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "missing_validation_operations", Required: []string{"operations"}}
	}

	ret := cloneRuntimeCandidate(candidate)
	operations, err := runtimeCandidatePayloadOperations(ret)
	if err != nil {
		return RuntimeCandidate{}, err
	}
	if err := validateRuntimeCandidateOperationCount(manifest, len(operations)); err != nil {
		return RuntimeCandidate{}, err
	}
	type requiredSlot struct {
		requirement RuntimeRequiredOperationVariant
		operationID string
	}
	requiredByRef := make(map[string]requiredSlot, len(manifest.RequiredOperationSequence))
	for ordinal, requirement := range manifest.RequiredOperationSequence {
		requiredByRef[requirement.RequirementID] = requiredSlot{
			requirement: requirement,
			operationID: stableRuntimeCandidateOperationID(manifest.Hash, ordinal, "required", requirement.RequirementID),
		}
	}
	seenRequired := make(map[string]int, len(requiredByRef))
	for index := range operations {
		operation := operations[index].Normalized()
		operation.ID = ""
		operation.DependsOn = nil
		if operation.RequiredOperationRef == "" {
			operations[index] = operation
			continue
		}
		slot, found := requiredByRef[operation.RequiredOperationRef]
		if !found {
			return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{
				Path: fmt.Sprintf("$.operations[%d].requiredOperationRef", index), Actual: operation.RequiredOperationRef,
				Allowed: runtimeCandidateRequiredOperationRefs(manifest.RequiredOperationSequence),
			}
		}
		if previous, duplicate := seenRequired[operation.RequiredOperationRef]; duplicate {
			return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{
				Path: fmt.Sprintf("$.operations[%d].requiredOperationRef", index), Actual: operation.RequiredOperationRef,
				Cause: fmt.Errorf("required operation reference duplicates operations[%d]", previous),
			}
		}
		seenRequired[operation.RequiredOperationRef] = index
		operation.ID = slot.operationID
		operations[index] = operation
	}
	missing := &RuntimeCandidateRequiredOperationsViolation{ManifestHash: manifest.Hash}
	for _, requirement := range manifest.RequiredOperationSequence {
		if _, found := seenRequired[requirement.RequirementID]; !found {
			missing.MissingRefs = append(missing.MissingRefs, requirement.RequirementID)
		}
	}
	if len(missing.MissingRefs) > 0 {
		for _, op := range operations {
			missing.Retained = append(missing.Retained, RuntimeCandidateRetainedOperation{RequiredOperationRef: op.RequiredOperationRef, ValueHash: requiredOperationValueHash(op)})
		}
		return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "missing_required_operation_" + missing.MissingRefs[0], Required: runtimeCandidateRequiredOperationRefs(manifest.RequiredOperationSequence), ViolationKind: RuntimeCandidatePayloadViolationRequiredOperations, RequiredOperations: missing}
	}
	semanticSlots := make(map[string]int, len(operations))
	// Required sequence slots are manifest authority and may intentionally carry
	// the same execution shape. They reserve their semantic keys so a provider
	// cannot smuggle the same execution a second time as an auxiliary operation.
	for index, operation := range operations {
		if operation.RequiredOperationRef == "" {
			continue
		}
		key := StableRuntimeOperationShape(operation)
		if _, found := semanticSlots[key]; !found {
			semanticSlots[key] = index
		}
	}
	for index := range operations {
		operation := operations[index]
		if operation.RequiredOperationRef != "" {
			continue
		}
		semanticKey := StableRuntimeOperationShape(operation)
		if previous, duplicate := semanticSlots[semanticKey]; duplicate {
			return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{
				Path: fmt.Sprintf("$.operations[%d]", index), Actual: "duplicate_auxiliary_semantic_slot",
				Allowed: []string{"unique execution-semantic operation"},
				Cause:   fmt.Errorf("auxiliary operation duplicates operations[%d]", previous),
			}
		}
		semanticSlots[semanticKey] = index
		operation.ID = stableRuntimeCandidateAuxiliaryOperationID(manifest.Hash, semanticKey)
		operations[index] = operation
	}
	seenOperationIDs := make(map[string]int, len(operations))
	for index, operation := range operations {
		if previous, collision := seenOperationIDs[operation.ID]; collision {
			return RuntimeCandidate{}, &RuntimeCandidatePayloadDiagnostic{
				Path: fmt.Sprintf("$.operations[%d]", index), Actual: "operation_identity_collision_" + operation.ID,
				Allowed: []string{"unique manifest-derived operation identity"},
				Cause:   fmt.Errorf("derived operation identity collides with operations[%d]", previous),
			}
		}
		seenOperationIDs[operation.ID] = index
	}
	for index := range operations {
		operation := operations[index].Normalized()
		if operation.RequiredOperationRef != "" {
			slot := requiredByRef[operation.RequiredOperationRef]
			operation.DependsOn = make([]string, 0, len(slot.requirement.DependsOnRequirementIDs))
			for _, dependencyRef := range slot.requirement.DependsOnRequirementIDs {
				operation.DependsOn = append(operation.DependsOn, requiredByRef[dependencyRef].operationID)
			}
			operation = operation.Normalized()
		}
		operations[index] = operation
	}
	return runtimeCandidateWithOperations(ret, operations), nil
}

func stableRuntimeCandidateAuxiliaryOperationID(manifestHash, semanticKey string) string {
	hash := sha256.New()
	writeHashString(hash, "runtime-candidate-auxiliary-operation-id/v2")
	writeHashString(hash, manifestHash)
	writeHashString(hash, semanticKey)
	digest := hash.Sum(nil)
	return "op-aux-" + hex.EncodeToString(digest[:10])
}

func stableRuntimeCandidateOperationID(manifestHash string, ordinal int, slotClass, slotKey string) string {
	hash := sha256.New()
	writeHashString(hash, "runtime-candidate-operation-id/v1")
	writeHashString(hash, manifestHash)
	writeHashString(hash, slotClass)
	writeHashString(hash, fmt.Sprintf("%d", ordinal))
	writeHashString(hash, slotKey)
	digest := hash.Sum(nil)
	return fmt.Sprintf("op-%04d-%s", ordinal+1, hex.EncodeToString(digest[:10]))
}

func validateRuntimeCandidateOperationCount(manifest RuntimeCandidateContractManifest, count int) error {
	if count <= manifest.MaxOperationCount {
		return nil
	}
	return &RuntimeCandidatePayloadDiagnostic{
		Path: "$.operations", Actual: fmt.Sprintf("operation_count_%d", count),
		Allowed: []string{fmt.Sprintf("1..%d operations", manifest.MaxOperationCount)},
		Cause:   fmt.Errorf("candidate operation count exceeds sealed maxOperationCount"),
	}
}

func runtimeCandidateRequiredOperationRefs(values []RuntimeRequiredOperationVariant) []string {
	ret := make([]string, 0, len(values))
	for _, value := range values {
		ret = append(ret, value.RequirementID)
	}
	return normalizeStrings(ret)
}

func runtimeCandidateWithOperations(candidate RuntimeCandidate, operations []RuntimeOperation) RuntimeCandidate {
	if candidate.StateChange != nil {
		candidate.StateChange.Operations = make([]StateChangingOperation, len(operations))
		for index, operation := range operations {
			candidate.StateChange.Operations[index] = StateChangingOperation{Operation: cloneRuntimeOperation(operation)}
		}
		return candidate
	}
	if candidate.Validation != nil {
		candidate.Validation.Operations = make([]ValidationOperation, len(operations))
		for index, operation := range operations {
			candidate.Validation.Operations[index] = ValidationOperation{Operation: cloneRuntimeOperation(operation)}
		}
	}
	return candidate
}

func runtimeCandidatePayloadDecodeDiagnostic(manifest RuntimeCandidateContractManifest, payload []byte, cause error) error {
	path, allowed := "$", manifest.AllowedTopLevelFields
	field := runtimeCandidatePayloadUnknownField(cause)
	if field != "" {
		path, allowed = runtimeCandidatePayloadUnknownFieldPath(manifest, payload, field)
	}
	actual := firstRuntimeCandidatePayloadActual(field, cause)
	var typeError *json.UnmarshalTypeError
	if field == "" && errors.As(cause, &typeError) {
		path = runtimeCandidatePayloadTypeErrorPath(payload, typeError.Field)
		actual = strings.TrimSpace(typeError.Value)
		if expected := runtimeCandidatePayloadExpectedJSONType(typeError.Type); expected != "" {
			allowed = []string{expected}
		}
	}
	diagnostic := &RuntimeCandidatePayloadDiagnostic{Path: path, Actual: actual, Allowed: allowed, Cause: cause}
	if path == "$" {
		diagnostic.Forbidden = manifest.ForbiddenTopLevelFields
	} else if strings.HasPrefix(path, "$.") && !strings.HasPrefix(path, "$.operations[") && !strings.Contains(strings.TrimPrefix(path, "$."), ".") {
		topField := strings.TrimPrefix(path, "$.")
		if runtimeCandidatePayloadContains(manifest.RequiredTopLevelFields, topField) {
			diagnostic.Required = []string{topField}
		} else {
			diagnostic.Forbidden = manifest.ForbiddenTopLevelFields
		}
	}
	if encodings := runtimeCandidatePayloadParameterEntryEncodings(manifest, payload, field); len(encodings) != 0 {
		diagnostic.ViolationKind = RuntimeCandidatePayloadViolationParameterEntryEncoding
		diagnostic.ParameterEntryEncodings = encodings
		// These fields are declared logical parameters encoded in the wrong
		// physical entry. They are not forbidden manifest fields and must not be
		// projected as removal authority.
		diagnostic.Forbidden = nil
	}
	return diagnostic
}

// runtimeCandidatePayloadTypeErrorPath converts encoding/json's Go-struct
// field path to a stable JSON path without attempting to infer any runtime
// authority. For repeated operations we locate the first raw element that
// contains the rejected field; this is only diagnostic metadata and cannot
// affect candidate admission.
func runtimeCandidatePayloadTypeErrorPath(payload []byte, field string) string {
	field = strings.TrimSpace(field)
	if field == "" {
		return "$"
	}
	parts := strings.Split(field, ".")
	if parts[0] != "operations" {
		return "$." + strings.Join(parts, ".")
	}
	path := "$.operations"
	if len(parts) == 1 {
		return path
	}
	operationIndex, parameterIndex := runtimeCandidatePayloadTypeErrorIndices(payload, parts[1:])
	if operationIndex >= 0 {
		path += fmt.Sprintf("[%d]", operationIndex)
	} else {
		path += "[]"
	}
	if len(parts) == 1 {
		return path
	}
	if parts[1] == "parameters" && len(parts) > 2 {
		if parameterIndex >= 0 {
			path += fmt.Sprintf(".parameters[%d]", parameterIndex)
		} else {
			path += ".parameters[]"
		}
		if len(parts) > 2 {
			path += "." + strings.Join(parts[2:], ".")
		}
		return path
	}
	return path + "." + strings.Join(parts[1:], ".")
}

func runtimeCandidatePayloadTypeErrorIndices(payload []byte, parts []string) (int, int) {
	if len(parts) == 0 {
		return -1, -1
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(payload, &envelope) != nil {
		return -1, -1
	}
	var operations []json.RawMessage
	if json.Unmarshal(envelope["operations"], &operations) != nil {
		return -1, -1
	}
	for operationIndex, rawOperation := range operations {
		var operation map[string]json.RawMessage
		if json.Unmarshal(rawOperation, &operation) != nil {
			continue
		}
		if parts[0] != "parameters" {
			if _, found := operation[parts[0]]; found {
				return operationIndex, -1
			}
			continue
		}
		var parameters []json.RawMessage
		if json.Unmarshal(operation["parameters"], &parameters) != nil {
			if _, found := operation["parameters"]; found {
				return operationIndex, -1
			}
			continue
		}
		if len(parts) == 1 {
			return operationIndex, -1
		}
		for parameterIndex, rawParameter := range parameters {
			var parameter map[string]json.RawMessage
			if json.Unmarshal(rawParameter, &parameter) != nil {
				continue
			}
			if _, found := parameter[parts[1]]; found {
				return operationIndex, parameterIndex
			}
		}
	}
	return -1, -1
}

func runtimeCandidatePayloadExpectedJSONType(value reflect.Type) string {
	if value == nil {
		return ""
	}
	for value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Struct, reflect.Map:
		return "object"
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	default:
		return ""
	}
}

func runtimeCandidatePayloadUnknownField(cause error) string {
	if cause == nil {
		return ""
	}
	message := cause.Error()
	const prefix = "json: unknown field \""
	start := strings.Index(message, prefix)
	if start < 0 {
		return ""
	}
	start += len(prefix)
	end := strings.Index(message[start:], "\"")
	if end < 0 {
		return ""
	}
	return message[start : start+end]
}

func firstRuntimeCandidatePayloadActual(field string, cause error) string {
	if field != "" {
		return field
	}
	if cause == nil {
		return ""
	}
	return cause.Error()
}

func runtimeCandidatePayloadUnknownFieldPath(manifest RuntimeCandidateContractManifest, payload []byte, field string) (string, []string) {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(payload, &envelope) != nil {
		return "$." + field, manifest.AllowedTopLevelFields
	}
	if _, ok := envelope[field]; ok {
		return "$." + field, manifest.AllowedTopLevelFields
	}
	operationsRaw, ok := envelope["operations"]
	if !ok {
		return "$." + field, manifest.AllowedTopLevelFields
	}
	var operations []map[string]json.RawMessage
	if json.Unmarshal(operationsRaw, &operations) != nil {
		return "$.operations", nil
	}
	for index, operation := range operations {
		kind := runtimeCandidatePayloadRawString(operation["kind"])
		if operationManifest, found := runtimeCandidatePayloadOperationManifest(manifest, kind); found {
			if _, exists := operation[field]; exists {
				return fmt.Sprintf("$.operations[%d].%s", index, field), operationManifest.AllowedOperationFields
			}
		}
		parametersRaw, exists := operation["parameters"]
		if !exists {
			continue
		}
		var parameters []map[string]json.RawMessage
		if json.Unmarshal(parametersRaw, &parameters) != nil {
			continue
		}
		for parameterIndex, parameter := range parameters {
			if _, exists := parameter[field]; exists {
				return fmt.Sprintf("$.operations[%d].parameters[%d].%s", index, parameterIndex, field), []string{"name", "string", "integer", "boolean", "stringList"}
			}
		}
	}
	return "$." + field, manifest.AllowedTopLevelFields
}

// runtimeCandidatePayloadParameterEntryEncodings recognizes only the bounded
// structural defect where fixed, manifest-declared logical parameters were
// emitted as sibling object keys inside another named parameters[] entry. It
// never repairs or admits the payload and never retains the sibling values.
// Mixed/unknown/type-invalid shapes deliberately return no typed encoding
// fact, so SM-3 cannot widen a correction from ambiguous provider bytes.
func runtimeCandidatePayloadParameterEntryEncodings(manifest RuntimeCandidateContractManifest, payload []byte, firstUnknownField string) []RuntimeCandidateParameterEntryEncodingViolation {
	firstUnknownField = strings.TrimSpace(firstUnknownField)
	if firstUnknownField == "" {
		return nil
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(payload, &envelope) != nil {
		return nil
	}
	for field := range envelope {
		if !runtimeCandidatePayloadContains(manifest.AllowedTopLevelFields, field) {
			return nil
		}
	}
	var operations []json.RawMessage
	if json.Unmarshal(envelope["operations"], &operations) != nil {
		return nil
	}
	if len(operations) == 0 || len(operations) > manifest.MaxOperationCount {
		return nil
	}
	ret := make([]RuntimeCandidateParameterEntryEncodingViolation, 0)
	foundFirstUnknown := false
	for operationIndex, rawOperation := range operations {
		var operation map[string]json.RawMessage
		if json.Unmarshal(rawOperation, &operation) != nil {
			return nil
		}
		kind := runtimeCandidatePayloadRawString(operation["kind"])
		operationManifest, found := runtimeCandidatePayloadOperationManifest(manifest, kind)
		if !found {
			return nil
		}
		for field := range operation {
			if !runtimeCandidatePayloadContains(operationManifest.AllowedOperationFields, field) {
				return nil
			}
		}
		parametersRaw, found := operation["parameters"]
		if !found {
			continue
		}
		var parameters []json.RawMessage
		if json.Unmarshal(parametersRaw, &parameters) != nil {
			return nil
		}
		if len(parameters) == 0 || len(parameters) > maxRuntimeCandidateParameterEntryEncodings {
			return nil
		}
		existingNames := make(map[string]struct{}, len(parameters))
		parameterObjects := make([]map[string]json.RawMessage, len(parameters))
		for parameterIndex, rawParameter := range parameters {
			var parameter map[string]json.RawMessage
			if json.Unmarshal(rawParameter, &parameter) != nil {
				return nil
			}
			name := runtimeCandidatePayloadRawString(parameter["name"])
			if name == "" {
				return nil
			}
			if _, duplicate := existingNames[name]; duplicate {
				return nil
			}
			existingNames[name] = struct{}{}
			parameterObjects[parameterIndex] = parameter
		}
		misplacedNames := map[string]struct{}{}
		for parameterIndex, parameter := range parameterObjects {
			containerName := runtimeCandidatePayloadRawString(parameter["name"])
			containerContract, declared := runtimeCandidateManifestParameterContract(operationManifest, containerName)
			if !declared || runtimeCandidatePayloadContains(operationManifest.ForbiddenParameters, containerName) ||
				!runtimeCandidateRawParameterEntryHasContractValue(parameter, containerContract.Type) {
				return nil
			}
			misplaced := make([]RuntimeCandidateMisplacedParameter, 0)
			for field, rawValue := range parameter {
				if runtimeCandidateParameterWireField(field) {
					continue
				}
				if field == firstUnknownField {
					foundFirstUnknown = true
				}
				contract, declared := runtimeCandidateManifestParameterContract(operationManifest, field)
				if !declared || runtimeCandidatePayloadContains(operationManifest.ForbiddenParameters, field) ||
					!runtimeCandidateRawValueMatchesParameterType(rawValue, contract.Type) {
					return nil
				}
				if _, alreadyNamed := existingNames[field]; alreadyNamed {
					return nil
				}
				if _, duplicate := misplacedNames[field]; duplicate {
					return nil
				}
				misplacedNames[field] = struct{}{}
				misplaced = append(misplaced, RuntimeCandidateMisplacedParameter{Name: field, Type: contract.Type})
			}
			if len(misplaced) != 0 {
				ret = append(ret, RuntimeCandidateParameterEntryEncodingViolation{
					OperationIndex: operationIndex, ParameterIndex: parameterIndex,
					OperationKind: operationManifest.Kind, ContainerParameterName: containerName,
					MisplacedParameters: misplaced,
				})
			}
		}
	}
	ret = normalizeRuntimeCandidateParameterEntryEncodings(ret)
	if !foundFirstUnknown || ValidateRuntimeCandidateParameterEntryEncodings(manifest, ret) != nil {
		return nil
	}
	return ret
}

func runtimeCandidateParameterWireField(field string) bool {
	switch strings.TrimSpace(field) {
	case "name", "string", "integer", "boolean", "stringList":
		return true
	default:
		return false
	}
}

func runtimeCandidateRawParameterEntryHasContractValue(parameter map[string]json.RawMessage, parameterType RuntimeOperationParameterType) bool {
	wireField, found := RuntimeOperationParameterWireValueField(parameterType)
	if !found {
		return false
	}
	valueCount := 0
	for _, field := range []string{"string", "integer", "boolean", "stringList"} {
		if value, exists := parameter[field]; exists && !isRawJSONNull(value) {
			valueCount++
			if field != wireField || !runtimeCandidateRawValueMatchesParameterType(value, parameterType) {
				return false
			}
		}
	}
	return valueCount == 1
}

func runtimeCandidateRawValueMatchesParameterType(value json.RawMessage, parameterType RuntimeOperationParameterType) bool {
	switch parameterType {
	case RuntimeOperationParameterTypeString:
		var decoded string
		return json.Unmarshal(value, &decoded) == nil
	case RuntimeOperationParameterTypeInteger:
		var decoded int64
		return json.Unmarshal(value, &decoded) == nil
	case RuntimeOperationParameterTypeBoolean:
		var decoded bool
		return json.Unmarshal(value, &decoded) == nil
	case RuntimeOperationParameterTypeStringList:
		var decoded []string
		return json.Unmarshal(value, &decoded) == nil && decoded != nil
	default:
		return false
	}
}

func validateRuntimeCandidatePayloadManifest(manifest RuntimeCandidateContractManifest, payload []byte, candidate RuntimeCandidate) error {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return &RuntimeCandidatePayloadDiagnostic{Path: "$", Actual: "invalid_json", Cause: err}
	}
	for _, field := range manifest.RequiredTopLevelFields {
		val, found := envelope[field]
		if !found {
			return &RuntimeCandidatePayloadDiagnostic{Path: "$." + field, Actual: "missing_" + field, Required: manifest.RequiredTopLevelFields, Allowed: manifest.AllowedTopLevelFields}
		}
		if isRawJSONNull(val) {
			return &RuntimeCandidatePayloadDiagnostic{Path: "$." + field, Actual: "null", Required: manifest.RequiredTopLevelFields, Allowed: manifest.AllowedTopLevelFields}
		}
	}
	for field := range envelope {
		if !runtimeCandidatePayloadContains(manifest.AllowedTopLevelFields, field) {
			return &RuntimeCandidatePayloadDiagnostic{Path: "$." + field, Actual: field, Allowed: manifest.AllowedTopLevelFields, Forbidden: manifest.ForbiddenTopLevelFields}
		}
	}
	if manifest.State == ConvergenceStateNeedAssessment {
		if rawItems, exists := envelope["items"]; exists && !isRawJSONNull(rawItems) {
			var rawItemMaps []map[string]json.RawMessage
			if json.Unmarshal(rawItems, &rawItemMaps) == nil {
				for idx, item := range rawItemMaps {
					for _, reqField := range []string{"coverageWorkItemId", "satisfied"} {
						if val, ok := item[reqField]; ok && isRawJSONNull(val) {
							return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("$.items[%d].%s", idx, reqField), Actual: "null", Required: []string{reqField}}
						}
					}
				}
			}
		}
		return nil
	}
	if manifest.State == ConvergenceStateNeedGovernance {
		var dep map[string]json.RawMessage
		if err := json.Unmarshal(envelope["externalDependency"], &dep); err != nil || dep == nil {
			return &RuntimeCandidatePayloadDiagnostic{Path: "$.externalDependency", Actual: "not_object", Required: []string{"externalDependency"}, Cause: err}
		}
		for _, reqField := range []string{"kind", "subjectRef", "reason"} {
			val, found := dep[reqField]
			if !found {
				return &RuntimeCandidatePayloadDiagnostic{Path: "$.externalDependency." + reqField, Actual: "missing_" + reqField, Required: []string{"kind", "subjectRef", "reason"}}
			}
			if isRawJSONNull(val) {
				return &RuntimeCandidatePayloadDiagnostic{Path: "$.externalDependency." + reqField, Actual: "null", Required: []string{"kind", "subjectRef", "reason"}}
			}
		}
		return nil
	}
	if manifest.State != ConvergenceStateNeedStateChange && manifest.State != ConvergenceStateNeedValidation {
		return nil
	}
	operations, err := runtimeCandidatePayloadOperations(candidate)
	if err != nil {
		return err
	}
	var rawOperations []map[string]json.RawMessage
	if err := json.Unmarshal(envelope["operations"], &rawOperations); err != nil {
		return &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "not_array", Cause: err}
	}
	if err := validateRuntimeCandidateOperationCount(manifest, len(rawOperations)); err != nil {
		return err
	}
	if len(rawOperations) != len(operations) {
		return &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "decode_length_mismatch", Cause: fmt.Errorf("decoded operations do not match payload")}
	}
	for index, operation := range operations {
		if err := validateRuntimeCandidatePayloadOperation(manifest, rawOperations[index], operation, index); err != nil {
			return err
		}
	}
	return nil
}

func runtimeCandidatePayloadOperations(candidate RuntimeCandidate) ([]RuntimeOperation, error) {
	if candidate.StateChange != nil {
		ret := make([]RuntimeOperation, 0, len(candidate.StateChange.Operations))
		for _, operation := range candidate.StateChange.Operations {
			ret = append(ret, operation.Operation)
		}
		return ret, nil
	}
	if candidate.Validation != nil {
		ret := make([]RuntimeOperation, 0, len(candidate.Validation.Operations))
		for _, operation := range candidate.Validation.Operations {
			ret = append(ret, operation.Operation)
		}
		return ret, nil
	}
	return nil, &RuntimeCandidatePayloadDiagnostic{Path: "$.operations", Actual: "missing_operations", Required: []string{"operations"}}
}

func validateRuntimeCandidatePayloadOperation(manifest RuntimeCandidateContractManifest, raw map[string]json.RawMessage, operation RuntimeOperation, index int) error {
	path := fmt.Sprintf("$.operations[%d]", index)
	operationManifest, found := runtimeCandidatePayloadOperationManifest(manifest, operation.Kind)
	if !found {
		return &RuntimeCandidatePayloadDiagnostic{Path: path + ".kind", Actual: operation.Kind, Allowed: runtimeCandidatePayloadOperationKinds(manifest)}
	}
	for field := range raw {
		if !runtimeCandidatePayloadContains(operationManifest.AllowedOperationFields, field) {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + "." + field, Actual: field, Allowed: operationManifest.AllowedOperationFields}
		}
	}
	for _, required := range operationManifest.RequiredOperationFields {
		value, present := raw[required]
		if !present || (required == "kind" && strings.TrimSpace(runtimeCandidatePayloadRawString(value)) == "") {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + "." + required, Actual: "missing_" + required, Required: operationManifest.RequiredOperationFields, Allowed: operationManifest.AllowedOperationFields}
		}
	}
	requireTargetRefs := runtimeCandidateVariantRequiresTargetRefs(operationManifest, runtimeCandidateMatchedVariant(operationManifest, operation))
	if err := ValidateRuntimeOperationTargetsAgainstAuthorization(operationManifest.Target, operation.TargetRefs, requireTargetRefs); err != nil {
		actual, allowed, required := runtimeOperationTargetAuthorizationDiagnostic(err)
		return &RuntimeCandidatePayloadDiagnostic{Path: path + ".targetRefs", Actual: actual, Allowed: allowed, Required: required, Cause: err}
	}
	if _, present := raw["requiredOperationRef"]; present {
		ref := strings.TrimSpace(operation.RequiredOperationRef)
		if ref == "" || !runtimeCandidatePayloadContains(operationManifest.RequiredOperationReferences, ref) {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".requiredOperationRef", Actual: ref, Allowed: operationManifest.RequiredOperationReferences}
		}
	}
	if err := validateRuntimeCandidatePayloadParameters(operationManifest, operation.Parameters, path); err != nil {
		return err
	}
	if err := validateRuntimeCandidatePayloadVariant(operationManifest, operation, path); err != nil {
		return err
	}
	violation, err := RuntimeOperationValueRuleViolationForOperation(operation, operationManifest)
	if err != nil {
		return &RuntimeCandidatePayloadDiagnostic{Path: path + ".parameters", Actual: "invalid_value_rule_catalog", Cause: err}
	}
	if violation != nil {
		return &RuntimeCandidatePayloadDiagnostic{
			Path: path + ".parameters[name=" + violation.ParameterName + "]", Actual: string(violation.ActualShape),
			Required: []string{string(violation.RequiredShape)}, ConstraintRef: violation.RuleRef,
			RequiredShape: string(violation.RequiredShape), Cause: violation,
		}
	}
	authorization, err := RuntimeCandidateOperationBindingAuthorizationFor(operationManifest, operation)
	if err != nil {
		return &RuntimeCandidatePayloadDiagnostic{Path: path + ".bindingRefs", Actual: "unsealed_operation_authorization", Cause: err}
	}
	for _, bindingRef := range operation.BindingRefs {
		if !runtimeCandidatePayloadContains(authorization.AllowedBindingRefs, bindingRef) {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".bindingRefs", Actual: bindingRef, Allowed: authorization.AllowedBindingRefs}
		}
	}
	return nil
}

func validateRuntimeCandidatePayloadParameters(operationManifest RuntimeCandidateOperationManifest, parameters []OperationParameter, path string) error {
	known := make(map[string]RuntimeOperationParameterContract, len(operationManifest.Parameters))
	for _, parameter := range operationManifest.Parameters {
		known[parameter.Name] = parameter
	}
	allowed := make([]string, 0, len(known))
	for name := range known {
		allowed = append(allowed, name)
	}
	allowed = normalizeStrings(allowed)
	present := make(map[string]OperationParameter, len(parameters))
	for index, parameter := range parameters {
		name := strings.TrimSpace(parameter.Name)
		expected, found := known[name]
		if !found && !runtimeCandidatePayloadDynamicParameterAllowed(name, operationManifest.DynamicParameterPrefixes) {
			return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("%s.parameters[%d].name", path, index), Actual: name, Allowed: allowed, Forbidden: operationManifest.ForbiddenParameters}
		}
		if !found {
			if parameter.String == nil && parameter.Integer == nil && parameter.Boolean == nil && parameter.StringList == nil {
				return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("%s.parameters[%d]", path, index), Actual: "missing_scalar_value", Allowed: []string{"string", "integer", "boolean"}}
			}
			continue
		}
		actual, count := runtimeCandidatePayloadParameterType(parameter)
		if count != 1 || actual != expected.Type {
			return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("%s.parameters[%d]", path, index), Actual: string(actual), Allowed: []string{string(expected.Type)}, Cause: fmt.Errorf("parameter %q requires exactly one typed value", name)}
		}
		if runtimeCandidatePayloadContains(operationManifest.ForbiddenParameters, name) {
			return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("%s.parameters[%d].name", path, index), Actual: name, Allowed: allowed, Forbidden: operationManifest.ForbiddenParameters}
		}
		present[name] = parameter
	}
	for _, parameter := range operationManifest.Parameters {
		if !parameter.Required {
			continue
		}
		_, found := present[parameter.Name]
		if !found {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".parameters[name=" + parameter.Name + "]", Actual: "missing_" + parameter.Name, Required: []string{parameter.Name}, Allowed: allowed}
		}
	}
	if len(operationManifest.RequireOneOfParameters) != 0 {
		found := false
		for _, name := range operationManifest.RequireOneOfParameters {
			if value, exists := present[name]; exists && runtimeCandidatePayloadParameterHasValue(value) {
				found = true
				break
			}
		}
		if !found {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".parameters", Actual: "missing_one_of_parameters", Required: operationManifest.RequireOneOfParameters, Allowed: allowed}
		}
	}
	return nil
}

func runtimeCandidateMatchedVariant(operationManifest RuntimeCandidateOperationManifest, operation RuntimeOperation) *RuntimeOperationVariantContract {
	if len(operationManifest.Variants) == 0 {
		return nil
	}
	values := make(map[string]OperationParameter, len(operation.Parameters))
	for _, parameter := range operation.Parameters {
		values[strings.TrimSpace(parameter.Name)] = parameter
	}
	var matched *RuntimeOperationVariantContract
	for _, variant := range operationManifest.Variants {
		if runtimeCandidatePayloadVariantMatches(values, variant) {
			if matched != nil {
				return nil
			}
			v := variant
			matched = &v
		}
	}
	return matched
}

func validateRuntimeCandidatePayloadVariant(operationManifest RuntimeCandidateOperationManifest, operation RuntimeOperation, path string) error {
	if len(operationManifest.Variants) == 0 {
		return nil
	}
	values := make(map[string]OperationParameter, len(operation.Parameters))
	for _, parameter := range operation.Parameters {
		values[strings.TrimSpace(parameter.Name)] = parameter
	}
	matches := make([]RuntimeOperationVariantContract, 0, 1)
	for _, variant := range operationManifest.Variants {
		if runtimeCandidatePayloadVariantMatches(values, variant) {
			matches = append(matches, variant)
		}
	}
	if len(matches) != 1 {
		return &RuntimeCandidatePayloadDiagnostic{Path: path + ".parameters", Actual: "unmatched_variant", Allowed: operationManifest.AllowedVariantIDs}
	}
	variant := matches[0]
	for _, name := range variant.RequiredParameters {
		if _, found := values[name]; !found {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".parameters[name=" + name + "]", Actual: "missing_" + name, Required: []string{name}, Allowed: operationManifest.AllowedVariantIDs}
		}
	}
	for _, name := range variant.RequiredNonEmpty {
		if value, found := values[name]; !found || !runtimeCandidatePayloadParameterHasValue(value) {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".parameters[name=" + name + "]", Actual: "empty_" + name, Required: []string{name}, Allowed: operationManifest.AllowedVariantIDs}
		}
	}
	for _, name := range variant.ForbiddenParameters {
		if _, found := values[name]; found {
			return &RuntimeCandidatePayloadDiagnostic{Path: path + ".parameters[name=" + name + "]", Actual: name, Forbidden: []string{name}, Allowed: operationManifest.AllowedVariantIDs}
		}
	}
	return nil
}

func runtimeCandidatePayloadVariantMatches(values map[string]OperationParameter, variant RuntimeOperationVariantContract) bool {
	if len(variant.Discriminators) == 0 {
		return false
	}
	for _, predicate := range variant.Discriminators {
		value, found := values[strings.TrimSpace(predicate.Name)]
		if !found || value.String == nil || !strings.EqualFold(strings.TrimSpace(*value.String), strings.TrimSpace(predicate.EqualsString)) {
			return false
		}
	}
	return true
}

func runtimeCandidatePayloadParameterHasValue(value OperationParameter) bool {
	switch {
	case value.String != nil:
		return strings.TrimSpace(*value.String) != ""
	case value.Integer != nil, value.Boolean != nil:
		return true
	default:
		return len(value.StringList) > 0
	}
}

func runtimeCandidatePayloadParameterType(value OperationParameter) (RuntimeOperationParameterType, int) {
	count := 0
	typeValue := RuntimeOperationParameterType("")
	if value.String != nil {
		count++
		typeValue = RuntimeOperationParameterTypeString
	}
	if value.Integer != nil {
		count++
		typeValue = RuntimeOperationParameterTypeInteger
	}
	if value.Boolean != nil {
		count++
		typeValue = RuntimeOperationParameterTypeBoolean
	}
	if value.StringList != nil {
		count++
		typeValue = RuntimeOperationParameterTypeStringList
	}
	return typeValue, count
}

func runtimeCandidatePayloadDynamicParameterAllowed(name string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) && strings.TrimSpace(strings.TrimPrefix(name, prefix)) != "" {
			return true
		}
	}
	return false
}

func runtimeCandidatePayloadOperationManifest(manifest RuntimeCandidateContractManifest, kind string) (RuntimeCandidateOperationManifest, bool) {
	kind = CanonicalRuntimeBlockKind(kind)
	for _, operation := range manifest.Operations {
		operation = operation.Normalized()
		if operation.Kind == kind {
			return operation, true
		}
	}
	return RuntimeCandidateOperationManifest{}, false
}

func runtimeCandidatePayloadOperationKinds(manifest RuntimeCandidateContractManifest) []string {
	kinds := make([]string, 0, len(manifest.Operations))
	for _, operation := range manifest.Operations {
		kinds = append(kinds, operation.Kind)
	}
	return normalizeStrings(kinds)
}

func runtimeCandidatePayloadContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func runtimeCandidatePayloadRawString(value json.RawMessage) string {
	var decoded string
	_ = json.Unmarshal(value, &decoded)
	return decoded
}
