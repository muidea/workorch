package workorchprojectioncontract

import runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"

type WorkspaceViewModel struct {
	WorkspaceID             string                               `json:"workspaceId,omitempty"`
	State                   string                               `json:"state,omitempty"`
	PromptMode              string                               `json:"promptMode,omitempty"`
	Revision                int64                                `json:"revision,omitempty"`
	StreamGeneration        string                               `json:"streamGeneration,omitempty"`
	GlobalRevision          int64                                `json:"globalRevision,omitempty"`
	WorkspaceRevision       int64                                `json:"workspaceRevision,omitempty"`
	SourceEventRevision     int64                                `json:"sourceEventRevision,omitempty"`
	ProjectedSourceRevision int64                                `json:"projectedSourceRevision,omitempty"`
	UpdatedAt               string                               `json:"updatedAt,omitempty"`
	RebuiltAt               string                               `json:"rebuiltAt,omitempty"`
	Degraded                bool                                 `json:"degraded,omitempty"`
	StaleReason             string                               `json:"staleReason,omitempty"`
	Error                   string                               `json:"error,omitempty"`
	FailedWorkspaceIds      []string                             `json:"failedWorkspaceIds,omitempty"`
	DegradedSince           string                               `json:"degradedSince,omitempty"`
	Sections                map[string]WorkspaceViewModelSection `json:"sections,omitempty"`
}

type WorkspaceViewModelSection struct {
	Name                    string `json:"name"`
	Revision                int64  `json:"revision,omitempty"`
	WorkspaceRevision       int64  `json:"workspaceRevision,omitempty"`
	SourceEventRevision     int64  `json:"sourceEventRevision,omitempty"`
	ProjectedSourceRevision int64  `json:"projectedSourceRevision,omitempty"`
	State                   string `json:"state,omitempty"`
}

func CloneWorkspaceViewModel(item WorkspaceViewModel) WorkspaceViewModel {
	item.FailedWorkspaceIds = append([]string(nil), item.FailedWorkspaceIds...)
	if item.Sections != nil {
		sections := make(map[string]WorkspaceViewModelSection, len(item.Sections))
		for name, section := range item.Sections {
			sections[name] = section
		}
		item.Sections = sections
	}
	return item
}

type WorkspaceActivityKind string

const (
	WorkspaceActivityRuntimeTransition WorkspaceActivityKind = "runtime_transition"
	WorkspaceActivityDispatch          WorkspaceActivityKind = "dispatch"
	WorkspaceActivityEvidence          WorkspaceActivityKind = "evidence"
	WorkspaceActivityGovernance        WorkspaceActivityKind = "governance"
	WorkspaceActivityArtifact          WorkspaceActivityKind = "artifact"
	WorkspaceActivityPatch             WorkspaceActivityKind = "patch"
	WorkspaceActivityMemory            WorkspaceActivityKind = "memory"
	WorkspaceActivityResult            WorkspaceActivityKind = "result"
	WorkspaceActivityFailure           WorkspaceActivityKind = "failure"
)

type WorkspaceActivityItem struct {
	ID                   string                `json:"id"`
	WorkspaceID          string                `json:"workspaceId"`
	RunID                string                `json:"runId,omitempty"`
	StepID               string                `json:"stepId,omitempty"`
	Kind                 WorkspaceActivityKind `json:"kind"`
	State                string                `json:"state,omitempty"`
	Title                string                `json:"title,omitempty"`
	Summary              string                `json:"summary,omitempty"`
	OccurredAt           string                `json:"occurredAt,omitempty"`
	SourceEventRevision  int64                 `json:"sourceEventRevision,omitempty"`
	RuntimeStateRevision uint64                `json:"runtimeStateRevision,omitempty"`
	EvidenceSequence     uint64                `json:"evidenceSequence,omitempty"`
}

type WorkspaceActivityFeed struct {
	StreamGeneration string                  `json:"streamGeneration,omitempty"`
	WorkspaceID      string                  `json:"workspaceId"`
	DisplayRunID     string                  `json:"displayRunId,omitempty"`
	ActivityRevision int64                   `json:"activityRevision,omitempty"`
	Items            []WorkspaceActivityItem `json:"items,omitempty"`
	Truncated        bool                    `json:"truncated,omitempty"`
	NextCursor       string                  `json:"nextCursor,omitempty"`
}

func CloneWorkspaceActivityFeed(item WorkspaceActivityFeed) WorkspaceActivityFeed {
	item.Items = append([]WorkspaceActivityItem(nil), item.Items...)
	return item
}

type RunCommandStatus struct {
	WorkspaceID     string                                        `json:"workspaceId,omitempty"`
	RunID           string                                        `json:"runId,omitempty"`
	State           string                                        `json:"state,omitempty"`
	Intent          string                                        `json:"intent,omitempty"`
	RequestID       string                                        `json:"requestId,omitempty"`
	RequestReason   string                                        `json:"requestReason,omitempty"`
	Source          string                                        `json:"source,omitempty"`
	Outcome         runtimecontract.RuntimeExecutionIntentOutcome `json:"outcome,omitempty"`
	AdmissionReason runtimecontract.RuntimeExecutionIntentReason  `json:"admissionReason,omitempty"`
	Diagnostic      string                                        `json:"diagnostic,omitempty"`
	AcceptedAt      string                                        `json:"acceptedAt,omitempty"`
	RejectedAt      string                                        `json:"rejectedAt,omitempty"`
	Revision        int64                                         `json:"revision"`
}

