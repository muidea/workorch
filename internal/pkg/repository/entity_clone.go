package repository

import (
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	eventstream "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	run "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	runtimeevidencemodel "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/models"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"math"
)

func CloneWorkspace(item *workspace.Workspace) *workspace.Workspace {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.PreparationFence = item.PreparationFence.Clone()
	cloned.FirstExecutionPreparationEvidence = item.FirstExecutionPreparationEvidence.Clone()
	cloned.AuthoringSummary = nil
	if item.DefaultLLMSelection != nil {
		target := item.DefaultLLMSelection.Clone()
		cloned.DefaultLLMSelection = &target
	}
	if item.SoulBindings != nil {
		cloned.SoulBindings = map[string]common.SoulID{}
		for key, value := range item.SoulBindings {
			cloned.SoulBindings[key] = value
		}
	}
	cloned.ContextHints = item.ContextHints.Clone()
	cloned.EvidencePolicies = workorcheventpayload.CloneSlice(item.EvidencePolicies)
	if item.DefinitionAdmissionCandidates != nil {
		cloned.DefinitionAdmissionCandidates = make([]workspace.DefinitionAdmissionCandidate, len(item.DefinitionAdmissionCandidates))
		for idx := range item.DefinitionAdmissionCandidates {
			cloned.DefinitionAdmissionCandidates[idx] = item.DefinitionAdmissionCandidates[idx].Clone()
		}
	}
	if item.DefinitionAdmissionResults != nil {
		cloned.DefinitionAdmissionResults = make([]workspace.DefinitionAdmissionResult, len(item.DefinitionAdmissionResults))
		for i := range item.DefinitionAdmissionResults {
			cloned.DefinitionAdmissionResults[i] = item.DefinitionAdmissionResults[i].Clone()
		}
	}

	if item.DefinitionAuthoringCreation != nil {
		creation := item.DefinitionAuthoringCreation.Clone()
		cloned.DefinitionAuthoringCreation = &creation
	}
	if item.StartupPreparation != nil {
		record := item.StartupPreparation.Clone()
		cloned.StartupPreparation = &record
	}
	cloned.PreparationDirectoryEvidence = workspace.ClonePreparationDirectoryEvidence(item.PreparationDirectoryEvidence)
	cloned.PreparationResourceEvidence = workspace.ClonePreparationResourceEvidence(item.PreparationResourceEvidence)
	cloned.PreparationManagedConfigEvidence = workspace.ClonePreparationManagedConfigEvidence(item.PreparationManagedConfigEvidence)
	cloned.PreparationSoulEvidence = workspace.ClonePreparationSoulEvidence(item.PreparationSoulEvidence)
	cloned.PreparationSkillRegistryEvidence = workspace.ClonePreparationSkillRegistryEvidence(item.PreparationSkillRegistryEvidence)
	cloned.PreparationProviderCacheEvidence = workspace.ClonePreparationProviderCacheEvidence(item.PreparationProviderCacheEvidence)
	cloned.PreparationRunHistoryEvidence = workspace.ClonePreparationRunHistoryEvidence(item.PreparationRunHistoryEvidence)
	cloned.PreparationSealEvidence = workspace.ClonePreparationSealEvidence(item.PreparationSealEvidence)
	cloned.PreparationMemoryInventoryEvidence = workspace.ClonePreparationMemoryInventoryEvidence(item.PreparationMemoryInventoryEvidence)
	cloned.PreparationMCPRegistryEvidence = workspace.ClonePreparationMCPRegistryEvidence(item.PreparationMCPRegistryEvidence)
	cloned.PreparationResourceInitializations = workspace.ClonePreparationInitializations(item.PreparationResourceInitializations)
	cloned.PreparationSkillHubEffects = workspace.ClonePreparationSkillHubEffects(item.PreparationSkillHubEffects)
	if item.DefinitionAuthoring != nil {
		record := item.DefinitionAuthoring.Clone()
		cloned.DefinitionAuthoring = &record
	}
	if item.DefinitionChangeCandidate != nil {
		candidate := item.DefinitionChangeCandidate.Clone()
		cloned.DefinitionChangeCandidate = &candidate
	}
	if item.DefinitionAuthoringConfirmation != nil {
		confirmation := item.DefinitionAuthoringConfirmation.Clone()
		cloned.DefinitionAuthoringConfirmation = &confirmation
	}
	if item.DefinitionAuthoringHistory != nil {
		cloned.DefinitionAuthoringHistory = make([]workspace.DefinitionAuthoringConfirmedRevision, len(item.DefinitionAuthoringHistory))
		for index, revision := range item.DefinitionAuthoringHistory {
			cloned.DefinitionAuthoringHistory[index] = revision.Clone()
		}
	}
	if item.DefinitionSpecificationLedger != nil {
		ledger := item.DefinitionSpecificationLedger.Clone()
		cloned.DefinitionSpecificationLedger = &ledger
	}
	if item.StartupInput != nil {
		value := item.StartupInput.Clone()
		cloned.StartupInput = &value
	}
	if item.ActivationAdmission != nil {
		value := item.ActivationAdmission.Normalized()
		cloned.ActivationAdmission = &value
	}
	if item.Deletion != nil {
		value := item.Deletion.Clone()
		cloned.Deletion = &value
	}
	return &cloned
}

