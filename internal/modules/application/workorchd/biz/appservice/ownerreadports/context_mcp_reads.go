package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	mcpevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	mcpmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadMCPServerByOwnerCommand(ctx context.Context, hub magicevent.Hub, id common.MCPServerID) (*mcpmodel.Server, error) {
	if hub == nil || id == "" {
		return nil, common.ErrInvalidArgument
	}
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Catalog != nil {
		item, readErr := views.Catalog.GetMCPServer(ctx, id)
		if readErr != nil {
			return nil, readErr
		}
		return mcpServerModelFromRecord(item), nil
	}
	event := magicevent.NewEventWithContext(mcpevents.TopicMCPCommandGetServer, sourceModule, mcpevents.CommandDestination, magicevent.NewHeader(), ctx, mcpevents.GetServerCommand{ServerID: id})
	ownerevent.BindLane(event, mcpevents.Contracts(), mcpevents.TopicMCPCommandGetServer, "mcp_server", string(id), "", "", "")
	result, err := ownerevent.MCP[mcpevents.GetServerResult](hub.Send(event), mcpevents.TopicMCPCommandGetServer)
	if err != nil {
		return nil, err
	}
	if result.Server == nil {
		return nil, common.ErrInvalidArgument
	}
	return result.Server.Model()
}

func ReadMCPCapabilityByOwnerCommand(ctx context.Context, hub magicevent.Hub, id common.MCPCapabilityID) (*mcpmodel.Capability, error) {
	if hub == nil || id == "" {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	item, err := views.Catalog.GetMCPCapability(ctx, id)
	if err != nil {
		return nil, err
	}
	return mcpCapabilityModelFromRecord(item), nil
}

func ReadMCPSelectionSnapshot(ctx context.Context, hub magicevent.Hub, serverIDs []string, capabilityIDs []string) ([]*mcpmodel.Server, []*mcpmodel.Capability, string, error) {
	if hub == nil {
		return nil, nil, "", common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, nil, "", err
	}
	if views.Catalog == nil {
		return nil, nil, "", common.ErrNotFound
	}
	snapshot, err := views.Catalog.ReadMCPSelectionSnapshot(ctx, serverIDs, capabilityIDs)
	if err != nil {
		return nil, nil, "", err
	}
	servers := make([]*mcpmodel.Server, 0, len(snapshot.Servers))
	for _, item := range snapshot.Servers {
		servers = append(servers, mcpServerModelFromRecord(item))
	}
	capabilities := make([]*mcpmodel.Capability, 0, len(snapshot.Capabilities))
	for _, item := range snapshot.Capabilities {
		capabilities = append(capabilities, mcpCapabilityModelFromRecord(item))
	}
	return servers, capabilities, snapshot.SnapshotHash, nil
}

func mcpServerModelFromRecord(item workorchprojectioncontract.MCPServerRecord) *mcpmodel.Server {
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

func mcpCapabilityModelFromRecord(item workorchprojectioncontract.MCPCapabilityRecord) *mcpmodel.Capability {
	cloned := item.Clone()
	return &mcpmodel.Capability{
		ID:                           cloned.ID,
		ServerID:                     cloned.ServerID,
		Kind:                         cloned.Kind,
		Name:                         cloned.Name,
		DisplayName:                  cloned.DisplayName,
		Description:                  cloned.Description,
		Category:                     cloned.Category,
		Tags:                         cloned.Tags,
		UsageHint:                    cloned.UsageHint,
		InputSummary:                 cloned.InputSummary,
		OutputSummary:                cloned.OutputSummary,
		StageHints:                   cloned.StageHints,
		RiskLevel:                    cloned.RiskLevel,
		EffectScope:                  cloned.EffectScope,
		IdempotencyClass:             cloned.IdempotencyClass,
		ValidationProofApplicability: cloned.ValidationProofApplicability,
		Schema:                       cloned.Schema,
		URI:                          cloned.URI,
		Enabled:                      cloned.Enabled,
		ApprovalPolicy:               cloned.ApprovalPolicy,
		Source:                       cloned.Source,
		SourceRef:                    cloned.SourceRef,
		Revision:                     cloned.Revision,
	}
}
