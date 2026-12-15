package orchestrator

import (
	"context"
	"errors"
	"strings"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// evaluateRuntimePredecessorCarryover performs the one-shot, zero-LLM A1
// carryover verification when a restarted successor Run starts at revision 1.
func (m *Biz) evaluateRuntimePredecessorCarryover(ctx context.Context, currentRun *runmodel.Run, aggregate runtime.RuntimeAggregate) (runtime.RuntimeAggregate, bool, error) {
	if m == nil || currentRun == nil || currentRun.Lineage.PredecessorRunID == "" {
		return aggregate, false, nil
	}
	if aggregate.StateRevision != 1 || (aggregate.PredecessorCarryover != nil && aggregate.PredecessorCarryover.Phase == runtimecontract.RuntimePredecessorCarryoverPhaseCompleted) {
		return aggregate, false, nil
	}

	predecessorRun, readErr := (runSnapshotReader{hub: m.EventHub()}).Read(ctx, currentRun.WorkspaceID, currentRun.Lineage.PredecessorRunID)
	if readErr != nil {
		if errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded) {
			return runtime.RuntimeAggregate{}, false, readErr
		}
		return m.commitRuntimePredecessorCarryoverObservation(ctx, aggregate, runtime.RuntimePredecessorCarryoverObservation{
			PredecessorRunID: currentRun.Lineage.PredecessorRunID,
			SkippedItems:     carryoverSkippedAllForReason(aggregate.Facts.Coverage, "predecessor_unavailable", readErr.Error()),
		})
	}
	if predecessorRun == nil || predecessorRun.RuntimeState == nil {
		return m.commitRuntimePredecessorCarryoverObservation(ctx, aggregate, runtime.RuntimePredecessorCarryoverObservation{
			PredecessorRunID: currentRun.Lineage.PredecessorRunID,
			SkippedItems:     carryoverSkippedAllForReason(aggregate.Facts.Coverage, "predecessor_unavailable", "predecessor run runtime state is missing"),
		})
	}
	predecessorAggregate := runtime.RuntimeAggregate(*predecessorRun.RuntimeState)
	if err := predecessorAggregate.Validate(); err != nil {
		return m.commitRuntimePredecessorCarryoverObservation(ctx, aggregate, runtime.RuntimePredecessorCarryoverObservation{
			PredecessorRunID: currentRun.Lineage.PredecessorRunID,
			SkippedItems:     carryoverSkippedAllForReason(aggregate.Facts.Coverage, "predecessor_state_invalid", err.Error()),
		})
	}

	plan := runtime.PlanRuntimePredecessorCarryover(predecessorRun, currentRun, predecessorAggregate, aggregate)
	obs := runtime.RuntimePredecessorCarryoverObservation{
		PredecessorRunID:                plan.PredecessorRunID,
		PredecessorStateRevision:        plan.PredecessorStateRevision,
		PredecessorStateChangeSatisfied: plan.PredecessorStateChangeSatisfied,
		Candidates:                      plan.Candidates,
		SkippedItems:                    plan.SkippedItems,
	}
	if obs.PredecessorRunID == "" {
		obs.PredecessorRunID = currentRun.Lineage.PredecessorRunID
	}
	if plan.Request != nil && len(plan.Candidates) > 0 {
		req := plan.Request.Clone()
		obs.RequestID = req.RequestID
		obs.ReconciliationRequest = &req
		batch := m.queryRuntimeCarryoverBatch(ctx, req, plan.Candidates)
		obs.ReconciliationBatch = &batch
	}
	return m.commitRuntimePredecessorCarryoverObservation(ctx, aggregate, obs)
}

func (m *Biz) commitRuntimePredecessorCarryoverObservation(
	ctx context.Context,
	aggregate runtime.RuntimeAggregate,
	obs runtime.RuntimePredecessorCarryoverObservation,
) (runtime.RuntimeAggregate, bool, error) {
	result, err := m.submitRuntimeInternalEvent(ctx, runtime.RuntimeInternalEvent{
		Kind: runtime.RuntimeInternalEventPredecessorCarryoverObserved,
		Scope: runtime.RuntimeInternalEventScope{
			WorkspaceID: aggregate.Facts.WorkspaceID,
			RunID:       aggregate.Facts.RunID,
		},
		Authority: &runtime.RuntimeInternalAuthorityPayload{
			PredecessorCarryover: &obs,
		},
	})
	if err != nil {
		return runtime.RuntimeAggregate{}, false, err
	}
	return result.Aggregate, true, nil
}

