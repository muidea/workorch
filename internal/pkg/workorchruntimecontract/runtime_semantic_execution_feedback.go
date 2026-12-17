package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/pkg/common"
)

const (
	RuntimeSemanticExecutionFeedbackMaxBytes     = 64 * 1024
	RuntimeValidationPriorInputRevisionsMaxCount = 8
)

type RuntimeValidationPriorInputRevision struct {
	TargetRefs []string `json:"targetRefs"`
	Reason     string   `json:"reason"`
}

// RuntimeExecutionFeedbackCapacityError preserves the rejected envelope's
// actual byte count. It is a deterministic input boundary, not missing facts,
// semantic uncertainty, a model retry or permission to omit an assertion.
type RuntimeExecutionFeedbackCapacityError struct{ ActualBytes, LimitBytes int }

func (e *RuntimeExecutionFeedbackCapacityError) Error() string {
	return fmt.Sprintf("semantic execution feedback bytes=%d exceed limit=%d", e.ActualBytes, e.LimitBytes)
}

func ValidateRuntimeExecutionFeedbackCapacity(values []RuntimeSemanticExecutionFeedback) error {
	data, err := json.Marshal(values)
	if err != nil {
		return err
	}
	if len(data) > RuntimeSemanticExecutionFeedbackMaxBytes {
		return &RuntimeExecutionFeedbackCapacityError{len(data), RuntimeSemanticExecutionFeedbackMaxBytes}
	}
	return nil
}

// RuntimeSemanticExecutionFeedback is a detached factual C4 value, not a
// second planning ledger. Its authority references come from the sealed repair
// obligation; execution references come from the matching committed receipt.
// Only applicable source-bound assertion bodies and the prior formal report
// travel here; unrelated logs, operation parameters and credit do not.
type RuntimeSemanticExecutionFeedback struct {
	PreviousInputReview *RuntimeValidationInputReviewFeedback `json:"previousInputReview,omitempty"`
	PriorInputRevisions []RuntimeValidationPriorInputRevision `json:"priorInputRevisions,omitempty"`
	WorkspaceID         common.WorkspaceID                    `json:"workspaceId"`
	RunID               common.RunID                          `json:"runId"`
	DefinitionRevision  string                                `json:"definitionRevision"`
	StartupInputHash    string                                `json:"startupInputHash"`
	ManifestHash        string                                `json:"manifestHash"`
	CoverageWorkItemID  common.CoverageWorkItemID             `json:"coverageWorkItemId"`
	FailedFocusID       string                                `json:"failedFocusId"`
	FailureSignature    string                                `json:"failureSignature"`
	OwnerModuleID       string                                `json:"ownerModuleId"`
	OperationKind       string                                `json:"operationKind"`
	EvidenceID          common.EvidenceRecordID               `json:"evidenceId"`
	EvidenceRevision    string                                `json:"evidenceRevision"`
	DispatchID          string                                `json:"dispatchId"`
	OperationID         string                                `json:"operationId"`
	ReceiptRef          string                                `json:"receiptRef"`
	ReceiptHash         string                                `json:"receiptHash"`
	Validation          *RuntimeValidationExecutionFeedback   `json:"validation"`
	Diagnostic          *RuntimeSemanticExecutionDiagnostic   `json:"diagnostic"`
	Hash                string                                `json:"hash"`
}

func (f RuntimeSemanticExecutionFeedback) Clone() RuntimeSemanticExecutionFeedback {
	f.Diagnostic = f.Diagnostic.Clone()
	if f.PreviousInputReview != nil {
		v := f.PreviousInputReview.Clone()
		f.PreviousInputReview = &v
	}
	if len(f.PriorInputRevisions) != 0 {
		cloned := make([]RuntimeValidationPriorInputRevision, len(f.PriorInputRevisions))
		for i, item := range f.PriorInputRevisions {
			cloned[i] = RuntimeValidationPriorInputRevision{
				TargetRefs: slices.Clone(item.TargetRefs),
				Reason:     item.Reason,
			}
		}
		f.PriorInputRevisions = cloned
	}
	if f.Validation != nil {
		v := f.Validation.Clone()
		f.Validation = &v
	}
	return f
}

