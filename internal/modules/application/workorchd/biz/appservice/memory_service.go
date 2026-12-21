package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: memory_read_service.go

func ReadMemoryItemWithSession(ctx context.Context, session *runtimecore.Session, memoryID string) (ret workorchdefinitioncontract.MemoryItem, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MemoryItem, error) {
		return contextregistryports.ReadMemoryItemView(ctx, hub, memoryID)
	})
}

func ListMemoryByWorkspaceWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, query string) (ret []workorchdefinitioncontract.MemoryItem, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MemoryItem, error) {
		return contextregistryports.ListMemoryByWorkspaceView(ctx, hub, workspaceID, query)
	})
}

func SearchMemoryWithSession(ctx context.Context, session *runtimecore.Session, query workorchprojectioncontract.MemorySearchQuery) (ret []workorchdefinitioncontract.MemoryItem, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MemoryItem, error) {
		return contextregistryports.SearchMemoryView(ctx, hub, query)
	})
}

// source: memory_service.go

func CreateMemoryItemWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, cmd workorchdefinitioncontract.MemoryMutation) (ret workorchdefinitioncontract.MemoryItem, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MemoryItem, error) {
		return contextregistryports.CreateMemoryItemForWorkspace(ctx, hub, workspaceID, cmd)
	})
}

func UpdateMemoryItemWithSession(ctx context.Context, session *runtimecore.Session, memoryID string, cmd workorchdefinitioncontract.MemoryMutation) (ret workorchdefinitioncontract.MemoryItem, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MemoryItem, error) {
		return contextregistryports.UpdateMemoryItemView(ctx, hub, memoryID, cmd)
	})
}

func DeleteMemoryItemWithSession(ctx context.Context, session *runtimecore.Session, memoryID string) (err error) {
	_, err = withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (struct{}, error) {
		return struct{}{}, contextregistryports.DeleteMemoryItemView(ctx, hub, memoryID)
	})
	return err
}
