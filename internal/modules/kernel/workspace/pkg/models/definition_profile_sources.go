package workspace

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/muidea/workorch/internal/pkg/runtimeprofiledecode"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const TemplateProofBindingsV1 = "workorch.template-source-proof/v1"

// AuthoringProfileContracts compiles from the immutable derivation, never model metadata.
func AuthoringProfileContracts(d DefinitionDerivationRequest) ([]runtimecontract.RuntimeProfileContract, error) {
	if d.Proposal == nil {
		return nil, fmt.Errorf("profile source requires completed derivation")
	}
	hints := d.Template.ContextHints.Map()
	if err := runtimeprofiledecode.ValidateSourceShape(hints); err != nil {
		return nil, err
	}
	items, err := d.Proposal.CandidateItems(d.Input, &d.Template)
	if err != nil {
		return nil, err
	}
	profiles, err := compileTemplateProofProfiles(&d.Template, nil, runtimeprofiledecode.Map(hints["profileContracts"]), items, false, true)
	if err != nil {
		return nil, err
	}
	return runtimeprofiledecode.DecodeSource(profiles), nil
}
func CompileTemplateProofProfiles(t *WorkspaceTemplate, workspaceHints, profiles map[string]any, items []DefinitionCandidateItem) (map[string]any, error) {
	return compileTemplateProofProfiles(t, workspaceHints, profiles, items, false, false)
}

// Original business items remain fixed when system proof methods change.
// Only exact original text can receive a current method; new template criteria
// are not appended to an already confirmed business inventory.
func CompileCurrentTemplateProofProfiles(t *WorkspaceTemplate, workspaceHints, profiles map[string]any, items []DefinitionCandidateItem) (map[string]any, error) {
	return compileTemplateProofProfiles(t, workspaceHints, profiles, items, true, false)
}

