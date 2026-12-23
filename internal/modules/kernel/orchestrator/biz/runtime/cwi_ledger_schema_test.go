package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeCWITransitionsFailClosedWithoutCurrentLedger(t *testing.T) {
	facts := controllerFacts()
	facts.CWILedgerSchemaVersion = ""

	if _, err := settleRuntimeCWIsForCurrentFocus(facts); err == nil {
		t.Fatal("CWI facts without the current ledger were accepted by settlement")
	}
	if _, err := advanceRuntimeCWIFocus(facts); err == nil {
		t.Fatal("CWI facts without the current ledger were accepted by focus advance")
	}
	if _, _, err := reopenRuntimeCWIs(facts, []runtimeCWIReopenTrigger{{CoverageWorkItemID: "cwi-v2", TriggerRef: "receipt-1", Reason: "test"}}); err == nil {
		t.Fatal("CWI facts without the current ledger were accepted by reopen")
	}
}

func TestRuntimeAggregateRejectsMissingCurrentCWILedger(t *testing.T) {
	aggregate := stateChangeAggregate(t)
	aggregate.Facts.CWILedgerSchemaVersion = ""
	if err := aggregate.Validate(); err == nil || !strings.Contains(err.Error(), "canonical CWI ledger contract") {
		t.Fatalf("missing-ledger aggregate validation error = %v", err)
	}
}

func TestSemanticCWIFocusProjectionRebindsRepairAuthorityAcrossRetirementAndReseal(t *testing.T) {
	aggregate := stateChangeAggregate(t)
	facts := aggregate.Facts
	oldFocus := facts.Focus.Normalized()
	if len(oldFocus.CoverageEvidenceBindings) != 1 || facts.Coverage[0].CurrentBindingRef == nil {
		t.Fatalf("test fixture has no current CWI binding: %+v", facts)
	}

	// The repair state is valid authority for the current sealed focus. Both
	// semantic retirement and re-seal change that focus projection inside SM-2,
	// so neither transition may carry it into the new projection.
	facts.Repair = runtimecontract.RuntimeRepairLedger{
		FocusID:               oldFocus.ID,
		SliceID:               oldFocus.SliceID,
		RepairAttempts:        3,
		ValidationOnlyRetries: 1,
		NoProgressCount:       2,
		SignatureCounts:       []runtimecontract.RuntimeFailureSignatureCount{{Signature: "old-focus-gap", Count: 2}},
		LastCycleID:           "old-focus-cycle",
		ActiveGap: &runtimecontract.RuntimeAssessmentGap{
			CoverageWorkItemIDs:  []common.CoverageWorkItemID{"cwi-1"},
			MissingEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			Reason:               "old focus requires a repair",
		},
		Exhausted: true,
	}
	facts.RepairDirective = &runtimecontract.RuntimeRepairDirective{
		ID:                         "repair/old-focus",
		FocusID:                    oldFocus.ID,
		Trigger:                    runtimecontract.RuntimeRepairTriggerAssessmentGap,
		RequiredState:              runtimecontract.ConvergenceStateNeedStateChange,
		RequiredEffectScopes:       []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
		RequiredEvidenceKinds:      []string{runtimecontract.EvidenceKindStateChange},
		AllowedOperationKinds:      []string{runtimecontract.RuntimeBlockKindPatchApply},
		CoverageWorkItemIDs:        []common.CoverageWorkItemID{"cwi-1"},
		TargetRefs:                 []string{"main.go"},
		SupersedesEvidenceRevision: facts.EvidenceRevision,
	}

	previous := facts.Coverage[0].CurrentBindingRef.Clone()
	facts.Coverage[0].BindingRetirementLineage = append(facts.Coverage[0].BindingRetirementLineage, runtimecontract.RuntimeCWIBindingRetirementLineage{
		RetiredBindingRef: previous,
		CausationRef:      "test/no-effect-binding-retirement",
		Reason:            "test binding was never executed",
	})
	facts.Coverage[0].CurrentBindingRef = nil
	facts.Coverage[0].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStatePlanning
	retired, err := replaceRuntimeCWIFocusProjection(facts, []common.CoverageWorkItemID{"cwi-1"})
	if err != nil {
		t.Fatalf("retire current semantic binding projection: %v", err)
	}
	retired.ReconciliationContract = runtimecontract.RuntimeCWIReconciliationContract{}
	if err := runtimecontract.ValidateRuntimeCWILedger(retired); err != nil {
		t.Fatalf("validate explicit no-effect retirement: %v", err)
	}
	assertRuntimeRepairAuthorityRebound(t, retired, "semantic-pending/cwi-1")

	newFocus := oldFocus
	newFocus.ID = "focus-1-resealed"
	newBinding := oldFocus.CoverageEvidenceBindings[0].Clone()
	newBinding.ID = "binding/test/runtime/focus-1-resealed/cwi-1"
	newBinding.FocusID = newFocus.ID
	newBinding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(newBinding)
	newFocus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{newBinding}

	resealed, err := sealRuntimeCWIBindings(retired, "semantic-manifest-resealed", []runtimecontract.CoverageFocus{newFocus}, nil)
	if err != nil {
		t.Fatalf("re-seal current semantic binding: %v", err)
	}
	reconciliation, err := canonicalRuntimeCWIReconciliationContract(resealed)
	if err != nil {
		t.Fatalf("compile re-sealed canonical reconciliation contract: %v", err)
	}
	resealed.ReconciliationContract = reconciliation
	if err := runtimecontract.ValidateRuntimeCWILedger(resealed); err != nil {
		t.Fatalf("validate re-sealed CWI projection: %v", err)
	}
	assertRuntimeRepairAuthorityRebound(t, resealed, newFocus.ID)

	current := resealed.Coverage[0]
	if current.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound || current.CurrentBindingRef == nil ||
		current.CurrentBindingRef.FocusID != newFocus.ID || len(current.BindingLineage) != 2 {
		t.Fatalf("re-sealed canonical CWI row = %+v", current)
	}
}

