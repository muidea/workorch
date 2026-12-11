package runtime

import (
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/candidateadmission"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestCandidateCorrectionFrontierSealsCrossesAndRecoversOperationValueRule(t *testing.T) {
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	patchContract, _ := runtimecontract.RuntimeOperationContractForKind(runtimecontract.RuntimeBlockKindPatchApply)
	manifest.Operations[0].Variants = patchContract.Variants
	manifest.Operations[0].AllowedVariantIDs = []string{"file_write", "text_replace", "unified_diff"}
	manifest.Operations[0].ValueRules = patchContract.ValueRules
	manifest.Hash = ""
	manifest = manifest.Normalized()
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)
	if candidate.StateChange == nil || len(candidate.StateChange.Operations) != 1 {
		t.Fatalf("value-rule fixture candidate = %+v", candidate)
	}
	operation := candidate.StateChange.Operations[0].Operation.Normalized()
	patchType, same := "text_replace", "same"
	operation.Parameters = []runtimecontract.OperationParameter{
		{Name: "patchType", String: &patchType}, {Name: "oldText", String: &same}, {Name: "newText", String: &same},
	}
	rejected := candidate
	rejected.StateChange = &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{{Operation: operation}}}
	authorization, found := candidateCorrectionOperationManifest(manifest, operation.Kind)
	if !found {
		t.Fatal("value-rule fixture operation authorization is missing")
	}
	violation, err := runtimecontract.RuntimeOperationValueRuleViolationForOperation(operation, authorization)
	if err != nil || violation == nil {
		t.Fatalf("value-rule fixture violation = %+v err=%v", violation, err)
	}
	path := "$.operations[0].parameters[name=" + violation.ParameterName + "]"
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract,
		Code:  "candidate_operation_value_rule_nonconformant", Signature: "candidate-operation-value-rule-nonconformant",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			OperationID: operation.ID, Path: path, Actual: string(violation.ActualShape),
			ConstraintRef: violation.RuleRef, RequiredShape: string(violation.RequiredShape), ManifestHash: manifest.Hash,
		},
	}
	sealed, correction, err := sealCandidateRejectionWithFrontier(failure, manifest, candidateCorrectionFrontier{candidate: &rejected})
	if err != nil || sealed == nil || correction == nil || correction.Witness == nil ||
		correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce ||
		correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessOperationValueRule ||
		correction.Witness.ConstraintRef != violation.RuleRef ||
		!runtimecontract.RuntimeCandidateCorrectionObjectivesEqual(correction.Objectives, []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSatisfyOperationValueRule}) {
		t.Fatalf("value-rule correction = failure=%+v correction=%+v err=%v", sealed, correction, err)
	}
	if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, correction); err != nil {
		t.Fatalf("value-rule failure/correction lineage: %v", err)
	}

	corrected := rejected
	corrected.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), rejected.StateChange.Operations...)}
	after := "after"
	corrected.StateChange.Operations[0].Operation.Parameters = candidateCorrectionSetStringParameter(corrected.StateChange.Operations[0].Operation.Parameters, "newText", after)
	if !candidateCrossesOperationValueRuleWitness(rejected, corrected, manifest, *correction.Witness) {
		t.Fatal("candidate that satisfies the exact value rule did not cross its witness")
	}
	driftedTarget := corrected
	driftedTarget.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), corrected.StateChange.Operations...)}
	driftedTarget.StateChange.Operations[0].Operation.TargetRefs = []string{"other.go"}
	if candidateCrossesOperationValueRuleWitness(rejected, driftedTarget, manifest, *correction.Witness) {
		t.Fatal("target drift crossed an operation value-rule witness")
	}
	unrelated := rejected
	unrelated.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), rejected.StateChange.Operations...)}
	unrelated.StateChange.Operations[0].Operation.Parameters = candidateCorrectionSetStringParameter(unrelated.StateChange.Operations[0].Operation.Parameters, "summary", "cosmetic")
	if candidateCrossesOperationValueRuleWitness(rejected, unrelated, manifest, *correction.Witness) {
		t.Fatal("unrelated parameter change crossed an operation value-rule witness")
	}

	transaction := aggregate.Decision.AuthorityTransaction()
	aggregate.CandidateAttempts = []runtimecontract.RuntimeCandidateAttemptRecord{{
		AuthorityContractID: runtimecontract.StableAuthorityContractID(aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, transaction),
		Transaction:         transaction, Attempt: 0, ManifestHash: manifest.Hash,
		State: runtimecontract.RuntimeCandidateAttemptStateFailed, Failure: sealed, Correction: correction, Proposal: &rejected,
	}}
	if err := validatePersistedCandidateCorrection(aggregate, manifest); err != nil {
		t.Fatalf("persisted value-rule correction did not survive restart validation: %v", err)
	}
	tampered := aggregate
	tampered.CandidateAttempts = append([]runtimecontract.RuntimeCandidateAttemptRecord(nil), aggregate.CandidateAttempts...)
	tampered.CandidateAttempts[0] = tampered.CandidateAttempts[0].Clone()
	tampered.CandidateAttempts[0].Correction.Witness.ConstraintRef += "/drift"
	if err := validatePersistedCandidateCorrection(tampered, manifest); err == nil {
		t.Fatal("drifted persisted value-rule witness survived restart validation")
	}
}

func TestCandidateCorrectionFrontierSealsAndCrossesOperationSetConsolidation(t *testing.T) {
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)
	second := candidate.StateChange.Operations[0].Operation
	second.ID = ""
	second.Parameters = append([]runtimecontract.OperationParameter(nil), second.Parameters...)
	for index := range second.Parameters {
		if second.Parameters[index].Name == "content" && second.Parameters[index].String != nil {
			content := "second independent update\n"
			second.Parameters[index].String = &content
		}
	}
	candidate.StateChange.Operations = append(candidate.StateChange.Operations, runtimecontract.StateChangingOperation{Operation: second})
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)

	result := EvaluateCandidateAdmission(aggregate, candidate)
	if result.Failure == nil || result.Failure.Code != candidateAdmissionCodeOwnerTargetEffectOverlap || result.Correction == nil ||
		result.Correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || result.Correction.Witness == nil ||
		result.Correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessOperationSetCardinality ||
		result.Correction.Witness.OperationSetViolation == nil || result.Correction.Witness.OperationSetViolation.Maximum != 1 {
		t.Fatalf("operation-set correction: failure=%+v diagnostic=%+v correction=%+v", result.Failure, func() any {
			if result.Failure == nil {
				return nil
			}
			return result.Failure.Diagnostic
		}(), result.Correction)
	}

	consolidated := candidate
	consolidated.StateChange = &runtimecontract.StateChangeCandidate{Operations: []runtimecontract.StateChangingOperation{candidate.StateChange.Operations[0]}}
	if !candidateCrossesOperationSetCorrectionWitness(candidate, consolidated, manifest, *result.Correction.Witness) {
		t.Fatal("single owner/target operation did not cross the consolidation witness")
	}
	retargetedAway := consolidated
	retargetedAway.StateChange.Operations[0].Operation.TargetRefs = []string{"other.go"}
	if candidateCrossesOperationSetCorrectionWitness(candidate, retargetedAway, manifest, *result.Correction.Witness) {
		t.Fatal("removing the offending owner/target entirely crossed a consolidation witness")
	}
	retargetedDuplicate := candidate
	retargetedDuplicate.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
	retargetedDuplicate.StateChange.Operations[1].Operation.TargetRefs = []string{"other.go"}
	if candidateCrossesOperationSetCorrectionWitness(candidate, retargetedDuplicate, manifest, *result.Correction.Witness) {
		t.Fatal("retargeting one duplicate escaped the exact consolidation witness")
	}
	requiredManifest := manifest.Clone()
	requiredManifest.RequiredOperationSequence = []runtimecontract.RuntimeRequiredOperationVariant{
		{RequirementID: "required-first", Kind: candidate.StateChange.Operations[0].Operation.Kind},
		{RequirementID: "required-second", Kind: candidate.StateChange.Operations[1].Operation.Kind},
	}
	requiredCandidate := candidate
	requiredCandidate.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
	requiredCandidate.StateChange.Operations[0].Operation.RequiredOperationRef = "required-first"
	requiredCandidate.StateChange.Operations[1].Operation.RequiredOperationRef = "required-second"
	if violation := runtimecontract.RuntimeCandidateOperationSetViolationForManifest(requiredManifest, candidateadmission.Operations(requiredCandidate)); violation != nil {
		t.Fatalf("exact required sequence remained an operation-set violation: %+v", violation)
	}
	if !candidateCrossesOperationSetCorrectionWitness(candidate, requiredCandidate, requiredManifest, *result.Correction.Witness) {
		t.Fatal("exact required-sequence exception did not cross consolidation witness")
	}
	drifted := result.Correction.Clone()
	drifted.Witness.OperationSetViolation.TargetRef = "other.go"
	if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(result.Failure, drifted); err == nil {
		t.Fatal("drifted operation-set witness retained rejection authority")
	}
}

