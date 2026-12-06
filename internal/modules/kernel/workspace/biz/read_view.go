package workspace

import (
	"context"
	"encoding/base64"

	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/soulbinding"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type workspaceReadView struct {
	biz *Biz
}

// ReadView returns an application-only detached-clone WorkspaceReadView.
func (m *Biz) ReadView() workorchprojectioncontract.WorkspaceReadView {
	return workspaceReadView{biz: m}
}

func (r workspaceReadView) GetWorkspace(ctx context.Context, workspaceID common.WorkspaceID) (workorchprojectioncontract.WorkspaceRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return workorchprojectioncontract.WorkspaceRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.WorkspaceRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.WorkspaceRecord{}, err
	}
	defer leave()
	if r.biz.workspaces == nil {
		return workorchprojectioncontract.WorkspaceRecord{}, common.ErrInvalidArgument
	}
	item, err := r.biz.getWorkspaceReadOnly(ctx, workspaceID)
	if err != nil {
		return workorchprojectioncontract.WorkspaceRecord{}, err
	}
	if workspaceDeletionCompleted(item) {
		return workorchprojectioncontract.WorkspaceRecord{}, common.ErrNotFound
	}
	return workspaceRecordFromEventDTO(workspaceDTOWithAuthoringSummary(item)), nil
}

func (r workspaceReadView) ListWorkspaces(ctx context.Context, identityOnly bool) ([]workorchprojectioncontract.WorkspaceRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	dtos, err := r.biz.listWorkspacesSnapshot(ctx, identityOnly)
	if err != nil {
		return nil, err
	}
	out := make([]workorchprojectioncontract.WorkspaceRecord, 0, len(dtos))
	for _, dto := range dtos {
		if dto == nil {
			continue
		}
		out = append(out, workspaceRecordFromEventDTO(dto))
	}
	return out, nil
}

func (r workspaceReadView) GetGoal(ctx context.Context, workspaceID common.WorkspaceID, goalID common.GoalID) (workorchprojectioncontract.GoalRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || goalID == "" {
		return workorchprojectioncontract.GoalRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.GoalRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.GoalRecord{}, err
	}
	defer leave()
	if r.biz.goals == nil {
		return workorchprojectioncontract.GoalRecord{}, common.ErrInvalidArgument
	}
	scopedCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return workorchprojectioncontract.GoalRecord{}, err
	}
	goals, _, visible, err := r.biz.readVisibleWorkspaceFormalDefinitions(scopedCtx, workspaceID, false, false)
	if err != nil {
		return workorchprojectioncontract.GoalRecord{}, err
	}
	if !visible {
		return workorchprojectioncontract.GoalRecord{}, common.ErrNotFound
	}
	for _, goal := range goals {
		if goal != nil && goal.ID == goalID {
			return goalRecordFromModel(goal), nil
		}
	}
	item, err := r.biz.goals.Get(scopedCtx, goalID)
	if err != nil {
		return workorchprojectioncontract.GoalRecord{}, err
	}
	return goalRecordFromModel(item), nil
}

func (r workspaceReadView) ListGoalsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.GoalRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := r.biz.listGoalsByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]workorchprojectioncontract.GoalRecord, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, goalRecordFromModel(item))
	}
	return out, nil
}

func (r workspaceReadView) GetDoD(ctx context.Context, workspaceID common.WorkspaceID, dodID common.DoDID) (workorchprojectioncontract.DoDRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || dodID == "" {
		return workorchprojectioncontract.DoDRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.DoDRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.DoDRecord{}, err
	}
	defer leave()
	if r.biz.dods == nil {
		return workorchprojectioncontract.DoDRecord{}, common.ErrInvalidArgument
	}
	scopedCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return workorchprojectioncontract.DoDRecord{}, err
	}
	_, dods, visible, err := r.biz.readVisibleWorkspaceFormalDefinitions(scopedCtx, workspaceID, false, false)
	if err != nil {
		return workorchprojectioncontract.DoDRecord{}, err
	}
	if !visible {
		return workorchprojectioncontract.DoDRecord{}, common.ErrNotFound
	}
	for _, dod := range dods {
		if dod != nil && dod.ID == dodID {
			return dodRecordFromModel(dod), nil
		}
	}
	item, err := r.biz.dods.Get(scopedCtx, dodID)
	if err != nil {
		return workorchprojectioncontract.DoDRecord{}, err
	}
	return dodRecordFromModel(item), nil
}

