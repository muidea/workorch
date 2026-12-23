package runtime

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/proof"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// RuntimeCWIBindingRetirementFact is an Orchestrator-private SM-2 input. It
// names an already persisted binding and immutable cause; it does not request
// a target CWI state and never crosses EventHub.
type RuntimeCWIBindingRetirementFact struct {
	CoverageWorkItemID    common.CoverageWorkItemID
	CurrentBindingRef     runtimecontract.RuntimeCWIBindingRef
	CausationRef          string
	Reason                string
	ExpectedStateRevision uint64
}

func (f RuntimeCWIBindingRetirementFact) normalized() RuntimeCWIBindingRetirementFact {
	f.CoverageWorkItemID = common.CoverageWorkItemID(strings.TrimSpace(string(f.CoverageWorkItemID)))
	f.CurrentBindingRef = f.CurrentBindingRef.Clone()
	f.CausationRef = strings.TrimSpace(f.CausationRef)
	f.Reason = strings.TrimSpace(f.Reason)
	return f
}

func (f RuntimeCWIBindingRetirementFact) validate() error {
	f = f.normalized()
	if f.CoverageWorkItemID == "" || f.CausationRef == "" || f.Reason == "" {
		return common.ErrInvalidArgument
	}
	return f.CurrentBindingRef.Validate()
}

// NextRuntimeCWIBindingRetirementFact returns at most one exact no-effect
// retirement fact for the latest catalog-invalidated semantic generation.
// It is a read-only SM-4 scheduling projection; the SM-2 reducer repeats all
// checks against the loaded aggregate before CAS.
func NextRuntimeCWIBindingRetirementFact(aggregate RuntimeAggregate) (RuntimeCWIBindingRetirementFact, bool) {
	if aggregate.ActiveDispatch != nil || aggregate.SemanticPlanning.Phase != runtimecontract.RuntimeSemanticPlanningRequired || len(aggregate.SemanticPlanning.History) == 0 {
		return RuntimeCWIBindingRetirementFact{}, false
	}
	history := aggregate.SemanticPlanning.History[len(aggregate.SemanticPlanning.History)-1]
	if history.Snapshot.Manifest == nil || (history.Reason != runtimecontract.RuntimeSemanticPlanningRetirementResourceInvalidated && history.Reason != runtimecontract.RuntimeSemanticPlanningRetirementCatalogRefresh) {
		return RuntimeCWIBindingRetirementFact{}, false
	}
	manifestHash := history.Snapshot.Manifest.Hash
	causationRef := "semantic-generation-retired/" + manifestHash
	if len(history.InvalidationSignatures) != 0 {
		causationRef = history.InvalidationSignatures[0]
	}
	for _, item := range aggregate.Facts.Coverage {
		if item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound || item.CurrentBindingRef == nil || item.CurrentBindingRef.SemanticManifestHash != manifestHash {
			continue
		}
		probe := runtimecontract.RuntimeFacts{
			Coverage: runtimecontract.NormalizeRuntimeCoverageFacts(aggregate.Facts.Coverage),
			Evidence: aggregate.Facts.Evidence,
		}
		for index := range probe.Coverage {
			if probe.Coverage[index].ID == item.ID {
				probe.Coverage[index].BindingRetirementLineage = append(probe.Coverage[index].BindingRetirementLineage, runtimecontract.RuntimeCWIBindingRetirementLineage{
					RetiredBindingRef: item.CurrentBindingRef.Clone(), CausationRef: causationRef, Reason: "binding depends on retired semantic catalog generation",
				})
				break
			}
		}
		if err := runtimecontract.ValidateRuntimeCWIBindingRetirementsAgainstExecution(
			probe,
			nil,
			(aggregate.CompletedDispatches),
			aggregate.OperationReceipts,
		); err != nil {
			continue
		}
		return RuntimeCWIBindingRetirementFact{
			CoverageWorkItemID:    item.ID,
			CurrentBindingRef:     item.CurrentBindingRef.Clone(),
			CausationRef:          causationRef,
			Reason:                "binding depends on retired semantic catalog generation",
			ExpectedStateRevision: aggregate.StateRevision,
		}.normalized(), true
	}
	return RuntimeCWIBindingRetirementFact{}, false
}

// RuntimeCWIBindingRetirementPending reports whether SM-4 must deliver the
// already-derived owner-local retirement fact before it can treat the current
// reducer decision as terminal.  The fact remains the sole input to the SM-2
// retirement reducer below; this predicate neither clears the binding nor
// creates a successor semantic generation.
func RuntimeCWIBindingRetirementPending(aggregate RuntimeAggregate) bool {
	_, pending := NextRuntimeCWIBindingRetirementFact(aggregate)
	return pending
}

// runtimeCWIReopenTrigger is an Orchestrator-private reduction input. It is
// created only after an accepted receipt or a typed reconciliation batch has
// passed its own owner contract checks.
type runtimeCWIReopenTrigger struct {
	CoverageWorkItemID common.CoverageWorkItemID
	TriggerRef         string
	Reason             string
}

func requireCurrentRuntimeCWILedger(facts runtimecontract.RuntimeFacts) error {
	if facts.CWILedgerSchemaVersion != runtimecontract.RuntimeCWILedgerSchemaCurrent {
		return fmt.Errorf("runtime CWI transition requires the current ledger schema")
	}
	return nil
}

func validateCurrentCWIBindingFence(facts runtimecontract.RuntimeFacts) error {
	return validateCurrentCWIBindingFenceForStates(facts, runtimecontract.RuntimeCWIConvergenceStateBound)
}

// validateCurrentCWIBindingFenceForEvidenceCommit accepts a CWI that was
// already durably settled by an earlier receipt in the same active dispatch.
// SM-3 must still commit the remaining sealed operations before SM-2 advances
// the focus projection. Candidate request and dispatch seal intentionally use
// the stricter bound-only fence above.
func validateCurrentCWIBindingFenceForEvidenceCommit(facts runtimecontract.RuntimeFacts) error {
	return validateCurrentCWIBindingFenceForStates(
		facts,
		runtimecontract.RuntimeCWIConvergenceStateBound,
		runtimecontract.RuntimeCWIConvergenceStateSettled,
	)
}

func validateCurrentCWIBindingFenceForStates(facts runtimecontract.RuntimeFacts, allowed ...runtimecontract.RuntimeCWIConvergenceState) error {
	// Every SM-3 fence must observe the same complete SM-2 identity. Checking
	// only the active row is insufficient: a stale definition or binding-set
	// contract could otherwise survive until aggregate validation after an
	// owner request. These validators are pure and perform no authority repair.
	if err := requireCurrentRuntimeCWILedger(facts); err != nil {
		return err
	}
	if err := runtimecontract.ValidateRuntimeCWIFocusBindings(facts); err != nil {
		return err
	}
	canonicalContract, err := canonicalRuntimeCWIReconciliationContract(facts)
	if err != nil {
		return err
	}
	if !runtimecontract.SameRuntimeCWIReconciliationContract(canonicalContract, facts.ReconciliationContract) {
		return fmt.Errorf("runtime CWI reconciliation binding set is not canonical: actual=%s expected=%s", facts.ReconciliationContract.BindingSetHash, canonicalContract.BindingSetHash)
	}
	allowedStates := make(map[runtimecontract.RuntimeCWIConvergenceState]struct{}, len(allowed))
	for _, state := range allowed {
		allowedStates[state] = struct{}{}
	}
	for _, coverageID := range facts.Focus.Normalized().CoverageWorkItemIDs {
		item, found := currentRuntimeCWIBindingForFocus(facts, coverageID)
		if !found {
			return fmt.Errorf("runtime CWI %q has no current bound binding", coverageID)
		}
		if _, permitted := allowedStates[item.CWIConvergenceState]; !permitted {
			return fmt.Errorf("runtime CWI %q has no current allowed binding state", coverageID)
		}
	}
	return nil
}

func runtimeCoverageByID(values []runtimecontract.RuntimeCoverageItemFact) map[common.CoverageWorkItemID]runtimecontract.RuntimeCoverageItemFact {
	ret := make(map[common.CoverageWorkItemID]runtimecontract.RuntimeCoverageItemFact, len(values))
	for _, item := range values {
		if item.ID != "" {
			ret[item.ID] = item
		}
	}
	return ret
}

func coverageBindingForRuntimeCWI(focus runtimecontract.CoverageFocus, coverageID common.CoverageWorkItemID) (runtimecontract.CoverageEvidenceBinding, bool) {
	return proof.CoverageBindingForCoverage(focus, coverageID)
}

// currentRuntimeCWIBindingForFocus is the one read-only canonical binding
// fence shared by SM-3 admission and SM-2 evidence attribution. It only reads
// the persisted Orchestrator aggregate; it never derives or repairs a binding.
func currentRuntimeCWIBindingForFocus(facts runtimecontract.RuntimeFacts, coverageID common.CoverageWorkItemID) (runtimecontract.RuntimeCoverageItemFact, bool) {
	return proof.CurrentCWIBindingForFocus(facts, coverageID)
}

func runtimeCWIPendingFocus(source runtimecontract.CoverageFocus, coverageID common.CoverageWorkItemID) runtimecontract.CoverageFocus {
	value := source.Normalized()
	value.ID = "semantic-pending/" + string(coverageID)
	value.CoverageWorkItemIDs = []common.CoverageWorkItemID{coverageID}
	value.CoverageEvidenceBindings = nil
	return value.Normalized()
}

// runtimeCWISemanticRebindingPendingFocus positively constructs the only
// admissible binding-free cursor for a reopened CWI. The immutable Definition
// remains the declaration authority, while RuntimeFocusSeed supplies only the
// minimal terminal proof cursor. Nothing is copied from the retired semantic
// generation, so a newly added generation field cannot leak through a stale
// subtractive field list.
func runtimeCWISemanticRebindingPendingFocus(facts runtimecontract.RuntimeFacts, coverageID common.CoverageWorkItemID) (runtimecontract.CoverageFocus, error) {
	declaration, found, err := runtimeDefinitionFocusForCoverage(facts.DefinitionFocuses, coverageID)
	if err != nil {
		return runtimecontract.CoverageFocus{}, err
	}
	if !found {
		return runtimecontract.CoverageFocus{}, fmt.Errorf("%w: runtime CWI %q semantic rebinding has no immutable Definition focus", common.ErrConflict, coverageID)
	}
	value := declaration.RuntimeFocusSeed()
	value.ID = "semantic-pending/" + string(coverageID)
	value.CoverageWorkItemIDs = []common.CoverageWorkItemID{coverageID}
	return value.Normalized(), nil
}

func runtimeCWIReopenRequiresSemanticRebinding(reason string) bool {
	switch strings.TrimSpace(reason) {
	case runtimeCWIReopenReasonOwnerFactPostcondition,
		runtimeCWIReopenReasonOwnerFactAcquisitionSettled,
		runtimeCWIReopenReasonValidationFailureRepairRequired,
		runtimeCWIReopenReasonValidationFailureRepairSettled:
		return true
	default:
		return false
	}
}

