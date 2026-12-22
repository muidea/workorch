package runtime

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// Input consistency is independent of implementation attribution. A complete
// native failure may require reviewing its original input even when independent
// reproduction/behavior could not produce a repair target. This grants no route.
type runtimeFailureInputReviewTrigger struct {
	coverageID  common.CoverageWorkItemID
	failure     runtimecontract.FailureFact
	convergence runtimecontract.RuntimeValidationFailureRepairConvergence
}

func matchRuntimeFailureInputReviewTrigger(a RuntimeAggregate, fact runtimecontract.EvidenceFact, op runtimecontract.RuntimeOperation) (runtimeFailureInputReviewTrigger, bool, error) {
	existing, matched, err := matchRuntimeValidationFailureRepairTrigger(a, fact, op)
	if err != nil || matched {
		return runtimeFailureInputReviewTrigger{coverageID: existing.coverageID, failure: existing.failure, convergence: existing.convergence}, matched, err
	}
	var empty runtimeFailureInputReviewTrigger
	if fact.Kind != runtimecontract.EvidenceKindValidation || a.Facts.Failure == nil || a.Facts.Failure.ValidationDiagnostic == nil || a.Facts.Failure.OriginalDiagnostic == nil || len(a.Facts.Focus.CoverageWorkItemIDs) != 1 || a.Facts.Resources.FailureTarget != nil {
		return empty, false, nil
	}
	f := a.Facts.Normalized()
	if fact.Kind != runtimecontract.EvidenceKindValidation || f.Failure == nil || f.Failure.ValidationDiagnostic == nil || f.Failure.OriginalDiagnostic == nil || len(f.Focus.CoverageWorkItemIDs) != 1 || f.Resources.FailureTarget != nil {
		return empty, false, nil
	}
	switch f.Failure.ValidationDiagnostic.Unavailability {
	case runtimecontract.ValidationDiagnosticReproductionUnavailable, runtimecontract.ValidationDiagnosticBehaviorUnobserved,
		runtimecontract.ValidationDiagnosticExecutionUnavailable, runtimecontract.ValidationDiagnosticDeadlineExceeded:
	default:
		if !runtimecontract.RuntimeValidationDiagnosticIsProtectedInputContractViolation(f.Failure.ValidationDiagnostic, fact.Validation) &&
			!runtimecontract.RuntimeValidationDiagnosticIsProtectedInputAssertionCapacityExceeded(f.Failure.ValidationDiagnostic, fact.Validation) {
			return empty, false, nil
		}
	}
	coverageID := f.Focus.CoverageWorkItemIDs[0]
	binding, found := coverageEvidenceBindingForCoverage(f.Focus, coverageID)
	descriptor, known := runtimecontract.RuntimeOperationDescriptorForKind(op.Kind)
	original := f.Failure.OriginalDiagnostic
	if !found || !known || descriptor.OwnerModuleID != original.OwnerModuleID || original.OperationID != fact.OperationID || op.ID != fact.OperationID || fact.FailureSignature != f.Failure.Signature || !contains(op.BindingRefs, binding.ID) || !contains(fact.BindingRefs, binding.ID) {
		return empty, false, nil
	}
	declaration, found, err := runtimeDefinitionFocusForCoverage(f.DefinitionFocuses, coverageID)
	if err != nil || !found || declaration.ValidationFailureRepairConvergence == nil {
		return empty, false, err
	}
	return runtimeFailureInputReviewTrigger{coverageID: coverageID, failure: f.Failure.Clone(), convergence: declaration.ValidationFailureRepairConvergence.Clone()}, true, nil
}

