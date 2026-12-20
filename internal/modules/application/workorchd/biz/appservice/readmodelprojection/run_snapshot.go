package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/pkg/observed"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	eventstreammodel "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/models"
	llmcommon "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/common"
	resultmodel "github.com/muidea/workorch/internal/modules/blocks/result/pkg/models"
	runmodel "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: run_snapshot.go

func runSnapshotFromModels(input RunSnapshotModelInput) readmodelcore.RunSnapshotState {
	observedItems := observed.BuildWorkorchSnapshot(
		input.Workspace,
		input.Run,
		input.SelectedTicket,
		input.SelectedResolution,
		input.SelectedApproval,
		input.PublishedEvents,
	)
	ret := baseRunSnapshotFromModels(input, nil, nil)
	applyRunSnapshotDerivedReadModels(&ret, input, nil, observedItems)
	applyRunSnapshotGovernanceProjection(&ret)
	return ret
}

// source: run_snapshot_derived_read_models.go

func applyRunSnapshotDerivedReadModels(ret *readmodelcore.RunSnapshotState, input RunSnapshotModelInput, stepViews []projectioncontract.StepView, observedItems []observed.SnapshotItem) {
	ret.GitOperations = mapGitOperationTraces(stepViews)
	ret.WebSources = mapWebSourceTraces(stepViews)
	ret.GapBaseline = gapBaselineFromRunSnapshot(*ret)
	ret.AuthorityDiagnostics = authorityDiagnosticsFromRunSnapshot(*ret)
	ret.Observed = mapObserved(observedItems)
	capabilityCatalog := runtimeCapabilityCatalogFromItems(input.MCPCapabilities)
	ret.SelectedCapabilities = selectedRuntimeCapabilitiesFromRun(input.Run, capabilityCatalog)
	ret.UsedCapabilities = usedRuntimeCapabilities(*ret, input.Run, capabilityCatalog)
	ret.TaskProgress = mapLocalizedTaskProgress(*ret)
	applyRuntimeProgress(&ret.TaskProgress, input.Run)
	ret.TaskProgress = finalizeRunFormalProgress(ret.TaskProgress, *ret)
	ret.RepairLoop = ret.TaskProgress.RepairLoop
	ret.TaskDecompositions = mapTaskDecompositions(*ret)
	ret.TaskPlans = mapTaskPlansFromSnapshot(*ret)
	ret.ClosureTraces = mapClosureTraces(*ret)
	ret.DoDEvidence = mapDoDEvidence(*ret)
	ret.ResultQuality = mapResultQuality(*ret)
	ret.ExecutionSections = mapExecutionSections(*ret)
	ret.ConvergenceStatus = mapConvergenceStatus(*ret)
}

// source: run_snapshot_input.go

type RunSnapshotModelInput struct {
	Workspace             *workspacemodel.Workspace
	Run                   *runmodel.Run
	Results               []*resultmodel.Result
	Artifacts             []*resultmodel.Artifact
	ArtifactContinuations []*orchestratormodel.ArtifactContinuation
	EventRecords          []*eventstreammodel.EventRecord
	LLMUsageEventRecords  []*eventstreammodel.EventRecord
	LLMUsageLoaded        bool
	LLMUsageLimited       bool
	MemoryRecallTraces    []*catalogmodel.MemoryRecallTrace
	Decisions             []projectioncontract.Decision
	SelectedTicket        *governancemodel.Ticket
	SelectedResolution    *governancemodel.Resolution
	Approvals             []projectioncontract.Approval
	SelectedApproval      *governancemodel.Approval
	MCPCapabilities       []*catalogmodel.Capability
	PublishedEvents       []eventstreamevents.EventRecordData
}

// source: run_snapshot_base.go

func baseRunSnapshotFromModels(input RunSnapshotModelInput, stepViews []projectioncontract.StepView, currentStep *projectioncontract.StepView) readmodelcore.RunSnapshotState {
	ret := readmodelcore.RunSnapshotState{
		Workspace:             mapWorkspaceWithRunProjection(input.Workspace, input.Run),
		Run:                   runtimecore.MapRun(input.Run),
		Step:                  currentStep,
		Steps:                 stepViews,
		LLMContextBudgets:     mapLLMContextBudgetTraces(stepViews),
		LLMUsageTraces:        mapLLMUsageTracesFromEventRecords(mapEventRecords(input.LLMUsageEventRecords), string(input.Run.ID)),
		Results:               mapResults(input.Results),
		Artifacts:             mapArtifacts(input.Artifacts),
		ArtifactContinuations: mapArtifactContinuations(input.ArtifactContinuations),
		MemoryRecallTraces:    mapMemoryRecallTraces(input.MemoryRecallTraces),
		EventRecords:          mapProjectedEventRecords(input.EventRecords),
		Decisions:             input.Decisions,
		Approvals:             input.Approvals,
	}
	applyRunSnapshotCurrentStepToRun(&ret, currentStep)
	ret.LLMContextBudgetSummary = summarizeLLMContextBudgets(ret.LLMContextBudgets)
	ret.LLMUsageSummary = summarizeQueriedLLMUsage(ret.LLMUsageTraces, len(input.LLMUsageEventRecords), input.LLMUsageLoaded, input.LLMUsageLimited, readmodelcore.DefaultLLMUsageEventRecordLimit, "run")
	ret.Acceptance = mapAcceptanceProjection(input.Run)
	ret.DisplayOutcome = mapRunOutcome(ret)
	return ret
}

