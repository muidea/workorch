package readmodelprojection

import (
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func taskProgressAssessmentOutcome(snapshot readmodelcore.RunSnapshotState) projectioncontract.AssessmentOutcome {
	return assessmentOutcomeFromResults(runScopedResults(snapshot), snapshot.CoverageWorkItems)
}

func workspaceTaskProgressAssessmentOutcome(snapshot readmodelcore.WorkspaceSnapshotState) projectioncontract.AssessmentOutcome {
	return assessmentOutcomeFromResults(snapshot.Results, nil)
}

func assessmentOutcomeFromResults(results []projectioncontract.Result, coverageItems []map[string]any) projectioncontract.AssessmentOutcome {
	var ret projectioncontract.AssessmentOutcome
	for idx := range results {
		item := results[idx]
		switch common.ResultState(item.State) {
		case common.ResultStateAccepted:
			ret.AcceptedResultCount++
			if isIntermediateAcceptedEvidence(item) {
				ret.AcceptedSlices++
			}
			if ret.LatestAcceptedResultID == "" || resultTimeValue(item) >= resultTimeValueByID(ret.LatestAcceptedResultID, results) {
				ret.LatestAcceptedResultID = item.ID
			}
		case common.ResultStateRejected:
			if resultLooksLikeGlobalAssessment(item) {
				ret.RejectedGlobalAssessments++
			}
			if ret.LatestRejectedResultID == "" || resultTimeValue(item) >= resultTimeValueByID(ret.LatestRejectedResultID, results) {
				ret.LatestRejectedResultID = item.ID
				ret.LatestRejectedReason = firstNonEmptyTimelineString(item.Summary, resultDiagnosticsReason(item))
			}
		}
	}
	counts := coverageSummaryStatusCounts(coverageItems)
	ret.SatisfiedCoverageCount = counts["satisfied"]
	ret.RemainingCoverageCount = counts["open"] + counts["blocked"]
	switch {
	case ret.AcceptedSlices > 0 && ret.RejectedGlobalAssessments > 0:
		ret.State = "partial_progress_accepted_global_assessment_rejected"
	case ret.AcceptedSlices > 0:
		ret.State = "partial_progress_accepted"
	case ret.RejectedGlobalAssessments > 0:
		ret.State = "global_assessment_rejected"
	case ret.AcceptedResultCount > 0:
		ret.State = "accepted"
	case len(results) > 0:
		ret.State = "recorded"
	}
	if ret.State == "" && ret.SatisfiedCoverageCount == 0 && ret.RemainingCoverageCount == 0 {
		return projectioncontract.AssessmentOutcome{}
	}
	return ret
}

func resultTimeValueByID(id string, results []projectioncontract.Result) string {
	for idx := range results {
		if results[idx].ID == id {
			return resultTimeValue(results[idx])
		}
	}
	return ""
}

func resultLooksLikeGlobalAssessment(item projectioncontract.Result) bool {
	if isIntermediateAcceptedEvidence(item) {
		return false
	}
	if item.DoDAssessment != nil {
		return true
	}
	source := strings.ToLower(strings.TrimSpace(item.SourceType))
	return strings.Contains(source, "dod") || strings.Contains(source, "assessment")
}

func resultDiagnosticsReason(item projectioncontract.Result) string {
	if item.SummaryDetail == nil {
		return ""
	}
	for _, key := range []string{"failureClass", "reason", "error", "summary"} {
		value, _ := item.SummaryDetail.Diagnostics.String(key)
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func coverageDeltaSatisfiedCount(context map[string]any) int {
	for _, source := range []map[string]any{
		mapDynamicValue(context["coverageDelta"]),
		mapDynamicValue(context["latestCoverageDelta"]),
		mapDynamicValue(mapDynamicValue(context["convergenceBudget"])["coverageDelta"]),
	} {
		if value, ok := intFromAny(source["newlySatisfiedCoverageCount"], source["satisfiedDelta"], source["acceptedCoverageDelta"]); ok {
			return value
		}
	}
	return 0
}

func coverageSummaryStatusCounts(items []map[string]any) map[string]int {
	if len(items) == 0 {
		return nil
	}
	ret := map[string]int{}
	for _, item := range items {
		if len(item) == 0 {
			continue
		}
		ret["total"]++
		status := strings.ToLower(strings.TrimSpace(readModelStringValue(item["status"])))
		switch status {
		case "satisfied":
			ret["satisfied"]++
		case "blocked":
			ret["blocked"]++
		case "skipped":
			ret["skipped"]++
		case "superseded":
			ret["superseded"]++
		default:
			if runtimecontract.CoverageWorkItemStatusActive(status) {
				ret["open"]++
			}
		}
	}
	if ret["total"] == 0 {
		return nil
	}
	return ret
}

func intFromAny(values ...any) (int, bool) {
	for _, value := range values {
		switch typed := value.(type) {
		case int:
			return typed, true
		case int64:
			return int(typed), true
		case int32:
			return int(typed), true
		case float64:
			return int(typed), true
		case float32:
			return int(typed), true
		}
	}
	return 0, false
}
