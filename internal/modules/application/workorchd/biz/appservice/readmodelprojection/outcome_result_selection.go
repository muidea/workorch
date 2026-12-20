package readmodelprojection

import (
	"strings"
	"time"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/localizationcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/pkg/observed"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: outcome_result_time.go

func resultNotBeforeEvent(result projectioncontract.Result, event projectioncontract.EventRecord) bool {
	resultAt := resultTimeValue(result)
	eventAt := strings.TrimSpace(event.OccurredAt)
	if resultAt == "" || eventAt == "" {
		return resultAt >= eventAt
	}
	resultTime, resultErr := time.Parse(time.RFC3339Nano, resultAt)
	eventTime, eventErr := time.Parse(time.RFC3339Nano, eventAt)
	if resultErr == nil && eventErr == nil {
		return !resultTime.Before(eventTime)
	}
	return resultAt >= eventAt
}

func resultTimeValue(item projectioncontract.Result) string {
	if item.UpdatedAt != "" {
		return item.UpdatedAt
	}
	if item.CreatedAt != "" {
		return item.CreatedAt
	}
	return item.ID
}

// source: outcome_result_selection.go

func latestTerminalWorkspaceResult(items []projectioncontract.Result, runsByID map[string]*appmodelcore.Run) *projectioncontract.Result {
	var selected *projectioncontract.Result
	for idx := range items {
		switch common.ResultState(items[idx].State) {
		case common.ResultStateAccepted, common.ResultStateRejected:
		default:
			continue
		}
		run := runsByID[items[idx].RunID]
		if run == nil || !isTerminalOutcomeEligibleResult(items[idx], *run) {
			continue
		}
		if selected == nil || resultTimeValue(items[idx]) >= resultTimeValue(*selected) {
			selected = &items[idx]
		}
	}
	return selected
}

func primaryAcceptedResult(items []projectioncontract.Result, runsByID map[string]*appmodelcore.Run) *projectioncontract.Result {
	var selected *projectioncontract.Result
	for idx := range items {
		if items[idx].State != string(common.ResultStateAccepted) {
			continue
		}
		run := runsByID[items[idx].RunID]
		if run == nil || !isTerminalOutcomeEligibleResult(items[idx], *run) {
			continue
		}
		if selected == nil || resultTimeValue(items[idx]) >= resultTimeValue(*selected) {
			selected = &items[idx]
		}
	}
	return selected
}

// source: language_projection.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: language_projection.go

func snapshotLanguage(snapshot readmodelcore.RunSnapshotState) string {
	return localizationcore.DefaultDialogLanguage()
}

// source: workspace_language_projection.go

func workspaceSnapshotLanguage(snapshot readmodelcore.WorkspaceSnapshotState) string {
	return localizationcore.DefaultDialogLanguage()
}

// source: observed_view_mapping.go

func mapObserved(items []observed.SnapshotItem) []projectioncontract.ObservedView {
	if len(items) == 0 {
		return nil
	}
	out := make([]projectioncontract.ObservedView, 0, len(items))
	for _, item := range items {
		out = append(out, projectioncontract.ObservedView{
			ID:           item.ID,
			Version:      item.Version,
			Topic:        item.Topic,
			OccurredAt:   item.OccurredAt,
			SourceModule: item.SourceModule,
			SubjectType:  item.SubjectType,
			SubjectID:    item.SubjectID,
			WorkspaceID:  item.WorkspaceID,
			RunID:        item.RunID,
			StepID:       item.StepID,
			Payload:      item.PayloadMap(),
		})
	}
	return out
}