func StableRuntimeSemanticExecutionFeedbackHash(f RuntimeSemanticExecutionFeedback) string {
	f.Hash = ""
	data, _ := json.Marshal(f)
	sum := sha256.Sum256(data)
	return "runtime-semantic-execution-feedback:" + hex.EncodeToString(sum[:])
}

// ValidateRuntimeSemanticExecutionFeedback requires exactly one causal fact
// per visible repair CWI. Coverage ordering and ordinary proof requests cannot
// receive unrelated historical failures. Missing/duplicate feedback is not an
// invitation for the provider to reconstruct it from a signature or prose.
func ValidateRuntimeSemanticExecutionFeedback(c RuntimeSemanticPlanRequestContext, m RuntimeSemanticPlanManifest) error {
	expected := map[common.CoverageWorkItemID]RuntimeSemanticValidationFailureRepair{}
	if c.PlanStep == RuntimeSemanticPlanStepProofBatch && m.FailureInputReview != nil {
		s := m.FailureInputReview
		if err := s.Validate(); err != nil {
			return err
		}
		f := s.Feedback
		if len(c.BatchCoverageWorkItemIDs) != 1 || c.BatchCoverageWorkItemIDs[0] != f.CoverageWorkItemID {
			return fmt.Errorf("failure input review batch scope mismatch")
		}
		expected[f.CoverageWorkItemID] = RuntimeSemanticValidationFailureRepair{FailedFocusID: f.FailedFocusID, FailureSignature: f.FailureSignature, TriggerOwnerModuleID: f.OwnerModuleID, TriggerOperationKind: f.OperationKind}
	} else if c.PlanStep == RuntimeSemanticPlanStepProofBatch {
		for _, obligation := range m.ProofObligations {
			if obligation.ValidationFailureRepair != nil && containsCoverageWorkItemID(c.BatchCoverageWorkItemIDs, obligation.CoverageWorkItemID) {
				expected[obligation.CoverageWorkItemID] = *obligation.ValidationFailureRepair
			}
		}
	}
	if len(c.ExecutionFeedback) != len(expected) {
		return fmt.Errorf("semantic execution feedback does not cover the exact repair batch")
	}
	if err := ValidateRuntimeExecutionFeedbackCapacity(c.ExecutionFeedback); err != nil {
		return err
	}
	for _, f := range c.ExecutionFeedback {
		if m.FailureInputReview != nil {
			expectedFeedback := m.FailureInputReview.Feedback.Clone()
			expectedFeedback.ManifestHash = m.Hash
			expectedFeedback.Hash = StableRuntimeSemanticExecutionFeedbackHash(expectedFeedback)
			if !reflect.DeepEqual(f, expectedFeedback) {
				return fmt.Errorf("failure input review feedback differs from sealed source")
			}
		}
		r, found := expected[f.CoverageWorkItemID]
		if !found || f.WorkspaceID != c.WorkspaceID || f.RunID != c.RunID || f.DefinitionRevision != c.Definition.Revision ||
			f.StartupInputHash != c.Definition.StartupInputHash || f.ManifestHash != m.Hash || f.FailedFocusID != r.FailedFocusID ||
			f.FailureSignature != r.FailureSignature || f.OwnerModuleID != r.TriggerOwnerModuleID || f.OperationKind != r.TriggerOperationKind {
			return fmt.Errorf("semantic execution feedback scope or repair origin mismatch")
		}
		descriptor, known := RuntimeOperationDescriptorForKind(f.OperationKind)
		if !known || descriptor.OwnerModuleID != f.OwnerModuleID || f.EvidenceID == "" || f.EvidenceRevision == "" ||
			f.DispatchID == "" || f.OperationID == "" || f.ReceiptRef == "" || f.ReceiptHash == "" || f.Hash != StableRuntimeSemanticExecutionFeedbackHash(f) {
			return fmt.Errorf("semantic execution feedback has incomplete or changed provenance")
		}
		if m.FailureInputReview == nil && f.PreviousInputReview != nil {
			return fmt.Errorf("previous input review is inapplicable outside failure input review")
		}
		if m.FailureInputReview == nil && len(f.PriorInputRevisions) != 0 {
			return fmt.Errorf("prior input revisions are inapplicable outside failure input review")
		}
		if err := validateRuntimeValidationPriorInputRevisions(f.PriorInputRevisions); err != nil {
			return err
		}
		if f.Validation != nil {
			if err := f.Validation.Validate(); err != nil {
				return err
			}
		}
		if f.Diagnostic == nil {
			return fmt.Errorf("semantic repair execution feedback requires the causal owner diagnostic")
		}
		if err := f.Diagnostic.Validate(f.OwnerModuleID); err != nil {
			return err
		}
		delete(expected, f.CoverageWorkItemID)
	}
	return nil
}