func applyRunSnapshotCurrentStepToRun(snapshot *readmodelcore.RunSnapshotState, currentStep *projectioncontract.StepView) {
	if snapshot == nil || currentStep == nil {
		return
	}
	snapshot.Run.CurrentStepID = currentStep.ID
	snapshot.Run.CurrentStepKind = canonicalStepKind(currentStep.Kind)
	snapshot.Run.CurrentStepState = currentStep.State
}

// source: run_status_projection.go

func mapRunStatus(snapshot readmodelcore.RunSnapshotState) projectioncontract.RunStatus {
	ret := projectioncontract.RunStatus{
		ID:          snapshot.Run.ID,
		WorkspaceID: snapshot.Run.WorkspaceID,
		State:       snapshot.Run.State,
		StepCount:   runtimeAwareStepCount(snapshot),

		DecisionCount:      len(snapshot.Decisions),
		ApprovalCount:      len(snapshot.Approvals),
		BlockingTicketID:   snapshot.Run.BlockingTicketID,
		BlockingApprovalID: snapshot.Run.BlockingApprovalID,
		FailureReason:      snapshot.Run.FailureReason,
	}
	if snapshot.Step != nil {
		ret.CurrentStepID = snapshot.Step.ID
		ret.CurrentStepKind = llmcommon.CanonicalRuntimeBlockKind(snapshot.Step.Kind)
		ret.CurrentStepState = snapshot.Step.State
		ret.DiagnosticLineage = snapshot.Step.ID
	}
	ret.ConvergenceStatus = mapConvergenceStatus(snapshot)
	ret.Acceptance = projectioncontract.CloneAcceptanceProjection(snapshot.Acceptance)
	return ret
}

func runtimeAwareStepCount(snapshot readmodelcore.RunSnapshotState) int {
	if len(snapshot.Steps) > 0 {
		return len(snapshot.Steps)
	}
	if snapshot.TaskProgress.Runtime == nil {
		return 0
	}
	// Candidate attempts are not steps; keep dispatch/operation units only.
	summary := snapshot.TaskProgress.Runtime
	count := summary.CompletedDispatchCount
	if summary.ActiveDispatchID != "" {
		count++
	}
	return count
}

// source: snapshot_step_selection.go

func currentRunSnapshotStepForRun(run *runmodel.Run, steps []projectioncontract.StepView, decisionStep string, approvalStep string, checkpoints []projectioncontract.RuntimeCheckpoint) *projectioncontract.StepView {
	if run != nil && isTerminalRunState(string(run.State)) {
		if step := currentRunSnapshotTerminalStep(steps, checkpoints); step != nil {
			return step
		}
	}
	return currentRunSnapshotStep(steps, decisionStep, approvalStep, checkpoints)
}

func currentRunSnapshotStep(steps []projectioncontract.StepView, decisionStep string, approvalStep string, checkpoints []projectioncontract.RuntimeCheckpoint) *projectioncontract.StepView {
	if decisionStep != "" {
		if step := stepByID(steps, decisionStep); step != nil {
			return step
		}
	}
	if approvalStep != "" {
		if step := stepByID(steps, approvalStep); step != nil {
			return step
		}
	}
	if checkpoint := latestRuntimeCheckpoint(checkpoints); checkpoint != nil {
		if step := stepByID(steps, checkpoint.CurrentStepID); step != nil {
			if runningCompletedSnapshotStepWouldMasqueradeAsActive(step) && latestNonTerminalSnapshotStep(steps) == nil {
				return nil
			}
			return step
		}
	}
	if len(steps) == 0 {
		return nil
	}
	if step := latestNonTerminalSnapshotStep(steps); step != nil {
		return step
	}
	if step := terminalSnapshotStep(steps); step != nil {
		if runningCompletedSnapshotStepWouldMasqueradeAsActive(step) {
			return nil
		}
		return step
	}
	return &steps[len(steps)-1]
}

func runningCompletedSnapshotStepWouldMasqueradeAsActive(step *projectioncontract.StepView) bool {
	return step != nil && step.State == "succeeded"
}

func currentRunSnapshotTerminalStep(steps []projectioncontract.StepView, checkpoints []projectioncontract.RuntimeCheckpoint) *projectioncontract.StepView {
	terminals := terminalSnapshotStepCandidates(steps)
	if len(terminals) == 0 {
		return nil
	}
	if step := latestFailedSnapshotStepFromCheckpoints(terminals, checkpoints); step != nil {
		return step
	}
	for idx := len(terminals) - 1; idx >= 0; idx-- {
		if terminals[idx].State == "failed" {
			return terminals[idx]
		}
	}
	return terminals[len(terminals)-1]
}

func latestFailedSnapshotStepFromCheckpoints(terminals []*projectioncontract.StepView, checkpoints []projectioncontract.RuntimeCheckpoint) *projectioncontract.StepView {
	if len(terminals) == 0 || len(checkpoints) == 0 {
		return nil
	}
	terminalByID := map[string]*projectioncontract.StepView{}
	for _, step := range terminals {
		if step == nil || step.ID == "" {
			continue
		}
		terminalByID[step.ID] = step
	}
	var selected *projectioncontract.StepView
	selectedAt := ""
	for _, checkpoint := range checkpoints {
		if checkpoint.CurrentStepID == "" {
			continue
		}
		step := terminalByID[checkpoint.CurrentStepID]
		if step == nil || step.State != "failed" {
			continue
		}
		if selected == nil || checkpoint.OccurredAt > selectedAt {
			selected = step
			selectedAt = checkpoint.OccurredAt
		}
	}
	return selected
}
