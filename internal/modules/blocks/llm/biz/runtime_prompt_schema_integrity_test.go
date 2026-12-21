package llm

import (
	"encoding/json"
	"strings"
	"testing"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestSemanticAndCandidateC3OmitInlineSchemaWhileWireCarriesStrictSchema(t *testing.T) {
	semReq := runtimeSemanticProviderTestRequest(t)
	semProv, err := runtimeProviderRequest(semReq)
	if err != nil {
		t.Fatal(err)
	}
	semAuthSection := findPromptSection(t, semProv.PromptContext, "C3.semantic-authority")
	if strings.Contains(semAuthSection.Content, `"schema"`) {
		t.Fatalf("C3.semantic-authority unexpectedly carried inline schema: %s", semAuthSection.Content)
	}
	if semProv.Schema == "" || !json.Valid([]byte(semProv.Schema)) {
		t.Fatalf("ProviderRequest.Schema missing or invalid: %q", semProv.Schema)
	}
	c0 := findPromptSection(t, semProv.PromptContext, runtimeContractSectionID)
	if !strings.Contains(c0.Content, `Document schemaVersion const is "workorch.runtime_semantic_plan_document"`) {
		t.Fatalf("C0.runtime-contract missing Document schemaVersion const rule")
	}

	candReq := buildAssessmentRequestForCacheTest(t, "ws-schema", "run-schema", "focus-schema", "cwi-schema", "ev-schema", []string{rc.EvidenceKindStateChange}, "workorch://op/schema", makeTestChangeReviewContext("ws-schema", "run-schema"))
	candProv, err := runtimeProviderRequest(candReq)
	if err != nil {
		t.Fatal(err)
	}
	candAuthSection := findPromptSection(t, candProv.PromptContext, "C3.runtime-authority")
	if strings.Contains(candAuthSection.Content, `"schema":`) {
		t.Fatalf("C3.runtime-authority unexpectedly carried inline outputContract.schema: %s", candAuthSection.Content)
	}
	if candProv.Schema == "" || !json.Valid([]byte(candProv.Schema)) {
		t.Fatalf("candidate ProviderRequest.Schema missing or invalid: %q", candProv.Schema)
	}
}

func TestSemanticAcquisitionInstructionsFollowExactSelectedObligations(t *testing.T) {
	manifest := rc.RuntimeSemanticPlanManifest{ProofObligations: []rc.RuntimeSemanticProofObligation{
		{CoverageWorkItemID: "ordinary"},
		{CoverageWorkItemID: "acquire", OwnerFactAcquisition: &rc.RuntimeSemanticOwnerFactAcquisition{}},
	}}
	for _, tc := range []struct {
		step rc.RuntimeSemanticPlanStep
		ids  []common.CoverageWorkItemID
		want bool
	}{
		{rc.RuntimeSemanticPlanStepCoverageOrder, nil, false},
		{rc.RuntimeSemanticPlanStepProofBatch, []common.CoverageWorkItemID{"ordinary"}, false},
		{rc.RuntimeSemanticPlanStepProofBatch, []common.CoverageWorkItemID{"acquire"}, true},
		{rc.RuntimeSemanticPlanStepProofBatch, []common.CoverageWorkItemID{"ordinary", "acquire"}, true},
		{rc.RuntimeSemanticPlanStepProofBatch, []common.CoverageWorkItemID{"foreign"}, false},
	} {
		c := rc.RuntimeSemanticPlanRequestContext{PlanStep: tc.step, BatchCoverageWorkItemIDs: tc.ids}
		got := runtimeSemanticAcquisitionInstruction(c, manifest)
		if (got == semanticAcquisitionInstruction) != tc.want || (!tc.want && got != "") {
			t.Fatalf("wrong selected instruction for %v: %q", tc, got)
		}
	}
}

// Test callers may mutate typed sources independently of the renderer. Compile
// their expected schema here; production consumes its already-prepared schema
// and does not repeat full manifest/catalog admission after rendering.
func validateRuntimeSemanticContextIntegrity(context rc.RuntimeSemanticPlanRequestContext, manifest rc.RuntimeSemanticPlanManifest, attempt int, previous *rc.RuntimeSemanticCorrectionObservation, directive *rc.RuntimeSemanticCorrectionDirective, budget *models.ProviderContextBudget, prompt *models.PromptContext) error {
	schema, err := rc.RuntimeSemanticPlanJSONSchemaForRequest(manifest, context.PlanStep, context.BatchID, context.BatchSequence, context.BatchCoverageWorkItemIDs)
	if err != nil {
		return err
	}
	return validateRuntimeSemanticRenderedIntegrity(schema, context, manifest, attempt, previous, directive, budget, prompt)
}
