package workorchruntimecontract

import (
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func deterministicValidationFixture(t *testing.T) (RuntimeFacts, RuntimeDecision, RuntimeCandidateContractManifest, RuntimeOperationAdmissibility, RuntimeSemanticPlanningLedger) {
	t.Helper()
	definition := RuntimeDefinitionContext{
		StartupInputHash:   "startup-input-val",
		Revision:           "definition-val",
		GoalID:             "goal-val",
		GoalDefinition:     "deliver",
		DoDID:              "dod-val",
		DoDDefinition:      "tests pass",
		CapabilityContract: []string{RuntimeBlockKindManagedValidationSession},
	}
	activation := RuntimeActivationContext{
		ProviderSelection: ProviderInferenceSelection{Target: ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model-test"}},
		ExecutionContract: RuntimeExecutionContract{
			OperationContractRevision: RuntimeOperationContractRevision(),
			StateChangePolicy:         RuntimeStateChangeAllowedButNotRequired,
		},
	}
	items := []RuntimeCoverageItem{{
		ID: "cwi-val", SliceID: "slice-val", SourceScope: "dodItem", SourceID: "dod-val", TargetText: "tests pass", Order: 1,
	}}
	slices := []RuntimeAcceptanceSlice{{ID: "slice-val", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val"}}}
	seed, err := CompileRuntimeDefinitionSeed(definition, activation, items, slices)
	if err != nil {
		t.Fatal(err)
	}
	recipe := RuntimeValidationRecipe{
		ID: "recipe/go-test", AdapterRef: "shell/managed_validation", Command: "go", Args: []string{"test", "./..."}, TimeoutMillis: 60_000,
	}
	requirement := runtimeValidationProofRequirementForTest(
		t, definition.Revision, items[0], "definition/dodItem/dod-val", recipe.ID, []string{"check/validate"},
	)
	surface := bindRuntimeValidationSurfaceForTest(RuntimeValidationSurface{
		ID: recipe.ID, OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "input-schema-v1", InputBindingRef: "input-binding-v1",
		EffectScope: RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
	}, requirement)
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "catalog-shell", OwnerModuleID: RuntimeModuleShell,
		OperationKinds:       []string{RuntimeBlockKindManagedValidationSession},
		TargetRefs:           []string{"."},
		ObservedRevision:     "shell-v1",
		ValidationRecipes:    []RuntimeValidationRecipe{recipe},
		ValidationRecipeRefs: []string{recipe.ID},
		ValidationSurfaces:   []RuntimeValidationSurface{surface},
		OperationPolicies: []RuntimeOperationPolicyFact{{
			ID: "policy-shell-val", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
			EffectScope: RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
		}},
	}
	catalog.AcquisitionBinding = "shell-acq-1"
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)

	focuses := []RuntimeDefinitionFocus{{
		ID: "focus-val", SliceID: "slice-val", AssessmentScope: "dodItem", AssessmentID: "dod-val", AssessmentText: "tests pass",
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val"}, RequiredEvidenceKinds: []string{EvidenceKindValidation},
		AcceptedStepKinds: []string{RuntimeBlockKindManagedValidationSession}, EvidenceDeclarationRef: "definition/dodItem/dod-val",
		ValidationRecipeID: recipe.ID, RequiredCheckRefs: []string{"check/validate"},
	}}
	semanticManifest, err := CompileRuntimeSemanticPlanManifest("ws-val", "run-val", definition, seed, focuses, activation.ExecutionContract, []RuntimeOperationAdmissibility{catalog})
	if err != nil {
		t.Fatal(err)
	}
	order := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: semanticManifest.Hash, DefinitionSeedHash: semanticManifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-val"},
	}
	batch := semanticContractTestPendingBatch(t, semanticManifest, order, 0, "req-sem-val", []common.CoverageWorkItemID{"cwi-val"}, []common.CoverageWorkItemID{"cwi-val"})
	if batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, RuntimeSemanticPlanBatchRequesting); err != nil {
		t.Fatal(err)
	}
	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-val", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"."}},
		RequiredEvidenceKinds: []string{EvidenceKindValidation}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession},
		ValidationRecipeID: recipe.ID,
		DeclarationRef:     RuntimeSemanticCurrentDeclarationRef(semanticManifest.ProofObligations[0]),
	}
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: semanticManifest.Hash, DefinitionSeedHash: semanticManifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepProofBatch, BatchID: batch.BatchID, BatchSequence: batch.Sequence,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val"}, Proposals: []RuntimeSemanticProofProposal{proposal},
	}
	batch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(document)
	batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
	for _, next := range []RuntimeSemanticPlanBatchState{
		RuntimeSemanticPlanBatchDocumentComplete,
		RuntimeSemanticPlanBatchFeasibilityPending,
		RuntimeSemanticPlanBatchFeasibilityComplete,
		RuntimeSemanticPlanBatchAccepted,
	} {
		if batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, next); err != nil {
			t.Fatal(err)
		}
	}
	feasibility := semanticFeasibilityForTest(t, semanticManifest, proposal, []string{"."}, recipe.ID, requirement.RequiredCheckRefs)
	compiledFocuses, reconciliation, err := CompileRuntimeSemanticBindings(semanticManifest, batch.RequestLogicalID, document, []RuntimeSemanticProofFeasibility{feasibility})
	if err != nil || len(compiledFocuses) != 1 {
		t.Fatalf("compile semantic bindings: focuses=%d err=%v", len(compiledFocuses), err)
	}
	focus := compiledFocuses[0]
	binding := focus.CoverageEvidenceBindings[0]
	ref := RuntimeCWIBindingRefForCoverageBinding(binding, semanticManifest.Hash)
	semantic := RuntimeSemanticPlanningLedger{
		Phase: RuntimeSemanticPlanningSealed, DefinitionSeedHash: semanticManifest.DefinitionSeedHash, Manifest: &semanticManifest,
		LogicalRequestID: batch.RequestLogicalID, CoverageOrderDocument: &order, Document: &document,
		Feasibilities: []RuntimeSemanticProofFeasibility{feasibility}, Batches: []RuntimeSemanticPlanBatch{batch},
		SealedBindingSetHash: reconciliation.BindingSetHash,
		SealedLineageRefs: []string{
			semanticManifest.DefinitionSeedHash, semanticManifest.Hash,
			StableRuntimeSemanticPlanDocumentHash(order), StableRuntimeSemanticPlanDocumentHash(document),
			reconciliation.BindingSetHash,
		},
	}

	facts := RuntimeFacts{
		WorkspaceID: "ws-val", RunID: "run-val", DefinitionRevision: seed.DefinitionRevision,
		CWILedgerSchemaVersion: RuntimeCWILedgerSchemaCurrent, DefinitionSeed: seed.Clone(), EvidenceRevision: "evidence-1",
		Focus: focus, ReconciliationContract: reconciliation,
		Coverage: []RuntimeCoverageItemFact{{
			ID: binding.CoverageWorkItemID, SliceID: focus.SliceID, SourceScope: focus.AssessmentScope, SourceID: focus.AssessmentID,
			TargetText: focus.AssessmentText, State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateBound,
			CurrentBindingRef: &ref, BindingLineage: []RuntimeCWIBindingRef{ref}, FocusID: focus.ID,
		}},
		Slices:                seed.Slices,
		Activation:            activation,
		Capabilities:          RuntimeCapabilities{ValidationKinds: []string{RuntimeBlockKindManagedValidationSession}},
		ConvergencePolicy:     DefaultRuntimeConvergencePolicy(),
		RecoveryPolicy:        DefaultRuntimeRecoveryPolicy(),
		ExecutionBudgetPolicy: RuntimeExecutionBudgetPolicyForRuntimePolicies(DefaultRuntimeConvergencePolicy(), DefaultRuntimeRecoveryPolicy()),
	}
	prereq := RuntimePrerequisite{
		ID: catalog.PrerequisiteID, Kind: PrerequisiteKindOperationAdmissibility, Scope: RuntimePrerequisiteScopeGlobal,
		OwnerModuleID: catalog.OwnerModuleID, RequiredCapabilities: []string{RuntimeBlockKindManagedValidationSession}, Reason: "shell catalog",
	}
	facts.Prerequisites.Satisfied = []RuntimePrerequisite{prereq}
	facts.Resources.OperationAdmissibilities = []RuntimeOperationAdmissibility{catalog}

	decision, err := SealRuntimeDecision(facts, RuntimeDecision{
		State: ConvergenceStateNeedValidation, Focus: focus,
		RequiredOutput: RequiredOutputContract{
			AcceptedKinds: []string{RuntimeBlockKindManagedValidationSession}, AcceptedEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession},
			RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession}, RequiredEvidenceKinds: []string{EvidenceKindValidation},
			CoverageWorkItemIDs: focus.CoverageWorkItemIDs, TargetRefs: []string{"."},
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	ownerFacts := RuntimeCandidateManifestOwnerFactsFromContext(RuntimeCandidateContextForDecision(facts, decision, nil))
	ownerFacts.ValidationRecipes = []RuntimeValidationRecipe{recipe}
	manifest, err := BuildRuntimeCandidateContractManifest(decision, ownerFacts)
	if err != nil {
		t.Fatal(err)
	}
	return facts, decision, manifest, catalog, semantic
}

