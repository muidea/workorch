package governance

import (
	"context"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

const (
	approvalApplicationSource = "application/workorchd/appservice"
	approvalGovernanceSource  = "kernel/governance"
)

type approvalCommandFamily uint8

const (
	approvalCommandFamilyQuery approvalCommandFamily = iota + 1
	approvalCommandFamilyResolution
)

func approvalCommandTopics() []string {
	return []string{
		governanceevents.TopicApprovalCommandEnsureApproved,
		governanceevents.TopicApprovalCommandEnsureRejected,
	}
}

func approvalCommandFamilyForTopic(topic string) (approvalCommandFamily, bool) {
	switch topic {
	case governanceevents.TopicApprovalCommandEnsureApproved, governanceevents.TopicApprovalCommandEnsureRejected:
		return approvalCommandFamilyResolution, true
	default:
		return 0, false
	}
}

func (m *Biz) handleApprovalCommand(ev magicevent.Event, result magicevent.Result) {
	if m == nil || m.approvals == nil || m.approvalService == nil || ev == nil {
		setApprovalMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return
	}
	ctx, err := bindApprovalCommandScope(ev.Context(), ev.Data())
	if err != nil {
		setApprovalMagicResult(result, struct{}{}, err)
		return
	}
	workspaceID := approvalCommandWorkspaceID(ev.Data())
	if workspaceID != "" {
		var unlock func()
		if approvalCommandMutatesLifecycle(ev.ID()) {
			unlock = m.lockApprovalWorkspaceLifecycleMutation(workspaceID)
		} else {
			unlock = m.lockApprovalWorkspaceMutation(workspaceID)
		}
		defer unlock()
	}
	switch ev.ID() {
	case governanceevents.TopicApprovalCommandEnsureApproved:
		response, err := m.executeEnsureApprovedCommand(ctx, ev)
		setApprovalMagicResult(result, response, err)
	case governanceevents.TopicApprovalCommandEnsureRejected:
		response, err := m.executeEnsureRejectedCommand(ctx, ev)
		setApprovalMagicResult(result, response, err)
	default:
		setApprovalMagicResult(result, struct{}{}, common.ErrInvalidArgument)
	}
}

func approvalCommandMutatesLifecycle(topic string) bool {
	switch topic {
	case governanceevents.TopicApprovalCommandEnsureApproved,
		governanceevents.TopicApprovalCommandEnsureRejected:
		return true
	default:
		return false
	}
}

func bindApprovalCommandScope(ctx context.Context, data any) (context.Context, error) {
	var workspaceID common.WorkspaceID
	switch cmd := data.(type) {
	case governanceevents.EnsureApprovedCommand:
		workspaceID = cmd.WorkspaceID
	case governanceevents.EnsureRejectedCommand:
		workspaceID = cmd.WorkspaceID
	}
	if workspaceID == "" {
		return ctx, nil
	}
	return common.BindRuntimeWorkspaceContext(ctx, workspaceID)
}

func approvalCommandWorkspaceID(data any) common.WorkspaceID {
	switch cmd := data.(type) {
	case governanceevents.EnsureApprovedCommand:
		return cmd.WorkspaceID
	case governanceevents.EnsureRejectedCommand:
		return cmd.WorkspaceID
	}
	return ""
}

func validateApprovalResolutionSource(ev magicevent.Event, principal governancemodel.ApprovalResolutionPrincipal) error {
	if ev == nil || principal.Validate() != nil {
		return common.ErrInvalidArgument
	}
	principal = principal.Normalized()
	switch ev.Source() {
	case approvalApplicationSource:
		if principal.Kind != governancemodel.ApprovalResolutionPrincipalHumanOperator || principal.SubjectID != approvalApplicationSource {
			return common.ErrInvalidArgument
		}
	case approvalGovernanceSource:
		if principal.Kind != governancemodel.ApprovalResolutionPrincipalAutoGovernance || principal.SubjectID != approvalGovernanceSource {
			return common.ErrInvalidArgument
		}
	default:
		return common.ErrInvalidArgument
	}
	return nil
}

func setApprovalMagicResult[Result any](result magicevent.Result, data Result, err error) {
	if result == nil {
		return
	}
	if err != nil {
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: err.Error(), Cause: err})
		return
	}
	result.Set(data, nil)
}