func TestCandidateCorrectionFrontierExhaustsSingleTargetAndSealsConcreteAlternative(t *testing.T) {
	t.Run("legacy", func(t *testing.T) { testTargetCorrectionFrontier(t, false) })
	t.Run("target_parameter_binding", func(t *testing.T) { testTargetCorrectionFrontier(t, true) })
}

func testTargetCorrectionFrontier(t *testing.T, withTargetPreimages bool) {
	t.Helper()
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	if withTargetPreimages {
		manifest.Operations[0].TargetParameterBindings = []runtimecontract.RuntimeTargetParameterBinding{{
			Kind: manifest.Operations[0].Kind, Name: "baseHash", Values: []runtimecontract.RuntimeTargetParameterValue{{TargetRef: "main.go", Value: "main-preimage"}},
		}}
		manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)
		candidate.StateChange.Operations[0].Operation.Parameters = candidateCorrectionSetStringParameter(candidate.StateChange.Operations[0].Operation.Parameters, "baseHash", "main-preimage")
	}
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract,
		Code:  candidateAdmissionCodeReplaysRejectedShape, Signature: "replay", Reason: "replays rejected target shape",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			ManifestHash: manifest.Hash, RejectedShapeHash: runtimecontract.StableRuntimeCandidateSemanticShape(candidate),
			Objectives: []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionChangeReplayedShape},
		},
	}
	frontier := candidateCorrectionFrontier{candidate: &candidate, rejectedOperationShapes: ActiveRejectedOperationShapes(aggregate)}
	_, exhausted, err := sealCandidateRejectionWithFrontier(failure, manifest, frontier)
	if err != nil || exhausted == nil || exhausted.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || exhausted.TerminalCode != "candidate_authority_exhausted" {
		t.Fatalf("single-target frontier did not exhaust: directive=%+v err=%v", exhausted, err)
	}

	withAlternative := manifest.Clone()
	if len(withAlternative.Operations) != 1 {
		t.Fatalf("target frontier fixture operations=%+v", withAlternative.Operations)
	}
	withAlternative.Operations[0].Target.ExactTargetRefs = append(withAlternative.Operations[0].Target.ExactTargetRefs, "support.go")
	if withTargetPreimages {
		withAlternative.Operations[0].TargetParameterBindings[0].Values = append(withAlternative.Operations[0].TargetParameterBindings[0].Values, runtimecontract.RuntimeTargetParameterValue{TargetRef: "support.go", Value: "support-preimage"})
	}
	withAlternative.Hash = ""
	withAlternative = withAlternative.Normalized()
	withAlternative.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(withAlternative)
	candidate = runtimeTestMustDeriveCandidateForManifest(t, withAlternative, candidate)
	failure.Diagnostic.ManifestHash = withAlternative.Hash
	failure.Diagnostic.RejectedShapeHash = runtimecontract.StableRuntimeCandidateSemanticShape(candidate)
	frontier = candidateCorrectionFrontier{candidate: &candidate, rejectedOperationShapes: ActiveRejectedOperationShapes(aggregate)}
	_, correction, err := sealCandidateRejectionWithFrontier(failure, withAlternative, frontier)
	targetField, targetFieldFound, targetFieldErr := runtimecontract.RuntimeOperationCorrectionFieldForRole(withAlternative.Operations[0], runtimecontract.RuntimeOperationCorrectionRoleTarget)
	if err != nil || correction == nil || correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || correction.Witness == nil ||
		correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessTarget || correction.Witness.AlternativeValue != "support.go" ||
		targetFieldErr != nil || !targetFieldFound || correction.Witness.Path != targetField.CandidatePath(0) ||
		correction.Witness.RejectedShapeHash == correction.Witness.AlternativeShapeHash {
		t.Fatalf("finite target alternative did not seal concrete witness: directive=%+v err=%v", correction, err)
	}

	transaction := aggregate.Decision.AuthorityTransaction()
	contractID := runtimecontract.StableAuthorityContractID(aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, transaction)
	proposal := candidate
	failureCopy := *failure
	// The fixture's completed dispatch retains its historical accepted attempt.
	// Start a clean current-authority attempt ledger for the restart fence under
	// test; rejected-shape lineage remains in completed evidence.
	aggregate.CandidateAttempts = nil
	aggregate.CandidateAttempts = append(aggregate.CandidateAttempts,
		runtimecontract.RuntimeCandidateAttemptRecord{
			AuthorityContractID: contractID, Transaction: transaction, Attempt: 0, StablePrefixHash: "frontier-prefix",
			ManifestHash: withAlternative.Hash, LogicalRequestID: "frontier-attempt-0", State: runtimecontract.RuntimeCandidateAttemptStateFailed,
			Proposal: &proposal, Failure: &failureCopy, Correction: correction.Clone(),
		},
		runtimecontract.RuntimeCandidateAttemptRecord{
			AuthorityContractID: contractID, Transaction: transaction, Attempt: 1, StablePrefixHash: "frontier-prefix",
			ManifestHash: withAlternative.Hash, LogicalRequestID: "frontier-attempt-1", State: runtimecontract.RuntimeCandidateAttemptStatePending,
		},
	)
	alternative := candidate
	alternative.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
	alternative.StateChange.Operations[0].Operation.TargetRefs = []string{"support.go"}
	if withTargetPreimages {
		alternative.StateChange.Operations[0].Operation.Parameters = candidateCorrectionSetStringParameter(alternative.StateChange.Operations[0].Operation.Parameters, "baseHash", "support-preimage")
		wire, err := runtimecontract.EncodeRuntimeCandidatePayloadWithManifest(withAlternative, alternative)
		if err != nil {
			t.Fatal(err)
		}
		alternative, err = runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(withAlternative, wire)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := validateAttemptCandidateCrossesPersistedWitness(aggregate, withAlternative, alternative); err != nil {
		t.Fatalf("sealed target alternative rejected on attempt 1: %v", err)
	}
	idOnly := candidate
	idOnly.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
	idOnly.StateChange.Operations[0].Operation.ID = "provider-new-id"
	summary := "different display wording"
	idOnly.StateChange.Operations[0].Operation.Parameters = append(idOnly.StateChange.Operations[0].Operation.Parameters, runtimecontract.OperationParameter{Name: "summary", String: &summary})
	if err := validateAttemptCandidateCrossesPersistedWitness(aggregate, withAlternative, idOnly); err == nil {
		t.Fatal("operation ID/summary-only candidate crossed a target witness")
	}
	drifted := aggregate
	drifted.CandidateAttempts = append([]runtimecontract.RuntimeCandidateAttemptRecord(nil), aggregate.CandidateAttempts...)
	drifted.CandidateAttempts[0].Correction = aggregate.CandidateAttempts[0].Correction.Clone()
	drifted.CandidateAttempts[0].Correction.Witness.AlternativeValue = "another.go"
	if err := validatePersistedCandidateCorrection(drifted, withAlternative); err == nil {
		t.Fatal("restart accepted a persisted witness whose exact alternative drifted")
	}
	staleManifest := withAlternative.Clone()
	staleManifest.Operations[0].Target.ExactTargetRefs = []string{"main.go"}
	staleManifest.Hash = ""
	staleManifest = staleManifest.Normalized()
	staleManifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(staleManifest)
	if err := validatePersistedCandidateCorrection(aggregate, staleManifest); err == nil {
		t.Fatal("restart accepted a correction witness after its manifest alternative was removed")
	}
}

