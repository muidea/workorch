package appservice

import "github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"

func ownerReaderCandidatesFromReadModelDependencies(deps readModelDependencies) readmodelports.OwnerReaderCandidates {
	return readmodelports.OwnerReaderCandidates{
		Workspaces:            deps.workspaces,
		Goals:                 deps.goals,
		DoDs:                  deps.dods,
		Runs:                  deps.runs,
		Results:               deps.results,
		Artifacts:             deps.artifacts,
		ArtifactContinuations: deps.artifactContinuations,
		EventRecords:          deps.eventRecords,
		MemoryRecalls:         deps.memoryRecalls,
		MCPCapabilities:       deps.mcpCapabilities,
		AutoGovernanceTraces:  deps.autoGovernanceTraces,
		Tickets:               deps.tickets,
		Resolutions:           deps.resolutions,
		Approvals:             deps.approvals,
	}
}
