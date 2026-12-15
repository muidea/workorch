package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestCompactSemanticPlanPromptSchemaRemovesProseMetadata(t *testing.T) {
	raw := []byte(`{"type":"object","title":"large","description":"prose","properties":{"x":{"type":"string","description":"field prose","examples":["value"]}}}`)
	compact := string(compactSemanticPlanPromptSchema(raw))
	if strings.Contains(compact, "description") || strings.Contains(compact, "examples") || strings.Contains(compact, "title") {
		t.Fatalf("compact schema retained prose metadata: %s", compact)
	}
	if !strings.Contains(compact, `"properties"`) || !strings.Contains(compact, `"type":"string"`) {
		t.Fatalf("compact schema lost structural metadata: %s", compact)
	}
}

func runtimeSemanticWorkProviderRequestForTest(t *testing.T, purpose bool, revisions ...*runtimecontract.RuntimeValidationInputRevision) llmmodels.RuntimeCandidateRequest {
	return runtimeSemanticWorkProviderSourceRequestForTest(t, purpose, 0, revisions...)
}

func runtimeSemanticWorkProviderSourceRequestForTest(t *testing.T, purpose bool, sourceCount int, revisions ...*runtimecontract.RuntimeValidationInputRevision) llmmodels.RuntimeCandidateRequest {
	t.Helper()
	request := runtimeSemanticProviderTestRequest(t)
	ctx := &request.SemanticContext
	policy := runtimecontract.RuntimeImplementationWorkPolicy{ProtocolRef: runtimecontract.RuntimeImplementationWorkProtocolV1, OwnerModuleID: runtimecontract.RuntimeModuleFile,
		AllowedOperations: []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileWrite}}, AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
		TargetSelectorRef: "work-scope", TargetSelectorOwnerRef: "profile/work", TargetSelectorSubjectRef: "implementation", TargetSelectorCandidateRefs: []string{"main.go"},
		MaxRepeatedWorkStates: 2, MaxTargetsPerRound: 1, RequireFreshObservation: true, RequireFreshValidation: true, ProtectValidationInputs: true}
	var revision *runtimecontract.RuntimeValidationInputRevision
	if len(revisions) > 0 {
		revision = revisions[0].Clone()
		policy.InputRevisionProtocolRef = runtimecontract.RuntimeValidationInputRevisionProtocolV1
		policy.MaxInputRevisionsPerCWI = sourceCount
		policy.AllowedOperations = []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.StepKindFileEdit}}
		ctx.Definition.CapabilityContract = []string{runtimecontract.StepKindFileEdit}
	}
	ctx.Activation.ExecutionContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{ID: "work", EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{{ID: "*", Scope: "dodItem", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ImplementationWorkPolicy: &policy}}}}
	item := ctx.DefinitionSeed.CoverageItems[0]
	focus := runtimecontract.RuntimeDefinitionFocus{ID: "focus-work", SliceID: item.SliceID, AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, EvidenceDeclarationRef: "definition/dodItem/" + item.SourceID, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ImplementationWorkPolicy: &policy}
	catalog := request.SemanticManifest.OwnerCatalogs[0].Clone()
	if revision != nil {
		catalog.OperationKinds = []string{runtimecontract.StepKindFileEdit}
	}
	catalog.SelectorRefs = []string{"work-scope"}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	observation := runtimecontract.RuntimePrerequisiteObservation{PrerequisiteID: "manifest-work", Kind: runtimecontract.PrerequisiteKindManifest, OwnerModuleID: runtimecontract.RuntimeModuleFile, ContentHash: catalog.ObservedRevision,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{OwnerModuleID: runtimecontract.RuntimeModuleFile, Domain: runtimecontract.RuntimeResourceWorkspaceTree, SubjectRef: "workspace_deliverable", Revision: catalog.ObservedRevision}}}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	scopeRequest, err := runtimecontract.CompileRuntimeImplementationWorkScopeRequest(ctx.WorkspaceID, ctx.RunID, "authority-work", ctx.DefinitionSeed, []runtimecontract.RuntimeDefinitionFocus{focus}, ctx.Activation.ExecutionContract.ProfileContracts, item.ID,
		runtimecontract.RuntimeWorkspaceManifestBinding{Manifest: runtimecontract.WorkspaceManifest{Revision: catalog.ObservedRevision, TargetRefs: []string{"main.go"}}, Observation: observation})
	if err != nil {
		t.Fatal(err)
	}
	if revision != nil {
		revision.WorkspaceID, revision.RunID, revision.DefinitionSeedHash = ctx.WorkspaceID, ctx.RunID, ctx.DefinitionSeed.Hash
		revision.Binding.CoverageWorkItemID = item.ID
		if revision.Binding.InputReview != nil {
			revision.Binding.InputReview.Files[0].TargetRef = "main.go"
		}
		revision.InputTargetRefs = []string{"main.go"}
		for i := range revision.Report.Checks {
			revision.Report.Checks[i].InputTargetRefs = []string{"main.go"}
			for j := range revision.Report.Checks[i].Obligations {
				revision.Report.Checks[i].Obligations[j].InputTargetRefs = []string{"main.go"}
			}
		}
		if revision.Binding.InputReview != nil {
			revision.Binding.InputReview.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(*revision.Binding.InputReview, revision.Binding)
			revision.Report.SubjectHash = revision.Binding.InputReview.Hash
		}
		sources := runtimecontract.RuntimeImplementationWorkScopeSources{WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID, AuthoritySnapshotID: "authority-work", Seed: ctx.DefinitionSeed, Focuses: []runtimecontract.RuntimeDefinitionFocus{focus}, Profiles: ctx.Activation.ExecutionContract.ProfileContracts, CoverageWorkItemID: item.ID, ManifestBinding: scopeRequest.ManifestBinding, InputRevision: revision}
		scopeRequest, err = sources.Compile()
		if err != nil {
			t.Fatal(err)
		}
	}
	selection := runtimecontract.RuntimeTargetSelection{PrerequisiteID: scopeRequest.RequestID, OwnerModuleID: policy.OwnerModuleID, TargetRole: "implementation_work", SelectorRef: policy.TargetSelectorRef, SelectorOwnerRef: policy.TargetSelectorOwnerRef, SelectorSubjectRef: policy.TargetSelectorSubjectRef, SelectorCandidateRefs: policy.TargetSelectorCandidateRefs,
		Disposition: runtimecontract.RuntimeTargetSelectionSelected, TargetRefs: []string{"main.go"}, CandidateTargetRefs: []string{"main.go"}, CandidateCount: 1, ObservedRevision: catalog.ObservedRevision}
	selection.SnapshotID = runtimecontract.StableRuntimeTargetSelectionSnapshotID(selection)
	observation.PrerequisiteID, observation.Kind, observation.ContentHash = scopeRequest.RequestID, runtimecontract.PrerequisiteKindTargetSelection, selection.SnapshotID
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	scope := runtimecontract.RuntimeImplementationWorkScopeObservation{Request: scopeRequest, Selection: selection, Observation: observation}
	scope.Content = &runtimecontract.RuntimeImplementationWorkContent{ProtocolRef: runtimecontract.RuntimeImplementationWorkContentV1, ManifestRevision: selection.ObservedRevision}
	for _, target := range selection.TargetRefs {
		body := "original work bytes"
		h := sha256.Sum256([]byte(body))
		scope.Content.Snapshots = append(scope.Content.Snapshots, runtimecontract.TargetSnapshot{TargetRef: target, Content: body, ContentHash: hex.EncodeToString(h[:]), ContentState: runtimecontract.SnapshotContentStateComplete, Size: int64(len(body))})
	}
	var manifest runtimecontract.RuntimeSemanticPlanManifest
	if purpose {
		manifest, err = runtimecontract.CompileRuntimeSemanticImplementationPurposeManifest(ctx.WorkspaceID, ctx.RunID, ctx.Definition, ctx.DefinitionSeed, []runtimecontract.RuntimeDefinitionFocus{focus}, ctx.Activation.ExecutionContract, []runtimecontract.RuntimeOperationAdmissibility{catalog}, runtimecontract.RuntimeImplementationWorkScopePreview{Request: scopeRequest, Observation: &scope}, nil, nil, nil)
		ctx.PlanStep, ctx.BatchID, ctx.BatchSequence, ctx.BatchCoverageWorkItemIDs = runtimecontract.RuntimeSemanticPlanStepCoverageOrder, "", 0, nil
	} else {
		round := runtimecontract.RuntimeImplementationWorkRound{WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID, StartupInputHash: ctx.Definition.StartupInputHash, DefinitionSeedHash: ctx.DefinitionSeed.Hash, CoverageWorkItemID: item.ID, PolicyHash: runtimecontract.StableRuntimeImplementationWorkPolicyHash(policy), Ordinal: 1, ScopeRequest: scopeRequest, ScopeObservation: &scope}
		round.Hash = runtimecontract.StableRuntimeImplementationWorkRoundHash(round)
		manifest, err = runtimecontract.CompileRuntimeSemanticPlanManifestForImplementationWork(ctx.WorkspaceID, ctx.RunID, ctx.Definition, ctx.DefinitionSeed, []runtimecontract.RuntimeDefinitionFocus{focus}, ctx.Activation.ExecutionContract, []runtimecontract.RuntimeOperationAdmissibility{catalog}, round)
	}
	if err != nil {
		t.Fatal(err)
	}
	request.SemanticManifest = manifest
	ctx.WorkContext = &runtimecontract.RuntimeSemanticWorkContext{Content: scope.Content.Clone()}
	ctx.CoverageProgress, err = runtimecontract.BuildRuntimeSemanticCoverageProgress(*ctx, manifest, runtimecontract.RuntimeFacts{WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID, DefinitionRevision: ctx.Definition.Revision, DefinitionSeed: ctx.DefinitionSeed, EvidenceRevision: "evidence-1", Coverage: runtimecontract.InitialRuntimeCoverageFacts(ctx.DefinitionSeed.CoverageItems)}, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx.ExecutionHistory, err = runtimecontract.BuildRuntimeSemanticExecutionHistory(*ctx, manifest, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	budget, err := runtimecontract.BuildRuntimeExecutionBudgetView(ctx.WorkspaceID, ctx.RunID, 1, runtimecontract.RuntimeExecutionBudgetLedger{Policy: runtimecontract.DefaultRuntimeExecutionBudgetPolicy()}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx.ExecutionBudget, err = runtimecontract.BuildRuntimeSemanticExecutionBudget(*ctx, manifest, budget, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.StablePrefixHash = runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(ctx.Definition, ctx.Activation.ExecutionContract)
	return request
}

func TestRuntimeSemanticWorkPurposeAndProofProviderContracts(t *testing.T) {
	for _, purpose := range []bool{true, false} {
		t.Run(map[bool]string{true: "purpose", false: "proof"}[purpose], func(t *testing.T) {
			request := runtimeSemanticWorkProviderRequestForTest(t, purpose)
			before, _ := json.Marshal(request)
			provider, err := runtimeSemanticPlanProviderRequest(request)
			if err != nil {
				t.Fatal(err)
			}
			authority := mustParseSemanticC3(t, provider.PromptContext)
			var work *runtimeSemanticImplementationWorkProjection
			if purpose {
				work = authority.Manifest.ImplementationPurpose
			} else {
				work = authority.Manifest.ProofObligations[0].ImplementationWork
			}
			if work == nil || work.TerminalEvidenceCredit || !reflect.DeepEqual(work.Scope.TargetRefs, []string{"main.go"}) || !reflect.DeepEqual(work.Policy, request.SemanticManifest.ProofObligations[0].ImplementationWork.Scope.Request.Policy) {
				t.Fatal("provider lost original no-credit work scope/policy")
			}
			if provider.PromptContext.Sections[0].Content != runtimeSemanticPlanContractCatalog() || !strings.Contains(authority.OutputInstruction, "implementation") {
				t.Fatal("work purpose lost complete C0 or dynamic instruction")
			}
			for _, field := range []string{"main.go", "authority-work", work.RoundHash, work.Scope.SnapshotID} {
				if strings.Contains(provider.PromptContext.Sections[0].Content, field) {
					t.Fatal("volatile work source entered C0")
				}
			}
			tamperedData, _ := json.Marshal(provider.PromptContext)
			var tampered llmmodels.PromptContext
			if err := json.Unmarshal(tamperedData, &tampered); err != nil {
				t.Fatal(err)
			}
			if purpose {
				authority.Manifest.ImplementationPurpose = nil
			} else {
				authority.Manifest.ProofObligations[0].ImplementationWork = nil
			}
			setSemanticC3(t, &tampered, authority)
			if err := validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, provider.ContextBudget, &tampered); err == nil {
				t.Fatal("missing work C3 preimage passed integrity")
			}
			limited := request
			limited.SemanticContext = request.SemanticContext.Clone()
			limited.SemanticContext.ProviderCeiling.MaxBytes = 1024
			if rejected, err := runtimeSemanticPlanProviderRequest(limited); err == nil || !rejected.ContextBudget.OverBudget {
				t.Fatal("work render silently bypassed sealed ceiling")
			}
			after, _ := json.Marshal(request)
			if string(before) != string(after) {
				t.Fatal("provider work rendering mutated original input")
			}
		})
	}
}

func TestRuntimeSemanticWorkPurposeNativeAndPromptRemainEquivalent(t *testing.T) {
	request := runtimeSemanticWorkProviderRequestForTest(t, true)
	provider, err := runtimeSemanticPlanProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	manifest := request.SemanticManifest
	document := runtimecontract.RuntimeSemanticPlanDocument{SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{manifest.CoverageItems[0].ID}, ImplementationPurpose: runtimecontract.RuntimeImplementationWorkPurposeEffect}
	w := manifest.ProofObligations[0].ImplementationWork
	document.ImplementationIntent = &runtimecontract.RuntimeImplementationIntent{DeclarationRef: manifest.ProofObligations[0].DeclarationRef, ContentHash: w.Scope.Content.Hash(), RemainingWork: "Implement the complete original requirement", Reason: "current content needs a bounded effect"}
	for _, ref := range runtimecontract.RuntimeImplementationRequirementRefs(manifest, *w, document.ImplementationIntent.DeclarationRef) {
		document.ImplementationIntent.RequirementReviews = append(document.ImplementationIntent.RequirementReviews, runtimecontract.RuntimeImplementationRequirementReview{RequirementRef: ref, WorkRequired: true})
		document.ImplementationIntent.SelectedRequirementRefs = append(document.ImplementationIntent.SelectedRequirementRefs, ref)
	}
	payload, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(manifest, document)
	if err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		transport := responsesTextForRequest(llmmodels.ProviderCapabilities{JSONSchemaResponse: enabled}, provider)
		if enabled && (transport == nil || transport.Format == nil || transport.Format.Type != "json_schema" || !transport.Format.Strict) {
			t.Fatal("native purpose schema was not dispatched")
		}
		if !enabled && transport != nil {
			t.Fatal("prompt mode gained independent native schema")
		}
		decoded, err := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, payload)
		if err != nil || decoded.ImplementationPurpose != document.ImplementationPurpose {
			t.Fatalf("mode %t lost sole purpose: %v", enabled, err)
		}
		for name, mutate := range map[string]func(map[string]any){
			"missing":          func(v map[string]any) { delete(v, "implementationPurpose") },
			"null":             func(v map[string]any) { v["implementationPurpose"] = nil },
			"invalid":          func(v map[string]any) { v["implementationPurpose"] = "next_action" },
			"second authority": func(v map[string]any) { v["nextAction"] = "file/write" },
		} {
			var invalid map[string]any
			if err := json.Unmarshal(payload, &invalid); err != nil {
				t.Fatal(err)
			}
			mutate(invalid)
			raw, _ := json.Marshal(invalid)
			if _, err := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, raw); err == nil {
				t.Fatalf("mode %t accepted %s", enabled, name)
			}
		}
	}
	// ordinal/history 都只进入 C3；同一 sealed Profile 的稳定 sections 逐字不变。
	for _, ordinal := range []int{2, 3} {
		changed := request
		changed.SemanticManifest = request.SemanticManifest.Clone()
		work := changed.SemanticManifest.ProofObligations[0].ImplementationWork
		work.Ordinal, work.PrecedingReceiptSetHash = ordinal, fmt.Sprint("set-", ordinal-1)
		work.RepeatedWorkStates = ordinal - 1
		work.EffectAvailable = work.RepeatedWorkStates < work.Scope.Request.Policy.MaxRepeatedWorkStates
		work.PreviousRound = &runtimecontract.RuntimeImplementationRoundReviewSource{Ordinal: ordinal - 1, DispatchID: fmt.Sprint("dispatch-", ordinal-1), ReceiptSetHash: work.PrecedingReceiptSetHash, IntentBinding: &runtimecontract.RuntimeImplementationWorkIntentBinding{Intent: document.ImplementationIntent.Clone(), Source: runtimecontract.RuntimeImplementationWorkPurposeChoice{CoverageWorkItemID: work.Scope.Request.CoverageWorkItemID}}, Before: work.Scope.Content.Snapshots}

		changed.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(changed.SemanticManifest)
		changed.SemanticContext = request.SemanticContext.Clone()
		for n := 1; n < ordinal; n++ {
			changed.SemanticContext.WorkContext.PriorRounds = append(changed.SemanticContext.WorkContext.PriorRounds, runtimecontract.RuntimeSemanticWorkRound{Ordinal: n, DispatchID: fmt.Sprint("dispatch-", n), ReceiptSetHash: fmt.Sprint("set-", n), Intent: work.PreviousRound.IntentBinding.Intent.Clone(), Targets: []runtimecontract.RuntimeSemanticWorkTarget{{OperationID: "op", TargetRefs: []string{"main.go"}, ReceiptRef: "receipt", ReceiptHash: "hash"}}})
		}
		if ordinal == 3 {
			changed.SemanticContext.WorkContext.RepeatedWorkPriorOrdinals = []int{1, 2}
		}
		refreshSemanticProgressForTest(t, &changed)
		next, err := runtimeSemanticPlanProviderRequest(changed)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			if next.PromptContext.Sections[i].Content != provider.PromptContext.Sections[i].Content {
				t.Fatalf("ordinal %d drifted C%d", ordinal, i)
			}
		}
		if next.ContextBudget.CachePlan.RenderedStablePrefixHash != provider.ContextBudget.CachePlan.RenderedStablePrefixHash || next.ContextBudget.CachePlan.StablePrefixHash != provider.ContextBudget.CachePlan.StablePrefixHash {
			t.Fatal("ordinal drifted stable prefix")
		}
		var dynamicSections strings.Builder
		for _, sec := range next.PromptContext.Sections[3:] {
			dynamicSections.WriteString(sec.Content)
		}
		if ordinal == 2 && strings.Contains(dynamicSections.String(), "repeatedWorkPriorOrdinals") {
			t.Fatalf("unexpected repeatedWorkPriorOrdinals when empty in C3+: %s", dynamicSections.String())
		}
		if ordinal == 3 {
			if !strings.Contains(dynamicSections.String(), `"repeatedWorkPriorOrdinals":[1,2]`) {
				t.Fatalf("C3+ sections missing repeatedWorkPriorOrdinals=[1,2]: %s", dynamicSections.String())
			}
			var schema map[string]any
			if err := json.Unmarshal([]byte(next.Schema), &schema); err != nil {
				t.Fatal(err)
			}
			var choice struct {
				Enum []string `json:"enum"`
			}
			if err := json.Unmarshal(mustSemanticSchemaProperty(t, next.Schema, "implementationPurpose"), &choice); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(choice.Enum, []string{string(runtimecontract.RuntimeImplementationWorkPurposeTerminal), string(runtimecontract.RuntimeImplementationWorkPurposeStalled), string(runtimecontract.RuntimeImplementationWorkPurposeInconclusive)}) {
				t.Fatal("exhausted rounds retained effect enum")
			}
			document.ManifestHash, document.ImplementationPurpose = changed.SemanticManifest.Hash, runtimecontract.RuntimeImplementationWorkPurposeTerminal
			document.ImplementationIntent.SelectedRequirementRefs = nil
			document.ImplementationIntent.PreviousRoundReview = &runtimecontract.RuntimeImplementationRoundReview{DispatchID: work.PreviousRound.DispatchID, ReceiptSetHash: work.PrecedingReceiptSetHash, Outcome: "addressed", Reason: "fixture verifies preceding work"}
			for n := range document.ImplementationIntent.RequirementReviews {
				document.ImplementationIntent.RequirementReviews[n].WorkRequired = false
			}
			raw, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(changed.SemanticManifest, document)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(changed.SemanticManifest, raw); err != nil {
				t.Fatal(err)
			}
			document.ImplementationPurpose = runtimecontract.RuntimeImplementationWorkPurposeEffect
			if _, err := runtimecontract.EncodeRuntimeSemanticPlanPayloadWithManifest(changed.SemanticManifest, document); err == nil {
				t.Fatal("exhausted rounds granted new effect intent")
			}
		}
	}
}