// RuntimeCWISemanticRebindingPending reports the owner-local CWI lineage whose
// successor semantic transaction must win over provisional SM-4 target-
// grounding delivery. The aggregate invariant separately requires the pending
// focus to be execution-authority-free; keeping lineage classification
// independent makes delivery fail closed even for an invalid in-memory value.
func RuntimeCWISemanticRebindingPending(facts runtimecontract.RuntimeFacts) bool {
	focus := facts.Focus.Normalized()
	if len(focus.CoverageWorkItemIDs) != 1 || focus.ID != "semantic-pending/"+string(focus.CoverageWorkItemIDs[0]) {
		return false
	}
	coverageID := focus.CoverageWorkItemIDs[0]
	for _, item := range runtimecontract.NormalizeRuntimeCoverageFacts(facts.Coverage) {
		if item.ID != coverageID || item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened ||
			item.CurrentBindingRef != nil || len(item.ReopenLineage) == 0 {
			continue
		}
		return runtimeCWIReopenRequiresSemanticRebinding(item.ReopenLineage[len(item.ReopenLineage)-1].Reason)
	}
	return false
}

// TargetGroundingTerminalSemanticReDrivePending is the canonical owner-local
// classification shared by SM-3 request admission, SM-4 delivery, and restart
// bootstrap identity. A reducer may persist target_grounding_unresolved while
// its binding-free semantic successor is still pending; that projection is not
// a final Runtime terminal until exact current owner selection proves it or
// the semantic transaction itself reaches a final state. A semantic-rebinding
// successor is stricter: predecessor selection is never current authority.
func TargetGroundingTerminalSemanticReDrivePending(aggregate RuntimeAggregate) bool {
	if aggregate.Decision.State != runtimecontract.ConvergenceStateFailed || aggregate.Decision.Terminal == nil ||
		aggregate.Decision.Terminal.Code != "target_grounding_unresolved" ||
		aggregate.SemanticPlanning.Phase == runtimecontract.RuntimeSemanticPlanningFailed {
		return false
	}
	if RuntimeCWIBindingRetirementPending(aggregate) {
		return true
	}
	semanticReady := SemanticOperationAuthorityReady(aggregate)
	if RuntimeCWISemanticRebindingPending(aggregate.Facts) && !semanticReady {
		return true
	}
	return !CurrentFocusTargetSelectionConfirmsUnresolved(aggregate.Facts) && !semanticReady
}

// validateRuntimeCWISemanticRebindingFocusProjections prevents a persisted
// reopened CWI from retaining any value that belonged to its retired
// generation. The reopen reason is Orchestrator-private authority; the shared
// Runtime contract validates the generic CWI shape while this owner-local
// invariant requires the exact positive projection from immutable Definition.
func validateRuntimeCWISemanticRebindingFocusProjections(facts runtimecontract.RuntimeFacts) error {
	requiresRebinding := false
	for _, item := range facts.Coverage {
		if item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateReopened && len(item.ReopenLineage) != 0 &&
			runtimeCWIReopenRequiresSemanticRebinding(item.ReopenLineage[len(item.ReopenLineage)-1].Normalized().Reason) {
			requiresRebinding = true
			break
		}
	}
	if !requiresRebinding {
		return nil
	}
	focuses := append(append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...), facts.CompletedFocuses...)
	byCoverage := make(map[common.CoverageWorkItemID]runtimecontract.CoverageFocus, len(focuses))
	for _, focus := range focuses {
		focus = focus.Normalized()
		for _, coverageID := range focus.CoverageWorkItemIDs {
			byCoverage[coverageID] = focus
		}
	}
	for _, item := range facts.Coverage {
		if item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened || len(item.ReopenLineage) == 0 {
			continue
		}
		reason := item.ReopenLineage[len(item.ReopenLineage)-1].Normalized().Reason
		if !runtimeCWIReopenRequiresSemanticRebinding(reason) {
			continue
		}
		focus, found := byCoverage[item.ID]
		if !found {
			return fmt.Errorf("runtime CWI %q semantic rebinding has no canonical pending focus", item.ID)
		}
		expected, err := runtimeCWISemanticRebindingPendingFocus(facts, item.ID)
		if err != nil {
			return err
		}
		if !runtimecontract.SameRuntimeCoverageFocus(focus, expected) {
			return fmt.Errorf("runtime CWI %q semantic rebinding projection differs from immutable Definition seed", item.ID)
		}
	}
	return nil
}

func runtimeCWIWithCoverage(focus runtimecontract.CoverageFocus, coverageIDs []common.CoverageWorkItemID) runtimecontract.CoverageFocus {
	allowed := make(map[common.CoverageWorkItemID]struct{}, len(coverageIDs))
	for _, coverageID := range coverageIDs {
		allowed[coverageID] = struct{}{}
	}
	value := focus.Normalized()
	value.CoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), coverageIDs...)
	bindings := make([]runtimecontract.CoverageEvidenceBinding, 0, len(value.CoverageEvidenceBindings))
	for _, binding := range value.CoverageEvidenceBindings {
		if _, found := allowed[binding.CoverageWorkItemID]; found {
			bindings = append(bindings, binding.Clone())
		}
	}
	value.CoverageEvidenceBindings = bindings
	return value.Normalized()
}

// replaceRuntimeCWIFocusProjection replaces exact CWI queue members by their
// stable pending projection. The local maps are invocation-scoped only; the
// persisted authority remains the Coverage row and the focus queue.
func replaceRuntimeCWIFocusProjection(facts runtimecontract.RuntimeFacts, replacements []common.CoverageWorkItemID) (runtimecontract.RuntimeFacts, error) {
	return replaceRuntimeCWIFocusProjectionWithPending(
		facts,
		replacements,
		func(source runtimecontract.CoverageFocus, coverageID common.CoverageWorkItemID) (runtimecontract.CoverageFocus, error) {
			return runtimeCWIPendingFocus(source, coverageID), nil
		},
	)
}

// replaceRuntimeCWIFocusProjectionForSemanticRebinding is the typed SM-2
// projection used when a private owner event retires one binding and requires
// a new semantic generation. It keeps all canonical queue writes inside
// installRuntimeCWIFocusProjection while selecting the Definition-seeded
// pending projection above.
func replaceRuntimeCWIFocusProjectionForSemanticRebinding(facts runtimecontract.RuntimeFacts, replacements []common.CoverageWorkItemID) (runtimecontract.RuntimeFacts, error) {
	return replaceRuntimeCWIFocusProjectionWithPending(
		facts,
		replacements,
		func(_ runtimecontract.CoverageFocus, coverageID common.CoverageWorkItemID) (runtimecontract.CoverageFocus, error) {
			return runtimeCWISemanticRebindingPendingFocus(facts, coverageID)
		},
	)
}

func replaceRuntimeCWIFocusProjectionWithPending(
	facts runtimecontract.RuntimeFacts,
	replacements []common.CoverageWorkItemID,
	pendingProjection func(runtimecontract.CoverageFocus, common.CoverageWorkItemID) (runtimecontract.CoverageFocus, error),
) (runtimecontract.RuntimeFacts, error) {
	if len(replacements) == 0 {
		return facts, nil
	}
	if pendingProjection == nil {
		return runtimecontract.RuntimeFacts{}, common.ErrInvalidArgument
	}
	wanted := make(map[common.CoverageWorkItemID]struct{}, len(replacements))
	for _, coverageID := range replacements {
		if coverageID != "" {
			wanted[coverageID] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return facts, nil
	}

	split := func(focus runtimecontract.CoverageFocus) ([]runtimecontract.CoverageFocus, []runtimecontract.CoverageFocus, error) {
		focus = focus.Normalized()
		retainedIDs := make([]common.CoverageWorkItemID, 0, len(focus.CoverageWorkItemIDs))
		pending := make([]runtimecontract.CoverageFocus, 0)
		for _, coverageID := range focus.CoverageWorkItemIDs {
			if _, replace := wanted[coverageID]; replace {
				projection, err := pendingProjection(focus, coverageID)
				if err != nil {
					return nil, nil, err
				}
				pending = append(pending, projection)
				continue
			}
			retainedIDs = append(retainedIDs, coverageID)
		}
		retained := make([]runtimecontract.CoverageFocus, 0, 1)
		if len(retainedIDs) != 0 {
			retained = append(retained, runtimeCWIWithCoverage(focus, retainedIDs))
		}
		return retained, pending, nil
	}

	currentRetained, currentPending, err := split(facts.Focus)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if len(currentRetained) == 0 && len(currentPending) == 0 {
		return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI focus projection has no current focus")
	}
	currentQueue := append(currentRetained, currentPending...)
	if len(currentQueue) == 0 {
		return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI focus projection has no current queue")
	}

	remaining := make([]runtimecontract.CoverageFocus, 0, len(currentQueue)-1+len(facts.RemainingFocuses))
	remaining = append(remaining, currentQueue[1:]...)
	for _, focus := range facts.RemainingFocuses {
		retained, pending, err := split(focus)
		if err != nil {
			return runtimecontract.RuntimeFacts{}, err
		}
		remaining = append(remaining, retained...)
		remaining = append(remaining, pending...)
	}

	completed := make([]runtimecontract.CoverageFocus, 0, len(facts.CompletedFocuses))
	requeued := make([]runtimecontract.CoverageFocus, 0)
	for _, focus := range facts.CompletedFocuses {
		retained, pending, err := split(focus)
		if err != nil {
			return runtimecontract.RuntimeFacts{}, err
		}
		completed = append(completed, retained...)
		requeued = append(requeued, pending...)
	}
	// Non-blocking reopened focuses trail remaining never-settled focuses so forward
	// delivery completes before reopened revalidation sweeps.
	remaining = append(remaining, requeued...)

	return installRuntimeCWIFocusProjection(facts, currentQueue[0], remaining, completed)
}

func projectRuntimeCWIFocusIDs(facts runtimecontract.RuntimeFacts) (runtimecontract.RuntimeFacts, error) {
	byCoverage := make(map[common.CoverageWorkItemID]string, len(facts.Coverage))
	for _, focus := range append(append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...), facts.CompletedFocuses...) {
		focus = focus.Normalized()
		if focus.ID == "" {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI projection has an empty focus")
		}
		for _, coverageID := range focus.CoverageWorkItemIDs {
			if previous, duplicate := byCoverage[coverageID]; duplicate {
				return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI %q appears in focus %q and %q", coverageID, previous, focus.ID)
			}
			byCoverage[coverageID] = focus.ID
		}
	}
	for index := range facts.Coverage {
		focusID, found := byCoverage[facts.Coverage[index].ID]
		if !found {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI %q has no focus projection", facts.Coverage[index].ID)
		}
		facts.Coverage[index].FocusID = focusID
	}
	facts.Coverage = runtimecontract.NormalizeRuntimeCoverageFacts(facts.Coverage)
	// Focus projection is an SM-2 mutation path in its own right: semantic
	// sealing, binding retirement, and CWI reopen all arrive here before a
	// later reduction. Rebind repair state now so no caller can persist a new
	// focus paired with the predecessor's repair budget or directive.
	return rebindRepairForCurrentFocus(facts), nil
}

