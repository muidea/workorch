package appmodelcore

import (
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func WorkspaceSoulBindingsFromModel(workspaceID common.WorkspaceID, defaultSoulID common.SoulID, bindings map[string]common.SoulID) workorchdefinitioncontract.WorkspaceSoulBindings {
	return workorchdefinitioncontract.WorkspaceSoulBindings{
		WorkspaceID:     string(workspaceID),
		DefaultSoulID:   string(defaultSoulID),
		Bindings:        MapSoulBindingIDs(bindings),
		PriorityPolicy:  SoulRoutingPriorityPolicy(),
		AvailableStages: SoulBindingStages(),
	}
}
