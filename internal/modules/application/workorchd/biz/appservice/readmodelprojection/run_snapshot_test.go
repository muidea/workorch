package readmodelprojection

import (
	"testing"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	resultcommon "github.com/muidea/workorch/internal/modules/blocks/result/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestTaskProgressAssessmentOutcomeShowsPartialProgressAndRejectedGlobalAssessment(t *testing.T) {
	t.Parallel()

	workspaceID := "ws-partial-assessment-outcome"
	runID := "run-partial-assessment-outcome"
	progress := mapLocalizedTaskProgress(readmodelcore.RunSnapshotState{
		Workspace: appmodelcore.Workspace{ID: workspaceID},
		Run: appmodelcore.Run{
			ID:          runID,
			WorkspaceID: workspaceID,
			State:       string(common.RunStateActive),
		},
		Results: []projectioncontract.Result{{
			ID:          runID + "/result/acceptance-slice/slice-001",
			WorkspaceID: workspaceID,
			RunID:       runID,
			State:       string(common.ResultStateAccepted),
			SourceType:  resultcommon.SourceTypeAcceptanceSlice,
			Summary:     "current focus accepted",
			SummaryDetail: &workorchruntimecontract.ResultSummary{
				Diagnostics: mustWorkspaceRunEventPayload(t, map[string]any{
					"resultScope":              resultcommon.SourceTypeAcceptanceSlice,
					"finalCompletionGateState": "not_final_result",
				}),
			},
		}, {
			ID:          runID + "/result/dod-assessment",
			WorkspaceID: workspaceID,
			RunID:       runID,
			State:       string(common.ResultStateRejected),
			SourceType:  resultcommon.SourceTypeDoDAssessment,
			Summary:     "dod_coverage_missing",
			DoDAssessment: &workorchruntimecontract.DoDAssessment{
				Satisfied: false,
			},
		}},
		CoverageWorkItems: []map[string]any{
			{"id": "cwi-satisfied", "status": "satisfied"},
			{"id": "cwi-open", "status": "open"},
			{"id": "cwi-evidence-ready", "status": "evidence_ready"},
		},
	})

	if progress.AssessmentOutcome.State != "partial_progress_accepted_global_assessment_rejected" {
		t.Fatalf("AssessmentOutcome = %+v, want partial progress plus rejected global assessment", progress.AssessmentOutcome)
	}
	if progress.AssessmentOutcome.AcceptedSlices != 1 ||
		progress.AssessmentOutcome.RejectedGlobalAssessments != 1 ||
		progress.AssessmentOutcome.SatisfiedCoverageCount != 1 ||
		progress.AssessmentOutcome.RemainingCoverageCount != 2 {
		t.Fatalf("AssessmentOutcome = %+v, want accepted/rejected/coverage counts", progress.AssessmentOutcome)
	}
}

func TestGapBaselinePreservesMissingStateChangeEvidenceWithoutActionProjection(t *testing.T) {
	t.Parallel()

	got := gapBaselineFromRunSnapshot(readmodelcore.RunSnapshotState{
		Run: appmodelcore.Run{
			State: "running",
		},
		CoverageWorkItemContext: map[string]any{
			"definitionRevision":   "rev-next-action",
			"coverageBaselineHash": "sha256:next-action",
			"currentFocus": map[string]any{
				"id":                   "cwi-state-change",
				"status":               "open",
				"missingEvidenceKinds": []any{"state_change", "validation"},
			},
			"unresolvedItems": []any{map[string]any{
				"id":                   "cwi-state-change",
				"status":               "open",
				"missingEvidenceKinds": []any{"state_change", "validation"},
			}},
		},
	})

	if got == nil {
		t.Fatal("GapBaseline = nil, want derived baseline")
	}
	if len(got.TodoItems) != 1 || len(got.TodoItems[0].RequiredEvidenceKinds) != 2 || got.TodoItems[0].RequiredEvidenceKinds[0] != "state_change" {
		t.Fatalf("GapBaseline = %+v, want factual missing evidence", got)
	}
}

func TestGapBaselinePreservesMissingValidationWithoutActionProjection(t *testing.T) {
	t.Parallel()

	got := gapBaselineFromRunSnapshot(readmodelcore.RunSnapshotState{
		Run: appmodelcore.Run{
			State: "running",
		},
		CoverageWorkItemContext: map[string]any{
			"definitionRevision":   "rev-next-validation",
			"coverageBaselineHash": "sha256:next-validation",
			"currentFocus": map[string]any{
				"id":                   "cwi-validation",
				"status":               "open",
				"missingEvidenceKinds": []any{"validation"},
			},
			"unresolvedItems": []any{map[string]any{
				"id":                   "cwi-validation",
				"status":               "open",
				"missingEvidenceKinds": []any{"validation"},
			}},
		},
	})

	if got == nil {
		t.Fatal("GapBaseline = nil, want derived baseline")
	}
	if len(got.TodoItems) != 1 || len(got.TodoItems[0].RequiredEvidenceKinds) != 1 || got.TodoItems[0].RequiredEvidenceKinds[0] != "validation" {
		t.Fatalf("GapBaseline = %+v, want factual missing validation", got)
	}
}

func readModelStringSliceContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
