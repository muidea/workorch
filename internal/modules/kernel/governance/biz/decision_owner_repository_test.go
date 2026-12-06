package governance

import "github.com/muidea/workorch/internal/pkg/repository"

type decisionBizTestBoundTickets struct {
	repository.DecisionTicketRepository
	binding repository.OwnerRepositoryBinding
}

func (r decisionBizTestBoundTickets) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type decisionBizTestBoundResolutions struct {
	repository.DecisionResolutionRepository
	binding repository.OwnerRepositoryBinding
}

func (r decisionBizTestBoundResolutions) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type decisionBizTestBackend struct {
	binding     repository.OwnerRepositoryBinding
	tickets     repository.DecisionTicketRepository
	resolutions repository.DecisionResolutionRepository
}

func (b decisionBizTestBackend) DecisionOwnerBinding() repository.OwnerRepositoryBinding {
	return b.binding
}
func (b decisionBizTestBackend) DecisionOwnerTickets() repository.DecisionTicketRepository {
	return b.tickets
}
func (b decisionBizTestBackend) DecisionOwnerResolutions() repository.DecisionResolutionRepository {
	return b.resolutions
}

func decisionBizTestOwnerRepositories(tickets repository.DecisionTicketRepository, resolutions repository.DecisionResolutionRepository) repository.DecisionOwnerRepositories {
	binding := repository.NewDecisionOwnerRepositoryBinding()
	owner, err := repository.NewDecisionOwnerRepositories(decisionBizTestBackend{
		binding:     binding,
		tickets:     decisionBizTestBoundTickets{DecisionTicketRepository: tickets, binding: binding},
		resolutions: decisionBizTestBoundResolutions{DecisionResolutionRepository: resolutions, binding: binding},
	})
	if err != nil {
		panic(err)
	}
	return owner
}