func TestRuntimeSemanticContractRequiresCompleteCompactOutput(t *testing.T) {
	contract := runtimeSemanticPlanContractCatalog()
	for _, required := range []string{"exactly one complete compact JSON object", "finish", "unknown fields", "unrequested proposals", "preface", "suffix", "markdown fences", "repeated Goal", "RequiredOwnerFacts", "postcondition, not a current owner fact", "same ownerCatalog fact", "prospective/create-only authority cannot be used for an existing owner target", "prerequisiteClaims", "ownerModuleId", "factKind", "operationKind", "never call a requirement undeclared", "never copy JSON Schema keywords", "additionalProperties", "properties", "required", "$schema", "batchCoverageWorkItemIds", "diagnosticMessage", "No definition clarification required."} {
		if !strings.Contains(contract, required) {
			t.Fatalf("runtime semantic contract lost %q: %s", required, contract)
		}
	}
	candidateContract := runtimeCandidateContractCatalog()
	for _, required := range []string{"never copy JSON Schema keywords", "additionalProperties", "properties", "required", "$schema"} {
		if !strings.Contains(candidateContract, required) {
			t.Fatalf("runtime candidate contract lost %q: %s", required, candidateContract)
		}
	}
}

func TestRuntimeSemanticBaseInstructionEnumeratesBranchNullFields(t *testing.T) {
	batchReq := runtimeSemanticProviderTestRequest(t)
	batchInstruction := runtimeSemanticBaseOutputInstruction(batchReq.SemanticContext, batchReq.SemanticManifest)
	for _, required := range []string{"On a normal proof_batch response", "coverageOrder", "implementationPurpose", "implementationIntent", "resultKind", "diagnosticMessage"} {
		if !strings.Contains(batchInstruction, required) {
			t.Fatalf("proof_batch instruction lost %q: %s", required, batchInstruction)
		}
	}

	orderReq := runtimeSemanticProviderTestRequest(t)
	orderReq.SemanticContext.PlanStep = runtimecontract.RuntimeSemanticPlanStepCoverageOrder
	orderReq.SemanticContext.BatchID = ""
	orderReq.SemanticContext.BatchCoverageWorkItemIDs = nil
	orderInstruction := runtimeSemanticBaseOutputInstruction(orderReq.SemanticContext, orderReq.SemanticManifest)
	for _, required := range []string{"On a normal coverage_order response", "batchId", "batchSequence", "batchCoverageWorkItemIds", "resultKind", "diagnosticMessage"} {
		if !strings.Contains(orderInstruction, required) {
			t.Fatalf("regular coverage_order instruction lost %q: %s", required, orderInstruction)
		}
	}

	purposeReq := runtimeSemanticWorkProviderRequestForTest(t, true)
	purposeInstruction := runtimeSemanticBaseOutputInstruction(purposeReq.SemanticContext, purposeReq.SemanticManifest)
	for _, required := range []string{"On a normal coverage_order response", "batchId", "batchSequence", "batchCoverageWorkItemIds", "resultKind", "diagnosticMessage"} {
		if !strings.Contains(purposeInstruction, required) {
			t.Fatalf("purpose-choice coverage_order instruction lost %q: %s", required, purposeInstruction)
		}
	}
}

