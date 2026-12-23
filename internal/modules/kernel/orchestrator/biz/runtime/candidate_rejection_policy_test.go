package runtime

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestCandidateRejectionCodeDispositionMatrixIsTotal(t *testing.T) {
	t.Parallel()
	codes := []struct {
		code         string
		disposition  runtimecontract.RuntimeCandidateCorrectionDisposition
		terminalCode string
	}{
		{code: "candidate_contract_invalid", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_schema_invalid", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_replays_rejected_shape", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_partially_replays_rejected_shape", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_replays_no_progress_shape", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_action_evidence_mismatch", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_target_outside_grounding", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_creation_scope_missing_file_target", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_owner_target_effect_overlap", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_owner_constraint_nonconformant", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_operation_value_rule_nonconformant", disposition: runtimecontract.RuntimeCandidateCorrectionCorrectableOnce},
		{code: "candidate_repair_closure_mismatch", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "candidate_repair_closure_mismatch"},
		{code: "candidate_replays_rejected_candidate_shape", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "candidate_retry_exhausted"},
		{code: "candidate_authority_exhausted", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "candidate_authority_exhausted"},
		{code: "candidate_retry_exhausted", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "candidate_retry_exhausted"},
		{code: "workspace_resolution_failed", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "workspace_resolution_failed"},
		{code: "operation_candidate_conformance_probe_invalid", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "operation_candidate_conformance_probe_invalid"},
		{code: "operation_feasibility_probe_invalid", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "operation_feasibility_probe_invalid"},
		{code: "runtime_contract_defect", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "runtime_contract_defect"},
		{code: "provider", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "provider"},
		{code: "provider_transient", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "provider_transient"},
		{code: "provider_authentication", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "provider_authentication"},
		{code: "provider_configuration", disposition: runtimecontract.RuntimeCandidateCorrectionRejectedFinal, terminalCode: "provider_configuration"},
	}
	for _, testCase := range codes {
		disposition, ok := CandidateRejectionCodeDisposition(testCase.code)
		if !ok || disposition != testCase.disposition {
			t.Fatalf("code %q disposition = %q ok=%t, want %q", testCase.code, disposition, ok, testCase.disposition)
		}
		if got := CandidateRejectionTerminalCode(testCase.code); got != testCase.terminalCode {
			t.Fatalf("code %q terminal = %q, want %q", testCase.code, got, testCase.terminalCode)
		}
	}
	if _, ok := CandidateRejectionCodeDisposition("candidate_correction_undefined"); ok {
		t.Fatal("candidate_correction_undefined must not remain an ordinary rejection code")
	}
	if _, ok := CandidateRejectionCodeDisposition("operation_target_not_regular"); ok {
		t.Fatal("owner feasibility code must not enter the candidate correction matrix")
	}
}

func TestCandidateCorrectionObjectivesRequireAllowedOperationKind(t *testing.T) {
	t.Parallel()
	failure := runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid",
		Reason: "provider-private decoder detail",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations[0].kind", Actual: "shell/command", Allowed: []string{"file/write", "patch/apply"},
		},
	}
	objectives := CandidateCorrectionObjectivesForFailure(&failure)
	if len(objectives) != 1 || objectives[0] != runtimecontract.RuntimeCandidateCorrectionSelectOperationKind {
		t.Fatalf("objectives = %+v, want select allowed operation kind", objectives)
	}
}

func TestCandidateCorrectionObjectivesRequireAllowedEvidenceBinding(t *testing.T) {
	t.Parallel()
	failure := runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid",
		Reason: "provider selected a binding outside the sealed manifest",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations[0].bindingRefs", Actual: "binding/wrong", Allowed: []string{"binding/allowed"},
		},
	}
	objectives := CandidateCorrectionObjectivesForFailure(&failure)
	if !reflect.DeepEqual(objectives, []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSelectEvidenceBinding}) {
		t.Fatalf("objectives = %+v, want select allowed evidence binding", objectives)
	}
}

