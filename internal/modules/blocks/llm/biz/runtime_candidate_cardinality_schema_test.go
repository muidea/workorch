package llm

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestCardinalitySchemaRejectsDuplicateNamesWithDistinctValues(t *testing.T) {
	manifest := runtimeCandidateManifestForSchema(t, rc.RuntimeDecision{State: rc.ConvergenceStateNeedStateChange, RequiredOutput: rc.RequiredOutputContract{
		AcceptedKinds: []string{rc.StepKindFileEdit}, TargetRefs: []string{"one.txt", "two.txt"}, RequiredOperationSequence: []rc.RuntimeRequiredOperationVariant{
			{RequirementID: "one", Kind: rc.StepKindFileEdit, TargetRef: "one.txt"}, {RequirementID: "two", Kind: rc.StepKindFileEdit, TargetRef: "two.txt"},
		},
	}}, nil)
	wire := runtimeCandidateWireForTest(t, manifest)
	schemaText := runtimeCandidateCardinalitySchema(manifest, wire)
	var schemaDoc any
	if err := json.Unmarshal([]byte(schemaText), &schemaDoc); err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	if err := compiler.AddResource("urn:cardinality-test", schemaDoc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("urn:cardinality-test")
	if err != nil {
		t.Fatal(err)
	}
	valid := `{"operations":[{"requiredOperationRef":"one","parameters":[{"name":"oldText","string":"a"},{"name":"newText","string":""}]},{"requiredOperationRef":"two","parameters":[{"name":"oldText","string":"b"},{"name":"newText","string":"c"},{"name":"occurrence","integer":1}]}]}`
	for name, body := range map[string]string{
		"distinct values":    strings.Replace(valid, `"string":"a"}`, `"string":"a"},{"name":"oldText","string":"different"}`, 1),
		"equal values":       strings.Replace(valid, `"string":"a"}`, `"string":"a"},{"name":"oldText","string":"a"}`, 1),
		"optional duplicate": strings.Replace(valid, `"integer":1}`, `"integer":1},{"name":"occurrence","integer":2}`, 1),
		"missing required":   strings.Replace(valid, `{"name":"oldText","string":"a"},`, "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			var value any
			json.Unmarshal([]byte(body), &value)
			if schema.Validate(value) == nil {
				t.Fatal("schema accepted invalid name cardinality")
			}
			if _, err := rc.DecodeRuntimeCandidatePayloadWithManifest(manifest, []byte(body)); err == nil {
				t.Fatal("decoder accepted invalid name cardinality")
			}
		})
	}
	var good any
	json.Unmarshal([]byte(valid), &good)
	if err := schema.Validate(good); err != nil {
		t.Fatal(err)
	}
	if _, err := rc.DecodeRuntimeCandidatePayloadWithManifest(manifest, []byte(valid)); err != nil {
		t.Fatal(err)
	}
	// The legacy schema remains available for exact recovery identity.
	var legacy any
	json.Unmarshal([]byte(runtimeCandidateSchemaForManifest(manifest)), &legacy)
	if err := compiler.AddResource("urn:cardinality-legacy", legacy); err != nil {
		t.Fatal(err)
	}
	old, err := compiler.Compile("urn:cardinality-legacy")
	if err != nil {
		t.Fatal(err)
	}
	duplicate := strings.Replace(valid, `"string":"a"}`, `"string":"a"},{"name":"oldText","string":"different"}`, 1)
	var value any
	json.Unmarshal([]byte(duplicate), &value)
	if err := old.Validate(value); err != nil {
		t.Fatalf("legacy rendering unexpectedly changed: %v", err)
	}
}