// The evidence CAS opens the existing semantic transaction before any repair
// target acquisition. This is a new review of affected inputs, not a replay of
// the prior report or a reclassification of the failed execution.
func openRuntimeFailureInputReview(a *RuntimeAggregate, fact runtimecontract.EvidenceFact, op runtimecontract.RuntimeOperation) (bool, error) {
	if a == nil || fact.Kind != runtimecontract.EvidenceKindValidation || a.Facts.Failure == nil || a.ActiveDispatch != nil ||
		(a.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningSealed && !runtimeFailureInputReviewedCurrentBinding(*a) && !runtimeFailureInputResourceRetiredCurrentBinding(*a)) {
		return false, nil
	}
	trigger, matched, err := matchRuntimeFailureInputReviewTrigger(*a, fact, op)
	if err != nil || !matched {
		return false, err
	}
	binding, ok := coverageEvidenceBindingForCoverage(a.Facts.Focus, trigger.coverageID)
	if !ok {
		return false, common.ErrConflict
	}
	// Consume the exact committed binding's owner subject. Historical catalogs
	// for a different binding are not declarations for this execution.
	var ref runtimecontract.RuntimeCWIBindingRef
	for _, row := range a.Facts.Coverage {
		if row.ID == trigger.coverageID && row.CurrentBindingRef != nil {
			ref = *row.CurrentBindingRef
		}
	}
	var input runtimecontract.RuntimeValidationProofRequirementBinding
	matches := 0
	proof, proved := runtimecontract.CoverageEvidenceProofForKind(binding, runtimecontract.EvidenceKindValidation)
	var originalManifest *runtimecontract.RuntimeSemanticPlanManifest
	for _, l := range runtimeFailureInputReviewLedgersUpTo(a.SemanticPlanning, a.SemanticPlanning.HistoryCount()) {
		if l.Manifest == nil || l.Manifest.Hash != ref.SemanticManifestHash {
			continue
		}
		if originalManifest != nil {
			if !reflect.DeepEqual(*originalManifest, *l.Manifest) {
				return false, common.ErrConflict
			}
			continue // Same committed manifest retained at another lifecycle cut.
		}
		originalManifest = l.Manifest
		for _, catalog := range l.Manifest.OwnerCatalogs {
			for _, surface := range catalog.ValidationSurfaces {
				for _, b := range surface.ProofRequirementBindings {
					if proved && b.CoverageWorkItemID == trigger.coverageID && b.RequirementHash == proof.ValidationProofRequirementHash && b.InputReview != nil {
						input = b.Clone()
						matches++
					}
				}
			}
		}
	}
	if matches == 0 {
		return false, nil
	}
	if matches != 1 {
		return false, fmt.Errorf("failure input review requires unique exact original subject")
	}
	// Structural/build diagnostics without native failed checks retain their
	// existing typed repair route, except protected-input build/vet failures and
	// already-supplemented unobserved behavior failures which must review input vs
	// delivery without bypassing write protection.
	isBuildInputReview := trigger.failure.ValidationDiagnostic != nil &&
		runtimecontract.RuntimeValidationDiagnosticIsProtectedInputCompileFailure(trigger.failure.ValidationDiagnostic)
	isUnobservedSupplementReview := fact.Validation != nil &&
		runtimecontract.RuntimeValidationDiagnosticIsUnobservedSupplementInput(trigger.failure.ValidationDiagnostic, fact.Validation)
	isContractViolationReview := fact.Validation != nil &&
		runtimecontract.RuntimeValidationDiagnosticIsProtectedInputContractViolation(trigger.failure.ValidationDiagnostic, fact.Validation)
	if fact.Validation == nil || (len(fact.Validation.FailedChecks) == 0 && !isBuildInputReview && !isUnobservedSupplementReview && !isContractViolationReview) {
		return false, nil
	}
	if stop := evaluateValidationFailureRepairStop(*a, fact, trigger.failure.ValidationDiagnostic, trigger.convergence); stop.kind != validationFailureRepairStopNone {
		return true, markRuntimeValidationFailureRepairStopped(&a.Facts, trigger.failure, trigger.convergence, stop)
	}
	fingerprint := runtimecontract.RuntimeValidationFailureFingerprintForDiagnostic(fact, trigger.failure.ValidationDiagnostic, binding)
	if fingerprint == "" {
		return true, markRuntimeFailureInputReviewUnavailable(a, "validation_failure_assertions_unavailable", "native failure has no complete exact assertion identity")
	}
	currentCheckLocations := runtimecontract.RuntimeValidationFailureCheckLocationSet(fact, trigger.failure.ValidationDiagnostic)
	for _, g := range a.SemanticPlanning.AllHistory() {
		s := g.Snapshot.FailureInputReview
		if g.Reason == runtimecontract.RuntimeSemanticPlanningRetirementFailureInputReviewed && s != nil && s.SubjectHash == input.InputReview.Hash && s.Feedback.CoverageWorkItemID == trigger.coverageID {
			if s.FailureFingerprint == fingerprint {
				return false, nil
			}
			if runtimecontract.SameRuntimeCWIBindingRef(s.BindingRef, ref) && len(currentCheckLocations) > 0 &&
				runtimeValidationCheckLocationsSubset(currentCheckLocations, runtimecontract.RuntimeValidationFailureCheckLocationSetFromFeedback(s.Feedback.Validation, s.Feedback.Diagnostic)) &&
				runtimeValidationFailedChecksSubset(fact.Validation, s.Feedback.Validation) &&
				runtimeValidationIncompleteChecksSubset(fact.Validation, s.Feedback.Validation) &&
				runtimeValidationDiagnosticClassCompatible(trigger.failure.ValidationDiagnostic, s.Feedback.Diagnostic) {
				return false, nil
			}
		}
	}
	dispatch, _, found := operationReceiptDispatch(*a, fact.DispatchID)
	execution, executed := operationExecutionRecord(dispatch.OperationExecutions, op.ID)
	receipt, received := runtimecontract.RuntimeOperationReceiptForExecutionKeyFence(a.OperationReceipts, execution.ExecutionKey, execution.Fence)
	receiptHash := runtimecontract.StableRuntimeOperationReceiptHash(receipt)
	if !found || !executed || !received || receipt.Outcome != runtimecontract.RuntimeOperationOutcomeRejected || execution.State != runtimecontract.OperationExecutionEvidenceCommitted || execution.OwnerReceiptHash != receiptHash {
		return false, common.ErrConflict
	}
	if err := validateRuntimeReceiptEvidenceRejectedLineage(*a, dispatch, op, execution, receipt, receiptHash); err != nil {
		return false, err
	}
	if receipt.Evidence.OwnerRevisionSet == nil {
		return true, markRuntimeFailureInputReviewUnavailable(a, "validation_failure_input_snapshot_unavailable", "failed validation has no original owner input reads")
	}
	if err := validateRuntimeReviewedInputReads(input, *receipt.Evidence.OwnerRevisionSet, trigger.failure.OriginalDiagnostic.OwnerModuleID+"/"+string(a.Facts.WorkspaceID)); err != nil {
		return true, markRuntimeFailureInputReviewUnavailable(a, "validation_failure_input_snapshot_unavailable", err.Error())
	}
	diagnostic, err := runtimecontract.ProjectRuntimeSemanticExecutionDiagnostic(receipt.Feedback, trigger.failure.OriginalDiagnostic.OwnerModuleID)
	if err != nil {
		return false, err
	}
	feedback := runtimecontract.RuntimeSemanticExecutionFeedback{
		WorkspaceID: a.Facts.WorkspaceID, RunID: a.Facts.RunID, DefinitionRevision: a.Definition.Revision, StartupInputHash: a.Definition.StartupInputHash,
		ManifestHash: ref.SemanticManifestHash, CoverageWorkItemID: trigger.coverageID, FailedFocusID: "",
		FailureSignature: fact.FailureSignature, OwnerModuleID: trigger.failure.OriginalDiagnostic.OwnerModuleID, OperationKind: op.Kind,
		EvidenceID: fact.ID, EvidenceRevision: fact.Revision, DispatchID: fact.DispatchID, OperationID: fact.OperationID,
		ReceiptRef: execution.OwnerReceiptRef, ReceiptHash: receiptHash, Validation: runtimecontract.ProjectRuntimeValidationExecutionFeedback(receipt.Evidence.Validation), Diagnostic: diagnostic,
	}
	declaration, _, err := runtimeDefinitionFocusForCoverage(a.Facts.DefinitionFocuses, trigger.coverageID)
	if err != nil {
		return false, err
	}
	historyCutoff := a.SemanticPlanning.HistoryCount()
	previous, err := runtimeFailurePreviousInputReview(*a, ref, input.InputReview.Hash, trigger.coverageID, historyCutoff)
	if err != nil {
		return true, markRuntimeFailureInputReviewUnavailable(a, "validation_failure_input_snapshot_unavailable", err.Error())
	}
	feedback.PreviousInputReview = previous
	feedback.PriorInputRevisions = runtimeFailurePriorInputRevisions(*a, trigger.coverageID, historyCutoff)
	feedback.FailedFocusID = declaration.ID
	feedback.Hash = runtimecontract.StableRuntimeSemanticExecutionFeedbackHash(feedback)
	source := &runtimecontract.RuntimeValidationFailureInputReview{BindingRef: ref, SubjectHash: input.InputReview.Hash, FailureFingerprint: fingerprint, EvidenceHash: runtimecontract.StableRuntimeEvidenceFactHash(fact), Feedback: feedback}
	if err := source.Validate(); err != nil {
		// Complete raw output with unavailable applicable assertions is a determined
		// diagnostic gap. Never spend repair attempts guessing from hashes.
		var capacity *runtimecontract.RuntimeExecutionFeedbackCapacityError
		if errors.As(err, &capacity) {
			if feedback.Validation != nil && feedback.Validation.SourceInputFailure == "" &&
				!feedback.Validation.FailureDetailsIncomplete && !feedback.Validation.ChecksTruncated {
				reopenFallback, fallbackErr := runtimeValidationFailureHasImplementationReopenFallback(*a, fact, op)
				if fallbackErr == nil && reopenFallback {
					return false, nil
				}
			}
			return true, markRuntimeFailureInputReviewUnavailable(a, "validation_failure_feedback_capacity_exceeded", err.Error())
		}
		return true, markRuntimeFailureInputReviewUnavailable(a, "validation_failure_assertions_unavailable", err.Error())
	}
	ledger := a.SemanticPlanning
	if ledger.Phase == runtimecontract.RuntimeSemanticPlanningRequired {
		a.SemanticPlanning = runtimeFailureInputReviewRequiredLedger(ledger, source)
		return true, nil
	}
	generation := runtimecontract.RuntimeSemanticPlanningGeneration{Reason: runtimecontract.RuntimeSemanticPlanningRetirementFailureInputReview, RetiredAtStateRevision: a.StateRevision + 1, Snapshot: ledger.WithoutHistory().CloneRaw()}
	a.SemanticPlanning = runtimeFailureInputReviewRequiredLedger(ledger, source)
	next, err := a.SemanticPlanning.AppendHistory(generation)
	if err != nil {
		return false, err
	}
	a.SemanticPlanning = next
	return true, nil
}