func validateRuntimeValidationPriorInputRevisions(entries []RuntimeValidationPriorInputRevision) error {
	if len(entries) > RuntimeValidationPriorInputRevisionsMaxCount {
		return fmt.Errorf("prior input revisions exceed capacity")
	}
	for _, entry := range entries {
		if len(entry.TargetRefs) == 0 || !slices.Equal(entry.TargetRefs, normalizeStrings(entry.TargetRefs)) {
			return fmt.Errorf("prior input revision requires non-empty canonical targetRefs")
		}
		if entry.Reason == "" || strings.TrimSpace(entry.Reason) != entry.Reason || !utf8.ValidString(entry.Reason) || len(entry.Reason) > RuntimeValidationInputReviewMaxReasonBytes {
			return fmt.Errorf("prior input revision requires valid bounded reason")
		}
	}
	return nil
}

// RuntimeValidationExecutionFeedback preserves bounded owner-reported check
// facts. A nil value explicitly means the receipt has no typed observation;
// locations/hashes alone never imply a complete assertion or an accepted DoD.
type RuntimeValidationExecutionFeedback struct {
	FailedSourceInputs []RuntimeValidationInputReviewFile `json:"failedSourceInputs,omitempty"`
	SourceInputFailure string                             `json:"sourceInputFailure,omitempty"`
	// New diagnostic observations never replace the original failed checks.
	DiagnosticComparisons    []RuntimeValidationDiagnosticComparison `json:"diagnosticComparisons,omitempty"`
	RecipeID                 string                                  `json:"recipeId,omitempty"`
	ObservationProtocolRef   string                                  `json:"observationProtocolRef,omitempty"`
	FailureDetailProtocolRef string                                  `json:"failureDetailProtocolRef,omitempty"`
	ExecutedChecks           []string                                `json:"executedChecks,omitempty"`
	PassedChecks             []string                                `json:"passedChecks,omitempty"`
	FailedChecks             []string                                `json:"failedChecks,omitempty"`
	SkippedChecks            []string                                `json:"skippedChecks,omitempty"`
	IncompleteChecks         []string                                `json:"incompleteChecks,omitempty"`
	CheckFailures            []RuntimeValidationCheckFailure         `json:"checkFailures,omitempty"`
	FailureDetailsIncomplete bool                                    `json:"failureDetailsIncomplete"`
	ChecksTruncated          bool                                    `json:"checksTruncated,omitempty"`
}

type RuntimeValidationDiagnosticComparison struct {
	StageID       string                                  `json:"stageId"`
	OriginStageID string                                  `json:"originStageId"`
	SourceRef     string                                  `json:"sourceRef"`
	ExitCode      int64                                   `json:"exitCode"`
	Reproduction  RuntimeValidationDiagnosticReproduction `json:"reproduction"`
}

