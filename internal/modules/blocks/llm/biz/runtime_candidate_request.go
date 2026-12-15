package llm

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func runtimeReasoningEffortRank(effort string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none":
		return 0, true
	case "minimal":
		return 1, true
	case "low":
		return 2, true
	case "medium":
		return 3, true
	case "high":
		return 4, true
	case "xhigh":
		return 5, true
	case "max":
		return 6, true
	case "ultra":
		return 7, true
	default:
		return 0, false
	}
}

// resolveRuntimeStageReasoningEffort picks the bounded reasoning effort for a
// Runtime candidate request strictly within the sealed ProviderCeiling and
// catalog-allowed efforts. High-complexity code generation, FailureInputReview,
// and PurposeChoiceOnly preserve the sealed explicit/default selection; low-freedom
// ordering, validation, assessment, and ordinary proof-batch routing step down to
// the lowest supported non-"none" tier no higher than the sealed cap.
func resolveRuntimeStageReasoningEffort(ceiling runtimecontract.ProviderCeiling, request llmmodels.RuntimeCandidateRequest) string {
	ceiling = ceiling.Normalized()
	explicit := ceiling.Selection.ReasoningEffort
	if len(ceiling.ReasoningEfforts) == 0 {
		return explicit
	}
	capEffort := explicit
	if capEffort == "" {
		capEffort = ceiling.ReasoningDefaultEffort
	}
	capRank, capKnown := runtimeReasoningEffortRank(capEffort)
	if capEffort == "" || capEffort == "none" || !capKnown {
		return explicit
	}
	highComplexity := (request.DocumentKind == runtimecontract.RuntimeProviderDocumentOperations &&
		request.CandidateContext.RequiredState == runtimecontract.ConvergenceStateNeedStateChange) ||
		(request.DocumentKind == runtimecontract.RuntimeProviderDocumentSemanticPlan &&
			(request.SemanticManifest.FailureInputReview != nil ||
				runtimecontract.RuntimeSemanticPurposeChoice(request.SemanticManifest, request.SemanticContext.PlanStep)))
	if highComplexity {
		return explicit
	}
	bestEffort := ""
	bestRank := capRank + 1
	for _, candidate := range ceiling.ReasoningEfforts {
		rank, ok := runtimeReasoningEffortRank(candidate)
		if !ok || rank <= 0 || rank > capRank {
			continue
		}
		if bestEffort == "" || rank < bestRank {
			bestEffort = candidate
			bestRank = rank
		}
	}
	if bestEffort != "" {
		return bestEffort
	}
	return explicit
}

func runtimeProviderRequest(request llmmodels.RuntimeCandidateRequest) (llmmodels.ProviderRequest, error) {
	switch request.DocumentKind {
	case runtimecontract.RuntimeProviderDocumentOperations:
		return runtimeOperationsProviderRequest(request)
	case runtimecontract.RuntimeProviderDocumentSemanticPlan:
		return runtimeSemanticPlanProviderRequest(request)
	default:
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime provider request requires explicit document kind")
	}
}

