package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: run_snapshot.go

func runSnapshotFromModels(input RunSnapshotModelInput) readmodelcore.RunSnapshotState {
	ret := baseRunSnapshotFromModels(input)
	applyRunSnapshotDerivedReadModels(&ret, input)
	applyRunSnapshotGovernanceProjection(&ret)
	return ret
}

// source: run_snapshot_derived_read_models.go

func applyRunSnapshotDerivedReadModels(ret *readmodelcore.RunSnapshotState, input RunSnapshotModelInput) {
	ret.GapBaseline = gapBaselineFromRunSnapshot(*ret)
	ret.AuthorityDiagnostics = authorityDiagnosticsFromRunSnapshot(*ret)
	capabilityCatalog := runtimeCapabilityCatalogFromItems(input.MCPCapabilities)
	ret.SelectedCapabilities = selectedRuntimeCapabilitiesFromRun(input.Run, capabilityCatalog)
	ret.UsedCapabilities = usedRuntimeCapabilities(*ret, input.Run, capabilityCatalog)
	ret.TaskProgress = mapLocalizedTaskProgress(*ret)
	applyRuntimeProgress(&ret.TaskProgress, input.Run)
	ret.TaskProgress = finalizeRunFormalProgress(ret.TaskProgress, *ret)
	ret.RepairLoop = ret.TaskProgress.RepairLoop
	ret.ClosureTraces = mapClosureTraces(*ret)
	ret.DoDEvidence = mapDoDEvidence(*ret)
	ret.ResultQuality = mapResultQuality(*ret)
	ret.ConvergenceStatus = mapConvergenceStatus(*ret)
}

// source: run_snapshot_input.go

type RunSnapshotModelInput struct {
	Workspace             *workspacemodel.Workspace
	Run                   *runmodel.Run
	Results               []*resultmodel.Result
	Artifacts             []*resultmodel.Artifact
	ArtifactContinuations []*orchestratormodel.ArtifactContinuation
	EventRecords          []*eventstreammodel.EventRecord
	LLMUsageEventRecords  []*eventstreammodel.EventRecord
	LLMUsageLoaded        bool
	LLMUsageLimited       bool
	MemoryRecallTraces    []*catalogmodel.MemoryRecallTrace
	Decisions             []projectioncontract.Decision
	SelectedTicket        *governancemodel.Ticket
	SelectedResolution    *governancemodel.Resolution
	Approvals             []projectioncontract.Approval
	SelectedApproval      *governancemodel.Approval
	MCPCapabilities       []*catalogmodel.Capability
}

// source: run_snapshot_base.go

func baseRunSnapshotFromModels(input RunSnapshotModelInput) readmodelcore.RunSnapshotState {
	ret := readmodelcore.RunSnapshotState{
		Workspace:             mapWorkspaceWithRunProjection(input.Workspace, input.Run),
		Run:                   runtimecore.MapRun(input.Run),
		LLMUsageTraces:        mapLLMUsageTracesFromEventRecords(mapEventRecords(input.LLMUsageEventRecords), string(input.Run.ID)),
		Results:               mapResults(input.Results),
		Artifacts:             mapArtifacts(input.Artifacts),
		ArtifactContinuations: mapArtifactContinuations(input.ArtifactContinuations),
		MemoryRecallTraces:    mapMemoryRecallTraces(input.MemoryRecallTraces),
		EventRecords:          mapProjectedEventRecords(input.EventRecords),
		Decisions:             input.Decisions,
		Approvals:             input.Approvals,
	}
	ret.LLMUsageSummary = summarizeQueriedLLMUsage(ret.LLMUsageTraces, len(input.LLMUsageEventRecords), input.LLMUsageLoaded, input.LLMUsageLimited, readmodelcore.DefaultLLMUsageEventRecordLimit, "run")
	ret.Acceptance = mapAcceptanceProjection(input.Run)
	ret.DisplayOutcome = mapRunOutcome(ret)
	return ret
}

// source: run_status_projection.go

func mapRunStatus(snapshot readmodelcore.RunSnapshotState) projectioncontract.RunStatus {
	ret := projectioncontract.RunStatus{
		ID:          snapshot.Run.ID,
		WorkspaceID: snapshot.Run.WorkspaceID,
		State:       snapshot.Run.State,
		StepCount:   runtimeAwareStepCount(snapshot),

		DecisionCount:      len(snapshot.Decisions),
		ApprovalCount:      len(snapshot.Approvals),
		BlockingTicketID:   snapshot.Run.BlockingTicketID,
		BlockingApprovalID: snapshot.Run.BlockingApprovalID,
		FailureReason:      snapshot.Run.FailureReason,
	}
	ret.ConvergenceStatus = mapConvergenceStatus(snapshot)
	ret.Acceptance = projectioncontract.CloneAcceptanceProjection(snapshot.Acceptance)
	return ret
}

func runtimeAwareStepCount(snapshot readmodelcore.RunSnapshotState) int {
	if snapshot.TaskProgress.Runtime == nil {
		return 0
	}
	// Candidate attempts are not steps; keep dispatch/operation units only.
	summary := snapshot.TaskProgress.Runtime
	count := summary.CompletedDispatchCount
	if summary.ActiveDispatchID != "" {
		count++
	}
	return count
}
