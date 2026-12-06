package governance

import (
	"context"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func approvalMatchesCommandScope(item *governancemodel.Approval, scope governanceCommandScope) bool {
	return item != nil && scope.matches(item.WorkspaceID, item.RunID, item.StepID)
}

func filterApprovalsByCommandScope(items []*governancemodel.Approval, scope governanceCommandScope) []*governancemodel.Approval {
	return filterByGovernanceScope(items, scope, approvalMatchesCommandScope)
}

func (m *Biz) ensureApprovalScopeForCommand(ctx context.Context, approvalID common.ApprovalID, scope governanceCommandScope) (*governancemodel.Approval, error) {
	if approvalID == "" {
		return nil, common.ErrInvalidArgument
	}
	if m == nil || m.approvals == nil {
		return nil, common.ErrInvalidArgument
	}
	if !scope.hasScope() {
		return m.resolveUniqueApprovalForUnscopedCommand(ctx, approvalID)
	}
	item, err := m.approvals.Get(ctx, approvalID)
	if err != nil {
		return nil, err
	}
	if !approvalMatchesCommandScope(item, scope) {
		return nil, common.ErrNotFound
	}
	return item, nil
}

func (m *Biz) resolveUniqueApprovalForUnscopedCommand(ctx context.Context, approvalID common.ApprovalID) (*governancemodel.Approval, error) {
	if m == nil || m.approvals == nil {
		return nil, common.ErrInvalidArgument
	}
	return resolveUniqueByID(ctx, approvalID, m.approvals.List, func(item *governancemodel.Approval) common.ApprovalID {
		return item.ID
	})
}
