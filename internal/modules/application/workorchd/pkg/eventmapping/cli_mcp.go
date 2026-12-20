package eventmapping

import (
	"fmt"
	"sort"
	"strings"

	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func MCPServerMutationDTO(item workorchdefinitioncontract.MCPServerMutation) workorchdevents.CLIMCPServerMutation {
	return workorchdevents.CLIMCPServerMutation{
		ID: item.ID, Name: item.Name, Transport: item.Transport, Endpoint: item.Endpoint,
		Command: item.Command, Args: append([]string(nil), item.Args...), EnvironmentRefs: stringEntries(item.EnvironmentRefs), Enabled: item.Enabled,
		AllowedTools: append([]string(nil), item.AllowedTools...), AllowedResources: append([]string(nil), item.AllowedResources...),
		AllowedPrompts: append([]string(nil), item.AllowedPrompts...), DefaultApprovalPolicy: item.DefaultApprovalPolicy,
		SessionPolicy: item.SessionPolicy, TimeoutMillis: item.TimeoutMillis,
	}
}

func MCPServerMutation(item workorchdevents.CLIMCPServerMutation) (workorchdefinitioncontract.MCPServerMutation, error) {
	env, err := stringMap(item.EnvironmentRefs)
	if err != nil {
		return workorchdefinitioncontract.MCPServerMutation{}, err
	}
	return workorchdefinitioncontract.MCPServerMutation{
		ID: item.ID, Name: item.Name, Transport: item.Transport, Endpoint: item.Endpoint,
		Command: item.Command, Args: append([]string(nil), item.Args...), EnvironmentRefs: env, Enabled: item.Enabled,
		AllowedTools: append([]string(nil), item.AllowedTools...), AllowedResources: append([]string(nil), item.AllowedResources...),
		AllowedPrompts: append([]string(nil), item.AllowedPrompts...), DefaultApprovalPolicy: item.DefaultApprovalPolicy,
		SessionPolicy: item.SessionPolicy, TimeoutMillis: item.TimeoutMillis,
	}, nil
}

func MCPServerDTO(item workorchdefinitioncontract.MCPServer) workorchdevents.CLIMCPServer {
	return workorchdevents.CLIMCPServer(MCPServerMutationDTO(workorchdefinitioncontract.MCPServerMutation(item)))
}

func MCPServerManagement(item workorchdevents.CLIMCPServer) (workorchdefinitioncontract.MCPServer, error) {
	mutation, err := MCPServerMutation(workorchdevents.CLIMCPServerMutation(item))
	if err != nil {
		return workorchdefinitioncontract.MCPServer{}, err
	}
	return workorchdefinitioncontract.MCPServer(mutation), nil
}

func MCPCapabilityDTO(item workorchdefinitioncontract.MCPCapability) (workorchdevents.CLIMCPCapability, error) {
	schema, err := workorcheventpayload.FromMap(item.Schema)
	if err != nil {
		return workorchdevents.CLIMCPCapability{}, err
	}
	return workorchdevents.CLIMCPCapability{
		ID: item.ID, ServerID: item.ServerID, Kind: item.Kind, Name: item.Name, DisplayName: item.DisplayName,
		Description: item.Description, Category: item.Category, Tags: append([]string(nil), item.Tags...), UsageHint: item.UsageHint,
		InputSummary: item.InputSummary, OutputSummary: item.OutputSummary, StageHints: append([]string(nil), item.StageHints...),
		RiskLevel: item.RiskLevel, EffectScope: item.EffectScope, IdempotencyClass: item.IdempotencyClass, ValidationProofApplicability: item.ValidationProofApplicability,
		Schema: schema, URI: item.URI, Enabled: item.Enabled, ApprovalPolicy: item.ApprovalPolicy,
		Source: item.Source, SourceRef: item.SourceRef, Revision: item.Revision,
	}, nil
}

func MCPCapabilityManagement(item workorchdevents.CLIMCPCapability) workorchdefinitioncontract.MCPCapability {
	return workorchdefinitioncontract.MCPCapability{
		ID: item.ID, ServerID: item.ServerID, Kind: item.Kind, Name: item.Name, DisplayName: item.DisplayName,
		Description: item.Description, Category: item.Category, Tags: append([]string(nil), item.Tags...), UsageHint: item.UsageHint,
		InputSummary: item.InputSummary, OutputSummary: item.OutputSummary, StageHints: append([]string(nil), item.StageHints...),
		RiskLevel: item.RiskLevel, EffectScope: item.EffectScope, IdempotencyClass: item.IdempotencyClass, ValidationProofApplicability: item.ValidationProofApplicability,
		Schema: item.Schema.Map(), URI: item.URI, Enabled: item.Enabled, ApprovalPolicy: item.ApprovalPolicy,
		Source: item.Source, SourceRef: item.SourceRef, Revision: item.Revision,
	}
}

func stringEntries(input map[string]string) []workorchdevents.CLIStringEntry {
	if input == nil {
		return nil
	}
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	ret := make([]workorchdevents.CLIStringEntry, 0, len(keys))
	for _, key := range keys {
		ret = append(ret, workorchdevents.CLIStringEntry{Key: key, Value: input[key]})
	}
	return ret
}

func stringMap(input []workorchdevents.CLIStringEntry) (map[string]string, error) {
	if input == nil {
		return nil, nil
	}
	ret := make(map[string]string, len(input))
	for _, entry := range input {
		key := strings.TrimSpace(entry.Key)
		if key == "" {
			return nil, fmt.Errorf("%w: MCP environment key is required", common.ErrInvalidArgument)
		}
		if _, exists := ret[key]; exists {
			return nil, fmt.Errorf("%w: duplicate MCP environment key %q", common.ErrInvalidArgument, key)
		}
		ret[key] = entry.Value
	}
	return ret, nil
}
