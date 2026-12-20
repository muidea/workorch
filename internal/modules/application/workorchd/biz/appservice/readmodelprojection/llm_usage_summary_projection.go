package readmodelprojection

import (
	"sort"
	"strconv"
	"strings"

	"github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/recordpayload"
	llmcommon "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: llm_usage_source.go

func llmUsageTraceSource(usageSource string, estimated bool) string {
	if strings.TrimSpace(usageSource) != "" {
		return usageSource
	}
	if estimated {
		return llmcommon.UsageSourceEstimated
	}
	return llmcommon.UsageSourceProviderNative
}

// source: llm_usage_availability.go

// complete 仅表示该次有界查询未触及上限且所有返回记录均可解析，不代表全部历史。
func summarizeQueriedLLMUsage(traces []projectioncontract.LLMUsageTrace, observedRecords int, loaded, limited bool, limit int, scope string) projectioncontract.LLMUsageSummary {
	ret := summarizeLLMUsage(traces)
	ret.Scope = scope
	ret.RecordLimit = limit
	ret.ObservedRecords = observedRecords
	ret.Availability = "not_loaded"
	if !loaded {
		return ret
	}
	ret.Availability = "complete"
	if limited || (limit > 0 && observedRecords >= limit) || observedRecords != len(traces) {
		ret.Availability = "partial"
	}
	return ret
}

func mergeWorkspaceLLMUsageSummary(traces []projectioncontract.LLMUsageTrace, workspace, run projectioncontract.LLMUsageSummary) projectioncontract.LLMUsageSummary {
	ret := summarizeLLMUsage(traces)
	ret.Scope = "workspace"
	ret.RecordLimit = workspace.RecordLimit
	ret.ObservedRecords = workspace.ObservedRecords
	ret.Availability = workspace.Availability
	if ret.Availability == "" {
		ret.Availability = "not_loaded"
	}
	// Run 查询不包含创建期。追加 Run 数据不能提高 Workspace 查询的完整性。
	if run.Availability != "" && run.Availability != "not_loaded" {
		if workspace.Availability != "complete" || run.Availability == "partial" || len(traces) > workspace.EntryTotal {
			ret.Availability = "partial"
		}
	}
	return ret
}

// source: llm_usage_summary_projection.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: llm_usage_cache_flags.go

func llmUsageCacheEstimatedEntry(item projectioncontract.LLMUsageTrace) bool {
	value, _ := item.CacheUsage.Bool("estimated")
	return value
}

func llmUsageCacheProviderNativeEntry(item projectioncontract.LLMUsageTrace) bool {
	value, _ := item.CacheUsage.String("source")
	return strings.TrimSpace(value) == llmcommon.UsageSourceProviderNative
}

// source: llm_usage_trace_summary.go

func addLLMUsageTraceSummary(summary *projectioncontract.LLMUsageSummary, breakdownByKey map[string]*projectioncontract.LLMUsageProviderModelBreakdown, item projectioncontract.LLMUsageTrace) {
	if item.ProviderSubmitted {
		summary.NativeCache.PhysicalCalls++
		read := llmUsagePayloadInt(item.CacheUsage, "cacheReadTokens")
		if item.Estimated || item.UsageSource != llmcommon.UsageSourceProviderNative || !llmUsageCacheMeasurementKnown(item.CacheUsage, "cacheReadTokens") || read < 0 || read > item.InputTokens {
			summary.NativeCache.UnknownCalls++
		} else {
			summary.NativeCache.MeasuredCalls++
			summary.NativeCache.MeasuredInputTokens += item.InputTokens
			summary.NativeCache.CacheReadTokens += read
			summary.NativeCache.UncachedInputTokens += item.InputTokens - read
			if read > 0 {
				summary.NativeCache.HitCalls++
			}
		}
	}
	summary.EntryTotal++
	summary.InputTokens += item.InputTokens
	summary.OutputTokens += item.OutputTokens
	summary.TotalTokens += item.TotalTokens
	if item.Estimated {
		summary.EstimatedEntries++
	}
	if strings.TrimSpace(item.UsageSource) == llmcommon.UsageSourceProviderNative {
		summary.ProviderNativeEntries++
	}
	if item.Status == "failed" {
		summary.FailedEntries++
	}
	cacheUsage := llmUsageCacheMetricsFromTrace(item)
	addLLMUsageCacheMetrics(summary, cacheUsage)
	key := llmUsageProviderModelBreakdownKey(item)
	entry, ok := breakdownByKey[key]
	if !ok {
		entry = newLLMUsageProviderModelBreakdown(item)
		breakdownByKey[key] = entry
	}
	addLLMUsageProviderModelBreakdown(entry, item, cacheUsage.cacheReadTokens, cacheUsage.cacheWriteTokens)
}

// source: llm_stream_progress_summary.go

func streamProgressSummaryFromPayload(payload map[string]any) string {
	chunkCount := readModelIntValue(payload[recordpayload.PayloadKeyChunkCount])
	receivedBytes := readModelIntValue(payload[recordpayload.PayloadKeyReceivedBytes])
	switch {
	case chunkCount > 0 && receivedBytes > 0:
		return "received " + strconv.Itoa(chunkCount) + " chunks (" + strconv.Itoa(receivedBytes) + " bytes)"
	case chunkCount > 0:
		return "received " + strconv.Itoa(chunkCount) + " chunks"
	case receivedBytes > 0:
		return "received " + strconv.Itoa(receivedBytes) + " bytes"
	default:
		return ""
	}
}

func streamProgressSummaryFromEventPayload(payload workorcheventpayload.Payload) string {
	chunkCount := eventPayloadInt(payload, recordpayload.PayloadKeyChunkCount)
	receivedBytes := eventPayloadInt(payload, recordpayload.PayloadKeyReceivedBytes)
	switch {
	case chunkCount > 0 && receivedBytes > 0:
		return "received " + strconv.Itoa(chunkCount) + " chunks (" + strconv.Itoa(receivedBytes) + " bytes)"
	case chunkCount > 0:
		return "received " + strconv.Itoa(chunkCount) + " chunks"
	case receivedBytes > 0:
		return "received " + strconv.Itoa(receivedBytes) + " bytes"
	default:
		return ""
	}
}

// source: llm_context_budget.go

func mapLLMContextBudgetTraces(steps []projectioncontract.StepView) []projectioncontract.LLMContextBudgetTrace {
	if len(steps) == 0 {
		return nil
	}
	ret := make([]projectioncontract.LLMContextBudgetTrace, 0)
	for _, step := range steps {
		if step.Output == nil || step.Kind != llmcommon.StepKindWorkspaceExecution {
			continue
		}
		output, err := workorcheventpayload.FromMap(step.Output)
		if err != nil {
			continue
		}
		budget, ok := output.Object("contextBudget")
		if !ok || len(budget.Fields) == 0 {
			continue
		}
		usage, _ := output.Object("llmUsage")
		ret = append(ret, llmContextBudgetTraceFromStep(step, budget, usage))
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: context_compaction_usage_order.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: context_section_compaction.go

func compactContextSections(items []projectioncontract.ContextSection) []projectioncontract.ContextSection {
	ret := make([]projectioncontract.ContextSection, 0, len(items))
	for _, item := range items {
		if item.ID == "" {
			continue
		}
		item.EvidenceRefs = compactUniqueStrings(item.EvidenceRefs)
		ret = append(ret, item)
	}
	sort.SliceStable(ret, func(i, j int) bool {
		if ret[i].Priority == ret[j].Priority {
			return ret[i].ID < ret[j].ID
		}
		return ret[i].Priority > ret[j].Priority
	})
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: llm_usage_breakdown_order.go

func sortedLLMUsageProviderModelBreakdowns(items map[string]*projectioncontract.LLMUsageProviderModelBreakdown) []projectioncontract.LLMUsageProviderModelBreakdown {
	if len(items) == 0 {
		return nil
	}
	ret := make([]projectioncontract.LLMUsageProviderModelBreakdown, 0, len(items))
	for _, item := range items {
		ret = append(ret, *item)
	}
	sort.SliceStable(ret, func(i, j int) bool {
		left := ret[i]
		right := ret[j]
		if left.ProviderID != right.ProviderID {
			return left.ProviderID < right.ProviderID
		}
		if left.Provider != right.Provider {
			return left.Provider < right.Provider
		}
		if left.APISurface != right.APISurface {
			return left.APISurface < right.APISurface
		}
		if left.Model != right.Model {
			return left.Model < right.Model
		}
		if left.ProviderMode != right.ProviderMode {
			return left.ProviderMode < right.ProviderMode
		}
		return false
	})
	return ret
}

// source: llm_usage_trace_order.go

func sortLLMUsageTraces(items []projectioncontract.LLMUsageTrace) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].OccurredAt == items[j].OccurredAt {
			return items[i].ID < items[j].ID
		}
		return items[i].OccurredAt < items[j].OccurredAt
	})
}

// source: timeline_sort.go

func sortRuntimeTimelineItems(items []projectioncontract.RuntimeTimelineItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].OccurredAt == items[j].OccurredAt {
			return items[i].Source < items[j].Source
		}
		return items[i].OccurredAt < items[j].OccurredAt
	})
}
