package runtime

import (
	"context"
	"fmt"
	"slices"
	"strings"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type RuntimePredecessorCarryoverCandidate struct {
	CoverageWorkItemID          common.CoverageWorkItemID
	PredecessorRow              runtimecontract.RuntimeCoverageItemFact
	PredecessorBinding          runtimecontract.CoverageEvidenceBinding
	ReboundFocus                runtimecontract.CoverageFocus
	ReboundBinding              runtimecontract.CoverageEvidenceBinding
	ReboundRef                  runtimecontract.RuntimeCWIBindingRef
	OriginRunID                 common.RunID
	ValidationSource            *runtimecontract.RuntimeOperationExecutionContext
	ValidationSourceReceiptHash string
	OwnerReceiptProof           *runtimecontract.RuntimeCarryoverOwnerReceiptProof
	ValidationInputReview       *runtimecontract.RuntimeCarryoverValidationInputReviewProof
	HistoricalAcceptance        *runtimecontract.RuntimeHistoricalAcceptanceSource
	ExpectedFileDigests         []runtimecontract.RuntimeCarryoverFileDigest
}

type RuntimePredecessorCarryoverPlan struct {
	PredecessorRunID                   common.RunID
	PredecessorStateRevision           uint64
	PredecessorStateChangeSatisfied    bool
	PredecessorStateChangeSourceCWIIDs []common.CoverageWorkItemID
	Candidates                         []RuntimePredecessorCarryoverCandidate
	SkippedItems                       []runtimecontract.RuntimePredecessorCarryoverSkippedItem
	Request                            *runtimecontract.RuntimeCWIReconciliationRequest
}

type RuntimePredecessorCarryoverObservation struct {
	PredecessorRunID                   common.RunID
	PredecessorStateRevision           uint64
	PredecessorStateChangeSatisfied    bool
	PredecessorStateChangeSourceCWIIDs []common.CoverageWorkItemID
	RequestID                          string
	ReconciliationRequest              *runtimecontract.RuntimeCWIReconciliationRequest
	ReconciliationBatch                *runtimecontract.RuntimeCWIReconciliationBatch
	Candidates                         []RuntimePredecessorCarryoverCandidate
	SkippedItems                       []runtimecontract.RuntimePredecessorCarryoverSkippedItem
}

// PlanRuntimePredecessorCarryover deterministically selects settled CWIs from
// the immediate predecessor Run that have exact spec/contract parity, valid
// owner-fingerprint inputs, and closed prerequisite dependencies.
func PlanRuntimePredecessorCarryover(
	predecessorRun *runmodel.Run,
	currentRun *runmodel.Run,
	predecessorAggregate RuntimeAggregate,
	currentAggregate RuntimeAggregate,
) RuntimePredecessorCarryoverPlan {
	predecessorFacts := predecessorAggregate.Facts.Normalized()
	currentFacts := currentAggregate.Facts.Normalized()
	stateChangeSourceCWIs := extractPredecessorStateChangeSourceCWIs(predecessorFacts)
	plan := RuntimePredecessorCarryoverPlan{
		PredecessorRunID:                   predecessorFacts.RunID,
		PredecessorStateRevision:           predecessorAggregate.StateRevision,
		PredecessorStateChangeSatisfied:    predecessorFacts.StateChange.Normalized().SatisfiesRequirement() || len(stateChangeSourceCWIs) > 0,
		PredecessorStateChangeSourceCWIIDs: stateChangeSourceCWIs,
	}
	skipAll := func(code, reason string) RuntimePredecessorCarryoverPlan {
		for _, row := range currentFacts.Coverage {
			plan.SkippedItems = append(plan.SkippedItems, runtimecontract.RuntimePredecessorCarryoverSkippedItem{
				CoverageWorkItemID: row.ID,
				ReasonCode:         code,
				Reason:             reason,
			})
		}
		return plan
	}
	if predecessorRun == nil || currentRun == nil || predecessorRun.RuntimeState == nil {
		return skipAll("predecessor_unavailable", "predecessor run runtime state is unavailable")
	}
	if predecessorRun.ID == currentRun.ID || predecessorRun.WorkspaceID != currentRun.WorkspaceID {
		return skipAll("predecessor_scope_mismatch", "predecessor run belongs to a different workspace or run")
	}
	if strings.TrimSpace(string(predecessorRun.GoalID)) == "" ||
		predecessorRun.GoalID != currentRun.GoalID ||
		predecessorRun.DoDID != currentRun.DoDID ||
		predecessorRun.DefinitionRevision != currentRun.DefinitionRevision ||
		predecessorRun.StartupInputHash != currentRun.StartupInputHash ||
		predecessorFacts.DefinitionRevision != currentFacts.DefinitionRevision {
		return skipAll("definition_or_startup_changed", "workspace goal, DoD, definition revision, or startup input changed")
	}

	currentFocusByCWI := mapPendingRuntimeFocusesByCWI(currentFacts)
	predFocusByCWI := mapAllRuntimeFocusesByCWI(predecessorFacts)
	predCompletedFocusByCWI := mapCompletedRuntimeFocusesByCWI(predecessorFacts)
	candidatesByID := make(map[common.CoverageWorkItemID]RuntimePredecessorCarryoverCandidate)
	skippedByID := make(map[common.CoverageWorkItemID]runtimecontract.RuntimePredecessorCarryoverSkippedItem)
	skipItem := func(id common.CoverageWorkItemID, code, reason string) {
		skippedByID[id] = runtimecontract.RuntimePredecessorCarryoverSkippedItem{
			CoverageWorkItemID: id,
			ReasonCode:         code,
			Reason:             reason,
		}
	}

	for _, predRow := range predecessorFacts.Coverage {
		id := predRow.ID
		histSource, isHist := predRow.HistoricalAcceptanceSource()
		if isHist {
			openBound := predRow.State == runtimecontract.RuntimeCoverageItemStateOpen && predRow.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateBound
			settledAccepted := predRow.State == runtimecontract.RuntimeCoverageItemStateSatisfied && predRow.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateSettled
			if (!openBound && !settledAccepted) || predRow.CurrentBindingRef == nil {
				skipItem(id, "historical_behavior_incomplete", "historical behavior item was not completed or bound in predecessor run")
				continue
			}
			if ok, code, reason := runtimecontract.RuntimeCWIContractParityForCarryover(predecessorFacts, currentFacts, id); !ok {
				skipItem(id, code, reason)
				continue
			}
			if _, completedInPred := predCompletedFocusByCWI[id]; !completedInPred {
				skipItem(id, "historical_behavior_incomplete", "historical behavior focus did not finish execution in predecessor run")
				continue
			}
			currFocus, currFocusOK := currentFocusByCWI[id]
			if !currFocusOK {
				skipItem(id, "current_focus_missing", "current run has no focus entry for coverage work item")
				continue
			}
			predFocus, predFocusOK := predFocusByCWI[id]
			if !predFocusOK {
				skipItem(id, "predecessor_focus_missing", "predecessor run has no focus entry for coverage work item")
				continue
			}
			prevBinding, bindingOK := coverageBindingForRuntimeCWI(predFocus, id)
			if !bindingOK || prevBinding.HistoricalAcceptance == nil {
				skipItem(id, "predecessor_binding_missing", "predecessor run has no sealed historical coverage binding")
				continue
			}
			prevRef := predRow.CurrentBindingRef.Normalized()
			expectedRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(prevBinding, prevRef.SemanticManifestHash)
			if !runtimecontract.SameRuntimeCWIBindingRef(prevRef, expectedRef) {
				skipItem(id, "predecessor_binding_mismatch", "predecessor current binding ref does not match focus binding")
				continue
			}
			if !carryoverBindingOperationKindsSupported(prevBinding) {
				skipItem(id, "operation_kind_unsupported", "current binary no longer supports one or more predecessor operation kinds")
				continue
			}
			if err := histSource.Validate(id); err != nil || currentFacts.DefinitionSeed.SourceObligations == nil ||
				histSource.InventoryHash != currentFacts.DefinitionSeed.SourceObligations.Hash {
				skipItem(id, "historical_source_mismatch", "historical behavior acceptance source does not match current definition seed")
				continue
			}
			digests := extractCarryoverExpectedFileDigests(predecessorAggregate, predRow, prevBinding)
			if len(digests) == 0 {
				skipItem(id, "historical_behavior_digests_missing", "historical behavior deliverable has no owner-verified file digests")
				continue
			}
			originRunID := predecessorFacts.RunID
			if predRow.PredecessorCarryover != nil && predRow.PredecessorCarryover.Active && predRow.PredecessorCarryover.OriginRunID != "" {
				originRunID = predRow.PredecessorCarryover.OriginRunID
			}
			reboundFocus, reboundBinding, reboundRef := rebindCarryoverFocusAndBinding(currentFacts, predFocus, currFocus, prevBinding, prevRef)
			if err := validateCarryoverReboundFocus(reboundFocus, currentFacts.DefinitionRevision); err != nil {
				skipItem(id, "rebound_binding_invalid", err.Error())
				continue
			}
			srcCopy := *histSource
			candidatesByID[id] = RuntimePredecessorCarryoverCandidate{
				CoverageWorkItemID:   id,
				PredecessorRow:       predRow,
				PredecessorBinding:   prevBinding,
				ReboundFocus:         reboundFocus,
				ReboundBinding:       reboundBinding,
				ReboundRef:           reboundRef,
				OriginRunID:          originRunID,
				HistoricalAcceptance: &srcCopy,
				ExpectedFileDigests:  digests,
			}
			continue
		}
		if predRow.State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
			predRow.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled ||
			predRow.CurrentBindingRef == nil {
			skipItem(id, "predecessor_not_settled", "coverage work item was not satisfied and settled in predecessor run")
			continue
		}
		if ok, code, reason := runtimecontract.RuntimeCWIContractParityForCarryover(predecessorFacts, currentFacts, id); !ok {
			skipItem(id, code, reason)
			continue
		}
		currFocus, currFocusOK := currentFocusByCWI[id]
		if !currFocusOK {
			skipItem(id, "current_focus_missing", "current run has no focus entry for coverage work item")
			continue
		}
		predFocus, predFocusOK := predFocusByCWI[id]
		if !predFocusOK {
			skipItem(id, "predecessor_focus_missing", "predecessor run has no focus entry for coverage work item")
			continue
		}
		prevBinding, bindingOK := coverageBindingForRuntimeCWI(predFocus, id)
		if !bindingOK {
			skipItem(id, "predecessor_binding_missing", "predecessor run has no sealed coverage evidence binding")
			continue
		}
		prevRef := predRow.CurrentBindingRef.Normalized()
		expectedRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(prevBinding, prevRef.SemanticManifestHash)
		if !runtimecontract.SameRuntimeCWIBindingRef(prevRef, expectedRef) {
			skipItem(id, "predecessor_binding_mismatch", "predecessor current binding ref does not match focus binding")
			continue
		}
		if !carryoverBindingOperationKindsSupported(prevBinding) {
			skipItem(id, "operation_kind_unsupported", "current binary no longer supports one or more predecessor operation kinds")
			continue
		}

		validationSource, validationReceiptHash, originRunID, valErr := ReconciliationValidationResultSourceWithOrigin(predecessorAggregate, runtimecontract.RuntimeCWIReconciliationBindingRef{
			CoverageWorkItemID: id,
			BindingID:          prevBinding.ID,
			BindingHash:        prevBinding.Hash,
		})
		if valErr != nil {
			skipItem(id, "validation_source_invalid", valErr.Error())
			continue
		}
		if originRunID == "" {
			if predRow.PredecessorCarryover != nil && predRow.PredecessorCarryover.Active && predRow.PredecessorCarryover.OriginRunID != "" {
				originRunID = predRow.PredecessorCarryover.OriginRunID
			} else {
				originRunID = predecessorFacts.RunID
			}
		}
		digests := extractCarryoverExpectedFileDigests(predecessorAggregate, predRow, prevBinding)
		var carriedReview *runtimecontract.RuntimeCarryoverValidationInputReviewProof
		if review, ok := runtimecontract.ExtractRuntimeCarryoverValidationInputReviewProof(
			terminalMaterialSource(predecessorAggregate),
			id,
			prevBinding.DeclarationRef,
		); ok && review != nil {
			carriedReview = review
		}

		reboundFocus, reboundBinding, reboundRef := rebindCarryoverFocusAndBinding(currentFacts, predFocus, currFocus, prevBinding, prevRef)
		if err := validateCarryoverReboundFocus(reboundFocus, currentFacts.DefinitionRevision); err != nil {
			skipItem(id, "rebound_binding_invalid", err.Error())
			continue
		}
		candidatesByID[id] = RuntimePredecessorCarryoverCandidate{
			CoverageWorkItemID:          id,
			PredecessorRow:              predRow,
			PredecessorBinding:          prevBinding,
			ReboundFocus:                reboundFocus,
			ReboundBinding:              reboundBinding,
			ReboundRef:                  reboundRef,
			OriginRunID:                 originRunID,
			ValidationSource:            cloneOperationExecutionContextPtr(validationSource),
			ValidationSourceReceiptHash: validationReceiptHash,
			ValidationInputReview:       carriedReview,
			ExpectedFileDigests:         digests,
		}
	}

	// Historical behavior handoffs stay bound/open until their ordinary
	// acceptance consumer independently validates them in the successor Run.
	for _, cand := range candidatesByID {
		if cand.HistoricalAcceptance == nil {
			continue
		}
		consumerID := cand.HistoricalAcceptance.AcceptanceCoverageWorkItemID
		if _, present := candidatesByID[consumerID]; present {
			delete(candidatesByID, consumerID)
			skipItem(consumerID, "historical_acceptance_consumer_revalidates", "ordinary acceptance consumer must revalidate historical handoff in current run")
		}
	}
	// Terminal owner receipt proof rules (referencing upstream receipt sources) may
	// carry over when the predecessor provides a verified OwnerReceiptProof and
	// owner-verified ExpectedFileDigests, avoiding unnecessary re-execution of
	// root state_change CWIs that would cascade-reopen dependent validations.
	predecessorRecord := terminalMaterialSource(predecessorAggregate)
	for id, rules := range carryoverTerminalReceiptRulesByCWI(currentFacts) {
		cand, present := candidatesByID[id]
		if !present {
			continue
		}
		if len(cand.ExpectedFileDigests) == 0 {
			delete(candidatesByID, id)
			skipItem(id, "terminal_receipt_source_digests_missing", "terminal owner receipt carryover requires owner-verified file digests")
			continue
		}
		proof, err := runtimecontract.ExtractRuntimeCarryoverOwnerReceiptProof(predecessorRecord, id, rules)
		if err != nil || proof == nil {
			delete(candidatesByID, id)
			reason := "predecessor lacks verified terminal owner receipt proof"
			if err != nil {
				reason = fmt.Sprintf("predecessor lacks verified terminal owner receipt proof: %v", err)
			}
			skipItem(id, "terminal_receipt_source_proof_missing", reason)
			continue
		}
		cand.OwnerReceiptProof = proof
		candidatesByID[id] = cand
	}
	// Terminal snapshot proof rules bind a post_terminal_delivery proof to
	// current-run leaf operation receipts and ValidationInputReview records.
	// Those leaf proof-source CWIs must execute in the current Run rather than
	// be settled solely from predecessor carryover.
	for sourceID := range carryoverTerminalProofCurrentSourceCWIs(currentFacts) {
		if _, present := candidatesByID[sourceID]; present {
			delete(candidatesByID, sourceID)
			skipItem(sourceID, "terminal_proof_source_requires_current_execution", "terminal delivery proof rule requires a current-run owner operation receipt")
		}
	}

	// Enforce topological prerequisite prefix closure: any CWI with an un-admitted
	// prerequisite cannot enter the carryover verification batch.
	admitted := filterCarryoverPrerequisiteClosure(currentFacts.Coverage, candidatesByID, skippedByID, "prerequisite_not_carried_over", "one or more prerequisite coverage items are not eligible for carryover")

	for _, row := range currentFacts.Coverage {
		if cand, ok := admitted[row.ID]; ok {
			plan.Candidates = append(plan.Candidates, cand)
		} else if skipped, ok := skippedByID[row.ID]; ok {
			plan.SkippedItems = append(plan.SkippedItems, skipped)
		}
	}
	if len(plan.Candidates) > 0 {
		reboundFocuses := make([]runtimecontract.CoverageFocus, 0, len(plan.Candidates))
		for _, cand := range plan.Candidates {
			reboundFocuses = append(reboundFocuses, cand.ReboundFocus)
		}
		contract, err := runtimecontract.CompileRuntimeCWIReconciliationContract(currentFacts.DefinitionRevision, reboundFocuses)
		if err != nil {
			// Should not happen because each ReboundFocus already passed ValidateCoverageEvidenceBindingsForFocus.
			for _, cand := range plan.Candidates {
				plan.SkippedItems = append(plan.SkippedItems, runtimecontract.RuntimePredecessorCarryoverSkippedItem{
					CoverageWorkItemID: cand.CoverageWorkItemID,
					ReasonCode:         "reconciliation_contract_invalid",
					Reason:             err.Error(),
				})
			}
			plan.Candidates = nil
			return plan
		}
		baselineRev, baselineRef := carryoverReconciliationBaseline(currentFacts)
		reqID := fmt.Sprintf("runtime-carryover/%s/%s/from/%s", currentFacts.WorkspaceID, currentFacts.RunID, predecessorFacts.RunID)
		req := runtimecontract.RuntimeCWIReconciliationRequest{
			RequestID:                 reqID,
			WorkspaceID:               currentFacts.WorkspaceID,
			RunID:                     currentFacts.RunID,
			Scope:                     runtimecontract.RuntimeCWIReconciliationScopeWorkspaceFull,
			DefinitionRevision:        currentFacts.DefinitionRevision,
			BindingSetHash:            contract.BindingSetHash,
			Bindings:                  contract.Bindings,
			WorkspaceBaselineRevision: baselineRev,
			WorkspaceBaselineRef:      baselineRef,
			Generation:                1,
		}
		plan.Request = &req
	}
	return plan
}

func (c *authorityComponent) commitPredecessorCarryover(
	ctx context.Context,
	workspaceID common.WorkspaceID,
	runID common.RunID,
	obs RuntimePredecessorCarryoverObservation,
) (RuntimeAggregate, bool, error) {
	if c == nil || c.repository == nil || workspaceID == "" || runID == "" || obs.PredecessorRunID == "" {
		return RuntimeAggregate{}, false, common.ErrInvalidArgument
	}
	aggregate, err := c.load(ctx, workspaceID, runID)
	if err != nil {
		return RuntimeAggregate{}, false, err
	}
	if aggregate.PredecessorCarryover != nil && aggregate.PredecessorCarryover.Phase == runtimecontract.RuntimePredecessorCarryoverPhaseCompleted {
		return aggregate, false, nil
	}
	if aggregate.StateRevision != 1 || aggregate.ActiveDispatch != nil || len(aggregate.CompletedDispatches) != 0 ||
		aggregate.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired {
		return RuntimeAggregate{}, false, fmt.Errorf("%w: predecessor carryover may only commit at initial activation state", common.ErrConflict)
	}
	if aggregate.Facts.WorkspaceID != workspaceID || aggregate.Facts.RunID != runID {
		return RuntimeAggregate{}, false, fmt.Errorf("%w: predecessor carryover scope mismatch", common.ErrConflict)
	}

	candidatesByID := make(map[common.CoverageWorkItemID]RuntimePredecessorCarryoverCandidate, len(obs.Candidates))
	for _, cand := range obs.Candidates {
		candidatesByID[cand.CoverageWorkItemID] = cand
	}
	skippedByID := make(map[common.CoverageWorkItemID]runtimecontract.RuntimePredecessorCarryoverSkippedItem, len(obs.SkippedItems))
	for _, item := range obs.SkippedItems {
		item = item.Normalized()
		if item.CoverageWorkItemID != "" {
			skippedByID[item.CoverageWorkItemID] = item
		}
	}

	batchHash := ""
	obsRefByCWI := make(map[common.CoverageWorkItemID]string, len(obs.Candidates))
	if len(obs.Candidates) > 0 {
		if obs.ReconciliationRequest == nil || obs.ReconciliationBatch == nil {
			return RuntimeAggregate{}, false, fmt.Errorf("%w: predecessor carryover candidates require reconciliation request and batch", common.ErrConflict)
		}
		req := obs.ReconciliationRequest.Normalized()
		batch := obs.ReconciliationBatch.Clone()
		if req.WorkspaceID != workspaceID || req.RunID != runID || req.RequestID != strings.TrimSpace(obs.RequestID) {
			return RuntimeAggregate{}, false, fmt.Errorf("%w: predecessor carryover reconciliation request scope mismatch", common.ErrConflict)
		}
		if err := batch.ValidateForRequest(req); err != nil {
			return RuntimeAggregate{}, false, err
		}
		if batch.Hash != runtimecontract.StableRuntimeCWIReconciliationBatchHash(batch) {
			return RuntimeAggregate{}, false, fmt.Errorf("%w: predecessor carryover batch hash mismatch", common.ErrConflict)
		}
		batchHash = batch.Hash
		for _, binding := range req.Bindings {
			cand, ok := candidatesByID[binding.CoverageWorkItemID]
			if !ok || cand.ReboundBinding.ID != binding.BindingID || cand.ReboundBinding.Hash != binding.BindingHash {
				return RuntimeAggregate{}, false, fmt.Errorf("%w: predecessor carryover binding %q differs from candidate plan", common.ErrConflict, binding.BindingID)
			}
			comparison := compareRuntimeReconciliationBinding(binding, batch)
			if !comparison.AllOwnersSatisfied {
				reason := strings.TrimSpace(comparison.UnsatisfiedReason)
				if reason == "" {
					reason = "capability owner observation was not satisfied"
				}
				delete(candidatesByID, binding.CoverageWorkItemID)
				skippedByID[binding.CoverageWorkItemID] = runtimecontract.RuntimePredecessorCarryoverSkippedItem{
					CoverageWorkItemID: binding.CoverageWorkItemID,
					ReasonCode:         "owner_verification_failed",
					Reason:             reason,
				}
				continue
			}
			obsRefByCWI[binding.CoverageWorkItemID] = comparison.ObservationRef
		}
	}

	admitted := filterCarryoverPrerequisiteClosure(
		aggregate.Facts.Coverage,
		candidatesByID,
		skippedByID,
		"prerequisite_verification_failed",
		"prerequisite coverage item failed carryover owner verification",
	)

	expectedRevision := aggregate.StateRevision
	nextRevision := expectedRevision + 1

	admittedIDs := make([]common.CoverageWorkItemID, 0, len(admitted))
	if len(admitted) > 0 {
		currentFocuses := append([]runtimecontract.CoverageFocus{aggregate.Facts.Focus}, aggregate.Facts.RemainingFocuses...)
		openFocuses := make([]runtimecontract.CoverageFocus, 0, len(currentFocuses))
		settledFocuses := make([]runtimecontract.CoverageFocus, 0, len(admitted))
		for _, focus := range currentFocuses {
			focus = focus.Normalized()
			if len(focus.CoverageWorkItemIDs) != 1 {
				return RuntimeAggregate{}, false, fmt.Errorf("%w: carryover requires single-CWI focuses", common.ErrConflict)
			}
			id := focus.CoverageWorkItemIDs[0]
			cand, ok := admitted[id]
			if !ok {
				openFocuses = append(openFocuses, focus)
				continue
			}
			reboundFocus := cand.ReboundFocus.Normalized()
			if err := validateCarryoverReboundFocus(reboundFocus, aggregate.Facts.DefinitionRevision); err != nil {
				return RuntimeAggregate{}, false, err
			}
			settledFocuses = append(settledFocuses, reboundFocus)
		}

		for i := range aggregate.Facts.Coverage {
			row := &aggregate.Facts.Coverage[i]
			cand, ok := admitted[row.ID]
			if !ok {
				continue
			}
			admittedIDs = append(admittedIDs, row.ID)
			ref := cand.ReboundRef.Clone()
			var histCopy *runtimecontract.RuntimeHistoricalAcceptanceSource
			if cand.HistoricalAcceptance != nil {
				copied := *cand.HistoricalAcceptance
				histCopy = &copied
				row.State = runtimecontract.RuntimeCoverageItemStateOpen
				row.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateBound
				row.LastAssessmentID = ""
				row.EvidenceRefs = nil
				row.HistoricalBehavior = nil
				row.HistoricalAcceptanceProofs = nil
			} else {
				row.State = runtimecontract.RuntimeCoverageItemStateSatisfied
				row.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
				row.LastAssessmentID = carryoverAssessmentID(obs.PredecessorRunID, cand.PredecessorRow.LastAssessmentID)
				if ref := strings.TrimSpace(obsRefByCWI[row.ID]); ref != "" {
					row.EvidenceRefs = []string{ref}
				}
			}
			row.CurrentBindingRef = &ref
			row.BindingLineage = []runtimecontract.RuntimeCWIBindingRef{ref}
			row.FocusID = cand.ReboundFocus.ID
			row.PredecessorCarryover = &runtimecontract.RuntimePredecessorCarryoverProof{
				PredecessorRunID:            obs.PredecessorRunID,
				OriginRunID:                 cand.OriginRunID,
				PredecessorStateRevision:    obs.PredecessorStateRevision,
				PredecessorBindingID:        cand.PredecessorBinding.ID,
				PredecessorBindingHash:      cand.PredecessorBinding.Hash,
				PredecessorAssessmentID:     cand.PredecessorRow.LastAssessmentID,
				PredecessorEvidenceRefs:     append([]string(nil), cand.PredecessorRow.EvidenceRefs...),
				ValidationSource:            cloneOperationExecutionContextPtr(cand.ValidationSource),
				ValidationSourceReceiptHash: cand.ValidationSourceReceiptHash,
				OwnerReceiptProof:           runtimecontract.CloneRuntimeCarryoverOwnerReceiptProof(cand.OwnerReceiptProof),
				ValidationInputReview:       runtimecontract.CloneRuntimeCarryoverValidationInputReviewProof(cand.ValidationInputReview),
				HistoricalAcceptance:        histCopy,
				ExpectedFileDigests:         runtimecontract.CloneRuntimeCarryoverFileDigests(cand.ExpectedFileDigests),
				ReconciliationRequestID:     obs.RequestID,
				ReconciliationBatchHash:     batchHash,
				FreshObservationRef:         obsRefByCWI[row.ID],
				VerifiedAtStateRevision:     nextRevision,
				Active:                      true,
			}
		}

		var installed runtimecontract.RuntimeFacts
		var installErr error
		if len(openFocuses) > 0 {
			installed, installErr = installRuntimeCWIFocusProjection(aggregate.Facts, openFocuses[0], openFocuses[1:], settledFocuses)
		} else {
			lastIdx := len(settledFocuses) - 1
			installed, installErr = installRuntimeCWIFocusProjection(aggregate.Facts, settledFocuses[lastIdx], nil, settledFocuses[:lastIdx])
		}
		if installErr != nil {
			return RuntimeAggregate{}, false, installErr
		}
		contract, err := canonicalRuntimeCWIReconciliationContract(installed)
		if err != nil {
			return RuntimeAggregate{}, false, err
		}
		installed.ReconciliationContract = contract

		if installed.StateChange.Required && !installed.StateChange.Satisfied && obs.PredecessorStateChangeSatisfied {
			if len(obs.PredecessorStateChangeSourceCWIIDs) > 0 {
				sourceSet := make(map[common.CoverageWorkItemID]struct{}, len(obs.PredecessorStateChangeSourceCWIIDs))
				for _, id := range obs.PredecessorStateChangeSourceCWIIDs {
					sourceSet[id] = struct{}{}
				}
				proven := make([]common.CoverageWorkItemID, 0, len(sourceSet))
				for _, row := range installed.Coverage {
					if _, isSource := sourceSet[row.ID]; !isSource {
						continue
					}
					if _, isAdmitted := admitted[row.ID]; !isAdmitted {
						continue
					}
					proven = append(proven, row.ID)
				}
				if len(proven) > 0 && (len(installed.StateChange.CoverageWorkItemIDs) == 0 || coverageIDsIntersect(installed.StateChange.CoverageWorkItemIDs, proven)) {
					installed.StateChange.Satisfied = true
					if reqID := strings.TrimSpace(obs.RequestID); reqID != "" {
						for _, id := range proven {
							installed.StateChange.EvidenceRefs = append(installed.StateChange.EvidenceRefs, fmt.Sprintf("carryover/%s/cwi/%s", reqID, id))
						}
					}
					installed.StateChange.LastEvidenceRevision = fmt.Sprintf("carryover/rev/%d", nextRevision)
					installed.StateChange = installed.StateChange.Normalized()
				}
			} else if carryoverSatisfiesStateChangeLedger(installed, admitted, len(openFocuses) == 0) {
				installed.StateChange.Satisfied = true
				if reqID := strings.TrimSpace(obs.RequestID); reqID != "" {
					installed.StateChange.EvidenceRefs = append(installed.StateChange.EvidenceRefs, "carryover/"+reqID)
				}
				installed.StateChange.LastEvidenceRevision = fmt.Sprintf("carryover/rev/%d", nextRevision)
				installed.StateChange = installed.StateChange.Normalized()
			}
		}
		aggregate.Facts = installed
	}

	skippedList := make([]runtimecontract.RuntimePredecessorCarryoverSkippedItem, 0, len(skippedByID))
	for _, row := range aggregate.Facts.Coverage {
		if _, ok := admitted[row.ID]; ok {
			continue
		}
		if item, found := skippedByID[row.ID]; found {
			skippedList = append(skippedList, item)
		}
	}

	aggregate.PredecessorCarryover = &runtimecontract.RuntimePredecessorCarryoverLedger{
		Phase:                       runtimecontract.RuntimePredecessorCarryoverPhaseCompleted,
		PredecessorRunID:            obs.PredecessorRunID,
		RequestID:                   obs.RequestID,
		BatchHash:                   batchHash,
		AdmittedCoverageWorkItemIDs: admittedIDs,
		SkippedItems:                skippedList,
		VerifiedAtStateRevision:     nextRevision,
	}

	facts, decision, reduceErr := reduceRuntimeAggregateWithDirective(aggregate, aggregate.Facts, &aggregate.Decision.AuthoritySnapshot)
	if reduceErr != nil {
		return RuntimeAggregate{}, false, reduceErr
	}
	aggregate.Facts = facts
	aggregate.Decision = decision
	aggregate.StateRevision = nextRevision
	if err := c.transitions.Commit(ctx, aggregate, expectedRevision); err != nil {
		return RuntimeAggregate{}, false, err
	}
	return aggregate, true, nil
}

func carryoverSatisfiesStateChangeLedger(
	facts runtimecontract.RuntimeFacts,
	admitted map[common.CoverageWorkItemID]RuntimePredecessorCarryoverCandidate,
	allAdmitted bool,
) bool {
	if allAdmitted {
		return true
	}
	activeCarryoverIDs := make(map[common.CoverageWorkItemID]struct{}, len(admitted))
	for id := range admitted {
		activeCarryoverIDs[id] = struct{}{}
	}
	return carryoverCoversStateChangeLedger(facts, activeCarryoverIDs, allAdmitted)
}

func carryoverCoversStateChangeLedger(
	facts runtimecontract.RuntimeFacts,
	activeCarryoverIDs map[common.CoverageWorkItemID]struct{},
	allAdmitted bool,
) bool {
	if allAdmitted {
		return true
	}
	stateChangeCWIs := requiredStateChangeCWIIDs(facts)
	if len(stateChangeCWIs) > 0 {
		for _, id := range stateChangeCWIs {
			if _, ok := activeCarryoverIDs[id]; !ok {
				return false
			}
		}
		if len(facts.StateChange.CoverageWorkItemIDs) == 0 {
			return true
		}
		return coverageIDsIntersect(facts.StateChange.CoverageWorkItemIDs, stateChangeCWIs)
	}
	if len(facts.StateChange.CoverageWorkItemIDs) == 0 {
		return false
	}
	for _, id := range facts.StateChange.CoverageWorkItemIDs {
		if _, ok := activeCarryoverIDs[id]; !ok {
			return false
		}
	}
	return true
}

func extractPredecessorStateChangeSourceCWIs(predecessorFacts runtimecontract.RuntimeFacts) []common.CoverageWorkItemID {
	seen := make(map[common.CoverageWorkItemID]struct{})
	var out []common.CoverageWorkItemID
	addID := func(id common.CoverageWorkItemID) {
		id = common.CoverageWorkItemID(strings.TrimSpace(string(id)))
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}

	acceptedByID := make(map[string]runtimecontract.EvidenceFact, len(predecessorFacts.Evidence.Accepted))
	for _, ev := range predecessorFacts.Evidence.Accepted {
		if ev.Kind != runtimecontract.EvidenceKindStateChange {
			continue
		}
		evID := strings.TrimSpace(string(ev.ID))
		if evID != "" {
			acceptedByID[evID] = ev
		}
	}
	for _, ref := range predecessorFacts.StateChange.EvidenceRefs {
		trimmed := strings.TrimSpace(ref)
		if ev, ok := acceptedByID[trimmed]; ok {
			for _, id := range ev.CoverageWorkItemIDs {
				addID(id)
			}
		}
	}
	for _, id := range extractCarryoverStateChangeRefCWIIDs(predecessorFacts.StateChange.EvidenceRefs) {
		addID(id)
	}

	predByID := runtimeCoverageByID(predecessorFacts.Coverage)
	for _, id := range requiredStateChangeCWIIDs(predecessorFacts) {
		row, ok := predByID[id]
		if !ok || row.PredecessorCarryover == nil || !row.PredecessorCarryover.Active || len(row.PredecessorCarryover.ExpectedFileDigests) == 0 {
			continue
		}
		addID(row.ID)
	}
	return out
}

func carryoverStateChangeRefCWIID(ref string) (common.CoverageWorkItemID, bool) {
	trimmed := strings.TrimSpace(ref)
	if !strings.HasPrefix(trimmed, "carryover/") {
		return "", false
	}
	rest := strings.TrimPrefix(trimmed, "carryover/")
	idx := strings.LastIndex(rest, "/cwi/")
	if idx <= 0 {
		return "", false
	}
	cwiID := strings.TrimSpace(rest[idx+len("/cwi/"):])
	if cwiID == "" {
		return "", false
	}
	return common.CoverageWorkItemID(cwiID), true
}

func extractCarryoverStateChangeRefCWIIDs(refs []string) []common.CoverageWorkItemID {
	if len(refs) == 0 {
		return nil
	}
	seen := make(map[common.CoverageWorkItemID]struct{}, len(refs))
	var out []common.CoverageWorkItemID
	for _, ref := range refs {
		id, ok := carryoverStateChangeRefCWIID(ref)
		if !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func requiredStateChangeCWIIDs(facts runtimecontract.RuntimeFacts) []common.CoverageWorkItemID {
	focusByCWI := mapAllRuntimeFocusesByCWI(facts)
	seen := make(map[common.CoverageWorkItemID]struct{}, len(facts.Coverage))
	out := make([]common.CoverageWorkItemID, 0, len(facts.Coverage))
	for _, row := range facts.Coverage {
		if row.ID == "" {
			continue
		}
		if _, dup := seen[row.ID]; dup {
			continue
		}
		focus, ok := focusByCWI[row.ID]
		if ok && slices.Contains(focus.RequiredEvidenceKinds, runtimecontract.EvidenceKindStateChange) {
			seen[row.ID] = struct{}{}
			out = append(out, row.ID)
		}
	}
	return out
}

func filterCarryoverPrerequisiteClosure(
	coverage []runtimecontract.RuntimeCoverageItemFact,
	candidates map[common.CoverageWorkItemID]RuntimePredecessorCarryoverCandidate,
	skipped map[common.CoverageWorkItemID]runtimecontract.RuntimePredecessorCarryoverSkippedItem,
	reasonCode, reason string,
) map[common.CoverageWorkItemID]RuntimePredecessorCarryoverCandidate {
	admitted := make(map[common.CoverageWorkItemID]RuntimePredecessorCarryoverCandidate, len(candidates))
	for id, cand := range candidates {
		admitted[id] = cand
	}
	for {
		removed := false
		for _, row := range coverage {
			cand, ok := admitted[row.ID]
			if !ok {
				continue
			}
			prereqIDs := row.PrerequisiteCoverageWorkItemIDs
			if len(prereqIDs) == 0 {
				prereqIDs = cand.PredecessorRow.PrerequisiteCoverageWorkItemIDs
			}
			for _, prereqID := range prereqIDs {
				prereqCand, prereqOK := admitted[prereqID]
				if !prereqOK || prereqCand.HistoricalAcceptance != nil {
					delete(admitted, row.ID)
					if _, already := skipped[row.ID]; !already {
						skipped[row.ID] = runtimecontract.RuntimePredecessorCarryoverSkippedItem{
							CoverageWorkItemID: row.ID,
							ReasonCode:         reasonCode,
							Reason:             reason,
						}
					}
					removed = true
					break
				}
			}
		}
		if !removed {
			break
		}
	}
	return admitted
}

func mapPendingRuntimeFocusesByCWI(facts runtimecontract.RuntimeFacts) map[common.CoverageWorkItemID]runtimecontract.CoverageFocus {
	out := make(map[common.CoverageWorkItemID]runtimecontract.CoverageFocus, 1+len(facts.RemainingFocuses))
	for _, focus := range append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...) {
		focus = focus.Normalized()
		if len(focus.CoverageWorkItemIDs) == 1 {
			out[focus.CoverageWorkItemIDs[0]] = focus
		}
	}
	return out
}

func mapCompletedRuntimeFocusesByCWI(facts runtimecontract.RuntimeFacts) map[common.CoverageWorkItemID]runtimecontract.CoverageFocus {
	out := make(map[common.CoverageWorkItemID]runtimecontract.CoverageFocus, len(facts.CompletedFocuses))
	for _, focus := range facts.CompletedFocuses {
		focus = focus.Normalized()
		if len(focus.CoverageWorkItemIDs) == 1 {
			out[focus.CoverageWorkItemIDs[0]] = focus
		}
	}
	return out
}

func mapAllRuntimeFocusesByCWI(facts runtimecontract.RuntimeFacts) map[common.CoverageWorkItemID]runtimecontract.CoverageFocus {
	all := append(append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...), facts.CompletedFocuses...)
	out := make(map[common.CoverageWorkItemID]runtimecontract.CoverageFocus, len(all))
	for _, focus := range all {
		focus = focus.Normalized()
		if len(focus.CoverageWorkItemIDs) == 1 {
			out[focus.CoverageWorkItemIDs[0]] = focus
		}
	}
	return out
}

func carryoverBindingOperationKindsSupported(binding runtimecontract.CoverageEvidenceBinding) bool {
	for _, proof := range binding.Proofs {
		for _, kind := range proof.AllowedOperationKinds {
			descriptor, found := runtimecontract.RuntimeOperationDescriptorForKind(kind)
			if !found || strings.TrimSpace(descriptor.OwnerModuleID) == "" {
				return false
			}
		}
	}
	return true
}

func extractCarryoverExpectedFileDigests(
	predecessorAggregate RuntimeAggregate,
	predRow runtimecontract.RuntimeCoverageItemFact,
	prevBinding runtimecontract.CoverageEvidenceBinding,
) []runtimecontract.RuntimeCarryoverFileDigest {
	if predRow.PredecessorCarryover != nil && predRow.PredecessorCarryover.Active && len(predRow.PredecessorCarryover.ExpectedFileDigests) > 0 {
		return runtimecontract.CloneRuntimeCarryoverFileDigests(predRow.PredecessorCarryover.ExpectedFileDigests)
	}
	byPath := make(map[string]string)
	addDigests := func(values []runtimecontract.RuntimeCarryoverFileDigest) {
		for _, item := range values {
			item = item.Normalized()
			if item.Path != "" && item.SHA256 != "" {
				byPath[item.Path] = item.SHA256
			}
		}
	}
	var matching []runtimecontract.EvidenceFact
	for _, fact := range predecessorAggregate.Facts.Evidence.Accepted {
		if fact.Kind == runtimecontract.EvidenceKindValidation {
			continue
		}
		if evidenceFactBelongsToPredecessorCWI(fact, predRow, prevBinding) {
			matching = append(matching, fact)
		}
	}
	for _, fact := range matching {
		switch {
		case fact.ApplicabilityDependencies != nil:
			addDigests(runtimecontract.ExtractRuntimeCarryoverFileDigestsFromOwnerRevisionSet(&fact.ApplicabilityDependencies.OwnerRevisionSet))
		case fact.OwnerRevisionSet != nil:
			addDigests(runtimecontract.ExtractRuntimeCarryoverFileDigestsFromOwnerRevisionSet(fact.OwnerRevisionSet))
		}
	}
	if len(byPath) == 0 {
		return nil
	}
	ret := make([]runtimecontract.RuntimeCarryoverFileDigest, 0, len(byPath))
	for path, sha := range byPath {
		ret = append(ret, runtimecontract.RuntimeCarryoverFileDigest{Path: path, SHA256: sha})
	}
	return runtimecontract.NormalizeRuntimeCarryoverFileDigests(ret)
}

func evidenceFactBelongsToPredecessorCWI(
	fact runtimecontract.EvidenceFact,
	predRow runtimecontract.RuntimeCoverageItemFact,
	prevBinding runtimecontract.CoverageEvidenceBinding,
) bool {
	if len(fact.BindingRefs) > 0 {
		return slices.Contains(fact.BindingRefs, prevBinding.ID)
	}
	return slices.Contains(predRow.EvidenceRefs, string(fact.ID)) ||
		(strings.TrimSpace(fact.SourceRef) != "" && slices.Contains(predRow.EvidenceRefs, fact.SourceRef))
}

func rebindCarryoverFocusAndBinding(
	currentFacts runtimecontract.RuntimeFacts,
	predFocus runtimecontract.CoverageFocus,
	currFocus runtimecontract.CoverageFocus,
	prevBinding runtimecontract.CoverageEvidenceBinding,
	prevRef runtimecontract.RuntimeCWIBindingRef,
) (runtimecontract.CoverageFocus, runtimecontract.CoverageEvidenceBinding, runtimecontract.RuntimeCWIBindingRef) {
	settledFocusID, reboundBindingID := expectedCarryoverBindingIdentity(currentFacts.RunID, prevBinding.CoverageWorkItemID, prevBinding.ID, prevBinding.Hash)
	reboundBinding := prevBinding.Clone()
	reboundBinding.ID = reboundBindingID
	reboundBinding.FocusID = settledFocusID
	reboundBinding.DefinitionRevision = currentFacts.DefinitionRevision
	reboundBinding.Hash = runtimecontract.StableCoverageEvidenceBindingHash(reboundBinding)

	normalizedCurr := currFocus.Normalized()
	reboundFocus := predFocus.Clone().Normalized()
	reboundFocus.ID = settledFocusID
	reboundFocus.SliceID = normalizedCurr.SliceID
	reboundFocus.AssessmentScope = normalizedCurr.AssessmentScope
	reboundFocus.AssessmentID = normalizedCurr.AssessmentID
	reboundFocus.AssessmentText = normalizedCurr.AssessmentText
	reboundFocus.CoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), normalizedCurr.CoverageWorkItemIDs...)
	reboundFocus.RequiredEvidenceKinds = append([]string(nil), normalizedCurr.RequiredEvidenceKinds...)
	if reboundBinding.VerificationPolicy != nil {
		vp := reboundBinding.VerificationPolicy.Clone()
		reboundFocus.VerificationPolicy = &vp
	} else {
		reboundFocus.VerificationPolicy = nil
	}
	reboundFocus.TargetRefs = append([]string(nil), reboundBinding.TargetRefs...)
	reboundFocus.TargetSelectorRef = reboundBinding.TargetSelectorRef
	reboundFocus.TargetSelectorOwnerRef = reboundBinding.TargetSelectorOwnerRef
	reboundFocus.TargetSelectorSubjectRef = reboundBinding.TargetSelectorSubjectRef
	reboundFocus.TargetSelectorCandidateRefs = append([]string(nil), reboundBinding.TargetSelectorCandidateRefs...)
	reboundFocus.ProspectiveTargetAllOfConstraintRefs = append([]string(nil), reboundBinding.ProspectiveTargetAllOfConstraintRefs...)
	reboundFocus.ProspectiveTargetRefs = append([]string(nil), reboundBinding.ProspectiveTargetRefs...)
	reboundFocus.CoverageEvidenceBindings = []runtimecontract.CoverageEvidenceBinding{reboundBinding}
	reboundFocus = reboundFocus.Normalized()

	reboundRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(reboundBinding, prevRef.SemanticManifestHash)
	return reboundFocus, reboundBinding, reboundRef
}