//workorch:gen value_ops=clone
type WorkspaceRuntimeView struct {
	WorkspaceID           string                   `json:"workspaceId"`
	ActiveRunID           string                   `json:"activeRunId,omitempty"`
	DisplayRunID          string                   `json:"displayRunId,omitempty"`
	Projection            ProjectionStatus         `json:"projection"`
	Revision              WorkspaceRefreshRevision `json:"revision"`
	PromptMode            string                   `json:"promptMode,omitempty"`
	RunState              string                   `json:"runState,omitempty"`
	GovernanceDisplay     GovernanceDisplay        `json:"governanceDisplay,omitempty"`
	ConsistencyDiagnostic *ConsistencyDiagnostic   `json:"consistencyDiagnostic,omitempty"`
	TaskProgress          TaskProgress             `json:"taskProgress"`
	RunHeartbeat          RunHeartbeat             `json:"runHeartbeat"`
	ConvergenceStatus     *ConvergenceStatus       `json:"convergenceStatus,omitempty"`
	Acceptance            AcceptanceProjection     `json:"acceptance"`
	RunCommand            *RunCommandStatus        `json:"runCommand,omitempty"`
	// BlockingDecision and BlockingApproval are read-only concrete resources.
	// A projector may populate them only when the canonical active Run is in the
	// matching blocked state and its exact blocker reference resolves to that
	// owner resource. GovernanceDisplay is never a selector for these fields.
	BlockingDecision *Decision               `json:"blockingDecision,omitempty"`
	BlockingApproval *Approval               `json:"blockingApproval,omitempty"`
	DisplayOutcome   WorkspaceDisplayOutcome `json:"displayOutcome"`
	Activity         WorkspaceActivityFeed   `json:"activity"`
}

func CloneWorkspaceRuntimeView(item WorkspaceRuntimeView) WorkspaceRuntimeView {
	item.Projection = CloneProjectionStatus(item.Projection)
	item.TaskProgress = CloneTaskProgress(item.TaskProgress)
	item.ConvergenceStatus = CloneConvergenceStatus(item.ConvergenceStatus)
	item.Acceptance = CloneAcceptanceProjection(item.Acceptance)
	item.RunCommand = CloneRunCommandStatus(item.RunCommand)
	item.BlockingDecision = cloneDecisionProjectionPointer(item.BlockingDecision)
	item.BlockingApproval = cloneApprovalProjectionPointer(item.BlockingApproval)
	item.ConsistencyDiagnostic = CloneConsistencyDiagnostic(item.ConsistencyDiagnostic)
	item.DisplayOutcome = CloneWorkspaceDisplayOutcome(item.DisplayOutcome)
	item.Activity = CloneWorkspaceActivityFeed(item.Activity)
	return item
}

func cloneDecisionProjectionPointer(item *Decision) *Decision {
	if item == nil {
		return nil
	}
	ret := CloneDecision(*item)
	return &ret
}

func cloneApprovalProjectionPointer(item *Approval) *Approval {
	if item == nil {
		return nil
	}
	ret := CloneApproval(*item)
	return &ret
}

type WorkspaceProjectionSection string

const (
	WorkspaceProjectionSectionOverview        WorkspaceProjectionSection = "overview"
	WorkspaceProjectionSectionRuntimeProgress WorkspaceProjectionSection = "runtime_progress"
	WorkspaceProjectionSectionActivity        WorkspaceProjectionSection = "activity"
	WorkspaceProjectionSectionGovernance      WorkspaceProjectionSection = "governance"
	WorkspaceProjectionSectionEvidence        WorkspaceProjectionSection = "evidence"
	WorkspaceProjectionSectionResult          WorkspaceProjectionSection = "result"
	WorkspaceProjectionSectionArtifacts       WorkspaceProjectionSection = "artifacts"
	WorkspaceProjectionSectionMemory          WorkspaceProjectionSection = "memory"
	WorkspaceProjectionSectionLLMUsage        WorkspaceProjectionSection = "llm_usage"
)

// WorkspaceProjectionChanged is an immutable projection-invalidation notice.
// Consumers must reload the canonical RuntimeView instead of rebuilding state
// from this notification.
type WorkspaceProjectionChanged struct {
	ID              string                       `json:"id"`
	WorkspaceID     string                       `json:"workspaceId"`
	RunID           string                       `json:"runId,omitempty"`
	Revision        WorkspaceRefreshRevision     `json:"revision"`
	ChangedSections []WorkspaceProjectionSection `json:"changedSections,omitempty"`
	ProjectionState string                       `json:"projectionState,omitempty"`
	UpdatedAt       string                       `json:"updatedAt,omitempty"`
}

func CloneWorkspaceProjectionChanged(item WorkspaceProjectionChanged) WorkspaceProjectionChanged {
	item.ChangedSections = append([]WorkspaceProjectionSection(nil), item.ChangedSections...)
	return item
}
