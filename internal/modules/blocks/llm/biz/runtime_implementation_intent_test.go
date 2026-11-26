package llm

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestOperationsIntentProjectionIntegrityAndWorkspaceIsolation(t *testing.T) {
	for n := range 4 {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			id := fmt.Sprint("workspace-", n)
			binding := &runtimecontract.RuntimeImplementationWorkIntentBinding{Source: runtimecontract.RuntimeImplementationWorkPurposeChoice{SemanticManifestHash: id + "/manifest", LogicalRequestID: id + "/request", DocumentHash: id + "/document", ScopeRequestID: id + "/scope", CoverageWorkItemID: "original", Purpose: runtimecontract.RuntimeImplementationWorkPurposeEffect}, Intent: &runtimecontract.RuntimeImplementationIntent{DeclarationRef: "original", ContentHash: id + "/content", RemainingWork: "implement task " + id, Reason: "original unmet behavior", SelectedRequirementRefs: []string{"original"}}}
			manifest := runtimecontract.RuntimeCandidateContractManifest{ImplementationWorkingBinding: &runtimecontract.RuntimeImplementationWorkingBinding{IntentBinding: binding}}
			context := runtimecontract.RuntimeCandidateContext{WorkspaceID: common.WorkspaceID(id), RunID: "run-1"}
			projection := runtimeCandidateAuthorityContextProjection(context, manifest)
			if !reflect.DeepEqual(projection.ImplementationIntent, binding) {
				t.Fatal("operations lost original complete intent")
			}
			render := func(p runtimeCandidateAuthorityProjection) *llmmodels.PromptContext {
				raw, err := json.Marshal(struct {
					Context runtimeCandidateAuthorityProjection `json:"context"`
				}{p})
				if err != nil {
					t.Fatal(err)
				}
				return &llmmodels.PromptContext{Sections: []llmmodels.PromptSection{{ID: "C3.runtime-authority", Content: string(raw)}}}
			}
			prompt := render(projection)
			if err := validateRuntimeCandidateWorkIntentIntegrity(manifest, prompt); err != nil {
				t.Fatal(err)
			}
			for _, kind := range []string{"missing", "changed", "source", "foreign", "duplicate"} {
				changed := runtimeCandidateAuthorityContextProjection(context, manifest)
				switch kind {
				case "missing":
					changed.ImplementationIntent = nil
				case "changed":
					changed.ImplementationIntent.Intent.RemainingWork = "another task"
				case "source":
					changed.ImplementationIntent.Source.DocumentHash = "self-rehashed"
				case "foreign":
					changed.ImplementationIntent.Intent.ContentHash = "another-workspace/content"
				}
				bad := render(changed)
				if kind == "duplicate" {
					bad.Sections = append(bad.Sections, bad.Sections[0])
				}
				if err := validateRuntimeCandidateWorkIntentIntegrity(manifest, bad); err == nil {
					t.Fatal("post-render intent tampering reached provider", kind)
				}
			}
			if binding.Intent.RemainingWork != "implement task "+id {
				t.Fatal("projection mutated sealed source")
			}
			if err := validateRuntimeCandidateWorkIntentIntegrity(runtimecontract.RuntimeCandidateContractManifest{}, prompt); err == nil {
				t.Fatal("ordinary operation borrowed implementation intent")
			}
		})
	}
}

func TestOperationsIntentIntegrityWithEmptyOptionalSlices(t *testing.T) {
	purposeReq := runtimeSemanticWorkProviderRequestForTest(t, true)
	semanticManifest := purposeReq.SemanticManifest
	work := semanticManifest.ProofObligations[0].ImplementationWork
	refs := runtimecontract.RuntimeImplementationRequirementRefs(semanticManifest, *work, semanticManifest.ProofObligations[0].DeclarationRef)
	reviews := make([]map[string]any, 0, len(refs))
	for _, ref := range refs {
		reviews = append(reviews, map[string]any{"requirementRef": ref, "workRequired": true})
	}
	rawDoc, err := json.Marshal(map[string]any{
		"batchCoverageWorkItemIds": nil,
		"batchId":                  nil,
		"batchSequence":            nil,
		"coverageOrder":            []common.CoverageWorkItemID{semanticManifest.CoverageItems[0].ID},
		"definitionSeedHash":       semanticManifest.DefinitionSeedHash,
		"diagnosticMessage":        nil,
		"documentKind":             runtimecontract.RuntimeProviderDocumentSemanticPlan,
		"gapKind":                  nil,
		"implementationIntent": map[string]any{
			"dependencyTargetRefs":    []string{},
			"previousRoundReview":     nil,
			"reason":                  "original unmet behavior",
			"remainingWork":           "implement bounded requirement",
			"requirementReviews":      reviews,
			"selectedRequirementRefs": refs,
			"uncertainty":             nil,
		},
		"implementationPurpose": string(runtimecontract.RuntimeImplementationWorkPurposeEffect),
		"manifestHash":          semanticManifest.Hash,
		"offendingItemRefs":     nil,
		"planStep":              string(runtimecontract.RuntimeSemanticPlanStepCoverageOrder),
		"prerequisiteClaims":    nil,
		"proposals":             []any{},
		"resultKind":            nil,
		"schemaVersion":         runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(semanticManifest, rawDoc)
	if err != nil {
		t.Fatalf("decode strict-schema effect purpose: %v", err)
	}
	if decoded.ImplementationIntent.DependencyTargetRefs != nil {
		t.Fatalf("DecodeRuntimeSemanticPlanPayloadWithManifest preserved non-nil empty DependencyTargetRefs: %#v", decoded.ImplementationIntent.DependencyTargetRefs)
	}
	binding := &runtimecontract.RuntimeImplementationWorkIntentBinding{
		Source: runtimecontract.RuntimeImplementationWorkPurposeChoice{
			SemanticManifestHash: semanticManifest.Hash,
			LogicalRequestID:     "ws-empty/request",
			DocumentHash:         runtimecontract.StableRuntimeSemanticPlanDocumentHash(decoded),
			ScopeRequestID:       work.Scope.Request.RequestID,
			CoverageWorkItemID:   work.Scope.Request.CoverageWorkItemID,
			Purpose:              runtimecontract.RuntimeImplementationWorkPurposeEffect,
		},
		Intent: decoded.ImplementationIntent,
	}
	manifest := runtimecontract.RuntimeCandidateContractManifest{
		ImplementationWorkingBinding: &runtimecontract.RuntimeImplementationWorkingBinding{IntentBinding: binding},
	}
	context := runtimecontract.RuntimeCandidateContext{WorkspaceID: purposeReq.SemanticContext.WorkspaceID, RunID: purposeReq.SemanticContext.RunID}
	projection := runtimeCandidateAuthorityContextProjection(context, manifest)
	raw, err := json.Marshal(struct {
		Context runtimeCandidateAuthorityProjection `json:"context"`
	}{projection})
	if err != nil {
		t.Fatal(err)
	}
	prompt := &llmmodels.PromptContext{Sections: []llmmodels.PromptSection{{ID: "C3.runtime-authority", Content: string(raw)}}}
	if err := validateRuntimeCandidateWorkIntentIntegrity(manifest, prompt); err != nil {
		t.Fatalf("validateRuntimeCandidateWorkIntentIntegrity rejected decoded empty optional slice intent: %v", err)
	}
}
