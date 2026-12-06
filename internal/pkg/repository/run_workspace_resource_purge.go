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
// Run/Step/Checkpoint repository set.
type RunOwnerRepositories struct {
	runs        RunRepository
	steps       StepRepository
	checkpoints RuntimeCheckpointRepository
	binding     RunOwnerRepositoryBinding
}

func NewRunOwnerRepositories(runs RunRepository, steps StepRepository, checkpoints RuntimeCheckpointRepository) (RunOwnerRepositories, error) {
	if runs == nil || steps == nil || checkpoints == nil {
		return RunOwnerRepositories{}, common.ErrInvalidArgument
	}
	runBound, runOK := runs.(RunOwnerRepositoryBound)
	stepBound, stepOK := steps.(RunOwnerRepositoryBound)
	checkpointBound, checkpointOK := checkpoints.(RunOwnerRepositoryBound)
	if !runOK || !stepOK || !checkpointOK {
		return RunOwnerRepositories{}, common.ErrConflict
	}
	binding := runBound.RunOwnerRepositoryBinding()
	if !binding.Valid() || !binding.Same(stepBound.RunOwnerRepositoryBinding()) ||
		!binding.Same(checkpointBound.RunOwnerRepositoryBinding()) {
		return RunOwnerRepositories{}, common.ErrConflict
	}
	return RunOwnerRepositories{runs: runs, steps: steps, checkpoints: checkpoints, binding: binding}, nil
}

func (r RunOwnerRepositories) Validate() error {
	if r.runs == nil || r.steps == nil || r.checkpoints == nil || !r.binding.Valid() {
		return common.ErrInvalidArgument
	}
	for _, bound := range []RunOwnerRepositoryBound{
		r.runs.(RunOwnerRepositoryBound), r.steps.(RunOwnerRepositoryBound), r.checkpoints.(RunOwnerRepositoryBound),
	} {
		if !r.binding.Same(bound.RunOwnerRepositoryBinding()) {
			return common.ErrConflict
		}
	}
	return nil
}

func (r RunOwnerRepositories) Present() bool {
	return r.runs != nil || r.steps != nil || r.checkpoints != nil || r.binding.Valid()
}

func (r RunOwnerRepositories) Runs() RunRepository { return r.runs }

func (r RunOwnerRepositories) Steps() StepRepository { return r.steps }

func (r RunOwnerRepositories) Checkpoints() RuntimeCheckpointRepository { return r.checkpoints }
