package readmodelports

import (
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
)

type OwnerReaders struct {
	Workspaces            WorkspaceReader
	Goals                 GoalReader
	DoDs                  DoDReader
	Runs                  RunReader
	Results               ResultReader
	Artifacts             ArtifactReader
	ArtifactContinuations ArtifactContinuationReader
	EventRecords          EventRecordReader
	MemoryRecalls         MemoryRecallTraceReader
	MCPCapabilities       MCPCapabilityReader
	AutoGovernanceTraces  AutoGovernanceTraceReader
	Tickets               DecisionTicketReader
	Resolutions           DecisionResolutionReader
	Approvals             ApprovalReader
}

func (r OwnerReaders) RunSnapshotReaders(published []eventstreamevents.EventRecordData) RunSnapshotReaders {
	return RunSnapshotReaders{
		Workspaces:            r.Workspaces,
		Runs:                  r.Runs,
		Results:               r.Results,
		Artifacts:             r.Artifacts,
		ArtifactContinuations: r.ArtifactContinuations,
		EventRecords:          r.EventRecords,
		MemoryRecalls:         r.MemoryRecalls,
		Tickets:               r.Tickets,
		Resolutions:           r.Resolutions,
		Approvals:             r.Approvals,
		AutoGovernanceTraces:  r.AutoGovernanceTraces,
		MCPCapabilities:       r.MCPCapabilities,
		Published:             published,
	}
}

func (r OwnerReaders) WorkspaceSnapshotReaders(published []eventstreamevents.EventRecordData) WorkspaceSnapshotReaders {
	return WorkspaceSnapshotReaders{
		Workspaces:            r.Workspaces,
		Goals:                 r.Goals,
		DoDs:                  r.DoDs,
		Runs:                  r.Runs,
		Results:               r.Results,
		Artifacts:             r.Artifacts,
		ArtifactContinuations: r.ArtifactContinuations,
		EventRecords:          r.EventRecords,
		Tickets:               r.Tickets,
		Resolutions:           r.Resolutions,
		Approvals:             r.Approvals,
		AutoGovernanceTraces:  r.AutoGovernanceTraces,
		RunSnapshotReaders:    r.RunSnapshotReaders(published),
	}
}

func (r OwnerReaders) RunStatusReaders() RunStatusReaders {
	return RunStatusReaders{
		Runs:      r.Runs,
		Tickets:   r.Tickets,
		Approvals: r.Approvals,
	}
}
