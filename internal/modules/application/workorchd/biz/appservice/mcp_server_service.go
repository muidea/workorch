package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func CreateMCPServerWithSession(ctx context.Context, session *runtimecore.Session, cmd workorchdefinitioncontract.MCPServerMutation) (ret workorchdefinitioncontract.MCPServer, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPServer, error) {
		return contextregistryports.CreateMCPServer(ctx, hub, cmd)
	})
}

func CreateMCPServerWithBackend(ctx context.Context, backend string, dataRoot string, cmd workorchdefinitioncontract.MCPServerMutation) (workorchdefinitioncontract.MCPServer, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.MCPServer, error) {
		return CreateMCPServerWithSession(ctx, session, cmd)
	})
}

func UpdateMCPServerWithSession(ctx context.Context, session *runtimecore.Session, serverID string, cmd workorchdefinitioncontract.MCPServerMutation) (ret workorchdefinitioncontract.MCPServer, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPServer, error) {
		return contextregistryports.UpdateMCPServerByID(ctx, hub, serverID, cmd)
	})
}

func UpdateMCPServerWithBackend(ctx context.Context, backend string, dataRoot string, serverID string, cmd workorchdefinitioncontract.MCPServerMutation) (workorchdefinitioncontract.MCPServer, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.MCPServer, error) {
		return UpdateMCPServerWithSession(ctx, session, serverID, cmd)
	})
}

func ReadMCPServerWithSession(ctx context.Context, session *runtimecore.Session, serverID string) (ret workorchdefinitioncontract.MCPServer, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPServer, error) {
		return contextregistryports.ReadMCPServerView(ctx, hub, serverID)
	})
}

func ReadMCPServerWithBackend(ctx context.Context, backend string, dataRoot string, serverID string) (workorchdefinitioncontract.MCPServer, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.MCPServer, error) {
		return ReadMCPServerWithSession(ctx, session, serverID)
	})
}

func ListMCPServersWithSession(ctx context.Context, session *runtimecore.Session) (ret []workorchdefinitioncontract.MCPServer, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPServer, error) {
		return contextregistryports.ListMCPServers(ctx, hub)
	})
}

func ListMCPServersWithBackend(ctx context.Context, backend string, dataRoot string) ([]workorchdefinitioncontract.MCPServer, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.MCPServer, error) {
		return ListMCPServersWithSession(ctx, session)
	})
}
