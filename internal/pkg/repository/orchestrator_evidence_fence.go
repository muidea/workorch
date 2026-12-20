package repository

import (
	"context"

	"github.com/muidea/workorch/internal/pkg/common"
)

// OrchestratorEvidenceOwnerRepositories is the only production construction
// surface for Orchestrator-owned evidence repositories. Every read and write
// shares one durable Workspace deletion fence; purge callbacks use the same
// guard and receive no unrestricted repository escape hatch.
type OrchestratorEvidenceOwnerRepositories struct {
	evidenceRecords       EvidenceRecordRepository
	artifactContinuations ArtifactContinuationRepository
	workspaceDeletions    OrchestratorWorkspaceDeletionRepository
	workspacePurger       OrchestratorWorkspaceEvidencePurger
	ownerBinding          *orchestratorEvidenceOwnerBinding
}

type orchestratorEvidenceOwnerBinding struct{ marker byte }

func newOrchestratorEvidenceOwnerBinding() *orchestratorEvidenceOwnerBinding {
	return &orchestratorEvidenceOwnerBinding{marker: 1}
}

// OrchestratorEvidenceBackend is a single backend-minted capability. The
// canonical factory accepts this aggregate rather than independently supplied
// repositories, so an ordinary caller cannot accidentally pair fence A with
// resources B and purger C. Boundary verification restricts implementations
// and constructor calls to the memory/file backend factories.
type OrchestratorEvidenceBackend interface {
	OrchestratorWorkspaceDeletions() OrchestratorWorkspaceDeletionRepository
	OrchestratorEvidenceRecords() EvidenceRecordRepository
	OrchestratorArtifactContinuations() ArtifactContinuationRepository
	OrchestratorWorkspacePurger() OrchestratorWorkspaceEvidencePurger
}

func (r OrchestratorEvidenceOwnerRepositories) Validate() error {
	if r.ownerBinding == nil || r.evidenceRecords == nil || r.artifactContinuations == nil || r.workspaceDeletions == nil || r.workspacePurger == nil {
		return common.ErrInvalidArgument
	}
	return nil
}

func (r OrchestratorEvidenceOwnerRepositories) EvidenceRecords() EvidenceRecordRepository {
	return r.evidenceRecords
}

func (r OrchestratorEvidenceOwnerRepositories) ArtifactContinuations() ArtifactContinuationRepository {
	return r.artifactContinuations
}

func (r OrchestratorEvidenceOwnerRepositories) WorkspaceDeletions() OrchestratorWorkspaceDeletionRepository {
	return r.workspaceDeletions
}

func (r OrchestratorEvidenceOwnerRepositories) WorkspacePurger() OrchestratorWorkspaceEvidencePurger {
	return r.workspacePurger
}

func NewOrchestratorEvidenceOwnerRepositories(backend OrchestratorEvidenceBackend) (OrchestratorEvidenceOwnerRepositories, error) {
	if backend == nil {
		return OrchestratorEvidenceOwnerRepositories{}, common.ErrInvalidArgument
	}
	deletions := backend.OrchestratorWorkspaceDeletions()
	evidenceRecords := backend.OrchestratorEvidenceRecords()
	artifactContinuations := backend.OrchestratorArtifactContinuations()
	workspacePurger := backend.OrchestratorWorkspacePurger()
	if deletions == nil || evidenceRecords == nil || artifactContinuations == nil || workspacePurger == nil {
		return OrchestratorEvidenceOwnerRepositories{}, common.ErrInvalidArgument
	}
	return OrchestratorEvidenceOwnerRepositories{
		evidenceRecords:       &fencedEvidenceRecordRepository{base: evidenceRecords, deletions: deletions},
		artifactContinuations: &fencedArtifactContinuationRepository{base: artifactContinuations, deletions: deletions},
		workspaceDeletions:    deletions,
		workspacePurger:       workspacePurger,
		ownerBinding:          newOrchestratorEvidenceOwnerBinding(),
	}, nil
}

func withOrchestratorActive[T any](ctx context.Context, deletions OrchestratorWorkspaceDeletionRepository, workspaceID common.WorkspaceID, operation func(context.Context) (T, error)) (T, error) {
	var value T
	if deletions == nil || workspaceID == "" || operation == nil {
		return value, common.ErrInvalidArgument
	}
	workspaceID, err := exactOrchestratorWorkspace(ctx, workspaceID)
	if err != nil {
		return value, err
	}
	err = deletions.WithWorkspaceActiveFence(ctx, workspaceID, func(guarded context.Context) error {
		var err error
		value, err = operation(guarded)
		return err
	})
	return value, err
}

func immutableOrchestratorEvidenceScope(
	currentWorkspaceID common.WorkspaceID,
	currentRunID common.RunID,
	incomingWorkspaceID common.WorkspaceID,
	incomingRunID common.RunID,
) error {
	if currentWorkspaceID == "" || currentRunID == "" || incomingWorkspaceID == "" || incomingRunID == "" {
		return common.ErrInvalidArgument
	}
	if currentWorkspaceID != incomingWorkspaceID || currentRunID != incomingRunID {
		return common.ErrConflict
	}
	return nil
}

func exactOrchestratorWorkspace(ctx context.Context, observed common.WorkspaceID) (common.WorkspaceID, error) {
	bound := common.RuntimeWorkspaceIDFromContext(ctx)
	if observed == "" {
		return "", common.ErrInvalidArgument
	}
	if bound != "" && bound != observed {
		return "", common.ErrNotFound
	}
	return observed, nil
}

func filterOrchestratorWorkspaceList[T any](ctx context.Context, items []T, workspaceOf func(T) common.WorkspaceID) ([]T, common.WorkspaceID, error) {
	bound := common.RuntimeWorkspaceIDFromContext(ctx)
	if bound != "" {
		ret := make([]T, 0, len(items))
		for _, item := range items {
			if workspaceOf(item) == bound {
				ret = append(ret, item)
			}
		}
		if len(ret) == 0 {
			return nil, bound, nil
		}
		return ret, bound, nil
	}
	var workspaceID common.WorkspaceID
	for _, item := range items {
		current := workspaceOf(item)
		if current == "" {
			return nil, "", common.ErrConflict
		}
		if workspaceID != "" && workspaceID != current {
			return nil, "", common.ErrConflict
		}
		workspaceID = current
	}
	return items, workspaceID, nil
}