func TestRuntimeSemanticWorkRenderingRejectsLegacyAndSeparatesSelectorDomains(t *testing.T) {
	request := runtimeSemanticWorkProviderRequestForTest(t, false)
	// Unlike the old fixture, Profile observation and capability proposal selector
	// domains deliberately have no common identity.
	catalog := &request.SemanticManifest.OwnerCatalogs[0]
	catalog.SelectorRefs = []string{"native-existing-target"}
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)
	expected := runtimecontract.RuntimeExpectedDocumentContract{SemanticContextEncoding: runtimecontract.RuntimeSemanticContextEncoding, SchemaVersion: runtimecontract.RuntimeExpectedDocumentSchemaCurrent, DocumentKind: runtimecontract.RuntimeProviderDocumentSemanticPlan, PlanStep: request.SemanticContext.PlanStep, ManifestHash: request.SemanticManifest.Hash, DefinitionSeedHash: request.SemanticManifest.DefinitionSeedHash, LogicalRequestID: "work-render-version", StablePrefixHash: request.StablePrefixHash, MaxOutputTokens: 4096, MaxRecoveryAttempts: 1, BatchID: request.SemanticContext.BatchID, BatchSequence: request.SemanticContext.BatchSequence, BatchCoverageWorkItemIDs: request.SemanticContext.BatchCoverageWorkItemIDs}
	expected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expected)
	request.ExpectedDocument = &expected
	expected.SemanticContextEncoding = "semantic-render/v1"
	expected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expected)
	if _, err := runtimeSemanticPlanProviderRequest(request); err == nil {
		t.Fatal("obsolete encoding accepted")
	}
	expected.SemanticContextEncoding = runtimecontract.RuntimeSemanticContextEncoding
	expected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expected)
	before, _ := json.Marshal(request)
	provider, err := runtimeSemanticPlanProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	instruction := runtimeSemanticBaseOutputInstruction(request.SemanticContext, request.SemanticManifest)
	if strings.Contains(instruction, "requiredEffectScopes") || !strings.Contains(instruction, "derived internally") || !strings.Contains(instruction, "Profile targetSelectorRef") {
		t.Fatal("work instruction and wire contract diverged")
	}
	if strings.Contains(provider.Schema, `"enum":["work-scope"]`) {
		t.Fatal("Profile selector was imposed on capability proposal")
	}
	after, _ := json.Marshal(request)
	if string(before) != string(after) {
		t.Fatal("rendering mutated workspace input")
	}
}

