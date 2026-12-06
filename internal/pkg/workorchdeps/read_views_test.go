package workorchdeps

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubEventStreamReadView struct {
	workorchprojectioncontract.EventStreamReadView
	tag string
}

type stubApplicationReadView struct {
	workorchprojectioncontract.ApplicationReadView
	tag string
}

func TestReadViewRegistryAccessControlAndHubIsolation(t *testing.T) {
	ctx := context.Background()
	hubA := magicevent.NewHub(4)
	hubB := magicevent.NewHub(4)
	defer hubA.Terminate(ctx)
	defer hubB.Terminate(ctx)

	if _, err := ResolveDisplayReadViews(nil, ConsumerWorkorchD); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("nil hub display resolve error = %v, want ErrInvalidArgument", err)
	}
	if _, err := ResolveDisplayReadViews(hubA, "kernel/orchestrator"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unauthorized consumer display resolve error = %v, want ErrInvalidArgument", err)
	}
	if _, err := ResolveApplicationReadView(hubA, "kernel/workspace"); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("unauthorized consumer app resolve error = %v, want ErrInvalidArgument", err)
	}

	viewA := &stubEventStreamReadView{tag: "hubA"}
	viewB := &stubEventStreamReadView{tag: "hubB"}
	appA := &stubApplicationReadView{tag: "appA"}
	RegisterEventStreamReadView(hubA, viewA)
	RegisterEventStreamReadView(hubB, viewB)
	RegisterApplicationReadView(hubA, appA)
	t.Cleanup(func() {
		UnregisterEventStreamReadView(hubA)
		UnregisterEventStreamReadView(hubB)
		UnregisterApplicationReadView(hubA)
	})

	viewsA, err := ResolveDisplayReadViews(hubA, ConsumerWorkorchD)
	if err != nil {
		t.Fatalf("ResolveDisplayReadViews(hubA) error = %v", err)
	}
	if viewsA.EventStream != viewA {
		t.Fatalf("hubA EventStream = %v, want %v", viewsA.EventStream, viewA)
	}
	viewsB, err := ResolveDisplayReadViews(hubB, ConsumerWorkorchD)
	if err != nil {
		t.Fatalf("ResolveDisplayReadViews(hubB) error = %v", err)
	}
	if viewsB.EventStream != viewB {
		t.Fatalf("hubB EventStream = %v, want %v", viewsB.EventStream, viewB)
	}

	gotApp, err := ResolveApplicationReadView(hubA, ConsumerWorkorchService)
	if err != nil || gotApp != appA {
		t.Fatalf("ResolveApplicationReadView(hubA) = (%v, %v), want %v", gotApp, err, appA)
	}
	if _, err := ResolveApplicationReadView(hubB, ConsumerWorkorchService); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("ResolveApplicationReadView(hubB) error = %v, want ErrNotFound", err)
	}

	UnregisterEventStreamReadView(hubA)
	viewsAAfter, err := ResolveDisplayReadViews(hubA, ConsumerWorkorchD)
	if err != nil || viewsAAfter.EventStream != nil {
		t.Fatalf("hubA after unregister = (%+v, %v), want nil EventStream", viewsAAfter, err)
	}
}
