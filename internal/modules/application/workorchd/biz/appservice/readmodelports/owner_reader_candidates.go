package readmodelports

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
)

type OwnerReaderCandidates struct {
	Workspaces            readmodelcore.WorkspaceReader
	Goals                 readmodelcore.GoalReader
	DoDs                  readmodelcore.DoDReader
	Runs                  readmodelcore.RunReader
	Results               readmodelcore.ResultReader
	Artifacts             readmodelcore.ArtifactReader
	ArtifactContinuations readmodelcore.ArtifactContinuationReader
	EventRecords          readmodelcore.EventRecordReader
	MemoryRecalls         readmodelcore.MemoryRecallTraceReader
	MCPCapabilities       readmodelcore.MCPCapabilityReader
	AutoGovernanceTraces  readmodelcore.AutoGovernanceTraceReader
	Tickets               readmodelcore.DecisionTicketReader
	Resolutions           readmodelcore.DecisionResolutionReader
	Approvals             readmodelcore.ApprovalReader
}

func (c OwnerReaderCandidates) RunSnapshotReaders(owner OwnerReaders, published []eventstreamevents.EventRecordData) RunSnapshotReaders {
	if c.Matches(owner) {
		return owner.RunSnapshotReaders(published)
	}
	return RunSnapshotReaders{
		Workspaces:            c.Workspaces,
		Runs:                  c.Runs,
		Results:               c.Results,
		Artifacts:             c.Artifacts,
		ArtifactContinuations: c.ArtifactContinuations,
		EventRecords:          c.EventRecords,
		MemoryRecalls:         c.MemoryRecalls,
		Tickets:               c.Tickets,
		Resolutions:           c.Resolutions,
		Approvals:             c.Approvals,
		AutoGovernanceTraces:  c.AutoGovernanceTraces,
		MCPCapabilities:       c.MCPCapabilities,
		Published:             published,
	}
}