// CompileSourceTemplateProofProfiles reproduces a frozen owner declaration,
// preserving source metadata without enabling it in current configuration.
func CompileSourceTemplateProofProfiles(t *WorkspaceTemplate, workspaceHints, profiles map[string]any, items []DefinitionCandidateItem, sealed bool) (map[string]any, error) {
	return compileTemplateProofProfiles(t, workspaceHints, profiles, items, sealed, true)
}
func compileTemplateProofProfiles(t *WorkspaceTemplate, workspaceHints, profiles map[string]any, items []DefinitionCandidateItem, sealed, source bool) (map[string]any, error) {
	raw, present := t.ContextHints.Map()["templateProofBindings"]
	if other, exists := workspaceHints["templateProofBindings"]; exists && (!present || !reflect.DeepEqual(other, raw)) {
		return nil, fmt.Errorf("Workspace cannot replace template proof source contract")
	}
	if !present {
		return profiles, nil
	}
	binding, ok := raw.(map[string]any)
	if !ok || len(binding) != 2 || binding["protocolRef"] != TemplateProofBindingsV1 {
		return nil, fmt.Errorf("unsupported template proof binding contract")
	}
	entries, ok := binding["bindings"].([]any)
	if !ok || len(entries) == 0 || len(entries) > 32 {
		return nil, fmt.Errorf("invalid template proof binding inventory")
	}
	sources, ok := SpecificationDoDSources(items)
	if !ok {
		return nil, fmt.Errorf("template proof source inventory is incomplete")
	}
	// Clone the entire raw Profile tree: no mutation of configuration or snapshots.
	bytes, err := json.Marshal(profiles)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err = json.Unmarshal(bytes, &result); err != nil {
		return nil, err
	}
	declaredRecipes := map[string]bool{}
	for _, policy := range t.EvidencePolicies {
		if id, ok := policy.String("id"); ok {
			id = strings.TrimSpace(id)
			if id != "" {
				declaredRecipes[id] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		b, ok := entry.(map[string]any)
		if !ok || len(b) < 4 || len(b) > 6 {
			return nil, fmt.Errorf("invalid exact template proof binding")
		}
		for key := range b {
			switch key {
			case "candidateItemRef", "text", "profileId", "lineageAssertions", "validationRecipeId", "evidenceRole":
			default:
				return nil, fmt.Errorf("unknown template proof binding field %s", key)
			}
		}
		for _, key := range []string{"candidateItemRef", "text", "profileId"} {
			if _, ok = b[key]; !ok {
				return nil, fmt.Errorf("missing template proof binding field %s", key)
			}
		}
		ref, ok := b["candidateItemRef"].(string)
		if !ok || !strings.HasPrefix(ref, "derived-dod:template:") || seen[ref] {
			return nil, fmt.Errorf("ambiguous template proof source")
		}
		seen[ref] = true
		text, ok := b["text"].(string)
		if !ok || text == "" {
			return nil, fmt.Errorf("missing original template proof text")
		}
		found := false
		for i, original := range t.DoDItems {
			if ref == fmt.Sprintf("derived-dod:template:%06d", i+1) && text == original {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("template proof source text or order drift")
		}
		id := ""
		count := 0
		for _, item := range items {
			matches := item.CandidateItemRef == ref
			if sealed {
				matches = strings.HasPrefix(item.CandidateItemRef, "derived-dod:template:") && item.Text == text
			}
			if matches {
				if item.Text != text {
					return nil, fmt.Errorf("template proof sealed source drift")
				}
				id = sources[item.CandidateItemRef]
				count++
			}
		}
		if sealed && count == 0 {
			continue
		}
		if count != 1 || id == "" {
			return nil, fmt.Errorf("missing exact template proof source")
		}
		pid, ok := b["profileId"].(string)
		if !ok || pid == "" {
			return nil, fmt.Errorf("missing template proof Profile")
		}
		profile, ok := result[pid].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("missing template proof Profile")
		}
		requirements, ok := profile["evidenceRequirements"].([]any)
		if !ok {
			return nil, fmt.Errorf("missing ordinary validation declaration")
		}
		var ordinary map[string]any
		for _, v := range requirements {
			r, ok := v.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("invalid Profile requirement")
			}
			if r["scope"] == "dodItem" && r["id"] == id {
				return nil, fmt.Errorf("exact template proof declaration conflicts")
			}
			if r["scope"] == "dodItem" && r["id"] == "*" {
				if ordinary != nil {
					return nil, fmt.Errorf("ambiguous ordinary validation declaration")
				}
				ordinary = r
			}
		}
		if ordinary == nil || len(runtimeprofiledecode.Strings(ordinary["requiredEvidenceKinds"])) != 1 || runtimeprofiledecode.Strings(ordinary["requiredEvidenceKinds"])[0] != "validation" {
			return nil, fmt.Errorf("template proof requires independent ordinary validation")
		}
		var ruleRaw []any
		if rawRules, hasRules := b["lineageAssertions"]; hasRules {
			typedRules, ok := rawRules.([]any)
			if !ok || len(typedRules) == 0 {
				return nil, fmt.Errorf("template proof lacks consumers")
			}
			ruleRaw = typedRules
		}
		recipeID := ""
		if rawRecipe, hasRecipe := b["validationRecipeId"]; hasRecipe {
			value, ok := rawRecipe.(string)
			if !ok {
				return nil, fmt.Errorf("template proof validationRecipeId must be a string")
			}
			recipeID = strings.TrimSpace(value)
			if recipeID == "" || len(recipeID) > 512 || strings.IndexFunc(recipeID, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
				return nil, fmt.Errorf("template proof validationRecipeId is invalid")
			}
			if !declaredRecipes[recipeID] {
				return nil, fmt.Errorf("template proof references undeclared validationRecipeId %q", recipeID)
			}
		}
		evidenceRole := ""
		if rawRole, hasRole := b["evidenceRole"]; hasRole {
			value, ok := rawRole.(string)
			if !ok {
				return nil, fmt.Errorf("template proof evidenceRole must be a string")
			}
			evidenceRole = strings.TrimSpace(value)
			if evidenceRole == "" || len(evidenceRole) > 512 || strings.IndexFunc(evidenceRole, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
				return nil, fmt.Errorf("template proof evidenceRole is invalid")
			}
		}
		if len(ruleRaw) == 0 && recipeID == "" && evidenceRole == "" {
			return nil, fmt.Errorf("template proof lacks consumers")
		}
		duplicate := map[string]any{"id": id, "scope": "dodItem", "requiredEvidenceKinds": []any{"validation"}, "acceptedStepKinds": ordinary["acceptedStepKinds"]}
		if evidenceRole != "" {
			duplicate["evidenceRole"] = evidenceRole
		}
		if len(ruleRaw) > 0 {
			duplicate["lineageAssertions"] = ruleRaw
		}
		if recipeID != "" {
			duplicate["validationRecipeId"] = recipeID
		}

		profile["evidenceRequirements"] = append(requirements, duplicate)
	}
	validate := runtimeprofiledecode.ValidateInputShape
	decode := runtimeprofiledecode.Decode
	if source {
		validate = runtimeprofiledecode.ValidateSourceShape
		decode = runtimeprofiledecode.DecodeSource
	}
	if err := validate(map[string]any{"profileContracts": result}); err != nil {
		return nil, err
	}
	for _, p := range decode(result) {
		for _, r := range p.EvidenceRequirements {
			if err := runtimecontract.ValidateRuntimeLineageAssertionRules(r.LineageAssertions); err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}
