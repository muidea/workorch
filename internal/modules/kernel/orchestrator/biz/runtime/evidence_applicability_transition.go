package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/internal/proof"
	orchestratorcommon "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (event RuntimeInternalEvent) validateEvidenceApplicabilityEnvelope() error {
	if event.Authority == nil {
		return nil
	}
	payload := *event.Authority
	batch := payload.EvidenceApplicabilityBatch
	payload.EvidenceApplicabilityBatch = nil
	if event.Kind == RuntimeInternalEventEvidenceApplicabilityObserved {
		if len(batch) == 0 || !runtimecontract.RuntimeRawEqual(payload, RuntimeInternalAuthorityPayload{}) {
			return fmt.Errorf("%w: evidence applicability requires a non-empty owner observation batch", common.ErrInvalidArgument)
		}
		seenReq := make(map[string]struct{}, len(batch))
		seenSource := make(map[common.EvidenceRecordID]struct{}, len(batch))
		for _, observation := range batch {
			if err := observation.ValidateRaw(); err != nil {
				return err
			}
			if _, dup := seenReq[observation.Request.RequestID]; dup {
				return fmt.Errorf("%w: applicability batch repeats RequestID %q", common.ErrInvalidArgument, observation.Request.RequestID)
			}
			if _, dup := seenSource[observation.Request.SourceEvidenceID]; dup {
				return fmt.Errorf("%w: applicability batch repeats SourceEvidenceID %q", common.ErrInvalidArgument, observation.Request.SourceEvidenceID)
			}
			seenReq[observation.Request.RequestID] = struct{}{}
			seenSource[observation.Request.SourceEvidenceID] = struct{}{}
		}
		return nil
	}
	if len(batch) > 0 {
		return fmt.Errorf("%w: unrelated private event cannot carry applicability observation", common.ErrInvalidArgument)
	}
	return nil
}

func evidenceApplicabilityObservationChangesSemanticSet(
	beforePool []runtimecontract.RuntimeOwnerRevisionSetPoolEntry,
	before []runtimecontract.RuntimeEvidenceApplicabilityObservation,
	afterPool []runtimecontract.RuntimeOwnerRevisionSetPoolEntry,
	added runtimecontract.RuntimeEvidenceApplicabilityObservation,
) bool {
	if added.Request.PurposeRef == runtimecontract.RuntimeHistoricalEffectProofV1 {
		return false
	}
	addedDeps, err := runtimecontract.ResolveRuntimeEvidenceApplicabilityDependencies(afterPool, added)
	if err != nil {
		return true
	}
	for i := len(before) - 1; i >= 0; i-- {
		existing := &before[i]
		if existing.Request.PurposeRef == runtimecontract.RuntimeHistoricalEffectProofV1 ||
			existing.Request.SourceEvidenceID != added.Request.SourceEvidenceID {
			continue
		}
		existingDeps, err := runtimecontract.ResolveRuntimeEvidenceApplicabilityDependencies(beforePool, *existing)
		if err != nil {
			continue
		}
		if existing.Request.SourceEvidenceHash == added.Request.SourceEvidenceHash &&
			existing.Request.SourceReceiptHash == added.Request.SourceReceiptHash &&
			existing.Missing == added.Missing &&
			runtimecontract.RuntimeRawEqual(existingDeps, addedDeps) {
			return false
		}
	}
	after := append(slices.Clone(before), added)
	return runtimecontract.StableRuntimeEvidenceApplicabilitySemanticHash(beforePool, before) != runtimecontract.StableRuntimeEvidenceApplicabilitySemanticHash(afterPool, after)
}

func firstSemanticChangingApplicabilityRequest(
	before []runtimecontract.RuntimeEvidenceApplicabilityObservation,
	afterPool []runtimecontract.RuntimeOwnerRevisionSetPoolEntry,
	added []runtimecontract.RuntimeEvidenceApplicabilityObservation,
) (runtimecontract.RuntimeEvidenceApplicabilityRequest, bool) {
	running := slices.Clone(before)
	for _, item := range added {
		if evidenceApplicabilityObservationChangesSemanticSet(afterPool, running, afterPool, item) {
			return item.Request, true
		}
		running = append(running, item)
	}
	return runtimecontract.RuntimeEvidenceApplicabilityRequest{}, false
}