func TestCandidateCorrectionFrontierPrioritizesMissingRequiredFieldOverSemanticTarget(t *testing.T) {
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Operations) != 1 {
		t.Fatalf("target frontier fixture operations=%+v", manifest.Operations)
	}
	manifest.Operations[0].Target.ExactTargetRefs = append(manifest.Operations[0].Target.ExactTargetRefs, "README.md")
	manifest.Hash = ""
	manifest = manifest.Normalized()
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)
	wire, err := runtimecontract.BuildRuntimeCandidateWireContract(manifest)
	if err != nil {
		t.Fatal(err)
	}
	rule, found := runtimecontract.RuntimeCandidateWireRuleForAuxiliaryKind(wire, runtimecontract.RuntimeBlockKindPatchApply)
	if !found {
		t.Fatal("missing-target fixture has no patch/apply wire rule")
	}
	wireRule, err := runtimecontract.RuntimeCandidateWireRuleIdentityForOperation(wire, rule, 0)
	if err != nil {
		t.Fatal(err)
	}
	partial := candidate
	partial.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
	partial.StateChange.Operations[0].Operation.TargetRefs = nil
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid", Reason: "required targetRefs field is missing",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations[0].targetRefs", Actual: "missing_targetRefs",
			Allowed:  []string{"bindingRefs", "kind", "parameters", "targetRefs"},
			Required: []string{"bindingRefs", "kind", "parameters", "targetRefs"}, WireRule: wireRule, ManifestHash: manifest.Hash,
		},
	}
	sealed, correction, err := sealCandidateRejectionWithFrontier(failure, manifest, candidateCorrectionFrontier{candidate: &partial})
	if err != nil || sealed == nil || correction == nil || correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || correction.Witness == nil {
		t.Fatalf("missing required target correction was not sealed: failure=%+v correction=%+v err=%v", sealed, correction, err)
	}
	if correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField ||
		correction.Witness.Path != failure.Diagnostic.Path || correction.Witness.RejectedValue != candidateCorrectionFieldAbsent ||
		correction.Witness.AlternativeValue != candidateCorrectionFieldPresent || correction.Witness.RejectedShapeHash != "" || correction.Witness.AlternativeShapeHash != "" {
		t.Fatalf("missing field was converted into a semantic witness: %+v", correction.Witness)
	}
	if !reflect.DeepEqual(correction.Objectives, []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSupplyRequiredField}) {
		t.Fatalf("strict field vocabulary was treated as semantic targets: %+v", correction.Objectives)
	}
	if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, correction); err != nil {
		t.Fatalf("sealed missing-field correction does not survive persisted lineage validation: %v", err)
	}
	if !candidateCrossesCorrectionWitness(candidate, manifest, *correction.Witness) || candidateCrossesCorrectionWitness(partial, manifest, *correction.Witness) {
		t.Fatal("schema field presence witness did not distinguish corrected and missing targetRefs")
	}
}

func TestCandidateCorrectionFrontierSealsRequiredParametersContainerDefects(t *testing.T) {
	t.Parallel()
	aggregate, _ := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Operations) != 1 || !containsCandidateCorrectionString(manifest.Operations[0].RequiredOperationFields, "parameters") {
		t.Fatalf("required-parameters fixture manifest = %+v", manifest.Operations)
	}
	secondOperation := manifest.Operations[0].Normalized()
	secondOperation.Kind = runtimecontract.RuntimeBlockKindPatchPreview
	previewContract, _ := runtimecontract.RuntimeOperationContractForKind(runtimecontract.RuntimeBlockKindPatchPreview)
	secondOperation.ValueRules = previewContract.ValueRules
	secondOperation.Variants = previewContract.Variants
	manifest.Operations = append(manifest.Operations, secondOperation)
	manifest.Hash = ""
	manifest = manifest.Normalized()
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)
	wire, err := runtimecontract.BuildRuntimeCandidateWireContract(manifest)
	if err != nil {
		t.Fatal(err)
	}
	rule, found := runtimecontract.RuntimeCandidateWireRuleForAuxiliaryKind(wire, runtimecontract.RuntimeBlockKindPatchApply)
	if !found {
		t.Fatal("required-parameters fixture has no patch/apply wire rule")
	}
	wireRule, err := runtimecontract.RuntimeCandidateWireRuleIdentityForOperation(wire, rule, 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, testCase := range []struct {
		name, actual, rejected string
		allowed                []string
	}{
		{name: "missing", actual: "missing_parameters", rejected: runtimecontract.RuntimeCandidateCorrectionFieldAbsent, allowed: manifest.Operations[0].AllowedOperationFields},
		{name: "null", actual: "null", rejected: "null", allowed: []string{"array"}},
		{name: "wrong type", actual: "object", rejected: "object", allowed: []string{"array"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			failure := &runtimecontract.RuntimeCandidateFailure{
				Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid",
				Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
					Path: "$.operations[0].parameters", Actual: testCase.actual,
					Allowed: testCase.allowed, Required: []string{"parameters"}, WireRule: wireRule.Clone(), ManifestHash: manifest.Hash,
				},
			}
			sealed, correction, sealErr := SealCandidateRejection(failure, manifest)
			if sealErr != nil || sealed == nil || correction == nil ||
				correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || correction.Witness == nil ||
				correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField ||
				correction.Witness.Path != failure.Diagnostic.Path || correction.Witness.RejectedValue != testCase.rejected ||
				correction.Witness.AlternativeValue != runtimecontract.RuntimeCandidateCorrectionFieldPresent ||
				!reflect.DeepEqual(correction.Objectives, []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSupplyRequiredField}) {
				t.Fatalf("required parameters defect did not seal one schema correction: failure=%+v correction=%+v err=%v", sealed, correction, sealErr)
			}
			if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, correction); err != nil {
				t.Fatalf("required parameters correction lineage is invalid: %v", err)
			}
		})
	}
}

func TestCandidateCorrectionFrontierRejectsUnboundOrDriftedMultiOperationWireRule(t *testing.T) {
	t.Parallel()
	aggregate, _ := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	secondOperation := manifest.Operations[0].Normalized()
	secondOperation.Kind = runtimecontract.RuntimeBlockKindPatchPreview
	previewContract, _ := runtimecontract.RuntimeOperationContractForKind(runtimecontract.RuntimeBlockKindPatchPreview)
	secondOperation.ValueRules = previewContract.ValueRules
	secondOperation.Variants = previewContract.Variants
	manifest.Operations = append(manifest.Operations, secondOperation)
	manifest.Hash = ""
	manifest = manifest.Normalized()
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)
	wire, err := runtimecontract.BuildRuntimeCandidateWireContract(manifest)
	if err != nil {
		t.Fatal(err)
	}
	rule, found := runtimecontract.RuntimeCandidateWireRuleForAuxiliaryKind(wire, runtimecontract.RuntimeBlockKindPatchApply)
	if !found {
		t.Fatal("multi-operation fixture has no patch/apply wire rule")
	}
	wireRule, err := runtimecontract.RuntimeCandidateWireRuleIdentityForOperation(wire, rule, 0)
	if err != nil {
		t.Fatal(err)
	}
	newFailure := func() *runtimecontract.RuntimeCandidateFailure {
		return &runtimecontract.RuntimeCandidateFailure{
			Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid",
			Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
				Path: "$.operations[0].parameters", Actual: "object", Allowed: []string{"array"}, Required: []string{"parameters"},
				ManifestHash: manifest.Hash,
			},
		}
	}

	unboundFailure := newFailure()
	sealed, unbound, err := SealCandidateRejection(unboundFailure, manifest)
	if err != nil || sealed == nil || sealed.Code != "runtime_contract_defect" || unbound == nil ||
		unbound.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || unbound.TerminalCode != "runtime_contract_defect" {
		t.Fatalf("unbound multi-operation diagnostic did not fail closed: failure=%+v directive=%+v err=%v", sealed, unbound, err)
	}

	driftedFailure := newFailure()
	driftedFailure.Diagnostic.WireRule = wireRule.Clone()
	driftedFailure.Diagnostic.WireRule.OperationIndex = 1
	sealed, drifted, err := SealCandidateRejection(driftedFailure, manifest)
	if err != nil || sealed == nil || sealed.Code != "runtime_contract_defect" || drifted == nil ||
		drifted.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || drifted.TerminalCode != "runtime_contract_defect" {
		t.Fatalf("drifted wire identity was not failed closed: failure=%+v directive=%+v err=%v", sealed, drifted, err)
	}
}

