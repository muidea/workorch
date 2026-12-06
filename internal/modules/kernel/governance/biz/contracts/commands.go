// Package contracts defines Governance-owner-local Decision and Approval
// use-case inputs. These are not EventHub commands; cross-owner callers must
// use kernel/governance/pkg/events.
package contracts

import (
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

type CreateTicketCommand struct {
	TicketID               common.TicketID
	WorkspaceID            common.WorkspaceID
	RunID                  common.RunID
	StepID                 common.StepID
	Reason                 string
	DecisionKind           string
	Question               string
	Context                workorcheventpayload.Payload
	AutoGovernance         workorcheventpayload.Payload
	FailureClass           string
	FailureSignature       string
	AllowedRecoveryActions []string
}

type ResolveTicketCommand struct {
	ResolutionID       common.ResolutionID
	TicketID           common.TicketID
	WorkspaceID        common.WorkspaceID
	RunID              common.RunID
	StepID             common.StepID
	Type               string
	Payload            workorcheventpayload.Payload
	ContinuationAction string
	ResumeRunID        common.RunID
	SuccessorRunID     common.RunID
}

type CreateApprovalCommand struct {
	ApprovalID        common.ApprovalID
	WorkspaceID       common.WorkspaceID
	RunID             common.RunID
	StepID            common.StepID
	Reason            string
	Action            string
	Context           workorcheventpayload.Payload
	AutoGovernance    workorcheventpayload.Payload
	RuntimeGovernance *governancemodel.RuntimeGovernanceBinding
}

type ResolveApprovalCommand struct {
	ResolutionID common.ResolutionID
	ApprovalID   common.ApprovalID
	WorkspaceID  common.WorkspaceID
	RunID        common.RunID
	Principal    governancemodel.ApprovalResolutionPrincipal
	Context      workorcheventpayload.Payload
}
