package workorchruntimecontract

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestRuntimeSemanticPlanRequestSchemaNarrowsOrderAndProofBatch(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	manifest.CoverageItems = append(manifest.CoverageItems, RuntimeCoverageItem{ID: "cwi-002", SliceID: "slice-2", SourceScope: "dodItem", SourceID: "dod-002", TargetText: "second", Order: 2})
	manifest = sealSemanticTestManifest(t, manifest)
	orderSchema, err := RuntimeSemanticPlanJSONSchemaForRequest(manifest, RuntimeSemanticPlanStepCoverageOrder, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(orderSchema, `"planStep":{"const":"coverage_order"}`) || !strings.Contains(orderSchema, `"maxItems":0`) {
		t.Fatalf("coverage-order schema was not narrowed: %s", orderSchema)
	}
	var orderDecoded map[string]any
	if err := json.Unmarshal([]byte(orderSchema), &orderDecoded); err != nil {
		t.Fatal(err)
	}
	branches := orderDecoded["anyOf"].([]any)
	semanticBranch := branches[0].(map[string]any)
	var proposalsRequired bool
	for _, field := range semanticBranch["required"].([]any) {
		if field == "proposals" {
			proposalsRequired = true
			break
		}
	}
	if !proposalsRequired {
		t.Fatalf("coverage-order schema does not require its explicit empty proposals field: %s", orderSchema)
	}
	proofSchema, err := RuntimeSemanticPlanJSONSchemaForRequest(manifest, RuntimeSemanticPlanStepProofBatch, "batch-1", 1, []common.CoverageWorkItemID{"cwi-002"})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(proofSchema), &decoded); err != nil {
		t.Fatal(err)
	}
	properties := decoded["properties"].(map[string]any)
	if _, found := properties["coverageOrder"]; found {
		t.Fatalf("proof-batch schema repeated SM-3 coverage order: %s", proofSchema)
	}
	proposals := properties["proposals"].(map[string]any)
	proposalProperties := proposals["items"].(map[string]any)["properties"].(map[string]any)
	coverageEnum := proposalProperties["coverageWorkItemId"].(map[string]any)["enum"].([]any)
	if len(coverageEnum) != 1 || coverageEnum[0] != "cwi-002" || proposals["minItems"] != float64(1) || properties["batchId"].(map[string]any)["const"] != "batch-1" {
		t.Fatalf("proof-batch schema did not bind exact batch: %s", proofSchema)
	}
	claimCoverageEnum := properties["prerequisiteClaims"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)["coverageWorkItemId"].(map[string]any)["enum"].([]any)
	offendingRefEnum := properties["offendingItemRefs"].(map[string]any)["items"].(map[string]any)["enum"].([]any)
	if len(claimCoverageEnum) != 1 || claimCoverageEnum[0] != "cwi-002" || len(offendingRefEnum) != 2 || offendingRefEnum[0] != "cwi-002" || offendingRefEnum[1] != "dod-002" {
		t.Fatalf("proof-batch gap schema escaped exact batch scope: %s", proofSchema)
	}
	for _, field := range []string{"requiredEvidenceKinds"} {
		constraint := proposalProperties[field].(map[string]any)
		if constraint["minItems"] != float64(1) || constraint["uniqueItems"] != true {
			t.Fatalf("%s schema permits an empty or duplicate required set: %v", field, constraint)
		}
	}
	if proposalProperties["declarationRef"].(map[string]any)["minLength"] != float64(1) {
		t.Fatalf("declarationRef schema permits an empty value: %v", proposalProperties["declarationRef"])
	}
	target := proposalProperties["target"].(map[string]any)
	if alternatives, ok := target["oneOf"].([]any); !ok || len(alternatives) != 3 {
		t.Fatalf("target schema does not expose the three canonical policies: %v", target)
	}
	prospectiveTargets := target["properties"].(map[string]any)["prospectiveTargetRefs"].(map[string]any)
	if prospectiveTargets["minItems"] != float64(1) || prospectiveTargets["maxItems"] != float64(RuntimeProspectiveTargetRefsMaxCount) || prospectiveTargets["uniqueItems"] != true {
		t.Fatalf("prospective target schema must require a bounded unique set: %v", prospectiveTargets)
	}
	if _, enumBound := prospectiveTargets["items"].(map[string]any)["enum"]; enumBound {
		t.Fatalf("prospective target schema must not require an existing catalog ref: %v", prospectiveTargets)
	}
	if strings.Contains(proofSchema, `"enum":null`) || strings.Contains(proofSchema, `requiredEffectScopes`) {
		t.Fatalf("semantic schema emitted an invalid null enum: %s", proofSchema)
	}
}

func TestRuntimeSemanticPlanRequestSchemaRequiresTypedUndeclaredPrerequisiteClaims(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	schema, err := RuntimeSemanticPlanJSONSchemaForRequest(manifest, RuntimeSemanticPlanStepCoverageOrder, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(schema), &decoded); err != nil {
		t.Fatal(err)
	}
	properties := decoded["properties"].(map[string]any)
	claims := properties["prerequisiteClaims"].(map[string]any)
	if claims["minItems"] != float64(1) || claims["maxItems"] != float64(RuntimeDefinitionClarificationMaxPrerequisiteClaims) || claims["uniqueItems"] != true {
		t.Fatalf("prerequisite claim schema is not bounded and unique: %+v", claims)
	}
	items := claims["items"].(map[string]any)
	if items["additionalProperties"] != false {
		t.Fatalf("prerequisite claim schema accepts unknown fields: %+v", items)
	}
	claimProperties := items["properties"].(map[string]any)
	if claimProperties["factKind"].(map[string]any)["const"] != string(RuntimeOwnerFactSelectableValidationSurface) {
		t.Fatalf("prerequisite claim schema lost the typed fact kind: %+v", claimProperties)
	}
	conditions := decoded["allOf"].([]any)
	if len(conditions) != 1 {
		t.Fatalf("Definition gap claim conditional count = %d: %s", len(conditions), schema)
	}
	condition := conditions[0].(map[string]any)
	if condition["then"].(map[string]any)["required"].([]any)[0] != "prerequisiteClaims" ||
		condition["else"].(map[string]any)["not"].(map[string]any)["required"].([]any)[0] != "prerequisiteClaims" {
		t.Fatalf("undeclared-prerequisite claim conditional is incomplete: %+v", condition)
	}
}

func TestRuntimeSemanticPlanRequestSchemaRequiresExactDefinitionProspectiveAllOfSet(t *testing.T) {
	manifest, document, _ := semanticDeclarationTargetSurfaceFixture(t, RuntimeOperationTargetPolicyProspectiveOwnerTarget)
	schema, err := RuntimeSemanticPlanJSONSchemaForRequest(
		manifest,
		RuntimeSemanticPlanStepProofBatch,
		document.BatchID,
		document.BatchSequence,
		document.BatchCoverageWorkItemIDs,
	)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(schema), &decoded); err != nil {
		t.Fatal(err)
	}
	items := decoded["properties"].(map[string]any)["proposals"].(map[string]any)["items"].(map[string]any)
	found := false
	for _, raw := range items["allOf"].([]any) {
		conditional, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		then, ok := conditional["then"].(map[string]any)
		if !ok {
			continue
		}
		properties, ok := then["properties"].(map[string]any)
		if !ok {
			continue
		}
		target, ok := properties["target"].(map[string]any)
		if !ok {
			continue
		}
		targetProperties, ok := target["properties"].(map[string]any)
		if !ok {
			continue
		}
		constraints, ok := targetProperties["prospectiveConstraintRefs"].(map[string]any)
		if !ok {
			continue
		}
		if constraints["minItems"] != float64(2) {
			continue
		}
		values, ok := constraints["items"].(map[string]any)["enum"].([]any)
		if !ok || constraints["minItems"] != float64(2) || constraints["maxItems"] != float64(2) || constraints["uniqueItems"] != true || len(values) != 2 || values[0] != "new-target-requires-owner-selector" || values[1] != "workspace-relative-path" {
			t.Fatalf("prospective all-of schema = %+v", constraints)
		}
		found = true
		break
	}
	if !found {
		t.Fatalf("proof-batch schema has no exact prospective all-of condition: %s", schema)
	}
}

