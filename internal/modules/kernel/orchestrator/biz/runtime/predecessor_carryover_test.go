package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"testing"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func carryoverSHA256Hex(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

func testCarryoverRunRecord(runID common.RunID, predecessorRunID common.RunID, agg *RuntimeAggregate) *runmodel.Run {
	var stateCopy *runtimecontract.RuntimeStateRecord
	if agg != nil {
		rec := runtimecontract.RuntimeStateRecord(agg.CloneRaw())
		stateCopy = &rec
	}
	return &runmodel.Run{
		ID:                 runID,
		WorkspaceID:        "ws-carryover-test",
		GoalID:             "goal-1",
		DoDID:              "dod-1",
		DefinitionRevision: "def-1",
		StartupInputHash:   "startup-hash-1",
		Lineage: runmodel.RunLineage{
			PredecessorRunID: predecessorRunID,
		},
		RuntimeState: stateCopy,
	}
}

func testCarryoverAggregateFixture(
	t *testing.T,
	runID common.RunID,
	opContractRev string,
	cwiIDs []common.CoverageWorkItemID,
	prereqs map[common.CoverageWorkItemID][]common.CoverageWorkItemID,
	recipes map[common.CoverageWorkItemID]string,
	stateChangeRequired bool,
) RuntimeAggregate {
	t.Helper()
	convergencePolicy := runtimecontract.DefaultRuntimeConvergencePolicy()
	recoveryPolicy := runtimecontract.DefaultRuntimeRecoveryPolicy()

	covItems := make([]runtimecontract.RuntimeCoverageItem, 0, len(cwiIDs))
	covFacts := make([]runtimecontract.RuntimeCoverageItemFact, 0, len(cwiIDs))
	defFocuses := make([]runtimecontract.RuntimeDefinitionFocus, 0, len(cwiIDs))
	slices := make([]runtimecontract.RuntimeAcceptanceSlice, 0, len(cwiIDs))
	focusQueue := make([]runtimecontract.CoverageFocus, 0, len(cwiIDs))

	for i, id := range cwiIDs {
		sliceID := fmt.Sprintf("slice-%s", id)
		discoverySource := recipes[id]
		if discoverySource == "" {
			discoverySource = fmt.Sprintf("source-%s", id)
		}
		target := fmt.Sprintf("file_%s.go", id)
		covItems = append(covItems, runtimecontract.RuntimeCoverageItem{
			ID:                              id,
			SliceID:                         sliceID,
			SourceScope:                     "dodItem",
			SourceID:                        fmt.Sprintf("req-%s", id),
			TargetText:                      fmt.Sprintf("requirement %s", id),
			PrerequisiteCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), prereqs[id]...),
		})
		covFacts = append(covFacts, runtimecontract.RuntimeCoverageItemFact{
			ID:                              id,
			SliceID:                         sliceID,
			SourceScope:                     "dodItem",
			SourceID:                        fmt.Sprintf("req-%s", id),
			TargetText:                      fmt.Sprintf("requirement %s", id),
			FocusID:                         fmt.Sprintf("semantic-pending/%s", id),
			PrerequisiteCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), prereqs[id]...),
			State:                           runtimecontract.RuntimeCoverageItemStateOpen,
			CWIConvergenceState:             runtimecontract.RuntimeCWIConvergenceStateUnbound,
		})
		defFocuses = append(defFocuses, runtimecontract.RuntimeDefinitionFocus{
			ID:                     fmt.Sprintf("def-focus-%s", id),
			SliceID:                sliceID,
			AssessmentScope:        "dodItem",
			AssessmentID:           fmt.Sprintf("req-%s", id),
			AssessmentText:         fmt.Sprintf("requirement %s", id),
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{id},
			RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindStateChange},
			AcceptedStepKinds:      []string{runtimecontract.StepKindFileWrite},
			TargetDiscoverySources: []string{discoverySource},
			EvidenceDeclarationRef: runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", fmt.Sprintf("req-%s", id)),
		})
		slices = append(slices, runtimecontract.RuntimeAcceptanceSlice{
			ID:                    sliceID,
			CoverageWorkItemIDs:   []common.CoverageWorkItemID{id},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			CompletionPolicy:      runtimecontract.RuntimeAcceptanceSliceCompletionAll,
			ResultPolicy:          runtimecontract.RuntimeAcceptanceSliceResultAllowed,
		})
		focus := runtimecontract.CoverageFocus{
			ID:                     fmt.Sprintf("semantic-pending/%s", id),
			SliceID:                sliceID,
			CoverageWorkItemIDs:    []common.CoverageWorkItemID{id},
			RequiredEvidenceKinds:  []string{runtimecontract.EvidenceKindStateChange},
			TargetRefs:             []string{target},
			TargetRole:             "primary",
			EvidenceRole:           "primary",
			EvidenceDeclarationRef: runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", fmt.Sprintf("req-%s", id)),
		}
		if i >= 0 {
			focusQueue = append(focusQueue, focus.Normalized())
		}
	}

	facts := runtimecontract.RuntimeFacts{
		Activation: runtimecontract.RuntimeActivationContext{
			ProviderSelection: runtimecontract.ProviderInferenceSelection{
				Target: runtimecontract.ProviderModelTarget{ProviderID: "mock", ModelID: "mock-model"},
			},
			ExecutionContract: runtimecontract.RuntimeExecutionContract{
				OperationContractRevision: opContractRev,
				StateChangePolicy: func() runtimecontract.RuntimeStateChangePolicy {
					if stateChangeRequired {
						return runtimecontract.RuntimeStateChangeMustProduce
					}
					return runtimecontract.RuntimeStateChangeAllowedButNotRequired
				}(),
			},
		},
		WorkspaceID:            "ws-carryover-test",
		RunID:                  runID,
		DefinitionRevision:     "def-1",
		EvidenceRevision:       "runtime-evidence-00000000000000000000",
		CWILedgerSchemaVersion: runtimecontract.RuntimeCWILedgerSchemaCurrent,
		DefinitionSeed: func() runtimecontract.RuntimeDefinitionSeed {
			defCtx := runtimecontract.RuntimeDefinitionContext{
				StartupInputHash:   "startup-hash-1",
				Revision:           "def-1",
				GoalID:             "goal-1",
				GoalDefinition:     "goal",
				DoDID:              "dod-1",
				DoDDefinition:      "dod",
				CapabilityContract: []string{"patch/apply", "validation/managed_session"},
			}
			actCtx := runtimecontract.RuntimeActivationContext{
				ProviderSelection: runtimecontract.ProviderInferenceSelection{
					Target: runtimecontract.ProviderModelTarget{ProviderID: "mock", ModelID: "mock-model"},
				},
				ExecutionContract: runtimecontract.RuntimeExecutionContract{
					OperationContractRevision: opContractRev,
					StateChangePolicy: func() runtimecontract.RuntimeStateChangePolicy {
						if stateChangeRequired {
							return runtimecontract.RuntimeStateChangeMustProduce
						}
						return runtimecontract.RuntimeStateChangeAllowedButNotRequired
					}(),
				},
			}
			seed, seedErr := runtimecontract.CompileRuntimeDefinitionSeed(defCtx, actCtx, covItems, slices)
			if seedErr != nil {
				t.Fatalf("CompileRuntimeDefinitionSeed: %v", seedErr)
			}
			return seed
		}(),
		DefinitionFocuses:     defFocuses,
		Slices:                slices,
		Coverage:              covFacts,
		Focus:                 focusQueue[0],
		RemainingFocuses:      focusQueue[1:],
		ConvergencePolicy:     convergencePolicy,
		RecoveryPolicy:        recoveryPolicy,
		ExecutionBudgetPolicy: runtimecontract.RuntimeExecutionBudgetPolicyForRuntimePolicies(convergencePolicy, recoveryPolicy),
		StateChange: runtimecontract.RuntimeStateChangeLedger{
			Required:            stateChangeRequired,
			CoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), cwiIDs...),
		},
	}.Normalized()

	budgetLedger, budgetErr := runtimecontract.NewRuntimeExecutionBudgetLedger(facts.ExecutionBudgetPolicy)
	if budgetErr != nil {
		t.Fatalf("NewRuntimeExecutionBudgetLedger: %v", budgetErr)
	}

	agg := RuntimeAggregate{
		ResultFeedbackVersion: runtimecontract.RuntimeResultFeedbackVersionCurrent,
		StateRevision:         1,
		Definition: runtimecontract.RuntimeDefinitionContext{
			StartupInputHash:   "startup-hash-1",
			Revision:           "def-1",
			GoalID:             "goal-1",
			GoalDefinition:     "goal",
			DoDID:              "dod-1",
			DoDDefinition:      "dod",
			CapabilityContract: []string{"patch/apply", "validation/managed_session"},
		},
		SemanticPlanning: runtimecontract.RuntimeSemanticPlanningLedger{
			SchemaVersion:      runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:              runtimecontract.RuntimeSemanticPlanningRequired,
			DefinitionSeedHash: facts.DefinitionSeed.Hash,
		},
		ExecutionBudget: budgetLedger,
		Facts:           facts,
	}
	reducedFacts, decision, err := reduceRuntimeAggregateWithDirective(agg, agg.Facts, nil)
	if err != nil {
		t.Fatalf("reduce initial fixture: %v", err)
	}
	agg.Facts = reducedFacts
	agg.Decision = decision
	if err := agg.Validate(); err != nil {
		t.Fatalf("invalid initial fixture aggregate: %v", err)
	}
	return agg
}

func settlePredecessorCarryoverSourceCWI(agg *RuntimeAggregate, cwiID common.CoverageWorkItemID, digestHex string) {
	target := fmt.Sprintf("file_%s.go", cwiID)
	settledFocusID := fmt.Sprintf("focus-%s-%s", agg.Facts.RunID, cwiID)
	binding := runtimecontract.CoverageEvidenceBinding{
		ID:                 fmt.Sprintf("binding-%s-%s", agg.Facts.RunID, cwiID),
		FocusID:            settledFocusID,
		CoverageWorkItemID: cwiID,
		DefinitionRevision: agg.Facts.DefinitionRevision,
		Proofs: []runtimecontract.CoverageEvidenceProof{{
			EvidenceKind:          runtimecontract.EvidenceKindStateChange,
			RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
			AllowedOperationKinds: []string{runtimecontract.StepKindFileWrite},
		}},
		TargetRefs:     []string{target},
		DeclarationRef: runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef("dodItem", fmt.Sprintf("req-%s", cwiID)),
	}
	binding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(binding)
	ref := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(binding, carryoverSHA256Hex("manifest"))
	evID := common.EvidenceRecordID(fmt.Sprintf("ev-%s-%s", agg.Facts.RunID, cwiID))

	for i := range agg.Facts.Coverage {
		if agg.Facts.Coverage[i].ID != cwiID {
			continue
		}
		agg.Facts.Coverage[i].State = runtimecontract.RuntimeCoverageItemStateSatisfied
		agg.Facts.Coverage[i].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
		agg.Facts.Coverage[i].FocusID = settledFocusID
		agg.Facts.Coverage[i].LastAssessmentID = fmt.Sprintf("assess-%s-%s", agg.Facts.RunID, cwiID)
		agg.Facts.Coverage[i].EvidenceRefs = []string{string(evID)}
		agg.Facts.Coverage[i].CurrentBindingRef = &ref
		agg.Facts.Coverage[i].BindingLineage = []runtimecontract.RuntimeCWIBindingRef{ref}
	}

	settledFocus := runtimecontract.CoverageFocus{
		ID:                       settledFocusID,
		SliceID:                  fmt.Sprintf("slice-%s", cwiID),
		CoverageWorkItemIDs:      []common.CoverageWorkItemID{cwiID},
		RequiredEvidenceKinds:    []string{runtimecontract.EvidenceKindStateChange},
		TargetRefs:               []string{target},
		CoverageEvidenceBindings: []runtimecontract.CoverageEvidenceBinding{binding},
	}.Normalized()

	var remaining []runtimecontract.CoverageFocus
	all := append([]runtimecontract.CoverageFocus{agg.Facts.Focus}, agg.Facts.RemainingFocuses...)
	for _, f := range all {
		if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] == cwiID {
			continue
		}
		remaining = append(remaining, f)
	}
	agg.Facts.CompletedFocuses = append(agg.Facts.CompletedFocuses, settledFocus)
	if len(remaining) > 0 {
		agg.Facts.Focus = remaining[0]
		agg.Facts.RemainingFocuses = remaining[1:]
	} else {
		agg.Facts.Focus = settledFocus
		agg.Facts.RemainingFocuses = nil
	}

	agg.Facts.Evidence.Accepted = append(agg.Facts.Evidence.Accepted, runtimecontract.EvidenceFact{
		ID:                  evID,
		Kind:                runtimecontract.EvidenceKindStateChange,
		BindingRefs:         []string{binding.ID},
		CoverageWorkItemIDs: []common.CoverageWorkItemID{cwiID},
		OwnerRevisionSet: &runtimecontract.RuntimeOwnerRevisionSet{
			DefinitionRevision: agg.Facts.DefinitionRevision,
			Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
				OwnerKind:    runtimecontract.RuntimeModuleFile,
				ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget),
				ResourceID:   target,
				Revision:     digestHex,
			}},
		},
	})
}

