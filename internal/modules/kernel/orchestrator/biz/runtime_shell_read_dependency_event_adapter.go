package orchestrator

import (
	"context"
	"fmt"

	magicevent "github.com/muidea/magicCommon/event"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	runtime "github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (m *Biz) queryRuntimeShellApplicabilityFromAggregate(ctx context.Context, aggregate runtime.RuntimeAggregate, dispatchID, operationID, receiptHash, requestID string) (*runtimecontract.RuntimeOwnerRevisionSet, bool, error) {
	if m == nil || m.EventHub() == nil {
		return nil, false, common.ErrInvalidArgument
	}
	source, err := runtime.CompileRuntimeOperationReadSource(aggregate, dispatchID, operationID, receiptHash)
	if err != nil {
		return nil, false, err
	}
	return m.queryRuntimeShellApplicabilityFromSource(ctx, source, aggregate.StateRevision, requestID)
}

func (m *Biz) queryRuntimeShellApplicabilityFromSource(ctx context.Context, source runtime.RuntimeOperationReadSource, stateRevision uint64, requestID string) (*runtimecontract.RuntimeOwnerRevisionSet, bool, error) {
	results, err := m.queryRuntimeShellApplicabilityBatch(ctx, source.Context.WorkspaceID, source.Context.RunID, stateRevision, []runtime.RuntimeEvidenceApplicabilityReadItem{{
		Request: runtimecontract.RuntimeEvidenceApplicabilityRequest{RequestID: requestID, IssuedAtStateRevision: stateRevision},
		Source:  source,
	}})
	if err != nil {
		return nil, false, err
	}
	return results[0].CurrentDependencies, !results[0].Missing, nil
}

func (m *Biz) queryRuntimeShellApplicabilityBatch(
	ctx context.Context,
	workspaceID common.WorkspaceID,
	runID common.RunID,
	stateRevision uint64,
	items []runtime.RuntimeEvidenceApplicabilityReadItem,
) ([]shellevents.QueryRuntimeValidationReadDependenciesItemResult, error) {
	if m == nil || m.EventHub() == nil || len(items) == 0 {
		return nil, common.ErrInvalidArgument
	}
	ctx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]shellevents.QueryRuntimeValidationReadDependenciesItemResult, 0, len(items))
	for start := 0; start < len(items); start += shellevents.RuntimeValidationReadDependencyMaxBatchItems {
		end := start + shellevents.RuntimeValidationReadDependencyMaxBatchItems
		if end > len(items) {
			end = len(items)
		}
		chunk := items[start:end]
		cmdItems := make([]shellevents.QueryRuntimeValidationReadDependenciesItem, len(chunk))
		for i, item := range chunk {
			cmdItems[i] = shellevents.QueryRuntimeValidationReadDependenciesItem{
				RuntimeOperationExecutionContext: item.Source.Context,
				Operation:                        item.Source.Operation,
				RequestID:                        item.Request.RequestID,
				IssuedAtStateRevision:            stateRevision,
				SourceReceiptHash:                item.Source.SourceReceiptHash,
				OriginalDependencies:             item.Source.OriginalDependencies,
				ApplicabilitySource:              item.Source.ApplicabilitySource,
			}
		}
		command := shellevents.QueryRuntimeValidationReadDependenciesCommand{
			WorkspaceID: workspaceID,
			RunID:       runID,
			Items:       cmdItems,
		}
		if err := command.Validate(); err != nil {
			return nil, err
		}
		event := magicevent.NewEventWithContext(shellevents.TopicQueryRuntimeValidationReadDependencies, ModuleID, runtimecontract.RuntimeModuleShell, magicevent.NewHeader(), ctx, command)
		event.BindLaneKey(eventcontract.QueryLaneKey(shellevents.TopicQueryRuntimeValidationReadDependencies, eventcontract.LaneScope{WorkspaceID: string(command.WorkspaceID), RunID: string(command.RunID), SubjectID: cmdItems[0].RequestID}))
		response := m.SendEvent(event)
		if response == nil {
			return nil, fmt.Errorf("Shell dependency query returned no result")
		}
		data, queryErr := response.Get()
		if queryErr != nil {
			return nil, queryErr
		}
		result, ok := data.(shellevents.QueryRuntimeValidationReadDependenciesResult)
		if !ok {
			return nil, fmt.Errorf("Shell dependency query returned invalid type %T", data)
		}
		validated, err := result.ValidateFor(command)
		if err != nil {
			return nil, err
		}
		out = append(out, validated...)
	}
	return out, nil
}