func deterministicValidationScopeFixture(t *testing.T, targetRefs []string, inputReviewFiles []RuntimeValidationInputReviewFile) (RuntimeFacts, RuntimeDecision, RuntimeCandidateContractManifest) {
	t.Helper()
	definition := RuntimeDefinitionContext{
		StartupInputHash:   "startup-input-val-scope",
		Revision:           "definition-val-scope",
		GoalID:             "goal-val",
		GoalDefinition:     "deliver",
		DoDID:              "dod-val",
		DoDDefinition:      "tests pass",
		CapabilityContract: []string{RuntimeBlockKindManagedValidationSession},
	}
	activation := RuntimeActivationContext{
		ProviderSelection: ProviderInferenceSelection{Target: ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model-test"}},
		ExecutionContract: RuntimeExecutionContract{
			OperationContractRevision: RuntimeOperationContractRevision(),
			StateChangePolicy:         RuntimeStateChangeAllowedButNotRequired,
		},
	}
	items := []RuntimeCoverageItem{{
		ID: "cwi-val", SliceID: "slice-val", SourceScope: "dodItem", SourceID: "dod-val", TargetText: "tests pass", Order: 1,
	}}
	slices := []RuntimeAcceptanceSlice{{ID: "slice-val", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val"}}}
	seed, err := CompileRuntimeDefinitionSeed(definition, activation, items, slices)
	if err != nil {
		t.Fatal(err)
	}
	recipe := RuntimeValidationRecipe{
		ID: "recipe/go-test", AdapterRef: "shell/managed_validation", Command: "go", Args: []string{"test", "./..."}, TimeoutMillis: 60_000,
	}
	if len(inputReviewFiles) > 0 {
		recipe.InputReviewProtocolRef = RuntimeValidationInputReviewProtocol
	}
	requirement := runtimeValidationProofRequirementForTest(
		t, definition.Revision, items[0], "definition/dodItem/dod-val", recipe.ID, []string{"check/validate"},
	)
	bindingReq, _ := RuntimeValidationProofRequirementBindingForRecipe(requirement, recipe.ID, runtimeValidationCheckAttestationsForTest(requirement.RequiredCheckRefs)...)
	if len(inputReviewFiles) > 0 {
		bindingReq.InputReview = &RuntimeValidationInputReviewSubject{
			ProtocolRef: RuntimeValidationInputReviewProtocol,
			Files:       inputReviewFiles,
		}
		bindingReq.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*bindingReq.InputReview, bindingReq)
	}
	surface := RuntimeValidationSurface{
		ID: recipe.ID, OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "input-schema-v1", InputBindingRef: "input-binding-v1",
		CheckRefs: append([]string(nil), requirement.RequiredCheckRefs...), ProofApplicability: RuntimeValidationProofDirect,
		ProofRequirementBindings: []RuntimeValidationProofRequirementBinding{bindingReq},
		EffectScope:              RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
	}
	catalog := RuntimeOperationAdmissibility{
		PrerequisiteID: "catalog-shell", OwnerModuleID: RuntimeModuleShell,
		OperationKinds:       []string{RuntimeBlockKindManagedValidationSession},
		TargetRefs:           append([]string(nil), targetRefs...),
		SelectorRefs:         []string{"workspace-validation-target"},
		ObservedRevision:     "shell-v1",
		ValidationRecipes:    []RuntimeValidationRecipe{recipe},
		ValidationRecipeRefs: []string{recipe.ID},
		ValidationSurfaces:   []RuntimeValidationSurface{surface},
		OperationPolicies: []RuntimeOperationPolicyFact{{
			ID: "policy-shell-val", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
			EffectScope: RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
		}},
		AcquisitionBinding: "shell-acq-1",
	}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(catalog)

	focuses := []RuntimeDefinitionFocus{{
		ID: "focus-val", SliceID: "slice-val", AssessmentScope: "dodItem", AssessmentID: "dod-val", AssessmentText: "tests pass",
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val"}, RequiredEvidenceKinds: []string{EvidenceKindValidation},
		AcceptedStepKinds: []string{RuntimeBlockKindManagedValidationSession}, EvidenceDeclarationRef: "definition/dodItem/dod-val",
		ValidationRecipeID: recipe.ID, RequiredCheckRefs: []string{"check/validate"},
	}}
	semanticManifest, err := CompileRuntimeSemanticPlanManifest("ws-val", "run-val", definition, seed, focuses, activation.ExecutionContract, []RuntimeOperationAdmissibility{catalog})
	if err != nil {
		t.Fatal(err)
	}
	order := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: semanticManifest.Hash, DefinitionSeedHash: semanticManifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-val"},
	}
	batch := semanticContractTestPendingBatch(t, semanticManifest, order, 0, "req-sem-val", []common.CoverageWorkItemID{"cwi-val"}, []common.CoverageWorkItemID{"cwi-val"})
	if batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, RuntimeSemanticPlanBatchRequesting); err != nil {
		t.Fatal(err)
	}
	proposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-val", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Target: RuntimeOperationTargetAuthorization{
			Policy:            RuntimeOperationTargetPolicyExistingOwnerScope,
			OwnerSelectorRefs: []string{"workspace-validation-target"},
		},
		RequiredEvidenceKinds: []string{EvidenceKindValidation}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession},
		ValidationRecipeID: recipe.ID,
		DeclarationRef:     RuntimeSemanticCurrentDeclarationRef(semanticManifest.ProofObligations[0]),
	}
	if len(inputReviewFiles) > 0 {
		var inputTargetRefs []string
		for _, f := range inputReviewFiles {
			inputTargetRefs = append(inputTargetRefs, f.TargetRef)
		}
		review := &RuntimeValidationInputReview{SubjectHash: bindingReq.InputReview.Hash}
		for _, checkRef := range bindingReq.RequiredCheckRefs {
			review.Checks = append(review.Checks, RuntimeValidationInputCheckReview{
				RequiredCheckRef: checkRef, Conclusion: RuntimeValidationInputConsistent,
				Reason: "The input preserves the original requirement without a skip or waiver.", InputTargetRefs: inputTargetRefs,
				Obligations: []RuntimeValidationInputObligationReview{{
					CriterionText: items[0].TargetText, Finding: RuntimeValidationInputCovered,
					Reason: "Original criterion retained", InputTargetRefs: inputTargetRefs,
				}},
			})
		}
		proposal.ValidationInputReview = review
	}
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: semanticManifest.Hash, DefinitionSeedHash: semanticManifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepProofBatch, BatchID: batch.BatchID, BatchSequence: batch.Sequence,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-val"}, Proposals: []RuntimeSemanticProofProposal{proposal},
	}
	batch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(document)
	batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
	for _, next := range []RuntimeSemanticPlanBatchState{
		RuntimeSemanticPlanBatchDocumentComplete,
		RuntimeSemanticPlanBatchFeasibilityPending,
		RuntimeSemanticPlanBatchFeasibilityComplete,
		RuntimeSemanticPlanBatchAccepted,
	} {
		if batch, err = advanceRuntimeSemanticPlanBatchFixtureState(batch, next); err != nil {
			t.Fatal(err)
		}
	}
	feasibility := semanticFeasibilityForTest(t, semanticManifest, proposal, nil, recipe.ID, requirement.RequiredCheckRefs)
	compiledFocuses, reconciliation, err := CompileRuntimeSemanticBindings(semanticManifest, batch.RequestLogicalID, document, []RuntimeSemanticProofFeasibility{feasibility})
	if err != nil || len(compiledFocuses) != 1 {
		t.Fatalf("compile semantic bindings: focuses=%d err=%v", len(compiledFocuses), err)
	}
	focus := compiledFocuses[0]
	binding := focus.CoverageEvidenceBindings[0]
	ref := RuntimeCWIBindingRefForCoverageBinding(binding, semanticManifest.Hash)
	facts := RuntimeFacts{
		WorkspaceID: "ws-val", RunID: "run-val", DefinitionRevision: seed.DefinitionRevision,
		CWILedgerSchemaVersion: RuntimeCWILedgerSchemaCurrent, DefinitionSeed: seed.Clone(), EvidenceRevision: "evidence-1",
		Focus: focus, ReconciliationContract: reconciliation,
		Coverage: []RuntimeCoverageItemFact{{
			ID: binding.CoverageWorkItemID, SliceID: focus.SliceID, SourceScope: focus.AssessmentScope, SourceID: focus.AssessmentID,
			TargetText: focus.AssessmentText, State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateBound,
			CurrentBindingRef: &ref, BindingLineage: []RuntimeCWIBindingRef{ref}, FocusID: focus.ID,
		}},
		Slices:                seed.Slices,
		Activation:            activation,
		Capabilities:          RuntimeCapabilities{ValidationKinds: []string{RuntimeBlockKindManagedValidationSession}},
		ConvergencePolicy:     DefaultRuntimeConvergencePolicy(),
		RecoveryPolicy:        DefaultRuntimeRecoveryPolicy(),
		ExecutionBudgetPolicy: RuntimeExecutionBudgetPolicyForRuntimePolicies(DefaultRuntimeConvergencePolicy(), DefaultRuntimeRecoveryPolicy()),
	}
	facts.Prerequisites.Satisfied = []RuntimePrerequisite{{
		ID: catalog.PrerequisiteID, Kind: PrerequisiteKindOperationAdmissibility, Scope: RuntimePrerequisiteScopeGlobal,
		OwnerModuleID: catalog.OwnerModuleID, RequiredCapabilities: []string{RuntimeBlockKindManagedValidationSession}, Reason: "shell catalog",
	}}
	facts.Resources.OperationAdmissibilities = []RuntimeOperationAdmissibility{catalog}

	decision, err := SealRuntimeDecision(facts, RuntimeDecision{
		State: ConvergenceStateNeedValidation, Focus: focus,
		RequiredOutput: RequiredOutputContract{
			AcceptedKinds: []string{RuntimeBlockKindManagedValidationSession}, AcceptedEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession},
			RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectEphemeralSession}, RequiredEvidenceKinds: []string{EvidenceKindValidation},
			CoverageWorkItemIDs: focus.CoverageWorkItemIDs,
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	ownerFacts := RuntimeCandidateManifestOwnerFactsFromContext(RuntimeCandidateContextForDecision(facts, decision, nil))
	ownerFacts.ValidationRecipes = []RuntimeValidationRecipe{recipe}
	manifest, err := BuildRuntimeCandidateContractManifest(decision, ownerFacts)
	if err != nil {
		t.Fatal(err)
	}
	return facts, decision, manifest
}

