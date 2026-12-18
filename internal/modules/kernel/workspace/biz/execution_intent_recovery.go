package workspace

import (
	"context"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (m *Biz) handleRecoverExecutionIntentCommand(ev magicevent.Event, result magicevent.Result) {
	if result == nil {
		return
	}
	m.deletionIngressMu.RLock()
	defer m.deletionIngressMu.RUnlock()
	r, err := m.recoverExecutionIntent(ev)
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(r, nil)
}

// This is a command used only by the explicit execution POST. GET never
// settles. A new request can observe a blocking original but cannot re-send it.
func (m *Biz) recoverExecutionIntent(ev magicevent.Event) (workspaceevents.RecoverWorkspaceExecutionIntentResult, error) {
	c, ok := ev.Data().(workspaceevents.RecoverWorkspaceExecutionIntentCommand)
	if !ok || ev.Source() != workspaceExecutionIngressSource || c.Validate() != nil || m == nil || m.workspaces == nil {
		return workspaceevents.RecoverWorkspaceExecutionIntentResult{}, common.ErrInvalidArgument
	}
	ctx, err := common.BindRuntimeWorkspaceContext(ev.Context(), c.WorkspaceID)
	if err != nil {
		return workspaceevents.RecoverWorkspaceExecutionIntentResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return workspaceevents.RecoverWorkspaceExecutionIntentResult{}, err
	}
	w, err := m.workspaces.Get(ctx, c.WorkspaceID)
	if err != nil {
		return workspaceevents.RecoverWorkspaceExecutionIntentResult{}, err
	}
	if err := workspaceDeletionRejectsMutation(w); err != nil {
		return workspaceevents.RecoverWorkspaceExecutionIntentResult{}, err
	}
	r := workspaceevents.RecoverWorkspaceExecutionIntentResult{WorkspaceID: c.WorkspaceID, RequestID: c.RequestID, Kind: c.Kind}
	f := w.PreparationFence
	if c.AbortUnresolved != nil {
		return m.abortUnresolvedExecutionIntent(ctx, w, c, r)
	}
	if f == nil {
		p := preparedWorkspaceExecutionIntent{workspace: w, command: workspaceevents.WorkspaceExecutionIntentCommand{WorkspaceID: c.WorkspaceID, RequestID: c.RequestID, Kind: c.Kind}}
		admission, _ := p.ownerAdmission()
		r.Admission = &admission
		return r, r.ValidateFor(c)
	}
	if f.Validate(w.ID) != nil {
		return r, common.ErrConflict
	}
	var original *workspacemodel.WorkspaceFreshIntentReservation
	for _, settled := range f.Settled {
		if settled.Reservation.RequestID == c.RequestID {
			value := settled.Reservation
			original = &value
			break
		}
	}
	if original == nil {
		original = f.Pending
	}
	if original == nil {
		return r, nil
	}
	p := preparedWorkspaceExecutionIntent{workspace: w, command: workspaceevents.WorkspaceExecutionIntentCommand{WorkspaceID: c.WorkspaceID, RequestID: c.RequestID, Kind: c.Kind}}
	admission := unresolvedFreshExecutionIntent(p, *original)
	receipt, err := m.reconcileOriginalFreshIdentity(ctx, w.ID, *original, originalFreshReceiptQuery(w.ID, *original))
	if err != nil {
		return r, err
	}
	if receipt != nil {
		if original.RequestID != c.RequestID {
			// The original is now settled from its exact durable Run receipt.
			// This is neither the new request's admission nor a forward permit:
			// Application must compile the current input and the Workspace owner
			// must independently admit/reserve the new explicit request.
			return r, r.ValidateFor(c)
		}
		admission = workspaceevents.WorkspaceExecutionIntentResult(receipt.Admission)
	}
	r.Admission = &admission
	return r, r.ValidateFor(c)
}

func (m *Biz) abortUnresolvedExecutionIntent(ctx context.Context, w *workspacemodel.Workspace, c workspaceevents.RecoverWorkspaceExecutionIntentCommand, r workspaceevents.RecoverWorkspaceExecutionIntentResult) (workspaceevents.RecoverWorkspaceExecutionIntentResult, error) {
	target := c.AbortUnresolved
	f := w.PreparationFence
	if f == nil || f.Validate(w.ID) != nil || target == nil {
		return r, common.ErrConflict
	}
	for _, settled := range f.Settled {
		if settled.Reservation.RequestID == target.PendingRequestID {
			if settled.Reservation.PayloadHash != target.PendingPayloadHash {
				return r, common.ErrConflict
			}
			admission := workspaceevents.WorkspaceExecutionIntentResult(settled.Receipt.Admission)
			r.Admission = &admission
			return r, r.ValidateFor(c)
		}
	}
	if f.Pending == nil || f.Pending.RequestID != target.PendingRequestID || f.Pending.PayloadHash != target.PendingPayloadHash {
		return r, common.ErrConflict
	}
	pending := *f.Pending
	if _, err := m.fenceRunAbortedExecutionIntent(ctx, runevents.FenceAbortedWorkspaceExecutionIntentCommand{
		WorkspaceID: w.ID,
		RequestID:   pending.RequestID,
		PayloadHash: pending.RunPayloadHash,
		Reason:      target.Reason,
	}); err != nil {
		return r, err
	}
	receipt, err := m.reconcileOriginalFreshIdentity(ctx, w.ID, pending, originalFreshReceiptQuery(w.ID, pending))
	if err != nil {
		return r, err
	}
	if receipt == nil {
		return r, common.ErrConflict
	}
	admission := workspaceevents.WorkspaceExecutionIntentResult(receipt.Admission)
	r.Admission = &admission
	return r, r.ValidateFor(c)
}
