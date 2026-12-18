package memory

import (
	"context"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (r *RunRepository) ObserveWorkspacePreparationHistory(ctx context.Context, workspaceID common.WorkspaceID) (runmodel.WorkspacePreparationHistory, error) {
	return r.readWorkspacePreparation(ctx, workspaceID, "", nil)
}

func (r *RunRepository) ReadWorkspaceExecutionIntentReceipt(ctx context.Context, workspaceID common.WorkspaceID, requestID string) (*runmodel.WorkspaceExecutionIntentReceipt, error) {
	var receipt *runmodel.WorkspaceExecutionIntentReceipt
	_, err := r.readWorkspacePreparation(ctx, workspaceID, requestID, &receipt)
	return receipt, err
}

func (r *RunRepository) readWorkspacePreparation(ctx context.Context, workspaceID common.WorkspaceID, requestID string, receipt **runmodel.WorkspaceExecutionIntentReceipt) (runmodel.WorkspacePreparationHistory, error) {
	if ctx == nil || runmodel.ValidatePreparationHistoryWorkspaceID(workspaceID) != nil {
		return runmodel.WorkspacePreparationHistory{}, common.ErrInvalidArgument
	}
	if err := validateRuntimeWorkspaceScope(ctx, workspaceID); err != nil {
		return runmodel.WorkspacePreparationHistory{}, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return runmodel.WorkspacePreparationHistory{}, err
	}
	if err := validateMemoryRunInventory(r.items); err != nil {
		return runmodel.WorkspacePreparationHistory{}, err
	}
	var retirement *runmodel.WorkspaceRetirementFence
	if value, ok := r.workspaceRetirements[workspaceID]; ok {
		retirement = &value
	}
	items := []*runmodel.Run{}
	for _, item := range r.items {
		if item != nil && item.WorkspaceID == workspaceID {
			items = append(items, item)
		}
	}
	history, err := runmodel.CompileWorkspacePreparationHistory(workspaceID, r.workspaceGenerations[workspaceID], retirement, items)
	if err == nil && receipt != nil {
		*receipt, err = runmodel.CompileExecutionIntentReceiptWithRejectionsForRuns(workspaceID, requestID, items, r.workspaceRejectedReceipts[workspaceID])
	}
	return history, err
}

func (r *RunRepository) RecordOrReadWorkspaceExecutionIntentRejection(ctx context.Context, workspaceID common.WorkspaceID, rejection runmodel.WorkspaceExecutionIntentReceipt) (*runmodel.WorkspaceExecutionIntentReceipt, error) {
	if r == nil || ctx == nil || runmodel.ValidatePreparationHistoryWorkspaceID(workspaceID) != nil || rejection.Validate() != nil || !rejection.IsRejectedOrAborted() || rejection.Admission.WorkspaceID != workspaceID {
		return nil, common.ErrInvalidArgument
	}
	if err := validateRuntimeWorkspaceScope(ctx, workspaceID); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateMemoryRunInventory(r.items); err != nil {
		return nil, err
	}
	items := []*runmodel.Run{}
	envelopes := []runmodel.RunPreparationEnvelope{}
	for _, item := range r.items {
		if item == nil || item.WorkspaceID != workspaceID {
			continue
		}
		items = append(items, item)
		env, err := runmodel.PreparationEnvelopeFromRun(item)
		if err != nil {
			return nil, err
		}
		envelopes = append(envelopes, env)
	}
	rejected := r.workspaceRejectedReceipts[workspaceID]
	existing, err := runmodel.CompileExecutionIntentReceiptWithRejections(workspaceID, rejection.Admission.RequestID, envelopes, rejected)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if existing.PayloadHash != rejection.PayloadHash {
			return nil, common.ErrConflict
		}
		copy := *existing
		return &copy, nil
	}
	if _, retired := r.workspaceRetirements[workspaceID]; retired {
		return nil, common.ErrConflict
	}
	for _, env := range envelopes {
		if runmodel.RunEnvelopeHasExecutionIntentEffect(env, rejection.Admission.RequestID) {
			return nil, common.ErrConflict
		}
	}
	if len(rejected) >= runmodel.WorkspaceExecutionIntentReceiptLimit {
		return nil, common.ErrConflict
	}
	nextRejected := append(append([]runmodel.WorkspaceExecutionIntentReceipt(nil), rejected...), rejection)
	if err := runmodel.ValidateWorkspaceRejectedExecutionIntentReceipts(workspaceID, nextRejected); err != nil {
		return nil, err
	}
	r.workspaceRejectedReceipts[workspaceID] = nextRejected
	copy := rejection
	return &copy, nil
}
