package readmodelprojection

import (
	"strings"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func pageApprovals(items []*governancemodel.Approval, query workorchprojectioncontract.RunResourcePageQuery) ([]*governancemodel.Approval, int, string, string, bool) {
	query = query.Normalized(approvalPageLimit, maxApprovalPageLimit)
	limit := query.Limit
	items = orderedApprovalsForGovernancePage(items)
	cursorAfterID := strings.TrimSpace(query.CursorAfterID)
	selected, nextCursor, hasMore := selectApprovalPageWindow(items, limit, cursorAfterID)
	return selected, limit, cursorAfterID, nextCursor, hasMore
}