func validateCarryoverReboundFocus(focus runtimecontract.CoverageFocus, definitionRevision string) error {
	focus = focus.Normalized()
	if err := runtimecontract.ValidateCoverageEvidenceBindingsForFocus(focus, definitionRevision); err != nil {
		return err
	}
	if err := runtimecontract.ValidateRuntimeProspectiveTargetAllOfConstraintRefs(focus.ProspectiveTargetAllOfConstraintRefs); err != nil {
		return fmt.Errorf("runtime focus %q prospective target all-of declaration: %w", focus.ID, err)
	}
	if len(focus.ProspectiveTargetAllOfConstraintRefs) != 0 &&
		(!focus.RequireTargetGrounding || focus.TargetSelectorRef == "" || focus.TargetSelectorOwnerRef == "" || focus.TargetSelectorSubjectRef == "") {
		return fmt.Errorf("runtime focus %q prospective target all-of declaration requires grounding and a complete selector", focus.ID)
	}
	if err := runtimecontract.ValidateRuntimeOwnerFactRequirements(focus.RequiredOwnerFacts); err != nil {
		return fmt.Errorf("runtime focus %q owner facts: %w", focus.ID, err)
	}
	if err := runtimecontract.ValidateRuntimeOwnerFactConvergences(focus.RequiredOwnerFacts, focus.OwnerFactConvergences); err != nil {
		return fmt.Errorf("runtime focus %q owner-fact convergence: %w", focus.ID, err)
	}
	return nil
}

