package readmodelprojection

import "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"

// WD5 mechanical consolidation: same import contract; source list follows.

// source: closure_trace_graph_fields.go

func applyClosureTraceGraphFields(trace *workorchprojectioncontract.ClosureTrace, input map[string]any, output map[string]any) {
	trace.GraphFollowUp = readModelBoolValue(input["graphFollowUp"])
	trace.AssessmentOnly = readModelBoolValue(input["assessmentOnly"]) || readModelBoolValue(input["providerRetryAssessmentOnly"])
	trace.GraphExpansionLimitFollowUp = readModelBoolValue(input["graphExpansionLimitFollowUp"])
	trace.GraphFollowUpExpansionLimitExceeded = readModelBoolValue(output["graphFollowUpExpansionLimitExceeded"])
	trace.GraphFollowUpExpansionCount = firstPositiveInt(
		readModelIntValue(output["graphFollowUpExpansionCount"]),
		readModelIntValue(input["graphFollowUpExpansionCount"]),
	)
	trace.GraphFollowUpExpansionLimit = firstPositiveInt(
		readModelIntValue(output["graphFollowUpExpansionLimit"]),
		readModelIntValue(input["graphFollowUpExpansionLimit"]),
	)
}

// source: result_quality_issues.go

func appendResultQualityIssue(quality *workorchprojectioncontract.ResultQualityTrace, code string, severity string, message string, suggestion string, refs ...string) {
	if quality == nil {
		return
	}
	issue := workorchprojectioncontract.ResultQualityIssue{
		Code:         code,
		Severity:     severity,
		Message:      message,
		Suggestion:   suggestion,
		EvidenceRefs: compactUniqueStrings(refs),
	}
	quality.Issues = append(quality.Issues, issue)
	if severity == "error" {
		quality.State = "failed"
	} else if quality.State != "failed" {
		quality.State = "warning"
	}
}
