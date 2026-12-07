package workorchruntimecontract

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestRuntimeStrictNullContractSemanticPlanAndGap(t *testing.T) {
	t.Parallel()

	// 1. coverage_order accepts null inapplicable batch/gap & optional fields without raw mutation.
	manifest := semanticContractTestManifest(t)
	orderDoc := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      []common.CoverageWorkItemID{"cwi-001"},
		Proposals:          []RuntimeSemanticProofProposal{},
	}
	orderWire := map[string]any{
		"documentKind":             RuntimeProviderDocumentSemanticPlan,
		"schemaVersion":            RuntimeSemanticPlanDocumentSchemaCurrent,
		"manifestHash":             manifest.Hash,
		"definitionSeedHash":       manifest.DefinitionSeedHash,
		"planStep":                 RuntimeSemanticPlanStepCoverageOrder,
		"coverageOrder":            []string{"cwi-001"},
		"proposals":                []any{},
		"batchId":                  nil,
		"batchSequence":            nil,
		"batchCoverageWorkItemIds": nil,
		"implementationPurpose":    nil,
		"implementationIntent":     nil,
		"resultKind":               nil,
		"gapKind":                  nil,
		"offendingItemRefs":        nil,
		"prerequisiteClaims":       nil,
		"diagnosticMessage":        nil,
	}
	orderRaw, _ := json.Marshal(orderWire)
	before := bytes.Clone(orderRaw)
	decodedOrder, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, orderRaw)
	if err != nil {
		t.Fatalf("coverage_order with strict optional/branch nulls rejected: %v", err)
	}
	if !bytes.Equal(before, orderRaw) {
		t.Fatal("decoder mutated raw bytes")
	}
	if StableRuntimeSemanticPlanDocumentHash(decodedOrder) != StableRuntimeSemanticPlanDocumentHash(orderDoc) {
		t.Fatal("strict null decode changed canonical document hash")
	}

	// Required field as null on coverage_order must reject; non-null cross-branch or unknown field must reject.
	for _, field := range []string{"documentKind", "schemaVersion", "manifestHash", "definitionSeedHash", "planStep", "coverageOrder", "proposals"} {
		mutated := cloneJSONMap(t, orderWire)
		mutated[field] = nil
		if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, mustJSONBytes(t, mutated)); err == nil {
			t.Fatalf("coverage_order required field %q=null was accepted", field)
		}
	}
	for name, tc := range map[string]struct {
		mutate     func(map[string]any)
		wantActual string
	}{
		"cross-branch batchId":       {mutate: func(m map[string]any) { m["batchId"] = "batch-1" }, wantActual: "must_be_null_for_plan_step"},
		"cross-branch gapKind":       {mutate: func(m map[string]any) { m["gapKind"] = string(RuntimeDefinitionGapSemanticAmbiguity) }, wantActual: "must_be_null_for_plan_step"},
		"non-null diagnosticMessage": {mutate: func(m map[string]any) { m["diagnosticMessage"] = "invalid explanation" }, wantActual: "must_be_null_for_plan_step"},
		"unknown field even null":    {mutate: func(m map[string]any) { m["extraField"] = nil }, wantActual: "unknown_field"},
		"non-empty wrong branch":     {mutate: func(m map[string]any) { m["offendingItemRefs"] = []string{"cwi-001"} }, wantActual: "must_be_null_for_plan_step"},
	} {
		mutated := cloneJSONMap(t, orderWire)
		tc.mutate(mutated)
		_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, mustJSONBytes(t, mutated))
		if err == nil {
			t.Fatalf("coverage_order invalid case %q was accepted", name)
		}
		var diag *RuntimeCandidatePayloadDiagnostic
		if !errors.As(err, &diag) || diag.Actual != tc.wantActual {
			t.Fatalf("coverage_order case %q got diagnostic %+v (err=%v), want actual=%q", name, diag, err, tc.wantActual)
		}
		if tc.wantActual == "must_be_null_for_plan_step" &&
			(!reflect.DeepEqual(diag.Required, []string{"null"}) || !reflect.DeepEqual(diag.Allowed, []string{"null"})) {
			t.Fatalf("coverage_order case %q expected Required=[\"null\"] Allowed=[\"null\"]: %+v", name, diag)
		}
	}

	for _, tc := range []struct {
		name string
	}{
		{name: "simultaneous non-null cross-branch and diagnosticMessage violations"},
	} {
		mutated := cloneJSONMap(t, orderWire)
		mutated["batchCoverageWorkItemIds"] = []string{"cwi-001"}
		mutated["diagnosticMessage"] = "No definition clarification required."
		raw := mustJSONBytes(t, mutated)
		rawBefore := bytes.Clone(raw)
		_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, raw)
		if err == nil {
			t.Fatalf("%s unexpectedly accepted", tc.name)
		}
		if !bytes.Equal(rawBefore, raw) {
			t.Fatalf("%s mutated raw bytes", tc.name)
		}
		var firstDiag *RuntimeCandidatePayloadDiagnostic
		if !errors.As(err, &firstDiag) || firstDiag.Path != "$.batchCoverageWorkItemIds" || firstDiag.Actual != "must_be_null_for_plan_step" {
			t.Fatalf("%s expected first sorted diagnostic $.batchCoverageWorkItemIds, got %+v (err=%v)", tc.name, firstDiag, err)
		}
		joined, ok := err.(interface{ Unwrap() []error })
		if !ok {
			t.Fatalf("%s expected joined error preserving all null-only violations, got %T", tc.name, err)
		}
		unwrapped := joined.Unwrap()
		if len(unwrapped) != 2 {
			t.Fatalf("%s expected 2 unwrapped diagnostics, got %d (%v)", tc.name, len(unwrapped), unwrapped)
		}
		wantPaths := []string{"$.batchCoverageWorkItemIds", "$.diagnosticMessage"}
		for idx, itemErr := range unwrapped {
			var diag *RuntimeCandidatePayloadDiagnostic
			if !errors.As(itemErr, &diag) || diag.Path != wantPaths[idx] || diag.Actual != "must_be_null_for_plan_step" ||
				!reflect.DeepEqual(diag.Required, []string{"null"}) || !reflect.DeepEqual(diag.Allowed, []string{"null"}) {
				t.Fatalf("%s unwrapped[%d] = %+v (err=%v), want path=%q must_be_null_for_plan_step", tc.name, idx, diag, itemErr, wantPaths[idx])
			}
		}
	}

	// 2. proof_batch accepts null coverageOrder/gap & optional proposal/target fields.
	proofWire := map[string]any{
		"documentKind":             RuntimeProviderDocumentSemanticPlan,
		"schemaVersion":            RuntimeSemanticPlanDocumentSchemaCurrent,
		"manifestHash":             manifest.Hash,
		"definitionSeedHash":       manifest.DefinitionSeedHash,
		"planStep":                 RuntimeSemanticPlanStepProofBatch,
		"batchId":                  "batch-1",
		"batchSequence":            0,
		"batchCoverageWorkItemIds": []string{"cwi-001"},
		"coverageOrder":            nil,
		"implementationPurpose":    nil,
		"implementationIntent":     nil,
		"resultKind":               nil,
		"gapKind":                  nil,
		"offendingItemRefs":        nil,
		"prerequisiteClaims":       nil,
		"diagnosticMessage":        nil,
		"proposals": []any{
			map[string]any{
				"coverageWorkItemId":    "cwi-001",
				"declarationRef":        manifest.ProofObligations[0].DeclarationRef,
				"ownerModuleId":         RuntimeModuleFile,
				"operationKind":         StepKindFileWrite,
				"operationVariantId":    nil,
				"validationRecipeId":    nil,
				"validationInputReview": nil,
				"requiredEvidenceKinds": []string{EvidenceKindStateChange},
				"target": map[string]any{
					"policy":                    RuntimeOperationTargetPolicyProspectiveOwnerTarget,
					"exactTargetRefs":           nil,
					"ownerScopeTargetRefs":      nil,
					"ownerSelectorRefs":         []string{"file/workspace-relative-create"},
					"prospectiveConstraintRefs": []string{"workspace-relative-path"},
					"prospectiveTargetRefs":     []string{"new_file.txt"},
				},
			},
		},
	}
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, mustJSONBytes(t, proofWire)); err != nil {
		t.Fatalf("proof_batch with strict nulls rejected: %v", err)
	}
	for _, field := range []string{"batchId", "batchSequence", "batchCoverageWorkItemIds", "proposals"} {
		mutated := cloneJSONMap(t, proofWire)
		mutated[field] = nil
		if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, mustJSONBytes(t, mutated)); err == nil {
			t.Fatalf("proof_batch required field %q=null accepted", field)
		}
	}
	mutatedCross := cloneJSONMap(t, proofWire)
	mutatedCross["coverageOrder"] = []string{"cwi-001"}
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, mustJSONBytes(t, mutatedCross)); err == nil {
		t.Fatal("proof_batch accepted non-null coverageOrder")
	}

	// 3. definition_clarification_required accepts null normal-branch fields and rejects non-null proposals / null required fields.
	gapManifest, expectedOrder, baseGap := runtimeDefinitionGapDocumentForTest(t)
	gapWire := map[string]any{
		"documentKind":             RuntimeProviderDocumentSemanticPlan,
		"schemaVersion":            RuntimeSemanticPlanDocumentSchemaCurrent,
		"manifestHash":             gapManifest.Hash,
		"definitionSeedHash":       gapManifest.DefinitionSeedHash,
		"planStep":                 RuntimeSemanticPlanStepCoverageOrder,
		"resultKind":               RuntimeDefinitionGapResultKind,
		"gapKind":                  baseGap.GapKind,
		"offendingItemRefs":        baseGap.OffendingItemRefs,
		"prerequisiteClaims":       nil,
		"diagnosticMessage":        baseGap.DiagnosticMessage,
		"batchId":                  nil,
		"batchSequence":            nil,
		"batchCoverageWorkItemIds": nil,
		"coverageOrder":            nil,
		"implementationPurpose":    nil,
		"implementationIntent":     nil,
		"proposals":                nil,
	}
	gapDoc, err := DecodeRuntimeDefinitionGapPayloadWithManifest(gapManifest, expectedOrder, mustJSONBytes(t, gapWire))
	if err != nil {
		t.Fatalf("gap document with strict normal-branch nulls rejected: %v", err)
	}
	if gapDoc.GapKind != baseGap.GapKind {
		t.Fatalf("unexpected gap kind: %+v", gapDoc)
	}
	badGapProposals := cloneJSONMap(t, gapWire)
	badGapProposals["proposals"] = []any{}
	if _, err := DecodeRuntimeDefinitionGapPayloadWithManifest(gapManifest, expectedOrder, mustJSONBytes(t, badGapProposals)); err == nil {
		t.Fatal("gap document accepted non-null proposals: []")
	}
	for _, field := range []string{"gapKind", "offendingItemRefs", "diagnosticMessage"} {
		mutated := cloneJSONMap(t, gapWire)
		mutated[field] = nil
		if _, err := DecodeRuntimeDefinitionGapPayloadWithManifest(gapManifest, expectedOrder, mustJSONBytes(t, mutated)); err == nil {
			t.Fatalf("gap document required field %q=null accepted", field)
		}
	}
}

