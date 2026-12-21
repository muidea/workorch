package llm

import (
	"encoding/json"
	"github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/recordpayload"
	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/llmaudit"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"strings"
	"testing"
)

func TestRuntimeRequestMetricsMeasureLosslessReferencesAndKeepAuditDetached(t *testing.T) {
	text := strings.Repeat("完整原文\n", 500)
	p := runtimeCandidateDefinitionProjection{GoalDefinition: text, SourceObligations: &rc.RuntimeSourceObligationInventory{Sources: []rc.RuntimeDefinitionSource{{Text: text}}, Requirements: []rc.RuntimeSourceRequirement{{Text: text}}}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	metrics := runtimeProviderSectionMetrics(models.PromptSection{ID: "C1.goal-dod", Content: string(raw)})
	if metrics.BodyBytes != len(raw) || metrics.ExpandedBytes <= metrics.BodyBytes || metrics.LocalReferences != 2 || len(metrics.Components) == 0 {
		t.Fatalf("invalid byte accounting: %+v", metrics)
	}
	budget := &models.ProviderContextBudget{CachePlan: &models.ProviderCachePlan{SectionHashes: []models.ProviderCacheSectionHash{metrics}}}
	cloned := cloneProviderContextBudget(budget)
	cloned.CachePlan.SectionHashes[0].Components[0].Path = "changed"
	if budget.CachePlan.SectionHashes[0].Components[0].Path == "changed" {
		t.Fatal("audit aliases mutable caller")
	}
	for _, id := range []string{"unrelated", "C1.goal-dod"} {
		observed := runtimeProviderSectionMetrics(models.PromptSection{ID: id, Content: `{"business secret used as key":123}`})
		if len(observed.Components) != 0 {
			t.Fatal("arbitrary business key entered audit")
		}
	}
}

func TestRenderedApplicabilityAuditFitsActualEventIngress(t *testing.T) {
	r := runtimeSemanticWorkProviderRequestForTest(t, true)
	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	budget := providerContextBudgetAudit(p.ContextBudget)
	raw := (recordpayload.LLMUsagePayloadData{RequestID: "physical", LogicalRequestID: "logical", PhysicalCallID: "physical", WorkspaceID: "workspace", RunID: "run", ProviderID: "provider", APISurface: "responses", Model: "model", InputTokens: 100, OutputTokens: 1, TotalTokens: 101, ProviderSubmitted: true, ContextBudget: budget, CacheUsage: llmaudit.CacheUsage{CacheReadTokensKnown: true, CacheReadTokens: 0, Source: "provider_native"}}).EventPayload()
	got := recordpayload.SanitizeAuditPayload(raw)
	if truncated, _ := got.Bool("auditPayloadTruncated"); truncated {
		t.Fatal("current closed selection audit exceeded Eventstream capacity")
	}
	if _, omitted := got.Field("auditPayloadOmittedReason"); omitted {
		t.Fatal("selection audit unexpectedly omitted")
	}
}

func TestRuntimeRequestMetricsCoverSoulAndChangeReviewApplicability(t *testing.T) {
	semReq := runtimeSemanticProviderTestRequest(t)
	semPrompt, err := runtimeProviderRequest(semReq)
	if err != nil {
		t.Fatal(err)
	}
	c3Metrics := runtimeProviderContextSectionMetrics(findPromptSection(t, semPrompt.PromptContext, runtimeSharedFilesSectionID), semPrompt.PromptContext)
	hasSoul := false
	for _, comp := range c3Metrics.Components {
		if comp.Path == "soul" && comp.Applicability == "included" && comp.Bytes > 0 {
			hasSoul = true
		}
	}
	if !hasSoul {
		t.Fatalf("C3.runtime-shared-files metrics missing included soul component: %+v", c3Metrics.Components)
	}
	c2Metrics := runtimeProviderContextSectionMetrics(semPrompt.PromptContext.Sections[2], semPrompt.PromptContext)
	for _, comp := range c2Metrics.Components {
		if comp.Path == "soul" && comp.Applicability == "included" {
			t.Fatalf("C2.capability-contract must not carry stage-specific soul: %+v", c2Metrics.Components)
		}
	}
	c4SemMetrics := runtimeProviderContextSectionMetrics(findPromptSection(t, semPrompt.PromptContext, "C4.semantic-tail"), semPrompt.PromptContext)
	foundSemExcluded := false
	for _, comp := range c4SemMetrics.Components {
		if comp.Path == "changeReview" && comp.Applicability == "excluded" && comp.Reason == "non_work_review_semantic_stage_excludes_change_review" {
			foundSemExcluded = true
		}
	}
	if !foundSemExcluded {
		t.Fatalf("C4.semantic-tail metrics missing changeReview excluded reason: %+v", c4SemMetrics.Components)
	}

	_, candPrompt, _ := candidateBodyReferenceFixture(t, false)
	c4CandMetrics := runtimeProviderContextSectionMetrics(findPromptSection(t, candPrompt.PromptContext, "C4.execution-tail"), candPrompt.PromptContext)
	foundCandExcluded := false
	for _, comp := range c4CandMetrics.Components {
		if comp.Path == "changeReview" && comp.Applicability == "excluded" && comp.Reason == "non_assessment_stage_consumes_sealed_task_not_change_review" {
			foundCandExcluded = true
		}
	}
	if !foundCandExcluded {
		t.Fatalf("C4.execution-tail metrics missing changeReview excluded reason: %+v", c4CandMetrics.Components)
	}

	proofWorkReq := runtimeSemanticWorkProviderRequestForTest(t, false)
	proofWorkPrompt, err := runtimeSemanticPlanProviderRequest(proofWorkReq)
	if err != nil {
		t.Fatal(err)
	}
	c4ProofMetrics := runtimeProviderContextSectionMetrics(findPromptSection(t, proofWorkPrompt.PromptContext, "C4.semantic-tail"), proofWorkPrompt.PromptContext)
	foundProofExcluded := false
	for _, comp := range c4ProofMetrics.Components {
		if comp.Path == "changeReview" && comp.Applicability == "excluded" && comp.Reason == "non_work_review_semantic_stage_excludes_change_review" {
			foundProofExcluded = true
		}
	}
	if !foundProofExcluded {
		t.Fatalf("C4.semantic-tail proof_batch with WorkContext metrics missing changeReview excluded reason: %+v", c4ProofMetrics.Components)
	}
}

func TestSevenSectionProofBatchWithWorkContextFitsAuditWithoutDroppingCacheUsage(t *testing.T) {
	r := runtimeSemanticWorkProviderSourceRequestForTest(t, false, 3, inputRevisionProviderFixture(t))
	p, err := runtimeSemanticPlanProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	if gotSections := len(p.PromptContext.Sections); gotSections != 7 {
		t.Fatalf("section count = %d, want 7", gotSections)
	}
	attachProviderCachePlan(&p)
	p.Model = "gpt-6.1-sol"
	p.Config.ID = "ai-proxy"
	p.Config.Capabilities.JSONSchemaResponse = true
	wireInstr, wireIn := responsesWirePayloadForRequest(&p)
	requestPayload := responsesRequest{
		Model:          p.Model,
		Instructions:   wireInstr,
		Input:          wireIn,
		PromptCacheKey: responsesPromptCacheKey(p),
		Text:           &responsesTextConfig{Format: &responsesTextFormat{Type: "json_schema", Name: "semantic_plan", Schema: map[string]any{"type": "object"}, Strict: true}},
	}
	observeResponsesCacheWire(p.ContextBudget, requestPayload)
	p.ContextBudget.CapabilityRevision = "sha256:" + strings.Repeat("a", 64)
	p.ContextBudget.ConfigurationRevision = "sha256:" + strings.Repeat("b", 64)
	p.ContextBudget.ProviderSubmitted = true
	p.ContextBudget.IncludedSections = []string{
		"C0.runtime-semantic-contract", "C1.goal-dod", "C2.capability-contract",
		"C3.semantic-shared-files", "C3.semantic-authority", "C4.semantic-tail", "C5.acceptance-slices",
	}
	// Populate additional WireCachePrefixes up to 5 to mirror live proof_batch with WorkContext.
	for len(p.ContextBudget.WireCachePrefixes) < 5 {
		p.ContextBudget.WireCachePrefixes = append(p.ContextBudget.WireCachePrefixes, llmaudit.CachePrefixObservation{
			MessageIndex: 4, BlockIndex: len(p.ContextBudget.WireCachePrefixes), WireBytes: 500000, Hash: "sha256:" + strings.Repeat("c", 64),
		})
	}
	budget := providerContextBudgetAudit(p.ContextBudget)
	raw := (recordpayload.LLMUsagePayloadData{
		RequestID:             "physical-proof-batch-work-ctx",
		LogicalRequestID:      "logical-proof-batch-work-ctx",
		PhysicalCallID:        "physical-proof-batch-work-ctx",
		WorkspaceID:           "ws-92b1ede85b8910ed57c339bb0ea046e077d7f4f264f2f7e0d2b7750b6d231795",
		RunID:                 "run-020",
		StepID:                "semantic-plan-proof-batch",
		ProviderID:            "ai-proxy",
		Provider:              "ai-proxy",
		APISurface:            "responses",
		Model:                 "gpt-6.1-sol",
		Operation:             "responses",
		CapabilityRevision:    "sha256:" + strings.Repeat("a", 64),
		ConfigurationRevision: "sha256:" + strings.Repeat("b", 64),
		StablePrefixHash:      budget.StablePrefixHash,
		Kind:                  "runtime_semantic_plan",
		InputTokens:           150740,
		OutputTokens:          1024,
		TotalTokens:           151764,
		UsageSource:           "provider_native",
		RequestBytes:          557004,
		ResponseBytes:         4096,
		PhysicalResponseMode:  llmaudit.PhysicalResponseModeStreaming,
		ProviderSubmitted:     true,
		StartedAt:             "2026-11-27T09:07:20.439123456Z",
		CompletedAt:           "2026-11-27T09:07:30.439123456Z",
		DurationMs:            10000,
		Status:                "completed",
		ContextBudget:         budget,
		CacheUsage: llmaudit.CacheUsage{
			CacheReadTokensKnown:  true,
			CacheWriteTokensKnown: true,
			CacheReadTokens:       41216,
			Source:                "provider_native",
		},
	}).EventPayload()
	// Make sectionHashes carry realistic C3/C4 component counts even with WorkContext present.
	got := recordpayload.SanitizeAuditPayload(raw)
	if truncated, _ := got.Bool("auditPayloadTruncated"); truncated {
		t.Fatalf("7-section proof_batch audit unexpectedly truncated: %s", got.CanonicalString())
	}
	cache, ok := got.Object(recordpayload.PayloadKeyCacheUsage)
	if !ok {
		t.Fatal("cacheUsage missing from sanitized 7-section proof_batch payload")
	}
	if read, ok := cache.Int64("cacheReadTokens"); !ok || read != 41216 {
		t.Fatalf("cacheReadTokens = %d/%v, want 41216", read, ok)
	}
	cb, ok := got.Object(recordpayload.PayloadKeyContextBudget)
	if !ok {
		t.Fatal("contextBudget missing from sanitized payload")
	}
	secs, ok := cb.Field("sectionHashes")
	if !ok || secs.Kind != workorcheventpayload.ValueArray || len(secs.Array) != 7 {
		t.Fatalf("sectionHashes len = %d (%v), want 7", len(secs.Array), ok)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) > recordpayload.MaxAuditPayloadBytes {
		t.Fatalf("encoded audit JSON bytes = %d > MaxAuditPayloadBytes %d", len(encoded), recordpayload.MaxAuditPayloadBytes)
	}
}
