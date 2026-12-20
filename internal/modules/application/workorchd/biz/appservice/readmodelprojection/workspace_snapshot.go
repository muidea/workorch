package readmodelprojection

import (
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/definitioncore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspacecore"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: workspace_view_projection.go

func mapWorkspaceWithRunProjection(workspace *workspacemodel.Workspace, run *runmodel.Run) appmodelcore.Workspace {
	// Run is accepted only to keep the existing pure projector signature. The
	// Workspace owner model is the sole source of Workspace state/activeRun.
	// Governance correlation belongs to GovernanceDisplay and never rewrites it.
	_ = run
	return workspacecore.MapWorkspace(workspace)
}

// source: workspace_snapshot_runs.go

func mapWorkspaceSnapshotRuns(workspace *workspacemodel.Workspace, runs []*runmodel.Run) []appmodelcore.Run {
	ret := make([]appmodelcore.Run, 0, len(runs))
	for _, item := range runs {
		if item == nil {
			continue
		}
		if workspace != nil && item.WorkspaceID != workspace.ID {
			continue
		}
		ret = append(ret, runtimecore.MapRun(item))
	}
	return ret
}

// source: workspace_run_event_filter.go

func isSelectableWorkspaceRunEvent(workspaceID common.WorkspaceID, runs map[common.RunID]*runmodel.Run, item *eventstreammodel.EventRecord) bool {
	if item == nil || item.WorkspaceID != workspaceID || item.RunID == "" {
		return false
	}
	if _, ok := runs[item.RunID]; !ok {
		return false
	}
	switch item.Topic {
	case runevents.TopicRunCreated, runevents.TopicRunStateChanged:
		return true
	default:
		return false
	}
}

// source: workspace_snapshot_input.go

type WorkspaceSnapshotModelInput struct {
	Workspace             *workspacemodel.Workspace
	ProjectionRun         *runmodel.Run
	Runs                  []*runmodel.Run
	Goals                 []*workspacemodel.Goal
	DoDs                  []*workspacemodel.DoD
	Results               []*resultmodel.Result
	Artifacts             []*resultmodel.Artifact
	ArtifactContinuations []*orchestratormodel.ArtifactContinuation
	EventRecords          []*eventstreammodel.EventRecord
	LLMUsageEventRecords  []*eventstreammodel.EventRecord
	LLMUsageLoaded        bool
	LLMUsageLimited       bool
	Decisions             []projectioncontract.Decision
	Approvals             []projectioncontract.Approval
}

// source: workspace_run_candidates.go

type workspaceProjectionRunCandidatesResult struct {
	byID   map[common.RunID]*runmodel.Run
	active *runmodel.Run
	latest *runmodel.Run
}

func workspaceProjectionRunCandidates(workspace *workspacemodel.Workspace, runs []*runmodel.Run) workspaceProjectionRunCandidatesResult {
	ret := workspaceProjectionRunCandidatesResult{
		byID: make(map[common.RunID]*runmodel.Run, len(runs)),
	}
	for _, item := range runs {
		if item == nil || item.WorkspaceID != workspace.ID {
			continue
		}
		ret.byID[item.ID] = item
		if workspace.ActiveRunID != "" && item.ID == workspace.ActiveRunID {
			ret.active = item
		}
		if ret.latest == nil || string(item.ID) > string(ret.latest.ID) {
			ret.latest = item
		}
	}
	return ret
}

// source: workspace_run_selection.go

func selectWorkspaceProjectionRun(workspace *workspacemodel.Workspace, runs []*runmodel.Run, results []*resultmodel.Result, eventRecords []*eventstreammodel.EventRecord) *runmodel.Run {
	if workspace == nil || len(runs) == 0 {
		return nil
	}
	candidates := workspaceProjectionRunCandidates(workspace, runs)
	if candidates.active != nil && !isTerminalProjectionRunState(candidates.active.State) {
		return candidates.active
	}
	latestEvent := selectLatestRunEvent(workspace.ID, candidates.byID, eventRecords)
	if resultRun := selectTerminalWorkspaceResultRun(workspace, candidates.byID, results, latestEvent); resultRun != nil {
		return resultRun
	}
	if latestEvent != nil {
		return candidates.byID[latestEvent.RunID]
	}
	if resultRun := selectAcceptedResultRun(workspace.ID, candidates.byID, results); resultRun != nil {
		return resultRun
	}
	if candidates.active != nil {
		return candidates.active
	}
	if workspace.State == common.WorkspaceStateActive && strings.TrimSpace(string(workspace.ActiveRunID)) == "" {
		return nil
	}
	return candidates.latest
}

// source: workspace_run_events.go

func selectLatestRunByEvent(workspaceID common.WorkspaceID, runs map[common.RunID]*runmodel.Run, eventRecords []*eventstreammodel.EventRecord) *runmodel.Run {
	selected := selectLatestRunEvent(workspaceID, runs, eventRecords)
	if selected == nil {
		return nil
	}
	return runs[selected.RunID]
}

func selectLatestRunEvent(workspaceID common.WorkspaceID, runs map[common.RunID]*runmodel.Run, eventRecords []*eventstreammodel.EventRecord) *eventstreammodel.EventRecord {
	var selected *eventstreammodel.EventRecord
	var selectedNonSuperseded *eventstreammodel.EventRecord
	for _, item := range eventRecords {
		if !isSelectableWorkspaceRunEvent(workspaceID, runs, item) {
			continue
		}
		if selected == nil || item.OccurredAt >= selected.OccurredAt {
			selected = item
		}
		run := runs[item.RunID]
		if run != nil && run.State == common.RunStateSuperseded {
			continue
		}
		if runEventState(item) == common.RunStateSuperseded {
			continue
		}
		if selectedNonSuperseded == nil || item.OccurredAt >= selectedNonSuperseded.OccurredAt {
			selectedNonSuperseded = item
		}
	}
	if selectedNonSuperseded != nil {
		return selectedNonSuperseded
	}
	if hasNonSupersededRun(runs) {
		return nil
	}
	if selected == nil {
		return nil
	}
	return selected
}

func hasNonSupersededRun(runs map[common.RunID]*runmodel.Run) bool {
	for _, item := range runs {
		if item == nil {
			continue
		}
		if item.State != common.RunStateSuperseded {
			return true
		}
	}
	return false
}

func runEventState(item *eventstreammodel.EventRecord) common.RunState {
	if item == nil || len(item.Payload.Fields) == 0 {
		return ""
	}
	for _, key := range []string{"state", "State"} {
		if value, ok := item.Payload.String(key); ok {
			return common.RunState(value)
		}
	}
	return ""
}

// source: workspace_snapshot.go

func workspaceSnapshotFromModels(input WorkspaceSnapshotModelInput) readmodelcore.WorkspaceSnapshotState {
	ret := readmodelcore.WorkspaceSnapshotState{
		Workspace:             mapWorkspaceWithRunProjection(input.Workspace, input.ProjectionRun),
		Goals:                 definitioncore.MapGoals(input.Goals),
		DoDs:                  definitioncore.MapDoDs(input.DoDs),
		Runs:                  mapWorkspaceSnapshotRuns(input.Workspace, input.Runs),
		Results:               mapResults(input.Results),
		Artifacts:             mapArtifacts(input.Artifacts),
		ArtifactContinuations: mapArtifactContinuations(input.ArtifactContinuations),
		EventRecords:          mapProjectedEventRecords(input.EventRecords),
		Decisions:             input.Decisions,
		Approvals:             input.Approvals,
	}
	if input.ProjectionRun != nil {
		run := runtimecore.MapRun(input.ProjectionRun)
		ret.Run = &run
	}
	ret.LLMUsageTraces = mapLLMUsageTracesFromEventRecords(mapEventRecords(input.LLMUsageEventRecords), "")
	ret.LLMContextBudgetSummary = summarizeLLMContextBudgets(ret.LLMContextBudgets)
	ret.LLMUsageSummary = summarizeQueriedLLMUsage(ret.LLMUsageTraces, len(input.LLMUsageEventRecords), input.LLMUsageLoaded, input.LLMUsageLimited, readmodelcore.DefaultLLMUsageEventRecordLimit, "workspace")
	ret.Acceptance = mapAcceptanceProjection(input.ProjectionRun)
	ret.TaskProgress = mapLocalizedWorkspaceTaskProgress(ret)
	applyRuntimeProgress(&ret.TaskProgress, input.ProjectionRun)
	ret.TaskProgress = finalizeWorkspaceFormalProgress(ret.TaskProgress, ret)
	ret.DisplayOutcome = mapWorkspaceOutcome(ret)
	ret.Result = workspaceSnapshotResultByID(ret.Results, ret.DisplayOutcome.ResultID)
	ret.RunHeartbeat = mapRunHeartbeat(ret)
	ret.ConvergenceStatus = mapWorkspaceConvergenceStatus(ret)
	ret = normalizeWorkspaceGovernanceProjection(ret)
	ret = workspaceSnapshotWithContextBundle(ret)
	return ret
}

func workspaceSnapshotResultByID(items []projectioncontract.Result, resultID string) *projectioncontract.Result {
	if resultID == "" {
		return nil
	}
	for idx := range items {
		if items[idx].ID == resultID {
			ret := items[idx]
			return &ret
		}
	}
	return nil
}
