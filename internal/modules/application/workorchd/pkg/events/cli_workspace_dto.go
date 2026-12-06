package events

import (
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/soulbinding"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type CLIWorkspaceViewModelInfo struct {
	WorkspaceID             common.WorkspaceID
	State                   string
	PromptMode              string
	Revision                int64
	StreamGeneration        string
	GlobalRevision          int64
	WorkspaceRevision       int64
	SourceEventRevision     int64
	ProjectedSourceRevision int64
	UpdatedAt               string
	RebuiltAt               string
	Degraded                bool
	StaleReason             string
	Error                   string
	FailedWorkspaceIds      []string
	DegradedSince           string
	Sections                []projectioncontract.WorkspaceViewModelSection
}

type CLIWorkspaceInfo struct {
	Revision             uint64
	ID                   common.WorkspaceID
	Title                string
	Description          string
	DeliverableDirectory string
	State                common.WorkspaceState
	ActiveRunID          common.RunID
	TemplateID           string
	ProfileID            string
	DefaultLLMSelection  *runtimecontract.ProviderInferenceSelection
	DefaultSoulID        common.SoulID
	SoulBindings         []soulbinding.Binding
	ContextHints         workorcheventpayload.Payload
	EvidencePolicies     []workorcheventpayload.Payload
	Projection           projectioncontract.ProjectionStatus
	ViewModel            CLIWorkspaceViewModelInfo
}

type CLIWorkspaceSnapshotInfo struct {
	Workspace               CLIWorkspaceInfo
	ViewModel               CLIWorkspaceViewModelInfo
	Projection              projectioncontract.ProjectionStatus
	Run                     *projectioncontract.Run
	Step                    *CLIStepViewInfo
	Result                  *projectioncontract.Result
	DisplayOutcome          projectioncontract.WorkspaceDisplayOutcome
	GovernanceDisplay       projectioncontract.GovernanceDisplay
	ConsistencyDiagnostic   *projectioncontract.ConsistencyDiagnostic
	TaskProgress            CLITaskProgressInfo
	RunHeartbeat            projectioncontract.RunHeartbeat
	ConvergenceStatus       *projectioncontract.ConvergenceStatus
	RunCommand              *projectioncontract.RunCommandStatus
	ContextBundle           workorcheventpayload.Payload
	CoverageSummary         workorcheventpayload.Payload
	GapBaseline             *CLIGapBaselineInfo
	AuthorityDiagnostics    []projectioncontract.GapDiagnostic
	Acceptance              projectioncontract.AcceptanceProjection
	TaskDecompositions      []CLITaskDecompositionInfo
	TaskPlans               []CLITaskPlanInfo
	ExecutionSections       []projectioncontract.ExecutionSection
	Goals                   []workorchdefinitioncontract.Goal
	DoDs                    []workorchdefinitioncontract.DoD
	Runs                    []projectioncontract.Run
	Results                 []projectioncontract.Result
	Artifacts               []CLIArtifactInfo
	ArtifactContinuations   []CLIArtifactContinuationInfo
	Patches                 []CLIPatchInfo
	MemoryRecallTraces      []CLIMemoryRecallTraceInfo
	WebSources              []projectioncontract.WebSourceTrace
	LLMContextBudgets       []projectioncontract.LLMContextBudgetTrace
	LLMContextBudgetSummary projectioncontract.LLMContextBudgetSummary
	LLMUsageTraces          []projectioncontract.LLMUsageTrace
	LLMUsageSummary         projectioncontract.LLMUsageSummary
	EventRecords            []projectioncontract.EventRecord
	Decisions               []projectioncontract.Decision
	Approvals               []projectioncontract.Approval
}

type CLIWorkspaceRuntimeViewInfo struct {
	WorkspaceID           common.WorkspaceID
	ActiveRunID           common.RunID
	DisplayRunID          common.RunID
	Projection            projectioncontract.ProjectionStatus
	Revision              projectioncontract.WorkspaceRefreshRevision
	PromptMode            string
	RunState              common.RunState
	TaskProgress          CLITaskProgressInfo
	RunHeartbeat          projectioncontract.RunHeartbeat
	ConvergenceStatus     *projectioncontract.ConvergenceStatus
	Acceptance            projectioncontract.AcceptanceProjection
	RunCommand            *projectioncontract.RunCommandStatus
	BlockingDecision      *projectioncontract.Decision
	BlockingApproval      *projectioncontract.Approval
	DisplayOutcome        projectioncontract.WorkspaceDisplayOutcome
	GovernanceDisplay     projectioncontract.GovernanceDisplay
	ConsistencyDiagnostic *projectioncontract.ConsistencyDiagnostic
	Activity              projectioncontract.WorkspaceActivityFeed
}

// CLIMemoryRecallTraceInfo is the map-free EventHub representation of the
// process-facing trace DTO. TypeQuota is a stable entry list at this boundary.
type CLIMemoryRecallTraceInfo struct {
	ID                     common.MemoryRecallTraceID
	WorkspaceID            common.WorkspaceID
	RunID                  common.RunID
	StepID                 common.StepID
	GraphNodeID            string
	Stage                  string
	Source                 string
	Policy                 string
	Status                 string
	ProviderID             string
	ModelID                string
	Operation              string
	QueryTextPreview       string
	QueryTextSha256        string
	MinScore               float64
	Limit                  int
	EmbeddingModel         string
	VectorDimension        int
	RefreshSource          string
	SelectionPolicyVersion string
	CandidateMemoryIDs     []common.MemoryID
	SelectedMemoryIDs      []common.MemoryID
	ExcludedMemoryIDs      []common.MemoryID
	TypeQuota              []workorchgovernancecontract.TypeQuotaEntry
	SelectionScores        []workorchgovernancecontract.RecallSelectionScore
	RetrievedMemoryIDs     []common.MemoryID
	RetrievedMemoryHits    []workorchgovernancecontract.RecallHit
	ContextBudget          workorchgovernancecontract.RecallContextBudget
	SemanticRecall         *workorchgovernancecontract.RecallSelectionEvidence
	FallbackFrom           string
	Reason                 string
	OccurredAt             string
	EvidenceRef            string
}

type CLITemplateInfo struct {
	ID               string
	Name             string
	Description      string
	GoalText         string
	DoDItems         []string
	DefaultSoulID    common.SoulID
	SoulBindings     []soulbinding.Binding
	ContextHints     workorcheventpayload.Payload
	EvidencePolicies []workorcheventpayload.Payload
}
