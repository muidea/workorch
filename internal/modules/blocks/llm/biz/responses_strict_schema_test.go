package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestResponsesStrictSchema2BStageSchemasAndWireHashStability(t *testing.T) {
	stages := map[string]map[string]any{
		"semantic_plan": runtimeSemanticPlanStrictResponsesSchema(),
		"operations":    runtimeCandidateOperationsStrictResponsesSchema(),
		"assessment":    runtimeCandidateAssessmentStrictResponsesSchema(),
		"governance":    runtimeCandidateGovernanceStrictResponsesSchema(),
	}
	for name, schema := range stages {
		t.Run(name, func(t *testing.T) {
			if err := validateStrictResponsesJSONSchema(schema); err != nil {
				t.Fatalf("stage %s schema failed strict validation: %v", name, err)
			}
		})
	}

	// Semantic plan stage WireSchemaHash stays invariant across coverage_order and proof_batch.
	batchReq := runtimeSemanticProviderTestRequest(t)
	orderReq := runtimeSemanticProviderTestRequest(t)
	orderReq.SemanticContext.PlanStep = runtimecontract.RuntimeSemanticPlanStepCoverageOrder
	orderReq.SemanticContext.BatchID = ""
	orderReq.SemanticContext.BatchCoverageWorkItemIDs = nil
	refreshSemanticProgressForTest(t, &orderReq)

	batchProviderReq, err := runtimeProviderRequest(batchReq)
	if err != nil {
		t.Fatal(err)
	}
	orderProviderReq, err := runtimeProviderRequest(orderReq)
	if err != nil {
		t.Fatal(err)
	}
	caps := llmmodels.ProviderCapabilities{Responses: true, JSONSchemaResponse: true}
	hash1 := responsesWireSchemaHashForRequest(t, caps, batchProviderReq)
	hash2 := responsesWireSchemaHashForRequest(t, caps, orderProviderReq)
	if hash1 == "" || hash1 != hash2 {
		t.Fatalf("semantic_plan WireSchemaHash drifted between stages: %q vs %q", hash1, hash2)
	}

	// Candidate operations stage WireSchemaHash stays invariant across different manifests/targets.
	opReqA := llmmodels.ProviderRequest{
		Schema: runtimeCandidateSchemaForDecision(t, runtimecontract.RuntimeDecision{
			State: runtimecontract.ConvergenceStateNeedStateChange,
			RequiredOutput: runtimecontract.RequiredOutputContract{
				AcceptedKinds: []string{runtimecontract.StepKindFileEdit},
				TargetRefs:    []string{"alpha.go"},
			},
		}, nil),
	}
	opReqB := llmmodels.ProviderRequest{
		Schema: runtimeCandidateSchemaForDecision(t, runtimecontract.RuntimeDecision{
			State: runtimecontract.ConvergenceStateNeedStateChange,
			RequiredOutput: runtimecontract.RequiredOutputContract{
				AcceptedKinds: []string{runtimecontract.RuntimeBlockKindPatchApply},
				TargetRefs:    []string{"beta.go", "gamma.go"},
			},
		}, nil),
	}
	opHashA := responsesWireSchemaHashForRequest(t, caps, opReqA)
	opHashB := responsesWireSchemaHashForRequest(t, caps, opReqB)
	if opHashA == "" || opHashA != opHashB {
		t.Fatalf("operations WireSchemaHash drifted across manifests: %q vs %q", opHashA, opHashB)
	}

	// Assessment and governance stages project via responsesStrictSchemaForRequest cleanly.
	assessReq := llmmodels.ProviderRequest{Schema: runtimeCandidateSchema(runtimecontract.ConvergenceStateNeedAssessment)}
	govReq := llmmodels.ProviderRequest{Schema: runtimeCandidateSchema(runtimecontract.ConvergenceStateNeedGovernance)}
	if responsesWireSchemaHashForRequest(t, caps, assessReq) == "" {
		t.Fatal("assessment strict schema hash empty")
	}
	if responsesWireSchemaHashForRequest(t, caps, govReq) == "" {
		t.Fatal("governance strict schema hash empty")
	}
}

