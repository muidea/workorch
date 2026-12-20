package contextregistrycore

import (
	mcpmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
)

// source: mappers_mcp.go

func MapMCPServer(item *mcpmodel.Server) workorchdefinitioncontract.MCPServer {
	if item == nil {
		return workorchdefinitioncontract.MCPServer{}
	}
	return workorchdefinitioncontract.MCPServer{
		ID:                    string(item.ID),
		Name:                  item.Name,
		Transport:             item.Transport,
		Endpoint:              item.Endpoint,
		Command:               item.Command,
		Args:                  CloneStrings(item.Args),
		EnvironmentRefs:       CloneStringMap(item.Env),
		Enabled:               item.Enabled,
		AllowedTools:          CloneStrings(item.AllowedTools),
		AllowedResources:      CloneStrings(item.AllowedResources),
		AllowedPrompts:        CloneStrings(item.AllowedPrompts),
		DefaultApprovalPolicy: item.DefaultApprovalPolicy,
		SessionPolicy:         item.SessionPolicy,
		TimeoutMillis:         item.TimeoutMillis,
	}
}

func MCPToolsFromServer(server workorchdefinitioncontract.MCPServer) []workorchdefinitioncontract.MCPTool {
	ret := make([]workorchdefinitioncontract.MCPTool, 0, len(server.AllowedTools))
	for _, tool := range server.AllowedTools {
		ret = append(ret, workorchdefinitioncontract.MCPTool{ServerID: server.ID, Name: tool})
	}
	return ret
}

func MCPResourcesFromServer(server workorchdefinitioncontract.MCPServer) []workorchdefinitioncontract.MCPResource {
	ret := make([]workorchdefinitioncontract.MCPResource, 0, len(server.AllowedResources))
	for _, resource := range server.AllowedResources {
		ret = append(ret, workorchdefinitioncontract.MCPResource{ServerID: server.ID, URI: resource})
	}
	return ret
}

func MCPPromptsFromServer(server workorchdefinitioncontract.MCPServer) []workorchdefinitioncontract.MCPPrompt {
	ret := make([]workorchdefinitioncontract.MCPPrompt, 0, len(server.AllowedPrompts))
	for _, prompt := range server.AllowedPrompts {
		ret = append(ret, workorchdefinitioncontract.MCPPrompt{ServerID: server.ID, Name: prompt})
	}
	return ret
}

func MapMCPCapability(item *mcpmodel.Capability) workorchdefinitioncontract.MCPCapability {
	if item == nil {
		return workorchdefinitioncontract.MCPCapability{}
	}
	return workorchdefinitioncontract.MCPCapability{
		ID:                           string(item.ID),
		ServerID:                     string(item.ServerID),
		Kind:                         item.Kind,
		Name:                         item.Name,
		DisplayName:                  item.DisplayName,
		Description:                  item.Description,
		Category:                     item.Category,
		Tags:                         CloneStrings(item.Tags),
		UsageHint:                    item.UsageHint,
		InputSummary:                 item.InputSummary,
		OutputSummary:                item.OutputSummary,
		StageHints:                   CloneStrings(item.StageHints),
		RiskLevel:                    item.RiskLevel,
		EffectScope:                  item.EffectScope,
		IdempotencyClass:             item.IdempotencyClass,
		ValidationProofApplicability: item.ValidationProofApplicability,
		Schema:                       item.Schema.Map(),
		URI:                          item.URI,
		Enabled:                      item.Enabled,
		ApprovalPolicy:               item.ApprovalPolicy,
		Source:                       item.Source,
		SourceRef:                    item.SourceRef,
		Revision:                     item.Revision,
	}
}

// source: types_mcp.go

type MCPCapabilityQuery struct {
	ServerID  string
	Kind      string
	Category  string
	Stage     string
	RiskLevel string
	Enabled   *bool
	Query     string
}

// source: types_soul_skill.go

const (
	SkillSourceWorkOrchRegistry = workorchgovernancecontract.SourceWorkOrchRegistry
	SkillScopeWorkOrchRegistry  = workorchgovernancecontract.ScopeGlobal
	SkillManagedBy              = "workorch"
)

type SkillQuery struct {
	WorkspaceID string
}

func FirstSkillQuery(query []SkillQuery) SkillQuery {
	if len(query) == 0 {
		return SkillQuery{}
	}
	return query[0]
}
