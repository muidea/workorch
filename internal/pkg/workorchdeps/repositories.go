package workorchdeps

import (
	"fmt"

	cd "github.com/muidea/magicCommon/def"
	"github.com/muidea/magicCommon/framework/plugin/initiator"
	runtimecommon "github.com/muidea/workorch/internal/initiators/workorchruntime/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
)

// RepositoryConsumerID is the owner identity presented when a component
// resolves its repository family. The resolver validates the exact
// consumer-to-family binding before it discovers the repository Initiator.
type RepositoryConsumerID string

type repositoryFamily string

const (
	repositoryFamilyCatalog      repositoryFamily = "catalog"
	repositoryFamilyWorkspace    repositoryFamily = "workspace"
	repositoryFamilyEventStream  repositoryFamily = "eventstream"
	repositoryFamilyGovernance   repositoryFamily = "governance"
	repositoryFamilyOrchestrator repositoryFamily = "orchestrator"
	repositoryFamilyResult       repositoryFamily = "result"
	repositoryFamilyRun          repositoryFamily = "run"
)

const (
	repositoryConsumerCatalog      RepositoryConsumerID = "blocks/catalog"
	repositoryConsumerWorkspace    RepositoryConsumerID = "blocks/workspace"
	repositoryConsumerEventStream  RepositoryConsumerID = "blocks/eventstream"
	repositoryConsumerGovernance   RepositoryConsumerID = "kernel/governance"
	repositoryConsumerOrchestrator RepositoryConsumerID = "kernel/orchestrator"
	repositoryConsumerResult       RepositoryConsumerID = "blocks/result"
	repositoryConsumerRun          RepositoryConsumerID = "blocks/run"
)

func ResolveCatalogRepositories(consumer RepositoryConsumerID) (runtimecommon.CatalogRepositories, *cd.Error) {
	provider, err := resolveRepositoryProvider(consumer, repositoryFamilyCatalog)
	if err != nil {
		return runtimecommon.CatalogRepositories{}, err
	}
	return provider.Catalog(), nil
}

func ResolveWorkspaceRepositories(consumer RepositoryConsumerID) (runtimecommon.WorkspaceRepositories, *cd.Error) {
	provider, err := resolveRepositoryProvider(consumer, repositoryFamilyWorkspace)
	if err != nil {
		return runtimecommon.WorkspaceRepositories{}, err
	}
	return provider.Workspace(), nil
}

func ResolveEventStreamRepositories(consumer RepositoryConsumerID) (runtimecommon.EventStreamRepositories, *cd.Error) {
	provider, err := resolveRepositoryProvider(consumer, repositoryFamilyEventStream)
	if err != nil {
		return runtimecommon.EventStreamRepositories{}, err
	}
	return provider.EventStream(), nil
}

func ResolveGovernanceRepositories(consumer RepositoryConsumerID) (runtimecommon.GovernanceRepositories, *cd.Error) {
	provider, err := resolveRepositoryProvider(consumer, repositoryFamilyGovernance)
	if err != nil {
		return runtimecommon.GovernanceRepositories{}, err
	}
	return provider.Governance(), nil
}

func ResolveOrchestratorRepositories(consumer RepositoryConsumerID) (repository.OrchestratorEvidenceOwnerRepositories, *cd.Error) {
	provider, err := resolveRepositoryProvider(consumer, repositoryFamilyOrchestrator)
	if err != nil {
		return repository.OrchestratorEvidenceOwnerRepositories{}, err
	}
	return provider.Orchestrator(), nil
}

func ResolveResultRepositories(consumer RepositoryConsumerID) (runtimecommon.ResultRepositories, *cd.Error) {
	provider, err := resolveRepositoryProvider(consumer, repositoryFamilyResult)
	if err != nil {
		return runtimecommon.ResultRepositories{}, err
	}
	return provider.Result(), nil
}

func ResolveRunRepositories(consumer RepositoryConsumerID) (runtimecommon.RunRepositories, *cd.Error) {
	provider, err := resolveRepositoryProvider(consumer, repositoryFamilyRun)
	if err != nil {
		return runtimecommon.RunRepositories{}, err
	}
	return provider.Run(), nil
}

func resolveRepositoryProvider(consumer RepositoryConsumerID, requestedFamily repositoryFamily) (runtimecommon.RepositoryProvider, *cd.Error) {
	if err := validateRepositoryAccess(consumer, requestedFamily); err != nil {
		return nil, err
	}
	var helper runtimecommon.Provider
	runtime, err := initiator.GetEntity(runtimecommon.InitiatorID, helper)
	if err != nil {
		return nil, err
	}
	provider := runtime.RepositoryProvider()
	if provider == nil {
		return nil, cd.NewError(cd.IllegalParam, fmt.Sprintf("invalid argument: missing workorch repository provider for %s", consumer))
	}
	return provider, nil
}

func validateRepositoryAccess(consumer RepositoryConsumerID, requestedFamily repositoryFamily) *cd.Error {
	assignedFamily, found := repositoryFamilyForConsumer(consumer)
	if !found || assignedFamily != requestedFamily {
		return cd.NewError(cd.IllegalParam, fmt.Sprintf("invalid argument: repository consumer %q is not authorized for %s repositories", consumer, requestedFamily))
	}
	return nil
}

func repositoryFamilyForConsumer(consumer RepositoryConsumerID) (repositoryFamily, bool) {
	switch consumer {
	case repositoryConsumerCatalog:
		return repositoryFamilyCatalog, true
	case repositoryConsumerWorkspace:
		return repositoryFamilyWorkspace, true
	case repositoryConsumerEventStream:
		return repositoryFamilyEventStream, true
	case repositoryConsumerGovernance:
		return repositoryFamilyGovernance, true
	case repositoryConsumerOrchestrator:
		return repositoryFamilyOrchestrator, true
	case repositoryConsumerResult:
		return repositoryFamilyResult, true
	case repositoryConsumerRun:
		return repositoryFamilyRun, true
	default:
		return "", false
	}
}
