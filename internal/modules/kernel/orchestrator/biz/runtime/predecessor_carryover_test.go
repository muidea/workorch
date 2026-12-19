package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/semanticplan"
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

	t.Run("1b_terminal_historical_completed_dispatch_allows_prior_operation_contract_revision", func(t *testing.T) {
		const priorOpRev = "operation-contract-prior-binary-v0"
		cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2", "cwi-3"}
		predAgg := testCarryoverAggregateFixture(t, "run-1", priorOpRev, cwIs, nil, nil, false)

		tx := runtimecontract.AuthorityTransaction{
			FocusID:                   predAgg.Facts.Focus.ID,
			State:                     runtimecontract.ConvergenceStateNeedGovernance,
			RequiredOutputHash:        "req-out-prior",
			DefinitionRevision:        predAgg.Facts.DefinitionRevision,
			EvidenceRevision:          predAgg.Facts.EvidenceRevision,
			CapabilityStateHash:       "cap-prior",
			PrerequisiteFreshnessHash: "fresh-prior",
			OperationContractRevision: priorOpRev,
			AuthorityInputID:          "auth-input-prior",
			Attempt:                   0,
		}
		tx.AuthoritySnapshotID = runtimecontract.StableAuthoritySnapshotIDForTransaction(predAgg.Facts.WorkspaceID, predAgg.Facts.RunID, tx)
		cand := runtimecontract.RuntimeCandidate{Governance: &runtimecontract.GovernanceCandidate{
			ExternalDependency: runtimecontract.ExternalDependency{
				Kind:       "permission",
				SubjectRef: "remote-system",
				Reason:     "historical predecessor dependency wait",
			},
		}}
		candidateHash := runtimecontract.StableRuntimeCandidateHash(cand)
		dispatchID := runtimecontract.StableRuntimeDispatchID(tx, candidateHash)
		histDispatch := runtimecontract.RuntimeDispatchRecord{
			ID:                    dispatchID,
			WorkspaceID:           predAgg.Facts.WorkspaceID,
			RunID:                 predAgg.Facts.RunID,
			State:                 runtimecontract.RuntimeDispatchStateInvalidated,
			Transaction:           tx,
			Candidate:             cand,
			CandidateHash:         candidateHash,
			CandidateManifestHash: "manifest-prior",
			CoverageBindings:      append([]runtimecontract.CoverageEvidenceBinding(nil), predAgg.Facts.Focus.CoverageEvidenceBindings...),
			CoverageBindingHash:   runtimecontract.StableRuntimeCoverageEvidenceBindingSnapshotHash(predAgg.Facts.Focus.CoverageEvidenceBindings),
		}
		histDispatch.DispatchAuthorityHash = runtimecontract.StableRuntimeDispatchAuthorityHash(histDispatch)
		predAgg.CompletedDispatches = []runtimecontract.RuntimeDispatchRecord{histDispatch}

		// Non-terminal run carrying priorOpRev completed dispatch must stay rejected.
		predAgg.Decision.State = runtimecontract.ConvergenceStateNeedStateChange
		predAgg.Decision.Terminal = nil
		predAgg.Termination = nil
		if err := predAgg.Validate(); err == nil || !strings.Contains(err.Error(), "operation contract revision mismatch") {
			t.Fatalf("non-terminal run accepted prior OperationContractRevision dispatch: %v", err)
		}

		predAgg.Decision.State = runtimecontract.ConvergenceStateFailed
		predAgg.Decision.Terminal = &runtimecontract.RuntimeTerminalDecision{Code: "failed", Summary: "prior binary failure"}
		if err := predAgg.Validate(); err != nil {
			t.Fatalf("terminal run with prior OperationContractRevision dispatch failed Validate: %v", err)
		}

		// Terminal run with mismatched dispatch vs execution contract revision must stay rejected.
		predAgg.Facts.Activation.ExecutionContract.OperationContractRevision = "operation-contract-mismatch"
		if err := predAgg.Validate(); err == nil || !strings.Contains(err.Error(), "does not match terminal run contract revision") {
			t.Fatalf("terminal run accepted mismatched dispatch vs execution OperationContractRevision: %v", err)
		}
		predAgg.Facts.Activation.ExecutionContract.OperationContractRevision = priorOpRev

		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-2", carryoverSHA256Hex("file-2"))
		currAgg := testCarryoverAggregateFixture(t, "run-2", runtimecontract.RuntimeOperationContractRevision(), cwIs, nil, nil, false)
		_, res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		wantAdmitted := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
		if !reflect.DeepEqual(res.Aggregate.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted) {
			t.Fatalf("admitted = %v, want %v", res.Aggregate.PredecessorCarryover.AdmittedCoverageWorkItemIDs, wantAdmitted)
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

	t.Run("10_settled_carryover_historical_survives_consumer_reopen_and_direct_file_drift_reopen", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"history", "current"}
		prereqs := map[common.CoverageWorkItemID][]common.CoverageWorkItemID{"current": {"history"}}
		opRev := runtimecontract.RuntimeOperationContractRevision()
		predAgg := testCarryoverAggregateFixture(t, "run-1", opRev, cwIs, prereqs, nil, false)
		histItem := predAgg.Facts.DefinitionSeed.CoverageItems[0]
		currentItem := predAgg.Facts.DefinitionSeed.CoverageItems[1]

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
				CandidateItemRef: candRef, ItemRef: candRef + "-formal", SourceScope: item.SourceScope, SourceID: item.SourceID, Text: item.TargetText,
			})
			reqID := "sreq-" + candRef
			obID := "sobl-" + candRef
			inv.Requirements = append(inv.Requirements, runtimecontract.RuntimeSourceRequirement{
				ID: reqID, DimensionID: "dim-1", Required: true, SourceKind: "USER_EXPLICIT", SourceItemRefs: []string{candRef}, ResourceIDs: []string{"input"}, Text: item.TargetText,
			})
			inv.Obligations = append(inv.Obligations, runtimecontract.RuntimeSourceObligation{
				ID: obID, RequirementID: reqID, DoDItemRefs: []string{candRef}, Text: item.TargetText,
			})
			inv.Verifications = append(inv.Verifications, runtimecontract.RuntimeSourceVerification{
				ID: "verify-" + candRef, ObligationID: obID, Declaration: "check-" + candRef, ProfileID: "profile-1", EvidenceRequirementID: item.SourceID, Scope: item.SourceScope,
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
				predAgg.Facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindPatchApply}
				evReqs = append(evReqs, runtimecontract.RuntimeProfileEvidenceRequirement{
					ID: item.SourceID, Scope: item.SourceScope,
					RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
					AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindPatchApply},
				})
			} else {
				predAgg.Facts.DefinitionFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
				predAgg.Facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
				predAgg.Facts.DefinitionFocuses[i].ValidationRecipeID = "recipe-" + string(id)
				predAgg.Facts.DefinitionFocuses[i].RequireAssessment = true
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
		predAgg.Facts.DefinitionSeed.PolicyHash = runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(predAgg.Definition, predAgg.Facts.Activation.ExecutionContract)
		predAgg.Facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(predAgg.Facts.DefinitionSeed)
		predAgg.SemanticPlanning.DefinitionSeedHash = predAgg.Facts.DefinitionSeed.Hash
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
			ID: "binding-run-1-history", FocusID: histFocus.ID, CoverageWorkItemID: "history",
			DefinitionRevision: predAgg.Facts.DefinitionRevision, HistoricalAcceptance: &histSrc,
			Proofs: []runtimecontract.CoverageEvidenceProof{{
				EvidenceKind:          runtimecontract.EvidenceKindStateChange,
				RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				AllowedOperationKinds: []string{runtimecontract.RuntimeBlockKindPatchApply},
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
			Source: histSrc, BindingRef: histRef, DispatchID: "dispatch-history", EvidenceRefs: []string{"ev-history-1"},
		}
		predAgg.Facts.CompletedFocuses = append(predAgg.Facts.CompletedFocuses, histFocus.Normalized())
		predAgg.Facts.Focus = remaining[0]
		predAgg.Facts.RemainingFocuses = remaining[1:]
		predAgg.Facts.Evidence.Accepted = append(predAgg.Facts.Evidence.Accepted, runtimecontract.EvidenceFact{
			ID: "ev-history-1", Kind: runtimecontract.EvidenceKindStateChange, DispatchID: "dispatch-history",
			FocusID: histFocus.ID, BindingRefs: []string{histBinding.ID}, CoverageWorkItemIDs: []common.CoverageWorkItemID{"history"},
			OwnerRevisionSet: &runtimecontract.RuntimeOwnerRevisionSet{
				DefinitionRevision: predAgg.Facts.DefinitionRevision,
				Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
					OwnerKind: "capability", OwnerInstanceID: runtimecontract.RuntimeModuleFile + "/ws-1",
					ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: "file_history.go",
					Revision: carryoverSHA256Hex("history-file"),
				}},
			},
		})

		currAgg := testCarryoverAggregateFixture(t, "run-2", opRev, cwIs, prereqs, nil, false)
		currAgg.Definition.SourceObligations = &inv
		currAgg.Facts.DefinitionSeed.SourceObligations = &inv
		currAgg.Facts.DefinitionSeed.CoverageItems = compiledItems
		currAgg.Facts.DefinitionSeed.PolicyHash = predAgg.Facts.DefinitionSeed.PolicyHash
		currAgg.Facts.DefinitionSeed.Hash = predAgg.Facts.DefinitionSeed.Hash
		currAgg.SemanticPlanning.DefinitionSeedHash = predAgg.Facts.DefinitionSeed.Hash
		currAgg.Facts.DefinitionFocuses = append([]runtimecontract.RuntimeDefinitionFocus(nil), predAgg.Facts.DefinitionFocuses...)
		currAgg.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		currAgg.Facts.Capabilities.ValidationKinds = append(currAgg.Facts.Capabilities.ValidationKinds, runtimecontract.RuntimeBlockKindManagedValidationSession)

		plan, res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		if len(plan.Candidates) != 1 || plan.Candidates[0].CoverageWorkItemID != "history" {
			t.Fatalf("expected 1 carryover candidate (history), got %+v (skipped=%+v)", plan.Candidates, plan.SkippedItems)
		}
		baseAgg := res.Aggregate.CloneRaw()
		if len(baseAgg.Facts.Focus.CoverageWorkItemIDs) != 1 || baseAgg.Facts.Focus.CoverageWorkItemIDs[0] != "current" {
			t.Fatalf("expected carryover focus to advance to 'current', got %+v", baseAgg.Facts.Focus.CoverageWorkItemIDs)
		}

		// Attach a real committed assessment on consumer "current" so "history"
		// becomes Settled/Satisfied with len(HistoricalAcceptanceProofs)==1.
		proofReqs, err := runtimecontract.CompileRuntimeValidationProofRequirements(
			baseAgg.Definition.Revision, baseAgg.Facts.DefinitionSeed.CoverageItems, baseAgg.Facts.DefinitionFocuses,
		)
		if err != nil {
			t.Fatalf("CompileRuntimeValidationProofRequirements: %v", err)
		}
		var reqBindings []runtimecontract.RuntimeValidationProofRequirementBinding
		var surfChecks []string
		for _, pr := range proofReqs {
			if pr.CoverageWorkItemID != "current" {
				continue
			}
			var atts []runtimecontract.RuntimeValidationCheckAttestationBinding
			for _, cr := range pr.RequiredCheckRefs {
				atts = append(atts, runtimecontract.RuntimeValidationCheckAttestationBinding{
					RequiredCheckRef:       cr,
					ObservationProtocolRef: "test/owner-native-validation/v1",
					NativeCheckRef:         cr,
				})
				surfChecks = append(surfChecks, cr)
			}
			pb, pbErr := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(pr, "recipe-current", atts...)
			if pbErr != nil {
				t.Fatalf("RuntimeValidationProofRequirementBindingForRecipe: %v", pbErr)
			}
			reqBindings = append(reqBindings, pb)
		}
		currCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "semantic-shell-10", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, TargetRefs: []string{"file_current.go"},
			ObservedRevision:     "shell-rev-1",
			ValidationRecipeRefs: []string{"recipe-current"},
			ValidationRecipes:    []runtimecontract.RuntimeValidationRecipe{{ID: "recipe-current", Command: "true"}},
			ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
				ID: "recipe-current", OwnerModuleID: runtimecontract.RuntimeModuleShell,
				OperationKind:   runtimecontract.RuntimeBlockKindManagedValidationSession,
				Readiness:       runtimecontract.RuntimeValidationSurfaceReady,
				InputSchemaHash: "test-validation-input-v1", InputBindingRef: "test-validation-input",
				CheckRefs:                surfChecks,
				ProofApplicability:       runtimecontract.RuntimeValidationProofDirect,
				EffectScope:              runtimecontract.RuntimeEffectEphemeralSession,
				IdempotencyClass:         runtimecontract.RuntimeOperationIdempotencySafeToReplay,
				ProofRequirementBindings: reqBindings,
			}},
		}
		currCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(currCatalog)
		fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "semantic-file-10", OwnerModuleID: runtimecontract.RuntimeModuleFile,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindPatchApply, runtimecontract.StepKindFileWrite},
			OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
				Kind:                  runtimecontract.RuntimeBlockKindPatchApply,
				VariantID:             "file_write",
				AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
			}},
			TargetRefs:       []string{"file_history.go", "file_current.go"},
			ObservedRevision: "file-rev-1",
		}
		fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
		baseAgg.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog, currCatalog}
		var currCatalogObsID, fileCatalogObsID string
		for _, cat := range baseAgg.Facts.Resources.OperationAdmissibilities {
			baseObs := runtimecontract.RuntimePrerequisiteObservation{
				PrerequisiteID: cat.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
				OwnerModuleID: cat.OwnerModuleID, ContentHash: cat.SnapshotID,
				Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: cat.OwnerModuleID, SubjectRef: "test_catalog", Revision: cat.ObservedRevision}},
			}
			baseObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(baseObs)
			switch cat.OwnerModuleID {
			case runtimecontract.RuntimeModuleShell:
				currCatalogObsID = baseObs.ObservationID
			case runtimecontract.RuntimeModuleFile:
				fileCatalogObsID = baseObs.ObservationID
			}
			baseAgg.Facts.Prerequisites.Satisfied = append(baseAgg.Facts.Prerequisites.Satisfied, runtimecontract.RuntimePrerequisite{
				ID: cat.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
				OwnerModuleID: cat.OwnerModuleID, RequiredCapabilities: append([]string(nil), cat.OperationKinds...),
			})
			baseAgg.Facts.Resources.PrerequisiteObservations = append(baseAgg.Facts.Resources.PrerequisiteObservations, baseObs)
		}
		baseAgg.Facts.Prerequisites.Satisfied = append(baseAgg.Facts.Prerequisites.Satisfied, baseAgg.Facts.Prerequisites.Pending...)
		baseAgg.Facts.Prerequisites.Pending = nil
		if baseAgg.Facts.Resources.ProviderCeiling == nil {
			baseAgg.Facts.Resources.ProviderCeiling = runtimeSubmissionTestCeiling(baseAgg.Facts)
		}
		currManifest, err := CompileRuntimeSemanticManifest(baseAgg)
		if err != nil {
			t.Fatalf("CompileRuntimeSemanticManifest: %v", err)
		}
		ctrlRepo := &controllerRepository{aggregate: &baseAgg}
		ctrl, err := NewRuntimeController(ctrlRepo)
		if err != nil {
			t.Fatalf("NewRuntimeController: %v", err)
		}
		order := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: currManifest.Hash,
			DefinitionSeedHash: currManifest.DefinitionSeedHash, PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder: []common.CoverageWorkItemID{"current"},
		}
		proposal := runtimecontract.RuntimeSemanticProofProposal{
			CoverageWorkItemID: "current", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind:         runtimecontract.RuntimeBlockKindManagedValidationSession,
			Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{"file_current.go"}},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
			ValidationRecipeID:    "recipe-current", DeclarationRef: runtimeTestSemanticDeclarationRef(currManifest, "current"),
		}
		feasibility := runtimecontract.RuntimeSemanticProofFeasibility{
			SchemaVersion: runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: currManifest.Hash,
			DefinitionSeedHash: currManifest.DefinitionSeedHash, CoverageWorkItemID: "current",
			ProposalHash:  runtimecontract.StableRuntimeSemanticProofProposalHash(proposal),
			OwnerModuleID: runtimecontract.RuntimeModuleShell, CatalogSnapshotID: currCatalog.SnapshotID,
			CatalogObservationID: currCatalogObsID,
			Status:               runtimecontract.RuntimeSemanticFeasibilityFeasible, ObservedRevision: currCatalog.ObservedRevision,
			TargetRefs: []string{"file_current.go"}, ValidationRecipeID: "recipe-current", RequiredCheckRefs: surfChecks,
		}
		baseAgg = sealFirstTwoItemSemanticBatch(t, ctrl, baseAgg, currManifest, order, []runtimecontract.RuntimeSemanticProofProposal{proposal}, []runtimecontract.RuntimeSemanticProofFeasibility{feasibility})

		// Commit accepted validation on "current" and ordinary assessment settling both "current" and carryover "history".
		recipeID := "recipe-current"
		valDispatchAgg, err := beginAndAcceptCandidate(t, ctrl, baseAgg, runtimecontract.RuntimeCandidate{
			Validation: &runtimecontract.ValidationCandidate{
				Operations: []runtimecontract.ValidationOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID: "validate-current", Kind: runtimecontract.RuntimeBlockKindManagedValidationSession,
						BindingRefs: []string{baseAgg.Facts.Focus.CoverageEvidenceBindings[0].ID},
						TargetRefs:  []string{"file_current.go"},
						Parameters:  []runtimecontract.OperationParameter{{Name: "recipeId", String: &recipeID}},
					},
				}},
			},
		})
		if err != nil {
			t.Fatalf("beginAndAcceptCandidate(validation): %v", err)
		}
		vClaimed, vReceipt := lineageReceiptClaim(t, ctrl, valDispatchAgg)
		vReceipt.ObservedEffectScope = runtimecontract.RuntimeEffectEphemeralSession
		vReceipt.Changed = false
		valObs := &runtimecontract.RuntimeValidationObservation{
			RecipeID: "recipe-current", ExecutedChecks: []string{"check-current"}, PassedChecks: []string{"check-current"},
		}
		if vProof, ok := runtimecontract.CoverageEvidenceProofForKind(baseAgg.Facts.Focus.CoverageEvidenceBindings[0], runtimecontract.EvidenceKindValidation); ok && len(vProof.ValidationCheckAttestations) > 0 {
			valObs.ObservationProtocolRef = vProof.ValidationCheckAttestations[0].ObservationProtocolRef
			valObs.ExecutedChecks = nil
			valObs.PassedChecks = nil
			for _, att := range vProof.ValidationCheckAttestations {
				valObs.ExecutedChecks = append(valObs.ExecutedChecks, att.NativeCheckRef)
				valObs.PassedChecks = append(valObs.PassedChecks, att.NativeCheckRef)
			}
		}
		vReceipt.Evidence.Validation = valObs
		vDep := (runtimecontract.RuntimeOwnerRevisionSet{
			DefinitionRevision: valDispatchAgg.Facts.DefinitionRevision,
			Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
				OwnerKind: "capability", OwnerInstanceID: runtimecontract.RuntimeModuleShell + "/ws-carryover-test",
				ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: "file_current.go",
				Revision: carryoverSHA256Hex("current-val"), DependencyHash: carryoverSHA256Hex("dep-current-val"),
			}},
		}).WithHash()
		vReceipt.Evidence.OwnerRevisionSet = &vDep
		vReceipt.Evidence.ApplicabilityDependencies = &runtimecontract.RuntimeEvidenceApplicabilityDependencies{
			ProtocolRef: runtimecontract.RuntimeEvidenceApplicabilityDependenciesProtocol, OwnerRevisionSet: vDep,
		}
		vReceiptEv := lineageReceiptEvent(vClaimed, vReceipt)
		vReceiptEv.Transaction.OperationReceiptOwnerSource = runtimecontract.RuntimeModuleShell
		vReceiptRes, err := ctrl.ApplyInternalEvent(context.Background(), vReceiptEv)
		if err != nil {
			t.Fatalf("OperationReceiptObserved(validation): %v", err)
		}
		vCommitted := vReceiptRes.Aggregate
		vEvidence := lineageReceiptEvidence(t, vCommitted, vReceipt)
		vEvRes, err := ctrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind: RuntimeInternalEventOperationEvidenceObserved, Scope: lineageReceiptScope(vCommitted),
			Transaction: &RuntimeInternalTransactionPayload{ExecutionEvidence: &vEvidence},
		})
		if err != nil {
			t.Fatalf("OperationEvidenceObserved(validation): %v", err)
		}
		settledAgg := vEvRes.Aggregate
		valFactID := settledAgg.Facts.Evidence.Accepted[len(settledAgg.Facts.Evidence.Accepted)-1].ID
		// Install applicability observation & satisfy "current" + carryover "history" via real assessment dispatch.
		appReq, appRequired, err := NextRuntimeEvidenceApplicabilityRequest(settledAgg)
		if err != nil {
			t.Fatalf("NextRuntimeEvidenceApplicabilityRequest: %v", err)
		}
		if appRequired {
			appObs := runtimecontract.RuntimeEvidenceApplicabilityEventObservation{
				Request:                 appReq,
				RecordedAtStateRevision: settledAgg.StateRevision + 1,
				CurrentDependencies:     &vDep,
			}
			appRes, err := ctrl.ApplyInternalEvent(context.Background(), applicabilityInternalEventForScope(settledAgg, appObs))
			if err != nil {
				t.Fatalf("EvidenceApplicabilityObserved: %v", err)
			}
			settledAgg = appRes.Aggregate
		}
		settledAgg, err = beginAndAcceptCandidate(t, ctrl, settledAgg, runtimecontract.RuntimeCandidate{
			Assessment: &runtimecontract.AssessmentCandidate{
				FocusID:             settledAgg.Facts.Focus.ID,
				CoverageWorkItemIDs: []common.CoverageWorkItemID{"current"},
				Disposition:         runtimecontract.AssessmentDispositionSatisfied,
				Summary:             "current proved",
				EvidenceRefs:        []string{string(valFactID)},
				Items:               []runtimecontract.RuntimeAssessmentItemFact{{CoverageWorkItemID: "current", Satisfied: true, EvidenceRefs: []string{string(valFactID)}}},
			},
		})
		if err != nil {
			t.Fatalf("beginAndAcceptCandidate(assessment): %v", err)
		}
		assessed, err := ctrl.commitAssessment(context.Background(), settledAgg.Facts.WorkspaceID, settledAgg.Facts.RunID)
		if err != nil {
			t.Fatalf("commitAssessment(current): %v", err)
		}
		settledAgg = assessed

		settledHist := runtimeCoverageByID(settledAgg.Facts.Coverage)["history"]
		if settledHist.State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
			settledHist.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled ||
			len(settledHist.HistoricalAcceptanceProofs) != 1 ||
			settledHist.PredecessorCarryover == nil || !settledHist.PredecessorCarryover.Active {
			t.Fatalf("expected settled carryover history with 1 proof, got %+v", settledHist)
		}

		// Case E1 (exact run-021 reproduction): reopen consumer "current" (calling revokeHistoricalAcceptanceCredit)
		// while SemanticPlanning.Manifest is retired to nil (simulating failure-review / closure retire into History).
		revokedAgg := settledAgg.CloneRaw()
		retiredLedger := revokedAgg.SemanticPlanning.CloneRaw()
		retiredGen := runtimecontract.RuntimeSemanticPlanningGeneration{
			RetiredAtStateRevision:   revokedAgg.StateRevision + 1,
			Reason:                   runtimecontract.RuntimeSemanticPlanningRetirementEligibleClosureChanged,
			ChangedCoverageIDs:       []common.CoverageWorkItemID{"current"},
			ClosureChangeTriggerRefs: []string{"ev-repair"},
			Snapshot:                 retiredLedger.WithoutHistory().CloneRaw(),
		}
		revokedAgg.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{
			SchemaVersion:          retiredLedger.SchemaVersion,
			Phase:                  runtimecontract.RuntimeSemanticPlanningRequired,
			DefinitionSeedHash:     retiredLedger.DefinitionSeedHash,
			CatalogRefreshAttempts: retiredLedger.CatalogRefreshAttempts,
			History:                retiredLedger.History,
			HistoryArchive:         retiredLedger.HistoryArchive,
		}
		if appended, appErr := revokedAgg.SemanticPlanning.AppendHistory(retiredGen); appErr != nil {
			t.Fatalf("AppendHistory: %v", appErr)
		} else {
			revokedAgg.SemanticPlanning = appended
		}
		if _, err := applyRuntimeCWIReopen(&revokedAgg, []runtimeCWIReopenTrigger{{
			CoverageWorkItemID: "current", TriggerRef: "ev-repair", Reason: "dependency_changed",
		}}); err != nil {
			t.Fatalf("applyRuntimeCWIReopen(current): %v", err)
		}
		if err := revokedAgg.Validate(); err != nil {
			t.Fatalf("E1: expected revoked carryover history with len(Proofs)==1 and Manifest==nil to pass Validate(): %v", err)
		}
		// Incremental transition check (exact run-021 Commit path in aggregate_invariant.go).
		rawBefore := RuntimeStateRecordFromAggregate(settledAgg)
		tx := &ownerStateTransaction{
			original: &rawBefore,
			loaded:   true,
			validate: func(r *runtimecontract.RuntimeStateRecord, a RuntimeAggregate) error {
				return independentOwnerStateImage(r, a)
			},
		}
		diff := runtimecontract.ComputeRuntimeStateTransitionDiff(ownerStateRecord(settledAgg), ownerStateRecord(revokedAgg))
		if err := tx.validateAfterImageWithDiff(revokedAgg, diff); err != nil {
			t.Fatalf("E1: expected incremental transition validation to pass without purpose lineage error: %v", err)
		}
		revokedHist := runtimeCoverageByID(revokedAgg.Facts.Coverage)["history"]
		if revokedHist.State != runtimecontract.RuntimeCoverageItemStateOpen ||
			revokedHist.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound ||
			len(revokedHist.HistoricalAcceptanceProofs) != 1 ||
			!runtimecontract.RuntimeCWIPrerequisiteReadyForConsumer(revokedAgg.Facts, revokedHist, "current") {
			t.Fatalf("E1: unexpected revoked carryover history state: %+v", revokedHist)
		}

		// Case E2/E3: settled carryover "history" suffers its OWN file drift during reconciliation.
		// reconcileCoverage + applyRuntimeCWIReopen must reopen "history" directly (not redirect to "current")
		// and retire PredecessorCarryover.Active=false while keeping Proofs[0] valid under Validate().
		driftAgg := settledAgg.CloneRaw()
		driftReq := runtimecontract.RuntimeCWIReconciliationRequest{
			RequestID: "recon-settled-hist-drift", WorkspaceID: driftAgg.Facts.WorkspaceID, RunID: driftAgg.Facts.RunID,
			Scope:                     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
			DefinitionRevision:        driftAgg.Facts.DefinitionRevision,
			BindingSetHash:            driftAgg.Facts.ReconciliationContract.BindingSetHash,
			Bindings:                  driftAgg.Facts.ReconciliationContract.Bindings,
			WorkspaceBaselineRevision: "base-rev-2", WorkspaceBaselineRef: "ws-ref-2", Generation: 2,
		}
		var obs []runtimecontract.RuntimeCWIReconciliationObservation
		for _, b := range driftReq.Bindings {
			status := runtimecontract.RuntimeCWIReconciliationObservationSatisfied
			if b.CoverageWorkItemID == "history" {
				status = runtimecontract.RuntimeCWIReconciliationObservationStale
			}
			for _, owner := range b.OwnerModuleIDs {
				item := runtimecontract.RuntimeCWIReconciliationObservation{
					RequestID: driftReq.RequestID, WorkspaceID: driftAgg.Facts.WorkspaceID, RunID: driftAgg.Facts.RunID,
					Generation: driftReq.Generation, CoverageWorkItemID: b.CoverageWorkItemID,
					BindingID: b.BindingID, BindingHash: b.BindingHash, OwnerModuleID: owner,
					ObservedRevision: "obs-rev-2", Status: status,
					ArtifactRefs: append([]string(nil), b.ArtifactRefs...),
					TargetRefs:   append([]string(nil), b.TargetRefs...),
				}
				if status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
					item.OriginalDiagnostic = &runtimecontract.RuntimeOriginalDiagnostic{
						SchemaVersion:   runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
						OwnerModuleID:   owner,
						OriginalClass:   "reconciliation",
						OriginalCode:    "file_content_digest_mismatch",
						OriginalMessage: "file drifted",
						Signature:       "file-reconciliation/drift",
					}
				}
				obs = append(obs, item.Normalized())
			}
		}
		driftBatch := runtimecontract.RuntimeCWIReconciliationBatch{
			RequestID: driftReq.RequestID, WorkspaceID: driftAgg.Facts.WorkspaceID, RunID: driftAgg.Facts.RunID,
			Generation: driftReq.Generation, BindingSetHash: driftReq.BindingSetHash, Observations: obs,
		}
		driftBatch.Hash = runtimecontract.StableRuntimeCWIReconciliationBatchHash(driftBatch)
		driftAgg.Reconciliation.Request = &driftReq
		driftAgg.Reconciliation.RequestHash = runtimecontract.StableRuntimeCWIReconciliationRequestHash(driftReq)
		driftRepo := &controllerRepository{aggregate: &driftAgg}
		driftCtrl, err := NewRuntimeController(driftRepo)
		if err != nil {
			t.Fatalf("NewRuntimeController(driftAgg): %v", err)
		}
		driftRes, err := driftCtrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind:      RuntimeInternalEventReconciliationBatchObserved,
			Scope:     RuntimeInternalEventScope{WorkspaceID: driftAgg.Facts.WorkspaceID, RunID: driftAgg.Facts.RunID},
			Authority: &RuntimeInternalAuthorityPayload{ReconciliationBatch: &driftBatch},
		})
		if err != nil {
			t.Fatalf("E2/E3: expected settled carryover history file drift reconciliation to reopen directly: %v", err)
		}
		driftedHist := runtimeCoverageByID(driftRes.Aggregate.Facts.Coverage)["history"]
		driftedCurr := runtimeCoverageByID(driftRes.Aggregate.Facts.Coverage)["current"]
		if driftedHist.State != runtimecontract.RuntimeCoverageItemStateOpen ||
			driftedHist.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened ||
			driftedHist.CurrentBindingRef != nil ||
			driftedHist.PredecessorCarryover == nil || driftedHist.PredecessorCarryover.Active ||
			len(driftedHist.HistoricalAcceptanceProofs) != 1 ||
			driftedCurr.State != runtimecontract.RuntimeCoverageItemStateOpen ||
			driftedCurr.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened ||
			driftedCurr.CurrentBindingRef != nil {
			t.Fatalf("E2/E3: unexpected cascading direct reopen outcome history=%+v current=%+v", driftedHist, driftedCurr)
		}
		for _, cf := range driftRes.Aggregate.Facts.CompletedFocuses {
			if len(cf.CoverageWorkItemIDs) == 1 && cf.CoverageWorkItemIDs[0] == "current" {
				t.Fatalf("E2/E3: cascaded reopened consumer 'current' must move out of CompletedFocuses: %+v", cf)
			}
		}
		if len(driftRes.Aggregate.Reconciliation.History) == 0 {
			t.Fatalf("E2/E3: expected superseded reconciliation generation in History")
		}
		lastRecon := driftRes.Aggregate.Reconciliation.History[len(driftRes.Aggregate.Reconciliation.History)-1]
		reopenRecIDs := make(map[common.CoverageWorkItemID]bool, len(lastRecon.Reopened))
		for _, l := range lastRecon.Reopened {
			reopenRecIDs[l.CoverageWorkItemID] = true
		}
		if !reopenRecIDs["history"] || !reopenRecIDs["current"] {
			t.Fatalf("E2/E3: expected reconciliation reopened lineage for both history and current, got %+v", lastRecon.Reopened)
		}
		for _, r := range lastRecon.Results {
			if r.CoverageItemID == "current" && r.Disposition != runtimecontract.RuntimeCWIReconciliationDispositionReopen {
				t.Fatalf("E2/E3: expected cascaded consumer reconciliation result disposition=reopen, got %+v", r)
			}
		}
		if runtimecontract.RuntimeCWIPrerequisiteReadyForConsumer(driftRes.Aggregate.Facts, driftedHist, "current") {
			t.Fatal("E3: drifted retired carryover history must not be ready prerequisite for consumer")
		}

		// Direct applyRuntimeCWIReopen trigger on settled carryover "history" alone
		// (e.g., applyAcceptedEvidenceReopen) must also cascade-reopen settled "current"
		// atomically and remain valid.
		directAgg := settledAgg.CloneRaw()
		directReopened, err := applyRuntimeCWIReopen(&directAgg, []runtimeCWIReopenTrigger{{
			CoverageWorkItemID: "history",
			TriggerRef:         "ev-repair-history",
			Reason:             "file_changed",
		}})
		if err != nil {
			t.Fatalf("applyRuntimeCWIReopen(settled carryover history): %v", err)
		}
		if len(directReopened) != 2 {
			t.Fatalf("expected 2 reopened CWIs (history + cascaded current), got %+v", directReopened)
		}
		if err := directAgg.Validate(); err != nil {
			t.Fatalf("cascaded direct reopen Aggregate.Validate() failed: %v", err)
		}
		if directCurr := runtimeCoverageByID(directAgg.Facts.Coverage)["current"]; directCurr.State != runtimecontract.RuntimeCoverageItemStateOpen ||
			directCurr.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened ||
			directCurr.CurrentBindingRef != nil {
			t.Fatalf("expected standalone applyRuntimeCWIReopen to cascade reopen 'current', got %+v", directCurr)
		}

		// Continue driftRes through full re-execution -> handoffHistoricalBehaviorFocus ->
		// fresh consumer validation -> assessment settling Proofs[0]=retired carryover, Proofs[1]=fresh.
		reexecAgg := driftRes.Aggregate.CloneRaw()
		reexecRepo := &controllerRepository{aggregate: &reexecAgg}
		reexecCtrl, err := NewRuntimeController(reexecRepo)
		if err != nil {
			t.Fatalf("NewRuntimeController(reexecAgg): %v", err)
		}
		reexecHistManifest, err := CompileRuntimeSemanticManifest(reexecAgg)
		if err != nil {
			t.Fatalf("CompileRuntimeSemanticManifest(reexec history): %v", err)
		}
		reexecHistOrder := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: reexecHistManifest.Hash,
			DefinitionSeedHash: reexecHistManifest.DefinitionSeedHash, PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder: []common.CoverageWorkItemID{"history"},
		}
		reexecHistProposal := runtimecontract.RuntimeSemanticProofProposal{
			CoverageWorkItemID: "history", OwnerModuleID: runtimecontract.RuntimeModuleFile,
			OperationKind: runtimecontract.RuntimeBlockKindPatchApply, OperationVariantID: "file_write",
			Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"file_history.go"}},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
			DeclarationRef:        runtimeTestSemanticDeclarationRef(reexecHistManifest, "history"),
		}
		reexecHistFeasibility := runtimecontract.RuntimeSemanticProofFeasibility{
			SchemaVersion: runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: reexecHistManifest.Hash,
			DefinitionSeedHash: reexecHistManifest.DefinitionSeedHash, CoverageWorkItemID: "history",
			ProposalHash:  runtimecontract.StableRuntimeSemanticProofProposalHash(reexecHistProposal),
			OwnerModuleID: runtimecontract.RuntimeModuleFile, CatalogSnapshotID: fileCatalog.SnapshotID,
			CatalogObservationID: fileCatalogObsID,
			Status:               runtimecontract.RuntimeSemanticFeasibilityFeasible, ObservedRevision: fileCatalog.ObservedRevision,
			TargetRefs: []string{"file_history.go"},
		}
		reexecAgg = sealFirstTwoItemSemanticBatch(t, reexecCtrl, reexecAgg, reexecHistManifest, reexecHistOrder, []runtimecontract.RuntimeSemanticProofProposal{reexecHistProposal}, []runtimecontract.RuntimeSemanticProofFeasibility{reexecHistFeasibility})
		origHistContent := "package old\n"
		origHistHash := carryoverSHA256Hex(origHistContent)
		for _, pending := range append([]runtimecontract.RuntimePrerequisite(nil), reexecAgg.Facts.Prerequisites.Pending...) {
			if pending.Kind != runtimecontract.PrerequisiteKindTargetSnapshot {
				t.Fatalf("E2 reexec: unexpected post-seal pending prerequisite: %+v", pending)
			}
			snapshot := runtimecontract.TargetSnapshot{
				TargetRef: pending.SubjectRef, Content: origHistContent, ContentHash: origHistHash,
				ContentState: runtimecontract.SnapshotContentStateComplete,
			}
			observed := runtimecontract.RuntimePrerequisiteObservation{
				PrerequisiteID: pending.ID, Kind: pending.Kind, OwnerModuleID: pending.OwnerModuleID, ContentHash: snapshot.ContentHash,
				Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
					Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
					SubjectRef: snapshot.TargetRef, Revision: snapshot.ContentHash,
				}},
			}
			observed.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observed)
			pRes, pErr := reexecCtrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
				Kind:      RuntimeInternalEventPrerequisiteObserved,
				Scope:     RuntimeInternalEventScope{WorkspaceID: reexecAgg.Facts.WorkspaceID, RunID: reexecAgg.Facts.RunID},
				Authority: &RuntimeInternalAuthorityPayload{PrerequisiteResults: []PrerequisiteResult{{PrerequisiteID: pending.ID, TargetSnapshot: &snapshot, Observation: &observed}}},
			})
			if pErr != nil {
				t.Fatalf("E2 reexec PrerequisiteObserved: %v", pErr)
			}
			reexecAgg = pRes.Aggregate
		}
		patchType := "file_write"
		histContent := "package hist_v2\n"
		reexecAgg, err = beginAndAcceptCandidate(t, reexecCtrl, reexecAgg, runtimecontract.RuntimeCandidate{
			StateChange: &runtimecontract.StateChangeCandidate{
				Operations: []runtimecontract.StateChangingOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID:          "reexec-hist-after-drift",
						Kind:        runtimecontract.RuntimeBlockKindPatchApply,
						BindingRefs: []string{reexecAgg.Facts.Focus.CoverageEvidenceBindings[0].ID},
						TargetRefs:  []string{"file_history.go"},
						Parameters:  []runtimecontract.OperationParameter{{Name: "patchType", String: &patchType}, {Name: "content", String: &histContent}, {Name: "baseHash", String: &origHistHash}},
					},
				}},
			},
		})
		if err != nil {
			t.Fatalf("E2 reexec beginAndAcceptCandidate(history): %v", err)
		}
		hClaimed, hReceipt := lineageReceiptClaim(t, reexecCtrl, reexecAgg)
		hReads := (runtimecontract.RuntimeOwnerRevisionSet{
			DefinitionRevision: reexecAgg.Facts.DefinitionRevision,
			Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
				OwnerKind: "capability", OwnerInstanceID: runtimecontract.RuntimeModuleFile + "/ws-carryover-test",
				ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: "file_history.go",
				Revision: hReceipt.BeforeHash, DependencyHash: carryoverSHA256Hex("dep-hist-v2-read"),
			}},
		}).WithHash()
		hPost := *runtimecontract.CloneRuntimeOwnerRevisionSet(&hReads)
		hPost.Entries[0].ResourceKind = "workspace_target_content"
		hPost.Entries[0].Revision = hReceipt.AfterHash
		hPost.Entries[0].DependencyHash = carryoverSHA256Hex("dep-hist-v2-post")
		hPost = hPost.WithHash()
		hReceipt.Evidence.OwnerRevisionSet = &hReads
		hReceipt.Evidence.ApplicabilityDependencies = &runtimecontract.RuntimeEvidenceApplicabilityDependencies{
			ProtocolRef:      runtimecontract.RuntimeEvidenceApplicabilityDependenciesProtocol,
			OwnerRevisionSet: hPost,
			PurposeRef:       runtimecontract.RuntimeHistoricalEffectProofV1,
			OwnerModuleID:    runtimecontract.RuntimeModuleFile,
			OperationKind:    runtimecontract.RuntimeBlockKindPatchApply,
			OwnerContractRef: runtimecontract.RuntimeFileHistoricalEffectProofV1,
		}
		hCommitted := lineageReceiptObserve(t, reexecCtrl, hClaimed, hReceipt)
		hEvidence := lineageReceiptEvidence(t, hCommitted, hReceipt)
		hEvRes, err := reexecCtrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind: RuntimeInternalEventOperationEvidenceObserved, Scope: lineageReceiptScope(hCommitted),
			Transaction: &RuntimeInternalTransactionPayload{ExecutionEvidence: &hEvidence},
		})
		if err != nil {
			t.Fatalf("E2 reexec OperationEvidenceObserved(history): %v", err)
		}
		afterHistAgg := hEvRes.Aggregate
		if err := afterHistAgg.Validate(); err != nil {
			t.Fatalf("E2 reexec after history evidence Validate(): %v", err)
		}
		if len(afterHistAgg.Facts.Focus.CoverageWorkItemIDs) != 1 || afterHistAgg.Facts.Focus.CoverageWorkItemIDs[0] != "current" {
			t.Fatalf("E2 reexec: expected handoffHistoricalBehaviorFocus to advance focus to 'current', got %+v", afterHistAgg.Facts.Focus.CoverageWorkItemIDs)
		}
		reexecHist := runtimeCoverageByID(afterHistAgg.Facts.Coverage)["history"]
		if reexecHist.HistoricalBehavior == nil || reexecHist.PredecessorCarryover == nil || reexecHist.PredecessorCarryover.Active ||
			len(reexecHist.HistoricalAcceptanceProofs) != 1 {
			t.Fatalf("E2 reexec: expected fresh HistoricalBehavior with archived carryover Proofs[0], got %+v", reexecHist)
		}

		// Refresh any focus/effect-invalidated owner catalog prerequisites before re-sealing "current".
		for _, pending := range append([]runtimecontract.RuntimePrerequisite(nil), afterHistAgg.Facts.Prerequisites.Pending...) {
			var res PrerequisiteResult
			switch pending.Kind {
			case runtimecontract.PrerequisiteKindOperationAdmissibility:
				cat := fileCatalog
				revSuffix := "file-rev-2"
				if pending.OwnerModuleID == runtimecontract.RuntimeModuleShell {
					cat = currCatalog
					revSuffix = "shell-rev-2"
				}
				obs := runtimecontract.RuntimePrerequisiteObservation{
					PrerequisiteID: pending.ID, Kind: pending.Kind, OwnerModuleID: pending.OwnerModuleID,
					ContentHash: cat.SnapshotID,
					Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
						Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: cat.OwnerModuleID,
						SubjectRef: "test_catalog", Revision: revSuffix,
					}},
				}
				obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)
				if pending.OwnerModuleID == runtimecontract.RuntimeModuleShell {
					currCatalogObsID = obs.ObservationID
				}
				res = PrerequisiteResult{PrerequisiteID: pending.ID, OperationAdmissibility: &cat, Observation: &obs}
			case runtimecontract.PrerequisiteKindTargetSnapshot:
				currContent := "package curr\n"
				currHash := carryoverSHA256Hex(currContent)
				snapshot := runtimecontract.TargetSnapshot{
					TargetRef: pending.SubjectRef, Content: currContent, ContentHash: currHash,
					ContentState: runtimecontract.SnapshotContentStateComplete,
				}
				obs := runtimecontract.RuntimePrerequisiteObservation{
					PrerequisiteID: pending.ID, Kind: pending.Kind, OwnerModuleID: pending.OwnerModuleID, ContentHash: snapshot.ContentHash,
					Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
						Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
						SubjectRef: snapshot.TargetRef, Revision: snapshot.ContentHash,
					}},
				}
				obs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(obs)
				res = PrerequisiteResult{PrerequisiteID: pending.ID, TargetSnapshot: &snapshot, Observation: &obs}
			default:
				t.Fatalf("E2 re-assess unexpected pending prerequisite: %+v", pending)
			}
			pRes, pErr := reexecCtrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
				Kind:      RuntimeInternalEventPrerequisiteObserved,
				Scope:     RuntimeInternalEventScope{WorkspaceID: afterHistAgg.Facts.WorkspaceID, RunID: afterHistAgg.Facts.RunID},
				Authority: &RuntimeInternalAuthorityPayload{PrerequisiteResults: []PrerequisiteResult{res}},
			})
			if pErr != nil {
				t.Fatalf("E2 re-assess PrerequisiteObserved(%s): %v", pending.ID, pErr)
			}
			afterHistAgg = pRes.Aggregate
		}

		// Re-seal SM-3 and re-assess cascaded consumer "current" -> settles both with Proofs[0..1].
		reCurrManifest, err := CompileRuntimeSemanticManifest(afterHistAgg)
		if err != nil {
			t.Fatalf("CompileRuntimeSemanticManifest(re-assess current): %v", err)
		}
		reCurrOrder := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: reCurrManifest.Hash,
			DefinitionSeedHash: reCurrManifest.DefinitionSeedHash, PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder: []common.CoverageWorkItemID{"current"},
		}
		reCurrProposal := runtimecontract.RuntimeSemanticProofProposal{
			CoverageWorkItemID: "current", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind:         runtimecontract.RuntimeBlockKindManagedValidationSession,
			Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{"file_current.go"}},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
			ValidationRecipeID:    "recipe-current", DeclarationRef: runtimeTestSemanticDeclarationRef(reCurrManifest, "current"),
		}
		reCurrFeasibility := runtimecontract.RuntimeSemanticProofFeasibility{
			SchemaVersion: runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: reCurrManifest.Hash,
			DefinitionSeedHash: reCurrManifest.DefinitionSeedHash, CoverageWorkItemID: "current",
			ProposalHash:  runtimecontract.StableRuntimeSemanticProofProposalHash(reCurrProposal),
			OwnerModuleID: runtimecontract.RuntimeModuleShell, CatalogSnapshotID: currCatalog.SnapshotID,
			CatalogObservationID: currCatalogObsID,
			Status:               runtimecontract.RuntimeSemanticFeasibilityFeasible, ObservedRevision: currCatalog.ObservedRevision,
			TargetRefs: []string{"file_current.go"}, ValidationRecipeID: "recipe-current", RequiredCheckRefs: surfChecks,
		}
		applyReCurr := func(event RuntimeInternalEvent) {
			t.Helper()
			event.Scope.WorkspaceID, event.Scope.RunID = afterHistAgg.Facts.WorkspaceID, afterHistAgg.Facts.RunID
			res, applyErr := reexecCtrl.ApplyInternalEvent(context.Background(), event)
			if applyErr != nil {
				t.Fatalf("E2 re-assess apply %s: %v", event.Kind, applyErr)
			}
			afterHistAgg = res.Aggregate
		}
		applyReCurr(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticPlanRequestStarted, Transaction: &RuntimeInternalTransactionPayload{SemanticManifest: &reCurrManifest, StablePrefixHash: "resettled-cwi-catalog-prefix", LogicalRequestID: "resettled-cwi-order-request"}})
		applyReCurr(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticPlanEvaluated, Transaction: &RuntimeInternalTransactionPayload{SemanticDocument: &reCurrOrder, LogicalRequestID: "resettled-cwi-order-request"}})
		reCurrBatch, err := semanticplan.CompileFocusBatch(
			reCurrManifest, reCurrOrder, 0, "resettled-cwi-batch-request",
			afterHistAgg.Facts.Focus.CoverageWorkItemIDs, afterHistAgg.SemanticPlanning.PendingCoverageIDs, 1,
		)
		if err != nil {
			t.Fatalf("CompileFocusBatch(resettled current): %v", err)
		}
		afterHistAgg, err = reexecCtrl.compileSemanticPlanBatch(context.Background(), afterHistAgg.Facts.WorkspaceID, afterHistAgg.Facts.RunID, reCurrBatch)
		if err != nil {
			t.Fatalf("compileSemanticPlanBatch(resettled current): %v", err)
		}
		reCurrBatchDoc := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:  reCurrManifest.Hash, DefinitionSeedHash: reCurrManifest.DefinitionSeedHash,
			PlanStep: runtimecontract.RuntimeSemanticPlanStepProofBatch,
			BatchID:  reCurrBatch.BatchID, BatchSequence: reCurrBatch.Sequence,
			BatchCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), reCurrBatch.CoverageWorkItemIDs...),
			Proposals:                []runtimecontract.RuntimeSemanticProofProposal{reCurrProposal},
		}
		applyReCurr(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticPlanEvaluated, Transaction: &RuntimeInternalTransactionPayload{SemanticDocument: &reCurrBatchDoc, LogicalRequestID: reCurrBatch.RequestLogicalID}})
		applyReCurr(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticFeasibilityRequired, Authority: &RuntimeInternalAuthorityPayload{}})
		applyReCurr(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticFeasibilityObserved, Authority: &RuntimeInternalAuthorityPayload{SemanticBatchID: afterHistAgg.SemanticPlanning.FeasibilityBatchID, SemanticFeasibilities: []runtimecontract.RuntimeSemanticProofFeasibility{reCurrFeasibility}}})
		applyReCurr(RuntimeInternalEvent{Kind: RuntimeInternalEventSemanticContractSealed, Authority: &RuntimeInternalAuthorityPayload{}})
		preAppDep := (runtimecontract.RuntimeOwnerRevisionSet{
			DefinitionRevision: afterHistAgg.Facts.DefinitionRevision,
			Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
				OwnerKind: "capability", OwnerInstanceID: runtimecontract.RuntimeModuleShell + "/ws-carryover-test",
				ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: "file_current.go",
				Revision: carryoverSHA256Hex("current-val-after-hist"), DependencyHash: carryoverSHA256Hex("dep-current-val"),
			}},
		}).WithHash()
		for {
			preAppReq, preAppNeeded, preAppErr := NextRuntimeEvidenceApplicabilityRequest(afterHistAgg)
			if preAppErr != nil {
				t.Fatalf("NextRuntimeEvidenceApplicabilityRequest(pre-v2): %v", preAppErr)
			}
			if !preAppNeeded {
				break
			}
			preAppObs := runtimecontract.RuntimeEvidenceApplicabilityEventObservation{
				Request: preAppReq, RecordedAtStateRevision: afterHistAgg.StateRevision + 1, CurrentDependencies: &preAppDep,
			}
			preAppRes, preAppApplyErr := reexecCtrl.ApplyInternalEvent(context.Background(), applicabilityInternalEventForScope(afterHistAgg, preAppObs))
			if preAppApplyErr != nil {
				t.Fatalf("EvidenceApplicabilityObserved(pre-v2): %v", preAppApplyErr)
			}
			afterHistAgg = preAppRes.Aggregate
		}
		v2DispatchAgg, err := beginAndAcceptCandidate(t, reexecCtrl, afterHistAgg, runtimecontract.RuntimeCandidate{
			Validation: &runtimecontract.ValidationCandidate{
				Operations: []runtimecontract.ValidationOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID:          "validate-current-v2",
						Kind:        runtimecontract.RuntimeBlockKindManagedValidationSession,
						BindingRefs: []string{afterHistAgg.Facts.Focus.CoverageEvidenceBindings[0].ID},
						TargetRefs:  []string{"file_current.go"},
						Parameters:  []runtimecontract.OperationParameter{{Name: "recipeId", String: &recipeID}},
					},
				}},
			},
		})
		if err != nil {
			t.Fatalf("E2 re-assess beginAndAcceptCandidate(validation): %v", err)
		}
		v2Claimed, v2Receipt := lineageReceiptClaim(t, reexecCtrl, v2DispatchAgg)
		v2Receipt.ObservedEffectScope = runtimecontract.RuntimeEffectEphemeralSession
		v2Receipt.Changed = false
		v2Obs := *valObs
		if vProof, ok := runtimecontract.CoverageEvidenceProofForKind(afterHistAgg.Facts.Focus.CoverageEvidenceBindings[0], runtimecontract.EvidenceKindValidation); ok && len(vProof.ValidationCheckAttestations) > 0 {
			v2Obs.ObservationProtocolRef = vProof.ValidationCheckAttestations[0].ObservationProtocolRef
			v2Obs.ExecutedChecks = nil
			v2Obs.PassedChecks = nil
			for _, att := range vProof.ValidationCheckAttestations {
				v2Obs.ExecutedChecks = append(v2Obs.ExecutedChecks, att.NativeCheckRef)
				v2Obs.PassedChecks = append(v2Obs.PassedChecks, att.NativeCheckRef)
			}
		}
		v2Receipt.Evidence.Validation = &v2Obs
		v2Dep := (runtimecontract.RuntimeOwnerRevisionSet{
			DefinitionRevision: v2DispatchAgg.Facts.DefinitionRevision,
			Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
				OwnerKind: "capability", OwnerInstanceID: runtimecontract.RuntimeModuleShell + "/ws-carryover-test",
				ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: "file_current.go",
				Revision: carryoverSHA256Hex("current-val-v2"), DependencyHash: carryoverSHA256Hex("dep-current-val-v2"),
			}},
		}).WithHash()
		v2Receipt.Evidence.OwnerRevisionSet = &v2Dep
		v2Receipt.Evidence.ApplicabilityDependencies = &runtimecontract.RuntimeEvidenceApplicabilityDependencies{
			ProtocolRef: runtimecontract.RuntimeEvidenceApplicabilityDependenciesProtocol, OwnerRevisionSet: v2Dep,
		}
		v2ReceiptEv := lineageReceiptEvent(v2Claimed, v2Receipt)
		v2ReceiptEv.Transaction.OperationReceiptOwnerSource = runtimecontract.RuntimeModuleShell
		v2ReceiptRes, err := reexecCtrl.ApplyInternalEvent(context.Background(), v2ReceiptEv)
		if err != nil {
			t.Fatalf("E2 re-assess OperationReceiptObserved(validation): %v", err)
		}
		v2Committed := v2ReceiptRes.Aggregate
		v2Evidence := lineageReceiptEvidence(t, v2Committed, v2Receipt)
		v2EvRes, err := reexecCtrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind: RuntimeInternalEventOperationEvidenceObserved, Scope: lineageReceiptScope(v2Committed),
			Transaction: &RuntimeInternalTransactionPayload{ExecutionEvidence: &v2Evidence},
		})
		if err != nil {
			t.Fatalf("E2 re-assess OperationEvidenceObserved(validation): %v", err)
		}
		resettledAgg := v2EvRes.Aggregate
		v2FactID := resettledAgg.Facts.Evidence.Accepted[len(resettledAgg.Facts.Evidence.Accepted)-1].ID
		appReq2, appReq2Needed, err := NextRuntimeEvidenceApplicabilityRequest(resettledAgg)
		if err != nil {
			t.Fatalf("NextRuntimeEvidenceApplicabilityRequest(v2): %v", err)
		}
		if appReq2Needed {
			appObs2 := runtimecontract.RuntimeEvidenceApplicabilityEventObservation{
				Request: appReq2, RecordedAtStateRevision: resettledAgg.StateRevision + 1, CurrentDependencies: &v2Dep,
			}
			appRes2, err := reexecCtrl.ApplyInternalEvent(context.Background(), applicabilityInternalEventForScope(resettledAgg, appObs2))
			if err != nil {
				t.Fatalf("EvidenceApplicabilityObserved(v2): %v", err)
			}
			resettledAgg = appRes2.Aggregate
		}
		resettledAgg, err = beginAndAcceptCandidate(t, reexecCtrl, resettledAgg, runtimecontract.RuntimeCandidate{
			Assessment: &runtimecontract.AssessmentCandidate{
				FocusID:             resettledAgg.Facts.Focus.ID,
				CoverageWorkItemIDs: []common.CoverageWorkItemID{"current"},
				Disposition:         runtimecontract.AssessmentDispositionSatisfied,
				Summary:             "current re-proved after history re-execution",
				EvidenceRefs:        []string{string(v2FactID)},
				Items:               []runtimecontract.RuntimeAssessmentItemFact{{CoverageWorkItemID: "current", Satisfied: true, EvidenceRefs: []string{string(v2FactID)}}},
			},
		})
		if err != nil {
			t.Fatalf("E2 re-assess beginAndAcceptCandidate(assessment): %v", err)
		}
		resettledAgg, err = reexecCtrl.commitAssessment(context.Background(), resettledAgg.Facts.WorkspaceID, resettledAgg.Facts.RunID)
		if err != nil {
			t.Fatalf("E2 re-assess commitAssessment(current): %v", err)
		}
		if err := resettledAgg.Validate(); err != nil {
			t.Fatalf("resettledAgg.Validate() failed: %v", err)
		}
		finalHist := runtimeCoverageByID(resettledAgg.Facts.Coverage)["history"]
		finalCurr := runtimeCoverageByID(resettledAgg.Facts.Coverage)["current"]
		if finalHist.State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
			finalHist.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled ||
			finalCurr.State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
			finalCurr.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled ||
			len(finalHist.HistoricalAcceptanceProofs) != 2 ||
			finalHist.HistoricalAcceptanceProofs[0].BehaviorDispatchID != runtimecontract.CarryoverHistoricalBehaviorDispatchID(*finalHist.PredecessorCarryover) ||
			finalHist.HistoricalAcceptanceProofs[1].BehaviorDispatchID != finalHist.HistoricalBehavior.DispatchID {
			t.Fatalf("unexpected final resettled state history=%+v current=%+v", finalHist, finalCurr)
		}
		if err := runtimecontract.ValidateRuntimeHistoricalBehaviorCompletions(resettledAgg.Facts, resettledAgg.CompletedDispatches); err != nil {
			t.Fatalf("ValidateRuntimeHistoricalBehaviorCompletions(resettledAgg): %v", err)
		}
	})

	t.Run("11_three_hop_unbound_downstream_yields_to_drifted_carryover_and_bound_downstream_fails_closed", func(t *testing.T) {
		cwIs := []common.CoverageWorkItemID{"history", "current", "downstream"}
		prereqs := map[common.CoverageWorkItemID][]common.CoverageWorkItemID{
			"current":    {"history"},
			"downstream": {"current"},
		}
		opRev := runtimecontract.RuntimeOperationContractRevision()
		predAgg := testCarryoverAggregateFixture(t, "run-1", opRev, cwIs, prereqs, nil, false)
		histItem := predAgg.Facts.DefinitionSeed.CoverageItems[0]
		currentItem := predAgg.Facts.DefinitionSeed.CoverageItems[1]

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
				CandidateItemRef: candRef, ItemRef: candRef + "-formal", SourceScope: item.SourceScope, SourceID: item.SourceID, Text: item.TargetText,
			})
			reqID := "sreq-" + candRef
			obID := "sobl-" + candRef
			inv.Requirements = append(inv.Requirements, runtimecontract.RuntimeSourceRequirement{
				ID: reqID, DimensionID: "dim-1", Required: true, SourceKind: "USER_EXPLICIT", SourceItemRefs: []string{candRef}, ResourceIDs: []string{"input"}, Text: item.TargetText,
			})
			inv.Obligations = append(inv.Obligations, runtimecontract.RuntimeSourceObligation{
				ID: obID, RequirementID: reqID, DoDItemRefs: []string{candRef}, Text: item.TargetText,
			})
			inv.Verifications = append(inv.Verifications, runtimecontract.RuntimeSourceVerification{
				ID: "verify-" + candRef, ObligationID: obID, Declaration: "check-" + candRef, ProfileID: "profile-1", EvidenceRequirementID: item.SourceID, Scope: item.SourceScope,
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
		var evReqs []runtimecontract.RuntimeProfileEvidenceRequirement
		for i := range predAgg.Facts.DefinitionFocuses {
			id := predAgg.Facts.DefinitionFocuses[i].CoverageWorkItemIDs[0]
			item := compiledByID[id]
			if id == "history" {
				predAgg.Facts.DefinitionFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindStateChange}
				predAgg.Facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindPatchApply}
				evReqs = append(evReqs, runtimecontract.RuntimeProfileEvidenceRequirement{
					ID: item.SourceID, Scope: item.SourceScope,
					RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
					AcceptedStepKinds:     []string{runtimecontract.RuntimeBlockKindPatchApply},
				})
			} else {
				predAgg.Facts.DefinitionFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
				predAgg.Facts.DefinitionFocuses[i].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
				predAgg.Facts.DefinitionFocuses[i].ValidationRecipeID = "recipe-" + string(id)
				predAgg.Facts.DefinitionFocuses[i].RequireAssessment = true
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
		predAgg.Facts.DefinitionSeed.PolicyHash = runtimecontract.StableRuntimeCandidatePrefixHashWithExecutionContract(predAgg.Definition, predAgg.Facts.Activation.ExecutionContract)
		predAgg.Facts.DefinitionSeed.Hash = runtimecontract.StableRuntimeDefinitionSeedHash(predAgg.Facts.DefinitionSeed)
		predAgg.SemanticPlanning.DefinitionSeedHash = predAgg.Facts.DefinitionSeed.Hash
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
			ID: "binding-run-1-history", FocusID: histFocus.ID, CoverageWorkItemID: "history",
			DefinitionRevision: predAgg.Facts.DefinitionRevision, HistoricalAcceptance: &histSrc,
			Proofs: []runtimecontract.CoverageEvidenceProof{{
				EvidenceKind:          runtimecontract.EvidenceKindStateChange,
				RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectWorkspaceDurable},
				AllowedOperationKinds: []string{runtimecontract.RuntimeBlockKindPatchApply},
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
		histRow.State = runtimecontract.RuntimeCoverageItemStateOpen
		histRow.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateBound
		histRow.FocusID = histFocus.ID
		histRow.CurrentBindingRef = &histRef
		histRow.BindingLineage = []runtimecontract.RuntimeCWIBindingRef{histRef}
		histRow.HistoricalBehavior = &runtimecontract.RuntimeHistoricalBehaviorCompletion{
			Source: histSrc, BindingRef: histRef, DispatchID: "dispatch-history", EvidenceRefs: []string{"ev-history-1"},
		}
		predAgg.Facts.CompletedFocuses = append(predAgg.Facts.CompletedFocuses, histFocus.Normalized())
		predAgg.Facts.Focus = remaining[0]
		predAgg.Facts.RemainingFocuses = remaining[1:]
		predAgg.Facts.Evidence.Accepted = append(predAgg.Facts.Evidence.Accepted, runtimecontract.EvidenceFact{
			ID: "ev-history-1", Kind: runtimecontract.EvidenceKindStateChange, DispatchID: "dispatch-history",
			FocusID: histFocus.ID, BindingRefs: []string{histBinding.ID}, CoverageWorkItemIDs: []common.CoverageWorkItemID{"history"},
			OwnerRevisionSet: &runtimecontract.RuntimeOwnerRevisionSet{
				DefinitionRevision: predAgg.Facts.DefinitionRevision,
				Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
					OwnerKind: "capability", OwnerInstanceID: runtimecontract.RuntimeModuleFile + "/ws-1",
					ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: "file_history.go",
					Revision: carryoverSHA256Hex("history-file"),
				}},
			},
		})

		currAgg := testCarryoverAggregateFixture(t, "run-2", opRev, cwIs, prereqs, nil, false)
		currAgg.Definition.SourceObligations = &inv
		currAgg.Facts.DefinitionSeed.SourceObligations = &inv
		currAgg.Facts.DefinitionSeed.CoverageItems = compiledItems
		currAgg.Facts.DefinitionSeed.PolicyHash = predAgg.Facts.DefinitionSeed.PolicyHash
		currAgg.Facts.DefinitionSeed.Hash = predAgg.Facts.DefinitionSeed.Hash
		currAgg.SemanticPlanning.DefinitionSeedHash = predAgg.Facts.DefinitionSeed.Hash
		currAgg.Facts.DefinitionFocuses = append([]runtimecontract.RuntimeDefinitionFocus(nil), predAgg.Facts.DefinitionFocuses...)
		for i := range currAgg.Facts.RemainingFocuses {
			if len(currAgg.Facts.RemainingFocuses[i].CoverageWorkItemIDs) == 1 && currAgg.Facts.RemainingFocuses[i].CoverageWorkItemIDs[0] != "history" {
				id := currAgg.Facts.RemainingFocuses[i].CoverageWorkItemIDs[0]
				currAgg.Facts.RemainingFocuses[i].RequiredEvidenceKinds = []string{runtimecontract.EvidenceKindValidation}
				currAgg.Facts.RemainingFocuses[i].AcceptedStepKinds = []string{runtimecontract.RuntimeBlockKindManagedValidationSession}
				currAgg.Facts.RemainingFocuses[i].ValidationRecipeID = "recipe-" + string(id)
				currAgg.Facts.RemainingFocuses[i].RequireAssessment = true
			}
		}
		currAgg.Facts.Activation.ExecutionContract.ProfileContracts = profiles
		currAgg.Facts.Capabilities.StateChangeKinds = append(currAgg.Facts.Capabilities.StateChangeKinds, runtimecontract.RuntimeBlockKindPatchApply, runtimecontract.StepKindFileWrite)
		currAgg.Facts.Capabilities.ValidationKinds = append(currAgg.Facts.Capabilities.ValidationKinds, runtimecontract.RuntimeBlockKindManagedValidationSession)

		_, res, _ := runCarryoverCommitWithMockOwners(t, testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg, nil)
		baseAgg := res.Aggregate.CloneRaw()
		if len(baseAgg.Facts.Focus.CoverageWorkItemIDs) != 1 || baseAgg.Facts.Focus.CoverageWorkItemIDs[0] != "current" {
			t.Fatalf("expected carryover focus to advance to 'current', got %+v", baseAgg.Facts.Focus.CoverageWorkItemIDs)
		}

		// Settle "current" so focus advances cleanly to unbound "downstream" (Phase == Required, CurrentBindingRef == nil).
		proofReqs, err := runtimecontract.CompileRuntimeValidationProofRequirements(
			baseAgg.Definition.Revision, baseAgg.Facts.DefinitionSeed.CoverageItems, baseAgg.Facts.DefinitionFocuses,
		)
		if err != nil {
			t.Fatalf("CompileRuntimeValidationProofRequirements: %v", err)
		}
		var reqBindings []runtimecontract.RuntimeValidationProofRequirementBinding
		var surfChecks []string
		var downProofReq runtimecontract.RuntimeValidationProofRequirement
		var downAtts []runtimecontract.RuntimeValidationCheckAttestationBinding
		for _, pr := range proofReqs {
			var atts []runtimecontract.RuntimeValidationCheckAttestationBinding
			for _, cr := range pr.RequiredCheckRefs {
				atts = append(atts, runtimecontract.RuntimeValidationCheckAttestationBinding{
					RequiredCheckRef:       cr,
					ObservationProtocolRef: "test/owner-native-validation/v1",
					NativeCheckRef:         cr,
				})
			}
			switch pr.CoverageWorkItemID {
			case "current":
				surfChecks = append(surfChecks, pr.RequiredCheckRefs...)
				pb, pbErr := runtimecontract.RuntimeValidationProofRequirementBindingForRecipe(pr, "recipe-current", atts...)
				if pbErr != nil {
					t.Fatalf("RuntimeValidationProofRequirementBindingForRecipe: %v", pbErr)
				}
				reqBindings = append(reqBindings, pb)
			case "downstream":
				downProofReq = pr
				downAtts = atts
			}
		}
		currCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "semantic-shell-11", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindManagedValidationSession}, TargetRefs: []string{"file_current.go", "file_downstream.go"},
			ObservedRevision:     "shell-rev-1",
			ValidationRecipeRefs: []string{"recipe-current"},
			ValidationRecipes:    []runtimecontract.RuntimeValidationRecipe{{ID: "recipe-current", Command: "true"}},
			ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
				ID: "recipe-current", OwnerModuleID: runtimecontract.RuntimeModuleShell,
				OperationKind:   runtimecontract.RuntimeBlockKindManagedValidationSession,
				Readiness:       runtimecontract.RuntimeValidationSurfaceReady,
				InputSchemaHash: "test-validation-input-v1", InputBindingRef: "test-validation-input",
				CheckRefs:                surfChecks,
				ProofApplicability:       runtimecontract.RuntimeValidationProofDirect,
				EffectScope:              runtimecontract.RuntimeEffectEphemeralSession,
				IdempotencyClass:         runtimecontract.RuntimeOperationIdempotencySafeToReplay,
				ProofRequirementBindings: reqBindings,
			}},
		}
		currCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(currCatalog)
		fileCatalog := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID: "semantic-file-11", OwnerModuleID: runtimecontract.RuntimeModuleFile,
			OperationKinds: []string{runtimecontract.RuntimeBlockKindPatchApply, runtimecontract.StepKindFileWrite},
			OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
				Kind:                  runtimecontract.RuntimeBlockKindPatchApply,
				VariantID:             "file_write",
				AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
			}},
			TargetRefs:       []string{"file_history.go", "file_current.go", "file_downstream.go"},
			ObservedRevision: "file-rev-1",
		}
		fileCatalog.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
		baseAgg.Facts.Resources.OperationAdmissibilities = []runtimecontract.RuntimeOperationAdmissibility{fileCatalog, currCatalog}
		var currCatalogObsID string
		for _, cat := range baseAgg.Facts.Resources.OperationAdmissibilities {
			baseObs := runtimecontract.RuntimePrerequisiteObservation{
				PrerequisiteID: cat.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
				OwnerModuleID: cat.OwnerModuleID, ContentHash: cat.SnapshotID,
				Dependencies: []runtimecontract.RuntimeFreshnessDependency{{Domain: runtimecontract.RuntimeResourceOwnerCatalog, OwnerModuleID: cat.OwnerModuleID, SubjectRef: "test_catalog", Revision: cat.ObservedRevision}},
			}
			baseObs.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(baseObs)
			if cat.OwnerModuleID == runtimecontract.RuntimeModuleShell {
				currCatalogObsID = baseObs.ObservationID
			}
			baseAgg.Facts.Prerequisites.Satisfied = append(baseAgg.Facts.Prerequisites.Satisfied, runtimecontract.RuntimePrerequisite{
				ID: cat.PrerequisiteID, Kind: runtimecontract.PrerequisiteKindOperationAdmissibility,
				OwnerModuleID: cat.OwnerModuleID, RequiredCapabilities: append([]string(nil), cat.OperationKinds...),
			})
			baseAgg.Facts.Resources.PrerequisiteObservations = append(baseAgg.Facts.Resources.PrerequisiteObservations, baseObs)
		}
		baseAgg.Facts.Prerequisites.Satisfied = append(baseAgg.Facts.Prerequisites.Satisfied, baseAgg.Facts.Prerequisites.Pending...)
		baseAgg.Facts.Prerequisites.Pending = nil
		if baseAgg.Facts.Resources.ProviderCeiling == nil {
			baseAgg.Facts.Resources.ProviderCeiling = runtimeSubmissionTestCeiling(baseAgg.Facts)
		}
		currManifest, err := CompileRuntimeSemanticManifest(baseAgg)
		if err != nil {
			t.Fatalf("CompileRuntimeSemanticManifest: %v", err)
		}
		ctrlRepo := &controllerRepository{aggregate: &baseAgg}
		ctrl, err := NewRuntimeController(ctrlRepo)
		if err != nil {
			t.Fatalf("NewRuntimeController: %v", err)
		}
		order := runtimecontract.RuntimeSemanticPlanDocument{
			SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: currManifest.Hash,
			DefinitionSeedHash: currManifest.DefinitionSeedHash, PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder,
			CoverageOrder: []common.CoverageWorkItemID{"current"},
		}
		proposal := runtimecontract.RuntimeSemanticProofProposal{
			CoverageWorkItemID: "current", OwnerModuleID: runtimecontract.RuntimeModuleShell,
			OperationKind:         runtimecontract.RuntimeBlockKindManagedValidationSession,
			Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{"file_current.go"}},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
			ValidationRecipeID:    "recipe-current", DeclarationRef: runtimeTestSemanticDeclarationRef(currManifest, "current"),
		}
		feasibility := runtimecontract.RuntimeSemanticProofFeasibility{
			SchemaVersion: runtimecontract.RuntimeSemanticFeasibilitySchemaCurrent, ManifestHash: currManifest.Hash,
			DefinitionSeedHash: currManifest.DefinitionSeedHash, CoverageWorkItemID: "current",
			ProposalHash:  runtimecontract.StableRuntimeSemanticProofProposalHash(proposal),
			OwnerModuleID: runtimecontract.RuntimeModuleShell, CatalogSnapshotID: currCatalog.SnapshotID,
			CatalogObservationID: currCatalogObsID,
			Status:               runtimecontract.RuntimeSemanticFeasibilityFeasible, ObservedRevision: currCatalog.ObservedRevision,
			TargetRefs: []string{"file_current.go"}, ValidationRecipeID: "recipe-current", RequiredCheckRefs: surfChecks,
		}
		baseAgg = sealFirstTwoItemSemanticBatch(t, ctrl, baseAgg, currManifest, order, []runtimecontract.RuntimeSemanticProofProposal{proposal}, []runtimecontract.RuntimeSemanticProofFeasibility{feasibility})
		for _, pending := range append([]runtimecontract.RuntimePrerequisite(nil), baseAgg.Facts.Prerequisites.Pending...) {
			if pending.Kind != runtimecontract.PrerequisiteKindTargetSnapshot {
				continue
			}
			snapContent := "package curr\n"
			snapHash := carryoverSHA256Hex(snapContent)
			snapshot := runtimecontract.TargetSnapshot{
				TargetRef: pending.SubjectRef, Content: snapContent, ContentHash: snapHash,
				ContentState: runtimecontract.SnapshotContentStateComplete,
			}
			observed := runtimecontract.RuntimePrerequisiteObservation{
				PrerequisiteID: pending.ID, Kind: pending.Kind, OwnerModuleID: pending.OwnerModuleID, ContentHash: snapshot.ContentHash,
				Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
					Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
					SubjectRef: snapshot.TargetRef, Revision: snapshot.ContentHash,
				}},
			}
			observed.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observed)
			pRes, pErr := ctrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
				Kind:      RuntimeInternalEventPrerequisiteObserved,
				Scope:     RuntimeInternalEventScope{WorkspaceID: baseAgg.Facts.WorkspaceID, RunID: baseAgg.Facts.RunID},
				Authority: &RuntimeInternalAuthorityPayload{PrerequisiteResults: []PrerequisiteResult{{PrerequisiteID: pending.ID, TargetSnapshot: &snapshot, Observation: &observed}}},
			})
			if pErr != nil {
				t.Fatalf("PrerequisiteObserved(current snapshot): %v", pErr)
			}
			baseAgg = pRes.Aggregate
		}
		recipeID := "recipe-current"
		valDispatchAgg, err := beginAndAcceptCandidate(t, ctrl, baseAgg, runtimecontract.RuntimeCandidate{
			Validation: &runtimecontract.ValidationCandidate{
				Operations: []runtimecontract.ValidationOperation{{
					Operation: runtimecontract.RuntimeOperation{
						ID: "validate-current-11", Kind: runtimecontract.RuntimeBlockKindManagedValidationSession,
						BindingRefs: []string{baseAgg.Facts.Focus.CoverageEvidenceBindings[0].ID},
						TargetRefs:  []string{"file_current.go"},
						Parameters:  []runtimecontract.OperationParameter{{Name: "recipeId", String: &recipeID}},
					},
				}},
			},
		})
		if err != nil {
			t.Fatalf("beginAndAcceptCandidate(validation): %v", err)
		}
		vClaimed, vReceipt := lineageReceiptClaim(t, ctrl, valDispatchAgg)
		vReceipt.ObservedEffectScope = runtimecontract.RuntimeEffectEphemeralSession
		vReceipt.Changed = false
		valObs := &runtimecontract.RuntimeValidationObservation{
			ObservationProtocolRef: "test/owner-native-validation/v1",
			RecipeID:               "recipe-current",
			ExecutedChecks:         append([]string(nil), surfChecks...),
			PassedChecks:           append([]string(nil), surfChecks...),
		}
		vReceipt.Evidence.Validation = valObs
		vDep := (runtimecontract.RuntimeOwnerRevisionSet{
			DefinitionRevision: valDispatchAgg.Facts.DefinitionRevision,
			Entries: []runtimecontract.RuntimeOwnerRevisionRef{{
				OwnerKind: "capability", OwnerInstanceID: runtimecontract.RuntimeModuleShell + "/ws-carryover-test",
				ResourceKind: string(runtimecontract.RuntimeResourceWorkspaceTarget), ResourceID: "file_current.go",
				Revision: carryoverSHA256Hex("current-val-11"), DependencyHash: carryoverSHA256Hex("dep-current-val-11"),
			}},
		}).WithHash()
		vReceipt.Evidence.OwnerRevisionSet = &vDep
		vReceipt.Evidence.ApplicabilityDependencies = &runtimecontract.RuntimeEvidenceApplicabilityDependencies{
			ProtocolRef: runtimecontract.RuntimeEvidenceApplicabilityDependenciesProtocol, OwnerRevisionSet: vDep,
		}
		vReceiptEv := lineageReceiptEvent(vClaimed, vReceipt)
		vReceiptEv.Transaction.OperationReceiptOwnerSource = runtimecontract.RuntimeModuleShell
		vReceiptRes, err := ctrl.ApplyInternalEvent(context.Background(), vReceiptEv)
		if err != nil {
			t.Fatalf("OperationReceiptObserved(validation): %v", err)
		}
		vCommitted := vReceiptRes.Aggregate
		vEvidence := lineageReceiptEvidence(t, vCommitted, vReceipt)
		vEvRes, err := ctrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind: RuntimeInternalEventOperationEvidenceObserved, Scope: lineageReceiptScope(vCommitted),
			Transaction: &RuntimeInternalTransactionPayload{ExecutionEvidence: &vEvidence},
		})
		if err != nil {
			t.Fatalf("OperationEvidenceObserved(validation): %v", err)
		}
		settledAgg := vEvRes.Aggregate
		valFactID := settledAgg.Facts.Evidence.Accepted[len(settledAgg.Facts.Evidence.Accepted)-1].ID
		appReq, appRequired, err := NextRuntimeEvidenceApplicabilityRequest(settledAgg)
		if err != nil {
			t.Fatalf("NextRuntimeEvidenceApplicabilityRequest: %v", err)
		}
		if appRequired {
			appObs := runtimecontract.RuntimeEvidenceApplicabilityEventObservation{
				Request: appReq, RecordedAtStateRevision: settledAgg.StateRevision + 1, CurrentDependencies: &vDep,
			}
			appRes, err := ctrl.ApplyInternalEvent(context.Background(), applicabilityInternalEventForScope(settledAgg, appObs))
			if err != nil {
				t.Fatalf("EvidenceApplicabilityObserved: %v", err)
			}
			settledAgg = appRes.Aggregate
		}
		settledAgg, err = beginAndAcceptCandidate(t, ctrl, settledAgg, runtimecontract.RuntimeCandidate{
			Assessment: &runtimecontract.AssessmentCandidate{
				FocusID:             settledAgg.Facts.Focus.ID,
				CoverageWorkItemIDs: []common.CoverageWorkItemID{"current"},
				Disposition:         runtimecontract.AssessmentDispositionSatisfied,
				Summary:             "current proved",
				EvidenceRefs:        []string{string(valFactID)},
				Items:               []runtimecontract.RuntimeAssessmentItemFact{{CoverageWorkItemID: "current", Satisfied: true, EvidenceRefs: []string{string(valFactID)}}},
			},
		})
		if err != nil {
			t.Fatalf("beginAndAcceptCandidate(assessment): %v", err)
		}
		settledAgg, err = ctrl.commitAssessment(context.Background(), settledAgg.Facts.WorkspaceID, settledAgg.Facts.RunID)
		if err != nil {
			t.Fatalf("commitAssessment(current): %v", err)
		}
		for {
			postReq, postNeeded, postErr := NextRuntimeEvidenceApplicabilityRequest(settledAgg)
			if postErr != nil {
				t.Fatalf("NextRuntimeEvidenceApplicabilityRequest(post-assess): %v", postErr)
			}
			if !postNeeded {
				break
			}
			postObs := runtimecontract.RuntimeEvidenceApplicabilityEventObservation{
				Request: postReq, RecordedAtStateRevision: settledAgg.StateRevision + 1, CurrentDependencies: &vDep,
			}
			postRes, postApplyErr := ctrl.ApplyInternalEvent(context.Background(), applicabilityInternalEventForScope(settledAgg, postObs))
			if postApplyErr != nil {
				t.Fatalf("EvidenceApplicabilityObserved(post-assess): %v", postApplyErr)
			}
			settledAgg = postRes.Aggregate
		}
		if len(settledAgg.Facts.Focus.CoverageWorkItemIDs) != 1 || settledAgg.Facts.Focus.CoverageWorkItemIDs[0] != "downstream" {
			t.Fatalf("expected focus to advance to unbound downstream after current settlement, got %+v", settledAgg.Facts.Focus)
		}
		if settledAgg.Decision.State == runtimecontract.ConvergenceStateFailed {
			t.Fatalf("expected non-terminal decision after advancing to downstream, got %+v", settledAgg.Decision)
		}
		// Ensure prepareSemanticPlanningForAdvancedFocus retired "current"'s finished generation
		// so downstream is in clean Unbound safe-window state (SemanticPlanning == Required).
		if settledAgg.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired || settledAgg.SemanticPlanning.Manifest != nil {
			t.Fatalf("expected clean SemanticPlanningRequired after advancing to downstream, got phase=%s manifest=%v", settledAgg.SemanticPlanning.Phase, settledAgg.SemanticPlanning.Manifest != nil)
		}

		// Positive 3-hop: downstream (cleanly unbound focus) -> current (settled consumer) -> history (drifted carryover).
		buildDriftBatch := func(req runtimecontract.RuntimeCWIReconciliationRequest, gen uint64) runtimecontract.RuntimeCWIReconciliationBatch {
			var obs []runtimecontract.RuntimeCWIReconciliationObservation
			for _, b := range req.Bindings {
				status := runtimecontract.RuntimeCWIReconciliationObservationSatisfied
				if b.CoverageWorkItemID == "history" {
					status = runtimecontract.RuntimeCWIReconciliationObservationStale
				}
				for _, owner := range b.OwnerModuleIDs {
					item := runtimecontract.RuntimeCWIReconciliationObservation{
						RequestID: req.RequestID, WorkspaceID: req.WorkspaceID, RunID: req.RunID,
						Generation: gen, CoverageWorkItemID: b.CoverageWorkItemID,
						BindingID: b.BindingID, BindingHash: b.BindingHash, OwnerModuleID: owner,
						ObservedRevision: "obs-rev-11", Status: status,
						ArtifactRefs: append([]string(nil), b.ArtifactRefs...),
						TargetRefs:   append([]string(nil), b.TargetRefs...),
					}
					if status != runtimecontract.RuntimeCWIReconciliationObservationSatisfied {
						item.OriginalDiagnostic = &runtimecontract.RuntimeOriginalDiagnostic{
							SchemaVersion:   runtimecontract.RuntimeOriginalDiagnosticSchemaCurrent,
							OwnerModuleID:   owner,
							OriginalClass:   "reconciliation",
							OriginalCode:    "file_content_digest_mismatch",
							OriginalMessage: "file drifted",
							Signature:       "file-reconciliation/drift",
						}
					}
					obs = append(obs, item.Normalized())
				}
			}
			b := runtimecontract.RuntimeCWIReconciliationBatch{
				RequestID: req.RequestID, WorkspaceID: req.WorkspaceID, RunID: req.RunID,
				Generation: gen, BindingSetHash: req.BindingSetHash, Observations: obs,
			}
			b.Hash = runtimecontract.StableRuntimeCWIReconciliationBatchHash(b)
			return b
		}

		driftAgg := settledAgg.CloneRaw()
		originalDownstreamFocus := driftAgg.Facts.Focus.Normalized()
		driftReq := runtimecontract.RuntimeCWIReconciliationRequest{
			RequestID: "recon-3hop-hist-drift", WorkspaceID: driftAgg.Facts.WorkspaceID, RunID: driftAgg.Facts.RunID,
			Scope:                     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
			DefinitionRevision:        driftAgg.Facts.DefinitionRevision,
			BindingSetHash:            driftAgg.Facts.ReconciliationContract.BindingSetHash,
			Bindings:                  driftAgg.Facts.ReconciliationContract.Bindings,
			WorkspaceBaselineRevision: "base-rev-11", WorkspaceBaselineRef: "ws-ref-11", Generation: 2,
		}
		driftBatch := buildDriftBatch(driftReq, 2)
		driftAgg.Reconciliation.Request = &driftReq
		driftAgg.Reconciliation.RequestHash = runtimecontract.StableRuntimeCWIReconciliationRequestHash(driftReq)
		driftRepo := &controllerRepository{aggregate: &driftAgg}
		driftCtrl, err := NewRuntimeController(driftRepo)
		if err != nil {
			t.Fatalf("NewRuntimeController(driftAgg): %v", err)
		}
		driftRes, err := driftCtrl.ApplyInternalEvent(context.Background(), RuntimeInternalEvent{
			Kind:      RuntimeInternalEventReconciliationBatchObserved,
			Scope:     RuntimeInternalEventScope{WorkspaceID: driftAgg.Facts.WorkspaceID, RunID: driftAgg.Facts.RunID},
			Authority: &RuntimeInternalAuthorityPayload{ReconciliationBatch: &driftBatch},
		})
		if err != nil {
			t.Fatalf("3-hop positive reconciliation failed: %v", err)
		}
		out := driftRes.Aggregate
		if out.Facts.Failure != nil {
			t.Fatalf("3-hop unbound yield recorded unexpected failure: %+v", out.Facts.Failure)
		}
		if len(out.Facts.CWISuspensions) != 0 {
			t.Fatalf("3-hop unbound yield must not create CWISuspension: %+v", out.Facts.CWISuspensions)
		}
		if len(out.Facts.Focus.CoverageWorkItemIDs) != 1 || out.Facts.Focus.CoverageWorkItemIDs[0] != "history" {
			t.Fatalf("3-hop unbound yield did not yield focus to drifted 'history', got %+v", out.Facts.Focus)
		}
		if len(out.Facts.RemainingFocuses) == 0 || !reflect.DeepEqual(out.Facts.RemainingFocuses[0], originalDownstreamFocus) {
			t.Fatalf("3-hop unbound yield did not preserve downstream at RemainingFocuses[0], got %+v", out.Facts.RemainingFocuses)
		}
		hasCurrRemaining := false
		for _, rf := range out.Facts.RemainingFocuses {
			if len(rf.CoverageWorkItemIDs) == 1 && rf.CoverageWorkItemIDs[0] == "current" {
				hasCurrRemaining = true
			}
		}
		if !hasCurrRemaining {
			t.Fatalf("expected cascaded reopened 'current' in RemainingFocuses, got %+v", out.Facts.RemainingFocuses)
		}
		outHist := runtimeCoverageByID(out.Facts.Coverage)["history"]
		outCurr := runtimeCoverageByID(out.Facts.Coverage)["current"]
		if outHist.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened ||
			outHist.PredecessorCarryover == nil || outHist.PredecessorCarryover.Active ||
			len(outHist.HistoricalAcceptanceProofs) != 1 ||
			outCurr.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened {
			t.Fatalf("unexpected 3-hop reopened coverage states history=%+v current=%+v", outHist, outCurr)
		}
		if err := out.Validate(); err != nil {
			t.Fatalf("3-hop out.Validate() failed: %v", err)
		}
		savedOut := out.CloneRaw()
		if changed, yieldErr := suspendRuntimeSuccessorForStalePredecessor(&out); yieldErr != nil || changed || !reflect.DeepEqual(out, savedOut) {
			t.Fatalf("expected idempotent no-op after 3-hop unbound yield, got changed=%t err=%v", changed, yieldErr)
		}

		// Negative 3-hop: if downstream holds a live CurrentBindingRef (Bound),
		// suspendRuntimeSuccessorForStalePredecessor stays single-hop fail-closed
		// ("nested suspension is unavailable") without yielding focus or creating a pause.
		boundAgg := settledAgg.CloneRaw()
		boundAgg.Facts.Focus.ID = "semantic-focus-downstream-bound"
		boundAgg.Facts.Focus.RequiredCheckRefs = append([]string(nil), downProofReq.RequiredCheckRefs...)
		downBinding := runtimecontract.CoverageEvidenceBinding{
			ID:                 "binding-downstream-bound",
			FocusID:            boundAgg.Facts.Focus.ID,
			CoverageWorkItemID: "downstream",
			DefinitionRevision: boundAgg.Facts.DefinitionRevision,
			Proofs: []runtimecontract.CoverageEvidenceProof{{
				EvidenceKind:                   runtimecontract.EvidenceKindValidation,
				RequiredEffectScopes:           []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
				AllowedOperationKinds:          []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
				ValidationRecipeID:             "recipe-downstream",
				ValidationProofRequirementHash: downProofReq.Hash,
				RequiredCheckRefs:              append([]string(nil), downProofReq.RequiredCheckRefs...),
				ValidationCheckAttestations:    downAtts,
			}},
			TargetRefs:     []string{"file_downstream.go"},
			DeclarationRef: downProofReq.DeclarationRef,
		}
		downBinding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(downBinding)
		boundAgg.Facts.Focus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{downBinding}
		downRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(downBinding, carryoverSHA256Hex("manifest-downstream"))
		for i := range boundAgg.Facts.Coverage {
			if boundAgg.Facts.Coverage[i].ID == "downstream" {
				boundAgg.Facts.Coverage[i].FocusID = boundAgg.Facts.Focus.ID
				boundAgg.Facts.Coverage[i].CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateBound
				boundAgg.Facts.Coverage[i].CurrentBindingRef = &downRef
				boundAgg.Facts.Coverage[i].BindingLineage = []runtimecontract.RuntimeCWIBindingRef{downRef}
			}
		}
		boundAgg.Facts.ReconciliationContract, err = canonicalRuntimeCWIReconciliationContract(boundAgg.Facts)
		if err != nil {
			t.Fatalf("canonicalRuntimeCWIReconciliationContract(bound): %v", err)
		}
		// Apply direct reopen of history (which cascades to current) + install history/current owner source.
		boundReq := runtimecontract.RuntimeCWIReconciliationRequest{
			RequestID: "recon-3hop-bound-neg", WorkspaceID: boundAgg.Facts.WorkspaceID, RunID: boundAgg.Facts.RunID,
			Scope:                     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
			DefinitionRevision:        boundAgg.Facts.DefinitionRevision,
			BindingSetHash:            boundAgg.Facts.ReconciliationContract.BindingSetHash,
			Bindings:                  boundAgg.Facts.ReconciliationContract.Bindings,
			WorkspaceBaselineRevision: "base-rev-11-bound", WorkspaceBaselineRef: "ws-ref-11-bound", Generation: 2,
		}
		boundBatch := buildDriftBatch(boundReq, 2)
		boundResults, boundReopened, boundTriggers, err := reconcileCoverage(boundAgg.Facts, boundReq, boundBatch)
		if err != nil {
			t.Fatalf("reconcileCoverage(bound): %v", err)
		}
		if _, err := applyRuntimeCWIReopen(&boundAgg, boundTriggers); err != nil {
			t.Fatalf("applyRuntimeCWIReopen(bound): %v", err)
		}
		boundAgg.Reconciliation.Request = &boundReq
		boundAgg.Reconciliation.RequestHash = runtimecontract.StableRuntimeCWIReconciliationRequestHash(boundReq)
		boundAgg.Reconciliation.Batch = &boundBatch
		boundAgg.Reconciliation.Results = boundResults
		boundAgg.Reconciliation.Reopened = boundReopened
		boundFocusBefore := boundAgg.Facts.Focus.Normalized()
		changed, err := suspendRuntimeSuccessorForStalePredecessor(&boundAgg)
		if err != nil || !changed || boundAgg.Facts.Failure == nil || boundAgg.Facts.Failure.Code != runtimeCWIRevalidationSourceUnavailable {
			t.Fatalf("expected fail-closed nested suspension error for bound 3-hop downstream: changed=%t err=%v failure=%+v", changed, err, boundAgg.Facts.Failure)
		}
		if len(boundAgg.Facts.CWISuspensions) != 0 || !reflect.DeepEqual(boundAgg.Facts.Focus.Normalized(), boundFocusBefore) {
			t.Fatalf("bound 3-hop failure created suspension or switched focus: suspensions=%+v focus=%+v", boundAgg.Facts.CWISuspensions, boundAgg.Facts.Focus)
		}

		// Negative P2: reconcileCoverage must fail closed if settled carryover "history"
		// reopens and its already-settled consumer "current" has no binding in request.Bindings.
		var histOnlyBindings []runtimecontract.RuntimeCWIReconciliationBindingRef
		for _, b := range settledAgg.Facts.ReconciliationContract.Bindings {
			if b.CoverageWorkItemID == "history" {
				histOnlyBindings = append(histOnlyBindings, b)
			}
		}
		partialContract := runtimecontract.RuntimeCWIReconciliationContract{
			SchemaVersion:      runtimecontract.RuntimeCWIReconciliationContractSchemaCurrent,
			DefinitionRevision: settledAgg.Facts.DefinitionRevision,
			Bindings:           histOnlyBindings,
		}
		partialContract.BindingSetHash = runtimecontract.StableRuntimeCWIReconciliationContractHash(partialContract)
		partialReq := runtimecontract.RuntimeCWIReconciliationRequest{
			RequestID: "recon-missing-consumer", WorkspaceID: settledAgg.Facts.WorkspaceID, RunID: settledAgg.Facts.RunID,
			Scope:                     runtimecontract.RuntimeCWIReconciliationScopeCurrentRun,
			DefinitionRevision:        settledAgg.Facts.DefinitionRevision,
			BindingSetHash:            partialContract.BindingSetHash,
			Bindings:                  partialContract.Bindings,
			WorkspaceBaselineRevision: "base-rev-partial", WorkspaceBaselineRef: "ws-ref-partial", Generation: 2,
		}
		partialBatch := buildDriftBatch(partialReq, 2)
		if _, _, _, recErr := reconcileCoverage(settledAgg.Facts, partialReq, partialBatch); !errors.Is(recErr, common.ErrConflict) || !strings.Contains(recErr.Error(), "has no binding result in request") {
			t.Fatalf("expected ErrConflict when cascaded consumer missing from request bindings, got %v", recErr)
		}
	})
}

