package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
)

const RuntimeImplementationWorkContentV1 = "implementation-work-content/v1"

// These are exact, detached read-only inputs, sealed with the scope observation.
// ReviewSnapshots holds read-only owner snapshots of excluded targets modified
// by the immediately preceding round for PreviousRoundReview and ChangeReview,
// never unlocking write permission.
// They never become receipt, readiness, evidence, or completion authority.
type RuntimeImplementationWorkContent struct {
	ProtocolRef        string
	ManifestRevision   string
	ExcludedTargetRefs []string `json:",omitempty"`
	Snapshots          []TargetSnapshot
	ReviewSnapshots    []TargetSnapshot `json:",omitempty"`
}

func (c *RuntimeImplementationWorkContent) Clone() *RuntimeImplementationWorkContent {
	if c == nil {
		return nil
	}
	v := *c
	v.ExcludedTargetRefs = slices.Clone(c.ExcludedTargetRefs)
	v.Snapshots = slices.Clone(c.Snapshots)
	v.ReviewSnapshots = slices.Clone(c.ReviewSnapshots)
	return &v
}
func (c RuntimeImplementationWorkContent) Hash() string {
	return implementationWorkRawHash("implementation-work-content:", c)
}
func targetSnapshotBytesValid(s TargetSnapshot) bool {
	h := sha256.Sum256([]byte(s.Content))
	return s.Complete() && s.Size == int64(len(s.Content)) && s.ContentHash == hex.EncodeToString(h[:]) && utf8.ValidString(s.Content)
}

func RuntimeImplementationWorkSnapshotTargets(snapshots []TargetSnapshot) []string {
	if len(snapshots) == 0 {
		return nil
	}
	targets := make([]string, len(snapshots))
	for i, s := range snapshots {
		targets[i] = s.TargetRef
	}
	return targets
}

func (c RuntimeImplementationWorkContent) Validate(scope RuntimeImplementationWorkScopeObservation) error {
	if c.ExcludedTargetRefs != nil && (len(c.ExcludedTargetRefs) == 0 || !slices.Equal(c.ExcludedTargetRefs, normalizeStrings(c.ExcludedTargetRefs))) {
		return fmt.Errorf("implementation work content exclusions must be canonical non-empty exact targets")
	}
	for _, ref := range c.ExcludedTargetRefs {
		if !implementationWorkExactRef(ref) {
			return fmt.Errorf("implementation work content exclusion target %q is not an exact target", ref)
		}
	}
	expectedTargets := runtimeTargetsWithoutExcluded(scope.Selection.TargetRefs, c.ExcludedTargetRefs)
	if c.ProtocolRef != RuntimeImplementationWorkContentV1 || c.ManifestRevision != scope.Selection.ObservedRevision || c.ManifestRevision == "" || len(c.Snapshots) != len(expectedTargets) {
		return fmt.Errorf("implementation work content requires exact complete scope revision and targets")
	}
	for i, s := range c.Snapshots {
		if s.TargetRef != expectedTargets[i] || !targetSnapshotBytesValid(s) {
			return fmt.Errorf("implementation work content missing, altered or incomplete for target %q", s.TargetRef)
		}
	}
	if c.ReviewSnapshots != nil && len(c.ReviewSnapshots) == 0 {
		return fmt.Errorf("implementation work review snapshots must be omitted when empty")
	}
	for i, s := range c.ReviewSnapshots {
		if !implementationWorkExactRef(s.TargetRef) || (i > 0 && s.TargetRef <= c.ReviewSnapshots[i-1].TargetRef) {
			return fmt.Errorf("implementation work review snapshots must be canonical unique exact targets")
		}
		if !slices.Contains(c.ExcludedTargetRefs, s.TargetRef) {
			return fmt.Errorf("implementation work review snapshot target %q must remain write-excluded", s.TargetRef)
		}
		if !slices.Contains(scope.Selection.TargetRefs, s.TargetRef) {
			return fmt.Errorf("implementation work review snapshot target %q is outside current scope", s.TargetRef)
		}
		if !targetSnapshotBytesValid(s) {
			return fmt.Errorf("implementation work review snapshot missing, altered or incomplete for target %q", s.TargetRef)
		}
	}
	return nil
}