func carryoverAssessmentID(predecessorRunID common.RunID, prevAssessmentID string) string {
	prevAssessmentID = strings.TrimSpace(prevAssessmentID)
	if prevAssessmentID == "" {
		return "carryover/" + string(predecessorRunID)
	}
	if strings.HasPrefix(prevAssessmentID, "carryover/") {
		return prevAssessmentID
	}
	return "carryover/" + string(predecessorRunID) + "/" + prevAssessmentID
}

func carryoverReconciliationBaseline(facts runtimecontract.RuntimeFacts) (string, string) {
	if facts.Resources.Manifest != nil && strings.TrimSpace(facts.Resources.Manifest.Revision) != "" {
		rev := strings.TrimSpace(facts.Resources.Manifest.Revision)
		return rev, "workspace-tree/" + rev
	}
	if facts.EvidenceRevision != "" {
		return facts.EvidenceRevision, "runtime-evidence/" + facts.EvidenceRevision
	}
	return facts.DefinitionRevision, "runtime-definition/" + facts.DefinitionRevision
}

func cloneOperationExecutionContextPtr(value *runtimecontract.RuntimeOperationExecutionContext) *runtimecontract.RuntimeOperationExecutionContext {
	if value == nil {
		return nil
	}
	cloned := value.Clone()
	return &cloned
}