func runtimeOperationsProviderRequest(request llmmodels.RuntimeCandidateRequest) (llmmodels.ProviderRequest, error) {
	if request.SemanticManifest.Hash != "" || request.SemanticContext.WorkspaceID != "" || request.SemanticContext.RunID != "" || request.SemanticCorrectionObservation != nil || request.SemanticCorrectionDirective != nil {
		return llmmodels.ProviderRequest{}, fmt.Errorf("operations provider request must not carry semantic plan fields")
	}
	definitionContext := request.DefinitionContext.Normalized()
	candidateContext := request.CandidateContext.Normalized()
	// The Orchestrator compiles this sealed manifest before request-session
	// persistence. The renderer consumes that exact value; it must not rebuild
	// field/parameter rules from a parallel descriptor path.
	manifest := request.CandidateManifest
	if err := runtimecontract.ValidateRuntimeCandidateContractManifestForSealedDecision(manifest, request.Decision); err != nil {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate contract manifest: %w", err)
	}
	if _, err := runtimecontract.ProjectRuntimeCandidateWorkContent(candidateContext, manifest); err != nil {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate work source: %w", err)
	}
	wire, err := runtimecontract.BuildRuntimeCandidateWireContract(manifest)
	if err != nil {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate wire contract: %w", err)
	}
	// The EventHub owner boundary validates that every production request carries
	// the sealed ExpectedDocument. Keep this pure renderer usable by focused
	// contract tests, while still refusing drift whenever the identity is
	// present. The renderer must not become a second request-session owner.
	if request.ExpectedDocument != nil && request.ExpectedDocument.Normalized().WireContractHash != wire.Hash {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate expected document wire contract mismatch")
	}
	if request.ExpectedDocument != nil && request.ExpectedDocument.OperationsContextEncoding != runtimecontract.RuntimeOperationsContextEncoding {
		return llmmodels.ProviderRequest{}, fmt.Errorf("unsupported operations context encoding")
	}
	renderer := runtimecontract.RuntimeOperationsContextEncoding
	catalog := runtimeCandidateContractCatalogCurrent()
	promptVersion := "workorch.runtime_candidate_prompt"
	outputContract := runtimeCandidateCompactOutputContract(manifest, wire)
	outputContract.StructuredOutputInstruction = "Apply the operation parameter cardinality contract in C0 to this exact outputContract; all request-specific values remain mandatory."
	outputContract.Schema = json.RawMessage(runtimeCandidateCardinalitySchema(manifest, wire))
	strictSchema := string(outputContract.Schema)
	compact, err := compactRuntimePromptSchema(outputContract.Schema)
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	outputContract.Schema = compact

	if err := validateRuntimeCandidateManifestSupportingFacts(manifest, candidateContext.Resources); err != nil {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate manifest supporting facts: %w", err)
	}
	if !runtimecontract.RuntimeCandidateChangeReviewApplicable(candidateContext.RequiredState) && candidateContext.ChangeReview != nil {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate change review is excluded for non-assessment stage %q", candidateContext.RequiredState)
	}
	switch request.CandidateAttempt {
	case 0:
		if request.CandidateCorrectionObservation != nil || request.CandidateCorrection != nil {
			return llmmodels.ProviderRequest{}, fmt.Errorf("initial runtime candidate request must not carry correction lineage")
		}
	case 1:
		if request.CandidateCorrectionObservation == nil || request.CandidateCorrection == nil {
			return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate retry requires correction observation and input")
		}
		if err := request.CandidateCorrection.ValidateAgainstObservation(manifest, *request.CandidateCorrectionObservation); err != nil {
			return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate retry correction: %w", err)
		}
	default:
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate attempt must be 0 or 1")
	}
	wantPrefix := runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(definitionContext, candidateContext.Activation.ExecutionContract)
	if strings.TrimSpace(request.StablePrefixHash) != wantPrefix {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate stable prefix mismatch")
	}
	ceiling := candidateContext.Resources.ProviderCeiling
	if ceiling == nil || ceiling.MaxBytes <= 0 {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate provider ceiling is missing")
	}
	if err := ceiling.Selection.Target.Validate(); err != nil {
		return llmmodels.ProviderRequest{}, fmt.Errorf("runtime candidate provider ceiling target invalid: %w", err)
	}
	definitionJSON, err := json.Marshal(runtimeCandidateDefinitionProjection{
		Revision: definitionContext.Revision, GoalID: definitionContext.GoalID,
		GoalDefinition: definitionContext.GoalDefinition, DoDID: definitionContext.DoDID,
		DoDDefinition: definitionContext.DoDDefinition, ChangeImpact: definitionContext.ChangeImpact,
		SourceObligations: definitionContext.SourceObligations,
	})
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	capabilityJSON, err := json.Marshal(struct {
		Kinds             []string                                 `json:"kinds"`
		ExecutionContract runtimecontract.RuntimeExecutionContract `json:"executionContract"`
	}{definitionContext.CapabilityContract, candidateContext.Activation.ExecutionContract.ExecutionMethod()})
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	authorityContext := runtimeCandidateAuthorityContextProjection(candidateContext, manifest)
	sharedContext, volatileContext := splitRuntimeCandidateAuthorityContext(authorityContext)
	executionTail := buildRuntimeCandidateExecutionTailProjection(candidateContext, request.CandidateAttempt, request.CandidateCorrectionObservation, manifest, request.CandidateCorrection)
	compactRuntimeCandidateSharedFiles(&sharedContext, &volatileContext, &outputContract, runtimeCandidateVolatileEditTargetSet(candidateContext, manifest), &executionTail)
	sharedBodySources := runtimeCandidateSharedFileBodySources(sharedContext.SharedFiles)
	compactRuntimeCandidateVolatileTargetSnapshots(&volatileContext, sharedBodySources)
	sharedContextJSON, err := json.Marshal(sharedContext)
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	sharedContextJSON, err = cacheLayoutJSON(sharedContextJSON, "operations-shared")
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	authorityJSON, err := json.Marshal(struct {
		Decision       runtimecontract.RuntimeDecision           `json:"decision"`
		Transaction    runtimecontract.AuthorityTransaction      `json:"transaction"`
		OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
		Context        runtimeCandidateVolatileContextProjection `json:"context"`
	}{
		request.Decision,
		request.Transaction,
		outputContract,
		volatileContext,
	})
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	{
		authorityJSON, err = compactRuntimeDecisionFocus(authorityJSON)
		if err == nil {
			authorityJSON, err = cacheLayoutJSON(authorityJSON, "operations")
		}
		if err != nil {
			return llmmodels.ProviderRequest{}, err
		}
	}
	compactRuntimeCandidateFiles(&executionTail, sharedBodySources)
	executionTailJSON, err := json.Marshal(executionTail)
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	largeRefsJSON, err := json.Marshal(buildRuntimeCandidateLargeRefsProjection(candidateContext))
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	providerRequest := llmmodels.ProviderRequest{
		WorkspaceID: string(candidateContext.WorkspaceID), RunID: string(candidateContext.RunID),
		StepID: request.Transaction.AuthoritySnapshotID, Kind: "runtime_candidate",
		ReasoningEffort: resolveRuntimeStageReasoningEffort(*ceiling, request),
		Schema:          strictSchema,
		PromptContext: &llmmodels.PromptContext{SchemaVersion: promptVersion, MessageLayout: llmmodels.PromptMessageLayoutSectionsV1, Sections: []llmmodels.PromptSection{
			{ID: "C0.runtime-candidate-contract", Name: "Runtime candidate contract", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 0, SourceRefs: []string{"runtime://candidate-contract"}, Content: catalog},
			{ID: "C1.goal-dod", Name: "Goal and DoD", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 1, DefinitionRevision: definitionContext.Revision, SourceRefs: []string{"runtime://definition/" + definitionContext.Revision}, Content: string(definitionJSON)},
			{ID: "C2.capability-contract", Name: "Capability contract", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 2, SourceRefs: []string{"runtime://execution-contract/" + definitionContext.Revision}, Content: string(capabilityJSON)},
			{ID: "C3.runtime-shared-context", Name: "Current runtime shared context", Role: "user", Cacheability: "volatile", Protected: true, DisplayOrder: 3, SourceRefs: []string{"runtime://definition/" + definitionContext.Revision}, Content: string(sharedContextJSON)},
			{ID: "C3.runtime-authority", Name: "Current runtime authority", Role: "user", Cacheability: "volatile", Protected: true, DisplayOrder: 4, SourceRefs: []string{"runtime://authority/" + request.Transaction.AuthoritySnapshotID}, Content: string(authorityJSON)},
			{ID: "C4.execution-tail", Name: "Current failure and evidence", Role: "user", Cacheability: "volatile", Protected: true, DisplayOrder: 5, SourceRefs: []string{"runtime://evidence/" + candidateContext.EvidenceRevision}, Content: string(executionTailJSON)},
			{ID: "C5.large-refs", Name: "Large and historical references", Role: "user", Cacheability: "volatile", DisplayOrder: 6, SourceRefs: []string{"runtime://remaining-focuses"}, Content: string(largeRefsJSON)},
		}},
		ContextBudget: &llmmodels.ProviderContextBudget{
			RenderContractRef: renderer,
			ProviderID:        ceiling.Selection.Target.ProviderID, ModelID: ceiling.Selection.Target.ModelID,
			CapabilityRevision: ceiling.CapabilityRevision, ConfigurationRevision: ceiling.ConfigurationRevision,
			ContextWindowTokens: ceiling.ContextWindowTokens, ProviderMaxOutputTokens: ceiling.ProviderMaxOutputTokens,
			EffectiveMaxOutputTokens: ceiling.EffectiveMaxOutputTokens,
			MaxBytes:                 ceiling.MaxBytes, MaxRequestBytes: ceiling.MaxBytes, MaxTokens: ceiling.MaxInputTokens,
			EstimatedOutputTokens: ceiling.EffectiveMaxOutputTokens,
			CapabilitySource:      "sealed_ceiling", ProfileMode: "runtime_typed_ceiling",
			CachePlan: &llmmodels.ProviderCachePlan{
				SchemaVersion: "workorch.provider_cache_plan", Strategy: "stable_prefix_dynamic_tail",
				StablePrefixHash: wantPrefix, RenderedStablePrefixHash: wantPrefix,
			},
		},
	}
	attachProviderCachePlan(&providerRequest)
	if providerRequest.ContextBudget.CachePlan != nil {
		// The persisted Runtime prefix is the authority contract. The provider
		// cache plan independently records the exact rendered prefix so audit can
		// detect a rendering mismatch without replacing the sealed identity.
		providerRequest.ContextBudget.CachePlan.StablePrefixHash = wantPrefix
	}
	populateRuntimeCandidateContextBudget(providerRequest.ContextBudget, providerRequest.PromptContext)
	if err := validateRuntimeCandidateWorkIntentIntegrity(manifest, providerRequest.PromptContext); err != nil {
		providerRequest.ContextBudget.ContextGateAction = "fail_fast"
		providerRequest.ContextBudget.ContextGateReason = "runtime_context_integrity_failed"
		providerRequest.ContextBudget.BudgetFailureClass = "context_integrity"
		return providerRequest, err
	}
	if err := validateRuntimeCandidateContextIntegrity(definitionContext, candidateContext, manifest, request.CandidateAttempt, request.CandidateCorrectionObservation, providerRequest.ContextBudget, providerRequest.PromptContext); err != nil {
		providerRequest.ContextBudget.ContextGateAction = "fail_fast"
		providerRequest.ContextBudget.ContextGateReason = "runtime_context_integrity_failed"
		providerRequest.ContextBudget.BudgetFailureClass = "context_integrity"
		return providerRequest, err
	}
	payload, err := json.Marshal(providerRequest)
	if err != nil {
		return llmmodels.ProviderRequest{}, err
	}
	providerRequest.ContextBudget.ActualBytes = len(payload)
	providerRequest.ContextBudget.OverBudget = len(payload) > ceiling.MaxBytes
	if providerRequest.ContextBudget.OverBudget {
		providerRequest.ContextBudget.ContextGateAction = "fail_fast"
		providerRequest.ContextBudget.ContextGateReason = "runtime_provider_ceiling_exceeded"
		providerRequest.ContextBudget.BudgetFailureClass = "provider_ceiling_exceeded"
		// The rendered request itself remains owner-private, but its bounded
		// context budget is the only evidence that explains a preflight refusal.
		// Returning an empty request here made the not-ready path lose section
		// hashes, source refs and the gate disposition before it could be audited.
		return providerRequest, fmt.Errorf("runtime candidate request exceeds provider ceiling: %d > %d", len(payload), ceiling.MaxBytes)
	}
	return providerRequest, nil
}

