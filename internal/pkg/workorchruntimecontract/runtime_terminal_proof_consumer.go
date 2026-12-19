package workorchruntimecontract

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/muidea/workorch/internal/pkg/common"
)

func runtimeTerminalReceiptSourceValid(scope, id string) bool {
	switch scope {
	case "goal", "goalCoverage", "dodItem", "acceptanceDimension", "deliverable":
	default:
		return false
	}
	return id != "" && id != "*" && strings.TrimSpace(id) == id && len(id) <= 512 && !strings.ContainsFunc(id, unicode.IsControl)
}

// ValidateRuntimeTerminalProofDeclarationSources rejects unsupported selectors
// before any execution. The selector is a source identity, never a wildcard,
// provider-proposed CWI or best-effort match in a later projection.
func ValidateRuntimeTerminalProofDeclarationSources(items []RuntimeCoverageItem, profiles []RuntimeProfileContract) error {
	for _, profile := range profiles {
		for _, requirement := range profile.EvidenceRequirements {
			for _, rule := range requirement.LineageAssertions {
				if rule.Kind != RuntimeLineageTerminalOwnerReceipt && rule.Kind != RuntimeLineageTerminalResultIndex && rule.Kind != RuntimeLineageTerminalOwnerSnapshot {
					continue
				}
				if err := rule.Validate(); err != nil {
					return err
				}
				matches := 0
				for _, item := range items {
					if (rule.Kind == RuntimeLineageTerminalResultIndex && item.SourceScope == "dodItem") || ((rule.Kind == RuntimeLineageTerminalOwnerReceipt || rule.Kind == RuntimeLineageTerminalOwnerSnapshot) && item.SourceScope == rule.ReceiptSourceScope && item.SourceID == rule.ReceiptSourceID) {
						if item.ID == "" || item.SourceID == "" || strings.TrimSpace(item.TargetText) == "" {
							return fmt.Errorf("terminal proof declaration requires complete original source preimage")
						}
						matches++
					}
				}
				if matches == 0 || (rule.Kind != RuntimeLineageTerminalResultIndex && matches != 1) {
					return fmt.Errorf("terminal proof declaration has missing or ambiguous original source")
				}
				if rule.Kind == RuntimeLineageTerminalOwnerSnapshot {
					count := 0
					for _, item := range items {
						if item.SourceScope == rule.ValidationSourceScope && item.SourceID == rule.ValidationSourceID && item.TargetText != "" {
							count++
						}
					}
					if count != 1 {
						return fmt.Errorf("terminal snapshot requires unique original validation source")
					}
				}
			}
		}
	}
	return nil
}

func runtimeLineageSourcesFromRecord(source RuntimeStateRecord) RuntimeLineageAssertionSources {
	return RuntimeLineageAssertionSources{
		Definition: source.Definition, Facts: source.Facts, Work: source.ImplementationWork,
		Semantic: source.SemanticPlanning, Active: source.ActiveDispatch, Completed: source.CompletedDispatches,
		Receipts: source.OperationReceipts, Governance: source.OperationGovernanceBindings,
		Budget: source.ExecutionBudget, EvidenceSequence: source.EvidenceSequence,
		Resolutions: source.GovernanceResolutions, Attempts: source.CandidateAttempts,
		Sessions: source.CandidateRequestSessions, ProcessedEventIDs: source.ProcessedEventIDs,
		ProofLineage: source.CoverageProofLineage, Confirmations: source.RepairSurfaceConfirmations,
		Reconciliation: source.Reconciliation,
	}
}

// ValidateRuntimeTerminalProofMaterial checks only completed-outcome material obligations.
// Failed/cancelled/superseded outcomes must still be delivered faithfully, not upgraded
// or trapped waiting for a success proof. No acceptance credit or terminal is rewritten.
// The caller must independently validate/generate the immutable material and source.
func ValidateRuntimeTerminalProofMaterial(source RuntimeStateRecord, material RuntimeTerminalResultMaterial) error {
	return validateRuntimeTerminalProofMaterialInSession(source, material, &runtimeHistoricalPreimageSession{semantic: newRuntimeSemanticValidationSession()})
}