func CloneGoal(item *workspace.Goal) *workspace.Goal {
	if item == nil {
		return nil
	}
	cloned := *item
	return &cloned
}

func CloneDoD(item *workspace.DoD) *workspace.DoD {
	if item == nil {
		return nil
	}
	cloned := *item
	if item.Items != nil {
		cloned.Items = append([]string(nil), item.Items...)
	}
	return &cloned
}

func CloneRun(item *run.Run) *run.Run {
	return run.CloneRun(item)
}

func CloneStep(item *run.Step) *run.Step {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Input = item.Input.Clone()
	cloned.Output = item.Output.Clone()
	return &cloned
}

func CloneToolCall(item *runtimeevidencemodel.ToolCall) *runtimeevidencemodel.ToolCall {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Arguments = item.Arguments.Clone()
	cloned.Output = item.Output.Clone()
	return &cloned
}

func ClonePatch(item *runtimeevidencemodel.Patch) *runtimeevidencemodel.Patch {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.CoverageTargets = append([]runtimeevidencemodel.PatchCoverageTarget(nil), item.CoverageTargets...)
	cloned.AffectedFiles = cloneStringSlice(item.AffectedFiles)
	cloned.RiskReasons = cloneStringSlice(item.RiskReasons)
	cloned.Diagnostics = CloneEventPayloads(item.Diagnostics)
	return &cloned
}

func CloneEventPayloads(input []workorcheventpayload.Payload) []workorcheventpayload.Payload {
	if len(input) == 0 {
		return nil
	}
	ret := make([]workorcheventpayload.Payload, 0, len(input))
	for _, item := range input {
		ret = append(ret, item.Clone())
	}
	return ret
}

func CloneValidationResult(item *runtimeevidencemodel.ValidationResult) *runtimeevidencemodel.ValidationResult {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.EvidenceTags = cloneStringSlice(item.EvidenceTags)
	return &cloned
}

func CloneRuntimeCheckpoint(item *run.RuntimeCheckpoint) *run.RuntimeCheckpoint {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Data = item.Data.Clone()
	return &cloned
}