func TestRuntimeSemanticOwnerFactAcquisitionSchemaUsesOperationSelectorNotDefinitionSelector(t *testing.T) {
	manifest, document, _ := semanticMissingOwnerFactAcquisitionFixture(t)
	if !sameStrings(manifest.ProofObligations[0].RequiredEvidenceKinds, []string{EvidenceKindValidation}) {
		t.Fatalf("owner-fact fixture lost terminal Definition evidence: %+v", manifest.ProofObligations[0])
	}
	schema, err := RuntimeSemanticPlanJSONSchemaForRequest(
		manifest,
		RuntimeSemanticPlanStepProofBatch,
		document.BatchID,
		document.BatchSequence,
		document.BatchCoverageWorkItemIDs,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(schema, `"const":"file/workspace-relative-create"`) {
		t.Fatalf("owner-fact acquisition schema lost exact operation selector: %s", schema)
	}
	prospectiveTargets := runtimeSemanticProspectiveTargetConstraintForTest(t, schema)
	if prospectiveTargets["items"].(map[string]any)["const"] != "validation-readiness.sh" {
		t.Fatalf("owner-fact acquisition schema did not bound the dynamic proposal to the single declared candidate: %v", prospectiveTargets)
	}
	if !strings.Contains(schema, `"requiredEvidenceKinds":{"items":{"const":"state_change"}`) {
		t.Fatalf("owner-fact acquisition schema did not use the current evidence obligation: %s", schema)
	}
	if strings.Contains(schema, `"const":"file/workspace-deliverable"`) {
		t.Fatalf("Definition selector was treated as an operation selector: %s", schema)
	}
	wrong := document.Clone()
	wrong.Proposals[0].Target.OwnerSelectorRefs = []string{"file/workspace-deliverable"}
	var violation *RuntimeSemanticProposalViolationError
	if err := wrong.ValidateAgainstManifest(manifest); !errors.As(err, &violation) || violation.Violation().Path != "$.proposals[0].target.ownerSelectorRefs" {
		t.Fatalf("Definition selector mismatch was not a typed semantic violation: %+v err=%v", violation, err)
	}
}

func TestRuntimeSemanticOwnerFactAcquisitionSchemaBoundsProspectiveTargetByCandidateCardinality(t *testing.T) {
	base, document, _ := semanticMissingOwnerFactAcquisitionFixture(t)
	for _, tc := range []struct {
		name       string
		candidates []string
		wantConst  string
		wantEnum   []string
	}{
		{name: "no candidates"},
		{name: "single candidate", candidates: []string{"validation-readiness.sh"}, wantConst: "validation-readiness.sh"},
		{name: "multiple candidates", candidates: []string{"validation-readiness.sh", "alternate-readiness.sh"}, wantEnum: []string{"alternate-readiness.sh", "validation-readiness.sh"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := base.Clone()
			manifest.ProofObligations[0].DeclarationTargetSelectorCandidateRefs = append([]string(nil), tc.candidates...)
			manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
			if err := manifest.Validate(); err != nil {
				t.Fatalf("candidate-cardinality manifest rejected: %v", err)
			}
			schema, err := RuntimeSemanticPlanJSONSchemaForRequest(
				manifest,
				RuntimeSemanticPlanStepProofBatch,
				document.BatchID,
				document.BatchSequence,
				document.BatchCoverageWorkItemIDs,
			)
			if err != nil {
				t.Fatal(err)
			}
			constraint := runtimeSemanticProspectiveTargetConstraintForTest(t, schema)
			if constraint["minItems"] != float64(1) || constraint["maxItems"] != float64(RuntimeProspectiveTargetRefsMaxCount) {
				t.Fatalf("prospective target constraint permits an empty or unbounded set: %v", constraint)
			}
			items := constraint["items"].(map[string]any)
			actualConst, hasConst := items["const"]
			actualEnum, hasEnum := items["enum"]
			switch {
			case tc.wantConst != "":
				if !hasConst || actualConst != tc.wantConst || hasEnum {
					t.Fatalf("single-candidate constraint = %v", constraint)
				}
			case len(tc.wantEnum) != 0:
				values, ok := actualEnum.([]any)
				if !ok || hasConst || len(values) != len(tc.wantEnum) {
					t.Fatalf("multi-candidate constraint = %v", constraint)
				}
				for index, want := range tc.wantEnum {
					if values[index] != want {
						t.Fatalf("multi-candidate constraint = %v, want %v", constraint, tc.wantEnum)
					}
				}
			default:
				if hasConst || hasEnum {
					t.Fatalf("unbounded prospective selector unexpectedly gained a candidate bound: %v", constraint)
				}
			}
		})
	}
}

func runtimeSemanticProspectiveTargetConstraintForTest(t *testing.T, schema string) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(schema), &decoded); err != nil {
		t.Fatal(err)
	}
	properties, ok := decoded["properties"].(map[string]any)
	if !ok {
		t.Fatalf("semantic schema has no properties: %s", schema)
	}
	proposals, ok := properties["proposals"].(map[string]any)
	if !ok {
		t.Fatalf("semantic schema has no proposals: %s", schema)
	}
	items, ok := proposals["items"].(map[string]any)
	if !ok {
		t.Fatalf("semantic proposal schema has no items: %v", proposals)
	}
	allOf, ok := items["allOf"].([]any)
	if !ok {
		t.Fatalf("semantic proposal schema has no conditional constraints: %v", items)
	}
	for _, rawBranch := range allOf {
		branch, ok := rawBranch.(map[string]any)
		if !ok {
			continue
		}
		then, ok := branch["then"].(map[string]any)
		if !ok {
			continue
		}
		thenProperties, ok := then["properties"].(map[string]any)
		if !ok {
			continue
		}
		target, ok := thenProperties["target"].(map[string]any)
		if !ok {
			continue
		}
		targetProperties, ok := target["properties"].(map[string]any)
		if !ok {
			continue
		}
		prospectiveTarget, ok := targetProperties["prospectiveTargetRefs"].(map[string]any)
		if ok {
			return prospectiveTarget
		}
	}
	t.Fatalf("semantic proposal schema has no owner-fact acquisition prospective target constraint: %s", schema)
	return nil
}

func TestRuntimeSemanticManifestRejectsAcquisitionSelectorDriftFromSealedCatalog(t *testing.T) {
	manifest, _, _ := semanticMissingOwnerFactAcquisitionFixture(t)
	manifest.ProofObligations[0].OwnerFactAcquisition.AcquisitionTargetSelectorRef = "file/workspace-deliverable"
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	if err := manifest.Validate(); err == nil || !strings.Contains(err.Error(), "does not match sealed owner facts") {
		t.Fatalf("drifted acquisition selector was not rejected by manifest validation: %v", err)
	}
}