// validateRuntimeCandidateManifestSupportingFacts is a downstream integrity
// fence, not a manifest compiler. The Orchestrator remains the only owner that
// selects authority and seals the manifest; the LLM owner only proves that
// every snapshot identity referenced by that immutable value is still present
// as the same canonical typed fact before spending a physical provider call.
func validateRuntimeCandidateManifestSupportingFacts(
	manifest runtimecontract.RuntimeCandidateContractManifest,
	resources runtimecontract.RuntimeResourceFacts,
) error {
	manifest = manifest.Normalized()
	resources = resources.Normalized()

	for _, operation := range manifest.Operations {
		for _, snapshotRef := range operation.PrerequisiteSnapshotRefs {
			matched := false
			if resources.TargetSelection != nil && resources.TargetSelection.SnapshotID == snapshotRef {
				matched = true
				if err := resources.TargetSelection.Validate(); err != nil {
					return fmt.Errorf("prerequisite snapshot %q is invalid: %w", snapshotRef, err)
				}
			}
			for _, snapshot := range resources.CapabilityStates {
				if snapshot.SnapshotID != snapshotRef {
					continue
				}
				matched = true
				if snapshot.SnapshotID != runtimecontract.StableRuntimeCapabilityStateSnapshotID(snapshot) {
					return fmt.Errorf("prerequisite snapshot %q has drifted content", snapshotRef)
				}
			}
			for _, observation := range resources.PrerequisiteObservations {
				if observation.ObservationID != snapshotRef {
					continue
				}
				matched = true
				if err := observation.Validate(); err != nil {
					return fmt.Errorf("prerequisite snapshot %q is invalid: %w", snapshotRef, err)
				}
				if observation.OwnerModuleID != operation.OwnerModuleID || !slices.Contains(operation.AdmissibilitySnapshotRefs, observation.ContentHash) {
					return fmt.Errorf("prerequisite snapshot %q does not support manifest owner/admissibility %s", snapshotRef, operation.OwnerModuleID)
				}
			}
			if !matched {
				return fmt.Errorf("prerequisite snapshot %q is missing", snapshotRef)
			}
		}

		for _, snapshotRef := range operation.AdmissibilitySnapshotRefs {
			matched := false
			for _, catalog := range resources.OperationAdmissibilities {
				if catalog.SnapshotID != snapshotRef {
					continue
				}
				matched = true
				if err := catalog.Validate(); err != nil {
					return fmt.Errorf("admissibility snapshot %q is invalid: %w", snapshotRef, err)
				}
				if catalog.OwnerModuleID != operation.OwnerModuleID || !slices.Contains(catalog.OperationKinds, operation.Kind) {
					return fmt.Errorf("admissibility snapshot %q does not support manifest owner/kind %s/%s", snapshotRef, operation.OwnerModuleID, operation.Kind)
				}
			}
			if !matched {
				return fmt.Errorf("admissibility snapshot %q is missing", snapshotRef)
			}
		}
	}
	return nil
}