// projectRuntimeCWISealedFocuses installs a semantic batch into the existing
// CWI projection without rebuilding settled or already-bound queue members.
// The provider-authored batch order is retained only for eligible CWI; all
// other rows keep their prior owner-local projection and lineage.
func projectRuntimeCWISealedFocuses(
	facts runtimecontract.RuntimeFacts,
	sealed []runtimecontract.CoverageFocus,
	pending []runtimecontract.CoverageFocus,
) (runtimecontract.RuntimeFacts, error) {
	sealedByCoverage := make(map[common.CoverageWorkItemID]runtimecontract.CoverageFocus, len(sealed))
	pendingByCoverage := make(map[common.CoverageWorkItemID]runtimecontract.CoverageFocus, len(pending))
	for _, source := range sealed {
		focus := source.Normalized()
		if len(focus.CoverageWorkItemIDs) != 1 || len(focus.CoverageEvidenceBindings) != 1 {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI sealed focus %q must contain exactly one coverage binding", focus.ID)
		}
		coverageID := focus.CoverageWorkItemIDs[0]
		binding, found := coverageBindingForRuntimeCWI(focus, coverageID)
		if !found || binding.ID == "" || binding.FocusID != focus.ID {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI sealed focus %q has no exact binding", focus.ID)
		}
		if _, duplicate := sealedByCoverage[coverageID]; duplicate {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI sealed projection duplicates coverage %q", coverageID)
		}
		sealedByCoverage[coverageID] = focus
	}
	for _, source := range pending {
		focus := source.Normalized()
		if len(focus.CoverageWorkItemIDs) != 1 || len(focus.CoverageEvidenceBindings) != 0 ||
			focus.ID != "semantic-pending/"+string(focus.CoverageWorkItemIDs[0]) {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI pending focus %q is not canonical", focus.ID)
		}
		coverageID := focus.CoverageWorkItemIDs[0]
		if _, alreadySealed := sealedByCoverage[coverageID]; alreadySealed {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI projection repeats sealed coverage %q", coverageID)
		}
		if _, duplicate := pendingByCoverage[coverageID]; duplicate {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI pending projection duplicates coverage %q", coverageID)
		}
		pendingByCoverage[coverageID] = focus
	}
	if len(sealedByCoverage)+len(pendingByCoverage) == 0 {
		return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI semantic projection has no eligible focus")
	}

	active := append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...)
	ordered := make([]runtimecontract.CoverageFocus, 0, len(active))
	projected := make(map[common.CoverageWorkItemID]struct{}, len(active))
	for _, source := range active {
		focus := source.Normalized()
		for _, coverageID := range focus.CoverageWorkItemIDs {
			if replacement, replace := sealedByCoverage[coverageID]; replace {
				ordered = append(ordered, replacement)
				projected[coverageID] = struct{}{}
				continue
			}
			if replacement, replace := pendingByCoverage[coverageID]; replace {
				ordered = append(ordered, replacement)
				projected[coverageID] = struct{}{}
				continue
			}
			ordered = append(ordered, runtimeCWIWithCoverage(focus, []common.CoverageWorkItemID{coverageID}))
			projected[coverageID] = struct{}{}
		}
	}
	for coverageID := range sealedByCoverage {
		if _, found := projected[coverageID]; !found {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI sealed projection references non-active coverage %q", coverageID)
		}
	}
	for coverageID := range pendingByCoverage {
		if _, found := projected[coverageID]; !found {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI pending projection references non-active coverage %q", coverageID)
		}
	}

	previousFocusByCoverage := make(map[common.CoverageWorkItemID]string, len(active))
	for _, focus := range active {
		focus = focus.Normalized()
		for _, coverageID := range focus.CoverageWorkItemIDs {
			previousFocusByCoverage[coverageID] = focus.ID
		}
	}
	projectedFacts, err := installRuntimeCWIFocusProjection(facts, ordered[0], ordered[1:], facts.CompletedFocuses)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	// A semantic focus replaces its bootstrap/pending projection with an exact
	// proof binding. Any focus-scoped selector prerequisite attached to the old
	// projection is now audit-only; keeping it active would leak predecessor
	// freshness and target authority into the canonical semantic focus.
	for _, focus := range ordered {
		focus = focus.Normalized()
		for _, coverageID := range focus.CoverageWorkItemIDs {
			if previousFocusID := previousFocusByCoverage[coverageID]; previousFocusID != "" && previousFocusID != focus.ID {
				retireFocusScopedPrerequisites(&projectedFacts, previousFocusID)
			}
		}
	}
	return projectedFacts.Normalized(), nil
}

func appendRuntimeCWIBindingLineage(values []runtimecontract.RuntimeCWIBindingRef, ref runtimecontract.RuntimeCWIBindingRef) ([]runtimecontract.RuntimeCWIBindingRef, error) {
	ref = ref.Normalized()
	for _, existing := range values {
		if existing.BindingID != ref.BindingID {
			continue
		}
		if runtimecontract.SameRuntimeCWIBindingRef(existing, ref) {
			return nil, fmt.Errorf("runtime CWI binding lineage cannot reactivate historical binding %q", ref.BindingID)
		}
		return nil, fmt.Errorf("runtime CWI binding lineage reuses binding ID %q with a different identity", ref.BindingID)
	}
	if len(values) >= runtimecontract.RuntimeCWIBindingLineageLimit {
		return nil, fmt.Errorf("runtime CWI binding lineage exceeds bounded limit %d", runtimecontract.RuntimeCWIBindingLineageLimit)
	}
	return append(values, ref), nil
}

// sealRuntimeCWIBindings turns one complete, owner-feasible semantic batch
// into the sole current binding for its eligible CWI rows. It does not invoke
// a capability, select an operation, or write storage.
func sealRuntimeCWIBindings(
	facts runtimecontract.RuntimeFacts,
	semanticManifestHash string,
	focuses []runtimecontract.CoverageFocus,
	pending []runtimecontract.CoverageFocus,
) (runtimecontract.RuntimeFacts, error) {
	if err := requireCurrentRuntimeCWILedger(facts); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	semanticManifestHash = strings.TrimSpace(semanticManifestHash)
	if semanticManifestHash == "" || len(focuses) == 0 {
		return runtimecontract.RuntimeFacts{}, common.ErrInvalidArgument
	}
	byID, err := runtimeCWICoverageIndexes(facts.Coverage)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	selected, err := selectedRuntimeCWIBindings(focuses, byID)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if err := validateActiveRuntimeCWIBindingsSelected(facts, byID, selected); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	repairContinuation := ownerFactReopenRepairContinuation(facts, byID, selected)
	if err := applySelectedRuntimeCWIBindings(&facts, byID, selected, semanticManifestHash); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if err := normalizeUnselectedRuntimeCWIs(&facts, selected, pending); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	focuses = appendRetainedRuntimeCWIFocuses(facts, focuses, byID, selected)
	projected, err := projectRuntimeCWISealedFocuses(facts, focuses, pending)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if repairContinuation.coverageID != "" && runtimeFocusContainsCoverage(projected.Focus, repairContinuation.coverageID) {
		projected.Repair.NoProgressOperationShapes = append([]runtimecontract.RuntimeRejectedOperationShape(nil), repairContinuation.noProgressOperationShapes...)
		projected.Repair = projected.Repair.Normalized()
	}
	return projected, nil
}

type runtimeCWIRepairContinuation struct {
	coverageID                common.CoverageWorkItemID
	noProgressOperationShapes []runtimecontract.RuntimeRejectedOperationShape
}

// ownerFactReopenRepairContinuation carries only operation anti-replay facts
// across the new semantic focus for the same CWI. It does not carry a repair
// attempt, active gap, directive or action choice into the successor focus.
func ownerFactReopenRepairContinuation(facts runtimecontract.RuntimeFacts, byID map[common.CoverageWorkItemID]int, selected map[common.CoverageWorkItemID]runtimecontract.CoverageEvidenceBinding) runtimeCWIRepairContinuation {
	facts = facts.Normalized()
	if len(facts.Focus.CoverageWorkItemIDs) != 1 || facts.Repair.FocusID != facts.Focus.ID || len(facts.Repair.NoProgressOperationShapes) == 0 {
		return runtimeCWIRepairContinuation{}
	}
	coverageID := facts.Focus.CoverageWorkItemIDs[0]
	if _, found := selected[coverageID]; !found {
		return runtimeCWIRepairContinuation{}
	}
	index, found := byID[coverageID]
	if !found {
		return runtimeCWIRepairContinuation{}
	}
	item := facts.Coverage[index]
	if item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateReopened || len(item.ReopenLineage) == 0 {
		return runtimeCWIRepairContinuation{}
	}
	reason := item.ReopenLineage[len(item.ReopenLineage)-1].Normalized().Reason
	if reason != runtimeCWIReopenReasonOwnerFactPostcondition && reason != runtimeCWIReopenReasonOwnerFactAcquisitionSettled {
		return runtimeCWIRepairContinuation{}
	}
	return runtimeCWIRepairContinuation{
		coverageID:                coverageID,
		noProgressOperationShapes: append([]runtimecontract.RuntimeRejectedOperationShape(nil), facts.Repair.NoProgressOperationShapes...),
	}
}

func runtimeFocusContainsCoverage(focus runtimecontract.CoverageFocus, coverageID common.CoverageWorkItemID) bool {
	for _, current := range focus.Normalized().CoverageWorkItemIDs {
		if current == coverageID {
			return true
		}
	}
	return false
}

func runtimeCWICoverageIndexes(coverage []runtimecontract.RuntimeCoverageItemFact) (map[common.CoverageWorkItemID]int, error) {
	byID := make(map[common.CoverageWorkItemID]int, len(coverage))
	for index, item := range coverage {
		if item.ID == "" {
			return nil, fmt.Errorf("runtime CWI semantic seal has an empty coverage item")
		}
		byID[item.ID] = index
	}
	return byID, nil
}