func TestValidationFailureRepairSemanticRebindingClearsExecutionAuthorityThroughFocusReducer(t *testing.T) {
	aggregate := stateChangeAggregate(t)
	facts := aggregate.Facts
	predecessor := facts.Focus.Normalized()
	declaration := predecessor
	declaration.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
	declaration.RequireAssessment = true
	declaration.TargetRole = "definition-validation-target"
	declaration.TargetSelectorRef = "profile/workspace-deliverable"
	declaration.TargetSelectorOwnerRef = "test-profile"
	declaration.TargetSelectorSubjectRef = "dodItem"
	declaration.TargetSelectorCandidateRefs = []string{"new-validation-target.go"}
	declaration.ProspectiveTargetAllOfConstraintRefs = []string{"workspace-relative-path", "new-target-requires-owner-selector"}
	declaration.RequireTargetGrounding = true
	declaration.RequireExecutableBehaviorEvidence = true

	// Model the retired acquisition generation that caused the deployed
	// regression: its all-of declaration fields were copied into the pending
	// cursor even after target/selector fields were cleared.
	predecessor.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange}
	predecessor.RequireAssessment = false
	predecessor.TargetRefs = []string{"old-validation-target.go"}
	predecessor.ProspectiveTargetRefs = []string{"old-repair-target.go"}
	predecessor.TargetRole = "old-target-role"
	predecessor.TargetDiscoverySources = []string{runtimecontract.RuntimeValidationDiscoverySourceWorkspaceManifest}
	predecessor.TargetSelectorRef = "old-operation-selector"
	predecessor.TargetSelectorOwnerRef = "old-owner"
	predecessor.TargetSelectorSubjectRef = "old-subject"
	predecessor.TargetSelectorCandidateRefs = []string{"old-repair-target.go"}
	predecessor.ProspectiveTargetAllOfConstraintRefs = []string{"workspace-relative-path", "new-target-requires-owner-selector"}
	predecessor.RequireTargetGrounding = true
	predecessor.RequireExecutableBehaviorEvidence = true
	predecessor.AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
	predecessor.AcceptedOperationVariants = []runtimecontract.RuntimeOperationVariantRef{{Kind: runtimecontract.RuntimeBlockKindManagedValidationSession, VariantID: "old-validation"}}
	predecessor.ValidationRecipeID = "old-validation-recipe"
	predecessor.RequiredCheckRefs = []string{"old-validation-check"}
	convergence := runtimeValidationFailureRepairConvergenceForTest(1)
	facts.Focus = predecessor
	facts.DefinitionFocuses = runtimecontract.CompileRuntimeDefinitionFocuses([]runtimecontract.CoverageFocus{declaration})
	facts.DefinitionFocuses[0].ValidationFailureRepairConvergence = &convergence
	facts.DefinitionFocuses = runtimecontract.NormalizeRuntimeDefinitionFocuses(facts.DefinitionFocuses)

	if len(facts.Coverage) != 1 || facts.Coverage[0].CurrentBindingRef == nil {
		t.Fatalf("test fixture has no current binding: %+v", facts.Coverage)
	}
	previous := facts.Coverage[0].CurrentBindingRef.Clone()
	facts.Coverage[0].ReopenLineage = append(facts.Coverage[0].ReopenLineage, runtimecontract.RuntimeCWIReopenLineage{
		PreviousBindingRef: previous,
		TriggerRef:         "validation/rejected",
		Reason:             runtimeCWIReopenReasonValidationFailureRepairRequired,
	})
	facts.Coverage[0].CurrentBindingRef = nil
	facts.Coverage[0].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateReopened
	facts.Coverage[0].State = runtimecontract.RuntimeCoverageItemStateOpen

	projected, err := replaceRuntimeCWIFocusProjectionForSemanticRebinding(facts, []common.CoverageWorkItemID{"cwi-1"})
	if err != nil {
		t.Fatalf("project validation-failure semantic rebinding: %v", err)
	}
	got := projected.Focus
	expected := projected.DefinitionFocuses[0].RuntimeFocusSeed()
	expected.ID = "semantic-pending/cwi-1"
	expected.CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-1"}
	expected = expected.Normalized()
	if !runtimecontract.SameRuntimeCoverageFocus(got, expected) {
		t.Fatalf("semantic rebinding projection differs from Definition seed:\n got=%+v\nwant=%+v", got, expected)
	}
	if len(got.RequiredEvidenceKinds) != 1 || got.RequiredEvidenceKinds[0] != runtimecontract.EvidenceKindValidation || !got.RequireAssessment ||
		len(got.ProspectiveTargetAllOfConstraintRefs) != 0 || got.RequireTargetGrounding ||
		len(projected.DefinitionFocuses) != 1 ||
		projected.DefinitionFocuses[0].ValidationFailureRepairConvergence == nil ||
		projected.DefinitionFocuses[0].ValidationFailureRepairConvergence.ID != convergence.ID {
		t.Fatalf("semantic rebinding did not restore the minimal terminal cursor: focus=%+v definitions=%+v", got, projected.DefinitionFocuses)
	}
	definition := projected.DefinitionFocuses[0]
	if !definition.RequireTargetGrounding || !definition.RequireExecutableBehaviorEvidence ||
		!runtimecontract.SameRuntimeProspectiveTargetAllOfConstraintRefs(
			definition.ProspectiveTargetAllOfConstraintRefs,
			[]string{"new-target-requires-owner-selector", "workspace-relative-path"},
		) {
		t.Fatalf("semantic rebinding changed immutable Definition all-of declaration: %+v", definition)
	}
	if err := validateRuntimeCWISemanticRebindingFocusProjections(projected); err != nil {
		t.Fatalf("Definition-seeded semantic rebinding projection failed owner invariant: %v", err)
	}
	leaked := projected
	leaked.Focus = runtimeCWIPendingFocus(predecessor, "cwi-1")
	if err := validateRuntimeCWISemanticRebindingFocusProjections(leaked); err == nil ||
		!strings.Contains(err.Error(), "differs from immutable Definition seed") {
		t.Fatalf("semantic rebinding owner invariant accepted predecessor authority: %v", err)
	}

	missingDefinition := facts
	missingDefinition.DefinitionFocuses = nil
	if _, err := replaceRuntimeCWIFocusProjectionForSemanticRebinding(missingDefinition, []common.CoverageWorkItemID{"cwi-1"}); err == nil ||
		!strings.Contains(err.Error(), "has no immutable Definition focus") {
		t.Fatalf("semantic rebinding without Definition focus error = %v", err)
	}
	duplicateDefinition := facts
	duplicateDefinition.DefinitionFocuses = append(
		runtimecontract.CloneRuntimeDefinitionFocuses(facts.DefinitionFocuses),
		facts.DefinitionFocuses[0].Clone(),
	)
	if _, err := replaceRuntimeCWIFocusProjectionForSemanticRebinding(duplicateDefinition, []common.CoverageWorkItemID{"cwi-1"}); err == nil ||
		!strings.Contains(err.Error(), "multiple Definition focus declarations") {
		t.Fatalf("semantic rebinding with duplicate Definition focus error = %v", err)
	}
}

