package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadMemoryItemWithSession(ctx context.Context, session *runtimecore.Session, memoryID string) (ret workorchdefinitioncontract.MemoryItem, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MemoryItem, error) {
		return contextregistryports.ReadMemoryItemView(ctx, hub, memoryID)
	})
}

func ReadMemoryItemWithBackend(ctx context.Context, backend string, dataRoot string, memoryID string) (workorchdefinitioncontract.MemoryItem, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.MemoryItem, error) {
		return ReadMemoryItemWithSession(ctx, session, memoryID)
	})
}

func ListMemoryByWorkspaceWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, query string) (ret []workorchdefinitioncontract.MemoryItem, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MemoryItem, error) {
		return contextregistryports.ListMemoryByWorkspaceView(ctx, hub, workspaceID, query)
	})
}

func ListMemoryByWorkspaceWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, query string) ([]workorchdefinitioncontract.MemoryItem, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.MemoryItem, error) {
		return ListMemoryByWorkspaceWithSession(ctx, session, workspaceID, query)
	})
}

func SearchMemoryWithSession(ctx context.Context, session *runtimecore.Session, query workorchprojectioncontract.MemorySearchQuery) (ret []workorchdefinitioncontract.MemoryItem, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MemoryItem, error) {
		return contextregistryports.SearchMemoryView(ctx, hub, query)
	})
}

func SearchMemoryWithBackend(ctx context.Context, backend string, dataRoot string, query workorchprojectioncontract.MemorySearchQuery) ([]workorchdefinitioncontract.MemoryItem, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.MemoryItem, error) {
		return SearchMemoryWithSession(ctx, session, query)
	})
}
