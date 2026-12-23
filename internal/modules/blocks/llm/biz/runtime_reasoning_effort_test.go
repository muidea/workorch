package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestResolveRuntimeStageReasoningEffortRespectsCatalogAndSealedCeiling(t *testing.T) {
	baseSemantic := runtimeSemanticProviderTestRequest(t)
	baseSemantic.SemanticContext.PlanStep = rc.RuntimeSemanticPlanStepCoverageOrder
	baseSemantic.SemanticContext.BatchID = ""
	baseSemantic.SemanticContext.BatchCoverageWorkItemIDs = nil

	makeCeiling := func(selectionEffort, defaultEffort string, efforts ...string) rc.ProviderCeiling {
		c := *baseSemantic.SemanticContext.ProviderCeiling
		c.Selection.ReasoningEffort = selectionEffort
		c.ReasoningDefaultEffort = defaultEffort
		c.ReasoningEfforts = efforts
		return c.Normalized()
	}

	// DeepSeek Flash catalog: ["none", "low", "high", "max"] (no "medium"), default "high".
	deepseekDefault := makeCeiling("", "high", "none", "low", "high", "max")
	if got := resolveRuntimeStageReasoningEffort(deepseekDefault, baseSemantic); got != "low" {
		t.Fatalf("ordinary coverage_order = %q, want low", got)
	}

	batchReq := runtimeSemanticProviderTestRequest(t)
	if got := resolveRuntimeStageReasoningEffort(deepseekDefault, batchReq); got != "low" {
		t.Fatalf("ordinary proof_batch = %q, want low", got)
	}

	purposeReq := baseSemantic
	purposeReq.SemanticManifest.ProofObligations = []rc.RuntimeSemanticProofObligation{{
		CoverageWorkItemID: "cwi-001",
		ImplementationWork: &rc.RuntimeSemanticImplementationWork{
			PurposeChoiceOnly: true,
		},
	}}
	if got := resolveRuntimeStageReasoningEffort(deepseekDefault, purposeReq); got != "" {
		t.Fatalf("PurposeChoiceOnly = %q, want empty (provider default high)", got)
	}

	reviewReq := runtimeInputReviewProviderFixture(t)
	reviewReq.SemanticManifest.FailureInputReview = &rc.RuntimeValidationFailureInputReview{}
	if got := resolveRuntimeStageReasoningEffort(deepseekDefault, reviewReq); got != "" {
		t.Fatalf("FailureInputReview = %q, want empty (provider default high)", got)
	}

	for _, state := range []rc.ConvergenceState{
		rc.ConvergenceStateNeedValidation,
		rc.ConvergenceStateNeedAssessment,
		rc.ConvergenceStateNeedStateChange,
	} {
		opReq := llmmodels.RuntimeCandidateRequest{
			DocumentKind: rc.RuntimeProviderDocumentOperations,
			CandidateContext: rc.RuntimeCandidateContext{
				RequiredState: state,
			},
		}
		want := "low"
		if state == rc.ConvergenceStateNeedStateChange {
			want = ""
		}
		if got := resolveRuntimeStageReasoningEffort(deepseekDefault, opReq); got != want {
			t.Fatalf("operations(%s) = %q, want %q", state, got, want)
		}
	}

	// Explicit sealed cap "none" or "low" must never be exceeded on any stage.
	noneCap := makeCeiling("none", "high", "none", "low", "high", "max")
	if got := resolveRuntimeStageReasoningEffort(noneCap, baseSemantic); got != "none" {
		t.Fatalf("sealed none cap = %q, want none", got)
	}
	if got := resolveRuntimeStageReasoningEffort(noneCap, reviewReq); got != "none" {
		t.Fatalf("sealed none cap on FailureInputReview = %q, want none", got)
	}
	lowCap := makeCeiling("low", "high", "none", "low", "high", "max")
	if got := resolveRuntimeStageReasoningEffort(lowCap, llmmodels.RuntimeCandidateRequest{
		DocumentKind:     rc.RuntimeProviderDocumentOperations,
		CandidateContext: rc.RuntimeCandidateContext{RequiredState: rc.ConvergenceStateNeedStateChange},
	}); got != "low" {
		t.Fatalf("sealed low cap on need_state_change = %q, want low", got)
	}

	// Unsupported / override-only ceilings with no catalog Efforts preserve explicit selection untouched.
	noCatalog := makeCeiling("", "")
	if got := resolveRuntimeStageReasoningEffort(noCatalog, baseSemantic); got != "" {
		t.Fatalf("override-only empty efforts = %q, want empty", got)
	}

	// Rendered ProviderRequest keeps identical stablePrefixHash across ReasoningEffort tiers and freezes cleanly.
	withDeepseekCeiling := runtimeSemanticProviderTestRequest(t)
	withDeepseekCeiling.SemanticContext.ProviderCeiling = &deepseekDefault
	lowRendered, err := runtimeProviderRequest(withDeepseekCeiling)
	if err != nil {
		t.Fatalf("render low proof_batch: %v", err)
	}
	if lowRendered.ReasoningEffort != "low" {
		t.Fatalf("rendered ReasoningEffort = %q, want low", lowRendered.ReasoningEffort)
	}
	defaultRendered, err := runtimeProviderRequest(runtimeSemanticProviderTestRequest(t))
	if err != nil {
		t.Fatalf("render default proof_batch: %v", err)
	}
	if lowRendered.ContextBudget.CachePlan.StablePrefixHash != defaultRendered.ContextBudget.CachePlan.StablePrefixHash {
		t.Fatalf("stablePrefixHash drifted across ReasoningEffort tiers: %q != %q",
			lowRendered.ContextBudget.CachePlan.StablePrefixHash, defaultRendered.ContextBudget.CachePlan.StablePrefixHash)
	}

	withDeepseekCeiling.RequestIdentity.LogicalRequestID = "logical-reasoning-effort-test"
	expected := rc.RuntimeExpectedDocumentContract{
		SchemaVersion:            rc.RuntimeExpectedDocumentSchemaCurrent,
		DocumentKind:             rc.RuntimeProviderDocumentSemanticPlan,
		PlanStep:                 rc.RuntimeSemanticPlanStepProofBatch,
		SemanticContextEncoding:  rc.RuntimeSemanticContextEncoding,
		DefinitionSeedHash:       withDeepseekCeiling.SemanticContext.DefinitionSeed.Hash,
		ManifestHash:             withDeepseekCeiling.SemanticManifest.Hash,
		LogicalRequestID:         withDeepseekCeiling.RequestIdentity.LogicalRequestID,
		StablePrefixHash:         withDeepseekCeiling.StablePrefixHash,
		BatchID:                  withDeepseekCeiling.SemanticContext.BatchID,
		BatchSequence:            withDeepseekCeiling.SemanticContext.BatchSequence,
		BatchCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), withDeepseekCeiling.SemanticContext.BatchCoverageWorkItemIDs...),
		CoverageOrderHash:        "coverage-order-test",
		MaxOutputTokens:          deepseekDefault.EffectiveMaxOutputTokens,
		MaxRecoveryAttempts:      1,
	}
	expected.Hash = rc.StableRuntimeExpectedDocumentHash(expected)
	withDeepseekCeiling.ExpectedDocument = &expected
	frozenBytes, frozenRef, err := freezeRuntimeProviderInput(withDeepseekCeiling, lowRendered)
	if err != nil {
		t.Fatalf("freezeRuntimeProviderInput: %v", err)
	}
	withDeepseekCeiling.FrozenInput = frozenBytes
	withDeepseekCeiling.FrozenInputRef = frozenRef
	replayed, err := runtimeProviderRequestForSubmission(withDeepseekCeiling)
	if err != nil {
		t.Fatalf("runtimeProviderRequestForSubmission(frozen): %v", err)
	}
	if replayed.ReasoningEffort != "low" || (lowRendered.FrozenCacheKey != "" && replayed.FrozenCacheKey != lowRendered.FrozenCacheKey) {
		t.Fatalf("frozen replay lost ReasoningEffort=%q", replayed.ReasoningEffort)
	}
}

