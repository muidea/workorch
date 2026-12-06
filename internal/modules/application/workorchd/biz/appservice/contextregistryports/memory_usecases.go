package contextregistryports

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	memorymodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadMemoryItemView(ctx context.Context, hub magicevent.Hub, memoryID string) (workorchdefinitioncontract.MemoryItem, error) {
	if hub == nil {
		return workorchdefinitioncontract.MemoryItem{}, common.ErrInvalidArgument
	}
	memoryID = strings.TrimSpace(memoryID)
	if memoryID == "" {
		return workorchdefinitioncontract.MemoryItem{}, common.ErrInvalidArgument
	}
	item, err := ReadMemoryItem(ctx, hub, memoryID)
	if err != nil {
		return workorchdefinitioncontract.MemoryItem{}, err
	}
	return contextregistrycore.MapMemoryItem(item), nil
}

func ListMemoryByWorkspaceView(ctx context.Context, hub magicevent.Hub, workspaceID string, query string) ([]workorchdefinitioncontract.MemoryItem, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	var err error
	var items []*memorymodel.MemoryItem
	if query != "" {
		ownerQuery := workorchprojectioncontract.MemorySearchQuery{
			WorkspaceID: common.WorkspaceID(workspaceID),
			Query:       query,
		}
		items, err = SearchMemory(ctx, hub, ownerQuery)
	} else {
		items, err = ListMemoryByWorkspace(ctx, hub, workspaceID)
	}
	if err != nil {
		return nil, err
	}
	return contextregistrycore.MapMemoryItems(items), nil
}

func SearchMemoryView(ctx context.Context, hub magicevent.Hub, query workorchprojectioncontract.MemorySearchQuery) ([]workorchdefinitioncontract.MemoryItem, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	query = query.Normalized()
	if query.WorkspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	items, err := SearchMemory(ctx, hub, query)
	if err != nil {
		return nil, err
	}
	return contextregistrycore.MapMemoryItems(items), nil
}
