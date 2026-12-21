package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: mcp_capability_read_service.go

func ReadMCPCapabilityWithSession(ctx context.Context, session *runtimecore.Session, capabilityID string) (ret workorchdefinitioncontract.MCPCapability, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPCapability, error) {
		return contextregistryports.ReadMCPCapability(ctx, hub, capabilityID)
	})
}

func ListMCPCapabilitiesWithSession(ctx context.Context, session *runtimecore.Session, query contextregistrycore.MCPCapabilityQuery) (ret []workorchdefinitioncontract.MCPCapability, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPCapability, error) {
		return contextregistryports.ListMCPCapabilities(ctx, hub, query)
	})
}

// source: mcp_capability_service.go

func CreateMCPCapabilityWithSession(ctx context.Context, session *runtimecore.Session, cmd workorchdefinitioncontract.MCPCapabilityMutation) (ret workorchdefinitioncontract.MCPCapability, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPCapability, error) {
		return contextregistryports.CreateMCPCapability(ctx, hub, cmd)
	})
}

func UpdateMCPCapabilityWithSession(ctx context.Context, session *runtimecore.Session, capabilityID string, cmd workorchdefinitioncontract.MCPCapabilityMutation) (ret workorchdefinitioncontract.MCPCapability, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPCapability, error) {
		return contextregistryports.UpdateMCPCapabilityByID(ctx, hub, capabilityID, cmd)
	})
}

// source: mcp_server_inventory_service.go

func ListMCPServerToolsWithSession(ctx context.Context, session *runtimecore.Session, serverID string) (ret []workorchdefinitioncontract.MCPTool, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPTool, error) {
		return contextregistryports.ListMCPServerTools(ctx, hub, serverID)
	})
}

func ListMCPServerResourcesWithSession(ctx context.Context, session *runtimecore.Session, serverID string) (ret []workorchdefinitioncontract.MCPResource, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPResource, error) {
		return contextregistryports.ListMCPServerResources(ctx, hub, serverID)
	})
}

func ListMCPServerPromptsWithSession(ctx context.Context, session *runtimecore.Session, serverID string) (ret []workorchdefinitioncontract.MCPPrompt, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPPrompt, error) {
		return contextregistryports.ListMCPServerPrompts(ctx, hub, serverID)
	})
}

// source: mcp_server_service.go

func CreateMCPServerWithSession(ctx context.Context, session *runtimecore.Session, cmd workorchdefinitioncontract.MCPServerMutation) (ret workorchdefinitioncontract.MCPServer, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPServer, error) {
		return contextregistryports.CreateMCPServer(ctx, hub, cmd)
	})
}

func UpdateMCPServerWithSession(ctx context.Context, session *runtimecore.Session, serverID string, cmd workorchdefinitioncontract.MCPServerMutation) (ret workorchdefinitioncontract.MCPServer, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPServer, error) {
		return contextregistryports.UpdateMCPServerByID(ctx, hub, serverID, cmd)
	})
}

func ReadMCPServerWithSession(ctx context.Context, session *runtimecore.Session, serverID string) (ret workorchdefinitioncontract.MCPServer, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPServer, error) {
		return contextregistryports.ReadMCPServerView(ctx, hub, serverID)
	})
}

func ListMCPServersWithSession(ctx context.Context, session *runtimecore.Session) (ret []workorchdefinitioncontract.MCPServer, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPServer, error) {
		return contextregistryports.ListMCPServers(ctx, hub)
	})
}