func runtimeValidationCheckLocationsSubset(subset, superset []string) bool {
	if len(subset) == 0 || len(subset) > len(superset) {
		return false
	}
	for _, item := range subset {
		if !slices.Contains(superset, item) {
			return false
		}
	}
	return true
}

func runtimeValidationChecksSubset(current []string, prior []string, hasPrior bool) bool {
	if len(current) == 0 {
		return true
	}
	if !hasPrior {
		return false
	}
	for _, check := range current {
		if !slices.Contains(prior, check) {
			return false
		}
	}
	return true
}

func runtimeValidationFailedChecksSubset(current *runtimecontract.RuntimeValidationObservation, prior *runtimecontract.RuntimeValidationExecutionFeedback) bool {
	if current == nil {
		return true
	}
	var priorChecks []string
	if prior != nil {
		priorChecks = prior.FailedChecks
	}
	return runtimeValidationChecksSubset(current.FailedChecks, priorChecks, prior != nil)
}

func runtimeValidationIncompleteChecksSubset(current *runtimecontract.RuntimeValidationObservation, prior *runtimecontract.RuntimeValidationExecutionFeedback) bool {
	if current == nil {
		return true
	}
	var priorChecks []string
	if prior != nil {
		priorChecks = prior.IncompleteChecks
	}
	return runtimeValidationChecksSubset(current.IncompleteChecks, priorChecks, prior != nil)
}

