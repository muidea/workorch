package runtime

import (
	"slices"
	"testing"

	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/semanticplan"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestDeferredRevalidationSkipsPreValidationImplementationWorkUnlessInFlight(t *testing.T) {
	cwi := common.CoverageWorkItemID("cwi-010")
	bindingRef := runtimecontract.RuntimeCWIBindingRef{
		FocusID:              "focus-10",
		BindingID:            "binding-10",
		BindingHash:          "hash-10",
		SemanticManifestHash: "manifest-10",
	}
	baseAgg := func(state runtimecontract.RuntimeCWIConvergenceState, lineage []runtimecontract.RuntimeCWIReopenLineage, triggers []string) RuntimeAggregate {
		return RuntimeAggregate{
			SemanticPlanning: runtimecontract.RuntimeSemanticPlanningLedger{
				Phase: runtimecontract.RuntimeSemanticPlanningRequired,
			},
			Facts: runtimecontract.RuntimeFacts{
				WorkspaceID: "ws",
				RunID:       "run",
				Focus: runtimecontract.CoverageFocus{
					ID:                  "focus-10",
					SliceID:             "slice-direct",
					CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi},
				},
				DefinitionFocuses: []runtimecontract.RuntimeDefinitionFocus{{
					ID:                  "def-focus-10",
					SliceID:             "slice-direct",
					CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi},
					EvidenceRole:        "direct_validation",
					ImplementationWorkPolicy: &runtimecontract.RuntimeImplementationWorkPolicy{
						OwnerModuleID: runtimecontract.RuntimeModuleFile,
					},
				}},
				Coverage: []runtimecontract.RuntimeCoverageItemFact{{
					ID:                     cwi,
					State:                  runtimecontract.RuntimeCoverageItemStateOpen,
					CWIConvergenceState:    state,
					ReopenLineage:          lineage,
					ReopenedByEvidenceRefs: triggers,
				}},
			},
		}
	}

	reopenLineage := []runtimecontract.RuntimeCWIReopenLineage{{
		PreviousBindingRef: bindingRef,
		TriggerRef:         "obs-1",
		Reason:             "owner dependency observation no longer matches original evidence applicability",
	}}
	// Clean deferred-revalidation CWI skips pre-validation ImplementationWork.
	cleanDeferred := baseAgg(runtimecontract.RuntimeCWIConvergenceStateReopened, reopenLineage, []string{"obs-1"})
	skip, err := runtimeCWIDeferredRevalidationSkipsPreValidationWork(cleanDeferred, cwi)
	if err != nil || !skip {
		t.Fatalf("expected clean deferred revalidation to skip pre-validation work, skip=%v err=%v", skip, err)
	}
	if RuntimeImplementationWorkPurposePending(cleanDeferred) {
		t.Fatal("clean deferred revalidation must not enter ImplementationWork purpose pending")
	}
	if req, err := NextRuntimeImplementationWorkScopeRequest(cleanDeferred); err != nil || req != nil {
		t.Fatalf("clean deferred revalidation must not open ScopePreview request, req=%+v err=%v", req, err)
	}

	// Open round keeps ImplementationWork active.
	withOpenRound := cleanDeferred
	withOpenRound.ImplementationWork.Rounds = []runtimecontract.RuntimeImplementationWorkRound{{
		CoverageWorkItemID: cwi,
	}}
	skip, err = runtimeCWIDeferredRevalidationSkipsPreValidationWork(withOpenRound, cwi)
	if err != nil || skip {
		t.Fatalf("open round must not skip ImplementationWork, skip=%v err=%v", skip, err)
	}

	// Active ScopePreview keeps ImplementationWork active.
	withPreview := cleanDeferred
	withPreview.ImplementationWork.ScopePreview = &runtimecontract.RuntimeImplementationWorkScopePreview{
		Request: runtimecontract.RuntimeImplementationWorkScopeRequest{CoverageWorkItemID: cwi},
	}
	skip, err = runtimeCWIDeferredRevalidationSkipsPreValidationWork(withPreview, cwi)
	if err != nil || skip {
		t.Fatalf("active ScopePreview must not skip ImplementationWork, skip=%v err=%v", skip, err)
	}

	// Non-deferred Planning CWI still enters normal ImplementationWork path.
	normalPlanning := baseAgg(runtimecontract.RuntimeCWIConvergenceStatePlanning, nil, nil)
	skip, err = runtimeCWIDeferredRevalidationSkipsPreValidationWork(normalPlanning, cwi)
	if err != nil || skip {
		t.Fatalf("normal planning CWI must not skip ImplementationWork, skip=%v err=%v", skip, err)
	}
	if !RuntimeImplementationWorkPurposePending(normalPlanning) {
		t.Fatal("normal planning CWI with implementationWorkPolicy should still be purpose pending")
	}
}

