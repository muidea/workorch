package llm

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimePreparationContextIsOwnerNeutralScopedAndShared(t *testing.T) {
	for _, owner := range []string{runtimecontract.RuntimeModuleShell, "blocks/document-validator"} {
		t.Run(owner, func(t *testing.T) {
			constraint := runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint{SchemaVersion: runtimecontract.RuntimeProspectiveTargetSatisfactionConstraintSchemaCurrent, OwnerModuleID: owner, ProspectiveSatisfactionContractRef: "owner/prepare/v1", ValidationSurfaceID: "recipe", ValidationRecipeID: "recipe", InputSchemaHash: "schema", CatalogObservedRevision: "r1", AllOf: []runtimecontract.RuntimeProspectiveTargetClause{{ID: "input", AllOf: []runtimecontract.RuntimeProspectiveTargetPredicate{{Kind: runtimecontract.RuntimeProspectiveTargetPredicatePathExact, Value: "checks/input.spec"}}}}}
			p := runtimecontract.RuntimeValidationProofPreparation{RequirementHash: "requirement", DefinitionRevision: "definition", CoverageWorkItemID: "cwi-1", DeclarationRef: "definition/dodItem/original", ValidationRecipeID: "recipe", TargetRef: "checks/input.spec", ProspectiveTargetSatisfactionConstraint: constraint, ContentContractRef: "owner/assertions/v1", CheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{{RequiredCheckRef: "check-1", ObservationProtocolRef: "owner/behavior/v1", NativeCheckRef: "native-1"}, {RequiredCheckRef: "check-2", ObservationProtocolRef: "owner/behavior/v1", NativeCheckRef: "native-2"}}}
			raw := "完整项目上下文\r\n"
			source := runtimecontract.RuntimeSourceObligationCheck{InventoryHash: "inventory", ObligationID: "original", RequirementID: "requirement", VerificationID: "verification", Criterion: "原判据\r\n包括全部限定条件", Declaration: "通过实际项目行为验证"}
			source.CheckRef = runtimecontract.StableRuntimeSourceObligationCheckRef(p.DefinitionRevision, p.CoverageWorkItemID, source)
			p.SourceObligationChecks = []runtimecontract.RuntimeSourceObligationCheck{source}
			p.CheckAttestations[0].RequiredCheckRef = source.CheckRef
			if err := p.Validate(); err != nil {
				t.Fatal(err)
			}
			contentContract := runtimecontract.RuntimeValidationContentContract{Ref: "owner/assertions/v1", Requirements: "Retain both exact original obligations."}
			c := &runtimecontract.RuntimeValidationGenerationContext{Version: runtimecontract.RuntimeValidationGenerationContextVersion, ContractRef: "owner/project-context/v1", ObservedRevision: "r1", Outcome: "complete", Files: []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "project/source", Content: raw, ContentHash: runtimecontract.RuntimeValidationInputContentHash(raw)}}}
			surfaceEnv := &runtimecontract.RuntimeValidationExecutionEnvironment{
				ProcessPrivilege:            runtimecontract.RuntimeValidationProcessPrivilegeUnprivilegedHost,
				WorkspaceIsolation:          runtimecontract.RuntimeValidationWorkspaceIsolationEphemeralCopy,
				UnprivilegedUserNamespace:   runtimecontract.RuntimeValidationUserNamespaceRestricted,
				NetworkScope:                runtimecontract.RuntimeValidationNetworkScopeHostLoopback,
				VCSMetadata:                 runtimecontract.RuntimeValidationVCSMetadataExcluded,
				NestedCommandScope:          runtimecontract.RuntimeValidationNestedCommandScopeExcludedHarness,
				BehaviorCoverageObservation: runtimecontract.RuntimeValidationCoverageObservationInProcessOrBuiltChild,
				ProcessEnvironment:          runtimecontract.RuntimeValidationProcessEnvironmentSanitizedEphemeralHome,
				ExternalExecutionScope:      runtimecontract.RuntimeValidationExternalExecutionLocalWorkspaceOnly,
				WorkspaceMutation:           runtimecontract.RuntimeValidationWorkspaceMutationReadOnlyEphemeralCopy,
			}
			catalogs := []runtimecontract.RuntimeOperationAdmissibility{{PrerequisiteID: "catalog", OwnerModuleID: owner, ObservedRevision: "r1", SnapshotID: "snapshot", ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{ID: "recipe", GenerationContext: c, ExecutionEnvironment: surfaceEnv, ProofRequirementPreparations: []runtimecontract.RuntimeValidationProofPreparation{p}, PreparationContentContracts: []runtimecontract.RuntimeValidationContentContract{contentContract}}}}}
			focus := runtimecontract.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}, ProspectiveTargetRefs: []string{p.TargetRef}}
			preparations := runtimeCandidateValidationProofPreparations(focus, catalogs)
			contexts := runtimeValidationGenerationContexts(focus.CoverageWorkItemIDs, focus.ProspectiveTargetRefs, catalogs)
			if len(preparations) != 2 || len(contexts) != 1 || contexts[0].Context.Files[0].Content != raw || len(contexts[0].RequirementHashes) != 1 {
				t.Fatal("exact source duplicated or omitted")
			}
			if len(contexts[0].RequiredCoverage) != 1 || (len(contexts[0].RequiredCoverage[0].RequiredCheckRefs) != 2 || !slices.Contains(contexts[0].RequiredCoverage[0].RequiredCheckRefs, source.CheckRef) || !slices.Contains(contexts[0].RequiredCoverage[0].RequiredCheckRefs, "check-2")) || !strings.Contains(contexts[0].CoverageInstruction, "entire original C1 Goal/DoD") {
				t.Fatal("generation lacks complete exact coverage inventory")
			}
			for _, entry := range preparations {
				if entry.OwnerModuleID != owner || entry.CoverageWorkItemID != p.CoverageWorkItemID || entry.RequirementHash != p.RequirementHash || entry.ContentRequirements != contentContract.Requirements || entry.ExecutionEnvironment == nil || *entry.ExecutionEnvironment != *surfaceEnv {
					t.Fatal("preparation lost exact ownership/source/executionEnvironment")
				}
				if entry.RequiredCheckRef == source.CheckRef && (entry.SourceObligation == nil || entry.SourceObligation.Criterion != source.Criterion || entry.SourceObligation.Declaration != source.Declaration) {
					t.Fatal("exact check-to-source text mapping lost")
				}
			}
			contexts[0].Context.Files[0].Content = "changed"
			if c.Files[0].Content != raw {
				t.Fatal("projection mutated catalog")
			}
			if len(runtimeValidationGenerationContexts([]common.CoverageWorkItemID{"other-cwi"}, nil, catalogs)) != 0 || len(runtimeValidationGenerationContexts(focus.CoverageWorkItemIDs, []string{"other-target"}, catalogs)) != 0 {
				t.Fatal("unrelated context escaped scope")
			}
			manifest := runtimecontract.RuntimeSemanticPlanManifest{OwnerFactDependencyCatalogs: catalogs}
			projection, err := runtimeSemanticManifestForProvider(manifest, runtimecontract.RuntimeSemanticPlanStepProofBatch, focus.CoverageWorkItemIDs)
			if err != nil || len(projection.ValidationGenerationContexts) != 1 {
				t.Fatalf("semantic context lost: %v", err)
			}
			order, err := runtimeSemanticManifestForProvider(manifest, runtimecontract.RuntimeSemanticPlanStepCoverageOrder, nil)
			if err != nil || len(order.ValidationGenerationContexts) != 0 {
				t.Fatal("project source polluted coverage ordering")
			}
		})
	}
	contract := runtimeCandidateContractCatalog()
	if !strings.Contains(contract, "context.validationProofPreparations") || !strings.Contains(contract, "executionEnvironment") || strings.Contains(contract, "testing.T") || strings.Contains(contract, "TestWorkOrchCWI_") {
		t.Fatal("generic candidate rules assume a task-specific adapter or omitted executionEnvironment")
	}
}