func selectedRuntimeCWIBindings(focuses []runtimecontract.CoverageFocus, byID map[common.CoverageWorkItemID]int) (map[common.CoverageWorkItemID]runtimecontract.CoverageEvidenceBinding, error) {
	selected := make(map[common.CoverageWorkItemID]runtimecontract.CoverageEvidenceBinding)
	for _, focus := range focuses {
		focus = focus.Normalized()
		for _, binding := range focus.CoverageEvidenceBindings {
			binding = binding.Normalized()
			if _, found := byID[binding.CoverageWorkItemID]; !found {
				return nil, fmt.Errorf("runtime CWI semantic seal references unknown coverage %q", binding.CoverageWorkItemID)
			}
			if _, duplicate := selected[binding.CoverageWorkItemID]; duplicate {
				return nil, fmt.Errorf("runtime CWI semantic seal duplicates coverage %q", binding.CoverageWorkItemID)
			}
			if _, found := coverageBindingForRuntimeCWI(focus, binding.CoverageWorkItemID); !found {
				return nil, fmt.Errorf("runtime CWI semantic seal binding %q is outside its focus", binding.ID)
			}
			selected[binding.CoverageWorkItemID] = binding
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("runtime CWI semantic seal has no binding")
	}
	return selected, nil
}

func validateActiveRuntimeCWIBindingsSelected(facts runtimecontract.RuntimeFacts, byID map[common.CoverageWorkItemID]int, selected map[common.CoverageWorkItemID]runtimecontract.CoverageEvidenceBinding) error {
	for _, coverageID := range facts.Focus.CoverageWorkItemIDs {
		item := facts.Coverage[byID[coverageID]]
		if item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateUnbound || item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStatePlanning || item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateReopened {
			if _, found := selected[coverageID]; !found {
				return fmt.Errorf("runtime CWI semantic seal omits active coverage %q", coverageID)
			}
		}
	}
	return nil
}

func applySelectedRuntimeCWIBindings(facts *runtimecontract.RuntimeFacts, byID map[common.CoverageWorkItemID]int, selected map[common.CoverageWorkItemID]runtimecontract.CoverageEvidenceBinding, semanticManifestHash string) error {
	for coverageID, binding := range selected {
		index := byID[coverageID]
		item := &facts.Coverage[index]
		switch item.CWIConvergenceState {
		case runtimecontract.RuntimeCWIConvergenceStateUnbound, runtimecontract.RuntimeCWIConvergenceStatePlanning, runtimecontract.RuntimeCWIConvergenceStateReopened:
		default:
			return fmt.Errorf("runtime CWI %q cannot receive a semantic binding from state %q", coverageID, item.CWIConvergenceState)
		}
		if item.CurrentBindingRef != nil {
			return fmt.Errorf("runtime CWI %q already has a current binding", coverageID)
		}
		ref := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(binding, semanticManifestHash)
		lineage, err := appendRuntimeCWIBindingLineage(item.BindingLineage, ref)
		if err != nil {
			return err
		}
		item.BindingLineage = lineage
		item.CurrentBindingRef = &ref
		item.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateBound
		if item.State == runtimecontract.RuntimeCoverageItemStateSatisfied {
			item.State = runtimecontract.RuntimeCoverageItemStateOpen
		}
	}
	return nil
}

func normalizeUnselectedRuntimeCWIs(facts *runtimecontract.RuntimeFacts, selected map[common.CoverageWorkItemID]runtimecontract.CoverageEvidenceBinding, pending []runtimecontract.CoverageFocus) error {
	pendingSet := make(map[common.CoverageWorkItemID]struct{}, len(pending))
	for _, focus := range pending {
		for _, id := range focus.Normalized().CoverageWorkItemIDs {
			if id != "" {
				pendingSet[id] = struct{}{}
			}
		}
	}
	for index := range facts.Coverage {
		item := &facts.Coverage[index]
		if _, sealed := selected[item.ID]; sealed || item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateSettled {
			continue
		}
		if item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateBound {
			if item.CurrentBindingRef == nil {
				return fmt.Errorf("runtime CWI %q retains an unrelated current binding", item.ID)
			}
			// Existing canonical bindings, including an effect-locked binding from
			// an older semantic generation, remain authoritative. The new batch may
			// add bindings only for eligible rows; it cannot replace this one.
			continue
		}
		if item.CurrentBindingRef != nil {
			return fmt.Errorf("runtime CWI %q in state %q retains an unexpected current binding", item.ID, item.CWIConvergenceState)
		}
		switch item.CWIConvergenceState {
		case runtimecontract.RuntimeCWIConvergenceStateReopened, runtimecontract.RuntimeCWIConvergenceStatePlanning:
			// Preserve SM-2 Reopened (for deferred revalidation wave tracking)
			// and existing Planning state instead of clobbering across seals.
		case runtimecontract.RuntimeCWIConvergenceStateUnbound:
			if _, inGeneration := pendingSet[item.ID]; inGeneration {
				item.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStatePlanning
			}
		}
	}
	return nil
}

func appendRetainedRuntimeCWIFocuses(facts runtimecontract.RuntimeFacts, focuses []runtimecontract.CoverageFocus, byID map[common.CoverageWorkItemID]int, selected map[common.CoverageWorkItemID]runtimecontract.CoverageEvidenceBinding) []runtimecontract.CoverageFocus {
	for _, source := range append(append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...), facts.CompletedFocuses...) {
		source = source.Normalized()
		for _, coverageID := range source.CoverageWorkItemIDs {
			item := facts.Coverage[byID[coverageID]]
			if item.HasHistoricalBehavior() {
				behaviorExited := false
				for _, completed := range facts.CompletedFocuses {
					if completed.ID == source.ID && runtimeFocusContainsCoverage(completed, coverageID) {
						behaviorExited = true
					}
				}
				if behaviorExited {
					// The original bound/open row remains in CompletedFocuses;
					// sealing its successor must not requeue the create-only effect.
					continue
				}
			}
			if item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound || item.CurrentBindingRef == nil {
				continue
			}
			if _, newlySealed := selected[coverageID]; newlySealed {
				continue
			}
			focuses = append(focuses, runtimeCWIWithCoverage(source, []common.CoverageWorkItemID{coverageID}))
		}
	}
	return focuses
}

func canonicalRuntimeCWIReconciliationContract(facts runtimecontract.RuntimeFacts) (runtimecontract.RuntimeCWIReconciliationContract, error) {
	if err := requireCurrentRuntimeCWILedger(facts); err != nil {
		return runtimecontract.RuntimeCWIReconciliationContract{}, err
	}
	coverage := runtimeCoverageByID(facts.Coverage)
	focuses := make([]runtimecontract.CoverageFocus, 0, 1+len(facts.RemainingFocuses)+len(facts.CompletedFocuses))
	for _, source := range append(append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...), facts.CompletedFocuses...) {
		source = source.Normalized()
		coverageIDs := make([]common.CoverageWorkItemID, 0, len(source.CoverageWorkItemIDs))
		bindings := make([]runtimecontract.CoverageEvidenceBinding, 0, len(source.CoverageEvidenceBindings))
		for _, coverageID := range source.CoverageWorkItemIDs {
			item, found := coverage[coverageID]
			if !found || item.CurrentBindingRef == nil {
				continue
			}
			binding, found := coverageBindingForRuntimeCWI(source, coverageID)
			if !found {
				return runtimecontract.RuntimeCWIReconciliationContract{}, fmt.Errorf("runtime CWI %q current binding has no focus declaration", coverageID)
			}
			ref := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(binding, item.CurrentBindingRef.SemanticManifestHash)
			if !runtimecontract.SameRuntimeCWIBindingRef(*item.CurrentBindingRef, ref) {
				return runtimecontract.RuntimeCWIReconciliationContract{}, fmt.Errorf("runtime CWI %q focus binding differs from its canonical binding", coverageID)
			}
			coverageIDs = append(coverageIDs, coverageID)
			bindings = append(bindings, binding)
		}
		if len(coverageIDs) == 0 {
			continue
		}
		source.CoverageWorkItemIDs = coverageIDs
		source.CoverageEvidenceBindings = bindings
		focuses = append(focuses, source)
	}
	if len(focuses) == 0 {
		return runtimecontract.RuntimeCWIReconciliationContract{}, nil
	}
	return runtimecontract.CompileRuntimeCWIReconciliationContract(facts.DefinitionRevision, focuses)
}

func settleRuntimeCWIsForCurrentFocus(facts runtimecontract.RuntimeFacts) (runtimecontract.RuntimeFacts, error) {
	if err := requireCurrentRuntimeCWILedger(facts); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if err := validateCurrentCWIBindingFenceForEvidenceCommit(facts); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	current := make(map[common.CoverageWorkItemID]struct{}, len(facts.Focus.CoverageWorkItemIDs))
	for _, coverageID := range facts.Focus.CoverageWorkItemIDs {
		current[coverageID] = struct{}{}
	}
	for index := range facts.Coverage {
		item := &facts.Coverage[index]
		if _, found := current[item.ID]; !found || item.State != runtimecontract.RuntimeCoverageItemStateSatisfied {
			continue
		}
		if item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound && item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI %q cannot settle from state %q", item.ID, item.CWIConvergenceState)
		}
		item.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateSettled
	}
	return facts.Normalized(), nil
}

// advanceRuntimeCWIFocusWithSemanticPlanning unifies SM-2 focus advancement
// with sealed semantic-order continuity inside one owner-local transition.
// When the current sealed semantic generation remains current and has a
// remaining member in its accepted order, SM-2 advances directly along that
// order instead of temporarily bouncing back to Definition order; otherwise it
// falls back to canonical eligibility and retires the superseded semantic
// generation in prepareSemanticPlanningForAdvancedFocus.
func advanceRuntimeCWIFocusWithSemanticPlanning(aggregate *RuntimeAggregate) error {
	if aggregate == nil {
		return common.ErrInvalidArgument
	}
	previousFocusID := aggregate.Facts.Focus.ID
	advanced, err := advanceRuntimeCWIFocusCore(aggregate.Facts, aggregate, aggregate.CoverageProofLineage)
	if err != nil {
		return err
	}
	aggregate.Facts = advanced
	if aggregate.Facts.Focus.ID != previousFocusID {
		if err := prepareSemanticPlanningForAdvancedFocus(aggregate); err != nil {
			return err
		}
	}
	return nil
}

// advanceRuntimeCWIFocus is the sole production wrapper around the focus-queue
// helper. Current-schema aggregates must first prove that all current CWI have
// exact binding-matched credit, then mark those rows settled, before moving the
// focus projection.
func advanceRuntimeCWIFocus(facts runtimecontract.RuntimeFacts, proofLineages ...[]runtimecontract.RuntimeCoverageProofLineage) (runtimecontract.RuntimeFacts, error) {
	return advanceRuntimeCWIFocusCore(facts, nil, proofLineages...)
}

func advanceRuntimeCWIFocusCore(facts runtimecontract.RuntimeFacts, aggregate *RuntimeAggregate, proofLineages ...[]runtimecontract.RuntimeCoverageProofLineage) (runtimecontract.RuntimeFacts, error) {
	if err := requireCurrentRuntimeCWILedger(facts); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if runtimeApplicabilityRevisionPending(facts, runtimeCoverageProofLineageArgument(proofLineages)) {
		return facts, nil
	}
	if len(missingEvidenceKinds(facts, proofLineages...)) != 0 || !currentFocusCoverageSatisfied(facts, proofLineages...) {
		return facts, nil
	}
	settled, err := settleRuntimeCWIsForCurrentFocus(facts)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if err := runtimecontract.ValidateRuntimeCWILedger(settled); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if restored, resumed, err := resumeRuntimeSuspendedSuccessor(settled); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	} else if resumed {
		return restored, nil
	}
	var acceptedOrder, generationEligible []common.CoverageWorkItemID
	if aggregate != nil {
		acceptedOrder, generationEligible = retainedSemanticOrderForAdvancedFocus(*aggregate, settled)
	}
	advanced, advanceErr := advanceSatisfiedCoverageFocusWithOrder(settled, acceptedOrder, generationEligible, proofLineages...)
	if advanceErr != nil {
		return runtimecontract.RuntimeFacts{}, advanceErr
	}
	if err := runtimecontract.ValidateRuntimeCWILedger(advanced); err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	return advanced, nil
}

func retainedSemanticOrderForAdvancedFocus(aggregate RuntimeAggregate, settled runtimecontract.RuntimeFacts) ([]common.CoverageWorkItemID, []common.CoverageWorkItemID) {
	ledger := aggregate.SemanticPlanning
	if ledger.Phase == runtimecontract.RuntimeSemanticPlanningSealed &&
		ledger.Manifest != nil &&
		ledger.CoverageOrderDocument != nil &&
		ledger.FailureInputReview == nil {
		checked := aggregate
		checked.Facts = settled
		if _, current := semanticPlanningCatalogsCurrent(checked, *ledger.Manifest); current {
			order, closureChanged, err := currentRuntimeCWIOrderFromSemanticLineage(settled, *ledger.Manifest, ledger.CoverageOrderDocument.CoverageOrder)
			if err == nil && len(closureChanged) == 0 && len(order) != 0 {
				generationEligible, err := runtimeSemanticGenerationEligibleClosure(settled, *ledger.Manifest)
				if err == nil {
					coverage := runtimeCoverageByID(settled.Coverage)
					if firstRow, found := coverage[order[0]]; found {
						firstBound := runtimeCWIBoundBySemanticLineage(settled, firstRow, ledger.Manifest.Hash, coverage)
						if firstBound || slices.Contains(ledger.PendingCoverageIDs, order[0]) {
							planningOrder := runtimeCWIPlanningMembersOfSemanticOrder(settled, order)
							if len(order) == len(planningOrder) {
								if len(planningOrder) != 0 {
									return planningOrder, generationEligible
								}
							} else {
								return order, nil
							}
						}
					}
				}
			}
		}
	}
	return retainedHistoricalSliceOrderForNextFocus(aggregate, settled)
}