func TestResolveProviderModelTargetCarriesCatalogReasoningIntoProviderCeiling(t *testing.T) {
	cfg := testCatalogOutputCeilingConfig("deepseek-flash")
	target := rc.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "deepseek-flash"}
	catalog := testCatalogOutputCeiling(target)
	catalog.Models[0].Reasoning = llmmodels.ProviderReasoningCapability{
		Supported:     true,
		Valid:         true,
		DefaultEffort: "high",
		Efforts:       []string{"none", "low", "high", "max"},
	}

	profile, err := ResolveProviderModelTarget(cfg, catalog, target, workorchconfig.LLMOperationResponses)
	if err != nil {
		t.Fatalf("ResolveProviderModelTarget: %v", err)
	}
	if profile.ReasoningDefaultEffort != "high" || !reflect.DeepEqual(profile.ReasoningEfforts, []string{"none", "low", "high", "max"}) {
		t.Fatalf("profile reasoning = default %q efforts %v", profile.ReasoningDefaultEffort, profile.ReasoningEfforts)
	}
	ceiling := ProfileToProviderCeiling(profile)
	if err := ceiling.Validate(); err != nil {
		t.Fatalf("ceiling.Validate: %v", err)
	}
	if ceiling.ReasoningDefaultEffort != "high" || !reflect.DeepEqual(ceiling.ReasoningEfforts, []string{"none", "low", "high", "max"}) {
		t.Fatalf("ceiling reasoning = default %q efforts %v", ceiling.ReasoningDefaultEffort, ceiling.ReasoningEfforts)
	}

	// Unsupported / invalid reasoning descriptor must keep catalog reasoning empty.
	catalog.Models[0].Reasoning = llmmodels.ProviderReasoningCapability{
		Supported:     false,
		Valid:         true,
		DefaultEffort: "high",
		Efforts:       []string{"none", "low", "high", "max"},
	}
	unsupportedProfile, err := ResolveProviderModelTarget(cfg, catalog, target, workorchconfig.LLMOperationResponses)
	if err != nil {
		t.Fatalf("ResolveProviderModelTarget (unsupported reasoning): %v", err)
	}
	unsupportedCeiling := ProfileToProviderCeiling(unsupportedProfile)
	if unsupportedCeiling.ReasoningDefaultEffort != "" || len(unsupportedCeiling.ReasoningEfforts) != 0 {
		t.Fatalf("unsupported reasoning must keep ceiling reasoning empty, got default=%q efforts=%v",
			unsupportedCeiling.ReasoningDefaultEffort, unsupportedCeiling.ReasoningEfforts)
	}
}

