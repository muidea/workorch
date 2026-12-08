package runtime

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestSemanticFrontierKeepsCurrentRequestGroupAndOriginalObligations(t *testing.T) {
	_, _, same, manifest, _, _, _ := newTwoItemSemanticBatchFixture(t)
	if len(manifest.CoverageItems) != 2 {
		t.Fatal("complete current request group was mechanically split")
	}
	_, _, split, scoped, _, _, _ := newTwoItemSemanticBatchFixture(t, true)
	before, _ := json.Marshal(split)
	if len(scoped.CoverageItems) != 1 || scoped.CoverageItems[0].ID != split.Facts.Focus.CoverageWorkItemIDs[0] {
		t.Fatal("unrelated ready slice entered the current request")
	}
	all, err := rc.CompileRuntimeSemanticPlanManifestForCoverage(split.Facts.WorkspaceID, split.Facts.RunID, split.Definition, split.Facts.DefinitionSeed, split.Facts.DefinitionFocuses, split.Facts.Activation.ExecutionContract, split.Facts.Resources.OperationAdmissibilities, rc.RuntimeCWIsEligibleForPlanning(split.Facts))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(scoped.ProofObligations[0], all.ProofObligations[0]) || len(split.Facts.Coverage) != 2 || len(split.Facts.RemainingFocuses) != 1 {
		t.Fatal("scope selection removed original obligations or deferred work")
	}
	after, _ := json.Marshal(split)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("compiler changed owner facts")
	}
	// The focus remains the sole selected task. A partially ready/malformed
	// member set cannot certify a smaller task by silently dropping members.
	same.Facts.Focus.CoverageWorkItemIDs = append(same.Facts.Focus.CoverageWorkItemIDs, "missing")
	if !reflect.DeepEqual(runtimeSemanticPlanningFrontier(same.Facts), rc.RuntimeCWIsEligibleForPlanning(same.Facts)) {
		t.Fatal("incomplete focus was silently split")
	}
	duplicate := split.Facts
	duplicate.Focus.CoverageWorkItemIDs = []common.CoverageWorkItemID{scoped.CoverageItems[0].ID, scoped.CoverageItems[0].ID}
	if !reflect.DeepEqual(runtimeSemanticPlanningFrontier(duplicate), rc.RuntimeCWIsEligibleForPlanning(duplicate)) {
		t.Fatal("duplicate focus narrowed authority")
	}
}

func TestSemanticFrontierCompletionAdvancesIndependentSliceAndSurvivesReload(t *testing.T) {
	c, repo, a, m, order, proposals, feasibilities := newTwoItemSemanticBatchFixture(t, true)
	a = sealFirstTwoItemSemanticBatch(t, c, a, m, order, proposals[:1], feasibilities[:1])
	second := a.Facts.Coverage[1].ID
	if len(runtimeSemanticCompletedFrontierRefs(a)) != 0 || len(runtimeOrdinarySemanticEligibleClosure(a.Facts, m, []common.CoverageWorkItemID{second})) != 0 {
		t.Fatal("bound unfinished frontier lost its fence")
	}
	blocked := a.CloneRaw()
	if err := retireSemanticPlanningGenerationForEligibilityChange(&blocked, []common.CoverageWorkItemID{second}); err == nil || len(blocked.SemanticPlanning.History) != 0 {
		t.Fatal("unfinished frontier retired without completion lineage")
	}
	if err := runtimeTestAdvanceSemanticFocus(t, repo, &a); err != nil {
		t.Fatal(err)
	}
	if a.Facts.Focus.CoverageWorkItemIDs[0] != second || a.SemanticPlanning.Phase != rc.RuntimeSemanticPlanningRequired {
		t.Fatal("independent slice did not enter the next ordinary generation")
	}
	history := a.SemanticPlanning.History
	if len(history) != 1 || history[0].Reason != rc.RuntimeSemanticPlanningRetirementFrontierCompleted || len(history[0].ClosureChangeTriggerRefs) != 1 || !reflect.DeepEqual(history[0].ChangedCoverageIDs, []common.CoverageWorkItemID{second}) {
		t.Fatalf("completion provenance missing: %+v", history)
	}
	invalid := history[0].Clone()
	invalid.Snapshot.Phase = rc.RuntimeSemanticPlanningOrderAccepted
	if invalid.Validate() == nil {
		t.Fatal("frontier retirement accepted a partial generation")
	}
	invalid = history[0].Clone()
	invalid.ClosureChangeTriggerRefs = nil
	if invalid.Validate() == nil {
		t.Fatal("frontier retirement lost its completion bindings")
	}
	if a.Facts.Coverage[1].State != rc.RuntimeCoverageItemStateOpen || a.ActiveDispatch != nil || len(a.Facts.Focus.CoverageEvidenceBindings) != 0 {
		t.Fatal("frontier transition fabricated proof credit")
	}
	// A fresh controller must reconstruct the same current contract from the
	// persisted owner, without retaining a compiler result or old dispatch.
	fresh, err := NewRuntimeController(repo)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := fresh.Load(context.Background(), a.Facts.WorkspaceID, a.Facts.RunID)
	if err != nil {
		t.Fatal(err)
	}
	next, err := CompileRuntimeSemanticManifest(reloaded)
	if err != nil || len(next.CoverageItems) != 1 || next.CoverageItems[0].ID != second {
		t.Fatal("reload changed next frontier", err)
	}
	if err := validateSemanticManifestIdentity(reloaded, m); err == nil {
		t.Fatal("stale prior-frontier manifest admitted")
	}
	if err := retireSemanticPlanningGenerationForEligibilityChange(&reloaded, []common.CoverageWorkItemID{second}); err != nil || len(reloaded.SemanticPlanning.History) != 1 {
		t.Fatal("duplicate retirement changed history", err)
	}
}

