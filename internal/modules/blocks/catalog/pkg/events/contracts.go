package events

import "github.com/muidea/workorch/internal/pkg/eventcontract"

const contractOwner = "catalog"

func Contracts() []eventcontract.Contract {
	ret := []eventcontract.Contract{}
	ret = append(ret, eventcontract.Build(contractOwner, eventcontract.CommandClassRead, eventcontract.LanePolicyQuery,
		TopicSoulCommandValidateCapability,
		TopicObserveRegistryCatalog,
		TopicMCPCommandGetServer,
		TopicMCPCommandReadRegistrySnapshot,
		TopicObservePreparationInventory,
		TopicMemoryCommandListByWorkspace,
	)...)
	ret = append(ret, eventcontract.Build(contractOwner, eventcontract.CommandClassWrite, eventcontract.LanePolicyState,
		TopicSoulCommandCreate,
		TopicSoulCommandUpdate,
		TopicSoulCommandDelete,
		TopicSoulCommandEnsureDefaults,
		TopicSkillCommandCreate,
		TopicMCPCommandCreateServer,
		TopicMCPCommandUpdateServer,
		TopicMCPCommandCreateCapability,
		TopicMCPCommandUpdateCapability,
		TopicMCPCommandEnsureDefaults,
		TopicMemoryCommandCreate,
		TopicMemoryCommandUpdate,
		TopicMemoryCommandDelete,
		TopicMemoryRecallTraceCommandUpsert,
	)...)
	ret = append(ret, eventcontract.Build(contractOwner, eventcontract.CommandClassNotify, eventcontract.LanePolicyState,
		TopicMemoryCreated,
		TopicMemoryUpdated,
		TopicMemoryDeleted,
		TopicMemoryRecallRecorded,
	)...)
	return ret
}
