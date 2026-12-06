package catalog

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	runcommon "github.com/muidea/workorch/internal/modules/blocks/run/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
)

func (m *Biz) executeMemoryRecallTraceCommand(ctx context.Context, ev magicevent.Event, result magicevent.Result) error {
	switch ev.ID() {
	case catalogevents.TopicMemoryRecallTraceCommandUpsert:
		cmd, ok := ev.Data().(catalogevents.UpsertMemoryRecallTraceCommand)
		if !ok || ev.Source() != runcommon.ModuleID {
			setMagicResult(result, catalogevents.UpsertMemoryRecallTraceResult{}, common.ErrInvalidArgument)
			return common.ErrInvalidArgument
		}
		traceValue := catalogevents.MemoryRecallTrace(cmd)
		trace, err := (&traceValue).Model()
		if err != nil {
			setMagicResult(result, catalogevents.UpsertMemoryRecallTraceResult{}, err)
			return err
		}
		disposition, err := m.memorySvc.recordMemoryRecallTrace(ctx, trace)
		if err != nil {
			setMagicResult(result, catalogevents.UpsertMemoryRecallTraceResult{}, err)
			return err
		}
		if disposition == catalogevents.MemoryRecallTraceRecorded {
			m.publishMemoryRecallRecorded(ctx, trace)
		}
		setMagicResult(result, catalogevents.UpsertMemoryRecallTraceResult{
			WorkspaceID: trace.WorkspaceID, RunID: trace.RunID, TraceID: trace.ID, Disposition: disposition,
		}, nil)
		return nil
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return common.ErrInvalidArgument
	}
}