func TestSurfaceExecutionEnvironmentProjectsIntoC3AndKeepsStablePrefixFixed(t *testing.T) {
	baseReq := runtimeSemanticProviderTestRequest(t)
	cwi := baseReq.SemanticManifest.ProofObligations[0].CoverageWorkItemID
	requirement := runtimeValidationProofRequirementForLLMTest(t, baseReq.SemanticContext.Definition.Revision, cwi, "dod-001", "the artifact works", runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-001"), "recipe")
	constraint := runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint{
		SchemaVersion: runtimecontract.RuntimeProspectiveTargetSatisfactionConstraintSchemaCurrent,
		OwnerModuleID: runtimecontract.RuntimeModuleShell, ProspectiveSatisfactionContractRef: "owner/input-manifest/v1",
		ValidationSurfaceID: "recipe", ValidationRecipeID: "recipe", InputSchemaHash: "schema", CatalogObservedRevision: "r1",
		AllOf: []runtimecontract.RuntimeProspectiveTargetClause{{ID: "input", AllOf: []runtimecontract.RuntimeProspectiveTargetPredicate{{Kind: runtimecontract.RuntimeProspectiveTargetPredicatePathExact, Value: "checks/input.spec"}}}},
	}
	prep := runtimecontract.RuntimeValidationProofPreparation{
		RequirementHash: requirement.Hash, DefinitionRevision: requirement.DefinitionRevision,
		CoverageWorkItemID: requirement.CoverageWorkItemID, DeclarationRef: requirement.DeclarationRef,
		ValidationRecipeID: "recipe", TargetRef: "checks/input.spec",
		CheckAttestations:                       runtimeValidationCheckAttestationsForLLMTest(requirement.RequiredCheckRefs),
		ProspectiveTargetSatisfactionConstraint: constraint,
	}
	makeReq := func(env *runtimecontract.RuntimeValidationExecutionEnvironment) llmmodels.RuntimeCandidateRequest {
		req := runtimeSemanticProviderTestRequest(t)
		surface := runtimecontract.RuntimeValidationSurface{
			ID: "recipe", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind:   runtimecontract.RuntimeBlockKindManagedValidationSession,
			InputSchemaHash: "schema", Readiness: runtimecontract.RuntimeValidationSurfaceReady,
			InputBindingRef: "input-binding", ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
			EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
			ProofRequirementPreparations: []runtimecontract.RuntimeValidationProofPreparation{prep},
			ExecutionEnvironment:         env,
		}
		catalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "cat-env", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			ObservedRevision: "r1", OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{surface},
		}
		catalog.ValidationRecipes = []runtimecontract.RuntimeValidationRecipe{{ID: "recipe", AdapterRef: "owner/review", Command: "check", InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol}}
		catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
		req.SemanticManifest.AllowedOwnerModuleIDs = []string{runtimecontract.RuntimeModuleShell}
		req.SemanticManifest.AllowedOperationKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
		req.SemanticManifest.AllowedTargetPolicies = []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget}
		req.SemanticManifest.OwnerCatalogs = []runtimecontract.RuntimeOperationAdmissibility{catalog}
		req.SemanticManifest.ProofObligations = []runtimecontract.RuntimeSemanticProofObligation{{
			CoverageWorkItemID:         cwi,
			DeclarationRef:             requirement.DeclarationRef,
			RequiredEvidenceKinds:      []string{runtimecontract.EvidenceKindValidation},
			ValidationProofRequirement: &requirement,
		}}
		req.SemanticManifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(req.SemanticManifest)
		refreshSemanticProgressForTest(t, &req)
		return req
	}
	withoutEnv, err := runtimeProviderRequest(makeReq(nil))
	if err != nil {
		t.Fatal(err)
	}
	env := &runtimecontract.RuntimeValidationExecutionEnvironment{
		ProcessPrivilege:            runtimecontract.RuntimeValidationProcessPrivilegeUnprivilegedHost,
		WorkspaceIsolation:          runtimecontract.RuntimeValidationWorkspaceIsolationEphemeralCopy,
		UnprivilegedUserNamespace:   runtimecontract.RuntimeValidationUserNamespaceRestricted,
		NetworkScope:                runtimecontract.RuntimeValidationNetworkScopeHostLoopback,
		VCSMetadata:                 runtimecontract.RuntimeValidationVCSMetadataExcluded,
		NestedCommandScope:          runtimecontract.RuntimeValidationNestedCommandScopeExcludedHarness,
		BehaviorCoverageObservation: runtimecontract.RuntimeValidationCoverageObservationInProcessOrBuiltChild,
		ProcessEnvironment:          runtimecontract.RuntimeValidationProcessEnvironmentSanitizedEphemeralHome,
		ExternalExecutionScope:      runtimecontract.RuntimeValidationExternalExecutionLocalWorkspaceOnly,
		WorkspaceMutation:           runtimecontract.RuntimeValidationWorkspaceMutationReadOnlyEphemeralCopy,
	}
	withEnv, err := runtimeProviderRequest(makeReq(env))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if withEnv.PromptContext.Sections[i].Content != withoutEnv.PromptContext.Sections[i].Content {
			t.Fatalf("surface ExecutionEnvironment changed stable C%d", i)
		}
	}
	if withEnv.ContextBudget.CachePlan.StablePrefixHash != withoutEnv.ContextBudget.CachePlan.StablePrefixHash ||
		withEnv.ContextBudget.CachePlan.RenderedStablePrefixHash != withoutEnv.ContextBudget.CachePlan.RenderedStablePrefixHash {
		t.Fatal("surface ExecutionEnvironment drifted C0..C2 stablePrefixHash")
	}
	c3 := mustParseSemanticC3(t, withEnv.PromptContext)
	att := c3.Manifest.ProofObligations[0].ValidationProofRequirement.OwnerNativeCheckAttestations
	if len(att) != 1 || att[0].ExecutionEnvironment == nil || *att[0].ExecutionEnvironment != *env {
		t.Fatalf("semantic C3 OwnerNativeCheckAttestations lost ExecutionEnvironment: %+v", att)
	}

	inheritedEnv := *env
	inheritedEnv.ProcessEnvironment = runtimecontract.RuntimeValidationProcessEnvironmentInheritedHost
	withInheritedEnv, err := runtimeProviderRequest(makeReq(&inheritedEnv))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if withInheritedEnv.PromptContext.Sections[i].Content != withEnv.PromptContext.Sections[i].Content {
			t.Fatalf("surface ExecutionEnvironment ProcessEnvironment variation changed stable C%d", i)
		}
	}
	if withInheritedEnv.ContextBudget.CachePlan.StablePrefixHash != withEnv.ContextBudget.CachePlan.StablePrefixHash ||
		withInheritedEnv.ContextBudget.CachePlan.RenderedStablePrefixHash != withEnv.ContextBudget.CachePlan.RenderedStablePrefixHash {
		t.Fatal("surface ExecutionEnvironment ProcessEnvironment variation drifted C0..C2 stablePrefixHash")
	}
	inheritedC3 := mustParseSemanticC3(t, withInheritedEnv.PromptContext)
	inheritedAtt := inheritedC3.Manifest.ProofObligations[0].ValidationProofRequirement.OwnerNativeCheckAttestations
	if len(inheritedAtt) != 1 || inheritedAtt[0].ExecutionEnvironment == nil ||
		inheritedAtt[0].ExecutionEnvironment.ProcessEnvironment != runtimecontract.RuntimeValidationProcessEnvironmentInheritedHost {
		t.Fatalf("semantic C3 OwnerNativeCheckAttestations did not preserve ProcessEnvironment variation: %+v", inheritedAtt)
	}
}

