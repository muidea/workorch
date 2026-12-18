package run

import (
	"context"
	"strings"
	"time"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	runevents "github.com/muidea/workorch/internal/modules/blocks/run/pkg/events"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (m *Biz) queryWorkspaceExecutionIntentReceipt(ctx context.Context, ev magicevent.Event) (runevents.QueryWorkspaceExecutionIntentReceiptResult, error) {
	c, ok := ev.Data().(runevents.QueryWorkspaceExecutionIntentReceiptCommand)
	if !ok || c.Validate() != nil || ev.Source() != workspaceExecutionIntentRunSource {
		return runevents.QueryWorkspaceExecutionIntentReceiptResult{}, common.ErrInvalidArgument
	}
	reader, ok := m.runs.(repository.RunExecutionIntentReceiptReader)
	if !ok {
		return runevents.QueryWorkspaceExecutionIntentReceiptResult{}, common.ErrConflict
	}
	m.workspaceExecutionMu.Lock()
	defer m.workspaceExecutionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return runevents.QueryWorkspaceExecutionIntentReceiptResult{}, err
	}
	receipt, err := reader.ReadWorkspaceExecutionIntentReceipt(ctx, c.WorkspaceID, c.RequestID)
	if err != nil {
		return runevents.QueryWorkspaceExecutionIntentReceiptResult{}, err
	}
	r := runevents.QueryWorkspaceExecutionIntentReceiptResult{WorkspaceID: c.WorkspaceID, RequestID: c.RequestID, PayloadHash: c.PayloadHash, ObservedAt: time.Now().UTC(), Receipt: receipt}
	if err := r.ValidateFor(c); err != nil {
		return runevents.QueryWorkspaceExecutionIntentReceiptResult{}, err
	}
	return r.Clone(), nil
}

func (m *Biz) handleFenceAbortedExecutionIntent(ev magicevent.Event, result magicevent.Result) {
	response, err := m.executeFenceAbortedExecutionIntent(ev)
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(response.Clone(), nil)
}

func (m *Biz) executeFenceAbortedExecutionIntent(ev magicevent.Event) (runevents.FenceAbortedWorkspaceExecutionIntentResult, error) {
	if m == nil || ev == nil {
		return runevents.FenceAbortedWorkspaceExecutionIntentResult{}, common.ErrInvalidArgument
	}
	leave, err := m.enterOwnerCommand(false)
	if err != nil {
		return runevents.FenceAbortedWorkspaceExecutionIntentResult{}, err
	}
	defer leave()
	c, ok := ev.Data().(runevents.FenceAbortedWorkspaceExecutionIntentCommand)
	if !ok || c.Validate() != nil || ev.Source() != workspaceExecutionIntentRunSource {
		return runevents.FenceAbortedWorkspaceExecutionIntentResult{}, common.ErrInvalidArgument
	}
	writer, ok := m.runs.(repository.RunExecutionIntentFenceWriter)
	if !ok {
		return runevents.FenceAbortedWorkspaceExecutionIntentResult{}, common.ErrConflict
	}
	ctx, err := common.BindRuntimeWorkspaceContext(ev.Context(), c.WorkspaceID)
	if err != nil {
		return runevents.FenceAbortedWorkspaceExecutionIntentResult{}, err
	}
	m.workspaceReplacementMu.Lock()
	defer m.workspaceReplacementMu.Unlock()
	m.workspaceExecutionMu.Lock()
	defer m.workspaceExecutionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return runevents.FenceAbortedWorkspaceExecutionIntentResult{}, err
	}
	candidate := runmodel.WorkspaceExecutionIntentReceipt{
		Version:     runmodel.WorkspaceExecutionIntentReceiptVersion,
		PayloadHash: c.PayloadHash,
		RecordedAt:  time.Now().UTC(),
		Admission: runtimecontract.RuntimeExecutionIntentAdmission{
			WorkspaceID: c.WorkspaceID,
			RequestID:   strings.TrimSpace(c.RequestID),
			Kind:        runtimecontract.RuntimeExecutionIntentRestart,
			Outcome:     runtimecontract.RuntimeExecutionIntentFreshAborted,
			Reason:      runtimecontract.RuntimeExecutionIntentReasonFreshIntentAbortedByOperator,
		},
	}
	receipt, err := writer.RecordOrReadWorkspaceExecutionIntentRejection(ctx, c.WorkspaceID, candidate)
	if err != nil {
		return runevents.FenceAbortedWorkspaceExecutionIntentResult{}, err
	}
	res := runevents.FenceAbortedWorkspaceExecutionIntentResult{
		WorkspaceID: c.WorkspaceID,
		RequestID:   c.RequestID,
		PayloadHash: c.PayloadHash,
		ObservedAt:  time.Now().UTC(),
		Receipt:     receipt,
	}
	if err := res.ValidateFor(c); err != nil {
		return runevents.FenceAbortedWorkspaceExecutionIntentResult{}, err
	}
	return res.Clone(), nil
}