// retainedHistoricalSliceOrderForNextFocus aligns SM-2 focus advancement
// after a completed/retired (e.g. singleton) generation with the historical
// ordinary order that CompileRuntimeRetainedCoverageOrder will project for the
// next slice frontier, preventing focus oscillation between Definition order
// and retained semantic order.
func retainedHistoricalSliceOrderForNextFocus(aggregate RuntimeAggregate, settled runtimecontract.RuntimeFacts) ([]common.CoverageWorkItemID, []common.CoverageWorkItemID) {
	nextEligible := runtimecontract.RuntimeCWIsEligibleForPlanning(settled)
	if len(nextEligible) <= 1 {
		return nil, nil
	}
	byID := runtimeCoverageByID(settled.Coverage)
	head := nextEligible[0]
	headRow, found := byID[head]
	if !found {
		return nil, nil
	}
	headWave := runtimecontract.RuntimeCWIDeferredReopenWave(headRow)
	headSliceID := strings.TrimSpace(headRow.SliceID)
	var sliceMembers map[common.CoverageWorkItemID]bool
	for _, slice := range settled.Slices {
		if headSliceID != "" && slice.ID != headSliceID {
			continue
		}
		if !slices.Contains(slice.CoverageWorkItemIDs, head) {
			continue
		}
		sliceMembers = make(map[common.CoverageWorkItemID]bool, len(slice.CoverageWorkItemIDs))
		for _, id := range slice.CoverageWorkItemIDs {
			sliceMembers[id] = true
		}
		break
	}
	if len(sliceMembers) == 0 {
		return nil, nil
	}
	nextSliceFrontier := make([]common.CoverageWorkItemID, 0, len(sliceMembers))
	frontierSet := make(map[common.CoverageWorkItemID]struct{}, len(sliceMembers))
	for _, id := range nextEligible {
		if sliceMembers[id] && runtimecontract.RuntimeCWIDeferredReopenWave(byID[id]) == headWave {
			nextSliceFrontier = append(nextSliceFrontier, id)
			frontierSet[id] = struct{}{}
		}
	}
	if len(nextSliceFrontier) <= 1 {
		return nil, nil
	}
	if aggregate.SemanticPlanning.FailureInputReview == nil {
		if activeDoc := aggregate.SemanticPlanning.CoverageOrderDocument; activeDoc != nil && activeDoc.ImplementationPurpose == "" && len(activeDoc.CoverageOrder) != 0 {
			projected := projectSubsetCoverageOrder(frontierSet, activeDoc.CoverageOrder)
			if len(projected) == len(nextSliceFrontier) {
				return projected, nextSliceFrontier
			}
		}
	}
	history := runtimecontract.CollectRuntimeSemanticPlanningHistory(aggregate.SemanticPlanning)
	for idx := len(history) - 1; idx >= 0; idx-- {
		priorDoc := history[idx].Snapshot.CoverageOrderDocument
		if priorDoc == nil || priorDoc.ImplementationPurpose != "" || len(priorDoc.CoverageOrder) == 0 {
			continue
		}
		projected := projectSubsetCoverageOrder(frontierSet, priorDoc.CoverageOrder)
		if len(projected) == len(nextSliceFrontier) {
			return projected, nextSliceFrontier
		}
	}
	return nil, nil
}

func projectSubsetCoverageOrder(wanted map[common.CoverageWorkItemID]struct{}, sourceOrder []common.CoverageWorkItemID) []common.CoverageWorkItemID {
	projected := make([]common.CoverageWorkItemID, 0, len(wanted))
	seen := make(map[common.CoverageWorkItemID]struct{}, len(sourceOrder))
	for _, raw := range sourceOrder {
		id := common.CoverageWorkItemID(strings.TrimSpace(string(raw)))
		if id == "" {
			return nil
		}
		if _, dup := seen[id]; dup {
			return nil
		}
		seen[id] = struct{}{}
		if _, ok := wanted[id]; ok {
			projected = append(projected, id)
		}
	}
	return projected
}

// projectRuntimeCWIExecutionFocus applies the detached eligibility decision to
// the canonical active queue. It is intentionally private to the Orchestrator
// SM-2 reducer; callers cannot submit a focus or queue as authority.
func projectRuntimeCWIExecutionFocus(facts runtimecontract.RuntimeFacts, acceptedOrder []common.CoverageWorkItemID, completedCurrent *runtimecontract.CoverageFocus) (runtimecontract.RuntimeFacts, error) {
	projection, err := runtimecontract.ProjectRuntimeCWIEligibility(facts, acceptedOrder)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	if len(projection.OrderedEligibleCoverageIDs) == 0 {
		return facts.Normalized(), nil
	}
	if len(projection.FencedCurrentCoverageIDs) != 0 {
		// A current binding is SM-2 authority and may carry an active/accepted
		// effect lineage. Semantic order never replaces that transaction.
		return facts.Normalized(), nil
	}
	return applyRuntimeCWIExecutionFocusProjection(facts, projection.OrderedEligibleCoverageIDs, completedCurrent)
}

// projectRuntimeCWIExecutionFocusForGeneration applies an accepted order whose
// complete eligible closure was already derived from the active semantic
// generation. Ordinary request groups and one-CWI work/repair generations do
// not absorb unrelated globally eligible Definition rows; those rows remain
// in their existing queue for a subsequent legal generation.
func projectRuntimeCWIExecutionFocusForGeneration(facts runtimecontract.RuntimeFacts, acceptedOrder, generationEligible []common.CoverageWorkItemID, completedCurrent *runtimecontract.CoverageFocus) (runtimecontract.RuntimeFacts, error) {
	eligibleSet := make(map[common.CoverageWorkItemID]struct{}, len(generationEligible))
	for _, id := range generationEligible {
		if id == "" {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("%w: semantic generation eligible closure contains an empty coverage identity", common.ErrConflict)
		}
		if _, duplicate := eligibleSet[id]; duplicate {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("%w: semantic generation eligible closure duplicates coverage %q", common.ErrConflict, id)
		}
		eligibleSet[id] = struct{}{}
	}
	seen := make(map[common.CoverageWorkItemID]struct{}, len(acceptedOrder))
	ordered := make([]common.CoverageWorkItemID, 0, len(acceptedOrder))
	for _, raw := range acceptedOrder {
		id := common.CoverageWorkItemID(strings.TrimSpace(string(raw)))
		if id == "" {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("%w: semantic generation order contains an empty coverage identity", common.ErrConflict)
		}
		if _, eligible := eligibleSet[id]; !eligible {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("%w: semantic generation order contains out-of-scope coverage %q", common.ErrConflict, id)
		}
		if _, duplicate := seen[id]; duplicate {
			return runtimecontract.RuntimeFacts{}, fmt.Errorf("%w: semantic generation order duplicates coverage %q", common.ErrConflict, id)
		}
		seen[id] = struct{}{}
		ordered = append(ordered, id)
	}
	if len(seen) != len(eligibleSet) {
		return runtimecontract.RuntimeFacts{}, fmt.Errorf("%w: semantic generation order is not a complete generation-scoped eligible closure", common.ErrConflict)
	}
	if len(ordered) == 0 || runtimeCWICurrentFocusHasBindingFence(facts) {
		return facts.Normalized(), nil
	}
	return applyRuntimeCWIExecutionFocusProjection(facts, ordered, completedCurrent)
}

func runtimeCWICurrentFocusHasBindingFence(facts runtimecontract.RuntimeFacts) bool {
	coverageRows := runtimeCoverageByID(facts.Coverage)
	for _, id := range facts.Focus.Normalized().CoverageWorkItemIDs {
		row, found := coverageRows[id]
		if found && row.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateBound && row.CurrentBindingRef != nil {
			return true
		}
	}
	return false
}

func applyRuntimeCWIExecutionFocusProjection(facts runtimecontract.RuntimeFacts, orderedCoverageIDs []common.CoverageWorkItemID, completedCurrent *runtimecontract.CoverageFocus) (runtimecontract.RuntimeFacts, error) {
	active := append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...)
	byCoverage := make(map[common.CoverageWorkItemID]runtimecontract.CoverageFocus, len(active))
	coverageRows := make(map[common.CoverageWorkItemID]runtimecontract.RuntimeCoverageItemFact, len(facts.Coverage))
	for _, row := range facts.Coverage {
		coverageRows[row.ID] = row
	}
	for _, source := range active {
		for _, id := range source.Normalized().CoverageWorkItemIDs {
			if id == "" {
				continue
			}
			if row, found := coverageRows[id]; found && row.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateSettled {
				continue
			}
			if _, duplicate := byCoverage[id]; !duplicate {
				byCoverage[id] = runtimeCWIWithCoverage(source, []common.CoverageWorkItemID{id})
			}
		}
	}
	ordered := make([]runtimecontract.CoverageFocus, 0, len(active))
	used := make(map[common.CoverageWorkItemID]struct{}, len(active))
	for _, id := range orderedCoverageIDs {
		focus, found := byCoverage[id]
		if !found {
			continue
		}
		ordered = append(ordered, focus)
		used[id] = struct{}{}
	}
	// Blocked rows remain in their existing owner-local order and are never
	// promoted ahead of an eligible CWI.
	for _, source := range active {
		for _, id := range source.Normalized().CoverageWorkItemIDs {
			if _, already := used[id]; already {
				continue
			}
			if focus, found := byCoverage[id]; found {
				ordered = append(ordered, focus)
				used[id] = struct{}{}
			}
		}
	}
	if len(ordered) == 0 {
		return facts.Normalized(), nil
	}
	completed := append([]runtimecontract.CoverageFocus(nil), facts.CompletedFocuses...)
	if completedCurrent != nil {
		completed = append(completed, completedCurrent.Normalized())
	}
	return installRuntimeCWIFocusProjection(facts, ordered[0], ordered[1:], completed)
}

// installRuntimeCWIFocusProjection is the sole field-writing focus reducer.
// All callers provide an owner-derived detached projection; this function
// installs the four canonical focus/repair values and rebinds CWI focus IDs.
func installRuntimeCWIFocusProjection(facts runtimecontract.RuntimeFacts, current runtimecontract.CoverageFocus, remaining, completed []runtimecontract.CoverageFocus) (runtimecontract.RuntimeFacts, error) {
	current = current.Normalized()
	if current.ID == "" || len(current.CoverageWorkItemIDs) == 0 {
		return runtimecontract.RuntimeFacts{}, fmt.Errorf("runtime CWI focus projection requires a current focus")
	}
	facts.Focus = current
	facts.RemainingFocuses = append([]runtimecontract.CoverageFocus(nil), remaining...)
	facts.CompletedFocuses = append([]runtimecontract.CoverageFocus(nil), completed...)
	projected, err := projectRuntimeCWIFocusIDs(facts)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, err
	}
	return projected.Normalized(), nil
}