func TestRuntimeSemanticPlanRejectsDynamicOperationVariant(t *testing.T) {
	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-001", OwnerModuleID: RuntimeModuleMCP, OperationKind: StepKindMCPToolCall,
		OperationVariantID: "mcp/tool_call/server/tool", Target: RuntimeOperationTargetAuthorization{
			Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerSelectorRefs: []string{"server"},
		}, RequiredEvidenceKinds: []string{EvidenceKindValidation}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession},
		ValidationRecipeID: "mcp/tool_call/server/tool", DeclarationRef: "dod/cwi-001",
	}
	var constraint *RuntimeSemanticProposalConstraintError
	if err := proposal.Validate(); !errors.As(err, &constraint) || constraint.Field != "operationVariantId" {
		t.Fatalf("dynamic MCP variant error = %v, constraint = %+v", err, constraint)
	}
}

func TestRuntimeSemanticPlanStaticVariantSchemaUsesOnlyOwnerCatalogFacts(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	gitCatalog := semanticTestOwnerCatalog("semantic-git-catalog", RuntimeModuleGit, []string{StepKindGitWrite})
	gitCatalog.SelectorRefs = []string{"workspace-repository"}
	gitCatalog.OperationVariants = []RuntimeOperationAdmissibilityVariant{{
		Kind: StepKindGitWrite, VariantID: "commit",
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
			RuntimeOperationTargetPolicyExactTarget,
			RuntimeOperationTargetPolicyExistingOwnerScope,
		},
		SelectorRefs: []string{"workspace-repository"},
	}}
	gitCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(gitCatalog)
	manifest.AllowedOwnerModuleIDs = append(manifest.AllowedOwnerModuleIDs, RuntimeModuleGit)
	manifest.AllowedOperationKinds = append(manifest.AllowedOperationKinds, StepKindGitWrite)
	manifest.OwnerCatalogs = append(manifest.OwnerCatalogs, gitCatalog)
	manifest = sealSemanticTestManifest(t, manifest)

	schema, err := RuntimeSemanticPlanJSONSchema(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(schema, `"add"`) || strings.Contains(schema, `"push"`) {
		t.Fatalf("schema leaked unsealed Git variants: %s", schema)
	}
	if !strings.Contains(schema, `"commit"`) {
		t.Fatalf("schema omitted owner-published Git variant: %s", schema)
	}

	// A missing static variant must be repaired from the sealed owner catalog,
	// not from the executable Git contract (which also contains init and add).
	missingVariant := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-001", OwnerModuleID: RuntimeModuleGit, OperationKind: StepKindGitWrite,
		Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerSelectorRefs: []string{"workspace-repository"}},
		RequiredEvidenceKinds: []string{EvidenceKindStateChange}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable}, DeclarationRef: "dod/cwi-001",
	}
	manifestForMissing := manifest.Clone()
	manifestForMissing.AllowedTargetPolicies = append(manifestForMissing.AllowedTargetPolicies, RuntimeOperationTargetPolicyExistingOwnerScope)
	manifestForMissing.Hash = StableRuntimeSemanticPlanManifestHash(manifestForMissing)
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifestForMissing.Hash,
		DefinitionSeedHash: manifestForMissing.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepProofBatch,
		BatchID: "batch-variant", BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		Proposals: []RuntimeSemanticProofProposal{missingVariant},
	}
	var violation *RuntimeSemanticProposalViolationError
	if err := document.ValidateAgainstManifest(manifestForMissing); !errors.As(err, &violation) {
		t.Fatalf("missing owner variant was not rejected with a typed violation: %v", err)
	}
	if got := violation.Violation().Allowed; len(got) != 1 || got[0] != "commit" {
		t.Fatalf("missing variant correction leaked technical variants: %v", got)
	}

	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-001", OwnerModuleID: RuntimeModuleGit, OperationKind: StepKindGitWrite, OperationVariantID: "add",
		Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerSelectorRefs: []string{"workspace-repository"}},
		RequiredEvidenceKinds: []string{EvidenceKindStateChange}, DeclarationRef: "dod/cwi-001",
	}
	var constraint *RuntimeSemanticProposalConstraintError
	if err := validateSemanticProposalAgainstOwnerCatalog(proposal, gitCatalog); !errors.As(err, &constraint) ||
		constraint.Field != "operationVariantId" || len(constraint.Allowed) != 1 || constraint.Allowed[0] != "commit" {
		t.Fatalf("owner variant diagnostic = %+v err=%v", constraint, err)
	}
}

