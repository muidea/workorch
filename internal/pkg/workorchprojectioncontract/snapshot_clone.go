package workorchprojectioncontract

import "github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"

func CloneWorkspaceSnapshot(item WorkspaceSnapshot) WorkspaceSnapshot {
	item.Workspace = CloneWorkspace(item.Workspace)
	item.ViewModel = CloneWorkspaceViewModel(item.ViewModel)
	item.Run = cloneRunProjectionPointer(item.Run)
	item.Result = cloneResultProjectionPointer(item.Result)
	item.DisplayOutcome = CloneWorkspaceDisplayOutcome(item.DisplayOutcome)
	item.ConsistencyDiagnostic = CloneConsistencyDiagnostic(item.ConsistencyDiagnostic)
	item.TaskProgress = CloneTaskProgress(item.TaskProgress)
	item.ConvergenceStatus = CloneConvergenceStatus(item.ConvergenceStatus)
	item.RunCommand = CloneRunCommandStatus(item.RunCommand)
	item.ContextBundle = CloneContextBundle(item.ContextBundle)
	item.CoverageSummary = cloneJSONMap(item.CoverageSummary)
	item.GapBaseline = CloneGapBaseline(item.GapBaseline)
	item.AuthorityDiagnostics = CloneGapDiagnostics(item.AuthorityDiagnostics)
	item.Acceptance = CloneAcceptanceProjection(item.Acceptance)
	item.MemoryRecallTraces = CloneMemoryRecallTraces(item.MemoryRecallTraces)
	item.Goals = workorchdefinitioncontract.CloneGoals(item.Goals)
	item.DoDs = workorchdefinitioncontract.CloneDoDs(item.DoDs)
	item.Runs = CloneRuns(item.Runs)
	item.Results = CloneResults(item.Results)
	item.Artifacts = CloneArtifacts(item.Artifacts)
	item.ArtifactContinuations = CloneArtifactContinuations(item.ArtifactContinuations)
	item.LLMUsageTraces = CloneLLMUsageTraces(item.LLMUsageTraces)
	item.LLMUsageSummary = CloneLLMUsageSummary(item.LLMUsageSummary)
	item.EventRecords = CloneEventRecords(item.EventRecords)
	item.Decisions = CloneDecisions(item.Decisions)
	item.Approvals = CloneApprovals(item.Approvals)
	return item
}

func CloneRunSnapshot(item RunSnapshot) RunSnapshot {
	item.Workspace = CloneWorkspace(item.Workspace)
	item.Run = CloneRun(item.Run)
	item.DisplayOutcome = cloneRunDisplayOutcome(item.DisplayOutcome)
	item.ConsistencyDiagnostic = CloneConsistencyDiagnostic(item.ConsistencyDiagnostic)
	item.TaskProgress = CloneTaskProgress(item.TaskProgress)
	item.RepairLoop = CloneRepairLoop(item.RepairLoop)
	item.ConvergenceStatus = CloneConvergenceStatus(item.ConvergenceStatus)
	item.Results = CloneResults(item.Results)
	item.ClosureTraces = cloneClosureTraces(item.ClosureTraces)
	item.DoDEvidence = cloneDoDEvidenceTraces(item.DoDEvidence)
	item.ResultQuality = cloneResultQualityTraces(item.ResultQuality)
	item.Artifacts = CloneArtifacts(item.Artifacts)
	item.ArtifactContinuations = CloneArtifactContinuations(item.ArtifactContinuations)
	item.LLMUsageTraces = CloneLLMUsageTraces(item.LLMUsageTraces)
	item.LLMUsageSummary = CloneLLMUsageSummary(item.LLMUsageSummary)
	item.CoverageWorkItems = cloneJSONMaps(item.CoverageWorkItems)
	item.CoverageWorkItemContext = cloneJSONMap(item.CoverageWorkItemContext)
	item.GapBaseline = CloneGapBaseline(item.GapBaseline)
	item.AuthorityDiagnostics = CloneGapDiagnostics(item.AuthorityDiagnostics)
	item.Acceptance = CloneAcceptanceProjection(item.Acceptance)
	item.MemoryRecallTraces = CloneMemoryRecallTraces(item.MemoryRecallTraces)
	item.SelectedCapabilities = cloneRuntimeCapabilities(item.SelectedCapabilities)
	item.UsedCapabilities = cloneRuntimeCapabilities(item.UsedCapabilities)
	item.EventRecords = CloneEventRecords(item.EventRecords)
	item.Decisions = CloneDecisions(item.Decisions)
	item.Approvals = CloneApprovals(item.Approvals)
	return item
}