func runtimeValidationDiagnosticClassCompatible(current *runtimecontract.ValidationFailureDiagnostic, prior *runtimecontract.RuntimeSemanticExecutionDiagnostic) bool {
	currentClass := ""
	if current != nil {
		currentClass = strings.TrimSpace(current.Class)
	}
	priorClass := ""
	if prior != nil && prior.ValidationDiagnostic != nil {
		priorClass = strings.TrimSpace(prior.ValidationDiagnostic.Class)
	}
	return currentClass == priorClass
}

func runtimeFailureInputReviewRequiredLedger(l runtimecontract.RuntimeSemanticPlanningLedger, source *runtimecontract.RuntimeValidationFailureInputReview) runtimecontract.RuntimeSemanticPlanningLedger {
	return runtimecontract.RuntimeSemanticPlanningLedger{SchemaVersion: l.SchemaVersion, Phase: runtimecontract.RuntimeSemanticPlanningRequired,
		DefinitionSeedHash: l.DefinitionSeedHash, CatalogRefreshAttempts: l.CatalogRefreshAttempts, FeasibilityGaps: l.FeasibilityGaps,
		FailureInputReview: source.Clone(), History: l.History, HistoryArchive: l.HistoryArchive}
}

// runtimeFailureInputReviewLedgersUpTo returns the active/historical ledgers up
// to and including historyCutoff in AllHistory(), appending the active ledger
// only when historyCutoff equals l.HistoryCount().
func runtimeFailureInputReviewLedgersUpTo(l runtimecontract.RuntimeSemanticPlanningLedger, historyCutoff int) []runtimecontract.RuntimeSemanticPlanningLedger {
	histCount := l.HistoryCount()
	if historyCutoff < 0 || historyCutoff > histCount {
		return nil
	}
	var out []runtimecontract.RuntimeSemanticPlanningLedger
	if historyCutoff == histCount {
		out = append(out, l.WithoutHistory())
	}
	for idx, g := range l.AllHistory() {
		if idx > historyCutoff {
			break
		}
		out = append(out, g.Snapshot)
	}
	return out
}

