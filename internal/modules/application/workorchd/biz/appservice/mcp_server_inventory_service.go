package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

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
