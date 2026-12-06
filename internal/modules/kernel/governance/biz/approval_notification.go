package governance

import (
	"context"
	"fmt"

	magicevent "github.com/muidea/magicCommon/event"
	eventstreamevents "github.com/muidea/workorch/internal/modules/blocks/eventstream/pkg/events"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func (m *Biz) deliverResolvedApproval(ctx context.Context, item *governancemodel.Approval) error {
	if m == nil || m.approvalService == nil || m.EventHub() == nil || item == nil ||
		(item.State != common.ApprovalStateApproved && item.State != common.ApprovalStateRejected) {
		return common.ErrInvalidArgument
	}
	if item.EvidenceRecordedAt == "" {
		if err := m.recordApprovalGovernanceEvidence(ctx, item); err != nil {
			return err
		}
		updated, err := m.approvalService.MarkEvidenceRecorded(ctx, item)
		if err != nil {
			return err
		}
		item = updated
	}
	if item.ResolutionNotificationPublishedAt != "" {
		return nil
	}
	data, err := approvalResolutionNotification(item)
	if err != nil {
		return err
	}
	if err := m.recordApprovalResolution(ctx, data); err != nil {
		return err
	}
	if err := m.publishApprovalChanged(ctx, governanceevents.TopicApprovalResolved, data); err != nil {
		return err
	}
	_, err = m.approvalService.MarkNotificationPublished(ctx, item)
	return err
}

func approvalResolutionNotification(item *governancemodel.Approval) (governanceevents.ApprovalChangedData, error) {
	if item == nil {
		return governanceevents.ApprovalChangedData{}, common.ErrInvalidArgument
	}
	data := governanceevents.ApprovalChangedData{
		NotificationID: approvalResolvedNotificationID(item), ResolutionID: item.ResolutionID,
		ApprovalID: item.ID, WorkspaceID: item.WorkspaceID, RunID: item.RunID, StepID: item.StepID,
		Reason: item.Reason, Action: item.Action, Context: item.Context.Clone().Fields,
		ResolutionContext: item.ResolutionContext.Clone().Fields, Principal: item.ResolutionPrincipal.Normalized(), State: item.State,
	}
	if err := data.Validate(); err != nil {
		return governanceevents.ApprovalChangedData{}, err
	}
	return data, nil
}

func (m *Biz) recordApprovalResolution(ctx context.Context, data governanceevents.ApprovalChangedData) error {
	if m == nil || m.EventHub() == nil || data.Validate() != nil {
		return common.ErrInvalidArgument
	}
	topic := eventstreamevents.TopicEventStreamCommandRecordApprovalResolution
	command := eventstreamevents.RecordApprovalResolutionCommand{Data: eventstreamevents.ApprovalResolutionFact{
		NotificationID: data.NotificationID, ResolutionID: data.ResolutionID, ApprovalID: data.ApprovalID,
		WorkspaceID: data.WorkspaceID, RunID: data.RunID, StepID: data.StepID, Reason: data.Reason, Action: data.Action,
		Context: append([]workorcheventpayload.Field(nil), data.Context...), ResolutionContext: append([]workorcheventpayload.Field(nil), data.ResolutionContext...),
		PrincipalKind: string(data.Principal.Kind), PrincipalSubjectID: data.Principal.SubjectID, State: data.State,
	}}
	event := magicevent.NewEventWithContext(topic, governancecommon.ModuleID, eventstreamevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	bindOwnerLane(event, eventstreamevents.Contracts(), topic, "approval", string(data.ApprovalID), data.WorkspaceID, data.RunID, data.StepID)
	response, _, ok, err := unwrapOwnerEventResult[eventstreamevents.RecordApprovalResolutionResult](m.SendEvent(event), common.ErrInvalidArgument)
	if err != nil {
		return err
	}
	if !ok || response.NotificationID != data.NotificationID || response.ResolutionID != data.ResolutionID || response.ApprovalID != data.ApprovalID ||
		response.WorkspaceID != data.WorkspaceID || response.RunID != data.RunID {
		return common.ErrInvalidArgument
	}
	return nil
}

func (m *Biz) publishApprovalChanged(ctx context.Context, topic string, data governanceevents.ApprovalChangedData) error {
	if m == nil || m.EventHub() == nil || data.Validate() != nil {
		return common.ErrInvalidArgument
	}
	event := magicevent.NewEventWithContext(topic, governancecommon.ModuleID, governanceevents.ApprovalNotificationDestination, magicevent.NewHeader(), ctx, data)
	bindOwnerLane(event, governanceevents.Contracts(), topic, "approval", string(data.ApprovalID), data.WorkspaceID, data.RunID, data.StepID)
	m.PostEvent(event)
	return nil
}

func approvalResolvedNotificationID(item *governancemodel.Approval) string {
	if item == nil || item.WorkspaceID == "" || item.RunID == "" || item.ID == "" || item.ResolutionID == "" {
		return ""
	}
	return fmt.Sprintf("approval-notification/resolved/%s/%s/%s/%s", item.WorkspaceID, item.RunID, item.ID, item.ResolutionID)
}