func validateEvidenceApplicabilityObservationTransition(previous, next RuntimeAggregate) error {
	before, after := previous.Facts.EvidenceApplicabilityObservations, next.Facts.EvidenceApplicabilityObservations
	if len(after) < len(before) {
		return fmt.Errorf("%w: applicability observations are append-only facts", common.ErrConflict)
	}
	addedCount := len(after) - len(before)
	beforePool, afterPool := previous.Facts.EvidenceApplicabilityDependencyPool, next.Facts.EvidenceApplicabilityDependencyPool
	if len(afterPool) < len(beforePool) || len(afterPool) > len(beforePool)+addedCount {
		return fmt.Errorf("%w: applicability dependency pool is append-only single-CAS", common.ErrConflict)
	}
	if len(beforePool) > 0 && !runtimecontract.RuntimeRawEqual(beforePool, afterPool[:len(beforePool)]) {
		return fmt.Errorf("%w: original applicability dependency pool entry cannot be rewritten", common.ErrConflict)
	}
	if addedCount == 0 && len(afterPool) != len(beforePool) {
		return fmt.Errorf("%w: applicability dependency pool cannot grow without an observation", common.ErrConflict)
	}
	if len(before) > 0 && !runtimecontract.RuntimeRawEqual(before, after[:len(before)]) {
		return fmt.Errorf("%w: original applicability observation cannot be rewritten", common.ErrConflict)
	}
	if addedCount > 0 {
		added := after[len(before):]
		if previous.Termination != nil || previous.TerminalMaterialSeal != nil || isTerminalConvergenceState(previous.Decision.State) || previous.ActiveDispatch != nil {
			return fmt.Errorf("%w: applicability observation crossed its original authority window", common.ErrConflict)
		}
		if runtimeApplicabilityHasUnsettledProvider(previous) {
			return fmt.Errorf("%w: applicability cannot retire unsettled provider responsibility", common.ErrConflict)
		}
		seenSource := make(map[common.EvidenceRecordID]struct{}, addedCount)
		referencedNewPool := make(map[int]bool)
		allHistorical := added[0].Request.PurposeRef == runtimecontract.RuntimeHistoricalEffectProofV1
		for _, item := range added {
			if item.Request.IssuedAtStateRevision != previous.StateRevision || item.RecordedAtStateRevision != next.StateRevision || item.Request.EvidenceRevision != previous.Facts.EvidenceRevision {
				return fmt.Errorf("%w: applicability observation crossed its original authority window", common.ErrConflict)
			}
			if _, dup := seenSource[item.Request.SourceEvidenceID]; dup {
				return fmt.Errorf("%w: applicability batch repeats SourceEvidenceID", common.ErrConflict)
			}
			seenSource[item.Request.SourceEvidenceID] = struct{}{}
			if (item.Request.PurposeRef == runtimecontract.RuntimeHistoricalEffectProofV1) != allHistorical {
				return fmt.Errorf("%w: applicability batch cannot mix historical and ordinary observations", common.ErrConflict)
			}
			if !item.Missing && item.DependenciesPoolIndex != nil && *item.DependenciesPoolIndex >= len(beforePool) {
				if *item.DependenciesPoolIndex >= len(afterPool) {
					return fmt.Errorf("%w: new applicability pool index out of range", common.ErrConflict)
				}
				referencedNewPool[*item.DependenciesPoolIndex] = true
			}
		}
		for idx := len(beforePool); idx < len(afterPool); idx++ {
			if !referencedNewPool[idx] {
				return fmt.Errorf("%w: new applicability pool entry must be referenced by an added observation", common.ErrConflict)
			}
		}
		if allHistorical {
			expected := snapshotRuntimeAggregateWithSharedHistory(previous)
			expected.StateRevision = next.StateRevision
			expected.Facts.EvidenceApplicabilityDependencyPool = runtimecontract.CloneRuntimeOwnerRevisionSetPool(afterPool)
			expected.Facts.EvidenceApplicabilityObservations = runtimecontract.CloneRuntimeEvidenceApplicabilityObservations(after)
			if !runtimecontract.RuntimeRawEqual(expected, next) {
				return fmt.Errorf("%w: historical audit can only append its original observation", common.ErrConflict)
			}
			return nil
		}
		// Historical effect audit observations are ignored by StableRuntimeEvidenceApplicabilitySemanticHash,
		// so only non-historical observations can alter the semantic applicability hash.
		if changeReq, changed := firstSemanticChangingApplicabilityRequest(before, afterPool, added); changed {
			expected := RuntimeAggregate{
				CandidateAttempts:        slices.Clone(previous.CandidateAttempts),
				CandidateRequestSessions: slices.Clone(previous.CandidateRequestSessions),
			}
			transaction := previous.Decision.AuthorityTransaction()
			retireUnsealedCandidateForApplicability(&expected, transaction, changeReq)
			if len(next.CandidateAttempts) != len(expected.CandidateAttempts) || len(next.CandidateRequestSessions) != len(expected.CandidateRequestSessions) {
				return fmt.Errorf("%w: applicability retirement cannot add or discard candidate history", common.ErrConflict)
			}
			for index, attempt := range previous.CandidateAttempts {
				if attempt.Transaction == transaction && !runtimecontract.RuntimeRawEqual(next.CandidateAttempts[index], expected.CandidateAttempts[index]) {
					return fmt.Errorf("%w: applicability retirement has incomplete candidate write set", common.ErrConflict)
				}
			}
			for index, session := range previous.CandidateRequestSessions {
				if session.Transaction == transaction && !runtimecontract.RuntimeRawEqual(next.CandidateRequestSessions[index], expected.CandidateRequestSessions[index]) {
					return fmt.Errorf("%w: applicability retirement has incomplete request write set", common.ErrConflict)
				}
			}
		}
	}
	return nil
}

