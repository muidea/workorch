package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

func ReadRuntimeValidationOutput(ctx context.Context, hub magicevent.Hub, command orchestratorevents.QueryRuntimeValidationOutputCommand) (orchestratorevents.QueryRuntimeValidationOutputResult, error) {
	if hub == nil || command.Validate() != nil || workspaceScopeFromContext(ctx) != command.WorkspaceID {
		return orchestratorevents.QueryRuntimeValidationOutputResult{}, common.ErrInvalidArgument
	}
	view, err := resolveOrchestratorReadView(hub)
	if err != nil {
		return orchestratorevents.QueryRuntimeValidationOutputResult{}, err
	}
	record, err := view.ReadRuntimeValidationOutput(
		ctx,
		command.WorkspaceID,
		command.RunID,
		command.DispatchID,
		command.OperationID,
		command.ExecutionKey,
		command.Fence,
		command.SourceReceiptHash,
		command.StageID,
		command.Stream,
		command.Offset,
		0,
	)
	if err != nil {
		return orchestratorevents.QueryRuntimeValidationOutputResult{}, err
	}
	value := orchestratorevents.QueryRuntimeValidationOutputResult{
		Offset:            record.Offset,
		ChunkSHA256:       record.ChunkSHA256,
		SourceReceiptHash: record.SourceReceiptHash,
		StageID:           record.StageID,
		Stream:            record.Stream,
		Identity:          record.Identity.Clone(),
		SavedSHA256:       record.SavedSHA256,
		Raw:               append([]byte(nil), record.Raw...),
	}
	if err := value.ValidateFor(command); err != nil {
		return orchestratorevents.QueryRuntimeValidationOutputResult{}, err
	}
	value.Raw = append([]byte(nil), value.Raw...)
	value.Identity = value.Identity.Clone()
	return value, nil
}
