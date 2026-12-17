package runtime

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

var errRuntimeSemanticBindingPreimageViolation = errors.New("runtime semantic binding preimage violation")

func runtimeSemanticBindingPreimageViolation(err error) error {
	if err == nil || errors.Is(err, errRuntimeSemanticBindingPreimageViolation) {
		return err
	}
	return fmt.Errorf("%w: %v", errRuntimeSemanticBindingPreimageViolation, err)
}

func runtimeSemanticBindingPreimageViolationf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errRuntimeSemanticBindingPreimageViolation, fmt.Sprintf(format, args...))
}

// runtimeSemanticBindingPreimage is the immutable result of replaying one
// persisted semantic-plan batch.  The inventory is invocation-local: it does
// not become another authority ledger and cannot select an operation or a
// transition.
type runtimeSemanticBindingPreimage struct {
	manifestHash string
	focus        runtimecontract.CoverageFocus
	binding      runtimecontract.CoverageEvidenceBinding
}

type runtimeSemanticBindingPreimageInventory struct {
	byBindingID map[string]runtimeSemanticBindingPreimage
	byFocusID   map[string][]runtimeSemanticBindingPreimage
}

// validateRuntimeSemanticBindingPreimages prevents semantic binding authority
// from being self-certified by coordinated rewrites of Focus, candidate
// manifest, accepted-attempt and dispatch copies.  Every such projection must
// replay exactly from the persisted semantic manifest, provider document and
// capability-owner feasibility facts that preceded it.
//
// This is an aggregate-only invariant.  It performs no I/O, normalization
// repair, owner call, action selection or aggregate mutation.
func validateRuntimeSemanticBindingPreimages(a RuntimeAggregate) error {
	return validateRuntimeSemanticBindingPreimagesInGate(a, nil)
}

