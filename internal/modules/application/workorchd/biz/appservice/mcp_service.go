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

func ReadMCPCapabilityWithBackend(ctx context.Context, backend string, dataRoot string, capabilityID string) (workorchdefinitioncontract.MCPCapability, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.MCPCapability, error) {
		return ReadMCPCapabilityWithSession(ctx, session, capabilityID)
	})
}

func ListMCPCapabilitiesWithSession(ctx context.Context, session *runtimecore.Session, query contextregistrycore.MCPCapabilityQuery) (ret []workorchdefinitioncontract.MCPCapability, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPCapability, error) {
		return contextregistryports.ListMCPCapabilities(ctx, hub, query)
	})
}

func ListMCPCapabilitiesWithBackend(ctx context.Context, backend string, dataRoot string, query contextregistrycore.MCPCapabilityQuery) ([]workorchdefinitioncontract.MCPCapability, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.MCPCapability, error) {
		return ListMCPCapabilitiesWithSession(ctx, session, query)
	})
}

// source: mcp_capability_service.go

func CreateMCPCapabilityWithSession(ctx context.Context, session *runtimecore.Session, cmd workorchdefinitioncontract.MCPCapabilityMutation) (ret workorchdefinitioncontract.MCPCapability, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPCapability, error) {
		return contextregistryports.CreateMCPCapability(ctx, hub, cmd)
	})
}

func CreateMCPCapabilityWithBackend(ctx context.Context, backend string, dataRoot string, cmd workorchdefinitioncontract.MCPCapabilityMutation) (workorchdefinitioncontract.MCPCapability, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.MCPCapability, error) {
		return CreateMCPCapabilityWithSession(ctx, session, cmd)
	})
}

func UpdateMCPCapabilityWithSession(ctx context.Context, session *runtimecore.Session, capabilityID string, cmd workorchdefinitioncontract.MCPCapabilityMutation) (ret workorchdefinitioncontract.MCPCapability, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.MCPCapability, error) {
		return contextregistryports.UpdateMCPCapabilityByID(ctx, hub, capabilityID, cmd)
	})
}

func UpdateMCPCapabilityWithBackend(ctx context.Context, backend string, dataRoot string, capabilityID string, cmd workorchdefinitioncontract.MCPCapabilityMutation) (workorchdefinitioncontract.MCPCapability, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.MCPCapability, error) {
		return UpdateMCPCapabilityWithSession(ctx, session, capabilityID, cmd)
	})
}

// source: mcp_server_inventory_service.go

func ListMCPServerToolsWithSession(ctx context.Context, session *runtimecore.Session, serverID string) (ret []workorchdefinitioncontract.MCPTool, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPTool, error) {
		return contextregistryports.ListMCPServerTools(ctx, hub, serverID)
	})
}

func ListMCPServerToolsWithBackend(ctx context.Context, backend string, dataRoot string, serverID string) ([]workorchdefinitioncontract.MCPTool, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.MCPTool, error) {
		return ListMCPServerToolsWithSession(ctx, session, serverID)
	})
}

func ListMCPServerResourcesWithSession(ctx context.Context, session *runtimecore.Session, serverID string) (ret []workorchdefinitioncontract.MCPResource, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPResource, error) {
		return contextregistryports.ListMCPServerResources(ctx, hub, serverID)
	})
}

func ListMCPServerResourcesWithBackend(ctx context.Context, backend string, dataRoot string, serverID string) ([]workorchdefinitioncontract.MCPResource, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.MCPResource, error) {
		return ListMCPServerResourcesWithSession(ctx, session, serverID)
	})
}

func ListMCPServerPromptsWithSession(ctx context.Context, session *runtimecore.Session, serverID string) (ret []workorchdefinitioncontract.MCPPrompt, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPPrompt, error) {
		return contextregistryports.ListMCPServerPrompts(ctx, hub, serverID)
	})
}

func ListMCPServerPromptsWithBackend(ctx context.Context, backend string, dataRoot string, serverID string) ([]workorchdefinitioncontract.MCPPrompt, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]workorchdefinitioncontract.MCPPrompt, error) {
		return ListMCPServerPromptsWithSession(ctx, session, serverID)
	})
}

// source: mcp_server_service.go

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
