package llm

import (
	"fmt"
	"reflect"
	"strings"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const semanticWorkContextRef = "C3.workContext"
const semanticSharedWorkInstruction = " For contextEncoding=semantic/shared-work, workContext is the C3.semantic-authority work context; content.Snapshots carries TargetRef and resolved Content via C3.semantic-shared-files.sharedFiles and C3.semantic-authority.sharedFileRefs (joined by index and matching TargetRef with content.SnapshotObservations for every original snapshot metadata field; C4.workContextRef points to C3.workContext). When present, content.reviewSnapshots (similarly resolved via C3.semantic-shared-files.sharedFiles and C3.semantic-authority.sharedFileRefs and joined by index/TargetRef with content.reviewSnapshotObservations) provides read-only current after-content for excluded targets modified by the immediately preceding round solely for previousRoundReview and changeReview; those targets remain write-excluded in excludedTargetRefs. Each prior-round target contains either its full value or receiptSequence referencing the same dispatch in C4.executionHistory.receipts; expand that receipt to operationId, targetRefs, receiptRef/hash, beforeHash, afterHash and changed. No history, original requirement or current resource content is omitted by these exact local references."

// This wire-only view is lossless. A receiptSequence is a local reference to
// C4.executionHistory.receipts, never an owner receipt or authority substitute.
type runtimeSemanticWorkProjection struct {
	Content                   *rc.RuntimeImplementationWorkContent `json:"content"`
	PriorRounds               []runtimeSemanticWorkRoundProjection `json:"priorRounds"`
	RepeatedWorkPriorOrdinals []int                                `json:"repeatedWorkPriorOrdinals,omitempty"`
	Intent                    *rc.RuntimeImplementationIntent      `json:"intent,omitempty"`
}

type runtimeSemanticWorkRoundProjection struct {
	Ordinal        int                                   `json:"ordinal"`
	DispatchID     string                                `json:"dispatchId"`
	ReceiptSetHash string                                `json:"receiptSetHash"`
	Targets        []runtimeSemanticWorkTargetProjection `json:"targets"`
	Intent         *rc.RuntimeImplementationIntent       `json:"intent,omitempty"`
}

type runtimeSemanticWorkTargetProjection struct {
	ReceiptSequence int                           `json:"receiptSequence,omitempty"`
	Value           *rc.RuntimeSemanticWorkTarget `json:"value,omitempty"`
}

func semanticWorkTargetFromReceipt(r rc.RuntimeSemanticReceiptObservation) rc.RuntimeSemanticWorkTarget {
	return rc.RuntimeSemanticWorkTarget{OperationID: r.OperationID, TargetRefs: r.TargetRefs,
		ReceiptRef: r.ReceiptRef, ReceiptHash: r.ReceiptHash, BeforeHash: r.BeforeHash, AfterHash: r.AfterHash, Changed: r.Changed}
}

func compactSemanticWorkContext(c *rc.RuntimeSemanticWorkContext, h rc.RuntimeSemanticExecutionHistory) *runtimeSemanticWorkProjection {
	if c == nil {
		return nil
	}
	c = c.Clone()
	v := &runtimeSemanticWorkProjection{
		Content:                   c.Content,
		RepeatedWorkPriorOrdinals: append([]int(nil), c.RepeatedWorkPriorOrdinals...),
		Intent:                    c.Intent,
	}
	if c.PriorRounds != nil {
		v.PriorRounds = make([]runtimeSemanticWorkRoundProjection, len(c.PriorRounds))
	}
	for n, round := range c.PriorRounds {
		r := runtimeSemanticWorkRoundProjection{Ordinal: round.Ordinal, DispatchID: round.DispatchID, ReceiptSetHash: round.ReceiptSetHash, Intent: round.Intent}
		if round.Targets != nil {
			r.Targets = make([]runtimeSemanticWorkTargetProjection, len(round.Targets))
		}
		for j, target := range round.Targets {
			value := target
			t := runtimeSemanticWorkTargetProjection{Value: &value}
			matches, sequence := 0, 0
			for _, receipt := range h.Receipts {
				if receipt.DispatchID == round.DispatchID && reflect.DeepEqual(target, semanticWorkTargetFromReceipt(receipt)) {
					matches++
					sequence = receipt.ReceiptSequence
				}
			}
			if matches == 1 && sequence > 0 {
				t = runtimeSemanticWorkTargetProjection{ReceiptSequence: sequence}
			}
			r.Targets[j] = t
		}
		v.PriorRounds[n] = r
	}
	return v
}

func expandSemanticWorkContext(v *runtimeSemanticWorkProjection, h rc.RuntimeSemanticExecutionHistory) (*rc.RuntimeSemanticWorkContext, error) {
	if v == nil {
		return nil, nil
	}
	c := &rc.RuntimeSemanticWorkContext{
		Content:                   v.Content.Clone(),
		RepeatedWorkPriorOrdinals: append([]int(nil), v.RepeatedWorkPriorOrdinals...),
		Intent:                    v.Intent.Clone(),
	}
	if v.PriorRounds != nil {
		c.PriorRounds = make([]rc.RuntimeSemanticWorkRound, len(v.PriorRounds))
	}
	for n, round := range v.PriorRounds {
		r := rc.RuntimeSemanticWorkRound{Ordinal: round.Ordinal, DispatchID: round.DispatchID, ReceiptSetHash: round.ReceiptSetHash, Intent: round.Intent.Clone()}
		if round.Targets != nil {
			r.Targets = make([]rc.RuntimeSemanticWorkTarget, len(round.Targets))
		}
		for j, target := range round.Targets {
			if target.ReceiptSequence == 0 && target.Value != nil {
				r.Targets[j] = *target.Value
				continue
			}
			if target.ReceiptSequence <= 0 || target.Value != nil {
				return nil, fmt.Errorf("semantic work target requires exactly one inline value or local receipt reference")
			}
			matches := 0
			for _, receipt := range h.Receipts {
				if receipt.ReceiptSequence == target.ReceiptSequence && receipt.DispatchID == round.DispatchID {
					matches++
					r.Targets[j] = semanticWorkTargetFromReceipt(receipt)
				}
			}
			if matches != 1 {
				return nil, fmt.Errorf("semantic work local receipt reference is missing, ambiguous or outside the original dispatch")
			}
		}
		c.PriorRounds[n] = r
	}
	return c.Clone(), nil
}

func runtimeSemanticSharedWorkOutputInstruction(c rc.RuntimeSemanticPlanRequestContext, m rc.RuntimeSemanticPlanManifest) string {
	if runtimeSemanticVisibleWorkContext(c, m) == nil {
		return runtimeSemanticOutputInstruction(c, m)
	}
	return strings.ReplaceAll(runtimeSemanticOutputInstruction(c, m), "C4 workContext", "C3 workContext") + semanticSharedWorkInstruction
}

const semanticExecutionHistoryValidationRefRule = "executionHistoryValidationRefs replace null executionFeedback[feedbackIndex].validation in C4 using exact same-request validation in executionHistory.receipts[historyIndex] when receiptRef and receiptHash match identically. Restore before verifying causal feedback integrity."

func compactSemanticExecutionHistoryValidationRefs(tail *runtimeSemanticTailProjection) {
	if tail == nil || len(tail.ExecutionFeedback) == 0 || len(tail.ExecutionHistory.Receipts) == 0 {
		return
	}
	feedback := make([]rc.RuntimeSemanticExecutionFeedback, len(tail.ExecutionFeedback))
	for i, item := range tail.ExecutionFeedback {
		feedback[i] = item.Clone()
	}
	var refs []runtimeSemanticExecutionHistoryValidationRef
	for fi := range feedback {
		f := &feedback[fi]
		if f.Validation == nil || f.ReceiptRef == "" || f.ReceiptHash == "" {
			continue
		}
		for hi, r := range tail.ExecutionHistory.Receipts {
			if r.ReceiptRef == f.ReceiptRef && r.ReceiptHash == f.ReceiptHash && r.Validation != nil && reflect.DeepEqual(r.Validation, f.Validation) {
				refs = append(refs, runtimeSemanticExecutionHistoryValidationRef{
					FeedbackIndex: fi,
					HistoryIndex:  hi,
					ReceiptRef:    f.ReceiptRef,
					ReceiptHash:   f.ReceiptHash,
				})
				f.Validation = nil
				break
			}
		}
	}
	if len(refs) == 0 {
		return
	}
	tail.ExecutionFeedback = feedback
	tail.ExecutionHistoryValidationRefs = refs
	tail.ExecutionHistoryValidationRefRule = semanticExecutionHistoryValidationRefRule
}

func expandSemanticExecutionHistoryValidationRefs(tail *runtimeSemanticTailProjection) error {
	if tail == nil {
		return nil
	}
	if len(tail.ExecutionHistoryValidationRefs) == 0 {
		if tail.ExecutionHistoryValidationRefRule != "" {
			return fmt.Errorf("semantic execution history validation ref rule requires non-empty references")
		}
		return nil
	}
	if tail.ExecutionHistoryValidationRefRule != semanticExecutionHistoryValidationRefRule {
		return fmt.Errorf("semantic execution history validation ref rule mismatch")
	}
	lastFeedback := -1
	for _, ref := range tail.ExecutionHistoryValidationRefs {
		if ref.FeedbackIndex < 0 || ref.FeedbackIndex >= len(tail.ExecutionFeedback) || ref.FeedbackIndex <= lastFeedback {
			return fmt.Errorf("semantic execution history validation ref feedback index %d is invalid or unordered", ref.FeedbackIndex)
		}
		if ref.HistoryIndex < 0 || ref.HistoryIndex >= len(tail.ExecutionHistory.Receipts) {
			return fmt.Errorf("semantic execution history validation ref history index %d is out of range", ref.HistoryIndex)
		}
		if ref.ReceiptRef == "" || ref.ReceiptHash == "" {
			return fmt.Errorf("semantic execution history validation ref requires receiptRef and receiptHash")
		}
		f := &tail.ExecutionFeedback[ref.FeedbackIndex]
		r := tail.ExecutionHistory.Receipts[ref.HistoryIndex]
		if f.Validation != nil || f.ReceiptRef != ref.ReceiptRef || f.ReceiptHash != ref.ReceiptHash {
			return fmt.Errorf("semantic execution history validation ref feedback slot mismatch at index %d", ref.FeedbackIndex)
		}
		if r.ReceiptRef != ref.ReceiptRef || r.ReceiptHash != ref.ReceiptHash || r.Validation == nil {
			return fmt.Errorf("semantic execution history validation ref source receipt mismatch at index %d", ref.HistoryIndex)
		}
		v := r.Validation.Clone()
		f.Validation = &v
		lastFeedback = ref.FeedbackIndex
	}
	return nil
}