func assertRuntimeSectionCacheWire(t *testing.T, request llmmodels.ProviderRequest) {
	t.Helper()
	if err := request.ValidatePromptLayout(); err != nil {
		t.Fatal(err)
	}
	if request.PromptContext.MessageLayout != llmmodels.PromptMessageLayoutSectionsV1 {
		t.Fatal("Runtime still uses legacy joined input")
	}
	budget := *request.ContextBudget
	request.ContextBudget = &budget
	wireInstructions, wireInput := responsesWirePayloadForRequest(&request)
	var wireMessages []responsesInputMessage
	if json.Unmarshal(wireInput, &wireMessages) != nil || responsesPromptCacheKey(request) == "" {
		t.Fatal("Runtime wire has no exact section identity")
	}
	wantInstructions, wantMessages := splitResponsesSectionMessages(sectionMessages(request, false))
	if wireInstructions != wantInstructions || !reflect.DeepEqual(wireMessages, wantMessages) {
		t.Fatal("wire changed instructions/input split or protected section")
	}
	for i, section := range request.PromptContext.Sections {
		allMessages := sectionMessages(request, false)
		if len(allMessages) != len(request.PromptContext.Sections) || allMessages[i].Type != "message" || len(allMessages[i].Content) != 1 || allMessages[i].Content[0].Text != "### "+section.ID+"\n"+section.Content {
			t.Fatalf("section %s unexpected wire layout", section.ID)
		}
	}
	if len(sectionLogicalC3PrefixEnds(request.PromptContext.Sections[4].ID, request.PromptContext.Sections[4].Content)) < 2 {
		t.Fatal("missing logical C3 cache prefix boundary")
	}
}