func validateRuntimeSemanticBindingPreimagesTransitionInGate(
	previous *RuntimeAggregate,
	a RuntimeAggregate,
	changedBindingFacts bool,
	changedSemanticPlanning bool,
	gate *runtimecontract.RuntimeOwnerInvariantSourceGate,
) error {
	if previous == nil || changedBindingFacts || changedSemanticPlanning ||
		len(a.CandidateRequestSessions) < len(previous.CandidateRequestSessions) ||
		len(a.CandidateAttempts) < len(previous.CandidateAttempts) ||
		len(a.CompletedDispatches) < len(previous.CompletedDispatches) {
		return validateRuntimeSemanticBindingPreimagesInGate(a, gate)
	}
	var changedSessions []int
	for i, session := range a.CandidateRequestSessions {
		if session.CandidateManifest == nil ||
			!runtimeSemanticBindingProjectionState(runtimecontract.ConvergenceState(strings.TrimSpace(string(session.CandidateManifest.State)))) {
			continue
		}
		if i < len(previous.CandidateRequestSessions) && runtimecontract.RuntimeRawEqual(session, previous.CandidateRequestSessions[i]) {
			continue
		}
		changedSessions = append(changedSessions, i)
	}
	var changedAttempts []int
	for i, attempt := range a.CandidateAttempts {
		acceptedProjection := attempt.State == runtimecontract.RuntimeCandidateAttemptStateAccepted &&
			runtimeSemanticBindingProjectionState(attempt.Transaction.State)
		compiledProjection := (attempt.CompiledValidation != nil &&
			attempt.CompiledValidation.CandidateManifest != nil &&
			runtimeSemanticBindingProjectionState(attempt.CompiledValidation.CandidateManifest.State)) ||
			(attempt.CompiledAssessment != nil &&
				attempt.CompiledAssessment.CandidateManifest != nil &&
				runtimeSemanticBindingProjectionState(attempt.CompiledAssessment.CandidateManifest.State))
		if !acceptedProjection && !compiledProjection {
			continue
		}
		if i < len(previous.CandidateAttempts) && runtimecontract.RuntimeRawEqual(attempt, previous.CandidateAttempts[i]) {
			continue
		}
		changedAttempts = append(changedAttempts, i)
	}
	activeChanged := a.ActiveDispatch != nil &&
		runtimeSemanticBindingProjectionState(a.ActiveDispatch.Transaction.State) &&
		(previous.ActiveDispatch == nil || !runtimecontract.RuntimeRawEqual(*a.ActiveDispatch, *previous.ActiveDispatch))
	var changedDispatches []int
	for i, dispatch := range a.CompletedDispatches {
		if !runtimeSemanticBindingProjectionState(dispatch.Transaction.State) {
			continue
		}
		if i < len(previous.CompletedDispatches) && runtimecontract.RuntimeRawEqual(dispatch, previous.CompletedDispatches[i]) {
			continue
		}
		changedDispatches = append(changedDispatches, i)
	}
	if len(changedSessions) == 0 && len(changedAttempts) == 0 && !activeChanged && len(changedDispatches) == 0 {
		return nil
	}
	inventory, err := buildRuntimeSemanticBindingPreimageInventoryInGate(a.SemanticPlanning, gate)
	if err != nil {
		return runtimeSemanticBindingPreimageViolation(err)
	}
	for _, index := range changedSessions {
		if err := validateCandidateSessionBindingPreimage(index, a.CandidateRequestSessions[index], inventory); err != nil {
			return err
		}
	}
	for _, index := range changedAttempts {
		if err := validateCandidateAttemptBindingPreimage(index, a.CandidateAttempts[index], inventory); err != nil {
			return runtimeSemanticBindingPreimageViolation(err)
		}
	}
	if activeChanged {
		if err := validateRuntimeSemanticBindingProjectionPreimage(
			"active dispatch", a.ActiveDispatch.Transaction.FocusID, a.ActiveDispatch.CoverageBindings, inventory,
		); err != nil {
			return runtimeSemanticBindingPreimageViolation(err)
		}
	}
	for _, index := range changedDispatches {
		dispatch := a.CompletedDispatches[index]
		if err := validateRuntimeSemanticBindingProjectionPreimage(
			fmt.Sprintf("completed dispatch %d", index), dispatch.Transaction.FocusID, dispatch.CoverageBindings, inventory,
		); err != nil {
			return runtimeSemanticBindingPreimageViolation(err)
		}
	}
	return nil
}