func TestRuntimeSemanticExistingTargetPayloadAndCorrectionUseOwnerReplacementKind(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "semantic-file-existing-catalog", OwnerModuleID: RuntimeModuleFile,
		OperationKinds: []string{StepKindFileWrite, RuntimeBlockKindPatchApply},
		OperationVariants: []RuntimeOperationAdmissibilityVariant{
			{
				Kind: StepKindFileWrite,
				AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
					RuntimeOperationTargetPolicyProspectiveOwnerTarget,
				},
				SelectorRefs: []string{"file/workspace-relative-create"}, ConstraintRefs: []string{"workspace-relative-path"},
			},
			{
				Kind: RuntimeBlockKindPatchApply, VariantID: "text_replace",
				AllowedTargetPolicies: []RuntimeOperationTargetPolicy{
					RuntimeOperationTargetPolicyExactTarget,
					RuntimeOperationTargetPolicyExistingOwnerScope,
				},
			},
		},
		TargetRefs: []string{"existing.go"}, SelectorRefs: []string{"file/workspace-relative-create"},
		ConstraintRefs: []string{"workspace-relative-path"}, ObservedRevision: "tree-existing",
	}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	manifest.AllowedOperationKinds = []string{StepKindFileWrite, RuntimeBlockKindPatchApply}
	manifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{
		RuntimeOperationTargetPolicyExactTarget,
		RuntimeOperationTargetPolicyExistingOwnerScope,
		RuntimeOperationTargetPolicyProspectiveOwnerTarget,
	}
	manifest.OwnerCatalogs = []RuntimeOperationAdmissibility{catalog}
	manifest = sealSemanticTestManifest(t, manifest)

	// The provider-facing schema must reject the bad combination before the
	// document is decoded: file/write is prospective-only in this exact owner
	// snapshot even though exact_target remains available through patch/apply.
	schema, err := RuntimeSemanticPlanJSONSchema(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var schemaDocument map[string]any
	if err := json.Unmarshal([]byte(schema), &schemaDocument); err != nil {
		t.Fatal(err)
	}
	proposalItems := schemaDocument["properties"].(map[string]any)["proposals"].(map[string]any)["items"].(map[string]any)
	var writePolicies []any
	for _, raw := range proposalItems["allOf"].([]any) {
		rule := raw.(map[string]any)
		condition, ok := rule["if"].(map[string]any)
		if !ok {
			continue
		}
		properties, ok := condition["properties"].(map[string]any)
		if !ok || properties["ownerModuleId"] == nil || properties["operationKind"] == nil {
			continue
		}
		owner := properties["ownerModuleId"].(map[string]any)["const"]
		kind := properties["operationKind"].(map[string]any)["const"]
		if owner != RuntimeModuleFile || kind != StepKindFileWrite {
			continue
		}
		thenProperties := rule["then"].(map[string]any)["properties"].(map[string]any)
		targetProperties := thenProperties["target"].(map[string]any)["properties"].(map[string]any)
		writePolicies = targetProperties["policy"].(map[string]any)["enum"].([]any)
		break
	}
	if len(writePolicies) != 1 || writePolicies[0] != string(RuntimeOperationTargetPolicyProspectiveOwnerTarget) {
		t.Fatalf("file/write schema policies = %v", writePolicies)
	}

	payload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-existing","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"exact_target","exactTargetRefs":["existing.go"]},"requiredEvidenceKinds":["state_change"],"declarationRef":"semantic/cwi-001"}]}`
	_, err = DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(payload))
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.proposals[0].operationKind" || len(diagnostic.SemanticViolations) != 1 ||
		len(diagnostic.Allowed) != 1 || diagnostic.Allowed[0] != RuntimeBlockKindPatchApply {
		t.Fatalf("existing-target payload diagnostic = %+v err=%v", diagnostic, err)
	}

	// Attempt 1 carries the same typed owner-catalog alternative. It neither
	// parses the File owner's prose nor creates a new authority generation.
	rejection := RuntimeOriginalDiagnostic{
		SchemaVersion: RuntimeOriginalDiagnosticSchemaCurrent, OwnerModuleID: RuntimeModuleLLM,
		OriginalClass: "semantic_plan", OriginalCode: "proposal_constraint", OriginalMessage: "proposal is outside the sealed owner catalog",
		Signature: "semantic-plan/existing-target-create-only",
		FieldViolations: []RuntimeFieldViolation{{
			Path: diagnostic.Path, Actual: diagnostic.Actual, Allowed: append([]string(nil), diagnostic.Allowed...), Required: append([]string(nil), diagnostic.Required...),
		}},
		SemanticViolations: append([]RuntimeSemanticContractViolation(nil), diagnostic.SemanticViolations...),
	}
	expected := RuntimeExpectedDocumentContract{SemanticContextEncoding: RuntimeSemanticContextEncoding,
		SchemaVersion: RuntimeExpectedDocumentSchemaCurrent,
		DocumentKind:  RuntimeProviderDocumentSemanticPlan, PlanStep: RuntimeSemanticPlanStepProofBatch,
		ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		LogicalRequestID: "semantic-existing-correction", CorrectionAttempt: 1, StablePrefixHash: "stable-prefix-existing",
		BatchID: "batch-existing", BatchSequence: 0, BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, CoverageOrderHash: "coverage-order-existing",
		MaxOutputTokens: 1024, MaxRecoveryAttempts: 1,
	}
	expected.Hash = StableRuntimeExpectedDocumentHash(expected)
	directive, err := DeriveRuntimeSemanticCorrectionDirective(manifest, expected, expected.StablePrefixHash, semanticCorrectionObservationForTest(rejection))
	if err != nil {
		t.Fatal(err)
	}
	if len(directive.Violations) != 1 || directive.Violations[0].Path != "$.proposals[0].operationKind" ||
		len(directive.Violations[0].Allowed) != 1 || directive.Violations[0].Allowed[0] != RuntimeBlockKindPatchApply {
		t.Fatalf("attempt-1 replacement directive = %+v", directive)
	}
}

func TestRuntimeSemanticPlanKeepsOwnerCatalogFactsScoped(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	mcpCatalog := semanticTestOwnerCatalog("semantic-mcp-catalog", RuntimeModuleMCP, []string{StepKindMCPToolCall})
	mcpCatalog.SelectorRefs = []string{"mcp-lsp-bridge"}
	mcpCatalog.ConstraintRefs = []string{"configured-mcp-server"}
	mcpCatalog.ValidationRecipeRefs = []string{"mcp/tool_call/mcp-lsp-bridge/lsp_status"}
	mcpCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(mcpCatalog)
	shellCatalog := semanticTestOwnerCatalog("semantic-shell-catalog", RuntimeModuleShell, []string{RuntimeBlockKindManagedValidationSession})
	shellCatalog.SelectorRefs = []string{"shell-validation-target"}
	shellCatalog.ValidationRecipeRefs = []string{"software-dev-validation-evidence"}
	shellCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
	manifest.AllowedOwnerModuleIDs = append(manifest.AllowedOwnerModuleIDs, RuntimeModuleMCP, RuntimeModuleShell)
	manifest.AllowedOperationKinds = append(manifest.AllowedOperationKinds, StepKindMCPToolCall, RuntimeBlockKindManagedValidationSession)
	manifest.AllowedTargetPolicies = append(manifest.AllowedTargetPolicies, RuntimeOperationTargetPolicyExistingOwnerScope)
	manifest.OwnerCatalogs = append(manifest.OwnerCatalogs, mcpCatalog, shellCatalog)
	manifest = sealSemanticTestManifest(t, manifest)
	payload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/shell","operationKind":"validation/managed_session","target":{"policy":"existing_owner_scope","ownerSelectorRefs":["mcp-lsp-bridge"]},"requiredEvidenceKinds":["validation"],"validationRecipeId":"software-dev-validation-evidence","declarationRef":"dod/cwi-001"}]}`
	_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(payload))
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.proposals[0].target.ownerSelectorRefs" || len(diagnostic.SemanticViolations) != 1 {
		t.Fatalf("owner-scoped selector diagnostic = %+v err=%v", diagnostic, err)
	}
	violation := diagnostic.SemanticViolations[0]
	if len(violation.Allowed) != 1 || violation.Allowed[0] != "shell-validation-target" || violation.Rule != RuntimeSemanticConstraintAllowedValue {
		t.Fatalf("owner-scoped selector violation = %+v", violation)
	}
}

