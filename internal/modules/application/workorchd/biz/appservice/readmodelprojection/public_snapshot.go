package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// publicRunSnapshot projects application-private read-model state to the
// protocol DTO. Private workspace and run state never crosses this boundary.
func publicRunSnapshot(state readmodelcore.RunSnapshotState) projectioncontract.RunSnapshot {
	return projectioncontract.CloneRunSnapshot(projectioncontract.RunSnapshot{
		Workspace:               appmodelcore.ProjectWorkspace(state.Workspace),
		Run:                     appmodelcore.ProjectRun(state.Run),
		DisplayOutcome:          state.DisplayOutcome,
		GovernanceDisplay:       state.GovernanceDisplay,
		ConsistencyDiagnostic:   state.ConsistencyDiagnostic,
		TaskProgress:            state.TaskProgress,
		RepairLoop:              state.RepairLoop,
		ConvergenceStatus:       state.ConvergenceStatus,
		Results:                 state.Results,
		ClosureTraces:           state.ClosureTraces,
		DoDEvidence:             state.DoDEvidence,
		ResultQuality:           state.ResultQuality,
		Artifacts:               state.Artifacts,
		ArtifactContinuations:   state.ArtifactContinuations,
		LLMUsageTraces:          state.LLMUsageTraces,
		LLMUsageSummary:         state.LLMUsageSummary,
		CoverageWorkItems:       state.CoverageWorkItems,
		CoverageWorkItemContext: state.CoverageWorkItemContext,
		GapBaseline:             state.GapBaseline,
		AuthorityDiagnostics:    state.AuthorityDiagnostics,
		Acceptance:              state.Acceptance,
		MemoryRecallTraces:      state.MemoryRecallTraces,
		SelectedCapabilities:    state.SelectedCapabilities,
		UsedCapabilities:        state.UsedCapabilities,
		EventRecords:            state.EventRecords,
		Decisions:               state.Decisions,
		Approvals:               state.Approvals,
	})
}

// publicWorkspaceSnapshot projects application-private read-model state to
// the protocol DTO while preserving every public observation.
func publicWorkspaceSnapshot(state readmodelcore.WorkspaceSnapshotState) projectioncontract.WorkspaceSnapshot {
	ret := projectioncontract.WorkspaceSnapshot{
		Workspace:             appmodelcore.ProjectWorkspace(state.Workspace),
		ViewModel:             state.ViewModel,
		Result:                state.Result,
		DisplayOutcome:        state.DisplayOutcome,
		GovernanceDisplay:     state.GovernanceDisplay,
		ConsistencyDiagnostic: state.ConsistencyDiagnostic,
		TaskProgress:          state.TaskProgress,
		RunHeartbeat:          state.RunHeartbeat,
		ConvergenceStatus:     state.ConvergenceStatus,
		RunCommand:            state.RunCommand,
		ContextBundle:         state.ContextBundle,
		CoverageSummary:       state.CoverageSummary,
		GapBaseline:           state.GapBaseline,
		AuthorityDiagnostics:  state.AuthorityDiagnostics,
		Acceptance:            state.Acceptance,
		MemoryRecallTraces:    state.MemoryRecallTraces,
		Goals:                 state.Goals,
		DoDs:                  state.DoDs,
		Runs:                  appmodelcore.ProjectRuns(state.Runs),
		Results:               state.Results,
		Artifacts:             state.Artifacts,
		ArtifactContinuations: state.ArtifactContinuations,
		LLMUsageTraces:        state.LLMUsageTraces,
		LLMUsageSummary:       state.LLMUsageSummary,
		EventRecords:          state.EventRecords,
		Decisions:             state.Decisions,
		Approvals:             state.Approvals,
	}
	if state.Run != nil {
		run := appmodelcore.ProjectRun(*state.Run)
		ret.Run = &run
	}
	return projectioncontract.CloneWorkspaceSnapshot(ret)
}

func publicRunObservability(state readmodelcore.RunObservabilityState) projectioncontract.RunObservability {
	return projectioncontract.CloneRunObservability(projectioncontract.RunObservability{
		Run:                   appmodelcore.ProjectRun(state.Run),
		DisplayOutcome:        state.DisplayOutcome,
		GovernanceDisplay:     state.GovernanceDisplay,
		ConsistencyDiagnostic: state.ConsistencyDiagnostic,
		Progress:              state.Progress,
		TaskProgress:          state.TaskProgress,
		RepairLoop:            state.RepairLoop,
		Acceptance:            state.Acceptance,
		LLMUsageTraces:        state.LLMUsageTraces,
		LLMUsageSummary:       state.LLMUsageSummary,
		MemoryRecallTraces:    state.MemoryRecallTraces,
		ClosureTraces:         state.ClosureTraces,
		DoDEvidence:           state.DoDEvidence,
		ResultQuality:         state.ResultQuality,
		Evidence:              state.Evidence,
		SelectedCapabilities:  state.SelectedCapabilities,
		UsedCapabilities:      state.UsedCapabilities,
		Timeline:              state.Timeline,
	})
}

func publicWorkspaceExecutionActivation(state readmodelcore.WorkspaceExecutionActivationState) projectioncontract.WorkspaceExecutionActivation {
	return projectioncontract.WorkspaceExecutionActivation{
		Workspace: appmodelcore.ProjectWorkspace(state.Workspace),
		Run:       appmodelcore.ProjectRun(state.Run),
		Snapshot:  publicWorkspaceSnapshot(state.Snapshot),
	}
}