func (m *Biz) queryRuntimeCarryoverBatch(
	ctx context.Context,
	request runtimecontract.RuntimeCWIReconciliationRequest,
	candidates []runtime.RuntimePredecessorCarryoverCandidate,
) runtimecontract.RuntimeCWIReconciliationBatch {
	batch := runtimecontract.RuntimeCWIReconciliationBatch{
		RequestID: request.RequestID, WorkspaceID: request.WorkspaceID, RunID: request.RunID,
		Generation: request.Generation, BindingSetHash: request.BindingSetHash,
	}
	byBindingID := make(map[string]runtime.RuntimePredecessorCarryoverCandidate, len(candidates))
	for _, cand := range candidates {
		byBindingID[cand.ReboundBinding.ID] = cand
	}

	var deliverableDirectory, internalDirectory string
	workspace, workspaceErr := (workspaceSnapshotReader{hub: m.EventHub()}).Read(ctx, request.WorkspaceID)
	if workspaceErr == nil && workspace != nil {
		deliverableDirectory = strings.TrimSpace(workspace.DeliverableDirectory)
		internalDirectory = strings.TrimSpace(workspace.InternalDirectory)
	}

	var shellMembers []runtimecontract.RuntimeCWIOwnerReconciliationRequest
	for _, binding := range request.Bindings {
		cand := byBindingID[binding.BindingID]
		for _, owner := range binding.OwnerModuleIDs {
			command := runtimecontract.RuntimeCWIOwnerReconciliationRequest{
				WorkspaceID: request.WorkspaceID, RunID: request.RunID, RequestID: request.RequestID,
				Generation: request.Generation, DefinitionRevision: request.DefinitionRevision,
				BindingSetHash: request.BindingSetHash, OwnerModuleID: owner, Binding: binding.Clone(),
				WorkspaceDeliverableDirectory: deliverableDirectory, WorkspaceInternalDirectory: internalDirectory,
				WorkspaceBaselineRevision: request.WorkspaceBaselineRevision, WorkspaceBaselineRef: request.WorkspaceBaselineRef,
				CarryoverSourceRunID: cand.OriginRunID,
			}
			if owner == runtimecontract.RuntimeModuleFile {
				command.ExpectedFileDigests = runtimecontract.CloneRuntimeCarryoverFileDigests(cand.ExpectedFileDigests)
			}
			if owner == runtimecontract.RuntimeModuleShell && workspaceErr == nil {
				if cand.ValidationSource == nil || cand.ValidationSourceReceiptHash == "" {
					batch.Observations = append(batch.Observations, unavailableRuntimeCWIReconciliationObservation(command, "binding has no predecessor validation result source", "validation_result_source_invalid"))
					continue
				}
				source := cand.ValidationSource.Clone()
				command.ValidationSource = &source
				command.ValidationSourceReceiptHash = cand.ValidationSourceReceiptHash
				shellMembers = append(shellMembers, command)
				continue
			}
			var observation runtimecontract.RuntimeCWIReconciliationObservation
			if workspaceErr != nil {
				observation = unavailableRuntimeCWIReconciliationObservation(command, "workspace owner snapshot is unavailable", "workspace_snapshot_unavailable")
			} else {
				var err error
				observation, err = queryRuntimeCWIReconciliationOwner(ctx, m.EventHub(), owner, command, request)
				if err != nil {
					observation = unavailableRuntimeCWIReconciliationObservation(command, err.Error(), "owner_observation_unavailable")
				}
			}
			batch.Observations = append(batch.Observations, observation)
		}
	}

	for len(shellMembers) > 0 {
		n := min(len(shellMembers), runtimecontract.RuntimeValidationExecutionMaxConsumers)
		members := shellMembers[:n]
		shellMembers = shellMembers[n:]
		if n == 1 {
			o, err := queryRuntimeCWIReconciliationOwner(ctx, m.EventHub(), runtimecontract.RuntimeModuleShell, members[0], request)
			if err != nil {
				o = unavailableRuntimeCWIReconciliationObservation(members[0], err.Error(), "owner_observation_unavailable")
			}
			batch.Observations = append(batch.Observations, o)
			continue
		}
		c := shellevents.QueryRuntimeCWIReconciliationBatchCommand{Request: request.Clone(), Members: members}
		values, err := queryShellReconciliationBatch(ctx, m.EventHub(), c)
		if err != nil {
			values = make([]runtimecontract.RuntimeCWIReconciliationObservation, 0, len(members))
			for _, member := range members {
				o, singleErr := queryRuntimeCWIReconciliationOwner(ctx, m.EventHub(), runtimecontract.RuntimeModuleShell, member, request)
				if singleErr != nil {
					o = unavailableRuntimeCWIReconciliationObservation(member, singleErr.Error(), "owner_observation_unavailable")
				}
				values = append(values, o)
			}
		}
		batch.Observations = append(batch.Observations, values...)
	}

	batch.Hash = runtimecontract.StableRuntimeCWIReconciliationBatchHash(batch)
	return batch
}

func carryoverSkippedAllForReason(coverage []runtimecontract.RuntimeCoverageItemFact, code, reason string) []runtimecontract.RuntimePredecessorCarryoverSkippedItem {
	ret := make([]runtimecontract.RuntimePredecessorCarryoverSkippedItem, 0, len(coverage))
	for _, row := range coverage {
		if row.ID == "" {
			continue
		}
		ret = append(ret, runtimecontract.RuntimePredecessorCarryoverSkippedItem{
			CoverageWorkItemID: row.ID,
			ReasonCode:         code,
			Reason:             reason,
		})
	}
	return ret
}