func TestCarryoverTerminalOwnerReceiptRulesAndSM2PreCompleteGate(t *testing.T) {
	facts := multiOperationFixtureFacts(t)
	facts.DefinitionSeed.CoverageItems = []runtimecontract.RuntimeCoverageItem{
		{ID: "cwi-source", SliceID: "slice-1", SourceScope: "deliverable", SourceID: "source_change", TargetText: "source change"},
		{ID: "cwi-dod", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "dod check"},
		{ID: "cwi-val", SliceID: "slice-1", SourceScope: "deliverable", SourceID: "validation_report", TargetText: "validation report"},
		{ID: "cwi-git", SliceID: "slice-1", SourceScope: "deliverable", SourceID: "version_control_snapshot", TargetText: "git commit"},
	}
	receiptRule := runtimecontract.RuntimeLineageAssertionRule{
		Ref:                 "owner-receipt",
		Kind:                runtimecontract.RuntimeLineageTerminalOwnerReceipt,
		ConsumptionPoint:    runtimecontract.RuntimeProofPhasePostTerminalDelivery,
		TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
		ReceiptSourceScope:  "deliverable",
		ReceiptSourceID:     "source_change",
		OwnerModuleID:       runtimecontract.RuntimeModuleFile,
		OperationKind:       runtimecontract.RuntimeBlockKindPatchApply,
		OperationVariantID:  "text_replace",
		RequiredEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
	}
	snapshotRule := runtimecontract.RuntimeLineageAssertionRule{
		Ref:                   "owner-snapshot",
		Kind:                  runtimecontract.RuntimeLineageTerminalOwnerSnapshot,
		ConsumptionPoint:      runtimecontract.RuntimeProofPhasePostTerminalDelivery,
		TerminalContractRef:   runtimecontract.RuntimeTerminalSnapshotProofContract,
		OwnerModuleID:         runtimecontract.RuntimeModuleGit,
		OperationKind:         runtimecontract.StepKindGitWrite,
		OperationVariantID:    "commit",
		RequiredEffectScope:   runtimecontract.RuntimeEffectWorkspaceDurable,
		ReceiptSourceScope:    "deliverable",
		ReceiptSourceID:       "version_control_snapshot",
		ValidationSourceScope: "dodItem",
		ValidationSourceID:    "dod-1",
	}
	facts.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{
		{ID: "f-dod", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-dod"}, LineageAssertions: []runtimecontract.RuntimeLineageAssertionRule{receiptRule}},
		{ID: "f-git", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-git"}, LineageAssertions: []runtimecontract.RuntimeLineageAssertionRule{snapshotRule}},
	}

	// Only leaf snapshot sources (cwi-git, cwi-dod) are excluded; root source_change (cwi-source) stays eligible.
	excluded := carryoverTerminalProofCurrentSourceCWIs(facts)
	if _, skipSource := excluded["cwi-source"]; skipSource {
		t.Fatalf("root terminal_owner_operation_receipt source cwi-source must not be excluded by carryoverTerminalProofCurrentSourceCWIs: %+v", excluded)
	}
	if _, skipGit := excluded["cwi-git"]; !skipGit {
		t.Fatalf("leaf snapshot source cwi-git must be excluded: %+v", excluded)
	}
	if _, skipDod := excluded["cwi-dod"]; !skipDod {
		t.Fatalf("leaf snapshot validation source cwi-dod must be excluded: %+v", excluded)
	}
	receiptRules := carryoverTerminalReceiptRulesByCWI(facts)
	if len(receiptRules["cwi-source"]) != 1 || receiptRules["cwi-source"][0].Ref != "owner-receipt" {
		t.Fatalf("unexpected carryoverTerminalReceiptRulesByCWI = %+v", receiptRules)
	}

	// SM-2 completeOrAdvanceDecisionWithLineage rejects missing terminal_owner_operation_receipt source.
	agg := RuntimeAggregate{
		StateRevision: 5,
		Facts:         facts,
		Decision: runtimecontract.RuntimeDecision{
			State: runtimecontract.ConvergenceStateNeedAssessment,
			AuthoritySnapshot: runtimecontract.AuthoritySnapshot{
				ID: "auth-1", WorkspaceID: facts.WorkspaceID, RunID: facts.RunID,
				DefinitionRevision: facts.DefinitionRevision, EvidenceRevision: facts.EvidenceRevision,
			},
		},
	}
	agg.Facts.DefinitionFocuses = []runtimecontract.RuntimeDefinitionFocus{
		{ID: "f-dod", AssessmentScope: "dodItem", AssessmentID: "dod-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-dod"}, LineageAssertions: []runtimecontract.RuntimeLineageAssertionRule{receiptRule}},
	}
	agg.Facts.Focus = runtimecontract.CoverageFocus{ID: "f-dod", AssessmentScope: "dodItem", AssessmentID: "dod-1", CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-dod"}}
	agg.Facts.Coverage = []runtimecontract.RuntimeCoverageItemFact{
		{ID: "cwi-source", SliceID: "slice-1", SourceScope: "deliverable", SourceID: "source_change", TargetText: "source change", State: runtimecontract.RuntimeCoverageItemStateSatisfied, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateSettled},
		{ID: "cwi-dod", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-1", TargetText: "dod check", State: runtimecontract.RuntimeCoverageItemStateSatisfied, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateSettled},
		{ID: "cwi-val", SliceID: "slice-1", SourceScope: "deliverable", SourceID: "validation_report", TargetText: "validation report", State: runtimecontract.RuntimeCoverageItemStateSatisfied, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateSettled},
		{ID: "cwi-git", SliceID: "slice-1", SourceScope: "deliverable", SourceID: "version_control_snapshot", TargetText: "git commit", State: runtimecontract.RuntimeCoverageItemStateSatisfied, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateSettled},
	}
	agg.Facts.RemainingFocuses = nil
	agg.Facts.StateChange = runtimecontract.RuntimeStateChangeLedger{Required: false, Satisfied: true}
	agg.Facts.Activation.ExecutionContract.ProfileContracts = []runtimecontract.RuntimeProfileContract{{
		ID: "p-1",
		EvidenceRequirements: []runtimecontract.RuntimeProfileEvidenceRequirement{
			{ID: "dod-1", Scope: "dodItem", RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation}, LineageAssertions: []runtimecontract.RuntimeLineageAssertionRule{receiptRule}},
		},
	}}
	decision, err := completeOrAdvanceDecisionWithLineage(agg.Decision, agg.Facts, "done", &agg)
	if err != nil {
		t.Fatalf("completeOrAdvanceDecisionWithLineage err: %v", err)
	}
	if decision.State != runtimecontract.ConvergenceStateFailed || decision.Terminal == nil || decision.Terminal.Code != "terminal_receipt_source_incomplete" {
		t.Fatalf("expected terminal_receipt_source_incomplete, got state=%s terminal=%+v", decision.State, decision.Terminal)
	}
}

func TestCarryoverHistoricalBehaviorOwnerReceiptAndValidationInputReviewZeroLLMRegression(t *testing.T) {
	// 1. HistoricalBehavior open/bound root item carrying OwnerReceiptProof +
	//    HistoricalAcceptance passes PlanRuntimePredecessorCarryover/commit rules
	//    and satisfies ValidateRuntimeTerminalReceiptSources once settled.
	source := runtimecontract.RuntimeStateRecord{
		StateRevision: 5,
		Facts: runtimecontract.RuntimeFacts{
			WorkspaceID: "ws-hb-co",
			RunID:       "run-2",
			Coverage: []runtimecontract.RuntimeCoverageItemFact{{
				ID:                  "cwi-source",
				SliceID:             "slice-1",
				SourceScope:         "deliverable",
				SourceID:            "source_change",
				TargetText:          "root deliverable change",
				State:               runtimecontract.RuntimeCoverageItemStateOpen,
				CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateBound,
				PredecessorCarryover: &runtimecontract.RuntimePredecessorCarryoverProof{
					PredecessorRunID:         "run-1",
					OriginRunID:              "run-1",
					PredecessorStateRevision: 4,
					PredecessorBindingID:     "bind-pred",
					PredecessorBindingHash:   "hash-pred",
					OwnerReceiptProof: &runtimecontract.RuntimeCarryoverOwnerReceiptProof{
						OriginRunID:         "run-1",
						OwnerModuleID:       runtimecontract.RuntimeModuleFile,
						OperationKind:       runtimecontract.RuntimeBlockKindPatchApply,
						OperationVariantID:  "text_replace",
						ObservedEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
						ReceiptHash:         "receipt-hash-1",
						EvidenceRef:         "runtime-receipt|1",
						SourceRef:           "dispatch-1/op-1",
					},
					HistoricalAcceptance: &runtimecontract.RuntimeHistoricalAcceptanceSource{
						ContractRef:                  runtimecontract.RuntimeProfileDeliverableEvidencePurpose,
						InventoryHash:                "inv-1",
						HistoricalItemRef:            "hist-ref",
						AcceptanceItemRef:            "acc-ref",
						HistoricalCoverageWorkItemID: "cwi-source",
						AcceptanceCoverageWorkItemID: "cwi-acc",
						HistoricalTargetTextHash:     "h-text",
						AcceptanceTargetTextHash:     "a-text",
						AcceptanceChecksHash:         "a-checks",
					},
					ExpectedFileDigests: []runtimecontract.RuntimeCarryoverFileDigest{{
						Path:   "main.go",
						SHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					}},
					ReconciliationRequestID: "req-hb-1",
					ReconciliationBatchHash: "batch-hb-1",
					FreshObservationRef:     "obs-hb-1",
					VerifiedAtStateRevision: 2,
					Active:                  true,
				},
			}},
		},
	}
	receiptRule := runtimecontract.RuntimeLineageAssertionRule{
		Ref:                 "root-owner-receipt",
		Kind:                runtimecontract.RuntimeLineageTerminalOwnerReceipt,
		ConsumptionPoint:    runtimecontract.RuntimeProofPhasePostTerminalDelivery,
		TerminalContractRef: runtimecontract.RuntimeTerminalReceiptProofContract,
		ReceiptSourceScope:  "deliverable",
		ReceiptSourceID:     "source_change",
		OwnerModuleID:       runtimecontract.RuntimeModuleFile,
		OperationKind:       runtimecontract.RuntimeBlockKindPatchApply,
		OperationVariantID:  "text_replace",
		RequiredEffectScope: runtimecontract.RuntimeEffectWorkspaceDurable,
	}
	forwarded, err := runtimecontract.ExtractRuntimeCarryoverOwnerReceiptProof(source, "cwi-source", []runtimecontract.RuntimeLineageAssertionRule{receiptRule})
	if err != nil || forwarded == nil || forwarded.OriginRunID != "run-1" || forwarded.ReceiptHash != "receipt-hash-1" {
		t.Fatalf("expected multi-hop OwnerReceiptProof forwarding for open/bound HistoricalBehavior, got (%+v, %v)", forwarded, err)
	}

	// 2. Composed order + carryover item (absent from local SemanticPlanning history)
	//    compiles via CompileRuntimeRetainedCoverageOrderWithCarryover and validates
	//    through ValidateRuntimeSemanticCarryoverCompiledOrderProvenance.
	items := []runtimecontract.RuntimeCoverageItem{
		{ID: "cwi-a", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-a", TargetText: "a", Order: 1},
		{ID: "cwi-b", SliceID: "slice-1", SourceScope: "dodItem", SourceID: "dod-b", TargetText: "b", Order: 2},
		{ID: "cwi-co", SliceID: "slice-2", SourceScope: "dodItem", SourceID: "dod-co", TargetText: "co", PrerequisiteCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-a"}, Order: 3},
	}
	mkManifest := func(cov []runtimecontract.RuntimeCoverageItem) runtimecontract.RuntimeSemanticPlanManifest {
		cat := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID:   "semantic-file-catalog",
			OwnerModuleID:    runtimecontract.RuntimeModuleFile,
			OperationKinds:   []string{runtimecontract.StepKindFileWrite},
			TargetRefs:       []string{"main.go"},
			SelectorRefs:     []string{"file/workspace-relative-create"},
			ConstraintRefs:   []string{"workspace-relative-path"},
			ObservedRevision: "rev-1",
			OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
				Kind: runtimecontract.StepKindFileWrite,
				AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{
					runtimecontract.RuntimeOperationTargetPolicyExactTarget,
					runtimecontract.RuntimeOperationTargetPolicyExistingOwnerScope,
					runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget,
				},
				SelectorRefs:   []string{"file/workspace-relative-create"},
				ConstraintRefs: []string{"workspace-relative-path"},
			}},
		}
		cat.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(cat)
		m := runtimecontract.RuntimeSemanticPlanManifest{
			SchemaVersion:             runtimecontract.RuntimeSemanticPlanManifestSchemaCurrent,
			WorkspaceID:               "ws-hb-co",
			RunID:                     "run-2",
			DefinitionRevision:        "def-1",
			DefinitionSeedHash:        "seed-1",
			OperationContractRevision: runtimecontract.RuntimeOperationContractRevision(),
			CoverageItems:             cov,
			AllowedOwnerModuleIDs:     []string{runtimecontract.RuntimeModuleFile},
			AllowedOperationKinds:     []string{runtimecontract.StepKindFileWrite},
			AllowedTargetPolicies:     []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyProspectiveOwnerTarget},
			OwnerCatalogs:             []runtimecontract.RuntimeOperationAdmissibility{cat},
		}
		for _, item := range cov {
			m.ProofObligations = append(m.ProofObligations, runtimecontract.RuntimeSemanticProofObligation{
				CoverageWorkItemID:    item.ID,
				DeclarationRef:        runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID),
				RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindStateChange},
			})
		}
		m.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(m)
		if err := m.Validate(); err != nil {
			t.Fatalf("mkManifest.Validate: %v", err)
		}
		return m
	}
	mA := mkManifest(items[:1])
	docA := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: mA.Hash, DefinitionSeedHash: mA.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-a"},
	}
	mB := mkManifest(items[1:2])
	docB := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion: runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: mB.Hash, DefinitionSeedHash: mB.DefinitionSeedHash,
		PlanStep: runtimecontract.RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{"cwi-b"},
	}
	history := []runtimecontract.RuntimeSemanticPlanningGeneration{
		{
			RetiredAtStateRevision: 10,
			Reason:                 runtimecontract.RuntimeSemanticPlanningRetirementCatalogRefresh,
			Snapshot: runtimecontract.RuntimeSemanticPlanningLedger{
				SchemaVersion: runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: runtimecontract.RuntimeSemanticPlanningOrderAccepted,
				DefinitionSeedHash: mA.DefinitionSeedHash, Manifest: &mA, CoverageOrderDocument: &docA,
				Document: &docA, DocumentHash: runtimecontract.StableRuntimeSemanticPlanDocumentHash(docA),
			},
		},
		{
			RetiredAtStateRevision: 20,
			Reason:                 runtimecontract.RuntimeSemanticPlanningRetirementCatalogRefresh,
			Snapshot: runtimecontract.RuntimeSemanticPlanningLedger{
				SchemaVersion: runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent, Phase: runtimecontract.RuntimeSemanticPlanningOrderAccepted,
				DefinitionSeedHash: mB.DefinitionSeedHash, Manifest: &mB, CoverageOrderDocument: &docB,
				Document: &docB, DocumentHash: runtimecontract.StableRuntimeSemanticPlanDocumentHash(docB),
			},
		},
	}
	mAll := mkManifest(items)
	coverage := []runtimecontract.RuntimeCoverageItemFact{
		{ID: "cwi-a", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateReopened},
		{ID: "cwi-b", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateReopened},
		{ID: "cwi-co", State: runtimecontract.RuntimeCoverageItemStateOpen, CWIConvergenceState: runtimecontract.RuntimeCWIConvergenceStateReopened, PredecessorCarryover: &runtimecontract.RuntimePredecessorCarryoverProof{OriginRunID: "run-1"}},
	}
	orderDoc, compiledOrder, ok := runtimecontract.CompileRuntimeRetainedCoverageOrderWithCarryover(mAll, history, coverage)
	if !ok || compiledOrder == nil || compiledOrder.Rule != "retained_composed_ordinary_order" {
		t.Fatalf("expected composed retained order with carryover, got ok=%t compiled=%+v", ok, compiledOrder)
	}
	ledger := runtimecontract.RuntimeSemanticPlanningLedger{
		SchemaVersion:         runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:                 runtimecontract.RuntimeSemanticPlanningOrderAccepted,
		DefinitionSeedHash:    mAll.DefinitionSeedHash,
		Manifest:              &mAll,
		CompiledOrder:         compiledOrder,
		CoverageOrderDocument: &orderDoc,
		Document:              &orderDoc,
		DocumentHash:          runtimecontract.StableRuntimeSemanticPlanDocumentHash(orderDoc),
		History:               history,
	}
	if err := runtimecontract.ValidateRuntimeSemanticCarryoverCompiledOrderProvenance(ledger, coverage); err != nil {
		t.Fatalf("ValidateRuntimeSemanticCarryoverCompiledOrderProvenance: %v", err)
	}
	if err := runtimecontract.ValidateRuntimeSemanticCarryoverCompiledOrderProvenance(ledger, coverage[:2]); err == nil {
		t.Fatal("expected ValidateRuntimeSemanticCarryoverCompiledOrderProvenance to reject missing carryover provenance")
	}
}

