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

func TestProjectStepViewIncludesCompactContractAuditWithoutFullInput(t *testing.T) {
	t.Parallel()

	projected := projectStepView(projectioncontract.StepView{
		ID:    "run-a/step-current-contract",
		Kind:  "llm/workspace_execution",
		State: "completed",
		Input: map[string]any{
			"runtimeStage": "repair",
			"currentActionContract": map[string]any{
				"nextAction": map[string]any{"kind": "state_change"},
				"currentFocus": map[string]any{
					"id":                    "cwi-101",
					"coverageWorkItemIds":   []any{"cwi-101"},
					"missingEvidenceKinds":  []any{"validation", "state_change"},
					"requiredEvidenceKinds": []any{"validation", "state_change"},
				},
				"requiredOutput": map[string]any{
					"coverageFocusId":                       "cwi-101",
					"coverageWorkItemIds":                   []any{"cwi-101"},
					"missingEvidenceKinds":                  []any{"validation", "state_change"},
					"mustReturnExecutionGraph":              true,
					"mustProduceConcreteValidationEvidence": true,
					"largePayloadNotForProjection":          "must not be projected",
				},
			},
		},
		Output: map[string]any{"stage": "llm_decision_required", "status": "failed"},
	})

	if projected.Input != nil {
		t.Fatalf("projected Input = %+v, want omitted full input", projected.Input)
	}
	audit := projected.ContractAudit
	if audit["schemaVersion"] != "workorch.step_contract_audit" ||
		audit["runtimeStage"] != "repair" ||
		audit["currentFocusId"] != "cwi-101" ||
		audit["requiredOutputSource"] != "currentActionContract.requiredOutput" {
		t.Fatalf("ContractAudit = %+v, want compact current contract fields", audit)
	}
	if got := readModelStringSliceValue(audit["missingEvidenceKinds"]); len(got) != 2 || got[0] != "validation" || got[1] != "state_change" {
		t.Fatalf("missingEvidenceKinds = %+v, want validation/state_change", got)
	}
	required := readModelMapValue(audit["requiredOutput"])
	if required["largePayloadNotForProjection"] != nil {
		t.Fatalf("requiredOutput = %+v, want compact output without unrelated payload", required)
	}
	if required["mustReturnExecutionGraph"] != true || required["mustProduceConcreteValidationEvidence"] != true {
		t.Fatalf("requiredOutput = %+v, want compact boolean contract flags", required)
	}
}

func TestProjectStepViewDoesNotProjectLegacyStagePacketContractAudit(t *testing.T) {
	t.Parallel()

	projected := projectStepView(projectioncontract.StepView{
		ID:    "run-a/legacy-step",
		Kind:  "llm/workspace_execution",
		State: "completed",
		Input: map[string]any{
			"stagePacket": map[string]any{
				"runtimeStage": "repair",
				"nextAction":   map[string]any{"kind": "state_change"},
			},
		},
	})

	if projected.ContractAudit != nil {
		t.Fatalf("ContractAudit = %+v, want no projection from legacy stagePacket", projected.ContractAudit)
	}
}

func TestProjectStepViewPrefersValidationCurrentActionOverStaleRepairPackage(t *testing.T) {
	t.Parallel()

	projected := projectStepView(projectioncontract.StepView{
		ID:    "run-a/step-command-contract",
		Kind:  "llm/workspace_execution",
		State: "failed",
		Input: map[string]any{
			"runtimeStage": "verification",
			"currentActionContract": map[string]any{
				"nextAction": map[string]any{"kind": "validate"},
				"requiredOutput": map[string]any{
					"mustProduceConcreteValidationEvidence": true,
					"mustIncludeStateChangingNode":          false,
					"acceptedKinds":                         []any{"shell/command", "mcp/tool_call", "validation/managed_session"},
					"forbiddenKinds":                        []any{"patch/apply", "git/write"},
				},
			},
			"repairActionPackage": map[string]any{
				"requiredOutput": map[string]any{
					"mustIncludeStateChangingNode": true,
					"acceptedKinds":                []any{"patch/apply"},
				},
			},
			"validationFailureDiagnostic": map[string]any{
				"class":                         "validation_command_invalid",
				"recommendedEvidenceTargetType": "command_contract",
				"stage":                         "shell_validation_contract_rejected",
				"commandPolicyViolation":        true,
			},
		},
	})

	audit := projected.ContractAudit
	if audit["currentActionKind"] != nil || audit["requiredOutputSource"] != "currentActionContract.requiredOutput" {
		t.Fatalf("ContractAudit = %+v, want bounded factual output without action authority", audit)
	}
	required := readModelMapValue(audit["requiredOutput"])
	if required["mustIncludeStateChangingNode"] == true ||
		readModelStringSliceContains(readModelStringSliceValue(required["acceptedKinds"]), "patch/apply") {
		t.Fatalf("requiredOutput = %+v, want stale state-changing package ignored", required)
	}
	diagnostic := readModelMapValue(audit["validationFailureDiagnostic"])
	if diagnostic["class"] != "validation_command_invalid" ||
		diagnostic["recommendedEvidenceTargetType"] != "command_contract" ||
		diagnostic["commandPolicyViolation"] != true {
		t.Fatalf("validationFailureDiagnostic = %+v, want command contract diagnostic visible", diagnostic)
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