func TestSemanticCWISealRejectsReactivationOfReopenedBinding(t *testing.T) {
	aggregate := stateChangeAggregate(t)
	facts := aggregate.Facts
	oldFocus := facts.Focus.Normalized()
	previous := facts.Coverage[0].CurrentBindingRef.Clone()
	facts.Coverage[0].ReopenLineage = append(facts.Coverage[0].ReopenLineage, runtimecontract.RuntimeCWIReopenLineage{
		PreviousBindingRef: previous,
		TriggerRef:         "assessment/owner-fact-open",
		Reason:             runtimeCWIReopenReasonOwnerFactPostcondition,
	})
	facts.Coverage[0].CurrentBindingRef = nil
	facts.Coverage[0].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateReopened
	facts.Coverage[0].State = runtimecontract.RuntimeCoverageItemStateOpen

	pending, err := replaceRuntimeCWIFocusProjection(facts, []common.CoverageWorkItemID{"cwi-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sealRuntimeCWIBindings(pending, previous.SemanticManifestHash, []runtimecontract.CoverageFocus{oldFocus}, nil); err == nil ||
		!strings.Contains(err.Error(), "cannot reactivate historical binding") {
		t.Fatalf("reopened binding reactivation error = %v", err)
	}
}

func assertRuntimeRepairAuthorityRebound(t *testing.T, facts runtimecontract.RuntimeFacts, focusID string) {
	t.Helper()
	ledger := facts.Repair
	if facts.Focus.ID != focusID || ledger.FocusID != focusID || ledger.SliceID != facts.Focus.SliceID ||
		ledger.RepairAttempts != 0 || ledger.ValidationOnlyRetries != 0 || ledger.NoProgressCount != 0 ||
		len(ledger.SignatureCounts) != 0 || ledger.LastCycleID != "" || ledger.ActiveGap != nil || ledger.Exhausted ||
		facts.RepairDirective != nil {
		t.Fatalf("focus projection retained predecessor repair authority: facts=%+v", facts)
	}
}

func TestEligibleFocusProjectionSelectsLaterEligibleCWIAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	repository := &controllerRepository{}
	controller, err := NewRuntimeController(repository)
	if err != nil {
		t.Fatal(err)
	}
	facts := controllerFacts()
	blocked := facts.Focus.Normalized()
	blocked.ID = "focus-blocked"
	blocked.CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-v2"}
	later := blocked
	later.ID = "focus-later"
	later.CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-later"}
	gate := blocked
	gate.ID = "focus-gate"
	gate.CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-gate"}
	facts.Focus = blocked
	facts.RemainingFocuses = []runtimecontract.CoverageFocus{later, gate}
	facts.Coverage[0].PrerequisiteCoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-gate"}
	facts.Coverage = append(facts.Coverage,
		runtimecontract.RuntimeCoverageItemFact{ID: "cwi-later", SliceID: "slice-v2", SourceScope: "dodItem", SourceID: "dod-later", TargetText: "later", State: runtimecontract.RuntimeCoverageItemStateOpen},
		runtimecontract.RuntimeCoverageItemFact{ID: "cwi-gate", SliceID: "slice-v2", SourceScope: "dodItem", SourceID: "dod-gate", TargetText: "gate", State: runtimecontract.RuntimeCoverageItemStateOpen},
	)
	facts.DefinitionSeed.CoverageItems[0].PrerequisiteCoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-gate"}
	facts.DefinitionSeed.CoverageItems = append(facts.DefinitionSeed.CoverageItems,
		runtimecontract.RuntimeCoverageItem{ID: "cwi-later", SliceID: "slice-v2", SourceScope: "dodItem", SourceID: "dod-later", TargetText: "later", Order: 2},
		runtimecontract.RuntimeCoverageItem{ID: "cwi-gate", SliceID: "slice-v2", SourceScope: "dodItem", SourceID: "dod-gate", TargetText: "gate", Order: 3})
	facts.Slices[0].CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-v2", "cwi-later", "cwi-gate"}
	facts.DefinitionSeed.Slices = facts.Slices
	facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(facts.DefinitionSeed)
	facts.DefinitionFocuses = runtimeTestDefinitionFocuses(facts)
	definition := runtimecontract.RuntimeDefinitionContext{StartupInputHash: "startup-input-test",
		Revision: facts.DefinitionRevision, GoalID: "goal-neutral", GoalDefinition: "complete the neutral goal",
		DoDID: "dod-neutral", DoDDefinition: "all neutral coverage is satisfied", CapabilityContract: []string{"neutral-capability"},
	}
	initialized, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{
		Kind: RuntimeInternalEventActivationObserved, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Activation: &RuntimeInternalActivationPayload{ActivationFacts: &facts, ActivationDefinition: &definition},
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{Kind: RuntimeInternalEventEligibleFocusProjected, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Authority: &RuntimeInternalAuthorityPayload{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Aggregate.Facts.Focus.CoverageWorkItemIDs[0] != "cwi-later" {
		t.Fatalf("projected focus = %+v", result.Aggregate.Facts.Focus)
	}
	if initialized.Aggregate.StateRevision >= result.Aggregate.StateRevision {
		t.Fatalf("projection did not commit a new revision: before=%d after=%d", initialized.Aggregate.StateRevision, result.Aggregate.StateRevision)
	}
	duplicate, err := controller.ApplyInternalEvent(ctx, RuntimeInternalEvent{Kind: RuntimeInternalEventEligibleFocusProjected, Scope: RuntimeInternalEventScope{WorkspaceID: facts.WorkspaceID, RunID: facts.RunID}, Authority: &RuntimeInternalAuthorityPayload{}})
	if err != nil {
		t.Fatal(err)
	}
	if duplicate.Aggregate.StateRevision != result.Aggregate.StateRevision {
		t.Fatalf("duplicate projection revision = %d, want %d", duplicate.Aggregate.StateRevision, result.Aggregate.StateRevision)
	}
}

func TestCurrentRuntimeCWIOrderFromSemanticLineageDropsOnlySettledPredecessor(t *testing.T) {
	settledRef := runtimecontract.RuntimeCWIBindingRef{
		BindingID: "binding-settled", BindingHash: "hash-settled", FocusID: "focus-settled", SemanticManifestHash: "manifest-order",
	}
	facts := runtimecontract.RuntimeFacts{
		DefinitionSeed: runtimecontract.RuntimeDefinitionSeed{CoverageItems: []runtimecontract.RuntimeCoverageItem{
			{ID: "cwi-settled", Order: 1}, {ID: "cwi-next", Order: 2}, {ID: "cwi-blocked", Order: 3},
		}},
		Coverage: []runtimecontract.RuntimeCoverageItemFact{
			{ID: "cwi-settled", State: runtimecontract.RuntimeCoverageItemStateSatisfied, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateSettled, CurrentBindingRef: &settledRef},
			{ID: "cwi-next", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStatePlanning},
			{ID: "cwi-blocked", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStatePlanning, PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-next"}},
		},
	}

	manifest := runtimecontract.RuntimeSemanticPlanManifest{Hash: "manifest-order"}
	order, changed, err := currentRuntimeCWIOrderFromSemanticLineage(facts, manifest, []common.CoverageWorkItemID{"cwi-settled", "cwi-next"})
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 1 || order[0] != "cwi-next" || len(changed) != 0 {
		t.Fatalf("current semantic order = %+v, want only cwi-next", order)
	}

	if _, _, err := currentRuntimeCWIOrderFromSemanticLineage(facts, manifest, []common.CoverageWorkItemID{"cwi-settled", "cwi-blocked", "cwi-next"}); err == nil || !strings.Contains(err.Error(), "non-settled ineligible") {
		t.Fatalf("blocked historical order error = %v", err)
	}
	_, changed, err = currentRuntimeCWIOrderFromSemanticLineage(facts, manifest, []common.CoverageWorkItemID{"cwi-settled"})
	if err != nil || len(changed) != 1 || changed[0] != "cwi-next" {
		t.Fatalf("new eligible closure change = %+v, error = %v", changed, err)
	}
}

func TestCurrentRuntimeCWIOrderFromSemanticLineageScopesSingleCWIGenerations(t *testing.T) {
	facts := runtimecontract.RuntimeFacts{
		DefinitionSeed: runtimecontract.RuntimeDefinitionSeed{CoverageItems: []runtimecontract.RuntimeCoverageItem{
			{ID: "cwi-001", Order: 1}, {ID: "cwi-002", Order: 2}, {ID: "cwi-003", Order: 3},
		}},
		Coverage: []runtimecontract.RuntimeCoverageItemFact{
			{ID: "cwi-001", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateReopened},
			{ID: "cwi-002", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStatePlanning},
			{ID: "cwi-003", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStatePlanning},
		},
	}
	repairManifest := runtimecontract.RuntimeSemanticPlanManifest{
		Hash:          "manifest-repair-cwi-001",
		CoverageItems: []runtimecontract.RuntimeCoverageItem{{ID: "cwi-001"}},
		ProofObligations: []runtimecontract.RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-001", ValidationFailureRepair: &runtimecontract.RuntimeSemanticValidationFailureRepair{FailureSignature: "validation-failure-001"},
		}},
	}
	order, changed, err := currentRuntimeCWIOrderFromSemanticLineage(facts, repairManifest, []common.CoverageWorkItemID{"cwi-001"})
	if err != nil || len(order) != 1 || order[0] != "cwi-001" || len(changed) != 0 {
		t.Fatalf("repair generation closure = order=%v changed=%v err=%v", order, changed, err)
	}
	workManifest := runtimecontract.RuntimeSemanticPlanManifest{
		Hash:          "manifest-work-cwi-001",
		CoverageItems: []runtimecontract.RuntimeCoverageItem{{ID: "cwi-001"}},
		ProofObligations: []runtimecontract.RuntimeSemanticProofObligation{{
			CoverageWorkItemID: "cwi-001", ImplementationWork: &runtimecontract.RuntimeSemanticImplementationWork{},
		}},
	}
	order, changed, err = currentRuntimeCWIOrderFromSemanticLineage(facts, workManifest, []common.CoverageWorkItemID{"cwi-001"})
	if err != nil || len(order) != 1 || order[0] != "cwi-001" || len(changed) != 0 {
		t.Fatalf("implementation-work generation closure = order=%v changed=%v err=%v", order, changed, err)
	}

	// Ordinary generations also keep their complete original task scope;
	// unrelated ready branches do not invalidate an in-progress frontier.
	normalManifest := runtimecontract.RuntimeSemanticPlanManifest{Hash: "manifest-normal-cwi-001", CoverageItems: []runtimecontract.RuntimeCoverageItem{{ID: "cwi-001"}}}
	_, changed, err = currentRuntimeCWIOrderFromSemanticLineage(facts, normalManifest, []common.CoverageWorkItemID{"cwi-001"})
	if err != nil || len(changed) != 0 {
		t.Fatalf("normal generation closure change = %v err=%v", changed, err)
	}

	if _, _, err := currentRuntimeCWIOrderFromSemanticLineage(facts, repairManifest, []common.CoverageWorkItemID{"cwi-001", "cwi-001"}); err == nil || !strings.Contains(err.Error(), "duplicates coverage") {
		t.Fatalf("duplicate repair semantic order error = %v", err)
	}
}

func TestCurrentRuntimeCWIOrderFromSemanticLineageRetainsCurrentGenerationBoundQueueMember(t *testing.T) {
	oldBinding := runtimecontract.CoverageEvidenceBinding{
		ID: "binding-current", CoverageWorkItemID: "cwi-current", FocusID: "focus-current", DefinitionRevision: "definition-1",
		Proofs:     []runtimecontract.CoverageEvidenceProof{{EvidenceKind: runtimecontract.EvidenceKindValidation, AllowedOperationKinds: []string{runtimecontract.StepKindMCPToolCall}, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectNone}, ValidationRecipeID: "recipe/current", RequiredCheckRefs: []string{"recipe/current"}}},
		TargetRefs: []string{"target-current"}, DeclarationRef: "dod/current",
	}.Normalized()
	oldBinding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(oldBinding)
	reboundBinding := runtimecontract.CoverageEvidenceBinding{
		ID: "binding-rebound", CoverageWorkItemID: "cwi-rebound", FocusID: "focus-rebound", DefinitionRevision: "definition-1",
		Proofs:     []runtimecontract.CoverageEvidenceProof{{EvidenceKind: runtimecontract.EvidenceKindValidation, AllowedOperationKinds: []string{runtimecontract.StepKindMCPToolCall}, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectNone}, ValidationRecipeID: "recipe/rebound", RequiredCheckRefs: []string{"recipe/rebound"}}},
		TargetRefs: []string{"target-rebound"}, DeclarationRef: "dod/rebound",
	}.Normalized()
	reboundBinding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(reboundBinding)
	oldRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(oldBinding, "manifest-previous")
	reboundRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(reboundBinding, "manifest-current")
	facts := runtimecontract.RuntimeFacts{
		DefinitionSeed:   runtimecontract.RuntimeDefinitionSeed{CoverageItems: []runtimecontract.RuntimeCoverageItem{{ID: "cwi-current", Order: 1}, {ID: "cwi-rebound", Order: 2}}},
		Focus:            runtimecontract.CoverageFocus{ID: oldBinding.FocusID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-current"}, CoverageEvidenceBindings: []runtimecontract.CoverageEvidenceBinding{oldBinding}},
		RemainingFocuses: []runtimecontract.CoverageFocus{{ID: reboundBinding.FocusID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-rebound"}, CoverageEvidenceBindings: []runtimecontract.CoverageEvidenceBinding{reboundBinding}}},
		Coverage: []runtimecontract.RuntimeCoverageItemFact{
			{ID: "cwi-current", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateBound, CurrentBindingRef: &oldRef},
			{ID: "cwi-rebound", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateBound, CurrentBindingRef: &reboundRef},
		},
	}

	currentManifest := runtimecontract.RuntimeSemanticPlanManifest{Hash: "manifest-current"}
	order, changed, err := currentRuntimeCWIOrderFromSemanticLineage(facts, currentManifest, []common.CoverageWorkItemID{"cwi-rebound"})
	if err != nil || len(order) != 1 || order[0] != "cwi-rebound" || len(changed) != 0 {
		t.Fatalf("current-generation bound lineage = %+v, changed=%+v, error=%v", order, changed, err)
	}
	if pending := runtimeCWIPlanningMembersOfSemanticOrder(facts, order); len(pending) != 0 {
		t.Fatalf("already-bound semantic order leaked into planning projection: %+v", pending)
	}
	if _, _, err := currentRuntimeCWIOrderFromSemanticLineage(facts, runtimecontract.RuntimeSemanticPlanManifest{Hash: "manifest-stale"}, []common.CoverageWorkItemID{"cwi-rebound"}); err == nil || !strings.Contains(err.Error(), "non-settled ineligible") {
		t.Fatalf("stale bound semantic lineage error = %v", err)
	}
	drifted := facts
	drifted.RemainingFocuses = append([]runtimecontract.CoverageFocus(nil), facts.RemainingFocuses...)
	driftedFocus := drifted.RemainingFocuses[0]
	driftedFocus.CoverageEvidenceBindings = append([]runtimecontract.CoverageEvidenceBinding(nil), driftedFocus.CoverageEvidenceBindings...)
	driftedFocus.CoverageEvidenceBindings[0].TargetRefs = []string{"target-drift"}
	drifted.RemainingFocuses[0] = driftedFocus
	if _, _, err := currentRuntimeCWIOrderFromSemanticLineage(drifted, currentManifest, []common.CoverageWorkItemID{"cwi-rebound"}); err == nil || !strings.Contains(err.Error(), "non-settled ineligible") {
		t.Fatalf("drifted bound semantic lineage error = %v", err)
	}
	completed := facts
	completed.RemainingFocuses = nil
	completed.CompletedFocuses = []runtimecontract.CoverageFocus{facts.RemainingFocuses[0]}
	if _, _, err := currentRuntimeCWIOrderFromSemanticLineage(completed, currentManifest, []common.CoverageWorkItemID{"cwi-rebound"}); err == nil || !strings.Contains(err.Error(), "non-settled ineligible") {
		t.Fatalf("completed bound semantic lineage error = %v", err)
	}
	blocked := facts
	blocked.Coverage = append([]runtimecontract.RuntimeCoverageItemFact(nil), facts.Coverage...)
	blocked.Coverage[1].PrerequisiteCoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-current"}
	if _, _, err := currentRuntimeCWIOrderFromSemanticLineage(blocked, currentManifest, []common.CoverageWorkItemID{"cwi-rebound"}); err == nil || !strings.Contains(err.Error(), "non-settled ineligible") {
		t.Fatalf("bound lineage with reopened prerequisite error = %v", err)
	}
}

func TestReplaceRuntimeCWIFocusProjectionAppendsRequeuedBehindRemaining(t *testing.T) {
	settledBinding := runtimecontract.CoverageEvidenceBinding{
		ID: "binding-settled", CoverageWorkItemID: "cwi-reopened", FocusID: "focus-reopened", DefinitionRevision: "definition-1",
		Proofs:     []runtimecontract.CoverageEvidenceProof{{EvidenceKind: runtimecontract.EvidenceKindValidation, AllowedOperationKinds: []string{runtimecontract.StepKindMCPToolCall}, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectNone}, ValidationRecipeID: "recipe/reopened", RequiredCheckRefs: []string{"recipe/reopened"}}},
		TargetRefs: []string{"target-reopened"}, DeclarationRef: "dod/reopened",
	}.Normalized()
	settledBinding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(settledBinding)
	facts := runtimecontract.RuntimeFacts{
		DefinitionRevision:     "definition-1",
		CWILedgerSchemaVersion: runtimecontract.RuntimeCWILedgerSchemaCurrent,
		DefinitionSeed: runtimecontract.RuntimeDefinitionSeed{CoverageItems: []runtimecontract.RuntimeCoverageItem{
			{ID: "cwi-current", Order: 1},
			{ID: "cwi-forward-1", Order: 2},
			{ID: "cwi-reopened", Order: 3},
		}},
		Focus:            runtimecontract.CoverageFocus{ID: "focus-current", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-current"}},
		RemainingFocuses: []runtimecontract.CoverageFocus{{ID: "focus-forward-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-forward-1"}}},
		CompletedFocuses: []runtimecontract.CoverageFocus{{ID: settledBinding.FocusID, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-reopened"}, CoverageEvidenceBindings: []runtimecontract.CoverageEvidenceBinding{settledBinding}}},
		Coverage: []runtimecontract.RuntimeCoverageItemFact{
			{ID: "cwi-current", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateUnbound, FocusID: "focus-current"},
			{ID: "cwi-forward-1", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateUnbound, FocusID: "focus-forward-1"},
			{ID: "cwi-reopened", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateReopened, FocusID: settledBinding.FocusID},
		},
	}

	projected, err := replaceRuntimeCWIFocusProjection(facts, []common.CoverageWorkItemID{"cwi-reopened"})
	if err != nil {
		t.Fatalf("replaceRuntimeCWIFocusProjection: %v", err)
	}
	if len(projected.RemainingFocuses) != 2 ||
		projected.RemainingFocuses[0].CoverageWorkItemIDs[0] != "cwi-forward-1" ||
		projected.RemainingFocuses[1].CoverageWorkItemIDs[0] != "cwi-reopened" {
		t.Fatalf("RemainingFocuses order = %+v, want [cwi-forward-1, cwi-reopened]", projected.RemainingFocuses)
	}
}

func TestSealRuntimeCWIBindingsPreservesUnselectedReopenedAndOutOfScopeUnbound(t *testing.T) {
	base := stateChangeAggregate(t)
	facts := base.Facts.Normalized()
	oldBinding := facts.Focus.CoverageEvidenceBindings[0].Clone()
	// Make cwi-1 Unbound/Open as the active focus ready to receive a new sealed binding,
	// while adding:
	// - cwi-pending: Unbound, included in generation pending focuses -> transitions to Planning
	// - cwi-reopened: Reopened (deferred), not selected -> MUST remain Reopened
	// - cwi-later-slice: Unbound, outside pending focuses -> MUST remain Unbound
	facts.Coverage[0].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStatePlanning
	facts.Coverage[0].State = runtimecontract.RuntimeCoverageItemStateOpen
	facts.Coverage[0].CurrentBindingRef = nil
	facts.Coverage[0].BindingLineage = nil
	facts.Focus = runtimecontract.CoverageFocus{
		ID:                    "semantic-pending/cwi-1",
		SliceID:               "slice-1",
		CoverageWorkItemIDs:   []common.CoverageWorkItemID{"cwi-1"},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
		AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindPatchApply},
		TargetRefs:            []string{"main.go"},
	}

	reopenedPriorRef := runtimecontract.RuntimeCWIBindingRef{
		BindingID: "binding-reopened-prior", BindingHash: "hash-reopened-prior",
		FocusID: "focus-reopened-prior", SemanticManifestHash: "manifest-prior",
	}
	facts.Coverage = append(facts.Coverage,
		runtimecontract.RuntimeCoverageItemFact{
			ID: "cwi-pending", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-pending",
			State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateUnbound,
			FocusID: "focus-pending",
		},
		runtimecontract.RuntimeCoverageItemFact{
			ID: "cwi-reopened", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-reopened",
			State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateReopened,
			FocusID:                "semantic-pending/cwi-reopened",
			BindingLineage:         []runtimecontract.RuntimeCWIBindingRef{reopenedPriorRef},
			ReopenedByEvidenceRefs: []string{"obs-stale-reopen"},
			ReopenLineage: []runtimecontract.RuntimeCWIReopenLineage{{
				PreviousBindingRef: reopenedPriorRef,
				TriggerRef:         "obs-stale-reopen",
				Reason:             "owner dependency observation no longer matches original evidence applicability",
			}},
		},
		runtimecontract.RuntimeCoverageItemFact{
			ID: "cwi-later-slice", SliceID: "slice-2", SourceScope: "dodItem", SourceID: "dod-later",
			State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateUnbound,
			FocusID: "focus-later-slice",
		},
	)
	facts.RemainingFocuses = []runtimecontract.CoverageFocus{
		{ID: "focus-pending", SliceID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-pending"}},
		{ID: "semantic-pending/cwi-reopened", SliceID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-reopened"}},
		{ID: "focus-later-slice", SliceID: "slice-2", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-later-slice"}},
	}

	newBinding := oldBinding.Clone()
	newBinding.ID = "binding/test/runtime/semantic-focus-cwi-1/cwi-1"
	newBinding.FocusID = "semantic-focus-cwi-1"
	newBinding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(newBinding)
	sealedFocus := runtimecontract.CoverageFocus{
		ID: "semantic-focus-cwi-1", SliceID: "slice-1",
		CoverageWorkItemIDs:      []common.CoverageWorkItemID{"cwi-1"},
		RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindStateChange},
		AcceptedStepKinds:        []string{runtimecontract.RuntimeBlockKindPatchApply},
		TargetRefs:               []string{"main.go"},
		CoverageEvidenceBindings: []runtimecontract.CoverageEvidenceBinding{newBinding},
	}
	pendingFocuses := []runtimecontract.CoverageFocus{
		{ID: "semantic-pending/cwi-pending", SliceID: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-pending"}},
	}

	sealed, err := sealRuntimeCWIBindings(facts, "manifest-new", []runtimecontract.CoverageFocus{sealedFocus}, pendingFocuses)
	if err != nil {
		t.Fatalf("sealRuntimeCWIBindings: %v", err)
	}
	byID := runtimeCoverageByID(sealed.Coverage)
	if byID["cwi-1"].CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound {
		t.Fatalf("selected cwi-1 state = %s, want bound", byID["cwi-1"].CWIConvergenceState)
	}
	if byID["cwi-pending"].CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStatePlanning {
		t.Fatalf("pending cwi-pending state = %s, want planning", byID["cwi-pending"].CWIConvergenceState)
	}
	if byID["cwi-reopened"].CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened {
		t.Fatalf("unselected cwi-reopened state = %s, want reopened (must never be washed to planning)", byID["cwi-reopened"].CWIConvergenceState)
	}
	if byID["cwi-later-slice"].CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateUnbound {
		t.Fatalf("out-of-scope cwi-later-slice state = %s, want unbound", byID["cwi-later-slice"].CWIConvergenceState)
	}
}

func TestAdvanceRuntimeCWIFocusAfterSingletonAlignsWithRetainedSliceOrder(t *testing.T) {
	ctx := context.Background()
	catalog, prerequisite, observation := semanticPlanningCatalogFixture()
	facts := controllerFacts()
	slice1 := "slice-1"
	slice2 := "slice-2"
	facts.DefinitionSeed.CoverageItems = []runtimecontract.RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", Order: 1},
		{ID: "cwi-002", SliceID: slice2, SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", Order: 2},
		{ID: "cwi-003", SliceID: slice2, SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", Order: 3},
	}
	facts.Slices = []runtimecontract.RuntimeAcceptanceSlice{
		{ID: slice1, Title: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}},
		{ID: slice2, Title: "slice-2", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-002", "cwi-003"}},
	}
	facts.DefinitionSeed.Slices = facts.Slices
	facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(facts.DefinitionSeed)

	facts.Focus = runtimecontract.CoverageFocus{
		ID: "focus-001", SliceID: slice1, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, AcceptedStepKinds: []string{runtimecontract.StepKindFileWrite},
		TargetRefs: []string{"target.txt"},
	}
	facts.RemainingFocuses = []runtimecontract.CoverageFocus{
		{ID: "focus-002", SliceID: slice2, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-002"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, AcceptedStepKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
		{ID: "focus-003", SliceID: slice2, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-003"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, AcceptedStepKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
	}
	facts.CompletedFocuses = nil
	facts.Coverage = []runtimecontract.RuntimeCoverageItemFact{
		{ID: "cwi-001", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", State: runtimecontract.RuntimeCoverageItemStateOpen, FocusID: "focus-001"},
		{ID: "cwi-002", SliceID: slice2, SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", State: runtimecontract.RuntimeCoverageItemStateOpen, FocusID: "focus-002"},
		{ID: "cwi-003", SliceID: slice2, SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", State: runtimecontract.RuntimeCoverageItemStateOpen, FocusID: "focus-003"},
	}
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	facts.DefinitionFocuses = runtimeTestDefinitionFocuses(facts)

	repo := &controllerRepository{}
	controller, err := NewRuntimeController(repo)
	if err != nil {
		t.Fatal(err)
	}
	def := controllerDefinition()
	agg, err := controller.initialize(ctx, facts, def, nil)
	if err != nil {
		t.Fatal(err)
	}
	singletonManifest, err := CompileRuntimeSemanticManifest(agg)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(singleton): %v", err)
	}
	singletonOrder, ok := runtimecontract.CompileRuntimeSingletonCoverageOrder(singletonManifest)
	if !ok {
		t.Fatal("expected singleton order compile")
	}
	proposal := runtimecontract.RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-001", OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKind: runtimecontract.StepKindFileWrite,
		Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"}},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
		DeclarationRef: runtimeTestSemanticDeclarationRef(singletonManifest, "cwi-001"),
	}
	feasibility := runtimecontract.RuntimeSemanticProofFeasibility{
		SchemaVersion: runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: singletonManifest.Hash, DefinitionSeedHash: singletonManifest.DefinitionSeedHash,
		CoverageWorkItemID: "cwi-001", ProposalHash: runtimecontract.StableRuntimeSemanticProofProposalHash(proposal),
		OwnerModuleID: runtimecontract.RuntimeModuleFile, CatalogSnapshotID: catalog.SnapshotID, Status: runtimecontract.RuntimeSemanticFeasibilityFeasible,
		ObservedRevision: catalog.ObservedRevision, TargetRefs: []string{"target.txt"},
	}
	agg = sealFirstTwoItemSemanticBatch(t, controller, agg, singletonManifest, singletonOrder, []runtimecontract.RuntimeSemanticProofProposal{proposal}, []runtimecontract.RuntimeSemanticProofFeasibility{feasibility})

	// Record a historical ordinary order for slice-2 that intentionally ranks cwi-003 ahead of cwi-002.
	priorSlice2Manifest, err := runtimecontract.CompileRuntimeSemanticPlanManifestForCoverage(
		agg.Facts.WorkspaceID, agg.Facts.RunID, def, agg.Facts.DefinitionSeed, agg.Facts.DefinitionFocuses,
		agg.Facts.Activation.ExecutionContract, agg.Facts.Resources.OperationAdmissibilities,
		[]common.CoverageWorkItemID{"cwi-002", "cwi-003"},
	)
	if err != nil {
		t.Fatalf("priorSlice2Manifest: %v", err)
	}
	priorSlice2Order := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:  priorSlice2Manifest.Hash, DefinitionSeedHash: priorSlice2Manifest.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-003", "cwi-002"},
	}
	agg.SemanticPlanning.History = []runtimecontract.RuntimeSemanticPlanningGeneration{{
		RetiredAtStateRevision: 1,
		Reason:                 runtimecontract.RuntimeSemanticPlanningRetirementCatalogRefresh,
		InvalidationSignatures: []string{"catalog-refresh-prior"},
		PrerequisiteIDs:        []string{prerequisite.ID},
		Snapshot: runtimecontract.RuntimeSemanticPlanningLedger{
			SchemaVersion:         runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:                 runtimecontract.RuntimeSemanticPlanningOrderAccepted,
			DefinitionSeedHash:    priorSlice2Manifest.DefinitionSeedHash,
			Manifest:              &priorSlice2Manifest,
			StablePrefixHash:      "prior-slice2-prefix",
			LogicalRequestID:      "prior-slice2-req",
			CoverageOrderDocument: &priorSlice2Order,
			Document:              &priorSlice2Order,
			DocumentHash:          runtimecontract.StableRuntimeSemanticPlanDocumentHash(priorSlice2Order),
			PendingCoverageIDs:    []common.CoverageWorkItemID{"cwi-003", "cwi-002"},
		},
	}}

	// Satisfy singleton cwi-001 and advance focus.
	agg.Facts.Coverage[0].State = runtimecontract.RuntimeCoverageItemStateSatisfied
	agg.Facts.Evidence.Accepted = []runtimecontract.EvidenceFact{{
		ID: "ev-001", FocusID: agg.Facts.Focus.ID, Kind: runtimecontract.EvidenceKindStateChange,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, BindingRefs: []string{agg.Facts.Coverage[0].CurrentBindingRef.BindingID},
		TargetRefs: []string{"target.txt"}, OperationID: "op-1", Revision: "rev-1", Quality: common.EvidenceQualityValid,
	}}
	if err := advanceRuntimeCWIFocusWithSemanticPlanning(&agg); err != nil {
		t.Fatalf("advanceRuntimeCWIFocusWithSemanticPlanning: %v", err)
	}
	if len(agg.Facts.Focus.CoverageWorkItemIDs) != 1 || agg.Facts.Focus.CoverageWorkItemIDs[0] != "cwi-003" {
		t.Fatalf("next focus after singleton = %v, want [cwi-003] aligned with retained slice-2 order", agg.Facts.Focus.CoverageWorkItemIDs)
	}
	if agg.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired {
		t.Fatalf("expected retired semantic phase after singleton completion, got %s", agg.SemanticPlanning.Phase)
	}
	nextManifest, err := CompileRuntimeSemanticManifest(agg)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest: %v", err)
	}
	retainedDoc, _, retainedOK := runtimecontract.CompileRuntimeRetainedCoverageOrder(nextManifest, runtimecontract.CollectRuntimeSemanticPlanningHistory(agg.SemanticPlanning))
	if !retainedOK || retainedDoc.CoverageOrder[0] != agg.Facts.Focus.CoverageWorkItemIDs[0] {
		t.Fatalf("focus (%v) diverged from CompileRuntimeRetainedCoverageOrder (%v, ok=%t)", agg.Facts.Focus.CoverageWorkItemIDs, retainedDoc.CoverageOrder, retainedOK)
	}
}

func TestAdvanceRuntimeCWIFocusFirstGenStaleCatalogAlignsWithRetainedOrder(t *testing.T) {
	ctx := context.Background()
	catalog, prerequisite, observation := semanticPlanningCatalogFixture()
	facts := controllerFacts()
	slice1 := facts.Slices[0].ID
	facts.DefinitionSeed.CoverageItems = []runtimecontract.RuntimeCoverageItem{
		{ID: "cwi-001", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", Order: 1},
		{ID: "cwi-002", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", Order: 2},
		{ID: "cwi-003", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", Order: 3},
	}
	facts.Slices = []runtimecontract.RuntimeAcceptanceSlice{
		{ID: slice1, Title: "slice-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001", "cwi-002", "cwi-003"}},
	}
	facts.ConvergencePolicy.MaxCandidateContextItems = 1
	facts.DefinitionSeed.Slices = facts.Slices
	facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(facts.DefinitionSeed)

	facts.Focus = runtimecontract.CoverageFocus{
		ID: "focus-001", SliceID: slice1, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, AcceptedStepKinds: []string{runtimecontract.StepKindFileWrite},
		TargetRefs: []string{"target.txt"},
	}
	facts.RemainingFocuses = []runtimecontract.CoverageFocus{
		{ID: "focus-002", SliceID: slice1, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-002"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, AcceptedStepKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
		{ID: "focus-003", SliceID: slice1, CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-003"}, RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, AcceptedStepKinds: []string{runtimecontract.StepKindFileWrite}, TargetRefs: []string{"target.txt"}},
	}
	facts.CompletedFocuses = nil
	facts.Coverage = []runtimecontract.RuntimeCoverageItemFact{
		{ID: "cwi-001", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-001", TargetText: "one", State: runtimecontract.RuntimeCoverageItemStateOpen, FocusID: "focus-001"},
		{ID: "cwi-002", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-002", TargetText: "two", State: runtimecontract.RuntimeCoverageItemStateOpen, FocusID: "focus-002"},
		{ID: "cwi-003", SliceID: slice1, SourceScope: "dodItem", SourceID: "dod-003", TargetText: "three", State: runtimecontract.RuntimeCoverageItemStateOpen, FocusID: "focus-003"},
	}
	facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{catalog}
	facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{observation}
	facts.Prerequisites.Satisfied = []runtimecontract.RuntimePrerequisite{prerequisite}
	facts.DefinitionFocuses = runtimeTestDefinitionFocuses(facts)

	repo := &controllerRepository{}
	controller, err := NewRuntimeController(repo)
	if err != nil {
		t.Fatal(err)
	}
	agg, err := controller.initialize(ctx, facts, controllerDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := CompileRuntimeSemanticManifest(agg)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest: %v", err)
	}
	orderDoc := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:  manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-001", "cwi-003", "cwi-002"},
	}
	proposal := runtimecontract.RuntimeSemanticProofProposal{
		CoverageWorkItemID: "cwi-001", OwnerModuleID: runtimecontract.RuntimeModuleFile, OperationKind: runtimecontract.StepKindFileWrite,
		Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"target.txt"}},
		RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange}, RequiredEffectScopes: []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
		DeclarationRef: runtimeTestSemanticDeclarationRef(manifest, "cwi-001"),
	}
	feasibility := runtimecontract.RuntimeSemanticProofFeasibility{
		SchemaVersion: runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		CoverageWorkItemID: "cwi-001", ProposalHash: runtimecontract.StableRuntimeSemanticProofProposalHash(proposal),
		OwnerModuleID: runtimecontract.RuntimeModuleFile, CatalogSnapshotID: catalog.SnapshotID, Status: runtimecontract.RuntimeSemanticFeasibilityFeasible,
		ObservedRevision: catalog.ObservedRevision, TargetRefs: []string{"target.txt"},
	}
	agg = sealFirstTwoItemSemanticBatch(t, controller, agg, manifest, orderDoc, []runtimecontract.RuntimeSemanticProofProposal{proposal}, []runtimecontract.RuntimeSemanticProofFeasibility{feasibility})
	if len(agg.SemanticPlanning.History) != 0 {
		t.Fatalf("expected empty semantic history for first-gen test, got %d", len(agg.SemanticPlanning.History))
	}

	// Simulate catalog refresh before cwi-001 focus advances so the active first-gen catalog is stale.
	newCatalog := catalog
	newCatalog.ObservedRevision = catalog.ObservedRevision + "-v2"
	newCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(newCatalog)
	newObs := observation
	newObs.ContentHash = newCatalog.SnapshotID
	for idx := range newObs.Dependencies {
		newObs.Dependencies[idx].Revision = newCatalog.ObservedRevision
	}
	newObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(newObs)
	agg.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{newCatalog}
	agg.Facts.Resources.PrerequisiteObservations = []runtimecontract.RuntimePrerequisiteObservation{newObs}

	cwi1Idx := runtimeCWICoverageIndex(agg.Facts.Coverage, "cwi-001")
	if cwi1Idx < 0 {
		t.Fatal("missing cwi-001 coverage row")
	}
	agg.Facts.Coverage[cwi1Idx].State = runtimecontract.RuntimeCoverageItemStateSatisfied
	agg.Facts.Evidence.Accepted = []runtimecontract.EvidenceFact{{
		ID: "ev-001", FocusID: agg.Facts.Focus.ID, Kind: runtimecontract.EvidenceKindStateChange,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-001"}, BindingRefs: []string{agg.Facts.Coverage[cwi1Idx].CurrentBindingRef.BindingID},
		TargetRefs: []string{"target.txt"}, OperationID: "op-1", Revision: "rev-1", Quality: common.EvidenceQualityValid,
	}}
	if err := advanceRuntimeCWIFocusWithSemanticPlanning(&agg); err != nil {
		t.Fatalf("advanceRuntimeCWIFocusWithSemanticPlanning: %v", err)
	}
	if len(agg.Facts.Focus.CoverageWorkItemIDs) != 1 || agg.Facts.Focus.CoverageWorkItemIDs[0] != "cwi-003" {
		t.Fatalf("next focus after first-gen stale catalog = %v, want [cwi-003] instead of bouncing to Definition-order cwi-002", agg.Facts.Focus.CoverageWorkItemIDs)
	}
	if agg.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired {
		t.Fatalf("expected retired semantic phase after stale catalog advancement, got %s", agg.SemanticPlanning.Phase)
	}
	nextManifest, err := CompileRuntimeSemanticManifest(agg)
	if err != nil {
		t.Fatalf("CompileRuntimeSemanticManifest(next): %v", err)
	}
	retainedDoc, _, retainedOK := runtimecontract.CompileRuntimeRetainedCoverageOrder(nextManifest, runtimecontract.CollectRuntimeSemanticPlanningHistory(agg.SemanticPlanning))
	if !retainedOK || retainedDoc.CoverageOrder[0] != agg.Facts.Focus.CoverageWorkItemIDs[0] {
		t.Fatalf("focus (%v) diverged from CompileRuntimeRetainedCoverageOrder (%v, ok=%t)", agg.Facts.Focus.CoverageWorkItemIDs, retainedDoc.CoverageOrder, retainedOK)
	}
}
