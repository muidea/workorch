package readmodelports

import (
	"context"
	"errors"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelprojection"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: workspace_snapshot.go

func WorkspaceSnapshot(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	return workspaceSnapshot(ctx, readers, workspaceID, cachedRunSnapshot, workspaceSnapshotObservabilityLoadOptions())
}

func WorkspaceProjectionSnapshot(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	snapshot, err := workspaceSnapshot(ctx, readers, workspaceID, cachedRunSnapshot, workspaceSnapshotSummaryLoadOptions())
	if err != nil {
		return readmodelcore.WorkspaceSnapshotState{}, err
	}
	return readmodelprojection.WorkspaceProjection().Detail(snapshot), nil
}

func WorkspaceDetailSnapshot(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	return workspaceSnapshot(ctx, readers, workspaceID, cachedRunSnapshot, workspaceSnapshotDetailLoadOptions())
}

func WorkspaceSummarySnapshot(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	snapshot, err := workspaceSnapshot(ctx, readers, workspaceID, cachedRunSnapshot, workspaceSnapshotSummaryLoadOptions())
	if err != nil {
		return readmodelcore.WorkspaceSnapshotState{}, err
	}
	return readmodelprojection.WorkspaceProjection().Summary(snapshot), nil
}

func WorkspaceObservabilitySnapshot(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState) (readmodelcore.WorkspaceSnapshotState, error) {
	return workspaceSnapshot(ctx, readers, workspaceID, cachedRunSnapshot, workspaceSnapshotObservabilityLoadOptions())
}

func workspaceSnapshot(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState, options workspaceSnapshotLoadOptions) (readmodelcore.WorkspaceSnapshotState, error) {
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	models, err := loadWorkspaceSnapshotModels(ctx, readers, workspaceID, cachedRunSnapshot, options)
	if err != nil {
		return readmodelcore.WorkspaceSnapshotState{}, err
	}

	projectionRun := models.selectProjectionRun()
	if !options.includeProjectionRunSnapshot {
		projectionRun, err = hydrateProjectionRunRuntime(ctx, readers.Runs, projectionRun, models)
		if err != nil {
			return readmodelcore.WorkspaceSnapshotState{}, err
		}
	}
	ret := readmodelprojection.WorkspaceProjection().SnapshotFromModels(models.projectionInput(projectionRun))
	if projectionRun == nil {
		return ret, nil
	}
	if !options.includeProjectionRunSnapshot {
		return ret, nil
	}

	var selectedRunSnapshot readmodelcore.RunSnapshotState
	if cachedRunSnapshot != nil &&
		cachedRunSnapshot.Run.ID == string(projectionRun.ID) &&
		cachedRunSnapshot.Run.WorkspaceID == string(workspaceID) {
		selectedRunSnapshot = *cachedRunSnapshot
	} else {
		selectedRunSnapshot, err = runSnapshot(ctx, effectiveWorkspaceRunSnapshotReaders(readers), projectionRun.ID, options.projectionRunLoadMode, false)
		if err != nil {
			return readmodelcore.WorkspaceSnapshotState{}, err
		}
	}
	ret = readmodelprojection.WorkspaceProjection().SnapshotWithRunSnapshot(ret, &selectedRunSnapshot)
	if cachedRunSnapshot != nil &&
		cachedRunSnapshot.Run.WorkspaceID == string(workspaceID) &&
		cachedRunSnapshot.TaskProgress.WorkspaceID != "" {
		ret.TaskProgress = cachedRunSnapshot.TaskProgress
	}
	return ret, nil
}

func hydrateProjectionRunRuntime(ctx context.Context, runs readmodelcore.RunReader, projectionRun *runmodel.Run, models workspaceSnapshotModels) (*runmodel.Run, error) {
	if projectionRun == nil || projectionRun.RuntimeState != nil || runs == nil || !models.runHasRuntimeState(projectionRun.ID) {
		return projectionRun, nil
	}
	loaded, err := readmodelcore.GetRunFromReader(ctx, runs, projectionRun.ID)
	if err != nil {
		if errors.Is(err, common.ErrNotFound) {
			return projectionRun, nil
		}
		return nil, err
	}
	if loaded != nil {
		return loaded, nil
	}
	return projectionRun, nil
}

// source: workspace_snapshot_base_loading.go

func workspaceSnapshotBaseLoadTasks(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState, options workspaceSnapshotLoadOptions, models *workspaceSnapshotModels) []func() error {
	tasks := []func() error{
		namedLoadTask("workspaceSnapshot.runs", func() error {
			inventory, readErr := readers.Runs.ListCompactByWorkspaceID(ctx, workspaceID)
			models.RunInventory = inventory
			models.Runs = runmodel.InventoryListItems(inventory)
			return readErr
		}),
		namedLoadTask("workspaceSnapshot.results", func() error {
			var err error
			models.Results, err = readers.Results.ListByWorkspace(ctx, workspaceID)
			return err
		}),
		namedLoadTask("workspaceSnapshot.eventRecords", func() error {
			var err error
			models.EventRecords, err = readers.EventRecords.List(ctx, readmodelcore.WorkspaceEventRecordOwnerQuery(workspaceID, readmodelcore.DefaultEventRecordLimit))
			return err
		}),
	}
	if options.includeLLMUsagePayloads {
		tasks = append(tasks, namedLoadTask("workspaceSnapshot.llmUsageEventRecords", func() error {
			var err error
			models.LLMUsageEventRecords, err = readers.EventRecords.List(ctx, readmodelcore.WorkspaceLLMUsageEventRecordOwnerQuery(workspaceID, readmodelcore.DefaultLLMUsageEventRecordLimit))
			models.LLMUsageLoaded = err == nil
			models.LLMUsageLimited = len(models.LLMUsageEventRecords) >= readmodelcore.DefaultLLMUsageEventRecordLimit
			return err
		}))
	}
	tasks = append(tasks,
		namedLoadTask("workspaceSnapshot.artifacts", func() error {
			var err error
			models.Artifacts, err = readers.Artifacts.ListByWorkspace(ctx, workspaceID)
			return err
		}),
		namedLoadTask("workspaceSnapshot.tickets", func() error {
			var err error
			models.Tickets, err = readers.Tickets.ListByWorkspaceID(ctx, workspaceID)
			return err
		}),
		namedLoadTask("workspaceSnapshot.approvals", func() error {
			var err error
			models.ApprovalsRaw, err = readers.Approvals.ListByWorkspaceID(ctx, workspaceID)
			return err
		}),
	)
	tasks = appendWorkspaceSnapshotDefinitionLoadTasks(ctx, tasks, readers, workspaceID, models)
	tasks = append(tasks, loadWorkspaceSnapshotWorkspaceTask(ctx, readers, workspaceID, cachedRunSnapshot, models))
	return tasks
}

func loadWorkspaceSnapshotWorkspaceTask(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState, models *workspaceSnapshotModels) func() error {
	return namedLoadTask("workspaceSnapshot.workspace."+string(workspaceID), func() error {
		item, err := readers.Workspaces.Get(ctx, workspaceID)
		if err == nil {
			models.Workspace = item
			return nil
		}
		if errors.Is(err, common.ErrNotFound) {
			if cached := cachedWorkspaceModel(workspaceID, cachedRunSnapshot); cached != nil {
				models.Workspace = cached
				return nil
			}
		}
		return err
	})
}

func cachedWorkspaceModel(workspaceID common.WorkspaceID, snapshot *readmodelcore.RunSnapshotState) *workspacemodel.Workspace {
	if snapshot == nil || snapshot.Workspace.ID != string(workspaceID) {
		return nil
	}
	return &workspacemodel.Workspace{
		ID:                   common.WorkspaceID(snapshot.Workspace.ID),
		Title:                snapshot.Workspace.Title,
		Description:          snapshot.Workspace.Description,
		DeliverableDirectory: snapshot.Workspace.DeliverableDirectory,
		InternalDirectory:    snapshot.Workspace.InternalDirectory,
		State:                common.WorkspaceState(snapshot.Workspace.State),
		ActiveRunID:          common.RunID(snapshot.Workspace.ActiveRunID),
	}
}

func appendWorkspaceSnapshotDefinitionLoadTasks(ctx context.Context, tasks []func() error, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, models *workspaceSnapshotModels) []func() error {
	if readers.Goals != nil {
		tasks = append(tasks, namedLoadTask("workspaceSnapshot.goals", func() error {
			var err error
			models.Goals, err = readers.Goals.ListByWorkspaceID(ctx, workspaceID)
			return err
		}))
	}
	if readers.DoDs != nil {
		tasks = append(tasks, namedLoadTask("workspaceSnapshot.dods", func() error {
			var err error
			models.DoDs, err = readers.DoDs.ListByWorkspaceID(ctx, workspaceID)
			return err
		}))
	}
	return tasks
}

// source: workspace_snapshot_derived.go

func WorkspaceTaskProgress(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID) (projectioncontract.TaskProgress, error) {
	snapshot, err := WorkspaceSnapshot(ctx, readers, workspaceID, nil)
	if err != nil {
		return projectioncontract.TaskProgress{}, err
	}
	return readmodelprojection.WorkspaceProjection().SnapshotTaskProgress(snapshot), nil
}

func WorkspaceContextBundle(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID) (projectioncontract.ContextBundle, error) {
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	snapshot, err := WorkspaceSnapshot(ctx, readers, workspaceID, nil)
	if err != nil {
		return projectioncontract.ContextBundle{}, err
	}
	if snapshot.TaskProgress.RunID == "" {
		return readmodelprojection.ContextProjection().WorkspaceBundle(snapshot, nil), nil
	}
	runSnapshot, err := RunSnapshot(ctx, effectiveWorkspaceRunSnapshotReaders(readers), common.RunID(snapshot.TaskProgress.RunID))
	if err != nil {
		return projectioncontract.ContextBundle{}, err
	}
	return readmodelprojection.ContextProjection().WorkspaceBundle(snapshot, &runSnapshot), nil
}

func WorkspaceTaskDecompositions(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID) ([]projectioncontract.TaskDecomposition, error) {
	snapshot, err := WorkspaceSnapshot(ctx, readers, workspaceID, nil)
	if err != nil {
		return nil, err
	}
	if len(snapshot.TaskDecompositions) > 0 || snapshot.TaskProgress.RunID == "" {
		return readmodelprojection.WorkspaceProjection().TaskDecompositionsFromSnapshots(snapshot, nil), nil
	}
	runSnapshot, err := RunSnapshot(ctx, effectiveWorkspaceRunSnapshotReaders(readers), common.RunID(snapshot.TaskProgress.RunID))
	if err != nil {
		return nil, err
	}
	return readmodelprojection.WorkspaceProjection().TaskDecompositionsFromSnapshots(snapshot, &runSnapshot), nil
}

// source: workspace_snapshot_effective_readers.go

func effectiveWorkspaceRunSnapshotReaders(readers WorkspaceSnapshotReaders) RunSnapshotReaders {
	ret := readers.RunSnapshotReaders
	if ret.Workspaces == nil {
		ret.Workspaces = readers.Workspaces
	}
	if ret.Runs == nil {
		ret.Runs = readers.Runs
	}
	if ret.Results == nil {
		ret.Results = readers.Results
	}
	if ret.Artifacts == nil {
		ret.Artifacts = readers.Artifacts
	}
	if ret.ArtifactContinuations == nil {
		ret.ArtifactContinuations = readers.ArtifactContinuations
	}
	if ret.EventRecords == nil {
		ret.EventRecords = readers.EventRecords
	}
	if ret.Tickets == nil {
		ret.Tickets = readers.Tickets
	}
	if ret.Resolutions == nil {
		ret.Resolutions = readers.Resolutions
	}
	if ret.Approvals == nil {
		ret.Approvals = readers.Approvals
	}
	if ret.AutoGovernanceTraces == nil {
		ret.AutoGovernanceTraces = readers.AutoGovernanceTraces
	}
	return ret
}

// source: workspace_snapshot_load_mode.go

type workspaceSnapshotLoadMode string

const (
	workspaceSnapshotLoadSummary       workspaceSnapshotLoadMode = "summary"
	workspaceSnapshotLoadDetail        workspaceSnapshotLoadMode = "detail"
	workspaceSnapshotLoadObservability workspaceSnapshotLoadMode = "observability"
)

type workspaceSnapshotLoadOptions struct {
	mode                         workspaceSnapshotLoadMode
	includeLLMUsagePayloads      bool
	includeRunDerivedCollections bool
	includeProjectionRunSnapshot bool
	projectionRunLoadMode        runSnapshotLoadMode
}

func workspaceSnapshotObservabilityLoadOptions() workspaceSnapshotLoadOptions {
	return workspaceSnapshotLoadOptions{
		mode:                         workspaceSnapshotLoadObservability,
		includeLLMUsagePayloads:      true,
		includeRunDerivedCollections: true,
		includeProjectionRunSnapshot: true,
		projectionRunLoadMode:        runSnapshotLoadProjection,
	}
}

func workspaceSnapshotDetailLoadOptions() workspaceSnapshotLoadOptions {
	return workspaceSnapshotLoadOptions{
		mode:                         workspaceSnapshotLoadDetail,
		includeLLMUsagePayloads:      false,
		includeRunDerivedCollections: false,
		includeProjectionRunSnapshot: true,
		projectionRunLoadMode:        runSnapshotLoadViewCompact,
	}
}

func workspaceSnapshotSummaryLoadOptions() workspaceSnapshotLoadOptions {
	return workspaceSnapshotLoadOptions{
		mode:                         workspaceSnapshotLoadSummary,
		includeLLMUsagePayloads:      false,
		includeRunDerivedCollections: false,
		includeProjectionRunSnapshot: false,
		projectionRunLoadMode:        runSnapshotLoadViewCompact,
	}
}

// source: workspace_snapshot_loading.go

func loadWorkspaceSnapshotModels(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, cachedRunSnapshot *readmodelcore.RunSnapshotState, options workspaceSnapshotLoadOptions) (workspaceSnapshotModels, error) {
	var models workspaceSnapshotModels

	tasks := workspaceSnapshotBaseLoadTasks(ctx, readers, workspaceID, cachedRunSnapshot, options, &models)
	if err := readmodelcore.RunTasks(tasks...); err != nil {
		return workspaceSnapshotModels{}, err
	}
	projectionRun := models.selectProjectionRun()
	if err := models.loadRunDerivedItems(ctx, readers, workspaceID, projectionRun, options); err != nil {
		return workspaceSnapshotModels{}, err
	}
	decisions, err := DecisionsForWorkspaceItems(ctx, readers.Resolutions, readers.AutoGovernanceTraces, workspaceID, models.Tickets)
	if err != nil {
		return workspaceSnapshotModels{}, err
	}
	approvals, err := ApprovalsForWorkspaceItems(ctx, readers.AutoGovernanceTraces, workspaceID, models.ApprovalsRaw)
	if err != nil {
		return workspaceSnapshotModels{}, err
	}
	models.Decisions = decisions
	models.Approvals = approvals
	return models, nil
}

// source: workspace_snapshot_models.go

type workspaceSnapshotModels struct {
	Workspace             *workspacemodel.Workspace
	Runs                  []*runmodel.Run
	RunInventory          []runmodel.RunInventoryItem
	Goals                 []*workspacemodel.Goal
	DoDs                  []*workspacemodel.DoD
	Results               []*resultmodel.Result
	Artifacts             []*resultmodel.Artifact
	ArtifactContinuations []*orchestratormodel.ArtifactContinuation
	EventRecords          []*eventstreammodel.EventRecord
	LLMUsageEventRecords  []*eventstreammodel.EventRecord
	LLMUsageLoaded        bool
	LLMUsageLimited       bool
	Tickets               []*governancemodel.Ticket
	ApprovalsRaw          []*governancemodel.Approval
	Decisions             []projectioncontract.Decision
	Approvals             []projectioncontract.Approval
}

func (models workspaceSnapshotModels) selectProjectionRun() *runmodel.Run {
	return readmodelprojection.WorkspaceProjection().SelectProjectionRun(models.Workspace, models.Runs, models.Results, models.EventRecords)
}

func (models workspaceSnapshotModels) runHasRuntimeState(runID common.RunID) bool {
	if runID == "" {
		return false
	}
	for _, item := range models.RunInventory {
		if item.ID == runID {
			return item.HasRuntimeState
		}
	}
	return false
}

func (models workspaceSnapshotModels) projectionInput(projectionRun *runmodel.Run) readmodelprojection.WorkspaceSnapshotModelInput {
	return readmodelprojection.WorkspaceSnapshotModelInput{
		Workspace:             models.Workspace,
		ProjectionRun:         projectionRun,
		Runs:                  models.Runs,
		Goals:                 models.Goals,
		DoDs:                  models.DoDs,
		Results:               models.Results,
		Artifacts:             models.Artifacts,
		ArtifactContinuations: models.ArtifactContinuations,
		EventRecords:          models.EventRecords,
		LLMUsageEventRecords:  models.LLMUsageEventRecords,
		LLMUsageLoaded:        models.LLMUsageLoaded,
		LLMUsageLimited:       models.LLMUsageLimited,
		Decisions:             models.Decisions,
		Approvals:             models.Approvals,
	}
}

// source: workspace_snapshot_readers.go

type WorkspaceSnapshotReaders struct {
	Workspaces            readmodelcore.WorkspaceReader
	Goals                 readmodelcore.GoalReader
	DoDs                  readmodelcore.DoDReader
	Runs                  readmodelcore.RunReader
	Results               readmodelcore.ResultReader
	Artifacts             readmodelcore.ArtifactReader
	ArtifactContinuations readmodelcore.ArtifactContinuationReader
	EventRecords          readmodelcore.EventRecordReader
	Tickets               readmodelcore.DecisionTicketReader
	Resolutions           readmodelcore.DecisionResolutionReader
	Approvals             readmodelcore.ApprovalReader
	AutoGovernanceTraces  readmodelcore.AutoGovernanceTraceReader
	RunSnapshotReaders    RunSnapshotReaders
}

// source: workspace_snapshot_run_derived_loading.go

func (models *workspaceSnapshotModels) loadRunDerivedItems(ctx context.Context, readers WorkspaceSnapshotReaders, workspaceID common.WorkspaceID, projectionRun *runmodel.Run, options workspaceSnapshotLoadOptions) error {
	if !options.includeRunDerivedCollections {
		return nil
	}
	for _, runItem := range models.Runs {
		if runItem == nil || runItem.WorkspaceID != workspaceID {
			continue
		}
		if readers.ArtifactContinuations != nil {
			items, err := readers.ArtifactContinuations.ListByRun(ctx, runItem.ID)
			if err != nil {
				return err
			}
			models.ArtifactContinuations = append(models.ArtifactContinuations, items...)
		}
		if options.includeLLMUsagePayloads && readers.EventRecords != nil && projectionRun != nil && runItem.ID == projectionRun.ID {
			items, err := readers.EventRecords.List(ctx, readmodelcore.RunLLMUsageEventRecordOwnerQuery(runItem.ID, readmodelcore.DefaultLLMUsageEventRecordLimit))
			if err != nil {
				return err
			}
			models.LLMUsageLimited = models.LLMUsageLimited || len(items) >= readmodelcore.DefaultLLMUsageEventRecordLimit
			models.appendLLMUsageEventRecords(items...)
		}
	}
	return nil
}

func (models *workspaceSnapshotModels) appendLLMUsageEventRecords(items ...*eventstreammodel.EventRecord) {
	if models == nil || len(items) == 0 {
		return
	}
	seen := make(map[common.EventRecordID]struct{}, len(models.LLMUsageEventRecords)+len(items))
	for _, item := range models.LLMUsageEventRecords {
		if item == nil || item.ID == "" {
			continue
		}
		seen[item.ID] = struct{}{}
	}
	for _, item := range items {
		if item == nil || item.ID == "" {
			models.LLMUsageLimited = true
			continue
		}
		if _, ok := seen[item.ID]; ok {
			continue
		}
		models.LLMUsageEventRecords = append(models.LLMUsageEventRecords, item)
		seen[item.ID] = struct{}{}
	}
}