func runCarryoverCommitWithMockOwners(
	t *testing.T,
	predRun *runmodel.Run,
	currRun *runmodel.Run,
	predAgg RuntimeAggregate,
	currAgg RuntimeAggregate,
	overrideStatus map[common.CoverageWorkItemID]runtimecontract.RuntimeCWIReconciliationObservationStatus,
) (RuntimePredecessorCarryoverPlan, RuntimeInternalEventResult, *RuntimeController) {
	t.Helper()
	repo := &controllerRepository{aggregate: &currAgg}
	controller, err := NewRuntimeController(repo)
	if err != nil {
		t.Fatalf("NewRuntimeController: %v", err)
	}
	plan := PlanRuntimePredecessorCarryover(predRun, currRun, predAgg, currAgg)
	obs := RuntimePredecessorCarryoverObservation{
		PredecessorRunID:                   plan.PredecessorRunID,
		PredecessorStateRevision:           plan.PredecessorStateRevision,
		PredecessorStateChangeSatisfied:    plan.PredecessorStateChangeSatisfied,
		PredecessorStateChangeSourceCWIIDs: plan.PredecessorStateChangeSourceCWIIDs,
		Candidates:                         plan.Candidates,
		SkippedItems:                       plan.SkippedItems,
	}
	if obs.PredecessorRunID == "" {
		obs.PredecessorRunID = predRun.ID
	}
	if plan.Request != nil && len(plan.Candidates) > 0 {
		req := plan.Request.Clone()
		obs.RequestID = req.RequestID
		obs.ReconciliationRequest = &req
		batch := runtimecontract.RuntimeCWIReconciliationBatch{
			RequestID: req.RequestID, WorkspaceID: req.WorkspaceID, RunID: req.RunID,
			Generation: req.Generation, BindingSetHash: req.BindingSetHash,
		}
		for _, binding := range req.Bindings {
			status := runtimecontract.RuntimeCWIReconciliationObservationSatisfied
			if override, ok := overrideStatus[binding.CoverageWorkItemID]; ok {
				status = override
			}
			for _, owner := range binding.OwnerModuleIDs {
				item := runtimecontract.RuntimeCWIReconciliationObservation{
					RequestID: req.RequestID, WorkspaceID: req.WorkspaceID, RunID: req.RunID,
					Generation: req.Generation, CoverageWorkItemID: binding.CoverageWorkItemID,
					BindingID: binding.BindingID, BindingHash: binding.BindingHash, OwnerModuleID: owner,
					ObservedRevision: req.WorkspaceBaselineRevision, Status: status,
					TargetRefs: append([]string(nil), binding.TargetRefs...),
				}
				if status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
					item.OriginalDiagnostic = &runtimecontract.RuntimeOriginalDiagnostic{
						SchemaVersion:   runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
						OwnerModuleID:   owner,
						OriginalClass:   "stale",
						OriginalCode:    "file_content_digest_mismatch",
						OriginalMessage: "1 byte drifted",
						Signature:       "file/digest_mismatch",
					}
				}
				batch.Observations = append(batch.Observations, item)
			}
		}
		batch.Hash = runtimecontract.StableRuntimeCWIReconciliationBatchHash(batch)
		obs.ReconciliationBatch = &batch
	}
	res, err := controller.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
		Kind:      RuntimeInternalEventPredecessorCarryoverObserved,
		Scope:     RuntimeInternalEventScope{WorkspaceID: currAgg.Facts.WorkspaceID, RunID: currAgg.Facts.RunID},
		Authority: &RuntimeInternalAuthorityPayload{PredecessorCarryover: &obs},
	})
	if err != nil {
		t.Fatalf("ApplyInternalEvent(PredecessorCarryoverObserved): %v", err)
	}
	return plan, res, controller
}

