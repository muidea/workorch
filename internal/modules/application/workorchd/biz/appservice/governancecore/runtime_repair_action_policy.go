package governancecore

import governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"

func NormalizeRuntimeRepairRecoveryActionByTicketPolicy(ticket *governancemodel.Ticket, action string) string {
	action = NormalizeRuntimeRepairRecoveryAction(action)
	if action == "terminate" {
		return action
	}
	if ticket == nil || len(ticket.Context.Fields) == 0 {
		return action
	}
	allowed := RuntimeRepairAllowedRecoveryActions(ticket.Context)
	if len(allowed) == 0 || ContainsRuntimeRepairRecoveryAction(allowed, action) {
		return action
	}
	for _, candidate := range []string{"replan", "provide_information", "retry_same_step", "terminate"} {
		if ContainsRuntimeRepairRecoveryAction(allowed, candidate) {
			return candidate
		}
	}
	return ""
}
