package activationports

import (
	"github.com/muidea/workorch/internal/pkg/runtimeprojection"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func RuntimeActivationContext(
	providerSelection runtimecontract.ProviderInferenceSelection,
	dialogLanguage string,
	defaultSoul *catalogmodel.Soul,
	stageSouls map[string]*catalogmodel.Soul,
	soulRouting appmodelcore.SoulRouting,
	skills []workorchdefinitioncontract.Skill,
	mcpServerIDs []string,
	capabilities []*catalogmodel.Capability,
	memories []*catalogmodel.MemoryItem,
	memorySelection *runtimeprojection.MemorySelectionEvidence,
	evidencePolicies []workorcheventpayload.Payload,
	executionContract map[string]any,
	continuation runtimecontract.RuntimeContinuationContext,
) (runtimecontract.RuntimeActivationContext, error) {
	if err := validateRuntimePresealTargetDeclarations(executionContract, nil); err != nil {
		return runtimecontract.RuntimeActivationContext{}, err
	}
	runtimePolicies, err := compileRuntimeEvidencePolicies("Workspace", evidencePolicies)
	if err != nil {
		return runtimecontract.RuntimeActivationContext{}, err
	}
	mcpCapabilities := runtimeMCPCapabilityContexts(capabilities)
	runtimeSkills, skillBudget, err := runtimeSkillContexts(skills)
	if err != nil {
		return runtimecontract.RuntimeActivationContext{}, err
	}
	ret := runtimecontract.RuntimeActivationContext{
		ProviderSelection:  providerSelection.Normalized(),
		DialogLanguage:     strings.TrimSpace(dialogLanguage),
		DefaultSoul:        runtimeSoulContext(defaultSoul),
		Skills:             runtimeSkills,
		SkillContextBudget: skillBudget,
		MCPServerIDs:       runtimeMCPServerIDs(mcpServerIDs),
		MCPCapabilities:    mcpCapabilities,
		OperationPolicies:  runtimeMCPOperationPolicies(mcpCapabilities),
		Memories:           runtimeMemoryContexts(memories),
		MemorySelection:    runtimeMemorySelectionEvidence(memorySelection),
		EvidencePolicies:   runtimePolicies,
		ExecutionContract:  runtimeExecutionContract(executionContract),
		Continuation:       continuation,
	}
	stages := make([]string, 0, len(soulRouting.Bindings))
	for stage := range soulRouting.Bindings {
		stages = append(stages, stage)
	}
	sort.Strings(stages)
	for _, stage := range stages {
		binding := soulRouting.Bindings[stage]
		soul := runtimeSoulContext(stageSouls[stage])
		if soul == nil {
			continue
		}
		ret.StageSoulBindings = append(ret.StageSoulBindings, runtimecontract.RuntimeStageSoulBinding{
			Stage: stage, Source: binding.Source, Soul: *soul,
		})
	}
	return ret.Normalized(), nil
}

// validateRuntimePresealTargetDeclarations rejects the removed exact-target
// startup surface instead of silently treating it as a compatibility alias.
// Startup may seal selector candidate bounds; the concrete prospective target
// first appears in an SM-3 proposal and becomes authority only after SM-2
// binding.

func validateRuntimePresealTargetDeclarations(executionContract map[string]any, evidencePolicies []workorcheventpayload.Payload) error {
	return runtimeprojection.ValidateRuntimePresealTargetDeclarations(executionContract, evidencePolicies)
}
func RuntimeDefinitionChangeImpact(input map[string]any) *runtimecontract.RuntimeDefinitionChangeImpact {
	return runtimeprojection.RuntimeDefinitionChangeImpact(input)
}
func runtimeExecutionContract(input map[string]any) runtimecontract.RuntimeExecutionContract {
	return runtimeprojection.RuntimeExecutionContract(input)
}
func compileRuntimeEvidencePolicies(owner string, items []workorcheventpayload.Payload) ([]runtimecontract.RuntimeEvidencePolicy, error) {
	return runtimeprojection.CompileRuntimeEvidencePolicies(owner, items)
}
func runtimeSoulContext(item *catalogmodel.Soul) *runtimecontract.RuntimeSoulContext {
	return runtimeprojection.RuntimeSoulContext(item)
}
func runtimeSkillContexts(items []workorchdefinitioncontract.Skill) ([]runtimecontract.RuntimeSkillContext, *runtimecontract.RuntimeSkillContextBudget, error) {
	return runtimeprojection.RuntimeSkillContexts(items)
}
func runtimeMCPServerIDs(values []string) []common.MCPServerID {
	return runtimeprojection.RuntimeMCPServerIDs(values)
}
func runtimeMCPCapabilityContexts(items []*catalogmodel.Capability) []runtimecontract.RuntimeMCPCapabilityContext {
	return runtimeprojection.RuntimeMCPCapabilityContexts(items)
}
func runtimeMCPOperationPolicies(capabilities []runtimecontract.RuntimeMCPCapabilityContext) []runtimecontract.RuntimeOperationPolicyFact {
	return runtimeprojection.RuntimeMCPOperationPolicies(capabilities)
}
func runtimeMemoryContexts(items []*catalogmodel.MemoryItem) []runtimecontract.RuntimeMemoryContext {
	return runtimeprojection.RuntimeMemoryContexts(items)
}
func runtimeMemorySelectionEvidence(input *runtimeprojection.MemorySelectionEvidence) *workorchgovernancecontract.RecallSelectionEvidence {
	return runtimeprojection.RuntimeMemorySelectionEvidence(input)
}