func validateRuntimeTerminalProofMaterialInSession(source RuntimeStateRecord, material RuntimeTerminalResultMaterial, session *runtimeHistoricalPreimageSession) error {
	if session == nil {
		session = &runtimeHistoricalPreimageSession{semantic: newRuntimeSemanticValidationSession()}
	}
	bindings, err := RuntimeDeliveryLineageBindingsFromState(source)
	if err != nil {
		return err
	}
	required := false
	for _, binding := range bindings {
		for _, assertion := range binding.Assertions {
			required = required || assertion.Rule.Kind != RuntimeLineageDeliveryAcknowledgements
		}
	}
	if !required {
		return nil
	}
	if material.RuntimeCloseout == nil {
		return fmt.Errorf("terminal proof requires original structured material")
	}
	outcome, terminal, err := DeriveRuntimeTerminalOutcome(source.Decision, source.Termination)
	if err != nil || !terminal || material.RuntimeCloseout.TerminalOutcome != outcome || material.WorkspaceID != source.Facts.WorkspaceID || material.RunID != source.Facts.RunID || material.RuntimeCloseout.DefinitionRevision != source.Facts.DefinitionRevision {
		return fmt.Errorf("terminal proof material differs from original terminal identity")
	}
	if err := material.ValidateRaw(); err != nil {
		return err
	}
	if material.RuntimeCloseout.TerminalOutcome.Kind != TerminalOutcomeKindCompleted {
		return nil
	}
	var snapshotSources []RuntimeTerminalSnapshotSource
	var snapshotSourcesLoaded bool
	for _, binding := range bindings {
		for _, assertion := range binding.Assertions {
			if err := runtimeTerminalMaterialAssertionInSession(source, material, assertion.Rule, session, &snapshotSources, &snapshotSourcesLoaded); err != nil {
				return fmt.Errorf("terminal proof %q CWI %q: %w", assertion.Rule.Ref, binding.CoverageWorkItemID, err)
			}
		}
	}
	return nil
}

func runtimeTerminalMaterialAssertion(source RuntimeStateRecord, material RuntimeTerminalResultMaterial, rule RuntimeLineageAssertionRule) error {
	var snapshotSources []RuntimeTerminalSnapshotSource
	var snapshotSourcesLoaded bool
	return runtimeTerminalMaterialAssertionInSession(source, material, rule, &runtimeHistoricalPreimageSession{semantic: newRuntimeSemanticValidationSession()}, &snapshotSources, &snapshotSourcesLoaded)
}

