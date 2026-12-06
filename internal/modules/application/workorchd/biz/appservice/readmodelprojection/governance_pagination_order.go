package readmodelprojection

import (
	"sort"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
)

func orderedApprovalsForGovernancePage(items []*governancemodel.Approval) []*governancemodel.Approval {
	ordered := append([]*governancemodel.Approval(nil), items...)
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left == nil || right == nil {
			return right != nil
		}
		return governancePageCreatedIDBefore(left.CreatedAt, right.CreatedAt, string(left.ID), string(right.ID))
	})
	return ordered
}

func orderedDecisionTicketsForGovernancePage(items []*governancemodel.Ticket) []*governancemodel.Ticket {
	ordered := append([]*governancemodel.Ticket(nil), items...)
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left == nil || right == nil {
			return right != nil
		}
		return governancePageCreatedIDBefore(left.CreatedAt, right.CreatedAt, string(left.ID), string(right.ID))
	})
	return ordered
}