// Only the admitted owner or its private writer compiles exact source joins.
func compileRuntimeEvidenceApplicabilityRequest(aggregate RuntimeAggregate, evidenceID common.EvidenceRecordID) (runtimecontract.RuntimeEvidenceApplicabilityRequest, error) {
	request, _, err := compileRuntimeEvidenceApplicabilitySource(aggregate, evidenceID)
	return request, err
}

// Request identity and read projection share the same exact source compilation.
// This value belongs to this call only; the observation writer re-reads the owner.
func compileRuntimeEvidenceApplicabilitySource(aggregate RuntimeAggregate, evidenceID common.EvidenceRecordID) (runtimecontract.RuntimeEvidenceApplicabilityRequest, RuntimeOperationReadSource, error) {
	var fact runtimecontract.EvidenceFact
	matches := 0
	for _, value := range aggregate.Facts.Evidence.Accepted {
		if value.ID == evidenceID {
			fact, matches = value, matches+1
		}
	}
	if matches != 1 || fact.ApplicabilityDependencies == nil {
		return runtimecontract.RuntimeEvidenceApplicabilityRequest{}, RuntimeOperationReadSource{}, fmt.Errorf("%w: applicability requires unique versioned accepted source", common.ErrConflict)
	}
	var receiptHash string
	for _, receipt := range aggregate.OperationReceipts {
		if fact.SourceRef == "runtime-receipt/"+receipt.ExecutionKey && receipt.OperationID == fact.OperationID {
			if receiptHash != "" {
				return runtimecontract.RuntimeEvidenceApplicabilityRequest{}, RuntimeOperationReadSource{}, common.ErrConflict
			}
			receiptHash = runtimecontract.StableRuntimeOperationReceiptHash(receipt)
		}
	}
	source, err := CompileRuntimeOperationReadSource(aggregate, fact.DispatchID, fact.OperationID, receiptHash)
	if err != nil {
		return runtimecontract.RuntimeEvidenceApplicabilityRequest{}, RuntimeOperationReadSource{}, err
	}
	if !runtimecontract.RuntimeRawEqual(source.ApplicabilitySource, fact.ApplicabilityDependencies) || !runtimecontract.RuntimeRawEqual(&source.OriginalDependencies, fact.OwnerRevisionSet) {
		return runtimecontract.RuntimeEvidenceApplicabilityRequest{}, RuntimeOperationReadSource{}, fmt.Errorf("%w: applicability source payload mismatch", common.ErrConflict)
	}
	request := (runtimecontract.RuntimeEvidenceApplicabilityRequest{
		ProtocolRef:           runtimecontract.RuntimeEvidenceApplicabilityObservationV1,
		IssuedAtStateRevision: aggregate.StateRevision, EvidenceRevision: aggregate.Facts.EvidenceRevision,
		SourceEvidenceID: fact.ID, SourceEvidenceHash: runtimecontract.StableRuntimeEvidenceFactHash(fact), SourceReceiptHash: receiptHash,
		DispatchID: fact.DispatchID, OperationID: fact.OperationID,
		ReconciliationRequestHash: aggregate.Reconciliation.RequestHash,
		PurposeRef:                fact.ApplicabilityDependencies.PurposeRef,
	}).WithID()
	if err := request.ValidateRaw(); err != nil {
		return request, RuntimeOperationReadSource{}, err
	}
	return request, source, nil
}

type RuntimeEvidenceApplicabilityReadItem struct {
	Request runtimecontract.RuntimeEvidenceApplicabilityRequest
	Source  RuntimeOperationReadSource
}

// Only complete cold/owner-local gates may enter this pure continuation.
func compileRuntimeEvidenceApplicabilityReads(aggregate RuntimeAggregate) ([]RuntimeEvidenceApplicabilityReadItem, error) {
	if aggregate.ActiveDispatch != nil || aggregate.Termination != nil || aggregate.TerminalMaterialSeal != nil || isTerminalConvergenceState(aggregate.Decision.State) {
		return nil, nil
	}
	if runtimeApplicabilityHasUnsettledProvider(aggregate) {
		return nil, nil
	}
	var items []RuntimeEvidenceApplicabilityReadItem
	for _, fact := range aggregate.Facts.Evidence.Accepted {
		if fact.ApplicabilityDependencies == nil || runtimecontract.RuntimeEvidenceIsHistoricalEffect(fact) {
			continue
		}
		if runtimeEvidenceApplicabilityDeferred(aggregate.Facts, &aggregate, fact, aggregate.CoverageProofLineage) {
			continue
		}
		if runtimecontract.RuntimeEvidenceHasFreshApplicability(fact, aggregate.Facts.EvidenceApplicabilityDependencyPool, aggregate.Facts.EvidenceApplicabilityObservations, aggregate.Facts.ResourceMutationEvidenceRevision, aggregate.Facts.EvidenceRevision, aggregate.Reconciliation.RequestHash) ||
			runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, aggregate.Facts.EvidenceApplicabilityDependencyPool, aggregate.Facts.EvidenceApplicabilityObservations, aggregate.Facts.EvidenceRevision) {
			continue
		}
		if !runtimeApplicabilityEvidenceAttributable(aggregate.Facts, fact, aggregate.CoverageProofLineage) {
			continue
		}
		request, source, err := compileRuntimeEvidenceApplicabilitySource(aggregate, fact.ID)
		if err != nil {
			return nil, err
		}
		items = append(items, RuntimeEvidenceApplicabilityReadItem{Request: request, Source: source})
	}
	return items, nil
}