func CloneRunObservability(item RunObservability) RunObservability {
	item.Run = CloneRun(item.Run)
	item.DisplayOutcome = cloneRunDisplayOutcome(item.DisplayOutcome)
	item.ConsistencyDiagnostic = CloneConsistencyDiagnostic(item.ConsistencyDiagnostic)
	item.TaskProgress = CloneTaskProgress(item.TaskProgress)
	item.RepairLoop = CloneRepairLoop(item.RepairLoop)
	item.Acceptance = CloneAcceptanceProjection(item.Acceptance)
	item.LLMUsageTraces = CloneLLMUsageTraces(item.LLMUsageTraces)
	item.LLMUsageSummary = CloneLLMUsageSummary(item.LLMUsageSummary)
	item.MemoryRecallTraces = CloneMemoryRecallTraces(item.MemoryRecallTraces)
	item.ClosureTraces = cloneClosureTraces(item.ClosureTraces)
	item.DoDEvidence = cloneDoDEvidenceTraces(item.DoDEvidence)
	item.ResultQuality = cloneResultQualityTraces(item.ResultQuality)
	item.SelectedCapabilities = cloneRuntimeCapabilities(item.SelectedCapabilities)
	item.UsedCapabilities = cloneRuntimeCapabilities(item.UsedCapabilities)
	item.Timeline = cloneRuntimeTimelineItems(item.Timeline)
	return item
}

func cloneRunProjectionPointer(item *Run) *Run {
	if item == nil {
		return nil
	}
	ret := CloneRun(*item)
	return &ret
}

func cloneResultProjectionPointer(item *Result) *Result {
	if item == nil {
		return nil
	}
	ret := CloneResult(*item)
	return &ret
}

func cloneRunDisplayOutcome(item RunDisplayOutcome) RunDisplayOutcome {
	item.EvidenceRefs = append([]string(nil), item.EvidenceRefs...)
	item.ArtifactRefs = append([]string(nil), item.ArtifactRefs...)
	return item
}

func cloneClosureTraces(items []ClosureTrace) []ClosureTrace {
	ret := append([]ClosureTrace(nil), items...)
	for i := range ret {
		ret[i].MissingDoDItems = cloneJSONMaps(items[i].MissingDoDItems)
		ret[i].EvidenceRefs = append([]string(nil), items[i].EvidenceRefs...)
	}
	return ret
}

func cloneDoDEvidenceTraces(items []DoDEvidenceTrace) []DoDEvidenceTrace {
	ret := append([]DoDEvidenceTrace(nil), items...)
	for i := range ret {
		ret[i].Items = append([]DoDEvidenceItem(nil), items[i].Items...)
		for j := range ret[i].Items {
			ret[i].Items[j].EvidenceRefs = append([]string(nil), items[i].Items[j].EvidenceRefs...)
			ret[i].Items[j].MissingEvidenceRefs = append([]string(nil), items[i].Items[j].MissingEvidenceRefs...)
		}
	}
	return ret
}

func cloneResultQualityTraces(items []ResultQualityTrace) []ResultQualityTrace {
	ret := append([]ResultQualityTrace(nil), items...)
	for i := range ret {
		ret[i].EvidenceRefs = append([]string(nil), items[i].EvidenceRefs...)
		ret[i].Issues = append([]ResultQualityIssue(nil), items[i].Issues...)
		for j := range ret[i].Issues {
			ret[i].Issues[j].EvidenceRefs = append([]string(nil), items[i].Issues[j].EvidenceRefs...)
		}
	}
	return ret
}

func cloneRuntimeCapabilities(items []RuntimeCapability) []RuntimeCapability {
	ret := append([]RuntimeCapability(nil), items...)
	for i := range ret {
		ret[i].Tags = append([]string(nil), items[i].Tags...)
		ret[i].EvidenceRefs = append([]string(nil), items[i].EvidenceRefs...)
	}
	return ret
}

func cloneRuntimeTimelineItems(items []RuntimeTimelineItem) []RuntimeTimelineItem {
	ret := append([]RuntimeTimelineItem(nil), items...)
	for i := range ret {
		ret[i].Data = cloneJSONMap(items[i].Data)
		ret[i].Output = cloneJSONMap(items[i].Output)
	}
	return ret
}

func (s WorkspaceSnapshot) Clone() WorkspaceSnapshot {
	return CloneWorkspaceSnapshot(s)
}
