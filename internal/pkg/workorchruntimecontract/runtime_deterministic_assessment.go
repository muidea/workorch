package workorchruntimecontract

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

const RuntimeDeterministicAssessmentRuleOwnerProofSatisfied = "owner_proof_satisfied"

// RuntimeCompiledAssessmentAttempt records code origin, optional
// reopen/settlement provenance, and pre-seal manifest lineage for a
// deterministic assessment compiled when owner-confirmed evidence and required
// owner facts satisfy every proof without calling an LLM provider.
type RuntimeCompiledAssessmentAttempt struct {
	Rule                string
	ManifestHash        string
	CandidateHash       string
	FocusID             string
	CoverageWorkItemID  common.CoverageWorkItemID
	ReopenTriggerRef    string
	PriorSettlementRef  string
	AcceptedEvidenceIDs []common.EvidenceRecordID
	CandidateManifest   *RuntimeCandidateContractManifest
}

func (c RuntimeCompiledAssessmentAttempt) Normalized() RuntimeCompiledAssessmentAttempt {
	c.Rule = strings.TrimSpace(c.Rule)
	c.ManifestHash = strings.TrimSpace(c.ManifestHash)
	c.CandidateHash = strings.TrimSpace(c.CandidateHash)
	c.FocusID = strings.TrimSpace(c.FocusID)
	c.CoverageWorkItemID = common.CoverageWorkItemID(strings.TrimSpace(string(c.CoverageWorkItemID)))
	c.ReopenTriggerRef = strings.TrimSpace(c.ReopenTriggerRef)
	c.PriorSettlementRef = strings.TrimSpace(c.PriorSettlementRef)
	c.AcceptedEvidenceIDs = normalizeEvidenceRecordIDs(c.AcceptedEvidenceIDs)
	if c.CandidateManifest != nil {
		manifest := c.CandidateManifest.Normalized()
		c.CandidateManifest = &manifest
	}
	return c
}

func (c RuntimeCompiledAssessmentAttempt) Clone() RuntimeCompiledAssessmentAttempt {
	c = c.Normalized()
	c.AcceptedEvidenceIDs = slices.Clone(c.AcceptedEvidenceIDs)
	return c
}

func (c RuntimeCompiledAssessmentAttempt) Validate() error {
	c = c.Normalized()
	if c.Rule != RuntimeDeterministicAssessmentRuleOwnerProofSatisfied {
		return fmt.Errorf("compiled assessment uses unsupported rule %q", c.Rule)
	}
	if c.ManifestHash == "" || c.CandidateHash == "" || c.FocusID == "" ||
		c.CoverageWorkItemID == "" || len(c.AcceptedEvidenceIDs) == 0 {
		return fmt.Errorf("compiled assessment requires manifest, candidate, focus, coverage and proof identities")
	}
	if (c.ReopenTriggerRef == "") != (c.PriorSettlementRef == "") {
		return fmt.Errorf("compiled assessment reopen trigger and prior settlement provenance must be both present or both empty")
	}
	if c.CandidateManifest == nil {
		return fmt.Errorf("compiled assessment requires sealed pre-seal candidate manifest")
	}
	if c.CandidateManifest.Revision != RuntimeCandidateContractManifestRevision ||
		c.CandidateManifest.Hash != c.ManifestHash ||
		StableRuntimeCandidateContractManifestHash(*c.CandidateManifest) != c.ManifestHash {
		return fmt.Errorf("compiled assessment manifest hash does not match sealed candidate manifest")
	}
	return nil
}

func normalizeEvidenceRecordIDs(values []common.EvidenceRecordID) []common.EvidenceRecordID {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[common.EvidenceRecordID]struct{}, len(values))
	ret := make([]common.EvidenceRecordID, 0, len(values))
	for _, raw := range values {
		id := common.EvidenceRecordID(strings.TrimSpace(string(raw)))
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ret = append(ret, id)
	}
	sort.Slice(ret, func(i, j int) bool { return string(ret[i]) < string(ret[j]) })
	return ret
}