func TestPlanRuntimePredecessorCarryoverAttachesActiveAndMultiHopValidationInputReview(t *testing.T) {
	cwIs := []common.CoverageWorkItemID{"cwi-1", "cwi-2"}
	buildPair := func() (RuntimeAggregate, RuntimeAggregate, runtimecontract.RuntimeSemanticPlanManifest, runtimecontract.RuntimeValidationInputReviewSubject, runtimecontract.RuntimeValidationInputReview) {
		predAgg := testCarryoverAggregateFixture(t, "run-1", "op-v1", cwIs, nil, nil, false)
		settlePredecessorCarryoverSourceCWI(&predAgg, "cwi-1", carryoverSHA256Hex("file-1"))
		currAgg := testCarryoverAggregateFixture(t, "run-2", "op-v1", cwIs, nil, nil, false)

		item := predAgg.Facts.DefinitionSeed.CoverageItems[0]
		declRef := runtimecontract.CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID)
		recipeID := "recipe/check"
		reqHash := carryoverSHA256Hex("req-cwi-1")
		inputBody := "package checks\nfunc TestOne(t *testing.T) {}\n"
		binding := runtimecontract.RuntimeValidationProofRequirementBinding{
			RequirementHash:    reqHash,
			DefinitionRevision: predAgg.Facts.DefinitionRevision,
			CoverageWorkItemID: "cwi-1",
			DeclarationRef:     declRef,
			ValidationRecipeID: recipeID,
			RequiredCheckRefs:  []string{"check-1"},
			CheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{{
				RequiredCheckRef:       "check-1",
				ObservationProtocolRef: "shell/go-test-json",
				NativeCheckRef:         "TestOne",
			}},
		}
		subject := runtimecontract.RuntimeValidationInputReviewSubject{
			ProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
			Files: []runtimecontract.RuntimeValidationInputReviewFile{{
				TargetRef:   "checks/input_test.go",
				Content:     inputBody,
				ContentHash: runtimecontract.RuntimeValidationInputContentHash(inputBody),
			}},
		}
		subject.Hash = runtimecontract.StableRuntimeValidationInputReviewSubjectHash(subject, binding)
		binding.InputReview = &subject
		review := runtimecontract.RuntimeValidationInputReview{
			SubjectHash: subject.Hash,
			Checks: []runtimecontract.RuntimeValidationInputCheckReview{{
				RequiredCheckRef: "check-1",
				Conclusion:       runtimecontract.RuntimeValidationInputConsistent,
				Reason:           "Consistent with original requirement.",
				InputTargetRefs:  []string{"checks/input_test.go"},
				Obligations: []runtimecontract.RuntimeValidationInputObligationReview{{
					CriterionText:   item.TargetText,
					Finding:         runtimecontract.RuntimeValidationInputCovered,
					Reason:          "Covered",
					InputTargetRefs: []string{"checks/input_test.go"},
				}},
			}},
		}
		cat := runtimecontract.RuntimeOperationAdmissibility{
			PrerequisiteID:   "semantic-shell-catalog",
			OwnerModuleID:    runtimecontract.RuntimeModuleShell,
			OperationKinds:   []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			TargetRefs:       []string{"file_cwi-1.go"},
			SelectorRefs:     []string{"shell/validation"},
			ConstraintRefs:   []string{"workspace-relative-path"},
			ObservedRevision: "rev-shell-1",
			OperationVariants: []runtimecontract.RuntimeOperationAdmissibilityVariant{{
				Kind:                  runtimecontract.RuntimeBlockKindManagedValidationSession,
				AllowedTargetPolicies: []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
				SelectorRefs:          []string{"shell/validation"},
				ConstraintRefs:        []string{"workspace-relative-path"},
			}},
			ValidationSurfaces: []runtimecontract.RuntimeValidationSurface{{
				ID:                       recipeID,
				OwnerModuleID:            runtimecontract.RuntimeModuleShell,
				OperationKind:            runtimecontract.RuntimeBlockKindManagedValidationSession,
				ProofRequirementBindings: []runtimecontract.RuntimeValidationProofRequirementBinding{binding},
			}},
			ValidationRecipes: []runtimecontract.RuntimeValidationRecipe{{
				ID:                     recipeID,
				AdapterRef:             "owner/review",
				Command:                "check",
				InputReviewProtocolRef: runtimecontract.RuntimeValidationInputReviewProtocol,
			}},
		}
		cat.SnapshotID = runtimecontract.StableRuntimeOperationAdmissibilitySnapshotID(cat)
		manifest := runtimecontract.RuntimeSemanticPlanManifest{
			SchemaVersion:             runtimecontract.RuntimeSemanticPlanManifestSchemaCurrent,
			WorkspaceID:               predAgg.Facts.WorkspaceID,
			RunID:                     predAgg.Facts.RunID,
			DefinitionRevision:        predAgg.Facts.DefinitionRevision,
			DefinitionSeedHash:        predAgg.Facts.DefinitionSeed.Hash,
			OperationContractRevision: runtimecontract.RuntimeOperationContractRevision(),
			CoverageItems:             []runtimecontract.RuntimeCoverageItem{item},
			AllowedOwnerModuleIDs:     []string{runtimecontract.RuntimeModuleShell},
			AllowedOperationKinds:     []string{runtimecontract.RuntimeBlockKindManagedValidationSession},
			AllowedTargetPolicies:     []runtimecontract.RuntimeOperationTargetPolicy{runtimecontract.RuntimeOperationTargetPolicyExactTarget},
			OwnerCatalogs:             []runtimecontract.RuntimeOperationAdmissibility{cat},
			ProofObligations: []runtimecontract.RuntimeSemanticProofObligation{{
				CoverageWorkItemID:    "cwi-1",
				DeclarationRef:        declRef,
				RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			}},
		}
		manifest.Hash = runtimecontract.StableRuntimeSemanticPlanManifestHash(manifest)
		return predAgg, currAgg, manifest, subject, review
	}

	// Subcase 1: Active top-level SemanticPlanning ledger (History == nil) attaches ValidationInputReview.
	predAgg, currAgg, manifest, subject, review := buildPair()
	batch := runtimecontract.RuntimeSemanticPlanBatch{
		BatchID:             "batch-1",
		Sequence:            0,
		ManifestHash:        manifest.Hash,
		DefinitionSeedHash:  manifest.DefinitionSeedHash,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"},
		State:               runtimecontract.RuntimeSemanticPlanBatchFeasibilityPending,
	}
	doc := runtimecontract.RuntimeSemanticPlanDocument{
		SchemaVersion:            runtimecontract.RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:             manifest.Hash,
		DefinitionSeedHash:       manifest.DefinitionSeedHash,
		PlanStep:                 runtimecontract.RuntimeSemanticPlanStepProofBatch,
		BatchID:                  batch.BatchID,
		BatchSequence:            0,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{"cwi-1"},
		Proposals: []runtimecontract.RuntimeSemanticProofProposal{{
			CoverageWorkItemID:    "cwi-1",
			OwnerModuleID:         runtimecontract.RuntimeModuleShell,
			OperationKind:         runtimecontract.RuntimeBlockKindManagedValidationSession,
			Target:                runtimecontract.RuntimeOperationTargetAuthorization{Policy: runtimecontract.RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"file_cwi-1.go"}},
			RequiredEvidenceKinds: []string{runtimecontract.EvidenceKindValidation},
			RequiredEffectScopes:  []runtimecontract.RuntimeEffectScope{runtimecontract.RuntimeEffectEphemeralSession},
			ValidationRecipeID:    "recipe/check",
			DeclarationRef:        manifest.ProofObligations[0].DeclarationRef,
			ValidationInputReview: &review,
		}},
	}.Normalized()
	batch.DocumentHash = runtimecontract.StableRuntimeSemanticPlanDocumentHash(doc)
	batch.Hash = runtimecontract.StableRuntimeSemanticPlanBatchHash(batch)
	predAgg.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{
		SchemaVersion:      runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:              runtimecontract.RuntimeSemanticPlanningSealed,
		DefinitionSeedHash: manifest.DefinitionSeedHash,
		Manifest:           &manifest,
		Batches:            []runtimecontract.RuntimeSemanticPlanBatch{batch},
		BatchDocuments:     []runtimecontract.RuntimeSemanticPlanDocument{doc},
	}
	plan1 := PlanRuntimePredecessorCarryover(testCarryoverRunRecord("run-1", "", &predAgg), testCarryoverRunRecord("run-2", "run-1", nil), predAgg, currAgg)
	if len(plan1.Candidates) != 1 || plan1.Candidates[0].ValidationInputReview == nil {
		t.Fatalf("expected active top-level ValidationInputReview to be attached, got candidates=%+v skipped=%+v", plan1.Candidates, plan1.SkippedItems)
	}
	if plan1.Candidates[0].ValidationInputReview.OriginRunID != "run-1" || plan1.Candidates[0].ValidationInputReview.SubjectHash != subject.Hash {
		t.Fatalf("unexpected active ValidationInputReview: %+v", plan1.Candidates[0].ValidationInputReview)
	}

	// Subcase 2: Predecessor re-validated via reused_carryover_review (Active == false, no direct LLM review)
	// preserves earlier OriginRunID ("run-0") even though candidate OriginRunID is "run-1".
	predAgg2, currAgg2, manifest2, _, _ := buildPair()
	carriedFromRun0 := plan1.Candidates[0].ValidationInputReview.Clone()
	carriedFromRun0.OriginRunID = "run-0"
	predAgg2.Facts.Coverage[0].PredecessorCarryover = &runtimecontract.RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-0",
		OriginRunID:              "run-0",
		PredecessorStateRevision: 5,
		PredecessorBindingID:     "bind-0",
		PredecessorBindingHash:   "hash-0",
		ValidationInputReview:    &carriedFromRun0,
		ReconciliationRequestID:  "req-0",
		ReconciliationBatchHash:  "batch-hash-0",
		FreshObservationRef:      "obs-0",
		VerifiedAtStateRevision:  2,
		Active:                   false,
	}
	predAgg2.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{
		SchemaVersion:      runtimecontract.RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:              runtimecontract.RuntimeSemanticPlanningSealed,
		DefinitionSeedHash: manifest2.DefinitionSeedHash,
		Manifest:           &manifest2,
	}
	plan2 := PlanRuntimePredecessorCarryover(testCarryoverRunRecord("run-1", "run-0", &predAgg2), testCarryoverRunRecord("run-2", "run-1", nil), predAgg2, currAgg2)
	if len(plan2.Candidates) != 1 || plan2.Candidates[0].ValidationInputReview == nil {
		t.Fatalf("expected multi-hop ValidationInputReview from run-0 to be preserved, got candidates=%+v skipped=%+v", plan2.Candidates, plan2.SkippedItems)
	}
	if plan2.Candidates[0].OriginRunID != "run-1" || plan2.Candidates[0].ValidationInputReview.OriginRunID != "run-0" {
		t.Fatalf("expected candidate OriginRunID=run-1 and review OriginRunID=run-0, got cand=%q review=%q",
			plan2.Candidates[0].OriginRunID, plan2.Candidates[0].ValidationInputReview.OriginRunID)
	}
}
