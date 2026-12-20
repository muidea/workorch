package appservice

import (
	"context"
	"fmt"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/activationports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/appmodelcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/configcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/contextregistrycore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/localizationcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspacecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspaceports"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: workspace_execution_activation_service.go

// CompileWorkspaceExecutionRestartBootstrapWithSession is the intent-only
// restart compiler. It compiles an immutable bootstrap and deliberately
// performs no appmodelcore.Workspace/appmodelcore.Run lifecycle transition.
func CompileWorkspaceExecutionRestartBootstrapWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret *runtimecontract.RuntimeBootstrap, err error) {
	if session == nil {
		return nil, common.ErrInvalidArgument
	}
	ctx = configcore.ContextWithLoader(ctx, session.ConfigLoader())
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (*runtimecontract.RuntimeBootstrap, error) {
		defaults, err := workspaceExecutionDefaultsFromContext(ctx, hub)
		if err != nil {
			return nil, err
		}
		return activationports.CompileWorkspaceExecutionRestartBootstrap(ctx, activationports.ActivateWorkspaceExecutionViewRequest{
			Hub:                            hub,
			WorkspaceID:                    workspaceID,
			SystemDefaultSoulID:            defaults.systemDefaultSoulID,
			DefaultDialogLanguage:          defaults.defaultDialogLanguage,
			DefaultEmbeddingProviderLoader: defaults.defaultEmbeddingProviderLoader,
			SkillHubCatalog:                defaults.skillHubCatalog,
		})
	})
}

// source: workspace_execution_defaults.go

type workspaceExecutionDefaults struct {
	systemDefaultSoulID            common.SoulID
	defaultDialogLanguage          string
	defaultEmbeddingProviderLoader activationports.DefaultEmbeddingProviderLoader
	skillHubCatalog                contextregistrycore.SkillHubSkillCatalog
}

func workspaceExecutionDefaultsFromContext(ctx context.Context, hub magicevent.Hub) (workspaceExecutionDefaults, error) {
	cfg, err := configcore.LoadFromContext(ctx)
	if err != nil {
		return workspaceExecutionDefaults{}, err
	}
	return workspaceExecutionDefaults{
		systemDefaultSoulID:   common.SoulID(cfg.Runtime.DefaultSoulID),
		defaultDialogLanguage: localizationcore.DefaultDialogLanguageFromContext(ctx),
		defaultEmbeddingProviderLoader: func(loaderCtx context.Context) (runtimecontract.ProviderModelTarget, error) {
			// defaultEmbedding is optional. Empty means semantic recall is disabled and
			// memory selection must fall back to workspace list baseline.
			active, queryErr := configcore.GetActiveLLMConfiguration(loaderCtx, hub)
			if queryErr != nil {
				return runtimecontract.ProviderModelTarget{}, queryErr
			}
			if active.DefaultEmbedding == nil {
				return runtimecontract.ProviderModelTarget{}, nil
			}
			return active.DefaultEmbedding.Normalized(), nil
		},
		skillHubCatalog: skillHubCatalogForEventHub(hub),
	}, nil
}

// source: workspace_llm_target_service.go

func UpdateWorkspaceLLMSelectionWithHub(ctx context.Context, hub magicevent.Hub, workspaceID string, selection *runtimecontract.ProviderInferenceSelection, expectedRevision uint64) (appmodelcore.Workspace, error) {
	id := common.WorkspaceID(strings.TrimSpace(workspaceID))
	if hub == nil || id == "" {
		return appmodelcore.Workspace{}, common.ErrInvalidArgument
	}
	var normalized *runtimecontract.ProviderInferenceSelection
	if selection != nil {
		value := selection.Normalized()
		if err := value.Validate(); err != nil {
			return appmodelcore.Workspace{}, fmt.Errorf("%w: %v", common.ErrInvalidArgument, err)
		}
		validated, err := activationports.EnsureProviderInferenceSelection(ctx, hub, value)
		if err != nil {
			return appmodelcore.Workspace{}, err
		}
		normalized = &validated
	}
	item, err := workspaceports.UpdateWorkspaceLLMSelection(ctx, hub, id, normalized, expectedRevision)
	if err != nil {
		return appmodelcore.Workspace{}, err
	}
	return workspacecore.MapWorkspace(item), nil
}

func UpdateWorkspaceLLMSelectionWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, selection *runtimecontract.ProviderInferenceSelection, expectedRevision uint64) (appmodelcore.Workspace, error) {
	if session == nil {
		return appmodelcore.Workspace{}, common.ErrInvalidArgument
	}
	hub, err := session.RequiredCommandHub()
	if err != nil {
		return appmodelcore.Workspace{}, err
	}
	return UpdateWorkspaceLLMSelectionWithHub(ctx, hub, workspaceID, selection, expectedRevision)
}

// source: workspace_read_service.go

func ReadWorkspaceWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret appmodelcore.Workspace, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) (appmodelcore.Workspace, error) {
		snapshot, err := readWorkspaceSnapshot(ctx, deps, common.WorkspaceID(workspaceID), nil)
		if err != nil {
			return appmodelcore.Workspace{}, err
		}
		return snapshot.Workspace, nil
	})
}

func ReadWorkspaceWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string) (appmodelcore.Workspace, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (appmodelcore.Workspace, error) {
		return ReadWorkspaceWithSession(ctx, session, workspaceID)
	})
}

func ReadWorkspaceFromEnv(ctx context.Context, workspaceID string) (appmodelcore.Workspace, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (appmodelcore.Workspace, error) {
		return ReadWorkspaceWithSession(ctx, session, workspaceID)
	})
}

func ListWorkspacesWithSession(ctx context.Context, session *runtimecore.Session) (ret []appmodelcore.Workspace, err error) {
	return withReadModelSession(ctx, session, func(ctx context.Context, deps readModelDependencies) ([]appmodelcore.Workspace, error) {
		return readmodelports.ListProjectedWorkspaces(ctx, deps.workspaces, deps.runs, deps.results, deps.eventRecords)
	})
}

func ListWorkspacesWithBackend(ctx context.Context, backend string, dataRoot string) ([]appmodelcore.Workspace, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) ([]appmodelcore.Workspace, error) {
		return ListWorkspacesWithSession(ctx, session)
	})
}

func ListWorkspacesFromEnv(ctx context.Context) ([]appmodelcore.Workspace, error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) ([]appmodelcore.Workspace, error) {
		return ListWorkspacesWithSession(ctx, session)
	})
}

// source: workspace_service.go

func CreateWorkspaceWithSession(ctx context.Context, session *runtimecore.Session, title string, description string, deliverableDirectory string) (ret appmodelcore.Workspace, err error) {
	return CreateWorkspaceWithTemplateWithSession(ctx, session, workorchdefinitioncontract.WorkspaceCreateRequest{
		Title:                title,
		Description:          description,
		DeliverableDirectory: deliverableDirectory,
	})
}

func CreateWorkspaceWithTemplateWithSession(ctx context.Context, session *runtimecore.Session, cmd workorchdefinitioncontract.WorkspaceCreateRequest) (ret appmodelcore.Workspace, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (appmodelcore.Workspace, error) {
		return workspaceports.CreateWorkspaceView(ctx, hub, workspaceports.CreateWorkspaceViewRequest{
			RepositoryBackend: session.RepositoryBackend(),
			RepositoryDataDir: session.RepositoryDataDir(),
			Command:           cmd,
		})
	})
}

func CreateWorkspaceWithBackend(ctx context.Context, backend string, dataRoot string, title string, description string, deliverableDirectory string) (appmodelcore.Workspace, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (appmodelcore.Workspace, error) {
		return CreateWorkspaceWithSession(ctx, session, title, description, deliverableDirectory)
	})
}

func CreateWorkspaceWithTemplateWithBackend(ctx context.Context, backend string, dataRoot string, cmd workorchdefinitioncontract.WorkspaceCreateRequest) (appmodelcore.Workspace, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (appmodelcore.Workspace, error) {
		return CreateWorkspaceWithTemplateWithSession(ctx, session, cmd)
	})
}

func CreateWorkspaceFromEnv(ctx context.Context, title string, description string, deliverableDirectory string) (ret appmodelcore.Workspace, err error) {
	return withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (appmodelcore.Workspace, error) {
		return CreateWorkspaceWithSession(ctx, session, title, description, deliverableDirectory)
	})
}

func DeleteWorkspaceWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, cmd appmodelcore.DeleteWorkspaceCommand) (err error) {
	_, err = withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (struct{}, error) {
		return struct{}{}, workspaceports.DeleteWorkspaceView(ctx, hub, workspaceports.DeleteWorkspaceViewRequest{
			WorkspaceID: workspaceID,
			Command:     cmd.Normalized(workspaceID),
		})
	})
	return err
}

func DeleteWorkspaceWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, cmd appmodelcore.DeleteWorkspaceCommand) error {
	_, err := withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (struct{}, error) {
		if err := DeleteWorkspaceWithSession(ctx, session, workspaceID, cmd); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	return err
}

func RefreshWorkspaceTemplateBindingWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret appmodelcore.Workspace, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (appmodelcore.Workspace, error) {
		return workspaceports.RefreshWorkspaceTemplateBinding(ctx, hub, workspaceID)
	})
}

func RefreshWorkspaceTemplateBindingWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string) (appmodelcore.Workspace, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (appmodelcore.Workspace, error) {
		return RefreshWorkspaceTemplateBindingWithSession(ctx, session, workspaceID)
	})
}

func DeleteWorkspaceFromEnv(ctx context.Context, workspaceID string, cmd appmodelcore.DeleteWorkspaceCommand) error {
	_, err := withEnvSession(ctx, func(ctx context.Context, session *runtimecore.Session) (struct{}, error) {
		if err := DeleteWorkspaceWithSession(ctx, session, workspaceID, cmd); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	return err
}

// source: workspace_soul_bindings_service.go

func ReadWorkspaceSoulBindingsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string) (ret workorchdefinitioncontract.WorkspaceSoulBindings, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.WorkspaceSoulBindings, error) {
		return workspaceports.ReadWorkspaceSoulBindings(ctx, hub, workspaceID)
	})
}

func ReadWorkspaceSoulBindingsWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string) (workorchdefinitioncontract.WorkspaceSoulBindings, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.WorkspaceSoulBindings, error) {
		return ReadWorkspaceSoulBindingsWithSession(ctx, session, workspaceID)
	})
}

func UpdateWorkspaceSoulBindingsWithSession(ctx context.Context, session *runtimecore.Session, workspaceID string, cmd workorchdefinitioncontract.WorkspaceSoulBindings) (ret workorchdefinitioncontract.WorkspaceSoulBindings, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.WorkspaceSoulBindings, error) {
		return workspaceports.UpdateWorkspaceSoulBindingsView(ctx, hub, workspaceID, cmd)
	})
}

func UpdateWorkspaceSoulBindingsWithBackend(ctx context.Context, backend string, dataRoot string, workspaceID string, cmd workorchdefinitioncontract.WorkspaceSoulBindings) (workorchdefinitioncontract.WorkspaceSoulBindings, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.WorkspaceSoulBindings, error) {
		return UpdateWorkspaceSoulBindingsWithSession(ctx, session, workspaceID, cmd)
	})
}

// source: workspace_template_read_service.go

func ListWorkspaceTemplatesWithBackend(ctx context.Context, backend string, dataRoot string) ([]workorchdefinitioncontract.WorkspaceTemplate, error) {
	return withBackendSession(ctx, backend, dataRoot, ListWorkspaceTemplatesWithSession)
}

func ListWorkspaceTemplatesWithSession(ctx context.Context, session *runtimecore.Session) (ret []workorchdefinitioncontract.WorkspaceTemplate, err error) {
	return withCommandHubSession(ctx, session, workspaceports.ListWorkspaceTemplates)
}

func ReadWorkspaceTemplateWithBackend(ctx context.Context, backend string, dataRoot string, templateID string) (workorchdefinitioncontract.WorkspaceTemplate, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.WorkspaceTemplate, error) {
		return ReadWorkspaceTemplateWithSession(ctx, session, templateID)
	})
}

func ReadWorkspaceTemplateWithSession(ctx context.Context, session *runtimecore.Session, templateID string) (ret workorchdefinitioncontract.WorkspaceTemplate, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.WorkspaceTemplate, error) {
		return workspaceports.ReadWorkspaceTemplate(ctx, hub, templateID)
	})
}

// source: workspace_template_service.go

func CreateWorkspaceTemplateWithBackend(ctx context.Context, backend string, dataRoot string, template workorchdefinitioncontract.WorkspaceTemplate) (workorchdefinitioncontract.WorkspaceTemplate, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.WorkspaceTemplate, error) {
		return CreateWorkspaceTemplateWithSession(ctx, session, template)
	})
}

func CreateWorkspaceTemplateWithSession(ctx context.Context, session *runtimecore.Session, template workorchdefinitioncontract.WorkspaceTemplate) (ret workorchdefinitioncontract.WorkspaceTemplate, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.WorkspaceTemplate, error) {
		return workspaceports.CreateWorkspaceTemplate(ctx, hub, template)
	})
}

func UpdateWorkspaceTemplateWithBackend(ctx context.Context, backend string, dataRoot string, templateID string, template workorchdefinitioncontract.WorkspaceTemplate) (workorchdefinitioncontract.WorkspaceTemplate, error) {
	return withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (workorchdefinitioncontract.WorkspaceTemplate, error) {
		return UpdateWorkspaceTemplateWithSession(ctx, session, templateID, template)
	})
}

func UpdateWorkspaceTemplateWithSession(ctx context.Context, session *runtimecore.Session, templateID string, template workorchdefinitioncontract.WorkspaceTemplate) (ret workorchdefinitioncontract.WorkspaceTemplate, err error) {
	return withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (workorchdefinitioncontract.WorkspaceTemplate, error) {
		return workspaceports.UpdateWorkspaceTemplate(ctx, hub, templateID, template)
	})
}

func DeleteWorkspaceTemplateWithBackend(ctx context.Context, backend string, dataRoot string, templateID string) error {
	_, err := withBackendSession(ctx, backend, dataRoot, func(ctx context.Context, session *runtimecore.Session) (struct{}, error) {
		return struct{}{}, DeleteWorkspaceTemplateWithSession(ctx, session, templateID)
	})
	return err
}

func DeleteWorkspaceTemplateWithSession(ctx context.Context, session *runtimecore.Session, templateID string) (err error) {
	_, err = withCommandHubSession(ctx, session, func(ctx context.Context, hub magicevent.Hub) (struct{}, error) {
		return struct{}{}, workspaceports.DeleteWorkspaceTemplate(ctx, hub, templateID)
	})
	return err
}