// A minimal semantic explanation binds a purpose proposal to its exact original
// obligation and read-only input. Code validates identity, never its sufficiency.
type RuntimeImplementationIntent struct {
	DeclarationRef          string                                   `json:"declarationRef"`
	ContentHash             string                                   `json:"contentHash"`
	RemainingWork           string                                   `json:"remainingWork"`
	Reason                  string                                   `json:"reason"`
	RequirementReviews      []RuntimeImplementationRequirementReview `json:"requirementReviews,omitempty"`
	SelectedRequirementRefs []string                                 `json:"selectedRequirementRefs,omitempty"`
	Uncertainty             *RuntimeImplementationUncertainty        `json:"uncertainty,omitempty"`
	DependencyTargetRefs    []string                                 `json:"dependencyTargetRefs,omitempty"`
	PreviousRoundReview     *RuntimeImplementationRoundReview        `json:"previousRoundReview,omitempty"`
}

func cloneNonEmptySlice[T any](values []T) []T {
	if len(values) == 0 {
		return nil
	}
	return slices.Clone(values)
}

func (i *RuntimeImplementationIntent) Clone() *RuntimeImplementationIntent {
	if i == nil {
		return nil
	}
	v := *i
	v.RequirementReviews = slices.Clone(i.RequirementReviews)
	v.SelectedRequirementRefs = slices.Clone(i.SelectedRequirementRefs)
	v.DependencyTargetRefs = slices.Clone(i.DependencyTargetRefs)
	v.Uncertainty = i.Uncertainty.Clone()
	if i.PreviousRoundReview != nil {
		copy := *i.PreviousRoundReview
		v.PreviousRoundReview = &copy
	}
	return &v
}
func validateRuntimeImplementationIntent(i *RuntimeImplementationIntent, w *RuntimeSemanticImplementationWork, declaration string) error {
	if w == nil || !w.PurposeChoiceOnly || w.Scope.Content == nil {
		if i != nil {
			return &RuntimeCandidatePayloadDiagnostic{Path: "$.implementationIntent", Actual: "unexpected_implementation_intent", Cause: fmt.Errorf("implementation intent outside content-bound purpose request")}
		}
		return nil
	}
	cwiID := w.Scope.Request.CoverageWorkItemID
	if i == nil {
		return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent", RuntimeSemanticConstraintRequired, "missing", []string{"remainingWork", "reason", "requirementReviews"}, nil, fmt.Errorf("implementation purpose requires exact obligation/content and bounded remaining-work explanation"))
	}
	if i.DeclarationRef != declaration || i.ContentHash != w.Scope.Content.Hash() {
		return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent", RuntimeSemanticConstraintRelational, "mismatched_declaration_or_content", []string{declaration}, nil, fmt.Errorf("implementation purpose requires exact obligation/content and bounded remaining-work explanation"))
	}
	if strings.TrimSpace(i.RemainingWork) == "" || len(i.RemainingWork) > 2048 {
		return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.remainingWork", RuntimeSemanticConstraintNonEmpty, "empty_or_oversized", []string{"1..2048 chars"}, nil, fmt.Errorf("implementation purpose requires exact obligation/content and bounded remaining-work explanation"))
	}
	if strings.TrimSpace(i.Reason) == "" || len(i.Reason) > 2048 {
		return runtimeImplementationIntentViolation(cwiID, "$.implementationIntent.reason", RuntimeSemanticConstraintNonEmpty, "empty_or_oversized", []string{"1..2048 chars"}, nil, fmt.Errorf("implementation purpose requires exact obligation/content and bounded remaining-work explanation"))
	}
	return validateImplementationRoundReview(i, w)
}

// Work context is a projection, not another completion ledger. PriorRounds is
// complete for this CWI, independently of the general execution history. Original goals/criteria remain in C1/C3.
type RuntimeSemanticWorkContext struct {
	Content                   *RuntimeImplementationWorkContent `json:"content"`
	PriorRounds               []RuntimeSemanticWorkRound        `json:"priorRounds"`
	RepeatedWorkPriorOrdinals []int                             `json:"repeatedWorkPriorOrdinals,omitempty"`
	Intent                    *RuntimeImplementationIntent      `json:"intent,omitempty"`
}
type RuntimeSemanticWorkRound struct {
	Ordinal        int                          `json:"ordinal"`
	DispatchID     string                       `json:"dispatchId"`
	ReceiptSetHash string                       `json:"receiptSetHash"`
	Targets        []RuntimeSemanticWorkTarget  `json:"targets"`
	Intent         *RuntimeImplementationIntent `json:"intent,omitempty"`
}
type RuntimeSemanticWorkTarget struct {
	OperationID string   `json:"operationId"`
	TargetRefs  []string `json:"targetRefs"`
	ReceiptRef  string   `json:"receiptRef"`
	ReceiptHash string   `json:"receiptHash"`
	BeforeHash  string   `json:"beforeHash"`
	AfterHash   string   `json:"afterHash"`
	Changed     bool     `json:"changed"`
}