func TestCompileRuntimeDeterministicValidationCandidate(t *testing.T) {
	facts, decision, manifest, _, _ := deterministicValidationFixture(t)

	candidate, compiled, ok := CompileRuntimeDeterministicValidationCandidate(facts, decision, manifest)
	if !ok || compiled == nil {
		t.Fatalf("expected deterministic validation compilation to succeed, ok=%t compiled=%+v", ok, compiled)
	}
	if compiled.Rule != RuntimeDeterministicValidationRuleSingleSealedRecipe ||
		compiled.ManifestHash != manifest.Hash ||
		compiled.ValidationRecipeID != "recipe/go-test" ||
		compiled.BindingID != decision.Focus.CoverageEvidenceBindings[0].ID {
		t.Fatalf("unexpected compiled validation metadata: %+v", compiled)
	}
	if candidate.Validation == nil || len(candidate.Validation.Operations) != 1 {
		t.Fatalf("unexpected compiled validation candidate: %+v", candidate)
	}
	op := candidate.Validation.Operations[0].Operation
	if !strings.HasPrefix(op.ID, "op-aux-") {
		t.Fatalf("expected canonical derived operation ID, got %q", op.ID)
	}
	if err := ValidateRuntimeCandidateAgainstManifest(manifest, candidate); err != nil {
		t.Fatalf("compiled candidate rejected by manifest validator: %v", err)
	}
	if err := candidate.ValidateWithActivation(decision, RuntimeActivationForFacts(facts)); err != nil {
		t.Fatalf("compiled candidate rejected by activation validator: %v", err)
	}

	candidate2, compiled2, ok2 := CompileRuntimeDeterministicValidationCandidate(facts, decision, manifest)
	if !ok2 || compiled2.CandidateHash != compiled.CandidateHash ||
		candidate2.Validation.Operations[0].Operation.ID != op.ID {
		t.Fatalf("deterministic compilation drifted between repeated calls")
	}

	// existing_owner_scope case: decision.RequiredOutput.TargetRefs empty AND
	// binding.TargetRefs empty, falling back to single allowed target from auth.Target.
	scopeFacts, scopeDecision, scopeManifest := deterministicValidationScopeFixture(t, []string{"."}, nil)
	scopeCandidate, scopeCompiled, scopeOK := CompileRuntimeDeterministicValidationCandidate(scopeFacts, scopeDecision, scopeManifest)
	if !scopeOK || scopeCompiled == nil || len(scopeCandidate.Validation.Operations[0].Operation.TargetRefs) != 1 ||
		scopeCandidate.Validation.Operations[0].Operation.TargetRefs[0] != "." {
		t.Fatalf("expected single allowed target fallback for existing_owner_scope, ok=%t candidate=%+v", scopeOK, scopeCandidate)
	}

	// existing_owner_scope with multiple OwnerScopeTargetRefs resolved via
	// ProofRequirementBinding.InputReview.Files on the sealed catalog.
	reviewContent := "package checks\n"
	multiFacts, multiDecision, multiManifest := deterministicValidationScopeFixture(
		t,
		[]string{"checks/a_test.go", "checks/b_test.go"},
		[]RuntimeValidationInputReviewFile{{
			TargetRef: "checks/a_test.go", Content: reviewContent, ContentHash: RuntimeValidationInputContentHash(reviewContent),
		}},
	)
	multiCandidate, multiCompiled, multiOK := CompileRuntimeDeterministicValidationCandidate(multiFacts, multiDecision, multiManifest)
	if !multiOK || multiCompiled == nil ||
		len(multiCandidate.Validation.Operations[0].Operation.TargetRefs) != 1 ||
		multiCandidate.Validation.Operations[0].Operation.TargetRefs[0] != "checks/a_test.go" {
		t.Fatalf("expected ProofRequirementBinding InputReview target resolution, ok=%t candidate=%+v", multiOK, multiCandidate.Validation)
	}
}

