package readmodelports

import (
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
)

func NewOwnerReaders(hub magicevent.Hub) (OwnerReaders, error) {
	if hub == nil {
		return OwnerReaders{}, common.ErrInvalidArgument
	}
	return OwnerReaders{
		Workspaces:            WorkspaceReader{Hub: hub},
		Goals:                 GoalReader{Hub: hub},
		DoDs:                  DoDReader{Hub: hub},
		Runs:                  RunReader{Hub: hub},
		Results:               ResultReader{Hub: hub},
		Artifacts:             ArtifactReader{Hub: hub},
		ArtifactContinuations: ArtifactContinuationReader{Hub: hub},
		EventRecords:          EventRecordReader{Hub: hub},
		MemoryRecalls:         MemoryRecallTraceReader{Hub: hub},
		MCPCapabilities:       MCPCapabilityReader{Hub: hub},
		AutoGovernanceTraces:  AutoGovernanceTraceReader{Hub: hub},
		Tickets:               DecisionTicketReader{Hub: hub},
		Resolutions:           DecisionResolutionReader{Hub: hub},
		Approvals:             ApprovalReader{Hub: hub},
	}, nil
}
