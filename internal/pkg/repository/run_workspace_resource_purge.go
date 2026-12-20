package repository

import (
	"github.com/muidea/workorch/internal/pkg/common"
)

// RunOwnerRepositoryBinding is a process-local construction identity. Backend
// factories mint one token per Run/Step/Checkpoint owner set, and the
// canonical bundle rejects repositories assembled from different sets before
// any deletion command can run.
type RunOwnerRepositoryBinding struct {
	token *runOwnerRepositoryBindingToken
}

// Keep the token non-zero-sized: Go permits distinct zero-sized allocations
// to share an address, which would make independently constructed owner sets
// compare equal and defeat the mixed-set guard.
type runOwnerRepositoryBindingToken struct{ marker byte }

func NewRunOwnerRepositoryBinding() RunOwnerRepositoryBinding {
	return RunOwnerRepositoryBinding{token: &runOwnerRepositoryBindingToken{}}
}

func (b RunOwnerRepositoryBinding) Valid() bool { return b.token != nil }

func (b RunOwnerRepositoryBinding) Same(other RunOwnerRepositoryBinding) bool {
	return b.token != nil && b.token == other.token
}

// RunOwnerRepositoryBound exposes only an opaque construction identity, not a
// repository mutation capability.
type RunOwnerRepositoryBound interface {
	RunOwnerRepositoryBinding() RunOwnerRepositoryBinding
}

// RunOwnerRepositories is the canonical construction surface for the
// Run repository set.
type RunOwnerRepositories struct {
	runs    RunRepository
	binding RunOwnerRepositoryBinding
}

func NewRunOwnerRepositories(runs RunRepository) (RunOwnerRepositories, error) {
	if runs == nil {
		return RunOwnerRepositories{}, common.ErrInvalidArgument
	}
	runBound, runOK := runs.(RunOwnerRepositoryBound)
	if !runOK {
		return RunOwnerRepositories{}, common.ErrConflict
	}
	binding := runBound.RunOwnerRepositoryBinding()
	if !binding.Valid() {
		return RunOwnerRepositories{}, common.ErrConflict
	}
	return RunOwnerRepositories{runs: runs, binding: binding}, nil
}

func (r RunOwnerRepositories) Validate() error {
	if r.runs == nil || !r.binding.Valid() {
		return common.ErrInvalidArgument
	}
	if !r.binding.Same(r.runs.(RunOwnerRepositoryBound).RunOwnerRepositoryBinding()) {
		return common.ErrConflict
	}
	return nil
}

func (r RunOwnerRepositories) Present() bool {
	return r.runs != nil || r.binding.Valid()
}

func (r RunOwnerRepositories) Runs() RunRepository { return r.runs }
