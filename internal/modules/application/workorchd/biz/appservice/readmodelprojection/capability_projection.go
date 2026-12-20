package readmodelprojection

import (
	"net/url"
	"slices"
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	mcpmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: capability_default_id.go

func defaultRuntimeCapabilityID(serverID string, kind string, name string) string {
	return strings.TrimSpace(serverID) + ":" + strings.TrimSpace(kind) + ":" + url.PathEscape(strings.TrimSpace(name))
}

// source: capability_operation_identity.go

func runtimeCapabilityKindAndName(operation string, source map[string]any) (string, string) {
	switch operation {
	case "mcp/tool_call":
		return mcpmodel.CapabilityKindTool, readModelStringValue(source["tool"])
	case "mcp/resource_read":
		return mcpmodel.CapabilityKindResource, readModelStringValue(source["uri"])
	case "mcp/prompt_get":
		return mcpmodel.CapabilityKindPrompt, readModelStringValue(source["prompt"])
	default:
		return "", ""
	}
}

// source: capability_projection.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: capability_catalog.go

func runtimeCapabilityCatalogFromItems(items []*mcpmodel.Capability) map[string]projectioncontract.RuntimeCapability {
	if items == nil {
		return nil
	}
	ret := make(map[string]projectioncontract.RuntimeCapability, len(items))
	for _, item := range items {
		capability := runtimeCapabilityFromModel(item)
		if capability.ID == "" {
			continue
		}
		ret[capability.ID] = capability
	}
	return ret
}

// source: capability_mapping.go

func runtimeCapabilityFromModel(item *mcpmodel.Capability) projectioncontract.RuntimeCapability {
	if item == nil {
		return projectioncontract.RuntimeCapability{}
	}
	return projectioncontract.RuntimeCapability{
		ID:             string(item.ID),
		ServerID:       string(item.ServerID),
		Kind:           item.Kind,
		Name:           item.Name,
		DisplayName:    firstNonEmptyTimelineString(item.DisplayName, item.Name, string(item.ID)),
		Description:    item.Description,
		Category:       item.Category,
		Tags:           cloneReadModelStringSlice(item.Tags),
		RiskLevel:      item.RiskLevel,
		Enabled:        item.Enabled,
		ApprovalPolicy: item.ApprovalPolicy,
		Status:         availabilityStatus(item),
	}
}

func availabilityStatus(item *mcpmodel.Capability) string {
	if item != nil && item.Enabled {
		return "enabled"
	}
	return "disabled"
}

// source: selected_capabilities.go

func selectedRuntimeCapabilitiesFromRun(run *runmodel.Run, catalog map[string]projectioncontract.RuntimeCapability) []projectioncontract.RuntimeCapability {
	if run == nil || run.RuntimeBootstrap == nil {
		return nil
	}
	activation := run.RuntimeBootstrap.Activation.Normalized()
	ret := make([]projectioncontract.RuntimeCapability, 0, len(activation.MCPCapabilities))
	seen := map[string]struct{}{}
	for _, value := range activation.MCPCapabilities {
		id := string(value.ID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		item, ok := catalog[id]
		if !ok {
			item = projectioncontract.RuntimeCapability{
				ID: id, ServerID: string(value.ServerID), Kind: value.Kind, Name: value.Name,
				DisplayName: firstNonEmptyTimelineString(value.DisplayName, value.Name, id), Description: value.Description,
				Category: value.Category, Tags: cloneReadModelStringSlice(value.Tags), RiskLevel: value.RiskLevel,
				Enabled: value.Enabled, ApprovalPolicy: value.ApprovalPolicy, Status: value.Status,
			}
		}
		ret = append(ret, item)
		seen[id] = struct{}{}
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: used_capabilities.go

func usedRuntimeCapabilities(snapshot readmodelcore.RunSnapshotState, run *runmodel.Run, catalog map[string]projectioncontract.RuntimeCapability) []projectioncontract.RuntimeCapability {
	selected := runtimeCapabilityIndex(snapshot.SelectedCapabilities)
	used := map[string]projectioncontract.RuntimeCapability{}
	order := make([]string, 0)
	if len(snapshot.ToolCalls) > 0 {
		for _, toolCall := range snapshot.ToolCalls {
			identity := runtimeCapabilityIdentity(toolCall)
			if identity.ID == "" {
				continue
			}
			if _, exists := used[identity.ID]; !exists {
				order = append(order, identity.ID)
			}
			used[identity.ID] = mergeUsedRuntimeCapability(used[identity.ID], identity, catalog, selected, toolCall.ID, toolCall.StepID)
		}
	} else if run != nil && run.RuntimeState != nil {
		for _, dispatch := range run.RuntimeState.CompletedDispatches {
			if dispatch.State != runtimecontract.RuntimeDispatchStateCommitted {
				continue
			}
			for _, operation := range runtimeCandidateOperations(dispatch.Candidate) {
				if !slices.Contains(dispatch.CompletedOperationIDs, operation.ID) {
					continue
				}
				identity := runtimeCapabilityIdentityFromOperation(operation)
				if identity.ID == "" {
					continue
				}
				if _, exists := used[identity.ID]; !exists {
					order = append(order, identity.ID)
				}
				evidenceRef := orchestratorRuntimeOperationEvidenceRef(dispatch.ID, operation.ID)
				used[identity.ID] = mergeUsedRuntimeCapability(used[identity.ID], identity, catalog, selected, evidenceRef, dispatch.Transaction.AuthoritySnapshotID)
			}
		}
	}
	ret := make([]projectioncontract.RuntimeCapability, 0, len(order))
	for _, id := range order {
		ret = append(ret, used[id])
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func runtimeCandidateOperations(candidate runtimecontract.RuntimeCandidate) []runtimecontract.RuntimeOperation {
	ret := make([]runtimecontract.RuntimeOperation, 0)
	if candidate.StateChange != nil {
		for _, item := range candidate.StateChange.Operations {
			ret = append(ret, item.Operation)
		}
	}
	if candidate.Validation != nil {
		for _, item := range candidate.Validation.Operations {
			ret = append(ret, item.Operation)
		}
	}
	return ret
}

func runtimeCapabilityIdentityFromOperation(operation runtimecontract.RuntimeOperation) projectioncontract.RuntimeCapability {
	source := map[string]any{"operation": operation.Kind}
	for _, parameter := range operation.Parameters {
		name := strings.TrimSpace(parameter.Name)
		if name == "" || parameter.String == nil {
			continue
		}
		source[name] = strings.TrimSpace(*parameter.String)
	}
	serverID := readModelStringValue(source["serverId"])
	kind, name := runtimeCapabilityKindAndName(operation.Kind, source)
	if serverID == "" || kind == "" || name == "" {
		return projectioncontract.RuntimeCapability{}
	}
	return projectioncontract.RuntimeCapability{
		ID: defaultRuntimeCapabilityID(serverID, kind, name), ServerID: serverID,
		Kind: kind, Name: name, DisplayName: name,
	}
}