func mustSemanticSchemaProperty(t *testing.T, schema, name string) json.RawMessage {
	t.Helper()
	var v struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(schema), &v); err != nil {
		t.Fatal(err)
	}
	return v.Properties[name]
}

func TestRuntimeSemanticWorkContextIntegrityAcceptsDecodedEmptyDependencyTargets(t *testing.T) {
	purposeReq := runtimeSemanticWorkProviderRequestForTest(t, true)
	manifest := purposeReq.SemanticManifest
	work := manifest.ProofObligations[0].ImplementationWork
	refs := runtimecontract.RuntimeImplementationRequirementRefs(manifest, *work, manifest.ProofObligations[0].DeclarationRef)
	reviews := make([]map[string]any, 0, len(refs))
	for _, ref := range refs {
		reviews = append(reviews, map[string]any{"requirementRef": ref, "workRequired": true})
	}
	raw, err := json.Marshal(map[string]any{
		"batchCoverageWorkItemIds": nil,
		"batchId":                  nil,
		"batchSequence":            nil,
		"coverageOrder":            []common.CoverageWorkItemID{manifest.CoverageItems[0].ID},
		"definitionSeedHash":       manifest.DefinitionSeedHash,
		"diagnosticMessage":        nil,
		"documentKind":             runtimecontract.RuntimeProviderDocumentSemanticPlan,
		"gapKind":                  nil,
		"implementationIntent": map[string]any{
			"dependencyTargetRefs":    []string{},
			"previousRoundReview":     nil,
			"reason":                  "current content needs a bounded effect",
			"remainingWork":           "Implement the complete original requirement",
			"requirementReviews":      reviews,
			"selectedRequirementRefs": refs,
			"uncertainty":             nil,
		},
		"implementationPurpose": string(runtimecontract.RuntimeImplementationWorkPurposeEffect),
		"manifestHash":          manifest.Hash,
		"offendingItemRefs":     nil,
		"planStep":              string(runtimecontract.RuntimeSemanticPlanStepCoverageOrder),
		"prerequisiteClaims":    nil,
		"proposals":             []any{},
		"resultKind":            nil,
		"schemaVersion":         runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(manifest, raw)
	if err != nil {
		t.Fatalf("decode strict-schema effect purpose: %v", err)
	}
	if decoded.ImplementationIntent.DependencyTargetRefs != nil {
		t.Fatalf("expected nil DependencyTargetRefs after strict decode, got %#v", decoded.ImplementationIntent.DependencyTargetRefs)
	}

	proofReq := runtimeSemanticWorkProviderRequestForTest(t, false)
	proofReq.SemanticContext.WorkContext.Intent = decoded.ImplementationIntent.Clone()
	roundTripBytes, err := json.Marshal(proofReq.SemanticContext.WorkContext.Intent)
	if err != nil {
		t.Fatal(err)
	}
	var roundTripIntent runtimecontract.RuntimeImplementationIntent
	if err := json.Unmarshal(roundTripBytes, &roundTripIntent); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&roundTripIntent, proofReq.SemanticContext.WorkContext.Intent) {
		t.Fatalf("WorkContext.Intent omitempty round-trip mismatch:\ngot:  %#v\nwant: %#v", &roundTripIntent, proofReq.SemanticContext.WorkContext.Intent)
	}
	provider, err := runtimeSemanticPlanProviderRequest(proofReq)
	if err != nil {
		t.Fatalf("proof_batch after decoded empty dependencyTargetRefs failed integrity: %v", err)
	}
	if err := validateRuntimeSemanticContextIntegrity(proofReq.SemanticContext, proofReq.SemanticManifest, 0, nil, nil, provider.ContextBudget, provider.PromptContext); err != nil {
		t.Fatalf("rendered semantic context integrity failed: %v", err)
	}
}

func TestRuntimeSemanticWorkInputRevisionInstructionKeepsStablePrefixFixed(t *testing.T) {
	baseReq := runtimeSemanticWorkProviderRequestForTest(t, true)
	baseProvider, err := runtimeSemanticPlanProviderRequest(baseReq)
	if err != nil {
		t.Fatal(err)
	}

	revFixture := inputRevisionProviderFixture(t)
	revReq := runtimeSemanticWorkProviderRequestForTest(t, true, revFixture)
	// Keep identical definition/contract for comparing C0..C2 stability against a revision request without InputRevision.
	revReqNoRevision := runtimeSemanticWorkProviderRequestForTest(t, true)
	revReqNoRevision.SemanticContext.Definition = revReq.SemanticContext.Definition
	revReqNoRevision.SemanticContext.Activation.ExecutionContract = revReq.SemanticContext.Activation.ExecutionContract
	revReqNoRevision.StablePrefixHash = revReq.StablePrefixHash
	revNoRevProvider, err := runtimeSemanticPlanProviderRequest(revReqNoRevision)
	if err != nil {
		t.Fatal(err)
	}
	revProvider, err := runtimeSemanticPlanProviderRequest(revReq)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if revProvider.PromptContext.Sections[i].Content != revNoRevProvider.PromptContext.Sections[i].Content {
			t.Fatalf("inputRevision changed stable C%d", i)
		}
	}
	if revProvider.ContextBudget.CachePlan.StablePrefixHash != revNoRevProvider.ContextBudget.CachePlan.StablePrefixHash ||
		revProvider.ContextBudget.CachePlan.RenderedStablePrefixHash != revNoRevProvider.ContextBudget.CachePlan.RenderedStablePrefixHash {
		t.Fatal("inputRevision drifted C0..C2 stable prefix hash")
	}

	baseAuth := mustParseSemanticC3(t, baseProvider.PromptContext)
	revAuth := mustParseSemanticC3(t, revProvider.PromptContext)
	for _, required := range []string{
		"ExecutionPlan.ExecutionEnvironment",
		"distinguish immutable original C1 Goal/DoD criteria",
		"valid criterion-preserving implementation_effect",
		"surfaces full diagnostic output",
		"inputRevision.Capacity",
		"MaxPostimageBytes",
		"RemainingBytes",
		"consolidat",
		"resolve all reported findings for that target together in one coherent",
		"implementationPurpose.information",
	} {
		target := revAuth.OutputInstruction
		if required == "implementationPurpose.information" {
			target = baseAuth.OutputInstruction
		}
		if !strings.Contains(target, required) {
			t.Fatalf("missing C3 guidance %q in %q", required, target)
		}
	}
	for _, forbidden := range []string{"_test.go", "go test"} {
		if strings.Contains(revAuth.OutputInstruction, forbidden) {
			t.Fatalf("core coverage_order instruction leaked domain token %q", forbidden)
		}
	}

	proofRevReq := runtimeSemanticWorkProviderRequestForTest(t, false, revFixture)
	proofNoRevReq := runtimeSemanticWorkProviderRequestForTest(t, false)
	proofNoRevReq.SemanticContext.Definition = proofRevReq.SemanticContext.Definition
	proofNoRevReq.SemanticContext.Activation.ExecutionContract = proofRevReq.SemanticContext.Activation.ExecutionContract
	proofNoRevReq.StablePrefixHash = proofRevReq.StablePrefixHash
	proofNoRevProvider, err := runtimeSemanticPlanProviderRequest(proofNoRevReq)
	if err != nil {
		t.Fatal(err)
	}
	proofRevProvider, err := runtimeSemanticPlanProviderRequest(proofRevReq)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if proofRevProvider.PromptContext.Sections[i].Content != proofNoRevProvider.PromptContext.Sections[i].Content {
			t.Fatalf("proof_batch inputRevision changed stable C%d", i)
		}
	}
	if proofRevProvider.ContextBudget.CachePlan.StablePrefixHash != proofNoRevProvider.ContextBudget.CachePlan.StablePrefixHash ||
		proofRevProvider.ContextBudget.CachePlan.RenderedStablePrefixHash != proofNoRevProvider.ContextBudget.CachePlan.RenderedStablePrefixHash {
		t.Fatal("proof_batch inputRevision drifted C0..C2 stable prefix hash")
	}
	proofRevAuth := mustParseSemanticC3(t, proofRevProvider.PromptContext)
	for _, required := range []string{"ExecutionPlan.ExecutionEnvironment", "inputRevision.Capacity", "MaxPostimageBytes", "RemainingBytes", "consolidat", "resolve all reported findings for that target together in one coherent"} {
		if !strings.Contains(proofRevAuth.OutputInstruction, required) {
			t.Fatalf("missing C3 %q guidance in proof_batch outputInstruction: %q", required, proofRevAuth.OutputInstruction)
		}
	}
	for _, forbidden := range []string{"_test.go", "go test"} {
		if strings.Contains(proofRevAuth.OutputInstruction, forbidden) {
			t.Fatalf("core proof_batch instruction leaked domain token %q", forbidden)
		}
	}
}