// carryoverTerminalProofCurrentSourceCWIs identifies leaf CWIs referenced as
// a ReceiptSource or ValidationSource by any terminal_owner_snapshot proof
// rule. Because SM-4 snapshot proofs bind to current-run leaf operation
// receipts and ValidationInputReview records, these source CWIs must execute
// in the current Run. Root terminal_owner_operation_receipt sources are handled
// separately via carryoverTerminalReceiptRulesByCWI + OwnerReceiptProof so
// unchanged root state_change CWIs do not force full cascade revalidation.
func carryoverTerminalProofCurrentSourceCWIs(facts runtimecontract.RuntimeFacts) map[common.CoverageWorkItemID]struct{} {
	type sourceKey struct {
		scope string
		id    string
	}
	sources := make(map[sourceKey]struct{})
	collectRules := func(rules []runtimecontract.RuntimeLineageAssertionRule) {
		for _, rule := range rules {
			if rule.Kind != runtimecontract.RuntimeLineageTerminalOwnerSnapshot {
				continue
			}
			if rule.ReceiptSourceScope != "" && rule.ReceiptSourceID != "" {
				sources[sourceKey{scope: strings.TrimSpace(rule.ReceiptSourceScope), id: strings.TrimSpace(rule.ReceiptSourceID)}] = struct{}{}
			}
			if rule.ValidationSourceScope != "" && rule.ValidationSourceID != "" {
				sources[sourceKey{scope: strings.TrimSpace(rule.ValidationSourceScope), id: strings.TrimSpace(rule.ValidationSourceID)}] = struct{}{}
			}
		}
	}
	for _, profile := range facts.Activation.ExecutionContract.ProfileContracts {
		for _, req := range profile.EvidenceRequirements {
			collectRules(req.LineageAssertions)
		}
	}
	for _, focus := range facts.DefinitionFocuses {
		collectRules(focus.LineageAssertions)
	}
	if len(sources) == 0 {
		return nil
	}
	matched := make(map[common.CoverageWorkItemID]struct{})
	matchItems := func(items []runtimecontract.RuntimeCoverageItem) {
		for _, item := range items {
			key := sourceKey{scope: strings.TrimSpace(item.SourceScope), id: strings.TrimSpace(item.SourceID)}
			if _, ok := sources[key]; ok && item.ID != "" {
				matched[item.ID] = struct{}{}
			}
		}
	}
	if len(facts.DefinitionSeed.CoverageItems) > 0 {
		matchItems(facts.DefinitionSeed.CoverageItems)
	} else {
		for _, cov := range facts.Coverage {
			key := sourceKey{scope: strings.TrimSpace(cov.SourceScope), id: strings.TrimSpace(cov.SourceID)}
			if _, ok := sources[key]; ok && cov.ID != "" {
				matched[cov.ID] = struct{}{}
			}
		}
	}
	return matched
}

