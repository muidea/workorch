package workspaceports

import (
	"context"
	"errors"
	"testing"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	workspaceeventmapping "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/eventmapping"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/soulbinding"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubCatalogSoulReadView struct {
	workorchprojectioncontract.CatalogReadView
	souls map[common.SoulID]workorchprojectioncontract.SoulRecord
}

func (s stubCatalogSoulReadView) GetSoul(_ context.Context, soulID common.SoulID) (workorchprojectioncontract.SoulRecord, error) {
	item, ok := s.souls[soulID]
	if !ok {
		return workorchprojectioncontract.SoulRecord{}, common.ErrNotFound
	}
	return item.Clone(), nil
}

func TestWorkspaceSoulBindingsViewUsesOwnerPorts(t *testing.T) {
	ctx := context.Background()
	testHub := newWorkspaceCommandTestHub(t)
	workspaceID := common.WorkspaceID("ws-workspaceports-soul-bindings")
	workspace := &workspacemodel.Workspace{
		ID:    workspaceID,
		Title: "workspaceports soul bindings",
		State: common.WorkspaceStateActive,
	}
	souls := map[common.SoulID]workorchprojectioncontract.SoulRecord{}
	for _, id := range []common.SoulID{"soul-default-port", "soul-execution-port"} {
		souls[id] = workorchprojectioncontract.SoulRecord{ID: id, Name: string(id), SoulMD: "# " + string(id)}
	}
	testHub.subscribe(workspaceevents.CommandDestination, workspaceevents.TopicWorkspaceCommandGet, func(any) (any, error) {
		return workspaceevents.WorkspaceResult{Workspace: workspaceeventmapping.WorkspaceDTO(workspace)}, nil
	})
	testHub.subscribe(workspaceevents.CommandDestination, workspaceevents.TopicWorkspaceCommandUpdate, func(data any) (any, error) {
		cmd := data.(workspaceevents.UpdateWorkspaceCommand)
		workspace.DefaultSoulID = cmd.DefaultSoulID
		workspace.SoulBindings = soulbinding.SoulIDMap(cmd.SoulBindings)
		return workspaceevents.WorkspaceResult{Workspace: workspaceeventmapping.WorkspaceDTO(workspace)}, nil
	})
	workorchdeps.RegisterCatalogReadView(testHub.raw, stubCatalogSoulReadView{souls: souls})
	t.Cleanup(func() { workorchdeps.UnregisterCatalogReadView(testHub.raw) })

	updated, err := UpdateWorkspaceSoulBindingsView(ctx, testHub.raw, string(workspaceID), workorchdefinitioncontract.WorkspaceSoulBindings{
		DefaultSoulID: " soul-default-port ",
		Bindings: map[string]string{
			appmodelcore.SoulBindingStageExecution: " soul-execution-port ",
		},
	})
	if err != nil {
		t.Fatalf("UpdateWorkspaceSoulBindingsView: %v", err)
	}
	if updated.DefaultSoulID != "soul-default-port" || updated.Bindings[appmodelcore.SoulBindingStageExecution] != "soul-execution-port" {
		t.Fatalf("updated = %+v, want normalized default/execution bindings", updated)
	}
	readBack, err := ReadWorkspaceSoulBindings(ctx, testHub.raw, string(workspaceID))
	if err != nil {
		t.Fatalf("ReadWorkspaceSoulBindings: %v", err)
	}
	if readBack.DefaultSoulID != updated.DefaultSoulID || readBack.Bindings[appmodelcore.SoulBindingStageExecution] != "soul-execution-port" {
		t.Fatalf("readBack = %+v, want persisted bindings", readBack)
	}
}

func TestUpdateWorkspaceSoulBindingsViewRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	testHub := newWorkspaceCommandTestHub(t)
	workspaceID := common.WorkspaceID("ws-workspaceports-soul-bindings-invalid")
	workspace := &workspacemodel.Workspace{
		ID:    workspaceID,
		Title: "workspaceports soul bindings invalid",
		State: common.WorkspaceStateActive,
	}
	testHub.subscribe(workspaceevents.CommandDestination, workspaceevents.TopicWorkspaceCommandGet, func(any) (any, error) {
		return workspaceevents.WorkspaceResult{Workspace: workspaceeventmapping.WorkspaceDTO(workspace)}, nil
	})
	workorchdeps.RegisterCatalogReadView(testHub.raw, stubCatalogSoulReadView{})
	t.Cleanup(func() { workorchdeps.UnregisterCatalogReadView(testHub.raw) })

	if _, err := UpdateWorkspaceSoulBindingsView(ctx, testHub.raw, string(workspaceID), workorchdefinitioncontract.WorkspaceSoulBindings{
		Bindings: map[string]string{"not-a-stage": "soul-missing"},
	}); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("invalid stage err = %v, want ErrInvalidArgument", err)
	}
	if _, err := UpdateWorkspaceSoulBindingsView(ctx, testHub.raw, string(workspaceID), workorchdefinitioncontract.WorkspaceSoulBindings{
		DefaultSoulID: "soul-missing",
	}); !errors.Is(err, common.ErrNotFound) {
		t.Fatalf("missing soul err = %v, want ErrNotFound", err)
	}
}
