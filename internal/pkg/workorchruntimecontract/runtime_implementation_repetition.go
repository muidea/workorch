package workorchruntimecontract

import "slices"

// RuntimeImplementationRepeatedWorkStates counts visits to the same COMPLETE
// resource state in the original CWI. It is not a count of successful effects,
// semantic progress, or consecutive partial reviews. A new revision, request,
// focus, explanation or process cannot erase an earlier visit. Only completed
// rounds participate; receipt validity is independently checked by the ledger.
// This conservative cycle guard cannot detect semantic wheel-spinning through
// different states; the original provider/token/capability budgets still apply.
func RuntimeImplementationRepeatedWorkStates(preview RuntimeImplementationWorkScopePreview, rounds []RuntimeImplementationWorkRound) int {
	if preview.Observation == nil || preview.Observation.Content == nil {
		return 0
	}
	count := 0
	for _, round := range rounds {
		if round.WorkspaceID != preview.Request.WorkspaceID || round.RunID != preview.Request.RunID || round.CoverageWorkItemID != preview.Request.CoverageWorkItemID || round.PolicyHash != StableRuntimeImplementationWorkPolicyHash(round.ScopeRequest.Policy) || round.CompletedReceiptSetHash == "" || round.FailedReceiptHash != "" || round.ScopeObservation == nil || round.ScopeObservation.Content == nil {
			continue
		}
		if preview.Request.Policy.OwnerModuleID == round.ScopeRequest.Policy.OwnerModuleID && sameImplementationResourceState(*preview.Observation.Content, *round.ScopeObservation.Content) {
			count++
		}
	}
	return count
}

// RuntimeImplementationRepeatedWorkOrdinals returns the sorted unique positive
// completed round ordinals for the same CWI whose complete resource state
// matches preview, preserving bounded oscillation visibility in C3 without adding
// any cumulative round limit.
func RuntimeImplementationRepeatedWorkOrdinals(preview RuntimeImplementationWorkScopePreview, rounds []RuntimeImplementationWorkRound) []int {
	if preview.Observation == nil || preview.Observation.Content == nil {
		return nil
	}
	var ordinals []int
	for _, round := range rounds {
		if round.Ordinal <= 0 ||
			round.WorkspaceID != preview.Request.WorkspaceID ||
			round.RunID != preview.Request.RunID ||
			round.CoverageWorkItemID != preview.Request.CoverageWorkItemID ||
			round.PolicyHash != StableRuntimeImplementationWorkPolicyHash(round.ScopeRequest.Policy) ||
			round.CompletedReceiptSetHash == "" ||
			round.FailedReceiptHash != "" ||
			round.ScopeObservation == nil ||
			round.ScopeObservation.Content == nil {
			continue
		}
		if preview.Request.Policy.OwnerModuleID == round.ScopeRequest.Policy.OwnerModuleID && sameImplementationResourceState(*preview.Observation.Content, *round.ScopeObservation.Content) {
			ordinals = append(ordinals, round.Ordinal)
		}
	}
	if len(ordinals) == 0 {
		return nil
	}
	slices.Sort(ordinals)
	return slices.Compact(ordinals)
}

// RuntimeImplementationUnverifiedEffectRounds counts consecutive ordinary
// implementation_effect purpose choices for preview.Request.CoverageWorkItemID
// since the latest terminal_proof choice or failure-backed reopen watermark.
// Protected InputRevision rounds and disabled checkpoints
// (MaxUnverifiedEffectRounds <= 0) always return 0, and every terminal_proof or
// failure-backed reopen resets the counter to zero so long incremental tasks
// remain unbounded across validated waves.
func RuntimeImplementationUnverifiedEffectRounds(
	preview RuntimeImplementationWorkScopePreview,
	rounds []RuntimeImplementationWorkRound,
	choices []RuntimeImplementationWorkPurposeChoice,
	reopens []RuntimeImplementationWorkReopen,
) int {
	if preview.Request.InputRevision != nil || preview.Request.Policy.MaxUnverifiedEffectRounds <= 0 {
		return 0
	}
	cwi := preview.Request.CoverageWorkItemID
	if cwi == "" {
		return 0
	}
	watermark := 0
	for _, reopen := range reopens {
		if reopen.CoverageWorkItemID == cwi && reopen.AfterPurposeChoiceCount > watermark {
			watermark = reopen.AfterPurposeChoiceCount
		}
	}
	if watermark > len(choices) {
		watermark = len(choices)
	}
	inputRevisionScopeReqIDs := make(map[string]bool)
	for _, round := range rounds {
		if round.CoverageWorkItemID == cwi && round.ScopeRequest.InputRevision != nil && round.ScopeRequest.RequestID != "" {
			inputRevisionScopeReqIDs[round.ScopeRequest.RequestID] = true
		}
	}
	count := 0
	for _, choice := range choices[watermark:] {
		if choice.CoverageWorkItemID != cwi {
			continue
		}
		if choice.Purpose == RuntimeImplementationWorkPurposeTerminal {
			count = 0
			continue
		}
		if choice.Purpose == RuntimeImplementationWorkPurposeEffect && !inputRevisionScopeReqIDs[choice.ScopeRequestID] {
			count++
		}
	}
	return count
}

func sameTargetSnapshots(a, b []TargetSnapshot) bool {
	return slices.EqualFunc(a, b, func(a, b TargetSnapshot) bool {
		return a.TargetRef == b.TargetRef && a.Content == b.Content && a.Size == b.Size && a.ContentHash == b.ContentHash
	})
}

func sameImplementationResourceState(a, b RuntimeImplementationWorkContent) bool {
	// Observed tree revisions intentionally differ after a real successor write.
	// Compare original target identities and FULL bytes, not revision-sensitive
	// content hashes or a model's assertion of progress. The complete target set
	// defines the physical scope within this owner/CWI; declaration/selector names
	// and method limits must not erase a visit. Original source hashes remain
	// independently validated by the work ledger and each transaction.
	return sameTargetSnapshots(a.Snapshots, b.Snapshots) && sameTargetSnapshots(a.ReviewSnapshots, b.ReviewSnapshots)
}