func TestCandidateCorrectionObjectivesKeepMissingFieldsSchemaOnly(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, path, actual, required string
	}{
		{name: "target", path: "$.operations[0].targetRefs", actual: "missing_targetRefs", required: "targetRefs"},
		{name: "kind", path: "$.operations[0].kind", actual: "missing_kind", required: "kind"},
		{name: "binding", path: "$.operations[0].bindingRefs", actual: "empty_bindingRefs", required: "bindingRefs"},
		{name: "parameter", path: "$.operations[0].parameters[name=content]", actual: "missing_content", required: "content"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			failure := runtimecontract.RuntimeCandidateFailure{
				Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid",
				Reason: "required field is missing",
				Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
					Path: testCase.path, Actual: testCase.actual,
					Allowed: []string{"bindingRefs", "kind", "parameters", "targetRefs"}, Required: []string{testCase.required},
				},
			}
			objectives := CandidateCorrectionObjectivesForFailure(&failure)
			want := []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSupplyRequiredField}
			if !reflect.DeepEqual(objectives, want) {
				t.Fatalf("missing field objectives = %+v, want %+v", objectives, want)
			}
		})
	}
}

func TestCandidateCorrectionObjectivesRemoveForbiddenProviderIdentityOnly(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"id", "dependsOn"} {
		t.Run(field, func(t *testing.T) {
			failure := runtimecontract.RuntimeCandidateFailure{
				Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "candidate-schema-invalid",
				Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
					Path: "$.operations[0]." + field, Actual: field,
					Allowed:    []string{"kind", "bindingRefs", "targetRefs", "parameters"},
					Forbidden:  []string{field},
					Required:   []string{"dependsOn"},
					Objectives: []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSatisfyDependency},
				},
			}
			objectives := CandidateCorrectionObjectivesForFailure(&failure)
			want := []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionRemoveForbiddenField}
			if !reflect.DeepEqual(objectives, want) {
				t.Fatalf("provider identity %s objectives = %+v, want %+v", field, objectives, want)
			}
		})
	}
}

func TestSealCandidateRejectionCorrectableRequiresObjectives(t *testing.T) {
	aggregate, candidate := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Operations[0].Target.ExactTargetRefs = append(manifest.Operations[0].Target.ExactTargetRefs, "support.go")
	manifest.Hash = ""
	manifest = manifest.Normalized()
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)
	candidate = runtimeTestMustDeriveCandidateForManifest(t, manifest, candidate)
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract, Code: candidateAdmissionCodeReplaysRejectedShape, Signature: "candidate-replay",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations[0].targetRefs", Actual: "main.go", Allowed: []string{"main.go", "support.go"}, ManifestHash: manifest.Hash,
			RejectedShapeHash: runtimecontract.StableRuntimeCandidateSemanticShape(candidate),
		},
	}
	sealed, directive, err := sealCandidateRejectionWithFrontier(failure, manifest, candidateCorrectionFrontier{
		candidate: &candidate, rejectedOperationShapes: ActiveRejectedOperationShapes(aggregate),
	})
	if err != nil || sealed == nil || directive == nil {
		t.Fatalf("seal correctable = sealed=%+v directive=%+v err=%v", sealed, directive, err)
	}
	if directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || directive.TerminalCode != "" ||
		directive.Witness == nil || directive.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessTarget || directive.Witness.AlternativeValue != "support.go" ||
		!reflect.DeepEqual(directive.Objectives, []runtimecontract.RuntimeCandidateCorrectionObjective{
			runtimecontract.RuntimeCandidateCorrectionChangeReplayedShape,
			runtimecontract.RuntimeCandidateCorrectionReplaceTarget,
		}) {
		t.Fatalf("correctable directive = %+v", directive)
	}
	if CandidateFailureIsRejectedFinal(sealed) {
		t.Fatalf("correctable classification drifted: %+v", sealed)
	}
}

func TestSealCandidateRejectionWithoutObjectiveBecomesContractDefect(t *testing.T) {
	t.Parallel()
	manifest := runtimecontract.RuntimeCandidateContractManifest{Hash: "manifest-hash"}
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract, Code: "candidate_target_outside_grounding", Signature: "outside",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{Path: "$.operations[0].targetRefs", Actual: "other.go"},
	}
	sealed, directive, err := SealCandidateRejection(failure, manifest)
	if err != nil || sealed == nil || directive == nil {
		t.Fatalf("seal incomplete correctable = sealed=%+v directive=%+v err=%v", sealed, directive, err)
	}
	if sealed.Code != "runtime_contract_defect" || directive.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal ||
		directive.TerminalCode != "runtime_contract_defect" || len(directive.Objectives) != 0 {
		t.Fatalf("incomplete correctable must become runtime_contract_defect: sealed=%+v directive=%+v", sealed, directive)
	}
	if !CandidateFailureIsRejectedFinal(sealed) {
		t.Fatalf("defect classification drifted: %+v", sealed)
	}
}