func validateRuntimeCandidateWorkIntentIntegrity(manifest runtimecontract.RuntimeCandidateContractManifest, prompt *llmmodels.PromptContext) error {
	var expected *runtimecontract.RuntimeImplementationWorkIntentBinding
	if manifest.ImplementationWorkingBinding != nil {
		expected = manifest.ImplementationWorkingBinding.IntentBinding
		if expected == nil || expected.Intent == nil {
			return fmt.Errorf("P2.implementation_intent: missing sealed working intent")
		}
	}
	if prompt == nil {
		return fmt.Errorf("P2.implementation_intent: missing prompt")
	}
	matches := 0
	for _, section := range prompt.Sections {
		if section.ID != "C3.runtime-authority" {
			continue
		}
		var actual struct {
			Context runtimeCandidateVolatileContextProjection `json:"context"`
		}
		if json.Unmarshal([]byte(section.Content), &actual) != nil || !reflect.DeepEqual(expected, actual.Context.ImplementationIntent) {
			return fmt.Errorf("P2.implementation_intent: rendered intent differs from sealed original")
		}
		matches++
	}
	if matches != 1 {
		return fmt.Errorf("P2.implementation_intent: missing or duplicate authority section")
	}
	return nil
}

func validateRuntimeCandidateContextIntegrity(
	definition runtimecontract.RuntimeDefinitionContext,
	context runtimecontract.RuntimeCandidateContext,
	manifest runtimecontract.RuntimeCandidateContractManifest,
	attempt int,
	previousFailure *runtimecontract.RuntimeCandidateCorrectionObservation,
	budget *llmmodels.ProviderContextBudget,
	prompt *llmmodels.PromptContext,
) error {
	if budget == nil || prompt == nil {
		return fmt.Errorf("runtime candidate context integrity requires prompt and budget metadata")
	}
	missing := make([]string, 0, 5)
	sectionContents := make(map[string]string, len(prompt.Sections))
	for _, section := range prompt.Sections {
		sectionContents[section.ID] = strings.TrimSpace(section.Content)
	}
	for _, required := range []struct {
		id    string
		group string
	}{
		{"C0.runtime-candidate-contract", "C0"},
		{"C1.goal-dod", "C1"},
		{"C2.capability-contract", "C2"},
		{"C3.runtime-shared-context", "C3"},
		{"C3.runtime-authority", "C3"},
		{"C4.execution-tail", "C4"},
	} {
		if sectionContents[required.id] == "" {
			missing = append(missing, required.group)
		}
	}
	definition = definition.Normalized()
	context = context.Normalized()
	expectedPreparations := runtimeCandidateApplicablePreparations(context)
	expectedContexts := runtimeCandidateApplicableGenerationContexts(context, manifest)
	var sharedFiles []runtimeSemanticSharedFile
	var usedSources map[string]bool
	var hasSharedC3 bool
	if sf, authCtx, outputContract, used, hasC3, err := runtimeCandidateAuthorityTrackedFromPrompt(prompt); err != nil || !hasC3 || authCtx == nil || outputContract == nil {
		missing = append(missing, "P4.validation_preparation_context")
		missing = append(missing, "P4.input_revision_sources")
	} else {
		sharedFiles, usedSources, hasSharedC3 = sf, used, true
		if authCtx.WorkspaceID != context.WorkspaceID ||
			authCtx.RunID != context.RunID ||
			authCtx.DefinitionRevision != context.DefinitionRevision {
			missing = append(missing, "P0.candidate_shared_context_identity")
		}
		for _, ref := range authCtx.Resources.TargetSnapshotRefs {
			if usedSources != nil {
				usedSources[ref.Source] = true
			}
		}
		if expandRuntimeCandidateAuthorityTargetSnapshots(authCtx, runtimeCandidateSharedFileBodySources(sharedFiles)) != nil ||
			!reflect.DeepEqual(authCtx.ValidationProofPreparations, expectedPreparations) ||
			!reflect.DeepEqual(authCtx.ValidationGenerationContexts, expectedContexts) {
			missing = append(missing, "P4.validation_preparation_context")
		}
		if !runtimeCandidateInputRevisionSourcesMatch(manifest, outputContract.OperationContracts) {
			missing = append(missing, "P4.input_revision_sources")
		}
	}
	if tail, err := validateRuntimeCandidateExecutionTailResult(context, manifest, prompt); err != nil {
		missing = append(missing, err.Error())
	} else if hasSharedC3 && usedSources != nil {
		for _, ref := range tail.WorkFileRefs {
			usedSources[ref.Source] = true
		}
		for i := range sharedFiles {
			ref := fmt.Sprintf("C3.runtime-shared-context.sharedFiles[%d].content", i)
			if !usedSources[ref] {
				missing = append(missing, "P4.unused_shared_file")
				break
			}
		}
	}
	{
		var actual struct {
			Context struct {
				Focus runtimecontract.CoverageFocus `json:"focus"`
			} `json:"context"`
			Decision struct {
				FocusRef string
				Focus    json.RawMessage
			} `json:"decision"`
		}
		if json.Unmarshal([]byte(sectionContents["C3.runtime-authority"]), &actual) != nil || !reflect.DeepEqual(actual.Context.Focus, context.Focus) || actual.Decision.FocusRef != "context.focus" || len(actual.Decision.Focus) != 0 {
			missing = append(missing, "P2.current_focus_reference")
		}

	}
	if definition.GoalDefinition == "" || definition.DoDDefinition == "" || context.RequiredState == "" {
		missing = append(missing, "P0.contract")
	}
	if definition.SourceObligations != nil {
		var rendered runtimeCandidateDefinitionProjection
		if json.Unmarshal([]byte(sectionContents["C1.goal-dod"]), &rendered) != nil || !runtimecontract.SameRuntimeSourceObligationInventory(rendered.SourceObligations, definition.SourceObligations) {
			missing = append(missing, "P0.source_obligation_inventory")
		}
	}
	if context.Focus.ID == "" || len(context.Focus.CoverageWorkItemIDs) == 0 {
		missing = append(missing, "P2.coverage_scope")
	}
	if !runtimecontract.RuntimeCandidateChangeReviewApplicable(context.RequiredState) && context.ChangeReview != nil {
		missing = append(missing, "P4.change_review_applicability")
	}
	if context.Resources.ProviderCeiling == nil {
		missing = append(missing, "P4.current_snapshots")
	}
	if attempt > 0 && context.Failure == nil && previousFailure == nil {
		// The retry failure itself is supplied separately in C4, but an absent
		// current failure would make the repair authority inconsistent.
		missing = append(missing, "P1.current_failure")
	}
	if len(budget.RedactedPaths) > 0 && budget.RedactionApplied {
		missing = append(missing, "protected_context_redacted")
	}
	if len(missing) == 0 {
		return nil
	}
	budget.IntegrityWarnings = uniqueStrings(append(budget.IntegrityWarnings, missing...))
	return fmt.Errorf("runtime candidate context integrity missing or conflicted: %s", strings.Join(missing, ", "))
}