func TestResolveSealedCeilingReasoningEffortRejectsEscalation(t *testing.T) {
	base := runtimeSemanticProviderTestRequest(t)
	makeCeiling := func(selectionEffort, defaultEffort string, efforts ...string) rc.ProviderCeiling {
		c := *base.SemanticContext.ProviderCeiling
		c.Selection.ReasoningEffort = selectionEffort
		c.ReasoningDefaultEffort = defaultEffort
		c.ReasoningEfforts = efforts
		return c.Normalized()
	}

	defaultHigh := makeCeiling("", "high", "none", "low", "high", "max")
	if got, err := resolveSealedCeilingReasoningEffort(defaultHigh, "low"); err != nil || got != "low" {
		t.Fatalf("low under default high = (%q, %v), want (low, nil)", got, err)
	}
	if got, err := resolveSealedCeilingReasoningEffort(defaultHigh, ""); err != nil || got != "" {
		t.Fatalf("empty under default high = (%q, %v), want (empty, nil)", got, err)
	}
	if _, err := resolveSealedCeilingReasoningEffort(defaultHigh, "max"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("max under default high err = %v, want ErrInvalidArgument", err)
	}

	explicitLow := makeCeiling("low", "high", "none", "low", "high", "max")
	if got, err := resolveSealedCeilingReasoningEffort(explicitLow, "low"); err != nil || got != "low" {
		t.Fatalf("low under explicit low = (%q, %v), want (low, nil)", got, err)
	}
	if _, err := resolveSealedCeilingReasoningEffort(explicitLow, "high"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("high under explicit low err = %v, want ErrInvalidArgument", err)
	}

	noEfforts := makeCeiling("", "")
	if _, err := resolveSealedCeilingReasoningEffort(noEfforts, "low"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("low with empty ReasoningEfforts err = %v, want ErrInvalidArgument", err)
	}
	if _, err := resolveSealedCeilingReasoningEffort(defaultHigh, "medium"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unlisted medium effort err = %v, want ErrInvalidArgument", err)
	}
}