func TestRuntimePredecessorCarryoverMatrix(t *testing.T) {
	t.Run("1_partial_carryover_advances_focus", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2", "cwi-3"}
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, nil, nil, false)
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-2", carryoverSHA256Hex("file-2"))
		currAgg := testCarryoverAggregateFixture(t, "run-2", "op-v1", cwIs, nil, nil, false)

		_, res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		got := res.Aggregate
		if got.PredecessorCarryover == nil || got.PredecessorCarryover.Phase != runtimecontract.RuntimePredecessorCarryoverPhaseCompleted {
			t.Fatalf("carryover ledger not completed: %+v", got.PredecessorCarryover)
		}
		wantAdmitted := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		if !reflect.DeepEqual(got.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted) {
			t.Fatalf("admitted = %v, want %v (skipped=%+v)", got.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted, got.PredecessorCarryover.SkippedItems)
		}
		if len(got.Facts.Focus.CoverageWorkItemIDs) != 1 || got.Facts.Focus.CoverageWorkItemIDs[0] != "cwi-3" {
			t.Fatalf("focus did not advance to cwi-3: %+v", got.Facts.Focus)
		}
		if len(got.Facts.CompletedFocuses) != 2 {
			t.Fatalf("completed focuses = %d, want 2", len(got.Facts.CompletedFocuses))
		}
	})

	t.Run("2_drift_on_prerequisite_drops_dependent_cwi", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		prereqs := map[common.CoverageWorkItemID][]common.CoverageWorkItemID{"cwi-2": {"cwi-1"}}
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, prereqs, nil, false)
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-2", carryoverSHA256Hex("file-2"))
		currAgg := testCarryoverAggregateFixture(t, "run-2", "op-v1", cwIs, prereqs, nil, false)

		_, res, _ := runCarryoverCommitWithMockOwners(t,
			testCarryoverRunRecord("run-1", "", &predAgg),
			testCarryoverRunRecord("run-2", "run-1", nil),
			predAgg, currAgg,
			map[common.CoverageWorkItemID]runtimecontract.RuntimeCWIReconciliationObservationStatus{"cwi-1": runtimecontract.RuntimeCWIReconciliationObservationStale},
		)
		got := res.Aggregate
		if len(got.PredecessorCarryover.AdmittedCoverageWorkItemIDs) != 0 {
			t.Fatalf("expected prerequisite drift to drop cwi-2 too, got admitted=%v", got.PredecessorCarryover.AdmittedCoverageWorkItemIDs)
		}
		for _, row := range got.Facts.Coverage {
			if row.State != runtimecontract.RuntimeCoverageItemStateOpen || row.PredecessorCarryover != nil {
				t.Fatalf("row %s should be open without carryover: %+v", row.ID, row)
			}
		}
	})

	t.Run("3_local_spec_change_skips_only_changed_cwi_despite_global_op_revision", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, nil, map[common.CoverageWorkItemID]string{"cwi-2": "recipe-old"}, false)
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-2", carryoverSHA256Hex("file-2"))
		currAgg := testCarryoverAggregateFixture(t, "run-2", "op-v2", cwIs, nil, map[common.CoverageWorkItemID]string{"cwi-2": "recipe-new"}, false)

		_, res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		got := res.Aggregate
		wantAdmitted := []common.CoverageWorkItemID{"cwi-1"}
		if !reflect.DeepEqual(got.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted) {
			t.Fatalf("admitted = %v, want %v", got.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted)
		}
		if got.Facts.Coverage[1].State != runtimecontract.RuntimeCoverageItemStateOpen {
			t.Fatalf("cwi-2 should stay open, got %s", got.Facts.Coverage[1].State)
		}
	})

	t.Run("4_reopen_retires_active_carryover_proof", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, nil, nil, false)
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		currAgg := testCarryoverAggregateFixture(t, "run-2", "op-v1", cwIs, nil, nil, false)

		_, res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		carried := res.Aggregate
		reopenedFacts, reopenedIDs, err := reopenRuntimeCWIs(carried.Facts, []runtimeCWIReopenTrigger{{
			CoverageWorkItemID: "cwi-1",
			TriggerRef:         "file_cwi-1.go",
			Reason:             "modified by downstream step",
		}})
		if err != nil || len(reopenedIDs) != 1 || reopenedIDs[0] != "cwi-1" {
			t.Fatalf("reopenRuntimeCWIs = %v err=%v", reopenedIDs, err)
		}
		row := reopenedFacts.Coverage[0]
		if row.State != runtimecontract.RuntimeCoverageItemStateOpen ||
			row.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened ||
			row.CurrentBindingRef != nil ||
			row.FocusID != "semantic-pending/cwi-1" ||
			row.PredecessorCarryover == nil ||
			row.PredecessorCarryover.Active {
			t.Fatalf("reopened carryover row did not retire Active proof cleanly: %+v", row)
		}
	})

	t.Run("5_all_carried_over_with_required_state_change_completes_terminal_result", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, nil, nil, true)
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-2", carryoverSHA256Hex("file-2"))
		predAgg.Facts.StateChange.Satisfied = true
		predAgg.Facts.StateChange.LastEvidenceRevision = "ev-1"
		currAgg := testCarryoverAggregateFixture(t, "run-2", "op-v1", cwIs, nil, nil, true)

		_, res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		got := res.Aggregate
		if !got.Facts.StateChange.Satisfied {
			t.Fatal("expected all-carried-over StateChange ledger to be satisfied")
		}
		if got.Decision.State != runtimecontract.ConvergenceStateComplete {
			t.Fatalf("all-carried-over decision state = %s, want complete", got.Decision.State)
		}
		material, err := runtimecontract.DeriveRuntimeTerminalResultMaterialFromState(runtimecontract.RuntimeStateRecord(got))
		if err != nil || !material.DoDAssessment.Satisfied || material.RuntimeCloseout.TerminalOutcome.Kind != runtimecontract.TerminalOutcomeKindCompleted {
			t.Fatalf("terminal compilation failed for all-carried-over run: material=%+v err=%v", material, err)
		}
	})

	t.Run("6_multihop_idempotency_and_missing_predecessor", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		run1Agg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, nil, nil, false)
		settlePredecessorCarryoverSourceCWI(&run1Agg, "cwi-1", carryoverSHA256Hex("file-1"))

		run2Agg := testCarryoverAggregateFixture(t, "run-2", "op-v1", cwIs, nil, nil, false)
		_, run2Res, run2Ctrl := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &run1Agg), testCarryoverRunRecord("run-2", "run-1", nil), run1Agg, run2Agg, nil)
		run2Committed := run2Res.Aggregate

		// Idempotent re-submission on run-2 must be a no-op.
		dupRes, dupErr := run2Ctrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind:  RuntimeInternalEventPredecessorCarryoverObserved,
			Scope: RuntimeInternalEventScope{WorkspaceID: run2Committed.Facts.WorkspaceID, RunID: "run-2"},
			Authority: &RuntimeInternalAuthorityPayload{PredecessorCarryover: &RuntimePredecessorCarryoverObservation{
				PredecessorRunID: "run-1",
			}},
		})
		if dupErr != nil || dupRes.Aggregate.StateRevision != run2Committed.StateRevision {
			t.Fatalf("duplicate carryover submission mutated state: rev=%d want=%d err=%v", dupRes.Aggregate.StateRevision, run2Committed.StateRevision, dupErr)
		}

		// Hop run-2 -> run-3 preserves OriginRunID == run-1 and ExpectedFileDigests.
		run3Agg := testCarryoverAggregateFixture(t, "run-3", "op-v1", cwIs, nil, nil, false)
		plan3, run3Res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-2", "run-1", &run2Committed), testCarryoverRunRecord("run-3", "run-2", nil), run2Committed, run3Agg, nil)
		if len(plan3.Candidates) != 1 || plan3.Candidates[0].OriginRunID != "run-1" || len(plan3.Candidates[0].ExpectedFileDigests) != 1 {
			t.Fatalf("multihop plan lost OriginRunID/digests: %+v", plan3.Candidates)
		}
		proof3 := run3Res.Aggregate.Facts.Coverage[0].PredecessorCarryover
		if proof3 == nil || proof3.PredecessorRunID != "run-2" || proof3.OriginRunID != "run-1" || !proof3.Active {
			t.Fatalf("multihop proof lost OriginRunID lineage: %+v", proof3)
		}

		// Graceful degradation when predecessor runtime state is nil.
		missingPlan := PlanRuntimePredecessorCarryover(testCarryoverRunRecord("run-missing", "", nil), testCarryoverRunRecord("run-4", "run-missing", nil), RuntimeAggregate{}, testCarryoverAggregateFixture(t, "run-4", "op-v1", cwIs, nil, nil, false))
		if len(missingPlan.Candidates) != 0 || len(missingPlan.SkippedItems) != 2 || missingPlan.SkippedItems[0].ReasonCode != "predecessor_unavailable" {
			t.Fatalf("missing predecessor plan = %+v", missingPlan)
		}
	})

	t.Run("7_digest_extraction_ignores_superseded_binding_and_validation_evidence", func(t *testing.T) {
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", []common.CoverageWorkItemID{"cwi-1"}, nil, nil, false)
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("current-file"))
		staleSha := carryoverSHA256Hex("superseded-file")
		shellCopySha := carryoverSHA256Hex("shell-copy")
		// Superseded earlier binding evidence for same CWI must not taint ExpectedFileDigests.
		supersededEv := runtimecontract.EvidenceFact{
			ID:                  "ev-superseded-1",
			Kind:                runtimecontract.EvidenceKindStateChange,
			BindingRefs:         []string{"binding-old-superseded"},
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"},
			OwnerRevisionSet: &runtimecontract.RuntimeOwnerRevisionSet{
				DefinitionRevision: predAgg.Facts.DefinitionRevision,
				Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
					OwnerKind:       "capability",
					OwnerInstanceID: runtimecontract.RuntimeModuleFile + "/ws-1",
					ResourceKind:    "workspace_target_content",
					ResourceID:      "file_cwi-1.go",
					Revision:        staleSha,
				}},
			},
		}
		// Validation evidence (e.g. Shell copied inputs) must also be excluded from File ExpectedFileDigests.
		validationEv := runtimecontract.EvidenceFact{
			ID:                  "ev-validation-shell-1",
			Kind:                runtimecontract.EvidenceKindValidation,
			BindingRefs:         []string{predAgg.Facts.Coverage[0].CurrentBindingRef.BindingID},
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"},
			ApplicabilityDependencies: &runtimecontract.RuntimeEvidenceApplicabilityDependencies{
				OwnerRevisionSet: runtimecontract.RuntimeOwnerRevisionSet{
					DefinitionRevision: predAgg.Facts.DefinitionRevision,
					Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
						OwnerKind:       "capability",
						OwnerInstanceID: runtimecontract.RuntimeModuleShell + "/ws-1",
						ResourceKind:    string(runtimecontract.RuntimeResourceWorkspaceTarget),
						ResourceID:      "workorch_validation/cwi_1_test.go",
						Revision:        shellCopySha,
					}},
				},
			},
		}
		// Prepend superseded evidence and append validation evidence around the active binding fact.
		predAgg.Facts.Evidence.Accepted = append([]runtimecontract.EvidenceFact{supersededEv}, predAgg.Facts.Evidence.Accepted...)
		predAgg.Facts.Evidence.Accepted = append(predAgg.Facts.Evidence.Accepted, validationEv)

		predRow := predAgg.Facts.Coverage[0]
		predBinding := predAgg.Facts.CompletedFocuses[0].CoverageEvidenceBindings[0]
		digests := extractCarryoverExpectedFileDigests(predAgg, predRow, predBinding)
		want := []runtimecontract.RuntimeCarryoverFileDigest{{
			Path:   "file_cwi-1.go",
			SHA256: carryoverSHA256Hex("file-1-placeholder"),
		}}
		want[0].SHA256 = carryoverSHA256Hex("current-file")
		if !reflect.DeepEqual(digests, want) {
			t.Fatalf("expected digests = %+v, want %+v", digests, want)
		}
	})

	t.Run("8_partial_carryover_does_not_satisfy_unscoped_state_change_and_reopen_revokes_carryover_state_change", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, nil, nil, true)
		predAgg.Facts.StateChange.CoverageWorkItemIDs = nil
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		predAgg.Facts.StateChange.Satisfied = true

		currAgg := testCarryoverAggregateFixture(t, "run-2", "op-v1", cwIs, nil, nil, true)
		currAgg.Facts.StateChange.CoverageWorkItemIDs = nil
		_, partialRes, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		if partialRes.Aggregate.Facts.StateChange.Satisfied {
			t.Fatal("partial carryover of 1 of 2 state-change CWIs must not mark StateChange satisfied")
		}

		// When all CWIs carry over, StateChange is satisfied via carryover/, and reopen revokes it.
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-2", carryoverSHA256Hex("file-2"))
		currFull := testCarryoverAggregateFixture(t, "run-3", "op-v1", cwIs, nil, nil, true)
		currFull.Facts.StateChange.CoverageWorkItemIDs = nil
		_, fullRes, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-3", "run-1", nil), predAgg, currFull, nil)
		if !fullRes.Aggregate.Facts.StateChange.Satisfied {
			t.Fatal("expected full carryover to satisfy StateChange ledger")
		}
		reopenedFacts, _, err := reopenRuntimeCWIs(fullRes.Aggregate.Facts, []runtimeCWIReopenTrigger{{
			CoverageWorkItemID: "cwi-1",
			TriggerRef:         "file_cwi-1.go",
			Reason:             "changed downstream",
		}})
		if err != nil {
			t.Fatalf("reopenRuntimeCWIs failed: %v", err)
		}
		if reopenedFacts.StateChange.Satisfied || len(reopenedFacts.StateChange.EvidenceRefs) != 0 || reopenedFacts.StateChange.LastEvidenceRevision != "" {
			t.Fatalf("expected reopen to revoke carryover-only StateChange satisfaction: %+v", reopenedFacts.StateChange)
		}

		// Real current-Run state-change evidence preserves StateChange.Satisfied across carryover reopen.
		withReal := fullRes.Aggregate.Facts.Clone()
		withReal.StateChange.EvidenceRefs = append(withReal.StateChange.EvidenceRefs, "ev-current-1")
		withReal.StateChange.LastEvidenceRevision = "current/rev/3"
		preservedFacts, _, err := reopenRuntimeCWIs(withReal, []runtimeCWIReopenTrigger{{
			CoverageWorkItemID: "cwi-1",
			TriggerRef:         "file_cwi-1.go",
			Reason:             "changed downstream",
		}})
		if err != nil {
			t.Fatalf("reopenRuntimeCWIs with real evidence failed: %v", err)
		}
		if !preservedFacts.StateChange.Satisfied {
			t.Fatalf("expected real current-Run evidence to preserve StateChange.Satisfied: %+v", preservedFacts.StateChange)
		}
	})

	t.Run("9_historical_behavior_handoff_preserves_settled_cwIs_and_chains", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2", "history", "current"}
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, nil, nil, false)
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-2", carryoverSHA256Hex("file-2"))

		histItem := predAgg.Facts.DefinitionSeed.CoverageItems[2]
		currentItem := predAgg.Facts.DefinitionSeed.CoverageItems[3]
		invSources := []runtimecontract.RuntimeDefinitionSource{{
			CandidateItemRef: "goal", ItemRef: "goal-formal", SourceScope: "goal", SourceID: "goal", Text: predAgg.Definition.GoalDefinition,
		}}
		inv := runtimecontract.RuntimeSourceObligationInventory{
			SchemaVersion:      runtimecontract.RuntimeSourceObligationInventorySchemaCurrent,
			CandidateHash:      "candidate-hash",
			SpecificationHash:  "specification-hash",
			DefinitionRevision: predAgg.Facts.DefinitionRevision,
			StartupInputHash:   predAgg.Definition.StartupInputHash,
			EvidencePurposeMappings: []runtimecontract.RuntimeEvidencePurposeMapping{{
				ContractRef:       runtimecontract.RuntimeCrossCWIEvidencePurpose,
				HistoricalItemRef: string(histItem.ID),
				AcceptanceItemRef: string(currentItem.ID),
			}},
			Resources: []runtimecontract.RuntimeSourceResource{{ID: "input", Ref: "input-ref", SnapshotHash: "input-hash", Required: true, Available: true}},
		}
		for _, item := range predAgg.Facts.DefinitionSeed.CoverageItems {
			candRef := string(item.ID)
			invSources = append(invSources, runtimecontract.RuntimeDefinitionSource{
				CandidateItemRef: candRef,
				ItemRef:          candRef + "-formal",
				SourceScope:      item.SourceScope,
				SourceID:         item.SourceID,
				Text:             item.TargetText,
			})
			reqID := "sreq-" + candRef
			obID := "sobl-" + candRef
			inv.Requirements = append(inv.Requirements, runtimecontract.RuntimeSourceRequirement{
				ID:             reqID,
				DimensionID:    "dim-1",
				Required:       true,
				SourceKind:     "USER_EXPLICIT",
				SourceItemRefs: []string{candRef},
				ResourceIDs:    []string{"input"},
				Text:           item.TargetText,
			})
			inv.Obligations = append(inv.Obligations, runtimecontract.RuntimeSourceObligation{
				ID:            obID,
				RequirementID: reqID,
				DoDItemRefs:   []string{candRef},
				Text:          item.TargetText,
			})
			inv.Verifications = append(inv.Verifications, runtimecontract.RuntimeSourceVerification{
				ID:                    "verify-" + candRef,
				ObligationID:          obID,
				Declaration:           "check-" + candRef,
				ProfileID:             "profile-1",
				EvidenceRequirementID: item.SourceID,
				Scope:                 item.SourceScope,
			})
		}
		inv.Sources = invSources
		inv = inv.WithHash()
		compiledItems, err := runtimecontract.CompileRuntimeEvidencePurposeMappingCoverage(inv, predAgg.Facts.DefinitionSeed.CoverageItems)
		if err != nil {
			t.Fatalf("CompileRuntimeEvidencePurposeMappingCoverage: %v", err)
		}
		for i := range compiledItems {
			compiledItems[i].SourceObligationChecks, err = runtimecontract.CompileRuntimeSourceObligationChecks(inv, compiledItems[i])
			if err != nil {
				t.Fatalf("CompileRuntimeSourceObligationChecks(%s): %v", compiledItems[i].ID, err)
			}
		}
		compiledByID := make(map[common.CoverageWorkItemID]runtimecontract.RuntimeCoverageItem, len(compiledItems))
		for _, item := range compiledItems {
			compiledByID[item.ID] = item
		}
		predAgg.Definition.SourceObligations = &inv
		predAgg.Facts.DefinitionSeed.SourceObligations = &inv
		predAgg.Facts.DefinitionSeed.CoverageItems = compiledItems
		predAgg.Facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(predAgg.Facts.DefinitionSeed)
		predAgg.SemanticPlanning.DefinitionSeedHash = predAgg.Facts.DefinitionSeed.Hash
		var evReqs []runtimecontract.RuntimeProfileEvidenceRequirement
		for i := range predAgg.Facts.DefinitionFocuses {
			id := predAgg.Facts.DefinitionFocuses[i].CoverageWorkItemIDs[0]
			item := compiledByID[id]
			if id == "history" {
				predAgg.Facts.DefinitionFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange}
				predAgg.Facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.StepKindFileWrite}
				evReqs = append(evReqs, runtimecontract.RuntimeProfileEvidenceRequirement{
					ID: item.SourceID, Scope: item.SourceScope,
					RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
					AcceptedStepKinds:     []string{runtimecontract.StepKindFileWrite},
				})
			} else {
				predAgg.Facts.DefinitionFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
				predAgg.Facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
				predAgg.Facts.DefinitionFocuses[i].ValidationRecipeID = "recipe-" + string(id)
				evReqs = append(evReqs, runtimecontract.RuntimeProfileEvidenceRequirement{
					ID: item.SourceID, Scope: item.SourceScope,
					RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
					AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
					ValidationRecipeID:    "recipe-" + string(id),
				})
			}
		}
		profiles := []runtimecontract.RuntimeProfileContract{{ID: "profile-1", EvidenceRequirements: evReqs}}
		predAgg.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		histSrc := *compiledByID["history"].HistoricalAcceptance

		var histFocus runtimecontract.CoverageFocus
		var remaining []runtimecontract.CoverageFocus
		for _, f := range append([]runtimecontract.CoverageFocus{predAgg.Facts.Focus}, predAgg.Facts.RemainingFocuses...) {
			f = f.Normalized()
			if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] == "history" {
				histFocus = f
			} else {
				remaining = append(remaining, f)
			}
		}
		histBinding := runtimecontract.CoverageEvidenceBinding{
			ID:                   "binding-run-1-history",
			FocusID:              histFocus.ID,
			CoverageWorkItemID:   "history",
			DefinitionRevision:   predAgg.Facts.DefinitionRevision,
			HistoricalAcceptance: &histSrc,
			Proofs: []runtimecontract.CoverageEvidenceProof{{
				EvidenceKind:          runtimecontract.EvidenceKindStateChange,
				RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				AllowedOperationKinds: []string{runtimecontract.StepKindFileWrite},
			}},
			TargetRefs:     []string{"file_history.go"},
			DeclarationRef: runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef(compiledByID["history"].SourceScope, compiledByID["history"].SourceID),
		}
		histBinding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(histBinding)
		histFocus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{histBinding}
		histRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(histBinding, carryoverSHA256Hex("manifest"))
		var histRow *runtimecontract.RuntimeCoverageItemFact
		for i := range predAgg.Facts.Coverage {
			if predAgg.Facts.Coverage[i].ID == "history" {
				histRow = &predAgg.Facts.Coverage[i]
				break
			}
		}
		if histRow == nil {
			t.Fatal("missing history coverage row")
		}
		histRow.State = runtimecontract.RuntimeCoverageItemStateOpen
		histRow.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateBound
		histRow.FocusID = histFocus.ID
		histRow.CurrentBindingRef = &histRef
		histRow.BindingLineage = []runtimecontract.RuntimeCWIBindingRef{histRef}
		histRow.HistoricalBehavior = &runtimecontract.RuntimeHistoricalBehaviorCompletion{
			Source:       histSrc,
			BindingRef:   histRef,
			DispatchID:   "dispatch-history",
			EvidenceRefs: []string{"ev-history-1"},
		}
		predAgg.Facts.CompletedFocuses = append(predAgg.Facts.CompletedFocuses, histFocus.Normalized())
		predAgg.Facts.RemainingFocuses = remaining
		if len(remaining) > 0 && len(predAgg.Facts.Focus.CoverageWorkItemIDs) == 1 && predAgg.Facts.Focus.CoverageWorkItemIDs[0] == "history" {
			predAgg.Facts.Focus = remaining[0]
			predAgg.Facts.RemainingFocuses = remaining[1:]
		}
		predAgg.Facts.Evidence.Accepted = append(predAgg.Facts.Evidence.Accepted, runtimecontract.EvidenceFact{
			ID:                  "ev-history-1",
			Kind:                runtimecontract.EvidenceKindStateChange,
			DispatchID:          "dispatch-history",
			FocusID:             histFocus.ID,
			BindingRefs:         []string{histBinding.ID},
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"history"},
			OwnerRevisionSet: &runtimecontract.RuntimeOwnerRevisionSet{
				DefinitionRevision: predAgg.Facts.DefinitionRevision,
				Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
					OwnerKind:       "capability",
					OwnerInstanceID: runtimecontract.RuntimeModuleFile + "/ws-1",
					ResourceKind:    string(runtimecontract.RuntimeResourceWorkspaceTarget),
					ResourceID:      "file_history.go",
					Revision:        carryoverSHA256Hex("history-file"),
				}},
			},
		})

		currAgg := testCarryoverAggregateFixture(t, "run-2", "op-v1", cwIs, nil, nil, false)
		currAgg.Definition.SourceObligations = &inv
		currAgg.Facts.DefinitionSeed.SourceObligations = &inv
		currAgg.Facts.DefinitionSeed.CoverageItems = compiledItems
		currAgg.Facts.DefinitionSeed.Hash = predAgg.Facts.DefinitionSeed.Hash
		currAgg.SemanticPlanning.DefinitionSeedHash = predAgg.Facts.DefinitionSeed.Hash
		currAgg.Facts.DefinitionFocuses = append([]runtimecontract.RuntimeDefinitionFocus(nil), predAgg.Facts.DefinitionFocuses...)
		currAgg.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		plan, res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		if len(plan.Candidates) != 3 {
			t.Fatalf("expected 3 carryover candidates (cwi-1, cwi-2, history), got %d (skipped=%+v)", len(plan.Candidates), plan.SkippedItems)
		}
		got := res.Aggregate
		gotByID := runtimeCoverageByID(got.Facts.Coverage)
		if gotByID["cwi-1"].State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
			gotByID["cwi-2"].State != runtimecontract.RuntimeCoverageItemStateSatisfied {
			t.Fatalf("expected cwi-1 and cwi-2 to stay satisfied without reopen wipeout: %+v", got.Facts.Coverage)
		}
		carriedHist := gotByID["history"]
		if carriedHist.State != runtimecontract.RuntimeCoverageItemStateOpen ||
			carriedHist.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound ||
			carriedHist.PredecessorCarryover == nil || !carriedHist.PredecessorCarryover.Active ||
			carriedHist.PredecessorCarryover.HistoricalAcceptance == nil {
			t.Fatalf("unexpected carried-over historical handoff state: %+v", carriedHist)
		}
		if len(got.Facts.Focus.CoverageWorkItemIDs) != 1 || got.Facts.Focus.CoverageWorkItemIDs[0] != "current" {
			t.Fatalf("expected active focus to advance to consumer 'current', got %+v", got.Facts.Focus.CoverageWorkItemIDs)
		}

		// File drift on history must fail closed and exclude history from carryover.
		driftCurr := testCarryoverAggregateFixture(t, "run-drift", "op-v1", cwIs, nil, nil, false)
		driftCurr.Definition.SourceObligations = &inv
		driftCurr.Facts.DefinitionSeed.SourceObligations = &inv
		driftCurr.Facts.DefinitionSeed.CoverageItems = compiledItems
		driftCurr.Facts.DefinitionSeed.Hash = predAgg.Facts.DefinitionSeed.Hash
		driftCurr.SemanticPlanning.DefinitionSeedHash = predAgg.Facts.DefinitionSeed.Hash
		driftCurr.Facts.DefinitionFocuses = append([]runtimecontract.RuntimeDefinitionFocus(nil), predAgg.Facts.DefinitionFocuses...)
		driftCurr.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		_, driftRes, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-drift", "run-1", nil), predAgg, driftCurr, map[common.CoverageWorkItemID]runtimecontract.RuntimeCWIReconciliationObservationStatus{
			"history": runtimecontract.RuntimeCWIReconciliationObservationStale,
		})
		if runtimeCoverageByID(driftRes.Aggregate.Facts.Coverage)["history"].PredecessorCarryover != nil {
			t.Fatal("stale history file must not be carried over")
		}

		// Chained restart run-2 -> run-3 preserves history handoff carryover and OriginRunID.
		run3Agg := testCarryoverAggregateFixture(t, "run-3", "op-v1", cwIs, nil, nil, false)
		run3Agg.Definition.SourceObligations = &inv
		run3Agg.Facts.DefinitionSeed.SourceObligations = &inv
		run3Agg.Facts.DefinitionSeed.CoverageItems = compiledItems
		run3Agg.Facts.DefinitionSeed.Hash = predAgg.Facts.DefinitionSeed.Hash
		run3Agg.SemanticPlanning.DefinitionSeedHash = predAgg.Facts.DefinitionSeed.Hash
		run3Agg.Facts.DefinitionFocuses = append([]runtimecontract.RuntimeDefinitionFocus(nil), predAgg.Facts.DefinitionFocuses...)
		run3Agg.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		plan3, res3, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-2", "run-1", &got), testCarryoverRunRecord("run-3", "run-2", nil), got, run3Agg, nil)
		if len(plan3.Candidates) != 3 {
			t.Fatalf("expected 3 chained carryover candidates, got %d (skipped=%+v)", len(plan3.Candidates), plan3.SkippedItems)
		}
		if p := runtimeCoverageByID(res3.Aggregate.Facts.Coverage)["history"].PredecessorCarryover; p == nil || p.OriginRunID != "run-1" || p.HistoricalAcceptance == nil {
			t.Fatalf("chained historical handoff lost OriginRunID or HistoricalAcceptance: %+v", p)
		}

		// Sub-case A (C1): SM-3 prospective grounding/selector attributes on predFocus must be preserved
		// even when currAgg starts with an unsealed currFocus (RequireTargetGrounding=false).
		prospectivePred := predAgg.CloneRaw()
		for i := range prospectivePred.Facts.CompletedFocuses {
			f := &prospectivePred.Facts.CompletedFocuses[i]
			if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] == "history" {
				f.RequireTargetGrounding = true
				f.TargetRefs = nil
				f.TargetSelectorRef = "workspace-relative-new-file-target"
				f.TargetSelectorOwnerRef = runtimecontract.RuntimeModuleFile
				f.TargetSelectorSubjectRef = "workspace_deliverable"
				f.ProspectiveTargetAllOfConstraintRefs = []string{"new-target-requires-owner-selector", "workspace-relative-path"}
				f.ProspectiveTargetRefs = []string{"file_history.go"}
				f.CoverageEvidenceBindings[0].TargetRefs = nil
				f.CoverageEvidenceBindings[0].TargetSelectorRef = f.TargetSelectorRef
				f.CoverageEvidenceBindings[0].TargetSelectorOwnerRef = f.TargetSelectorOwnerRef
				f.CoverageEvidenceBindings[0].TargetSelectorSubjectRef = f.TargetSelectorSubjectRef
				f.CoverageEvidenceBindings[0].ProspectiveTargetAllOfConstraintRefs = append([]string(nil), f.ProspectiveTargetAllOfConstraintRefs...)
				f.CoverageEvidenceBindings[0].ProspectiveTargetRefs = append([]string(nil), f.ProspectiveTargetRefs...)
				f.CoverageEvidenceBindings[0].Hash = runtimecontract.StableCoverageEvidenceBindingHash(f.CoverageEvidenceBindings[0])
				newRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(f.CoverageEvidenceBindings[0], histRef.SemanticManifestHash)
				for j := range prospectivePred.Facts.Coverage {
					if prospectivePred.Facts.Coverage[j].ID == "history" {
						prospectivePred.Facts.Coverage[j].CurrentBindingRef = &newRef
						prospectivePred.Facts.Coverage[j].BindingLineage = []runtimecontract.RuntimeCWIBindingRef{newRef}
						prospectivePred.Facts.Coverage[j].HistoricalBehavior.BindingRef = newRef
					}
				}
				*f = f.Normalized()
				break
			}
		}
		prospectiveCurr := testCarryoverAggregateFixture(t, "run-prospective", "op-v1", cwIs, nil, nil, false)
		prospectiveCurr.Definition.SourceObligations = &inv
		prospectiveCurr.Facts.DefinitionSeed.SourceObligations = &inv
		prospectiveCurr.Facts.DefinitionSeed.CoverageItems = compiledItems
		prospectiveCurr.Facts.DefinitionSeed.Hash = prospectivePred.Facts.DefinitionSeed.Hash
		prospectiveCurr.SemanticPlanning.DefinitionSeedHash = prospectivePred.Facts.DefinitionSeed.Hash
		prospectiveCurr.Facts.DefinitionFocuses = append([]runtimecontract.RuntimeDefinitionFocus(nil), prospectivePred.Facts.DefinitionFocuses...)
		prospectiveCurr.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		prospectivePlan, prospectiveRes, _ := runCarryoverCommitWithMockOwners(
			t,
			testCarryoverRunRecord("run-1", "", &prospectivePred),
			testCarryoverRunRecord("run-prospective", "run-1", nil),
			prospectivePred,
			prospectiveCurr,
			nil,
		)
		if len(prospectivePlan.Candidates) != 3 {
			t.Fatalf("expected prospective grounding historical handoff to carry over all 3 CWIs, got %d (skipped=%+v)", len(prospectivePlan.Candidates), prospectivePlan.SkippedItems)
		}
		if err := prospectiveRes.Aggregate.Validate(); err != nil {
			t.Fatalf("prospective carryover Aggregate.Validate failed: %v", err)
		}
		foundProspective := false
		for _, f := range prospectiveRes.Aggregate.Facts.CompletedFocuses {
			if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] == "history" {
				foundProspective = true
				if !f.RequireTargetGrounding || f.TargetSelectorRef != "workspace-relative-new-file-target" || len(f.ProspectiveTargetAllOfConstraintRefs) != 2 {
					t.Fatalf("carryover CompletedFocus lost sealed SM-3 grounding attributes: %+v", f)
				}
			}
		}
		if !foundProspective {
			t.Fatal("missing history focus in CompletedFocuses after prospective carryover")
		}

		// Sub-case B (C1): malformed predFocus (prospective constraints without grounding) must skip gracefully, not crash the Run.
		malformedPred := prospectivePred.CloneRaw()
		for i := range malformedPred.Facts.CompletedFocuses {
			if len(malformedPred.Facts.CompletedFocuses[i].CoverageWorkItemIDs) == 1 && malformedPred.Facts.CompletedFocuses[i].CoverageWorkItemIDs[0] == "history" {
				malformedPred.Facts.CompletedFocuses[i].RequireTargetGrounding = false
			}
		}
		malformedCurr := testCarryoverAggregateFixture(t, "run-malformed-focus", "op-v1", cwIs, nil, nil, false)
		malformedCurr.Definition.SourceObligations = &inv
		malformedCurr.Facts.DefinitionSeed.SourceObligations = &inv
		malformedCurr.Facts.DefinitionSeed.CoverageItems = compiledItems
		malformedCurr.Facts.DefinitionSeed.Hash = malformedPred.Facts.DefinitionSeed.Hash
		malformedCurr.SemanticPlanning.DefinitionSeedHash = malformedPred.Facts.DefinitionSeed.Hash
		malformedCurr.Facts.DefinitionFocuses = append([]runtimecontract.RuntimeDefinitionFocus(nil), malformedPred.Facts.DefinitionFocuses...)
		malformedCurr.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		malformedPlan, malformedRes, _ := runCarryoverCommitWithMockOwners(
			t,
			testCarryoverRunRecord("run-1", "", &malformedPred),
			testCarryoverRunRecord("run-malformed-focus", "run-1", nil),
			malformedPred,
			malformedCurr,
			nil,
		)
		if len(malformedPlan.Candidates) != 2 {
			t.Fatalf("expected malformed history focus skipped leaving 2 candidates, got %d", len(malformedPlan.Candidates))
		}
		if err := malformedRes.Aggregate.Validate(); err != nil {
			t.Fatalf("malformed focus carryover should not fail aggregate validation: %v", err)
		}

		// Sub-case C (C3 + C4): StateChange ledger covers all CWI IDs in manifest; partial carryover with active
		// state_change historical handoff satisfies StateChange; same-run reconciliation retains when unchanged
		// and reopens history (clearing StateChange.Satisfied) on file drift, whereas unrelated CWI reopen preserves StateChange.
		setValidationFocusKinds := func(facts *runtimecontract.RuntimeFacts) {
			updateFocus := func(f *runtimecontract.CoverageFocus) {
				if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] != "history" {
					f.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
				}
			}
			updateFocus(&facts.Focus)
			for i := range facts.RemainingFocuses {
				updateFocus(&facts.RemainingFocuses[i])
			}
			for i := range facts.CompletedFocuses {
				updateFocus(&facts.CompletedFocuses[i])
			}
		}
		scPred := prospectivePred.CloneRaw()
		setValidationFocusKinds(&scPred.Facts)
		scPred.Facts.StateChange = runtimecontract.RuntimeStateChangeLedger{
			Required:            true,
			Satisfied:           true,
			CoverageWorkItemIDs: cwIs,
			EvidenceRefs:        []string{"ev-history-1"},
		}
		scCurr := testCarryoverAggregateFixture(t, "run-sc-partial", "op-v1", cwIs, nil, nil, false)
		scCurr.Facts.StateChange = runtimecontract.RuntimeStateChangeLedger{
			Required:            true,
			CoverageWorkItemIDs: cwIs,
		}
		setValidationFocusKinds(&scCurr.Facts)
		scCurr.Definition.SourceObligations = &inv
		scCurr.Facts.DefinitionSeed.SourceObligations = &inv
		scCurr.Facts.DefinitionSeed.CoverageItems = compiledItems
		scCurr.Facts.DefinitionSeed.Hash = scPred.Facts.DefinitionSeed.Hash
		scCurr.SemanticPlanning.DefinitionSeedHash = scPred.Facts.DefinitionSeed.Hash
		scCurr.Facts.DefinitionFocuses = append([]runtimecontract.RuntimeDefinitionFocus(nil), scPred.Facts.DefinitionFocuses...)
		scCurr.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		_, scRes, _ := runCarryoverCommitWithMockOwners(
			t,
			testCarryoverRunRecord("run-1", "", &scPred),
			testCarryoverRunRecord("run-sc-partial", "run-1", nil),
			scPred,
			scCurr,
			nil,
		)
		scAgg := scRes.Aggregate
		if !scAgg.Facts.StateChange.Satisfied {
			t.Fatalf("expected partial carryover covering history (state_change focus) to satisfy StateChange even when StateChange.CoverageWorkItemIDs lists all CWIs: %+v", scAgg.Facts.StateChange)
		}

		// Unrelated CWI reopen preserves StateChange.Satisfied while history stays Open/Bound active carryover.
		unrelatedReopened, _, err := reopenRuntimeCWIs(scAgg.Facts, []runtimeCWIReopenTrigger{{
			CoverageWorkItemID: "cwi-1",
			TriggerRef:         "reconcile/cwi-1/stale",
			Reason:             "file_changed",
		}})
		if err != nil {
			t.Fatalf("reopenRuntimeCWIs(cwi-1): %v", err)
		}
		if !unrelatedReopened.StateChange.Satisfied {
			t.Fatalf("expected unrelated reopen of cwi-1 to keep StateChange.Satisfied while history carryover stays active: %+v", unrelatedReopened.StateChange)
		}

		// Same-Run reconciliation Retain + Drift Reopen on carried-over active HistoricalBehavior item.
		req := scAgg.Facts.ReconciliationContract
		if err := req.Validate(); err != nil {
			t.Fatalf("ReconciliationContract invalid: %v", err)
		}
		buildReconcileBatch := func(gen uint64, staleHistory bool) (runtimecontract.RuntimeCWIReconciliationRequest, runtimecontract.RuntimeCWIReconciliationBatch) {
			recReq := runtimecontract.RuntimeCWIReconciliationRequest{
				RequestID:                 fmt.Sprintf("reconcile-gen-%d", gen),
				WorkspaceID:               scAgg.Facts.WorkspaceID,
				RunID:                     scAgg.Facts.RunID,
				Scope:                     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
				DefinitionRevision:        scAgg.Facts.DefinitionRevision,
				BindingSetHash:            req.BindingSetHash,
				Bindings:                  req.Bindings,
				WorkspaceBaselineRevision: "rev-1",
				WorkspaceBaselineRef:      "ref-1",
				Generation:                gen,
			}
			recBatch := runtimecontract.RuntimeCWIReconciliationBatch{
				RequestID:      recReq.RequestID,
				WorkspaceID:    recReq.WorkspaceID,
				RunID:          recReq.RunID,
				Generation:     gen,
				BindingSetHash: recReq.BindingSetHash,
			}
			for _, b := range recReq.Bindings {
				for _, owner := range b.OwnerModuleIDs {
					st := runtimecontract.RuntimeCWIReconciliationObservationSatisfied
					if staleHistory && b.CoverageWorkItemID == "history" {
						st = runtimecontract.RuntimeCWIReconciliationObservationStale
					}
					obs := runtimecontract.RuntimeCWIReconciliationObservation{
						RequestID:          recReq.RequestID,
						WorkspaceID:        recReq.WorkspaceID,
						RunID:              recReq.RunID,
						Generation:         gen,
						CoverageWorkItemID: b.CoverageWorkItemID,
						BindingID:          b.BindingID,
						BindingHash:        b.BindingHash,
						OwnerModuleID:      owner,
						ObservedRevision:   "obs-1",
						Status:             st,
						ArtifactRefs:       append([]string(nil), b.ArtifactRefs...),
					}
					if st != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
						obs.OriginalDiagnostic = &runtimecontract.RuntimeOriginalDiagnostic{
							SchemaVersion:   runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
							OwnerModuleID:   owner,
							OriginalClass:   "reconciliation",
							OriginalCode:    "file_content_digest_mismatch",
							OriginalMessage: "file drifted by 1 byte",
							Signature:       "file-reconciliation/drift",
						}
					}
					recBatch.Observations = append(recBatch.Observations, obs.Normalized())
				}
			}
			recBatch.Hash = runtimecontract.StableRuntimeCWIReconciliationBatchHash(recBatch)
			return recReq, recBatch
		}
		scAggRepo := &controllerRepository{aggregate: &scAgg}
		scController, err := NewRuntimeController(scAggRepo)
		if err != nil {
			t.Fatalf("NewRuntimeController(scAgg): %v", err)
		}
		req1, batch1 := buildReconcileBatch(1, false)
		scAgg.Reconciliation.Request = &req1
		scAgg.Reconciliation.RequestHash = runtimecontract.StableRuntimeCWIReconciliationRequestHash(req1)
		*scAggRepo.aggregate = scAgg
		retainRes, err := scController.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind:      RuntimeInternalEventReconciliationBatchObserved,
			Scope:     RuntimeInternalEventScope{WorkspaceID: scAgg.Facts.WorkspaceID, RunID: scAgg.Facts.RunID},
			Authority: &RuntimeInternalAuthorityPayload{ReconciliationBatch: &batch1},
		})
		if err != nil {
			t.Fatalf("same-run Retain reconciliation failed: %v", err)
		}
		if row := runtimeCoverageByID(retainRes.Aggregate.Facts.Coverage)["history"]; row.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound || row.PredecessorCarryover == nil || !row.PredecessorCarryover.Active {
			t.Fatalf("expected Retain reconciliation to keep history Open/Bound active carryover: %+v", row)
		}
		if !retainRes.Aggregate.Facts.StateChange.Satisfied {
			t.Fatal("expected Retain reconciliation to preserve StateChange.Satisfied")
		}

		// Drift on history reopens it via commitReconciliationBatch and clears carryover StateChange.Satisfied.
		staleInput := scAgg.CloneRaw()
		req2, batch2 := buildReconcileBatch(2, true)
		staleInput.Reconciliation.Request = &req2
		staleInput.Reconciliation.RequestHash = runtimecontract.StableRuntimeCWIReconciliationRequestHash(req2)
		staleRepo := &controllerRepository{aggregate: &staleInput}
		staleController, err := NewRuntimeController(staleRepo)
		if err != nil {
			t.Fatalf("NewRuntimeController(staleInput): %v", err)
		}
		reopenRes, err := staleController.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind:      RuntimeInternalEventReconciliationBatchObserved,
			Scope:     RuntimeInternalEventScope{WorkspaceID: staleInput.Facts.WorkspaceID, RunID: staleInput.Facts.RunID},
			Authority: &RuntimeInternalAuthorityPayload{ReconciliationBatch: &batch2},
		})
		if err != nil {
			t.Fatalf("same-run drift Reopen reconciliation failed: %v", err)
		}
		reopenedHist := runtimeCoverageByID(reopenRes.Aggregate.Facts.Coverage)["history"]
		if reopenedHist.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened ||
			reopenedHist.State != runtimecontract.RuntimeCoverageItemStateOpen ||
			reopenedHist.CurrentBindingRef != nil ||
			reopenedHist.PredecessorCarryover == nil || reopenedHist.PredecessorCarryover.Active {
			t.Fatalf("expected drift reconciliation to reopen active carryover history: %+v", reopenedHist)
		}
		if reopenRes.Aggregate.Facts.StateChange.Satisfied {
			t.Fatalf("expected reopening history (state_change focus) to revoke carryover StateChange.Satisfied: %+v", reopenRes.Aggregate.Facts.StateChange)
		}
		for _, cf := range reopenRes.Aggregate.Facts.CompletedFocuses {
			if len(cf.CoverageWorkItemIDs) == 1 && cf.CoverageWorkItemIDs[0] == "history" {
				t.Fatalf("reopened history must move out of CompletedFocuses: %+v", cf)
			}
		}

		// Sub-case D1: active Open/Bound carryover historical item passes semantic binding purpose lineage
		// when SM-3 seals a new manifest for the next open focus ("current") without listing "history" in ProofObligations.
		d1Agg := scAgg.CloneRaw()
		d1Agg.Facts.Capabilities.ValidationKinds = append(d1Agg.Facts.Capabilities.ValidationKinds, runtimecontract.RuntimeBlockKindManagedValidationSession)
		shellCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID:   "semantic-shell-d1",
			OwnerModuleID:    runtimecontract.RuntimeModuleShell,
			OperationKinds:   []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			TargetRefs:       []string{"file_current.go"},
			ObservedRevision: "shell-rev-1",
			ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{
				{ID: "recipe-cwi-1", Command: "true"},
				{ID: "recipe-cwi-2", Command: "true"},
				{ID: "recipe-current", Command: "true"},
			},
		}
		shellCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)
		fileCatalogD1 := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID:   "semantic-file-d1",
			OwnerModuleID:    runtimecontract.RuntimeModuleFile,
			OperationKinds:   []string{"patch/apply", runtimecontract.StepKindFileWrite},
			TargetRefs:       []string{"file_history.go", "file_current.go"},
			ObservedRevision: "file-rev-1",
		}
		fileCatalogD1.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalogD1)
		d1Agg.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalogD1, shellCatalog}
		for _, cat := range d1Agg.Facts.Resources.OperationAdmissibilities {
			pr := runtimecontract.RuntimePrerequisite{
				ID:                   cat.PrerequisiteID,
				Kind:                 runtimecontract.PrerequisiteKindOperationAdmissibility,
				OwnerModuleID:        cat.OwnerModuleID,
				RequiredCapabilities: append([]string(nil), cat.OperationKinds...),
			}
			obs := runtimecontract.RuntimePrerequisiteObservation{
				PrerequisiteID: pr.ID,
				Kind:           pr.Kind,
				OwnerModuleID:  pr.OwnerModuleID,
				ContentHash:    cat.SnapshotID,
				Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
					Domain:        runtimecontract.RuntimeResourceOwnerCatalog,
					OwnerModuleID: cat.OwnerModuleID,
					SubjectRef:    "test_catalog",
					Revision:      cat.ObservedRevision,
				}},
			}
			obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)
			d1Agg.Facts.Prerequisites.Satisfied = append(d1Agg.Facts.Prerequisites.Satisfied, pr)
			d1Agg.Facts.Resources.PrerequisiteObservations = append(d1Agg.Facts.Resources.PrerequisiteObservations, obs)
		}
		currFocusManifest, err := runtimecontract.CompileRuntimeSemanticPlanManifestForCoverage(
			d1Agg.Facts.WorkspaceID,
			d1Agg.Facts.RunID,
			d1Agg.Definition,
			d1Agg.Facts.DefinitionSeed,
			d1Agg.Facts.DefinitionFocuses,
			d1Agg.Facts.Activation.ExecutionContract,
			d1Agg.Facts.Resources.OperationAdmissibilities,
			[]common.CoverageWorkItemID{"current"},
		)
		if err != nil {
			t.Fatalf("D1: CompileRuntimeSemanticPlanManifestForCoverage failed: %v", err)
		}
		d1Agg.SemanticPlanning.Phase = runtimecontract.RuntimeSemanticPlanningOrderRequestOpen
		d1Agg.SemanticPlanning.Manifest = &currFocusManifest
		d1Agg.SemanticPlanning.LogicalRequestID = "semantic-order-req-d1"
		d1Agg.SemanticPlanning.StablePrefixHash = carryoverSHA256Hex("prefix-d1")
		if err := validateRuntimeSemanticBindingPurposeInvariant(d1Agg); err != nil {
			t.Fatalf("D1: active Open/Bound carryover historical item failed semantic binding purpose invariant: %v", err)
		}
		if err := d1Agg.Validate(); err != nil {
			t.Fatalf("D1: active Open/Bound carryover historical item failed Aggregate.Validate() after SM-3 manifest seal: %v", err)
		}
		// Negative D1 check: a non-carryover Open/Bound item with a foreign SemanticManifestHash must still fail.
		foreignD1 := d1Agg.CloneRaw()
		for i := range foreignD1.Facts.Coverage {
			if foreignD1.Facts.Coverage[i].ID == "history" {
				foreignD1.Facts.Coverage[i].PredecessorCarryover = nil
				foreignD1.Facts.Coverage[i].BindingLineage = nil
			}
		}
		foreignD1.PredecessorCarryover.AdmittedCoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		if err := validateRuntimeSemanticBindingPurposeInvariant(foreignD1); err == nil {
			t.Fatal("expected non-carryover Open/Bound item with foreign manifest hash to fail semantic binding purpose validation")
		}
		if err := foreignD1.Validate(); err == nil {
			t.Fatal("expected non-carryover Open/Bound item with foreign manifest hash to fail aggregate validation")
		}

		// Sub-case D2: multi-state_change focus workspace (history=state_change executed, vcs_snapshot=state_change unexecuted,
		// StateChange.CoverageWorkItemIDs contains all CWIs): carryover satisfies StateChange via exact provenance,
		// chains run-1 -> run-2 -> run-3, recovers run-018(Satisfied=false, active history carryover) -> run-019,
		// preserves StateChange on unrelated reopen, and revokes StateChange when history is reopened.
		multiSCCWIs := []common.CoverageWorkItemID{"cwi-1", "history", "current", "vcs_snapshot"}
		multiPred := testCarryoverAggregateFixture(t, "run-sc-1", "op-v1", multiSCCWIs, nil, nil, false)
		settlePredecessorCarryoverSourceCWI(&multiPred, "cwi-1", carryoverSHA256Hex("file-1"))
		multiInvSources := []runtimecontract.RuntimeDefinitionSource{{
			CandidateItemRef: "goal", ItemRef: "goal-formal", SourceScope: "goal", SourceID: "goal", Text: multiPred.Definition.GoalDefinition,
		}}
		multiInv := runtimecontract.RuntimeSourceObligationInventory{
			SchemaVersion:      runtimecontract.RuntimeSourceObligationInventorySchemaCurrent,
			CandidateHash:      "candidate-hash-multi",
			SpecificationHash:  "specification-hash-multi",
			DefinitionRevision: multiPred.Facts.DefinitionRevision,
			StartupInputHash:   multiPred.Definition.StartupInputHash,
			EvidencePurposeMappings: []runtimecontract.RuntimeEvidencePurposeMapping{{
				ContractRef:       runtimecontract.RuntimeCrossCWIEvidencePurpose,
				HistoricalItemRef: "history",
				AcceptanceItemRef: "current",
			}},
			Resources: []runtimecontract.RuntimeSourceResource{{ID: "input", Ref: "input-ref", SnapshotHash: "input-hash", Required: true, Available: true}},
		}
		for _, item := range multiPred.Facts.DefinitionSeed.CoverageItems {
			candRef := string(item.ID)
			multiInvSources = append(multiInvSources, runtimecontract.RuntimeDefinitionSource{
				CandidateItemRef: candRef,
				ItemRef:          candRef + "-formal",
				SourceScope:      item.SourceScope,
				SourceID:         item.SourceID,
				Text:             item.TargetText,
			})
			reqID := "sreq-" + candRef
			obID := "sobl-" + candRef
			multiInv.Requirements = append(multiInv.Requirements, runtimecontract.RuntimeSourceRequirement{
				ID:             reqID,
				DimensionID:    "dim-1",
				Required:       true,
				SourceKind:     "USER_EXPLICIT",
				SourceItemRefs: []string{candRef},
				ResourceIDs:    []string{"input"},
				Text:           item.TargetText,
			})
			multiInv.Obligations = append(multiInv.Obligations, runtimecontract.RuntimeSourceObligation{
				ID:            obID,
				RequirementID: reqID,
				DoDItemRefs:   []string{candRef},
				Text:          item.TargetText,
			})
			multiInv.Verifications = append(multiInv.Verifications, runtimecontract.RuntimeSourceVerification{
				ID:                    "verify-" + candRef,
				ObligationID:          obID,
				Declaration:           "check-" + candRef,
				ProfileID:             "profile-1",
				EvidenceRequirementID: item.SourceID,
				Scope:                 item.SourceScope,
			})
		}
		multiInv.Sources = multiInvSources
		multiInv = multiInv.WithHash()
		multiCompiled, err := runtimecontract.CompileRuntimeEvidencePurposeMappingCoverage(multiInv, multiPred.Facts.DefinitionSeed.CoverageItems)
		if err != nil {
			t.Fatalf("CompileRuntimeEvidencePurposeMappingCoverage(multi): %v", err)
		}
		for i := range multiCompiled {
			multiCompiled[i].SourceObligationChecks, err = runtimecontract.CompileRuntimeSourceObligationChecks(multiInv, multiCompiled[i])
			if err != nil {
				t.Fatalf("CompileRuntimeSourceObligationChecks(multi %s): %v", multiCompiled[i].ID, err)
			}
		}
		multiPred.Definition.SourceObligations = &multiInv
		multiPred.Facts.DefinitionSeed.SourceObligations = &multiInv
		multiPred.Facts.DefinitionSeed.CoverageItems = multiCompiled
		multiPred.Facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(multiPred.Facts.DefinitionSeed)
		multiPred.SemanticPlanning.DefinitionSeedHash = multiPred.Facts.DefinitionSeed.Hash
		var multiReqs []runtimecontract.RuntimeProfileEvidenceRequirement
		multiByID := make(map[common.CoverageWorkItemID]runtimecontract.RuntimeCoverageItem, len(multiCompiled))
		for _, item := range multiCompiled {
			multiByID[item.ID] = item
		}
		multiHistSrc := *multiByID["history"].HistoricalAcceptance
		configureMultiFocuses := func(facts *runtimecontract.RuntimeFacts, buildReqs bool) {
			upd := func(f *runtimecontract.CoverageFocus) {
				if len(f.CoverageWorkItemIDs) != 1 {
					return
				}
				id := f.CoverageWorkItemIDs[0]
				item := multiByID[id]
				if id == "history" {
					f.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange}
					f.AcceptedStepKinds = []string{runtimecontract.StepKindFileWrite}
					if buildReqs {
						multiReqs = append(multiReqs, runtimecontract.RuntimeProfileEvidenceRequirement{
							ID: item.SourceID, Scope: item.SourceScope,
							RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
							AcceptedStepKinds:     []string{runtimecontract.StepKindFileWrite},
						})
					}
				} else if id == "vcs_snapshot" {
					f.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation}
					f.AcceptedStepKinds = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
					f.ValidationRecipeID = "recipe-" + string(id)
					if buildReqs {
						multiReqs = append(multiReqs, runtimecontract.RuntimeProfileEvidenceRequirement{
							ID: item.SourceID, Scope: item.SourceScope,
							RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation},
							AcceptedStepKinds:     []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession},
							ValidationRecipeID:    "recipe-" + string(id),
						})
					}
				} else {
					f.RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
					f.AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
					f.ValidationRecipeID = "recipe-" + string(id)
					if buildReqs {
						multiReqs = append(multiReqs, runtimecontract.RuntimeProfileEvidenceRequirement{
							ID: item.SourceID, Scope: item.SourceScope,
							RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
							AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
							ValidationRecipeID:    "recipe-" + string(id),
						})
					}
				}
			}
			upd(&facts.Focus)
			for i := range facts.RemainingFocuses {
				upd(&facts.RemainingFocuses[i])
			}
			for i := range facts.CompletedFocuses {
				upd(&facts.CompletedFocuses[i])
			}
			for i := range facts.DefinitionFocuses {
				id := facts.DefinitionFocuses[i].CoverageWorkItemIDs[0]
				if id == "history" {
					facts.DefinitionFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange}
					facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.StepKindFileWrite}
					facts.DefinitionFocuses[i].ValidationRecipeID = ""
				} else if id == "vcs_snapshot" {
					facts.DefinitionFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange, runtimecontract.EvidenceKindValidation}
					facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.StepKindFileWrite, runtimecontract.RuntimeBlockKindManagedValidationSession}
					facts.DefinitionFocuses[i].ValidationRecipeID = "recipe-" + string(id)
				} else {
					facts.DefinitionFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
					facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
					facts.DefinitionFocuses[i].ValidationRecipeID = "recipe-" + string(id)
				}
			}
		}
		configureMultiFocuses(&multiPred.Facts, true)
		multiProfiles := []runtimecontract.RuntimeProfileContract{{ID: "profile-1", EvidenceRequirements: multiReqs}}
		multiPred.Facts.Activation.ExecutionContract.ProfileContracts = multiProfiles
		// Complete history on multiPred (keeping vcs_snapshot + current open).
		var multiHistFocus runtimecontract.CoverageFocus
		var multiRem []runtimecontract.CoverageFocus
		for _, f := range append([]runtimecontract.CoverageFocus{multiPred.Facts.Focus}, multiPred.Facts.RemainingFocuses...) {
			f = f.Normalized()
			if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] == "history" {
				multiHistFocus = f
			} else {
				multiRem = append(multiRem, f)
			}
		}
		multiHistFocus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{{
			ID:                   "binding-sc-history",
			FocusID:              multiHistFocus.ID,
			CoverageWorkItemID:   "history",
			DefinitionRevision:   multiPred.Facts.DefinitionRevision,
			HistoricalAcceptance: &multiHistSrc,
			Proofs: []runtimecontract.CoverageEvidenceProof{{
				EvidenceKind:          runtimecontract.EvidenceKindStateChange,
				RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				AllowedOperationKinds: []string{runtimecontract.StepKindFileWrite},
			}},
			TargetRefs:     []string{"file_history.go"},
			DeclarationRef: runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef(multiByID["history"].SourceScope, multiByID["history"].SourceID),
		}}
		multiHistFocus.CoverageEvidenceBindings[0].Hash = runtimecontract.StableCoverageEvidenceBindingHash(multiHistFocus.CoverageEvidenceBindings[0])
		multiHistRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(multiHistFocus.CoverageEvidenceBindings[0], carryoverSHA256Hex("manifest"))
		for i := range multiPred.Facts.Coverage {
			if multiPred.Facts.Coverage[i].ID == "history" {
				multiPred.Facts.Coverage[i].State = runtimecontract.RuntimeCoverageItemStateOpen
				multiPred.Facts.Coverage[i].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateBound
				multiPred.Facts.Coverage[i].FocusID = multiHistFocus.ID
				multiPred.Facts.Coverage[i].CurrentBindingRef = &multiHistRef
				multiPred.Facts.Coverage[i].BindingLineage = []runtimecontract.RuntimeCWIBindingRef{multiHistRef}
				multiPred.Facts.Coverage[i].HistoricalBehavior = &runtimecontract.RuntimeHistoricalBehaviorCompletion{
					Source:       multiHistSrc,
					BindingRef:   multiHistRef,
					DispatchID:   "dispatch-history",
					EvidenceRefs: []string{"ev-multi-history-1"},
				}
			}
		}
		multiPred.Facts.CompletedFocuses = append(multiPred.Facts.CompletedFocuses, multiHistFocus.Normalized())
		multiPred.Facts.Focus = multiRem[0]
		multiPred.Facts.RemainingFocuses = multiRem[1:]
		multiPred.Facts.Evidence.Accepted = append(multiPred.Facts.Evidence.Accepted, runtimecontract.EvidenceFact{
			ID:                  "ev-multi-history-1",
			Kind:                runtimecontract.EvidenceKindStateChange,
			DispatchID:          "dispatch-history",
			FocusID:             multiHistFocus.ID,
			BindingRefs:         []string{multiHistFocus.CoverageEvidenceBindings[0].ID},
			CoverageWorkItemIDs: []common.CoverageWorkItemID{"history"},
			OwnerRevisionSet: &runtimecontract.RuntimeOwnerRevisionSet{
				DefinitionRevision: multiPred.Facts.DefinitionRevision,
				Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
					OwnerKind:       "capability",
					OwnerInstanceID: runtimecontract.RuntimeModuleFile + "/ws-1",
					ResourceKind:    string(runtimecontract.RuntimeResourceWorkspaceTarget),
					ResourceID:      "file_history.go",
					Revision:        carryoverSHA256Hex("history-file"),
				}},
			},
		})
		multiPred.Facts.StateChange = runtimecontract.RuntimeStateChangeLedger{
			Required:            true,
			Satisfied:           true,
			CoverageWorkItemIDs: multiSCCWIs,
			EvidenceRefs:        []string{"ev-multi-history-1"},
		}
		makeMultiCurr := func(runID common.RunID) RuntimeAggregate {
			agg := testCarryoverAggregateFixture(t, runID, "op-v1", multiSCCWIs, nil, nil, false)
			agg.Definition.SourceObligations = &multiInv
			agg.Facts.DefinitionSeed.SourceObligations = &multiInv
			agg.Facts.DefinitionSeed.CoverageItems = multiCompiled
			agg.Facts.DefinitionSeed.Hash = multiPred.Facts.DefinitionSeed.Hash
			agg.SemanticPlanning.DefinitionSeedHash = multiPred.Facts.DefinitionSeed.Hash
			configureMultiFocuses(&agg.Facts, false)
			agg.Facts.Activation.ExecutionContract.ProfileContracts = multiProfiles
			agg.Facts.StateChange = runtimecontract.RuntimeStateChangeLedger{
				Required:            true,
				CoverageWorkItemIDs: multiSCCWIs,
			}
			return agg
		}
		_, multiRes2, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-sc-1", "", &multiPred), testCarryoverRunRecord("run-sc-2", "run-sc-1", nil), multiPred, makeMultiCurr("run-sc-2"), nil)
		multiAgg2 := multiRes2.Aggregate
		if !multiAgg2.Facts.StateChange.Satisfied || len(extractCarryoverStateChangeRefCWIIDs(multiAgg2.Facts.StateChange.EvidenceRefs)) != 1 || extractCarryoverStateChangeRefCWIIDs(multiAgg2.Facts.StateChange.EvidenceRefs)[0] != "history" {
			t.Fatalf("D2: expected partial multi-state_change carryover to satisfy StateChange with explicit history ref, got %+v", multiAgg2.Facts.StateChange)
		}
		// Chained run-sc-2 -> run-sc-3 preserves StateChange.Satisfied with trailing vcs_snapshot still open.
		_, multiRes3, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-sc-2", "run-sc-1", &multiAgg2), testCarryoverRunRecord("run-sc-3", "run-sc-2", nil), multiAgg2, makeMultiCurr("run-sc-3"), nil)
		if !multiRes3.Aggregate.Facts.StateChange.Satisfied || len(extractCarryoverStateChangeRefCWIIDs(multiRes3.Aggregate.Facts.StateChange.EvidenceRefs)) != 1 {
			t.Fatalf("D2: expected chained multi-state_change carryover run-sc-2 -> run-sc-3 to keep StateChange.Satisfied: %+v", multiRes3.Aggregate.Facts.StateChange)
		}
		// run-018 -> run-019 recovery: predecessor has StateChange.Satisfied=false, empty EvidenceRefs,
		// but active history carryover with File digests recovers StateChange.Satisfied=true in successor.
		unsatPred := multiAgg2.CloneRaw()
		unsatPred.Facts.StateChange.Satisfied = false
		unsatPred.Facts.StateChange.EvidenceRefs = nil
		unsatPred.Facts.StateChange.LastEvidenceRevision = ""
		_, recoveredRes, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-sc-2", "run-sc-1", &unsatPred), testCarryoverRunRecord("run-sc-rec", "run-sc-2", nil), unsatPred, makeMultiCurr("run-sc-rec"), nil)
		if !recoveredRes.Aggregate.Facts.StateChange.Satisfied {
			t.Fatalf("D2: expected active File-verified state_change carryover in run-018-like predecessor to restore StateChange.Satisfied in successor: %+v", recoveredRes.Aggregate.Facts.StateChange)
		}
		// Unrelated reopen keeps StateChange.Satisfied=true; history reopen revokes StateChange.Satisfied=false.
		keepSC, _, err := reopenRuntimeCWIs(multiAgg2.Facts, []runtimeCWIReopenTrigger{{
			CoverageWorkItemID: "cwi-1",
			TriggerRef:         "reconcile/cwi-1/stale",
			Reason:             "file_changed",
		}})
		if err != nil || !keepSC.StateChange.Satisfied {
			t.Fatalf("D2: unrelated reopen of cwi-1 should preserve StateChange.Satisfied: err=%v sc=%+v", err, keepSC.StateChange)
		}
		revokedSC, _, err := reopenRuntimeCWIs(multiAgg2.Facts, []runtimeCWIReopenTrigger{{
			CoverageWorkItemID: "history",
			TriggerRef:         "reconcile/history/stale",
			Reason:             "file_changed",
		}})
		if err != nil || revokedSC.StateChange.Satisfied || len(revokedSC.StateChange.EvidenceRefs) != 0 {
			t.Fatalf("D2: reopening history must revoke carryover StateChange.Satisfied: err=%v sc=%+v", err, revokedSC.StateChange)
		}

		// Sub-case D3: drift-reopened carryover historical item (PredecessorCarryover.Active=false)
		// can seal SM-3, re-execute fresh through real RuntimeController transitions, and record
		// HistoricalBehavior without failing Aggregate.Validate().
		d3Agg := reopenRes.Aggregate.CloneRaw()
		d3Agg.Facts.Activation.ExecutionContract.OperationContractRevision = runtimecontract.RuntimeOperationContractRevision()
		for i := range d3Agg.Facts.DefinitionFocuses {
			if len(d3Agg.Facts.DefinitionFocuses[i].CoverageWorkItemIDs) == 1 && d3Agg.Facts.DefinitionFocuses[i].CoverageWorkItemIDs[0] == "history" {
				d3Agg.Facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindPatchApply}
			}
		}
		for pIdx := range d3Agg.Facts.Activation.ExecutionContract.ProfileContracts {
			reqs := d3Agg.Facts.Activation.ExecutionContract.ProfileContracts[pIdx].EvidenceRequirements
			for rIdx := range reqs {
				if reqs[rIdx].ID == compiledByID["history"].SourceID {
					reqs[rIdx].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindPatchApply}
				}
			}
		}
		d3Agg.Facts.DefinitionSeed.PolicyHash = runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(d3Agg.Definition, d3Agg.Facts.Activation.ExecutionContract)
		d3Agg.Facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(d3Agg.Facts.DefinitionSeed)
		d3Agg.SemanticPlanning.DefinitionSeedHash = d3Agg.Facts.DefinitionSeed.Hash
		d3Agg.Facts.Capabilities.ValidationKinds = append(d3Agg.Facts.Capabilities.ValidationKinds, runtimecontract.RuntimeBlockKindManagedValidationSession)
		fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "semantic-file-d3",
			OwnerModuleID:  runtimecontract.RuntimeModuleFile,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindPatchApply},
			OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
				Kind:                  runtimecontract.RuntimeBlockKindPatchApply,
				VariantID:             "file_write",
				AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
			}},
			TargetRefs:       []string{"file_history.go"},
			ObservedRevision: "file-rev-1",
		}
		fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
		d3Agg.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog, shellCatalog}
		for _, cat := range d3Agg.Facts.Resources.OperationAdmissibilities {
			pr := runtimecontract.RuntimePrerequisite{
				ID:                   cat.PrerequisiteID,
				Kind:                 runtimecontract.PrerequisiteKindOperationAdmissibility,
				OwnerModuleID:        cat.OwnerModuleID,
				RequiredCapabilities: append([]string(nil), cat.OperationKinds...),
			}
			obs := runtimecontract.RuntimePrerequisiteObservation{
				PrerequisiteID: pr.ID,
				Kind:           pr.Kind,
				OwnerModuleID:  pr.OwnerModuleID,
				ContentHash:    cat.SnapshotID,
				Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
					Domain:        runtimecontract.RuntimeResourceOwnerCatalog,
					OwnerModuleID: cat.OwnerModuleID,
					SubjectRef:    "workspace_deliverable",
					Revision:      cat.ObservedRevision,
				}},
			}
			obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)
			d3Agg.Facts.Prerequisites.Satisfied = append(d3Agg.Facts.Prerequisites.Satisfied, pr)
			d3Agg.Facts.Resources.PrerequisiteObservations = append(d3Agg.Facts.Resources.PrerequisiteObservations, obs)
		}
		if d3Agg.Facts.Resources.ProviderCeiling == nil {
			d3Agg.Facts.Resources.ProviderCeiling = runtimeSubmissionTestCeiling(d3Agg.Facts)
		}
		d3Agg.Facts.Prerequisites.Satisfied = append(d3Agg.Facts.Prerequisites.Satisfied, d3Agg.Facts.Prerequisites.Pending...)
		d3Agg.Facts.Prerequisites.Pending = nil
		var d3HistFocus runtimecontract.CoverageFocus
		var d3Rem []runtimecontract.CoverageFocus
		for _, f := range append([]runtimecontract.CoverageFocus{d3Agg.Facts.Focus}, d3Agg.Facts.RemainingFocuses...) {
			f = f.Normalized()
			if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] == "history" {
				d3HistFocus = f
			} else {
				d3Rem = append(d3Rem, f)
			}
		}
		d3HistFocus.RequireTargetGrounding = false
		d3HistFocus.TargetRefs = []string{"file_history.go"}
		d3HistFocus.TargetSelectorRef = ""
		d3HistFocus.TargetSelectorOwnerRef = ""
		d3HistFocus.TargetSelectorSubjectRef = ""
		d3HistFocus.TargetSelectorCandidateRefs = nil
		d3HistFocus.ProspectiveTargetAllOfConstraintRefs = nil
		d3HistFocus.ProspectiveTargetRefs = nil
		d3Agg.Facts.Focus = d3HistFocus
		d3Agg.Facts.RemainingFocuses = d3Rem
		d3ReducedFacts, d3ReducedDecision, err := reduceRuntimeAggregateWithDirective(d3Agg, d3Agg.Facts, nil)
		if err != nil {
			t.Fatalf("D3: reduceRuntimeAggregateWithDirective: %v", err)
		}
		d3Agg.Facts = d3ReducedFacts
		d3Agg.Decision = d3ReducedDecision
		if len(d3Agg.Facts.Prerequisites.Pending) != 0 {
			t.Fatalf("D3: unexpected pending prerequisites after reduce: %+v", d3Agg.Facts.Prerequisites.Pending)
		}
		d3Manifest, err := runtimecontract.CompileRuntimeSemanticPlanManifestForCoverage(
			d3Agg.Facts.WorkspaceID,
			d3Agg.Facts.RunID,
			d3Agg.Definition,
			d3Agg.Facts.DefinitionSeed,
			d3Agg.Facts.DefinitionFocuses,
			d3Agg.Facts.Activation.ExecutionContract,
			d3Agg.Facts.Resources.OperationAdmissibilities,
			[]common.CoverageWorkItemID{"history"},
		)
		if err != nil {
			t.Fatalf("D3: CompileRuntimeSemanticPlanManifestForCoverage failed: %v", err)
		}
		d3Repo := &controllerRepository{aggregate: &d3Agg}
		d3Controller, err := NewRuntimeController(d3Repo)
		if err != nil {
			t.Fatalf("D3: NewRuntimeController: %v", err)
		}
		d3Order := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion:      runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:       d3Manifest.Hash,
			DefinitionSeedHash: d3Manifest.DefinitionSeedHash,
			PlanStep:           runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder:      []common.CoverageWorkItemID{"history"},
		}
		d3Proposal := runtimecontract.RuntimeSemanticProofProposal{
			CoverageWorkItemID:    "history",
			OwnerModuleID:         runtimecontract.RuntimeModuleFile,
			OperationKind:         runtimecontract.RuntimeBlockKindPatchApply,
			OperationVariantID:    "file_write",
			Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"file_history.go"}},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
			DeclarationRef:        runtimeTestSemanticDeclarationRef(d3Manifest, "history"),
		}
		d3Feasibility := runtimecontract.RuntimeSemanticProofFeasibility{
			SchemaVersion:      runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent,
			ManifestHash:       d3Manifest.Hash,
			DefinitionSeedHash: d3Manifest.DefinitionSeedHash,
			CoverageWorkItemID: "history",
			ProposalHash:       runtimecontract.StableRuntimeSemanticProofProposalHash(d3Proposal),
			OwnerModuleID:      runtimecontract.RuntimeModuleFile,
			CatalogSnapshotID:  fileCatalog.SnapshotID,
			Status:             runtimecontract.RuntimeSemanticFeasibilityFeasible,
			ObservedRevision:   fileCatalog.ObservedRevision,
			TargetRefs:         []string{"file_history.go"},
		}
		d3Agg = sealFirstTwoItemSemanticBatch(t, d3Controller, d3Agg, d3Manifest, d3Order, []runtimecontract.RuntimeSemanticProofProposal{d3Proposal}, []runtimecontract.RuntimeSemanticProofFeasibility{d3Feasibility})
		origHistContent := "package old\n"
		origHistHash := carryoverSHA256Hex(origHistContent)
		for _, pending := range append([]runtimecontract.RuntimePrerequisite(nil), d3Agg.Facts.Prerequisites.Pending...) {
			if pending.Kind != runtimecontract.PrerequisiteKindTargetSnapshot {
				t.Fatalf("D3: unexpected post-seal pending prerequisite: %+v", pending)
			}
			snapshot := runtimecontract.TargetSnapshot{
				TargetRef:    pending.SubjectRef,
				Content:      origHistContent,
				ContentHash:  origHistHash,
				ContentState: runtimecontract.SnapshotContentStateComplete,
			}
			observed := runtimecontract.RuntimePrerequisiteObservation{
				PrerequisiteID: pending.ID,
				Kind:           pending.Kind,
				OwnerModuleID:  pending.OwnerModuleID,
				ContentHash:    snapshot.ContentHash,
				Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
					Domain:        runtimecontract.RuntimeResourceWorkspaceTarget,
					OwnerModuleID: runtimecontract.RuntimeModuleFile,
					SubjectRef:    snapshot.TargetRef,
					Revision:      snapshot.ContentHash,
				}},
			}
			observed.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observed)
			prereqRes, pErr := d3Controller.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
				Kind:      RuntimeInternalEventPrerequisiteObserved,
				Scope:     RuntimeInternalEventScope{WorkspaceID: d3Agg.Facts.WorkspaceID, RunID: d3Agg.Facts.RunID},
				Authority: &RuntimeInternalAuthorityPayload{PrerequisiteResults: []PrerequisiteResult{{PrerequisiteID: pending.ID, TargetSnapshot: &snapshot, Observation: &observed}}},
			})
			if pErr != nil {
				t.Fatalf("D3: ApplyInternalEvent(PrerequisiteObserved): %v", pErr)
			}
			d3Agg = prereqRes.Aggregate
		}
		patchType := "file_write"
		histContent := "package hist\n"
		d3Agg, err = beginAndAcceptCandidate(t, d3Controller, d3Agg, runtimecontract.RuntimeCandidate{
			StateChange: &runtimecontract.StateChangeCandidate{
				Operations: []runtimecontract.StateChangingOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID:                  "reexec-hist",
						Kind:                runtimecontract.RuntimeBlockKindPatchApply,
						CoverageWorkItemIDs: []common.CoverageWorkItemID{"history"},
						TargetRefs:          []string{"file_history.go"},
						Parameters:          []runtimecontract.OperationParameter{{Name: "patchType", String: &patchType}, {Name: "content", String: &histContent}, {Name: "baseHash", String: &origHistHash}},
					},
				}},
			},
		})
		if err != nil {
			t.Fatalf("D3: beginAndAcceptCandidate: %v", err)
		}
		d3Claimed, d3Receipt := lineageReceiptClaim(t, d3Controller, d3Agg)
		reads := (runtimecontract.RuntimeOwnerRevisionSet{
			DefinitionRevision: d3Agg.Facts.DefinitionRevision,
			Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
				OwnerKind:       "capability",
				OwnerInstanceID: runtimecontract.RuntimeModuleFile + "/ws-1",
				ResourceKind:    string(runtimecontract.RuntimeResourceWorkspaceTarget),
				ResourceID:      "file_history.go",
				Revision:        d3Receipt.BeforeHash,
				DependencyHash:  carryoverSHA256Hex("dep-d3-read"),
			}},
		}).WithHash()
		post := *runtimecontract.CloneRuntimeOwnerRevisionSet(&reads)
		post.Entries[0].ResourceKind = "workspace_target_content"
		post.Entries[0].Revision = d3Receipt.AfterHash
		post.Entries[0].DependencyHash = carryoverSHA256Hex("dep-d3-post")
		post = post.WithHash()
		d3Receipt.Evidence.OwnerRevisionSet = &reads
		d3Receipt.Evidence.ApplicabilityDependencies = &runtimecontract.RuntimeEvidenceApplicabilityDependencies{
			ProtocolRef:      runtimecontract.RuntimeEvidenceApplicabilityDependenciesProtocol,
			OwnerRevisionSet: post,
			PurposeRef:       runtimecontract.RuntimeHistoricalEffectProofV1,
			OwnerModuleID:    runtimecontract.RuntimeModuleFile,
			OperationKind:    runtimecontract.RuntimeBlockKindPatchApply,
			OwnerContractRef: runtimecontract.RuntimeFileHistoricalEffectProofV1,
		}
		d3Committed := lineageReceiptObserve(t, d3Controller, d3Claimed, d3Receipt)
		d3Evidence := lineageReceiptEvidence(t, d3Committed, d3Receipt)
		d3EvRes, err := d3Controller.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind:        RuntimeInternalEventOperationEvidenceObserved,
			Scope:       lineageReceiptScope(d3Committed),
			Transaction: &RuntimeInternalTransactionPayload{ExecutionEvidence: &d3Evidence},
		})
		if err != nil {
			t.Fatalf("D3: ApplyInternalEvent(OperationEvidenceObserved): %v", err)
		}
		d3Agg = d3EvRes.Aggregate
		if err := d3Agg.Validate(); err != nil {
			t.Fatalf("D3: expected drift-reopened carryover with fresh HistoricalBehavior to pass Aggregate.Validate(): %v", err)
		}
		reexecRow := runtimeCoverageByID(d3Agg.Facts.Coverage)["history"]
		if reexecRow.HistoricalBehavior == nil || reexecRow.PredecessorCarryover == nil || reexecRow.PredecessorCarryover.Active ||
			reexecRow.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound ||
			reexecRow.State != runtimecontract.RuntimeCoverageItemStateOpen {
			t.Fatalf("D3: unexpected re-executed history row state: %+v", reexecRow)
		}
		// Negative D3 check: active carryover (Active=true) combined with fresh HistoricalBehavior must fail.
		badD3 := d3Agg.CloneRaw()
		for i := range badD3.Facts.Coverage {
			if badD3.Facts.Coverage[i].ID == "history" {
				badD3.Facts.Coverage[i].PredecessorCarryover.Active = true
			}
		}
		if err := badD3.Validate(); err == nil {
			t.Fatal("D3: expected active carryover combined with HistoricalBehavior to fail Aggregate.Validate()")
		}
	})
}