func TestCompileRuntimeDeterministicValidationCandidateFallbacks(t *testing.T) {
	facts, decision, manifest, _, _ := deterministicValidationFixture(t)

	cases := []struct {
		name   string
		mutate func(*RuntimeFacts, *RuntimeDecision, *RuntimeCandidateContractManifest)
	}{
		{
			name: "non need_validation state",
			mutate: func(_ *RuntimeFacts, d *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				d.State = ConvergenceStateNeedStateChange
				m.State = ConvergenceStateNeedStateChange
			},
		},
		{
			name: "multiple allowed operations in manifest",
			mutate: func(_ *RuntimeFacts, _ *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				second := m.Operations[0]
				second.Kind = StepKindShellCommand
				m.Operations = append(m.Operations, second)
				m.Hash = StableRuntimeCandidateContractManifestHash(*m)
			},
		},
		{
			name: "multiple allowed variants",
			mutate: func(_ *RuntimeFacts, _ *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				m.Operations[0].AllowedVariantIDs = []string{"default", "strict"}
				m.Hash = StableRuntimeCandidateContractManifestHash(*m)
			},
		},
		{
			name: "extra required parameter",
			mutate: func(_ *RuntimeFacts, _ *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				m.Operations[0].Parameters = append(m.Operations[0].Parameters, RuntimeOperationParameterContract{
					Name: "scope", Type: RuntimeOperationParameterTypeString, Required: true,
				})
				m.Hash = StableRuntimeCandidateContractManifestHash(*m)
			},
		},
		{
			name: "forbidden recipeId parameter",
			mutate: func(_ *RuntimeFacts, _ *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				m.Operations[0].ForbiddenParameters = []string{"recipeId"}
				m.Hash = StableRuntimeCandidateContractManifestHash(*m)
			},
		},
		{
			name: "unsatisfied value rule",
			mutate: func(_ *RuntimeFacts, _ *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				m.Operations[0].ValueRules = append(m.Operations[0].ValueRules, runtimeIntegerRangeValueRule(RuntimeBlockKindManagedValidationSession, "", "timeoutMillis", 1000, 2000, true))
				m.Hash = StableRuntimeCandidateContractManifestHash(*m)
			},
		},
		{
			name: "required operation sequence present",
			mutate: func(_ *RuntimeFacts, _ *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				m.RequiredOperationSequence = []RuntimeRequiredOperationVariant{{RequirementID: "req-1", Kind: RuntimeBlockKindManagedValidationSession}}
				m.Hash = StableRuntimeCandidateContractManifestHash(*m)
			},
		},
		{
			name: "missing validation recipe id on proof",
			mutate: func(_ *RuntimeFacts, d *RuntimeDecision, _ *RuntimeCandidateContractManifest) {
				d.Focus.CoverageEvidenceBindings[0].Proofs[0].ValidationRecipeID = ""
			},
		},
		{
			name: "multiple validation proofs on binding",
			mutate: func(_ *RuntimeFacts, d *RuntimeDecision, _ *RuntimeCandidateContractManifest) {
				d.Focus.CoverageEvidenceBindings[0].Proofs = append(
					d.Focus.CoverageEvidenceBindings[0].Proofs,
					d.Focus.CoverageEvidenceBindings[0].Proofs[0],
				)
			},
		},
		{
			name: "ambiguous targets when decision and binding have none",
			mutate: func(_ *RuntimeFacts, d *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				d.RequiredOutput.TargetRefs = nil
				d.Focus.CoverageEvidenceBindings[0].TargetRefs = nil
				m.Operations[0].Target.ExactTargetRefs = []string{"a", "b"}
				m.TargetRefs = []string{"a", "b"}
				m.Hash = StableRuntimeCandidateContractManifestHash(*m)
			},
		},
		{
			name: "input revision contract present",
			mutate: func(_ *RuntimeFacts, _ *RuntimeDecision, m *RuntimeCandidateContractManifest) {
				m.Operations[0].InputRevision = &RuntimeValidationInputRevision{}
				m.Hash = StableRuntimeCandidateContractManifestHash(*m)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := facts.Normalized()
			d := cloneRuntimeDecision(decision)
			m := manifest.Clone()
			tc.mutate(&f, &d, &m)
			if _, _, ok := CompileRuntimeDeterministicValidationCandidate(f, d, m); ok {
				t.Fatalf("expected deterministic validation compilation to return ok=false for %s", tc.name)
			}
		})
	}
}

