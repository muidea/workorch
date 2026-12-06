package orchestrator

import (
	"context"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestRuntimeValidationOutputQueryRejectsInvalidIngressBeforeOwnerIO(t *testing.T) {
	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	owner := newTestBiz(newRuntimeTestOwner(), hub, nil)
	view := owner.ReadView()
	observer := magicevent.NewSimpleObserver(runtimecontract.RuntimeModuleShell, hub)
	calls := 0
	if err := observer.Subscribe(shellevents.TopicQueryRuntimeValidationRawOutput, func(_ magicevent.Event, result magicevent.Result) {
		calls++
		result.Set(nil, nil)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { observer.Unsubscribe(shellevents.TopicQueryRuntimeValidationRawOutput) })
	command := orchestratorevents.QueryRuntimeValidationOutputCommand{
		WorkspaceID: "ws-output", RunID: "run-output", DispatchID: "dispatch-output", OperationID: "operation-output",
		Fence: 1, SourceReceiptHash: "receipt-hash", StageID: "test", Stream: "stdout",
	}
	command.ExecutionKey = runtimecontract.StableRuntimeOperationExecutionKey(command.WorkspaceID, command.RunID, command.DispatchID, command.OperationID)
	conflict, err := common.BindRuntimeWorkspaceContext(context.Background(), "other-workspace")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name              string
		ctx               context.Context
		dispatchID        string
		stream            string
		sourceReceiptHash string
	}{
		{"nil context", nil, command.DispatchID, command.Stream, command.SourceReceiptHash},
		{"workspace conflict", conflict, command.DispatchID, command.Stream, command.SourceReceiptHash},
		{"unsupported stream", context.Background(), command.DispatchID, "combined", command.SourceReceiptHash},
		{"execution scope drift", context.Background(), "other-dispatch", command.Stream, command.SourceReceiptHash},
		{"missing receipt hash", context.Background(), command.DispatchID, command.Stream, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := view.ReadRuntimeValidationOutput(
				test.ctx,
				command.WorkspaceID,
				command.RunID,
				test.dispatchID,
				command.OperationID,
				command.ExecutionKey,
				command.Fence,
				test.sourceReceiptHash,
				command.StageID,
				test.stream,
				command.Offset,
				0,
			); err == nil || calls != 0 {
				t.Fatal("invalid ingress reached capability owner")
			}
		})
	}
	var nilOwner *Biz
	if _, err := nilOwner.ReadView().ReadRuntimeValidationOutput(
		context.Background(),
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
	); err == nil || calls != 0 {
		t.Fatal("nil owner performed owner I/O")
	}
}
