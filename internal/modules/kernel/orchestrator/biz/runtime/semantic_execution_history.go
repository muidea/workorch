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
	relevantTargets := make(map[string]bool)
	addTarget := func(ref string) {
		if ref != "" {
			relevantTargets[ref] = true
		}
	}
	for _, obligation := range m.ProofObligations {
		if !visibleSet[obligation.CoverageWorkItemID] {
			continue
		}
		if work := obligation.ImplementationWork; work != nil {
			for _, ref := range work.Scope.Selection.TargetRefs {
				addTarget(ref)
			}
			for _, ref := range work.Scope.Selection.CandidateTargetRefs {
				addTarget(ref)
			}
			for _, ref := range work.ExcludedTargetRefs {
				addTarget(ref)
			}
			for _, ref := range work.SelectedDependencyTargetRefs {
				addTarget(ref)
			}
			if work.Scope.Request.InputRevision != nil {
				for _, ref := range work.Scope.Request.InputRevision.InputTargetRefs {
					addTarget(ref)
				}
			}
			if work.Scope.Content != nil {
				for _, snap := range work.Scope.Content.Snapshots {
					addTarget(snap.TargetRef)
				}
				for _, snap := range work.Scope.Content.ReviewSnapshots {
					addTarget(snap.TargetRef)
				}
			}
		}
		if req := obligation.ValidationProofRequirement; req != nil {
			for _, catalog := range m.OwnerCatalogs {
				for _, surface := range catalog.ValidationSurfaces {
					for _, binding := range surface.ProofRequirementBindings {
						if binding.RequirementHash != req.Hash || binding.InputReview == nil {
							continue
						}
						for _, f := range binding.InputReview.Files {
							addTarget(f.TargetRef)
						}
					}
				}
			}
		}
		if repair := obligation.ValidationFailureRepair; repair != nil {
			for _, ref := range repair.RepairDeclarationTargetSelectorCandidateRefs {
				addTarget(ref)
			}
		}
	}
	if c.WorkContext != nil && c.WorkContext.Content != nil {
		for _, snap := range c.WorkContext.Content.Snapshots {
			addTarget(snap.TargetRef)
		}
		for _, snap := range c.WorkContext.Content.ReviewSnapshots {
			addTarget(snap.TargetRef)
		}
	}
	var allObservations []runtimecontract.RuntimeSemanticReceiptObservation
	type pendingValidation struct {
		obsIndex int
		raw      *runtimecontract.RuntimeValidationObservation
		feedback *runtimecontract.RuntimeFeedback
		owner    string
	}
	var allValidations []pendingValidation
	for i, receipt := range a.OperationReceipts {
		s, found := sources[receiptIdentity{receipt.ExecutionKey, receipt.Fence}]
		hash := runtimecontract.StableRuntimeOperationReceiptHash(receipt)
		if !found || s.operation.ID != receipt.OperationID || s.execution.OwnerReceiptRef != "runtime-receipt/"+receipt.ExecutionKey || s.execution.OwnerReceiptHash != hash {
			return invalid, fmt.Errorf("semantic execution history receipt preimage mismatch")
		}
		var ids []common.CoverageWorkItemID
		relevant := false
		for _, binding := range s.dispatch.CoverageBindings {
			if slices.Contains(s.operation.BindingRefs, binding.ID) && !slices.Contains(ids, binding.CoverageWorkItemID) {
				ids = append(ids, binding.CoverageWorkItemID)
				if visibleSet[binding.CoverageWorkItemID] {
					relevant = true
				}
			}
		}
		if !relevant && len(relevantTargets) > 0 {
			for _, ref := range receipt.TargetRefs {
				if relevantTargets[ref] {
					relevant = true
					break
				}
			}
		}
		if !relevant && len(relevantTargets) > 0 {
			for _, ref := range s.operation.TargetRefs {
				if relevantTargets[ref] {
					relevant = true
					break
				}
			}
		}
		if !relevant {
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
		if receipt.Evidence.Validation != nil {
			allValidations = append(allValidations, pendingValidation{
				obsIndex: len(allObservations),
				raw:      receipt.Evidence.Validation,
				feedback: receipt.Feedback,
				owner:    descriptor.OwnerModuleID,
			})
		}
		allObservations = append(allObservations, runtimecontract.RuntimeSemanticReceiptObservation{
			ReceiptSequence: seq, DispatchID: s.dispatch.ID, OperationID: s.operation.ID, OperationKind: s.operation.Kind, OwnerModuleID: descriptor.OwnerModuleID,
			ReceiptRef: s.execution.OwnerReceiptRef, ReceiptHash: hash, Fence: receipt.Fence, BoundCoverageWorkItemIDs: ids,
			ObservedState: receipt.Outcome, ObservedEffectScope: receipt.ObservedEffectScope, Changed: receipt.Changed,
			ExpectedEffectScope: s.execution.ExpectedEffectScope, RequestedTargetRefs: append([]string(nil), s.operation.TargetRefs...), Diagnostic: diagnostic,
			TargetRefs: append([]string(nil), receipt.TargetRefs...), BeforeHash: receipt.BeforeHash, AfterHash: receipt.AfterHash,
		})
	}
	start := max(0, len(allObservations)-runtimecontract.RuntimeSemanticExecutionHistoryLimit)
	observations := allObservations[start:]
	latestValidationSeq := make(map[common.CoverageWorkItemID]int)
	for _, pv := range allValidations {
		if pv.obsIndex < start {
			continue
		}
		obs := &observations[pv.obsIndex-start]
		for _, id := range obs.BoundCoverageWorkItemIDs {
			if visibleSet[id] {
				latestValidationSeq[id] = obs.ReceiptSequence
			}
		}
	}
	for _, pv := range allValidations {
		if pv.obsIndex < start {
			continue
		}
		obs := &observations[pv.obsIndex-start]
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
