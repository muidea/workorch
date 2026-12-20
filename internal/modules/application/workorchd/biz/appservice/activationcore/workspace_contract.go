package activationcore

import (
	"context"
	"sort"
	"strings"

	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/runtimeprofiledecode"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

// source: workspace_contract.go

type WorkspaceTemplateReader interface {
	Get(context.Context, string) (*workspacemodel.WorkspaceTemplate, error)
	List(context.Context) ([]*workspacemodel.WorkspaceTemplate, error)
}

func WorkspaceExecutionContract(ctx context.Context, templates WorkspaceTemplateReader, workspace *workspacemodel.Workspace) map[string]any {
	return workspaceExecutionContractFromHints(WorkspaceExecutionContractHints(ctx, templates, workspace))
}

// WorkspaceExecutionContractForTemplate compiles Runtime policy from the exact
// Template snapshot already selected by Definition admission. It intentionally
// has no reader argument, so activation cannot observe a newer live Template
// while compiling the same startup input.
func WorkspaceExecutionContractForTemplate(workspace *workspacemodel.Workspace, template *workspacemodel.WorkspaceTemplate) map[string]any {
	if workspace == nil {
		return workspaceExecutionContractFromHints(nil)
	}
	var templateHints map[string]any
	if template != nil {
		templateHints = cloneContextMapDeep(template.ContextHints.Map())
	}
	workspaceHints := cloneContextMapDeep(workspace.ContextHints.Map())
	return workspaceExecutionContractFromHints(MergeTemplateWorkspaceContextHintsForExecutionContract(templateHints, workspaceHints))
}

func workspaceExecutionContractFromHints(hints map[string]any) map[string]any {
	contract := map[string]any{
		"stateChangePolicy": "allowed_but_not_required",
	}
	if value, ok := hints["stateChangePolicy"].(string); ok && strings.TrimSpace(value) != "" {
		contract["stateChangePolicy"] = strings.TrimSpace(value)
	}
	if profileContracts, ok := hints["profileContracts"].(map[string]any); ok && len(profileContracts) > 0 {
		contract["profileContracts"] = cloneContextValue(profileContracts)
	}
	if policies, ok := hints["capabilityUsagePolicies"].([]any); ok && len(policies) > 0 {
		contract["capabilityUsagePolicies"] = cloneContextValue(policies)
	}
	if policies, ok := hints["validationPolicies"].([]any); ok && len(policies) > 0 {
		contract["validationPolicies"] = cloneContextValue(policies)
	}
	if runtimeRepair, ok := hints["runtimeRepair"].(map[string]any); ok && len(runtimeRepair) > 0 {
		contract["runtimeRepair"] = cloneContextValue(runtimeRepair)
	}
	if policy, ok := hints["acceptanceSlicePolicy"].(map[string]any); ok && len(policy) > 0 {
		contract["acceptanceSlicePolicy"] = cloneContextValue(policy)
	}
	if policy, ok := hints["templateStagePolicies"].(map[string]any); ok && len(policy) > 0 {
		contract["templateStagePolicies"] = cloneContextValue(policy)
	}
	return contract
}

func WorkspaceExecutionContractHints(ctx context.Context, templates WorkspaceTemplateReader, workspace *workspacemodel.Workspace) map[string]any {
	if workspace == nil {
		return nil
	}
	workspaceHints := cloneContextMapDeep(workspace.ContextHints.Map())
	templateHints := MatchingWorkspaceTemplateContextHints(ctx, templates, workspace)
	if len(templateHints) == 0 {
		return workspaceHints
	}
	return MergeTemplateWorkspaceContextHintsForExecutionContract(templateHints, workspaceHints)
}

// source: workspace_contract_merge.go

func MergeTemplateWorkspaceContextHintsForExecutionContract(templateHints map[string]any, workspaceHints map[string]any) map[string]any {
	return runtimeprofiledecode.MergeTemplateWorkspaceContextHintsForExecutionContract(templateHints, workspaceHints)
}

func MergeTemplateWorkspaceProfileContracts(templateProfiles map[string]any, workspaceProfiles map[string]any) map[string]any {
	return runtimeprofiledecode.MergeTemplateWorkspaceProfileContracts(templateProfiles, workspaceProfiles)
}

// MergeTemplateWorkspaceEvidencePolicies preserves the template policies while
// letting a workspace-owned declaration replace a policy with the same ID.
// The result is deterministic and retains policies without an ID in their
// original owner order. It is a pure configuration merge: no Run, activation,
// or Runtime state is read or changed here.
func MergeTemplateWorkspaceEvidencePolicies(templatePolicies, workspacePolicies []workorcheventpayload.Payload) []workorcheventpayload.Payload {
	merged := make(map[string]workorcheventpayload.Payload, len(templatePolicies)+len(workspacePolicies))
	unnamed := make([]workorcheventpayload.Payload, 0, len(templatePolicies)+len(workspacePolicies))
	for _, policy := range append(workorcheventpayload.CloneSlice(templatePolicies), workorcheventpayload.CloneSlice(workspacePolicies)...) {
		id, _ := policy.String("id")
		id = strings.TrimSpace(id)
		if id == "" {
			unnamed = append(unnamed, policy.Clone())
			continue
		}
		merged[id] = policy.Clone()
	}
	ids := make([]string, 0, len(merged))
	for id := range merged {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	ret := make([]workorcheventpayload.Payload, 0, len(ids)+len(unnamed))
	for _, id := range ids {
		ret = append(ret, merged[id].Clone())
	}
	return append(ret, unnamed...)
}

func MergeTemplateWorkspaceProfileContract(templateProfile map[string]any, workspaceProfile map[string]any) map[string]any {
	return runtimeprofiledecode.MergeTemplateWorkspaceProfileContract(templateProfile, workspaceProfile)
}

func contextMapSliceValue(value any) []map[string]any {
	return runtimeprofiledecode.MapSlice(value)
}

// source: workspace_contract_templates.go

func MatchingWorkspaceTemplateContextHints(ctx context.Context, templates WorkspaceTemplateReader, workspace *workspacemodel.Workspace) map[string]any {
	if ctx == nil || templates == nil || workspace == nil {
		return nil
	}
	if templateID := strings.TrimSpace(workspace.TemplateID); templateID != "" {
		item, err := templates.Get(ctx, templateID)
		if err == nil && item != nil {
			return cloneContextMapDeep(item.ContextHints.Map())
		}
		return nil
	}
	items, err := templates.List(ctx)
	if err != nil {
		return nil
	}
	var selected map[string]any
	for _, item := range items {
		if item == nil || len(item.ContextHints.Fields) == 0 {
			continue
		}
		if !WorkspaceMatchesTemplateRouting(workspace, item) {
			continue
		}
		selected = cloneContextMapDeep(item.ContextHints.Map())
	}
	return selected
}

func WorkspaceMatchesTemplateRouting(workspace *workspacemodel.Workspace, template *workspacemodel.WorkspaceTemplate) bool {
	if workspace == nil || template == nil {
		return false
	}
	if strings.TrimSpace(template.DefaultSoulID) == "" && len(template.SoulBindings) == 0 {
		return false
	}
	if string(workspace.DefaultSoulID) != strings.TrimSpace(template.DefaultSoulID) {
		return false
	}
	if len(workspace.SoulBindings) != len(template.SoulBindings) {
		return false
	}
	for stage, templateSoulID := range template.SoulBindings {
		if string(workspace.SoulBindings[stage]) != strings.TrimSpace(templateSoulID) {
			return false
		}
	}
	return true
}
