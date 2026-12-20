package activationcore

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/doditems"
)

// source: definition_change.go

func DefinitionChangeImpactFromDefinitions(effectiveGoal *workspacemodel.Goal, goals []map[string]any, goalRevisions []map[string]any, effectiveDoD *workspacemodel.DoD, dods []map[string]any, doDRevisions []map[string]any) map[string]any {
	goalRevisions = definitionRevisionContextsForEffectiveGoal(effectiveGoal, goalRevisions)
	doDRevisions = definitionRevisionContextsForEffectiveDoD(effectiveDoD, doDRevisions)
	goalIDs := definitionIDsFromContexts(goals, "id")
	doDIDs := definitionIDsFromContexts(dods, "id")
	effectiveGoalID := ""
	if effectiveGoal != nil {
		effectiveGoalID = string(effectiveGoal.ID)
	}
	effectiveDoDID := ""
	if effectiveDoD != nil {
		effectiveDoDID = string(effectiveDoD.ID)
	}
	changed := len(goalIDs) > 1 || len(doDIDs) > 1 || len(goalRevisions) > 0 || len(doDRevisions) > 0
	if !changed {
		return nil
	}
	return map[string]any{
		"version":                        "workorch.definition_change_impact",
		"changed":                        true,
		"policy":                         "workspace_goal_dod_cumulative_latest_refines_previous",
		"requiredPreExecutionAssessment": true,
		"goalChange": map[string]any{
			"effectiveGoalId":        effectiveGoalID,
			"latestGoalId":           LatestDefinitionID(goalIDs, effectiveGoalID),
			"previousGoalIds":        PreviousDefinitionIDs(goalIDs, effectiveGoalID),
			"allGoalIds":             goalIDs,
			"definitionRevisions":    CloneContextMapSlice(goalRevisions),
			"changedInPlace":         len(goalRevisions) > 0,
			"allGoalsAreConstraints": true,
		},
		"doDChange": map[string]any{
			"effectiveDoDId":                effectiveDoDID,
			"latestDoDId":                   LatestDefinitionID(doDIDs, effectiveDoDID),
			"previousDoDIds":                PreviousDefinitionIDs(doDIDs, effectiveDoDID),
			"allDoDIds":                     doDIDs,
			"definitionRevisions":           CloneContextMapSlice(doDRevisions),
			"changedInPlace":                len(doDRevisions) > 0,
			"allDoDItemsAreAcceptanceGates": true,
		},
		"strategyRequirements": []string{
			"preserve still-valid prior Goal and DoD constraints",
			"identify additive requirements and conflicts before state-changing work",
			"choose state-change, evidence, and verification targets before state-changing work",
			"do not weaken prior acceptance evidence or constraints",
		},
	}
}

func DefinitionChangeImpactChanged(impact map[string]any) bool {
	if len(impact) == 0 {
		return false
	}
	value, ok := impact["changed"].(bool)
	return ok && value
}

func definitionRevisionContextsForEffectiveGoal(effectiveGoal *workspacemodel.Goal, revisions []map[string]any) []map[string]any {
	if effectiveGoal == nil || !definitionModelHasPriorRevision(effectiveGoal.PreviousDefinitionHash, string(effectiveGoal.PreviousGoalID)) {
		return revisions
	}
	return appendDefinitionModelRevisionContext(revisions, string(effectiveGoal.ID), effectiveGoal.DefinitionRevision, effectiveGoal.PreviousDefinitionHash, string(effectiveGoal.PreviousGoalID))
}

func definitionRevisionContextsForEffectiveDoD(effectiveDoD *workspacemodel.DoD, revisions []map[string]any) []map[string]any {
	if effectiveDoD == nil || !definitionModelHasPriorRevision(effectiveDoD.PreviousDefinitionHash, string(effectiveDoD.PreviousDoDID)) {
		return revisions
	}
	return appendDefinitionModelRevisionContext(revisions, string(effectiveDoD.ID), effectiveDoD.DefinitionRevision, effectiveDoD.PreviousDefinitionHash, string(effectiveDoD.PreviousDoDID))
}

func definitionModelHasPriorRevision(previousHash string, previousID string) bool {
	return previousHash != "" || previousID != ""
}

func appendDefinitionModelRevisionContext(revisions []map[string]any, id string, revision string, previousHash string, previousID string) []map[string]any {
	for _, item := range revisions {
		if item == nil || item["id"] != id {
			continue
		}
		return revisions
	}
	next := map[string]any{
		"id":                 id,
		"revisionCount":      2,
		"source":             "current_definition_model",
		"definitionRevision": revision,
	}
	if previousHash != "" {
		next["previousDefinitionHash"] = previousHash
	}
	if previousID != "" {
		next["previousDefinitionId"] = previousID
	}
	return append(CloneContextMapSlice(revisions), next)
}

// source: definition_context.go

func LatestWorkspaceGoal(items []*workspacemodel.Goal) *workspacemodel.Goal {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i] != nil && strings.TrimSpace(items[i].Text) != "" {
			return items[i]
		}
	}
	return nil
}

