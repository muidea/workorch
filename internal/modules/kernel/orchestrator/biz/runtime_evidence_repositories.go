package orchestrator

import "github.com/muidea/workorch/internal/pkg/repository"

// RuntimeEvidenceRepositories are Orchestrator-owned persistence dependencies.
// They are wired directly into Biz and are not a second Runtime owner or
// mutation facade.
type RuntimeEvidenceRepositories struct {
	EvidenceRecords       repository.EvidenceRecordRepository
	ArtifactContinuations repository.ArtifactContinuationRepository
}
