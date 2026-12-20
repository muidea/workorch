package readmodelports

import (
	"context"
	"fmt"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelprojection"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: owner_reader_candidate_match.go

func (c OwnerReaderCandidates) Matches(owner OwnerReaders) bool {
	if !ownerReaderHubsReady(owner) {
		return false
	}
	return c.matchesDefinitionReaders(owner) &&
		c.matchesRuntimeReaders(owner) &&
		c.matchesGovernanceReaders(owner)
}

func ownerReaderHubsReady(owner OwnerReaders) bool {
	return owner.Workspaces.Hub != nil &&
		owner.Runs.Hub != nil &&
		owner.EventRecords.Hub != nil
}

func (c OwnerReaderCandidates) matchesDefinitionReaders(owner OwnerReaders) bool {
	workspaces, ok := c.Workspaces.(WorkspaceReader)
	if !ok || workspaces != owner.Workspaces {
		return false
	}
	goals, ok := c.Goals.(GoalReader)
	if !ok || goals != owner.Goals {
		return false
	}
	dods, ok := c.DoDs.(DoDReader)
	if !ok || dods != owner.DoDs {
		return false
	}
	capabilities, ok := c.MCPCapabilities.(MCPCapabilityReader)
	return ok && capabilities == owner.MCPCapabilities
}

func (c OwnerReaderCandidates) matchesRuntimeReaders(owner OwnerReaders) bool {
	runs, ok := c.Runs.(RunReader)
	if !ok || runs != owner.Runs {
		return false
	}
	results, ok := c.Results.(ResultReader)
	if !ok || results != owner.Results {
		return false
	}
	artifacts, ok := c.Artifacts.(ArtifactReader)
	if !ok || artifacts != owner.Artifacts {
		return false
	}
	continuations, ok := c.ArtifactContinuations.(ArtifactContinuationReader)
	if !ok || continuations != owner.ArtifactContinuations {
		return false
	}
	eventRecords, ok := c.EventRecords.(EventRecordReader)
	if !ok || eventRecords != owner.EventRecords {
		return false
	}
	memoryRecalls, ok := c.MemoryRecalls.(MemoryRecallTraceReader)
	if !ok || memoryRecalls != owner.MemoryRecalls {
		return false
	}
	traces, ok := c.AutoGovernanceTraces.(AutoGovernanceTraceReader)
	if !ok || traces != owner.AutoGovernanceTraces {
		return false
	}
	return true
}

// source: owner_reader_candidate_match_governance.go

func (c OwnerReaderCandidates) matchesGovernanceReaders(owner OwnerReaders) bool {
	tickets, ok := c.Tickets.(DecisionTicketReader)
	if !ok || tickets != owner.Tickets {
		return false
	}
	resolutions, ok := c.Resolutions.(DecisionResolutionReader)
	if !ok || resolutions != owner.Resolutions {
		return false
	}
	approvals, ok := c.Approvals.(ApprovalReader)
	return ok && approvals == owner.Approvals
}

// source: owner_reader_candidates.go

type OwnerReaderCandidates struct {
	Workspaces            readmodelcore.WorkspaceReader
	Goals                 readmodelcore.GoalReader
	DoDs                  readmodelcore.DoDReader
	Runs                  readmodelcore.RunReader
	Results               readmodelcore.ResultReader
	Artifacts             readmodelcore.ArtifactReader
	ArtifactContinuations readmodelcore.ArtifactContinuationReader
	EventRecords          readmodelcore.EventRecordReader
	MemoryRecalls         readmodelcore.MemoryRecallTraceReader
	MCPCapabilities       readmodelcore.MCPCapabilityReader
	AutoGovernanceTraces  readmodelcore.AutoGovernanceTraceReader
	Tickets               readmodelcore.DecisionTicketReader
	Resolutions           readmodelcore.DecisionResolutionReader
	Approvals             readmodelcore.ApprovalReader
}

func (c OwnerReaderCandidates) RunSnapshotReaders(owner OwnerReaders, published []eventstreamevents.EventRecordData) RunSnapshotReaders {
	if c.Matches(owner) {
		return owner.RunSnapshotReaders(published)
	}
	return RunSnapshotReaders{
		Workspaces:            c.Workspaces,
		Runs:                  c.Runs,
		Results:               c.Results,
		Artifacts:             c.Artifacts,
		ArtifactContinuations: c.ArtifactContinuations,
		EventRecords:          c.EventRecords,
		MemoryRecalls:         c.MemoryRecalls,
		Tickets:               c.Tickets,
		Resolutions:           c.Resolutions,
		Approvals:             c.Approvals,
		AutoGovernanceTraces:  c.AutoGovernanceTraces,
		MCPCapabilities:       c.MCPCapabilities,
		Published:             published,
	}
}

// source: owner_reader_status_candidates.go

func (c OwnerReaderCandidates) RunStatusReaders(owner OwnerReaders) RunStatusReaders {
	if c.Matches(owner) {
		return owner.RunStatusReaders()
	}
	return RunStatusReaders{
		Runs:      c.Runs,
		Tickets:   c.Tickets,
		Approvals: c.Approvals,
	}
}

// source: owner_reader_workspace_candidates.go

func (c OwnerReaderCandidates) WorkspaceSnapshotReaders(owner OwnerReaders, published []eventstreamevents.EventRecordData) WorkspaceSnapshotReaders {
	if c.Matches(owner) {
		return owner.WorkspaceSnapshotReaders(published)
	}
	return WorkspaceSnapshotReaders{
		Workspaces:            c.Workspaces,
		Goals:                 c.Goals,
		DoDs:                  c.DoDs,
		Runs:                  c.Runs,
		Results:               c.Results,
		Artifacts:             c.Artifacts,
		ArtifactContinuations: c.ArtifactContinuations,
		EventRecords:          c.EventRecords,
		Tickets:               c.Tickets,
		Resolutions:           c.Resolutions,
		Approvals:             c.Approvals,
		AutoGovernanceTraces:  c.AutoGovernanceTraces,
		RunSnapshotReaders:    c.RunSnapshotReaders(owner, published),
	}
}

// source: owner_readers_factory.go

func NewOwnerReaders(hub magicevent.Hub) (OwnerReaders, error) {
	if hub == nil {
		return OwnerReaders{}, common.ErrInvalidArgument
	}
	return OwnerReaders{
		Workspaces:            WorkspaceReader{Hub: hub},
		Goals:                 GoalReader{Hub: hub},
		DoDs:                  DoDReader{Hub: hub},
		Runs:                  RunReader{Hub: hub},
		Results:               ResultReader{Hub: hub},
		Artifacts:             ArtifactReader{Hub: hub},
		ArtifactContinuations: ArtifactContinuationReader{Hub: hub},
		EventRecords:          EventRecordReader{Hub: hub},
		MemoryRecalls:         MemoryRecallTraceReader{Hub: hub},
		MCPCapabilities:       MCPCapabilityReader{Hub: hub},
		AutoGovernanceTraces:  AutoGovernanceTraceReader{Hub: hub},
		Tickets:               DecisionTicketReader{Hub: hub},
		Resolutions:           DecisionResolutionReader{Hub: hub},
		Approvals:             ApprovalReader{Hub: hub},
	}, nil
}

// source: port_dto_mapper.go

func WorkspaceSnapshotProjection(snapshot readmodelcore.WorkspaceSnapshotState) projectioncontract.WorkspaceSnapshot {
	ret := projectioncontract.WorkspaceSnapshot{
		Workspace:               appmodelcore.ProjectWorkspace(snapshot.Workspace),
		ViewModel:               projectioncontract.CloneWorkspaceViewModel(snapshot.ViewModel),
		Step:                    projectioncontract.CloneStepView(snapshot.Step),
		DisplayOutcome:          projectioncontract.CloneWorkspaceDisplayOutcome(snapshot.DisplayOutcome),
		GovernanceDisplay:       snapshot.GovernanceDisplay,
		ConsistencyDiagnostic:   projectioncontract.CloneConsistencyDiagnostic(snapshot.ConsistencyDiagnostic),
		TaskProgress:            projectioncontract.CloneTaskProgress(snapshot.TaskProgress),
		RunHeartbeat:            snapshot.RunHeartbeat,
		ConvergenceStatus:       projectioncontract.CloneConvergenceStatus(snapshot.ConvergenceStatus),
		RunCommand:              projectioncontract.CloneRunCommandStatus(snapshot.RunCommand),
		ContextBundle:           projectioncontract.CloneContextBundle(snapshot.ContextBundle),
		CoverageSummary:         snapshot.CoverageSummary,
		GapBaseline:             projectioncontract.CloneGapBaseline(snapshot.GapBaseline),
		AuthorityDiagnostics:    projectioncontract.CloneGapDiagnostics(snapshot.AuthorityDiagnostics),
		Acceptance:              projectioncontract.CloneAcceptanceProjection(snapshot.Acceptance),
		TaskDecompositions:      projectioncontract.CloneTaskDecompositions(snapshot.TaskDecompositions),
		TaskPlans:               projectioncontract.CloneTaskPlans(snapshot.TaskPlans),
		ExecutionSections:       projectioncontract.CloneExecutionSections(snapshot.ExecutionSections),
		Goals:                   workorchdefinitioncontract.CloneGoals(snapshot.Goals),
		DoDs:                    workorchdefinitioncontract.CloneDoDs(snapshot.DoDs),
		Runs:                    appmodelcore.ProjectRuns(snapshot.Runs),
		Results:                 projectioncontract.CloneResults(snapshot.Results),
		Artifacts:               projectioncontract.CloneArtifacts(snapshot.Artifacts),
		ArtifactContinuations:   projectioncontract.CloneArtifactContinuations(snapshot.ArtifactContinuations),
		Patches:                 projectioncontract.ClonePatches(snapshot.Patches),
		MemoryRecallTraces:      projectioncontract.CloneMemoryRecallTraces(snapshot.MemoryRecallTraces),
		WebSources:              projectioncontract.CloneWebSourceTraces(snapshot.WebSources),
		LLMContextBudgets:       projectioncontract.CloneLLMContextBudgetTraces(snapshot.LLMContextBudgets),
		LLMContextBudgetSummary: snapshot.LLMContextBudgetSummary,
		LLMUsageTraces:          projectioncontract.CloneLLMUsageTraces(snapshot.LLMUsageTraces),
		LLMUsageSummary:         projectioncontract.CloneLLMUsageSummary(snapshot.LLMUsageSummary),
		EventRecords:            projectioncontract.CloneEventRecords(snapshot.EventRecords),
		Decisions:               projectioncontract.CloneDecisions(snapshot.Decisions),
		Approvals:               projectioncontract.CloneApprovals(snapshot.Approvals),
	}
	if snapshot.Run != nil {
		run := appmodelcore.ProjectRun(*snapshot.Run)
		ret.Run = &run
	}
	if snapshot.Result != nil {
		result := projectioncontract.CloneResult(*snapshot.Result)
		ret.Result = &result
	}
	return projectioncontract.CloneWorkspaceSnapshot(ret)
}

// source: port_runtime_view.go

// ProjectWorkspaceRuntimeView builds the internal RuntimeView from a snapshot.
func ProjectWorkspaceRuntimeView(snapshot readmodelcore.WorkspaceSnapshotState, activityLimit int, beforeCursor string) projectioncontract.WorkspaceRuntimeView {
	return readmodelprojection.WorkspaceProjection().RuntimeView(snapshot, activityLimit, beforeCursor)
}

// ProjectWorkspaceRuntimeViewWithActivity builds RuntimeView using store-owned activity.
func ProjectWorkspaceRuntimeViewWithActivity(snapshot readmodelcore.WorkspaceSnapshotState, storedActivity projectioncontract.WorkspaceActivityFeed, hasStoredActivity bool, activityLimit int, beforeCursor string) projectioncontract.WorkspaceRuntimeView {
	return readmodelprojection.WorkspaceProjection().RuntimeViewWithActivity(snapshot, storedActivity, hasStoredActivity, activityLimit, beforeCursor)
}

// source: load_task.go

func namedLoadTask(name string, fn func() error) func() error {
	return func() error {
		if fn == nil {
			return nil
		}
		if err := fn(); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}
}

// source: entrypoint_lists.go

func MemoryRecallTraces(ctx context.Context, reader readmodelcore.MemoryRecallTraceReader, query projectioncontract.MemoryRecallTraceQuery) ([]projectioncontract.MemoryRecallTrace, error) {
	items, err := reader.List(ctx, readmodelcore.MemoryRecallTraceOwnerQuery(query))
	if err != nil {
		return nil, err
	}
	return readmodelprojection.ActivityProjection().MemoryRecallTraces(items), nil
}

func EventRecords(ctx context.Context, reader readmodelcore.EventRecordReader, query projectioncontract.EventRecordQuery) ([]projectioncontract.EventRecord, error) {
	items, err := reader.List(ctx, readmodelcore.EventRecordOwnerQuery(query))
	if err != nil {
		return nil, err
	}
	return readmodelprojection.ActivityProjection().EventRecords(items), nil
}
