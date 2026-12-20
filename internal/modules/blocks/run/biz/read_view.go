package run

import (
	"context"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type readView struct {
	biz *Biz
}

func (m *Biz) ReadView() workorchprojectioncontract.RunReadView {
	return readView{biz: m}
}

func (r readView) GetRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) (workorchprojectioncontract.RunRecord, error) {
	if r.biz == nil || ctx == nil || runID == "" {
		return workorchprojectioncontract.RunRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.RunRecord{}, err
	}
	leave, err := r.biz.enterOwnerCommand(true)
	if err != nil {
		return workorchprojectioncontract.RunRecord{}, err
	}
	defer leave()
	if r.biz.runs == nil {
		return workorchprojectioncontract.RunRecord{}, common.ErrInvalidArgument
	}
	queryCtx := ctx
	if workspaceID != "" {
		queryCtx, err = common.BindRuntimeWorkspaceContext(queryCtx, workspaceID)
		if err != nil {
			return workorchprojectioncontract.RunRecord{}, err
		}
	}
	var item *runmodel.Run
	preCloned := false
	if workspaceID != "" {
		if snapRepo, ok := r.biz.runs.(runtimeStateSnapshotRepository); ok {
			item, err = snapRepo.GetRuntimeStateSnapshot(queryCtx, workspaceID, runID)
			preCloned = true
		}
		if !preCloned {
			item, err = r.biz.runs.GetByWorkspaceID(queryCtx, workspaceID, runID)
		}
	} else {
		item, err = r.biz.runs.Get(queryCtx, runID)
	}
	if err != nil {
		return workorchprojectioncontract.RunRecord{}, err
	}
	if retired, err := r.biz.workspaceRunsRetired(queryCtx, item.WorkspaceID); err != nil {
		return workorchprojectioncontract.RunRecord{}, err
	} else if retired {
		return workorchprojectioncontract.RunRecord{}, common.ErrNotFound
	}
	return runRecordFromModel(item), nil
}

func (r readView) ListRuns(ctx context.Context) ([]workorchprojectioncontract.RunRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwnerCommand(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.runs == nil {
		return nil, common.ErrInvalidArgument
	}
	items, err := r.biz.runs.List(ctx)
	if err != nil {
		return nil, err
	}
	items, err = r.biz.filterRetiredWorkspaceRuns(ctx, items)
	if err != nil {
		return nil, err
	}
	return runRecordsFromModels(items), nil
}

func (r readView) ListRunsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.RunRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwnerCommand(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.runs == nil {
		return nil, common.ErrInvalidArgument
	}
	queryCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if retired, err := r.biz.workspaceRunsRetired(queryCtx, workspaceID); err != nil {
		return nil, err
	} else if retired {
		return nil, nil
	}
	items, err := r.biz.runs.ListByWorkspaceID(queryCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	return runRecordsFromModels(items), nil
}

func runRecordFromModel(item *runmodel.Run) workorchprojectioncontract.RunRecord {
	if item == nil {
		return workorchprojectioncontract.RunRecord{}
	}
	var receipts []workorchprojectioncontract.RunExecutionIntentReceipt
	if item.ExecutionIntentReceipts != nil {
		receipts = make([]workorchprojectioncontract.RunExecutionIntentReceipt, 0, len(item.ExecutionIntentReceipts))
		for _, r := range item.ExecutionIntentReceipts {
			receipts = append(receipts, workorchprojectioncontract.RunExecutionIntentReceipt{
				Version:     r.Version,
				PayloadHash: r.PayloadHash,
				RecordedAt:  r.RecordedAt,
				Admission:   r.Admission.Normalized(),
			})
		}
	}
	var bootstrap *runtimecontract.RuntimeBootstrap
	if item.RuntimeBootstrap != nil {
		b := item.RuntimeBootstrap.Clone()
		bootstrap = &b
	}
	var state *runtimecontract.RuntimeStateRecord
	if item.RuntimeState != nil {
		s := runtimecontract.SnapshotRuntimeStateRecordFromStored(item.RuntimeState)
		state = &s
	}
	var fence *runtimecontract.RuntimeOpaqueLifecycleFence
	if item.RuntimeLifecycleFence != nil {
		f := item.RuntimeLifecycleFence.Normalized()
		fence = &f
	}
	var delivery *runtimecontract.RuntimeTerminalDeliveryIdentity
	if item.TerminalDelivery != nil {
		d := *item.TerminalDelivery
		delivery = &d
	}
	return workorchprojectioncontract.RunRecord{
		ExecutionIntentReceipts: receipts,
		Revision:                item.Revision,
		WorkspaceRunGeneration:  item.WorkspaceRunGeneration,
		ID:                      item.ID,
		WorkspaceID:             item.WorkspaceID,
		GoalID:                  item.GoalID,
		DoDID:                   item.DoDID,
		Lineage: workorchprojectioncontract.RunLineageRecord{
			PredecessorRunID:    item.Lineage.PredecessorRunID,
			PredecessorResultID: item.Lineage.PredecessorResultID,
			SuccessorRunID:      item.Lineage.SuccessorRunID,
			LineageState:        string(item.Lineage.LineageState),
		},
		DefinitionRevision:      item.DefinitionRevision,
		StartupInputHash:        item.StartupInputHash,
		InitialStepKind:         item.InitialStepKind,
		RuntimeBootstrap:        bootstrap,
		ActivationRequestID:     item.ActivationRequestID,
		ReconciliationRequestID: item.ReconciliationRequestID,
		ReconciliationScope:     item.ReconciliationScope,
		RuntimeState:            state,
		RuntimeStateHash:        item.RuntimeStateHash,
		RuntimeLifecycleFence:   fence,
		State:                   item.State,
		BlockingTicketID:        item.BlockingTicketID,
		BlockingApprovalID:      item.BlockingApprovalID,
		FailureReason:           item.FailureReason,
		CreatedAt:               item.CreatedAt,
		StartedAt:               item.StartedAt,
		EndedAt:                 item.EndedAt,
		TerminalDelivery:        delivery,
		TerminalResultID:        item.TerminalResultID,
	}
}

func runRecordsFromModels(items []*runmodel.Run) []workorchprojectioncontract.RunRecord {
	if items == nil {
		return nil
	}
	ret := make([]workorchprojectioncontract.RunRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, runRecordFromModel(item))
	}
	return ret
}

var _ workorchprojectioncontract.RunReadView = readView{}