func TestRuntimeSemanticPlanDoesNotExposeMCPEffectToProvider(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	mcpCatalog := semanticTestOwnerCatalog("semantic-mcp-catalog", RuntimeModuleMCP, []string{StepKindMCPToolCall})
	mcpCatalog.SelectorRefs = []string{"mcp-lsp-bridge"}
	mcpCatalog.ValidationRecipeRefs = []string{RuntimeMCPToolValidationRecipeID("mcp-lsp-bridge", "lsp_status")}
	mcpCatalog.ValidationSurfaces = []RuntimeValidationSurface{
		{
			ID: RuntimeMCPToolValidationRecipeID("mcp-lsp-bridge", "lsp_definition"), OwnerModuleID: RuntimeModuleMCP, OperationKind: StepKindMCPToolCall,
			Readiness: RuntimeValidationSurfacePrerequisiteRequired, ReadinessReason: "input_binding_required",
			InputSchemaHash: "lsp-definition-schema", PrerequisiteRef: "lsp-definition-input",
			CheckRefs: []string{RuntimeMCPToolValidationRecipeID("mcp-lsp-bridge", "lsp_definition")}, ProofApplicability: RuntimeValidationProofDirect, EffectScope: RuntimeEffectNone, IdempotencyClass: RuntimeOperationIdempotencySafeToReplay,
		},
		{
			ID: RuntimeMCPToolValidationRecipeID("mcp-lsp-bridge", "lsp_status"), OwnerModuleID: RuntimeModuleMCP, OperationKind: StepKindMCPToolCall,
			Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "lsp-status-schema", InputBindingRef: "lsp-status-empty-input",
			CheckRefs: []string{RuntimeMCPToolValidationRecipeID("mcp-lsp-bridge", "lsp_status")}, ProofApplicability: RuntimeValidationProofDirect, EffectScope: RuntimeEffectNone, IdempotencyClass: RuntimeOperationIdempotencySafeToReplay,
		},
	}
	mcpCatalog.MCPCapabilities = []RuntimeMCPCapabilityContext{{
		ID: "mcp-lsp-bridge:tool:lsp_status", ServerID: "mcp-lsp-bridge", Kind: "tool", OperationKind: StepKindMCPToolCall,
		Name: "lsp_status", EffectScope: string(RuntimeEffectNone), IdempotencyClass: string(RuntimeOperationIdempotencySafeToReplay), Enabled: true,
	}}
	mcpCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(mcpCatalog)
	manifest.AllowedOwnerModuleIDs = append(manifest.AllowedOwnerModuleIDs, RuntimeModuleMCP)
	manifest.AllowedOperationKinds = append(manifest.AllowedOperationKinds, StepKindMCPToolCall)
	manifest.AllowedTargetPolicies = append(manifest.AllowedTargetPolicies, RuntimeOperationTargetPolicyExistingOwnerScope)
	manifest.OwnerCatalogs = append(manifest.OwnerCatalogs, mcpCatalog)
	manifest = sealSemanticTestManifest(t, manifest)
	schema, err := RuntimeSemanticPlanJSONSchema(manifest)
	if err != nil || !strings.Contains(schema, `"mcp/tool_call/mcp-lsp-bridge/lsp_status"`) || strings.Contains(schema, `"mcp/tool_call/mcp-lsp-bridge/lsp_definition"`) || strings.Contains(schema, `requiredEffectScopes`) || strings.Contains(schema, `requiredCheckRefs`) {
		t.Fatalf("MCP effect leaked into provider semantic schema: err=%v schema=%s", err, schema)
	}
	var schemaDocument map[string]any
	if err := json.Unmarshal([]byte(schema), &schemaDocument); err != nil {
		t.Fatalf("decode semantic schema: %v", err)
	}
	properties, ok := schemaDocument["properties"].(map[string]any)
	if !ok {
		t.Fatalf("semantic schema properties missing: %s", schema)
	}
	proposalSchema, ok := properties["proposals"].(map[string]any)
	if !ok {
		t.Fatalf("semantic schema proposals missing: %s", schema)
	}
	proposalItem, ok := proposalSchema["items"].(map[string]any)
	if !ok {
		t.Fatalf("semantic schema proposal item missing: %s", schema)
	}
	proposalProperties, ok := proposalItem["properties"].(map[string]any)
	if !ok {
		t.Fatalf("semantic schema proposal properties missing: %s", schema)
	}
	recipeSchema, ok := proposalProperties["validationRecipeId"].(map[string]any)
	if !ok {
		t.Fatalf("semantic schema validation recipe property missing: %s", schema)
	}
	recipeEnum, ok := recipeSchema["enum"].([]any)
	if !ok || len(recipeEnum) != 1 || recipeEnum[0] != "mcp/tool_call/mcp-lsp-bridge/lsp_status" {
		t.Fatalf("dynamic owner recipe refs were not included in top-level enum: %#v", recipeSchema)
	}
	oldPayload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/mcp","operationKind":"mcp/tool_call","target":{"policy":"existing_owner_scope","ownerSelectorRefs":["mcp-lsp-bridge"]},"requiredEvidenceKinds":["validation"],"requiredEffectScopes":["none"],"validationRecipeId":"mcp/tool_call/mcp-lsp-bridge/lsp_status","declarationRef":"dod/cwi-001"}]}`
	_, err = DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(oldPayload))
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.proposals[0].requiredEffectScopes" || diagnostic.Actual != "unknown_field" {
		t.Fatalf("old provider effect field was not rejected: %+v err=%v", diagnostic, err)
	}
	oldCheckPayload := strings.Replace(oldPayload, `"requiredEffectScopes":["none"]`, `"requiredCheckRefs":["lsp_status_returns_ten_tools"]`, 1)
	_, err = DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(oldCheckPayload))
	diagnostic = nil
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.proposals[0].requiredCheckRefs" || diagnostic.Actual != "unknown_field" {
		t.Fatalf("old provider check field was not rejected: %+v err=%v", diagnostic, err)
	}
}

func TestRuntimeSemanticPlanRequestSchemaRejectsUnscopedProofBatch(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	if _, err := RuntimeSemanticPlanJSONSchemaForRequest(manifest, RuntimeSemanticPlanStepProofBatch, "", 0, nil); err == nil {
		t.Fatal("proof-batch schema accepted an unscoped request")
	}
}

func TestRuntimeSemanticPlanPayloadStrictRoundTrip(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	proposal := semanticContractTestProposal("cwi-001")
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepProofBatch,
		BatchID: "batch-1", BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, Proposals: []RuntimeSemanticProofProposal{proposal},
	}
	payload, err := EncodeRuntimeSemanticPlanPayloadWithManifest(manifest, document)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, payload)
	if err != nil {
		t.Fatal(err)
	}
	if StableRuntimeSemanticPlanDocumentHash(decoded) != StableRuntimeSemanticPlanDocumentHash(document) || !strings.Contains(string(payload), `"documentKind":"semantic_plan"`) {
		t.Fatalf("semantic round trip changed document: %s", payload)
	}
	if !strings.Contains(string(payload), `"batchSequence":0`) || strings.Contains(string(payload), `"coverageOrder"`) {
		t.Fatalf("proof-batch wire identity was not minimal and complete: %s", payload)
	}
}

func TestRuntimeSemanticPlanRejectsExistingCatalogTargetLabeledProspective(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	proposal := semanticContractTestProposal("cwi-001")
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepProofBatch,
		BatchID: "batch-1", BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, Proposals: []RuntimeSemanticProofProposal{proposal},
	}
	payload, err := EncodeRuntimeSemanticPlanPayloadWithManifest(manifest, document)
	if err != nil {
		t.Fatal(err)
	}
	payload = []byte(strings.Replace(string(payload), `"prospectiveTargetRefs":["new-file.go"]`, `"prospectiveTargetRefs":["main.go"]`, 1))
	_, err = DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, payload)
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.proposals[0].target.prospectiveTargetRefs" || len(diagnostic.SemanticViolations) != 1 {
		t.Fatalf("diagnostic = %+v err=%v", diagnostic, err)
	}
	violation := diagnostic.SemanticViolations[0]
	if violation.Rule != RuntimeSemanticConstraintRelational || violation.Actual != "main.go" || len(violation.Required) != 1 || len(violation.Allowed) != 0 {
		t.Fatalf("prospective/existing violation = %+v", violation)
	}
}

func TestRuntimeSemanticPlanTargetPolicyConsistencyKeepsLegalPolicies(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	manifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{
		RuntimeOperationTargetPolicyExactTarget,
		RuntimeOperationTargetPolicyExistingOwnerScope,
		RuntimeOperationTargetPolicyProspectiveOwnerTarget,
	}
	manifest = sealSemanticTestManifest(t, manifest)
	base := semanticContractTestProposal("cwi-001")
	tests := []struct {
		name   string
		target RuntimeOperationTargetAuthorization
	}{
		{name: "exact existing", target: RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"main.go"}}},
		{name: "existing scope", target: RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{"main.go"}}},
		{name: "new prospective", target: base.Target},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			proposal := base
			proposal.Target = test.target
			document := RuntimeSemanticPlanDocument{
				SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash,
				DefinitionSeedHash: manifest.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepProofBatch,
				BatchID: "batch-1", BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, Proposals: []RuntimeSemanticProofProposal{proposal},
			}
			if err := document.ValidateAgainstManifest(manifest); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRuntimeSemanticPlanPayloadRejectsUnknownMissingAndWrongKind(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	base := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"exact_target","exactTargetRefs":["main.go"]},"requiredEvidenceKinds":["state_change"],"declarationRef":"dod/cwi-001"}]}`
	tests := []struct {
		name    string
		payload string
		path    string
	}{
		{name: "unknown proposal", payload: strings.Replace(base, `"declarationRef":"dod/cwi-001"`, `"declarationRef":"dod/cwi-001","dependsOn":[]`, 1), path: "$.proposals[0].dependsOn"},
		{name: "provider artifact authority", payload: strings.Replace(base, `"declarationRef":"dod/cwi-001"`, `"artifactRefs":["main.go"],"declarationRef":"dod/cwi-001"`, 1), path: "$.proposals[0].artifactRefs"},
		{name: "provider metric authority", payload: strings.Replace(base, `"declarationRef":"dod/cwi-001"`, `"metricConstraints":["metric/latency"],"declarationRef":"dod/cwi-001"`, 1), path: "$.proposals[0].metricConstraints"},
		{name: "repeated global order", payload: strings.Replace(base, `"proposals":`, `"coverageOrder":["cwi-001"],"proposals":`, 1), path: "$.coverageOrder"},
		{name: "missing target", payload: strings.Replace(base, `"target":{"policy":"exact_target","exactTargetRefs":["main.go"]},`, "", 1), path: "$.proposals[0]"},
		{name: "wrong kind", payload: strings.Replace(base, `"documentKind":"semantic_plan"`, `"documentKind":"operations"`, 1), path: "$.documentKind"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(test.payload))
			var diagnostic *RuntimeCandidatePayloadDiagnostic
			if !errors.As(err, &diagnostic) || diagnostic.Path != test.path {
				t.Fatalf("diagnostic = %+v err=%v", diagnostic, err)
			}
		})
	}
}

func TestRuntimeSemanticCoverageOrderRequiresExplicitEmptyProposals(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	payload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"coverage_order","coverageOrder":["cwi-001"]}`
	_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(payload))
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Actual != "missing_required" {
		t.Fatalf("diagnostic = %+v err=%v, want missing required proposals", diagnostic, err)
	}
	found := false
	for _, required := range diagnostic.Required {
		if required == "proposals" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("coverage-order diagnostic lost required proposals field: %+v", diagnostic)
	}
}

