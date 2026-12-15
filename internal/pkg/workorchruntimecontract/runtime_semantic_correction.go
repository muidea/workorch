package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

const RuntimeSemanticCorrectionDirectiveSchemaCurrent = "workorch.runtime_semantic_correction_directive.v2"

type RuntimeSemanticContractViolationKind string

const (
	RuntimeSemanticContractViolationDependencyOrder       RuntimeSemanticContractViolationKind = "dependency_order"
	RuntimeSemanticContractViolationCoverageOrderDocument RuntimeSemanticContractViolationKind = "coverage_order_document"
	RuntimeSemanticContractViolationProofBatchDocument    RuntimeSemanticContractViolationKind = "proof_batch_document"
	RuntimeSemanticContractViolationProposalConstraint    RuntimeSemanticContractViolationKind = "proposal_constraint"
	RuntimeSemanticContractViolationImplementationIntent  RuntimeSemanticContractViolationKind = "implementation_intent"
)

type RuntimeSemanticConstraintRule string

const (
	RuntimeSemanticConstraintRequired     RuntimeSemanticConstraintRule = "required"
	RuntimeSemanticConstraintNonEmpty     RuntimeSemanticConstraintRule = "non_empty"
	RuntimeSemanticConstraintAllowedValue RuntimeSemanticConstraintRule = "allowed_value"
	RuntimeSemanticConstraintRelational   RuntimeSemanticConstraintRule = "relational"
)

// RuntimeSemanticContractViolation is a factual, provider-safe semantic
// contract observation. It does not choose correction, retry, or terminal.
type RuntimeSemanticContractViolation struct {
	Kind                        RuntimeSemanticContractViolationKind `json:"kind"`
	Path                        string                               `json:"path"`
	RequiredBeforeID            common.CoverageWorkItemID            `json:"requiredBeforeId"`
	RequiredAfterID             common.CoverageWorkItemID            `json:"requiredAfterId"`
	ActualBeforePosition        int                                  `json:"actualBeforePosition"`
	ActualAfterPosition         int                                  `json:"actualAfterPosition"`
	RequiredCoverageWorkItemIDs []common.CoverageWorkItemID          `json:"requiredCoverageWorkItemIds,omitempty"`
	CoverageWorkItemID          common.CoverageWorkItemID            `json:"coverageWorkItemId,omitempty"`
	ProposalIndex               int                                  `json:"proposalIndex"`
	Rule                        RuntimeSemanticConstraintRule        `json:"rule,omitempty"`
	Actual                      string                               `json:"actual,omitempty"`
	Required                    []string                             `json:"required,omitempty"`
	Allowed                     []string                             `json:"allowed,omitempty"`
}

// RuntimeSemanticProposalViolationError preserves one exact proposal failure
// across the pure document validator and strict payload decoder.
type RuntimeSemanticProposalViolationError struct {
	ViolationFact RuntimeSemanticContractViolation
	Cause         error
}

func (e *RuntimeSemanticProposalViolationError) Error() string {
	if e == nil || e.Cause == nil {
		return "runtime semantic proposal violates its contract"
	}
	return e.Cause.Error()
}

func (e *RuntimeSemanticProposalViolationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func (e *RuntimeSemanticProposalViolationError) Violation() RuntimeSemanticContractViolation {
	if e == nil {
		return RuntimeSemanticContractViolation{}
	}
	return e.ViolationFact.Normalized()
}

func (v RuntimeSemanticContractViolation) Normalized() RuntimeSemanticContractViolation {
	v.Kind = RuntimeSemanticContractViolationKind(strings.TrimSpace(string(v.Kind)))
	v.Path = strings.TrimSpace(v.Path)
	v.RequiredBeforeID = common.CoverageWorkItemID(strings.TrimSpace(string(v.RequiredBeforeID)))
	v.RequiredAfterID = common.CoverageWorkItemID(strings.TrimSpace(string(v.RequiredAfterID)))
	// This union member is omitted by the wire/persistence contract when it
	// does not apply. Do not manufacture [] for a proposal constraint: the
	// in-memory Run image and the Result read-back must carry the same value.
	if len(v.RequiredCoverageWorkItemIDs) == 0 {
		v.RequiredCoverageWorkItemIDs = nil
	} else {
		v.RequiredCoverageWorkItemIDs = normalizeOrderedCoverageWorkItemIDs(v.RequiredCoverageWorkItemIDs)
	}
	v.CoverageWorkItemID = common.CoverageWorkItemID(strings.TrimSpace(string(v.CoverageWorkItemID)))
	v.Rule = RuntimeSemanticConstraintRule(strings.TrimSpace(string(v.Rule)))
	v.Actual = strings.TrimSpace(v.Actual)
	if v.Kind == RuntimeSemanticContractViolationImplementationIntent && v.Path == "$.implementationIntent.requirementReviews" {
		v.Required = normalizeOrderedStrings(v.Required)
	} else {
		v.Required = normalizeStrings(v.Required)
	}
	v.Allowed = normalizeStrings(v.Allowed)
	return v
}

func (v RuntimeSemanticContractViolation) Validate() error {
	v = v.Normalized()
	switch v.Kind {
	case RuntimeSemanticContractViolationDependencyOrder:
		if v.Path != "$.coverageOrder" || len(v.RequiredCoverageWorkItemIDs) != 0 {
			return fmt.Errorf("runtime semantic dependency violation requires the canonical order path")
		}
		if v.RequiredBeforeID == "" || v.RequiredAfterID == "" || v.RequiredBeforeID == v.RequiredAfterID {
			return fmt.Errorf("runtime semantic dependency violation requires distinct coverage ids")
		}
		if v.ActualBeforePosition < 0 || v.ActualAfterPosition < 0 || v.ActualBeforePosition < v.ActualAfterPosition {
			return fmt.Errorf("runtime semantic dependency violation positions do not describe an order violation")
		}
	case RuntimeSemanticContractViolationCoverageOrderDocument:
		if !strings.HasPrefix(v.Path, "$") || len(v.RequiredCoverageWorkItemIDs) == 0 ||
			v.RequiredBeforeID != "" || v.RequiredAfterID != "" || v.CoverageWorkItemID != "" ||
			v.Rule != "" || len(v.Required) != 0 || len(v.Allowed) != 0 {
			return fmt.Errorf("runtime semantic coverage-order document violation requires a field path and exact manifest coverage")
		}
	case RuntimeSemanticContractViolationProofBatchDocument:
		if !strings.HasPrefix(v.Path, "$") || v.RequiredBeforeID != "" || v.RequiredAfterID != "" || len(v.RequiredCoverageWorkItemIDs) == 0 {
			return fmt.Errorf("runtime semantic proof-batch violation requires a field path and exact batch coverage")
		}
	case RuntimeSemanticContractViolationImplementationIntent:
		if (v.Path != "$.implementationPurpose" && v.Path != "$.implementationIntent" && !strings.HasPrefix(v.Path, "$.implementationIntent.")) ||
			v.CoverageWorkItemID == "" || v.RequiredBeforeID != "" || v.RequiredAfterID != "" || len(v.RequiredCoverageWorkItemIDs) != 0 {
			return fmt.Errorf("implementation intent violation requires exact purpose scope and field path")
		}
		if err := validateSemanticConstraintRuleValues("implementation intent violation", v); err != nil {
			return err
		}
	case RuntimeSemanticContractViolationProposalConstraint:
		if !strings.HasPrefix(v.Path, "$.proposals[") || v.CoverageWorkItemID == "" || v.ProposalIndex < 0 ||
			v.RequiredBeforeID != "" || v.RequiredAfterID != "" || len(v.RequiredCoverageWorkItemIDs) != 0 {
			return fmt.Errorf("runtime semantic proposal violation requires proposal identity and field path")
		}
		if err := validateSemanticConstraintRuleValues("runtime semantic proposal violation", v); err != nil {
			return err
		}
		// An empty allowed set is meaningful: the sealed owner catalog permits
		// no value for this field. It remains a factual, provider-safe
		// correction, not an internal contract defect.
	default:
		return fmt.Errorf("runtime semantic violation requires a supported kind")
	}
	return nil
}

func validateSemanticConstraintRuleValues(scope string, v RuntimeSemanticContractViolation) error {
	switch v.Rule {
	case RuntimeSemanticConstraintRequired, RuntimeSemanticConstraintNonEmpty, RuntimeSemanticConstraintAllowedValue, RuntimeSemanticConstraintRelational:
	default:
		return fmt.Errorf("%s requires a supported rule", scope)
	}
	if (v.Rule == RuntimeSemanticConstraintRequired || v.Rule == RuntimeSemanticConstraintNonEmpty || v.Rule == RuntimeSemanticConstraintRelational) && len(v.Required) == 0 {
		return fmt.Errorf("%s requires exact required values", scope)
	}
	return nil
}

func (v RuntimeSemanticContractViolation) ValidateAgainstManifest(manifest RuntimeSemanticPlanManifest) error {
	if err := v.Validate(); err != nil {
		return err
	}
	manifest = manifest.Normalized()
	if err := manifest.Validate(); err != nil {
		return err
	}
	if v.Kind == RuntimeSemanticContractViolationImplementationIntent {
		for _, o := range manifest.ProofObligations {
			if o.CoverageWorkItemID == v.CoverageWorkItemID && o.ImplementationWork != nil && o.ImplementationWork.PurposeChoiceOnly {
				return nil
			}
		}
		return fmt.Errorf("implementation intent violation is outside the current purpose scope")
	}
	if v.Kind == RuntimeSemanticContractViolationCoverageOrderDocument || v.Kind == RuntimeSemanticContractViolationProofBatchDocument || v.Kind == RuntimeSemanticContractViolationProposalConstraint {
		known := make(map[common.CoverageWorkItemID]struct{}, len(manifest.CoverageItems))
		for _, item := range manifest.CoverageItems {
			known[item.ID] = struct{}{}
		}
		ids := v.RequiredCoverageWorkItemIDs
		if v.Kind == RuntimeSemanticContractViolationProposalConstraint {
			ids = []common.CoverageWorkItemID{v.CoverageWorkItemID}
		}
		for _, id := range ids {
			if _, found := known[id]; !found {
				return fmt.Errorf("runtime semantic document violation coverage %q is outside manifest", id)
			}
		}
		if v.Kind == RuntimeSemanticContractViolationCoverageOrderDocument && len(ids) != len(known) {
			return fmt.Errorf("runtime semantic coverage-order violation does not preserve exact manifest coverage")
		}
		return nil
	}
	for _, item := range manifest.CoverageItems {
		if item.ID == v.RequiredAfterID {
			for _, dependencyID := range item.PrerequisiteCoverageWorkItemIDs {
				if dependencyID == v.RequiredBeforeID {
					return nil
				}
			}
			break
		}
	}
	return fmt.Errorf("runtime semantic dependency violation is not sealed by the manifest")
}

func cloneRuntimeSemanticContractViolations(values []RuntimeSemanticContractViolation) []RuntimeSemanticContractViolation {
	if len(values) == 0 {
		return nil
	}
	ret := append([]RuntimeSemanticContractViolation(nil), values...)
	for idx := range ret {
		ret[idx].RequiredCoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), values[idx].RequiredCoverageWorkItemIDs...)
		ret[idx].Required = append([]string(nil), values[idx].Required...)
		ret[idx].Allowed = append([]string(nil), values[idx].Allowed...)
	}
	return ret
}