// Only complete cold/owner-local gates may enter this pure continuation.
func compileRuntimeEvidenceApplicabilityRead(aggregate RuntimeAggregate) (runtimecontract.RuntimeEvidenceApplicabilityRequest, RuntimeOperationReadSource, bool, error) {
	items, err := compileRuntimeEvidenceApplicabilityReads(aggregate)
	if err != nil || len(items) == 0 {
		return runtimecontract.RuntimeEvidenceApplicabilityRequest{}, RuntimeOperationReadSource{}, false, err
	}
	return items[0].Request, items[0].Source, true, nil
}

// Only complete cold/owner-local gates may consume this request-only result.
func nextRuntimeEvidenceApplicabilityRequest(aggregate RuntimeAggregate) (runtimecontract.RuntimeEvidenceApplicabilityRequest, bool, error) {
	request, _, required, err := compileRuntimeEvidenceApplicabilityRead(aggregate)
	return request, required, err
}

func runtimeApplicabilityEvidenceAttributable(facts runtimecontract.RuntimeFacts, fact runtimecontract.EvidenceFact, lineage []runtimecontract.RuntimeCoverageProofLineage) bool {
	return proof.EvidenceAppliesToAnyFocusWithLineage(facts, fact, lineage)
}

// A current-focus proof cannot close the Run while another current binding's
// versioned source still awaits a fresh observation since ResourceMutationEvidenceRevision.
// This is a facts-only reducer fence; aggregate admission and the query planner
// additionally bind the exact Resume/reconciliation generation.
func runtimeApplicabilityRevisionPending(facts runtimecontract.RuntimeFacts, lineage []runtimecontract.RuntimeCoverageProofLineage) bool {
	for _, fact := range facts.Evidence.Accepted {
		if fact.ApplicabilityDependencies != nil && !runtimecontract.RuntimeEvidenceIsHistoricalEffect(fact) &&
			!runtimecontract.RuntimeEvidenceHasObservedApplicabilitySince(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.ResourceMutationEvidenceRevision, facts.EvidenceRevision) &&
			!runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.EvidenceRevision) &&
			runtimeApplicabilityEvidenceAttributable(facts, fact, lineage) {
			return true
		}
	}
	return false
}

// runtimeFocusRepairInProgress reports whether the current focus is actively
// executing a repair transaction (edit -> fresh validation -> possible re-edit)
// whose cross-CWI applicability checks should be isolated until the focus
// exits repair, settles, or reaches a determined failure.
func runtimeFocusRepairInProgress(facts runtimecontract.RuntimeFacts, aggregate *RuntimeAggregate, proofLineage []runtimecontract.RuntimeCoverageProofLineage) bool {
	if strings.TrimSpace(facts.Focus.ID) == "" || currentFocusCoverageSatisfied(facts, proofLineage) {
		return false
	}
	if aggregate != nil && (aggregate.Termination != nil || aggregate.TerminalMaterialSeal != nil || isTerminalConvergenceState(aggregate.Decision.State)) {
		return false
	}
	if _, handled, err := reduceDeterminedFailure(runtimecontract.RuntimeDecision{Focus: facts.Focus}, facts); err == nil && handled {
		return false
	}
	if facts.RepairDirective != nil && facts.RepairDirective.FocusID == facts.Focus.ID && !repairDirectiveEvidenceSatisfied(facts, *facts.RepairDirective, proofLineage) {
		return true
	}
	if runtimeValidationFailureObservationIsTargetless(facts) {
		return true
	}
	if aggregate != nil {
		if aggregate.SemanticPlanning.FailureInputReview != nil {
			return true
		}
		if _, repairRequired, err := CurrentRuntimeValidationFailureRepairGenerationInput(*aggregate); err == nil && repairRequired {
			return true
		}
		if plan, err := CurrentRuntimeRepairSurfaceConfirmationPlan(*aggregate); err == nil && plan.Required() {
			return true
		}
	}
	return false
}