func TestCandidateCorrectionFrontierSealsDeclaredParameterEntryReencode(t *testing.T) {
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	encodings := []runtimecontract.RuntimeCandidateParameterEntryEncodingViolation{{
		OperationIndex: 0, ParameterIndex: 1, OperationKind: runtimecontract.RuntimeBlockKindPatchApply, ContainerParameterName: "content",
		MisplacedParameters: []runtimecontract.RuntimeCandidateMisplacedParameter{
			{Name: "baseHash", Type: runtimecontract.RuntimeOperationParameterTypeString},
			{Name: "coverageTargets", Type: runtimecontract.RuntimeOperationParameterTypeStringList},
			{Name: "summary", Type: runtimecontract.RuntimeOperationParameterTypeString},
		},
	}}
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid",
		Reason: "provider parameter entry has unknown sibling fields",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations[0].parameters[1].baseHash", Actual: "baseHash",
			Allowed:                 []string{"name", "string", "integer", "boolean", "stringList"},
			WireRule:                runtimeTestCandidateAuxiliaryWireRuleIdentity(t, manifest, runtimecontract.RuntimeBlockKindPatchApply, 0),
			ViolationKind:           runtimecontract.RuntimeCandidatePayloadViolationParameterEntryEncoding,
			ParameterEntryEncodings: encodings, ManifestHash: manifest.Hash,
		},
	}
	sealed, correction, err := SealCandidateRejection(failure, manifest)
	if err != nil || sealed == nil || correction == nil || correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || correction.Witness == nil {
		t.Fatalf("parameter-entry rejection did not seal one correction: failure=%+v correction=%+v err=%v", sealed, correction, err)
	}
	if !reflect.DeepEqual(correction.Objectives, []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionReencodeParameterEntries}) ||
		correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessParameterEntryEncoding ||
		correction.Witness.Path != "$.operations" ||
		correction.Witness.RejectedValue != runtimecontract.RuntimeCandidateParameterEncodingInlineSiblings ||
		correction.Witness.AlternativeValue != runtimecontract.RuntimeCandidateParameterEncodingNamedEntries ||
		!reflect.DeepEqual(correction.Witness.ParameterEntryEncodings, encodings) {
		t.Fatalf("parameter-entry correction authority=%+v", correction)
	}
	if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, correction); err != nil {
		t.Fatalf("parameter-entry failure/correction lineage rejected: %v", err)
	}

	coverageTargets := []string{"cwi-1"}
	summary := "bounded change summary"
	corrected := candidate
	corrected.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
	corrected.StateChange.Operations[0].Operation.Parameters = append(
		append([]runtimecontract.OperationParameter(nil), candidate.StateChange.Operations[0].Operation.Parameters...),
		runtimecontract.OperationParameter{Name: "coverageTargets", StringList: coverageTargets},
		runtimecontract.OperationParameter{Name: "summary", String: &summary},
	)
	if !candidateCrossesCorrectionWitness(corrected, manifest, *correction.Witness) {
		t.Fatal("strictly decoded independent named entries did not cross parameter-entry witness")
	}
	missing := corrected
	missing.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), corrected.StateChange.Operations...)}
	missing.StateChange.Operations[0].Operation.Parameters = append([]runtimecontract.OperationParameter(nil), corrected.StateChange.Operations[0].Operation.Parameters[:len(corrected.StateChange.Operations[0].Operation.Parameters)-1]...)
	if candidateCrossesCorrectionWitness(missing, manifest, *correction.Witness) {
		t.Fatal("dropping a misplaced parameter crossed re-encode witness")
	}
	wrongType := corrected
	wrongType.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), corrected.StateChange.Operations...)}
	wrongType.StateChange.Operations[0].Operation.Parameters = append([]runtimecontract.OperationParameter(nil), corrected.StateChange.Operations[0].Operation.Parameters...)
	for index := range wrongType.StateChange.Operations[0].Operation.Parameters {
		if wrongType.StateChange.Operations[0].Operation.Parameters[index].Name == "coverageTargets" {
			value := "cwi-1"
			wrongType.StateChange.Operations[0].Operation.Parameters[index].StringList = nil
			wrongType.StateChange.Operations[0].Operation.Parameters[index].String = &value
		}
	}
	if candidateCrossesCorrectionWitness(wrongType, manifest, *correction.Witness) {
		t.Fatal("wrong typed independent entry crossed re-encode witness")
	}

	drifted := correction.Clone()
	drifted.Witness.ParameterEntryEncodings[0].MisplacedParameters[0].Type = runtimecontract.RuntimeOperationParameterTypeBoolean
	if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, drifted); err == nil {
		t.Fatal("tampered parameter-entry witness survived persisted lineage validation")
	}
}

func TestCandidateSchemaFieldPresenceWitnessUsesFieldPresenceNotLiteralValue(t *testing.T) {
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)
	operationManifest := manifest.Operations[0]
	targetField, targetFound, err := runtimecontract.RuntimeOperationCorrectionFieldForRole(operationManifest, runtimecontract.RuntimeOperationCorrectionRoleTarget)
	if err != nil || !targetFound {
		t.Fatalf("target correction field missing: field=%+v err=%v", targetField, err)
	}
	bindingField, bindingFound, err := runtimecontract.RuntimeOperationCorrectionFieldForRole(operationManifest, runtimecontract.RuntimeOperationCorrectionRoleEvidenceBinding)
	if err != nil || !bindingFound {
		t.Fatalf("binding correction field missing: field=%+v err=%v", bindingField, err)
	}
	for _, testCase := range []struct {
		name    string
		path    string
		prepare func(*runtimecontract.RuntimeOperation)
		remove  func(*runtimecontract.RuntimeOperation)
	}{
		{name: "kind", path: "$.operations[0].kind", remove: func(operation *runtimecontract.RuntimeOperation) { operation.Kind = "" }},
		{name: "bindingRefs", path: bindingField.CandidatePath(0), remove: func(operation *runtimecontract.RuntimeOperation) { operation.BindingRefs = nil }},
		{name: "targetRefs", path: targetField.CandidatePath(0), remove: func(operation *runtimecontract.RuntimeOperation) { operation.TargetRefs = nil }},
		{name: "parameters", path: "$.operations[0].parameters", remove: func(operation *runtimecontract.RuntimeOperation) { operation.Parameters = nil }},
		{
			name: "requiredOperationRef", path: "$.operations[0].requiredOperationRef",
			prepare: func(operation *runtimecontract.RuntimeOperation) { operation.RequiredOperationRef = "requirement-1" },
			remove:  func(operation *runtimecontract.RuntimeOperation) { operation.RequiredOperationRef = "" },
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			witness := runtimecontract.RuntimeCandidateCorrectionWitness{
				Dimension: runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField, Path: testCase.path,
				RejectedValue: candidateCorrectionFieldAbsent, AlternativeValue: candidateCorrectionFieldPresent,
			}
			present := candidate
			present.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
			operation := present.StateChange.Operations[0].Operation
			if testCase.prepare != nil {
				testCase.prepare(&operation)
			}
			present.StateChange.Operations[0].Operation = operation
			if !candidateCrossesCorrectionWitness(present, manifest, witness) {
				t.Fatalf("present %s was compared with the literal field_present token", testCase.name)
			}
			missing := present
			missing.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), present.StateChange.Operations...)}
			operation = missing.StateChange.Operations[0].Operation
			testCase.remove(&operation)
			missing.StateChange.Operations[0].Operation = operation
			if candidateCrossesCorrectionWitness(missing, manifest, witness) {
				t.Fatalf("missing %s crossed a field-presence witness", testCase.name)
			}
		})
	}
}

