package governance

import (
	"context"
	"sort"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (m *Biz) executeListApprovalsCommand(ctx context.Context, data any) (governanceevents.ListApprovalsResult, error) {
	cmd, ok := data.(governanceevents.ListAllApprovalsCommand)
	if !ok || cmd.Scope != governanceevents.ApprovalListScopeAll {
		return governanceevents.ListApprovalsResult{}, common.ErrInvalidArgument
	}
	cursor, limit, err := governanceevents.NormalizeListWindow(cmd.Cursor, cmd.Limit)
	if err != nil {
		return governanceevents.ListApprovalsResult{}, err
	}
	items, err := m.approvals.List(ctx)
	if err != nil {
		return governanceevents.ListApprovalsResult{}, err
	}
	items, next, err := pageApprovals(items, cursor, limit)
	return governanceevents.ListApprovalsResult{Approvals: items, NextCursor: next}, err
}

func (m *Biz) executeListApprovalsByRunCommand(ctx context.Context, data any) (governanceevents.ListApprovalsByRunResult, error) {
	cmd, ok := data.(governanceevents.ListApprovalsByRunCommand)
	if !ok || cmd.WorkspaceID == "" || cmd.RunID == "" {
		return governanceevents.ListApprovalsByRunResult{}, common.ErrInvalidArgument
	}
	cursor, limit, err := governanceevents.NormalizeListWindow(cmd.Cursor, cmd.Limit)
	if err != nil {
		return governanceevents.ListApprovalsByRunResult{}, err
	}
	items, err := m.approvals.ListByRunScope(ctx, cmd.WorkspaceID, cmd.RunID)
	if err != nil {
		return governanceevents.ListApprovalsByRunResult{}, err
	}
	items, next, err := pageApprovals(items, cursor, limit)
	return governanceevents.ListApprovalsByRunResult{Approvals: items, NextCursor: next}, err
}

func (m *Biz) executeListApprovalsByWorkspaceCommand(ctx context.Context, data any) (governanceevents.ListApprovalsByWorkspaceResult, error) {
	cmd, ok := data.(governanceevents.ListApprovalsByWorkspaceCommand)
	if !ok || cmd.WorkspaceID == "" {
		return governanceevents.ListApprovalsByWorkspaceResult{}, common.ErrInvalidArgument
	}
	cursor, limit, err := governanceevents.NormalizeListWindow(cmd.Cursor, cmd.Limit)
	if err != nil {
		return governanceevents.ListApprovalsByWorkspaceResult{}, err
	}
	items, err := m.approvals.ListByWorkspaceID(ctx, cmd.WorkspaceID)
	if err != nil {
		return governanceevents.ListApprovalsByWorkspaceResult{}, err
	}
	items, next, err := pageApprovals(items, cursor, limit)
	return governanceevents.ListApprovalsByWorkspaceResult{Approvals: items, NextCursor: next}, err
}

func pageApprovals(items []*governancemodel.Approval, cursor string, limit int) ([]*governancemodel.Approval, string, error) {
	filtered := make([]*governancemodel.Approval, 0, len(items))
	for _, item := range items {
		if item != nil {
			filtered = append(filtered, governancemodel.CloneApproval(item))
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		return governanceevents.ApprovalCursor(filtered[i]) < governanceevents.ApprovalCursor(filtered[j])
	})
	start := 0
	if cursor != "" {
		found := false
		for idx, item := range filtered {
			if governanceevents.ApprovalCursor(item) == cursor {
				start, found = idx+1, true
				break
			}
		}
		if !found {
			return nil, "", common.ErrInvalidArgument
		}
	}
	if start >= len(filtered) {
		return nil, "", nil
	}
	end := start + limit
	if end >= len(filtered) {
		return filtered[start:], "", nil
	}
	return filtered[start:end], governanceevents.ApprovalCursor(filtered[end-1]), nil
}