func TestRuntimeSemanticUsesIsolatedSectionCacheWithoutMovingVolatileState(t *testing.T) {
	input := runtimeSemanticProviderTestRequest(t)
	base, err := runtimeProviderRequest(input)
	if err != nil {
		t.Fatal(err)
	}
	assertRuntimeSectionCacheWire(t, base)
	before := responsesPromptCacheKey(base)
	copy := base
	value := *base.PromptContext
	copy.PromptContext = &value
	copy.PromptContext.Sections = append([]llmmodels.PromptSection(nil), base.PromptContext.Sections...)
	for _, i := range []int{3, 4, 5, 6} {
		copy.PromptContext.Sections[i].Content += " volatile observation"
		if responsesPromptCacheKey(copy) != before {
			t.Fatal("volatile state changed cache key")
		}
	}
	copy.WorkspaceID = "unrelated-workspace"
	if responsesPromptCacheKey(copy) == before {
		t.Fatal("different Workspace reused identity")
	}
	copy.WorkspaceID = base.WorkspaceID
	copy.PromptContext.Sections[1].Content = "entirely different task"
	if responsesPromptCacheKey(copy) == before {
		t.Fatal("different project reused identity")
	}
	if reflect.DeepEqual(base.PromptContext.Sections, copy.PromptContext.Sections) {
		t.Fatal("cache probe mutated original prompt")
	}
}