func runtimeEvidenceTargetsCurrentFocus(facts runtimecontract.RuntimeFacts, fact runtimecontract.EvidenceFact) bool {
	if len(fact.CoverageWorkItemIDs) > 0 {
		for _, focusID := range facts.Focus.CoverageWorkItemIDs {
			if slices.Contains(fact.CoverageWorkItemIDs, focusID) {
				return true
			}
		}
		return false
	}
	focusID := strings.TrimSpace(facts.Focus.ID)
	return focusID != "" && strings.TrimSpace(fact.FocusID) == focusID
}

func runtimeEvidenceApplicabilityDeferred(facts runtimecontract.RuntimeFacts, aggregate *RuntimeAggregate, fact runtimecontract.EvidenceFact, proofLineage []runtimecontract.RuntimeCoverageProofLineage) bool {
	if aggregate != nil && RuntimeImplementationWorkPurposePending(*aggregate) {
		return true
	}
	return runtimeFocusRepairInProgress(facts, aggregate, proofLineage) && !runtimeEvidenceTargetsCurrentFocus(facts, fact)
}

func runtimeApplicabilityGenerationPendingForActiveScope(aggregate RuntimeAggregate) bool {
	facts := aggregate.Facts
	reconciliationRequestHash := aggregate.Reconciliation.RequestHash
	for _, fact := range facts.Evidence.Accepted {
		if fact.ApplicabilityDependencies == nil || runtimecontract.RuntimeEvidenceIsHistoricalEffect(fact) {
			continue
		}
		if runtimeEvidenceApplicabilityDeferred(facts, &aggregate, fact, aggregate.CoverageProofLineage) {
			continue
		}
		if !runtimecontract.RuntimeEvidenceHasFreshApplicability(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.ResourceMutationEvidenceRevision, facts.EvidenceRevision, reconciliationRequestHash) &&
			!runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.EvidenceRevision) &&
			runtimeApplicabilityEvidenceAttributable(facts, fact, aggregate.CoverageProofLineage) {
			return true
		}
	}
	return false
}

// Aggregate-backed reductions also have the exact Resume/reconciliation fence.
// Keep this separate from the facts-only helper: transaction metadata must not
// be inferred from an old observation or added to immutable evidence facts.
func runtimeApplicabilityGenerationPending(facts runtimecontract.RuntimeFacts, lineage []runtimecontract.RuntimeCoverageProofLineage, reconciliationRequestHash string) bool {
	for _, fact := range facts.Evidence.Accepted {
		if fact.ApplicabilityDependencies != nil && !runtimecontract.RuntimeEvidenceIsHistoricalEffect(fact) &&
			!runtimecontract.RuntimeEvidenceHasFreshApplicability(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.ResourceMutationEvidenceRevision, facts.EvidenceRevision, reconciliationRequestHash) &&
			!runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.EvidenceRevision) &&
			runtimeApplicabilityEvidenceAttributable(facts, fact, lineage) {
			return true
		}
	}
	return false
}

// Project the first original source that still needs a read. The dependency
// ledger is the observation ledger, not a second acquisition/credit ledger.
// Generic prerequisite acquisition cannot submit this kind; SM-4 must use the
// concrete original-owner query and EvidenceApplicabilityObserved transaction.
func runtimeApplicabilityPrerequisiteDecision(base runtimecontract.RuntimeDecision, facts runtimecontract.RuntimeFacts, lineage *RuntimeAggregate, proofLineage []runtimecontract.RuntimeCoverageProofLineage) (runtimecontract.RuntimeDecision, bool, error) {
	for _, fact := range facts.Evidence.Accepted {
		if fact.ApplicabilityDependencies == nil || runtimecontract.RuntimeEvidenceIsHistoricalEffect(fact) {
			continue
		}
		if runtimeEvidenceApplicabilityDeferred(facts, lineage, fact, proofLineage) {
			continue
		}
		var fresh bool
		generation := ""
		if lineage != nil {
			generation = lineage.Reconciliation.RequestHash
			fresh = runtimecontract.RuntimeEvidenceHasFreshApplicability(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.ResourceMutationEvidenceRevision, facts.EvidenceRevision, generation)
		} else {
			fresh = runtimecontract.RuntimeEvidenceHasObservedApplicabilitySince(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.ResourceMutationEvidenceRevision, facts.EvidenceRevision)
		}
		if fresh || runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, facts.EvidenceRevision) {
			continue
		}
		if !runtimeApplicabilityEvidenceAttributable(facts, fact, proofLineage) {
			continue
		}
		id := runtimeApplicabilityPrerequisiteID(fact, facts.EvidenceRevision, generation)
		base.State = runtimecontract.ConvergenceStateNeedPrerequisite
		base.Prerequisites = []runtimecontract.RuntimePrerequisite{{ID: id, Kind: runtimecontract.RuntimeEvidenceApplicabilityPrerequisiteV1, Scope: runtimecontract.RuntimePrerequisiteScopeGlobal, OwnerModuleID: orchestratorcommon.ModuleID, SubjectRef: string(fact.ID), Reason: "observe original owner dependencies before current proof consumption"}}
		base.RequiredOutput = runtimecontract.RequiredOutputContract{PrerequisiteIDs: []string{id}}
		return base, true, nil
	}
	return runtimecontract.RuntimeDecision{}, false, nil
}

