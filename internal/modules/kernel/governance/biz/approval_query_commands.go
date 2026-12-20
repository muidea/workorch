package governance

import (
	"sort"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

func pageApprovals(items []*governancemodel.Approval, cursor string, limit int) ([]*governancemodel.Approval, string, error) {
	filtered := make([]*governancemodel.Approval, 0, len(items))
	for _, item := range items {
		if item != nil {
			filtered = append(filtered, governancemodel.CloneApproval(item))
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		return governanceevents.ApprovalCursor(filtered[i]) < governanceevents.ApprovalCursor(filtered[j])
	})
	start := 0
	if cursor != "" {
		found := false
		for idx, item := range filtered {
			if governanceevents.ApprovalCursor(item) == cursor {
				start, found = idx+1, true
				break
			}
		}
		if !found {
			return nil, "", common.ErrInvalidArgument
		}
	}
	if start >= len(filtered) {
		return nil, "", nil
	}
	end := start + limit
	if end >= len(filtered) {
		return filtered[start:], "", nil
	}
	return filtered[start:end], governanceevents.ApprovalCursor(filtered[end-1]), nil
}