func TestSealCandidateRejectionRequiresConcreteWitnessAndPreservesRequiredFieldCorrection(t *testing.T) {
	t.Parallel()

	manifest := runtimecontract.RuntimeCandidateContractManifest{
		Hash: "manifest-hash", RequiredTopLevelFields: []string{"operations"}, AllowedTopLevelFields: []string{"operations"},
	}
	replay := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract, Code: "candidate_replays_rejected_shape", Signature: "replay", Reason: "same semantic operation",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			ManifestHash: "manifest-hash", RejectedShapeHash: "shape-1",
			Objectives: []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionChangeReplayedShape},
		},
	}
	_, exhausted, err := SealCandidateRejection(replay, manifest)
	if err != nil || exhausted == nil || exhausted.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || exhausted.TerminalCode != "candidate_authority_exhausted" || exhausted.Witness != nil {
		t.Fatalf("objective without witness must exhaust candidate authority: directive=%+v err=%v", exhausted, err)
	}

	missing := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "schema", Reason: "operations is missing",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations", Actual: "missing_operations", Required: []string{"operations"}, Allowed: []string{"operations"}, ManifestHash: "manifest-hash",
		},
	}
	_, correctable, err := SealCandidateRejection(missing, manifest)
	if err != nil || correctable == nil || correctable.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || correctable.Witness == nil ||
		correctable.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField || correctable.Witness.AlternativeValue != candidateCorrectionFieldPresent {
		t.Fatalf("manifest-required schema field lost correction witness: directive=%+v err=%v", correctable, err)
	}

	aggregate, _ := aggregateWithActiveRejectedCandidate(t)
	manifest, err = runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := runtimecontract.BuildRuntimeCandidateWireContract(manifest)
	if err != nil {
		t.Fatal(err)
	}
	rule, found := runtimecontract.RuntimeCandidateWireRuleForAuxiliaryKind(wire, runtimecontract.RuntimeBlockKindPatchApply)
	if !found {
		t.Fatal("required-field fixture has no patch/apply wire rule")
	}
	wireRule, err := runtimecontract.RuntimeCandidateWireRuleIdentityForOperation(wire, rule, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, testCase := range []struct {
		path     string
		actual   string
		required string
	}{
		{path: "$.operations[0].targetRefs", actual: "missing_targetRefs", required: "targetRefs"},
		{path: "$.operations[0].bindingRefs", actual: "missing_bindingRefs", required: "bindingRefs"},
		{path: "$.operations[0].parameters[name=content]", actual: "missing_content", required: "content"},
	} {
		failure := &runtimecontract.RuntimeCandidateFailure{
			Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "schema", Reason: "required candidate field is missing",
			Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
				Path: testCase.path, Actual: testCase.actual, Required: []string{testCase.required}, WireRule: wireRule.Clone(), ManifestHash: manifest.Hash,
			},
		}
		sealed, directive, err := SealCandidateRejection(failure, manifest)
		if err != nil || directive == nil || directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || directive.Witness == nil ||
			directive.Witness.Path != testCase.path || directive.Witness.RejectedValue != candidateCorrectionFieldAbsent || directive.Witness.AlternativeValue != candidateCorrectionFieldPresent ||
			!reflect.DeepEqual(directive.Objectives, []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSupplyRequiredField}) ||
			runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, directive) != nil {
			t.Fatalf("required field %s lost exact correction witness: directive=%+v err=%v", testCase.path, directive, err)
		}
	}
}

