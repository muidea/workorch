package workorchprojectioncontract

import (
	"time"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/soulbinding"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

//workorch:gen value_ops=clone
type WorkspaceHighWatermark struct {
	WorkspaceID common.WorkspaceID `json:"workspaceId"`
	Revision    int64              `json:"revision"`
}

//workorch:gen value_ops=clone
type ResultRecord struct {
	Revision             uint64                                           `json:"revision"`
	ID                   common.ResultID                                  `json:"id"`
	WorkspaceID          common.WorkspaceID                               `json:"workspaceId"`
	RunID                common.RunID                                     `json:"runId"`
	GoalID               common.GoalID                                    `json:"goalId,omitempty"`
	DoDID                common.DoDID                                     `json:"doDId,omitempty"`
	State                common.ResultState                               `json:"state"`
	Title                string                                           `json:"title,omitempty"`
	Summary              string                                           `json:"summary,omitempty"`
	SourceType           string                                           `json:"sourceType,omitempty"`
	SourceRef            string                                           `json:"sourceRef,omitempty"`
	EvidenceRefs         []string                                         `json:"evidenceRefs,omitempty"`
	ArtifactRefs         []common.ArtifactID                              `json:"artifactRefs,omitempty"`
	DoDAssessment        runtimecontract.DoDAssessment                    `json:"doDAssessment"`
	SummaryDetail        runtimecontract.ResultSummary                    `json:"summaryDetail"`
	AcceptedAt           string                                           `json:"acceptedAt,omitempty"`
	RejectedAt           string                                           `json:"rejectedAt,omitempty"`
	AcceptedBy           string                                           `json:"acceptedBy,omitempty"`
	CreatedAt            string                                           `json:"createdAt,omitempty"`
	UpdatedAt            string                                           `json:"updatedAt,omitempty"`
	RuntimeCloseout      *runtimecontract.RuntimeResultCloseout           `json:"runtimeCloseout,omitempty"`
	TerminalMaterialHash string                                           `json:"terminalMaterialHash,omitempty"`
	TerminalDelivery     *runtimecontract.RuntimeTerminalDeliveryIdentity `json:"terminalDelivery,omitempty"`
}

//workorch:gen value_ops=clone
type ArtifactRecord struct {
	ID                 common.ArtifactID            `json:"id"`
	WorkspaceID        common.WorkspaceID           `json:"workspaceId"`
	RunID              common.RunID                 `json:"runId"`
	ResultID           common.ResultID              `json:"resultId,omitempty"`
	StepID             common.StepID                `json:"stepId,omitempty"`
	ToolCallID         common.ToolCallID            `json:"toolCallId,omitempty"`
	PatchID            common.PatchID               `json:"patchId,omitempty"`
	ValidationResultID common.ValidationResultID    `json:"validationResultId,omitempty"`
	ArtifactType       string                       `json:"artifactType,omitempty"`
	Category           string                       `json:"category,omitempty"`
	Name               string                       `json:"name,omitempty"`
	Summary            string                       `json:"summary,omitempty"`
	URI                string                       `json:"uri,omitempty"`
	ContentType        string                       `json:"contentType,omitempty"`
	State              common.ArtifactState         `json:"state,omitempty"`
	EvidenceRefs       []string                     `json:"evidenceRefs,omitempty"`
	Metadata           workorcheventpayload.Payload `json:"metadata,omitempty"`
	SourceRef          string                       `json:"sourceRef,omitempty"`
	TerminalDeliveryID string                       `json:"terminalDeliveryId,omitempty"`
	MaterialHash       string                       `json:"materialHash,omitempty"`
	CreatedAt          string                       `json:"createdAt,omitempty"`
	UpdatedAt          string                       `json:"updatedAt,omitempty"`
}

//workorch:gen value_ops=clone
type ArtifactContentRead struct {
	ArtifactID    common.ArtifactID  `json:"artifactId"`
	WorkspaceID   common.WorkspaceID `json:"workspaceId"`
	RunID         common.RunID       `json:"runId"`
	URI           string             `json:"uri"`
	FileName      string             `json:"fileName"`
	ContentType   string             `json:"contentType"`
	Content       []byte             `json:"content"`
	ContentSHA256 string             `json:"contentSha256"`
}

//workorch:gen value_ops=clone
type RunExecutionIntentReceipt struct {
	Version     string                                          `json:"version"`
	PayloadHash string                                          `json:"payloadHash"`
	RecordedAt  time.Time                                       `json:"recordedAt"`
	Admission   runtimecontract.RuntimeExecutionIntentAdmission `json:"admission"`
}

//workorch:gen value_ops=clone
type RunRecord struct {
	ExecutionIntentReceipts []RunExecutionIntentReceipt                      `json:"executionIntentReceipts,omitempty"`
	Revision                uint64                                           `json:"revision"`
	WorkspaceRunGeneration  uint64                                           `json:"workspaceRunGeneration"`
	ID                      common.RunID                                     `json:"id"`
	WorkspaceID             common.WorkspaceID                               `json:"workspaceId"`
	GoalID                  common.GoalID                                    `json:"goalId,omitempty"`
	DoDID                   common.DoDID                                     `json:"doDId,omitempty"`
	Lineage                 RunLineageRecord                                 `json:"lineage"`
	DefinitionRevision      string                                           `json:"definitionRevision,omitempty"`
	StartupInputHash        string                                           `json:"startupInputHash,omitempty"`
	InitialStepKind         string                                           `json:"initialStepKind,omitempty"`
	RuntimeBootstrap        *runtimecontract.RuntimeBootstrap                `json:"runtimeBootstrap,omitempty"`
	ActivationRequestID     string                                           `json:"activationRequestId,omitempty"`
	ReconciliationRequestID string                                           `json:"reconciliationRequestId,omitempty"`
	ReconciliationScope     runtimecontract.RuntimeCWIReconciliationScope    `json:"reconciliationScope,omitempty"`
	RuntimeState            *runtimecontract.RuntimeStateRecord              `json:"runtimeState,omitempty"`
	RuntimeStateHash        string                                           `json:"runtimeStateHash,omitempty"`
	RuntimeLifecycleFence   *runtimecontract.RuntimeOpaqueLifecycleFence     `json:"runtimeLifecycleFence,omitempty"`
	State                   common.RunState                                  `json:"state"`
	BlockingTicketID        common.TicketID                                  `json:"blockingTicketId,omitempty"`
	BlockingApprovalID      common.ApprovalID                                `json:"blockingApprovalId,omitempty"`
	FailureReason           string                                           `json:"failureReason,omitempty"`
	CreatedAt               string                                           `json:"createdAt,omitempty"`
	StartedAt               string                                           `json:"startedAt,omitempty"`
	EndedAt                 string                                           `json:"endedAt,omitempty"`
	TerminalDelivery        *runtimecontract.RuntimeTerminalDeliveryIdentity `json:"terminalDelivery,omitempty"`
	TerminalResultID        common.ResultID                                  `json:"terminalResultId,omitempty"`
}

//workorch:gen value_ops=clone
type RunLineageRecord struct {
	PredecessorRunID    common.RunID    `json:"predecessorRunId,omitempty"`
	PredecessorResultID common.ResultID `json:"predecessorResultId,omitempty"`
	SuccessorRunID      common.RunID    `json:"successorRunId,omitempty"`
	LineageState        string          `json:"lineageState,omitempty"`
}

//workorch:gen value_ops=clone
type StepRecord struct {
	ID     common.StepID                `json:"id"`
	RunID  common.RunID                 `json:"runId"`
	Kind   string                       `json:"kind"`
	State  common.StepState             `json:"state"`
	Input  workorcheventpayload.Payload `json:"input,omitempty"`
	Output workorcheventpayload.Payload `json:"output,omitempty"`
}

//workorch:gen value_ops=clone
type RuntimeCheckpointRecord struct {
	ID                 common.CheckpointID          `json:"id"`
	WorkspaceID        common.WorkspaceID           `json:"workspaceId"`
	RunID              common.RunID                 `json:"runId"`
	CheckpointType     common.CheckpointType        `json:"checkpointType"`
	CurrentStepID      common.StepID                `json:"currentStepId,omitempty"`
	RunStateSnapshot   common.RunState              `json:"runStateSnapshot,omitempty"`
	BlockingTicketID   common.TicketID              `json:"blockingTicketId,omitempty"`
	BlockingApprovalID common.ApprovalID            `json:"blockingApprovalId,omitempty"`
	ThreadRef          string                       `json:"threadRef,omitempty"`
	OccurredAt         string                       `json:"occurredAt,omitempty"`
	RestorableUntil    string                       `json:"restorableUntil,omitempty"`
	Data               workorcheventpayload.Payload `json:"data,omitempty"`
}

//workorch:gen value_ops=clone
type DefinitionClarificationRecord struct {
	Class                       string              `json:"class"`
	SchemaVersion               uint32              `json:"schemaVersion"`
	OpenBindingHash             string              `json:"openBindingHash,omitempty"`
	RequiredActionKind          string              `json:"requiredActionKind,omitempty"`
	CandidateID                 string              `json:"candidateId,omitempty"`
	CandidateRevision           uint64              `json:"candidateRevision,omitempty"`
	CandidateHash               string              `json:"candidateHash,omitempty"`
	ViolationOrGapCode          string              `json:"violationOrGapCode,omitempty"`
	CanonicalSignatureVersion   string              `json:"canonicalSignatureVersion,omitempty"`
	CanonicalSignature          string              `json:"canonicalSignature,omitempty"`
	CanonicalSignatureHash      string              `json:"canonicalSignatureHash,omitempty"`
	OffendingRefs               []string            `json:"offendingRefs,omitempty"`
	DefinitionRevision          string              `json:"definitionRevision,omitempty"`
	StartupInputHash            string              `json:"startupInputHash,omitempty"`
	AuthoritySnapshotID         string              `json:"authoritySnapshotId,omitempty"`
	ClarificationDispatchID     string              `json:"clarificationDispatchId,omitempty"`
	FocusRef                    string              `json:"focusRef,omitempty"`
	LogicalRequestID            string              `json:"logicalRequestId,omitempty"`
	SemanticDocumentHash        string              `json:"semanticDocumentHash,omitempty"`
	ResolutionID                common.ResolutionID `json:"resolutionId,omitempty"`
	ResolutionBindingHash       string              `json:"resolutionBindingHash,omitempty"`
	ResolutionCandidateID       string              `json:"resolutionCandidateId,omitempty"`
	ResolutionCandidateRevision uint64              `json:"resolutionCandidateRevision,omitempty"`
	ResolutionCandidateHash     string              `json:"resolutionCandidateHash,omitempty"`
	AdmissionResultHash         string              `json:"admissionResultHash,omitempty"`
	ReplacementIntentID         string              `json:"replacementIntentId,omitempty"`
	ReplacementIntentHash       string              `json:"replacementIntentHash,omitempty"`
	SuccessorDefinitionRevision string              `json:"successorDefinitionRevision,omitempty"`
	SuccessorStartupInputHash   string              `json:"successorStartupInputHash,omitempty"`
}

//workorch:gen value_ops=clone
type GovernanceApprovalPrincipalRecord struct {
	Kind      string `json:"kind"`
	SubjectID string `json:"subjectId"`
}

//workorch:gen value_ops=clone
type RuntimeGovernanceBindingRecord struct {
	AuthoritySnapshotID string `json:"authoritySnapshotId"`
	DispatchID          string `json:"dispatchId"`
	DependencyKind      string `json:"dependencyKind"`
	SubjectRef          string `json:"subjectRef"`
	RequestedAction     string `json:"requestedAction"`
	RiskLevel           string `json:"riskLevel"`
	AuthorizationHash   string `json:"authorizationHash"`
}

//workorch:gen value_ops=clone
type GovernanceResolutionProposalRecord struct {
	ResolutionID                      common.ResolutionID               `json:"resolutionId"`
	TargetState                       common.ApprovalState              `json:"targetState"`
	Principal                         GovernanceApprovalPrincipalRecord `json:"principal"`
	Context                           workorcheventpayload.Payload      `json:"context,omitempty"`
	State                             string                            `json:"state"`
	FailureClass                      string                            `json:"failureClass,omitempty"`
	FailureReason                     string                            `json:"failureReason,omitempty"`
	ProposedAt                        string                            `json:"proposedAt,omitempty"`
	CommittedAt                       string                            `json:"committedAt,omitempty"`
	EvidenceRecordedAt                string                            `json:"evidenceRecordedAt,omitempty"`
	ResolutionNotificationPublishedAt string                            `json:"resolutionNotificationPublishedAt,omitempty"`
}

//workorch:gen value_ops=clone
type RuntimeGovernanceResolutionProposalRecord struct {
	ResolutionID                      common.ResolutionID          `json:"resolutionId"`
	ResolutionType                    string                       `json:"resolutionType"`
	Payload                           workorcheventpayload.Payload `json:"payload,omitempty"`
	ContinuationAction                string                       `json:"continuationAction,omitempty"`
	ResumeRunID                       common.RunID                 `json:"resumeRunId,omitempty"`
	SuccessorRunID                    common.RunID                 `json:"successorRunId,omitempty"`
	PayloadHash                       string                       `json:"payloadHash,omitempty"`
	State                             string                       `json:"state"`
	FailureClass                      string                       `json:"failureClass,omitempty"`
	FailureReason                     string                       `json:"failureReason,omitempty"`
	CreatedAt                         string                       `json:"createdAt,omitempty"`
	UpdatedAt                         string                       `json:"updatedAt,omitempty"`
	EvidenceRecordedAt                string                       `json:"evidenceRecordedAt,omitempty"`
	ResolutionNotificationPublishedAt string                       `json:"resolutionNotificationPublishedAt,omitempty"`
}

//workorch:gen value_ops=clone
type GovernanceContractChangeCandidateRef struct {
	ID       string `json:"id"`
	Revision uint64 `json:"revision"`
	Hash     string `json:"hash"`
}

//workorch:gen value_ops=clone
type GovernanceContractChangeDifference struct {
	ItemID         string `json:"itemId"`
	Kind           string `json:"kind"`
	Action         string `json:"action"`
	OriginalText   string `json:"originalText,omitempty"`
	ProposedText   string `json:"proposedText,omitempty"`
	SemanticChange string `json:"semanticChange"`
}

//workorch:gen value_ops=clone
type GovernanceContractChangeImpact struct {
	SubjectID        string `json:"subjectId"`
	Kind             string `json:"kind"`
	ProposedHandling string `json:"proposedHandling"`
	Reason           string `json:"reason"`
}

//workorch:gen value_ops=clone
type GovernanceContractChangeProposalRecord struct {
	SchemaVersion                    int                                   `json:"schemaVersion"`
	WorkspaceID                      common.WorkspaceID                    `json:"workspaceId"`
	RunID                            common.RunID                          `json:"runId"`
	BaseDefinitionRevision           string                                `json:"baseDefinitionRevision"`
	BaseStartupInputHash             string                                `json:"baseStartupInputHash"`
	BaseInputRevision                uint64                                `json:"baseInputRevision"`
	BaseInputHash                    string                                `json:"baseInputHash"`
	ProposedBy                       string                                `json:"proposedBy"`
	TriggerFacts                     string                                `json:"triggerFacts"`
	Discovery                        string                                `json:"discovery"`
	RootCauseOrUnknown               string                                `json:"rootCauseOrUnknown"`
	WhyChange                        string                                `json:"whyChange"`
	EvidenceRefs                     []string                              `json:"evidenceRefs,omitempty"`
	EvidenceGaps                     string                                `json:"evidenceGaps,omitempty"`
	Differences                      []GovernanceContractChangeDifference  `json:"differences,omitempty"`
	Alternatives                     string                                `json:"alternatives"`
	NoChangeConsequences             string                                `json:"noChangeConsequences"`
	UnaffectedContinuationConditions string                                `json:"unaffectedContinuationConditions"`
	Impacts                          []GovernanceContractChangeImpact      `json:"impacts,omitempty"`
	EffectsAndReceipts               string                                `json:"effectsAndReceipts"`
	OutstandingCosts                 string                                `json:"outstandingCosts"`
	ReservedBudget                   string                                `json:"reservedBudget"`
	AdditionalCostDurationRisk       string                                `json:"additionalCostDurationRisk"`
	RequiredAuthorization            string                                `json:"requiredAuthorization"`
	DecisionScope                    string                                `json:"decisionScope"`
	ApplicationConditions            string                                `json:"applicationConditions"`
	RecoveryRestrictions             string                                `json:"recoveryRestrictions"`
	FinalCandidate                   *GovernanceContractChangeCandidateRef `json:"finalCandidate,omitempty"`
}

//workorch:gen value_ops=clone
type GovernanceContractChangeRevisionRecord struct {
	RequestID    string                                 `json:"requestId"`
	Revision     uint64                                 `json:"revision"`
	Hash         string                                 `json:"hash"`
	RegisteredAt string                                 `json:"registeredAt"`
	Proposal     GovernanceContractChangeProposalRecord `json:"proposal"`
}

//workorch:gen value_ops=clone
type GovernanceTicketRecord struct {
	ID                                common.TicketID                            `json:"id"`
	WorkspaceID                       common.WorkspaceID                         `json:"workspaceId"`
	RunID                             common.RunID                               `json:"runId"`
	StepID                            common.StepID                              `json:"stepId,omitempty"`
	Reason                            string                                     `json:"reason,omitempty"`
	DecisionKind                      string                                     `json:"decisionKind,omitempty"`
	Question                          string                                     `json:"question,omitempty"`
	Context                           workorcheventpayload.Payload               `json:"context,omitempty"`
	State                             common.DecisionTicketState                 `json:"state"`
	AutoGovernance                    workorcheventpayload.Payload               `json:"autoGovernance,omitempty"`
	FailureClass                      string                                     `json:"failureClass,omitempty"`
	FailureSignature                  string                                     `json:"failureSignature,omitempty"`
	AllowedRecoveryActions            []string                                   `json:"allowedRecoveryActions,omitempty"`
	DefinitionClarification           *DefinitionClarificationRecord             `json:"definitionClarification,omitempty"`
	RuntimeGovernanceProposal         *RuntimeGovernanceResolutionProposalRecord `json:"runtimeGovernanceProposal,omitempty"`
	ContractChangeRevisions           []GovernanceContractChangeRevisionRecord   `json:"contractChangeRevisions,omitempty"`
	ResolvedAt                        string                                     `json:"resolvedAt,omitempty"`
	ResolvedBy                        string                                     `json:"resolvedBy,omitempty"`
	CreatedAt                         string                                     `json:"createdAt,omitempty"`
	UpdatedAt                         string                                     `json:"updatedAt,omitempty"`
	CreatedNotificationPublishedAt    string                                     `json:"createdNotificationPublishedAt,omitempty"`
	ResolutionNotificationPublishedAt string                                     `json:"resolutionNotificationPublishedAt,omitempty"`
}

//workorch:gen value_ops=clone
type GovernanceResolutionRecord struct {
	ID                 common.ResolutionID          `json:"id"`
	TicketID           common.TicketID              `json:"ticketId"`
	ResolvedAt         string                       `json:"resolvedAt,omitempty"`
	Type               string                       `json:"type"`
	Payload            workorcheventpayload.Payload `json:"payload,omitempty"`
	ContinuationAction string                       `json:"continuationAction,omitempty"`
	ResumeRunID        common.RunID                 `json:"resumeRunId,omitempty"`
	SuccessorRunID     common.RunID                 `json:"successorRunId,omitempty"`
}

//workorch:gen value_ops=clone
type ApprovalRecord struct {
	ID                                common.ApprovalID                   `json:"id"`
	WorkspaceID                       common.WorkspaceID                  `json:"workspaceId"`
	RunID                             common.RunID                        `json:"runId"`
	StepID                            common.StepID                       `json:"stepId,omitempty"`
	Reason                            string                              `json:"reason,omitempty"`
	Action                            string                              `json:"action,omitempty"`
	Context                           workorcheventpayload.Payload        `json:"context,omitempty"`
	ResolutionContext                 workorcheventpayload.Payload        `json:"resolutionContext,omitempty"`
	State                             common.ApprovalState                `json:"state"`
	AutoGovernance                    workorcheventpayload.Payload        `json:"autoGovernance,omitempty"`
	ResolutionID                      common.ResolutionID                 `json:"resolutionId,omitempty"`
	ResolutionPrincipal               GovernanceApprovalPrincipalRecord   `json:"resolutionPrincipal"`
	RuntimeGovernance                 *RuntimeGovernanceBindingRecord     `json:"runtimeGovernance,omitempty"`
	ResolutionProposal                *GovernanceResolutionProposalRecord `json:"resolutionProposal,omitempty"`
	EvidenceRecordedAt                string                              `json:"evidenceRecordedAt,omitempty"`
	ResolutionNotificationPublishedAt string                              `json:"resolutionNotificationPublishedAt,omitempty"`
	ResolvedAt                        string                              `json:"resolvedAt,omitempty"`
	ResolvedBy                        string                              `json:"resolvedBy,omitempty"`
	CreatedAt                         string                              `json:"createdAt,omitempty"`
	UpdatedAt                         string                              `json:"updatedAt,omitempty"`
}

//workorch:gen value_ops=clone
type AutoGovernanceTraceRecord struct {
	ID                 common.AutoGovernanceTraceID `json:"id"`
	WorkspaceID        common.WorkspaceID           `json:"workspaceId"`
	RunID              common.RunID                 `json:"runId"`
	StepID             common.StepID                `json:"stepId,omitempty"`
	ItemType           string                       `json:"itemType,omitempty"`
	ItemID             string                       `json:"itemId,omitempty"`
	Action             string                       `json:"action,omitempty"`
	RiskLevel          string                       `json:"riskLevel,omitempty"`
	Confidence         float64                      `json:"confidence,omitempty"`
	PolicyMatched      string                       `json:"policyMatched,omitempty"`
	PolicyBlocked      string                       `json:"policyBlocked,omitempty"`
	BudgetBefore       int                          `json:"budgetBefore,omitempty"`
	BudgetAfter        int                          `json:"budgetAfter,omitempty"`
	Reason             string                       `json:"reason,omitempty"`
	EvidenceRefs       []string                     `json:"evidenceRefs,omitempty"`
	PromptFingerprint  string                       `json:"promptFingerprint,omitempty"`
	LLMProviderID      string                       `json:"llmProviderId,omitempty"`
	LLMModel           string                       `json:"llmModel,omitempty"`
	LLMDecisionPreview string                       `json:"llmDecisionPreview,omitempty"`
	Status             string                       `json:"status"`
	OccurredAt         string                       `json:"occurredAt,omitempty"`
}

//workorch:gen value_ops=clone
type ToolCallRecord struct {
	ID          common.ToolCallID            `json:"id"`
	WorkspaceID common.WorkspaceID           `json:"workspaceId"`
	RunID       common.RunID                 `json:"runId"`
	StepID      common.StepID                `json:"stepId"`
	ToolName    string                       `json:"toolName"`
	Arguments   workorcheventpayload.Payload `json:"arguments,omitempty"`
	State       common.ToolCallState         `json:"state"`
	StartedAt   string                       `json:"startedAt,omitempty"`
	EndedAt     string                       `json:"endedAt,omitempty"`
	ExitSummary string                       `json:"exitSummary,omitempty"`
	Output      workorcheventpayload.Payload `json:"output,omitempty"`
	Error       string                       `json:"error,omitempty"`
}

//workorch:gen value_ops=clone
type PatchCoverageTargetRecord struct {
	GoalRequirementID string `json:"goalRequirementId,omitempty"`
	TargetText        string `json:"targetText,omitempty"`
}

//workorch:gen value_ops=clone
type PatchRecord struct {
	ID               common.PatchID                 `json:"id"`
	WorkspaceID      common.WorkspaceID             `json:"workspaceId"`
	RunID            common.RunID                   `json:"runId"`
	StepID           common.StepID                  `json:"stepId"`
	ToolCallID       common.ToolCallID              `json:"toolCallId,omitempty"`
	ApprovalID       common.ApprovalID              `json:"approvalId,omitempty"`
	PatchType        string                         `json:"patchType,omitempty"`
	TargetRef        string                         `json:"targetRef,omitempty"`
	Content          string                         `json:"content,omitempty"`
	Diff             string                         `json:"diff,omitempty"`
	Summary          string                         `json:"summary,omitempty"`
	CoverageTargets  []PatchCoverageTargetRecord    `json:"coverageTargets,omitempty"`
	State            common.PatchState              `json:"state"`
	BeforeHash       string                         `json:"beforeHash,omitempty"`
	AfterHash        string                         `json:"afterHash,omitempty"`
	AffectedFiles    []string                       `json:"affectedFiles,omitempty"`
	AddedLines       int                            `json:"addedLines,omitempty"`
	DeletedLines     int                            `json:"deletedLines,omitempty"`
	RiskLevel        string                         `json:"riskLevel,omitempty"`
	RiskReasons      []string                       `json:"riskReasons,omitempty"`
	Diagnostics      []workorcheventpayload.Payload `json:"diagnostics,omitempty"`
	OriginalContent  string                         `json:"originalContent,omitempty"`
	OriginalExists   bool                           `json:"originalExists,omitempty"`
	ReverseDiff      string                         `json:"reverseDiff,omitempty"`
	RevertApprovalID common.ApprovalID              `json:"revertApprovalId,omitempty"`
	RevertedAt       string                         `json:"revertedAt,omitempty"`
	CreatedAt        string                         `json:"createdAt,omitempty"`
	AppliedAt        string                         `json:"appliedAt,omitempty"`
}

//workorch:gen value_ops=clone
type ValidationResultRecord struct {
	ID              common.ValidationResultID    `json:"id"`
	WorkspaceID     common.WorkspaceID           `json:"workspaceId"`
	RunID           common.RunID                 `json:"runId"`
	StepID          common.StepID                `json:"stepId"`
	ValidationKind  string                       `json:"validationKind,omitempty"`
	TargetRef       string                       `json:"targetRef,omitempty"`
	State           common.ValidationResultState `json:"state"`
	Summary         string                       `json:"summary,omitempty"`
	EvidenceRef     string                       `json:"evidenceRef,omitempty"`
	EvidenceQuality common.EvidenceQuality       `json:"evidenceQuality,omitempty"`
	EvidenceReason  string                       `json:"evidenceReason,omitempty"`
	ZeroWork        bool                         `json:"zeroWork,omitempty"`
	EvidenceTags    []string                     `json:"evidenceTags,omitempty"`
	StartedAt       string                       `json:"startedAt,omitempty"`
	EndedAt         string                       `json:"endedAt,omitempty"`
}

//workorch:gen value_ops=clone
type RuntimeValidationOutputRecord struct {
	Offset            int64                                           `json:"offset"`
	ChunkSHA256       string                                          `json:"chunkSha256"`
	SourceReceiptHash string                                          `json:"sourceReceiptHash"`
	StageID           string                                          `json:"stageId"`
	Stream            string                                          `json:"stream"`
	Identity          runtimecontract.RuntimeValidationOutputIdentity `json:"identity"`
	SavedSHA256       string                                          `json:"savedSha256"`
	Raw               []byte                                          `json:"raw"`
}

//workorch:gen value_ops=clone
type SoulRecord struct {
	ID                          common.SoulID `json:"id"`
	Revision                    uint64        `json:"revision"`
	ContentHash                 string        `json:"contentHash"`
	SourceProvenance            string        `json:"sourceProvenance"`
	Name                        string        `json:"name"`
	Description                 string        `json:"description,omitempty"`
	BusinessDomains             []string      `json:"businessDomains,omitempty"`
	SoulMD                      string        `json:"soulMd"`
	AllowedSkillRefs            []string      `json:"allowedSkillRefs,omitempty"`
	AllowedMCPServerRefs        []string      `json:"allowedMcpServerRefs,omitempty"`
	AllowedCapabilityRefs       []string      `json:"allowedCapabilityRefs,omitempty"`
	AllowedCapabilityCategories []string      `json:"allowedCapabilityCategories,omitempty"`
	AllowedToolKinds            []string      `json:"allowedToolKinds,omitempty"`
}

//workorch:gen value_ops=clone
type SkillRecord struct {
	ID                     common.SkillID                        `json:"id"`
	Name                   string                                `json:"name"`
	Version                string                                `json:"version"`
	Description            string                                `json:"description,omitempty"`
	TriggerRules           []string                              `json:"triggerRules,omitempty"`
	Instruction            string                                `json:"instruction"`
	ReferenceRefs          []string                              `json:"referenceRefs,omitempty"`
	RequiredToolKinds      []string                              `json:"requiredToolKinds,omitempty"`
	RequiredMCPServerRefs  []string                              `json:"requiredMcpServerRefs,omitempty"`
	RequiredCapabilityRefs []string                              `json:"requiredCapabilityRefs,omitempty"`
	Constraints            []string                              `json:"constraints,omitempty"`
	Provenance             workorchgovernancecontract.Provenance `json:"provenance"`
}

//workorch:gen value_ops=clone
type MCPServerRecord struct {
	ID                    common.MCPServerID `json:"id"`
	Name                  string             `json:"name"`
	Transport             string             `json:"transport"`
	Endpoint              string             `json:"endpoint,omitempty"`
	Command               string             `json:"command,omitempty"`
	Args                  []string           `json:"args,omitempty"`
	Env                   map[string]string  `json:"environmentRefs,omitempty"`
	Enabled               bool               `json:"enabled"`
	AllowedTools          []string           `json:"allowedTools,omitempty"`
	AllowedResources      []string           `json:"allowedResources,omitempty"`
	AllowedPrompts        []string           `json:"allowedPrompts,omitempty"`
	DefaultApprovalPolicy string             `json:"defaultApprovalPolicy,omitempty"`
	SessionPolicy         string             `json:"sessionPolicy,omitempty"`
	TimeoutMillis         int                `json:"timeoutMillis,omitempty"`
}

//workorch:gen value_ops=clone
type MCPCapabilityRecord struct {
	ID                           common.MCPCapabilityID       `json:"id"`
	ServerID                     common.MCPServerID           `json:"serverId"`
	Kind                         string                       `json:"kind"`
	Name                         string                       `json:"name"`
	DisplayName                  string                       `json:"displayName"`
	Description                  string                       `json:"description,omitempty"`
	Category                     string                       `json:"category,omitempty"`
	Tags                         []string                     `json:"tags,omitempty"`
	UsageHint                    string                       `json:"usageHint,omitempty"`
	InputSummary                 string                       `json:"inputSummary,omitempty"`
	OutputSummary                string                       `json:"outputSummary,omitempty"`
	StageHints                   []string                     `json:"stageHints,omitempty"`
	RiskLevel                    string                       `json:"riskLevel,omitempty"`
	EffectScope                  string                       `json:"effectScope,omitempty"`
	IdempotencyClass             string                       `json:"idempotencyClass,omitempty"`
	ValidationProofApplicability string                       `json:"validationProofApplicability,omitempty"`
	Schema                       workorcheventpayload.Payload `json:"schema,omitempty"`
	URI                          string                       `json:"uri,omitempty"`
	Enabled                      bool                         `json:"enabled"`
	ApprovalPolicy               string                       `json:"approvalPolicy,omitempty"`
	Source                       string                       `json:"source,omitempty"`
	SourceRef                    string                       `json:"sourceRef,omitempty"`
	Revision                     uint64                       `json:"revision"`
}

//workorch:gen value_ops=clone
type MCPSelectionSnapshot struct {
	Servers      []MCPServerRecord     `json:"servers,omitempty"`
	Capabilities []MCPCapabilityRecord `json:"capabilities,omitempty"`
	SnapshotHash string                `json:"snapshotHash,omitempty"`
}

//workorch:gen value_ops=clone
type MemoryItemRecord struct {
	ID                  common.MemoryID    `json:"id"`
	WorkspaceID         common.WorkspaceID `json:"workspaceId"`
	RunID               common.RunID       `json:"runId,omitempty"`
	SourceType          string             `json:"sourceType"`
	SourceRef           string             `json:"sourceRef,omitempty"`
	MemoryType          string             `json:"memoryType"`
	Content             string             `json:"content,omitempty"`
	Summary             string             `json:"summary"`
	Tags                []string           `json:"tags,omitempty"`
	Importance          int                `json:"importance,omitempty"`
	Confidence          int                `json:"confidence,omitempty"`
	Visibility          string             `json:"visibility,omitempty"`
	EmbeddingProviderID string             `json:"embeddingProviderId,omitempty"`
	EmbeddingModel      string             `json:"embeddingModel,omitempty"`
	EmbeddingText       string             `json:"embeddingText,omitempty"`
	Vector              []float64          `json:"vector,omitempty"`
	VectorScore         float64            `json:"vectorScore,omitempty"`
}

//workorch:gen value_ops=clone
type MemoryListPage struct {
	Items      []MemoryItemRecord `json:"items,omitempty"`
	NextCursor common.MemoryID    `json:"nextCursor,omitempty"`
}

//workorch:gen value_ops=clone
type MemoryRecallTraceRecord struct {
	ID                     common.MemoryRecallTraceID                          `json:"id"`
	WorkspaceID            common.WorkspaceID                                  `json:"workspaceId"`
	RunID                  common.RunID                                        `json:"runId"`
	StepID                 common.StepID                                       `json:"stepId,omitempty"`
	GraphNodeID            string                                              `json:"graphNodeId,omitempty"`
	Stage                  string                                              `json:"stage,omitempty"`
	Source                 string                                              `json:"source"`
	Policy                 string                                              `json:"policy,omitempty"`
	Status                 string                                              `json:"status"`
	ProviderID             string                                              `json:"providerId,omitempty"`
	ModelID                string                                              `json:"modelId,omitempty"`
	Operation              string                                              `json:"operation,omitempty"`
	QueryTextPreview       string                                              `json:"queryTextPreview,omitempty"`
	QueryTextSha256        string                                              `json:"queryTextSha256,omitempty"`
	MinScore               float64                                             `json:"minScore,omitempty"`
	Limit                  int                                                 `json:"limit,omitempty"`
	EmbeddingModel         string                                              `json:"embeddingModel,omitempty"`
	VectorDimension        int                                                 `json:"vectorDimension,omitempty"`
	RefreshSource          string                                              `json:"refreshSource,omitempty"`
	SelectionPolicyVersion string                                              `json:"selectionPolicyVersion,omitempty"`
	CandidateMemoryIDs     []common.MemoryID                                   `json:"candidateMemoryIds,omitempty"`
	SelectedMemoryIDs      []common.MemoryID                                   `json:"selectedMemoryIds,omitempty"`
	ExcludedMemoryIDs      []common.MemoryID                                   `json:"excludedMemoryIds,omitempty"`
	TypeQuota              map[string]int                                      `json:"typeQuota,omitempty"`
	SelectionScores        []workorchgovernancecontract.RecallSelectionScore   `json:"selectionScores,omitempty"`
	RetrievedMemoryIDs     []common.MemoryID                                   `json:"retrievedMemoryIds,omitempty"`
	RetrievedMemoryHits    []workorchgovernancecontract.RecallHit              `json:"retrievedMemoryHits,omitempty"`
	ContextBudget          workorchgovernancecontract.RecallContextBudget      `json:"contextBudget"`
	SemanticRecall         *workorchgovernancecontract.RecallSelectionEvidence `json:"semanticRecall,omitempty"`
	FallbackFrom           string                                              `json:"fallbackFrom,omitempty"`
	Reason                 string                                              `json:"reason,omitempty"`
	OccurredAt             string                                              `json:"occurredAt,omitempty"`
	EvidenceRef            string                                              `json:"evidenceRef,omitempty"`
}

//workorch:gen value_ops=clone
type WorkspaceStartupInputMappingRecord struct {
	CandidateItemRef string `json:"candidateItemRef"`
	ItemRef          string `json:"itemRef"`
}

//workorch:gen value_ops=clone
type WorkspaceStartupInputRecord struct {
	WorkspaceID                       common.WorkspaceID                   `json:"workspaceId"`
	DefinitionRevision                string                               `json:"definitionRevision"`
	GoalDefinitionRef                 string                               `json:"goalDefinitionRef"`
	GoalTextHash                      string                               `json:"goalTextHash"`
	DoDDefinitionRefs                 []string                             `json:"doDDefinitionRefs,omitempty"`
	DoDItemSetHash                    string                               `json:"doDItemSetHash"`
	WorkspaceTemplateRef              string                               `json:"workspaceTemplateRef"`
	TemplateRevision                  string                               `json:"templateRevision"`
	TemplateSnapshotHash              string                               `json:"templateSnapshotHash"`
	RuntimeProfileContractsHash       string                               `json:"runtimeProfileContractsHash"`
	SpecificationHash                 string                               `json:"specificationHash,omitempty"`
	ResolvedProjectWorkspaceDirectory string                               `json:"resolvedProjectWorkspaceDirectory"`
	CandidateItemToItemRefMappings    []WorkspaceStartupInputMappingRecord `json:"candidateItemToItemRefMappings,omitempty"`
	CandidateItemToItemRefMappingHash string                               `json:"candidateItemToItemRefMappingHash"`
	StartupInputHash                  string                               `json:"startupInputHash"`
}

//workorch:gen value_ops=clone
type WorkspaceActivationAdmissionRecord struct {
	WorkspaceID                        common.WorkspaceID  `json:"workspaceId"`
	CandidateID                        string              `json:"candidateId"`
	CandidateRevision                  uint64              `json:"candidateRevision"`
	CandidateHash                      string              `json:"candidateHash"`
	DefinitionRevision                 string              `json:"definitionRevision"`
	StartupInputHash                   string              `json:"startupInputHash"`
	State                              string              `json:"state"`
	BlockingTicketID                   common.TicketID     `json:"blockingTicketId,omitempty"`
	ClarificationResolutionID          common.ResolutionID `json:"clarificationResolutionId,omitempty"`
	ClarificationResolutionBindingHash string              `json:"clarificationResolutionBindingHash,omitempty"`
}

//workorch:gen value_ops=clone
type WorkspaceRecord struct {
	Revision             uint64                                           `json:"revision"`
	ID                   common.WorkspaceID                               `json:"id"`
	Title                string                                           `json:"title"`
	Description          string                                           `json:"description,omitempty"`
	DeliverableDirectory string                                           `json:"deliverableDirectory,omitempty"`
	InternalDirectory    string                                           `json:"internalDirectory,omitempty"`
	State                common.WorkspaceState                            `json:"state"`
	ActiveRunID          common.RunID                                     `json:"activeRunId,omitempty"`
	TemplateID           string                                           `json:"templateId,omitempty"`
	TemplateBindingHash  string                                           `json:"templateBindingHash,omitempty"`
	ProfileID            string                                           `json:"profileId,omitempty"`
	DefaultLLMSelection  *runtimecontract.ProviderInferenceSelection      `json:"defaultLLMSelection,omitempty"`
	DefaultSoulID        common.SoulID                                    `json:"defaultSoulId,omitempty"`
	SoulBindings         []soulbinding.Binding                            `json:"soulBindings,omitempty"`
	ContextHints         workorcheventpayload.Payload                     `json:"contextHints,omitempty"`
	EvidencePolicies     []workorcheventpayload.Payload                   `json:"evidencePolicies,omitempty"`
	StartupInput         *WorkspaceStartupInputRecord                     `json:"startupInput,omitempty"`
	ActivationAdmission  *WorkspaceActivationAdmissionRecord              `json:"activationAdmission,omitempty"`
	TerminalDelivery     *runtimecontract.RuntimeTerminalDeliveryIdentity `json:"terminalDelivery,omitempty"`
	AuthoringSummary     *WorkspaceAuthoringSummary                       `json:"authoringSummary,omitempty"`
}

//workorch:gen value_ops=clone
type GoalRecord struct {
	ID                     common.GoalID      `json:"id"`
	WorkspaceID            common.WorkspaceID `json:"workspaceId"`
	Text                   string             `json:"text"`
	DefinitionRevision     string             `json:"definitionRevision,omitempty"`
	PreviousDefinitionHash string             `json:"previousDefinitionHash,omitempty"`
	PreviousGoalID         common.GoalID      `json:"previousGoalId,omitempty"`
	LineageState           string             `json:"lineageState,omitempty"`
}

//workorch:gen value_ops=clone
type DoDRecord struct {
	ID                     common.DoDID       `json:"id"`
	WorkspaceID            common.WorkspaceID `json:"workspaceId"`
	Items                  []string           `json:"items,omitempty"`
	State                  common.DoDState    `json:"state"`
	DefinitionRevision     string             `json:"definitionRevision,omitempty"`
	PreviousDefinitionHash string             `json:"previousDefinitionHash,omitempty"`
	PreviousDoDID          common.DoDID       `json:"previousDoDId,omitempty"`
	LineageState           string             `json:"lineageState,omitempty"`
}

//workorch:gen value_ops=clone
type WorkspaceTemplateRecord struct {
	Builtin           bool                                        `json:"builtin,omitempty"`
	ID                string                                      `json:"id"`
	ParentTemplateIDs []string                                    `json:"parentTemplateIds,omitempty"`
	EffectiveSources  []workorchdefinitioncontract.TemplateSource `json:"effectiveSources,omitempty"`
	Name              string                                      `json:"name"`
	Description       string                                      `json:"description,omitempty"`
	GoalText          string                                      `json:"goalText,omitempty"`
	DoDItems          []string                                    `json:"doDItems,omitempty"`
	DefaultSoulID     string                                      `json:"defaultSoulId,omitempty"`
	SoulBindings      []soulbinding.Binding                       `json:"soulBindings,omitempty"`
	ContextHints      workorcheventpayload.Payload                `json:"contextHints,omitempty"`
	EvidencePolicies  []workorcheventpayload.Payload              `json:"evidencePolicies,omitempty"`
}
