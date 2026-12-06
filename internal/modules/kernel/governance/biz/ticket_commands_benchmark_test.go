package governance

import (
	"fmt"
	"testing"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

var decisionTicketPageBenchmarkSink []*governancemodel.Ticket

func BenchmarkDecisionTicketInventoryPage100K(b *testing.B) {
	items := make([]*governancemodel.Ticket, 100_000)
	for idx := range items {
		items[idx] = &governancemodel.Ticket{
			ID:          common.TicketID(fmt.Sprintf("ticket-%06d", idx)),
			WorkspaceID: common.WorkspaceID(fmt.Sprintf("workspace-%03d", idx%100)),
			RunID:       common.RunID(fmt.Sprintf("run-%06d", idx)),
			State:       common.DecisionTicketStateOpen,
		}
	}
	cursor := governanceevents.TicketCursor(items[len(items)/2])
	b.ReportAllocs()
	b.ResetTimer()
	for idx := 0; idx < b.N; idx++ {
		page, _, err := paginateDecisionTickets(items, cursor, governanceevents.MaxListLimit)
		if err != nil {
			b.Fatal(err)
		}
		decisionTicketPageBenchmarkSink = page
	}
}