func TestRuntimeStrictNullContractCandidateOperationsAssessmentGovernance(t *testing.T) {
	t.Parallel()

	// 1. Operations: required slot with null kind/bindingRefs/targetRefs + 4-null parameter siblings.
	opManifest := cardinalityTestManifest(t)
	strictOpWire := map[string]any{
		"operations": []any{
			map[string]any{
				"requiredOperationRef": "first",
				"kind":                 nil,
				"bindingRefs":          nil,
				"targetRefs":           nil,
				"parameters": []any{
					map[string]any{"name": "oldText", "string": "a c", "integer": nil, "boolean": nil, "stringList": nil},
					map[string]any{"name": "newText", "string": "b d", "integer": nil, "boolean": nil, "stringList": nil},
				},
			},
			map[string]any{
				"requiredOperationRef": "second",
				"kind":                 nil,
				"bindingRefs":          nil,
				"targetRefs":           nil,
				"parameters": []any{
					map[string]any{"name": "oldText", "string": "x x", "integer": nil, "boolean": nil, "stringList": nil},
					map[string]any{"name": "newText", "string": "y z", "integer": nil, "boolean": nil, "stringList": nil},
					map[string]any{"name": "occurrence", "string": nil, "integer": 1, "boolean": nil, "stringList": nil},
				},
			},
		},
	}
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(opManifest, mustJSONBytes(t, strictOpWire)); err != nil {
		t.Fatalf("strict all-keys operations wire rejected: %v", err)
	}
	// Non-null derived echo rejected.
	echoKind := cloneJSONMap(t, strictOpWire)
	echoKind["operations"].([]any)[0].(map[string]any)["kind"] = StepKindFileEdit
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(opManifest, mustJSONBytes(t, echoKind)); err == nil || !strings.Contains(err.Error(), "locally_derived_kind") {
		t.Fatalf("expected locally_derived_kind error, got %v", err)
	}
	// Unknown field even null rejected.
	unknownNull := cloneJSONMap(t, strictOpWire)
	unknownNull["operations"].([]any)[0].(map[string]any)["extra"] = nil
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(opManifest, mustJSONBytes(t, unknownNull)); err == nil {
		t.Fatal("unknown field with null value accepted")
	}

	// Git init optional parameters: [] accepted, null rejected; also verify wire rule WITHOUT parameters in ProviderFields accepts [] and rejects null.
	initManifest := mustRuntimeCandidatePayloadManifest(t, RuntimeDecision{
		State: ConvergenceStateNeedStateChange,
		RequiredOutput: RequiredOutputContract{
			AcceptedKinds:        []string{StepKindGitWrite},
			AcceptedEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
			RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
			CoverageWorkItemIDs:  []common.CoverageWorkItemID{"cwi-1"},
			RequiredOperationSequence: []RuntimeRequiredOperationVariant{{
				RequirementID: "init",
				Kind:          StepKindGitWrite,
				VariantID:     "init",
			}},
		},
	})
	emptyParamsWire := `{"operations":[{"requiredOperationRef":"init","kind":null,"bindingRefs":null,"targetRefs":null,"parameters":[]}]}`
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(initManifest, []byte(emptyParamsWire)); err != nil {
		t.Fatalf("git/write init with parameters=[] rejected: %v", err)
	}
	nullParamsWire := `{"operations":[{"requiredOperationRef":"init","kind":null,"bindingRefs":null,"targetRefs":null,"parameters":null}]}`
	var diag *RuntimeCandidatePayloadDiagnostic
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(initManifest, []byte(nullParamsWire)); !errors.As(err, &diag) || diag.Actual != "null" {
		t.Fatalf("git/write init with parameters=null expected Actual=null diagnostic, got %v", err)
	}
	noParamWireContract := RuntimeCandidateWireContract{
		Revision:               RuntimeCandidateWireContractRevision,
		State:                  ConvergenceStateNeedStateChange,
		MaxOperationCount:      1,
		RequiredTopLevelFields: []string{"operations"},
		AllowedTopLevelFields:  []string{"operations"},
		OperationRules: []RuntimeCandidateWireOperationRule{{
			RequiredOperationRef:   "no-param",
			Kind:                   StepKindGitWrite,
			ProviderFields:         []string{"requiredOperationRef"},
			RequiredProviderFields: []string{"requiredOperationRef"},
		}},
	}
	noParamWireContract = noParamWireContract.Normalized()
	noParamWireContract.Hash = StableRuntimeCandidateWireContractHash(noParamWireContract)
	if _, _, err := compileRuntimeCandidateProviderWireOperation(noParamWireContract, json.RawMessage(`{"requiredOperationRef":"no-param","kind":null,"bindingRefs":null,"targetRefs":null,"parameters":[]}`), 0); err != nil {
		t.Fatalf("rule without parameters in ProviderFields rejected parameters=[]: %v", err)
	}
	diag = nil
	if _, _, err := compileRuntimeCandidateProviderWireOperation(noParamWireContract, json.RawMessage(`{"requiredOperationRef":"no-param","kind":null,"bindingRefs":null,"targetRefs":null,"parameters":null}`), 0); !errors.As(err, &diag) || diag.Actual != "null" {
		t.Fatalf("rule without parameters in ProviderFields expected Actual=null on parameters=null, got %v", err)
	}

	// Required targetRefs=null on patch/apply must reject with Actual=null.
	patchManifest := mustRuntimeCandidatePayloadManifest(t, RuntimeDecision{
		State: ConvergenceStateNeedStateChange,
		RequiredOutput: RequiredOutputContract{
			AcceptedKinds: []string{RuntimeBlockKindPatchApply}, AcceptedEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, TargetRefs: []string{"main.go", "second.go"},
		},
	})
	patchNullTarget := `{"operations":[{"kind":"patch/apply","targetRefs":null,"parameters":[{"name":"patchType","string":"file_write"},{"name":"content","string":"ok"},{"name":"baseHash","string":"h"}]}]}`
	diag = nil
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(patchManifest, []byte(patchNullTarget)); !errors.As(err, &diag) || diag.Path != "$.operations[0].targetRefs" || diag.Actual != "null" {
		t.Fatalf("expected targetRefs Actual=null diagnostic, got %v", err)
	}

	// 2. Assessment optional-null vs required-null.
	assessManifest := mustRuntimeCandidatePayloadManifest(t, RuntimeDecision{
		State: ConvergenceStateNeedAssessment,
		Focus: CoverageFocus{ID: "focus-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}},
		RequiredOutput: RequiredOutputContract{
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, AcceptedEffectScopes: []RuntimeEffectScope{RuntimeEffectNone},
		},
	})
	validAssess := map[string]any{
		"focusId":             "focus-1",
		"sliceId":             nil,
		"coverageWorkItemIds": []string{"cwi-1"},
		"disposition":         string(AssessmentDispositionSatisfied),
		"items": []any{
			map[string]any{"coverageWorkItemId": "cwi-1", "satisfied": true, "reason": nil, "evidenceRefs": nil},
		},
		"gap":          nil,
		"summary":      "all satisfied",
		"evidenceRefs": []string{"ev-1"},
		"artifactRefs": nil,
	}
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(assessManifest, mustJSONBytes(t, validAssess)); err != nil {
		t.Fatalf("assessment with optional nulls rejected: %v", err)
	}
	for _, field := range []string{"focusId", "coverageWorkItemIds", "disposition", "summary"} {
		mutated := cloneJSONMap(t, validAssess)
		mutated[field] = nil
		if _, err := DecodeRuntimeCandidatePayloadWithManifest(assessManifest, mustJSONBytes(t, mutated)); err == nil {
			t.Fatalf("assessment required field %q=null accepted", field)
		}
	}
	nullItemSatisfied := cloneJSONMap(t, validAssess)
	nullItemSatisfied["items"].([]any)[0].(map[string]any)["satisfied"] = nil
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(assessManifest, mustJSONBytes(t, nullItemSatisfied)); err == nil {
		t.Fatal("assessment items[0].satisfied=null accepted")
	}

	// 3. Governance optional-null vs required-null.
	govManifest := mustRuntimeCandidatePayloadManifest(t, RuntimeDecision{
		State: ConvergenceStateNeedGovernance,
		RequiredOutput: RequiredOutputContract{
			AcceptedEffectScopes: []RuntimeEffectScope{RuntimeEffectNone},
		},
	})
	validGov := `{"externalDependency":{"kind":"tool_approval","subjectRef":"tool/x","reason":"needs confirmation"}}`
	if _, err := DecodeRuntimeCandidatePayloadWithManifest(govManifest, []byte(validGov)); err != nil {
		t.Fatalf("governance valid payload rejected: %v", err)
	}
	for _, badGov := range []string{
		`{"externalDependency":null}`,
		`{"externalDependency":{"kind":null,"subjectRef":"tool/x","reason":"r"}}`,
		`{"externalDependency":{"kind":"tool_approval","subjectRef":null,"reason":"r"}}`,
		`{"externalDependency":{"kind":"tool_approval","subjectRef":"tool/x","reason":null}}`,
	} {
		if _, err := DecodeRuntimeCandidatePayloadWithManifest(govManifest, []byte(badGov)); err == nil {
			t.Fatalf("governance required null accepted: %s", badGov)
		}
	}
}

func cloneJSONMap(t *testing.T, src map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	var dst map[string]any
	if err := json.Unmarshal(raw, &dst); err != nil {
		t.Fatal(err)
	}
	return dst
}

func mustJSONBytes(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