// Consuming a committed review retains the current sealed operation binding;
// it does not rerun its semantic proof or manufacture a new binding/seal.
func runtimeFailureInputReviewedCurrentBinding(a RuntimeAggregate) bool {
	if a.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired || len(a.Facts.Focus.CoverageWorkItemIDs) != 1 {
		return false
	}
	coverageID := a.Facts.Focus.CoverageWorkItemIDs[0]
	row, bound := currentRuntimeCWIBindingForFocus(a.Facts, coverageID)
	if !bound || row.CurrentBindingRef == nil || row.CurrentBindingRef.FocusID != a.Facts.Focus.ID {
		return false
	}
	var history []runtimecontract.RuntimeSemanticPlanningGeneration
	for _, g := range a.SemanticPlanning.AllHistory() {
		history = append(history, g)
	}
	for _, g := range slices.Backward(history) {
		s := g.Snapshot.FailureInputReview
		if g.Reason != runtimecontract.RuntimeSemanticPlanningRetirementFailureInputReviewed || s == nil || s.Feedback.CoverageWorkItemID != coverageID {
			continue
		}
		if runtimecontract.SameRuntimeCWIBindingRef(*row.CurrentBindingRef, s.BindingRef) {
			return true
		}
	}
	return false
}

// A prior state-change repair invalidates SemanticPlanning resources while
// retaining the current CWI binding so fresh validation can run. If that fresh
// validation reports an unavailable failure diagnostic (e.g. behavior_unobserved),
// FailureInputReview must still open against the retired sealed manifest in History.
func runtimeFailureInputResourceRetiredCurrentBinding(a RuntimeAggregate) bool {
	if a.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired || a.SemanticPlanning.FailureInputReview != nil || len(a.Facts.Focus.CoverageWorkItemIDs) != 1 {
		return false
	}
	coverageID := a.Facts.Focus.CoverageWorkItemIDs[0]
	row, bound := currentRuntimeCWIBindingForFocus(a.Facts, coverageID)
	if !bound || row.CurrentBindingRef == nil || row.CurrentBindingRef.FocusID != a.Facts.Focus.ID {
		return false
	}
	for _, g := range a.SemanticPlanning.AllHistory() {
		if (g.Reason == runtimecontract.RuntimeSemanticPlanningRetirementResourceInvalidated || g.Reason == runtimecontract.RuntimeSemanticPlanningRetirementCatalogRefresh) &&
			g.Snapshot.Phase == runtimecontract.RuntimeSemanticPlanningSealed &&
			g.Snapshot.Manifest != nil &&
			g.Snapshot.Manifest.Hash == row.CurrentBindingRef.SemanticManifestHash {
			return true
		}
	}
	return false
}

func settleRuntimeFailureInputReview(a RuntimeAggregate, l runtimecontract.RuntimeSemanticPlanningLedger, conclusion string) (RuntimeAggregate, bool, error) {
	s := l.FailureInputReview
	if s == nil {
		return a, false, nil
	}
	fact, op, receipt, err := runtimeFailureInputReviewSource(a, *s, a.SemanticPlanning.HistoryCount())
	if err != nil {
		return a, false, err
	}
	// Work on detached state: unsupported maintenance must leave the original
	// binding/failure untouched for the existing explicit conflict route.
	a = snapshotRuntimeAggregateWithSharedHistory(a)
	// A factual clarification may have replaced the mutable failure. Restore
	// only the exact original rejected receipt's failure at this new SM-2 boundary.
	originalFailure := failureFactFromOperationReceiptFeedback(receipt)
	if originalFailure == nil {
		return a, false, common.ErrConflict
	}
	if err := replaceRuntimeFailureAuthority(&a.Facts, *originalFailure, runtimeFailureAuthorityRetire, nil); err != nil {
		return a, false, err
	}
	if conclusion == runtimecontract.RuntimeValidationInputConflict {
		carriedRepair := a.Facts.Repair.Normalized()
		if err := retireRuntimeValidationRepairBinding(&a, s.Feedback.CoverageWorkItemID, s.BindingRef, string(fact.ID), runtimecontract.RuntimeCWIBindingRetirementValidationFailureInputConflict); err != nil {
			return a, false, err
		}
		carriedRepair.FocusID, carriedRepair.SliceID = a.Facts.Focus.ID, a.Facts.Focus.SliceID
		a.Facts.Repair = carriedRepair
		a.Facts.Failure = nil
		a.Facts.RepairDirective = nil
		a.SemanticPlanning = l
		return retireRuntimeInputReviewForRevision(a)
	}
	if conclusion != runtimecontract.RuntimeValidationInputConsistent {
		return a, false, nil
	}
	if err := retireSemanticPlanningRequestSessions(&a, l, "validation_failure_input_reviewed"); err != nil {
		return a, false, err
	}
	a.SemanticPlanning = runtimeFailureInputReviewRequiredLedger(l, nil)
	generation := runtimecontract.RuntimeSemanticPlanningGeneration{Reason: runtimecontract.RuntimeSemanticPlanningRetirementFailureInputReviewed, RetiredAtStateRevision: a.StateRevision + 1, Snapshot: l.WithoutHistory().CloneRaw()}
	a.SemanticPlanning, err = a.SemanticPlanning.AppendHistory(generation)
	if err != nil {
		return a, false, err
	}
	reopenFallback, fallbackErr := runtimeValidationFailureHasImplementationReopenFallback(a, fact, op)
	if fallbackErr != nil {
		return a, false, fallbackErr
	}
	if !reopenFallback {
		// A consistent input review cannot invent missing implementation behavior.
		if unavailable, err := markValidationFailureDiagnosticUnavailable(&a, fact); err != nil {
			return a, false, err
		} else if unavailable {
			a.Facts, a.Decision, err = reduceRuntimeAggregateWithDirective(a, a.Facts, nil)
			return a, true, err
		}
	}
	// The unchanged original repair route still owns target acquisition, fence,
	// attempt limits and effect authority. A review does not reserve a new budget.
	opened, err := openRuntimeValidationFailureRepairGeneration(&a, fact, op)
	if err != nil {
		return a, false, err
	}
	if !opened && !a.Facts.Repair.Exhausted {
		// Review does not supply a missing resource-owner repair surface.
		terminated, err := markRuntimeValidationFailureRepairSurfaceUnavailable(&a, fact, op)
		if err != nil {
			return a, false, err
		}
		if !terminated {
			if _, err := markRuntimeValidationFailureRepairRouteUnavailable(&a, fact, op); err != nil {
				return a, false, err
			}
		}
	}
	a.Facts, a.Decision, err = reduceRuntimeAggregateWithDirective(a, a.Facts, nil)
	return a, true, err
}

