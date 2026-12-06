package governanceports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/governancecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelprojection"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ApprovalView(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, approvalID common.ApprovalID, scope common.WorkspaceID) (workorchprojectioncontract.Approval, error) {
	item, err := ReadApproval(contextWithGovernanceScope(ctx, scope), hub, approvalID)
	if err != nil {
		return workorchprojectioncontract.Approval{}, err
	}
	return ApprovalViewForItem(ctx, traces, item, scope)
}

func ApprovalViewForItem(ctx context.Context, traces governancecore.AutoGovernanceTraceReader, item *governancemodel.Approval, scope common.WorkspaceID) (workorchprojectioncontract.Approval, error) {
	if err := governancecore.EnsureApprovalWorkspaceScope(scope, item); err != nil {
		return workorchprojectioncontract.Approval{}, err
	}
	autoGovernance, err := governancecore.LatestAutoGovernanceSummary(ctx, traces, item.WorkspaceID, item.RunID, "approval", string(item.ID))
	if err != nil {
		return workorchprojectioncontract.Approval{}, err
	}
	return readmodelprojection.GovernanceProjection().MapApproval(item, autoGovernance), nil
}

func ApprovalViewsForQuery(ctx context.Context, hub magicevent.Hub, traces governancecore.AutoGovernanceTraceReader, workspaceID string, runID string) ([]workorchprojectioncontract.Approval, error) {
	items, err := ApprovalsForQuery(ctx, hub, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchprojectioncontract.Approval, 0, len(items))
	for _, item := range items {
		view, err := ApprovalViewForItem(ctx, traces, item, "")
		if err != nil {
			return nil, err
		}
		ret = append(ret, view)
	}
	return ret, nil
}
