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

// source: workspace_definition_reads.go

func ReadGoalByOwnerCommand(ctx context.Context, hub magicevent.Hub, goalID common.GoalID) (*workspacemodel.Goal, error) {
	if hub == nil || goalID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Workspace != nil {
		record, readErr := views.Workspace.GetGoal(commandCtx, workspaceID, goalID)
		if readErr != nil {
			return nil, readErr
		}
		if record.ID != goalID || (workspaceID != "" && record.WorkspaceID != workspaceID) {
			return nil, common.ErrConflict
		}
		return goalModelFromRecord(record), nil
	}
	command := workspaceevents.GetGoalCommand{
		WorkspaceID: workspaceID,
		GoalID:      goalID,
	}
	event := magicevent.NewEventWithContext(workspaceevents.TopicWorkspaceCommandGetGoal, sourceModule, workspaceevents.CommandDestination, magicevent.NewHeader(), commandCtx, command)
	ownerevent.BindLane(event, workspaceevents.Contracts(), workspaceevents.TopicWorkspaceCommandGetGoal, "goal", string(goalID), workspaceID, "", "")
	response, err := ownerevent.WorkspaceOwner[workspaceevents.GoalResult](hub.Send(event), workspaceevents.TopicWorkspaceCommandGetGoal)
	if err != nil {
		return nil, err
	}
	if err := response.ValidateFor(command); err != nil {
		return nil, err
	}
	return workspacemodel.CloneGoal(response.Goal), nil
}

func ListGoalsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*workspacemodel.Goal, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Workspace == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Workspace.ListGoalsByWorkspace(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	seen := make(map[common.GoalID]struct{}, len(records))
	out := make([]*workspacemodel.Goal, 0, len(records))
	for _, rec := range records {
		if rec.ID == "" || rec.WorkspaceID != workspaceID {
			return nil, common.ErrConflict
		}
		if _, dup := seen[rec.ID]; dup {
			return nil, common.ErrConflict
		}
		seen[rec.ID] = struct{}{}
		out = append(out, goalModelFromRecord(rec))
	}
	return out, nil
}

func goalModelFromRecord(rec workorchprojectioncontract.GoalRecord) *workspacemodel.Goal {
	return workspacemodel.CloneGoal(&workspacemodel.Goal{
		ID:                     rec.ID,
		WorkspaceID:            rec.WorkspaceID,
		Text:                   rec.Text,
		DefinitionRevision:     rec.DefinitionRevision,
		PreviousDefinitionHash: rec.PreviousDefinitionHash,
		PreviousGoalID:         rec.PreviousGoalID,
		LineageState:           rec.LineageState,
	})
}

// source: workspace_dod_reads.go

func ReadDoDByOwnerCommand(ctx context.Context, hub magicevent.Hub, dodID common.DoDID) (*workspacemodel.DoD, error) {
	if hub == nil || dodID == "" {
		return nil, common.ErrInvalidArgument
	}
	workspaceID := workspaceScopeFromContext(ctx)
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	if views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD); err == nil && views.Workspace != nil {
		record, readErr := views.Workspace.GetDoD(commandCtx, workspaceID, dodID)
		if readErr != nil {
			return nil, readErr
		}
		if record.ID != dodID || (workspaceID != "" && record.WorkspaceID != workspaceID) {
			return nil, common.ErrConflict
		}
		return dodModelFromRecord(record), nil
	}
	command := workspaceevents.GetDoDCommand{
		WorkspaceID: workspaceID,
		DoDID:       dodID,
	}
	event := magicevent.NewEventWithContext(workspaceevents.TopicWorkspaceCommandGetDoD, sourceModule, workspaceevents.CommandDestination, magicevent.NewHeader(), commandCtx, command)
	ownerevent.BindLane(event, workspaceevents.Contracts(), workspaceevents.TopicWorkspaceCommandGetDoD, "dod", string(dodID), workspaceID, "", "")
	response, err := ownerevent.WorkspaceOwner[workspaceevents.DoDResult](hub.Send(event), workspaceevents.TopicWorkspaceCommandGetDoD)
	if err != nil {
		return nil, err
	}
	if err := response.ValidateFor(command); err != nil {
		return nil, err
	}
	return workspacemodel.CloneDoD(response.DoD), nil
}

