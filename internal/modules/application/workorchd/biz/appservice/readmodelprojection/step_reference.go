package readmodelprojection

import (
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	llmcommon "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/common"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: step_reference.go

func previousStepIDSnapshot(step projectioncontract.StepView) string {
	if step.Input == nil {
		return ""
	}
	value, _ := step.Input["previousStepId"].(string)
	return strings.TrimSpace(value)
}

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

// source: step_task_decomposition_projection.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: step_view_projection.go

func projectStepView(item projectioncontract.StepView) projectioncontract.StepView {
	kind := llmcommon.CanonicalRuntimeBlockKind(item.Kind)
	return projectioncontract.StepView{
		ID:            item.ID,
		Kind:          kind,
		State:         item.State,
		Output:        projectStepOutput(kind, item.Output),
		ContractAudit: cloneReadModelMap(projectStepContractAudit(item.Input, item.Output, item.ContractAudit)),
	}
}

// source: task_decomposition_node.go

func taskDecompositionNode(raw map[string]any, executedByNode map[string]projectioncontract.StepView) projectioncontract.TaskDecompositionNode {
	nodeID := readModelStringValue(raw["id"])
	input, _ := raw["input"].(map[string]any)
	ret := projectioncontract.TaskDecompositionNode{
		ID:        nodeID,
		Kind:      llmcommon.CanonicalRuntimeBlockKind(readModelStringValue(raw["kind"])),
		Title:     taskNodeTitle(raw),
		State:     "pending",
		DependsOn: readModelStringSliceValue(raw["dependsOn"]),
		Branch:    readModelStringValue(raw["branch"]),
		Input:     cloneReadModelMap(input),
	}
	ret.CoverageTargets = taskCoverageTargetsFromInput(ret.Input)
	if executedByNode != nil {
		if step, ok := executedByNode[nodeID]; ok {
			ret.StepID = step.ID
			ret.StepState = step.State
			ret.State = taskNodeStateFromStep(step.State)
			ret.EvidenceRefs = compactUniqueStrings([]string{nodeID, step.ID})
			return ret
		}
	}
	ret.EvidenceRefs = compactUniqueStrings([]string{nodeID})
	return ret
}

// source: task_progress_current_step.go

// WD5 mechanical consolidation: same import contract; source list follows.

// source: progress_current_step.go

func applyTaskProgressCurrentStep(ret *projectioncontract.TaskProgress, snapshot readmodelcore.RunSnapshotState) {
	if snapshot.Step != nil {
		ret.CurrentStepID = snapshot.Step.ID
		ret.CurrentStepKind = llmcommon.CanonicalRuntimeBlockKind(snapshot.Step.Kind)
		ret.CurrentStepState = snapshot.Step.State
		ret.Recovery.StepID = snapshot.Step.ID
	}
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
	if ret == nil || snapshot.Step == nil {
		return
	}
	ret.CurrentStepID = snapshot.Step.ID
	ret.CurrentStepKind = llmcommon.CanonicalRuntimeBlockKind(snapshot.Step.Kind)
	ret.CurrentStepState = snapshot.Step.State
	ret.DiagnosticLineage = ret.CurrentStepID
	if ret.Recovery.StepID == "" {
		ret.Recovery.StepID = snapshot.Step.ID
	}
}
