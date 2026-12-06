package contextregistryports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func ListMCPServerTools(ctx context.Context, hub magicevent.Hub, serverID string) ([]workorchdefinitioncontract.MCPTool, error) {
	server, err := ReadMCPServerView(ctx, hub, serverID)
	if err != nil {
		return nil, err
	}
	return contextregistrycore.MCPToolsFromServer(server), nil
}

func ListMCPServerResources(ctx context.Context, hub magicevent.Hub, serverID string) ([]workorchdefinitioncontract.MCPResource, error) {
	server, err := ReadMCPServerView(ctx, hub, serverID)
	if err != nil {
		return nil, err
	}
	return contextregistrycore.MCPResourcesFromServer(server), nil
}

func ListMCPServerPrompts(ctx context.Context, hub magicevent.Hub, serverID string) ([]workorchdefinitioncontract.MCPPrompt, error) {
	server, err := ReadMCPServerView(ctx, hub, serverID)
	if err != nil {
		return nil, err
	}
	return contextregistrycore.MCPPromptsFromServer(server), nil
}
