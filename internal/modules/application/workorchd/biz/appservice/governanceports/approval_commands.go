package governanceports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"

	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func ApproveApprovalItem(ctx context.Context, hub magicevent.Hub, item *governancemodel.Approval) (*governancemodel.Approval, error) {
	return resolveApprovalItem(ctx, hub, governanceevents.TopicApprovalCommandEnsureApproved, item, workorcheventpayload.Payload{})
}

func RejectApprovalItem(ctx context.Context, hub magicevent.Hub, item *governancemodel.Approval) (*governancemodel.Approval, error) {
	return resolveApprovalItem(ctx, hub, governanceevents.TopicApprovalCommandEnsureRejected, item, workorcheventpayload.Payload{})
}

func ResolveApprovalItemWithContext(ctx context.Context, hub magicevent.Hub, item *governancemodel.Approval, action string, resolutionContext workorcheventpayload.Payload) (*governancemodel.Approval, error) {
	if action == "approve" {
		return resolveApprovalItem(ctx, hub, governanceevents.TopicApprovalCommandEnsureApproved, item, resolutionContext)
	}
	return resolveApprovalItem(ctx, hub, governanceevents.TopicApprovalCommandEnsureRejected, item, resolutionContext)
}

func resolveApprovalItem(ctx context.Context, hub magicevent.Hub, topic string, item *governancemodel.Approval, resolutionContext workorcheventpayload.Payload) (*governancemodel.Approval, error) {
	if item == nil || item.ID == "" {
		return nil, common.ErrInvalidArgument
	}
	if topic == governanceevents.TopicApprovalCommandEnsureApproved {
		return resolveApproved(ctx, hub, governanceevents.EnsureApprovedCommand{
			ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
			Principal:         governancemodel.ApprovalResolutionPrincipal{Kind: governancemodel.ApprovalResolutionPrincipalHumanOperator, SubjectID: "application/workorchd/appservice"},
			ResolutionContext: resolutionContext.Clone().Fields,
		})
	}
	return resolveRejected(ctx, hub, governanceevents.EnsureRejectedCommand{
		ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID,
		Principal:         governancemodel.ApprovalResolutionPrincipal{Kind: governancemodel.ApprovalResolutionPrincipalHumanOperator, SubjectID: "application/workorchd/appservice"},
		ResolutionContext: resolutionContext.Clone().Fields,
	})
}

func resolveApproved(ctx context.Context, hub magicevent.Hub, cmd governanceevents.EnsureApprovedCommand) (*governancemodel.Approval, error) {
	topic := governanceevents.TopicApprovalCommandEnsureApproved
	event := magicevent.NewEventWithContext(topic, "application/workorchd/appservice", governanceevents.CommandDestination, magicevent.NewHeader(), ctx, cmd)
	return resolveApprovalEvent[governanceevents.EnsureApprovedResult](hub, topic, event, cmd.ApprovalID, cmd.WorkspaceID, cmd.RunID)
}

func resolveRejected(ctx context.Context, hub magicevent.Hub, cmd governanceevents.EnsureRejectedCommand) (*governancemodel.Approval, error) {
	topic := governanceevents.TopicApprovalCommandEnsureRejected
	event := magicevent.NewEventWithContext(topic, "application/workorchd/appservice", governanceevents.CommandDestination, magicevent.NewHeader(), ctx, cmd)
	return resolveApprovalEvent[governanceevents.EnsureRejectedResult](hub, topic, event, cmd.ApprovalID, cmd.WorkspaceID, cmd.RunID)
}

type approvalResolutionResult interface {
	governanceevents.EnsureApprovedResult | governanceevents.EnsureRejectedResult
}

func resolveApprovalEvent[Response approvalResolutionResult](hub magicevent.Hub, topic string, event magicevent.Event, approvalID common.ApprovalID, workspaceID common.WorkspaceID, runID common.RunID) (*governancemodel.Approval, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	ownerevent.BindLane(event, governanceevents.Contracts(), topic, "approval", string(approvalID), workspaceID, runID, "")
	response, err := ownerevent.Approval[Response](hub.Send(event), topic)
	if err != nil {
		return nil, err
	}
	var item *governancemodel.Approval
	switch value := any(response).(type) {
	case governanceevents.EnsureApprovedResult:
		item = value.Approval
	case governanceevents.EnsureRejectedResult:
		item = value.Approval
	}
	if item == nil {
		return nil, common.ErrInvalidArgument
	}
	return item, nil
}
