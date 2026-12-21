package readmodelprojection

import (
	"strconv"

	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// WD5 mechanical consolidation; source files are listed to preserve review traceability.

// source: context_bundle_summaries.go

func contextDoDSummary(dod map[string]any) string {
	if len(dod) == 0 {
		return ""
	}
	switch items := dod["items"].(type) {
	case []string:
		return strconv.Itoa(len(items)) + " DoD items"
	case []any:
		return strconv.Itoa(len(items)) + " DoD items"
	default:
		return ""
	}
}

func formalOutputSummary(items []projectioncontract.Result) string {
	if result := primaryTaskProgressResult(items); result != nil {
		return result.Summary
	}
	return ""
}

// source: context_memory_sections.go

func contextMemoryRecallSection(items []projectioncontract.MemoryRecallTrace) projectioncontract.ContextSection {
	if len(items) == 0 {
		return projectioncontract.ContextSection{}
	}
	refs := make([]string, 0)
	memoryIDs := make([]string, 0)
	status := "selected"
	for _, item := range items {
		refs = append(refs, item.ID, item.EvidenceRef)
		memoryIDs = append(memoryIDs, item.RetrievedMemoryIDs...)
		if item.Status == "degraded" {
			status = "degraded"
		}
	}
	return projectioncontract.ContextSection{
		ID:           "memory_recall",
		Kind:         "memory_recall",
		Title:        "Memory recall",
		Priority:     83,
		State:        status,
		Summary:      strconv.Itoa(len(items)) + " memory recall traces",
		EvidenceRefs: compactUniqueStrings(append(refs, memoryIDs...)),
		Data: map[string]any{
			"memoryRecallTraces": items,
			"memoryIds":          compactUniqueStrings(memoryIDs),
		},
	}
}

// source: timeline_summary.go

func timelineStepSummary(output map[string]any) string {
	if len(output) == 0 {
		return ""
	}
	if stage := readModelStringValue(output["stage"]); stage != "" {
		return stage
	}
	if status := readModelStringValue(output["status"]); status != "" {
		return status
	}
	return ""
}

func memoryRecallTimelineSummary(trace projectioncontract.MemoryRecallTrace) string {
	count := len(trace.RetrievedMemoryIDs)
	if trace.Status == "degraded" && trace.Reason != "" {
		return "memory recall degraded: " + trace.Reason
	}
	if count == 0 {
		return "memory recall " + trace.Status
	}
	return "memory recall " + trace.Status + ": " + strconv.Itoa(count) + " memories"
}
