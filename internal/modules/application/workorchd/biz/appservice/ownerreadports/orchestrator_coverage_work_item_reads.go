package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func ListCoverageWorkItemsByRunOwnerCommand(ctx context.Context, hub magicevent.Hub, runID common.RunID) ([]*orchestratormodel.CoverageWorkItem, error) {
	if hub == nil || runID == "" {
		return nil, common.ErrInvalidArgument
	}
	view, err := resolveOrchestratorReadView(hub)
	if err != nil {
		return nil, err
	}
	workspaceID := workspaceScopeFromContext(ctx)
	records, err := view.ListCoverageWorkItemsByRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	out := make([]*orchestratormodel.CoverageWorkItem, 0, len(records))
	for i := range records {
		out = append(out, orchestratormodel.CloneCoverageWorkItem(&records[i]))
	}
	return out, nil
}