func normalizeRuntimeSemanticContractViolations(values []RuntimeSemanticContractViolation) []RuntimeSemanticContractViolation {
	if len(values) == 0 {
		return nil
	}
	ret := make([]RuntimeSemanticContractViolation, len(values))
	for idx := range values {
		ret[idx] = values[idx].Normalized()
	}
	return ret
}

// RuntimeSemanticCorrectionDirective is the sole persisted, actionable delta
// for bounded semantic correction attempts (1..RuntimeMaxSemanticCorrectionAttempts).
// SM-3 owns whether this value is created or consumed.
type RuntimeSemanticCorrectionDirective struct {
	SchemaVersion         string                             `json:"schemaVersion"`
	Hash                  string                             `json:"hash"`
	PlanStep              RuntimeSemanticPlanStep            `json:"planStep"`
	ManifestHash          string                             `json:"manifestHash"`
	DefinitionSeedHash    string                             `json:"definitionSeedHash"`
	StablePrefixHash      string                             `json:"stablePrefixHash"`
	SourceObservationHash string                             `json:"sourceObservationHash"`
	Attempt               int                                `json:"attempt"`
	Violations            []RuntimeSemanticContractViolation `json:"violations"`
}

// DeriveRuntimeSemanticCorrectionDirective is the owner-neutral, deterministic
// constructor used by the Orchestrator SM-3 reducer. It only packages already
// projected rejection facts; it never chooses whether a retry is allowed.
func DeriveRuntimeSemanticCorrectionDirective(manifest RuntimeSemanticPlanManifest, expected RuntimeExpectedDocumentContract, stablePrefixHash string, observation RuntimeSemanticCorrectionObservation) (RuntimeSemanticCorrectionDirective, error) {
	manifest = manifest.Normalized()
	expected = expected.Normalized()
	if err := manifest.Validate(); err != nil {
		return RuntimeSemanticCorrectionDirective{}, err
	}
	if err := observation.Validate(); err != nil {
		return RuntimeSemanticCorrectionDirective{}, err
	}
	if strings.TrimSpace(stablePrefixHash) == "" || expected.DocumentKind != RuntimeProviderDocumentSemanticPlan || expected.ManifestHash != manifest.Hash || expected.DefinitionSeedHash != manifest.DefinitionSeedHash || expected.CorrectionAttempt < 1 || expected.CorrectionAttempt > RuntimeMaxSemanticCorrectionAttempts {
		return RuntimeSemanticCorrectionDirective{}, fmt.Errorf("runtime semantic correction derivation identity is invalid")
	}
	directive := RuntimeSemanticCorrectionDirective{
		SchemaVersion: RuntimeSemanticCorrectionDirectiveSchemaCurrent,
		PlanStep:      expected.PlanStep, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		StablePrefixHash: strings.TrimSpace(stablePrefixHash), SourceObservationHash: StableRuntimeSemanticCorrectionObservationHash(observation), Attempt: expected.CorrectionAttempt,
		Violations: cloneRuntimeSemanticContractViolations(observation.SemanticViolations),
	}
	directive.Hash = StableRuntimeSemanticCorrectionDirectiveHash(directive)
	if err := directive.ValidateAgainstObservation(manifest, observation); err != nil {
		return RuntimeSemanticCorrectionDirective{}, err
	}
	return directive, nil
}