func LatestWorkspaceDoD(items []*workspacemodel.DoD) *workspacemodel.DoD {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i] != nil && len(doditems.Normalize(items[i].Items)) > 0 {
			return items[i]
		}
	}
	return nil
}

// source: definition_effective.go

func EffectiveWorkspaceGoal(
	ctx context.Context,
	listByWorkspaceID func(context.Context, common.WorkspaceID) ([]*workspacemodel.Goal, error),
	workspaceID common.WorkspaceID,
	selected *workspacemodel.Goal,
) (*workspacemodel.Goal, []map[string]any, error) {
	if listByWorkspaceID == nil || selected == nil {
		return selected, nil, nil
	}
	items, err := listByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	items, err = OrderedWorkspaceGoals(items)
	if err != nil {
		return nil, nil, err
	}
	contexts := make([]map[string]any, 0, len(items))
	parts := make([]string, 0, len(items))
	seen := map[string]struct{}{}
	for _, item := range items {
		if item == nil || item.WorkspaceID != workspaceID {
			continue
		}
		text := strings.TrimSpace(item.Text)
		if text == "" {
			continue
		}
		contexts = append(contexts, GoalContext(item))
		if _, ok := seen[text]; ok {
			continue
		}
		seen[text] = struct{}{}
		parts = append(parts, text)
	}
	effective := *selected
	if latest := LatestWorkspaceGoal(items); latest != nil {
		effective = *latest
	}
	if len(parts) > 0 {
		effective.Text = strings.Join(parts, "\n")
	}
	return &effective, contexts, nil
}

// source: definition_effective_dod.go

func EffectiveWorkspaceDoD(
	ctx context.Context,
	listByWorkspaceID func(context.Context, common.WorkspaceID) ([]*workspacemodel.DoD, error),
	workspaceID common.WorkspaceID,
	selected *workspacemodel.DoD,
) (*workspacemodel.DoD, []map[string]any, error) {
	if listByWorkspaceID == nil || selected == nil {
		return selected, nil, nil
	}
	items, err := listByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	items, err = OrderedWorkspaceDoDs(items)
	if err != nil {
		return nil, nil, err
	}
	contexts := make([]map[string]any, 0, len(items))
	mergedItems := make([]string, 0)
	seen := map[string]struct{}{}
	for _, item := range items {
		if item == nil || item.WorkspaceID != workspaceID || item.State != common.DoDStateReady {
			continue
		}
		normalized := doditems.Normalize(item.Items)
		if len(normalized) == 0 {
			continue
		}
		contexts = append(contexts, DoDContext(item))
		for _, entry := range normalized {
			if _, ok := seen[entry]; ok {
				continue
			}
			seen[entry] = struct{}{}
			mergedItems = append(mergedItems, entry)
		}
	}
	effective := *selected
	if latest := LatestWorkspaceDoD(items); latest != nil {
		effective = *latest
	}
	if len(mergedItems) > 0 {
		effective.Items = mergedItems
		effective.State = common.DoDStateReady
	}
	return &effective, contexts, nil
}

// source: definition_ids.go

func LatestDefinitionID(ids []string, effectiveID string) string {
	if strings.TrimSpace(effectiveID) != "" {
		return strings.TrimSpace(effectiveID)
	}
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

func PreviousDefinitionIDs(ids []string, effectiveID string) []string {
	ret := make([]string, 0, len(ids))
	effectiveID = strings.TrimSpace(effectiveID)
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || id == effectiveID {
			continue
		}
		ret = append(ret, id)
	}
	return ret
}

// source: definition_ordering.go

// OrderedWorkspaceGoals derives definition order exclusively from Workspace
// owner state. EventRecord order is intentionally excluded: Eventstream is an
// audit/display projection and cannot become an SM-4 authority input.
func OrderedWorkspaceGoals(items []*workspacemodel.Goal) ([]*workspacemodel.Goal, error) {
	ret := append([]*workspacemodel.Goal(nil), items...)
	for _, item := range ret {
		if item == nil {
			return nil, fmt.Errorf("%w: Goal data is outside the current contract", common.ErrConflict)
		}
		if _, ok := ownerDefinitionRevisionSequence("goal", item.DefinitionRevision); !ok {
			return nil, fmt.Errorf("%w: Goal definition revision is outside the current contract", common.ErrConflict)
		}
	}
	sort.SliceStable(ret, func(i, j int) bool {
		return definitionOrderLess("goal", goalRevision(ret[i]), goalID(ret[i]), goalRevision(ret[j]), goalID(ret[j]))
	})
	return ret, nil
}

