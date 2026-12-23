package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/semanticplan"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestSemanticClosurePreservesSealedFocusAcrossUnrelatedReopenAndRetiresDeferredReopenedOnAdvance(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}

	facts := controllerFacts()
	sliceSecond := runtimecontract.RuntimeAcceptanceSlice{
		ID:                  "slice-second",
		Title:               "second slice",
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-2", "cwi-3"},
	}
	secondCWI := runtimecontract.RuntimeCoverageItemFact{
		ID:          "cwi-2",
		SliceID:     sliceSecond.ID,
		SourceScope: "dodItem",
		SourceID:    "dod-2",
		TargetText:  "deliver second",
		State:       runtimecontract.RuntimeCoverageItemStateOpen,
	}
	thirdCWI := runtimecontract.RuntimeCoverageItemFact{
		ID:          "cwi-3",
		SliceID:     sliceSecond.ID,
		SourceScope: "dodItem",
		SourceID:    "dod-3",
		TargetText:  "deliver third",
		State:       runtimecontract.RuntimeCoverageItemStateOpen,
	}
	facts.Slices = append(facts.Slices, sliceSecond)
	facts.Coverage = append(facts.Coverage, secondCWI, thirdCWI)
	facts.RemainingFocuses = []runtimecontract.CoverageFocus{
		{
			ID:                    "focus-2",
			SliceID:               sliceSecond.ID,
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{secondCWI.ID},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			AcceptedStepKinds:     []string{runtimecontract.StepKindFileWrite},
			TargetRefs:            []string{"target.txt"},
		},
		{
			ID:                    "focus-3",
			SliceID:               sliceSecond.ID,
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{thirdCWI.ID},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			AcceptedStepKinds:     []string{runtimecontract.StepKindFileWrite},
			TargetRefs:            []string{"target.txt"},
		},
	}
	facts.DefinitionSeed.CoverageItems = append(
		facts.DefinitionSeed.CoverageItems,
		runtimecontract.RuntimeCoverageItem{ID: secondCWI.ID, SliceID: secondCWI.SliceID, SourceScope: secondCWI.SourceScope, SourceID: secondCWI.SourceID, TargetText: secondCWI.TargetText},
		runtimecontract.RuntimeCoverageItem{ID: thirdCWI.ID, SliceID: thirdCWI.SliceID, SourceScope: thirdCWI.SourceScope, SourceID: thirdCWI.SourceID, TargetText: thirdCWI.TargetText},
	)
	facts.DefinitionSeed.Slices = facts.Slices
	facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(facts.DefinitionSeed)

	catalog, prerequisite, observation := semanticPlanningCatalogFixture()
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	facts.DefinitionFocuses = runtimeTestDefinitionFocuses(facts)
	facts.ConvergencePolicy.MaxCandidateContextItems = 1

	aggregate, err := controller.initialize(ctx, facts, controllerDefinition(), nil)
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}

	buildProposalAndFeasibility := func(manifest runtimecontract.RuntimeSemanticPlanManifest, cwiID common.CoverageWorkItemID) (runtimecontract.RuntimeSemanticProofProposal, runtimecontract.RuntimeSemanticProofFeasibility) {
		proposal := runtimecontract.RuntimeSemanticProofProposal{
			CoverageWorkItemID:    cwiID,
			OwnerModuleID:         runtimecontract.RuntimeModuleFile,
			OperationKind:         runtimecontract.StepKindFileWrite,
			Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"}},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
			DeclarationRef:        runtimeTestSemanticDeclarationRef(manifest, cwiID),
		}
		feasibility := runtimecontract.RuntimeSemanticProofFeasibility{
			SchemaVersion:      runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent,
			ManifestHash:       manifest.Hash,
			DefinitionSeedHash: manifest.DefinitionSeedHash,
			CoverageWorkItemID: proposal.CoverageWorkItemID,
			ProposalHash:       runtimecontract.StableRuntimeSemanticProofProposalHash(proposal),
			OwnerModuleID:      proposal.OwnerModuleID,
			CatalogSnapshotID:  catalog.SnapshotID,
			Status:             runtimecontract.RuntimeSemanticFeasibilityFeasible,
			ObservedRevision:   catalog.ObservedRevision,
			TargetRefs:         proposal.Target.ExactTargetRefs,
		}
		return proposal, feasibility
	}

	// Generation 1: seal and settle slice 1 (firstCWIID), advancing focus to slice-second (cwi-2).
	m1, err := CompileRuntimeSemanticManifest(aggregate)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(gen1): %v", err)
	}
	firstCWIID := m1.CoverageItems[0].ID
	p1, f1 := buildProposalAndFeasibility(m1, firstCWIID)
	o1 := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion:      runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       m1.Hash,
		DefinitionSeedHash: m1.DefinitionSeedHash,
		PlanStep:           runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      runtimeSemanticPlanningFrontier(aggregate.Facts),
	}
	aggregate = sealFirstTwoItemSemanticBatch(t, controller, aggregate, m1, o1, []runtimecontract.RuntimeSemanticProofProposal{p1}, []runtimecontract.RuntimeSemanticProofFeasibility{f1})
	if err := runtimeTestAdvanceSemanticFocus(t, repository, &aggregate); err != nil {
		t.Fatalf("advance past %s: %v", firstCWIID, err)
	}
	if len(aggregate.Facts.Focus.CoverageWorkItemIDs) != 1 || aggregate.Facts.Focus.CoverageWorkItemIDs[0] != secondCWI.ID {
		t.Fatalf("focus after %s = %v, want [%s]", firstCWIID, aggregate.Facts.Focus.CoverageWorkItemIDs, secondCWI.ID)
	}

	// Generation 2: seal cwi-2 while keeping cwi-3 in PendingCoverageIDs.
	m2, err := CompileRuntimeSemanticManifest(aggregate)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(gen2): %v", err)
	}
	if len(m2.CoverageItems) != 2 || m2.CoverageItems[0].ID != secondCWI.ID || m2.CoverageItems[1].ID != thirdCWI.ID {
		t.Fatalf("gen2 manifest items = %+v, want [cwi-2 cwi-3]", m2.CoverageItems)
	}
	p2, f2 := buildProposalAndFeasibility(m2, secondCWI.ID)
	o2 := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion:      runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       m2.Hash,
		DefinitionSeedHash: m2.DefinitionSeedHash,
		PlanStep:           runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      runtimeSemanticPlanningFrontier(aggregate.Facts),
	}
	aggregate = sealFirstTwoItemSemanticBatch(t, controller, aggregate, m2, o2, []runtimecontract.RuntimeSemanticProofProposal{p2}, []runtimecontract.RuntimeSemanticProofFeasibility{f2})
	preReopenBindingSetHash := aggregate.SemanticPlanning.SealedBindingSetHash
	if aggregate.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningSealed ||
		len(aggregate.SemanticPlanning.PendingCoverageIDs) != 1 ||
		aggregate.SemanticPlanning.PendingCoverageIDs[0] != thirdCWI.ID {
		t.Fatalf("unexpected sealed gen2 ledger: %+v", aggregate.SemanticPlanning)
	}

	// Reopen the unrelated already-settled firstCWIID: ReconciliationContract shrinks,
	// contracting BindingSetHash while SealedBindingSetHash stays immutable.
	reopened, err := applyRuntimeCWIReopen(&aggregate, []runtimeCWIReopenTrigger{{
		CoverageWorkItemID: firstCWIID,
		TriggerRef:         "receipt-unrelated-reopen",
		Reason:             "validation_dependencies_changed",
	}})
	if err != nil || len(reopened) != 1 || reopened[0] != firstCWIID {
		t.Fatalf("applyRuntimeCWIReopen = %v err=%v", reopened, err)
	}
	if aggregate.Facts.ReconciliationContract.BindingSetHash == preReopenBindingSetHash {
		t.Fatalf("expected BindingSetHash to contract after unrelated reopen")
	}

	// Unrelated deferred reopen must preserve the active sealed generation for cwi-2.
	if err := retireSemanticPlanningForCurrentReopenedCWIs(&aggregate); err != nil {
		t.Fatalf("retireSemanticPlanningForCurrentReopenedCWIs: %v", err)
	}
	if aggregate.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningSealed {
		t.Fatalf("unrelated reopen retired active sealed generation: phase=%s", aggregate.SemanticPlanning.Phase)
	}

	// Persist the reopened aggregate cleanly to the repository.
	expectedRev := aggregate.StateRevision
	aggregate.StateRevision++
	if err := repository.Save(ctx, aggregate, expectedRev); err != nil {
		t.Fatalf("repository.Save after unrelated reopen: %v", err)
	}

	// R1 (sealSemanticContract replay): idempotent seal replay must still succeed
	// even though BindingSetHash contracted below SealedBindingSetHash.
	replayResult, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind:      RuntimeInternalEventSemanticContractSealed,
		Scope:     RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{},
	})
	if err != nil {
		t.Fatalf("sealSemanticContract idempotent replay failed after unrelated reopen: %v", err)
	}
	aggregate = replayResult.Aggregate

	// Build a completed-frontier-with-non-empty-PendingCoverageIDs snapshot so we
	// test both the negative FrontierCompleted guard and R2's CWIReopened routing
	// while PendingCoverageIDs=[cwi-3] is non-empty.
	blocked := aggregate.CloneRaw()
	thirdRef := runtimecontract.RuntimeCWIBindingRef{
		BindingID:            "binding-cwi-3",
		BindingHash:          "binding-hash-cwi-3",
		FocusID:              "focus-3",
		SemanticManifestHash: m2.Hash,
	}
	for i := range blocked.Facts.Coverage {
		switch blocked.Facts.Coverage[i].ID {
		case secondCWI.ID:
			blocked.Facts.Coverage[i].State = runtimecontract.RuntimeCoverageItemStateSatisfied
			blocked.Facts.Coverage[i].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
		case thirdCWI.ID:
			blocked.Facts.Coverage[i].State = runtimecontract.RuntimeCoverageItemStateSatisfied
			blocked.Facts.Coverage[i].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
			blocked.Facts.Coverage[i].FocusID = thirdRef.FocusID
			blocked.Facts.Coverage[i].CurrentBindingRef = &thirdRef
			blocked.Facts.Coverage[i].BindingLineage = []runtimecontract.RuntimeCWIBindingRef{thirdRef}
		}
	}
	blocked.Facts.Focus = blocked.Facts.RemainingFocuses[len(blocked.Facts.RemainingFocuses)-1]
	blocked.Facts.RemainingFocuses = nil
	if err := retireSemanticPlanningGenerationForEligibilityChange(&blocked, []common.CoverageWorkItemID{firstCWIID}); !errors.Is(err, common.ErrConflict) || !strings.Contains(err.Error(), "semantic frontier retirement requires an empty pending frontier") {
		t.Fatalf("retireSemanticPlanningGenerationForEligibilityChange with non-empty PendingCoverageIDs = %v, want empty pending frontier conflict", err)
	}

	reopenAdvance := blocked.CloneRaw()
	reopenAdvanceHistoryBefore := len(reopenAdvance.SemanticPlanning.History)
	if err := prepareSemanticPlanningForAdvancedFocus(&reopenAdvance); err != nil {
		t.Fatalf("prepareSemanticPlanningForAdvancedFocus with non-empty pending frontier and deferred reopen failed: %v", err)
	}
	if reopenAdvance.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired {
		t.Fatalf("reopenAdvance phase = %s, want required", reopenAdvance.SemanticPlanning.Phase)
	}
	if len(reopenAdvance.SemanticPlanning.History) != reopenAdvanceHistoryBefore+1 ||
		reopenAdvance.SemanticPlanning.History[reopenAdvanceHistoryBefore].Reason != runtimecontract.RuntimeSemanticPlanningRetirementCWIReopened {
		t.Fatalf("reopenAdvance.History = %+v, want cwi_reopened retirement", reopenAdvance.SemanticPlanning.History)
	}
	if err := reopenAdvance.SemanticPlanning.Validate(); err != nil {
		t.Fatalf("reopenAdvance.SemanticPlanning.Validate() failed: %v", err)
	}

	// Real end-to-end R1 + R2 path:
	// 1. Settle cwi-2 via real EvaluateRuntimeCompleteAdmission under contracted BindingSetHash.
	//    Focus advances to cwi-3 inside the same generation (OrderAccepted).
	if err := runtimeTestAdvanceSemanticFocus(t, repository, &aggregate); err != nil {
		t.Fatalf("runtimeTestAdvanceSemanticFocus(cwi-2) across unrelated reopen failed: %v", err)
	}
	if len(aggregate.Facts.Focus.CoverageWorkItemIDs) != 1 || aggregate.Facts.Focus.CoverageWorkItemIDs[0] != thirdCWI.ID {
		t.Fatalf("focus after cwi-2 = %v, want [%s]", aggregate.Facts.Focus.CoverageWorkItemIDs, thirdCWI.ID)
	}
	if aggregate.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningOrderAccepted {
		t.Fatalf("expected OrderAccepted continuing to cwi-3, got %s", aggregate.SemanticPlanning.Phase)
	}

	// 2. Seal batch 2 (cwi-3) inside generation 2 and settle cwi-3 via real advance.
	batch2, err := semanticplan.CompileFocusBatch(
		m2,
		*aggregate.SemanticPlanning.CoverageOrderDocument,
		aggregate.SemanticPlanning.NextBatchSequence,
		"settled-cwi-batch-2-request",
		aggregate.Facts.Focus.CoverageWorkItemIDs,
		aggregate.SemanticPlanning.PendingCoverageIDs,
		1,
	)
	if err != nil {
		t.Fatalf("CompileFocusBatch(batch2): %v", err)
	}
	aggregate, err = controller.compileSemanticPlanBatch(ctx, aggregate.Facts.WorkspaceID, aggregate.Facts.RunID, batch2)
	if err != nil {
		t.Fatalf("compileSemanticPlanBatch(batch2): %v", err)
	}
	p3, f3 := buildProposalAndFeasibility(m2, thirdCWI.ID)
	doc2 := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion:            runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:             m2.Hash,
		DefinitionSeedHash:       m2.DefinitionSeedHash,
		PlanStep:                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
		BatchID:                  batch2.BatchID,
		BatchSequence:            batch2.Sequence,
		BatchCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), batch2.CoverageWorkItemIDs...),
		Proposals:                []runtimecontract.RuntimeSemanticProofProposal{p3},
	}
	apply := func(event RuntimeInternalEvent) {
		event.Scope = RuntimeInternalEventScope{WorkspaceID: aggregate.Facts.WorkspaceID, RunID: aggregate.Facts.RunID}
		res, applyErr := controller.ApplyInternalEvent(ctx, event)
		if applyErr != nil {
			t.Fatalf("apply %s (batch2): %v", event.Kind, applyErr)
		}
		aggregate = res.Aggregate
	}
	apply(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticPlanEvaluated, Transaction: &RuntimeInternalTransactionPayload{SemanticDocument: &doc2, LogicalRequestID: batch2.RequestLogicalID}})
	apply(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticFeasibilityRequired, Authority: &RuntimeInternalAuthorityPayload{}})
	apply(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticFeasibilityObserved, Authority: &RuntimeInternalAuthorityPayload{SemanticBatchID: aggregate.SemanticPlanning.FeasibilityBatchID, SemanticFeasibilities: []runtimecontract.RuntimeSemanticProofFeasibility{f3}}})
	apply(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticContractSealed, Authority: &RuntimeInternalAuthorityPayload{}})

	historyBeforeAdvance := len(aggregate.SemanticPlanning.History)
	if err := runtimeTestAdvanceSemanticFocus(t, repository, &aggregate); err != nil {
		t.Fatalf("runtimeTestAdvanceSemanticFocus(cwi-3) across unrelated reopen failed: %v", err)
	}
	if aggregate.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired {
		t.Fatalf("expected SemanticPlanning phase required after final slice advance, got %s", aggregate.SemanticPlanning.Phase)
	}
	if len(aggregate.SemanticPlanning.History) != historyBeforeAdvance+1 ||
		aggregate.SemanticPlanning.History[historyBeforeAdvance].Reason != runtimecontract.RuntimeSemanticPlanningRetirementCWIReopened {
		t.Fatalf("SemanticPlanning.History = %+v, want final cwi_reopened retirement", aggregate.SemanticPlanning.History)
	}
	if len(aggregate.Facts.Focus.CoverageWorkItemIDs) != 1 || aggregate.Facts.Focus.CoverageWorkItemIDs[0] != firstCWIID {
		t.Fatalf("focus after slice-second = %v, want deferred reopened [%s]", aggregate.Facts.Focus.CoverageWorkItemIDs, firstCWIID)
	}
	if _, err := AdmitRuntimeOwnerStateRecord(RuntimeStateRecordFromAggregate(aggregate)); err != nil {
		t.Fatalf("AdmitRuntimeOwnerStateRecord failed after advance: %v", err)
	}
	if err := aggregate.Validate(); err != nil {
		t.Fatalf("aggregate.Validate() failed after advance: %v", err)
	}
}