func TestGenerateCandidatePreservesStageReasoningEffortOnResponsesWire(t *testing.T) {
	type capturedWire struct {
		Reasoning      *responsesReasoning `json:"reasoning,omitempty"`
		PromptCacheKey string              `json:"prompt_cache_key,omitempty"`
	}
	var (
		mu       sync.Mutex
		captured []capturedWire
	)
	proofFixture := runtimeSemanticProviderTestRequest(t)
	target := proofFixture.SemanticContext.ProviderCeiling.Selection.Target
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": "list",
				"data": []any{map[string]any{
					"id":                  target.ModelID,
					"supported_endpoints": []string{"/v1/responses"},
					"contextWindowTokens": 128000,
					"maxOutputTokens":     8192,
				}},
			})
		case "/v1/responses":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read request body: %v", err)
			}
			var wire capturedWire
			if err := json.Unmarshal(body, &wire); err != nil {
				t.Errorf("decode wire request: %v", err)
			}
			mu.Lock()
			captured = append(captured, wire)
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			resp := map[string]any{
				"type": "response.completed",
				"response": map[string]any{
					"status":      "completed",
					"output_text": `{"ok":true}`,
				},
			}
			encoded, _ := json.Marshal(resp)
			_, _ = w.Write(append(append([]byte("data: "), encoded...), '\n', '\n'))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cfg := workorchconfig.DefaultLLMConfig()
	cfg.AIProxy.BaseURL = server.URL
	cfg.AIProxy.APIKey = "synthetic-key"
	cfg.DefaultChat = workorchconfig.ProviderModelTargetConfig{ProviderID: target.ProviderID, ModelID: target.ModelID}
	catalog := testCatalogOutputCeiling(target)
	catalog.Models[0].ContextWindowTokens = 128000
	catalog.Models[0].MaxOutputTokens = 8192
	catalog.Models[0].Reasoning = llmmodels.ProviderReasoningCapability{
		Supported:     true,
		Valid:         true,
		DefaultEffort: "high",
		Efforts:       []string{"none", "low", "high", "max"},
	}
	profile, err := ResolveProviderModelTarget(cfg, catalog, target, workorchconfig.LLMOperationResponses)
	if err != nil {
		t.Fatalf("ResolveProviderModelTarget: %v", err)
	}
	ceiling := ProfileToProviderCeiling(profile)
	ceiling.Selection.ReasoningEffort = ""
	if err := ceiling.Validate(); err != nil {
		t.Fatalf("ceiling.Validate: %v", err)
	}
	biz := &Biz{
		loadLLMConfig:                     func() (workorchconfig.LLMConfig, error) { return cfg, nil },
		activeLLMConfig:                   cfg,
		activeLLMConfigurationRevision:    ceiling.ConfigurationRevision,
		activeLLMConfigurationInitialized: true,
	}

	runSemantic := func(name string, req llmmodels.RuntimeCandidateRequest, wantEffort string) (string, string) {
		t.Helper()
		req.SemanticContext.ProviderCeiling = &ceiling
		req.RequestIdentity.LogicalRequestID = "wire-reasoning-" + name
		rendered, err := runtimeProviderRequest(req)
		if err != nil {
			t.Fatalf("%s render: %v", name, err)
		}
		if rendered.ReasoningEffort != wantEffort {
			t.Fatalf("%s rendered ReasoningEffort = %q, want %q", name, rendered.ReasoningEffort, wantEffort)
		}
		expected := rc.RuntimeExpectedDocumentContract{
			SchemaVersion:            rc.RuntimeExpectedDocumentSchemaCurrent,
			DocumentKind:             rc.RuntimeProviderDocumentSemanticPlan,
			PlanStep:                 req.SemanticContext.PlanStep,
			SemanticContextEncoding:  rc.RuntimeSemanticContextEncoding,
			DefinitionSeedHash:       req.SemanticContext.DefinitionSeed.Hash,
			ManifestHash:             req.SemanticManifest.Hash,
			LogicalRequestID:         req.RequestIdentity.LogicalRequestID,
			StablePrefixHash:         req.StablePrefixHash,
			BatchID:                  req.SemanticContext.BatchID,
			BatchSequence:            req.SemanticContext.BatchSequence,
			BatchCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), req.SemanticContext.BatchCoverageWorkItemIDs...),
			MaxOutputTokens:          ceiling.EffectiveMaxOutputTokens,
			MaxRecoveryAttempts:      1,
		}
		if req.SemanticContext.PlanStep == rc.RuntimeSemanticPlanStepProofBatch {
			expected.CoverageOrderHash = "coverage-order-wire-test"
		}
		expected.Hash = rc.StableRuntimeExpectedDocumentHash(expected)
		req.ExpectedDocument = &expected
		mu.Lock()
		before := len(captured)
		mu.Unlock()
		genRes, err := biz.GenerateCandidate(context.Background(), req)
		if err != nil {
			t.Fatalf("%s GenerateCandidate: %v", name, err)
		}
		mu.Lock()
		if len(captured) != before+1 {
			mu.Unlock()
			t.Fatalf("%s expected 1 wire call, got %d", name, len(captured)-before)
		}
		wire := captured[before]
		mu.Unlock()
		gotWire := ""
		if wire.Reasoning != nil {
			gotWire = wire.Reasoning.Effort
		}
		if gotWire != wantEffort {
			t.Fatalf("%s wire reasoning.effort = %q, want %q", name, gotWire, wantEffort)
		}
		if genRes.Audit.ContextBudget == nil || genRes.Audit.ContextBudget.ReasoningEffort != wantEffort {
			t.Fatalf("%s audit contextBudget.reasoningEffort = %v, want %q", name, genRes.Audit.ContextBudget, wantEffort)
		}
		return wire.PromptCacheKey, genRes.Audit.StablePrefixHash
	}

	proofBatch := runtimeSemanticProviderTestRequest(t)
	proofKey, proofPrefix := runSemantic("proof_batch", proofBatch, "low")

	covOrder := runtimeSemanticProviderTestRequest(t)
	covOrder.SemanticContext.PlanStep = rc.RuntimeSemanticPlanStepCoverageOrder
	covOrder.SemanticContext.BatchID = ""
	covOrder.SemanticContext.BatchSequence = 0
	covOrder.SemanticContext.BatchCoverageWorkItemIDs = nil
	covOrder.SemanticContext.ExecutionHistory = rc.RuntimeSemanticExecutionHistory{}
	covOrder.SemanticContext.ExecutionFeedback = nil
	covOrder.SemanticContext.ChangeReview = nil
	if covOrder.SemanticContext.CoverageProgress.Hash != "" {
		cp := covOrder.SemanticContext.CoverageProgress
		cp.PlanStep = covOrder.SemanticContext.PlanStep
		cp.BatchID = ""
		cp.BatchSequence = 0
		cp.Hash = rc.StableRuntimeSemanticCoverageProgressHash(cp)
		covOrder.SemanticContext.CoverageProgress = cp
	}
	covKey, covPrefix := runSemantic("coverage_order", covOrder, "low")
	if proofKey != covKey || proofPrefix != covPrefix {
		t.Fatalf("cache key/prefix drifted: (%q,%q) != (%q,%q)", proofKey, proofPrefix, covKey, covPrefix)
	}

	// Verify high-complexity path via completeProviderWithSealedCeiling keeps explicit empty effort (omitted on wire).
	highReq, err := runtimeProviderRequest(proofBatch)
	if err != nil {
		t.Fatalf("render proofBatch for high-complexity check: %v", err)
	}
	highReq.ReasoningEffort = ""
	mu.Lock()
	beforeHigh := len(captured)
	mu.Unlock()
	if _, _, err := biz.completeProviderWithSealedCeiling(context.Background(), ceiling, highReq); err != nil {
		t.Fatalf("completeProviderWithSealedCeiling(empty): %v", err)
	}
	mu.Lock()
	highWire := captured[beforeHigh]
	mu.Unlock()
	if highWire.Reasoning != nil {
		t.Fatalf("high-complexity empty ReasoningEffort leaked onto wire: %+v", highWire.Reasoning)
	}
	if highWire.PromptCacheKey != proofKey {
		t.Fatalf("prompt_cache_key drifted across ReasoningEffort tiers: %q != %q", highWire.PromptCacheKey, proofKey)
	}
	if highReq.ContextBudget.ReasoningEffort != "" {
		t.Fatalf("expected empty observed ReasoningEffort on omitted wire, got %q", highReq.ContextBudget.ReasoningEffort)
	}
	// Also verify low-effort operations request (need_assessment) directly through completeProviderWithSealedCeiling.
	assmtOp := llmmodels.RuntimeCandidateRequest{
		DocumentKind:     rc.RuntimeProviderDocumentOperations,
		CandidateContext: rc.RuntimeCandidateContext{RequiredState: rc.ConvergenceStateNeedAssessment},
	}
	assmtEffort := resolveRuntimeStageReasoningEffort(ceiling, assmtOp)
	if assmtEffort != "low" {
		t.Fatalf("resolveRuntimeStageReasoningEffort(need_assessment) = %q, want low", assmtEffort)
	}
	assmtReq, err := runtimeProviderRequest(proofBatch)
	if err != nil {
		t.Fatalf("render assmtReq: %v", err)
	}
	assmtReq.ReasoningEffort = assmtEffort
	mu.Lock()
	beforeAssmt := len(captured)
	mu.Unlock()
	if _, _, err := biz.completeProviderWithSealedCeiling(context.Background(), ceiling, assmtReq); err != nil {
		t.Fatalf("completeProviderWithSealedCeiling(need_assessment low): %v", err)
	}
	mu.Lock()
	assmtWire := captured[beforeAssmt]
	mu.Unlock()
	if assmtWire.Reasoning == nil || assmtWire.Reasoning.Effort != "low" {
		t.Fatalf("need_assessment wire reasoning = %+v, want effort=low", assmtWire.Reasoning)
	}
	if assmtWire.PromptCacheKey != proofKey {
		t.Fatalf("need_assessment prompt_cache_key = %q, want %q", assmtWire.PromptCacheKey, proofKey)
	}
}