func TestResponsesStrictSchemaAuthoringPhasesCompileWithoutHashDrift(t *testing.T) {
	beforeDeriveHash := workspace.AuthoringWireHash(workspace.DefinitionAuthoringOwnerBound, "derive")
	beforeProposalHash := workspace.AuthoringWireHash(workspace.DefinitionAuthoringOwnerBound, "proposal")
	beforeReviewHash := workspace.AuthoringWireHash(workspace.DefinitionAuthoringOwnerBound, workspace.GoalReviewTraceability)

	for _, phase := range []string{"derive", "proposal", workspace.GoalReviewTraceability} {
		rawSchema, err := workspace.AuthoringWireSchema(workspace.DefinitionAuthoringOwnerBound, phase)
		if err != nil {
			t.Fatalf("AuthoringWireSchema(%q): %v", phase, err)
		}
		compiled, err := responsesStrictSchemaForRequest(llmmodels.ProviderRequest{
			Kind:         "workspace/specification/" + phase,
			Schema:       rawSchema,
			SchemaFormat: llmmodels.ProviderSchemaFormatJSONSchema,
		})
		if err != nil {
			t.Fatalf("compile authoring phase %q: %v", phase, err)
		}
		if err := validateStrictResponsesJSONSchema(compiled); err != nil {
			t.Fatalf("authoring phase %q strict validation failed: %v", phase, err)
		}
	}

	if workspace.AuthoringWireHash(workspace.DefinitionAuthoringOwnerBound, "derive") != beforeDeriveHash ||
		workspace.AuthoringWireHash(workspace.DefinitionAuthoringOwnerBound, "proposal") != beforeProposalHash ||
		workspace.AuthoringWireHash(workspace.DefinitionAuthoringOwnerBound, workspace.GoalReviewTraceability) != beforeReviewHash {
		t.Fatal("AuthoringWireHash changed during strict schema compilation")
	}
}

