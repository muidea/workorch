package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerevent"
	workspaceeventmapping "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/eventmapping"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/soulbinding"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func ReadWorkspaceByOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) (*workspacemodel.Workspace, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	command := workspaceevents.GetWorkspaceCommand{WorkspaceID: workspaceID}
	event := magicevent.NewEventWithContext(workspaceevents.TopicWorkspaceCommandGet, sourceModule, workspaceevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	ownerevent.BindLane(event, workspaceevents.Contracts(), workspaceevents.TopicWorkspaceCommandGet, "workspace", string(workspaceID), workspaceID, "", "")
	response, err := ownerevent.WorkspaceOwner[workspaceevents.WorkspaceResult](hub.Send(event), workspaceevents.TopicWorkspaceCommandGet)
	if err != nil {
		return nil, err
	}
	if err := response.ValidateFor(command); err != nil {
		return nil, err
	}
	return workspaceeventmapping.Workspace(response.Workspace), nil
}

func ReadWorkspaceDisplayByOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) (*workspacemodel.Workspace, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Workspace != nil {
		record, readErr := views.Workspace.GetWorkspace(ctx, workspaceID)
		if readErr != nil {
			return nil, readErr
		}
		if record.ID != workspaceID {
			return nil, common.ErrConflict
		}
		return workspaceModelFromRecord(record), nil
	}
	return ReadWorkspaceByOwnerCommand(ctx, hub, workspaceID)
}

func ListWorkspacesByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]*workspacemodel.Workspace, error) {
	return listWorkspacesByOwnerCommand(ctx, hub, false)
}

func ListWorkspaceIDsByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]common.WorkspaceID, error) {
	items, err := listWorkspacesByOwnerCommand(ctx, hub, true)
	if err != nil {
		return nil, err
	}
	ids := make([]common.WorkspaceID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids, nil
}

func listWorkspacesByOwnerCommand(ctx context.Context, hub magicevent.Hub, identityOnly bool) ([]*workspacemodel.Workspace, error) {
	if hub == nil {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Workspace == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Workspace.ListWorkspaces(ctx, identityOnly)
	if err != nil {
		return nil, err
	}
	seen := make(map[common.WorkspaceID]struct{}, len(records))
	out := make([]*workspacemodel.Workspace, 0, len(records))
	for _, rec := range records {
		if rec.ID == "" {
			return nil, common.ErrConflict
		}
		if _, dup := seen[rec.ID]; dup {
			return nil, common.ErrConflict
		}
		seen[rec.ID] = struct{}{}
		out = append(out, workspaceModelFromRecord(rec))
	}
	return out, nil
}

func workspaceModelFromRecord(rec workorchprojectioncontract.WorkspaceRecord) *workspacemodel.Workspace {
	model := &workspacemodel.Workspace{
		Revision:             rec.Revision,
		ID:                   rec.ID,
		Title:                rec.Title,
		Description:          rec.Description,
		DeliverableDirectory: rec.DeliverableDirectory,
		InternalDirectory:    rec.InternalDirectory,
		State:                rec.State,
		ActiveRunID:          rec.ActiveRunID,
		TemplateID:           rec.TemplateID,
		TemplateBindingHash:  rec.TemplateBindingHash,
		ProfileID:            rec.ProfileID,
		DefaultSoulID:        rec.DefaultSoulID,
		SoulBindings:         soulbinding.SoulIDMap(rec.SoulBindings),
		ContextHints:         rec.ContextHints.Clone(),
		EvidencePolicies:     workorcheventpayload.CloneSlice(rec.EvidencePolicies),
	}
	if rec.DefaultLLMSelection != nil {
		val := *rec.DefaultLLMSelection
		model.DefaultLLMSelection = &val
	}
	if rec.StartupInput != nil {
		mappings := make([]workspacemodel.CandidateItemToItemRefMapping, 0, len(rec.StartupInput.CandidateItemToItemRefMappings))
		for _, m := range rec.StartupInput.CandidateItemToItemRefMappings {
			mappings = append(mappings, workspacemodel.CandidateItemToItemRefMapping{
				CandidateItemRef: m.CandidateItemRef,
				ItemRef:          m.ItemRef,
			})
		}
		if len(rec.StartupInput.CandidateItemToItemRefMappings) == 0 {
			mappings = nil
		}
		model.StartupInput = &workspacemodel.WorkspaceStartupInputContract{
			WorkspaceID:                       rec.StartupInput.WorkspaceID,
			DefinitionRevision:                rec.StartupInput.DefinitionRevision,
			GoalDefinitionRef:                 rec.StartupInput.GoalDefinitionRef,
			GoalTextHash:                      rec.StartupInput.GoalTextHash,
			DoDDefinitionRefs:                 append([]string(nil), rec.StartupInput.DoDDefinitionRefs...),
			DoDItemSetHash:                    rec.StartupInput.DoDItemSetHash,
			WorkspaceTemplateRef:              rec.StartupInput.WorkspaceTemplateRef,
			TemplateRevision:                  rec.StartupInput.TemplateRevision,
			TemplateSnapshotHash:              rec.StartupInput.TemplateSnapshotHash,
			RuntimeProfileContractsHash:       rec.StartupInput.RuntimeProfileContractsHash,
			SpecificationHash:                 rec.StartupInput.SpecificationHash,
			ResolvedProjectWorkspaceDirectory: rec.StartupInput.ResolvedProjectWorkspaceDirectory,
			CandidateItemToItemRefMappings:    mappings,
			CandidateItemToItemRefMappingHash: rec.StartupInput.CandidateItemToItemRefMappingHash,
			StartupInputHash:                  rec.StartupInput.StartupInputHash,
		}
	}
	if rec.ActivationAdmission != nil {
		admission := workspacemodel.WorkspaceActivationAdmission{
			WorkspaceID:                        rec.ActivationAdmission.WorkspaceID,
			CandidateID:                        rec.ActivationAdmission.CandidateID,
			CandidateRevision:                  rec.ActivationAdmission.CandidateRevision,
			CandidateHash:                      rec.ActivationAdmission.CandidateHash,
			DefinitionRevision:                 rec.ActivationAdmission.DefinitionRevision,
			StartupInputHash:                   rec.ActivationAdmission.StartupInputHash,
			State:                              workspacemodel.WorkspaceActivationAdmissionState(rec.ActivationAdmission.State),
			BlockingTicketID:                   rec.ActivationAdmission.BlockingTicketID,
			ClarificationResolutionID:          rec.ActivationAdmission.ClarificationResolutionID,
			ClarificationResolutionBindingHash: rec.ActivationAdmission.ClarificationResolutionBindingHash,
		}.Normalized()
		model.ActivationAdmission = &admission
	}
	if rec.TerminalDelivery != nil {
		val := *rec.TerminalDelivery
		model.TerminalDelivery = &val
	}
	if rec.AuthoringSummary != nil {
		model.AuthoringSummary = &workspacemodel.AuthoringSummary{
			State:         rec.AuthoringSummary.State,
			FailurePhase:  rec.AuthoringSummary.FailurePhase,
			FailureCode:   rec.AuthoringSummary.FailureCode,
			ReviewCount:   rec.AuthoringSummary.ReviewCount,
			InputRevision: rec.AuthoringSummary.InputRevision,
		}
	}
	return model
}
