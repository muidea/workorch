package activationcore

import (
	"slices"
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	mcpmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: mcp_default_ids.go

func DefaultMCPServerIDsFromContextHints(contextHints map[string]any) []string {
	return DefaultIDsFromContextHints(contextHints, "defaultMCPServerIds")
}

func DefaultCapabilityIDsFromContextHints(contextHints map[string]any) []string {
	return DefaultIDsFromContextHints(contextHints, "defaultCapabilityIds")
}

func DefaultIDsFromContextHints(contextHints map[string]any, key string) []string {
	if len(contextHints) == 0 {
		return nil
	}
	ret := make([]string, 0)
	for _, value := range contextHints {
		config, ok := value.(map[string]any)
		if !ok {
			continue
		}
		ret = AppendDefaultIDs(ret, NormalizeStringIDs(stringSliceFromAny(config[key])))
	}
	return ret
}

func AppendDefaultIDs(base []string, defaults []string) []string {
	ret := contextregistrycore.CloneStrings(base)
	for _, id := range defaults {
		id = strings.TrimSpace(id)
		if id == "" || slices.Contains(ret, id) {
			continue
		}
		ret = append(ret, id)
	}
	return ret
}

func NormalizeStringIDs(input []string) []string {
	if len(input) == 0 {
		return nil
	}
	ret := make([]string, 0, len(input))
	seen := map[string]struct{}{}
	for _, item := range input {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		ret = append(ret, item)
	}
	return ret
}

// source: mcp_selection.go

type MCPSelectionContext struct {
	RequestedMCPServerIDs  []string
	DefaultMCPServerIDs    []string
	RequiredMCPServerIDs   []string
	AutoBoundMCPServerIDs  []string
	SelectedMCPServerIDs   []string
	RequestedCapabilityIDs []string
	DefaultCapabilityIDs   []string
	RequiredCapabilityIDs  []string
	AutoBoundCapabilityIDs []string
	SelectedCapabilityIDs  []string
}

func WorkspaceMCPSelectionContext(requestedMCPServerIDs []string, defaultMCPServerIDs []string, requestedCapabilityIDs []string, defaultCapabilityIDs []string, skills []workorchdefinitioncontract.Skill) MCPSelectionContext {
	ret := MCPSelectionContext{
		RequestedMCPServerIDs:  NormalizeStringIDs(requestedMCPServerIDs),
		DefaultMCPServerIDs:    contextregistrycore.CloneStrings(defaultMCPServerIDs),
		RequiredMCPServerIDs:   RequiredMCPServerRefs(skills),
		RequestedCapabilityIDs: NormalizeStringIDs(requestedCapabilityIDs),
		DefaultCapabilityIDs:   contextregistrycore.CloneStrings(defaultCapabilityIDs),
		RequiredCapabilityIDs:  RequiredCapabilityRefs(skills),
	}
	ret.SelectedMCPServerIDs = AppendDefaultIDs(ret.RequestedMCPServerIDs, ret.DefaultMCPServerIDs)
	for _, id := range ret.RequiredMCPServerIDs {
		if !slices.Contains(ret.SelectedMCPServerIDs, id) {
			ret.SelectedMCPServerIDs = append(ret.SelectedMCPServerIDs, id)
			ret.AutoBoundMCPServerIDs = append(ret.AutoBoundMCPServerIDs, id)
		}
	}
	ret.SelectedCapabilityIDs = AppendDefaultIDs(ret.RequestedCapabilityIDs, ret.DefaultCapabilityIDs)
	for _, id := range ret.RequiredCapabilityIDs {
		if !slices.Contains(ret.SelectedCapabilityIDs, id) {
			ret.SelectedCapabilityIDs = append(ret.SelectedCapabilityIDs, id)
			ret.AutoBoundCapabilityIDs = append(ret.AutoBoundCapabilityIDs, id)
		}
	}
	return ret
}

func (c MCPSelectionContext) Context() map[string]any {
	return map[string]any{
		"policy":                 "template_default_and_skill_required_mcp_auto_bind",
		"requestedMCPServerIds":  c.RequestedMCPServerIDs,
		"defaultMCPServerIds":    c.DefaultMCPServerIDs,
		"requiredMCPServerIds":   c.RequiredMCPServerIDs,
		"autoBoundMCPServerIds":  c.AutoBoundMCPServerIDs,
		"selectedMCPServerIds":   c.SelectedMCPServerIDs,
		"requestedCapabilityIds": c.RequestedCapabilityIDs,
		"defaultCapabilityIds":   c.DefaultCapabilityIDs,
		"requiredCapabilityIds":  c.RequiredCapabilityIDs,
		"autoBoundCapabilityIds": c.AutoBoundCapabilityIDs,
		"selectedCapabilityIds":  c.SelectedCapabilityIDs,
	}
}

// source: mcp_skill_requirements.go

func RequiredToolKinds(skills []workorchdefinitioncontract.Skill) []string {
	ret := make([]string, 0)
	seen := map[string]struct{}{}
	for _, skill := range skills {
		for _, kind := range skill.RequiredToolKinds {
			kind = strings.TrimSpace(kind)
			if kind == "" {
				continue
			}
			if _, ok := seen[kind]; ok {
				continue
			}
			seen[kind] = struct{}{}
			ret = append(ret, kind)
		}
	}
	return ret
}

func RequiredMCPServerRefs(skills []workorchdefinitioncontract.Skill) []string {
	ret := make([]string, 0)
	seen := map[string]struct{}{}
	for _, skill := range skills {
		for _, id := range skill.RequiredMCPServerRefs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ret = append(ret, id)
		}
	}
	return ret
}

func RequiredCapabilityRefs(skills []workorchdefinitioncontract.Skill) []string {
	ret := make([]string, 0)
	seen := map[string]struct{}{}
	for _, skill := range skills {
		for _, id := range skill.RequiredCapabilityRefs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ret = append(ret, id)
		}
	}
	return ret
}

func CapabilityCategories(items []*mcpmodel.Capability) []string {
	ret := make([]string, 0)
	seen := map[string]struct{}{}
	for _, item := range items {
		if item == nil {
			continue
		}
		category := strings.TrimSpace(item.Category)
		if category == "" {
			continue
		}
		if _, ok := seen[category]; ok {
			continue
		}
		seen[category] = struct{}{}
		ret = append(ret, category)
	}
	return ret
}

// source: mcp_workspace_server.go

func MCPServerForWorkspace(item *mcpmodel.Server, workspace *workspacemodel.Workspace) *mcpmodel.Server {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Args = contextregistrycore.CloneStrings(item.Args)
	cloned.AllowedTools = contextregistrycore.CloneStrings(item.AllowedTools)
	cloned.AllowedResources = contextregistrycore.CloneStrings(item.AllowedResources)
	cloned.AllowedPrompts = contextregistrycore.CloneStrings(item.AllowedPrompts)
	// Registry environment values are references. Resolution belongs to the MCP
	// execution owner so neither activation nor Runtime snapshots contain a
	// credential value.
	_ = workspace
	cloned.Env = CloneMCPEnvironmentRefs(item.Env)
	return &cloned
}

func CloneMCPEnvironmentRefs(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	ret := make(map[string]string, len(env))
	for key, reference := range env {
		ret[key] = reference
	}
	return ret
}
