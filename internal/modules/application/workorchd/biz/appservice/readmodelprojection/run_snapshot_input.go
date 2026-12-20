package readmodelprojection

import (
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type RunSnapshotModelInput struct {
	Workspace             *workspacemodel.Workspace
	Run                   *runmodel.Run
	Results               []*resultmodel.Result
	Artifacts             []*resultmodel.Artifact
	ArtifactContinuations []*orchestratormodel.ArtifactContinuation
	EventRecords          []*eventstreammodel.EventRecord
	LLMUsageEventRecords  []*eventstreammodel.EventRecord
	LLMUsageLoaded        bool
	LLMUsageLimited       bool
	MemoryRecallTraces    []*catalogmodel.MemoryRecallTrace
	Decisions             []projectioncontract.Decision
	SelectedTicket        *governancemodel.Ticket
	SelectedResolution    *governancemodel.Resolution
	Approvals             []projectioncontract.Approval
	SelectedApproval      *governancemodel.Approval
	MCPCapabilities       []*catalogmodel.Capability
	PublishedEvents       []eventstreamevents.EventRecordData
}