func TestSemanticFrontierIsolatesDeferredReopenedFromForwardSliceAndRetainedOrder(t *testing.T) {
	settledBinding := rc.RuntimeCWIBindingRef{
		BindingID:            "binding-001",
		BindingHash:          "hash-001",
		FocusID:              "semantic-focus-001",
		SemanticManifestHash: "manifest-prior",
	}
	catalog, prerequisite, observation := semanticPlanningCatalogFixture()

	facts := controllerFacts()
	slice1ID := facts.Slices[0].ID
	slice2ID := "slice-2"
	facts.DefinitionSeed.CoverageItems = []rc.RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: slice1ID, SourceScope: "dodItem", SourceID: "dod-001", TargetText: "first", Order: 1},
		{ID: "cwi-002", SliceID: slice1ID, SourceScope: "dodItem", SourceID: "dod-002", TargetText: "second", Order: 2},
		{ID: "cwi-003", SliceID: slice1ID, SourceScope: "dodItem", SourceID: "dod-003", TargetText: "third", Order: 3},
		{ID: "cwi-004", SliceID: slice2ID, SourceScope: "dodItem", SourceID: "dod-004", TargetText: "fourth", Order: 4},
	}
	facts.Slices = []rc.RuntimeAcceptanceSlice{
		{ID: slice1ID, Title: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001", "cwi-002", "cwi-003"}},
		{ID: slice2ID, Title: "slice-2", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-004"}},
	}
	facts.DefinitionSeed.Slices = facts.Slices
	facts.DefinitionSeed.Hash = rc.StableRuntimeDefinitionSeedHash(facts.DefinitionSeed)
	facts.Coverage = []rc.RuntimeCoverageItemFact{
		{
			ID:                     "cwi-001",
			SliceID:                slice1ID,
			SourceScope:            "dodItem",
			SourceID:               "dod-001",
			TargetText:             "first",
			State:                  rc.RuntimeCoverageItemStateOpen,
			CWIConvergenceState:    rc.RuntimeCWIConvergenceStateReopened,
			FocusID:                "semantic-pending/cwi-001",
			BindingLineage:         []rc.RuntimeCWIBindingRef{settledBinding},
			ReopenedByEvidenceRefs: []string{"obs-stale-001"},
			ReopenLineage: []rc.RuntimeCWIReopenLineage{{
				PreviousBindingRef: settledBinding,
				TriggerRef:         "obs-stale-001",
				Reason:             "owner dependency observation no longer matches original evidence applicability",
			}},
		},
		{
			ID:                  "cwi-002",
			SliceID:             slice1ID,
			SourceScope:         "dodItem",
			SourceID:            "dod-002",
			TargetText:          "second",
			State:               rc.RuntimeCoverageItemStateOpen,
			CWIConvergenceState: rc.RuntimeCWIConvergenceStateReopened,
			FocusID:             "semantic-pending/cwi-002",
			BindingLineage:      []rc.RuntimeCWIBindingRef{settledBinding},
			// Active-focus owner-fact acquisition rebinding stays in the forward frontier.
			ReopenLineage: []rc.RuntimeCWIReopenLineage{{
				PreviousBindingRef: settledBinding,
				TriggerRef:         "dispatch-assess-002",
				Reason:             "assessment_owner_fact_acquisition_settled",
			}},
		},
		{
			ID:                  "cwi-003",
			SliceID:             slice1ID,
			SourceScope:         "dodItem",
			SourceID:            "dod-003",
			TargetText:          "third",
			State:               rc.RuntimeCoverageItemStateOpen,
			CWIConvergenceState: rc.RuntimeCWIConvergenceStatePlanning,
			FocusID:             "semantic-pending/cwi-003",
		},
		{
			ID:                  "cwi-004",
			SliceID:             slice2ID,
			SourceScope:         "dodItem",
			SourceID:            "dod-004",
			TargetText:          "fourth",
			State:               rc.RuntimeCoverageItemStateOpen,
			CWIConvergenceState: rc.RuntimeCWIConvergenceStateUnbound,
			FocusID:             "focus-004",
		},
	}
	facts.Focus = rc.CoverageFocus{
		ID:                    "semantic-pending/cwi-002",
		SliceID:               slice1ID,
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-002"},
		RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange},
		AcceptedStepKinds:     []string{rc.StepKindFileWrite},
		TargetRefs:            []string{"target.txt"},
	}
	facts.RemainingFocuses = []rc.CoverageFocus{
		{ID: "semantic-pending/cwi-003", SliceID: slice1ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-003"}, RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
		{ID: "focus-004", SliceID: slice2ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-004"}, RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
		{ID: "semantic-pending/cwi-001", SliceID: slice1ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
	}
	facts.CompletedFocuses = nil
	facts.CWILedgerSchemaVersion = rc.RuntimeCWILedgerSchemaCurrent
	facts.Activation.ExecutionContract.OperationContractRevision = rc.RuntimeOperationContractRevision()
	facts.Resources.OperationAdmissibilities = []rc.RuntimeOperationAdmissibility{catalog}
	facts.Resources.PrerequisiteObservations = []rc.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = []rc.RuntimePrerequisite{prerequisite}
	facts.DefinitionFocuses = runtimeTestDefinitionFocuses(facts)

	// 1. Forward focus on cwi-002 excludes deferred reopened cwi-001 from slice-1 frontier.
	gotFrontier := runtimeSemanticPlanningFrontier(facts)
	wantForward := []common.CoverageWorkItemID{"cwi-002", "cwi-003"}
	if !reflect.DeepEqual(gotFrontier, wantForward) {
		t.Fatalf("forward frontier = %v, want %v", gotFrontier, wantForward)
	}

	// Active focus semantic rebinding (cwi-002 with RuntimeCWISemanticRebindingPending) pins
	// CompileRuntimeSemanticManifest to singleton ["cwi-002"] so it compiles deterministically
	// via CompileRuntimeSingletonCoverageOrder without being preempted by multi-CWI ordering.
	agg := RuntimeAggregate{Definition: controllerDefinition(), Facts: facts}
	rebindingManifest, err := CompileRuntimeSemanticManifest(agg)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(rebinding): %v", err)
	}
	if len(rebindingManifest.CoverageItems) != 1 || rebindingManifest.CoverageItems[0].ID != "cwi-002" {
		t.Fatalf("active rebinding manifest items = %+v, want singleton [cwi-002]", rebindingManifest.CoverageItems)
	}
	if _, ok := rc.CompileRuntimeSingletonCoverageOrder(rebindingManifest); !ok {
		t.Fatal("expected active rebinding singleton manifest to compile deterministically")
	}

	// For an ordinary forward focus without pending single-CWI rebinding (cwi-002 Planning),
	// CompileRuntimeSemanticManifest includes the forward slice closure ["cwi-002", "cwi-003"],
	// and CompileRuntimeRetainedCoverageOrder never pulls deferred cwi-001 back in even when
	// history contains prior slice order ["cwi-001", "cwi-002", "cwi-003"].
	forwardAgg := agg.CloneRaw()
	forwardAgg.Facts.Coverage[1].CWIConvergenceState = rc.RuntimeCWIConvergenceStatePlanning
	forwardAgg.Facts.Coverage[1].ReopenLineage = nil
	forwardManifest, err := CompileRuntimeSemanticManifest(forwardAgg)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(ordinary): %v", err)
	}
	priorFullManifest, err := rc.CompileRuntimeSemanticPlanManifestForCoverage(
		facts.WorkspaceID, facts.RunID, agg.Definition, facts.DefinitionSeed, facts.DefinitionFocuses,
		facts.Activation.ExecutionContract, facts.Resources.OperationAdmissibilities,
		[]common.CoverageWorkItemID{"cwi-001", "cwi-002", "cwi-003"},
	)
	if err != nil {
		t.Fatalf("priorFullManifest: %v", err)
	}
	priorOrderDoc := rc.RuntimeSemanticPlanDocument{
		SchemaVersion: rc.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:  priorFullManifest.Hash, DefinitionSeedHash: priorFullManifest.DefinitionSeedHash,
		PlanStep:      rc.RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder: []common.CoverageWorkItemID{"cwi-001", "cwi-002", "cwi-003"},
	}
	history := []rc.RuntimeSemanticPlanningGeneration{{
		RetiredAtStateRevision: 5,
		Reason:                 rc.RuntimeSemanticPlanningRetirementResourceInvalidated,
		Snapshot: rc.RuntimeSemanticPlanningLedger{
			SchemaVersion: rc.RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:         rc.RuntimeSemanticPlanningOrderAccepted,
			Manifest:      &priorFullManifest, CoverageOrderDocument: &priorOrderDoc, Document: &priorOrderDoc,
			DocumentHash: rc.StableRuntimeSemanticPlanDocumentHash(priorOrderDoc),
		},
	}}
	retainedDoc, _, retainedOK := rc.CompileRuntimeRetainedCoverageOrder(forwardManifest, history)
	if !retainedOK {
		t.Fatal("expected retained order for forward subset manifest")
	}
	if !reflect.DeepEqual(retainedDoc.CoverageOrder, wantForward) {
		t.Fatalf("retained order = %v, want %v (must not yank back cwi-001)", retainedDoc.CoverageOrder, wantForward)
	}

	b2 := rc.CoverageEvidenceBinding{
		ID: "b-002", FocusID: "semantic-focus-002", CoverageWorkItemID: "cwi-002",
		DefinitionRevision: facts.DefinitionRevision, TargetRefs: []string{"target.txt"}, DeclarationRef: "definition/dodItem/dod-002",
		Proofs: []rc.CoverageEvidenceProof{{EvidenceKind: rc.EvidenceKindStateChange, RequiredEffectScopes: []rc.RuntimeEffectScope{rc.RuntimeEffectWorkspaceDurable}, AllowedOperationKinds: []string{rc.StepKindFileWrite}}},
	}
	b2.Hash = rc.StableCoverageEvidenceBindingHash(b2)
	b3 := rc.CoverageEvidenceBinding{
		ID: "b-003", FocusID: "semantic-focus-003", CoverageWorkItemID: "cwi-003",
		DefinitionRevision: facts.DefinitionRevision, TargetRefs: []string{"target.txt"}, DeclarationRef: "definition/dodItem/dod-003",
		Proofs: []rc.CoverageEvidenceProof{{EvidenceKind: rc.EvidenceKindStateChange, RequiredEffectScopes: []rc.RuntimeEffectScope{rc.RuntimeEffectWorkspaceDurable}, AllowedOperationKinds: []string{rc.StepKindFileWrite}}},
	}
	b3.Hash = rc.StableCoverageEvidenceBindingHash(b3)

	// 2. When only forward slice-1 items (cwi-002, cwi-003) finish, deferred cwi-001 does NOT
	// cause slice-1 to loop; frontier completion advances to slice-2 (cwi-004) before cwi-001.
	advanceAgg := agg.CloneRaw()
	advanceAgg.Facts.RemainingFocuses = []rc.CoverageFocus{facts.RemainingFocuses[1], facts.RemainingFocuses[2]}
	advanceAgg.Facts.Coverage[1].State = rc.RuntimeCoverageItemStateSatisfied
	advanceAgg.Facts.Coverage[1].CWIConvergenceState = rc.RuntimeCWIConvergenceStateSettled
	advanceAgg.Facts.Coverage[1].FocusID = "semantic-focus-002"
	b2Ref := rc.RuntimeCWIBindingRefForCoverageBinding(b2, forwardManifest.Hash)
	advanceAgg.Facts.Coverage[1].CurrentBindingRef = &b2Ref
	advanceAgg.Facts.Coverage[1].BindingLineage = []rc.RuntimeCWIBindingRef{settledBinding, b2Ref}
	advanceAgg.Facts.CompletedFocuses = []rc.CoverageFocus{{
		ID: "semantic-focus-002", SliceID: slice1ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-002"},
		RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"},
		CoverageEvidenceBindings: []rc.CoverageEvidenceBinding{b2},
	}}
	// Set cwi-003 bound & satisfied so advanceRuntimeCWIFocusWithSemanticPlanning advances off slice-1.
	advanceAgg.Facts.Focus = rc.CoverageFocus{
		ID: "semantic-focus-003", SliceID: slice1ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-003"},
		RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"},
		CoverageEvidenceBindings: []rc.CoverageEvidenceBinding{b3},
	}
	advanceAgg.Facts.Coverage[2].State = rc.RuntimeCoverageItemStateSatisfied
	advanceAgg.Facts.Coverage[2].CWIConvergenceState = rc.RuntimeCWIConvergenceStateBound
	advanceAgg.Facts.Coverage[2].FocusID = "semantic-focus-003"
	b3Ref := rc.RuntimeCWIBindingRefForCoverageBinding(b3, forwardManifest.Hash)
	advanceAgg.Facts.Coverage[2].CurrentBindingRef = &b3Ref
	advanceAgg.Facts.Coverage[2].BindingLineage = []rc.RuntimeCWIBindingRef{b3Ref}
	reconcileContract, err := canonicalRuntimeCWIReconciliationContract(advanceAgg.Facts)
	if err != nil {
		t.Fatalf("canonicalRuntimeCWIReconciliationContract: %v", err)
	}
	advanceAgg.Facts.ReconciliationContract = reconcileContract
	advanceAgg.Facts.Evidence.Accepted = []rc.EvidenceFact{{ID: "ev-003", FocusID: "semantic-focus-003", Kind: rc.EvidenceKindStateChange, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-003"}, BindingRefs: []string{"b-003"}, TargetRefs: []string{"target.txt"}, OperationID: "op-3", Revision: "rev-3", Quality: common.EvidenceQualityValid}}
	advanceAgg.SemanticPlanning = rc.RuntimeSemanticPlanningLedger{
		SchemaVersion:      rc.RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:              rc.RuntimeSemanticPlanningRequired,
		DefinitionSeedHash: forwardManifest.DefinitionSeedHash,
	}
	if err := advanceRuntimeCWIFocusWithSemanticPlanning(&advanceAgg); err != nil {
		t.Fatalf("advanceRuntimeCWIFocusWithSemanticPlanning: %v", err)
	}
	if len(advanceAgg.Facts.Focus.CoverageWorkItemIDs) != 1 || advanceAgg.Facts.Focus.CoverageWorkItemIDs[0] != "cwi-004" {
		t.Fatalf("next focus = %v, want [cwi-004] (must finish forward slice-2 before deferred cwi-001)", advanceAgg.Facts.Focus.CoverageWorkItemIDs)
	}
	if gotClosure := runtimeOrdinarySemanticEligibleClosure(advanceAgg.Facts, forwardManifest, rc.RuntimeCWIsEligibleForPlanning(advanceAgg.Facts)); !reflect.DeepEqual(gotClosure, []common.CoverageWorkItemID{"cwi-004"}) {
		t.Fatalf("completed forward frontier ordinary closure = %v, want [cwi-004]", gotClosure)
	}

	// 3. During the final deferred sweep (focus on deferred cwi-001), slice-1 deferred items enter frontier;
	// and under active CWISuspensions, only the suspended predecessor is eligible/in frontier.
	deferredFacts := facts
	deferredFacts.Focus = facts.RemainingFocuses[2] // cwi-001
	deferredFacts.RemainingFocuses = facts.RemainingFocuses[:2]
	if got := runtimeSemanticPlanningFrontier(deferredFacts); !reflect.DeepEqual(got, []common.CoverageWorkItemID{"cwi-001"}) {
		t.Fatalf("deferred sweep frontier = %v, want [cwi-001]", got)
	}
	suspendedFacts := facts
	suspendedFacts.CWISuspensions = []rc.RuntimeCWISuspension{{
		ProtocolRef:               rc.RuntimeCWISuspensionV1,
		SuspendedAtStateRevision:  5,
		SuspendedEvidenceRevision: "ev-rev-5",
		FrozenFocus: rc.CoverageFocus{
			ID: "semantic-focus-cwi-004", SliceID: slice2ID,
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-004"},
		},
		FrozenBinding: rc.RuntimeCWIBindingRef{
			BindingID: "binding-004", BindingHash: "hash-004",
			FocusID: "semantic-focus-cwi-004", SemanticManifestHash: "manifest-4",
		},
		EffectEvidenceID: "ev-eff-4",
		Consumers: []rc.RuntimeCWISuspendedConsumer{{
			RecordedAtStateRevision: 5,
			PredecessorID:           "cwi-001",
			ReopenSource:            facts.Coverage[0].ReopenLineage[0],
		}},
	}}
	suspendedFacts.Focus = facts.RemainingFocuses[2] // cwi-001
	if got := runtimeSemanticPlanningFrontier(suspendedFacts); !reflect.DeepEqual(got, []common.CoverageWorkItemID{"cwi-001"}) {
		t.Fatalf("suspended frontier = %v, want [cwi-001]", got)
	}
}

func TestRetireSemanticPlanningForCurrentReopenedCWIsIgnoresUnrelatedDeferredReopens(t *testing.T) {
	c, _, base, m, order, proposals, feasibilities := newTwoItemSemanticBatchFixture(t, true)
	base = sealFirstTwoItemSemanticBatch(t, c, base, m, order, proposals[:1], feasibilities[:1])
	settledBinding := rc.RuntimeCWIBindingRef{
		BindingID:            "binding-prior",
		BindingHash:          "hash-prior",
		FocusID:              "focus-prior",
		SemanticManifestHash: "manifest-prior",
	}
	manifestID := m.CoverageItems[0].ID
	unrelatedReopened := rc.RuntimeCoverageItemFact{
		ID:                     "cwi-deferred-unrelated",
		SliceID:                base.Facts.Slices[0].ID,
		SourceScope:            "dodItem",
		SourceID:               "dod-unrelated",
		TargetText:             "unrelated",
		State:                  rc.RuntimeCoverageItemStateOpen,
		CWIConvergenceState:    rc.RuntimeCWIConvergenceStateReopened,
		FocusID:                "semantic-pending/cwi-deferred-unrelated",
		ReopenedByEvidenceRefs: []string{"obs-stale-unrelated"},
		ReopenLineage: []rc.RuntimeCWIReopenLineage{{
			PreviousBindingRef: settledBinding,
			TriggerRef:         "obs-stale-unrelated",
			Reason:             "owner dependency observation no longer matches original evidence applicability",
		}},
	}
	base.Facts.Coverage = append(base.Facts.Coverage, unrelatedReopened)
	base.Facts.RemainingFocuses = append(base.Facts.RemainingFocuses, rc.CoverageFocus{
		ID: "semantic-pending/cwi-deferred-unrelated", SliceID: unrelatedReopened.SliceID,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-deferred-unrelated"},
	})

	// 1. Unrelated deferred reopened CWI must NOT retire the active forward generation.
	ignored := base.CloneRaw()
	if err := retireSemanticPlanningForCurrentReopenedCWIs(&ignored); err != nil {
		t.Fatalf("retireSemanticPlanningForCurrentReopenedCWIs(unrelated): %v", err)
	}
	if ignored.SemanticPlanning.Phase != rc.RuntimeSemanticPlanningSealed || len(ignored.SemanticPlanning.History) != 0 {
		t.Fatalf("unrelated deferred reopen retired active generation: phase=%s history=%d", ignored.SemanticPlanning.Phase, len(ignored.SemanticPlanning.History))
	}

	// 2. Reopened declared prerequisite of a manifest item MUST retire the active generation.
	prereqReopened := base.CloneRaw()
	for i := range prereqReopened.Facts.Coverage {
		if prereqReopened.Facts.Coverage[i].ID == manifestID {
			prereqReopened.Facts.Coverage[i].PrerequisiteCoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-deferred-unrelated"}
		}
	}
	if err := retireSemanticPlanningForCurrentReopenedCWIs(&prereqReopened); err != nil {
		t.Fatalf("retireSemanticPlanningForCurrentReopenedCWIs(prereq): %v", err)
	}
	if prereqReopened.SemanticPlanning.Phase != rc.RuntimeSemanticPlanningRequired || len(prereqReopened.SemanticPlanning.History) != 1 {
		t.Fatalf("reopened manifest prerequisite failed to retire generation: phase=%s history=%d", prereqReopened.SemanticPlanning.Phase, len(prereqReopened.SemanticPlanning.History))
	}

	// 3. Reopened member inside the manifest itself MUST retire the active generation.
	memberReopened := base.CloneRaw()
	for i := range memberReopened.Facts.Coverage {
		if memberReopened.Facts.Coverage[i].ID == manifestID {
			memberReopened.Facts.Coverage[i].CWIConvergenceState = rc.RuntimeCWIConvergenceStateReopened
			memberReopened.Facts.Coverage[i].ReopenLineage = []rc.RuntimeCWIReopenLineage{{
				PreviousBindingRef: settledBinding,
				TriggerRef:         "obs-stale-member",
				Reason:             "owner dependency observation no longer matches original evidence applicability",
			}}
		}
	}
	if err := retireSemanticPlanningForCurrentReopenedCWIs(&memberReopened); err != nil {
		t.Fatalf("retireSemanticPlanningForCurrentReopenedCWIs(member): %v", err)
	}
	if memberReopened.SemanticPlanning.Phase != rc.RuntimeSemanticPlanningRequired || len(memberReopened.SemanticPlanning.History) != 1 {
		t.Fatalf("reopened manifest member failed to retire generation: phase=%s history=%d", memberReopened.SemanticPlanning.Phase, len(memberReopened.SemanticPlanning.History))
	}
}

func TestSemanticManifestAndFrontierOutputValidateWaveClosureAndReloadIdempotency(t *testing.T) {
	ctx := context.Background()
	catalog, prerequisite, observation := semanticPlanningCatalogFixture()
	settledBinding1 := rc.RuntimeCWIBindingRef{BindingID: "b-old-1", BindingHash: "h-old-1", FocusID: "f-old-1", SemanticManifestHash: "m-old-1"}
	settledBinding2 := rc.RuntimeCWIBindingRef{BindingID: "b-old-2", BindingHash: "h-old-2", FocusID: "f-old-2", SemanticManifestHash: "m-old-2"}

	facts := controllerFacts()
	slice1 := facts.Slices[0].ID
	facts.DefinitionSeed.CoverageItems = []rc.RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", Order: 1},
		{ID: "cwi-002", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", Order: 2},
		{ID: "cwi-003", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", Order: 3},
		{ID: "cwi-004", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-004", TargetText: "four", Order: 4},
	}
	facts.Slices = []rc.RuntimeAcceptanceSlice{{
		ID: slice1, Title: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001", "cwi-002", "cwi-003", "cwi-004"},
	}}
	facts.DefinitionSeed.Slices = facts.Slices
	facts.DefinitionSeed.Hash = rc.StableRuntimeDefinitionSeedHash(facts.DefinitionSeed)
	facts.Coverage = []rc.RuntimeCoverageItemFact{
		{
			ID: "cwi-001", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one",
			State: rc.RuntimeCoverageItemStateOpen, CWIConvergenceState: rc.RuntimeCWIConvergenceStatePlanning, FocusID: "semantic-pending/cwi-001",
		},
		{
			ID: "cwi-002", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two",
			State: rc.RuntimeCoverageItemStateOpen, CWIConvergenceState: rc.RuntimeCWIConvergenceStateUnbound, FocusID: "focus-002",
		},
		{
			ID: "cwi-003", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three",
			State: rc.RuntimeCoverageItemStateOpen, CWIConvergenceState: rc.RuntimeCWIConvergenceStateReopened, FocusID: "semantic-pending/cwi-003",
			BindingLineage:         []rc.RuntimeCWIBindingRef{settledBinding1},
			ReopenedByEvidenceRefs: []string{"obs-w1"},
			ReopenLineage: []rc.RuntimeCWIReopenLineage{{
				PreviousBindingRef: settledBinding1, TriggerRef: "obs-w1", Reason: "owner dependency observation no longer matches original evidence applicability",
			}},
		},
		{
			ID: "cwi-004", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-004", TargetText: "four",
			State: rc.RuntimeCoverageItemStateOpen, CWIConvergenceState: rc.RuntimeCWIConvergenceStateReopened, FocusID: "semantic-pending/cwi-004",
			BindingLineage:         []rc.RuntimeCWIBindingRef{settledBinding1, settledBinding2},
			ReopenedByEvidenceRefs: []string{"obs-w1", "obs-w2"},
			ReopenLineage: []rc.RuntimeCWIReopenLineage{
				{PreviousBindingRef: settledBinding1, TriggerRef: "obs-w1", Reason: "owner dependency observation no longer matches original evidence applicability"},
				{PreviousBindingRef: settledBinding2, TriggerRef: "obs-w2", Reason: "owner dependency observation no longer matches original evidence applicability"},
			},
		},
	}
	facts.Focus = rc.CoverageFocus{
		ID: "semantic-pending/cwi-001", SliceID: slice1, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"},
	}
	facts.RemainingFocuses = []rc.CoverageFocus{
		{ID: "focus-002", SliceID: slice1, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-002"}, RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
		{ID: "semantic-pending/cwi-003", SliceID: slice1, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-003"}, RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
		{ID: "semantic-pending/cwi-004", SliceID: slice1, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-004"}, RequiredEvidenceKinds: []string{rc.EvidenceKindStateChange}, AcceptedStepKinds: []string{rc.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
	}
	facts.CompletedFocuses = nil
	facts.CWILedgerSchemaVersion = rc.RuntimeCWILedgerSchemaCurrent
	facts.Activation.ExecutionContract.OperationContractRevision = rc.RuntimeOperationContractRevision()
	facts.Resources.OperationAdmissibilities = []rc.RuntimeOperationAdmissibility{catalog}
	facts.Resources.PrerequisiteObservations = []rc.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = []rc.RuntimePrerequisite{prerequisite}
	facts.DefinitionFocuses = runtimeTestDefinitionFocuses(facts)

	// 1. Direct terminal_proof with 0 effect rounds keeps multi-CWI forward slice closure [cwi-001, cwi-002].
	zeroEffectAgg := RuntimeAggregate{
		Definition: controllerDefinition(),
		Facts:      facts,
		ImplementationWork: rc.RuntimeImplementationWorkLedger{
			PurposeChoices: []rc.RuntimeImplementationWorkPurposeChoice{{
				CoverageWorkItemID: "cwi-001", ScopeRequestID: "scope-0", Purpose: rc.RuntimeImplementationWorkPurposeTerminal,
			}},
		},
	}
	mZero, err := CompileRuntimeSemanticManifest(zeroEffectAgg)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(zero effect): %v", err)
	}
	if len(mZero.CoverageItems) != 2 || mZero.CoverageItems[0].ID != "cwi-001" || mZero.CoverageItems[1].ID != "cwi-002" {
		t.Fatalf("zero-round terminal_proof manifest = %+v, want [cwi-001, cwi-002]", mZero.CoverageItems)
	}

	// 2. Completed implementation_effect round + terminal_proof pins singleton [cwi-001] -> deterministic 0-LLM order.
	effectAgg := zeroEffectAgg.CloneRaw()
	effectAgg.ImplementationWork = rc.RuntimeImplementationWorkLedger{
		PurposeChoices: []rc.RuntimeImplementationWorkPurposeChoice{
			{CoverageWorkItemID: "cwi-001", ScopeRequestID: "scope-effect", Purpose: rc.RuntimeImplementationWorkPurposeEffect},
			{CoverageWorkItemID: "cwi-001", ScopeRequestID: "scope-term", Purpose: rc.RuntimeImplementationWorkPurposeTerminal},
		},
		Rounds: []rc.RuntimeImplementationWorkRound{{
			WorkspaceID: facts.WorkspaceID, RunID: facts.RunID, StartupInputHash: effectAgg.Definition.StartupInputHash,
			DefinitionSeedHash: facts.DefinitionSeed.Hash, CoverageWorkItemID: "cwi-001", PolicyHash: "policy-1", Ordinal: 1,
			ScopeRequest:            rc.RuntimeImplementationWorkScopeRequest{RequestID: "scope-effect"},
			CompletedReceiptSetHash: "receipt-set-effect",
		}},
	}
	mEffect, err := CompileRuntimeSemanticManifest(effectAgg)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(after effect): %v", err)
	}
	if len(mEffect.CoverageItems) != 1 || mEffect.CoverageItems[0].ID != "cwi-001" {
		t.Fatalf("post-effect terminal_proof manifest = %+v, want singleton [cwi-001]", mEffect.CoverageItems)
	}
	if doc, ok := rc.CompileRuntimeSingletonCoverageOrder(mEffect); !ok || !reflect.DeepEqual(doc.CoverageOrder, []common.CoverageWorkItemID{"cwi-001"}) {
		t.Fatalf("expected deterministic singleton order [cwi-001], ok=%t doc=%+v", ok, doc)
	}

	// 3. Yielded deferred blocking predecessor (focus on wave 1 while wave 0 exists) isolates to [focus] only.
	yieldedFacts := facts
	yieldedFacts.Focus = facts.RemainingFocuses[1] // cwi-003 (wave 1)
	yieldedFacts.RemainingFocuses = []rc.CoverageFocus{facts.Focus, facts.RemainingFocuses[0], facts.RemainingFocuses[2]}
	if got := runtimeSemanticPlanningFrontier(yieldedFacts); !reflect.DeepEqual(got, []common.CoverageWorkItemID{"cwi-003"}) {
		t.Fatalf("yielded deferred frontier while wave 0 exists = %v, want [cwi-003]", got)
	}

	// 4. Same-slice regression wave isolation (only wave 1 and wave 2 remain -> frontier contains only wave 1).
	waveFacts := facts.Normalized()
	waveFacts.Coverage[0].CWIConvergenceState = rc.RuntimeCWIConvergenceStateSettled
	waveFacts.Coverage[0].State = rc.RuntimeCoverageItemStateSatisfied
	waveFacts.Coverage[0].CurrentBindingRef = &settledBinding1
	waveFacts.Coverage[1].CWIConvergenceState = rc.RuntimeCWIConvergenceStateSettled
	waveFacts.Coverage[1].State = rc.RuntimeCoverageItemStateSatisfied
	waveFacts.Coverage[1].CurrentBindingRef = &settledBinding2
	waveFacts.Focus = facts.RemainingFocuses[1] // cwi-003 (wave 1)
	waveFacts.RemainingFocuses = []rc.CoverageFocus{facts.RemainingFocuses[2]}
	if got := runtimeSemanticPlanningFrontier(waveFacts); !reflect.DeepEqual(got, []common.CoverageWorkItemID{"cwi-003"}) {
		t.Fatalf("same-slice wave 1 vs wave 2 frontier = %v, want [cwi-003]", got)
	}

	// 4b. Fallback branches (empty focus, malformed/unready multi-member focus, focus outside slice) still isolate wave 0 from wave 1+.
	emptyFocusFacts := facts
	emptyFocusFacts.Focus = rc.CoverageFocus{}
	if got := runtimeSemanticPlanningFrontier(emptyFocusFacts); !reflect.DeepEqual(got, []common.CoverageWorkItemID{"cwi-001", "cwi-002"}) {
		t.Fatalf("empty focus fallback frontier = %v, want wave-0 only [cwi-001 cwi-002]", got)
	}
	malformedMultiFacts := facts
	malformedMultiFacts.Focus = rc.CoverageFocus{
		ID: "malformed-multi", SliceID: slice1,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001", "missing-cwi"},
	}
	if got := runtimeSemanticPlanningFrontier(malformedMultiFacts); !reflect.DeepEqual(got, []common.CoverageWorkItemID{"cwi-001", "cwi-002"}) {
		t.Fatalf("malformed multi-member fallback frontier = %v, want wave-0 only [cwi-001 cwi-002]", got)
	}
	outsideSliceFacts := facts
	outsideSliceFacts.Focus.SliceID = "slice-mismatch"
	outsideSliceFacts.Slices = append([]rc.RuntimeAcceptanceSlice(nil), facts.Slices...)
	outsideSliceFacts.Slices = append(outsideSliceFacts.Slices, rc.RuntimeAcceptanceSlice{ID: "slice-mismatch", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-other"}})
	if got := runtimeSemanticPlanningFrontier(outsideSliceFacts); !reflect.DeepEqual(got, []common.CoverageWorkItemID{"cwi-001", "cwi-002"}) {
		t.Fatalf("outside-slice focus fallback frontier = %v, want wave-0 only [cwi-001 cwi-002]", got)
	}

	// 5. Fresh-load / restart idempotency on a genuine sealed -> settled -> reopened lineage.
	c5, repo5, a5, m5, order5, props5, feas5 := newTwoItemSemanticBatchFixture(t)
	a5 = sealFirstTwoItemSemanticBatch(t, c5, a5, m5, order5, props5[:1], feas5[:1])
	firstID := m5.CoverageItems[0].ID
	if err := runtimeTestCommitSemanticStateChangeReceipt(t, repo5, &a5); err != nil {
		t.Fatalf("commit first CWI receipt: %v", err)
	}
	if _, err := applyRuntimeCWIReopen(&a5, []runtimeCWIReopenTrigger{{
		CoverageWorkItemID: firstID,
		TriggerRef:         "obs-stale-wave1",
		Reason:             "owner dependency observation no longer matches original evidence applicability",
	}}); err != nil {
		t.Fatalf("applyRuntimeCWIReopen: %v", err)
	}
	expectedRev5 := a5.StateRevision
	a5.StateRevision++
	if err := repo5.Save(ctx, a5, expectedRev5); err != nil {
		t.Fatalf("repo5.Save: %v", err)
	}
	expectedBeforeReload, err := CompileRuntimeSemanticManifest(a5)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(before reload): %v", err)
	}
	expectedEligible := rc.RuntimeCWIsEligibleForPlanning(a5.Facts)
	expectedFrontier := runtimeSemanticPlanningFrontier(a5.Facts)
	restarted, err := NewRuntimeController(repo5)
	if err != nil {
		t.Fatalf("NewRuntimeController: %v", err)
	}
	reloaded, err := restarted.Load(ctx, a5.Facts.WorkspaceID, a5.Facts.RunID)
	if err != nil {
		t.Fatalf("restarted.Load: %v", err)
	}
	if !reflect.DeepEqual(rc.RuntimeCWIsEligibleForPlanning(reloaded.Facts), expectedEligible) {
		t.Fatalf("reload eligible drifted: got %v want %v", rc.RuntimeCWIsEligibleForPlanning(reloaded.Facts), expectedEligible)
	}
	if !reflect.DeepEqual(runtimeSemanticPlanningFrontier(reloaded.Facts), expectedFrontier) {
		t.Fatalf("reload frontier drifted: got %v want %v", runtimeSemanticPlanningFrontier(reloaded.Facts), expectedFrontier)
	}
	reloadedManifest, err := CompileRuntimeSemanticManifest(reloaded)
	if err != nil {
		t.Fatalf("reloaded CompileRuntimeSemanticManifest: %v", err)
	}
	if reloadedManifest.Hash != expectedBeforeReload.Hash {
		t.Fatalf("reload manifest hash drifted: got %s want %s", reloadedManifest.Hash, expectedBeforeReload.Hash)
	}
}
