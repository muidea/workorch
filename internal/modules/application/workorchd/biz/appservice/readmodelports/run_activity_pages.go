package readmodelports

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	"github.com/muidea/workorch/internal/pkg/common"
)

func runScopedContext(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, runID common.RunID) (context.Context, common.RunID, error) {
	if hub == nil {
		return ctx, "", common.ErrInvalidArgument
	}
	runID = common.RunID(strings.TrimSpace(string(runID)))
	if runID == "" {
		return ctx, "", common.ErrInvalidArgument
	}
	ctx = common.ContextWithRuntimeWorkspaceID(ctx, common.WorkspaceID(strings.TrimSpace(string(workspaceID))))
	id := runID
	run, err := ownerreadports.ReadRunByOwnerCommand(ctx, hub, id)
	if err != nil {
		return ctx, "", err
	}
	if run == nil {
		return ctx, "", common.ErrInvalidArgument
	}
	return common.ContextWithRuntimeWorkspaceID(ctx, run.WorkspaceID), id, nil
}