func (d RuntimeSemanticCorrectionDirective) Normalized() RuntimeSemanticCorrectionDirective {
	d.SchemaVersion = strings.TrimSpace(d.SchemaVersion)
	d.Hash = strings.TrimSpace(d.Hash)
	d.PlanStep = RuntimeSemanticPlanStep(strings.TrimSpace(string(d.PlanStep)))
	d.ManifestHash = strings.TrimSpace(d.ManifestHash)
	d.DefinitionSeedHash = strings.TrimSpace(d.DefinitionSeedHash)
	d.StablePrefixHash = strings.TrimSpace(d.StablePrefixHash)
	d.SourceObservationHash = strings.TrimSpace(d.SourceObservationHash)
	d.Violations = normalizeRuntimeSemanticContractViolations(d.Violations)
	return d
}

func (d RuntimeSemanticCorrectionDirective) Clone() RuntimeSemanticCorrectionDirective {
	d = d.Normalized()
	d.Violations = cloneRuntimeSemanticContractViolations(d.Violations)
	return d
}

func (d RuntimeSemanticCorrectionDirective) Validate() error {
	d = d.Normalized()
	if d.SchemaVersion != RuntimeSemanticCorrectionDirectiveSchemaCurrent || d.Hash == "" ||
		d.PlanStep == "" || d.ManifestHash == "" || d.DefinitionSeedHash == "" ||
		d.StablePrefixHash == "" || d.SourceObservationHash == "" || d.Attempt < 1 || d.Attempt > RuntimeMaxSemanticCorrectionAttempts ||
		len(d.Violations) == 0 || len(d.Violations) > 32 {
		return fmt.Errorf("runtime semantic correction directive requires current bounded correction identity")
	}
	for idx := range d.Violations {
		if err := d.Violations[idx].Validate(); err != nil {
			return fmt.Errorf("runtime semantic correction violation %d: %w", idx, err)
		}
	}
	if d.Hash != StableRuntimeSemanticCorrectionDirectiveHash(d) {
		return fmt.Errorf("runtime semantic correction directive hash does not match contents")
	}
	return nil
}