func carryoverTerminalReceiptRulesByCWI(facts runtimecontract.RuntimeFacts) map[common.CoverageWorkItemID][]runtimecontract.RuntimeLineageAssertionRule {
	type sourceKey struct {
		scope string
		id    string
	}
	rulesBySource := make(map[sourceKey][]runtimecontract.RuntimeLineageAssertionRule)
	collectRules := func(rules []runtimecontract.RuntimeLineageAssertionRule) {
		for _, rule := range rules {
			if rule.Kind != runtimecontract.RuntimeLineageTerminalOwnerReceipt {
				continue
			}
			if rule.ReceiptSourceScope == "" || rule.ReceiptSourceID == "" {
				continue
			}
			key := sourceKey{scope: strings.TrimSpace(rule.ReceiptSourceScope), id: strings.TrimSpace(rule.ReceiptSourceID)}
			rulesBySource[key] = append(rulesBySource[key], rule)
		}
	}
	for _, profile := range facts.Activation.ExecutionContract.ProfileContracts {
		for _, req := range profile.EvidenceRequirements {
			collectRules(req.LineageAssertions)
		}
	}
	for _, focus := range facts.DefinitionFocuses {
		collectRules(focus.LineageAssertions)
	}
	if len(rulesBySource) == 0 {
		return nil
	}
	result := make(map[common.CoverageWorkItemID][]runtimecontract.RuntimeLineageAssertionRule)
	match := func(id common.CoverageWorkItemID, scope, sourceID string) {
		if id == "" {
			return
		}
		key := sourceKey{scope: strings.TrimSpace(scope), id: strings.TrimSpace(sourceID)}
		if rules, ok := rulesBySource[key]; ok {
			result[id] = append(result[id], rules...)
		}
	}
	if len(facts.DefinitionSeed.CoverageItems) > 0 {
		for _, item := range facts.DefinitionSeed.CoverageItems {
			match(item.ID, item.SourceScope, item.SourceID)
		}
	} else {
		for _, cov := range facts.Coverage {
			match(cov.ID, cov.SourceScope, cov.SourceID)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
