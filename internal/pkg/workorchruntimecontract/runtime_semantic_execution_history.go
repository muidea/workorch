package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/muidea/workorch/internal/pkg/common"
)

// RuntimeSemanticVisibleCoverageWorkItemIDs returns the ordered visible CWI set
// for the current semantic request from sealed context and manifest inputs.
func RuntimeSemanticVisibleCoverageWorkItemIDs(c RuntimeSemanticPlanRequestContext, m RuntimeSemanticPlanManifest) []common.CoverageWorkItemID {
	if len(c.BatchCoverageWorkItemIDs) > 0 {
		return slices.Clone(c.BatchCoverageWorkItemIDs)
	}
	var ids []common.CoverageWorkItemID
	if RuntimeSemanticPurposeChoice(m, c.PlanStep) {
		for _, obligation := range m.ProofObligations {
			if obligation.ImplementationWork != nil && obligation.ImplementationWork.PurposeChoiceOnly && obligation.CoverageWorkItemID != "" && !slices.Contains(ids, obligation.CoverageWorkItemID) {
				ids = append(ids, obligation.CoverageWorkItemID)
			}
		}
		if len(ids) > 0 {
			return ids
		}
	}
	ids = make([]common.CoverageWorkItemID, 0, len(m.CoverageItems))
	for _, item := range m.CoverageItems {
		if item.ID != "" && !slices.Contains(ids, item.ID) {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

// RuntimeSemanticValidationReceiptSummary preserves bounded owner-reported check
// disposition for out-of-scope or superseded validation receipts without
// repeating full failure assertion excerpts or failed source file bodies.
type RuntimeSemanticValidationReceiptSummary struct {
	RecipeID                 string                                  `json:"recipeId,omitempty"`
	ObservationProtocolRef   string                                  `json:"observationProtocolRef,omitempty"`
	DiagnosticComparisons    []RuntimeValidationDiagnosticComparison `json:"diagnosticComparisons,omitempty"`
	ExecutedChecks           []string                                `json:"executedChecks,omitempty"`
	PassedChecks             []string                                `json:"passedChecks,omitempty"`
	FailedChecks             []string                                `json:"failedChecks,omitempty"`
	SkippedChecks            []string                                `json:"skippedChecks,omitempty"`
	IncompleteChecks         []string                                `json:"incompleteChecks,omitempty"`
	FailureDetailsIncomplete bool                                    `json:"failureDetailsIncomplete"`
	ChecksTruncated          bool                                    `json:"checksTruncated,omitempty"`
	SourceInputFailure       string                                  `json:"sourceInputFailure,omitempty"`
	FailedSourceInputRefs    []string                                `json:"failedSourceInputRefs,omitempty"`
}

func (s RuntimeSemanticValidationReceiptSummary) Clone() RuntimeSemanticValidationReceiptSummary {
	s.DiagnosticComparisons = slices.Clone(s.DiagnosticComparisons)
	s.ExecutedChecks = slices.Clone(s.ExecutedChecks)
	s.PassedChecks = slices.Clone(s.PassedChecks)
	s.FailedChecks = slices.Clone(s.FailedChecks)
	s.SkippedChecks = slices.Clone(s.SkippedChecks)
	s.IncompleteChecks = slices.Clone(s.IncompleteChecks)
	s.FailedSourceInputRefs = slices.Clone(s.FailedSourceInputRefs)
	return s
}

func ProjectRuntimeSemanticValidationReceiptSummary(value *RuntimeValidationObservation) *RuntimeSemanticValidationReceiptSummary {
	fb := ProjectRuntimeValidationExecutionFeedback(value)
	if fb == nil {
		return nil
	}
	var refs []string
	if len(fb.FailedSourceInputs) > 0 {
		refs = make([]string, 0, len(fb.FailedSourceInputs))
		for _, f := range fb.FailedSourceInputs {
			if f.TargetRef != "" {
				refs = append(refs, f.TargetRef)
			}
		}
		slices.Sort(refs)
		refs = slices.Compact(refs)
	}
	return &RuntimeSemanticValidationReceiptSummary{
		RecipeID:                 fb.RecipeID,
		ObservationProtocolRef:   fb.ObservationProtocolRef,
		DiagnosticComparisons:    slices.Clone(fb.DiagnosticComparisons),
		ExecutedChecks:           slices.Clone(fb.ExecutedChecks),
		PassedChecks:             slices.Clone(fb.PassedChecks),
		FailedChecks:             slices.Clone(fb.FailedChecks),
		SkippedChecks:            slices.Clone(fb.SkippedChecks),
		IncompleteChecks:         slices.Clone(fb.IncompleteChecks),
		FailureDetailsIncomplete: fb.FailureDetailsIncomplete,
		ChecksTruncated:          fb.ChecksTruncated,
		SourceInputFailure:       fb.SourceInputFailure,
		FailedSourceInputRefs:    refs,
	}
}

func (s RuntimeSemanticValidationReceiptSummary) Validate() error {
	if s.SourceInputFailure != "" && (!boundedValidationExecutionRef(s.SourceInputFailure, 512) || !s.FailureDetailsIncomplete || len(s.FailedSourceInputRefs) != 0) {
		return fmt.Errorf("validation receipt summary failed source input omission must remain explicit and incomplete")
	}
	if len(s.FailedSourceInputRefs) > RuntimeValidationDiagnosticSourceMaxFiles {
		return fmt.Errorf("validation receipt summary failed source input ref capacity exceeded")
	}
	previous := ""
	for _, ref := range s.FailedSourceInputRefs {
		if !boundedValidationExecutionRef(ref, 1024) || ref <= previous {
			return fmt.Errorf("validation receipt summary failed source input ref invalid")
		}
		previous = ref
	}
	if err := validateRuntimeValidationDiagnosticComparisons(s.DiagnosticComparisons); err != nil {
		return err
	}
	for _, checks := range [][]string{s.ExecutedChecks, s.PassedChecks, s.FailedChecks, s.SkippedChecks, s.IncompleteChecks} {
		if len(checks) > RuntimeValidationFailureDetailLimit {
			return fmt.Errorf("validation receipt summary check inventory exceeds capacity")
		}
	}
	o := RuntimeValidationObservation{
		RecipeID: s.RecipeID, ObservationProtocolRef: s.ObservationProtocolRef,
		ExecutedChecks: s.ExecutedChecks, PassedChecks: s.PassedChecks, FailedChecks: s.FailedChecks,
		SkippedChecks: s.SkippedChecks, IncompleteChecks: s.IncompleteChecks,
	}
	canonical := ProjectRuntimeSemanticValidationReceiptSummary(&o)
	canonical.FailureDetailsIncomplete, canonical.ChecksTruncated = s.FailureDetailsIncomplete, s.ChecksTruncated
	canonical.DiagnosticComparisons = slices.Clone(s.DiagnosticComparisons)
	canonical.SourceInputFailure = s.SourceInputFailure
	canonical.FailedSourceInputRefs = slices.Clone(s.FailedSourceInputRefs)
	if !reflect.DeepEqual(s, *canonical) {
		return fmt.Errorf("validation receipt summary is not canonical")
	}
	return nil
}

// Ordinary ordering and failure input review consume dedicated inputs, not
// receipt history. Purpose choice and ordinary proof tasks retain their
// complete causal input contract.
func RuntimeSemanticExecutionHistoryApplicable(c RuntimeSemanticPlanRequestContext, m RuntimeSemanticPlanManifest) bool {
	return m.FailureInputReview == nil && (c.PlanStep != RuntimeSemanticPlanStepCoverageOrder || RuntimeSemanticPurposeChoice(m, c.PlanStep))
}

const (
	RuntimeSemanticExecutionHistoryLimit    = 16
	RuntimeSemanticExecutionHistoryMaxBytes = 64 * 1024
)

// RuntimeSemanticExecutionHistory observes Run-local committed receipts in
// persistence order. It is not a plan, current owner readiness, or CWI credit.
// Earlier receipts are counted explicitly, never silently presented as absent.
type RuntimeSemanticExecutionHistory struct {
	WorkspaceID         common.WorkspaceID                  `json:"workspaceId"`
	RunID               common.RunID                        `json:"runId"`
	DefinitionRevision  string                              `json:"definitionRevision"`
	StartupInputHash    string                              `json:"startupInputHash"`
	ManifestHash        string                              `json:"manifestHash"`
	SourceStateRevision uint64                              `json:"sourceStateRevision"`
	TotalReceipts       int                                 `json:"totalReceipts"`
	OmittedReceipts     int                                 `json:"omittedReceipts"`
	Receipts            []RuntimeSemanticReceiptObservation `json:"receipts"`
	Hash                string                              `json:"hash"`
}

// RuntimeSemanticReceiptObservation.ObservedState is the immutable owner-reported
// operation outcome, not CWI acceptance or a requested lifecycle transition.
type RuntimeSemanticReceiptObservation struct {
	ReceiptSequence          int                                      `json:"receiptSequence"`
	DispatchID               string                                   `json:"dispatchId"`
	OperationID              string                                   `json:"operationId"`
	OperationKind            string                                   `json:"operationKind"`
	OwnerModuleID            string                                   `json:"ownerModuleId"`
	ReceiptRef               string                                   `json:"receiptRef"`
	ReceiptHash              string                                   `json:"receiptHash"`
	Fence                    uint64                                   `json:"fence"`
	BoundCoverageWorkItemIDs []common.CoverageWorkItemID              `json:"boundCoverageWorkItemIds"`
	ObservedState            RuntimeOperationOutcome                  `json:"observedState"`
	ExpectedEffectScope      RuntimeEffectScope                       `json:"expectedEffectScope"`
	ObservedEffectScope      RuntimeEffectScope                       `json:"observedEffectScope"`
	Changed                  bool                                     `json:"changed"`
	RequestedTargetRefs      []string                                 `json:"requestedTargetRefs"`
	TargetRefs               []string                                 `json:"targetRefs"`
	BeforeHash               string                                   `json:"beforeHash,omitempty"`
	AfterHash                string                                   `json:"afterHash,omitempty"`
	Validation               *RuntimeValidationExecutionFeedback      `json:"validation,omitempty"`
	ValidationSummary        *RuntimeSemanticValidationReceiptSummary `json:"validationSummary,omitempty"`
	Diagnostic               *RuntimeSemanticExecutionDiagnostic      `json:"diagnostic"`
}

func (h RuntimeSemanticExecutionHistory) Clone() RuntimeSemanticExecutionHistory {
	h.Receipts = append([]RuntimeSemanticReceiptObservation(nil), h.Receipts...)
	for i := range h.Receipts {
		h.Receipts[i].BoundCoverageWorkItemIDs = append([]common.CoverageWorkItemID(nil), h.Receipts[i].BoundCoverageWorkItemIDs...)
		h.Receipts[i].TargetRefs = append([]string(nil), h.Receipts[i].TargetRefs...)
		h.Receipts[i].RequestedTargetRefs = append([]string(nil), h.Receipts[i].RequestedTargetRefs...)
		h.Receipts[i].Diagnostic = h.Receipts[i].Diagnostic.Clone()
		if h.Receipts[i].Validation != nil {
			v := h.Receipts[i].Validation.Clone()
			h.Receipts[i].Validation = &v
		}
		if h.Receipts[i].ValidationSummary != nil {
			v := h.Receipts[i].ValidationSummary.Clone()
			h.Receipts[i].ValidationSummary = &v
		}
	}
	return h
}

func StableRuntimeSemanticExecutionHistoryHash(h RuntimeSemanticExecutionHistory) string {
	h.Hash = ""
	data, _ := json.Marshal(h)
	hash := sha256.Sum256(data)
	return "runtime-semantic-execution-history:" + hex.EncodeToString(hash[:])
}

// BuildRuntimeSemanticExecutionHistory binds an already owner-projected bounded
// suffix. The shared value layer does not read receipts or select transitions.
func BuildRuntimeSemanticExecutionHistory(c RuntimeSemanticPlanRequestContext, m RuntimeSemanticPlanManifest, total int, receipts []RuntimeSemanticReceiptObservation) (RuntimeSemanticExecutionHistory, error) {
	if !RuntimeSemanticExecutionHistoryApplicable(c, m) {
		if total != 0 || len(receipts) != 0 {
			return RuntimeSemanticExecutionHistory{}, fmt.Errorf("receipt history is not applicable to this semantic stage")
		}
		return RuntimeSemanticExecutionHistory{}, nil
	}
	h := RuntimeSemanticExecutionHistory{
		WorkspaceID: c.WorkspaceID, RunID: c.RunID, DefinitionRevision: c.Definition.Revision,
		StartupInputHash: c.Definition.StartupInputHash, ManifestHash: m.Hash,
		SourceStateRevision: c.CoverageProgress.SourceStateRevision,
		TotalReceipts:       total, OmittedReceipts: total - len(receipts), Receipts: receipts,
	}.Clone()
	h.Hash = StableRuntimeSemanticExecutionHistoryHash(h)
	return h, h.Validate(c, m)
}

func (h RuntimeSemanticExecutionHistory) Validate(c RuntimeSemanticPlanRequestContext, m RuntimeSemanticPlanManifest) error {
	if !RuntimeSemanticExecutionHistoryApplicable(c, m) {
		if !reflect.DeepEqual(h, RuntimeSemanticExecutionHistory{}) {
			return fmt.Errorf("non-applicable semantic stage must not carry receipt history")
		}
		return nil
	}
	if h.WorkspaceID == "" || h.RunID == "" || h.DefinitionRevision == "" || h.StartupInputHash == "" || h.ManifestHash == "" ||
		h.WorkspaceID != c.WorkspaceID || h.RunID != c.RunID || h.DefinitionRevision != c.Definition.Revision ||
		h.StartupInputHash != c.Definition.StartupInputHash || h.ManifestHash != m.Hash || h.SourceStateRevision == 0 ||
		h.SourceStateRevision != c.CoverageProgress.SourceStateRevision || h.Hash != StableRuntimeSemanticExecutionHistoryHash(h) {
		return fmt.Errorf("semantic execution history scope, source revision or hash mismatch")
	}
	if h.TotalReceipts < 0 || h.OmittedReceipts < 0 || len(h.Receipts) > RuntimeSemanticExecutionHistoryLimit || h.TotalReceipts < len(h.Receipts) || h.TotalReceipts-h.OmittedReceipts != len(h.Receipts) {
		return fmt.Errorf("semantic execution history requires valid bounded receipt counts")
	}
	seedIDs := make(map[common.CoverageWorkItemID]bool, len(c.DefinitionSeed.CoverageItems))
	for _, item := range c.DefinitionSeed.CoverageItems {
		seedIDs[item.ID] = true
	}
	seen := make(map[string]map[uint64]bool)
	visibleSet := make(map[common.CoverageWorkItemID]bool)
	for _, id := range RuntimeSemanticVisibleCoverageWorkItemIDs(c, m) {
		visibleSet[id] = true
	}
	latestValidationSeq := make(map[common.CoverageWorkItemID]int)
	prevSeq := 0
	for _, r := range h.Receipts {
		descriptor, found := RuntimeOperationDescriptorForKind(r.OperationKind)
		if r.ReceiptSequence <= prevSeq || r.ReceiptSequence > h.TotalReceipts || r.DispatchID == "" || r.OperationID == "" || r.ReceiptRef == "" || r.ReceiptHash == "" || r.Fence == 0 ||
			!found || descriptor.OwnerModuleID != r.OwnerModuleID || !ValidRuntimeOperationOutcome(r.ObservedState) || !validSealedRuntimeEffectScope(r.ExpectedEffectScope) || !ValidRuntimeEffectScope(r.ObservedEffectScope) {
			return fmt.Errorf("semantic execution history has invalid receipt identity or observation")
		}
		prevSeq = r.ReceiptSequence
		if seen[r.ReceiptRef] == nil {
			seen[r.ReceiptRef] = make(map[uint64]bool)
		}
		if seen[r.ReceiptRef][r.Fence] {
			return fmt.Errorf("semantic execution history duplicates receipt")
		}
		seen[r.ReceiptRef][r.Fence] = true
		members := make(map[common.CoverageWorkItemID]bool)
		for _, id := range r.BoundCoverageWorkItemIDs {
			if !seedIDs[id] || members[id] {
				return fmt.Errorf("semantic execution history has foreign or duplicate bound CWI")
			}
			members[id] = true
			if (r.Validation != nil || r.ValidationSummary != nil) && visibleSet[id] {
				latestValidationSeq[id] = r.ReceiptSequence
			}
		}
		if r.Validation != nil && r.ValidationSummary != nil {
			return fmt.Errorf("semantic execution history receipt cannot carry both validation and validationSummary")
		}
		if r.Validation != nil {
			if err := r.Validation.Validate(); err != nil {
				return err
			}
		}
		if r.ValidationSummary != nil {
			if err := r.ValidationSummary.Validate(); err != nil {
				return err
			}
		}
		if r.Diagnostic != nil {
			if err := r.Diagnostic.Validate(r.OwnerModuleID); err != nil {
				return err
			}
		}
	}
	for _, r := range h.Receipts {
		if r.Validation == nil && r.ValidationSummary == nil {
			continue
		}
		needFull := false
		for _, id := range r.BoundCoverageWorkItemIDs {
			if visibleSet[id] && latestValidationSeq[id] == r.ReceiptSequence {
				needFull = true
				break
			}
		}
		if needFull && r.Validation == nil {
			return fmt.Errorf("latest validation receipt for visible CWI must retain full validation")
		}
		if !needFull && r.Validation != nil {
			return fmt.Errorf("out-of-scope or superseded validation receipt must carry summary only")
		}
		if !needFull && r.Diagnostic != nil && r.Diagnostic.ValidationDiagnostic != nil && len(r.Diagnostic.ValidationDiagnostic.FailureLocations) != 0 {
			return fmt.Errorf("out-of-scope or superseded validation receipt must omit raw failureLocations")
		}
	}
	data, err := json.Marshal(h)
	if err != nil || len(data) > RuntimeSemanticExecutionHistoryMaxBytes {
		return fmt.Errorf("semantic execution history exceeds bounded context capacity")
	}
	return nil
}
