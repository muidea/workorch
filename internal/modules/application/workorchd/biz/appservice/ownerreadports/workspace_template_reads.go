package ownerreadports

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/soulbinding"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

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