func (r workspaceReadView) ListDoDsByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.DoDRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := r.biz.listDoDsByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]workorchprojectioncontract.DoDRecord, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, dodRecordFromModel(item))
	}
	return out, nil
}

func (r workspaceReadView) GetTemplate(ctx context.Context, templateID string) (workorchprojectioncontract.WorkspaceTemplateRecord, error) {
	if r.biz == nil || ctx == nil || templateID == "" {
		return workorchprojectioncontract.WorkspaceTemplateRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.WorkspaceTemplateRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.WorkspaceTemplateRecord{}, err
	}
	defer leave()
	r.biz.templateMutationMu.Lock()
	defer r.biz.templateMutationMu.Unlock()
	if r.biz.templates == nil {
		return workorchprojectioncontract.WorkspaceTemplateRecord{}, common.ErrInvalidArgument
	}
	dto, err := r.biz.resolvedTemplateEventDTO(ctx, templateID)
	if err != nil {
		return workorchprojectioncontract.WorkspaceTemplateRecord{}, err
	}
	return workspaceTemplateRecordFromEventDTO(dto), nil
}

func (r workspaceReadView) ListTemplates(ctx context.Context) ([]workorchprojectioncontract.WorkspaceTemplateRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	r.biz.templateMutationMu.Lock()
	defer r.biz.templateMutationMu.Unlock()
	if r.biz.templates == nil {
		return nil, common.ErrInvalidArgument
	}
	dtos, err := r.biz.listResolvedTemplateEventDTOs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]workorchprojectioncontract.WorkspaceTemplateRecord, 0, len(dtos))
	for _, dto := range dtos {
		if dto == nil {
			continue
		}
		out = append(out, workspaceTemplateRecordFromEventDTO(dto))
	}
	return out, nil
}