func runtimeTerminalMaterialAssertionInSession(source RuntimeStateRecord, material RuntimeTerminalResultMaterial, rule RuntimeLineageAssertionRule, session *runtimeHistoricalPreimageSession, snapshotSources *[]RuntimeTerminalSnapshotSource, snapshotSourcesLoaded *bool) error {
	if session == nil {
		session = &runtimeHistoricalPreimageSession{semantic: newRuntimeSemanticValidationSession()}
	}
	switch rule.Kind {
	case RuntimeLineageDeliveryAcknowledgements:
		// ACK is consumed separately after actual ordered owner delivery.
		return nil
	case RuntimeLineageTerminalResultIndex:
		return runtimeTerminalResultIndex(source, material)
	case RuntimeLineageTerminalOwnerSnapshot:
		var expected []RuntimeTerminalSnapshotSource
		if snapshotSources != nil && snapshotSourcesLoaded != nil && *snapshotSourcesLoaded {
			expected = *snapshotSources
		} else {
			var err error
			expected, err = compileRuntimeTerminalSnapshotSourcesInSession(source, session)
			if err != nil {
				return err
			}
			if snapshotSources != nil && snapshotSourcesLoaded != nil {
				*snapshotSources = expected
				*snapshotSourcesLoaded = true
			}
		}
		matchedSources := 0
		for _, candidate := range expected {
			if candidate.Assertion.Rule != rule {
				continue
			}
			count := 0
			for _, proof := range material.RuntimeCloseout.TerminalSnapshotProofs {
				if candidate == proof.Source {
					if proof.ValidateRaw() != nil {
						return fmt.Errorf("invalid original owner snapshot proof")
					}
					count++
				}
			}
			if count != 1 {
				return fmt.Errorf("missing or ambiguous original owner snapshot proof")
			}
			matchedSources++
		}
		if matchedSources == 0 {
			return fmt.Errorf("missing or ambiguous original owner snapshot proof")
		}
		return nil
	case RuntimeLineageTerminalOwnerReceipt:
		var id common.CoverageWorkItemID
		matches := 0
		for _, item := range source.Facts.DefinitionSeed.CoverageItems {
			if item.SourceScope == rule.ReceiptSourceScope && item.SourceID == rule.ReceiptSourceID {
				id, matches = item.ID, matches+1
			}
		}
		if matches != 1 {
			return fmt.Errorf("terminal receipt selector requires unique original source")
		}
		refs, err := runtimeTerminalAcceptedRefs(material, id)
		if err != nil {
			return err
		}
		sources := runtimeLineageSourcesFromRecord(source)
		if !runtimeCanonicalLineageCutoff(source.Facts.EvidenceRevision) || ValidateRuntimeEvidenceLedgerSequence(source.EvidenceSequence, source.Facts, source.ActiveDispatch, source.CompletedDispatches, source.GovernanceResolutions) != nil || runtimeValidateLineageOperationsInSession(sources, session) != nil {
			return fmt.Errorf("terminal receipt requires original operation/evidence chronology")
		}
		for _, dispatch := range source.CompletedDispatches {
			if dispatch.State != RuntimeDispatchStateCommitted || dispatch.ImplementationWorkCommitment != nil {
				continue
			}
			for _, operation := range runtimeCandidateAdmissionOperations(dispatch.Candidate) {
				if rule.ReceiptChoiceContractRef == "" && operation.Kind != rule.OperationKind {
					continue
				}
				contract, found := RuntimeOperationContractForKind(operation.Kind)
				if !found {
					continue
				}
				variantID := ""
				if len(contract.Variants) != 0 {
					variant, err := MatchRuntimeOperationVariant(operation, contract)
					if err != nil {
						continue
					}
					variantID = variant.ID
				}
				fact, receipt, valid := runtimeLineageOperationFact(dispatch, operation, sources, true)
				if !runtimeTerminalReceiptOperationMatches(rule, operation.Kind, variantID) || !valid || receipt.ObservedEffectScope != rule.RequiredEffectScope || !slices.Contains(refs, string(fact.ID)) || !slices.Contains(fact.CoverageWorkItemIDs, id) || EvidenceRevisionAfter(fact.Revision, source.Facts.EvidenceRevision) {
					continue
				}
				for _, binding := range dispatch.CoverageBindings {
					if binding.CoverageWorkItemID == id && slices.Contains(operation.BindingRefs, binding.ID) && slices.Contains(fact.BindingRefs, binding.ID) && slices.Contains(material.EvidenceRefs, string(fact.ID)) && slices.Contains(material.EvidenceRefs, fact.SourceRef) {
						return nil
					}
				}
			}
		}
		if freshRef, ok := runtimeCarryoverTerminalOwnerReceiptValid(source, id, rule); ok &&
			slices.Contains(refs, freshRef) && slices.Contains(material.EvidenceRefs, freshRef) {
			return nil
		}
		return fmt.Errorf("original accepted owner receipt is absent from selected terminal requirement")
	default:
		return fmt.Errorf("unsupported terminal material consumer")
	}
}

func runtimeCarryoverTerminalOwnerReceiptValid(source RuntimeStateRecord, id common.CoverageWorkItemID, rule RuntimeLineageAssertionRule) (string, bool) {
	var coverage RuntimeCoverageItemFact
	matches := 0
	for _, row := range source.Facts.Coverage {
		if row.ID == id {
			coverage, matches = row, matches+1
		}
	}
	if matches != 1 ||
		coverage.State != RuntimeCoverageItemStateSatisfied ||
		coverage.CWIConvergenceState != RuntimeCWIConvergenceStateSettled ||
		coverage.PredecessorCarryover == nil ||
		!coverage.PredecessorCarryover.Active ||
		coverage.PredecessorCarryover.OwnerReceiptProof == nil {
		return "", false
	}
	binding, found := runtimeTerminalCurrentCoverageBinding(source.Facts, coverage)
	if !found || validateRuntimeTerminalPredecessorCarryoverCoverage(source, coverage, binding) != nil ||
		len(coverage.PredecessorCarryover.ExpectedFileDigests) == 0 {
		return "", false
	}
	proof := coverage.PredecessorCarryover.OwnerReceiptProof.Normalized()
	if proof.Validate() != nil || proof.OriginRunID != coverage.PredecessorCarryover.OriginRunID ||
		!runtimeCarryoverOwnerReceiptMatchesRule(proof, rule) {
		return "", false
	}
	freshRef := strings.TrimSpace(coverage.PredecessorCarryover.FreshObservationRef)
	if freshRef == "" {
		return "", false
	}
	return freshRef, true
}

