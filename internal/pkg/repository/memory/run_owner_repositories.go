package memory

import (
	"github.com/muidea/workorch/internal/pkg/repository"
)

func NewRunOwnerRepositorySet() repository.RunOwnerRepositories {
	runs := NewRunRepository()
	steps := NewRunGuardedStepRepository(runs)
	checkpoints := NewRunGuardedRuntimeCheckpointRepository(runs)
	owner, err := repository.NewRunOwnerRepositories(runs, steps, checkpoints)
	if err != nil {
		panic(err)
	}
	return owner
}