// Source validation checks identities and committed receipt/fact integrity;
// it does not replay the original review's business judgment on Load/recovery.
// historyCutoff bounds prior-history inspection to the generation at
// AllHistory()[historyCutoff] (or a.SemanticPlanning.HistoryCount() for the
// active ledger), ensuring future generations never leak into historical checks.
func runtimeFailureInputReviewSource(a RuntimeAggregate, s runtimecontract.RuntimeValidationFailureInputReview, historyCutoff int) (runtimecontract.EvidenceFact, runtimecontract.RuntimeOperation, runtimecontract.RuntimeOperationReceipt, error) {
	var emptyFact runtimecontract.EvidenceFact
	var emptyOp runtimecontract.RuntimeOperation
	var emptyReceipt runtimecontract.RuntimeOperationReceipt
	if historyCutoff < 0 || historyCutoff > a.SemanticPlanning.HistoryCount() {
		return emptyFact, emptyOp, emptyReceipt, common.ErrConflict
	}
	if err := s.Validate(); err != nil {
		return emptyFact, emptyOp, emptyReceipt, err
	}
	f := s.Feedback
	if f.WorkspaceID != a.Facts.WorkspaceID || f.RunID != a.Facts.RunID || f.DefinitionRevision != a.Definition.Revision || f.StartupInputHash != a.Definition.StartupInputHash {
		return emptyFact, emptyOp, emptyReceipt, common.ErrConflict
	}
	fact, found := runtimeRejectedEvidenceFactForEvent(a.Facts.Evidence.Rejected, string(f.EvidenceID))
	dispatch, _, dispatched := operationReceiptDispatch(a, f.DispatchID)
	op, operated := candidateOperationByID(dispatch.Candidate, f.OperationID)
	execution, executed := operationExecutionRecord(dispatch.OperationExecutions, f.OperationID)
	receipt, received := runtimecontract.RuntimeOperationReceiptForExecutionKeyFence(a.OperationReceipts, execution.ExecutionKey, execution.Fence)
	if !found || !dispatched || !operated || !executed || !received || fact.DispatchID != dispatch.ID || fact.OperationID != op.ID ||
		runtimecontract.StableRuntimeEvidenceFactHash(fact) != s.EvidenceHash || fact.FailureSignature != f.FailureSignature ||
		execution.State != runtimecontract.OperationExecutionEvidenceCommitted || execution.EvidenceFactHash != s.EvidenceHash || execution.EvidenceFactID != fact.ID ||
		execution.OwnerReceiptRef != f.ReceiptRef || execution.OwnerReceiptHash != f.ReceiptHash || runtimecontract.StableRuntimeOperationReceiptHash(receipt) != f.ReceiptHash || receipt.Outcome != runtimecontract.RuntimeOperationOutcomeRejected {
		return emptyFact, emptyOp, emptyReceipt, fmt.Errorf("%w: failure input review original source missing or changed", common.ErrConflict)
	}
	if fact.Kind != runtimecontract.EvidenceKindValidation || fact.Revision != f.EvidenceRevision || !slices.Contains(op.BindingRefs, s.BindingRef.BindingID) {
		return emptyFact, emptyOp, emptyReceipt, common.ErrConflict
	}
	var validationDiag *runtimecontract.ValidationFailureDiagnostic
	if receipt.Feedback != nil && receipt.Feedback.OriginalDiagnostic != nil {
		validationDiag = receipt.Feedback.OriginalDiagnostic.ValidationDiagnostic
	}
	binding, bound := runtimecontract.CoverageEvidenceBindingForRef(dispatch.CoverageBindings, s.BindingRef.BindingID)
	if !bound || binding.Hash != s.BindingRef.BindingHash || binding.FocusID != s.BindingRef.FocusID || binding.CoverageWorkItemID != f.CoverageWorkItemID || runtimecontract.RuntimeValidationFailureFingerprintForDiagnostic(fact, validationDiag, binding) != s.FailureFingerprint {
		return emptyFact, emptyOp, emptyReceipt, common.ErrConflict
	}
	if f.Validation != nil && f.Validation.FailureDetailsIncomplete &&
		!runtimecontract.RuntimeValidationDiagnosticIsProtectedInputAssertionCapacityExceeded(validationDiag, fact.Validation) &&
		!(runtimecontract.RuntimeValidationDiagnosticIsProtectedInputContractViolation(validationDiag, fact.Validation) && f.Validation.SourceInputFailure == "" && !f.Validation.ChecksTruncated) {
		return emptyFact, emptyOp, emptyReceipt, common.ErrConflict
	}
	diagnostic, err := runtimecontract.ProjectRuntimeSemanticExecutionDiagnostic(receipt.Feedback, f.OwnerModuleID)
	if err != nil || !reflect.DeepEqual(f.Validation, runtimecontract.ProjectRuntimeValidationExecutionFeedback(receipt.Evidence.Validation)) || !reflect.DeepEqual(f.Diagnostic, diagnostic) {
		return emptyFact, emptyOp, emptyReceipt, common.ErrConflict
	}
	previous, err := runtimeFailurePreviousInputReview(a, s.BindingRef, s.SubjectHash, f.CoverageWorkItemID, historyCutoff)
	if err != nil || !reflect.DeepEqual(previous, f.PreviousInputReview) {
		return emptyFact, emptyOp, emptyReceipt, fmt.Errorf("failure input review prior report missing or changed")
	}
	if !reflect.DeepEqual(runtimeFailurePriorInputRevisions(a, f.CoverageWorkItemID, historyCutoff), f.PriorInputRevisions) {
		return emptyFact, emptyOp, emptyReceipt, fmt.Errorf("failure input review prior input revisions missing or changed")
	}
	subjectFound := 0
	var originalManifest *runtimecontract.RuntimeSemanticPlanManifest
	for _, ledger := range runtimeFailureInputReviewLedgersUpTo(a.SemanticPlanning, historyCutoff) {
		if ledger.Manifest == nil || ledger.Manifest.Hash != s.BindingRef.SemanticManifestHash {
			continue
		}
		if originalManifest != nil {
			if !reflect.DeepEqual(*originalManifest, *ledger.Manifest) {
				return emptyFact, emptyOp, emptyReceipt, common.ErrConflict
			}
			continue
		}
		originalManifest = ledger.Manifest
		for _, catalog := range ledger.Manifest.OwnerCatalogs {
			for _, surface := range catalog.ValidationSurfaces {
				for _, input := range surface.ProofRequirementBindings {
					if input.CoverageWorkItemID == f.CoverageWorkItemID && input.InputReview != nil && input.InputReview.Hash == s.SubjectHash {
						subjectFound++
					}
				}
			}
		}
	}
	if subjectFound != 1 {
		return emptyFact, emptyOp, emptyReceipt, fmt.Errorf("failure input review lost unique original subject: matches=%d manifest=%s phase=%s", subjectFound, s.BindingRef.SemanticManifestHash, a.SemanticPlanning.Phase)
	}
	return fact, op, receipt, nil
}

