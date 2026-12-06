package contextregistryports

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	mcpcommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	mcpevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	mcpmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func CreateMCPCapability(ctx context.Context, hub magicevent.Hub, cmd workorchdefinitioncontract.MCPCapabilityMutation) (workorchdefinitioncontract.MCPCapability, error) {
	if hub == nil {
		return workorchdefinitioncontract.MCPCapability{}, common.ErrInvalidArgument
	}
	command, err := mcpCapabilityCommandFromMutation(cmd)
	if err != nil {
		return workorchdefinitioncontract.MCPCapability{}, err
	}
	event := magicevent.NewEventWithContext(mcpevents.TopicMCPCommandCreateCapability, sourceModule, mcpevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	ownerevent.BindLane(event, mcpevents.Contracts(), mcpevents.TopicMCPCommandCreateCapability, "mcp_capability", cmd.ID, "", "", "")
	result, err := ownerevent.MCP[mcpevents.CreateCapabilityResult](hub.Send(event), mcpevents.TopicMCPCommandCreateCapability)
	if err != nil {
		return workorchdefinitioncontract.MCPCapability{}, err
	}
	return mcpCapabilityFromEventModel(result.Capability)
}

func UpdateMCPCapability(ctx context.Context, hub magicevent.Hub, cmd workorchdefinitioncontract.MCPCapabilityMutation) (workorchdefinitioncontract.MCPCapability, error) {
	if hub == nil {
		return workorchdefinitioncontract.MCPCapability{}, common.ErrInvalidArgument
	}
	command, err := mcpCapabilityCommandFromMutation(cmd)
	if err != nil {
		return workorchdefinitioncontract.MCPCapability{}, err
	}
	event := magicevent.NewEventWithContext(mcpevents.TopicMCPCommandUpdateCapability, sourceModule, mcpevents.CommandDestination, magicevent.NewHeader(), ctx, mcpevents.UpdateCapabilityCommand(command))
	ownerevent.BindLane(event, mcpevents.Contracts(), mcpevents.TopicMCPCommandUpdateCapability, "mcp_capability", cmd.ID, "", "", "")
	result, err := ownerevent.MCP[mcpevents.UpdateCapabilityResult](hub.Send(event), mcpevents.TopicMCPCommandUpdateCapability)
	if err != nil {
		return workorchdefinitioncontract.MCPCapability{}, err
	}
	return mcpCapabilityFromEventModel(result.Capability)
}

func UpdateMCPCapabilityByID(ctx context.Context, hub magicevent.Hub, capabilityID string, cmd workorchdefinitioncontract.MCPCapabilityMutation) (workorchdefinitioncontract.MCPCapability, error) {
	capabilityID = strings.TrimSpace(capabilityID)
	cmd.ID = strings.TrimSpace(cmd.ID)
	if capabilityID == "" {
		return workorchdefinitioncontract.MCPCapability{}, common.ErrInvalidArgument
	}
	if cmd.ID != "" && cmd.ID != capabilityID {
		return workorchdefinitioncontract.MCPCapability{}, common.ErrInvalidArgument
	}
	cmd.ID = capabilityID
	return UpdateMCPCapability(ctx, hub, cmd)
}

func ReadMCPCapability(ctx context.Context, hub magicevent.Hub, capabilityID string) (workorchdefinitioncontract.MCPCapability, error) {
	if hub == nil {
		return workorchdefinitioncontract.MCPCapability{}, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return workorchdefinitioncontract.MCPCapability{}, err
	}
	if views.Catalog == nil {
		return workorchdefinitioncontract.MCPCapability{}, common.ErrNotFound
	}
	item, err := views.Catalog.GetMCPCapability(ctx, common.MCPCapabilityID(capabilityID))
	if err != nil {
		return workorchdefinitioncontract.MCPCapability{}, err
	}
	return mcpCapabilityFromReadRecord(item), nil
}

func ListMCPCapabilities(ctx context.Context, hub magicevent.Hub, query contextregistrycore.MCPCapabilityQuery) ([]workorchdefinitioncontract.MCPCapability, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	normalized, err := normalizeMCPCapabilityQuery(query)
	if err != nil {
		return nil, err
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Catalog == nil {
		return nil, common.ErrNotFound
	}
	items, err := views.Catalog.ListMCPCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchdefinitioncontract.MCPCapability, 0, len(items))
	for _, item := range items {
		if !matchesMCPCapabilityQuery(item, normalized) {
			continue
		}
		ret = append(ret, mcpCapabilityFromReadRecord(item))
	}
	return ret, nil
}

func normalizeMCPCapabilityQuery(query contextregistrycore.MCPCapabilityQuery) (contextregistrycore.MCPCapabilityQuery, error) {
	query.ServerID = strings.TrimSpace(query.ServerID)
	query.Kind = strings.TrimSpace(query.Kind)
	query.Category = strings.TrimSpace(query.Category)
	query.Stage = strings.TrimSpace(query.Stage)
	query.RiskLevel = strings.TrimSpace(query.RiskLevel)
	query.Query = strings.TrimSpace(query.Query)
	if !validBoundedQueryString(query.ServerID, mcpcommon.MaxIDBytes) ||
		(query.Kind != "" && query.Kind != mcpmodel.CapabilityKindTool && query.Kind != mcpmodel.CapabilityKindResource && query.Kind != mcpmodel.CapabilityKindPrompt) ||
		!validBoundedQueryString(query.Category, mcpcommon.MaxNameBytes) ||
		!validBoundedQueryString(query.Stage, mcpcommon.MaxNameBytes) ||
		!validBoundedQueryString(query.RiskLevel, mcpcommon.MaxNameBytes) ||
		!validBoundedQueryString(query.Query, mcpcommon.MaxQueryBytes) {
		return contextregistrycore.MCPCapabilityQuery{}, common.ErrInvalidArgument
	}
	return query, nil
}

func validBoundedQueryString(value string, maxBytes int) bool {
	return utf8.ValidString(value) && len(value) <= maxBytes
}

func matchesMCPCapabilityQuery(item workorchprojectioncontract.MCPCapabilityRecord, query contextregistrycore.MCPCapabilityQuery) bool {
	if query.ServerID != "" && string(item.ServerID) != query.ServerID {
		return false
	}
	if query.Kind != "" && item.Kind != query.Kind {
		return false
	}
	if query.Category != "" && item.Category != query.Category {
		return false
	}
	if query.RiskLevel != "" && item.RiskLevel != query.RiskLevel {
		return false
	}
	if query.Enabled != nil && item.Enabled != *query.Enabled {
		return false
	}
	if query.Stage != "" && !slices.Contains(item.StageHints, query.Stage) {
		return false
	}
	if query.Query == "" {
		return true
	}
	q := strings.ToLower(query.Query)
	values := []string{
		string(item.ID), string(item.ServerID), item.Kind, item.Name, item.DisplayName,
		item.Description, item.Category, item.UsageHint, item.InputSummary,
		item.OutputSummary, item.RiskLevel, item.Source, item.SourceRef,
	}
	values = append(values, item.Tags...)
	values = append(values, item.StageHints...)
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), q) {
			return true
		}
	}
	return false
}

func mcpCapabilityFromReadRecord(item workorchprojectioncontract.MCPCapabilityRecord) workorchdefinitioncontract.MCPCapability {
	cloned := item.Clone()
	return workorchdefinitioncontract.MCPCapability{
		ID:                           string(cloned.ID),
		ServerID:                     string(cloned.ServerID),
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
		Schema:                       cloned.Schema.Map(),
		URI:                          cloned.URI,
		Enabled:                      cloned.Enabled,
		ApprovalPolicy:               cloned.ApprovalPolicy,
		Source:                       cloned.Source,
		SourceRef:                    cloned.SourceRef,
		Revision:                     cloned.Revision,
	}
}

func mcpCapabilityFromEventModel(capability *mcpmodel.Capability) (workorchdefinitioncontract.MCPCapability, error) {
	if capability == nil {
		return workorchdefinitioncontract.MCPCapability{}, common.ErrInvalidArgument
	}
	return contextregistrycore.MapMCPCapability(capability), nil
}
