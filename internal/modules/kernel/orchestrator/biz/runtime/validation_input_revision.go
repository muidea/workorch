package runtime

import (
	"fmt"
	"slices"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// Only the SM-2 private review-classification event may retire this report.
// It reserves no effect, creates no tool failure and grants no CWI credit.
func retireRuntimeInputReviewForRevision(a RuntimeAggregate) (RuntimeAggregate, bool, error) {
	v, err := runtimecontract.CompileRuntimeValidationInputRevision(a.SemanticPlanning)
	if err != nil {
		return a, false, nil
	} // Unsupported/ambiguous review retains original explicit failure.
	var policy *runtimecontract.RuntimeImplementationWorkPolicy
	for _, f := range a.Facts.DefinitionFocuses {
		if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] == v.Binding.CoverageWorkItemID {
			policy = f.ImplementationWorkPolicy
		}
	}
	if policy == nil || policy.InputRevisionProtocolRef != runtimecontract.RuntimeValidationInputRevisionProtocolV1 || policy.OwnerModuleID != v.OwnerModuleID {
		return a, false, nil
	}
	if a.ActiveDispatch != nil || a.Facts.Failure != nil || a.Facts.RepairDirective != nil || a.ImplementationWork.ScopePreview != nil || a.Termination != nil || len(a.Facts.Focus.CoverageWorkItemIDs) != 1 || a.Facts.Focus.CoverageWorkItemIDs[0] != v.Binding.CoverageWorkItemID || !slices.Contains(runtimecontract.RuntimeCWIsEligibleForPlanning(a.Facts), v.Binding.CoverageWorkItemID) {
		return a, false, nil
	}
	for _, r := range a.ImplementationWork.Rounds {
		if r.CoverageWorkItemID == v.Binding.CoverageWorkItemID {
			if r.CompletedReceiptSetHash == "" || r.FailedReceiptHash != "" {
				return a, false, nil
			}
		}
	}
	if pending, e := runtimecontract.PendingRuntimeValidationInputRevision(a.SemanticPlanning, a.ImplementationWork, v.Binding.CoverageWorkItemID); e != nil || pending != nil {
		return a, false, nil
	}
	for _, session := range a.CandidateRequestSessions {
		if session.ProviderSubmitted && session.State != runtimecontract.RuntimeCandidateRequestSessionDocumentComplete && session.State != runtimecontract.RuntimeCandidateRequestSessionTerminal {
			return a, false, nil
		}
	}
	ledger := a.SemanticPlanning
	snapshot := ledger.WithoutHistory().CloneRaw()
	g := runtimecontract.RuntimeSemanticPlanningGeneration{Reason: runtimecontract.RuntimeSemanticPlanningRetirementInputRevision, RetiredAtStateRevision: a.StateRevision + 1, Snapshot: snapshot}
	if err := retireSemanticPlanningRequestSessions(&a, ledger, runtimecontract.RuntimeValidationInputRevisionRetirementOutcome); err != nil {
		return a, false, err
	}
	a.SemanticPlanning = runtimecontract.RuntimeSemanticPlanningLedger{SchemaVersion: ledger.SchemaVersion, Phase: runtimecontract.RuntimeSemanticPlanningRequired, DefinitionSeedHash: ledger.DefinitionSeedHash, CatalogRefreshAttempts: ledger.CatalogRefreshAttempts, FeasibilityGaps: ledger.FeasibilityGaps, History: ledger.History, HistoryArchive: ledger.HistoryArchive}
	if appended, err := a.SemanticPlanning.AppendHistory(g); err != nil {
		return a, false, err
	} else {
		a.SemanticPlanning = appended
	}
	facts, decision, err := reduceRuntimeAggregateWithDirective(a, a.Facts, &a.Decision.AuthoritySnapshot)
	if err != nil {
		return a, false, fmt.Errorf("reduce input revision: %w", err)
	}
	a.Facts, a.Decision = facts, decision
	return a, true, nil
}

