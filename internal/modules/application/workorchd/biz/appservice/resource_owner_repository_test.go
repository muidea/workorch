package appservice

import "github.com/muidea/workorch/internal/pkg/repository"

type appserviceTestBoundDecisionTickets struct {
	repository.DecisionTicketRepository
	binding repository.OwnerRepositoryBinding
}

func (r appserviceTestBoundDecisionTickets) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type appserviceTestBoundDecisionResolutions struct {
	repository.DecisionResolutionRepository
	binding repository.OwnerRepositoryBinding
}

func (r appserviceTestBoundDecisionResolutions) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type appserviceTestDecisionBackend struct {
	binding     repository.OwnerRepositoryBinding
	tickets     repository.DecisionTicketRepository
	resolutions repository.DecisionResolutionRepository
}

func (b appserviceTestDecisionBackend) DecisionOwnerBinding() repository.OwnerRepositoryBinding {
	return b.binding
}
func (b appserviceTestDecisionBackend) DecisionOwnerTickets() repository.DecisionTicketRepository {
	return b.tickets
}
func (b appserviceTestDecisionBackend) DecisionOwnerResolutions() repository.DecisionResolutionRepository {
	return b.resolutions
}
func appserviceTestDecisionOwnerRepositories(tickets repository.DecisionTicketRepository, resolutions repository.DecisionResolutionRepository) repository.DecisionOwnerRepositories {
	binding := repository.NewDecisionOwnerRepositoryBinding()
	owner, err := repository.NewDecisionOwnerRepositories(appserviceTestDecisionBackend{
		binding:     binding,
		tickets:     appserviceTestBoundDecisionTickets{DecisionTicketRepository: tickets, binding: binding},
		resolutions: appserviceTestBoundDecisionResolutions{DecisionResolutionRepository: resolutions, binding: binding},
	})
	if err != nil {
		panic(err)
	}
	return owner
}

type appserviceTestBoundApprovals struct {
	repository.ApprovalRepository
	binding repository.OwnerRepositoryBinding
}

func (r appserviceTestBoundApprovals) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type appserviceTestApprovalBackend struct {
	binding   repository.OwnerRepositoryBinding
	approvals repository.ApprovalRepository
}

func (b appserviceTestApprovalBackend) ApprovalOwnerBinding() repository.OwnerRepositoryBinding {
	return b.binding
}
func (b appserviceTestApprovalBackend) ApprovalOwnerApprovals() repository.ApprovalRepository {
	return b.approvals
}
func appserviceTestApprovalOwnerRepositories(approvals repository.ApprovalRepository) repository.ApprovalOwnerRepositories {
	binding := repository.NewApprovalOwnerRepositoryBinding()
	owner, err := repository.NewApprovalOwnerRepositories(appserviceTestApprovalBackend{
		binding:   binding,
		approvals: appserviceTestBoundApprovals{ApprovalRepository: approvals, binding: binding},
	})
	if err != nil {
		panic(err)
	}
	return owner
}
