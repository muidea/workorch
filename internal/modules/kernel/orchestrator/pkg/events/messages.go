package events

import (
	"fmt"

	modulecommon "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const definitionPackage = "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
const CommandDestination = modulecommon.ModuleID

type DriveRuntimeCommand struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	// RecoveryLeaseGeneration is an SM-4 private scheduler credential. A
	// normal Start/Resume leaves it zero and therefore cannot claim or execute
	// a persisted recoverable-wait probe.
	RecoveryLeaseGeneration uint64
	// ReconciliationRequestID/Generation are set only for an accepted Run
	// continuation.  They are persisted by the Orchestrator before ordinary
	// candidate driving, so a resume always re-observes the current workspace.
	// Zero values retain the activation-sealed first-generation behavior.
	ReconciliationRequestID  string
	ReconciliationGeneration uint64
}

type DriveRuntimeResult struct {
	WorkspaceID         common.WorkspaceID
	RunID               common.RunID
	StateRevision       uint64
	EvidenceRevision    string
	DefinitionRevision  string
	AuthoritySnapshotID string
	DispatchID          string
	State               runtimecontract.ConvergenceState
	BlockingTicketID    common.TicketID
	BlockingApprovalID  common.ApprovalID
	RecoverableWait     *runtimecontract.RuntimeRecoverableWaitView
	Terminal            *runtimecontract.RuntimeTerminalDecision
	// AdministrativeTermination is the persisted SM-4 handoff for a Run-owned
	// cancel/supersede intent. It is distinct from the SM-2 convergence terminal
	// and is consumed only by the terminal-delivery lane.
	AdministrativeTermination *runtimecontract.RuntimeTerminationRecord
}

type QueryRuntimeOperationReceiptCommand struct {
	WorkspaceID     common.WorkspaceID
	RunID           common.RunID
	DispatchID      string
	OperationID     string
	ExecutionKey    string
	Fence           uint64
	GovernanceGrant *runtimecontract.RuntimeOperationGovernanceGrant
	// ReadSource 用于历史读取依赖重观察；owner 必须反查原 dispatch/operation/authority。
	ReadSource *runtimecontract.RuntimeOperationExecutionContext
}

type QueryRuntimeOperationReceiptResult struct {
	Found   bool
	Receipt *runtimecontract.RuntimeOperationReceipt
}

type CommitRuntimeOperationReceiptCommand struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	DispatchID  string
	Fence       uint64
	Receipt     runtimecontract.RuntimeOperationReceipt
}

type CommitRuntimeOperationReceiptResult struct {
	Receipt       runtimecontract.RuntimeOperationReceipt
	StateRevision uint64
}

type RuntimeGovernanceResolutionDisposition string

const (
	RuntimeGovernanceResolutionDispositionCommitted RuntimeGovernanceResolutionDisposition = "committed"
	RuntimeGovernanceResolutionDispositionStale     RuntimeGovernanceResolutionDisposition = "stale_diagnostic"
	RuntimeGovernanceResolutionDispositionDuplicate RuntimeGovernanceResolutionDisposition = "duplicate"
)

type CommitRuntimeGovernanceTicketResolutionCommand struct {
	ResolutionID common.ResolutionID
	TicketID     common.TicketID
	WorkspaceID  common.WorkspaceID
	RunID        common.RunID
	Outcome      runtimecontract.RuntimeGovernanceResolutionOutcome
	Summary      string
	EvidenceRefs []string
}

type CommitRuntimeGovernanceApprovalResolutionCommand struct {
	ResolutionID common.ResolutionID
	ApprovalID   common.ApprovalID
	WorkspaceID  common.WorkspaceID
	RunID        common.RunID
	Outcome      runtimecontract.RuntimeGovernanceResolutionOutcome
	Summary      string
	EvidenceRefs []string
}

type CommitRuntimeGovernanceResolutionResult struct {
	WorkspaceID         common.WorkspaceID
	RunID               common.RunID
	ResolutionID        common.ResolutionID
	Disposition         RuntimeGovernanceResolutionDisposition
	StateRevision       uint64
	EvidenceRevision    string
	AuthoritySnapshotID string
	State               runtimecontract.ConvergenceState
	Terminal            *runtimecontract.RuntimeTerminalDecision
}

