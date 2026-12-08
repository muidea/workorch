package workorchruntimecontract

import (
	"fmt"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func TestValidateRuntimeCWILedgerRejectsDuplicateQueueAndRecursivePendingID(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	facts.CompletedFocuses = []CoverageFocus{facts.Focus.Normalized()}
	if err := ValidateRuntimeCWILedger(facts); err == nil || (!strings.Contains(err.Error(), "appears in both focus") && !strings.Contains(err.Error(), "duplicates focus")) {
		t.Fatalf("duplicate CWI queue projection error = %v", err)
	}

	facts = runtimeCWILedgerFacts(t)
	facts.Focus.ID = "semantic-pending/semantic-pending/cwi-1"
	facts.Focus.CoverageEvidenceBindings = nil
	facts.Coverage[0].FocusID = facts.Focus.ID
	facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateUnbound
	facts.Coverage[0].CurrentBindingRef = nil
	facts.Coverage[0].BindingLineage = nil
	facts.ReconciliationContract = RuntimeCWIReconciliationContract{}
	if err := ValidateRuntimeCWILedger(facts); err == nil || !strings.Contains(err.Error(), "canonical CWI identity") {
		t.Fatalf("recursive pending focus error = %v", err)
	}
}

func TestValidateRuntimeStateCWILedgerRejectsDuplicateCWI(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	facts.CompletedFocuses = []CoverageFocus{facts.Focus.Normalized()}

	err := ValidateRuntimeStateCWILedger(facts, RuntimeCWIReconciliationLedger{})
	if err == nil {
		t.Fatal("duplicate persisted CWI was accepted")
	}
}

func TestValidateRuntimeCWILedgerRequiresOneCurrentBindingPerCWI(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	first := facts.Focus.CoverageEvidenceBindings[0].Clone()
	second := first.Clone()
	second.CoverageWorkItemID = "cwi-2"
	second.FocusID = "focus-2"
	second.Hash = StableCoverageEvidenceBindingHash(second)
	secondFocus := CoverageFocus{
		ID: "focus-2", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-2"},
		RequiredEvidenceKinds: []string{EvidenceKindValidation}, CoverageEvidenceBindings: []CoverageEvidenceBinding{second},
		TargetRefs: second.TargetRefs,
	}
	secondRef := RuntimeCWIBindingRefForCoverageBinding(second, "semantic-manifest-1")
	facts.RemainingFocuses = []CoverageFocus{secondFocus}
	facts.Coverage = append(facts.Coverage, RuntimeCoverageItemFact{
		ID: "cwi-2", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateBound,
		CurrentBindingRef: &secondRef, BindingLineage: []RuntimeCWIBindingRef{secondRef}, FocusID: secondFocus.ID,
	})
	if err := ValidateRuntimeCWILedger(facts); err == nil || !strings.Contains(err.Error(), "binding") {
		t.Fatalf("shared current binding error = %v", err)
	}
}

func TestValidateRuntimeCWIFocusBindingsAllowsUnboundActivationAndRejectsMalformedSealedBinding(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	facts.Focus.ID = "semantic-pending/cwi-1"
	facts.Focus.CoverageEvidenceBindings = nil
	facts.Coverage[0].FocusID = facts.Focus.ID
	facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStateUnbound
	facts.Coverage[0].CurrentBindingRef = nil
	facts.Coverage[0].BindingLineage = nil
	facts.ReconciliationContract = RuntimeCWIReconciliationContract{}
	if err := ValidateRuntimeCWILedger(facts); err != nil {
		t.Fatalf("unbound activation ledger: %v", err)
	}
	if err := ValidateRuntimeCWIFocusBindings(facts); err != nil {
		t.Fatalf("unbound activation focus binding validation: %v", err)
	}

	facts = runtimeCWILedgerFacts(t)
	facts.Focus.CoverageEvidenceBindings[0].CoverageWorkItemID = "cwi-other"
	if err := ValidateRuntimeCWIFocusBindings(facts); err == nil || !strings.Contains(err.Error(), "binding") {
		t.Fatalf("malformed sealed binding error = %v", err)
	}
}

func TestRuntimeCWIsEligibleForPlanningRequiresCurrentSettledPrerequisites(t *testing.T) {
	settledRef := RuntimeCWIBindingRef{BindingID: "binding-source", BindingHash: "hash-source", FocusID: "focus-source", SemanticManifestHash: "manifest-source"}
	facts := RuntimeFacts{
		DefinitionSeed: RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{
			{ID: "cwi-dependent", Order: 1},
			{ID: "cwi-source", Order: 2},
			{ID: "cwi-independent", Order: 3},
		}},
		Coverage: []RuntimeCoverageItemFact{
			{ID: "cwi-dependent", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound, PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-source"}},
			{ID: "cwi-source", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound},
			{ID: "cwi-independent", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStatePlanning},
		},
	}
	if eligible := RuntimeCWIsEligibleForPlanning(facts); len(eligible) != 2 || eligible[0] != "cwi-source" || eligible[1] != "cwi-independent" {
		t.Fatalf("eligible with unsettled prerequisite = %+v", eligible)
	}
	facts.Coverage[1].State = RuntimeCoverageItemStateSatisfied
	facts.Coverage[1].CWIConvergenceState = RuntimeCWIConvergenceStateSettled
	facts.Coverage[1].CurrentBindingRef = &settledRef
	if eligible := RuntimeCWIsEligibleForPlanning(facts); len(eligible) != 2 || eligible[0] != "cwi-dependent" || eligible[1] != "cwi-independent" {
		t.Fatalf("eligible with settled prerequisite = %+v", eligible)
	}
	facts.Coverage[1].CurrentBindingRef = nil
	if eligible := RuntimeCWIsEligibleForPlanning(facts); len(eligible) != 1 || eligible[0] != "cwi-independent" {
		t.Fatalf("settled prerequisite without current credit was admitted: %+v", eligible)
	}
}

func TestRuntimeCWIsEligibleForPlanningPreservesDefinitionOrder(t *testing.T) {
	facts := RuntimeFacts{
		DefinitionSeed: RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{{ID: "cwi-z", Order: 1}, {ID: "cwi-a", Order: 2}}},
		Coverage: []RuntimeCoverageItemFact{
			{ID: "cwi-a", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound},
			{ID: "cwi-z", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound},
		},
	}
	if eligible := RuntimeCWIsEligibleForPlanning(facts); len(eligible) != 2 || eligible[0] != "cwi-z" || eligible[1] != "cwi-a" {
		t.Fatalf("eligible definition order = %+v", eligible)
	}
}