func TestCandidateCorrectionFrontierSealsExactEvidenceBindingAlternative(t *testing.T) {
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)
	if candidate.StateChange == nil || len(candidate.StateChange.Operations) != 1 {
		t.Fatalf("unexpected candidate=%+v", candidate)
	}
	operation := candidate.StateChange.Operations[0].Operation
	operationManifest, found := candidateCorrectionOperationManifest(manifest, operation.Kind)
	if !found {
		t.Fatal("operation manifest missing")
	}
	authorization, err := runtimecontract.RuntimeCandidateOperationBindingAuthorizationFor(operationManifest, operation)
	if err != nil || len(authorization.AllowedBindingRefs) != 1 {
		t.Fatalf("binding authorization=%+v err=%v", authorization, err)
	}
	allowed := authorization.AllowedBindingRefs[0]
	wrong := candidate
	wrong.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
	wrong.StateChange.Operations[0].Operation.BindingRefs = []string{"binding/wrong"}
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema,
		Code:  "candidate_schema_invalid", Signature: "candidate-schema-invalid", Reason: "binding is outside sealed manifest",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations[0].bindingRefs", Actual: "binding/wrong", Allowed: []string{allowed},
			WireRule: runtimeTestCandidateAuxiliaryWireRuleIdentity(t, manifest, operation.Kind, 0), ManifestHash: manifest.Hash,
		},
	}
	frontier := candidateCorrectionFrontier{candidate: &wrong}
	sealed, correction, err := sealCandidateRejectionWithFrontier(failure, manifest, frontier)
	bindingField, bindingFound, bindingErr := runtimecontract.RuntimeOperationCorrectionFieldForRole(operationManifest, runtimecontract.RuntimeOperationCorrectionRoleEvidenceBinding)
	if err != nil || sealed == nil || correction == nil || correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || correction.Witness == nil ||
		correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessEvidenceBinding || correction.Witness.AlternativeValue != allowed ||
		bindingErr != nil || !bindingFound || correction.Witness.Path != bindingField.CandidatePath(0) ||
		correction.Witness.RejectedShapeHash == correction.Witness.AlternativeShapeHash ||
		!reflect.DeepEqual(correction.Objectives, []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSelectEvidenceBinding}) {
		t.Fatalf("evidence-binding correction sealed=%+v directive=%+v err=%v", sealed, correction, err)
	}
	if !candidateCrossesCorrectionWitness(candidate, manifest, *correction.Witness) {
		t.Fatal("exact allowed binding did not cross its sealed witness")
	}
	if candidateCrossesCorrectionWitness(wrong, manifest, *correction.Witness) {
		t.Fatal("rejected binding crossed its sealed witness")
	}
	sameFailure := *failure
	sameDiagnostic := *failure.Diagnostic
	sameDiagnostic.Actual = allowed
	sameFailure.Diagnostic = &sameDiagnostic
	final, noAlternative, err := sealCandidateRejectionWithFrontier(&sameFailure, manifest, candidateCorrectionFrontier{candidate: &candidate})
	if err != nil || final == nil || noAlternative == nil || noAlternative.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || noAlternative.TerminalCode != "candidate_authority_exhausted" {
		t.Fatalf("same binding incorrectly opened correction frontier: final=%+v correction=%+v err=%v", final, noAlternative, err)
	}

	transaction := aggregate.Decision.AuthorityTransaction()
	contractID := runtimecontract.StableAuthorityContractID(aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, transaction)
	failureCopy := *sealed
	proposal := wrong
	// This fixture was originally built from a previously rejected operation.
	// Binding correction itself must be tested against an otherwise empty
	// rejected-operation frontier so the exact allowed binding remains legal on
	// restart.
	aggregate.Facts.Evidence.Rejected = nil
	aggregate.CompletedDispatches = nil
	aggregate.CandidateAttempts = []runtimecontract.RuntimeCandidateAttemptRecord{
		{
			AuthorityContractID: contractID, Transaction: transaction, Attempt: 0, StablePrefixHash: "binding-prefix",
			ManifestHash: manifest.Hash, LogicalRequestID: "binding-attempt-0", State: runtimecontract.RuntimeCandidateAttemptStateFailed,
			Proposal: &proposal, Failure: &failureCopy, Correction: correction.Clone(),
		},
		{
			AuthorityContractID: contractID, Transaction: transaction, Attempt: 1, StablePrefixHash: "binding-prefix",
			ManifestHash: manifest.Hash, LogicalRequestID: "binding-attempt-1", State: runtimecontract.RuntimeCandidateAttemptStatePending,
		},
	}
	if err := validateAttemptCandidateCrossesPersistedWitness(aggregate, manifest, candidate); err != nil {
		t.Fatalf("attempt 1 exact binding rejected: %v", err)
	}
}

func TestCandidateSchemaCorrectionDoesNotTreatDeclaredOptionalParameterAsForbidden(t *testing.T) {
	manifest := runtimecontract.RuntimeCandidateOperationManifest{
		Parameters: []runtimecontract.RuntimeOperationParameterContract{{Name: "optional", Required: false}},
	}
	if candidateCorrectionParameterRemovalAllowed(manifest, "optional") {
		t.Fatal("declared optional parameter authorized a forbidden-field removal")
	}
	manifest.ForbiddenParameters = []string{"optional"}
	if !candidateCorrectionParameterRemovalAllowed(manifest, "optional") {
		t.Fatal("explicitly forbidden declared parameter did not authorize removal")
	}
}

func TestCandidateCorrectionFrontierRequiresAlternativeManagedValidationRecipe(t *testing.T) {
	aggregate := validationAggregate(t)
	candidate := runtimeTestBindCandidateToCurrentFocus(t, aggregate, validationCandidate())
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)
	currentOperation := candidate.Validation.Operations[0].Operation
	frontier := candidateCorrectionFrontier{
		candidate:               &candidate,
		rejectedOperationShapes: []runtimecontract.RuntimeRejectedOperationShape{{Operation: currentOperation}},
	}
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract,
		Code:  candidateAdmissionCodeReplaysRejectedShape, Signature: "recipe-replay", Reason: "replays rejected recipe",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			ManifestHash: manifest.Hash, RejectedShapeHash: runtimecontract.StableRuntimeCandidateSemanticShape(candidate),
			Objectives: []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionChangeReplayedShape},
		},
	}
	withAlternative := manifest.Clone()
	for index := range withAlternative.Operations {
		if withAlternative.Operations[index].Kind == runtimecontract.RuntimeBlockKindManagedValidationSession {
			withAlternative.Operations[index].ValidationRecipes = append(withAlternative.Operations[index].ValidationRecipes, runtimecontract.RuntimeValidationRecipe{ID: "test-managed-validation-alternative-witness", Command: "true"})
		}
	}
	withAlternative.Hash = ""
	withAlternative = withAlternative.Normalized()
	withAlternative.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(withAlternative)
	candidate = runtimeTestMustDeriveCandidateForManifest(t, withAlternative, candidate)
	alternativeCandidate := candidate
	alternativeCandidate.Validation = &runtimecontract.ValidationCandidate{Operations: append([]runtimecontract.ValidationOperation(nil), candidate.Validation.Operations...)}
	alternativeCandidate.Validation.Operations[0].Operation.Parameters = candidateCorrectionSetStringParameter(
		alternativeCandidate.Validation.Operations[0].Operation.Parameters, "recipeId", "test-managed-validation-alternative-witness",
	)
	alternativeCandidate, deriveErr := runtimecontract.DeriveRuntimeCandidateOperationAuthority(withAlternative, alternativeCandidate)
	if deriveErr != nil {
		t.Fatalf("derive alternative validation recipe candidate: %v", deriveErr)
	}
	if validateErr := runtimecontract.ValidateRuntimeCandidateAgainstManifest(withAlternative, alternativeCandidate); validateErr != nil {
		t.Fatalf("validate alternative validation recipe candidate: %v", validateErr)
	}
	frontier.candidate = &candidate
	failure.Diagnostic.ManifestHash = withAlternative.Hash
	failure.Diagnostic.RejectedShapeHash = runtimecontract.StableRuntimeCandidateSemanticShape(candidate)
	_, correction, err := sealCandidateRejectionWithFrontier(failure, withAlternative, frontier)
	var managedValidation runtimecontract.RuntimeCandidateOperationManifest
	for _, operation := range withAlternative.Operations {
		if operation.Kind == runtimecontract.RuntimeBlockKindManagedValidationSession {
			managedValidation = operation
			break
		}
	}
	recipeField, recipeFieldFound, recipeFieldErr := runtimecontract.RuntimeOperationCorrectionFieldForRole(managedValidation, runtimecontract.RuntimeOperationCorrectionRoleValidationRecipe)
	if err != nil || correction == nil || correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || correction.Witness == nil ||
		correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessValidationRecipe || correction.Witness.AlternativeValue == "test-managed-validation" ||
		recipeFieldErr != nil || !recipeFieldFound || correction.Witness.Path != recipeField.CandidatePath(0) {
		t.Fatalf("managed validation alternative recipe witness=%+v err=%v", correction, err)
	}

	singleRecipe := manifest.Clone()
	singleRecipeCandidate := runtimeTestMustDeriveCandidateForManifest(t, singleRecipe, candidate)
	singleRecipeFrontier := frontier
	singleRecipeFrontier.candidate = &singleRecipeCandidate
	failure.Diagnostic.ManifestHash = singleRecipe.Hash
	failure.Diagnostic.RejectedShapeHash = runtimecontract.StableRuntimeCandidateSemanticShape(singleRecipeCandidate)
	_, exhausted, err := sealCandidateRejectionWithFrontier(failure, singleRecipe, singleRecipeFrontier)
	if err != nil || exhausted == nil || exhausted.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || exhausted.TerminalCode != "candidate_authority_exhausted" {
		t.Fatalf("single-recipe frontier did not exhaust: directive=%+v err=%v", exhausted, err)
	}
}

