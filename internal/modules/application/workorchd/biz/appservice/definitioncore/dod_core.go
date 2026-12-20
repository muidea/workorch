package definitioncore

import (
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/doditems"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: dod.go

func LatestWorkspaceDoD(items []*workspacemodel.DoD) *workspacemodel.DoD {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i] != nil && len(NormalizeDoDItems(items[i].Items)) > 0 {
			return items[i]
		}
	}
	return nil
}

func NormalizeDoDItems(items []string) []string {
	return doditems.Normalize(items)
}

func MergedDoDItems(existing []*workspacemodel.DoD, appended []string) []string {
	seen := map[string]struct{}{}
	ret := make([]string, 0, len(appended))
	for _, item := range existing {
		if item == nil {
			continue
		}
		for _, entry := range NormalizeDoDItems(item.Items) {
			if _, ok := seen[entry]; ok {
				continue
			}
			seen[entry] = struct{}{}
			ret = append(ret, entry)
		}
	}
	for _, entry := range NormalizeDoDItems(appended) {
		if _, ok := seen[entry]; ok {
			continue
		}
		seen[entry] = struct{}{}
		ret = append(ret, entry)
	}
	return ret
}

// source: mapping.go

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

// source: consolidation.go

type GoalConsolidationPlan struct {
	CanonicalID common.GoalID
	Text        string
	ObsoleteIDs []common.GoalID
}

type DoDConsolidationPlan struct {
	CanonicalID common.DoDID
	Items       []string
	ObsoleteIDs []common.DoDID
}

func GoalIDsExcept(items []*workspacemodel.Goal, workspaceID common.WorkspaceID, retainedID common.GoalID) []common.GoalID {
	ret := make([]common.GoalID, 0, len(items))
	for _, item := range items {
		if item == nil || item.ID == retainedID || item.WorkspaceID != workspaceID {
			continue
		}
		ret = append(ret, item.ID)
	}
	return ret
}

func DoDIDsExcept(items []*workspacemodel.DoD, workspaceID common.WorkspaceID, retainedID common.DoDID) []common.DoDID {
	ret := make([]common.DoDID, 0, len(items))
	for _, item := range items {
		if item == nil || item.ID == retainedID || item.WorkspaceID != workspaceID {
			continue
		}
		ret = append(ret, item.ID)
	}
	return ret
}

func WorkspaceGoalConsolidationPlan(existing []*workspacemodel.Goal, workspaceID common.WorkspaceID, appended string) (GoalConsolidationPlan, error) {
	canonical := LatestWorkspaceGoal(existing)
	if canonical == nil {
		return GoalConsolidationPlan{}, common.ErrInvalidArgument
	}
	merged := MergedGoalText(existing, appended)
	if merged == "" {
		return GoalConsolidationPlan{}, common.ErrInvalidArgument
	}
	return GoalConsolidationPlan{
		CanonicalID: canonical.ID,
		Text:        merged,
		ObsoleteIDs: GoalIDsExcept(existing, workspaceID, canonical.ID),
	}, nil
}

func WorkspaceDoDConsolidationPlan(existing []*workspacemodel.DoD, workspaceID common.WorkspaceID, appended []string) (DoDConsolidationPlan, error) {
	canonical := LatestWorkspaceDoD(existing)
	if canonical == nil {
		return DoDConsolidationPlan{}, common.ErrInvalidArgument
	}
	merged := MergedDoDItems(existing, appended)
	if len(merged) == 0 {
		return DoDConsolidationPlan{}, common.ErrInvalidArgument
	}
	return DoDConsolidationPlan{
		CanonicalID: canonical.ID,
		Items:       merged,
		ObsoleteIDs: DoDIDsExcept(existing, workspaceID, canonical.ID),
	}, nil
}
