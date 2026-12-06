package readmodelprojection

import governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"

func selectApprovalPageWindow(items []*governancemodel.Approval, limit int, cursorAfterID string) ([]*governancemodel.Approval, string, bool) {
	started := cursorAfterID == ""
	selected := make([]*governancemodel.Approval, 0, min(limit, len(items)))
	hasMore := false
	for _, item := range items {
		if item == nil {
			continue
		}
		if !started {
			if governanceCursorMatches(cursorAfterID, string(item.WorkspaceID), string(item.ID)) {
				started = true
			}
			continue
		}
		if len(selected) >= limit {
			hasMore = true
			break
		}
		selected = append(selected, item)
	}
	nextCursor := ""
	if len(selected) > 0 {
		last := selected[len(selected)-1]
		nextCursor = governanceScopedCursor(string(last.WorkspaceID), string(last.ID))
	}
	return selected, nextCursor, hasMore
}