// ValidateRuntimeTerminalReceiptSources checks that every declared
// terminal_owner_operation_receipt rule can resolve a unique accepted owner
// receipt from either the current Run's committed dispatches or a verified
// active predecessor carryover carrying OwnerReceiptProof.
func ValidateRuntimeTerminalReceiptSources(source RuntimeStateRecord) error {
	outcome, terminal, err := DeriveRuntimeTerminalOutcome(source.Decision, source.Termination)
	if err != nil {
		return err
	}
	if !terminal || outcome.Kind != TerminalOutcomeKindCompleted {
		return nil
	}
	bindings, err := RuntimeDeliveryLineageBindingsFromState(source)
	if err != nil {
		return err
	}
	sources := runtimeLineageSourcesFromRecord(source)
	for _, binding := range bindings {
		for _, assertion := range binding.Assertions {
			rule := assertion.Rule
			if rule.Kind != RuntimeLineageTerminalOwnerReceipt {
				continue
			}
			var id common.CoverageWorkItemID
			matches := 0
			for _, item := range source.Facts.DefinitionSeed.CoverageItems {
				if item.SourceScope == rule.ReceiptSourceScope && item.SourceID == rule.ReceiptSourceID {
					id, matches = item.ID, matches+1
				}
			}
			if matches != 1 {
				return fmt.Errorf("terminal receipt %q requires unique original source", rule.Ref)
			}
			satisfied := false
			for _, dispatch := range source.CompletedDispatches {
				if dispatch.State != RuntimeDispatchStateCommitted || dispatch.ImplementationWorkCommitment != nil {
					continue
				}
				for _, operation := range runtimeCandidateAdmissionOperations(dispatch.Candidate) {
					if rule.ReceiptChoiceContractRef == "" && operation.Kind != rule.OperationKind {
						continue
					}
					contract, found := RuntimeOperationContractForKind(operation.Kind)
					if !found {
						continue
					}
					variantID := ""
					if len(contract.Variants) != 0 {
						variant, err := MatchRuntimeOperationVariant(operation, contract)
						if err != nil {
							continue
						}
						variantID = variant.ID
					}
					fact, receipt, valid := runtimeLineageOperationFact(dispatch, operation, sources, true)
					if !runtimeTerminalReceiptOperationMatches(rule, operation.Kind, variantID) || !valid ||
						receipt.ObservedEffectScope != rule.RequiredEffectScope ||
						!slices.Contains(fact.CoverageWorkItemIDs, id) ||
						EvidenceRevisionAfter(fact.Revision, source.Facts.EvidenceRevision) {
						continue
					}
					for _, dispatchBinding := range dispatch.CoverageBindings {
						if dispatchBinding.CoverageWorkItemID == id && slices.Contains(operation.BindingRefs, dispatchBinding.ID) && slices.Contains(fact.BindingRefs, dispatchBinding.ID) {
							satisfied = true
							break
						}
					}
					if satisfied {
						break
					}
				}
				if satisfied {
					break
				}
			}
			if !satisfied {
				if _, ok := runtimeCarryoverTerminalOwnerReceiptValid(source, id, rule); ok {
					satisfied = true
				}
			}
			if !satisfied {
				return fmt.Errorf("terminal receipt %q CWI %q lacks accepted current or verified carryover owner receipt", rule.Ref, binding.CoverageWorkItemID)
			}
		}
	}
	return nil
}

func runtimeTerminalAcceptedRefs(material RuntimeTerminalResultMaterial, id common.CoverageWorkItemID) ([]string, error) {
	var refs []string
	matches := 0
	for _, outcome := range material.RuntimeCloseout.RequirementOutcomes {
		if outcome.CoverageWorkItemID != id {
			continue
		}
		matches++
		if outcome.CoverageState != RuntimeRequirementCovered || outcome.AssessmentState != RuntimeRequirementSatisfied || len(outcome.AcceptedEvidenceRefs) == 0 {
			return nil, fmt.Errorf("terminal requirement has no current accepted proof")
		}
		refs = outcome.AcceptedEvidenceRefs
	}
	if matches != 1 {
		return nil, fmt.Errorf("terminal requirement index is missing or ambiguous")
	}
	return refs, nil
}