func (d RuntimeSemanticCorrectionDirective) ValidateAgainstObservation(manifest RuntimeSemanticPlanManifest, observation RuntimeSemanticCorrectionObservation) error {
	if err := d.Validate(); err != nil {
		return err
	}
	if err := observation.Validate(); err != nil {
		return err
	}
	manifest = manifest.Normalized()
	if err := manifest.Validate(); err != nil {
		return err
	}
	if d.ManifestHash != manifest.Hash || d.DefinitionSeedHash != manifest.DefinitionSeedHash {
		return fmt.Errorf("runtime semantic correction directive manifest identity is stale")
	}
	if d.SourceObservationHash != StableRuntimeSemanticCorrectionObservationHash(observation) {
		return fmt.Errorf("runtime semantic correction directive rejection identity is stale")
	}
	canonicalObservation := observation.Normalized()
	if len(d.Violations) != len(canonicalObservation.SemanticViolations) {
		return fmt.Errorf("runtime semantic correction directive does not preserve rejection violations")
	}
	for idx := range d.Violations {
		switch d.Violations[idx].Kind {
		case RuntimeSemanticContractViolationDependencyOrder:
			if d.PlanStep != RuntimeSemanticPlanStepCoverageOrder {
				return fmt.Errorf("runtime semantic dependency correction is outside coverage-order step")
			}
		case RuntimeSemanticContractViolationCoverageOrderDocument, RuntimeSemanticContractViolationImplementationIntent:
			if d.PlanStep != RuntimeSemanticPlanStepCoverageOrder {
				return fmt.Errorf("runtime semantic coverage-order document correction is outside coverage-order step")
			}
		case RuntimeSemanticContractViolationProofBatchDocument:
			if d.PlanStep != RuntimeSemanticPlanStepProofBatch {
				return fmt.Errorf("runtime semantic proof-batch correction is outside proof-batch step")
			}
		case RuntimeSemanticContractViolationProposalConstraint:
			if d.PlanStep != RuntimeSemanticPlanStepProofBatch {
				return fmt.Errorf("runtime semantic proposal correction is outside proof-batch step")
			}
		}
		if !runtimeSemanticContractViolationEqual(d.Violations[idx], canonicalObservation.SemanticViolations[idx]) {
			return fmt.Errorf("runtime semantic correction directive violation %d differs from rejection", idx)
		}
		if err := d.Violations[idx].ValidateAgainstManifest(manifest); err != nil {
			return err
		}
	}
	return nil
}

// validateAgainstPersistedViolations keeps aggregate validation owner-neutral:
// the Orchestrator validates SourceObservationHash against its projected
// observation before persisting the directive, while the aggregate still
// proves that the actionable violation delta exactly matches its audit record.
func (d RuntimeSemanticCorrectionDirective) validateAgainstPersistedViolations(manifest RuntimeSemanticPlanManifest, violations []RuntimeSemanticContractViolation) error {
	if err := d.Validate(); err != nil {
		return err
	}
	manifest = manifest.Normalized()
	if err := manifest.Validate(); err != nil {
		return err
	}
	if d.ManifestHash != manifest.Hash || d.DefinitionSeedHash != manifest.DefinitionSeedHash || len(d.Violations) != len(violations) {
		return fmt.Errorf("runtime semantic correction directive persisted lineage is stale")
	}
	for idx := range d.Violations {
		if !runtimeSemanticContractViolationEqual(d.Violations[idx], violations[idx].Normalized()) {
			return fmt.Errorf("runtime semantic correction directive violation %d differs from persisted rejection", idx)
		}
		if err := d.Violations[idx].ValidateAgainstManifest(manifest); err != nil {
			return err
		}
	}
	return nil
}