func TestCandidateCorrectionFrontierSealsOperationKindFromTypedDimension(t *testing.T) {
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Operations) != 1 || manifest.Operations[0].Kind != runtimecontract.RuntimeBlockKindPatchApply {
		t.Fatalf("unexpected operation manifest: %+v", manifest.Operations)
	}
	alternativeAuthorization := manifest.Operations[0]
	alternativeAuthorization.Kind = runtimecontract.RuntimeBlockKindPatchPreview
	previewContract, _ := runtimecontract.RuntimeOperationContractForKind(runtimecontract.RuntimeBlockKindPatchPreview)
	alternativeAuthorization.ValueRules = previewContract.ValueRules
	alternativeAuthorization.Variants = previewContract.Variants
	manifest.Operations = append(manifest.Operations, alternativeAuthorization)
	manifest.Hash = ""
	manifest = manifest.Normalized()
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)

	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract,
		Code:  candidateAdmissionCodeReplaysRejectedShape, Signature: "kind-replay", Reason: "replays rejected kind",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			ManifestHash: manifest.Hash, RejectedShapeHash: runtimecontract.StableRuntimeCandidateSemanticShape(candidate),
			Objectives: []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionChangeReplayedShape},
		},
	}
	frontier := candidateCorrectionFrontier{
		candidate:               &candidate,
		rejectedOperationShapes: []runtimecontract.RuntimeRejectedOperationShape{{Operation: candidate.StateChange.Operations[0].Operation}},
	}
	_, correction, err := sealCandidateRejectionWithFrontier(failure, manifest, frontier)
	kindField := runtimecontract.RuntimeOperationKindCorrectionField()
	if err != nil || correction == nil || correction.Witness == nil ||
		correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessOperationKind ||
		correction.Witness.AlternativeValue != runtimecontract.RuntimeBlockKindPatchPreview ||
		correction.Witness.Path != kindField.CandidatePath(0) {
		t.Fatalf("typed operation-kind correction witness=%+v err=%v", correction, err)
	}
	alternative := candidate
	alternative.StateChange = &runtimecontract.StateChangeCandidate{Operations: append([]runtimecontract.StateChangingOperation(nil), candidate.StateChange.Operations...)}
	alternative.StateChange.Operations[0].Operation.Kind = runtimecontract.RuntimeBlockKindPatchPreview
	if !candidateCrossesCorrectionWitness(alternative, manifest, *correction.Witness) {
		t.Fatal("typed operation-kind alternative did not cross its sealed witness")
	}
}

func TestCandidateCorrectionFrontierSealsOnlyContractDeclaredClosedParameter(t *testing.T) {
	aggregate := validationAggregate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Operations) != 1 {
		t.Fatalf("unexpected operation manifest: %+v", manifest.Operations)
	}
	contract, found := runtimecontract.RuntimeOperationContractForKind(runtimecontract.StepKindFileList)
	if !found {
		t.Fatal("file list operation contract missing")
	}
	descriptor, found := runtimecontract.RuntimeOperationDescriptorForKind(runtimecontract.StepKindFileList)
	if !found {
		t.Fatal("file list operation descriptor missing")
	}
	fileListAuthorization := manifest.Operations[0]
	fileListAuthorization.Kind = runtimecontract.StepKindFileList
	fileListAuthorization.OwnerModuleID = descriptor.OwnerModuleID
	fileListAuthorization.Parameters = contract.Parameters
	fileListAuthorization.RequireOneOfParameters = contract.RequireOneOfParameters
	fileListAuthorization.TargetCardinality = descriptor.TargetCardinality
	fileListAuthorization.RequireTargetRefs = contract.RequireTargetRefs
	fileListAuthorization.RequiredOperationFields = []string{"kind", "parameters"}
	fileListAuthorization.BindingAuthorizations = []runtimecontract.RuntimeOperationBindingAuthorization{{}}
	fileListAuthorization.ForbiddenParameters = contract.ForbiddenParameters
	fileListAuthorization.Variants = contract.Variants
	fileListAuthorization.ValueRules = contract.ValueRules
	fileListAuthorization.ValidationRecipes = nil
	manifest.Operations = append(manifest.Operations, fileListAuthorization)
	manifest.Hash = ""
	manifest = manifest.Normalized()
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)

	recursive := false
	candidate := runtimecontract.RuntimeCandidate{Validation: &runtimecontract.ValidationCandidate{Operations: []runtimecontract.ValidationOperation{{Operation: runtimecontract.RuntimeOperation{
		ID: "list-workspace", Kind: runtimecontract.StepKindFileList,
		Parameters: []runtimecontract.OperationParameter{{Name: "recursive", Boolean: &recursive}},
	}}}}}
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)
	alternativeCandidate := candidate
	alternativeCandidate.Validation = &runtimecontract.ValidationCandidate{Operations: append([]runtimecontract.ValidationOperation(nil), candidate.Validation.Operations...)}
	alternativeCandidate.Validation.Operations[0].Operation.Parameters = candidateCorrectionSetBooleanParameter(
		alternativeCandidate.Validation.Operations[0].Operation.Parameters, "recursive", true,
	)
	alternativeCandidate, deriveErr := runtimecontract.DeriveRuntimeCandidateOperationAuthority(manifest, alternativeCandidate)
	if deriveErr != nil {
		t.Fatalf("derive closed-parameter alternative candidate: %v", deriveErr)
	}
	if validateErr := runtimecontract.ValidateRuntimeCandidateAgainstManifest(manifest, alternativeCandidate); validateErr != nil {
		t.Fatalf("validate closed-parameter alternative candidate: %v", validateErr)
	}
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract,
		Code:  candidateAdmissionCodeReplaysRejectedShape, Signature: "closed-parameter-replay", Reason: "replays rejected closed parameter",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			ManifestHash: manifest.Hash, RejectedShapeHash: runtimecontract.StableRuntimeCandidateSemanticShape(candidate),
			Objectives: []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionChangeReplayedShape},
		},
	}
	frontier := candidateCorrectionFrontier{
		candidate:               &candidate,
		rejectedOperationShapes: []runtimecontract.RuntimeRejectedOperationShape{{Operation: candidate.Validation.Operations[0].Operation}},
	}
	_, correction, err := sealCandidateRejectionWithFrontier(failure, manifest, frontier)
	closedFields, metadataErr := runtimecontract.RuntimeOperationCorrectionFieldsForRole(fileListAuthorization, runtimecontract.RuntimeOperationCorrectionRoleClosedParameter)
	if metadataErr != nil || len(closedFields) != 1 {
		t.Fatalf("closed parameter metadata=%+v err=%v", closedFields, metadataErr)
	}
	if err != nil || correction == nil || correction.Witness == nil ||
		correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessClosedParameter ||
		correction.Witness.Path != closedFields[0].CandidatePath(0) || correction.Witness.AlternativeValue != "true" {
		t.Fatalf("typed closed-parameter correction witness=%+v err=%v", correction, err)
	}
	alternative := candidate
	alternative.Validation = &runtimecontract.ValidationCandidate{Operations: append([]runtimecontract.ValidationOperation(nil), candidate.Validation.Operations...)}
	alternative.Validation.Operations[0].Operation.Parameters = candidateCorrectionSetBooleanParameter(
		alternative.Validation.Operations[0].Operation.Parameters, closedFields[0].Name, true,
	)
	if !candidateCrossesCorrectionWitness(alternative, manifest, *correction.Witness) {
		t.Fatal("typed closed-parameter alternative did not cross its sealed witness")
	}
}

