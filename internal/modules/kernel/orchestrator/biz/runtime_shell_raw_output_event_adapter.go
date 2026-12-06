package orchestrator

import (
	"context"
	"fmt"

	magicevent "github.com/muidea/magicCommon/event"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// queryRuntimeValidationRawOutput is the only production sender for the
// Shell-owned restricted raw-output read. The Shell owner independently
// revalidates the persisted receipt, stage, stream and storage reference; this
// adapter does not write Runtime state or grant evidence credit.
func (m *Biz) queryRuntimeValidationRawOutput(ctx context.Context, command shellevents.QueryRuntimeValidationRawOutputCommand) (shellevents.QueryRuntimeValidationRawOutputResult, error) {
	if m == nil || m.EventHub() == nil || command.Validate() != nil {
		return shellevents.QueryRuntimeValidationRawOutputResult{}, common.ErrInvalidArgument
	}
	ctx, err := common.BindRuntimeWorkspaceContext(ctx, command.WorkspaceID)
	if err != nil {
		return shellevents.QueryRuntimeValidationRawOutputResult{}, err
	}
	event := magicevent.NewEventWithContext(shellevents.TopicQueryRuntimeValidationRawOutput, ModuleID, runtimecontract.RuntimeModuleShell, magicevent.NewHeader(), ctx, command)
	event.BindLaneKey(eventcontract.QueryLaneKey(shellevents.TopicQueryRuntimeValidationRawOutput, eventcontract.LaneScope{
		WorkspaceID: string(command.WorkspaceID), RunID: string(command.RunID), SubjectID: command.ExecutionKey,
	}))
	result := m.SendEvent(event)
	if result == nil {
		return shellevents.QueryRuntimeValidationRawOutputResult{}, fmt.Errorf("Shell validation raw-output query returned no result")
	}
	data, resultErr := result.Get()
	if resultErr != nil {
		return shellevents.QueryRuntimeValidationRawOutputResult{}, resultErr
	}
	response, ok := data.(shellevents.QueryRuntimeValidationRawOutputResult)
	if !ok {
		return shellevents.QueryRuntimeValidationRawOutputResult{}, fmt.Errorf("Shell validation raw-output query returned invalid result type %T", data)
	}
	if err := response.ValidateFor(command); err != nil {
		return shellevents.QueryRuntimeValidationRawOutputResult{}, err
	}
	return response.Clone(), nil
}
