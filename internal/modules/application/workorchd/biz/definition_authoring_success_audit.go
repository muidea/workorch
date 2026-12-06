package biz

import (
	"context"

	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
)

// 成功原文只在显式、按 Workspace/permit 约束的受限查询中返回。
func (b *Biz) QueryAuthoringSuccessAudit(ctx context.Context, command workspaceevents.QueryAuthoringSuccessAuditCommand) (workspaceevents.QueryAuthoringSuccessAuditResult, error) {
	if b == nil || b.EventHub() == nil || ctx == nil || command.Validate() != nil {
		return workspaceevents.QueryAuthoringSuccessAuditResult{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workspaceevents.QueryAuthoringSuccessAuditResult{}, err
	}
	views, err := workorchdeps.ResolveDisplayReadViews(b.EventHub(), workorchdeps.ConsumerWorkorchD)
	if err != nil {
		return workspaceevents.QueryAuthoringSuccessAuditResult{}, err
	}
	if views.Workspace == nil {
		return workspaceevents.QueryAuthoringSuccessAuditResult{}, common.ErrNotFound
	}
	view, err := views.Workspace.GetAuthoringSuccessAudit(ctx, command.WorkspaceID, command.PermitID)
	if err != nil {
		return workspaceevents.QueryAuthoringSuccessAuditResult{}, err
	}
	doc, err := providerObservationFromView(&view.Document)
	if err != nil || doc == nil {
		return workspaceevents.QueryAuthoringSuccessAuditResult{}, common.ErrConflict
	}
	wire, err := providerObservationFromView(&view.Wire)
	if err != nil || wire == nil {
		return workspaceevents.QueryAuthoringSuccessAuditResult{}, common.ErrConflict
	}
	response := workspaceevents.QueryAuthoringSuccessAuditResult{
		WorkspaceID:   common.WorkspaceID(view.WorkspaceID),
		PermitID:      view.PermitID,
		CanonicalHash: view.CanonicalHash,
		Audit: workspace.DefinitionAuthoringSuccessByteAudit{
			Document: *doc,
			Wire:     *wire,
		},
	}
	if response.ValidateFor(command) != nil {
		return workspaceevents.QueryAuthoringSuccessAuditResult{}, common.ErrConflict
	}
	return response.Clone(), nil
}

func (b *Biz) ReadDefinitionAuthoringSuccessAuditView(ctx context.Context, id common.WorkspaceID, permit string) (workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView, error) {
	result, err := b.QueryAuthoringSuccessAudit(ctx, workspaceevents.QueryAuthoringSuccessAuditCommand{WorkspaceID: id, PermitID: permit})
	if err != nil {
		return workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{}, err
	}
	return workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{
		WorkspaceID: string(result.WorkspaceID), PermitID: result.PermitID, CanonicalHash: result.CanonicalHash,
		Document: *authoringProviderObservationView(&result.Audit.Document),
		Wire:     *authoringProviderObservationView(&result.Audit.Wire),
	}, nil
}