func TestResponsesStrictSchemaFailsClosedPreHTTPWithZeroCalls(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	badSchemas := []string{
		`{"anyOf":[{"type":"object","additionalProperties":false,"properties":{"a":{"type":"string"}},"required":["a"]}]}`,
		`{"type":"object","additionalProperties":true,"properties":{"a":{"type":"string"}},"required":["a"]}`,
		`{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`,
		`{"type":"object"}`,
		`{"type":"object","additionalProperties":false,"properties":{"x":{"oneOf":[{"type":"string"},{"type":"integer"}]}},"required":["x"]}`,
		`{"type":"object","additionalProperties":false,"properties":{"x":{"not":{"type":"null"}}},"required":["x"]}`,
	}
	for _, nativeCap := range []bool{false, true} {
		cfg := testAIProxyProviderConfig(server.URL + "/v1")
		cfg.Capabilities.JSONSchemaResponse = nativeCap
		provider := NewHTTPProvider(cfg)
		for _, schema := range badSchemas {
			req := llmmodels.ProviderRequest{
				Model:        "test-model",
				Schema:       schema,
				SchemaFormat: llmmodels.ProviderSchemaFormatJSONSchema,
				PromptContext: &llmmodels.PromptContext{
					Sections: []llmmodels.PromptSection{{ID: "C0", Content: "contract"}},
				},
			}
			res, err := provider.Complete(context.Background(), req)
			if err == nil || res.ProviderSubmitted {
				t.Fatalf("native=%t Complete accepted unprojectable strict schema %s (err=%v, submitted=%v)", nativeCap, schema, err, res.ProviderSubmitted)
			}
			sres, serr := provider.StreamComplete(context.Background(), req, nil)
			if serr == nil || sres.ProviderSubmitted {
				t.Fatalf("native=%t StreamComplete accepted unprojectable strict schema %s (err=%v, submitted=%v)", nativeCap, schema, serr, sres.ProviderSubmitted)
			}
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls for invalid strict schemas, got %d", calls.Load())
	}
}

func TestResponsesCacheSchemaScopeSeparatesCandidateStages(t *testing.T) {
	makeCandidateReq := func(schema string) llmmodels.ProviderRequest {
		req := llmProviderRequest()
		req.Config = llmmodels.RedactedProviderConfig{
			ID:           "ai-proxy",
			Capabilities: llmmodels.ProviderCapabilities{Responses: true, JSONSchemaResponse: true},
		}
		req.Schema = schema
		req.PromptContext = &llmmodels.PromptContext{
			SchemaVersion: "workorch.runtime_candidate_prompt",
			MessageLayout: llmmodels.PromptMessageLayoutSectionsV1,
			Sections: []llmmodels.PromptSection{
				{ID: "C0.runtime-candidate-contract", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 0, Content: runtimeCandidateContractCatalogCurrent()},
				{ID: "C1.goal-dod", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 1, Content: `{"goal":"g"}`},
				{ID: "C2.capability-contract", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 2, Content: `{"cap":"c"}`},
				{ID: "C3.runtime-authority", Role: "user", Cacheability: "volatile", Protected: true, DisplayOrder: 3, Content: `{"auth":"a"}`},
			},
		}
		return req
	}

	opsReq := makeCandidateReq(runtimeCandidateSchema(runtimecontract.ConvergenceStateNeedStateChange))
	assessReq := makeCandidateReq(runtimeCandidateSchema(runtimecontract.ConvergenceStateNeedAssessment))
	govReq := makeCandidateReq(runtimeCandidateSchema(runtimecontract.ConvergenceStateNeedGovernance))

	semReq := makeCandidateReq("")
	semReq.Kind = "runtime_semantic_plan"
	semReq.PromptContext.SchemaVersion = "workorch.runtime_semantic_plan_prompt"
	semReq.PromptContext.Sections[0] = llmmodels.PromptSection{
		ID: "C0.runtime-semantic-contract", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 0, Content: runtimeSemanticPlanContractCatalog(),
	}
	for _, r := range []llmmodels.ProviderRequest{opsReq, assessReq, govReq, semReq} {
		if err := r.ValidatePromptLayout(); err != nil {
			t.Fatalf("invalid test prompt layout (%s): %v", r.PromptContext.SchemaVersion, err)
		}
	}

	if got := responsesCacheSchemaScope(opsReq); got != "runtime/operations-schema" {
		t.Fatalf("operations scope = %q, want runtime/operations-schema", got)
	}
	if got := responsesCacheSchemaScope(assessReq); got != "runtime/assessment-schema" {
		t.Fatalf("assessment scope = %q, want runtime/assessment-schema", got)
	}
	if got := responsesCacheSchemaScope(govReq); got != "runtime/governance-schema" {
		t.Fatalf("governance scope = %q, want runtime/governance-schema", got)
	}
	if got := responsesCacheSchemaScope(semReq); got != "runtime/semantic-plan-schema" {
		t.Fatalf("semantic plan scope = %q, want runtime/semantic-plan-schema", got)
	}

	keys := map[string]string{
		"operations":    responsesPromptCacheKey(opsReq),
		"assessment":    responsesPromptCacheKey(assessReq),
		"governance":    responsesPromptCacheKey(govReq),
		"semantic_plan": responsesPromptCacheKey(semReq),
	}
	seen := map[string]string{}
	for stage, key := range keys {
		if key == "" {
			t.Fatalf("empty prompt cache key for %s", stage)
		}
		if prev, dup := seen[key]; dup {
			t.Fatalf("stages %s and %s shared prompt cache key %s", prev, stage, key)
		}
		seen[key] = stage
	}
}

func responsesWireSchemaHashForRequest(t *testing.T, caps llmmodels.ProviderCapabilities, req llmmodels.ProviderRequest) string {
	t.Helper()
	textCfg, err := responsesTextForRequestChecked(caps, req)
	if err != nil {
		t.Fatalf("responsesTextForRequestChecked: %v", err)
	}
	if textCfg == nil || textCfg.Format == nil || !textCfg.Format.Strict {
		t.Fatalf("missing strict responses text format: %+v", textCfg)
	}
	budget := &llmmodels.ProviderContextBudget{}
	wire := responsesRequest{
		Model:          "test-model",
		Input:          json.RawMessage("[]"),
		PromptCacheKey: "00000000-0000-5000-8000-000000000000",
		Text:           textCfg,
	}
	if usesSectionMessages(req) {
		wire.Instructions, wire.Input = responsesWirePayloadForRequest(&req)
		wire.PromptCacheKey = responsesPromptCacheKey(req)
	}
	observeResponsesCacheWire(budget, wire)
	if budget.WireSchemaHash == "" {
		t.Fatal("observeResponsesCacheWire produced empty WireSchemaHash")
	}
	return budget.WireSchemaHash
}

func TestResponsesStrictSchemaSemanticPlanCrossBranchNullDescriptions(t *testing.T) {
	schema := runtimeSemanticPlanStrictResponsesSchema()
	if err := validateStrictResponsesJSONSchema(schema); err != nil {
		t.Fatalf("runtimeSemanticPlanStrictResponsesSchema strict validation failed: %v", err)
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("missing properties map in semantic_plan strict schema")
	}
	for _, field := range []string{
		"batchCoverageWorkItemIds",
		"batchId",
		"batchSequence",
		"coverageOrder",
		"diagnosticMessage",
		"gapKind",
		"implementationIntent",
		"implementationPurpose",
		"offendingItemRefs",
		"prerequisiteClaims",
		"proposals",
		"resultKind",
	} {
		prop, ok := props[field].(map[string]any)
		if !ok {
			t.Fatalf("property %q missing from semantic_plan strict schema", field)
		}
		desc, _ := prop["description"].(string)
		if desc == "" {
			t.Fatalf("property %q missing cross-branch null-only description", field)
		}
		if field == "diagnosticMessage" && (!strings.Contains(desc, "No definition clarification required.") || !strings.Contains(desc, "resultKind=definition_clarification_required")) {
			t.Fatalf("diagnosticMessage description did not warn against filler prose: %q", desc)
		}
	}
}
