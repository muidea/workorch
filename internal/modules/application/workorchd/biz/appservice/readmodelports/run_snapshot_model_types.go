package readmodelports

import (
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type runSnapshotModels struct {
	Workspace             *workspacemodel.Workspace
	Results               []*resultmodel.Result
	Artifacts             []*resultmodel.Artifact
	ArtifactContinuations []*orchestratormodel.ArtifactContinuation
	EventRecords          []*eventstreammodel.EventRecord
	LLMUsageEventRecords  []*eventstreammodel.EventRecord
	LLMUsageLoaded        bool
	LLMUsageLimited       bool
	MemoryRecallTraces    []*catalogmodel.MemoryRecallTrace
	Decisions             RunDecisions
	Approvals             RunApprovals
	MCPCapabilities       []*catalogmodel.Capability
}