// projectEligibleRuntimeFocus is the sole CAS-writing entry for applying an
// accepted semantic execution order. The event carries only immutable order
// identity; this reducer reloads and recomputes the eligible closure.
func (c *authorityComponent) projectEligibleRuntimeFocus(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, manifestHash string, acceptedOrder []common.CoverageWorkItemID) (RuntimeAggregate, error) {
	if c == nil || c.repository == nil || workspaceID == "" || runID == "" {
		return RuntimeAggregate{}, common.ErrInvalidArgument
	}
	aggregate, err := c.load(ctx, workspaceID, runID)
	if err != nil {
		return RuntimeAggregate{}, err
	}
	manifestHash = strings.TrimSpace(manifestHash)
	if l := aggregate.SemanticPlanning; l.FailureInputReview != nil {
		if l.Manifest == nil || l.Manifest.Hash != manifestHash || l.CoverageOrderDocument == nil || !sameCoverageIDs(l.CoverageOrderDocument.CoverageOrder, acceptedOrder) || len(acceptedOrder) != 1 || acceptedOrder[0] != l.FailureInputReview.Feedback.CoverageWorkItemID {
			return RuntimeAggregate{}, common.ErrConflict
		}
		// Review the current binding's input; do not select or re-project a focus.
		return aggregate, nil
	}

	if ledger := aggregate.SemanticPlanning; ledger.Manifest != nil && ledger.Manifest.Hash == manifestHash && ledger.CoverageOrderDocument != nil && sameCoverageIDs(ledger.CoverageOrderDocument.CoverageOrder, acceptedOrder) && ledger.CoverageOrderDocument.ImplementationPurpose != "" {
		expected := aggregate.StateRevision
		changed, purposeErr := projectImplementationPurpose(&aggregate)
		if purposeErr != nil {
			return RuntimeAggregate{}, purposeErr
		}
		if !changed {
			return aggregate, nil
		}
		aggregate.Facts, aggregate.Decision, purposeErr = reduceRuntimeAggregateWithDirective(aggregate, aggregate.Facts, nil)
		if purposeErr != nil {
			return RuntimeAggregate{}, purposeErr
		}
		aggregate.StateRevision++
		if err := c.transitions.Commit(ctx, aggregate, expected); err != nil {
			return RuntimeAggregate{}, err
		}
		return aggregate, nil
	}
	for _, choice := range aggregate.ImplementationWork.PurposeChoices {
		if choice.SemanticManifestHash == manifestHash {
			for _, retired := range aggregate.SemanticPlanning.AllHistory() {
				if retired.Reason == runtimecontract.RuntimeSemanticPlanningRetirementImplementationPurpose && retired.Snapshot.Manifest != nil && retired.Snapshot.Manifest.Hash == manifestHash && retired.Snapshot.CoverageOrderDocument != nil && sameCoverageIDs(retired.Snapshot.CoverageOrderDocument.CoverageOrder, acceptedOrder) {
					return aggregate, nil
				}
			}
			return RuntimeAggregate{}, common.ErrConflict
		}
	}
	for _, retired := range aggregate.SemanticPlanning.AllHistory() {
		if retired.Reason == runtimecontract.RuntimeSemanticPlanningRetirementImplementationWorkInformation && retired.Snapshot.Manifest != nil && retired.Snapshot.Manifest.Hash == manifestHash && retired.Snapshot.CoverageOrderDocument != nil && sameCoverageIDs(retired.Snapshot.CoverageOrderDocument.CoverageOrder, acceptedOrder) {
			return aggregate, nil
		}
	}
	projectionOrder := append([]common.CoverageWorkItemID(nil), acceptedOrder...)
	var generationEligible []common.CoverageWorkItemID
	semanticGenerationProjection := false
	if manifestHash != "" {
		ledger := runtimecontract.SnapshotSemanticPlanningLedgerWithSharedHistory(aggregate.SemanticPlanning)
		if ledger.Manifest == nil || ledger.Manifest.Hash != manifestHash || ledger.CoverageOrderDocument == nil ||
			!sameCoverageIDs(ledger.CoverageOrderDocument.CoverageOrder, acceptedOrder) {
			return RuntimeAggregate{}, fmt.Errorf("%w: eligible focus projection semantic order is stale", common.ErrConflict)
		}
		var closureChanged []common.CoverageWorkItemID
		projectionOrder, closureChanged, err = currentRuntimeCWIOrderFromSemanticLineage(aggregate.Facts, *ledger.Manifest, acceptedOrder)
		if err != nil {
			return RuntimeAggregate{}, err
		}
		if len(closureChanged) != 0 {
			expectedRevision := aggregate.StateRevision
			if err := retireSemanticPlanningGenerationForEligibilityChange(&aggregate, closureChanged); err != nil {
				return RuntimeAggregate{}, err
			}
			facts, decision, err := reduceRuntimeAggregateWithDirective(aggregate, aggregate.Facts, nil)
			if err != nil {
				return RuntimeAggregate{}, err
			}
			aggregate.Facts, aggregate.Decision = facts, decision
			aggregate.StateRevision++

			if err := c.transitions.Commit(ctx, aggregate, expectedRevision); err != nil {
				return RuntimeAggregate{}, err
			}
			return aggregate, nil
		}
		generationEligible, err = runtimeSemanticGenerationEligibleClosure(aggregate.Facts, *ledger.Manifest)
		if err != nil {
			return RuntimeAggregate{}, err
		}
		semanticGenerationProjection = true
		// A duplicate/restarted projection may observe rows that this exact
		// semantic generation has already bound behind an effect-fenced current
		// focus. Their queue placement is already canonical; only rows that are
		// still eligible for planning may be passed to the pure eligibility
		// projector, whose contract deliberately excludes bound authority.
		projectionOrder = runtimeCWIPlanningMembersOfSemanticOrder(aggregate.Facts, projectionOrder)
		if len(projectionOrder) == 0 {
			return aggregate, nil
		}
	}
	var projected runtimecontract.RuntimeFacts
	if semanticGenerationProjection && !sameCoverageIDs(generationEligible, runtimecontract.RuntimeCWIsEligibleForPlanning(aggregate.Facts)) {
		projected, err = projectRuntimeCWIExecutionFocusForGeneration(aggregate.Facts, projectionOrder, generationEligible, nil)
	} else {
		projected, err = projectRuntimeCWIExecutionFocus(aggregate.Facts, projectionOrder, nil)
	}
	if err != nil {
		return RuntimeAggregate{}, err
	}
	if sameCoverageFocusProjection(aggregate.Facts, projected) {
		return aggregate, nil
	}
	expectedRevision := aggregate.StateRevision
	aggregate.Facts = projected
	facts, decision, err := reduceRuntimeAggregateWithDirective(aggregate, aggregate.Facts, nil)
	if err != nil {
		return RuntimeAggregate{}, err
	}
	aggregate.Facts, aggregate.Decision = facts, decision
	aggregate.StateRevision++

	if err := c.transitions.Commit(ctx, aggregate, expectedRevision); err != nil {
		return RuntimeAggregate{}, err
	}
	return aggregate, nil
}

// currentRuntimeCWIOrderFromSemanticLineage narrows an immutable accepted
// semantic order after an earlier proof batch settled its CWI. Settled rows
// remain audit lineage but are no longer members of the executable closure.
// A row already bound by this exact semantic generation remains executable
// lineage when an older effect-fenced focus keeps it in the remaining queue.
// Every other eligibility change is stale authority and must start a fresh
// semantic generation instead of being silently filtered.
func currentRuntimeCWIOrderFromSemanticLineage(facts runtimecontract.RuntimeFacts, manifest runtimecontract.RuntimeSemanticPlanManifest, acceptedOrder []common.CoverageWorkItemID) ([]common.CoverageWorkItemID, []common.CoverageWorkItemID, error) {
	manifest = manifest.Normalized()
	semanticManifestHash := strings.TrimSpace(manifest.Hash)
	if semanticManifestHash == "" {
		return nil, nil, fmt.Errorf("%w: semantic order lineage has no manifest identity", common.ErrConflict)
	}
	eligible, err := runtimeSemanticGenerationEligibleClosure(facts, manifest)
	if err != nil {
		return nil, nil, err
	}
	eligibleSet := make(map[common.CoverageWorkItemID]struct{}, len(eligible))
	for _, id := range eligible {
		eligibleSet[id] = struct{}{}
	}
	coverage := runtimeCoverageByID(facts.Coverage)
	seen := make(map[common.CoverageWorkItemID]struct{}, len(acceptedOrder))
	ret := make([]common.CoverageWorkItemID, 0, len(eligible))
	for _, raw := range acceptedOrder {
		id := common.CoverageWorkItemID(strings.TrimSpace(string(raw)))
		if id == "" {
			return nil, nil, fmt.Errorf("%w: semantic order lineage contains an empty coverage identity", common.ErrConflict)
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, nil, fmt.Errorf("%w: semantic order lineage duplicates coverage %q", common.ErrConflict, id)
		}
		seen[id] = struct{}{}
		if _, current := eligibleSet[id]; current {
			ret = append(ret, id)
			continue
		}
		item, found := coverage[id]
		if src, isHist := item.HistoricalAcceptanceSource(); found && isHist && item.CurrentBindingRef != nil &&
			item.CurrentBindingRef.SemanticManifestHash == semanticManifestHash &&
			runtimecontract.RuntimeCWIPrerequisiteReadyForConsumer(facts, item, src.AcceptanceCoverageWorkItemID) {
			// This generation's original complete effect left execution only.
			// It is omitted from future planning, not treated as settled credit.
			completed := false
			for _, focus := range facts.CompletedFocuses {
				if focus.ID == item.FocusID && len(focus.CoverageWorkItemIDs) == 1 && focus.CoverageWorkItemIDs[0] == item.ID {
					completed = true
				}
			}
			if completed {
				continue
			}
		}
		if found && runtimeCWIBoundBySemanticLineage(facts, item, semanticManifestHash, coverage) {
			ret = append(ret, id)
			continue
		}
		if !found || item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled ||
			item.State != runtimecontract.RuntimeCoverageItemStateSatisfied || item.CurrentBindingRef == nil {
			return nil, nil, fmt.Errorf("%w: semantic order lineage contains non-settled ineligible coverage %q", common.ErrConflict, id)
		}
	}
	changed := make([]common.CoverageWorkItemID, 0)
	for _, id := range eligible {
		if _, found := seen[id]; !found {
			changed = append(changed, id)
		}
	}
	return ret, changed, nil
}

// runtimeSemanticGenerationEligibleClosure is the single owner-local scope
// derivation used when an immutable semantic order is compared with current
// SM-2 eligibility. Normal Definition generations own the complete currently
// eligible closure, so a newly unlocked CWI retires their order. Validation
// failure repair and implementation-work generations are deliberately one-CWI
// authority: unrelated Definition CWIs may be eligible concurrently, but they
// cannot invalidate or be absorbed into either scoped generation.
func runtimeSemanticGenerationEligibleClosure(facts runtimecontract.RuntimeFacts, manifest runtimecontract.RuntimeSemanticPlanManifest) ([]common.CoverageWorkItemID, error) {
	manifest = manifest.Normalized()
	eligible := runtimecontract.RuntimeCWIsEligibleForPlanning(facts)
	var scopedCoverageID common.CoverageWorkItemID
	scopedKind := ""
	for _, obligation := range manifest.ProofObligations {
		kind := ""
		if obligation.ValidationFailureRepair != nil {
			kind = "validation failure repair"
		}
		if obligation.ImplementationWork != nil {
			if kind != "" {
				return nil, fmt.Errorf("%w: semantic generation mixes validation repair and implementation work", common.ErrConflict)
			}
			kind = "implementation work"
		}
		if kind == "" {
			continue
		}
		if scopedCoverageID != "" && (scopedCoverageID != obligation.CoverageWorkItemID || scopedKind != kind) {
			return nil, fmt.Errorf("%w: %s semantic generation spans multiple CWI or purposes", common.ErrConflict, kind)
		}
		scopedCoverageID, scopedKind = obligation.CoverageWorkItemID, kind
	}
	if scopedCoverageID == "" {
		return runtimeOrdinarySemanticEligibleClosure(facts, manifest, eligible), nil
	}
	if len(manifest.CoverageItems) != 1 || manifest.CoverageItems[0].ID != scopedCoverageID || len(manifest.ProofObligations) != 1 {
		return nil, fmt.Errorf("%w: %s semantic generation is not scoped to exactly one CWI", common.ErrConflict, scopedKind)
	}
	for _, coverageID := range eligible {
		if coverageID == scopedCoverageID {
			return []common.CoverageWorkItemID{scopedCoverageID}, nil
		}
	}
	return nil, nil
}

