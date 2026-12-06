package events

import (
	modulecommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
)

const definitionPackage = "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
const CommandDestination = modulecommon.ModuleID

func MessageContracts() []eventcontract.MessageContract {
	var ret []eventcontract.MessageContract
	ret = append(ret, soulMessageContracts()...)
	ret = append(ret, skillMessageContracts()...)
	ret = append(ret, mcpMessageContracts()...)
	ret = append(ret, memoryMessageContracts()...)
	return ret
}