func TestRuntimeSemanticPlanPayloadPreservesTypedDependencyOrderViolation(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	manifest.CoverageItems[0].PrerequisiteCoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-000"}
	manifest.CoverageItems = append(manifest.CoverageItems, RuntimeCoverageItem{ID: "cwi-000", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-000", TargetText: "prerequisite"})
	manifest = sealSemanticTestManifest(t, manifest)
	payload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"coverage_order","coverageOrder":["cwi-001","cwi-000"],"proposals":[]}`
	_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(payload))
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.coverageOrder" || len(diagnostic.SemanticViolations) != 1 {
		t.Fatalf("diagnostic = %+v err=%v", diagnostic, err)
	}
	violation := diagnostic.SemanticViolations[0]
	if violation.RequiredBeforeID != "cwi-000" || violation.RequiredAfterID != "cwi-001" || violation.ActualBeforePosition != 1 || violation.ActualAfterPosition != 0 {
		t.Fatalf("typed dependency violation = %+v", violation)
	}
}

func TestRuntimeSemanticPlanPayloadRejectsDeletedEffectField(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	payload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"prospective_owner_target","ownerSelectorRefs":["file/workspace-relative-create"],"prospectiveConstraintRefs":["workspace-relative-path"],"prospectiveTargetRefs":["main.go"]},"requiredEvidenceKinds":["state_change"],"requiredEffectScopes":[],"declarationRef":"dod/cwi-001"}]}`
	_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(payload))
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.proposals[0].requiredEffectScopes" || diagnostic.Actual != "unknown_field" {
		t.Fatalf("diagnostic = %+v err=%v", diagnostic, err)
	}
}

func TestRuntimeSemanticPlanPayloadPreservesTypedCatalogRecipeViolation(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	manifest.OwnerCatalogs[0].OwnerModuleID = RuntimeModuleShell
	manifest.OwnerCatalogs[0].OperationKinds = []string{RuntimeBlockKindManagedValidationSession}
	manifest.OwnerCatalogs[0].OperationVariants = nil
	manifest.OwnerCatalogs[0].SelectorRefs = []string{"workspace-validation-target"}
	manifest.OwnerCatalogs[0].ConstraintRefs = nil
	manifest.OwnerCatalogs[0].ValidationRecipeRefs = []string{"recipe/allowed"}
	manifest.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifest.OwnerCatalogs[0])
	manifest.AllowedOwnerModuleIDs = []string{RuntimeModuleShell}
	manifest.AllowedOperationKinds = []string{RuntimeBlockKindManagedValidationSession}
	manifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExistingOwnerScope}
	manifest = sealSemanticTestManifest(t, manifest)
	payload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/shell","operationKind":"validation/managed_session","target":{"policy":"existing_owner_scope","ownerSelectorRefs":["workspace-validation-target"]},"requiredEvidenceKinds":["validation"],"validationRecipeId":"recipe/not-allowed","declarationRef":"dod/cwi-001"}]}`
	_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(payload))
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.proposals[0].validationRecipeId" || diagnostic.Actual != "recipe/not-allowed" || len(diagnostic.SemanticViolations) != 1 {
		t.Fatalf("diagnostic = %+v err=%v", diagnostic, err)
	}
	violation := diagnostic.SemanticViolations[0]
	if violation.Rule != RuntimeSemanticConstraintAllowedValue || violation.CoverageWorkItemID != "cwi-001" || len(violation.Allowed) != 1 || violation.Allowed[0] != "recipe/allowed" {
		t.Fatalf("typed catalog violation = %+v", violation)
	}
}