// runtimeCWIBoundBySemanticLineage accepts only an exact current-generation
// binding that is still present in the active focus queue and whose declared
// prerequisites retain settled credit. It does not make bound rows generally
// eligible for planning and cannot revive a stale or completed binding.
func runtimeCWIBoundBySemanticLineage(
	facts runtimecontract.RuntimeFacts,
	item runtimecontract.RuntimeCoverageItemFact,
	semanticManifestHash string,
	coverage map[common.CoverageWorkItemID]runtimecontract.RuntimeCoverageItemFact,
) bool {
	if item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound ||
		item.State == runtimecontract.RuntimeCoverageItemStateSatisfied || item.CurrentBindingRef == nil ||
		item.CurrentBindingRef.SemanticManifestHash != semanticManifestHash {
		return false
	}
	for _, prerequisiteID := range item.PrerequisiteCoverageWorkItemIDs {
		prerequisite, found := coverage[prerequisiteID]
		if !found || !runtimecontract.RuntimeCWIPrerequisiteReadyForConsumer(facts, prerequisite, item.ID) {
			return false
		}
	}
	for _, focus := range append([]runtimecontract.CoverageFocus{facts.Focus}, facts.RemainingFocuses...) {
		binding, found := coverageBindingForRuntimeCWI(focus, item.ID)
		if !found {
			continue
		}
		ref := runtimecontract.RuntimeCWIBindingRefForCoverageBinding(binding, semanticManifestHash)
		return runtimecontract.SameRuntimeCWIBindingRef(*item.CurrentBindingRef, ref)
	}
	return false
}

func runtimeCWIPlanningMembersOfSemanticOrder(facts runtimecontract.RuntimeFacts, acceptedOrder []common.CoverageWorkItemID) []common.CoverageWorkItemID {
	eligible := runtimecontract.RuntimeCWIsEligibleForPlanning(facts)
	eligibleSet := make(map[common.CoverageWorkItemID]struct{}, len(eligible))
	for _, id := range eligible {
		eligibleSet[id] = struct{}{}
	}
	ret := make([]common.CoverageWorkItemID, 0, len(eligible))
	for _, id := range acceptedOrder {
		if _, found := eligibleSet[id]; found {
			ret = append(ret, id)
		}
	}
	return ret
}

func sameCoverageIDs(left, right []common.CoverageWorkItemID) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func sameCoverageFocusProjection(left, right runtimecontract.RuntimeFacts) bool {
	left, right = left.Normalized(), right.Normalized()
	if left.Focus.ID != right.Focus.ID || len(left.RemainingFocuses) != len(right.RemainingFocuses) || len(left.CompletedFocuses) != len(right.CompletedFocuses) {
		return false
	}
	for index := range left.RemainingFocuses {
		if left.RemainingFocuses[index].ID != right.RemainingFocuses[index].ID {
			return false
		}
	}
	for index := range left.CompletedFocuses {
		if left.CompletedFocuses[index].ID != right.CompletedFocuses[index].ID {
			return false
		}
	}
	return left.Repair.FocusID == right.Repair.FocusID && left.Repair.SliceID == right.Repair.SliceID
}

func isActiveCarryoverHistoricalBehavior(item runtimecontract.RuntimeCoverageItemFact) bool {
	return item.CurrentBindingRef != nil &&
		item.HistoricalBehavior == nil &&
		item.PredecessorCarryover != nil &&
		item.PredecessorCarryover.Active &&
		item.PredecessorCarryover.HistoricalAcceptance != nil
}

func isActiveCarryoverHistoricalBehaviorItem(item runtimecontract.RuntimeCoverageItemFact) bool {
	return item.State == runtimecontract.RuntimeCoverageItemStateOpen &&
		item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateBound &&
		isActiveCarryoverHistoricalBehavior(item)
}

func reopenRuntimeCWIs(facts runtimecontract.RuntimeFacts, triggers []runtimeCWIReopenTrigger) (runtimecontract.RuntimeFacts, []common.CoverageWorkItemID, error) {
	if err := requireCurrentRuntimeCWILedger(facts); err != nil {
		return runtimecontract.RuntimeFacts{}, nil, err
	}
	if len(triggers) == 0 {
		return facts, nil, nil
	}
	sort.SliceStable(triggers, func(i, j int) bool {
		return string(triggers[i].CoverageWorkItemID) < string(triggers[j].CoverageWorkItemID)
	})
	byID := make(map[common.CoverageWorkItemID]int, len(facts.Coverage))
	for index, item := range facts.Coverage {
		byID[item.ID] = index
	}
	reopened := make([]common.CoverageWorkItemID, 0, len(triggers))
	seen := make(map[common.CoverageWorkItemID]struct{}, len(triggers))
	for _, trigger := range triggers {
		coverageID := trigger.CoverageWorkItemID
		if coverageID == "" {
			continue
		}
		if _, duplicate := seen[coverageID]; duplicate {
			continue
		}
		seen[coverageID] = struct{}{}
		index, found := byID[coverageID]
		if !found {
			return runtimecontract.RuntimeFacts{}, nil, fmt.Errorf("runtime CWI reopen references unknown coverage %q", coverageID)
		}
		item := &facts.Coverage[index]
		if item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateReopened {
			continue
		}
		// A declared dependency can be observed before its dependent CWI has
		// settled. That is not a second reopen: the item is already open or
		// still executing, so this trigger is a deterministic no-op.
		canReopenSettled := item.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateSettled && item.CurrentBindingRef != nil && item.State == runtimecontract.RuntimeCoverageItemStateSatisfied
		if !canReopenSettled && !isActiveCarryoverHistoricalBehaviorItem(*item) {
			continue
		}
		previous := item.CurrentBindingRef.Clone()
		lineage := runtimecontract.RuntimeCWIReopenLineage{
			PreviousBindingRef: previous,
			TriggerRef:         strings.TrimSpace(trigger.TriggerRef),
			Reason:             strings.TrimSpace(trigger.Reason),
		}
		if err := lineage.Validate(); err != nil {
			return runtimecontract.RuntimeFacts{}, nil, err
		}
		if len(item.ReopenLineage) >= runtimecontract.RuntimeCWIReopenLineageLimit {
			return runtimecontract.RuntimeFacts{}, nil, fmt.Errorf("runtime CWI reopen lineage exceeds bounded limit %d", runtimecontract.RuntimeCWIReopenLineageLimit)
		}
		item.ReopenLineage = append(item.ReopenLineage, lineage)
		item.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStateReopened
		item.CurrentBindingRef = nil
		item.State = runtimecontract.RuntimeCoverageItemStateOpen
		item.LastAssessmentID = ""
		if item.PredecessorCarryover != nil && item.PredecessorCarryover.Active {
			retired := item.PredecessorCarryover.Clone()
			retired.Active = false
			item.PredecessorCarryover = &retired
		}
		item.ReopenedByEvidenceRefs = append(item.ReopenedByEvidenceRefs, lineage.TriggerRef)
		reopened = append(reopened, coverageID)
	}
	if len(reopened) == 0 {
		return facts, nil, nil
	}
	updated, err := replaceRuntimeCWIFocusProjection(facts, reopened)
	if err != nil {
		return runtimecontract.RuntimeFacts{}, nil, err
	}
	reconcileCarryoverStateChangeOnReopen(&updated, reopened)
	return updated, reopened, nil
}

func reconcileCarryoverStateChangeOnReopen(facts *runtimecontract.RuntimeFacts, reopened []common.CoverageWorkItemID) {
	if facts == nil || !facts.StateChange.Required || !facts.StateChange.Satisfied || len(reopened) == 0 {
		return
	}
	retiredCarryover := false
	reopenedSet := make(map[common.CoverageWorkItemID]struct{}, len(reopened))
	for _, id := range reopened {
		reopenedSet[id] = struct{}{}
	}
	for _, row := range facts.Coverage {
		if _, wasReopened := reopenedSet[row.ID]; wasReopened && row.PredecessorCarryover != nil && !row.PredecessorCarryover.Active {
			retiredCarryover = true
			break
		}
	}
	if !retiredCarryover {
		return
	}
	// If any real current-Run non-carryover evidence supports StateChange, keep
	// it satisfied and strip only retired carryover placeholder refs.
	hasCurrentRunEvidence := false
	for _, ref := range facts.StateChange.EvidenceRefs {
		if !strings.HasPrefix(strings.TrimSpace(ref), "carryover/") {
			hasCurrentRunEvidence = true
			break
		}
	}
	if hasCurrentRunEvidence {
		filteredRefs := make([]string, 0, len(facts.StateChange.EvidenceRefs))
		for _, ref := range facts.StateChange.EvidenceRefs {
			if strings.HasPrefix(strings.TrimSpace(ref), "carryover/") {
				continue
			}
			filteredRefs = append(filteredRefs, ref)
		}
		facts.StateChange.EvidenceRefs = filteredRefs
		if strings.HasPrefix(strings.TrimSpace(facts.StateChange.LastEvidenceRevision), "carryover/") {
			facts.StateChange.LastEvidenceRevision = ""
		}
		facts.StateChange = facts.StateChange.Normalized()
		return
	}
	activeCarryover := make(map[common.CoverageWorkItemID]struct{}, len(facts.Coverage))
	for _, row := range facts.Coverage {
		settledCarryover := row.CWIConvergenceState == runtimecontract.RuntimeCWIConvergenceStateSettled &&
			row.State == runtimecontract.RuntimeCoverageItemStateSatisfied &&
			row.PredecessorCarryover != nil &&
			row.PredecessorCarryover.Active
		if settledCarryover || isActiveCarryoverHistoricalBehaviorItem(row) {
			activeCarryover[row.ID] = struct{}{}
		}
	}
	explicitSourceIDs := extractCarryoverStateChangeRefCWIIDs(facts.StateChange.EvidenceRefs)
	if len(explicitSourceIDs) > 0 {
		var survivingProven []common.CoverageWorkItemID
		for _, id := range explicitSourceIDs {
			if _, ok := activeCarryover[id]; ok {
				survivingProven = append(survivingProven, id)
			}
		}
		stillSatisfied := len(survivingProven) > 0 &&
			(len(facts.StateChange.CoverageWorkItemIDs) == 0 || coverageIDsIntersect(facts.StateChange.CoverageWorkItemIDs, survivingProven))
		if stillSatisfied {
			filteredRefs := make([]string, 0, len(facts.StateChange.EvidenceRefs))
			for _, ref := range facts.StateChange.EvidenceRefs {
				if id, isExplicit := carryoverStateChangeRefCWIID(ref); isExplicit {
					if _, active := activeCarryover[id]; !active {
						continue
					}
				}
				filteredRefs = append(filteredRefs, ref)
			}
			facts.StateChange.EvidenceRefs = filteredRefs
			facts.StateChange = facts.StateChange.Normalized()
			return
		}
	} else if carryoverCoversStateChangeLedger(*facts, activeCarryover, false) {
		return
	}
	facts.StateChange.Satisfied = false
	filteredRefs := make([]string, 0, len(facts.StateChange.EvidenceRefs))
	for _, ref := range facts.StateChange.EvidenceRefs {
		if !strings.HasPrefix(strings.TrimSpace(ref), "carryover/") {
			filteredRefs = append(filteredRefs, ref)
		}
	}
	facts.StateChange.EvidenceRefs = filteredRefs
	if strings.HasPrefix(strings.TrimSpace(facts.StateChange.LastEvidenceRevision), "carryover/") {
		facts.StateChange.LastEvidenceRevision = ""
	}
	facts.StateChange = facts.StateChange.Normalized()
}