// A correction composes a new tail with an already committed C0-C3 source.
// Verify new content and its exact references without rendering that source
// again through the current projection implementation.
func validateRuntimeCandidateExecutionTail(context runtimecontract.RuntimeCandidateContext, manifest runtimecontract.RuntimeCandidateContractManifest, prompt *llmmodels.PromptContext) error {
	_, err := validateRuntimeCandidateExecutionTailResult(context, manifest, prompt)
	return err
}

func validateRuntimeCandidateExecutionTailResult(context runtimecontract.RuntimeCandidateContext, manifest runtimecontract.RuntimeCandidateContractManifest, prompt *llmmodels.PromptContext) (runtimeCandidateExecutionTailProjection, error) {
	context = context.Normalized()
	tail, err := runtimeCandidateExecutionTailForIntegrity(context, manifest, prompt)
	if err != nil {
		return tail, err
	}
	if !reflect.DeepEqual(tail.ChangeReview, context.ChangeReview) || tail.ChangeReviewResponsibility != runtimeCandidateChangeReviewInstruction(context.ChangeReview) ||
		!reflect.DeepEqual(tail.AcceptedEvidence, runtimeProviderSafeEvidence(runtimeCandidateRelevantEvidence(context, context.Evidence.Accepted))) ||
		!reflect.DeepEqual(tail.RejectedEvidence, runtimeCandidateExpectedExpandedRejectedEvidence(context, runtimeCurrentValidationFailure(context))) ||
		!reflect.DeepEqual(tail.Assessments, runtimeProviderSafeAssessments(runtimeCandidateRelevantAssessments(context))) {
		return tail, fmt.Errorf("P4.causal_execution_tail")
	}
	return tail, nil
}