func markRuntimeFailureInputReviewUnavailable(a *RuntimeAggregate, code, message string) error {
	failure := a.Facts.Failure.Clone()
	failure.Class = runtimecontract.FailureClassNoProgressExhausted
	failure.Code, failure.Message = code, message
	return replaceRuntimeFailureAuthority(&a.Facts, failure, runtimeFailureAuthorityRetire, nil)
}

// Consume the original accepted batch body, without replaying its semantic
// judgment. A retained copy of the same formal batch is the same source.
func runtimeFailurePreviousInputReview(a RuntimeAggregate, ref runtimecontract.RuntimeCWIBindingRef, subject string, cwi common.CoverageWorkItemID, historyCutoff int) (*runtimecontract.RuntimeValidationInputReviewFeedback, error) {
	var result *runtimecontract.RuntimeValidationInputReviewFeedback
	for _, l := range runtimeFailureInputReviewLedgersUpTo(a.SemanticPlanning, historyCutoff) {
		if l.Manifest == nil || l.Manifest.Hash != ref.SemanticManifestHash {
			continue
		}
		for _, d := range l.BatchDocuments {
			batch, found := runtimeSemanticBatch(l.Batches, d.BatchID)
			if !found || !runtimecontract.RuntimeSemanticAcceptedBatchAddressesBinding(batch, d, cwi, ref) {
				continue
			}
			for _, p := range d.Proposals {
				if p.CoverageWorkItemID != cwi || p.ValidationInputReview == nil || p.ValidationInputReview.SubjectHash != subject {
					continue
				}
				b, ok := runtimecontract.RuntimeSemanticValidationInputReviewBinding(p, l.Manifest.OwnerCatalogs)
				if !ok {
					return nil, common.ErrConflict
				}
				source := l
				source.LogicalRequestID = batch.RequestLogicalID
				f := runtimecontract.RuntimeValidationInputReviewFeedback{ReviewRef: runtimeInputReviewRef(a, source, d), ProtocolRef: b.InputReview.ProtocolRef, CoverageWorkItemID: cwi, RequirementHash: b.RequirementHash, ReportHash: runtimecontract.StableRuntimeValidationInputReviewHash(*p.ValidationInputReview), Report: p.ValidationInputReview.Clone()}
				if err := f.Validate(); err != nil {
					return nil, err
				}
				if result != nil && !reflect.DeepEqual(*result, f) {
					return nil, fmt.Errorf("failure input review has ambiguous prior formal report")
				}
				result = &f
			}
		}
	}
	if result == nil {
		return nil, fmt.Errorf("failure input review lost original accepted report")
	}
	return result, nil
}