func CloneResult(item *resultmodel.Result) *resultmodel.Result {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.EvidenceRefs = cloneStringSlice(item.EvidenceRefs)
	if item.ArtifactRefs != nil {
		cloned.ArtifactRefs = append([]common.ArtifactID(nil), item.ArtifactRefs...)
	}
	cloned.DoDAssessment = CloneResultDoDAssessment(item.DoDAssessment)
	cloned.SummaryDetail = CloneResultSummary(item.SummaryDetail)
	if item.RuntimeCloseout != nil {
		closeout := item.RuntimeCloseout.CloneRaw()
		cloned.RuntimeCloseout = &closeout
	}
	if item.TerminalDelivery != nil {
		identity := *item.TerminalDelivery
		cloned.TerminalDelivery = &identity
	}
	return &cloned
}

func CloneResultSummary(item workorchruntimecontract.ResultSummary) workorchruntimecontract.ResultSummary {
	cloned := item
	cloned.EvidenceRefs = cloneStringSlice(item.EvidenceRefs)
	if item.ArtifactRefs != nil {
		cloned.ArtifactRefs = append([]common.ArtifactID(nil), item.ArtifactRefs...)
	}
	cloned.KnownLimitations = cloneStringSlice(item.KnownLimitations)
	cloned.ResidualRisks = cloneStringSlice(item.ResidualRisks)
	cloned.NextActions = cloneStringSlice(item.NextActions)
	if item.DoDItems != nil {
		cloned.DoDItems = make([]workorchruntimecontract.DoDAssessmentItem, 0, len(item.DoDItems))
		for _, dodItem := range item.DoDItems {
			dodItem.EvidenceRefs = cloneStringSlice(dodItem.EvidenceRefs)
			cloned.DoDItems = append(cloned.DoDItems, dodItem)
		}
	}
	cloned.Diagnostics = item.Diagnostics.Clone()
	return cloned
}

func CloneResultDoDAssessment(item workorchruntimecontract.DoDAssessment) workorchruntimecontract.DoDAssessment {
	cloned := item
	if item.Items != nil {
		cloned.Items = make([]workorchruntimecontract.DoDAssessmentItem, 0, len(item.Items))
		for _, assessmentItem := range item.Items {
			assessmentItem.EvidenceRefs = cloneStringSlice(assessmentItem.EvidenceRefs)
			cloned.Items = append(cloned.Items, assessmentItem)
		}
	}
	cloned.GoalCoverage = CloneResultDoDCoverage(item.GoalCoverage)
	cloned.AcceptanceDimensions = CloneResultDoDCoverage(item.AcceptanceDimensions)
	cloned.DeliverableCoverage = CloneResultDoDCoverage(item.DeliverableCoverage)
	return cloned
}

func CloneResultDoDCoverage(item *workorchruntimecontract.DoDCoverage) *workorchruntimecontract.DoDCoverage {
	if item == nil {
		return nil
	}
	cloned := *item
	if item.Items != nil {
		cloned.Items = make([]workorchruntimecontract.DoDCoverageItem, 0, len(item.Items))
		for _, coverageItem := range item.Items {
			coverageItem.EvidenceRefs = cloneStringSlice(coverageItem.EvidenceRefs)
			if coverageItem.ArtifactRefs != nil {
				coverageItem.ArtifactRefs = append([]common.ArtifactID(nil), coverageItem.ArtifactRefs...)
			}
			cloned.Items = append(cloned.Items, coverageItem)
		}
	}
	return &cloned
}

func CloneArtifact(item *resultmodel.Artifact) *resultmodel.Artifact {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.EvidenceRefs = cloneStringSlice(item.EvidenceRefs)
	cloned.Metadata = item.Metadata.Clone()
	return &cloned
}

func CloneEventRecord(item *eventstream.EventRecord) *eventstream.EventRecord {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Payload = item.Payload.Clone()
	cloned.PayloadSummary = item.PayloadSummary.Clone()
	return &cloned
}

func CloneDecisionTicket(item *governancemodel.Ticket) *governancemodel.Ticket {
	return governancemodel.CloneTicket(item)
}

func CloneDecisionResolution(item *governancemodel.Resolution) *governancemodel.Resolution {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Payload = item.Payload.Clone()
	return &cloned
}

