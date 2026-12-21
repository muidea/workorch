package readmodelprojection

import (
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: step_governance_references.go

func decisionStepID(item *governancemodel.Ticket) string {
	if item == nil {
		return ""
	}
	return string(item.StepID)
}

func approvalStepID(item *governancemodel.Approval) string {
	if item == nil {
		return ""
	}
	return string(item.StepID)
}

// source: progress_current_step.go

func applyTaskProgressCurrentStep(ret *projectioncontract.TaskProgress, snapshot readmodelcore.RunSnapshotState) {
	ret.DiagnosticLineage = ret.CurrentStepID
	if result := terminalTaskProgressResult(snapshot); result != nil {
		ret.CurrentStepID = firstNonEmptyTimelineString(result.SourceRef, result.ID)
		ret.CurrentStepKind = "result/" + strings.TrimSpace(firstNonEmptyTimelineString(result.SourceType, "terminal"))
		ret.CurrentStepState = result.State
		ret.Recovery.StepID = ret.CurrentStepID
		ret.DiagnosticLineage = ret.CurrentStepID
	}
}

// source: progress_workspace_current_step.go

func applyWorkspaceProgressCurrentStep(ret *projectioncontract.TaskProgress, snapshot readmodelcore.WorkspaceSnapshotState) {
}
