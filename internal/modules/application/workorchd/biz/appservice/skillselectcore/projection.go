package skillselectcore

import (
	"github.com/muidea/workorch/internal/pkg/skillselection"
	"strings"

	soulmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

func GoalText(goal *workspacemodel.Goal) string {
	if goal == nil {
		return ""
	}
	return goal.Text
}

func DoDItems(dod *workspacemodel.DoD) []string {
	if dod == nil {
		return nil
	}
	return append([]string(nil), dod.Items...)
}

func AllowedSkillRefs(soul *soulmodel.Soul) []string {
	if soul == nil {
		return nil
	}
	ret := make([]string, 0, len(soul.AllowedSkillRefs))
	for _, value := range soul.AllowedSkillRefs {
		value = strings.TrimSpace(value)
		if value != "" {
			ret = append(ret, value)
		}
	}
	return ret
}

func CandidatesFromSkills(items []workorchdefinitioncontract.Skill) []skillselection.Candidate {
	ret := make([]skillselection.Candidate, 0, len(items))
	for _, item := range items {
		ret = append(ret, CandidateFromSkill(item))
	}
	return ret
}

func CandidateFromSkill(item workorchdefinitioncontract.Skill) skillselection.Candidate {
	return skillselection.Candidate{
		ID:            item.ID,
		Name:          item.Name,
		TriggerRules:  append([]string(nil), item.TriggerRules...),
		SourceSkillID: item.SourceSkillID,
		Scope:         item.Scope,
		Source:        item.Source,
	}
}

func SkillsBySelectedCandidates(source []workorchdefinitioncontract.Skill, selected []skillselection.Candidate) []workorchdefinitioncontract.Skill {
	if len(selected) == 0 {
		return nil
	}
	byID := make(map[string]workorchdefinitioncontract.Skill, len(source))
	for _, item := range source {
		if item.ID != "" {
			byID[item.ID] = item
		}
	}
	ret := make([]workorchdefinitioncontract.Skill, 0, len(selected))
	for _, candidate := range selected {
		if item, ok := byID[candidate.ID]; ok {
			ret = append(ret, item)
		}
	}
	return ret
}