func validateCandidateAttemptBindingPreimage(index int, attempt runtimecontract.RuntimeCandidateAttemptRecord, inventory runtimeSemanticBindingPreimageInventory) error {
	if attempt.State == runtimecontract.RuntimeCandidateAttemptStateAccepted &&
		runtimeSemanticBindingProjectionState(attempt.Transaction.State) {
		if err := validateRuntimeSemanticBindingProjectionPreimage(
			fmt.Sprintf("accepted candidate attempt %d", index), attempt.Transaction.FocusID, attempt.AdmissionCoverageBindings, inventory,
		); err != nil {
			return err
		}
	}
	if attempt.CompiledValidation != nil && attempt.CompiledValidation.CandidateManifest != nil {
		manifest := attempt.CompiledValidation.CandidateManifest.Normalized()
		if runtimeSemanticBindingProjectionState(manifest.State) {
			if err := validateRuntimeSemanticBindingProjectionPreimage(
				fmt.Sprintf("compiled validation attempt %d", index), attempt.Transaction.FocusID, manifest.Bindings, inventory,
			); err != nil {
				return err
			}
		}
	}
	if attempt.CompiledAssessment != nil && attempt.CompiledAssessment.CandidateManifest != nil {
		manifest := attempt.CompiledAssessment.CandidateManifest.Normalized()
		if runtimeSemanticBindingProjectionState(manifest.State) {
			if err := validateRuntimeSemanticBindingProjectionPreimage(
				fmt.Sprintf("compiled assessment attempt %d", index), attempt.Transaction.FocusID, manifest.Bindings, inventory,
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateCandidateSessionBindingPreimage(index int, session runtimecontract.RuntimeCandidateRequestSession, inventory runtimeSemanticBindingPreimageInventory) error {
	if session.CandidateManifest == nil ||
		!runtimeSemanticBindingProjectionState(runtimecontract.ConvergenceState(strings.TrimSpace(string(session.CandidateManifest.State)))) {
		return nil
	}
	manifest := session.CandidateManifest.Normalized()
	if !runtimeSemanticBindingProjectionState(manifest.State) {
		return nil
	}
	if err := validateRuntimeSemanticBindingProjectionPreimage(
		fmt.Sprintf("candidate request session %d", index), session.Transaction.FocusID, manifest.Bindings, inventory,
	); err != nil {
		return runtimeSemanticBindingPreimageViolation(err)
	}
	return nil
}

func validateRuntimeSemanticBindingPreimagesInGate(a RuntimeAggregate, gate *runtimecontract.RuntimeOwnerInvariantSourceGate) error {
	inventory, err := buildRuntimeSemanticBindingPreimageInventoryInGate(a.SemanticPlanning, gate)
	if err != nil {
		return runtimeSemanticBindingPreimageViolation(err)
	}
	focusInventory, retiredCarryoverByCWI, carryoverErr := buildRuntimeFocusPreimageInventoryWithCarryover(a, inventory)
	if carryoverErr != nil {
		return runtimeSemanticBindingPreimageViolation(carryoverErr)
	}
	if len(focusInventory.byBindingID) == 0 && runtimeFactsCarrySemanticBindingProjection(a.Facts) {
		historyBatches, historyDocuments, historyResults := 0, 0, 0
		for _, generation := range a.SemanticPlanning.AllHistory() {
			historyBatches += len(generation.Snapshot.Batches)
			historyDocuments += len(generation.Snapshot.BatchDocuments)
			historyResults += len(generation.Snapshot.BatchFeasibilityResults)
		}
		return runtimeSemanticBindingPreimageViolationf(
			"runtime aggregate semantic binding projection has no replayable provider/owner batch preimage (phase=%s active=%d/%d/%d history=%d/%d/%d)",
			a.SemanticPlanning.Phase,
			len(a.SemanticPlanning.Batches), len(a.SemanticPlanning.BatchDocuments), len(a.SemanticPlanning.BatchFeasibilityResults),
			historyBatches, historyDocuments, historyResults,
		)
	}

	if err := validateRuntimeSemanticFocusPreimages(a.Facts, focusInventory, retiredCarryoverByCWI); err != nil {
		return runtimeSemanticBindingPreimageViolation(err)
	}
	for index, session := range a.CandidateRequestSessions {
		if err := validateCandidateSessionBindingPreimage(index, session, inventory); err != nil {
			return err
		}
	}
	for index, attempt := range a.CandidateAttempts {
		if err := validateCandidateAttemptBindingPreimage(index, attempt, inventory); err != nil {
			return runtimeSemanticBindingPreimageViolation(err)
		}
	}
	if a.ActiveDispatch != nil && runtimeSemanticBindingProjectionState(a.ActiveDispatch.Transaction.State) {
		if err := validateRuntimeSemanticBindingProjectionPreimage(
			"active dispatch", a.ActiveDispatch.Transaction.FocusID, a.ActiveDispatch.CoverageBindings, inventory,
		); err != nil {
			return runtimeSemanticBindingPreimageViolation(err)
		}
	}
	for index, dispatch := range a.CompletedDispatches {
		if !runtimeSemanticBindingProjectionState(dispatch.Transaction.State) {
			continue
		}
		if err := validateRuntimeSemanticBindingProjectionPreimage(
			fmt.Sprintf("completed dispatch %d", index), dispatch.Transaction.FocusID, dispatch.CoverageBindings, inventory,
		); err != nil {
			return runtimeSemanticBindingPreimageViolation(err)
		}
	}
	return nil
}

func runtimeFactsCarrySemanticBindingProjection(facts runtimecontract.RuntimeFacts) bool {
	if len(facts.Focus.CoverageEvidenceBindings) != 0 {
		return true
	}
	for i := range facts.RemainingFocuses {
		if len(facts.RemainingFocuses[i].CoverageEvidenceBindings) != 0 {
			return true
		}
	}
	for i := range facts.CompletedFocuses {
		if len(facts.CompletedFocuses[i].CoverageEvidenceBindings) != 0 {
			return true
		}
	}
	return false
}

func runtimeSemanticBindingProjectionState(state runtimecontract.ConvergenceState) bool {
	return state == runtimecontract.ConvergenceStateNeedStateChange ||
		state == runtimecontract.ConvergenceStateNeedValidation ||
		state == runtimecontract.ConvergenceStateNeedAssessment
}

func buildRuntimeSemanticBindingPreimageInventory(ledger runtimecontract.RuntimeSemanticPlanningLedger) (runtimeSemanticBindingPreimageInventory, error) {
	return buildRuntimeSemanticBindingPreimageInventoryInGate(ledger, nil)
}

func buildRuntimeSemanticBindingPreimageInventoryInGate(ledger runtimecontract.RuntimeSemanticPlanningLedger, gate *runtimecontract.RuntimeOwnerInvariantSourceGate) (runtimeSemanticBindingPreimageInventory, error) {
	inventory := runtimeSemanticBindingPreimageInventory{
		byBindingID: make(map[string]runtimeSemanticBindingPreimage),
		byFocusID:   make(map[string][]runtimeSemanticBindingPreimage),
	}
	// Detach only the active generation. Cloning before clearing History would
	// deep-copy every immutable generation and then traverse each one again
	// below, multiplying validation cost without strengthening the preimage
	// proof.
	active := ledger
	active = active.WithoutHistory()
	active = active.Clone()
	if err := addRuntimeSemanticLedgerBindingPreimagesInGate(&inventory, "active", active, gate); err != nil {
		return runtimeSemanticBindingPreimageInventory{}, err
	}
	for index, generation := range ledger.AllHistory() {
		if err := addRuntimeSemanticLedgerBindingPreimagesInGate(&inventory, fmt.Sprintf("history %d", index), generation.Snapshot, gate); err != nil {
			return runtimeSemanticBindingPreimageInventory{}, err
		}
	}
	return inventory, nil
}

func addRuntimeSemanticLedgerBindingPreimages(inventory *runtimeSemanticBindingPreimageInventory, label string, ledger runtimecontract.RuntimeSemanticPlanningLedger) error {
	return addRuntimeSemanticLedgerBindingPreimagesInGate(inventory, label, ledger, nil)
}

func addRuntimeSemanticLedgerBindingPreimagesInGate(inventory *runtimeSemanticBindingPreimageInventory, label string, ledger runtimecontract.RuntimeSemanticPlanningLedger, gate *runtimecontract.RuntimeOwnerInvariantSourceGate) error {
	if inventory == nil || ledger.Manifest == nil {
		return nil
	}
	rawManifest := *ledger.Manifest
	manifestHash := strings.TrimSpace(rawManifest.Hash)
	documents := make(map[string]runtimecontract.RuntimeSemanticPlanDocument, len(ledger.BatchDocuments))
	for _, document := range ledger.BatchDocuments {
		documents[document.BatchID] = document.Normalized()
	}
	results := make(map[string]runtimecontract.RuntimeSemanticPlanBatchFeasibilityResult, len(ledger.BatchFeasibilityResults))
	for _, result := range ledger.BatchFeasibilityResults {
		results[result.BatchID] = result.Normalized()
	}

	isImplWork := len(rawManifest.ProofObligations) == 1 && rawManifest.ProofObligations[0].ImplementationWork != nil
	for _, batch := range ledger.Batches {
		batch = batch.Normalized()
		if batch.State != runtimecontract.RuntimeSemanticPlanBatchAccepted {
			continue
		}
		document, documentFound := documents[batch.BatchID]
		if !documentFound {
			continue
		}
		feasibilities, feasibilityFound := runtimeSemanticBatchPreimageFeasibilities(ledger, batch, document, results)
		if !feasibilityFound {
			// An accepted working batch has not created binding authority until its
			// owner facts are archived (or retained in the current sealed working
			// set). Any projection that tries to use it will fail the lookup below.
			continue
		}
		if isImplWork {
			// working proof 的 accepted provider/owner preimage 不编译 terminal binding。
			// seal 后的 working authority 另由完整 ImplementationWork source join 验证。
			if rawManifest.ProofObligations[0].ImplementationWork.PurposeChoiceOnly {
				return fmt.Errorf("implementation purpose-choice cannot contain an accepted proof batch")
			}
			if err := gate.ValidateDocument(rawManifest, document); err != nil {
				return err
			}
			if document.BatchID != batch.BatchID || document.BatchSequence != batch.Sequence || batch.DocumentHash != runtimecontract.StableRuntimeSemanticPlanDocumentHash(document) || !sameCoverageIDs(document.BatchCoverageWorkItemIDs, batch.CoverageWorkItemIDs) {
				return fmt.Errorf("implementation accepted batch differs from original provider document")
			}
			if err := gate.ValidateFeasibilities(rawManifest, document, feasibilities, true); err != nil {
				return err
			}
			continue
		}
		focuses, _, err := gate.CompileAcceptedBatch(rawManifest, batch, document, feasibilities)
		if err != nil {
			return fmt.Errorf("runtime aggregate semantic binding preimage %s batch %q: %w", label, batch.BatchID, err)
		}
		for _, rawFocus := range focuses {
			focus := rawFocus.Normalized()
			for _, rawBinding := range focus.CoverageEvidenceBindings {
				binding := rawBinding.Normalized()
				preimage := runtimeSemanticBindingPreimage{manifestHash: manifestHash, focus: focus, binding: binding}
				if previous, duplicate := inventory.byBindingID[binding.ID]; duplicate {
					if previous.manifestHash != preimage.manifestHash ||
						!reflect.DeepEqual(previous.focus, preimage.focus) ||
						!reflect.DeepEqual(previous.binding, preimage.binding) {
						return fmt.Errorf("runtime aggregate semantic binding preimage %q conflicts across generations", binding.ID)
					}
					return fmt.Errorf("runtime aggregate semantic binding preimage %q is duplicated across generations", binding.ID)
				}
				inventory.byBindingID[binding.ID] = preimage
				inventory.byFocusID[focus.ID] = append(inventory.byFocusID[focus.ID], preimage)
			}
		}
	}
	return nil
}

func runtimeSemanticBatchPreimageFeasibilities(
	ledger runtimecontract.RuntimeSemanticPlanningLedger,
	batch runtimecontract.RuntimeSemanticPlanBatch,
	document runtimecontract.RuntimeSemanticPlanDocument,
	results map[string]runtimecontract.RuntimeSemanticPlanBatchFeasibilityResult,
) ([]runtimecontract.RuntimeSemanticProofFeasibility, bool) {
	if result, found := results[batch.BatchID]; found {
		return append([]runtimecontract.RuntimeSemanticProofFeasibility(nil), result.Feasibilities...), true
	}
	// The seal CAS retains the exact current batch document and owner facts even
	// before the archival projection event is observed. This is still an earlier
	// persisted preimage, not a reconstruction from Focus or dispatch copies.
	if ledger.Document != nil && ledger.Document.BatchID == batch.BatchID &&
		runtimecontract.StableRuntimeSemanticPlanDocumentHash(*ledger.Document) == runtimecontract.StableRuntimeSemanticPlanDocumentHash(document) &&
		ledger.DocumentHash == runtimecontract.StableRuntimeSemanticPlanDocumentHash(document) &&
		ledger.FeasibilitySetHash == runtimecontract.StableRuntimeSemanticFeasibilitySetHash(ledger.Feasibilities) &&
		len(ledger.Feasibilities) == len(document.Proposals) {
		return append([]runtimecontract.RuntimeSemanticProofFeasibility(nil), ledger.Feasibilities...), true
	}
	return nil, false
}

func expectedCarryoverBindingIdentity(runID common.RunID, cwiID common.CoverageWorkItemID, predBindingID, predBindingHash string) (string, string) {
	return runtimecontract.ExpectedCarryoverBindingIdentity(runID, cwiID, predBindingID, predBindingHash)
}

func buildRuntimeFocusPreimageInventoryWithCarryover(
	a RuntimeAggregate,
	semanticInventory runtimeSemanticBindingPreimageInventory,
) (runtimeSemanticBindingPreimageInventory, map[common.CoverageWorkItemID]runtimecontract.RuntimeCWIBindingRef, error) {
	focusInventory := runtimeSemanticBindingPreimageInventory{
		byBindingID: make(map[string]runtimeSemanticBindingPreimage, len(semanticInventory.byBindingID)),
		byFocusID:   make(map[string][]runtimeSemanticBindingPreimage, len(semanticInventory.byFocusID)),
	}
	for k, v := range semanticInventory.byBindingID {
		focusInventory.byBindingID[k] = v
	}
	for k, v := range semanticInventory.byFocusID {
		focusInventory.byFocusID[k] = append([]runtimeSemanticBindingPreimage(nil), v...)
	}
	if a.PredecessorCarryover == nil || a.PredecessorCarryover.Phase != runtimecontract.RuntimePredecessorCarryoverPhaseCompleted {
		return focusInventory, nil, nil
	}
	ledger := a.PredecessorCarryover.Normalized()
	admitted := make(map[common.CoverageWorkItemID]struct{}, len(ledger.AdmittedCoverageWorkItemIDs))
	for _, id := range ledger.AdmittedCoverageWorkItemIDs {
		admitted[id] = struct{}{}
	}
	focusByID := make(map[string]runtimecontract.CoverageFocus, 1+len(a.Facts.RemainingFocuses)+len(a.Facts.CompletedFocuses))
	for _, rawFocus := range append(append([]runtimecontract.CoverageFocus{a.Facts.Focus}, a.Facts.RemainingFocuses...), a.Facts.CompletedFocuses...) {
		focus := rawFocus.Normalized()
		if focus.ID != "" {
			focusByID[focus.ID] = focus
		}
	}
	retiredByCWI := make(map[common.CoverageWorkItemID]runtimecontract.RuntimeCWIBindingRef)
	for _, item := range a.Facts.Coverage {
		if item.PredecessorCarryover == nil {
			continue
		}
		if _, ok := admitted[item.ID]; !ok {
			return runtimeSemanticBindingPreimageInventory{}, nil, fmt.Errorf("coverage item %q carryover proof is outside admitted ledger", item.ID)
		}
		proof := item.PredecessorCarryover.Normalized()
		if err := proof.Validate(); err != nil {
			return runtimeSemanticBindingPreimageInventory{}, nil, fmt.Errorf("coverage item %q carryover proof: %w", item.ID, err)
		}
		if proof.PredecessorRunID != ledger.PredecessorRunID ||
			proof.ReconciliationRequestID != ledger.RequestID ||
			proof.ReconciliationBatchHash != ledger.BatchHash ||
			proof.VerifiedAtStateRevision != ledger.VerifiedAtStateRevision {
			return runtimeSemanticBindingPreimageInventory{}, nil, fmt.Errorf("coverage item %q carryover proof mismatches Run ledger", item.ID)
		}
		expectedFocusID, expectedBindingID := expectedCarryoverBindingIdentity(a.Facts.RunID, item.ID, proof.PredecessorBindingID, proof.PredecessorBindingHash)
		if !proof.Active {
			retiredByCWI[item.ID] = runtimecontract.RuntimeCWIBindingRef{
				FocusID:   expectedFocusID,
				BindingID: expectedBindingID,
			}
			continue
		}
		if item.CurrentBindingRef == nil ||
			item.FocusID != expectedFocusID ||
			item.CurrentBindingRef.BindingID != expectedBindingID ||
			item.CurrentBindingRef.FocusID != expectedFocusID {
			return runtimeSemanticBindingPreimageInventory{}, nil, fmt.Errorf("coverage item %q active carryover binding mismatches expected identity", item.ID)
		}
		focus, found := focusByID[expectedFocusID]
		if !found || len(focus.CoverageEvidenceBindings) != 1 {
			return runtimeSemanticBindingPreimageInventory{}, nil, fmt.Errorf("coverage item %q active carryover focus %q missing single binding", item.ID, expectedFocusID)
		}
		binding := focus.CoverageEvidenceBindings[0].Normalized()
		expectedBindingHash := runtimecontract.StableCoverageEvidenceBindingHash(binding)
		if binding.ID != expectedBindingID ||
			binding.FocusID != expectedFocusID ||
			binding.CoverageWorkItemID != item.ID ||
			binding.DefinitionRevision != a.Facts.DefinitionRevision ||
			binding.Hash != expectedBindingHash {
			return runtimeSemanticBindingPreimageInventory{}, nil, fmt.Errorf("coverage item %q active carryover binding fails structural verification", item.ID)
		}
		expectedRef := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(binding, item.CurrentBindingRef.SemanticManifestHash)
		if !runtimecontract.SameRuntimeCWIBindingRef(*item.CurrentBindingRef, expectedRef) {
			return runtimeSemanticBindingPreimageInventory{}, nil, fmt.Errorf("coverage item %q active carryover binding ref mismatch", item.ID)
		}
		if err := runtimecontract.ValidateCoverageEvidenceBindingsForFocus(focus, a.Facts.DefinitionRevision); err != nil {
			return runtimeSemanticBindingPreimageInventory{}, nil, fmt.Errorf("coverage item %q active carryover focus invalid: %w", item.ID, err)
		}
		preimage := runtimeSemanticBindingPreimage{
			manifestHash: item.CurrentBindingRef.SemanticManifestHash,
			focus:        focus,
			binding:      binding,
		}
		focusInventory.byBindingID[binding.ID] = preimage
		focusInventory.byFocusID[focus.ID] = append(focusInventory.byFocusID[focus.ID], preimage)
	}
	return focusInventory, retiredByCWI, nil
}

func validateRuntimeSemanticFocusPreimages(
	facts runtimecontract.RuntimeFacts,
	inventory runtimeSemanticBindingPreimageInventory,
	retiredCarryoverByCWI map[common.CoverageWorkItemID]runtimecontract.RuntimeCWIBindingRef,
) error {
	checkFocus := func(index int, rawFocus *runtimecontract.CoverageFocus) error {
		if len(rawFocus.CoverageEvidenceBindings) == 0 {
			return nil
		}
		focus := rawFocus.Normalized()
		if len(focus.CoverageEvidenceBindings) == 0 {
			return nil
		}
		if len(focus.CoverageEvidenceBindings) != 1 {
			return fmt.Errorf("runtime aggregate semantic focus projection %d does not match one compiled CWI preimage", index)
		}
		binding := focus.CoverageEvidenceBindings[0].Normalized()
		preimage, found := inventory.byBindingID[binding.ID]
		if !found {
			available := make([]string, 0, len(inventory.byBindingID))
			for id := range inventory.byBindingID {
				available = append(available, id)
			}
			sort.Strings(available)
			return fmt.Errorf("runtime aggregate semantic focus %q binding %q has no exact provider/owner preimage (replayed=%s)", focus.ID, binding.ID, strings.Join(available, ","))
		}
		if preimage.binding.Hash != binding.Hash || !reflect.DeepEqual(preimage.binding, binding) {
			return fmt.Errorf("runtime aggregate semantic focus %q binding %q differs from its exact provider/owner preimage", focus.ID, binding.ID)
		}
		if !reflect.DeepEqual(preimage.focus, focus) {
			return fmt.Errorf("runtime aggregate semantic focus %q differs from binding %q provider/owner preimage", focus.ID, binding.ID)
		}
		return nil
	}
	index := 0
	if err := checkFocus(index, &facts.Focus); err != nil {
		return err
	}
	index++
	for i := range facts.RemainingFocuses {
		if err := checkFocus(index, &facts.RemainingFocuses[i]); err != nil {
			return err
		}
		index++
	}
	for i := range facts.CompletedFocuses {
		if err := checkFocus(index, &facts.CompletedFocuses[i]); err != nil {
			return err
		}
		index++
	}
	for i := range facts.CWISuspensions {
		if err := checkFocus(index, &facts.CWISuspensions[i].FrozenFocus); err != nil {
			return err
		}
		index++
	}

	currentFocuses := make([]runtimecontract.CoverageFocus, 0)
	for _, item := range facts.Coverage {
		for lineageIndex, rawRef := range item.BindingLineage {
			ref := rawRef.Normalized()
			if retired, ok := retiredCarryoverByCWI[item.ID]; ok && ref.BindingID == retired.BindingID && ref.FocusID == retired.FocusID {
				continue
			}
			if _, err := runtimeSemanticBindingPreimageForRef(item.ID, ref, inventory); err != nil {
				return fmt.Errorf("runtime aggregate CWI %q binding lineage %d: %w", item.ID, lineageIndex, err)
			}
		}
		if item.CurrentBindingRef == nil {
			continue
		}
		preimage, err := runtimeSemanticBindingPreimageForRef(item.ID, *item.CurrentBindingRef, inventory)
		if err != nil {
			return fmt.Errorf("runtime aggregate CWI %q current binding: %w", item.ID, err)
		}
		currentFocuses = append(currentFocuses, preimage.focus)
	}

	expected := runtimecontract.RuntimeCWIReconciliationContract{}
	if len(currentFocuses) != 0 {
		var err error
		expected, err = runtimecontract.CompileRuntimeCWIReconciliationContract(facts.DefinitionRevision, currentFocuses)
		if err != nil {
			return fmt.Errorf("runtime aggregate semantic reconciliation preimage: %w", err)
		}
	}
	if !runtimecontract.SameRuntimeCWIReconciliationContract(expected, facts.ReconciliationContract) {
		return fmt.Errorf("runtime aggregate reconciliation contract has no exact semantic binding preimage")
	}
	return nil
}

func runtimeSemanticBindingPreimageForRef(
	coverageID common.CoverageWorkItemID,
	ref runtimecontract.RuntimeCWIBindingRef,
	inventory runtimeSemanticBindingPreimageInventory,
) (runtimeSemanticBindingPreimage, error) {
	ref = ref.Normalized()
	preimage, found := inventory.byBindingID[ref.BindingID]
	if !found || preimage.manifestHash != ref.SemanticManifestHash ||
		preimage.binding.CoverageWorkItemID != coverageID ||
		preimage.binding.Hash != ref.BindingHash || preimage.focus.ID != ref.FocusID {
		return runtimeSemanticBindingPreimage{}, fmt.Errorf("binding %q has no exact semantic provider/owner preimage", ref.BindingID)
	}
	return preimage, nil
}

func validateRuntimeSemanticBindingProjectionPreimage(
	label string,
	focusID string,
	actual []runtimecontract.CoverageEvidenceBinding,
	inventory runtimeSemanticBindingPreimageInventory,
) error {
	expectedRows := inventory.byFocusID[focusID]
	expected := make([]runtimecontract.CoverageEvidenceBinding, 0, len(expectedRows))
	for _, row := range expectedRows {
		expected = append(expected, row.binding.Clone())
	}
	if len(actual) == 0 && len(expected) == 0 {
		return nil
	}
	if !runtimecontract.RuntimeCoverageEvidenceBindingProjectionsEqual(actual, expected) {
		return fmt.Errorf("runtime aggregate %s coverage bindings have no complete semantic provider/owner preimage for focus %q", label, focusID)
	}
	return nil
}