func (f RuntimeValidationExecutionFeedback) Clone() RuntimeValidationExecutionFeedback {
	f.FailedSourceInputs = slices.Clone(f.FailedSourceInputs)
	f.DiagnosticComparisons = slices.Clone(f.DiagnosticComparisons)
	f.ExecutedChecks = slices.Clone(f.ExecutedChecks)
	f.PassedChecks = slices.Clone(f.PassedChecks)
	f.FailedChecks = slices.Clone(f.FailedChecks)
	f.SkippedChecks = slices.Clone(f.SkippedChecks)
	f.IncompleteChecks = slices.Clone(f.IncompleteChecks)
	f.CheckFailures = slices.Clone(f.CheckFailures)
	return f
}

func validateRuntimeValidationDiagnosticComparisons(comparisons []RuntimeValidationDiagnosticComparison) error {
	if len(comparisons) > RuntimeValidationExecutionMaxStages {
		return fmt.Errorf("diagnostic comparison capacity exceeded")
	}
	seen := map[string]bool{}
	for _, v := range comparisons {
		if !boundedValidationExecutionRef(v.StageID, 512) || !boundedValidationExecutionRef(v.OriginStageID, 512) || !boundedValidationExecutionRef(v.SourceRef, 512) || seen[v.SourceRef] || v.ExitCode < 0 || v.Reproduction.Validate() != nil || (v.Reproduction == ValidationReproductionAbsent) != (v.ExitCode == 0) || (v.Reproduction == ValidationReproductionDirectOrigin) != (v.StageID == v.OriginStageID) {
			return fmt.Errorf("invalid diagnostic comparison")
		}
		seen[v.SourceRef] = true
	}
	return nil
}

func (f RuntimeValidationExecutionFeedback) Validate() error {
	if err := validateRuntimeExecutionSourceInputs(f.FailedSourceInputs); err != nil {
		return err
	}
	if f.SourceInputFailure != "" && (!boundedValidationExecutionRef(f.SourceInputFailure, 512) || !f.FailureDetailsIncomplete || len(f.FailedSourceInputs) != 0) {
		return fmt.Errorf("failed source input omission must remain explicit and incomplete")
	}
	if err := validateRuntimeValidationDiagnosticComparisons(f.DiagnosticComparisons); err != nil {
		return err
	}
	for _, checks := range [][]string{f.ExecutedChecks, f.PassedChecks, f.FailedChecks, f.SkippedChecks, f.IncompleteChecks} {
		if len(checks) > RuntimeValidationFailureDetailLimit {
			return fmt.Errorf("validation feedback check inventory exceeds capacity")
		}
	}
	o := RuntimeValidationObservation{RecipeID: f.RecipeID, ObservationProtocolRef: f.ObservationProtocolRef,
		FailureDetailProtocolRef: f.FailureDetailProtocolRef, ExecutedChecks: f.ExecutedChecks, PassedChecks: f.PassedChecks,
		FailedChecks: f.FailedChecks, SkippedChecks: f.SkippedChecks, IncompleteChecks: f.IncompleteChecks, CheckFailures: f.CheckFailures}
	if err := o.ValidateFailureDetails(); err != nil {
		return err
	}
	canonical := ProjectRuntimeValidationExecutionFeedback(&o)
	if !f.FailureDetailsIncomplete && canonical.FailureDetailsIncomplete {
		return fmt.Errorf("validation feedback hides incomplete failure details")
	}
	canonical.FailureDetailsIncomplete, canonical.ChecksTruncated = f.FailureDetailsIncomplete, f.ChecksTruncated
	canonical.DiagnosticComparisons = slices.Clone(f.DiagnosticComparisons)
	canonical.FailedSourceInputs = slices.Clone(f.FailedSourceInputs)
	canonical.SourceInputFailure = f.SourceInputFailure
	if !reflect.DeepEqual(f, *canonical) {
		return fmt.Errorf("validation feedback is not canonical")
	}
	return nil
}
