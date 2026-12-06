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
	return runRecordFromModel(item, !preCloned), nil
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

func runRecordFromModel(item *runmodel.Run, deepClone bool) workorchprojectioncontract.RunRecord {
	if item == nil {
		return workorchprojectioncontract.RunRecord{}
	}
	source := item
	if deepClone {
		source = runmodel.CloneRun(item)
	}
	var receipts []workorchprojectioncontract.RunExecutionIntentReceipt
	if source.ExecutionIntentReceipts != nil {
		receipts = make([]workorchprojectioncontract.RunExecutionIntentReceipt, 0, len(source.ExecutionIntentReceipts))
		for _, r := range source.ExecutionIntentReceipts {
			receipts = append(receipts, workorchprojectioncontract.RunExecutionIntentReceipt{
				Version:     r.Version,
				PayloadHash: r.PayloadHash,
				RecordedAt:  r.RecordedAt,
				Admission:   r.Admission.Normalized(),
			})
		}
	}
	var bootstrap *runtimecontract.RuntimeBootstrap
	if source.RuntimeBootstrap != nil {
		b := source.RuntimeBootstrap.Clone()
		bootstrap = &b
	}
	var state *runtimecontract.RuntimeStateRecord
	if source.RuntimeState != nil {
		s := source.RuntimeState.CloneRaw()
		state = &s
	}
	var fence *runtimecontract.RuntimeOpaqueLifecycleFence
	if source.RuntimeLifecycleFence != nil {
		f := *source.RuntimeLifecycleFence
		fence = &f
	}
	var delivery *runtimecontract.RuntimeTerminalDeliveryIdentity
	if source.TerminalDelivery != nil {
		d := *source.TerminalDelivery
		delivery = &d
	}
	return workorchprojectioncontract.RunRecord{
		ExecutionIntentReceipts: receipts,
		Revision:                source.Revision,
		WorkspaceRunGeneration:  source.WorkspaceRunGeneration,
		ID:                      source.ID,
		WorkspaceID:             source.WorkspaceID,
		GoalID:                  source.GoalID,
		DoDID:                   source.DoDID,
		Lineage: workorchprojectioncontract.RunLineageRecord{
			PredecessorRunID:    source.Lineage.PredecessorRunID,
			PredecessorResultID: source.Lineage.PredecessorResultID,
			SuccessorRunID:      source.Lineage.SuccessorRunID,
			LineageState:        string(source.Lineage.LineageState),
		},
		DefinitionRevision:      source.DefinitionRevision,
		StartupInputHash:        source.StartupInputHash,
		InitialStepKind:         source.InitialStepKind,
		RuntimeBootstrap:        bootstrap,
		ActivationRequestID:     source.ActivationRequestID,
		ReconciliationRequestID: source.ReconciliationRequestID,
		ReconciliationScope:     source.ReconciliationScope,
		RuntimeState:            state,
		RuntimeStateHash:        source.RuntimeStateHash,
		RuntimeLifecycleFence:   fence,
		State:                   source.State,
		BlockingTicketID:        source.BlockingTicketID,
		BlockingApprovalID:      source.BlockingApprovalID,
		FailureReason:           source.FailureReason,
		CreatedAt:               source.CreatedAt,
		StartedAt:               source.StartedAt,
		EndedAt:                 source.EndedAt,
		TerminalDelivery:        delivery,
		TerminalResultID:        source.TerminalResultID,
	}
}

func runRecordsFromModels(items []*runmodel.Run) []workorchprojectioncontract.RunRecord {
	if items == nil {
		return nil
	}
	ret := make([]workorchprojectioncontract.RunRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, runRecordFromModel(item, true))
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