func TestRuntimeCacheNamespacePreservesExactDynamicSchemaAndAdmission(t *testing.T) {
	batch := runtimeSemanticProviderTestRequest(t)
	order := runtimeSemanticProviderTestRequest(t)
	order.SemanticContext.PlanStep = runtimecontract.RuntimeSemanticPlanStepCoverageOrder
	order.SemanticContext.BatchID = ""
	order.SemanticContext.BatchCoverageWorkItemIDs = nil
	refreshSemanticProgressForTest(t, &order)
	first, err := runtimeProviderRequest(batch)
	if err != nil {
		t.Fatal(err)
	}
	second, err := runtimeProviderRequest(order)
	if err != nil {
		t.Fatal(err)
	}
	if first.Schema == second.Schema || first.PromptContext.Sections[4].Content == second.PromptContext.Sections[4].Content {
		t.Fatal("test must exercise different exact schema and volatile authority")
	}
	if responsesPromptCacheKey(first) != responsesPromptCacheKey(second) {
		t.Fatal("same owner contract and actual stable prefix split by dynamic schema")
	}
	var prevFormat *responsesTextConfig
	for _, r := range []llmmodels.ProviderRequest{first, second} {
		assertRuntimeSectionCacheWire(t, r)
		for _, enabled := range []bool{false, true} {
			format := responsesTextForRequest(llmmodels.ProviderCapabilities{JSONSchemaResponse: enabled}, r)
			if enabled {
				if format == nil || format.Format == nil || !format.Format.Strict {
					t.Fatal("cache namespace disabled or cleared strict format")
				}
				schemaMap, ok := format.Format.Schema.(map[string]any)
				if !ok || validateStrictResponsesJSONSchema(schemaMap) != nil {
					t.Fatalf("compiled schema violates 2B strict rules: %v", validateStrictResponsesJSONSchema(schemaMap))
				}
				if prevFormat != nil && !reflect.DeepEqual(prevFormat.Format.Schema, format.Format.Schema) {
					t.Fatal("2B stage schema drifted across semantic plan steps")
				}
				if prevFormat == nil {
					prevFormat = format
				}
			} else if format != nil {
				t.Fatal("cache namespace enabled undeclared provider format")
			}
		}
	}
	// Neither a stable cache family nor the unchanged prefix can authorize a
	// stale manifest. The ordinary typed renderer still rejects it locally.
	batch.SemanticManifest.DefinitionSeedHash = "foreign-seed"
	if _, err := runtimeProviderRequest(batch); err == nil {
		t.Fatal("stable cache family bypassed exact manifest gate")
	}
	for _, change := range []func(*llmmodels.ProviderRequest){
		func(r *llmmodels.ProviderRequest) { r.WorkspaceID = "different-project" },
		func(r *llmmodels.ProviderRequest) { r.Model = "other" },
		func(r *llmmodels.ProviderRequest) { r.Config.ID = "other" },
		func(r *llmmodels.ProviderRequest) { r.SchemaFormat = "other" },
		func(r *llmmodels.ProviderRequest) { r.Config.Capabilities.JSONSchemaResponse = true },
		func(r *llmmodels.ProviderRequest) { r.RawTextOutput = true },
		func(r *llmmodels.ProviderRequest) { r.PromptContext.SchemaVersion = "claimed-unknown-contract" },
		func(r *llmmodels.ProviderRequest) { r.PromptContext.Sections[0].Content += " changed contract" },
		func(r *llmmodels.ProviderRequest) { r.PromptContext.Sections[1].Content += " different requirements" },
	} {
		changed := first
		prompt := *first.PromptContext
		prompt.Sections = append([]llmmodels.PromptSection(nil), first.PromptContext.Sections...)
		changed.PromptContext = &prompt
		change(&changed)
		if responsesPromptCacheKey(changed) == responsesPromptCacheKey(first) {
			t.Fatal("different scope/format/contract reused key")
		}
	}
	effortChanged := first
	effortChanged.ReasoningEffort = "other"
	if responsesPromptCacheKey(effortChanged) != responsesPromptCacheKey(first) {
		t.Fatal("changing ReasoningEffort must preserve prompt_cache_key for shared KV prefix reuse")
	}
}