func runtimeApplicabilityPrerequisiteID(fact runtimecontract.EvidenceFact, revision, generation string) string {
	body, _ := json.Marshal(struct {
		ProtocolRef               string
		EvidenceID                common.EvidenceRecordID
		EvidenceHash              string
		EvidenceRevision          string
		ReconciliationRequestHash string
	}{string(runtimecontract.RuntimeEvidenceApplicabilityPrerequisiteV1), fact.ID, runtimecontract.StableRuntimeEvidenceFactHash(fact), revision, generation})
	digest := sha256.Sum256(body)
	return "evidence-read-debt-" + hex.EncodeToString(digest[:])
}

func validateRuntimeApplicabilityPrerequisiteProjection(aggregate RuntimeAggregate) error {
	for _, prerequisite := range aggregate.Decision.Prerequisites {
		if prerequisite.Kind != runtimecontract.RuntimeEvidenceApplicabilityPrerequisiteV1 {
			continue
		}
		if len(aggregate.Decision.Prerequisites) != 1 || runtimecontract.StableRequiredOutputHash(aggregate.Decision.RequiredOutput) != runtimecontract.StableRequiredOutputHash(runtimecontract.RequiredOutputContract{PrerequisiteIDs: []string{prerequisite.ID}}) {
			return fmt.Errorf("%w: applicability debt cannot carry operation authority", common.ErrConflict)
		}
		for _, fact := range aggregate.Facts.Evidence.Accepted {
			if string(fact.ID) != prerequisite.SubjectRef || fact.ApplicabilityDependencies == nil {
				continue
			}
			generations := []string{"", aggregate.Reconciliation.RequestHash}
			for _, history := range aggregate.Reconciliation.History {
				generations = append(generations, history.RequestHash)
			}
			for _, generation := range generations {
				id := runtimeApplicabilityPrerequisiteID(fact, aggregate.Decision.AuthoritySnapshot.EvidenceRevision, generation)
				expected := runtimecontract.RuntimePrerequisite{ID: id, Kind: runtimecontract.RuntimeEvidenceApplicabilityPrerequisiteV1, Scope: runtimecontract.RuntimePrerequisiteScopeGlobal, OwnerModuleID: orchestratorcommon.ModuleID, SubjectRef: string(fact.ID), Reason: "observe original owner dependencies before current proof consumption"}
				if runtimecontract.RuntimeRawEqual(prerequisite, expected) {
					return nil
				}
			}
		}
		return fmt.Errorf("%w: applicability debt has no exact original source/fence", common.ErrConflict)
	}
	return nil
}

