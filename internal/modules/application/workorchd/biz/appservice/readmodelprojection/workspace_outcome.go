package readmodelprojection

import (
	"strings"
	"time"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	resultcommon "github.com/muidea/workorch/internal/modules/blocks/result/pkg/common"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	workspacecontracts "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/contracts"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: workspace_outcome_run_index.go

func workspaceOutcomeRunsByID(runs []appmodelcore.Run) map[string]*appmodelcore.Run {
	ret := make(map[string]*appmodelcore.Run, len(runs))
	for idx := range runs {
		ret[runs[idx].ID] = &runs[idx]
	}
	return ret
}

// source: workspace_outcome_result_fallback.go

func workspaceOutcomeRunFromResultFallback(results []projectioncontract.Result, runsByID map[string]*appmodelcore.Run) *appmodelcore.Run {
	if result := latestTerminalWorkspaceResult(results, runsByID); result != nil {
		if run := runsByID[result.RunID]; run != nil {
			return run
		}
	}
	if result := primaryAcceptedResult(results, runsByID); result != nil {
		if run := runsByID[result.RunID]; run != nil {
			return run
		}
	}
	return nil
}

// source: workspace_run_terminal_result.go

func selectTerminalWorkspaceResultRun(workspace *workspacemodel.Workspace, candidates map[common.RunID]*runmodel.Run, results []*resultmodel.Result, latestEvent *eventstreammodel.EventRecord) *runmodel.Run {
	if workspace == nil {
		return nil
	}
	result, resultRun := selectTerminalResultRun(workspace.ID, candidates, results)
	if resultRun != nil && resultModelNotBeforeEvent(result, latestEvent) {
		return resultRun
	}
	return nil
}

// source: workspace_accepted_result_selection.go

func selectAcceptedResultRun(workspaceID common.WorkspaceID, runs map[common.RunID]*runmodel.Run, results []*resultmodel.Result) *runmodel.Run {
	var selected *resultmodel.Result
	for _, item := range results {
		if item == nil || item.WorkspaceID != workspaceID || item.State != common.ResultStateAccepted || item.RunID == "" {
			continue
		}
		run := runs[item.RunID]
		if run == nil || run.State != common.RunStateCompleted {
			continue
		}
		if selected == nil || resultProjectionTime(item) >= resultProjectionTime(selected) {
			selected = item
		}
	}
	if selected == nil {
		return nil
	}
	return runs[selected.RunID]
}

// source: workspace_result_time.go

func resultProjectionTime(item *resultmodel.Result) string {
	if item == nil {
		return ""
	}
	if item.UpdatedAt != "" {
		return item.UpdatedAt
	}
	return item.CreatedAt
}

func resultModelNotBeforeEvent(result *resultmodel.Result, event *eventstreammodel.EventRecord) bool {
	if result == nil || event == nil {
		return result != nil
	}
	resultAt := resultProjectionTime(result)
	eventAt := strings.TrimSpace(event.OccurredAt)
	if resultAt == "" || eventAt == "" {
		return resultAt >= eventAt
	}
	resultTime, resultErr := time.Parse(time.RFC3339Nano, resultAt)
	eventTime, eventErr := time.Parse(time.RFC3339Nano, eventAt)
	if resultErr == nil && eventErr == nil {
		return !resultTime.Before(eventTime)
	}
	return resultAt >= eventAt
}

// source: workspace_outcome_selection.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: workspace_outcome_event_selection.go

func latestWorkspaceRunForOutcome(snapshot readmodelcore.WorkspaceSnapshotState) *appmodelcore.Run {
	if len(snapshot.Runs) == 0 {
		return nil
	}
	runsByID := workspaceOutcomeRunsByID(snapshot.Runs)
	selectedEvent := latestWorkspaceOutcomeRunEvent(snapshot, runsByID)
	if selectedEvent != nil {
		if result := latestTerminalWorkspaceResult(snapshot.Results, runsByID); result != nil && resultNotBeforeEvent(*result, *selectedEvent) {
			if run := runsByID[result.RunID]; run != nil {
				return run
			}
		}
		return runsByID[selectedEvent.RunID]
	}
	if run := workspaceOutcomeRunFromResultFallback(snapshot.Results, runsByID); run != nil {
		return run
	}
	return &snapshot.Runs[len(snapshot.Runs)-1]
}

// source: workspace_outcome_selection.go

func selectWorkspaceOutcomeRun(snapshot readmodelcore.WorkspaceSnapshotState) *appmodelcore.Run {
	if snapshot.Workspace.ActiveRunID != "" {
		if activeRun := workspaceRunByID(snapshot, snapshot.Workspace.ActiveRunID); activeRun != nil && !isTerminalRunState(activeRun.State) {
			return activeRun
		}
	}
	if snapshot.Run != nil && !isTerminalRunState(snapshot.Run.State) {
		return snapshot.Run
	}
	selectedRun := latestWorkspaceRunForOutcome(snapshot)
	if selectedRun == nil && snapshot.TaskProgress.RunID != "" {
		selectedRun = workspaceRunByID(snapshot, snapshot.TaskProgress.RunID)
	}
	if selectedRun == nil && snapshot.Workspace.ActiveRunID != "" {
		selectedRun = workspaceRunByID(snapshot, snapshot.Workspace.ActiveRunID)
	}
	if selectedRun == nil && len(snapshot.Runs) > 0 {
		selectedRun = &snapshot.Runs[len(snapshot.Runs)-1]
	}
	return selectedRun
}

func workspaceRunByID(snapshot readmodelcore.WorkspaceSnapshotState, runID string) *appmodelcore.Run {
	for idx := range snapshot.Runs {
		if snapshot.Runs[idx].ID == runID {
			return &snapshot.Runs[idx]
		}
	}
	return nil
}

// source: workspace_result_selection.go

func selectTerminalResultRun(workspaceID common.WorkspaceID, runs map[common.RunID]*runmodel.Run, results []*resultmodel.Result) (*resultmodel.Result, *runmodel.Run) {
	var selected *resultmodel.Result
	for _, item := range results {
		if item == nil || item.WorkspaceID != workspaceID || item.RunID == "" {
			continue
		}
		switch item.State {
		case common.ResultStateAccepted, common.ResultStateRejected:
		default:
			continue
		}
		run := runs[item.RunID]
		if run == nil || !isTerminalOutcomeEligibleModelResult(item, run) {
			continue
		}
		if selected == nil || resultProjectionTime(item) >= resultProjectionTime(selected) {
			selected = item
		}
	}
	if selected == nil {
		return nil, nil
	}
	return selected, runs[selected.RunID]
}

func isTerminalOutcomeEligibleModelResult(item *resultmodel.Result, run *runmodel.Run) bool {
	if item == nil || run == nil || isIntermediateAcceptedModelEvidence(item) {
		return false
	}
	switch item.State {
	case common.ResultStateAccepted:
		return run.State == common.RunStateCompleted
	case common.ResultStateRejected:
		return isTerminalProjectionRunState(run.State) && run.State != common.RunStateSuperseded
	default:
		return false
	}
}

func isIntermediateAcceptedModelEvidence(item *resultmodel.Result) bool {
	if item == nil {
		return false
	}
	if strings.TrimSpace(item.SourceType) == resultcommon.SourceTypeAcceptanceSlice {
		return true
	}
	diagnostics := item.SummaryDetail.Diagnostics
	if value, _ := diagnostics.String("resultScope"); strings.TrimSpace(value) == resultcommon.SourceTypeAcceptanceSlice {
		return true
	}
	value, _ := diagnostics.String("finalCompletionGateState")
	return strings.TrimSpace(value) == "not_final_result"
}

// source: workspace_outcome_event_filter.go

func latestWorkspaceOutcomeRunEvent(snapshot readmodelcore.WorkspaceSnapshotState, runsByID map[string]*appmodelcore.Run) *projectioncontract.EventRecord {
	var selectedEvent *projectioncontract.EventRecord
	var selectedNonSuperseded *projectioncontract.EventRecord
	for idx := range snapshot.EventRecords {
		item := &snapshot.EventRecords[idx]
		if item.WorkspaceID != snapshot.Workspace.ID || item.RunID == "" {
			continue
		}
		run, ok := runsByID[item.RunID]
		if !ok {
			continue
		}
		switch item.Topic {
		case runevents.TopicRunCreated, runevents.TopicRunStateChanged:
		default:
			continue
		}
		if selectedEvent == nil || item.OccurredAt >= selectedEvent.OccurredAt {
			selectedEvent = item
		}
		if run != nil && run.State == string(common.RunStateSuperseded) {
			continue
		}
		if outcomeRunEventState(item) == common.RunStateSuperseded {
			continue
		}
		if selectedNonSuperseded == nil || item.OccurredAt >= selectedNonSuperseded.OccurredAt {
			selectedNonSuperseded = item
		}
	}
	if selectedNonSuperseded != nil {
		return selectedNonSuperseded
	}
	if hasNonSupersededOutcomeRun(runsByID) {
		return nil
	}
	return selectedEvent
}

func hasNonSupersededOutcomeRun(runsByID map[string]*appmodelcore.Run) bool {
	for _, item := range runsByID {
		if item == nil {
			continue
		}
		if item.State != string(common.RunStateSuperseded) {
			return true
		}
	}
	return false
}

func outcomeRunEventState(item *projectioncontract.EventRecord) common.RunState {
	if item == nil {
		return ""
	}
	for _, key := range []string{"state", "State"} {
		if value, ok := item.Payload.String(key); ok {
			return common.RunState(value)
		}
	}
	return ""
}

// source: workspace_outcome.go

func workspaceOutcomeRunMatchesCurrentDefinitions(snapshot readmodelcore.WorkspaceSnapshotState, run appmodelcore.Run) bool {
	goalID, dodID := latestWorkspaceDefinitionIDs(snapshot)
	if goalID != "" && strings.TrimSpace(run.GoalID) != goalID {
		return false
	}
	if dodID != "" && strings.TrimSpace(run.DoDID) != dodID {
		return false
	}
	definitionRevision := latestWorkspaceDefinitionRevision(snapshot)
	if definitionRevision != "" && strings.TrimSpace(run.DefinitionRevision) != definitionRevision {
		return false
	}
	return true
}

func latestWorkspaceDefinitionRevision(snapshot readmodelcore.WorkspaceSnapshotState) string {
	goalID, dodID := latestWorkspaceDefinitionIDs(snapshot)
	var goalRevision string
	for idx := range snapshot.Goals {
		if strings.TrimSpace(string(snapshot.Goals[idx].ID)) == goalID {
			goalRevision = strings.TrimSpace(snapshot.Goals[idx].DefinitionRevision)
		}
	}
	var dodRevision string
	for idx := range snapshot.DoDs {
		if strings.TrimSpace(string(snapshot.DoDs[idx].ID)) == dodID {
			dodRevision = strings.TrimSpace(snapshot.DoDs[idx].DefinitionRevision)
		}
	}
	return workspacecontracts.ExecutionDefinitionRevision(goalID, goalRevision, dodID, dodRevision)
}

func mapWorkspaceOutcome(snapshot readmodelcore.WorkspaceSnapshotState) projectioncontract.WorkspaceDisplayOutcome {
	ret := projectioncontract.WorkspaceDisplayOutcome{
		WorkspaceID:       snapshot.Workspace.ID,
		State:             snapshot.Workspace.State,
		RawWorkspaceState: snapshot.Workspace.State,
	}
	selectedRun := selectWorkspaceOutcomeRun(snapshot)
	if selectedRun != nil && workspaceOutcomeRunMatchesCurrentDefinitions(snapshot, *selectedRun) {
		applySelectedWorkspaceRunOutcome(&ret, snapshot, *selectedRun)
		return ret
	}
	if applyWorkspaceDefinitionsChangedOutcome(&ret, snapshot) {
		return ret
	}
	if selectedRun == nil {
		return ret
	}
	applySelectedWorkspaceRunOutcome(&ret, snapshot, *selectedRun)
	return ret
}

func applySelectedWorkspaceRunOutcome(ret *projectioncontract.WorkspaceDisplayOutcome, snapshot readmodelcore.WorkspaceSnapshotState, selectedRun appmodelcore.Run) {
	runSnapshot := readmodelcore.RunSnapshotState{
		Workspace: snapshot.Workspace,
		Run:       selectedRun,
		Results:   snapshot.Results,
		Artifacts: snapshot.Artifacts,
	}
	outcome := mapRunOutcome(runSnapshot)
	applyWorkspaceRunOutcome(ret, outcome)
}