func ListDoDsByWorkspaceOwnerCommand(ctx context.Context, hub magicevent.Hub, workspaceID common.WorkspaceID) ([]*workspacemodel.DoD, error) {
	if hub == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	commandCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Workspace == nil {
		return nil, common.ErrNotFound
	}
	records, err := views.Workspace.ListDoDsByWorkspace(commandCtx, workspaceID)
	if err != nil {
		return nil, err
	}
	seen := make(map[common.DoDID]struct{}, len(records))
	out := make([]*workspacemodel.DoD, 0, len(records))
	for _, rec := range records {
		if rec.ID == "" || rec.WorkspaceID != workspaceID {
			return nil, common.ErrConflict
		}
		if _, dup := seen[rec.ID]; dup {
			return nil, common.ErrConflict
		}
		seen[rec.ID] = struct{}{}
		out = append(out, dodModelFromRecord(rec))
	}
	return out, nil
}

func dodModelFromRecord(rec workorchprojectioncontract.DoDRecord) *workspacemodel.DoD {
	return workspacemodel.CloneDoD(&workspacemodel.DoD{
		ID:                     rec.ID,
		WorkspaceID:            rec.WorkspaceID,
		Items:                  append([]string(nil), rec.Items...),
		State:                  rec.State,
		DefinitionRevision:     rec.DefinitionRevision,
		PreviousDefinitionHash: rec.PreviousDefinitionHash,
		PreviousDoDID:          rec.PreviousDoDID,
		LineageState:           rec.LineageState,
	})
}

// source: workspace_template_reads.go

func ReadWorkspaceTemplateByOwnerCommand(ctx context.Context, hub magicevent.Hub, templateID string) (*workspacemodel.WorkspaceTemplate, error) {
	if hub == nil || templateID == "" {
		return nil, common.ErrInvalidArgument
	}
	views, err := workorchdeps.ResolveDisplayReadViews(hub, workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return nil, err
	}
	if views.Workspace == nil {
		return nil, common.ErrNotFound
	}
	rec, err := views.Workspace.GetTemplate(ctx, templateID)
	if err != nil {
		return nil, err
	}
	if rec.ID != templateID {
		return nil, common.ErrConflict
	}
	return workspaceTemplateModelFromRecord(rec), nil
}

func ListWorkspaceTemplatesByOwnerCommand(ctx context.Context, hub magicevent.Hub) ([]*workspacemodel.WorkspaceTemplate, error) {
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
	records, err := views.Workspace.ListTemplates(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(records))
	out := make([]*workspacemodel.WorkspaceTemplate, 0, len(records))
	for _, rec := range records {
		if rec.ID == "" {
			return nil, common.ErrConflict
		}
		if _, dup := seen[rec.ID]; dup {
			return nil, common.ErrConflict
		}
		seen[rec.ID] = struct{}{}
		out = append(out, workspaceTemplateModelFromRecord(rec))
	}
	return out, nil
}

func workspaceTemplateModelFromRecord(rec workorchprojectioncontract.WorkspaceTemplateRecord) *workspacemodel.WorkspaceTemplate {
	var sources []workspacemodel.TemplateSource
	if rec.EffectiveSources != nil {
		sources = make([]workspacemodel.TemplateSource, len(rec.EffectiveSources))
		for idx, src := range rec.EffectiveSources {
			sources[idx] = workspacemodel.TemplateSource{
				TemplateID:  src.TemplateID,
				ContentHash: src.ContentHash,
			}
		}
	}
	return &workspacemodel.WorkspaceTemplate{
		Builtin:           rec.Builtin,
		ID:                rec.ID,
		ParentTemplateIDs: append([]string(nil), rec.ParentTemplateIDs...),
		EffectiveSources:  sources,
		Name:              rec.Name,
		Description:       rec.Description,
		GoalText:          rec.GoalText,
		DoDItems:          append([]string(nil), rec.DoDItems...),
		DefaultSoulID:     rec.DefaultSoulID,
		SoulBindings:      soulbinding.StringMap(rec.SoulBindings),
		ContextHints:      rec.ContextHints.Clone(),
		EvidencePolicies:  workorcheventpayload.CloneSlice(rec.EvidencePolicies),
	}
}

// source: workspace_reads.go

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
