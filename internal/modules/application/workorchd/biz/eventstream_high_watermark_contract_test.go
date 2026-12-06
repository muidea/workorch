package biz

import (
	"context"
	"errors"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubEventStreamReadView struct {
	workorchprojectioncontract.EventStreamReadView
	getHighWatermarks func(context.Context, []common.WorkspaceID) ([]workorchprojectioncontract.WorkspaceHighWatermark, error)
}

func (s stubEventStreamReadView) GetHighWatermarks(ctx context.Context, workspaceIDs []common.WorkspaceID) ([]workorchprojectioncontract.WorkspaceHighWatermark, error) {
	return s.getHighWatermarks(ctx, workspaceIDs)
}

func TestReadWorkspaceProjectionHighWatermarksRejectsResultContractDrift(t *testing.T) {
	for name, watermarks := range map[string][]workorchprojectioncontract.WorkspaceHighWatermark{
		"missing scope": {{WorkspaceID: "ws-a", Revision: 1}},
		"injected scope": {
			{WorkspaceID: "ws-a", Revision: 1},
			{WorkspaceID: "ws-c", Revision: 2},
		},
		"negative revision": {
			{WorkspaceID: "ws-a", Revision: -1},
			{WorkspaceID: "ws-b", Revision: 2},
		},
		"noncanonical order": {
			{WorkspaceID: "ws-b", Revision: 2},
			{WorkspaceID: "ws-a", Revision: 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			hub := magicevent.NewHub(8)
			t.Cleanup(func() { hub.Terminate(ctx) })
			items := watermarks
			workorchdeps.RegisterEventStreamReadView(hub, stubEventStreamReadView{
				getHighWatermarks: func(context.Context, []common.WorkspaceID) ([]workorchprojectioncontract.WorkspaceHighWatermark, error) {
					return items, nil
				},
			})
			t.Cleanup(func() { workorchdeps.UnregisterEventStreamReadView(hub) })
			owner := &Biz{Base: basebiz.New(ModuleID, hub, nil)}
			_, err := owner.readWorkspaceProjectionHighWatermarks(ctx, []common.WorkspaceID{"ws-b", "ws-a"})
			if !errors.Is(err, common.ErrInvalidArgument) {
				t.Fatalf("result drift error = %v, want invalid argument", err)
			}
		})
	}
}

func TestReadWorkspaceProjectionHighWatermarksReturnsDetachedCanonicalResult(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(8)
	t.Cleanup(func() { hub.Terminate(ctx) })
	shared := []workorchprojectioncontract.WorkspaceHighWatermark{{WorkspaceID: "ws-a", Revision: 1}, {WorkspaceID: "ws-b", Revision: 2}}
	workorchdeps.RegisterEventStreamReadView(hub, stubEventStreamReadView{
		getHighWatermarks: func(context.Context, []common.WorkspaceID) ([]workorchprojectioncontract.WorkspaceHighWatermark, error) {
			return shared, nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterEventStreamReadView(hub) })
	owner := &Biz{Base: basebiz.New(ModuleID, hub, nil)}
	items, err := owner.readWorkspaceProjectionHighWatermarks(ctx, []common.WorkspaceID{"ws-b", "ws-a", "ws-b"})
	if err != nil {
		t.Fatal(err)
	}
	items[0].Revision = 99
	if shared[0].Revision != 1 {
		t.Fatalf("high-watermark result aliases owner response: %+v", shared)
	}
}
