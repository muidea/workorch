package governance

import (
	"context"
	"fmt"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	governancemodel "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/models"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	orchestratormodel "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (m *Biz) recordApprovalGovernanceEvidence(ctx context.Context, item *governancemodel.Approval) error {
	if m == nil || m.EventHub() == nil || item == nil || item.ID == "" {
		return common.ErrInvalidArgument
	}
	if item.State != common.ApprovalStateApproved && item.State != common.ApprovalStateRejected {
		return common.ErrConflict
	}
	// Evidence replay is content-addressed by the owner resolution. UpdatedAt
	// changes as delivery acknowledgements advance and therefore cannot be part
	// of the immutable evidence payload.
	timestamp := strings.TrimSpace(item.ResolvedAt)
	if timestamp == "" {
		return common.ErrConflict
	}
	command := orchestratorevents.RecordApprovalEvidenceCommand{
		EvidenceRecordID: orchestratormodel.StableEvidenceRecordID(fmt.Sprintf("%s/%s/%s", item.WorkspaceID, item.RunID, item.ID), "approval", "approval"),
		WorkspaceID:      item.WorkspaceID,
		RunID:            item.RunID,
		StepID:           item.StepID,
		ApprovalID:       item.ID,
		ApprovalState:    item.State,
		ResolutionID:     item.ResolutionID,
		Principal: orchestratorevents.GovernanceEvidencePrincipal{
			Kind: string(item.ResolutionPrincipal.Kind), SubjectID: item.ResolutionPrincipal.SubjectID,
		}.Normalized(),
		Reason:            strings.TrimSpace(item.Reason),
		Action:            strings.TrimSpace(item.Action),
		Context:           item.Context.Clone().Fields,
		ResolutionContext: item.ResolutionContext.Clone().Fields,
		Timestamp:         timestamp,
	}
	ev := magicevent.NewEventWithContext(
		orchestratorevents.TopicOrchestratorCommandRecordApprovalEvidence,
		governancecommon.ModuleID,
		orchestratorevents.CommandDestination,
		magicevent.NewHeader(),
		ctx,
		command,
	)
	bindOwnerLane(ev, orchestratorevents.Contracts(), ev.ID(), "approval", string(item.ID), item.WorkspaceID, item.RunID, item.StepID)
	response, raw, ok, err := unwrapOwnerEventResult[orchestratorevents.RecordApprovalEvidenceResult](
		m.SendEvent(ev),
		fmt.Errorf("approval evidence command returned no result"),
	)
	if err != nil {
		return err
	}
	if !ok || response.EvidenceRecordID != command.EvidenceRecordID || response.WorkspaceID != command.WorkspaceID || response.RunID != command.RunID ||
		response.ApprovalID != command.ApprovalID || response.ResolutionID != command.ResolutionID || response.ApprovalState != command.ApprovalState {
		return fmt.Errorf("%w: approval evidence result type %T", common.ErrInvalidArgument, raw)
	}
	return nil
}
