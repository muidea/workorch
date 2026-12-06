package eventcontract

import (
	"context"
	"errors"
	"fmt"
	"strings"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
)

// TypedCommandDescriptor binds an EventHub topic, destination owner, contract
// metadata, and optional lane resolver to concrete Cmd/Res value types.
type TypedCommandDescriptor[Cmd any, Res any] struct {
	Topic       string
	Destination string
	Metadata    Metadata
	LaneKey     func(cmd Cmd) string
}

func wrapEventError(code cd.Code, err error) *cd.Error {
	if err == nil {
		return nil
	}
	var cdErr *cd.Error
	if errors.As(err, &cdErr) && cdErr != nil {
		return cdErr
	}
	return &cd.Error{Code: code, Message: err.Error(), Cause: err}
}

// UnpackCommand validates result != nil (rejecting fire-and-forget Post),
// validates source when validateSource is supplied, and type-asserts Cmd.
func UnpackCommand[Cmd any](event magicevent.Event, result magicevent.Result, validateSource func(source string) error) (Cmd, bool) {
	var zero Cmd
	if result == nil {
		return zero, false
	}
	if event == nil {
		err := fmt.Errorf("%w: nil event", common.ErrInvalidArgument)
		result.Set(nil, wrapEventError(cd.IllegalParam, err))
		return zero, false
	}
	if validateSource != nil {
		if err := validateSource(event.Source()); err != nil {
			wrapped := fmt.Errorf("%w: %v", common.ErrInvalidArgument, err)
			result.Set(nil, wrapEventError(cd.IllegalParam, wrapped))
			return zero, false
		}
	}
	raw := event.Data()
	cmd, ok := raw.(Cmd)
	if !ok {
		err := fmt.Errorf("%w: unexpected command payload %T", common.ErrInvalidArgument, raw)
		result.Set(nil, wrapEventError(cd.IllegalParam, err))
		return zero, false
	}
	return cmd, true
}

// BindOwnerCommand adapts a typed handler into a magicCommon ObserverFunc that
// rejects Post calls, enforces source validation, and writes (Res, err).
func BindOwnerCommand[Cmd any, Res any](
	validateSource func(source string) error,
	fn func(ctx context.Context, callerSource string, cmd Cmd) (Res, error),
) magicevent.ObserverFunc {
	return func(ev magicevent.Event, result magicevent.Result) {
		cmd, ok := UnpackCommand[Cmd](ev, result, validateSource)
		if !ok {
			return
		}
		res, err := fn(ev.Context(), ev.Source(), cmd)
		if err != nil {
			result.Set(nil, wrapEventError(cd.Unexpected, err))
			return
		}
		result.Set(res, nil)
	}
}

// RegisterOwnerHandler subscribes a typed command handler through the owner's
// checked subscription function (preserving Base.SubscribeFuncChecked ledgers).
func RegisterOwnerHandler[Cmd any, Res any](
	subscribe func(topic string, fn magicevent.ObserverFunc) error,
	desc TypedCommandDescriptor[Cmd, Res],
	validateSource func(source string) error,
	fn func(ctx context.Context, callerSource string, cmd Cmd) (Res, error),
) error {
	if subscribe == nil || strings.TrimSpace(desc.Topic) == "" {
		return common.ErrInvalidArgument
	}
	return subscribe(desc.Topic, BindOwnerCommand(validateSource, fn))
}

// DecodeResult extracts concrete Res from a synchronous EventHub Result.
func DecodeResult[Res any](response magicevent.Result, topic string) (Res, error) {
	var zero Res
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
	result, ok := data.(Res)
	if !ok {
		return zero, fmt.Errorf("%w: event %s result type %T", common.ErrInvalidArgument, topic, data)
	}
	return result, nil
}

// SendOwnerCommand creates a scoped EventHub event, binds its lane key if
// present, performs synchronous Send, and decodes concrete Res.
func SendOwnerCommand[Cmd any, Res any](
	ctx context.Context,
	hub magicevent.Hub,
	callerSource string,
	desc TypedCommandDescriptor[Cmd, Res],
	cmd Cmd,
) (Res, error) {
	var zero Res
	if hub == nil || strings.TrimSpace(desc.Topic) == "" || strings.TrimSpace(desc.Destination) == "" {
		return zero, common.ErrInvalidArgument
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ev := magicevent.NewEventWithContext(desc.Topic, callerSource, desc.Destination, magicevent.NewHeader(), ctx, cmd)
	if desc.LaneKey != nil {
		if laneKey := strings.TrimSpace(desc.LaneKey(cmd)); laneKey != "" {
			ev.BindLaneKey(laneKey)
		}
	}
	return DecodeResult[Res](hub.Send(ev), desc.Topic)
}
