package llm

import (
	"encoding/json"
	"github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/recordpayload"
	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/llmaudit"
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
	c2Metrics := runtimeProviderContextSectionMetrics(semPrompt.PromptContext.Sections[2], semPrompt.PromptContext)
	hasSoul := false
	for _, comp := range c2Metrics.Components {
		if comp.Path == "soul" && comp.Applicability == "included" && comp.Bytes > 0 {
			hasSoul = true
		}
	}
	if !hasSoul {
		t.Fatalf("C2.capability-contract metrics missing included soul component: %+v", c2Metrics.Components)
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
}