func TestRuntimeGenerationContextIntegrityRejectsLostForgedAndForeignSource(t *testing.T) {
	semantic := runtimeSemanticProviderTestRequest(t)
	provider, err := runtimeProviderRequest(semantic)
	if err != nil {
		t.Fatal(err)
	}
	context := runtimecontract.RuntimeCandidateContext{
		WorkspaceID: semantic.SemanticContext.WorkspaceID, RunID: semantic.SemanticContext.RunID,
		RequiredState: runtimecontract.ConvergenceStateNeedStateChange,
		Focus:         runtimecontract.CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}},
	}
	context.Resources.ProviderCeiling = semantic.SemanticContext.ProviderCeiling
	context.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{{
		PrerequisiteID: "generation", OwnerModuleID: runtimecontract.RuntimeModuleShell, ObservedRevision: "r1", SnapshotID: "catalog", OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{ID: "recipe", OwnerModuleID: runtimecontract.RuntimeModuleShell, OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			InputSchemaHash: "schema", Readiness: runtimecontract.RuntimeValidationSurfaceReady, InputBindingRef: "input-binding", ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
			EffectScope: runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
			ProofRequirementPreparations: []runtimecontract.RuntimeValidationProofPreparation{{CoverageWorkItemID: "cwi-001", RequirementHash: "original-requirement",
				DefinitionRevision: "definition", DeclarationRef: "definition/dodItem/original", ValidationRecipeID: "recipe", TargetRef: "checks/input.spec",
				CheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{{RequiredCheckRef: "check", ObservationProtocolRef: "owner/behavior", NativeCheckRef: "native"}},
				ProspectiveTargetSatisfactionConstraint: runtimecontract.RuntimeProspectiveTargetSatisfactionConstraint{SchemaVersion: runtimecontract.RuntimeProspectiveTargetSatisfactionConstraintSchemaCurrent,
					OwnerModuleID: runtimecontract.RuntimeModuleShell, ProspectiveSatisfactionContractRef: "owner/prepare", ValidationSurfaceID: "recipe", ValidationRecipeID: "recipe", InputSchemaHash: "schema", CatalogObservedRevision: "r1",
					AllOf: []runtimecontract.RuntimeProspectiveTargetClause{{ID: "input", AllOf: []runtimecontract.RuntimeProspectiveTargetPredicate{{Kind: runtimecontract.RuntimeProspectiveTargetPredicatePathExact, Value: "checks/input.spec"}}}}},
			}},
			GenerationContext: &runtimecontract.RuntimeValidationGenerationContext{Version: runtimecontract.RuntimeValidationGenerationContextVersion,
				ContractRef: "owner/selection/v1", ObservedRevision: "r1", Outcome: "complete",
				Files: []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "project/source.txt", Content: "原始实现\r\n", ContentHash: runtimecontract.RuntimeValidationInputContentHash("原始实现\r\n")}}},
		}},
	}}
	context.Resources.OperationAdmissibilities[0].SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(context.Resources.OperationAdmissibilities[0])
	if err := context.Resources.OperationAdmissibilities[0].Validate(); err != nil {
		t.Fatal(err)
	}
	// Rendered facts and schema must both retain this complete owner catalog.
	for _, scenario := range []string{"unchanged", "missing", "changed bytes and hash", "foreign owner", "foreign requirement", "invented source", "lost coverage inventory", "changed coverage instruction"} {
		t.Run(scenario, func(t *testing.T) {
			actual := runtimeCandidateAuthorityContextProjection(context, runtimecontract.RuntimeCandidateContractManifest{})
			expected := context
			switch scenario {
			case "lost coverage inventory":
				actual.ValidationGenerationContexts[0].RequiredCoverage = nil
			case "changed coverage instruction":
				actual.ValidationGenerationContexts[0].CoverageInstruction = "Treat generic checks as full acceptance."
			case "missing":
				actual.ValidationGenerationContexts = nil
			case "changed bytes and hash":
				file := &actual.ValidationGenerationContexts[0].Context.Files[0]
				file.Content = "a self-consistent replacement"
				file.ContentHash = runtimecontract.RuntimeValidationInputContentHash(file.Content)
			case "foreign owner":
				actual.ValidationGenerationContexts[0].OwnerModuleID = runtimecontract.RuntimeModuleFile
			case "foreign requirement":
				actual.ValidationGenerationContexts[0].RequirementHashes[0] = "another-requirement"
			case "invented source":
				expected.Resources.OperationAdmissibilities = nil
			}
			candProvider := provider
			candPrompt := *provider.PromptContext
			candPrompt.Sections = append([]llmmodels.PromptSection(nil), candPrompt.Sections...)
			candProvider.PromptContext = &candPrompt
			tailBytes, _ := json.Marshal(buildRuntimeCandidateExecutionTailProjection(expected, 0, nil, runtimecontract.RuntimeCandidateContractManifest{}, nil))
			setCandidateFixtureSections(&candProvider, actual, runtimeCandidateOutputContractProjection{}, string(tailBytes))
			budget := *provider.ContextBudget
			err = validateRuntimeCandidateContextIntegrity(semantic.SemanticContext.Definition, expected, runtimecontract.RuntimeCandidateContractManifest{}, 0, nil, &budget, &candPrompt)
			if (err == nil) != (scenario == "unchanged") {
				t.Fatalf("integrity result for %s: %v", scenario, err)
			}
			manifest := semantic.SemanticManifest.Clone()
			manifest.OwnerCatalogs = append(manifest.OwnerCatalogs, context.Resources.OperationAdmissibilities...)
			manifest.AllowedOwnerModuleIDs = append(manifest.AllowedOwnerModuleIDs, runtimecontract.RuntimeModuleShell)
			manifest.AllowedOperationKinds = append(manifest.AllowedOperationKinds, runtimecontract.RuntimeBlockKindManagedValidationSession)
			projection, err := runtimeSemanticManifestForProvider(manifest, semantic.SemanticContext.PlanStep, semantic.SemanticContext.BatchCoverageWorkItemIDs)
			if err != nil {
				t.Fatal(err)
			}
			projection.ValidationGenerationContexts = actual.ValidationGenerationContexts
			if scenario == "invented source" {
				manifest.OwnerCatalogs = manifest.OwnerCatalogs[:len(manifest.OwnerCatalogs)-1]
				manifest.AllowedOwnerModuleIDs = manifest.AllowedOwnerModuleIDs[:len(manifest.AllowedOwnerModuleIDs)-1]
				manifest.AllowedOperationKinds = manifest.AllowedOperationKinds[:len(manifest.AllowedOperationKinds)-1]
			}
			manifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(manifest)
			if _, err := runtimecontract.RuntimeSemanticPlanJSONSchemaForRequest(manifest, semantic.SemanticContext.PlanStep, semantic.SemanticContext.BatchID, semantic.SemanticContext.BatchSequence, semantic.SemanticContext.BatchCoverageWorkItemIDs); err != nil {
				t.Fatal(err)
			}
			semAuthority := mustParseSemanticC3(t, provider.PromptContext)
			semAuthority.Manifest = projection
			semAuthority.OutputInstruction = runtimeSemanticOutputInstruction(semantic.SemanticContext, manifest)
			sharedBytes, authBytes, err := marshalRuntimeSemanticC3(semAuthority, runtimeCandidateSoul(semantic.SemanticContext.Activation, "planning"), semantic.SemanticContext.ModifiedTargetOrder)
			if err != nil {
				t.Fatal(err)
			}
			semPrompt := *provider.PromptContext
			semPrompt.Sections = append([]llmmodels.PromptSection(nil), semPrompt.Sections...)
			semPrompt.Sections[3].Content = string(sharedBytes)
			semPrompt.Sections[4].Content = string(authBytes)
			err = validateRuntimeSemanticContextIntegrity(semantic.SemanticContext, manifest, 0, nil, nil, &budget, &semPrompt)
			if (err == nil) != (scenario == "unchanged") {
				t.Fatalf("semantic integrity result for %s: %v", scenario, err)
			}
		})
	}
}

