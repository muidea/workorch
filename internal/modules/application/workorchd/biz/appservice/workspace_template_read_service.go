package appservice

import (
	"context"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/runtimecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspaceports"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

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