func StableRuntimeSemanticCorrectionDirectiveHash(directive RuntimeSemanticCorrectionDirective) string {
	directive = directive.Normalized()
	h := sha256.New()
	writeHashString(h, RuntimeSemanticCorrectionDirectiveSchemaCurrent)
	writeHashString(h, string(directive.PlanStep))
	writeHashString(h, directive.ManifestHash)
	writeHashString(h, directive.DefinitionSeedHash)
	writeHashString(h, directive.StablePrefixHash)
	writeHashString(h, directive.SourceObservationHash)
	writeHashString(h, fmt.Sprintf("%d", directive.Attempt))
	for _, violation := range directive.Violations {
		writeHashString(h, string(violation.Kind))
		writeHashString(h, violation.Path)
		writeHashString(h, string(violation.RequiredBeforeID))
		writeHashString(h, string(violation.RequiredAfterID))
		writeHashString(h, fmt.Sprintf("%d", violation.ActualBeforePosition))
		writeHashString(h, fmt.Sprintf("%d", violation.ActualAfterPosition))
		for _, id := range violation.RequiredCoverageWorkItemIDs {
			writeHashString(h, string(id))
		}
		writeHashString(h, string(violation.CoverageWorkItemID))
		writeHashString(h, fmt.Sprintf("%d", violation.ProposalIndex))
		writeHashString(h, string(violation.Rule))
		writeHashString(h, violation.Actual)
		writeHashStrings(h, violation.Required)
		writeHashStrings(h, violation.Allowed)
	}
	return "runtime-semantic-correction-directive-" + hex.EncodeToString(h.Sum(nil))[:20]
}

func runtimeSemanticContractViolationEqual(left, right RuntimeSemanticContractViolation) bool {
	left = left.Normalized()
	right = right.Normalized()
	if left.Kind != right.Kind || left.Path != right.Path || left.RequiredBeforeID != right.RequiredBeforeID ||
		left.RequiredAfterID != right.RequiredAfterID || left.ActualBeforePosition != right.ActualBeforePosition ||
		left.ActualAfterPosition != right.ActualAfterPosition || left.CoverageWorkItemID != right.CoverageWorkItemID ||
		left.ProposalIndex != right.ProposalIndex || left.Rule != right.Rule || left.Actual != right.Actual ||
		len(left.RequiredCoverageWorkItemIDs) != len(right.RequiredCoverageWorkItemIDs) || !sameStrings(left.Required, right.Required) || !sameStrings(left.Allowed, right.Allowed) {
		return false
	}
	for idx := range left.RequiredCoverageWorkItemIDs {
		if left.RequiredCoverageWorkItemIDs[idx] != right.RequiredCoverageWorkItemIDs[idx] {
			return false
		}
	}
	return true
}

// RuntimeSemanticViolationSetEqual reports whether two semantic contract
// violation slices represent the exact same normalized multiset of violations,
// used to stop zero-progress retries and correction oscillation fail-closed.
func RuntimeSemanticViolationSetEqual(left, right []RuntimeSemanticContractViolation) bool {
	if len(left) != len(right) {
		return false
	}
	if len(left) == 0 {
		return true
	}
	normLeft := normalizeRuntimeSemanticContractViolations(left)
	normRight := normalizeRuntimeSemanticContractViolations(right)
	matched := make([]bool, len(normRight))
	for _, lv := range normLeft {
		found := false
		for rIdx, rv := range normRight {
			if matched[rIdx] {
				continue
			}
			if runtimeSemanticContractViolationEqual(lv, rv) {
				matched[rIdx] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// RuntimeSemanticDependencyOrderError preserves the typed dependency edge
// rejected by the pure semantic document validator.
type RuntimeSemanticDependencyOrderError struct {
	RequiredBeforeID     common.CoverageWorkItemID
	RequiredAfterID      common.CoverageWorkItemID
	ActualBeforePosition int
	ActualAfterPosition  int
}

func (e *RuntimeSemanticDependencyOrderError) Error() string {
	if e == nil {
		return "runtime semantic document coverage order violates dependency"
	}
	return fmt.Sprintf("runtime semantic document coverage order violates dependency %q -> %q", e.RequiredBeforeID, e.RequiredAfterID)
}

func (e *RuntimeSemanticDependencyOrderError) Violation() RuntimeSemanticContractViolation {
	if e == nil {
		return RuntimeSemanticContractViolation{}
	}
	return RuntimeSemanticContractViolation{
		Kind: RuntimeSemanticContractViolationDependencyOrder, Path: "$.coverageOrder",
		RequiredBeforeID: e.RequiredBeforeID, RequiredAfterID: e.RequiredAfterID,
		ActualBeforePosition: e.ActualBeforePosition, ActualAfterPosition: e.ActualAfterPosition,
	}
}
