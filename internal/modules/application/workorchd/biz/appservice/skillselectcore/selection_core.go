package skillselectcore

import (
	"sort"
	"strings"

	soulmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/skillselection"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: scoring.go

func SearchText(goal string, dod []string) string { return skillselection.SearchText(goal, dod) }
func ScoreCandidate(c skillselection.Candidate, search string) (int, []string) {
	return skillselection.ScoreCandidate(c, search)
}
func NormalizeMatchText(value string) string { return skillselection.NormalizeMatchText(value) }

// source: selection.go

const DefaultMaxAutoSelectedSkills = 5

func AutoSelect(candidates []skillselection.Candidate, goalText string, dodItems []string, allowedRefs []string, workspaceScope string, maxSelected int) Selection {
	if maxSelected <= 0 {
		maxSelected = DefaultMaxAutoSelectedSkills
	}
	searchText := SearchText(goalText, dodItems)
	scores, scopeCounts := collectAutoCandidateScores(candidates, searchText, allowedRefs, workspaceScope)
	if len(scores) > maxSelected {
		scores = scores[:maxSelected]
	}
	return autoSelectionFromScores(scores, scopeCounts)
}

// source: types.go

type Evidence struct {
	Policy           string              `json:"policy"`
	Status           string              `json:"status"`
	SelectedSkillIDs []string            `json:"selectedSkillIds,omitempty"`
	Matches          []map[string]any    `json:"matches,omitempty"`
	Reason           string              `json:"reason,omitempty"`
	ScopeCounts      map[string]int      `json:"scopeCounts,omitempty"`
	Metadata         map[string][]string `json:"metadata,omitempty"`
}

type Selection struct {
	Candidates []skillselection.Candidate
	IDs        []string
	Evidence   Evidence
}

// source: evidence.go

func ExplicitEvidence(items []skillselection.Candidate) Evidence {
	ids := make([]string, 0, len(items))
	matches := make([]map[string]any, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
		matches = append(matches, map[string]any{
			"skillId":       item.ID,
			"sourceSkillId": item.SourceSkillID,
			"scope":         item.Scope,
			"source":        item.Source,
		})
	}
	return Evidence{
		Policy:           "explicit_skill_selection",
		Status:           "selected",
		SelectedSkillIDs: ids,
		Matches:          matches,
	}
}

// source: helpers.go

func allowedRefSet(values []string) map[string]struct{} {
	if len(values) == 0 {
		return nil
	}
	ret := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			ret[value] = struct{}{}
		}
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// source: projection.go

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

// source: selection_candidates.go

type candidateScore struct {
	Candidate skillselection.Candidate
	Score     int
	Reasons   []string
}

func collectAutoCandidateScores(candidates []skillselection.Candidate, searchText string, allowedRefs []string, workspaceScope string) ([]candidateScore, map[string]int) {
	allowed := allowedRefSet(allowedRefs)
	scores := make([]candidateScore, 0, len(candidates))
	scopeCounts := map[string]int{}
	for _, candidate := range candidates {
		if candidate.ID == "" {
			continue
		}
		scopeCounts[firstNonEmpty(candidate.Scope, "unknown")]++
		if allowed != nil {
			if _, ok := allowed[candidate.ID]; !ok {
				if candidate.SourceSkillID == "" {
					continue
				}
				if _, ok := allowed[candidate.SourceSkillID]; !ok {
					continue
				}
			}
		}
		score, reasons := ScoreCandidate(candidate, searchText)
		if score <= 0 {
			continue
		}
		scores = append(scores, candidateScore{Candidate: candidate, Score: score, Reasons: reasons})
	}
	sort.SliceStable(scores, func(i, j int) bool {
		if scores[i].Score != scores[j].Score {
			return scores[i].Score > scores[j].Score
		}
		if scores[i].Candidate.Scope != scores[j].Candidate.Scope {
			return scores[i].Candidate.Scope == workspaceScope
		}
		return scores[i].Candidate.ID < scores[j].Candidate.ID
	})
	return scores, scopeCounts
}

func autoSelectionFromScores(scores []candidateScore, scopeCounts map[string]int) Selection {
	items := make([]skillselection.Candidate, 0, len(scores))
	ids := make([]string, 0, len(scores))
	matches := make([]map[string]any, 0, len(scores))
	for _, item := range scores {
		candidate := item.Candidate
		items = append(items, candidate)
		ids = append(ids, candidate.ID)
		matches = append(matches, map[string]any{
			"skillId":       candidate.ID,
			"sourceSkillId": candidate.SourceSkillID,
			"scope":         candidate.Scope,
			"source":        candidate.Source,
			"score":         item.Score,
			"reasons":       item.Reasons,
		})
	}
	status := "none"
	reason := "no goal/dod trigger matched available skills"
	if len(items) > 0 {
		status = "selected"
		reason = ""
	}
	return Selection{
		Candidates: items,
		IDs:        ids,
		Evidence: Evidence{
			Policy:           "goal_dod_auto_match",
			Status:           status,
			SelectedSkillIDs: ids,
			Matches:          matches,
			Reason:           reason,
			ScopeCounts:      scopeCounts,
		},
	}
}
