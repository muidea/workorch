package llm

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// Byte accounting is an observation of the existing request, never a token
// estimate, budget allocation, input selection or raw-content log.
func runtimeProviderSectionMetrics(s models.PromptSection) models.ProviderCacheSectionHash {
	m := models.ProviderCacheSectionHash{BodyBytes: len(s.Content), ExpandedBytes: len(s.Content)}
	switch promptSectionGroup(s.ID) {
	case "C0":
		m.Applicability = "runtime_contract"
	case "C1":
		m.Applicability = "sealed_definition_and_original_sources"
	case "C2":
		m.Applicability = "declarative_capability_contract"
	case "C3":
		m.Applicability = "current_request_authority"
	case "C4":
		m.Applicability = "execution_and_correction_facts"
	case "C5":
		m.Applicability = "acceptance_references"
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(s.Content), &fields) != nil {
		return m
	}
	switch s.ID {
	case "C1.derivation-input", "C1.specification-source", "C1.specification-snapshot":
		m.Applicability = "exact_unconfirmed_authoring_sources"
	case "C2.specification-profiles":
		m.Applicability = "source_applicable_authoring_declarations"
	case "C3.specification-request":
		m.Applicability = "current_authoring_task"
	}
	keys := make([]string, 0, len(fields))
	allowed := runtimeMetricComponentNames(s.ID)
	for key := range fields {
		if allowed[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		m.Components = append(m.Components, models.ProviderContextComponent{Path: key, Bytes: len(fields[key]), Applicability: "included", Reason: "current_phase_input", Source: s.ID})
	}
	switch s.ID {
	case "C1.goal-dod":
		var wire runtimeDefinitionWire
		var p runtimeCandidateDefinitionProjection
		if json.Unmarshal([]byte(s.Content), &wire) == nil && json.Unmarshal([]byte(s.Content), &p) == nil {
			raw, _ := json.Marshal(runtimeDefinitionInline(p))
			m.ExpandedBytes = len(raw)
			m.LocalReferences = len(wire.TextRefs)
		}
	case "C3.semantic-authority":
		var wire runtimeSemanticAuthoritySectionWire
		if json.Unmarshal([]byte(s.Content), &wire) == nil {
			m.LocalReferences = len(wire.SharedFileRefs) + len(wire.IntentRefs)
		}
	}
	return m
}

// Audit field names come only from the owner's closed projection, never from
// arbitrary JSON keys in business text or another prompt family.
func runtimeMetricComponentNames(section string) map[string]bool {
	ret := map[string]bool{}
	var t reflect.Type
	switch section {
	case "C1.goal-dod":
		t = reflect.TypeFor[runtimeDefinitionWire]()
	case runtimeSharedFilesSectionID:
		t = reflect.TypeFor[runtimeCandidateSharedContextProjection]()
		for _, name := range []string{"definitionSeed", "contextEncoding", "soul"} {
			ret[name] = true
		}
	case "C3.semantic-authority":
		t = reflect.TypeFor[runtimeSemanticAuthoritySectionWire]()
	case "C4.semantic-tail":
		t = reflect.TypeFor[runtimeSemanticTailProjection]()
	case "C4.execution-tail":
		t = reflect.TypeFor[runtimeCandidateExecutionTailProjection]()
	case "C3.runtime-authority":
		for _, name := range []string{"decision", "transaction", "outputContract", "context"} {
			ret[name] = true
		}
	case "C1.derivation-input", "C1.specification-source", "C1.specification-snapshot", "C2.specification-profiles", "C3.specification-request":
		for _, name := range []string{"goal", "userRequirements", "templateRequirements", "candidateAcceptance", "inputHash", "templateHash", "resourceSnapshotHash", "resources", "expectedResources", "goalTextHash", "profiles", "sourceApplicableVerificationDeclarations", "profileSnapshotHashes", "requiredEvidencePurposes", "wireContractRef", "wireContractHash", "outputShape", "reviewEvidenceRefs", "proposalHash", "specification", "requiredRequirementIDs", "kind"} {
			ret[name] = true
		}
	case "C2.capability-contract":
		for _, name := range []string{"capabilityKinds", "executionContract"} {
			ret[name] = true
		}
	}
	if t != nil {
		for _, field := range reflect.VisibleFields(t) {
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name != "" && name != "-" && !field.Anonymous {
				ret[name] = true
			}
		}
	}
	return ret
}

// Selection metadata uses closed owner fields/reasons only. It neither logs
// business keys/text nor claims that included observations passed acceptance.
func runtimeProviderContextSectionMetrics(s models.PromptSection, prompt *models.PromptContext) models.ProviderCacheSectionHash {
	m := runtimeProviderSectionMetrics(s)
	if prompt == nil {
		return m
	}
	add := func(path, source, reason string, present bool, value any) {
		raw, _ := json.Marshal(value)
		state, size := "included", len(raw)
		if !present {
			state, size = "excluded", 0
		}
		component := models.ProviderContextComponent{Path: path, Bytes: size, Applicability: state, Reason: reason, Source: source}
		for i := range m.Components {
			if m.Components[i].Path == path {
				m.Components[i] = component
				return
			}
		}
		m.Components = append(m.Components, component)
	}
	switch s.ID {
	case "C3.semantic-authority":
		if _, p, _, _, err := parseRuntimeSemanticC3FromPrompt(prompt); err == nil && m.LocalReferences > 0 {
			inline := runtimeSemanticAuthorityInline(p)
			wire := runtimeSemanticAuthoritySectionWire{
				WorkContext:       inline.WorkContext,
				Manifest:          inline.Manifest,
				PlanStep:          inline.PlanStep,
				OutputInstruction: inline.OutputInstruction,
				BatchID:           inline.BatchID,
				BatchSequence:     inline.BatchSequence,
				BatchCoverageIDs:  inline.BatchCoverageIDs,
			}
			if raw, err := json.Marshal(wire); err == nil {
				m.ExpandedBytes = len(raw)
			}
		}
	case runtimeSharedFilesSectionID:
		var shared runtimeCandidateSharedContextProjection
		if json.Unmarshal([]byte(s.Content), &shared) == nil {
			recomputeExpanded := false
			if shared.ChangeReview != nil {
				refsCount := len(shared.ChangeReview.FileRefs) + len(shared.ChangeReview.BaselineRefs) + len(shared.ChangeReview.ValueRefs)
				if refsCount != 0 {
					m.LocalReferences += refsCount
					sharedSources := runtimeCandidateSharedFileBodySources(shared.SharedFiles)
					if expanded, err := expandCandidateAuthorityChangeReview(shared.ChangeReview, sharedSources); err == nil {
						shared.ChangeReview.RuntimeChangeReviewContext = expanded
						shared.ChangeReview.FileRefs = nil
						shared.ChangeReview.BaselineRefs = nil
						shared.ChangeReview.ValueRefs = nil
						recomputeExpanded = true
					}
				}
			}
			if recomputeExpanded && m.LocalReferences > 0 {
				if raw, err := json.Marshal(shared); err == nil {
					m.ExpandedBytes = len(raw)
				}
			}
			if shared.Activation.Memories != nil || len(shared.Activation.Skills) > 0 || len(shared.Activation.MCPServerIDs) > 0 {
				add("activation.memories", "owner.activation.memories", "explicit_activation_snapshot_no_stage_selector", len(shared.Activation.Memories) > 0, shared.Activation.Memories)
			}
		}
	case "C3.runtime-authority":
		var p struct {
			Context        runtimeCandidateVolatileContextProjection `json:"context"`
			OutputContract runtimeCandidateOutputContractProjection  `json:"outputContract"`
			Decision       json.RawMessage                           `json:"decision,omitempty"`
			Transaction    json.RawMessage                           `json:"transaction,omitempty"`
		}
		if json.Unmarshal([]byte(s.Content), &p) == nil {
			sharedFiles, mergedPtr, _, hasC3, mergeErr := runtimeCandidateAuthorityFromPrompt(prompt)
			hasMerged := mergeErr == nil && hasC3 && mergedPtr != nil
			var merged runtimeCandidateAuthorityProjection
			if hasMerged {
				merged = *mergedPtr
			}
			sharedSources := runtimeCandidateSharedFileBodySources(sharedFiles)
			recomputeExpanded := false
			genRefs := 0
			for _, g := range p.Context.ValidationGenerationContexts {
				genRefs += len(g.FileRefs) + len(g.ExistingInputFileRefs)
			}
			m.LocalReferences += genRefs
			if genRefs != 0 && len(sharedSources) > 0 && expandRuntimeCandidateGenerationFileRefs(p.Context.ValidationGenerationContexts, sharedSources, nil) == nil {
				recomputeExpanded = true
			}
			inputRevRefs := 0
			for oi := range p.OutputContract.OperationContracts {
				if rev := p.OutputContract.OperationContracts[oi].InputRevision; rev != nil {
					inputRevRefs += len(rev.FileRefs)
				}
			}
			m.LocalReferences += inputRevRefs
			if inputRevRefs != 0 && hasMerged && expandRuntimeCandidateInputRevisionFileRefs(&p.OutputContract, sharedSources, nil) == nil {
				recomputeExpanded = true
			}
			if len(p.Context.Resources.TargetSnapshotRefs) != 0 && hasMerged {
				m.LocalReferences += len(p.Context.Resources.TargetSnapshotRefs)
				if expandRuntimeCandidateAuthorityTargetSnapshots(&merged, sharedSources) == nil {
					p.Context.Resources = merged.Resources
					p.Context.Resources.TargetSnapshotRefs, p.Context.Resources.TargetSnapshotReferenceRule = nil, ""
					recomputeExpanded = true
				}
			}
			if recomputeExpanded {
				raw, _ := json.Marshal(p)
				m.ExpandedBytes = len(raw)
			}
			if hasMerged {
				work := merged.RequiredState == rc.ConvergenceStateNeedStateChange
				corpusReason := "sealed_state_change_source_and_dependencies"
				if !work {
					corpusReason = "sealed_task_consumes_bindings_and_observations_not_generation"
				} else if len(p.Context.ValidationGenerationContexts) == 0 {
					corpusReason = "no_matching_owner_generation_declaration"
				}
				add("context.validationGenerationContexts", "owner.operationAdmissibilities.validationSurfaces", corpusReason, len(p.Context.ValidationGenerationContexts) > 0, p.Context.ValidationGenerationContexts)
				preparationReason := "sealed_state_change_source_and_dependencies"
				if !work {
					preparationReason = "sealed_task_consumes_bindings_and_observations_not_generation"
				} else if len(p.Context.ValidationProofPreparations) == 0 {
					preparationReason = "no_preparation_for_selected_prospective_targets"
				}
				add("context.validationProofPreparations", "owner.focus.prospectiveTargets", preparationReason, len(p.Context.ValidationProofPreparations) > 0, p.Context.ValidationProofPreparations)
			}
		}
	case "C4.semantic-tail":
		var p runtimeSemanticTailProjection
		if json.Unmarshal([]byte(s.Content), &p) == nil {
			add("executionHistory", "owner.semantic.executionHistory", "work_and_proof_causal_receipts_ordering_excluded", p.ExecutionHistory.Hash != "", p.ExecutionHistory)
			m.LocalReferences = len(p.ChangeReviewFileRefs) + len(p.ChangeReviewBaselineRefs) + len(p.ChangeReviewValueRefs) + len(p.ExecutionHistoryValidationRefs)
			historyRefsExpanded := expandSemanticExecutionHistoryValidationRefs(&p) == nil
			if historyRefsExpanded {
				p.ExecutionHistoryValidationRefs = nil
				p.ExecutionHistoryValidationRefRule = ""
			}
			changeReviewReason := "exact_current_target_mutation_corpus"
			reviewExpanded := len(p.ChangeReviewFileRefs) == 0 && len(p.ChangeReviewBaselineRefs) == 0 && len(p.ChangeReviewValueRefs) == 0
			if _, authority, sharedRaw, _, err := parseRuntimeSemanticC3FromPrompt(prompt); err == nil {
				if p.ChangeReview == nil && (authority.WorkContext == nil || authority.PlanStep != rc.RuntimeSemanticPlanStepCoverageOrder || authority.Manifest.ImplementationPurpose == nil) {
					changeReviewReason = "non_work_review_semantic_stage_excludes_change_review"
				}
				reviewSources := semanticSharedFileBodySourcesFromJSON(sharedRaw)
				if expandChangeReviewFiles(p.ChangeReview, p.ChangeReviewFileRefs, reviewSources) == nil && expandChangeReviewBaselinesAndValues(p.ChangeReview, p.ChangeReviewBaselineRefs, p.ChangeReviewValueRefs, reviewSources) == nil {
					p.ChangeReviewBaselineRefs = nil
					p.ChangeReviewValueRefs = nil
					p.ChangeReviewFileRefs = nil
					reviewExpanded = true
				}
			}
			if historyRefsExpanded && reviewExpanded && m.LocalReferences > 0 {
				raw, _ := json.Marshal(p)
				m.ExpandedBytes = len(raw)
			}
			add("changeReview", "owner.committedDispatches_and_scoped_observation", changeReviewReason, p.ChangeReview != nil, p.ChangeReview)
		}
	case "C4.execution-tail":
		var tail runtimeCandidateExecutionTailProjection
		if json.Unmarshal([]byte(s.Content), &tail) == nil {
			m.LocalReferences = len(tail.WorkFileRefs)
			if tail.ChangeReviewRef != "" {
				m.LocalReferences++
			}
			for _, ev := range tail.RejectedEvidence {
				if ev.ValidationRef != "" {
					m.LocalReferences++
				}
			}
			if expandRuntimeCandidateFiles(&tail, prompt) == nil && expandRuntimeCandidateTailValidationRefs(&tail) == nil {
				tail.WorkFileRefs, tail.ReferenceRule, tail.ChangeReviewRef = nil, "", ""
				raw, _ := json.Marshal(tail)
				m.ExpandedBytes = len(raw)
			}
			changeReviewReason := "exact_current_target_mutation_corpus"
			for _, section := range prompt.Sections {
				if section.ID != "C3.runtime-authority" {
					continue
				}
				var auth struct {
					Context runtimeCandidateVolatileContextProjection `json:"context"`
				}
				if json.Unmarshal([]byte(section.Content), &auth) == nil && !rc.RuntimeCandidateChangeReviewApplicable(auth.Context.RequiredState) && tail.ChangeReview == nil {
					changeReviewReason = "non_assessment_stage_consumes_sealed_task_not_change_review"
				}
			}
			add("changeReview", "owner.committedDispatches_and_scoped_observation", changeReviewReason, tail.ChangeReview != nil, tail.ChangeReview)
			add("latestAcceptedEvidence", "owner.evidence.accepted", "current_focus_cwi_allowed_refs_or_failure", len(tail.AcceptedEvidence) > 0, tail.AcceptedEvidence)
			add("latestRejectedEvidence", "owner.evidence.rejected", "current_focus_cwi_or_exact_failure_no_recent_cutoff", len(tail.RejectedEvidence) > 0, tail.RejectedEvidence)
			add("recentAssessments", "owner.assessments", "current_focus_or_cwi", len(tail.Assessments) > 0, tail.Assessments)
		}
	}
	return m
}
