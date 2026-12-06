package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

func ReadApprovalByOwnerCommand(ctx context.Context, hub magicevent.Hub, approvalID common.ApprovalID) (*governancemodel.Approval, error) {
	if hub == nil || approvalID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := common.RuntimeWorkspaceIDFromContext(ctx)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Governance == nil {
		return nil, common.ErrNotFound
	}
	record, err := views.Governance.GetApproval(ctx, workspaceID, approvalID)
	if err != nil {
		return nil, err
	}
	return approvalModelFromRecord(record), nil
}