func TestRuntimeSemanticPlanPayloadEnrichesEmptyExactTargetWithCatalogRefs(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	manifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExactTarget}
	manifest = sealSemanticTestManifest(t, manifest)
	payload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"exact_target","exactTargetRefs":[]},"requiredEvidenceKinds":["state_change"],"declarationRef":"dod/cwi-001"}]}`
	_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, []byte(payload))
	var diagnostic *RuntimeCandidatePayloadDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Path != "$.proposals[0].target.exactTargetRefs" || len(diagnostic.SemanticViolations) != 1 {
		t.Fatalf("diagnostic = %+v err=%v", diagnostic, err)
	}
	violation := diagnostic.SemanticViolations[0]
	if violation.Rule != RuntimeSemanticConstraintNonEmpty || len(violation.Allowed) != 1 || violation.Allowed[0] != "main.go" {
		t.Fatalf("target correction did not include sealed catalog refs: %+v", violation)
	}
}

func TestRuntimeSemanticPlanSchemaAndRequestContextAreManifestBound(t *testing.T) {
	manifest := semanticContractTestManifest(t)
	schema, err := RuntimeSemanticPlanJSONSchema(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{`"semantic_plan"`, `"cwi-001"`, `"blocks/file"`, `"file/write"`, `"prospective_owner_target"`} {
		if !strings.Contains(schema, expected) {
			t.Fatalf("semantic schema does not contain %s: %s", expected, schema)
		}
	}
	target := ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model-1"}
	seed := RuntimeDefinitionSeed{
		SchemaVersion: RuntimeDefinitionSeedSchemaCurrent, DefinitionRevision: manifest.DefinitionRevision, PolicyHash: "policy-1",
		CoverageItems: manifest.CoverageItems, Slices: []RuntimeAcceptanceSlice{{ID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}}},
	}
	seed.Hash = StableRuntimeDefinitionSeedHash(seed)
	manifest.DefinitionSeedHash = seed.Hash
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	context := RuntimeSemanticPlanRequestContext{
		WorkspaceID: manifest.WorkspaceID, RunID: manifest.RunID,
		Definition:      RuntimeDefinitionContext{StartupInputHash: "startup-input-test", Revision: manifest.DefinitionRevision, GoalID: "goal-1", GoalDefinition: "goal", DoDID: "dod-1", DoDDefinition: "dod", CapabilityContract: []string{"file/write"}},
		DefinitionSeed:  seed,
		Activation:      RuntimeActivationContext{ProviderSelection: ProviderInferenceSelection{Target: target}, ExecutionContract: RuntimeExecutionContract{OperationContractRevision: manifest.OperationContractRevision}},
		ProviderCeiling: &ProviderCeiling{Selection: ProviderInferenceSelection{Target: target}, ContextWindowTokens: 8192, ProviderMaxOutputTokens: 2048, EffectiveMaxOutputTokens: 1024, MaxInputTokens: 4096, MaxBytes: 65536, CapabilityRevision: "cap-1", ConfigurationRevision: "config-1"},
		PlanStep:        RuntimeSemanticPlanStepProofBatch, BatchID: "batch-1", BatchSequence: 0, BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
	}
	context.CoverageProgress, err = BuildRuntimeSemanticCoverageProgress(context, manifest, RuntimeFacts{
		WorkspaceID: context.WorkspaceID, RunID: context.RunID, DefinitionRevision: context.Definition.Revision,
		DefinitionSeed: seed, EvidenceRevision: "evidence-1", Coverage: InitialRuntimeCoverageFacts(seed.CoverageItems),
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	context.ExecutionHistory, err = BuildRuntimeSemanticExecutionHistory(context, manifest, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	budgetView, err := BuildRuntimeExecutionBudgetView(context.WorkspaceID, context.RunID, context.CoverageProgress.SourceStateRevision, RuntimeExecutionBudgetLedger{Policy: DefaultRuntimeExecutionBudgetPolicy()}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	context.ExecutionBudget, err = BuildRuntimeSemanticExecutionBudget(context, manifest, budgetView, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := context.Validate(manifest); err != nil {
		t.Fatal(err)
	}
	implicitStep := context
	implicitStep.PlanStep = ""
	if err := implicitStep.Validate(manifest); err == nil || !strings.Contains(err.Error(), "invalid plan step") {
		t.Fatalf("empty semantic plan step error = %v", err)
	}
	stale := manifest
	stale.DefinitionSeedHash = "stale"
	stale.Hash = StableRuntimeSemanticPlanManifestHash(stale)
	if err := context.Validate(stale); err == nil {
		t.Fatal("semantic request context accepted stale seed")
	}
}

func TestRuntimeSemanticProofBatchNarrowsInapplicableOwnersAndCatalogs(t *testing.T) {
	t.Run("validation_only", func(t *testing.T) {
		manifest := semanticContractTestManifest(t)
		gitCatalog := semanticTestOwnerCatalog("semantic-git-catalog", RuntimeModuleGit, []string{StepKindGitWrite})
		gitCatalog.TargetRefs = []string{"main.go"}
		gitCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(gitCatalog)
		shellCatalog := semanticTestOwnerCatalog("semantic-shell-catalog", RuntimeModuleShell, []string{StepKindShellCommand, RuntimeBlockKindManagedValidationSession})
		shellCatalog.TargetRefs = []string{"main.go"}
		shellCatalog.SelectorRefs = []string{"workspace-validation-target"}
		shellCatalog.ValidationRecipeRefs = []string{"recipe/allowed"}
		shellCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)

		manifest.OwnerCatalogs = append(manifest.OwnerCatalogs, gitCatalog, shellCatalog)
		manifest.AllowedOwnerModuleIDs = []string{RuntimeModuleFile, RuntimeModuleGit, RuntimeModuleShell}
		manifest.AllowedOperationKinds = []string{StepKindFileWrite, StepKindGitWrite, StepKindShellCommand, RuntimeBlockKindManagedValidationSession}
		manifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{
			RuntimeOperationTargetPolicyExactTarget,
			RuntimeOperationTargetPolicyExistingOwnerScope,
			RuntimeOperationTargetPolicyProspectiveOwnerTarget,
		}
		manifest.ProofObligations[0].RequiredEvidenceKinds = []string{EvidenceKindValidation}
		manifest = sealSemanticTestManifest(t, manifest)

		scope := RuntimeSemanticBatchApplicableProposalScope(manifest, []common.CoverageWorkItemID{"cwi-001"})
		if !reflect.DeepEqual(scope.AllowedOwnerModuleIDs, []string{RuntimeModuleShell}) ||
			!reflect.DeepEqual(scope.AllowedOperationKinds, []string{RuntimeBlockKindManagedValidationSession}) ||
			len(scope.OwnerCatalogs) != 1 || scope.OwnerCatalogs[0].OwnerModuleID != RuntimeModuleShell ||
			!reflect.DeepEqual(scope.OwnerCatalogs[0].OperationKinds, []string{RuntimeBlockKindManagedValidationSession}) {
			t.Fatalf("validation-only batch scope not narrowed: %+v", scope)
		}

		fullSchema, err := RuntimeSemanticPlanJSONSchema(manifest)
		if err != nil {
			t.Fatal(err)
		}
		proofSchema, err := RuntimeSemanticPlanJSONSchemaForRequest(manifest, RuntimeSemanticPlanStepProofBatch, "batch-1", 0, []common.CoverageWorkItemID{"cwi-001"})
		if err != nil {
			t.Fatal(err)
		}
		if len(proofSchema) >= len(fullSchema) {
			t.Fatalf("narrowed proof_batch schema did not shrink: narrowed=%d full=%d", len(proofSchema), len(fullSchema))
		}
		for _, excluded := range []string{`"blocks/file"`, `"blocks/git"`, `"shell/command"`} {
			if strings.Contains(proofSchema, excluded) {
				t.Fatalf("validation-only proof_batch schema retained inapplicable token %s", excluded)
			}
		}
		for _, kept := range []string{`"blocks/shell"`, `"validation/managed_session"`, `"prerequisiteClaims"`, `"definition_clarification_required"`} {
			if !strings.Contains(proofSchema, kept) {
				t.Fatalf("validation-only proof_batch schema lost %s", kept)
			}
		}

		schemaDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(proofSchema))
		if err != nil {
			t.Fatal(err)
		}
		compiler := jsonschema.NewCompiler()
		if err := compiler.AddResource("https://workorch.invalid/narrowed-proof.json", schemaDoc); err != nil {
			t.Fatal(err)
		}
		compiled, err := compiler.Compile("https://workorch.invalid/narrowed-proof.json")
		if err != nil {
			t.Fatal(err)
		}

		validPayload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/shell","operationKind":"validation/managed_session","target":{"policy":"existing_owner_scope","ownerSelectorRefs":["workspace-validation-target"]},"requiredEvidenceKinds":["validation"],"validationRecipeId":"recipe/allowed","declarationRef":"definition/dodItem/dod-001"}]}`
		valDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(validPayload))
		if err != nil || compiled.Validate(valDoc) != nil {
			t.Fatalf("valid validation proposal rejected by narrowed schema: err=%v val=%v", err, compiled.Validate(valDoc))
		}

		gapPayload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"resultKind":"definition_clarification_required","gapKind":"undeclared_prerequisite","offendingItemRefs":["cwi-001"],"diagnosticMessage":"missing selectable surface","prerequisiteClaims":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/mcp","factKind":"selectable_validation_surface","operationKind":"mcp/tool_call"}]}`
		gapDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(gapPayload))
		if err != nil || compiled.Validate(gapDoc) != nil {
			t.Fatalf("definition_clarification_required with prerequisiteClaims rejected by narrowed schema: err=%v val=%v", err, compiled.Validate(gapDoc))
		}

		disallowedFile := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + manifest.Hash + `","definitionSeedHash":"` + manifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"exact_target","exactTargetRefs":["main.go"]},"requiredEvidenceKinds":["validation"],"declarationRef":"definition/dodItem/dod-001"}]}`
		badDoc, _ := jsonschema.UnmarshalJSON(strings.NewReader(disallowedFile))
		if compiled.Validate(badDoc) == nil {
			t.Fatal("narrowed proof_batch schema admitted excluded blocks/file owner")
		}
	})

	t.Run("owner_fact_acquisition_and_fallback", func(t *testing.T) {
		manifest, _, _ := semanticMissingOwnerFactAcquisitionFixture(t)
		gitCatalog := semanticTestOwnerCatalog("git-extra", RuntimeModuleGit, []string{StepKindGitWrite})
		gitCatalog.TargetRefs = []string{"main.go"}
		gitCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(gitCatalog)
		manifest.OwnerCatalogs = append(manifest.OwnerCatalogs, gitCatalog)
		manifest.AllowedOwnerModuleIDs = normalizeStrings(append(manifest.AllowedOwnerModuleIDs, RuntimeModuleGit))
		manifest.AllowedOperationKinds = normalizeStrings(append(manifest.AllowedOperationKinds, StepKindGitWrite))
		manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)

		narrow := RuntimeSemanticBatchApplicableProposalScope(manifest, []common.CoverageWorkItemID{manifest.CoverageItems[0].ID})
		if !reflect.DeepEqual(narrow.AllowedOwnerModuleIDs, []string{RuntimeModuleFile}) ||
			!reflect.DeepEqual(narrow.AllowedOperationKinds, []string{StepKindFileWrite}) {
			t.Fatalf("owner_fact_acquisition scope not narrowed: %+v", narrow)
		}

		for _, ids := range [][]common.CoverageWorkItemID{nil, {"missing-cwi"}} {
			fallback := RuntimeSemanticBatchApplicableProposalScope(manifest, ids)
			if len(fallback.OwnerCatalogs) != len(manifest.OwnerCatalogs) ||
				!reflect.DeepEqual(fallback.AllowedOwnerModuleIDs, manifest.AllowedOwnerModuleIDs) {
				t.Fatalf("empty/unmatched fallback failed for ids=%v: %+v", ids, fallback)
			}
		}
	})
}

func TestRuntimeSemanticPlanPayloadEmptyProspectiveTargetRefsHandling(t *testing.T) {
	// Non-prospective policy (exact_target / existing_owner_scope) treats empty
	// prospectiveTargetRefs identically to null under strict Responses JSON Schema,
	// whereas prospective_owner_target with [] still fails closed.
	baseManifest := semanticContractTestManifest(t)

	exactManifest := baseManifest.Clone()
	exactManifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExactTarget}
	exactManifest = sealSemanticTestManifest(t, exactManifest)
	exactPayload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + exactManifest.Hash + `","definitionSeedHash":"` + exactManifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"exact_target","exactTargetRefs":["main.go"],"prospectiveTargetRefs":[]},"requiredEvidenceKinds":["state_change"],"declarationRef":"definition/dodItem/dod-001"}]}`
	doc, err := DecodeRuntimeSemanticPlanPayloadWithManifest(exactManifest, []byte(exactPayload))
	if err != nil {
		t.Fatalf("expected non-prospective empty prospectiveTargetRefs to decode cleanly, got err=%v", err)
	}
	if len(doc.Proposals) != 1 || len(doc.Proposals[0].Target.ProspectiveTargetRefs) != 0 {
		t.Fatalf("unexpected decoded proposal = %+v", doc.Proposals)
	}

	// Non-empty duplicate/invalid prospectiveTargetRefs must still fail closed even
	// on a non-prospective policy.
	badNonProspectivePayload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + exactManifest.Hash + `","definitionSeedHash":"` + exactManifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"exact_target","exactTargetRefs":["main.go"],"prospectiveTargetRefs":["a.go","a.go"]},"requiredEvidenceKinds":["state_change"],"declarationRef":"definition/dodItem/dod-001"}]}`
	var diag *RuntimeCandidatePayloadDiagnostic
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(exactManifest, []byte(badNonProspectivePayload)); !errors.As(err, &diag) || diag.Actual != "empty_duplicate_or_out_of_bound" {
		t.Fatalf("expected duplicate prospectiveTargetRefs rejection on exact_target, got diag=%+v err=%v", diag, err)
	}

	// existing_owner_scope with prospectiveTargetRefs: [] must also decode cleanly.
	existingManifest := baseManifest.Clone()
	existingManifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExistingOwnerScope}
	existingManifest = sealSemanticTestManifest(t, existingManifest)
	existingPayload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + existingManifest.Hash + `","definitionSeedHash":"` + existingManifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"existing_owner_scope","ownerScopeTargetRefs":["main.go"],"prospectiveTargetRefs":[]},"requiredEvidenceKinds":["state_change"],"declarationRef":"definition/dodItem/dod-001"}]}`
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(existingManifest, []byte(existingPayload)); err != nil {
		t.Fatalf("expected existing_owner_scope empty prospectiveTargetRefs to decode cleanly, got err=%v", err)
	}

	// prospective_owner_target with [] must still fail closed with
	// empty_duplicate_or_out_of_bound and fail compiled JSON Schema validation.
	prospectiveSchemaText, err := RuntimeSemanticPlanJSONSchemaForRequest(baseManifest, RuntimeSemanticPlanStepProofBatch, "batch-1", 0, []common.CoverageWorkItemID{"cwi-001"})
	if err != nil {
		t.Fatalf("RuntimeSemanticPlanJSONSchemaForRequest(prospective): %v", err)
	}
	prospectiveSchemaDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(prospectiveSchemaText))
	if err != nil {
		t.Fatal(err)
	}
	prospectiveCompiler := jsonschema.NewCompiler()
	if err := prospectiveCompiler.AddResource("https://workorch.invalid/prospective-empty.json", prospectiveSchemaDoc); err != nil {
		t.Fatal(err)
	}
	compiledProspectiveSchema, err := prospectiveCompiler.Compile("https://workorch.invalid/prospective-empty.json")
	if err != nil {
		t.Fatal(err)
	}
	prospectiveEmptyPayload := `{"documentKind":"semantic_plan","schemaVersion":"` + RuntimeSemanticPlanDocumentSchemaCurrent + `","manifestHash":"` + baseManifest.Hash + `","definitionSeedHash":"` + baseManifest.DefinitionSeedHash + `","planStep":"proof_batch","batchId":"batch-1","batchSequence":0,"batchCoverageWorkItemIds":["cwi-001"],"proposals":[{"coverageWorkItemId":"cwi-001","ownerModuleId":"blocks/file","operationKind":"file/write","target":{"policy":"prospective_owner_target","ownerSelectorRefs":["file/workspace-relative-create"],"prospectiveConstraintRefs":["workspace-relative-path"],"prospectiveTargetRefs":[]},"requiredEvidenceKinds":["state_change"],"declarationRef":"definition/dodItem/dod-001"}]}`
	diag = nil
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(baseManifest, []byte(prospectiveEmptyPayload)); !errors.As(err, &diag) || diag.Path != "$.proposals[0].target.prospectiveTargetRefs" || diag.Actual != "empty_duplicate_or_out_of_bound" {
		t.Fatalf("expected empty prospectiveTargetRefs rejection on prospective_owner_target, got diag=%+v err=%v", diag, err)
	}
	prospectiveBadDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(prospectiveEmptyPayload))
	if err != nil || compiledProspectiveSchema.Validate(prospectiveBadDoc) == nil {
		t.Fatalf("expected prospective_owner_target with empty prospectiveTargetRefs to fail JSON schema, err=%v", err)
	}
}
