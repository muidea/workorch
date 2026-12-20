package readmodelports

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelprojection"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
)

func (models runSnapshotModels) projectionInput(item *runmodel.Run) readmodelprojection.RunSnapshotModelInput {
	return readmodelprojection.RunSnapshotModelInput{
		Workspace:             models.Workspace,
		Run:                   item,
		Results:               models.Results,
		Artifacts:             models.Artifacts,
		ArtifactContinuations: models.ArtifactContinuations,
		EventRecords:          models.EventRecords,
		LLMUsageEventRecords:  models.LLMUsageEventRecords,
		LLMUsageLoaded:        models.LLMUsageLoaded,
		LLMUsageLimited:       models.LLMUsageLimited,
		MemoryRecallTraces:    models.MemoryRecallTraces,
		Decisions:             models.Decisions.Items,
		Approvals:             models.Approvals.Items,
		MCPCapabilities:       models.MCPCapabilities,
	}
}
