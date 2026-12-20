package appservice

import (
	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
)

type readModelDependencies struct {
	ownerReaders          readmodelports.OwnerReaders
	workspaces            readmodelcore.WorkspaceReader
	goals                 readmodelcore.GoalReader
	dods                  readmodelcore.DoDReader
	runs                  readmodelcore.RunReader
	results               readmodelcore.ResultReader
	artifacts             readmodelcore.ArtifactReader
	artifactContinuations readmodelcore.ArtifactContinuationReader
	eventRecords          readmodelcore.EventRecordReader
	memoryRecalls         readmodelcore.MemoryRecallTraceReader
	mcpCapabilities       readmodelcore.MCPCapabilityReader
	autoGovernanceTraces  readmodelcore.AutoGovernanceTraceReader
	tickets               readmodelcore.DecisionTicketReader
	resolutions           readmodelcore.DecisionResolutionReader
	approvals             readmodelcore.ApprovalReader
	commandHub            magicevent.Hub
	published             []eventstreamevents.EventRecordData
	loadConfig            func() (workorchconfig.Config, error)
}

func readModelDependenciesFromSession(session *runtimecore.Session) (readModelDependencies, error) {
	commandHub, err := session.RequiredCommandHub()
	if err != nil {
		return readModelDependencies{}, err
	}
	readers, err := readmodelports.NewOwnerReaders(commandHub)
	if err != nil {
		return readModelDependencies{}, err
	}

	var published []eventstreamevents.EventRecordData
	if session.Runtime != nil {
		published = session.Runtime.PublishedEventRecords()
	}

	return readModelDependencies{
		ownerReaders:          readers,
		workspaces:            readers.Workspaces,
		goals:                 readers.Goals,
		dods:                  readers.DoDs,
		runs:                  readers.Runs,
		results:               readers.Results,
		artifacts:             readers.Artifacts,
		artifactContinuations: readers.ArtifactContinuations,
		eventRecords:          readers.EventRecords,
		memoryRecalls:         readers.MemoryRecalls,
		mcpCapabilities:       readers.MCPCapabilities,
		autoGovernanceTraces:  readers.AutoGovernanceTraces,
		tickets:               readers.Tickets,
		resolutions:           readers.Resolutions,
		approvals:             readers.Approvals,
		commandHub:            commandHub,
		published:             published,
		loadConfig:            session.ConfigLoader(),
	}, nil
}
