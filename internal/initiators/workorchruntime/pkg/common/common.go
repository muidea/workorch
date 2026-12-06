package common

import (
	"github.com/muidea/workorch/internal/pkg/repository"
)

const InitiatorID = "workorch/repositories"

type CatalogRepositories struct {
	Souls       repository.SoulRepository
	Skills      repository.SkillRepository
	MCPRegistry repository.MCPRegistryRepository
	MemoryOwner repository.MemoryOwnerRepositories
}

type WorkspaceRepositories struct {
	Owner repository.WorkspaceOwnerRepositories
}

type EventStreamRepositories struct {
	Owner repository.EventStreamOwnerRepositories
}

type GovernanceRepositories struct {
	DecisionOwner        repository.DecisionOwnerRepositories
	ApprovalOwner        repository.ApprovalOwnerRepositories
	AutoGovernanceTraces repository.AutoGovernanceTraceRepository
}

type ResultRepositories struct {
	Owner repository.ResultOwnerRepositories
}

type RunRepositories struct {
	Runs        repository.RunRepository
	Steps       repository.StepRepository
	Checkpoints repository.RuntimeCheckpointRepository
	Owner       repository.RunOwnerRepositories
}

type RepositoryProvider interface {
	Catalog() CatalogRepositories
	Workspace() WorkspaceRepositories
	EventStream() EventStreamRepositories
	Governance() GovernanceRepositories
	Orchestrator() repository.OrchestratorEvidenceOwnerRepositories
	Result() ResultRepositories
	Run() RunRepositories
}

type Provider interface {
	RepositoryProvider() RepositoryProvider
}
