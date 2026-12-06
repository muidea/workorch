package governance

import (
	"fmt"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/events"
)

func bindOwnerLane(event magicevent.Event, ownerContracts []eventcontract.Contract, topic string, subjectType string, subjectID string, workspaceID common.WorkspaceID, runID common.RunID, stepID common.StepID) {
	if event == nil {
		return
	}
	event.BindLaneKey(events.EventHubLaneKeyFor(ownerContracts, topic, eventcontract.LaneScope{
		SubjectType: subjectType,
		SubjectID:   subjectID,
		WorkspaceID: string(workspaceID),
		RunID:       string(runID),
		StepID:      string(stepID),
	}))
}

func decodeOwnerEventResponse[Result any](response magicevent.Result, topic string) (Result, error) {
	var zero Result
	if response == nil {
		return zero, common.ErrInvalidArgument
	}
	if err := response.Error(); err != nil {
		return zero, err
	}
	data, resultErr := response.Get()
	if resultErr != nil {
		return zero, resultErr
	}
	result, ok := data.(Result)
	if !ok {
		return zero, fmt.Errorf("%w: event %s result type %T", common.ErrInvalidArgument, topic, data)
	}
	return result, nil
}

func unwrapOwnerEventResult[Result any](response magicevent.Result, nilErr error) (Result, any, bool, error) {
	var zero Result
	if response == nil {
		return zero, nil, false, nilErr
	}
	if resultErr := response.Error(); resultErr != nil {
		if resultErr.Cause != nil {
			return zero, nil, false, resultErr.Cause
		}
		return zero, nil, false, resultErr
	}
	data, resultErr := response.Get()
	if resultErr != nil {
		if resultErr.Cause != nil {
			return zero, nil, false, resultErr.Cause
		}
		return zero, nil, false, resultErr
	}
	result, ok := data.(Result)
	return result, data, ok, nil
}

func setGovernanceMagicResult[Result any](result magicevent.Result, data Result, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(data, nil)
}

func runResponse[Result any](response magicevent.Result, topic string) (Result, error) {
	return decodeOwnerEventResponse[Result](response, topic)
}

func workspaceResponse[Response any](response magicevent.Result, topic string) (Response, error) {
	return decodeOwnerEventResponse[Response](response, topic)
}

func memoryResponse[Response any](response magicevent.Result, topic string) (Response, error) {
	return decodeOwnerEventResponse[Response](response, topic)
}