func TestSealCandidateRejectionUsesTypedRawRemovalWitnesses(t *testing.T) {
	aggregate, _ := aggregateWithActiveRejectedCandidate(t)
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		aggregate.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromContext(runtimecontract.RuntimeCandidateContextForDecision(aggregate.Facts, aggregate.Decision, nil)),
	)
	if err != nil {
		t.Fatal(err)
	}
	wireRule := runtimeTestCandidateAuxiliaryWireRuleIdentity(t, manifest, runtimecontract.RuntimeBlockKindPatchApply, 0)

	for _, field := range []string{"id", "dependsOn"} {
		failure := &runtimecontract.RuntimeCandidateFailure{
			Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "raw-field", Reason: "raw canonical field is forbidden",
			Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
				Path: "$.operations[0]." + field, Actual: field, Forbidden: []string{field},
				WireRule: wireRule.Clone(), ManifestHash: manifest.Hash,
			},
		}
		_, correction, err := SealCandidateRejection(failure, manifest)
		if err != nil || correction == nil || correction.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || correction.Witness == nil ||
			correction.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField || correction.Witness.AlternativeValue != candidateCorrectionFieldAbsent {
			t.Fatalf("raw %s removal directive=%+v err=%v", field, correction, err)
		}
	}
}

func TestSealCandidateRejectionUnknownCodeBecomesContractDefect(t *testing.T) {
	t.Parallel()
	manifest := runtimecontract.RuntimeCandidateContractManifest{Hash: "manifest-hash"}
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract, Code: "candidate_correction_undefined", Signature: "undefined",
		Reason: "legacy catch-all must not remain ordinary",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations.targetRefs", Actual: "validation-entry", Allowed: []string{"repair-target"}, ManifestHash: manifest.Hash,
			Objectives: []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionReplaceTarget},
		},
	}
	sealed, directive, err := SealCandidateRejection(failure, manifest)
	if err != nil || sealed == nil || directive == nil {
		t.Fatalf("seal unknown = sealed=%+v directive=%+v err=%v", sealed, directive, err)
	}
	if sealed.Code != "runtime_contract_defect" || directive.TerminalCode != "runtime_contract_defect" || directive.Witness != nil ||
		!strings.Contains(sealed.Reason, `sourceCode="candidate_correction_undefined"`) ||
		strings.Contains(sealed.Reason, failure.Reason) || !reflect.DeepEqual(sealed.Diagnostic, failure.Diagnostic) {
		t.Fatalf("unknown code must become runtime_contract_defect: sealed=%+v directive=%+v", sealed, directive)
	}
	failure.Code = strings.Repeat("x", 4096)
	bounded, _, err := SealCandidateRejection(failure, manifest)
	if err != nil || len(bounded.Reason) > 256 {
		t.Fatalf("unclassified producer identity is not bounded: %v", err)
	}
}

func TestRepairClosureRejectionPreservesCauseAndCannotOpenCorrection(t *testing.T) {
	t.Parallel()
	manifest := runtimecontract.RuntimeCandidateContractManifest{Hash: "manifest-hash"}
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract, Code: candidateAdmissionCodeRepairClosureMismatch,
		Signature: "candidate-repair-closure-mismatch", Reason: "sealed closure conflicts with the current candidate",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.operations.targetRefs", Actual: "validation-entry", Allowed: []string{"repair-target"}, ManifestHash: manifest.Hash,
		},
	}
	sealed, directive, err := SealCandidateRejection(failure, manifest)
	if err != nil || sealed == nil || directive == nil || sealed.Code != failure.Code || sealed.Reason != failure.Reason ||
		directive.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || directive.TerminalCode != failure.Code ||
		directive.Witness != nil || len(directive.Objectives) != 0 ||
		CandidateAttemptIsCorrectableOnce(runtimecontract.RuntimeCandidateAttemptRecord{Failure: sealed, Correction: directive}) {
		t.Fatalf("closure conflict lost its cause or opened provider correction: failure=%+v correction=%+v err=%v", sealed, directive, err)
	}
}