func TestSemanticPlanActiveCoverageIDsForDriveSingletonsDeferredRevalidation(t *testing.T) {
	cwi1 := common.CoverageWorkItemID("cwi-1")
	cwi2 := common.CoverageWorkItemID("cwi-2")
	order := runtimecontract.RuntimeSemanticPlanDocument{
		PlanStep:      runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: []common.CoverageWorkItemID{cwi2, cwi1},
	}
	deferredFacts := runtimecontract.RuntimeFacts{
		Focus: runtimecontract.CoverageFocus{
			ID:                  "focus-wave-1",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi1, cwi2},
		},
		Coverage: []runtimecontract.RuntimeCoverageItemFact{
			{
				ID:                     cwi1,
				State:                  runtimecontract.RuntimeCoverageItemStateOpen,
				CWIConvergenceState:    runtimecontract.RuntimeCWIConvergenceStateReopened,
				ReopenedByEvidenceRefs: []string{"obs-w1"},
				ReopenLineage: []runtimecontract.RuntimeCWIReopenLineage{{
					PreviousBindingRef: runtimecontract.RuntimeCWIBindingRef{FocusID: "f1", BindingID: "b1", BindingHash: "h1", SemanticManifestHash: "m1"},
					TriggerRef:         "obs-w1",
					Reason:             "owner dependency observation no longer matches original evidence applicability",
				}},
			},
			{
				ID:                     cwi2,
				State:                  runtimecontract.RuntimeCoverageItemStateOpen,
				CWIConvergenceState:    runtimecontract.RuntimeCWIConvergenceStateReopened,
				ReopenedByEvidenceRefs: []string{"obs-w1"},
				ReopenLineage: []runtimecontract.RuntimeCWIReopenLineage{{
					PreviousBindingRef: runtimecontract.RuntimeCWIBindingRef{FocusID: "f2", BindingID: "b2", BindingHash: "h2", SemanticManifestHash: "m1"},
					TriggerRef:         "obs-w1",
					Reason:             "owner dependency observation no longer matches original evidence applicability",
				}},
			},
		},
	}
	gotDeferred := SemanticPlanActiveCoverageIDsForDrive(deferredFacts, order, []common.CoverageWorkItemID{cwi1, cwi2})
	if !slices.Equal(gotDeferred, []common.CoverageWorkItemID{cwi2}) {
		t.Fatalf("expected topologically first deferred-revalidation singleton [cwi-2], got %v", gotDeferred)
	}

	// Non-deferred active items preserve multi-item batching unchanged.
	forwardFacts := deferredFacts
	forwardFacts.Coverage = []runtimecontract.RuntimeCoverageItemFact{
		{ID: cwi1, State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStatePlanning},
		{ID: cwi2, State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStatePlanning},
	}
	gotForward := SemanticPlanActiveCoverageIDsForDrive(forwardFacts, order, []common.CoverageWorkItemID{cwi1, cwi2})
	if !slices.Equal(gotForward, []common.CoverageWorkItemID{cwi1, cwi2}) {
		t.Fatalf("expected forward multi-item active slice [cwi-1 cwi-2], got %v", gotForward)
	}
}

