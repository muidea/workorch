package definitionports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/definitioncore"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func DefineOrConsolidateWorkspaceDoDView(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, items []string) (workorchdefinitioncontract.DoD, error) {
	item, err := DefineOrConsolidateWorkspaceDoD(ctx, hub, workspaceID, items)
	if err != nil {
		return workorchdefinitioncontract.DoD{}, err
	}
	return definitioncore.MapDoD(item), nil
}

func UpdateDoDView(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, dodID common.DoDID, items []string) (workorchdefinitioncontract.DoD, error) {
	items = definitioncore.NormalizeDoDItems(items)
	if workspaceID == "" || dodID == "" || len(items) == 0 {
		return workorchdefinitioncontract.DoD{}, common.ErrInvalidArgument
	}
	item, err := UpdateDoD(ctx, hub, workspaceID, dodID, items)
	if err != nil {
		return workorchdefinitioncontract.DoD{}, err
	}
	return definitioncore.MapDoD(item), nil
}

func ReadDoDView(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID, dodID common.DoDID) (workorchdefinitioncontract.DoD, error) {
	var err error
	ctx, err = common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return workorchdefinitioncontract.DoD{}, err
	}
	item, err := ReadDoD(ctx, hub, dodID)
	if err != nil {
		return workorchdefinitioncontract.DoD{}, err
	}
	return definitioncore.MapDoD(item), nil
}

func ListConsolidatedWorkspaceDoDViews(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]workorchdefinitioncontract.DoD, error) {
	items, err := ListConsolidatedWorkspaceDoDs(ctx, hub, workspaceID)
	if err != nil {
		return nil, err
	}
	return definitioncore.MapDoDs(items), nil
}