func TestSealCandidateRejectionRejectedFinalHasTerminal(t *testing.T) {
	t.Parallel()
	manifest := runtimecontract.RuntimeCandidateContractManifest{Hash: "manifest-hash"}
	failure := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassContract, Code: "candidate_replays_rejected_candidate_shape", Signature: "replay-candidate",
	}
	sealed, directive, err := SealCandidateRejection(failure, manifest)
	if err != nil || sealed == nil || directive == nil {
		t.Fatalf("seal final = sealed=%+v directive=%+v err=%v", sealed, directive, err)
	}
	if directive.Disposition != runtimecontract.RuntimeCandidateCorrectionRejectedFinal || directive.TerminalCode != "candidate_retry_exhausted" ||
		len(directive.Objectives) != 0 {
		t.Fatalf("final directive = %+v sealed=%+v", directive, sealed)
	}
}

func TestCandidateCorrectionObjectivesAndSealRejectsAllForbiddenTopLevelFieldsCleanly(t *testing.T) {
	t.Parallel()
	for _, state := range []runtimecontract.ConvergenceState{
		runtimecontract.ConvergenceStateNeedStateChange,
		runtimecontract.ConvergenceStateNeedValidation,
		runtimecontract.ConvergenceStateNeedGovernance,
	} {
		t.Run(string(state), func(t *testing.T) {
			var agg RuntimeAggregate
			var validAttempt1Payload string
			switch state {
			case runtimecontract.ConvergenceStateNeedStateChange:
				agg, _ = aggregateWithActiveRejectedCandidate(t)
				validAttempt1Payload = `{"operations":[{"kind":"patch/apply","parameters":[{"name":"content","string":"package main\n"},{"name":"baseHash","string":"test-semantic-snapshot/main.go"}]}]}`
			case runtimecontract.ConvergenceStateNeedValidation:
				agg = validationAggregate(t)
				validAttempt1Payload = `{"operations":[{"kind":"validation/managed_session","targetRefs":["main.go"],"parameters":[{"name":"recipeId","string":"` + runtimeManagedValidationEvidencePolicy().ID + `"}]}]}`
			case runtimecontract.ConvergenceStateNeedGovernance:
				agg, _ = aggregateWithActiveRejectedCandidate(t)
				decision, err := runtimecontract.SealRuntimeDecision(agg.Facts, runtimecontract.RuntimeDecision{
					State: runtimecontract.ConvergenceStateNeedGovernance,
					Focus: agg.Facts.Focus,
					RequiredOutput: runtimecontract.RequiredOutputContract{
						AcceptedKinds: []string{runtimecontract.RuntimeDefinitionClarificationRequiredOutputKind},
					},
				}, 0)
				if err != nil {
					t.Fatal(err)
				}
				agg.Decision = decision
				validAttempt1Payload = `{"externalDependency":{"kind":"permission","subjectRef":"remote","reason":"need permission"}}`
			}

			manifest, err := BuildRuntimeCandidateContractManifestForAggregate(agg)
			if err != nil {
				t.Fatal(err)
			}
			validCandidate, err := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(manifest, []byte(validAttempt1Payload))
			if err != nil {
				t.Fatalf("attempt-1 valid payload decode failed (%s): %v", state, err)
			}

			fields := append([]string(nil), manifest.ForbiddenTopLevelFields...)
			fields = append(fields, "summary", "extraUnknownTopKey")
			for _, field := range fields {
				isAllowed := false
				for _, allowed := range manifest.AllowedTopLevelFields {
					if allowed == field {
						isAllowed = true
						break
					}
				}
				if isAllowed {
					continue
				}
				// Construct raw payload preserving valid top-level envelope plus the single forbidden top-level field.
				raw := validAttempt1Payload[:len(validAttempt1Payload)-1] + `,"` + field + `":"unexpected"}`
				_, decErr := runtimecontract.DecodeRuntimeCandidatePayloadWithManifest(manifest, []byte(raw))
				var payloadDiag *runtimecontract.RuntimeCandidatePayloadDiagnostic
				if decErr == nil || !isRuntimePayloadDiagnostic(decErr, &payloadDiag) {
					t.Fatalf("expected typed payload diagnostic for %s $.%s, got err=%v", state, field, decErr)
				}
				failure := &runtimecontract.RuntimeCandidateFailure{
					Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "schema-forbidden-top",
					Reason: "forbidden top-level field", Diagnostic: runtimecontract.RuntimeCandidateFailureDiagnosticFromPayloadDiagnostic(payloadDiag),
				}
				sealed, directive, sealErr := SealCandidateRejection(failure, manifest)
				if sealErr != nil || sealed == nil || directive == nil {
					t.Fatalf("%s $.%s SealCandidateRejection failed: %v", state, field, sealErr)
				}
				if sealed.Code != "candidate_schema_invalid" {
					t.Fatalf("%s $.%s escalated to %q (%s), want candidate_schema_invalid", state, field, sealed.Code, sealed.Reason)
				}
				if directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || directive.Witness == nil {
					t.Fatalf("%s $.%s did not open CorrectableOnce with witness: %+v", state, field, directive)
				}
				wantObj := []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionRemoveForbiddenField}
				if !reflect.DeepEqual(directive.Objectives, wantObj) {
					t.Fatalf("%s $.%s objectives = %+v, want %+v", state, field, directive.Objectives, wantObj)
				}
				if directive.Witness.Dimension != runtimecontract.RuntimeCandidateCorrectionWitnessSchemaField ||
					directive.Witness.Path != "$."+field ||
					directive.Witness.AlternativeValue != candidateCorrectionFieldAbsent {
					t.Fatalf("%s $.%s witness = %+v", state, field, directive.Witness)
				}
				if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, directive); err != nil {
					t.Fatalf("%s $.%s pair validation failed: %v", state, field, err)
				}
				if !candidateCrossesCorrectionWitness(validCandidate, manifest, *directive.Witness) {
					t.Fatalf("%s $.%s valid attempt-1 candidate did not cross witness %+v", state, field, directive.Witness)
				}
			}
		})
	}

	// Negative control: $.externalDependency.kind missing in need_governance is required-field supply, NOT operation kind.
	govMissingKind := &runtimecontract.RuntimeCandidateFailure{
		Class: runtimecontract.RuntimeCandidateFailureClassSchema, Code: "candidate_schema_invalid", Signature: "schema",
		Diagnostic: &runtimecontract.RuntimeCandidateFailureDiagnostic{
			Path: "$.externalDependency.kind", Actual: "missing_kind", Required: []string{"kind", "subjectRef", "reason"},
			Allowed: []string{"kind", "subjectRef", "reason"},
		},
	}
	if got := CandidateCorrectionObjectivesForFailure(govMissingKind); !reflect.DeepEqual(got, []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSupplyRequiredField}) {
		t.Fatalf("$.externalDependency.kind objectives = %+v, want [supply_required_field]", got)
	}
}

