package readmodelports

import (
	"context"
	"errors"
	"sync"
	"testing"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

type fakeDecisionResolutionReader struct {
	mu          sync.Mutex
	items       map[common.TicketID]*governancemodel.Resolution
	scopedItems map[string]*governancemodel.Resolution
	calls       []common.TicketID
	err         error
}

func (f *fakeDecisionResolutionReader) GetByTicketID(ctx context.Context, ticketID common.TicketID) (*governancemodel.Resolution, error) {
	f.mu.Lock()
	f.calls = append(f.calls, ticketID)
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	if f.scopedItems != nil {
		key := string(common.RuntimeWorkspaceIDFromContext(ctx)) + "\x00" + string(ticketID)
		if item := f.scopedItems[key]; item != nil {
			return item, nil
		}
	}
	item := f.items[ticketID]
	if item == nil {
		return nil, common.ErrNotFound
	}
	return item, nil
}

func TestResolutionsForTicketsReadsOnlyResolvedTickets(t *testing.T) {
	reader := &fakeDecisionResolutionReader{
		items: map[common.TicketID]*governancemodel.Resolution{
			"ticket-1": {ID: "resolution-1", TicketID: "ticket-1"},
		},
	}
	items := []*governancemodel.Ticket{
		{ID: "ticket-1", State: common.DecisionTicketStateResolved},
		{ID: "ticket-2", State: common.DecisionTicketStateOpen},
		nil,
	}

	got, err := ResolutionsForTickets(context.Background(), reader, items)
	if err != nil {
		t.Fatalf("ResolutionsForTickets: %v", err)
	}
	if len(reader.calls) != 1 || reader.calls[0] != "ticket-1" {
		t.Fatalf("calls = %+v, want [ticket-1]", reader.calls)
	}
	if got[decisionResolutionMapKey(items[0])] == nil || got[decisionResolutionMapKey(items[0])].ID != "resolution-1" {
		t.Fatalf("resolution map = %+v", got)
	}
}

func TestResolutionsForTicketsScopesDuplicateTicketIDs(t *testing.T) {
	items := []*governancemodel.Ticket{
		{ID: "ticket-shared", WorkspaceID: "ws-a", State: common.DecisionTicketStateResolved},
		{ID: "ticket-shared", WorkspaceID: "ws-b", State: common.DecisionTicketStateResolved},
	}
	reader := &fakeDecisionResolutionReader{
		scopedItems: map[string]*governancemodel.Resolution{
			"ws-a\x00ticket-shared": {ID: "resolution-a", TicketID: "ticket-shared"},
			"ws-b\x00ticket-shared": {ID: "resolution-b", TicketID: "ticket-shared"},
		},
	}

	got, err := ResolutionsForTickets(context.Background(), reader, items)
	if err != nil {
		t.Fatalf("ResolutionsForTickets: %v", err)
	}
	if got[decisionResolutionMapKey(items[0])].ID != "resolution-a" || got[decisionResolutionMapKey(items[1])].ID != "resolution-b" {
		t.Fatalf("resolution map = %+v, want workspace-scoped resolutions", got)
	}
}

func TestResolutionsForTicketsIgnoresMissingResolution(t *testing.T) {
	reader := &fakeDecisionResolutionReader{}

	got, err := ResolutionsForTickets(context.Background(), reader, []*governancemodel.Ticket{
		{ID: "ticket-missing", State: common.DecisionTicketStateResolved},
	})
	if err != nil {
		t.Fatalf("ResolutionsForTickets: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got = %+v, want empty map", got)
	}
}

func TestResolutionsForTicketsReturnsReaderError(t *testing.T) {
	wantErr := errors.New("reader failed")
	reader := &fakeDecisionResolutionReader{err: wantErr}

	_, err := ResolutionsForTickets(context.Background(), reader, []*governancemodel.Ticket{
		{ID: "ticket-1", State: common.DecisionTicketStateResolved},
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
}

func TestResolutionsForTicketsAllowsNilReader(t *testing.T) {
	got, err := ResolutionsForTickets(context.Background(), nil, []*governancemodel.Ticket{
		{ID: "ticket-1", State: common.DecisionTicketStateResolved},
	})
	if err != nil {
		t.Fatalf("ResolutionsForTickets: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got = %+v, want empty map", got)
	}
}