// OrderedWorkspaceDoDs is the DoD equivalent of OrderedWorkspaceGoals.
func OrderedWorkspaceDoDs(items []*workspacemodel.DoD) ([]*workspacemodel.DoD, error) {
	ret := append([]*workspacemodel.DoD(nil), items...)
	for _, item := range ret {
		if item == nil {
			return nil, fmt.Errorf("%w: DoD data is outside the current contract", common.ErrConflict)
		}
		if _, ok := ownerDefinitionRevisionSequence("dod", item.DefinitionRevision); !ok {
			return nil, fmt.Errorf("%w: DoD definition revision is outside the current contract", common.ErrConflict)
		}
	}
	sort.SliceStable(ret, func(i, j int) bool {
		return definitionOrderLess("dod", dodRevision(ret[i]), dodID(ret[i]), dodRevision(ret[j]), dodID(ret[j]))
	})
	return ret, nil
}

func definitionOrderLess(prefix, leftRevision, leftID, rightRevision, rightID string) bool {
	leftSequence, _ := ownerDefinitionRevisionSequence(prefix, leftRevision)
	rightSequence, _ := ownerDefinitionRevisionSequence(prefix, rightRevision)
	if leftSequence != rightSequence {
		return leftSequence < rightSequence
	}
	return leftID < rightID
}

func ownerDefinitionRevisionSequence(prefix, revision string) (uint64, bool) {
	parts := strings.SplitN(strings.TrimSpace(revision), ":", 3)
	if len(parts) != 3 || parts[0] != prefix || parts[1] == "" || parts[2] == "" {
		return 0, false
	}
	sequence, err := strconv.ParseUint(parts[1], 10, 64)
	return sequence, err == nil && sequence > 0
}

func goalRevision(item *workspacemodel.Goal) string {
	if item == nil {
		return ""
	}
	return item.DefinitionRevision
}

func goalID(item *workspacemodel.Goal) string {
	if item == nil {
		return ""
	}
	return string(item.ID)
}

func dodRevision(item *workspacemodel.DoD) string {
	if item == nil {
		return ""
	}
	return item.DefinitionRevision
}

func dodID(item *workspacemodel.DoD) string {
	if item == nil {
		return ""
	}
	return string(item.ID)
}

// source: definition_selection.go

func SelectWorkspaceExecutionGoal(
	ctx context.Context,
	listByWorkspaceID func(context.Context, common.WorkspaceID) ([]*workspacemodel.Goal, error),
	workspaceID common.WorkspaceID,
	requestedID common.GoalID,
) (*workspacemodel.Goal, error) {
	items, err := listByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	items, err = OrderedWorkspaceGoals(items)
	if err != nil {
		return nil, err
	}
	latest := LatestWorkspaceGoal(items)
	if requestedID != "" {
		for _, item := range items {
			if item != nil && item.ID == requestedID {
				if latest != nil {
					return latest, nil
				}
				return item, nil
			}
		}
		return nil, common.ErrConflict
	}
	if latest == nil {
		return nil, common.ErrInvalidArgument
	}
	return latest, nil
}

func SelectWorkspaceExecutionDoD(
	ctx context.Context,
	listByWorkspaceID func(context.Context, common.WorkspaceID) ([]*workspacemodel.DoD, error),
	workspaceID common.WorkspaceID,
	requestedID common.DoDID,
) (*workspacemodel.DoD, error) {
	items, err := listByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	items, err = OrderedWorkspaceDoDs(items)
	if err != nil {
		return nil, err
	}
	readyItems := make([]*workspacemodel.DoD, 0, len(items))
	for _, item := range items {
		if item != nil && item.State == common.DoDStateReady {
			readyItems = append(readyItems, item)
		}
	}
	latest := LatestWorkspaceDoD(readyItems)
	if requestedID != "" {
		for _, item := range readyItems {
			if item.ID == requestedID {
				if latest != nil {
					return latest, nil
				}
				return item, nil
			}
		}
		return nil, common.ErrConflict
	}
	if latest == nil {
		return nil, common.ErrInvalidArgument
	}
	return latest, nil
}

// source: definition_stale.go

func ActiveRunDefinitionContextStale(run *runmodel.Run, effectiveGoal *workspacemodel.Goal, effectiveDoD *workspacemodel.DoD) bool {
	if run == nil || effectiveGoal == nil || effectiveDoD == nil || run.RuntimeBootstrap == nil {
		return true
	}
	if run.GoalID != effectiveGoal.ID || run.DoDID != effectiveDoD.ID {
		return true
	}
	definition := run.RuntimeBootstrap.Definition.Normalized()
	if definition.GoalID != effectiveGoal.ID || definition.DoDID != effectiveDoD.ID || strings.TrimSpace(definition.GoalDefinition) != strings.TrimSpace(effectiveGoal.Text) {
		return true
	}
	dodLines := make([]string, 0, len(effectiveDoD.Items))
	for idx, item := range effectiveDoD.Items {
		if item = strings.TrimSpace(item); item != "" {
			dodLines = append(dodLines, fmt.Sprintf("%d. %s", idx+1, item))
		}
	}
	return strings.TrimSpace(definition.DoDDefinition) != strings.Join(dodLines, "\n") || strings.TrimSpace(run.DefinitionRevision) != definition.Revision
}
