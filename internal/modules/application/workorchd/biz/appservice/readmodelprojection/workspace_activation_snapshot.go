package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/definitioncore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: workspace_activation_snapshot.go

func activationSnapshot(workspace *workspacemodel.Workspace, run *runmodel.Run, goal *workspacemodel.Goal, dod *workspacemodel.DoD) readmodelcore.WorkspaceSnapshotState {
	projectedWorkspace := mapWorkspaceWithRunProjection(workspace, run)
	if run == nil {
		return activationSnapshotWithoutRun(projectedWorkspace, goal, dod)
	}
	return activationSnapshotWithRun(projectedWorkspace, run, goal, dod)
}

// source: workspace_activation_definitions.go

func addActivationDefinitions(snapshot *readmodelcore.WorkspaceSnapshotState, goal *workspacemodel.Goal, dod *workspacemodel.DoD) {
	if snapshot == nil {
		return
	}
	if goal != nil {
		snapshot.Goals = []workorchdefinitioncontract.Goal{definitioncore.MapGoal(goal)}
	}
	if dod != nil {
		snapshot.DoDs = []workorchdefinitioncontract.DoD{definitioncore.MapDoD(dod)}
	}
}

// source: workspace_activation_snapshot_without_run.go

func activationSnapshotWithoutRun(projectedWorkspace appmodelcore.Workspace, goal *workspacemodel.Goal, dod *workspacemodel.DoD) readmodelcore.WorkspaceSnapshotState {
	ret := readmodelcore.WorkspaceSnapshotState{
		Workspace: projectedWorkspace,
	}
	applyActivationDefinitions(&ret, goal, dod)
	ret.DisplayOutcome = mapWorkspaceOutcome(ret)
	return ret
}

func applyActivationDefinitions(snapshot *readmodelcore.WorkspaceSnapshotState, goal *workspacemodel.Goal, dod *workspacemodel.DoD) {
	if goal != nil {
		addActivationDefinitions(snapshot, goal, dod)
	}
	if goal == nil && dod != nil {
		addActivationDefinitions(snapshot, goal, dod)
	}
}

// source: workspace_activation_snapshot_run.go

func activationSnapshotWithRun(projectedWorkspace appmodelcore.Workspace, run *runmodel.Run, goal *workspacemodel.Goal, dod *workspacemodel.DoD) readmodelcore.WorkspaceSnapshotState {
	runView := runtimecore.MapRun(run)
	runSnapshot := readmodelcore.RunSnapshotState{
		Workspace: projectedWorkspace,
		Run:       runView,
	}
	runSnapshot.TaskProgress = mapLocalizedTaskProgress(runSnapshot)
	applyRuntimeProgress(&runSnapshot.TaskProgress, run)
	runSnapshot.DisplayOutcome = mapRunOutcome(runSnapshot)

	ret := readmodelcore.WorkspaceSnapshotState{
		Workspace:      projectedWorkspace,
		Run:            &runView,
		DisplayOutcome: mapWorkspaceOutcome(readmodelcore.WorkspaceSnapshotState{Workspace: projectedWorkspace, Runs: []appmodelcore.Run{runView}, TaskProgress: runSnapshot.TaskProgress}),
		TaskProgress:   runSnapshot.TaskProgress,
		Runs:           []appmodelcore.Run{runView},
	}
	applyActivationDefinitions(&ret, goal, dod)
	return ret
}