func (r workspaceReadView) GetAuthoringDiagnostic(ctx context.Context, workspaceID common.WorkspaceID, permitID string) (workorchdefinitioncontract.DefinitionAuthoringDiagnosticView, error) {
	if r.biz == nil || ctx == nil {
		return workorchdefinitioncontract.DefinitionAuthoringDiagnosticView{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringDiagnosticView{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringDiagnosticView{}, err
	}
	defer leave()
	result, err := r.biz.queryAuthoringDiagnostic(ctx, workspaceevents.QueryAuthoringDiagnosticCommand{WorkspaceID: workspaceID, PermitID: permitID})
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringDiagnosticView{}, err
	}
	d := result.Diagnostic
	payload := ""
	if d.PayloadSaved {
		payload = base64.StdEncoding.EncodeToString(d.Payload)
	}
	return workorchdefinitioncontract.DefinitionAuthoringDiagnosticView{
		WorkspaceID:          string(result.WorkspaceID),
		PermitID:             result.PermitID,
		Phase:                string(result.Phase),
		FailureCode:          result.FailureCode,
		ParseError:           d.ParseError,
		ParseErrorSHA256:     d.ParseErrorSHA256,
		ParseErrorBytes:      d.ParseErrorBytes,
		ParseErrorSaved:      d.ParseErrorSaved,
		PayloadBase64:        payload,
		PayloadSHA256:        d.PayloadSHA256,
		PayloadBytes:         d.PayloadBytes,
		PayloadSaved:         d.PayloadSaved,
		NotSavedReason:       d.NotSavedReason,
		ProviderCode:         d.ProviderCode,
		ProviderFailureClass: d.ProviderFailureClass,
		ProviderDocument:     definitionProviderObservationView(d.ProviderDocument),
		ProviderWire:         definitionProviderObservationView(d.ProviderWire),
		ProviderCause:        definitionProviderObservationView(d.ProviderCause),
	}, nil
}

func (r workspaceReadView) GetPreparationDiagnostic(ctx context.Context, workspaceID common.WorkspaceID, diagnosticID string) (workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView, error) {
	if r.biz == nil || ctx == nil {
		return workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView{}, err
	}
	defer leave()
	queried, err := r.biz.queryPreparationDiagnostic(ctx, workspaceevents.QueryPreparationDiagnosticCommand{WorkspaceID: workspaceID, DiagnosticID: diagnosticID})
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView{}, err
	}
	d := queried.Diagnostic
	view := workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticView{
		DefinitionAuthoringPreparationDiagnosticMetadata: workorchdefinitioncontract.DefinitionAuthoringPreparationDiagnosticMetadata{
			DiagnosticID:              d.DiagnosticID,
			WorkspaceID:               string(d.WorkspaceID),
			InputHash:                 d.InputHash,
			TemplateSnapshotHash:      d.TemplateSnapshotHash,
			ObservedWorkspaceRevision: d.ObservedWorkspaceRevision,
			Stage:                     string(d.Stage),
			TargetRequestID:           d.TargetRequestID,
			DerivationPermitID:        d.DerivationPermitID,
			ReviewKind:                d.ReviewKind,
			ProposalHash:              d.ProposalHash,
			PhaseCode:                 d.PhaseCode,
			ResourceRef:               d.ResourceRef,
			ProviderBindingHash:       d.ProviderBindingHash,
			CauseSHA256:               d.CauseSHA256,
			CauseBytes:                d.CauseBytes,
			CauseSaved:                d.CauseSaved,
			NotSavedReason:            d.NotSavedReason,
		},
	}
	if d.CauseSaved {
		view.CauseBase64 = base64.StdEncoding.EncodeToString(d.Cause)
	}
	return view, nil
}

func (r workspaceReadView) GetAuthoringSuccessAudit(ctx context.Context, workspaceID common.WorkspaceID, permitID string) (workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView, error) {
	if r.biz == nil || ctx == nil {
		return workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{}, err
	}
	defer leave()
	result, err := r.biz.queryAuthoringSuccessAudit(ctx, workspaceevents.QueryAuthoringSuccessAuditCommand{WorkspaceID: workspaceID, PermitID: permitID})
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{}, err
	}
	var docView, wireView workorchdefinitioncontract.DefinitionProviderObservationView
	if v := definitionProviderObservationView(&result.Audit.Document); v != nil {
		docView = *v
	}
	if v := definitionProviderObservationView(&result.Audit.Wire); v != nil {
		wireView = *v
	}
	return workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{
		WorkspaceID:   string(result.WorkspaceID),
		PermitID:      result.PermitID,
		CanonicalHash: result.CanonicalHash,
		Document:      docView,
		Wire:          wireView,
	}, nil
}

func definitionProviderObservationView(observation *workspacemodel.DefinitionProviderObservation) *workorchdefinitioncontract.DefinitionProviderObservationView {
	if observation == nil {
		return nil
	}
	view := &workorchdefinitioncontract.DefinitionProviderObservationView{
		DefinitionProviderObservationMetadata: workorchdefinitioncontract.DefinitionProviderObservationMetadata{
			Observed:      observation.Observed,
			Complete:      observation.Complete,
			Saved:         observation.Saved,
			ObservedBytes: observation.ObservedBytes,
			SHA256:        observation.SHA256,
			Reason:        observation.Reason,
		},
	}
	if observation.Saved {
		view.ContentBase64 = base64.StdEncoding.EncodeToString(observation.Content)
	}
	return view
}

