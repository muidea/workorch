package workspaceports

import (
	"context"
	"errors"
	"testing"

	workspaceeventmapping "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/eventmapping"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/soulbinding"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubTemplatePortWorkspaceReadView struct {
	workorchprojectioncontract.WorkspaceReadView
	getTemplate   func(context.Context, string) (workorchprojectioncontract.WorkspaceTemplateRecord, error)
	listTemplates func(context.Context) ([]workorchprojectioncontract.WorkspaceTemplateRecord, error)
}

func (s stubTemplatePortWorkspaceReadView) GetTemplate(ctx context.Context, templateID string) (workorchprojectioncontract.WorkspaceTemplateRecord, error) {
	return s.getTemplate(ctx, templateID)
}

func (s stubTemplatePortWorkspaceReadView) ListTemplates(ctx context.Context) ([]workorchprojectioncontract.WorkspaceTemplateRecord, error) {
	return s.listTemplates(ctx)
}

func TestWorkspaceTemplateViewUsesOwnerPorts(t *testing.T) {
	ctx := context.Background()
	testHub := newWorkspaceCommandTestHub(t)
	templates := map[string]*workspacemodel.WorkspaceTemplate{}
	testHub.subscribe(workspaceevents.CommandDestination, workspaceevents.TopicWorkspaceTemplateCommandCreate, func(data any) (any, error) {
		cmd := data.(workspaceevents.CreateWorkspaceTemplateCommand)
		templates[cmd.TemplateID] = workspaceTemplateRecordFromCommand(workspaceevents.CreateWorkspaceTemplateCommand(cmd))
		return workspaceevents.WorkspaceTemplateResult{Template: workspaceeventmapping.TemplateDTO(templates[cmd.TemplateID])}, nil
	})
	workorchdeps.RegisterWorkspaceReadView(testHub.raw, stubTemplatePortWorkspaceReadView{
		listTemplates: func(context.Context) ([]workorchprojectioncontract.WorkspaceTemplateRecord, error) {
			out := make([]workorchprojectioncontract.WorkspaceTemplateRecord, 0, len(templates))
			for _, item := range templates {
				out = append(out, templateRecordFromModel(item))
			}
			return out, nil
		},
		getTemplate: func(_ context.Context, templateID string) (workorchprojectioncontract.WorkspaceTemplateRecord, error) {
			item := templates[templateID]
			if item == nil {
				return workorchprojectioncontract.WorkspaceTemplateRecord{}, common.ErrNotFound
			}
			return templateRecordFromModel(item), nil
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterWorkspaceReadView(testHub.raw) })
	testHub.subscribe(workspaceevents.CommandDestination, workspaceevents.TopicWorkspaceTemplateCommandUpdate, func(data any) (any, error) {
		cmd := data.(workspaceevents.UpdateWorkspaceTemplateCommand)
		templates[cmd.TemplateID] = workspaceTemplateRecordFromCommand(workspaceevents.CreateWorkspaceTemplateCommand(cmd))
		return workspaceevents.WorkspaceTemplateResult{Template: workspaceeventmapping.TemplateDTO(templates[cmd.TemplateID])}, nil
	})
	testHub.subscribe(workspaceevents.CommandDestination, workspaceevents.TopicWorkspaceTemplateCommandDelete, func(data any) (any, error) {
		cmd := data.(workspaceevents.DeleteWorkspaceTemplateCommand)
		delete(templates, cmd.TemplateID)
		return workspaceevents.DeleteWorkspaceTemplateResult{TemplateID: cmd.TemplateID}, nil
	})
	hub := testHub.raw

	created, err := CreateWorkspaceTemplate(ctx, hub, workorchdefinitioncontract.WorkspaceTemplate{
		ID:       " template-port ",
		Name:     " Template Port ",
		GoalText: "ship it",
		DoDItems: []string{" done ", ""},
	})
	if err != nil {
		t.Fatalf("CreateWorkspaceTemplate: %v", err)
	}
	if created.ID != "template-port" || created.Name != "Template Port" {
		t.Fatalf("created = %+v, want normalized id/name", created)
	}
	if len(created.DoDItems) != 1 || created.DoDItems[0] != "done" {
		t.Fatalf("created DoDItems = %#v, want normalized done", created.DoDItems)
	}

	items, err := ListWorkspaceTemplates(ctx, hub)
	if err != nil {
		t.Fatalf("ListWorkspaceTemplates: %v", err)
	}
	if !workspaceTemplateListContains(items, "template-port") {
		t.Fatalf("templates = %#v, want template-port", items)
	}

	read, err := ReadWorkspaceTemplate(ctx, hub, " template-port ")
	if err != nil {
		t.Fatalf("ReadWorkspaceTemplate: %v", err)
	}
	if read.ID != "template-port" || read.Name != "Template Port" {
		t.Fatalf("read = %+v, want template-port", read)
	}

	updated, err := UpdateWorkspaceTemplate(ctx, hub, " template-port ", workorchdefinitioncontract.WorkspaceTemplate{
		Name:        "Updated Template",
		Description: "updated",
	})
	if err != nil {
		t.Fatalf("UpdateWorkspaceTemplate: %v", err)
	}
	if updated.ID != "template-port" || updated.Name != "Updated Template" {
		t.Fatalf("updated = %+v, want updated template-port", updated)
	}

	if err := DeleteWorkspaceTemplate(ctx, hub, " template-port "); err != nil {
		t.Fatalf("DeleteWorkspaceTemplate: %v", err)
	}
	items, err = ListWorkspaceTemplates(ctx, hub)
	if err != nil {
		t.Fatalf("ListWorkspaceTemplates after delete: %v", err)
	}
	if workspaceTemplateListContains(items, "template-port") {
		t.Fatalf("templates after delete = %#v, want template-port removed", items)
	}
}

func templateRecordFromModel(item *workspacemodel.WorkspaceTemplate) workorchprojectioncontract.WorkspaceTemplateRecord {
	var sources []workorchdefinitioncontract.TemplateSource
	if item.EffectiveSources != nil {
		sources = make([]workorchdefinitioncontract.TemplateSource, len(item.EffectiveSources))
		for i, s := range item.EffectiveSources {
			sources[i] = workorchdefinitioncontract.TemplateSource{TemplateID: s.TemplateID, ContentHash: s.ContentHash}
		}
	}
	return workorchprojectioncontract.WorkspaceTemplateRecord{
		Builtin:           item.Builtin,
		ID:                item.ID,
		ParentTemplateIDs: append([]string(nil), item.ParentTemplateIDs...),
		EffectiveSources:  sources,
		Name:              item.Name,
		Description:       item.Description,
		GoalText:          item.GoalText,
		DoDItems:          append([]string(nil), item.DoDItems...),
		DefaultSoulID:     item.DefaultSoulID,
		SoulBindings:      soulbinding.FromStringMap(item.SoulBindings),
		ContextHints:      item.ContextHints.Clone(),
		EvidencePolicies:  workorcheventpayload.CloneSlice(item.EvidencePolicies),
	}
}

func workspaceTemplateRecordFromCommand(cmd workspaceevents.CreateWorkspaceTemplateCommand) *workspacemodel.WorkspaceTemplate {
	return &workspacemodel.WorkspaceTemplate{
		ID:               cmd.TemplateID,
		Name:             cmd.Name,
		Description:      cmd.Description,
		GoalText:         cmd.GoalText,
		DoDItems:         append([]string(nil), cmd.DoDItems...),
		DefaultSoulID:    cmd.DefaultSoulID,
		SoulBindings:     soulbinding.StringMap(cmd.SoulBindings),
		ContextHints:     cmd.ContextHints.Clone(),
		EvidencePolicies: workorcheventpayload.CloneSlice(cmd.EvidencePolicies),
	}
}

func workspaceTemplateListContains(items []workorchdefinitioncontract.WorkspaceTemplate, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}

func TestDeleteWorkspaceTemplateRejectsBlankID(t *testing.T) {
	if err := DeleteWorkspaceTemplate(context.Background(), nil, " "); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("DeleteWorkspaceTemplate err = %v, want ErrInvalidArgument", err)
	}
}

func TestReadWorkspaceTemplateRejectsBlankID(t *testing.T) {
	if _, err := ReadWorkspaceTemplate(context.Background(), nil, " "); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("ReadWorkspaceTemplate err = %v, want ErrInvalidArgument", err)
	}
}