// RuntimeFocusHasManagedValidationProof reports whether the focus carries at
// least one bound managed validation proof (with both a recipe and reviewed
// check attestations) and no unreviewed validation proof. Pure state_change or
// foci containing any unreviewed validation proof must not bypass independent
// LLM assessment.
func RuntimeFocusHasManagedValidationProof(focus CoverageFocus) bool {
	hasManagedValidation := false
	for _, binding := range focus.Normalized().CoverageEvidenceBindings {
		for _, proof := range binding.Proofs {
			if proof.EvidenceKind != EvidenceKindValidation {
				continue
			}
			if strings.TrimSpace(proof.ValidationRecipeID) == "" || len(proof.ValidationCheckAttestations) == 0 {
				return false
			}
			hasManagedValidation = true
		}
	}
	return hasManagedValidation
}

// CompileRuntimeDeterministicAssessmentCandidate deterministically constructs a
// satisfied need_assessment candidate ONLY when:
//  1. A single-CWI definition_proof focus (not owner-fact acquisition, not
//     historical-behavior handoff, not mid-repair/failure) holds its bound
//     CurrentBindingRef, carries a managed executable validation proof, and is
//     not already satisfied; and
//  2. CompileRuntimeAssessmentEvaluation independently proves that current
//     owner-confirmed evidence and required owner facts satisfy every proof in
//     full under the current pre-seal authority input.
//
// When the CWI is a reopened regression revalidation with both a recorded
// ReopenedByEvidenceRefs trigger and a prior settlement source (same-Run
// satisfied assessment or retired ordinary carryover), both provenance fields
// are recorded. Any active repair gap, repair directive, failure, missing
// proof, missing owner fact, or ambiguity returns false so the ordinary LLM
// need_assessment lane handles it.
func CompileRuntimeDeterministicAssessmentCandidate(
	facts RuntimeFacts,
	decision RuntimeDecision,
	manifest RuntimeCandidateContractManifest,
	authorityInput RuntimeAssessmentAuthorityInput,
	completed []RuntimeDispatchRecord,
	proofLineage []RuntimeCoverageProofLineage,
	lineageSources RuntimeLineageAssertionSources,
) (RuntimeCandidate, *RuntimeCompiledAssessmentAttempt, bool) {
	rawFacts := facts
	facts = facts.Normalized()
	decision.Focus = decision.Focus.Normalized()
	decision.RequiredOutput = decision.RequiredOutput.Normalized()
	manifest = manifest.Normalized()
	authorityInput = authorityInput.Normalized()
	if decision.State != ConvergenceStateNeedAssessment || manifest.State != ConvergenceStateNeedAssessment {
		return RuntimeCandidate{}, nil, false
	}
	if authorityInput.Purpose != RuntimeAssessmentPurposeDefinitionProof {
		return RuntimeCandidate{}, nil, false
	}
	if facts.Failure != nil || facts.RepairDirective != nil {
		return RuntimeCandidate{}, nil, false
	}
	focus := decision.Focus.Normalized()
	if len(focus.CoverageWorkItemIDs) != 1 || len(focus.CoverageEvidenceBindings) == 0 {
		return RuntimeCandidate{}, nil, false
	}
	if !RuntimeFocusHasManagedValidationProof(focus) {
		return RuntimeCandidate{}, nil, false
	}
	if facts.Repair.FocusID == focus.ID && facts.Repair.ActiveGap != nil {
		return RuntimeCandidate{}, nil, false
	}
	coverageID := focus.CoverageWorkItemIDs[0]
	var (
		row      RuntimeCoverageItemFact
		rowFound bool
	)
	for _, item := range facts.Coverage {
		if item.ID == coverageID {
			row = normalizeRuntimeCoverageItemFact(item)
			rowFound = true
			break
		}
	}
	if !rowFound || row.CurrentBindingRef == nil ||
		row.CWIConvergenceState != RuntimeCWIConvergenceStateBound ||
		row.State == RuntimeCoverageItemStateSatisfied ||
		row.HasHistoricalBehavior() {
		return RuntimeCandidate{}, nil, false
	}
	reopenTrigger := ""
	priorSettlementRef := ""
	if len(row.ReopenLineage) > 0 {
		candidateTrigger := strings.TrimSpace(row.ReopenLineage[len(row.ReopenLineage)-1].TriggerRef)
		if candidateTrigger != "" && slices.Contains(row.ReopenedByEvidenceRefs, candidateTrigger) {
			for i := len(facts.Assessments) - 1; i >= 0; i-- {
				fact := facts.Assessments[i]
				if fact.Disposition == AssessmentDispositionSatisfied && slices.Contains(fact.CoverageWorkItemIDs, coverageID) {
					priorSettlementRef = strings.TrimSpace(fact.ID)
					break
				}
			}
			if priorSettlementRef == "" && row.PredecessorCarryover != nil &&
				!row.PredecessorCarryover.Active && row.PredecessorCarryover.HistoricalAcceptance == nil &&
				strings.TrimSpace(string(row.PredecessorCarryover.OriginRunID)) != "" {
				priorSettlementRef = "carryover/" + strings.TrimSpace(string(row.PredecessorCarryover.OriginRunID))
			}
			if priorSettlementRef != "" {
				reopenTrigger = candidateTrigger
			}
		}
	}

	authorityCopy := authorityInput.Clone()
	placeholderAssessment := AssessmentCandidate{
		FocusID:             focus.ID,
		SliceID:             focus.SliceID,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{coverageID},
		Disposition:         AssessmentDispositionSatisfied,
		Summary:             "deterministic regression revalidation probe",
	}.Normalized()
	placeholderCandidate := RuntimeCandidate{
		Assessment: &placeholderAssessment,
	}
	prospectiveDispatch := RuntimeDispatchRecord{
		ID:                           "compiled-assessment-probe",
		WorkspaceID:                  facts.WorkspaceID,
		RunID:                        facts.RunID,
		Transaction:                  decision.AuthorityTransaction(),
		CandidateManifestHash:        manifest.Hash,
		CoverageBindings:             CloneCoverageEvidenceBindings(manifest.Bindings),
		AssessmentAuthorityInput:     &authorityCopy,
		AssessmentAuthorityInputHash: StableRuntimeAssessmentAuthorityInputHash(authorityCopy),
		Candidate:                    placeholderCandidate,
	}
	evaluation, err := CompileRuntimeAssessmentEvaluation(prospectiveDispatch, rawFacts, completed, proofLineage, lineageSources)
	if err != nil || evaluation.Adjudication.Disposition != AssessmentDispositionSatisfied ||
		len(evaluation.MissingOwnerFacts) != 0 || len(evaluation.Coverage) != 1 {
		return RuntimeCandidate{}, nil, false
	}
	covEval := evaluation.Coverage[0]
	if covEval.CoverageWorkItemID != coverageID || !covEval.ProofComplete ||
		len(covEval.EvidenceRefs) == 0 || len(evaluation.Adjudication.Proofs) == 0 {
		return RuntimeCandidate{}, nil, false
	}
	acceptedEvidenceIDs := make([]common.EvidenceRecordID, 0, len(evaluation.Adjudication.Proofs))
	for _, proof := range evaluation.Adjudication.Proofs {
		if proof.CoverageWorkItemID == coverageID && proof.EvidenceFactID != "" {
			acceptedEvidenceIDs = append(acceptedEvidenceIDs, proof.EvidenceFactID)
		}
	}
	acceptedEvidenceIDs = normalizeEvidenceRecordIDs(acceptedEvidenceIDs)
	if len(acceptedEvidenceIDs) == 0 {
		return RuntimeCandidate{}, nil, false
	}

	summary := "deterministic assessment satisfied on current owner proofs"
	if reopenTrigger != "" {
		summary = "deterministic regression revalidation satisfied on current owner proofs"
	}
	assessmentCandidate := AssessmentCandidate{
		FocusID:             focus.ID,
		SliceID:             focus.SliceID,
		CoverageWorkItemIDs: []common.CoverageWorkItemID{coverageID},
		Disposition:         AssessmentDispositionSatisfied,
		Items: []RuntimeAssessmentItemFact{{
			CoverageWorkItemID: coverageID,
			Satisfied:          true,
			EvidenceRefs:       append([]string(nil), covEval.EvidenceRefs...),
		}},
		Summary:      summary,
		EvidenceRefs: append([]string(nil), covEval.EvidenceRefs...),
	}.Normalized()
	candidate := RuntimeCandidate{
		Assessment: &assessmentCandidate,
	}
	if validateRuntimeCandidateAgainstNormalizedManifest(manifest, candidate) != nil {
		return RuntimeCandidate{}, nil, false
	}
	if candidate.ValidateWithActivation(decision, RuntimeActivationForFacts(facts)) != nil {
		return RuntimeCandidate{}, nil, false
	}
	manifestCopy := manifest.Clone()
	compiled := (&RuntimeCompiledAssessmentAttempt{
		Rule:                RuntimeDeterministicAssessmentRuleOwnerProofSatisfied,
		ManifestHash:        manifest.Hash,
		CandidateHash:       StableRuntimeCandidateHash(candidate),
		FocusID:             focus.ID,
		CoverageWorkItemID:  coverageID,
		ReopenTriggerRef:    reopenTrigger,
		PriorSettlementRef:  priorSettlementRef,
		AcceptedEvidenceIDs: acceptedEvidenceIDs,
		CandidateManifest:   &manifestCopy,
	}).Clone()
	return candidate, &compiled, true
}

