package events

import (
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type TicketListScope string

const TicketListScopeAll TicketListScope = "all"

type EnsureResolvedCommand struct {
	ResolutionID       common.ResolutionID
	TicketID           common.TicketID
	WorkspaceID        common.WorkspaceID
	RunID              common.RunID
	StepID             common.StepID
	DecisionKind       string
	Type               string
	Payload            []workorcheventpayload.Field
	ContinuationAction string
	ResumeRunID        common.RunID
	SuccessorRunID     common.RunID
}
type OpenRuntimeGovernanceRequestCommand struct {
	TicketID               common.TicketID
	WorkspaceID            common.WorkspaceID
	RunID                  common.RunID
	DispatchID             string
	Transaction            runtimecontract.AuthorityTransaction
	Dependency             runtimecontract.ExternalDependency
	ContinueResolutionType string
	FailResolutionType     string
}

type OpenRuntimeGovernanceRequestResult struct {
	TicketID            common.TicketID
	WorkspaceID         common.WorkspaceID
	RunID               common.RunID
	DispatchID          string
	AuthoritySnapshotID string
}

type GetTicketCommand struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	StepID      common.StepID
	TicketID    common.TicketID
}

type ListTicketsCommand struct {
	Scope  TicketListScope
	Cursor string
	Limit  int
}

type ListTicketsByRunCommand struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	Cursor      string
	Limit       int
}

type ListTicketsByWorkspaceCommand struct {
	WorkspaceID common.WorkspaceID
	Cursor      string
	Limit       int
}

type GetResolutionCommand struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	TicketID    common.TicketID
}

type TicketChangedData struct {
	NotificationID string
	TicketID       common.TicketID
	WorkspaceID    common.WorkspaceID
	RunID          common.RunID
	StepID         common.StepID
	Reason         string
	DecisionKind   string
	State          common.DecisionTicketState
}

type TicketResolvedData struct {
	NotificationID     string
	Ticket             TicketChangedData
	ResolutionID       common.ResolutionID
	ResolutionType     string
	ResolutionPayload  []workorcheventpayload.Field
	ContinuationAction string
	ResumeRunID        common.RunID
	SuccessorRunID     common.RunID
}

type GetTicketResult struct{ Ticket *governancemodel.Ticket }
type ListTicketsResult struct {
	Tickets    []*governancemodel.Ticket
	NextCursor string
}
type ListTicketsByRunResult struct {
	Tickets    []*governancemodel.Ticket
	NextCursor string
}
type ListTicketsByWorkspaceResult struct {
	Tickets    []*governancemodel.Ticket
	NextCursor string
}
type GetResolutionResult struct{ Resolution *governancemodel.Resolution }
type EnsureResolvedResult struct {
	Ticket     *governancemodel.Ticket
	Resolution *governancemodel.Resolution
}

func TicketCursor(item *governancemodel.Ticket) string {
	if item == nil {
		return ""
	}
	return string(item.WorkspaceID) + "\x00" + string(item.RunID) + "\x00" + string(item.ID)
}

func decisionMessageContracts() []eventcontract.MessageContract {
	ret := []eventcontract.MessageContract{
		eventcontract.CommandTopic[RegisterContractChangeProposalCommand, RegisterContractChangeProposalResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicRegisterContractChangeProposal).MessageContract(),
		eventcontract.CommandTopic[GetTicketCommand, GetTicketResult](contractOwner, definitionPackage, eventcontract.CommandClassRead, eventcontract.LanePolicyQuery, TopicDecisionCommandGetTicket).MessageContract(),
		eventcontract.CommandTopic[QueryWorkspaceDefinitionClarificationFactCommand, QueryWorkspaceDefinitionClarificationFactResult](contractOwner, definitionPackage, eventcontract.CommandClassRead, eventcontract.LanePolicyQuery, TopicQueryWorkspaceDefinitionClarificationFact).MessageContract(),
		eventcontract.CommandTopic[EnsureResolvedCommand, EnsureResolvedResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicDecisionCommandEnsureResolved).MessageContract(),
		eventcontract.CommandTopic[OpenRuntimeGovernanceRequestCommand, OpenRuntimeGovernanceRequestResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOpenRuntimeGovernanceRequest).MessageContract(),
		eventcontract.CommandTopic[OpenWorkspaceDefinitionClarificationRequestCommand, OpenWorkspaceDefinitionClarificationRequestResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOpenWorkspaceDefinitionClarification).MessageContract(),
		eventcontract.CommandTopic[ReconcileWorkspaceDefinitionClarificationCandidateCommand, ReconcileWorkspaceDefinitionClarificationCandidateResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicReconcileWorkspaceDefinitionClarificationCandidate).MessageContract(),
		eventcontract.CommandTopic[ResolveWorkspaceDefinitionClarificationByAdmissionCommand, ResolveWorkspaceDefinitionClarificationByAdmissionResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicResolveWorkspaceDefinitionClarificationByAdmission).MessageContract(),
		eventcontract.CommandTopic[OpenRuntimeDefinitionClarificationRequestCommand, OpenRuntimeDefinitionClarificationRequestResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOpenRuntimeDefinitionClarification).MessageContract(),
		eventcontract.CommandTopic[ResolveRuntimeDefinitionClarificationByReplacementCommand, ResolveRuntimeDefinitionClarificationByReplacementResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicResolveRuntimeDefinitionClarificationByReplacement).MessageContract(),
	}
	for _, topic := range []string{
		TopicTicketCreated,
	} {
		ret = append(ret, eventcontract.DataTopic[TicketChangedData](contractOwner, definitionPackage, eventcontract.LanePolicyState, topic).MessageContract())
	}
	ret = append(ret,
		eventcontract.DataTopic[TicketResolvedData](contractOwner, definitionPackage, eventcontract.LanePolicyState, TopicTicketResolved).MessageContract(),
	)
	return ret
}
