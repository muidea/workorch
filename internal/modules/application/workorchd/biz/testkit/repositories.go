package testkit

import (
	"path/filepath"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/bootstrap"
	"github.com/muidea/workorch/internal/pkg/repository"
	fileRepo "github.com/muidea/workorch/internal/pkg/repository/file"
	memory "github.com/muidea/workorch/internal/pkg/repository/memory"
	"github.com/muidea/workorch/internal/pkg/workorchrepo"
)

// RepositoryExports is a test-only repository fixture surface. Production
// application exports intentionally do not expose owner repositories.
type RepositoryExports struct {
	Souls                 repository.SoulRepository
	WorkspaceTemplates    repository.WorkspaceTemplateRepository
	MemoryItems           repository.MemoryItemRepository
	MemoryRecallTraces    repository.MemoryRecallTraceRepository
	MemoryOwner           repository.MemoryOwnerRepositories
	AutoGovernanceTraces  repository.AutoGovernanceTraceRepository
	Skills                repository.SkillRepository
	MCPRegistry           repository.MCPRegistryRepository
	Results               repository.ResultRepository
	Artifacts             repository.ArtifactRepository
	ResultOwner           repository.ResultOwnerRepositories
	EventRecords          repository.EventRecordRepository
	EventStreamOwner      repository.EventStreamOwnerRepositories
	Workspaces            repository.WorkspaceRepository
	WorkspaceCleaner      repository.WorkspaceDeletionMaterialCleaner
	Goals                 repository.GoalRepository
	DoDs                  repository.DoDRepository
	WorkspaceOwner        repository.WorkspaceOwnerRepositories
	RunOwner              repository.RunOwnerRepositories
	Runs                  repository.RunRepository
	EvidenceRecords       repository.EvidenceRecordRepository
	ArtifactContinuations repository.ArtifactContinuationRepository
	OrchestratorEvidence  repository.OrchestratorEvidenceOwnerRepositories
	Tickets               repository.DecisionTicketRepository
	Resolutions           repository.DecisionResolutionRepository
	DecisionOwner         repository.DecisionOwnerRepositories
	Approvals             repository.ApprovalRepository
	ApprovalOwner         repository.ApprovalOwnerRepositories
}

type Exports struct {
	Repositories   RepositoryExports
	Infrastructure bootstrap.InfrastructureExports
}

type sessionExports interface {
	Exports() (bootstrap.Exports, error)
}

func RuntimeExports(runtime *bootstrap.Runtime) Exports {
	if runtime == nil {
		return Exports{}
	}
	return exportsWithRepositories(runtime.Exports())
}

// OpenRepositories returns test-only repository fixtures for direct seed and
// verification without starting owner module lifecycles.
func OpenRepositories(backend string, dataRoot string) RepositoryExports {
	return buildRepositories(backend, dataRoot)
}

func SessionExports(session sessionExports) (Exports, error) {
	if session == nil {
		return Exports{}, nil
	}
	exports, err := session.Exports()
	if err != nil {
		return Exports{}, err
	}
	return exportsWithRepositories(exports), nil
}

func exportsWithRepositories(exports bootstrap.Exports) Exports {
	repositories := RepositoryExports{}
	if provider, ok := exports.Infrastructure.CommandHub.(interface{ testRepositories() RepositoryExports }); ok {
		repositories = provider.testRepositories()
	}
	return Exports{
		Repositories:   repositories,
		Infrastructure: exports.Infrastructure,
	}
}