func TestRuntimeSemanticWorkInformationProjectsInC3AndKeepsStablePrefixFixed(t *testing.T) {
	for _, purpose := range []bool{true, false} {
		t.Run(map[bool]string{true: "purpose", false: "proof"}[purpose], func(t *testing.T) {
			withoutInfo := runtimeSemanticWorkProviderRequestForTest(t, purpose)
			beforeProvider, err := runtimeSemanticPlanProviderRequest(withoutInfo)
			if err != nil {
				t.Fatal(err)
			}

			withInfo := runtimeSemanticWorkProviderRequestForTest(t, purpose)
			cwi := withInfo.SemanticManifest.ProofObligations[0].CoverageWorkItemID
			withInfo.SemanticManifest.ImplementationWorkInformation = []runtimecontract.RuntimeImplementationWorkInformation{{
				CoverageWorkItemID: cwi,
				PurposeRef:         "implementation-work-info/" + string(cwi) + "/abc",
				TicketID:           "ticket-info-1",
				ResolutionID:       "res-info-1",
				Summary:            "Run loopback test directly without user namespaces.",
			}}
			withInfo.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(withInfo.SemanticManifest)
			refreshSemanticProgressForTest(t, &withInfo)

			afterProvider, err := runtimeSemanticPlanProviderRequest(withInfo)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 3; i++ {
				if afterProvider.PromptContext.Sections[i].Content != beforeProvider.PromptContext.Sections[i].Content {
					t.Fatalf("ImplementationWorkInformation drifted C%d", i)
				}
			}
			if afterProvider.ContextBudget.CachePlan.StablePrefixHash != beforeProvider.ContextBudget.CachePlan.StablePrefixHash ||
				afterProvider.ContextBudget.CachePlan.RenderedStablePrefixHash != beforeProvider.ContextBudget.CachePlan.RenderedStablePrefixHash {
				t.Fatal("ImplementationWorkInformation drifted stable prefix hash")
			}

			projection := mustParseSemanticC3(t, afterProvider.PromptContext)
			var gotInfo []runtimecontract.RuntimeImplementationWorkInformation
			if purpose {
				gotInfo = projection.Manifest.ImplementationPurpose.Information
			} else {
				gotInfo = projection.Manifest.ProofObligations[0].ImplementationWork.Information
			}
			if len(gotInfo) != 1 || gotInfo[0].Summary != "Run loopback test directly without user namespaces." {
				t.Fatalf("C3 projection lost ImplementationWorkInformation: %+v", gotInfo)
			}

			// Tampered C3 projection fails integrity check.
			if purpose {
				projection.Manifest.ImplementationPurpose.Information[0].Summary = "tampered"
			} else {
				projection.Manifest.ProofObligations[0].ImplementationWork.Information[0].Summary = "tampered"
			}
			setSemanticC3(t, afterProvider.PromptContext, projection)
			if err := validateRuntimeSemanticContextIntegrity(withInfo.SemanticContext, withInfo.SemanticManifest, 0, nil, nil, afterProvider.ContextBudget, afterProvider.PromptContext); err == nil {
				t.Fatal("tampered C3 ImplementationWorkInformation passed integrity")
			}
		})
	}
}

func TestRuntimeSemanticProofBatchNarrowsC3OwnerCatalogsWhilePreservingCorpusAndIntegrity(t *testing.T) {
	request := runtimeInputReviewProviderFixture(t)
	fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "file-write", OwnerModuleID: runtimecontract.RuntimeModuleFile,
		OperationKinds: []string{runtimecontract.StepKindFileWrite}, ObservedRevision: "file-rev",
		TargetRefs: []string{"main.go"},
	}
	fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	gitCatalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID: "git-write", OwnerModuleID: runtimecontract.RuntimeModuleGit,
		OperationKinds: []string{runtimecontract.StepKindGitWrite}, ObservedRevision: "git-rev",
		TargetRefs: []string{"main.go"},
	}
	gitCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(gitCatalog)
	request.SemanticManifest.OwnerCatalogs = append(request.SemanticManifest.OwnerCatalogs, fileCatalog, gitCatalog)
	request.SemanticManifest.AllowedOwnerModuleIDs = append(request.SemanticManifest.AllowedOwnerModuleIDs, runtimecontract.RuntimeModuleFile, runtimecontract.RuntimeModuleGit)
	request.SemanticManifest.AllowedOperationKinds = append(request.SemanticManifest.AllowedOperationKinds, runtimecontract.StepKindFileWrite, runtimecontract.StepKindGitWrite)
	request.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(request.SemanticManifest)
	refreshSemanticProgressForTest(t, &request)

	provider, err := runtimeProviderRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	projection := mustParseSemanticC3(t, provider.PromptContext)
	if !reflect.DeepEqual(projection.Manifest.AllowedOwnerModuleIDs, []string{runtimecontract.RuntimeModuleShell}) ||
		!reflect.DeepEqual(projection.Manifest.AllowedOperationKinds, []string{runtimecontract.RuntimeBlockKindManagedValidationSession}) ||
		len(projection.Manifest.OwnerCatalogs) != 1 || projection.Manifest.OwnerCatalogs[0].OwnerModuleID != runtimecontract.RuntimeModuleShell {
		t.Fatalf("proof_batch C3 manifest did not narrow owner catalogs: %+v", projection.Manifest)
	}
	if len(projection.Manifest.ProofObligations) != 1 || projection.Manifest.ProofObligations[0].ValidationProofRequirement == nil || len(projection.Manifest.ProofObligations[0].ValidationProofRequirement.InputReviews) != 1 {
		t.Fatalf("proof_batch C3 manifest dropped validation input reviews: %+v", projection.Manifest.ProofObligations)
	}
	if err := validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, provider.ContextBudget, provider.PromptContext); err != nil {
		t.Fatalf("narrowed proof_batch C3 failed integrity: %v", err)
	}
	// Tampering narrowed C3 ownerCatalogs must fail integrity.
	projection.Manifest.OwnerCatalogs = append(projection.Manifest.OwnerCatalogs, runtimeSemanticOwnerCatalogProjection{OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKinds: []string{runtimecontract.StepKindFileWrite}})
	tampered := *provider.PromptContext
	tampered.Sections = append([]llmmodels.PromptSection(nil), provider.PromptContext.Sections...)
	setSemanticC3(t, &tampered, projection)
	if err := validateRuntimeSemanticContextIntegrity(request.SemanticContext, request.SemanticManifest, 0, nil, nil, provider.ContextBudget, &tampered); err == nil {
		t.Fatal("tampered C3 ownerCatalogs bypassed integrity")
	}

	// ImplementationWork proof_batch also narrows scope to work policy owners/kinds.
	workReq := runtimeSemanticWorkProviderRequestForTest(t, false)
	workScope := runtimecontract.RuntimeSemanticBatchApplicableProposalScope(workReq.SemanticManifest, workReq.SemanticContext.BatchCoverageWorkItemIDs)
	if !reflect.DeepEqual(workScope.AllowedOwnerModuleIDs, []string{runtimecontract.RuntimeModuleFile}) ||
		!reflect.DeepEqual(workScope.AllowedOperationKinds, []string{runtimecontract.StepKindFileWrite}) {
		t.Fatalf("implementation work batch scope did not narrow to work policy: %+v", workScope)
	}
}

