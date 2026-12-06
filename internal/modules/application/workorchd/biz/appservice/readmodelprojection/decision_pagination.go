package readmodelprojection

import (
	"strings"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func pageDecisionTickets(items []*governancemodel.Ticket, query workorchprojectioncontract.RunResourcePageQuery) ([]*governancemodel.Ticket, int, string, string, bool) {
	query = query.Normalized(decisionPageLimit, maxDecisionPageLimit)
	limit := query.Limit
	items = orderedDecisionTicketsForGovernancePage(items)
	cursorAfterID := strings.TrimSpace(query.CursorAfterID)
	selected, nextCursor, hasMore := selectDecisionPageWindow(items, limit, cursorAfterID)
	return selected, limit, cursorAfterID, nextCursor, hasMore
}
