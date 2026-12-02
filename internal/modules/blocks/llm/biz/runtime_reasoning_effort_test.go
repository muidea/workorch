package llm

import (
	"reflect"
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