func TestCandidateCorrectionFrontierRejectsEquivalentManagedTargets(t *testing.T) {
	aggregate := validationAggregate(t)
	original := runtimeTestBindCandidateToCurrentFocus(t, aggregate, validationCandidate())
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(aggregate.Decision, runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)))
	if err != nil {
		t.Fatal(err)
	}
	original = runtimeTestMustDeriveCandidateForManifest(t, manifest, original)

	// Under Pillar 1, non-empty exact_target requires targetRefs consistently across
	// SM-3 manifest admission, LLM schema, and SM-2 receipt verification.
	omittedExact := original
	omittedExact.Validation = &runtimecontract.ValidationCandidate{Operations: append([]runtimecontract.ValidationOperation(nil), original.Validation.Operations...)}
	omittedExact.Validation.Operations[0].Operation = original.Validation.Operations[0].Operation.Clone()
	omittedExact.Validation.Operations[0].Operation.TargetRefs = nil
	omittedExact = runtimeTestMustDeriveCandidateForManifest(t, manifest, omittedExact)
	if err := runtimecontract.ValidateRuntimeCandidateAgainstManifest(manifest, omittedExact); err == nil {
		t.Fatal("non-empty exact_target managed validation must reject omitted targetRefs")
	}

	// Swapping to another authorized target spelling on managed validation is
	// admitted by SM-3 and rejected as an equivalent replay shape.
	multiAggregate := validationAggregateWithPreparation(t, func(initial *RuntimeAggregate) {
		initial.Facts.Focus.TargetRefs = []string{"main.go", "support.go"}
		initial.Facts.Resources.Manifest = &runtimecontract.WorkspaceManifest{
			Revision:   "manifest-multi",
			TargetRefs: []string{"main.go", "support.go"},
		}
	})
	multiOriginal := runtimeTestBindCandidateToCurrentFocus(t, multiAggregate, validationCandidate())
	multiManifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(multiAggregate.Decision, runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(multiAggregate.Facts, multiAggregate.Decision, nil)))
	if err != nil {
		t.Fatal(err)
	}
	multiOriginal = runtimeTestMustDeriveCandidateForManifest(t, multiManifest, multiOriginal)
	swapped := multiOriginal
	swapped.Validation = &runtimecontract.ValidationCandidate{Operations: append([]runtimecontract.ValidationOperation(nil), multiOriginal.Validation.Operations...)}
	swapped.Validation.Operations[0].Operation = multiOriginal.Validation.Operations[0].Operation.Clone()
	swapped.Validation.Operations[0].Operation.TargetRefs = []string{"support.go"}
	swapped = runtimeTestMustDeriveCandidateForManifest(t, multiManifest, swapped)
	if err := runtimecontract.ValidateRuntimeCandidateAgainstManifest(multiManifest, swapped); err != nil {
		t.Fatal(err)
	}
	multiBlocked := []runtimecontract.RuntimeRejectedOperationShape{{Operation: multiOriginal.Validation.Operations[0].Operation}}
	failure := candidateadmission.Evaluate(candidateadmission.EvaluationInput{Manifest: multiManifest, Decision: multiAggregate.Decision, Facts: multiAggregate.Facts, Candidate: swapped, RejectedOperationShapes: multiBlocked})
	if failure == nil || failure.Code != candidateAdmissionCodeReplaysRejectedShape {
		t.Fatalf("equivalent authorized targets bypassed replay check: %+v", failure)
	}
	_, correction, err := sealCandidateRejectionWithFrontier(failure, multiManifest, candidateCorrectionFrontier{candidate: &swapped, rejectedOperationShapes: multiBlocked})
	if err != nil || correction == nil || correction.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || correction.Witness != nil {
		t.Fatalf("equivalent targets offered as new execution: %+v %v", correction, err)
	}

	blocked := []runtimecontract.RuntimeRejectedOperationShape{{Operation: original.Validation.Operations[0].Operation}}
	outside := original
	outside.Validation = &runtimecontract.ValidationCandidate{Operations: append([]runtimecontract.ValidationOperation(nil), original.Validation.Operations...)}
	outside.Validation.Operations[0].Operation = original.Validation.Operations[0].Operation.Clone()
	outside.Validation.Operations[0].Operation.TargetRefs = []string{"outside-authority.go"}
	outside = runtimeTestMustDeriveCandidateForManifest(t, manifest, outside)
	failure = candidateadmission.Evaluate(candidateadmission.EvaluationInput{Manifest: manifest, Decision: aggregate.Decision, Facts: aggregate.Facts, Candidate: outside, RejectedOperationShapes: blocked})
	if failure == nil || failure.Code != candidateadmission.CodeInvalid {
		t.Fatalf("replay masked target authority failure: %+v", failure)
	}

	// Selector-only existing_owner_scope keeps TargetRefs optional on SM-3/SM-2
	// while still rejecting omitted TargetRefs as equivalent managed replay.
	selectorOnly := validationOnlyAggregateWithPreparation(t, func(initial *RuntimeAggregate) {
		initial.Facts.Activation.EvidencePolicies = runtimeManagedValidationEvidencePolicies()
		initial.Facts.Focus.TargetRefs = nil
		initial.Facts.Focus.TargetSelectorRef = "shell/validation"
		initial.Facts.Focus.TargetSelectorOwnerRef = runtimecontract.RuntimeModuleShell
		initial.Facts.Focus.TargetSelectorSubjectRef = "subject-validation"
		initial.Facts.Focus.AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
		initial.Facts.Focus.ValidationRecipeID = runtimeManagedValidationEvidencePolicy().ID
		initial.Facts.Focus.RequiredCheckRefs = []string{"check/" + runtimeManagedValidationEvidencePolicy().ID}
		inv := runtimeTestManagedValidationInventory("operation-admissibility-shell-selector-only")
		inv.TargetRefs = nil
		inv.SelectorRefs = []string{"shell/validation"}
		inv.ValidationRecipeRefs = []string{runtimeManagedValidationEvidencePolicy().ID}
		inv.ValidationSurfaces[0].ProofApplicability = runtimecontract.RuntimeValidationProofDirect
		inv.OperationVariants = []runtimecontract.RuntimeOperationAdmissibilityVariant{{
			Kind:                  runtimecontract.RuntimeBlockKindManagedValidationSession,
			AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
			SelectorRefs:          []string{"shell/validation"},
		}}
		inv.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(inv)
		initial.Facts.Resources.OperationAdmissibilities = append(initial.Facts.Resources.OperationAdmissibilities, inv)
		initial.Facts.Prerequisites.Satisfied = append(initial.Facts.Prerequisites.Satisfied, runtimeTestManagedValidationPrerequisite("operation-admissibility-shell-selector-only"))
	})
	selectorManifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(selectorOnly.Decision, runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(selectorOnly.Facts, selectorOnly.Decision, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if len(selectorManifest.Operations) == 0 || selectorManifest.Operations[0].RequireTargetRefs {
		t.Fatalf("selector-only manifest unexpectedly required targetRefs: %+v", selectorManifest.Operations)
	}
	selectorBase := runtimeTestBindCandidateToCurrentFocus(t, selectorOnly, validationCandidate())
	selectorBase.Validation = &runtimecontract.ValidationCandidate{Operations: append([]runtimecontract.ValidationOperation(nil), selectorBase.Validation.Operations...)}
	selectorBase.Validation.Operations[0].Operation = selectorBase.Validation.Operations[0].Operation.Clone()
	selectorBase.Validation.Operations[0].Operation.TargetRefs = nil
	selectorBase = runtimeTestMustDeriveCandidateForManifest(t, selectorManifest, selectorBase)
	selectorOmitted := selectorBase
	selectorOmitted.Validation = &runtimecontract.ValidationCandidate{Operations: append([]runtimecontract.ValidationOperation(nil), selectorBase.Validation.Operations...)}
	selectorOmitted.Validation.Operations[0].Operation = selectorBase.Validation.Operations[0].Operation.Clone()
	selectorOmitted.Validation.Operations[0].Operation.TargetRefs = nil
	selectorOmitted = runtimeTestMustDeriveCandidateForManifest(t, selectorManifest, selectorOmitted)
	if err := runtimecontract.ValidateRuntimeCandidateAgainstManifest(selectorManifest, selectorOmitted); err != nil {
		t.Fatalf("selector-only validation unexpectedly required targetRefs: %v", err)
	}
	selectorBlocked := []runtimecontract.RuntimeRejectedOperationShape{{Operation: selectorBase.Validation.Operations[0].Operation}}
	failure = candidateadmission.Evaluate(candidateadmission.EvaluationInput{Manifest: selectorManifest, Decision: selectorOnly.Decision, Facts: selectorOnly.Facts, Candidate: selectorOmitted, RejectedOperationShapes: selectorBlocked})
	if failure == nil || failure.Code != candidateAdmissionCodeReplaysRejectedShape {
		t.Fatalf("selector-only optional targets bypassed replay check: %+v", failure)
	}
	_, correction, err = sealCandidateRejectionWithFrontier(failure, selectorManifest, candidateCorrectionFrontier{candidate: &selectorOmitted, rejectedOperationShapes: selectorBlocked})
	if err != nil || correction == nil || correction.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || correction.Witness != nil {
		t.Fatalf("selector-only equivalent targets offered as new execution: %+v %v", correction, err)
	}
}

func TestCandidateCorrectionFrontierSealsLocallyDerivedAndForbiddenParameterDefects(t *testing.T) {
	t.Parallel()
	// 1. Required slot locally_derived_kind, locally_derived_targetRefs, locally_derived_bindingRefs, and locally_derived_parameter_patchType.
	agg, _ := aggregateWithActiveRejectedCandidate(t)
	agg.Decision.RequiredOutput.RequiredOperationSequence = []runtimecontract.RuntimeRequiredOperationVariant{{
		RequirementID: "slot-write-main",
		Kind:          runtimecontract.RuntimeBlockKindPatchApply,
		VariantID:     "file_write",
		TargetRef:     "main.go",
	}}
	manifest, err := BuildRuntimeCandidateContractManifestForAggregate(agg)
	if err != nil {
		t.Fatal(err)
	}
	validSlotPayload := `{"operations":[{"requiredOperationRef":"slot-write-main","parameters":[{"name":"content","string":"package main\n"},{"name":"baseHash","string":"test-semantic-snapshot/main.go"}]}]}`
	validSlotCandidate, err := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(manifest, []byte(validSlotPayload))
	if err != nil {
		t.Fatalf("valid slot payload decode failed: %v", err)
	}

	for _, tc := range []struct {
		name         string
		payload      string
		wantPath     string
		wantRejected string
	}{
		{
			name:         "locally_derived_kind",
			payload:      `{"operations":[{"requiredOperationRef":"slot-write-main","kind":"patch/apply","parameters":[{"name":"content","string":"package main\n"},{"name":"baseHash","string":"test-semantic-snapshot/main.go"}]}]}`,
			wantPath:     "$.operations[0].kind",
			wantRejected: "locally_derived_kind",
		},
		{
			name:         "locally_derived_targetRefs",
			payload:      `{"operations":[{"requiredOperationRef":"slot-write-main","targetRefs":["main.go"],"parameters":[{"name":"content","string":"package main\n"},{"name":"baseHash","string":"test-semantic-snapshot/main.go"}]}]}`,
			wantPath:     "$.operations[0].targetRefs",
			wantRejected: "locally_derived_targetRefs",
		},
		{
			name:         "locally_derived_bindingRefs",
			payload:      `{"operations":[{"requiredOperationRef":"slot-write-main","bindingRefs":["binding/test/cwi-1"],"parameters":[{"name":"content","string":"package main\n"},{"name":"baseHash","string":"test-semantic-snapshot/main.go"}]}]}`,
			wantPath:     "$.operations[0].bindingRefs",
			wantRejected: "locally_derived_bindingRefs",
		},
		{
			name:         "locally_derived_parameter_patchType",
			payload:      `{"operations":[{"requiredOperationRef":"slot-write-main","parameters":[{"name":"patchType","string":"file_write"},{"name":"content","string":"package main\n"},{"name":"baseHash","string":"test-semantic-snapshot/main.go"}]}]}`,
			wantPath:     "$.operations[0].parameters[0].name",
			wantRejected: "locally_derived_parameter_patchType",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, decErr := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(manifest, []byte(tc.payload))
			var payloadDiag *runtimecontract.RuntimeCandidatePayloadDiagnostic
			if !isRuntimePayloadDiagnostic(decErr, &payloadDiag) {
				t.Fatalf("expected payload diagnostic for %s, got %v", tc.name, decErr)
			}
			failure := &runtimecontract.RuntimeCandidateFailure{
				Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "schema-derived",
				Diagnostic: runtimecontract.RuntimeCandidateFailureDiagnosticFromPayloadDiagnostic(payloadDiag),
			}
			sealed, directive, sealErr := SealCandidateRejection(failure, manifest)
			if sealErr != nil || sealed == nil || directive == nil {
				t.Fatalf("%s seal failed: %v", tc.name, sealErr)
			}
			if sealed.Code != "candidate_schema_invalid" || directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || directive.Witness == nil {
				t.Fatalf("%s sealed=%+v directive=%+v", tc.name, sealed, directive)
			}
			wantObj := []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionRemoveForbiddenField}
			if !reflect.DeepEqual(directive.Objectives, wantObj) {
				t.Fatalf("%s objectives = %+v, want %+v", tc.name, directive.Objectives, wantObj)
			}
			if directive.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField ||
				directive.Witness.Path != tc.wantPath ||
				directive.Witness.RejectedValue != tc.wantRejected ||
				directive.Witness.AlternativeValue != candidateCorrectionFieldAbsent {
				t.Fatalf("%s witness = %+v", tc.name, directive.Witness)
			}
			if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, directive); err != nil {
				t.Fatalf("%s pair validation failed: %v", tc.name, err)
			}
			if !candidateCrossesCorrectionWitness(validSlotCandidate, manifest, *directive.Witness) {
				t.Fatalf("%s valid attempt-1 candidate did not cross witness %+v", tc.name, directive.Witness)
			}
		})
	}

	// 2. Explicitly forbidden parameter (summary on validation/managed_session) closes cleanly.
	valAgg := validationAggregate(t)
	valManifest, err := BuildRuntimeCandidateContractManifestForAggregate(valAgg)
	if err != nil {
		t.Fatal(err)
	}
	recipeID := runtimeManagedValidationEvidencePolicy().ID
	validValCandidate, err := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(valManifest, []byte(`{"operations":[{"kind":"validation/managed_session","targetRefs":["main.go"],"parameters":[{"name":"recipeId","string":"`+recipeID+`"}]}]}`))
	if err != nil {
		t.Fatalf("valid validation payload failed: %v", err)
	}
	_, valDecErr := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(valManifest, []byte(`{"operations":[{"kind":"validation/managed_session","targetRefs":["main.go"],"parameters":[{"name":"recipeId","string":"`+recipeID+`"},{"name":"summary","string":"done"}]}]}`))
	var valPayloadDiag *runtimecontract.RuntimeCandidatePayloadDiagnostic
	if !isRuntimePayloadDiagnostic(valDecErr, &valPayloadDiag) {
		t.Fatalf("expected payload diagnostic for forbidden summary param, got %v", valDecErr)
	}
	sealed, directive, err := SealCandidateRejection(&runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "schema-forbidden-param",
		Diagnostic: runtimecontract.RuntimeCandidateFailureDiagnosticFromPayloadDiagnostic(valPayloadDiag),
	}, valManifest)
	if err != nil || sealed.Code != "candidate_schema_invalid" || directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce ||
		directive.Witness == nil || directive.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField ||
		directive.Witness.RejectedValue != "summary" || directive.Witness.AlternativeValue != candidateCorrectionFieldAbsent ||
		runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, directive) != nil ||
		!candidateCrossesCorrectionWitness(validValCandidate, valManifest, *directive.Witness) {
		t.Fatalf("forbidden parameter summary did not close cleanly: sealed=%+v directive=%+v err=%v", sealed, directive, err)
	}
}