func TestRuntimeSemanticImplementationPurposeC3RequiredRequirementRefsAndC4IntentCorrection(t *testing.T) {
	req := runtimeSemanticWorkProviderRequestForTest(t, true)
	check := runtimecontract.RuntimeSourceObligationCheck{
		InventoryHash: "inv-c3", ObligationID: "obl-015", RequirementID: "req-015", VerificationID: "ver-015",
		Criterion: "bounded memory RSS <= 30MB", Declaration: "DoD-015",
	}
	check.CheckRef = runtimecontract.StableRuntimeSourceObligationCheckRef(req.SemanticManifest.DefinitionRevision, req.SemanticManifest.CoverageItems[0].ID, check)
	req.SemanticManifest.CoverageItems[0].SourceObligationChecks = []runtimecontract.RuntimeSourceObligationCheck{check}
	item := req.SemanticManifest.CoverageItems[0]
	compiledReqs, err := runtimecontract.CompileRuntimeValidationProofRequirements(
		req.SemanticManifest.DefinitionRevision,
		[]runtimecontract.RuntimeCoverageItem{item},
		[]runtimecontract.RuntimeDefinitionFocus{{
			ID:                     "focus-work",
			SliceID:                item.SliceID,
			AssessmentScope:        item.SourceScope,
			AssessmentID:           item.SourceID,
			AssessmentText:         item.TargetText,
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{item.ID},
			EvidenceDeclarationRef: req.SemanticManifest.ProofObligations[0].DeclarationRef,
			RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds:      []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		}},
	)
	if err != nil || len(compiledReqs) != 1 {
		t.Fatalf("compile validation requirement: %v (%+v)", err, compiledReqs)
	}
	req.SemanticManifest.ProofObligations[0].ValidationProofRequirement = &compiledReqs[0]
	req.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(req.SemanticManifest)
	if err := req.SemanticManifest.Validate(); err != nil {
		t.Fatal(err)
	}
	refreshSemanticProgressForTest(t, &req)

	attempt0, err := runtimeSemanticPlanProviderRequest(req)
	if err != nil {
		t.Fatalf("attempt 0 render failed: %v", err)
	}
	if err := validateRuntimeSemanticContextIntegrity(req.SemanticContext, req.SemanticManifest, 0, nil, nil, attempt0.ContextBudget, attempt0.PromptContext); err != nil {
		t.Fatalf("attempt 0 integrity failed: %v", err)
	}
	c3 := mustParseSemanticC3(t, attempt0.PromptContext)
	if c3.Manifest.ImplementationPurpose == nil || !reflect.DeepEqual(c3.Manifest.ImplementationPurpose.RequiredRequirementRefs, []string{check.CheckRef}) {
		t.Fatalf("C3.implementationPurpose.RequiredRequirementRefs = %+v, want [%s]", c3.Manifest.ImplementationPurpose, check.CheckRef)
	}
	if len(c3.Manifest.ProofObligations) != 0 {
		t.Fatalf("coverage_order C3 unexpectedly carried proofObligations: %+v", c3.Manifest.ProofObligations)
	}

	// Simulate Attempt 1 correction with typed implementation_intent violation.
	obs := runtimecontract.RuntimeSemanticCorrectionObservation{
		SchemaVersion: runtimecontract.RuntimeSemanticCorrectionObservationSchemaCurrent,
		OwnerModuleID: runtimecontract.RuntimeModuleOrchestrator,
		Class:         "semantic_plan_rejection",
		Code:          "semantic_plan_invalid",
		Signature:     "semantic-plan/invalid-document",
		SemanticViolations: []runtimecontract.RuntimeSemanticContractViolation{{
			Kind:               runtimecontract.RuntimeSemanticContractViolationImplementationIntent,
			CoverageWorkItemID: req.SemanticManifest.CoverageItems[0].ID,
			Path:               "$.implementationIntent.requirementReviews",
			Rule:               runtimecontract.RuntimeSemanticConstraintRequired,
			Actual:             req.SemanticManifest.ProofObligations[0].DeclarationRef,
			Required:           []string{check.CheckRef},
		}},
	}
	expected := runtimecontract.RuntimeExpectedDocumentContract{
		SchemaVersion: runtimecontract.RuntimeExpectedDocumentSchemaCurrent, SemanticContextEncoding: runtimecontract.RuntimeSemanticContextEncoding,
		DocumentKind: runtimecontract.RuntimeProviderDocumentSemanticPlan, PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		ManifestHash: req.SemanticManifest.Hash, DefinitionSeedHash: req.SemanticManifest.DefinitionSeedHash,
		LogicalRequestID: "req-attempt-1", StablePrefixHash: attempt0.ContextBudget.CachePlan.StablePrefixHash,
		CorrectionAttempt: 1, MaxOutputTokens: 4096, MaxRecoveryAttempts: 1,
	}
	expected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expected)
	directive, err := runtimecontract.DeriveRuntimeSemanticCorrectionDirective(req.SemanticManifest, expected, attempt0.ContextBudget.CachePlan.StablePrefixHash, obs)
	if err != nil {
		t.Fatalf("DeriveRuntimeSemanticCorrectionDirective failed: %v", err)
	}
	retryReq := req
	retryReq.CandidateAttempt = 1
	retryReq.SemanticCorrectionObservation = &obs
	retryReq.SemanticCorrectionDirective = &directive
	attempt1, err := runtimeSemanticPlanProviderRequest(retryReq)
	if err != nil {
		t.Fatalf("attempt 1 render failed: %v", err)
	}
	if err := validateRuntimeSemanticContextIntegrity(retryReq.SemanticContext, retryReq.SemanticManifest, 1, &obs, &directive, attempt1.ContextBudget, attempt1.PromptContext); err != nil {
		t.Fatalf("attempt 1 integrity failed: %v", err)
	}
	for i := 0; i < 3; i++ {
		if attempt1.PromptContext.Sections[i].Content != attempt0.PromptContext.Sections[i].Content {
			t.Fatalf("stable C%d drifted across implementation_intent correction", i)
		}
	}
	if attempt1.ContextBudget.CachePlan.StablePrefixHash != attempt0.ContextBudget.CachePlan.StablePrefixHash ||
		attempt1.ContextBudget.CachePlan.RenderedStablePrefixHash != attempt0.ContextBudget.CachePlan.RenderedStablePrefixHash {
		t.Fatal("stablePrefixHash drifted across implementation_intent correction")
	}
	c4Content := ""
	for _, s := range attempt1.PromptContext.Sections {
		if s.ID == "C4.semantic-tail" {
			c4Content = s.Content
			break
		}
	}
	if c4Content == "" {
		t.Fatalf("missing C4.semantic-tail section in %+v", attempt1.PromptContext.Sections)
	}
	var tail map[string]any
	if err := json.Unmarshal([]byte(c4Content), &tail); err != nil {
		t.Fatal(err)
	}
	cd, ok := tail["correctionDirective"].(map[string]any)
	if !ok {
		t.Fatalf("C4 missing correctionDirective: %+v", tail)
	}
	violations, _ := cd["violations"].([]any)
	if len(violations) != 1 {
		t.Fatalf("C4 correctionDirective violations = %+v", cd)
	}
	firstV := violations[0].(map[string]any)
	if firstV["kind"] != string(runtimecontract.RuntimeSemanticContractViolationImplementationIntent) ||
		firstV["path"] != "$.implementationIntent.requirementReviews" {
		t.Fatalf("unexpected C4 correction violation: %+v", firstV)
	}
}