// The owner-private transaction retains the observation batch (interning
// CurrentDependencies into the append-only dependency pool) in one CAS and
// invalidates only the affected CWIs' existing credit. It cannot manufacture
// another receipt, erase effect/unknown/budget responsibility, or reopen a
// delivered terminal.
func (c *authorityComponent) recordEvidenceApplicability(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, observations []runtimecontract.RuntimeEvidenceApplicabilityEventObservation) (RuntimeAggregate, error) {
	if len(observations) == 0 {
		return RuntimeAggregate{}, fmt.Errorf("%w: applicability observation batch cannot be empty", common.ErrInvalidArgument)
	}
	seenReq := make(map[string]struct{}, len(observations))
	seenSource := make(map[common.EvidenceRecordID]struct{}, len(observations))
	for _, observation := range observations {
		if _, dup := seenReq[observation.Request.RequestID]; dup {
			return RuntimeAggregate{}, fmt.Errorf("%w: applicability batch repeats RequestID %q", common.ErrInvalidArgument, observation.Request.RequestID)
		}
		if _, dup := seenSource[observation.Request.SourceEvidenceID]; dup {
			return RuntimeAggregate{}, fmt.Errorf("%w: applicability batch repeats SourceEvidenceID %q", common.ErrInvalidArgument, observation.Request.SourceEvidenceID)
		}
		seenReq[observation.Request.RequestID] = struct{}{}
		seenSource[observation.Request.SourceEvidenceID] = struct{}{}
	}
	aggregate, err := c.load(ctx, workspaceID, runID)
	if err != nil {
		return RuntimeAggregate{}, err
	}

	existingByReqID := make(map[string]runtimecontract.RuntimeEvidenceApplicabilityObservation, len(aggregate.Facts.EvidenceApplicabilityObservations))
	for _, existing := range aggregate.Facts.EvidenceApplicabilityObservations {
		existingByReqID[existing.Request.RequestID] = existing
	}
	matchedCount := 0
	for _, observation := range observations {
		if existing, ok := existingByReqID[observation.Request.RequestID]; ok {
			existingDeps, resolveErr := runtimecontract.ResolveRuntimeEvidenceApplicabilityDependencies(aggregate.Facts.EvidenceApplicabilityDependencyPool, existing)
			if resolveErr != nil ||
				existing.Request != observation.Request ||
				existing.RecordedAtStateRevision != observation.RecordedAtStateRevision ||
				existing.Missing != observation.Missing ||
				!runtimecontract.RuntimeRawEqual(existingDeps, observation.CurrentDependencies) {
				return RuntimeAggregate{}, fmt.Errorf("%w: duplicate applicability result changed body", common.ErrConflict)
			}
			matchedCount++
		}
	}
	if matchedCount == len(observations) {
		return aggregate, nil
	}
	if matchedCount > 0 {
		return RuntimeAggregate{}, fmt.Errorf("%w: partial duplicate applicability batch", common.ErrConflict)
	}
	if aggregate.Termination != nil || aggregate.TerminalMaterialSeal != nil || isTerminalConvergenceState(aggregate.Decision.State) || aggregate.ActiveDispatch != nil ||
		runtimeApplicabilityHasUnsettledProvider(aggregate) {
		return RuntimeAggregate{}, fmt.Errorf("%w: applicability observation has stale authority window", common.ErrConflict)
	}
	if len(aggregate.Facts.EvidenceApplicabilityObservations)+len(observations) > runtimecontract.RuntimeEvidenceApplicabilityObservationLimit {
		return RuntimeAggregate{}, fmt.Errorf("%w: applicability observation ledger exhausted", common.ErrConflict)
	}
	beforeObs := runtimecontract.CloneRuntimeEvidenceApplicabilityObservations(aggregate.Facts.EvidenceApplicabilityObservations)
	expectedRevision := aggregate.StateRevision
	previousTransaction := aggregate.Decision.AuthorityTransaction()
	persistedBatch := make([]runtimecontract.RuntimeEvidenceApplicabilityObservation, 0, len(observations))
	for _, observation := range observations {
		if observation.Request.IssuedAtStateRevision != expectedRevision || observation.Request.EvidenceRevision != aggregate.Facts.EvidenceRevision {
			return RuntimeAggregate{}, fmt.Errorf("%w: applicability observation has stale authority window", common.ErrConflict)
		}
		// The complete owner gate above admitted this unchanged image. Reuse its
		// private continuation; independent callers still enter the public gate.
		expected, reqErr := compileRuntimeEvidenceApplicabilityRequest(aggregate, observation.Request.SourceEvidenceID)
		if reqErr != nil || !runtimecontract.RuntimeRawEqual(expected, observation.Request) {
			return RuntimeAggregate{}, fmt.Errorf("%w: applicability request does not match original source: %v", common.ErrConflict, reqErr)
		}
		persistedObs, appendErr := runtimecontract.AppendRuntimeEvidenceApplicabilityObservation(&aggregate.Facts, observation)
		if appendErr != nil {
			return RuntimeAggregate{}, appendErr
		}
		if validateErr := runtimecontract.ValidateRuntimeEvidenceApplicabilityObservationSource(persistedObs, aggregate.Facts, aggregate.OperationReceipts); validateErr != nil {
			return RuntimeAggregate{}, validateErr
		}
		persistedBatch = append(persistedBatch, persistedObs)
	}
	allHistorical := true
	anyHistorical := false
	persistedFacts := make([]runtimecontract.EvidenceFact, len(persistedBatch))
	for i, persistedObs := range persistedBatch {
		isHist := persistedObs.Request.PurposeRef == runtimecontract.RuntimeHistoricalEffectProofV1
		allHistorical = allHistorical && isHist
		anyHistorical = anyHistorical || isHist
		for _, value := range aggregate.Facts.Evidence.Accepted {
			if value.ID == persistedObs.Request.SourceEvidenceID {
				persistedFacts[i] = value
				break
			}
		}
		if runtimecontract.RuntimeEvidenceIsHistoricalEffect(persistedFacts[i]) != isHist {
			return RuntimeAggregate{}, fmt.Errorf("%w: applicability historical flag mismatch", common.ErrConflict)
		}
	}
	if anyHistorical && !allHistorical {
		return RuntimeAggregate{}, fmt.Errorf("%w: applicability batch cannot mix historical and ordinary observations", common.ErrConflict)
	}
	if allHistorical {
		// Audit-only facts must not re-run focus advancement or decision sealing:
		// even an otherwise equivalent reduction increments the action attempt,
		// which would strand an ordinary request on its original transaction.
		aggregate.StateRevision++
		if err := c.transitions.Commit(ctx, aggregate, expectedRevision); err != nil {
			return RuntimeAggregate{}, err
		}
		return aggregate, nil
	}
	if changeReq, changed := firstSemanticChangingApplicabilityRequest(beforeObs, aggregate.Facts.EvidenceApplicabilityDependencyPool, persistedBatch); changed {
		retireUnsealedCandidateForApplicability(&aggregate, previousTransaction, changeReq)
	}
	var triggers []runtimeCWIReopenTrigger
	seenTrigger := make(map[string]struct{})
	for i, persistedObs := range persistedBatch {
		fact := persistedFacts[i]
		if runtimecontract.RuntimeEvidenceHasStaleApplicability(fact, aggregate.Facts.EvidenceApplicabilityDependencyPool, aggregate.Facts.EvidenceApplicabilityObservations, aggregate.Facts.EvidenceRevision) {
			for _, coverageID := range fact.CoverageWorkItemIDs {
				key := string(coverageID) + "\x00" + persistedObs.Request.RequestID
				if _, ok := seenTrigger[key]; ok {
					continue
				}
				seenTrigger[key] = struct{}{}
				triggers = append(triggers, runtimeCWIReopenTrigger{CoverageWorkItemID: coverageID, TriggerRef: persistedObs.Request.RequestID, Reason: "owner dependency observation no longer matches original evidence applicability"})
			}
		}
	}
	if len(triggers) > 0 {
		if _, err := applyRuntimeCWIReopen(&aggregate, triggers); err != nil {
			return RuntimeAggregate{}, err
		}
		if _, err := supersedeActiveReconciliationForCurrentContract(&aggregate); err != nil {
			return RuntimeAggregate{}, err
		}
		if err := retireSemanticPlanningForCurrentReopenedCWIs(&aggregate); err != nil {
			return RuntimeAggregate{}, err
		}
		if changed, err := suspendRuntimeSuccessorForStalePredecessor(&aggregate); err != nil {
			return RuntimeAggregate{}, err
		} else if changed && aggregate.Facts.Failure == nil {
			if err := prepareSemanticPlanningForAdvancedFocus(&aggregate); err != nil {
				return RuntimeAggregate{}, err
			}
		}
	}
	// Assessment advances the evidence revision, so its settled CWI remains
	// fenced until fresh reads are complete. The matching observation must use
	// the ordinary SM-2 advancement path before reducing a focus-level complete;
	// otherwise a remaining CWI could be mistaken for whole-Run completion.
	if len(aggregate.Facts.Prerequisites.Pending) == 0 {
		if advanceErr := advanceRuntimeCWIFocusWithSemanticPlanning(&aggregate); advanceErr != nil {
			return RuntimeAggregate{}, advanceErr
		}
	}
	facts, decision, err := reduceRuntimeAggregateWithDirective(aggregate, aggregate.Facts, &aggregate.Decision.AuthoritySnapshot)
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

// Submission responsibility must first take the original document/unknown
// settlement lane. A read-only observation cannot clear reserved allocations.
func runtimeApplicabilityHasUnsettledProvider(aggregate RuntimeAggregate) bool {
	for _, session := range aggregate.CandidateRequestSessions {
		if session.ProviderSubmitted && session.State != runtimecontract.RuntimeCandidateRequestSessionDocumentComplete && session.State != runtimecontract.RuntimeCandidateRequestSessionTerminal {
			return true
		}
	}
	return false
}

func retireUnsealedCandidateForApplicability(aggregate *RuntimeAggregate, transaction runtimecontract.AuthorityTransaction, request runtimecontract.RuntimeEvidenceApplicabilityRequest) {
	boundSessions := make(map[string]bool)
	for index := range aggregate.CandidateAttempts {
		attempt := &aggregate.CandidateAttempts[index]
		boundSessions[attempt.LogicalRequestID] = true
		if attempt.Transaction != transaction || attempt.State != runtimecontract.RuntimeCandidateAttemptStatePending {
			continue
		}
		attempt.State = runtimecontract.RuntimeCandidateAttemptStateInvalidated
		attempt.Proposal, attempt.Conformances, attempt.Feasibilities = nil, nil, nil
		originalRequest := request
		attempt.ApplicabilityInvalidationRequest = &originalRequest
	}
	for index := range aggregate.CandidateRequestSessions {
		session := &aggregate.CandidateRequestSessions[index]
		if session.Transaction != transaction || session.State == runtimecontract.RuntimeCandidateRequestSessionTerminal || boundSessions[session.LogicalRequestID] {
			continue
		}
		// Completed sessions already bound to attempts stay byte-for-byte original.
		// Unadmitted documents and unsent requests cannot enter a new attempt.
		session.State = runtimecontract.RuntimeCandidateRequestSessionTerminal
		session.ProviderSubmitted = false
		session.LastDocumentFraming = nil
		session.TransportRetryDueAt = ""
		session.LastOutcome = runtimecontract.RuntimeCandidateRequestOutcome{Class: runtimecontract.RuntimeCandidateRequestOutcomePrerequisiteStale, Code: "evidence_applicability_changed", Signature: request.RequestID}
	}
}