func TestCardinalitySchemaKeepsDynamicParameterCapacity(t *testing.T) {
	manifest := runtimeCandidateManifestForSchema(t, rc.RuntimeDecision{State: rc.ConvergenceStateNeedValidation, RequiredOutput: rc.RequiredOutputContract{AcceptedKinds: []string{rc.StepKindMCPPromptGet}}}, nil)
	wire := runtimeCandidateWireForTest(t, manifest)
	var schemaDoc any
	if err := json.Unmarshal([]byte(runtimeCandidateCardinalitySchema(manifest, wire)), &schemaDoc); err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	if err := compiler.AddResource("urn:dynamic", schemaDoc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("urn:dynamic")
	if err != nil {
		t.Fatal(err)
	}
	parameters := []map[string]any{{"name": "serverId", "string": "server"}, {"name": "prompt", "string": "inspect"}}
	for i := 0; i < 20; i++ {
		parameters = append(parameters, map[string]any{"name": fmt.Sprintf("arguments.value%d", i), "string": "value"})
	}
	document := map[string]any{"operations": []any{map[string]any{"kind": rc.StepKindMCPPromptGet, "parameters": parameters}}}
	body, _ := json.Marshal(document)
	var value any
	json.Unmarshal(body, &value)
	if err := schema.Validate(value); err != nil {
		t.Fatal("v3 reduced authorized dynamic capacity", err)
	}
	if _, err := rc.DecodeRuntimeCandidatePayloadWithManifest(manifest, body); err != nil {
		t.Fatal(err)
	}
	parameters = append(parameters, parameters[2])
	document["operations"].([]any)[0].(map[string]any)["parameters"] = parameters
	body, _ = json.Marshal(document)
	if _, err := rc.DecodeRuntimeCandidatePayloadWithManifest(manifest, body); err == nil {
		t.Fatal("dynamic name duplication passed strict decoder")
	}
	if !strings.Contains(runtimeCandidateContractCatalogCurrent(), "same name in different operations") || !strings.Contains(runtimeCandidateContractCatalogCurrent(), "contiguous oldText") {
		t.Fatal("wire and File encoding instructions missing")
	}
}

func TestValidationManagedSessionTargetRefsSchemaMinimum(t *testing.T) {
	requiredSchema := runtimeOperationTargetRefsSchema(rc.RuntimeCandidateOperationManifest{
		Kind:              rc.RuntimeBlockKindManagedValidationSession,
		TargetCardinality: "",
		RequireTargetRefs: true,
		Target: rc.RuntimeOperationTargetAuthorization{
			Policy:          rc.RuntimeOperationTargetPolicyExactTarget,
			ExactTargetRefs: []string{"tests/input_test.go"},
		},
	})
	if minItems, ok := requiredSchema["minItems"].(int); !ok || minItems != 1 {
		t.Fatalf("managed_session with empty cardinality and RequireTargetRefs=true minItems = %v (%T), want 1", requiredSchema["minItems"], requiredSchema["minItems"])
	}

	optionalSchema := runtimeOperationTargetRefsSchema(rc.RuntimeCandidateOperationManifest{
		Kind:              rc.RuntimeBlockKindManagedValidationSession,
		TargetCardinality: "",
		RequireTargetRefs: false,
		Target: rc.RuntimeOperationTargetAuthorization{
			Policy:            rc.RuntimeOperationTargetPolicyExistingOwnerScope,
			OwnerSelectorRefs: []string{"shell/validation"},
		},
	})
	if _, hasMin := optionalSchema["minItems"]; hasMin {
		t.Fatalf("managed_session with RequireTargetRefs=false unexpectedly emitted minItems: %+v", optionalSchema)
	}
}

func TestGitWriteVariantTargetRefsSchemaMinimum(t *testing.T) {
	gitInv := rc.RuntimeOperationAdmissibility{
		PrerequisiteID:   "admissibility-git",
		OwnerModuleID:    rc.RuntimeModuleGit,
		OperationKinds:   []string{rc.StepKindGitWrite},
		SelectorRefs:     []string{"workspace-repository"},
		ConstraintRefs:   []string{"repository-state-snapshot"},
		ObservedRevision: "git-empty-v1",
	}
	gitInv.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(gitInv)

	binding := rc.CoverageEvidenceBinding{
		ID:                       "binding-git",
		FocusID:                  "focus-git",
		CoverageWorkItemID:       "cwi-git",
		DefinitionRevision:       "def-git",
		DeclarationRef:           "definition/deliverable/version_control_snapshot",
		TargetSelectorRef:        "workspace-repository",
		TargetSelectorOwnerRef:   rc.RuntimeModuleGit,
		TargetSelectorSubjectRef: "workspace_deliverable",
		Proofs: []rc.CoverageEvidenceProof{{
			EvidenceKind:             rc.EvidenceKindStateChange,
			RequiredEffectScopes:     []rc.RuntimeEffectScope{rc.RuntimeEffectWorkspaceDurable},
			AllowedOperationKinds:    []string{rc.StepKindGitWrite},
			AllowedOperationVariants: []rc.RuntimeOperationVariantRef{{Kind: rc.StepKindGitWrite, VariantID: "commit"}},
		}},
	}
	binding.Hash = rc.StableCoverageEvidenceBindingHash(binding)
	decision := rc.RuntimeDecision{
		State: rc.ConvergenceStateNeedStateChange,
		AuthoritySnapshot: rc.AuthoritySnapshot{
			DefinitionRevision: "def-git",
		},
		RequiredOutput: rc.RequiredOutputContract{
			AcceptedKinds:        []string{rc.StepKindGitWrite},
			AcceptedEffectScopes: []rc.RuntimeEffectScope{rc.RuntimeEffectWorkspaceDurable},
			RequiredEffectScopes: []rc.RuntimeEffectScope{rc.RuntimeEffectWorkspaceDurable},
			CoverageWorkItemIDs:  []common.CoverageWorkItemID{"cwi-git"},
			RequiredOperationSequence: []rc.RuntimeRequiredOperationVariant{
				{RequirementID: "repo-init", Kind: rc.StepKindGitWrite, VariantID: "init"},
				{RequirementID: "stage-changes", Kind: rc.StepKindGitWrite, VariantID: "add", DependsOnRequirementIDs: []string{"repo-init"}},
				{RequirementID: "create-commit", Kind: rc.StepKindGitWrite, VariantID: "commit", DependsOnRequirementIDs: []string{"stage-changes"}},
			},
		},
		Focus: rc.CoverageFocus{
			ID:                       "focus-git",
			SliceID:                  "slice-git",
			CoverageWorkItemIDs:      []common.CoverageWorkItemID{"cwi-git"},
			RequiredEvidenceKinds:    []string{rc.EvidenceKindStateChange},
			TargetSelectorRef:        "workspace-repository",
			TargetSelectorOwnerRef:   rc.RuntimeModuleGit,
			TargetSelectorSubjectRef: "workspace_deliverable",
			CoverageEvidenceBindings: []rc.CoverageEvidenceBinding{binding},
		},
	}
	decision = runtimeCandidateDecisionForSchemaTest(t, decision)
	manifest, err := rc.BuildRuntimeCandidateContractManifest(decision, rc.RuntimeCandidateManifestOwnerFacts{
		OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{gitInv},
	})
	if err != nil {
		t.Fatalf("BuildRuntimeCandidateContractManifest: %v", err)
	}

	schemaText := runtimeCandidateSchemaForManifest(manifest)
	var doc map[string]any
	if err := json.Unmarshal([]byte(schemaText), &doc); err != nil {
		t.Fatal(err)
	}
	ops := doc["properties"].(map[string]any)["operations"].(map[string]any)
	branches := ops["items"].(map[string]any)["oneOf"].([]any)
	if len(branches) != 3 {
		t.Fatalf("branches = %d, want 3", len(branches))
	}
	for _, rawBranch := range branches {
		branch := rawBranch.(map[string]any)
		props := branch["properties"].(map[string]any)
		slot := props["requiredOperationRef"].(map[string]any)["const"].(string)
		reqList, _ := branch["required"].([]any)
		var required []string
		for _, item := range reqList {
			required = append(required, fmt.Sprint(item))
		}
		hasTargetReq := strings.Contains(strings.Join(required, ","), "targetRefs")
		targetProp, _ := props["targetRefs"].(map[string]any)
		switch slot {
		case "stage-changes":
			if !hasTargetReq || targetProp == nil {
				t.Fatalf("stage-changes missing required targetRefs property: %+v", branch)
			}
			if minVal, ok := targetProp["minItems"].(float64); !ok || minVal != 1 {
				t.Fatalf("stage-changes targetRefs minItems = %v, want 1", targetProp["minItems"])
			}
		case "repo-init", "create-commit":
			if hasTargetReq {
				t.Fatalf("%s unexpectedly required targetRefs: %+v", slot, required)
			}
			if targetProp != nil {
				if _, hasMin := targetProp["minItems"]; hasMin {
					t.Fatalf("%s unexpectedly emitted minItems on optional targetRefs: %+v", slot, targetProp)
				}
			}
		}
	}

	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	if err := compiler.AddResource("urn:git-write-variants", doc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("urn:git-write-variants")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"operations":[{"requiredOperationRef":"repo-init"},{"requiredOperationRef":"stage-changes","parameters":[{"name":"pathspecs","stringList":["main.go"]}]},{"requiredOperationRef":"create-commit","parameters":[{"name":"message","string":"init"}]}]}`,
		`{"operations":[{"requiredOperationRef":"repo-init"},{"requiredOperationRef":"stage-changes","targetRefs":[],"parameters":[{"name":"pathspecs","stringList":["main.go"]}]},{"requiredOperationRef":"create-commit","parameters":[{"name":"message","string":"init"}]}]}`,
	} {
		var instance any
		_ = json.Unmarshal([]byte(bad), &instance)
		if err := schema.Validate(instance); err == nil {
			t.Fatalf("schema accepted invalid git/write add without non-empty targetRefs: %s", bad)
		}
	}
	valid := `{"operations":[{"requiredOperationRef":"repo-init"},{"requiredOperationRef":"stage-changes","targetRefs":["main.go"],"parameters":[{"name":"pathspecs","stringList":["main.go"]}]},{"requiredOperationRef":"create-commit","parameters":[{"name":"message","string":"init"}]}]}`
	var validDoc any
	_ = json.Unmarshal([]byte(valid), &validDoc)
	if err := schema.Validate(validDoc); err != nil {
		t.Fatalf("schema rejected valid git/write sequence: %v", err)
	}
}