func workspaceRecordFromEventDTO(dto *workspaceevents.Workspace) workorchprojectioncontract.WorkspaceRecord {
	if dto == nil {
		return workorchprojectioncontract.WorkspaceRecord{}
	}
	var defaultLLM *runtimecontract.ProviderInferenceSelection
	if dto.DefaultLLMSelection != nil {
		val := *dto.DefaultLLMSelection
		defaultLLM = &val
	}
	var startupInput *workorchprojectioncontract.WorkspaceStartupInputRecord
	if dto.StartupInput != nil {
		mappings := make([]workorchprojectioncontract.WorkspaceStartupInputMappingRecord, 0, len(dto.StartupInput.CandidateItemToItemRefMappings))
		for _, m := range dto.StartupInput.CandidateItemToItemRefMappings {
			mappings = append(mappings, workorchprojectioncontract.WorkspaceStartupInputMappingRecord{
				CandidateItemRef: m.CandidateItemRef,
				ItemRef:          m.ItemRef,
			})
		}
		if len(dto.StartupInput.CandidateItemToItemRefMappings) == 0 {
			mappings = nil
		}
		startupInput = &workorchprojectioncontract.WorkspaceStartupInputRecord{
			WorkspaceID:                       dto.StartupInput.WorkspaceID,
			DefinitionRevision:                dto.StartupInput.DefinitionRevision,
			GoalDefinitionRef:                 dto.StartupInput.GoalDefinitionRef,
			GoalTextHash:                      dto.StartupInput.GoalTextHash,
			DoDDefinitionRefs:                 append([]string(nil), dto.StartupInput.DoDDefinitionRefs...),
			DoDItemSetHash:                    dto.StartupInput.DoDItemSetHash,
			WorkspaceTemplateRef:              dto.StartupInput.WorkspaceTemplateRef,
			TemplateRevision:                  dto.StartupInput.TemplateRevision,
			TemplateSnapshotHash:              dto.StartupInput.TemplateSnapshotHash,
			RuntimeProfileContractsHash:       dto.StartupInput.RuntimeProfileContractsHash,
			SpecificationHash:                 dto.StartupInput.SpecificationHash,
			ResolvedProjectWorkspaceDirectory: dto.StartupInput.ResolvedProjectWorkspaceDirectory,
			CandidateItemToItemRefMappings:    mappings,
			CandidateItemToItemRefMappingHash: dto.StartupInput.CandidateItemToItemRefMappingHash,
			StartupInputHash:                  dto.StartupInput.StartupInputHash,
		}
	}
	var activationAdmission *workorchprojectioncontract.WorkspaceActivationAdmissionRecord
	if dto.ActivationAdmission != nil {
		activationAdmission = &workorchprojectioncontract.WorkspaceActivationAdmissionRecord{
			WorkspaceID:                        dto.ActivationAdmission.WorkspaceID,
			CandidateID:                        dto.ActivationAdmission.CandidateID,
			CandidateRevision:                  dto.ActivationAdmission.CandidateRevision,
			CandidateHash:                      dto.ActivationAdmission.CandidateHash,
			DefinitionRevision:                 dto.ActivationAdmission.DefinitionRevision,
			StartupInputHash:                   dto.ActivationAdmission.StartupInputHash,
			State:                              string(dto.ActivationAdmission.State),
			BlockingTicketID:                   dto.ActivationAdmission.BlockingTicketID,
			ClarificationResolutionID:          dto.ActivationAdmission.ClarificationResolutionID,
			ClarificationResolutionBindingHash: dto.ActivationAdmission.ClarificationResolutionBindingHash,
		}
	}
	var terminalDelivery *runtimecontract.RuntimeTerminalDeliveryIdentity
	if dto.TerminalDelivery != nil {
		val := *dto.TerminalDelivery
		terminalDelivery = &val
	}
	var authoringSummary *workorchprojectioncontract.WorkspaceAuthoringSummary
	if dto.AuthoringSummary != nil {
		authoringSummary = &workorchprojectioncontract.WorkspaceAuthoringSummary{
			State:         dto.AuthoringSummary.State,
			FailurePhase:  dto.AuthoringSummary.FailurePhase,
			FailureCode:   dto.AuthoringSummary.FailureCode,
			ReviewCount:   dto.AuthoringSummary.ReviewCount,
			InputRevision: dto.AuthoringSummary.InputRevision,
		}
	}
	return workorchprojectioncontract.WorkspaceRecord{
		Revision:             dto.Revision,
		ID:                   dto.ID,
		Title:                dto.Title,
		Description:          dto.Description,
		DeliverableDirectory: dto.DeliverableDirectory,
		InternalDirectory:    dto.InternalDirectory,
		State:                dto.State,
		ActiveRunID:          dto.ActiveRunID,
		TemplateID:           dto.TemplateID,
		TemplateBindingHash:  dto.TemplateBindingHash,
		ProfileID:            dto.ProfileID,
		DefaultLLMSelection:  defaultLLM,
		DefaultSoulID:        dto.DefaultSoulID,
		SoulBindings:         append([]soulbinding.Binding(nil), dto.SoulBindings...),
		ContextHints:         dto.ContextHints.Clone(),
		EvidencePolicies:     workorcheventpayload.CloneSlice(dto.EvidencePolicies),
		StartupInput:         startupInput,
		ActivationAdmission:  activationAdmission,
		TerminalDelivery:     terminalDelivery,
		AuthoringSummary:     authoringSummary,
	}
}

