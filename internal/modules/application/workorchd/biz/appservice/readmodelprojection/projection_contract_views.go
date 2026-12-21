package readmodelprojection

import (
	"fmt"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// WD5 mechanical consolidation; source files are listed to preserve review traceability.

// source: approval_view_projection.go

func projectApprovalView(item projectioncontract.Approval) projectioncontract.Approval {
	return projectioncontract.Approval{
		ID:             item.ID,
		WorkspaceID:    item.WorkspaceID,
		RunID:          item.RunID,
		StepID:         item.StepID,
		Reason:         item.Reason,
		Action:         item.Action,
		State:          item.State,
		AutoGovernance: item.AutoGovernance,
		ResolvedAt:     item.ResolvedAt,
		ResolvedBy:     item.ResolvedBy,
		CreatedAt:      item.CreatedAt,
		UpdatedAt:      item.UpdatedAt,
	}
}

// source: artifact_view_projection.go

func projectArtifactView(item projectioncontract.Artifact) projectioncontract.Artifact {
	return projectioncontract.Artifact{
		ID:                 item.ID,
		WorkspaceID:        item.WorkspaceID,
		RunID:              item.RunID,
		ResultID:           item.ResultID,
		StepID:             item.StepID,
		ToolCallID:         item.ToolCallID,
		PatchID:            item.PatchID,
		ValidationResultID: item.ValidationResultID,
		ArtifactType:       item.ArtifactType,
		Category:           item.Category,
		Name:               item.Name,
		Summary:            item.Summary,
		URI:                item.URI,
		ContentType:        item.ContentType,
		State:              item.State,
		EvidenceRefs:       cloneReadModelStringSlice(item.EvidenceRefs),
		CreatedAt:          item.CreatedAt,
		UpdatedAt:          item.UpdatedAt,
	}
}

// source: capability_context_mapping.go

func runtimeCapabilityFromContext(raw map[string]any) projectioncontract.RuntimeCapability {
	id := readModelStringValue(raw["id"])
	return projectioncontract.RuntimeCapability{
		ID:             id,
		ServerID:       readModelStringValue(raw["serverId"]),
		Kind:           readModelStringValue(raw["kind"]),
		Name:           readModelStringValue(raw["name"]),
		DisplayName:    firstNonEmptyTimelineString(readModelStringValue(raw["displayName"]), readModelStringValue(raw["name"]), id),
		Description:    readModelStringValue(raw["description"]),
		Category:       readModelStringValue(raw["category"]),
		Tags:           readModelStringSliceValue(raw["tags"]),
		RiskLevel:      readModelStringValue(raw["riskLevel"]),
		Enabled:        readModelBoolValue(raw["enabled"]),
		ApprovalPolicy: readModelStringValue(raw["approvalPolicy"]),
		Status:         readModelStringValue(raw["status"]),
	}
}

// source: checkpoint_selection.go

// source: checkpoint_view_projection.go

// source: context_compression_candidates.go

func contextCompressionCandidates(bundle projectioncontract.ContextBundle) []projectioncontract.ContextCompressionCandidate {
	var ret []projectioncontract.ContextCompressionCandidate
	if len(bundle.RecentEvidence) > 8 {
		ret = append(ret, projectioncontract.ContextCompressionCandidate{
			SectionID:     "recent_evidence",
			Reason:        "recent evidence exceeds compact recovery window",
			Retention:     "retain latest evidence ids, states, summaries, and timestamps",
			SourceRefs:    contextEvidenceRefs(bundle.RecentEvidence),
			SuggestedMode: "summarize",
		})
	}
	if len(bundle.TaskProgress.Items) > 10 {
		ret = append(ret, projectioncontract.ContextCompressionCandidate{
			SectionID:     "task_progress",
			Reason:        "task progress contains many low-level items",
			Retention:     "retain milestones, blockers, recovery, and accepted result refs",
			SourceRefs:    bundle.TaskProgress.EvidenceRefs,
			SuggestedMode: "milestone_summary",
		})
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: context_evidence_data.go

func compactContextEvidenceData(item projectioncontract.RuntimeTimelineItem) map[string]any {
	data := map[string]any{}
	if item.Topic != "" {
		data["topic"] = item.Topic
	}
	if item.RunState != "" {
		data["runState"] = item.RunState
	}
	if item.StepState != "" {
		data["stepState"] = item.StepState
	}
	if item.Summary != "" {
		data["summary"] = item.Summary
	}
	if len(data) == 0 {
		return nil
	}
	return data
}

// source: context_evidence_refs.go

func lastContextEvidence(items []projectioncontract.ContextEvidence, limit int) []projectioncontract.ContextEvidence {
	if len(items) == 0 || limit <= 0 {
		return nil
	}
	start := len(items) - limit
	if start < 0 {
		start = 0
	}
	return append([]projectioncontract.ContextEvidence(nil), items[start:]...)
}

func contextEvidenceRefs(items []projectioncontract.ContextEvidence) []string {
	var refs []string
	for _, item := range items {
		refs = append(refs, item.EvidenceRefs...)
	}
	return compactUniqueStrings(refs)
}

// source: context_execution_section_state.go

// source: context_recent_evidence.go

func contextRecentEvidence(timeline []projectioncontract.RuntimeTimelineItem, limit int) []projectioncontract.ContextEvidence {
	if len(timeline) == 0 || limit <= 0 {
		return nil
	}
	start := len(timeline) - limit
	if start < 0 {
		start = 0
	}
	ret := make([]projectioncontract.ContextEvidence, 0, len(timeline)-start)
	for _, item := range timeline[start:] {
		ret = append(ret, contextEvidenceFromTimelineItem(item))
	}
	return ret
}

func contextEvidenceFromTimelineItem(item projectioncontract.RuntimeTimelineItem) projectioncontract.ContextEvidence {
	return projectioncontract.ContextEvidence{
		ID:         firstNonEmptyTimelineString(item.ID, item.Topic, item.StepID),
		Kind:       firstNonEmptyTimelineString(item.Source+"/"+item.Type, item.Source),
		State:      firstNonEmptyTimelineString(item.StepState, item.RunState),
		Summary:    item.Summary,
		OccurredAt: item.OccurredAt,
		EvidenceRefs: compactUniqueStrings([]string{
			item.ID,
			item.StepID,
			item.Topic,
		}),
		Data: compactContextEvidenceData(item),
	}
}

// source: context_recent_evidence_section.go

func contextRecentEvidenceSection(items []projectioncontract.ContextEvidence) projectioncontract.ContextSection {
	if len(items) == 0 {
		return projectioncontract.ContextSection{}
	}
	refs := make([]string, 0, len(items))
	for _, item := range items {
		refs = append(refs, item.EvidenceRefs...)
	}
	return projectioncontract.ContextSection{
		ID:           "recent_evidence",
		Kind:         "recent_evidence",
		Title:        "Recent evidence",
		Priority:     70,
		Summary:      "latest runtime timeline items retained for recovery",
		EvidenceRefs: compactUniqueStrings(refs),
		Data: map[string]any{
			"items": items,
		},
	}
}

// source: context_result_refs.go

func resultRefsFromTaskProgress(progress projectioncontract.TaskProgress) []string {
	var refs []string
	for _, item := range progress.Items {
		if item.Kind == "result" || item.Kind == "artifact" {
			refs = append(refs, item.ID)
			refs = append(refs, item.EvidenceRefs...)
		}
	}
	return compactUniqueStrings(refs)
}

// source: decision_view_projection.go

func projectDecisionView(item projectioncontract.Decision) projectioncontract.Decision {
	return projectioncontract.Decision{
		ID:                      item.ID,
		WorkspaceID:             item.WorkspaceID,
		RunID:                   item.RunID,
		StepID:                  item.StepID,
		Reason:                  item.Reason,
		DecisionKind:            item.DecisionKind,
		Question:                item.Question,
		Context:                 projectDecisionContextView(item.Context),
		FailureClass:            item.FailureClass,
		FailureSignature:        item.FailureSignature,
		AllowedRecoveryActions:  append([]string(nil), item.AllowedRecoveryActions...),
		ActionableSummary:       projectioncontract.CloneGovernanceActionableSummary(item.ActionableSummary),
		DefinitionClarification: projectioncontract.CloneDefinitionClarification(item.DefinitionClarification),
		State:                   item.State,
		ResolutionID:            item.ResolutionID,
		ResolutionType:          item.ResolutionType,
		ResolutionPayload:       projectDecisionPayloadView(item.ResolutionPayload),
		AutoGovernance:          item.AutoGovernance,
		ResolvedAt:              item.ResolvedAt,
		ResolvedBy:              item.ResolvedBy,
		CreatedAt:               item.CreatedAt,
		UpdatedAt:               item.UpdatedAt,
	}
}

// source: execution_section_summary.go

// source: llm_context_budget_summary.go

const llmContextBudgetRecentWindowSize = 10

type llmContextBudgetWindowSummary struct {
	traceTotal      int
	truncatedCount  int
	overBudgetCount int
	maxUtilization  float64
	avgUtilization  float64
	maxInputTokens  int
}

func llmContextBudgetUtilizationTrend(previous float64, recent float64) string {
	if previous <= 0 || recent <= 0 {
		return ""
	}
	delta := recent - previous
	switch {
	case delta > 0.05:
		return "increasing"
	case delta < -0.05:
		return "decreasing"
	default:
		return "stable"
	}
}

// source: llm_usage_cache_summary.go

func addLLMUsageCacheTokenMetrics(summary *projectioncontract.LLMUsageSummary, metrics llmUsageCacheMetrics) {
	if metrics.cacheReadKnown {
		summary.CacheReadKnownEntries++
	}
	if metrics.cacheWriteKnown {
		summary.CacheWriteKnownEntries++
	}
	summary.CacheReadTokens += metrics.cacheReadTokens
	summary.CacheWriteTokens += metrics.cacheWriteTokens
	summary.CacheCreationTokens += metrics.cacheCreationTokens
	summary.CacheableInputTokens += metrics.cacheableInputTokens
	summary.NonCacheableInputTokens += metrics.nonCacheableInputTokens
}

func addLLMUsageCacheEntryMetrics(summary *projectioncontract.LLMUsageSummary, metrics llmUsageCacheMetrics) {
	if metrics.cacheEstimatedEntry {
		summary.CacheEstimatedEntries++
	}
	if metrics.cacheProviderNativeEntry {
		summary.CacheProviderEntries++
	}
}

// source: llm_usage_event_filter.go

func isLLMUsageEventRecordForRun(item projectioncontract.EventRecord, runID string) bool {
	if item.Topic != llmevents.TopicLLMUsageRecorded {
		return false
	}
	return runID == "" || item.RunID == runID
}

// source: llm_usage_ratios.go

func applyLLMUsageSummaryRatios(summary *projectioncontract.LLMUsageSummary) {
	summary.NativeCache.HitRequestRatio = readModelRatio(summary.NativeCache.HitCalls, summary.NativeCache.MeasuredCalls)
	summary.NativeCache.CachedInputTokenRatio = readModelRatio(summary.NativeCache.CacheReadTokens, summary.NativeCache.MeasuredInputTokens)
	summary.CacheReadInputRatio = readModelRatio(summary.CacheReadTokens, summary.InputTokens)
	summary.CacheableInputRatio = readModelRatio(summary.CacheableInputTokens, summary.InputTokens)
	summary.NonCacheableInputRatio = readModelRatio(summary.NonCacheableInputTokens, summary.InputTokens)
	for idx := range summary.ProviderModelBreakdown {
		summary.ProviderModelBreakdown[idx].CacheReadInputRatio = readModelRatio(summary.ProviderModelBreakdown[idx].CacheReadTokens, summary.ProviderModelBreakdown[idx].InputTokens)
	}
}

func readModelRatio(part, total int) float64 {
	if total <= 0 || part <= 0 {
		return 0
	}
	return float64(part) / float64(total)
}

// source: llm_usage_summary.go

func summarizeLLMUsage(items []projectioncontract.LLMUsageTrace) projectioncontract.LLMUsageSummary {
	ret := projectioncontract.LLMUsageSummary{Availability: "partial", Scope: "run"}
	breakdownByKey := map[string]*projectioncontract.LLMUsageProviderModelBreakdown{}
	seen := map[string]struct{}{}
	for _, item := range items {
		if item.PhysicalCallID != "" || item.ID != "" {
			key := llmUsageTraceMergeKey(item)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
		}
		addLLMUsageTraceSummary(&ret, breakdownByKey, item)
	}
	ret.ProviderModelBreakdown = sortedLLMUsageProviderModelBreakdowns(breakdownByKey)
	applyLLMUsageSummaryRatios(&ret)
	return ret
}

// source: llm_usage_trace_merge_key.go

func llmUsageTraceMergeKey(item projectioncontract.LLMUsageTrace) string {
	if item.PhysicalCallID != "" {
		// Notification IDs may change on redelivery. A physical invocation is
		// counted once within its exact Workspace/Run/logical-request scope.
		return fmt.Sprintf("physical:%q/%q/%q/%q/%t", item.WorkspaceID, item.RunID, item.LogicalRequestID, item.PhysicalCallID, item.ProviderSubmitted)
	}
	return firstNonEmptyTimelineString(item.ID, item.StepID+"|"+item.OccurredAt)
}

// source: patch_view_projection.go

// source: progress_patch_validation_evidence_ids.go

// source: repair_attempt_count.go

// source: repair_structured_signals.go

// source: result_quality_summary_issues.go

func checkResultQualitySummaryFields(quality *projectioncontract.ResultQualityTrace, summary resultQualitySummaryFields) {
	if summary.goalOutcome == "" {
		appendResultQualityIssue(quality, "missing_goal_outcome", "error", "result is missing a concrete goal outcome summary", "populate summaryDetail.goalOutcome with the delivered outcome", summary.evidenceRefs...)
	}
	if summary.verificationSummary == "" {
		appendResultQualityIssue(quality, "missing_verification_summary", "error", "result is missing verification summary", "populate summaryDetail.verificationSummary with verification scope and conclusions", summary.evidenceRefs...)
	}
	if len(summary.evidenceRefs) == 0 {
		appendResultQualityIssue(quality, "missing_evidence_refs", "error", "result is missing evidence references", "attach validation, patch, tool call or artifact evidence refs")
	}
	if len(summary.knownLimitations) == 0 && len(summary.residualRisks) == 0 {
		appendResultQualityIssue(quality, "missing_risk_disclosure", "error", "result is missing known limitations and residual risks", "populate summaryDetail.knownLimitations or summaryDetail.residualRisks", summary.evidenceRefs...)
	}
	if len(summary.nextActions) == 0 {
		appendResultQualityIssue(quality, "missing_next_actions", "warning", "result is missing next actions", "populate summaryDetail.nextActions for follow-up guidance", summary.evidenceRefs...)
	}
}

// source: snapshot_step_references.go

// source: snapshot_terminal_step_candidates.go

// source: step_stream_timeline.go

// source: task_execution_steps.go

// source: task_node_clone.go

// source: timeline_event_filter.go

func timelineEvents(items []projectioncontract.RuntimeTimelineItem) []projectioncontract.RuntimeTimelineItem {
	ret := make([]projectioncontract.RuntimeTimelineItem, 0, len(items))
	for _, item := range items {
		if item.Source == "event" || item.Source == "persisted_event" {
			ret = append(ret, item)
		}
	}
	return ret
}

// source: timeline_step_checkpoint_source.go

// source: timeline_step_observed_source.go

// source: timeline_step_occurrence_sources.go

func timelineStepIDFromEventRecord(item projectioncontract.EventRecord) (string, bool) {
	if item.Topic != "/step/dispatched" && item.Topic != "/step/state/changed" && item.SubjectType != "step" {
		return "", false
	}
	stepID := item.StepID
	if stepID == "" && item.SubjectType == "step" {
		stepID = item.SubjectID
	}
	if stepID == "" {
		return "", false
	}
	return stepID, true
}

// source: used_capability_index.go

func runtimeCapabilityIndex(items []projectioncontract.RuntimeCapability) map[string]projectioncontract.RuntimeCapability {
	ret := map[string]projectioncontract.RuntimeCapability{}
	for _, item := range items {
		ret[item.ID] = item
	}
	return ret
}

func mergeUsedRuntimeCapability(current projectioncontract.RuntimeCapability, identity projectioncontract.RuntimeCapability, catalog map[string]projectioncontract.RuntimeCapability, selected map[string]projectioncontract.RuntimeCapability, toolCallID string, stepID string) projectioncontract.RuntimeCapability {
	item := current
	if item.ID == "" {
		if loaded, exists := catalog[identity.ID]; exists {
			item = loaded
		} else if selectedItem, exists := selected[identity.ID]; exists {
			item = selectedItem
		} else {
			item = identity
		}
	}
	item.UseCount++
	item.EvidenceRefs = compactUniqueStrings(append(item.EvidenceRefs, toolCallID, stepID))
	return item
}

// source: validation_view_projection.go

// source: workspace_artifact_continuation_merge.go

func mergeWorkspaceSnapshotArtifactContinuations(existing []projectioncontract.ArtifactContinuation, latest []projectioncontract.ArtifactContinuation) []projectioncontract.ArtifactContinuation {
	if len(existing) == 0 {
		return latest
	}
	if len(latest) == 0 {
		return existing
	}
	seen := make(map[string]int, len(existing)+len(latest))
	out := make([]projectioncontract.ArtifactContinuation, 0, len(existing)+len(latest))
	for _, item := range existing {
		seen[item.ID] = len(out)
		out = append(out, item)
	}
	for _, item := range latest {
		if idx, ok := seen[item.ID]; ok {
			out[idx] = item
			continue
		}
		seen[item.ID] = len(out)
		out = append(out, item)
	}
	return out
}

// source: workspace_llm_usage_merge.go

func mergeWorkspaceLLMUsageTraces(existing []projectioncontract.LLMUsageTrace, latest []projectioncontract.LLMUsageTrace) []projectioncontract.LLMUsageTrace {
	if len(existing) == 0 {
		return latest
	}
	if len(latest) == 0 {
		return existing
	}
	seen := make(map[string]int, len(existing)+len(latest))
	out := make([]projectioncontract.LLMUsageTrace, 0, len(existing)+len(latest))
	for _, item := range existing {
		key := llmUsageTraceMergeKey(item)
		seen[key] = len(out)
		out = append(out, item)
	}
	for _, item := range latest {
		key := llmUsageTraceMergeKey(item)
		if idx, ok := seen[key]; ok {
			out[idx] = item
			continue
		}
		seen[key] = len(out)
		out = append(out, item)
	}
	sortLLMUsageTraces(out)
	return out
}

// source: workspace_merge.go

// source: workspace_outcome_apply.go

func applyWorkspaceRunOutcome(ret *projectioncontract.WorkspaceDisplayOutcome, outcome projectioncontract.RunDisplayOutcome) {
	if ret == nil {
		return
	}
	ret.State = outcome.State
	ret.RunID = outcome.RunID
	ret.ResultID = outcome.ResultID
	ret.Accepted = outcome.Accepted
	ret.Terminal = outcome.Terminal
	ret.Summary = outcome.Summary
	ret.Reason = outcome.Reason
	ret.EvidenceRefs = outcome.EvidenceRefs
	ret.ArtifactRefs = outcome.ArtifactRefs
}