func (c *RuntimeSemanticWorkContext) Clone() *RuntimeSemanticWorkContext {
	if c == nil {
		return nil
	}
	v := *c
	v.Content = c.Content.Clone()
	v.Intent = c.Intent.Clone()
	v.PriorRounds = slices.Clone(c.PriorRounds)
	v.RepeatedWorkPriorOrdinals = slices.Clone(c.RepeatedWorkPriorOrdinals)
	for i := range v.PriorRounds {
		v.PriorRounds[i].Intent = c.PriorRounds[i].Intent.Clone()
		v.PriorRounds[i].Targets = slices.Clone(c.PriorRounds[i].Targets)
		for j := range v.PriorRounds[i].Targets {
			v.PriorRounds[i].Targets[j].TargetRefs = slices.Clone(c.PriorRounds[i].Targets[j].TargetRefs)
		}
	}
	return &v
}
func (c *RuntimeSemanticWorkContext) Validate(m RuntimeSemanticPlanManifest) error {
	var work *RuntimeSemanticImplementationWork
	for _, o := range m.ProofObligations {
		if o.ImplementationWork != nil && o.ImplementationWork.Scope.Content != nil {
			if work != nil {
				return fmt.Errorf("ambiguous semantic work context")
			}
			work = o.ImplementationWork
		}
	}
	if work == nil {
		if c != nil {
			return fmt.Errorf("unexpected semantic work content")
		}
		return nil
	}
	if c == nil || !reflect.DeepEqual(c.Content, work.Scope.Content) || len(c.PriorRounds) != work.Ordinal-1 {
		return fmt.Errorf("semantic work context missing exact source or complete prior rounds")
	}
	var selectedDependencies []string
	if c.Intent != nil {
		selectedDependencies = c.Intent.DependencyTargetRefs
	}
	if !slices.Equal(selectedDependencies, work.SelectedDependencyTargetRefs) {
		return fmt.Errorf("semantic work context differs from accepted dependency selection")
	}
	if p := work.PreviousRound; p != nil {
		if len(c.PriorRounds) == 0 || p.IntentBinding == nil {
			return fmt.Errorf("missing preceding round context")
		}
		r := c.PriorRounds[len(c.PriorRounds)-1]
		if r.Ordinal != p.Ordinal || r.DispatchID != p.DispatchID || r.ReceiptSetHash != p.ReceiptSetHash || !reflect.DeepEqual(r.Intent, p.IntentBinding.Intent) {
			return fmt.Errorf("semantic work review differs from complete preceding round context")
		}
	}
	for i, r := range c.PriorRounds {
		if r.Ordinal != i+1 || r.DispatchID == "" || r.ReceiptSetHash == "" || len(r.Targets) == 0 || len(r.Targets) > work.Scope.Request.Policy.MaxTargetsPerRound {
			return fmt.Errorf("semantic work context has incomplete original rounds")
		}
		for _, t := range r.Targets {
			if t.OperationID == "" || len(t.TargetRefs) == 0 || t.ReceiptRef == "" || t.ReceiptHash == "" {
				return fmt.Errorf("semantic work context lacks trusted target receipt")
			}
		}
	}
	if len(c.RepeatedWorkPriorOrdinals) > 0 {
		if !work.PurposeChoiceOnly || work.RepeatedWorkStates <= 0 || len(c.RepeatedWorkPriorOrdinals) > work.RepeatedWorkStates {
			return fmt.Errorf("semantic work repeated prior ordinals exceed repeated work state count")
		}
		prevOrdinal := 0
		for _, ord := range c.RepeatedWorkPriorOrdinals {
			if ord <= prevOrdinal || ord >= work.Ordinal {
				return fmt.Errorf("semantic work repeated prior ordinals must be strictly ascending within prior rounds")
			}
			prevOrdinal = ord
		}
	}
	return nil
}
