package orchestrator

import (
	"context"
	"errors"
	"strings"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const maxPredecessorCarryoverWalkDepth = 16

// evaluateRuntimePredecessorCarryover performs the one-shot, zero-LLM A1
// carryover verification when a restarted successor Run starts at revision 1.
func (m *Biz) evaluateRuntimePredecessorCarryover(ctx context.Context, currentRun *runmodel.Run, aggregate runtime.RuntimeAggregate) (runtime.RuntimeAggregate, bool, error) {
	if m == nil || currentRun == nil || currentRun.Lineage.PredecessorRunID == "" {
		return aggregate, false, nil
	}
	if aggregate.StateRevision != 1 || (aggregate.PredecessorCarryover != nil && aggregate.PredecessorCarryover.Phase == runtimecontract.RuntimePredecessorCarryoverPhaseCompleted) {
		return aggregate, false, nil
	}

	predecessorRun, predecessorAggregate, immediateFailure, err := m.resolveCarryoverPredecessorRun(ctx, currentRun)
	if err != nil {
		return runtime.RuntimeAggregate{}, false, err
	}
	if immediateFailure != nil {
		return m.commitRuntimePredecessorCarryoverObservation(ctx, aggregate, *immediateFailure)
	}

	plan := runtime.PlanRuntimePredecessorCarryover(predecessorRun, currentRun, predecessorAggregate, aggregate)
	obs := runtime.RuntimePredecessorCarryoverObservation{
		PredecessorRunID:                   plan.PredecessorRunID,
		PredecessorStateRevision:           plan.PredecessorStateRevision,
		PredecessorStateChangeSatisfied:    plan.PredecessorStateChangeSatisfied,
		PredecessorStateChangeSourceCWIIDs: plan.PredecessorStateChangeSourceCWIIDs,
		Candidates:                         plan.Candidates,
		SkippedItems:                       plan.SkippedItems,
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

func (m *Biz) resolveCarryoverPredecessorRun(
	ctx context.Context,
	currentRun *runmodel.Run,
) (*runmodel.Run, runtime.RuntimeAggregate, *runtime.RuntimePredecessorCarryoverObservation, error) {
	reader := runSnapshotReader{hub: m.EventHub()}
	immediateID := currentRun.Lineage.PredecessorRunID
	candidateRun, readErr := reader.Read(ctx, currentRun.WorkspaceID, immediateID)
	if readErr != nil {
		if errors.Is(readErr, context.Canceled) || errors.Is(readErr, context.DeadlineExceeded) {
			return nil, runtime.RuntimeAggregate{}, nil, readErr
		}
		obs := runtime.RuntimePredecessorCarryoverObservation{
			PredecessorRunID: immediateID,
			SkippedItems:     carryoverSkippedAllForReason(nil, "predecessor_unavailable", readErr.Error()),
		}
		if currentRun.RuntimeState != nil {
			obs.SkippedItems = carryoverSkippedAllForReason(currentRun.RuntimeState.Facts.Coverage, "predecessor_unavailable", readErr.Error())
		}
		return nil, runtime.RuntimeAggregate{}, &obs, nil
	}
	if candidateRun == nil || candidateRun.RuntimeState == nil {
		var cov []runtimecontract.RuntimeCoverageItemFact
		if currentRun.RuntimeState != nil {
			cov = currentRun.RuntimeState.Facts.Coverage
		}
		obs := runtime.RuntimePredecessorCarryoverObservation{
			PredecessorRunID: immediateID,
			SkippedItems:     carryoverSkippedAllForReason(cov, "predecessor_unavailable", "predecessor run runtime state is missing"),
		}
		return nil, runtime.RuntimeAggregate{}, &obs, nil
	}
	candidateAgg := runtime.RuntimeAggregate(*candidateRun.RuntimeState)
	if err := candidateAgg.Validate(); err != nil {
		var cov []runtimecontract.RuntimeCoverageItemFact
		if currentRun.RuntimeState != nil {
			cov = currentRun.RuntimeState.Facts.Coverage
		}
		obs := runtime.RuntimePredecessorCarryoverObservation{
			PredecessorRunID: immediateID,
			SkippedItems:     carryoverSkippedAllForReason(cov, "predecessor_state_invalid", err.Error()),
		}
		return nil, runtime.RuntimeAggregate{}, &obs, nil
	}

	visited := map[common.RunID]struct{}{
		currentRun.ID:   {},
		candidateRun.ID: {},
	}
	for depth := 0; depth < maxPredecessorCarryoverWalkDepth && isZeroProgressCarryoverPredecessor(candidateRun, currentRun, candidateAgg); depth++ {
		nextID := candidateRun.Lineage.PredecessorRunID
		if nextID == "" {
			break
		}
		if _, seen := visited[nextID]; seen {
			break
		}
		visited[nextID] = struct{}{}
		ancestorRun, err := reader.Read(ctx, currentRun.WorkspaceID, nextID)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, runtime.RuntimeAggregate{}, nil, err
			}
			break
		}
		if ancestorRun == nil || ancestorRun.RuntimeState == nil {
			break
		}
		ancestorAgg := runtime.RuntimeAggregate(*ancestorRun.RuntimeState)
		if ancestorAgg.Validate() != nil {
			break
		}
		if !sameCarryoverPredecessorSpec(ancestorRun, currentRun) {
			break
		}
		candidateRun, candidateAgg = ancestorRun, ancestorAgg
	}
	return candidateRun, candidateAgg, nil, nil
}

func sameCarryoverPredecessorSpec(predRun, currentRun *runmodel.Run) bool {
	return predRun != nil && currentRun != nil &&
		strings.TrimSpace(string(predRun.GoalID)) != "" &&
		predRun.GoalID == currentRun.GoalID &&
		predRun.DoDID == currentRun.DoDID &&
		predRun.DefinitionRevision == currentRun.DefinitionRevision &&
		predRun.StartupInputHash == currentRun.StartupInputHash
}

func isZeroProgressCarryoverPredecessor(predRun, currentRun *runmodel.Run, predAgg runtime.RuntimeAggregate) bool {
	if !sameCarryoverPredecessorSpec(predRun, currentRun) {
		return false
	}
	return len(predAgg.Facts.CompletedFocuses) == 0 &&
		len(predAgg.CompletedDispatches) == 0 &&
		(predAgg.PredecessorCarryover == nil || len(predAgg.PredecessorCarryover.AdmittedCoverageWorkItemIDs) == 0)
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