func isRuntimePayloadDiagnostic(err error, out **runtimecontract.RuntimeCandidatePayloadDiagnostic) bool {
	diag, ok := err.(*runtimecontract.RuntimeCandidatePayloadDiagnostic)
	if ok && out != nil {
		*out = diag
	}
	return ok
}

func TestCandidateCorrectionAssessmentAndGovernanceTopLevelValues(t *testing.T) {
	t.Parallel()
	const (
		goodFocus = "semantic-focus-613f80638ff4575470c2-adac19dc3ed73d7f2e2c"
		typoFocus = "semantic-focus-613f80638ff4575470c2-adac19dc3ed73d7e2e2c"
	)
	assessPolicy, _ := runtimecontract.RuntimeConvergenceEffectPolicyFor(runtimecontract.ConvergenceStateNeedAssessment)
	manifest := runtimecontract.RuntimeCandidateContractManifest{
		Revision:               runtimecontract.RuntimeCandidateContractManifestRevision,
		State:                  runtimecontract.ConvergenceStateNeedAssessment,
		EffectPolicy:           assessPolicy,
		AllowedTopLevelFields:  []string{"focusId", "sliceId", "coverageWorkItemIds", "disposition", "items", "gap", "summary", "evidenceRefs", "artifactRefs"},
		RequiredTopLevelFields: []string{"focusId", "coverageWorkItemIds", "disposition", "summary"},
		Bindings: []runtimecontract.CoverageEvidenceBinding{
			{
				ID:                 "binding-026",
				FocusID:            goodFocus,
				CoverageWorkItemID: "cwi-026",
			},
		},
	}
	manifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(manifest)

	t.Run("focusId typo seals correctable_once and crosses on attempt 1", func(t *testing.T) {
		badCandidate := runtimecontract.RuntimeCandidate{
			Assessment: &runtimecontract.AssessmentCandidate{
				FocusID:             typoFocus,
				CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-026"},
				Disposition:         runtimecontract.AssessmentDispositionSatisfied,
				Summary:             "done",
				EvidenceRefs:        []string{"runtime-receipt|abc"},
			},
		}
		err := runtimecontract.ValidateRuntimeCandidateAgainstManifest(manifest, badCandidate)
		var contractDiag *runtimecontract.RuntimeCandidateContractDiagnostic
		if err == nil || !errors.As(err, &contractDiag) {
			t.Fatalf("expected contract diagnostic for focusId typo, got %v", err)
		}
		failure := &runtimecontract.RuntimeCandidateFailure{
			Class:      runtimecontract.RuntimeCandidateFailureClassSchema,
			Code:       "candidate_schema_invalid",
			Signature:  "candidate-schema-invalid",
			Reason:     err.Error(),
			Diagnostic: runtimecontract.RuntimeCandidateFailureDiagnosticFromContractDiagnostic(contractDiag),
		}
		sealed, directive, sealErr := SealCandidateRejection(failure, manifest)
		if sealErr != nil || directive == nil || directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || directive.Witness == nil {
			t.Fatalf("expected correctable_once witness for focusId typo, sealed=%+v directive=%+v err=%v", sealed, directive, sealErr)
		}
		if directive.Witness.Path != "$.focusId" || directive.Witness.RejectedValue != typoFocus || directive.Witness.AlternativeValue != goodFocus {
			t.Fatalf("unexpected focusId witness: %+v", directive.Witness)
		}
		if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, directive); err != nil {
			t.Fatalf("pair validation failed: %v", err)
		}
		goodCandidate := runtimecontract.RuntimeCandidate{
			Assessment: &runtimecontract.AssessmentCandidate{
				FocusID:             goodFocus,
				CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-026"},
				Disposition:         runtimecontract.AssessmentDispositionSatisfied,
				Summary:             "done",
				EvidenceRefs:        []string{"runtime-receipt|abc"},
			},
		}
		if !candidateCrossesCorrectionWitness(goodCandidate, manifest, *directive.Witness) {
			t.Fatalf("corrected attempt-1 focusId did not cross witness %+v", directive.Witness)
		}
		if candidateCrossesCorrectionWitness(badCandidate, manifest, *directive.Witness) {
			t.Fatalf("repeated typo focusId should not cross witness %+v", directive.Witness)
		}

		// Forged alternative not in Allowed must fail pair validation.
		forged := directive.Clone()
		forged.Witness.AlternativeValue = "semantic-focus-forged"
		forged.Objectives = []runtimecontract.RuntimeCandidateCorrectionObjective{runtimecontract.RuntimeCandidateCorrectionSupplyRequiredField}
		if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, forged); err == nil {
			t.Fatal("expected forged focusId alternative to be rejected")
		}
	})

	t.Run("coverageWorkItemIds mismatch seals correctable_once", func(t *testing.T) {
		badCandidate := runtimecontract.RuntimeCandidate{
			Assessment: &runtimecontract.AssessmentCandidate{
				FocusID:             goodFocus,
				CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-999"},
				Disposition:         runtimecontract.AssessmentDispositionSatisfied,
				Summary:             "done",
				EvidenceRefs:        []string{"runtime-receipt|abc"},
			},
		}
		err := runtimecontract.ValidateRuntimeCandidateAgainstManifest(manifest, badCandidate)
		var contractDiag *runtimecontract.RuntimeCandidateContractDiagnostic
		if err == nil || !errors.As(err, &contractDiag) {
			t.Fatalf("expected contract diagnostic, got %v", err)
		}
		failure := &runtimecontract.RuntimeCandidateFailure{
			Class:      runtimecontract.RuntimeCandidateFailureClassSchema,
			Code:       "candidate_schema_invalid",
			Signature:  "candidate-schema-invalid",
			Reason:     err.Error(),
			Diagnostic: runtimecontract.RuntimeCandidateFailureDiagnosticFromContractDiagnostic(contractDiag),
		}
		sealed, directive, sealErr := SealCandidateRejection(failure, manifest)
		if sealErr != nil || directive == nil || directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || directive.Witness == nil || directive.Witness.AlternativeValue != "cwi-026" {
			t.Fatalf("unexpected coverageWorkItemIds seal: sealed=%+v directive=%+v err=%v", sealed, directive, sealErr)
		}
		if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, directive); err != nil {
			t.Fatalf("pair validation failed: %v", err)
		}
	})

	t.Run("invalid disposition seals correctable_once", func(t *testing.T) {
		badCandidate := runtimecontract.RuntimeCandidate{
			Assessment: &runtimecontract.AssessmentCandidate{
				FocusID:             goodFocus,
				CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-026"},
				Disposition:         runtimecontract.AssessmentDisposition("bogus"),
				Summary:             "done",
			},
		}
		err := runtimecontract.ValidateRuntimeCandidateAgainstManifest(manifest, badCandidate)
		var contractDiag *runtimecontract.RuntimeCandidateContractDiagnostic
		if err == nil || !errors.As(err, &contractDiag) {
			t.Fatalf("expected contract diagnostic, got %v", err)
		}
		failure := &runtimecontract.RuntimeCandidateFailure{
			Class:      runtimecontract.RuntimeCandidateFailureClassSchema,
			Code:       "candidate_schema_invalid",
			Signature:  "candidate-schema-invalid",
			Reason:     err.Error(),
			Diagnostic: runtimecontract.RuntimeCandidateFailureDiagnosticFromContractDiagnostic(contractDiag),
		}
		sealed, directive, sealErr := SealCandidateRejection(failure, manifest)
		if sealErr != nil || directive == nil || directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || directive.Witness == nil || directive.Witness.AlternativeValue != string(runtimecontract.AssessmentDispositionSatisfied) {
			t.Fatalf("unexpected disposition seal: sealed=%+v directive=%+v err=%v", sealed, directive, sealErr)
		}
		if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, directive); err != nil {
			t.Fatalf("pair validation failed: %v", err)
		}
	})

	t.Run("invalid externalDependency seals correctable_once", func(t *testing.T) {
		govPolicy, _ := runtimecontract.RuntimeConvergenceEffectPolicyFor(runtimecontract.ConvergenceStateNeedGovernance)
		govManifest := runtimecontract.RuntimeCandidateContractManifest{
			Revision:               runtimecontract.RuntimeCandidateContractManifestRevision,
			State:                  runtimecontract.ConvergenceStateNeedGovernance,
			EffectPolicy:           govPolicy,
			AllowedTopLevelFields:  []string{"externalDependency"},
			RequiredTopLevelFields: []string{"externalDependency"},
		}
		govManifest.Hash = runtimecontract.StableRuntimeCandidateContractManifestHash(govManifest)
		badGov := runtimecontract.RuntimeCandidate{Governance: &runtimecontract.GovernanceCandidate{}}
		err := runtimecontract.ValidateRuntimeCandidateAgainstManifest(govManifest, badGov)
		var contractDiag *runtimecontract.RuntimeCandidateContractDiagnostic
		if err == nil || !errors.As(err, &contractDiag) {
			t.Fatalf("expected contract diagnostic, got %v", err)
		}
		failure := &runtimecontract.RuntimeCandidateFailure{
			Class:      runtimecontract.RuntimeCandidateFailureClassSchema,
			Code:       "candidate_schema_invalid",
			Signature:  "candidate-schema-invalid",
			Reason:     err.Error(),
			Diagnostic: runtimecontract.RuntimeCandidateFailureDiagnosticFromContractDiagnostic(contractDiag),
		}
		sealed, directive, sealErr := SealCandidateRejection(failure, govManifest)
		if sealErr != nil || directive == nil || directive.Disposition != runtimecontract.RuntimeCandidateCorrectionCorrectableOnce || directive.Witness == nil || directive.Witness.AlternativeValue != candidateCorrectionFieldPresent {
			t.Fatalf("unexpected externalDependency seal: sealed=%+v directive=%+v err=%v", sealed, directive, sealErr)
		}
		if err := runtimecontract.ValidateRuntimeCandidateFailureCorrectionPair(sealed, directive); err != nil {
			t.Fatalf("pair validation failed: %v", err)
		}
	})
}