// Validate checks the immutable cross-owner commit fact. It does not advance
// Runtime state; SM-2 remains exclusively owned by Orchestrator Biz.
func (r CommitRuntimeGovernanceResolutionResult) Validate() error {
	if r.WorkspaceID == "" || r.RunID == "" || r.ResolutionID == "" {
		return fmt.Errorf("%w: runtime governance result requires workspace, run, and resolution identity", common.ErrInvalidArgument)
	}
	switch r.Disposition {
	case RuntimeGovernanceResolutionDispositionCommitted,
		RuntimeGovernanceResolutionDispositionStale,
		RuntimeGovernanceResolutionDispositionDuplicate:
	default:
		return fmt.Errorf("%w: invalid runtime governance resolution disposition %q", common.ErrInvalidArgument, r.Disposition)
	}
	if r.StateRevision == 0 || r.AuthoritySnapshotID == "" || r.State == "" {
		return fmt.Errorf("%w: runtime governance result requires committed state identity", common.ErrInvalidArgument)
	}
	switch r.State {
	case runtimecontract.ConvergenceStateComplete, runtimecontract.ConvergenceStateFailed:
		if r.Terminal == nil {
			return fmt.Errorf("%w: terminal runtime governance result requires terminal detail", common.ErrInvalidArgument)
		}
	case runtimecontract.ConvergenceStateNeedPrerequisite,
		runtimecontract.ConvergenceStateNeedStateChange,
		runtimecontract.ConvergenceStateNeedValidation,
		runtimecontract.ConvergenceStateNeedAssessment,
		runtimecontract.ConvergenceStateNeedGovernance:
		if r.Terminal != nil {
			return fmt.Errorf("%w: non-terminal runtime governance result cannot carry terminal detail", common.ErrInvalidArgument)
		}
	default:
		return fmt.Errorf("%w: invalid runtime governance convergence state %q", common.ErrInvalidArgument, r.State)
	}
	return nil
}

func MessageContracts() []eventcontract.MessageContract {
	ret := []eventcontract.MessageContract{
		eventcontract.CommandTopic[BeginWorkspaceRuntimeQuiescenceCommand, BeginWorkspaceRuntimeQuiescenceResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommandBeginWorkspaceRuntimeQuiescence).MessageContract(),
		eventcontract.CommandTopic[ConfirmWorkspaceRuntimeQuiescenceCommand, ConfirmWorkspaceRuntimeQuiescenceResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommandConfirmWorkspaceRuntimeQuiescence).MessageContract(),
		eventcontract.CommandTopic[SealWorkspaceOrchestratorDeletionCommand, SealWorkspaceOrchestratorDeletionResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommandSealWorkspaceDeletion).MessageContract(),
		eventcontract.CommandTopic[PurgeWorkspaceOrchestratorEvidenceCommand, PurgeWorkspaceOrchestratorEvidenceResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommandPurgeWorkspaceEvidence).MessageContract(),
		eventcontract.CommandTopic[RecordDecisionEvidenceCommand, RecordDecisionEvidenceResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommandRecordDecisionEvidence).MessageContract(),
		eventcontract.CommandTopic[RecordApprovalEvidenceCommand, RecordApprovalEvidenceResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommandRecordApprovalEvidence).MessageContract(),
		eventcontract.CommandTopic[DriveRuntimeCommand, DriveRuntimeResult]("orchestrator", definitionPackage, eventcontract.CommandClassExecute, eventcontract.LanePolicyExecute, TopicOrchestratorDriveRuntime).MessageContract(),
		eventcontract.CommandTopic[QueryRuntimeOperationReceiptCommand, QueryRuntimeOperationReceiptResult]("orchestrator", definitionPackage, eventcontract.CommandClassRead, eventcontract.LanePolicyQuery, TopicOrchestratorQueryRuntimeOperationReceipt).MessageContract(),
		eventcontract.CommandTopic[CommitRuntimeOperationReceiptCommand, CommitRuntimeOperationReceiptResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommitRuntimeOperationReceipt).MessageContract(),
		eventcontract.CommandTopic[RequestRuntimeTerminationCommand, RequestRuntimeTerminationResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorRequestRuntimeTermination).MessageContract(),
		eventcontract.CommandTopic[CommitRuntimeGovernanceTicketResolutionCommand, CommitRuntimeGovernanceResolutionResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommitRuntimeGovernanceTicket).MessageContract(),
		eventcontract.CommandTopic[CommitRuntimeGovernanceApprovalResolutionCommand, CommitRuntimeGovernanceResolutionResult]("orchestrator", definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOrchestratorCommitRuntimeGovernanceApproval).MessageContract(),
	}
	ret = append(ret,
		eventcontract.DataTopic[RuntimeDriveObservedData]("orchestrator", definitionPackage, eventcontract.LanePolicyState, TopicOrchestratorRuntimeDriveObserved).MessageContract(),
	)
	return ret
}
