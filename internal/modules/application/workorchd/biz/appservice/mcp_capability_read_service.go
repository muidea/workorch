package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistryports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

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
