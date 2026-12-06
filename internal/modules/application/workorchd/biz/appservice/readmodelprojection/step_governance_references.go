package readmodelprojection

import (
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
)

func decisionStepID(item *governancemodel.Ticket) string {
	if item == nil {
		return ""
	}
	return string(item.StepID)
}

func approvalStepID(item *governancemodel.Approval) string {
	if item == nil {
		return ""
	}
	return string(item.StepID)
}