func goalRecordFromModel(item *workspacemodel.Goal) workorchprojectioncontract.GoalRecord {
	cloned := workspacemodel.CloneGoal(item)
	if cloned == nil {
		return workorchprojectioncontract.GoalRecord{}
	}
	return workorchprojectioncontract.GoalRecord{
		ID:                     cloned.ID,
		WorkspaceID:            cloned.WorkspaceID,
		Text:                   cloned.Text,
		DefinitionRevision:     cloned.DefinitionRevision,
		PreviousDefinitionHash: cloned.PreviousDefinitionHash,
		PreviousGoalID:         cloned.PreviousGoalID,
		LineageState:           cloned.LineageState,
	}
}

func dodRecordFromModel(item *workspacemodel.DoD) workorchprojectioncontract.DoDRecord {
	cloned := workspacemodel.CloneDoD(item)
	if cloned == nil {
		return workorchprojectioncontract.DoDRecord{}
	}
	return workorchprojectioncontract.DoDRecord{
		ID:                     cloned.ID,
		WorkspaceID:            cloned.WorkspaceID,
		Items:                  cloned.Items,
		State:                  cloned.State,
		DefinitionRevision:     cloned.DefinitionRevision,
		PreviousDefinitionHash: cloned.PreviousDefinitionHash,
		PreviousDoDID:          cloned.PreviousDoDID,
		LineageState:           cloned.LineageState,
	}
}

func workspaceTemplateRecordFromEventDTO(dto *workspaceevents.WorkspaceTemplate) workorchprojectioncontract.WorkspaceTemplateRecord {
	if dto == nil {
		return workorchprojectioncontract.WorkspaceTemplateRecord{}
	}
	var sources []workorchdefinitioncontract.TemplateSource
	if dto.EffectiveSources != nil {
		sources = make([]workorchdefinitioncontract.TemplateSource, len(dto.EffectiveSources))
		for idx, src := range dto.EffectiveSources {
			sources[idx] = workorchdefinitioncontract.TemplateSource{
				TemplateID:  src.TemplateID,
				ContentHash: src.ContentHash,
			}
		}
	}
	return workorchprojectioncontract.WorkspaceTemplateRecord{
		Builtin:           dto.Builtin,
		ID:                dto.ID,
		ParentTemplateIDs: append([]string(nil), dto.ParentTemplateIDs...),
		EffectiveSources:  sources,
		Name:              dto.Name,
		Description:       dto.Description,
		GoalText:          dto.GoalText,
		DoDItems:          append([]string(nil), dto.DoDItems...),
		DefaultSoulID:     dto.DefaultSoulID,
		SoulBindings:      append([]soulbinding.Binding(nil), dto.SoulBindings...),
		ContextHints:      dto.ContextHints.Clone(),
		EvidencePolicies:  workorcheventpayload.CloneSlice(dto.EvidencePolicies),
	}
}