// The prerequisite-observed private SM-2 event may retain a structural input
// source in the same maintenance history. No semantic report/request is invented.
func retainRuntimeOwnerInputRevision(a RuntimeAggregate) (RuntimeAggregate, bool, error) {
	if len(a.Facts.Prerequisites.Pending) != 0 || a.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired || a.ActiveDispatch != nil || a.Termination != nil || a.Facts.Failure != nil || a.Facts.RepairDirective != nil || a.ImplementationWork.ScopePreview != nil {
		return a, false, nil
	}
	v, err := runtimecontract.CompileRuntimeOwnerInputRevision(a.Facts)
	if err != nil {
		return a, false, nil
	}
	permitted := false
	for _, f := range a.Facts.DefinitionFocuses {
		if len(f.CoverageWorkItemIDs) == 1 && f.CoverageWorkItemIDs[0] == v.Binding.CoverageWorkItemID && f.ImplementationWorkPolicy != nil {
			p := f.ImplementationWorkPolicy
			permitted = p.InputRevisionProtocolRef == runtimecontract.RuntimeValidationInputRevisionProtocolV1 && p.OwnerModuleID == v.OwnerModuleID
		}
	}
	if !runtimeOwnerInputRevisionCoversUnavailable(a.Facts, v) || !permitted {
		return a, false, nil
	}
	var needsAcquisitionReopen bool
	var carriedRepair runtimecontract.RuntimeRepairLedger
	if !slices.Contains(runtimecontract.RuntimeCWIsEligibleForPlanning(a.Facts), v.Binding.CoverageWorkItemID) {
		if len(a.Facts.Focus.CoverageWorkItemIDs) != 1 || a.Facts.Focus.CoverageWorkItemIDs[0] != v.Binding.CoverageWorkItemID {
			return a, false, nil
		}
		index := runtimeCWICoverageIndex(a.Facts.Coverage, v.Binding.CoverageWorkItemID)
		if index < 0 {
			return a, false, nil
		}
		item := a.Facts.Coverage[index]
		if item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound || item.CurrentBindingRef == nil ||
			item.State == runtimecontract.RuntimeCoverageItemStateSatisfied ||
			len(item.ReopenLineage) >= runtimecontract.RuntimeCWIReopenLineageLimit {
			return a, false, nil
		}
		acquisition, hasAcquisition, acqErr := currentRuntimeSemanticOwnerFactAcquisition(a)
		if acqErr != nil || !hasAcquisition {
			return a, false, nil
		}
		if acquisition.Requirement.OwnerModuleID != v.OwnerObservation.Catalog.OwnerModuleID ||
			acquisition.Requirement.ValidationProofRequirementHash != v.Binding.RequirementHash {
			return a, false, nil
		}
		if acquisition.MaxAcquisitionAttempts != 1 || runtimeOwnerFactAcquisitionAttemptRecorded(a.Facts, acquisition.Requirement, acquisition.AcquisitionOperationKind) {
			return a, false, nil
		}
		var recorded bool
		carriedRepair, recorded = recordAcceptedOwnerFactAcquisitionShapesWithReason(
			a,
			a.Facts.Repair,
			acquisition,
			runtimeCWIReopenReasonOwnerFactAcquisitionInputMaintenance,
			"accepted owner-fact acquisition produced a structurally unavailable validation input; reopened for bounded input maintenance",
		)
		if !recorded {
			return a, false, nil
		}
		needsAcquisitionReopen = true
	}
	for _, r := range a.ImplementationWork.Rounds {
		if r.CoverageWorkItemID == v.Binding.CoverageWorkItemID && (r.CompletedReceiptSetHash == "" || r.FailedReceiptHash != "") {
			return a, false, nil
		}
	}
	for _, session := range a.CandidateRequestSessions {
		if session.ProviderSubmitted && session.State != runtimecontract.RuntimeCandidateRequestSessionDocumentComplete && session.State != runtimecontract.RuntimeCandidateRequestSessionTerminal {
			return a, false, nil
		}
	}
	if pending, e := runtimecontract.PendingRuntimeValidationInputRevision(a.SemanticPlanning, a.ImplementationWork, v.Binding.CoverageWorkItemID); e != nil || pending != nil {
		return a, false, nil
	}
	for _, g := range a.SemanticPlanning.AllHistory() {
		if g.Reason != runtimecontract.RuntimeSemanticPlanningRetirementInputRevision {
			continue
		}
		previous, e := runtimecontract.CompileRuntimeValidationInputRevisionGeneration(g)
		if e != nil {
			return a, false, e
		}
		if runtimecontract.RuntimeInputRevisionSamePhysicalState(previous, v) {
			return a, false, nil
		}
	}
	if needsAcquisitionReopen {
		reopened, reopenErr := reopenRuntimeCWIForOwnerFactAssessment(&a, v.OwnerObservation.Observation.ObservationID, runtimeCWIReopenReasonOwnerFactAcquisitionInputMaintenance, carriedRepair)
		if reopenErr != nil {
			return a, false, reopenErr
		}
		if !reopened {
			return a, false, nil
		}
		if !slices.Contains(runtimecontract.RuntimeCWIsEligibleForPlanning(a.Facts), v.Binding.CoverageWorkItemID) {
			return a, false, fmt.Errorf("%w: reopened CWI is not eligible for maintenance planning", common.ErrConflict)
		}
	}
	g := runtimecontract.RuntimeSemanticPlanningGeneration{Reason: runtimecontract.RuntimeSemanticPlanningRetirementInputRevision, RetiredAtStateRevision: a.StateRevision + 1, OwnerInputRevision: v, Snapshot: a.SemanticPlanning.WithoutHistory().CloneRaw()}
	ledger, err := a.SemanticPlanning.AppendHistory(g)
	if err != nil {
		return a, false, err
	}
	a.SemanticPlanning = ledger
	return a, true, nil
}

func pendingRuntimeOwnerInputRevision(a *RuntimeAggregate, facts runtimecontract.RuntimeFacts) bool {
	if a == nil || len(facts.Focus.CoverageWorkItemIDs) != 1 {
		return false
	}
	v, err := runtimecontract.PendingRuntimeValidationInputRevision(a.SemanticPlanning, a.ImplementationWork, facts.Focus.CoverageWorkItemIDs[0])
	if err != nil || v == nil || v.OwnerObservation == nil {
		return false
	}
	current, err := runtimecontract.CompileRuntimeOwnerInputRevision(facts)
	return err == nil && runtimeOwnerInputRevisionCoversUnavailable(facts, v) && runtimecontract.RuntimeInputRevisionSamePhysicalState(current, v) && current.OwnerObservation.Observation.ObservationID == v.OwnerObservation.Observation.ObservationID
}

// A maintenance source cannot hide another genuine unavailable obligation.
func runtimeOwnerInputRevisionCoversUnavailable(f runtimecontract.RuntimeFacts, v *runtimecontract.RuntimeValidationInputRevision) bool {
	covered := false
	for _, r := range runtimecontract.RuntimeMissingOwnerFactRequirements(currentFocusOwnerFactRequirements(f), f.Resources.OperationAdmissibilities) {
		if runtimecontract.RuntimeOwnerFactHasUnavailableValidationProof(r, f.Resources.OperationAdmissibilities) {
			if v == nil || v.OwnerObservation == nil || r.OwnerModuleID != v.OwnerObservation.Catalog.OwnerModuleID || r.ValidationProofRequirementHash != v.Binding.RequirementHash {
				return false
			}
			covered = true
		}
	}
	return covered
}
