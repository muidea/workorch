package governance

import "github.com/muidea/workorch/internal/pkg/repository"

type approvalBizTestBoundApprovals struct {
	repository.ApprovalRepository
	binding repository.OwnerRepositoryBinding
}

func (r approvalBizTestBoundApprovals) OwnerRepositoryBinding() repository.OwnerRepositoryBinding {
	return r.binding
}

type approvalBizTestBackend struct {
	binding   repository.OwnerRepositoryBinding
	approvals repository.ApprovalRepository
}

func (b approvalBizTestBackend) ApprovalOwnerBinding() repository.OwnerRepositoryBinding {
	return b.binding
}
func (b approvalBizTestBackend) ApprovalOwnerApprovals() repository.ApprovalRepository {
	return b.approvals
}

func approvalBizTestOwnerRepositories(approvals repository.ApprovalRepository) repository.ApprovalOwnerRepositories {
	binding := repository.NewApprovalOwnerRepositoryBinding()
	owner, err := repository.NewApprovalOwnerRepositories(approvalBizTestBackend{
		binding:   binding,
		approvals: approvalBizTestBoundApprovals{ApprovalRepository: approvals, binding: binding},
	})
	if err != nil {
		panic(err)
	}
	return owner
}