// runtimeTerminalResultIndex independently checks complete original DoD/source
// inventory against formal per-item refs, current proof and the top-level index.
// It does not assert owner-currentness of the historical dependency snapshots.
func runtimeTerminalResultIndex(source RuntimeStateRecord, material RuntimeTerminalResultMaterial) error {
	count := 0
	for _, item := range source.Facts.DefinitionSeed.CoverageItems {
		if item.SourceScope != "dodItem" {
			continue
		}
		count++
		refs, err := runtimeTerminalAcceptedRefs(material, item.ID)
		if err != nil {
			return err
		}
		var coverage RuntimeCoverageItemFact
		matches := 0
		for _, candidate := range source.Facts.Coverage {
			if candidate.ID == item.ID && candidate.SourceScope == item.SourceScope && candidate.SourceID == item.SourceID && candidate.TargetText == item.TargetText {
				coverage, matches = candidate, matches+1
			}
		}
		binding, found := runtimeTerminalCurrentCoverageBinding(source.Facts, coverage)
		if matches != 1 || !found {
			return fmt.Errorf("Result index requires original current DoD binding")
		}
		carryoverActive := coverage.State == RuntimeCoverageItemStateSatisfied &&
			coverage.CWIConvergenceState == RuntimeCWIConvergenceStateSettled &&
			coverage.PredecessorCarryover != nil &&
			coverage.PredecessorCarryover.Active
		if carryoverActive {
			if err := validateRuntimeTerminalPredecessorCarryoverCoverage(source, coverage, binding); err != nil {
				return fmt.Errorf("Result index invalid carryover proof: %w", err)
			}
		}
		carryoverFreshRef := ""
		if carryoverActive {
			carryoverFreshRef = strings.TrimSpace(coverage.PredecessorCarryover.FreshObservationRef)
		}
		for _, ref := range refs {
			if !slices.Contains(material.EvidenceRefs, ref) || !slices.Contains(material.RuntimeCloseout.AcceptedEvidenceRefs, ref) {
				return fmt.Errorf("Result item evidence is absent from the formal index")
			}
			if carryoverActive && ref != "" && ref == carryoverFreshRef {
				continue
			}
			facts := 0
			for _, fact := range source.Facts.Evidence.Accepted {
				if string(fact.ID) == ref && runtimeTerminalEvidenceMatchesCoverageProof(source, fact, coverage, binding) {
					facts++
				}
			}
			if facts != 1 {
				return fmt.Errorf("Result item reference does not resolve to unique current accepted proof")
			}
		}
		note := item.SourceScope + "/" + item.SourceID
		if !runtimeTerminalAssessmentIndexRow(material.DoDAssessment.Items, note, item.TargetText, refs) || !runtimeTerminalAssessmentIndexRow(material.SummaryDetail.DoDItems, note, item.TargetText, refs) {
			return fmt.Errorf("formal Result DoD item omits original text or evidence refs")
		}
		for _, check := range item.SourceObligationChecks {
			note := runtimeTerminalSourceObligationNote(source.Facts.DefinitionSeed.SourceObligations, check)
			var sourceRefs []string
			matches := 0
			for _, outcome := range material.RuntimeCloseout.RequirementOutcomes {
				if outcome.CoverageWorkItemID != item.ID {
					continue
				}
				for _, value := range outcome.SourceObligations {
					if reflect.DeepEqual(value.Check, check) && value.CoverageState == RuntimeRequirementCovered && value.AssessmentState == RuntimeRequirementSatisfied {
						sourceRefs, matches = value.AcceptedEvidenceRefs, matches+1
					}
				}
			}
			if matches != 1 || len(sourceRefs) == 0 || !runtimeTerminalAssessmentIndexRow(material.DoDAssessment.Items, note, check.Criterion, sourceRefs) || !runtimeTerminalAssessmentIndexRow(material.SummaryDetail.DoDItems, note, check.Criterion, sourceRefs) {
				return fmt.Errorf("formal Result omits original source obligation index")
			}
			for _, ref := range sourceRefs {
				if !slices.Contains(refs, ref) {
					return fmt.Errorf("source obligation evidence escapes original DoD proof")
				}
			}
		}
	}
	if count == 0 {
		return fmt.Errorf("Result index consumer requires complete original DoD inventory")
	}
	return nil
}

func runtimeTerminalAssessmentIndexRow(rows []DoDAssessmentItem, note, text string, refs []string) bool {
	matches := 0
	for _, row := range rows {
		if row.SourceNote == note {
			if row.Item != text || row.State != string(RuntimeRequirementSatisfied) || !slices.Equal(row.EvidenceRefs, refs) {
				return false
			}
			matches++
		}
	}
	return matches == 1
}