func TestValidateRuntimeCompiledValidationAttemptAndLineage(t *testing.T) {
	facts, decision, manifest, catalog, semantic := deterministicValidationFixture(t)
	candidate, compiled, ok := CompileRuntimeDeterministicValidationCandidate(facts, decision, manifest)
	if !ok {
		t.Fatal("expected deterministic validation candidate")
	}
	tx := decision.AuthorityTransaction()
	contractID := StableAuthorityContractID(facts.WorkspaceID, facts.RunID, tx)
	opID := candidate.Validation.Operations[0].Operation.ID
	proposal := cloneRuntimeCandidate(candidate)
	feasibility := RuntimeCandidateFeasibilityRecord{
		OperationID: opID, AdmissibilitySnapshotID: catalog.SnapshotID, AcquisitionBinding: catalog.AcquisitionBinding,
		CandidateManifestHash: manifest.Hash,
		Observation:           &RuntimeOwnerFeasibilityObservation{Outcome: RuntimeOwnerFeasibilityFeasible},
	}
	pendingAttempt := RuntimeCandidateAttemptRecord{
		AuthorityContractID: contractID, Transaction: tx, Attempt: 0,
		StablePrefixHash: "prefix-val", ManifestHash: manifest.Hash, LogicalRequestID: "",
		State: RuntimeCandidateAttemptStatePending, Proposal: &proposal,
		Feasibilities:      []RuntimeCandidateFeasibilityRecord{feasibility},
		CompiledValidation: compiled,
	}

	admission := EvaluateRuntimeCompleteAdmission(RuntimeCompleteAdmissionInput{
		Facts: facts, Decision: decision, SemanticPlanning: semantic,
		Manifest: manifest, Candidate: candidate, Attempt: pendingAttempt,
	})
	if !admission.Admitted() {
		t.Fatalf("expected compiled validation attempt to pass complete admission, got %+v", admission)
	}

	targetAuth, err := RuntimeCandidateAdmissionTargetAuthorizationsFromManifest(manifest, candidate)
	if err != nil {
		t.Fatal(err)
	}
	recipes, err := RuntimeCandidateManagedValidationRecipeSnapshot(manifest, candidate)
	if err != nil {
		t.Fatal(err)
	}
	dispatch := RuntimeDispatchRecord{
		ID: "dispatch-val-1", WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, Transaction: tx,
		CandidateHash: StableRuntimeCandidateHash(candidate), CandidateManifestHash: manifest.Hash,
		Candidate: cloneRuntimeCandidate(candidate), State: RuntimeDispatchStateSealed,
		OperationTargetAuthorizations: CloneRuntimeDispatchOperationTargetAuthorizations(targetAuth),
		CoverageBindings:              CloneCoverageEvidenceBindings(manifest.Normalized().Bindings),
		CoverageBindingHash:           StableRuntimeCoverageEvidenceBindingSnapshotHash(manifest.Normalized().Bindings),
		ValidationRecipes:             CloneRuntimeValidationRecipes(recipes),
		OperationExecutions: []RuntimeOperationExecutionRecord{{
			OperationID: opID, ExecutionKey: StableRuntimeOperationExecutionKey(facts.WorkspaceID, facts.RunID, "dispatch-val-1", opID),
			ExpectedEffectScope: RuntimeEffectNone, State: OperationExecutionSealed,
		}},
	}
	dispatch.DispatchAuthorityHash = StableRuntimeDispatchAuthorityHash(dispatch)
	acceptedAttempt := RuntimeCandidateAttemptRecord{
		AuthorityContractID: contractID, Transaction: tx, Attempt: 0,
		StablePrefixHash: "prefix-val", ManifestHash: manifest.Hash, LogicalRequestID: "",
		State: RuntimeCandidateAttemptStateAccepted, CandidateHash: dispatch.CandidateHash, DispatchID: dispatch.ID,
		AdmissionTargetAuthorizations: CloneRuntimeDispatchOperationTargetAuthorizations(targetAuth),
		TargetAuthorizationHash:       StableRuntimeDispatchOperationTargetAuthorizationsHash(targetAuth),
		AdmissionCoverageBindings:     CloneCoverageEvidenceBindings(manifest.Normalized().Bindings),
		AdmissionCoverageBindingHash:  StableRuntimeCoverageEvidenceBindingSnapshotHash(manifest.Normalized().Bindings),
		AdmissionValidationRecipes:    CloneRuntimeValidationRecipes(recipes),
		ValidationRecipeHash:          StableRuntimeValidationRecipeSnapshotHash(recipes),
		DispatchAuthorityHash:         dispatch.DispatchAuthorityHash,
		CompiledValidation:            compiled,
	}

	if err := ValidateRuntimeCompiledValidationAttempt(acceptedAttempt, dispatch); err != nil {
		t.Fatalf("expected compiled attempt verification to pass: %v", err)
	}
	if err := ValidateRuntimeCandidateAttemptRecords([]RuntimeCandidateAttemptRecord{acceptedAttempt}); err != nil {
		t.Fatalf("expected compiled attempt record validation to pass: %v", err)
	}
	if err := ValidateRuntimeAcceptedCandidateManifestLineage(&dispatch, nil, []RuntimeCandidateAttemptRecord{acceptedAttempt}, nil); err != nil {
		t.Fatalf("expected accepted compiled manifest lineage validation to pass: %v", err)
	}

	// Tamper rejection checks
	badLogical := acceptedAttempt.Clone()
	badLogical.LogicalRequestID = "req-should-not-exist"
	if err := ValidateRuntimeCandidateAttemptRecords([]RuntimeCandidateAttemptRecord{badLogical}); err == nil {
		t.Fatal("expected non-empty LogicalRequestID on compiled attempt to be rejected")
	}
	if err := ValidateRuntimeCompiledValidationAttempt(badLogical, dispatch); err == nil {
		t.Fatal("expected ValidateRuntimeCompiledValidationAttempt to reject non-empty LogicalRequestID")
	}

	badAttemptNum := acceptedAttempt.Clone()
	badAttemptNum.Attempt = 1
	if err := ValidateRuntimeCandidateAttemptRecords([]RuntimeCandidateAttemptRecord{badAttemptNum}); err == nil {
		t.Fatal("expected Attempt != 0 on compiled attempt to be rejected")
	}

	badRule := acceptedAttempt.Clone()
	badRule.CompiledValidation.Rule = "other_rule"
	if err := ValidateRuntimeCompiledValidationAttempt(badRule, dispatch); err == nil {
		t.Fatal("expected wrong Rule to be rejected")
	}

	badManifest := acceptedAttempt.Clone()
	badManifest.CompiledValidation.CandidateManifest.TargetRefs = []string{"tampered"}
	if err := ValidateRuntimeCompiledValidationAttempt(badManifest, dispatch); err == nil {
		t.Fatal("expected tampered CandidateManifest to be rejected")
	}

	badCandidateHash := acceptedAttempt.Clone()
	badCandidateHash.CompiledValidation.CandidateHash = "cand-tampered"
	if err := ValidateRuntimeAcceptedCandidateManifestLineage(&dispatch, nil, []RuntimeCandidateAttemptRecord{badCandidateHash}, nil); err == nil {
		t.Fatal("expected tampered CandidateHash to be rejected")
	}

	badRecipeParam := dispatch.Clone()
	otherRecipe := "recipe/other"
	badRecipeParam.Candidate.Validation.Operations[0].Operation.Parameters[0].String = &otherRecipe
	if err := ValidateRuntimeCompiledValidationAttempt(acceptedAttempt, badRecipeParam); err == nil {
		t.Fatal("expected tampered recipe parameter to be rejected")
	}

	badRepair := acceptedAttempt.Clone()
	badRepair.RepairCommitmentHash = "repair-hash"
	if err := ValidateRuntimeAcceptedCandidateManifestLineage(&dispatch, nil, []RuntimeCandidateAttemptRecord{badRepair}, nil); err == nil {
		t.Fatal("expected RepairCommitmentHash on compiled validation attempt to be rejected")
	}
}