func CloneApproval(item *governancemodel.Approval) *governancemodel.Approval {
	return governancemodel.CloneApproval(item)
}

func CloneSoul(item *catalogmodel.Soul) *catalogmodel.Soul {
	return catalogmodel.CloneSoul(item)
}

func CloneWorkspaceTemplate(item *workspace.WorkspaceTemplate) *workspace.WorkspaceTemplate {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.DoDItems = cloneStringSlice(item.DoDItems)
	if item.SoulBindings != nil {
		cloned.SoulBindings = map[string]string{}
		for key, value := range item.SoulBindings {
			cloned.SoulBindings[key] = value
		}
	}
	cloned.ContextHints = item.ContextHints.Clone()
	cloned.EvidencePolicies = workorcheventpayload.CloneSlice(item.EvidencePolicies)
	return &cloned
}

func CloneMemoryItem(item *catalogmodel.MemoryItem) *catalogmodel.MemoryItem {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Tags = cloneStringSlice(item.Tags)
	cloned.Vector = cloneFloatSlice(item.Vector)
	return &cloned
}

func CloneMemoryRecallTrace(item *catalogmodel.MemoryRecallTrace) *catalogmodel.MemoryRecallTrace {
	return catalogmodel.CloneMemoryRecallTrace(item)
}

func CloneSkill(item *catalogmodel.Skill) *catalogmodel.Skill {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.TriggerRules = cloneStringSlice(item.TriggerRules)
	cloned.ReferenceRefs = cloneStringSlice(item.ReferenceRefs)
	cloned.RequiredToolKinds = cloneStringSlice(item.RequiredToolKinds)
	cloned.RequiredMCPServerRefs = cloneStringSlice(item.RequiredMCPServerRefs)
	cloned.RequiredCapabilityRefs = cloneStringSlice(item.RequiredCapabilityRefs)
	cloned.Constraints = cloneStringSlice(item.Constraints)
	return &cloned
}

func CloneMCPServer(item *catalogmodel.Server) *catalogmodel.Server {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Args = cloneStringSlice(item.Args)
	cloned.Env = cloneStringMap(item.Env)
	cloned.AllowedTools = cloneStringSlice(item.AllowedTools)
	cloned.AllowedResources = cloneStringSlice(item.AllowedResources)
	cloned.AllowedPrompts = cloneStringSlice(item.AllowedPrompts)
	return &cloned
}

func CloneMCPCapability(item *catalogmodel.Capability) *catalogmodel.Capability {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.Tags = cloneStringSlice(item.Tags)
	cloned.StageHints = cloneStringSlice(item.StageHints)
	cloned.Schema = item.Schema.Clone()
	return &cloned
}

func CloneAutoGovernanceTrace(item *governancemodel.AutoGovernanceTrace) *governancemodel.AutoGovernanceTrace {
	if item == nil {
		return nil
	}
	cloned := *item
	cloned.EvidenceRefs = cloneStringSlice(item.EvidenceRefs)
	return &cloned
}

// CosineSimilarity computes cosine similarity between two normalized vectors.
func CosineSimilarity(left []float64, right []float64) float64 {
	if len(left) == 0 || len(left) != len(right) {
		return 0
	}
	var dot, leftNorm, rightNorm float64
	for idx := range left {
		dot += left[idx] * right[idx]
		leftNorm += left[idx] * left[idx]
		rightNorm += right[idx] * right[idx]
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	return dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm))
}

func cloneStringSlice(input []string) []string {
	if input == nil {
		return nil
	}
	return append([]string(nil), input...)
}

func cloneStringMap(input map[string]string) map[string]string {
	if input == nil {
		return nil
	}
	out := make(map[string]string, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}

func cloneFloatSlice(input []float64) []float64 {
	if input == nil {
		return nil
	}
	return append([]float64(nil), input...)
}
