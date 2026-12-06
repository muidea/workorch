package events

import (
	"fmt"
	"strings"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

type ApprovalListScope string

const ApprovalListScopeAll ApprovalListScope = "all"

type ResolveApprovalCommand struct {
	ApprovalID  common.ApprovalID
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	Principal   governancemodel.ApprovalResolutionPrincipal
	// ResolutionContext is audit-only. It cannot replace fields in the
	// immutable authorization Context stored on the Approval.
	ResolutionContext []workorcheventpayload.Field
}

type EnsureApprovedCommand ResolveApprovalCommand
type EnsureRejectedCommand ResolveApprovalCommand

type ListAllApprovalsCommand struct {
	Scope  ApprovalListScope
	Cursor string
	Limit  int
}

type ListApprovalsByRunCommand struct {
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	Cursor      string
	Limit       int
}

type ListApprovalsByWorkspaceCommand struct {
	WorkspaceID common.WorkspaceID
	Cursor      string
	Limit       int
}

type OpenRuntimeApprovalRequestCommand struct {
	ApprovalID           common.ApprovalID
	WorkspaceID          common.WorkspaceID
	RunID                common.RunID
	DispatchID           string
	AuthoritySnapshotID  string
	DependencyKind       string
	SubjectRef           string
	Reason               string
	RequestedAction      string
	RiskLevel            string
	AuthorizationContext []workorcheventpayload.Field
}

type OpenRuntimeApprovalRequestResult struct {
	ApprovalID          common.ApprovalID
	WorkspaceID         common.WorkspaceID
	RunID               common.RunID
	DispatchID          string
	AuthoritySnapshotID string
}

type ApprovalChangedData struct {
	NotificationID    string
	ResolutionID      common.ResolutionID
	ApprovalID        common.ApprovalID
	WorkspaceID       common.WorkspaceID
	RunID             common.RunID
	StepID            common.StepID
	Reason            string
	Action            string
	Context           []workorcheventpayload.Field
	ResolutionContext []workorcheventpayload.Field
	Principal         governancemodel.ApprovalResolutionPrincipal
	State             common.ApprovalState
}

func (d ApprovalChangedData) Validate() error {
	if strings.TrimSpace(d.NotificationID) == "" || d.ResolutionID == "" || d.ApprovalID == "" || d.WorkspaceID == "" || d.RunID == "" || d.Principal.Validate() != nil {
		return fmt.Errorf("%w: approval resolution notification requires identity, scope and principal", common.ErrInvalidArgument)
	}
	if d.State != common.ApprovalStateApproved && d.State != common.ApprovalStateRejected {
		return fmt.Errorf("%w: approval resolution notification requires terminal state", common.ErrInvalidArgument)
	}
	return nil
}

type ListApprovalsResult struct {
	Approvals  []*governancemodel.Approval
	NextCursor string
}
type ListApprovalsByRunResult struct {
	Approvals  []*governancemodel.Approval
	NextCursor string
}
type ListApprovalsByWorkspaceResult struct {
	Approvals  []*governancemodel.Approval
	NextCursor string
}
type EnsureApprovedResult struct{ Approval *governancemodel.Approval }
type EnsureRejectedResult struct{ Approval *governancemodel.Approval }

func ApprovalCursor(item *governancemodel.Approval) string {
	if item == nil {
		return ""
	}
	return string(item.WorkspaceID) + "\x00" + string(item.RunID) + "\x00" + string(item.ID)
}

func approvalMessageContracts() []eventcontract.MessageContract {
	ret := []eventcontract.MessageContract{
		eventcontract.CommandTopic[EnsureApprovedCommand, EnsureApprovedResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicApprovalCommandEnsureApproved).MessageContract(),
		eventcontract.CommandTopic[EnsureRejectedCommand, EnsureRejectedResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicApprovalCommandEnsureRejected).MessageContract(),
		eventcontract.CommandTopic[OpenRuntimeApprovalRequestCommand, OpenRuntimeApprovalRequestResult](contractOwner, definitionPackage, eventcontract.CommandClassWrite, eventcontract.LanePolicyState, TopicOpenRuntimeApprovalRequest).MessageContract(),
	}
	for _, topic := range []string{
		TopicApprovalResolved,
	} {
		ret = append(ret, eventcontract.DataTopic[ApprovalChangedData](contractOwner, definitionPackage, eventcontract.LanePolicyState, topic).MessageContract())
	}
	return ret
}
