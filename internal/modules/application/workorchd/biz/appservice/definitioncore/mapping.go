package definitioncore

import (
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func MapGoal(item *workspacemodel.Goal) workorchdefinitioncontract.Goal {
	if item == nil {
		return workorchdefinitioncontract.Goal{}
	}
	return workorchdefinitioncontract.Goal{
		ID:                     string(item.ID),
		WorkspaceID:            string(item.WorkspaceID),
		Text:                   item.Text,
		DefinitionRevision:     item.DefinitionRevision,
		PreviousDefinitionHash: item.PreviousDefinitionHash,
		PreviousGoalID:         string(item.PreviousGoalID),
		LineageState:           item.LineageState,
	}
}

func MapGoals(items []*workspacemodel.Goal) []workorchdefinitioncontract.Goal {
	ret := make([]workorchdefinitioncontract.Goal, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		ret = append(ret, MapGoal(item))
	}
	return ret
}

func MapDoD(item *workspacemodel.DoD) workorchdefinitioncontract.DoD {
	if item == nil {
		return workorchdefinitioncontract.DoD{}
	}
	return workorchdefinitioncontract.DoD{
		ID:                     string(item.ID),
		WorkspaceID:            string(item.WorkspaceID),
		Items:                  append([]string(nil), item.Items...),
		State:                  string(item.State),
		DefinitionRevision:     item.DefinitionRevision,
		PreviousDefinitionHash: item.PreviousDefinitionHash,
		PreviousDoDID:          string(item.PreviousDoDID),
		LineageState:           item.LineageState,
	}
}

func MapDoDs(items []*workspacemodel.DoD) []workorchdefinitioncontract.DoD {
	ret := make([]workorchdefinitioncontract.DoD, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		ret = append(ret, MapDoD(item))
	}
	return ret
}
