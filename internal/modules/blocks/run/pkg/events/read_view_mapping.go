package events

import (
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func RunModelFromRecord(item workorchprojectioncontract.RunRecord) *runmodel.Run {
	var receipts []runmodel.WorkspaceExecutionIntentReceipt
	if item.ExecutionIntentReceipts != nil {
		receipts = make([]runmodel.WorkspaceExecutionIntentReceipt, 0, len(item.ExecutionIntentReceipts))
		for _, r := range item.ExecutionIntentReceipts {
			receipts = append(receipts, runmodel.WorkspaceExecutionIntentReceipt{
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
		s := item.RuntimeState.CloneRaw()
		state = &s
	}
	var fence *runtimecontract.RuntimeOpaqueLifecycleFence
	if item.RuntimeLifecycleFence != nil {
		f := *item.RuntimeLifecycleFence
		fence = &f
	}
	var delivery *runtimecontract.RuntimeTerminalDeliveryIdentity
	if item.TerminalDelivery != nil {
		d := *item.TerminalDelivery
		delivery = &d
	}
	return &runmodel.Run{
		ExecutionIntentReceipts: receipts,
		Revision:                item.Revision,
		WorkspaceRunGeneration:  item.WorkspaceRunGeneration,
		ID:                      item.ID,
		WorkspaceID:             item.WorkspaceID,
		GoalID:                  item.GoalID,
		DoDID:                   item.DoDID,
		Lineage: runmodel.RunLineage{
			PredecessorRunID:    item.Lineage.PredecessorRunID,
			PredecessorResultID: item.Lineage.PredecessorResultID,
			SuccessorRunID:      item.Lineage.SuccessorRunID,
			LineageState:        runmodel.RunLineageState(item.Lineage.LineageState),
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

func RunModelsFromRecords(items []workorchprojectioncontract.RunRecord) []*runmodel.Run {
	if items == nil {
		return nil
	}
	ret := make([]*runmodel.Run, 0, len(items))
	for _, item := range items {
		ret = append(ret, RunModelFromRecord(item))
	}
	return ret
}