func TestRuntimeRawEqualDetectsCompiledValidationChange(t *testing.T) {
	base := (RuntimeCandidateAttemptRecord{
		AuthorityContractID: "auth-1",
		Attempt:             0,
		ManifestHash:        "manifest-1",
		State:               RuntimeCandidateAttemptStateAccepted,
		CompiledValidation: &RuntimeCompiledValidationAttempt{
			Rule:               RuntimeDeterministicValidationRuleSingleSealedRecipe,
			ManifestHash:       "manifest-1",
			CandidateHash:      "cand-1",
			BindingID:          "bind-1",
			ValidationRecipeID: "recipe-1",
		},
	}).Clone()
	same := base.Clone()
	if !RuntimeRawEqual([]RuntimeCandidateAttemptRecord{base}, []RuntimeCandidateAttemptRecord{same}) {
		t.Fatal("expected identical CompiledValidation attempts to be raw-equal")
	}
	changed := base.Clone()
	changed.CompiledValidation.CandidateHash = "cand-2"
	if RuntimeRawEqual([]RuntimeCandidateAttemptRecord{base}, []RuntimeCandidateAttemptRecord{changed}) {
		t.Fatal("expected RuntimeRawEqual to detect CompiledValidation field change")
	}
	nilCompiled := base.Clone()
	nilCompiled.CompiledValidation = nil
	if RuntimeRawEqual([]RuntimeCandidateAttemptRecord{base}, []RuntimeCandidateAttemptRecord{nilCompiled}) {
		t.Fatal("expected RuntimeRawEqual to detect nil vs non-nil CompiledValidation")
	}
}

