package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func validateRuntimeSemanticRenderedIntegrity(schema string, context runtimecontract.RuntimeSemanticPlanRequestContext, manifest runtimecontract.RuntimeSemanticPlanManifest, attempt int, previous *runtimecontract.RuntimeSemanticCorrectionObservation, directive *runtimecontract.RuntimeSemanticCorrectionDirective, budget *llmmodels.ProviderContextBudget, prompt *llmmodels.PromptContext) error {
	if budget == nil || prompt == nil {
		return fmt.Errorf("runtime semantic context integrity requires prompt and budget metadata")
	}
	missing := make([]string, 0, 6)
	if budget.RenderContractRef != runtimecontract.RuntimeSemanticContextEncoding {
		missing = append(missing, "P0.context_encoding")
	}
	sectionContents := make(map[string]string, len(prompt.Sections))
	for _, section := range prompt.Sections {
		sectionContents[section.ID] = strings.TrimSpace(section.Content)
	}
	for _, requiredSection := range []struct {
		id    string
		group string
	}{
		{"C0.runtime-semantic-contract", "C0"},
		{"C1.goal-dod", "C1"},
		{"C2.capability-contract", "C2"},
		{"C3.semantic-shared-files", "C3"},
		{"C3.semantic-authority", "C3"},
		{"C4.semantic-tail", "C4"},
	} {
		if sectionContents[requiredSection.id] == "" {
			missing = append(missing, requiredSection.group)
		}
	}
	if context.Definition.GoalDefinition == "" || context.Definition.DoDDefinition == "" || len(manifest.CoverageItems) == 0 {
		missing = append(missing, "P0.contract")
	}
	if context.DefinitionSeed.Hash == "" || manifest.Hash == "" {
		missing = append(missing, "P2.coverage_scope")
	}
	if context.ProviderCeiling == nil {
		missing = append(missing, "P4.current_snapshots")
	}
	if attempt == 1 && (previous == nil || directive == nil) {
		missing = append(missing, "P1.current_failure")
	}
	if len(budget.RedactedPaths) > 0 && budget.RedactionApplied {
		missing = append(missing, "protected_context_redacted")
	}
	if context.Definition.SourceObligations != nil {
		var definition runtimeCandidateDefinitionProjection
		if json.Unmarshal([]byte(sectionContents["C1.goal-dod"]), &definition) != nil || !runtimecontract.SameRuntimeSourceObligationInventory(definition.SourceObligations, context.Definition.SourceObligations) {
			missing = append(missing, "P0.source_obligation_inventory")
		}
	}
	expectedWorkContext := runtimeSemanticVisibleWorkContext(context, manifest)
	var capability runtimeSemanticCapabilityProjection
	if json.Unmarshal([]byte(sectionContents["C2.capability-contract"]), &capability) != nil ||
		!reflect.DeepEqual(capability.Soul, runtimeCandidateSoul(context.Activation, "planning")) {
		missing = append(missing, "P0.semantic_capability_contract")
	}
	var tail runtimeSemanticTailProjection
	tailErr := json.Unmarshal([]byte(sectionContents["C4.semantic-tail"]), &tail)
	_, authority, sharedRaw, _, authorityErr := parseRuntimeSemanticC3FromPrompt(prompt)
	if authorityErr == nil && (authority.WorkspaceID != string(context.WorkspaceID) ||
		authority.RunID != string(context.RunID) ||
		authority.DefinitionSeed.Hash != context.DefinitionSeed.Hash) {
		missing = append(missing, "P0.semantic_shared_files_identity")
	}
	var authorityFields map[string]json.RawMessage
	if json.Unmarshal([]byte(sectionContents["C3.semantic-authority"]), &authorityFields) == nil {
		if _, hasSoul := authorityFields["soul"]; hasSoul {
			missing = append(missing, "P0.semantic_authority_soul_moved")
		}
	}
	if authorityErr != nil || !samePromptSchemaJSON(authority.Schema, compactSemanticPlanPromptSchema([]byte(schema))) {
		missing = append(missing, "P0.semantic_output_schema")
	}
	if expandSemanticExecutionHistoryValidationRefs(&tail) != nil {
		missing = append(missing, "P3.semantic_execution_history_reference")
	}
	if authorityErr != nil || authority.ContextEncoding != runtimecontract.RuntimeSemanticContextEncoding || tail.WorkContext != nil || (expectedWorkContext != nil && tail.WorkContextRef != semanticWorkContextRef) || (expectedWorkContext == nil && tail.WorkContextRef != "") {
		missing = append(missing, "P4.semantic_work_reference")
	} else {
		expanded, err := expandSemanticWorkContext(authority.WorkContext, tail.ExecutionHistory)
		if err != nil {
			missing = append(missing, "P4.semantic_work_reference")
		} else {
			tail.WorkContext = expanded
		}
	}

	if !runtimecontract.RuntimeSemanticChangeReviewApplicable(context, manifest) &&
		(context.ChangeReview != nil || tail.ChangeReview != nil || len(tail.ChangeReviewFileRefs) > 0 || len(tail.ChangeReviewBaselineRefs) > 0 || len(tail.ChangeReviewValueRefs) > 0) {
		missing = append(missing, "P4.change_review_applicability")
	}
	reviewSources := semanticSharedFileBodySourcesFromJSON(sharedRaw)
	if expandChangeReviewFiles(tail.ChangeReview, tail.ChangeReviewFileRefs, reviewSources) != nil || expandChangeReviewBaselinesAndValues(tail.ChangeReview, tail.ChangeReviewBaselineRefs, tail.ChangeReviewValueRefs, reviewSources) != nil {
		missing = append(missing, "P4.change_review_reference")
	}
	for _, field := range []struct {
		name  string
		equal bool
	}{
		{"P2.semantic_coverage_progress", reflect.DeepEqual(tail.CoverageProgress, context.CoverageProgress)},
		{"P1.semantic_execution_feedback", reflect.DeepEqual(tail.ExecutionFeedback, context.ExecutionFeedback)},
		{"P3.semantic_execution_history", reflect.DeepEqual(tail.ExecutionHistory, context.ExecutionHistory)},
		{"P3.semantic_execution_budget", reflect.DeepEqual(tail.ExecutionBudget, context.ExecutionBudget)},
		{"P4.change_review", reflect.DeepEqual(tail.ChangeReview, context.ChangeReview)},
		{"P4.semantic_work_context", reflect.DeepEqual(tail.WorkContext, expectedWorkContext)},
	} {
		if tailErr != nil || !field.equal {
			missing = append(missing, field.name)
		}
	}
	for _, obligation := range manifest.ProofObligations {
		if obligation.ImplementationWork == nil {
			continue
		}
		// work choice 与 proof 两支均独立反证完整 C3 投影；模型不得猜测遗漏的 scope。
		projection, err := runtimeSemanticManifestForProvider(manifest, context.PlanStep, context.BatchCoverageWorkItemIDs)
		if err != nil {
			return err
		}
		if authorityErr != nil || !reflect.DeepEqual(authority.Manifest, projection) {
			missing = append(missing, "P0.implementation_work_preimage")
		}
		if sectionContents["C0.runtime-semantic-contract"] != runtimeSemanticPlanContractCatalog() {
			missing = append(missing, "P0.implementation_work_static_contract")
		}
		break
	}
	if authorityErr == nil && authority.OutputInstruction != runtimeSemanticSharedWorkOutputInstruction(context, manifest)+runtimeChangeReviewInstruction(context.ChangeReview) {
		missing = append(missing, "P0.semantic_output_instruction")
	}
	if context.PlanStep == runtimecontract.RuntimeSemanticPlanStepProofBatch {
		projection, err := runtimeSemanticManifestForProvider(manifest, context.PlanStep, context.BatchCoverageWorkItemIDs)
		if err != nil {
			return err
		}
		if authorityErr != nil {
			missing = append(missing, "P0.semantic_authority")
		} else {
			if !reflect.DeepEqual(authority.Manifest.AllowedOwnerModuleIDs, projection.AllowedOwnerModuleIDs) ||
				!reflect.DeepEqual(authority.Manifest.AllowedOperationKinds, projection.AllowedOperationKinds) ||
				!reflect.DeepEqual(authority.Manifest.AllowedTargetPolicies, projection.AllowedTargetPolicies) ||
				!reflect.DeepEqual(authority.Manifest.OwnerCatalogs, projection.OwnerCatalogs) {
				missing = append(missing, "P0.semantic_authority")
			}
			if !reflect.DeepEqual(authority.Manifest.ValidationGenerationContexts, projection.ValidationGenerationContexts) {
				missing = append(missing, "P4.validation_generation_context")
			}
			for _, obligation := range projection.ProofObligations {
				if obligation.ValidationProofRequirement != nil &&
					(len(obligation.ValidationProofRequirement.InputReviews) != 0 ||
						len(obligation.ValidationProofRequirement.SourceObligationChecks) != 0 ||
						len(obligation.ValidationProofRequirement.OwnerNativeCheckAttestations) != 0) {
					found := false
					for _, rendered := range authority.Manifest.ProofObligations {
						if rendered.CoverageWorkItemID == obligation.CoverageWorkItemID && reflect.DeepEqual(rendered.ValidationProofRequirement, obligation.ValidationProofRequirement) {
							found = true
						}
					}
					if !found {
						missing = append(missing, "P0.validation_input_review_preimage")
					}
				}
				if obligation.OwnerFactAcquisition != nil {
					found := false
					for _, rendered := range authority.Manifest.ProofObligations {
						if rendered.CoverageWorkItemID == obligation.CoverageWorkItemID && reflect.DeepEqual(rendered.OwnerFactAcquisition, obligation.OwnerFactAcquisition) {
							found = true
						}
					}
					if !found {
						missing = append(missing, "P0.owner_fact_acquisition_preimage")
					}
				}
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	budget.IntegrityWarnings = uniqueStrings(append(budget.IntegrityWarnings, missing...))
	return fmt.Errorf("runtime semantic context integrity missing or conflicted: %s", strings.Join(missing, ", "))
}

func runtimeRequestProviderCeiling(request llmmodels.RuntimeCandidateRequest) *runtimecontract.ProviderCeiling {
	if request.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
		return request.SemanticContext.ProviderCeiling
	}
	return request.CandidateContext.Resources.ProviderCeiling
}

func runtimeRequestScope(request llmmodels.RuntimeCandidateRequest) (string, string) {
	if request.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan {
		return string(request.SemanticContext.WorkspaceID), string(request.SemanticContext.RunID)
	}
	return string(request.CandidateContext.WorkspaceID), string(request.CandidateContext.RunID)
}

// Object member order is a rendering choice; every schema value and array
// position must still equal the owner-compiled prompt schema.
func samePromptSchemaJSON(actual, expected []byte) bool {
	decode := func(raw []byte) (any, error) {
		var value any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		if err := d.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("trailing schema JSON")
		}
		return value, nil
	}
	a, err := decode(actual)
	if err != nil {
		return false
	}
	b, err := decode(expected)
	return err == nil && reflect.DeepEqual(a, b)
}
