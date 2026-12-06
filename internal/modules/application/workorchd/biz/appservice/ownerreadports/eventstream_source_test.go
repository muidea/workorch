package ownerreadports

import (
	"context"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubEventStreamOwnerReadView struct {
	workorchprojectioncontract.EventStreamReadView
	called  bool
	queries []workorchprojectioncontract.EventRecordQuery
}

func (s *stubEventStreamOwnerReadView) ListEvents(_ context.Context, query workorchprojectioncontract.EventRecordQuery) ([]workorchprojectioncontract.Record, error) {
	s.called = true
	s.queries = append(s.queries, query)
	return []workorchprojectioncontract.Record{{ID: common.EventRecordID("evt-1")}}, nil
}

func TestListEventRecordsUsesDisplayReadView(t *testing.T) {
	hub := magicevent.NewHub(4)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	stub := &stubEventStreamOwnerReadView{}
	workorchdeps.RegisterEventStreamReadView(hub, stub)
	t.Cleanup(func() { workorchdeps.UnregisterEventStreamReadView(hub) })

	items, err := ListEventRecordsByOwnerCommand(context.Background(), hub, workorchprojectioncontract.EventRecordQuery{WorkspaceID: "ws-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !stub.called || len(items) != 1 || items[0].ID != "evt-1" {
		t.Fatalf("read view called=%v items=%+v", stub.called, items)
	}
}