func TestRuntimeCWIsEligibleForPlanningForwardFirstDefersNonBlockingReopened(t *testing.T) {
	facts := RuntimeFacts{
		DefinitionSeed: RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{
			{ID: "cwi-reopened-early", Order: 1},
			{ID: "cwi-unbound-mid", Order: 2},
			{ID: "cwi-planning-late", Order: 3},
			{ID: "cwi-reopened-late", Order: 4},
			{ID: "cwi-blocked-by-reopened", Order: 5},
		}},
		Coverage: []RuntimeCoverageItemFact{
			{ID: "cwi-reopened-early", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateReopened},
			{ID: "cwi-unbound-mid", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound},
			{ID: "cwi-planning-late", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStatePlanning},
			{ID: "cwi-reopened-late", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateReopened},
			{
				ID: "cwi-blocked-by-reopened", State: RuntimeCoverageItemStateOpen,
				CWIConvergenceState:             RuntimeCWIConvergenceStateUnbound,
				PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-reopened-early"},
			},
		},
	}
	eligible := RuntimeCWIsEligibleForPlanning(facts)
	want := []common.CoverageWorkItemID{"cwi-unbound-mid", "cwi-planning-late", "cwi-reopened-early", "cwi-reopened-late"}
	if len(eligible) != len(want) {
		t.Fatalf("eligible = %+v, want %+v", eligible, want)
	}
	for i := range want {
		if eligible[i] != want[i] {
			t.Fatalf("eligible[%d] = %q, want %q (full=%+v)", i, eligible[i], want[i], eligible)
		}
	}

	// Blocking reopened prerequisite still runs ahead of its downstream dependent
	// when no unrelated forward CWI remains.
	blockingOnly := facts
	blockingOnly.Coverage = []RuntimeCoverageItemFact{facts.Coverage[0], facts.Coverage[4]}
	if got := RuntimeCWIsEligibleForPlanning(blockingOnly); len(got) != 1 || got[0] != "cwi-reopened-early" {
		t.Fatalf("blocking reopened prerequisite did not exclude downstream consumer: %+v", got)
	}
}

func TestRuntimeCWIsEligibleForPlanningKeepsActiveFocusRebindingInForwardTier(t *testing.T) {
	settledBinding := RuntimeCWIBindingRef{
		BindingID:            "binding-prior",
		BindingHash:          "hash-prior",
		FocusID:              "focus-prior",
		SemanticManifestHash: "manifest-prior",
	}
	facts := RuntimeFacts{
		DefinitionSeed: RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{
			{ID: "cwi-deferred-settled-reopen", Order: 1},
			{ID: "cwi-active-owner-fact-rebind", Order: 2},
			{ID: "cwi-active-validation-repair", Order: 3},
			{ID: "cwi-unbound-next", Order: 4},
			{ID: "cwi-blocked-by-deferred", Order: 5},
		}},
		Coverage: []RuntimeCoverageItemFact{
			{
				ID:                     "cwi-deferred-settled-reopen",
				State:                  RuntimeCoverageItemStateOpen,
				CWIConvergenceState:    RuntimeCWIConvergenceStateReopened,
				ReopenedByEvidenceRefs: []string{"obs-stale-1"},
				ReopenLineage: []RuntimeCWIReopenLineage{{
					PreviousBindingRef: settledBinding,
					TriggerRef:         "obs-stale-1",
					Reason:             "owner dependency observation no longer matches original evidence applicability",
				}},
			},
			{
				ID:                  "cwi-active-owner-fact-rebind",
				State:               RuntimeCoverageItemStateOpen,
				CWIConvergenceState: RuntimeCWIConvergenceStateReopened,
				// Assessment-only acquisition reopen stays in-flight (not in ReopenedByEvidenceRefs)
				// even if an older settled-credit reopen trigger is retained in audit lineage.
				ReopenedByEvidenceRefs: []string{"obs-stale-older"},
				ReopenLineage: []RuntimeCWIReopenLineage{
					{
						PreviousBindingRef: settledBinding,
						TriggerRef:         "obs-stale-older",
						Reason:             "owner dependency observation no longer matches original evidence applicability",
					},
					{
						PreviousBindingRef: settledBinding,
						TriggerRef:         "dispatch-assess-1",
						Reason:             "assessment_owner_fact_acquisition_settled",
					},
				},
			},
			{
				ID:                  "cwi-active-validation-repair",
				State:               RuntimeCoverageItemStateOpen,
				CWIConvergenceState: RuntimeCWIConvergenceStateReopened,
				ReopenLineage: []RuntimeCWIReopenLineage{{
					PreviousBindingRef: settledBinding,
					TriggerRef:         "evidence-val-fail-1",
					Reason:             "validation_failure_repair",
				}},
			},
			{
				ID:                  "cwi-unbound-next",
				State:               RuntimeCoverageItemStateOpen,
				CWIConvergenceState: RuntimeCWIConvergenceStateUnbound,
			},
			{
				ID:                              "cwi-blocked-by-deferred",
				State:                           RuntimeCoverageItemStateOpen,
				CWIConvergenceState:             RuntimeCWIConvergenceStateUnbound,
				PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-deferred-settled-reopen"},
			},
		},
	}

	if !RuntimeCWIIsDeferredRevalidation(facts.Coverage[0]) {
		t.Fatal("expected settled-credit reopen backed by ReopenedByEvidenceRefs to be deferred")
	}
	if RuntimeCWIIsDeferredRevalidation(facts.Coverage[1]) {
		t.Fatal("expected in-flight owner-fact rebinding NOT to be treated as deferred")
	}
	if RuntimeCWIIsDeferredRevalidation(facts.Coverage[2]) {
		t.Fatal("expected in-flight validation-failure repair NOT to be treated as deferred")
	}
	if !RuntimeCWIIsDeferredRevalidation(RuntimeCoverageItemFact{CWIConvergenceState: RuntimeCWIConvergenceStateReopened}) {
		t.Fatal("expected synthetic Reopened row with empty ReopenLineage to be deferred")
	}
	if RuntimeCWIIsDeferredRevalidation(RuntimeCoverageItemFact{CWIConvergenceState: RuntimeCWIConvergenceStatePlanning}) {
		t.Fatal("expected non-Reopened row not to be deferred")
	}

	eligible := RuntimeCWIsEligibleForPlanning(facts)
	want := []common.CoverageWorkItemID{
		"cwi-active-owner-fact-rebind",
		"cwi-active-validation-repair",
		"cwi-unbound-next",
		"cwi-deferred-settled-reopen",
	}
	if len(eligible) != len(want) {
		t.Fatalf("eligible = %+v, want %+v", eligible, want)
	}
	for i := range want {
		if eligible[i] != want[i] {
			t.Fatalf("eligible[%d] = %q, want %q (full=%+v)", i, eligible[i], want[i], eligible)
		}
	}

	// Blocking deferred prerequisite still gates its downstream dependent.
	blockingOnly := facts
	blockingOnly.Coverage = []RuntimeCoverageItemFact{facts.Coverage[0], facts.Coverage[4]}
	if got := RuntimeCWIsEligibleForPlanning(blockingOnly); len(got) != 1 || got[0] != "cwi-deferred-settled-reopen" {
		t.Fatalf("blocking deferred reopened prerequisite did not exclude downstream consumer: %+v", got)
	}
}

