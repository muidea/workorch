package runtime

import (
	"fmt"
	"slices"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// SemanticExecutionHistory projects the bounded suffix of the existing receipt
// ledger, including successful work from CWIs outside the current proof batch.
// Bound CWIs describe historical operation bindings, never accepted coverage.
// The aggregate comes from the owner's committed read/transition boundary. This
// projection checks its requested scope and exact receipt sources without
// re-admitting unrelated historical business results.
func SemanticExecutionHistory(a RuntimeAggregate, c runtimecontract.RuntimeSemanticPlanRequestContext, m runtimecontract.RuntimeSemanticPlanManifest) (runtimecontract.RuntimeSemanticExecutionHistory, error) {
	invalid := runtimecontract.RuntimeSemanticExecutionHistory{}
	if c.WorkspaceID != a.Facts.WorkspaceID || c.RunID != a.Facts.RunID || c.Definition.Revision != a.Definition.Revision || c.Definition.StartupInputHash != a.Definition.StartupInputHash ||
		c.DefinitionSeed.Hash != a.Facts.DefinitionSeed.Hash || a.SemanticPlanning.Manifest == nil || m.Hash != a.SemanticPlanning.Manifest.Hash ||
		c.CoverageProgress.SourceStateRevision > a.StateRevision || c.CoverageProgress.EvidenceRevision != a.Facts.EvidenceRevision {
		return invalid, fmt.Errorf("semantic execution history aggregate scope or source mismatch")
	}
	if err := m.Validate(); err != nil {
		return invalid, err
	}
	if err := c.CoverageProgress.Validate(c, m); err != nil {
		return invalid, err
	}
	if !runtimecontract.RuntimeSemanticExecutionHistoryApplicable(c, m) {
		return invalid, nil
	}
	type receiptIdentity struct {
		key   string
		fence uint64
	}
	type source struct {
		dispatch  runtimecontract.RuntimeDispatchRecord
		operation runtimecontract.RuntimeOperation
		execution runtimecontract.RuntimeOperationExecutionRecord
	}
	sources := make(map[receiptIdentity]source)
	dispatches := append([]runtimecontract.RuntimeDispatchRecord(nil), a.CompletedDispatches...)
	if a.ActiveDispatch != nil {
		dispatches = append(dispatches, *a.ActiveDispatch)
	}
	for _, d := range dispatches {
		for _, execution := range d.OperationExecutions {
			if execution.State != runtimecontract.OperationExecutionOwnerCommitted && execution.State != runtimecontract.OperationExecutionEvidenceCommitted {
				continue
			}
			op, found := candidateOperationByID(d.Candidate, execution.OperationID)
			if !found || d.WorkspaceID != c.WorkspaceID || d.RunID != c.RunID || d.Transaction.DefinitionRevision != c.Definition.Revision {
				return invalid, fmt.Errorf("semantic execution history sealed operation scope mismatch")
			}
			id := receiptIdentity{execution.ExecutionKey, execution.Fence}
			if _, exists := sources[id]; exists {
				return invalid, fmt.Errorf("semantic execution history has ambiguous receipt source")
			}
			sources[id] = source{d, op, execution}
		}
	}
	if len(sources) != len(a.OperationReceipts) {
		return invalid, fmt.Errorf("semantic execution history receipt/commit inventory mismatch")
	}
	visibleSet := make(map[common.CoverageWorkItemID]bool)
	for _, id := range runtimecontract.RuntimeSemanticVisibleCoverageWorkItemIDs(c, m) {
		visibleSet[id] = true
	}
	start := max(0, len(a.OperationReceipts)-runtimecontract.RuntimeSemanticExecutionHistoryLimit)
	var observations []runtimecontract.RuntimeSemanticReceiptObservation
	type pendingValidation struct {
		obsIndex int
		raw      *runtimecontract.RuntimeValidationObservation
		feedback *runtimecontract.RuntimeFeedback
		owner    string
	}
	var validations []pendingValidation
	latestValidationSeq := make(map[common.CoverageWorkItemID]int)
	for i, receipt := range a.OperationReceipts {
		s, found := sources[receiptIdentity{receipt.ExecutionKey, receipt.Fence}]
		hash := runtimecontract.StableRuntimeOperationReceiptHash(receipt)
		if !found || s.operation.ID != receipt.OperationID || s.execution.OwnerReceiptRef != "runtime-receipt/"+receipt.ExecutionKey || s.execution.OwnerReceiptHash != hash {
			return invalid, fmt.Errorf("semantic execution history receipt preimage mismatch")
		}
		if i < start {
			continue
		}
		descriptor, found := runtimecontract.RuntimeOperationDescriptorForKind(s.operation.Kind)
		if !found {
			return invalid, fmt.Errorf("semantic execution history operation has no owner descriptor")
		}
		diagnostic, err := runtimecontract.ProjectRuntimeSemanticExecutionDiagnostic(receipt.Feedback, descriptor.OwnerModuleID)
		if err != nil {
			return invalid, err
		}
		seq := i + 1
		var ids []common.CoverageWorkItemID
		for _, binding := range s.dispatch.CoverageBindings {
			if slices.Contains(s.operation.BindingRefs, binding.ID) && !slices.Contains(ids, binding.CoverageWorkItemID) {
				ids = append(ids, binding.CoverageWorkItemID)
				if receipt.Evidence.Validation != nil && visibleSet[binding.CoverageWorkItemID] {
					latestValidationSeq[binding.CoverageWorkItemID] = seq
				}
			}
		}
		if receipt.Evidence.Validation != nil {
			validations = append(validations, pendingValidation{
				obsIndex: len(observations),
				raw:      receipt.Evidence.Validation,
				feedback: receipt.Feedback,
				owner:    descriptor.OwnerModuleID,
			})
		}
		observations = append(observations, runtimecontract.RuntimeSemanticReceiptObservation{
			ReceiptSequence: seq, DispatchID: s.dispatch.ID, OperationID: s.operation.ID, OperationKind: s.operation.Kind, OwnerModuleID: descriptor.OwnerModuleID,
			ReceiptRef: s.execution.OwnerReceiptRef, ReceiptHash: hash, Fence: receipt.Fence, BoundCoverageWorkItemIDs: ids,
			ObservedState: receipt.Outcome, ObservedEffectScope: receipt.ObservedEffectScope, Changed: receipt.Changed,
			ExpectedEffectScope: s.execution.ExpectedEffectScope, RequestedTargetRefs: append([]string(nil), s.operation.TargetRefs...), Diagnostic: diagnostic,
			TargetRefs: append([]string(nil), receipt.TargetRefs...), BeforeHash: receipt.BeforeHash, AfterHash: receipt.AfterHash,
		})
	}
	for _, pv := range validations {
		obs := &observations[pv.obsIndex]
		keepFull := false
		for _, id := range obs.BoundCoverageWorkItemIDs {
			if visibleSet[id] && latestValidationSeq[id] == obs.ReceiptSequence {
				keepFull = true
				break
			}
		}
		if keepFull {
			obs.Validation = runtimecontract.ProjectRuntimeValidationExecutionFeedback(pv.raw)
		} else {
			obs.ValidationSummary = runtimecontract.ProjectRuntimeSemanticValidationReceiptSummary(pv.raw)
			diag, diagErr := runtimecontract.ProjectRuntimeSemanticExecutionDiagnosticSummary(pv.feedback, pv.owner)
			if diagErr != nil {
				return invalid, diagErr
			}
			obs.Diagnostic = diag
		}
	}
	return runtimecontract.BuildRuntimeSemanticExecutionHistory(c, m, len(a.OperationReceipts), observations)
}
