package file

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
	heads, err := loadMap[common.WorkspaceID, runWorkspacePersistenceHead](r.workspaceGenerationPath())
	if err != nil {
		return runmodel.WorkspacePreparationHistory{}, err
	}
	envelopes, err := loadRunPreparationEnvelopesForPath(r.path, workspaceID, heads, true)
	if err != nil {
		return runmodel.WorkspacePreparationHistory{}, err
	}
	head := heads[workspaceID]
	if err := runmodel.ValidateWorkspaceRejectedExecutionIntentReceipts(workspaceID, head.RejectedExecutionIntentReceipts); err != nil {
		return runmodel.WorkspacePreparationHistory{}, err
	}
	history, err := runmodel.CompileWorkspacePreparationHistoryFromEnvelopes(workspaceID, head.Generation, head.Retirement, envelopes)
	if err == nil && receipt != nil {
		*receipt, err = runmodel.CompileExecutionIntentReceiptWithRejections(workspaceID, requestID, envelopes, head.RejectedExecutionIntentReceipts)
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
	heads, err := loadMap[common.WorkspaceID, runWorkspacePersistenceHead](r.workspaceGenerationPath())
	if err != nil {
		return nil, err
	}
	envelopes, err := loadRunPreparationEnvelopesForPath(r.path, workspaceID, heads, true)
	if err != nil {
		return nil, err
	}
	head := heads[workspaceID]
	existing, err := runmodel.CompileExecutionIntentReceiptWithRejections(workspaceID, rejection.Admission.RequestID, envelopes, head.RejectedExecutionIntentReceipts)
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
	if head.Retirement != nil {
		return nil, common.ErrConflict
	}
	for _, env := range envelopes {
		if runmodel.RunEnvelopeHasExecutionIntentEffect(env, rejection.Admission.RequestID) {
			return nil, common.ErrConflict
		}
	}
	if len(head.RejectedExecutionIntentReceipts) >= runmodel.WorkspaceExecutionIntentReceiptLimit {
		return nil, common.ErrConflict
	}
	head.RejectedExecutionIntentReceipts = append(append([]runmodel.WorkspaceExecutionIntentReceipt(nil), head.RejectedExecutionIntentReceipts...), rejection)
	heads[workspaceID] = head
	if err := validateRunGenerationHeads(heads); err != nil {
		return nil, err
	}
	if err := saveMap(r.workspaceGenerationPath(), heads); err != nil {
		return nil, err
	}
	copy := rejection
	return &copy, nil
}