func TestRuntimeSemanticPurposeChoiceC3CheckpointProjectionPreservesStablePrefix(t *testing.T) {
	req0 := runtimeSemanticWorkProviderRequestForTest(t, true)
	work0 := req0.SemanticManifest.ProofObligations[0].ImplementationWork
	item := req0.SemanticContext.DefinitionSeed.CoverageItems[0]
	policy := work0.Scope.Request.Policy.Clone()
	policy.MaxUnverifiedEffectRounds = 2
	policy = policy.Normalized()
	focus := runtimecontract.RuntimeDefinitionFocus{
		ID: "focus-work", SliceID: item.SliceID, AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, EvidenceDeclarationRef: "definition/dodItem/" + item.SourceID,
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ImplementationWorkPolicy: &policy,
	}
	execContract := req0.SemanticContext.Activation.ExecutionContract.Clone()
	execContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{
		ID: "work",
		EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{{
			ID: "*", Scope: "dodItem", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ImplementationWorkPolicy: &policy,
		}},
	}}
	scopeReq, err := runtimecontract.CompileRuntimeImplementationWorkScopeRequest(
		req0.SemanticContext.WorkspaceID, req0.SemanticContext.RunID, work0.Scope.Request.AuthoritySnapshotID,
		req0.SemanticContext.DefinitionSeed, []runtimecontract.RuntimeDefinitionFocus{focus}, execContract.ProfileContracts,
		item.ID, work0.Scope.Request.ManifestBinding,
	)
	if err != nil {
		t.Fatal(err)
	}
	obs := work0.Scope.Clone()
	obs.Request = scopeReq
	obs.Selection.PrerequisiteID = scopeReq.RequestID
	obs.Selection.SnapshotID = runtimecontract.StableRuntimeTargetSelectionSnapshotID(obs.Selection)
	obs.Observation.PrerequisiteID = scopeReq.RequestID
	obs.Observation.ContentHash = obs.Selection.SnapshotID
	obs.Observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs.Observation)
	preview := runtimecontract.RuntimeImplementationWorkScopePreview{Request: scopeReq, Observation: &obs}

	cwi := preview.Request.CoverageWorkItemID
	renderWithChoices := func(choices []runtimecontract.RuntimeImplementationWorkPurposeChoice) (string, string) {
		m, mErr := runtimecontract.CompileRuntimeSemanticImplementationPurposeManifest(
			req0.SemanticContext.WorkspaceID, req0.SemanticContext.RunID,
			req0.SemanticContext.Definition, req0.SemanticContext.DefinitionSeed,
			[]runtimecontract.RuntimeDefinitionFocus{focus}, execContract,
			req0.SemanticManifest.OwnerCatalogs, preview, nil, choices, nil,
		)
		if mErr != nil {
			t.Fatal(mErr)
		}
		req := req0
		req.SemanticContext = req0.SemanticContext.Clone()
		req.SemanticContext.Activation.ExecutionContract = execContract
		req.SemanticManifest = m
		req.SemanticContext.CoverageProgress, err = runtimecontract.BuildRuntimeSemanticCoverageProgress(
			req.SemanticContext, m,
			runtimecontract.RuntimeFacts{
				WorkspaceID: req.SemanticContext.WorkspaceID, RunID: req.SemanticContext.RunID,
				DefinitionRevision: req.SemanticContext.Definition.Revision, DefinitionSeed: req.SemanticContext.DefinitionSeed,
				EvidenceRevision: "evidence-1", Coverage: runtimecontract.InitialRuntimeCoverageFacts(req.SemanticContext.DefinitionSeed.CoverageItems),
			}, 1,
		)
		if err != nil {
			t.Fatal(err)
		}
		req.SemanticContext.ExecutionHistory, err = runtimecontract.BuildRuntimeSemanticExecutionHistory(req.SemanticContext, m, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		budget, bErr := runtimecontract.BuildRuntimeExecutionBudgetView(req.SemanticContext.WorkspaceID, req.SemanticContext.RunID, 1, runtimecontract.RuntimeExecutionBudgetLedger{Policy: runtimecontract.DefaultRuntimeExecutionBudgetPolicy()}, "", "")
		if bErr != nil {
			t.Fatal(bErr)
		}
		req.SemanticContext.ExecutionBudget, err = runtimecontract.BuildRuntimeSemanticExecutionBudget(req.SemanticContext, m, budget, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.StablePrefixHash = runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(req.SemanticContext.Definition, req.SemanticContext.Activation.ExecutionContract)
		p, pErr := runtimeSemanticPlanProviderRequest(req)
		if pErr != nil {
			t.Fatal(pErr)
		}
		var c3 string
		for _, s := range p.PromptContext.Sections {
			if s.ID == "C3.semantic-authority" {
				c3 = s.Content
				break
			}
		}
		return p.ContextBudget.CachePlan.StablePrefixHash, c3
	}

	prefix0, c3Before := renderWithChoices(nil)
	prefix1, c3AtCheckpoint := renderWithChoices([]runtimecontract.RuntimeImplementationWorkPurposeChoice{
		{CoverageWorkItemID: cwi, ScopeRequestID: "r1", Purpose: runtimecontract.RuntimeImplementationWorkPurposeEffect},
		{CoverageWorkItemID: cwi, ScopeRequestID: "r2", Purpose: runtimecontract.RuntimeImplementationWorkPurposeEffect},
	})
	if prefix0 != prefix1 {
		t.Fatalf("stablePrefixHash drifted across UnverifiedEffectRounds change: %s vs %s", prefix0, prefix1)
	}
	if !strings.Contains(c3AtCheckpoint, `"unverifiedEffectRounds":2`) || !strings.Contains(c3AtCheckpoint, `"unverifiedEffectCheckpointRequired":true`) {
		t.Fatalf("C3 missing checkpoint projection: %s", c3AtCheckpoint)
	}
	if strings.Contains(c3Before, `"unverifiedEffectCheckpointRequired":true`) {
		t.Fatalf("C3 unexpected checkpoint flag at round 0: %s", c3Before)
	}
}

func TestRuntimeSemanticPlanMultiAttemptFrozenPrefixReuseAndAlignedPrompt(t *testing.T) {
	catalog := runtimeSemanticPlanContractCatalog()
	for _, want := range []string{
		"omit batchId, batchSequence, and batchCoverageWorkItemIds",
		"omit coverageOrder, implementationPurpose, and implementationIntent",
		"checks[] itself has no inputTargetRefs field",
		"checks[].obligations[].inputTargetRefs",
	} {
		if !strings.Contains(catalog, want) {
			t.Fatalf("semantic contract catalog missing %q", want)
		}
	}

	req := runtimeSemanticProviderTestRequest(t)
	req.SemanticContext.PlanStep = runtimecontract.RuntimeSemanticPlanStepProofBatch
	baseInstruction := runtimeSemanticBaseOutputInstruction(req.SemanticContext, req.SemanticManifest)
	if !strings.Contains(baseInstruction, "omit coverageOrder, implementationPurpose, implementationIntent") {
		t.Fatalf("proof_batch base instruction did not instruct omitting cross-branch fields: %s", baseInstruction)
	}
	if !strings.Contains(baseInstruction, "diagnosticSources is valid only inside proposals[i].validationInputReview.diagnosticSources") {
		t.Fatalf("proof_batch base instruction did not restrict root-level diagnosticSources: %s", baseInstruction)
	}

	// Verify omitting all optional/nullOnly fields passes strict wire decoder cleanly.
	exactManifest := req.SemanticManifest.Clone()
	exactManifest.AllowedTargetPolicies = []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget}
	exactManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(exactManifest)
	omittedPayload, err := json.Marshal(map[string]any{
		"documentKind":             runtimecontract.RuntimeProviderDocumentSemanticPlan,
		"schemaVersion":            runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		"manifestHash":             exactManifest.Hash,
		"definitionSeedHash":       exactManifest.DefinitionSeedHash,
		"planStep":                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
		"batchId":                  req.SemanticContext.BatchID,
		"batchSequence":            req.SemanticContext.BatchSequence,
		"batchCoverageWorkItemIds": req.SemanticContext.BatchCoverageWorkItemIDs,
		"proposals": []any{map[string]any{
			"coverageWorkItemId": string(req.SemanticContext.BatchCoverageWorkItemIDs[0]),
			"ownerModuleId":      exactManifest.OwnerCatalogs[0].OwnerModuleID,
			"operationKind":      exactManifest.OwnerCatalogs[0].OperationKinds[0],
			"target": map[string]any{
				"policy":          string(runtimecontract.RuntimeOperationTargetPolicyExactTarget),
				"exactTargetRefs": []string{exactManifest.OwnerCatalogs[0].TargetRefs[0]},
			},
			"requiredEvidenceKinds": []string{runtimecontract.EvidenceKindStateChange},
			"declarationRef":        exactManifest.ProofObligations[0].DeclarationRef,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtimecontract.DecodeRuntimeSemanticPlanPayloadWithManifest(exactManifest, omittedPayload); err != nil {
		t.Fatalf("proof_batch payload omitting nullOnly keys failed decode: %v", err)
	}

	// Freeze Attempt 0, then verify Attempt 1, 2, 3 all reuse C0-C3 messages,
	// StablePrefixHash, RenderedStablePrefixHash, and FrozenCacheKey byte-for-byte.
	orderReq := runtimeSemanticProviderTestRequest(t)
	orderReq.SemanticContext.PlanStep = runtimecontract.RuntimeSemanticPlanStepCoverageOrder
	orderReq.SemanticContext.BatchID = ""
	orderReq.SemanticContext.BatchCoverageWorkItemIDs = nil
	refreshSemanticProgressForTest(t, &orderReq)

	orderExpected := runtimecontract.RuntimeExpectedDocumentContract{
		SchemaVersion: runtimecontract.RuntimeExpectedDocumentSchemaCurrent, SemanticContextEncoding: runtimecontract.RuntimeSemanticContextEncoding,
		DocumentKind: runtimecontract.RuntimeProviderDocumentSemanticPlan, PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		ManifestHash: orderReq.SemanticManifest.Hash, DefinitionSeedHash: orderReq.SemanticManifest.DefinitionSeedHash,
		LogicalRequestID: "req-multi-0", StablePrefixHash: orderReq.StablePrefixHash,
		CorrectionAttempt: 0, MaxOutputTokens: 2048, MaxRecoveryAttempts: 1,
	}
	orderExpected.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(orderExpected)
	orderReq.RequestIdentity.LogicalRequestID = orderExpected.LogicalRequestID
	orderReq.ExpectedDocument = &orderExpected

	provider0, err := runtimeProviderRequest(orderReq)
	if err != nil {
		t.Fatalf("attempt 0 provider render: %v", err)
	}
	frozen0Raw, frozen0Ref, err := freezeRuntimeProviderInput(orderReq, provider0)
	if err != nil {
		t.Fatalf("attempt 0 freeze: %v", err)
	}
	frozen0, err := decodeRuntimeFrozenProviderInput(frozen0Raw)
	if err != nil {
		t.Fatal(err)
	}
	var msgs0 []responsesInputMessage
	if err := json.Unmarshal(frozen0.Messages, &msgs0); err != nil {
		t.Fatal(err)
	}

	paths := []string{"$.typo1", "$.typo2", "$.typo3"}
	for attempt := 1; attempt <= runtimecontract.RuntimeMaxSemanticCorrectionAttempts; attempt++ {
		path := paths[attempt-1]
		obs := runtimecontract.RuntimeSemanticCorrectionObservation{
			SchemaVersion: runtimecontract.RuntimeSemanticCorrectionObservationSchemaCurrent,
			OwnerModuleID: runtimecontract.RuntimeModuleOrchestrator,
			Class:         "semantic_plan_rejection", Code: "semantic_plan_invalid",
			Signature: "semantic-plan/invalid-document",
			SemanticViolations: []runtimecontract.RuntimeSemanticContractViolation{{
				Kind: runtimecontract.RuntimeSemanticContractViolationCoverageOrderDocument,
				Path: path, Actual: "unknown_field",
				RequiredCoverageWorkItemIDs: []common.CoverageWorkItemID{orderReq.SemanticManifest.CoverageItems[0].ID},
			}},
		}
		expN := orderExpected.Clone()
		expN.CorrectionAttempt = attempt
		expN.LogicalRequestID = fmt.Sprintf("req-multi-%d", attempt)
		expN.Hash = runtimecontract.StableRuntimeExpectedDocumentHash(expN)
		dirN, err := runtimecontract.DeriveRuntimeSemanticCorrectionDirective(orderReq.SemanticManifest, expN, orderReq.StablePrefixHash, obs)
		if err != nil {
			t.Fatalf("attempt %d DeriveRuntimeSemanticCorrectionDirective: %v", attempt, err)
		}
		reqN := orderReq
		reqN.CandidateAttempt = attempt
		reqN.RequestIdentity.LogicalRequestID = expN.LogicalRequestID
		reqN.ExpectedDocument = &expN
		reqN.SemanticCorrectionObservation = &obs
		reqN.SemanticCorrectionDirective = &dirN
		reqN.BaseFrozenInput = frozen0Raw
		reqN.BaseFrozenInputRef = frozen0Ref

		providerN, err := runtimeProviderRequest(reqN)
		if err != nil {
			t.Fatalf("attempt %d provider render: %v", attempt, err)
		}
		frozenNRaw, frozenNRef, err := freezeRuntimeProviderInput(reqN, providerN)
		if err != nil {
			t.Fatalf("attempt %d freeze: %v", attempt, err)
		}
		if err := frozenNRef.ValidateContent(frozenNRaw); err != nil {
			t.Fatalf("attempt %d ValidateContent: %v", attempt, err)
		}
		frozenN, err := decodeRuntimeFrozenProviderInput(frozenNRaw)
		if err != nil {
			t.Fatal(err)
		}
		if frozenN.CacheKey != frozen0.CacheKey ||
			frozenN.Request.ContextBudget.CachePlan.StablePrefixHash != frozen0.Request.ContextBudget.CachePlan.StablePrefixHash ||
			frozenN.Request.ContextBudget.CachePlan.RenderedStablePrefixHash != frozen0.Request.ContextBudget.CachePlan.RenderedStablePrefixHash {
			t.Fatalf("attempt %d drifted cache/prefix hashes vs attempt 0", attempt)
		}
		var msgsN []responsesInputMessage
		if err := json.Unmarshal(frozenN.Messages, &msgsN); err != nil || len(msgsN) != len(msgs0) {
			t.Fatalf("attempt %d messages length=%d want=%d err=%v", attempt, len(msgsN), len(msgs0), err)
		}
		for i, section := range frozenN.Request.PromptContext.Sections {
			if group := promptSectionGroup(section.ID); group == "C0" || group == "C1" || group == "C2" || group == "C3" {
				if !reflect.DeepEqual(msgsN[i], msgs0[i]) {
					t.Fatalf("attempt %d drifted %s message bytes", attempt, section.ID)
				}
			}
			if section.ID == "C4.semantic-tail" && !strings.Contains(section.Content, path) {
				t.Fatalf("attempt %d C4 tail missing latest violation %q: %s", attempt, path, section.Content)
			}
		}
	}
}