// applyRuntimeCWIReopen is the single SM-2 mutation helper for receipt- and
// reconciliation-driven CWI reopening. It changes the canonical Coverage
// ledger, its focus projection, and the current reconciliation contract in
// one owner-local aggregate transaction. Callers retain responsibility for
// recording their own SM-4 batch/result facts before superseding an active
// generation, so no transport history is discarded.
func applyRuntimeCWIReopen(aggregate *RuntimeAggregate, triggers []runtimeCWIReopenTrigger) ([]common.CoverageWorkItemID, error) {
	if aggregate == nil {
		return nil, common.ErrInvalidArgument
	}
	// A mapped predecessor has already executed its original effect. Any
	// request to revisit its acceptance must target the confirmed ordinary
	// consumer; reopening the create-only binding would repeat real behavior.
	// Active carryover historical behavior (HistoricalBehavior == nil) is the
	// exception when its own carried-over deliverable drifts: it reopens
	// directly and cascades reopen to any already-settled consumer so subsequent
	// re-execution can hand off cleanly and never leaves stale consumer credit.
	rows := runtimeCoverageByID(aggregate.Facts.Coverage)
	existingTriggers := make(map[common.CoverageWorkItemID]struct{}, len(triggers))
	for _, trigger := range triggers {
		if trigger.CoverageWorkItemID != "" {
			existingTriggers[trigger.CoverageWorkItemID] = struct{}{}
		}
	}
	var cascade []runtimeCWIReopenTrigger
	for index := range triggers {
		row := rows[triggers[index].CoverageWorkItemID]
		if isActiveCarryoverHistoricalBehavior(row) {
			if consumer, reason, ok := settledCarryoverConsumerForDirectReopen(rows, row, triggers[index].Reason); ok {
				if _, already := existingTriggers[consumer.ID]; !already {
					cascade = append(cascade, runtimeCWIReopenTrigger{
						CoverageWorkItemID: consumer.ID,
						TriggerRef:         triggers[index].TriggerRef,
						Reason:             reason,
					})
					existingTriggers[consumer.ID] = struct{}{}
				}
			}
			continue
		}
		if src, ok := row.HistoricalAcceptanceSource(); ok {
			triggers[index].CoverageWorkItemID = src.AcceptanceCoverageWorkItemID
		}
	}
	triggers = append(triggers, cascade...)
	updated, reopened, err := reopenRuntimeCWIs(aggregate.Facts, triggers)
	if err != nil || len(reopened) == 0 {
		return reopened, err
	}
	revokeHistoricalAcceptanceCredit(&updated)
	contract, err := canonicalRuntimeCWIReconciliationContract(updated)
	if err != nil {
		return nil, err
	}
	aggregate.Facts = updated
	aggregate.Facts.ReconciliationContract = contract
	return reopened, nil
}

// settledCarryoverConsumerForDirectReopen returns the already-settled consumer
// and canonical reopen reason when an active carryover historical behavior CWI
// is directly reopened so stale consumer credit is cleared atomically.
func settledCarryoverConsumerForDirectReopen(
	rows map[common.CoverageWorkItemID]runtimecontract.RuntimeCoverageItemFact,
	row runtimecontract.RuntimeCoverageItemFact,
	rawReason string,
) (runtimecontract.RuntimeCoverageItemFact, string, bool) {
	if !isActiveCarryoverHistoricalBehavior(row) {
		return runtimecontract.RuntimeCoverageItemFact{}, "", false
	}
	consumerID := row.PredecessorCarryover.HistoricalAcceptance.AcceptanceCoverageWorkItemID
	if consumerID == "" || consumerID == row.ID {
		return runtimecontract.RuntimeCoverageItemFact{}, "", false
	}
	consumer, ok := rows[consumerID]
	if !ok || consumer.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateSettled ||
		consumer.State != runtimecontract.RuntimeCoverageItemStateSatisfied ||
		consumer.CurrentBindingRef == nil {
		return runtimecontract.RuntimeCoverageItemFact{}, "", false
	}
	reason := fmt.Sprintf("historical prerequisite %s reopened", row.ID)
	if trimmed := strings.TrimSpace(rawReason); trimmed != "" {
		reason = fmt.Sprintf("historical prerequisite %s reopened: %s", row.ID, trimmed)
	}
	return consumer, reason, true
}

// retireRuntimeCWIBinding is the sole no-effect binding retirement CAS. A
// semantic generation may have been retired earlier, but that transition does
// not make this CWI mutation implicit.
func (c *authorityComponent) retireRuntimeCWIBinding(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, fact RuntimeCWIBindingRetirementFact) (RuntimeAggregate, error) {
	if c == nil || c.repository == nil || workspaceID == "" || runID == "" {
		return RuntimeAggregate{}, common.ErrInvalidArgument
	}
	fact = fact.normalized()
	if err := fact.validate(); err != nil {
		return RuntimeAggregate{}, err
	}
	aggregate, err := c.load(ctx, workspaceID, runID)
	if err != nil {
		return RuntimeAggregate{}, err
	}
	if aggregate.Facts.WorkspaceID != workspaceID || aggregate.Facts.RunID != runID {
		return RuntimeAggregate{}, fmt.Errorf("%w: runtime CWI binding retirement scope mismatch", common.ErrConflict)
	}
	if runtimeCWIBindingRetirementExists(aggregate.Facts.Coverage, fact) {
		return aggregate, nil
	}
	if aggregate.StateRevision != fact.ExpectedStateRevision {
		return RuntimeAggregate{}, fmt.Errorf("%w: runtime CWI binding retirement state revision is stale", common.ErrConflict)
	}
	if aggregate.ActiveDispatch != nil {
		return RuntimeAggregate{}, fmt.Errorf("%w: runtime CWI binding retirement has an active dispatch", common.ErrConflict)
	}
	if err := applyRuntimeCWIBindingRetirement(&aggregate, fact); err != nil {
		return RuntimeAggregate{}, err
	}
	expectedRevision := aggregate.StateRevision
	aggregate.StateRevision++

	if err := c.transitions.Commit(ctx, aggregate, expectedRevision); err != nil {
		return RuntimeAggregate{}, err
	}
	return aggregate, nil
}

func runtimeCWIBindingRetirementExists(coverage []runtimecontract.RuntimeCoverageItemFact, fact RuntimeCWIBindingRetirementFact) bool {
	for _, item := range coverage {
		if item.ID != fact.CoverageWorkItemID {
			continue
		}
		for _, existing := range item.BindingRetirementLineage {
			existing = existing.Normalized()
			if runtimecontract.SameRuntimeCWIBindingRef(existing.RetiredBindingRef, fact.CurrentBindingRef) && existing.CausationRef == fact.CausationRef {
				return true
			}
		}
	}
	return false
}

func applyRuntimeCWIBindingRetirement(aggregate *RuntimeAggregate, fact RuntimeCWIBindingRetirementFact) error {
	index := runtimeCWICoverageIndex(aggregate.Facts.Coverage, fact.CoverageWorkItemID)
	if index < 0 {
		return fmt.Errorf("%w: runtime CWI binding retirement references unknown coverage %q", common.ErrConflict, fact.CoverageWorkItemID)
	}
	if err := retireCurrentRuntimeCWIBinding(&aggregate.Facts.Coverage[index], fact); err != nil {
		return err
	}
	updated, err := replaceRuntimeCWIFocusProjection(aggregate.Facts, []common.CoverageWorkItemID{fact.CoverageWorkItemID})
	if err != nil {
		return err
	}
	contract, err := canonicalRuntimeCWIReconciliationContract(updated)
	if err != nil {
		return err
	}
	updated.ReconciliationContract = contract
	aggregate.Facts = updated
	if _, err := supersedeActiveReconciliationForCurrentContract(aggregate); err != nil {
		return err
	}
	if err := runtimecontract.ValidateRuntimeCWIBindingRetirementsAgainstExecution(aggregate.Facts, nil, (aggregate.CompletedDispatches), aggregate.OperationReceipts); err != nil {
		return fmt.Errorf("%w: %v", common.ErrConflict, err)
	}
	facts, decision, err := reduceRuntimeAggregateWithDirective(*aggregate, aggregate.Facts, nil)
	if err != nil {
		return err
	}
	aggregate.Facts, aggregate.Decision = facts, decision
	return nil
}

func runtimeCWICoverageIndex(coverage []runtimecontract.RuntimeCoverageItemFact, coverageID common.CoverageWorkItemID) int {
	for idx := range coverage {
		if coverage[idx].ID == coverageID {
			return idx
		}
	}
	return -1
}

func retireCurrentRuntimeCWIBinding(item *runtimecontract.RuntimeCoverageItemFact, fact RuntimeCWIBindingRetirementFact) error {
	if item.CWIConvergenceState != runtimecontract.RuntimeCWIConvergenceStateBound || item.CurrentBindingRef == nil || !runtimecontract.SameRuntimeCWIBindingRef(*item.CurrentBindingRef, fact.CurrentBindingRef) {
		return fmt.Errorf("%w: runtime CWI binding retirement does not match the current bound binding", common.ErrConflict)
	}
	if len(item.BindingRetirementLineage) >= runtimecontract.RuntimeCWIBindingRetirementLineageLimit {
		return fmt.Errorf("runtime CWI binding retirement lineage exceeds bounded limit %d", runtimecontract.RuntimeCWIBindingRetirementLineageLimit)
	}
	lineage := runtimecontract.RuntimeCWIBindingRetirementLineage{
		RetiredBindingRef: fact.CurrentBindingRef, CausationRef: fact.CausationRef, Reason: fact.Reason,
	}.Normalized()
	if err := lineage.Validate(); err != nil {
		return err
	}
	item.BindingRetirementLineage = append(item.BindingRetirementLineage, lineage)
	item.CurrentBindingRef = nil
	item.CWIConvergenceState = runtimecontract.RuntimeCWIConvergenceStatePlanning
	return nil
}

func supersedeActiveReconciliationForCurrentContract(aggregate *RuntimeAggregate) (bool, error) {
	if aggregate == nil || aggregate.Reconciliation.Request == nil {
		return false, nil
	}
	request := aggregate.Reconciliation.Request.Clone()
	contract := aggregate.Facts.ReconciliationContract.Normalized()
	if contract.SchemaVersion != "" && request.ValidateAgainstContract(contract) == nil {
		return false, nil
	}
	ledger := aggregate.Reconciliation.Clone()
	previous := runtimecontract.RuntimeCWIReconciliationGeneration{
		Superseded:  true,
		Request:     request,
		RequestHash: ledger.RequestHash,
		Batch:       ledger.Batch,
		Results:     append([]runtimecontract.RuntimeCWIReconciliationResult(nil), ledger.Results...),
		Reopened:    append([]runtimecontract.RuntimeCWIReconciliationReopenedLineage(nil), ledger.Reopened...),
	}
	if err := previous.Validate(); err != nil {
		return false, err
	}
	ledger.History = append(ledger.History, previous)
	ledger.Request = nil
	ledger.RequestHash = ""
	ledger.Batch = nil
	ledger.Results = nil
	ledger.Reopened = nil
	aggregate.Reconciliation = ledger.Normalized()
	if err := aggregate.Reconciliation.Validate(); err != nil {
		return false, err
	}
	return true, nil
}
