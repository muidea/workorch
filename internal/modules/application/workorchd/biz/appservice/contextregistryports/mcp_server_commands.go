package contextregistryports

import (
	"context"
	"maps"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	mcpevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	mcpmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func CreateMCPServer(ctx context.Context, hub magicevent.Hub, cmd workorchdefinitioncontract.MCPServerMutation) (workorchdefinitioncontract.MCPServer, error) {
	if hub == nil {
		return workorchdefinitioncontract.MCPServer{}, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(mcpevents.TopicMCPCommandCreateServer, sourceModule, mcpevents.CommandDestination, magicevent.NewHeader(), ctx, mcpevents.CreateServerCommand(mcpServerCommandFromMutation(cmd)))
	ownerevent.BindLane(event, mcpevents.Contracts(), mcpevents.TopicMCPCommandCreateServer, "mcp_server", cmd.ID, "", "", "")
	result, err := ownerevent.MCP[mcpevents.CreateServerResult](hub.Send(event), mcpevents.TopicMCPCommandCreateServer)
	if err != nil {
		return workorchdefinitioncontract.MCPServer{}, err
	}
	return mcpServerFromEventDTO(result.Server)
}

func UpdateMCPServer(ctx context.Context, hub magicevent.Hub, cmd workorchdefinitioncontract.MCPServerMutation) (workorchdefinitioncontract.MCPServer, error) {
	if cmd.EnvironmentRefs == nil {
		existing, err := ReadMCPServer(ctx, hub, cmd.ID)
		if err != nil {
			return workorchdefinitioncontract.MCPServer{}, err
		}
		cmd.EnvironmentRefs = maps.Clone(existing.Env)
	}
	if hub == nil {
		return workorchdefinitioncontract.MCPServer{}, common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(mcpevents.TopicMCPCommandUpdateServer, sourceModule, mcpevents.CommandDestination, magicevent.NewHeader(), ctx, mcpevents.UpdateServerCommand(mcpServerCommandFromMutation(cmd)))
	ownerevent.BindLane(event, mcpevents.Contracts(), mcpevents.TopicMCPCommandUpdateServer, "mcp_server", cmd.ID, "", "", "")
	result, err := ownerevent.MCP[mcpevents.UpdateServerResult](hub.Send(event), mcpevents.TopicMCPCommandUpdateServer)
	if err != nil {
		return workorchdefinitioncontract.MCPServer{}, err
	}
	return mcpServerFromEventDTO(result.Server)
}

func UpdateMCPServerByID(ctx context.Context, hub magicevent.Hub, serverID string, cmd workorchdefinitioncontract.MCPServerMutation) (workorchdefinitioncontract.MCPServer, error) {
	serverID = strings.TrimSpace(serverID)
	cmd.ID = strings.TrimSpace(cmd.ID)
	if serverID == "" {
		return workorchdefinitioncontract.MCPServer{}, common.ErrInvalidArgument
	}
	if cmd.ID != "" && cmd.ID != serverID {
		return workorchdefinitioncontract.MCPServer{}, common.ErrInvalidArgument
	}
	cmd.ID = serverID
	return UpdateMCPServer(ctx, hub, cmd)
}

func ListMCPServers(ctx context.Context, hub magicevent.Hub) ([]workorchdefinitioncontract.MCPServer, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	items, err := views.Catalog.ListMCPServers(ctx)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchdefinitioncontract.MCPServer, 0, len(items))
	for _, item := range items {
		ret = append(ret, mcpServerFromReadRecord(item))
	}
	return ret, nil
}

func ReadMCPServer(ctx context.Context, hub magicevent.Hub, serverID string) (*mcpmodel.Server, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Catalog != nil {
		item, readErr := views.Catalog.GetMCPServer(ctx, common.MCPServerID(serverID))
		if readErr != nil {
			return nil, readErr
		}
		return mcpServerModelFromReadRecord(item), nil
	}
	event := magicevent.NewEventWithContext(mcpevents.TopicMCPCommandGetServer, sourceModule, mcpevents.CommandDestination, magicevent.NewHeader(), ctx, mcpevents.GetServerCommand{ServerID: common.MCPServerID(serverID)})
	ownerevent.BindLane(event, mcpevents.Contracts(), mcpevents.TopicMCPCommandGetServer, "mcp_server", serverID, "", "", "")
	result, err := ownerevent.MCP[mcpevents.GetServerResult](hub.Send(event), mcpevents.TopicMCPCommandGetServer)
	if err != nil {
		return nil, err
	}
	if result.Server == nil {
		return nil, common.ErrInvalidArgument
	}
	return result.Server.Model()
}

func ReadMCPServerView(ctx context.Context, hub magicevent.Hub, serverID string) (workorchdefinitioncontract.MCPServer, error) {
	item, err := ReadMCPServer(ctx, hub, serverID)
	if err != nil {
		return workorchdefinitioncontract.MCPServer{}, err
	}
	return contextregistrycore.MapMCPServer(item), nil
}

func mcpServerFromReadRecord(item workorchprojectioncontract.MCPServerRecord) workorchdefinitioncontract.MCPServer {
	cloned := item.Clone()
	return workorchdefinitioncontract.MCPServer{
		ID:                    string(cloned.ID),
		Name:                  cloned.Name,
		Transport:             cloned.Transport,
		Endpoint:              cloned.Endpoint,
		Command:               cloned.Command,
		Args:                  cloned.Args,
		EnvironmentRefs:       cloned.Env,
		Enabled:               cloned.Enabled,
		AllowedTools:          cloned.AllowedTools,
		AllowedResources:      cloned.AllowedResources,
		AllowedPrompts:        cloned.AllowedPrompts,
		DefaultApprovalPolicy: cloned.DefaultApprovalPolicy,
		SessionPolicy:         cloned.SessionPolicy,
		TimeoutMillis:         cloned.TimeoutMillis,
	}
}

func mcpServerModelFromReadRecord(item workorchprojectioncontract.MCPServerRecord) *mcpmodel.Server {
	cloned := item.Clone()
	return &mcpmodel.Server{
		ID:                    cloned.ID,
		Name:                  cloned.Name,
		Transport:             cloned.Transport,
		Endpoint:              cloned.Endpoint,
		Command:               cloned.Command,
		Args:                  cloned.Args,
		Env:                   cloned.Env,
		Enabled:               cloned.Enabled,
		AllowedTools:          cloned.AllowedTools,
		AllowedResources:      cloned.AllowedResources,
		AllowedPrompts:        cloned.AllowedPrompts,
		DefaultApprovalPolicy: cloned.DefaultApprovalPolicy,
		SessionPolicy:         cloned.SessionPolicy,
		TimeoutMillis:         cloned.TimeoutMillis,
	}
}

func mcpServerFromEventDTO(server *mcpevents.MCPServer) (workorchdefinitioncontract.MCPServer, error) {
	if server == nil {
		return workorchdefinitioncontract.MCPServer{}, common.ErrInvalidArgument
	}
	item, err := server.Model()
	if err != nil {
		return workorchdefinitioncontract.MCPServer{}, err
	}
	return contextregistrycore.MapMCPServer(item), nil
}