func TestWave1MultiCWITerminalProofReopensCompileDeterministicallyZeroLLM(t *testing.T) {
	cwi1 := common.CoverageWorkItemID("cwi-1")
	cwi2 := common.CoverageWorkItemID("cwi-2")
	decl1 := runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-1")
	decl2 := runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", "dod-2")

	items := []runtimecontract.RuntimeCoverageItem{
		{ID: cwi1, SliceID: "slice-wave-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "verify one", Order: 1},
		{ID: cwi2, SliceID: "slice-wave-1", SourceScope: "dodItem", SourceID: "dod-2", TargetText: "verify two", Order: 2},
	}
	defFocuses := []runtimecontract.RuntimeDefinitionFocus{
		{
			ID: "def-w1-1", SliceID: "slice-wave-1", AssessmentScope: "dodItem", AssessmentID: "dod-1", AssessmentText: "verify one",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi1}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ValidationRecipeID: "recipe-w1",
			RequiredCheckRefs: []string{"check-1"}, EvidenceDeclarationRef: decl1,
		},
		{
			ID: "def-w1-2", SliceID: "slice-wave-1", AssessmentScope: "dodItem", AssessmentID: "dod-2", AssessmentText: "verify two",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi2}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			AcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ValidationRecipeID: "recipe-w1",
			RequiredCheckRefs: []string{"check-2"}, EvidenceDeclarationRef: decl2,
		},
	}
	reqs, err := runtimecontract.CompileRuntimeValidationProofRequirements("def-w1", items, defFocuses)
	if err != nil || len(reqs) != 2 {
		t.Fatalf("CompileRuntimeValidationProofRequirements: reqs=%d err=%v", len(reqs), err)
	}
	req1, req2 := reqs[0], reqs[1]
	b1 := runtimeTestOpaqueProofRequirementBinding(t, req1, "recipe-w1")
	b2 := runtimeTestOpaqueProofRequirementBinding(t, req2, "recipe-w1")

	catalog := runtimecontract.RuntimeOperationAdmissibility{
		PrerequisiteID:       "semantic-shell-w1",
		OwnerModuleID:        runtimecontract.RuntimeModuleShell,
		OperationKinds:       []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
		SelectorRefs:         []string{"workspace-validation-target"},
		ValidationRecipeRefs: []string{"recipe-w1"},
		ValidationRecipes:    []runtimecontract.RuntimeValidationRecipe{{ID: "recipe-w1", Command: "true"}},
		ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
			ID: "recipe-w1", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			Readiness:     runtimecontract.RuntimeValidationSurfaceReady, InputSchemaHash: "w1-schema", InputBindingRef: "w1-input",
			CheckRefs: append(append([]string(nil), b1.RequiredCheckRefs...), b2.RequiredCheckRefs...), ProofApplicability: runtimecontract.RuntimeValidationProofDirect,
			ProofRequirementBindings: []runtimecontract.RuntimeValidationProofRequirementBinding{b1, b2},
			EffectScope:              runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		OperationPolicies: []runtimecontract.RuntimeOperationPolicyFact{{
			ID: "shell-w1-policy", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind: runtimecontract.RuntimeBlockKindManagedValidationSession,
			EffectScope:   runtimecontract.RuntimeEffectEphemeralSession, IdempotencyClass: runtimecontract.RuntimeOperationIdempotencyAtMostOnce,
		}},
		ObservedRevision: "shell-rev-w1",
	}.Normalized()
	catalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(catalog)

	makeManifest := func(cov []runtimecontract.RuntimeCoverageItem, obs []runtimecontract.RuntimeSemanticProofObligation) runtimecontract.RuntimeSemanticPlanManifest {
		m := runtimecontract.RuntimeSemanticPlanManifest{
			SchemaVersion:             runtimecontract.RuntimeSemanticPlanManifestSchemaCurrent,
			WorkspaceID:               "ws-w1",
			RunID:                     "run-w1",
			DefinitionRevision:        "def-w1",
			DefinitionSeedHash:        "seed-w1",
			OperationContractRevision: runtimecontract.RuntimeOperationContractRevision(),
			CoverageItems:             cov,
			ProofObligations:          obs,
			AllowedOwnerModuleIDs:     []string{runtimecontract.RuntimeModuleShell},
			AllowedOperationKinds:     []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			AllowedTargetPolicies:     []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope},
			OwnerCatalogs:             []runtimecontract.RuntimeOperationAdmissibility{catalog},
		}.Normalized()
		m.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(m)
		if err := m.Validate(); err != nil {
			t.Fatalf("manifest.Validate: %v", err)
		}
		return m
	}

	ob1 := runtimecontract.RuntimeSemanticProofObligation{
		CoverageWorkItemID: cwi1, DeclarationRef: decl1, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		DeclarationAcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ValidationProofRequirement: &req1,
	}
	ob2 := runtimecontract.RuntimeSemanticProofObligation{
		CoverageWorkItemID: cwi2, DeclarationRef: decl2, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
		DeclarationAcceptedStepKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, ValidationProofRequirement: &req2,
	}

	makeTerminalHistoryGen := func(item runtimecontract.RuntimeCoverageItem, ob runtimecontract.RuntimeSemanticProofObligation, rev uint64) runtimecontract.RuntimeSemanticPlanningGeneration {
		m := makeManifest([]runtimecontract.RuntimeCoverageItem{item}, []runtimecontract.RuntimeSemanticProofObligation{ob})
		doc := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion:         runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:          m.Hash,
			DefinitionSeedHash:    m.DefinitionSeedHash,
			PlanStep:              runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder:         []common.CoverageWorkItemID{item.ID},
			ImplementationPurpose: runtimecontract.RuntimeImplementationWorkPurposeTerminal,
		}
		return runtimecontract.RuntimeSemanticPlanningGeneration{
			RetiredAtStateRevision: rev,
			Reason:                 runtimecontract.RuntimeSemanticPlanningRetirementCWIReopened,
			Snapshot: runtimecontract.RuntimeSemanticPlanningLedger{
				SchemaVersion:         runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
				Phase:                 runtimecontract.RuntimeSemanticPlanningOrderAccepted,
				DefinitionSeedHash:    m.DefinitionSeedHash,
				Manifest:              &m,
				StablePrefixHash:      "prefix-" + string(item.ID),
				LogicalRequestID:      "order-" + string(item.ID),
				CoverageOrderDocument: &doc,
				Document:              &doc,
				DocumentHash:          runtimecontract.StableRuntimeSemanticPlanDocumentHash(doc),
				PendingCoverageIDs:    []common.CoverageWorkItemID{item.ID},
			},
		}
	}

	// Wave 0 history: two separate terminal_proof generations (cwi-1 older, cwi-2 newer).
	history := []runtimecontract.RuntimeSemanticPlanningGeneration{
		makeTerminalHistoryGen(items[0], ob1, 10),
		makeTerminalHistoryGen(items[1], ob2, 20),
	}

	// Wave 1 simultaneous reopen of both CWIs.
	wave1Facts := runtimecontract.RuntimeFacts{
		WorkspaceID: "ws-w1", RunID: "run-w1",
		Focus: runtimecontract.CoverageFocus{
			ID: "focus-wave-1", SliceID: "slice-wave-1",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi1, cwi2},
		},
		Coverage: []runtimecontract.RuntimeCoverageItemFact{
			{
				ID: cwi1, State: runtimecontract.RuntimeCoverageItemStateOpen,
				CWIConvergenceState:    runtimecontract.RuntimeCWIConvergenceStateReopened,
				ReopenedByEvidenceRefs: []string{"obs-w1"},
				ReopenLineage: []runtimecontract.RuntimeCWIReopenLineage{{
					PreviousBindingRef: runtimecontract.RuntimeCWIBindingRef{FocusID: "f1", BindingID: "b1", BindingHash: "h1", SemanticManifestHash: "m1"},
					TriggerRef:         "obs-w1", Reason: "owner dependency observation no longer matches original evidence applicability",
				}},
			},
			{
				ID: cwi2, State: runtimecontract.RuntimeCoverageItemStateOpen,
				CWIConvergenceState:    runtimecontract.RuntimeCWIConvergenceStateReopened,
				ReopenedByEvidenceRefs: []string{"obs-w1"},
				ReopenLineage: []runtimecontract.RuntimeCWIReopenLineage{{
					PreviousBindingRef: runtimecontract.RuntimeCWIBindingRef{FocusID: "f2", BindingID: "b2", BindingHash: "h2", SemanticManifestHash: "m2"},
					TriggerRef:         "obs-w1", Reason: "owner dependency observation no longer matches original evidence applicability",
				}},
			},
		},
	}

	wave1Manifest := makeManifest(items, []runtimecontract.RuntimeSemanticProofObligation{ob1, ob2})
	orderDoc, compiledOrder, ok := runtimecontract.CompileRuntimeRetainedCoverageOrderWithCarryover(wave1Manifest, history, wave1Facts.Coverage)
	if !ok || compiledOrder == nil {
		t.Fatal("expected Wave 1 multi-CWI terminal_proof history to compile retained coverage_order with 0 LLM calls")
	}
	if compiledOrder.Rule != "retained_composed_ordinary_order" {
		t.Fatalf("compiledOrder.Rule = %q, want retained_composed_ordinary_order", compiledOrder.Rule)
	}
	if err := compiledOrder.Validate(&wave1Manifest, &orderDoc); err != nil {
		t.Fatalf("compiledOrder.Validate: %v", err)
	}
	if err := runtimecontract.ValidateCompiledOrderProvenanceWithManifest(compiledOrder, &wave1Manifest, history); err != nil {
		t.Fatalf("ValidateCompiledOrderProvenanceWithManifest: %v", err)
	}

	// Step through both pending Wave 1 CWIs: each must compile as a deterministic singleton proof batch with 0 LLM calls.
	pending := slices.Clone(orderDoc.CoverageOrder)
	for seq := 0; len(pending) > 0; seq++ {
		active := SemanticPlanActiveCoverageIDsForDrive(wave1Facts, orderDoc, pending)
		if len(active) != 1 {
			t.Fatalf("seq %d: expected singleton deferred-revalidation active slice, got %v", seq, active)
		}
		batch, err := semanticplan.CompileFocusBatch(wave1Manifest, orderDoc, seq, "proof-req-"+string(active[0]), active, pending, 4)
		if err != nil {
			t.Fatalf("seq %d: CompileFocusBatch: %v", seq, err)
		}
		if len(batch.CoverageWorkItemIDs) != 1 || batch.CoverageWorkItemIDs[0] != active[0] {
			t.Fatalf("seq %d: unexpected batch items %v, want [%s]", seq, batch.CoverageWorkItemIDs, active[0])
		}
		doc, compiledBatch, ok := runtimecontract.CompileRuntimeSingletonProofBatchWithHistoryAndCarryover(wave1Manifest, batch, history, wave1Facts.Coverage)
		if !ok || compiledBatch == nil {
			t.Fatalf("seq %d: expected deterministic singleton proof batch for %s with 0 LLM calls", seq, active[0])
		}
		if err := compiledBatch.ValidateWithHistory(&wave1Manifest, &batch, &doc, history); err != nil {
			t.Fatalf("seq %d: compiledBatch.ValidateWithHistory: %v", seq, err)
		}
		pending = slices.Clone(batch.PendingCoverageWorkItemIDs)
	}

	// Clean forward (non-deferred) CWIs in the same slice that are zero-LLM
	// singleton-compilable must NOT be packed together (which would defeat
	// CompileRuntimeSingletonProofBatchWithHistoryAndCarryover).
	cleanFacts := runtimecontract.RuntimeFacts{
		Focus: runtimecontract.CoverageFocus{
			ID:                  "focus-clean-singletons",
			SliceID:             "slice-wave-1",
			CoverageWorkItemIDs: []common.CoverageWorkItemID{cwi1},
		},
		Coverage: []runtimecontract.RuntimeCoverageItemFact{
			{ID: cwi1, SliceID: "slice-wave-1", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStatePlanning},
			{ID: cwi2, SliceID: "slice-wave-1", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStatePlanning},
		},
	}
	if got := SemanticPlanBatchCoverageIDsForDrive(cleanFacts, wave1Manifest, orderDoc, orderDoc.CoverageOrder, history, 4); !slices.Equal(got, []common.CoverageWorkItemID{cwi1}) {
		t.Fatalf("clean zero-LLM singleton-compilable items were unexpectedly packed: got %v, want [%s]", got, cwi1)
	}
}
