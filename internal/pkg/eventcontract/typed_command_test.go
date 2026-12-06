package eventcontract

import (
	"context"
	"errors"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
)

type testTypedCmd struct {
	WorkspaceID string
	Value       string
}

type testTypedRes struct {
	Echo string
}

func TestBindAndSendOwnerCommandTypedRoundTripAndLaneBinding(t *testing.T) {
	hub := magicevent.NewHub(16)
	desc := TypedCommandDescriptor[testTypedCmd, testTypedRes]{
		Topic:       "/test/typed/command",
		Destination: "blocks/test",
		LaneKey: func(cmd testTypedCmd) string {
			return "state/test/" + cmd.WorkspaceID
		},
	}
	obs := magicevent.NewSimpleObserver("blocks/test", hub)
	var observedLane string
	err := RegisterOwnerHandler(func(topic string, fn magicevent.ObserverFunc) error {
		return func() error {
			if cdErr := obs.Subscribe(topic, fn); cdErr != nil {
				return cdErr
			}
			return nil
		}()
	}, desc, func(source string) error {
		if source != "application/workorchd" {
			return errors.New("unexpected source: " + source)
		}
		return nil
	}, func(ctx context.Context, callerSource string, cmd testTypedCmd) (testTypedRes, error) {
		observedLane = callerSource
		return testTypedRes{Echo: cmd.WorkspaceID + ":" + cmd.Value}, nil
	})
	if err != nil {
		t.Fatalf("RegisterOwnerHandler: %v", err)
	}
	defer func() { _ = obs.Unsubscribe(desc.Topic) }()

	// Authorized Send succeeds
	res, err := SendOwnerCommand(context.Background(), hub, "application/workorchd", desc, testTypedCmd{WorkspaceID: "ws-1", Value: "ok"})
	if err != nil || res.Echo != "ws-1:ok" || observedLane != "application/workorchd" {
		t.Fatalf("SendOwnerCommand = (%+v, %v), source=%q", res, err, observedLane)
	}

	// Unauthorized source fails closed
	if _, err := SendOwnerCommand(context.Background(), hub, "caller/forged", desc, testTypedCmd{WorkspaceID: "ws-1"}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("forged source err = %v, want ErrInvalidArgument", err)
	}

	// Fire-and-forget Post (nil result) does not invoke handler
	called := false
	handler := BindOwnerCommand(nil, func(_ context.Context, _ string, _ testTypedCmd) (testTypedRes, error) {
		called = true
		return testTypedRes{}, nil
	})
	handler(magicevent.NewEvent(desc.Topic, "application/workorchd", desc.Destination, magicevent.NewHeader(), testTypedCmd{}), nil)
	if called {
		t.Fatal("BindOwnerCommand invoked handler for Post (nil result)")
	}

	// Wrong payload type fails cleanly
	ev := magicevent.NewEvent(desc.Topic, "application/workorchd", desc.Destination, magicevent.NewHeader(), "wrong-type")
	if _, err := DecodeResult[testTypedRes](hub.Send(ev), desc.Topic); !errors.Is(err, common.ErrInvalidArgument) && !strings.Contains(err.Error(), "unexpected command payload") {
		t.Fatalf("wrong payload err = %v", err)
	}
}