func buildRepositories(backend string, dataRoot string) RepositoryExports {
	backend = workorchrepo.NormalizeRepositoryBackend(backend)
	switch backend {
	case "memory":
		workspaceOwner := memory.NewWorkspaceOwnerRepositorySet()
		registry := memory.NewMCPRegistryRepository()
		memoryOwner := memory.NewMemoryOwnerRepositorySet()
		resultOwner := memory.NewResultOwnerRepositorySet()
		decisionOwner := memory.NewDecisionOwnerRepositorySet()
		approvalOwner := memory.NewApprovalOwnerRepositorySet()
		eventStreamOwner := memory.NewEventStreamOwnerRepositorySet()
		orchestratorOwner := memory.NewOrchestratorOwnerRepositorySet()
		runOwner := memory.NewRunOwnerRepositorySet()
		return RepositoryExports{
			Souls:                 memory.NewSoulRepository(),
			WorkspaceTemplates:    workspaceOwner.Templates,
			MemoryItems:           memoryOwner.Items,
			MemoryRecallTraces:    memoryOwner.RecallTraces,
			MemoryOwner:           memoryOwner.OwnerRepositories(),
			AutoGovernanceTraces:  memory.NewAutoGovernanceTraceRepository(),
			Skills:                memory.NewSkillRepository(),
			MCPRegistry:           registry,
			Results:               resultOwner.Results,
			Artifacts:             resultOwner.Artifacts,
			ResultOwner:           resultOwner.OwnerRepositories(),
			EventRecords:          eventStreamOwner.EventRecords,
			EventStreamOwner:      eventStreamOwner.OwnerRepositories(),
			Workspaces:            workspaceOwner.Workspaces,
			WorkspaceCleaner:      workspaceOwner.Workspaces,
			Goals:                 workspaceOwner.Goals,
			DoDs:                  workspaceOwner.DoDs,
			WorkspaceOwner:        workspaceOwner.OwnerRepositories(),
			RunOwner:              runOwner,
			Runs:                  runOwner.Runs(),
			EvidenceRecords:       orchestratorOwner.EvidenceRecords(),
			ArtifactContinuations: orchestratorOwner.ArtifactContinuations(),
			OrchestratorEvidence:  orchestratorOwner,
			Tickets:               decisionOwner.Tickets,
			Resolutions:           decisionOwner.Resolutions,
			DecisionOwner:         decisionOwner.OwnerRepositories(),
			Approvals:             approvalOwner.Approvals,
			ApprovalOwner:         approvalOwner.OwnerRepositories(),
		}
	case "file":
		dataRoot = workorchrepo.ResolveRepositoryDataRoot(backend, dataRoot)
		workspaceScopedRepos := workorchrepo.NewWorkspaceScopedFileRepositorySet(dataRoot)
		registry := fileRepo.NewMCPRegistryRepository(filepath.Join(dataRoot, "catalog", "mcp_registry.json"))
		return RepositoryExports{
			Souls:                 fileRepo.NewSoulRepository(filepath.Join(dataRoot, "catalog", "souls")),
			WorkspaceTemplates:    workspaceScopedRepos.WorkspaceTemplates,
			MemoryItems:           workspaceScopedRepos.MemoryItems,
			MemoryRecallTraces:    workspaceScopedRepos.MemoryRecallTraces,
			MemoryOwner:           workspaceScopedRepos.MemoryOwner,
			AutoGovernanceTraces:  fileRepo.NewAutoGovernanceTraceRepository(filepath.Join(dataRoot, "meta", "auto_governance_trace.json")),
			Skills:                fileRepo.NewSkillRepository(filepath.Join(dataRoot, "catalog", "skills.json")),
			MCPRegistry:           registry,
			Results:               workspaceScopedRepos.Results,
			Artifacts:             workspaceScopedRepos.Artifacts,
			ResultOwner:           workspaceScopedRepos.ResultOwner,
			EventRecords:          workspaceScopedRepos.EventRecords,
			EventStreamOwner:      workspaceScopedRepos.EventStreamOwner,
			Workspaces:            workspaceScopedRepos.Workspaces,
			WorkspaceCleaner:      workspaceScopedRepos.WorkspaceCleaner,
			Goals:                 workspaceScopedRepos.Goals,
			DoDs:                  workspaceScopedRepos.DoDs,
			WorkspaceOwner:        workspaceScopedRepos.WorkspaceOwner,
			RunOwner:              workspaceScopedRepos.RunOwner,
			Runs:                  workspaceScopedRepos.RunOwner.Runs(),
			EvidenceRecords:       workspaceScopedRepos.EvidenceRecords,
			ArtifactContinuations: workspaceScopedRepos.ArtifactContinuations,
			OrchestratorEvidence:  workspaceScopedRepos.OrchestratorEvidence,
			Tickets:               workspaceScopedRepos.Tickets,
			Resolutions:           workspaceScopedRepos.Resolutions,
			DecisionOwner:         workspaceScopedRepos.DecisionOwner,
			Approvals:             workspaceScopedRepos.Approvals,
			ApprovalOwner:         workspaceScopedRepos.ApprovalOwner,
		}
	default:
		panic("unsupported repository backend: " + backend)
	}
}