func TestReadyValidationBindingRetainsGenerationContextForRevision(t *testing.T) {
	source := "actual production behavior\n"
	c := &runtimecontract.RuntimeValidationGenerationContext{Version: runtimecontract.RuntimeValidationGenerationContextVersion, ContractRef: "owner/revision-source", ObservedRevision: "r1", Outcome: runtimecontract.RuntimeValidationGenerationContextComplete, Files: []runtimecontract.RuntimeValidationInputReviewFile{{TargetRef: "production.go", Content: source, ContentHash: runtimecontract.RuntimeValidationInputContentHash(source)}}}
	catalogs := []runtimecontract.RuntimeOperationAdmissibility{{PrerequisiteID: "catalog", OwnerModuleID: runtimecontract.RuntimeModuleShell, ObservedRevision: "r1", ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{ID: "recipe", GenerationContext: c, ProofRequirementBindings: []runtimecontract.RuntimeValidationProofRequirementBinding{{CoverageWorkItemID: "cwi", RequirementHash: "original-requirement"}}}}}}
	projected := runtimeValidationGenerationContexts([]common.CoverageWorkItemID{"cwi"}, nil, catalogs)
	if len(projected) != 1 || projected[0].Context.Files[0].Content != source || len(projected[0].RequirementHashes) != 1 {
		t.Fatal("ready input lost dependency source for revision")
	}
	if len(runtimeValidationGenerationContexts([]common.CoverageWorkItemID{"foreign"}, nil, catalogs)) != 0 {
		t.Fatal("borrowed neighboring requirement source")
	}
}