func runtimeFailurePriorInputRevisions(a RuntimeAggregate, cwi common.CoverageWorkItemID, historyCutoff int) []runtimecontract.RuntimeValidationPriorInputRevision {
	var revisions []runtimecontract.RuntimeValidationPriorInputRevision
	for idx, g := range a.SemanticPlanning.AllHistory() {
		if idx >= historyCutoff {
			break
		}
		if g.Reason != runtimecontract.RuntimeSemanticPlanningRetirementInputRevision {
			continue
		}
		rev, err := runtimecontract.CompileRuntimeValidationInputRevisionGeneration(g)
		if err != nil || rev == nil || rev.Binding.CoverageWorkItemID != cwi || len(rev.InputTargetRefs) == 0 {
			continue
		}
		reason := ""
		if o := rev.OwnerObservation; o != nil {
			for _, surface := range o.Catalog.ValidationSurfaces {
				for _, u := range surface.ProofRequirementUnavailabilities {
					if u.Requirement.Hash == rev.Binding.RequirementHash && u.OriginalDiagnostic != nil {
						reason = strings.TrimSpace(u.OriginalDiagnostic.OriginalMessage)
						if reason == "" {
							reason = strings.TrimSpace(u.OriginalDiagnostic.OriginalCode)
						}
						break
					}
				}
				if reason != "" {
					break
				}
			}
		}
		if reason == "" {
			for _, check := range rev.Report.Checks {
				if check.Conclusion == runtimecontract.RuntimeValidationInputConflict && strings.TrimSpace(check.Reason) != "" {
					reason = strings.TrimSpace(check.Reason)
					break
				}
			}
		}
		if reason == "" {
			for _, src := range rev.Report.DiagnosticSources {
				if src.Conclusion == runtimecontract.RuntimeValidationInputConflict && strings.TrimSpace(src.Reason) != "" {
					reason = strings.TrimSpace(src.Reason)
					break
				}
			}
		}
		if reason == "" {
			reason = "prior input conflict revision"
		}
		if len(reason) > 512 {
			// Trim cleanly on UTF-8 rune boundary.
			for len(reason) > 512 {
				_, size := utf8.DecodeLastRuneInString(reason)
				if size <= 0 {
					break
				}
				reason = reason[:len(reason)-size]
			}
			reason = strings.TrimSpace(reason)
			if reason == "" {
				reason = "prior input conflict revision"
			}
		}
		if !utf8.ValidString(reason) {
			reason = "prior input conflict revision"
		}
		targets := rev.TargetRefs()
		slices.Sort(targets)
		targets = slices.Compact(targets)
		if len(targets) == 0 {
			continue
		}
		revisions = append(revisions, runtimecontract.RuntimeValidationPriorInputRevision{
			TargetRefs: targets,
			Reason:     reason,
		})
	}
	if len(revisions) == 0 {
		return nil
	}
	if len(revisions) > runtimecontract.RuntimeValidationPriorInputRevisionsMaxCount {
		revisions = revisions[len(revisions)-runtimecontract.RuntimeValidationPriorInputRevisionsMaxCount:]
	}
	return revisions
}
