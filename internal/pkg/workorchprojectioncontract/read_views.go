package workorchprojectioncontract

import (
	"context"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// EventStreamReadView provides application/workorchd-only read-only detached
// clone access to Eventstream display queries. Cross-owner runtime/kernel code
// must never resolve or invoke this interface.
type EventStreamReadView interface {
	ListEvents(ctx context.Context, query EventRecordQuery) ([]Record, error)
	GetHighWatermarks(ctx context.Context, workspaceIDs []common.WorkspaceID) ([]WorkspaceHighWatermark, error)
}

// ResultReadView provides application/workorchd-only read-only detached clone
// access to Result and Artifact display queries.
type ResultReadView interface {
	GetResult(ctx context.Context, workspaceID common.WorkspaceID, resultID common.ResultID) (ResultRecord, error)
	ListResultsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]ResultRecord, error)
	ListResultsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]ResultRecord, error)
	ListArtifactsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]ArtifactRecord, error)
	ListArtifactsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]ArtifactRecord, error)
	ListArtifactsByResult(ctx context.Context, workspaceID common.WorkspaceID, resultID common.ResultID) ([]ArtifactRecord, error)
	ReadArtifactContent(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, uri string) (ArtifactContentRead, error)
}

// RunReadView provides application/workorchd-only read-only detached clone
// access to Run, Step, and RuntimeCheckpoint display queries.
type RunReadView interface {
	GetRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (RunRecord, error)
	ListRuns(ctx context.Context) ([]RunRecord, error)
	ListRunsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]RunRecord, error)
	GetStep(ctx context.Context, workspaceID common.WorkspaceID, stepID common.StepID) (StepRecord, error)
	ListStepsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]StepRecord, error)
	ListStepSummariesByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]StepRecord, error)
	GetRuntimeCheckpoint(ctx context.Context, workspaceID common.WorkspaceID, checkpointID common.CheckpointID) (RuntimeCheckpointRecord, error)
	ListCheckpointsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]RuntimeCheckpointRecord, error)
}

// CatalogReadView provides application/workorchd-only read-only detached clone
// access to Soul, Skill, MCP, Memory, and MemoryRecallTrace display queries.
type CatalogReadView interface {
	GetSoul(ctx context.Context, soulID common.SoulID) (SoulRecord, error)
	ListSouls(ctx context.Context) ([]SoulRecord, error)
	GetSkill(ctx context.Context, skillID common.SkillID) (SkillRecord, error)
	ListSkills(ctx context.Context) ([]SkillRecord, error)
	GetMCPServer(ctx context.Context, serverID common.MCPServerID) (MCPServerRecord, error)
	ListMCPServers(ctx context.Context) ([]MCPServerRecord, error)
	GetMCPCapability(ctx context.Context, capabilityID common.MCPCapabilityID) (MCPCapabilityRecord, error)
	ListMCPCapabilities(ctx context.Context) ([]MCPCapabilityRecord, error)
	ReadMCPSelectionSnapshot(ctx context.Context, serverIDs []string, capabilityIDs []string) (MCPSelectionSnapshot, error)
	GetMemory(ctx context.Context, workspaceID common.WorkspaceID, memoryID common.MemoryID) (MemoryItemRecord, error)
	ListMemoriesByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]MemoryItemRecord, error)
	ListMemoriesPageByWorkspace(ctx context.Context, workspaceID common.WorkspaceID, cursorAfterID common.MemoryID, limit int) (MemoryListPage, error)
	SearchMemories(ctx context.Context, query MemorySearchQuery) ([]MemoryItemRecord, error)
	ListMemoryRecallTraces(ctx context.Context, query MemoryRecallTraceQuery) ([]MemoryRecallTraceRecord, error)
}

// GovernanceReadView provides application/workorchd-only read-only detached
// clone access to Decision tickets, Resolutions, Approvals, and AutoGovernance
// traces for display/projection reads.
type GovernanceReadView interface {
	GetTicket(ctx context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (GovernanceTicketRecord, error)
	ListTickets(ctx context.Context) ([]GovernanceTicketRecord, error)
	ListTicketsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]GovernanceTicketRecord, error)
	ListTicketsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]GovernanceTicketRecord, error)
	GetResolution(ctx context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (GovernanceResolutionRecord, error)
	GetApproval(ctx context.Context, workspaceID common.WorkspaceID, approvalID common.ApprovalID) (ApprovalRecord, error)
	ListApprovals(ctx context.Context) ([]ApprovalRecord, error)
	ListApprovalsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]ApprovalRecord, error)
	ListApprovalsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]ApprovalRecord, error)
	ListAutoGovernanceTraces(ctx context.Context, query AutoGovernanceTraceQuery) ([]AutoGovernanceTraceRecord, error)
}

// OrchestratorReadView provides application/workorchd-only read-only detached
// clone access to Orchestrator evidence and validation output display queries.
type OrchestratorReadView interface {
	ListToolCallsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]ToolCallRecord, error)
	ListPatchesByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]PatchRecord, error)
	ListValidationResultsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]ValidationResultRecord, error)
	ListCoverageWorkItemsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]runtimecontract.CoverageWorkItem, error)
	ListArtifactContinuationsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]runtimecontract.ArtifactContinuation, error)
	ReadRuntimeValidationOutput(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, dispatchID, operationID, executionKey string, fence uint64, sourceReceiptHash, stageID, stream string, offset int64, maxBytes int) (RuntimeValidationOutputRecord, error)
}