func populateRuntimeCandidateContextBudget(budget *llmmodels.ProviderContextBudget, prompt *llmmodels.PromptContext) {
	if budget == nil || prompt == nil {
		return
	}
	budget.IncludedSections = nil
	budget.SourceRefs = nil
	budget.ProtectedFields = nil
	for _, section := range prompt.Sections {
		if strings.TrimSpace(section.ID) == "" || strings.TrimSpace(section.Content) == "" {
			continue
		}
		budget.IncludedSections = append(budget.IncludedSections, section.ID)
		budget.SourceRefs = append(budget.SourceRefs, section.SourceRefs...)
		if section.Protected {
			switch promptSectionGroup(section.ID) {
			case "C0", "C1":
				budget.ProtectedFields = append(budget.ProtectedFields, "P0.contract")
			case "C3":
				budget.ProtectedFields = append(budget.ProtectedFields, "P2.coverage_scope", "P4.current_snapshots")
			case "C4":
				budget.ProtectedFields = append(budget.ProtectedFields, "P1.current_failure", "P3.current_evidence")
			}
		}
	}
	budget.IncludedSections = uniqueStrings(budget.IncludedSections)
	budget.SourceRefs = uniqueStrings(budget.SourceRefs)
	budget.ProtectedFields = uniqueStrings(budget.ProtectedFields)
}
