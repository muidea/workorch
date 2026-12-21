package readmodelprojection

import (
	"strings"

	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// WD5 mechanical consolidation; source files are listed to preserve review traceability.

// source: execution_related_dod_items.go

// source: llm_usage_breakdown.go

func llmUsageProviderModelBreakdownKey(item projectioncontract.LLMUsageTrace) string {
	return strings.TrimSpace(item.ProviderID) + "|" +
		strings.TrimSpace(item.Provider) + "|" +
		strings.TrimSpace(item.APISurface) + "|" +
		strings.TrimSpace(item.Model) + "|" +
		llmUsageProviderMode(item)
}

func newLLMUsageProviderModelBreakdown(item projectioncontract.LLMUsageTrace) *projectioncontract.LLMUsageProviderModelBreakdown {
	return &projectioncontract.LLMUsageProviderModelBreakdown{
		ProviderID:   strings.TrimSpace(item.ProviderID),
		Provider:     strings.TrimSpace(item.Provider),
		APISurface:   strings.TrimSpace(item.APISurface),
		Model:        strings.TrimSpace(item.Model),
		ProviderMode: llmUsageProviderMode(item),
	}
}

func addLLMUsageProviderModelBreakdown(entry *projectioncontract.LLMUsageProviderModelBreakdown, item projectioncontract.LLMUsageTrace, cacheReadTokens int, cacheWriteTokens int) {
	entry.EntryTotal++
	if llmUsageCacheMeasurementKnown(item.CacheUsage, "cacheReadTokens") {
		entry.CacheReadKnownEntries++
	}
	if llmUsageCacheMeasurementKnown(item.CacheUsage, "cacheWriteTokens") {
		entry.CacheWriteKnownEntries++
	}
	entry.InputTokens += item.InputTokens
	entry.OutputTokens += item.OutputTokens
	entry.TotalTokens += item.TotalTokens
	entry.CacheReadTokens += cacheReadTokens
	entry.CacheWriteTokens += cacheWriteTokens
	entry.CacheCreationTokens += llmUsagePayloadInt(item.CacheUsage, "cacheCreationTokens")
	if llmUsagePayloadInt(item.CacheMarkers, "renderedStablePrefixBytes") > 0 {
		entry.CacheablePromptCount++
	}
	if cacheReadTokens > 0 {
		entry.ActualCacheHitCount++
	}
	if cacheWriteTokens > 0 || llmUsagePayloadInt(item.CacheUsage, "cacheCreationTokens") > 0 {
		entry.CacheCreationCount++
	}
	if llmUsagePayloadBool(item.CacheMarkers, "promptCacheKeySent") {
		entry.PromptCacheKeySentCount++
	}
	if llmUsagePayloadBool(item.CacheMarkers, "cacheControlSent") {
		entry.CacheControlSentCount++
	}
	if llmUsagePayloadBool(item.CacheMarkers, "autoPrefixCacheExpected") {
		entry.AutoPrefixExpectedCount++
	}
	if item.Estimated {
		entry.EstimatedEntries++
	}
	if item.Status == "failed" {
		entry.FailedEntries++
	}
}

func llmUsageProviderMode(item projectioncontract.LLMUsageTrace) string {
	value, _ := item.CacheMarkers.String("providerMode")
	return strings.TrimSpace(value)
}

// source: progress_recovery_checkpoint.go

// source: repair_failure_candidates.go

// source: repair_grounding_inputs.go

// source: repair_target_scope.go

func readModelFailureTargetScope(signature string) string {
	for _, target := range readModelTargetsFromFailureSignature(signature) {
		return target
	}
	return ""
}

// source: result_quality_summary.go

type resultQualitySummaryFields struct {
	goalOutcome         string
	verificationSummary string
	knownLimitations    []string
	residualRisks       []string
	nextActions         []string
	evidenceRefs        []string
}

func resultQualitySummaryFieldsFor(item projectioncontract.Result) resultQualitySummaryFields {
	ret := resultQualitySummaryFields{}
	if item.SummaryDetail != nil {
		ret.goalOutcome = strings.TrimSpace(item.SummaryDetail.GoalOutcome)
		ret.verificationSummary = strings.TrimSpace(item.SummaryDetail.VerificationSummary)
		ret.knownLimitations = compactUniqueStrings(cloneReadModelStringSlice(item.SummaryDetail.KnownLimitations))
		ret.residualRisks = compactUniqueStrings(cloneReadModelStringSlice(item.SummaryDetail.ResidualRisks))
		ret.nextActions = compactUniqueStrings(cloneReadModelStringSlice(item.SummaryDetail.NextActions))
		ret.evidenceRefs = compactUniqueStrings(cloneReadModelStringSlice(item.SummaryDetail.EvidenceRefs))
	}
	if len(ret.evidenceRefs) == 0 {
		ret.evidenceRefs = compactUniqueStrings(cloneReadModelStringSlice(item.EvidenceRefs))
	}
	return ret
}

// source: result_quality_trace.go

func newResultQualityTrace(item projectioncontract.Result) projectioncontract.ResultQualityTrace {
	return projectioncontract.ResultQualityTrace{
		ResultID:     item.ID,
		DoDID:        item.DoDID,
		State:        "passed",
		Summary:      strings.TrimSpace(item.Summary),
		EvidenceRefs: compactUniqueStrings(cloneReadModelStringSlice(item.EvidenceRefs)),
	}
}

// source: step_view_lookup.go

// source: task_plan_projection_fields.go

type taskPlanFields struct {
	anchorStepID string
	stage        string
	state        string
	occurredAt   string
}
