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

func (r readView) GetStep(ctx context.Context, workspaceID common.WorkspaceID, stepID common.StepID) (workorchprojectioncontract.StepRecord, error) {
	if r.biz == nil || ctx == nil || stepID == "" {
		return workorchprojectioncontract.StepRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.StepRecord{}, err
	}
	leave, err := r.biz.enterOwnerCommand(true)
	if err != nil {
		return workorchprojectioncontract.StepRecord{}, err
	}
	defer leave()
	if r.biz.steps == nil || r.biz.runs == nil {
		return workorchprojectioncontract.StepRecord{}, common.ErrInvalidArgument
	}
	queryCtx := ctx
	if workspaceID != "" {
		queryCtx, err = common.BindRuntimeWorkspaceContext(queryCtx, workspaceID)
		if err != nil {
			return workorchprojectioncontract.StepRecord{}, err
		}
	}
	item, err := r.biz.steps.Get(queryCtx, stepID)
	if err != nil {
		return workorchprojectioncontract.StepRecord{}, err
	}
	if err := r.biz.validateRunReadScope(queryCtx, item.RunID, workspaceID); err != nil {
		return workorchprojectioncontract.StepRecord{}, err
	}
	return stepRecordFromModel(item), nil
}

func (r readView) ListStepsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.StepRecord, error) {
	return r.listStepsByRun(ctx, workspaceID, runID, false)
}

func (r readView) ListStepSummariesByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.StepRecord, error) {
	return r.listStepsByRun(ctx, workspaceID, runID, true)
}

func (r readView) listStepsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID, summary bool) ([]workorchprojectioncontract.StepRecord, error) {
	if r.biz == nil || ctx == nil || runID == "" {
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
	if r.biz.steps == nil || r.biz.runs == nil {
		return nil, common.ErrInvalidArgument
	}
	queryCtx := ctx
	if workspaceID != "" {
		queryCtx, err = common.BindRuntimeWorkspaceContext(queryCtx, workspaceID)
		if err != nil {
			return nil, err
		}
	}
	if err := r.biz.validateRunReadScope(queryCtx, runID, workspaceID); err != nil {
		return nil, err
	}
	var items []*runmodel.Step
	if summary {
		items, err = r.biz.steps.ListByRunSummary(queryCtx, runID)
	} else {
		items, err = r.biz.steps.ListByRun(queryCtx, runID)
	}
	if err != nil {
		return nil, err
	}
	return stepRecordsFromModels(items), nil
}

func (r readView) GetRuntimeCheckpoint(ctx context.Context, workspaceID common.WorkspaceID, checkpointID common.CheckpointID) (workorchprojectioncontract.RuntimeCheckpointRecord, error) {
	if r.biz == nil || ctx == nil || checkpointID == "" {
		return workorchprojectioncontract.RuntimeCheckpointRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.RuntimeCheckpointRecord{}, err
	}
	leave, err := r.biz.enterOwnerCommand(true)
	if err != nil {
		return workorchprojectioncontract.RuntimeCheckpointRecord{}, err
	}
	defer leave()
	if r.biz.checkpoints == nil || r.biz.runs == nil {
		return workorchprojectioncontract.RuntimeCheckpointRecord{}, common.ErrInvalidArgument
	}
	queryCtx := ctx
	if workspaceID != "" {
		queryCtx, err = common.BindRuntimeWorkspaceContext(queryCtx, workspaceID)
		if err != nil {
			return workorchprojectioncontract.RuntimeCheckpointRecord{}, err
		}
	}
	item, err := r.biz.checkpoints.Get(queryCtx, checkpointID)
	if err != nil {
		return workorchprojectioncontract.RuntimeCheckpointRecord{}, err
	}
	if workspaceID != "" && item.WorkspaceID != workspaceID {
		return workorchprojectioncontract.RuntimeCheckpointRecord{}, common.ErrNotFound
	}
	if err := r.biz.validateRunReadScope(queryCtx, item.RunID, workspaceID); err != nil {
		return workorchprojectioncontract.RuntimeCheckpointRecord{}, err
	}
	return checkpointRecordFromModel(item), nil
}

func (r readView) ListCheckpointsByRun(ctx context.Context, workspaceID common.WorkspaceID, runID common.RunID) ([]workorchprojectioncontract.RuntimeCheckpointRecord, error) {
	if r.biz == nil || ctx == nil || runID == "" {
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
	if r.biz.checkpoints == nil || r.biz.runs == nil {
		return nil, common.ErrInvalidArgument
	}
	queryCtx := ctx
	if workspaceID != "" {
		queryCtx, err = common.BindRuntimeWorkspaceContext(queryCtx, workspaceID)
		if err != nil {
			return nil, err
		}
	}
	if err := r.biz.validateRunReadScope(queryCtx, runID, workspaceID); err != nil {
		return nil, err
	}
	items, err := r.biz.checkpoints.ListByRun(queryCtx, runID)
	if err != nil {
		return nil, err
	}
	return checkpointRecordsFromModels(items), nil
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

func stepRecordFromModel(item *runmodel.Step) workorchprojectioncontract.StepRecord {
	if item == nil {
		return workorchprojectioncontract.StepRecord{}
	}
	return workorchprojectioncontract.StepRecord{
		ID:     item.ID,
		RunID:  item.RunID,
		Kind:   item.Kind,
		State:  item.State,
		Input:  item.Input.Clone(),
		Output: item.Output.Clone(),
	}
}

func stepRecordsFromModels(items []*runmodel.Step) []workorchprojectioncontract.StepRecord {
	if items == nil {
		return nil
	}
	ret := make([]workorchprojectioncontract.StepRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, stepRecordFromModel(item))
	}
	return ret
}

func checkpointRecordFromModel(item *runmodel.RuntimeCheckpoint) workorchprojectioncontract.RuntimeCheckpointRecord {
	if item == nil {
		return workorchprojectioncontract.RuntimeCheckpointRecord{}
	}
	return workorchprojectioncontract.RuntimeCheckpointRecord{
		ID:                 item.ID,
		WorkspaceID:        item.WorkspaceID,
		RunID:              item.RunID,
		CheckpointType:     item.CheckpointType,
		CurrentStepID:      item.CurrentStepID,
		RunStateSnapshot:   item.RunStateSnapshot,
		BlockingTicketID:   item.BlockingTicketID,
		BlockingApprovalID: item.BlockingApprovalID,
		ThreadRef:          item.ThreadRef,
		OccurredAt:         item.OccurredAt,
		RestorableUntil:    item.RestorableUntil,
		Data:               item.Data.Clone(),
	}
}

func checkpointRecordsFromModels(items []*runmodel.RuntimeCheckpoint) []workorchprojectioncontract.RuntimeCheckpointRecord {
	if items == nil {
		return nil
	}
	ret := make([]workorchprojectioncontract.RuntimeCheckpointRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, checkpointRecordFromModel(item))
	}
	return ret
}

var _ workorchprojectioncontract.RunReadView = readView{}