func TestProjectRuntimeCWIEligibilityKeepsBlockedQueueHeadBehindEligibleClosure(t *testing.T) {
	settled := RuntimeCWIBindingRef{BindingID: "binding-source", BindingHash: "hash-source", FocusID: "focus-source", SemanticManifestHash: "manifest-source"}
	facts := RuntimeFacts{
		DefinitionSeed:   RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{{ID: "cwi-blocked", Order: 1}, {ID: "cwi-source", Order: 2}, {ID: "cwi-later", Order: 3}, {ID: "cwi-gate", Order: 4}}},
		Focus:            CoverageFocus{ID: "focus-blocked", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-blocked"}},
		RemainingFocuses: []CoverageFocus{{ID: "focus-source", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-source"}}, {ID: "focus-later", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-later"}}},
		Coverage: []RuntimeCoverageItemFact{
			{ID: "cwi-blocked", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound, PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-gate"}},
			{ID: "cwi-source", State: RuntimeCoverageItemStateSatisfied, CWIConvergenceState: RuntimeCWIConvergenceStateSettled, CurrentBindingRef: &settled},
			{ID: "cwi-later", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound},
			{ID: "cwi-gate", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound},
		},
	}
	projection, err := ProjectRuntimeCWIEligibility(facts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := projection.OrderedEligibleCoverageIDs; len(got) != 2 || got[0] != "cwi-later" || got[1] != "cwi-gate" {
		t.Fatalf("eligible closure = %+v", got)
	}
	if len(projection.BlockedCoverageWorkItemIDs) == 0 || projection.BlockedCoverageWorkItemIDs[0] != "cwi-blocked" {
		t.Fatalf("blocked stable order = %+v", projection.BlockedCoverageWorkItemIDs)
	}
	if _, err := ProjectRuntimeCWIEligibility(facts, []common.CoverageWorkItemID{"cwi-blocked"}); err == nil {
		t.Fatal("blocked semantic order was accepted")
	}
}

func TestProjectRuntimeCWIEligibilityFencesBoundCurrentFocusAndDetachesOutput(t *testing.T) {
	ref := RuntimeCWIBindingRef{BindingID: "binding-current", BindingHash: "hash-current", FocusID: "focus-current", SemanticManifestHash: "manifest-current"}
	facts := RuntimeFacts{
		DefinitionSeed:   RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{{ID: "cwi-current", Order: 1}, {ID: "cwi-later", Order: 2}}},
		Focus:            CoverageFocus{ID: "focus-current", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-current"}},
		RemainingFocuses: []CoverageFocus{{ID: "focus-later", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-later"}}},
		Coverage: []RuntimeCoverageItemFact{
			{ID: "cwi-current", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateBound, CurrentBindingRef: &ref},
			{ID: "cwi-later", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateUnbound},
		},
	}
	projection, err := ProjectRuntimeCWIEligibility(facts, []common.CoverageWorkItemID{"cwi-later"})
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.FencedCurrentCoverageIDs) != 1 || projection.FencedCurrentCoverageIDs[0] != "cwi-current" {
		t.Fatalf("bound current fence = %+v", projection.FencedCurrentCoverageIDs)
	}
	projection.OrderedEligibleCoverageIDs[0] = "mutated"
	if facts.RemainingFocuses[0].CoverageWorkItemIDs[0] != "cwi-later" {
		t.Fatal("projection aliases RuntimeFacts")
	}
}

func TestValidateRuntimeCWILedgerAllowsOneReopenedSuccessorAndBoundsLineage(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	previous := facts.Coverage[0].CurrentBindingRef.Clone()
	currentFocus := facts.Focus.Normalized()
	currentBinding := currentFocus.CoverageEvidenceBindings[0].Clone()
	currentBinding.ID = "binding-2"
	currentBinding.FocusID = "focus-2"
	currentBinding.Hash = StableCoverageEvidenceBindingHash(currentBinding)
	currentFocus.ID = currentBinding.FocusID
	currentFocus.CoverageEvidenceBindings = []CoverageEvidenceBinding{currentBinding}
	current := RuntimeCWIBindingRefForCoverageBinding(currentBinding, "semantic-manifest-2")
	facts.Focus = currentFocus
	facts.Coverage[0].FocusID = currentFocus.ID
	facts.Coverage[0].CurrentBindingRef = &current
	facts.Coverage[0].BindingLineage = []RuntimeCWIBindingRef{previous, current}
	facts.Coverage[0].ReopenLineage = []RuntimeCWIReopenLineage{{
		PreviousBindingRef: previous, TriggerRef: "receipt/changed-source", Reason: "declared dependency changed",
	}}
	contract, err := CompileRuntimeCWIReconciliationContract(facts.DefinitionRevision, []CoverageFocus{facts.Focus})
	if err != nil {
		t.Fatal(err)
	}
	facts.ReconciliationContract = contract
	if err := ValidateRuntimeCWILedger(facts); err != nil {
		t.Fatalf("one reopened successor was rejected: %v", err)
	}

	reactivated := runtimeCWILedgerFacts(t)
	reactivatedRef := reactivated.Coverage[0].CurrentBindingRef.Clone()
	reactivated.Coverage[0].ReopenLineage = []RuntimeCWIReopenLineage{{
		PreviousBindingRef: reactivatedRef, TriggerRef: "assessment/owner-fact-open", Reason: "owner fact remains open",
	}}
	if err := ValidateRuntimeCWILedger(reactivated); err == nil || !strings.Contains(err.Error(), "current binding is already reopened") {
		t.Fatalf("historical reopened binding was reactivated as current: %v", err)
	}

	duplicate := facts
	duplicate.Coverage = append([]RuntimeCoverageItemFact(nil), facts.Coverage...)
	duplicate.Coverage[0].ReopenLineage = append(duplicate.Coverage[0].ReopenLineage, duplicate.Coverage[0].ReopenLineage[0])
	if err := ValidateRuntimeCWILedger(duplicate); err == nil || !strings.Contains(err.Error(), "duplicates reopen lineage") {
		t.Fatalf("duplicate reopen lineage error = %v", err)
	}

	forged := facts
	forged.Coverage = append([]RuntimeCoverageItemFact(nil), facts.Coverage...)
	forged.Coverage[0].ReopenLineage = append([]RuntimeCWIReopenLineage(nil), facts.Coverage[0].ReopenLineage...)
	forged.Coverage[0].ReopenLineage[0].PreviousBindingRef.BindingHash = "forged-binding-hash"
	if err := ValidateRuntimeCWILedger(forged); err == nil || !strings.Contains(err.Error(), "outside binding lineage") {
		t.Fatalf("forged reopen binding identity error = %v", err)
	}

	tooMany := facts
	tooMany.Coverage = append([]RuntimeCoverageItemFact(nil), facts.Coverage...)
	lineage := append([]RuntimeCWIBindingRef(nil), tooMany.Coverage[0].BindingLineage...)
	for index := len(lineage); index <= RuntimeCWIBindingLineageLimit; index++ {
		lineage = append(lineage, RuntimeCWIBindingRef{
			BindingID:            fmt.Sprintf("historical-binding-%d", index),
			BindingHash:          fmt.Sprintf("historical-hash-%d", index),
			FocusID:              fmt.Sprintf("historical-focus-%d", index),
			SemanticManifestHash: fmt.Sprintf("historical-manifest-%d", index),
		})
	}
	tooMany.Coverage[0].BindingLineage = lineage
	if err := ValidateRuntimeCWILedger(tooMany); err == nil || !strings.Contains(err.Error(), "binding lineage exceeds") {
		t.Fatalf("unbounded CWI binding lineage error = %v", err)
	}
}

func TestValidateRuntimeCWILedgerRequiresExplicitBindingRetirementOrReopen(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	previous := facts.Coverage[0].CurrentBindingRef.Clone()
	facts.Focus.ID = "semantic-pending/cwi-1"
	facts.Focus.CoverageEvidenceBindings = nil
	facts.Coverage[0].FocusID = facts.Focus.ID
	facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStatePlanning
	facts.Coverage[0].CurrentBindingRef = nil
	facts.ReconciliationContract = RuntimeCWIReconciliationContract{}

	if err := ValidateRuntimeCWILedger(facts); err == nil || !strings.Contains(err.Error(), "no retirement or reopen lineage") {
		t.Fatalf("implicit cleared binding error = %v", err)
	}

	facts.Coverage[0].BindingRetirementLineage = []RuntimeCWIBindingRetirementLineage{{
		RetiredBindingRef: previous,
		CausationRef:      "binding-retirement/catalog-revision-2",
		Reason:            "unexecuted binding depends on retired catalog revision",
	}}
	if err := ValidateRuntimeCWILedger(facts); err != nil {
		t.Fatalf("explicit no-effect binding retirement rejected: %v", err)
	}

	conflict := facts
	conflict.Coverage = append([]RuntimeCoverageItemFact(nil), facts.Coverage...)
	conflict.Coverage[0].ReopenLineage = []RuntimeCWIReopenLineage{{
		PreviousBindingRef: previous,
		TriggerRef:         "receipt/changed-source",
		Reason:             "declared dependency changed",
	}}
	if err := ValidateRuntimeCWILedger(conflict); err == nil || !strings.Contains(err.Error(), "both retired and reopened") {
		t.Fatalf("retirement/reopen conflict error = %v", err)
	}
}

func TestValidateRuntimeCWILedgerAllowsRetiredNoEffectSuccessor(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	previous := facts.Coverage[0].CurrentBindingRef.Clone()
	currentFocus := facts.Focus.Normalized()
	currentBinding := currentFocus.CoverageEvidenceBindings[0].Clone()
	currentBinding.ID = "binding-2"
	currentBinding.FocusID = "focus-2"
	currentBinding.Hash = StableCoverageEvidenceBindingHash(currentBinding)
	currentFocus.ID = currentBinding.FocusID
	currentFocus.CoverageEvidenceBindings = []CoverageEvidenceBinding{currentBinding}
	current := RuntimeCWIBindingRefForCoverageBinding(currentBinding, "semantic-manifest-2")
	facts.Focus = currentFocus
	facts.Coverage[0].FocusID = currentFocus.ID
	facts.Coverage[0].CurrentBindingRef = &current
	facts.Coverage[0].BindingLineage = []RuntimeCWIBindingRef{previous, current}
	facts.Coverage[0].BindingRetirementLineage = []RuntimeCWIBindingRetirementLineage{{
		RetiredBindingRef: previous,
		CausationRef:      "binding-retirement/catalog-revision-2",
		Reason:            "unexecuted binding depends on retired catalog revision",
	}}
	contract, err := CompileRuntimeCWIReconciliationContract(facts.DefinitionRevision, []CoverageFocus{facts.Focus})
	if err != nil {
		t.Fatal(err)
	}
	facts.ReconciliationContract = contract
	if err := ValidateRuntimeCWILedger(facts); err != nil {
		t.Fatalf("retired no-effect successor rejected: %v", err)
	}
}

func TestValidateRuntimeCWIBindingRetirementRejectsAcceptedDurableExecutionAndEvidence(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	binding := facts.Coverage[0].CurrentBindingRef.Clone()
	facts.Coverage[0].BindingRetirementLineage = []RuntimeCWIBindingRetirementLineage{{
		RetiredBindingRef: binding,
		CausationRef:      "binding-retirement/catalog-revision-2",
		Reason:            "unexecuted binding depends on retired catalog revision",
	}}
	facts.Coverage[0].CurrentBindingRef = nil
	facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStatePlanning
	facts.Focus.ID = "semantic-pending/cwi-1"
	facts.Focus.CoverageEvidenceBindings = nil
	facts.Coverage[0].FocusID = facts.Focus.ID
	facts.ReconciliationContract = RuntimeCWIReconciliationContract{}

	executionKey := StableRuntimeOperationExecutionKey(facts.WorkspaceID, facts.RunID, "dispatch-1", "op-1")
	dispatch := RuntimeDispatchRecord{
		ID: "dispatch-1",
		Candidate: RuntimeCandidate{StateChange: &StateChangeCandidate{Operations: []StateChangingOperation{{Operation: RuntimeOperation{
			ID: "op-1", Kind: StepKindFileWrite, BindingRefs: []string{binding.BindingID}, TargetRefs: []string{"main.go"},
		}}}}},
		OperationExecutions: []RuntimeOperationExecutionRecord{{
			OperationID: "op-1", ExecutionKey: executionKey, ExpectedEffectScope: RuntimeEffectWorkspaceDurable,
			State: OperationExecutionOwnerCommitted, Fence: 1, OwnerReceiptRef: "receipt-1", OwnerReceiptHash: "receipt-hash-1",
		}},
	}
	receipt := RuntimeOperationReceipt{
		ExecutionKey: executionKey, Fence: 1, OperationID: "op-1", Outcome: RuntimeOperationOutcomeAccepted,
		ObservedEffectScope: RuntimeEffectWorkspaceDurable, Changed: true, TargetRefs: []string{"main.go"},
	}
	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(facts, &dispatch, nil, []RuntimeOperationReceipt{receipt}); err == nil || !strings.Contains(err.Error(), "accepted durable execution") {
		t.Fatalf("durable execution retirement error = %v", err)
	}
	dispatch.Candidate.StateChange.Operations[0].Operation.BindingRefs = nil
	dispatch.Transaction.FocusID = binding.FocusID
	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(facts, nil, []RuntimeDispatchRecord{dispatch}, []RuntimeOperationReceipt{receipt}); err == nil || !strings.Contains(err.Error(), "omitted its sealed binding identity") {
		t.Fatalf("ambiguous durable execution retirement error = %v", err)
	}

	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(facts, nil, nil, nil); err != nil {
		t.Fatalf("no-effect retirement rejected: %v", err)
	}
	facts.Evidence.Accepted = []EvidenceFact{{ID: "evidence-1", BindingRefs: []string{binding.BindingID}}}
	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(facts, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "accepted evidence") {
		t.Fatalf("accepted evidence retirement error = %v", err)
	}
}

func TestValidateRuntimeCWIReconciliationLedgerFencesCurrentAndHistoricalScope(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	request := runtimeCWILedgerRequest(t, facts, "request-current", 2)
	oldRequest := request.Clone()
	oldRequest.RequestID = "request-old"
	oldRequest.Generation = 1
	oldContract := runtimeCWILedgerDifferentContract(t, facts.ReconciliationContract)
	oldRequest.BindingSetHash = oldContract.BindingSetHash
	oldRequest.Bindings = oldContract.Bindings
	oldRequestHash := StableRuntimeCWIReconciliationRequestHash(oldRequest)
	ledger := RuntimeCWIReconciliationLedger{
		Request: &request, RequestHash: StableRuntimeCWIReconciliationRequestHash(request),
		History: []RuntimeCWIReconciliationGeneration{{Superseded: true, Request: oldRequest, RequestHash: oldRequestHash}},
	}
	if err := ValidateRuntimeCWIReconciliationLedger(facts, ledger); err != nil {
		t.Fatalf("superseded historical binding set was rejected: %v", err)
	}

	wrongCurrent := ledger.Clone()
	wrongContract := runtimeCWILedgerDifferentContract(t, facts.ReconciliationContract)
	wrongCurrent.Request.BindingSetHash = wrongContract.BindingSetHash
	wrongCurrent.Request.Bindings = wrongContract.Bindings
	wrongCurrent.RequestHash = StableRuntimeCWIReconciliationRequestHash(*wrongCurrent.Request)
	if err := ValidateRuntimeCWIReconciliationLedger(facts, wrongCurrent); err == nil || !strings.Contains(err.Error(), "active request") {
		t.Fatalf("current request binding drift error = %v", err)
	}

	historyOnly := RuntimeCWIReconciliationLedger{History: ledger.History}
	historyOnly.History[0].Request.WorkspaceID = "ws-other"
	historyOnly.History[0].RequestHash = StableRuntimeCWIReconciliationRequestHash(historyOnly.History[0].Request)
	if err := ValidateRuntimeCWIReconciliationLedger(facts, historyOnly); err == nil || !strings.Contains(err.Error(), "history scope") {
		t.Fatalf("historical cross-workspace lineage error = %v", err)
	}
}

func TestValidateRuntimeCWIReconciliationLedgerPreservesLongHistory(t *testing.T) {
	facts := runtimeCWILedgerFacts(t)
	history := make([]RuntimeCWIReconciliationGeneration, 0, 20)
	for generation := uint64(1); generation <= 20; generation++ {
		request := runtimeCWILedgerRequest(t, facts, fmt.Sprintf("request-history-%d", generation), generation)
		history = append(history, RuntimeCWIReconciliationGeneration{
			Superseded:  true,
			Request:     request,
			RequestHash: StableRuntimeCWIReconciliationRequestHash(request),
		})
	}
	if err := ValidateRuntimeCWIReconciliationLedger(facts, RuntimeCWIReconciliationLedger{History: history}); err != nil {
		t.Fatalf("valid long audit history rejected: %v", err)
	}
	history[19].Request = history[18].Request.Clone()
	history[19].RequestHash = history[18].RequestHash
	if err := ValidateRuntimeCWIReconciliationLedger(facts, RuntimeCWIReconciliationLedger{History: history}); err == nil {
		t.Fatal("duplicate history gained admission")
	}
}

func runtimeCWILedgerFacts(t *testing.T) RuntimeFacts {
	t.Helper()
	focus := runtimeCWIReconciliationFocus(t)
	binding := focus.CoverageEvidenceBindings[0].Clone()
	ref := RuntimeCWIBindingRefForCoverageBinding(binding, "semantic-manifest-1")
	contract, err := CompileRuntimeCWIReconciliationContract("definition-1", []CoverageFocus{focus})
	if err != nil {
		t.Fatal(err)
	}
	return RuntimeFacts{
		WorkspaceID: "ws-1", RunID: "run-1", DefinitionRevision: "definition-1",
		CWILedgerSchemaVersion: RuntimeCWILedgerSchemaCurrent,
		Focus:                  focus,
		Coverage: []RuntimeCoverageItemFact{{
			ID: "cwi-1", State: RuntimeCoverageItemStateOpen, CWIConvergenceState: RuntimeCWIConvergenceStateBound,
			CurrentBindingRef: &ref, BindingLineage: []RuntimeCWIBindingRef{ref}, FocusID: focus.ID,
		}},
		ReconciliationContract: contract,
	}
}

func runtimeCWILedgerRequest(t *testing.T, facts RuntimeFacts, requestID string, generation uint64) RuntimeCWIReconciliationRequest {
	t.Helper()
	request := RuntimeCWIReconciliationRequest{
		RequestID: requestID, WorkspaceID: facts.WorkspaceID, RunID: facts.RunID,
		Scope: RuntimeCWIReconciliationScopeCurrentRun, DefinitionRevision: facts.DefinitionRevision,
		BindingSetHash: facts.ReconciliationContract.BindingSetHash, Bindings: facts.ReconciliationContract.Bindings,
		WorkspaceBaselineRevision: "workspace-tree-1", WorkspaceBaselineRef: "workspace-tree/ws-1/tree-1", Generation: generation,
	}
	if err := request.ValidateAgainstContract(facts.ReconciliationContract); err != nil {
		t.Fatal(err)
	}
	return request
}

func runtimeCWILedgerDifferentContract(t *testing.T, current RuntimeCWIReconciliationContract) RuntimeCWIReconciliationContract {
	t.Helper()
	value := current.Clone()
	value.Bindings = append([]RuntimeCWIReconciliationBindingRef(nil), value.Bindings...)
	value.Bindings[0].BindingID = value.Bindings[0].BindingID + "-superseded"
	value.Bindings[0].BindingHash = value.Bindings[0].BindingHash + "-superseded"
	value.BindingSetHash = StableRuntimeCWIReconciliationContractHash(value)
	if err := value.Validate(); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestValidateRuntimeCWIBindingRetirementConfirmedRepairCausationRules(t *testing.T) {
	baseFacts := func(reason, rejectionRev string) (RuntimeFacts, RuntimeCWIBindingRef, RuntimeDispatchRecord, RuntimeOperationReceipt) {
		facts := runtimeCWILedgerFacts(t)
		valBinding := facts.Focus.CoverageEvidenceBindings[0].Clone()
		valBinding.Proofs = []CoverageEvidenceProof{{
			EvidenceKind:      EvidenceKindValidation,
			RequiredCheckRefs: []string{"check/test"},
			ValidationCheckAttestations: []RuntimeValidationCheckAttestationBinding{{
				RequiredCheckRef:       "check/test",
				ObservationProtocolRef: "shell/test/v1",
				NativeCheckRef:         "TestDelivered",
			}},
		}}
		valBinding.Hash = StableCoverageEvidenceBindingHash(valBinding)
		facts.Focus.CoverageEvidenceBindings = []CoverageEvidenceBinding{valBinding}
		ref := RuntimeCWIBindingRefForCoverageBinding(valBinding, "semantic-manifest-1")
		facts.Coverage[0].CurrentBindingRef = nil
		facts.Coverage[0].CWIConvergenceState = RuntimeCWIConvergenceStatePlanning
		facts.Focus.ID = "semantic-pending/cwi-1"
		facts.Focus.CoverageEvidenceBindings = nil
		facts.Coverage[0].FocusID = facts.Focus.ID
		facts.ReconciliationContract = RuntimeCWIReconciliationContract{}
		facts.Coverage[0].BindingRetirementLineage = []RuntimeCWIBindingRetirementLineage{{
			RetiredBindingRef: ref,
			CausationRef:      "ev-rejected-fresh",
			Reason:            reason,
		}}
		facts.Evidence.Rejected = []EvidenceFact{{
			ID: "ev-rejected-fresh", Kind: EvidenceKindValidation, Revision: rejectionRev, BindingRefs: []string{ref.BindingID},
		}}
		facts.Evidence.Accepted = []EvidenceFact{{
			ID: "ev-repair-1", Kind: EvidenceKindStateChange, DispatchID: "dispatch-repair", OperationID: "op-repair",
			Revision: "runtime-evidence-00000000000000000002", BindingRefs: []string{ref.BindingID}, CoverageWorkItemIDs: nil,
		}}
		executionKey := StableRuntimeOperationExecutionKey(facts.WorkspaceID, facts.RunID, "dispatch-repair", "op-repair")
		dispatch := RuntimeDispatchRecord{
			ID:               "dispatch-repair",
			CoverageBindings: []CoverageEvidenceBinding{valBinding},
			RepairCommitment: &RuntimeDispatchRepairCommitment{
				Purpose: RuntimeDispatchRepairPurposeConfirmedValidation,
				Closure: RuntimeRepairClosure{CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"}},
			},
			Candidate: RuntimeCandidate{StateChange: &StateChangeCandidate{Operations: []StateChangingOperation{{Operation: RuntimeOperation{
				ID: "op-repair", Kind: StepKindFileEdit, BindingRefs: []string{valBinding.ID}, TargetRefs: []string{"main.go"},
			}}}}},
			OperationExecutions: []RuntimeOperationExecutionRecord{{
				OperationID: "op-repair", ExecutionKey: executionKey, ExpectedEffectScope: RuntimeEffectWorkspaceDurable,
				State: OperationExecutionOwnerCommitted, Fence: 1, OwnerReceiptRef: "receipt-repair", OwnerReceiptHash: "receipt-hash-repair",
			}},
		}
		receipt := RuntimeOperationReceipt{
			ExecutionKey: executionKey, Fence: 1, OperationID: "op-repair", Outcome: RuntimeOperationOutcomeAccepted,
			ObservedEffectScope: RuntimeEffectWorkspaceDurable, Changed: true, TargetRefs: []string{"main.go"},
		}
		return facts, ref, dispatch, receipt
	}

	for _, reason := range []string{
		RuntimeCWIBindingRetirementValidationFailureInputConflict,
		RuntimeCWIBindingRetirementValidationFailureImplementationWorkReopened,
	} {
		facts, _, dispatch, receipt := baseFacts(reason, "runtime-evidence-00000000000000000003")
		if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(facts, nil, []RuntimeDispatchRecord{dispatch}, []RuntimeOperationReceipt{receipt}); err != nil {
			t.Fatalf("post-repair validation retirement (%s) rejected: %v", reason, err)
		}
	}

	// Catalog-refresh and read-only probe retirements must still be rejected even after a repair + fresh rejection.
	for _, reason := range []string{"binding depends on retired semantic catalog generation", "read-only execution lock probe"} {
		facts, _, dispatch, receipt := baseFacts(reason, "runtime-evidence-00000000000000000003")
		if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(facts, nil, []RuntimeDispatchRecord{dispatch}, []RuntimeOperationReceipt{receipt}); err == nil {
			t.Fatalf("expected retirement with reason %q to remain rejected", reason)
		}
	}

	// Pre-repair (older revision) rejection must not authorize retiring a binding after confirmed repair.
	factsOld, _, dispatchOld, receiptOld := baseFacts(RuntimeCWIBindingRetirementValidationFailureInputConflict, "runtime-evidence-00000000000000000001")
	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(factsOld, nil, []RuntimeDispatchRecord{dispatchOld}, []RuntimeOperationReceipt{receiptOld}); err == nil {
		t.Fatal("expected pre-repair rejection revision to remain rejected")
	}

	// Credited state_change evidence must never be exempted.
	factsCredited, _, dispatchCredited, receiptCredited := baseFacts(RuntimeCWIBindingRetirementValidationFailureInputConflict, "runtime-evidence-00000000000000000003")
	factsCredited.Evidence.Accepted[0].CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-1"}
	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(factsCredited, nil, []RuntimeDispatchRecord{dispatchCredited}, []RuntimeOperationReceipt{receiptCredited}); err == nil {
		t.Fatal("expected credited evidence to remain rejected")
	}

	// Accepted validation evidence under the binding must still block retirement.
	factsValAccepted, refVal, dispatchVal, receiptVal := baseFacts(RuntimeCWIBindingRetirementValidationFailureInputConflict, "runtime-evidence-00000000000000000003")
	factsValAccepted.Evidence.Accepted = append(factsValAccepted.Evidence.Accepted, EvidenceFact{
		ID: "ev-val-accepted", Kind: EvidenceKindValidation, Revision: "runtime-evidence-00000000000000000003", BindingRefs: []string{refVal.BindingID},
	})
	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(factsValAccepted, nil, []RuntimeDispatchRecord{dispatchVal}, []RuntimeOperationReceipt{receiptVal}); err == nil {
		t.Fatal("expected accepted validation evidence to block retirement")
	}

	// Ordinary non-repair StateChange CWI binding must remain blocked even if a rejection exists.
	factsOrdinary, _, dispatchOrdinary, receiptOrdinary := baseFacts(RuntimeCWIBindingRetirementValidationFailureInputConflict, "runtime-evidence-00000000000000000003")
	dispatchOrdinary.RepairCommitment = nil
	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(factsOrdinary, nil, []RuntimeDispatchRecord{dispatchOrdinary}, []RuntimeOperationReceipt{receiptOrdinary}); err == nil {
		t.Fatal("expected non-repair execution under retired binding to remain blocked")
	}

	// Missing committed zero-credit state_change evidence for the confirmed repair must remain rejected.
	factsMissingRepairFact, _, dispatchMissing, receiptMissing := baseFacts(RuntimeCWIBindingRetirementValidationFailureInputConflict, "runtime-evidence-00000000000000000003")
	factsMissingRepairFact.Evidence.Accepted = nil
	if err := ValidateRuntimeCWIBindingRetirementsAgainstExecution(factsMissingRepairFact, nil, []RuntimeDispatchRecord{dispatchMissing}, []RuntimeOperationReceipt{receiptMissing}); err == nil {
		t.Fatal("expected missing repair acceptance evidence to block retirement")
	}
}

func TestRuntimeCWIDeferredReopenWaveAndMultiWaveOrdering(t *testing.T) {
	b1 := RuntimeCWIBindingRef{BindingID: "b-1", BindingHash: "h-1", FocusID: "f-1", SemanticManifestHash: "m-1"}
	b2 := RuntimeCWIBindingRef{BindingID: "b-2", BindingHash: "h-2", FocusID: "f-2", SemanticManifestHash: "m-2"}
	facts := RuntimeFacts{
		DefinitionSeed: RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{
			{ID: "cwi-wave2-early", Order: 1},
			{ID: "cwi-wave1-mid", Order: 2},
			{ID: "cwi-wave1-synthetic", Order: 3},
			{ID: "cwi-active-rebind", Order: 4},
			{ID: "cwi-forward-late", Order: 5},
			{ID: "cwi-blocked-by-wave1", Order: 6},
		}},
		Coverage: []RuntimeCoverageItemFact{
			{
				ID:                     "cwi-wave2-early",
				State:                  RuntimeCoverageItemStateOpen,
				CWIConvergenceState:    RuntimeCWIConvergenceStateReopened,
				ReopenedByEvidenceRefs: []string{"obs-w1", "obs-w2"},
				ReopenLineage: []RuntimeCWIReopenLineage{
					{PreviousBindingRef: b1, TriggerRef: "obs-w1", Reason: "owner dependency observation no longer matches original evidence applicability"},
					{PreviousBindingRef: b2, TriggerRef: "dispatch-active-repair", Reason: "validation_failure_repair"},
					{PreviousBindingRef: b2, TriggerRef: "obs-w2", Reason: "owner dependency observation no longer matches original evidence applicability"},
				},
			},
			{
				ID:                     "cwi-wave1-mid",
				State:                  RuntimeCoverageItemStateOpen,
				CWIConvergenceState:    RuntimeCWIConvergenceStateReopened,
				ReopenedByEvidenceRefs: []string{"obs-w1"},
				ReopenLineage: []RuntimeCWIReopenLineage{
					{PreviousBindingRef: b1, TriggerRef: "obs-w1", Reason: "owner dependency observation no longer matches original evidence applicability"},
				},
			},
			{
				ID:                  "cwi-wave1-synthetic",
				State:               RuntimeCoverageItemStateOpen,
				CWIConvergenceState: RuntimeCWIConvergenceStateReopened,
			},
			{
				ID:                     "cwi-active-rebind",
				State:                  RuntimeCoverageItemStateOpen,
				CWIConvergenceState:    RuntimeCWIConvergenceStateReopened,
				ReopenedByEvidenceRefs: []string{"obs-old"},
				ReopenLineage: []RuntimeCWIReopenLineage{
					{PreviousBindingRef: b1, TriggerRef: "obs-old", Reason: "owner dependency observation no longer matches original evidence applicability"},
					{PreviousBindingRef: b2, TriggerRef: "dispatch-assess-active", Reason: "assessment_owner_fact_acquisition_settled"},
				},
			},
			{
				ID:                  "cwi-forward-late",
				State:               RuntimeCoverageItemStateOpen,
				CWIConvergenceState: RuntimeCWIConvergenceStateUnbound,
			},
			{
				ID:                              "cwi-blocked-by-wave1",
				State:                           RuntimeCoverageItemStateOpen,
				CWIConvergenceState:             RuntimeCWIConvergenceStateUnbound,
				PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-wave1-mid"},
			},
		},
	}

	if got := RuntimeCWIDeferredReopenWave(facts.Coverage[0]); got != 2 {
		t.Fatalf("wave2 row = %d, want 2", got)
	}
	if got := RuntimeCWIDeferredReopenWave(facts.Coverage[1]); got != 1 {
		t.Fatalf("wave1 row = %d, want 1", got)
	}
	if got := RuntimeCWIDeferredReopenWave(facts.Coverage[2]); got != 1 {
		t.Fatalf("synthetic reopened row = %d, want 1", got)
	}
	if got := RuntimeCWIDeferredReopenWave(facts.Coverage[3]); got != 0 {
		t.Fatalf("active rebind row = %d, want 0", got)
	}
	if got := RuntimeCWIDeferredReopenWave(facts.Coverage[4]); got != 0 {
		t.Fatalf("unbound row = %d, want 0", got)
	}

	eligible := RuntimeCWIsEligibleForPlanning(facts)
	want := []common.CoverageWorkItemID{
		"cwi-active-rebind",
		"cwi-forward-late",
		"cwi-wave1-mid",
		"cwi-wave1-synthetic",
		"cwi-wave2-early",
	}
	if len(eligible) != len(want) {
		t.Fatalf("eligible = %+v, want %+v", eligible, want)
	}
	for i := range want {
		if eligible[i] != want[i] {
			t.Fatalf("eligible[%d] = %q, want %q (full=%+v)", i, eligible[i], want[i], eligible)
		}
	}
}