// ValidateRuntimeCompiledAssessmentAttempt verifies that an accepted or pending
// compiled-assessment attempt matches its raw-canonical manifest, deterministic
// regression-revalidation provenance, and sealed dispatch candidate.
func ValidateRuntimeCompiledAssessmentAttempt(attempt RuntimeCandidateAttemptRecord, dispatch RuntimeDispatchRecord) error {
	attempt = attempt.Normalized()
	if attempt.CompiledAssessment == nil {
		return fmt.Errorf("compiled assessment attempt is missing metadata")
	}
	if attempt.CompiledValidation != nil {
		return fmt.Errorf("candidate attempt cannot carry both compiled validation and compiled assessment metadata")
	}
	if attempt.Attempt != 0 || attempt.LogicalRequestID != "" || attempt.Transaction.State != ConvergenceStateNeedAssessment {
		return fmt.Errorf("compiled assessment attempt requires attempt 0, empty request id, and need_assessment state")
	}
	compiled := attempt.CompiledAssessment.Normalized()
	if err := compiled.Validate(); err != nil {
		return err
	}
	if compiled.ManifestHash != attempt.ManifestHash || attempt.ManifestHash != dispatch.CandidateManifestHash {
		return fmt.Errorf("compiled assessment manifest hash mismatch")
	}
	validated, err := validateRuntimeCandidateManifestRawCanonical(*compiled.CandidateManifest)
	if err != nil {
		return fmt.Errorf("compiled assessment manifest is not raw-canonical: %w", err)
	}
	if validated.manifest.State != ConvergenceStateNeedAssessment {
		return fmt.Errorf("compiled assessment manifest state %q is not need_assessment", validated.manifest.State)
	}
	if err := validateRuntimeCandidateAgainstValidatedManifest(validated, dispatch.Candidate); err != nil {
		return fmt.Errorf("compiled assessment candidate/manifest mismatch: %w", err)
	}
	if dispatch.Candidate.Assessment == nil {
		return fmt.Errorf("compiled assessment requires an assessment candidate")
	}
	assessment := dispatch.Candidate.Assessment.Normalized()
	if assessment.FocusID != compiled.FocusID ||
		!slices.Contains(assessment.CoverageWorkItemIDs, compiled.CoverageWorkItemID) ||
		assessment.Disposition != AssessmentDispositionSatisfied {
		return fmt.Errorf("compiled assessment candidate identity or disposition differs from sealed source")
	}
	if compiled.CandidateHash != StableRuntimeCandidateHash(dispatch.Candidate) {
		return fmt.Errorf("compiled assessment candidate hash mismatch")
	}
	return nil
}
