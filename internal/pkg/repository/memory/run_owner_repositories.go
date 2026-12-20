package memory

import (
	"github.com/muidea/workorch/internal/pkg/repository"
)

func NewRunOwnerRepositorySet() repository.RunOwnerRepositories {
	runs := NewRunRepository()
	owner, err := repository.NewRunOwnerRepositories(runs)
	if err != nil {
		panic(err)
	}
	return owner
}