func TestCountRuntimeOrdinaryRepairValidationManifests(t *testing.T) {
	binding := CoverageEvidenceBinding{
		ID:                 "bind-val",
		CoverageWorkItemID: "cwi-val",
		FocusID:            "focus-val",
	}
	tx := AuthorityTransaction{
		AuthoritySnapshotID: "auth-val",
		State:               ConvergenceStateNeedValidation,
		FocusID:             "focus-val",
	}
	manifest := RuntimeCandidateContractManifest{
		Revision:        RuntimeCandidateContractManifestRevision,
		State:           ConvergenceStateNeedValidation,
		Bindings:        []CoverageEvidenceBinding{binding},
		RepairClosureID: "closure-1",
	}
	manifest.Hash = StableRuntimeCandidateContractManifestHash(manifest)
	dispatch := RuntimeDispatchRecord{
		ID:                    "dispatch-1",
		Transaction:           tx,
		CandidateManifestHash: manifest.Hash,
	}
	compiledAttempt := RuntimeCandidateAttemptRecord{
		DispatchID:  dispatch.ID,
		Transaction: tx,
		CompiledValidation: &RuntimeCompiledValidationAttempt{
			CandidateManifest: &manifest,
		},
	}

	if got := countRuntimeOrdinaryRepairValidationManifests(nil, []RuntimeCandidateAttemptRecord{compiledAttempt}, dispatch, "closure-1", binding); got != 1 {
		t.Fatalf("expected 1 match for unique compiled validation manifest, got %d", got)
	}
	if got := countRuntimeOrdinaryRepairValidationManifests(nil, []RuntimeCandidateAttemptRecord{compiledAttempt, compiledAttempt}, dispatch, "closure-1", binding); got != 2 {
		t.Fatalf("expected 2 for duplicate compiled validation manifests, got %d", got)
	}

	repairPurposeManifest := manifest.Clone()
	repairPurposeManifest.RepairPurpose = "validation_failure_repair"
	repairPurposeManifest.Hash = StableRuntimeCandidateContractManifestHash(repairPurposeManifest)
	repairDispatch := dispatch
	repairDispatch.CandidateManifestHash = repairPurposeManifest.Hash
	repairAttempt := compiledAttempt
	repairAttempt.CompiledValidation = &RuntimeCompiledValidationAttempt{CandidateManifest: &repairPurposeManifest}
	if got := countRuntimeOrdinaryRepairValidationManifests(nil, []RuntimeCandidateAttemptRecord{repairAttempt}, repairDispatch, "closure-1", binding); got != 0 {
		t.Fatalf("expected 0 for non-empty RepairPurpose manifest, got %d", got)
	}
}
