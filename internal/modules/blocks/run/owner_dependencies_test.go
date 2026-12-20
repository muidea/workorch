package run

import (
	magicevent "github.com/muidea/magicCommon/event"
	magictask "github.com/muidea/magicCommon/task"
	runbiz "github.com/muidea/workorch/internal/modules/blocks/run/biz"
	"github.com/muidea/workorch/internal/pkg/repository"
)

type runTestBoundRuns struct {
	repository.RunRepository
	binding repository.RunOwnerRepositoryBinding
}

func (r runTestBoundRuns) RunOwnerRepositoryBinding() repository.RunOwnerRepositoryBinding {
	return r.binding
}

func runTestDependencies(
	runs repository.RunRepository,
	hub magicevent.Hub,
	background magictask.BackgroundRoutine,
) runbiz.Dependencies {
	binding := repository.NewRunOwnerRepositoryBinding()
	owner, err := repository.NewRunOwnerRepositories(
		runTestBoundRuns{RunRepository: runs, binding: binding},
	)
	if err != nil {
		panic(err)
	}
	return runbiz.Dependencies{OwnerRepositories: owner, EventHub: hub, BackgroundRoutine: background}
}