// WorkspaceReadView provides application/workorchd-only read-only detached clone
// access to Workspace, Goal, DoD, Template, and restricted authoring/preparation
// diagnostic queries.
type WorkspaceReadView interface {
	GetWorkspace(ctx context.Context, workspaceID common.WorkspaceID) (WorkspaceRecord, error)
	ListWorkspaces(ctx context.Context, identityOnly bool) ([]WorkspaceRecord, error)
	GetGoal(ctx context.Context, workspaceID common.WorkspaceID, goalID common.GoalID) (GoalRecord, error)
	ListGoalsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]GoalRecord, error)
	GetDoD(ctx context.Context, workspaceID common.WorkspaceID, dodID common.DoDID) (DoDRecord, error)
	ListDoDsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]DoDRecord, error)
	GetTemplate(ctx context.Context, templateID string) (WorkspaceTemplateRecord, error)
	ListTemplates(ctx context.Context) ([]WorkspaceTemplateRecord, error)
	GetAuthoringDiagnostic(ctx context.Context, workspaceID common.WorkspaceID, permitID string) (workorchdefinitioncontract.DefinitionAuthoringDiagnosticView, error)
	GetPreparationDiagnostic(ctx context.Context, workspaceID common.WorkspaceID, diagnosticID string) (workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView, error)
	GetAuthoringSuccessAudit(ctx context.Context, workspaceID common.WorkspaceID, permitID string) (workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView, error)
}

// ApplicationReadView provides services/workorch local EventHub backend access
// to read-only application display/query projections without routing display reads
// over /cli/* EventHub topics.
type ApplicationReadView interface {
	GetWorkspace(ctx context.Context, workspaceID common.WorkspaceID) (Workspace, error)
	ListWorkspaces(ctx context.Context) ([]Workspace, error)
	GetWorkspaceSnapshot(ctx context.Context, workspaceID common.WorkspaceID) (WorkspaceSnapshot, error)
	ListGoals(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchdefinitioncontract.Goal, error)
	GetGoal(ctx context.Context, workspaceID common.WorkspaceID, goalID common.GoalID) (workorchdefinitioncontract.Goal, error)
	ListDoDs(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchdefinitioncontract.DoD, error)
	GetDoD(ctx context.Context, workspaceID common.WorkspaceID, dodID common.DoDID) (workorchdefinitioncontract.DoD, error)
	GetRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (Run, error)
	ListRuns(ctx context.Context, workspaceID common.WorkspaceID) ([]Run, error)
	GetRunStatus(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (RunStatus, error)
	ListDecisions(ctx context.Context, workspaceID common.WorkspaceID) ([]Decision, error)
	GetDecision(ctx context.Context, workspaceID common.WorkspaceID, ticketID common.TicketID) (Decision, error)
	ListApprovals(ctx context.Context, workspaceID common.WorkspaceID) ([]Approval, error)
	GetApproval(ctx context.Context, workspaceID common.WorkspaceID, approvalID common.ApprovalID) (Approval, error)
	GetSoul(ctx context.Context, soulID common.SoulID) (workorchdefinitioncontract.Soul, error)
	ListSouls(ctx context.Context) ([]workorchdefinitioncontract.Soul, error)
	GetSkill(ctx context.Context, skillID common.SkillID) (workorchdefinitioncontract.Skill, error)
	ListSkills(ctx context.Context) ([]workorchdefinitioncontract.Skill, error)
	GetMCPServer(ctx context.Context, serverID common.MCPServerID) (workorchdefinitioncontract.MCPServer, error)
	ListMCPServers(ctx context.Context) ([]workorchdefinitioncontract.MCPServer, error)
	ListMCPCapabilities(ctx context.Context) ([]workorchdefinitioncontract.MCPCapability, error)
	GetMemory(ctx context.Context, workspaceID common.WorkspaceID, memoryID common.MemoryID) (workorchdefinitioncontract.MemoryItem, error)
	ListMemories(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchdefinitioncontract.MemoryItem, error)
	SearchMemories(ctx context.Context, query MemorySearchQuery) ([]workorchdefinitioncontract.MemoryItem, error)
	GetTemplate(ctx context.Context, templateID string) (workorchdefinitioncontract.WorkspaceTemplate, error)
	ListTemplates(ctx context.Context) ([]workorchdefinitioncontract.WorkspaceTemplate, error)
	GetConfiguration(ctx context.Context) (ServiceConfiguration, error)
}

// DisplayReadViews aggregates every owner ReadView resolved by application/workorchd.
type DisplayReadViews struct {
	EventStream  EventStreamReadView
	Result       ResultReadView
	Run          RunReadView
	Catalog      CatalogReadView
	Governance   GovernanceReadView
	Orchestrator OrchestratorReadView
	Workspace    WorkspaceReadView
}
